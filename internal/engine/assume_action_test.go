package engine

import (
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestActAssumeAction(t *testing.T) {
	for _, kind := range []string{"tap", "long_press"} {
		t.Run(kind, func(t *testing.T) {
			h := newTapScopeHarness(t)
			recorder := &revalDevice{fakeDevice: h.device}
			h.engine.dev = recorder
			step := func(_ *fakeDevice, d device.Display) (device.Capture, error) {
				return bubbleRootOnly(d, tapContentBounds), nil
			}
			h.device.scriptCaptures(step, step, step)
			o := h.startSession().Observation.ID
			ref := tapPublicBoundsNode(currentTree(t, h.engine).Root, tapContentBounds).Ref
			request := func(extra string) *protocol.ActRequest {
				q, e := protocol.DecodeAct([]byte(`{"reference":"` + o + `","kind":"` + kind + `","target":{"ref":"` + ref + `"}` + extra + `}`))
				if e != nil {
					t.Fatal(e)
				}
				return q
			}
			plain := h.actWith(t, "Pplain", request(""))
			requireStaticRejection(t, plain, "unsupported_node_action", "no_interactive_ancestor")
			for _, hint := range []string{"仅在", "原 ref", "assume_action=true"} {
				if !strings.Contains(plain.Error.Message, hint) {
					t.Fatalf("missing %q in %q", hint, plain.Error.Message)
				}
			}
			q := request(`,"assume_action":true`)
			r := h.actWith(t, "Passume", q)
			if r.Outcome != OutcomeExecuted {
				t.Fatalf("%s %+v", r.Outcome, r.Error)
			}
			status, e := h.engine.Status("agent", "Passume")
			if e != nil {
				t.Fatal(e)
			}
			for _, res := range []*protocol.Result{r, status, h.actWith(t, "Passume", q)} {
				if len(res.Warnings) != 1 || res.Warnings[0].Code != "action_assumed" || len(res.Warnings[0].Refs) != 1 || res.Warnings[0].Refs[0] != ref {
					t.Fatalf("warnings: %+v", res.Warnings)
				}
			}
			recorder.recMu.Lock()
			defer recorder.recMu.Unlock()
			if len(recorder.taps)+len(recorder.longPresses) != 1 || (kind == "tap") != (len(recorder.taps) == 1) {
				t.Fatal("wrong dispatch or repeated P dispatched twice")
			}
		})
	}
}

func TestActAssumeActionOverlap(t *testing.T) {
	for _, kind := range []string{"tap", "long_press"} {
		for _, hard := range []bool{false, true} {
			c := intentCapture(pointFallbackDisplay(), "button")
			c.Nodes[2].Clickable = false
			c.Nodes[1].DrawingOrder = 2
			if hard {
				c.Nodes[1].Enabled = false
			} else {
				c.Nodes[1].Bounds = device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}
				b := intentSibling(&c, "other-right")
				b.Bounds = device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
				b.DrawingOrder = 3
			}
			obs := intentObservation(t, c)
			n := publicNodeByRawIndex(obs.Projection, 2)
			op := &protocol.Operation{Type: kind, Target: &protocol.Target{UseRef: true, Ref: n.Ref}, HasAssumeAction: true, AssumeAction: true}
			_, _, p, err := staticTapRefCheck(obs, op)
			if hard {
				if err == nil || err.Code != "no_safe_point" {
					t.Fatalf("hard %s: %v", kind, err)
				}
				continue
			}
			if err != nil || p == nil || len(p.warnings) != 2 || p.warnings[0].Code != "overlapped_point" || len(p.warnings[0].Refs) == 0 || p.warnings[0].Refs[0] == n.Ref || p.warnings[1].Code != "action_assumed" || p.warnings[1].Refs[0] != n.Ref {
				t.Fatalf("L3 %s: %v %+v", kind, err, p)
			}
		}
	}
}

func TestActAssumeActionRebind(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	c.Nodes[2].Clickable = false
	c.Nodes[2].Text, c.Nodes[2].TextSet = "Advanced settings", true
	obs := intentObservation(t, c)
	n := publicNodeByRawIndex(obs.Projection, 2)
	op := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: n.Ref}, HasAssumeAction: true, AssumeAction: true}
	_, _, p, e := staticTapRefCheck(obs, op)
	if e != nil || p.relaxLevel != relaxLevelL2 || !p.actionAssumed {
		t.Fatalf("L2: %v", e)
	}
	fresh := overlapClone(c)
	b := device.Rect{Left: 110, Top: 360, Right: 510, Bottom: 560}
	fresh.Nodes[2].Bounds, fresh.Nodes[2].RawBounds, fresh.Nodes[2].ScreenBounds = b, b, b
	decision, err := planActRebind(rebindReqWithPlan(t, obs, p, "tap", targetChangedReasonTargetMissing, &fresh))
	if err != nil || decision.Frame == nil || !b.Contains(decision.Frame.x, decision.Frame.y) || p.warnings[0].Refs[0] != n.Ref {
		t.Fatalf("rebind: %+v %v", decision, err)
	}
	fresh.Nodes[2].Clickable = true
	decision, _ = planActRebind(rebindReqWithPlan(t, obs, p, "tap", targetChangedReasonTargetMissing, &fresh))
	if decision.Frame != nil {
		t.Fatal("changed capability admitted")
	}
}
func TestActAssumeActionBubble(t *testing.T) {
	for _, known := range []bool{false, true} {
		c := bubblePage(pointFallbackDisplay(), tapCardBounds, tapContentBounds, "post", known)
		obs := intentObservation(t, c)
		n := publicNodeByRawIndex(obs.Projection, 2)
		for _, bubble := range []bool{false, true} {
			op := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: n.Ref}, HasAssumeAction: true, AssumeAction: true, HasBubble: true, Bubble: bubble}
			_, _, p, e := staticTapRefCheck(obs, op)
			if e != nil || p.bubbleAncestorRaw != nil || p.targetRef != n.Ref || p.actionAssumed == known || (len(p.warnings) > 0) == known {
				t.Fatalf("known=%t bubble=%t plan=%+v err=%v", known, bubble, p, e)
			}
		}
	}
}

func TestActAssumeActionFreshCapability(t *testing.T) {
	for _, kind := range []string{"tap", "long_press"} {
		for _, known := range []bool{false, true} {
			h := newTapScopeHarness(t)
			page := func(enabled bool) captureStep {
				return func(_ *fakeDevice, d device.Display) (device.Capture, error) {
					c := bubbleRootOnly(d, tapContentBounds)
					c.Nodes[1].HasClickable, c.Nodes[1].HasLongClick = true, true
					c.Nodes[1].Clickable = enabled && kind == "tap"
					c.Nodes[1].LongClickable = enabled && kind == "long_press"
					return c, nil
				}
			}
			h.device.scriptCaptures(page(known), page(!known), page(!known), page(!known))
			id := h.startSession().Observation.ID
			ref := tapPublicBoundsNode(currentTree(t, h.engine).Root, tapContentBounds).Ref
			q := tapRefRequest(id, ref)
			q.Operation.Type = kind
			q.Operation.AssumeAction, q.Operation.HasAssumeAction = true, true
			r := h.actWith(t, "Pchanged", q)
			if r.Error == nil || r.Error.Code != protocol.CodeTargetChanged || len(r.Warnings) != 0 || r.Outcome != OutcomeNotExecuted {
				t.Fatalf("%s known=%t error=%v warnings=%+v", kind, known, r.Error, r.Warnings)
			}
			proposalRequireNoDispatch(t, h)
		}
	}
}
