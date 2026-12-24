package engine

import (
	"context"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestSameObservationContext(t *testing.T) {
	present := device.ForegroundPresent
	unknown := device.ForegroundUnknown
	for _, tc := range []struct {
		name string
		a, b device.Foreground
		want bool
	}{
		{"state differs", device.Foreground{State: present}, device.Foreground{State: unknown}, false},
		{"present without task", device.Foreground{State: present, Package: "one"}, device.Foreground{State: present, Package: "one"}, true},
		{"present different packages", device.Foreground{State: present, Package: "one"}, device.Foreground{State: present, Package: "two"}, false},
		{"present missing task", device.Foreground{State: present, TaskID: intPtr(1)}, device.Foreground{State: present}, false},
		{"present equal task values", device.Foreground{State: present, TaskID: intPtr(1)}, device.Foreground{State: present, TaskID: intPtr(1)}, true},
		{"present different tasks", device.Foreground{State: present, TaskID: intPtr(1)}, device.Foreground{State: present, TaskID: intPtr(2)}, false},
		{"unknown default reason", device.Foreground{State: unknown}, device.Foreground{State: unknown, Reason: "foreground_unknown"}, true},
		{"unknown different reason", device.Foreground{State: unknown}, device.Foreground{State: unknown, Reason: "window_missing"}, false},
		{"none has no extra public fields", device.Foreground{State: device.ForegroundNone, Package: "one", TaskID: intPtr(1), Reason: "unused"}, device.Foreground{State: device.ForegroundNone}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if sameForeground(tc.a, tc.b) != tc.want || sameForeground(tc.b, tc.a) != tc.want {
				t.Fatalf("foreground comparison = %v, want %v", sameForeground(tc.a, tc.b), tc.want)
			}
		})
	}

	screen := device.Display{ID: 3, Generation: "first", Width: 1080, Height: 2400, Rotation: 1}
	for _, tc := range []struct {
		name  string
		other device.Display
		want  bool
	}{
		{"identical", screen, true},
		{"different display identity", device.Display{ID: 4, Generation: "second", Width: 1080, Height: 2400, Rotation: 1}, true},
		{"different width", device.Display{Width: 1079, Height: 2400, Rotation: 1}, false},
		{"different height", device.Display{Width: 1080, Height: 2399, Rotation: 1}, false},
		{"different rotation", device.Display{Width: 1080, Height: 2400, Rotation: 2}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameScreenGeometry(screen, tc.other); got != tc.want {
				t.Fatalf("screen geometry comparison = %v, want %v", got, tc.want)
			}
		})
	}
}

func requireChanges(t *testing.T, obs *protocol.Observation, tree, visual string) {
	t.Helper()
	if obs == nil {
		t.Fatal("missing observation")
	}
	if obs.TreeChange != tree || obs.VisualChange != visual {
		t.Fatalf("tree_change=%q visual_change=%q, want %q %q", obs.TreeChange, obs.VisualChange, tree, visual)
	}
}

func TestActTreeChangeMatrix(t *testing.T) {

	// The banner adds exactly one definition and one children declaration to the delta.
	button := rawNodeSpec{
		Parent: 0, Bounds: device.Rect{Left: 40, Top: 1800, Right: 400, Bottom: 1900},
		Class: "android.widget.Button", Text: "Close", Clickable: true,
	}
	pageA := baselinePageStep(append(visualTextPage(), button))
	bannerPage := append(visualTextPage(), button, rawNodeSpec{
		Parent: 0, Bounds: device.Rect{Left: 40, Top: 1600, Right: 1040, Bottom: 1700},
		Class: "android.widget.TextView", Text: "temporary-banner",
	})
	pageB := baselinePageStep(bannerPage)
	// Moving a passive text row changes its full bounds. Compact hides its geometry.
	detailSpecs := append(visualTextPage(), button)
	detailSpecs[1].Bounds.Right--
	pageDetail := baselinePageStep(detailSpecs)
	moved := button
	moved.Bounds.Left += 20
	moved.Bounds.Right += 20
	pageMoved := baselinePageStep(append(visualTextPage(), moved))

	for _, tc := range []struct {
		name     string
		observeB bool
		after    captureStep
		changes  int
		change   string
	}{
		{"unchanged zero delta", false, pageA, 0, protocol.TreeChangeUnchanged},
		{"unchanged repeated nonempty delta", true, pageB, 2, protocol.TreeChangeUnchanged},
		{"detail only", false, pageDetail, 0, protocol.TreeChangeDetailOnly},
		{"button moved", false, pageMoved, 0, protocol.TreeChangeDetailOnly},
		{"matched old baseline", true, pageA, 0, protocol.TreeChangeMatchedBase},
		{"regular change", false, pageB, 2, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := settleHarness(t)
			h.device.scriptCaptures(pageA)
			first := h.startSession().Observation
			requireFullTree(t, first, 1)
			requireChanges(t, first, "", "")
			before, revalidate := first, pageA
			if tc.observeB {
				h.device.scriptCaptures(pageB)
				before = baselineObserve(t, h, "PtreeObserveB", first.ID)
				delta := requireBaselineDelta(t, before, 2, first.ID)
				if delta.IsEmpty() {
					t.Fatal("observing page B produced an empty delta")
				}
				requireChanges(t, before, "", "")
				revalidate = pageB
			}
			samples := 0
			h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
				samples++
				return syntheticVisual(q), nil
			})
			h.device.scriptCaptures(revalidate, tc.after)
			target := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
			if target == nil {
				t.Fatal("page has no close button")
			}
			result := h.actWith(t, "PtreeAct", h.tapRefRequest(t, before.ID, target.Ref))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("act = %q, error = %+v", result.Outcome, result.Error)
			}
			delta := requireBaselineDelta(t, result.Observation, before.Revision+1, first.ID)
			changes := len(delta.Add) + len(delta.Remove) + len(delta.Set) + len(delta.Children) + len(delta.Replace)
			if changes != tc.changes {
				t.Fatalf("delta declares %d changes, want %d: %+v", changes, tc.changes, delta)
			}
			visual := ""
			wantSamples := 1
			if tc.change == "unchanged" || tc.change == "detail_only" {
				visual = "unchanged"
				wantSamples = 2
			}
			requireChanges(t, result.Observation, tc.change, visual)
			if samples != wantSamples {
				t.Fatalf("samples=%d want %d", samples, wantSamples)
			}
			if tc.name == "button moved" {
				for id, want := range map[string]device.Rect{before.ID: button.Bounds, result.Observation.ID: moved.Bounds} {
					r, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: id, Node: target.Ref, HasNode: true})
					if err != nil || r == nil || r.Inspection == nil || r.Inspection.Root == nil {
						t.Fatalf("inspect %s: %v", id, err)
					}
					rect := protocol.Bounds{Left: want.Left, Top: want.Top, Right: want.Right, Bottom: want.Bottom}
					if !r.Inspection.Root.Bounds.Equal(protocol.KnownBounds(rect)) {
						t.Fatalf("inspect %s returned wrong historical rectangle", id)
					}
				}
			}
		})
	}
}

func TestPublishFullTreeChangeIgnoresRefRenumbering(t *testing.T) {
	for _, renumber := range []bool{false, true} {
		name := "same refs"
		if renumber {
			name = "different refs"
		}
		t.Run(name, func(t *testing.T) {
			h := settleHarness(t)
			h.device.scriptCaptures(baselinePageStep(visualTextPage()))
			h.startSession()
			h.engine.mu.Lock()
			previous := *h.engine.current
			h.engine.mu.Unlock()
			work, session := h.settleWork(t, "PtreeFull")
			tree, apiErr := h.engine.captureTree(work.Ctx, work, session, "act")
			if apiErr != nil {
				t.Fatalf("capture: %v", apiErr)
			}
			if renumber {
				// Relabel only the local copy of the previous frame, in both views.
				// The acquired candidate and retained snapshot stay immutable.
				compact, compactRoot := *previous.Compact, *previous.Compact.Root
				compactRoot.Ref = "n900001"
				compact.Root = &compactRoot
				previous.Compact = &compact
				projection, fullTree := *previous.Projection, *previous.Projection.Tree
				fullRoot := *fullTree.Root
				fullRoot.Ref = compactRoot.Ref
				fullTree.Root = &fullRoot
				projection.Tree = &fullTree
				previous.Projection = &projection
				if tree.compact.Root.Ref == compactRoot.Ref || tree.projection.Tree.Root.Ref == fullRoot.Ref {
					t.Fatal("fixture did not change the previous refs")
				}
			}
			obs, _, apiErr := h.engine.publishTreeAttempt(work, session, "act", tree,
				tree.capture.CapturedAt, treeSelection{forceFull: true}, "complete", nil,
				qualityOf(SettlePolicy{}, nil), &previous)
			if apiErr != nil {
				t.Fatalf("publish: %v", apiErr)
			}
			requireFullTree(t, obs, 2)
			requireChanges(t, obs, protocol.TreeChangeUnchanged, "")
		})
	}
}
