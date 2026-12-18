package engine

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

var intentRect = device.Rect{Left: 100, Top: 100, Right: 500, Bottom: 300}

func intentCapture(d device.Display, kind string) device.Capture {
	c := layerRefCapture(d, "tap", intentRect, intentRect, 0)
	c.Nodes[0].Children = []int{2, 1}
	c.Nodes[2].DrawingOrder = 0
	b := &c.Nodes[1]
	b.HasEnabled, b.Enabled, b.HasClickable, b.HasCheckable, b.HasPassword, b.HasLongClick, b.HasScrollable = true, true, true, true, true, true, true
	b.Clickable, b.LongClickable, b.Scrollable = kind == "button", kind == "long", kind == "scroll"
	if kind != "scroll" {
		b.ClassName = "android.widget.Button"
	}
	b.Text, b.TextSet = "other", true
	return c
}

func intentStep(kind string, edit func(*device.Capture)) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		c := intentCapture(d, kind)
		if edit != nil {
			edit(&c)
		}
		return c
	})
}

func intentRequest(t *testing.T, h *harness, id string, point bool) *protocol.ActRequest {
	if point {
		return &protocol.ActRequest{Reference: id, Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{X: 300, Y: 200}}}
	}
	return tapRefRequest(id, proposalFindLabel(t, currentTree(t, h.engine).Root, "target").Ref)
}

func TestActTapIntentDispatch(t *testing.T) {
	for _, kind := range []string{"scroll", "long", "button"} {
		for _, mode := range []string{"equal", "missing", "bothMissing"} {
			for _, target := range []string{"ref", "point"} {
				if kind == "button" && target == "point" {
					continue
				}
				t.Run(kind+"/"+mode+"/"+target, func(t *testing.T) {
					h := newTapScopeHarness(t)
					step := intentStep(kind, func(c *device.Capture) {
						c.Nodes[1].HasDrawingOrder = mode == "equal"
						c.Nodes[2].HasDrawingOrder = mode != "bothMissing"
					})
					h.device.scriptCaptures(step, step, step)
					id := h.startSession().Observation.ID
					req := intentRequest(t, h, id, target == "point")
					r := h.actWith(t, "Pintent", req)
					proposalRequireExecuted(t, r)
					proposalRequireTap(t, h, [2]int{300, 200})
				})
			}
		}
	}
}

func intentSibling(c *device.Capture, label string) *device.RawNode {
	b := c.Nodes[1]
	b.Index, b.Text, b.Children = len(c.Nodes), label, nil
	c.Nodes[0].Children = append(c.Nodes[0].Children, b.Index)
	c.Nodes = append(c.Nodes, b)
	return &c.Nodes[b.Index]
}

func intentObservation(t testing.TB, c device.Capture) *observationState {
	t.Helper()
	s, err := observation.NewBuilder().Build(&c)
	if err != nil {
		t.Fatal(err)
	}
	return &observationState{Projection: &Projection{Tree: s.Tree, Capture: s.Capture, Source: s.Source}, Screen: c.Display, DisplayID: c.Display.ID}
}

func intentPoint() *protocol.Operation {
	return &protocol.Operation{Type: "tap", Target: &protocol.Target{X: 300, Y: 200}}
}

func TestActTapIntentStatic(t *testing.T) {
	d := pointFallbackDisplay()
	for _, tc := range []struct {
		name       string
		edit       func(*device.Capture)
		ref, point bool
	}{
		{"weak", func(c *device.Capture) {}, true, true},
		{"cycle", func(c *device.Capture) {
			c.Nodes[2].DrawingOrder = 2
			c.Nodes[1].HasDrawingOrder = false
			last := intentSibling(c, "last")
			last.HasDrawingOrder, last.DrawingOrder = true, 1
		}, false, false},
		{"removeLast", func(c *device.Capture) { c.Nodes[2].DrawingOrder = 2; c.Nodes[1].HasDrawingOrder = false }, true, true},
		{"duplicate", func(c *device.Capture) { intentSibling(c, "other") }, false, false},
		{"explicit", func(c *device.Capture) { c.Nodes[1].DrawingOrder = 2 }, false, false},
		{"third", func(c *device.Capture) { intentSibling(c, "third").DrawingOrder = 1 }, false, false},
		{"higherWindow", func(c *device.Capture) { intentWindow(c, 3) }, false, false},
		{"equalWindow", func(c *device.Capture) { intentWindow(c, 2) }, false, false},
		{"disabled", func(c *device.Capture) { c.Nodes[1].Enabled = false }, false, false},
		{"protected", func(c *device.Capture) { c.Nodes[1].Password = true }, false, false},
		{"checkable", func(c *device.Capture) { c.Nodes[1].Checkable = true }, false, false},
		{"editable", func(c *device.Capture) { c.Nodes[1].Editable = true }, false, false},
		{"missingCapability", func(c *device.Capture) { c.Nodes[1].HasClickable = false }, false, false},
		{"missingWindow", func(c *device.Capture) { c.Nodes[1].HasWindowID = false }, false, false},
		{"truncated", func(c *device.Capture) { c.Nodes[1].Truncated = true }, false, false},
		{"negative", func(c *device.Capture) { c.Nodes[1].DrawingOrder = -1 }, false, false},
		{"twoButtonsBeforeList", func(c *device.Capture) {
			b := intentSibling(c, "button")
			b.Clickable = true
			c.Nodes[0].Children = []int{2, 3, 1}
		}, true, false},
		{"nestedRow", func(c *device.Capture) {
			pointLayerChild(c, 1, "row")
			c.Nodes[3].Clickable = true
		}, true, false},
		{"externalPassive", func(c *device.Capture) { pointLayerChild(c, 1, "leaf") }, true, false},
		{"passiveTies", func(c *device.Capture) { pointLayerChild(c, 2, "first"); pointLayerChild(c, 2, "second") }, true, true},
		{"internalButton", func(c *device.Capture) { pointLayerChild(c, 2, "inner"); c.Nodes[3].Clickable = true }, false, true},
		{"tooMany", func(c *device.Capture) {
			for i := 0; i < maxPointHitSet; i++ {
				intentSibling(c, fmt.Sprint(i))
			}
		}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := intentCapture(d, "scroll")
			tc.edit(&c)
			obs := intentObservation(t, c)
			n := publicNodeByRawIndex(obs.Projection, 2)
			req := tapRefRequest("", n.Ref).Operation
			_, _, p, err := staticTapRefCheck(obs, &req)
			if (err == nil && p != nil && p.intent != nil) != tc.ref || !tc.ref && err == nil {
				t.Errorf("ref: %+v, %v", p, err)
			}
			v, _ := collectTapPublicView(obs)
			list := buildStaticCandidates(obs, v, &req, []candidateEntry{{node: n, relation: candidateRelationOverlapping}})
			if len(list) != 1 || list[0]["executable"] != tc.ref {
				t.Errorf("dry run: %v", list)
			}
			q, err := resolveObservedPoint(obs, intentPoint())
			switch tc.name {
			case "nestedRow":
				if err != nil || q.intent != nil || q.index != 3 {
					t.Fatal("baseline foreground row changed")
				}
				return
			case "truncated", "negative", "missingWindow":
				if err != nil || q.intent != nil || q.state != pointSet || len(q.indices) != 2 {
					t.Fatal("baseline unfiltered set changed")
				}
				return
			case "internalButton":
				if err != nil || q.foreground.anchor != 3 {
					t.Fatal("expected innermost button")
				}
			}
			if (err == nil && q != nil && q.intent != nil) != tc.point || !tc.point && err == nil {
				t.Errorf("point: %+v, %v", q, err)
			}
		})
	}
}

func intentWindow(c *device.Capture, layer int) {
	c.WindowListKnown = true
	c.Windows = []device.WindowFact{{ID: 7, Layer: 2, SingleRect: true, Touchable: c.Display.Bounds()}, {ID: 8, Layer: layer, Bounds: intentRect}}
}

func TestActTapIntentIdentity(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	obs := intentObservation(t, c)
	for _, idx := range []int{1, 2} {
		n := publicNodeByRawIndex(obs.Projection, idx)
		req := tapRefRequest("", n.Ref).Operation
		req.HasBubble = false
		_, _, plan, err := staticTapRefCheck(obs, &req)
		if err != nil || plan.targetRaw != &obs.Projection.Capture.Nodes[idx] || (plan.intent != nil) != (idx == 2) ||
			plan.delegateRaw != nil || !plan.directRef {
			t.Fatalf("ref %d: %+v %v", idx, plan, err)
		}
		if idx == 2 && canRebindActTarget("tap", n.Ref, targetChangedReasonTargetMissing, plan) {
			t.Fatal("intent rebind")
		}
		fresh := intentCapture(c.Display, "button")
		frame, err := (&Engine{}).revalidateTapTargetFrame(context.Background(), nil, &testProjector{builder: observation.NewBuilder()}, obs, &fresh, plan)
		if err != nil || frame.raw != &fresh.Nodes[idx] {
			t.Fatalf("identity %d: %+v %v", idx, frame, err)
		}
		if idx == 2 {
			_, _, _, err = staticTapRefCheckWithOptions(obs, &req, tapPlanOptions{allowInitiallyDisabled: true})
			if err == nil || err.Code != protocol.CodeNoSafePoint {
				t.Fatal("synthetic submit inherited rule", err)
			}
		}
	}
	p, err := resolveObservedPoint(obs, intentPoint())
	if err != nil || p.intent != nil || p.index != 1 {
		t.Fatalf("ordinary point winner changed: %+v %v", p, err)
	}
	c.Nodes[1].Bounds.Bottom = 240
	plan, err := layerRefPlan(t, c, "tap", 2)
	if err != nil || plan.intent != nil || plan.y < 240 {
		t.Fatalf("exclusive point: %+v %v", plan, err)
	}
	c = intentCapture(c.Display, "scroll")
	c.Nodes[2].HasLongClick, c.Nodes[2].LongClickable = true, true
	if _, err := layerRefPlan(t, c, "long_press", 2); err == nil {
		t.Fatal("long press inherited rule")
	}
}

func TestActTapIntentChanges(t *testing.T) {
	swap := func(c *device.Capture) { c.Nodes[0].Children = []int{1, 2} }
	remove := func(c *device.Capture) { c.Nodes[1].Visible = false }
	extra := func(c *device.Capture) { intentSibling(c, "new") }
	passive := func(c *device.Capture) { pointLayerChild(c, 2, "child") }
	for _, tc := range []struct {
		name          string
		before, after func(*device.Capture)
		ok            bool
	}{
		{"baselineFlip", swap, nil, false},
		{"baselineAdded", remove, nil, false},
		{"newFront", nil, extra, false},
		{"newBack", nil, func(c *device.Capture) { extra(c); c.Nodes[0].Children = []int{3, 2, 1} }, false},
		{"flipped", nil, swap, false},
		{"newKey", nil, func(c *device.Capture) { c.Nodes[1].Text = "replacement" }, false},
		{"newPath", nil, func(c *device.Capture) { c.Nodes[0].ResourceID = "replacement" }, false},
		{"moved", nil, func(c *device.Capture) { c.Nodes[1].Bounds.Right++ }, false},
		{"lostOrder", nil, func(c *device.Capture) { c.Nodes[1].HasWindowID = false }, false},
		{"strong", nil, func(c *device.Capture) { c.Nodes[1].DrawingOrder = 1 }, false},
		{"duplicate", nil, func(c *device.Capture) { intentSibling(c, "other") }, false},
		{"window", nil, func(c *device.Capture) { intentWindow(c, 3) }, false},
		{"disappeared", nil, remove, true},
		{"nowBehind", nil, func(c *device.Capture) { c.Nodes[2].DrawingOrder = 1 }, true},
		{"sameSide", extra, func(c *device.Capture) { extra(c); c.Nodes[0].Children = []int{2, 3, 1} }, true},
		{"renumber", nil, func(c *device.Capture) {
			c.Nodes[1], c.Nodes[2] = c.Nodes[2], c.Nodes[1]
			c.Nodes[1].Index, c.Nodes[2].Index = 1, 2
			c.Nodes[0].Children = []int{1, 2}
		}, true},
		{"passiveSet", passive, func(c *device.Capture) { passive(c); pointLayerChild(c, 2, "second") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := pointFallbackDisplay()
			old, fresh := intentCapture(d, "scroll"), intentCapture(d, "scroll")
			if tc.before != nil {
				tc.before(&old)
			}
			if tc.after != nil {
				tc.after(&fresh)
			}
			obs := intentObservation(t, old)
			proj := &testProjector{builder: observation.NewBuilder()}
			p, err := resolveObservedPoint(obs, intentPoint())
			if err != nil {
				t.Fatal("original point", err)
			}
			err = (&Engine{}).provePointTarget(context.Background(), nil, proj, &fresh, obs, p, intentPoint())
			if tc.ok && err != nil {
				t.Errorf("point rejected: %v", err)
			}
			if !tc.ok {
				pointFallbackRequirePointChanged(t, err)
			}
			if tc.name == "passiveSet" {
				return
			}
			op := tapRefRequest("", publicNodeByRawIndex(obs.Projection, 2).Ref).Operation
			_, _, plan, err := staticTapRefCheck(obs, &op)
			if err != nil {
				t.Fatal("original ref", err)
			}
			frame, err := (&Engine{}).revalidateTapTargetFrame(context.Background(), nil, proj, obs, &fresh, plan)
			if (frame != nil) != tc.ok || (err == nil) != tc.ok {
				t.Errorf("ref %+v %v", frame, err)
			}
		})
	}
}

func TestActTapIntentLifecycle(t *testing.T) {
	for _, mode := range []string{"ref", "point"} {
		for _, outcome := range []string{"static", "changed", "retry", "stop", "deadline", "unknown"} {
			t.Run(mode+"/"+outcome, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h := newHarnessWithLogger(t, false, nil)
					good := intentStep("scroll", nil)
					bad := intentStep("scroll", func(c *device.Capture) { intentSibling(c, "new") })
					start, first, second := good, bad, bad
					switch outcome {
					case "static":
						start = intentStep("scroll", func(c *device.Capture) { c.Nodes[1].DrawingOrder = 1 })
					case "retry":
						second = good
					case "unknown":
						first = good
						h.engine.dev = &intentUnknownDevice{h.device}
					case "stop", "deadline":
						first = func(dev *fakeDevice, d device.Display) (device.Capture, error) {
							if outcome == "stop" {
								time.AfterFunc(10*time.Millisecond, func() {
									if _, err := h.engine.Stop(context.Background(), &protocol.ControlStopRequest{AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop"}); err != nil {
										t.Error(err)
									}
								})
							} else {
								h.engine.mu.Lock()
								h.engine.work.Deadline = time.Now().Add(10 * time.Millisecond)
								h.engine.mu.Unlock()
								time.AfterFunc(10*time.Millisecond, func() { h.engine.housekeeping(context.Background()) })
							}
							return bad(dev, d)
						}
					}
					h.device.scriptCaptures(start)
					id := h.startSession().Observation.ID
					h.device.scriptCaptures(first, second, good)
					req := intentRequest(t, h, id, mode == "point")
					count := h.device.captureCount()
					r := h.actWith(t, "Pintent", req)
					switch outcome {
					case "static":
						code := protocol.CodeNoSafePoint
						if mode == "point" {
							code = protocol.CodeAmbiguousPoint
						}
						requireNotExecuted(t, r, code)
						if observationStatus(h, id) != ObservationReady || h.device.captureCount() != count {
							t.Fatal("static claim")
						}
					case "retry":
						proposalRequireExecuted(t, r)
						if r.AutoRecovery == nil || r.AutoRecovery.Strategy != protocol.AutoRecoveryTransientRetry || r.AutoRecovery.Attempts != 2 {
							t.Fatalf("retry: %+v", r.AutoRecovery)
						}
					case "unknown":
						if r.Outcome != OutcomeUncertain {
							t.Fatalf("receipt: %+v", r)
						}
					case "stop", "deadline":
						requireNotExecuted(t, r, protocol.CodeStopped)
					case "changed":
						reason := targetChangedReasonScopeBlocked
						if mode == "point" {
							reason = targetChangedReasonPointChanged
						}
						proposalRequireTargetChanged(t, r, reason)
						if r.Observation == nil || observationStatus(h, id) == ObservationReady || h.device.captureCount() != count+2 {
							t.Fatal("delivery or claim")
						}
						newRef := proposalFindLabel(t, currentTree(t, h.engine).Root, "new").Ref
						requireDetailStringSlice(t, r.Error.Details, "blocking_refs", newRef)
					}
					if outcome == "retry" || outcome == "unknown" {
						h.actWith(t, "Pintent", req)
						proposalRequireTap(t, h, [2]int{300, 200})
					} else {
						proposalRequireNoDispatch(t, h)
					}
				})
			})
		}
	}
}

type intentUnknownDevice struct{ *fakeDevice }

func (d *intentUnknownDevice) Tap(ctx context.Context, display, x, y int) (device.DispatchReceipt, error) {
	d.fakeDevice.Tap(ctx, display, x, y)
	return device.DispatchUnknown, context.DeadlineExceeded
}

func TestActTapIntentReplacement(t *testing.T) {
	for _, history := range []string{"stable", "flipped", "new", "partiallyNew"} {
		t.Run(history, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarnessWithLogger(t, false, nil)
				frame := func(fresh bool) captureStep {
					return intentStep("scroll", func(c *device.Capture) {
						if fresh {
							c.Nodes[1].Bounds.Bottom = 240
							c.Nodes[1].DrawingOrder = 1
						}
						if fresh || history != "new" && history != "partiallyNew" {
							b := intentSibling(c, "bottom")
							b.DrawingOrder, b.Bounds.Top, b.Bounds.Bottom = 0, 240, 300
							if history == "partiallyNew" {
								b.Bounds.Right = 350
							}
							b.RawBounds = b.Bounds
							if fresh || history != "flipped" {
								c.Nodes[0].Children = []int{3, 2, 1}
							}
						}
					})
				}
				h.device.scriptCaptures(frame(false))
				id := h.startSession().Observation.ID
				obs := h.engine.observations[id]
				_, _, plan, err := staticTapRefCheck(obs, &intentRequest(t, h, id, false).Operation)
				if err != nil || plan.intent == nil || plan.y != 200 {
					t.Fatalf("original plan: %+v %v", plan, err)
				}
				h.device.scriptCaptures(frame(true), frame(true), frame(true))
				r := h.actWith(t, "Preplacement", intentRequest(t, h, id, false))
				switch history {
				case "stable":
					proposalRequireExecuted(t, r)
					proposalRequireTap(t, h, [2]int{300, 270})
				case "partiallyNew":
					proposalRequireExecuted(t, r)
					if len(h.device.taps) != 1 || h.device.taps[0][0] < 350 || h.device.taps[0][1] < 240 {
						t.Fatalf("replacement %v", h.device.taps)
					}
				default:
					proposalRequireTargetChanged(t, r, targetChangedReasonScopeBlocked)
					proposalRequireNoDispatch(t, h)
				}
			})
		})
	}
}

func TestActTapIntentBudgetAndTiers(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	pointLayerChild(&c, 2, "first")
	pointLayerChild(&c, 2, "second")
	obs := intentObservation(t, c)
	v, _ := collectTapPublicView(obs)
	topo, _ := ensureTapViewTopology(obs, v)
	l := newTouchLayers(v.capture, topo, v)
	for _, steps := range []int{maxActLineageSteps, maxActLineageSteps - 1} {
		w := intentWalk{view: v, steps: steps}
		if f := w.collect(l, 2, intentRect, false, nil); f != nil || w.err == nil || w.err.Code != protocol.CodeHierarchyFailed {
			t.Fatal("partial proof on exhausted budget")
		}
	}
	w := intentWalk{view: v}
	if w.step(maxActLineageDepth+1) || w.err == nil {
		t.Fatal("depth")
	}
	v.stopped = func() bool { return true }
	w = intentWalk{view: v}
	if w.collect(l, 2, intentRect, false, nil) != nil || w.err == nil || w.err.Code != protocol.CodeStopped {
		t.Fatal("revoked")
	}
	v.stopped = nil
	req := tapRefRequest("", v.byRaw[2].Ref).Operation
	_, _, plan, err := staticTapRefCheck(obs, &req)
	if err != nil || plan.intent == nil {
		t.Fatal("passive target", err)
	}
	input, _ := tapInputFromValidatedView(v, topo, v.byRaw[2])
	for _, tier := range []int{4, 5} {
		scope, _ := collectTapScope(input)
		if !scope.bindTouch(v, true) || scope.occlusionOK(tier, 300, 200) {
			t.Fatal("strict should see other button")
		}
		local := scope.recheckIntent(&intentWalk{view: v}, plan, tier)
		if local == nil || !local.occlusionOK(tier, 300, 200) || scope.occlusionOK(tier, 300, 200) {
			t.Fatalf("tier %d scope leak", tier)
		}
	}
}

func BenchmarkTapIntent(b *testing.B) {
	for _, name := range []string{"ref", "point", "deep", "dryRuns", "revalidate"} {
		b.Run(name, func(b *testing.B) {
			c := intentCapture(pointFallbackDisplay(), "scroll")
			if name == "deep" {
				for range 42 {
					n := c.Nodes[0]
					n.Index, n.Parent, n.Depth, n.Children = len(c.Nodes), c.Nodes[1].Parent, c.Nodes[1].Depth, []int{1}
					c.Nodes[n.Parent].Children[len(c.Nodes[n.Parent].Children)-1] = n.Index
					c.Nodes[1].Depth++
					c.Nodes[1].Parent = n.Index
					c.Nodes = append(c.Nodes, n)
				}
			}
			obs := intentObservation(b, c)
			n := publicNodeByRawIndex(obs.Projection, 2)
			req := tapRefRequest("", n.Ref).Operation
			_, _, p, err := staticTapRefCheck(obs, &req)
			if err != nil || p.intent == nil {
				b.Fatal("no intent", err)
			}
			proj := &testProjector{builder: observation.NewBuilder()}
			b.ReportAllocs()
			for b.Loop() {
				switch name {
				case "point":
					if q, err := resolveObservedPoint(obs, intentPoint()); err != nil || q.intent == nil {
						b.Fatal(err)
					}
				case "dryRuns":
					v, _ := collectTapPublicView(obs)
					for range maxCandidateDryRuns {
						if !tryPlanTapDirectBase(obs, v, n, protocol.ActionTap) {
							b.Fatal("dry run")
						}
					}
				case "revalidate":
					if _, err := (&Engine{}).revalidateTapTargetFrame(context.Background(), nil, proj, obs, &c, p); err != nil {
						b.Fatal(err)
					}
				default:
					if _, _, _, err := staticTapRefCheck(obs, &req); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

func TestActTapIntentResidualAndLimits(t *testing.T) {
	c := intentCapture(pointFallbackDisplay(), "button")
	for _, rect := range []device.Rect{
		{Left: 120, Top: 100, Right: 500, Bottom: 300},
		{Left: 100, Top: 116, Right: 120, Bottom: 300},
	} {
		b := intentSibling(&c, "strong")
		b.DrawingOrder, b.Bounds, b.RawBounds = 1, rect, rect
	}
	p, err := layerRefPlan(t, c, "tap", 2)
	if err != nil || p.intent == nil || !p.residual || p.x != 110 || p.y != 108 {
		t.Fatalf("residual %+v %v", p, err)
	}
	// One deeper scroll interceptor initially hides a shallower set of
	// passive hits inside T. Removing only that interceptor exposes 65 hits.
	c = intentCapture(pointFallbackDisplay(), "scroll")
	for i := 0; i <= maxPointHitSet; i++ {
		pointLayerChild(&c, 2, fmt.Sprint(i))
	}
	pointLayerChild(&c, 1, "wrapper")
	wrapper := len(c.Nodes) - 1
	pointLayerChild(&c, wrapper, "deep")
	b := &c.Nodes[len(c.Nodes)-1]
	b.Depth, b.Scrollable = 3, true
	if q, err := resolveObservedPoint(intentObservation(t, c), intentPoint()); err == nil || err.Code != protocol.CodeAmbiguousPoint || q.intent != nil {
		t.Fatalf("post-filter overflow: %+v %v", q, err)
	}
}
