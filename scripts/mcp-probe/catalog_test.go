package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	mcpsource "github.com/malyjacob/mobile-use-vnext/internal/mcp"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func sourceCatalogTools(t *testing.T) []*sdk.Tool {
	t.Helper()
	snapshot := mcpsource.CatalogSnapshot()
	tools := make([]*sdk.Tool, 0, len(snapshot))
	for _, tool := range snapshot {
		entry := &sdk.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: jsontext.Value(bytes.Clone(tool.Schema)),
		}
		if tool.ReadOnlyHint {
			entry.Annotations = &sdk.ToolAnnotations{ReadOnlyHint: true}
		}
		tools = append(tools, entry)
	}
	return tools
}

func TestSourceCatalogIsFrozenFourteen(t *testing.T) {
	if count := mcpsource.ToolCount(); count != 14 || count != len(toolNames) {
		t.Fatalf("tool count = %d, probe = %d, want 14", count, len(toolNames))
	}
	snapshot := mcpsource.CatalogSnapshot()
	if len(snapshot) != len(toolNames) {
		t.Fatalf("snapshot length = %d", len(snapshot))
	}
	seen := make(map[string]bool, len(snapshot))
	for _, tool := range snapshot {
		if seen[tool.Name] {
			t.Fatalf("snapshot has duplicate tool %q", tool.Name)
		}
		seen[tool.Name] = true
		if !containsString(toolNames, tool.Name) {
			t.Fatalf("snapshot has unexpected tool %q", tool.Name)
		}
	}
	for _, wanted := range toolNames {
		if !seen[wanted] {
			t.Fatalf("snapshot is missing tool %q", wanted)
		}
	}
	for _, legacy := range legacyToolNames {
		if containsString(toolNames, legacy) {
			t.Fatalf("probe expectation still lists legacy tool %q", legacy)
		}
	}
}

func TestCheckLiveCatalog(t *testing.T) {
	t.Run("source catalog passes", func(t *testing.T) {
		if failure := checkLiveCatalog(sourceCatalogTools(t)); failure != nil {
			t.Fatalf("source catalog rejected: %s %v", failure.reason, failure.fields)
		}
	})
	t.Run("semantic schema order", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		var schema map[string]any
		if err := json.Unmarshal([]byte(mcpsource.CatalogSnapshot()[0].Schema), &schema); err != nil {
			t.Fatal(err)
		}
		tools[0].InputSchema = schema
		if failure := checkLiveCatalog(tools); failure != nil {
			t.Fatalf("re-serialized schema rejected: %s", failure.reason)
		}
	})
	t.Run("legacy tool present", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		tools[7].Name = "apps"
		if failure := checkLiveCatalog(tools); failure == nil || failure.reason != "legacy_tool_present" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("count mismatch", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		if failure := checkLiveCatalog(tools[:len(tools)-1]); failure == nil ||
			failure.reason != "catalog_size_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("name order is irrelevant", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		// The SDK may return a different order than the source catalog, including
		// a fully sorted one. The live/source comparison must not depend on it.
		sort.SliceStable(tools, func(left, right int) bool {
			return tools[left].Name < tools[right].Name
		})
		if failure := checkLiveCatalog(tools); failure != nil {
			t.Fatalf("sorted tools/list rejected: %s", failure.reason)
		}
		reverse := func(values []*sdk.Tool) {
			for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
				values[left], values[right] = values[right], values[left]
			}
		}
		reverse(tools)
		if failure := checkLiveCatalog(tools); failure != nil {
			t.Fatalf("reversed tools/list rejected: %s", failure.reason)
		}
	})
	t.Run("missing name", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		tools[0].Name = "act"
		if failure := checkLiveCatalog(tools); failure == nil ||
			failure.reason != "catalog_name_duplicate" && failure.reason != "catalog_name_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("unexpected name", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		tools[0].Name = "legacy_extra"
		if failure := checkLiveCatalog(tools); failure == nil ||
			failure.reason != "catalog_name_unexpected" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("hidden result term in live description", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		tools[2].Description += " QUALITY"
		if failure := checkLiveCatalog(tools); failure == nil ||
			failure.reason != "catalog_description_hidden_result_term" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("hidden result term in live schema", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		tools[2].InputSchema = map[string]any{
			"type": "object", "properties": map[string]any{
				"flag": map[string]string{"type": "boolean", "description": "观察质量"},
			},
		}
		if failure := checkLiveCatalog(tools); failure == nil ||
			failure.reason != "catalog_schema_hidden_result_term" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("description mismatch", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		tools[2].Description += " drift"
		if failure := checkLiveCatalog(tools); failure == nil ||
			failure.reason != "catalog_description_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("schema mismatch", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		var schema map[string]any
		if err := json.Unmarshal([]byte(mcpsource.CatalogSnapshot()[3].Schema), &schema); err != nil {
			t.Fatal(err)
		}
		schema["additionalProperties"] = true
		tools[3].InputSchema = schema
		if failure := checkLiveCatalog(tools); failure == nil ||
			failure.reason != "catalog_schema_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
}

func TestCheckLiveCatalogReadOnlyHints(t *testing.T) {
	for _, test := range []struct {
		name        string
		annotations *sdk.ToolAnnotations
	}{
		{name: "status"},
		{name: "act", annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			tools := sourceCatalogTools(t)
			for _, tool := range tools {
				if tool.Name == test.name {
					tool.Annotations = test.annotations
				}
			}
			if failure := checkLiveCatalog(tools); failure == nil ||
				failure.reason != "read_only_annotation_mismatch" ||
				len(failure.fields) != 1 || failure.fields[0] != field("tool", test.name) {
				t.Fatalf("failure = %v, want read-only annotation mismatch for %s", failure, test.name)
			}
		})
	}
}

func actToolFrom(t *testing.T, tools []*sdk.Tool) *sdk.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == "act" {
			return tool
		}
	}
	t.Fatal("act tool missing")
	return nil
}

// actOperationDocument decodes the act schema into mutable generic JSON.
func actOperationDocument(t *testing.T, act *sdk.Tool) (map[string]any, map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(act.InputSchema)
	if err != nil {
		t.Fatalf("act schema: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("act schema: %v", err)
	}
	properties, ok := document["properties"].(map[string]any)
	if !ok {
		t.Fatal("act properties missing")
	}
	operation, ok := properties["operation"].(map[string]any)
	if !ok {
		t.Fatal("act operation missing")
	}
	return document, operation
}

func actBranchProperties(t *testing.T, act *sdk.Tool, kind string) (map[string]any, map[string]any) {
	t.Helper()
	doc, operation := actOperationDocument(t, act)
	raw, ok := operation["anyOf"].([]any)
	if !ok {
		t.Fatal("act operation anyOf missing")
	}
	for _, value := range raw {
		branch, ok := value.(map[string]any)
		if !ok {
			continue
		}
		discriminator, found := schemaProperty(branch, "type")
		if !found || !containsString(schemaEnumStrings(discriminator["enum"]), kind) {
			continue
		}
		properties, ok := branch["properties"].(map[string]any)
		if !ok {
			t.Fatalf("act branch %q properties missing", kind)
		}
		return doc, properties
	}
	t.Fatalf("act branch %q missing", kind)
	return nil, nil
}

// Exercise the focused checks directly, without the live/source equality gate.
func TestActBranchMutations(t *testing.T) {
	cases := []struct {
		name, kind string
		change     func(map[string]any)
	}{
		{"old shared shape", "", func(op map[string]any) { delete(op, "anyOf"); op["properties"] = map[string]any{} }},
		{"missing branch", "", func(op map[string]any) { op["anyOf"] = op["anyOf"].([]any)[:6] }},
		{"duplicate type", "pinch", func(b map[string]any) { p, _ := schemaProperty(b, "type"); p["enum"] = []any{"scroll"} }},
		{"unknown type", "pinch", func(b map[string]any) { p, _ := schemaProperty(b, "type"); p["enum"] = []any{"drag"} }},
		{"open branch", "key", func(b map[string]any) { b["additionalProperties"] = true }},
		{"missing container", "scroll", func(b map[string]any) { delete(b["properties"].(map[string]any), "container") }},
		{"scroll tiers", "scroll", func(b map[string]any) { p, _ := schemaProperty(b, "amount"); p["enum"] = []any{"small", "normal"} }},
		{"pinch tiers", "pinch", func(b map[string]any) {
			p, _ := schemaProperty(b, "amount")
			p["enum"] = []any{"step", "half", "page", "full"}
		}},
		{"wrong scroll default", "scroll", func(b map[string]any) { p, _ := schemaProperty(b, "amount"); p["default"] = "step" }},
		{"wrong pinch default", "pinch", func(b map[string]any) { p, _ := schemaProperty(b, "amount"); p["default"] = "small" }},
		{"scroll direction", "scroll", func(b map[string]any) {
			p, _ := schemaProperty(b, "direction")
			p["enum"] = []any{"expand", "contract"}
		}},
		{"pinch direction", "pinch", func(b map[string]any) { p, _ := schemaProperty(b, "direction"); p["enum"] = []any{"up", "down"} }},
		{"pinch missing direction", "pinch", func(b map[string]any) { b["required"] = []any{"type", "target"} }},
		{"open coordinates", "double_tap", func(b map[string]any) { p, _ := schemaProperty(b, "target"); p["additionalProperties"] = true }},
		{"pinch missing x", "pinch", func(b map[string]any) { p, _ := schemaProperty(b, "target"); p["required"] = []any{"y"} }},
		{"double tap amount", "double_tap", func(b map[string]any) { b["properties"].(map[string]any)["amount"] = map[string]any{} }},
		{"text selector missing minProperties", "text", func(b map[string]any) { p, _ := schemaProperty(b, "target"); delete(p, "minProperties") }},
		{"swipe duration", "swipe", func(b map[string]any) { p, _ := schemaProperty(b, "duration_ms"); p["minimum"] = float64(10) }},
		{"coordinates with bubble", "tap", func(b map[string]any) { delete(b, "not") }},
		{"submit_ref without auto_submit", "text", func(b map[string]any) { delete(b, "if"); delete(b, "then") }},
		{"text then uses const", "text", func(b map[string]any) {
			then := b["then"].(map[string]any)
			props := then["properties"].(map[string]any)
			props["auto_submit"] = map[string]any{"const": true}
		}},
		{"home modifiers", "key", func(b map[string]any) { delete(b, "not") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			act := actToolFrom(t, sourceCatalogTools(t))
			doc, op := actOperationDocument(t, act)
			branches, err := indexActBranches(op)
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind == "" {
				tc.change(op)
			} else {
				tc.change(branches[tc.kind])
			}
			act.InputSchema = doc
			if checkActSchemas(act) == nil {
				t.Fatal("invalid schema accepted")
			}
		})
	}
}

// TestActOperationSevenBranchesV2 pins the merged operation branch list: one
// shared tap/long_press branch in that exact discriminator order, six
// single-kind branches, eight unique kinds in total, and reverse controls for
// every branch-count, order and coverage mutation.
func TestActOperationSevenBranchesV2(t *testing.T) {
	t.Run("source act schema passes", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		if failure := checkActSchemas(act); failure != nil {
			t.Fatalf("source act schema rejected: %s %v", failure.reason, failure.fields)
		}
	})
	t.Run("shared branch and order", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		_, operation := actOperationDocument(t, act)
		branches, failure := indexActBranches(operation)
		if failure != nil {
			t.Fatalf("source branches rejected: %s %v", failure.reason, failure.fields)
		}
		raw, _ := operation["anyOf"].([]any)
		if len(raw) != 7 {
			t.Fatalf("operation branches = %d, want 7", len(raw))
		}
		if reflect.ValueOf(branches["tap"]).Pointer() != reflect.ValueOf(branches["long_press"]).Pointer() {
			t.Fatal("tap and long_press must share one branch")
		}
		first, found := schemaProperty(branches["tap"], "type")
		if !found {
			t.Fatal("shared branch discriminator missing")
		}
		enum := schemaEnumStrings(first["enum"])
		if len(enum) != 2 || enum[0] != "tap" || enum[1] != "long_press" {
			t.Fatalf("shared branch enum = %v, want [tap long_press]", enum)
		}
	})
	mutations := []struct {
		name   string
		change func(operation map[string]any, branches actBranches)
	}{
		{"eight branches", func(op map[string]any, _ actBranches) {
			raw := op["anyOf"].([]any)
			op["anyOf"] = append(append([]any{}, raw...), raw[len(raw)-1])
		}},
		{"six branches", func(op map[string]any, _ actBranches) {
			op["anyOf"] = op["anyOf"].([]any)[:6]
		}},
		{"shared branch missing long_press", func(_ map[string]any, branches actBranches) {
			discriminator, _ := schemaProperty(branches["tap"], "type")
			discriminator["enum"] = []any{"tap"}
		}},
		{"shared branch reversed enum", func(_ map[string]any, branches actBranches) {
			discriminator, _ := schemaProperty(branches["tap"], "type")
			discriminator["enum"] = []any{"long_press", "tap"}
		}},
		{"shared branch third kind", func(_ map[string]any, branches actBranches) {
			discriminator, _ := schemaProperty(branches["tap"], "type")
			discriminator["enum"] = []any{"tap", "long_press", "text"}
		}},
		{"text branch mixes double_tap", func(_ map[string]any, branches actBranches) {
			discriminator, _ := schemaProperty(branches["text"], "type")
			discriminator["enum"] = []any{"text", "double_tap"}
		}},
		{"second branch duplicates double_tap", func(_ map[string]any, branches actBranches) {
			discriminator, _ := schemaProperty(branches["text"], "type")
			discriminator["enum"] = []any{"double_tap"}
		}},
		{"shared branch open", func(_ map[string]any, branches actBranches) {
			branches["tap"]["additionalProperties"] = true
		}},
		{"shared branch type not required", func(_ map[string]any, branches actBranches) {
			branches["tap"]["required"] = []any{"target"}
		}},
		{"shared branch non-string enum", func(_ map[string]any, branches actBranches) {
			discriminator, _ := schemaProperty(branches["tap"], "type")
			discriminator["enum"] = []any{"tap", float64(1)}
		}},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			act := actToolFrom(t, sourceCatalogTools(t))
			doc, operation := actOperationDocument(t, act)
			branches, failure := indexActBranches(operation)
			if failure != nil {
				t.Fatalf("source branches rejected: %s %v", failure.reason, failure.fields)
			}
			tc.change(operation, branches)
			act.InputSchema = doc
			if failure := checkActSchemas(act); failure == nil {
				t.Fatal("invalid operation schema accepted")
			}
		})
	}
}

// TestActSelectorSingleLayerMutations pins the single-layer closed {ref,x,y}
// selector and proves every loosening or nested alternative is refused by the
// focused act check. The snap.region and app.query guards stay pinned too.
func TestActSelectorSingleLayerMutations(t *testing.T) {
	selectorCases := []struct {
		name   string
		kind   string
		member string
		change func(map[string]any)
	}{
		{"tap target loses additionalProperties", "tap", "target", func(p map[string]any) { delete(p, "additionalProperties") }},
		{"long_press target opens", "long_press", "target", func(p map[string]any) { p["additionalProperties"] = true }},
		{"tap target loses minProperties", "tap", "target", func(p map[string]any) { delete(p, "minProperties") }},
		{"tap target minProperties widened", "tap", "target", func(p map[string]any) { p["minProperties"] = float64(0) }},
		{"text target gains nested anyOf", "text", "target", func(p map[string]any) {
			p["anyOf"] = []any{
				map[string]any{"type": "object", "required": []any{"ref"}, "additionalProperties": false},
				map[string]any{"type": "object", "required": []any{"x", "y"}, "additionalProperties": false},
			}
		}},
		{"text target gains required", "text", "target", func(p map[string]any) { p["required"] = []any{"ref"} }},
		{"scroll container loses minProperties", "scroll", "container", func(p map[string]any) { delete(p, "minProperties") }},
		{"scroll container loses additionalProperties", "scroll", "container", func(p map[string]any) { delete(p, "additionalProperties") }},
		{"tap target drops ref maxLength", "tap", "target", func(p map[string]any) {
			ref, _ := schemaProperty(p, "ref")
			delete(ref, "maxLength")
		}},
		{"tap target widens ref maxLength", "tap", "target", func(p map[string]any) {
			ref, _ := schemaProperty(p, "ref")
			ref["maxLength"] = float64(65)
		}},
		{"tap target relaxes ref minLength", "tap", "target", func(p map[string]any) {
			ref, _ := schemaProperty(p, "ref")
			ref["minLength"] = float64(0)
		}},
		{"tap target drops coordinate minimum", "tap", "target", func(p map[string]any) {
			x, _ := schemaProperty(p, "x")
			delete(x, "minimum")
		}},
		{"tap target shifts coordinate minimum", "tap", "target", func(p map[string]any) {
			y, _ := schemaProperty(p, "y")
			y["minimum"] = float64(1)
		}},
		{"tap target renames coordinate type", "tap", "target", func(p map[string]any) {
			y, _ := schemaProperty(p, "y")
			y["type"] = "number"
		}},
		{"tap target adds undeclared member", "tap", "target", func(p map[string]any) {
			p["properties"].(map[string]any)["z"] = map[string]any{"type": "integer"}
		}},
		{"double_tap target admits ref", "double_tap", "target", func(p map[string]any) {
			p["properties"].(map[string]any)["ref"] = map[string]any{"type": "string"}
		}},
		{"double_tap target becomes open", "double_tap", "target", func(p map[string]any) { p["additionalProperties"] = true }},
	}
	for _, tc := range selectorCases {
		t.Run(tc.name, func(t *testing.T) {
			act := actToolFrom(t, sourceCatalogTools(t))
			doc, operation := actOperationDocument(t, act)
			branches, failure := indexActBranches(operation)
			if failure != nil {
				t.Fatalf("source branches rejected: %s %v", failure.reason, failure.fields)
			}
			selector, found := schemaProperty(branches[tc.kind], tc.member)
			if !found {
				t.Fatalf("branch %s missing %s", tc.kind, tc.member)
			}
			tc.change(selector)
			act.InputSchema = doc
			if failure := checkActSchemas(act); failure == nil {
				t.Fatal("invalid selector accepted")
			}
		})
	}
	t.Run("snap region still guarded", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		snap := findTool(tools, "snap")
		var schema map[string]any
		if err := json.Unmarshal(snap.InputSchema.(jsontext.Value), &schema); err != nil {
			t.Fatal(err)
		}
		region, _ := schemaProperty(schema, "region")
		band := region["anyOf"].([]any)[0].(map[string]any)
		band["enum"] = []any{"top", "bottom"}
		snap.InputSchema = schema
		if failure := checkSchemas(tools); failure == nil || failure.reason != "snap_region_schema_invalid" {
			t.Fatalf("failure = %v, want snap_region_schema_invalid", failure)
		}
	})
	t.Run("app query still guarded", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		app := findTool(tools, "app")
		var schema map[string]any
		if err := json.Unmarshal(app.InputSchema.(jsontext.Value), &schema); err != nil {
			t.Fatal(err)
		}
		query, _ := schemaProperty(schema, "query")
		array := query["anyOf"].([]any)[1].(map[string]any)
		array["maxItems"] = float64(17)
		app.InputSchema = schema
		if failure := checkSchemas(tools); failure == nil || failure.reason != "app_query_schema_invalid" {
			t.Fatalf("failure = %v, want app_query_schema_invalid", failure)
		}
	})
}

// TestActSelectorShapeAndAdmissionMatrix pins the documented (shape, admit)
// boundary: the single-layer Schema admits the mixed and half-coordinate
// combinations, while protocol.DecodeAct remains the authority that refuses
// them before any claim.
func TestActSelectorShapeAndAdmissionMatrix(t *testing.T) {
	act := actToolFrom(t, sourceCatalogTools(t))
	_, operation := actOperationDocument(t, act)
	branches, failure := indexActBranches(operation)
	if failure != nil {
		t.Fatalf("source branches rejected: %s %v", failure.reason, failure.fields)
	}
	cases := []struct {
		name   string
		kind   string
		fields map[string]any
		shape  bool
		admit  bool
	}{
		{"tap_ref_and_coords_no_bubble", "tap", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, true, false},
		{"long_press_ref_and_coords_no_bubble", "long_press", map[string]any{"type": "long_press", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, true, false},
		{"tap_half_coord", "tap", map[string]any{"type": "tap", "target": map[string]any{"x": 1}}, true, false},
		{"tap_half_coord_bubble_false", "tap", map[string]any{"type": "tap", "target": map[string]any{"x": 1}, "bubble": false}, true, false},
		{"tap_coords_bubble_false", "tap", map[string]any{"type": "tap", "target": map[string]any{"x": 0, "y": 1}, "bubble": false}, false, false},
		{"tap_ref_and_coords_bubble_false", "tap", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}, "bubble": false}, false, false},
		{"tap_target_empty", "tap", map[string]any{"type": "tap", "target": map[string]any{}}, false, false},
		{"tap_target_unknown_member", "tap", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "foo": 1}}, false, false},
		{"tap_ref_only", "tap", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1"}}, true, true},
		{"tap_coords_only", "tap", map[string]any{"type": "tap", "target": map[string]any{"x": 1, "y": 2}}, true, true},
		{"tap_ref_with_bubble_false", "tap", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1"}, "bubble": false}, true, true},
		{"long_press_coords_only", "long_press", map[string]any{"type": "long_press", "target": map[string]any{"x": 0, "y": 0}}, true, true},
		{"text_ref_only", "text", map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": "x"}, true, true},
		{"scroll_container_ref_only", "scroll", map[string]any{"type": "scroll", "container": map[string]any{"ref": "n1"}, "direction": "down"}, true, true},
		{"double_tap_ref_rejected", "double_tap", map[string]any{"type": "double_tap", "target": map[string]any{"ref": "n1"}}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			branch := branches[tc.kind]
			if shape := schemaAccepts(branch, tc.fields); shape != tc.shape {
				t.Fatalf("schemaAccepts = %t, want %t", shape, tc.shape)
			}
			encoded, err := json.Marshal(map[string]any{"reference": "O1", "operation": tc.fields})
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			_, apiErr := protocol.DecodeAct(encoded)
			if admit := apiErr == nil; admit != tc.admit {
				t.Fatalf("DecodeAct admit = %t, want %t (err = %v)", admit, tc.admit, apiErr)
			}
		})
	}
}

// TestActBranchPropertiesCompatibility proves the shared helper resolves the
// shared tap/long_press branch by discriminator enum membership while keeping
// its signature for the sibling probe tests.
func TestActBranchPropertiesCompatibility(t *testing.T) {
	act := actToolFrom(t, sourceCatalogTools(t))
	_, operation := actOperationDocument(t, act)
	branches, failure := indexActBranches(operation)
	if failure != nil {
		t.Fatalf("source branches rejected: %s %v", failure.reason, failure.fields)
	}
	if reflect.ValueOf(branches["tap"]).Pointer() != reflect.ValueOf(branches["long_press"]).Pointer() {
		t.Fatal("tap and long_press must share one branch")
	}
	if reflect.ValueOf(branches["tap"]).Pointer() == reflect.ValueOf(branches["text"]).Pointer() {
		t.Fatal("text must own a separate branch")
	}
	_, tap := actBranchProperties(t, act, "tap")
	_, longPress := actBranchProperties(t, act, "long_press")
	_, text := actBranchProperties(t, act, "text")
	if !semanticEqual(tap, longPress) {
		t.Fatal("tap and long_press must return identical branch properties")
	}
	if semanticEqual(tap, text) {
		t.Fatal("text must return its own branch properties")
	}
	tapType, found := tap["type"].(map[string]any)
	if !found {
		t.Fatal("shared branch discriminator missing")
	}
	if enum := schemaEnumStrings(tapType["enum"]); len(enum) != 2 || enum[0] != "tap" || enum[1] != "long_press" {
		t.Fatalf("shared branch enum = %v, want [tap long_press]", enum)
	}
	textType, found := text["type"].(map[string]any)
	if !found {
		t.Fatal("text branch discriminator missing")
	}
	if enum := schemaEnumStrings(textType["enum"]); len(enum) != 1 || enum[0] != "text" {
		t.Fatalf("text branch enum = %v, want [text]", enum)
	}
}

func TestDiscoveryMutations(t *testing.T) {
	tools := sourceCatalogTools(t)
	app := findTool(tools, "app")
	raw, err := json.Marshal(app.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	schema["anyOf"] = []any{map[string]any{}}
	app.InputSchema = schema
	if failure := checkSchemas(tools); failure == nil || failure.reason != "app_schema_conditional" {
		t.Fatalf("failure = %v", failure)
	}
	tools = sourceCatalogTools(t)
	act := actToolFrom(t, tools)
	doc, props := actBranchProperties(t, act, "text")
	act.InputSchema = doc
	option := props["auto_submit"].(map[string]any)
	option["default"] = true
	if failure := checkSchemas(tools); failure == nil || failure.reason != "act_branch_member_default" {
		t.Fatalf("failure = %v", failure)
	}
	option["default"] = false
	option["description"] = "drift"
	if failure := checkLiveCatalog(tools); failure == nil || failure.reason != "catalog_schema_mismatch" {
		t.Fatalf("failure = %v", failure)
	}
}

// Exercise the independent guard with the source/live equality check bypassed.
func TestSnapRegionMutations(t *testing.T) {
	type object = map[string]any
	for _, tc := range []struct {
		name   string
		change func(region, band, rect object)
	}{
		{"oneOf", func(r, _, _ object) { r["oneOf"] = r["anyOf"]; delete(r, "anyOf") }},
		{"extra branch", func(r, _, _ object) { r["anyOf"] = append(r["anyOf"].([]any), object{"type": "null"}) }},
		{"reordered", func(r, b, a object) { r["anyOf"] = []any{a, b} }},
		{"wrong band type", func(_, b, _ object) { b["type"] = "number" }},
		{"missing top", func(_, b, _ object) { b["enum"] = []any{"middle", "bottom"} }},
		{"missing middle", func(_, b, _ object) { b["enum"] = []any{"top", "bottom"} }},
		{"missing bottom", func(_, b, _ object) { b["enum"] = []any{"top", "middle"} }},
		{"wrong rectangle type", func(_, _, a object) { a["type"] = "object" }},
		{"fractional", func(_, _, a object) { a["items"].(object)["type"] = "number" }},
		{"short", func(_, _, a object) { a["minItems"] = 3 }},
		{"long", func(_, _, a object) { a["maxItems"] = 5 }},
		{"extra restriction", func(_, _, a object) { a["items"].(object)["minimum"] = 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := findTool(sourceCatalogTools(t), "snap")
			var schema object
			if err := json.Unmarshal(tool.InputSchema.(jsontext.Value), &schema); err != nil {
				t.Fatal(err)
			}
			region, _ := schemaProperty(schema, "region")
			choices, _ := region["anyOf"].([]any)
			if len(choices) != 2 {
				t.Fatal("expected two snap alternatives")
			}
			tc.change(region, choices[0].(object), choices[1].(object))
			tool.InputSchema = schema
			if failure := checkSchemas([]*sdk.Tool{tool}); failure == nil || failure.reason != "snap_region_schema_invalid" {
				t.Fatalf("failure = %v", failure)
			}
		})
	}
}

func TestSnapRegionHintMutations(t *testing.T) {
	tool := findTool(sourceCatalogTools(t), "snap")
	var schema map[string]any
	if err := json.Unmarshal(tool.InputSchema.(jsontext.Value), &schema); err != nil {
		t.Fatal(err)
	}
	region, _ := schemaProperty(schema, "region")
	hint := region["description"].(string)
	for _, missing := range []string{"middle", "O or P", "O only", "four integers", "[left,top,right,bottom)", "Omit node"} {
		region["description"] = strings.Replace(hint, missing, "", 1)
		if failure := checkSnapRegionSchema(region); failure == nil || failure.reason != "snap_region_hint_missing" {
			t.Fatalf("missing %s: failure = %v", missing, failure)
		}
	}
}

func TestSchemaAcceptsAnyOf(t *testing.T) {
	schema := map[string]any{"anyOf": []any{map[string]any{"type": "number"}, map[string]any{"type": "integer"}}}
	if !schemaAccepts(schema, 1) || !schemaAccepts(schema, 1.5) || schemaAccepts(schema, "wrong") {
		t.Fatal("anyOf must allow one or more matches")
	}
}

func TestSchemaAcceptsStringAndArrayKeywords(t *testing.T) {
	strSchema := map[string]any{"type": "string", "minLength": float64(1), "maxLength": float64(3)}
	if schemaAccepts(strSchema, "") || !schemaAccepts(strSchema, "a") ||
		!schemaAccepts(strSchema, "😀😀😀") || schemaAccepts(strSchema, "😀😀😀😀") {
		t.Fatal("string minLength/maxLength must count UTF-8 runes")
	}
	arrSchema := map[string]any{
		"type":     "array",
		"minItems": float64(1),
		"maxItems": float64(2),
		"items":    strSchema,
	}
	if schemaAccepts(arrSchema, []any{}) ||
		!schemaAccepts(arrSchema, []any{"a"}) ||
		!schemaAccepts(arrSchema, []any{"a", "😀😀😀"}) ||
		schemaAccepts(arrSchema, []any{"a", "b", "c"}) ||
		schemaAccepts(arrSchema, []any{""}) ||
		schemaAccepts(arrSchema, []any{"😀😀😀😀"}) ||
		schemaAccepts(arrSchema, []any{1}) {
		t.Fatal("array minItems/maxItems/items bounds mismatch")
	}
}

func TestSchemaDialectAndAppQueryMutations(t *testing.T) {
	mutateApp := func(t *testing.T, fn func(schema map[string]any)) []*sdk.Tool {
		t.Helper()
		tools := sourceCatalogTools(t)
		app := findTool(tools, "app")
		raw, err := json.Marshal(app.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema map[string]any
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		fn(schema)
		app.InputSchema = schema
		return tools
	}

	t.Run("app query top-level not rejected", func(t *testing.T) {
		tools := mutateApp(t, func(schema map[string]any) {
			props := schema["properties"].(map[string]any)
			query := props["query"].(map[string]any)
			query["not"] = map[string]any{"type": "null"}
		})
		if failure := checkSchemas(tools); failure == nil || failure.reason != "app_schema_conditional" {
			t.Fatalf("failure = %v, want app_schema_conditional", failure)
		}
	})

	t.Run("app query nested anyOf rejected", func(t *testing.T) {
		tools := mutateApp(t, func(schema map[string]any) {
			props := schema["properties"].(map[string]any)
			query := props["query"].(map[string]any)
			branch0 := query["anyOf"].([]any)[0].(map[string]any)
			branch0["anyOf"] = []any{map[string]any{"type": "string"}}
		})
		if failure := checkSchemas(tools); failure == nil || failure.reason != "app_schema_conditional" {
			t.Fatalf("failure = %v, want app_schema_conditional", failure)
		}
	})

	t.Run("app query array-typed type rejected", func(t *testing.T) {
		tools := mutateApp(t, func(schema map[string]any) {
			props := schema["properties"].(map[string]any)
			props["query"] = map[string]any{
				"type":        []any{"string", "array"},
				"description": "find only.",
			}
		})
		if failure := checkSchemas(tools); failure == nil || failure.reason != "schema_array_type_forbidden" {
			t.Fatalf("failure = %v, want schema_array_type_forbidden", failure)
		}
	})

	t.Run("app query items pattern rejected", func(t *testing.T) {
		tools := mutateApp(t, func(schema map[string]any) {
			props := schema["properties"].(map[string]any)
			query := props["query"].(map[string]any)
			branch1 := query["anyOf"].([]any)[1].(map[string]any)
			items := branch1["items"].(map[string]any)
			items["pattern"] = "[^\\s]"
		})
		if failure := checkSchemas(tools); failure == nil || failure.reason != "app_query_schema_invalid" {
			t.Fatalf("failure = %v, want app_query_schema_invalid", failure)
		}
	})

	t.Run("act text const rejected by both checkSchemas and checkActSchemas", func(t *testing.T) {
		tools := sourceCatalogTools(t)
		act := actToolFrom(t, tools)
		doc, op := actOperationDocument(t, act)
		branches, err := indexActBranches(op)
		if err != nil {
			t.Fatal(err)
		}
		then := branches["text"]["then"].(map[string]any)
		thenProps := then["properties"].(map[string]any)
		thenProps["auto_submit"] = map[string]any{"const": true}
		act.InputSchema = doc
		if failure := checkSchemas(tools); failure == nil || failure.reason != "schema_const_forbidden" {
			t.Fatalf("checkSchemas failure = %v, want schema_const_forbidden", failure)
		}
		if failure := checkActSchemas(act); failure == nil || failure.reason != "act_text_then_const_forbidden" {
			t.Fatalf("checkActSchemas failure = %v, want act_text_then_const_forbidden", failure)
		}
	})
}

// TestSchemaAcceptsJSONSubset proves the probe evaluator covers the conditional
// keywords the act schema uses, including a boolean false property schema that
// forbids a member.
func TestSchemaAcceptsJSONSubset(t *testing.T) {
	operation := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"type": map[string]any{"type": "string", "enum": []any{"scroll", "pinch", "double_tap"}},
			"target": map[string]any{
				"type":       "object",
				"properties": map[string]any{"x": map[string]any{}},
				"required":   []any{"x"},
				"not":        map[string]any{"required": []any{"ref"}},
			},
			"amount": true,
			"forbid": false,
		},
		"required":             []any{"type"},
		"additionalProperties": false,
		"allOf": []any{
			map[string]any{
				"if":   map[string]any{"properties": map[string]any{"type": map[string]any{"const": "pinch"}}},
				"then": map[string]any{"required": []any{"target"}},
			},
		},
	}
	cases := []struct {
		name     string
		instance map[string]any
		want     bool
	}{
		{"base", map[string]any{"type": "scroll"}, true},
		{"unknown type", map[string]any{"type": "drag"}, false},
		{"missing type", map[string]any{}, false},
		{"condition requires target", map[string]any{"type": "pinch"}, false},
		{"condition accepts target", map[string]any{"type": "pinch", "target": map[string]any{"x": 1}}, true},
		{"nested required", map[string]any{"type": "pinch", "target": map[string]any{}}, false},
		{"not forbids ref", map[string]any{"type": "pinch", "target": map[string]any{"x": 1, "ref": "n1"}}, false},
		{"false property forbids", map[string]any{"type": "scroll", "forbid": 1}, false},
		{"unknown member", map[string]any{"type": "scroll", "extra": 1}, false},
	}
	for _, tc := range cases {
		if got := schemaAccepts(operation, tc.instance); got != tc.want {
			t.Fatalf("%s: schemaAccepts = %t, want %t", tc.name, got, tc.want)
		}
	}
}

// TestCheckActKeySchema pins the key branch surface: the exact closed key enum
// and a bounded unique modifiers array with no published default. Each subtest
// changes one member and expects the matching reason.
func TestCheckActKeySchema(t *testing.T) {
	t.Run("source act schema passes", func(t *testing.T) {
		if failure := checkActKeySchema(actToolFrom(t, sourceCatalogTools(t))); failure != nil {
			t.Fatalf("source act key schema rejected: %s %v", failure.reason, failure.fields)
		}
	})
	t.Run("key enum missing entry", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actBranchProperties(t, act, "key")
		key, ok := operation["key"].(map[string]any)
		if !ok {
			t.Fatal("operation.key missing")
		}
		enum, ok := key["enum"].([]any)
		if !ok {
			t.Fatal("operation.key enum missing")
		}
		kept := make([]any, 0, len(enum))
		for _, member := range enum {
			if member != "A" {
				kept = append(kept, member)
			}
		}
		key["enum"] = kept
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_key_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("modifiers missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actBranchProperties(t, act, "key")
		delete(operation, "modifiers")
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_modifiers_schema_invalid" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("modifiers default published", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actBranchProperties(t, act, "key")
		modifiers, ok := operation["modifiers"].(map[string]any)
		if !ok {
			t.Fatal("operation.modifiers missing")
		}
		modifiers["default"] = "CTRL"
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_modifiers_default_published" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("modifiers bounds mismatch", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actBranchProperties(t, act, "key")
		modifiers, ok := operation["modifiers"].(map[string]any)
		if !ok {
			t.Fatal("operation.modifiers missing")
		}
		modifiers["maxItems"] = 5
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_modifiers_bounds_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("modifiers unique missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actBranchProperties(t, act, "key")
		modifiers, ok := operation["modifiers"].(map[string]any)
		if !ok {
			t.Fatal("operation.modifiers missing")
		}
		modifiers["uniqueItems"] = false
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_modifiers_unique_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("modifiers items mismatch", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actBranchProperties(t, act, "key")
		modifiers, ok := operation["modifiers"].(map[string]any)
		if !ok {
			t.Fatal("operation.modifiers missing")
		}
		items, ok := modifiers["items"].(map[string]any)
		if !ok {
			t.Fatal("operation.modifiers.items missing")
		}
		items["enum"] = []any{"CTRL", "ALT", "SHIFT"}
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_modifiers_items_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
}

func TestCatalogFingerprint(t *testing.T) {
	fingerprint := mcpsource.CatalogFingerprint()
	if !isLowerHex64(fingerprint) {
		t.Fatalf("fingerprint = %q", fingerprint)
	}
	recomputed, err := expectedCatalogFingerprint()
	if err != nil {
		t.Fatalf("recompute: %v", err)
	}
	if recomputed != fingerprint {
		t.Fatalf("recomputed = %s, source = %s", recomputed, fingerprint)
	}

	var output bytes.Buffer
	runner := &probe{reporter: newReporter(&output)}
	if !runner.catalogIdentityCheck() {
		t.Fatalf("identity check failed:\n%s", output.String())
	}
	if !strings.Contains(output.String(), "PASS catalog_fingerprint") {
		t.Fatalf("missing catalog fingerprint line:\n%s", output.String())
	}
}

func writeCatalogManifest(t *testing.T, count int, hash string) string {
	return writeReleaseManifest(t, protocol.ReleaseVersion, protocol.ContractVersion, count, hash)
}

func writeReleaseManifest(t *testing.T, release, contract string, count int, hash string) string {
	t.Helper()
	body := `{"format":"test","release_version":` + strconv.Quote(release) +
		`,"contract_version":` + contract +
		`,"tool_catalog":{"count":` + strconv.Itoa(count) +
		`,"sha256":"` + hash + `"}}`
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return path
}

func TestCatalogManifestIdentity(t *testing.T) {
	fingerprint := mcpsource.CatalogFingerprint()
	goodRelease := writeCatalogManifest(t, 14, fingerprint)
	goodHost := writeCatalogManifest(t, 14, fingerprint)

	var output bytes.Buffer
	runner := &probe{
		reporter:  newReporter(&output),
		manifests: []string{goodRelease, goodHost},
	}
	if !runner.catalogIdentityCheck() {
		t.Fatalf("good manifest rejected:\n%s", output.String())
	}
	if count := strings.Count(output.String(), "PASS catalog_manifest"); count != 2 {
		t.Fatalf("manifest pass count = %d, want 2:\n%s", count, output.String())
	}
	if !strings.Contains(output.String(), "release="+protocol.ReleaseVersion) ||
		!strings.Contains(output.String(), "contract="+protocol.ContractVersion) {
		t.Fatalf("manifest identity missing from pass:\n%s", output.String())
	}

	badRelease := writeReleaseManifest(
		t, protocol.ReleaseVersion+"-stale", protocol.ContractVersion, 14, fingerprint)
	output.Reset()
	runner = &probe{reporter: newReporter(&output), manifests: []string{badRelease}}
	if runner.catalogIdentityCheck() {
		t.Fatalf("release mismatch accepted:\n%s", output.String())
	}
	if !strings.Contains(output.String(), "manifest_release_mismatch") {
		t.Fatalf("missing release failure:\n%s", output.String())
	}

	wantContract, err := strconv.Atoi(protocol.ContractVersion)
	if err != nil {
		t.Fatalf("source contract %q: %v", protocol.ContractVersion, err)
	}
	badContract := writeReleaseManifest(
		t, protocol.ReleaseVersion, strconv.Itoa(wantContract+1), 14, fingerprint)
	output.Reset()
	runner = &probe{reporter: newReporter(&output), manifests: []string{badContract}}
	if runner.catalogIdentityCheck() {
		t.Fatalf("contract mismatch accepted:\n%s", output.String())
	}
	if !strings.Contains(output.String(), "manifest_contract_mismatch") {
		t.Fatalf("missing contract failure:\n%s", output.String())
	}

	badCount := writeCatalogManifest(t, 12, fingerprint)
	output.Reset()
	runner = &probe{reporter: newReporter(&output), manifests: []string{badCount}}
	if runner.catalogIdentityCheck() {
		t.Fatalf("count mismatch accepted:\n%s", output.String())
	}
	if !strings.Contains(output.String(), "manifest_count_mismatch") {
		t.Fatalf("missing count failure:\n%s", output.String())
	}

	badHash := writeCatalogManifest(t, 14, strings.Repeat("0", 64))
	output.Reset()
	runner = &probe{reporter: newReporter(&output), manifests: []string{badHash}}
	if runner.catalogIdentityCheck() {
		t.Fatalf("hash mismatch accepted:\n%s", output.String())
	}
	if !strings.Contains(output.String(), "manifest_fingerprint_mismatch") {
		t.Fatalf("missing hash failure:\n%s", output.String())
	}

	output.Reset()
	runner = &probe{reporter: newReporter(&output), manifests: []string{filepath.Join(t.TempDir(), "missing.json")}}
	if runner.catalogIdentityCheck() {
		t.Fatalf("missing manifest accepted:\n%s", output.String())
	}
}
