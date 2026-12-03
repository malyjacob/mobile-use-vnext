package main

import (
	"encoding/json/v2"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// normalizeShellV2Blocks is the probe-local byte-cursor for the shell v2 frame.
// It consumes each block by output_bytes (raw mode) or one strict JSON string
// (json mode) and rewrites it as one shell v1 block, which the existing block
// decoder understands. Everything outside the frame is copied verbatim, so the
// ordinary result v4 line rules never see the payload.
func normalizeShellV2Blocks(text string) (string, *checkError) {
	if !strings.Contains(text, "shell v2 ") {
		return text, nil
	}
	var out strings.Builder
	pos := 0
	for pos < len(text) {
		end := strings.IndexByte(text[pos:], '\n')
		if end < 0 {
			return "", failf("text_shell_v2_unterminated")
		}
		line := text[pos : pos+end]
		pos += end + 1
		if !strings.HasPrefix(line, "shell v2 ") {
			out.WriteString(line)
			out.WriteByte('\n')
			continue
		}
		fields := strings.Split(line, " ")
		if len(fields) < 6 || len(fields) > 7 || fields[0] != "shell" || fields[1] != "v2" {
			return "", failf("text_shell_v2_header_invalid")
		}
		keys := []string{"termination=", "exit_code=", "truncated=", "output_bytes="}
		values := make([]string, len(keys))
		for i, key := range keys {
			if !strings.HasPrefix(fields[2+i], key) {
				return "", failf("text_shell_v2_header_order_invalid")
			}
			values[i] = strings.TrimPrefix(fields[2+i], key)
		}
		encoding := ""
		if len(fields) == 7 {
			if !strings.HasPrefix(fields[6], "output_encoding=") {
				return "", failf("text_shell_v2_encoding_invalid")
			}
			encoding = strings.TrimPrefix(fields[6], "output_encoding=")
		}
		if !resultToken(values[0]) {
			return "", failf("text_shell_termination_missing")
		}
		if values[1] != "null" {
			if _, err := strconv.Atoi(values[1]); err != nil {
				return "", failf("text_shell_exit_invalid")
			}
		}
		if values[2] != "null" && values[2] != "true" && values[2] != "false" {
			return "", failf("text_shell_truncated_invalid")
		}
		bytesValue := int64(-1)
		if values[3] != "null" {
			if values[3] == "" || strings.HasPrefix(values[3], "+") ||
				strings.HasPrefix(values[3], "-") ||
				(len(values[3]) > 1 && values[3][0] == '0') {
				return "", failf("text_shell_output_bytes_invalid")
			}
			parsed, err := strconv.ParseUint(values[3], 10, 63)
			if err != nil {
				return "", failf("text_shell_output_bytes_invalid")
			}
			bytesValue = int64(parsed)
		}
		if encoding != "" {
			if bytesValue <= 0 || encoding != "json" {
				return "", failf("text_shell_v2_encoding_invalid")
			}
		}
		output := ""
		if bytesValue > 0 {
			if encoding == "json" {
				lineEnd := strings.IndexByte(text[pos:], '\n')
				if lineEnd < 0 {
					return "", failf("text_shell_v2_unterminated")
				}
				rawLine := text[pos : pos+lineEnd]
				pos += lineEnd + 1
				if containsRawShellUnsafe(rawLine) {
					return "", failf("text_shell_v2_encoding_unescaped")
				}
				if err := json.Unmarshal([]byte(rawLine), &output); err != nil {
					return "", failf("text_shell_v2_json_output_invalid")
				}
				if int64(len(output)) != bytesValue {
					return "", failf("text_shell_v2_output_bytes_mismatch")
				}
				if !needsJSONShellOutput(output) {
					return "", failf("text_shell_v2_encoding_unneeded")
				}
			} else {
				if int64(len(text)-pos) < bytesValue {
					return "", failf("text_shell_v2_unterminated")
				}
				output = text[pos : pos+int(bytesValue)]
				pos += int(bytesValue)
				if !utf8.ValidString(output) || needsJSONShellOutput(output) {
					return "", failf("text_shell_v2_encoding_missing")
				}
				if !strings.HasSuffix(output, "\n") {
					if pos >= len(text) || text[pos] != '\n' {
						return "", failf("text_shell_v2_frame_missing")
					}
					pos++
				}
			}
		}
		quoted, err := json.Marshal(output)
		if err != nil {
			return "", failf("text_shell_v2_json_output_invalid")
		}
		out.WriteString("shell v1 termination=" + values[0] + " exit_code=" + values[1] +
			" truncated=" + values[2] + " output_bytes=" + values[3] + "\n")
		if bytesValue >= 0 {
			out.WriteString("output " + string(quoted) + "\n")
		}
		if pos < len(text) && strings.HasPrefix(text[pos:], "output_error ") {
			lineEnd := strings.IndexByte(text[pos:], '\n')
			if lineEnd < 0 {
				return "", failf("text_shell_v2_unterminated")
			}
			out.WriteString(text[pos : pos+lineEnd+1])
			pos += lineEnd + 1
		}
		if !strings.HasPrefix(text[pos:], "end shell\n") {
			return "", failf("text_shell_v2_unterminated")
		}
		out.WriteString("end shell\n")
		pos += len("end shell\n")
	}
	return out.String(), nil
}

// needsJSONShellOutput mirrors the encoder's raw-mode admissibility rule.
func needsJSONShellOutput(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if shellRuneNeedsEscape(r) {
			return true
		}
	}
	return false
}

func shellRuneNeedsEscape(r rune) bool {
	if r < 0x20 && r != '\n' && r != '\t' {
		return true
	}
	if r == 0x7F || (r >= 0x80 && r <= 0x9F) {
		return true
	}
	if unicode.Is(unicode.Cf, r) {
		return true
	}
	return r == 0x2028 || r == 0x2029
}

// containsRawShellUnsafe reports literal characters that the JSON-mode line
// must escape. Escaped sequences are plain ASCII and therefore pass.
func containsRawShellUnsafe(line string) bool {
	for _, r := range line {
		if r < 0x20 || shellRuneNeedsEscape(r) {
			return true
		}
	}
	return false
}

// quoteProbeShellJSON produces the one-line escaped carrier used by the fake
// adapter. It is the probe's independent copy of the documented rule.
func quoteProbeShellJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if shellRuneNeedsEscape(r) {
				if r <= 0xFFFF {
					b.WriteString(`\u` + hex4(r))
				} else {
					value := r - 0x10000
					b.WriteString(`\u` + hex4(0xD800+(value>>10)))
					b.WriteString(`\u` + hex4(0xDC00+(value&0x3FF)))
				}
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func hex4(r rune) string {
	const digits = "0123456789abcdef"
	var out [4]byte
	out[0] = digits[(r>>12)&0xF]
	out[1] = digits[(r>>8)&0xF]
	out[2] = digits[(r>>4)&0xF]
	out[3] = digits[r&0xF]
	return string(out[:])
}
