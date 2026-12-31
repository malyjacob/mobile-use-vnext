package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English message constants for act.text (act/text.md).
const (
	msgActTextTargetUncertain  = "Choose an enabled editable field that permits this input."
	msgActTextTooLong          = "Shorten the input to fit the supported limit."
	msgActTextStaticSubmit     = "Choose a valid submit target from the same observation."
	msgActTextFocusUnconfirmed = "Check which field has focus before entering text."
	msgActTextResultUncertain  = "Check the field before writing again. The input may still take effect."
	msgActTextSubmitUncertain  = "Check whether submission took effect before submitting again."
	msgActTextSubmitNotExec    = "Verify the existing text before deciding whether to submit. Do not rewrite it."
	msgActTextEnterNewline     = "Check whether submission occurred. Do not repeat Enter blindly."
	msgActTextReadbackIssue    = "Verify the field and submission state before writing again."
	msgActTextFocusConflict    = "Check the intended field before further input."
)

// Warning codes emitted by act.text (checked in strict priority order).
const (
	warnTextEnterNewline        = "text_enter_newline"
	warnTextReadbackMismatch    = "text_readback_mismatch"
	warnTextReadbackUnavailable = "text_readback_unavailable"
	warnTextFocusConflict       = "text_focus_conflict"
)

// planActTextStaticRecovery implements act/text.md pre-claim static rules.
// Plain node_not_found, node_disabled, invalid_coordinates, and non-submit
// unsupported_node_action return nil and fall through to recovery_act.go.
func planActTextStaticRecovery(f recoveryFacts) *protocol.Recovery {
	if f.Claimed {
		return nil
	}
	if f.Rec.ActStaticSubmitFailed || (f.ErrorStage == textStageSubmit && isActTextStaticSubmitError(f.ErrorCode)) {
		return recR(msgActTextStaticSubmit)
	}
	switch f.ErrorCode {
	case protocol.CodeTextTargetUnknown:
		return recR(msgActTextTargetUncertain)
	case protocol.CodeTextTooLong:
		return recR(msgActTextTooLong)
	default:
		return nil
	}
}

func isActTextStaticSubmitError(code string) bool {
	switch code {
	case protocol.CodeInvalidTarget, protocol.CodeNodeUnsupported,
		protocol.CodeNodeNotFound, protocol.CodeNodeDisabled:
		return true
	}
	return false
}

// planActTextUncertainOrPartialRecovery implements act/text.md post-claim and
// post-dispatch V rules in strict priority order:
//  0. STOP / active mode-switch revocation -> T
//  1. text_submit_not_executed or OutcomePartial (write confirmed, submit not sent)
//  2. submit dispatch result unknown (prioritized over generic write rules)
//  3. focus_unconfirmed (focus tapped, focus unconfirmed, text not written)
//  4. text_result_uncertain / write_rejected / write receipt unknown / uncertain
func planActTextUncertainOrPartialRecovery(f recoveryFacts) *protocol.Recovery {
	if r := planCommonStop(f); r != nil {
		return r
	}
	if f.ErrorCode == protocol.CodeTextSubmitNotExecuted || f.Outcome == OutcomePartial {
		return actTextVerify(f, msgActTextSubmitNotExec)
	}
	if f.TextInputSubmit == protocol.TextInputUncertain ||
		f.TextSubmitDispatch == textDispatchUnknown ||
		(f.ErrorCode == protocol.CodeTextResultUnknown && f.ErrorStage == textStageSubmit) {
		return actTextVerify(f, msgActTextSubmitUncertain)
	}
	if f.ErrorReason == textReasonFocusUnconfirmed ||
		(f.ErrorCode == protocol.CodeTextTargetUnknown && f.Claimed &&
			f.Outcome != OutcomeNotExecuted &&
			f.TextWriteDispatch != textDispatchUnknown &&
			f.TextInputWrite != protocol.TextInputExecuted) {
		return actTextVerify(f, msgActTextFocusUnconfirmed)
	}
	if f.ErrorCode == protocol.CodeTextResultUnknown ||
		f.TextInputWrite == protocol.TextInputUncertain ||
		f.TextWriteDispatch == textDispatchUnknown ||
		f.Outcome == OutcomeUncertain {
		return actTextVerify(f, msgActTextResultUncertain)
	}
	return nil
}

// planActTextExecutedWarningRecovery implements act/text.md executed warning
// rules in strict priority order: newline -> readback -> focus.
func planActTextExecutedWarningRecovery(f recoveryFacts) *protocol.Recovery {
	if hasWarning(f, warnTextEnterNewline) {
		return recC(msgActTextEnterNewline)
	}
	if hasWarning(f, warnTextReadbackMismatch) || hasWarning(f, warnTextReadbackUnavailable) {
		return recC(msgActTextReadbackIssue)
	}
	if hasWarning(f, warnTextFocusConflict) {
		return recC(msgActTextFocusConflict)
	}
	return nil
}

// actTextVerify implements act/README.md step 2 (V verification) without
// depending on recovery_act.go helpers. It never switches session and never
// assumes the caller received an undelivered observation.
func actTextVerify(f recoveryFacts, msg string) *protocol.Recovery {
	if (!f.Replay && f.DeliveredNewO != "" && f.DeliveredNewOEffective) ||
		(f.Replay && f.OrigSessionLive && f.CurrentOIsNewerOrSame) {
		return recC(msg)
	}
	if f.OrigSessionLive && f.ObserveTargetP != "" && !hasActTextObserveBlocker(f) {
		return recO(f, f.ObserveTargetP, msg)
	}
	return recC(msg)
}

func hasActTextObserveBlocker(f recoveryFacts) bool {
	return f.LiveLedgerCorrupt ||
		f.LiveLedgerUnavailable ||
		f.LiveLedgerAdvancing ||
		f.LiveRecovering ||
		f.LiveControlSyncPending ||
		f.LiveDeviceUnavailable ||
		f.LiveDeviceInitializing ||
		f.LiveDeviceLocked ||
		f.LiveDeviceNotAwake ||
		f.LiveModeNotSelected ||
		f.LiveStopUnavailable ||
		f.LiveControlUnavailable ||
		f.LiveVirtualControlUI ||
		f.LiveShellPending ||
		f.LiveWorkBusy ||
		f.LiveManualExecAuth
}
