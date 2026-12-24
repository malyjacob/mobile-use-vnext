package treetext

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func testBoolPtr(value bool) *bool { return &value }

func testStringPtr(value string) *string { return &value }

func testRect(left, top, right, bottom int) protocol.ReadBounds {
	return protocol.KnownBounds(protocol.Bounds{
		Left: left, Top: top, Right: right, Bottom: bottom,
	})
}

func testNode(
	ref string,
	role protocol.Role,
	bounds protocol.ReadBounds,
) *protocol.ReadNode {
	return &protocol.ReadNode{
		Ref: ref, Role: role, Bounds: bounds,
		Label:   []string{},
		Actions: []protocol.Action{},
		Enabled: testBoolPtr(true), Focused: testBoolPtr(false),
		Selected: testBoolPtr(false), Protected: testBoolPtr(false),
		Checked: testBoolPtr(false),
	}
}

// The root and scroll container carry rectangles. All other nodes have
// hidden geometry except for n12, whose source rectangle is unknown.
func testFullTree() *protocol.ReadTree {
	root := testNode("n1", protocol.RoleRoot, testRect(0, 0, 1080, 2400))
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

	scroll := testNode("n5", protocol.RoleScroll, testRect(0, 220, 1080, 2400))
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
	return &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope,
		View: protocol.ViewCompact, Root: root,
	}
}

const fullGolden = `tree v8 full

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
	scroll := testNode("n12", protocol.RoleScroll, testRect(0, 500, 1080, 540))
	equal := testNode("n14", protocol.RoleScroll, scroll.Bounds)
	inner := testNode("n15", protocol.RoleScroll, scroll.Bounds)
	more := testNode("n16", protocol.RoleScroll, scroll.Bounds)
	return &protocol.ReadDelta{
		Format: "delta", Base: "O3", View: protocol.ViewCompact,
		Updates: []*protocol.ReadNode{testNode("n2", protocol.RoleView, protocol.HiddenBounds()), scroll},
		Children: map[string][]protocol.ReadChild{
			"n12": {},
			"n5":  {{Refs: []string{"n8", "n7"}}, {Rest: true}, {Node: equal, Children: []protocol.ReadChild{{Node: inner}}}, {Node: more}},
		},
	}
}

const deltaGolden = `tree v8 delta base=O3

updates
 n2
 n12 scroll 0,500,1080,540 !swipe

children n5
 refs n8 n7
 rest
 n14 scroll 0,500,1080,540 !swipe
  n15 scroll @ !swipe
 n16 scroll 0,500,1080,540 !swipe

children n12 []
end tree
`

func TestEncodeFullGoldenBytes(t *testing.T) {
	block, ok := EncodeFull("O3", testFullTree())
	if !ok {
		t.Fatal("full tree is not encodable")
	}
	if block != fullGolden {
		t.Fatalf("full block mismatch:\n--- got ---\n%s\n--- want ---\n%s",
			block, fullGolden)
	}
}

func TestEncodeDeltaGoldenBytesAndCompleteBase(t *testing.T) {
	delta := testDelta()
	delta.Base = "O18446744073709551615_3"
	block, ok := EncodeDelta("O18446744073709551615_4", delta)
	if !ok || block != strings.Replace(deltaGolden, "O3", delta.Base, 1) {
		t.Fatalf("delta block mismatch:\n%s", block)
	}
}

// The expected payloads come from the public grammar, independently of ReadDiff.
func TestEncodeV8Examples(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`{"format":"delta","base":"O100_1","view":"compact"}`, "tree v8 delta base=O100_1\n\nend tree\n"},
		{`{"format":"delta","base":"O100_1","view":"compact","updates":[{"ref":"n11","role":"button","label":["晨跑"],"actions":["tap"],"selected":true}],"children":{"n10":[{"rest":true,"except":["n12","n13"]},{"ref":"n20","role":"group","label":["特别关注"],"children":[{"refs":["n12"]},{"ref":"n21","role":"button","label":["学习"],"actions":["tap"]}]}]}}`, `tree v8 delta base=O100_1

updates
 n11 button "晨跑" selected=true

children n10
 rest - n12 n13
 n20 group "特别关注"
  refs n12
  n21 button "学习"
end tree
`},
	} {
		var delta protocol.ReadDelta
		if err := json.Unmarshal([]byte(tc.source), &delta); err != nil {
			t.Fatal(err)
		}
		block, ok := EncodeDelta("O100_2", &delta)
		if !ok || block != tc.want {
			t.Fatalf("got %q, want %q", block, tc.want)
		}
	}
}

// @ references the nearest delivered rectangle across hidden and unknown
// ancestors. Ordinary controls remain geometry-free even inside a scroll.
func TestEncodeFullEqualAncestorAbbreviation(t *testing.T) {
	root := testNode("n1", protocol.RoleRoot, testRect(0, 0, 100, 200))

	group := testNode("n2", protocol.RoleGroup, protocol.HiddenBounds())
	button := testNode("n3", protocol.RoleButton, protocol.HiddenBounds())
	button.Actions = []protocol.Action{protocol.ActionTap}
	unknown := testNode("n8", protocol.RoleGroup, protocol.UnknownBounds())
	deepScroll := testNode("n9", protocol.RoleScroll, root.Bounds)
	group.Children = []*protocol.ReadNode{button, unknown}
	unknown.Children = []*protocol.ReadNode{deepScroll}

	equalScroll := testNode("n4", protocol.RoleScroll, testRect(0, 0, 100, 200))
	nestedButton := testNode("n7", protocol.RoleButton, protocol.HiddenBounds())
	nestedButton.Actions = []protocol.Action{protocol.ActionTap}
	equalScroll.Children = []*protocol.ReadNode{nestedButton}

	movedScroll := testNode("n5", protocol.RoleScroll, testRect(0, 50, 100, 200))

	root.Children = []*protocol.ReadNode{group, equalScroll, movedScroll}
	tree := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope,
		View: protocol.ViewCompact, Root: root,
	}
	block, ok := EncodeFull("O1", tree)
	if !ok {
		t.Fatal("tree is not encodable")
	}
	const want = `tree v8 full

n1 root 0,0,100,200
 n2 group
  n3 button
  n8 group -
   n9 scroll @ !swipe
 n4 scroll @ !swipe
  n7 button
 n5 scroll 0,50,100,200 !swipe
end tree
`
	if block != want {
		t.Fatalf("full block mismatch:\n--- got ---\n%s\n--- want ---\n%s",
			block, want)
	}
}

// TestEncodeFullTruncatedColumnOrder pins the compact truncation column: the
// true flag stays between resource and context, the default false is omitted,
// and a chain definition follows the same column order.
func TestEncodeFullTruncatedColumnOrder(t *testing.T) {
	root := testNode("n1", protocol.RoleRoot, testRect(0, 0, 1080, 2400))

	truncated := testNode("n2", protocol.RoleButton, protocol.HiddenBounds())
	truncated.Label = []string{"很长的标题"}
	truncated.Actions = []protocol.Action{protocol.ActionTap}
	truncated.Resource = testStringPtr("app:id/title")
	truncated.Truncated = true

	untruncated := testNode("n3", protocol.RoleButton, protocol.HiddenBounds())
	untruncated.Label = []string{"短标题"}
	untruncated.Actions = []protocol.Action{protocol.ActionTap}
	untruncated.Resource = testStringPtr("app:id/title")

	contextNode := testNode("n4", protocol.RoleText, protocol.UnknownBounds())
	contextNode.Label = []string{"说明"}
	contextNode.Resource = testStringPtr("app:id/desc")
	contextNode.Context = true

	chain := testNode("", protocol.RoleGroup, protocol.HiddenBounds())
	chain.Chain = []string{"n5", "n6"}
	chain.Label = []string{"折叠标题"}
	chain.Resource = testStringPtr("app:id/row")
	chain.Truncated = true

	child := testNode("n7", protocol.RoleButton, protocol.HiddenBounds())
	child.Label = []string{"继续"}
	child.Actions = []protocol.Action{protocol.ActionTap}
	chain.Children = []*protocol.ReadNode{child}

	root.Children = []*protocol.ReadNode{truncated, untruncated, contextNode, chain}
	tree := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope,
		View: protocol.ViewCompact, Root: root,
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("truncation fixture is invalid: %v", err)
	}
	block, ok := EncodeFull("O1", tree)
	if !ok {
		t.Fatal("tree with truncated labels is not encodable")
	}
	const want = `tree v8 full

n1 root 0,0,1080,2400
 n2 button "很长的标题" resource="app:id/title" truncated=true
 n3 button "短标题" resource="app:id/title"
 n4 text - "说明" resource="app:id/desc" context
 chain [n5 n6] group "折叠标题" resource="app:id/row" truncated=true
  n7 button "继续"
end tree
`
	if block != want {
		t.Fatalf("full block mismatch:\n--- got ---\n%s\n--- want ---\n%s",
			block, want)
	}
	// The flag sits after the resource value on both an ordinary and a chain
	// definition, and a false fact never leaks into a full node line.
	for _, marker := range []string{
		`"app:id/title" truncated=true`,
		`"app:id/row" truncated=true`,
	} {
		if !strings.Contains(block, marker) {
			t.Fatalf("block misses %q:\n%s", marker, block)
		}
	}
	if strings.Contains(block, "truncated=false") {
		t.Fatalf("full node line must omit a false truncation flag:\n%s", block)
	}

	// A truncated context node is refused at the public entry, so the fixed
	// resource -> truncated -> context order is pinned on the column writer
	// itself to keep the contract testable.
	contextColumns := testNode("n9", protocol.RoleText, protocol.UnknownBounds())
	contextColumns.Resource = testStringPtr("app:id/x")
	contextColumns.Truncated = true
	contextColumns.Context = true
	var body textBuffer
	writeNodeColumns(&body, contextColumns, false, false)
	const wantColumns = ` - resource="app:id/x" truncated=true context`
	if got := string(body.store); got != wantColumns {
		t.Fatalf("node columns = %q, want %q", got, wantColumns)
	}
}

func TestEncodeDeltaCompleteRows(t *testing.T) {
	hidden := testNode("n2", protocol.RoleButton, protocol.HiddenBounds())
	hidden.Resource = testStringPtr("")
	unknown := testNode("n3", protocol.RoleButton, protocol.UnknownBounds())
	unknown.Actions = []protocol.Action{protocol.ActionTap}
	unknown.Label = []string{"rest", "标题"}
	unknown.TapConfidence = protocol.TapDeclared
	unknown.Selected = nil
	unknown.Resource = testStringPtr("id/title")
	unknown.Truncated = true
	child := unknown.CloneOwn()
	child.Ref = "n8"
	child.TapConfidence = protocol.TapNative
	child.Selected = testBoolPtr(false)
	delta := &protocol.ReadDelta{
		Format: "delta", Base: "O1", View: protocol.ViewCompact,
		Updates:  []*protocol.ReadNode{hidden, unknown},
		Children: map[string][]protocol.ReadChild{"n3": {{Node: child}}},
	}
	const want = `tree v8 delta base=O1

updates
 n2 button !tap resource=""
 n3 button - "rest" "标题" tap_confidence=declared selected=null resource="id/title" truncated=true

children n3
 n8 button - "rest" "标题" resource="id/title" truncated=true
end tree
`
	if block, ok := EncodeDelta("O2", delta); !ok || block != want {
		t.Fatalf("delta block mismatch: %q", block)
	}
}

// TestEncodeChainDefinitionsRemainLossless keeps historical chain definitions
// byte-compatible with the v4 form: the chain line never uses @, hidden geometry
// stays omitted, and a hidden chain does not clear the nearest known ancestor for
// a following subtree.
func TestEncodeChainDefinitionsRemainLossless(t *testing.T) {
	root := testNode("n1", protocol.RoleRoot, testRect(0, 0, 100, 200))

	chain := testNode("", protocol.RoleGroup, protocol.HiddenBounds())
	chain.Chain = []string{"n2", "n3"}
	button := testNode("n4", protocol.RoleButton, protocol.HiddenBounds())
	button.Label = []string{"继续"}
	button.Actions = []protocol.Action{protocol.ActionTap}
	chain.Children = []*protocol.ReadNode{button}

	deepScroll := testNode("n5", protocol.RoleScroll, testRect(0, 0, 100, 200))
	root.Children = []*protocol.ReadNode{chain, deepScroll}
	tree := &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope,
		View: protocol.ViewCompact, Root: root,
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("chain fixture is invalid: %v", err)
	}
	block, ok := EncodeFull("O1", tree)
	if !ok {
		t.Fatal("chain tree is not encodable")
	}
	const want = `tree v8 full

n1 root 0,0,100,200
 chain [n2 n3] group
  n4 button "继续"
 n5 scroll @ !swipe
end tree
`
	if block != want {
		t.Fatalf("chain block mismatch:\n--- got ---\n%s\n--- want ---\n%s",
			block, want)
	}
}

func TestEncodeRejectsNonCompactOrInvalidInputs(t *testing.T) {
	full := testFullTree()
	full.View = protocol.ViewDetailed
	if block, ok := EncodeFull("O1", full); ok || block != "" {
		t.Fatalf("detailed full encoding = (%q, %t), want rejection", block, ok)
	}

	delta := testDelta()
	delta.Children["n5"][0].Refs = []string{"n7", "n7"}
	if block, ok := EncodeDelta("O3", delta); ok || block != "" {
		t.Fatalf("duplicate refs encoding = (%q, %t), want rejection", block, ok)
	}
}

// TestEncodeRejectsInvalidGeometry keeps the v8 geometry invariants at the
// encoder boundary: compact rectangles belong to root and scroll only, details
// never carry points, and malformed rectangles or unknown states are rejected.
func TestEncodeRejectsInvalidGeometry(t *testing.T) {
	t.Run("compact button rectangle", func(t *testing.T) {
		tree := testFullTree()
		tree.Root.Children[0].Children[0].Bounds = testRect(0, 0, 1080, 220)
		if block, ok := EncodeFull("O1", tree); ok || block != "" {
			t.Fatalf("compact button rectangle encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("hidden compact root", func(t *testing.T) {
		tree := testFullTree()
		tree.Root.Bounds = protocol.HiddenBounds()
		if block, ok := EncodeFull("O1", tree); ok || block != "" {
			t.Fatalf("hidden compact root encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("delta add nested text rectangle", func(t *testing.T) {
		delta := testDelta()
		delta.Children["n5"][2].Children[0].Node.Role = protocol.RoleText
		if block, ok := EncodeDelta("O4", delta); ok || block != "" {
			t.Fatalf("add text rectangle encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("delta update hidden scroll", func(t *testing.T) {
		delta := testDelta()
		delta.Updates[1].Bounds = protocol.HiddenBounds()
		if block, ok := EncodeDelta("O4", delta); ok || block != "" {
			t.Fatalf("update hidden scroll encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("negative rectangle", func(t *testing.T) {
		tree := testFullTree()
		tree.Root.Bounds = testRect(10, 0, 0, 200)
		if block, ok := EncodeFull("O1", tree); ok || block != "" {
			t.Fatalf("negative rectangle encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("unknown geometry state", func(t *testing.T) {
		delta := testDelta()
		delta.Children["n5"] = []protocol.ReadChild{{Node: &protocol.ReadNode{
			Ref: "n20", Role: protocol.RoleButton,
			Bounds: protocol.ReadBounds{Kind: protocol.GeometryKind(9)},
			Label:  []string{},
		}}}
		if block, ok := EncodeDelta("O3", delta); ok || block != "" {
			t.Fatalf("unknown geometry state encoding = (%q, %t), want rejection", block, ok)
		}
	})
}

// testTruncationTree builds a compact tree whose actionable button is truncated
// and whose context node truncation is selectable, so the root and context
// positions of the flag can be rejected independently.
func testTruncationTree(rootTruncated, contextTruncated bool) *protocol.ReadTree {
	root := testNode("n1", protocol.RoleRoot, testRect(0, 0, 100, 200))
	root.Truncated = rootTruncated

	button := testNode("n2", protocol.RoleButton, protocol.HiddenBounds())
	button.Label = []string{"很长的标题"}
	button.Actions = []protocol.Action{protocol.ActionTap}
	button.Truncated = true

	contextNode := testNode("n3", protocol.RoleText, protocol.UnknownBounds())
	contextNode.Label = []string{"说明"}
	contextNode.Context = true
	contextNode.Truncated = contextTruncated

	root.Children = []*protocol.ReadNode{button, contextNode}
	return &protocol.ReadTree{
		Format: "full", Scope: protocol.Scope,
		View: protocol.ViewCompact, Root: root,
	}
}

// TestEncodeRejectsTruncatedRootOrContext keeps full text on the compact root
// and on every context node: both positions refuse the truncation fact at the
// public encoding entry, for a full tree and for delta updates and definitions.
func TestEncodeRejectsTruncatedRootOrContext(t *testing.T) {
	t.Run("full root", func(t *testing.T) {
		if block, ok := EncodeFull("O1", testTruncationTree(true, false)); ok || block != "" {
			t.Fatalf("truncated root encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("full context child", func(t *testing.T) {
		if block, ok := EncodeFull("O1", testTruncationTree(false, true)); ok || block != "" {
			t.Fatalf("truncated context encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("delta context definition", func(t *testing.T) {
		delta := testDelta()
		contextNode := testNode("n30", protocol.RoleText, protocol.UnknownBounds())
		contextNode.Label = []string{"说明"}
		contextNode.Context = true
		contextNode.Truncated = true
		delta.Children["n5"] = []protocol.ReadChild{{Node: contextNode}}
		if block, ok := EncodeDelta("O3", delta); ok || block != "" {
			t.Fatalf("truncated delta context encoding = (%q, %t), want rejection", block, ok)
		}
	})
	t.Run("delta root role definition", func(t *testing.T) {
		delta := testDelta()
		rootRole := testNode("n30", protocol.RoleRoot, testRect(0, 0, 100, 200))
		rootRole.Truncated = true
		delta.Children["n5"] = []protocol.ReadChild{{Node: rootRole}}
		if block, ok := EncodeDelta("O3", delta); ok || block != "" {
			t.Fatalf("truncated delta root encoding = (%q, %t), want rejection", block, ok)
		}
	})
}

// TestValidReadNodeTreeKeepsTruncationInScope is the direct reverse
// control for the treetext-side gate. The public entry already refuses these
// shapes through protocol.ReadTree.Validate, so the local rule is asserted on
// its own: removing it must turn this test red even though the entry stays
// closed.
func TestValidReadNodeTreeKeepsTruncationInScope(t *testing.T) {
	if !validReadNodeTree(testTruncationTree(false, false).Root, true) {
		t.Fatal("truncated actionable nodes must stay encodable")
	}
	if validReadNodeTree(testTruncationTree(true, false).Root, true) {
		t.Fatal("truncated compact root must be rejected")
	}
	if validReadNodeTree(testTruncationTree(false, true).Root, true) {
		t.Fatal("truncated context node must be rejected")
	}

}
