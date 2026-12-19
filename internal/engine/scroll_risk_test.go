package engine

import (
	"fmt"
	"slices"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func trajectoryView(t testing.TB, c device.Capture) (*observationState, *tapPublicView) {
	t.Helper()
	obs := intentObservation(t, c)
	v, e := collectTapPublicView(obs)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := ensureTapViewTopology(obs, v); !ok {
		t.Fatal("invalid source mapping")
	}
	return obs, v
}

func trajectoryScope(t testing.TB, c device.Capture) *scrollScope {
	t.Helper()
	obs, v := trajectoryView(t, c)
	s := prepareScrollScope(obs.Projection, refFacts(v, v.byRaw[1], true), "down", "page", false)
	if s == nil || s.base.Empty() {
		t.Fatal("invalid test scope")
	}
	return s
}

func TestScrollTrajectoryChildClasses(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	for _, tc := range []struct {
		name, class string
		axis        protocol.Axis
		height      int
		want        scrollChildClass
	}{
		{"layout_conflict", "android.widget.ScrollView", protocol.AxisX, 1600, scrollChildUnknown},
		{"generic", "android.view.View", "", 1600, scrollChildUnknown},
		{"flat", "android.view.View", "", 200, scrollChildOrtho},
		{"explicit", "android.widget.HorizontalScrollView", protocol.AxisY, 200, scrollChildSame},
		{"both", "android.view.View", protocol.AxisBoth, 200, scrollChildSame},
		{"vertical_hint", "android.widget.ScrollView", "", 200, scrollChildSame},
		{"horizontal_hint", "android.widget.HorizontalScrollView", "", 1600, scrollChildOrtho},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := trajectoryFixture(d, d.Bounds(), rawNodeSpec{Parent: 1, Bounds: r(0, 0, 1080, tc.height), Class: tc.class, Scrollable: true},
				rawNodeSpec{Parent: 2, Bounds: r(0, 20, 1080, 120), Class: "android.widget.TextView", Text: "one"},
				scrollOverlayTestButton(0, r(0, tc.height, 1080, 2400), "block"))
			obs, v := trajectoryView(t, c)
			v.byRaw[2].Axis = tc.axis
			if got := classifyScrollChild(v, v.byRaw[2], "down"); got != tc.want {
				t.Fatalf("class %v, want %v", got, tc.want)
			}
			p, f := planDirectScroll(obs.Projection, refFacts(v, v.byRaw[1], true), "down", "page")
			switch tc.want {
			case scrollChildSame:
				if p != nil || f.reason != staticReasonTrajectoryBlocked {
					t.Fatalf("same-axis child failed to block: %+v %+v", p, f)
				}
			case scrollChildOrtho:
				if p == nil || p.relaxLevel != relaxLevelL2 || len(p.warnings) > 0 {
					t.Fatalf("expected L2: %+v", p)
				}
			case scrollChildUnknown:
				if p == nil || p.relaxLevel != relaxLevelL3 || p.containerIndex != 1 || len(p.warnings) != 1 || !slices.Equal(p.warnings[0].Refs, []string{v.byRaw[2].Ref}) {
					t.Fatalf("expected L3 on original target: %+v", p)
				}
				outer, e := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, "page"))
				if e != nil || outer == nil || outer.containerIndex != 1 || outer.relaxLevel != relaxLevelL3 {
					t.Fatalf("delegated prematurely: %+v %+v", outer, e)
				}
			}
		})
	}
}

func TestScrollTrajectoryNestedScopes(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	// A coextensive wrapper doesn't hide the y -> x -> y grandchild.
	c := trajectoryFixture(d, d.Bounds(), scrollOverlayTestList(1, d.Bounds()), horizontalChild(2, r(0, 0, 1080, 1200)), scrollOverlayTestList(3, r(0, 100, 1080, 900)), horizontalChild(2, r(0, 1200, 1080, 2400)))
	s := trajectoryScope(t, c)
	if !s.coextensive || len(s.hard) != 1 || len(s.ortho) != 2 || s.cellAt(scrollPoint{540, 500}).level != scrollBlocked || s.cellAt(scrollPoint{540, 910}).level != relaxLevelL2 {
		t.Fatalf("wrong nested masks: %+v", s)
	}
	for _, point := range []bool{false, true} {
		obs := intentObservation(t, c)
		op := trajectoryOp(t, obs, 1, "page")
		if point {
			op.Container = &protocol.Target{X: 540, Y: 1500}
		}
		p, e := resolveScrollPlan(obs, op)
		if p == nil || e != nil || p.start.Y-p.end.Y != 1152 || p.relaxLevel != relaxLevelL2 || len(p.warnings) > 0 {
			t.Fatalf("point=%t: %+v %v", point, p, e)
		}
	}
	// Sealing all remaining starts makes the grandchild the unique delegate.
	c = trajectoryFixture(d, d.Bounds(), horizontalChild(1, r(0, 0, 1080, 1600)), scrollOverlayTestList(2, r(0, 0, 1080, 1300)), scrollOverlayTestButton(0, r(0, 1300, 1080, 2400), "block"))
	obs := intentObservation(t, c)
	p, e := resolveScrollPlan(obs, trajectoryOp(t, obs, 1, "page"))
	if e != nil || p == nil || p.containerIndex != 3 || p.mode != scrollModeInnerFallback {
		t.Fatalf("grandchild not delegated: %+v %v", p, e)
	}
}

func TestScrollTrajectoryExternalOrder(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	base := r(50, 200, 1030, 2200)
	for _, axis := range []protocol.Axis{protocol.AxisY, protocol.AxisBoth, protocol.AxisX, ""} {
		for _, source := range []string{"drawing", "sibling", "unknown"} {
			t.Run(string(axis)+"/"+source, func(t *testing.T) {
				child := func(b device.Rect) rawNodeSpec {
					return rawNodeSpec{Parent: 0, Bounds: b, Class: "android.view.View", Scrollable: true}
				}
				obs, v := trajectoryView(t, trajectoryFixture(d, base, child(r(50, 0, 1030, 1200)), child(r(50, 1200, 1030, 2400))))
				facts := refFacts(v, v.byRaw[1], true)
				if len(facts.partial) != 2 {
					t.Fatalf("expected two partial layers, got %d", len(facts.partial))
				}
				for i := range facts.partial {
					m := &facts.partial[i]
					m.owner.Axis = axis
					switch source {
					case "drawing":
						m.source = orderDrawing
					case "sibling":
						m.source = orderSibling
					case "unknown":
						m.source = orderUnknown
					}
				}
				s := prepareScrollScope(obs.Projection, facts, "down", "page", false)
				p, f := s.plan("ref", scrollModeDirect, nil)
				if source == "drawing" && (axis == protocol.AxisBoth || axis == protocol.AxisY) {
					if p != nil || !f.covered || len(f.refs()) != 2 || len(s.risks) != 0 {
						t.Fatalf("hard coverage: %+v %+v", p, f)
					}
				} else if p == nil || p.relaxLevel != relaxLevelL3 || len(p.warnings) != 1 || len(p.warnings[0].Refs) != 1 || len(s.hard) != 0 {
					t.Fatalf("partial risks: %+v %+v", p, f)
				}
			})
		}
	}
}

func riskLayout(external, drawing bool) device.Capture {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	parent, top := 1, 200
	if external {
		parent, top = 0, 150
	}
	c := trajectoryFixture(d, r(0, 200, 1080, 2300), rawNodeSpec{Parent: parent, Bounds: r(0, top, 1080, 1800), Class: "android.view.View", Scrollable: true},
		scrollOverlayTestButton(0, r(0, 1800, 1080, 2300), "seal"))
	if drawing {
		for i := 1; i <= 2; i++ {
			c.Nodes[i].HasDrawingOrder = true
			c.Nodes[i].DrawingOrder = i
		}
	}
	return c
}

func TestScrollTrajectoryRiskIdentity(t *testing.T) {
	inside := trajectoryScope(t, riskLayout(false, false))
	outside := trajectoryScope(t, riskLayout(true, false))
	front := trajectoryScope(t, riskLayout(true, true))
	for _, s := range []*scrollScope{inside, outside, front} {
		if len(s.risks) != 1 {
			t.Fatalf("risk count %d", len(s.risks))
		}
	}
	a, b, c := inside.risks[0], outside.risks[0], front.risks[0]
	if !a.key.internal || b.key.internal || b.source != orderSibling || b.key.drawing || !b.key.sameAction || !c.key.drawing {
		t.Fatalf("bad provenance: %+v %+v %+v", a, b, c)
	}
	a.key.internal = false
	c.key.drawing = false
	if a.key != b.key || b.key != c.key {
		t.Fatalf("fixture changed more than provenance: %+v %+v %+v", a.key, b.key, c.key)
	}
	for _, pair := range [][2]*scrollScope{{inside, outside}, {outside, inside}, {outside, front}, {front, outside}} {
		old, _ := pair[0].plan("ref", scrollModeDirect, nil)
		if old == nil || old.relaxLevel != relaxLevelL3 {
			t.Fatalf("static risk: %+v", old)
		}
		if p, _ := pair[0].plan("ref", scrollModeDirect, old); p != old {
			t.Fatal("unchanged risk did not reuse segment")
		}
		if p, f := pair[1].plan("ref", scrollModeDirect, old); p != nil || f.reason != staticReasonTrajectoryBlocked || !slices.Contains(f.refs(), pair[1].risks[0].owner.Ref) {
			t.Fatalf("risk substitution: %+v %+v", p, f)
		}
	}
}

func TestScrollTrajectoryRiskMultiset(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	build := func(ids ...string) *scrollScope {
		children := make([]rawNodeSpec, 0, len(ids)+1)
		for _, id := range ids {
			children = append(children, rawNodeSpec{Parent: 1, Bounds: scrollOverlayTestRect(0, 0, 1080, 1600), Class: "android.view.View", Scrollable: true, ResourceID: id})
		}
		children = append(children, scrollOverlayTestButton(0, scrollOverlayTestRect(0, 1600, 1080, 2400), "seal"))
		return trajectoryScope(t, trajectoryFixture(d, d.Bounds(), children...))
	}
	s := build("a", "b", "c", "d")
	old, _ := s.plan("ref", scrollModeDirect, nil)
	if old == nil || len(old.partialSigs) != 4 || len(old.warnings) != 1 || len(old.warnings[0].Refs) != 3 || slices.Contains(old.warnings[0].Refs, s.risks[3].owner.Ref) {
		t.Fatalf("presentation and budget: %+v", old)
	}
	for _, tc := range []struct {
		name string
		ids  []string
		ok   bool
	}{
		{"replace_same_origin", []string{"d", "a", "b", "c"}, true},
		{"lower_count", []string{"d", "c"}, true},
		{"fourth_excess", []string{"a", "b", "c", "e"}, false},
		{"same_key_excess", []string{"a", "b", "c", "a"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh := build(tc.ids...)
			p, f := fresh.plan("ref", scrollModeDirect, old)
			if (p != nil) != tc.ok {
				t.Fatalf("plan: %+v failure: %+v", p, f)
			}
			if !tc.ok && (!slices.Contains(f.refs(), fresh.risks[3].owner.Ref) || slices.Contains(f.refs(), fresh.risks[1].owner.Ref)) {
				t.Fatalf("incorrect excess contribution: %+v", f)
			}
		})
	}
}

// Many small rectangles, with the old start newly blocked. At equal scores the
// winning merged block would put DOWN in a region with no authorization.
func scrollRiskReselectFixture(t testing.TB, distinct bool, n int) (*scrollScope, *scrollPlan) {
	s := trajectoryScope(t, riskLayout(false, false))
	risk := s.risks[0]
	s.risks = nil
	for i := 0; i < n; i++ {
		m := risk
		m.rect.Left, m.rect.Right = i*1080/n, (i+1)*1080/n
		if distinct {
			m.key.resource = fmt.Sprintf("r%d", i)
		}
		s.risks = append(s.risks, m)
	}
	old, _ := s.plan("ref", scrollModeDirect, nil)
	if old == nil || old.relaxLevel != relaxLevelL3 {
		t.Fatal("need a static L3 plan")
	}
	s.hard = append(s.hard, tapBlockedRect{rect: scrollOverlayTestRect(old.start.X-4, old.start.Y-4, old.start.X+5, old.start.Y+5)})
	return s, old
}

func TestScrollTrajectoryRiskReselect(t *testing.T) {
	s, old := scrollRiskReselectFixture(t, false, 2)
	s.risks[1].key.resource = "different"
	p, f := s.plan("ref", scrollModeDirect, old)
	if p == nil || p.start.X >= 540 || p.start == old.start || p.start.Y-p.end.Y != s.travel {
		t.Fatalf("legal left half lost: %+v %+v", p, f)
	}
	// Move the authorized boundary so that the hard mask no longer separates
	// the score-equal halves on the ideal row.
	s.risks[0].rect.Right = 300
	s.risks[1].rect.Left = 300
	p, f = s.plan("ref", scrollModeDirect, old)
	if p == nil || p.start.X >= 300 {
		t.Fatalf("merged different authorizations: %+v %+v", p, f)
	}
}

func BenchmarkScrollRiskReselect(b *testing.B) {
	for _, distinct := range []bool{false, true} {
		b.Run(fmt.Sprintf("distinct_%t", distinct), func(b *testing.B) {
			s, old := scrollRiskReselectFixture(b, distinct, 96)
			b.ReportAllocs()
			for b.Loop() {
				if p, _ := s.plan("ref", scrollModeDirect, old); p == nil {
					b.Fatal("missing authorized cell")
				}
			}
		})
	}
}
