package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English messages for inspect.md.
const (
	msgInspectObsNotFound        = "Use a retained observation ID. A new observation cannot restore the original screen."
	msgInspectContentUnavailable = "Check the original observation in your previous results. A new capture cannot recover historical content."
	msgInspectNodeNotFound       = "Use a ref from this observation or locate the intended node with target."
	msgInspectTooLargeTree       = "Inspect a specific ref or use a narrower target."
	msgInspectTooLargeTarget     = "Narrow the target or inspect a smaller descendant by ref."
	msgInspectTooLargeRef        = "Inspect a smaller descendant of this node or use a more specific target."
)

// planInspectRecovery implements inspect.md.
// It never emits a call and is never affected by an unrelated session's STOP.
func planInspectRecovery(f recoveryFacts) *protocol.Recovery {
	switch f.ErrorCode {
	case protocol.CodeObservationGone:
		return recR(msgInspectObsNotFound)
	case protocol.CodeContentUnavailable:
		return recC(msgInspectContentUnavailable)
	case protocol.CodeNodeNotFound:
		return recR(msgInspectNodeNotFound)
	case protocol.CodeInspectionTooLarge:
		switch f.InspectScope {
		case "target":
			return recR(msgInspectTooLargeTarget)
		case "ref":
			return recR(msgInspectTooLargeRef)
		default:
			return recR(msgInspectTooLargeTree)
		}
	default:
		return nil
	}
}
