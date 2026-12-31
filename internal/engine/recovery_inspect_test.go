package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanInspectRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "observation_not_found -> R",
			f: recoveryFacts{
				Tool:      "inspect",
				ErrorCode: protocol.CodeObservationGone,
			},
			want: protocol.RecoveryRevise(msgInspectObsNotFound),
		},
		{
			name: "content_unavailable -> C",
			f: recoveryFacts{
				Tool:      "inspect",
				ErrorCode: protocol.CodeContentUnavailable,
			},
			want: protocol.RecoveryCheckMessage(msgInspectContentUnavailable),
		},
		{
			name: "node_not_found -> R",
			f: recoveryFacts{
				Tool:      "inspect",
				ErrorCode: protocol.CodeNodeNotFound,
			},
			want: protocol.RecoveryRevise(msgInspectNodeNotFound),
		},
		{
			name: "inspection_too_large tree -> R",
			f: recoveryFacts{
				Tool:         "inspect",
				ErrorCode:    protocol.CodeInspectionTooLarge,
				InspectScope: "tree",
			},
			want: protocol.RecoveryRevise(msgInspectTooLargeTree),
		},
		{
			name: "inspection_too_large default empty scope -> R tree",
			f: recoveryFacts{
				Tool:      "inspect",
				ErrorCode: protocol.CodeInspectionTooLarge,
			},
			want: protocol.RecoveryRevise(msgInspectTooLargeTree),
		},
		{
			name: "inspection_too_large target -> R",
			f: recoveryFacts{
				Tool:         "inspect",
				ErrorCode:    protocol.CodeInspectionTooLarge,
				InspectScope: "target",
			},
			want: protocol.RecoveryRevise(msgInspectTooLargeTarget),
		},
		{
			name: "inspection_too_large ref -> R",
			f: recoveryFacts{
				Tool:         "inspect",
				ErrorCode:    protocol.CodeInspectionTooLarge,
				InspectScope: "ref",
			},
			want: protocol.RecoveryRevise(msgInspectTooLargeRef),
		},
		{
			name: "unrelated session stop does not override inspect result",
			f: recoveryFacts{
				Tool:            "inspect",
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeContentUnavailable,
			},
			want: protocol.RecoveryCheckMessage(msgInspectContentUnavailable),
		},
		{
			name: "unrelated session stop on success -> nil",
			f: recoveryFacts{
				Tool:            "inspect",
				OrigSessionStop: true,
			},
			want: nil,
		},
		{
			name: "success (no match / multi-match / unknown_total / truncated) -> nil",
			f: recoveryFacts{
				Tool: "inspect",
			},
			want: nil,
		},
		{
			name: "internal error -> nil",
			f: recoveryFacts{
				Tool:      "inspect",
				ErrorCode: protocol.CodeInternal,
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planInspectRecovery(tc.f)
			assertObserveRecovery(t, tc.name, got, tc.want)
			if got != nil && got.Call != nil {
				t.Fatalf("%s: inspect must never emit a call, got %+v", tc.name, got.Call)
			}
		})
	}
}
