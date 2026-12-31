package engine

import (
	"context"
	"errors"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
	"testing/synctest"
	"time"
)

type uncertainDevice struct {
	Device
	receipt device.DispatchReceipt
	calls   int
}

func (u *uncertainDevice) fail() (device.DispatchReceipt, error) {
	u.calls++
	return u.receipt, errors.New("adapter failed")
}
func (u *uncertainDevice) Key(context.Context, int, string, []string) (device.DispatchReceipt, error) {
	return u.fail()
}
func (u *uncertainDevice) LongPress(context.Context, int, int, int) (device.DispatchReceipt, error) {
	return u.fail()
}
func (u *uncertainDevice) Tap(context.Context, int, int, int) (device.DispatchReceipt, error) {
	return u.fail()
}

func TestActUncertainDelivery(t *testing.T) {
	for _, kind := range []string{"tap", "long_press", "key", "swipe", "pinch", "double_tap", "terminated"} {
		t.Run(kind, func(t *testing.T) {
			h := newTapScopeHarness(t)
			dev := &uncertainDevice{Device: h.engine.dev, receipt: device.DispatchUnknown}
			h.engine.dev = dev
			if kind == "long_press" {
				h.device.scriptCaptures(tapCardStep())
			}
			gesture := kind == "pinch" || kind == "double_tap"
			if gesture {
				h.device.scriptCaptures(gesturePageStep(gesturePage{}))
			}
			start := h.startSession()
			id := start.Observation.ID
			req := tapRequest(id)
			switch kind {
			case "long_press":
				req = longPressRefRequest(id, tapCardNode(t, h).Ref)
			case "terminated":
				dev.receipt = device.DispatchTerminated
			case "key":
				req = &protocol.ActRequest{Reference: id, Operation: protocol.Operation{Type: "key", Key: "BACK"}, Image: true}
			case "swipe":
				unknown := device.DispatchUnknown
				h.device.swipeReceipt = &unknown
				req = &protocol.ActRequest{Reference: id, Operation: protocol.Operation{Type: "swipe", From: &protocol.Point{X: 500, Y: 150}, To: &protocol.Point{X: 500, Y: 1000}}}
			case "pinch", "double_tap":
				h.armGestureTasks()
				unknown := device.GestureReceiptUnknown
				h.device.gestureReceipt = &unknown
				h.device.scriptCaptures(gesturePageStep(gesturePage{}))
				op := protocol.Operation{Type: kind, Target: &protocol.Target{X: 540, Y: 1200}}
				if kind == "pinch" {
					op.Direction = "expand"
					op.Amount = "small"
				}
				req = &protocol.ActRequest{Reference: id, Operation: op}
			}
			r := h.actWith(t, "Puncertain", req)
			if r.Outcome != OutcomeUncertain || !deliveredReadyObservation(r.Observation) || r.Observation.ID == id || r.Error == nil || r.Error.Code != protocol.CodeActionUnknown {
				t.Fatalf("outcome=%s err=%v recovery=%v", r.Outcome, r.Error, r.Recovery)
			}
			requireRecoveryAction(t, r, protocol.RecoveryActionCheck, msgActVerifyEffect)
			if req.Image && r.Observation.Image == nil {
				t.Fatal("missing image projection")
			}
			risk := len(r.Warnings) > 0 && r.Warnings[len(r.Warnings)-1].Code == protocol.WarningActionCompletionUnknown
			if risk != (kind != "terminated") {
				t.Fatalf("warnings=%v", r.Warnings)
			}
			before := h.device.captureCount()
			status, err := h.engine.Status("agent", "Puncertain")
			if err != nil {
				t.Fatal(err)
			}
			for _, view := range []*protocol.Result{status, h.actWith(t, "Puncertain", req)} {
				if view.Observation != nil || len(view.Warnings) != len(r.Warnings) {
					t.Fatal("bad replay")
				}
				requireRecoveryAction(t, view, protocol.RecoveryActionCheck, msgActVerifyEffect)
			}
			if before != h.device.captureCount() || (!gesture && kind != "swipe" && dev.calls != 1) {
				t.Fatal("replayed action or capture")
			}
			h.engine.mu.Lock()
			defer h.engine.mu.Unlock()
			if h.engine.current.ID != r.Observation.ID || h.engine.current.Status != ObservationReady {
				t.Fatal("no ready O")
			}
			if old := h.engine.observations[id]; old != nil && old.Status != ObservationRetired {
				t.Fatal("old O retained authority")
			}
		})
	}
}

func TestActUncertainWindow(t *testing.T) {
	p := completionPolicy()
	if err := p.validate(); err != nil || completionWindow >= p.MaxBudget || completionGap <= 0 || completionAttempts != 13 {
		t.Fatalf("invalid policy: %v", err)
	}
	a, b := &sampleFrame{}, &sampleFrame{}
	b.digest.tree[0] = 1
	for _, tc := range []struct {
		frames []*sampleFrame
		stable bool
	}{
		{[]*sampleFrame{a, a, a}, false}, {[]*sampleFrame{a, a, a, a, a}, true},
		{[]*sampleFrame{a, nil, b, b, b}, true}, {[]*sampleFrame{a, a, a, b, b}, false},
		{[]*sampleFrame{a, a, a, a, a, b}, false}, {[]*sampleFrame{a, nil, nil, nil, nil}, false},
	} {
		c := completionSamples{}
		r := &settleRun{started: time.Now()}
		for i, f := range tc.frames {
			c.accept(r, f, r.started.Add(time.Duration(i)*completionGap))
		}
		if r.stable != tc.stable {
			t.Fatalf("stable=%v", r.stable)
		}
		if r.samples == 1 && (r.frame != a || qualityOf(p, r).State != protocol.QualityUnknown) {
			t.Fatal("lost early candidate")
		}
	}
}

func TestActUncertainSampling(t *testing.T) {
	for _, mode := range []string{"early", "changed", "unreadable", "stop", "moving", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newTapScopeHarness(t)
				e := h.engine
				e.cfg.CaptureMaxAge = time.Minute
				start := h.startSession()
				dispatched := false
				samples := 0
				var first time.Time
				e.dev = &hookedDevice{Device: h.device, tap: func(context.Context, int, int, int) error { dispatched = true; return errors.New("unknown") }, capture: func(ctx context.Context, display device.Display) (device.Capture, error) {
					if !dispatched {
						return h.device.Capture(ctx, display)
					}
					samples++
					if samples == 1 {
						first = time.Now()
					}
					if mode == "stop" {
						stopNow(t, h)
						return device.Capture{}, ctx.Err()
					}
					if mode == "deadline" {
						e.mu.Lock()
						e.work.Deadline = time.Now()
						e.freezeWorkLocked(e.work)
						e.mu.Unlock()
						return device.Capture{}, ctx.Err()
					}
					if mode == "unreadable" || mode == "early" && samples > 1 || mode == "changed" && samples == 2 {
						return device.Capture{}, errors.New("read")
					}
					cap, err := h.device.Capture(ctx, display)
					if mode == "moving" || mode == "changed" && samples >= 3 {
						n := samples
						if mode == "changed" {
							n = 3
						}
						cap.Nodes[0].Text = string(rune('A' + n))
					}
					return cap, err
				}}
				r := h.actWith(t, "Plate", tapRequest(start.Observation.ID))
				if r.Outcome != OutcomeUncertain || len(r.Warnings) == 0 {
					t.Fatalf("outcome=%s", r.Outcome)
				}
				if mode == "stop" || mode == "deadline" || mode == "unreadable" {
					if r.Observation != nil || e.nextObservation != 1 {
						t.Fatal("published after failure")
					}
					if mode == "stop" {
						requireRecoveryEqual(t, r, protocol.RecoveryStop(""))
					} else {
						requireRecoveryCall(t, r, protocol.RecoveryCallObserve(start.OperationID), msgActVerifyEffect)
						if r.Error.Code != protocol.CodeActionUnknown {
							t.Fatal(r.Error.Code)
						}
					}
					return
				}
				if r.Observation == nil || time.Since(first) < completionWindow {
					t.Fatal("premature or missing delivery")
				}
				q := r.Observation.Quality
				switch mode {
				case "early":
					if samples != 13 || q.State != "unknown" || q.Samples != 1 || !e.current.CapturedAt.Equal(first) {
						t.Fatalf("early %d %+v", samples, q)
					}
				case "changed":
					if samples != 5 || q.Samples != 4 || q.State != "stable" {
						t.Fatalf("changed %d %+v", samples, q)
					}
				case "moving":
					if samples != 13 || q.State != "unstable" || q.Samples != 13 {
						t.Fatalf("moving %d %+v", samples, q)
					}
				}
			})
		})
	}
}
