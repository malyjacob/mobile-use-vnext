package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgAppCloseBorrowed    = "Ask the user whether closing the borrowed task is authorized."
	msgAppCloseCapacity    = "Narrow the target to the intended task."
	msgAppCloseUnconfirmed = "Check which tasks remain before attempting any further close."
)

// planAppCloseRecovery implements maintenance/proposals/agent-recovery/app/close.md.
func planAppCloseRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeCloseBorrowed:
		return recU(msgAppCloseBorrowed)
	case protocol.CodeAppCapacity:
		return recR(msgAppCloseCapacity)
	case protocol.CodeAppTaskUnconfirmed:
		return appLifecycleListOrCheck(f, protocol.AppScopeSession, msgAppCloseUnconfirmed)
	}
	if f.AppCloseIncomplete {
		return appLifecycleListOrCheck(f, protocol.AppScopeSession, msgAppCloseUnconfirmed)
	}
	return nil
}
