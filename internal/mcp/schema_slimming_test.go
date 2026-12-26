package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Per-tool SHA-256 of the description-free schemas. Thirteen tools remain
// identical to the 8053230 structure; act is pinned at the V2 structure with
// seven operation branches and the single-layer {ref,x,y} selectors.
// Compare to these fixed sources even when publishing a new catalog digest.
var workflowSchemaBaseline = map[string]string{
	"start":     "d746974fa9afd5e951f76f9af38954b0ad7f436f2120dc974da65e5ee39f856f",
	"status":    "fc1c211f28264125975b57d4dce3a063636e2b6bc39ad4a5df96a9c5dff5e993",
	"observe":   "bfd1cdeb3f2a5f511977cb130c0574ee6877f10d054e1085f8ab7487d02aae40",
	"snap":      "3bccdb46d641a32bc53e9cf556c3641f3dc3b1ce20e04739ac458a7a38900c9a",
	"wait_for":  "b00565a5e657b892856938de619a93b812db64d8c6e13499dcf8c04eaefbf446",
	"act":       "37339bf0d05d1a9a727bdea50239bcdebd8658ff71c1fb515df898b9627007a1",
	"inspect":   "27a5ad9611767269da16193fc7194e1588f0f898f4e83c9a6fe6f7dd8a440a35",
	"keepalive": "35889d08c9493a83a50cb44c2848d1198f69ec0ae2b1233fc3c8cfb97b1b0970",
	"end":       "e52c67a84a90a1c59f0518503733e6848e9564e05b5eaac53ccfa3b10f938e6e",
	"app":       "9aad18147bb1d502337cd4fdc7c28e9ee1ee80de1cb187c539d911e042128c78",
	"notify":    "bcadc55747f883878e414e82bcc4476225992141430f94d883dc5025c3ad8fe6",
	"shell":     "2573bf6398d116e46b6f5946c8f169dd051babf617e243fbdf77ff55d8cd6c46",
	"diagnose":  "fc1c211f28264125975b57d4dce3a063636e2b6bc39ad4a5df96a9c5dff5e993",
	"watch":     "143f95a3ca54c0d073e2ff0cce10ca33f699ba94ea2d5af946446e5377c4fabd",
}

// The string and array alternatives are disjoint. Normalize just this key
// for the old digest, without hiding a second keyword or mutating the catalog.
func matchesWorkflowSchema(t *testing.T, name string, schema map[string]any) bool {
	t.Helper()
	if name == "snap" {
		props, _ := schema["properties"].(map[string]any)
		region, _ := props["region"].(map[string]any)
		union, ok := region["anyOf"]
		if _, old := region["oneOf"]; !ok || old {
			return false
		}
		region["oneOf"] = union
		delete(region, "anyOf")
		defer func() {
			region["anyOf"] = union
			delete(region, "oneOf")
		}()
	}
	wire, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(wire)) == workflowSchemaBaseline[name]
}

// Also freeze the new structure as published, including tool order and hints.
func TestDiscoverySchemaStructureBaseline(t *testing.T) {
	type toolStructure struct {
		Name         string
		Schema       map[string]any
		ReadOnlyHint bool
	}
	snapshot := CatalogSnapshot()
	structure := make([]toolStructure, 0, len(snapshot))
	for _, tool := range snapshot {
		var schema map[string]any
		if err := json.Unmarshal(tool.Schema, &schema); err != nil {
			t.Fatalf("%s: decode schema: %v", tool.Name, err)
		}
		if _, exists := schema["description"]; exists {
			t.Errorf("%s: root schema repeats the tool description", tool.Name)
		}
		stripDiscoverySchemaDescriptions(schema)
		if !matchesWorkflowSchema(t, tool.Name, schema) {
			t.Errorf("%s: structure differs from the pinned baseline (13 tools at 8053230; act at V2 7-branch)", tool.Name)
		}
		structure = append(structure, toolStructure{tool.Name, schema, tool.ReadOnlyHint})
	}
	wire, err := json.Marshal(structure)
	if err != nil {
		t.Fatal(err)
	}
	const baseline = "28c39406ee2b042d1db1f1960178c8be0e3657edd6e53a9070cec8706ec30573"
	if got := fmt.Sprintf("%x", sha256.Sum256(wire)); got != baseline {
		t.Fatalf("catalog structure digest = %s, want %s", got, baseline)
	}
}

// Damage canonical JSON after removing annotations so phrasing and layout have
// no effect on these controls. Include a change outside the permitted path.
func TestWorkflowSchemaRejectsDrift(t *testing.T) {
	for _, tc := range []struct{ tool, from, to string }{
		{"snap", `"anyOf":`, `"oneOf":`},
		{"snap", `"top",`, ``},
		{"snap", `"middle",`, ``},
		{"snap", `,"bottom"`, ``},
		{"snap", `"integer"`, `"number"`},
		{"snap", `"minItems":4`, `"minItems":3`},
		{"snap", `"maxItems":4`, `"maxItems":5`},
		{"app", `"anyOf":`, `"oneOf":`},
		{"act", `"enum":["tap","long_press"]`, `"enum":["tap"]`},
		{"act", `"additionalProperties":false,"properties":{"x":{"minimum":0,"type":"integer"},"y":{"minimum":0,"type":"integer"}},"required":["x","y"],"type":"object"},"type":{"enum":["double_tap"]`,
			`"additionalProperties":true,"properties":{"x":{"minimum":0,"type":"integer"},"y":{"minimum":0,"type":"integer"}},"required":[],"type":"object"},"type":{"enum":["double_tap"]`},
		{"act", `"bubble":{"type":"boolean"},"target":{"additionalProperties":false`, `"bubble":{"type":"boolean"},"target":{"additionalProperties":true`},
		{"act", `"bubble":{"type":"boolean"},"target":{"additionalProperties":false,"minProperties":1`, `"bubble":{"type":"boolean"},"target":{"additionalProperties":false,"minProperties":0`},
	} {
		var schema map[string]any
		if err := json.Unmarshal(testDefinitionByName(t, tc.tool).schema, &schema); err != nil {
			t.Fatal(err)
		}
		stripDiscoverySchemaDescriptions(schema)
		wire, err := json.Marshal(schema)
		if err != nil {
			t.Fatal(err)
		}
		original := string(wire)
		if strings.Count(original, tc.from) != 1 {
			t.Fatalf("%s: expected one %s to mutate", tc.tool, tc.from)
		}
		var changed map[string]any
		if err := json.Unmarshal([]byte(strings.Replace(original, tc.from, tc.to, 1)), &changed); err != nil {
			t.Fatal(err)
		}
		if matchesWorkflowSchema(t, tc.tool, changed) {
			t.Errorf("%s: replacing %s with %s escaped structure guard", tc.tool, tc.from, tc.to)
		}
	}
}

// Only discard annotations, including those under anyOf, items and not.
// The properties map contains names, which must survive even for "description".
func stripDiscoverySchemaDescriptions(node any) {
	switch value := node.(type) {
	case map[string]any:
		delete(value, "description")
		for key, child := range value {
			if key == "properties" {
				properties, _ := child.(map[string]any)
				for _, property := range properties {
					stripDiscoverySchemaDescriptions(property)
				}
				continue
			}
			stripDiscoverySchemaDescriptions(child)
		}
	case []any:
		for _, child := range value {
			stripDiscoverySchemaDescriptions(child)
		}
	}
}

func TestStripSchemaAnnotations(t *testing.T) {
	const base = `{"anyOf":[{"properties":{"description":{"type":"string"},"keys":{"items":{"type":"string","description":"hint"}}},"not":{"description":"hint","required":["x"]}}]}`
	var schema map[string]any
	if err := json.Unmarshal([]byte(base), &schema); err != nil {
		t.Fatal(err)
	}
	stripDiscoverySchemaDescriptions(schema)
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"anyOf":[{"not":{"required":["x"]},"properties":{"description":{"type":"string"},"keys":{"items":{"type":"string"}}}}]}`
	if string(raw) != want {
		t.Fatalf("unexpected stripped structure %s", raw)
	}
}
