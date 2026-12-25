package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const installServiceID = "55555555-5555-4555-8555-555555555555"

func installEngine(t *testing.T) *Engine {
	t.Helper()
	e := New(DefaultConfig(installServiceID, "agent"), nil, newFakeDevice(), &fakeStore{},
		&testProjector{builder: observation.NewBuilder()}, testDiffer{})
	e.SetDeviceGenerationReady(1, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		e.Shutdown(ctx)
	})
	return e
}

func installBeat(seq int64, action string) *protocol.AppSyncRequest {
	req := readySync()
	req.Install = &protocol.AppInstallRequest{ServiceInstanceID: installServiceID, Seq: seq, Action: action}
	return req
}

func requireInstall(t *testing.T, e *Engine, req *protocol.AppSyncRequest, want string) *protocol.AppSyncResponse {
	t.Helper()
	resp := syncRecovery(t, e, req)
	if resp.Install == nil || resp.Install.Seq != req.Install.Seq || resp.Install.State != want {
		t.Fatalf("%s(%d) = %+v, want %s", req.Install.Action, req.Install.Seq, resp.Install, want)
	}
	return resp
}

func TestInstallOrderingAndIdentity(t *testing.T) {
	e := installEngine(t)
	// A first heartbeat cannot both establish identity and pause admission.
	requireInstall(t, e, installBeat(1, "prepare"), "refused")
	requireInstall(t, e, installBeat(1, "prepare"), "refused")
	requireInstall(t, e, installBeat(2, "release"), "released")
	requireInstall(t, e, installBeat(2, "prepare"), "refused")
	assertCanStart(t, e)

	// The first reply may have been lost. Retries replay only that decision.
	requireInstall(t, e, installBeat(3, "prepare"), "held")
	if r := syncRecovery(t, e, readySync()); r.Install != nil || r.Control.Session != nil || r.Control.Work != nil {
		t.Fatal("ordinary sync exposed a reservation as device work")
	}
	requireInstall(t, e, installBeat(3, "prepare"), "held")
	for _, action := range []string{"prepare", "release"} {
		other := installBeat(3, action)
		other.AppInstanceID = testDisplayGen
		requireInstall(t, e, other, "refused")
		other = installBeat(3, action)
		other.Install.ServiceInstanceID = testDisplayGen
		requireInstall(t, e, other, "refused")
		for _, seq := range []int64{2, 4} {
			requireInstall(t, e, installBeat(seq, action), "refused")
		}
	}
	status, err := e.Status("agent", "")
	if err != nil || status.CanStart == nil || *status.CanStart || status.BlockingCode != protocol.CodeDeviceBusy {
		t.Fatalf("status after conflicting release: %+v %v", status, err)
	}
	requireInstall(t, e, installBeat(3, "release"), "released")
	requireInstall(t, e, installBeat(3, "release"), "released")
	requireInstall(t, e, installBeat(3, "prepare"), "refused")
	requireInstall(t, e, installBeat(2, "release"), "refused")
	assertCanStart(t, e)

	other := readySync()
	other.AppInstanceID = testDisplayGen
	syncRecovery(t, e, other)
	other.Install = installBeat(1, "prepare").Install
	requireInstall(t, e, other, "held")
	other.Install.Action = "release"
	requireInstall(t, e, other, "released")
}

func TestInstallChecksBothSidesOfHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := installEngine(t)
		syncRecovery(t, e, readySync())
		e.mu.Lock()
		e.app.LastSync = time.Now().Add(-2 * e.cfg.AppFreshness)
		e.mu.Unlock()
		requireInstall(t, e, installBeat(1, "prepare"), "refused")
		notReady := installBeat(2, "prepare")
		notReady.StopReady = false
		requireInstall(t, e, notReady, "refused")
		// A beat that restores the stop channel started with a blocked App.
		requireInstall(t, e, installBeat(3, "prepare"), "refused")
		req := installBeat(4, "prepare")
		req.StopPending = &protocol.AppStopPending{Seq: 1, Reason: "user_stop"}
		if r := requireInstall(t, e, req, "refused"); r.Stop == nil || r.Stop.Seq != 1 {
			t.Fatal("a simultaneous STOP must still be acknowledged")
		}
		// STOP requires the next heartbeat to be strictly after its boundary.
		time.Sleep(time.Millisecond)
		requireInstall(t, e, installBeat(5, "prepare"), "refused")
		assertCanStart(t, e)
		e.mu.Lock()
		e.shell = &shellState{StartedAt: time.Now(), DeadlineAt: time.Now().Add(time.Minute)}
		e.mu.Unlock()
		requireInstall(t, e, installBeat(6, "prepare"), "refused")
		e.mu.Lock()
		e.shell = nil
		e.mu.Unlock()
		requireInstall(t, e, installBeat(7, "prepare"), "held")
		stop, err := e.Stop(t.Context(), &protocol.ControlStopRequest{AppInstanceID: testAppID, StopSeq: 2})
		if err != nil || !stop.Accepted || stop.State != "recorded" {
			t.Fatalf("independent STOP = %+v %v", stop, err)
		}
		time.Sleep(time.Millisecond)
		syncRecovery(t, e, readySync())
		assertInstallBlocksStart(t, e)
		requireInstall(t, e, installBeat(7, "release"), "released")
		assertCanStart(t, e)
	})
}

func assertInstallBlocksStart(t *testing.T, e *Engine) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if ok, why := e.canStartLocked(time.Now()); ok || why != protocol.CodeDeviceBusy {
		t.Fatalf("start initial gate = %t %s", ok, why)
	}
	if ok, why := e.canStartStateLocked(time.Now()); ok || why != protocol.CodeDeviceBusy {
		t.Fatalf("start second gate = %t %s", ok, why)
	}
}

func TestInstallBlocksWorkAfterStartPrecheck(t *testing.T) {
	e := installEngine(t)
	syncRecovery(t, e, readySync())
	// Reproduce the lock drop between Start's first check and acquireWork.
	op, _, err := e.registerOperation("Pstart", "agent", "start")
	if err != nil {
		t.Fatal(err)
	}
	assertCanStart(t, e)
	requireInstall(t, e, installBeat(1, "prepare"), "held")
	if work, busy := e.acquireWork(op, WorkStart); work != nil || busy == nil || busy.Code != protocol.CodeDeviceBusy {
		t.Fatalf("expected busy after precheck: acquired=%t error=%v", work != nil, busy)
	}
	assertInstallBlocksStart(t, e)
	if r, err := e.App(t.Context(), "agent", "Pquery", appFindRequest("", false)); err != nil || r.Error == nil || r.Error.Code != protocol.CodeDeviceBusy {
		t.Fatalf("ordinary work during reservation: %+v %v", r, err)
	}
	requireInstall(t, e, installBeat(1, "release"), "released")
	work, busy := e.acquireWork(&operationState{ID: "Pother", Agent: "agent"}, WorkAppQuery)
	if busy != nil {
		t.Fatal(busy)
	}
	requireInstall(t, e, installBeat(2, "prepare"), "refused")
	e.releaseWork(work)
	requireInstall(t, e, installBeat(2, "prepare"), "refused")
	assertCanStart(t, e)
}

func TestInstallReadDelivery(t *testing.T) {
	e := installEngine(t)
	syncRecovery(t, e, readySync())
	// Both direct and cached find temporarily drop mu for transport delivery.
	for i, p := range []string{"Pcold", "Pcache"} {
		tried := false
		ctx := WithReadDelivery(t.Context(), func() (func(), <-chan struct{}) {
			tried = true
			requireInstall(t, e, installBeat(int64(i+1), "prepare"), "refused")
			return func() {}, nil
		})
		if r, err := e.App(ctx, "agent", p, appFindRequest("", false)); err != nil || r.Error != nil || !tried {
			t.Fatalf("delivery %s: %+v %v", p, r, err)
		}
	}
	requireInstall(t, e, installBeat(3, "prepare"), "held")
	if r, err := e.App(t.Context(), "agent", "Pblocked", appFindRequest("", false)); err != nil || r.Error == nil || r.Error.Code != protocol.CodeDeviceBusy {
		t.Fatalf("cached find while held: %+v %v", r, err)
	}
}

func TestInstallReadFIFO(t *testing.T) {
	e := installEngine(t)
	syncRecovery(t, e, readySync())
	w, err := e.acquireWork(&operationState{ID: "Pwork", Agent: "agent"}, WorkAppQuery)
	if err != nil {
		t.Fatal(err)
	}
	entered, resume := make(chan struct{}), make(chan struct{})
	ctx := WithReadDelivery(t.Context(), func() (func(), <-chan struct{}) {
		close(entered)
		<-resume
		return func() {}, nil
	})
	first := queuedFind(t, e, ctx, "Pfirst")
	second := queuedFind(t, e, t.Context(), "Psecond")
	e.releaseWork(w)
	<-entered
	// No work exists while the head is acquiring a delivery slot.
	req := installBeat(1, "prepare")
	r, apiErr := e.SyncApp(t.Context(), req)
	close(resume)
	if apiErr != nil || r.Install == nil || r.Install.State != "refused" {
		t.Fatalf("FIFO did not exclude install: %+v %v", r, apiErr)
	}
	for _, done := range []<-chan *protocol.Result{first, second} {
		if result := <-done; result == nil || result.Error != nil {
			t.Fatalf("FIFO lost an existing read: %+v", result)
		}
	}
	requireInstall(t, e, installBeat(2, "prepare"), "held")
}
