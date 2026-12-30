package engine

import (
	"encoding/json/v2"
	"fmt"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDiagnoseDetachedAndPrivate(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	e := h.engine
	const marker = "do_not_project_private_content"
	for range 2 {
		e.Notify("agent", "Pmsg", &p.NotifyRequest{Title: marker, Message: marker})
	}
	e.Keepalive("agent", "Pkeep", &p.KeepaliveRequest{Reference: first.OperationID})
	e.Status("agent", first.Observation.ID)
	e.Inspect("agent", &p.InspectRequest{Reference: first.Observation.ID, Ref: "n1"})
	for _, id := range []string{"", "Pmsg", "Pkeep", first.Observation.ID} {
		d := diagnosisForTest(t, e, id)
		b, err := p.JSON(d)
		if err != nil || strings.Contains(string(b), marker) {
			t.Fatal("invalid or private diagnosis", err)
		}
		if id == "" && (d.Window.Operations.Total != 3 || d.Window.Tools["notify"] != 1 || d.Window.Tools["keepalive"] != 1) {
			t.Fatal(d.Window)
		}
	}
}
func TestDiagnoseSameIDAndEviction(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	e := h.engine
	obs, err := e.Observe(t.Context(), "agent", "Psource", &p.ObserveRequest{Reference: start.Observation.ID})
	if err != nil || obs.Observation == nil {
		t.Fatal("observe")
	}
	id := obs.Observation.ID
	e.mu.Lock()
	e.cfg.MaxOperations = 2
	op, _, _ := e.registerOperationLocked("Ptemporary", "agent", "act", true)
	e.finishOperationLocked(op, "not_executed", "admission", p.Invalid("private"))
	op, _, _ = e.registerOperationLocked("Psource", "agent", "act", true)
	e.finishOperationLocked(op, "not_executed", "admission", p.Invalid("private"))
	e.mu.Unlock()
	for _, detail := range []bool{false, true} {
		v, _ := e.Diagnose("agent", &p.DiagnoseRequest{Reference: id, HasRef: true, Detail: detail})
		src := v.Diagnosis.Record.Source
		if src.OperationID != "Psource" || src.Retained == nil || *src.Retained {
			t.Fatal("resurrected source", src)
		}
	}
	e.mu.Lock()
	delete(e.observations, start.Observation.ID)
	e.mu.Unlock()
	if d := diagnosisForTest(t, e, start.OperationID); d.Record.Tree == nil || *d.Record.Observation.Retained {
		t.Fatal("lost original publication")
	}
	if diagnosisForTest(t, e, start.Observation.ID).Coverage != "record_unavailable" {
		t.Fatal("evicted O visible")
	}
}
func TestDiagnoseSnapshotStop(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	e := h.engine
	var f diagStream
	for i := range 8193 {
		f.add(uint64(i), 1, 8192)
	}
	q := diagnosisQuery{now: time.Now(), detail: true, d: &p.DiagnosisView{}}
	e.mu.Lock()
	e.session.diagnostics.streams["all"] = f
	q.windowLocked(e, "agent")
	e.mu.Unlock()
	// Keep the roots alive without running quantiles until STOP acknowledges.
	resume := make(chan struct{})
	done := make(chan struct{})
	go func() { defer close(done); <-resume; q.projectWindow(); trimDiagnosisBudget(q.d, maxDiagnosisBytes) }()
	r := h.sync(nil, &p.AppStopPending{Seq: 1, Reason: "user_stop"})
	close(resume)
	if r.Stop == nil || r.Stop.Seq != 1 {
		t.Fatal("missing STOP")
	}
	<-done
	if q.d.Window.PerformanceMS.OverflowCount != 1 {
		t.Fatal("lost root")
	}
}
func TestDiagnoseWorstCaseBudget(t *testing.T) {
	a := newDiagLedger()
	now := time.Now()
	q := diagnosisQuery{d: &p.DiagnosisView{Summary: "x", Coverage: "own_records", Window: &p.DiagnosisWindow{Stats: p.DiagnosisStats{Coverage: "retained_records"}}}, detail: true}
	for i := range 48 {
		id := fmt.Sprintf("P%063d", i)
		op := &operationState{Kind: "act", ID: id, CreatedAt: now, FinishedAt: now.Add(time.Second), State: OperationFinished, Phase: "post_observation_failed", ActAction: "text", Outcome: "uncertain", Error: &p.Error{Code: p.CodeDeviceBusy}, Warnings: []p.WarningView{{Code: "action_completion_unknown"}, {Code: "text_enter_newline", Stage: "submit", Reason: "newline_inserted"}}}
		a.finish(op)
		if i < 8 {
			q.d.Schedule = append(q.d.Schedule, p.DiagnosisSchedule{OperationID: id, Tool: "app.find", CacheHit: new(false), QueueDepth: 6, EnqueueSeq: 1, AcquireSeq: 2, ReleaseSeq: 3, WaitMS: 45000})
		}
	}
	for i := range a.stages {
		a.stages[i].add(123456789012345, 5, 8192)
	}
	q.ledger = *a
	q.projectWindow()
	w := q.d.Window
	w.Events = nil
	for i := range 16 {
		w.Events = append(w.Events, p.DiagnosisRepresentative{OperationID: fmt.Sprintf("P%063d", i), Tool: "act", Action: "long_press", Kind: "warning", Code: "text_readback_mismatch", Reason: "suspected_decorated_prefix", ElapsedMS: new(^uint64(0)), Count: ^uint64(0), At: q.time(now)})
	}
	for _, tool := range []string{"app", "end", "keepalive", "notify", "observe", "shell", "snap", "start", "wait_for", "watch"} {
		w.Performance = append(w.Performance, p.DiagnosisMetric{Tool: tool, Count: 1, Avg: new(uint64(1)), P50: new(uint64(1)), P95: new(uint64(1)), Max: new(uint64(1))})
	}
	for _, rows := range [][]p.DiagnosisMetric{w.Performance, q.d.Stages} {
		for i := range rows {
			m := &rows[i]
			m.P50 = nil
			m.P95 = nil
			m.Count = 1000000
			m.OverflowCount = 990000
			m.MetricLimited = true
			m.Max = new(uint64(9000000000000))
			m.P50LowerMS = new(uint64(1000000000000))
			m.P50UpperMS = m.Max
			m.P95LowerMS = m.P50LowerMS
			m.P95UpperMS = m.Max
			if m.Name != "" {
				m.Calls = 2000000
			}
		}
	}
	for i := range q.d.Timeline {
		line := &q.d.Timeline[i]
		line.WaitTrigger = "timeout"
		line.Condition = "unmet"
		line.ObservationStatus = "partial"
		line.WarningCodes = []string{"text_readback_mismatch", "action_assumed", "text_focus_conflict", "text_enter_newline", "action_completion_unknown"}
	}
	before, err := p.JSON(q.d)
	if err != nil || len(before) <= maxDiagnosisBytes {
		t.Fatalf("fixture %d %v", len(before), err)
	}
	trimDiagnosisBudget(q.d, maxDiagnosisBytes)
	b, err := p.JSON(q.d)
	if err != nil || len(b) > maxDiagnosisBytes || !q.d.Truncated || len(q.d.Schedule) >= 8 || json.Unmarshal(b, &p.DiagnosisView{}) != nil {
		t.Fatal("budget", len(b), err)
	}
	t.Logf("budget %d -> %d", len(before), len(b))
}
func TestDiagnoseConcurrentRootMemory(t *testing.T) {
	var a diagLedger
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	for i := range a.stages {
		for j := range 8192 {
			a.stages[i].add(uint64(j), 1, 8192)
		}
	}
	var roots []diagLedger
	for i := range 32 {
		roots = append(roots, a.clone())
		for j := range a.stages {
			a.stages[j].add(uint64(i), 1, 8192)
		}
	}
	runtime.ReadMemStats(&m1)
	runtime.KeepAlive(roots)
	t.Logf("9 saturated stages, 32 snapshots, heap delta %d bytes", int64(m1.HeapAlloc)-int64(m0.HeapAlloc))
}
