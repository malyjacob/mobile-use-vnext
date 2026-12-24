package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// bothModeResult builds one both-mode tool result: the given text projection plus
// the structured object it must describe.
func bothModeResult(t *testing.T, text string, payload map[string]any) *sdk.CallToolResult {
	t.Helper()
	return &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: text}},
		StructuredContent: payload,
	}
}

// compactNode builds one complete compact node object with every state flag known
// at its default, which is the shape the engine publishes for a complete node.
func compactNode(ref, role string, bounds []any, label []string, actions []string,
	children []any) map[string]any {
	labelValue := make([]any, len(label))
	for index, value := range label {
		labelValue[index] = value
	}
	actionValue := make([]any, len(actions))
	for index, value := range actions {
		actionValue[index] = value
	}
	if children == nil {
		children = []any{}
	}
	node := map[string]any{
		"ref": ref, "role": role,
		"label": labelValue, "actions": actionValue, "children": children,
		"enabled": true, "focused": false, "selected": false,
		"protected": false, "checked": false,
	}
	if bounds != nil {
		node["bounds"] = bounds
	}
	return node
}

// compactFullTextPayload is the structured side of one two-node compact full tree:
// a synthetic root with its rectangle and one labelled button.
func compactFullTextPayload() map[string]any {
	button := compactNode("n2", "button", nil, []string{"保存"}, []string{"tap"}, nil)
	root := compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, []any{button})
	return map[string]any{
		"operation_id": "P4821_1",
		"observation": map[string]any{
			"status": observationComplete,
			"id":     "O4821_1",
			"tree": map[string]any{
				"format": treeFull, "scope": "reported_visible_with_context",
				"view": "compact", "root": root,
			},
		},
	}
}

// canonicalFullTextFrame is the canonical projection of compactFullTextPayload.
const canonicalFullTextFrame = "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
	"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button \"保存\"\n" +
	"end tree\nend result\n"

func TestV8StructuredTreeValidatesFullAndDeltaBounds(t *testing.T) {
	payload := compactFullTextPayload()
	result := &sdk.CallToolResult{StructuredContent: payload, Content: []sdk.Content{}}
	observation := payload["observation"].(map[string]any)
	root := observation["tree"].(map[string]any)["root"].(map[string]any)
	button := root["children"].([]any)[0].(map[string]any)
	check := func(want string) {
		t.Helper()
		_, failure := project(result, resultModeStructured)
		if failure == nil && want != "" || failure != nil && failure.reason != want {
			t.Fatalf("structured tree failure = %v, want %q", failure, want)
		}
	}
	check("")
	button["bounds"] = []any{540, 120}
	check("structured_tree_invalid")
	button["bounds"] = []any{0, 0, 100, 100}
	check("structured_tree_invalid")
	button["bounds"] = nil
	check("")
	observation["id"] = "O4821_2"
	update := map[string]any{"ref": "n2", "role": "button"}
	observation["tree"] = map[string]any{
		"format": treeDelta, "base": "O4821_1", "view": "compact",
		"updates": []any{update},
	}
	check("")
	update["bounds"] = []any{540, 120}
	check("structured_tree_invalid")
}

// TestBothModeComparesTreeBodyAgainstStructured pins the lossless contract of the
// readable tree block: in both mode the delivered body must be exactly the
// canonical projection of the structured tree, so no label, coordinate or
// delta declaration can drift between the two channels.
func TestBothModeComparesTreeBodyAgainstStructured(t *testing.T) {
	t.Run("canonical body passes", func(t *testing.T) {
		result := bothModeResult(t, canonicalFullTextFrame, compactFullTextPayload())
		if _, failure := project(result, resultModeBoth); failure != nil {
			t.Fatalf("canonical body rejected: %s %v", failure.reason, failure.fields)
		}
	})

	t.Run("structured label changed with intact v8 body", func(t *testing.T) {
		payload := compactFullTextPayload()
		root := payload["observation"].(map[string]any)["tree"].(map[string]any)["root"].(map[string]any)
		root["children"].([]any)[0].(map[string]any)["label"] = []any{"取消"}
		result := bothModeResult(t, canonicalFullTextFrame, payload)
		if _, failure := project(result, resultModeBoth); failure == nil || failure.reason != "both_mode_tree_body_mismatch" {
			t.Fatalf("failure = %v, want both_mode_tree_body_mismatch", failure)
		}
	})

	divergentBodies := []struct {
		name string
		text string
	}{
		{
			name: "different label",
			text: "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
				"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button \"取消\"\n" +
				"end tree\nend result\n",
		},
		{
			name: "unknown in place of hidden bounds",
			text: "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
				"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button - \"保存\"\n" +
				"end tree\nend result\n",
		},
		{
			name: "different rectangle",
			text: "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
				"tree v8 full\n\nn1 root 0,0,1080,2399\n n2 button \"保存\"\n" +
				"end tree\nend result\n",
		},
		{
			name: "extra definition",
			text: "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
				"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button \"保存\"\n" +
				" n3 view\nend tree\nend result\n",
		},
		{
			name: "lost action",
			text: "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
				"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button \"保存\" !tap\n" +
				"end tree\nend result\n",
		},
	}
	for _, testCase := range divergentBodies {
		t.Run(testCase.name, func(t *testing.T) {
			result := bothModeResult(t, testCase.text, compactFullTextPayload())
			if _, failure := project(result, resultModeBoth); failure == nil ||
				failure.reason != "both_mode_tree_body_mismatch" {
				t.Fatalf("failure = %v, want both_mode_tree_body_mismatch", failure)
			}
		})
	}
}

// Keep this pair literal so the independent grammar and canonical re-encoding
// cannot agree by accidentally sharing a fixture builder.
func TestBothModeComparesDeltaBodyAgainstStructured(t *testing.T) {
	payload := map[string]any{
		"observation": map[string]any{
			"status": observationComplete, "id": "O4821_2",
			"tree": map[string]any{
				"format": treeDelta, "base": "O4821_1", "view": "compact",
				"updates": []any{map[string]any{"ref": "n11", "role": "button", "label": []any{"晨跑"}, "actions": []any{"tap"}, "selected": true}},
				"children": map[string]any{
					"n10": []any{
						map[string]any{"rest": true, "except": []any{"n12", "n13"}},
						map[string]any{"ref": "n20", "role": "group", "label": []any{"特别关注"}, "children": []any{
							map[string]any{"refs": []any{"n12"}},
							map[string]any{"ref": "n21", "role": "button", "label": []any{"学习"}, "actions": []any{"tap"}},
						}},
					},
					"n30": []any{},
				},
			},
		},
	}
	const body = `updates
 n11 button "晨跑" selected=true

children n10
 rest - n12 n13
 n20 group "特别关注"
  refs n12
  n21 button "学习"

children n30 []
`
	canonical := v8DeltaText(body)
	projected, failure := project(bothModeResult(t, canonical, payload), resultModeBoth)
	if failure != nil {
		t.Fatal(failure)
	}
	if failure := checkObservationTreeBlock(projected, projected.view.Observation); failure != nil {
		t.Fatal(failure)
	}
	for name, text := range map[string]string{
		"changed update":           strings.Replace(canonical, " selected=true", "", 1),
		"dropped update block":     strings.Replace(canonical, "updates\n n11 button \"晨跑\" selected=true\n\n", "", 1),
		"dropped middle row":       strings.Replace(canonical, "  refs n12\n", "", 1),
		"changed inherited list":   strings.Replace(canonical, "rest - n12 n13", "rest - n12", 1),
		"changed nested reference": strings.Replace(canonical, "refs n12", "refs n13", 1),
		"missing explicit clear":   strings.Replace(canonical, "\nchildren n30 []\n", "", 1),
		"extra node":               strings.Replace(canonical, "  refs", "  n19 tap\n  refs", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure == nil || failure.reason != "both_mode_tree_body_mismatch" {
				t.Fatalf("failure = %v, want both_mode_tree_body_mismatch", failure)
			}
		})
	}
}

func TestV8CardAndResourcesAcrossModes(t *testing.T) {
	root := compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, []any{
		map[string]any{"ref": "n2", "role": "button", "label": []any{"封面", "城市漫步"}, "actions": []any{"tap"}, "children": []any{map[string]any{"ref": "n4", "role": "view", "actions": []any{"tap"}}}},
		map[string]any{"ref": "n5", "role": "button", "label": []any{"28"}, "actions": []any{"tap"}, "resource": "number"},
	})
	tree := map[string]any{"format": treeFull, "scope": "reported_visible_with_context", "view": "compact", "root": root}
	payload := map[string]any{"observation": map[string]any{"status": observationComplete, "id": "O4821_1", "tree": tree}}
	text := v8FullText("n1 root 0,0,1080,2400\n n2 button \"封面\" \"城市漫步\"\n  n4 tap\n n5 button \"28\" resource=\"number\"\n")
	for _, mode := range []string{resultModeText, resultModeStructured, resultModeBoth} {
		result := bothModeResult(t, text, payload)
		switch mode {
		case resultModeText:
			result.StructuredContent = nil
		case resultModeStructured:
			result.Content = []sdk.Content{}
		}
		if _, failure := project(result, mode); failure != nil {
			t.Errorf("%s: %v", mode, failure)
		}
	}
}

func TestBothModeComparesTruncatedTreeBody(t *testing.T) {
	fullPayload := func(truncated, withResource bool) map[string]any {
		button := compactNode("n2", "button", nil, []string{"保存"},
			[]string{"tap"}, nil)
		if withResource {
			button["resource"] = "id/save"
		}
		if truncated {
			button["truncated"] = true
		}
		root := compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil,
			[]any{button})
		return map[string]any{
			"operation_id": "P4821_1",
			"observation": map[string]any{
				"status": observationComplete,
				"id":     "O4821_1",
				"tree": map[string]any{
					"format": treeFull, "scope": "reported_visible_with_context",
					"view": "compact", "root": root,
				},
			},
		}
	}
	fullFrame := func(line string) string {
		return "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n" + line +
			"end tree\nend result\n"
	}
	withResourceLine := " n2 button \"保存\" resource=\"id/save\" truncated=true\n"
	bareLine := " n2 button \"保存\" truncated=true\n"

	t.Run("canonical true fact passes", func(t *testing.T) {
		for _, testCase := range []struct {
			name         string
			line         string
			withResource bool
		}{
			{name: "after resource", line: withResourceLine, withResource: true},
			{name: "without resource", line: bareLine},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				if _, failure := project(bothModeResult(t, fullFrame(testCase.line),
					fullPayload(true, testCase.withResource)), resultModeBoth); failure != nil {
					t.Fatalf("canonical truncated body rejected: %s %v",
						failure.reason, failure.fields)
				}
			})
		}
	})

	t.Run("text omits the true fact", func(t *testing.T) {
		line := " n2 button \"保存\" resource=\"id/save\"\n"
		if _, failure := project(bothModeResult(t, fullFrame(line),
			fullPayload(true, true)), resultModeBoth); failure == nil ||
			failure.reason != "both_mode_tree_body_mismatch" {
			t.Fatalf("failure = %v, want both_mode_tree_body_mismatch", failure)
		}
	})

	t.Run("structured omits the true fact", func(t *testing.T) {
		if _, failure := project(bothModeResult(t, fullFrame(withResourceLine),
			fullPayload(false, true)), resultModeBoth); failure == nil ||
			failure.reason != "both_mode_tree_body_mismatch" {
			t.Fatalf("failure = %v, want both_mode_tree_body_mismatch", failure)
		}
	})

	t.Run("text writes the forbidden default", func(t *testing.T) {
		line := " n2 button \"保存\" resource=\"id/save\" truncated=false\n"
		if _, failure := project(bothModeResult(t, fullFrame(line),
			fullPayload(true, true)), resultModeBoth); failure == nil ||
			failure.reason != "text_tree_flag_default" {
			t.Fatalf("failure = %v, want text_tree_flag_default", failure)
		}
	})

	row := map[string]any{"ref": "n2", "role": "view", "resource": "id/save", "truncated": true}
	payload := map[string]any{"observation": map[string]any{
		"status": observationComplete, "id": "O4821_2",
		"tree": map[string]any{"format": treeDelta, "base": "O4821_1", "view": "compact",
			"updates": []any{row, map[string]any{"ref": "n3", "role": "view"}}},
	}}
	text := v8DeltaText("updates\n n2 resource=\"id/save\" truncated=true\n n3\n")
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure != nil {
		t.Fatal(failure)
	}
	for _, drift := range []string{strings.Replace(text, " truncated=true", "", 1), strings.Replace(text, " n3\n", " n3 truncated=true\n", 1)} {
		if _, failure := project(bothModeResult(t, drift, payload), resultModeBoth); failure == nil || failure.reason != "both_mode_tree_body_mismatch" {
			t.Fatalf("text truncation drift=%v", failure)
		}
	}
	delete(row, "truncated")
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure == nil || failure.reason != "both_mode_tree_body_mismatch" {
		t.Fatalf("structured truncation drift=%v", failure)
	}
}

// TestBothModeComparesTreeJSONFallbackAsWholeObject pins the documented fallback
// path: when the tree member cannot be written as a readable block the projection
// writes the complete object through json v1, and both mode then compares that whole
// tree object - the same value passes, any drift is rejected. No body gate runs, so
// the fallback is never reported as an unrenderable block.
func TestBothModeComparesTreeJSONFallbackAsWholeObject(t *testing.T) {
	tree := map[string]any{
		"format": treeFull, "scope": "reported_visible_with_context",
		"view": "compact",
		"root": compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil,
			[]any{compactNode("n2", "button", nil, []string{"保存"},
				[]string{"tap"}, nil)}),
	}
	payload := map[string]any{
		"operation_id": "P4821_1",
		"observation": map[string]any{
			"status": observationComplete, "id": "O4821_1", "tree": tree,
		},
	}
	treeFallback := "result v4 ok op=P4821_1\nobs O4821_1\n" +
		"json v1 path=\"/observation/tree\" value=" +
		`{"format":"full","scope":"reported_visible_with_context","view":"compact",` +
		`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400],"label":[],"actions":[],` +
		`"children":[{"ref":"n2","role":"button","label":["保存"],` +
		`"actions":["tap"],"children":[],"enabled":true,"focused":false,"selected":false,` +
		`"protected":false,"checked":false}],"enabled":true,"focused":false,` +
		`"selected":false,"protected":false,"checked":false}}` + "\nend result\n"
	if _, failure := project(bothModeResult(t, treeFallback, payload), resultModeBoth); failure != nil {
		t.Fatalf("matching tree fallback rejected: %s %v", failure.reason, failure.fields)
	}

	drifted := strings.Replace(treeFallback, `"label":["保存"]`, `"label":["取消"]`, 1)
	if drifted == treeFallback {
		t.Fatal("fallback fixture was not found for the drift")
	}
	if _, failure := project(bothModeResult(t, drifted, payload), resultModeBoth); failure == nil ||
		failure.reason != "both_mode_object_mismatch" {
		t.Fatalf("failure = %v, want both_mode_object_mismatch", failure)
	}

	// A fallback that carries a tree but drops part of it (here the child node) is
	// still a whole-object difference, so the reduced header comparison cannot hide
	// it.
	partial := strings.Replace(treeFallback,
		`,"children":[{"ref":"n2","role":"button","label":["保存"],`+
			`"actions":["tap"],"children":[],"enabled":true,"focused":false,"selected":false,`+
			`"protected":false,"checked":false}]`, `,"children":[]`, 1)
	if partial == treeFallback {
		t.Fatal("fallback fixture body was not found for the partial variant")
	}
	if _, failure := project(bothModeResult(t, partial, payload), resultModeBoth); failure == nil ||
		failure.reason != "both_mode_object_mismatch" {
		t.Fatalf("partial fallback = %v, want both_mode_object_mismatch", failure)
	}
}

// TestBothModeComparesLegacyChainBody proves a legal legacy definition passes the
// body comparison in both spellings: the explicit chain form is compared as it is,
// and the anonymous default-view shorthand is normalized line by line into the
// explicit form instead of exempting the whole tree. A shorthand that disagrees with
// the structured refs is still a mismatch.
func TestBothModeComparesLegacyChainBody(t *testing.T) {
	explicitChain := map[string]any{
		"chain": []any{"n2", "n3"}, "role": "group",
		"label": []any{"分组"}, "actions": []any{},
		"children": []any{}, "enabled": true, "focused": false, "selected": false,
		"protected": false, "checked": false,
	}
	anonymousChain := map[string]any{
		"chain": []any{"n2", "n3"}, "role": "view",
		"label": []any{}, "actions": []any{}, "children": []any{},
		"enabled": true, "focused": false, "selected": false,
		"protected": false, "checked": false,
	}
	fullPayload := func(chain map[string]any) map[string]any {
		root := compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, []any{chain})
		return map[string]any{
			"operation_id": "P4821_3",
			"observation": map[string]any{
				"status": observationComplete,
				"id":     "O4821_3",
				"tree": map[string]any{
					"format": treeFull, "scope": "reported_visible_with_context",
					"view": "compact", "root": root,
				},
			},
		}
	}
	frame := "result v4 ok op=P4821_3\nobs O4821_3\n\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\n%s\nend tree\nend result\n"

	explicit := "result v4 ok op=P4821_3\nobs O4821_3\n\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\n chain [n2 n3] group \"分组\"\n" +
		"end tree\nend result\n"
	if _, failure := project(bothModeResult(t, explicit, fullPayload(explicitChain)),
		resultModeBoth); failure != nil {
		t.Fatalf("explicit legacy chain body rejected: %s %v", failure.reason, failure.fields)
	}

	shorthand := fmt.Sprintf(frame, " [n2 n3]")
	if _, failure := project(bothModeResult(t, shorthand, fullPayload(anonymousChain)),
		resultModeBoth); failure != nil {
		t.Fatalf("normalized shorthand body rejected: %s %v", failure.reason, failure.fields)
	}

	driftedShorthand := fmt.Sprintf(frame, " [n2 n4]")
	if _, failure := project(bothModeResult(t, driftedShorthand, fullPayload(anonymousChain)),
		resultModeBoth); failure == nil ||
		failure.reason != "both_mode_tree_body_mismatch" {
		t.Fatalf("failure = %v, want both_mode_tree_body_mismatch", failure)
	}
}

// TestBothModeFailsClosedOnUnrenderableStructuredTree pins the closed half of the
// body gate: once a readable tree v8 block exists, a structured tree the canonical
// encoder cannot spell is the drift the gate exists to reject - it is never read as
// "nothing to compare". This is the original silent-pass reproduction: a fabricated
// body next to a header-only structured tree.
func TestBothModeFailsClosedOnUnrenderableStructuredTree(t *testing.T) {
	fullFrame := func(text string, tree map[string]any) map[string]any {
		observation := map[string]any{
			"status": observationComplete, "id": "O4821_1",
		}
		if tree != nil {
			observation["tree"] = tree
		}
		return map[string]any{"operation_id": "P4821_1", "observation": observation}
	}
	fullText := "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button \"伪造\"\n" +
		"end tree\nend result\n"

	cases := []struct {
		name  string
		tree  map[string]any
		cause string
	}{
		{
			name: "header only full tree",
			tree: map[string]any{
				"format": treeFull, "scope": "reported_visible_with_context",
				"view": "compact",
			},
			cause: "decode_invalid",
		},
		{
			name: "illegal structured ref",
			tree: map[string]any{
				"format": treeFull, "scope": "reported_visible_with_context",
				"view": "compact",
				"root": map[string]any{
					"ref": "bad ref", "role": "root", "bounds": []any{0, 0, 1080, 2400},
					"label": []any{}, "actions": []any{}, "children": []any{},
				},
			},
			cause: "decode_invalid",
		},
		{
			name: "ordinary node still carries a center point",
			tree: map[string]any{
				"format": treeFull, "scope": "reported_visible_with_context", "view": "compact",
				"root": compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, []any{
					compactNode("n2", "button", []any{540, 120}, []string{"伪造"}, []string{"tap"}, nil),
				}),
			},
			cause: "decode_invalid",
		},
		{
			name: "root carries the wrong geometry form",
			tree: map[string]any{
				"format": treeFull, "scope": "reported_visible_with_context",
				"view": "compact",
				"root": compactNode("n1", "root", []any{540, 1200}, nil, nil, nil),
			},
			cause: "decode_invalid",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, failure := project(bothModeResult(t, fullText, fullFrame(fullText, testCase.tree)),
				resultModeBoth)
			if failure == nil || failure.reason != "both_mode_tree_body_unrenderable" {
				t.Fatalf("failure = %v, want both_mode_tree_body_unrenderable", failure)
			}
			if !strings.Contains(strings.Join(failure.fields, " "), "cause="+testCase.cause) {
				t.Fatalf("fields = %v, want cause=%s", failure.fields, testCase.cause)
			}
		})
	}

	// A non-compact structured view and a missing structured tree are refused one
	// gate earlier by the object comparison, so they can never be read as "nothing
	// to compare" either.
	earlierGates := []struct {
		name string
		tree map[string]any
	}{
		{
			name: "non compact structured view",
			tree: map[string]any{
				"format": treeFull, "scope": "reported_visible_with_context",
				"view": "detailed",
				"root": compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, nil),
			},
		},
		{name: "missing structured tree", tree: nil},
	}
	for _, testCase := range earlierGates {
		t.Run(testCase.name, func(t *testing.T) {
			_, failure := project(bothModeResult(t, fullText, fullFrame(fullText, testCase.tree)),
				resultModeBoth)
			if failure == nil {
				t.Fatal("unstructured tree was accepted")
			}
		})
	}
}

func TestObservationChangesAcrossModes(t *testing.T) {
	const header = "result v4 ok op=P4821_1\nobs O4821_1"
	const full = "\n\ntree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	newObservation := func() map[string]any {
		return map[string]any{
			"status": observationComplete, "id": "O4821_1",
			"tree": map[string]any{
				"format": treeFull, "scope": "reported_visible_with_context", "view": "compact",
				"root": compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, nil),
			},
		}
	}
	payload := func(observation map[string]any) map[string]any {
		return map[string]any{"operation_id": "P4821_1", "observation": observation}
	}
	assertProjection := func(t *testing.T, result *sdk.CallToolResult, mode, want string) {
		t.Helper()
		_, failure := project(result, mode)
		if want == "" && failure == nil || failure != nil && failure.reason == want {
			return
		}
		t.Fatalf("%s projection failure = %v, want %q", mode, failure, want)
	}

	for _, member := range []struct{ key, value string }{
		{"tree_change", "detail_only"},
		{"visual_change", "major"},
	} {
		t.Run(member.key, func(t *testing.T) {
			observation := newObservation()
			result := &sdk.CallToolResult{Content: []sdk.Content{}, StructuredContent: payload(observation)}
			for _, test := range []struct {
				value  any
				suffix string
			}{{member.value, ""}, {"invalid", "_invalid"}, {"", "_invalid"}, {nil, "_unexpected"}, {42, "_unexpected"}} {
				observation[member.key] = test.value
				want := ""
				if test.suffix != "" {
					want = "observation_" + member.key + test.suffix
				}
				assertProjection(t, result, resultModeStructured, want)
			}
			delete(observation, "tree")
			observation[member.key] = member.value
			want := "observation_" + member.key + "_without_tree"
			for _, status := range []string{"failed", "partial"} {
				observation["status"] = status
				assertProjection(t, result, resultModeStructured, want)
				line := header + " status=" + status + " " + member.key + "=" + member.value
				textResult := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: line + "\nend result\n"}}}
				assertProjection(t, textResult, resultModeText, want)
			}
		})
	}

	t.Run("both channels must agree", func(t *testing.T) {
		observation := newObservation()
		observation["tree_change"], observation["visual_change"] = "detail_only", "minor"
		const columns = " tree_change=detail_only visual_change=minor"
		for _, test := range []struct{ columns, want string }{
			{columns, ""},
			{" tree_change=unchanged visual_change=minor", "both_mode_object_mismatch"},
			{" tree_change=detail_only visual_change=major", "both_mode_object_mismatch"},
			{" tree_change=detail_only", "both_mode_object_mismatch"},
			{" visual_change=minor", "both_mode_object_mismatch"},
		} {
			result := &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: header + test.columns + full}},
				StructuredContent: payload(observation),
			}
			assertProjection(t, result, resultModeBoth, test.want)
		}
	})

	for _, key := range []string{"visual", "hint"} {
		t.Run("retired "+key, func(t *testing.T) {
			observation := newObservation()
			result := &sdk.CallToolResult{Content: []sdk.Content{}, StructuredContent: payload(observation)}
			want := "observation_" + key + "_removed"
			for _, value := range []any{"loading", nil} {
				observation[key] = value
				assertProjection(t, result, resultModeStructured, want)
			}
			text := header + "\njson v1 path=\"/observation/" + key + "\" value=null" + full
			assertProjection(t, &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}, resultModeText, want)
			assertProjection(t, bothModeResult(t, text, payload(observation)), resultModeBoth, want)
		})
	}

	t.Run("extensions and node hint", func(t *testing.T) {
		observation := newObservation()
		observation["future"] = map[string]any{"visual": nil, "hint": "nested"}
		observation["tree"].(map[string]any)["root"].(map[string]any)["hint"] = "Search"
		text := header + "\njson v1 path=\"/observation/future\" value={\"visual\":null,\"hint\":\"nested\"}" +
			strings.Replace(full, "1080,2400", "1080,2400 hint=\"Search\"", 1)
		assertProjection(t, bothModeResult(t, text, payload(observation)), resultModeBoth, "")
	})

	t.Run("visual change independent of image", func(t *testing.T) {
		for _, imageError := range []string{"", "\nobs.image.error image_capture_failed \"unavailable\""} {
			text := header + " visual_change=unknown\nobs.image 2x3" + imageError + full
			result := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}
			assertProjection(t, result, resultModeText, "")
		}
	})
}

func TestProbeActRejectsInvalidStructuredVisualChange(t *testing.T) {
	adapter := newFakeAdapter()
	adapter.resultMode = resultModeStructured
	adapter.visualChange = "loading"
	session := startFakeAdapter(t, adapter)
	var output bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	runner := &probe{reporter: newReporter(&output), session: session, resultMode: resultModeStructured}
	if runner.actCheck(ctx, "O4821_1") {
		t.Fatalf("impossible structured visual passed:\n%s", output.String())
	}
	if !strings.Contains(output.String(), "observation_visual_change_invalid") {
		t.Fatalf("invalid structured visual was not attributed:\n%s", output.String())
	}
}

// TestFakeAdapterTreeBodyGateIsLive proves the body comparison is actually reached
// on the fake adapter's complete-tree payload shape, and that a one-pixel drift in
// the readable body is reported as a mismatch instead of passing silently.
func TestFakeAdapterTreeBodyGateIsLive(t *testing.T) {
	adapter := newFakeAdapter()
	payload := map[string]any{
		"operation_id": "P4821_1",
		"observation":  adapter.observation("O4821_1", "P4821_1", 1, false),
	}
	original := adapter.result(payload, "")
	if len(original.Content) != 1 {
		t.Fatalf("fake result content = %d", len(original.Content))
	}
	text, ok := original.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("fake result content is %T", original.Content[0])
	}
	if _, failure := project(original, resultModeBoth); failure != nil {
		t.Fatalf("fake adapter frame rejected: %s %v", failure.reason, failure.fields)
	}
	if !strings.Contains(text.Text, "n1 root 0,0,1080,2400") {
		t.Fatalf("fake frame lacks the canonical root body:\n%s", text.Text)
	}
	drifted := strings.Replace(text.Text, "n1 root 0,0,1080,2400",
		"n1 root 0,0,1080,2399", 1)
	if drifted == text.Text {
		t.Fatal("fake frame body was not found for the drift")
	}
	corrupted := &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: drifted}},
		StructuredContent: payload,
	}
	if _, failure := project(corrupted, resultModeBoth); failure == nil ||
		failure.reason != "both_mode_tree_body_mismatch" {
		t.Fatalf("failure = %v, want both_mode_tree_body_mismatch", failure)
	}
}

func TestV8EmptyDeltaFallbackNeverHidesUpdates(t *testing.T) {
	text := `result v4 ok
obs O4821_2
json v1 path="/observation/tree" value={"format":"delta","base":"O4821_1","view":"compact"}
end result
`
	tree := map[string]any{"format": treeDelta, "base": "O4821_1", "view": "compact"}
	payload := map[string]any{"observation": map[string]any{"status": observationComplete, "id": "O4821_2", "tree": tree}}
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure != nil {
		t.Fatal(failure)
	}
	tree["updates"] = []any{map[string]any{"ref": "n2", "role": "button", "actions": []any{"tap"}}}
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure == nil {
		t.Fatal("empty fallback concealed a nonempty structured delta")
	}
	delete(tree, "updates")
	tree["set"] = map[string]any{}
	old := strings.Replace(text, `"view":"compact"`, `"view":"compact","set":{}`, 1)
	if _, failure := project(bothModeResult(t, old, payload), resultModeBoth); failure == nil {
		t.Fatal("legacy delta fields accepted in JSON fallback")
	}
}
