package engine

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanActDoubleTapStaticRecovery(t *testing.T) {
	wantPoint := protocol.RecoveryRevise("Choose an unambiguous point within the intended control.")
	wantWindow := protocol.RecoveryRevise("Choose a point inside the intended window.")
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "ambiguous_point",
			f:    recoveryFacts{Tool: "act", ActAction: "double_tap", ErrorCode: protocol.CodeAmbiguousPoint},
			want: wantPoint,
		},
		{
			name: "invalid_target",
			f:    recoveryFacts{Tool: "act", ActAction: "double_tap", ErrorCode: protocol.CodeInvalidTarget},
			want: wantPoint,
		},
		{
			name: "no_safe_point",
			f:    recoveryFacts{Tool: "act", ActAction: "double_tap", ErrorCode: protocol.CodeNoSafePoint},
			want: wantPoint,
		},
		{
			name: "no_safe_trajectory",
			f:    recoveryFacts{Tool: "act", ActAction: "double_tap", ErrorCode: protocol.CodeNoSafeTrajectory},
			want: wantWindow,
		},
		{
			name: "invalid_coordinates_falls_through",
			f:    recoveryFacts{Tool: "act", ActAction: "double_tap", ErrorCode: protocol.CodeInvalidCoordinates},
			want: nil,
		},
		{
			name: "unrelated_error_returns_nil",
			f:    recoveryFacts{Tool: "act", ActAction: "double_tap", ErrorCode: protocol.CodeNodeUnsupported},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActDoubleTapStaticRecovery(tc.f)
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
