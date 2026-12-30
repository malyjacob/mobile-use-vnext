package protocol

import (
	"bytes"
	"encoding/json/v2"
	"testing"
)

func TestWarningsRoundTrip(t *testing.T) {
	if MaxWarnings != 6 {
		t.Fatalf("MaxWarnings = %d, want 6", MaxWarnings)
	}
	raw := []byte(`{"warnings":[{"code":"overlapped_point","refs":["n1"]},{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors","refs":["n3708"]},{"code":"text_readback_mismatch","stage":"verify","reason":"whitespace_normalized","expected_len":12,"actual_len":12},{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale"},{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"},{"code":"action_completion_unknown"}]}`)
	var r Result
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	got, err := JSON(&r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("got %s want %s", got, raw)
	}
}

func TestWarningsDecoratedPrefix(t *testing.T) {
	for _, lengths := range []string{"", `,"expected_len":4,"actual_len":8`} {
		raw := []byte(`{"warnings":[{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix"` + lengths + `}]}`)
		var r Result
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		if got, err := JSON(&r); err != nil || !bytes.Equal(got, raw) {
			t.Error("prefix warning did not round-trip")
		}
	}
}

func TestWarningsRejectInvalid(t *testing.T) {
	cases := []string{
		`null`, `[]`, `[null]`, `[{}]`, `[{"code":"x"}]`,
		`[{"code":"ambiguous_point","refs":[]}]`,
		`[{"code":"ambiguous_point","refs":null}]`,
		`[{"code":"ambiguous_point","refs":["n0"]}]`,
		`[{"code":"ambiguous_point","refs":["n1","n1"]}]`,
		`[{"code":"ambiguous_point","refs":["n1","n2","n3","n4"]}]`,
		`[{"code":"ambiguous_point","extra":1}]`,
		`[{"code":"ambiguous_point","code":"overlapped_point"}]`,
		`[{"Code":"ambiguous_point"}]`,
		`[{"code":""}]`,
		`[{"code":"ambiguous_point"},{"code":"ambiguous_point"}]`,
		`[{"code":"ambiguous_point","stage":"focus"}]`,
		`[{"code":"ambiguous_point","stage":""}]`,
		`[{"code":"ambiguous_point","reason":""}]`,
		`[{"code":"overlapped_point","stage":"","reason":""}]`,
		`[{"code":"ambiguous_point","reason":"x"}]`,
		`[{"code":"ambiguous_point","expected_len":0,"actual_len":0}]`,
		`[{"code":"ambiguous_point","expected_len":null}]`,
		`[{"code":"text_focus_conflict"}]`,
		`[{"code":"text_focus_conflict","stage":"verify","reason":"multiple_focused_editors"}]`,
		`[{"code":"text_focus_conflict","stage":"focus","reason":"other"}]`,
		`[{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors","expected_len":0,"actual_len":0}]`,
		`[{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors","refs":["n0"]}]`,
		`[{"code":"text_focus_conflict","stage":"","reason":"multiple_focused_editors"}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"whitespace_normalized","expected_len":3}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"whitespace_normalized","actual_len":3}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"whitespace_normalized","expected_len":-1,"actual_len":3}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"whitespace_normalized","expected_len":"3","actual_len":3}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"whitespace_normalized","expected_len":3,"actual_len":3,"refs":["n1"]}]`,
		`[{"code":"text_readback_mismatch","stage":"focus","reason":"node_stale"}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"unknown"}]`,
		`[{"code":"text_readback_unavailable","stage":"verify","reason":"suspected_decorated_prefix"}]`,
		`[{"code":"text_readback_mismatch","stage":"submit","reason":"suspected_decorated_prefix"}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix","refs":["n1"]}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix","expected_len":1}]`,
		`[{"code":"text_readback_mismatch","stage":"verify","reason":"content_changed","expected_len":1,"actual_len":0,"refs":[]}]`,
		`[{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale","expected_len":1,"actual_len":1}]`,
		`[{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale","refs":["n1"]}]`,
		`[{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale","reason":"readback_failed"}]`,
		`[{"code":"text_enter_newline"}]`,
		`[{"code":"text_enter_newline","stage":"verify","reason":"newline_inserted"}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"other"}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted","expected_len":1,"actual_len":2}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted","expected_len":1}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted","actual_len":2}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted","refs":["n1"]}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted","refs":[]}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted","extra":true}]`,
		`[{"code":"text_enter_newline","stage":null,"reason":"newline_inserted"}]`,
		`[{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"},{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"}]`,
		`[{"code":"ambiguous_point"},{"code":"overlapped_point"},{"code":"overlapped_trajectory"},{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors"},{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale"},{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"}]`,
	}
	for _, raw := range cases {
		var r Result
		if err := json.Unmarshal([]byte(`{"warnings":`+raw+`}`), &r); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestWarningsWireOrder(t *testing.T) {
	r := &Result{OperationID: "P1", OperationState: "finished", Outcome: "executed", Phase: "dispatch", TextInput: &TextInputView{Write: TextInputExecuted, Submit: TextInputExecuted}, AutoRecovery: &AutoRecoveryView{Strategy: AutoRecoveryTransientRetry, Attempts: 2}, Warnings: []WarningView{{Code: "ambiguous_point", Refs: []string{"n3", "n1"}}, {Code: "overlapped_trajectory"}}, TargetReference: "O2"}
	got, err := JSON(r)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"operation_id":"P1","operation_state":"finished","outcome":"executed","phase":"dispatch","text_input":{"write":"executed","submit":"executed"},"auto_recovery":{"strategy":"transient_retry","attempts":2},"warnings":[{"code":"ambiguous_point","refs":["n3","n1"]},{"code":"overlapped_trajectory"}],"target_reference":"O2"}`
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
	for _, empty := range [][]WarningView{nil, {}} {
		r.Warnings = empty
		got, err = JSON(r)
		if err != nil || bytes.Contains(got, []byte(`"warnings"`)) {
			t.Fatalf("empty warnings: %s %v", got, err)
		}
	}
	zero, one := 0, 1
	r.Warnings = []WarningView{{
		Code: "text_readback_mismatch", Stage: "verify", Reason: "cleared_non_empty",
		ExpectedLen: &zero, ActualLen: &one,
	}}
	got, err = JSON(r)
	if err != nil {
		t.Fatal(err)
	}
	want = `{"operation_id":"P1","operation_state":"finished","outcome":"executed","phase":"dispatch","text_input":{"write":"executed","submit":"executed"},"auto_recovery":{"strategy":"transient_retry","attempts":2},"warnings":[{"code":"text_readback_mismatch","stage":"verify","reason":"cleared_non_empty","expected_len":0,"actual_len":1}],"target_reference":"O2"}`
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
