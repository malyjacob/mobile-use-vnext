package engine

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanActPinchStaticRecovery(t *testing.T) {
	wantCenter := protocol.RecoveryRevise("Choose a clear center point inside the intended window.")
	wantRoom := protocol.RecoveryRevise("Choose a center with room for both touch paths.")
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "invalid_target",
			f:    recoveryFacts{Tool: "act", ActAction: "pinch", ErrorCode: protocol.CodeInvalidTarget},
			want: wantCenter,
		},
		{
			name: "ambiguous_point",
			f:    recoveryFacts{Tool: "act", ActAction: "pinch", ErrorCode: protocol.CodeAmbiguousPoint},
			want: wantCenter,
		},
		{
			name: "no_safe_point",
			f:    recoveryFacts{Tool: "act", ActAction: "pinch", ErrorCode: protocol.CodeNoSafePoint},
			want: wantCenter,
		},
		{
			name: "no_safe_trajectory",
			f:    recoveryFacts{Tool: "act", ActAction: "pinch", ErrorCode: protocol.CodeNoSafeTrajectory},
			want: wantRoom,
		},
		{
			name: "invalid_coordinates_falls_through",
			f:    recoveryFacts{Tool: "act", ActAction: "pinch", ErrorCode: protocol.CodeInvalidCoordinates},
			want: nil,
		},
		{
			name: "unrelated_error_returns_nil",
			f:    recoveryFacts{Tool: "act", ActAction: "pinch", ErrorCode: protocol.CodeNodeUnsupported},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActPinchStaticRecovery(tc.f)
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
