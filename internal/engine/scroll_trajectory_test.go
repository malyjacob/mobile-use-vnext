package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func trajectoryFixture(display device.Display, r device.Rect, children ...rawNodeSpec) device.Capture {
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: display.Bounds(), Class: "android.widget.FrameLayout"},
		scrollOverlayTestList(0, r),
	}
	specs[1].ResourceID = "com.example:id/main"
	c, _ := scrollLayerFixture(append(specs, children...))(nil, display)
	return c
}

func trajectoryOp(t testing.TB, obs *observationState, index int, amount string) *protocol.Operation {
	t.Helper()
	n := publicNodeByRawIndex(obs.Projection, index)
	if !isScrollContainer(n) {
		t.Fatalf("fixture missing scroll container %d", index)
	}
	return &protocol.Operation{Type: "scroll", Direction: "down", Amount: amount, Container: &protocol.Target{UseRef: true, Ref: n.Ref}}
}

func horizontalChild(parent int, r device.Rect) rawNodeSpec {
	return rawNodeSpec{Parent: parent, Bounds: r, Class: "android.widget.HorizontalScrollView", Scrollable: true}
}

func trajectoryFeed(second bool) device.Capture {
	d := device.Display{ID: 12, Width: 1264, Height: 2780, Density: 560}
	bands := [][2]int{{360, 976}, {1242, 1932}}
	if second {
		bands = [][2]int{{312, 963}, {1190, 1482}, {1734, 2385}}
	}
	var nodes []rawNodeSpec
	for _, b := range bands {
		nodes = append(nodes, horizontalChild(1, scrollOverlayTestRect(0, b[0], 1264, b[1])))
	}
	nodes = append(nodes, horizontalChild(0, scrollOverlayTestRect(158, 140, 1106, 322)), scrollOverlayTestButton(0, scrollOverlayTestRect(0, 2419, 1264, 2591), "player"))
	return trajectoryFixture(d, scrollOverlayTestRect(0, 304, 1264, 2591), nodes...)
}

func TestScrollTrajectoryFeed(t *testing.T) {
	for _, second := range []bool{false, true} {
		obs := intentObservation(t, trajectoryFeed(second))
		plan, err := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, "page"))
		if err != nil || plan == nil || plan.start.Y-plan.end.Y != 1098 || plan.relaxLevel != relaxLevelL1 || len(plan.warnings) != 0 {
			t.Errorf("second=%t want clean 1098px, got %+v %v", second, plan, err)
		}
	}
}

func TestScrollTrajectoryBoundary(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2000, Density: 320}
	for _, y := range []int{960, 961} {
		obs := intentObservation(t, trajectoryFixture(d, d.Bounds(), horizontalChild(1, scrollOverlayTestRect(0, 96, 1080, y)), scrollOverlayTestButton(0, scrollOverlayTestRect(0, y, 1080, 2000), "mask")))
		for i, amount := range []string{"step", "half", "page", "full"} {
			p, e := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, amount))
			want := []int{240, 480, y - 1, y - 1}[i]
			if e != nil || p == nil || p.start.Y-p.end.Y != want || p.relaxLevel != relaxLevelL2 || len(p.warnings) > 0 || i >= 2 && (p.start.Y != y-1 || p.end.Y != 0) {
				t.Errorf("y=%d %s want L2 %dpx, got %+v %v", y, amount, want, p, e)
			}
		}
	}
}

func TestScrollTrajectoryCoordinateFailure(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	for _, name := range []string{"short", "missing_window", "higher_strip", "tie", "duplicate", "overflow", "no_window", "malformed"} {
		t.Run(name, func(t *testing.T) {
			r := d.Bounds()
			if name == "short" {
				r.Bottom = 20
			}
			c := trajectoryFixture(d, r)
			c.WindowListKnown = true
			w := device.WindowFact{ID: 7, SingleRect: true, Touchable: d.Bounds()}
			upper := device.WindowFact{ID: 8, Layer: 1, SingleRect: true, Touchable: scrollOverlayTestRect(0, 0, 1080, 80)}
			c.Windows = []device.WindowFact{w}
			want := protocol.CodeHierarchyFailed
			scope, reason := "", ""
			switch name {
			case "short":
				want, scope, reason = protocol.CodeNoSafeTrajectory, "target", "insufficient_travel"
			case "missing_window":
				c.Windows = []device.WindowFact{upper}
			case "higher_strip":
				c.Windows = append(c.Windows, upper)
				want, scope, reason = protocol.CodeNoSafeTrajectory, "point", "trajectory_blocked"
			case "tie":
				upper.Layer = 0
				c.Windows = append(c.Windows, upper)
				want, scope, reason = protocol.CodeAmbiguousPoint, "point", "competing_targets"
			case "duplicate":
				c.Windows = append(c.Windows, w)
			case "overflow":
				c.WindowListOverflow = true
			case "malformed":
				c.WindowListMalformed = true
			case "no_window":
				c.Windows[0].Touchable.Top = 100
				want, scope, reason = protocol.CodeNoSafeTrajectory, "point", "trajectory_blocked"
			}
			obs := intentObservation(t, c)
			op := trajectoryOp(t, obs, 1, "page")
			ref := op.Container.Ref
			if name != "missing_window" {
				op.Container = &protocol.Target{X: 540, Y: 10}
			}
			plan, e := resolveScrollPlan(obs, op)
			if plan != nil || e == nil || e.Code != want {
				t.Fatalf("want %s, got %+v %v", want, plan, e)
			}
			if scope != "" {
				sr, ok := e.Details["scope_ref"]
				if e.Details["scope"] != scope || e.Details["reason"] != reason || scope == "point" && ok || scope == "target" && sr != ref {
					t.Errorf("want %s %s, got %+v", scope, reason, e.Details)
				}
			}
		})
	}
}

func TestScrollTrajectoryUnownedCover(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2000}
	c := trajectoryFixture(d, d.Bounds(), scrollOverlayTestButton(0, scrollOverlayTestRect(0, 0, 1080, 48), "top"))
	c.WindowListKnown = true
	c.Windows = []device.WindowFact{{ID: 7, SingleRect: true, Touchable: d.Bounds()}, {ID: 8, Layer: 1, SingleRect: true, Touchable: scrollOverlayTestRect(0, 48, 1080, 2000)}}
	obs := intentObservation(t, c)
	p, e := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, "page"))
	if p != nil || e == nil || e.Code != protocol.CodeNoSafeTrajectory || e.Details["reason"] != "trajectory_blocked" || e.Details["blocking_refs"] != nil {
		t.Fatalf("irrelevant top bar blamed: %+v %+v", p, e)
	}
}

func TestScrollTrajectoryFreshWindowShrink(t *testing.T) {
	h := newHarness(t)
	step := func(top int) captureStep {
		return func(_ *fakeDevice, d device.Display) (device.Capture, error) {
			c := trajectoryFixture(d, d.Bounds())
			c.WindowListKnown = true
			c.Windows = []device.WindowFact{{ID: 7, SingleRect: true, Touchable: scrollOverlayTestRect(0, top, 1080, 2400)}}
			return c, nil
		}
	}
	old, fresh := step(0), step(1600)
	h.device.scriptCaptures(old, fresh, fresh, fresh)
	s := h.startSession()
	result := h.actP(t, "", s.Observation.ID, protocol.Operation{Type: "scroll", Direction: "down", Container: &protocol.Target{UseRef: true, Ref: scrollContainerRef(t, h)}})
	issue42RequireExecutedScroll(t, result)
	calls := swipeCalls(h)
	if len(calls) != 1 || calls[0].y1-calls[0].y2 != 384 || calls[0].y1 < 1600 {
		t.Fatalf("want 384px after window shrink, got %+v", calls)
	}
}

func trajectoryBenchmarkCase(name string) device.Capture {
	d := device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}
	r := d.Bounds()
	var children []rawNodeSpec
	switch name {
	case "feed_a", "feed_b":
		return trajectoryFeed(name == "feed_b")
	case "dense":
		for y := 0; y < 2400; y += 200 {
			children = append(children, horizontalChild(1, scrollOverlayTestRect(0, y, 1080, y+200)))
		}
	case "grid", "overflow":
		n := 63
		if name == "overflow" {
			n++
		}
		for i := 0; i < n; i++ {
			children = append(children, scrollOverlayTestButton(0, scrollOverlayTestRect(2+16*i, 64+32*i, 10+16*i, 80+32*i), "panel"))
		}
	case "branches":
		r.Bottom = 20
		for i := 0; i < 8; i++ {
			children = append(children, scrollOverlayTestList(0, r))
		}
	}
	return trajectoryFixture(d, r, children...)
}

func BenchmarkScrollTrajectory(b *testing.B) {
	for _, name := range []string{"clean", "feed_a", "feed_b", "dense", "grid", "overflow", "branches"} {
		b.Run(name, func(b *testing.B) {
			obs := intentObservation(b, trajectoryBenchmarkCase(name))
			op := trajectoryOp(b, obs, 1, "page")
			if name == "branches" {
				op.Container = &protocol.Target{X: 100, Y: 10}
			}
			b.ReportAllocs()
			for b.Loop() {
				resolveScrollPlan(obs, op)
			}
		})
	}
}

func TestScrollTrajectoryMultipleOwners(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	// The first two inner owners share the outermost vertical scope. Only
	// the left branch has a non-shared, axis-compatible parent.
	r := scrollOverlayTestRect(0, 200, 800, 1800)
	h := scrollOverlayTestRect(0, 400, 1080, 600)
	c := trajectoryFixture(d, d.Bounds(), scrollOverlayTestList(1, r), horizontalChild(2, h), horizontalChild(1, h))
	obs := intentObservation(t, c)
	op := &protocol.Operation{Type: "scroll", Direction: "down", Amount: "page", Container: &protocol.Target{X: 500, Y: 500}}
	p, e := resolveScrollPlan(obs, op)
	if e != nil || p == nil || p.containerIndex != 2 || len(p.warnings) != 1 || p.warnings[0].Code != "ambiguous_point" || len(p.warnings[0].Refs) != 0 {
		t.Fatalf("want nonshared ancestor, no competitors, got %+v %v", p, e)
	}
	obs = intentObservation(t, trajectoryBenchmarkCase("branches"))
	op.Container.Y = 10
	p, e = resolveScrollPlan(obs, op)
	if p != nil || e == nil || e.Details["reason"] != "insufficient_travel" || e.Details["scope"] != "point" || e.Details["scope_ref"] != nil {
		t.Fatalf("multiple short branches: %+v %+v", p, e)
	}
}
