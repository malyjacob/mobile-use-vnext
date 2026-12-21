package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Warning facts are bounded and refer exclusively to the request observation.
func cloneWarningInt(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func cloneWarning(w protocol.WarningView) protocol.WarningView {
	out := w
	out.Refs = append([]string(nil), w.Refs...)
	out.ExpectedLen = cloneWarningInt(w.ExpectedLen)
	out.ActualLen = cloneWarningInt(w.ActualLen)
	return out
}

func cloneWarnings(in []protocol.WarningView) []protocol.WarningView {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.WarningView, len(in))
	for i, w := range in {
		out[i] = cloneWarning(w)
	}
	return out
}

func mergeWarnings(dst, src []protocol.WarningView) []protocol.WarningView {
	out := cloneWarnings(dst)
	for _, w := range src {
		at := -1
		for i := range out {
			if out[i].Code == w.Code {
				at = i
				break
			}
		}
		if at < 0 {
			if len(out) >= protocol.MaxWarnings {
				continue
			}
			out = append(out, cloneWarning(w))
			at = len(out) - 1
		} else {
			if out[at].Stage == "" {
				out[at].Stage = w.Stage
			}
			if out[at].Reason == "" {
				out[at].Reason = w.Reason
			}
			if out[at].ExpectedLen == nil {
				out[at].ExpectedLen = cloneWarningInt(w.ExpectedLen)
			}
			if out[at].ActualLen == nil {
				out[at].ActualLen = cloneWarningInt(w.ActualLen)
			}
		}
		for _, ref := range w.Refs {
			found := false
			for _, old := range out[at].Refs {
				if old == ref {
					found = true
					break
				}
			}
			if !found && len(out[at].Refs) < 3 {
				out[at].Refs = append(out[at].Refs, ref)
			}
		}
	}
	return out
}

func terminalWarnings(op *operationState) []protocol.WarningView {
	if op == nil || op.State != OperationFinished {
		return nil
	}
	switch op.Outcome {
	case OutcomeExecuted, OutcomeUncertain, OutcomePartial:
		return cloneWarnings(op.Warnings)
	}
	return nil
}

// Called only while committing a terminal, including a deadline freeze. A
// pending primitive has entered the existing may-dispatch gate; its receipt
// can no longer rewrite a frozen operation.
func finishWarningsLocked(op *operationState) {
	switch op.Outcome {
	case OutcomeExecuted, OutcomeUncertain, OutcomePartial:
		op.Warnings = mergeWarnings(op.Warnings, op.PendingWarnings)
	default:
		op.Warnings = nil
	}
	op.PendingWarnings = nil
}

// First responses may have been constructed before finishOperation. Project
// only after that commit, using exactly the same snapshot as status/replay.
func (e *Engine) applyTerminalWarnings(op *operationState, result **protocol.Result) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if *result != nil {
		(*result).Warnings = terminalWarnings(op)
	}
}

func (e *Engine) setDispatchWarnings(work *workState, warnings []protocol.WarningView) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if work != nil {
		work.dispatchWarnings = cloneWarnings(warnings)
	}
}

// recordOperationWarning appends one runtime warning to a still-running
// authorized operation in a short lock. A frozen or revoked operation never
// accepts a late warning.
func (e *Engine) recordOperationWarning(work *workState, op *operationState, warning protocol.WarningView) bool {
	if op == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if op.State != OperationRunning || e.work != work ||
		!e.workAuthorizedLocked(work, time.Now()) || work.Ctx.Err() != nil ||
		!e.textStageAuthorizedLocked(work) {
		return false
	}
	op.Warnings = mergeWarnings(op.Warnings, []protocol.WarningView{warning})
	return true
}
