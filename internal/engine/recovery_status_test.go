package engine

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func assertStatusRecoveryValid(t *testing.T, r *protocol.Recovery) {
	t.Helper()
	if r == nil {
		return
	}
	if !protocol.ValidRecovery(r) {
		t.Fatalf("emitted invalid recovery: %+v", r)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal recovery %+v: %v", r, err)
	}
	var got protocol.Recovery
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal recovery %s: %v", raw, err)
	}
	assertStatusRecoveryEqual(t, r, &got)
}

func assertStatusRecoveryEqual(t *testing.T, want, got *protocol.Recovery) {
	t.Helper()
	if want == nil && got == nil {
		return
	}
	if want == nil || got == nil {
		t.Fatalf("recovery mismatch:\n  want: %+v\n  got:  %+v", want, got)
	}
	if want.Action != got.Action || want.Message != got.Message {
		t.Fatalf("recovery mismatch:\n  want: %+v\n  got:  %+v", want, got)
	}
	if (want.Call == nil) != (got.Call == nil) {
		t.Fatalf("recovery call presence mismatch:\n  want: %+v\n  got:  %+v", want.Call, got.Call)
	}
	if want.Call == nil {
		return
	}
	if want.Call.Tool != got.Call.Tool {
		t.Fatalf("recovery call tool mismatch: want %q got %q", want.Call.Tool, got.Call.Tool)
	}
	wa, ga := want.Call.Arguments, got.Call.Arguments
	if wa.Kind != ga.Kind || wa.Reference != ga.Reference || wa.Scope != ga.Scope {
		t.Fatalf("recovery call args mismatch:\n  want: %+v\n  got:  %+v", wa, ga)
	}
	if (wa.WaitMS == nil) != (ga.WaitMS == nil) || (wa.WaitMS != nil && *wa.WaitMS != *ga.WaitMS) {
		t.Fatalf("recovery call wait_ms mismatch:\n  want: %v\n  got:  %v", wa.WaitMS, ga.WaitMS)
	}
}

func TestPlanStatusSelfRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "can_start omits recovery",
			f:    recoveryFacts{Tool: "status", ViaStatus: true, StatusView: "self", CanStart: true},
			want: nil,
		},
		{
			name: "can_start with old cleanup pending omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				CanStart: true, CleanupState: protocol.CleanupPending,
			},
			want: nil,
		},
		{
			name: "can_start with old STOP history omits recovery when not live",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				CanStart: true, OrigSessionStop: true, LiveUserStop: false,
			},
			want: nil,
		},
		{
			name: "live user STOP returns T even if can_start true",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				CanStart: true, LiveUserStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "live user STOP waited returns T",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, LiveUserStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "own session exists omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeSessionExists, SessionOwnAgent: true,
			},
			want: nil,
		},
		{
			name: "other agent session exists returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeSessionExists, SessionOwnAgent: false,
			},
			want: protocol.RecoveryCheckMessage(msgStatusOtherSession),
		},
		{
			name: "other agent session exists waited returns same C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000,
				BlockingCode: protocol.CodeSessionExists, SessionOwnAgent: false,
			},
			want: protocol.RecoveryCheckMessage(msgStatusOtherSession),
		},
		{
			name: "device_busy immediate returns W",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeDeviceBusy,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_busy waited returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 1, StatusWaitExhausted: true,
				BlockingCode: protocol.CodeDeviceBusy,
			},
			want: protocol.RecoveryCheckMessage(msgStatusWorkWaited),
		},
		{
			name: "shell_pending immediate returns W",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: "shell_pending",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "shell_pending waited returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusWaitExhausted: true,
				BlockingCode: "shell_pending",
			},
			want: protocol.RecoveryCheckMessage(msgStatusWorkWaited),
		},
		{
			name: "recovering immediate returns W",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeRecovering, LiveRecovering: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "recovery_pending waited returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusWaitExhausted: true,
				BlockingCode: "recovery_pending", LiveRecovering: true,
			},
			want: protocol.RecoveryCheckMessage(msgStatusRecoveryWaited),
		},
		{
			name: "control_sync_pending immediate returns W",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: "control_sync_pending",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "control_sync_pending waited 1ms does NOT escalate to user",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 1, StatusElapsed: time.Millisecond,
				StatusWaitExhausted: true, StatusChanged: false,
				BlockingCode: "control_sync_pending",
			},
			want: protocol.RecoveryCheckMessage(msgStatusShortWaitTransition),
		},
		{
			name: "control_sync_pending waited 3000ms but ctx cut short at 500ms does NOT escalate",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusElapsed: 500 * time.Millisecond,
				StatusWaitExhausted: true, StatusChanged: false,
				BlockingCode: "control_sync_pending",
			},
			want: protocol.RecoveryCheckMessage(msgStatusShortWaitTransition),
		},
		{
			name: "control_sync_pending early transition does NOT escalate",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusElapsed: 3 * time.Second,
				StatusWaitExhausted: false, StatusChanged: true,
				BlockingCode: "control_sync_pending",
			},
			want: protocol.RecoveryCheckMessage(msgStatusShortWaitTransition),
		},
		{
			name: "control_sync_pending waited full 3000ms exhausted escalates to user",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusElapsed: 3 * time.Second,
				StatusWaitExhausted: true, StatusChanged: false,
				BlockingCode: "control_sync_pending",
			},
			want: protocol.RecoveryUser(msgStatusControlSyncUser),
		},
		{
			name: "device_unavailable immediate returns W",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeDeviceUnavailable, LiveDeviceUnavailable: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_unavailable manual auth immediate returns U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeDeviceUnavailable, LiveManualExecAuth: true,
			},
			want: protocol.RecoveryUser(msgExecAuthManual),
		},
		{
			name: "device_unavailable waited 1ms does NOT escalate",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 1, StatusElapsed: time.Millisecond,
				StatusWaitExhausted: true, StatusChanged: false,
				BlockingCode: protocol.CodeDeviceUnavailable, LiveDeviceInitializing: false,
			},
			want: protocol.RecoveryCheckMessage(msgStatusShortWaitTransition),
		},
		{
			name: "device_unavailable initializing waited 3000ms returns C init",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusElapsed: 3 * time.Second,
				StatusWaitExhausted: true, StatusChanged: false,
				BlockingCode: protocol.CodeDeviceUnavailable, LiveDeviceInitializing: true,
			},
			want: protocol.RecoveryCheckMessage(msgStatusDeviceInitWaited),
		},
		{
			name: "device_unavailable initializing waited 1ms returns transition C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 1, StatusElapsed: time.Millisecond,
				StatusWaitExhausted: true, StatusChanged: false,
				BlockingCode: protocol.CodeDeviceUnavailable, LiveDeviceInitializing: true,
			},
			want: protocol.RecoveryCheckMessage(msgStatusShortWaitTransition),
		},
		{
			name: "device_unavailable non-initializing waited 3000ms escalates to user",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusElapsed: 3 * time.Second,
				StatusWaitExhausted: true, StatusChanged: false,
				BlockingCode: protocol.CodeDeviceUnavailable, LiveDeviceInitializing: false,
			},
			want: protocol.RecoveryUser(msgExecAuthManual),
		},
		{
			name: "ledger_unavailable advancing immediate returns W",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: "ledger_unavailable", LiveLedgerAdvancing: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "ledger_unavailable advancing waited returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusWaitExhausted: true,
				BlockingCode: "ledger_unavailable", LiveLedgerAdvancing: true,
			},
			want: protocol.RecoveryCheckMessage(msgStatusLedgerAdvancing),
		},
		{
			name: "ledger_unavailable not advancing immediate returns U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: "ledger_unavailable", LiveLedgerAdvancing: false,
			},
			want: protocol.RecoveryUser(msgStatusLedgerUser),
		},
		{
			name: "ledger_unavailable stopped advancing after wait returns U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				StatusWaited: true, StatusWaitMS: 3000, StatusChanged: true,
				BlockingCode: "ledger_unavailable", LiveLedgerAdvancing: false,
			},
			want: protocol.RecoveryUser(msgStatusLedgerUser),
		},
		{
			name: "device_locked returns common U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeDeviceLocked,
			},
			want: protocol.RecoveryUser(msgDeviceLocked),
		},
		{
			name: "device_not_interactive returns common U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeDeviceNotAwake,
			},
			want: protocol.RecoveryUser(msgDeviceNotInteractive),
		},
		{
			name: "mode_not_selected returns common U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeModeNotSelected,
			},
			want: protocol.RecoveryUser(msgModeNotSelected),
		},
		{
			name: "stop_unavailable returns common U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeStopUnavailable,
			},
			want: protocol.RecoveryUser(msgStopUnavailable),
		},
		{
			name: "control_unavailable returns common U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: protocol.CodeControlUnavailable,
			},
			want: protocol.RecoveryUser(msgControlUnavailable),
		},
		{
			name: "ledger_corrupt returns common U",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: "ledger_corrupt",
			},
			want: protocol.RecoveryUser(msgLedgerCorrupt),
		},
		{
			name: "unknown blocking code omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "self",
				BlockingCode: "some_future_reason",
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.f)
			assertStatusRecoveryValid(t, got)
			assertStatusRecoveryEqual(t, tc.want, got)
		})
	}
}

func TestPlanStatusOperationRecovery(t *testing.T) {
	p := "P1234_1"
	s := "P1234_0"
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "rule 1 target P unresolvable returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OpID: p, OpFound: false, ErrorCode: protocol.CodeOperationUnknown,
			},
			want: protocol.RecoveryCheckMessage(msgStatusUnknownOp),
		},
		{
			name: "rule 1 foreign P not found returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OpID: p, OpFound: false, ErrorCode: protocol.CodeOperationNotFound,
			},
			want: protocol.RecoveryCheckMessage(msgStatusUnknownOp),
		},
		{
			name: "rule 2 closed_before_admission proven not admitted omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OpID: p, OpFound: false,
				RequestClosed: true, RequestClosedNotAdmitted: true,
			},
			want: nil,
		},
		{
			name: "rule 2 closed_before_admission with STOP returns T",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OpID: p, OpFound: false,
				RequestClosed: true, RequestClosedNotAdmitted: true, OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "rule 3 running immediate returns B(p)",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationRunning, Phase: "queued",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait(p), ""),
		},
		{
			name: "rule 3 running waited returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationRunning,
				StatusWaited: true, StatusWaitMS: 5000, StatusWaitExhausted: true,
			},
			want: protocol.RecoveryCheckMessage(msgStatusRunningWaited),
		},
		{
			name: "rule 3 running with STOP returns T",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationRunning,
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "rule 5 finished cleanup pending immediate returns B(p)",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "end", OpID: p, OpFound: true, OpState: OperationFinished,
				CleanupState: protocol.CleanupPending, CleanupPendingOpID: p,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait(p), ""),
		},
		{
			name: "rule 5 finished cleanup pending waited returns C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "end", OpID: p, OpFound: true, OpState: OperationFinished,
				CleanupState: protocol.CleanupPending, CleanupPendingOpID: p,
				StatusWaited: true, StatusWaitMS: 5000, StatusChanged: true,
			},
			want: protocol.RecoveryCheckMessage(msgStatusCleanupWaited),
		},
		{
			name: "rule 5 finished cleanup pending with STOP returns T",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				CleanupState: protocol.CleanupPending, OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "rule 6 ended session normal completion unconfirmed omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, CleanupState: protocol.CleanupUnconfirmed,
				OrigSessionHadSession: true, OrigSessionLive: false,
			},
			want: nil,
		},
		{
			name: "rule 6 ended session uncertain returns verify C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeUncertain, ErrorCode: protocol.CodeActionUnknown,
				OrigSessionHadSession: true, OrigSessionLive: false,
			},
			want: protocol.RecoveryCheckMessage(msgStatusVerifyPrevEffect),
		},
		{
			name: "rule 6 ended session partial returns verify C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomePartial,
				OrigSessionHadSession: true, OrigSessionLive: false,
			},
			want: protocol.RecoveryCheckMessage(msgStatusVerifyPrevEffect),
		},
		{
			name: "rule 6 ended session STOP returns T",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, OrigSessionHadSession: true, OrigSessionLive: false,
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "rule 7 found record with start busy waited=1 replaces W with C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "start", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeNotExecuted, ErrorCode: protocol.CodeDeviceBusy,
				StatusWaited: true, StatusWaitMS: 1,
			},
			want: protocol.RecoveryCheckMessage(msgStatusReplayWaitReplaced),
		},
		{
			name: "rule 7 found record with operation_unknown uses tool rules not rule 1",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "observe", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeNotExecuted, ErrorCode: protocol.CodeOperationUnknown,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "rule 8 normal act missing effective O returns O(s)",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, OrigSessionLive: true, ObserveTargetP: s,
				HasCurrentEffectiveO: false, AnyInFlightWorkOrClaim: false,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(s), ""),
		},
		{
			name: "rule 8 whitelist excludes snap",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: WorkSnap, OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, OrigSessionLive: true, ObserveTargetP: s,
				HasCurrentEffectiveO: false, AnyInFlightWorkOrClaim: false,
			},
			want: nil,
		},
		{
			name: "rule 8 whitelist excludes app list",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: appTool, AppKind: protocol.AppKindList, OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, OrigSessionLive: true, ObserveTargetP: s,
				HasCurrentEffectiveO: false, AnyInFlightWorkOrClaim: false,
			},
			want: nil,
		},
		{
			name: "rule 8 whitelist includes app open",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: appTool, AppKind: protocol.AppKindOpen, OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, OrigSessionLive: true, ObserveTargetP: s,
				HasCurrentEffectiveO: false, AnyInFlightWorkOrClaim: false,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(s), ""),
		},
		{
			name: "rule 9 effective O already exists omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, OrigSessionLive: true, ObserveTargetP: s,
				HasCurrentEffectiveO: true, AnyInFlightWorkOrClaim: false,
			},
			want: nil,
		},
		{
			name: "rule 9 in-flight work or claim omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "operation",
				OrigTool: "act", OpID: p, OpFound: true, OpState: OperationFinished,
				Outcome: OutcomeExecuted, OrigSessionLive: true, ObserveTargetP: s,
				HasCurrentEffectiveO: false, AnyInFlightWorkOrClaim: true,
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.f)
			assertStatusRecoveryValid(t, got)
			assertStatusRecoveryEqual(t, tc.want, got)
		})
	}
}

func TestPlanStatusObservationRecovery(t *testing.T) {
	s := "P1234_0"
	b := "P1234_9"
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "observation_not_found returns S with message",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: false, ErrorCode: protocol.CodeObservationGone,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), msgStatusObsNotFound),
		},
		{
			name: "effective omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateEffective, ObsSessionActive: true,
			},
			want: nil,
		},
		{
			name: "expired in active session returns O(s)",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateExpired,
				ObsSessionActive: true, ObserveTargetP: s,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(s), ""),
		},
		{
			name: "retired in active session returns O(s)",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateRetired,
				ObsSessionActive: true, ObserveTargetP: s,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(s), ""),
		},
		{
			name: "claimed with verified running claimer returns B(b)",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateClaimed,
				ObsSessionActive: true, ClaimingOpID: b,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait(b), ""),
		},
		{
			name: "claimed without evidence returns common C",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateClaimed,
				ObsSessionActive: true,
			},
			want: protocol.RecoveryCheckMessage(msgObsClaimedNoEvidence),
		},
		{
			name: "revoked by user STOP returns T",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateRevoked,
				ObsSessionEnded: true, ObsSessionReason: "user_stop", ObsSessionStop: true,
				ObsCleanupPending: true, ObsCleanupOpID: s,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "revoked by client_end with pending cleanup returns B(cleanupOp)",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateRevoked,
				ObsSessionEnded: true, ObsSessionReason: "client_end",
				ObsCleanupPending: true, ObsCleanupOpID: s,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait(s), ""),
		},
		{
			name: "revoked by client_end completed omits recovery",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateRevoked,
				ObsSessionEnded: true, ObsSessionReason: "client_end",
			},
			want: nil,
		},
		{
			name: "revoked by lease_expired returns S",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateRevoked,
				ObsSessionEnded: true, ObsSessionReason: "lease_expired",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "revoked by device_disconnected returns S",
			f: recoveryFacts{
				Tool: "status", ViaStatus: true, StatusView: "observation",
				ObsFound: true, ObsState: protocol.InputStateRevoked,
				ObsSessionEnded: true, ObsSessionReason: "device_disconnected",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.f)
			assertStatusRecoveryValid(t, got)
			assertStatusRecoveryEqual(t, tc.want, got)
		})
	}
}
