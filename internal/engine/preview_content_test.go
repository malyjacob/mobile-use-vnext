package engine

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// All preview tests use the same synthetic monotonic clock for both sides
// of the sync. A blocked adapter can deliberately ignore cancellation.
type contentDevice struct {
	*fakeDevice
	t      *testing.T
	origin time.Time
	read   func(ctx context.Context, call int) (string, error)
	calls  int
	frame  func(*device.Capture)
}

func (d *contentDevice) PreviewBootMS() int64 { return 10000 + time.Since(d.origin).Milliseconds() }

func (d *contentDevice) PreviewForeground(ctx context.Context, displayID int) (string, error) {
	end, ok := ctx.Deadline()
	if displayID != 12 || device.TransportGenerationOf(ctx) != 1 || !ok ||
		time.Until(end) <= 0 || time.Until(end) > 150*time.Millisecond {
		d.t.Errorf("unbound or unbounded read: display=%d deadline=%v", displayID, end)
	}
	d.calls++
	if d.read != nil {
		return d.read(ctx, d.calls)
	}
	return "none", nil
}

func (d *contentDevice) Capture(ctx context.Context, display device.Display) (device.Capture, error) {
	c, err := d.fakeDevice.Capture(ctx, display)
	c.PreviewStartMS, c.PreviewEndMS = d.PreviewBootMS(), d.PreviewBootMS()
	if err == nil && d.frame != nil {
		d.frame(&c)
	}
	return c, err
}

func emptyPreviewFrame(c *device.Capture) {
	c.Foreground = device.Foreground{State: device.ForegroundNone}
	c.Nodes, c.Nodes[0].Children = c.Nodes[:1], nil
	c.WindowListKnown, c.PreviewSyntheticRoot = true, true
}

type contentHarness struct {
	*harness
	d   *contentDevice
	req protocol.AppSyncRequest
}

func newContentHarness(t *testing.T, frame func(*device.Capture)) *contentHarness {
	t.Helper()
	h := newHarnessWithClock(t, false)
	d := &contentDevice{t: t, fakeDevice: h.device, origin: time.Now(), frame: frame}
	h.engine.dev = d
	h.startSession()
	return visibleContentHarness(h, d)
}

func visibleContentHarness(h *harness, d *contentDevice) *contentHarness {
	synctest.Wait()
	display := h.engine.session.Display
	power, locked := true, false
	return &contentHarness{harness: h, d: d, req: protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: h.appInstance, AppVersion: "test",
		SelectedMode: "virtual", ModeGeneration: h.modeGen, ModeReady: true, StopReady: true,
		NotificationsEnabled: true, BackgroundRunning: true, PowerInteractive: &power, KeyguardLocked: &locked,
		InputGeneration: "33333333-3333-4333-8333-333333333333", HasInputGeneration: true,
		Display: &protocol.AppDisplay{DisplayID: display.ID, Width: display.Width, Height: display.Height,
			Density: display.Density, Rotation: display.Rotation, Generation: display.Generation},
		PreviewVisibleSinceMS: 10000,
	}}
}

func (h *contentHarness) beat() *protocol.AppSyncResponse {
	h.t.Helper()
	resp, err := h.engine.SyncApp(h.t.Context(), &h.req)
	if err != nil {
		h.t.Fatal(err)
	}
	synctest.Wait()
	return resp
}

func (h *contentHarness) advance(ms int) {
	for ms > 0 {
		step := min(ms, 250)
		time.Sleep(time.Duration(step) * time.Millisecond)
		ms -= step
		h.beat()
	}
}

func (h *contentHarness) want(state string, calls int) protocol.PreviewContent {
	h.t.Helper()
	v := h.beat().PreviewContent
	if v == nil || v.DisplayID != 12 || v.DisplayGeneration != h.req.Display.Generation ||
		v.State != state || h.d.calls != calls {
		h.t.Fatalf("want %s after %d reads, got %+v after %d", state, calls, v, h.d.calls)
	}
	return *v
}

func TestPreviewContentInitial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base := newHarnessWithClock(t, false)
		d := &contentDevice{t: t, fakeDevice: base.device, origin: time.Now()}
		base.engine.dev = d
		base.device.captureErrs = true
		base.reportDisplayAfter(30 * time.Millisecond)
		r, err := base.engine.Start(t.Context(), "agent", "")
		if err != nil || r.Outcome != OutcomeExecuted || r.Observation == nil || r.Observation.ID != "" {
			t.Fatalf("expected active display without a successful observation: %+v, %+v", r, err)
		}
		h := visibleContentHarness(base, d)
		if h.sync(h.req.Display, nil).PreviewContent != nil {
			t.Fatal("hidden preview returned content")
		}
		first := h.want("unknown", 1)
		if first.Seq != 1 || first.SampledAtMS != 0 || first.EmptyAtMS != 0 {
			t.Fatalf("initial: %+v", first)
		}
		h.advance(120)
		h.want("empty", 2)
	})
}

func TestPreviewContentCadence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newContentHarness(t, nil)
		e := h.engine
		e.mu.Lock()
		e.appendHudLocked(protocol.PreviewHudEvent{
			OperationID: "Pseed", DisplayGeneration: h.req.Display.Generation,
			ScreenWidth: h.req.Display.Width, ScreenHeight: h.req.Display.Height,
			Kind: protocol.PreviewHudKindTap, Stage: protocol.PreviewHudStageActive, Point: &protocol.Point{X: 50, Y: 50},
		})
		e.mu.Unlock()
		start := h.beat()
		initial := h.want("present", 0)
		exp, obs, ops, captures := e.session.ExpiresAt, e.current, len(e.operations), h.device.captureCalls
		if initial.Seq != 2 || initial.EmptyAtMS != 0 || initial.SampledAtMS != h.d.PreviewBootMS() {
			t.Fatalf("start: %+v", initial)
		}
		h.advance(1999)
		h.want("present", 0)
		time.Sleep(time.Millisecond) // timer, with no heartbeat at the boundary
		synctest.Wait()
		if h.d.calls != 1 {
			t.Fatal("missing independent 2s wake")
		}
		h.advance(119)
		if h.want("present", 1) != initial || len(h.beat().PreviewHUD) != 1 {
			t.Fatal("published a single none")
		}
		h.advance(1)
		empty := h.want("empty", 2)
		if empty.Seq != initial.Seq+1 || empty.SampledAtMS != initial.SampledAtMS+2120 ||
			empty.EmptyAtMS != empty.SampledAtMS || *start.PreviewContent != initial || len(h.beat().PreviewHUD) != 0 {
			t.Fatalf("second read or copied snapshot: %+v, %+v", empty, start.PreviewContent)
		}
		h.advance(4000)
		if h.want("empty", 2) != empty || e.work != nil || e.readFIFO.busy() ||
			e.current != obs || len(e.operations) != ops || !e.session.ExpiresAt.Equal(exp) ||
			h.device.captureCalls != captures || h.device.imageCalls != 0 ||
			h.beat().Control.Revision != start.Control.Revision {
			t.Fatal("idle preview changed ordinary control, observation, lease or sampling")
		}
	})
}

func TestPreviewContentObservation(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		alter      func(*device.Capture)
	}{
		{"synthetic", "empty", func(c *device.Capture) {}},
		{"realRoot", "unknown", func(c *device.Capture) { c.PreviewSyntheticRoot = false }},
		{"unknownWindows", "unknown", func(c *device.Capture) { c.WindowListKnown = false }},
		{"overflow", "unknown", func(c *device.Capture) { c.WindowListOverflow = true }},
		{"malformed", "unknown", func(c *device.Capture) { c.WindowListMalformed = true }},
		{"window", "unknown", func(c *device.Capture) { c.Windows = []device.WindowFact{{}} }},
		{"stale", "unknown", func(c *device.Capture) { c.PreviewStartMS -= 2000 }},
		{"clock", "unknown", func(c *device.Capture) { c.PreviewEndMS = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newContentHarness(t, func(c *device.Capture) { emptyPreviewFrame(c); tc.alter(c) })
				v := h.beat().PreviewContent
				if v == nil || v.State != tc.want || (v.EmptyAtMS != 0) != (tc.want == "empty") {
					t.Fatalf("B: %+v", v)
				}
				if tc.want == "unknown" {
					h.want("unknown", 1)
					h.advance(120)
					h.want("empty", 2)
				} else {
					h.advance(2001)
					h.want("empty", 0)
				}
				h.d.frame = nil
				res, err := h.engine.Observe(t.Context(), "agent", "P12", &protocol.ObserveRequest{Reference: h.engine.current.ID})
				if err != nil || res.Observation == nil {
					t.Fatalf("observe: %+v %+v", res, err)
				}
				got := h.want("present", h.d.calls)
				if got.EmptyAtMS == 0 || got.Seq <= v.Seq {
					t.Fatalf("lost boundary: %+v", got)
				}
				if _, err = h.engine.Observe(t.Context(), "agent", "P12", &protocol.ObserveRequest{}); err != nil || h.want("present", h.d.calls) != got {
					t.Fatal("replay published a new fact")
				}
			})
		})
	}
}

func TestPreviewContentRejectedObservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newContentHarness(t, nil)
		v := h.want("present", 0)
		h.d.frame = func(c *device.Capture) {
			emptyPreviewFrame(c)
			c.DisplayEvidence.Conflict = true
		}
		r, err := h.engine.Observe(t.Context(), "agent", "P12", &protocol.ObserveRequest{Reference: h.engine.current.ID})
		if err != nil || (r.Observation != nil && r.Observation.ID != "") || h.want("present", 0) != v {
			t.Fatalf("conflicting frame published: %+v, %+v", r, err)
		}
	})
}

func TestPreviewContentExit(t *testing.T) {
	for _, kind := range []string{"back", protocol.AppKindClose, protocol.AppKindHandoff, "postFailed"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newContentHarness(t, nil)
				initial := h.want("present", 0)
				task := device.Task{TaskID: 77, RootID: 77, DisplayID: 12, Package: "com.example.app", Component: "com.example.app/.Main"}
				h.addTask(task)
				h.ownTask(task, TaskOwned, nil)
				h.device.recentIDs = map[int]bool{}
				h.device.recentKnown = true
				h.d.frame = emptyPreviewFrame
				ref := h.engine.current.ID
				var result *protocol.Result
				switch kind {
				case "back", "postFailed":
					h.device.captureErrs = kind == "postFailed"
					var err *protocol.APIError
					result, err = h.engine.Act(t.Context(), "agent", "Pact", &protocol.ActRequest{
						Reference: ref, Operation: protocol.Operation{Type: "key", Key: "BACK"}})
					if err != nil {
						t.Fatal(err)
					}
				default:
					result = h.callApp("Papp", &protocol.AppRequest{Kind: kind, Reference: ref,
						Target: &protocol.AppTarget{TaskID: 77, UseTask: true}})
				}
				if result.Outcome != OutcomeExecuted {
					t.Fatalf("action failed: %+v", result)
				}
				if kind == "postFailed" {
					if h.want("present", 0) != initial {
						t.Fatal("failed post-observation changed preview")
					}
					return
				}
				v := h.want("empty", 0)
				if v.Seq != initial.Seq+1 || v.EmptyAtMS == 0 || len(h.beat().PreviewHUD) != 0 {
					t.Fatalf("exit did not clear HUD with empty confirmation: %+v", v)
				}
			})
		})
	}
}

func TestPreviewContentRecheck(t *testing.T) {
	for _, source := range []string{"B", "C3"} {
		for _, offset := range []int64{-10, -5, 0, 1} {
			t.Run(fmt.Sprintf("%s/%d", source, offset), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var frame func(*device.Capture)
					if source == "B" {
						frame = func(c *device.Capture) { emptyPreviewFrame(c); c.PreviewStartMS -= 10 }
					}
					h := newContentHarness(t, frame)
					calls := 0
					if source == "C3" {
						h.d.read = func(ctx context.Context, n int) (string, error) {
							if n == 2 {
								time.Sleep(10 * time.Millisecond)
							}
							return "none", nil
						}
						h.beat()
						h.advance(2130)
						calls = 2
					}
					empty := h.want("empty", calls)
					if empty.EmptyAtMS-empty.SampledAtMS != 10 {
						t.Fatalf("wrong read interval: %+v", empty)
					}
					h.advance(100)
					h.req.PreviewFrameMS = empty.EmptyAtMS + offset
					h.d.read = func(ctx context.Context, n int) (string, error) {
						if n == calls+1 {
							return "unknown", nil
						}
						return "none", nil
					}
					h.beat()
					h.advance(2000)
					if h.want("unknown", calls+1).EmptyAtMS != empty.EmptyAtMS {
						t.Fatal("failure erased empty boundary")
					}
					h.advance(2200)
					later := h.want("empty", calls+3)
					if later.SampledAtMS <= h.req.PreviewFrameMS {
						t.Fatal("frame not rechecked")
					}
					h.advance(4000)
					if h.want("empty", calls+3) != later {
						t.Fatal("old frame woke repeated reads")
					}
				})
			})
		}
	}
}

func TestPreviewContentBudgets(t *testing.T) {
	for _, tc := range []struct{ second, want string }{
		{"present", "present"}, {"unknown", "unknown"}, {"bad", "unknown"}, {"timeout", "unknown"},
	} {
		t.Run(tc.second, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newContentHarness(t, nil)
				var start time.Time
				h.d.read = func(ctx context.Context, n int) (string, error) {
					if n == 1 {
						start = time.Now()
						time.Sleep(149 * time.Millisecond)
						return "none", nil
					}
					if n == 2 {
						end, _ := ctx.Deadline()
						if time.Since(start) != 269*time.Millisecond || end.Sub(start) > 420*time.Millisecond {
							t.Error("second read outside round budget")
						}
						if tc.second == "timeout" {
							<-ctx.Done()
							return "none", nil
						}
						return tc.second, nil
					}
					<-ctx.Done()
					return "present", nil
				}
				h.beat()
				h.advance(2420)
				v := h.want(tc.want, 2)
				if v.EmptyAtMS != 0 || v.Seq != 3 {
					t.Fatalf("unconfirmed empty: %+v", v)
				}
				h.advance(1579)
				h.want(tc.want, 2)
				h.advance(151)
				if v = h.want("unknown", 3); v.Seq != 4 || v.EmptyAtMS != 0 {
					t.Fatalf("first timeout: %+v", v)
				}
			})
		})
	}
}

func TestPreviewContentVisibility(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A delayed first beat can carry a visible period that started
		// before B, yet B is already too old to establish standby.
		h := newContentHarness(t, emptyPreviewFrame)
		time.Sleep(2 * time.Second)
		first := h.want("empty", 1)
		h.advance(120)
		if h.want("empty", 2).Seq != first.Seq+1 {
			t.Fatal("no fresh fact after delayed visibility")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		h := newContentHarness(t, emptyPreviewFrame)
		generation := h.req.Display.Generation
		for _, what := range []string{"hidden", "future", "futureFrame", "mismatch", "power", "locked", "mode", "control"} {
			time.Sleep(2100 * time.Millisecond)
			h.req.PreviewVisibleSinceMS = h.d.PreviewBootMS()
			old := h.req
			switch what {
			case "hidden":
				h.req.PreviewVisibleSinceMS = 0
			case "future":
				h.req.PreviewVisibleSinceMS++
			case "futureFrame":
				h.req.PreviewFrameMS = h.d.PreviewBootMS() + 1
			case "mismatch":
				h.req.Display.Generation = h.modeGen
			case "power":
				h.req.PowerInteractive = nil
			case "locked":
				h.req.KeyguardLocked = h.req.PowerInteractive
			case "mode":
				h.req.ModeGeneration = h.appInstance
			case "control":
				h.req.StopReady = false
			}
			r := h.beat()
			if h.d.calls != 0 || (what != "futureFrame" && r.PreviewContent != nil) {
				t.Fatalf("%s gate leaked: %+v", what, r.PreviewContent)
			}
			h.req = old
			h.req.Display.Generation = generation
		}
		h.beat()
		h.advance(120)
		h.want("empty", 2)
		h.advance(2100)
		h.want("empty", 2)
		h.req.PreviewVisibleSinceMS = h.d.PreviewBootMS() // missed hidden beat
		h.beat()
		h.advance(120)
		h.want("empty", 4)
		time.Sleep(3000 * time.Millisecond)
		h.beat()
		h.advance(120)
		h.want("empty", 6) // stale heartbeat is also a new entry
	})
}

// A read may return after its preemptor has already released the ordinary
// position. Queue and work emptiness alone cannot make that read current.
func TestPreviewContentPreemption(t *testing.T) {
	for _, which := range []int{1, 2} {
		for _, op := range []string{"observe", "find", "list", "snap", "watch", "cleanup", "stop", "hidden", "geometry", "disconnect"} {
			t.Run(fmt.Sprintf("read%d/%s", which, op), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h := newContentHarness(t, nil)
					e := h.engine
					release := make(chan struct{})
					var blocked context.Context
					h.d.read = func(ctx context.Context, n int) (string, error) {
						if n == which {
							blocked = ctx
							<-release
							if n == 1 {
								return "present", nil
							}
						}
						return "none", nil
					}
					h.beat()
					h.advance(2000 + (which-1)*120)
					if blocked == nil || blocked.Err() != nil {
						close(release)
						t.Fatal("not in flight")
					}
					ref := e.current.ID
					expected := h.want("present", which)
					ended := false
					switch op {
					case "observe":
						response, err := e.Observe(t.Context(), "agent", "P11", &protocol.ObserveRequest{Reference: ref})
						if err != nil || response.Observation == nil {
							t.Errorf("ordinary admission: %+v %+v", response, err)
						}
						expected = h.want("present", which)
					case "find", "list", "snap", "watch":
						resume := make(chan struct{})
						ctx := WithReadDelivery(t.Context(), func() (func(), <-chan struct{}) {
							<-resume
							return func() {}, nil
						})
						go func() {
							switch op {
							case "find":
								e.App(ctx, "agent", "P11", appFindRequest("", false))
							case "list":
								e.App(ctx, "agent", "P11", &protocol.AppRequest{Kind: protocol.AppKindList, Reference: ref})
							case "snap":
								snapCall(h.harness, ctx, "P11", ref)
							case "watch":
								e.Watch(ctx, "agent", "P11", &protocol.WatchRequest{Reference: ref})
							}
						}()
						synctest.Wait()
						if e.readFIFO.direct == nil || blocked.Err() == nil || e.work != nil {
							t.Error("did not preempt before delivery reservation")
						}
						close(resume)
						synctest.Wait()
						if operation := e.operations["P11"]; operation == nil || !operation.EnteredWork || e.readFIFO.busy() {
							t.Errorf("read admission: %+v", operation)
						}
					case "cleanup":
						old := &sessionState{Epoch: -1, Origin: "retired", Mode: "primary", State: SessionEnded}
						e.mu.Lock()
						closure := e.beginCleanupLocked(old, "end")
						e.mu.Unlock()
						result := *closure
						e.performCleanup(t.Context(), cleanupTarget{epoch: old.Epoch, origin: old.Origin, mode: old.Mode}, &result)
					case "stop":
						if _, err := e.Stop(t.Context(), &protocol.ControlStopRequest{AppInstanceID: h.appInstance, StopSeq: 1}); err != nil {
							t.Error(err)
						}
						ended = true
					case "hidden":
						h.sync(h.req.Display, nil)
						h.beat()
					case "geometry":
						h.req.Display.Rotation = 2
						h.beat()
					case "disconnect":
						e.HandleDeviceDisconnected(1)
						ended = true
					}
					if blocked.Err() == nil || !time.Now().Before(h.d.origin.Add(2500*time.Millisecond)) {
						t.Error("preemptor waited for read instead of cancelling")
					}
					close(release)
					synctest.Wait()
					if ended {
						if e.session != nil && e.session.State != SessionEnded || h.beat().PreviewContent != nil {
							t.Fatal("preview retained after revocation")
						}
					} else if after := h.want("present", which); after != expected {
						t.Fatalf("late read committed: %+v -> %+v", expected, after)
					}
				})
			})
		}
	}
}

func TestPreviewContentFIFO(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newContentHarness(t, nil)
		e := h.engine
		unblockRead, unblockDelivery := make(chan struct{}), make(chan struct{})
		defer close(unblockRead)
		h.d.read = func(ctx context.Context, n int) (string, error) { <-unblockRead; return "none", nil }
		h.beat()
		h.advance(2000)
		order := []int{}
		// Block a direct reservation with six real waiting reads behind it.
		for i := 0; i <= 6; i++ {
			ctx := WithReadDelivery(t.Context(), func() (func(), <-chan struct{}) {
				order = append(order, i)
				if i == 0 {
					<-unblockDelivery
				}
				return func() {}, nil
			})
			go func() {
				r, err := e.App(ctx, "agent", fmt.Sprintf("P%d", i+1), appFindRequest("", false))
				if err != nil || r == nil || r.Error != nil {
					t.Errorf("read %d did not finish", i)
				}
			}()
			synctest.Wait()
		}
		full, err := e.App(t.Context(), "agent", "P8", appFindRequest("", false))
		if err != nil || full.Error == nil || full.Error.Details["reason"] != "queue_full" ||
			e.readFIFO.direct == nil || len(e.readFIFO.wait) != 6 || len(order) != 1 {
			t.Error("changed FIFO quota or direct reservation")
		}
		close(unblockDelivery)
		synctest.Wait()
		if e.work != nil || e.readFIFO.busy() || h.d.calls != 1 || fmt.Sprint(order) != "[0 1 2 3 4 5 6]" {
			t.Fatalf("queue did not drain before probe release: %v", order)
		}
	})
}

func TestPreviewContentRateAfterPreemption(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newContentHarness(t, nil)
		h.d.read = func(ctx context.Context, n int) (string, error) {
			if n <= 2 {
				<-ctx.Done()
			}
			return "present", nil
		}
		v := h.want("present", 0)
		h.advance(2000)
		for i := 1; i <= 2; i++ {
			for range 3 {
				h.sync(h.req.Display, nil)
				h.req.PreviewVisibleSinceMS = h.d.PreviewBootMS()
				if h.want("present", i) != v {
					t.Fatal("visibility changed an existing fact")
				}
			}
			h.advance(1999)
			if h.want("present", i) != v {
				t.Fatal("accepted preempted result")
			}
			h.advance(1)
		}
		if h.want("present", 3).Seq != v.Seq+1 {
			t.Fatal("failed to resume")
		}
	})
}

func TestPreviewContentDeadline(t *testing.T) {
	for _, gate := range []string{"visibility", "lease"} {
		t.Run(gate, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newContentHarness(t, nil)
				if gate == "lease" {
					h.engine.session.ExpiresAt = time.Now().Add(2060 * time.Millisecond)
				}
				var elapsed time.Duration
				h.d.read = func(ctx context.Context, n int) (string, error) {
					since := time.Now()
					<-ctx.Done()
					elapsed = time.Since(since)
					return "present", nil
				}
				initial := h.want("present", 0)
				h.advance(1060)
				if gate == "lease" {
					h.advance(750)
					time.Sleep(300 * time.Millisecond)
				} else {
					time.Sleep(1050 * time.Millisecond)
				}
				synctest.Wait()
				if elapsed < 60*time.Millisecond || elapsed > 61*time.Millisecond || h.d.calls != 1 || h.engine.preview.content != initial {
					t.Fatalf("lost %s during read: %v, %+v", gate, elapsed, h.engine.preview.content)
				}
			})
		})
	}
}
