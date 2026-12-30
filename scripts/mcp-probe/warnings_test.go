package main

import (
	"encoding/json/v2"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"testing"
)

func TestWarningsDecoratedPrefix(t *testing.T) {
	const line = "warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix"
	for _, tc := range []struct {
		line string
		ok   bool
	}{
		{line, true},
		{line + " expected_len=4 actual_len=8", true},
		{line + " refs=n1", false},
		{line + " actual_len=8", false},
		{line + "_unknown", false},
		{"warning code=text_readback_unavailable stage=verify reason=suspected_decorated_prefix", false},
		{"warning code=text_readback_mismatch stage=submit reason=suspected_decorated_prefix", false},
	} {
		p := &v4Parser{object: map[string]any{}, seen: map[string]bool{}}
		if err := p.decodeWarning(tc.line); (err == nil) != tc.ok {
			t.Errorf("unexpected validity for %s", tc.line)
		}
	}
}

func TestWarningsParser(t *testing.T) {
	p := &v4Parser{object: map[string]any{}, seen: map[string]bool{}}
	if err := p.decodeWarning("warning code=ambiguous_point refs=n1,n2"); err != nil {
		t.Fatal(err)
	}
	if err := p.decodeWarning("warning code=ambiguous_point"); err == nil {
		t.Fatal("duplicate accepted")
	}
	if err := p.decodeWarning("warning code=overlapped_point refs=n0"); err == nil {
		t.Fatal("invalid ref accepted")
	}
	if err := p.decodeWarning("warning code=overlapped_trajectory"); err != nil {
		t.Fatal(err)
	}
	if err := p.decodeWarning("warning code=text_readback_mismatch stage=verify reason=length_changed expected_len=7 actual_len=5"); err != nil {
		t.Fatal(err)
	}
	if err := p.decodeWarning("warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs=n2"); err != nil {
		t.Fatal(err)
	}
	if err := p.decodeWarning("warning code=text_enter_newline stage=submit reason=newline_inserted"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"warning code=text_readback_mismatch stage=verify reason=length_changed expected_len=07 actual_len=5",
		"warning code=text_readback_mismatch stage=verify reason=length_changed expected_len=-1 actual_len=5",
		"warning code=text_readback_mismatch stage=verify reason=length_changed expected_len=7",
		"warning code=text_readback_unavailable stage=verify reason=node_stale refs=n1",
		"warning code=text_focus_conflict stage=verify reason=multiple_focused_editors",
		"warning code=text_readback_mismatch reason=length_changed stage=verify expected_len=7 actual_len=5",
		"warning code=text_enter_newline stage=verify reason=newline_inserted",
		"warning code=text_enter_newline stage=submit reason=other",
		"warning code=text_enter_newline stage=submit reason=newline_inserted refs=n1",
		"warning code=text_enter_newline stage=submit reason=newline_inserted expected_len=1 actual_len=2",
	} {
		if err := p.decodeWarning(bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestWarningsSequenceRejects(t *testing.T) {
	for _, body := range []string{
		"warning code=ambiguous_point\nwarning code=ambiguous_point\n",
		"warning code=ambiguous_point\nwarning code=overlapped_point\nwarning code=overlapped_trajectory\nwarning code=text_focus_conflict stage=focus reason=multiple_focused_editors\nwarning code=text_readback_unavailable stage=verify reason=node_stale\nwarning code=text_enter_newline stage=submit reason=newline_inserted",
		"warning code=ambiguous_point\njson v1 path=\"/warnings\" value=[{\"code\":\"overlapped_point\"}]\n",
		"json v1 path=\"/warnings\" value=null\nwarning code=ambiguous_point\n",
		"json v1 path=\"/warnings\" value=[null]\nwarning code=ambiguous_point\n",
	} {
		t.Run(body, func(t *testing.T) {
			if _, failure := decodeResultText("result v4 ok\n" + body + "end result\n"); failure == nil {
				t.Fatal("accepted invalid sequence")
			}
		})
	}
}
func TestWarningsBothModeParity(t *testing.T) {
	raw := `{"operation_id":"P1","outcome":"executed","warnings":[{"code":"ambiguous_point","refs":["n3","n1"]},{"code":"overlapped_trajectory"}]}`
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	good := "warning code=ambiguous_point refs=n3,n1\nwarning code=overlapped_trajectory\n"
	touchNote := probeNoteLine("touch_warning") + "\n"
	for _, tc := range []struct {
		body  string
		valid bool
	}{{good + touchNote, true}, {"", false}, {"warning code=ambiguous_point refs=n1,n3\nwarning code=overlapped_trajectory\n" + touchNote, false}, {"warning code=ambiguous_point refs=n3,n1\n" + touchNote, false}, {"warning code=overlapped_point refs=n3,n1\nwarning code=overlapped_trajectory\n" + touchNote, false}, {"warning code=overlapped_trajectory\nwarning code=ambiguous_point refs=n3,n1\n" + touchNote, false}} {
		result := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "result v4 ok op=P1\n" + tc.body + "end result\n"}}, StructuredContent: payload}
		_, failure := project(result, resultModeBoth)
		if (failure == nil) != tc.valid {
			t.Fatalf("body %q: %v", tc.body, failure)
		}
	}
}

func TestWarningsFallbackBothModeParity(t *testing.T) {
	raw := `[{"code":"ambiguous_point"},{"code":"future_warning","extra":true}]`
	var warnings any
	if err := json.Unmarshal([]byte(raw), &warnings); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"outcome": "executed", "warnings": warnings}
	text := "result v4 ok\njson v1 path=\"/warnings\" value=" + raw + "\nend result\n"
	result := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}, StructuredContent: payload}
	if _, failure := project(result, resultModeBoth); failure != nil {
		t.Fatalf("whole-field fallback parity: %v", failure)
	}
	payload["warnings"] = []any{map[string]any{"code": "ambiguous_point"}}
	if _, failure := project(result, resultModeBoth); failure == nil {
		t.Fatal("accepted partial structured warnings")
	}
}

func TestWarningsAssumed(t *testing.T) {
	for _, dual := range []bool{true, false} {
		p := &v4Parser{object: map[string]any{}, seen: map[string]bool{}}
		if dual {
			if err := p.decodeWarning("warning code=overlapped_point refs=n57"); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.decodeWarning("warning code=action_assumed refs=n42"); err != nil {
			t.Fatal(err)
		}
		p.noteFacts.waitTimeout = true
		if p.decodeNoteLine(probeNoteLine("touch_warning")) == nil {
			t.Fatal("accepted wrong note")
		}
		if err := p.decodeNoteLine(`note touch_warning "` + assumedTouchNote + `"`); err != nil {
			t.Fatal(err)
		}
		if err := p.decodeNoteLine(probeNoteLine("wait_timeout")); err != nil {
			t.Fatal(err)
		}
		if err := checkResultV4Notes(p); err != nil {
			t.Fatal(err)
		}
	}
}
