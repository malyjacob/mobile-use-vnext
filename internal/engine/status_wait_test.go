package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// fakeStatusClock provides deterministic wall time and controllable timers for
// status_wait.go unit tests.
type fakeStatusClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  []*fakeStatusTimer
	created chan *fakeStatusTimer
}

type fakeStatusTimer struct {
	mu      sync.Mutex
	clock   *fakeStatusClock
	fireAt  time.Time
	ch      chan time.Time
	stopped bool
	fired   bool
}

func newFakeStatusClock(start time.Time) *fakeStatusClock {
	return &fakeStatusClock{
		now:     start,
		created: make(chan *fakeStatusTimer, 32),
	}
}

func (c *fakeStatusClock) install(t *testing.T) {
	t.Helper()
	prevNow := statusNow
	prevNew := statusNewTimer
	statusNow = c.Now
	statusNewTimer = c.NewTimer
	t.Cleanup(func() {
		statusNow = prevNow
		statusNewTimer = prevNew
	})
}

func (c *fakeStatusClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeStatusClock) NewTimer(d time.Duration) statusTimer {
	c.mu.Lock()
	ft := &fakeStatusTimer{
		clock:  c,
		fireAt: c.now.Add(d),
		ch:     make(chan time.Time, 1),
	}
	c.timers = append(c.timers, ft)
	c.mu.Unlock()
	select {
	case c.created <- ft:
	default:
	}
	return ft
}

func (c *fakeStatusClock) waitTimer(t *testing.T) *fakeStatusTimer {
	t.Helper()
	select {
	case ft := <-c.created:
		return ft
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for status timer registration")
		return nil
	}
}

func (c *fakeStatusClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	var due []*fakeStatusTimer
	for _, ft := range c.timers {
		ft.mu.Lock()
		if !ft.stopped && !ft.fired && !now.Before(ft.fireAt) {
			ft.fired = true
			due = append(due, ft)
		}
		ft.mu.Unlock()
	}
	c.mu.Unlock()
	for _, ft := range due {
		ft.ch <- now
	}
}

func (ft *fakeStatusTimer) Chan() <-chan time.Time { return ft.ch }

func (ft *fakeStatusTimer) Stop() bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	wasActive := !ft.stopped && !ft.fired
	ft.stopped = true
	return wasActive
}

func (ft *fakeStatusTimer) isStopped() bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return ft.stopped
}

func newStatusTestEngine(now time.Time) *Engine {
	cfg := DefaultConfig("11111111-1111-4111-8111-111111111111", "agent-a")
	e := New(cfg, nil, nil, nil, nil, nil)
	power := true
	keyguard := false
	e.mu.Lock()
	e.deviceReady = true
	e.app = appState{
		InstanceID:     "app-1",
		Mode:           "virtual",
		ModeGeneration: "mg-1",
		ModeReady:      true,
		StopReady:      true,
		Notifications:  true,
		Background:     true,
		Power:          &power,
		Keyguard:       &keyguard,
		LastSync:       now,
	}
	e.mu.Unlock()
	return e
}

func TestStatusWithRequestValidation(t *testing.T) {
	e := newStatusTestEngine(time.Now())
	if _, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: -1, HasWaitMS: true}); err == nil || err.HTTPStatus != 422 {
		t.Fatalf("negative wait_ms: want 422, got %+v", err)
	}
	if _, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 5001, HasWaitMS: true}); err == nil || err.HTTPStatus != 422 {
		t.Fatalf("wait_ms>5000: want 422, got %+v", err)
	}
	if _, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{Reference: "O1234_1", HasRef: true, WaitMS: 1, HasWaitMS: true}); err == nil || err.HTTPStatus != 422 {
		t.Fatalf("O ref with positive wait_ms: want 422, got %+v", err)
	}
	if _, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{Reference: "X1234_1", HasRef: true}); err == nil || err.HTTPStatus != 422 {
		t.Fatalf("invalid ref prefix: want 422, got %+v", err)
	}
	// O ref with wait_ms == 0 is allowed.
	res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{Reference: "O1234_1", HasRef: true, WaitMS: 0, HasWaitMS: true})
	if err != nil {
		t.Fatalf("O ref with wait_ms=0 failed: %+v", err)
	}
	assertStatusRecoveryValid(t, res.Recovery)
	assertStatusRecoveryEqual(t, protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), msgStatusObsNotFound), res.Recovery)
}

type fakeDeadlineContext struct {
	context.Context
	deadline time.Time
}

func (c fakeDeadlineContext) Deadline() (time.Time, bool) { return c.deadline, true }

func TestStatusWaitControlSyncEscalation(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	t.Run("immediate returns W", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		e.app.LastSync = time.Time{}
		e.mu.Unlock()
		res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{})
		if err != nil {
			t.Fatalf("unexpected err: %+v", err)
		}
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""), res.Recovery)
	})

	t.Run("wait_ms=1 exhausted does NOT escalate to user", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		e.app.LastSync = time.Time{}
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 1, HasWaitMS: true})
			if err != nil {
				t.Errorf("unexpected err: %+v", err)
			}
			done <- res
		}()
		clk.waitTimer(t)
		clk.advance(time.Millisecond)
		res := <-done
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusShortWaitTransition), res.Recovery)
	})

	t.Run("wait_ms=3000 exhausted escalates to user", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		e.app.LastSync = time.Time{}
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
			if err != nil {
				t.Errorf("unexpected err: %+v", err)
			}
			done <- res
		}()
		clk.waitTimer(t)
		clk.advance(3 * time.Second)
		res := <-done
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryUser(msgStatusControlSyncUser), res.Recovery)
	})

	t.Run("device_locked returns user immediately without timer", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		locked := true
		e.mu.Lock()
		e.app.Keyguard = &locked
		e.mu.Unlock()

		res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
		if err != nil {
			t.Fatalf("unexpected err: %+v", err)
		}
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryUser(msgDeviceLocked), res.Recovery)
		select {
		case <-clk.created:
			t.Fatal("device_locked must not allocate a wait timer")
		default:
		}
	})

	t.Run("ctx deadline shorter than 3000ms does not escalate control_sync_pending", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		e.app.LastSync = time.Time{}
		e.mu.Unlock()

		ctx := fakeDeadlineContext{Context: context.Background(), deadline: t0.Add(500 * time.Millisecond)}
		done := make(chan *protocol.Result, 1)
		go func() {
			res, err := e.StatusWithRequest(ctx, "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
			if err != nil {
				t.Errorf("unexpected err: %+v", err)
			}
			done <- res
		}()
		ft := clk.waitTimer(t)
		if got := ft.fireAt.Sub(t0); got != 500*time.Millisecond {
			t.Fatalf("expected ctx-capped timer at 500ms, got %v", got)
		}
		clk.advance(500 * time.Millisecond)
		res := <-done
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusShortWaitTransition), res.Recovery)
	})

	t.Run("already finished P returns immediately without timer", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		opID := "P1234_77"
		e.mu.Lock()
		e.operations[opID] = &operationState{
			ID: opID, Agent: "agent-a", Kind: "start", State: OperationFinished,
			Outcome: OutcomeNotExecuted, Error: &protocol.Error{Code: protocol.CodeDeviceBusy},
		}
		e.mu.Unlock()

		res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{
			Reference: opID, HasRef: true, WaitMS: 5000, HasWaitMS: true,
		})
		if err != nil {
			t.Fatalf("unexpected err: %+v", err)
		}
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusReplayWaitReplaced), res.Recovery)
		select {
		case <-clk.created:
			t.Fatal("already finished P must not allocate a wait timer")
		default:
		}
	})
}

func TestStatusWaitSelfTransitionsAndHeartbeats(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	t.Run("heartbeat and unrelated broadcast do not exit wait", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		w1 := &workState{OperationID: "P1234_1", Agent: "agent-a"}
		e.work = w1
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
			if err != nil {
				t.Errorf("unexpected err: %+v", err)
			}
			done <- res
		}()
		clk.waitTimer(t)

		// Ordinary heartbeat and unrelated status broadcast.
		clk.advance(500 * time.Millisecond)
		e.mu.Lock()
		e.app.LastSync = clk.Now()
		e.broadcastStatusLocked()
		e.mu.Unlock()
		// A new timer should be armed for the remaining wait, not exit.
		clk.waitTimer(t)

		select {
		case res := <-done:
			t.Fatalf("wait exited prematurely on heartbeat: %+v", res)
		default:
		}

		// Now transition device_busy -> session_exists (own agent).
		e.mu.Lock()
		e.work = nil
		e.session = &sessionState{Origin: "P1234_2", Agent: "agent-a", State: SessionActive, Epoch: 1, StartedAt: clk.Now(), ExpiresAt: clk.Now().Add(time.Minute)}
		e.broadcastStatusLocked()
		e.mu.Unlock()

		res := <-done
		if res.CanStart == nil || *res.CanStart || res.BlockingCode != protocol.CodeSessionExists {
			t.Fatalf("expected session_exists transition, got %+v", res)
		}
		assertStatusRecoveryValid(t, res.Recovery)
		if res.Recovery != nil {
			t.Fatalf("own session_exists should omit recovery, got %+v", res.Recovery)
		}
	})

	t.Run("same blocking code device_busy with work owner swap exits immediately", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		e.work = &workState{OperationID: "P1234_1", Agent: "agent-a"}
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
			done <- res
		}()
		clk.waitTimer(t)

		e.mu.Lock()
		e.work = &workState{OperationID: "P1234_2", Agent: "agent-b"}
		e.broadcastStatusLocked()
		e.mu.Unlock()

		res := <-done
		if res.BlockingCode != protocol.CodeDeviceBusy {
			t.Fatalf("expected device_busy, got %q", res.BlockingCode)
		}
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusWorkWaited), res.Recovery)
	})

	t.Run("pure time boundary wakes revoked work handover expiry", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		e.work = &workState{OperationID: "P1234_1", Agent: "agent-a", Revoked: true, RevokedAt: t0.Add(-4 * time.Second)}
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
			done <- res
		}()
		ft := clk.waitTimer(t)
		// Boundary timer should be scheduled for 1s (handover left), not 3s.
		if got := ft.fireAt.Sub(t0); got != time.Second {
			t.Fatalf("expected handover boundary timer at 1s, got %v", got)
		}
		clk.advance(time.Second)

		res := <-done
		if res.CanStart == nil || !*res.CanStart {
			t.Fatalf("expected can_start=true after handover expiry, got %+v", res)
		}
		if res.Recovery != nil {
			t.Fatalf("expected nil recovery, got %+v", res.Recovery)
		}
	})

	t.Run("STOP followed immediately by new sync still returns T via stopEventSeq", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		e.mu.Lock()
		e.work = &workState{OperationID: "P1234_1", Agent: "agent-a"}
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
			done <- res
		}()
		clk.waitTimer(t)

		// STOP arrives, clears work, bumps stopEventSeq, AND a new sync arrives
		// clearing stopPending before the waiter goroutine resumes.
		e.mu.Lock()
		e.stopEventSeq++
		e.work = nil
		e.app.StopPending = nil
		e.app.LastSync = clk.Now().Add(time.Second)
		e.broadcastStatusLocked()
		e.mu.Unlock()

		res := <-done
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryStop(""), res.Recovery)
	})
}

func TestStatusWaitOpLifecycleAndRules(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	t.Run("5000ms running op phase change does not exit; exhaustion returns C", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		origExpiry := t0.Add(time.Minute)
		opID := "P1234_1"
		e.mu.Lock()
		sess := &sessionState{
			Origin: opID, Agent: "agent-a", State: SessionActive, Epoch: 1,
			AppInstanceID: "app-1", Mode: "virtual", ModeGeneration: "mg-1",
			StartedAt: t0, ExpiresAt: origExpiry,
		}
		op := &operationState{
			ID: opID, Agent: "agent-a", Kind: "act", State: OperationRunning,
			Phase: "queued", SessionOrigin: opID, CreatedAt: t0,
		}
		e.session = sess
		e.operations[opID] = op
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{
				Reference: opID, HasRef: true, WaitMS: 5000, HasWaitMS: true,
			})
			if err != nil {
				t.Errorf("unexpected err: %+v", err)
			}
			done <- res
		}()
		clk.waitTimer(t)

		// Lease was renewed ONCE at entry.
		e.mu.Lock()
		renewedExpiry := e.session.ExpiresAt
		if !renewedExpiry.After(origExpiry) {
			e.mu.Unlock()
			t.Fatalf("expected entry renew: orig=%v renewed=%v", origExpiry, renewedExpiry)
		}
		// Change phase only (still running) -> must NOT exit.
		op.Phase = "capturing"
		e.broadcastStatusLocked()
		e.mu.Unlock()
		clk.waitTimer(t)

		select {
		case res := <-done:
			t.Fatalf("wait exited on phase-only change: %+v", res)
		default:
		}

		// Exhaust 5000ms budget -> returns C, no second renewal.
		clk.advance(5 * time.Second)
		res := <-done
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusRunningWaited), res.Recovery)
		e.mu.Lock()
		if !e.session.ExpiresAt.Equal(renewedExpiry) {
			t.Fatalf("session renewed during wait loop: entry=%v final=%v", renewedExpiry, e.session.ExpiresAt)
		}
		e.mu.Unlock()
	})

	t.Run("running to finished with cleanup pending exits immediately (single stage)", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		opID := "P1234_2"
		e.mu.Lock()
		sess := &sessionState{
			Origin: opID, Agent: "agent-a", State: SessionActive, Epoch: 1,
			AppInstanceID: "app-1", Mode: "virtual", ModeGeneration: "mg-1",
			StartedAt: t0, ExpiresAt: t0.Add(time.Minute),
		}
		op := &operationState{
			ID: opID, Agent: "agent-a", Kind: "end", State: OperationRunning,
			Phase: "ending", SessionOrigin: opID, CreatedAt: t0,
		}
		e.session = sess
		e.operations[opID] = op
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{
				Reference: opID, HasRef: true, WaitMS: 5000, HasWaitMS: true,
			})
			done <- res
		}()
		clk.waitTimer(t)

		e.mu.Lock()
		sess.State = SessionEnded
		sess.Reason = "client_end"
		sess.EndedAt = clk.Now()
		e.cleanup = &cleanupState{State: protocol.CleanupPending, StartedAt: clk.Now()}
		op.State = OperationFinished
		op.Outcome = OutcomeExecuted
		e.broadcastStatusLocked()
		e.mu.Unlock()

		res := <-done
		if res.OperationState != OperationFinished {
			t.Fatalf("expected finished, got %q", res.OperationState)
		}
		if res.Cleanup == nil || res.Cleanup.State != protocol.CleanupPending {
			t.Fatalf("expected cleanup pending, got %+v", res.Cleanup)
		}
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusCleanupWaited), res.Recovery)
	})

	t.Run("pending to unconfirmed exits immediately and omits recovery", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		opID := "P1234_3"
		e.mu.Lock()
		sess := &sessionState{
			Origin: opID, Agent: "agent-a", State: SessionEnded, Reason: "client_end",
			Epoch: 1, StartedAt: t0, EndedAt: t0,
		}
		op := &operationState{
			ID: opID, Agent: "agent-a", Kind: "end", State: OperationFinished,
			Outcome: OutcomeExecuted, SessionOrigin: opID, CreatedAt: t0,
		}
		e.session = sess
		e.cleanup = &cleanupState{State: protocol.CleanupPending, StartedAt: t0}
		e.operations[opID] = op
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{
				Reference: opID, HasRef: true, WaitMS: 5000, HasWaitMS: true,
			})
			done <- res
		}()
		clk.waitTimer(t)

		e.mu.Lock()
		e.cleanup.State = protocol.CleanupUnconfirmed
		e.broadcastStatusLocked()
		e.mu.Unlock()

		res := <-done
		assertStatusRecoveryValid(t, res.Recovery)
		if res.Recovery != nil {
			t.Fatalf("expected nil recovery for unconfirmed cleanup, got %+v", res.Recovery)
		}
	})

	t.Run("eviction during wait returns Rule 1 and never rebinds", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		opID := "P1234_4"
		e.mu.Lock()
		op := &operationState{ID: opID, Agent: "agent-a", Kind: "act", State: OperationRunning, CreatedAt: t0}
		e.operations[opID] = op
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{
				Reference: opID, HasRef: true, WaitMS: 5000, HasWaitMS: true,
			})
			done <- res
		}()
		clk.waitTimer(t)

		// Replace entry under same key -> pinned op was evicted.
		e.mu.Lock()
		e.operations[opID] = &operationState{ID: opID, Agent: "agent-a", Kind: "start", State: OperationFinished, Outcome: OutcomeExecuted}
		e.broadcastStatusLocked()
		e.mu.Unlock()

		res := <-done
		if res.Error == nil || res.Error.Code != protocol.CodeOperationUnknown {
			t.Fatalf("expected operation_unknown on eviction, got %+v", res)
		}
		assertStatusRecoveryValid(t, res.Recovery)
		assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusUnknownOp), res.Recovery)
	})

	t.Run("unrelated later STOP does not mark ended independent op as T", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		oldOrigin := "P1234_10"
		oldCleanup := &cleanupState{State: protocol.CleanupPending, StartedAt: t0}
		e.mu.Lock()
		oldSess := &sessionState{
			Origin: oldOrigin, Agent: "agent-a", State: SessionEnded, Reason: "client_end",
			Epoch: 1, StartedAt: t0, EndedAt: t0,
		}
		e.retired = []*retiredState{{session: oldSess, cleanup: oldCleanup}}
		e.session = &sessionState{
			Origin: "P1234_20", Agent: "agent-b", State: SessionActive, Epoch: 2,
			StartedAt: t0, ExpiresAt: t0.Add(time.Minute),
		}
		e.operations[oldOrigin] = &operationState{
			ID: oldOrigin, Agent: "agent-a", Kind: "end", State: OperationFinished,
			Outcome: OutcomeExecuted, SessionOrigin: oldOrigin, CreatedAt: t0,
		}
		e.mu.Unlock()

		done := make(chan *protocol.Result, 1)
		go func() {
			res, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{
				Reference: oldOrigin, HasRef: true, WaitMS: 5000, HasWaitMS: true,
			})
			done <- res
		}()
		clk.waitTimer(t)

		// Unrelated session stops.
		e.mu.Lock()
		e.stopEventSeq++
		e.session.StoppedByUser = true
		e.session.Reason = "user_stop"
		e.session.State = SessionEnded
		e.broadcastStatusLocked()
		e.mu.Unlock()

		// Must NOT exit with T; still waiting on old cleanup until it settles.
		clk.waitTimer(t)
		select {
		case res := <-done:
			t.Fatalf("unrelated STOP prematurely terminated wait: %+v", res)
		default:
		}

		e.mu.Lock()
		oldCleanup.State = protocol.CleanupComplete
		e.broadcastStatusLocked()
		e.mu.Unlock()

		res := <-done
		if res.Recovery != nil {
			t.Fatalf("expected nil recovery after old cleanup completes, got %+v", res.Recovery)
		}
	})

	t.Run("context cancel releases timer without closing or ending queried P", func(t *testing.T) {
		clk := newFakeStatusClock(t0)
		clk.install(t)
		e := newStatusTestEngine(t0)
		opID := "P1234_5"
		e.mu.Lock()
		op := &operationState{ID: opID, Agent: "agent-a", Kind: "act", State: OperationRunning, CreatedAt: t0}
		e.operations[opID] = op
		e.mu.Unlock()

		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan *protocol.APIError, 1)
		go func() {
			_, err := e.StatusWithRequest(ctx, "agent-a", &protocol.StatusRequest{
				Reference: opID, HasRef: true, WaitMS: 5000, HasWaitMS: true,
			})
			errCh <- err
		}()
		ft := clk.waitTimer(t)
		cancel()

		apiErr := <-errCh
		if apiErr == nil || apiErr.Code != protocol.CodeRequestClosed {
			t.Fatalf("expected request_closed on cancel, got %+v", apiErr)
		}
		if !ft.isStopped() {
			t.Fatal("expected timer stopped on cancel")
		}
		e.mu.Lock()
		if op.State != OperationRunning {
			t.Fatalf("cancel must not mutate queried op state, got %q", op.State)
		}
		e.mu.Unlock()
	})
}

func TestStatusWaitMultipleWaitersAndConcurrentViews(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	clk := newFakeStatusClock(t0)
	clk.install(t)
	e := newStatusTestEngine(t0)

	// Start 4 concurrent waiters on device_busy.
	e.mu.Lock()
	e.work = &workState{OperationID: "P1234_1", Agent: "agent-a"}
	e.mu.Unlock()

	const n = 4
	results := make(chan *protocol.Result, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for range n {
		go func() {
			defer wg.Done()
			res, err := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{WaitMS: 3000, HasWaitMS: true})
			if err != nil {
				t.Errorf("unexpected err: %+v", err)
			}
			results <- res
		}()
	}
	for range n {
		clk.waitTimer(t)
	}

	e.mu.Lock()
	e.work = nil
	e.broadcastStatusLocked()
	e.mu.Unlock()

	wg.Wait()
	close(results)
	for res := range results {
		if res.CanStart == nil || !*res.CanStart {
			t.Fatalf("expected all waiters to see can_start=true, got %+v", res)
		}
	}

	// Verify wait_ms=1 contrast: finished start busy vs found op with operation_unknown vs missing P.
	e.mu.Lock()
	e.operations["P1234_10"] = &operationState{
		ID: "P1234_10", Agent: "agent-a", Kind: "start", State: OperationFinished,
		Outcome: OutcomeNotExecuted, Error: &protocol.Error{Code: protocol.CodeDeviceBusy},
	}
	e.operations["P1234_11"] = &operationState{
		ID: "P1234_11", Agent: "agent-a", Kind: "observe", State: OperationFinished,
		Outcome: OutcomeNotExecuted, Error: &protocol.Error{Code: protocol.CodeOperationUnknown},
	}
	e.mu.Unlock()

	rBusy, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{Reference: "P1234_10", HasRef: true, WaitMS: 1, HasWaitMS: true})
	assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusReplayWaitReplaced), rBusy.Recovery)

	rUnknownHist, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{Reference: "P1234_11", HasRef: true, WaitMS: 1, HasWaitMS: true})
	assertStatusRecoveryEqual(t, protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""), rUnknownHist.Recovery)

	rMissing, _ := e.StatusWithRequest(context.Background(), "agent-a", &protocol.StatusRequest{Reference: "P1234_99", HasRef: true, WaitMS: 1, HasWaitMS: true})
	assertStatusRecoveryEqual(t, protocol.RecoveryCheckMessage(msgStatusUnknownOp), rMissing.Recovery)
}

func TestStatusOperationLiveObservationStates(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	clk := newFakeStatusClock(t0)
	clk.install(t)
	e := newStatusTestEngine(t0)

	s := "P1234_1"
	p := "P1234_2"
	e.mu.Lock()
	sess := &sessionState{
		Origin: s, Agent: "agent-a", State: SessionActive, Epoch: 1,
		AppInstanceID: "app-1", Mode: "virtual", ModeGeneration: "mg-1",
		Display: device.Display{ID: 10, Generation: "dg-1"},
		StartedAt: t0, ExpiresAt: t0.Add(time.Minute),
	}
	obs := &observationState{
		ID: "O1234_1", Origin: s, Agent: "agent-a", SessionEpoch: 1,
		DisplayID: 10, DisplayGeneration: "dg-1", Status: ObservationReady,
		CapturedAt: t0, ActionableUntil: t0.Add(time.Minute),
	}
	e.session = sess
	e.current = obs
	e.observations[obs.ID] = obs
	e.operations[s] = &operationState{ID: s, Agent: "agent-a", Kind: "start", State: OperationFinished, Outcome: OutcomeExecuted, SessionOrigin: s}
	e.operations[p] = &operationState{ID: p, Agent: "agent-a", Kind: "act", State: OperationFinished, Outcome: OutcomeExecuted, SessionOrigin: s}
	e.mu.Unlock()

	// 1. Newer effective O exists -> nil.
	res, _ := e.Status("agent-a", p)
	if res.Recovery != nil {
		t.Fatalf("expected nil with effective O, got %+v", res.Recovery)
	}

	// 2. Current O expired -> Rule 8 O(s).
	e.mu.Lock()
	obs.Status = ObservationExpired
	e.mu.Unlock()
	res, _ = e.Status("agent-a", p)
	assertStatusRecoveryValid(t, res.Recovery)
	assertStatusRecoveryEqual(t, protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(s), ""), res.Recovery)

	// 3. Current O claimed -> AnyInFlightWorkOrClaim omits O(s).
	e.mu.Lock()
	obs.Status = ObservationClaimed
	e.mu.Unlock()
	res, _ = e.Status("agent-a", p)
	if res.Recovery != nil {
		t.Fatalf("expected nil when current O is claimed, got %+v", res.Recovery)
	}

	// 4. Session just replaced -> Rule 6 normal completion omits recovery.
	e.mu.Lock()
	e.retired = []*retiredState{{session: &sessionState{
		Origin: s, Agent: "agent-a", State: SessionEnded, Reason: "client_end",
		Epoch: 1, StartedAt: t0, EndedAt: t0,
	}}}
	e.session = &sessionState{
		Origin: "P1234_3", Agent: "agent-a", State: SessionActive, Epoch: 2,
		AppInstanceID: "app-1", Mode: "virtual", ModeGeneration: "mg-1",
		StartedAt: t0, ExpiresAt: t0.Add(time.Minute),
	}
	e.current = nil
	e.mu.Unlock()
	res, _ = e.Status("agent-a", p)
	if res.Recovery != nil {
		t.Fatalf("expected nil after session replacement, got %+v", res.Recovery)
	}
}
