package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgActDoubleTapPoint  = "Choose an unambiguous point within the intended control."
	msgActDoubleTapWindow = "Choose a point inside the intended window."
)

// planActDoubleTapStaticRecovery implements act/double-tap.md pre-claim static rejections.
func planActDoubleTapStaticRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeAmbiguousPoint, protocol.CodeInvalidTarget, protocol.CodeNoSafePoint:
		return recR(msgActDoubleTapPoint)
	case protocol.CodeNoSafeTrajectory:
		return recR(msgActDoubleTapWindow)
	default:
		return nil
	}
}
