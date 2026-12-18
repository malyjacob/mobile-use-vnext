package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Warning facts are bounded and refer exclusively to the request observation.
func cloneWarnings(in []protocol.WarningView) []protocol.WarningView {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.WarningView, len(in))
	for i, w := range in {
		out[i] = w
		out[i].Refs = append([]string(nil), w.Refs...)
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
			if len(out) == 2 {
				continue
			}
			out = append(out, protocol.WarningView{Code: w.Code})
			at = len(out) - 1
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
