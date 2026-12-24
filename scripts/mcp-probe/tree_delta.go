package main

import "strings"

// deltaDeclarations checks facts visible in one block. Membership in the
// specified full and any edges inherited from it require the actual full.
type deltaDeclarations struct {
	existing map[string]bool
	added    map[string]bool
	attached map[string]bool
	excluded map[string]bool
	root     string
}

// Trees use numeric n-ref order, including for IDs too large for an int.
func followsRef(previous, ref string) bool {
	return len(previous) < len(ref) || len(previous) == len(ref) && previous < ref
}

func validateDeltaBlocks(lines []treeBodyLine) *checkError {
	d := deltaDeclarations{
		existing: make(map[string]bool), added: make(map[string]bool),
		attached: make(map[string]bool), excluded: make(map[string]bool),
	}
	previousParent := ""
	for start := 0; start < len(lines); {
		header := lines[start]
		if header.blank || header.depth != 0 {
			return failf("text_tree_body_invalid")
		}
		end := start + 1
		for end < len(lines) && !lines[end].blank {
			end++
		}
		rows := lines[start+1 : end]
		if start == 0 && header.text == "updates" {
			if failure := d.validateUpdates(rows); failure != nil {
				return failure
			}
		} else {
			ref, ok := strings.CutPrefix(header.text, "children ")
			ref, clear := strings.CutSuffix(ref, " []")
			if !ok || !isPublicRef(ref) || !followsRef(previousParent, ref) || clear != (len(rows) == 0) {
				return failf("text_tree_body_invalid")
			}
			d.existing[ref] = true
			previousParent = ref
			if failure := d.validateChildren(ref, rows); failure != nil {
				return failure
			}
		}
		if end+1 == len(lines) {
			return failf("text_tree_body_invalid")
		}
		start = end + 1
	}
	// An added node never doubles as an existing ref, even in later blocks.
	for ref := range d.added {
		if d.existing[ref] {
			return failf("text_tree_body_invalid")
		}
	}
	return nil
}

func (d *deltaDeclarations) validateUpdates(rows []treeBodyLine) *checkError {
	if len(rows) == 0 {
		return failf("text_tree_body_invalid")
	}
	previous := ""
	for _, row := range rows {
		ref, columns, _ := strings.Cut(row.text, " ")
		if row.depth != 1 || !isPublicRef(ref) || !followsRef(previous, ref) {
			return failf("text_tree_body_invalid")
		}
		if _, failure := validateTreeDefinition(row.text, treeNodeRules{prefix: "text_tree", compact: true}); failure != nil {
			return failure
		}
		if role, _, _ := strings.Cut(columns, " "); role == "root" {
			if d.root != "" {
				return failf("text_tree_body_invalid")
			}
			d.root = ref
		}
		d.existing[ref] = true
		previous = ref
	}
	return nil
}

func (d *deltaDeclarations) validateChildren(parent string, rows []treeBodyLine) *checkError {
	// Only actual new node definitions open a level for descendants or @.
	var ancestors []treeGeometry
	directRefs := make(map[string]bool)
	hasRest := false
	previousRefsDepth := 0
	for _, row := range rows {
		if row.depth < 1 || row.depth > len(ancestors)+1 {
			return failf("text_tree_body_invalid")
		}
		ancestors = ancestors[:row.depth-1]
		head, tail, more := strings.Cut(row.text, " ")
		switch head {
		case "refs":
			if !more || previousRefsDepth == row.depth {
				return failf("text_tree_body_invalid")
			}
			for ref := range strings.SplitSeq(tail, " ") {
				if !isPublicRef(ref) || ref == parent || ref == d.root || d.attached[ref] || row.depth == 1 && directRefs[ref] {
					return failf("text_tree_body_invalid")
				}
				d.existing[ref] = true
				d.attached[ref] = true
				if row.depth == 1 {
					directRefs[ref] = true
				}
			}
			previousRefsDepth = row.depth
			continue
		case "rest":
			if row.depth != 1 || hasRest {
				return failf("text_tree_body_invalid")
			}
			hasRest = true
			if more {
				except, ok := strings.CutPrefix(tail, "- ")
				if !ok {
					return failf("text_tree_body_invalid")
				}
				for ref := range strings.SplitSeq(except, " ") {
					if !isPublicRef(ref) || ref == parent || ref == d.root || d.excluded[ref] || directRefs[ref] {
						return failf("text_tree_body_invalid")
					}
					d.existing[ref] = true
					d.excluded[ref] = true
					directRefs[ref] = true
				}
			}
		default:
			role, _, _ := strings.Cut(tail, " ")
			if !isPublicRef(head) || d.added[head] || role == "root" {
				return failf("text_tree_body_invalid")
			}
			node, failure := validateTreeDefinition(row.text, treeNodeRules{prefix: "text_tree", compact: true, ancestors: ancestors})
			if failure != nil {
				return failure
			}
			d.added[head] = true
			ancestors = append(ancestors, node.geometry)
		}
		previousRefsDepth = 0
	}
	return nil
}
