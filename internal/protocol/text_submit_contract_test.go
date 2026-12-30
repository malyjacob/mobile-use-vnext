package protocol

import (
	"net/http"
	"strings"
	"testing"
)

// TestPressEnterIsRetired proves the retired press_enter member is an unknown
// member on every operation branch, never a silently ignored compatibility
// alias: admission fails with the strict 422 invalid_request.
func TestPressEnterIsRetired(t *testing.T) {
	bodies := []string{
		`{"kind":"text","target":{"ref":"n1"},"text":"x","press_enter":true}`,
		`{"kind":"text","target":{"ref":"n1"},"text":"x","press_enter":false}`,
		`{"kind":"text","target":{"ref":"n1"},"text":"x","press_enter":null}`,
		`{"kind":"tap","target":{"ref":"n1"},"press_enter":false}`,
		`{"kind":"long_press","target":{"ref":"n1"},"press_enter":true}`,
		`{"kind":"key","key":"BACK","press_enter":false}`,
		`{"kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4},"press_enter":false}`,
		`{"kind":"scroll","target":{"ref":"n1"},"direction":"down","press_enter":false}`,
	}
	for _, operation := range bodies {
		_, apiErr := actOperation(t, operation)
		if apiErr == nil {
			t.Fatalf("accepted the retired press_enter: %s", operation)
		}
		if apiErr.Code != CodeInvalidRequest || apiErr.HTTPStatus != http.StatusUnprocessableEntity {
			t.Fatalf("press_enter rejection = %s/%d, want %s/422",
				apiErr.Code, apiErr.HTTPStatus, CodeInvalidRequest)
		}
	}
	if _, apiErr := DecodeAct([]byte(`{"reference":"O1","press_enter":false,` +
		`"kind":"text","target":{"ref":"n1"},"text":"x"}`)); apiErr == nil {
		t.Fatal("accepted a top-level press_enter")
	}
}

// TestSubmitAdmissionErrors proves every syntactic and branch rejection is the
// strict 422 invalid_request, including retired auto_submit and submit_ref.
func TestSubmitAdmissionErrors(t *testing.T) {
	cases := []struct {
		name      string
		operation string
	}{
		{"auto_submit_retired_null", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":null}`},
		{"auto_submit_retired_true", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true}`},
		{"auto_submit_retired_false", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false}`},
		{"submit_ref_retired_node", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"n7"}`},
		{"submit_ref_retired_enter", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"enter_key"}`},
		{"submit_null", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":null}`},
		{"submit_int", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":9}`},
		{"submit_bool", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":true}`},
		{"submit_object", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":{}}`},
		{"submit_empty", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":""}`},
		{"submit_enter_key_case", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"Enter_Key"}`},
		{"submit_digits", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"1"}`},
		{"submit_zero", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n0"}`},
		{"submit_padded", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n007"}`},
		{"submit_space", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":" n7"}`},
		{"submit_long", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n` +
			strings.Repeat("7", MaxSubmitLen) + `"}`},
		{"submit_on_tap", `{"kind":"tap","target":{"ref":"n1"},"submit":"n2"}`},
		{"submit_on_long_press", `{"kind":"long_press","target":{"ref":"n1"},"submit":"enter_key"}`},
		{"submit_on_swipe", `{"kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4},"submit":"enter_key"}`},
		{"submit_on_scroll", `{"kind":"scroll","target":{"ref":"n1"},"direction":"down","submit":"enter_key"}`},
		{"submit_on_key", `{"kind":"key","key":"BACK","submit":"enter_key"}`},
		{"submit_on_double_tap", `{"kind":"double_tap","target":{"x":1,"y":2},"submit":"enter_key"}`},
		{"submit_on_pinch", `{"kind":"pinch","target":{"x":1,"y":2},"direction":"expand","submit":"enter_key"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, apiErr := actOperation(t, tc.operation)
			if apiErr == nil {
				t.Fatalf("accepted an invalid text submission member: %s", tc.operation)
			}
			if apiErr.Code != CodeInvalidRequest || apiErr.HTTPStatus != http.StatusUnprocessableEntity {
				t.Fatalf("rejection = %s/%d, want %s/422", apiErr.Code, apiErr.HTTPStatus, CodeInvalidRequest)
			}
		})
	}
}

// TestDirectOperationValidation covers the shared branch matrix used by direct
// engine and MCP calls that never pass through the wire decoder.
func TestDirectOperationValidation(t *testing.T) {
	text := func(mutate func(*Operation)) *Operation {
		op := &Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x"}
		if mutate != nil {
			mutate(op)
		}
		return op
	}
	admitted := []*Operation{
		text(nil),
		text(func(op *Operation) { op.Submit, op.HasSubmit = SubmitEnterKey, true }),
		text(func(op *Operation) { op.Submit, op.HasSubmit = "n7", true }),
		text(func(op *Operation) { op.Submit = SubmitEnterKey }),
		text(func(op *Operation) { op.Submit = "n7" }),
	}
	for _, op := range admitted {
		if apiErr := op.ValidateEffectiveDefaults(); apiErr != nil {
			t.Fatalf("direct validation rejected %+v: %+v", op, apiErr)
		}
	}
	rejected := []*Operation{
		text(func(op *Operation) { op.Submit, op.HasSubmit = "", true }),
		text(func(op *Operation) { op.Submit, op.HasSubmit = "n0", true }),
		text(func(op *Operation) { op.Submit, op.HasSubmit = "7", true }),
		text(func(op *Operation) { op.Submit, op.HasSubmit = "x", true }),
		text(func(op *Operation) { op.Submit, op.HasSubmit = "Enter_Key", true }),
		text(func(op *Operation) { op.Submit, op.HasSubmit = strings.Repeat("n", 65), true }),
		text(func(op *Operation) { op.Submit = "n0" }),
		{Type: "tap", Target: &Target{UseRef: true, Ref: "n1"}, Submit: "n2", HasSubmit: true},
		{Type: "tap", Target: &Target{UseRef: true, Ref: "n1"}, Submit: "n2"},
		{Type: "long_press", Target: &Target{UseRef: true, Ref: "n1"}, HasSubmit: true},
		{Type: "swipe", From: &Point{X: 1, Y: 2}, To: &Point{X: 3, Y: 4}, Submit: SubmitEnterKey},
		{Type: "scroll", Target: &Target{UseRef: true, Ref: "n1"}, Direction: "down", Submit: SubmitEnterKey},
		{Type: "key", Key: "BACK", Submit: SubmitEnterKey, HasSubmit: true},
		{Type: "key", Key: "BACK", Submit: SubmitEnterKey},
	}
	for _, op := range rejected {
		apiErr := op.ValidateEffectiveDefaults()
		if apiErr == nil {
			t.Fatalf("direct validation admitted %+v", op)
		}
		if apiErr.Code != CodeInvalidRequest || apiErr.HTTPStatus != http.StatusUnprocessableEntity {
			t.Fatalf("direct rejection = %s/%d, want %s/422", apiErr.Code, apiErr.HTTPStatus, CodeInvalidRequest)
		}
	}
}

// TestEffectiveSubmitSelectors pins the submit predicates so the engine and MCP
// layers share one meaning for omitted, enter_key, node ref, and stray values.
func TestEffectiveSubmitSelectors(t *testing.T) {
	var nilOp *Operation
	if nilOp.ShouldSubmit() || nilOp.EffectiveSubmit() != "" || nilOp.IsSubmitTap() || nilOp.IsSubmitEnter() {
		t.Fatal("nil operation defaults are not write-only")
	}

	textOmitted := &Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x"}
	if textOmitted.ShouldSubmit() || textOmitted.EffectiveSubmit() != "" || textOmitted.IsSubmitTap() || textOmitted.IsSubmitEnter() {
		t.Fatalf("omitted submit selector = %+v", textOmitted)
	}
	textRef := &Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
		Submit: "n7", HasSubmit: true}
	if !textRef.ShouldSubmit() || textRef.EffectiveSubmit() != "n7" || !textRef.IsSubmitTap() || textRef.IsSubmitEnter() {
		t.Fatalf("node submit selector = %+v", textRef)
	}
	textRefNoFlag := &Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
		Submit: "n7"}
	if !textRefNoFlag.ShouldSubmit() || textRefNoFlag.EffectiveSubmit() != "n7" || !textRefNoFlag.IsSubmitTap() || textRefNoFlag.IsSubmitEnter() {
		t.Fatalf("node submit without HasSubmit = %+v", textRefNoFlag)
	}
	textEnter := &Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
		Submit: SubmitEnterKey, HasSubmit: true}
	if !textEnter.ShouldSubmit() || textEnter.EffectiveSubmit() != SubmitEnterKey || textEnter.IsSubmitTap() || !textEnter.IsSubmitEnter() {
		t.Fatalf("enter_key submit selector = %+v", textEnter)
	}
	textEnterNoFlag := &Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
		Submit: SubmitEnterKey}
	if !textEnterNoFlag.ShouldSubmit() || textEnterNoFlag.EffectiveSubmit() != SubmitEnterKey || textEnterNoFlag.IsSubmitTap() || !textEnterNoFlag.IsSubmitEnter() {
		t.Fatalf("enter_key submit without HasSubmit = %+v", textEnterNoFlag)
	}
	textEmptyFlag := &Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
		Submit: "", HasSubmit: true}
	if !textEmptyFlag.ShouldSubmit() || textEmptyFlag.EffectiveSubmit() != "" || textEmptyFlag.IsSubmitTap() || textEmptyFlag.IsSubmitEnter() {
		t.Fatalf("empty present submit selector = %+v", textEmptyFlag)
	}
	// A non-text branch never reports a submit even with a stray member;
	// ValidateEffectiveDefaults is the gate that rejects such an operation.
	tap := &Operation{Type: "tap", Target: &Target{UseRef: true, Ref: "n1"},
		Submit: "n7", HasSubmit: true}
	if tap.ShouldSubmit() || tap.EffectiveSubmit() != "" || tap.IsSubmitTap() || tap.IsSubmitEnter() {
		t.Fatal("tap reported a submit")
	}
}

// TestOutcomePartialValue pins the fourth global outcome value and proves the
// composite text result keeps it on the wire. The decoder stays
// forward-compatible: it reads but never enforces the producer set.
func TestOutcomePartialValue(t *testing.T) {
	if OutcomePartial != "partial" {
		t.Fatalf("OutcomePartial = %q", OutcomePartial)
	}

	body, err := JSON(&Result{OperationID: "P1", OperationState: "finished", Outcome: OutcomePartial,
		TextInput: &TextInputView{Write: TextInputExecuted, Submit: TextInputNotExecuted}})
	if err != nil {
		t.Fatalf("encode partial result: %v", err)
	}
	if !strings.Contains(string(body), `"outcome":"partial"`) ||
		!strings.Contains(string(body), `"text_input":{"write":"executed","submit":"not_executed"}`) {
		t.Fatalf("partial result shape = %s", body)
	}
	decoded, err := decodeResult(t, string(body))
	if err != nil {
		t.Fatalf("decode partial result: %v", err)
	}
	if decoded.Outcome != OutcomePartial || decoded.TextInput == nil ||
		decoded.TextInput.Submit != TextInputNotExecuted {
		t.Fatalf("partial result round trip = %+v", decoded)
	}

	// An unknown future outcome stays readable instead of failing the whole
	// result; closed-set enforcement belongs to the producer, not the decoder.
	future, err := decodeResult(t, `{"outcome":"future_value"}`)
	if err != nil || future.Outcome != "future_value" {
		t.Fatalf("forward-compatible outcome = %+v err=%v", future, err)
	}
}

// TestTextSubmitNotExecutedStatus pins the new closed error code and its 409
// status, plus the confirmed-partial error shape.
func TestTextSubmitNotExecutedStatus(t *testing.T) {
	if CodeTextSubmitNotExecuted != "text_submit_not_executed" {
		t.Fatalf("CodeTextSubmitNotExecuted = %q", CodeTextSubmitNotExecuted)
	}
	if got := Status(CodeTextSubmitNotExecuted); got != http.StatusConflict {
		t.Fatalf("status = %d, want 409", got)
	}
	apiErr := NewErrorOutcome(Status(CodeTextSubmitNotExecuted),
		CodeTextSubmitNotExecuted, "文本已写入但未提交", OutcomePartial).
		WithDetail("stage", "submit").
		WithDetail("reason", "submit_target_unconfirmed").
		WithDetail("candidate_count", 0).
		WithDetail("dispatch", map[string]any{
			"focus": "dispatched", "write": "dispatched", "submit": "not_attempted",
		})
	if apiErr.Outcome != OutcomePartial {
		t.Fatalf("error outcome = %q", apiErr.Outcome)
	}
	body, err := JSON(&Result{
		OperationID: "P1", OperationState: "finished", Outcome: OutcomePartial,
		Error:     apiErr.Public(),
		TextInput: &TextInputView{Write: TextInputExecuted, Submit: TextInputNotExecuted},
	})
	if err != nil {
		t.Fatalf("encode confirmed-partial error: %v", err)
	}
	decoded, err := decodeResult(t, string(body))
	if err != nil {
		t.Fatalf("decode confirmed-partial error: %v", err)
	}
	if decoded.Error == nil || decoded.Error.Code != CodeTextSubmitNotExecuted {
		t.Fatalf("decoded error = %+v", decoded.Error)
	}
	details := decoded.Error.Details
	if details["stage"] != "submit" || details["reason"] != "submit_target_unconfirmed" {
		t.Fatalf("decoded details = %#v", details)
	}
	dispatch, ok := details["dispatch"].(map[string]any)
	if !ok || dispatch["focus"] != "dispatched" || dispatch["write"] != "dispatched" ||
		dispatch["submit"] != "not_attempted" {
		t.Fatalf("decoded dispatch = %#v", details["dispatch"])
	}
	if strings.Contains(string(body), `"enter"`) {
		t.Fatalf("retired enter naming survived: %s", body)
	}
}

// TestTargetChangedReasonDetailContract pins the slimmed target_changed
// details shape without the retired changed_ref key.
func TestTargetChangedReasonDetailContract(t *testing.T) {
	apiErr := NewError(Status(CodeTargetChanged), CodeTargetChanged, "目标所在结构已变化，本次未派发；请先读新 O 或按 recovery 重新定位").
		WithDetail("reason", "lineage_changed")
	if got := Status(CodeTargetChanged); got != http.StatusConflict {
		t.Fatalf("target_changed status = %d, want 409", got)
	}
	body, err := JSON(&Result{
		OperationID: "P1", OperationState: "finished", Outcome: "not_executed",
		Error: apiErr.Public(),
	})
	if err != nil {
		t.Fatalf("encode target_changed result: %v", err)
	}
	decoded, err := decodeResult(t, string(body))
	if err != nil {
		t.Fatalf("decode target_changed result: %v", err)
	}
	if decoded.Error == nil || decoded.Error.Code != CodeTargetChanged {
		t.Fatalf("decoded error = %+v", decoded.Error)
	}
	if decoded.Error.Details["reason"] != "lineage_changed" {
		t.Fatalf("decoded details = %#v", decoded.Error.Details)
	}
	for _, retired := range []string{"phase", "kind", "original_ref", "changed_ref", "recovery_attempted"} {
		if strings.Contains(string(body), `"`+retired+`"`) {
			t.Fatalf("%s was emitted: %s", retired, body)
		}
	}
}
