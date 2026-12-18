package protocol

import (
	"bytes"
	"encoding/json/v2"
	"testing"
)

func TestWarningsRoundTrip(t *testing.T) {
	raw := []byte(`{"warnings":[{"code":"overlapped_point","refs":["n1"]}]}`)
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

func TestWarningsRejectInvalid(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `[null]`, `[{}]`, `[{"code":"x"}]`, `[{"code":"ambiguous_point","refs":[]}]`, `[{"code":"ambiguous_point","refs":null}]`, `[{"code":"ambiguous_point","refs":["n0"]}]`, `[{"code":"ambiguous_point","refs":["n1","n1"]}]`, `[{"code":"ambiguous_point","extra":1}]`, `[{"code":"ambiguous_point","code":"overlapped_point"}]`, `[{"code":"ambiguous_point"},{"code":"ambiguous_point"}]`, `[{"code":"ambiguous_point"},{"code":"overlapped_point"},{"code":"overlapped_trajectory"}]`} {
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
}
