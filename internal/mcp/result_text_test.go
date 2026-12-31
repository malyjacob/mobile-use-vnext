package mcp

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"github.com/malyjacob/mobile-use-vnext/internal/diagnosistext"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func decodeResultJSON(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("second JSON value")
		}
		return nil, fmt.Errorf("trailing JSON: %w", err)
	}
	return v, nil
}

// decodeResultText decodes the current result v4 envelope. The legacy result v3
// decoder remains available for historical discovery fixtures that have not yet
// migrated; the production encoder only emits v4.
func decodeResultText(t *testing.T, text string) (map[string]any, bool, error) {
	t.Helper()
	if strings.HasPrefix(text, "result v3 is_error=") {
		return decodeResultTextV3(t, text)
	}
	return decodeResultTextV4(t, text)
}

// ---------------------------------------------------------------- result v4 decoder

// normalizeShellV2Blocks consumes every shell v2 block by its byte frame and
// rewrites it as the equivalent single-chunk shell v1 block. The rest of the
// envelope is copied byte-for-byte, so the ordinary line rules apply only
// outside the framed payload. The rewrite is the test oracle's byte cursor: a
// payload may contain blank lines, tabs, trailing spaces, CR (JSON mode), or
// the literal lines "end shell"/"end result".
func normalizeShellV2Blocks(text string) (string, error) {
	if !strings.Contains(text, "shell v2 ") {
		return text, nil
	}
	var out strings.Builder
	pos := 0
	for pos < len(text) {
		end := strings.IndexByte(text[pos:], '\n')
		if end < 0 {
			return "", fmt.Errorf("shell v2 block is not LF terminated")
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
			return "", fmt.Errorf("invalid shell v2 header")
		}
		keys := []string{"termination=", "exit_code=", "truncated=", "output_bytes="}
		values := make([]string, len(keys))
		for i, key := range keys {
			if !strings.HasPrefix(fields[2+i], key) {
				return "", fmt.Errorf("shell v2 header field order is invalid")
			}
			values[i] = strings.TrimPrefix(fields[2+i], key)
		}
		encoding := ""
		if len(fields) == 7 {
			if !strings.HasPrefix(fields[6], "output_encoding=") {
				return "", fmt.Errorf("shell v2 encoding field is invalid")
			}
			encoding = strings.TrimPrefix(fields[6], "output_encoding=")
		}
		if !resultToken(values[0]) {
			return "", fmt.Errorf("shell v2 termination is invalid")
		}
		if values[1] != "null" {
			if _, err := strconv.Atoi(values[1]); err != nil {
				return "", fmt.Errorf("shell v2 exit code is invalid")
			}
		}
		if values[2] != "null" && values[2] != "true" && values[2] != "false" {
			return "", fmt.Errorf("shell v2 truncated is invalid")
		}
		bytesValue := int64(-1)
		if values[3] != "null" {
			if values[3] == "" || strings.HasPrefix(values[3], "+") ||
				strings.HasPrefix(values[3], "-") ||
				(len(values[3]) > 1 && values[3][0] == '0') {
				return "", fmt.Errorf("shell v2 output_bytes is invalid")
			}
			parsed, err := strconv.ParseUint(values[3], 10, 63)
			if err != nil {
				return "", fmt.Errorf("shell v2 output_bytes is invalid")
			}
			bytesValue = int64(parsed)
		}
		if encoding != "" {
			if bytesValue <= 0 || encoding != "json" {
				return "", fmt.Errorf("shell v2 output_encoding is invalid")
			}
		}
		output := ""
		if bytesValue > 0 {
			if encoding == "json" {
				lineEnd := strings.IndexByte(text[pos:], '\n')
				if lineEnd < 0 {
					return "", fmt.Errorf("shell v2 json output is unterminated")
				}
				rawLine := text[pos : pos+lineEnd]
				pos += lineEnd + 1
				if err := json.Unmarshal([]byte(rawLine), &output); err != nil {
					return "", fmt.Errorf("shell v2 json output is invalid")
				}
				if int64(len(output)) != bytesValue {
					return "", fmt.Errorf("shell v2 json output length mismatch")
				}
				if !needsJSONOutputEncoding(output) {
					return "", fmt.Errorf("shell v2 json output was not required")
				}
			} else {
				if int64(len(text)-pos) < bytesValue {
					return "", fmt.Errorf("shell v2 raw output is truncated")
				}
				output = text[pos : pos+int(bytesValue)]
				pos += int(bytesValue)
				if !utf8.ValidString(output) || needsJSONOutputEncoding(output) {
					return "", fmt.Errorf("shell v2 raw output needed json encoding")
				}
				if !strings.HasSuffix(output, "\n") {
					if pos >= len(text) || text[pos] != '\n' {
						return "", fmt.Errorf("shell v2 raw output is not framed")
					}
					pos++
				}
			}
		}
		out.WriteString("shell v1 termination=" + values[0] + " exit_code=" + values[1] +
			" truncated=" + values[2] + " output_bytes=" + values[3] + "\n")
		if bytesValue >= 0 {
			out.WriteString("output " + quoteResult(output) + "\n")
		}
		if pos < len(text) && strings.HasPrefix(text[pos:], "output_error ") {
			lineEnd := strings.IndexByte(text[pos:], '\n')
			if lineEnd < 0 {
				return "", fmt.Errorf("shell v2 output_error is unterminated")
			}
			out.WriteString(text[pos : pos+lineEnd+1])
			pos += lineEnd + 1
		}
		if !strings.HasPrefix(text[pos:], "end shell\n") {
			return "", fmt.Errorf("shell v2 block is not closed")
		}
		out.WriteString("end shell\n")
		pos += len("end shell\n")
	}
	return out.String(), nil
}

// canonicalResultV4NoteFacts records the canonical-line facts seen by the test
// decoder. It is deliberately independent of the encoder facts and never reads
// values that arrived through json v1 fallback lines; the only cross-fallback
// fact is hasImageError, which also recognizes json v1 path="/image/error".
type canonicalResultV4NoteFacts struct {
	headerState       string
	headerPhase       string
	textEnterNewline  bool
	textPrefix        bool
	textReadback      bool
	textFocusConflict bool
	actionAssumed     bool
	touchWarning      bool
	hasCanonicalImage bool
	hasImageSize      bool
	hasImageCrop      bool
	hasImageError     bool
	hasWatchLine      bool
	actWatchComplete  bool
	waitTimeout       bool
	waitCondition     string
}

// resultV4ParsedNote is one decoded note line (closed kind and controlled text).
type resultV4ParsedNote struct {
	kind string
	text string
}

// resultV4NoteKindOrder and resultV4NoteKindTexts are the decoder's own copy
// of the closed note contract. The test oracle never calls the encoder helpers.
var resultV4NoteKindOrder = map[string]int{
	"crop_map":            1,
	"contact_sheet":       2,
	"text_enter_newline":  3,
	"text_prefix":         4,
	"text_readback":       5,
	"text_focus_conflict": 6,
	"touch_warning":       7,
	"queued":              8,
	"wait_timeout_met":    9,
	"wait_timeout":        10,
}

var resultV4NoteKindTexts = map[string]string{
	"crop_map":            "map image pixel (x,y) to screen: (floor(l+(x+0.5)*(r-l)/W), floor(t+(y+0.5)*(b-t)/H)); do not rotate; input needs a ready O",
	"contact_sheet":       "contact sheet frames are tiled and scaled separately; never use sheet coordinates as screen coordinates",
	"text_enter_newline":  "ENTER inserted a newline in the editor instead of submitting; check the latest O and tap the send/publish button rather than repeating ENTER",
	"text_prefix":         "readback equals pre-write hint plus requested text; prefix may be real; never strip or blindly rewrite; verify visible text and submission state on latest O or strict snap before acting again",
	"text_readback":       "write accepted without exact readback confirmation; verify the field and submission state on latest O or strict snap before acting again; never rewrite blindly",
	"text_focus_conflict": "another editable field also reported focus; verify the intended field on latest O before submitting",
	"touch_warning":       "warning refs belong to the request O, not the new O; verify which control responded on the new O",
	"queued":              "still waiting in the read FIFO (6 items, 45s); device capture has not started yet",
	"wait_timeout_met":    "target condition is met on this frame despite timeout (e.g. stability pending); check the tree before repeating",
	"wait_timeout":        "wait timed out without cancelling any executed action; read the returned frame or recover a missing observation before waiting again",
}

// expectedCanonicalResultV4Notes independently derives the expected tail notes
// from the canonical facts in the fixed table order and truncates to three.
const testAssumeNote = "action assumed; warning refs belong to the request O, not the new O; verify which control responded before retrying"

func expectedCanonicalResultV4Notes(facts canonicalResultV4NoteFacts) []resultV4ParsedNote {
	var notes []resultV4ParsedNote
	add := func(kind string) {
		notes = append(notes, resultV4ParsedNote{kind: kind, text: resultV4NoteKindTexts[kind]})
	}
	if facts.hasCanonicalImage && !facts.hasImageError && facts.hasImageSize && facts.hasImageCrop {
		add("crop_map")
	}
	if facts.hasCanonicalImage && !facts.hasImageError && (facts.hasWatchLine || facts.actWatchComplete) {
		add("contact_sheet")
	}
	if facts.textEnterNewline {
		add("text_enter_newline")
	}
	if facts.textPrefix {
		add("text_prefix")
	}
	if facts.textReadback {
		add("text_readback")
	}
	if facts.textFocusConflict {
		add("text_focus_conflict")
	}
	if facts.actionAssumed {
		notes = append(notes, resultV4ParsedNote{kind: "touch_warning", text: testAssumeNote})
	} else if facts.touchWarning {
		add("touch_warning")
	}
	if facts.headerState == "running" && facts.headerPhase == "queued" {
		add("queued")
	}
	if facts.waitTimeout && facts.waitCondition == "met" {
		add("wait_timeout_met")
	}
	if facts.waitTimeout && facts.waitCondition != "met" {
		add("wait_timeout")
	}
	if len(notes) > 3 {
		notes = notes[:3]
	}
	return notes
}

// decodeResultV4NoteLine parses one strict note line `note <kind> "<text>"`.
func decodeResultV4NoteLine(line string) (resultV4ParsedNote, int, error) {
	rest, ok := strings.CutPrefix(line, "note ")
	if !ok {
		return resultV4ParsedNote{}, 0, fmt.Errorf("invalid note line")
	}
	separator := strings.IndexByte(rest, ' ')
	if separator <= 0 {
		return resultV4ParsedNote{}, 0, fmt.Errorf("invalid note line")
	}
	kind := rest[:separator]
	rank, known := resultV4NoteKindOrder[kind]
	if !known {
		return resultV4ParsedNote{}, 0, fmt.Errorf("unknown note kind %q", kind)
	}
	text, err := decodeResultV4NotePayload(rest[separator+1:])
	if err != nil {
		return resultV4ParsedNote{}, 0, err
	}
	if text != resultV4NoteKindTexts[kind] && !(kind == "touch_warning" && text == testAssumeNote) {
		return resultV4ParsedNote{}, 0, fmt.Errorf("note %s text mismatch", kind)
	}
	return resultV4ParsedNote{kind: kind, text: text}, rank, nil
}

// decodeResultV4NotePayload accepts exactly one single-line JSON string
// literal. Raw control characters, trailing values and non-string scalars are
// rejected with the same strictness as the error message column.
func decodeResultV4NotePayload(payload string) (string, error) {
	if len(payload) < 2 || payload[0] != '"' || payload[len(payload)-1] != '"' {
		return "", fmt.Errorf("note payload is not a JSON string")
	}
	for index := 0; index < len(payload); index++ {
		if payload[index] < 0x20 {
			return "", fmt.Errorf("note payload contains a raw control character")
		}
	}
	var text string
	if json.Unmarshal([]byte(payload), &text) != nil {
		return "", fmt.Errorf("note payload is not a strict JSON string")
	}
	return text, nil
}

// resultV4LineFieldValue reads one bare key=value token from a canonical line.
func resultV4LineFieldValue(line, prefix, key string) string {
	for _, part := range strings.Fields(strings.TrimPrefix(line, prefix)) {
		name, value, ok := strings.Cut(part, "=")
		if ok && name == key {
			return value
		}
	}
	return ""
}

// decodeResultTextV4 is an independent, test-only oracle for the compact v4
// syntax. It reconstructs the projected facts (never calls the encoder) and
// applies only the documented defaults: an obs line without status is the
// omitted "complete" default.
func decodeResultTextV4(t *testing.T, text string) (map[string]any, bool, error) {
	t.Helper()
	normalized, err := normalizeShellV2Blocks(text)
	if err != nil {
		return nil, false, err
	}
	text = normalized
	bad := func() (map[string]any, bool, error) { return nil, false, fmt.Errorf("invalid result v4 text") }
	if text == "" || strings.ContainsRune(text, '\r') ||
		!strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
		return nil, false, fmt.Errorf("result text must be non-empty LF text with one trailer")
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) < 2 || lines[len(lines)-1] != "end result" {
		return bad()
	}
	header := strings.Fields(lines[0])
	if len(header) < 3 || header[0] != "result" || header[1] != "v4" ||
		(header[2] != "ok" && header[2] != "err") {
		return bad()
	}
	isError := header[2] == "err"
	root := map[string]any{}
	seen := map[string]bool{}
	var noteFacts canonicalResultV4NoteFacts
	var warningRows []any
	put := func(path string, value any) error {
		parts, err := decodeJSONPointer(path)
		if err != nil {
			return err
		}
		if seen[path] {
			return fmt.Errorf("duplicate path %s", path)
		}
		seen[path] = true
		var set func(any, []string) (any, error)
		set = func(node any, parts []string) (any, error) {
			if len(parts) == 0 {
				return value, nil
			}
			if node == nil {
				node = map[string]any{}
			}
			n, ok := node.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("invalid pointer parent")
			}
			child, err := set(n[parts[0]], parts[1:])
			if err != nil {
				return nil, err
			}
			n[parts[0]] = child
			return n, nil
		}
		_, err = set(root, parts)
		return err
	}
	putJSON := func(path string, raw []byte) error {
		value, err := decodeResultJSON(raw)
		if err != nil {
			return err
		}
		return put(path, value)
	}
	for _, token := range header[3:] {
		key, value, ok := strings.Cut(token, "=")
		if !ok || key == "" || value == "" {
			return bad()
		}
		switch key {
		case "op":
			if err := put("/operation_id", value); err != nil {
				return nil, false, err
			}
		case "state":
			if err := put("/operation_state", value); err != nil {
				return nil, false, err
			}
			noteFacts.headerState = value
		case "outcome":
			if err := put("/outcome", value); err != nil {
				return nil, false, err
			}
		case "phase":
			if err := put("/phase", value); err != nil {
				return nil, false, err
			}
			noteFacts.headerPhase = value
		default:
			return bad()
		}
	}
	observationID := ""
	previousBlank := false
	seenNote := false
	lastNoteRank := 0
	var parsedNotes []resultV4ParsedNote
	for index := 1; index < len(lines)-1; index++ {
		line := lines[index]
		if seenNote || strings.HasPrefix(line, "note ") {
			// The note tail is a hard boundary: once the first note line
			// starts, every remaining body line must be a valid note line.
			if !strings.HasPrefix(line, "note ") {
				return nil, false, fmt.Errorf("non-note line after note tail")
			}
			if strings.HasSuffix(line, " ") || strings.ContainsAny(line, "\t\r") {
				return nil, false, fmt.Errorf("non-canonical whitespace")
			}
			note, rank, err := decodeResultV4NoteLine(line)
			if err != nil {
				return nil, false, err
			}
			if len(parsedNotes) >= 3 {
				return nil, false, fmt.Errorf("more than three result v4 notes")
			}
			if rank <= lastNoteRank {
				return nil, false, fmt.Errorf("result v4 notes are duplicated or out of order")
			}
			lastNoteRank = rank
			parsedNotes = append(parsedNotes, note)
			seenNote = true
			previousBlank = false
			continue
		}
		if line == "" {
			if previousBlank {
				return nil, false, fmt.Errorf("repeated blank line")
			}
			previousBlank = true
			continue
		}
		previousBlank = false
		if strings.HasSuffix(line, " ") || strings.ContainsAny(line, "\t\r") {
			return nil, false, fmt.Errorf("non-canonical whitespace")
		}
		if strings.HasPrefix(line, "json v1 path=") {
			d := json.NewDecoder(strings.NewReader(strings.TrimPrefix(line, "json v1 path=")))
			var path string
			if d.Decode(&path) != nil || !strings.HasPrefix(path, "/") {
				return bad()
			}
			rest := strings.TrimPrefix(line, "json v1 path=")[d.InputOffset():]
			value, ok := strings.CutPrefix(rest, " value=")
			if !ok || value == "" {
				return bad()
			}
			if err := putJSON(path, []byte(value)); err != nil {
				return nil, false, err
			}
			if path == "/image/error" {
				noteFacts.hasImageError = true
			}
			continue
		}
		if isResultV4BlockStart(line) {
			end, err := decodeResultV4Block(line, lines[index+1:], root, put)
			if err != nil {
				return nil, false, err
			}
			index += end
			continue
		}
		switch {
		case strings.HasPrefix(line, "obs "):
			if err := decodeResultV4ObservationLine(line, root); err != nil {
				return nil, false, err
			}
			observationID = resultObservationIDFromMap(root)
		case line == "obs.image":
			if err := put("/observation/image", map[string]any{}); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "obs.image "):
			image, err := decodeResultV4ImageLine(strings.TrimPrefix(line, "obs.image "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/observation/image", image); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "obs.image.error "):
			errorValue, err := decodeResultV4ErrorLine(strings.TrimPrefix(line, "obs.image.error "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/observation/image/error", errorValue); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "obs.error "):
			errorValue, err := decodeResultV4ErrorLine(strings.TrimPrefix(line, "obs.error "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/observation/error", errorValue); err != nil {
				return nil, false, err
			}
		case line == "image":
			if err := put("/image", map[string]any{}); err != nil {
				return nil, false, err
			}
			noteFacts.hasCanonicalImage = true
		case strings.HasPrefix(line, "image "):
			image, err := decodeResultV4ImageLine(strings.TrimPrefix(line, "image "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/image", image); err != nil {
				return nil, false, err
			}
			if width, widthOK := image["width"].(int); widthOK && width > 0 {
				if height, heightOK := image["height"].(int); heightOK && height > 0 {
					noteFacts.hasImageSize = true
				}
			}
			if _, present := image["crop"]; present {
				noteFacts.hasImageCrop = true
			}
			noteFacts.hasCanonicalImage = true
		case strings.HasPrefix(line, "image.error "):
			errorValue, err := decodeResultV4ErrorLine(strings.TrimPrefix(line, "image.error "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/image/error", errorValue); err != nil {
				return nil, false, err
			}
			noteFacts.hasImageError = true
		case strings.HasPrefix(line, "notify.error.details="):
			if err := putJSON("/notification/error/details", []byte(strings.TrimPrefix(line, "notify.error.details="))); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "obs.image.error.details="):
			if err := putJSON("/observation/image/error/details", []byte(strings.TrimPrefix(line, "obs.image.error.details="))); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "obs.error.details="):
			if err := putJSON("/observation/error/details", []byte(strings.TrimPrefix(line, "obs.error.details="))); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "image.error.details="):
			if err := putJSON("/image/error/details", []byte(strings.TrimPrefix(line, "image.error.details="))); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "cleanup.error.details="):
			if err := putJSON("/cleanup/error/details", []byte(strings.TrimPrefix(line, "cleanup.error.details="))); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "notify.error "):
			errorValue, err := decodeResultV4ErrorLine(strings.TrimPrefix(line, "notify.error "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/notification/error", errorValue); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "cleanup.error "):
			errorValue, err := decodeResultV4ErrorLine(strings.TrimPrefix(line, "cleanup.error "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/cleanup/error", errorValue); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "error "):
			errorValue, err := decodeResultV4ErrorLine(strings.TrimPrefix(line, "error "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/error", errorValue); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "error.details="):
			if err := putJSON("/error/details", []byte(strings.TrimPrefix(line, "error.details="))); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "notify "):
			if err := decodeResultV4NotifyLine(line, put); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "session "):
			if err := decodeResultV4SessionLine(line, put); err != nil {
				return nil, false, err
			}
		case line == "session=null":
			if err := put("/session", nil); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "app "):
			if err := decodeResultV4AppLine(line, put); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "wait "):
			if err := decodeResultV4WaitLine(line, put); err != nil {
				return nil, false, err
			}
			trigger := resultV4LineFieldValue(line, "wait ", "trigger")
			condition := resultV4LineFieldValue(line, "wait ", "condition")
			noteFacts.waitTimeout = trigger == "timeout"
			noteFacts.waitCondition = condition
		case strings.HasPrefix(line, "watch "):
			if err := decodeResultV4WatchLine(line, put); err != nil {
				return nil, false, err
			}
			noteFacts.hasWatchLine = true
		case strings.HasPrefix(line, "act_watch.error "):
			errorValue, err := decodeResultV4ErrorLine(strings.TrimPrefix(line, "act_watch.error "))
			if err != nil {
				return nil, false, err
			}
			if err := put("/act_watch/error", errorValue); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "act_watch "):
			if err := decodeResultV4ActWatchLine(line, put); err != nil {
				return nil, false, err
			}
			if resultV4LineFieldValue(line, "act_watch ", "status") == protocol.ActWatchComplete {
				noteFacts.actWatchComplete = true
			}
		case strings.HasPrefix(line, "diagnosis "):
			if err := decodeResultV4DiagnosisLine(line, put); err != nil {
				return nil, false, err
			}
			body, next, err := diagnosistext.Body(lines, index+1)
			if err != nil {
				return nil, false, err
			}
			for k, b := range body {
				if err := putJSON("/diagnosis/"+k, b); err != nil {
					return nil, false, err
				}
			}
			index = next - 1
		case strings.HasPrefix(line, "cleanup "):
			if err := decodeResultV4CleanupLine(line, put); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "recovery "):
			if err := decodeResultV4RecoveryLine(line, put); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "effect="):
			if err := put("/effect", map[string]any{"state": strings.TrimPrefix(line, "effect=")}); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "text_input "):
			fields, err := decodeResultV4SimpleFields(strings.TrimPrefix(line, "text_input "))
			if err != nil || len(fields) != 2 || fields["write"] == "" || fields["submit"] == "" {
				return nil, false, fmt.Errorf("invalid text_input line")
			}
			input := map[string]any{"write": fields["write"], "submit": fields["submit"]}
			if err := put("/text_input", input); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "auto_recovery "):
			if err := decodeResultV4AutoRecoveryLine(line, put); err != nil {
				return nil, false, err
			}
		case strings.HasPrefix(line, "warning "):
			parts := strings.Split(strings.TrimPrefix(line, "warning "), " ")
			if len(parts) == 0 || !strings.HasPrefix(parts[0], "code=") {
				return bad()
			}
			w := protocol.WarningView{Code: strings.TrimPrefix(parts[0], "code=")}
			lastRank := 0
			ranks := map[string]int{"code": 1, "stage": 2, "reason": 3, "expected_len": 4, "actual_len": 5, "refs": 6}
			for _, part := range parts[1:] {
				key, value, found := strings.Cut(part, "=")
				if !found || ranks[key] <= lastRank {
					return bad()
				}
				lastRank = ranks[key]
				switch key {
				case "stage":
					w.Stage = value
				case "reason":
					w.Reason = value
				case "expected_len":
					parsed, err := strconv.Atoi(value)
					if err != nil || parsed < 0 || (len(value) > 1 && value[0] == '0') {
						return bad()
					}
					w.ExpectedLen = &parsed
				case "actual_len":
					parsed, err := strconv.Atoi(value)
					if err != nil || parsed < 0 || (len(value) > 1 && value[0] == '0') {
						return bad()
					}
					w.ActualLen = &parsed
				case "refs":
					w.Refs = strings.Split(value, ",")
				default:
					return bad()
				}
			}
			if !protocol.ValidWarnings([]protocol.WarningView{w}) {
				return bad()
			}
			switch w.Code {
			case "text_enter_newline":
				noteFacts.textEnterNewline = true
			case "text_readback_mismatch":
				if w.Reason == "suspected_decorated_prefix" {
					noteFacts.textPrefix = true
				} else {
					noteFacts.textReadback = true
				}
			case "text_readback_unavailable":
				noteFacts.textReadback = true
			case "text_focus_conflict":
				noteFacts.textFocusConflict = true
			case "action_assumed":
				noteFacts.actionAssumed = true
			case "ambiguous_point", "overlapped_point", "overlapped_trajectory":
				noteFacts.touchWarning = true
			}
			rows := warningRows
			if len(rows) >= protocol.MaxWarnings || (len(rows) == protocol.MaxWarnings-1 && w.Code != protocol.WarningActionCompletionUnknown) {
				return bad()
			}
			row := map[string]any{"code": w.Code}
			if w.Stage != "" {
				row["stage"] = w.Stage
			}
			if w.Reason != "" {
				row["reason"] = w.Reason
			}
			if w.ExpectedLen != nil {
				row["expected_len"] = *w.ExpectedLen
			}
			if w.ActualLen != nil {
				row["actual_len"] = *w.ActualLen
			}
			if len(w.Refs) > 0 {
				refs := make([]any, len(w.Refs))
				for i, ref := range w.Refs {
					refs[i] = ref
				}
				row["refs"] = refs
			}
			for _, old := range rows {
				if old.(map[string]any)["code"] == w.Code {
					return bad()
				}
			}
			warningRows = append(rows, row)
			if len(rows) == 0 {
				if err := put("/warnings", warningRows); err != nil {
					return nil, false, err
				}
			} else {
				root["warnings"] = warningRows
			}
		default:
			key, value, ok := strings.Cut(line, "=")
			if !ok || key == "" || value == "" {
				return bad()
			}
			switch key {
			case "target_reference", "request_closed", "blocking_operation_id", "can_start",
				"blocking_code", "start_operation_id", "observation_state", "input_state":
				if err := decodeResultV4ScalarField("/"+key, key, value, put); err != nil {
					return nil, false, err
				}
			default:
				return bad()
			}
		}
	}
	// The note tail is a closed oracle: only canonical-line facts may derive
	// expected notes, and the parsed tail must match them exactly.
	expectedNotes := expectedCanonicalResultV4Notes(noteFacts)
	if len(parsedNotes) != len(expectedNotes) {
		return nil, false, fmt.Errorf("result v4 note count mismatch: got %d, want %d", len(parsedNotes), len(expectedNotes))
	}
	for index := range expectedNotes {
		if parsedNotes[index] != expectedNotes[index] {
			return nil, false, fmt.Errorf("result v4 note mismatch at %d: got %s %q, want %s %q",
				index, parsedNotes[index].kind, parsedNotes[index].text,
				expectedNotes[index].kind, expectedNotes[index].text)
		}
	}
	// Apply the documented default that an emitted obs line implies status
	// complete when the status token was omitted.
	if observation, ok := root["observation"].(map[string]any); ok {
		if _, present := observation["status"]; !present {
			observation["status"] = "complete"
		}
	}
	_ = observationID
	return root, isError, nil
}

func resultObservationIDFromMap(root map[string]any) string {
	observation, _ := root["observation"].(map[string]any)
	id, _ := observation["id"].(string)
	return id
}

func isResultV4BlockStart(line string) bool {
	for _, prefix := range []string{
		"tree v8 ", "inspect v5 ", "shell v2 ", "shell v1 ",
		"timeline v2 ", "app_items v1 ", "app_tasks v1 ",
	} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// decodeResultV4Block parses one block and inserts its facts. It returns the
// number of following lines consumed.
func decodeResultV4Block(line string, rest []string, root map[string]any, put func(string, any) error) (int, error) {
	kind := strings.Fields(line)[0]
	end := "end " + kind
	consumed := 0
	for consumed < len(rest) && rest[consumed] != end {
		consumed++
	}
	if consumed >= len(rest) {
		return 0, fmt.Errorf("unterminated %s block", kind)
	}
	block := strings.Join(append([]string{line}, rest[:consumed+1]...), "\n") + "\n"
	switch kind {
	case "tree":
		observation, _ := root["observation"].(map[string]any)
		id, _ := observation["id"].(string)
		if id == "" {
			return 0, fmt.Errorf("tree block has no observation id")
		}
		var value any
		var err error
		switch {
		case line == "tree v8 full":
			value, err = parseFullTreeTextValue(block, id)
		case strings.HasPrefix(line, "tree v8 delta "):
			value, err = parseDeltaTextValue(block, id)
		default:
			return 0, fmt.Errorf("unknown tree block")
		}
		if err != nil {
			return 0, err
		}
		raw, err := protocol.JSON(value)
		if err != nil {
			return 0, err
		}
		if err := put("/observation/tree", mustDecodeJSONValue(raw)); err != nil {
			return 0, err
		}
	case "inspect":
		value, err := parseInspectionTextValue(block)
		if err != nil {
			return 0, err
		}
		raw, err := protocol.JSON(value)
		if err != nil {
			return 0, err
		}
		object, _ := decodeResultJSON(raw)
		fields := object.(map[string]any)
		// inspection.origin is omitted by result v4. Restore presence with an
		// empty value so protocol.Decode can still admit discovery examples.
		fields["origin"] = ""
		for key, fieldValue := range fields {
			if err := put("/inspection/"+key, fieldValue); err != nil {
				return 0, err
			}
		}
	case "shell":
		headerFields, header, order, err := parseHeaderFieldsValue(line)
		if err != nil {
			return 0, err
		}
		_ = headerFields
		if !reflect.DeepEqual(order, []string{"termination", "exit_code", "truncated", "output_bytes"}) {
			return 0, fmt.Errorf("shell header fields are invalid")
		}
		for _, key := range []string{"termination", "exit_code", "truncated"} {
			raw := header[key]
			if key == "termination" {
				raw = quoteResult(raw)
			}
			if err := putJSONValue("/shell/"+key, raw, put); err != nil {
				return 0, err
			}
		}
		output := ""
		chunks := 0
		for _, row := range rest[:consumed] {
			if s, ok := strings.CutPrefix(row, "output "); ok {
				var value string
				if json.Unmarshal([]byte(s), &value) != nil {
					return 0, fmt.Errorf("bad shell output")
				}
				output += value
				chunks++
			} else if s, ok := strings.CutPrefix(row, "output_error "); ok {
				if err := putJSONValue("/shell/output_error", s, put); err != nil {
					return 0, err
				}
			} else if path, raw, ok := parseResultV4FallbackRow(row); ok {
				if err := putJSONValue(path, string(raw), put); err != nil {
					return 0, err
				}
			} else {
				return 0, fmt.Errorf("bad shell row")
			}
		}
		if header["output_bytes"] == "null" {
			if chunks != 0 {
				return 0, fmt.Errorf("null shell output carried bytes")
			}
			if err := put("/shell/output", nil); err != nil {
				return 0, err
			}
		} else {
			size, err := strconv.Atoi(header["output_bytes"])
			if err != nil || size != len(output) || chunks == 0 {
				return 0, fmt.Errorf("bad shell output size")
			}
			if err := put("/shell/output", output); err != nil {
				return 0, err
			}
		}
	case "timeline":
		_, header, order, err := parseHeaderFieldsValue(line)
		if err != nil {
			return 0, err
		}
		if !reflect.DeepEqual(order, []string{"events"}) {
			return 0, fmt.Errorf("timeline header fields are invalid")
		}
		items := []any{}
		for _, row := range rest[:consumed] {
			s, ok := strings.CutPrefix(row, "event ")
			if !ok {
				return 0, fmt.Errorf("bad timeline row")
			}
			value, err := decodeResultJSON([]byte(s))
			if err != nil {
				return 0, err
			}
			items = append(items, value)
		}
		count, err := strconv.Atoi(header["events"])
		if err != nil || count != len(items) {
			return 0, fmt.Errorf("bad timeline count")
		}
		if err := put("/diagnosis/timeline", items); err != nil {
			return 0, err
		}
	case "app_items":
		if err := decodeResultV4AppItemsBlock(line, rest[:consumed], put); err != nil {
			return 0, err
		}
	case "app_tasks":
		if err := decodeResultV4AppTasksBlock(line, rest[:consumed], put); err != nil {
			return 0, err
		}
	}
	return consumed + 1, nil
}

func mustDecodeJSONValue(raw []byte) any {
	value, _ := decodeResultJSON(raw)
	return value
}

func putJSONValue(path, raw string, put func(string, any) error) error {
	value, err := decodeResultJSON([]byte(raw))
	if err != nil {
		return err
	}
	return put(path, value)
}

// parseResultV4FallbackRow decodes one json v1 row nested inside a block.
func parseResultV4FallbackRow(row string) (string, []byte, bool) {
	rest, ok := strings.CutPrefix(row, "json v1 path=")
	if !ok {
		return "", nil, false
	}
	decoder := json.NewDecoder(strings.NewReader(rest))
	var path string
	if decoder.Decode(&path) != nil || !strings.HasPrefix(path, "/") {
		return "", nil, false
	}
	tail := rest[decoder.InputOffset():]
	value, ok := strings.CutPrefix(tail, " value=")
	if !ok || value == "" {
		return "", nil, false
	}
	return path, []byte(value), true
}

func decodeResultV4AppItemsBlock(line string, rows []string, put func(string, any) error) error {
	fields, err := decodeResultV4SimpleFields(strings.TrimPrefix(line, "app_items v1 "))
	if err != nil {
		return err
	}
	kind := fields["kind"]
	count, err := strconv.Atoi(fields["count"])
	if err != nil {
		return err
	}
	items := make([]any, 0, count)
	for _, row := range rows {
		if strings.HasPrefix(row, "json v1 path=") {
			return fmt.Errorf("app_items nested fallback is not supported by the oracle")
		}
		if kind == "find" {
			first := strings.IndexByte(row, ' ')
			if first <= 0 {
				return fmt.Errorf("bad app_items find row")
			}
			pkg := row[:first]
			var name string
			if json.Unmarshal([]byte(row[first+1:]), &name) != nil {
				return fmt.Errorf("bad app_items name")
			}
			items = append(items, map[string]any{"name": name, "package": pkg})
			continue
		}
		parts := strings.Fields(row)
		if len(parts) < 3 || !strings.HasPrefix(parts[0], "#") {
			return fmt.Errorf("bad app_items list row")
		}
		taskID, err := strconv.Atoi(strings.TrimPrefix(parts[0], "#"))
		if err != nil {
			return err
		}
		item := map[string]any{"task_id": taskID, "package": parts[1], "ownership": parts[2]}
		if len(parts) == 4 {
			origin, err := strconv.Atoi(strings.TrimPrefix(parts[3], "origin_display="))
			if err != nil {
				return err
			}
			item["origin_display"] = origin
		}
		items = append(items, item)
	}
	if len(items) != count {
		return fmt.Errorf("app_items count mismatch")
	}
	return put("/app/items", items)
}

func decodeResultV4AppTasksBlock(line string, rows []string, put func(string, any) error) error {
	fields, err := decodeResultV4SimpleFields(strings.TrimPrefix(line, "app_tasks v1 "))
	if err != nil {
		return err
	}
	count, err := strconv.Atoi(fields["count"])
	if err != nil {
		return err
	}
	tasks := make([]any, 0, count)
	for _, row := range rows {
		if !strings.HasPrefix(row, "#") {
			return fmt.Errorf("bad app_tasks row")
		}
		rest := strings.TrimPrefix(row, "#")
		first := strings.IndexByte(rest, ' ')
		if first <= 0 {
			return fmt.Errorf("bad app_tasks row")
		}
		taskID, err := strconv.Atoi(rest[:first])
		if err != nil {
			return err
		}
		rest = rest[first+1:]
		task := map[string]any{"task_id": taskID}
		outcome := rest
		if index := strings.Index(rest, " recents_cleaned="); index >= 0 {
			outcome = rest[:index]
			value := rest[index+len(" recents_cleaned="):]
			if next := strings.IndexByte(value, ' '); next >= 0 {
				value = value[:next]
			}
			switch value {
			case "true":
				task["recents_cleaned"] = true
			case "false":
				task["recents_cleaned"] = false
			case "null":
				task["recents_cleaned"] = nil
			default:
				return fmt.Errorf("bad recents_cleaned")
			}
		}
		task["outcome"] = outcome
		if index := strings.Index(rest, " error="); index >= 0 {
			tail := rest[index+len(" error="):]
			codeEnd := strings.IndexByte(tail, ' ')
			if codeEnd <= 0 {
				return fmt.Errorf("bad app_tasks error")
			}
			code := tail[:codeEnd]
			tail = tail[codeEnd+1:]
			detailsAt := strings.Index(tail, " details=")
			messagePart := tail
			var details any
			if detailsAt >= 0 {
				messagePart = tail[:detailsAt]
				details, err = decodeResultJSON([]byte(tail[detailsAt+len(" details="):]))
				if err != nil {
					return err
				}
			}
			var message string
			if json.Unmarshal([]byte(messagePart), &message) != nil {
				return fmt.Errorf("bad app_tasks message")
			}
			errorValue := map[string]any{"code": code, "message": message}
			if details != nil {
				errorValue["details"] = details
			}
			task["error"] = errorValue
			task["outcome"] = strings.TrimSuffix(outcome, " error")
		}
		tasks = append(tasks, task)
	}
	if len(tasks) != count {
		return fmt.Errorf("app_tasks count mismatch")
	}
	return put("/app/tasks", tasks)
}

func decodeResultV4ImageLine(body string) (map[string]any, error) {
	image := map[string]any{}
	screen := map[string]any{}
	for _, part := range strings.Fields(body) {
		switch {
		case part == "read_only":
			image["read_only"] = true
		case strings.HasPrefix(part, "media="):
			image["media_type"] = strings.TrimPrefix(part, "media=")
		case strings.HasPrefix(part, "screen="):
			value := strings.TrimPrefix(part, "screen=")
			at := strings.IndexByte(value, '@')
			size := value
			if at >= 0 {
				size = value[:at]
				display, err := strconv.Atoi(value[at+1:])
				if err != nil {
					return nil, err
				}
				screen["display_id"] = display
			}
			width, height, err := parseSizeToken(size)
			if err != nil {
				return nil, err
			}
			screen["width"] = width
			screen["height"] = height
			screen["rotation"] = 0
		case strings.HasPrefix(part, "rot="):
			rotation, err := strconv.Atoi(strings.TrimPrefix(part, "rot="))
			if err != nil {
				return nil, err
			}
			screen["rotation"] = rotation
		case strings.HasPrefix(part, "crop="):
			v, err := decodeResultJSON([]byte(strings.TrimPrefix(part, "crop=")))
			if err != nil {
				return nil, err
			}
			coords, ok := v.([]any)
			if !ok || len(coords) != 4 {
				return nil, fmt.Errorf("invalid crop")
			}
			image["crop"] = coords
		case strings.HasPrefix(part, "at="):
			image["captured_at"] = strings.TrimPrefix(part, "at=")
		case strings.Contains(part, "x"):
			width, height, err := parseSizeToken(part)
			if err != nil {
				return nil, err
			}
			image["width"] = width
			image["height"] = height
		default:
			return nil, fmt.Errorf("unknown image part %q", part)
		}
	}
	if len(screen) > 0 {
		image["screen"] = screen
	}
	return image, nil
}

func parseSizeToken(token string) (int, int, error) {
	index := strings.IndexByte(token, 'x')
	if index <= 0 {
		return 0, 0, fmt.Errorf("bad size token")
	}
	width, err := strconv.Atoi(token[:index])
	if err != nil {
		return 0, 0, err
	}
	height, err := strconv.Atoi(token[index+1:])
	if err != nil {
		return 0, 0, err
	}
	return width, height, nil
}

func decodeResultV4ErrorLine(body string) (map[string]any, error) {
	index := strings.IndexByte(body, ' ')
	if index <= 0 {
		return nil, fmt.Errorf("bad error line")
	}
	code := body[:index]
	messagePart := body[index+1:]
	var details any
	if detailsAt := strings.Index(messagePart, " details="); detailsAt >= 0 {
		var err error
		details, err = decodeResultJSON([]byte(messagePart[detailsAt+len(" details="):]))
		if err != nil {
			return nil, err
		}
		messagePart = messagePart[:detailsAt]
	}
	var message string
	if json.Unmarshal([]byte(messagePart), &message) != nil {
		return nil, fmt.Errorf("bad error message")
	}
	errorValue := map[string]any{"code": code, "message": message}
	if details != nil {
		errorValue["details"] = details
	}
	return errorValue, nil
}

func decodeResultV4SimpleFields(body string) (map[string]string, error) {
	fields := map[string]string{}
	for _, part := range strings.Fields(body) {
		key, value, ok := strings.Cut(part, "=")
		if !ok || key == "" || value == "" {
			return nil, fmt.Errorf("bad field %q", part)
		}
		fields[key] = value
	}
	return fields, nil
}

func decodeResultV4ScalarField(path, key, value string, put func(string, any) error) error {
	switch key {
	case "request_closed", "can_start":
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return err
		}
		return put(path, parsed)
	default:
		return put(path, value)
	}
}

// decodeResultV4AutoRecoveryLine parses the fixed zero-dispatch recovery line.
// strategy and attempts are mandatory; each ref is optional for a
// coordinate-only request and every column keeps its documented order.
func decodeResultV4AutoRecoveryLine(line string, put func(string, any) error) error {
	body := strings.TrimPrefix(line, "auto_recovery ")
	if body == "" || strings.HasPrefix(body, " ") || strings.HasSuffix(body, " ") {
		return fmt.Errorf("bad auto_recovery line")
	}
	order := map[string]int{"strategy": 0, "original_ref": 1, "recovered_ref": 2, "attempts": 3}
	last := -1
	fields := map[string]any{}
	for _, part := range strings.Fields(body) {
		key, value, ok := strings.Cut(part, "=")
		rank, known := order[key]
		if !ok || !known || rank <= last || value == "" {
			return fmt.Errorf("bad auto_recovery field %q", part)
		}
		last = rank
		if key == "attempts" {
			number, err := strconv.Atoi(value)
			if err != nil || number < 1 {
				return fmt.Errorf("bad auto_recovery attempts")
			}
			fields[key] = number
			continue
		}
		fields[key] = value
	}
	if _, present := fields["strategy"]; !present {
		return fmt.Errorf("auto_recovery strategy is missing")
	}
	if _, present := fields["attempts"]; !present {
		return fmt.Errorf("auto_recovery attempts is missing")
	}
	return put("/auto_recovery", fields)
}

func decodeResultV4NotifyLine(line string, put func(string, any) error) error {
	fields, err := decodeResultV4SimpleFields(strings.TrimPrefix(line, "notify "))
	if err != nil {
		return err
	}
	if value, ok := fields["id"]; ok {
		if err := put("/message_id", value); err != nil {
			return err
		}
	}
	if value, ok := fields["saved"]; ok {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return err
		}
		if err := put("/saved", parsed); err != nil {
			return err
		}
	}
	if value, ok := fields["state"]; ok {
		if err := put("/notification", map[string]any{"state": value}); err != nil {
			return err
		}
	}
	return nil
}

func decodeResultV4SessionLine(line string, put func(string, any) error) error {
	fields := strings.Fields(strings.TrimPrefix(line, "session "))
	if len(fields) == 0 {
		return fmt.Errorf("empty session")
	}
	session := map[string]any{"state": fields[0]}
	for _, part := range fields[1:] {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("bad session field")
		}
		switch key {
		case "mode":
			session["mode"] = value
		case "origin":
			session["origin"] = value
		case "started":
			session["started_at"] = value
		case "expires":
			session["expires_at"] = value
		case "ended":
			session["ended_at"] = value
		case "reason":
			session["reason"] = value
		default:
			return fmt.Errorf("unknown session field %q", key)
		}
	}
	return put("/session", session)
}

func decodeResultV4ObservationLine(line string, root map[string]any) error {
	body := strings.TrimPrefix(line, "obs ")
	if body == "" {
		return fmt.Errorf("bare obs line")
	}
	observation := map[string]any{}
	for index, part := range strings.Fields(body) {
		if !strings.Contains(part, "=") {
			if index != 0 {
				return fmt.Errorf("misplaced observation id")
			}
			observation["id"] = part
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		switch key {
		case "status":
			observation["status"] = value
		case "fg":
			foreground, err := decodeResultV4ForegroundToken(value)
			if err != nil {
				return err
			}
			observation["foreground"] = foreground
		case "at":
			observation["captured_at"] = value
		case "tree_change", "visual_change":
			observation[key] = value
		case "quality":
			quality, err := decodeResultV4QualityToken(value)
			if err != nil {
				return err
			}
			observation["quality"] = quality
		case "screen":
			scr := map[string]any{}
			screenValue := value
			if at := strings.IndexByte(screenValue, '@'); at >= 0 {
				display, err := strconv.Atoi(screenValue[at+1:])
				if err != nil {
					return err
				}
				scr["display_id"] = display
				screenValue = screenValue[:at]
			}
			width, height, err := parseSizeToken(screenValue)
			if err != nil {
				return err
			}
			scr["width"] = width
			scr["height"] = height
			scr["rotation"] = 0
			observation["screen"] = scr
		case "rot":
			rotation, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			scr, _ := observation["screen"].(map[string]any)
			if scr == nil {
				scr = map[string]any{}
				observation["screen"] = scr
			}
			scr["rotation"] = rotation
		case "missing":
			observation["missing"] = strings.Split(value, ",")
		default:
			return fmt.Errorf("unknown obs field %q", key)
		}
	}
	if existing, ok := root["observation"].(map[string]any); ok {
		for key, value := range observation {
			existing[key] = value
		}
		if _, present := existing["status"]; !present {
			existing["status"] = "complete"
		}
		return nil
	}
	if _, present := observation["status"]; !present {
		observation["status"] = "complete"
	}
	root["observation"] = observation
	return nil
}

func decodeResultV4ForegroundToken(token string) (map[string]any, error) {
	foreground := map[string]any{}
	switch {
	case token == "present":
		foreground["state"] = "present"
	case token == "none":
		foreground["state"] = "none"
	case strings.HasPrefix(token, "unknown(") && strings.HasSuffix(token, ")"):
		foreground["state"] = "unknown"
		foreground["reason"] = token[len("unknown(") : len(token)-1]
	case token == "unknown":
		foreground["state"] = "unknown"
	default:
		foreground["state"] = "present"
		if hash := strings.IndexByte(token, '#'); hash == 0 {
			taskID, err := strconv.Atoi(token[1:])
			if err != nil {
				return nil, err
			}
			foreground["task_id"] = taskID
		} else if hash > 0 {
			taskID, err := strconv.Atoi(token[hash+1:])
			if err != nil {
				return nil, err
			}
			foreground["package"] = token[:hash]
			foreground["task_id"] = taskID
		} else {
			foreground["package"] = token
		}
	}
	return foreground, nil
}

func decodeResultV4QualityToken(token string) (map[string]any, error) {
	quality := map[string]any{}
	if open := strings.IndexByte(token, '('); open >= 0 && strings.HasSuffix(token, ")") {
		quality["state"] = token[:open]
		quality["stop_reason"] = token[open+1 : len(token)-1]
		return quality, nil
	}
	quality["state"] = token
	return quality, nil
}

func decodeResultV4AppLine(line string, put func(string, any) error) error {
	fields := strings.Fields(strings.TrimPrefix(line, "app "))
	if len(fields) == 0 {
		return fmt.Errorf("empty app line")
	}
	app := map[string]any{"kind": fields[0]}
	for _, part := range fields[1:] {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("bad app field")
		}
		switch key {
		case "pkg":
			app["package"] = value
		case "task":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			app["task_id"] = parsed
		case "user":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			app["android_user_id"] = parsed
		case "src_task":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			app["source_task_id"] = parsed
		case "src_display":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			app["source_display_id"] = parsed
		case "display":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			app["display_id"] = parsed
		case "ownership":
			app["ownership"] = value
		case "reused":
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			app["reused"] = parsed
		case "state_preserved", "restarted":
			if value == "null" {
				app[key] = nil
			} else {
				parsed, err := strconv.ParseBool(value)
				if err != nil {
					return err
				}
				app[key] = parsed
			}
		case "fg_restore":
			app["foreground_restore"] = value
		case "complete":
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			app["complete"] = parsed
		case "target_tasks":
			parsed, err := decodeResultJSON([]byte(value))
			if err != nil {
				return err
			}
			app["target_task_ids"] = parsed
		case "remaining_tasks":
			parsed, err := decodeResultJSON([]byte(value))
			if err != nil {
				return err
			}
			app["remaining_task_ids"] = parsed
		case "target_pids", "killed_pids", "remaining_pids":
			parsed, err := decodeResultJSON([]byte(value))
			if err != nil {
				return err
			}
			app[key] = parsed
		case "package_state":
			app["package_state"] = value
		case "total":
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			app["total"] = parsed
		case "truncated":
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			app["truncated"] = parsed
		case "fg":
			foreground, err := decodeResultV4ForegroundToken(value)
			if err != nil {
				return err
			}
			app["foreground"] = foreground
		case "at":
			app["captured_at"] = value
		default:
			return fmt.Errorf("unknown app field %q", key)
		}
	}
	return put("/app", app)
}

func decodeResultV4WaitLine(line string, put func(string, any) error) error {
	fields := queryFields(strings.TrimPrefix(line, "wait "))
	wait := map[string]any{}
	for _, part := range fields {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("bad wait field")
		}
		switch key {
		case "trigger", "condition":
			wait[key] = value
		case "observation":
			wait["observation_id"] = value
		case "matches", "unknown":
			refs, err := parseQueryRefs(value)
			if err != nil {
				return err
			}
			wait[key] = refs
		case "elapsed_ms", "total", "target_total", "unknown_total":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return err
			}
			wait[key] = n
		case "truncated":
			if value != "true" {
				return fmt.Errorf("bad wait truncation")
			}
			wait[key] = true
		default:
			return fmt.Errorf("unexpected wait field %s", key)
		}
	}
	return put("/wait", wait)
}

// decodeResultV4ActWatchLine parses the act post-action burst line. status is
// mandatory; the timing, summary and (separate) error lines are optional by
// status.
func decodeResultV4ActWatchLine(line string, put func(string, any) error) error {
	fields := strings.Fields(strings.TrimPrefix(line, "act_watch "))
	watch := map[string]any{}
	summary := map[string]any{}
	for _, part := range fields {
		key, value, ok := strings.Cut(part, "=")
		if !ok || value == "" {
			return fmt.Errorf("bad act_watch field")
		}
		switch key {
		case "status":
			watch["status"] = value
		case "start_after":
			number, err := parseMillisecondsValue(value)
			if err != nil {
				return err
			}
			watch["capture_start_after_action_ms"] = number
		case "to_tree":
			number, err := parseMillisecondsValue(value)
			if err != nil {
				return err
			}
			watch["capture_to_observation_ms"] = number
		case "fps":
			fps, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return err
			}
			summary["fps"] = fps
		case "frames":
			capturedText, requestedText, found := strings.Cut(value, "/")
			if !found {
				return fmt.Errorf("bad act_watch frames")
			}
			captured, err := strconv.Atoi(capturedText)
			if err != nil {
				return err
			}
			requested, err := strconv.Atoi(requestedText)
			if err != nil {
				return err
			}
			summary["captured_frames"] = captured
			summary["requested_frames"] = requested
		case "dropped":
			dropped, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			summary["dropped_frames"] = dropped
		case "grid":
			colsText, rowsText, found := strings.Cut(value, "x")
			if !found {
				return fmt.Errorf("bad act_watch grid")
			}
			cols, err := strconv.Atoi(colsText)
			if err != nil {
				return err
			}
			rows, err := strconv.Atoi(rowsText)
			if err != nil {
				return err
			}
			summary["cols"] = cols
			summary["rows"] = rows
		case "elapsed":
			number, err := parseMillisecondsValue(value)
			if err != nil {
				return err
			}
			summary["elapsed_ms"] = number
		case "offsets":
			text := strings.TrimSuffix(value, "ms")
			offsets := make([]int64, 0)
			for _, entry := range strings.Split(text, ",") {
				number, err := strconv.ParseInt(entry, 10, 64)
				if err != nil {
					return err
				}
				offsets = append(offsets, number)
			}
			summary["frame_offsets_ms"] = offsets
		default:
			return fmt.Errorf("bad act_watch field %q", part)
		}
	}
	if _, present := watch["status"]; !present {
		return fmt.Errorf("act_watch status is required")
	}
	if len(summary) > 0 {
		watch["summary"] = summary
	}
	return put("/act_watch", watch)
}

// parseMillisecondsValue parses one non-negative "<n>ms" column.
func parseMillisecondsValue(value string) (int64, error) {
	text, ok := strings.CutSuffix(value, "ms")
	if !ok {
		return 0, fmt.Errorf("bad millisecond value %q", value)
	}
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || number < 0 {
		return 0, fmt.Errorf("bad millisecond value %q", value)
	}
	return number, nil
}

// decodeResultV4WatchLine reconstructs the burst summary from the closed line
// grammar. Every member is mandatory; the offsets list carries one trailing ms
// unit and is expanded into the structured integer array.
func decodeResultV4WatchLine(line string, put func(string, any) error) error {
	fields := strings.Fields(strings.TrimPrefix(line, "watch "))
	watch := map[string]any{}
	for _, part := range fields {
		key, value, ok := strings.Cut(part, "=")
		if !ok || value == "" {
			return fmt.Errorf("bad watch field")
		}
		switch key {
		case "fps":
			fps, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return err
			}
			watch["fps"] = fps
		case "frames":
			capturedText, requestedText, found := strings.Cut(value, "/")
			if !found {
				return fmt.Errorf("bad watch frames")
			}
			captured, err := strconv.Atoi(capturedText)
			if err != nil {
				return err
			}
			requested, err := strconv.Atoi(requestedText)
			if err != nil {
				return err
			}
			watch["captured_frames"] = captured
			watch["requested_frames"] = requested
		case "dropped":
			dropped, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			watch["dropped_frames"] = dropped
		case "grid":
			colsText, rowsText, found := strings.Cut(value, "x")
			if !found {
				return fmt.Errorf("bad watch grid")
			}
			cols, err := strconv.Atoi(colsText)
			if err != nil {
				return err
			}
			rows, err := strconv.Atoi(rowsText)
			if err != nil {
				return err
			}
			watch["cols"] = cols
			watch["rows"] = rows
		case "elapsed":
			elapsed, err := strconv.ParseInt(strings.TrimSuffix(value, "ms"), 10, 64)
			if err != nil {
				return err
			}
			watch["elapsed_ms"] = elapsed
		case "offsets":
			joined, found := strings.CutSuffix(value, "ms")
			if !found {
				return fmt.Errorf("bad watch offsets")
			}
			parts := strings.Split(joined, ",")
			offsets := make([]int64, 0, len(parts))
			for _, part := range parts {
				offset, err := strconv.ParseInt(part, 10, 64)
				if err != nil {
					return err
				}
				offsets = append(offsets, offset)
			}
			watch["frame_offsets_ms"] = offsets
		default:
			return fmt.Errorf("bad watch field")
		}
	}
	for _, member := range []string{
		"fps", "requested_frames", "captured_frames", "dropped_frames",
		"cols", "rows", "elapsed_ms", "frame_offsets_ms",
	} {
		if _, present := watch[member]; !present {
			return fmt.Errorf("incomplete watch line")
		}
	}
	return put("/watch", watch)
}

func decodeResultV4DiagnosisLine(line string, put func(string, any) error) error {
	body := strings.TrimPrefix(line, "diagnosis ")
	diagnosis := map[string]any{}
	for len(body) > 0 {
		key, rest, ok := strings.Cut(body, "=")
		if !ok {
			return fmt.Errorf("bad diagnosis line")
		}
		key = strings.TrimSpace(key)
		switch key {
		case "summary":
			d := json.NewDecoder(strings.NewReader(rest))
			var summary string
			if err := d.Decode(&summary); err != nil {
				return err
			}
			diagnosis["summary"] = summary
			body = strings.TrimSpace(rest[d.InputOffset():])
		default:
			value, consumed := nextDiagnosisToken(rest)
			switch key {
			case "coverage":
				diagnosis["coverage"] = value
			case "truncated", "events_limited", "arithmetic_limited":
				parsed, err := strconv.ParseBool(value)
				if err != nil {
					return err
				}
				diagnosis[key] = parsed
			case "op":
				diagnosis["operation"] = value
			case "outcome":
				diagnosis["outcome"] = value
			default:
				return fmt.Errorf("unknown diagnosis field %q", key)
			}
			body = strings.TrimSpace(rest[consumed:])
		}
	}
	return put("/diagnosis", diagnosis)
}

func nextDiagnosisToken(value string) (string, int) {
	index := strings.IndexByte(value, ' ')
	if index < 0 {
		return value, len(value)
	}
	return value[:index], index
}

func decodeResultV4CleanupLine(line string, put func(string, any) error) error {
	fields := strings.Fields(strings.TrimPrefix(line, "cleanup "))
	if len(fields) == 0 {
		return fmt.Errorf("empty cleanup line")
	}
	cleanup := map[string]any{"state": fields[0]}
	for _, part := range fields[1:] {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("bad cleanup field")
		}
		switch key {
		case "exec":
			cleanup["execution"] = value
		case "tasks":
			cleanup["tasks"] = value
		case "recents":
			cleanup["recents"] = value
		case "display":
			cleanup["display"] = value
		default:
			return fmt.Errorf("unknown cleanup field %q", key)
		}
	}
	return put("/cleanup", cleanup)
}

// decodeResultV4RecoveryLine strictly decodes one canonical recovery line:
//
//	recovery <action>[ <tool>(<compact-json-args>)][ <json-quoted-message>]
//
// Segments are split using JSON decoding boundaries (never naive whitespace or
// parenthesis splitting). It verifies canonical key order, compact single-line
// JSON arguments, single ASCII space delimiters, and protocol.ValidRecovery.
func decodeResultV4RecoveryLine(line string, put func(string, any) error) error {
	rest, ok := strings.CutPrefix(line, "recovery ")
	if !ok || rest == "" {
		return fmt.Errorf("invalid recovery line")
	}
	var action string
	if sp := strings.IndexByte(rest, ' '); sp >= 0 {
		action = rest[:sp]
		rest = rest[sp+1:]
		if rest == "" {
			return fmt.Errorf("trailing space in recovery line")
		}
	} else {
		action = rest
		rest = ""
	}
	rec := protocol.Recovery{Action: action}

	decodeMessage := func(s string) (string, error) {
		if len(s) == 0 || s[0] != '"' {
			return "", fmt.Errorf("recovery message must be a JSON string")
		}
		dec := jsontext.NewDecoder(strings.NewReader(s))
		tok, err := dec.ReadToken()
		if err != nil || tok.Kind() != '"' {
			return "", fmt.Errorf("invalid recovery message JSON string: %w", err)
		}
		msg := tok.String()
		if _, err := dec.ReadToken(); err != io.EOF {
			return "", fmt.Errorf("trailing data after recovery message")
		}
		return msg, nil
	}

	if rest != "" {
		if rest[0] == '"' {
			msg, err := decodeMessage(rest)
			if err != nil {
				return err
			}
			rec.Message = msg
		} else {
			openIdx := strings.IndexByte(rest, '(')
			if openIdx <= 0 {
				return fmt.Errorf("invalid recovery call segment")
			}
			tool := rest[:openIdx]
			if !resultToken(tool) {
				return fmt.Errorf("invalid recovery call tool %q", tool)
			}
			afterOpen := rest[openIdx+1:]
			if len(afterOpen) == 0 || afterOpen[0] != '{' {
				return fmt.Errorf("recovery call arguments must start with '{'")
			}
			dec := jsontext.NewDecoder(strings.NewReader(afterOpen))
			rawArgs, err := dec.ReadValue()
			if err != nil {
				return fmt.Errorf("invalid recovery call arguments JSON: %w", err)
			}
			offset := int(dec.InputOffset())
			if offset <= 0 || offset >= len(afterOpen) || afterOpen[offset] != ')' {
				return fmt.Errorf("recovery call arguments must close with ')'")
			}
			args, err := protocol.DecodeRecoveryCallArgs(rawArgs)
			if err != nil {
				return fmt.Errorf("invalid recovery call arguments: %w", err)
			}
			canonicalArgs, err := protocol.MarshalRecoveryCallArgs(args)
			if err != nil || !bytes.Equal(rawArgs, canonicalArgs) {
				return fmt.Errorf("recovery call arguments are not canonical compact JSON: %s", rawArgs)
			}
			rec.Call = &protocol.RecoveryCall{Tool: tool, Arguments: args}
			tail := afterOpen[offset+1:]
			if tail != "" {
				if tail[0] != ' ' {
					return fmt.Errorf("expected single space before recovery message")
				}
				msg, err := decodeMessage(tail[1:])
				if err != nil {
					return err
				}
				rec.Message = msg
			}
		}
	}

	if !protocol.ValidRecovery(&rec) {
		return fmt.Errorf("invalid recovery object: %+v", rec)
	}
	encoded, err := jsonv2.Marshal(&rec)
	if err != nil {
		return err
	}
	decoded, err := decodeResultJSON(encoded)
	if err != nil {
		return err
	}
	return put("/recovery", decoded)
}

// ---------------------------------------------------------------- expected projection

// assertResultTextParity encodes result v4 and verifies the decoded projected
// facts equal the canonical result after the explicit omission table is
// applied. It is intentionally not a byte-for-byte round trip: result v4 is a
// model-facing projection, not a lossless carrier.
func assertResultTextParity(t *testing.T, raw []byte, isError bool) string {
	t.Helper()
	return assertResultTextProjection(t, raw, isError, "")
}

func assertResultTextProjection(t *testing.T, raw []byte, isError bool, requestRef string) string {
	t.Helper()
	text, err := encodeResultText(raw, isError, requestRef)
	if err != nil {
		t.Fatal(err)
	}
	decoded, flag, err := decodeResultText(t, text)
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, text)
	}
	if flag != isError {
		t.Fatalf("is_error decoded as %v, want %v\n%s", flag, isError, text)
	}
	want := expectedResultV4(t, raw, isError, requestRef)
	if !sameJSONValue(want, decoded) {
		wantJSON, _ := json.Marshal(want)
		gotJSON, _ := json.Marshal(decoded)
		t.Fatalf("projected facts mismatch\nwant=%s\ngot =%s\n%s", wantJSON, gotJSON, text)
	}
	again, err := encodeResultText(raw, isError, requestRef)
	if err != nil || text != again {
		t.Fatal("nondeterministic text")
	}
	return text
}

func sameJSONValue(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return sameResultJSON(left, right)
}

// expectedResultV4 applies the explicit omission table to a canonical result
// document. It is a test-only oracle and never calls the encoder.
func expectedResultV4(t *testing.T, raw []byte, isError bool, requestRef ...string) map[string]any {
	t.Helper()
	value, err := decodeResultJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	root, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("result is not an object: %s", raw)
	}
	if outcome, _ := root["outcome"].(string); !isError && outcome == "executed" {
		if state, _ := root["operation_state"].(string); state == "" {
			delete(root, "outcome")
		}
	}
	pruneResultV4Observation(root)
	pruneResultV4Session(root)
	pruneResultV4Image(root, "image")
	pruneResultV4Time(root, "captured_at")
	if inspection, ok := root["inspection"].(map[string]any); ok {
		// The inspect v5 block omits inspection.origin; the decoder restores
		// presence with an empty placeholder so protocol.Decode still admits
		// discovery examples.
		inspection["origin"] = ""
	}
	if app, ok := root["app"].(map[string]any); ok {
		pruneResultV4Time(app, "captured_at")
		pruneForegroundV4(app, "foreground")
	}
	if diagnosis, ok := root["diagnosis"].(map[string]any); ok {
		if timeline, present := diagnosis["timeline"].([]any); present && len(timeline) == 0 {
			delete(diagnosis, "timeline")
		}
	}
	return root
}

func pruneResultV4Observation(root map[string]any) {
	observation, ok := root["observation"].(map[string]any)
	if !ok {
		return
	}
	delete(observation, "origin")
	delete(observation, "revision")
	delete(observation, "actionable_until")
	delete(observation, "quality")
	pruneResultV4Time(observation, "captured_at")
	pruneResultV4Image(observation, "image")
	pruneForegroundV4(observation, "foreground")
	session, hasSession := root["session"]
	hasSession = hasSession && session != nil
	tree, hasTree := observation["tree"]
	hasTree = hasTree && tree != nil
	if screen, ok := observation["screen"].(map[string]any); ok && !hasSession && hasTree {
		delete(screen, "width")
		delete(screen, "height")
		delete(screen, "display_id")
		if rotation, _ := screen["rotation"].(json.Number); rotation == "0" || rotation == "" {
			delete(observation, "screen")
		}
	}
}

func pruneForegroundV4(container map[string]any, name string) {
	foreground, ok := container[name].(map[string]any)
	if !ok {
		return
	}
	state, _ := foreground["state"].(string)
	switch state {
	case "present":
		if taskID, present := foreground["task_id"]; present && taskID == nil {
			delete(foreground, "task_id")
		}
		if pkg, present := foreground["package"].(string); present && pkg == "" {
			delete(foreground, "package")
		}
	case "unknown":
		if reason, present := foreground["reason"].(string); present && reason == "" {
			delete(foreground, "reason")
		}
	}
}

func pruneResultV4Image(container map[string]any, name string) {
	image, ok := container[name].(map[string]any)
	if !ok {
		return
	}
	if media, _ := image["media_type"].(string); media == "image/jpeg" || media == "" {
		delete(image, "media_type")
	}
	if readOnly, ok := image["read_only"].(bool); ok && !readOnly {
		delete(image, "read_only")
	}
	delete(image, "base64")
	pruneResultV4Time(image, "captured_at")
}

func pruneResultV4Session(root map[string]any) {
	session, ok := root["session"].(map[string]any)
	if !ok {
		return
	}
	delete(session, "agent")
	for _, field := range []string{"started_at", "expires_at", "ended_at"} {
		pruneResultV4Time(session, field)
	}
}

func pruneResultV4Time(container map[string]any, name string) {
	value, ok := container[name].(string)
	if !ok {
		return
	}
	formatted, ok := resultV4Time(value)
	if ok {
		container[name] = formatted
	}
}

// ---------------------------------------------------------------- legacy v3 decoder

// decodeResultTextV3 is retained for historical discovery fixtures only. It
// reconstructs the v3 lossless document exactly.
func decodeResultTextV3(t *testing.T, text string) (map[string]any, bool, error) {
	t.Helper()
	if text == "" || strings.ContainsRune(text, '\r') ||
		!strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
		return nil, false, fmt.Errorf("result text must be non-empty LF text with one trailer")
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	bad := func() (map[string]any, bool, error) { return nil, false, fmt.Errorf("invalid result text") }
	if len(lines) < 2 || lines[len(lines)-1] != "end result" {
		return bad()
	}
	flag, ok := strings.CutPrefix(lines[0], "result v3 is_error=")
	if !ok || (flag != "true" && flag != "false") {
		return bad()
	}
	root := map[string]any{}
	seen := map[string]bool{}
	put := func(path string, v any) error {
		parts, err := decodeJSONPointer(path)
		if err != nil {
			return err
		}
		for old := range seen {
			if old == path || strings.HasPrefix(path, old+"/") || strings.HasPrefix(old, path+"/") {
				return fmt.Errorf("duplicate path %s", path)
			}
		}
		seen[path] = true
		var set func(any, []string) (any, error)
		set = func(node any, parts []string) (any, error) {
			if len(parts) == 0 {
				return v, nil
			}
			if node == nil {
				node = map[string]any{}
			}
			n, ok := node.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("invalid pointer parent")
			}
			child, err := set(n[parts[0]], parts[1:])
			if err != nil {
				return nil, err
			}
			n[parts[0]] = child
			return n, nil
		}
		_, err = set(root, parts)
		return err
	}
	putJSON := func(path string, raw []byte) error {
		v, err := decodeResultJSON(raw)
		if err != nil {
			return err
		}
		return put(path, v)
	}
	groupOpen := false
	groupFields := 0
	closeGroup := func() error {
		if groupOpen && groupFields == 0 {
			return fmt.Errorf("observation group is empty")
		}
		groupOpen = false
		groupFields = 0
		return nil
	}
	putObservationField := func(relative string, value any) error {
		if relative == "" || strings.HasPrefix(relative, ".") || strings.HasSuffix(relative, ".") ||
			strings.Contains(relative, "..") {
			return fmt.Errorf("malformed observation subpath %q", relative)
		}
		path := "/observation/" + strings.ReplaceAll(relative, ".", "/")
		if err := put(path, value); err != nil {
			return err
		}
		groupFields++
		return nil
	}
	previousBlank := false
	for i := 1; i < len(lines)-1; i++ {
		line := lines[i]
		if line == "" {
			if err := closeGroup(); err != nil {
				return nil, false, err
			}
			if previousBlank {
				return nil, false, fmt.Errorf("repeated blank line")
			}
			previousBlank = true
			continue
		}
		previousBlank = false
		if strings.HasSuffix(line, " ") || strings.ContainsAny(line, "\t\r") {
			return nil, false, fmt.Errorf("line has non-canonical trailing or control whitespace")
		}
		if strings.HasPrefix(line, " ") {
			if !groupOpen {
				return nil, false, fmt.Errorf("indented line outside observation group")
			}
			key, value, ok := strings.Cut(strings.TrimPrefix(line, " "), "=")
			if !ok || key == "" || value == "" {
				return nil, false, fmt.Errorf("malformed observation group field")
			}
			kind, known := resultFields["observation."+key]
			if !known {
				return nil, false, fmt.Errorf("unknown observation field %q", key)
			}
			decoded, err := decodeResultFieldValue(value, kind)
			if err != nil {
				return nil, false, err
			}
			if err := putObservationField(key, decoded); err != nil {
				return nil, false, err
			}
			continue
		}
		if line == "observation" {
			if err := closeGroup(); err != nil {
				return nil, false, err
			}
			groupOpen = true
			continue
		}
		if strings.HasPrefix(line, "json v1 path=") {
			d := json.NewDecoder(strings.NewReader(strings.TrimPrefix(line, "json v1 path=")))
			var path string
			if err := closeGroup(); err != nil {
				return nil, false, err
			}
			if d.Decode(&path) != nil || !strings.HasPrefix(path, "/") {
				return bad()
			}
			rest := strings.TrimPrefix(line, "json v1 path=")[d.InputOffset():]
			value, ok := strings.CutPrefix(rest, " value=")
			if !ok || value == "" {
				return bad()
			}
			if err := putJSON(path, []byte(value)); err != nil {
				return nil, false, err
			}
			continue
		}
		if isResultV4BlockStart(line) || strings.HasPrefix(line, "tree v3 ") {
			if err := closeGroup(); err != nil {
				return nil, false, err
			}
			end, err := decodeResultV4Block(line, lines[i+1:], root, put)
			if err != nil {
				return nil, false, err
			}
			i += end - 1
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		kind, known := resultFields[key]
		if !ok || !known || key == "" || value == "" {
			return bad()
		}
		if strings.HasPrefix(key, "observation.") {
			return nil, false, fmt.Errorf("observation field outside its group")
		}
		if err := closeGroup(); err != nil {
			return nil, false, err
		}
		v, err := decodeResultFieldValue(value, kind)
		if err != nil {
			return nil, false, err
		}
		if err := put("/"+strings.ReplaceAll(key, ".", "/"), v); err != nil {
			return nil, false, err
		}
	}
	if err := closeGroup(); err != nil {
		return nil, false, err
	}
	return root, flag == "true", nil
}

func decodeJSONPointer(path string) ([]string, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("JSON pointer %q is not absolute", path)
	}
	rawParts := strings.Split(path[1:], "/")
	parts := make([]string, len(rawParts))
	for index, raw := range rawParts {
		var decoded strings.Builder
		for cursor := 0; cursor < len(raw); cursor++ {
			if raw[cursor] != '~' {
				decoded.WriteByte(raw[cursor])
				continue
			}
			if cursor+1 >= len(raw) {
				return nil, fmt.Errorf("JSON pointer has an incomplete escape")
			}
			cursor++
			switch raw[cursor] {
			case '0':
				decoded.WriteByte('~')
			case '1':
				decoded.WriteByte('/')
			default:
				return nil, fmt.Errorf("JSON pointer has an invalid escape")
			}
		}
		parts[index] = decoded.String()
	}
	return parts, nil
}

func decodeResultFieldValue(value string, kind resultFieldKind) (any, error) {
	if kind == fieldBlock {
		return nil, fmt.Errorf("block field cannot use a scalar line")
	}
	if kind == fieldToken && !strings.HasPrefix(value, "\"") {
		if !resultToken(value) {
			return nil, fmt.Errorf("invalid bare token %q", value)
		}
		return value, nil
	}
	v, err := decodeResultJSON([]byte(value))
	if err != nil {
		return nil, err
	}
	if kind == fieldToken {
		if _, ok := v.(string); !ok {
			return nil, fmt.Errorf("token field is not a JSON string")
		}
	}
	if kind == fieldString {
		if _, ok := v.(string); !ok {
			return nil, fmt.Errorf("string field is not a JSON string")
		}
	}
	if kind == fieldLiteral {
		switch v.(type) {
		case nil, bool, json.Number:
		default:
			return nil, fmt.Errorf("literal field has a non-literal JSON value")
		}
	}
	if kind == fieldObject {
		switch v.(type) {
		case nil, map[string]any:
		default:
			return nil, fmt.Errorf("object field is not a JSON object or null")
		}
	}
	return v, nil
}
