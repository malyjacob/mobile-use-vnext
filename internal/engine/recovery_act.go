package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English message constants for act/README.md.
const (
	msgActVerifyEffect          = "Check whether the action took effect before repeating it. It may still complete later."
	msgActLocateInNewObs        = "Locate the intended target again in the new observation."
	msgActLocateInLatestObs     = "Locate the target in the latest available observation."
	msgActNodeNotFoundStatic    = "Choose a node from the referenced observation."
	msgActNodeDisabled          = "Choose an enabled target."
	msgActInvalidCoords         = "Choose coordinates within the referenced screen."
	msgActInvalidTarget         = "Choose a valid target for this action."
	msgActCheckRespondedControl = "Check which control responded in the latest observation."
	msgActCheckCurrentNoRepeat  = "Check the current screen without repeating the action."
)

// actVerify implements the shared V verification rule (act/README.md step 2).
// It is shared with act/text post-dispatch branches (recovery_act_text.go).
func actVerify(f recoveryFacts, msg string) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	// First response delivered a new effective O, or replay can prove the
	// live original session already has the same or a newer effective O.
	if (!f.Replay && f.DeliveredNewO != "" && f.DeliveredNewOEffective) ||
		(f.Replay && f.OrigSessionLive && f.CurrentOIsNewerOrSame) {
		return recC(msg)
	}
	// Original session is still live & active with a resolvable observation
	// target and no live device/control/ledger/work blocker.
	if f.OrigSessionLive && f.ObserveTargetP != "" &&
		!f.LiveLedgerCorrupt && !f.LiveLedgerUnavailable && !f.LiveRecovering &&
		!f.LiveDeviceUnavailable && !f.LiveControlSyncPending && !f.LiveControlUnavailable &&
		!f.LiveDeviceLocked && !f.LiveDeviceNotAwake && !f.LiveModeNotSelected &&
		!f.LiveStopUnavailable && !f.LiveWorkBusy && !f.LiveShellPending {
		return recO(f, f.ObserveTargetP, msg)
	}
	// Original session gone/unprovable or blocked: never switch session and
	// never assume the caller received an observation.
	return recC(msg)
}

func hasActSideEffect(f recoveryFacts) bool {
	return f.Claimed ||
		f.Outcome == OutcomeUncertain ||
		f.Outcome == OutcomePartial ||
		f.Outcome == OutcomeExecuted
}

func hasActTouchRiskWarning(f recoveryFacts) bool {
	return hasWarning(f, "action_assumed") ||
		hasWarning(f, "ambiguous_point") ||
		hasWarning(f, "overlapped_point") ||
		hasWarning(f, "overlapped_trajectory")
}

func isDeviceOrDisplayLostReason(reason string) bool {
	switch reason {
	case "display_lost", "device_disconnected", "transport_lost",
		"display_unavailable", "primary_unavailable":
		return true
	}
	return false
}

// planActRecovery implements act/README.md common ordering (steps 1..6) and
// dispatches to per-kind branch planners.
func planActRecovery(f recoveryFacts) *protocol.Recovery {
	// Step 1: STOP, revocation, and pre-claim admission.
	// Side-effecting or claimed operations must never be misclassified as
	// pre-claim admission errors or static rejections.
	if r := planCommonStop(f); r != nil {
		return r
	}
	if !hasActSideEffect(f) {
		if f.ErrorCode == protocol.CodeObservationGone {
			if f.SessionActive && f.SessionOwnAgent && f.ObserveTargetP != "" {
				return recO(f, f.ObserveTargetP, msgObserveCrossSession)
			}
			return recS(f, "")
		}
		if r := planCommonAdmission(f, true); r != nil {
			return r
		}
	}

	// Step 2: V verification (uncertain, partial, or action_completion_unknown).
	// Text-specific post-dispatch phase rules take precedence over generic V.
	if f.ActAction == "text" && (f.Outcome == OutcomeUncertain || f.Outcome == OutcomePartial ||
		f.ErrorCode == protocol.CodeTextResultUnknown || f.ErrorCode == protocol.CodeTextSubmitNotExecuted ||
		(f.Claimed && f.ErrorCode == protocol.CodeTextTargetUnknown)) {
		if r := planActTextUncertainOrPartialRecovery(f); r != nil {
			return r
		}
		return actVerify(f, msgActVerifyEffect)
	}
	if f.Outcome == OutcomeUncertain || hasWarning(f, protocol.WarningActionCompletionUnknown) ||
		f.ErrorCode == protocol.CodeActionUnknown {
		return actVerify(f, msgActVerifyEffect)
	}

	// Step 3: Claimed but proven not dispatched.
	if f.Claimed && f.Outcome == OutcomeNotExecuted {
		switch f.ErrorCode {
		case protocol.CodeControlUI:
			return recU(msgVirtualControlUI)
		case protocol.CodeDisplayUnavailable:
			return recS(f, "")
		case protocol.CodeTargetChanged, protocol.CodeForegroundChanged,
			protocol.CodeForegroundUnknown, protocol.CodeNodeNotFound,
			protocol.CodeStaleScreen:
			return planActPostClaimUndispatched(f)
		}
		if r := planCommonAdmission(f, true); r != nil {
			return r
		}
		return planActPostClaimUndispatched(f)
	}

	// Step 4: Pre-claim static rejection.
	if !f.Claimed && f.Outcome == OutcomeNotExecuted && f.ErrorCode != "" {
		refEffective := f.RequestOEffective || (!f.Replay && f.Rec.RequestRef == "")
		if !refEffective {
			if f.OrigSessionLive && f.ObserveTargetP != "" {
				return recO(f, f.ObserveTargetP, "")
			}
			return recS(f, "")
		}
		// Branch-specific static evidence takes precedence (e.g., text static
		// rules, tap/long_press overrides for unsupported/invalid_target/etc.).
		if r := planActStaticBranch(f); r != nil {
			return r
		}
		switch f.ErrorCode {
		case protocol.CodeNodeNotFound:
			return recR(msgActNodeNotFoundStatic)
		case protocol.CodeNodeDisabled:
			return recR(msgActNodeDisabled)
		case protocol.CodeInvalidCoordinates:
			return recR(msgActInvalidCoords)
		case protocol.CodeInvalidTarget:
			return recR(msgActInvalidTarget)
		case protocol.CodeDisplayUnavailable:
			return recS(f, "")
		}
		return nil
	}

	// Step 5 & 6: Executed (with optional wait_for / act_watch).
	if f.Outcome == OutcomeExecuted {
		if f.Phase == "executed_revoked" {
			if isDeviceOrDisplayLostReason(f.OrigSessionReason) ||
				f.Rec.ObsErrorCode == protocol.CodeDisplayUnavailable ||
				f.ErrorCode == protocol.CodeDisplayUnavailable {
				return recS(f, "")
			}
			return nil
		}

		missingPostTree := f.Phase == "post_observation_failed" ||
			f.Phase == "work_deadline" ||
			(!f.Replay && !f.HasObservation && f.Rec.ObsErrorCode != "") ||
			(f.Replay && f.Rec.ObsErrorCode != "" && !f.Rec.HasPublishedObs)
		if missingPostTree {
			if f.Rec.ObsErrorCode == protocol.CodeControlUI {
				return recU(msgVirtualControlUI)
			}
			if f.Rec.ObsErrorCode == protocol.CodeDisplayUnavailable {
				return recS(f, "")
			}
			if f.WaitRequested {
				if r := planWaitForPostRecovery(f); r != nil {
					return r
				}
			}
			if !f.Replay && f.DeliveredReadOnlyImage {
				return recC(msgReadOnlyImage)
			}
			if f.OrigSessionLive && f.ObserveTargetP != "" {
				return recO(f, f.ObserveTargetP, msgActCheckCurrentNoRepeat)
			}
			return recC(msgStatusVerifyPrevEffect)
		}

		// Tree present: text warnings -> touch risk warnings -> wait empty-tree
		// -> image missing -> omit (including standalone act_watch failure or
		// auto_recovery only).
		if f.ActAction == "text" {
			if r := planActTextExecutedWarningRecovery(f); r != nil {
				return r
			}
		}
		if hasActTouchRiskWarning(f) {
			return recC(msgActCheckRespondedControl)
		}
		if f.WaitRequested && f.WaitCondition == protocol.WaitConditionUnknown && f.Rec.WaitEmptyTree {
			return planWaitForPostRecovery(f)
		}
		if f.Rec.ImageRequested && f.Rec.ImageErrorCode != "" {
			return planImageMissing(f)
		}
		return nil
	}

	return nil
}

func planActPostClaimUndispatched(f recoveryFacts) *protocol.Recovery {
	if !f.Replay && f.DeliveredNewO != "" {
		return recR(msgActLocateInNewObs)
	}
	if f.Replay && f.OrigSessionLive && f.CurrentOIsNewerOrSame {
		return recR(msgActLocateInLatestObs)
	}
	if f.OrigSessionLive && f.ObserveTargetP != "" {
		return recO(f, f.ObserveTargetP, "")
	}
	if r := planCommonAdmission(f, true); r != nil {
		return r
	}
	return recS(f, "")
}

// planActStaticBranch dispatches pre-claim static rejections to the 8 act kinds.
func planActStaticBranch(f recoveryFacts) *protocol.Recovery {
	switch f.ActAction {
	case "tap":
		return planActTapStaticRecovery(f)
	case "long_press":
		return planActLongPressStaticRecovery(f)
	case "double_tap":
		return planActDoubleTapStaticRecovery(f)
	case "pinch":
		return planActPinchStaticRecovery(f)
	case "swipe":
		return planActSwipeStaticRecovery(f)
	case "scroll":
		return planActScrollStaticRecovery(f)
	case "text":
		return planActTextStaticRecovery(f)
	case "key":
		return planActKeyStaticRecovery(f)
	default:
		return nil
	}
}
