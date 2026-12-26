package engine

import (
	"context"
	"fmt"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestTapOverlapEnclosingRed(t *testing.T) {
	for _, action := range []string{"tap", "long_press", "text"} {
		t.Run(action, func(t *testing.T) {
			c := intentCapture(pointFallbackDisplay(), "long")
			c.Nodes[1].DrawingOrder = 2
			if action == "long_press" {
				c.Nodes[2].LongClickable = true
				c.Nodes[2].HasLongClick = true
			}
			if action == "text" {
				c.Nodes[2].Editable = true
				c.Nodes[2].HasPassword = true
				c.Nodes[2].ClassName = "android.widget.EditText"
			}
			obs := intentObservation(t, c)
			n := publicNodeByRawIndex(obs.Projection, 2)
			op := &protocol.Operation{Type: action, Target: &protocol.Target{UseRef: true, Ref: n.Ref}}
			var p *tapPlan
			var err *protocol.APIError
			if action == "text" {
				_, _, p, err = staticTextRefCheck(obs, op)
			} else {
				_, _, p, err = staticTapRefCheck(obs, op)
			}
			if err != nil || p == nil || p.relaxLevel != relaxLevelL2 || len(p.warnings) != 0 {
				t.Fatalf("enclosing layer refused: %v", err)
			}
		})
	}
}

func TestTapOverlapPartialRed(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}
	c.Nodes[1].DrawingOrder = 2
	b := intentSibling(&c, "other-right")
	b.Bounds = device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
	b.DrawingOrder = 3
	obs := intentObservation(t, c)
	n := publicNodeByRawIndex(obs.Projection, 2)
	_, _, p, err := staticTapRefCheck(obs, &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: n.Ref}})
	if err != nil || p == nil || p.relaxLevel != relaxLevelL3 || len(p.warnings) != 1 {
		t.Fatalf("partial layers refused: %v", err)
	}
}

func TestTapOverlapHardBoundaries(t *testing.T) {
	for _, kind := range []string{"disabled", "protected", "inner", "internal", "window", "missingWindow", "damaged"} {
		t.Run(kind, func(t *testing.T) {
			c := intentCapture(pointFallbackDisplay(), "button")
			c.Nodes[1].DrawingOrder = 2
			switch kind {
			case "disabled":
				c.Nodes[1].Enabled = false
			case "protected":
				c.Nodes[1].Password = true
			case "inner":
				c.Nodes[1].Bounds = device.Rect{Left: 110, Top: 110, Right: 490, Bottom: 290}
			case "internal":
				c.Nodes[0].Children = []int{2}
				c.Nodes[2].Children = []int{1}
				c.Nodes[1].Parent = 2
				c.Nodes[1].Enabled = false
			case "window":
				intentWindow(&c, 3)
			case "missingWindow":
				c.Nodes[1].HasWindowID = false
			case "damaged":
				c.Nodes[1].EvidenceInvalid = true
			}
			p, err := layerRefPlan(t, c, "tap", 2)
			if kind == "inner" {
				if err != nil {
					t.Fatal(err)
				}
				if c.Nodes[1].Bounds.Contains(p.x, p.y) {
					t.Fatal("strict inner hit")
				}
				return
			}
			if err == nil {
				t.Fatalf("hard boundary admitted: %+v", p)
			}
		})
	}
}

func TestTapOverlapSignaturesAndTiers(t *testing.T) {
	old := intentCapture(pointFallbackDisplay(), "button")
	old.Nodes[1].DrawingOrder = 2
	pointLayerChild(&old, 1, "passive")
	pointLayerChild(&old, 2, "first")
	pointLayerChild(&old, 2, "second")
	plan, err := layerRefPlan(t, old, "tap", 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"stable", "text", "geometry", "duplicate", "newClass", "disabled"} {
		t.Run(kind, func(t *testing.T) {
			fresh := overlapClone(old)
			switch kind {
			case "text":
				fresh.Nodes[1].Text = "new text"
			case "geometry":
				fresh.Nodes[1].Bounds.Right++
			case "duplicate":
				intentSibling(&fresh, "duplicate")
			case "newClass":
				fresh.Nodes[1].ClassName = "Changed"
			case "disabled":
				fresh.Nodes[1].Enabled = false
			}
			obs := intentObservation(t, fresh)
			v, _ := collectTapPublicView(obs)
			n := publicNodeByRawIndex(obs.Projection, 2)
			input, e := buildTapInput(obs, v, n)
			if e != nil {
				t.Fatal(e)
			}
			for _, tier := range []int{1, 4, 5} {
				s, _ := collectTapScope(input)
				if !s.bindTouch(v, true) {
					t.Fatal("bind")
				}
				local := s.revalidateRelaxation(plan, tier)
				ok := local != nil && s.available(plan.x, plan.y) && s.acceptPoint(plan.x, plan.y)
				want := kind == "stable" || kind == "text" || kind == "geometry"
				if ok != want {
					t.Fatalf("tier=%d accepted=%v", tier, ok)
				}
				if local != nil && local != s {
					t.Fatal("scope was not mutated")
				}
			}
		})
	}
}

func TestTapOverlapPartialSignatures(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	c.Nodes[1].DrawingOrder = 2
	c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}
	b := intentSibling(&c, "right")
	b.DrawingOrder = 3
	b.Bounds = device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
	b.ResourceSet = true
	b.ResourceID = "right"
	plan, err := layerRefPlan(t, c, "tap", 2)
	if err != nil || plan.relaxLevel != relaxLevelL3 {
		t.Fatalf("plan %+v %v", plan, err)
	}
	obs := intentObservation(t, c)
	v, _ := collectTapPublicView(obs)
	input, _ := buildTapInput(obs, v, publicNodeByRawIndex(obs.Projection, 2))
	s, _ := collectTapScope(input)
	s.bindTouch(v, true)
	s.revalidateRelaxation(plan, 1)
	if !s.acceptPoint(plan.x, plan.y) {
		t.Fatal("original point refused")
	}
	if s.acceptPoint(300, 200) {
		t.Fatal("increased signature count accepted")
	}
	candidate, ok := reselectTapPoint(s, input, nil, true)
	if !ok || !s.acceptPoint(candidate.x, candidate.y) {
		t.Fatal("same-level reselect")
	}
	if len(plan.warnings) != 1 || len(plan.warnings[0].Refs) != 1 {
		t.Fatalf("warning not narrowed: %+v", plan.warnings)
	}
}

func TestScrollOverlapEnclosingAndCoordinate(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "scroll")
	c.Nodes[1].DrawingOrder = 2
	c.Nodes[2].Scrollable = true
	c.Nodes[2].HasScrollable = true
	c.Nodes[2].ClassName = "android.widget.ScrollView"
	obs := intentObservation(t, c)
	n := publicNodeByRawIndex(obs.Projection, 2)
	p, err := resolveScrollPlan(obs, &protocol.Operation{Type: "scroll", Direction: "down", Amount: "step", Container: &protocol.Target{UseRef: true, Ref: n.Ref}})
	if err != nil || p == nil || p.relaxLevel != relaxLevelL2 || len(p.warnings) != 0 {
		t.Fatalf("scroll %+v %v", p, err)
	}
	v, _ := collectTapPublicView(obs)
	ensureTapViewTopology(obs, v)
	f := refFacts(v, v.byRaw[2], true)
	if f == nil || !prepareScrollScope(obs.Projection, f, "down", "step", false).enclosingOK(p) {
		t.Fatal("stable scroll rejected")
	}
	intentSibling(&c, "duplicate")
	obs = intentObservation(t, c)
	v, _ = collectTapPublicView(obs)
	ensureTapViewTopology(obs, v)
	f = refFacts(v, v.byRaw[2], true)
	if prepareScrollScope(obs.Projection, f, "down", "step", false).enclosingOK(p) {
		t.Fatal("new enclosure admitted")
	}
}
func overlapClone(c device.Capture) device.Capture {
	c.Nodes = append([]device.RawNode(nil), c.Nodes...)
	for i := range c.Nodes {
		c.Nodes[i].Children = append([]int(nil), c.Nodes[i].Children...)
	}
	return c
}

func TestTapOverlapNinthCandidateAndOverflow(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	obs := intentObservation(t, c)
	v, _ := collectTapPublicView(obs)
	input, _ := buildTapInput(obs, v, publicNodeByRawIndex(obs.Projection, 2))
	s, _ := collectTapScope(input)
	s.bindTouch(v, true)
	// Hard strips create ten distinct equal-score islands. The first eight
	// geometrically preferred candidates deliberately fail the shared gate.
	s.internalBlocks = nil
	for i := 1; i <= 9; i++ {
		s.internalBlocks = append(s.internalBlocks, tapBlockedRect{rect: device.Rect{Left: 100 + i*40 - 2, Top: 100, Right: 100 + i*40 + 2, Bottom: 300}})
	}
	s = s.atLevel(relaxLevelL3)
	s.fixedLevel = true
	s.action = protocol.ActionTap
	points := rankedOverlapPoints(s, protocol.ActionTap)
	if len(points) < 9 {
		t.Fatalf("candidate truncation: %d", len(points))
	}
	ninth := points[8]
	s.accept = func(x, y int) bool { return x == ninth.x && y == ninth.y }
	got, ok := reselectTapPoint(s, input, nil, true)
	if !ok || got.x != ninth.x || got.y != ninth.y {
		t.Fatalf("ninth candidate not tried: %+v", got)
	}
	// Exceed the edge budget; the fixed fallback still visits all points.
	s.internalBlocks = nil
	for i := 0; i < 130; i++ {
		s.internalBlocks = append(s.internalBlocks, tapBlockedRect{rect: device.Rect{Left: 101 + i*2, Top: 100, Right: 102 + i*2, Bottom: 101}})
	}
	s = s.atLevel(relaxLevelL3)
	s.accept = nil
	points = rankedOverlapPoints(s, protocol.ActionTap)
	if len(points) == 0 || len(points) > 30 {
		t.Fatalf("unbounded/missing fixed fallback: %d", len(points))
	}
	v.stopped = func() bool { return true }
	if got := rankedOverlapPoints(s, protocol.ActionTap); len(got) != 0 {
		t.Fatal("cancelled search returned candidates")
	}
}

func TestTapOverlapPassivePartialRequiresContact(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	c.Nodes[1].DrawingOrder = 2
	c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 250, Bottom: 350}
	pointLayerChild(&c, 1, "overflow")
	c.Nodes[3].Bounds = intentRect
	c.Nodes[3].RawBounds = intentRect
	obs := intentObservation(t, c)
	v, _ := collectTapPublicView(obs)
	input, _ := buildTapInput(obs, v, publicNodeByRawIndex(obs.Projection, 2))
	s, _ := collectTapScope(input)
	s.bindTouch(v, true)
	s = s.atLevel(relaxLevelL3)
	leaf := v.byRaw[3]
	if leaf == nil {
		t.Fatal("leaf absent")
	}
	if s.backgroundAt(leaf, 400, 200) {
		t.Fatal("noncontact partial ancestor leaked exemption")
	}
	if !s.backgroundAt(leaf, 200, 200) {
		t.Fatal("contact partial ancestor did not pass passive child")
	}
}

func TestScrollOverlapPartialAndSameLevel(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	c.Nodes[2].Scrollable = true
	c.Nodes[2].HasScrollable = true
	c.Nodes[2].ClassName = "android.widget.ScrollView"
	c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}
	c.Nodes[1].DrawingOrder = 2
	b := intentSibling(&c, "right")
	b.Bounds = device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
	b.DrawingOrder = 3
	obs := intentObservation(t, c)
	n := publicNodeByRawIndex(obs.Projection, 2)
	p, err := resolveScrollPlan(obs, &protocol.Operation{Type: "scroll", Direction: "down", Amount: "step", Container: &protocol.Target{UseRef: true, Ref: n.Ref}})
	if err != nil || p == nil || p.relaxLevel != relaxLevelL3 || len(p.warnings) != 1 || len(p.warnings[0].Refs) != 1 {
		t.Fatalf("partial scroll %+v %v", p, err)
	}
	v, _ := collectTapPublicView(obs)
	ensureTapViewTopology(obs, v)
	s := prepareScrollScope(obs.Projection, refFacts(v, v.byRaw[2], true), p.direction, p.amount, false)
	if s == nil || !s.acceptStart(p.start, p.relaxLevel, p) {
		t.Fatal("original start rejected")
	}
	if s.acceptStart(scrollPoint{X: 300, Y: 150}, p.relaxLevel, p) {
		t.Fatal("increased drawing signatures accepted")
	}
	// Force reselection while retaining the original signature allowance.
	s.hard = append(s.hard, tapBlockedRect{rect: scrollOverlayTestRect(p.start.X-2, p.start.Y-2, p.start.X+3, p.start.Y+3)})
	q, _ := s.plan(p.selector, p.mode, p)
	if q == nil || q.start == p.start || q.relaxLevel != p.relaxLevel {
		t.Fatal("same-level reselection failed")
	}
}

func TestTapOverlapIdentity(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	obs := intentObservation(t, c)
	for _, index := range []int{1, 2} {
		plan, err := layerRefPlan(t, c, "tap", index)
		if err != nil {
			t.Fatal(err)
		}
		if plan.targetRaw.Index != index || plan.delegateRaw != nil || !plan.directRef {
			t.Fatalf("wrong target: %+v", plan)
		}
		if !canRebindActTarget("tap", plan.targetRef, targetChangedReasonTargetMissing, plan) {
			t.Fatalf("static L%d rebind must be allowed", plan.relaxLevel+1)
		}
		l3 := *plan
		l3.relaxLevel = relaxLevelL3
		if canRebindActTarget("tap", plan.targetRef, targetChangedReasonTargetMissing, &l3) {
			t.Fatal("L3 rebind allowed")
		}
		fresh := overlapClone(c)
		// Plan must use obs's raw identity for the actual matcher.
		n := publicNodeByRawIndex(obs.Projection, index)
		_, _, plan, err = staticTapRefCheck(obs, &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: n.Ref}})
		if err != nil {
			t.Fatal(err)
		}
		frame, err := (&Engine{}).revalidateTapTargetFrame(context.Background(), nil, &testProjector{builder: observation.NewBuilder()}, obs, &fresh, plan)
		if err != nil || frame == nil || frame.raw != &fresh.Nodes[index] {
			t.Fatalf("identity index=%d frame=%+v err=%v", index, frame, err)
		}
	}
}

func TestScrollOverlapResolvedContainerL3(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	c.Nodes[2].Scrollable = true
	c.Nodes[2].HasScrollable = true
	c.Nodes[2].ClassName = "android.widget.ScrollView"
	c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}
	c.Nodes[1].DrawingOrder = 2
	b := intentSibling(&c, "right")
	b.Bounds = device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
	b.DrawingOrder = 3
	obs := intentObservation(t, c)
	v, _ := collectTapPublicView(obs)
	ensureTapViewTopology(obs, v)
	p, _ := planStandardScroll(obs.Projection, v, v.byRaw[2], "down", "page", "ref", scrollModeInnerFallback)
	if p == nil || p.relaxLevel != relaxLevelL3 || p.directRef {
		t.Fatalf("resolved ref container lost L3: %+v", p)
	}
}

func TestScrollOverlapCoordinateUsesMinimumTravel(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "scroll")
	c.Nodes[2].Scrollable = true
	c.Nodes[2].HasScrollable = true
	c.Nodes[2].ClassName = "android.widget.ScrollView"
	c.Nodes[1].DrawingOrder = 2
	obs := intentObservation(t, c)
	p, err := resolveScrollPlan(obs, &protocol.Operation{Type: "scroll", Direction: "down", Amount: "step", Container: &protocol.Target{X: 300, Y: 200}})
	if p == nil || err != nil || p.start.Y-p.end.Y != 32 {
		t.Fatalf("coordinate missing minimum travel: %+v %v", p, err)
	}
	a, b := p.start, p.end
	n := publicNodeByRawIndex(obs.Projection, 2)
	p, err = resolveScrollPlan(obs, &protocol.Operation{Type: "scroll", Direction: "down", Amount: "step", Container: &protocol.Target{UseRef: true, Ref: n.Ref}})
	if p == nil || err != nil || p.start != a || p.end != b {
		t.Fatalf("direct ref minimum travel missing: %+v %v", p, err)
	}
}

func TestScrollOverlapSyntheticMaskIsPermanent(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "scroll")
	c.Nodes[2].Scrollable = true
	c.Nodes[2].HasScrollable = true
	c.Nodes[2].ClassName = "android.widget.ScrollView"
	obs := intentObservation(t, c)
	v, _ := collectTapPublicView(obs)
	ensureTapViewTopology(obs, v)
	f := refFacts(v, v.byRaw[2], true)
	f.mask(f.base, nil)
	if p, _ := planDirectScroll(obs.Projection, f, "down", "page"); p != nil {
		t.Fatal("late synthetic hard mask was relaxed")
	}
}

func TestTapOverlapScorePriorities(t *testing.T) {
	for _, drawing := range []bool{true, false} {
		t.Run(fmt.Sprint(drawing), func(t *testing.T) {
			c := intentCapture(pointFallbackDisplay(), "long")
			c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}
			c.Nodes[1].DrawingOrder = 2
			b := intentSibling(&c, "right tap")
			b.Clickable = true
			b.LongClickable = false
			b.HasDrawingOrder = false
			b.Bounds = device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
			c.Nodes[2].HasDrawingOrder = drawing
			p, err := layerRefPlan(t, c, "tap", 2)
			if err != nil || p.relaxLevel != relaxLevelL3 {
				t.Fatalf("plan %+v %v", p, err)
			}
			if drawing && p.x <= 310 || !drawing && p.x >= 290 {
				t.Fatalf("wrong lexicographic minimum: drawing=%v point=%d,%d", drawing, p.x, p.y)
			}
		})
	}
}

func TestTapOverlapBackgroundExcludedBeforeHardClassification(t *testing.T) {
	for _, kind := range []string{"disabled", "protected", "inner"} {
		t.Run(kind, func(t *testing.T) {
			c := intentCapture(pointFallbackDisplay(), "button")
			c.Nodes[2].DrawingOrder = 2
			switch kind {
			case "disabled":
				c.Nodes[1].Enabled = false
			case "protected":
				c.Nodes[1].Password = true
			case "inner":
				c.Nodes[1].Bounds = device.Rect{Left: 110, Top: 110, Right: 490, Bottom: 290}
			}
			p, err := layerRefPlan(t, c, "tap", 2)
			if err != nil || p.relaxLevel != relaxLevelL1 || len(p.warnings) > 0 {
				t.Fatalf("background became hard: %+v %v", p, err)
			}
		})
	}
}
