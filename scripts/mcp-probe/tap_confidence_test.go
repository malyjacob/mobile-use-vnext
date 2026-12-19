package main

import (
	"strings"
	"testing"
)

func TestV6TapConfidenceGrammar(t *testing.T) {
	full := func(line string) string { return v6FullText("n1 root 0,0,1080,2400\n n2 "+line+"\n", "2") }
	delta := func(line string) string { return v6DeltaText("~ n2 "+line+"\n", "1", "O4821_2") }
	detail := func(line string) string {
		return "result v4 ok\n\ninspect v4 scope=subtree observation=O1 revision=1 captured_at=22:00:00 tree_scope=reported_visible_with_context view=detailed root=n2 nodes=1 entries=1\n\nn2 button [0,0,100,200] " + line + "\nend inspect\nend result\n"
	}
	for _, s := range []string{full("button 45,60 long_press tap_confidence=declared enabled=false"),
		full("text 45,60 \"tap_confidence=inferred\""), full("45,60 tap tap_confidence=inferred"),
		delta("tap_confidence=native"), delta("actions=[] tap_confidence=null"), delta("actions=[\"tap\"] tap_confidence=declared bounds=[25,30]"),
		detail("tap tap_confidence=inferred")} {
		if _, failure := decodeResultText(s); failure != nil {
			t.Errorf("valid %q: %v", s, failure)
		}
	}
	for _, s := range []string{full("button 45,60 !tap tap_confidence=declared"), full("button 45,60 tap_confidence=native"), full("button 45,60 tap_confidence=null"),
		full("button 45,60 tap_confidence=inferred tap_confidence=inferred"), full("button 45,60 enabled=false tap_confidence=declared"),
		full("45,60 tap_confidence=declared"), full("45,60 tap tap_confidence=invalid"), detail("tap_confidence=inferred"),
		delta("tap_confidence=unknown"), delta("actions=[] tap_confidence=native"), delta("actions=[\"tap\"] tap_confidence=null"), delta("bounds=[1,2] tap_confidence=inferred"),
		delta("tap_confidence=native tap_confidence=native"),
		strings.Replace(full("button 45,60"), "tree v6", "tree v5", 1), strings.Replace(detail("tap"), "inspect v4", "inspect v3", 1),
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
	r := &callResult{object: obj, structured: []byte("{}"), texts: []string{"inspect v4 scope=subtree\n\nn2 button [0,0,10,20] tap tap_confidence=inferred\nend inspect\n"}}
	if checkTapConfidence(r) != nil {
		t.Fatal("same detail rejected")
	}
	r.texts[0] = strings.Replace(r.texts[0], " tap_confidence=inferred", "", 1)
	if checkTapConfidence(r) == nil {
		t.Fatal("lost detailed grade")
	}
}
