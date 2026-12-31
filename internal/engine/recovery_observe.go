package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// isObserveRefLoss reports reference-loss error codes governed by observe.md
// (cross-session O(s) fallback when the caller owns a live active session).
func isObserveRefLoss(code string) bool {
	switch code {
	case protocol.CodeObservationGone,
		protocol.CodeOperationUnknown,
		protocol.CodeOperationNotFound,
		protocol.CodeReferenceNoSession,
		protocol.CodeRequestClosed:
		return true
	}
	return false
}

// isDisplayConflictOrUnavailable reports display loss, identity/generation
// conflicts, or unclassifiable stale_screen errors that prioritize S over
// read-only images and snap fallbacks.
func isDisplayConflictOrUnavailable(f recoveryFacts, code string) bool {
	if code == protocol.CodeDisplayUnavailable || code == protocol.CodeStaleScreen {
		return true
	}
	return f.Rec.SnapFailureReason == snapReasonDisplayConflict || f.ErrorReason == snapReasonDisplayConflict
}

// planObserveRecovery implements observe.md.
func planObserveRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}

	// Reference loss: prefer cross-session O(s) only when the caller owns an
	// active session with a valid resolvable P; otherwise S.
	if isObserveRefLoss(f.ErrorCode) {
		if f.SessionActive && f.SessionOwnAgent && f.ObserveTargetP != "" {
			return recO(f, f.ObserveTargetP, msgObserveCrossSession)
		}
		return recS(f, "")
	}

	treeErr := f.Rec.ObsErrorCode
	if treeErr == "" && !f.HasObservation && !f.Rec.HasPublishedObs {
		treeErr = f.ErrorCode
	}

	// Real control UI intrusion excludes read-only image and snap fallbacks.
	if f.ErrorCode == protocol.CodeControlUI || treeErr == protocol.CodeControlUI {
		return recU(msgVirtualControlUI)
	}

	// Display unavailable, display identity/generation conflict, or
	// unclassifiable stale_screen prioritizes S over read-only images.
	if isDisplayConflictOrUnavailable(f, f.ErrorCode) || isDisplayConflictOrUnavailable(f, treeErr) {
		return recS(f, "")
	}

	// Common admission conflicts (busy, session ended/expired, device/control/
	// ledger blockers, etc.).
	if r := planCommonAdmission(f, false); r != nil {
		return r
	}

	// Tree failed (no observation published).
	if !f.HasObservation && !f.Rec.HasPublishedObs && treeErr != "" {
		// First response with a delivered read-only image: inspect it without
		// emitting snap.
		if !f.Replay && f.DeliveredReadOnlyImage {
			return recC(msgReadOnlyImage)
		}
		// Tree and requested image both failed (no read-only image delivered).
		if f.Rec.ImageRequested && f.Rec.ImageErrorCode != "" {
			return recS(f, "")
		}
		// hierarchy_unavailable or tree_too_large.
		if treeErr == protocol.CodeHierarchyFailed || treeErr == protocol.CodeTreeTooLarge {
			if !f.Rec.ImageRequested {
				return recF(f, f.SnapTargetRef, msgTreeVisualInspect)
			}
			// Replay cannot deliver the original read-only image. When the image
			// itself had not failed, fall back to F(s) if the original session
			// is still live with a valid ref; otherwise S.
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

	// Tree succeeded (including delta, empty root, unconverged quality).
	if f.Rec.ImageRequested && f.Rec.ImageErrorCode != "" {
		return planImageMissing(f)
	}
	return nil
}
