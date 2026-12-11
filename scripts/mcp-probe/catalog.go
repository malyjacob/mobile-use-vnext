package main

import (
	"crypto/sha256"
	"encoding/hex"
	jsonlegacy "encoding/json"
	"encoding/json/v2"
	"os"
	"strconv"
	"strings"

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

// checkActSchemas runs the focused act surface checks after the whole-schema
// semantic equality and the 14-tool count have already passed.
func checkActSchemas(tool *sdk.Tool) *checkError {
	if failure := checkActScrollSchema(tool); failure != nil {
		return failure
	}
	return checkActGestureSchema(tool)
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

// actSchemaProperty is the probe's explicit view of one act operation member.
// Only the members this check asserts are declared; everything else is ignored
// after the semantic source comparison has already proven the whole schema.
// Enum is decoded generically because the act schema also publishes numeric
// enums inside the nested watch member.
type actSchemaProperty struct {
	Type        string                       `json:"type"`
	Enum        []any                        `json:"enum"`
	Minimum     *int                         `json:"minimum"`
	Maximum     *int                         `json:"maximum"`
	MinItems    *int                         `json:"minItems"`
	MaxItems    *int                         `json:"maxItems"`
	UniqueItems *bool                        `json:"uniqueItems"`
	Items       *actSchemaProperty           `json:"items"`
	Properties  map[string]actSchemaProperty `json:"properties"`
}

// actPropertyEnumStrings returns the string members of one generic enum.
func actPropertyEnumStrings(property actSchemaProperty) []string {
	names := make([]string, 0, len(property.Enum))
	for _, entry := range property.Enum {
		name, ok := entry.(string)
		if !ok {
			return nil
		}
		names = append(names, name)
	}
	return names
}

// actToolSchema is the top-level property view of the act input schema.
type actToolSchema struct {
	Properties map[string]actSchemaProperty `json:"properties"`
}

// checkActScrollSchema asserts the live act tool declares the scroll surface:
// operation.type includes scroll, all four scroll members are published, the
// shared direction enum publishes the six scroll and pinch values, the shared
// amount enum publishes the four scroll tiers plus the two pinch tiers and
// duration_ms is bounded by 50/2000. The scroll branch condition itself is
// proven by checkActGestureSchema. The whole-schema semantic equality and the
// 14-tool count are proven by the caller before this focused check runs.
func checkActScrollSchema(tool *sdk.Tool) *checkError {
	if tool == nil {
		return failf("act_tool_missing")
	}
	encoded, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return failf("act_schema_unusable")
	}
	var schema actToolSchema
	if err := json.Unmarshal(encoded, &schema); err != nil {
		return failf("act_schema_unusable")
	}
	operation, declared := schema.Properties["operation"]
	if !declared {
		return failf("act_operation_missing")
	}
	actionType, declared := operation.Properties["type"]
	if !declared {
		return failf("act_type_missing")
	}
	if !containsString(actPropertyEnumStrings(actionType), "scroll") {
		return failf("act_type_scroll_missing")
	}
	for _, member := range []string{"container", "direction", "amount", "duration_ms"} {
		if _, present := operation.Properties[member]; !present {
			return failf("act_scroll_member_missing", field("member", member))
		}
	}
	if !sameStringSet(actPropertyEnumStrings(operation.Properties["direction"]),
		[]string{"up", "down", "left", "right", "expand", "contract"}) {
		return failf("act_direction_enum_mismatch")
	}
	if !sameStringSet(actPropertyEnumStrings(operation.Properties["amount"]),
		[]string{"step", "half", "page", "full", "small", "normal"}) {
		return failf("act_amount_enum_mismatch",
			field("amount", strings.Join(actPropertyEnumStrings(operation.Properties["amount"]), "|")))
	}
	duration := operation.Properties["duration_ms"]
	if duration.Minimum == nil || duration.Maximum == nil ||
		*duration.Minimum != 50 || *duration.Maximum != 2000 {
		return failf("act_duration_bounds_mismatch",
			field("minimum", integerString(duration.Minimum)),
			field("maximum", integerString(duration.Maximum)))
	}
	return nil
}

// checkActGestureSchema asserts the conditional act surface the two coordinate
// gestures add: the eight-type enum, the six-value shared direction and amount
// enums, the scroll/pinch/double_tap conditions in allOf, and the concrete
// instances those conditions must admit and reject. Merely widening the
// top-level enums would admit pinch+down, so the branch evaluation is the
// load-bearing assertion. The whole-schema semantic equality and the 14-tool
// count are proven by the caller before this focused check runs.
func checkActGestureSchema(tool *sdk.Tool) *checkError {
	if tool == nil {
		return failf("act_tool_missing")
	}
	encoded, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return failf("act_schema_unusable")
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return failf("act_schema_unusable")
	}
	properties, _ := document["properties"].(map[string]any)
	operation, _ := properties["operation"].(map[string]any)
	members, _ := operation["properties"].(map[string]any)
	if operation == nil || members == nil {
		return failf("act_operation_missing")
	}

	types := actMemberEnum(members, "type")
	for _, gesture := range []string{"double_tap", "pinch"} {
		if !containsString(types, gesture) {
			return failf("act_gesture_type_missing", field("type", gesture))
		}
	}
	if len(types) != 8 || !sameStringSet(types, []string{
		"tap", "long_press", "text", "swipe", "scroll", "key", "double_tap", "pinch",
	}) {
		return failf("act_type_enum_mismatch", field("count", strconv.Itoa(len(types))))
	}
	if !sameStringSet(actMemberEnum(members, "direction"),
		[]string{"up", "down", "left", "right", "expand", "contract"}) {
		return failf("act_direction_enum_mismatch")
	}
	if !sameStringSet(actMemberEnum(members, "amount"),
		[]string{"step", "half", "page", "full", "small", "normal"}) {
		return failf("act_amount_enum_mismatch")
	}

	scroll, ok := actConditionalThen(operation, "scroll")
	if !ok {
		return failf("act_scroll_condition_missing")
	}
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

	pinch, ok := actConditionalThen(operation, "pinch")
	if !ok {
		return failf("act_pinch_condition_missing")
	}
	for _, member := range []string{"target", "direction"} {
		if !schemaRequiresString(pinch, member) {
			return failf("act_pinch_required_missing", field("member", member))
		}
	}
	if direction, found := schemaProperty(pinch, "direction"); !found ||
		!sameStringSet(schemaEnumStrings(direction["enum"]), []string{"expand", "contract"}) {
		return failf("act_pinch_direction_condition_mismatch")
	}
	if amount, found := schemaProperty(pinch, "amount"); !found ||
		!sameStringSet(schemaEnumStrings(amount["enum"]), []string{"small", "normal"}) ||
		amount["default"] != "normal" {
		return failf("act_pinch_amount_condition_mismatch")
	}
	if target, found := schemaProperty(pinch, "target"); !found ||
		!schemaRequiresString(target, "x") || !schemaRequiresString(target, "y") ||
		!schemaForbidsRequired(target, "ref") {
		return failf("act_pinch_target_condition_mismatch")
	}

	doubleTap, ok := actConditionalThen(operation, "double_tap")
	if !ok {
		return failf("act_double_tap_condition_missing")
	}
	if !schemaRequiresString(doubleTap, "target") {
		return failf("act_double_tap_required_missing")
	}
	if target, found := schemaProperty(doubleTap, "target"); !found ||
		!schemaRequiresString(target, "x") || !schemaRequiresString(target, "y") ||
		!schemaForbidsRequired(target, "ref") {
		return failf("act_double_tap_target_condition_mismatch")
	}
	rawMembers, _ := doubleTap["properties"].(map[string]any)
	for _, member := range []string{"direction", "amount"} {
		if rawMembers[member] != false {
			return failf("act_double_tap_member_not_forbidden", field("member", member))
		}
	}

	instances := []struct {
		name   string
		fields map[string]any
		want   bool
	}{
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
	return nil
}

// actConditionalThen returns the allOf then subschema whose if selects one
// operation type.
func actConditionalThen(operation map[string]any, actionType string) (map[string]any, bool) {
	branches, ok := operation["allOf"].([]any)
	if !ok {
		return nil, false
	}
	for _, raw := range branches {
		branch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		condition, _ := branch["if"].(map[string]any)
		conditionMembers, _ := condition["properties"].(map[string]any)
		typeCondition, _ := conditionMembers["type"].(map[string]any)
		if typeCondition == nil || typeCondition["const"] != actionType {
			continue
		}
		then, ok := branch["then"].(map[string]any)
		return then, ok
	}
	return nil, false
}

// schemaProperty returns one object member of a decoded properties map.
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

// schemaForbidsRequired reports whether one decoded subschema forbids name
// through not.required.
func schemaForbidsRequired(schema map[string]any, name string) bool {
	excluded, ok := schema["not"].(map[string]any)
	if !ok {
		return false
	}
	return schemaRequiresString(excluded, name)
}

// schemaAccepts reports whether one decoded instance satisfies the JSON Schema
// subset the act operation schema uses: boolean subschemas, type, const, enum,
// required, properties, additionalProperties, oneOf, allOf, not and if/then.
// The probe uses it only to exercise the published branch conditions; it never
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
	if tool == nil {
		return failf("act_tool_missing")
	}
	encoded, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return failf("act_schema_unusable")
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return failf("act_schema_unusable")
	}
	properties, _ := document["properties"].(map[string]any)
	operation, _ := properties["operation"].(map[string]any)
	members, _ := operation["properties"].(map[string]any)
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

// actMemberEnum returns the string enum of one declared operation member.
func actMemberEnum(members map[string]any, name string) []string {
	property, ok := members[name].(map[string]any)
	if !ok {
		return nil
	}
	return schemaEnumStrings(property["enum"])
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
