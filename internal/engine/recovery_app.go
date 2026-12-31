package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English message constants for app/README.md.
const (
	msgAppWindowPrimary   = "Choose an operation supported in the current display mode."
	msgAppTargetControlUI = "Choose a target outside the control app."
	msgAppLifecycleBusy   = "Allow the task transition to settle before checking ownership."
	msgAppTaskIdentify    = "Identify the intended task and check its ownership."
	msgAppRootShared      = "Choose a task with an independent root."
	msgAppCapacityReview  = "Review current task ownership before adding another task."
	msgAppVerifyTaskState = "Verify the task state before repeating the operation."
	msgAppPostObsCheck    = "Check the screen without repeating the application operation."
)

// appListOrCheck emits L(s) or LP(s) when the original session is still live
// with a valid resolvable P reference. When original ownership is lost (or no
// valid reference exists), it preserves the verification text as a message-only
// check recovery and never switches to a newer session.
func appListOrCheck(f recoveryFacts, scope, msg string) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	if f.OrigSessionLive && protocol.ValidOperationReference(f.ObserveTargetP) {
		if scope == protocol.AppScopePrimary {
			return recLP(f, f.ObserveTargetP, msg)
		}
		return recL(f, f.ObserveTargetP, msg)
	}
	if msg != "" {
		return recC(msg)
	}
	return missingRefFallback(f)
}

// planAppBranchRecovery dispatches the five mutating app branches.
func planAppBranchRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.AppKind {
	case protocol.AppKindOpen:
		return planAppOpenRecovery(f)
	case protocol.AppKindClaim:
		return planAppClaimRecovery(f)
	case protocol.AppKindHandoff:
		return planAppHandoffRecovery(f)
	case protocol.AppKindClose:
		return planAppCloseRecovery(f)
	case protocol.AppKindKill:
		return planAppKillRecovery(f)
	default:
		return nil
	}
}

// planAppRecovery implements app/README.md strict 1..5 ordering and dispatches
// to the seven kind planners.
func planAppRecovery(f recoveryFacts) *protocol.Recovery {
	// Step 1: STOP / confirmed revocation takes precedence over every app kind.
	if r := planCommonStop(f); r != nil {
		return r
	}
	// Queries never inherit mutating plans and never recurse to app.list/find.
	switch f.AppKind {
	case protocol.AppKindFind:
		return planAppFindRecovery(f)
	case protocol.AppKindList:
		return planAppListRecovery(f)
	}

	// Step 2: Mutating app kinds (open, claim, handoff, close, kill).
	// Special pre-branch codes from app/README.md step 2.
	switch f.ErrorCode {
	case protocol.CodeWindowActionPrimary:
		return recR(msgAppWindowPrimary)
	case protocol.CodeControlUI:
		if f.Rec.AppTargetControlUI {
			return recR(msgAppTargetControlUI)
		}
		return recU(msgVirtualControlUI)
	case protocol.CodeTaskLifecycleBusy:
		if f.BlockingWorkOpID != "" {
			return recB(f, f.BlockingWorkOpID, "")
		}
		return recC(msgAppLifecycleBusy)
	}
	// Common admission applies only before dispatch and must never mask
	// uncertain, executed, or partial outcomes.
	if !f.Dispatched && f.Outcome != OutcomeUncertain && f.Outcome != OutcomeExecuted && f.Outcome != OutcomePartial {
		if r := planCommonAdmission(f, true); r != nil {
			return r
		}
	}

	// Step 3: Branch-specific planners run before shared task defaults.
	if r := planAppBranchRecovery(f); r != nil {
		return r
	}
	switch f.ErrorCode {
	case protocol.CodeTaskNotFound, protocol.CodeTaskNotTracked, protocol.CodeTaskAmbiguous:
		if f.Outcome == OutcomeUncertain {
			return appListOrCheck(f, protocol.AppScopeSession, msgAppTaskIdentify)
		}
		if f.OrigSessionLive && protocol.ValidOperationReference(f.ObserveTargetP) {
			return recL(f, f.ObserveTargetP, msgAppTaskIdentify)
		}
		return missingRefFallback(f)
	case protocol.CodeTaskRootShared:
		return recR(msgAppRootShared)
	case protocol.CodeAppCapacity:
		return recC(msgAppCapacityReview)
	}

	// Step 4: Uncovered uncertain outcomes require verification; claimed but
	// definitely not-dispatched errors fall back to S/U/O(s).
	if f.Outcome == OutcomeUncertain {
		return recC(msgAppVerifyTaskState)
	}
	if f.Claimed && f.Outcome == OutcomeNotExecuted && f.ErrorCode != "" {
		switch f.ErrorCode {
		case protocol.CodeDisplayUnavailable:
			return recS(f, "")
		case protocol.CodeControlUI:
			return recU(msgVirtualControlUI)
		default:
			return recO(f, f.ObserveTargetP, "")
		}
	}

	// Step 5: Executed actions with post-observation failure or revocation.
	if f.Outcome == OutcomeExecuted {
		if f.Phase == "post_observation_failed" || (f.Rec.ObsErrorCode != "" && !f.HasObservation && !f.Rec.HasPublishedObs) {
			if f.Rec.ObsErrorCode == protocol.CodeControlUI {
				return recU(msgVirtualControlUI)
			}
			if f.Rec.ObsErrorCode == protocol.CodeDisplayUnavailable {
				return recS(f, "")
			}
			if f.OrigSessionLive && protocol.ValidOperationReference(f.ObserveTargetP) {
				return recO(f, f.ObserveTargetP, msgAppPostObsCheck)
			}
			return recC(msgStatusVerifyPrevEffect)
		}
		if f.Phase == "executed_revoked" {
			if f.ErrorCode == protocol.CodeDisplayUnavailable ||
				f.Rec.ObsErrorCode == protocol.CodeDisplayUnavailable ||
				f.LiveDeviceUnavailable {
				return recS(f, "")
			}
			return nil
		}
		return nil
	}

	return nil
}
