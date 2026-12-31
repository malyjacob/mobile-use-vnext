package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgActTapUnsupported    = "Choose a tappable target or an appropriate ancestor."
	msgActTapNoSafePoint    = "Choose an unobstructed target or a different point."
	msgActTapAmbiguousPoint = "Identify the intended tappable node by ref."
)

// planActTapStaticRecovery implements act/tap.md pre-claim static rules.
func planActTapStaticRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeNodeUnsupported, protocol.CodeInvalidTarget:
		return recR(msgActTapUnsupported)
	case protocol.CodeNoSafePoint:
		return recR(msgActTapNoSafePoint)
	case protocol.CodeAmbiguousPoint:
		return recR(msgActTapAmbiguousPoint)
	default:
		return nil
	}
}
