package mcp

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestWarningsTestDecoderStrict(t *testing.T) {
	for _, body := range []string{
		"warning code=ambiguous_point extra=x",
		"warning code=ambiguous_point code=overlapped_point",
		"warning refs=n1 code=ambiguous_point",
		"warning code=ambiguous_point\nwarning code=ambiguous_point",
		"warning code=ambiguous_point\nwarning code=overlapped_point\nwarning code=overlapped_trajectory\nwarning code=text_focus_conflict stage=focus reason=multiple_focused_editors\nwarning code=text_readback_unavailable stage=verify reason=node_stale\nwarning code=text_enter_newline stage=submit reason=newline_inserted",
		"warning code=ambiguous_point\njson v1 path=\"/warnings\" value=null",
		"json v1 path=\"/warnings\" value=null\nwarning code=ambiguous_point",
		"json v1 path=\"/warnings\" value=[null]\nwarning code=ambiguous_point",
	} {
		_, _, err := decodeResultTextV4(t, "result v4 ok\n"+body+"\nend result\n")
		if err == nil {
			t.Fatalf("accepted malformed warning: %s", body)
		}
		if strings.Contains(err.Error(), "note") {
			t.Fatalf("malformed warning failed only through the note oracle: %v: %s", err, body)
		}
	}
}

func TestWarningsProjection(t *testing.T) {
	body := `{"outcome":"uncertain","warnings":[{"code":"action_completion_unknown"}],"observation":{"status":"complete","id":"O2"},"error":{"code":"action_result_uncertain","message":"unknown"}}`
	rendered, _ := encodeResultText([]byte(body), true, "")
	if !strings.Contains(rendered, "warning code=action_completion_unknown") || !strings.Contains(rendered, "O2") {
		t.Fatal(rendered)
	}

	good, _ := encodeResultText([]byte(`{"warnings":[{"code":"ambiguous_point","refs":["n1","n2"]},{"code":"text_readback_mismatch","stage":"verify","reason":"length_changed","expected_len":7,"actual_len":5}]}`), false, "")
	if !strings.Contains(good, "warning code=ambiguous_point refs=n1,n2\nwarning code=text_readback_mismatch stage=verify reason=length_changed expected_len=7 actual_len=5\n") {
		t.Fatal(good)
	}
	if _, _, err := decodeResultTextV4(t, good); err != nil {
		t.Fatalf("derived note projection rejected: %v\n%s", err, good)
	}
	bad, _ := encodeResultText([]byte(`{"warnings":[{"code":"ambiguous_point"},{"code":"bad"}]}`), false, "")
	if strings.Contains(bad, "warning code=") || !strings.Contains(bad, `json v1 path="/warnings"`) {
		t.Fatal(bad)
	}
	if _, _, err := decodeResultTextV4(t, bad); err != nil {
		t.Fatalf("fallback projection rejected: %v\n%s", err, bad)
	}
}

func TestWarningsModeParity(t *testing.T) {
	expectedLen, actualLen := 12, 12
	for _, warnings := range [][]protocol.WarningView{nil, {{Code: "action_assumed", Refs: []string{"n42"}}}, {{Code: "overlapped_point", Refs: []string{"n57"}}, {Code: "action_assumed", Refs: []string{"n42"}}}, {{Code: "overlapped_point", Refs: []string{"n3", "n1"}}}, {{Code: "ambiguous_point"}, {Code: "overlapped_trajectory", Refs: []string{"n2"}}}, {
		{Code: "text_focus_conflict", Stage: "focus", Reason: "multiple_focused_editors", Refs: []string{"n3708"}},
		{Code: "text_readback_mismatch", Stage: "verify", Reason: "whitespace_normalized", ExpectedLen: &expectedLen, ActualLen: &actualLen},
		{Code: "text_readback_unavailable", Stage: "verify", Reason: "node_stale"},
		{Code: "text_enter_newline", Stage: "submit", Reason: "newline_inserted"},
	}} {
		source := &protocol.Result{OperationID: "P1", Outcome: "executed", AutoRecovery: &protocol.AutoRecoveryView{Strategy: protocol.AutoRecoveryTransientRetry, Attempts: 2}, Warnings: warnings, TargetReference: "O2"}
		before := rmfResultBytes(t, source)
		e := &execution{result: source}
		canonical, err := canonicalResult(e)
		if err != nil {
			t.Fatal(err)
		}
		expected := ""
		for _, w := range warnings {
			expected += "warning code=" + w.Code
			if w.Stage != "" {
				expected += " stage=" + w.Stage
			}
			if w.Reason != "" {
				expected += " reason=" + w.Reason
			}
			if w.ExpectedLen != nil {
				expected += " expected_len=" + strconv.Itoa(*w.ExpectedLen)
			}
			if w.ActualLen != nil {
				expected += " actual_len=" + strconv.Itoa(*w.ActualLen)
			}
			if len(w.Refs) > 0 {
				expected += " refs=" + strings.Join(w.Refs, ",")
			}
			expected += "\n"
		}
		for _, mode := range []ResultMode{ResultModeText, ResultModeStructured, ResultModeBoth} {
			out := projectExecution(e, "act", mode)
			if out.IsError {
				t.Fatalf("mode %v error", mode)
			}
			if mode != ResultModeText {
				if got := rmfStructuredBytes(t, out.StructuredContent); !bytes.Equal(got, canonical) {
					t.Fatalf("mode %v structured mismatch: %s", mode, got)
				}
			} else if out.StructuredContent != nil {
				t.Fatal("text mode structured content")
			}
			if mode == ResultModeStructured {
				if len(out.Content) != 0 {
					t.Fatal("structured mode text content")
				}
				continue
			}
			text := testTextContent(t, out)
			if expected != "" {
				if !strings.Contains(text, "auto_recovery strategy=transient_retry attempts=2\n"+expected) {
					t.Fatal(text)
				}
			} else if strings.Contains(text, "warning ") {
				t.Fatal(text)
			}
			if strings.Contains(text, `path="/warnings"`) {
				t.Fatal(text)
			}
		}
		if !bytes.Equal(before, rmfResultBytes(t, source)) {
			t.Fatal("projection mutated source")
		}
	}
}
func TestWarningsDecoratedPrefixModes(t *testing.T) {
	for _, partial := range []bool{false, true} {
		r := &protocol.Result{OperationID: "P1", Outcome: "executed", Warnings: []protocol.WarningView{{
			Code: "text_readback_mismatch", Stage: "verify", Reason: "suspected_decorated_prefix", ExpectedLen: new(4), ActualLen: new(8),
		}}}
		if partial {
			r.Outcome = protocol.OutcomePartial
			r.TextInput = &protocol.TextInputView{Write: protocol.TextInputExecuted, Submit: protocol.TextInputNotExecuted}
			r.Error = &protocol.Error{Code: protocol.CodeTextSubmitNotExecuted, Message: "partial", Details: map[string]any{"stage": "verify", "reason": "readback_mismatch"}}
		}
		e := &execution{result: r}
		want, err := canonicalResult(e)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []ResultMode{ResultModeText, ResultModeStructured, ResultModeBoth} {
			out := projectExecution(e, "act", mode)
			if out.IsError != partial {
				t.Fatalf("wrong isError in %v", mode)
			}
			if mode != ResultModeText && !bytes.Equal(rmfStructuredBytes(t, out.StructuredContent), want) {
				t.Fatal("structured warning mismatch")
			}
			if mode != ResultModeStructured {
				line := "warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8\n"
				if strings.Count(testTextContent(t, out), line) != 1 {
					t.Fatal("missing or duplicated prefix warning")
				}
			}
		}
	}
}

func TestWarningsWholeFieldFallback(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `[{"code":"ambiguous_point"},{"code":"bad"}]`, `[{"code":"ambiguous_point"},{"code":"ambiguous_point"}]`, `[{"code":"ambiguous_point"},{"code":"overlapped_point"},{"code":"overlapped_trajectory"},{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors"},{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale"},{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"}]`, `[{"code":"overlapped_point","refs":[]}]`, `[{"code":"overlapped_point","refs":["n1","n1"]}]`, `[{"code":"overlapped_point","future":true}]`, `[{"code":"overlapped_point","code":"ambiguous_point"}]`, `[{"code":"text_readback_mismatch","stage":"verify","reason":"length_changed","expected_len":3}]`} {
		text, err := encodeResultText([]byte(`{"warnings":`+raw+`}`), false, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, "warning code=") || strings.Count(text, `json v1 path="/warnings" value=`) != 1 || !strings.Contains(text, `json v1 path="/warnings" value=`+raw) {
			t.Fatalf("partial or lossy fallback: %s", text)
		}
	}
}
