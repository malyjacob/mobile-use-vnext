package main

func checkActWaitSchema(tree any) *checkError {
	doc, _ := tree.(map[string]any)
	wait, ok := schemaProperty(doc, "wait_for")
	if !ok || wait["type"] != "object" || wait["additionalProperties"] != false {
		return failf("act_wait_schema_missing_or_open")
	}
	if failure := checkQuerySchema("act", wait); failure != nil {
		return failure
	}
	type obj = map[string]any
	for _, pair := range []struct {
		args obj
		want bool
	}{
		{obj{}, true},
		{obj{"wait_for": obj{}}, true},
		{obj{"wait_for": obj{"target": obj{"role": "input"}, "until": "unique"}, "image": true}, true},
		{obj{"wait_for": obj{"stable": true, "timeout_s": 2}}, true},
		{obj{"wait_for": obj{"stable": true, "timeout_s": 1}}, false},
		{obj{"wait_for": obj{}, "watch": obj{}, "image": false}, false},
		{obj{"wait_for": obj{}, "watch": obj{}}, false},
		{obj{"watch": obj{}, "image": false}, true},
		{obj{"watch": obj{}, "image": true}, false},
		{obj{"wait_for": obj{"image": true}}, false},
		{obj{"wait_for": obj{"reference": "O1"}}, false},
		{obj{"full": true}, false},
	} {
		pair.args["reference"] = "O1"
		pair.args["operation"] = obj{"type": "key", "key": "BACK"}
		if schemaAccepts(doc, pair.args) != pair.want {
			return failf("act_wait_schema_combinations")
		}
	}
	return nil
}

// The live-vs-source catalog check catches transport drift. Pin the selector
// shape independently so a simultaneous source/catalog mistake is detected.
func checkQuerySchema(tool string, tree any) *checkError {
	nested := tool == "act"
	wait := nested || tool == "wait_for"
	required := []string{"reference"}
	fields := []string{"reference", "ref", "target", "state"}
	referencePattern := "^O"
	if nested {
		required = nil
		fields = []string{"timeout_s", "target", "state", "until", "stable", "full"}
	} else if wait {
		required = append(required, "timeout_s")
		fields = []string{"reference", "timeout_s", "target", "state", "until", "stable", "full", "image"}
		referencePattern = "^[OP]"
	}
	document, _ := tree.(map[string]any)
	properties, _ := document["properties"].(map[string]any)
	reference, _ := schemaProperty(document, "reference")
	if !sameStringSet(schemaEnumStrings(document["required"]), required) || len(properties) != len(fields) ||
		!nested && (reference["type"] != "string" || reference["pattern"] != referencePattern || reference["maxLength"] != float64(64)) {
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
		if value, hasDefault := timeout["default"]; hasDefault != nested || nested && value != float64(5) {
			return failf("wait_for_schema_default", field("tool", tool))
		}
		if timeout["type"] != "integer" || timeout["minimum"] != float64(1) || timeout["maximum"] != float64(40) ||
			until["type"] != "string" || !sameStringSet(schemaEnumStrings(until["enum"]), []string{"exists", "absent", "unique"}) {
			return failf("wait_for_schema_mismatch")
		}
		flags := []string{"stable", "full"}
		if !nested {
			flags = append(flags, "image")
		}
		for _, key := range flags {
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
		if !nested {
			pair.args["reference"] = "O1"
		}
		if tool == "wait_for" {
			pair.args["timeout_s"] = 2
		}
		if schemaAccepts(tree, pair.args) != pair.want {
			return failf("query_schema_combinations", field("tool", tool))
		}
	}
	return nil
}
