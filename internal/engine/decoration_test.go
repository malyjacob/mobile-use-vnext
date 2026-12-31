package engine

import (
	"context"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func decorationStep() captureStep {
	return snapFixture(func(c *device.Capture) {
		leaf := c.Nodes[2]
		leaf.Text = "watermark"
		c.Nodes = c.Nodes[:2]
		c.Nodes[1].Children = nil
		for i := range 8 {
			leaf.Index = i + 2
			x := 110 + 45*i
			leaf.Bounds = device.Rect{Left: x, Top: 110, Right: x + 10, Bottom: 125}
			leaf.RawBounds = leaf.Bounds
			c.Nodes = append(c.Nodes, leaf)
			c.Nodes[1].Children = append(c.Nodes[1].Children, i+2)
		}
	})
}

func TestDecorationEngine(t *testing.T) {
	h, reference := waitForTestHarness(t)
	h.device.scriptCaptures(decorationStep())
	query := &protocol.QueryTarget{Text: "watermark", Match: "exact"}
	r, api := h.engine.WaitFor(t.Context(), "agent", "", &protocol.WaitForRequest{Reference: reference, Target: query, Until: "unique", TimeoutSeconds: 1})
	if api != nil || r.Wait == nil || r.Wait.Trigger != "unique" || len(r.Wait.Matches) != 1 {
		t.Fatal("unique wait")
	}
	obs := h.engine.observations[r.Observation.ID]
	p := obs.Projection
	ref := r.Wait.Matches[0]
	if len(p.DecorationSource[ref]) != 8 {
		t.Fatal("source")
	}
	inspected, api := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: obs.ID, Target: query})
	if api != nil || inspected.Inspection.Total != 1 {
		t.Fatal("inspection")
	}
	target := &protocol.Target{UseRef: true, Ref: ref}
	for _, kind := range []string{"tap", "long_press", "text", "scroll"} {
		op := &protocol.Operation{Type: kind, Target: target}
		if kind == "scroll" {
			op.Target = nil
			op.Target = target
			op.Direction = "up"
		}
		_, _, _, _, err := staticActContentCheckWithTap(obs, op)
		reason := map[string]string{"tap": tapStaticReasonTargetMissingAction, "long_press": tapStaticReasonTargetMissingAction, "text": textReasonTargetNotEditable, "scroll": staticReasonNotScrollable}[kind]
		if err == nil || err.HTTPStatus != 422 || err.Details["reason"] != reason {
			t.Fatalf("unsupported %s: %v", kind, err)
		}
		if kind == "scroll" && err.Message != "目标节点及其祖先中不存在可滚动容器" {
			t.Errorf("decorative scroll: %s", err.Message)
		}
	}
	parent := publicNodeByRawIndex(p, 1)
	_, _, plan, err := staticTapRefCheck(obs, &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: parent.Ref}})
	if err != nil || plan == nil {
		t.Fatalf("parent: %v", err)
	}
	for x, index := range map[int]int{112: 2, 126: 1, 158: 3} {
		check, err := resolveObservedPoint(obs, &protocol.Operation{Type: "swipe", From: &protocol.Point{X: x, Y: 115}})
		if err != nil || check.index != index {
			t.Fatalf("hit at %d", x)
		}
	}
	work := &workState{Ctx: context.Background(), Display: p.Capture.Display}
	sel := &snapSelection{original: obs, request: &protocol.SnapRequest{Node: &ref}}
	crop, _, err := h.engine.resolveSnapCrop(work, nil, sel)
	if err != nil || *crop != (protocol.Bounds{Left: 110, Top: 110, Right: 435, Bottom: 125}) {
		t.Fatal("crop")
	}
	sel.request.Strict = new(true)
	_, _, err = h.engine.resolveSnapCrop(work, nil, sel)
	if err == nil || err.Code != protocol.CodeInvalidTarget {
		t.Fatal("strict")
	}
	sel.request.Strict = nil
	if len(scrollContentUnits(p, 0)) != 1 || len(scrollContentUnits(p, 1)) != 0 {
		t.Fatal("summary suppressed parent unit")
	}
	v, api := collectTapPublicView(obs)
	if api != nil {
		t.Fatal(api)
	}
	panel := *parent
	panel.Actions = nil
	v.expanded[&panel] = v.children(parent)
	if v.isSolidOverlayPanel(&panel, device.Rect{Left: 110, Top: 110, Right: 435, Bottom: 125}, p.Capture.Display.Bounds()) {
		t.Fatal("sparse overlay")
	}

	parent.Children[0].Bounds = nil
	if _, _, err = h.engine.resolveSnapCrop(work, nil, sel); err == nil || err.Code != protocol.CodeInvalidTarget {
		t.Fatal("unknown crop")
	}
	v, _ = collectTapPublicView(obs)
	topo, _ := validateTapRawTopology(p.Capture)
	delete(p.Source, parent.Ref)
	if checkTapSourceMapping(v, topo, -1) != tapSourceDamaged {
		t.Fatal("damaged mapping")
	}
}

func TestDecorationActWait(t *testing.T) {
	h, _, _, ref := newWatchHarness(t)
	h.device.scriptCaptures(decorationStep())
	r := h.actWith(t, "Pdeco", waitKey(ref, &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "×8"}, Until: "unique", TimeoutSeconds: new(1)}))
	if r.Wait == nil || r.Wait.Trigger != "unique" {
		t.Fatal("act wait")
	}
}
