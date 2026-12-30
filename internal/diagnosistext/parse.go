// Package diagnosistext independently reads the public result v4 diagnosis
// grammar for the host probe and the encoder's round-trip tests.
package diagnosistext

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
)

var invalid = errors.New("invalid diagnosis text")

func row(name, line string) (jsontext.Value, error) {
	v := map[string]jsontext.Value{}
	for line != "" {
		k, rest, ok := strings.Cut(line, "=")
		if !ok || k == "" || rest == "" {
			return nil, invalid
		}
		var value jsontext.Value
		if strings.ContainsRune("[{\"", rune(rest[0])) {
			dec := jsontext.NewDecoder(strings.NewReader(rest))
			b, err := dec.ReadValue()
			if err != nil {
				return nil, invalid
			}
			value = b.Clone()
			line = rest[dec.InputOffset():]
			if line != "" && !strings.HasPrefix(line, " ") {
				return nil, invalid
			}
			line = strings.TrimPrefix(line, " ")
		} else {
			var token string
			token, line, _ = strings.Cut(rest, " ")
			if token == "" {
				return nil, invalid
			}
			value = jsontext.Value(token)
			if !value.IsValid() {
				value, _ = json.Marshal(token)
			}
		}
		if name == "observation" && k == "O" {
			k = "id"
		}
		if name == "events" || name == "source" || name == "slowest" {
			if k == "op" {
				k = "operation_id"
			}
			if k == "tool" {
				var tool string
				if json.Unmarshal(value, &tool) != nil {
					return nil, invalid
				}
				if a, b, ok := strings.Cut(tool, "."); ok {
					if a != "act" && a != "app" || b == "" || v["action"] != nil {
						return nil, invalid
					}
					value, _ = json.Marshal(a)
					v["action"], _ = json.Marshal(b)
				}
			}
		}
		if name == "events" {
			switch k {
			case "kind", "code":
				return nil, invalid
			case "outcome", "error", "warning", "wait", "observation", "act_watch":
				if v["kind"] != nil {
					return nil, invalid
				}
				v["kind"], _ = json.Marshal(k)
				k = "code"
			}
		}
		if v[k] != nil {
			return nil, invalid
		}
		v[k] = value
	}
	if len(v) == 0 || name == "events" && v["kind"] == nil {
		return nil, invalid
	}
	return json.Marshal(v)
}

// Body consumes only contiguous diagnosis fields and their separated blocks.
// The caller handles the result envelope and validates the typed report.
func Body(lines []string, start int) (map[string]jsontext.Value, int, error) {
	out := map[string]jsontext.Value{}
	var warnings []jsontext.Value
	i := start
	for i < len(lines) {
		line := lines[i]
		if strings.HasPrefix(line, "diagnosis.") {
			field := strings.TrimPrefix(line, "diagnosis.")
			n := strings.IndexAny(field, " =")
			if n < 1 {
				return nil, 0, invalid
			}
			key, rest := field[:n], field[n+1:]
			if key == "operation" {
				key = "operation_info"
			}
			if out[key] != nil {
				return nil, 0, invalid
			}
			if field[n] == '=' {
				switch key {
				case "tools", "actions", "app_actions", "issues", "historical_issues", "error_counts", "warning_counts", "quality_stop", "timing_ms", "schedule":
				default:
					return nil, 0, invalid
				}
				b := jsontext.Value(rest)
				if !b.IsValid() {
					return nil, 0, invalid
				}
				out[key] = b
			} else {
				b, err := row(key, rest)
				if err != nil {
					return nil, 0, err
				}
				if key == "warning" {
					warnings = append(warnings, b)
				} else {
					out[key] = b
				}
			}
			i++
			continue
		}
		if line != "" || i+1 >= len(lines) {
			break
		}
		head := lines[i+1]
		key, tail, _ := strings.Cut(head, " ")
		prefix := map[string]string{"timeline": "event ", "events": "event ", "slowest": "slow ", "stages": "stage ", "performance": "perf "}[key]
		if prefix == "" {
			break
		}
		if out[key] != nil {
			return nil, 0, invalid
		}
		i += 2
		var rows []jsontext.Value
		for i < len(lines) && strings.HasPrefix(lines[i], prefix) {
			rest := strings.TrimPrefix(lines[i], prefix)
			if key == "timeline" {
				b := jsontext.Value(rest)
				if !b.IsValid() || b.Kind() != '{' {
					return nil, 0, invalid
				}
				rows = append(rows, b)
			} else {
				b, err := row(key, rest)
				if err != nil {
					return nil, 0, err
				}
				rows = append(rows, b)
			}
			i++
		}
		if len(rows) == 0 || i >= len(lines) || lines[i] != "end "+key {
			return nil, 0, invalid
		}
		expected := "v1 unit=ms"
		switch key {
		case "timeline":
			expected = "v2 events=" + strconv.Itoa(len(rows))
		case "events", "slowest":
			expected = "v1 entries=" + strconv.Itoa(len(rows))
		}
		if tail != expected {
			return nil, 0, invalid
		}
		out[key], _ = json.Marshal(rows)
		i++
	}
	if len(warnings) > 0 {
		if out["warnings"] != nil {
			return nil, 0, invalid
		}
		out["warnings"], _ = json.Marshal(warnings)
	}
	return out, i, nil
}
