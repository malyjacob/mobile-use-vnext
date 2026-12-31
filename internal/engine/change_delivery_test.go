package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestActUnchangedTreeImageIndependent(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
	}{
		{"attached image", false},
		{"independent image failure", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, encoder := imageTestHarness(t)
			h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
				return syntheticVisual(q), nil
			})
			start := h.startSession().Observation
			setFakeImageSource(h, time.Now())
			if tc.fail {
				encoder.failWith(imaging.ErrTooLarge)
			}
			result := h.actWith(t, "PtreeImage", tapButtonRequest(t, h, start.ID))
			if result.Outcome != OutcomeExecuted || result.Observation == nil || result.Observation.ID == "" {
				t.Fatalf("act returned no executed post observation: %+v", result)
			}
			obs := result.Observation
			if tc.fail {
				assertImageSlotFailure(t, obs, protocol.CodeImageTooLarge)
			} else if obs.Status != "complete" || obs.Image == nil || obs.Image.Error != nil || obs.Image.Base64 == "" {
				t.Fatalf("no attached image in complete observation: %+v", obs)
			}
			requireChanges(t, obs, protocol.TreeChangeUnchanged, "unchanged")
		})
	}
}

// withObservationProgress adds a visible raw loading indicator away from the
// action targets.
func withObservationProgress(step captureStep) captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := step(f, display)
		if err != nil {
			return capture, err
		}
		bounds := device.Rect{Left: 480, Top: 900, Right: 600, Bottom: 1020}
		index := len(capture.Nodes)
		capture.Nodes = append(capture.Nodes, device.RawNode{
			Index: index, Parent: capture.Root, Depth: 1, DisplayID: display.ID,
			ClassName: "android.widget.ProgressBar", Package: capture.Foreground.Package,
			RawBounds: bounds, Bounds: bounds, Visible: true, HasEnabled: true, Enabled: true,
		})
		root := &capture.Nodes[capture.Root]
		root.Children = append(root.Children, index)
		return capture, nil
	}
}

func TestObserveLoadingDeltaOmitsChanges(t *testing.T) {
	h := settleHarness(t)
	h.device.scriptCaptures(withObservationProgress(defaultCaptureStep))
	first := h.startSession().Observation
	requireChanges(t, first, "", "")
	next := baselineObserve(t, h, "PloadingObserve", first.ID)
	if delta := requireBaselineDelta(t, next, 2, first.ID); !delta.IsEmpty() {
		t.Fatalf("unchanged loading frame has nonempty delta: %+v", delta)
	}
	requireChanges(t, next, "", "")
}

func TestActRejectionDeliveryKeepsRetry(t *testing.T) {
	for _, tc := range []struct {
		name string
		step captureStep
	}{
		{"sparse full delivery", markerCapture("OK-changed")},
		{"loading full delivery", withObservationProgress(markerCapture("OK-changed"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := settleHarness(t)
			first := h.startSession().Observation
			// Rejection of a delta reference delivers a new full frame.
			before := baselineObserve(t, h, "PdeliveryBefore", first.ID)
			requireBaselineDelta(t, before, 2, first.ID)
			h.device.scriptCaptures(tc.step)
			button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
			if button == nil {
				t.Fatal("button not found")
			}
			result := h.actWith(t, "PdeliveryVisual", h.tapRefRequest(t, before.ID, button.Ref))
			requireNotExecuted(t, result, protocol.CodeTargetChanged)
			requireRecoveryAction(t, result, protocol.RecoveryActionRevise, msgActLocateInNewObs)
			requireFullTree(t, result.Observation, 3)
			if result.Observation.ID != h.currentObservationID() || observationStatus(h, result.Observation.ID) != ObservationReady {
				t.Fatalf("delivered observation %q is not ready", result.Observation.ID)
			}
			requireChanges(t, result.Observation, "", "")
		})
	}
}

func TestActTextPartialDeliveryOmitsChanges(t *testing.T) {
	bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	h, dev, reference, ref := newTextFlowHarness(t, bounds)
	// A zero-candidate submit read forces a post-write rebind capture. The
	// rebound read also finds zero candidates, so delivery must reuse that frame.
	dev.getTextFunc = func(context.Context, device.TextTarget) (device.TextResult, error) {
		return device.TextResult{CandidateCount: 0}, nil
	}
	h.device.scriptCaptures(
		textFlowBuild(0, bounds, "", false),
		textFlowBuild(0, bounds, "", true),
		withObservationProgress(textFlowBuild(0, bounds, "hello", true)),
		failingCapture(),
	)
	trueValue := true
	result := h.actWith(t, "PtextPartialVisual", textFlowRequest(reference, ref, "hello", &trueValue))
	requirePartialTextResult(t, result, protocol.CodeTextSubmitNotExecuted, "submit", "submit_target_unconfirmed")
	requireChanges(t, result.Observation, "", "")
	if result.Observation.ID == "" || observationStatus(h, result.Observation.ID) != ObservationReady {
		t.Fatalf("partial text did not deliver a ready observation: %+v", result)
	}
	requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextSubmitNotExec)
	requireQuality(t, result.Observation.Quality, protocol.QualityUnknown, 0, protocol.QualityStopNotSampled)
}

func TestActStaticMissingRefCarriesNoObservation(t *testing.T) {
	h := settleHarness(t)
	before := h.startSession().Observation
	result := h.actWith(t, "PstaticMissingRef", h.tapRefRequest(t, before.ID, "n900001"))
	requireNotExecuted(t, result, protocol.CodeNodeNotFound)
	if result.Observation != nil || observationStatus(h, before.ID) != ObservationReady {
		t.Fatalf("static rejection changed the observation: %+v", result)
	}
}
