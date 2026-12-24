package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

func testBoolPtr(value bool) *bool { return &value }

func testStringPtr(value string) *string { return &value }

func testBounds(left, top, right, bottom int) protocol.ReadBounds {
	return protocol.KnownBounds(protocol.Bounds{Left: left, Top: top, Right: right, Bottom: bottom})
}

func testAxisPtr(value protocol.Axis) *protocol.Axis { return &value }

// testNode builds one public read node with the known defaults a decoded node
// carries: enabled=true, focused/selected/protected=false and checked=false.
// An unknown checked state uses a nil Checked and renders checked=null.
func testNode(ref string, role protocol.Role, bounds protocol.ReadBounds) *protocol.ReadNode {
	return &protocol.ReadNode{
		Ref: ref, Role: role, Bounds: bounds,
		Label:   []string{},
		Actions: []protocol.Action{},
		Enabled: testBoolPtr(true), Focused: testBoolPtr(false),
		Selected: testBoolPtr(false), Protected: testBoolPtr(false),
		Checked:  testBoolPtr(false),
		Children: nil,
	}
}

// testLargeTree builds one synthetic tree for size tests. A detailed view
// delivers every child rectangle. The compact view omits child rectangles.
func testLargeTree(childCount, labelBytes int, detailed bool) *protocol.ReadTree {
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	childBounds := protocol.HiddenBounds()
	view := protocol.ViewCompact
	if detailed {
		childBounds = testBounds(0, 0, 1080, 80)
		view = protocol.ViewDetailed
	}
	for index := 2; index < childCount+2; index++ {
		child := testNode("n"+strconv.Itoa(index), protocol.RoleText, childBounds)
		child.Label = []string{strings.Repeat("x", labelBytes)}
		root.Children = append(root.Children, child)
	}
	return &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: view, Root: root}
}

func mustRenderTreeText(t *testing.T, result *protocol.Result) string {
	t.Helper()
	block, ok := renderTreeText(result)
	if !ok {
		t.Fatal("tree text is not representable")
	}
	return block
}

func requireNoTreeText(t *testing.T, result *protocol.Result) {
	t.Helper()
	block, ok := renderTreeText(result)
	if ok || block != "" {
		t.Fatalf("tree text unexpectedly representable: ok=%t block=%q", ok, block)
	}
}

// testFullTree is the synthetic tree used by the full golden test. It exercises
// the three public geometry states: known rectangles, source geometry the
// source never provided ("-") and geometry the compact view deliberately
// withholds (no bounds column for the anonymous container n14, whose checked
// state is also unknown and therefore rendered checked=null).
func testFullTree() *protocol.ReadTree {
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	group := testNode("n2", protocol.RoleGroup, protocol.HiddenBounds())

	back := testNode("n3", protocol.RoleButton, protocol.HiddenBounds())
	back.Label = []string{"返回"}
	back.Actions = []protocol.Action{protocol.ActionTap}

	title := testNode("n4", protocol.RoleText, protocol.HiddenBounds())
	title.Label = []string{"设置"}

	toggle := testNode("n6", protocol.RoleSwitch, protocol.HiddenBounds())
	toggle.Label = []string{"启用"}
	toggle.Actions = []protocol.Action{protocol.ActionTap}
	toggle.Checked = testBoolPtr(true)

	scroll := testNode("n5", protocol.RoleScroll, testBounds(0, 220, 1080, 2400))
	scroll.Axis = protocol.AxisY

	group12 := testNode("n12", protocol.RoleGroup, protocol.UnknownBounds())
	search := testNode("n13", protocol.RoleInput, protocol.HiddenBounds())
	search.Label = []string{"搜索设置"}
	search.Value = testStringPtr("")
	search.Hint = testStringPtr("输入关键词")
	search.Actions = []protocol.Action{protocol.ActionTap, protocol.ActionText}

	anonymous := testNode("n14", protocol.RoleGroup, protocol.HiddenBounds())
	anonymous.Checked = nil

	group.Children = []*protocol.ReadNode{back, title, toggle}
	group12.Children = []*protocol.ReadNode{search}
	scroll.Children = []*protocol.ReadNode{group12, anonymous}
	root.Children = []*protocol.ReadNode{group, scroll}
	return &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root}
}

const testTreeTextFullGolden = `tree v8 full

n1 root 0,0,1080,2400
 n2 group
  n3 button "返回"
  n4 "设置"
  n6 switch "启用" tap checked=true
 n5 scroll 0,220,1080,2400 !swipe axis=y
  n12 group -
   n13 input "搜索设置" value="" hint="输入关键词" tap
  n14 group checked=null
end tree
`

func testDelta() *protocol.ReadDelta {
	n := testNode("n3", protocol.RoleButton, protocol.HiddenBounds())
	n.Actions = []protocol.Action{protocol.ActionTap}
	n.Label = []string{"返回"}
	n.Selected = new(true)
	group := testNode("n20", protocol.RoleGroup, protocol.HiddenBounds())
	group.Label = []string{"rest"}
	child := testNode("n21", protocol.RoleButton, protocol.UnknownBounds())
	child.Truncated = true
	child.Label = []string{"更多"}
	return &protocol.ReadDelta{Format: "delta", Base: "O3", View: protocol.ViewCompact,
		Updates: []*protocol.ReadNode{n},
		Children: map[string][]protocol.ReadChild{
			"n2":  {{Rest: true, Except: []string{"n4"}}, {Node: group, Children: []protocol.ReadChild{{Refs: []string{"n4"}}, {Node: child}}}},
			"n12": {},
		}}
}

const testTreeTextDeltaGolden = `tree v8 delta base=O3

updates
 n3 button "返回" selected=true

children n2
 rest - n4
 n20 group "rest"
  refs n4
  n21 button - "更多" !tap truncated=true

children n12 []
end tree
`

func testInspectionTreeView() *protocol.InspectionView {
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	scroll := testNode("n5", protocol.RoleScroll, testBounds(0, 220, 1080, 2400))
	scroll.Axis = protocol.AxisY
	confirm := testNode("n7", protocol.RoleButton, testBounds(40, 600, 240, 680))
	confirm.Label = []string{"确定"}
	confirm.Actions = []protocol.Action{protocol.ActionTap}
	scroll.Children = []*protocol.ReadNode{confirm}
	root.Children = []*protocol.ReadNode{scroll}
	// The tree scope declares view inside the nested complete tree: historical
	// inspection material is always detailed.
	return &protocol.InspectionView{
		ObservationID: "O2", Origin: "P1", Revision: 4,
		CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
		Tree: &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewDetailed, Root: root},
	}
}

func testRefBlock(root *protocol.ReadNode) protocol.InspectionBlock {
	return protocol.InspectionBlock{Root: root, Marks: []protocol.InspectionMark{
		{Kind: "match", Ref: root.Ref, Hit: []string{root.Ref}},
	}}
}

func testInspectionSubtreeView() *protocol.InspectionView {
	scroll := testNode("n5", protocol.RoleScroll, testBounds(0, 220, 1080, 2400))
	scroll.Axis = protocol.AxisY
	confirm := testNode("n7", protocol.RoleButton, testBounds(40, 600, 240, 680))
	confirm.Label = []string{"确定"}
	confirm.Actions = []protocol.Action{protocol.ActionTap}
	scroll.Children = []*protocol.ReadNode{confirm}
	return &protocol.InspectionView{
		ObservationID: "O2", Origin: "P1", Revision: 4,
		CapturedAt: "2026-11-10T03:00:00Z", Scope: "ref",
		View:    protocol.ViewDetailed,
		Matches: 1, Total: 1, Blocks: []protocol.InspectionBlock{testRefBlock(scroll)},
	}
}

func testInspectionQueryView() *protocol.InspectionView {
	button := testNode("n7", protocol.RoleButton, testBounds(40, 600, 240, 680))
	button.Label = []string{"确定"}
	button.Actions = []protocol.Action{protocol.ActionTap}

	group := testNode("n9", protocol.RoleView, testBounds(0, 700, 1080, 900))
	text := testNode("n10", protocol.RoleText, testBounds(40, 720, 600, 780))
	text.Label = []string{"确定 | match n11 hit n11\nend inspect"}
	cancel := testNode("n11", protocol.RoleButton, testBounds(40, 800, 240, 880))
	cancel.Label = []string{"取消"}
	cancel.Actions = []protocol.Action{protocol.ActionTap}
	cancel.Checked = nil
	group.Children = []*protocol.ReadNode{text, cancel}

	return &protocol.InspectionView{
		ObservationID: "O2", Origin: "P1", Revision: 4,
		CapturedAt: "2026-11-10T03:00:00Z", Scope: "target",
		View: protocol.ViewDetailed,
		Blocks: []protocol.InspectionBlock{
			{Root: button, Marks: []protocol.InspectionMark{{Kind: "match", Ref: "n7", Hit: []string{"n7"}}},
				Context: []protocol.InspectionContext{
					{Relation: "parent", Ref: "n5", Role: protocol.RoleScroll},
					{Relation: "before", Ref: "n6", Role: protocol.RoleText, Text: "选项 \"A\""},
				}},
			{Root: group, Marks: []protocol.InspectionMark{
				{Kind: "match", Ref: "n9", Hit: []string{"n9", "n10"}},
				{Kind: "unknown", Ref: "n11", Hit: []string{"n11"}},
			}, ContextTruncated: true},
		},
		Matches: 2, Total: 3, TargetTotal: new(6), Unknown: []string{"n11", "n12"}, UnknownTotal: new(2), Truncated: true,
	}
}

const testTreeTextInspectTreeGolden = `inspect v5 scope=tree observation=O2 revision=4 captured_at=2026-11-10T03:00:00Z tree_scope=reported_visible_with_context view=detailed nodes=3 entries=3

n1 root [0,0,1080,2400]
  n5 scroll [0,220,1080,2400] axis=y
    n7 button [40,600,240,680] "确定" tap
end inspect
`

const testTreeTextInspectSubtreeGolden = `inspect v5 scope=ref observation=O2 revision=4 captured_at=2026-11-10T03:00:00Z tree_scope=reported_visible_with_context view=detailed matches=1 total=1 truncated=false nodes=2 entries=2

match n5 hit n5
subtree
  n5 scroll [0,220,1080,2400] axis=y
    n7 button [40,600,240,680] "确定" tap
end inspect
`

const testTreeTextInspectQueryGolden = `inspect v5 scope=target observation=O2 revision=4 captured_at=2026-11-10T03:00:00Z tree_scope=reported_visible_with_context view=detailed matches=2 total=3 target_total=6 unknown=[n11 n12] unknown_total=2 truncated=true nodes=4 entries=4

match n7 hit n7
context
  parent n5 scroll
  before n6 text "选项 \"A\""
subtree
  n7 button [40,600,240,680] "确定" tap

match n9 hit n9 n10 context_truncated=true
subtree
  n9 view [0,700,1080,900]
    n10 text [40,720,600,780] "确定 | match n11 hit n11\nend inspect"
    n11 button [40,800,240,880] "取消" tap checked=null | unknown n11 hit n11
end inspect
`

func TestTreeTextFullGolden(t *testing.T) {
	result := &protocol.Result{Observation: &protocol.Observation{
		Status: "complete", ID: "O3", Revision: 3,
		Tree: &protocol.ReadTreeValue{Full: testFullTree()},
	}}
	if block := mustRenderTreeText(t, result); block != testTreeTextFullGolden {
		t.Fatalf("full block mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, testTreeTextFullGolden)
	}
}

func TestTreeTextDeltaGolden(t *testing.T) {
	result := &protocol.Result{Observation: &protocol.Observation{
		Status: "complete", ID: "O4", Revision: 4,
		Tree: &protocol.ReadTreeValue{Delta: testDelta()},
	}}
	if block := mustRenderTreeText(t, result); block != testTreeTextDeltaGolden {
		t.Fatalf("delta block mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, testTreeTextDeltaGolden)
	}
}

func TestTreeTextUsesExtractedEncoderByteForByte(t *testing.T) {
	full := &protocol.Result{Observation: &protocol.Observation{
		ID: "O3", Tree: &protocol.ReadTreeValue{Full: testFullTree()},
	}}
	delta := &protocol.Result{Observation: &protocol.Observation{
		ID: "O4", Tree: &protocol.ReadTreeValue{Delta: testDelta()},
	}}

	gotFull, ok := renderTreeText(full)
	if !ok {
		t.Fatal("MCP full tree text is not representable")
	}
	wantFull, ok := treetext.EncodeFull("O3", testFullTree())
	if !ok {
		t.Fatal("extracted full tree text is not representable")
	}
	if gotFull != wantFull {
		t.Fatalf("MCP and extracted full bytes differ:\n--- MCP ---\n%s\n--- treetext ---\n%s",
			gotFull, wantFull)
	}

	gotDelta, ok := renderTreeText(delta)
	if !ok {
		t.Fatal("MCP delta text is not representable")
	}
	wantDelta, ok := treetext.EncodeDelta("O4", testDelta())
	if !ok {
		t.Fatal("extracted delta text is not representable")
	}
	if gotDelta != wantDelta {
		t.Fatalf("MCP and extracted delta bytes differ:\n--- MCP ---\n%s\n--- treetext ---\n%s",
			gotDelta, wantDelta)
	}
}

func TestTreeTextDeltaOwnDefaultsAndNestedReferences(t *testing.T) {
	base := testFullTree()
	base.Root.Children[0].Children[0].TapConfidence = protocol.TapInferred
	target := testFullTree()
	group := target.Root.Children[0]
	group.Children[0].Selected = new(true)
	nested := testNode("n20", protocol.RoleGroup, protocol.HiddenBounds())
	nested.Label = []string{"rest"}
	child := testNode("n21", protocol.RoleButton, protocol.UnknownBounds())
	child.Label = []string{"更多"}
	child.Truncated = true
	nested.Children = []*protocol.ReadNode{group.Children[1], child}
	group.Children = []*protocol.ReadNode{group.Children[0], group.Children[2], nested}
	target.Root.Children[1].Children[0].Children = nil
	text := mustParseDeltaFixture(t, testTreeTextDeltaGolden, "O4")
	var structured protocol.ReadDelta
	if err := protocol.Decode([]byte(mustJSON(t, testDelta())), &structured); err != nil {
		t.Fatal(err)
	}
	for _, d := range []*protocol.ReadDelta{text, &structured} {
		got, err := observation.ReadApply(base, d)
		if err != nil || !observation.ReadEqual(got, target) || mustJSON(t, got) != mustJSON(t, target) {
			t.Fatalf("independent reconstruction failed: %v", err)
		}
	}
}

// TestTreeTextV8TruncatedColumn pins the complete-node truncation column: it
// sits after resource and before context, only the true fact is written, and a
// chain definition carrying it always spells its columns instead of using the
// anonymous shorthand.
func TestTreeTextV8TruncatedColumn(t *testing.T) {
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	truncated := testNode("n2", protocol.RoleButton, protocol.HiddenBounds())
	truncated.Label = []string{"超长标题"}
	truncated.Actions = []protocol.Action{protocol.ActionTap}
	truncated.Resource = testStringPtr("btn")
	truncated.Truncated = true

	chain := testNode("", protocol.RoleView, protocol.HiddenBounds())
	chain.Chain = []string{"n3", "n4"}
	chain.Truncated = true

	root.Children = []*protocol.ReadNode{truncated, chain}
	tree := &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root}
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree},
	}})
	for _, want := range []string{
		// The default tap of a button stays omitted; the truncation column
		// still follows resource and precedes context.
		" n2 button \"超长标题\" resource=\"btn\" truncated=true\n",
		" chain [n3 n4] view truncated=true\n",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("missing %q in:\n%s", want, block)
		}
	}
	if strings.Contains(block, "\n  [n3 n4]\n") {
		t.Fatalf("truncated chain used the anonymous shorthand:\n%s", block)
	}
	parsed := parseFullTreeText(t, block)
	if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
		t.Fatalf("truncated full tree did not round-trip:\n got %s\nwant %s", got, want)
	}
	if !parsed.Root.Children[0].Truncated || !parsed.Root.Children[1].Truncated {
		t.Fatal("truncated column did not round-trip")
	}
}

// TestTreeTextV8TruncatedColumnRejects keeps the complete-node column strict:
// the false default is omitted, the column appears exactly once between
// resource and context, and null or other values are never spellable.
func TestTreeTextV8TruncatedColumnRejects(t *testing.T) {
	for _, column := range []string{
		"button tap truncated=false",
		"button tap truncated=null",
		"button tap truncated=yes",
		"button tap truncated=true truncated=true",
		"button tap truncated=true resource=\"r\"",
		"button context truncated=true",
	} {
		if _, err := parseV8NodeContent("n2 "+column, nil); err == nil {
			t.Fatalf("column %q was accepted", column)
		}
	}
}

// TestTreeTextInspectRejectsTruncatedLabel proves the detailed inspect parser
// never accepts the compact truncation fact, for either assignment.
func TestTreeTextInspectRejectsTruncatedLabel(t *testing.T) {
	block := strings.Replace(testTreeTextInspectSubtreeGolden, " axis=y", " axis=y truncated=true", 1)
	if _, err := parseInspectionTextValue(block); err == nil {
		t.Fatal("inspect v5 accepted a truncated label")
	}
	if _, err := parseInspectionTextValue(strings.Replace(block, "truncated=true", "truncated=false", 1)); err == nil {
		t.Fatal("inspect v5 accepted an explicit truncated=false")
	}
}

func TestTreeTextV8FieldInverse(t *testing.T) {
	block := `tree v8 full

n1 root 0,0,1080,2400
 n2 group "label @ !tap _72" value="v" hint="h" long_press text swipe enabled=false focused=true selected=null protected=false checked=true axis=both resource="r" context
end tree
`
	parsed, err := parseFullTreeTextValue(block, "Oabc_72")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	child := testNode("n2", protocol.RoleGroup, protocol.HiddenBounds())
	child.Label = []string{"label @ !tap _72"}
	child.Value = testStringPtr("v")
	child.Hint = testStringPtr("h")
	child.Actions = []protocol.Action{
		protocol.ActionLongPress, protocol.ActionText, protocol.ActionSwipe,
	}
	child.Enabled = testBoolPtr(false)
	child.Focused = testBoolPtr(true)
	child.Selected = nil
	child.Protected = testBoolPtr(false)
	child.Checked = testBoolPtr(true)
	child.Axis = protocol.AxisBoth
	child.Resource = testStringPtr("r")
	child.Context = true
	root.Children = []*protocol.ReadNode{child}
	want := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
	}
	if got, wantJSON := mustJSON(t, parsed), mustJSON(t, want); got != wantJSON {
		t.Fatalf("field inverse mismatch:\n got %s\nwant %s", got, wantJSON)
	}
}

func TestTreeTextV8DefaultActionInverse(t *testing.T) {
	cases := []struct {
		name   string
		column string
		want   []protocol.Action
	}{
		{"button-default", "button", []protocol.Action{protocol.ActionTap}},
		{"button-insert-before-long-press", "button long_press", []protocol.Action{protocol.ActionTap, protocol.ActionLongPress}},
		{"button-capability-missing", "button long_press !tap", []protocol.Action{protocol.ActionLongPress}},
		{"input-capability-missing", "input tap !text", []protocol.Action{protocol.ActionTap}},
		{"scroll-capability-missing", "scroll 0,0,10,10 long_press !swipe", []protocol.Action{protocol.ActionLongPress}},
		{"explicit-default", "input text", []protocol.Action{protocol.ActionText}},
		{"duplicate-explicit-default", "button tap tap long_press", []protocol.Action{
			protocol.ActionTap, protocol.ActionTap, protocol.ActionLongPress,
		}},
		{"duplicate-with-negation", "button long_press long_press !tap", []protocol.Action{
			protocol.ActionLongPress, protocol.ActionLongPress,
		}},
		{"duplicate-without-default-role", "group text text", []protocol.Action{
			protocol.ActionText, protocol.ActionText,
		}},
		{"all-explicit", "button tap long_press text swipe", []protocol.Action{
			protocol.ActionTap, protocol.ActionLongPress, protocol.ActionText, protocol.ActionSwipe,
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			block := "tree v8 full\n\nn1 root 0,0,100,100\n n2 " +
				testCase.column + "\nend tree\n"
			tree, err := parseFullTreeTextValue(block, "O1")
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got := tree.Root.Children[0].Actions; !reflect.DeepEqual(got, testCase.want) {
				t.Fatalf("actions = %v, want %v", got, testCase.want)
			}
		})
	}
	for _, column := range []string{
		"button tap !tap",
		"input !tap",
		"group !tap",
		"button long_press long_press",
		"button long_press !text",
		"button !tap tap",
		"button !tap !tap",
	} {
		t.Run("reject/"+column, func(t *testing.T) {
			block := "tree v8 full\n\nn1 root 0,0,100,100\n n2 " +
				column + "\nend tree\n"
			if _, err := parseFullTreeTextValue(block, "O1"); err == nil {
				t.Fatalf("invalid default-action spelling was accepted: %s", column)
			}
		})
	}
}

func TestTreeTextV8PreservesDuplicateExplicitActions(t *testing.T) {
	button := testNode("n2", protocol.RoleButton, protocol.HiddenBounds())
	button.Actions = []protocol.Action{
		protocol.ActionTap, protocol.ActionTap, protocol.ActionLongPress,
	}
	scroll := testNode("n3", protocol.RoleScroll, testBounds(0, 20, 10, 40))
	scroll.Actions = []protocol.Action{
		protocol.ActionLongPress, protocol.ActionLongPress,
	}
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 100, 100))
	root.Children = []*protocol.ReadNode{button, scroll}
	tree := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
	}
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree},
	}})
	for _, want := range []string{
		" n2 button tap tap long_press\n",
		" n3 scroll 0,20,10,40 long_press long_press !swipe\n",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("duplicate explicit actions were not preserved with %q:\n%s", want, block)
		}
	}
	parsed, err := parseFullTreeTextValue(block, "O1")
	if err != nil {
		t.Fatalf("parse duplicate actions: %v", err)
	}
	if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
		t.Fatalf("duplicate-action round trip mismatch:\n got %s\nwant %s", got, want)
	}
}

func TestTreeTextV8StrictGeometryAndCounts(t *testing.T) {
	cases := []struct {
		name  string
		block string
	}{
		{"full-count-too-large", "tree v8 full nodes=3\n\nn1 root 0,0,1,1\n n2 group\nend tree\n"},
		{"full-count-nonpositive", "tree v8 full nodes=0\n\nn1 root 0,0,1,1\nend tree\n"},
		{"full-count-leading-zero", "tree v8 full nodes=02\n\nn1 root 0,0,1,1\n n2 group\nend tree\n"},
		{"duplicate-header-field", "tree v8 full nodes=1\n\nn1 root 0,0,1,1\nend tree\n"},
		{"old-bracket-geometry", "tree v8 full\n\nn1 root [0,0,1,1]\nend tree\n"},
		{"two-space-indent", "tree v8 full\n\nn1 root 0,0,1,1\n  n2 group\nend tree\n"},
		{"indent-skip", "tree v8 full\n\nn1 root 0,0,1,1\n  n2 group\nend tree\n"},
		{"leading-zero-coordinate", "tree v8 full\n\nn1 root 01,0,1,1\nend tree\n"},
		{"negative-zero-coordinate", "tree v8 full\n\nn1 root -0,0,1,1\nend tree\n"},
		{"reversed-rectangle", "tree v8 full\n\nn1 root 2,0,1,1\nend tree\n"},
		{"duplicate-node-ref", "tree v8 full\n\nn1 root 0,0,1,1\n n1 group\nend tree\n"},
		{"point", "tree v8 full\n\nn1 root 0,0,1,1\n n2 button 0,0\nend tree\n"},
		{"button-rectangle", "tree v8 full\n\nn1 root 0,0,1,1\n n2 button 0,0,1,1\nend tree\n"},
		{"button-at", "tree v8 full\n\nn1 root 0,0,1,1\n n2 button @\nend tree\n"},
		{"hidden-scroll", "tree v8 full\n\nn1 root 0,0,1,1\n n2 scroll\nend tree\n"},
		{"hidden-root", "tree v8 full\n\nn1 root\nend tree\n"},
		{"update-point", "tree v8 delta base=O1\n\nupdates\n n2 button 0,0\nend tree\n"},
		{"new-point", "tree v8 delta base=O1\n\nchildren n1\n n2 group\n  n3 button 0,0\nend tree\n"},
		{"short-base", "tree v8 delta base=_1\n\nend tree\n"},
		{"new-chain", "tree v8 delta base=O1\n\nchildren n1\n chain [n2 n3] view\nend tree\n"},
		{"orphan-at", "tree v8 full\n\nn1 root @\nend tree\n"},
		{"chain-at", "tree v8 full\n\nn1 root 0,0,1,1\n chain [n2 n3] scroll @\nend tree\n"},
		{"no-delivered-ancestor-at", "tree v8 full\n\nn1 root -\n n2 scroll @\nend tree\n"},
		{"delta-count", "tree v8 delta base=O1 changes=2\n\n~ n2 label=[\"x\"]\nend tree\n"},
		{"delta-cross-definition-at", "tree v8 delta base=O1\n\nchildren n1\n n2 scroll 0,0,1,1\n n3 scroll @\nend tree\n"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var err error
			if strings.Contains(testCase.block, " delta ") {
				_, err = parseDeltaTextValue(testCase.block, "O2")
			} else {
				_, err = parseFullTreeTextValue(testCase.block, "O2")
			}
			if err == nil {
				t.Fatalf("invalid v8 tree was accepted:\n%s", testCase.block)
			}
		})
	}
}

func TestTreeTextV8SameBaseIndependentDeltas(t *testing.T) {
	baseChild := testNode("n2", protocol.RoleText, protocol.HiddenBounds())
	baseChild.Label = []string{"base"}
	baseRoot := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 100, 100))
	baseRoot.Children = []*protocol.ReadNode{baseChild}
	base := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: baseRoot,
	}
	add := mustParseDeltaFixture(t, `tree v8 delta base=Oabc_72

children n1
 rest
 n3 button "added"
end tree
`, "Oabc_76")
	update := mustParseDeltaFixture(t, `tree v8 delta base=Oabc_72

updates
 n2 "updated"
end tree
`, "Oabc_76")
	if add.Base != "Oabc_72" || update.Base != "Oabc_72" {
		t.Fatalf("independent bases = %q and %q", add.Base, update.Base)
	}
	original := mustJSON(t, base)
	first := cloneReadTree(t, base)
	firstApplied, err := observation.ReadApply(first, add)
	if err != nil {
		t.Fatalf("apply add: %v", err)
	}
	second := cloneReadTree(t, base)
	secondApplied, err := observation.ReadApply(second, update)
	if err != nil {
		t.Fatalf("apply update: %v", err)
	}
	firstTree := observation.UnpackTree(firstApplied)
	secondTree := observation.UnpackTree(secondApplied)
	if got := len(firstTree.Root.Children); got != 2 {
		t.Fatalf("add result children = %d, want 2", got)
	}
	if got := firstTree.Root.Children[0].Label; !reflect.DeepEqual(got, []string{"base"}) {
		t.Fatalf("add delta leaked the update label: %v", got)
	}
	if got := len(secondTree.Root.Children); got != 1 {
		t.Fatalf("update result children = %d, want 1", got)
	}
	if got := secondTree.Root.Children[0].Label; !reflect.DeepEqual(got, []string{"updated"}) {
		t.Fatalf("update label = %v", got)
	}
	if got := mustJSON(t, base); got != original {
		t.Fatalf("application mutated the shared base:\n got %s\nwant %s", got, original)
	}
}

func mustParseDeltaFixture(t *testing.T, block, currentO string) *protocol.ReadDelta {
	t.Helper()
	delta, err := parseDeltaTextValue(block, currentO)
	if err != nil {
		t.Fatalf("parse delta: %v", err)
	}
	return delta
}

func cloneReadTree(t *testing.T, tree *protocol.ReadTree) *protocol.ReadTree {
	t.Helper()
	raw, err := protocol.JSON(tree)
	if err != nil {
		t.Fatalf("marshal tree: %v", err)
	}
	var clone protocol.ReadTree
	if err := protocol.Decode(raw, &clone); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	return &clone
}

// TestTreeTextChainDefinition pins the v8 explicit chain definition: consecutive
// anonymous single-child nodes fold into one definition line whose ref list
// expands to distinct logical nodes in nodes=. The refs are not re-expanded as
// separate lines; entries= counts definition lines only.
func TestTreeTextChainDefinition(t *testing.T) {
	title := testNode("n4", protocol.RoleText, protocol.HiddenBounds())
	title.Label = []string{"标题"}
	chain := &protocol.ReadNode{
		Chain:   []string{"n2", "n3"},
		Role:    protocol.RoleView,
		Bounds:  protocol.HiddenBounds(),
		Label:   []string{},
		Actions: []protocol.Action{},
		Enabled: testBoolPtr(true), Focused: testBoolPtr(false),
		Selected: testBoolPtr(false), Protected: testBoolPtr(false),
		Checked:  testBoolPtr(false),
		Children: []*protocol.ReadNode{title},
	}
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	root.Children = []*protocol.ReadNode{chain}
	tree := &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root}

	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O5", Tree: &protocol.ReadTreeValue{Full: tree},
	}})
	want := "tree v8 full\n\n" +
		"n1 root 0,0,1080,2400\n" +
		" chain [n2 n3] view\n" +
		"  n4 \"标题\"\nend tree\n"
	if block != want {
		t.Fatalf("chain block mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, want)
	}
	if _, got, err := parseV8Subtree(parseTreeTextBlock(t, block).body, true); err != nil || got != 4 {
		t.Fatalf("chain nodes=%d, %v", got, err)
	}
	parsed := parseFullTreeText(t, block)
	if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
		t.Fatalf("chain definition did not round-trip:\n got %s\nwant %s", got, want)
	}
}

func TestTreeTextV8OmitsViewRoles(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*protocol.ReadNode)
	}{
		{"no-fields", nil},
		{"unknown-geometry", func(node *protocol.ReadNode) {
			node.Bounds = protocol.UnknownBounds()
		}},
		{"enabled-false", func(node *protocol.ReadNode) {
			node.Enabled = testBoolPtr(false)
		}},
		{"enabled-null", func(node *protocol.ReadNode) {
			node.Enabled = nil
		}},
		{"focused-true", func(node *protocol.ReadNode) {
			node.Focused = testBoolPtr(true)
		}},
		{"selected-true", func(node *protocol.ReadNode) {
			node.Selected = testBoolPtr(true)
		}},
		{"protected-true", func(node *protocol.ReadNode) {
			node.Protected = testBoolPtr(true)
		}},
		{"checked-true", func(node *protocol.ReadNode) {
			node.Checked = testBoolPtr(true)
		}},
		{"checked-null", func(node *protocol.ReadNode) {
			node.Checked = nil
		}},
		{"value", func(node *protocol.ReadNode) {
			node.Value = testStringPtr("")
		}},
		{"hint", func(node *protocol.ReadNode) {
			node.Hint = testStringPtr("hint")
		}},
		{"tap", func(node *protocol.ReadNode) {
			node.Actions = []protocol.Action{protocol.ActionTap}
		}},
		{"long-press", func(node *protocol.ReadNode) {
			node.Actions = []protocol.Action{protocol.ActionLongPress}
		}},
		{"swipe", func(node *protocol.ReadNode) {
			node.Actions = []protocol.Action{protocol.ActionSwipe}
		}},
		{"axis", func(node *protocol.ReadNode) {
			node.Axis = protocol.AxisY
		}},
		{"resource", func(node *protocol.ReadNode) {
			node.Resource = testStringPtr("res")
		}},
		{"context", func(node *protocol.ReadNode) {
			node.Context = true
		}},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			child := testNode("n2", protocol.RoleView, protocol.HiddenBounds())
			if testCase.mutate != nil {
				testCase.mutate(child)
			}
			root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
			root.Children = []*protocol.ReadNode{child}
			tree := &protocol.ReadTree{
				Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
			}
			block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
				ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree},
			}})
			line := treeTextLineForRef(t, block, "n2")
			tokens := tokenizeTreeTextLine(strings.TrimLeft(line, " "))
			if len(tokens) == 0 || tokens[0] != "n2" {
				t.Fatalf("unexpected view line: %q", line)
			}
			if strings.TrimRight(line, " ") != line {
				t.Fatalf("view line has trailing spaces: %q", line)
			}
			if testCase.name == "no-fields" && line != " n2" {
				t.Fatalf("fieldless view line = %q, want a direct newline after the ref", line)
			}
			if len(tokens) > 1 && protocol.Role(tokens[1]).Valid() {
				t.Fatalf("view role was not omitted: %q", line)
			}
			parsed := parseFullTreeText(t, block)
			if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
				t.Fatalf("view omission did not round-trip:\n got %s\nwant %s", got, want)
			}
		})
	}
}

func TestTreeTextV8RoleRecoveryMatrix(t *testing.T) {
	type firstColumn struct {
		name             string
		mutate           func(*protocol.ReadNode)
		quotedLabel      bool
		roleWordIfHidden bool
	}
	firstColumns := []firstColumn{
		{"label-coordinates", func(node *protocol.ReadNode) {
			node.Label = []string{"120,300", "@"}
		}, true, false},
		{"label-view", func(node *protocol.ReadNode) {
			node.Label = []string{"view"}
		}, true, false},
		{"label-text", func(node *protocol.ReadNode) {
			node.Label = []string{"text"}
		}, true, false},
		{"label-empty", func(node *protocol.ReadNode) {
			node.Label = []string{""}
		}, true, false},
		{"value", func(node *protocol.ReadNode) {
			node.Value = testStringPtr("")
		}, false, false},
		{"hint", func(node *protocol.ReadNode) {
			node.Hint = testStringPtr("hint")
		}, false, false},
		{"tap", func(node *protocol.ReadNode) {
			node.Actions = []protocol.Action{protocol.ActionTap}
		}, false, false},
		{"swipe", func(node *protocol.ReadNode) {
			node.Actions = []protocol.Action{protocol.ActionSwipe}
		}, false, false},
		{"long-press", func(node *protocol.ReadNode) {
			node.Actions = []protocol.Action{protocol.ActionLongPress}
		}, false, false},
		{"action-text", func(node *protocol.ReadNode) {
			node.Actions = []protocol.Action{protocol.ActionText}
		}, false, true},
		{"value-then-action-text", func(node *protocol.ReadNode) {
			node.Value = testStringPtr("")
			node.Actions = []protocol.Action{protocol.ActionText}
		}, false, false},
		{"state-word", func(node *protocol.ReadNode) {
			node.Enabled = nil
		}, false, false},
		{"context", func(node *protocol.ReadNode) {
			node.Context = true
		}, false, false},
		{"line-end", nil, false, false},
	}
	geometries := []struct {
		name   string
		bounds func(protocol.Role) protocol.ReadBounds
	}{
		{"unknown", func(protocol.Role) protocol.ReadBounds { return protocol.UnknownBounds() }},
		{"known", func(role protocol.Role) protocol.ReadBounds {
			if role == protocol.RoleRoot || role == protocol.RoleScroll {
				return testBounds(1, 2, 3, 4)
			}
			return protocol.HiddenBounds()
		}},
	}
	roles := []protocol.Role{
		protocol.RoleRoot, protocol.RoleGroup, protocol.RoleText, protocol.RoleButton,
		protocol.RoleInput, protocol.RoleCheckbox, protocol.RoleRadio, protocol.RoleSwitch,
		protocol.RoleToggle, protocol.RoleScroll, protocol.RoleImage, protocol.RoleView,
	}
	for _, role := range roles {
		for _, geometry := range geometries {
			for _, firstColumn := range firstColumns {
				caseName := string(role) + "/" + geometry.name + "/" + firstColumn.name
				t.Run(caseName, func(t *testing.T) {
					bounds := geometry.bounds(role)
					child := testNode("n2", role, bounds)
					if firstColumn.mutate != nil {
						firstColumn.mutate(child)
					}
					root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
					root.Children = []*protocol.ReadNode{child}
					tree := &protocol.ReadTree{
						Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
					}
					if role == protocol.RoleRoot && firstColumn.name == "tap" {
						requireNoTreeText(t, &protocol.Result{Observation: &protocol.Observation{ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree}}})
						return
					}
					block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
						ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree},
					}})
					line := treeTextLineForRef(t, block, "n2")
					tokens := tokenizeTreeTextLine(strings.TrimLeft(line, " "))
					if len(tokens) == 0 || tokens[0] != "n2" {
						t.Fatalf("unexpected node line: %q", line)
					}
					gotExplicit := len(tokens) > 1 && protocol.Role(tokens[1]).Valid()
					defaultRole := protocol.RoleView
					if bounds.Kind == protocol.GeometryHidden && firstColumn.quotedLabel {
						defaultRole = protocol.RoleText
					}
					firstIsRole := bounds.Kind == protocol.GeometryHidden &&
						firstColumn.roleWordIfHidden
					wantExplicit := firstIsRole || role != defaultRole
					if gotExplicit != wantExplicit {
						t.Fatalf("explicit role = %t, want %t: %q", gotExplicit, wantExplicit, line)
					}
					parsed := parseFullTreeText(t, block)
					if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
						t.Fatalf("role matrix did not round-trip:\n got %s\nwant %s", got, want)
					}
				})
			}
		}
	}
}

// A scroll can reference an ancestor. Hidden or unknown ancestors
// preserve the nearest rectangle, and a different nearer rectangle shadows it.
func TestTreeTextV8AtAbbreviation(t *testing.T) {
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	group := testNode("n2", protocol.RoleGroup, protocol.HiddenBounds())
	button := testNode("n3", protocol.RoleButton, protocol.HiddenBounds())
	button.Actions = []protocol.Action{protocol.ActionTap}
	text := testNode("n4", protocol.RoleText, protocol.HiddenBounds())
	text.Label = []string{"540,100", "@"}
	hidden := testNode("n7", protocol.RoleGroup, protocol.HiddenBounds())
	hidden.Children = []*protocol.ReadNode{testNode("n8", protocol.RoleScroll, root.Bounds)}
	unknown := testNode("n10", protocol.RoleGroup, protocol.UnknownBounds())
	unknown.Children = []*protocol.ReadNode{testNode("n11", protocol.RoleScroll, root.Bounds)}
	group.Children = []*protocol.ReadNode{button, text, hidden, unknown}

	rectScroll := testNode("n5", protocol.RoleScroll, root.Bounds)
	movedScroll := testNode("n6", protocol.RoleScroll, testBounds(0, 500, 1080, 2400))
	movedScroll.Children = []*protocol.ReadNode{testNode("n9", protocol.RoleScroll, root.Bounds)}

	root.Children = []*protocol.ReadNode{group, rectScroll, movedScroll}
	tree := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
	}
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree},
	}})
	const want = `tree v8 full

n1 root 0,0,1080,2400
 n2 group
  n3 button
  n4 "540,100" "@"
  n7 group
   n8 scroll @ !swipe
  n10 group -
   n11 scroll @ !swipe
 n5 scroll @ !swipe
 n6 scroll 0,500,1080,2400 !swipe
  n9 scroll 0,0,1080,2400 !swipe
end tree
`
	if block != want {
		t.Fatalf("at-abbreviation rendering mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, want)
	}
	parsed := parseFullTreeText(t, block)
	if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
		t.Fatalf("@ abbreviation did not round-trip:\n got %s\nwant %s", got, want)
	}
}

func TestTreeTextV8ChainAndGeometry(t *testing.T) {
	chainNode := func(refs []string, role protocol.Role, bounds protocol.ReadBounds) *protocol.ReadNode {
		node := testNode("", role, bounds)
		node.Chain = refs
		return node
	}
	anonymous := chainNode([]string{"n10", "n11"}, protocol.RoleView, protocol.HiddenBounds())
	anonymous.Children = []*protocol.ReadNode{func() *protocol.ReadNode {
		child := testNode("n12", protocol.RoleText, protocol.HiddenBounds())
		child.Label = []string{"child"}
		return child
	}()}
	group := chainNode([]string{"n20", "n21"}, protocol.RoleGroup, protocol.HiddenBounds())
	known := chainNode([]string{"n30", "n31"}, protocol.RoleScroll, testBounds(1, 2, 3, 4))
	unknown := chainNode([]string{"n32", "n33"}, protocol.RoleView, protocol.UnknownBounds())
	context := chainNode([]string{"n34", "n35"}, protocol.RoleView, protocol.HiddenBounds())
	context.Context = true
	enabledNull := chainNode([]string{"n36", "n37"}, protocol.RoleView, protocol.HiddenBounds())
	enabledNull.Enabled = nil
	checkedNull := chainNode([]string{"n38", "n39"}, protocol.RoleView, protocol.HiddenBounds())
	checkedNull.Checked = nil
	label := chainNode([]string{"n40", "n41"}, protocol.RoleView, protocol.HiddenBounds())
	label.Label = []string{"chain label"}

	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	root.Children = []*protocol.ReadNode{
		anonymous, group, known, unknown, context, enabledNull, checkedNull, label,
	}
	tree := &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root}
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree},
	}})
	want := "tree v8 full\n\n" +
		"n1 root 0,0,1080,2400\n" +
		" chain [n10 n11] view\n" +
		"  n12 \"child\"\n" +
		" chain [n20 n21] group\n" +
		" chain [n30 n31] scroll 1,2,3,4\n" +
		" chain [n32 n33] view -\n" +
		" chain [n34 n35] view context\n" +
		" chain [n36 n37] view enabled=null\n" +
		" chain [n38 n39] view checked=null\n" +
		" chain [n40 n41] view \"chain label\"\n" +
		"end tree\n"
	if block != want {
		t.Fatalf("chain rendering mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, want)
	}
	if _, got, err := parseV8Subtree(parseTreeTextBlock(t, block).body, true); err != nil || got != 18 {
		t.Fatalf("chain nodes=%d, %v", got, err)
	}
	parsed := parseFullTreeText(t, block)
	if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
		t.Fatalf("chain definitions did not round-trip:\n got %s\nwant %s", got, want)
	}
}

func TestTreeTextV8CompactBytesWin(t *testing.T) {
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	view := testNode("n2", protocol.RoleView, protocol.HiddenBounds())
	text := testNode("n3", protocol.RoleText, protocol.HiddenBounds())
	text.Label = []string{"title"}
	chain := testNode("", protocol.RoleView, protocol.HiddenBounds())
	chain.Chain = []string{"n10", "n11"}
	child := testNode("n12", protocol.RoleText, protocol.HiddenBounds())
	child.Label = []string{"child"}
	chain.Children = []*protocol.ReadNode{child}
	tap := testNode("n4", protocol.RoleView, protocol.HiddenBounds())
	tap.Actions = []protocol.Action{protocol.ActionTap}
	root.Children = []*protocol.ReadNode{view, text, chain, tap}
	tree := &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root}
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O1", Tree: &protocol.ReadTreeValue{Full: tree},
	}})
	if !strings.Contains(block, "\n chain [n10 n11] view\n") || !strings.Contains(block, "\n n2\n") {
		t.Fatalf("fixture does not exercise v8 omissions:\n%s", block)
	}
	expanded := expandTreeTextRoles(block)
	if len(block) >= len(expanded) {
		t.Fatalf("compact block = %d bytes, explicit comparison = %d bytes", len(block), len(expanded))
	}
}

func TestTreeTextV8RestoreFullDefaults(t *testing.T) {
	base := testFullTree()
	n := base.Root.Children[0].Children[0]
	n.Enabled = new(false)
	n.Selected = new(true)
	n.TapConfidence = protocol.TapDeclared
	n.Resource = new("button")
	n.Truncated = true
	for _, tap := range []bool{true, false} {
		current := cloneReadTree(t, base)
		row := current.Root.Children[0].Children[0]
		row.Enabled = new(true)
		row.Selected = new(false)
		row.Focused = nil
		row.Label = nil
		row.Resource = nil
		row.Value = new("")
		row.TapConfidence = ""
		row.Truncated = false
		if !tap {
			row.Actions = nil
		}
		d, err := observation.ReadDiff("O3", base, current)
		if err != nil {
			t.Fatal(err)
		}
		block, ok := treetext.EncodeDelta("O4", d)
		if !ok || strings.Contains(block, "tap_confidence") || strings.Contains(block, "!tap") == tap {
			t.Fatalf("bad defaults: %q", block)
		}
		got, err := observation.ReadApply(base, parseDeltaText(t, block))
		if err != nil || mustJSON(t, got) != mustJSON(t, current) {
			t.Fatalf("defaults did not round trip: %v", err)
		}
	}
}

func TestTreeTextInspectTree(t *testing.T) {
	result := &protocol.Result{Inspection: testInspectionTreeView()}
	if block := mustRenderTreeText(t, result); block != testTreeTextInspectTreeGolden {
		t.Fatalf("inspect tree mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, testTreeTextInspectTreeGolden)
	}
}

func TestTreeTextInspectSubtree(t *testing.T) {
	result := &protocol.Result{Inspection: testInspectionSubtreeView()}
	if block := mustRenderTreeText(t, result); block != testTreeTextInspectSubtreeGolden {
		t.Fatalf("inspect subtree mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, testTreeTextInspectSubtreeGolden)
	}
}

func TestTreeTextInspectQuery(t *testing.T) {
	result := &protocol.Result{Inspection: testInspectionQueryView()}
	if block := mustRenderTreeText(t, result); block != testTreeTextInspectQueryGolden {
		t.Fatalf("inspect query mismatch:\n--- got ---\n%s\n--- want ---\n%s", block, testTreeTextInspectQueryGolden)
	}
}

func TestTreeTextInspectV5RequiresCompleteMarks(t *testing.T) {
	for _, edit := range [][2]string{
		{"n9 view [", "n9 ["},
		{"match n9 hit n9 n10", "match n9 hit n7"},
		{"| unknown n11 hit n11", "| unknown n10 hit n11"},
		{"| unknown n11 hit n11", ""},
		{"context_truncated=true", "context_truncated=false"},
		{"unknown=[n11 n12]", "unknown=[n11 n11]"},
		{"matches=2", "matches=3"},
		{"nodes=4", "nodes=6"},
		{"  parent n5 scroll", "parent n5 scroll"},
		{"subtree\n  n9", "subtree\nn9"},
	} {
		invalid := strings.Replace(testTreeTextInspectQueryGolden, edit[0], edit[1], 1)
		if _, err := parseInspectionTextValue(invalid); err == nil {
			t.Errorf("accepted invalid inspect edit %v", edit)
		}
	}
}

func TestTreeTextInspectV5UnknownAncestor(t *testing.T) {
	v := testInspectionQueryView()
	b := &v.Blocks[1]
	b.Marks[0].Kind = "unknown"
	b.Marks[1].Kind = "match"
	b.Context = []protocol.InspectionContext{{Relation: "parent", Ref: "n6", Role: protocol.RoleGroup, Text: strings.Repeat("行", 48), Shortened: true}}
	v.Unknown[0] = "n9"
	text := mustRenderTreeText(t, &protocol.Result{Inspection: v})
	requireTestContains(t, text, "\nunknown n9 hit n9 n10 context_truncated=true\ncontext\n")
	requireTestContains(t, text, " shortened=true\nsubtree\n  n9 view ")
	requireTestContains(t, text, " checked=null | match n11 hit n11\n")
	v.Origin = ""
	if got, want := mustJSON(t, parseInspectionText(t, text)), mustJSON(t, v); got != want {
		t.Fatalf("unknown ancestor projection changed data\n got %s\nwant %s", got, want)
	}
}

func TestTreeTextInspectV5PreservesChains(t *testing.T) {
	anonymous := testNode("", protocol.RoleView, testBounds(1, 2, 3, 4))
	anonymous.Chain = []string{"n10", "n11"}
	child := testNode("n12", protocol.RoleText, testBounds(1, 2, 3, 4))
	child.Label = []string{"child"}
	anonymous.Children = []*protocol.ReadNode{child}

	group := testNode("", protocol.RoleGroup, testBounds(0, 0, 10, 10))
	group.Chain = []string{"n20", "n21"}
	group.Actions = []protocol.Action{protocol.ActionLongPress}

	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 100, 100))
	root.Children = []*protocol.ReadNode{anonymous, group}
	view := &protocol.InspectionView{
		ObservationID: "O1", Origin: "P1", Revision: 1,
		CapturedAt: "2026-11-21T00:00:00Z", Scope: "tree",
		Tree: &protocol.ReadTree{
			Format: "full", Scope: protocol.Scope, View: protocol.ViewDetailed, Root: root,
		},
	}
	block := mustRenderTreeText(t, &protocol.Result{Inspection: view})
	for _, want := range []string{
		"\n  chain [n10 n11] view [1,2,3,4]\n",
		"\n  chain [n20 n21] group [0,0,10,10] long_press\n",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("inspect v5 chain block lacks %q:\n%s", want, block)
		}
	}
	parsed := parseInspectionText(t, block)
	want := *view
	want.Origin = ""
	if got, wantJSON := mustJSON(t, parsed), mustJSON(t, &want); got != wantJSON {
		t.Fatalf("inspect v5 chain round trip mismatch:\n got %s\nwant %s", got, wantJSON)
	}
}

func TestTreeTextIsPure(t *testing.T) {
	results := []*protocol.Result{
		{Observation: &protocol.Observation{ID: "O3", Tree: &protocol.ReadTreeValue{Full: testFullTree()}}},
		{Observation: &protocol.Observation{ID: "O4", Tree: &protocol.ReadTreeValue{Delta: testDelta()}}},
		{Inspection: testInspectionQueryView()},
	}
	for index, result := range results {
		first := mustRenderTreeText(t, result)
		for attempt := 0; attempt < 100; attempt++ {
			if again := mustRenderTreeText(t, result); again != first {
				t.Fatalf("result %d is not pure on attempt %d", index, attempt)
			}
		}
		encoded, err := protocol.JSON(result)
		if err != nil {
			t.Fatalf("result %d marshal: %v", index, err)
		}
		var restored protocol.Result
		if err := protocol.Decode(encoded, &restored); err != nil {
			t.Fatalf("result %d decode: %v", index, err)
		}
		if roundTrip := mustRenderTreeText(t, &restored); roundTrip != first {
			t.Fatalf("result %d changed after JSON round-trip:\n--- first ---\n%s\n--- again ---\n%s", index, first, roundTrip)
		}
	}
}

func TestTreeTextRoundTrip(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		tree := testFullTree()
		block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
			ID: "O3", Tree: &protocol.ReadTreeValue{Full: tree},
		}})
		parsed := parseFullTreeText(t, block)
		if got, want := mustJSON(t, parsed), mustJSON(t, tree); got != want {
			t.Fatalf("full round-trip mismatch:\n got %s\nwant %s", got, want)
		}
	})
	t.Run("delta", func(t *testing.T) {
		delta := testDelta()
		block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
			ID: "O4", Tree: &protocol.ReadTreeValue{Delta: delta},
		}})
		parsed := parseDeltaText(t, block)
		if got, want := mustJSONValue(t, parsed), mustJSONValue(t, delta); !reflect.DeepEqual(got, want) {
			t.Fatalf("delta round-trip mismatch:\n got %s\nwant %s", mustJSON(t, got), mustJSON(t, want))
		}
	})
	for _, testCase := range []struct {
		name string
		view *protocol.InspectionView
	}{
		{"tree", testInspectionTreeView()},
		{"ref", testInspectionSubtreeView()},
		{"target", testInspectionQueryView()},
	} {
		testCase := testCase
		t.Run("inspect/"+testCase.name, func(t *testing.T) {
			block := mustRenderTreeText(t, &protocol.Result{Inspection: testCase.view})
			parsed := parseInspectionText(t, block)
			want := *testCase.view
			want.Origin = ""
			if got, wantJSON := mustJSON(t, parsed), mustJSON(t, &want); got != wantJSON {
				t.Fatalf("inspection round-trip mismatch:\n got %s\nwant %s", got, wantJSON)
			}
		})
	}
}

func TestTreeTextCounts(t *testing.T) {
	for _, block := range []string{testTreeTextFullGolden, testTreeTextDeltaGolden} {
		if strings.Contains(parseTreeTextBlock(t, block).header, "s=") {
			t.Fatal("unexpected compact count")
		}
	}
	query := parseTreeTextBlock(t, testTreeTextInspectQueryGolden)
	if got, want := headerInt(t, query.header, "nodes"), countInspectNodeLines(query.body); got != want {
		t.Fatalf("inspect nodes = %d, want %d", got, want)
	}
	if got, want := headerInt(t, query.header, "entries"), countInspectNodeLines(query.body); got != want {
		t.Fatalf("inspect entries = %d, want %d", got, want)
	}
}

func TestTreeTextEscapes(t *testing.T) {
	label := "quote\" slash\\ line\n tab\t nul\x00 unit\x1f html<>& cjk中文 bad" + string([]byte{0xff})
	longLabel := strings.Repeat("长🙂", 2048)
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1, 1))
	root.Label = []string{label, "second[label]=value", "emoji🙂", longLabel}
	root.Resource = testStringPtr("res<&>")
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O1", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root}},
	}})
	parsed := parseTreeTextBlock(t, block)
	if len(parsed.body) != 1 {
		t.Fatalf("escaped label produced %d body lines:\n%s", len(parsed.body), block)
	}
	for _, want := range []string{
		`quote\" slash\\ line\n tab\t nul\u0000 unit\u001f html<>& cjk中文 bad` + "\uFFFD",
		`"second[label]=value"`,
		`"emoji🙂"`,
		`resource="res<&>"`,
		`end tree` + "\n",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("missing %q in:\n%s", want, block)
		}
	}
	if strings.Contains(block, "\r") {
		t.Fatalf("block contains CR:\n%s", block)
	}
	roundTrip := parseFullTreeText(t, block)
	if got, want := roundTrip.Root.Label[0], strings.ToValidUTF8(label, "\uFFFD"); got != want {
		t.Fatalf("escaped label did not round-trip: got %q, want %q", got, want)
	}
	if got, want := roundTrip.Root.Label[2], "emoji🙂"; got != want {
		t.Fatalf("non-BMP label did not round-trip: got %q, want %q", got, want)
	}
	if got, want := roundTrip.Root.Label[3], longLabel; got != want {
		t.Fatalf("long label did not round-trip: got %d bytes, want %d", len(got), len(want))
	}
	if got, want := roundTrip.Root.Resource, "res<&>"; got == nil || *got != want {
		t.Fatalf("escaped resource did not round-trip: %v", got)
	}
}

func TestTreeTextKeepsPreviouslyBoundedBlocks(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		tree := testLargeTree(699, 60, false)
		block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
			ID: "O3", Tree: &protocol.ReadTreeValue{Full: tree},
		}})
		assertCompleteTreeText(t, block, "tree v8 full", "end tree\n", 24*1024)
	})

	t.Run("delta", func(t *testing.T) {
		delta := &protocol.ReadDelta{Format: "delta", Base: "O3", View: protocol.ViewCompact}
		for index := 1; index <= 600; index++ {
			row := testNode("n"+strconv.Itoa(index), protocol.RoleText, protocol.HiddenBounds())
			row.Label = []string{strings.Repeat("y", 60)}
			delta.Updates = append(delta.Updates, row)
		}
		block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
			ID: "O4", Tree: &protocol.ReadTreeValue{Delta: delta},
		}})
		assertCompleteTreeText(t, block, "tree v8 delta base=O3", "end tree\n", 24*1024)
	})

	t.Run("inspect", func(t *testing.T) {
		tree := testLargeTree(799, 60, true)
		tree.View = protocol.ViewDetailed
		view := &protocol.InspectionView{
			ObservationID: "O2", Revision: 4, CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
			Tree: tree,
		}
		block := mustRenderTreeText(t, &protocol.Result{Inspection: view})
		assertCompleteTreeText(t, block, "inspect v5 scope=tree observation=O2 ", "end inspect\n", 32*1024)
	})
}

func TestTreeTextLargeFixtures(t *testing.T) {
	const (
		observationFullBytes  = 128 * 1024
		inspectionFullBytes   = 128 * 1024
		narrowInspectionBytes = 32 * 1024
	)

	t.Run("observation-full-128KiB", func(t *testing.T) {
		tree := testLargeTree(200, 700, false)
		result := &protocol.Result{Observation: &protocol.Observation{
			ID: "O3", Tree: &protocol.ReadTreeValue{Full: tree},
		}}
		block := mustRenderTreeText(t, result)
		assertCompleteTreeText(t, block, "tree v8 full", "end tree\n", observationFullBytes)
		if got, want := mustJSON(t, parseFullTreeText(t, block)), mustJSON(t, tree); got != want {
			t.Fatalf("observation full tree did not round-trip:\n got %s\nwant %s", got, want)
		}
		t.Logf("observation full tree text bytes=%d", len(block))
	})

	t.Run("inspection-full-128KiB", func(t *testing.T) {
		tree := testLargeTree(200, 700, true)
		view := &protocol.InspectionView{
			ObservationID: "O2", Revision: 4, CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
			Tree: tree,
		}
		block := mustRenderTreeText(t, &protocol.Result{Inspection: view})
		assertCompleteTreeText(t, block, "inspect v5 scope=tree observation=O2 ", "end inspect\n", inspectionFullBytes)
		if got, want := mustJSON(t, parseInspectionText(t, block)), mustJSON(t, view); got != want {
			t.Fatalf("inspection full tree did not round-trip:\n got %s\nwant %s", got, want)
		}
		t.Logf("inspection full tree text bytes=%d", len(block))
	})

	t.Run("inspection-subtree-32KiB", func(t *testing.T) {
		view := &protocol.InspectionView{
			ObservationID: "O2", Revision: 4, CapturedAt: "2026-11-10T03:00:00Z", Scope: "ref",
			View:    protocol.ViewDetailed,
			Matches: 1, Total: 1, Blocks: []protocol.InspectionBlock{testRefBlock(testLargeTree(80, 700, true).Root)},
		}
		block := mustRenderTreeText(t, &protocol.Result{Inspection: view})
		assertCompleteTreeText(t, block, "inspect v5 scope=ref observation=O2 ", "end inspect\n", narrowInspectionBytes)
		if got, want := mustJSON(t, parseInspectionText(t, block)), mustJSON(t, view); got != want {
			t.Fatalf("inspection subtree did not round-trip:\n got %s\nwant %s", got, want)
		}
		t.Logf("inspection subtree text bytes=%d", len(block))
	})

	t.Run("inspection-query-32KiB", func(t *testing.T) {
		root := testLargeTree(80, 700, true).Root
		root.Role = protocol.RoleGroup
		detail := testRefBlock(root)
		for _, child := range root.Children {
			detail.Marks = append(detail.Marks, protocol.InspectionMark{Kind: "match", Ref: child.Ref, Hit: []string{child.Ref}})
		}
		view := &protocol.InspectionView{
			ObservationID: "O2", Revision: 4, CapturedAt: "2026-11-10T03:00:00Z", Scope: "target",
			View: protocol.ViewDetailed, Matches: len(detail.Marks), Total: len(detail.Marks),
			Blocks: []protocol.InspectionBlock{detail},
		}
		block := mustRenderTreeText(t, &protocol.Result{Inspection: view})
		assertCompleteTreeText(t, block, "inspect v5 scope=target observation=O2 ", "end inspect\n", narrowInspectionBytes)
		if got, want := mustJSON(t, parseInspectionText(t, block)), mustJSON(t, view); got != want {
			t.Fatalf("inspection query did not round-trip:\n got %s\nwant %s", got, want)
		}
		t.Logf("inspection query text bytes=%d", len(block))
	})
}

func TestTreeTextRejectsUnrepresentableMetadata(t *testing.T) {
	validTree := func() *protocol.ReadTree {
		return &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact,
			Root: testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())}
	}
	cases := []struct {
		name   string
		result *protocol.Result
	}{
		{
			name: "missing observation id",
			result: &protocol.Result{Observation: &protocol.Observation{
				Tree: &protocol.ReadTreeValue{Full: validTree()},
			}},
		},
		{
			name: "tree value has both formats",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID:   "O3",
				Tree: &protocol.ReadTreeValue{Full: validTree(), Delta: &protocol.ReadDelta{Format: "delta", Base: "O1", View: protocol.ViewCompact}},
			}},
		},
		{
			name: "full format",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
					Format: "delta", Scope: protocol.Scope, View: protocol.ViewCompact,
					Root: testNode("n1", protocol.RoleRoot, protocol.UnknownBounds()),
				}},
			}},
		},
		{
			name: "full scope missing",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
					Format: "full", View: protocol.ViewCompact, Root: testNode("n1", protocol.RoleRoot, protocol.UnknownBounds()),
				}},
			}},
		},
		{
			name: "full scope invalid",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
					Format: "full", Scope: "visible", View: protocol.ViewCompact,
					Root: testNode("n1", protocol.RoleRoot, protocol.UnknownBounds()),
				}},
			}},
		},
		{
			name: "full view missing",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
					Format: "full", Scope: protocol.Scope,
					Root: testNode("n1", protocol.RoleRoot, protocol.UnknownBounds()),
				}},
			}},
		},
		{
			name: "full role invalid",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
					Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact,
					Root: testNode("n1", protocol.Role("card"), protocol.UnknownBounds()),
				}},
			}},
		},
		{
			name: "full action invalid",
			result: func() *protocol.Result {
				root := testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())
				root.Actions = []protocol.Action{protocol.Action("hover")}
				return &protocol.Result{Observation: &protocol.Observation{
					ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
						Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
					}},
				}}
			}(),
		},
		{
			name: "full axis invalid",
			result: func() *protocol.Result {
				root := testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())
				root.Axis = protocol.Axis("diagonal")
				return &protocol.Result{Observation: &protocol.Observation{
					ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
						Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
					}},
				}}
			}(),
		},
		{
			name: "full chain single ref",
			result: func() *protocol.Result {
				root := testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())
				root.Children = []*protocol.ReadNode{&protocol.ReadNode{
					Chain:  []string{"n2"},
					Role:   protocol.RoleGroup,
					Bounds: protocol.UnknownBounds(),
				}}
				return &protocol.Result{Observation: &protocol.Observation{
					ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
						Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
					}},
				}}
			}(),
		},
		{
			name: "full chain carries ref",
			result: func() *protocol.Result {
				root := testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())
				root.Children = []*protocol.ReadNode{&protocol.ReadNode{
					Ref:    "n2",
					Chain:  []string{"n2", "n3"},
					Role:   protocol.RoleGroup,
					Bounds: protocol.UnknownBounds(),
				}}
				return &protocol.Result{Observation: &protocol.Observation{
					ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
						Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
					}},
				}}
			}(),
		},
		{
			name: "full compact rectangle on non-scroll",
			result: func() *protocol.Result {
				root := testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())
				root.Children = []*protocol.ReadNode{
					testNode("n2", protocol.RoleButton, testBounds(0, 0, 10, 10)),
				}
				return &protocol.Result{Observation: &protocol.Observation{
					ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
						Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root,
					}},
				}}
			}(),
		},
		{
			name: "full detailed tree hides geometry",
			result: func() *protocol.Result {
				root := testNode("n1", protocol.RoleRoot, protocol.HiddenBounds())
				return &protocol.Result{Observation: &protocol.Observation{
					ID: "O3", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{
						Format: "full", Scope: protocol.Scope, View: protocol.ViewDetailed, Root: root,
					}},
				}}
			}(),
		},
		{
			name: "delta format",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Delta: &protocol.ReadDelta{Format: "full", Base: "O1", View: protocol.ViewCompact}},
			}},
		},
		{
			name: "delta base missing",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Delta: &protocol.ReadDelta{Format: "delta", View: protocol.ViewCompact}},
			}},
		},
		{
			name: "delta base token invalid",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Delta: &protocol.ReadDelta{Format: "delta", Base: "O1 bad", View: protocol.ViewCompact}},
			}},
		},
		{
			name: "delta view missing",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Delta: &protocol.ReadDelta{Format: "delta", Base: "O1"}},
			}},
		},
		{
			name: "delta set action invalid",
			result: &protocol.Result{Observation: &protocol.Observation{
				ID: "O3", Tree: &protocol.ReadTreeValue{Delta: &protocol.ReadDelta{
					Format: "delta", Base: "O1", View: protocol.ViewCompact,
					Updates: []*protocol.ReadNode{{Ref: "n2", Role: protocol.RoleButton, Bounds: protocol.HiddenBounds(), Actions: []protocol.Action{"hover"}}},
				}},
			}},
		},
		{
			name:   "inspection id missing",
			result: &protocol.Result{Inspection: &protocol.InspectionView{CapturedAt: "2026-11-10T03:00:00Z", Scope: "target"}},
		},
		{
			name:   "inspection captured at missing",
			result: &protocol.Result{Inspection: &protocol.InspectionView{ObservationID: "O2", Scope: "target"}},
		},
		{
			name:   "inspection captured at token invalid",
			result: &protocol.Result{Inspection: &protocol.InspectionView{ObservationID: "O2", CapturedAt: "2026-11-10 03:00", Scope: "target"}},
		},
		{
			name:   "inspection scope missing",
			result: &protocol.Result{Inspection: &protocol.InspectionView{ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z"}},
		},
		{
			name:   "inspection scope invalid",
			result: &protocol.Result{Inspection: &protocol.InspectionView{ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "node"}},
		},
		{
			name: "inspection tree missing",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
			}},
		},
		{
			name: "inspection tree scope missing",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
				Tree: &protocol.ReadTree{Format: "full", View: protocol.ViewDetailed, Root: testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())},
			}},
		},
		{
			name: "inspection tree not detailed",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
				Tree: &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: testNode("n1", protocol.RoleRoot, protocol.UnknownBounds())},
			}},
		},
		{
			name: "inspection tree carries envelope view",
			result: func() *protocol.Result {
				view := testInspectionTreeView()
				view.View = protocol.ViewDetailed
				return &protocol.Result{Inspection: view}
			}(),
		},
		{
			name: "inspection subtree view missing",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "ref",
				Matches: 1, Total: 1, Blocks: []protocol.InspectionBlock{testRefBlock(testNode("n5", protocol.RoleScroll, protocol.UnknownBounds()))},
			}},
		},
		{
			name: "inspection subtree root missing",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "ref",
				View: protocol.ViewDetailed,
			}},
		},
		{
			name: "inspection subtree hides geometry",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "ref",
				View:    protocol.ViewDetailed,
				Matches: 1, Total: 1, Blocks: []protocol.InspectionBlock{testRefBlock(testNode("n5", protocol.RoleScroll, protocol.HiddenBounds()))},
			}},
		},
		{
			name: "inspection tree scope delivers invalid geometry",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
				Tree: &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewDetailed,
					Root: testNode("n1", protocol.RoleRoot, protocol.ReadBounds{Kind: protocol.GeometryKind(9)})},
			}},
		},
		{
			name: "inspection subtree delivers invalid geometry",
			result: &protocol.Result{Inspection: &protocol.InspectionView{
				ObservationID: "O2", CapturedAt: "2026-11-10T03:00:00Z", Scope: "ref",
				View:    protocol.ViewDetailed,
				Matches: 1, Total: 1, Blocks: []protocol.InspectionBlock{testRefBlock(testNode("n5", protocol.RoleScroll, protocol.ReadBounds{Kind: protocol.GeometryKind(9)}))},
			}},
		},
		{
			name: "inspection query match delivers invalid geometry",
			result: func() *protocol.Result {
				view := testInspectionQueryView()
				view.Blocks[0].Root = testNode("n7", protocol.RoleButton, protocol.ReadBounds{Kind: protocol.GeometryKind(9)})
				return &protocol.Result{Inspection: view}
			}(),
		},
		{
			name: "inspection query match chain",
			result: func() *protocol.Result {
				view := testInspectionQueryView()
				view.Blocks[0].Root = &protocol.ReadNode{
					Chain:  []string{"n7", "n8"},
					Role:   protocol.RoleButton,
					Bounds: protocol.UnknownBounds(),
				}
				return &protocol.Result{Inspection: view}
			}(),
		},
		{
			name: "inspection subtree carries truncated label",
			result: func() *protocol.Result {
				view := testInspectionSubtreeView()
				view.Blocks[0].Root.Children[0].Truncated = true
				return &protocol.Result{Inspection: view}
			}(),
		},
		{
			name: "inspection query match carries truncated label",
			result: func() *protocol.Result {
				view := testInspectionQueryView()
				view.Blocks[0].Root.Truncated = true
				return &protocol.Result{Inspection: view}
			}(),
		},
		{
			name: "inspection tree scope carries truncated label",
			result: func() *protocol.Result {
				view := testInspectionTreeView()
				view.Tree.Root.Children[0].Children[0].Truncated = true
				return &protocol.Result{Inspection: view}
			}(),
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			requireNoTreeText(t, testCase.result)
		})
	}
}

func TestTreeTextRejectsMalformedRef(t *testing.T) {
	full := testFullTree()
	full.Root.Children[0].Ref = "n01"
	requireNoTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O3", Tree: &protocol.ReadTreeValue{Full: full},
	}})

	full = testFullTree()
	full.Root.Children[0].Ref = "bad ref"
	requireNoTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O3", Tree: &protocol.ReadTreeValue{Full: full},
	}})

	cases := []*protocol.ReadDelta{
		{Format: "delta", Base: "O3", View: protocol.ViewCompact, Updates: []*protocol.ReadNode{testNode("n0", protocol.RoleView, protocol.HiddenBounds())}},
		{Format: "delta", Base: "O3", View: protocol.ViewCompact, Children: map[string][]protocol.ReadChild{"n 1": {}}},
		{Format: "delta", Base: "O3", View: protocol.ViewCompact, Children: map[string][]protocol.ReadChild{"n1": {{Refs: []string{"n02"}}}}},
		{Format: "delta", Base: "O3", View: protocol.ViewCompact, Children: map[string][]protocol.ReadChild{"n1": {{Node: testNode("n02", protocol.RoleGroup, protocol.UnknownBounds())}}}},
		{Format: "delta", Base: "O3", View: protocol.ViewCompact, Children: map[string][]protocol.ReadChild{"n1": {{Rest: true, Except: []string{"n1\n2"}}}}},
	}
	for index, delta := range cases {
		t.Run("delta-"+strconv.Itoa(index), func(t *testing.T) {
			requireNoTreeText(t, &protocol.Result{Observation: &protocol.Observation{
				ID: "O4", Tree: &protocol.ReadTreeValue{Delta: delta},
			}})
		})
	}

	query := testInspectionQueryView()
	query.Blocks[0].Marks[0].Hit = []string{"n1", "n01"}
	requireNoTreeText(t, &protocol.Result{Inspection: query})

	query = testInspectionQueryView()
	query.Blocks[0].Root.Ref = "n1 2"
	requireNoTreeText(t, &protocol.Result{Inspection: query})
}

func TestTreeTextTrailer(t *testing.T) {
	cases := []struct {
		name    string
		result  *protocol.Result
		trailer string
	}{
		{"full", &protocol.Result{Observation: &protocol.Observation{
			ID: "O3", Tree: &protocol.ReadTreeValue{Full: testFullTree()},
		}}, "end tree\n"},
		{"delta", &protocol.Result{Observation: &protocol.Observation{
			ID: "O4", Tree: &protocol.ReadTreeValue{Delta: testDelta()},
		}}, "end tree\n"},
		{"inspect-tree", &protocol.Result{Inspection: testInspectionTreeView()}, "end inspect\n"},
		{"inspect-subtree", &protocol.Result{Inspection: testInspectionSubtreeView()}, "end inspect\n"},
		{"inspect-query", &protocol.Result{Inspection: testInspectionQueryView()}, "end inspect\n"},
	}
	for _, testCase := range cases {
		block := mustRenderTreeText(t, testCase.result)
		if !strings.HasSuffix(block, testCase.trailer) {
			t.Fatalf("%s does not end with %q:\n%s", testCase.name, testCase.trailer, block)
		}
		if strings.Count(block, testCase.trailer) != 1 {
			t.Fatalf("%s has a duplicated trailer:\n%s", testCase.name, block)
		}
		if strings.HasSuffix(block, "\n\n") {
			t.Fatalf("%s has a blank line after its trailer", testCase.name)
		}
	}
}

func TestTreeTextEmptyTree(t *testing.T) {
	root := testNode("n1", protocol.RoleRoot, testBounds(0, 0, 1080, 2400))
	const blockSeparator = "\n"
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O1", Tree: &protocol.ReadTreeValue{Full: &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewCompact, Root: root}},
	}})
	want := "tree v8 full\n" +
		blockSeparator +
		"n1 root 0,0,1080,2400\nend tree\n"
	if block != want {
		t.Fatalf("empty tree block = %q, want %q", block, want)
	}

	delta := &protocol.ReadDelta{Format: "delta", Base: "O1", View: protocol.ViewCompact}
	block = mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{
		ID: "O2", Tree: &protocol.ReadTreeValue{Delta: delta},
	}})
	want = "tree v8 delta base=O1\n" +
		blockSeparator + "end tree\n"
	if block != want {
		t.Fatalf("empty delta block = %q, want %q", block, want)
	}

	empty := &protocol.InspectionView{
		ObservationID: "O2", Revision: 4, CapturedAt: "2026-11-10T03:00:00Z", Scope: "tree",
		Tree: &protocol.ReadTree{Format: "full", Scope: protocol.Scope, View: protocol.ViewDetailed, Root: root},
	}
	block = mustRenderTreeText(t, &protocol.Result{Inspection: empty})
	want = "inspect v5 scope=tree observation=O2 revision=4 captured_at=2026-11-10T03:00:00Z " +
		"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n" +
		blockSeparator +
		"n1 root [0,0,1080,2400]\nend inspect\n"
	if block != want {
		t.Fatalf("empty inspection block = %q, want %q", block, want)
	}

	query := &protocol.InspectionView{
		ObservationID: "O2", Revision: 4, CapturedAt: "2026-11-10T03:00:00Z", Scope: "target",
		View:   protocol.ViewDetailed,
		Blocks: []protocol.InspectionBlock{},
	}
	block = mustRenderTreeText(t, &protocol.Result{Inspection: query})
	want = "inspect v5 scope=target observation=O2 revision=4 captured_at=2026-11-10T03:00:00Z " +
		"tree_scope=reported_visible_with_context view=detailed matches=0 total=0 truncated=false nodes=0 entries=0\n" +
		blockSeparator + "end inspect\n"
	if block != want {
		t.Fatalf("empty query block = %q, want %q", block, want)
	}
	parsed := parseInspectionText(t, block)
	if parsed.Blocks == nil || len(parsed.Blocks) != 0 || parsed.Matches != 0 || parsed.Total != 0 || parsed.Truncated {
		t.Fatalf("empty query presence changed: %#v", parsed)
	}
}

func TestTreeTextNoTree(t *testing.T) {
	cases := []*protocol.Result{
		nil,
		{},
		{Error: &protocol.Error{Code: "invalid_request", Message: "bad"}},
		{Observation: &protocol.Observation{Status: "failed"}},
		{Observation: &protocol.Observation{Status: "complete", ID: "O1"}},
		{Observation: &protocol.Observation{Status: "complete", ID: "O1", Tree: &protocol.ReadTreeValue{}}},
	}
	for index, result := range cases {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			requireNoTreeText(t, result)
		})
	}
}

func TestTextCarriesTreeBlock(t *testing.T) {
	observation := `{"status":"complete","id":"O1","origin":"P1","revision":1,` +
		`"captured_at":"2026-11-09T00:00:01Z","actionable_until":"2026-11-09T00:01:01Z",` +
		`"screen":` + testScreenJSON + `,"foreground":` + testForegroundJSON + `,"tree":` + testFullTreeJSON + `}`
	cases := []struct {
		name      string
		tool      string
		arguments string
		response  string
		header    string
		trailer   string
	}{
		{
			name: "start", tool: "start", arguments: `{}`,
			response: `{"operation_id":"P1","outcome":"executed","session":` + testActiveSessionJSON + `,"observation":` + observation + `}`,
			header:   "tree v8 full",
			trailer:  "end tree\n",
		},
		{
			name: "observe", tool: "observe", arguments: `{"reference":"O1"}`,
			response: `{"operation_id":"P2","observation":` + observation + `}`,
			header:   "tree v8 full",
			trailer:  "end tree\n",
		},
		{
			name: "observe-delta", tool: "observe", arguments: `{"reference":"O1"}`,
			response: `{"operation_id":"P2","observation":{"status":"complete","id":"O2","revision":2,"tree":` + testDeltaTreeJSON + `}}`,
			header:   "tree v8 delta base=O1",
			trailer:  "end tree\n",
		},
		{
			name: "act", tool: "act", arguments: `{"reference":"O1","operation":{"type":"key","key":"BACK"}}`,
			response: `{"operation_id":"P2","outcome":"executed","observation":` + observation + `}`,
			header:   "tree v8 full",
			trailer:  "end tree\n",
		},
		{
			name: "app-open", tool: "app", arguments: `{"kind":"open","reference":"O1","target":{"app":"com.example.probe"}}`,
			response: `{"operation_id":"P2","outcome":"executed","app":{"kind":"open",` +
				`"package":"com.example.probe","task_id":42,"display_id":12,"ownership":"owned",` +
				`"reused":false,"state_preserved":false},"observation":` + observation + `}`,
			header:  "tree v8 full",
			trailer: "end tree\n",
		},
		{
			name: "inspect", tool: "inspect", arguments: `{"reference":"O1"}`,
			response: `{"inspection":{"observation_id":"O1","origin":"P1","revision":1,` +
				`"captured_at":"2026-11-09T00:00:01Z","scope":"tree","tree":` + testDetailedTreeJSON + `}}`,
			header:  "inspect v5 scope=tree observation=O1 revision=1 captured_at=2026-11-09T00:00:01Z tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1",
			trailer: "end inspect\n",
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler(testCase.tool, func(writer http.ResponseWriter, request *http.Request, body string) {
				writeTestJSON(writer, 200, testCase.response)
			})
			adapter := &adapter{client: newTestDeviceClient(t, fake)}
			result := adapter.handle(context.Background(), testDefinitionByName(t, testCase.tool), []byte(testCase.arguments))
			if result.IsError {
				t.Fatalf("%s reported an error: %s", testCase.name, testTextContent(t, result))
			}
			text := testTextContent(t, result)
			if !strings.HasPrefix(text, "result v4 ok") || !strings.HasSuffix(text, "end result\n") {
				t.Fatalf("%s text is not a complete result envelope:\n%s", testCase.name, text)
			}
			if !strings.Contains(text, testCase.trailer) {
				t.Fatalf("%s text does not carry %q before end result:\n%s", testCase.name, testCase.trailer, text)
			}
			if strings.Contains(text, "omitted") {
				t.Fatalf("%s text contains omitted:\n%s", testCase.name, text)
			}
			if !strings.Contains(text, "\n"+testCase.header+"\n") && !strings.HasPrefix(text, testCase.header+"\n") {
				t.Fatalf("%s text lacks header %q:\n%s", testCase.name, testCase.header, text)
			}
			if strings.Count(text, "\n\ntree v8 ") != 1 && strings.Count(text, "\n\ninspect v5 ") != 1 {
				t.Fatalf("%s text does not carry exactly one tree block:\n%s", testCase.name, text)
			}
			structured := testStructuredJSON(t, result)
			switch {
			case testCase.tool == "inspect":
				requireTestContains(t, structured, `"scope":"tree"`)
			case strings.Contains(testCase.header, "tree v8 delta "):
				requireTestContains(t, structured, `"format":"delta"`)
			default:
				requireTestContains(t, structured, `"format":"full"`)
			}
		})
	}
}

func TestTreeTextParserVersionGate(t *testing.T) {
	for _, header := range []string{
		"tree v8 full",
		"inspect v5 scope=tree",
	} {
		if err := validateTreeTextHeaderVersion(header); err != nil {
			t.Errorf("current header rejected: %q: %v", header, err)
		}
	}
	for _, header := range []string{
		"tree v7 full nodes=1",
		"tree v6 full nodes=1",
		"tree v3 format=full",
		"tree v2 format=full",
		"inspect v4 scope=tree",
		"inspect v2 scope=tree",
		"shell v1 termination=exited",
	} {
		if err := validateTreeTextHeaderVersion(header); err == nil {
			t.Errorf("retired or foreign header accepted: %q", header)
		}
	}
	if refs, err := parseAnonymousChainShorthand(tokenizeTreeTextLine("[n10 n11]")); err != nil ||
		!reflect.DeepEqual(refs, []string{"n10", "n11"}) {
		t.Fatalf("valid shorthand rejected: refs=%v err=%v", refs, err)
	}
	for _, line := range []string{
		"[n10 n11] extra",
		"[n10 n11] view",
		"[n10]",
		"[n10 bad]",
	} {
		if _, err := parseAnonymousChainShorthand(tokenizeTreeTextLine(line)); err == nil {
			t.Errorf("invalid shorthand accepted: %q", line)
		}
	}
}

// ---------------------------------------------------------------- text parser

type parsedTreeTextBlock struct {
	header  string
	body    []string
	trailer string
}

// parseTreeTextBlock checks the framed block shape. Ordinary trees use v8;
// historical inspection material remains inspect v5.
func parseTreeTextBlock(t *testing.T, block string) parsedTreeTextBlock {
	t.Helper()
	parsed, err := parseTreeTextBlockValue(block)
	if err != nil {
		t.Fatalf("invalid tree text block: %v", err)
	}
	return parsed
}

func parseTreeTextBlockValue(block string) (parsedTreeTextBlock, error) {
	if block == "" || strings.ContainsRune(block, '\r') {
		return parsedTreeTextBlock{}, fmt.Errorf("block must be non-empty LF text")
	}
	if !strings.HasSuffix(block, "\n") || strings.HasSuffix(block, "\n\n") {
		return parsedTreeTextBlock{}, fmt.Errorf("block must end with exactly one newline")
	}
	lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	if len(lines) < 3 {
		return parsedTreeTextBlock{}, fmt.Errorf("block has %d lines", len(lines))
	}
	if lines[1] != "" {
		return parsedTreeTextBlock{}, fmt.Errorf("header is not followed by a blank line")
	}
	if err := validateTreeTextHeaderVersion(lines[0]); err != nil {
		return parsedTreeTextBlock{}, err
	}
	kind := strings.Join(strings.Split(lines[0], " ")[:2], " ")
	trailer := "end inspect"
	if kind == "tree v8" {
		trailer = "end tree"
	}
	if lines[len(lines)-1] != trailer {
		return parsedTreeTextBlock{}, fmt.Errorf("trailer %q, want %q", lines[len(lines)-1], trailer)
	}
	return parsedTreeTextBlock{
		header:  lines[0],
		body:    lines[2 : len(lines)-1],
		trailer: trailer,
	}, nil
}

func validateTreeTextHeaderVersion(header string) error {
	if header != strings.TrimSpace(header) || strings.ContainsAny(header, "\t\r\n") {
		return fmt.Errorf("header whitespace is not canonical: %q", header)
	}
	tokens := strings.Split(header, " ")
	for _, token := range tokens {
		if token == "" {
			return fmt.Errorf("header has a repeated space: %q", header)
		}
	}
	if len(tokens) < 2 {
		return fmt.Errorf("header has too few fields: %q", header)
	}
	kind := tokens[0] + " " + tokens[1]
	switch kind {
	case "tree v8":
		return nil
	case "inspect v5":
		return nil
	case "tree v1", "tree v2", "tree v3", "tree v4", "tree v5", "tree v6", "inspect v1", "inspect v2":
		return fmt.Errorf("retired block version %q", kind)
	default:
		return fmt.Errorf("unsupported block version %q", kind)
	}
}

func parseHeaderFields(t *testing.T, header string) (string, map[string]string) {
	t.Helper()
	if strings.HasPrefix(header, "tree v8 ") {
		tokens := strings.Split(header, " ")
		if len(tokens) < 3 {
			t.Fatalf("short tree v8 header: %q", header)
		}
		fields := map[string]string{}
		for _, token := range tokens[3:] {
			key, value, ok := strings.Cut(token, "=")
			if !ok || key == "" || value == "" || strings.Contains(value, "=") {
				t.Fatalf("malformed tree v8 field %q", token)
			}
			if _, exists := fields[key]; exists {
				t.Fatalf("duplicate tree v8 field %q", key)
			}
			fields[key] = value
		}
		return "tree v8", fields
	}
	kind, fields, _, err := parseHeaderFieldsValue(header)
	if err != nil {
		t.Fatal(err)
	}
	return kind, fields
}

// Only the unquoted query summaries use bracketed space-separated refs.
func queryFields(line string) []string {
	fields := []string{}
	for len(line) > 0 {
		part, rest, _ := strings.Cut(line, " ")
		if strings.Contains(part, "=[") && !strings.HasSuffix(part, "]") {
			if end := strings.IndexByte(line, ']'); end >= 0 {
				part = line[:end+1]
				rest = strings.TrimPrefix(line[end+1:], " ")
			}
		}
		fields = append(fields, part)
		line = rest
	}
	return fields
}

func parseQueryRefs(value string) ([]string, error) {
	if len(value) < 2 || value[0] != '[' || value[len(value)-1] != ']' {
		return nil, fmt.Errorf("invalid ref list %q", value)
	}
	if value == "[]" {
		return []string{}, nil
	}
	refs := strings.Split(value[1:len(value)-1], " ")
	for _, ref := range refs {
		if !protocol.ValidPublicRef(ref) {
			return nil, fmt.Errorf("invalid ref %q", ref)
		}
	}
	return refs, nil
}

func parseHeaderFieldsValue(header string) (string, map[string]string, []string, error) {
	if header != strings.TrimSpace(header) || strings.ContainsAny(header, "\t\r\n") {
		return "", nil, nil, fmt.Errorf("header whitespace is not canonical: %q", header)
	}
	tokens := queryFields(header)
	if len(tokens) < 2 {
		return "", nil, nil, fmt.Errorf("header has too few fields: %q", header)
	}
	fields := make(map[string]string, len(tokens)-2)
	order := make([]string, 0, len(tokens)-2)
	for _, token := range tokens[2:] {
		if token == "" {
			return "", nil, nil, fmt.Errorf("header has a repeated space: %q", header)
		}
		key, value, ok := strings.Cut(token, "=")
		if !ok || key == "" || value == "" || strings.Contains(value, "=") {
			return "", nil, nil, fmt.Errorf("header field %q is malformed", token)
		}
		if _, exists := fields[key]; exists {
			return "", nil, nil, fmt.Errorf("duplicate header field %q", key)
		}
		fields[key] = value
		order = append(order, key)
	}
	return tokens[0] + " " + tokens[1], fields, order, nil
}

func headerInt(t *testing.T, header, name string) int {
	t.Helper()
	_, fields := parseHeaderFields(t, header)
	value, ok := fields[name]
	if !ok {
		t.Fatalf("header %q has no %q field", header, name)
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		t.Fatalf("header field %s=%q is not an integer", name, value)
	}
	return parsed
}

func parseFullTreeText(t *testing.T, block string) *protocol.ReadTree {
	t.Helper()
	tree, err := parseFullTreeTextValue(block, "")
	if err != nil {
		t.Fatalf("invalid full tree: %v", err)
	}
	return tree
}

func parseDeltaText(t *testing.T, block string) *protocol.ReadDelta {
	t.Helper()
	delta, err := parseDeltaTextValue(block, "")
	if err != nil {
		t.Fatalf("invalid delta tree: %v", err)
	}
	return delta
}

func parseFullTreeTextValue(block, currentO string) (*protocol.ReadTree, error) {
	parsed, err := parseTreeTextBlockValue(block)
	if err != nil {
		return nil, err
	}
	if parsed.header != "tree v8 full" {
		return nil, fmt.Errorf("invalid full header")
	}
	if currentO != "" && !validTreeTextObservationID(currentO) {
		return nil, fmt.Errorf("tree has no readable current observation id")
	}
	root, _, err := parseV8Subtree(parsed.body, true)
	if err != nil {
		return nil, err
	}
	return &protocol.ReadTree{
		Format: "full",
		Scope:  protocol.Scope,
		View:   protocol.ViewCompact,
		Root:   root,
	}, nil
}

func parseDeltaTextValue(block, currentO string) (*protocol.ReadDelta, error) {
	parsed, err := parseTreeTextBlockValue(block)
	if err != nil {
		return nil, err
	}
	base, ok := strings.CutPrefix(parsed.header, "tree v8 delta base=")
	if !ok || !validTreeTextObservationID(base) || (currentO != "" && !validTreeTextObservationID(currentO)) {
		return nil, fmt.Errorf("invalid delta header")
	}
	d := &protocol.ReadDelta{Format: "delta", Base: base, View: protocol.ViewCompact}
	lines := parsed.body
	var previous string
	for len(lines) > 0 {
		header := lines[0]
		lines = lines[1:]
		end := 0
		for end < len(lines) && lines[end] != "" {
			end++
		}
		rows := lines[:end]
		lines = lines[end:]
		if len(lines) > 0 {
			lines = lines[1:]
			if len(lines) == 0 {
				return nil, fmt.Errorf("trailing blank line")
			}
		}
		if header == "updates" {
			if len(rows) == 0 || d.Children != nil || d.Updates != nil {
				return nil, fmt.Errorf("misplaced updates")
			}
			for _, line := range rows {
				if !strings.HasPrefix(line, " ") || strings.HasPrefix(line, "  ") {
					return nil, fmt.Errorf("invalid update indent")
				}
				node, err := parseV8NodeContent(line[1:], nil)
				if err != nil {
					return nil, err
				}
				d.Updates = append(d.Updates, node)
			}
			continue
		}
		parent, ok := strings.CutPrefix(header, "children ")
		parent, empty := strings.CutSuffix(parent, " []")
		if !ok || !protocol.ValidPublicRef(parent) || empty != (len(rows) == 0) || previous != "" && !protocol.LessPublicRef(previous, parent) {
			return nil, fmt.Errorf("invalid parent block")
		}
		previous = parent
		if d.Children == nil {
			d.Children = map[string][]protocol.ReadChild{}
		}
		list := []protocol.ReadChild{}
		if !empty {
			list, err = parseDeltaRows(&rows, 1, nil)
			if err != nil || len(rows) != 0 {
				return nil, fmt.Errorf("invalid list: %v", err)
			}
		}
		d.Children[parent] = list
	}
	return d, d.Validate()
}

// Parse each definition with its own ancestry, independent of the encoder.
func parseDeltaRows(rows *[]string, depth int, ancestors []v8Ancestor) ([]protocol.ReadChild, error) {
	var list []protocol.ReadChild
	for len(*rows) > 0 {
		line := (*rows)[0]
		content := strings.TrimLeft(line, " ")
		indent := len(line) - len(content)
		if indent < depth {
			break
		}
		if indent != depth {
			return nil, fmt.Errorf("skipped indentation")
		}
		*rows = (*rows)[1:]
		var item protocol.ReadChild
		switch {
		case strings.HasPrefix(content, "refs "):
			item.Refs = strings.Split(content[5:], " ")
		case content == "rest":
			item.Rest = true
		case strings.HasPrefix(content, "rest - "):
			item.Rest = true
			item.Except = strings.Split(content[7:], " ")
		default:
			node, err := parseV8NodeContent(content, ancestors)
			if err != nil {
				return nil, err
			}
			item.Node = node
			item.Children, err = parseDeltaRows(rows, depth+1, append(ancestors, v8Ancestor{depth: depth, bounds: node.Bounds}))
			if err != nil {
				return nil, err
			}
		}
		list = append(list, item)
	}
	return list, nil
}

func validTreeTextObservationID(id string) bool {
	return len(id) > 1 && len(id) <= protocol.MaxReferenceLen &&
		id[0] == 'O' && resultToken(id)
}

func parseCanonicalNatural(raw string) (int, error) {
	if raw == "0" {
		return 0, nil
	}
	return parseCanonicalPositive(raw)
}

func parseCanonicalPositive(raw string) (int, error) {
	if raw == "" || raw[0] < '1' || raw[0] > '9' {
		return 0, fmt.Errorf("%q is not a canonical positive integer", raw)
	}
	for index := 1; index < len(raw); index++ {
		if raw[index] < '0' || raw[index] > '9' {
			return 0, fmt.Errorf("%q is not a canonical positive integer", raw)
		}
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%q overflows an integer", raw)
	}
	return value, nil
}

func parseCanonicalUint64(raw string) (uint64, error) {
	if raw == "" || raw[0] < '1' || raw[0] > '9' {
		return 0, fmt.Errorf("%q is not a canonical positive uint64", raw)
	}
	for index := 1; index < len(raw); index++ {
		if raw[index] < '0' || raw[index] > '9' {
			return 0, fmt.Errorf("%q is not a canonical positive uint64", raw)
		}
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q overflows uint64", raw)
	}
	return value, nil
}

type v8Ancestor struct {
	depth  int
	bounds protocol.ReadBounds
}

func parseV8Subtree(lines []string, requireRoot bool) (*protocol.ReadNode, int, error) {
	if len(lines) == 0 {
		return nil, 0, fmt.Errorf("definition has no root")
	}
	type pendingNode struct {
		depth int
		node  *protocol.ReadNode
	}
	var root *protocol.ReadNode
	stack := []pendingNode{}
	ancestors := []v8Ancestor{}
	seen := map[string]bool{}
	logicalNodes := 0
	previousDepth := -1
	for index, line := range lines {
		if line == "" || strings.ContainsRune(line, '\r') || strings.ContainsRune(line, '\t') {
			return nil, 0, fmt.Errorf("definition line %d is empty or contains forbidden whitespace", index+1)
		}
		depth := 0
		for depth < len(line) && line[depth] == ' ' {
			depth++
		}
		if depth == len(line) {
			return nil, 0, fmt.Errorf("definition line %d has indentation only", index+1)
		}
		if index == 0 && depth != 0 {
			return nil, 0, fmt.Errorf("definition root must have zero indentation")
		}
		if index > 0 && depth > previousDepth+1 {
			return nil, 0, fmt.Errorf("definition indentation skips a level at line %d", index+1)
		}
		for len(stack) > 0 && stack[len(stack)-1].depth >= depth {
			stack = stack[:len(stack)-1]
		}
		for len(ancestors) > 0 && ancestors[len(ancestors)-1].depth >= depth {
			ancestors = ancestors[:len(ancestors)-1]
		}
		node, err := parseV8NodeContent(line[depth:], ancestors)
		if err != nil {
			return nil, 0, fmt.Errorf("definition line %d: %w", index+1, err)
		}
		if depth == 0 {
			if root != nil {
				return nil, 0, fmt.Errorf("definition has more than one root")
			}
			if requireRoot && (node.IsChain() || node.Role != protocol.RoleRoot) {
				return nil, 0, fmt.Errorf("full tree root must be an ordinary root node")
			}
			root = node
		} else {
			if len(stack) == 0 || stack[len(stack)-1].depth != depth-1 {
				return nil, 0, fmt.Errorf("definition line %d has no direct parent", index+1)
			}
			parent := stack[len(stack)-1].node
			parent.Children = append(parent.Children, node)
		}
		refs := node.Refs()
		for _, ref := range refs {
			if seen[ref] {
				return nil, 0, fmt.Errorf("duplicate logical ref %q within one definition", ref)
			}
			seen[ref] = true
		}
		logicalNodes += len(refs)
		stack = append(stack, pendingNode{depth: depth, node: node})
		ancestors = append(ancestors, v8Ancestor{depth: depth, bounds: node.Bounds})
		previousDepth = depth
	}
	return root, logicalNodes, nil
}

func parseV8NodeContent(content string, ancestors []v8Ancestor) (*protocol.ReadNode, error) {
	tokens, err := tokenizeTreeTextLineStrict(content)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("node line has no columns")
	}
	node := &protocol.ReadNode{
		Label: []string{}, Actions: []protocol.Action{}, Children: nil,
		Enabled: testBoolPtr(true), Focused: testBoolPtr(false),
		Selected: testBoolPtr(false), Protected: testBoolPtr(false),
		Checked: testBoolPtr(false), Bounds: protocol.HiddenBounds(),
	}
	index := 0
	shorthand := false
	switch {
	case tokens[0] == "chain":
		refs, next, err := parseChainRefsValue(tokens, 1)
		if err != nil {
			return nil, err
		}
		if len(refs) < 2 {
			return nil, fmt.Errorf("chain definition has fewer than two refs")
		}
		if next >= len(tokens) || !protocol.Role(tokens[next]).Valid() {
			return nil, fmt.Errorf("chain definition has no valid role")
		}
		node.Chain = refs
		node.Role = protocol.Role(tokens[next])
		index = next + 1
	case strings.HasPrefix(tokens[0], "["):
		refs, err := parseAnonymousChainShorthand(tokens)
		if err != nil {
			return nil, err
		}
		node.Chain = refs
		node.Role = protocol.RoleView
		shorthand = true
		index = len(tokens)
	default:
		if !protocol.ValidPublicRef(tokens[0]) {
			return nil, fmt.Errorf("invalid public ref %q", tokens[0])
		}
		node.Ref = tokens[0]
		index = 1
	}
	if shorthand {
		return node, nil
	}
	if len(node.Chain) == 0 {
		if index < len(tokens) && protocol.Role(tokens[index]).Valid() {
			node.Role = protocol.Role(tokens[index])
			index++
		} else if index < len(tokens) && strings.HasPrefix(tokens[index], `"`) {
			node.Role = protocol.RoleText
		} else {
			node.Role = protocol.RoleView
		}
	}
	if !node.Role.Valid() {
		return nil, fmt.Errorf("invalid role %q", node.Role)
	}
	geometry := ""
	if index < len(tokens) && isV8GeometryToken(tokens[index]) {
		geometry = tokens[index]
		index++
	}
	if geometry == "@" {
		if node.IsChain() {
			return nil, fmt.Errorf("chain definitions must spell an explicit geometry column")
		}
		var resolved bool
		for ancestorIndex := len(ancestors) - 1; ancestorIndex >= 0; ancestorIndex-- {
			bounds := ancestors[ancestorIndex].bounds
			if bounds.Kind != protocol.GeometryKnown {
				continue
			}
			node.Bounds = bounds
			resolved = true
			break
		}
		if !resolved {
			return nil, fmt.Errorf("@ has no delivered strict ancestor")
		}
	} else {
		switch geometry {
		case "":
			node.Bounds = protocol.HiddenBounds()
		case "-":
			node.Bounds = protocol.UnknownBounds()
		default:
			rect, err := parseBoundsValue(geometry)
			if err != nil {
				return nil, err
			}
			node.Bounds = protocol.KnownBounds(rect)
		}
	}
	container := node.Role == protocol.RoleRoot || node.Role == protocol.RoleScroll
	if node.Bounds.Kind != protocol.GeometryUnknown && container != (node.Bounds.Kind == protocol.GeometryKnown) {
		return nil, fmt.Errorf("invalid geometry for compact role %q", node.Role)
	}
	if err := parseNodeTailFields(node, tokens[index:], !node.IsChain(), !node.IsChain()); err != nil {
		return nil, err
	}
	return node, nil
}

func isV8GeometryToken(token string) bool {
	if token == "-" || token == "@" {
		return true
	}
	_, err := parseBoundsValue(token)
	return err == nil
}

func parseBoundsValue(token string) (protocol.Bounds, error) {
	parts := strings.Split(token, ",")
	if len(parts) != 4 {
		return protocol.Bounds{}, fmt.Errorf("geometry %q does not have four coordinates", token)
	}
	values := [4]int{}
	for index, part := range parts {
		value, err := parseCanonicalSignedInt(part)
		if err != nil {
			return protocol.Bounds{}, fmt.Errorf("geometry coordinate %q: %w", part, err)
		}
		values[index] = value
	}
	if values[2] < values[0] || values[3] < values[1] {
		return protocol.Bounds{}, fmt.Errorf("geometry %q has reversed edges", token)
	}
	return protocol.Bounds{Left: values[0], Top: values[1], Right: values[2], Bottom: values[3]}, nil
}

func parseCanonicalSignedInt(raw string) (int, error) {
	if raw == "0" {
		return 0, nil
	}
	if strings.HasPrefix(raw, "-") {
		if len(raw) == 2 && raw[1] >= '1' && raw[1] <= '9' {
			return -int(raw[1] - '0'), nil
		}
		if len(raw) <= 2 || raw[1] < '1' || raw[1] > '9' {
			return 0, fmt.Errorf("%q is not a canonical integer", raw)
		}
		for index := 2; index < len(raw); index++ {
			if raw[index] < '0' || raw[index] > '9' {
				return 0, fmt.Errorf("%q is not a canonical integer", raw)
			}
		}
	} else {
		if raw[0] < '1' || raw[0] > '9' {
			return 0, fmt.Errorf("%q is not a canonical integer", raw)
		}
		for index := 1; index < len(raw); index++ {
			if raw[index] < '0' || raw[index] > '9' {
				return 0, fmt.Errorf("%q is not a canonical integer", raw)
			}
		}
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%q overflows an integer", raw)
	}
	return value, nil
}

func parseNodeTailFields(
	node *protocol.ReadNode,
	tokens []string,
	restoreDefaults bool,
	allowNegation bool,
) error {
	seen := map[string]bool{}
	explicitActions := []protocol.Action{}
	negated := protocol.Action("")
	lastRank := -1
	sawNegation := false
	for _, token := range tokens {
		rank := -1
		switch {
		case strings.HasPrefix(token, `"`):
			value, err := decodeJSONStringToken(token)
			if err != nil {
				return fmt.Errorf("label: %w", err)
			}
			rank = 0
			node.Label = append(node.Label, value)
		case strings.HasPrefix(token, "value="):
			rank = 1
			value, err := decodeNullableJSONString(strings.TrimPrefix(token, "value="))
			if err != nil || value == nil {
				return fmt.Errorf("value must be a JSON string")
			}
			node.Value = value
		case strings.HasPrefix(token, "hint="):
			rank = 2
			value, err := decodeNullableJSONString(strings.TrimPrefix(token, "hint="))
			if err != nil || value == nil {
				return fmt.Errorf("hint must be a JSON string")
			}
			node.Hint = value
		case allowNegation && strings.HasPrefix(token, "!"):
			rank = 3
			if sawNegation {
				return fmt.Errorf("duplicate action negation %q", token)
			}
			action := protocol.Action(strings.TrimPrefix(token, "!"))
			if !action.Valid() {
				return fmt.Errorf("invalid action negation %q", token)
			}
			negated = action
			sawNegation = true
		case protocol.Action(token).Valid():
			rank = 3
			if sawNegation {
				return fmt.Errorf("explicit action %q follows a negation", token)
			}
			explicitActions = append(explicitActions, protocol.Action(token))
		case strings.HasPrefix(token, "tap_confidence="):
			rank = 4
			c := protocol.TapConfidence(strings.TrimPrefix(token, "tap_confidence="))
			if c != protocol.TapDeclared && c != protocol.TapInferred {
				return fmt.Errorf("invalid confidence")
			}
			node.TapConfidence = c
		case strings.HasPrefix(token, "enabled="):
			rank = 5
			value, err := decodeTriBool(strings.TrimPrefix(token, "enabled="))
			if err != nil {
				return fmt.Errorf("enabled: %w", err)
			}
			node.Enabled = value
		case strings.HasPrefix(token, "focused="):
			rank = 6
			value, err := decodeTriBool(strings.TrimPrefix(token, "focused="))
			if err != nil {
				return fmt.Errorf("focused: %w", err)
			}
			node.Focused = value
		case strings.HasPrefix(token, "selected="):
			rank = 7
			value, err := decodeTriBool(strings.TrimPrefix(token, "selected="))
			if err != nil {
				return fmt.Errorf("selected: %w", err)
			}
			node.Selected = value
		case strings.HasPrefix(token, "protected="):
			rank = 8
			value, err := decodeTriBool(strings.TrimPrefix(token, "protected="))
			if err != nil {
				return fmt.Errorf("protected: %w", err)
			}
			node.Protected = value
		case strings.HasPrefix(token, "checked="):
			rank = 9
			value, err := decodeTriBool(strings.TrimPrefix(token, "checked="))
			if err != nil {
				return fmt.Errorf("checked: %w", err)
			}
			node.Checked = value
		case strings.HasPrefix(token, "axis="):
			rank = 10
			axis := protocol.Axis(strings.TrimPrefix(token, "axis="))
			if !axis.Valid() {
				return fmt.Errorf("invalid axis %q", axis)
			}
			node.Axis = axis
		case strings.HasPrefix(token, "resource="):
			rank = 11
			value, err := decodeNullableJSONString(strings.TrimPrefix(token, "resource="))
			if err != nil || value == nil {
				return fmt.Errorf("resource must be a JSON string")
			}
			node.Resource = value
		case token == "truncated=true":
			// truncated is a compact-only delivery fact of actionable labels:
			// the true fact is the only legal spelling, between resource and
			// context.
			rank = 12
			node.Truncated = true
		case strings.HasPrefix(token, "truncated="):
			return fmt.Errorf("truncated must be spelled truncated=true or omitted")
		case token == "context":
			rank = 13
			node.Context = true
		default:
			return fmt.Errorf("unexpected node token %q", token)
		}
		key := token
		if at := strings.IndexByte(key, '='); at >= 0 {
			key = key[:at]
		}
		if rank != 0 && rank != 3 {
			if seen[key] {
				return fmt.Errorf("duplicate node field %q", key)
			}
			seen[key] = true
		}
		if rank < lastRank {
			return fmt.Errorf("node fields are out of order at %q", token)
		}
		lastRank = rank
	}
	if !restoreDefaults {
		node.Actions = explicitActions
		return validateTestGrade(node)
	}
	actions, err := restoreV8DefaultActions(node.Role, explicitActions, negated)
	if err != nil {
		return err
	}
	node.Actions = actions
	return validateTestGrade(node)
}

func validateTestGrade(n *protocol.ReadNode) error {
	if !protocol.ValidTapConfidence(n.Actions, n.TapConfidence, n.Context || n.Role == protocol.RoleRoot || n.IsChain()) {
		return fmt.Errorf("grade without tap")
	}
	return nil
}

func restoreV8DefaultActions(role protocol.Role, explicit []protocol.Action, negated protocol.Action) ([]protocol.Action, error) {
	defaultAction := protocol.Action("")
	switch role {
	case protocol.RoleButton:
		defaultAction = protocol.ActionTap
	case protocol.RoleInput:
		defaultAction = protocol.ActionText
	case protocol.RoleScroll:
		defaultAction = protocol.ActionSwipe
	}
	hasDefault := false
	for _, action := range explicit {
		if !action.Valid() {
			return nil, fmt.Errorf("invalid explicit action %q", action)
		}
		if action == defaultAction {
			hasDefault = true
		}
	}
	if negated != "" {
		if defaultAction == "" || negated != defaultAction {
			return nil, fmt.Errorf("action negation %q does not apply to role %q", negated, role)
		}
		for _, action := range explicit {
			if action == negated {
				return nil, fmt.Errorf("action %q is both explicit and negated", negated)
			}
		}
		return explicit, nil
	}
	if defaultAction == "" || hasDefault {
		return explicit, nil
	}
	lastRank := -1
	for _, action := range explicit {
		rank := actionSourceRank(action)
		if rank <= lastRank {
			return nil, fmt.Errorf("actions cannot restore default %q in source order", defaultAction)
		}
		lastRank = rank
	}
	insertAt := len(explicit)
	defaultRank := actionSourceRank(defaultAction)
	for index, action := range explicit {
		if actionSourceRank(action) > defaultRank {
			insertAt = index
			break
		}
	}
	restored := make([]protocol.Action, 0, len(explicit)+1)
	restored = append(restored, explicit[:insertAt]...)
	restored = append(restored, defaultAction)
	restored = append(restored, explicit[insertAt:]...)
	return restored, nil
}

func actionSourceRank(action protocol.Action) int {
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
		return 4
	}
}

func decodeTriBool(raw string) (*bool, error) {
	switch raw {
	case "true":
		return testBoolPtr(true), nil
	case "false":
		return testBoolPtr(false), nil
	case "null":
		return nil, nil
	default:
		return nil, fmt.Errorf("%q is not true, false or null", raw)
	}
}

func decodeJSONStringToken(token string) (string, error) {
	if !strings.HasPrefix(token, `"`) {
		return "", fmt.Errorf("%q is not a JSON string", token)
	}
	var value string
	decoder := json.NewDecoder(strings.NewReader(token))
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	if decoder.More() {
		return "", fmt.Errorf("%q has trailing JSON", token)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return "", fmt.Errorf("%q has a second JSON value", token)
	}
	return value, nil
}

func decodeNullableJSONString(raw string) (*string, error) {
	if raw == "null" {
		return nil, nil
	}
	value, err := decodeJSONStringToken(raw)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func tokenizeTreeTextLineStrict(line string) ([]string, error) {
	if line == "" {
		return nil, fmt.Errorf("line is empty")
	}
	tokens := []string{}
	var current strings.Builder
	inQuote := false
	escaped := false
	previousSpace := false
	for index := 0; index < len(line); index++ {
		character := line[index]
		if character < 0x20 {
			return nil, fmt.Errorf("line contains a control character")
		}
		if escaped {
			current.WriteByte(character)
			escaped = false
			previousSpace = false
			continue
		}
		if inQuote {
			current.WriteByte(character)
			if character == '\\' {
				escaped = true
			} else if character == '"' {
				inQuote = false
			}
			previousSpace = false
			continue
		}
		switch character {
		case '"':
			inQuote = true
			current.WriteByte(character)
			previousSpace = false
		case ' ':
			if previousSpace {
				return nil, fmt.Errorf("line contains repeated spaces")
			}
			if current.Len() == 0 {
				return nil, fmt.Errorf("line has leading or trailing whitespace")
			}
			tokens = append(tokens, current.String())
			current.Reset()
			previousSpace = true
		case '\\':
			return nil, fmt.Errorf("backslash is only valid inside a JSON string")
		default:
			current.WriteByte(character)
			previousSpace = false
		}
	}
	if inQuote || escaped {
		return nil, fmt.Errorf("unterminated JSON string")
	}
	if previousSpace {
		return nil, fmt.Errorf("line has trailing whitespace")
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	for _, token := range tokens {
		if strings.HasPrefix(token, `"`) || strings.Contains(token, `="`) {
			value := token
			if at := strings.IndexByte(token, '='); at >= 0 {
				value = token[at+1:]
			}
			if strings.HasPrefix(value, `"`) {
				if _, err := decodeJSONStringToken(value); err != nil {
					return nil, err
				}
			}
		}
	}
	return tokens, nil
}

func parseInspectionText(t *testing.T, block string) *protocol.InspectionView {
	t.Helper()
	view, err := parseInspectionTextValue(block)
	if err != nil {
		t.Fatalf("invalid inspect block: %v", err)
	}
	return view
}

func parseInspectionTextValue(block string) (*protocol.InspectionView, error) {
	parsed, err := parseTreeTextBlockValue(block)
	if err != nil {
		return nil, err
	}
	kind, fields, order, err := parseHeaderFieldsValue(parsed.header)
	if err != nil {
		return nil, err
	}
	if kind != "inspect v5" {
		return nil, fmt.Errorf("inspection uses %q, want inspect v5", kind)
	}
	revision, err := strconv.Atoi(fields["revision"])
	if err != nil || strconv.Itoa(revision) != fields["revision"] {
		return nil, fmt.Errorf("revision %q is not a canonical integer", fields["revision"])
	}
	view := &protocol.InspectionView{
		ObservationID: fields["observation"],
		Revision:      revision,
		CapturedAt:    fields["captured_at"],
		Scope:         fields["scope"],
	}
	baseOrder := []string{"scope", "observation", "revision", "captured_at", "tree_scope", "view"}
	switch view.Scope {
	case "tree":
		if !reflect.DeepEqual(order, append(baseOrder, "nodes", "entries")) {
			return nil, fmt.Errorf("inspect tree header fields are invalid")
		}
		view.Tree = &protocol.ReadTree{
			Format: "full",
			Scope:  fields["tree_scope"],
			View:   fields["view"],
		}
		if fields["tree_scope"] != protocol.Scope || fields["view"] != protocol.ViewDetailed {
			return nil, fmt.Errorf("inspect tree metadata is invalid")
		}
		root, nodes, err := parseInspectV5Subtree(parsed.body, true)
		if err != nil {
			return nil, err
		}
		view.Tree.Root = root
		if err := validateInspectV5Counts(fields, nodes, len(parsed.body)); err != nil {
			return nil, err
		}
	case "ref", "target":
		view.View = fields["view"]
		if view.View != protocol.ViewDetailed || fields["tree_scope"] != protocol.Scope {
			return nil, fmt.Errorf("inspect block view is invalid")
		}
		wantOrder := append(baseOrder, "matches", "total")
		for _, key := range []string{"matches", "total", "target_total", "unknown_total"} {
			v, ok := fields[key]
			if !ok {
				continue
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || strconv.Itoa(n) != v {
				return nil, fmt.Errorf("invalid inspect %s", key)
			}
			switch key {
			case "matches":
				view.Matches = n
			case "total":
				view.Total = n
			case "target_total":
				view.TargetTotal = &n
				wantOrder = append(wantOrder, key)
			case "unknown_total":
				view.UnknownTotal = &n
				view.Unknown, err = parseQueryRefs(fields["unknown"])
				if err != nil {
					return nil, err
				}
				wantOrder = append(wantOrder, "unknown", key)
			}
		}
		if !reflect.DeepEqual(order, append(wantOrder, "truncated", "nodes", "entries")) {
			return nil, fmt.Errorf("inspect block header fields are invalid")
		}
		if fields["truncated"] != "true" && fields["truncated"] != "false" {
			return nil, fmt.Errorf("invalid inspect truncation")
		}
		view.Truncated = fields["truncated"] == "true"
		blocks, nodes, err := parseInspectV5Blocks(parsed.body)
		if err != nil {
			return nil, err
		}
		view.Blocks = blocks
		if err := validateInspectV5Counts(fields, nodes, nodes); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unexpected inspect scope %q", view.Scope)
	}
	return view, view.Validate()
}

func validateInspectV5Counts(fields map[string]string, nodes, entries int) error {
	if fields["nodes"] != strconv.Itoa(nodes) || fields["entries"] != strconv.Itoa(entries) {
		return fmt.Errorf("inspect counts nodes=%s entries=%s, want %d and %d",
			fields["nodes"], fields["entries"], nodes, entries)
	}
	return nil
}

func parseInspectV5Subtree(lines []string, allowChains bool) (*protocol.ReadNode, int, error) {
	if len(lines) == 0 {
		return nil, 0, fmt.Errorf("inspect subtree has no root")
	}
	type pendingNode struct {
		depth int
		node  *protocol.ReadNode
	}
	var root *protocol.ReadNode
	stack := []pendingNode{}
	refs := map[string]bool{}
	previousDepth := -1
	for index, line := range lines {
		if line == "" || strings.ContainsAny(line, "\r\t") {
			return nil, 0, fmt.Errorf("inspect line %d is empty or has forbidden whitespace", index+1)
		}
		spaces := 0
		for spaces < len(line) && line[spaces] == ' ' {
			spaces++
		}
		if spaces%2 != 0 {
			return nil, 0, fmt.Errorf("inspect line %d has odd indentation", index+1)
		}
		depth := spaces / 2
		if index == 0 && depth != 0 {
			return nil, 0, fmt.Errorf("inspect root is indented")
		}
		if index > 0 && depth > previousDepth+1 {
			return nil, 0, fmt.Errorf("inspect indentation skips a level")
		}
		for len(stack) > 0 && stack[len(stack)-1].depth >= depth {
			stack = stack[:len(stack)-1]
		}
		node, err := parseInspectV5NodeContent(line[spaces:])
		if err != nil {
			return nil, 0, fmt.Errorf("inspect line %d: %w", index+1, err)
		}
		if node.IsChain() && !allowChains {
			return nil, 0, fmt.Errorf("inspect v5 does not use chain definitions")
		}
		for _, ref := range node.Refs() {
			if refs[ref] {
				return nil, 0, fmt.Errorf("duplicate inspect ref %q", ref)
			}
			refs[ref] = true
		}
		if depth == 0 {
			if root != nil {
				return nil, 0, fmt.Errorf("inspect subtree has multiple roots")
			}
			root = node
		} else {
			if len(stack) == 0 || stack[len(stack)-1].depth != depth-1 {
				return nil, 0, fmt.Errorf("inspect node has no direct parent")
			}
			parent := stack[len(stack)-1].node
			parent.Children = append(parent.Children, node)
		}
		stack = append(stack, pendingNode{depth: depth, node: node})
		previousDepth = depth
	}
	return root, len(refs), nil
}

func parseInspectV5NodeContent(content string) (*protocol.ReadNode, error) {
	tokens, err := tokenizeTreeTextLineStrict(content)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("inspect node has no columns")
	}
	node := &protocol.ReadNode{
		Label: []string{}, Actions: []protocol.Action{}, Children: nil,
		Bounds: protocol.HiddenBounds(), Enabled: testBoolPtr(true),
		Focused: testBoolPtr(false), Selected: testBoolPtr(false),
		Protected: testBoolPtr(false), Checked: testBoolPtr(false),
	}
	index := 0
	switch {
	case tokens[0] == "chain":
		refs, next, err := parseChainRefsValue(tokens, 1)
		if err != nil {
			return nil, err
		}
		if next >= len(tokens) || !protocol.Role(tokens[next]).Valid() {
			return nil, fmt.Errorf("inspect chain has no valid role")
		}
		node.Chain = refs
		node.Role = protocol.Role(tokens[next])
		index = next + 1
	default:
		if len(tokens) < 2 || !protocol.ValidPublicRef(tokens[0]) || !protocol.Role(tokens[1]).Valid() {
			return nil, fmt.Errorf("inspect node requires ref and role")
		}
		node.Ref = tokens[0]
		node.Role = protocol.Role(tokens[1])
		index = 2
	}
	if index < len(tokens) && (tokens[index] == "-" || strings.HasPrefix(tokens[index], "[")) {
		if tokens[index] == "-" {
			node.Bounds = protocol.UnknownBounds()
		} else {
			token := tokens[index]
			if !strings.HasPrefix(token, "[") || !strings.HasSuffix(token, "]") {
				return nil, fmt.Errorf("inspect geometry is not bracketed")
			}
			bounds, err := parseBoundsValue(strings.TrimSuffix(strings.TrimPrefix(token, "["), "]"))
			if err != nil {
				return nil, err
			}
			node.Bounds = protocol.KnownBounds(bounds)
		}
		index++
	}
	if err := parseNodeTailFields(node, tokens[index:], false, false); err != nil {
		return nil, err
	}
	// inspect v5 is always the detailed view: it keeps the complete label text,
	// so a truncated label has no detailed spelling.
	if node.Truncated {
		return nil, fmt.Errorf("inspect v5 detailed view must not deliver truncated labels")
	}
	return node, nil
}

func parseInspectMark(fields []string) (protocol.InspectionMark, error) {
	if len(fields) < 4 || fields[2] != "hit" {
		return protocol.InspectionMark{}, fmt.Errorf("invalid mark %v", fields)
	}
	return protocol.InspectionMark{Kind: fields[0], Ref: fields[1], Hit: fields[3:]}, nil
}

func parseInspectContext(line string) (protocol.InspectionContext, error) {
	item := protocol.InspectionContext{}
	content, ok := strings.CutPrefix(line, "  ")
	content, item.Shortened = strings.CutSuffix(content, " shortened=true")
	fields, err := tokenizeTreeTextLineStrict(content)
	if !ok || err != nil || len(fields) < 3 || len(fields) > 4 {
		return item, fmt.Errorf("invalid context %q", line)
	}
	item.Relation = fields[0]
	item.Ref = fields[1]
	item.Role = protocol.Role(fields[2])
	if len(fields) == 4 {
		item.Text, err = decodeJSONStringToken(fields[3])
	}
	return item, err
}

func parseInspectV5Blocks(lines []string) ([]protocol.InspectionBlock, int, error) {
	blocks := []protocol.InspectionBlock{}
	nodes := 0
	for len(lines) > 0 {
		header, truncated := strings.CutSuffix(lines[0], " context_truncated=true")
		mark, err := parseInspectMark(strings.Split(header, " "))
		if err != nil {
			return nil, 0, err
		}
		b := protocol.InspectionBlock{Marks: []protocol.InspectionMark{mark}, ContextTruncated: truncated}
		lines = lines[1:]
		if len(lines) > 0 && lines[0] == "context" {
			lines = lines[1:]
			for len(lines) > 0 && lines[0] != "subtree" {
				c, err := parseInspectContext(lines[0])
				if err != nil {
					return nil, 0, err
				}
				b.Context = append(b.Context, c)
				lines = lines[1:]
			}
			if len(b.Context) == 0 {
				return nil, 0, fmt.Errorf("empty context")
			}
		}
		if len(lines) == 0 || lines[0] != "subtree" {
			return nil, 0, fmt.Errorf("missing subtree")
		}
		lines = lines[1:]
		var subtree []string
		for len(lines) > 0 && lines[0] != "" {
			line, ok := strings.CutPrefix(lines[0], "  ")
			if !ok {
				return nil, 0, fmt.Errorf("subtree missing indentation")
			}
			// Tokenize before splitting on "|" so quoted labels cannot add a mark.
			fields, err := tokenizeTreeTextLineStrict(strings.TrimLeft(line, " "))
			if err != nil {
				return nil, 0, err
			}
			if i := slices.Index(fields, "|"); i >= 0 {
				inline, err := parseInspectMark(fields[i+1:])
				if err != nil || i == 0 || fields[0] != inline.Ref || len(subtree) == 0 {
					return nil, 0, fmt.Errorf("invalid nested mark")
				}
				line = strings.TrimSuffix(line, " "+strings.Join(fields[i:], " "))
				b.Marks = append(b.Marks, inline)
			}
			subtree = append(subtree, line)
			lines = lines[1:]
		}
		root, n, err := parseInspectV5Subtree(subtree, false)
		if err != nil {
			return nil, 0, err
		}
		b.Root = root
		blocks = append(blocks, b)
		nodes += n
		if len(lines) > 0 {
			lines = lines[1:]
			if len(lines) == 0 {
				return nil, 0, fmt.Errorf("trailing blank line")
			}
		}
	}
	return blocks, nodes, nil
}

func parseAnonymousChainShorthand(tokens []string) ([]string, error) {
	refs, next, err := parseChainRefsValue(tokens, 0)
	if err != nil {
		return nil, err
	}
	if next != len(tokens) {
		return nil, fmt.Errorf("shorthand must not carry trailing columns")
	}
	return refs, nil
}

func parseChainRefsValue(tokens []string, start int) ([]string, int, error) {
	if start >= len(tokens) || !strings.HasPrefix(tokens[start], "[") {
		return nil, 0, fmt.Errorf("malformed chain ref list")
	}
	var raw strings.Builder
	index := start
	for {
		if index >= len(tokens) {
			return nil, 0, fmt.Errorf("chain definition is not closed")
		}
		if index > start {
			raw.WriteByte(' ')
		}
		raw.WriteString(tokens[index])
		index++
		if strings.HasSuffix(tokens[index-1], "]") {
			break
		}
	}
	inside := raw.String()
	if !strings.HasPrefix(inside, "[") || !strings.HasSuffix(inside, "]") {
		return nil, 0, fmt.Errorf("malformed chain ref list")
	}
	refs := strings.Fields(inside[1 : len(inside)-1])
	if len(refs) < 2 {
		return nil, 0, fmt.Errorf("chain definition has fewer than two refs")
	}
	for _, ref := range refs {
		if !protocol.ValidPublicRef(ref) {
			return nil, 0, fmt.Errorf("chain definition has invalid ref %q", ref)
		}
	}
	return refs, index, nil
}

func tokenizeTreeTextLine(line string) []string {
	tokens := []string{}
	var current strings.Builder
	inQuote := false
	escaped := false
	for _, character := range line {
		if escaped {
			current.WriteRune(character)
			escaped = false
			continue
		}
		if inQuote {
			current.WriteRune(character)
			if character == '\\' {
				escaped = true
			} else if character == '"' {
				inQuote = false
			}
			continue
		}
		switch character {
		case ' ':
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		case '"':
			inQuote = true
			current.WriteRune(character)
		default:
			current.WriteRune(character)
		}
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

func unquoteTreeTextToken(t *testing.T, token string) string {
	t.Helper()
	var value string
	if err := json.Unmarshal([]byte(token), &value); err != nil {
		t.Fatalf("invalid JSON string token %q: %v", token, err)
	}
	return value
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := protocol.JSON(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(encoded)
}

// mustJSONValue decodes the canonical JSON into generic values so map key
// order never affects equality.
func mustJSONValue(t *testing.T, value any) any {
	t.Helper()
	encoded, err := protocol.JSON(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal canonical JSON: %v", err)
	}
	return decoded
}

func countInspectNodeLines(lines []string) int {
	count := 0
	for _, line := range lines {
		ref, _, _ := strings.Cut(strings.TrimLeft(line, " "), " ")
		if protocol.ValidPublicRef(ref) {
			count++
		}
	}
	return count
}

func treeTextLineForRef(t *testing.T, block, ref string) string {
	t.Helper()
	for _, line := range strings.Split(block, "\n") {
		content := strings.TrimLeft(line, " ")
		if content == "" {
			continue
		}
		tokens := tokenizeTreeTextLine(content)
		if len(tokens) > 0 && tokens[0] == ref {
			return line
		}
	}
	t.Fatalf("tree block has no line for ref %q:\n%s", ref, block)
	return ""
}

// expandTreeTextRoles makes every recoverable ordinary role and anonymous view
// chain explicit. It is only a measurement baseline for the compaction test.
func expandTreeTextRoles(block string) string {
	lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	expanded := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" || strings.HasPrefix(line, "tree ") || line == "end tree" {
			expanded = append(expanded, line)
			continue
		}
		spaces := len(line) - len(strings.TrimLeft(line, " "))
		tokens := tokenizeTreeTextLine(line[spaces:])
		if len(tokens) == 0 {
			expanded = append(expanded, line)
			continue
		}
		if strings.HasPrefix(tokens[0], "[") {
			expanded = append(expanded, line[:spaces]+"chain "+strings.Join(tokens, " ")+" view")
			continue
		}
		if tokens[0] == "chain" || (len(tokens) > 1 && protocol.Role(tokens[1]).Valid()) {
			expanded = append(expanded, line)
			continue
		}
		role := protocol.RoleView
		if len(tokens) > 1 && strings.HasPrefix(tokens[1], `"`) {
			role = protocol.RoleText
		}
		explicit := line[:spaces] + tokens[0] + " " + string(role)
		if len(tokens) > 1 {
			explicit += " " + strings.Join(tokens[1:], " ")
		}
		expanded = append(expanded, explicit)
	}
	return strings.Join(expanded, "\n") + "\n"
}

func assertCompleteTreeText(t *testing.T, block, prefix, suffix string, minimumBytes int) {
	t.Helper()
	if strings.Contains(block, "omitted") {
		t.Fatalf("complete block contains omitted:\n%s", block)
	}
	if !strings.HasPrefix(block, prefix) {
		t.Fatalf("block does not start with %q:\n%s", prefix, block)
	}
	if !strings.HasSuffix(block, suffix) {
		t.Fatalf("block does not end with %q:\n%s", suffix, block)
	}
	if len(block) < minimumBytes {
		t.Fatalf("complete block is %d bytes, want at least %d", len(block), minimumBytes)
	}
}

// internalTestNode builds one internal projection node for the tree-text
// regression of the compact geometry policy.
func internalTestNode(ref string, role protocol.Role, rect *protocol.Bounds,
	label string, actions ...protocol.Action) *protocol.Node {
	yes, no := true, false
	labels := []string{}
	if label != "" {
		labels = append(labels, label)
	}
	return &protocol.Node{
		Ref: ref, Role: role, Bounds: rect, Label: labels, Actions: actions,
		Enabled: &yes, Focused: &no, Selected: &no, Protected: &no, Checked: &no,
		Children: []*protocol.Node{},
	}
}

// TestTreeTextReflectsCompactBoundsPolicy renders a real compact projection so
// neither a button nor a retained large image exposes coordinates. Crossing
// the old one-percent threshold no longer changes the delivered geometry.
func TestTreeTextReflectsCompactBoundsPolicy(t *testing.T) {
	yes, no := true, false
	buildTree := func(imageRight int) *protocol.Tree {
		thresholdImage := internalTestNode("n4", protocol.RoleImage,
			&protocol.Bounds{Left: 0, Top: 500, Right: imageRight, Bottom: 700}, "缩略图")
		thresholdImage.Enabled = &no
		root := &protocol.Node{
			Ref: "n1", Role: protocol.RoleRoot,
			Bounds: &protocol.Bounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
			Label:  []string{}, Actions: []protocol.Action{},
			Enabled: &yes, Focused: &no, Selected: &no, Protected: &no, Checked: &no,
			Children: []*protocol.Node{
				internalTestNode("n2", protocol.RoleButton,
					&protocol.Bounds{Left: 10, Top: 10, Right: 50, Bottom: 50},
					"确定", protocol.ActionTap),
				internalTestNode("n3", protocol.RoleText,
					&protocol.Bounds{Left: 20, Top: 60, Right: 200, Bottom: 100}, "标题"),
				thresholdImage,
			},
		}
		return &protocol.Tree{Format: "full", Scope: protocol.Scope, Root: root}
	}
	base := observation.ProjectCompactTree(buildTree(300))
	fullBlock := mustRenderTreeText(t, &protocol.Result{
		Observation: &protocol.Observation{
			ID: "O1", Tree: &protocol.ReadTreeValue{Full: base},
		},
	})
	lines := strings.Split(fullBlock, "\n")
	find := func(token string) string {
		for _, line := range lines {
			if strings.Contains(line, token) {
				return line
			}
		}
		return ""
	}
	if line := find(" n2 button "); line != ` n2 button "确定"` {
		t.Fatalf("unexpected action node: %q", line)
	}
	if line := find(" n3 "); line != ` n3 "标题"` {
		t.Fatalf("actionless text must omit both role and geometry: %q", line)
	}
	if line := find(" n4 image "); line != ` n4 image "缩略图" enabled=false` {
		t.Fatalf("unexpected retained image: %q", line)
	}

	current := observation.ProjectCompactTree(buildTree(100))
	delta, err := observation.ReadDiff("O1", base, current)
	if err != nil {
		t.Fatalf("ReadDiff: %v", err)
	}
	deltaBlock := mustRenderTreeText(t, &protocol.Result{
		Observation: &protocol.Observation{
			ID: "O2", Tree: &protocol.ReadTreeValue{Delta: delta},
		},
	})
	if deltaBlock != "tree v8 delta base=O1\n\nend tree\n" {
		t.Fatalf("ordinary size change produced a delta:\n%s", deltaBlock)
	}
}

func TestTreeTextTapConfidence(t *testing.T) {
	view := testInspectionTreeView()
	n := view.Tree.Root.Children[0].Children[0]
	n.TapConfidence = protocol.TapDeclared
	n.Enabled = testBoolPtr(false)
	detail, ok := renderInspectionText(view)
	if !ok || !strings.HasPrefix(detail, "inspect v5 ") || !strings.Contains(detail, " tap tap_confidence=declared enabled=false") {
		t.Fatalf("%s", detail)
	}
	n.Actions = nil
	if _, ok := renderInspectionText(view); ok {
		t.Fatal("grade without explicit tap")
	}
	for _, line := range []string{"n2 button tap_confidence=declared", "n2 tap tap_confidence=inferred"} {
		node, err := parseV8NodeContent(line, nil)
		if err != nil || node.TapConfidence == "" {
			t.Fatalf("%s %v", line, err)
		}
	}

}
