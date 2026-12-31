package engine

import (
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const testActTextStartP = "P1000000000000001"
const testActTextObsO = "O1000000000000001"

func assertRecoveryShape(t *testing.T, got, want *protocol.Recovery) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("got recovery %+v, want nil", got)
		}
		return
	}
	if got == nil {
		t.Fatalf("got nil recovery, want %+v", want)
	}
	if !protocol.ValidRecovery(got) {
		t.Fatalf("recovery failed ValidRecovery: %+v", got)
	}
	if got.Action != want.Action {
		t.Fatalf("action = %q, want %q", got.Action, want.Action)
	}
	if got.Message != want.Message {
		t.Fatalf("message = %q, want %q", got.Message, want.Message)
	}
	if (got.Call == nil) != (want.Call == nil) {
		t.Fatalf("call = %+v, want %+v", got.Call, want.Call)
	}
	if got.Call != nil {
		if got.Call.Tool != want.Call.Tool {
			t.Fatalf("call.tool = %q, want %q", got.Call.Tool, want.Call.Tool)
		}
		if got.Call.Arguments.Reference != want.Call.Arguments.Reference {
			t.Fatalf("call.arguments.reference = %q, want %q", got.Call.Arguments.Reference, want.Call.Arguments.Reference)
		}
		if got.Call.Arguments.WaitMS != want.Call.Arguments.WaitMS {
			t.Fatalf("call.arguments.wait_ms = %v, want %v", got.Call.Arguments.WaitMS, want.Call.Arguments.WaitMS)
		}
	}
}

func assertNoSecretEcho(t *testing.T, r *protocol.Recovery, secrets ...string) {
	t.Helper()
	if r == nil {
		return
	}
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if strings.Contains(r.Message, s) {
			t.Fatalf("recovery message leaked user text %q: %q", s, r.Message)
		}
		if r.Call != nil && strings.Contains(r.Call.Arguments.Reference, s) {
			t.Fatalf("recovery call leaked user text %q: %+v", s, r.Call)
		}
	}
}

func TestPlanActTextStaticRecovery(t *testing.T) {
	tests := []struct {
		name  string
		facts recoveryFacts
		want  *protocol.Recovery
	}{
		{
			name: "static submit flag set",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				Rec:       opRecoveryRecord{ActStaticSubmitFailed: true},
				ErrorCode: protocol.CodeNoSafePoint,
			},
			want: recR("Choose a valid submit target from the same observation."),
		},
		{
			name: "submit stage invalid_target",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorStage: textStageSubmit, ErrorCode: protocol.CodeInvalidTarget,
			},
			want: recR("Choose a valid submit target from the same observation."),
		},
		{
			name: "submit stage unsupported_node_action",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorStage: textStageSubmit, ErrorCode: protocol.CodeNodeUnsupported,
			},
			want: recR("Choose a valid submit target from the same observation."),
		},
		{
			name: "submit stage node_not_found",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorStage: textStageSubmit, ErrorCode: protocol.CodeNodeNotFound,
			},
			want: recR("Choose a valid submit target from the same observation."),
		},
		{
			name: "submit stage node_disabled",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorStage: textStageSubmit, ErrorCode: protocol.CodeNodeDisabled,
			},
			want: recR("Choose a valid submit target from the same observation."),
		},
		{
			name: "text_target_uncertain not editable",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorCode: protocol.CodeTextTargetUnknown, ErrorStage: textStageTarget, ErrorReason: textReasonTargetNotEditable,
			},
			want: recR("Choose an enabled editable field that permits this input."),
		},
		{
			name: "text_target_uncertain protected",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorCode: protocol.CodeTextTargetUnknown, ErrorStage: textStageTarget, ErrorReason: textReasonTargetProtected,
			},
			want: recR("Choose an enabled editable field that permits this input."),
		},
		{
			name: "text_too_long",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorCode: protocol.CodeTextTooLong,
			},
			want: recR("Shorten the input to fit the supported limit."),
		},
		{
			name: "plain target node_not_found falls through",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorCode: protocol.CodeNodeNotFound, ErrorStage: textStageTarget,
			},
			want: nil,
		},
		{
			name: "plain target node_disabled falls through",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorCode: protocol.CodeNodeDisabled, ErrorStage: textStageTarget,
			},
			want: nil,
		},
		{
			name: "plain target invalid_coordinates falls through",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorCode: protocol.CodeInvalidCoordinates,
			},
			want: nil,
		},
		{
			name: "plain target unsupported_node_action falls through",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: false,
				ErrorCode: protocol.CodeNodeUnsupported, ErrorStage: textStageTarget,
			},
			want: nil,
		},
		{
			name: "claimed operation never matches static rules",
			facts: recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: true,
				ErrorCode: protocol.CodeTextTargetUnknown, ErrorStage: textStageFocus, ErrorReason: textReasonFocusUnconfirmed,
				Rec: opRecoveryRecord{ActStaticSubmitFailed: true},
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActTextStaticRecovery(tc.facts)
			assertRecoveryShape(t, got, tc.want)
			assertNoSecretEcho(t, got, "s3cr3t-password", "too-long-payload")
		})
	}
}

func TestPlanActTextUncertainOrPartialRecoveryRowsAndPriority(t *testing.T) {
	liveNoO := recoveryFacts{
		Tool: "act", ActAction: "text", Claimed: true,
		OrigSessionLive: true, ObserveTargetP: testActTextStartP,
	}
	withObs := func(f recoveryFacts) recoveryFacts {
		f.DeliveredNewO = testActTextObsO
		f.DeliveredNewOEffective = true
		return f
	}
	makeObserveRec := func(msg string) *protocol.Recovery {
		return protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(testActTextStartP), msg)
	}

	tests := []struct {
		name  string
		facts recoveryFacts
		want  *protocol.Recovery
	}{
		{
			name: "STOP wins over partial and submit unknown",
			facts: func() recoveryFacts {
				f := withObs(liveNoO)
				f.OrigSessionStop = true
				f.Outcome = OutcomePartial
				f.ErrorCode = protocol.CodeTextSubmitNotExecuted
				f.TextInputSubmit = protocol.TextInputUncertain
				return f
			}(),
			want: recT(),
		},
		{
			name: "partial by error code with delivered O -> C",
			facts: func() recoveryFacts {
				f := withObs(liveNoO)
				f.ErrorCode = protocol.CodeTextSubmitNotExecuted
				return f
			}(),
			want: recC("Verify the existing text before deciding whether to submit. Do not rewrite it."),
		},
		{
			name: "partial by outcome without delivered O -> O(s)",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomePartial
				return f
			}(),
			want: makeObserveRec("Verify the existing text before deciding whether to submit. Do not rewrite it."),
		},
		{
			name: "partial beats submit unknown and write uncertain",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomePartial
				f.TextInputSubmit = protocol.TextInputUncertain
				f.TextSubmitDispatch = textDispatchUnknown
				f.TextInputWrite = protocol.TextInputUncertain
				f.TextWriteDispatch = textDispatchUnknown
				return f
			}(),
			want: makeObserveRec("Verify the existing text before deciding whether to submit. Do not rewrite it."),
		},
		{
			name: "submit unknown via TextInputSubmit",
			facts: func() recoveryFacts {
				f := withObs(liveNoO)
				f.Outcome = OutcomeUncertain
				f.TextInputWrite = protocol.TextInputExecuted
				f.TextInputSubmit = protocol.TextInputUncertain
				return f
			}(),
			want: recC("Check whether submission took effect before submitting again."),
		},
		{
			name: "submit unknown via TextSubmitDispatch",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomeUncertain
				f.TextSubmitDispatch = textDispatchUnknown
				return f
			}(),
			want: makeObserveRec("Check whether submission took effect before submitting again."),
		},
		{
			name: "submit unknown via text_result_uncertain stage submit beats generic write",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomeUncertain
				f.ErrorCode = protocol.CodeTextResultUnknown
				f.ErrorStage = textStageSubmit
				f.TextWriteDispatch = textDispatchUnknown
				return f
			}(),
			want: makeObserveRec("Check whether submission took effect before submitting again."),
		},
		{
			name: "focus_unconfirmed via reason (timeout) with delivered O",
			facts: func() recoveryFacts {
				f := withObs(liveNoO)
				f.Outcome = OutcomeUncertain
				f.ErrorCode = protocol.CodeActionUnknown
				f.ErrorStage = textStageFocus
				f.ErrorReason = textReasonFocusUnconfirmed
				f.TextFocusDispatch = textDispatchUnknown
				f.TextWriteDispatch = textDispatchNotAttempted
				return f
			}(),
			want: recC("Check which field has focus before entering text."),
		},
		{
			name: "focus_unconfirmed via CodeTextTargetUnknown claimed write not unknown",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomeUncertain
				f.ErrorCode = protocol.CodeTextTargetUnknown
				f.ErrorStage = textStageFocus
				f.TextWriteDispatch = textDispatchNotAttempted
				f.TextInputWrite = protocol.TextInputNotExecuted
				return f
			}(),
			want: makeObserveRec("Check which field has focus before entering text."),
		},
		{
			name: "focus_unconfirmed beats generic OutcomeUncertain",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomeUncertain
				f.ErrorCode = protocol.CodeTextTargetUnknown
				f.ErrorReason = textReasonNoUniqueTarget
				f.TextFocusDispatch = textDispatchDispatched
				f.TextWriteDispatch = textDispatchNotDispatched
				f.TextInputWrite = protocol.TextInputNotExecuted
				return f
			}(),
			want: makeObserveRec("Check which field has focus before entering text."),
		},
		{
			name: "claimed CodeTextTargetUnknown with proven OutcomeNotExecuted falls through",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomeNotExecuted
				f.ErrorCode = protocol.CodeTextTargetUnknown
				f.ErrorStage = textStageTarget
				f.ErrorReason = textReasonTargetUnconfirmed
				f.TextFocusDispatch = textDispatchNotAttempted
				f.TextWriteDispatch = textDispatchNotAttempted
				f.TextInputWrite = protocol.TextInputNotExecuted
				return f
			}(),
			want: nil,
		},
		{
			name: "write_rejected (text_result_uncertain) with delivered O",
			facts: func() recoveryFacts {
				f := withObs(liveNoO)
				f.Outcome = OutcomeUncertain
				f.ErrorCode = protocol.CodeTextResultUnknown
				f.ErrorStage = textStageWrite
				f.ErrorReason = textReasonWriteRejected
				f.TextWriteDispatch = textDispatchDispatched
				f.TextInputWrite = protocol.TextInputUncertain
				return f
			}(),
			want: recC("Check the field before writing again. The input may still take effect."),
		},
		{
			name: "write-only receipt unknown via TextWriteDispatch",
			facts: func() recoveryFacts {
				f := liveNoO
				f.TextInputWrite = ""
				f.TextInputSubmit = ""
				f.TextWriteDispatch = textDispatchUnknown
				return f
			}(),
			want: makeObserveRec("Check the field before writing again. The input may still take effect."),
		},
		{
			name: "write uncertain via TextInputWrite",
			facts: func() recoveryFacts {
				f := liveNoO
				f.TextInputWrite = protocol.TextInputUncertain
				return f
			}(),
			want: makeObserveRec("Check the field before writing again. The input may still take effect."),
		},
		{
			name: "generic OutcomeUncertain fallback",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomeUncertain
				return f
			}(),
			want: makeObserveRec("Check the field before writing again. The input may still take effect."),
		},
		{
			name: "executed clean returns nil",
			facts: func() recoveryFacts {
				f := withObs(liveNoO)
				f.Outcome = OutcomeExecuted
				f.TextInputWrite = protocol.TextInputExecuted
				f.TextInputSubmit = protocol.TextInputExecuted
				return f
			}(),
			want: nil,
		},
		{
			name: "not executed clean returns nil",
			facts: func() recoveryFacts {
				f := liveNoO
				f.Outcome = OutcomeNotExecuted
				return f
			}(),
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActTextUncertainOrPartialRecovery(tc.facts)
			assertRecoveryShape(t, got, tc.want)
			assertNoSecretEcho(t, got, "private-message", "otp-123456")
		})
	}
}

func TestPlanActTextVerifyRulesAndBlockers(t *testing.T) {
	base := recoveryFacts{
		Tool: "act", ActAction: "text", Claimed: true,
		Outcome:         OutcomePartial,
		ErrorCode:       protocol.CodeTextSubmitNotExecuted,
		OrigSessionLive: true, ObserveTargetP: testActTextStartP,
	}
	wantMsg := "Verify the existing text before deciding whether to submit. Do not rewrite it."
	wantC := recC(wantMsg)
	wantO := protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(testActTextStartP), wantMsg)

	t.Run("non-replay delivered effective O -> C", func(t *testing.T) {
		f := base
		f.DeliveredNewO = testActTextObsO
		f.DeliveredNewOEffective = true
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantC)
	})

	t.Run("non-replay delivered ineffective O -> O(s)", func(t *testing.T) {
		f := base
		f.DeliveredNewO = testActTextObsO
		f.DeliveredNewOEffective = false
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantO)
	})

	t.Run("non-replay undelivered current effective O does not suppress O(s)", func(t *testing.T) {
		f := base
		f.HasCurrentEffectiveO = true
		f.CurrentEffectiveOID = testActTextObsO
		f.CurrentOIsNewerOrSame = true
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantO)
	})

	t.Run("replay live session with current O newer or same -> C", func(t *testing.T) {
		f := base
		f.Replay = true
		f.CurrentOIsNewerOrSame = true
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantC)
	})

	t.Run("replay live session without newer or same O -> O(s)", func(t *testing.T) {
		f := base
		f.Replay = true
		f.CurrentOIsNewerOrSame = false
		f.DeliveredNewO = testActTextObsO
		f.DeliveredNewOEffective = true
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantO)
	})

	t.Run("replay dead session -> C without switching session", func(t *testing.T) {
		f := base
		f.Replay = true
		f.OrigSessionLive = false
		f.SessionActive = true
		f.SessionOwnAgent = true
		f.CurrentOIsNewerOrSame = true
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantC)
	})

	t.Run("live session missing ObserveTargetP -> C not S", func(t *testing.T) {
		f := base
		f.ObserveTargetP = ""
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantC)
	})

	t.Run("dead session without delivered O -> C", func(t *testing.T) {
		f := base
		f.OrigSessionLive = false
		assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantC)
	})

	blockers := []struct {
		name string
		set  func(*recoveryFacts)
	}{
		{"LiveLedgerCorrupt", func(f *recoveryFacts) { f.LiveLedgerCorrupt = true }},
		{"LiveLedgerUnavailable", func(f *recoveryFacts) { f.LiveLedgerUnavailable = true }},
		{"LiveLedgerAdvancing", func(f *recoveryFacts) { f.LiveLedgerAdvancing = true }},
		{"LiveRecovering", func(f *recoveryFacts) { f.LiveRecovering = true }},
		{"LiveControlSyncPending", func(f *recoveryFacts) { f.LiveControlSyncPending = true }},
		{"LiveDeviceUnavailable", func(f *recoveryFacts) { f.LiveDeviceUnavailable = true }},
		{"LiveDeviceInitializing", func(f *recoveryFacts) { f.LiveDeviceInitializing = true }},
		{"LiveDeviceLocked", func(f *recoveryFacts) { f.LiveDeviceLocked = true }},
		{"LiveDeviceNotAwake", func(f *recoveryFacts) { f.LiveDeviceNotAwake = true }},
		{"LiveModeNotSelected", func(f *recoveryFacts) { f.LiveModeNotSelected = true }},
		{"LiveStopUnavailable", func(f *recoveryFacts) { f.LiveStopUnavailable = true }},
		{"LiveControlUnavailable", func(f *recoveryFacts) { f.LiveControlUnavailable = true }},
		{"LiveVirtualControlUI", func(f *recoveryFacts) { f.LiveVirtualControlUI = true }},
		{"LiveShellPending", func(f *recoveryFacts) { f.LiveShellPending = true }},
		{"LiveWorkBusy", func(f *recoveryFacts) { f.LiveWorkBusy = true }},
		{"LiveManualExecAuth", func(f *recoveryFacts) { f.LiveManualExecAuth = true }},
	}
	for _, b := range blockers {
		t.Run("blocker "+b.name+" degrades V to C", func(t *testing.T) {
			f := base
			b.set(&f)
			assertRecoveryShape(t, planActTextUncertainOrPartialRecovery(f), wantC)
		})
	}
}

func TestPlanActTextExecutedWarningRecovery(t *testing.T) {
	tests := []struct {
		name     string
		warnings []string
		want     *protocol.Recovery
	}{
		{
			name:     "newline only",
			warnings: []string{warnTextEnterNewline},
			want:     recC("Check whether submission occurred. Do not repeat Enter blindly."),
		},
		{
			name:     "readback mismatch only",
			warnings: []string{warnTextReadbackMismatch},
			want:     recC("Verify the field and submission state before writing again."),
		},
		{
			name:     "readback unavailable only",
			warnings: []string{warnTextReadbackUnavailable},
			want:     recC("Verify the field and submission state before writing again."),
		},
		{
			name:     "focus conflict only",
			warnings: []string{warnTextFocusConflict},
			want:     recC("Check the intended field before further input."),
		},
		{
			name:     "priority newline over readback mismatch and focus",
			warnings: []string{warnTextFocusConflict, warnTextReadbackMismatch, warnTextEnterNewline},
			want:     recC("Check whether submission occurred. Do not repeat Enter blindly."),
		},
		{
			name:     "priority newline over readback unavailable and focus",
			warnings: []string{warnTextFocusConflict, warnTextReadbackUnavailable, warnTextEnterNewline},
			want:     recC("Check whether submission occurred. Do not repeat Enter blindly."),
		},
		{
			name:     "priority readback mismatch over focus",
			warnings: []string{warnTextFocusConflict, warnTextReadbackMismatch},
			want:     recC("Verify the field and submission state before writing again."),
		},
		{
			name:     "priority readback unavailable over focus",
			warnings: []string{warnTextFocusConflict, warnTextReadbackUnavailable},
			want:     recC("Verify the field and submission state before writing again."),
		},
		{
			name:     "non-text warning falls through",
			warnings: []string{"action_assumed", "ambiguous_point"},
			want:     nil,
		},
		{
			name:     "no warnings returns nil",
			warnings: nil,
			want:     nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := recoveryFacts{
				Tool: "act", ActAction: "text", Claimed: true, Outcome: OutcomeExecuted,
				Warnings: tc.warnings,
			}
			got := planActTextExecutedWarningRecovery(f)
			assertRecoveryShape(t, got, tc.want)
			assertNoSecretEcho(t, got, "typed-value", "readback-value")
		})
	}
}
