package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// planStatusRecovery implements all three decision tables in status.md:
// self, operation (P), and observation (O).
func planStatusRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.StatusView {
	case "self":
		return planStatusSelfRecovery(f)
	case "operation":
		return planStatusOperationRecovery(f)
	case "observation":
		return planStatusObservationRecovery(f)
	default:
		return nil
	}
}

// canEscalateTransientToUser enforces status.md line 36: control_sync_pending
// and device_unavailable may escalate to user only when waiting the same
// transient state continuously for at least 3000ms and the budget is exhausted.
func canEscalateTransientToUser(f recoveryFacts) bool {
	if !f.StatusWaited || !f.StatusWaitExhausted || f.StatusChanged {
		return false
	}
	threshold := time.Duration(protocol.RecommendedSelfStatusWaitMS) * time.Millisecond
	if f.StatusWaitMS < protocol.RecommendedSelfStatusWaitMS {
		return false
	}
	if f.StatusElapsed > 0 && f.StatusElapsed < threshold {
		return false
	}
	return true
}

func planStatusSelfRecovery(f recoveryFacts) *protocol.Recovery {
	// Confirmed live user STOP (or a STOP observed during this wait) takes
	// precedence. Old retired session STOP history does not set LiveUserStop
	// and therefore never overrides CanStart == true.
	if f.LiveUserStop || f.BlockingCode == protocol.CodeStopped {
		return recT()
	}
	if f.CanStart {
		return nil
	}

	switch f.BlockingCode {
	case protocol.CodeSessionExists:
		if f.SessionOwnAgent {
			return nil
		}
		return recC(msgStatusOtherSession)

	case protocol.CodeDeviceLocked:
		return recU(msgDeviceLocked)
	case protocol.CodeDeviceNotAwake:
		return recU(msgDeviceNotInteractive)
	case protocol.CodeModeNotSelected:
		return recU(msgModeNotSelected)
	case protocol.CodeStopUnavailable:
		return recU(msgStopUnavailable)
	case protocol.CodeControlUnavailable:
		return recU(msgControlUnavailable)
	case "ledger_corrupt":
		return recU(msgLedgerCorrupt)
	case protocol.CodeControlUI:
		return recU(msgVirtualControlUI)

	case protocol.CodeDeviceBusy, "shell_pending":
		if !f.StatusWaited {
			return recW(f, "")
		}
		return recC(msgStatusWorkWaited)

	case protocol.CodeRecovering, "recovery_pending":
		if !f.StatusWaited {
			return recW(f, "")
		}
		return recC(msgStatusRecoveryWaited)

	case "control_sync_pending":
		if !f.StatusWaited {
			return recW(f, "")
		}
		if canEscalateTransientToUser(f) {
			return recU(msgStatusControlSyncUser)
		}
		return recC(msgStatusShortWaitTransition)

	case protocol.CodeDeviceUnavailable:
		if f.LiveManualExecAuth {
			return recU(msgExecAuthManual)
		}
		if !f.StatusWaited {
			return recW(f, "")
		}
		if f.LiveDeviceInitializing {
			if canEscalateTransientToUser(f) {
				return recC(msgStatusDeviceInitWaited)
			}
			return recC(msgStatusShortWaitTransition)
		}
		if canEscalateTransientToUser(f) {
			return recU(msgExecAuthManual)
		}
		return recC(msgStatusShortWaitTransition)

	case "ledger_unavailable":
		if f.LiveLedgerAdvancing {
			if !f.StatusWaited {
				return recW(f, "")
			}
			return recC(msgStatusLedgerAdvancing)
		}
		return recU(msgStatusLedgerUser)

	default:
		return nil
	}
}

func planStatusOperationRecovery(f recoveryFacts) *protocol.Recovery {
	// Rule 2 exception for closed-before-admission (OpFound is false, but
	// closedKnown proves the operation was never admitted).
	if f.RequestClosed && f.RequestClosedNotAdmitted {
		if f.OrigSessionStop {
			return recT()
		}
		return nil
	}

	// Rule 1: target P itself is unresolvable (operation_unknown / not_found),
	// including evicted records without unadmitted proof.
	if !f.OpFound {
		if f.OrigSessionStop {
			return recT()
		}
		return recC(msgStatusUnknownOp)
	}

	// Rule 3: running (including phase "queued").
	if f.OpState == OperationRunning {
		if f.OrigSessionStop {
			return recT()
		}
		if f.StatusWaited {
			return recC(msgStatusRunningWaited)
		}
		return recB(f, f.OpID, "")
	}

	// Rule 4: end_refused_borrowed delegates to end rules without cleanup.
	if f.ErrorCode == protocol.CodeEndBorrowed {
		return planEndRecovery(f)
	}

	normalExplicitEnd := f.OrigTool == "end" && f.ErrorCode == "" && (f.Phase == "ended" || f.Outcome == OutcomeExecuted)

	// Rule 5: finished with associated cleanup.pending (not end_refused_borrowed).
	// Confirmed user STOP still outputs T per contract.md step 2 & status.md
	// (except normal explicit end itself).
	if f.CleanupState == protocol.CleanupPending {
		if f.OrigSessionStop && !normalExplicitEnd {
			return recT()
		}
		if f.StatusWaited {
			return recC(msgStatusCleanupWaited)
		}
		targetOp := f.OpID
		if !protocol.ValidOperationReference(targetOp) {
			targetOp = f.CleanupPendingOpID
		}
		return recB(f, targetOp, "")
	}

	// Rule 6: original session ended, switched, or unprovable for an op that
	// once belonged to a session.
	if f.OrigSessionHadSession && !f.OrigSessionLive {
		if f.OrigSessionStop && !normalExplicitEnd {
			return recT()
		}
		if f.Outcome == OutcomeUncertain || f.Outcome == OutcomePartial {
			return recC(msgStatusVerifyPrevEffect)
		}
		if f.ErrorCode == "" {
			// Normal completion on an ended session; unconfirmed cleanup alone
			// never triggers a query.
			return nil
		}
		// Error result on an ended session falls through to Rule 7 so original
		// tool rules can handle it without stale O/P references.
	}

	// Rule 7: original result still has an error, unverified effect, warnings,
	// or unrecovered missing observation / failed burst / incomplete app op.
	needsToolRecovery := f.OrigSessionStop ||
		f.ErrorCode != "" ||
		f.Outcome == OutcomeUncertain ||
		f.Outcome == OutcomePartial ||
		f.Rec.ObsErrorCode != "" ||
		(f.Rec.ImageRequested && f.Rec.ImageErrorCode != "") ||
		len(f.Warnings) > 0 ||
		(f.WaitCondition == protocol.WaitConditionUnknown && f.Rec.WaitEmptyTree) ||
		f.Phase == "post_observation_failed" ||
		f.Phase == "work_deadline" ||
		f.Phase == "executed_revoked" ||
		f.ActWatchFailed ||
		f.AppCloseIncomplete ||
		f.AppKillHasRemaining
	if needsToolRecovery {
		r := planOperationRecoveryForStatus(f, f.OrigTool)
		if r != nil && r.Action == protocol.RecoveryActionRetry {
			return nil
		}
		return r
	}

	// Rule 8: normal completion expected to deliver O, original session live,
	// no current effective O, and no other in-flight work or claim.
	if isObsDeliveringOperation(f.OrigTool, f.AppKind) &&
		f.ErrorCode == "" &&
		f.Outcome != OutcomeUncertain &&
		f.Outcome != OutcomePartial &&
		f.OrigSessionLive &&
		!f.HasCurrentEffectiveO &&
		!f.AnyInFlightWorkOrClaim {
		return recO(f, f.ObserveTargetP, "")
	}

	// Rule 9: all other normal completions, insufficient info, or existing
	// effective O omit recovery.
	return nil
}

func planStatusObservationRecovery(f recoveryFacts) *protocol.Recovery {
	if !f.ObsFound {
		return recS(f, msgStatusObsNotFound)
	}
	if f.ObsSessionStop {
		return recT()
	}

	switch f.ObsState {
	case protocol.InputStateEffective:
		return nil

	case protocol.InputStateExpired, protocol.InputStateRetired:
		if f.ObsSessionActive {
			return recO(f, f.ObserveTargetP, "")
		}
		if f.ObsSessionEnded {
			if f.ObsCleanupPending && f.ObsCleanupOpID != "" {
				return recB(f, f.ObsCleanupOpID, "")
			}
			if f.ObsSessionReason == "client_end" {
				return nil
			}
			return recS(f, "")
		}
		return nil

	case protocol.InputStateClaimed:
		if f.ClaimingOpID != "" {
			return recB(f, f.ClaimingOpID, "")
		}
		return recC(msgObsClaimedNoEvidence)

	case protocol.InputStateRevoked:
		if f.ObsCleanupPending && f.ObsCleanupOpID != "" {
			return recB(f, f.ObsCleanupOpID, "")
		}
		if f.ObsSessionReason == "client_end" {
			return nil
		}
		return recS(f, "")

	default:
		return nil
	}
}
