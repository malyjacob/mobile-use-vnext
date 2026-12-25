package main

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Parse the grammar independently of the MCP renderers. Brackets and quoted
// strings stay intact, including spaces inside a list of observation refs.
func queryFields(line, prefix string, order []string) (map[string]string, *checkError) {
	tokens, failure := v4Tokens(line, prefix)
	if failure != nil {
		return nil, failure
	}
	fields := make(map[string]string, len(tokens))
	last := -1
	for _, token := range tokens {
		name, value, ok := strings.Cut(token, "=")
		rank := slices.Index(order, name)
		if !ok || value == "" || rank <= last {
			return nil, failf("text_query_field_invalid")
		}
		last = rank
		fields[name] = value
	}
	return fields, nil
}

func queryRefs(value string) ([]any, bool) {
	refs, ok := parseTreeRefListToken(value)
	if !ok || len(refs) > 20 || "["+strings.Join(refs, " ")+"]" != value {
		return nil, false
	}
	list := make([]any, len(refs))
	for i, ref := range refs {
		list[i] = ref
	}
	return list, true
}

func querySummary(fields map[string]string, obj map[string]any, inspect bool) *checkError {
	for _, key := range []string{"matches", "total", "target_total", "unknown", "unknown_total", "truncated"} {
		value, present := fields[key]
		if !present {
			continue
		}
		switch {
		case key == "unknown" || key == "matches" && !inspect:
			refs, ok := queryRefs(value)
			if !ok {
				return failf("text_query_refs_invalid")
			}
			obj[key] = refs
		case key == "truncated":
			if value != "true" && (!inspect || value != "false") {
				return failf("text_query_truncated_invalid")
			}
			obj[key] = value == "true"
		default:
			n, ok := parseNonNegativeDecimal(value)
			if !ok {
				return failf("text_query_count_invalid")
			}
			obj[key] = n
		}
	}
	return nil
}

func (p *v4Parser) decodeWait(line string) *checkError {
	fields, failure := queryFields(line, "wait ", []string{"trigger", "observation", "condition", "matches", "total", "target_total", "unknown", "unknown_total", "truncated", "elapsed_ms"})
	if failure != nil {
		return failure
	}
	elapsed, ok := parseNonNegativeDecimal(fields["elapsed_ms"])
	if !ok || !oneOf(fields["trigger"], "exists", "absent", "unique", "elapsed", "stable", "timeout") {
		return failf("text_result_wait_invalid")
	}
	obj := map[string]any{"trigger": fields["trigger"], "elapsed_ms": elapsed}
	if id := fields["observation"]; id != "" {
		if !validTreeTextO(id) {
			return failf("text_result_wait_invalid")
		}
		obj["observation_id"] = id
	}
	if condition := fields["condition"]; condition != "" {
		if !oneOf(condition, "met", "unmet", "unknown") {
			return failf("text_result_wait_invalid")
		}
		obj["condition"] = condition
	}
	if failure := querySummary(fields, obj, false); failure != nil {
		return failure
	}
	return p.set([]string{"wait"}, obj)
}

func decodeInspectionBlock(lines []string, start int, object map[string]any, seen map[string]bool) (int, *checkError) {
	fields, failure := queryFields(lines[start], "inspect v5 ", []string{"scope", "observation", "revision", "captured_at", "tree_scope", "view", "matches", "total", "target_total", "unknown", "unknown_total", "truncated", "nodes", "entries"})
	if failure != nil {
		return 0, failure
	}
	if !validTreeTextO(fields["observation"]) {
		return 0, failf("text_inspect_observation_missing")
	}
	scope := fields["scope"]
	if !oneOf(scope, "tree", "ref", "target") {
		return 0, failf("text_inspect_scope_invalid")
	}
	if fields["view"] != "detailed" || fields["tree_scope"] != "reported_visible_with_context" || fields["captured_at"] == "" {
		return 0, failf("text_inspect_view_invalid")
	}
	revision, ok := parseNonNegativeDecimal(fields["revision"])
	if !ok {
		return 0, failf("text_inspect_revision_invalid")
	}
	if failure := requireBlockSeparator(lines, start, "text_inspect_separator_invalid"); failure != nil {
		return 0, failure
	}
	end, failure := findBlockEnd(lines, start+2, "end inspect", "text_inspect_unterminated")
	if failure != nil {
		return 0, failure
	}
	body := lines[start+2 : end-1]
	obj := map[string]any{"observation_id": fields["observation"], "scope": scope, "revision": revision, "captured_at": fields["captured_at"]}
	if failure := querySummary(fields, obj, true); failure != nil {
		return 0, failure
	}
	counts := map[string]int{"nodes": 0, "entries": 0}
	if scope == "tree" {
		root, failure := decodeDetailedNodes(body, 0, nil)
		if failure != nil {
			return 0, failure
		}
		obj["tree"] = map[string]any{"format": "full", "scope": fields["tree_scope"], "view": "detailed", "root": root}
		counts["nodes"] = len(body)
	} else {
		obj["view"] = "detailed"
		blocks := []any{}
		counts["matches"] = 0
		for len(body) > 0 {
			if len(blocks) == 5 {
				return 0, failf("text_inspect_blocks_invalid")
			}
			stop := slices.Index(body, "")
			if stop < 0 {
				stop = len(body)
			}
			block, nodes, failure := decodeInspectionDetail(body[:stop])
			if failure != nil {
				return 0, failure
			}
			blocks = append(blocks, block)
			counts["nodes"] += nodes
			for _, m := range block["marks"].([]any) {
				if m.(map[string]any)["kind"] == "match" {
					counts["matches"]++
				}
			}
			if stop == len(body) {
				break
			}
			body = body[stop+1:]
			if len(body) == 0 {
				return 0, failf("text_inspect_body_invalid")
			}
		}
		obj["blocks"] = blocks
	}
	counts["entries"] = counts["nodes"]
	for key, n := range counts {
		expected, failure := treeHeaderCount(fields, key, "text_inspect")
		if failure != nil {
			return 0, failure
		}
		if failure := compareTreeBodyCount(fields, key, n, expected, "text_inspect"); failure != nil {
			return 0, failure
		}
	}
	if failure := setDecodedPath(object, seen, []string{"inspection"}, obj); failure != nil {
		return 0, failure
	}
	return end, nil
}

func inspectionMark(tokens []string) (map[string]any, *checkError) {
	if len(tokens) < 4 || !oneOf(tokens[0], "match", "unknown") || !isPublicRef(tokens[1]) || tokens[2] != "hit" {
		return nil, failf("text_inspect_mark_invalid")
	}
	hits := make([]any, 0, len(tokens)-3)
	for _, ref := range tokens[3:] {
		if !isPublicRef(ref) {
			return nil, failf("text_inspect_hit_invalid")
		}
		hits = append(hits, ref)
	}
	return map[string]any{"kind": tokens[0], "ref": tokens[1], "hit": hits}, nil
}

func decodeInspectionDetail(lines []string) (map[string]any, int, *checkError) {
	if len(lines) < 3 {
		return nil, 0, failf("text_inspect_body_invalid")
	}
	fields, failure := v4Split(lines[0])
	if failure != nil || len(fields) == 0 {
		return nil, 0, failf("text_inspect_mark_invalid")
	}
	block := map[string]any{}
	if fields[len(fields)-1] == "context_truncated=true" {
		block["context_truncated"] = true
		fields = fields[:len(fields)-1]
	}
	mark, failure := inspectionMark(fields)
	if failure != nil {
		return nil, 0, failure
	}
	marks := []any{mark}
	i := 1
	if lines[i] == "context" {
		i++
		var rows []any
		for ; i < len(lines) && strings.HasPrefix(lines[i], "  "); i++ {
			tokens, failure := v4Split(lines[i][2:])
			if failure != nil || len(tokens) < 3 || len(rows) == 3 {
				return nil, 0, failf("text_inspect_context_invalid")
			}
			row := map[string]any{"relation": tokens[0], "ref": tokens[1], "role": tokens[2]}
			if tokens[len(tokens)-1] == "shortened=true" {
				row["shortened"] = true
				tokens = tokens[:len(tokens)-1]
			}
			if len(tokens) == 4 && isTreeJSONString(tokens[3]) {
				row["text"], _ = decodeJSONValue(tokens[3])
			} else if len(tokens) != 3 {
				return nil, 0, failf("text_inspect_context_invalid")
			}
			rows = append(rows, row)
		}
		if len(rows) == 0 {
			return nil, 0, failf("text_inspect_context_invalid")
		}
		block["context"] = rows
	}
	if i >= len(lines) || lines[i] != "subtree" {
		return nil, 0, failf("text_inspect_body_invalid")
	}
	body := lines[i+1:]
	root, failure := decodeDetailedNodes(body, 1, &marks)
	if failure != nil {
		return nil, 0, failure
	}
	block["marks"], block["root"] = marks, root
	return block, len(body), nil
}

// Decode the body into its complete structured equivalent so both-mode also
// checks nested labels, hit sources, context, flags, ordering and geometry.
// A vertical bar can start a mark only as its own unquoted token.
func decodeDetailedNodes(lines []string, offset int, marks *[]any) (map[string]any, *checkError) {
	var stack []map[string]any
	for i, raw := range lines {
		line, failure := parseTreeBodyLine(raw, "text_inspect", 2)
		depth := line.depth - offset
		if failure != nil || line.blank || depth < 0 || depth > len(stack) || i > 0 && depth == 0 {
			return nil, failf("text_inspect_body_invalid")
		}
		tokens, failure := v4Split(line.text)
		if failure != nil {
			return nil, failure
		}
		if j := slices.Index(tokens, "|"); j >= 0 {
			if marks == nil || i == 0 || j == 0 {
				return nil, failf("text_inspect_mark_invalid")
			}
			m, failure := inspectionMark(tokens[j+1:])
			if failure != nil || m["ref"] != tokens[0] {
				return nil, failf("text_inspect_mark_invalid")
			}
			*marks = append(*marks, m)
			tokens = tokens[:j]
		}
		_, failure = validateTreeNodeTokens(tokens, treeNodeRules{prefix: "text_inspect", detailed: true, requireGeometry: true, rootRoleRequired: i == 0 && offset == 0})
		if failure != nil {
			return nil, failure
		}
		node := map[string]any{"ref": tokens[0], "role": tokens[1], "bounds": nil}
		if tokens[2] != "-" {
			bounds, failure := decodeJSONValue(tokens[2])
			if failure != nil {
				return nil, failf("text_inspect_body_invalid")
			}
			node["bounds"] = bounds
		}
		for _, token := range tokens[3:] {
			switch {
			case strings.HasPrefix(token, "\""):
				labels, _ := node["label"].([]any)
				label, _ := decodeJSONValue(token)
				node["label"] = append(labels, label)
			case treeActionSet[token]:
				actions, _ := node["actions"].([]any)
				node["actions"] = append(actions, token)
			case token == "context":
				node["context"] = true
			default:
				name, value, _ := strings.Cut(token, "=")
				if name == "axis" || name == "tap_confidence" {
					node[name] = value
				} else {
					decoded, failure := decodeJSONValue(value)
					if failure != nil {
						return nil, failf("text_inspect_body_invalid")
					}
					node[name] = decoded
				}
			}
		}
		if depth > 0 {
			parent := stack[depth-1]
			children, _ := parent["children"].([]any)
			parent["children"] = append(children, node)
		}
		stack = append(stack[:depth], node)
	}
	if len(stack) == 0 {
		return nil, failf("text_inspect_body_invalid")
	}
	return stack[0], nil
}

// The wire model checks detailed subtree membership and counts in every
// channel. Round-tripping also catches undeclared fields or dropped zeros.
func checkQueryFacts(object map[string]any, readable bool) *checkError {
	if value, ok := object["inspection"]; ok {
		obj, ok := value.(map[string]any)
		if !ok {
			return failf("inspection_invalid")
		}
		if _, origin := obj["origin"]; readable && !origin {
			obj = maps.Clone(obj)
			obj["origin"] = "" // metadata not carried in inspect v5
		}
		if !queryWireEqual(obj, new(protocol.InspectionView)) {
			return failf("inspection_invalid")
		}
	}
	if value, ok := object["wait"]; ok {
		for _, name := range []string{"act_watch", "watch", "image"} {
			if _, present := object[name]; present {
				return failf("wait_incompatible_member", field("member", name))
			}
		}
		var w protocol.WaitResult
		if !queryWireEqual(value, &w) {
			return failf("wait_invalid")
		}
		if w.ObservationID != "" && !validTreeTextO(w.ObservationID) {
			return failf("wait_observation_invalid")
		}
		if obs, ok := object["observation"].(map[string]any); ok {
			id, _ := obs["id"].(string)
			if w.ObservationID != "" && w.ObservationID != id ||
				w.ObservationID == "" && id != "" && oneOf(w.Trigger, "exists", "absent", "unique") {
				return failf("wait_observation_mismatch")
			}
			tree, _ := obs["tree"].(map[string]any)
			root, _ := tree["root"].(map[string]any)
			if w.ObservationID != "" && tree["format"] == treeFull && root != nil && !waitRefsOnFull(root, &w) {
				return failf("wait_refs_not_on_final_frame")
			}
		}
	}
	return nil
}

// Use the request to distinguish a target timeout from a stability timeout.
// A failed capture can retain the trigger without any published observation.
func checkActWaitDelivery(out *callResult, args map[string]any) *checkError {
	options, requested := args["wait_for"].(map[string]any)
	w, obs := out.view.Wait, out.view.Observation
	if !requested || resultOutcome(out) != outcomeExecuted || out.result.IsError {
		if w != nil {
			return failf("act_wait_unexpected")
		}
		return nil
	}
	published := obs != nil && obs.ID != ""
	if w == nil {
		if published {
			return failf("act_wait_missing")
		}
		return nil
	}
	switch {
	case options["target"] != nil:
		until, _ := options["until"].(string)
		if until == "" {
			until = "exists"
		}
		if !oneOf(w.Trigger, until, "timeout") || published && w.ObservationID == "" {
			return failf("act_wait_target_mismatch")
		}
	case options["stable"] == true:
		if !oneOf(w.Trigger, "stable", "timeout") || w.ObservationID != "" {
			return failf("act_wait_stable_mismatch")
		}
	default:
		if w.Trigger != waitTriggerElapsed {
			return failf("act_wait_elapsed_mismatch")
		}
	}
	if obs == nil || obs.Image == nil || obs.Image.Error != nil {
		if len(out.images) != 0 || args["image"] == true && obs != nil && obs.Status == observationComplete {
			return failf("act_wait_image_mismatch")
		}
		return nil
	}
	if args["image"] != true || len(out.images) != 1 || !published && !obs.Image.ReadOnly {
		return failf("act_wait_image_mismatch")
	}
	raw, failure := imageBytes(out, obs)
	if failure != nil {
		return failure
	}
	return checkNoImageCarrier(out, raw)
}

// Check membership only when the complete structured compact snapshot is
// available. A delta can legitimately omit every matched node.
func waitRefsOnFull(root map[string]any, w *protocol.WaitResult) bool {
	positions := map[string]int{}
	var visit func(map[string]any)
	visit = func(node map[string]any) {
		if ref, ok := node["ref"].(string); ok && node["role"] != "root" && node["context"] != true {
			positions[ref] = len(positions) + 1
		}
		children, _ := node["children"].([]any)
		for _, child := range children {
			c, _ := child.(map[string]any)
			visit(c)
		}
	}
	visit(root)
	for _, refs := range [][]string{w.Matches, w.Unknown} {
		last := 0
		for _, ref := range refs {
			position := positions[ref]
			if position <= last {
				return false
			}
			last = position
		}
	}
	return true
}

func queryWireEqual(raw any, typed any) bool {
	data, err := json.Marshal(raw)
	if err != nil || protocol.Decode(data, typed) != nil {
		return false
	}
	normalized, err := json.Marshal(typed)
	if err != nil {
		return false
	}
	decoded, err := decodeExactJSON(normalized)
	return err == nil && semanticEqual(raw, decoded)
}
