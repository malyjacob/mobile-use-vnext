package engine

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanActKeyStaticRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "unsupported_key",
			f:    recoveryFacts{Tool: "act", ActAction: "key", ErrorCode: protocol.CodeInvalidKey},
			want: protocol.RecoveryRevise("Choose a supported key and modifier combination."),
		},
		{
			name: "foreground_unknown_by_error_code",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "key",
				ErrorCode:      protocol.CodeForegroundUnknown,
				ObserveTargetP: "P100",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P100"), "Check the foreground before choosing a key."),
		},
		{
			name: "foreground_unknown_by_rec_flag",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "key",
				Rec:            opRecoveryRecord{ActKeyForegroundUnknown: true},
				ObserveTargetP: "P101",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P101"), "Check the foreground before choosing a key."),
		},
		{
			name: "foreground_unknown_missing_ref_falls_back_to_S",
			f: recoveryFacts{
				Tool:      "act",
				ActAction: "key",
				ErrorCode: protocol.CodeForegroundUnknown,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "foreground_unknown_user_stop_returns_T",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "key",
				ErrorCode:       protocol.CodeForegroundUnknown,
				ObserveTargetP:  "P100",
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "unrelated_error_returns_nil",
			f:    recoveryFacts{Tool: "act", ActAction: "key", ErrorCode: protocol.CodeInvalidTarget},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActKeyStaticRecovery(tc.f)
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
