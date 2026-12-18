package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func scrollLayerFixture(specs []rawNodeSpec, orders ...int) captureStep {
	return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		c := buildCapture(display, specs)
		for i := range c.Nodes {
			n := &c.Nodes[i]
			n.WindowID, n.HasWindowID = 7, true
			if i > 0 && i <= len(orders) {
				n.DrawingOrder, n.HasDrawingOrder = orders[i-1], true
			}
		}
		return c, nil
	}
}

func TestScrollTouchLayersForeground(t *testing.T) {
	front := scrollOverlayTestRect(100, 100, 980, 2300)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		scrollOverlayTestList(0, screenRect()),
		scrollOverlayTestList(0, front),
	}
	specs[1].ResourceID, specs[2].ResourceID = "back", "front"
	for _, mode := range []string{"ref", "point", "equal_ref", "equal_point"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t)
			frame := scrollLayerFixture(specs, 0, 1)
			if mode == "equal_ref" || mode == "equal_point" {
				frame = scrollLayerFixture(specs, 0, 0)
			}
			h.device.scriptCaptures(frame, frame, frame)
			start := h.startSession()
			target := scrollOverlayRefTarget(t, h, protocol.RoleScroll, front)
			if mode == "point" || mode == "equal_point" {
				target = &protocol.Target{X: 400, Y: 400}
			}
			result := h.actP(t, "", start.Observation.ID, protocol.Operation{Type: "scroll", Container: target, Direction: protocol.ScrollDirectionDown, Amount: protocol.ScrollAmountHalf})
			if result.Outcome != OutcomeExecuted {
				t.Fatalf("foreground scroll rejected: %s %+v", result.Outcome, result.Error)
			}
			calls := swipeCalls(h)
			if len(calls) != 1 || calls[0].x1 != 540 || calls[0].y1-calls[0].y2 != 528 {
				t.Fatalf("want one half scroll on foreground container, got %+v", calls)
			}
		})
	}
}

func scrollLayerInputs(t *testing.T, specs []rawNodeSpec, orders ...int) (*observationState, *tapPublicView) {
	t.Helper()
	obs, v := scrollAxisTestInputs(t, specs)
	if _, ok := ensureTapViewTopology(obs, v); !ok {
		t.Fatal("invalid source mapping")
	}
	for i := range v.capture.Nodes {
		n := &v.capture.Nodes[i]
		n.HasWindowID, n.WindowID = true, 7
		if i > 0 && i <= len(orders) {
			n.HasDrawingOrder, n.DrawingOrder = true, orders[i-1]
		}
	}
	return obs, v
}

func TestScrollTouchLayersAxes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rect  device.Rect
		order int
		ref   bool
		x     int
	}{
		{"exclusive_point", scrollOverlayTestRect(500, 0, 580, 2400), 0, false, 270},
		{"exclusive_ref_extra_axis", scrollOverlayTestRect(200, 0, 880, 2400), 0, true, 100},
		{"point_no_extra_axis", scrollOverlayTestRect(200, 0, 880, 2400), 0, false, 540},
		{"foreground_middle", scrollOverlayTestRect(500, 1100, 580, 1300), 2, false, 540},
		{"blocked_point", screenRect(), 2, false, 540},
		{"blocked_ref", screenRect(), 2, true, 540},
		{"later_blocker", screenRect(), 1, false, 540},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs, v := scrollLayerInputs(t, []rawNodeSpec{
				{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
				scrollOverlayTestList(0, screenRect()),
				scrollOverlayTestButton(0, tc.rect, "overlay"),
			}, 1, tc.order)
			target := &protocol.Target{X: 50, Y: 100}
			if tc.ref {
				target = &protocol.Target{UseRef: true, Ref: v.byRaw[1].Ref}
			}
			p, err := resolveScrollPlan(obs, &protocol.Operation{Type: "scroll", Container: target, Direction: "down"})
			if tc.x < 0 {
				if p != nil || err == nil || err.Code != protocol.CodeNoSafeTrajectory {
					t.Fatalf("expected no trajectory, got %+v %+v", p, err)
				}
				return
			}
			if err != nil || p == nil || p.start.X != tc.x || p.end.X != tc.x {
				t.Fatalf("expected x=%d: %+v %+v", tc.x, p, err)
			}
			if tc.name == "foreground_middle" && p.end.Y < 1300 && p.start.Y >= 1100 {
				t.Fatalf("segment crosses obstacle: %+v", p)
			}
		})
	}
}

func TestScrollTouchLayersDelegate(t *testing.T) {
	for _, mode := range []string{"ancestor", "guard", "wrapper"} {
		t.Run(mode, func(t *testing.T) {
			specs := []rawNodeSpec{
				{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
				{Parent: 0, Bounds: screenRect(), Class: "android.widget.FrameLayout", Text: "shell"},
				scrollOverlayTestList(1, scrollOverlayTestRect(0, 50, 1080, 2300)),
				scrollOverlayTestList(0, screenRect()),
			}
			want, container := 1, 2
			if mode == "guard" {
				specs[1].Class = "android.widget.HorizontalScrollView"
				specs[1].Scrollable = true
			}
			if mode == "ancestor" {
				specs[1] = scrollOverlayTestList(0, screenRect())
				specs[2] = scrollOverlayTestButton(1, scrollOverlayTestRect(0, 0, 500, 100), "row")
				want, container = 2, 1
			}
			obs, v := scrollLayerInputs(t, specs, 1, 0, 0)
			op := staticScrollOperation(v.byRaw[want].Ref, "down")
			p, err := resolveScrollPlan(obs, &op)
			if p == nil || p.containerIndex != container || p.directRef || p.guardRef != (mode == "guard") {
				t.Fatalf("expected delegate %d, got %+v %+v", container, p, err)
			}
		})
	}
}

func TestScrollTouchLayersRevalidate(t *testing.T) {
	side := scrollOverlayTestRect(500, 0, 580, 2400)
	for _, tc := range []struct {
		name            string
		original, fresh device.Rect
		order, x        int
	}{
		{"keep_original", side, screenRect(), 0, 270},
		{"keep_despite_new_background", screenRect(), side, 0, 540},
		{"replan", screenRect(), side, 2, 270},
		{"blocked", screenRect(), screenRect(), 2, -1},
	} {
		for _, mode := range []string{"ref", "point"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				frame := func(r device.Rect, order int) captureStep {
					specs := []rawNodeSpec{
						{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
						scrollOverlayTestList(0, screenRect()),
						scrollOverlayTestButton(0, r, "obstacle"),
					}
					if tc.name == "blocked" {
						specs = append(specs, scrollOverlayTestButton(0, screenRect(), "background"))
					}
					return scrollLayerFixture(specs, 1, order, 0)
				}
				h := newHarness(t)
				h.device.scriptCaptures(frame(tc.original, 0))
				start := h.startSession()
				target := &protocol.Target{X: 40, Y: 100}
				if mode == "ref" {
					target = scrollOverlayRefTarget(t, h, protocol.RoleScroll, screenRect())
				}
				fresh := frame(tc.fresh, tc.order)
				h.device.scriptCaptures(fresh, fresh, fresh)
				result := h.actP(t, "", start.Observation.ID, protocol.Operation{Type: "scroll", Container: target, Direction: "down"})
				if tc.x < 0 {
					requireActRejectionDetails(t, result, "scroll", target.Ref, targetChangedReasonTrajectoryBlocked)
					requireDeliveredActBlocker(t, h, result, "obstacle")
					if refs, _ := result.Error.Details["blocking_refs"].([]string); len(refs) != 1 {
						t.Fatalf("unexpected blockers %v", refs)
					}
					proposalRequireNoDispatch(t, h)
					return
				}
				issue42RequireExecutedScroll(t, result)
				proposalRequireSwipe(t, h, swipeCall{displayID: 12, x1: tc.x, y1: 1776, x2: tc.x, y2: 624, durationMS: 400})
			})
		}
	}
}

func TestScrollTouchLayersSelector(t *testing.T) {
	for _, mode := range []string{"flip", "tie", "remove_background", "add_background", "window_change"} {
		t.Run(mode, func(t *testing.T) {
			specs := scrollPageSpecs(screenRect(), device.Rect{Top: 1000})
			specs[1].ResourceID = "front"
			back := scrollOverlayTestList(0, scrollOverlayTestRect(0, 0, 550, 500))
			back.ResourceID = "back"
			frame := func(rows []rawNodeSpec, ord int) captureStep {
				if ord < 0 {
					return scrollLayerFixture(rows, 1)
				}
				return scrollLayerFixture(append(rows, back), 1, 0, 0, 0, ord)
			}
			orig, next := 0, 0
			switch mode {
			case "flip":
				next = 2
			case "tie":
				next = 1
			case "remove_background":
				next = -1
			case "add_background":
				orig = -1
			}
			h := newHarness(t)
			h.device.scriptCaptures(frame(specs, orig))
			start := h.startSession()
			fresh := frame(specs, next)
			if mode == "window_change" {
				oldStep := fresh
				fresh = func(d *fakeDevice, display device.Display) (device.Capture, error) {
					c, err := oldStep(d, display)
					for i := range c.Nodes {
						c.Nodes[i].WindowID++
					}
					return c, err
				}
			}
			if mode == "remove_background" || mode == "add_background" {
				post := frame(scrollPageSpecsMoved(specs, -80), next)
				h.device.scriptCaptures(fresh, post, post)
			} else {
				h.device.scriptCaptures(fresh, fresh, fresh)
			}
			result := h.actP(t, "", start.Observation.ID, protocol.Operation{Type: "scroll", Container: &protocol.Target{X: 200, Y: 200}, Direction: "down"})
			if mode == "remove_background" || mode == "add_background" {
				issue42RequireExecutedScroll(t, result)
				requireEffect(t, result, protocol.EffectObserved)
				want := swipeCall{displayID: 12, x1: 540, y1: 1776, x2: 540, y2: 624, durationMS: 400}
				if mode == "remove_background" {
					// The original exclusive span was [500,2400).
					want.y1, want.y2 = 1906, 994
				}
				proposalRequireSwipe(t, h, want)
				return
			}
			if mode == "flip" || mode == "tie" {
				issue42RequireExecutedScroll(t, result)
				if len(swipeCalls(h)) != 1 {
					t.Fatal("must dispatch selected container once")
				}
				return
			}
			requireActRejectionDetails(t, result, "scroll", "", targetChangedReasonPointChanged)
			proposalRequireNoDispatch(t, h)
		})
	}
}

func TestScrollTouchLayersCandidates(t *testing.T) {
	for _, reversed := range []bool{false, true} {
		specs := []rawNodeSpec{
			{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
			scrollOverlayTestList(0, screenRect()),
			{Parent: 0, Bounds: screenRect(), Class: "android.view.View", Clickable: true},
		}
		list := 1
		if reversed {
			specs[1], specs[2] = specs[2], specs[1]
			list = 2
		}
		orders := []int{0, 0}
		orders[list-1] = 1
		obs, v := scrollLayerInputs(t, specs, orders...)
		n := v.byRaw[list]
		op := staticScrollOperation(n.Ref, "down")
		p, err := resolveScrollPlan(obs, &op)
		if p == nil {
			t.Fatal(err)
		}
		got := buildFilteredScrollCandidates(obs, v, &op, nil, []candidateEntry{{node: n, relation: candidateRelationPageScroll}})
		proposalRequireCandidateExecutable(t, got, n.Ref)
	}
}

func TestScrollTouchLayersGuardrails(t *testing.T) {
	root := rawNodeSpec{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"}
	full := scrollOverlayTestList(0, screenRect())
	point := protocol.Operation{Type: "scroll", Container: &protocol.Target{X: 200, Y: 200}, Direction: "down"}
	t.Run("axis_conflict_in_front", func(t *testing.T) {
		horizontal := scrollOverlayTestList(0, scrollOverlayTestRect(0, 0, 1080, 400))
		horizontal.Class = "android.widget.HorizontalScrollView"
		obs, _ := scrollLayerInputs(t, []rawNodeSpec{root, full, horizontal}, 0, 1)
		if p, err := resolveScrollPlan(obs, &point); p == nil || err != nil || p.containerIndex != 1 || len(p.warnings) != 1 || p.warnings[0].Code != "ambiguous_point" {
			t.Fatalf("must not promote the lower list: %+v %+v", p, err)
		}
	})
	t.Run("no_partial_winner", func(t *testing.T) {
		horizontal := scrollOverlayTestList(0, scrollOverlayTestRect(0, 0, 1080, 400))
		horizontal.Class = "android.widget.HorizontalScrollView"
		obs, v := scrollLayerInputs(t, []rawNodeSpec{root, full, horizontal, horizontal}, 0, 1, 1)
		v.capture.Nodes[3].HasWindowID = false
		if p, err := resolveScrollPlan(obs, &point); p == nil || err != nil || p.containerIndex != 1 || p.start.Y < 400 || p.end.Y < 400 {
			t.Fatalf("cannot accept the only vertical list behind tied owners: %+v %+v", p, err)
		}
	})
	t.Run("full_cover_blocks_ancestor_fallback", func(t *testing.T) {
		r := scrollOverlayTestRect(0, 0, 1080, 400)
		obs, _ := scrollLayerInputs(t, []rawNodeSpec{root, full, scrollOverlayTestList(1, r), scrollOverlayTestButton(0, r, "cover")}, 0, 1, 2)
		if p, err := resolveScrollPlan(obs, &point); p == nil || err != nil || p.containerIndex != 2 || p.relaxLevel != relaxLevelL2 {
			t.Fatalf("must keep selected inner container on L2: %+v %+v", p, err)
		}
	})
	t.Run("background_child_without_order", func(t *testing.T) {
		obs, v := scrollLayerInputs(t, []rawNodeSpec{root, full, full, scrollOverlayTestButton(2, screenRect(), "uncertain")}, 1, 0, 0)
		v.capture.Nodes[3].Truncated = true
		op := staticScrollOperation(v.byRaw[1].Ref, "down")
		p, err := resolveScrollPlan(obs, &op)
		if p != nil || err == nil || err.Code != protocol.CodeNoSafeTrajectory {
			t.Fatalf("damaged child escaped proof: %+v %+v", p, err)
		}
		refs, _ := err.Details["blocking_refs"].([]string)
		if len(refs) != 1 || refs[0] != v.byRaw[3].Ref {
			t.Fatalf("expected only child blocker, got %v", refs)
		}
	})
	t.Run("covered_candidate_both_orders", func(t *testing.T) {
		for _, orders := range [][]int{{0, 1}, {1, 0}} {
			obs, v := scrollLayerInputs(t, []rawNodeSpec{root, full, full}, orders...)
			entries := collectPageScrollCandidates(obs, v, "")
			got := buildFilteredScrollCandidates(obs, v, &point, nil, entries)
			front := v.byRaw[1+orders[1]].Ref
			proposalRequireCandidateRefs(t, got, front)
			proposalRequireCandidateExecutable(t, got, front)
		}
	})
	t.Run("normal_before_minimum", func(t *testing.T) {
		small := scrollOverlayTestList(0, scrollOverlayTestRect(0, 0, 1080, 200))
		obs, v := scrollLayerInputs(t, []rawNodeSpec{root, small, scrollOverlayTestButton(0, scrollOverlayTestRect(0, 100, 1080, 200), "back")}, 1, 0)
		op := staticScrollOperation(v.byRaw[1].Ref, "down")
		p, err := resolveScrollPlan(obs, &op)
		if err != nil || p == nil || p.start.Y-p.end.Y != 91 {
			t.Fatalf("normal travel with overlap must precede exclusive minimum: %+v %+v", p, err)
		}
	})
}

func TestScrollTouchLayersWindowAndCancellation(t *testing.T) {
	op := protocol.Operation{Type: "scroll", Container: &protocol.Target{X: 100, Y: 100}, Direction: "down"}
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		scrollOverlayTestList(0, screenRect()),
	}
	t.Run("empty_upper_window", func(t *testing.T) {
		obs, v := scrollLayerInputs(t, specs, 1)
		v.capture.WindowListKnown = true
		v.capture.Windows = []device.WindowFact{
			{ID: 7, Layer: 0, SingleRect: true, Touchable: screenRect()},
			{ID: 8, Layer: 1, SingleRect: true, Touchable: screenRect()},
		}
		if p, err := resolveScrollPlan(obs, &op); p != nil || err == nil || err.Code != protocol.CodeNoSafeTrajectory {
			t.Fatalf("unreadable upper window bypassed: %+v %+v", p, err)
		}
	})
	t.Run("cancel_scan", func(t *testing.T) {
		for i := 0; i < 256; i++ {
			specs = append(specs, scrollOverlayTestButton(0, screenRect(), "row"))
		}
		obs, _ := scrollLayerInputs(t, specs, 1)
		checks := 0
		obs.planningStopped = func() bool { checks++; return checks >= 3 }
		if p, err := resolveScrollPlan(obs, &op); p != nil || err == nil || checks < 3 {
			t.Fatalf("partial scan accepted: %+v %+v checks=%d", p, err, checks)
		}
	})
}
