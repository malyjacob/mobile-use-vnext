// Package treetext encodes ordinary compact trees and deltas as tree v8 text.
package treetext

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	indentUnit = "                                                                "
	hexDigits  = "0123456789abcdef"
)

// EncodeFull renders one complete compact tree as a tree v8 block. The block
// starts with "tree v8 full" and ends with the "end tree" line and newline.
// A false result means the caller must use canonical JSON.
func EncodeFull(observationID string, tree *protocol.ReadTree) (string, bool) {
	if !protocol.ValidObservationID(observationID) || !validFullTree(tree) ||
		tree.View != protocol.ViewCompact {
		return "", false
	}
	body := textBuffer{}
	writeSubtree(&body, tree.Root)
	block := textBlock{
		header:  "tree v8 full",
		body:    body,
		trailer: "end tree",
	}
	return block.finish()
}

// EncodeDelta renders complete updates and final child lists from the delta
// alone. The named full is required to apply it, never to serialize it.
func EncodeDelta(observationID string, delta *protocol.ReadDelta) (string, bool) {
	if !protocol.ValidObservationID(observationID) || delta == nil || delta.Validate() != nil {
		return "", false
	}
	block := textBlock{header: "tree v8 delta base=" + delta.Base, trailer: "end tree"}
	body := &block.body
	if len(delta.Updates) > 0 {
		body.write("updates\n")
		for _, node := range delta.Updates {
			body.write(" ")
			writeNodeContent(body, node, false)
		}
	}
	for _, ref := range delta.ParentRefs() {
		if body.total > 0 {
			body.write("\n")
		}
		body.write("children ")
		body.write(ref)
		children := delta.Children[ref]
		if len(children) == 0 {
			body.write(" []\n")
			continue
		}
		body.write("\n")
		writeChildren(body, children, 1, nil)
	}
	return block.finish()
}

// Only a new definition can contribute geometry to its own descendants.
// The parent block, refs, rest and preceding rows never supply a rectangle.
func writeChildren(body *textBuffer, children []protocol.ReadChild, depth int, ancestor *protocol.Bounds) {
	for _, child := range children {
		writeIndent(body, depth)
		switch {
		case child.Rest:
			body.write("rest")
			if len(child.Except) > 0 {
				body.write(" -")
				writeRefs(body, child.Except)
			}
			body.write("\n")
		case child.Refs != nil:
			body.write("refs")
			writeRefs(body, child.Refs)
			body.write("\n")
		default:
			next := writeDefinition(body, child.Node, ancestor)
			writeChildren(body, child.Children, depth+1, next)
		}
	}
}

func writeRefs(body *textBuffer, refs []string) {
	for _, ref := range refs {
		body.write(" ")
		body.write(ref)
	}
}

type textBuffer struct {
	total int
	store []byte
}

func (b *textBuffer) write(value string) {
	b.total += len(value)
	b.store = append(b.store, value...)
}

func (b *textBuffer) writeInt(value int) {
	b.write(strconv.Itoa(value))
}

type textBlock struct {
	header  string
	body    textBuffer
	trailer string
}

func (b *textBlock) finish() (string, bool) {
	header := b.header + "\n\n"
	total := len(header) + b.body.total + len(b.trailer) + 1
	var builder strings.Builder
	builder.Grow(total)
	builder.WriteString(header)
	builder.Write(b.body.store)
	builder.WriteString(b.trailer)
	builder.WriteByte('\n')
	return builder.String(), true
}

func writeDefinition(body *textBuffer, node *protocol.ReadNode, ancestor *protocol.Bounds) *protocol.Bounds {
	known := node.Bounds.Kind == protocol.GeometryKnown
	writeNodeContent(body, node, known && ancestor != nil && node.Bounds.Rect == *ancestor && !node.IsChain())
	if known {
		return &node.Bounds.Rect
	}
	return ancestor
}

func writeSubtree(body *textBuffer, root *protocol.ReadNode) {
	type pendingNode struct {
		node           *protocol.ReadNode
		depth          int
		ancestorBounds *protocol.Bounds
	}
	stack := []pendingNode{{node: root}}
	for len(stack) > 0 {
		entry := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		writeIndent(body, entry.depth)
		childBounds := writeDefinition(body, entry.node, entry.ancestorBounds)
		for index := len(entry.node.Children) - 1; index >= 0; index-- {
			stack = append(stack, pendingNode{
				node:           entry.node.Children[index],
				depth:          entry.depth + 1,
				ancestorBounds: childBounds,
			})
		}
	}
}

func writeIndent(body *textBuffer, depth int) {
	for depth > 0 {
		chunk := depth
		if chunk > len(indentUnit) {
			chunk = len(indentUnit)
		}
		body.write(indentUnit[:chunk])
		depth -= chunk
	}
}

func writeNodeContent(body *textBuffer, node *protocol.ReadNode, referenceBounds bool) {
	if node.IsChain() {
		body.write("chain ")
		writeChainRefs(body, node.Chain)
		body.write(" ")
		body.write(string(node.Role))
		writeNodeColumns(body, node, false, true)
		body.write("\n")
		return
	}
	body.write(node.Ref)
	if !omitsNodeRole(node) {
		body.write(" ")
		body.write(string(node.Role))
	}
	writeNodeColumns(body, node, referenceBounds, false)
	body.write("\n")
}

func writeChainRefs(body *textBuffer, refs []string) {
	body.write("[")
	for index, ref := range refs {
		if index > 0 {
			body.write(" ")
		}
		body.write(ref)
	}
	body.write("]")
}

// omitsNodeRole applies the v8 recovery rule to an ordinary node. An unquoted
// role word in the first surviving column is always explicit, while a quoted
// label defaults to text and every other first column defaults to view.
func omitsNodeRole(node *protocol.ReadNode) bool {
	if nodeFirstColumnIsRole(node) {
		return false
	}
	defaultRole := protocol.RoleView
	if node.Bounds.Kind == protocol.GeometryHidden && len(node.Label) > 0 {
		defaultRole = protocol.RoleText
	}
	return node.Role == defaultRole
}

func nodeFirstColumnIsRole(node *protocol.ReadNode) bool {
	if node.Bounds.Kind != protocol.GeometryHidden || len(node.Label) > 0 ||
		node.Value != nil || node.Hint != nil || len(node.Actions) == 0 {
		return false
	}
	return protocol.Role(node.Actions[0]).Valid()
}

func writeNodeColumns(
	body *textBuffer,
	node *protocol.ReadNode,
	referenceBounds bool,
	explicitActions bool,
) {
	writeNodeGeometry(body, node, referenceBounds)
	for _, label := range node.Label {
		body.write(" ")
		writeJSONString(body, label)
	}
	if node.Value != nil {
		body.write(" value=")
		writeJSONString(body, *node.Value)
	}
	if node.Hint != nil {
		body.write(" hint=")
		writeJSONString(body, *node.Hint)
	}
	if explicitActions {
		writeExplicitActions(body, node.Actions)
	} else {
		writeOrdinaryActions(body, node.Role, node.Actions)
	}
	if c := node.TapConfidence; c != "" && c != protocol.TapNative {
		body.write(" tap_confidence=")
		body.write(string(c))
	}
	if node.Enabled == nil {
		body.write(" enabled=null")
	} else if !*node.Enabled {
		body.write(" enabled=false")
	}
	writeDefaultFalseFlag(body, "focused", node.Focused)
	writeDefaultFalseFlag(body, "selected", node.Selected)
	writeDefaultFalseFlag(body, "protected", node.Protected)
	if node.Checked == nil {
		body.write(" checked=null")
	} else if *node.Checked {
		body.write(" checked=true")
	}
	if node.Axis != "" {
		body.write(" axis=")
		body.write(string(node.Axis))
	}
	if node.Resource != nil {
		body.write(" resource=")
		writeJSONString(body, *node.Resource)
	}
	// truncated is a compact delivery fact of actionable labels: it keeps the
	// fixed column between resource and context, and only the true fact is
	// written.
	if node.Truncated {
		body.write(" truncated=true")
	}
	if node.Context {
		body.write(" context")
	}
}

func writeNodeGeometry(body *textBuffer, node *protocol.ReadNode, referenceBounds bool) {
	if node.Bounds.Kind == protocol.GeometryHidden {
		return
	}
	body.write(" ")
	if node.Bounds.Kind == protocol.GeometryUnknown {
		body.write("-")
		return
	}
	if referenceBounds {
		body.write("@")
		return
	}
	writeRectangle(body, &node.Bounds.Rect)
}

func writeExplicitActions(body *textBuffer, actions []protocol.Action) {
	for _, action := range actions {
		body.write(" ")
		body.write(string(action))
	}
}

// writeOrdinaryActions makes one pass over the source list. It records whether
// the default occurs exactly once, whether other actions are strictly
// ascending, and where a restored default belongs.
func writeOrdinaryActions(body *textBuffer, role protocol.Role, actions []protocol.Action) {
	defaultAction, hasDefault := defaultRoleAction(role)
	if !hasDefault {
		writeExplicitActions(body, actions)
		return
	}
	defaultRank := actionRank(defaultAction)
	defaults := 0
	defaultPosition := -1
	insertAt := 0
	seenNonDefault := 0
	lastRank := -1
	sourceOrder := true
	for _, action := range actions {
		if action == defaultAction {
			defaults++
			if defaults == 1 {
				defaultPosition = seenNonDefault
			}
			continue
		}
		rank := actionRank(action)
		if rank < 0 || rank <= lastRank {
			sourceOrder = false
		}
		lastRank = rank
		if rank < defaultRank {
			insertAt++
		}
		seenNonDefault++
	}
	switch {
	case defaults == 0:
		writeExplicitActions(body, actions)
		body.write(" !")
		body.write(string(defaultAction))
	case defaults == 1 && sourceOrder && defaultPosition == insertAt:
		for _, action := range actions {
			if action != defaultAction {
				body.write(" ")
				body.write(string(action))
			}
		}
	default:
		writeExplicitActions(body, actions)
	}
}

func defaultRoleAction(role protocol.Role) (protocol.Action, bool) {
	switch role {
	case protocol.RoleButton:
		return protocol.ActionTap, true
	case protocol.RoleInput:
		return protocol.ActionText, true
	case protocol.RoleScroll:
		return protocol.ActionSwipe, true
	default:
		return "", false
	}
}

func actionRank(action protocol.Action) int {
	switch action {
	case protocol.ActionTap:
		return 0
	case protocol.ActionLongPress:
		return 1
	case protocol.ActionText:
		return 2
	case protocol.ActionSwipe:
		return 3
	default:
		return -1
	}
}

func writeRectangle(body *textBuffer, bounds *protocol.Bounds) {
	body.writeInt(bounds.Left)
	body.write(",")
	body.writeInt(bounds.Top)
	body.write(",")
	body.writeInt(bounds.Right)
	body.write(",")
	body.writeInt(bounds.Bottom)
}

func writeDefaultFalseFlag(body *textBuffer, name string, value *bool) {
	if value == nil {
		body.write(" ")
		body.write(name)
		body.write("=null")
		return
	}
	if *value {
		body.write(" ")
		body.write(name)
		body.write("=true")
	}
}

// writeJSONString writes a JSON string literal without encoding/json's HTML
// escaping. Invalid UTF-8 becomes U+FFFD.
func writeJSONString(body *textBuffer, value string) {
	body.write("\"")
	start := 0
	for index := 0; index < len(value); {
		character := value[index]
		if character < utf8.RuneSelf {
			escaped := ""
			switch character {
			case '"':
				escaped = "\\\""
			case '\\':
				escaped = "\\\\"
			case '\n':
				escaped = "\\n"
			case '\t':
				escaped = "\\t"
			case '\r':
				escaped = "\\r"
			default:
				if character < 0x20 {
					escaped = "\\u00" +
						string(hexDigits[character>>4]) +
						string(hexDigits[character&0x0f])
				}
			}
			if escaped != "" {
				if start < index {
					body.write(value[start:index])
				}
				body.write(escaped)
				index++
				start = index
				continue
			}
			index++
			continue
		}
		_, size := utf8.DecodeRuneInString(value[index:])
		if size == 1 {
			if start < index {
				body.write(value[start:index])
			}
			body.write("\uFFFD")
			index++
			start = index
			continue
		}
		index += size
	}
	if start < len(value) {
		body.write(value[start:])
	}
	body.write("\"")
}

func validBounds(bounds *protocol.Bounds) bool {
	return bounds == nil ||
		(bounds.Right >= bounds.Left && bounds.Bottom >= bounds.Top)
}

func validReadNodeTree(root *protocol.ReadNode, requireRoot bool) bool {
	if root == nil {
		return false
	}
	type pendingNode struct {
		node       *protocol.ReadNode
		mustBeRoot bool
	}
	stack := []pendingNode{{node: root, mustBeRoot: requireRoot}}
	for len(stack) > 0 {
		entry := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node := entry.node
		if node == nil || !node.Role.Valid() {
			return false
		}
		if len(node.Chain) > 0 {
			if node.Ref != "" || len(node.Chain) < 2 || entry.mustBeRoot {
				return false
			}
			for _, ref := range node.Chain {
				if !protocol.ValidPublicRef(ref) {
					return false
				}
			}
		} else if !protocol.ValidPublicRef(node.Ref) {
			return false
		}
		if (entry.mustBeRoot && (node.IsChain() || node.Role != protocol.RoleRoot)) ||
			!validBoundsForState(node.Bounds) ||
			(node.Axis != "" && !node.Axis.Valid()) {
			return false
		}
		// The detailed view and the compact root/context positions always keep
		// full text, so a truncation flag there is not encodable.
		if node.Truncated && (node.Context || node.Role == protocol.RoleRoot) {
			return false
		}
		if !protocol.ValidTapConfidence(node.Actions, node.TapConfidence, node.IsChain() || node.Context || node.Role == protocol.RoleRoot) {
			return false
		}
		for _, action := range node.Actions {
			if !action.Valid() {
				return false
			}
		}
		for _, child := range node.Children {
			stack = append(stack, pendingNode{node: child})
		}
	}
	return true
}

func validBoundsForState(bounds protocol.ReadBounds) bool {
	switch bounds.Kind {
	case protocol.GeometryHidden, protocol.GeometryUnknown:
		return true
	case protocol.GeometryKnown:
		return validBounds(&bounds.Rect)
	default:
		return false
	}
}

func validFullTree(tree *protocol.ReadTree) bool {
	return tree != nil && tree.Format == "full" && tree.Scope == protocol.Scope &&
		(tree.View == protocol.ViewCompact || tree.View == protocol.ViewDetailed) &&
		tree.Validate() == nil && validReadNodeTree(tree.Root, true)
}
