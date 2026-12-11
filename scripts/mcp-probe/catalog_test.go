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

// actOperationSchema decodes the act schema into mutable JSON so a reverse
// control can remove or change one member without touching the source catalog.
func actOperationSchema(t *testing.T, tool *sdk.Tool) (map[string]any, map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatalf("act schema: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(encoded, &schema); err != nil {
		t.Fatalf("act schema: %v", err)
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatal("act schema properties missing")
	}
	operation, ok := properties["operation"].(map[string]any)
	if !ok {
		t.Fatal("act operation missing")
	}
	operationProperties, ok := operation["properties"].(map[string]any)
	if !ok {
		t.Fatal("act operation properties missing")
	}
	return schema, operationProperties
}

// TestCheckActScrollSchema pins the act surface the probe requires from the live
// tool: scroll declared, all scroll members present, the shared six-value
// direction and amount enums, and duration bounds. Each subtest is a reverse
// control that removes or changes one member and expects the matching distinct
// reason.
func TestCheckActScrollSchema(t *testing.T) {
	t.Run("source act schema passes", func(t *testing.T) {
		if failure := checkActScrollSchema(actToolFrom(t, sourceCatalogTools(t))); failure != nil {
			t.Fatalf("source act schema rejected: %s %v", failure.reason, failure.fields)
		}
	})
	t.Run("tool count is frozen fourteen", func(t *testing.T) {
		if count := mcpsource.ToolCount(); count != 14 || count != len(toolNames) {
			t.Fatalf("tool count = %d, probe = %d, want 14", count, len(toolNames))
		}
	})
	t.Run("scroll enum missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		actionType, ok := operation["type"].(map[string]any)
		if !ok {
			t.Fatal("operation.type missing")
		}
		enum, ok := actionType["enum"].([]any)
		if !ok {
			t.Fatal("operation.type enum missing")
		}
		kept := make([]any, 0, len(enum))
		for _, member := range enum {
			if member != "scroll" {
				kept = append(kept, member)
			}
		}
		actionType["enum"] = kept
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_type_scroll_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("scroll member missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		delete(operation, "duration_ms")
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_scroll_member_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("direction enum mismatch", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		direction, ok := operation["direction"].(map[string]any)
		if !ok {
			t.Fatal("operation.direction missing")
		}
		direction["enum"] = []any{"up", "down"}
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_direction_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("direction enum scroll-only", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		direction, ok := operation["direction"].(map[string]any)
		if !ok {
			t.Fatal("operation.direction missing")
		}
		direction["enum"] = []any{"up", "down", "left", "right"}
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_direction_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("amount enum scroll-only", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		amount, ok := operation["amount"].(map[string]any)
		if !ok {
			t.Fatal("operation.amount missing")
		}
		amount["enum"] = []any{"step", "half", "page", "full"}
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_amount_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("amount enum two tiers", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		amount, ok := operation["amount"].(map[string]any)
		if !ok {
			t.Fatal("operation.amount missing")
		}
		amount["enum"] = []any{"page", "half"}
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_amount_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("amount enum unknown tier", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		amount, ok := operation["amount"].(map[string]any)
		if !ok {
			t.Fatal("operation.amount missing")
		}
		amount["enum"] = []any{"step", "half", "page", "tiny"}
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_amount_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("duration bounds mismatch", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
		duration, ok := operation["duration_ms"].(map[string]any)
		if !ok {
			t.Fatal("operation.duration_ms missing")
		}
		duration["maximum"] = 2001
		act.InputSchema = schema
		if failure := checkActScrollSchema(act); failure == nil ||
			failure.reason != "act_duration_bounds_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
}

// TestCheckActGestureSchema pins the conditional gesture surface: the eight
// operation types, the shared six-value direction and amount enums, and the
// scroll/pinch/double_tap branch conditions. Each subtest changes one published
// condition and expects a distinct failure reason, so a widened top-level enum
// without the branch constraint cannot pass.
func TestCheckActGestureSchema(t *testing.T) {
	t.Run("source act schema passes", func(t *testing.T) {
		if failure := checkActGestureSchema(actToolFrom(t, sourceCatalogTools(t))); failure != nil {
			t.Fatalf("source act schema rejected: %s %v", failure.reason, failure.fields)
		}
	})
	t.Run("gesture type missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		removeActEnumEntry(t, operation, "type", "pinch")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_gesture_type_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("type enum widened", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		appendActEnumEntry(t, operation, "type", "drag")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_type_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("direction enum widened", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		appendActEnumEntry(t, operation, "direction", "diagonal")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_direction_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("amount enum missing normal", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		removeActEnumEntry(t, operation, "amount", "normal")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_amount_enum_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("scroll condition missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		removeProbeActBranch(t, operation, "scroll")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_scroll_condition_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("scroll direction condition widened", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "scroll")
		probeActThenProperties(t, then)["direction"] = map[string]any{
			"enum": []any{"up", "down", "left", "right", "expand", "contract"},
		}
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_scroll_direction_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("scroll amount condition default", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "scroll")
		amount := probeActThenProperties(t, then)["amount"].(map[string]any)
		amount["default"] = "normal"
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_scroll_amount_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("pinch condition missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		removeProbeActBranch(t, operation, "pinch")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_pinch_condition_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("pinch required member missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "pinch")
		then["required"] = []any{"target"}
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_pinch_required_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("pinch direction condition widened", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "pinch")
		probeActThenProperties(t, then)["direction"] = map[string]any{
			"enum": []any{"expand", "contract", "down"},
		}
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_pinch_direction_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("pinch amount condition widened", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "pinch")
		probeActThenProperties(t, then)["amount"] = map[string]any{
			"enum": []any{"small", "normal", "page"},
		}
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_pinch_amount_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("pinch amount default changed", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "pinch")
		amount := probeActThenProperties(t, then)["amount"].(map[string]any)
		amount["default"] = "small"
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_pinch_amount_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("pinch target condition missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "pinch")
		target := probeActThenProperties(t, then)["target"].(map[string]any)
		target["required"] = []any{"x"}
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_pinch_target_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("pinch target ref not forbidden", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "pinch")
		target := probeActThenProperties(t, then)["target"].(map[string]any)
		delete(target, "not")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_pinch_target_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("double_tap condition missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		removeProbeActBranch(t, operation, "double_tap")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_double_tap_condition_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("double_tap target required missing", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "double_tap")
		delete(then, "required")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_double_tap_required_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("double_tap target coordinates not required", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "double_tap")
		target := probeActThenProperties(t, then)["target"].(map[string]any)
		target["required"] = []any{"y"}
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_double_tap_target_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("double_tap target ref not forbidden", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "double_tap")
		target := probeActThenProperties(t, then)["target"].(map[string]any)
		delete(target, "not")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_double_tap_target_condition_mismatch" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("double_tap direction not forbidden", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "double_tap")
		probeActThenProperties(t, then)["direction"] = true
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_double_tap_member_not_forbidden" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("double_tap amount not forbidden", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		document, operation := actOperationDocument(t, act)
		then := probeActBranch(t, operation, "double_tap")
		delete(probeActThenProperties(t, then), "amount")
		act.InputSchema = document
		if failure := checkActGestureSchema(act); failure == nil ||
			failure.reason != "act_double_tap_member_not_forbidden" {
			t.Fatalf("failure = %v", failure)
		}
	})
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

// probeActBranch returns the then subschema of one operation type condition.
func probeActBranch(t *testing.T, operation map[string]any, actionType string) map[string]any {
	t.Helper()
	branches, ok := operation["allOf"].([]any)
	if !ok {
		t.Fatal("act operation allOf missing")
	}
	for _, raw := range branches {
		branch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		condition, _ := branch["if"].(map[string]any)
		members, _ := condition["properties"].(map[string]any)
		typeCondition, _ := members["type"].(map[string]any)
		if typeCondition == nil || typeCondition["const"] != actionType {
			continue
		}
		then, ok := branch["then"].(map[string]any)
		if !ok {
			t.Fatalf("%s branch has no then object", actionType)
		}
		return then
	}
	t.Fatalf("act operation has no %s condition", actionType)
	return nil
}

// removeProbeActBranch deletes one operation type condition from allOf.
func removeProbeActBranch(t *testing.T, operation map[string]any, actionType string) {
	t.Helper()
	branches, ok := operation["allOf"].([]any)
	if !ok {
		t.Fatal("act operation allOf missing")
	}
	for index, raw := range branches {
		branch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		condition, _ := branch["if"].(map[string]any)
		members, _ := condition["properties"].(map[string]any)
		typeCondition, _ := members["type"].(map[string]any)
		if typeCondition != nil && typeCondition["const"] == actionType {
			operation["allOf"] = append(branches[:index], branches[index+1:]...)
			return
		}
	}
	t.Fatalf("act operation has no %s condition", actionType)
}

// probeActThenProperties returns the properties object of one then subschema.
func probeActThenProperties(t *testing.T, then map[string]any) map[string]any {
	t.Helper()
	properties, ok := then["properties"].(map[string]any)
	if !ok {
		t.Fatal("then properties missing")
	}
	return properties
}

// removeActEnumEntry removes one value from a declared operation enum.
func removeActEnumEntry(t *testing.T, operation map[string]any, member, value string) {
	t.Helper()
	property := actOperationMember(t, operation, member)
	enum, ok := property["enum"].([]any)
	if !ok {
		t.Fatalf("%s enum missing", member)
	}
	kept := make([]any, 0, len(enum))
	for _, entry := range enum {
		if entry != value {
			kept = append(kept, entry)
		}
	}
	property["enum"] = kept
}

// appendActEnumEntry appends one value to a declared operation enum.
func appendActEnumEntry(t *testing.T, operation map[string]any, member, value string) {
	t.Helper()
	property := actOperationMember(t, operation, member)
	enum, ok := property["enum"].([]any)
	if !ok {
		t.Fatalf("%s enum missing", member)
	}
	property["enum"] = append(enum, value)
}

// actOperationMember returns one mutable operation member schema.
func actOperationMember(t *testing.T, operation map[string]any, member string) map[string]any {
	t.Helper()
	properties, ok := operation["properties"].(map[string]any)
	if !ok {
		t.Fatal("act operation properties missing")
	}
	property, ok := properties[member].(map[string]any)
	if !ok {
		t.Fatalf("act operation %s missing", member)
	}
	return property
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
		schema, operation := actOperationSchema(t, act)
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
		schema, operation := actOperationSchema(t, act)
		delete(operation, "modifiers")
		act.InputSchema = schema
		if failure := checkActKeySchema(act); failure == nil ||
			failure.reason != "act_modifiers_schema_invalid" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("modifiers default published", func(t *testing.T) {
		act := actToolFrom(t, sourceCatalogTools(t))
		schema, operation := actOperationSchema(t, act)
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
		schema, operation := actOperationSchema(t, act)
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
		schema, operation := actOperationSchema(t, act)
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
		schema, operation := actOperationSchema(t, act)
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
