package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// sparseActPage has one interactive control. textLeft moves a passive row whose
// rectangle the compact projection hides, so the follow-up frame differs only in
// the full tree and publishes detail_only with an empty delta.
func sparseActPage(textLeft int) []rawNodeSpec {
	return []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{
			Parent: 0, Bounds: device.Rect{Left: 40, Top: 1800, Right: 400, Bottom: 1900},
			Class: "android.widget.Button", Text: "Go", Clickable: true,
		},
		{
			Parent: 0, Bounds: device.Rect{Left: textLeft, Top: 400, Right: 1000, Bottom: 480},
			Class: "android.widget.TextView", Text: "note",
		},
	}
}

func TestObserveFirstSparseFrameWithImageOmitsChanges(t *testing.T) {
	h, _ := imageTestHarness(t)
	h.engine.cfg.Settle = SettlePolicies{}
	start := h.startSession()
	setFakeImageSource(h, time.Now())

	result, apiErr := h.engine.Observe(context.Background(), "agent", "PsparseImage",
		&protocol.ObserveRequest{Reference: start.Observation.ID, Full: true, Image: true})
	if apiErr != nil {
		t.Fatalf("observe rejected: %v", apiErr)
	}
	obs := result.Observation
	if obs == nil || obs.Status != "complete" || obs.Image == nil || obs.Image.Error != nil {
		t.Fatalf("observe published no valid image: %+v", obs)
	}
	requireFullTree(t, obs, 2)
	requireChanges(t, obs, "", "")
}

func TestActSparseDetailOnlyWithAndWithoutImage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		image bool
	}{
		{"without image", false},
		{"with image", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := imageTestHarness(t)
			h.engine.cfg.Settle = SettlePolicies{}
			h.device.scriptCaptures(baselinePageStep(sparseActPage(40)))
			start := h.startSession()
			requireChanges(t, start.Observation, "", "")

			button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
			if button == nil {
				t.Fatal("button not found in tree")
			}
			h.device.scriptCaptures(
				baselinePageStep(sparseActPage(40)), baselinePageStep(sparseActPage(60)))
			if tc.image {
				setFakeImageSource(h, time.Now())
			}
			result := h.actWith(t, "PsparseDetail", &protocol.ActRequest{
				Reference: start.Observation.ID,
				Operation: protocol.Operation{
					Type: "tap", Target: &protocol.Target{UseRef: true, Ref: button.Ref},
				},
				Image: tc.image,
			})
			if result.Outcome != OutcomeExecuted || result.Observation == nil {
				t.Fatalf("act = %q, observation = %+v", result.Outcome, result.Observation)
			}
			delta := requireBaselineDelta(t, result.Observation, 2, start.Observation.ID)
			if !delta.IsEmpty() {
				t.Fatalf("detail-only frame published a nonempty delta: %+v", delta)
			}
			requireChanges(t, result.Observation, protocol.TreeChangeDetailOnly, "")
		})
	}
}

func TestWaitForTerminalSparseFrameOmitsChanges(t *testing.T) {
	for _, tc := range []struct {
		name  string
		image bool
	}{
		{"without image", false},
		{"with image", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := imageTestHarness(t)
			h.engine.cfg.Wait = fastWaitPolicy()
			start := h.startSession()
			requireChanges(t, start.Observation, "", "")
			setFakeImageSource(h, time.Now())

			result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
				&protocol.WaitForRequest{
					Reference: start.Observation.ID, TimeoutSeconds: 10, Stable: true,
					Image: tc.image,
				})
			if apiErr != nil {
				t.Fatalf("wait_for rejected: %v", apiErr)
			}
			if result.Error != nil || result.Wait == nil ||
				result.Wait.Trigger != protocol.WaitTriggerStable {
				t.Fatalf("wait_for = %+v, error = %+v", result.Wait, result.Error)
			}
			if tc.image {
				if result.Observation.Image == nil || result.Observation.Image.Error != nil {
					t.Fatalf("wait_for published no valid image: %+v", result.Observation.Image)
				}
			}
			delta := requireBaselineDelta(t, result.Observation, 2, start.Observation.ID)
			if !delta.IsEmpty() {
				t.Fatalf("stable terminal frame published a nonempty delta: %+v", delta)
			}
			requireChanges(t, result.Observation, "", "")
		})
	}
}
