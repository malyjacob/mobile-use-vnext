package observation

import (
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func rectT(left, top, right, bottom int) *protocol.Bounds {
	return &protocol.Bounds{Left: left, Top: top, Right: right, Bottom: bottom}
}

func nodeT(ref string, role protocol.Role, bounds *protocol.Bounds, label ...string) *protocol.Node {
	node := plainT(ref, role)
	node.Bounds = bounds
	node.Label = append([]string{}, label...)
	return node
}

func actionNodeT(ref string, role protocol.Role, bounds *protocol.Bounds, action protocol.Action) *protocol.Node {
	node := nodeT(ref, role, bounds)
	node.Actions = []protocol.Action{action}
	return node
}

func requireBoundsKind(t *testing.T, root *protocol.ReadNode, ref string, kind protocol.GeometryKind) {
	t.Helper()
	node := childOf(t, root, ref)
	if node == nil {
		t.Fatalf("missing node %s", ref)
	}
	if node.Bounds.Kind != kind {
		t.Fatalf("node %s bounds kind = %v, want %v (%+v)",
			ref, node.Bounds.Kind, kind, node.Bounds)
	}
}

func TestCompactGeometryByRole(t *testing.T) {
	context := nodeT("n13", protocol.RoleGroup, nil)
	context.Context = true
	// Both a small scroll with no swipe and a scroll sharing the root's
	// rectangle must carry the full rectangle. Actions and area do not decide.
	tree := rootT(
		actionNodeT("n2", protocol.RoleButton, rectT(-100, 0, 100, 100), protocol.ActionTap),
		actionNodeT("n3", protocol.RoleView, rectT(20, 21, 31, 30), protocol.ActionTap),
		actionNodeT("n4", protocol.RoleInput, rectT(100, 200, 300, 260), protocol.ActionText),
		actionNodeT("n5", protocol.RoleScroll, rectT(0, 300, 400, 500), protocol.ActionSwipe),
		nodeT("n6", protocol.RoleScroll, rectT(0, 500, 1, 501)),
		nodeT("n7", protocol.RoleScroll, rectT(0, 0, 400, 800)),
		actionNodeT("n8", protocol.RoleText, rectT(0, 0, 400, 800), protocol.ActionTap),
		nodeT("n9", protocol.RoleView, rectT(0, 0, 400, 800), "120,300"),
		nodeT("n10", protocol.RoleGroup, rectT(10, 10, 390, 790), "card"),
		actionNodeT("n11", protocol.RoleSwitch, rectT(0, 0, 1, 1), protocol.ActionTap),
		nodeT("n12", protocol.RoleScroll, nil),
		context,
		nodeT("n14", protocol.RoleButton, nil, "unknown"),
	)
	compact := ProjectCompactTree(tree)
	detailed := ProjectDetailedTree(tree)
	if err := compact.Validate(); err != nil {
		t.Fatalf("compact geometry: %v", err)
	}
	for _, source := range append([]*protocol.Node{tree.Root}, tree.Root.Children...) {
		node := childOf(t, compact.Root, source.Ref)
		detail := childOf(t, detailed.Root, source.Ref)
		if node == nil || detail == nil || node.Role != source.Role || node.Context != source.Context ||
			!equalActions(node.Actions, source.Actions) || !equalStrings(node.Label, source.Label) {
			t.Fatalf("lost node or semantic fields on %s", source.Ref)
		}
		if source.Bounds == nil {
			if node.Bounds != protocol.UnknownBounds() || detail.Bounds != protocol.UnknownBounds() {
				t.Fatalf("lost unknown geometry on %s", source.Ref)
			}
			continue
		}
		if detail.Bounds != protocol.KnownBounds(*source.Bounds) {
			t.Fatalf("detailed rectangle changed on %s", source.Ref)
		}
		switch source.Ref {
		case "n1", "n5", "n6", "n7":
			if node.Bounds != detail.Bounds {
				t.Fatalf("container rectangle changed on %s", source.Ref)
			}
		default:
			if node.Bounds != protocol.HiddenBounds() {
				t.Fatalf("unexpected geometry on %s", source.Ref)
			}
		}
	}
	wire := readWireText(t, compact)
	if strings.Count(wire, `"bounds":[`) != 4 || strings.Count(wire, `"bounds":null`) != 3 ||
		strings.Contains(wire, `"bounds":"hidden"`) {
		t.Fatal("full compact geometry did not preserve rectangle, omitted and unknown states")
	}
}

func TestCompactGeometryIndependentOfAncestorAndScreen(t *testing.T) {
	wrapper := plainT("n2", protocol.RoleGroup)
	card := nodeT("n3", protocol.RoleGroup, rectT(10, 10, 390, 790), "card")
	card.Children = []*protocol.Node{nodeT("n4", protocol.RoleGroup, card.Bounds, "same")}
	wrapper.Children = []*protocol.Node{card, nodeT("n5", protocol.RoleGroup, rectT(50, 50, 150, 150), "branch")}
	// Unknown geometry must not make a wrapper eligible for flattening.
	unknown := nodeT("n6", protocol.RoleGroup, nil)
	unknown.Children = []*protocol.Node{nodeT("n7", protocol.RoleGroup, rectT(0, 0, 400, 800), "root-sized")}
	tree := rootT(wrapper, unknown)
	for _, bounds := range []*protocol.Bounds{tree.Root.Bounds, nil, rectT(0, 0, 1<<40, 1<<40)} {
		tree.Root.Bounds = bounds
		compact := ProjectCompactTree(tree)
		if bounds == nil {
			requireBoundsKind(t, compact.Root, "n1", protocol.GeometryUnknown)
		} else {
			requireBoundsKind(t, compact.Root, "n1", protocol.GeometryKnown)
		}
		requireImmediateRefs(t, compact.Root, "n3", "n5", "n6")
		requireBoundsKind(t, compact.Root, "n6", protocol.GeometryUnknown)
		for _, ref := range []string{"n3", "n4", "n5", "n7"} {
			requireBoundsKind(t, compact.Root, ref, protocol.GeometryHidden)
		}
	}
}

func TestCompactGeometryDeltaTriStates(t *testing.T) {
	base := ProjectCompactTree(rootT(
		nodeT("n2", protocol.RoleScroll, rectT(0, 0, 400, 700)),
		nodeT("n3", protocol.RoleText, rectT(0, 0, 100, 50), "同一文字"),
		nodeT("n4", protocol.RoleCheckbox, rectT(0, 0, 200, 200)),
		nodeT("n5", protocol.RoleGroup, rectT(0, 0, 300, 300), "a"),
		nodeT("n6", protocol.RoleGroup, nil, "b"),
		nodeT("n7", protocol.RoleScroll, nil),
		nodeT("n8", protocol.RoleScroll, rectT(0, 0, 400, 800)),
	))
	current := ProjectCompactTree(rootT(
		nodeT("n2", protocol.RoleScroll, rectT(0, 0, 400, 650)),
		nodeT("n3", protocol.RoleText, rectT(0, 100, 100, 150), "同一文字"),
		nodeT("n4", protocol.RoleCheckbox, nil),
		nodeT("n5", protocol.RoleGroup, rectT(0, 0, 300, 320), "a"),
		nodeT("n6", protocol.RoleGroup, rectT(0, 0, 50, 50), "b"),
		nodeT("n7", protocol.RoleScroll, rectT(0, 100, 400, 200)),
		nodeT("n8", protocol.RoleScroll, nil),
	))
	for _, pair := range [][2]*protocol.ReadTree{{base, current}, {current, base}} {
		from, to := pair[0], pair[1]
		delta := mustReadRoundTrip(t, mustReadDelta(t, "O1", from, to))
		if len(delta.Set) != 5 {
			t.Fatalf("expected five geometry transitions, got %d", len(delta.Set))
		}
		for _, ref := range []string{"n2", "n4", "n6", "n7", "n8"} {
			set := delta.Set[ref]
			if !set.Bounds.Set || set.Bounds.Value != childOf(t, to.Root, ref).Bounds {
				t.Fatalf("lost geometry transition on %s", ref)
			}
		}
		wire := readWireText(t, delta)
		if strings.Count(wire, `"bounds":"hidden"`) != 1 || strings.Count(wire, `"bounds":null`) != 2 ||
			strings.Count(wire, `"bounds":[`) != 2 {
			t.Fatal("geometry transitions lost on the wire")
		}
		mustReadApplyEqual(t, from, delta, to)
	}
}

func TestReadApplyRejectsBoundsIncompatibleWithFinalRole(t *testing.T) {
	base := readRootR(readR("n2", protocol.RoleButton, "tap"), readR("n3", protocol.RoleScroll, "scroll"))
	for ref, value := range map[string]protocol.ReadBounds{
		"n1": protocol.HiddenBounds(),
		"n2": readRect(0, 0, 20, 30),
		"n3": protocol.HiddenBounds(),
	} {
		delta := &protocol.ReadDelta{
			Format: "delta", Base: "O1", View: protocol.ViewCompact,
			Set: map[string]protocol.ReadSetNode{
				ref: {Bounds: protocol.Field[protocol.ReadBounds]{Set: true, Value: value}},
			},
		}
		if err := delta.Validate(); err != nil {
			t.Fatalf("standalone set should be valid for %s: %v", ref, err)
		}
		requireReadRejectedAtomically(t, base, delta)
	}
}

func TestCompactProjectionLeavesInternalTreeUnchanged(t *testing.T) {
	before := rootT(
		nodeT("n2", protocol.RoleText, rectT(0, 100, 300, 200), "标题"),
		nodeT("n3", protocol.RoleImage, rectT(0, 0, 20, 20)),
		nodeT("n4", protocol.RoleButton, rectT(10, 10, 90, 60), "确定"),
	)
	before.Root.Children[2].Actions = []protocol.Action{protocol.ActionTap}
	encodedBefore := readWireText(t, before)
	compact := ProjectCompactTree(before)
	if encodedBefore != readWireText(t, before) {
		t.Fatal("compact projection mutated the internal tree")
	}
	detailed := ProjectDetailedTree(before)
	if encodedBefore != readWireText(t, before) {
		t.Fatal("detailed projection mutated the internal tree")
	}
	// The detailed view restores the very rectangles the compact view hid.
	hidden := childOf(t, compact.Root, "n2")
	revealed := childOf(t, detailed.Root, "n2")
	if hidden == nil || revealed == nil ||
		hidden.Bounds.Kind != protocol.GeometryHidden ||
		revealed.Bounds.Kind != protocol.GeometryKnown {
		t.Fatalf("geometry state mismatch for n2: compact=%+v detailed=%+v", hidden, revealed)
	}
	if childOf(t, compact.Root, "n3") != nil {
		t.Fatal("the unlabeled image must be absent from compact delivery")
	}
	if revealed := childOf(t, detailed.Root, "n3"); revealed == nil ||
		revealed.Bounds.Kind != protocol.GeometryKnown {
		t.Fatalf("detailed view must restore the pruned image: %+v", revealed)
	}
	requireBoundsKind(t, compact.Root, "n4", protocol.GeometryHidden)
	if node := childOf(t, detailed.Root, "n4"); node == nil || node.Bounds != readRect(10, 10, 90, 60) {
		t.Fatal("detailed action node lost its rectangle")
	}
}

func TestCompactGeometryUsesOrdinaryDefinitionsAndWrapperPruning(t *testing.T) {
	text := nodeT("n2", protocol.RoleText, rectT(0, 0, 100, 50), "文字")
	text.Children = []*protocol.Node{plainT("n3", protocol.RoleView)}
	image := nodeT("n4", protocol.RoleImage, rectT(0, 60, 20, 80))
	image.Children = []*protocol.Node{plainT("n5", protocol.RoleView)}
	// The anonymous singleton path is bypassed, not folded.
	leaf := plainT("n8", protocol.RoleView)
	mid := plainT("n7", protocol.RoleView)
	mid.Children = []*protocol.Node{leaf}
	head := plainT("n6", protocol.RoleView)
	head.Children = []*protocol.Node{mid}

	compact := ProjectCompactTree(rootT(text, image, head))
	requireNoReadChains(t, compact.Root)
	for _, ref := range []string{"n2", "n3", "n4", "n5"} {
		if node := childOf(t, compact.Root, ref); node == nil {
			t.Fatalf("retained logical node %s is missing", ref)
		}
	}
	if childOf(t, compact.Root, "n6") != nil || childOf(t, compact.Root, "n7") != nil {
		t.Fatal("singleton anonymous wrappers must be bypassed")
	}
	if childOf(t, compact.Root, "n8") == nil {
		t.Fatal("the promoted leaf must remain in its original position")
	}
}

func TestCompactGeometryViewInvariant(t *testing.T) {
	scroll := actionNodeT("n2", protocol.RoleScroll, rectT(0, 0, 400, 300), protocol.ActionSwipe)
	scroll.Children = []*protocol.Node{
		actionNodeT("n3", protocol.RoleButton, rectT(10, 10, 200, 80), protocol.ActionTap),
		actionNodeT("n4", protocol.RoleInput, rectT(10, 90, 200, 150), protocol.ActionText),
		nodeT("n5", protocol.RoleText, rectT(10, 160, 200, 200), "标题"),
		nodeT("n6", protocol.RoleGroup, nil, "未知"),
	}
	tree := rootT(scroll, nodeT("n7", protocol.RoleGroup, rectT(0, 400, 400, 500), "卡片"))

	compact := ProjectCompactTree(tree)
	if err := compact.Validate(); err != nil {
		t.Fatalf("compact view must validate: %v", err)
	}
	var walkCompact func(n *protocol.ReadNode)
	walkCompact = func(n *protocol.ReadNode) {
		switch n.Bounds.Kind {
		case protocol.GeometryKnown:
			if n.Role != protocol.RoleRoot && n.Role != protocol.RoleScroll {
				t.Fatalf("compact rectangle on non-container role %s: %+v", n.Role, n)
			}
		case protocol.GeometryHidden:
			if n.Role == protocol.RoleRoot || n.Role == protocol.RoleScroll {
				t.Fatalf("compact container %s has hidden bounds", n.Ref)
			}
		case protocol.GeometryUnknown:
		default:
			t.Fatalf("invalid compact geometry kind for %s: %+v", n.Ref, n)
		}
		for _, child := range n.Children {
			walkCompact(child)
		}
	}
	walkCompact(compact.Root)

	// The detailed view never hides geometry and never delivers a point.
	detailed := ProjectDetailedTree(tree)
	if err := detailed.Validate(); err != nil {
		t.Fatalf("detailed view must validate: %v", err)
	}
	var walkDetailed func(n *protocol.ReadNode)
	walkDetailed = func(n *protocol.ReadNode) {
		if n.Bounds.Kind != protocol.GeometryKnown && n.Bounds.Kind != protocol.GeometryUnknown {
			t.Fatalf("detailed view geometry for %s = %v, want rectangle or null",
				n.Ref, n.Bounds.Kind)
		}
		for _, child := range n.Children {
			walkDetailed(child)
		}
	}
	walkDetailed(detailed.Root)
}
