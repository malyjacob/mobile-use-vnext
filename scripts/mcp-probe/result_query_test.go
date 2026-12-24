package main

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestQuerySchemaDrift(t *testing.T) {
	for _, tc := range []struct {
		tool, name string
		change     func(map[string]any)
	}{
		{"inspect", "old node", func(doc map[string]any) {
			doc["properties"].(map[string]any)["node"] = map[string]any{"type": "string"}
		}},
		{"inspect", "ref and target", func(doc map[string]any) { delete(doc, "not") }},
		{"inspect", "no target for state", func(doc map[string]any) { delete(doc, "then") }},
		{"inspect", "legacy resource", func(doc map[string]any) {
			target, _ := schemaProperty(doc, "target")
			target["properties"].(map[string]any)["resource"] = map[string]any{"type": "string"}
		}},
		{"wait_for", "empty state", func(doc map[string]any) { state, _ := schemaProperty(doc, "state"); delete(state, "minProperties") }},
		{"wait_for", "match without text", func(doc map[string]any) { target, _ := schemaProperty(doc, "target"); delete(target, "if") }},
		{"wait_for", "new mode", func(doc map[string]any) {
			until, _ := schemaProperty(doc, "until")
			until["enum"] = []any{"exists", "absent", "unique", "regex"}
		}},
		{"wait_for", "no target for until", func(doc map[string]any) { delete(doc, "if") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := sourceCatalogTools(t)
			for _, tool := range tools {
				if tool.Name != tc.tool {
					continue
				}
				data, err := json.Marshal(tool.InputSchema)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]any
				if err := json.Unmarshal(data, &doc); err != nil {
					t.Fatal(err)
				}
				tc.change(doc)
				tool.InputSchema = doc
			}
			if checkSchemas(tools) == nil {
				t.Fatal("accepted altered selector schema")
			}
		})
	}
}

func TestQueryWaitTerminalProjection(t *testing.T) {
	text := `result v4 ok
obs O7

tree v8 delta base=O3

end tree
wait trigger=timeout observation=O7 condition=unmet matches=[n3 n4] total=2 target_total=6 unknown=[n6 n9] unknown_total=2 elapsed_ms=5432
end result
`
	payload := map[string]any{
		"observation": map[string]any{"id": "O7", "status": "complete", "tree": map[string]any{"format": "delta", "view": "compact", "base": "O3"}},
		"wait":        map[string]any{"trigger": "timeout", "observation_id": "O7", "condition": "unmet", "matches": []any{"n3", "n4"}, "total": 2, "target_total": 6, "unknown": []any{"n6", "n9"}, "unknown_total": 2, "elapsed_ms": 5432},
	}
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure != nil {
		t.Fatal(failure)
	}
	// Well-formed but inconsistent with the structured terminal frame.
	for _, change := range [][2]string{{"n3 n4", "n4 n3"}, {"n6 n9", "n6 n10"}, {"target_total=6", "target_total=4"}, {"unmet", "met"}} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := project(bothModeResult(t, altered, payload), resultModeBoth); failure == nil {
			t.Errorf("accepted mismatched %q", change[0])
		}
	}
	for _, change := range [][2]string{
		{"observation=O7", "observation=O3"}, {"n3 n4", "n3,n4"}, {"n3 n4", "n3  n4"}, {"n3 n4", "n3 n3"}, {"n6 n9", "n4 n9"},
		{"target_total=6", "target_total=3"}, {"unknown_total=2", "unknown_total=1"}, {"elapsed_ms=5432", "elapsed=5432ms"},
		{"trigger=timeout", "trigger=query"}, {"matches=[n3 n4]", "matched=query"},
	} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := decodeResultText(altered); failure == nil {
			t.Errorf("accepted malformed %q", change[1])
		}
	}
	for _, line := range []string{
		"trigger=timeout observation=O7 condition=unknown",
		"trigger=timeout observation=O7 condition=met matches=[n8] total=1",
		"trigger=absent observation=O7 condition=met matches=[] total=0 target_total=0",
		"trigger=elapsed",
	} {
		// Replay carries terminal facts without any current observation.
		decoded, failure := decodeResultText("result v4 ok\nwait " + line + " elapsed_ms=1000\nend result\n")
		if failure != nil {
			t.Fatal(failure)
		}
		w := decoded.view.Wait
		if strings.Contains(line, "matches=[]") && (w.Matches == nil || len(w.Matches) != 0 || w.TargetTotal == nil || *w.TargetTotal != 0) {
			t.Fatalf("empty list or zero count lost: %+v", w)
		}
	}
}

func TestQueryInspectionV5Projection(t *testing.T) {
	text := `result v4 ok

inspect v5 scope=target observation=O7 revision=2 captured_at=22:00:00 tree_scope=reported_visible_with_context view=detailed matches=2 total=2 target_total=4 unknown=[n4 n9] unknown_total=2 truncated=true nodes=5 entries=5

match n2 hit n3 n5 context_truncated=true
context
  parent n1 view "旅行"
  before n8 text "上一个"
subtree
  n2 view [0,0,15,15] tap tap_confidence=declared
    n3 text [0,0,5,5] "城市 | match n4 hit n4"
    n4 switch - checked=null | unknown n4 hit n4
    n5 text [0,6,5,10] "城市\nend inspect"

match n6 hit n6
subtree
  n6 button [0,16,15,20] "城市" tap
end inspect
end result
`
	raw := `{"inspection":{"observation_id":"O7","origin":"P2","revision":2,"captured_at":"22:00:00","scope":"target","view":"detailed",
        "matches":2,"total":2,"target_total":4,"unknown":["n4","n9"],"unknown_total":2,"truncated":true,"blocks":[
        {"context":[{"relation":"parent","ref":"n1","role":"view","text":"旅行"},{"relation":"before","ref":"n8","role":"text","text":"上一个"}],"context_truncated":true,
         "root":{"ref":"n2","role":"view","bounds":[0,0,15,15],"actions":["tap"],"tap_confidence":"declared","children":[
         {"ref":"n3","role":"text","bounds":[0,0,5,5],"label":["城市 | match n4 hit n4"]},
         {"ref":"n4","role":"switch","bounds":null,"checked":null},
         {"ref":"n5","role":"text","bounds":[0,6,5,10],"label":["城市\nend inspect"]}]},
         "marks":[{"kind":"match","ref":"n2","hit":["n3","n5"]},{"kind":"unknown","ref":"n4","hit":["n4"]}]},
        {"root":{"ref":"n6","role":"button","bounds":[0,16,15,20],"label":["城市"],"actions":["tap"]},"marks":[{"kind":"match","ref":"n6","hit":["n6"]}]}
    ]}}`
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure != nil {
		t.Fatal(failure)
	}
	for _, change := range [][2]string{
		{"n3 n5", "n3"}, {"unknown n4 hit n4", "unknown n4 hit n4 n4"}, {"旅行", "旅游"}, {"n8 text", "n7 text"},
		{"城市 | match", "城市 | unknown"}, {" context_truncated=true", ""}, {"15,20", "15,25"},
		{"tap_confidence=declared", "tap_confidence=inferred"},
	} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := project(bothModeResult(t, altered, payload), resultModeBoth); failure == nil {
			t.Errorf("accepted mismatched %q", change[0])
		}
	}
	for _, change := range [][2]string{
		{"inspect v5", "inspect v4"}, {"n2 view [", "n2 ["}, {"n3 n5", "n3 n6"}, {"unknown n4 hit n4", "unknown n4 hit n5"},
		{"n4 switch", "n7 switch"}, {"parent n1", "parent n2"}, {"before n8 text", "before n8 input"},
		{"unknown n4", "match n4"}, {"n3 n5", "n3 n3"}, {"n6 button", "n4 button"}, {"n3 text", "n3"},
		{"context_truncated=true", "context_truncated=false"}, {"  n2 view", "n2 view"}, {"nodes=5", "nodes=4"},
	} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := decodeResultText(altered); failure == nil {
			t.Errorf("accepted malformed %q", change[1])
		}
	}
}

func TestQueryWaitRefsOnFull(t *testing.T) {
	payload := compactFullTextPayload()
	wait := map[string]any{"trigger": "exists", "observation_id": "O4821_1", "condition": "met", "matches": []any{"n2"}, "total": 1, "elapsed_ms": 4}
	payload["wait"] = wait
	if failure := checkQueryFacts(payload, false); failure != nil {
		t.Fatal(failure)
	}
	for _, ref := range []string{"n1", "n99"} {
		wait["matches"] = []any{ref}
		if failure := checkQueryFacts(payload, false); failure == nil || failure.reason != "wait_refs_not_on_final_frame" {
			t.Fatal("accepted a non-target ref")
		}
	}
	// The same result is valid as a historical fact with no tree to inspect.
	delete(payload, "observation")
	if failure := checkQueryFacts(payload, false); failure != nil {
		t.Fatal(failure)
	}
}
