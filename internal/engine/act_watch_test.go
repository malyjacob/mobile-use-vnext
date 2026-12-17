package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// actWatchRequest builds one ref tap act that also asks for the post-action
// burst.
func actWatchRequest(t *testing.T, h *harness, observationID, ref string,
	fps float64, frames int) *protocol.ActRequest {
	t.Helper()
	request := h.tapRefRequest(t, observationID, ref)
	request.Watch = &protocol.ActWatchOptions{
		FPS: fps, HasFPS: fps != 0, Frames: frames, HasFrames: frames != 0,
	}
	return request
}

// TestActWatchSamplesBeforeTreeAndDeliversBoth proves the dispatch order and
// the first-delivery shape: action confirmation, burst image reads, then the
// post-observation tree. Moving the burst after the tree makes the ordering
// assertion fail.
func TestActWatchSamplesBeforeTreeAndDeliversBoth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		if button == nil {
			t.Fatal("button not found in tree")
		}
		capturesBefore := h.device.captureCount()
		var capturesAtFirstImage int
		dev.read = func(_ context.Context, call int) (device.ImageSource, error) {
			if call == 1 {
				capturesAtFirstImage = h.device.captureCount()
			}
			return device.ImageSource{CapturedAt: time.Now()}, nil
		}
		h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
			if q.Track == "renderer" && dev.calls != 3 {
				t.Fatal("post sample before end of burst")
			}
			return syntheticVisual(q), nil
		})
		result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 3))
		requireChanges(t, result.Observation, "unchanged", "unchanged")

		if result.Outcome != OutcomeExecuted || result.Error != nil {
			t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
		}
		if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchComplete ||
			result.ActWatch.Summary == nil {
			t.Fatalf("act_watch = %+v", result.ActWatch)
		}
		summary := result.ActWatch.Summary
		if summary.FPS != 2 || summary.RequestedFrames != 3 || summary.CapturedFrames != 3 ||
			summary.DroppedFrames != 0 || len(summary.FrameOffsetsMS) != 3 || dev.calls != 3 {
			t.Fatalf("summary=%+v calls=%d", summary, dev.calls)
		}
		if result.ActWatch.CaptureStartAfterActionMS == nil || *result.ActWatch.CaptureStartAfterActionMS < 0 ||
			result.ActWatch.CaptureToObservationMS == nil || *result.ActWatch.CaptureToObservationMS < 0 {
			t.Fatalf("act_watch timing = %+v", result.ActWatch)
		}
		if result.Image == nil || !result.Image.ReadOnly || result.Image.Base64 == "" ||
			result.Image.MediaType != "image/jpeg" || result.Image.Screen == nil {
			t.Fatalf("storyboard image = %+v", result.Image)
		}
		if result.Observation == nil || result.Observation.Status != "complete" ||
			result.Observation.ID == "" || result.Observation.ID == ref {
			t.Fatalf("final observation = %+v", result.Observation)
		}
		if len(h.device.taps) != 1 {
			t.Fatalf("taps = %d", len(h.device.taps))
		}
		// The first image read must happen after the single revalidation capture
		// and before every post-observation tree read.
		if capturesAtFirstImage != capturesBefore+1 {
			t.Fatalf("captures at first image = %d, want %d (before the post tree)",
				capturesAtFirstImage-capturesBefore, 1)
		}
		if h.device.captureCount() <= capturesAtFirstImage {
			t.Fatal("no post-observation tree read happened after the burst")
		}
		if got := dev.calls; got != summary.CapturedFrames {
			t.Fatalf("image calls = %d", got)
		}

		// Duplicate P and status(P) replay the bounded fact without the image.
		for _, replay := range []func() *protocol.Result{
			func() *protocol.Result {
				return h.actWith(t, result.OperationID, actWatchRequest(t, h, ref, button.Ref, 2, 3))
			},
			func() *protocol.Result {
				status, err := h.engine.Status("agent", result.OperationID)
				if err != nil {
					t.Fatal(err)
				}
				return status
			},
		} {
			got := replay()
			if got.Image != nil || got.ActWatch == nil || got.ActWatch.Status != protocol.ActWatchComplete ||
				got.ActWatch.Summary == nil || len(got.ActWatch.Summary.FrameOffsetsMS) != 3 {
				t.Fatalf("replay = %+v act_watch = %+v", got, got.ActWatch)
			}
		}
		if dev.calls != 3 {
			t.Fatal("replay sampled more frames")
		}
	})
}

// TestActWatchNotStartedWhenTheActionIsRejected proves a rejected action keeps
// its own delivery and never starts the burst.
func TestActWatchNotStartedWhenTheActionIsRejected(t *testing.T) {
	h, dev, _, ref := newWatchHarness(t)
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("button not found in tree")
	}
	h.device.scriptCaptures(markerCapture("OK-changed"))
	result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 2))
	if result.Outcome != OutcomeNotExecuted || result.Error == nil ||
		result.Error.Code != protocol.CodeTargetChanged {
		t.Fatalf("result = %+v", result)
	}
	if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchNotStarted ||
		result.Image != nil || dev.calls != 0 {
		t.Fatalf("act_watch = %+v calls=%d image=%+v", result.ActWatch, dev.calls, result.Image)
	}
	if len(h.device.taps) != 0 {
		t.Fatalf("rejected action dispatched taps: %v", h.device.taps)
	}
}

// TestActWatchAndImageAreMutuallyExclusive proves the request rejection happens
// before any operation registration.
func TestActWatchAndImageAreMutuallyExclusive(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	request := actWatchRequest(t, h, start.Observation.ID, "n1", 0, 0)
	request.Image = true
	result, apiErr := h.engine.Act(context.Background(), "agent", "Pbad", request)
	if apiErr == nil || apiErr.Code != protocol.CodeInvalidRequest || apiErr.HTTPStatus != 422 {
		t.Fatalf("apiErr = %+v", apiErr)
	}
	if result != nil {
		t.Fatalf("result = %+v", result)
	}
	if _, registered := h.engine.operations["Pbad"]; registered {
		t.Fatal("mutually exclusive request registered an operation")
	}
}

// TestActWatchFailureKeepsActionAndTree proves the burst failure is reported
// separately: the action stays executed and the final tree still publishes.
func TestActWatchFailureKeepsActionAndTree(t *testing.T) {
	h, dev, _, ref := newWatchHarness(t)
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("button not found in tree")
	}
	dev.read = func(context.Context, int) (device.ImageSource, error) {
		return device.ImageSource{}, errImageUnavailable
	}
	result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 3))

	if result.Outcome != OutcomeExecuted || result.Error != nil ||
		result.Observation == nil || result.Observation.Status != "complete" ||
		result.Image != nil {
		t.Fatalf("result = %+v", result)
	}
	if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchFailed ||
		result.ActWatch.Error == nil || result.ActWatch.Error.Code != protocol.CodeImageCapture {
		t.Fatalf("act_watch = %+v", result.ActWatch)
	}
}

// TestActWatchTreeFailureKeepsStoryboard proves the storyboard survives a
// failed post-observation tree; the action outcome stays executed.
func TestActWatchTreeFailureKeepsStoryboard(t *testing.T) {
	h, _, _, ref := newWatchHarness(t)
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("button not found in tree")
	}
	normal := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		return f.captureLocked(display)
	}
	h.device.scriptCaptures(normal, failingCapture())
	h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
		return syntheticVisual(q), nil
	})
	result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 3))
	requireChanges(t, result.Observation, "", "")
	if result.Outcome != OutcomeExecuted || result.Error != nil {
		t.Fatalf("result = %+v", result)
	}
	if result.Observation == nil || result.Observation.Status != "failed" {
		t.Fatalf("observation = %+v", result.Observation)
	}
	if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchComplete ||
		result.Image == nil || result.Image.Base64 == "" {
		t.Fatalf("act_watch = %+v image = %+v", result.ActWatch, result.Image)
	}
}

// TestActWatchRevocationFreezesAcceptedBurst proves an accepted burst closed by
// STOP reports control_revoked and never delivers the storyboard.
func TestActWatchRevocationFreezesAcceptedBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		if button == nil {
			t.Fatal("button not found in tree")
		}
		dev.read = func(_ context.Context, call int) (device.ImageSource, error) {
			if call == 1 {
				if _, apiErr := h.engine.End("agent", "Pend", ref); apiErr != nil {
					t.Fatalf("end: %v", apiErr)
				}
			}
			return device.ImageSource{CapturedAt: time.Now()}, nil
		}
		result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 2))
		if result.Outcome != OutcomeExecuted || result.Error != nil ||
			result.Image != nil || result.Observation != nil {
			t.Fatalf("result = %+v", result)
		}
		if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchFailed ||
			result.ActWatch.Error == nil || result.ActWatch.Error.Code != protocol.CodeStopped {
			t.Fatalf("act_watch = %+v", result.ActWatch)
		}
	})
}

// TestActWatchWorkDeadlineFreezesCombined covers both orders of the combined
// act freeze: the clock detaching the work and the handler noticing its own
// expired context. Both project the same executed/work_deadline result with the
// accepted burst reported as the post-phase timeout.
func TestActWatchWorkDeadlineFreezesCombined(t *testing.T) {
	for _, clock := range []bool{true, false} {
		t.Run(map[bool]string{true: "clock", false: "handler"}[clock], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var h *harness
				var ref string
				if clock {
					h = newHarness(t)
					h.engine.dev = &watchTestDevice{Device: h.device}
					h.engine.watchEncoder = &watchTestEncoder{Encoder: imaging.NewEncoder(imaging.Policy{MaxLongSide: 256})}
					h.engine.cfg.WorkTimeout = time.Second
					ref = h.startSession().Observation.ID
				} else {
					h, _, _, ref = newWatchHarness(t)
					h.engine.cfg.WorkTimeout = time.Second
				}
				button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
				if button == nil {
					t.Fatal("button not found in tree")
				}
				// First tree read revalidates the tap, the burst fits its
				// sub-deadline, and the post-observation read blocks until the
				// work deadline.
				normal := func(f *fakeDevice, display device.Display) (device.Capture, error) {
					return f.captureLocked(display)
				}
				slow := func(f *fakeDevice, display device.Display) (device.Capture, error) {
					time.Sleep(30 * time.Second)
					return f.captureLocked(display)
				}
				h.device.scriptCaptures(normal, slow)
				result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 2))
				if result.Outcome != OutcomeExecuted || result.Phase != "work_deadline" ||
					result.Error != nil || result.Observation != nil || result.Image != nil {
					t.Fatalf("frozen result = %+v", result)
				}
				if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchFailed ||
					result.ActWatch.Error == nil || result.ActWatch.Error.Code != protocol.CodeImageCapture {
					t.Fatalf("act_watch = %+v", result.ActWatch)
				}
				if result.Recovery == nil || result.Recovery.Entry != protocol.RecoveryEntryObserve ||
					result.Recovery.Reference != protocol.RecoveryReferenceP {
					t.Fatalf("recovery = %+v", result.Recovery)
				}
				status, err := h.engine.Status("agent", result.OperationID)
				if err != nil {
					t.Fatal(err)
				}
				if status.Outcome != OutcomeExecuted || status.Phase != "work_deadline" ||
					status.Error != nil || status.Image != nil || status.Observation != nil ||
					status.ActWatch == nil || status.ActWatch.Status != protocol.ActWatchFailed {
					t.Fatalf("status(P) = %+v", status)
				}
			})
		})
	}
}

// TestActWatchSubDeadlineRejectsAnUnfittingPlan proves the post-probe plan
// re-check: a window that cannot fit before the original work deadline fails
// only the burst and still publishes the final tree.
func TestActWatchSubDeadlineRejectsAnUnfittingPlan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		h.engine.cfg.WorkTimeout = time.Second
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		if button == nil {
			t.Fatal("button not found in tree")
		}
		result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 0.5, 12))
		if result.Outcome != OutcomeExecuted || result.Error != nil ||
			result.Observation == nil || result.Observation.Status != "complete" {
			t.Fatalf("result = %+v", result)
		}
		if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchFailed ||
			result.ActWatch.Error == nil || result.ActWatch.Error.Code != protocol.CodeImageCapture ||
			result.ActWatch.CaptureStartAfterActionMS != nil || result.Image != nil || dev.calls != 0 {
			t.Fatalf("act_watch = %+v calls=%d image=%+v", result.ActWatch, dev.calls, result.Image)
		}
	})
}

// TestActWatchAgeGateDropsAStaleCandidate proves the final CaptureMaxAge gate:
// a storyboard whose last frame is older than the fixed age fails without an
// image while the newer final tree publishes normally.
func TestActWatchAgeGateDropsAStaleCandidate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _, ref := newWatchHarness(t)
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		if button == nil {
			t.Fatal("button not found in tree")
		}
		normal := func(f *fakeDevice, display device.Display) (device.Capture, error) {
			return f.captureLocked(display)
		}
		slow := func(f *fakeDevice, display device.Display) (device.Capture, error) {
			time.Sleep(16 * time.Second)
			return f.captureLocked(display)
		}
		h.device.scriptCaptures(normal, slow, normal)
		result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 2))
		if result.Outcome != OutcomeExecuted || result.Error != nil ||
			result.Observation == nil || result.Observation.Status != "complete" ||
			result.Image != nil {
			t.Fatalf("result = %+v", result)
		}
		if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchFailed ||
			result.ActWatch.Error == nil || result.ActWatch.Error.Code != protocol.CodeImageStale {
			t.Fatalf("act_watch = %+v", result.ActWatch)
		}
	})
}

// TestActWatchEncodeSlotBusyFailsTheBurst proves the single in-flight encode
// slot never queues: a busy slot expires the sub-deadline and only the burst
// fails.
func TestActWatchEncodeSlotBusyFailsTheBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _, ref := newWatchHarness(t)
		h.engine.cfg.WorkTimeout = time.Second
		h.engine.actWatchEncode <- struct{}{}
		defer func() { <-h.engine.actWatchEncode }()
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		if button == nil {
			t.Fatal("button not found in tree")
		}
		result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 2))
		if result.Outcome != OutcomeExecuted || result.Error != nil ||
			result.Observation == nil || result.Observation.Status != "complete" || result.Image != nil {
			t.Fatalf("result = %+v", result)
		}
		if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchFailed ||
			result.ActWatch.Error == nil || result.ActWatch.Error.Code != protocol.CodeImageCapture {
			t.Fatalf("act_watch = %+v", result.ActWatch)
		}
	})
}

// receiptTapDevice overrides the tap dispatch receipt so a test can prove the
// burst never starts for an action that is not confirmed.
type receiptTapDevice struct {
	*watchTestDevice
	receipt device.DispatchReceipt
}

func (d *receiptTapDevice) Tap(context.Context, int, int, int) (device.DispatchReceipt, error) {
	return d.receipt, nil
}

// TestActWatchNotStartedForUnconfirmedActions proves both the uncertain and
// not_dispatched action terminals keep act_watch at not_started.
func TestActWatchNotStartedForUnconfirmedActions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		receipt  device.DispatchReceipt
		outcome  string
		wantCode string
	}{
		{"uncertain", device.DispatchUnknown, OutcomeUncertain, protocol.CodeActionUnknown},
		{"not dispatched", device.DispatchNotDispatched, OutcomeNotExecuted, protocol.CodeDeviceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, dev, _, ref := newWatchHarness(t)
			h.engine.dev = &receiptTapDevice{watchTestDevice: dev, receipt: tc.receipt}
			button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
			if button == nil {
				t.Fatal("button not found in tree")
			}
			result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 2))
			if result.Outcome != tc.outcome || result.Error == nil || result.Error.Code != tc.wantCode {
				t.Fatalf("result = %+v", result)
			}
			if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchNotStarted ||
				result.Image != nil || dev.calls != 0 {
				t.Fatalf("act_watch = %+v calls=%d", result.ActWatch, dev.calls)
			}
		})
	}
}

// TestActWatchNotStartedProjectionForUnconfirmedTerminals proves the deferred
// projection attaches not_started to every unconfirmed action terminal
// (partial, uncertain, not_executed) and freezes the same fact on the P.
func TestActWatchNotStartedProjectionForUnconfirmedTerminals(t *testing.T) {
	for _, outcome := range []string{OutcomePartial, OutcomeUncertain, OutcomeNotExecuted} {
		engine := &Engine{}
		op := &operationState{ID: "P1", State: OperationFinished, ActWatchRequested: true}
		result := &protocol.Result{OperationID: "P1", Outcome: outcome}
		engine.finishActWatchProjection(op, &result)
		if op.ActWatch == nil || op.ActWatch.Status != protocol.ActWatchNotStarted ||
			result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchNotStarted {
			t.Fatalf("%s: op=%+v result=%+v", outcome, op.ActWatch, result.ActWatch)
		}
	}
}

// errImageUnavailable is a controlled fake image read failure.
var errImageUnavailable = &imageUnavailableError{}

type imageUnavailableError struct{}

func (*imageUnavailableError) Error() string { return "image unavailable" }
