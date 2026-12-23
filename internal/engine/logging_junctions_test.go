package engine

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestAcquireWorkBudgetCopiesRequestIDWithoutCancellation(t *testing.T) {
	var buf bytes.Buffer
	logger := eventlog.New(&buf, "instance-test")
	h := newHarnessWithLogger(t, false, logger)
	start := h.startSession()

	reqCtx, cancel := context.WithCancel(eventlog.WithContext(
		context.Background(),
		eventlog.TraceContext{RequestID: "Rwork_no_cancel_1"},
	))
	cancel() // Already cancelled before work acquisition.

	op, dup, apiErr := h.engine.registerOperationCtx(reqCtx, "Pworknocancel", "agent", "observe")
	if apiErr != nil || dup != nil {
		t.Fatalf("register: dup=%v err=%v", dup, apiErr)
	}
	work, busy := h.engine.acquireWork(op, WorkObserve)
	if busy != nil {
		t.Fatalf("acquireWork busy: %v", busy)
	}
	defer h.engine.releaseWork(work)

	if work.Ctx.Err() != nil {
		t.Fatalf("ordinary work.Ctx inherited caller cancellation: %v", work.Ctx.Err())
	}
	tc := eventlog.FromContext(work.Ctx)
	if tc.RequestID != "Rwork_no_cancel_1" || tc.OperationID != "Pworknocancel" || tc.Origin != start.OperationID {
		t.Fatalf("unexpected work TraceContext = %+v (want req=Rwork_no_cancel_1 op=Pworknocancel origin=%s)",
			tc, start.OperationID)
	}
	logger.Close()
	if logger.RejectedKeys() != 0 {
		t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
	}
}

func TestSessionLifecycleControlAndDeviceLoggingJunctions(t *testing.T) {
	var buf bytes.Buffer
	logger := eventlog.New(&buf, "instance-test")
	h := newHarnessWithLogger(t, false, logger)

	reqStart := eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rstart1"})
	h.reportDisplayAfter(30 * time.Millisecond)
	start, apiErr := h.engine.Start(reqStart, "agent", "Pstart1")
	if apiErr != nil || start == nil || start.Error != nil || start.Observation == nil {
		t.Fatalf("start failed: %+v / %v", start, apiErr)
	}

	// Steady heartbeat must NOT emit a second control.app.changed event.
	h.sync(nil, nil)
	h.sync(nil, nil)

	// Keepalive with request_id
	reqKA := eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rka1"})
	if _, err := h.engine.KeepaliveCtx(reqKA, "agent", "Pka1", &protocol.KeepaliveRequest{Reference: start.Observation.ID}); err != nil {
		t.Fatalf("keepalive: %v", err)
	}

	// Replay duplicate P emits op.replayed
	dup, err := h.engine.KeepaliveCtx(reqKA, "agent", "Pka1", &protocol.KeepaliveRequest{Reference: start.Observation.ID})
	if err != nil || dup == nil {
		t.Fatalf("replay keepalive: %+v / %v", dup, err)
	}

	// End via EndWithOptionsCtx + second revokeSessionLocked must emit session.end ONCE.
	reqEnd := eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rend1"})
	if _, err := h.engine.EndWithOptionsCtx(reqEnd, "agent", "Pend1", &protocol.EndRequest{Reference: start.OperationID}); err != nil {
		t.Fatalf("end: %v", err)
	}
	h.engine.mu.Lock()
	h.engine.revokeSessionLocked("user_stop", time.Now())
	h.engine.mu.Unlock()

	// Control STOP without active session logs control.stop (state=recorded).
	if _, err := h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
		AppInstanceID: h.appInstance, StopSeq: 7, Reason: "user_stop",
	}); err != nil {
		t.Fatalf("stop: %v", err)
	}

	// Device generation ready + disconnected.
	if !h.engine.SetDeviceGenerationReadyWithCapabilities(99, true, nil) {
		t.Fatal("SetDeviceGenerationReadyWithCapabilities returned false")
	}
	h.engine.HandleDeviceDisconnected(99)

	// RetryRecovery emits recovery.retry.
	h.engine.RetryRecovery(device.WithTransportGeneration(context.Background(), 99))

	// Stale timeout emits control.app.changed once.
	h.engine.mu.Lock()
	h.engine.app.LastSync = time.Now().Add(-10 * time.Second)
	h.engine.mu.Unlock()
	h.engine.housekeeping(context.Background())
	h.engine.housekeeping(context.Background())

	logger.Close()
	if logger.RejectedKeys() != 0 {
		t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
	}
	events := parseEngineEvents(t, buf.String())
	if findEngineEvent(events, "session.start", map[string]any{"request_id": "Rstart1", "origin": "Pstart1"}) == nil {
		t.Fatalf("missing session.start:\n%s", buf.String())
	}
	if findEngineEvent(events, "session.activated", map[string]any{"request_id": "Rstart1", "origin": "Pstart1", "observation_id": start.Observation.ID}) == nil {
		t.Fatalf("missing session.activated:\n%s", buf.String())
	}
	if findEngineEvent(events, "session.keepalive", map[string]any{"request_id": "Rka1", "origin": "Pstart1", "operation_id": "Pka1"}) == nil {
		t.Fatalf("missing session.keepalive:\n%s", buf.String())
	}
	if findEngineEvent(events, "op.replayed", map[string]any{"request_id": "Rka1", "operation_id": "Pka1", "tool": "keepalive"}) == nil {
		t.Fatalf("missing op.replayed:\n%s", buf.String())
	}
	if got := len(filterEngineEvents(events, "session.end")); got != 1 {
		t.Fatalf("session.end emitted %d times, want exactly 1:\n%s", got, buf.String())
	}
	endEv := filterEngineEvents(events, "session.end")[0]
	if !hasEventFields(endEv, map[string]any{"origin": "Pstart1", "reason": "client_end", "level": "INFO"}) {
		t.Fatalf("unexpected session.end event: %v", endEv)
	}
	if findEngineEvent(events, "control.stop", map[string]any{"app_instance": h.appInstance, "stop_seq": 7, "state": "recorded", "reason": "user_stop"}) == nil {
		t.Fatalf("missing control.stop:\n%s", buf.String())
	}
	if findEngineEvent(events, "device.generation_ready", map[string]any{"generation": 99, "root": true}) == nil {
		t.Fatalf("missing device.generation_ready:\n%s", buf.String())
	}
	if findEngineEvent(events, "device.disconnected", map[string]any{"generation": 99, "work_revoked": false}) == nil {
		t.Fatalf("missing device.disconnected:\n%s", buf.String())
	}
	if findEngineEvent(events, "recovery.retry", map[string]any{"generation": 99}) == nil {
		t.Fatalf("missing recovery.retry:\n%s", buf.String())
	}
	if findEngineEvent(events, "op.finished", map[string]any{"request_id": "Rstart1", "operation_id": "Pstart1", "tool": "start", "observation_id": start.Observation.ID}) == nil {
		t.Fatalf("missing op.finished for start:\n%s", buf.String())
	}
	appChanges := filterEngineEvents(events, "control.app.changed")
	if len(appChanges) != 2 {
		t.Fatalf("control.app.changed count = %d, want 2 (first_sync + stale_timeout):\n%v", len(appChanges), appChanges)
	}
	if appChanges[0]["reason"] != "first_sync" || appChanges[1]["reason"] != "stale_timeout" {
		t.Fatalf("unexpected control.app.changed reasons: %v", appChanges)
	}
}

func TestSessionEndReasonsAndBlockingOpFinished(t *testing.T) {
	reasons := []string{"user_stop", "lease_expired", "display_lost", "device_unavailable", "app_restarted", "service_shutdown"}
	for _, reason := range reasons {
		t.Run(reason, func(t *testing.T) {
			var buf bytes.Buffer
			logger := eventlog.New(&buf, "instance-test")
			h := newHarnessWithLogger(t, false, logger)
			h.startSession()
			h.engine.mu.Lock()
			h.engine.revokeSessionLocked(reason, time.Now())
			h.engine.revokeSessionLocked("duplicate_reason", time.Now())
			h.engine.mu.Unlock()
			logger.Close()
			if logger.RejectedKeys() != 0 {
				t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
			}
			ended := filterEngineEvents(parseEngineEvents(t, buf.String()), "session.end")
			if len(ended) != 1 || ended[0]["reason"] != reason || ended[0]["level"] != "WARN" {
				t.Fatalf("session.end = %v, want single WARN reason=%s", ended, reason)
			}
		})
	}

	t.Run("start_failed_and_device_busy_blocking_op", func(t *testing.T) {
		var buf bytes.Buffer
		logger := eventlog.New(&buf, "instance-test")
		h := newHarnessWithLogger(t, false, logger)
		start := h.startSession()
		// Hold the work position to force device_busy with blocking_operation_id.
		h.engine.mu.Lock()
		h.engine.work = &workState{OperationID: "Pblocker", Agent: "agent", Kind: WorkObserve, Ctx: context.Background()}
		h.engine.mu.Unlock()
		res, err := h.engine.Observe(
			eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rbusy1"}),
			"agent", "Pblocked", &protocol.ObserveRequest{Reference: start.Observation.ID},
		)
		h.engine.mu.Lock()
		h.engine.work = nil
		h.engine.mu.Unlock()
		if err != nil || res.Error == nil || res.Error.Code != protocol.CodeDeviceBusy {
			t.Fatalf("expected device_busy: %+v / %v", res, err)
		}
		logger.Close()
		if logger.RejectedKeys() != 0 {
			t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
		}
		events := parseEngineEvents(t, buf.String())
		if findEngineEvent(events, "op.finished", map[string]any{
			"request_id":            "Rbusy1",
			"operation_id":          "Pblocked",
			"code":                  protocol.CodeDeviceBusy,
			"blocking_operation_id": "Pblocker",
		}) == nil {
			t.Fatalf("missing op.finished with blocking_operation_id:\n%s", buf.String())
		}
	})
}

func TestDisplayGeometryQueueSnapAndActDispatchedLogs(t *testing.T) {
	var buf bytes.Buffer
	logger := eventlog.New(&buf, "instance-test")
	h := newHarnessWithLogger(t, false, logger)
	start := h.startSession()

	// Snap failure logs snap.finished WARN
	h.device.imageErr = errors.New("boom")
	_, _ = h.engine.Snap(
		eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rsnap1"}),
		"agent", "Psnap1", &protocol.SnapRequest{Reference: start.Observation.ID},
	)
	h.device.imageErr = nil

	// Tap act logs act.dispatched
	btn := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	res := h.actWith(t, "Ptap1", tapRefRequest(start.Observation.ID, btn.Ref))
	if res.Outcome != OutcomeExecuted {
		t.Fatalf("tap outcome = %s error=%+v", res.Outcome, res.Error)
	}

	// App find cache miss -> hit logs app.action with cache_hit
	h.engine.App(eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rfind1"}),
		"agent", "Pfind1", &protocol.AppRequest{Kind: protocol.AppKindFind})
	h.engine.App(eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rfind2"}),
		"agent", "Pfind2", &protocol.AppRequest{Kind: protocol.AppKindFind})

	// Gesture rejected logs gesture.rejected
	_, _ = h.engine.Act(eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rgest1"}),
		"agent", "Pgest1", &protocol.ActRequest{
			Reference: res.Observation.ID,
			Operation: protocol.Operation{
				Type:   gestureKindDoubleTap,
				Target: &protocol.Target{X: 10000, Y: 10000},
			},
		})

	// App geometry change (after observation-bound actions so they stay on the original geometry)
	h.engine.mu.Lock()
	h.engine.session.Display = device.Display{ID: 12, Width: 1080, Height: 2400, Rotation: 0, Generation: h.engine.session.Display.Generation}
	h.engine.session.lastAppGeometry = h.engine.session.Display
	newDisp := &protocol.AppDisplay{
		DisplayID: 12, Width: 2400, Height: 1080, Rotation: 1, Generation: h.engine.session.Display.Generation,
	}
	h.engine.app.Display = appDisplayToDevice(newDisp)
	h.engine.applyAppDisplayGeometryLocked(&protocol.AppSyncRequest{
		AppInstanceID:  h.appInstance,
		SelectedMode:   "virtual",
		ModeGeneration: h.modeGen,
		Display:        newDisp,
	})
	h.engine.mu.Unlock()

	logger.Close()
	if logger.RejectedKeys() != 0 {
		t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
	}
	events := parseEngineEvents(t, buf.String())
	if findEngineEvent(events, "display.geometry_changed", map[string]any{"source": "app", "width": 2400, "height": 1080, "rotation": 1}) == nil {
		t.Fatalf("missing display.geometry_changed:\n%s", buf.String())
	}
	if findEngineEvent(events, "snap.finished", map[string]any{"request_id": "Rsnap1", "operation_id": "Psnap1", "level": "WARN"}) == nil {
		t.Fatalf("missing snap.finished WARN:\n%s", buf.String())
	}
	if findEngineEvent(events, "act.dispatched", map[string]any{"operation_id": "Ptap1", "action": "tap", "outcome": OutcomeExecuted}) == nil {
		t.Fatalf("missing act.dispatched:\n%s", buf.String())
	}
	if findEngineEvent(events, "app.action", map[string]any{"operation_id": "Pfind1", "app_kind": "find", "cache_hit": false}) == nil {
		t.Fatalf("missing app.action find miss:\n%s", buf.String())
	}
	if findEngineEvent(events, "app.action", map[string]any{"operation_id": "Pfind2", "app_kind": "find", "cache_hit": true}) == nil {
		t.Fatalf("missing app.action find hit:\n%s", buf.String())
	}
	if findEngineEvent(events, "gesture.rejected", map[string]any{"request_id": "Rgest1", "operation_id": "Pgest1", "action": gestureKindDoubleTap}) == nil {
		t.Fatalf("missing gesture.rejected:\n%s", buf.String())
	}
}
