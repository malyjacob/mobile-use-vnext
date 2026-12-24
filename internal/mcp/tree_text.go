package mcp

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

const (
	treeTextIndentUnit = "                                                                "
	treeTextHexDigits  = "0123456789abcdef"
)

// renderTreeText projects the tree or inspection material already present in
// one result as a deterministic line-oriented block. It never captures, never
// expands a delta and keeps no state: the same result always renders to the same
// bytes. A false result means the caller must use canonical JSON.
func renderTreeText(result *protocol.Result) (string, bool) {
	if result == nil {
		return "", false
	}
	if observation := result.Observation; observation != nil && observation.Tree != nil {
		switch {
		case observation.Tree.Full != nil && observation.Tree.Delta == nil:
			return treetext.EncodeFull(observation.ID, observation.Tree.Full)
		case observation.Tree.Delta != nil && observation.Tree.Full == nil:
			return treetext.EncodeDelta(observation.ID, observation.Tree.Delta)
		default:
			return "", false
		}
	}
	if result.Inspection != nil {
		return renderInspectionText(result.Inspection)
	}
	return "", false
}

// treeTextBuffer accumulates one complete block. The total is retained for one
// allocation in finish; content is never discarded based on size.
type treeTextBuffer struct {
	total int
	store []byte
}

func (b *treeTextBuffer) write(value string) {
	b.total += len(value)
	b.store = append(b.store, value...)
}

func (b *treeTextBuffer) writeInt(value int) {
	b.write(strconv.Itoa(value))
}

// treeTextBlock is one header, a blank line, the body and a trailer. The trailer
// line ends with a newline; a missing trailer in host output means host
// truncation.
type treeTextBlock struct {
	header  string
	body    treeTextBuffer
	trailer string
}

func (b *treeTextBlock) finish() (string, bool) {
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

func renderInspectionText(view *protocol.InspectionView) (string, bool) {
	if !validateInspection(view) {
		return "", false
	}
	body := treeTextBuffer{}
	nodes, entries := 0, 0
	treeScope := protocol.Scope
	viewName := view.View
	extra := ""
	switch view.Scope {
	case "tree":
		treeScope = view.Tree.Scope
		viewName = view.Tree.View
		nodes, entries = writeSubtree(&body, view.Tree.Root, 0, nil)
	case "ref", "target":
		extra = " matches=" + strconv.Itoa(view.Matches) + " total=" + strconv.Itoa(view.Total)
		extra += queryCounts(view.TargetTotal, view.Unknown, view.UnknownTotal)
		extra += " truncated=" + strconv.FormatBool(view.Truncated)
		for i, block := range view.Blocks {
			if i != 0 {
				body.write("\n")
			}
			writeInspectionMark(&body, block.Marks[0])
			if block.ContextTruncated {
				body.write(" context_truncated=true")
			}
			body.write("\n")
			if len(block.Context) > 0 {
				body.write("context\n")
				for _, item := range block.Context {
					body.write("  " + item.Relation + " " + item.Ref + " " + string(item.Role))
					if item.Text != "" {
						body.write(" ")
						writeJSONString(&body, item.Text)
					}
					if item.Shortened {
						body.write(" shortened=true")
					}
					body.write("\n")
				}
			}
			body.write("subtree\n")
			n, e := writeSubtree(&body, block.Root, 1, block.Marks[1:])
			nodes += n
			entries += e
		}
	}
	header := "inspect v5 scope=" + view.Scope +
		" observation=" + view.ObservationID +
		" revision=" + strconv.Itoa(view.Revision) +
		" captured_at=" + view.CapturedAt +
		" tree_scope=" + treeScope +
		" view=" + viewName + extra +
		" nodes=" + strconv.Itoa(nodes) + " entries=" + strconv.Itoa(entries)
	block := treeTextBlock{header: header, body: body, trailer: "end inspect"}
	return block.finish()
}

func queryCounts(targetTotal *int, unknown []string, unknownTotal *int) string {
	extra := ""
	if targetTotal != nil {
		extra += " target_total=" + strconv.Itoa(*targetTotal)
	}
	if unknownTotal != nil {
		extra += " unknown=[" + strings.Join(unknown, " ") + "] unknown_total=" + strconv.Itoa(*unknownTotal)
	}
	return extra
}

func writeInspectionMark(body *treeTextBuffer, mark protocol.InspectionMark) {
	body.write(mark.Kind + " " + mark.Ref + " hit " + strings.Join(mark.Hit, " "))
}

func writeBounds(body *treeTextBuffer, bounds *protocol.Bounds) {
	body.write("[")
	body.writeInt(bounds.Left)
	body.write(",")
	body.writeInt(bounds.Top)
	body.write(",")
	body.writeInt(bounds.Right)
	body.write(",")
	body.writeInt(bounds.Bottom)
	body.write("]")
}

// writeSubtree writes one explicit inspect v5 subtree.
func writeSubtree(body *treeTextBuffer, root *protocol.ReadNode, depth int, marks []protocol.InspectionMark) (int, int) {
	if root == nil {
		return 0, 0
	}
	type pendingNode struct {
		node  *protocol.ReadNode
		depth int
	}
	stack := []pendingNode{{node: root, depth: depth}}
	nodes, entries := 0, 0
	for len(stack) > 0 {
		entry := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		writeIndent(body, entry.depth)
		writeNodeContent(body, entry.node)
		// Validation establishes preorder for both the mark list and subtree.
		if len(marks) > 0 && marks[0].Ref == entry.node.Ref {
			body.write(" | ")
			writeInspectionMark(body, marks[0])
			marks = marks[1:]
		}
		body.write("\n")
		nodes += len(entry.node.Refs())
		entries++

		for index := len(entry.node.Children) - 1; index >= 0; index-- {
			stack = append(stack, pendingNode{
				node:  entry.node.Children[index],
				depth: entry.depth + 1,
			})
		}
	}
	return nodes, entries
}

func writeIndent(body *treeTextBuffer, depth int) {
	spaces := depth * 2
	for spaces > 0 {
		chunk := spaces
		if chunk > len(treeTextIndentUnit) {
			chunk = len(treeTextIndentUnit)
		}
		body.write(treeTextIndentUnit[:chunk])
		spaces -= chunk
	}
}

func writeNodeContent(body *treeTextBuffer, node *protocol.ReadNode) {
	if node.IsChain() {
		body.write("chain [" + strings.Join(node.Chain, " ") + "]")
	} else {
		body.write(node.Ref)
	}
	body.write(" " + string(node.Role))
	writeNodeColumns(body, node)
}

func writeNodeColumns(body *treeTextBuffer, node *protocol.ReadNode) {
	writeNodeGeometry(body, node)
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
	writeExplicitActions(body, node.Actions)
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
	// checked defaults to known false for a complete node; only true and
	// unknown are written.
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
	if node.Context {
		body.write(" context")
	}
}

func writeNodeGeometry(body *treeTextBuffer, node *protocol.ReadNode) {
	if node.Bounds.Kind == protocol.GeometryHidden {
		return
	}
	body.write(" ")
	if node.Bounds.Kind == protocol.GeometryUnknown {
		body.write("-")
		return
	}
	writeBounds(body, &node.Bounds.Rect)
}

func writeExplicitActions(body *treeTextBuffer, actions []protocol.Action) {
	for _, action := range actions {
		body.write(" ")
		body.write(string(action))
	}
}

// writeDefaultFalseFlag writes a true or null value; a known false is the
// default and is omitted.
func writeDefaultFalseFlag(body *treeTextBuffer, name string, value *bool) {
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
// escaping. Invalid UTF-8 becomes U+FFFD; control characters use the short
// escapes for newline, tab and carriage return and \u00XX otherwise.
func writeJSONString(body *treeTextBuffer, value string) {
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
						string(treeTextHexDigits[character>>4]) +
						string(treeTextHexDigits[character&0x0f])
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

// validateV4ObservationToken is shared by result grouping and tree rendering.
func validateV4ObservationToken(value string) bool {
	return len(value) > 1 && len(value) <= protocol.MaxReferenceLen &&
		value[0] == 'O' && resultToken(value)
}

// The shared validator checks geometry, block order, counts and hit ownership.
// The text format also needs valid header tokens and explicit node columns.
func validateInspection(view *protocol.InspectionView) bool {
	if view == nil || !validateV4ObservationToken(view.ObservationID) ||
		!resultToken(view.CapturedAt) || view.Validate() != nil {
		return false
	}
	if view.Tree != nil {
		return view.Tree.Format == "full" && view.Tree.Scope == protocol.Scope && validInspectionColumns(view.Tree.Root)
	}
	for _, block := range view.Blocks {
		if !validInspectionColumns(block.Root) {
			return false
		}
	}
	return true
}

// Invalid enums or identifiers could otherwise become extra tokens in text.
func validInspectionColumns(n *protocol.ReadNode) bool {
	if !n.Role.Valid() || n.Axis != "" && !n.Axis.Valid() || n.IsChain() && (n.Ref != "" || len(n.Chain) < 2) {
		return false
	}
	for _, ref := range n.Refs() {
		if !protocol.ValidPublicRef(ref) {
			return false
		}
	}
	for _, action := range n.Actions {
		if !action.Valid() {
			return false
		}
	}
	for _, child := range n.Children {
		if !validInspectionColumns(child) {
			return false
		}
	}
	return true
}
