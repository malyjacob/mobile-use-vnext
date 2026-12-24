package observation

import (
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

func TestCompactResourceSegments(t *testing.T) {
	for _, tc := range []struct {
		label []string
		hint  *string
		omit  bool
	}{
		{[]string{"28", "03:42", "3分42秒", "¥99.00", "99元起", "256.9亿", "９８％", "▶"}, nil, false},
		{[]string{"iPhone 15 Pro", "第3集", " ", "！", "ن١", "abc２"}, nil, false},
		{[]string{"9.0亿", "宝藏"}, nil, true},
		{[]string{"iPhone", "15 Pro"}, nil, true},
		{[]string{"περίπατος"}, nil, true},
		{nil, readString("搜索"), true},
		{nil, readString("搜索1"), false},
		{nil, nil, false},
		{[]string{strings.Repeat("名", 250) + "1"}, nil, true},
		{[]string{strings.Repeat("!", 250) + "名"}, nil, false},
	} {
		n := actionNodeT("n2", protocol.RoleView, rectT(0, 0, 50, 50), protocol.ActionTap)
		n.Resource, n.Value, n.Label, n.Hint = readString("app:id/open:5"), readString("上海"), tc.label, tc.hint
		got := ProjectCompactTree(rootT(n)).Root.Children[0]
		if (got.Resource == nil) != tc.omit || got.Resource != nil && *got.Resource != "open" ||
			*n.Resource != "app:id/open:5" || *got.Value != "上海" {
			t.Fatalf("segment evidence %+v: resource omitted=%t", tc, got.Resource == nil)
		}
	}
}

func TestCompactResourceAfterHoist(t *testing.T) {
	for _, tc := range []struct {
		text, source string
		want         *string
	}{
		{"28", "app:id/number", readString("number")},
		{"28", "1:2:3", readString("3")},
		{"搜索", "app:id/number", nil},
		{"搜索", "", readString("")},
	} {
		shell := actionNodeT("n2", protocol.RoleView, rectT(0, 0, 50, 50), protocol.ActionTap)
		shell.Resource = &tc.source
		shell.Children = []*protocol.Node{nodeT("n3", protocol.RoleText, shell.Bounds, tc.text)}
		got := ProjectCompactTree(rootT(shell)).Root.Children[0]
		if got.Role != protocol.RoleButton || len(got.Children) != 0 ||
			!equalStrings(got.Label, []string{tc.text}) || !equalOptionalString(got.Resource, tc.want) {
			t.Fatalf("hoisted %q from %q: %+v", tc.text, tc.source, got)
		}
	}
}

func TestCompactResourceActionBoundary(t *testing.T) {
	for _, action := range []protocol.Action{protocol.ActionTap, protocol.ActionLongPress, protocol.ActionSwipe, protocol.ActionText} {
		outer := actionNodeT("n2", protocol.RoleView, rectT(0, 0, 200, 200), protocol.ActionTap)
		inner := actionNodeT("n3", protocol.RoleView, outer.Bounds, action)
		outer.Resource, inner.Resource = readString("app:id/outer"), readString("app:id/inner")
		bridge := nodeT("n4", protocol.RoleGroup, outer.Bounds)
		bridge.Selected = readBool(true)
		passive := nodeT("n5", protocol.RoleText, outer.Bounds, "城市漫步")
		passive.Selected = readBool(true)
		button := actionNodeT("n6", protocol.RoleButton, outer.Bounds, protocol.ActionTap)
		button.Label, button.Resource = []string{"操作"}, readString("app:id/action")
		bridge.Children = []*protocol.Node{passive}
		inner.Children, outer.Children = []*protocol.Node{bridge, button}, []*protocol.Node{inner}
		got := ProjectCompactTree(rootT(outer)).Root.Children[0]
		if got.Resource == nil || *got.Resource != "outer" || got.Children[0].Resource != nil ||
			childOf(t, got, "n6").Resource != nil {
			t.Fatalf("%s did not isolate two targets", action)
		}
		passive.Label = []string{"03:42"}
		peer := nodeT("n7", protocol.RoleText, outer.Bounds, "城市漫步")
		outer.Children = []*protocol.Node{peer, inner}
		got = ProjectCompactTree(rootT(outer)).Root.Children[0]
		if got.Resource != nil || !equalOptionalString(childOf(t, got, "n3").Resource, readString("inner")) ||
			childOf(t, got, "n6").Resource != nil {
			t.Fatalf("%s propagated across siblings or skipped descendant", action)
		}
	}
}

func TestCompactResourceOmissionNeverRewritesStructure(t *testing.T) {
	card := newCardFixture()
	card.parent.Resource = readString("app:id/card")
	wrapper := nodeT("n11", protocol.RoleGroup, rectT(0, 800, 200, 850))
	wrapper.Resource = readString("app:id/container")
	wrapper.Children = []*protocol.Node{nodeT("n12", protocol.RoleText, wrapper.Bounds, "名称")}
	shell := actionNodeT("n13", protocol.RoleView, wrapper.Bounds, protocol.ActionTap)
	shell.Children = []*protocol.Node{nodeT("n14", protocol.RoleText, wrapper.Bounds, "搜索")}
	shell.Children[0].Resource = readString("app:id/text")
	card.tree.Root.Children = append(card.tree.Root.Children, wrapper, shell)
	compact := ProjectCompactTree(card.tree)
	for _, ref := range []string{"n2", "n11", "n14"} {
		if n := childOf(t, compact.Root, ref); n == nil || n.Resource != nil {
			t.Fatalf("failed to omit name or removed %s", ref)
		}
	}
	requireImmediateRefs(t, compact.Root, "n2", "n11", "n13")
	requireImmediateRefs(t, compact.Root.Children[0], "n5", "n6", "n7", "n8", "n9")
	requireImmediateRefs(t, compact.Root.Children[1], "n12")
	requireImmediateRefs(t, compact.Root.Children[2], "n14")
	// Compare with the same projection immediately before the final pass.
	// No pure-text shells are eligible here, so this is the old name policy.
	prior := *compact
	prior.Root = projectCompactNodes(card.tree.Root, newCompactProjection(card.tree.Root), nil)[0]
	for _, ref := range []string{"n2", "n11", "n14"} {
		n := childOf(t, prior.Root, ref)
		if n == nil || n.Resource == nil {
			t.Fatalf("lost resource too early on %s", ref)
		}
		n.Resource = nil
	}
	if !ReadEqual(&prior, compact) || readWireText(t, &prior) != readWireText(t, compact) {
		t.Fatal("omitting resource changed another field or edge")
	}
}

func resourceCardTree(text, resource string) *protocol.Tree {
	card := actionNodeT("n2", protocol.RoleView, rectT(20, 20, 180, 200), protocol.ActionTap)
	card.Resource = &resource
	caption := nodeT("n3", protocol.RoleText, rectT(20, 20, 80, 40), text)
	action := actionNodeT("n4", protocol.RoleButton, rectT(20, 80, 100, 130), protocol.ActionTap)
	action.Label = []string{"操作"}
	card.Children = []*protocol.Node{caption, action}
	return rootT(card)
}

func TestCompactResourceReplay(t *testing.T) {
	digits := resourceCardTree("03:42", "app:id/inner")
	words := resourceCardTree("城市漫步", "app:id/inner")
	zero := resourceCardTree("城市漫步", "")
	base, named, empty := ProjectCompactTree(digits), ProjectCompactTree(words), ProjectCompactTree(zero)
	for _, tc := range []struct {
		from, to *protocol.ReadTree
		want     *string
	}{
		{base, named, nil},
		{named, base, readString("inner")},
		{named, empty, readString("")},
		{empty, named, nil},
	} {
		delta := mustReadRoundTrip(t, mustReadDelta(t, "O100_1", tc.from, tc.to))
		if len(delta.Updates) == 0 || delta.Updates[0].Ref != "n2" ||
			!equalOptionalString(delta.Updates[0].Resource, tc.want) || len(delta.Children) != 0 {
			t.Fatal("resource removal, short name or explicit empty string lost")
		}
		body, ok := treetext.EncodeDelta("O100_2", delta)
		if !ok || strings.Contains(body, " resource=") != (tc.want != nil) {
			t.Fatal("resource text column disagrees with JSON")
		}
		mustReadApplyEqual(t, tc.from, delta, tc.to)
	}
	restore := ProjectCompactTree(resourceCardTree("03:43", "app:id/inner"))
	delta := mustReadDelta(t, "O100_1", base, restore)
	if len(delta.Updates) != 1 || delta.Updates[0].Ref != "n3" {
		t.Fatal("same-baseline recovery must not repeat the original name")
	}
	mustReadApplyEqual(t, base, delta, restore)
	start := ProjectCompactTree(rootT())
	for _, target := range []*protocol.ReadTree{base, named, empty} {
		delta := mustReadRoundTrip(t, mustReadDelta(t, "O100_3", start, target))
		mustReadApplyEqual(t, start, delta, target)
	}
}

func TestCompactResourceComparison(t *testing.T) {
	before := resourceCardTree("城市漫步", "app:id/inner")
	after := resourceCardTree("城市漫步", "app:id/other")
	a, b := ProjectCompactTree(before), ProjectCompactTree(after)
	if !EqualCompactContent(a, b) || EqualPublicTreeContent(before, after) ||
		!equalOptionalString(ProjectDetailedTree(after).Root.Children[0].Resource, readString("app:id/other")) {
		t.Fatal("a hidden name change should remain visible only in the detailed tree")
	}
	digits := resourceCardTree("03:42", "app:id/inner")
	d := ProjectCompactTree(digits)
	if TinyPassiveTextChange(a, d, before, digits, 400, 800) {
		t.Fatal("resource visibility is a separate change")
	}
	next := resourceCardTree("03:43", "app:id/inner")
	e := ProjectCompactTree(next)
	if !TinyPassiveTextChange(d, e, digits, next, 400, 800) {
		t.Fatal("time-only change should retain passive text eligibility")
	}
	old := *d
	old.Root = projectCompactNodes(digits.Root, newCompactProjection(digits.Root), nil)[0]
	body, ok := treetext.EncodeFull("O100_1", d)
	original, originalOK := treetext.EncodeFull("O100_1", &old)
	if !ok || !originalOK || body != original || readWireText(t, d) != readWireText(t, &old) {
		t.Fatal("unchanged resource policy must leave both wire encodings unchanged")
	}
}
