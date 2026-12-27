package observation

import (
	"fmt"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func contextGroupT(ref string, children ...*protocol.Node) *protocol.Node {
	n := group(ref, protocol.RoleGroup, children...)
	n.Context = true
	return n
}

func TestCompactContextChainAndGuards(t *testing.T) {
	chain := leaf("n5622", protocol.RoleButton, "result")
	for i := 5621; i >= 5610; i-- {
		chain = contextGroupT(fmt.Sprintf("n%d", i), chain)
	}
	known := contextGroupT("n2")
	known.Selected = readBool(false)
	bounded := contextGroupT("n3")
	bounded.Bounds = rectT(0, 0, 30, 30)
	labeled := contextGroupT("n4")
	labeled.Label = []string{"group"}
	empty := contextGroupT("n5", contextGroupT("n6"))
	compact := ProjectCompactTree(rootT(known, chain, bounded, empty, labeled))
	requireImmediateRefs(t, compact.Root, "n2", "n5622", "n3", "n4")
}

func TestCompactContextFolding(t *testing.T) {
	button := actionNodeT("n2", protocol.RoleView, rectT(0, 0, 300, 100), protocol.ActionTap)
	text := nodeT("n5", protocol.RoleText, rectT(0, 0, 200, 80), "title")
	inner := contextGroupT("n4", text, nodeT("n6", protocol.RoleImage, rectT(0, 0, 20, 20)))
	button.Children = []*protocol.Node{contextGroupT("n3", inner)}
	tree := rootT(button, contextGroupT("n7"), leaf("n8", protocol.RoleText, "after"))
	single := ProjectCompactTree(tree)
	requireImmediateRefs(t, single.Root, "n2", "n8")
	requireImmediateRefs(t, single.Root.Children[0], "n5")
	if single.Root.Children[0].Role != protocol.RoleView {
		t.Fatal("fold triggered text hoisting")
	}
	detailed := ProjectDetailedTree(tree)
	requireImmediateRefs(t, detailed.Root, "n2", "n7", "n8")
	requireImmediateRefs(t, childOf(t, detailed.Root, "n3"), "n4")
	requireImmediateRefs(t, childOf(t, detailed.Root, "n4"), "n5", "n6")

	inner.Children = append(inner.Children, leaf("n9", protocol.RoleText, "author"))
	multiple := ProjectCompactTree(tree)
	requireImmediateRefs(t, multiple.Root.Children[0], "n4")
	requireImmediateRefs(t, childOf(t, multiple.Root, "n4"), "n5", "n9")
	for _, pair := range [][2]*protocol.ReadTree{{single, multiple}, {multiple, single}} {
		delta, err := ReadDiff("O1", pair[0], pair[1])
		if err != nil {
			t.Fatal(err)
		}
		mustReadApplyEqual(t, pair[0], mustReadRoundTrip(t, delta), pair[1])
	}
}
