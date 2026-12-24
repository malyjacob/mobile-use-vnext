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
