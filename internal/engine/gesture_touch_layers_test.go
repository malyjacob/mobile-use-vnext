package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func gestureLayerNode(parent, depth, order int, rect device.Rect) device.RawNode {
	return device.RawNode{
		Parent: parent, Depth: depth, RawBounds: rect, Bounds: rect,
		Package: "com.example", ClassName: "android.widget.Button", Visible: true,
		HasEnabled: true, Enabled: true, HasClickable: true, Clickable: true,
		HasDrawingOrder: true, DrawingOrder: order,
	}
}

func gestureLayerStep(owner bool, extra ...device.RawNode) captureStep {
	return func(d *fakeDevice, display device.Display) (device.Capture, error) {
		c, err := gesturePageStep(gesturePage{owner: owner, extra: extra})(d, display)
		c.Nodes[2].HasDrawingOrder, c.Nodes[2].DrawingOrder = true, 2
		return c, err
	}
}

func gestureLayerPlan(c *device.Capture, kind string) (*gesturePlan, *protocol.APIError) {
	obs := &observationState{Projection: &Projection{Capture: c}, Screen: c.Display, Foreground: c.Foreground}
	op := &protocol.Operation{Type: kind, Target: &protocol.Target{X: 540, Y: 1200}}
	if kind == gestureKindPinch {
		op.Direction = gestureDirectionExpand
	}
	return planStaticGesture(obs, op)
}

func TestGestureLayerCenter(t *testing.T) {
	branch := gestureLayerNode(1, 2, 0, screenRect())
	branch.Clickable = false
	leaf := gestureLayerNode(3, 3, 99, screenRect())
	c, _ := gestureLayerStep(true, branch, leaf)(nil, gestureDisplay())
	for _, kind := range []string{gestureKindDoubleTap, gestureKindPinch} {
		t.Run(kind, func(t *testing.T) {
			c.Nodes[3].HasDrawingOrder = true
			for _, tc := range []struct{ order, want int }{{0, 2}, {3, 4}} {
				c.Nodes[3].DrawingOrder = tc.order
				plan, err := gestureLayerPlan(&c, kind)
				if err != nil || plan.windowOwned || plan.ownerIndex != tc.want {
					t.Errorf("branch order %d: want owner %d, got %+v, %v", tc.order, tc.want, plan, err)
				}
			}
			c.Nodes[3].HasDrawingOrder = false
			if plan, err := gestureLayerPlan(&c, kind); err != nil || plan.ownerIndex != 4 {
				t.Fatalf("later branch: %+v %v", plan, err)
			}
		})
	}
}

func TestGestureLayerPinchSegments(t *testing.T) {
	left := gestureLayerNode(1, 2, 1, device.Rect{Left: 360, Top: 1200, Right: 361, Bottom: 1201})
	right := gestureLayerNode(1, 2, 0, device.Rect{Left: 756, Top: 1200, Right: 757, Bottom: 1201})
	c, _ := gestureLayerStep(true, left, right)(nil, gestureDisplay())
	plan, err := gestureLayerPlan(&c, gestureKindPinch)
	if err != nil || plan.axis != gestureAxisHorizontal || plan.far != 216 {
		t.Fatalf("background touches middle and far endpoint: %+v, %v", plan, err)
	}
	for _, i := range []int{3, 4} {
		c.Nodes[i].DrawingOrder = 3
		if plan, err := gestureLayerPlan(&c, gestureKindPinch); err != nil || plan.axis != gestureAxisVertical {
			t.Fatalf("front obstacle %d: %+v, %v", i, plan, err)
		}
		c.Nodes[i].DrawingOrder = 0
	}
	c.Nodes[2].Clickable = false
	if plan, err := gestureLayerPlan(&c, gestureKindPinch); err != nil || !plan.windowOwned || plan.axis != gestureAxisVertical {
		t.Fatalf("window canvas must keep both obstacles: %+v, %v", plan, err)
	}
}

func TestGestureLayerRevalidation(t *testing.T) {
	plain := gestureLayerStep(true)
	back := gestureLayerNode(1, 2, 0, screenRect())
	front := back
	front.DrawingOrder = 3
	unknown := back
	unknown.HasDrawingOrder = false
	changed := back
	changed.TextSet, changed.Text = true, "changed"
	behind := gestureLayerStep(true, back)
	twin := back
	twin.ClassName = "android.widget.ImageView"
	finger := gestureLayerNode(1, 2, 1, device.Rect{Left: 712, Top: 1200, Right: 713, Bottom: 1201})
	fingerFront := finger
	fingerFront.DrawingOrder = 4
	passive := gestureLayerNode(2, 3, 1, screenRect())
	passive.Clickable, passive.TextSet, passive.Text = false, true, "original"
	replaced := passive
	replaced.Text = "replacement"

	for _, tc := range []struct {
		name, kind string
		old, fresh captureStep
		reason     string
	}{
		{"add", "double_tap", plain, behind, ""},
		{"remove", "pinch", behind, plain, ""},
		{"originalTwins", "double_tap", gestureLayerStep(true, twin), plain, targetChangedReasonPointChanged},
		{"content", "pinch", behind, gestureLayerStep(true, changed), ""},
		{"reverse", "double_tap", behind, gestureLayerStep(true, front), targetChangedReasonPointChanged},
		{"unknown", "pinch", behind, gestureLayerStep(true, unknown), targetChangedReasonPointChanged},
		{"differentHit", "double_tap", gestureLayerStep(true, passive, back), gestureLayerStep(true, replaced, back), targetChangedReasonPointChanged},
		{"segmentBehind", "pinch", plain, gestureLayerStep(true, finger), ""},
		{"fixedAxis", "pinch", gestureLayerStep(true, finger), gestureLayerStep(true, fingerFront), targetChangedReasonTrajectoryBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.device.scriptCaptures(tc.old)
			start := h.startSession()
			h.armGestureTasks()
			h.device.scriptCaptures(tc.fresh, tc.fresh, tc.fresh)
			op := protocol.Operation{Type: tc.kind, Target: &protocol.Target{X: 540, Y: 1200}}
			if op.Type == "pinch" {
				op.Direction = "contract"
			}
			result := h.actP(t, "", start.Observation.ID, op)
			calls := gestureCalls(h)
			if tc.reason != "" {
				requireNotExecuted(t, result, protocol.CodeTargetChanged)
				if len(calls) != 0 || result.Error.Details["reason"] != tc.reason || len(result.Error.Details) != 1 {
					t.Fatalf("want only %s, error=%+v calls=%d", tc.reason, result.Error, len(calls))
				}
				if status := gestureObservationStatus(h, start.Observation.ID); status != ObservationRetired {
					t.Fatalf("O status=%s", status)
				}
				return
			}
			if result.Outcome != OutcomeExecuted || len(calls) != 1 {
				t.Fatalf("outcome=%s error=%+v calls=%d", result.Outcome, result.Error, len(calls))
			}
			got := calls[0]
			if got.X != 540 || got.Y != 1200 || got.Kind != tc.kind || (tc.kind == "pinch" &&
				(got.Direction != "contract" || got.Axis != gestureAxisHorizontal || got.Near != 108 || got.Far != 216)) {
				t.Fatalf("unexpected request %+v", got)
			}
		})
	}
}

func TestGestureLayerLimit(t *testing.T) {
	branch := gestureLayerNode(1, 2, 1, screenRect())
	branch.Clickable = false
	for _, after := range []bool{false, true} {
		extra := []device.RawNode{branch}
		for range gestureMaxDeepestHits + 1 {
			leaf := gestureLayerNode(3, 3, 0, screenRect())
			if after {
				leaf.Parent = 2
				leaf.Clickable = false
			}
			extra = append(extra, leaf)
		}
		if after {
			extra = append(extra, gestureLayerNode(3, 3, 0, screenRect()), gestureLayerNode(len(extra)+3, 4, 0, screenRect()))
		}
		c, _ := gestureLayerStep(true, extra...)(nil, gestureDisplay())
		if _, err := gestureLayerPlan(&c, "double_tap"); err == nil || err.Code != protocol.CodeAmbiguousPoint {
			t.Fatalf("over limit after filtering=%t: %v", after, err)
		}
	}
}

func TestGestureLayerBlockers(t *testing.T) {
	back := gestureLayerNode(1, 2, 0, screenRect())
	blocker := gestureLayerNode(1, 2, 1, screenRect())
	blocker.Clickable = false
	blocker.Checkable, blocker.HasCheckable = true, true
	c, _ := gestureLayerStep(true, back, blocker)(nil, gestureDisplay())
	if plan, err := gestureLayerPlan(&c, "double_tap"); err != nil || plan.ownerIndex != 2 {
		t.Fatalf("two background branches: %+v %v", plan, err)
	}
	for _, order := range []int{2, 3} {
		c.Nodes[4].DrawingOrder = order
		if _, err := gestureLayerPlan(&c, "double_tap"); err == nil || err.Code != protocol.CodeAmbiguousPoint {
			t.Fatalf("checkable order %d: %v", order, err)
		}
	}
	password := gestureLayerNode(1, 2, 3, device.Rect{Left: 540, Top: 984, Right: 541, Bottom: 985})
	password.Clickable = false
	password.HasPassword, password.Password = true, true
	c, _ = gestureLayerStep(true, password)(nil, gestureDisplay())
	// An equal-layer window without a root still blocks the horizontal axis.
	c.Windows = append(c.Windows, device.WindowFact{ID: 13, Layer: 2, Bounds: device.Rect{Left: 350, Top: 1200, Right: 351, Bottom: 1201}})
	if _, err := gestureLayerPlan(&c, "pinch"); err == nil || err.Code != protocol.CodeNoSafeTrajectory ||
		err.Details["reason"] != "trajectory_blocked" {
		t.Fatalf("both axes blocked: %v", err)
	}
	c.Windows[1].Layer--
	if plan, err := gestureLayerPlan(&c, "pinch"); err != nil || plan.axis != gestureAxisHorizontal {
		t.Fatalf("low window: %+v %v", plan, err)
	}
}

func TestGestureLayerIntegrity(t *testing.T) {
	for name, damage := range map[string]func(*device.Capture){
		"negative":  func(c *device.Capture) { c.Windows = append(c.Windows, device.WindowFact{ID: -1}) },
		"missing":   func(c *device.Capture) { c.WindowListKnown = false },
		"duplicate": func(c *device.Capture) { c.Windows = append(c.Windows, c.Windows[0]) },
		"overflow":  func(c *device.Capture) { c.WindowListOverflow = true },
		"malformed": func(c *device.Capture) { c.WindowListMalformed = true },
		"truncated": func(c *device.Capture) { c.Nodes[3].Truncated = true },
		"bounds":    func(c *device.Capture) { c.Nodes[3].HasScreenBounds = false },
		"display":   func(c *device.Capture) { c.Nodes[3].DisplayID++ },
		"topology":  func(c *device.Capture) { c.Nodes[3].Parent = 2 },
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := gestureLayerStep(true, gestureLayerNode(1, 2, 1, screenRect()))(nil, gestureDisplay())
			damage(&c)
			if _, err := gestureLayerPlan(&c, "pinch"); err == nil || err.Code != protocol.CodeHierarchyFailed {
				t.Fatalf("incomplete evidence: %v", err)
			}
		})
	}
}

func TestGestureLayerCancellation(t *testing.T) {
	extra := make([]device.RawNode, 256)
	for i := range extra {
		extra[i] = gestureLayerNode(1, 2, 0, device.Rect{Left: 20, Top: 30, Right: 50, Bottom: 60})
	}
	c, _ := gestureLayerStep(true, extra...)(nil, gestureDisplay())
	checks := 0
	obs := &observationState{Projection: &Projection{Capture: &c}, Screen: c.Display, Foreground: c.Foreground,
		planningStopped: func() bool { checks++; return checks >= 4 }}
	plan, err := planStaticGesture(obs, &protocol.Operation{Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200}})
	if plan != nil || err == nil || err.Code != protocol.CodeStopped {
		t.Fatalf("cancelled scan: plan=%+v error=%v", plan, err)
	}
}

func TestGestureLayerWideShallowFront(t *testing.T) {
	// A tied batch of background buttons cannot choose a winner. The real
	// front is the nested child of the clickable root at index 1.
	extra := make([]device.RawNode, 129)
	for i := range extra {
		extra[i] = gestureLayerNode(1, 2, 0, screenRect())
	}
	extra = append(extra, gestureLayerNode(2, 3, 0, screenRect()))
	c, _ := gestureLayerStep(true, extra...)(nil, gestureDisplay())
	c.Nodes[1].Clickable, c.Nodes[1].HasClickable = true, true
	plan, err := gestureLayerPlan(&c, "double_tap")
	if err != nil || plan.ownerIndex != len(c.Nodes)-1 {
		t.Fatalf("nested foreground: plan=%+v err=%v", plan, err)
	}
	c.Nodes[20].DrawingOrder = -1
	if _, err = gestureLayerPlan(&c, "double_tap"); err == nil || err.Code != protocol.CodeAmbiguousPoint {
		t.Fatalf("incomparable branch in tied batch: %v", err)
	}
}

func TestGestureLayerUnknownBeforeClaim(t *testing.T) {
	h := newHarness(t)
	behind := gestureLayerNode(1, 2, 0, screenRect())
	tied := gestureLayerNode(1, 2, 2, screenRect())
	tied.DrawingOrder = -1
	h.device.scriptCaptures(gestureLayerStep(true, behind, tied))
	start := h.startSession()
	h.armGestureTasks()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	requireNotExecuted(t, result, protocol.CodeAmbiguousPoint)
	if result.Error.Details["scope"] != tapStaticScopePoint || result.Error.Details["reason"] != staticReasonCompetingTargets ||
		gestureObservationStatus(h, start.Observation.ID) != ObservationReady || len(gestureCalls(h)) != 0 {
		t.Fatalf("unsafe static rejection: %+v", result.Error)
	}
}
