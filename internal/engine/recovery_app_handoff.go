package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgAppHandoffSourceTask        = "Check the session task and its ownership."
	msgAppHandoffMoveNotDispatched = "Check the source task before attempting a handoff."
	msgAppHandoffMoveUnconfirmed   = "Check whether the task reached the primary display."
)

// planAppHandoffRecovery implements maintenance/proposals/agent-recovery/app/handoff.md.
func planAppHandoffRecovery(f recoveryFacts) *protocol.Recovery {
	if f.Outcome == OutcomeExecuted && f.ErrorCode == "" {
		// Non-success foreground_restore on a confirmed handoff omits recovery.
		return nil
	}
	switch f.ErrorCode {
	case protocol.CodeTaskNotFound, protocol.CodeTaskAmbiguous, protocol.CodeTaskNotTracked:
		return appLifecycleListOrCheck(f, protocol.AppScopeSession, msgAppHandoffSourceTask)
	case protocol.CodeTaskMoveUnconfirmed:
		if !f.Rec.AppMoveDispatched && !f.Dispatched && (f.Rec.AppMoveNotDispatched || f.Outcome == OutcomeNotExecuted) {
			return appLifecycleListOrCheck(f, protocol.AppScopeSession, msgAppHandoffMoveNotDispatched)
		}
		return appLifecycleListOrCheck(f, protocol.AppScopePrimary, msgAppHandoffMoveUnconfirmed)
	default:
		return nil
	}
}
