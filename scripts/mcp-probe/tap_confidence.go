package main

import (
	"encoding/json/v2"
	"slices"
	"strings"
)

// Validate the order independently of the product writer. A set is relative
// to the named full, so a grade-only set cannot infer the old action list.
func validateSetOrderAndTap(tokens []string, prefix string) *checkError {
	columns := []string{"label", "actions", "tap_confidence", "bounds", "enabled", "focused", "selected", "checked", "value", "hint", "protected", "axis", "resource", "truncated"}
	last := -1
	hasActions, tap := false, false
	for _, token := range tokens {
		key, value, ok := strings.Cut(token, "=")
		index := slices.Index(columns, key)
		if !ok || index <= last {
			return failf(prefix+"_flag_invalid", field("flag", safeSetName(key, columns)))
		}
		last = index
		switch key {
		case "actions":
			var actions []string
			if json.Unmarshal([]byte(value), &actions) != nil {
				return failf(prefix+"_flag_invalid", field("flag", "actions"))
			}
			hasActions, tap = true, slices.Contains(actions, "tap")
		case "tap_confidence":
			if !oneOf(value, "native", "declared", "inferred", "null") || hasActions && tap != (value != "null") {
				return failf(prefix+"_flag_invalid", field("flag", "tap_confidence"))
			}
		}
	}
	return nil
}
func safeSetName(key string, names []string) string {
	if slices.Contains(names, key) {
		return key
	}
	return "unknown"
}

type tapGrade struct{ ref, grade string }

// Compact blocks have a byte-for-byte oracle. Inspection instead has three
// shapes, with possible duplicate refs across query matches. Record taps in
// delivery order so that no occurrence can hide a missing or altered grade.
func checkTapConfidence(r *callResult) *checkError {
	var inspection []tapGrade
	var check func(any, bool, bool) bool
	check = func(value any, inInspection, inSet bool) bool {
		switch v := value.(type) {
		case []any:
			for _, x := range v {
				if !check(x, inInspection, false) {
					return false
				}
			}
		case map[string]any:
			grade, has := v["tap_confidence"]
			actions, listed := v["actions"].([]any)
			tap := slices.Contains(actions, any("tap"))
			if has {
				name, ok := grade.(string)
				if inSet {
					if grade != nil && (!ok || !oneOf(name, "native", "declared", "inferred")) || listed && tap != (grade != nil) {
						return false
					}
				} else if !ok || !oneOf(name, "declared", "inferred") || !tap || v["role"] == "root" || v["context"] == true || v["chain"] != nil {
					return false
				}
			}
			if inInspection && tap {
				name, _ := grade.(string)
				ref, _ := v["ref"].(string)
				inspection = append(inspection, tapGrade{ref, name})
			}
			for key, x := range v {
				if key == "set" {
					if changes, ok := x.(map[string]any); ok {
						for _, s := range changes {
							if !check(s, false, true) {
								return false
							}
						}
						continue
					}
				}
				if !check(x, inInspection, false) {
					return false
				}
			}
		}
		return true
	}
	// Only these three response paths contain node or candidate definitions.
	// Other result sections can be arbitrary (and large) JSON.
	obs, _ := r.object["observation"].(map[string]any)
	apiErr, _ := r.object["error"].(map[string]any)
	details, _ := apiErr["details"].(map[string]any)
	if !check(obs["tree"], false, false) || !check(r.object["inspection"], true, false) || !check(details["candidates"], false, false) {
		return failf("invalid_tap_confidence")
	}
	if r.textOnly || len(r.texts) != 1 || len(r.structured) == 0 {
		return nil
	}
	var body []tapGrade
	inside := false
	for line := range strings.SplitSeq(r.texts[0], "\n") {
		if strings.HasPrefix(line, "inspect v4 ") {
			inside = true
			continue
		}
		if !inside {
			continue
		}
		if line == "end inspect" {
			if !slices.Equal(body, inspection) {
				return failf("both_mode_inspection_tap_mismatch")
			}
			return nil
		}
		tokens, ok := treeLineTokens(strings.TrimSpace(line))
		if !ok || len(tokens) < 2 || !isPublicRef(tokens[0]) || !slices.Contains(tokens, "tap") {
			continue
		}
		row := tapGrade{ref: tokens[0]}
		for _, s := range tokens {
			if v, ok := strings.CutPrefix(s, "tap_confidence="); ok {
				row.grade = v
			}
		}
		body = append(body, row)
	}
	return nil
}
