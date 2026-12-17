package engine

import (
	"context"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func layerRefCapture(d device.Display, op string, target, blocker device.Rect, order int) device.Capture {
	c := buildCapture(d, []rawNodeSpec{
		{Parent: -1, Bounds: screenRectFromDisplay(d), Class: "android.widget.FrameLayout"},
		scrollOverlayTestList(0, blocker), scrollOverlayTestButton(0, target, "target"),
	})
	for i := range c.Nodes {
		n := &c.Nodes[i]
		n.WindowID, n.HasWindowID = 7, true
		n.HasDrawingOrder = order >= 0
	}
	c.Nodes[1].DrawingOrder = order
	n := &c.Nodes[2]
	n.DrawingOrder = 1
	switch op {
	case "long_press":
		n.HasLongClick, n.LongClickable = true, true
	case "text":
		n.HasPassword = true
		n.ClassName, n.Editable = "android.widget.EditText", true
	}
	return c
}

func layerRefPlan(t *testing.T, c device.Capture, op string, index int) (*tapPlan, *protocol.APIError) {
	t.Helper()
	p := scrollProjection(t, c)
	obs := &observationState{Projection: p, Screen: c.Display, DisplayID: c.Display.ID}
	n := publicNodeByRawIndex(p, index)
	if n == nil {
		t.Fatal("target missing")
	}
	req := tapRefRequest("", n.Ref).Operation
	req.Type = op
	plan := staticTapRefCheck
	if op == "text" {
		plan = staticTextRefCheck
	}
	_, _, got, err := plan(obs, &req)
	return got, err
}

func TestLayerRefStatic(t *testing.T) {
	d := device.Display{ID: 12, Width: 1200, Height: 2600, Density: 420}
	fab := scrollOverlayTestRect(991, 2304, 1187, 2500)
	for _, op := range []string{"tap", "long_press", "text"} {
		for _, tc := range []struct {
			name          string
			order, bottom int
			allow         bool
		}{
			{"background", 0, 2600, true}, {"exclusive", 0, 2411, true}, {"inferred_exclusive", 1, 2411, true}, {"foreground", 2, 2600, false}, {"avoid", 2, 2411, true},
		} {
			t.Run(op+"/"+tc.name, func(t *testing.T) {
				c := layerRefCapture(d, op, fab, scrollOverlayTestRect(0, 0, 1200, tc.bottom), tc.order)
				p, err := layerRefPlan(t, c, op, 2)
				if !tc.allow {
					if p != nil && p.strategy != tapModeRejected || err == nil || err.Code != protocol.CodeNoSafePoint {
						t.Fatalf("covered target accepted or wrong error: %v", err)
					}
					return
				}
				if p == nil || err != nil {
					t.Fatalf("target rejected: %v", err)
				}
				if tc.bottom == 2411 && p.y < 2411 {
					t.Fatalf("expected y>=2411, got %d", p.y)
				}
			})
		}
	}
}

func TestLayerRefDispatch(t *testing.T) {
	target := scrollOverlayTestRect(100, 100, 500, 300)
	for _, op := range []string{"tap", "long_press"} {
		step := func(order, bottom int) captureStep {
			return proposalCaptureStep(func(d device.Display) device.Capture {
				return layerRefCapture(d, op, target, scrollOverlayTestRect(0, 0, 900, bottom), order)
			})
		}
		for _, tc := range []struct {
			name                  string
			before, after, bottom int
		}{
			{"static", 2, 2, 500},
			{"keep", 0, 0, 240},
			{"reselect", 0, 2, 240},
			{"reverse", 0, 2, 500},
		} {
			t.Run(op+"/"+tc.name, func(t *testing.T) {
				h := newTapScopeHarness(t)
				fresh := step(tc.after, tc.bottom)
				h.device.scriptCaptures(step(tc.before, 500), fresh, fresh, fresh)
				start := h.startSession()
				id := start.Observation.ID
				ref := proposalFindLabel(t, currentTree(t, h.engine).Root, "target").Ref
				req := tapRefRequest(id, ref)
				req.Operation.Type = op
				count := h.device.captureCount()
				got := h.actWith(t, "Playerref", req)
				switch tc.name {
				case "static":
					proposalRequireStaticReason(t, got, protocol.CodeNoSafePoint, tapStaticReasonBlocked)
					if observationStatus(h, id) != ObservationReady || h.device.captureCount() != count {
						t.Fatal("static rejection consumed observation or captured")
					}
					proposalRequireNoDispatch(t, h)
				case "reverse":
					proposalRequireTargetChanged(t, got, targetChangedReasonScopeBlocked)
					if observationStatus(h, id) == ObservationReady {
						t.Fatal("revalidation returned observation")
					}
					proposalRequireNoDispatch(t, h)
				case "keep":
					proposalRequireExecuted(t, got)
					proposalRequireTap(t, h, [2]int{300, 200})
				case "reselect":
					proposalRequireExecuted(t, got)
					proposalRequireTap(t, h, [2]int{300, 270})
				}
			})
		}
	}
}

func TestLayerRefSubmit(t *testing.T) {
	button := scrollOverlayTestRect(100, 100, 500, 300)
	page := func(d device.Display, order int, enabled bool) device.Capture {
		c := layerRefCapture(d, "tap", button, screenRect(), order)
		c.Nodes[2].Enabled = enabled
		return c
	}
	h, obs := submitTestObservation(t, func(d device.Display) device.Capture { return page(d, 0, false) })
	ref := proposalFindLabel(t, obs.tree().Root, "target").Ref
	req := submitTestTextOperation("input", ref)
	plan, err := planTextSubmitRef(obs, req)
	if err != nil || plan == nil || !plan.initiallyDisabled {
		t.Fatalf("gray submit: %v", err)
	}
	for _, order := range []int{0, 2} {
		fresh := page(obs.Screen, order, true)
		frame, err := h.engine.revalidateSubmitTapFrame(context.Background(), nil, nil, obs, &fresh, plan.tap, true)
		if order == 0 {
			if err != nil || frame == nil || frame.raw != &fresh.Nodes[2] {
				t.Fatalf("enabled submit: %v", err)
			}
		} else if frame != nil || err == nil || err.Details["reason"] != targetChangedReasonScopeBlocked {
			t.Fatalf("covered submit: %v", err)
		}
	}
}

func TestLayerRefRebind(t *testing.T) {
	for _, order := range []int{0, 2} {
		old, fresh := actRebindTestCards()
		actRebindTestAppend(&fresh, 0, revalButton(0, 0, 0, fresh.Display.ID, fresh.Nodes[1].Bounds, "overlay", "", ""))
		layerRefOrder(&old, 1, 0, 0)
		layerRefOrder(&fresh, 1, 4, order)
		req := actRebindTestRequest(t, "tap", &old, 1, &fresh)
		req.OrigPlan.directRef = true
		reason := ""
		if order == 2 {
			reason = targetChangedReasonScopeBlocked
		}
		actRebindTestDecision(t, req, actRebindContainer, reason, 1)
	}
}

func TestLayerRefDryRunAndDiagnostics(t *testing.T) {
	d := targetProofDisplay()
	target := scrollOverlayTestRect(100, 100, 500, 300)
	for _, op := range []string{"tap", "long_press", "text"} {
		for _, order := range []int{-1, 0, 1, 2} {
			c := layerRefCapture(d, op, target, screenRect(), order)
			p := scrollProjection(t, c)
			obs := &observationState{Projection: p, Screen: d, DisplayID: d.ID}
			view, err := collectTapPublicView(obs)
			if err != nil {
				t.Fatal(err)
			}
			n := publicNodeByRawIndex(p, 2)
			req := &protocol.Operation{Type: op, Target: &protocol.Target{UseRef: true, Ref: n.Ref}}
			list := buildStaticCandidates(obs, view, req, []candidateEntry{{node: n, relation: candidateRelationOverlapping}})
			want := order <= 1
			if len(list) != 1 || list[0]["executable"] != want {
				t.Fatalf("%s order=%d expected executable=%v", op, order, want)
			}
			plan := &tapPlan{directRef: op == "tap", x: 300, y: 200}
			_, refs := matchedTapRejectionDiagnostics(obs, view, req, n, n, plan, targetChangedReasonScopeBlocked)
			if want && len(refs) != 0 || order == 2 && (len(refs) != 1 || refs[0] != publicNodeByRawIndex(p, 1).Ref) {
				t.Fatalf("%s order=%d unexpected blockers %v", op, order, refs)
			}
		}
	}
}

func layerRefOrder(c *device.Capture, target, other, order int) {
	for i := range c.Nodes {
		n := &c.Nodes[i]
		n.HasDrawingOrder, n.HasWindowID, n.WindowID = true, true, 7
	}
	c.Nodes[target].DrawingOrder = 1
	c.Nodes[other].DrawingOrder = order
}

func TestLayerRefIndirect(t *testing.T) {
	bounds := scrollOverlayTestRect(100, 300, 700, 500)
	for _, kind := range []string{"bubble", "colocated", "delegate", "wrapper", "residual"} {
		t.Run(kind, func(t *testing.T) {
			page := func(d device.Display, order int) device.Capture {
				exec := revalButton(1, 0, 1, d.ID, bounds, "target", "", "")
				c := revalCapture(d, revalRoot(d.ID, 1), exec)
				label := actRebindTestLabel("visual", bounds)
				switch kind {
				case "bubble":
					actRebindTestAppend(&c, 1, label)
				case "colocated":
					actRebindTestAppend(&c, 0, label)
				case "delegate":
					actRebindTestAppend(&c, 1, revalButton(0, 0, 0, d.ID, bounds, "delegate", "", ""))
				case "wrapper":
					c.Nodes[1].Clickable, c.Nodes[1].LongClickable = false, false
					c.Nodes[1].ClassName = "android.widget.FrameLayout"
					actRebindTestAppend(&c, 1, revalEditText(0, 0, 0, d.ID, bounds, "", "editor", "", false))
				case "residual":
					c = residualRevalidationPage(d, 0, 16)
				}
				cover := revalButton(0, 0, 0, d.ID, screenRect(), "external", "", "")
				actRebindTestAppend(&c, 0, cover)
				layerRefOrder(&c, 1, len(c.Nodes)-1, order)
				return c
			}
			h, obs := submitTestObservation(t, func(d device.Display) device.Capture { return page(d, 0) })
			index := 1
			if kind == "bubble" || kind == "colocated" {
				index = 2
			}
			n := publicNodeByRawIndex(obs.Projection, index)
			if n == nil {
				t.Fatal("missing source")
			}
			req := protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: n.Ref}}
			check := staticTapRefCheck
			if kind == "wrapper" {
				req.Type = "text"
				check = staticTextRefCheck
			}
			_, _, plan, err := check(obs, &req)
			if err != nil || plan == nil {
				t.Fatalf("static: %v", err)
			}
			if kind == "delegate" && plan.delegateRaw == nil || kind == "colocated" && plan.colocatedRaw == nil || kind == "bubble" && plan.bubbleAncestorRaw == nil || kind == "residual" && !plan.residual || kind == "wrapper" && !plan.targetRaw.Editable {
				t.Fatalf("wrong strategy %s", plan.strategy)
			}
			for _, order := range []int{0, 2} {
				fresh := page(obs.Screen, order)
				frame, err := h.engine.revalidateTapTargetFrame(context.Background(), nil, nil, obs, &fresh, plan)
				if order == 0 {
					if err != nil || frame == nil || frame.x != plan.x || frame.y != plan.y {
						t.Fatalf("original point lost: %v", err)
					}
				} else if frame != nil || err == nil || err.Details["reason"] != targetChangedReasonScopeBlocked {
					t.Fatalf("expected blocked after reversal, got %v", err)
				}
			}
		})
	}
}

func TestLayerRefSubmitDispatch(t *testing.T) {
	step := func(text string, order int) captureStep {
		return func(f *fakeDevice, d device.Display) (device.Capture, error) {
			c, err := submitTextPageStep(submitTextInputBounds(), text, true, text != "")(f, d)
			actRebindTestAppend(&c, 0, revalButton(0, 0, 0, d.ID, submitTextButtonBounds(), "external", "", ""))
			layerRefOrder(&c, 2, 3, order)
			return c, err
		}
	}
	for _, order := range []int{0, 2} {
		initial, after := step("", 0), step("hello", order)
		h, dev, id, ref, root := newSubmitTextHarness(t, initial)
		h.device.scriptCaptures(initial, after, after, after)
		dev.setSteps = []textSetStep{{result: exactText("hello")}}
		dev.getSteps = []textGetStep{{result: exactText("hello")}}
		trueValue := true
		got := h.actWith(t, "Playersubmit", submitTextActRequest(id, ref, "hello", &trueValue, proposalFindLabel(t, root, "Search").Ref))
		if order == 0 {
			proposalRequireExecuted(t, got)
			requireTextRefNoTapDispatch(t, dev, 1, 1, 0)
			if !submitTextButtonBounds().Contains(dev.taps[0][1], dev.taps[0][2]) {
				t.Fatal("wrong submit point")
			}
		} else {
			if got.Outcome != OutcomePartial || got.Error == nil || got.Error.Code != protocol.CodeTextSubmitNotExecuted {
				t.Fatalf("covered submit: %s %v", got.Outcome, got.Error)
			}
			requireTextRefNoTapDispatch(t, dev, 0, 1, 0)
		}
	}
}

func TestLayerRefRounds(t *testing.T) {
	base := screenRect()
	partial := scrollOverlayTestRect(0, 0, 100, 100)
	for _, tc := range []struct {
		soft   device.Rect
		cancel bool
		want   int
	}{{base, false, 1}, {partial, false, 2}, {partial, true, 1}} {
		stopped := false
		v := &tapPublicView{stopped: func() bool { return stopped }}
		s := &tapScope{base: base, facts: &refEvidence{view: v}, soft: []tapBlockedRect{{rect: tc.soft}}}
		count := 0
		for round := range s.rounds {
			count++
			if (round == s) != (tc.soft == base || count == 2) {
				t.Fatal("wrong search order")
			}
			stopped = tc.cancel
		}
		if count != tc.want || len(s.blocked) != 0 {
			t.Fatalf("rounds=%d hard=%d", count, len(s.blocked))
		}
	}
}

func TestLayerRefColocatedIdentity(t *testing.T) {
	d := targetProofDisplay()
	r := scrollOverlayTestRect(100, 300, 600, 450)
	label := proposalNode(1, 0, 1, d, r, "android.widget.TextView", "anchor")
	first := proposalClickableNode(2, 0, 1, d, r, "android.widget.Button", "first")
	second := proposalClickableNode(3, 0, 1, d, r, "android.widget.Button", "second")
	c := revalCapture(d, revalRoot(d.ID, 1, 2, 3), label, first, second)
	layerRefOrder(&c, 2, 3, 2)
	p := scrollProjection(t, c)
	obs := &observationState{Projection: p, Screen: d, DisplayID: d.ID}
	req := protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: publicNodeByRawIndex(p, 1).Ref}}
	_, _, plan, err := staticTapRefCheck(obs, &req)
	if plan != nil || err == nil || err.Details["reason"] != staticReasonColocatedAmbiguous {
		t.Fatalf("paint order resolved an ambiguous binding: %v", err)
	}
}

func TestLayerRefBubbleCannotSwitchToCover(t *testing.T) {
	d := targetProofDisplay()
	r := scrollOverlayTestRect(100, 300, 600, 450)
	parent := proposalClickableNode(1, 0, 1, d, r, "android.widget.FrameLayout", "parent")
	parent.Children = []int{2}
	label := proposalNode(2, 1, 2, d, r, "android.widget.TextView", "anchor")
	cover := proposalClickableNode(3, 0, 1, d, r, "android.widget.Button", "cover")
	c := revalCapture(d, revalRoot(d.ID, 1, 3), parent, label, cover)
	layerRefOrder(&c, 1, 3, 2)
	p := scrollProjection(t, c)
	obs := &observationState{Projection: p, Screen: d, DisplayID: d.ID}
	req := protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: publicNodeByRawIndex(p, 2).Ref}}
	_, _, plan, err := staticTapRefCheck(obs, &req)
	if plan != nil || err == nil || err.Code != protocol.CodeNoSafePoint {
		t.Fatalf("bubble switched to foreground cover: %v", err)
	}
}
