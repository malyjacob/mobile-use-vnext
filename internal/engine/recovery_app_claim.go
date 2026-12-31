package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgAppClaimSourceTask        = "Check the source task on the primary display."
	msgAppClaimMoveNotDispatched = "Verify the source task before attempting a transfer."
	msgAppClaimMoveUnconfirmed   = "Check whether the task arrived before attempting another transfer."
)

// appLifecycleListOrCheck returns L(s) or LP(s) only when the original session
// is still live with a valid resolvable operation ID. Otherwise it preserves the
// controlled verification text as check-message C without switching sessions.
func appLifecycleListOrCheck(f recoveryFacts, scope, msg string) *protocol.Recovery {
	if f.OrigSessionStop {
		return recT()
	}
	if f.OrigSessionLive && f.ObserveTargetP != "" && protocol.ValidOperationReference(f.ObserveTargetP) {
		if scope == protocol.AppScopePrimary {
			return recLP(f, f.ObserveTargetP, msg)
		}
		return recL(f, f.ObserveTargetP, msg)
	}
	return recC(msg)
}

// planAppClaimRecovery implements maintenance/proposals/agent-recovery/app/claim.md.
func planAppClaimRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeTaskNotFound, protocol.CodeTaskAmbiguous, protocol.CodeTaskNotTracked:
		return appLifecycleListOrCheck(f, protocol.AppScopePrimary, msgAppClaimSourceTask)
	case protocol.CodeTaskMoveUnconfirmed:
		if !f.Rec.AppMoveDispatched && !f.Dispatched && (f.Rec.AppMoveNotDispatched || f.Outcome == OutcomeNotExecuted) {
			return appLifecycleListOrCheck(f, protocol.AppScopePrimary, msgAppClaimMoveNotDispatched)
		}
		return appLifecycleListOrCheck(f, protocol.AppScopeSession, msgAppClaimMoveUnconfirmed)
	default:
		return nil
	}
}
