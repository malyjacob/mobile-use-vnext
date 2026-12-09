package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// keyWork installs one live act work record for a direct revalidation call.
func keyWork(t *testing.T, h *harness, agent string) *workState {
	t.Helper()
	ctx, cancel := context.WithCancel(generationContextFor(h.engine))
	work := &workState{
		OperationID: "Pkey", Agent: agent, Kind: WorkAct, Phase: "act.revalidate",
		SessionEpoch: h.engine.session.Epoch, Start: time.Now(),
		Ctx: ctx, Cancel: cancel,
	}
	h.engine.mu.Lock()
	h.engine.work = work
	h.engine.mu.Unlock()
	t.Cleanup(func() {
		cancel()
		h.engine.mu.Lock()
		if h.engine.work == work {
			h.engine.work = nil
		}
		h.engine.mu.Unlock()
	})
	return work
}

func currentObservation(h *harness, observationID string) *observationState {
	h.t.Helper()
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	obs := h.engine.observations[observationID]
	if obs == nil {
		h.t.Fatalf("observation %s missing", observationID)
	}
	return obs
}

// TestActKeyRevalidationReadsNoTree proves the normal key path performs zero
// hierarchy reads before dispatch. The reverse control is the old full
// revalidation, which increments captureCalls here.
func TestActKeyRevalidationReadsNoTree(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	obs := currentObservation(h, start.Observation.ID)
	work := keyWork(t, h, "agent")

	h.device.mu.Lock()
	before := h.device.captureCalls
	h.device.mu.Unlock()
	_, frame, _, apiErr := h.engine.revalidateKeyTarget(work, obs)
	if apiErr != nil {
		t.Fatalf("revalidateKeyTarget: %+v", apiErr)
	}
	if frame != nil {
		t.Fatalf("key revalidation returned a frame: %+v", frame)
	}
	h.device.mu.Lock()
	after := h.device.captureCalls
	h.device.mu.Unlock()
	if after != before {
		t.Fatalf("key revalidation read %d hierarchy frames", after-before)
	}
	if probes := h.device.probeCount(); probes < 2 {
		t.Fatalf("probe calls=%d, want the live display probe", probes)
	}
}

// TestActKeyRevalidationKeepsFullRevalidationForOtherActions is the second
// reverse control: tap still pays for the fresh frame.
func TestActKeyRevalidationKeepsFullRevalidationForOtherActions(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	work := keyWork(t, h, "agent")
	obs := currentObservation(h, start.Observation.ID)

	h.device.mu.Lock()
	before := h.device.captureCalls
	h.device.mu.Unlock()
	operation := &protocol.Operation{Type: "tap"}
	_, _, _, _ = h.engine.revalidateActTarget(work, obs, operation, nil, nil, 1)
	h.device.mu.Lock()
	after := h.device.captureCalls
	h.device.mu.Unlock()
	if after <= before {
		t.Fatal("tap revalidation must still read a fresh frame")
	}
}

// TestActKeyRevalidationDeliversForegroundEvidence proves only a changed
// foreground pays for one evidence frame.
func TestActKeyRevalidationDeliversForegroundEvidence(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	obs := currentObservation(h, start.Observation.ID)
	work := keyWork(t, h, "agent")
	h.device.foreground = &device.Foreground{
		State: device.ForegroundPresent, Package: "com.other", TaskID: intPtr(43),
	}

	h.device.mu.Lock()
	before := h.device.captureCalls
	h.device.mu.Unlock()
	fresh, _, _, apiErr := h.engine.revalidateKeyTarget(work, obs)
	if apiErr == nil || apiErr.Code != protocol.CodeForegroundChanged {
		t.Fatalf("code=%q err=%+v", apiErr.Code, apiErr)
	}
	if fresh == nil {
		t.Fatal("foreground_changed must deliver the evidence frame")
	}
	h.device.mu.Lock()
	after := h.device.captureCalls
	h.device.mu.Unlock()
	if after-before != 1 {
		t.Fatalf("evidence frames=%d, want one", after-before)
	}
}

// TestActKeyRevalidationSkipsEvidenceForUnknownForeground proves an unreadable
// foreground never pays for a tree it cannot deliver.
func TestActKeyRevalidationSkipsEvidenceForUnknownForeground(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	obs := currentObservation(h, start.Observation.ID)
	work := keyWork(t, h, "agent")
	h.device.foreground = &device.Foreground{
		State: device.ForegroundUnknown, Reason: "timeout",
	}
	h.engine.mu.Lock()
	obs.Foreground = device.Foreground{State: device.ForegroundUnknown}
	h.engine.mu.Unlock()

	h.device.mu.Lock()
	before := h.device.captureCalls
	h.device.mu.Unlock()
	fresh, _, _, apiErr := h.engine.revalidateKeyTarget(work, obs)
	if apiErr == nil || apiErr.Code != protocol.CodeForegroundUnknown {
		t.Fatalf("code=%q err=%+v", apiErr.Code, apiErr)
	}
	if fresh != nil {
		t.Fatal("foreground_unknown must not deliver a frame")
	}
	h.device.mu.Lock()
	after := h.device.captureCalls
	h.device.mu.Unlock()
	if after != before {
		t.Fatalf("foreground_unknown read %d frames", after-before)
	}
}

// TestActKeyRevalidationRejectsControlUiOnVirtualDisplay proves the virtual
// display foreground gate still runs before any dispatch.
func TestActKeyRevalidationRejectsControlUiOnVirtualDisplay(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	obs := currentObservation(h, start.Observation.ID)
	work := keyWork(t, h, "agent")
	h.device.foreground = &device.Foreground{
		State: device.ForegroundPresent, Package: h.engine.cfg.ControlPackage,
	}
	_, _, _, apiErr := h.engine.revalidateKeyTarget(work, obs)
	if apiErr == nil || apiErr.Code != "control_ui_on_virtual_display" {
		t.Fatalf("code=%q err=%+v", apiErr.Code, apiErr)
	}
}

// TestActKeyStopDuringEvidenceCaptureIsStopped proves a STOP that lands during
// the evidence read wins over the foreground rejection.
func TestActKeyStopDuringEvidenceCaptureIsStopped(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	obs := currentObservation(h, start.Observation.ID)
	work := keyWork(t, h, "agent")
	h.device.foreground = &device.Foreground{
		State: device.ForegroundPresent, Package: "com.other",
	}
	h.device.captureSteps = []captureStep{func(f *fakeDevice, display device.Display) (device.Capture, error) {
		work.Cancel()
		return f.captureLocked(display)
	}}
	_, _, _, apiErr := h.engine.revalidateKeyTarget(work, obs)
	if apiErr == nil || apiErr.Code != protocol.CodeStopped {
		t.Fatalf("code=%q err=%+v", apiErr.Code, apiErr)
	}
}

// TestActKeyDispatchesWithoutPreDispatchCapture is the production-path reverse
// control: every hierarchy read of the whole Act call happens after the key was
// dispatched. Routing key back through the full revalidation makes the first
// capture occur with no recorded key and fails this test.
func TestActKeyDispatchesWithoutPreDispatchCapture(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	preDispatch := 0
	h.device.captureSteps = []captureStep{
		func(f *fakeDevice, display device.Display) (device.Capture, error) {
			if len(f.keys) == 0 {
				preDispatch++
			}
			return f.captureLocked(display)
		},
	}
	result, apiErr := h.engine.Act(context.Background(), "agent", "Pkeydispatch",
		&protocol.ActRequest{Reference: start.Observation.ID,
			Operation: protocol.Operation{Type: "key", Key: "DPAD_RIGHT"}})
	if apiErr != nil {
		t.Fatalf("act rejected: %+v", apiErr)
	}
	if result == nil || result.Outcome != OutcomeExecuted {
		t.Fatalf("result = %+v, want executed", result)
	}
	if preDispatch != 0 {
		t.Fatalf("%d hierarchy reads happened before the key dispatch", preDispatch)
	}
	if len(h.device.keys) != 1 || h.device.keys[0] != "DPAD_RIGHT" {
		t.Fatalf("device keys = %v", h.device.keys)
	}
	if result.Observation == nil || result.Observation.Tree == nil {
		t.Fatalf("post observation missing: %+v", result.Observation)
	}
}
