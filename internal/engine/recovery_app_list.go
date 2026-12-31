package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgAppListReadFailed = "Verify task ownership before changing any task."
)

// planAppListRecovery implements app/list.md. It never emits L/LP pointing back
// to itself.
func planAppListRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	if f.ErrorCode == "" {
		return nil
	}
	// Reference has no session or is invalid, including when a required ready O
	// is no longer usable (expired, retired, claimed, or missing).
	switch f.ErrorCode {
	case protocol.CodeObservationGone,
		protocol.CodeObservationExpired,
		protocol.CodeObservationRetired,
		protocol.CodeObservationClaimed,
		protocol.CodeNoReadyObservation,
		protocol.CodeOperationUnknown,
		protocol.CodeOperationNotFound,
		protocol.CodeRequestClosed,
		protocol.CodeReferenceNoSession,
		protocol.CodeSessionEnded,
		protocol.CodeSessionExpired,
		protocol.CodeSessionNotFound,
		protocol.CodeStaleScreen:
		return recS(f, "")
	}
	// Task enumeration failure: distinguish proven device barrier (W) from a
	// read failure without device blocking evidence (C).
	if f.ErrorCode == protocol.CodeAppListUnavailable || f.ErrorCode == protocol.CodeDeviceUnavailable {
		if f.LiveManualExecAuth {
			return recU(msgExecAuthManual)
		}
		if f.Rec.AppListDeviceBarrier ||
			f.LiveDeviceUnavailable ||
			f.LiveRecovering ||
			f.LiveLedgerUnavailable ||
			f.LiveControlSyncPending ||
			f.LiveWorkBusy ||
			(f.ErrorCode == protocol.CodeDeviceUnavailable && f.Phase == "admission") {
			return recW(f, "")
		}
		return recC(msgAppListReadFailed)
	}
	if r := planCommonAdmission(f, false); r != nil {
		return r
	}
	return nil
}
