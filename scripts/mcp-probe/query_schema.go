package main

// The live-vs-source catalog check catches transport drift. Pin the selector
// shape independently so a simultaneous source/catalog mistake is detected.
func checkQuerySchema(tool string, schema schemaView, tree any) *checkError {
	wait := tool == "wait_for"
	required := []string{"reference"}
	fields := []string{"reference", "ref", "target", "state"}
	referencePattern := "^O"
	if wait {
		required = append(required, "timeout_s")
		fields = []string{"reference", "timeout_s", "target", "state", "until", "stable", "full", "image"}
		referencePattern = "^[OP]"
	}
	document, _ := tree.(map[string]any)
	reference, _ := schemaProperty(document, "reference")
	if !sameStringSet(schema.Required, required) || len(schema.Properties) != len(fields) ||
		reference["type"] != "string" || reference["pattern"] != referencePattern || reference["maxLength"] != float64(64) {
		return failf("query_schema_shape", field("tool", tool))
	}
	for _, name := range fields {
		if _, ok := schemaProperty(document, name); !ok {
			return failf("query_schema_member_missing", field("tool", tool), field("member", name))
		}
	}
	if wait {
		timeout, _ := schemaProperty(document, "timeout_s")
		until, _ := schemaProperty(document, "until")
		if timeout["type"] != "integer" || timeout["minimum"] != float64(1) || timeout["maximum"] != float64(40) ||
			until["type"] != "string" || !sameStringSet(schemaEnumStrings(until["enum"]), []string{"exists", "absent", "unique"}) {
			return failf("wait_for_schema_mismatch")
		}
		for _, key := range []string{"stable", "full", "image"} {
			property, _ := schemaProperty(document, key)
			if property["type"] != "boolean" || property["default"] != false {
				return failf("wait_for_schema_mismatch")
			}
		}
	} else {
		ref, _ := schemaProperty(document, "ref")
		if ref["type"] != "string" || ref["pattern"] != "^n[1-9][0-9]*$" || ref["maxLength"] != float64(64) {
			return failf("inspect_ref_schema_mismatch")
		}
	}
	target, _ := schemaProperty(document, "target")
	state, _ := schemaProperty(document, "state")
	for name, size := range map[string]int{"target": 4, "state": 5} {
		sub, _ := schemaProperty(document, name)
		props, _ := sub["properties"].(map[string]any)
		if sub["type"] != "object" || len(props) != size || sub["additionalProperties"] != false || sub["minProperties"] != float64(1) {
			return failf("query_schema_object", field("member", name))
		}
	}
	for key, values := range map[string][]string{
		"match":  {"contains", "exact", "regex"},
		"role":   {"group", "text", "button", "input", "checkbox", "radio", "switch", "toggle", "scroll", "image", "view"},
		"action": {"tap", "long_press", "text", "swipe"},
	} {
		prop, _ := schemaProperty(target, key)
		if prop["type"] != "string" || !sameStringSet(schemaEnumStrings(prop["enum"]), values) {
			return failf("query_schema_enum", field("member", key))
		}
	}
	for _, key := range []string{"checked", "selected", "enabled", "focused"} {
		prop, _ := schemaProperty(state, key)
		if prop["type"] != "boolean" {
			return failf("query_schema_state", field("member", key))
		}
	}
	text, _ := schemaProperty(target, "text")
	value, _ := schemaProperty(state, "value")
	if text["type"] != "string" || text["minLength"] != float64(1) || text["maxLength"] != float64(256) ||
		value["type"] != "string" || value["maxLength"] != float64(256) {
		return failf("query_schema_text_invalid")
	}

	type obj = map[string]any
	for _, pair := range []struct {
		args obj
		want bool
	}{
		{obj{}, true},
		{obj{"target": obj{"role": "button"}}, true},
		{obj{"target": obj{"action": "tap"}}, true},
		{obj{"target": obj{"text": "X", "match": "exact"}, "state": obj{"checked": false, "value": ""}}, true},
		{obj{"target": obj{}}, false},
		{obj{"target": obj{"role": "button", "match": "regex"}}, false},
		{obj{"target": obj{"text": "X"}, "state": obj{}}, false},
		{obj{"state": obj{"enabled": true}}, false},
		{obj{"ref": "n2"}, !wait},
		{obj{"ref": "n2", "target": obj{"text": "X"}}, false},
		{obj{"until": "absent"}, false},
		{obj{"until": "absent", "target": obj{"text": "X"}}, wait},
	} {
		pair.args["reference"] = "O1"
		if wait {
			pair.args["timeout_s"] = 2
		}
		if schemaAccepts(tree, pair.args) != pair.want {
			return failf("query_schema_combinations", field("tool", tool))
		}
	}
	return nil
}
