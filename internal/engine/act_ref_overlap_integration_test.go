package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
)

func TestActRevalidateOverlapL3NewSignaturesZeroDispatch(t *testing.T) {
	for _, forceReselect := range []bool{false, true} {
		name := "original"
		if forceReselect {
			name = "reselection"
		}
		t.Run(name, func(t *testing.T) {
			h := newTapScopeHarness(t)
			initial := warningTextPage(false)
			h.device.scriptCaptures(initial)
			id := h.startSession().Observation.ID
			target := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
			h.engine.mu.Lock()
			old := *h.engine.current
			h.engine.mu.Unlock()
			request := tapRefRequest(id, target.Ref)
			_, _, plan, err := staticTapRefCheck(&old, &request.Operation)
			if err != nil || plan.relaxLevel != relaxLevelL3 {
				t.Fatalf("L3 fixture: %+v %v", plan, err)
			}
			fresh := func(f *fakeDevice, d device.Display) (device.Capture, error) {
				c, err := initial(f, d)
				c.Nodes[1].ResourceID, c.Nodes[1].ResourceSet = "new-left", true
				c.Nodes[3].ResourceID, c.Nodes[3].ResourceSet = "new-right", true
				if forceReselect {
					r := device.Rect{Left: plan.x - 5, Top: plan.y - 5, Right: plan.x + 6, Bottom: plan.y + 6}
					n := revalButton(0, 0, 0, d.ID, r, "small hard", "", "new-hard")
					n.HasWindowID, n.WindowID, n.HasDrawingOrder, n.DrawingOrder = true, 7, true, 9
					actRebindTestAppend(&c, 0, n)
				}
				return c, err
			}
			h.device.scriptCaptures(fresh, fresh, fresh)
			result := h.actWith(t, "PlocalSignature", request)
			if result.Error == nil || result.Error.Code != protocol.CodeTargetChanged || result.Outcome != OutcomeNotExecuted {
				t.Fatalf("new signatures admitted: %+v", result)
			}
			proposalRequireNoDispatch(t, h)
			if len(result.Warnings) != 0 {
				t.Fatal("zero-dispatch leaked static warning")
			}
		})
	}
}

func TestActRevalidateScrollOverlapSignaturesZeroDispatch(t *testing.T) {
	for _, forceReselect := range []bool{false, true} {
		name := "original"
		if forceReselect {
			name = "reselection"
		}
		t.Run(name, func(t *testing.T) {
			h := newTapScopeHarness(t)
			initial := proposalCaptureStep(func(d device.Display) device.Capture {
				c := intentCapture(d, "button")
				c.Nodes[2].Scrollable, c.Nodes[2].HasScrollable = true, true
				c.Nodes[2].ClassName = "android.widget.ScrollView"
				c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}
				c.Nodes[1].DrawingOrder = 2
				b := intentSibling(&c, "right")
				b.Bounds = device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
				b.DrawingOrder = 3
				return c
			})
			h.device.scriptCaptures(initial)
			id := h.startSession().Observation.ID
			h.engine.mu.Lock()
			old := *h.engine.current
			h.engine.mu.Unlock()
			n := publicNodeByRawIndex(old.Projection, 2)
			request := &protocol.ActRequest{Reference: id, Operation: protocol.Operation{Type: "scroll", Direction: "down", Amount: "step", Container: &protocol.Target{UseRef: true, Ref: n.Ref}}}
			plan, err := resolveScrollPlan(&old, &request.Operation)
			if err != nil || plan == nil || plan.relaxLevel != relaxLevelL3 {
				t.Fatalf("L3 fixture: %+v %v", plan, err)
			}
			fresh := func(f *fakeDevice, d device.Display) (device.Capture, error) {
				c, err := initial(f, d)
				c.Nodes[1].ResourceID, c.Nodes[1].ResourceSet = "new-left", true
				c.Nodes[3].ResourceID, c.Nodes[3].ResourceSet = "new-right", true
				if forceReselect {
					x, y := plan.start.X, (plan.start.Y+plan.end.Y)/2
					r := device.Rect{Left: x - 5, Top: y - 5, Right: x + 6, Bottom: y + 6}
					n := revalButton(0, 0, 0, d.ID, r, "hard", "", "new-hard")
					n.HasWindowID, n.WindowID, n.HasDrawingOrder, n.DrawingOrder = true, 7, true, 9
					actRebindTestAppend(&c, 0, n)
				}
				return c, err
			}
			h.device.scriptCaptures(fresh, fresh, fresh)
			result := h.actWith(t, "PscrollSignature", request)
			if result.Error == nil || result.Error.Code != protocol.CodeTargetChanged || result.Outcome != OutcomeNotExecuted {
				t.Fatalf("new signatures admitted: %+v", result)
			}
			proposalRequireNoDispatch(t, h)
			if len(result.Warnings) != 0 {
				t.Fatal("zero-dispatch leaked static warning")
			}
		})
	}
}
