package engine

import (
	"context"
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func trajectoryWindow(c *device.Capture, id int) {
	c.WindowListKnown = true
	c.Windows = []device.WindowFact{{ID: id, SingleRect: true, Touchable: c.Display.Bounds()}}
}

func TestScrollTrajectoryWindowBinding(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	for _, mode := range []string{"explicit", "point", "lift", "delegate"} {
		for _, missing := range []bool{false, true} {
			var c device.Capture
			target := 1
			if mode == "delegate" {
				c = trajectoryFixture(d, d.Bounds(), scrollOverlayTestList(1, d.Bounds()))
				c.Nodes[1].ClassName = "android.widget.HorizontalScrollView"
				target = 2
			} else {
				c = trajectoryFixture(d, d.Bounds(), scrollOverlayTestButton(1, scrollOverlayTestRect(0, 200, 200, 500), "item"))
			}
			trajectoryWindow(&c, 7)
			c.Nodes[target].WindowID = 8
			if missing {
				c.Nodes[target].HasWindowID = false
			}
			obs, v := trajectoryView(t, c)
			op := trajectoryOp(t, obs, 1, "page")
			switch mode {
			case "point":
				op.Container = &protocol.Target{X: 100, Y: 250}
			case "lift":
				op.Container.Ref = v.byRaw[2].Ref
			}
			if p, e := resolveScrollPlan(obs, op); p != nil || e == nil || e.Code != protocol.CodeHierarchyFailed {
				t.Fatalf("%s missing=%t: %+v %+v", mode, missing, p, e)
			}
		}
	}
	// Filter before reducing the tree. The lower-window child must not displace
	// an ancestor in the selected window, even if it is innermost geometrically.
	for _, missing := range []bool{true, false} {
		c := trajectoryFixture(d, d.Bounds(), horizontalChild(1, scrollOverlayTestRect(0, 200, 1080, 500)))
		trajectoryWindow(&c, 7)
		c.Windows = append(c.Windows, device.WindowFact{ID: 8, Layer: -1, SingleRect: true, Touchable: d.Bounds()})
		c.Nodes[2].WindowID = 8
		c.Nodes[2].HasWindowID = !missing
		obs := intentObservation(t, c)
		op := &protocol.Operation{Type: "scroll", Direction: "down", Container: &protocol.Target{X: 500, Y: 300}}
		p, e := resolveScrollPlan(obs, op)
		if e != nil || p == nil || p.containerIndex != 1 || p.mode != scrollModePointInnermost {
			t.Fatalf("lower owner survived filtering: %+v %v", p, e)
		}
	}
}

func TestScrollTrajectoryCutoffs(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	r := scrollOverlayTestRect
	// An explicitly disabled sibling is hard even when exactly coextensive.
	cover := func(b device.Rect) rawNodeSpec {
		n := scrollOverlayTestButton(0, b, "seal")
		n.Disabled = true
		return n
	}
	inner := r(0, 200, 1080, 1400)
	for _, entry := range []string{"axis", "lift", "point"} {
		n := horizontalChild(2, r(0, 400, 1080, 600))
		if entry == "lift" {
			n = scrollOverlayTestButton(2, n.Bounds, "lift")
		}
		// The mask belongs to the inner y ancestor. Keep the x child above the
		// blocker for the separate axis-fallback and point checks.
		c := trajectoryFixture(d, d.Bounds(), scrollOverlayTestList(1, inner), n, cover(inner))
		if entry != "lift" {
			// Extend the x child beyond the covered ancestor.
			c = trajectoryFixture(d, d.Bounds(), scrollOverlayTestList(1, r(200, 200, 880, 1400)), n, cover(r(200, 200, 880, 1400)))
		}
		obs, v := trajectoryView(t, c)
		op := &protocol.Operation{Type: "scroll", Direction: "down", Container: &protocol.Target{UseRef: true, Ref: v.byRaw[3].Ref}}
		if entry == "point" {
			op.Container = &protocol.Target{X: 500, Y: 500}
		}
		p, e := resolveScrollPlan(obs, op)
		if p != nil || e == nil || e.Details["scope_ref"] != v.byRaw[2].Ref || e.Details["reason"] != staticReasonTrajectoryBlocked || e.Details["candidates"] != nil {
			t.Fatalf("escaped %s branch: %+v %+v", entry, p, e)
		}
	}
	for _, both := range []bool{false, true} {
		left, right := r(100, 300, 700, 700), r(300, 300, 1000, 700)
		nodes := []rawNodeSpec{horizontalChild(1, left), horizontalChild(1, right), cover(left)}
		if both {
			nodes = append(nodes, cover(right))
		}
		obs, v := trajectoryView(t, trajectoryFixture(d, d.Bounds(), nodes...))
		op := &protocol.Operation{Type: "scroll", Direction: "down", Container: &protocol.Target{X: 500, Y: 500}}
		p, e := resolveScrollPlan(obs, op)
		if p != nil || e == nil || e.Details["reason"] != staticReasonTrajectoryBlocked || both && (e.Details["scope"] != "point" || e.Details["scope_ref"] != nil) || !both && (e.Details["scope"] != "target" || e.Details["scope_ref"] != v.byRaw[2].Ref) {
			t.Fatalf("cutoff both=%t: %+v %v", both, p, e)
		}
	}
}

func TestScrollTrajectoryRevalidation(t *testing.T) {
	for _, name := range []string{"unknown_compatible", "lost_list", "wrong_id", "no_id", "window_changed", "l2_refresh", "l2_new_cover", "risk_changed", "risk_restored"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, rec := newRevalHarness(t)
				page := func(d device.Display, attempt int) device.Capture {
					c := trajectoryFixture(d, d.Bounds())
					switch name {
					case "risk_changed", "risk_restored":
						c = riskLayout(attempt == 1 || attempt > 1 && name == "risk_changed", false)
						c.Display = d
						return c
					case "l2_refresh", "l2_new_cover":
						r := scrollOverlayTestRect
						y := 1200
						if attempt > 0 {
							y = 1020
						}
						children := []rawNodeSpec{horizontalChild(1, r(0, 0, 1080, y)), horizontalChild(1, r(0, y, 1080, 2400))}
						if name == "l2_new_cover" && attempt > 0 {
							children = append(children, scrollOverlayTestButton(0, d.Bounds(), "new"))
						}
						return trajectoryFixture(d, d.Bounds(), children...)
					case "unknown_compatible":
						return c
					}
					trajectoryWindow(&c, 7)
					if attempt > 0 {
						switch name {
						case "lost_list":
							c.WindowListKnown = false
							c.Windows = nil
						case "wrong_id":
							trajectoryWindow(&c, 8)
						case "no_id":
							c.Nodes[1].HasWindowID = false
						case "window_changed":
							trajectoryWindow(&c, 8)
							c.Nodes[1].WindowID = 8
						}
					}
					return c
				}
				h.device.scriptCaptures(func(_ *fakeDevice, d device.Display) (device.Capture, error) { return page(d, 0), nil })
				start := h.startSession()
				target := mustFindFirstNodeWithAction(t, currentTree(t, h.engine).Root, protocol.ActionSwipe)
				ref := target.Ref
				var riskRef string
				if name == "risk_restored" {
					riskRef = mustFindFirstNodeWithAction(t, target.Children[0], protocol.ActionSwipe).Ref
				}
				reads := 0
				rec.onCapture = func(_ context.Context, d device.Display) (device.Capture, error, bool) {
					if len(rec.recordedSwipes()) == 0 {
						reads++
					}
					return page(d, reads), nil, true
				}
				op := staticScrollOperation(ref, "down")
				result := h.actP(t, "Ptraj", start.Observation.ID, op)
				wantReads, wantDispatch := 1, 0
				switch name {
				case "lost_list", "wrong_id", "no_id":
					requireNotExecuted(t, result, protocol.CodeHierarchyFailed)
				case "window_changed", "l2_new_cover", "risk_changed":
					wantReads = 2
					reason := targetChangedReasonTrajectoryBlocked
					if name == "window_changed" {
						reason = targetChangedReasonPointChanged
					}
					requireActRejectionDetails(t, result, "scroll", ref, reason)
					requireRecoveryAttempts(t, result, protocol.AutoRecoveryTransientRetry)
					if len(result.Warnings) > 0 {
						t.Fatalf("warning escaped rejected act: %+v", result.Warnings)
					}
					if name != "window_changed" && (result.Observation == nil || result.Observation.ID == start.Observation.ID || result.Error.Details["blocking_refs"] == nil) {
						t.Fatalf("no fresh diagnostics: details=%+v observation=%+v", result.Error.Details, result.Observation)
					}
				default:
					wantDispatch = 1
					issue42RequireExecutedScroll(t, result)
					if name == "risk_restored" {
						wantReads = 2
						if !reflect.DeepEqual(result.Warnings, []protocol.WarningView{{Code: "overlapped_trajectory", Refs: []string{riskRef}}}) {
							t.Fatalf("wrong static risk: %+v", result.Warnings)
						}
					} else if len(result.Warnings) != 0 {
						t.Fatalf("unexpected warnings: %v", result.Warnings)
					}
				}
				status, e := h.engine.Status("agent", "Ptraj")
				if e != nil {
					t.Fatal(e)
				}
				duplicate := h.actP(t, "Ptraj", start.Observation.ID, op)
				for _, replay := range []*protocol.Result{status, duplicate} {
					if replay.Outcome != result.Outcome || !reflect.DeepEqual(result.Warnings, replay.Warnings) || replay.Observation != nil || replay.Error != nil && replay.Error.Details["blocking_refs"] != nil {
						t.Fatalf("unexpected replay: %+v", replay)
					}
				}
				if reads != wantReads || len(rec.recordedSwipes()) != wantDispatch {
					t.Fatalf("captures=%d dispatches=%d, want %d/%d", reads, len(rec.recordedSwipes()), wantReads, wantDispatch)
				}
			})
		})
	}
}
