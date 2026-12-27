package main

import (
	"slices"
	"strings"
)

type tapGrade struct{ ref, grade string }

// Compact blocks have a byte-for-byte oracle. Inspection defines a node
// once, including nested matches. Record detailed taps in delivery order.
func checkTapConfidence(r *callResult) *checkError {
	var inspection []tapGrade
	var check func(any, bool) bool
	check = func(value any, inInspection bool) bool {
		switch v := value.(type) {
		case []any:
			for _, x := range v {
				if !check(x, inInspection) {
					return false
				}
			}
		case map[string]any:
			grade, has := v["tap_confidence"]
			actions, _ := v["actions"].([]any)
			tap := slices.Contains(actions, any("tap"))
			if has {
				name, ok := grade.(string)
				if !ok || !oneOf(name, "declared", "inferred") || !tap || v["role"] == "root" || v["context"] == true || v["chain"] != nil {
					return false
				}
			}
			if inInspection && tap {
				name, _ := grade.(string)
				ref, _ := v["ref"].(string)
				inspection = append(inspection, tapGrade{ref, name})
			}
			for _, x := range v {
				if !check(x, inInspection) {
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
	if !check(obs["tree"], false) || !check(r.object["inspection"], true) || !checkCandidateDetails(details) {
		return failf("invalid_tap_confidence")
	}
	if r.textOnly || len(r.texts) != 1 || len(r.structured) == 0 {
		return nil
	}
	var body []tapGrade
	inside := false
	for line := range strings.SplitSeq(r.texts[0], "\n") {
		if strings.HasPrefix(line, "inspect v5 ") {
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
		if i := slices.Index(tokens, "|"); i >= 0 {
			tokens = tokens[:i]
		}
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

// checkCandidateDetails validates error.details.candidates independently from
// tree/inspection nodes. Slim candidates omit role/actions/bounds and form a
// closed 4-key object: required ref, relation, executable, and optional
// tap_confidence in {"declared","inferred"}.
func checkCandidateDetails(details map[string]any) bool {
	raw, present := details["candidates"]
	if !present {
		return true
	}
	candidates, ok := raw.([]any)
	if !ok || len(candidates) > 4 {
		return false
	}
	for _, item := range candidates {
		c, ok := item.(map[string]any)
		if !ok {
			return false
		}
		for k := range c {
			switch k {
			case "ref", "relation", "executable", "tap_confidence":
			default:
				return false
			}
		}
		ref, refOK := c["ref"].(string)
		relation, relationOK := c["relation"].(string)
		_, execOK := c["executable"].(bool)
		if !refOK || !isPublicRef(ref) || !execOK || !relationOK ||
			!oneOf(relation, "child", "ancestor", "overlapping", "competing", "page_scroll") {
			return false
		}
		if rawGrade, hasGrade := c["tap_confidence"]; hasGrade {
			grade, ok := rawGrade.(string)
			if !ok || !oneOf(grade, "declared", "inferred") {
				return false
			}
		}
	}
	return true
}
