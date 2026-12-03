package mcp

import (
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func encodeShellText(t *testing.T, view protocol.ShellView) string {
	t.Helper()
	viewRaw, err := jsonv2.Marshal(view)
	if err != nil {
		t.Fatalf("marshal shell: %v", err)
	}
	raw := []byte(`{"shell":` + string(viewRaw) + `}`)
	text, err := encodeResultText(raw, false, "")
	if err != nil {
		t.Fatalf("encode result text: %v", err)
	}
	return text
}

func decodeShellText(t *testing.T, text string) map[string]any {
	t.Helper()
	decoded, _, err := decodeResultTextV4(t, text)
	if err != nil {
		t.Fatalf("decode result text: %v\n%s", err, text)
	}
	shell, ok := decoded["shell"].(map[string]any)
	if !ok {
		t.Fatalf("decoded text has no shell member: %+v", decoded)
	}
	return shell
}

func shellOutputPtr(value string) *string { return &value }

// TestShellV2RawRoundTrip covers payloads that stay in raw byte mode: ordinary
// multi-line text, blank lines, tabs, trailing spaces and lines that look like
// envelope terminators.
func TestShellV2RawRoundTrip(t *testing.T) {
	outputs := []string{
		"alpha\nbeta\n",
		"no trailing newline",
		"\n\n",
		"line with trailing space \n\tliteral tab\nend shell\nend result\n",
		"中文输出\n第二行\n",
		"emoji 😀\n",
	}
	for _, output := range outputs {
		view := protocol.ShellView{
			Termination: "exited", ExitCode: intPtr(0), Output: shellOutputPtr(output),
			Truncated: boolPtr(false),
		}
		text := encodeShellText(t, view)
		header := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		found := false
		for _, line := range header {
			if strings.HasPrefix(line, "shell v2 ") {
				found = true
				if strings.Contains(line, "output_encoding=json") {
					t.Fatalf("raw output requested json encoding: %q", output)
				}
				if !strings.Contains(line, "output_bytes="+itoa(len(output))) {
					t.Fatalf("header bytes lost for %q: %s", output, line)
				}
			}
		}
		if !found {
			t.Fatalf("no shell v2 block for %q:\n%s", output, text)
		}
		decoded := decodeShellText(t, text)
		got, ok := decoded["output"].(string)
		if !ok || got != output {
			t.Fatalf("output round trip = %q ok=%v, want %q", got, ok, output)
		}
	}
}

// TestShellV2EmptyAndNullOutput covers the two no-body forms.
func TestShellV2EmptyAndNullOutput(t *testing.T) {
	cases := []struct {
		name   string
		output *string
		want   string
		null   bool
	}{
		{name: "empty", output: shellOutputPtr(""), want: "output_bytes=0"},
		{name: "null", output: nil, want: "output_bytes=null", null: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view := protocol.ShellView{Termination: "exited", ExitCode: intPtr(0), Output: tc.output,
				Truncated: boolPtr(false)}
			text := encodeShellText(t, view)
			if !strings.Contains(text, tc.want) || strings.Contains(text, "output_encoding=") {
				t.Fatalf("header = %s", text)
			}
			decoded := decodeShellText(t, text)
			if tc.null {
				if value, present := decoded["output"]; !present || value != nil {
					t.Fatalf("null output decoded as %#v", value)
				}
			} else if value, ok := decoded["output"].(string); !ok || value != "" {
				t.Fatalf("empty output decoded as %#v", decoded["output"])
			}
		})
	}
}

// TestShellV2JSONEscapeRoundTrip covers control, C1, format and line-separator
// characters that must force the single-line JSON encoding.
func TestShellV2JSONEscapeRoundTrip(t *testing.T) {
	output := "a\r\nb\x7fc\x00d\u0085e\u200df\u2028g\u2029h\U0001F600i\U000E0001j"
	view := protocol.ShellView{Termination: "exited", ExitCode: intPtr(0),
		Output: shellOutputPtr(output), Truncated: boolPtr(false)}
	text := encodeShellText(t, view)
	if !strings.Contains(text, " output_encoding=json") {
		t.Fatalf("json encoding not selected:\n%s", text)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	var headerIndex, bodyIndex = -1, -1
	for index, line := range lines {
		if strings.HasPrefix(line, "shell v2 ") {
			headerIndex = index
			bodyIndex = index + 1
			break
		}
	}
	if headerIndex < 0 || bodyIndex >= len(lines) {
		t.Fatalf("shell v2 block missing:\n%s", text)
	}
	body := lines[bodyIndex]
	for _, forbidden := range []string{"\r", "\x00", "\x7f", "\u0085", "\u200d", "\u2028", "\u2029"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("json body contains raw %q: %q", forbidden, body)
		}
	}
	for _, escaped := range []string{`\u007f`, `\u0085`, `\u200d`, `\u2028`, `\u2029`, `\udb40\udc01`} {
		if !strings.Contains(body, escaped) {
			t.Fatalf("json body missing %s: %q", escaped, body)
		}
	}
	decoded := decodeShellText(t, text)
	got, ok := decoded["output"].(string)
	if !ok || got != output {
		t.Fatalf("json output round trip mismatch: got %q want %q", got, output)
	}
}

// TestShellV2OutputErrorAndExtraMember covers the optional diagnostic line and
// the fallback rows after the closing line.
func TestShellV2OutputErrorAndExtraMember(t *testing.T) {
	raw := []byte(`{"shell":{"termination":"unknown","exit_code":null,"output":"text",` +
		`"truncated":null,"output_error":{"code":"shell_output_unavailable","message":"m"},` +
		`"future":7}}`)
	text, err := encodeResultText(raw, false, "")
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if !strings.Contains(text, "output_error ") ||
		!strings.Contains(text, `json v1 path="/shell/future" value=7`) {
		t.Fatalf("output_error/extra fallback missing:\n%s", text)
	}
	decoded := decodeShellText(t, text)
	if decoded["output"] != "text" {
		t.Fatalf("output = %#v", decoded["output"])
	}
	if decoded["output_error"] == nil {
		t.Fatalf("output_error lost: %+v", decoded)
	}
	if decoded["future"] == nil {
		t.Fatalf("extra member lost: %+v", decoded)
	}
}

// TestShellV2RejectsMalformedFrames proves the oracle rejects broken byte
// framing instead of silently resynchronizing on a newline.
func TestShellV2RejectsMalformedFrames(t *testing.T) {
	cases := map[string]string{
		"output too long": "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=9\nshort\nend shell\nend result\n",
		"missing end":     "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=5\nhello\n\nend result\n",
		"empty with json": "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=0 output_encoding=json\nend shell\nend result\n",
		"negative bytes":  "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=-1\nend shell\nend result\n",
		"bad order":       "result v4 ok\n\nshell v2 termination=exited truncated=false exit_code=0 output_bytes=1\nx\nend shell\nend result\n",
		"raw cr":          "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=2\na\rb\nend shell\nend result\n",
		"json not needed": "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=2 output_encoding=json\n\"ab\"\nend shell\nend result\n",
		"json length":     "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=3 output_encoding=json\n\"a\\r\"\nend shell\nend result\n",
		"unterminated raw": "result v4 ok\n\nshell v2 termination=exited exit_code=0 truncated=false output_bytes=2\nx\n",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := decodeResultTextV4(t, text); err == nil {
				t.Fatalf("malformed frame admitted:\n%s", text)
			}
		})
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	index := len(digits)
	for value > 0 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[index:])
}

func intPtr(value int) *int    { return &value }
func boolPtr(value bool) *bool { return &value }
