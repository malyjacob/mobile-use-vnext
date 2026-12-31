package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgActScrollUnsupported = "Choose a scrollable container that supports the intended direction."
	msgActScrollAmbiguous   = "Identify the intended scroll container by ref."
	msgActScrollNoRoom      = "Select a container with room for the intended scroll."
)

// planActScrollStaticRecovery implements act/scroll.md pre-claim static rejections.
func planActScrollStaticRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeNodeUnsupported, protocol.CodeInvalidTarget:
		return recR(msgActScrollUnsupported)
	case protocol.CodeAmbiguousPoint:
		return recR(msgActScrollAmbiguous)
	case protocol.CodeNoSafePoint, protocol.CodeNoSafeTrajectory:
		return recR(msgActScrollNoRoom)
	default:
		return nil
	}
}
