package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English constants for snap recovery (snap.md).
const (
	msgSnapRefLostLocate          = "Locate the target or region again on the current screen."
	msgSnapRefLostRevise          = "Use a valid reference from the intended active session."
	msgSnapContentUnavailable     = "Locate the current target again before capturing it."
	msgSnapNodeNotFound           = "Use a node ref from the referenced observation."
	msgSnapInvalidCoords          = "Choose a non-empty region within the screen bounds."
	msgSnapInvalidTargetDecorated = "Select an individual node that supports strict verification."
	msgSnapInvalidTargetBounds    = "Choose a visible node with valid bounds or specify a screen region."
	msgSnapTargetChanged          = "Locate the target again. Do not reuse the old ref."
	msgSnapForegroundChanged      = "Check the foreground app and dialog before locating the target again."
	msgSnapStrictHierarchy        = "Strict verification failed. Do not treat the old coordinates as proof of target identity."
	msgSnapGeometryChanged        = "Check the current geometry before selecting a new region."
	msgSnapStaleScreen            = "Allow the display to stabilize before capturing again."
	msgSnapOutputTooLarge         = "Capture a smaller region or a specific node."
)

func isSnapRefLostCode(code string) bool {
	switch code {
	case protocol.CodeObservationGone,
		protocol.CodeOperationUnknown,
		protocol.CodeOperationNotFound,
		protocol.CodeReferenceNoSession,
		protocol.CodeRequestClosed,
		protocol.CodeSessionEnded,
		protocol.CodeSessionExpired:
		return true
	}
	return false
}

func isSnapNodeOrRectSelection(kind string) bool {
	switch kind {
	case snapKindNode, snapKindStrictNode, snapKindRect:
		return true
	}
	return false
}

// planSnapRecovery implements snap.md.
// Pure, total and O(1): inspects only bounded facts in f.
func planSnapRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	code := f.ErrorCode
	if code == "" {
		return nil
	}

	// Reference invalid or lost: choose between re-locating (node/rect with live
	// own session + resolvable P), revising the reference (full/preset with live
	// own session), or inspecting live status (no own active session).
	if isSnapRefLostCode(code) {
		if f.SessionActive && f.SessionOwnAgent {
			if isSnapNodeOrRectSelection(f.Rec.SnapSelectionKind) {
				if f.ObserveTargetP != "" {
					return recO(f, f.ObserveTargetP, msgSnapRefLostLocate)
				}
				return recS(f, "")
			}
			return recR(msgSnapRefLostRevise)
		}
		return recS(f, "")
	}

	// Common admission table (FIFO timeout, device_busy, device/control/ledger
	// blockers, virtual control UI, etc.).
	if r := planCommonAdmission(f, false); r != nil {
		return r
	}

	// Explicit display unavailability or display identity/generation conflict.
	if code == protocol.CodeDisplayUnavailable || f.Rec.SnapFailureReason == snapReasonDisplayConflict {
		return recS(f, "")
	}

	switch code {
	case protocol.CodeContentUnavailable:
		return recO(f, f.ObserveTargetP, msgSnapContentUnavailable)
	case protocol.CodeNodeNotFound:
		return recR(msgSnapNodeNotFound)
	case protocol.CodeInvalidCoordinates:
		return recR(msgSnapInvalidCoords)
	case protocol.CodeInvalidTarget:
		if f.Rec.SnapFailureReason == snapReasonDecoratedStrict {
			return recR(msgSnapInvalidTargetDecorated)
		}
		return recR(msgSnapInvalidTargetBounds)
	case protocol.CodeTargetChanged:
		return recO(f, f.ObserveTargetP, msgSnapTargetChanged)
	case protocol.CodeForegroundChanged, protocol.CodeForegroundUnknown:
		return recO(f, f.ObserveTargetP, msgSnapForegroundChanged)
	case protocol.CodeHierarchyFailed:
		return recC(msgSnapStrictHierarchy)
	case protocol.CodeStaleScreen:
		if f.Rec.SnapFailureReason == snapReasonGeometryChanged {
			return recO(f, f.ObserveTargetP, msgSnapGeometryChanged)
		}
		return recC(msgSnapStaleScreen)
	case protocol.CodeImageTooLarge:
		if f.Rec.SnapFailureReason == snapReasonOutputTooLarge || f.Rec.ImageErrorSource == imgErrOutputBudget {
			return recR(msgSnapOutputTooLarge)
		}
		return nil
	case protocol.CodeImageCapture, protocol.CodeImageEncode, protocol.CodeImageStale:
		// Anti-loop rule: full-screen or unattributed source frame failures must
		// never loop back to observe or watch.
		return nil
	}
	return nil
}
