package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English message for wait-for.md.
const msgWaitEmptyTreeImage = "Use the returned image to assess the current screen."

// planWaitForRecovery implements wait-for.md for standalone wait_for results.
// It never emits a wait_for call.
func planWaitForRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}

	// Reference loss follows observe.md.
	if isObserveRefLoss(f.ErrorCode) {
		if f.SessionActive && f.SessionOwnAgent && f.ObserveTargetP != "" {
			return recO(f, f.ObserveTargetP, msgObserveCrossSession)
		}
		return recS(f, "")
	}

	treeErr := f.Rec.ObsErrorCode
	if treeErr == "" && !f.HasObservation && !f.Rec.HasPublishedObs && f.DeliveredNewO == "" {
		treeErr = f.ErrorCode
	}

	// Real control UI intrusion and display conflicts take priority per observe.md.
	if f.ErrorCode == protocol.CodeControlUI || treeErr == protocol.CodeControlUI {
		return recU(msgVirtualControlUI)
	}
	if isDisplayConflictOrUnavailable(f, f.ErrorCode) || isDisplayConflictOrUnavailable(f, treeErr) {
		return recS(f, "")
	}

	// Common admission conflicts (busy, session ended/expired, device/control/
	// ledger blockers, etc.).
	if r := planCommonAdmission(f, false); r != nil {
		return r
	}

	return planWaitForPostRecovery(f)
}

// planWaitForPostRecovery evaluates the post-wait verification and final-frame
// rules from wait-for.md. Both planWaitForRecovery and act.wait_for (after its
// main-action priority and STOP checks) share this helper.
func planWaitForPostRecovery(f recoveryFacts) *protocol.Recovery {
	publishedO := f.HasObservation || f.Rec.HasPublishedObs || f.DeliveredNewO != ""

	treeErr := f.Rec.ObsErrorCode
	if treeErr == "" && !publishedO {
		treeErr = f.ErrorCode
	}

	// Control UI intrusion and display conflicts take priority per observe.md.
	if treeErr == protocol.CodeControlUI {
		return recU(msgVirtualControlUI)
	}
	if isDisplayConflictOrUnavailable(f, treeErr) {
		return recS(f, "")
	}

	// Final verification failed (no O published).
	if !publishedO && (treeErr != "" || f.Rec.ImageErrorCode != "") {
		// Verification requested image and both tree and image failed.
		if f.Rec.ImageRequested && f.Rec.ImageErrorCode != "" {
			return recS(f, "")
		}
		// No O published, but a read-only image was delivered on first response.
		if !f.Replay && f.DeliveredReadOnlyImage {
			return recC(msgReadOnlyImage)
		}
		// Final frame hierarchy_unavailable without image after valid earlier
		// sample(s): retry once with O(s).
		if treeErr == protocol.CodeHierarchyFailed && !f.Rec.ImageRequested && f.Rec.WaitHadValidSample {
			return recO(f, f.ObserveTargetP, "")
		}
		// Persistent tree failure, unable to distinguish, or tree_too_large.
		if treeErr == protocol.CodeHierarchyFailed || treeErr == protocol.CodeTreeTooLarge {
			if !f.Rec.ImageRequested {
				return recF(f, f.SnapTargetRef, msgTreeVisualInspect)
			}
			if f.Replay && f.Rec.ImageErrorCode == "" {
				if f.OrigSessionLive && f.SnapTargetRef != "" {
					return recF(f, f.SnapTargetRef, msgTreeVisualInspect)
				}
				return recS(f, "")
			}
			return recS(f, "")
		}
		return nil
	}

	// Final frame published (O delivered).
	if f.WaitCondition == protocol.WaitConditionUnknown && f.Rec.WaitEmptyTree {
		if f.Rec.ImageRequested {
			if f.Rec.ImageErrorCode != "" {
				return planImageMissing(f)
			}
			if !f.Replay && f.DeliveredImage {
				return recC(msgWaitEmptyTreeImage)
			}
			return nil
		}
		if !f.Replay && f.DeliveredNewO != "" {
			return recF(f, f.DeliveredNewO, "")
		}
		if f.OrigSessionLive && f.SnapTargetRef != "" {
			return recF(f, f.SnapTargetRef, "")
		}
		return nil
	}

	// Normal tree published with image failure.
	if f.Rec.ImageRequested && f.Rec.ImageErrorCode != "" {
		return planImageMissing(f)
	}

	// Normal delivery (met, elapsed, stable, timeout+unmet, timeout+met,
	// stable timeout, 80-sample guard, unknown with readable objects/truncated).
	return nil
}
