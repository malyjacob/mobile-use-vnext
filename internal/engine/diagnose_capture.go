package engine

import (
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"time"
)

// The original publication gate and e.mu protect both sides of the link.
func (e *Engine) commitDiagnosisFrameLocked(work *workState, o, prev *observationState, f *diagFrame) {
	op := e.operations[work.OperationID]
	if op == nil || op.State != OperationRunning || op.Agent != o.Agent {
		return
	}
	if prev != nil && e.current == prev && prev.SessionEpoch == o.SessionEpoch && prev.DisplayGeneration == o.DisplayGeneration && f.comparison != nil {
		f.tree.Previous = prev.ID
	} else {
		f.comparison = nil
		f.identity = nil
	}
	o.source = p.DiagnosisSource{OperationID: op.ID, Tool: op.Kind, Action: diagActionOf(op)}
	o.sourceSeq = op.diag.registration
	o.frame = f
	op.diag.frame = f
}
func (e *Engine) diagnosisFailure(op *operationState, o *p.Observation) {
	if o == nil || o.Error == nil || o.ID != "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if op.State == OperationRunning && op.diag.frame == nil {
		op.diag.frame = &diagFrame{obs: p.DiagnosisObservation{Status: "failed", Error: o.Error.Code}}
	}
}
func (e *Engine) recordStage(work *workState, i int, elapsed time.Duration) {
	if work == nil || elapsed < 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.work != work {
		return
	}
	op := e.operations[work.OperationID]
	if op == nil || op.State != OperationRunning {
		return
	}
	v := &op.diag.stages[i]
	v.calls++
	v.duration += elapsed
}
func (e *Engine) finishStage(work *workState, i int, started time.Time) {
	e.recordStage(work, i, time.Since(started))
}
