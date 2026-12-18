package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
)

func coordinateOverlapStep(known, changed, competing bool) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		c := layerRefCapture(d, "tap", device.Rect{Left: 100, Top: 100, Right: 500, Bottom: 300}, device.Rect{Left: 600, Top: 600, Right: 800, Bottom: 800}, 0)
		c.WindowListKnown = known
		if changed {
			c.Nodes[2].Text = "different same-window page"
			c.Nodes[2].ResourceID = "replacement"
			c.Nodes[2].ResourceSet = true
		}
		if known {
			c.Windows = []device.WindowFact{{ID: 7, Layer: 1, Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true, Package: "com.example"}}
		}
		if competing {
			c.Windows = append(c.Windows, device.WindowFact{ID: 8, Layer: 1, Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true, Package: "system"})
		}
		return c
	})
}

func TestActCoordinateOverlapWindowEvidenceMatrix(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		oldKnown, newKnown, competing bool
		code                          string
	}{
		{"known_known_same_window_page", true, true, false, ""},
		{"known_lost", true, false, false, protocol.CodeHierarchyFailed},
		{"unknown_known", false, true, false, ""},
		{"unknown_unknown", false, false, false, ""},
		{"unknown_new_competition", false, true, true, protocol.CodeTargetChanged},
		{"known_new_competition", true, true, true, protocol.CodeTargetChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTapScopeHarness(t)
			h.device.scriptCaptures(coordinateOverlapStep(tc.oldKnown, false, false))
			id := h.startSession().Observation.ID
			fresh := coordinateOverlapStep(tc.newKnown, true, tc.competing)
			h.device.scriptCaptures(fresh, fresh, fresh)
			result := h.actWith(t, "PwindowMatrix", &protocol.ActRequest{Reference: id, Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{X: 300, Y: 200}}})
			if tc.code == "" {
				proposalRequireExecuted(t, result)
				proposalRequireTap(t, h, [2]int{300, 200})
			} else {
				if result.Error == nil || result.Error.Code != tc.code || result.Outcome != OutcomeNotExecuted {
					t.Fatalf("result %+v", result)
				}
				proposalRequireNoDispatch(t, h)
				if len(result.Warnings) != 0 {
					t.Fatal("zero-dispatch warning leaked")
				}
			}
		})
	}
}
