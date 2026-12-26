package main

import (
	"crypto/sha256"
	"encoding/hex"
	jsonlegacy "encoding/json"
	"encoding/json/v2"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	mcpsource "github.com/malyjacob/mobile-use-vnext/internal/mcp"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// checkLiveCatalog proves that the live tools/list is the same catalog the
// source tree publishes. The MCP SDK is free to return the tools in a
// different order, so the check compares a name-keyed mapping: the name set
// must be exactly the 14 frozen tools (and never apps/open_app), then every
// description and input schema is compared by meaning. The live schema has
// already been re-serialized by the SDK, so comparing its JSON bytes with the
// source fingerprint would be meaningless; only the source snapshot and
// fingerprint are compared byte-for-byte after the semantic equality gate.
func checkLiveCatalog(tools []*sdk.Tool) *checkError {
	// The merged-away names must fail even if the total count happens to match.
	for _, tool := range tools {
		if containsString(legacyToolNames, tool.Name) {
			return failf("legacy_tool_present", field("tool", tool.Name))
		}
	}
	if len(tools) != len(toolNames) {
		return failf("catalog_size_mismatch", field("count", strconv.Itoa(len(tools))))
	}
	live := make(map[string]*sdk.Tool, len(tools))
	for _, tool := range tools {
		if _, duplicate := live[tool.Name]; duplicate {
			return failf("catalog_name_duplicate", field("tool", tool.Name))
		}
		if !containsString(toolNames, tool.Name) {
			return failf("catalog_name_unexpected", field("tool", tool.Name))
		}
		live[tool.Name] = tool
	}
	for _, wanted := range toolNames {
		if live[wanted] == nil {
			return failf("catalog_name_missing", field("tool", wanted))
		}
	}

	snapshot := mcpsource.CatalogSnapshot()
	if mcpsource.ToolCount() != len(toolNames) {
		return failf("source_catalog_count_mismatch",
			field("count", strconv.Itoa(mcpsource.ToolCount())))
	}
	if len(snapshot) != len(toolNames) {
		return failf("source_catalog_size_mismatch",
			field("count", strconv.Itoa(len(snapshot))))
	}
	source := make(map[string]mcpsource.ToolSnapshot, len(snapshot))
	for _, tool := range snapshot {
		if _, duplicate := source[tool.Name]; duplicate {
			return failf("source_catalog_name_duplicate", field("tool", tool.Name))
		}
		source[tool.Name] = tool
	}
	for _, wanted := range toolNames {
		sourceTool, found := source[wanted]
		if !found {
			return failf("source_catalog_name_missing", field("tool", wanted))
		}
		tool := live[wanted]
		if containsHiddenResultTerm(tool.Description) {
			return failf("catalog_description_hidden_result_term", field("tool", wanted))
		}
		if tool.Description != sourceTool.Description {
			return failf("catalog_description_mismatch", field("tool", wanted))
		}
		liveBytes, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return failf("catalog_schema_unusable", field("tool", wanted))
		}
		if containsHiddenResultTerm(string(liveBytes)) {
			return failf("catalog_schema_hidden_result_term", field("tool", wanted))
		}
		liveSchema, liveErr := decodeExactJSON(liveBytes)
		sourceSchema, sourceErr := decodeExactJSON(sourceTool.Schema)
		if liveErr != nil || sourceErr != nil || !semanticEqual(liveSchema, sourceSchema) {
			return failf("catalog_schema_mismatch", field("tool", wanted))
		}
		readOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
		if readOnly != sourceTool.ReadOnlyHint {
			return failf("read_only_annotation_mismatch", field("tool", wanted))
		}
	}
	return checkActSchemas(live["act"])
}

// Index by discriminator, not the display order chosen by the host.
type actBranches map[string]map[string]any

func indexActBranches(operation map[string]any) (actBranches, *checkError) {
	raw, ok := operation["anyOf"].([]any)
	if !ok || operation["type"] != "object" || len(raw) != 7 {
		return nil, failf("act_operation_schema_invalid")
	}
	branches := make(actBranches, 8)
	total := 0
	for _, value := range raw {
		branch, okBranch := value.(map[string]any)
		if !okBranch {
			return nil, failf("act_branch_invalid")
		}
		discriminator, _ := schemaProperty(branch, "type")
		names := schemaEnumStrings(discriminator["enum"])
		if branch["type"] != "object" || branch["additionalProperties"] != false || discriminator["type"] != "string" ||
			len(names) == 0 || len(names) > 2 || !schemaRequiresString(branch, "type") {
			return nil, failf("act_branch_invalid")
		}
		// Only the isomorphic tap/long_press pair shares one branch, and the
		// discriminator enum keeps the published tap-before-long_press order.
		if len(names) == 2 && (names[0] != "tap" || names[1] != "long_press") {
			return nil, failf("act_branch_invalid")
		}
		for _, name := range names {
			if branches[name] != nil {
				return nil, failf("act_branch_invalid")
			}
			branches[name] = branch
		}
		total += len(names)
	}
	if total != 8 {
		return nil, failf("act_branch_invalid")
	}
	for _, kind := range []string{"tap", "long_press", "text", "swipe", "scroll", "key", "double_tap", "pinch"} {
		if branches[kind] == nil {
			return nil, failf("act_branch_missing", field("type", kind))
		}
	}
	return branches, nil
}

func decodeActBranches(tool *sdk.Tool) (map[string]any, actBranches, *checkError) {
	if tool == nil {
		return nil, nil, failf("act_tool_missing")
	}
	encoded, err := json.Marshal(tool.InputSchema)
	var document map[string]any
	if err != nil || json.Unmarshal(encoded, &document) != nil {
		return nil, nil, failf("act_schema_unusable")
	}
	operation, _ := schemaProperty(document, "operation")
	branches, failure := indexActBranches(operation)
	return operation, branches, failure
}

func containsHiddenResultTerm(description string) bool {
	folded := strings.ToLower(description)
	for _, term := range []string{"quality", "观察质量"} {
		if strings.Contains(folded, term) {
			return true
		}
	}
	return false
}

// The source and live catalog could both drift. Pin the exact disjoint
// alternatives independently: Inspect keeps anyOf but drops oneOf and item
// counts. Reference and node restrictions are enforced by the decoder.
func checkSnapRegionSchema(raw any) *checkError {
	region, _ := raw.(map[string]any)
	want := []any{
		map[string]any{"type": "string", "enum": []any{"top", "middle", "bottom"}},
		map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "minItems": 4, "maxItems": 4},
	}
	if len(region) != 2 || !semanticEqual(region["anyOf"], want) {
		return failf("snap_region_schema_invalid")
	}
	description, _ := region["description"].(string)
	hint := strings.ToLower(strings.Join(strings.Fields(description), " "))
	for _, term := range []string{"top, middle or bottom", "o or p", "o only", "four integers", "[left,top,right,bottom)", "omit node"} {
		if !strings.Contains(hint, term) {
			return failf("snap_region_hint_missing")
		}
	}
	return nil
}

// Check each branch independently of live/source equality. In particular, a
// misplaced duration or a shared amount enum must fail even if both ends drift.
func checkActSchemas(tool *sdk.Tool) *checkError {
	operation, branches, failure := decodeActBranches(tool)
	if failure != nil {
		return failure
	}
	for _, spec := range []struct {
		kind               string
		required, optional []string
	}{
		{"tap", []string{"type", "target"}, []string{"bubble"}},
		{"long_press", []string{"type", "target"}, []string{"bubble"}},
		{"text", []string{"type", "target", "text"}, []string{"auto_submit", "submit_ref"}},
		{"swipe", []string{"type", "from", "to"}, []string{"duration_ms"}},
		{"scroll", []string{"type", "container", "direction"}, []string{"amount"}},
		{"key", []string{"type", "key"}, []string{"modifiers"}},
		{"double_tap", []string{"type", "target"}, nil},
		{"pinch", []string{"type", "target", "direction"}, []string{"amount"}},
	} {
		branch := branches[spec.kind]
		props, _ := branch["properties"].(map[string]any)
		if !sameStringSet(schemaEnumStrings(branch["required"]), spec.required) || len(props) != len(spec.required)+len(spec.optional) {
			return failf("act_branch_members", field("type", spec.kind))
		}
		for _, list := range [][]string{spec.required, spec.optional} {
			for _, member := range list {
				if _, ok := schemaProperty(branch, member); !ok {
					return failf("act_branch_member_missing", field("member", member))
				}
			}
		}
	}
	duration, _ := schemaProperty(branches["swipe"], "duration_ms")
	if duration["type"] != "integer" || duration["minimum"] != float64(50) || duration["maximum"] != float64(2000) || duration["default"] != float64(300) {
		return failf("act_duration_bounds_mismatch")
	}
	scroll := branches["scroll"]
	if direction, found := schemaProperty(scroll, "direction"); !found ||
		!sameStringSet(schemaEnumStrings(direction["enum"]),
			[]string{"up", "down", "left", "right"}) {
		return failf("act_scroll_direction_condition_mismatch")
	}
	if amount, found := schemaProperty(scroll, "amount"); !found ||
		!sameStringSet(schemaEnumStrings(amount["enum"]),
			[]string{"step", "half", "page", "full"}) || amount["default"] != "page" {
		return failf("act_scroll_amount_condition_mismatch")
	}

	pinch := branches["pinch"]
	if direction, found := schemaProperty(pinch, "direction"); !found ||
		!sameStringSet(schemaEnumStrings(direction["enum"]), []string{"expand", "contract"}) {
		return failf("act_pinch_direction_condition_mismatch")
	}
	if amount, found := schemaProperty(pinch, "amount"); !found ||
		!sameStringSet(schemaEnumStrings(amount["enum"]), []string{"small", "normal"}) ||
		amount["default"] != "normal" {
		return failf("act_pinch_amount_condition_mismatch")
	}
	for _, kind := range []string{"double_tap", "pinch"} {
		target, _ := schemaProperty(branches[kind], "target")
		members, _ := target["properties"].(map[string]any)
		if target["additionalProperties"] != false || len(members) != 2 || !sameStringSet(schemaEnumStrings(target["required"]), []string{"x", "y"}) {
			return failf("act_coordinate_target_invalid", field("type", kind))
		}
		for _, axis := range []string{"x", "y"} {
			coordinate, _ := schemaProperty(target, axis)
			if coordinate["type"] != "integer" || coordinate["minimum"] != float64(0) {
				return failf("act_coordinate_target_invalid", field("type", kind))
			}
		}
	}
	for _, kind := range []string{"tap", "long_press", "text", "scroll"} {
		member := "target"
		if kind == "scroll" {
			member = "container"
		}
		target, _ := schemaProperty(branches[kind], member)
		if failure := checkActSelectorSchema(target, kind); failure != nil {
			return failure
		}
	}

	textIf, okIf := branches["text"]["if"].(map[string]any)
	textThen, okThen := branches["text"]["then"].(map[string]any)
	if !okIf || !okThen || !schemaRequiresString(textIf, "submit_ref") || !schemaRequiresString(textThen, "auto_submit") {
		return failf("act_text_condition_invalid")
	}
	thenAuto, okAuto := schemaProperty(textThen, "auto_submit")
	if !okAuto {
		return failf("act_text_condition_invalid")
	}
	if _, hasConst := thenAuto["const"]; hasConst {
		return failf("act_text_then_const_forbidden")
	}
	thenEnum, okEnum := thenAuto["enum"].([]any)
	if !okEnum || len(thenEnum) != 1 || thenEnum[0] != true {
		return failf("act_text_then_enum_invalid")
	}

	instances := []struct {
		name   string
		fields map[string]any
		want   bool
	}{
		{"tap_ref", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1"}, "bubble": false}, true},
		{"tap_coords_bubble", map[string]any{"type": "tap", "target": map[string]any{"x": 0, "y": 1}, "bubble": false}, false},
		{"long_press_coords_bubble", map[string]any{"type": "long_press", "target": map[string]any{"x": 0, "y": 1}, "bubble": true}, false},
		{"text_default", map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": "x"}, true},
		{"text_auto_submit_false", map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": "x", "auto_submit": false}, true},
		{"text_auto_submit_true", map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": "x", "auto_submit": true}, true},
		{"text_submit_ref_with_auto_submit", map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": "x", "auto_submit": true, "submit_ref": "n2"}, true},
		{"text_submit_ref_without_auto_submit", map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": "x", "submit_ref": "n2"}, false},
		{"text_submit_ref_with_auto_submit_false", map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": "x", "auto_submit": false, "submit_ref": "n2"}, false},
		{"home_modifiers", map[string]any{"type": "key", "key": "HOME", "modifiers": []any{"CTRL"}}, false},
		{"scroll_down", map[string]any{"type": "scroll", "container": map[string]any{"ref": "n1"}, "direction": "down"}, true},
		{"scroll_page", map[string]any{"type": "scroll", "container": map[string]any{"ref": "n1"}, "direction": "down", "amount": "page"}, true},
		{"pinch_expand", map[string]any{"type": "pinch", "target": map[string]any{"x": 0, "y": 0}, "direction": "expand"}, true},
		{"pinch_small", map[string]any{"type": "pinch", "target": map[string]any{"x": 0, "y": 0}, "direction": "contract", "amount": "small"}, true},
		{"double_tap_target", map[string]any{"type": "double_tap", "target": map[string]any{"x": 0, "y": 0}}, true},
		{"scroll_expand_swapped", map[string]any{"type": "scroll", "container": map[string]any{"ref": "n1"}, "direction": "expand"}, false},
		{"pinch_down_swapped", map[string]any{"type": "pinch", "target": map[string]any{"x": 0, "y": 0}, "direction": "down"}, false},
		{"scroll_small_swapped", map[string]any{"type": "scroll", "container": map[string]any{"ref": "n1"}, "direction": "down", "amount": "small"}, false},
		{"pinch_page_swapped", map[string]any{"type": "pinch", "target": map[string]any{"x": 0, "y": 0}, "direction": "expand", "amount": "page"}, false},
		{"double_tap_amount", map[string]any{"type": "double_tap", "target": map[string]any{"x": 0, "y": 0}, "amount": "normal"}, false},
		{"double_tap_direction", map[string]any{"type": "double_tap", "target": map[string]any{"x": 0, "y": 0}, "direction": "expand"}, false},
		{"double_tap_ref", map[string]any{"type": "double_tap", "target": map[string]any{"ref": "n1"}}, false},
		{"double_tap_no_target", map[string]any{"type": "double_tap"}, false},
		{"pinch_ref", map[string]any{"type": "pinch", "target": map[string]any{"ref": "n1"}, "direction": "expand"}, false},
		{"pinch_ref_with_coordinates", map[string]any{"type": "pinch", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}, "direction": "expand"}, false},
		{"pinch_no_direction", map[string]any{"type": "pinch", "target": map[string]any{"x": 0, "y": 0}}, false},
		{"pinch_no_target", map[string]any{"type": "pinch", "direction": "expand"}, false},
		{"tap_target_both_no_bubble", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, true},
		{"long_press_target_both_no_bubble", map[string]any{"type": "long_press", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, true},
		{"tap_target_half_coord", map[string]any{"type": "tap", "target": map[string]any{"x": 1}}, true},
		{"tap_target_half_coord_bubble_false", map[string]any{"type": "tap", "target": map[string]any{"x": 1}, "bubble": false}, true},
		{"tap_target_empty", map[string]any{"type": "tap", "target": map[string]any{}}, false},
		{"tap_target_unknown_key", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "foo": 1}}, false},
		{"tap_ref_and_coords_bubble", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}, "bubble": false}, false},
	}
	for _, instance := range instances {
		if schemaAccepts(operation, instance.fields) != instance.want {
			reason := "act_gesture_condition_rejected"
			if !instance.want {
				reason = "act_gesture_condition_admitted"
			}
			return failf(reason, field("case", instance.name))
		}
	}

	// A single-layer {ref,x,y} selector intentionally admits mixed and
	// half-coordinate shapes at the Schema layer; the strict decoder still
	// rejects them before any claim. Pin both sides of that boundary together so
	// a looser decoder or a narrower schema cannot drift silently.
	for _, tc := range []struct {
		name   string
		fields map[string]any
		admit  bool
	}{
		{"tap_target_both_no_bubble", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, false},
		{"long_press_target_both_no_bubble", map[string]any{"type": "long_press", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}}, false},
		{"tap_target_half_coord", map[string]any{"type": "tap", "target": map[string]any{"x": 1}}, false},
		{"tap_target_half_coord_bubble_false", map[string]any{"type": "tap", "target": map[string]any{"x": 1}, "bubble": false}, false},
		{"tap_target_empty", map[string]any{"type": "tap", "target": map[string]any{}}, false},
		{"tap_ref_and_coords_bubble", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1", "x": 1, "y": 2}, "bubble": false}, false},
		{"tap_target_ref_only", map[string]any{"type": "tap", "target": map[string]any{"ref": "n1"}}, true},
		{"tap_target_coords_only", map[string]any{"type": "tap", "target": map[string]any{"x": 1, "y": 2}}, true},
	} {
		encoded, err := json.Marshal(map[string]any{"reference": "O1", "operation": tc.fields})
		if err != nil {
			return failf("act_selector_admission_mismatch", field("case", tc.name))
		}
		if _, apiErr := protocol.DecodeAct(encoded); (apiErr == nil) != tc.admit {
			return failf("act_selector_admission_mismatch", field("case", tc.name))
		}
	}
	return nil
}

// checkActSelectorSchema pins one single-layer closed {ref,x,y} selector. The
// Schema layer permits both selectors and the mixed or half-coordinate shapes;
// protocol.DecodeAct stays the authority that rejects every ambiguous request.
func checkActSelectorSchema(target map[string]any, kind string) *checkError {
	if target == nil || target["type"] != "object" || target["additionalProperties"] != false {
		return failf("act_selector_invalid", field("type", kind))
	}
	if minimum, ok := schemaIntValue(target["minProperties"]); !ok || minimum != 1 {
		return failf("act_selector_invalid", field("type", kind))
	}
	if _, nested := target["anyOf"]; nested {
		return failf("act_selector_invalid", field("type", kind))
	}
	if rawRequired, present := target["required"]; present {
		required, ok := rawRequired.([]any)
		if !ok || len(required) != 0 {
			return failf("act_selector_invalid", field("type", kind))
		}
	}
	properties, ok := target["properties"].(map[string]any)
	if !ok || len(properties) != 3 {
		return failf("act_selector_invalid", field("type", kind))
	}
	ref, found := properties["ref"].(map[string]any)
	if !found || ref["type"] != "string" {
		return failf("act_selector_invalid", field("type", kind))
	}
	if minLength, ok := schemaIntValue(ref["minLength"]); !ok || minLength != 1 {
		return failf("act_selector_invalid", field("type", kind))
	}
	if maxLength, ok := schemaIntValue(ref["maxLength"]); !ok || maxLength != 64 {
		return failf("act_selector_invalid", field("type", kind))
	}
	for _, axis := range []string{"x", "y"} {
		coordinate, found := properties[axis].(map[string]any)
		if !found || coordinate["type"] != "integer" {
			return failf("act_selector_invalid", field("type", kind))
		}
		if minimum, ok := schemaIntValue(coordinate["minimum"]); !ok || minimum != 0 {
			return failf("act_selector_invalid", field("type", kind))
		}
	}
	for _, tc := range []struct {
		name     string
		instance map[string]any
		want     bool
	}{
		{"ref", map[string]any{"ref": "n1"}, true},
		{"coords", map[string]any{"x": 1, "y": 2}, true},
		{"ref_with_coords", map[string]any{"ref": "n1", "x": 1, "y": 2}, true},
		{"half_coords", map[string]any{"x": 1}, true},
		{"empty", map[string]any{}, false},
		{"unknown_member", map[string]any{"ref": "n1", "z": 1}, false},
	} {
		if schemaAccepts(target, tc.instance) != tc.want {
			return failf("act_selector_invalid", field("type", kind))
		}
	}
	return nil
}

func schemaProperty(schema map[string]any, name string) (map[string]any, bool) {
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil, false
	}
	property, ok := properties[name].(map[string]any)
	return property, ok
}

// schemaRequiresString reports whether one decoded subschema requires name.
func schemaRequiresString(schema map[string]any, name string) bool {
	values, ok := schema["required"].([]any)
	if !ok {
		return false
	}
	for _, raw := range values {
		if value, ok := raw.(string); ok && value == name {
			return true
		}
	}
	return false
}

// schemaAccepts reports whether one decoded instance satisfies the JSON Schema
// subset the published schemas use: boolean subschemas, type, const, enum,
// minLength, maxLength, minItems, maxItems, items, minProperties, required, properties,
// additionalProperties, anyOf, oneOf, allOf, not and if/then.
// The probe uses it only to exercise published schema constraints; it never
// admits a request.
func schemaAccepts(schema any, instance any) bool {
	switch value := schema.(type) {
	case bool:
		return value
	case map[string]any:
		return schemaObjectAccepts(value, instance)
	default:
		return true
	}
}

func schemaIntValue(raw any) (int, bool) {
	switch value := raw.(type) {
	case int:
		return value, true
	case int64:
		return int(value), true
	case float64:
		if value == float64(int(value)) {
			return int(value), true
		}
	}
	return 0, false
}

// schemaObjectAccepts applies the object keywords of one decoded subschema.
func schemaObjectAccepts(schema map[string]any, instance any) bool {
	if expected, ok := schema["type"].(string); ok && !schemaTypeMatches(expected, instance) {
		return false
	}
	if constant, ok := schema["const"]; ok && !semanticEqual(constant, instance) {
		return false
	}
	if enum, ok := schema["enum"].([]any); ok {
		matched := false
		for _, allowed := range enum {
			if semanticEqual(allowed, instance) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if str, isString := instance.(string); isString {
		runes := utf8.RuneCountInString(str)
		if minLen, ok := schemaIntValue(schema["minLength"]); ok && runes < minLen {
			return false
		}
		if maxLen, ok := schemaIntValue(schema["maxLength"]); ok && runes > maxLen {
			return false
		}
	}
	if arr, isArray := instance.([]any); isArray {
		if minItems, ok := schemaIntValue(schema["minItems"]); ok && len(arr) < minItems {
			return false
		}
		if maxItems, ok := schemaIntValue(schema["maxItems"]); ok && len(arr) > maxItems {
			return false
		}
		if itemSchema, ok := schema["items"]; ok {
			for _, element := range arr {
				if !schemaAccepts(itemSchema, element) {
					return false
				}
			}
		}
	}
	if object, ok := instance.(map[string]any); ok {
		if minimum, ok := schemaIntValue(schema["minProperties"]); ok && len(object) < minimum {
			return false
		}
	}
	if required, ok := schema["required"].([]any); ok {
		object, isObject := instance.(map[string]any)
		if !isObject {
			return false
		}
		for _, raw := range required {
			name, ok := raw.(string)
			if !ok {
				return false
			}
			if _, present := object[name]; !present {
				return false
			}
		}
	}
	if properties, ok := schema["properties"].(map[string]any); ok {
		if object, isObject := instance.(map[string]any); isObject {
			for name, propertySchema := range properties {
				if value, present := object[name]; present && !schemaAccepts(propertySchema, value) {
					return false
				}
			}
			if additional, ok := schema["additionalProperties"].(bool); ok && !additional {
				for name := range object {
					if _, declared := properties[name]; !declared {
						return false
					}
				}
			}
		}
	}
	if raw, exists := schema["anyOf"]; exists {
		branches, _ := raw.([]any)
		matched := false
		for _, branch := range branches {
			if schemaAccepts(branch, instance) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if oneOf, ok := schema["oneOf"].([]any); ok {
		matched := 0
		for _, branch := range oneOf {
			if schemaAccepts(branch, instance) {
				matched++
			}
		}
		if matched != 1 {
			return false
		}
	}
	if allOf, ok := schema["allOf"].([]any); ok {
		for _, branch := range allOf {
			if !schemaAccepts(branch, instance) {
				return false
			}
		}
	}
	if excluded, ok := schema["not"]; ok && schemaAccepts(excluded, instance) {
		return false
	}
	if condition, ok := schema["if"]; ok && schemaAccepts(condition, instance) {
		if thenSchema, present := schema["then"]; present && !schemaAccepts(thenSchema, instance) {
			return false
		}
	}
	return true
}

// schemaTypeMatches applies one JSON Schema type keyword to a decoded instance.
// Integers are admitted as int, int64 or a whole float64.
func schemaTypeMatches(expected string, instance any) bool {
	switch expected {
	case "object":
		_, ok := instance.(map[string]any)
		return ok
	case "array":
		_, ok := instance.([]any)
		return ok
	case "string":
		_, ok := instance.(string)
		return ok
	case "boolean":
		_, ok := instance.(bool)
		return ok
	case "integer":
		switch value := instance.(type) {
		case int:
			return true
		case int64:
			return true
		case float64:
			return value == float64(int64(value))
		default:
			return false
		}
	case "number":
		switch instance.(type) {
		case int, int64, float64:
			return true
		default:
			return false
		}
	default:
		return true
	}
}

// checkActKeySchema asserts the key branch surface: the published key enum is
// exactly the closed whitelist (the same 59 names the service admits), and
// modifiers is a 1-4 item unique array of CTRL/ALT/SHIFT/META with no published
// default. The whole-schema semantic equality and the 14-tool count are proven
// by the caller before this focused check runs.
func checkActKeySchema(tool *sdk.Tool) *checkError {
	_, branches, failure := decodeActBranches(tool)
	if failure != nil {
		return failure
	}
	members, _ := branches["key"]["properties"].(map[string]any)
	key, declared := members["key"].(map[string]any)
	if !declared || key["type"] != "string" {
		return failf("act_key_schema_invalid")
	}
	expectedKeys := make([]string, 0, len(protocol.Keys))
	for name := range protocol.Keys {
		expectedKeys = append(expectedKeys, name)
	}
	if !sameStringSet(schemaEnumStrings(key["enum"]), expectedKeys) {
		return failf("act_key_enum_mismatch",
			field("count", strconv.Itoa(len(schemaEnumStrings(key["enum"])))))
	}
	modifiers, declared := members["modifiers"].(map[string]any)
	if !declared || modifiers["type"] != "array" {
		return failf("act_modifiers_schema_invalid")
	}
	if value, ok := modifiers["minItems"].(float64); !ok || value != 1 {
		return failf("act_modifiers_bounds_mismatch")
	}
	if value, ok := modifiers["maxItems"].(float64); !ok || value != 4 {
		return failf("act_modifiers_bounds_mismatch")
	}
	if unique, ok := modifiers["uniqueItems"].(bool); !ok || !unique {
		return failf("act_modifiers_unique_missing")
	}
	if _, published := modifiers["default"]; published {
		return failf("act_modifiers_default_published")
	}
	items, _ := modifiers["items"].(map[string]any)
	if items == nil || items["type"] != "string" ||
		!sameStringSet(schemaEnumStrings(items["enum"]), protocol.KeyModifierOrder) {
		return failf("act_modifiers_items_mismatch")
	}
	return nil
}

// schemaEnumStrings normalizes one decoded JSON Schema enum list. Any
// non-string element makes the whole value unusable.
func schemaEnumStrings(value any) []string {
	values, ok := value.([]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(values))
	for _, entry := range values {
		name, ok := entry.(string)
		if !ok {
			return nil
		}
		names = append(names, name)
	}
	return names
}

// catalogProjection mirrors the source catalog fingerprint document: tool count
// plus ordered names, descriptions and schemas, in that member order. It is
// reproduced here so the probe can prove that CatalogSnapshot and
// CatalogFingerprint describe the same source catalog instead of trusting a
// count alone.
type catalogProjection struct {
	Count int                     `json:"count"`
	Tools []catalogToolProjection `json:"tools"`
}

type catalogToolProjection struct {
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Schema      jsonlegacy.RawMessage `json:"schema"`
}

// expectedCatalogFingerprint recomputes the source fingerprint from the pure
// source snapshot. It uses the v1 encoder because that is the fixed algorithm
// in internal/mcp; the probe does not invent a second fingerprint scheme.
func expectedCatalogFingerprint() (string, error) {
	snapshot := mcpsource.CatalogSnapshot()
	projection := catalogProjection{
		Count: len(snapshot),
		Tools: make([]catalogToolProjection, 0, len(snapshot)),
	}
	for _, tool := range snapshot {
		projection.Tools = append(projection.Tools, catalogToolProjection{
			Name:        tool.Name,
			Description: tool.Description,
			Schema:      jsonlegacy.RawMessage(tool.Schema),
		})
	}
	canonical, err := jsonlegacy.Marshal(projection)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func isLowerHex64(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		switch {
		case character >= '0' && character <= '9',
			character >= 'a' && character <= 'f':
		default:
			return false
		}
	}
	return true
}

// catalogManifest is the shared fragment of both release manifests.
type catalogManifest struct {
	ReleaseVersion  string `json:"release_version"`
	ContractVersion int    `json:"contract_version"`
	ToolCatalog     struct {
		Count  int    `json:"count"`
		SHA256 string `json:"sha256"`
	} `json:"tool_catalog"`
}

func readCatalogManifest(path string) (catalogManifest, error) {
	var manifest catalogManifest
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, err
	}
	if err := jsonlegacy.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	return manifest, nil
}

// catalogIdentityCheck verifies the source fingerprint and, when the operator
// supplies manifests, that every manifest publishes this build's release,
// contract and catalog. A live catalog that only passes a count check cannot
// reach this point.
func (p *probe) catalogIdentityCheck() bool {
	fingerprint := mcpsource.CatalogFingerprint()
	if !isLowerHex64(fingerprint) {
		p.reporter.fail("catalog_fingerprint", "fingerprint_shape_invalid")
		return false
	}
	recomputed, err := expectedCatalogFingerprint()
	if err != nil {
		p.reporter.fail("catalog_fingerprint", "fingerprint_recompute_failed")
		return false
	}
	if recomputed != fingerprint {
		p.reporter.fail("catalog_fingerprint", "fingerprint_snapshot_mismatch")
		return false
	}
	wantContract, err := strconv.Atoi(protocol.ContractVersion)
	if err != nil {
		p.reporter.fail("catalog_fingerprint", "source_contract_invalid")
		return false
	}
	for _, path := range p.manifests {
		manifest, err := readCatalogManifest(path)
		if err != nil {
			p.reporter.fail("catalog_manifest", "manifest_unreadable", field("file", path))
			return false
		}
		if manifest.ReleaseVersion != protocol.ReleaseVersion {
			p.reporter.fail("catalog_manifest", "manifest_release_mismatch", field("file", path))
			return false
		}
		if manifest.ContractVersion != wantContract {
			p.reporter.fail("catalog_manifest", "manifest_contract_mismatch", field("file", path))
			return false
		}
		if manifest.ToolCatalog.Count != len(toolNames) {
			p.reporter.fail("catalog_manifest", "manifest_count_mismatch",
				field("file", path), field("count", strconv.Itoa(manifest.ToolCatalog.Count)))
			return false
		}
		if manifest.ToolCatalog.SHA256 != fingerprint {
			p.reporter.fail("catalog_manifest", "manifest_fingerprint_mismatch", field("file", path))
			return false
		}
		p.reporter.pass("catalog_manifest",
			field("file", path), field("count", strconv.Itoa(manifest.ToolCatalog.Count)),
			field("release", manifest.ReleaseVersion),
			field("contract", strconv.Itoa(manifest.ContractVersion)),
			"sha256=match")
	}
	p.reporter.pass("catalog_fingerprint",
		field("sha256", fingerprint), field("tools", strconv.Itoa(len(toolNames))))
	return true
}
