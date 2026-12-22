package android

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// maxHierarchyDepth is the dumpWindowHierarchy max-depth argument. It matches
// the pinned client default so neither side silently truncates the tree.
const maxHierarchyDepth = 50

// maxHierarchyNodes bounds one parse so a malformed dump cannot exhaust memory.
const maxHierarchyNodes = 20000

// maxWindowFacts bounds one frame's window list. One more window marks the
// list as overflowed instead of being silently truncated.
const maxWindowFacts = 64

// xmlElement is one decoded hierarchy element. Attribute presence is kept
// because a missing attribute must not be turned into a known default.
type xmlElement struct {
	name     string
	attrs    map[string]string
	children []*xmlElement
}

// parseHierarchyXML decodes the uiautomator dump with encoding/xml and keeps
// every element with its attribute map. Malformed XML is a controlled error,
// never an empty result.
func parseHierarchyXML(data []byte) (*xmlElement, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	var (
		stack []*xmlElement
		root  *xmlElement
		count int
	)
	for {
		token, err := decoder.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, newErr(CodeHierarchy, "the hierarchy XML could not be parsed", nil)
		}
		switch typed := token.(type) {
		case xml.StartElement:
			element := &xmlElement{name: typed.Name.Local, attrs: make(map[string]string, len(typed.Attr))}
			for _, attr := range typed.Attr {
				if _, duplicate := element.attrs[attr.Name.Local]; duplicate {
					return nil, newErr(CodeHierarchy, "duplicate hierarchy attribute", nil)
				}
				if strings.EqualFold(attr.Name.Local, "text-source") {
					if attr.Name.Space != "" || attr.Name.Local != "text-source" ||
						!validTextSource(attr.Value) {
						return nil, newErr(CodeHierarchy, "invalid text source attribute", nil)
					}
				}
				if err := validateTapAttribute(attr); err != nil {
					return nil, err
				}
				element.attrs[attr.Name.Local] = attr.Value
			}
			if len(stack) == 0 {
				if root != nil {
					// More than one top-level element is not a hierarchy
					// document; keeping the last root would turn a malformed
					// response into a plausible empty tree.
					return nil, newErr(CodeHierarchy, "the hierarchy XML is not well formed", nil)
				}
				root = element
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, element)
			}
			stack = append(stack, element)
			count++
			if count > maxHierarchyNodes {
				return nil, newErr(CodeHierarchy, "the hierarchy is too large", nil)
			}
		case xml.CharData:
			if len(stack) == 0 && strings.TrimSpace(string(typed)) != "" {
				// Character data outside the root is not an XML document.
				return nil, newErr(CodeHierarchy, "the hierarchy XML is not well formed", nil)
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, newErr(CodeHierarchy, "the hierarchy XML is not well formed", nil)
			}
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) != 0 || root == nil {
		return nil, newErr(CodeHierarchy, "the hierarchy XML is empty or truncated", nil)
	}
	return root, nil
}

// parseHierarchy filters one dump to a single logical display.
//
// A node without display-id inherits its nearest ancestor's value; a node with
// its own attribute overrides it. Only nodes whose effective display id equals
// targetDisplay are returned, preserving source order and parent links for all
// of them, including off-screen ones. A missing display id never maps to
// display zero. The second result is the traversal root of the kept tree; when
// the top-level display root itself is not on the target display, that root is
// the first kept node in source order.
func parseHierarchy(data []byte, targetDisplay, width, height int) ([]device.RawNode, int, error) {
	frame, err := parseHierarchyFrame(data, device.Display{
		ID: targetDisplay, Width: width, Height: height,
	})
	if err != nil {
		return nil, -1, err
	}
	return frame.nodes, frame.root, nil
}

// hierarchyFrame is one parsed target-display dump together with the private
// evidence that the same frame carried. The legacy node-only helper above
// drops the evidence for callers that only need the tree.
type hierarchyFrame struct {
	nodes           []device.RawNode
	root            int
	windows         []device.WindowFact
	windowKnown     bool
	windowFull      bool
	windowMalformed bool
	evidence        device.DisplayEvidence
}

// parseHierarchyFrame filters one dump to a single logical display and reads
// the private display and window evidence emitted by the managed wrapper.
// target carries the expected display identity and, for a virtual display, the
// generation whose managed name the frame must match before its own geometry
// is trusted.
func parseHierarchyFrame(data []byte, target device.Display) (*hierarchyFrame, error) {
	if target.ID < 0 {
		return nil, newErr(CodeInvalidArgs, "invalid display id", nil)
	}
	if target.Width <= 0 || target.Height <= 0 {
		return nil, newErr(CodeInvalidArgs, "invalid display size", nil)
	}
	root, err := parseHierarchyXML(data)
	if err != nil {
		return nil, err
	}
	frame := &hierarchyFrame{root: -1}
	bounds := device.Rect{Left: 0, Top: 0, Right: target.Width, Bottom: target.Height}
	var top []*xmlElement
	if root.name == "hierarchy" {
		frame.evidence, frame.windows, frame.windowKnown, frame.windowFull,
			frame.windowMalformed = parseFrameMetadata(root)
		if resolved, ok := resolveDisplayGeometry(frame.evidence, target); ok {
			// The frame's own display evidence supersedes the caller's expected
			// size, so nodes on a rotated logical display are not clipped by a
			// stale portrait bound.
			bounds = device.Rect{Left: 0, Top: 0, Right: resolved.Width, Bottom: resolved.Height}
		}
		for _, element := range root.children {
			switch element.name {
			case "windows", "display":
				// Metadata elements are not part of the node tree.
			default:
				top = append(top, element)
			}
		}
	} else {
		top = []*xmlElement{root}
	}
	builder := &hierarchyBuilder{
		target: strconv.Itoa(target.ID),
		bounds: bounds,
	}
	inherited := hierarchyBinding{display: "", parent: -1}
	for ordinal, element := range top {
		if err := builder.visit(element, inherited, 0, ordinal); err != nil {
			return nil, err
		}
	}
	if len(builder.nodes) == 0 {
		// A successfully parsed dump may legitimately contain no window on the
		// target display (a fresh virtual display has no app task). The caller
		// represents that as a synthetic empty root, not as a failed tree.
		frame.nodes = nil
		return frame, nil
	}
	linkChildren(builder.nodes)
	rootIndex := builder.keptRoot
	if rootIndex < 0 {
		rootIndex = 0
	}
	frame.nodes, frame.root = builder.nodes, rootIndex
	return frame, nil
}

// resolveDisplayGeometry applies the frame-level display evidence rules to the
// expected target display. The evidence is authoritative only when both
// readings exist, agree, carry no conflict and identify the expected display:
// LogicalID matches the target, Width/Height are positive and Rotation is in
// [0, 3]. A virtual display (ID > 0) must additionally carry the
// generation-bound managed name. Every other case, including absent or
// one-sided readings, returns the expected display unchanged so callers keep
// their previous geometry behavior.
func resolveDisplayGeometry(evidence device.DisplayEvidence, target device.Display) (device.Display, bool) {
	if evidence.Conflict || !evidence.Complete() {
		return target, false
	}
	fact := evidence.Before
	if fact.LogicalID != target.ID || fact.Width <= 0 || fact.Height <= 0 ||
		fact.Rotation < 0 || fact.Rotation > 3 {
		return target, false
	}
	if target.ID > 0 && fact.Name != "MobileUseAgent-"+target.Generation {
		return target, false
	}
	resolved := target
	resolved.Width, resolved.Height, resolved.Rotation = fact.Width, fact.Height, fact.Rotation
	return resolved, true
}

// parseFrameMetadata reads the private display and window evidence from the
// hierarchy root. Missing attributes stay missing: an absent reading is never
// turned into a known default.
func parseFrameMetadata(root *xmlElement) (
	device.DisplayEvidence, []device.WindowFact, bool, bool, bool,
) {
	if root == nil {
		return device.DisplayEvidence{}, nil, false, false, false
	}
	var evidence device.DisplayEvidence
	evidence.Before = displayFactFromAttrs(root.attrs, "display-before")
	evidence.After = displayFactFromAttrs(root.attrs, "display-after")
	evidence.Conflict = root.attrs["display-conflict"] == "true"
	known := root.attrs["window-list"] == "ok"
	var windows []device.WindowFact
	full := false
	malformed := false
	for _, child := range root.children {
		if child.name != "windows" {
			continue
		}
		for _, entry := range child.children {
			if entry.name != "window" {
				continue
			}
			if len(windows) >= maxWindowFacts {
				full = true
				break
			}
			fact, ok := windowFactFromAttrs(entry.attrs)
			if !ok {
				malformed = true
				continue
			}
			windows = append(windows, fact)
		}
	}
	return evidence, windows, known, full, malformed
}

// displayFactFromAttrs reads one IDisplayManager reading. The phase attribute
// is "ok" only when every identity member was emitted.
func displayFactFromAttrs(attrs map[string]string, phase string) device.DisplayFact {
	if attrs[phase] != "ok" {
		return device.DisplayFact{}
	}
	id, idOK := strictIntAttr(attrs["display-id"])
	width, widthOK := strictIntAttr(attrs["display-width"])
	height, heightOK := strictIntAttr(attrs["display-height"])
	rotation, rotationOK := strictIntAttr(attrs["display-rotation"])
	unique, uniqueOK := attrs["display-unique-id"]
	name, nameOK := attrs["display-name"]
	if !idOK || !widthOK || !heightOK || !rotationOK || !uniqueOK || !nameOK ||
		unique == "" || name == "" || width <= 0 || height <= 0 || id < 0 || rotation < 0 {
		return device.DisplayFact{}
	}
	return device.DisplayFact{
		Present: true, LogicalID: id, UniqueID: unique, Name: name,
		Width: width, Height: height, Rotation: rotation,
	}
}

// windowFactFromAttrs reads one <window> record. A record without valid
// geometry is not one window fact.
func windowFactFromAttrs(attrs map[string]string) (device.WindowFact, bool) {
	id, idOK := strictIntAttr(attrs["id"])
	kind, kindOK := strictIntAttr(attrs["type"])
	layer, layerOK := strictIntAttr(attrs["layer"])
	bounds, boundsOK := parseBounds(attrs["bounds"])
	if !idOK || !kindOK || !layerOK || !boundsOK || id < 0 {
		return device.WindowFact{}, false
	}
	touchable, touchableOK := parseBounds(attrs["touchable"])
	if !touchableOK {
		touchable = bounds
	}
	return device.WindowFact{
		ID: id, Type: kind, Layer: layer, Package: attrs["package"],
		Bounds: bounds, Touchable: touchable, SingleRect: attrs["rect"] == "true",
		RegionVerified: attrs["region-read"] == "true" && touchableOK && !touchable.Empty() && attrs["rect"] == "true",
	}, true
}

func strictIntAttr(raw string) (int, bool) {
	if raw == "" {
		return 0, false
	}
	value, err := strconv.Atoi(raw)
	return value, err == nil
}

// rootElementName returns the first start element's local name ("" on error).
// uiautomator wraps the dump in a <hierarchy> element; a bare node is accepted
// so single-node fixtures behave like the device output.
func rootElementName(data []byte) string {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return ""
		}
		if start, ok := token.(xml.StartElement); ok {
			return start.Name.Local
		}
	}
}

// hierarchyBinding is the inherited display binding for a subtree.
type hierarchyBinding struct {
	display   string
	parent    int
	windowID  int
	hasWindow bool
	// Legacy nodes may inherit display and window independently. Only an
	// explicit pair or a continuous chain of matching window IDs can attest
	// to the display of a node marked window-meta-missing.
	provenWindowDisplay bool
}

type hierarchyBuilder struct {
	target   string
	bounds   device.Rect
	nodes    []device.RawNode
	keptRoot int
	hasKept  bool
}

// visit evaluates one element and then its children with the new binding.
func (b *hierarchyBuilder) visit(element *xmlElement, inherited hierarchyBinding, depth, ordinal int) error {
	if depth > maxHierarchyDepth {
		return newErr(CodeHierarchy, "the hierarchy is deeper than the supported limit", nil)
	}
	display := inherited.display
	parent := inherited.parent
	windowID, hasWindow := inherited.windowID, inherited.hasWindow
	invalidWindow := false
	ownWindow, hasOwnWindow := element.attrs["window-id"]
	if hasOwnWindow {
		if parsed, err := strconv.Atoi(ownWindow); err == nil && parsed >= 0 {
			windowID, hasWindow = parsed, true
		} else {
			invalidWindow = true
			hasWindow = false
		}
	}
	own, explicitDisplay := element.attrs["display-id"]
	proven := hasOwnWindow && hasWindow && windowID <= maxAndroidInt
	if explicitDisplay {
		proven = proven && validDisplayBinding(own)
	} else {
		proven = proven && inherited.provenWindowDisplay && windowID == inherited.windowID
	}
	missing := element.attrs["window-meta-missing"] == "true"
	if missing {
		_, textSource := element.attrs["text-source"]
		if explicitDisplay || textSource || !proven {
			return newErr(CodeHierarchy, "unresolved window metadata", nil)
		}
	}
	if explicitDisplay {
		display = own
		if own != inherited.display {
			// An explicit override breaks the inherited chain. The nearest kept
			// ancestor only remains the parent when it is still on this display.
			if inherited.display != b.target {
				parent = -1
			}
		}
	}
	if display == b.target {
		node, err := b.convert(element, parent, windowID, hasWindow, invalidWindow)
		if err != nil {
			return err
		}
		index := len(b.nodes)
		node.TapEvidence.SourceOrdinal = ordinal
		node.TapEvidence.Detached = depth > 0 && inherited.display != b.target
		node.TapEvidence.WindowMetaMissing = missing
		node.Index = index
		node.Depth = depth
		if parent >= 0 {
			parentNode := &b.nodes[parent]
			parentNode.Children = append(parentNode.Children, index)
		}
		b.nodes = append(b.nodes, node)
		if !b.hasKept || (parent < 0 && depth < b.nodes[b.keptRoot].Depth) {
			b.keptRoot = index
			b.hasKept = true
		}
		parent = index
	} else if inherited.display == b.target && inherited.parent >= 0 {
		b.nodes[inherited.parent].TapEvidence.FilteredChild = true
	}
	next := hierarchyBinding{
		display: display, parent: parent, windowID: windowID, hasWindow: hasWindow,
		provenWindowDisplay: proven,
	}
	for childOrdinal, child := range element.children {
		if err := b.visit(child, next, depth+1, childOrdinal); err != nil {
			return err
		}
	}
	return nil
}

// convert builds one raw node from its element attributes.
func (b *hierarchyBuilder) convert(element *xmlElement, parent, windowID int,
	hasWindow, invalidWindow bool,
) (device.RawNode, error) {
	node := device.RawNode{Parent: parent, DisplayID: displayIDOf(b.target)}
	node.TapEvidence = readTapEvidence(element.attrs)
	node.Text, node.TextSet = element.attrs["text"]
	node.TextSource = element.attrs["text-source"]
	node.Description, node.DescSet = element.attrs["content-desc"]
	node.ResourceID, node.ResourceSet = element.attrs["resource-id"]
	node.ClassName = element.attrs["class"]
	if order, err := strconv.ParseUint(element.attrs["drawing-order"], 10, 31); err == nil {
		node.DrawingOrder, node.HasDrawingOrder = int(order), true
	}
	node.Package = element.attrs["package"]

	applyFlag(&node.HasEnabled, &node.Enabled, element.attrs, "enabled")
	applyFlag(&node.HasChecked, &node.Checked, element.attrs, "checked")
	applyFlag(&node.HasSelected, &node.Selected, element.attrs, "selected")
	applyFlag(&node.HasFocused, &node.Focused, element.attrs, "focused")
	applyFlag(&node.HasClickable, &node.Clickable, element.attrs, "clickable")
	applyFlag(&node.HasLongClick, &node.LongClickable, element.attrs, "long-clickable")
	applyFlag(&node.HasScrollable, &node.Scrollable, element.attrs, "scrollable")
	applyFlag(&node.HasCheckable, &node.Checkable, element.attrs, "checkable")
	applyFlag(&node.HasPassword, &node.Password, element.attrs, "password")
	if node.TextSource != "" && (!hasWindow || windowID > maxAndroidInt || node.Password) {
		return device.RawNode{}, newErr(CodeHierarchy, "invalid text source binding", nil)
	}
	editable := boolAttr(element.attrs, "editable")
	if editable.present {
		node.Editable = editable.value
	} else {
		node.Editable = strings.HasSuffix(node.ClassName, "EditText")
	}

	node.Truncated = element.attrs["truncated"] == "true"
	node.EvidenceInvalid = invalidWindow
	raw, ok := parseBounds(element.attrs["bounds"])
	if !ok {
		// Invalid or absent bounds are off-screen evidence; nothing is fabricated.
		// A subtree whose own bounds are unusable cannot prove a canvas.
		if len(element.children) > 0 {
			node.EvidenceInvalid = true
		}
		return node, nil
	}
	node.RawBounds = raw
	clipped := raw.Intersect(b.bounds)
	if !clipped.Empty() {
		node.Bounds = clipped
	}
	node.Visible = element.attrs["visible-to-user"] != "false" && !clipped.Empty()
	if screen, screenOK := parseBounds(element.attrs["screen-bounds"]); screenOK {
		node.ScreenBounds = screen
		node.HasScreenBounds = true
	}
	if hasWindow {
		node.WindowID = windowID
		node.HasWindowID = true
	}
	return node, nil
}

func displayIDOf(value string) int {
	id, _ := strconv.Atoi(value)
	return id
}

// linkChildren re-derives child lists deterministically from parent links.
func linkChildren(nodes []device.RawNode) {
	for index := range nodes {
		nodes[index].Children = nil
	}
	for index := range nodes {
		parent := nodes[index].Parent
		if parent >= 0 && parent < len(nodes) {
			nodes[parent].Children = append(nodes[parent].Children, index)
		}
	}
}

// displayRootNode builds the single traversal root of a display capture. The
// public projection always replaces it with its own synthetic root, so this
// node carries only display identity, bounds and the known enabled state.
func displayRootNode(displayID, width, height int) device.RawNode {
	bounds := device.Rect{Left: 0, Top: 0, Right: width, Bottom: height}
	return device.RawNode{
		Parent: -1, DisplayID: displayID, Visible: true,
		RawBounds: bounds, Bounds: bounds,
		HasEnabled: true, Enabled: true,
	}
}

// connectDisplayWindows attaches every top-level window of one display to a
// single synthetic root. A u2 dump on the primary display may contain several
// top-level windows (status bar, app, IME, overlays); they are one display, not
// separate trees. A dump with one top-level window keeps that window as root.
func connectDisplayWindows(nodes []device.RawNode, root, displayID, width, height int) ([]device.RawNode, int) {
	topLevel := 0
	for index := range nodes {
		if nodes[index].Parent < 0 {
			topLevel++
		}
	}
	if topLevel <= 1 {
		return nodes, root
	}
	synthetic := displayRootNode(displayID, width, height)
	synthetic.Index = len(nodes)
	nodes = append(nodes, synthetic)
	for index := range nodes {
		if index != synthetic.Index && nodes[index].Parent < 0 {
			nodes[index].Parent = synthetic.Index
		}
	}
	linkChildren(nodes)
	return nodes, synthetic.Index
}

// applyFlag writes one presence flag and its value into the raw node.
func applyFlag(has, value *bool, attrs map[string]string, name string) {
	attr := boolAttr(attrs, name)
	*has = attr.present
	*value = attr.value
}

// flagAttr is one tri-state source attribute: present tells whether the dump
// reported it, value is what it said.
type flagAttr struct {
	present bool
	value   bool
}

// boolAttr reports presence and the parsed boolean; an unparseable value is
// reported as false but remains present.
func boolAttr(attrs map[string]string, name string) flagAttr {
	value, ok := attrs[name]
	return flagAttr{present: ok, value: value == "true"}
}

// parseBounds reads Android's `[left,top][right,bottom]` form strictly.
func parseBounds(raw string) (device.Rect, bool) {
	match := boundsPattern.FindStringSubmatch(raw)
	if match == nil {
		return device.Rect{}, false
	}
	values := [4]int{}
	for index, group := range match[1:] {
		parsed, err := strconv.Atoi(group)
		if err != nil {
			return device.Rect{}, false
		}
		values[index] = parsed
	}
	return device.Rect{Left: values[0], Top: values[1], Right: values[2], Bottom: values[3]}, true
}
