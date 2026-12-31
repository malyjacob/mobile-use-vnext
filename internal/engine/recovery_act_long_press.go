package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgActLongPressUnsupported    = "Choose a target that supports a long press."
	msgActLongPressNoSafePoint    = "Select an unobstructed long-press target."
	msgActLongPressAmbiguousPoint = "Identify the intended long-press node by ref."
)

// planActLongPressStaticRecovery implements act/long-press.md pre-claim static rules.
func planActLongPressStaticRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeNodeUnsupported, protocol.CodeInvalidTarget:
		return recR(msgActLongPressUnsupported)
	case protocol.CodeNoSafePoint:
		return recR(msgActLongPressNoSafePoint)
	case protocol.CodeAmbiguousPoint:
		return recR(msgActLongPressAmbiguousPoint)
	default:
		return nil
	}
}
