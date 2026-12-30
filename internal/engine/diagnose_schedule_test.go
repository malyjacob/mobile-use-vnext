package engine

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestDiagnoseScheduleApp(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	for _, tc := range []struct {
		id, tool string
		req      *protocol.AppRequest
		hit      *bool
	}{
		{"Pcold", "app.find", appFindRequest("private", true), new(false)},
		{"Phot", "app.find", appFindRequest("", false), new(true)},
		{"Plist", "app.list", appListRequest(first.Observation), nil},
	} {
		v, err := h.engine.App(t.Context(), "agent", tc.id, tc.req)
		if err != nil || v.Error != nil {
			t.Fatalf("%s failed: %v %+v", tc.id, err, v)
		}
		raw, encErr := protocol.JSON(diagnosisForTest(t, h.engine, tc.id))
		var decoded protocol.DiagnosisView
		if encErr != nil || json.Unmarshal(raw, &decoded) != nil || len(decoded.Schedule) != 1 {
			t.Fatalf("%s invalid schedule: %s", tc.id, raw)
		}
		item := decoded.Schedule[0]
		if item.Tool != tc.tool || item.OperationID != tc.id || (item.CacheHit == nil) != (tc.hit == nil) || tc.hit != nil && *item.CacheHit != *tc.hit {
			t.Fatalf("%s: %+v", tc.id, item)
		}
		if tc.hit != nil && *tc.hit {
			if item.AcquireSeq != 0 || item.ReleaseSeq != 0 {
				t.Fatalf("cache used work: %+v", item)
			}
		} else if item.AcquireSeq == 0 || item.ReleaseSeq <= item.AcquireSeq {
			t.Fatalf("missing work: %+v", item)
		}
	}
}

func TestDiagnoseScheduleQueuedFindCancellation(t *testing.T) {
	e := newHarness(t).engine
	work := &workState{OperationID: "Pbusy", Kind: WorkAct}
	e.mu.Lock()
	e.work = work
	e.mu.Unlock()
	defer e.releaseWork(work)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := queuedFind(t, e, ctx, "Pqueued")
	queued := diagnosisForTest(t, e, "Pqueued").Schedule
	if len(queued) != 1 || queued[0].Tool != "app.find" || queued[0].CacheHit == nil ||
		*queued[0].CacheHit || queued[0].QueueDepth != 1 || queued[0].EnqueueSeq == 0 || queued[0].AcquireSeq != 0 {
		t.Fatalf("queued find: %+v", queued)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled find still waiting")
	}
	exit := diagnosisForTest(t, e, "Pqueued").Schedule[0]
	if exit.ExitSeq <= queued[0].EnqueueSeq || exit.ExitReason != "cancelled" || exit.AcquireSeq != 0 || queued[0].ExitSeq != 0 {
		t.Fatalf("queued: %+v, exit: %+v", queued, exit)
	}
}

func TestDiagnoseScheduleTransitions(t *testing.T) {
	e := &Engine{operations: map[string]*operationState{}}
	now := time.Now()
	write := &operationState{ID: "Pwrite", Kind: WorkAct, Agent: "agent"}
	read := &operationState{ID: "Pread", Kind: WorkWatch, Agent: "agent"}
	other := &operationState{ID: "Pother", Kind: WorkSnap, Agent: "other"}
	e.mu.Lock()
	for _, op := range []*operationState{write, read, other} {
		e.operations[op.ID] = op
	}
	e.scheduleAcquireLocked(write, now)
	e.scheduleEnqueueLocked(read, 1, now)
	e.scheduleEnqueueLocked(other, 2, now)
	waiting := read.schedule.snapshot(now.Add(9 * time.Millisecond))
	e.scheduleReleaseLocked(write)
	e.scheduleAcquireLocked(read, now.Add(13*time.Millisecond))
	e.scheduleReleaseLocked(read)
	e.scheduleExitLocked(read, "cancelled", now)
	e.scheduleExitLocked(other, "cancelled", now.Add(time.Second))
	e.scheduleAcquireLocked(other, now)
	e.mu.Unlock()
	if waiting.WaitMS != 9 || waiting.AcquireSeq != 0 {
		t.Fatalf("waiting: %+v", waiting)
	}
	own := diagnosisForTest(t, e, "")
	if len(own.Schedule) != 2 || len(diagnosisForTest(t, e, other.ID).Schedule) != 0 {
		t.Fatalf("scope: %+v", own)
	}
	r, w := own.Schedule[0], own.Schedule[1]
	if !(w.AcquireSeq < r.EnqueueSeq && r.EnqueueSeq < w.ReleaseSeq && w.ReleaseSeq < r.AcquireSeq && r.AcquireSeq < r.ReleaseSeq) || r.WaitMS != 13 || r.ExitSeq != 0 {
		t.Fatalf("order: %+v", own.Schedule)
	}
	foreign, _ := e.Diagnose("other", &protocol.DiagnoseRequest{Detail: true})
	exit := foreign.Diagnosis.Schedule[0]
	if exit.ExitSeq <= r.ReleaseSeq || exit.AcquireSeq != 0 || exit.WaitMS != 1000 || exit.ExitReason != "cancelled" {
		t.Fatalf("exit: %+v", exit)
	}
}

func TestDiagnoseScheduleLimit(t *testing.T) {
	e := &Engine{operations: map[string]*operationState{}}
	e.mu.Lock()
	for i := 0; i < 10; i++ {
		op := &operationState{ID: fmt.Sprintf("P%d", i), Kind: WorkSnap, Agent: "agent"}
		e.operations[op.ID] = op
		e.scheduleAcquireLocked(op, time.Now())
		e.scheduleReleaseLocked(op)
	}
	e.mu.Unlock()
	e.session = &sessionState{State: SessionActive, Mode: "virtual", Origin: "Pnew", Agent: "agent", StartedAt: time.Now()}
	d := diagnosisForTest(t, e, "")
	if d.Truncated || len(d.Schedule) != 8 || d.Schedule[0].OperationID != "P9" || d.Schedule[7].OperationID != "P2" || len(diagnosisForTest(t, e, "P0").Schedule) != 1 {
		t.Fatalf("limit: %+v", d)
	}
	d.Timeline = []protocol.DiagnosisEvent{{At: "2026-12-30T00:00:00Z", Tool: "snap", OperationID: "P1", Retained: new(true)}}
	raw, _ := protocol.JSON(d)
	trimDiagnosisBudget(d, len(raw)-1)
	if !d.Truncated || len(d.Schedule) != 7 || d.Schedule[6].OperationID != "P3" || len(d.Timeline) != 1 {
		t.Fatalf("budget: %+v", d)
	}
}
