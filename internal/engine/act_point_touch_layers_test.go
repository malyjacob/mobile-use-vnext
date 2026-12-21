package engine

import (
	"context"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func pointLayerFrame(kind string) device.Capture {
	d := pointFallbackDisplay()
	d.Width, d.Height = 1260, 2700
	row := pointFallbackInteractive(1, 0, 1, d, device.Rect{Left: 40, Top: 2250, Right: 1240, Bottom: 2411}, "android.widget.Button", "row")
	button := pointFallbackInteractive(2, 0, 1, d, device.Rect{Left: 991, Top: 2304, Right: 1187, Bottom: 2500}, "android.widget.Button", "button")
	c := pointFallbackCapture(d, pointFallbackRoot(d, 1, 2), row, button)
	for i := range c.Nodes {
		n := &c.Nodes[i]
		n.HasWindowID, n.WindowID = true, 7
		n.HasDrawingOrder, n.DrawingOrder = true, i
		if kind == "text" && i != 0 {
			n.Editable, n.ClassName, n.ResourceID = true, "android.widget.EditText", n.Text
		}
	}
	return c
}

func pointLayerOp(kind string) *protocol.Operation {
	if kind == "swipe" {
		return &protocol.Operation{Type: kind, From: &protocol.Point{X: 1089, Y: 2402}, To: &protocol.Point{X: 1089, Y: 1000}}
	}
	return &protocol.Operation{Type: kind, Target: &protocol.Target{X: 1089, Y: 2402}}
}

func TestActPointLayersForeground(t *testing.T) {
	for _, kind := range []string{"tap", "long_press", "text", "swipe"} {
		t.Run(kind, func(t *testing.T) {
			old, fresh := pointLayerFrame(kind), pointLayerFrame(kind)
			fresh.Nodes[1].Text = "changed"
			op := pointLayerOp(kind)
			run := pointFallbackPrepare(t, old, fresh, 1089, 2402, op)
			check, err := resolveObservedPoint(run.obs, op)
			if err != nil || len(check.indices) != 1 || check.indices[0] != 2 {
				t.Fatalf("expected foreground only at fixed point, got %+v err=%+v", check, err)
			}
			p := &testProjector{builder: observation.NewBuilder()}
			pointFallbackRequireAllowed(t, (&Engine{}).provePointTarget(context.Background(), nil, p, run.fresh, run.obs, check, op))
		})
	}
}

func TestActPointLayersScrollBlocker(t *testing.T) {
	c := pointLayerFrame("tap")
	c.Nodes[2].Clickable, c.Nodes[2].LongClickable, c.Nodes[2].Scrollable = false, false, true
	op := pointLayerOp("tap")
	run := pointFallbackPrepare(t, c, c, 1089, 2402, op)
	if p, err := resolveObservedPoint(run.obs, op); err != nil || len(p.warnings) != 1 {
		t.Fatalf("expected front scroll branch to block tap, got %+v", err)
	}
}

func TestActPointLayersWindowAndThirdBranch(t *testing.T) {
	op := pointLayerOp("tap")
	resolve := func(c device.Capture) (*pointCheck, *protocol.APIError) {
		run := pointFallbackPrepare(t, c, c, 1089, 2402, op)
		return resolveObservedPoint(run.obs, op)
	}
	c := pointLayerFrame("tap")
	c.Nodes[1].WindowID = 8
	c.Nodes[1].DrawingOrder = 10
	c.WindowListKnown = true
	c.Windows = []device.WindowFact{
		{ID: 7, Layer: 1, SingleRect: true, Touchable: c.Display.Bounds()},
		{ID: 8, Layer: 0, SingleRect: true, Touchable: c.Display.Bounds()},
	}
	if check, err := resolve(c); err != nil || check.index != 2 {
		t.Fatalf("cross window: %+v %v", check, err)
	}
	c.Windows = append(c.Windows, device.WindowFact{ID: 9, Layer: 2, Bounds: c.Display.Bounds()})
	if _, err := resolve(c); err != nil {
		t.Fatalf("unreadable higher window: %v", err)
	}

	c = pointLayerFrame("tap")
	n := c.Nodes[1]
	n.Index, n.HasDrawingOrder, n.Text = 3, false, "third"
	n.HasWindowID = false
	c.Nodes[0].Children = append(c.Nodes[0].Children, 3)
	c.Nodes = append(c.Nodes, n)
	if _, err := resolve(c); err != nil {
		t.Fatalf("partial order: %v", err)
	}
	c.Nodes[2].Clickable, c.Nodes[3].Clickable = false, false
	if _, err := resolve(c); err != nil {
		t.Fatalf("known interceptor in partial order: %v", err)
	}
	c.Nodes[2].DrawingOrder = 0
	if _, err := resolve(c); err != nil {
		t.Fatalf("original action resolution: %v", err)
	}
}

func TestActPointLayersSwipeSettle(t *testing.T) {
	op := pointLayerOp("swipe")
	build := func() device.Capture {
		c := pointLayerFrame("swipe")
		for i := 1; i <= 2; i++ {
			n := &c.Nodes[i]
			n.Clickable, n.LongClickable, n.Scrollable = false, false, true
			n.ClassName = "android.widget.ScrollView"
			n.Bounds = c.Display.Bounds()
			n.RawBounds = n.Bounds
		}
		return c
	}
	c := build()
	p := &testProjector{builder: observation.NewBuilder()}
	clue := (&Engine{}).newSwipeGestureSettleClue(&workState{Projector: p}, &c, op, &pointCheck{state: pointUnique})
	if clue == nil || clue.swipe.viewportIndex != 2 {
		t.Fatal("missing front viewport")
	}
	for _, reverse := range []bool{false, true} {
		fresh := build()
		if reverse {
			fresh.Nodes[1].DrawingOrder = 3
		}
		projection, err := p.Preview(&fresh)
		if err != nil {
			t.Fatal(err)
		}
		_, ok := gestureSwipeHitSet(clue.swipe, &sampleFrame{capture: fresh, projection: projection}, 2)
		if ok == reverse {
			t.Fatalf("origin evidence: reversed=%v, ok=%v", reverse, ok)
		}
	}
}

func TestActPointLayersFocusIdentity(t *testing.T) {
	before := pointLayerFrame("text")
	for name, mutate := range map[string]func(*device.Capture){
		"window":         func(c *device.Capture) { c.Nodes[2].WindowID++ },
		"task":           func(c *device.Capture) { c.Foreground.TaskID = intPtr(43) },
		"protected":      func(c *device.Capture) { c.Nodes[2].Password = true },
		"second focused": func(c *device.Capture) { c.Nodes[1].Focused = true },
		"duplicate":      func(c *device.Capture) { c.Nodes[1].ResourceID = c.Nodes[2].ResourceID },
		"structure":      func(c *device.Capture) { c.Nodes[2].Checkable = true },
	} {
		t.Run(name, func(t *testing.T) {
			after := pointLayerFrame("text")
			after.Nodes[2].Focused = true
			mutate(&after)
			focused, ok := bindFocusedTextAtPoint(&after, nil, 1089, 2402)
			if ok && samePointEditor(context.Background(), nil, &before, &after, &before.Nodes[2], focused, 1089, 2402) {
				t.Fatal("accepted a different or unproven editor")
			}
		})
	}
}

func pointLayerProof(t *testing.T, kind string, old, fresh device.Capture) *protocol.APIError {
	t.Helper()
	op := pointLayerOp(kind)
	run := pointFallbackPrepare(t, old, fresh, 1089, 2402, op)
	check, err := resolveObservedPoint(run.obs, op)
	if err != nil || kind == "swipe" && check.state == pointNone {
		t.Fatalf("admission: %+v %v", check, err)
	}
	p := &testProjector{builder: observation.NewBuilder()}
	return (&Engine{}).provePointTarget(context.Background(), nil, p, run.fresh, run.obs, check, op)
}

func TestActPointLayersRevalidation(t *testing.T) {
	for _, kind := range []string{"tap", "long_press", "text", "swipe"} {
		t.Run(kind, func(t *testing.T) {
			base := pointLayerFrame(kind)
			solo := pointLayerFrame(kind)
			solo.Nodes[1].Visible = false
			pointFallbackRequireAllowed(t, pointLayerProof(t, kind, base, solo))
			pointFallbackRequireAllowed(t, pointLayerProof(t, kind, solo, base))
			for name, mutate := range map[string]func(*device.Capture){
				"swap":      func(c *device.Capture) { c.Nodes[1].DrawingOrder = 3 },
				"no_window": func(c *device.Capture) { c.Nodes[1].HasWindowID = false },
				"window": func(c *device.Capture) {
					for i := range c.Nodes {
						c.Nodes[i].WindowID = 8
					}
				},
				"identity":  func(c *device.Capture) { c.Nodes[2].ClassName = "other.EditText" },
				"duplicate": func(c *device.Capture) { c.Nodes[1] = c.Nodes[2]; c.Nodes[1].Index, c.Nodes[1].DrawingOrder = 1, 1 },
				"empty":     func(c *device.Capture) { c.Nodes[1].Visible, c.Nodes[2].Visible = false, false },
			} {
				t.Run(name, func(t *testing.T) {
					fresh := pointLayerFrame(kind)
					mutate(&fresh)
					if kind == "swipe" {
						pointFallbackRequirePointChanged(t, pointLayerProof(t, kind, base, fresh))
					} else {
						pointFallbackRequireAllowed(t, pointLayerProof(t, kind, base, fresh))
					}
				})
			}
		})
	}
}

func pointLayerChild(c *device.Capture, parent int, label string) {
	index := len(c.Nodes)
	child := pointFallbackNode(index, parent, 2, c.Display, c.Nodes[parent].Bounds, "android.widget.TextView", label)
	child.HasWindowID, child.WindowID = true, 7
	c.Nodes[parent].Children = append(c.Nodes[parent].Children, index)
	c.Nodes = append(c.Nodes, child)
}

func TestActPointLayersDepthAndCap(t *testing.T) {
	c := pointLayerFrame("tap")
	pointLayerChild(&c, 1, "deep")
	op := pointLayerOp("tap")
	run := pointFallbackPrepare(t, c, c, 1089, 2402, op)
	check, err := resolveObservedPoint(run.obs, op)
	if err != nil || check.index != 2 {
		t.Fatalf("deeper background won: %+v %v", check, err)
	}
	if label, _ := controlLabelForPoint(run.obs, check); label != "button" {
		t.Fatalf("activity label = %q", label)
	}
	grown := pointLayerFrame("tap")
	pointLayerChild(&grown, 2, "front")
	pointLayerChild(&grown, 2, "decoration")
	pointFallbackRequireAllowed(t, pointLayerProof(t, "tap", c, grown))
	for range maxPointHitSet {
		pointLayerChild(&grown, 2, "more")
	}
	for _, kind := range []string{"tap", "swipe"} {
		if kind == "swipe" {
			pointFallbackRequirePointChanged(t, pointLayerProof(t, kind, c, grown))
		} else {
			pointFallbackRequireAllowed(t, pointLayerProof(t, kind, c, grown))
		}
		run = pointFallbackPrepare(t, grown, grown, 1089, 2402, pointLayerOp(kind))
		check, err = resolveObservedPoint(run.obs, run.operation)
		if kind == "tap" && err != nil ||
			kind == "swipe" && (err != nil || check.state != pointNone || check.empty) {
			t.Fatalf("%s overflow = %+v %v", kind, check, err)
		}
	}
	// Filtering a lone deeper background must not expose an oversized
	// shallower set as an ordinary hit set.
	wide := pointLayerFrame("tap")
	for range maxPointHitSet {
		n := wide.Nodes[2]
		n.Index = len(wide.Nodes)
		n.DrawingOrder = 2
		wide.Nodes[0].Children = append(wide.Nodes[0].Children, n.Index)
		wide.Nodes = append(wide.Nodes, n)
	}
	pointLayerChild(&wide, 1, "deep")
	wide.Nodes[2].DrawingOrder = 3
	for i := 3; i < len(wide.Nodes)-1; i++ {
		wide.Nodes[i].Clickable, wide.Nodes[i].LongClickable = false, false
		wide.Nodes[i].HasWindowID = false
	}
	run = pointFallbackPrepare(t, wide, wide, 1089, 2402, op)
	if _, err = resolveObservedPoint(run.obs, op); err != nil {
		t.Fatalf("post-filter overflow = %v", err)
	}
}

func pointLayerStep(kind string, focus int, mutate func(*device.Capture)) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		c := pointLayerFrame(kind)
		c.Display = d
		for i := range c.Nodes {
			n := &c.Nodes[i]
			n.DisplayID = d.ID
			n.Bounds = device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 600}
			if i == 0 {
				n.Bounds = d.Bounds()
			}
			n.RawBounds = n.Bounds
			n.Focused = i == focus
		}
		if mutate != nil {
			mutate(&c)
		}
		return c
	})
}

func TestActPointLayersDispatch(t *testing.T) {
	for _, kind := range []string{"tap", "long_press", "swipe", "text"} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			rec := &pointDisambiguationTextTargetDevice{fakeDevice: h.device}
			h.engine.dev = rec
			h.device.scriptCaptures(pointLayerStep(kind, -1, nil))
			start := h.startSession()
			h.device.scriptCaptures(pointLayerStep(kind, -1, func(c *device.Capture) { c.Nodes[1].Text = "changed" }), pointLayerStep(kind, 2, nil))
			op := protocol.Operation{Type: kind, Target: &protocol.Target{X: 500, Y: 400}}
			if kind == "text" {
				op.Text = "hello"
			}
			if kind == "swipe" {
				op = protocol.Operation{Type: kind, From: &protocol.Point{X: 500, Y: 400}, To: &protocol.Point{X: 500, Y: 1000}, DurationMS: 317}
			}
			result := h.actCoordinate(t, start.Observation.ID, op)
			proposalRequireExecuted(t, result)
			if kind == "swipe" {
				proposalRequireSwipe(t, h, swipeCall{displayID: 12, x1: 500, y1: 400, x2: 500, y2: 1000, durationMS: 317})
			} else if len(h.device.taps) != 1 || h.device.taps[0] != [2]int{500, 400} {
				t.Fatalf("taps = %v", h.device.taps)
			}
			if kind == "text" && (len(rec.textTargets) != 1 || rec.textTargets[0].ResourceID != "button") {
				t.Fatalf("wrong write: %+v", rec.textTargets)
			}
		})
	}
}

func TestActPointLayersFocusTransfer(t *testing.T) {
	h := newHarness(t)
	step := pointLayerStep("text", -1, nil)
	h.device.scriptCaptures(step)
	start := h.startSession()
	before := h.device.captureCount()
	// Two focused editors covering the same tap point leave coordinate binding
	// ambiguous. The dispatched focus tap delivers the settled page without a
	// write, and the first response omits recovery when the new O is ready.
	h.device.scriptCaptures(step, pointLayerStep("text", 1, func(c *device.Capture) { c.Nodes[2].Focused = true }), pointLayerStep("text", 2, nil))
	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{Type: "text", Text: "hello", Target: &protocol.Target{X: 500, Y: 400}})
	if result.Outcome != OutcomeUncertain || result.Error == nil || result.Error.Code != protocol.CodeTextTargetUnknown ||
		len(h.device.taps) != 1 || len(h.device.texts) != 0 {
		t.Fatalf("focus transfer: %s %+v taps=%v writes=%d", result.Outcome, result.Error, h.device.taps, len(h.device.texts))
	}
	if result.Observation == nil || result.Observation.Status != "complete" || result.Observation.ID == "" {
		t.Fatalf("focus delivery observation = %+v, want a ready new O", result.Observation)
	}
	if result.Recovery != nil {
		t.Fatalf("focus delivery recovery = %+v, want omitted", result.Recovery)
	}
	if got := h.device.captureCount() - before; got != 4 {
		t.Fatalf("got %d reads, want revalidation, focus frame and two settled delivery frames", got)
	}
}

func TestActPointLayersClaimAndDiagnostics(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(pointLayerStep("tap", -1, func(c *device.Capture) { c.Nodes[2].HasWindowID = false }))
	start := h.startSession()
	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{Type: "tap", Target: &protocol.Target{X: 500, Y: 400}})
	proposalRequireExecuted(t, result)
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "ambiguous_point" {
		t.Fatalf("missing planning warning: %+v", result)
	}
	// Known same-layer cross-window competition remains a pre-claim rejection.
	h = newHarness(t)
	h.device.scriptCaptures(pointLayerStep("tap", -1, func(c *device.Capture) {
		c.WindowListKnown = true
		c.Windows = []device.WindowFact{{ID: 7, Layer: 1, Bounds: c.Display.Bounds()}, {ID: 8, Layer: 1, Bounds: c.Display.Bounds()}}
	}))
	start = h.startSession()
	result = h.actCoordinate(t, start.Observation.ID, protocol.Operation{Type: "tap", Target: &protocol.Target{X: 500, Y: 400}})
	requireNotExecuted(t, result, protocol.CodeAmbiguousPoint)
	if observationStatus(h, start.Observation.ID) != ObservationReady {
		t.Fatal("cross-window rejection consumed O")
	}
	proposalRequireNoDispatch(t, h)
}
