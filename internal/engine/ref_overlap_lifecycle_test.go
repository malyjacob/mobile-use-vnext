package engine

import (
	"context"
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

func TestTapOverlapDispatch(t *testing.T) {
	for _, kind := range []string{"scroll", "long", "button"} {
		for _, mode := range []string{"equal", "missing", "bothMissing"} {
			for _, target := range []string{"ref", "point"} {
				if kind == "button" && target == "point" {
					continue
				}
				runWithVirtualTime(t, kind+"/"+mode+"/"+target, func(t *testing.T) {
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

func intentWindow(c *device.Capture, layer int) {
	c.WindowListKnown = true
	c.Windows = []device.WindowFact{{ID: 7, Layer: 2, SingleRect: true, Touchable: c.Display.Bounds()}, {ID: 8, Layer: layer, Bounds: intentRect}}
}

func TestTapOverlapLifecycle(t *testing.T) {
	for _, mode := range []string{"ref"} {
		for _, outcome := range []string{"static", "changed", "retry", "stop", "deadline", "unknown"} {
			t.Run(mode+"/"+outcome, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h := newHarnessWithLogger(t, false, nil)
					good := intentStep("scroll", nil)
					bad := intentStep("scroll", func(c *device.Capture) { intentSibling(c, "new") })
					start, first, second := good, bad, bad
					switch outcome {
					case "static":
						start = intentStep("scroll", func(c *device.Capture) { c.Nodes[1].Enabled = false })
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
