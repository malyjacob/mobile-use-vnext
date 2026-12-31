package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgActPinchCenter = "Choose a clear center point inside the intended window."
	msgActPinchRoom   = "Choose a center with room for both touch paths."
)

// planActPinchStaticRecovery implements act/pinch.md pre-claim static rejections.
func planActPinchStaticRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeInvalidTarget, protocol.CodeAmbiguousPoint, protocol.CodeNoSafePoint:
		return recR(msgActPinchCenter)
	case protocol.CodeNoSafeTrajectory:
		return recR(msgActPinchRoom)
	default:
		return nil
	}
}
