package protocol

// DiagnosisErrorOf selects scalar public details only. It deliberately has no
// generic fallback for message, detail maps, operation IDs or candidate refs.
func DiagnosisErrorOf(phase string, err *Error) *DiagnosisError {
	v := &DiagnosisError{Phase: phase, Code: err.Code}
	reason, _ := err.Details["reason"].(string)
	scope, _ := err.Details["scope"].(string)
	stage, _ := err.Details["stage"].(string)
	retry, _ := err.Details["retry_parameter"].(string)
	switch err.Code {
	case CodeDeviceBusy:
		if oneOf(reason, "queue_full queue_timeout") {
			v.Reason = reason
		}
	case "end_refused_borrowed", "close_refused_borrowed":
		if retry == "allow_borrowed" {
			v.RetryParameter = retry
		}
	case "kill_refused_playback":
		if retry == "allow_stop_playback" {
			v.RetryParameter = retry
		}
	case CodeTargetChanged:
		if oneOf(reason, "child_changed target_missing target_ambiguous lineage_changed capability_changed scroll_scope_changed trajectory_blocked scope_blocked point_changed") {
			v.Reason = reason
		}
	case "no_safe_point", "no_safe_trajectory", "ambiguous_point", "invalid_target", "action_unsupported", "node_disabled", "target_protected":
		if oneOf(reason, "root context no_geometry target_missing_action target_has_other_action ancestor_missing_action ancestor_invalid no_interactive_ancestor blocked ambiguous owner_mismatch mixed competing_targets trajectory_blocked insufficient_travel no_scroll_container") {
			v.Reason = reason
		}
		if oneOf(scope, "target point ancestor") {
			v.Scope = scope
		}
	case "text_target_uncertain", "action_result_uncertain", "text_result_uncertain", "text_submit_not_executed", "control_revoked":
		if oneOf(stage, "target focus write submit") {
			v.Stage = stage
		}
		if oneOf(reason, "target_not_editable target_protected target_unconfirmed focus_unconfirmed focus_not_sent no_unique_target dispatch_not_sent receipt_unknown rpc_result_invalid write_rejected submit_target_unconfirmed submit_context_unconfirmed submit_disabled submit_scope_blocked submit_not_sent submit_unconfirmed authorization_revoked deadline_exceeded") {
			v.Reason = reason
		}
	}
	return v
}
func (v *DiagnosisError) valid() bool {
	if !diagError(v.Code) || v.Phase == "" {
		return false
	}
	return *v == *DiagnosisErrorOf(v.Phase, &Error{Code: v.Code, Details: map[string]any{"reason": v.Reason, "stage": v.Stage, "scope": v.Scope, "retry_parameter": v.RetryParameter}})
}
