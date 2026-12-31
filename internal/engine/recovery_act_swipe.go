package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const msgActSwipeClearPath = "Choose a clear swipe path within the intended window."

// planActSwipeStaticRecovery implements act/swipe.md pre-claim static rejections.
// Out-of-bounds start/end (invalid_coordinates) falls through to the common rule
// in recovery_act.go.
func planActSwipeStaticRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeInvalidTarget, protocol.CodeAmbiguousPoint,
		protocol.CodeNoSafePoint, protocol.CodeNoSafeTrajectory:
		return recR(msgActSwipeClearPath)
	default:
		return nil
	}
}
