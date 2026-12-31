package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// planKeepaliveRecovery implements keepalive.md.
func planKeepaliveRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	if f.ErrorCode == "" {
		return nil
	}
	if f.ErrorCode == protocol.CodeReferenceNoSession &&
		f.SessionStarting && f.SessionOwnAgent &&
		f.SessionStartOpRunning && f.SessionStartOpID != "" {
		return recB(f, f.SessionStartOpID, "")
	}
	return planCommonAdmission(f, false)
}
