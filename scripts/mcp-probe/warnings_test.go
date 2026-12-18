package main

import (
	"encoding/json/v2"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"testing"
)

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
}

func TestWarningsSequenceRejects(t *testing.T) {
	for _, body := range []string{
		"warning code=ambiguous_point\nwarning code=ambiguous_point\n",
		"warning code=ambiguous_point\nwarning code=overlapped_point\nwarning code=overlapped_trajectory\n",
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
	for _, tc := range []struct {
		body  string
		valid bool
	}{{good, true}, {"", false}, {"warning code=ambiguous_point refs=n1,n3\nwarning code=overlapped_trajectory\n", false}, {"warning code=ambiguous_point refs=n3,n1\n", false}, {"warning code=overlapped_point refs=n3,n1\nwarning code=overlapped_trajectory\n", false}, {"warning code=overlapped_trajectory\nwarning code=ambiguous_point refs=n3,n1\n", false}} {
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
