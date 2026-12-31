package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English constants for watch recovery (watch.md).
const (
	msgWatchRefLostRevise   = "Use a valid reference from the intended active session."
	msgWatchGeometryChanged = "Allow the display to stabilize before capturing again."
	msgWatchSingleFrame     = "Use a single snapshot if motion is not required."
	msgWatchOutputTooLarge  = "Request fewer frames or use snap if one image is sufficient."
)

// planWatchRecovery implements watch.md.
// Pure, total and O(1). Never emits a snap, observe, or watch call.
func planWatchRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	code := f.ErrorCode
	if code == "" {
		return nil
	}

	// Reference lost: revise when caller owns an active session, otherwise S.
	if isSnapRefLostCode(code) {
		if f.SessionActive && f.SessionOwnAgent {
			return recR(msgWatchRefLostRevise)
		}
		return recS(f, "")
	}

	// Common admission table (FIFO timeout, device_busy, device/control/ledger
	// blockers, virtual control UI, etc.).
	if r := planCommonAdmission(f, false); r != nil {
		return r
	}

	// Display unavailable or display identity conflict.
	if code == protocol.CodeDisplayUnavailable || f.Rec.WatchFailureReason == snapReasonDisplayConflict {
		return recS(f, "")
	}

	// Geometry change during sampling.
	if f.Rec.WatchFailureReason == watchReasonGeometryChanged || code == protocol.CodeStaleScreen {
		return recC(msgWatchGeometryChanged)
	}

	// Single frame timeout / only one frame acquired (explicitly attributed).
	if f.Rec.WatchFailureReason == watchReasonSingleFrameTimeout {
		return recR(msgWatchSingleFrame)
	}

	// Contact sheet output budget exceeded with room to reduce frame count.
	if code == protocol.CodeImageTooLarge && f.Rec.WatchFailureReason == watchReasonOutputTooLargeShrinkable {
		return recR(msgWatchOutputTooLarge)
	}

	// Zero valid frames, generic <2 frames, source read/decode failure,
	// image_stale, non-shrinkable image_too_large, and other internal failures
	// omit recovery to avoid useless retries or loops.
	return nil
}
