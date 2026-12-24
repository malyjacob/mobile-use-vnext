package observation

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestTinyPassiveTextChange(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
		want  bool
	}{
		{"one", 1, true}, {"two", 2, true}, {"three", 3, false}, {"none", 0, false}, {"clipped", 1, true},
		{"button", 1, false}, {"hoisted", 1, false}, {"context", 1, false}, {"unknown", 1, false}, {"duplicate", 1, false}, {"missing", 1, false}, {"nonleaf", 1, false}, {"exactly five", 1, false}, {"topology", 1, false}, {"value", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			makePair := func(after bool) (*protocol.ReadTree, *protocol.Tree) {
				root := &protocol.ReadNode{Ref: "n1", Role: protocol.RoleRoot, Bounds: readRect(0, 0, 100, 100)}
				full := visualTree(100, 100)
				for i := 0; i < tc.count; i++ {
					ref := []string{"n2", "n3", "n4"}[i]
					label := "old"
					if after {
						label = "new"
						ref = []string{"n6", "n7", "n8"}[i]
					}
					leaf := &protocol.ReadNode{Ref: ref, Role: protocol.RoleText, Label: []string{label}, Bounds: protocol.HiddenBounds()}
					node := nodeT(ref, protocol.RoleText, rectT(0, 0, 49, 10), label)
					if after {
						switch tc.name {
						case "button":
							leaf.Actions = []protocol.Action{protocol.ActionTap}
						case "hoisted":
							node.Role = protocol.RoleButton
						case "context":
							leaf.Context = true
						case "unknown":
							node.Bounds = nil
						case "duplicate":
							full.Root.Children = append(full.Root.Children, node.Clone())
						case "missing":
							node.Ref = "n9"
						case "nonleaf":
							node.Children = []*protocol.Node{plainT("n10", protocol.RoleImage)}
						case "exactly five":
							node.Bounds.Right = 50
						case "clipped":
							node.Bounds.Left = -100
						case "topology":
							leaf.Children = []*protocol.ReadNode{{Role: protocol.RoleText}}
						case "value":
							leaf.Value = &label
						}
					}
					full.Root.Children = append(full.Root.Children, node)
					root.Children = append(root.Children, leaf)
				}
				return &protocol.ReadTree{Root: root}, full
			}
			a, p := makePair(false)
			b, q := makePair(true)
			if TinyPassiveTextChange(a, b, p, q, 100, 100) != tc.want || TinyPassiveTextChange(b, a, q, p, 100, 100) != tc.want {
				t.Fatal("incorrect passive text gate")
			}
		})
	}
}
