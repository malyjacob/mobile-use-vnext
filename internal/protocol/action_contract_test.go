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
		name          string
		operation     string
		ok            bool
		bubble        bool
		hasBubble     bool
		autoSubmit    bool
		hasAutoSubmit bool
		submitRef     string
		hasSubmitRef  bool
	}{
		{"ref_tap_omitted", `{"kind":"tap","target":{"ref":"n1"}}`, true, false, false, false, false, "", false},
		{"ref_tap_true", `{"kind":"tap","target":{"ref":"n1"},"bubble":true}`, true, true, true, false, false, "", false},
		{"ref_tap_false", `{"kind":"tap","target":{"ref":"n1"},"bubble":false}`, true, false, true, false, false, "", false},
		{"ref_long_press_false", `{"kind":"long_press","target":{"ref":"n1"},"bubble":false}`, true, false, true, false, false, "", false},
		{"coords_tap_omitted", `{"kind":"tap","target":{"x":1,"y":2}}`, true, false, false, false, false, "", false},
		{"coords_tap_bubble_true", `{"kind":"tap","target":{"x":1,"y":2},"bubble":true}`, false, false, false, false, false, "", false},
		{"coords_tap_bubble_false", `{"kind":"tap","target":{"x":1,"y":2},"bubble":false}`, false, false, false, false, false, "", false},
		{"key_bubble", `{"kind":"key","key":"BACK","bubble":false}`, false, false, false, false, false, "", false},
		{"swipe_bubble", `{"kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4},"bubble":false}`, false, false, false, false, false, "", false},
		{"text_bubble", `{"kind":"text","target":{"ref":"n1"},"text":"x","bubble":false}`, false, false, false, false, false, "", false},
		{"text_omitted", `{"kind":"text","target":{"ref":"n1"},"text":"x"}`, true, false, false, false, false, "", false},
		{"text_auto_submit_true", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true}`, true, false, false, true, true, "", false},
		{"text_auto_submit_false", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false}`, true, false, false, false, true, "", false},
		{"text_submit_ref_enter_without_auto_submit", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"enter_key"}`, false, false, false, false, false, "", false},
		{"text_submit_ref_node_without_auto_submit", `{"kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"n42"}`, false, false, false, false, false, "", false},
		{"coords_text_submit_ref_node_without_auto_submit", `{"kind":"text","target":{"x":1,"y":2},"text":"x","submit_ref":"n42"}`, false, false, false, false, false, "", false},
		{"text_auto_submit_false_with_ref", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false,"submit_ref":"n99"}`, false, false, false, false, false, "", false},
		{"text_auto_submit_false_with_enter", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false,"submit_ref":"enter_key"}`, false, false, false, false, false, "", false},
		{"text_both_members_enter", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"enter_key"}`, true, false, false, true, true, SubmitRefEnterKey, true},
		{"text_both_members_node", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n42"}`, true, false, false, true, true, "n42", true},
		{"coords_text_both_members_node", `{"kind":"text","target":{"x":1,"y":2},"text":"x","auto_submit":true,"submit_ref":"n42"}`, true, false, false, true, true, "n42", true},
		{"tap_auto_submit", `{"kind":"tap","target":{"ref":"n1"},"auto_submit":false}`, false, false, false, false, false, "", false},
		{"tap_submit_ref", `{"kind":"tap","target":{"ref":"n1"},"submit_ref":"n2"}`, false, false, false, false, false, "", false},
		{"long_press_submit_ref", `{"kind":"long_press","target":{"ref":"n1"},"submit_ref":"enter_key"}`, false, false, false, false, false, "", false},
		{"key_auto_submit", `{"kind":"key","key":"BACK","auto_submit":true}`, false, false, false, false, false, "", false},
		{"key_submit_ref", `{"kind":"key","key":"BACK","submit_ref":"n2"}`, false, false, false, false, false, "", false},
		{"swipe_auto_submit", `{"kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4},"auto_submit":true}`, false, false, false, false, false, "", false},
		{"scroll_submit_ref", `{"kind":"scroll","container":{"ref":"n1"},"direction":"down","submit_ref":"n2"}`, false, false, false, false, false, "", false},
		{"bubble_null", `{"kind":"tap","target":{"ref":"n1"},"bubble":null}`, false, false, false, false, false, "", false},
		{"bubble_string", `{"kind":"tap","target":{"ref":"n1"},"bubble":"true"}`, false, false, false, false, false, "", false},
		{"auto_submit_null", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":null}`, false, false, false, false, false, "", false},
		{"auto_submit_string", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":"false"}`, false, false, false, false, false, "", false},
		{"auto_submit_number", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":0}`, false, false, false, false, false, "", false},
		{"submit_ref_null", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":null}`, false, false, false, false, false, "", false},
		{"submit_ref_number", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":42}`, false, false, false, false, false, "", false},
		{"submit_ref_empty", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":""}`, false, false, false, false, false, "", false},
		{"submit_ref_upper_case", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"ENTER_KEY"}`, false, false, false, false, false, "", false},
		{"submit_ref_bare_digits", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"42"}`, false, false, false, false, false, "", false},
		{"submit_ref_zero", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n0"}`, false, false, false, false, false, "", false},
		{"submit_ref_leading_zero", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n01"}`, false, false, false, false, false, "", false},
		{"submit_ref_trailing_space", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n1 "}`, false, false, false, false, false, "", false},
		{"submit_ref_enter_key_space", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":" enter_key"}`, false, false, false, false, false, "", false},
		{"submit_ref_too_long", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n` + strings.Repeat("1", MaxSubmitRefLen) + `"}`, false, false, false, false, false, "", false},
		{"submit_ref_max_len", `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n` + strings.Repeat("1", MaxSubmitRefLen-1) + `"}`, true, false, false, true, true, "n" + strings.Repeat("1", MaxSubmitRefLen-1), true},
		{"press_enter_retired", `{"kind":"text","target":{"ref":"n1"},"text":"x","press_enter":true}`, false, false, false, false, false, "", false},
		{"press_enter_retired_on_tap", `{"kind":"tap","target":{"ref":"n1"},"press_enter":false}`, false, false, false, false, false, "", false},
		{"old_alias", `{"kind":"tap","target":{"ref":"n1"},"allow_ancestor_fallback":false}`, false, false, false, false, false, "", false},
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
					op.AutoSubmit != tc.autoSubmit || op.HasAutoSubmit != tc.hasAutoSubmit ||
					op.SubmitRef != tc.submitRef || op.HasSubmitRef != tc.hasSubmitRef {
					t.Fatalf("presence = bubble(%v,%v) auto_submit(%v,%v) submit_ref(%q,%v), "+
						"want bubble(%v,%v) auto_submit(%v,%v) submit_ref(%q,%v)",
						op.Bubble, op.HasBubble, op.AutoSubmit, op.HasAutoSubmit,
						op.SubmitRef, op.HasSubmitRef,
						tc.bubble, tc.hasBubble, tc.autoSubmit, tc.hasAutoSubmit,
						tc.submitRef, tc.hasSubmitRef)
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
// text operation with an effective node submit_ref reports a submit tap.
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
	if apiErr != nil || textOmitted.Operation.EffectiveAutoSubmit() ||
		textOmitted.Operation.EffectiveSubmitRef() != SubmitRefEnterKey ||
		textOmitted.Operation.IsSubmitTap() {
		t.Fatalf("omitted text submit defaults = %+v err=%+v", textOmitted.Operation, apiErr)
	}
	textFalse, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false}`)
	if apiErr != nil || textFalse.Operation.EffectiveAutoSubmit() ||
		textFalse.Operation.IsSubmitTap() {
		t.Fatalf("explicit false auto_submit = %+v err=%+v", textFalse.Operation, apiErr)
	}
	textTrue, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true}`)
	if apiErr != nil || !textTrue.Operation.EffectiveAutoSubmit() ||
		textTrue.Operation.EffectiveSubmitRef() != SubmitRefEnterKey ||
		textTrue.Operation.IsSubmitTap() {
		t.Fatalf("explicit true auto_submit = %+v err=%+v", textTrue.Operation, apiErr)
	}
	textRef, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n42"}`)
	if apiErr != nil || !textRef.Operation.EffectiveAutoSubmit() ||
		!textRef.Operation.IsSubmitTap() || textRef.Operation.EffectiveSubmitRef() != "n42" {
		t.Fatalf("explicit node submit_ref = %+v err=%+v", textRef.Operation, apiErr)
	}
	coordRef, apiErr := actOperation(t, `{"kind":"text","target":{"x":1,"y":2},"text":"x","auto_submit":true,"submit_ref":"n7"}`)
	if apiErr != nil || !coordRef.Operation.IsSubmitTap() {
		t.Fatalf("coordinate text submit_ref = %+v err=%+v", coordRef.Operation, apiErr)
	}
	if _, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"n99"}`); apiErr == nil || apiErr.Code != CodeInvalidRequest {
		t.Fatalf("omitted auto_submit with submit_ref err = %+v, want %s", apiErr, CodeInvalidRequest)
	}
	if _, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false,"submit_ref":"n99"}`); apiErr == nil || apiErr.Code != CodeInvalidRequest {
		t.Fatalf("auto_submit=false with submit_ref err = %+v, want %s", apiErr, CodeInvalidRequest)
	}
	enterRef, apiErr := actOperation(t, `{"kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"enter_key"}`)
	if apiErr != nil || !enterRef.Operation.EffectiveAutoSubmit() || enterRef.Operation.IsSubmitTap() {
		t.Fatalf("enter_key reported a submit tap: %+v err=%+v", enterRef.Operation, apiErr)
	}
	tapOp, apiErr := actOperation(t, `{"kind":"tap","target":{"ref":"n1"}}`)
	if apiErr != nil || tapOp.Operation.IsSubmitTap() {
		t.Fatalf("tap reported a submit tap: %+v err=%+v", tapOp.Operation, apiErr)
	}
}

// TestActEncoderPreservesExplicitFalse proves the canonical client encoder does
// not collapse explicit false into an omitted member.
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
			AutoSubmit: false, HasAutoSubmit: true,
		},
	}).Encode()
	if err != nil {
		t.Fatalf("encode auto_submit false: %v", err)
	}
	if !strings.Contains(string(body), `"auto_submit":false`) {
		t.Fatalf("auto_submit=false missing from encoded body: %s", body)
	}
	decoded, apiErr := DecodeAct(body)
	if apiErr != nil {
		t.Fatalf("DecodeAct(%s): %v", body, apiErr)
	}
	op := decoded.Operation
	if op.AutoSubmit || !op.HasAutoSubmit || op.HasSubmitRef {
		t.Fatalf("auto_submit=false round trip = %+v", op)
	}

	body, err = (&ActRequest{
		Reference: "O1",
		Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			AutoSubmit: true, HasAutoSubmit: true,
			SubmitRef: "n42", HasSubmitRef: true,
		},
	}).Encode()
	if err != nil {
		t.Fatalf("encode auto_submit true + submit_ref: %v", err)
	}
	for _, want := range []string{`"auto_submit":true`, `"submit_ref":"n42"`} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("%s missing from encoded body: %s", want, body)
		}
	}
	decoded, apiErr = DecodeAct(body)
	if apiErr != nil {
		t.Fatalf("DecodeAct(%s): %v", body, apiErr)
	}
	op = decoded.Operation
	if !op.AutoSubmit || !op.HasAutoSubmit || op.SubmitRef != "n42" || !op.HasSubmitRef {
		t.Fatalf("auto_submit/submit_ref round trip = %+v", op)
	}

	body, err = (&ActRequest{
		Reference: "O1",
		Operation: Operation{Type: "tap", Target: &Target{UseRef: true, Ref: "n1"}},
	}).Encode()
	if err != nil {
		t.Fatalf("encode omitted: %v", err)
	}
	for _, retired := range []string{"bubble", "auto_submit", "submit_ref", "press_enter"} {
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
			Type: "key", Key: "BACK", AutoSubmit: true, HasAutoSubmit: true}},
		{Reference: "O1", Operation: Operation{
			Type: "tap", Target: &Target{UseRef: true, Ref: "n1"},
			SubmitRef: "n2", HasSubmitRef: true}},
		{Reference: "O1", Operation: Operation{
			Type: "swipe", From: &Point{X: 1, Y: 2}, To: &Point{X: 3, Y: 4},
			AutoSubmit: false, HasAutoSubmit: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			Bubble: false, HasBubble: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			SubmitRef: "n2", HasSubmitRef: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			AutoSubmit: false, HasAutoSubmit: true, SubmitRef: "n2", HasSubmitRef: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			AutoSubmit: true, HasAutoSubmit: true, SubmitRef: "n0", HasSubmitRef: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			AutoSubmit: true, HasAutoSubmit: true, SubmitRef: "", HasSubmitRef: true}},
		{Reference: "O1", Operation: Operation{
			Type: "text", Target: &Target{UseRef: true, Ref: "n1"}, Text: "x",
			AutoSubmit: true, HasAutoSubmit: true, SubmitRef: "caps", HasSubmitRef: true}},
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
