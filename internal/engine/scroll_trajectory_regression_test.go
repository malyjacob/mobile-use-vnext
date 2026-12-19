package engine

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestScrollTrajectoryGesturePathAtC(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	baseStart, baseEnd := scrollPoint{X: 540, Y: 1776}, scrollPoint{X: 540, Y: 624}

	t.Run("window_blocks_all", func(t *testing.T) {
		c := trajectoryFixture(d, d.Bounds())
		c.WindowListKnown = true
		c.Windows = []device.WindowFact{
			{ID: 7, Layer: 0, SingleRect: true, Touchable: d.Bounds()},
			{ID: 8, Layer: 1, SingleRect: true, Touchable: d.Bounds()},
		}
		s := trajectoryScope(t, c)
		view := &gestureFrameView{frame: &sampleFrame{}, viewport: 1, scope: s}
		clue := &gestureSettleClue{
			kind: "scroll", vertical: true, contentSign: -1,
			scroll: &scrollFrame{start: baseStart, end: baseEnd, relaxLevel: relaxLevelL1},
		}
		if p, ok := gesturePathAtC(clue, view); ok {
			t.Fatalf("hard-blocked C start accepted: %+v", p)
		}
		if m, ok := gestureMarginAtC(clue, view, nil); ok {
			t.Fatalf("hard-blocked C frame produced margin %d", m)
		}
	})

	t.Run("external_button_on_start_replans", func(t *testing.T) {
		btn := r(400, 1700, 700, 1850)
		c := trajectoryFixture(d, d.Bounds(), scrollOverlayTestButton(0, btn, "cover"))
		s := trajectoryScope(t, c)
		view := &gestureFrameView{frame: &sampleFrame{}, viewport: 1, scope: s}
		clue := &gestureSettleClue{
			kind: "scroll", vertical: true, contentSign: -1,
			scroll: &scrollFrame{start: baseStart, end: baseEnd, relaxLevel: relaxLevelL1},
		}
		p, ok := gesturePathAtC(clue, view)
		if !ok || btn.Contains(p.start.X, p.start.Y) {
			t.Fatalf("want replanned start outside button, got ok=%t plan=%+v", ok, p)
		}
	})

	t.Run("tier_ceiling_l1_rejects_l2_start", func(t *testing.T) {
		c := trajectoryFixture(d, d.Bounds(), horizontalChild(1, r(0, 1600, 1080, 2400)))
		s := trajectoryScope(t, c)
		view := &gestureFrameView{frame: &sampleFrame{}, viewport: 1, scope: s}
		l1Clue := &gestureSettleClue{
			kind: "scroll", vertical: true, contentSign: -1,
			scroll: &scrollFrame{start: baseStart, end: baseEnd, relaxLevel: relaxLevelL1},
		}
		p, ok := gesturePathAtC(l1Clue, view)
		if !ok || p.start.Y >= 1600 {
			t.Fatalf("L1 clue reused L2 start: ok=%t plan=%+v", ok, p)
		}
		l2Clue := &gestureSettleClue{
			kind: "scroll", vertical: true, contentSign: -1,
			scroll: &scrollFrame{start: baseStart, end: baseEnd, relaxLevel: relaxLevelL2},
		}
		p, ok = gesturePathAtC(l2Clue, view)
		if !ok || p.start != baseStart {
			t.Fatalf("L2 clue failed to reuse valid L2 start: ok=%t plan=%+v", ok, p)
		}
	})

	t.Run("moving_same_axis_child_on_start_replans", func(t *testing.T) {
		c := trajectoryFixture(d, d.Bounds(), scrollOverlayTestList(1, r(0, 1700, 1080, 2400)))
		s := trajectoryScope(t, c)
		view := &gestureFrameView{frame: &sampleFrame{}, viewport: 1, scope: s}
		clue := &gestureSettleClue{
			kind: "scroll", vertical: true, contentSign: -1,
			scroll: &scrollFrame{start: baseStart, end: baseEnd, relaxLevel: relaxLevelL1},
		}
		p, ok := gesturePathAtC(clue, view)
		if !ok || p.start.Y >= 1700 {
			t.Fatalf("want replanned start above same-axis child, got ok=%t plan=%+v", ok, p)
		}
	})
}

func TestScrollTrajectoryFailureCancellation(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect

	t.Run("unowned_union_cancel", func(t *testing.T) {
		s := trajectoryScope(t, trajectoryFixture(d, d.Bounds(), scrollOverlayTestButton(0, r(0, 48, 1080, 2400), "owned")))
		for i := 0; i < 128; i++ {
			s.hard = append(s.hard, tapBlockedRect{rect: r(0, 48, 1080, 2400)})
		}
		calls := 0
		s.facts.view.stopped = func() bool { calls++; return calls >= 6 }
		f := s.failure(nil)
		if !f.invalid {
			t.Fatalf("cancelled unowned union returned valid failure: calls=%d %+v", calls, f)
		}
	})

	t.Run("owned_deduct_cancel", func(t *testing.T) {
		s := trajectoryScope(t, trajectoryFixture(d, d.Bounds(), scrollOverlayTestButton(0, r(0, 48, 1080, 2400), "owned")))
		// 1 owned rect at index 0 + 63 unowned rects (indices 1..63, 126 sweep edges)
		// so the outer loop only checks stopped() at i=0 before add(hard[0]).
		for i := 0; i < 63; i++ {
			s.hard = append(s.hard, tapBlockedRect{rect: r(0, 48, 500, 100)})
		}
		calls := 0
		s.facts.view.stopped = func() bool { calls++; return calls >= 8 }
		f := s.failure(nil)
		if !f.invalid {
			t.Fatalf("cancelled owned deduction returned valid failure: calls=%d %+v", calls, f)
		}
	})

	t.Run("excess_cancel", func(t *testing.T) {
		rs, old := scrollRiskReselectFixture(t, true, 96)
		calls := 0
		rs.facts.view.stopped = func() bool { calls++; return calls >= 6 }
		f := rs.failure(old)
		if !f.invalid {
			t.Fatalf("cancelled excess contributions returned valid failure: calls=%d %+v", calls, f)
		}
	})
}

func TestScrollTrajectoryOverlayHalfThreshold(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect

	for _, tc := range []struct {
		name      string
		touchable int
		want      bool
	}{
		// f.base=[0,0,1080,80), geom.starts=[0,48,1080,80) (32px = 40% < 50% of f.base).
		// Mask [0,48,1080,2000) is huge in public rect [0,0,1080,2000), but only 40% of f.base.
		{"below_half_of_base", 80, false},
		// f.base=[0,0,1080,100), geom.starts=[0,48,1080,100) (52px = 52% >= 50% of f.base).
		{"at_least_half_of_base", 100, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := trajectoryFixture(d, r(0, 0, 1080, 2000), scrollOverlayTestList(1, r(0, 48, 1080, 100)))
			c.WindowListKnown = true
			c.Windows = []device.WindowFact{{ID: 7, Layer: 0, SingleRect: true, Touchable: r(0, 0, 1080, tc.touchable)}}
			obs, v := trajectoryView(t, c)
			ctx := newScrollOverlayContext(obs, v)
			cand := v.byRaw[1]
			got := ctx.masksBlockScroll(cand, ctx.nodes[v.info[cand].order].rect, []device.Rect{r(0, 48, 1080, 2000)}, "down", "page")
			if got != tc.want {
				t.Fatalf("touchable=%d: masksBlockScroll=%t, want %t", tc.touchable, got, tc.want)
			}
		})
	}
}

func TestScrollTrajectoryWindowChangeLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buffer strings.Builder
		logger := eventlog.New(&buffer, "instance-test")
		defer logger.Close()
		h := newHarnessWithLogger(t, true, logger)
		page := func(winID int) captureStep {
			return func(_ *fakeDevice, d device.Display) (device.Capture, error) {
				c := trajectoryFixture(d, d.Bounds())
				trajectoryWindow(&c, winID)
				c.Nodes[1].WindowID = winID
				return c, nil
			}
		}
		h.device.scriptCaptures(page(7))
		start := h.startSession()
		ref := mustFindFirstNodeWithAction(t, currentTree(t, h.engine).Root, protocol.ActionSwipe).Ref
		h.device.scriptCaptures(page(8), page(8))
		result := h.actP(t, "Pwinlog", start.Observation.ID, staticScrollOperation(ref, "down"))
		requireActRejectionDetails(t, result, "scroll", ref, targetChangedReasonPointChanged)
		logger.Close()
		var line string
		for _, candidate := range strings.Split(buffer.String(), "\n") {
			if strings.Contains(candidate, "scroll.revalidate") {
				line = candidate
			}
		}
		if line == "" || !strings.Contains(line, `reason="point_changed"`) && !strings.Contains(line, "reason=point_changed") || !strings.Contains(line, "proven=false") {
			t.Fatalf("missing scroll.revalidate point_changed log:\n%s", buffer.String())
		}
	})
}

func TestScrollTrajectoryFourDirectionsProperty(t *testing.T) {
	r := scrollOverlayTestRect
	bruteBest := func(s *scrollScope) (ok bool, level int, risk overlapScore, travel int) {
		for y := s.starts.Top; y < s.starts.Bottom; y++ {
			for x := s.starts.Left; x < s.starts.Right; x++ {
				pt := scrollPoint{X: x, Y: y}
				c := s.cellAt(pt)
				if c.level == scrollBlocked {
					continue
				}
				d := min(s.travel, s.distanceToEdge(axisCoordinate(pt, s.vertical)))
				if d < s.minimum {
					continue
				}
				better := !ok
				if !better {
					cL3, bL3 := c.level == relaxLevelL3, level == relaxLevelL3
					switch {
					case cL3 != bL3:
						better = !cL3
					case c.risk != risk:
						better = c.risk.less(risk)
					case d != travel:
						better = d > travel
					case c.level != level:
						better = c.level < level
					}
				}
				if better {
					ok, level, risk, travel = true, c.level, c.risk, d
				}
			}
		}
		return ok, level, risk, travel
	}

	dirs := []struct {
		dir    string
		width  int
		height int
	}{
		{protocol.ScrollDirectionDown, 120, 160},
		{protocol.ScrollDirectionUp, 120, 160},
		{protocol.ScrollDirectionRight, 160, 120},
		{protocol.ScrollDirectionLeft, 160, 120},
	}

	for _, dc := range dirs {
		t.Run("exhaustive/"+dc.dir, func(t *testing.T) {
			d := device.Display{ID: 12, Width: dc.width, Height: dc.height}
			for _, layout := range []string{"clean", "benign_l1_vs_l2", "l1_soft", "l3_mixed"} {
				for _, amount := range []string{"step", "half", "page", "full"} {
					obs, v := trajectoryView(t, trajectoryFixture(d, d.Bounds()))
					s := prepareScrollScope(obs.Projection, refFacts(v, v.byRaw[1], true), dc.dir, amount, false)
					switch layout {
					case "benign_l1_vs_l2":
						if s.vertical {
							s.hard = []tapBlockedRect{{rect: r(0, 110, 120, 160)}}
							s.ortho = []tapBlockedRect{{rect: r(0, 60, 120, 110)}}
						} else {
							s.hard = []tapBlockedRect{{rect: r(110, 0, 160, 120)}}
							s.ortho = []tapBlockedRect{{rect: r(60, 0, 110, 120)}}
						}
					case "l1_soft":
						if s.vertical {
							s.facts.soft = []tapBlockedRect{{rect: r(0, 70, 120, 160)}}
						} else {
							s.facts.soft = []tapBlockedRect{{rect: r(70, 0, 160, 120)}}
						}
					case "l3_mixed":
						s.risks = []scrollRisk{
							{tapBlockedRect: tapBlockedRect{rect: d.Bounds()}, key: scrollRiskKey{sameAction: true}},
							{tapBlockedRect: tapBlockedRect{rect: r(0, 0, dc.width/2, dc.height/2)}, key: scrollRiskKey{drawing: true}},
						}
					}
					wantOK, wantLevel, wantRisk, wantTravel := bruteBest(s)
					got := s.search(relaxLevelL3, nil, false)
					if (got.travel > 0) != wantOK {
						t.Fatalf("%s/%s/%s: found=%t want=%t", dc.dir, layout, amount, got.travel > 0, wantOK)
					}
					if !wantOK {
						continue
					}
					if got.level != wantLevel || got.risk != wantRisk || got.travel != wantTravel {
						t.Fatalf("%s/%s/%s: got=(L%d,%v,%d) want=(L%d,%v,%d)",
							dc.dir, layout, amount, got.level+1, got.risk, got.travel, wantLevel+1, wantRisk, wantTravel)
					}
					if !s.starts.Contains(got.start.X, got.start.Y) || !s.screen.Contains(got.end.X, got.end.Y) ||
						orthogonalCoordinate(got.start, s.vertical) != orthogonalCoordinate(got.end, s.vertical) ||
						s.sign*(axisCoordinate(got.end, s.vertical)-axisCoordinate(got.start, s.vertical)) != got.travel {
						t.Fatalf("%s/%s/%s: invalid endpoints %+v", dc.dir, layout, amount, got)
					}
				}
			}
		})
	}

	t.Run("amount_monotonicity", func(t *testing.T) {
		for _, dc := range dirs {
			d := device.Display{ID: 12, Width: dc.width * 6, Height: dc.height * 6}
			obs, v := trajectoryView(t, trajectoryFixture(d, d.Bounds()))
			prev := 0
			for _, amount := range []string{"step", "half", "page", "full"} {
				s := prepareScrollScope(obs.Projection, refFacts(v, v.byRaw[1], true), dc.dir, amount, false)
				if s.vertical {
					s.hard = []tapBlockedRect{{rect: r(0, 620, d.Width, d.Height)}}
					s.ortho = []tapBlockedRect{{rect: r(0, 260, d.Width, 620)}}
				} else {
					s.hard = []tapBlockedRect{{rect: r(620, 0, d.Width, d.Height)}}
					s.ortho = []tapBlockedRect{{rect: r(260, 0, 620, d.Height)}}
				}
				got := s.search(relaxLevelL3, nil, false)
				if got.travel < prev {
					t.Fatalf("%s %s travel=%d < previous=%d", dc.dir, amount, got.travel, prev)
				}
				prev = got.travel
			}
		}
	})

	t.Run("mirror_and_rotation_symmetry", func(t *testing.T) {
		const W, H = 200, 300
		hardRect := r(20, 190, 180, 300)
		orthoRect := r(0, 90, 200, 190)
		reflectY := func(b device.Rect) device.Rect { return r(b.Left, H-b.Bottom, b.Right, H-b.Top) }
		transpose := func(b device.Rect) device.Rect { return r(b.Top, b.Left, b.Bottom, b.Right) }
		reflectX := func(b device.Rect) device.Rect { return r(H-b.Right, b.Top, H-b.Left, b.Bottom) }

		cases := []struct {
			dir         string
			w, h        int
			hard, ortho device.Rect
		}{
			{protocol.ScrollDirectionDown, W, H, hardRect, orthoRect},
			{protocol.ScrollDirectionUp, W, H, reflectY(hardRect), reflectY(orthoRect)},
			{protocol.ScrollDirectionRight, H, W, transpose(hardRect), transpose(orthoRect)},
			{protocol.ScrollDirectionLeft, H, W, reflectX(transpose(hardRect)), reflectX(transpose(orthoRect))},
		}
		for _, amount := range []string{"step", "half", "page", "full"} {
			var baseline scrollCandidate
			for i, tc := range cases {
				d := device.Display{ID: 12, Width: tc.w, Height: tc.h, Density: 320}
				obs, v := trajectoryView(t, trajectoryFixture(d, d.Bounds()))
				s := prepareScrollScope(obs.Projection, refFacts(v, v.byRaw[1], true), tc.dir, amount, false)
				s.hard = []tapBlockedRect{{rect: tc.hard}}
				s.ortho = []tapBlockedRect{{rect: tc.ortho}}
				got := s.search(relaxLevelL3, nil, false)
				if got.travel == 0 {
					t.Fatalf("%s/%s unexpectedly failed", tc.dir, amount)
				}
				if i == 0 {
					baseline = got
				} else if got.travel != baseline.travel || got.level != baseline.level || got.risk != baseline.risk {
					t.Fatalf("%s/%s symmetry mismatch: got=(L%d,%v,%d) want=(L%d,%v,%d)",
						tc.dir, amount, got.level+1, got.risk, got.travel, baseline.level+1, baseline.risk, baseline.travel)
				}
			}
		}
	})
}

func TestScrollTrajectoryFiveEntriesConsistent(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}
	r := scrollOverlayTestRect
	targetBox := r(100, 300, 980, 2100)
	// Node layout:
	// 0: root
	// 1: non-scroll wrapper around target (covers 100% -> delegates via scroll_inner_fallback)
	// 2: target vertical ScrollView [100, 300, 980, 2100)
	// 3: non-scroll TextView child inside target (lifts via scroll_ancestor_lift)
	// 4: horizontal child inside target (falls back via scroll_axis_fallback)
	// 5: external hard button covering ideal center of target so chosen start is non-trivial
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: d.Bounds(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: targetBox, Class: "android.widget.FrameLayout", Text: "wrapper"},
		scrollOverlayTestList(1, targetBox),
		{Parent: 2, Bounds: r(120, 320, 400, 420), Class: "android.widget.TextView", Text: "row-label"},
		horizontalChild(2, r(100, 500, 980, 900)),
		scrollOverlayTestButton(0, r(400, 1500, 680, 1800), "fab"),
	}
	c, _ := scrollLayerFixture(specs)(nil, d)
	obs, v := trajectoryView(t, c)

	entries := []struct {
		name string
		op   protocol.Operation
		mode string
	}{
		{"direct", protocol.Operation{Type: "scroll", Direction: "down", Amount: "page", Container: &protocol.Target{UseRef: true, Ref: v.byRaw[2].Ref}}, scrollModeDirect},
		{"lift", protocol.Operation{Type: "scroll", Direction: "down", Amount: "page", Container: &protocol.Target{UseRef: true, Ref: v.byRaw[3].Ref}}, scrollModeAncestorLift},
		{"axis_fallback", protocol.Operation{Type: "scroll", Direction: "down", Amount: "page", Container: &protocol.Target{UseRef: true, Ref: v.byRaw[4].Ref}}, scrollModeAxisFallback},
		{"inner_delegate", protocol.Operation{Type: "scroll", Direction: "down", Amount: "page", Container: &protocol.Target{UseRef: true, Ref: v.byRaw[1].Ref}}, scrollModeInnerFallback},
		{"point", protocol.Operation{Type: "scroll", Direction: "down", Amount: "page", Container: &protocol.Target{X: 200, Y: 1200}}, scrollModePointInnermost},
	}

	var first *scrollPlan
	for _, entry := range entries {
		p, err := resolveScrollPlan(obs, &entry.op)
		if err != nil || p == nil {
			t.Fatalf("%s failed: plan=%+v err=%v", entry.name, p, err)
		}
		if p.containerIndex != 2 || p.mode != entry.mode {
			t.Fatalf("%s: container=%d mode=%q, want 2/%q", entry.name, p.containerIndex, p.mode, entry.mode)
		}
		if first == nil {
			first = p
		} else if p.start != first.start || p.end != first.end || p.relaxLevel != first.relaxLevel ||
			scrollDurationForAmount(p.amount) != scrollDurationForAmount(first.amount) {
			t.Fatalf("%s diverged: got=%+v want start=%v end=%v level=%d",
				entry.name, p, first.start, first.end, first.relaxLevel)
		}
	}
}

func TestScrollTrajectoryExtent239And240AndMidPath(t *testing.T) {
	// 239: usable=floor(239*80/100)=191 -> step=32, half=57, page=114, full=162.
	// 240: usable=240-2*24=192         -> step=32, half=57, page=115, full=163.
	wants := map[int][4]int{
		239: {32, 57, 114, 162},
		240: {32, 57, 115, 163},
	}
	for extent, expected := range wants {
		for i, amount := range []string{"step", "half", "page", "full"} {
			got, ok := scrollTravelForExtent(extent, amount)
			if !ok || got != expected[i] {
				t.Fatalf("extent=%d %s: got=%d ok=%t want=%d", extent, amount, got, ok, expected[i])
			}
		}
	}

	// Mid-path same-axis box, cross-window strip, and FAB must not shrink full
	// 1098px travel when a clean L1 start remains reachable on both feed screens.
	r := scrollOverlayTestRect
	for _, second := range []bool{false, true} {
		c := trajectoryFeed(second)
		c.WindowListKnown = true
		c.Windows = []device.WindowFact{
			{ID: 7, Layer: 0, SingleRect: true, Touchable: c.Display.Bounds()},
			{ID: 8, Layer: 1, SingleRect: true, Touchable: r(0, 1050, 1264, 1150)},
		}
		next := len(c.Nodes)
		c.Nodes = append(c.Nodes,
			device.RawNode{Index: next, Parent: 1, Bounds: r(0, 1250, 1264, 1450), ClassName: "android.widget.ScrollView", Scrollable: true, HasScrollable: true, Visible: true, Enabled: true, HasEnabled: true, HasWindowID: true, WindowID: 7},
			device.RawNode{Index: next + 1, Parent: 0, Bounds: r(500, 1480, 760, 1600), ClassName: "android.widget.Button", Text: "fab", Clickable: true, HasClickable: true, Visible: true, Enabled: true, HasEnabled: true, HasWindowID: true, WindowID: 7},
		)
		c.Nodes[1].Children = append(c.Nodes[1].Children, next)
		c.Nodes[0].Children = append(c.Nodes[0].Children, next+1)
		obs := intentObservation(t, c)
		p, err := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, "page"))
		if err != nil || p == nil || p.start.Y-p.end.Y != 1098 || p.relaxLevel != relaxLevelL1 || len(p.warnings) != 0 {
			t.Fatalf("second=%t mid-path obstacles broke full travel: plan=%+v err=%v", second, p, err)
		}
	}
}

func TestScrollTrajectoryOverlayCounterfactual(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect

	t.Run("want_fast_path_allows_partial_overlay", func(t *testing.T) {
		specs := []rawNodeSpec{
			{Parent: -1, Bounds: d.Bounds(), Class: "android.widget.FrameLayout"},
			scrollOverlayTestList(0, d.Bounds()),
			{Parent: 0, Bounds: r(0, 1800, 1080, 2200), Class: "android.widget.FrameLayout", Text: "panel"},
			scrollOverlayTestButton(2, r(0, 1800, 1080, 2200), "ok"),
			{Parent: 0, Bounds: r(0, 0, 200, 100), Class: "android.widget.TextView", Text: "want"},
		}
		c, _ := scrollLayerFixture(specs)(nil, d)
		obs, v := trajectoryView(t, c)
		ctx := newScrollOverlayContext(obs, v)
		if isScrollCandidateOverlayOccluded(ctx, v.byRaw[4], v.byRaw[1], "down", "page") {
			t.Fatal("plannable candidate with partial overlay rejected")
		}
	})

	t.Run("proof_before_and_not_after", func(t *testing.T) {
		// Two non-coextensive internal same-axis children block [48, 2200), leaving
		// only [2200, 2400) (200px < 50% of 2400px). An overlay mask on [2200, 2400)
		// is <50% alone, yet turns before=true into after=false.
		c := trajectoryFixture(d, d.Bounds(),
			scrollOverlayTestList(1, r(0, 48, 1080, 1200)),
			scrollOverlayTestList(1, r(0, 1200, 1080, 2200)))
		obs, v := trajectoryView(t, c)
		ctx := newScrollOverlayContext(obs, v)
		cand := v.byRaw[1]
		if !ctx.masksBlockScroll(cand, d.Bounds(), []device.Rect{r(0, 2200, 1080, 2400)}, "down", "page") {
			t.Fatal("counterfactual mask that sealed remaining starts was not detected")
		}
		if ctx.masksBlockScroll(cand, d.Bounds(), []device.Rect{r(0, 2200, 1080, 2300)}, "down", "page") {
			t.Fatal("partial mask leaving reachable starts falsely occluded candidate")
		}
	})

	t.Run("sourceless_diagnostic_geometry_only", func(t *testing.T) {
		c := trajectoryFixture(d, d.Bounds())
		obs, v := trajectoryView(t, c)
		ctx := newScrollOverlayContext(obs, v)
		cand := v.byRaw[1]
		// Drop source mapping to simulate diagnostic-only sourceless candidate (f == nil).
		v.info[cand].hasSource = false
		if !ctx.masksBlockScroll(cand, d.Bounds(), []device.Rect{r(0, 48, 1080, 2400)}, "down", "page") {
			t.Fatal("sourceless candidate >=50% covering starts should be occluded")
		}
		if ctx.masksBlockScroll(cand, d.Bounds(), []device.Rect{r(0, 48, 1080, 1000)}, "down", "page") {
			t.Fatal("sourceless candidate with open starts should not be occluded")
		}
	})
}
