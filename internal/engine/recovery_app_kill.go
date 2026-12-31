package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgAppKillPlayback          = "Ask the user whether interrupting playback is authorized."
	msgAppKillOwnershipOrShared = "Check ownership and shared resources. Do not force-stop unrelated tasks."
	msgAppKillForeground        = "Check the active task before considering any further action."
	msgAppKillUnconfirmed       = "Check the reported remaining tasks and processes. Do not repeat the stop blindly."
)

// planAppKillRecovery implements maintenance/proposals/agent-recovery/app/kill.md.
// app.list cannot prove PID exit, so kill_unconfirmed always emits check-only C.
func planAppKillRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeKillPlayback:
		return recU(msgAppKillPlayback)
	case protocol.CodeKillNotOwned, protocol.CodeKillTaskElsewhere, protocol.CodeKillProcessShared:
		return recC(msgAppKillOwnershipOrShared)
	case protocol.CodeKillForeground:
		return recC(msgAppKillForeground)
	case protocol.CodeKillUnconfirmed:
		return recC(msgAppKillUnconfirmed)
	}
	if f.Outcome == OutcomeUncertain && f.AppKillHasRemaining {
		return recC(msgAppKillUnconfirmed)
	}
	return nil
}
