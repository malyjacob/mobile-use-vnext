package observation

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

// Synthetic 455x690 card. The cover and control share a wrapper, and the
// last caption is a title outside the cover. Repeated text is intentional.
type cardFixture struct {
	tree                                                         *protocol.Tree
	parent, wrapper, image, control, first, second, third, title *protocol.Node
}

func newCardFixture() *cardFixture {
	c := &cardFixture{
		parent:  actionNodeT("n2", protocol.RoleView, rectT(100, 100, 555, 790), protocol.ActionTap),
		wrapper: nodeT("n3", protocol.RoleGroup, rectT(100, 100, 555, 555)),
		image:   nodeT("n4", protocol.RoleImage, rectT(100, 100, 555, 555)),
		first:   nodeT("n5", protocol.RoleText, rectT(120, 120, 195, 155), "28"),
		second:  nodeT("n6", protocol.RoleText, rectT(120, 155, 320, 185), "推荐"),
		third:   nodeT("n7", protocol.RoleText, rectT(220, 470, 340, 510), "推荐"),
		control: actionNodeT("n8", protocol.RoleView, rectT(457, 457, 541, 541), protocol.ActionTap),
		title:   nodeT("n9", protocol.RoleText, rectT(100, 570, 555, 711), "城市漫步"),
	}
	c.wrapper.Children = []*protocol.Node{c.image, c.first, c.second, c.third, c.control}
	inner := nodeT("n10", protocol.RoleView, rectT(100, 100, 555, 555))
	inner.Children = []*protocol.Node{c.wrapper}
	c.parent.Children = []*protocol.Node{inner, c.title}
	c.tree = rootT(c.parent)
	c.tree.Root.Bounds = rectT(0, 0, 1080, 2400)
	return c
}

func TestCompactCardTextPreservesTargets(t *testing.T) {
	for _, left := range []bool{false, true} {
		c := newCardFixture()
		if left {
			c.control.Bounds = rectT(114, 457, 198, 541)
			c.title.Bounds.Bottom -= 14
		}
		before := mustJSON(c.tree)
		compact := ProjectCompactTree(c.tree)
		node := compact.Root.Children[0]
		if node.Ref != "n2" || node.Role != protocol.RoleButton || !equalStrings(node.Label,
			[]string{"28", "推荐", "推荐", "城市漫步"}) || len(node.Children) != 1 {
			t.Fatalf("unexpected card: %+v", node)
		}
		child := node.Children[0]
		if child.Ref != "n8" || child.Role != protocol.RoleView || len(child.Label) != 0 || len(child.Children) != 0 {
			t.Fatalf("child lost its own definition: %+v", child)
		}
		for _, target := range []*protocol.ReadNode{node, child} {
			if target.Bounds != protocol.HiddenBounds() || !equalActions(target.Actions, []protocol.Action{protocol.ActionTap}) ||
				target.TapConfidence != protocol.TapNative || Folded(c.tree, compact, target.Ref) {
				t.Fatalf("changed tap, geometry or crop for %s", target.Ref)
			}
		}
		if crop, folded := PreviewCrop(c.tree, compact, c.parent); folded || crop != *c.parent.Bounds {
			t.Fatal("card with independent child cannot be a folded leaf")
		}
		body, ok := treetext.EncodeFull("O1_1", compact)
		if !ok || !strings.Contains(body, "\n n2 button \"28\" \"推荐\" \"推荐\" \"城市漫步\"\n  n8 tap\nend tree\n") {
			t.Fatalf("unexpected card rows: %q", body)
		}
		detailed := ProjectDetailedTree(c.tree)
		for _, leaf := range []*protocol.Node{c.image, c.first, c.second, c.third, c.title, c.control} {
			got := childOf(t, detailed.Root, leaf.Ref)
			if got == nil || got.Bounds != protocol.KnownBounds(*leaf.Bounds) || !equalStrings(got.Label, leaf.Label) {
				t.Fatalf("detailed source for %s lost", leaf.Ref)
			}
		}
		if before == nil || !bytes.Equal(before, mustJSON(c.tree)) {
			t.Fatal("projection mutated source")
		}
	}
}

func TestCompactCardProtectedShapes(t *testing.T) {
	// For each valid counterexample, keep the original five direct children
	// after flattening and pruning. Compare both wire formats with an explicit
	// equivalent layout lacking the cover.
	for name, change := range map[string]func(*cardFixture){
		"sliver action": func(c *cardFixture) {
			c.wrapper.Children = append(c.wrapper.Children,
				actionNodeT("n11", protocol.RoleView, rectT(110, 110, 114, 154), protocol.ActionTap))
		},
		"shared toolbar": func(c *cardFixture) {
			bar := nodeT("n11", protocol.RoleView, rectT(200, 450, 550, 550))
			bar.Children = []*protocol.Node{c.third, c.control}
			c.wrapper.Children = append(c.wrapper.Children[:3], bar)
		},
		"title action": func(c *cardFixture) {
			c.wrapper.Children = c.wrapper.Children[:4]
			c.parent.Children = []*protocol.Node{c.parent.Children[0], c.control, c.title}
			c.control.Bounds = rectT(457, 570, 541, 654)
			c.title.Bounds.Right = 450
		},
		"decorative child of control": func(c *cardFixture) {
			c.control.Children = []*protocol.Node{nodeT("n11", protocol.RoleImage, rectT(480, 480, 500, 500))}
		},
		"two covers": func(c *cardFixture) {
			c.wrapper.Children = append(c.wrapper.Children, nodeT("n11", protocol.RoleImage, c.image.Bounds))
		},
		"extra image outside cover": func(c *cardFixture) {
			c.parent.Children = append(c.parent.Children, nodeT("n11", protocol.RoleImage, c.title.Bounds))
		},
		"caption crosses corner by one": func(c *cardFixture) { c.third.Bounds.Right = 443 },
		"short title":                   func(c *cardFixture) { c.title.Bounds.Bottom = 592 },
	} {
		t.Run(name, func(t *testing.T) {
			c := newCardFixture()
			change(c)
			got := ProjectCompactTree(c.tree)
			c.parent.Children = []*protocol.Node{c.first, c.second, c.third, c.control, c.title}
			want := ProjectCompactTree(c.tree)
			a, ok := treetext.EncodeFull("O1_1", got)
			b, otherOK := treetext.EncodeFull("O1_1", want)
			if !ok || !otherOK || a != b || len(want.Root.Children[0].Children) != 5 ||
				!ReadEqual(got, want) || !bytes.Equal(mustJSON(got), mustJSON(want)) {
				t.Fatalf("counterexample changed\n%s\nwant\n%s", a, b)
			}
		})
	}
}

func TestCompactCardSourceBudget(t *testing.T) {
	for _, count := range []int{32, 33, 4000} {
		c := newCardFixture()
		for i := 10; i <= count; i++ {
			c.wrapper.Children = append(c.wrapper.Children, nodeT(fmt.Sprintf("n%d", i+1), protocol.RoleImage, rectT(200, 200, 210, 210)))
		}
		if promoted := ProjectCompactTree(c.tree).Root.Children[0].Role == protocol.RoleButton; promoted != (count == 32) {
			t.Fatalf("%d nodes: promoted=%t", count, promoted)
		}
		if count > 32 {
			// The wrapper cannot fit. No child below it should be visited.
			p := cardProof{card: *c.parent.Bounds, remaining: cardSourceLimit - 1, seen: make(map[string]bool)}
			if _, ok := p.check(c.parent, p.card, true); ok || len(p.seen) != 2 {
				t.Fatalf("visited %d source nodes before rejecting oversized wrapper", len(p.seen))
			}
		}
	}

	tree := rootT()
	tree.Root.Bounds = rectT(0, 0, 8000, 8000)
	for i := range 100 {
		c := newCardFixture()
		ref := 2 + 9*i
		var place func(*protocol.Node)
		place = func(n *protocol.Node) {
			n.Ref = fmt.Sprintf("n%d", ref)
			ref++
			n.Bounds.Left += (i % 10) * 700
			n.Bounds.Right += (i % 10) * 700
			n.Bounds.Top += (i / 10) * 750
			n.Bounds.Bottom += (i / 10) * 750
			for _, child := range n.Children {
				place(child)
			}
		}
		place(c.parent)
		tree.Root.Children = append(tree.Root.Children, c.parent)
	}
	got := ProjectCompactTree(tree)
	if len(got.Root.Children) != 100 || got.Validate() != nil {
		t.Fatal("multi-card tree lost nodes or duplicated refs")
	}
	for _, node := range got.Root.Children {
		if node.Role != protocol.RoleButton || len(node.Children) != 1 {
			t.Fatal("source budget leaked between independent cards")
		}
	}
}

func TestCompactCardGeometry(t *testing.T) {
	half := func(c *cardFixture) {
		c.image.Bounds.Bottom = 445
		c.control.Bounds = rectT(457, 359, 541, 443)
		c.third.Bounds = rectT(220, 370, 340, 410)
	}
	for _, tc := range []struct {
		name   string
		ok     bool
		change func(*cardFixture)
	}{
		{"quarter screen", true, func(c *cardFixture) { c.tree.Root.Bounds = rectT(0, 0, 910, 1380) }},
		{"over quarter", false, func(c *cardFixture) { c.tree.Root.Bounds = rectT(0, 0, 909, 1380) }},
		{"screen edge", false, func(c *cardFixture) { c.tree.Root.Bounds.Left = c.parent.Bounds.Left }},
		{"unknown screen", false, func(c *cardFixture) { c.tree.Root.Bounds = nil }},
		{"area overflow", false, func(c *cardFixture) { c.tree.Root.Bounds = rectT(0, 0, 1<<40, 1<<40) }},
		{"cover half", true, half},
		{"cover too short", false, func(c *cardFixture) { half(c); c.image.Bounds.Bottom-- }},
		{"cover inset", false, func(c *cardFixture) { c.image.Bounds.Left++ }},
		{"control at corner limits", true, func(c *cardFixture) { c.control.Bounds.Left, c.control.Bounds.Top = 442, 442 }},
		{"outside corner left", false, func(c *cardFixture) { c.control.Bounds.Left = 441 }},
		{"outside corner top", false, func(c *cardFixture) { c.control.Bounds.Top = 441 }},
		{"control on edge", false, func(c *cardFixture) { c.control.Bounds.Bottom = 555 }},
		{"control out of parent", false, func(c *cardFixture) { c.control.Bounds.Bottom = 556 }},
		{"title h equals control h", true, func(c *cardFixture) { c.title.Bounds = rectT(100, 555, 555, 639) }},
		{"title one short", false, func(c *cardFixture) { c.title.Bounds = rectT(100, 555, 555, 638) }},
		{"title crosses cover", false, func(c *cardFixture) { c.title.Bounds.Top = 554 }},
		{"title touches edge", true, func(c *cardFixture) { c.title.Bounds.Bottom = 790 }},
		{"caption touches corner", true, func(c *cardFixture) { c.third.Bounds.Right = 442 }},
		{"captions overlap", false, func(c *cardFixture) { c.first.Bounds.Bottom = 156 }},
		{"degenerate caption", false, func(c *cardFixture) { c.first.Bounds.Bottom = 120 }},
		{"unknown image", false, func(c *cardFixture) { c.image.Bounds = nil }},
		{"outside direct parent", false, func(c *cardFixture) { c.wrapper.Bounds.Left++ }},
		{"title first", false, func(c *cardFixture) { c.parent.Children[0], c.parent.Children[1] = c.title, c.parent.Children[0] }},
		{"two titles", false, func(c *cardFixture) {
			c.wrapper.Children = []*protocol.Node{c.image, c.first, c.second, c.control}
			c.third.Bounds = rectT(120, 720, 400, 785)
			c.parent.Children = append(c.parent.Children, c.third)
		}},
		{"one caption", true, func(c *cardFixture) { c.wrapper.Children = []*protocol.Node{c.image, c.first, c.control} }},
		{"title only", false, func(c *cardFixture) { c.wrapper.Children = []*protocol.Node{c.image, c.control} }},
		{"many comments", false, func(c *cardFixture) {
			for i := range 24 {
				c.wrapper.Children = append(c.wrapper.Children,
					nodeT(fmt.Sprintf("n%d", 11+i), protocol.RoleText, rectT(120, 190+10*i, 300, 200+10*i), "comment"))
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCardFixture()
			tc.change(c)
			if promoted := ProjectCompactTree(c.tree).Root.Children[0].Role == protocol.RoleButton; promoted != tc.ok {
				t.Fatalf("promoted=%t, want %t", promoted, tc.ok)
			}
		})
	}
}

func TestCompactCardRequiresTwoNativeViews(t *testing.T) {
	for name, change := range map[string]func(*protocol.Node){
		"label":      func(n *protocol.Node) { n.Label = []string{"own"} },
		"hint":       func(n *protocol.Node) { n.Hint = readString("own") },
		"value":      func(n *protocol.Node) { n.Value = readString("") },
		"id":         func(n *protocol.Node) { n.Resource = readString("app:id/test") },
		"context":    func(n *protocol.Node) { n.Context = true },
		"disabled":   func(n *protocol.Node) { n.Enabled = readBool(false) },
		"unknown":    func(n *protocol.Node) { n.Checked = nil },
		"selected":   func(n *protocol.Node) { n.Selected = readBool(true) },
		"role":       func(n *protocol.Node) { n.Role = protocol.RoleInput },
		"axis":       func(n *protocol.Node) { n.Axis = protocol.AxisY },
		"no action":  func(n *protocol.Node) { n.Actions = nil },
		"long press": func(n *protocol.Node) { n.Actions = append(n.Actions, protocol.ActionLongPress) },
		"inferred":   func(n *protocol.Node) { n.TapConfidence = protocol.TapInferred },
		"declared":   func(n *protocol.Node) { n.TapConfidence = protocol.TapDeclared },
	} {
		t.Run(name, func(t *testing.T) {
			for _, parent := range []bool{true, false} {
				c := newCardFixture()
				target := c.control
				if parent {
					target = c.parent
				}
				change(target)
				got := ProjectCompactTree(c.tree).Root
				if childOf(t, got, c.first.Ref) == nil {
					t.Fatalf("absorbed text with invalid %s", target.Ref)
				}
			}
		})
	}
}

func TestCompactCardRequiresMatchingSource(t *testing.T) {
	for name, change := range map[string]func(*cardFixture){
		"second nested target": func(c *cardFixture) {
			c.wrapper.Children = append(c.wrapper.Children, actionNodeT("n11", protocol.RoleView, rectT(200, 200, 290, 290), protocol.ActionTap))
		},
		"missing action ref": func(c *cardFixture) { c.control.Ref = "n11" },
		"reordered text":     func(c *cardFixture) { c.second.Ref, c.third.Ref = c.third.Ref, c.second.Ref },
		"wrong label":        func(c *cardFixture) { c.third.Label[0] = "other" },
		"multipart":          func(c *cardFixture) { c.third.Label = append(c.third.Label, "extra") },
		"duplicate":          func(c *cardFixture) { c.image.Ref = c.control.Ref },
		"nil":                func(c *cardFixture) { c.parent.Children = append(c.parent.Children, nil) },
		"empty wrapper": func(c *cardFixture) {
			c.parent.Children = append(c.parent.Children, nodeT("n11", protocol.RoleView, c.title.Bounds))
		},
		"unknown wrapper field": func(c *cardFixture) { c.wrapper.Focused = nil },
		"input":                 func(c *cardFixture) { c.first.Role = protocol.RoleInput },
		"scroll":                func(c *cardFixture) { c.wrapper.Role = protocol.RoleScroll },
		"described image":       func(c *cardFixture) { c.image.Label = []string{"not decoration"} },
	} {
		t.Run(name, func(t *testing.T) {
			c := newCardFixture()
			screen := newCompactProjection(c.tree.Root)
			// Use an independent unpromoted projection so that even evidence
			// missing from the compact tree is checked against the source.
			other := newCardFixture()
			other.wrapper.Children = other.wrapper.Children[1:]
			out := ProjectCompactTree(other.tree).Root.Children[0]
			if _, child := compactCardText(c.parent, out, screen); child == nil {
				t.Fatal("fixture starts with inconsistent references")
			}
			change(c)
			if _, child := compactCardText(c.parent, out, screen); child != nil {
				t.Fatal("accepted inconsistent full source")
			}
		})
	}
}

func TestCompactCardReplayAndVisual(t *testing.T) {
	c := newCardFixture()
	base := ProjectCompactTree(c.tree)
	for _, caption := range []bool{true, false} {
		next := newCardFixture()
		if caption {
			next.first.Label[0] = "29"
		} else {
			next.title.Label[0] = "新标题"
		}
		changed := ProjectCompactTree(next.tree)
		if TinyPassiveTextChange(base, changed, c.tree, next.tree, 1080, 2400) {
			t.Fatal("button label changes do not qualify for passive text comparison")
		}
		d := mustReadRoundTrip(t, mustReadDelta(t, "O1_1", base, changed))
		if len(d.Updates) != 1 || d.Updates[0].Ref != "n2" || len(d.Children) != 0 {
			t.Fatal("expected exactly one parent update")
		}
		mustReadApplyEqual(t, base, d, changed)
	}
	next := newCardFixture()
	var shift func(*protocol.Node)
	shift = func(n *protocol.Node) {
		n.Bounds.Left += 5
		n.Bounds.Right += 5
		for _, child := range n.Children {
			shift(child)
		}
	}
	shift(next.parent)
	moved := ProjectCompactTree(next.tree)
	empty := mustReadDelta(t, "O1_1", base, moved)
	if !empty.IsEmpty() || EqualPublicTreeContent(c.tree, next.tree) {
		t.Fatal("ordinary motion changes only detailed geometry")
	}
	mustReadApplyEqual(t, base, empty, moved)
	next.control.Bounds.Left -= 20
	if _, err := ReadDiff("O1_1", base, ProjectCompactTree(next.tree)); err == nil {
		t.Fatal("same-ref role flip must reject this baseline")
	}
	next.wrapper.Children = next.wrapper.Children[:4]
	without := ProjectCompactTree(next.tree)
	if !Folded(next.tree, without, "n2") {
		t.Fatal("without the control the original text-only path folds the parent")
	}
	for _, pair := range [][2]*protocol.ReadTree{{base, without}, {without, base}} {
		d := mustReadRoundTrip(t, mustReadDelta(t, "O1_1", pair[0], pair[1]))
		if len(d.Updates) != 0 || len(d.Children) != 1 {
			t.Fatal("control appearance only changes the card's child list")
		}
		mustReadApplyEqual(t, pair[0], d, pair[1])
	}
}
