package engine

import (
	"context"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Create the boundary after timely completion and before the post observation.
// The remaining gates (including publication and result projection) are real.
func actWaitBoundary(t *testing.T, h *harness, ref string) (*workState, *operationState, *sessionState) {
	t.Helper()
	e := h.engine
	op, _, err := e.registerOperation("Pstage", "agent", "act")
	if err != nil {
		t.Fatal(err)
	}
	e.setOperationReference(op, referenceKind(ref))
	e.setOperationSettleAction(op, settleActionAct, true)
	w, err := e.acquireWork(op, WorkAct)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.releaseWork(w) })
	s := e.sessionForWork(w)
	e.mu.Lock()
	err = e.claimObservationLocked(op, "agent", w, e.current, e.session, time.Now())
	e.mu.Unlock()
	if err != nil || !e.confirmDispatch(w) {
		t.Fatalf("claim: %v", err)
	}
	return w, op, s
}

func TestActWaitStageBudget(t *testing.T) {
	for _, late := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			h, _, _, ref := newWatchHarness(t)
			e := h.engine
			w, op, s := actWaitBoundary(t, h, ref)
			old := w.Ctx
			if w.Deadline.Sub(w.Start) != 50*time.Second {
				t.Fatalf("action got %s", w.Deadline.Sub(w.Start))
			}
			if late {
				time.Sleep(50 * time.Second)
			}
			opts := &protocol.ActWaitOptions{TimeoutSeconds: new(40)}
			s = e.enterActWait(w, op, s, opts)
			if late {
				if s != nil || w.Ctx != old {
					t.Fatal("revived work")
				}
				return
			}
			end, _ := w.Ctx.Deadline()
			if s == nil || !end.Equal(w.Deadline) || end.Sub(w.SettleAnchor) != 80200*time.Millisecond {
				t.Fatal("wrong stage budget")
			}
			// Wait for the old timer callback, not another timer on the same tick.
			<-old.Done()
			if old.Err() != context.DeadlineExceeded || w.Ctx.Err() != nil || e.workRevoked(w) || e.beginUIDispatch(w, "tap") == nil {
				t.Fatal("old stage leaked or dispatch reopened")
			}
			e.releaseWork(w)
			if w.Ctx.Err() != context.Canceled || w.actRoot.Err() != context.Canceled {
				t.Fatal("root retained")
			}
		})
	}
}

func TestActWaitPublicationBeforeTerminal(t *testing.T) {
	for _, tc := range []struct {
		name        string
		clock, stop bool
	}{
		{"handler", false, false}, {"clock", true, false}, {"revoked", false, true}, {"detached", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, _, ref := newWatchHarness(t)
				e := h.engine
				w, op, s := actWaitBoundary(t, h, ref)
				req := waitKey(ref, &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "OK"}})
				s = e.enterActWait(w, op, s, req.WaitFor)
				matcher, _ := observation.CompileQuery(req.WaitFor.Target, nil)
				public, _, wait, err := e.captureActWait(w, s, e.current, req, matcher)
				if err != nil || public == nil || wait == nil || wait.ObservationID != public.ID {
					t.Fatalf("capture %v %+v", err, wait)
				}
				if r, _ := e.Status("agent", op.ID); r.Wait != nil {
					t.Fatal("running P exposed wait")
				}
				phase := "work_deadline"
				var wantRec *protocol.Recovery = protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(e.session.Origin), msgActCheckCurrentNoRepeat)
				if tc.stop {
					phase = "executed_revoked"
					wantRec = nil
					if _, err := e.End("agent", "Pend", ref); err != nil {
						t.Fatal(err)
					}
				} else {
					time.Sleep(time.Until(w.Deadline))
				}
				if tc.clock {
					e.mu.Lock()
					e.detachWorkLocked(w)
					e.mu.Unlock()
				}
				r := e.commitActWatchTerminal(w, op, &protocol.Result{Outcome: OutcomeExecuted, Observation: public, Wait: wait}, "finished", nil)
				if r.Outcome != OutcomeExecuted || op.Phase != phase || r.Observation != nil || r.Image != nil || r.Error != nil ||
					!reflect.DeepEqual(r.Recovery, wantRec) ||
					!reflect.DeepEqual(r.Wait, wait) {
					t.Fatalf("phase=%s r=%+v recovery=%+v want=%+v wait=%+v", op.Phase, r, r.Recovery, wantRec, r.Wait)
				}
				e.releaseWork(w)
				if !tc.stop {
					status, err := e.Status("agent", wait.ObservationID)
					if err != nil || status.ObservationState == ObservationReady {
						t.Fatalf("undelivered O retains input: %v %s", err, status.ObservationState)
					}
					bad := h.actWith(t, "Plate", waitKey(wait.ObservationID, nil))
					if bad.Outcome != OutcomeNotExecuted || len(h.device.keys) != 0 {
						t.Fatal("undelivered O dispatched input")
					}
				}
				dup := h.actWith(t, op.ID, req)
				if dup.Observation != nil || !reflect.DeepEqual(dup.Wait, wait) {
					t.Fatalf("duplicate=%+v", dup)
				}
			})
		})
	}
}

func TestActWaitEndBeforePublication(t *testing.T) {
	for _, stage := range []string{"delay", "poll", "image"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, dev, _, ref := newWatchHarness(t)
				e := h.engine
				req := waitKey(ref, &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "later"}})
				entered := make(chan struct{})
				resume := make(chan struct{})
				if stage == "image" {
					req.WaitFor.Target.Text = "OK"
					req.Image = true
					e.imaging = &fakeImageEncoder{data: []byte("jpeg")}
					dev.read = func(ctx context.Context, _ int) (device.ImageSource, error) {
						close(entered)
						<-resume
						return device.ImageSource{CapturedAt: time.Now()}, nil
					}
				}
				out := make(chan *protocol.Result, 1)
				go func() { r, _ := e.Act(t.Context(), "agent", "Pstop", req); out <- r }()
				if stage == "image" {
					<-entered
				} else {
					synctest.Wait()
					if stage == "poll" {
						time.Sleep(300 * time.Millisecond)
					}
				}
				if e.work == nil || !e.work.actReadOnly {
					t.Fatal("post stage did not start")
				}
				if _, err := e.End("agent", "Pend", ref); err != nil {
					t.Fatal(err)
				}
				close(resume)
				r := <-out
				if r == nil || r.Outcome != OutcomeExecuted || r.Wait != nil || r.Observation != nil || r.Session == nil || r.Session.State != SessionEnded || len(h.device.keys) != 1 {
					t.Fatalf("revoked result=%+v", r)
				}
			})
		})
	}
}

func TestActWaitScrollSingleFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		page := scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000}))
		h.device.scriptCaptures(page)
		start := h.startSession()
		req := &protocol.ActRequest{Reference: start.Observation.ID, Operation: protocol.Operation{Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: scrollContainerRef(t, h)}, Direction: protocol.ScrollDirectionDown},
			WaitFor: &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "missing"}, Until: "absent"}}
		at := time.Now()
		r := h.actWith(t, "Pscroll", req)
		requireEffect(t, r, protocol.EffectUnknown)
		if r.Wait == nil || r.Wait.Trigger != "absent" || r.Observation.Quality.Samples != 1 || time.Since(at) != 500*time.Millisecond {
			t.Fatalf("wait=%+v duration=%s", r.Wait, time.Since(at))
		}
	})
}

func TestActWaitTextStages(t *testing.T) {
	for _, step := range []string{"warning", "submit", "partial", "focus"} {
		t.Run(step, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if step == "focus" {
					setFocusPollDelays(t, time.Millisecond, time.Millisecond)
					h, _, id, _ := newTwoTierHarness(t, twoTierPage(true, false, false, "old"))
					h.device.scriptCaptures(twoTierPage(true, false, false, "old"))
					req := coordinateTextRequest(id, 500, 350, "hello")
					req.WaitFor = &protocol.ActWaitOptions{}
					r := h.actWith(t, "Pfocus", req)
					if r.Outcome != OutcomeUncertain || r.Wait != nil || r.Error == nil || r.Error.Code != protocol.CodeTextTargetUnknown {
						t.Fatalf("focus=%+v", r)
					}
					return
				}
				h, dev, id, ref := newTextVerifyHarness(t)
				req := textFlowRequest(id, ref, "new", new(step != "warning"))
				dev.getSteps = []textGetStep{textVerifyRead("new"), textVerifyRead("new")}
				if step == "warning" {
					req = textFlowRequest(id, ref, "a\nb", nil)
					dev.setSteps[0].result = exactText("a b")
					dev.getSteps = []textGetStep{textVerifyRead("a b"), textVerifyRead("a b"), textVerifyRead("a b")}
				} else if step == "partial" {
					dev.getSteps[1] = textGetStep{result: device.TextResult{CandidateCount: 2}}
				}
				req.WaitFor = &protocol.ActWaitOptions{TimeoutSeconds: new(1)}
				r := h.actWith(t, "Ptext", req)
				if step == "partial" {
					if r.Outcome != OutcomePartial || r.Wait != nil {
						t.Fatalf("partial=%+v", r)
					}
					return
				}
				requireTextVerifyExecuted(t, r)
				if r.Wait == nil || r.Wait.Trigger != "elapsed" || r.Wait.ElapsedMS != 1000 || step == "warning" && len(r.Warnings) != 1 {
					t.Fatalf("text=%+v", r)
				}
				if step == "submit" {
					requireTextInput(t, r, protocol.TextInputExecuted, protocol.TextInputExecuted)
				}
			})
		})
	}
}

type slowThirdPreview struct {
	Projector
	calls int
}

func (p *slowThirdPreview) Preview(cap *device.Capture) (*Projection, error) {
	p.calls++
	if p.calls == 3 {
		time.Sleep(time.Second)
	}
	return p.Projector.Preview(cap)
}

func TestActWaitLateStablePreview(t *testing.T) {
	for _, act := range []bool{false, true} {
		t.Run(map[bool]string{true: "combined", false: "standalone"}[act], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, _, ref := newWatchHarness(t)
				h.engine.projector = &slowThirdPreview{Projector: h.engine.projector}
				r, err := runPageWait(t, h, act, "Pslow", &protocol.WaitForRequest{Reference: ref, TimeoutSeconds: 2, Stable: true})
				if err != nil || r.Wait == nil || r.Wait.Trigger != "timeout" || r.Observation == nil {
					t.Errorf("act=%t late stable preview: %v %+v", act, err, r.Wait)
				}
			})
		})
	}
}
