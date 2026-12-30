package engine

import (
	"fmt"
	"slices"
	"testing"
	"time"

	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func BenchmarkDiagnoseSnapshot(b *testing.B) {
	for _, count := range []int{0, 256, 512, 8193} {
		now := time.Now()
		s := &sessionState{Mode: "virtual", State: SessionActive, Epoch: 1, Origin: "Pstart", StartedAt: now, Agent: "agent", diagnostics: newDiagLedger()}
		e := &Engine{session: s, operations: map[string]*operationState{}, startedAt: now}
		for i := range count {
			op := &operationState{ID: fmt.Sprintf("P%d", i), Agent: "agent", Kind: "observe", State: OperationFinished, Phase: "finished", CreatedAt: now, FinishedAt: now.Add(time.Duration(i) * time.Millisecond)}
			op.bindDiagnosis(s)
			op.diag.registration = uint64(i + 1)
			e.sealDiagnosisLocked(op)
			if i >= count-256 {
				e.operations[op.ID] = op
			}
		}
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			b.ReportAllocs()
			var held time.Duration
			for b.Loop() {
				q := diagnosisQuery{now: now, d: &p.DiagnosisView{Issues: []p.DiagnosisIssue{}}, detail: true}
				e.mu.Lock()
				start := time.Now()
				q.windowLocked(e, "agent")
				held += time.Since(start)
				e.mu.Unlock()
				q.projectWindow()
				trimDiagnosisBudget(q.d, maxDiagnosisBytes)
			}
			b.ReportMetric(float64(held.Nanoseconds())/float64(b.N), "ns/lock")
		})
	}
}
func TestDiagnoseStageTotalsAndTimeouts(t *testing.T) {
	a := newDiagLedger()
	for i, c := range []string{"unmet", "met", "unknown", ""} {
		op := &operationState{ID: fmt.Sprintf("P%d", i), Kind: "wait_for", State: OperationFinished, Wait: &p.WaitResult{Trigger: "timeout", Condition: c, ElapsedMS: 8026}}
		if i < 2 {
			op.diag.stages[stageCapture] = diagStage{duration: time.Duration(i+1) * time.Second, calls: uint64(i + 2)}
		}
		a.finish(op)
	}
	q := diagnosisQuery{ledger: *a, detail: true, d: &p.DiagnosisView{Window: &p.DiagnosisWindow{}}}
	q.projectWindow()
	if a.wait != (p.DiagnosisWaitCounts{Total: 4, Timeout: 4, TimeoutMet: 1, TimeoutUnmet: 1, TimeoutUnknown: 1, TimeoutUnspecified: 1}) || a.ops.Errors != 0 || len(q.d.Issues) != 0 {
		t.Fatal("timeout classified as failure")
	}
	if len(q.d.Stages) != 2 || q.d.Stages[0].Calls != 5 || q.d.Stages[0].Count != 2 || *q.d.Stages[0].Avg != 1500 || *q.d.Stages[1].Avg != 8026 {
		t.Fatal(q.d.Stages)
	}
}
func TestDiagnoseStopComparison(t *testing.T) {
	for _, n := range []int{0, 8193} {
		var f diagStream
		for i := range n {
			f.add(uint64(i), 1, 8192)
		}
		var samples []time.Duration
		for range 21 {
			e := New(Config{}, nil, nil, nil, nil, nil)
			s := &sessionState{State: SessionActive, Agent: "agent", Origin: "P1", Epoch: 1, StartedAt: time.Now(), diagnostics: newDiagLedger()}
			e.session = s
			s.diagnostics.streams["all"] = f
			e.mu.Lock()
			start := time.Now()
			e.revokeSessionLocked("user_stop", start)
			samples = append(samples, time.Since(start))
			e.mu.Unlock()
			if s.State != SessionEnded {
				t.Fatal("no revocation")
			}
		}
		slices.Sort(samples)
		t.Logf("keys=%d revoke median=%s", n, samples[10])
	}
}
