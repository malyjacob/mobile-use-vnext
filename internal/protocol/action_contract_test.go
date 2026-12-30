package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func actOperation(t *testing.T, operation string) (*ActRequest, *APIError) {
	t.Helper()
	return DecodeAct([]byte(`{"reference":"O1",` + operation[1:]))
}

// TestActEffectiveBranchMembers covers the branch-qualified presence matrix.
func TestActEffectiveBranchMembers(t *testing.T) {
	cases := []struct {
		name      string
		operation string
		ok        bool
		bubble    bool
		hasBubble bool
		submit    string
		hasSubmit bool
	}{
		{"ref_tap_omitted", `{"kind":"tap","target":{"ref":"n1"}}`, true, false, false, "", false},
		{"ref_tap_true", `{"kind":"tap","target":{"ref":"n1"},"bubble":true}`, true, true, true, "", false},
		{"ref_tap_false", `{"kind":"tap","target":{"ref":"n1"},"bubble":false}`, true, false, true, "", false},
		{"ref_long_press_false", `{"kind":"long_press","target":{"ref":"n1"},"bubble":false}`, true, false, true, "", false},
		{"coords_tap_omitted", `{"kind":"tap","target":{"x":1,"y":2}}`, true, false, false, "", false},
		{"coords_tap_bubble_true", `{"kind":"tap","target":{"x":1,"y":2},"bubble":true}`, false, false, false, "", false},
		{"coords_tap_bubble_false", `{"kind":"tap","target":{"x":1,"y":2},"bubble":false}`, false, false, false, "", false},
		{"key_bubble", `{"kind":"key","key":"BACK","bubble":false}`, false, false, false, "", false},
		{"swipe_bubble", `{"kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4},"bubble":false}`, false, false, false, "", false},
		{"text_bubble", `{"kind":"text","target":{"ref":"n1"},"text":"x","bubble":false}`, false, false, false, "", false},
		{"text_omitted", `{"kind":"text","target":{"ref":"n1"},"text":"x"}`, true, false, false, "", false},
		{"text_submit_enter", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"enter_key"}`, true, false, false, SubmitEnterKey, true},
		{"text_submit_node", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n42"}`, true, false, false, "n42", true},
		{"coords_text_submit_node", `{"kind":"text","target":{"x":1,"y":2},"text":"x","submit":"n42"}`, true, false, false, "n42", true},
		{"coords_text_submit_enter", `{"kind":"text","target":{"x":1,"y":2},"text":"x","submit":"enter_key"}`, true, false, false, SubmitEnterKey, true},
		{"tap_submit", `{"kind":"tap","target":{"ref":"n1"},"submit":"n2"}`, false, false, false, "", false},
		{"long_press_submit", `{"kind":"long_press","target":{"ref":"n1"},"submit":"enter_key"}`, false, false, false, "", false},
		{"key_submit", `{"kind":"key","key":"BACK","submit":"n2"}`, false, false, false, "", false},
		{"swipe_submit", `{"kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4},"submit":"enter_key"}`, false, false, false, "", false},
		{"scroll_submit", `{"kind":"scroll","target":{"ref":"n1"},"direction":"down","submit":"n2"}`, false, false, false, "", false},
		{"double_tap_submit", `{"kind":"double_tap","target":{"x":1,"y":2},"submit":"enter_key"}`, false, false, false, "", false},
		{"pinch_submit", `{"kind":"pinch","target":{"x":1,"y":2},"direction":"expand","submit":"enter_key"}`, false, false, false, "", false},
		{"bubble_null", `{"kind":"tap","target":{"ref":"n1"},"bubble":null}`, false, false, false, "", false},
		{"bubble_string", `{"kind":"tap","target":{"ref":"n1"},"bubble":"true"}`, false, false, false, "", false},
		{"auto_submit_retired_true", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true}`, false, false, false, "", false},
		{"auto_submit_retired_false", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false}`, false, false, false, "", false},
		{"submit_ref_retired_enter", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"enter_key"}`, false, false, false, "", false},
		{"submit_ref_retired_node", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"n42"}`, false, false, false, "", false},
		{"submit_null", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":null}`, false, false, false, "", false},
		{"submit_number", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":42}`, false, false, false, "", false},
		{"submit_bool", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":true}`, false, false, false, "", false},
		{"submit_empty", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":""}`, false, false, false, "", false},
		{"submit_upper_case", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"ENTER_KEY"}`, false, false, false, "", false},
		{"submit_mixed_case", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"Enter_Key"}`, false, false, false, "", false},
		{"submit_bare_digits", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"42"}`, false, false, false, "", false},
		{"submit_zero", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n0"}`, false, false, false, "", false},
		{"submit_leading_zero", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n01"}`, false, false, false, "", false},
		{"submit_trailing_space", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n1 "}`, false, false, false, "", false},
		{"submit_enter_key_space", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":" enter_key"}`, false, false, false, "", false},
		{"submit_too_long", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n` + strings.Repeat("1", MaxSubmitLen) + `"}`, false, false, false, "", false},
		{"submit_max_len", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n` + strings.Repeat("1", MaxSubmitLen-1) + `"}`, true, false, false, "n" + strings.Repeat("1", MaxSubmitLen-1), true},
		{"press_enter_retired", `{"kind":"text","target":{"ref":"n1"},"text":"x","press_enter":true}`, false, false, false, "", false},
		{"press_enter_retired_on_tap", `{"kind":"tap","target":{"ref":"n1"},"press_enter":false}`, false, false, false, "", false},
		{"old_alias", `{"kind":"tap","target":{"ref":"n1"},"allow_ancestor_fallback":false}`, false, false, false, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := actOperation(t, tc.operation)
			if tc.ok {
				if apiErr != nil {
					t.Fatalf("admission rejected: %+v", apiErr)
				}
				op := req.Operation
				if op.Bubble != tc.bubble || op.HasBubble != tc.hasBubble ||
					op.Submit != tc.submit || op.HasSubmit != tc.hasSubmit {
					t.Fatalf("presence = bubble(%v,%v) submit(%q,%v), "+
						"want bubble(%v,%v) submit(%q,%v)",
						op.Bubble, op.HasBubble, op.Submit, op.HasSubmit,
						tc.bubble, tc.hasBubble, tc.submit, tc.hasSubmit)
				}
				return
			}
			if apiErr == nil {
				t.Fatal("expected rejection")
			}
			if apiErr.Code != CodeInvalidRequest {
				t.Fatalf("error code = %s, want %s", apiErr.Code, CodeInvalidRequest)
			}
		})
	}
}

// TestActEffectiveDefaults proves omitted and explicit true are equivalent in
// the applicable branch, while explicit false is preserved, and that only a
// text operation with an effective node submit reports a submit tap.
func TestActEffectiveDefaults(t *testing.T) {
	omitted, apiErr := actOperation(t, `{"kind":"tap","target":{"ref":"n1"}}`)
	if apiErr != nil || !omitted.Operation.EffectiveBubble() {
		t.Fatalf("omitted ref bubble effective = %v err=%+v", omitted, apiErr)
	}
	explicitTrue, apiErr := actOperation(t, `{"kind":"tap","target":{"ref":"n1"},"bubble":true}`)
	if apiErr != nil || !explicitTrue.Operation.EffectiveBubble() {
		t.Fatalf("explicit true bubble effective = %v err=%+v", explicitTrue, apiErr)
	}
	explicitFalse, apiErr := actOperation(t, `{"kind":"tap","target":{"ref":"n1"},"bubble":false}`)
	if apiErr != nil || explicitFalse.Operation.EffectiveBubble() {
		t.Fatalf("explicit false bubble effective = %v err=%+v", explicitFalse, apiErr)
	}

	textOmitted, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x"}`)
	if apiErr != nil || textOmitted.Operation.ShouldSubmit() ||
		textOmitted.Operation.EffectiveSubmit() != "" ||
		textOmitted.Operation.IsSubmitTap() || textOmitted.Operation.IsSubmitEnter() {
		t.Fatalf("omitted text submit defaults = %+v err=%+v", textOmitted.Operation, apiErr)
	}
	textRef, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"n42"}`)
	if apiErr != nil || !textRef.Operation.ShouldSubmit() ||
		!textRef.Operation.IsSubmitTap() || textRef.Operation.IsSubmitEnter() ||
		textRef.Operation.EffectiveSubmit() != "n42" {
		t.Fatalf("explicit node submit = %+v err=%+v", textRef.Operation, apiErr)
	}
	coordRef, apiErr := actOperation(t, `{"kind":"text","target":{"x":1,"y":2},"text":"x","submit":"n7"}`)
	if apiErr != nil || !coordRef.Operation.IsSubmitTap() || coordRef.Operation.IsSubmitEnter() {
		t.Fatalf("coordinate text submit = %+v err=%+v", coordRef.Operation, apiErr)
	}
	enterRef, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","submit":"enter_key"}`)
	if apiErr != nil || !enterRef.Operation.ShouldSubmit() || enterRef.Operation.IsSubmitTap() ||
		!enterRef.Operation.IsSubmitEnter() || enterRef.Operation.EffectiveSubmit() != SubmitEnterKey {
		t.Fatalf("enter_key submit = %+v err=%+v", enterRef.Operation, apiErr)
	}
	tapOp, apiErr := actOperation(t, `{"kind":"tap","target":{"ref":"n1"}}`)
	if apiErr != nil || tapOp.Operation.ShouldSubmit() || tapOp.Operation.IsSubmitTap() || tapOp.Operation.IsSubmitEnter() {
		t.Fatalf("tap reported a submit: %+v err=%+v", tapOp.Operation, apiErr)
	}
}

// TestActEncoderPreservesExplicitFalse proves the canonical client encoder does
// not collapse explicit false into an omitted member and round-trips submit.
func TestActEncoderPreservesExplicitFalse(t *testing.T) {
	body, err := (&ActRequest{
		Reference: "O1",
		Operation: Operation{
			Type: "tap", Target: &Target{UseRef: true, Ref: "n1"},
			Bubble: false, HasBubble: true,
		},
	}).Encode()
	if err != nil {
		t.Fatalf("encode bubble false: %v", err)
	}
	if !strings.Contains(string(body), `"bubble":false`) {
		t.Fatalf("bubble=false missing from encoded body: %s", body)
	}

	body, err = (&ActRequest{
		Reference: "O1",
		Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Submit: "n42", HasSubmit: true,
		},
	}).Encode()
	if err != nil {
		t.Fatalf("encode submit node: %v", err)
	}
	if !strings.Contains(string(body), `"submit":"n42"`) {
		t.Fatalf("submit missing from encoded body: %s", body)
	}
	decoded, apiErr := DecodeAct(body)
	if apiErr != nil {
		t.Fatalf("DecodeAct(%s): %v", body, apiErr)
	}
	op := decoded.Operation
	if op.Submit != "n42" || !op.HasSubmit {
		t.Fatalf("submit round trip = %+v", op)
	}

	// Defense when caller sets Submit without HasSubmit.
	body, err = (&ActRequest{
		Reference: "O1",
		Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Submit: SubmitEnterKey,
		},
	}).Encode()
	if err != nil {
		t.Fatalf("encode submit without HasSubmit: %v", err)
	}
	if !strings.Contains(string(body), `"submit":"enter_key"`) {
		t.Fatalf("submit missing from encoded body: %s", body)
	}
	decoded, apiErr = DecodeAct(body)
	if apiErr != nil || decoded.Operation.Submit != SubmitEnterKey || !decoded.Operation.HasSubmit {
		t.Fatalf("DecodeAct(%s): %+v err=%v", body, decoded, apiErr)
	}

	body, err = (&ActRequest{
		Reference: "O1",
		Operation: Operation{Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x"},
	}).Encode()
	if err != nil {
		t.Fatalf("encode omitted text: %v", err)
	}
	for _, retired := range []string{"bubble", "submit", "auto_submit", "submit_ref", "press_enter"} {
		if strings.Contains(string(body), retired) {
			t.Fatalf("omitted member %q was written: %s", retired, body)
		}
	}
}

// TestActEncoderRejectsInapplicableMembers proves a direct client cannot bypass
// the shared branch matrix.
func TestActEncoderRejectsInapplicableMembers(t *testing.T) {
	cases := []*ActRequest{
		{Reference: "O1", Operation: Operation{
			Type: "tap", Target: &Target{X: 1, Y: 2}, Bubble: true, HasBubble: true}},
		{Reference: "O1", Operation: Operation{
			Type: "key", Key: "BACK", Submit: SubmitEnterKey, HasSubmit: true}},
		{Reference: "O1", Operation: Operation{
			Type: "key", Key: "BACK", Submit: SubmitEnterKey}},
		{Reference: "O1", Operation: Operation{
			Type: "tap", Target: &Target{UseRef: true, Ref: "n1"},
			Submit: "n2", HasSubmit: true}},
		{Reference: "O1", Operation: Operation{
			Type: "tap", Target: &Target{UseRef: true, Ref: "n1"},
			Submit: "n2"}},
		{Reference: "O1", Operation: Operation{
			Type: "swipe", From: &Point{X: 1, Y: 2}, To: &Point{X: 3, Y: 4},
			Submit: SubmitEnterKey, HasSubmit: true}},
		{Reference: "O1", Operation: Operation{
			Type: "swipe", From: &Point{X: 1, Y: 2}, To: &Point{X: 3, Y: 4},
			Submit: SubmitEnterKey}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Bubble: false, HasBubble: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Submit: "n0", HasSubmit: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Submit: "n0"}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Submit: "", HasSubmit: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Submit: "caps", HasSubmit: true}},
	}
	for index, request := range cases {
		if _, err := request.Encode(); err == nil {
			t.Fatalf("case %d encoded an inapplicable member", index)
		}
	}
}

// TestDecodeReferenceUnification covers act/inspect and the app reference field.
func TestDecodeReferenceUnification(t *testing.T) {
	if _, apiErr := DecodeAct([]byte(`{"observation_id":"O1","kind":"key","key":"BACK"}`)); apiErr == nil {
		t.Fatal("act accepted the retired observation_id")
	}
	if _, apiErr := DecodeInspect([]byte(`{"observation_id":"O1"}`)); apiErr == nil {
		t.Fatal("inspect accepted the retired observation_id")
	}
	if _, apiErr := DecodeInspect([]byte(`{"reference":"O1"}`)); apiErr != nil {
		t.Fatalf("inspect rejected reference: %+v", apiErr)
	}
	if _, apiErr := DecodeApp([]byte(`{"kind":"open","observation_id":"O1","target":{"app":"com.example"}}`)); apiErr == nil {
		t.Fatal("app accepted the retired observation_id")
	}
	if _, apiErr := DecodeApp([]byte(`{"kind":"open","reference":"O1","target":{"app":"com.example"}}`)); apiErr != nil {
		t.Fatalf("app open rejected target.app: %+v", apiErr)
	}
}

// TestDecodeAppOpenTargetMatrix proves open only accepts target.app and rejects
// the old top-level app or a task target before any engine work.
func TestDecodeAppOpenTargetMatrix(t *testing.T) {
	if _, apiErr := DecodeApp([]byte(`{"kind":"open","reference":"O1","app":"com.example"}`)); apiErr == nil {
		t.Fatal("open accepted top-level app")
	}
	if _, apiErr := DecodeApp([]byte(`{"kind":"open","reference":"O1","target":{"task_id":3}}`)); apiErr == nil {
		t.Fatal("open accepted a task_id target")
	}
	if _, apiErr := DecodeApp([]byte(`{"kind":"open","reference":"O1","target":{"app":"bad package"}}`)); apiErr == nil {
		t.Fatal("open accepted an invalid package")
	}
	if _, apiErr := DecodeApp([]byte(`{"kind":"claim","reference":"O1","target":{"task_id":3}}`)); apiErr != nil {
		t.Fatalf("claim rejected reference+task target: %+v", apiErr)
	}
	if _, apiErr := DecodeApp([]byte(`{"kind":"list","reference":"O1","app":"com.example"}`)); apiErr != nil {
		t.Fatalf("list rejected reference+app filter: %+v", apiErr)
	}
}

// TestAppEncoderUsesReferenceAndTargetApp proves the canonical app body shape.
func TestAppEncoderUsesReferenceAndTargetApp(t *testing.T) {
	body, err := (&AppRequest{Kind: AppKindOpen, Reference: "O1",
		Target: &AppTarget{App: "com.example"}}).Encode()
	if err != nil {
		t.Fatalf("encode open: %v", err)
	}
	encoded := string(body)
	for _, want := range []string{`"kind":"open"`, `"reference":"O1"`, `"target":{"app":"com.example"}`} {
		if !strings.Contains(encoded, want) {
			t.Fatalf("open body missing %s: %s", want, encoded)
		}
	}
	if strings.Contains(encoded, `"observation_id"`) ||
		strings.Contains(encoded, `,"app":"com.example"`) {
		t.Fatalf("open body kept the retired shape: %s", encoded)
	}
}

func decodeResult(t *testing.T, body string) (*Result, error) {
	t.Helper()
	var result Result
	err := json.Unmarshal([]byte(body), &result)
	return &result, err
}

// TestTextInputSelectionRestoreRetired proves selection_restore is rejected as
// an unknown member in every form and cannot be produced by the wire view.
func TestTextInputSelectionRestoreRetired(t *testing.T) {
	for _, value := range []string{`null`, `""`, `"executed"`, `false`, `"uncertain"`} {
		body := `{"text_input":{"write":"executed","submit":"not_executed","selection_restore":` + value + `}}`
		if _, err := decodeResult(t, body); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	body, err := JSON(&Result{TextInput: &TextInputView{
		Write: TextInputExecuted, Submit: TextInputNotExecuted,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "selection_restore") ||
		!strings.Contains(string(body), `"text_input":{"write":"executed","submit":"not_executed"}`) {
		t.Fatalf("text_input shape = %s", body)
	}
}

// TestTextInputWireMatrix proves the fixed object is strict in both directions.
func TestTextInputWireMatrix(t *testing.T) {
	valid := []TextInputView{
		{Write: TextInputNotExecuted, Submit: TextInputNotExecuted},
		{Write: TextInputUncertain, Submit: TextInputNotExecuted},
		{Write: TextInputExecuted, Submit: TextInputNotExecuted},
		{Write: TextInputExecuted, Submit: TextInputUncertain},
		{Write: TextInputExecuted, Submit: TextInputExecuted},
	}
	for _, input := range valid {
		body, err := JSON(&Result{TextInput: &input})
		if err != nil {
			t.Fatalf("encode %+v: %v", input, err)
		}
		if !strings.Contains(string(body), `"text_input":{"write":"`+input.Write+`","submit":"`+input.Submit+`"}`) {
			t.Fatalf("fixed shape mismatch: %s", body)
		}
		decoded, err := decodeResult(t, string(body))
		if err != nil {
			t.Fatalf("decode %+v: %v", input, err)
		}
		if decoded.TextInput == nil || *decoded.TextInput != input {
			t.Fatalf("round trip = %+v, want %+v", decoded.TextInput, input)
		}
	}

	invalid := []string{
		`{"text_input":null}`,
		`{"text_input":{"write":"not_executed"}}`,
		`{"text_input":{"write":"not_executed","submit":null}}`,
		`{"text_input":{"write":"unknown","submit":"not_executed"}}`,
		`{"text_input":{"write":"not_executed","submit":"executed"}}`,
		`{"text_input":{"write":"uncertain","submit":"uncertain"}}`,
		`{"text_input":{"write":"not_executed","submit":"not_executed","extra":true}}`,
		`{"text_input":{"write":"executed","enter":"executed"}}`,
	}
	for _, body := range invalid {
		if _, err := decodeResult(t, body); err == nil {
			t.Fatalf("decoded invalid text_input: %s", body)
		}
	}

	if _, err := JSON(&Result{TextInput: &TextInputView{
		Write: TextInputNotExecuted, Submit: TextInputExecuted,
	}}); err == nil {
		t.Fatal("encoded an illegal text_input combination")
	}
}

func TestActAssumeAction(t *testing.T) {
	for _, kind := range []string{"tap", "long_press"} {
		for _, v := range []string{"false", "true"} {
			q, e := actOperation(t, `{"kind":"`+kind+`","target":{"ref":"n1"},"bubble":false,"assume_action":`+v+`}`)
			if e != nil {
				t.Fatal(e)
			}
			b, err := q.Encode()
			if err != nil || !strings.Contains(string(b), `"assume_action":`+v) {
				t.Fatalf("%s %v", b, err)
			}
		}
	}
	for _, s := range []string{
		`{"kind":"text","text":"x","target":{"ref":"n1"},"assume_action":false}`,
		`{"kind":"tap","target":{"x":1,"y":1},"assume_action":false}`,
		`{"kind":"long_press","target":{"ref":"n1"},"assume_action":null}`,
		`{"kind":"tap","target":{"ref":"n1"},"assume_action":"true"}`,
		`{"kind":"tap","target":{"ref":"n1"},"Assume_action":true}`,
		`{"kind":"tap","target":{"ref":"n1"},"assume_action":true,"assume_action":false}`,
	} {
		if _, e := actOperation(t, s); e == nil {
			t.Error(s)
		}
	}
	for _, refs := range [][]string{nil, {"n1", "n2"}, {"n1"}, {"n0"}} {
		if ValidWarnings([]WarningView{{Code: "action_assumed", Refs: refs}}) != (len(refs) == 1 && refs[0] == "n1") {
			t.Error(refs)
		}
	}
}
