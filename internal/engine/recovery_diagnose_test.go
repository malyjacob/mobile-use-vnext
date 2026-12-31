package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestRecoveryDiagnoseAlwaysNil(t *testing.T) {
	cases := []struct {
		name  string
		facts recoveryFacts
	}{
		{
			name:  "normal_window",
			facts: recoveryFacts{Tool: "diagnose"},
		},
		{
			name:  "detail_record",
			facts: recoveryFacts{Tool: "diagnose", OpID: "Pdiag1", Phase: "finished", Outcome: OutcomeExecuted},
		},
		{
			name:  "embedded_error_and_cleanup",
			facts: recoveryFacts{Tool: "diagnose", ErrorCode: protocol.CodeActionUnknown, Outcome: OutcomeUncertain, CleanupState: protocol.CleanupPending},
		},
		{
			name:  "invalid_request",
			facts: recoveryFacts{Tool: "diagnose", ErrorCode: protocol.CodeInvalidRequest, Phase: "admission"},
		},
		{
			name:  "stop_present",
			facts: recoveryFacts{Tool: "diagnose", OrigSessionStop: true, ErrorCode: protocol.CodeStopped},
		},
		{
			name:  "contract_mismatch_via_planRecovery",
			facts: recoveryFacts{Tool: "diagnose", ErrorCode: protocol.CodeContractMismatch},
		},
		{
			name:  "via_status_wait",
			facts: recoveryFacts{Tool: "diagnose", ViaStatus: true, StatusWaited: true, ErrorCode: protocol.CodeDeviceBusy},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := planRecovery(tc.facts); got != nil {
				t.Fatalf("%s: expected nil recovery from planRecovery, got %+v", tc.name, got)
			}
			if got := planToolRecovery(tc.facts); got != nil {
				t.Fatalf("%s: expected nil recovery from planToolRecovery, got %+v", tc.name, got)
			}
		})
	}
}
