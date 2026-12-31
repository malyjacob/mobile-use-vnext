package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const (
	msgActKeyUnsupported       = "Choose a supported key and modifier combination."
	msgActKeyForegroundUnknown = "Check the foreground before choosing a key."
)

// planActKeyStaticRecovery implements act/key.md pre-claim static rejections.
func planActKeyStaticRecovery(f recoveryFacts) *protocol.Recovery {
	if f.ErrorCode == protocol.CodeInvalidKey {
		return recR(msgActKeyUnsupported)
	}
	if f.ErrorCode == protocol.CodeForegroundUnknown || f.Rec.ActKeyForegroundUnknown {
		return recO(f, f.ObserveTargetP, msgActKeyForegroundUnknown)
	}
	return nil
}
