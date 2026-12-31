package engine

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanActScrollStaticRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "unsupported_node_action",
			f:    recoveryFacts{Tool: "act", ActAction: "scroll", ErrorCode: protocol.CodeNodeUnsupported},
			want: protocol.RecoveryRevise("Choose a scrollable container that supports the intended direction."),
		},
		{
			name: "invalid_target",
			f:    recoveryFacts{Tool: "act", ActAction: "scroll", ErrorCode: protocol.CodeInvalidTarget},
			want: protocol.RecoveryRevise("Choose a scrollable container that supports the intended direction."),
		},
		{
			name: "ambiguous_point",
			f:    recoveryFacts{Tool: "act", ActAction: "scroll", ErrorCode: protocol.CodeAmbiguousPoint},
			want: protocol.RecoveryRevise("Identify the intended scroll container by ref."),
		},
		{
			name: "no_safe_point",
			f:    recoveryFacts{Tool: "act", ActAction: "scroll", ErrorCode: protocol.CodeNoSafePoint},
			want: protocol.RecoveryRevise("Select a container with room for the intended scroll."),
		},
		{
			name: "no_safe_trajectory",
			f:    recoveryFacts{Tool: "act", ActAction: "scroll", ErrorCode: protocol.CodeNoSafeTrajectory},
			want: protocol.RecoveryRevise("Select a container with room for the intended scroll."),
		},
		{
			name: "executed_no_displacement_returns_nil",
			f:    recoveryFacts{Tool: "act", ActAction: "scroll", Claimed: true, Dispatched: true, Outcome: OutcomeExecuted},
			want: nil,
		},
		{
			name: "unrelated_error_returns_nil",
			f:    recoveryFacts{Tool: "act", ActAction: "scroll", ErrorCode: protocol.CodeNodeNotFound},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActScrollStaticRecovery(tc.f)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("expected nil, got %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("expected %+v, got nil", tc.want)
			}
			if !protocol.ValidRecovery(got) {
				t.Fatalf("invalid recovery: %+v", got)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("marshal failed: %v", err)
			}
			var decoded protocol.Recovery
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("unmarshal failed: %v (raw=%s)", err, raw)
			}
			if !protocol.ValidRecovery(&decoded) || !reflect.DeepEqual(&decoded, got) {
				t.Fatalf("roundtrip mismatch: decoded=%+v want=%+v", decoded, got)
			}
		})
	}
}
