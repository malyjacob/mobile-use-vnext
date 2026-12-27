package main

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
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
	return document, properties
}

func TestActFlatMutations(t *testing.T) {
	for _, name := range []string{"kind", "direction", "amount", "target", "duration_ms", "required", "extra", "closed", "not", "default", "anyOf"} {
		t.Run(name, func(t *testing.T) {
			act := actToolFrom(t, sourceCatalogTools(t))
			doc, props := actOperationDocument(t, act)
			switch name {
			case "required":
				doc["required"] = []any{"kind"}
			case "extra":
				props["operation"] = map[string]any{}
			case "closed":
				doc["additionalProperties"] = true
			case "not":
				delete(doc, "not")
			case "anyOf":
				doc["anyOf"] = []any{map[string]any{}}
			case "default":
				props["amount"].(map[string]any)["default"] = "page"
			case "target":
				props[name].(map[string]any)["minProperties"] = float64(0)
			case "duration_ms":
				props[name].(map[string]any)["minimum"] = float64(0)
			default:
				props[name].(map[string]any)["enum"] = []any{"tap"}
			}
			act.InputSchema = doc
			if checkActSchemas(act) == nil {
				t.Fatal("schema drift accepted")
			}
		})
	}
}

func TestActSelectorShapeAndAdmissionMatrix(t *testing.T) {
	act := actToolFrom(t, sourceCatalogTools(t))
	doc, _ := actOperationDocument(t, act)
	cases := []struct {
		name   string
		fields map[string]any
		shape  bool
		admit  bool
	}{
		{"tap_ref_and_coords_no_bubble", map[string]any{"kind": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, true, false},
		{"long_press_ref_and_coords_no_bubble", map[string]any{"kind": "long_press", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, true, false},
		{"tap_half_coord", map[string]any{"kind": "tap", "target": map[string]any{"x": 1}}, true, false},
		{"tap_half_coord_bubble_false", map[string]any{"kind": "tap", "target": map[string]any{"x": 1}, "bubble": false}, true, false},
		{"tap_coords_bubble_false", map[string]any{"kind": "tap", "target": map[string]any{"x": 0, "y": 1}, "bubble": false}, false, false},
		{"tap_ref_and_coords_bubble_false", map[string]any{"kind": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}, "bubble": false}, false, false},
		{"tap_target_empty", map[string]any{"kind": "tap", "target": map[string]any{}}, false, false},
		{"tap_target_unknown_member", map[string]any{"kind": "tap", "target": map[string]any{"ref": "n1", "foo": 1}}, false, false},
		{"tap_ref_only", map[string]any{"kind": "tap", "target": map[string]any{"ref": "n1"}}, true, true},
		{"tap_coords_only", map[string]any{"kind": "tap", "target": map[string]any{"x": 1, "y": 2}}, true, true},
		{"tap_ref_with_bubble_false", map[string]any{"kind": "tap", "target": map[string]any{"ref": "n1"}, "bubble": false}, true, true},
		{"long_press_coords_only", map[string]any{"kind": "long_press", "target": map[string]any{"x": 0, "y": 0}}, true, true},
		{"text_ref_only", map[string]any{"kind": "text", "target": map[string]any{"ref": "n1"}, "text": "x"}, true, true},
		{"scroll_target_ref_only", map[string]any{"kind": "scroll", "target": map[string]any{"ref": "n1"}, "direction": "down"}, true, true},
		{"scroll_retired_container", map[string]any{"kind": "scroll", "container": map[string]any{"ref": "n1"}, "direction": "down"}, false, false},
		{"double_tap_ref_rejected", map[string]any{"kind": "double_tap", "target": map[string]any{"ref": "n1"}}, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.fields["reference"] = "O1"
			if shape := schemaAccepts(doc, tc.fields); shape != tc.shape {
				t.Fatalf("schemaAccepts = %t, want %t", shape, tc.shape)
			}
			encoded, err := json.Marshal(tc.fields)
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
	doc, props := actOperationDocument(t, act)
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
	props["container"] = map[string]any{"type": "object"}
	if failure := checkSchemas(tools); failure == nil || failure.reason != "act_retired_container" {
		t.Fatalf("retired container failure = %v, want act_retired_container", failure)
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
		doc, _ := actOperationDocument(t, act)
		then := doc["then"].(map[string]any)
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
		schema, operation := actOperationDocument(t, act)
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
		schema, operation := actOperationDocument(t, act)
		delete(operation, "modifiers")
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_modifiers_schema_invalid" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("modifiers default published", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationDocument(t, act)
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
		schema, operation := actOperationDocument(t, act)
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
		schema, operation := actOperationDocument(t, act)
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
		schema, operation := actOperationDocument(t, act)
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
