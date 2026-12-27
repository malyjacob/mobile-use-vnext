package main

import (
	"strings"
	"testing"
)

func TestV8TapConfidenceGrammar(t *testing.T) {
	full := func(line string) string { return v8FullText("n1 root 0,0,1080,2400\n n2 " + line + "\n") }
	delta := func(line string) string { return v8DeltaText("updates\n n2 " + line + "\n") }
	detail := func(line string) string {
		return "result v4 ok\n\ninspect v5 scope=ref observation=O1 revision=1 captured_at=22:00:00 tree_scope=reported_visible_with_context view=detailed matches=1 total=1 truncated=false nodes=1 entries=1\n\nmatch n2 hit n2\nsubtree\n  n2 button [0,0,100,200] " + line + "\nend inspect\nend result\n"
	}
	for _, s := range []string{full("button long_press tap_confidence=declared enabled=false"),
		full("text \"tap_confidence=inferred\""), full("tap tap_confidence=inferred"),
		delta("button"), delta("button !tap"), delta("tap tap_confidence=declared"), delta("button tap_confidence=inferred"),
		detail("tap tap_confidence=inferred")} {
		if _, failure := decodeResultText(s); failure != nil {
			t.Errorf("valid %q: %v", s, failure)
		}
	}
	for _, s := range []string{full("button !tap tap_confidence=declared"), full("button tap_confidence=native"), full("button tap_confidence=null"),
		full("button tap_confidence=inferred tap_confidence=inferred"), full("button enabled=false tap_confidence=declared"),
		full("tap_confidence=declared"), full("tap tap_confidence=invalid"), detail("tap_confidence=inferred"),
		delta("tap_confidence=unknown"), delta("actions=[] tap_confidence=native"), delta("actions=[\"tap\"] tap_confidence=null"), delta("bounds=[1,2,3,4] tap_confidence=inferred"),
		delta("button tap_confidence=native"), delta("button tap_confidence=null"), delta("button !tap tap_confidence=inferred"),
		strings.Replace(full("button"), "tree v8", "tree v6", 1), strings.Replace(detail("tap"), "inspect v5", "inspect v3", 1),
		strings.Replace(detail("tap"), "end inspect\n", "", 1)} {
		if _, failure := decodeResultText(s); failure == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestBothModeTapConfidence(t *testing.T) {
	payload := compactFullTextPayload()
	n := payload["observation"].(map[string]any)["tree"].(map[string]any)["root"].(map[string]any)["children"].([]any)[0].(map[string]any)
	n["tap_confidence"] = "declared"
	text := strings.Replace(canonicalFullTextFrame, "\"保存\"", "\"保存\" tap_confidence=declared", 1)
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure != nil {
		t.Fatal(failure)
	}
	if _, failure := project(bothModeResult(t, canonicalFullTextFrame, payload), resultModeBoth); failure == nil {
		t.Fatal("dropped flag")
	}
	obj := map[string]any{"inspection": map[string]any{"root": map[string]any{"ref": "n2", "actions": []any{"tap"}, "tap_confidence": "inferred"}}}
	r := &callResult{object: obj, structured: []byte("{}"), texts: []string{"inspect v5 scope=ref\n\nmatch n2 hit n2\nsubtree\n  n2 button [0,0,10,20] tap tap_confidence=inferred\nend inspect\n"}}
	if checkTapConfidence(r) != nil {
		t.Fatal("same detail rejected")
	}
	r.texts[0] = strings.Replace(r.texts[0], " tap_confidence=inferred", "", 1)
	if checkTapConfidence(r) == nil {
		t.Fatal("lost detailed grade")
	}
}

func TestCandidateDetailsValidation(t *testing.T) {
	mkResult := func(details map[string]any) *callResult {
		obj := map[string]any{}
		if details != nil {
			obj["error"] = map[string]any{"code": "no_safe_point", "details": details}
		}
		return &callResult{object: obj, structured: []byte("{}"), textOnly: true}
	}

	valid := []struct {
		name    string
		details map[string]any
	}{
		{"absent_details", nil},
		{"absent_candidates", map[string]any{"reason": "mixed"}},
		{"empty_list", map[string]any{"candidates": []any{}}},
		{"all_relations", map[string]any{"candidates": []any{
			map[string]any{"ref": "n1", "relation": "child", "executable": true},
			map[string]any{"ref": "n2", "relation": "ancestor", "executable": false},
			map[string]any{"ref": "n3", "relation": "overlapping", "executable": true, "tap_confidence": "declared"},
			map[string]any{"ref": "n4", "relation": "competing", "executable": false, "tap_confidence": "inferred"},
		}}},
		{"page_scroll", map[string]any{"candidates": []any{
			map[string]any{"ref": "n10", "relation": "page_scroll", "executable": true},
		}}},
	}
	for _, tc := range valid {
		t.Run("valid_"+tc.name, func(t *testing.T) {
			if failure := checkTapConfidence(mkResult(tc.details)); failure != nil {
				t.Fatalf("unexpected failure: %v", failure)
			}
		})
	}

	item := func(extra map[string]any) map[string]any {
		base := map[string]any{"ref": "n2", "relation": "child", "executable": true}
		for k, v := range extra {
			if v == nil {
				delete(base, k)
			} else {
				base[k] = v
			}
		}
		return base
	}
	invalid := []struct {
		name    string
		details map[string]any
	}{
		{"null_candidates", map[string]any{"candidates": nil}},
		{"string_candidates", map[string]any{"candidates": "bad"}},
		{"object_candidates", map[string]any{"candidates": map[string]any{}}},
		{"five_candidates", map[string]any{"candidates": []any{item(nil), item(nil), item(nil), item(nil), item(nil)}}},
		{"non_object_item", map[string]any{"candidates": []any{"n2"}}},
		{"legacy_role", map[string]any{"candidates": []any{item(map[string]any{"role": "button"})}}},
		{"legacy_actions", map[string]any{"candidates": []any{item(map[string]any{"actions": []any{"tap"}})}}},
		{"legacy_bounds", map[string]any{"candidates": []any{item(map[string]any{"bounds": []any{0, 0, 1, 1}})}}},
		{"unknown_key", map[string]any{"candidates": []any{item(map[string]any{"extra": true})}}},
		{"missing_ref", map[string]any{"candidates": []any{item(map[string]any{"ref": nil})}}},
		{"invalid_ref_zero", map[string]any{"candidates": []any{item(map[string]any{"ref": "n0"})}}},
		{"invalid_ref_word", map[string]any{"candidates": []any{item(map[string]any{"ref": "bad"})}}},
		{"missing_relation", map[string]any{"candidates": []any{item(map[string]any{"relation": nil})}}},
		{"invalid_relation_sibling", map[string]any{"candidates": []any{item(map[string]any{"relation": "sibling"})}}},
		{"invalid_relation_nearby", map[string]any{"candidates": []any{item(map[string]any{"relation": "nearby"})}}},
		{"missing_executable", map[string]any{"candidates": []any{item(map[string]any{"executable": nil})}}},
		{"non_bool_executable", map[string]any{"candidates": []any{item(map[string]any{"executable": "true"})}}},
		{"native_tap_confidence", map[string]any{"candidates": []any{item(map[string]any{"tap_confidence": "native"})}}},
		{"null_tap_confidence", map[string]any{"candidates": []any{map[string]any{"ref": "n2", "relation": "child", "executable": true, "tap_confidence": nil}}}},
		{"unknown_tap_confidence", map[string]any{"candidates": []any{item(map[string]any{"tap_confidence": "guess"})}}},
	}
	for _, tc := range invalid {
		t.Run("invalid_"+tc.name, func(t *testing.T) {
			if failure := checkTapConfidence(mkResult(tc.details)); failure == nil || failure.reason != "invalid_tap_confidence" {
				t.Fatalf("got failure=%v, want invalid_tap_confidence", failure)
			}
		})
	}
}
