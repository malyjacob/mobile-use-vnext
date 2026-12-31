package engine

import (
	"bytes"
	"encoding/json/jsontext"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func assertRecoveryEqual(t *testing.T, name string, got, want *protocol.Recovery) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("%s: expected nil recovery, got %+v (call=%+v msg=%q)", name, got, got.Call, got.Message)
		}
		return
	}
	if got == nil {
		t.Fatalf("%s: expected recovery %+v, got nil", name, want)
	}
	if !protocol.ValidRecovery(got) {
		t.Fatalf("%s: recovery failed protocol.ValidRecovery: %+v", name, got)
	}
	if got.Action != want.Action {
		t.Fatalf("%s: action = %q, want %q", name, got.Action, want.Action)
	}
	if got.Message != want.Message {
		t.Fatalf("%s: message = %q, want %q", name, got.Message, want.Message)
	}
	if (got.Call == nil) != (want.Call == nil) {
		t.Fatalf("%s: call = %+v, want %+v", name, got.Call, want.Call)
	}
	if got.Call != nil {
		if got.Call.Tool != want.Call.Tool {
			t.Fatalf("%s: call.tool = %q, want %q", name, got.Call.Tool, want.Call.Tool)
		}
		if got.Call.Arguments.Kind != want.Call.Arguments.Kind ||
			got.Call.Arguments.Reference != want.Call.Arguments.Reference ||
			got.Call.Arguments.Scope != want.Call.Arguments.Scope {
			t.Fatalf("%s: call.arguments = %+v, want %+v", name, got.Call.Arguments, want.Call.Arguments)
		}
		if (got.Call.Arguments.WaitMS == nil) != (want.Call.Arguments.WaitMS == nil) {
			t.Fatalf("%s: call.arguments.wait_ms = %v, want %v", name, got.Call.Arguments.WaitMS, want.Call.Arguments.WaitMS)
		}
		if got.Call.Arguments.WaitMS != nil && *got.Call.Arguments.WaitMS != *want.Call.Arguments.WaitMS {
			t.Fatalf("%s: call.arguments.wait_ms = %d, want %d", name, *got.Call.Arguments.WaitMS, *want.Call.Arguments.WaitMS)
		}
	}

	// Verify strict JSON roundtrip.
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf)
	if err := got.MarshalJSONTo(enc); err != nil {
		t.Fatalf("%s: MarshalJSONTo failed: %v", name, err)
	}
	dec := jsontext.NewDecoder(bytes.NewReader(buf.Bytes()))
	var rt protocol.Recovery
	if err := rt.UnmarshalJSONFrom(dec); err != nil {
		t.Fatalf("%s: UnmarshalJSONFrom failed on %s: %v", name, buf.String(), err)
	}
	if !protocol.ValidRecovery(&rt) {
		t.Fatalf("%s: roundtripped recovery invalid: %+v", name, rt)
	}
	if rt.Action != got.Action || rt.Message != got.Message || (rt.Call == nil) != (got.Call == nil) {
		t.Fatalf("%s: roundtrip mismatch: got %+v, rt %+v", name, got, rt)
	}
	if rt.Call != nil {
		if rt.Call.Tool != got.Call.Tool ||
			rt.Call.Arguments.Kind != got.Call.Arguments.Kind ||
			rt.Call.Arguments.Reference != got.Call.Arguments.Reference ||
			rt.Call.Arguments.Scope != got.Call.Arguments.Scope {
			t.Fatalf("%s: roundtrip call mismatch: got %+v, rt %+v", name, got.Call, rt.Call)
		}
		if (rt.Call.Arguments.WaitMS == nil) != (got.Call.Arguments.WaitMS == nil) {
			t.Fatalf("%s: roundtrip wait_ms presence mismatch", name)
		}
		if rt.Call.Arguments.WaitMS != nil && *rt.Call.Arguments.WaitMS != *got.Call.Arguments.WaitMS {
			t.Fatalf("%s: roundtrip wait_ms = %d, want %d", name, *rt.Call.Arguments.WaitMS, *got.Call.Arguments.WaitMS)
		}
	}
}

func TestRecoveryStart(t *testing.T) {
	cases := []struct {
		name  string
		facts recoveryFacts
		want  *protocol.Recovery
	}{
		{
			name: "stop_takes_precedence",
			facts: recoveryFacts{
				Tool:            "start",
				ErrorCode:       protocol.CodeStopped,
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "session_exists_own_active_with_s",
			facts: recoveryFacts{
				Tool:            "start",
				ErrorCode:       protocol.CodeSessionExists,
				SessionExists:   true,
				SessionOwnAgent: true,
				SessionActive:   true,
				ObserveTargetP:  "Pstart1",
			},
			want: protocol.RecoveryCheckCall(
				protocol.RecoveryCallObserve("Pstart1"),
				"Check whether the existing session is suitable for the current task.",
			),
		},
		{
			name: "session_exists_own_starting",
			facts: recoveryFacts{
				Tool:            "start",
				ErrorCode:       protocol.CodeSessionExists,
				SessionExists:   true,
				SessionOwnAgent: true,
				SessionStarting: true,
				ObserveTargetP:  "Pstart1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "session_exists_own_active_unresolvable_s",
			facts: recoveryFacts{
				Tool:            "start",
				ErrorCode:       protocol.CodeSessionExists,
				SessionExists:   true,
				SessionOwnAgent: true,
				SessionActive:   true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "session_exists_other_agent_no_foreign_p",
			facts: recoveryFacts{
				Tool:             "start",
				ErrorCode:        protocol.CodeSessionExists,
				SessionExists:    true,
				SessionOwnAgent:  false,
				SessionActive:    true,
				SessionStartOpID: "Pforeign",
				ObserveTargetP:   "Pforeign",
				BlockingWorkOpID: "Pforeign",
			},
			want: protocol.RecoveryCheckCall(
				protocol.RecoveryCallStatusSelf(),
				"Wait for the device to become available.",
			),
		},
		{
			name: "device_busy_even_with_known_b",
			facts: recoveryFacts{
				Tool:             "start",
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: "Pwork1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "control_sync_pending",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: "control_sync_pending",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "recovering",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeRecovering,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "recovery_pending",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: "recovery_pending",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_unavailable_transient",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDeviceUnavailable,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "primary_display_missing_reason",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDisplayUnavailable,
				Rec:       opRecoveryRecord{StartFailureReason: startReasonPrimaryDisplayMissing},
			},
			want: protocol.RecoveryUser("Ask the user to check the selected display mode in the control app."),
		},
		{
			name: "no_display_recorded_code",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: "no_display_recorded",
			},
			want: protocol.RecoveryUser("Ask the user to check the selected display mode in the control app."),
		},
		{
			name: "logical_size_failed",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDeviceUnavailable,
				Rec:       opRecoveryRecord{StartFailureReason: startReasonLogicalSizeFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "pre_create_ledger_failed",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDeviceUnavailable,
				Rec:       opRecoveryRecord{StartFailureReason: startReasonPreCreateLedgerFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_unavailable_unattributed",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDisplayUnavailable,
				Outcome:   OutcomeNotExecuted,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_create_failed_not_dispatched",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDisplayCreate,
				Outcome:   OutcomeNotExecuted,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_create_failed_reason_not_dispatched",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDisplayCreate,
				Rec:       opRecoveryRecord{StartFailureReason: startReasonCreateNotDispatched},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_create_uncertain_cleanup_pending",
			facts: recoveryFacts{
				Tool:               "start",
				ErrorCode:          protocol.CodeDisplayCreate,
				Outcome:            OutcomeUncertain,
				OrigSessionEnded:   true,
				CleanupState:       protocol.CleanupPending,
				CleanupPendingOpID: "Pstart2",
			},
			want: protocol.RecoveryCheckCall(
				protocol.RecoveryCallStatusOpWait("Pstart2"),
				"Check the previous session's cleanup state.",
			),
		},
		{
			name: "display_create_uncertain_cleanup_not_advancing",
			facts: recoveryFacts{
				Tool:             "start",
				ErrorCode:        protocol.CodeDisplayCreate,
				Outcome:          OutcomeUncertain,
				OrigSessionEnded: true,
				CleanupState:     protocol.CleanupUnconfirmed,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "first_obs_control_ui_by_obs_code",
			facts: recoveryFacts{
				Tool:             "start",
				Phase:            "first_observation_failed",
				Outcome:          OutcomeExecuted,
				OrigSessionEnded: true,
				Rec:              opRecoveryRecord{ObsErrorCode: protocol.CodeControlUI},
			},
			want: protocol.RecoveryUser("Ask the user to move the control app off the virtual display."),
		},
		{
			name: "first_obs_control_ui_by_reason",
			facts: recoveryFacts{
				Tool:             "start",
				Phase:            "first_observation_failed",
				Outcome:          OutcomeExecuted,
				OrigSessionEnded: true,
				Rec:              opRecoveryRecord{StartFailureReason: startReasonFirstObsControlUI},
			},
			want: protocol.RecoveryUser("Ask the user to move the control app off the virtual display."),
		},
		{
			name: "first_obs_ended_display_lost",
			facts: recoveryFacts{
				Tool:             "start",
				Phase:            "first_observation_failed",
				Outcome:          OutcomeExecuted,
				OrigSessionEnded: true,
				Rec:              opRecoveryRecord{ObsErrorCode: protocol.CodeStaleScreen},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "first_obs_ended_by_reason",
			facts: recoveryFacts{
				Tool:    "start",
				Phase:   "first_observation_failed",
				Outcome: OutcomeExecuted,
				Rec:     opRecoveryRecord{StartFailureReason: startReasonFirstObsEnded},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "first_obs_active_tree_too_large",
			facts: recoveryFacts{
				Tool:          "start",
				Phase:         "first_observation_failed",
				Outcome:       OutcomeExecuted,
				SnapTargetRef: "Pstart3",
				Rec:           opRecoveryRecord{ObsErrorCode: protocol.CodeTreeTooLarge},
			},
			want: protocol.RecoveryCheckCall(
				protocol.RecoveryCallSnap("Pstart3"),
				"Inspect the current screen visually. Input requires a ready observation.",
			),
		},
		{
			name: "first_obs_active_hierarchy_unavailable",
			facts: recoveryFacts{
				Tool:           "start",
				Phase:          "first_observation_failed",
				Outcome:        OutcomeExecuted,
				ObserveTargetP: "Pstart4",
				Rec:            opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("Pstart4"), ""),
		},
		{
			name: "common_device_locked",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDeviceLocked,
			},
			want: protocol.RecoveryUser(msgDeviceLocked),
		},
		{
			name: "common_device_not_interactive",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeDeviceNotAwake,
			},
			want: protocol.RecoveryUser(msgDeviceNotInteractive),
		},
		{
			name: "common_mode_not_selected",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeModeNotSelected,
			},
			want: protocol.RecoveryUser(msgModeNotSelected),
		},
		{
			name: "common_stop_unavailable",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeStopUnavailable,
			},
			want: protocol.RecoveryUser(msgStopUnavailable),
		},
		{
			name: "common_control_unavailable",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: protocol.CodeControlUnavailable,
			},
			want: protocol.RecoveryUser(msgControlUnavailable),
		},
		{
			name: "common_ledger_corrupt",
			facts: recoveryFacts{
				Tool:      "start",
				ErrorCode: "ledger_corrupt",
			},
			want: protocol.RecoveryUser(msgLedgerCorrupt),
		},
		{
			name: "success_active",
			facts: recoveryFacts{
				Tool:    "start",
				Phase:   "active",
				Outcome: OutcomeExecuted,
			},
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.facts)
			assertRecoveryEqual(t, tc.name, got, tc.want)
		})
	}
}
