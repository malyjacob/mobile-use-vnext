package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func swipeWindowStep(count int, window string) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		nodes := []device.RawNode{revalRoot(d.ID)}
		for i := 1; i <= count; i++ {
			n := proposalClickableNode(i, 0, 1, d, d.Bounds(), "android.widget.Button", "item")
			nodes[0].Children = append(nodes[0].Children, i)
			nodes = append(nodes, n)
		}
		c := revalCapture(d, nodes...)
		c.WindowListKnown = window != "unknown"
		c.Windows = nil
		if window != "none" && c.WindowListKnown {
			w := device.WindowFact{ID: 7, Layer: 1, Bounds: d.Bounds()}
			c.Windows = []device.WindowFact{w}
			switch window {
			case "other":
				c.Windows[0].ID = 8
			case "tie":
				w.ID = 8
				c.Windows = append(c.Windows, w)
			case "topology":
				c.Nodes[0].Parent = 0
			case "label":
				c.Nodes[1].Text = "new label"
			case "malformed":
				c.WindowListMalformed = true
			case "overflow":
				c.WindowListOverflow = true
			case "invalid":
				c.Windows[0].ID = -1
			case "foreground":
				c.Foreground = revalForeground("com.other", 77)
			case "rotation":
				c.Display.Rotation = 1
			case "duplicate":
				c.Windows = append(c.Windows, w)
			case "away":
				c.Windows[0].Touchable = device.Rect{Left: 1, Top: 800, Right: 900, Bottom: 1100}
			}
		}
		return c
	})
}

func TestActSwipeWindow(t *testing.T) {
	const changed = protocol.CodeTargetChanged
	const unavailable = protocol.CodeHierarchyFailed
	for _, tc := range []struct {
		name           string
		before, after  int
		old, new, code string
	}{
		{"blank_to_one", 0, 1, "same", "same", ""},
		{"one_to_blank", 1, 0, "same", "same", ""},
		{"dense", 1, 65, "same", "same", ""},
		{"sparse", 65, 1, "same", "same", ""},
		{"blank_switch", 0, 0, "same", "other", changed},
		{"switch", 1, 1, "same", "other", changed},
		{"limit_switch", 64, 64, "same", "other", changed},
		{"overflow_switch", 65, 65, "same", "other", changed},
		{"appears", 1, 1, "none", "same", changed},
		{"disappears", 1, 1, "same", "away", changed},
		{"absent", 1, 1, "none", "none", ""},
		{"competition", 65, 65, "same", "tie", changed},
		{"static_competition", 1, 1, "tie", "same", protocol.CodeAmbiguousPoint},
		{"lost", 1, 1, "same", "unknown", unavailable},
		{"unknown", 1, 1, "unknown", "unknown", ""},
		{"learned", 1, 1, "unknown", "same", ""},
		{"new_competition", 1, 1, "unknown", "tie", changed},
		{"topology", 65, 1, "same", "topology", unavailable},
		{"label", 1, 1, "same", "label", ""},
		{"malformed", 1, 1, "same", "malformed", unavailable},
		{"invalid", 1, 1, "same", "invalid", unavailable},
		{"overflow", 1, 1, "same", "overflow", unavailable},
		{"foreground", 1, 1, "same", "foreground", protocol.CodeForegroundChanged},
		{"rotation", 1, 1, "same", "rotation", protocol.CodeStaleScreen},
		{"duplicate", 1, 1, "same", "duplicate", unavailable},
		{"recovered", 1, 1, "same", "other", ""},
	} {
		runWithVirtualTime(t, tc.name, func(t *testing.T) {
			h := newTapScopeHarness(t)
			h.device.scriptCaptures(swipeWindowStep(tc.before, tc.old))
			id := h.startSession().Observation.ID
			fresh := swipeWindowStep(tc.after, tc.new)
			second := fresh
			wantReads := 1
			if tc.name == "recovered" {
				second = swipeWindowStep(tc.after, "same")
				wantReads = 2
			}
			reads := 0
			counted := func(step captureStep) captureStep {
				return func(f *fakeDevice, d device.Display) (device.Capture, error) {
					if len(f.swipes) == 0 {
						reads++
					}
					return step(f, d)
				}
			}
			h.device.scriptCaptures(counted(fresh), counted(second))
			r := h.actP(t, "", id, protocol.Operation{Type: "swipe", From: &protocol.Point{X: 500, Y: 300}, To: &protocol.Point{X: 500, Y: 1000}, DurationMS: 317})
			if r.AutoRecovery != nil {
				t.Fatal("swipe exposed auto_recovery")
			}
			if len(r.Warnings) != 0 {
				t.Fatalf("warnings %+v", r.Warnings)
			}
			if tc.code == "" {
				proposalRequireExecuted(t, r)
				proposalRequireSwipe(t, h, swipeCall{displayID: 12, x1: 500, y1: 300, x2: 500, y2: 1000, durationMS: 317})
				if reads != wantReads {
					t.Fatalf("pre-dispatch captures %d, want %d", reads, wantReads)
				}
				return
			}
			requireNotExecuted(t, r, tc.code)
			proposalRequireNoDispatch(t, h)
			if tc.code == protocol.CodeAmbiguousPoint {
				requireReadyObservation(t, h, id)
				if reads != 0 {
					t.Fatal("static refusal captured")
				}
			} else if observationStatus(h, id) != ObservationRetired {
				t.Fatal("claimed observation not retired")
			}
			if tc.code == changed {
				proposalRequireTargetChanged(t, r, "point_changed")
				if reads != 2 || len(r.Error.Details) != 1 {
					t.Fatalf("reads=%d details=%v", reads, r.Error.Details)
				}
			}
		})
	}
}

func TestActSwipeWindowSettle(t *testing.T) {
	for _, tc := range []struct {
		name           string
		count          int
		diagonal, want bool
	}{
		{"single", 1, false, true}, {"set", 2, false, true}, {"empty", 0, false, false}, {"overflow", 65, false, false}, {"diagonal", 1, true, false},
	} {
		runWithVirtualTime(t, tc.name, func(t *testing.T) {
			h := newTapScopeHarness(t)
			viewport := proposalCaptureStep(func(d device.Display) device.Capture {
				root := revalRoot(d.ID, 1)
				scroll := proposalNode(1, 0, 1, d, d.Bounds(), "android.widget.ScrollView", "")
				scroll.HasScrollable, scroll.Scrollable = true, true
				nodes := []device.RawNode{root, scroll}
				for i := 2; i < tc.count+2; i++ {
					child := proposalNode(i, 1, 2, d, d.Bounds(), "android.widget.TextView", "label")
					nodes[1].Children = append(nodes[1].Children, i)
					nodes = append(nodes, child)
				}
				return revalCapture(d, nodes...)
			})
			start := viewport
			if tc.count == 0 {
				start = swipeWindowStep(0, "unknown")
			}
			h.device.scriptCaptures(start)
			id := h.startSession().Observation.ID
			var seen, clue bool
			h.device.scriptCaptures(viewport, func(f *fakeDevice, d device.Display) (device.Capture, error) {
				if len(f.swipes) > 0 {
					h.engine.mu.Lock()
					seen = h.engine.work != nil
					clue = seen && h.engine.work.GestureSettle != nil
					h.engine.mu.Unlock()
				}
				return viewport(f, d)
			})
			x := 500
			if tc.diagonal {
				x++
			}
			result := h.actP(t, "", id, protocol.Operation{Type: "swipe", From: &protocol.Point{X: 500, Y: 300}, To: &protocol.Point{X: x, Y: 1000}})
			proposalRequireExecuted(t, result)
			if !seen || clue != tc.want {
				t.Fatalf("post-capture seen=%v clue=%v want=%v", seen, clue, tc.want)
			}
		})
	}
}

func TestActSwipeWindowInterruptedRetry(t *testing.T) {
	for _, mode := range []string{"stop", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarnessWithLogger(t, false, nil)
				h.device.scriptCaptures(swipeWindowStep(1, "same"))
				id := h.startSession().Observation.ID
				reads := 0
				h.device.scriptCaptures(func(f *fakeDevice, d device.Display) (device.Capture, error) {
					reads++
					const delay = 10 * time.Millisecond
					if mode == "stop" {
						time.AfterFunc(delay, func() {
							if _, err := h.engine.Stop(context.Background(), &protocol.ControlStopRequest{AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop"}); err != nil {
								t.Errorf("stop: %v", err)
							}
						})
					} else {
						h.engine.mu.Lock()
						h.engine.work.Deadline = time.Now().Add(delay)
						h.engine.mu.Unlock()
						time.AfterFunc(delay, func() { h.engine.housekeeping(context.Background()) })
					}
					return swipeWindowStep(1, "other")(f, d)
				})
				r := h.actP(t, "", id, protocol.Operation{Type: "swipe", From: &protocol.Point{X: 500, Y: 300}, To: &protocol.Point{X: 500, Y: 1000}})
				requireNotExecuted(t, r, protocol.CodeStopped)
				proposalRequireNoDispatch(t, h)
				if reads != 1 {
					t.Fatalf("captures %d, want 1", reads)
				}
			})
		})
	}
}
