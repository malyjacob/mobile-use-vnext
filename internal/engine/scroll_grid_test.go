package engine

import (
	"slices"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestScrollTrajectoryTravelAndEdges(t *testing.T) {
	display := device.Display{ID: 12, Width: 1264, Height: 2780, Density: 560}
	r := scrollOverlayTestRect
	for size, wants := range map[int][4]int{20: {32, 48, 48, 48}, 80: {32, 48, 48, 54}, 100: {32, 48, 48, 68}} {
		box := r(0, 1300, 1264, 1300+size)
		obs := intentObservation(t, trajectoryFixture(display, box))
		for i, amount := range []string{"step", "half", "page", "full"} {
			p, e := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, amount))
			if e != nil || p == nil || p.start.Y-p.end.Y != wants[i] || !box.Contains(p.start.X, p.start.Y) || !display.Bounds().Contains(p.end.X, p.end.Y) || size == 20 && box.Contains(p.end.X, p.end.Y) {
				t.Fatalf("size %d, %s: %+v %v", size, amount, p, e)
			}
		}
	}
	for _, tc := range []struct{ density, want int }{{560, 112}, {0, 63}, {1, 24}, {2000, 210}} {
		if got := scrollInterior(display.Bounds(), tc.density); got != r(tc.want, tc.want, 1264-tc.want, 2780-tc.want) {
			t.Errorf("dpi=%d: %+v", tc.density, got)
		}
	}
	for _, height := range []int{800, 2400} {
		g, ok := newScrollGeometry(r(0, 0, 1080, height), screenRect(), 0, "down", "page")
		if !ok {
			t.Fatal("missing geometry")
		}
		limit := g.travel + map[int]int{800: 8, 2400: 23}[height]
		start := scrollPoint{540, height - 10}
		for _, n := range []int{47, 48, limit, limit + 1} {
			if ok := g.validPrior(start, scrollPoint{540, start.Y - n}); ok != (n >= 48 && n <= limit) {
				t.Fatalf("height=%d prior=%d accepted=%t", height, n, ok)
			}
		}
	}
	// A reachable 1px slit outside the preferred interior must remain eligible.
	for _, amt := range []string{"step", "page"} {
		minDist := map[string]int{"step": 32, "page": 48}[amt]
		for _, height := range []int{minDist, minDist + 1} {
			obs := intentObservation(t, trajectoryFixture(display, r(0, 0, 20, height)))
			p, e := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, amt))
			if height == minDist {
				if e == nil || e.Details["reason"] != "insufficient_travel" || p != nil {
					t.Fatalf("expected insufficient travel: %+v %v", p, e)
				}
			} else if e != nil || p == nil || p.start.Y != minDist || p.end.Y != 0 {
				t.Fatalf("last pixel missed: %+v %v", p, e)
			}
		}
	}
}

func TestScrollTrajectoryRanking(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2000}
	s := trajectoryScope(t, trajectoryFixture(d, d.Bounds()))
	band := func(top, bottom int) tapBlockedRect {
		return tapBlockedRect{rect: scrollOverlayTestRect(0, top, 1080, bottom)}
	}
	s.hard = []tapBlockedRect{band(900, 2000)}
	s.ortho = []tapBlockedRect{band(100, 900)}
	if p := s.search(relaxLevelL3, nil, false); p.level != relaxLevelL2 || p.travel != 899 {
		t.Fatalf("L1 truncated the L2 alternative: %+v", p)
	}
	s.facts.soft, s.ortho = s.ortho, nil
	if p := s.search(relaxLevelL3, nil, false); p.level != relaxLevelL1 || !p.soft || p.travel != 899 {
		t.Fatalf("soft background shortened travel: %+v", p)
	}
	s.facts.soft = nil
	s.risks = []scrollRisk{{tapBlockedRect: band(100, 900), key: scrollRiskKey{sameAction: true}}}
	if p := s.search(relaxLevelL3, nil, false); p.level != relaxLevelL1 || p.travel != 99 {
		t.Fatalf("L3 overruled benign start: %+v", p)
	}
	s.risks = append(s.risks, scrollRisk{tapBlockedRect: band(48, 100)})
	if p := s.search(relaxLevelL3, nil, false); p.level != relaxLevelL3 || p.travel != 99 {
		t.Fatalf("risk priority lost: %+v", p)
	}
	s.risks = nil
	s.hard = nil
	s.ortho = []tapBlockedRect{band(1200, 2000)}
	if p := s.search(relaxLevelL3, nil, false); p.travel != 960 || p.level != relaxLevelL1 {
		t.Fatalf("equal travel must prefer L1: %+v", p)
	}
}

func TestScrollTrajectoryGridBudget(t *testing.T) {
	r := scrollOverlayTestRect
	s := trajectoryScope(t, trajectoryBenchmarkCase("grid"))
	g := s.gridEdges()
	if g == nil || len(g.xs) != 128 || len(g.ys) != 128 {
		t.Fatal("128 edges must fit")
	}
	// Contribute just one x edge, reusing the existing y endpoints.
	s.hard = append(s.hard, tapBlockedRect{rect: r(0, 64, 1, 80)})
	if s.gridEdges() != nil {
		t.Fatal("129 edges must trigger sampling")
	}
	p := s.search(relaxLevelL3, nil, false)
	if p.travel != 1152 || !slices.Contains(s.samples(), p.start) {
		t.Fatalf("invalid sample: %+v", p)
	}
	for i := 0; i < 4; i++ {
		if q := s.search(relaxLevelL3, nil, false); p != q {
			t.Fatalf("nondeterministic: %+v %+v", p, q)
		}
	}
	s.hard = append(s.hard, tapBlockedRect{rect: r(0, 0, 37, 2400)}, tapBlockedRect{rect: r(38, 0, 1080, 2400)})
	if s.cellAt(scrollPoint{37, 1400}).level != relaxLevelL1 || s.search(relaxLevelL3, nil, false).travel != 0 {
		t.Fatal("unsampled 1px slit must not authorize dispatch")
	}
	s.hard = s.hard[len(s.hard)-2:]
	if p := s.search(relaxLevelL3, nil, false); p.travel != 1152 || p.start.X != 37 {
		t.Fatalf("exact grid missed slit: %+v", p)
	}
	risk, old := scrollRiskReselectFixture(t, false, 150)
	for i := range risk.risks {
		risk.risks[i].key.resource = "new"
	}
	if risk.gridEdges() != nil {
		t.Fatal("risk fixture needs overflow")
	}
	if p, f := risk.plan("ref", scrollModeDirect, old); p != nil || f.reason != staticReasonTrajectoryBlocked || !slices.Contains(f.refs(), risk.risks[0].owner.Ref) {
		t.Fatalf("sample ignored new risk: %+v %+v", p, f)
	}
}

func TestScrollTrajectoryEffectiveBlockers(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2000}
	r := scrollOverlayTestRect
	s := trajectoryScope(t, trajectoryFixture(d, d.Bounds(), scrollOverlayTestButton(0, r(0, 30, 1080, 2000), "mask")))
	p, f := s.plan("ref", scrollModeDirect, nil)
	if p != nil || f.reason != staticReasonTrajectoryBlocked || !slices.Equal(f.refs(), []string{s.facts.view.byRaw[2].Ref}) {
		t.Fatalf("last 30px: %+v %+v", p, f)
	}
	s = trajectoryScope(t, trajectoryFixture(d, d.Bounds(), scrollOverlayTestButton(0, r(0, 0, 840, 2000), "left"), scrollOverlayTestButton(0, r(850, 0, 1080, 2000), "right"), scrollOverlayTestButton(0, r(500, 0, 1080, 1400), "third"), scrollOverlayTestList(1, r(800, 0, 860, 2000))))
	s.hard = append(s.hard, tapBlockedRect{rect: r(0, 0, 800, 2000)})
	f = s.failure(nil)
	refs := s.facts.view.byRaw
	// After removing the unowned part, the three buttons cover 40*1952,
	// 230*1952, 280*1352 pixels. The list still qualifies as a candidate.
	if !slices.Equal(f.refs(), []string{refs[3].Ref, refs[4].Ref, refs[5].Ref}) || len(f.blockingScrollNodes) != 1 {
		t.Fatalf("effective coverage: %+v", f)
	}
	// The list drops below the three largest contributors.
	s.hard[len(s.hard)-2].rect.Left = 840
	f = s.failure(nil)
	if !slices.Equal(f.refs(), []string{refs[3].Ref, refs[4].Ref, refs[2].Ref}) || !slices.Equal(f.blockingScrollNodes, []*protocol.Node{refs[5]}) {
		t.Fatalf("candidate incorrectly truncated with refs: %+v", f)
	}
}

func TestScrollTrajectoryCancellation(t *testing.T) {
	for _, stage := range []string{"counts", "blocks", "reselect", "area", "candidate"} {
		t.Run(stage, func(t *testing.T) {
			s := trajectoryScope(t, trajectoryBenchmarkCase("grid"))
			grid := s.gridEdges()
			if !grid.fill(s) {
				t.Fatal("setup failed")
			}
			calls := 0
			stop := func() bool { calls++; return calls >= 6 }
			s.facts.view.stopped = stop
			switch stage {
			case "counts":
				if grid.fill(s) {
					t.Fatal("accepted incomplete grid")
				}
			case "blocks":
				grid.blocks(s, relaxLevelL1, relaxLevelL2, func(device.Rect, scrollCell) {
					if calls >= 6 {
						t.Fatal("visit after cancellation")
					}
				})
			case "reselect":
				rs, old := scrollRiskReselectFixture(t, false, 96)
				rs.facts.view.stopped = stop
				if p, _ := rs.plan("ref", scrollModeDirect, old); p != nil {
					t.Fatal("reselected after cancellation")
				}
			case "area":
				rs := make([]device.Rect, 512)
				for i := range rs {
					rs[i] = s.base
				}
				if scrollUnionArea(rs, stop) != 0 {
					t.Fatal("partial area accepted")
				}
			case "candidate":
				obs, v := trajectoryView(t, trajectoryBenchmarkCase("grid"))
				v.stopped = stop
				if tryPlanScrollBase(obs, v, v.byRaw[1], "down", "page") {
					t.Fatal("partial candidate accepted")
				}
			}
			if calls < 6 {
				t.Fatal("cancellation never observed")
			}
		})
	}
}

func TestScrollTrajectoryDelegateAdmission(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	panel := r(0, 1600, 1080, 2000)
	build := func(withPanel bool) (*observationState, *tapPublicView) {
		c := []rawNodeSpec{
			{Parent: -1, Bounds: d.Bounds(), Class: "android.widget.FrameLayout"},
			{Parent: 0, Bounds: d.Bounds(), Class: "android.widget.FrameLayout", Text: "shell"},
			scrollOverlayTestList(1, d.Bounds()),
		}
		if withPanel {
			c = append(c, rawNodeSpec{Parent: 0, Bounds: panel, Class: "android.widget.FrameLayout", Text: "panel"}, scrollOverlayTestButton(3, r(0, 1800, 1080, 2000), "action"))
		}
		capture, _ := scrollLayerFixture(c, 1, 0, 2, 0)(nil, d)
		return trajectoryView(t, capture)
	}
	plan := func(obs *observationState, v *tapPublicView) *scrollPlan {
		op := staticScrollOperation(v.byRaw[1].Ref, "down")
		p, e := resolveScrollPlan(obs, &op)
		if e != nil || p == nil || p.mode != scrollModeInnerFallback || p.containerIndex != 2 {
			t.Fatalf("delegate lost: %+v %v", p, e)
		}
		return p
	}
	before := plan(build(false))
	obs, v := build(true)
	after := plan(obs, v)
	if before.start.Y != 1776 || panel.Contains(after.start.X, after.start.Y) || after.start.Y-after.end.Y != 1152 {
		t.Fatalf("panel admission: %+v %+v", before, after)
	}
	s := prepareScrollScope(obs.Projection, refFacts(v, v.byRaw[2], true), "down", "page", true)
	replanned, f := s.plan("ref", scrollModeInnerFallback, before)
	if replanned == nil || replanned.start != after.start || replanned.end != after.end {
		t.Fatalf("missing fresh panel mask: %+v %+v", replanned, f)
	}
	explicit, _ := planDirectScroll(obs.Projection, refFacts(v, v.byRaw[2], true), "down", "page")
	if explicit == nil || explicit.start != before.start {
		t.Fatalf("admission mask leaked to explicit ref: %+v", explicit)
	}
}

func TestScrollTrajectoryGestureMargin(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	for _, axis := range []protocol.Axis{protocol.AxisY, protocol.AxisX, ""} {
		for _, level := range []int{relaxLevelL1, relaxLevelL2, relaxLevelL3} {
			// A tall generic child must stay unknown rather than triggering the flat-strip guard.
			c := trajectoryFixture(d, d.Bounds(), rawNodeSpec{Parent: 1, Bounds: r(0, 1799, 1080, 2400), Class: "android.view.View", Scrollable: true})
			obs, v := trajectoryView(t, c)
			v.byRaw[2].Axis = axis
			s := prepareScrollScope(obs.Projection, refFacts(v, v.byRaw[1], true), "down", "page", false)
			view := &gestureFrameView{frame: &sampleFrame{}, viewport: 1, scope: s}
			clue := &gestureSettleClue{kind: "scroll", vertical: true, contentSign: -1, scroll: &scrollFrame{start: scrollPoint{540, 1776}, end: scrollPoint{540, 624}, relaxLevel: level}}
			sample := &gestureMotionSample{moving: true, rawValid: true, c: &gestureTree{index: 2, key: gestureNodeKey{Scrollable: true}}}
			restricted := axis == protocol.AxisY || axis == "" && level < relaxLevelL3 || axis == protocol.AxisX && level == relaxLevelL1
			for _, tc := range []struct {
				name       string
				box        device.Rect
				sign, want int
			}{
				{"approach", r(0, 1799, 1080, 2400), -1, 22},
				{"depart", r(0, 1799, 1080, 2400), 1, gestureMarginUnbounded},
				{"middle_away", r(0, 770, 1080, 1450), -1, gestureMarginUnbounded},
				{"middle_towards", r(0, 770, 1080, 1450), 1, 326},
				{"beside", r(0, 1799, 400, 2400), -1, gestureMarginUnbounded},
				{"touching", r(0, 1777, 1080, 2400), -1, 0},
			} {
				sample.c.raw = tc.box
				clue.contentSign = tc.sign
				want := tc.want
				if !restricted {
					want = gestureMarginUnbounded
				}
				m, ok := gestureMarginAtC(clue, view, []*gestureMotionSample{sample})
				if m != want || ok != (want > 0) {
					t.Fatalf("axis=%q level=%d %s: margin=%d ok=%t want=%d", axis, level, tc.name, m, ok, want)
				}
			}
			delete(v.byRaw, 2)
			if _, ok := gestureMarginAtC(clue, view, []*gestureMotionSample{sample}); ok {
				t.Fatal("missing mapping must fall back to strict comparison")
			}
			v.stopped = func() bool { return true }
			if gestureScrollAxisUsable(clue, *view) {
				t.Fatal("cancelled frame usable")
			}
		}
	}
}
