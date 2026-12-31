package engine

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func waitKey(ref string, options *protocol.ActWaitOptions) *protocol.ActRequest {
	return &protocol.ActRequest{Reference: ref, Operation: protocol.Operation{Type: "key", Key: "BACK"}, WaitFor: options}
}

func TestActWaitModes(t *testing.T) {
	for _, tt := range []struct {
		name           string
		options        protocol.ActWaitOptions
		trigger        string
		ms             int64
		samples, reads int
	}{
		{"empty", protocol.ActWaitOptions{}, "elapsed", 5000, 0, 1},
		{"duration", protocol.ActWaitOptions{TimeoutSeconds: new(1)}, "elapsed", 1000, 0, 1},
		{"stable", protocol.ActWaitOptions{Stable: true}, "stable", 1200, 3, 3},
		{"hit", protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "OK"}}, "exists", 0, 1, 1},
		{"stableHit", protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "OK"}, Stable: true}, "exists", 1200, 3, 3},
		{"timeout", protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "later"}, TimeoutSeconds: new(1)}, "timeout", 1000, 2, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, _, ref := newWatchHarness(t)
				before, started := h.device.captureCount(), time.Now()
				r := h.actWith(t, "Pwait", waitKey(ref, &tt.options))
				if r.Outcome != OutcomeExecuted || r.Observation == nil || r.Wait == nil || r.Wait.Trigger != tt.trigger || r.Wait.ElapsedMS != tt.ms ||
					time.Since(started) != 200*time.Millisecond+time.Duration(tt.ms)*time.Millisecond {
					t.Fatalf("result=%+v wait=%+v elapsed=%s", r, r.Wait, time.Since(started))
				}
				if r.Observation.Quality.Samples != tt.samples || h.device.captureCount()-before != tt.reads ||
					(tt.options.Target == nil) != (r.Wait.Condition == "" && r.Wait.ObservationID == "") ||
					len(h.device.keys) != 1 || h.engine.session.Revision != 2 {
					t.Fatalf("wait=%+v quality=%+v reads=%d", r.Wait, r.Observation.Quality, h.device.captureCount()-before)
				}
			})
		})
	}
}

func TestActWaitFirstHitAndImage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		h.engine.imaging = &fakeImageEncoder{data: []byte("jpeg")}
		dev.read = func(context.Context, int) (device.ImageSource, error) {
			return device.ImageSource{Data: []byte("source"), CapturedAt: time.Now()}, nil
		}
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		req := h.tapRefRequest(t, ref, button.Ref)
		req.WaitFor = &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "brief"}, Until: "unique", Full: true}
		req.Image = true
		h.device.scriptCaptures(markerCapture("OK"), markerCapture("brief"), markerCapture("gone"))
		before := h.device.captureCount()
		r := h.actWith(t, "Ponce", req)
		if r.Wait == nil || r.Wait.Trigger != "unique" || r.Wait.Condition != "met" || r.Observation == nil ||
			r.Observation.Image == nil || r.Observation.Image.Base64 == "" || r.Observation.Tree.Full == nil ||
			!currentTreeHasLabel(h, "brief") || h.device.captureCount() != before+2 || dev.calls != 1 {
			t.Fatalf("wait=%+v obs=%+v reads=%d images=%d", r.Wait, r.Observation, h.device.captureCount()-before, dev.calls)
		}
		inspect, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: r.Observation.ID, Target: req.WaitFor.Target})
		if err != nil || !slices.Equal(inspectionMatchRefs(inspect.Inspection), r.Wait.Matches) {
			t.Fatalf("inspect=%+v err=%v", inspect, err)
		}
		replay := h.actWith(t, "Ponce", req)
		if replay.Observation != nil || !reflect.DeepEqual(replay.Wait, r.Wait) || len(h.device.taps) != 1 || dev.calls != 1 {
			t.Fatal("bad replay")
		}
	})
}

func TestActWaitRejectsBeforeClaim(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		before := h.device.captureCount()
		req := waitKey(ref, &protocol.ActWaitOptions{})
		for _, bad := range []*protocol.ActWaitOptions{
			{TimeoutSeconds: new(0)}, {Stable: true, TimeoutSeconds: new(1)}, {State: &protocol.QueryState{Checked: new(false)}},
			{Target: &protocol.QueryTarget{Text: "[", Match: "regex"}}, {},
		} {
			req.WaitFor = bad
			if reflect.DeepEqual(*bad, protocol.ActWaitOptions{}) {
				req.Watch = &protocol.ActWatchOptions{}
			}
			if _, err := h.engine.Act(t.Context(), "agent", "Pbad", req); err == nil || err.Code != protocol.CodeInvalidRequest {
				t.Fatalf("bad=%+v err=%v", bad, err)
			}
		}
		if h.device.captureCount() != before || len(h.device.keys) != 0 || h.engine.current.Status != ObservationReady {
			t.Fatal("static rejection touched work")
		}
		h.engine.dev = &receiptTapDevice{watchTestDevice: dev, receipt: device.DispatchUnknown}
		tap := h.tapRefRequest(t, ref, findRole(currentTree(t, h.engine).Root, protocol.RoleButton).Ref)
		tap.WaitFor = &protocol.ActWaitOptions{}
		r := h.actWith(t, "Pbad", tap)
		if r.Outcome != OutcomeUncertain || r.Wait != nil || !deliveredReadyObservation(r.Observation) {
			t.Fatalf("uncertain=%+v", r)
		}
	})
}

func TestActWaitImageAndTreeFailures(t *testing.T) {
	for _, tc := range []struct {
		name        string
		tree, image bool
		status      string
	}{
		{"image", true, false, "partial"}, {"tree", false, true, "partial"}, {"both", false, false, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, dev, _, ref := newWatchHarness(t)
				h.engine.imaging = &fakeImageEncoder{data: []byte("jpeg")}
				dev.read = func(context.Context, int) (device.ImageSource, error) {
					return device.ImageSource{Data: []byte("source"), CapturedAt: time.Now()}, nil
				}
				if !tc.image {
					dev.read = func(context.Context, int) (device.ImageSource, error) {
						return device.ImageSource{}, errors.New("image")
					}
				}
				if !tc.tree {
					h.device.scriptCaptures(failingCapture())
				}
				req := waitKey(ref, &protocol.ActWaitOptions{TimeoutSeconds: new(1)})
				req.Image = true
				r := h.actWith(t, "Pimg", req)
				if r.Outcome != OutcomeExecuted || r.Wait == nil || r.Wait.Trigger != "elapsed" || r.Observation == nil ||
					r.Observation.Status != tc.status || (r.Observation.ID != "") != tc.tree || r.Wait.Condition != "" ||
					tc.image && (r.Observation.Image == nil || !r.Observation.Image.ReadOnly) {
					t.Fatalf("result=%+v obs=%+v recovery=%+v", r, r.Observation, r.Recovery)
				}
				if !tc.tree {
					if tc.image {
						requireRecoveryAction(t, r, protocol.RecoveryActionCheck, msgReadOnlyImage)
					} else {
						requireRecoveryCall(t, r, protocol.RecoveryCallStatusSelf(), "")
					}
				}
			})
		})
	}
}

func TestActWaitVerificationDeadlineAtCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _, ref := newWatchHarness(t)
		e := h.engine
		e.cfg.CaptureMaxAge = time.Minute
		counter := e.previewObservationIDLocked()
		original := planPublicationRetention
		defer func() { planPublicationRetention = original }()
		planPublicationRetention = func(eng *Engine, cost int, pool []*baselineState, base string) ([]*observationState, []*baselineState, bool) {
			time.Sleep(waitCaptureReserve)
			return original(eng, cost, pool, base)
		}
		r := h.actWith(t, "Pv", waitKey(ref, &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "OK"}, Full: true}))
		if r.Outcome != OutcomeExecuted || r.Wait == nil || r.Wait.Trigger != "exists" || r.Wait.Condition != "" ||
			r.Wait.ElapsedMS != 35000 || r.Observation == nil || r.Observation.Status != "failed" ||
			r.Observation.Error == nil || r.Observation.Error.Code != protocol.CodeHierarchyFailed ||
			r.Observation.Image != nil || r.Observation.Tree != nil ||
			e.session.Revision != 1 || e.previewObservationIDLocked() != counter || len(e.baselines) != 1 {
			t.Fatalf("result=%+v wait=%+v obs=%+v recovery=%+v rev=%d pool=%d", r, r.Wait, r.Observation, r.Recovery, e.session.Revision, len(e.baselines))
		}
		requireRecoveryCall(t, r, protocol.RecoveryCallObserve(e.session.Origin), "")
	})
}

func TestActWaitRevalidationFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _, _, ref := newWatchHarness(t)
		req := tapButtonRequest(t, h, ref)
		req.WaitFor = &protocol.ActWaitOptions{}
		h.device.scriptCaptures(markerCapture("changed"))
		r := h.actWith(t, "Pstop", req)
		requireNotExecuted(t, r, protocol.CodeTargetChanged)
		if r.Observation == nil || r.Wait != nil || len(h.device.taps) != 0 {
			t.Fatalf("rejection: %+v", r)
		}
	})
}

func TestActWaitPollFailureAndReuse(t *testing.T) {
	for _, stage := range []string{"display", "max", "empty", "failedLast", "stabilityReset"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, _, ref := newWatchHarness(t)
				e := h.engine
				req := waitKey(ref, &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "later"}, TimeoutSeconds: new(1)})
				before := h.device.captureCount()
				switch stage {
				case "display":
					req.WaitFor.TimeoutSeconds = nil
					h.device.scriptCaptures(func(f *fakeDevice, d device.Display) (device.Capture, error) {
						f.displayExists = false
						return failingCapture()(f, d)
					})
				case "max":
					e.cfg.Wait = fastWaitPolicy()
				case "empty":
					req.WaitFor.Until = "absent"
					h.device.scriptCaptures(emptyRootCapture())
				case "failedLast":
					h.device.scriptCaptures(markerCapture("first"), failingCapture(), markerCapture("later"))
				case "stabilityReset":
					req.WaitFor = &protocol.ActWaitOptions{Stable: true}
					h.device.scriptCaptures(markerCapture("OK"), failingCapture(), markerCapture("OK"))
				}
				r := h.actWith(t, "Ppoll", req)
				if r.Outcome != OutcomeExecuted || r.Observation == nil {
					t.Fatalf("result=%+v", r)
				}
				if stage == "display" {
					if r.Wait != nil || r.Observation.Error == nil || r.Observation.Error.Code != protocol.CodeDisplayUnavailable {
						t.Fatalf("early failure: %+v %+v", r.Wait, r.Observation)
					}
					return
				}
				reads := h.device.captureCount() - before
				if r.Wait == nil || stage != "stabilityReset" && r.Wait.Trigger != "timeout" ||
					stage == "max" && (reads != 80 || r.Observation.Quality.Samples != 80) ||
					stage == "empty" && (r.Wait.Condition != "unknown" || r.Wait.Total != nil) ||
					stage == "failedLast" && (r.Wait.Condition != "met" || reads != 3) ||
					stage == "stabilityReset" && (r.Wait.Trigger != "stable" || reads != 5) {
					t.Fatalf("wait=%+v reads=%d quality=%+v", r.Wait, reads, r.Observation.Quality)
				}
			})
		})
	}
}

func TestActWaitBaselineGate(t *testing.T) {
	for _, stage := range []string{"end", "display", "deadline"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, _, ref := newWatchHarness(t)
				e := h.engine
				gate := &blockingPublicationProjector{Projector: e.projector, entered: make(chan struct{}), release: make(chan struct{})}
				e.projector = gate
				out := make(chan *protocol.Result, 1)
				go func() {
					r, _ := e.Act(t.Context(), "agent", "Pbase", waitKey(ref, &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "OK"}}))
					out <- r
				}()
				<-gate.entered
				switch stage {
				case "end":
					if _, err := e.End("agent", "Pend", ref); err != nil {
						t.Fatal(err)
					}
				case "display":
					e.mu.Lock()
					e.session.Display.Generation = "44444444-4444-4444-8444-444444444444"
					e.mu.Unlock()
				case "deadline":
					time.Sleep(time.Until(e.work.Deadline))
				}
				close(gate.release)
				r := <-out
				if r.Outcome != OutcomeExecuted || r.Observation != nil && r.Observation.ID != "" || stage != "display" && r.Wait != nil ||
					stage == "display" && (r.Wait == nil || r.Wait.Condition != "" || r.Observation.Error.Code != protocol.CodeStaleScreen) {
					t.Fatalf("wait=%+v obs=%+v", r.Wait, r.Observation)
				}
			})
		})
	}
}
