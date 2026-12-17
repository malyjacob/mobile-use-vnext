package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
)

// TestDiscoverySchemaStructureBaseline freezes the catalog after
// stripping only Schema descriptions. Array order and read-only hints are part
// of the digest, as are defaults and every other Schema keyword.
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
		structure = append(structure, toolStructure{tool.Name, schema, tool.ReadOnlyHint})
	}
	wire, err := json.Marshal(structure)
	if err != nil {
		t.Fatal(err)
	}
	const baseline = "1b54071122fcff77d1651a902abf2a2e351284e93b00f5e5b52a3bc568487f5e"
	if got := fmt.Sprintf("%x", sha256.Sum256(wire)); got != baseline {
		t.Fatalf("catalog structure digest = %s, want %s", got, baseline)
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
