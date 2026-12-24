package observation

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// The read-layer tests use synthetic trees only. They prove the fixed public
// projection rules: the checked default, the three geometry states, the
// anonymous-plain predicate, ordinary compact output and public delta replay.

func readBool(value bool) *bool { return &value }

func readString(value string) *string { return &value }

func readRect(left, top, right, bottom int) protocol.ReadBounds {
	return protocol.KnownBounds(protocol.Bounds{Left: left, Top: top, Right: right, Bottom: bottom})
}

// plainT returns one internal node in the known default state of an anonymous
// plain view: enabled=true, focused/selected/protected/checked=false.
func plainT(ref string, role protocol.Role) *protocol.Node {
	return &protocol.Node{
		Ref: ref, Role: role,
		Bounds:  &protocol.Bounds{Left: 0, Top: 0, Right: 100, Bottom: 100},
		Label:   []string{},
		Actions: []protocol.Action{},
		Enabled: readBool(true), Focused: readBool(false), Selected: readBool(false),
		Protected: readBool(false), Checked: readBool(false),
		Children: []*protocol.Node{},
	}
}

func rootT(children ...*protocol.Node) *protocol.Tree {
	root := plainT("n1", protocol.RoleRoot)
	root.Bounds = &protocol.Bounds{Left: 0, Top: 0, Right: 400, Bottom: 800}
	root.Children = children
	return &protocol.Tree{Format: "full", Scope: protocol.Scope, Root: root}
}

func childOf(t *testing.T, node *protocol.ReadNode, ref string) *protocol.ReadNode {
	t.Helper()
	if node.Ref == ref {
		return node
	}
	for _, child := range node.Children {
		if found := childOf(t, child, ref); found != nil {
			return found
		}
	}
	return nil
}

func TestProjectCompactCheckedDefault(t *testing.T) {
	unknown := plainT("n2", protocol.RoleText)
	unknown.Checked = nil
	unknown.Label = []string{"标题"}
	checked := plainT("n3", protocol.RoleCheckbox)
	checked.Checked = readBool(true)
	plain := plainT("n4", protocol.RoleGroup)
	tree := ProjectCompactTree(rootT(unknown, checked, plain))

	encoded, err := protocol.JSON(tree)
	if err != nil {
		t.Fatalf("encode compact tree: %v", err)
	}
	text := string(encoded)
	if strings.Contains(text, `"defaults"`) {
		t.Fatalf("compact tree must not carry defaults: %s", text)
	}
	if strings.Contains(text, `"ref":"n4","role":"group","checked"`) ||
		strings.Contains(text, `"ref":"n4","role":"group","bounds"`) {
		t.Fatalf("known false checked must be omitted: %s", text)
	}
	if !strings.Contains(text, `"ref":"n2","role":"text"`) || !strings.Contains(text, `"checked":null`) {
		t.Fatalf("unknown checked must be explicit null: %s", text)
	}
	if !strings.Contains(text, `"checked":true`) {
		t.Fatalf("known true checked must be kept: %s", text)
	}
	// Decoding restores the default instead of inventing an unknown state.
	var back protocol.ReadTree
	if err := protocolDecode(encoded, &back); err != nil {
		t.Fatalf("decode compact tree: %v", err)
	}
	group := childOf(t, back.Root, "n4")
	if group == nil || group.Checked == nil || *group.Checked {
		t.Fatalf("absent checked must decode as known false: %+v", group)
	}
	text2 := childOf(t, back.Root, "n2")
	if text2 == nil || text2.Checked != nil {
		t.Fatalf("explicit null must decode as unknown: %+v", text2)
	}
}

func readUpdate(t *testing.T, d *protocol.ReadDelta, ref string) *protocol.ReadNode {
	t.Helper()
	for _, n := range d.Updates {
		if n.Ref == ref {
			return n
		}
	}
	t.Fatalf("no update for %s", ref)
	return nil
}

func TestReadDeltaCombinedUpdateAndEmptyOmitDefaults(t *testing.T) {
	baseLeaf := plainT("n2", protocol.RoleInput)
	baseLeaf.Value = readString("hello")
	baseLeaf.Label = []string{"标签"}
	baseLeaf.Checked = nil
	base := ProjectCompactTree(rootT(baseLeaf))

	emptyDelta, err := ReadDiff("O1", base, base)
	if err != nil {
		t.Fatalf("empty ReadDiff: %v", err)
	}
	emptyJSON, err := protocol.JSON(emptyDelta)
	if err != nil {
		t.Fatalf("protocol.JSON(emptyDelta): %v", err)
	}
	if string(emptyJSON) != `{"format":"delta","base":"O1","view":"compact"}` {
		t.Fatalf("empty delta JSON = %s", emptyJSON)
	}

	curLeaf := plainT("n2", protocol.RoleInput)
	emptyStr := ""
	curLeaf.Value = &emptyStr
	curLeaf.Label = []string{}
	curLeaf.Checked = readBool(false)
	curLeaf.Focused = readBool(true)
	curLeaf.Enabled = nil
	current := ProjectCompactTree(rootT(curLeaf))

	delta, err := ReadDiff("O1", base, current)
	if err != nil {
		t.Fatalf("ReadDiff: %v", err)
	}
	deltaJSON, err := protocol.JSON(delta)
	if err != nil {
		t.Fatalf("protocol.JSON(delta): %v", err)
	}
	for _, want := range []string{`"ref":"n2","role":"input"`, `"focused":true`, `"enabled":null`, `"value":""`} {
		if !strings.Contains(string(deltaJSON), want) {
			t.Fatalf("delta JSON lost %s: %s", want, deltaJSON)
		}
	}
	if strings.Contains(string(deltaJSON), `"checked"`) || strings.Contains(string(deltaJSON), `"label"`) || strings.Contains(string(deltaJSON), `"defaults"`) {
		t.Fatalf("delta JSON must not include defaults: %s", deltaJSON)
	}
	applied, err := ReadApply(base, delta)
	if err != nil {
		t.Fatalf("ReadApply: %v", err)
	}
	if !ReadEqual(applied, current) {
		t.Fatalf("ReadApply mismatch")
	}
	gotBytes, err := protocol.JSON(applied)
	if err != nil {
		t.Fatalf("protocol.JSON(applied): %v", err)
	}
	wantBytes, err := protocol.JSON(current)
	if err != nil {
		t.Fatalf("protocol.JSON(current): %v", err)
	}
	if string(gotBytes) != string(wantBytes) {
		t.Fatalf("canonical JSON mismatch:\ngot:  %s\nwant: %s", gotBytes, wantBytes)
	}
}

func TestUnknownStateNodesStayOutsideCompactPruning(t *testing.T) {
	unknownChild := plainT("n3", protocol.RoleView)
	unknownChild.Selected = nil
	unknownParent := plainT("n2", protocol.RoleView)
	unknownParent.Protected = nil
	unknownParent.Children = []*protocol.Node{unknownChild}
	leaf := plainT("n4", protocol.RoleText)
	leaf.Label = []string{"保留"}
	unknownChild.Children = []*protocol.Node{leaf}

	compact := ProjectCompactTree(rootT(unknownParent))
	requireNoReadChains(t, compact.Root)
	for _, ref := range []string{"n2", "n3", "n4"} {
		requireBoundsKind(t, compact.Root, ref, protocol.GeometryHidden)
	}
	if childOf(t, compact.Root, "n2").Protected != nil || childOf(t, compact.Root, "n3").Selected != nil {
		t.Fatal("hidden geometry changed unknown state flags")
	}

	// The historical fixture packer must apply the same anonymous-state guard.
	if hasChain(PackTree(compact).Root, []string{"n2", "n3"}) {
		t.Fatal("unknown states folded")
	}
}

func TestGeometryStatesAreDistinct(t *testing.T) {
	unknown := plainT("n2", protocol.RoleView)
	unknown.Bounds = nil
	anonymous := plainT("n3", protocol.RoleGroup)
	functional := plainT("n4", protocol.RoleButton)
	functional.Actions = []protocol.Action{protocol.ActionTap}
	functional.Bounds = &protocol.Bounds{Left: 1, Top: 2, Right: 3, Bottom: 4}
	tree := ProjectCompactTree(rootT(unknown, anonymous, functional))

	if node := childOf(t, tree.Root, "n2"); node == nil || node.Bounds.Kind != protocol.GeometryUnknown {
		t.Fatalf("missing source geometry must stay unknown: %+v", node)
	}
	if node := childOf(t, tree.Root, "n3"); node == nil || node.Bounds.Kind != protocol.GeometryHidden {
		t.Fatalf("anonymous plain geometry must be hidden: %+v", node)
	}
	requireBoundsKind(t, tree.Root, "n4", protocol.GeometryHidden)
	requireBoundsKind(t, tree.Root, "n1", protocol.GeometryKnown)
	detailed := ProjectDetailedTree(rootT(unknown, anonymous, functional))
	for _, ref := range []string{"n2", "n3", "n4"} {
		node := childOf(t, detailed.Root, ref)
		if node == nil || node.Bounds.Kind == protocol.GeometryHidden {
			t.Fatalf("detailed view must not hide %s: %+v", ref, node)
		}
	}
	if err := detailed.Validate(); err != nil {
		t.Fatalf("detailed tree must validate: %v", err)
	}
}

func TestAnonymousPlainPredicate(t *testing.T) {
	base := plainT("n2", protocol.RoleView)
	plain := projectRead(base)
	if !AnonymousPlain(plain) {
		t.Fatal("a known-default view must be anonymous plain")
	}
	plain.Truncated = true
	if AnonymousPlain(plain) {
		t.Fatal("a truncation flag must prevent anonymous pruning")
	}
	cases := map[string]func(n *protocol.Node){
		"root role":         func(n *protocol.Node) { n.Role = protocol.RoleRoot },
		"context":           func(n *protocol.Node) { n.Context = true },
		"action":            func(n *protocol.Node) { n.Actions = []protocol.Action{protocol.ActionTap} },
		"label":             func(n *protocol.Node) { n.Label = []string{"x"} },
		"empty value":       func(n *protocol.Node) { n.Value = readString("") },
		"empty hint":        func(n *protocol.Node) { n.Hint = readString("") },
		"empty resource":    func(n *protocol.Node) { n.Resource = readString("") },
		"axis":              func(n *protocol.Node) { n.Axis = protocol.AxisY },
		"unknown enabled":   func(n *protocol.Node) { n.Enabled = nil },
		"disabled":          func(n *protocol.Node) { n.Enabled = readBool(false) },
		"unknown focused":   func(n *protocol.Node) { n.Focused = nil },
		"unknown checked":   func(n *protocol.Node) { n.Checked = nil },
		"unknown selected":  func(n *protocol.Node) { n.Selected = nil },
		"unknown protected": func(n *protocol.Node) { n.Protected = nil },
		"selected":          func(n *protocol.Node) { n.Selected = readBool(true) },
		"protected":         func(n *protocol.Node) { n.Protected = readBool(true) },
		"input role":        func(n *protocol.Node) { n.Role = protocol.RoleInput },
		"scroll role":       func(n *protocol.Node) { n.Role = protocol.RoleScroll },
		"image role":        func(n *protocol.Node) { n.Role = protocol.RoleImage },
		"text role":         func(n *protocol.Node) { n.Role = protocol.RoleText },
		"checkable role":    func(n *protocol.Node) { n.Role = protocol.RoleCheckbox },
	}
	for name, mutate := range cases {
		node := plainT("n2", protocol.RoleView)
		mutate(node)
		if AnonymousPlain(projectRead(node)) {
			t.Fatalf("%s must not satisfy the anonymous plain predicate", name)
		}
	}
}

// projectRead projects one internal node in the compact view.
func projectRead(node *protocol.Node) *protocol.ReadNode {
	projected := projectCompactNodes(node, compactProjection{}, nil)
	if len(projected) == 0 {
		return nil
	}
	return projected[0]
}

func TestLegacyPackFoldsOnlyLegalChains(t *testing.T) {
	// n2 -> n3 -> n4 is an anonymous single-child path; n5 is a sibling and
	// n6 splits the path by carrying an action.
	leaf := plainT("n4", protocol.RoleView)
	mid := plainT("n3", protocol.RoleView)
	mid.Children = []*protocol.Node{leaf}
	head := plainT("n2", protocol.RoleView)
	head.Children = []*protocol.Node{mid}
	sibling := plainT("n8", protocol.RoleGroup)
	action := plainT("n6", protocol.RoleButton)
	action.Actions = []protocol.Action{protocol.ActionTap}
	action.Label = []string{"确定"}
	deep := plainT("n7", protocol.RoleGroup) // child of the action node
	action.Children = []*protocol.Node{deep}
	root := rootT(head, sibling, action)
	logical := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact,
		Root: projectLegacyCompactNode(root.Root),
	}
	compact := PackTree(logical)

	if !hasChain(compact.Root, []string{"n2", "n3", "n4"}) {
		t.Fatalf("expected the anonymous single-child path to fold: %+v", compact.Root)
	}
	if hasChain(compact.Root, []string{"n2", "n3", "n4", "n8"}) || hasChain(compact.Root, []string{"n6", "n7"}) {
		t.Fatal("a sibling or a functional node must not join a chain")
	}
	// Definition roots stay ordinary anchors and every ref survives.
	if compact.Root.IsChain() {
		t.Fatal("the tree root must stay one ordinary definition anchor")
	}
	var refs []string
	collectReadRefs(compact.Root, &refs)
	want := []string{"n1", "n2", "n3", "n4", "n8", "n6", "n7"}
	if strings.Join(refs, ",") != strings.Join(want, ",") {
		t.Fatalf("packing changed the logical refs: got %v want %v", refs, want)
	}
	// Unpacking restores the exact historical logical tree.
	if !ReadEqual(UnpackTree(compact), logical) {
		t.Fatal("unpack is not the inverse of pack")
	}
}

func TestCompactProjectionIsDeterministic(t *testing.T) {
	build := func() *protocol.Tree {
		leaf := plainT("n4", protocol.RoleView)
		mid := plainT("n3", protocol.RoleView)
		mid.Children = []*protocol.Node{leaf}
		head := plainT("n2", protocol.RoleView)
		head.Children = []*protocol.Node{mid}
		return rootT(head)
	}
	first, err := protocol.JSON(ProjectCompactTree(build()))
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	second, err := protocol.JSON(ProjectCompactTree(build()))
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("projection is not deterministic:\n%s\n%s", first, second)
	}
	firstTree := ProjectCompactTree(build())
	requireNoReadChains(t, firstTree.Root)
}

func TestCompactWrapperBypassKeepsDistinctDetailedRects(t *testing.T) {
	leaf := plainT("n4", protocol.RoleView)
	leaf.Bounds = &protocol.Bounds{Left: 10, Top: 10, Right: 90, Bottom: 90}
	mid := plainT("n3", protocol.RoleView)
	mid.Bounds = &protocol.Bounds{Left: 5, Top: 5, Right: 95, Bottom: 95}
	mid.Children = []*protocol.Node{leaf}
	head := plainT("n2", protocol.RoleView)
	head.Bounds = &protocol.Bounds{Left: 0, Top: 0, Right: 100, Bottom: 100}
	head.Children = []*protocol.Node{mid}
	compact := ProjectCompactTree(rootT(head))
	requireNoReadChains(t, compact.Root)
	requireImmediateRefs(t, compact.Root, "n4")
	if childOf(t, compact.Root, "n2") != nil || childOf(t, compact.Root, "n3") != nil {
		t.Fatal("hidden anonymous wrappers must be bypassed")
	}
	detailed := ProjectDetailedTree(rootT(head))
	if node := childOf(t, detailed.Root, "n3"); node == nil ||
		node.Bounds.Kind != protocol.GeometryKnown || node.Bounds.Rect.Left != 5 {
		t.Fatalf("detailed view must restore each own rectangle: %+v", node)
	}
}

func TestReadDeltaFollowsDisplayStateChanges(t *testing.T) {
	// An anonymous leaf gains an action. Its known rectangle stays hidden.
	before := plainT("n2", protocol.RoleView)
	before.Children = []*protocol.Node{plainT("n3", protocol.RoleView)}
	base := ProjectCompactTree(rootT(before))

	after := plainT("n2", protocol.RoleView)
	button := plainT("n3", protocol.RoleView)
	button.Actions = []protocol.Action{protocol.ActionTap}
	after.Children = []*protocol.Node{button}
	current := ProjectCompactTree(rootT(after))

	delta, err := ReadDiff("O1", base, current)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if node := readUpdate(t, delta, "n3"); len(node.Actions) != 1 || node.Bounds.Kind != protocol.GeometryHidden {
		t.Fatal("action transition or geometry")
	}
	mustReadApplyEqual(t, base, delta, current)

	// The reverse transition clears actions and leaves bounds untouched.
	back, err := ReadDiff("O2", current, base)
	if err != nil {
		t.Fatalf("reverse diff: %v", err)
	}
	if node := readUpdate(t, back, "n3"); len(node.Actions) != 0 || node.Bounds.Kind != protocol.GeometryHidden {
		t.Fatal("action transition or geometry")
	}
	mustReadApplyEqual(t, current, back, base)
}

func TestReadDeltaChildrenReferenceWrapperChild(t *testing.T) {
	first := plainT("n2", protocol.RoleView)
	first.Children = []*protocol.Node{plainT("n3", protocol.RoleView)}
	sibling := plainT("n4", protocol.RoleView)
	base := ProjectCompactTree(rootT(first, sibling))

	// Move n3 from beneath n2 to the root child list. The compact projection
	// promotes it to a root child by wrapper pruning.
	moved := plainT("n3", protocol.RoleView)
	reordered := rootT(plainT("n2", protocol.RoleView), moved, sibling)
	current := ProjectCompactTree(reordered)

	delta, err := ReadDiff("O1", base, current)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	rebuilt, err := ReadApply(base, delta)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !ReadEqual(rebuilt, current) {
		t.Fatalf("apply(diff) differs from the current read tree")
	}
	if _, ok := delta.Children["n1"]; !ok {
		t.Fatalf("expected an explicit children block for the root: %+v", delta.Children)
	}
}

func TestReadDeltaSameBaselineReplacesPreviousDelta(t *testing.T) {
	leaf := plainT("n2", protocol.RoleView)
	leaf.Checked = readBool(false)
	base := ProjectCompactTree(rootT(leaf))

	first := plainT("n2", protocol.RoleView)
	first.Checked = readBool(true)
	firstTree := ProjectCompactTree(rootT(first))
	d1, err := ReadDiff("O1", base, firstTree)
	if err != nil {
		t.Fatalf("d1: %v", err)
	}
	if !*readUpdate(t, d1, "n2").Checked {
		t.Fatalf("d1 must set checked=true: %+v", d1.Updates)
	}

	// A later delta against the same baseline omits the field, so applying it
	// must restore the baseline value rather than inherit d1.
	d2, err := ReadDiff("O1", base, base)
	if err != nil {
		t.Fatalf("d2: %v", err)
	}
	if !d2.IsEmpty() {
		t.Fatalf("an identical tree must produce an empty delta: %+v", d2)
	}
	rebuilt, err := ReadApply(base, d2)
	if err != nil {
		t.Fatalf("apply d2: %v", err)
	}
	if !ReadEqual(rebuilt, base) {
		t.Fatal("d2 must restore the baseline value")
	}
}

func TestReadDeltaRejectsRoleChange(t *testing.T) {
	leaf := plainT("n2", protocol.RoleView)
	base := ProjectCompactTree(rootT(leaf))
	changed := plainT("n2", protocol.RoleGroup)
	current := ProjectCompactTree(rootT(changed))
	if _, err := ReadDiff("O1", base, current); !errors.Is(err, ErrNotRepresentable) {
		t.Fatalf("a role change must be not representable: %v", err)
	}
}

func TestCompactProjectionReducesRedundantEncoding(t *testing.T) {
	// Thirty nested anonymous groups and a hundred known-false anonymous leaves
	// inside the fixed depth limit.
	var chain *protocol.Node
	for i := 30; i >= 2; i-- {
		node := plainT("n"+itoa(i), protocol.RoleGroup)
		if chain != nil {
			node.Children = []*protocol.Node{chain}
		}
		chain = node
	}
	root := rootT(chain)
	for i := 0; i < 100; i++ {
		root.Root.Children = append(root.Root.Children, plainT("m"+itoa(i+1), protocol.RoleView))
	}
	oldBytes, err := protocol.JSON(root)
	if err != nil {
		t.Fatalf("encode internal tree: %v", err)
	}
	newBytes, err := protocol.JSON(ProjectCompactTree(root))
	if err != nil {
		t.Fatalf("encode compact tree: %v", err)
	}
	if len(newBytes)*4 > len(oldBytes)*3 {
		t.Fatalf("compact encoding is not at least 25%% smaller: old=%d new=%d",
			len(oldBytes), len(newBytes))
	}
	// The detailed view keeps every rectangle and is larger than the compact one.
	detailed, err := protocol.JSON(ProjectDetailedTree(root))
	if err != nil {
		t.Fatalf("encode detailed tree: %v", err)
	}
	if len(detailed) <= len(newBytes) {
		t.Fatal("detailed view must not be smaller than the compact view")
	}
}

func TestSnapshotCostIsDeterministic(t *testing.T) {
	tree := rootT(plainT("n2", protocol.RoleView))
	capture := &device.Capture{Display: device.Display{ID: 1, Width: 400, Height: 800},
		Root: 0, Nodes: []device.RawNode{{Index: 0, Parent: -1}}}
	first, err := SnapshotCost(capture, tree)
	if err != nil {
		t.Fatalf("cost: %v", err)
	}
	second, err := SnapshotCost(capture, tree)
	if err != nil {
		t.Fatalf("cost: %v", err)
	}
	if first <= 0 || first != second {
		t.Fatalf("snapshot cost must be repeatable: %d %d", first, second)
	}
}

func hasChain(root *protocol.ReadNode, refs []string) bool {
	if root == nil {
		return false
	}
	if strings.Join(root.Chain, ",") == strings.Join(refs, ",") {
		return true
	}
	for _, child := range root.Children {
		if hasChain(child, refs) {
			return true
		}
	}
	return false
}

func collectReadRefs(node *protocol.ReadNode, out *[]string) {
	if node == nil {
		return
	}
	*out = append(*out, node.Refs()...)
	for _, child := range node.Children {
		collectReadRefs(child, out)
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// protocolDecode decodes one published read value through the same strict
// decoder the HTTP client uses.
func protocolDecode(data []byte, value any) error {
	return protocol.Decode(data, value)
}

func readR(ref string, role protocol.Role, label string, children ...*protocol.ReadNode) *protocol.ReadNode {
	return &protocol.ReadNode{
		Ref: ref, Role: role,
		Bounds:    readFixtureBounds(role),
		Label:     []string{label},
		Actions:   []protocol.Action{},
		Enabled:   readBool(true),
		Focused:   readBool(false),
		Selected:  readBool(false),
		Checked:   readBool(false),
		Protected: readBool(false),
		Children:  children,
	}
}

// readFixtureBounds builds a compact fixture from a known source rectangle.
func readFixtureBounds(role protocol.Role) protocol.ReadBounds {
	if role == protocol.RoleRoot || role == protocol.RoleScroll {
		return readRect(0, 0, 100, 100)
	}
	return protocol.HiddenBounds()
}

func readRootR(children ...*protocol.ReadNode) *protocol.ReadTree {
	return PackTree(&protocol.ReadTree{
		Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact,
		Root: readR("n1", protocol.RoleRoot, "root", children...),
	})
}

func mustReadDelta(t *testing.T, baseID string, base, current *protocol.ReadTree) *protocol.ReadDelta {
	t.Helper()
	delta, err := ReadDiff(baseID, base, current)
	if err != nil {
		t.Fatalf("ReadDiff: %v", err)
	}
	return delta
}

func mustReadApplyEqual(t *testing.T, base *protocol.ReadTree, delta *protocol.ReadDelta, current *protocol.ReadTree) {
	t.Helper()
	got, err := ReadApply(base, delta)
	if err != nil {
		t.Fatalf("ReadApply: %v", err)
	}
	if !ReadEqual(got, current) {
		t.Fatalf("ReadApply result differs from current")
	}
	gotJSON, err := protocol.JSON(got)
	if err != nil {
		t.Fatalf("encode applied tree: %v", err)
	}
	wantJSON, err := protocol.JSON(current)
	if err != nil {
		t.Fatalf("encode current tree: %v", err)
	}
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("canonical bytes differ:\ngot:  %s\nwant: %s", gotJSON, wantJSON)
	}
}

func requireReadChildBlock(t *testing.T, delta *protocol.ReadDelta, parent string, want ...string) {
	t.Helper()
	list, ok := delta.Children[parent]
	if !ok || list == nil {
		t.Fatalf("missing children %q", parent)
	}
	var got []string
	for _, item := range list {
		if item.Node != nil {
			got = append(got, item.Node.Ref)
		} else if item.Rest {
			got = append(got, "rest")
		} else {
			got = append(got, item.Refs...)
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("children[%s] = %v, want %v", parent, got, want)
	}
}

func readWireText(t *testing.T, value any) string {
	t.Helper()
	encoded, err := protocol.JSON(value)
	if err != nil {
		t.Fatalf("protocol.JSON: %v", err)
	}
	return string(encoded)
}

func requireReadRejectedAtomically(t *testing.T, base *protocol.ReadTree, delta *protocol.ReadDelta) {
	t.Helper()
	var baseBefore protocol.ReadTree
	if err := protocol.Decode([]byte(readWireText(t, base)), &baseBefore); err != nil {
		t.Fatalf("clone baseline: %v", err)
	}
	var deltaBefore protocol.ReadDelta
	if err := protocol.Decode([]byte(readWireText(t, delta)), &deltaBefore); err != nil {
		t.Fatalf("clone delta: %v", err)
	}
	got, err := ReadApply(base, delta)
	if err == nil {
		t.Fatalf("ReadApply accepted an illegal delta: %+v", got)
	}
	if got != nil {
		t.Fatalf("ReadApply returned a partial tree on rejection")
	}
	var baseAfter protocol.ReadTree
	if err := protocol.Decode([]byte(readWireText(t, base)), &baseAfter); err != nil {
		t.Fatalf("read baseline after rejection: %v", err)
	}
	if !reflect.DeepEqual(baseAfter, baseBefore) {
		t.Fatalf("ReadApply mutated the baseline")
	}
	var deltaAfter protocol.ReadDelta
	if err := protocol.Decode([]byte(readWireText(t, delta)), &deltaAfter); err != nil {
		t.Fatalf("read delta after rejection: %v", err)
	}
	if !reflect.DeepEqual(deltaAfter, deltaBefore) {
		t.Fatalf("ReadApply mutated the delta")
	}
}

func mustReadRoundTrip(t *testing.T, delta *protocol.ReadDelta) *protocol.ReadDelta {
	t.Helper()
	encoded := readWireText(t, delta)
	var decoded protocol.ReadDelta
	if err := protocol.Decode([]byte(encoded), &decoded); err != nil {
		t.Fatalf("decode read delta: %v", err)
	}
	if err := decoded.Validate(); err != nil {
		t.Fatalf("decoded read delta validation: %v", err)
	}
	return &decoded
}

func TestReadDeltaWrapperAddAndUnwrap(t *testing.T) {
	base := readRootR(readR("n15", protocol.RoleText, "survivor"))
	current := readRootR(readR("n90", protocol.RoleGroup, "wrapper",
		readR("n15", protocol.RoleText, "survivor"),
		readR("n91", protocol.RoleButton, "new"),
	))

	delta := mustReadDelta(t, "O1", base, current)
	requireReadChildBlock(t, delta, "n1", "n90")
	wrapper := delta.Children["n1"][0]
	if len(delta.Children) != 1 || len(wrapper.Children) != 2 || !reflect.DeepEqual(wrapper.Children[0].Refs, []string{"n15"}) || wrapper.Children[1].Node.Ref != "n91" {
		t.Fatal("new parent must inline refs and new definitions")
	}
	mustReadApplyEqual(t, base, delta, current)
}

func TestReadDeltaLegacyChainBoundaryWithAssemblyRoot(t *testing.T) {
	leafNode := plainT("n4", protocol.RoleText)
	leafNode.Label = []string{"kept"}
	mid := plainT("n3", protocol.RoleView)
	mid.Children = []*protocol.Node{leafNode}
	head := plainT("n2", protocol.RoleView)
	head.Children = []*protocol.Node{mid}
	base := legacyPackedCompactTree(rootT(head))
	if !hasChain(base.Root, []string{"n2", "n3"}) {
		t.Fatalf("fixture did not produce a baseline chain: %+v", base.Root)
	}

	wrapper := &protocol.Node{
		Ref: "n90", Role: protocol.RoleGroup,
		Bounds:  &protocol.Bounds{Left: 0, Top: 0, Right: 200, Bottom: 200},
		Label:   []string{"wrapper"},
		Actions: []protocol.Action{},
		Enabled: readBool(true), Focused: readBool(false), Selected: readBool(false),
		Protected: readBool(false), Checked: readBool(false),
		Children: []*protocol.Node{head.Clone()},
	}
	current := ProjectCompactTree(rootT(wrapper))

	delta := mustReadDelta(t, "O1", base, current)
	requireReadChildBlock(t, delta, "n1", "n90")
	if !reflect.DeepEqual(delta.Children["n1"][0].Children[0].Refs, []string{"n4"}) {
		t.Fatal("wrong survivor")
	}
	mustReadApplyEqual(t, base, delta, current)
}

func TestReadDeltaWireRoundTripAssembly(t *testing.T) {
	base := readRootR(readR("n15", protocol.RoleText, "survivor"))
	current := readRootR(readR("n90", protocol.RoleGroup, "wrapper",
		readR("n15", protocol.RoleText, "survivor"),
		readR("n91", protocol.RoleButton, "new"),
	))
	delta := mustReadDelta(t, "O1", base, current)
	decoded := mustReadRoundTrip(t, delta)
	if len(decoded.Children) != 1 || decoded.Children["n1"][0].Children[1].Node.Ref != "n91" {
		t.Fatal("nested definition lost")
	}
	mustReadApplyEqual(t, base, decoded, current)
}

func movedReadReplaceTrees() (*protocol.ReadTree, *protocol.ReadTree) {
	var oldRows, newRows []*protocol.ReadNode
	for i := 10; i <= 17; i++ {
		oldRows = append(oldRows, readR(fmt.Sprintf("n%d", i), protocol.RoleText, fmt.Sprintf("old-%d", i)))
		newRows = append(newRows, readR(fmt.Sprintf("n%d", i), protocol.RoleText, fmt.Sprintf("new-%d", i)))
	}
	base := readRootR(
		readR("n2", protocol.RoleGroup, "a",
			readR("n4", protocol.RoleGroup, "r", oldRows...)),
		readR("n3", protocol.RoleGroup, "b"),
	)
	current := readRootR(
		readR("n2", protocol.RoleGroup, "a"),
		readR("n3", protocol.RoleGroup, "b",
			readR("n4", protocol.RoleGroup, "r", newRows...)),
	)
	return base, current
}

func TestReadDeltaHeaderAndStrictWireRoundTrip(t *testing.T) {
	base, current := movedReadReplaceTrees()
	delta := mustReadDelta(t, "O1", base, current)
	if len(delta.Updates) != 8 {
		t.Fatal("expected all eight moved rows")
	}
	requireReadChildBlock(t, delta, "n2")
	requireReadChildBlock(t, delta, "n3", "n4")
	encoded := readWireText(t, delta)
	if strings.Contains(encoded, `"defaults"`) || strings.Contains(encoded, `"position"`) {
		t.Fatalf("read delta carries a forbidden envelope: %s", encoded)
	}
	var wire map[string]any
	if err := protocol.Decode([]byte(encoded), &wire); err != nil {
		t.Fatalf("decode delta object: %v", err)
	}
	allowed := map[string]bool{
		"format": true, "base": true, "view": true,
		"updates": true, "children": true,
	}
	for key := range wire {
		if !allowed[key] {
			t.Fatalf("unexpected read delta member %q in %s", key, encoded)
		}
	}
	for _, key := range []string{"format", "base", "view"} {
		if _, ok := wire[key]; !ok {
			t.Fatalf("missing read delta header member %q", key)
		}
	}
	decoded := mustReadRoundTrip(t, delta)
	requireReadChildBlock(t, decoded, "n2")
	mustReadApplyEqual(t, base, decoded, current)
}

func TestReadDeltaFiveBoolStatesSurviveWire(t *testing.T) {
	baseNode := readR("n2", protocol.RoleText, "state")
	baseNode.Enabled = readBool(true)
	baseNode.Focused = readBool(false)
	baseNode.Selected = readBool(true)
	baseNode.Checked = readBool(false)
	baseNode.Protected = readBool(true)
	base := readRootR(baseNode)

	currentNode := readR("n2", protocol.RoleText, "state")
	currentNode.Enabled = nil
	currentNode.Focused = readBool(true)
	currentNode.Selected = nil
	currentNode.Checked = readBool(true)
	currentNode.Protected = readBool(false)
	current := readRootR(currentNode)

	delta := mustReadDelta(t, "O1", base, current)
	change := readUpdate(t, delta, "n2")
	if change.Enabled != nil || change.Focused == nil || !*change.Focused ||
		change.Selected != nil || change.Checked == nil || !*change.Checked ||
		change.Protected == nil || *change.Protected {
		t.Fatalf("ReadDiff merged a five-state transition: %+v", change)
	}

	decoded := mustReadRoundTrip(t, delta)
	decodedChange := readUpdate(t, decoded, "n2")
	if decodedChange.Enabled != nil ||
		decodedChange.Focused == nil || !*decodedChange.Focused ||
		decodedChange.Selected != nil ||
		decodedChange.Checked == nil || !*decodedChange.Checked ||
		decodedChange.Protected == nil || *decodedChange.Protected {
		t.Fatalf("wire round trip merged null, false and true: %+v", decodedChange)
	}
	applied, err := ReadApply(base, decoded)
	if err != nil {
		t.Fatalf("ReadApply: %v", err)
	}
	appliedNode := childOf(t, applied.Root, "n2")
	if appliedNode == nil ||
		appliedNode.Enabled != nil ||
		appliedNode.Focused == nil || !*appliedNode.Focused ||
		appliedNode.Selected != nil ||
		appliedNode.Checked == nil || !*appliedNode.Checked ||
		appliedNode.Protected == nil || *appliedNode.Protected {
		t.Fatalf("ReadApply lost a five-state value: %+v", appliedNode)
	}
	mustReadApplyEqual(t, base, decoded, current)
}

func TestReadDeltaInvalidFinalGraph(t *testing.T) {
	base := readRootR(readR("n2", protocol.RoleGroup, "a", readR("n4", protocol.RoleText, "c")), readR("n3", protocol.RoleGroup, "b"))
	refs := func(r ...string) protocol.ReadChild { return protocol.ReadChild{Refs: r} }
	rest := protocol.ReadChild{Rest: true}
	newParent := protocol.ReadChild{Node: readR("n9", protocol.RoleGroup, "new"), Children: []protocol.ReadChild{refs("n4")}}
	for name, lists := range map[string]map[string][]protocol.ReadChild{
		"unknown-parent":           {"n99": {}},
		"unknown-reference":        {"n3": {refs("n90")}},
		"root":                     {"n3": {refs("n1")}},
		"inherit-double":           {"n3": {refs("n4")}},
		"nested-is-not-direct":     {"n2": {rest, newParent}},
		"invalid-except":           {"n1": {{Rest: true, Except: []string{"n4"}}}},
		"disconnected-cycle":       {"n1": {}, "n2": {refs("n3")}, "n3": {refs("n2")}},
		"disconnected-declaration": {"n1": {}, "n2": {}},
		"unreachable-new":          {"n1": {}, "n2": {newParent}},
		"redefinition":             {"n1": {{Node: readR("n2", protocol.RoleGroup, "other")}}},
	} {
		t.Run(name, func(t *testing.T) {
			d := emptyReadDelta("O1")
			d.Children = lists
			requireReadRejectedAtomically(t, base, d)
		})
	}
	for _, update := range []*protocol.ReadNode{readR("n4", protocol.RoleView, "role"), readR("n90", protocol.RoleView, "unknown")} {
		d := emptyReadDelta("O1")
		d.Updates = []*protocol.ReadNode{update}
		requireReadRejectedAtomically(t, base, d)
	}
	// A direct ref after rest is excluded from inheritance. A nested ref
	// instead needs an explicit exclusion.
	for _, list := range [][]protocol.ReadChild{{rest, refs("n4")}, {{Rest: true, Except: []string{"n4"}}, newParent}} {
		d := emptyReadDelta("O1")
		d.Children = map[string][]protocol.ReadChild{"n2": list}
		got, err := ReadApply(base, d)
		if err != nil || childOf(t, got.Root, "n4") == nil {
			t.Fatalf("valid reattachment %v", err)
		}
	}
}

func TestReadDeltaRemoveResidueUsesFinalReachability(t *testing.T) {
	base := readRootR(readR("n2", protocol.RoleGroup, "container",
		readR("n3", protocol.RoleText, "a"),
		readR("n4", protocol.RoleText, "b"),
	))

	pureRemove := &protocol.ReadDelta{
		Format: "delta", Base: "O1", View: protocol.ViewCompact,
		Children: map[string][]protocol.ReadChild{"n1": {}},
	}
	got, err := ReadApply(base, pureRemove)
	if err != nil {
		t.Fatalf("pure remove: %v", err)
	}
	if len(got.Root.Children) != 0 {
		t.Fatalf("pure remove did not delete the residue")
	}

	current := readRootR(readR("n3", protocol.RoleText, "a",
		readR("n4", protocol.RoleText, "b"),
	))
	delta := mustReadDelta(t, "O1", base, current)
	requireReadChildBlock(t, delta, "n1", "n3")
	requireReadChildBlock(t, delta, "n3", "n4")
	mustReadApplyEqual(t, base, delta, current)

	declared := &protocol.ReadDelta{
		Format: "delta", Base: "O1", View: protocol.ViewCompact,
		Children: map[string][]protocol.ReadChild{"n1": {}},
		Updates:  []*protocol.ReadNode{readR("n3", protocol.RoleText, "declared")},
	}
	requireReadRejectedAtomically(t, base, declared)
}

func TestReadDeltaHighestRemovedAncestorAcrossSurvivingMiddle(t *testing.T) {
	base := readRootR(readR("n2", protocol.RoleGroup, "outer",
		readR("n3", protocol.RoleGroup, "middle",
			readR("n4", protocol.RoleText, "gone")),
	))
	current := readRootR(readR("n3", protocol.RoleGroup, "middle"))
	delta := mustReadDelta(t, "O1", base, current)
	requireReadChildBlock(t, delta, "n1", "n3")
	requireReadChildBlock(t, delta, "n3")
	mustReadApplyEqual(t, base, delta, current)
}

func TestReadDeltaDeepParentChange(t *testing.T) {
	var bRows, cRows []*protocol.ReadNode
	for i := 10; i <= 15; i++ {
		bRows = append(bRows, readR(fmt.Sprintf("n%d", i), protocol.RoleText, fmt.Sprintf("b-%d", i)))
		cRows = append(cRows, readR(fmt.Sprintf("n%d", i+10), protocol.RoleText, fmt.Sprintf("c-%d", i)))
	}
	base := readRootR(readR("n2", protocol.RoleGroup, "a",
		readR("n3", protocol.RoleGroup, "b", bRows...),
		readR("n4", protocol.RoleGroup, "c", cRows...),
	))
	current := readRootR(readR("n2", protocol.RoleGroup, "a",
		readR("n3", protocol.RoleGroup, "b",
			append(append([]*protocol.ReadNode{}, bRows...),
				readR("n4", protocol.RoleGroup, "c", cRows...))...),
	))
	delta := mustReadDelta(t, "O1", base, current)
	if len(delta.Updates) != 0 {
		t.Fatal("unexpected own changes")
	}
	requireReadChildBlock(t, delta, "n2", "n3")
	requireReadChildBlock(t, delta, "n3", "rest", "n4")
	mustReadApplyEqual(t, base, delta, current)
}

func escapingReadReplaceTrees() (*protocol.ReadTree, *protocol.ReadTree) {
	var oldRows, newRows []*protocol.ReadNode
	for i := 10; i <= 17; i++ {
		oldRows = append(oldRows, readR(fmt.Sprintf("n%d", i), protocol.RoleText, fmt.Sprintf("old-%d", i)))
		newRows = append(newRows, readR(fmt.Sprintf("n%d", i), protocol.RoleText, fmt.Sprintf("new-%d", i)))
	}
	base := readRootR(readR("n2", protocol.RoleGroup, "outer",
		readR("n3", protocol.RoleGroup, "escape",
			readR("n4", protocol.RoleGroup, "region", oldRows...)),
	))
	current := readRootR(readR("n3", protocol.RoleGroup, "escape",
		readR("n4", protocol.RoleGroup, "region", newRows...),
	))
	return base, current
}

func TestReadDeltaUpdatesSurviveThroughEscapingAncestor(t *testing.T) {
	base, current := escapingReadReplaceTrees()
	delta := mustReadDelta(t, "O1", base, current)
	if len(delta.Updates) != 8 {
		t.Fatal("missing surviving updates")
	}
	requireReadChildBlock(t, delta, "n1", "n3")
	mustReadApplyEqual(t, base, delta, current)
}
