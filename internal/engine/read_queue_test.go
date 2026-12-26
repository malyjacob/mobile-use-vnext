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

func queuedFind(t *testing.T, e *Engine, ctx context.Context, p string) <-chan *protocol.Result {
	t.Helper()
	done := make(chan *protocol.Result, 1)
	go func() { v, _ := e.App(ctx, "agent", p, appFindRequest("", false)); done <- v }()
	waitReadQueued(t, e, p)
	return done
}
func waitReadQueued(t *testing.T, e *Engine, p string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		op := e.operations[p]
		queued := op != nil && op.Phase == "queued"
		e.mu.Unlock()
		if queued {
			return
		}
		select {
		case <-t.Context().Done():
			t.Fatalf("%s did not queue", p)
		case <-time.After(time.Millisecond):
		}
	}
	t.Fatal("queue timeout: " + p)
}

func TestAppFindReadFIFO(t *testing.T) {
	h := newHarness(t)
	e := h.engine
	w := &workState{OperationID: "P0", Kind: WorkAct}
	e.mu.Lock()
	e.work = w
	e.mu.Unlock()
	a := queuedFind(t, e, context.Background(), "P1")
	b := queuedFind(t, e, context.Background(), "P2")
	e.releaseWork(w)
	for _, ch := range []<-chan *protocol.Result{a, b} {
		select {
		case v := <-ch:
			if v == nil || v.Error != nil || v.App == nil {
				t.Fatalf("result: %+v", v)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("stalled")
		}
	}
	if h.device.appCalls != 2 {
		t.Fatalf("reads=%d", h.device.appCalls)
	}
}

func TestAppReadQueueCapacityAndDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		e := h.engine
		w := &workState{OperationID: "Pother", Kind: WorkAct}
		e.work = w
		var results []<-chan *protocol.Result
		var cancel []context.CancelFunc
		for i := 1; i <= 6; i++ {
			ctx, c := context.WithCancel(t.Context())
			cancel = append(cancel, c)
			results = append(results, queuedFind(t, e, ctx, fmt.Sprintf("P%d", i)))
		}
		dup, _ := e.App(t.Context(), "agent", "P1", appFindRequest("", false))
		if dup == nil || dup.Phase != "queued" || len(e.readFIFO.wait) != 6 {
			t.Fatalf("duplicate %+v", dup)
		}
		full, _ := e.App(t.Context(), "agent", "P7", appFindRequest("", false))
		if full.Error == nil || full.Error.Code != protocol.CodeDeviceBusy || full.Error.Details["reason"] != "queue_full" {
			t.Fatalf("full: %+v", full)
		}
		requireControlledMessage(t, full.Error.Message, slimMsgQueueFull, "P7", "Pother", "agent")
		for _, i := range []int{0, 2, 5} {
			cancel[i]()
			if v := <-results[i]; v.Phase != "query_cancelled" {
				t.Fatalf("cancel: %+v", v)
			}
		}
		time.Sleep(10 * time.Second)
		survivor := queuedFind(t, e, t.Context(), "P8")
		time.Sleep(35 * time.Second)
		synctest.Wait()
		for _, i := range []int{1, 3, 4} {
			v := <-results[i]
			if v.Error == nil || v.Error.Details["reason"] != "queue_timeout" {
				t.Fatalf("deadline: %+v", v)
			}
			if v.Error.Code != protocol.CodeDeviceBusy {
				t.Fatalf("deadline code = %q, want device_busy", v.Error.Code)
			}
			requireControlledMessage(t, v.Error.Message, slimMsgQueueTimeout, "P8", "Pother", "agent")
		}
		if len(e.readFIFO.wait) != 1 || h.device.appCalls != 0 {
			t.Fatal("expired ticket executed or retained")
		}
		h.sync(nil, nil)
		e.releaseWork(w)
		if v := <-survivor; v.Error != nil {
			t.Fatalf("survivor: %+v", v.Error)
		}
	})
}

func TestAppReadStopDuringReservation(t *testing.T) {
	for _, race := range []bool{false, true} {
		t.Run(fmt.Sprint(race), func(t *testing.T) {
			h := newHarnessWithClock(t, false)
			e := h.engine
			w := &workState{OperationID: "Pother", Kind: WorkAct}
			e.work = w
			entered, resume, released := make(chan struct{}), make(chan struct{}), make(chan struct{})
			ctx := WithReadDelivery(t.Context(), func() (func(), <-chan struct{}) {
				close(entered)
				if race {
					<-resume
					return func() { close(released) }, nil
				}
				return nil, resume
			})
			first := queuedFind(t, e, ctx, "P1")
			second := queuedFind(t, e, t.Context(), "P2")
			e.releaseWork(w)
			<-entered
			if _, err := e.Stop(t.Context(), &protocol.ControlStopRequest{AppInstanceID: h.appInstance, StopSeq: 1}); err != nil {
				t.Fatal(err)
			}
			if race {
				close(resume)
				<-released
			}
			for _, ch := range []<-chan *protocol.Result{first, second} {
				select {
				case v := <-ch:
					if v.Error == nil || v.Error.Code != protocol.CodeStopped {
						t.Fatalf("stop: %+v", v)
					}
				case <-time.After(time.Second):
					t.Fatal("STOP did not wake queued read")
				}
			}
			if !race {
				close(resume)
			}
			if e.readFIFO.busy() || h.device.appCalls != 0 || e.appsCache != nil {
				t.Fatal("revoked reader dispatched")
			}
		})
	}
}

type blockedFindDevice struct {
	Device
	entered, resume chan struct{}
}

func (d *blockedFindDevice) AppList(context.Context) ([]device.AppEntry, error) {
	close(d.entered)
	<-d.resume
	return []device.AppEntry{{Name: "late", Package: "app.late"}}, nil
}
func TestAppReadStopDropsLateCandidate(t *testing.T) {
	h := newHarnessWithClock(t, false)
	e := h.engine
	d := &blockedFindDevice{e.dev, make(chan struct{}), make(chan struct{})}
	e.dev = d
	done := make(chan *protocol.Result, 1)
	go func() { v, _ := e.App(t.Context(), "agent", "P1", appFindRequest("", false)); done <- v }()
	<-d.entered
	next := queuedFind(t, e, t.Context(), "P2")
	h.sync(nil, &protocol.AppStopPending{Seq: 1, Reason: "user_stop"})
	close(d.resume)
	for _, ch := range []<-chan *protocol.Result{done, next} {
		v := <-ch
		if v.Error == nil || v.Error.Code != protocol.CodeStopped || (v.App != nil && v.App.HasItems) {
			t.Fatalf("late read: %+v", v)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.appsCache != nil {
		t.Fatal("old cache published")
	}
}

func TestAppReadQueueExplicitClose(t *testing.T) {
	h := newHarnessWithClock(t, false)
	e := h.engine
	ref := h.startSession().OperationID
	w := &workState{OperationID: "Pother", Kind: WorkAct}
	e.mu.Lock()
	e.work = w
	e.mu.Unlock()
	defer e.releaseWork(w)
	a := queuedFind(t, e, t.Context(), "Pfind")
	b := make(chan *protocol.Result, 1)
	go func() { v, _ := snapCall(h, t.Context(), "Psnap", ref); b <- v }()
	waitReadQueued(t, e, "Psnap")
	for p, ch := range map[string]<-chan *protocol.Result{"Pfind": a, "Psnap": b} {
		v, _ := e.End("agent", "Pend"+p, p)
		if v.Error == nil || v.Error.Code != protocol.CodeReferenceNoSession {
			t.Fatalf("end: %+v", v)
		}
		if r := <-ch; r.Error == nil || r.Error.Code != protocol.CodeRequestClosed {
			t.Fatalf("closed: %+v", r)
		}
	}
	if e.session.State != SessionActive || e.readFIFO.busy() {
		t.Fatal("closed unrelated session or leaked position")
	}
}

func TestAppReadStopGenerationAndCache(t *testing.T) {
	h := newHarnessWithClock(t, false)
	e := h.engine
	run := func(seq int64) {
		t.Helper()
		if _, err := e.Stop(t.Context(), &protocol.ControlStopRequest{AppInstanceID: h.appInstance, StopSeq: seq}); err != nil {
			t.Fatal(err)
		}
	}
	run(1)
	h.sync(nil, nil)
	// A repeated stop must not invalidate a later direct reservation.
	ctx := WithReadDelivery(t.Context(), func() (func(), <-chan struct{}) { run(1); return func() {}, nil })
	v, _ := e.App(ctx, "agent", "Pfirst", appFindRequest("", false))
	if v.Error != nil || v.App == nil {
		t.Fatalf("duplicate stop: %+v", v.Error)
	}
	// A cache hit is detached and has no work pointer to cancel.
	ctx = WithReadDelivery(t.Context(), func() (func(), <-chan struct{}) { run(2); return func() {}, nil })
	v, _ = e.App(ctx, "agent", "Phit", appFindRequest("", false))
	if v.Error == nil || v.Error.Code != protocol.CodeStopped || v.App.HasItems || h.device.appCalls != 1 {
		t.Fatalf("cache survived STOP: %+v", v)
	}
}

func TestAppReadBoundEndAndDetachedWaiter(t *testing.T) {
	h := newHarnessWithClock(t, false)
	start := h.startSession()
	e := h.engine
	w := &workState{OperationID: "Pother", Kind: WorkAct, Ctx: t.Context()}
	e.mu.Lock()
	e.work = w
	e.mu.Unlock()
	done := make(chan *protocol.Result, 1)
	go func() { v, _ := e.App(t.Context(), "agent", "Plist", appListRequest(start.Observation)); done <- v }()
	waitReadQueued(t, e, "Plist")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	independent := queuedFind(t, e, ctx, "Pfind")
	if v, err := e.End("agent", "Pend", "Plist"); err != nil || v.Error != nil {
		t.Fatalf("end: %+v %v", v, err)
	}
	if v := <-done; v.Error == nil || v.Error.Code != protocol.CodeStopped {
		t.Fatalf("list: %+v", v)
	}
	e.mu.Lock()
	ok := e.operations["Pfind"].Phase == "queued" && len(e.readFIFO.wait) == 1
	e.mu.Unlock()
	if !ok {
		t.Fatal("end drained detached query")
	}
	cancel()
	<-independent
	e.releaseWork(w)
}
