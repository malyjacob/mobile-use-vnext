package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanActTapStaticRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "unsupported_node_action",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeUnsupported,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActTapUnsupported),
		},
		{
			name: "invalid_target overrides generic",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeInvalidTarget,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActTapUnsupported),
		},
		{
			name: "no_safe_point",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNoSafePoint,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActTapNoSafePoint),
		},
		{
			name: "ambiguous_point",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeAmbiguousPoint,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActTapAmbiguousPoint),
		},
		{
			name: "node_not_found falls through to common static",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeNotFound,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActNodeNotFoundStatic),
		},
		{
			name: "node_disabled falls through to common static",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeDisabled,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActNodeDisabled),
		},
		{
			name: "invalid_coordinates falls through to common static",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeInvalidCoordinates,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActInvalidCoords),
		},
		{
			name: "expired O redirects to O(s) instead of tap static message",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNoSafePoint,
				RequestOEffective: false,
				OrigSessionLive:   true,
				ObserveTargetP:    "P1",
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActRecovery(tc.f)
			assertActRecovery(t, tc.name, got, tc.want)
		})
	}
}
