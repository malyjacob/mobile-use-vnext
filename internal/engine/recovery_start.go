package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English messages for start recovery (start.md).
const (
	msgStartOwnActive             = "Check whether the existing session is suitable for the current task."
	msgStartOtherAgent            = "Wait for the device to become available."
	msgStartPrimaryDisplayMissing = "Ask the user to check the selected display mode in the control app."
	msgStartCleanupPending        = "Check the previous session's cleanup state."
	msgStartFirstObsTreeTooLarge  = "Inspect the current screen visually. Input requires a ready observation."
)

// planStartRecovery implements start.md.
func planStartRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}

	if f.ErrorCode == protocol.CodeSessionExists {
		if f.SessionOwnAgent {
			if f.SessionActive && f.ObserveTargetP != "" {
				return recO(f, f.ObserveTargetP, msgStartOwnActive)
			}
			return recS(f, "")
		}
		return recS(f, msgStartOtherAgent)
	}

	// On start, device_busy always waits with W even when b is known.
	if f.ErrorCode == protocol.CodeDeviceBusy {
		return recW(f, "")
	}

	switch f.ErrorCode {
	case "control_sync_pending", protocol.CodeRecovering, "recovery_pending":
		return recW(f, "")
	case "no_display_recorded":
		return recU(msgStartPrimaryDisplayMissing)
	}

	switch f.Rec.StartFailureReason {
	case startReasonPrimaryDisplayMissing:
		return recU(msgStartPrimaryDisplayMissing)
	case startReasonLogicalSizeFailed, startReasonPreCreateLedgerFailed, startReasonCreateNotDispatched:
		return recS(f, "")
	case startReasonFirstObsControlUI:
		return recU(msgVirtualControlUI)
	case startReasonFirstObsEnded:
		return recS(f, "")
	}

	if f.Phase == "first_observation_failed" {
		if f.Rec.ObsErrorCode == protocol.CodeControlUI {
			return recU(msgVirtualControlUI)
		}
		if f.OrigSessionEnded {
			return recS(f, "")
		}
		if f.Rec.ObsErrorCode == protocol.CodeTreeTooLarge {
			return recF(f, f.SnapTargetRef, msgStartFirstObsTreeTooLarge)
		}
		return recO(f, f.ObserveTargetP, "")
	}

	if f.ErrorCode == protocol.CodeDisplayCreate {
		if f.Outcome == OutcomeUncertain &&
			f.OrigSessionEnded &&
			f.CleanupState == protocol.CleanupPending &&
			f.CleanupPendingOpID != "" {
			return recB(f, f.CleanupPendingOpID, msgStartCleanupPending)
		}
		return recS(f, "")
	}

	if f.ErrorCode == protocol.CodeDisplayUnavailable {
		return recS(f, "")
	}

	if f.ErrorCode == "" {
		return nil
	}

	return planCommonAdmission(f, false)
}
