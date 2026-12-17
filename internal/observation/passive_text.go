package observation

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

type textPair struct{ before, after string }

// TinyPassiveTextChange allows a comparison, never a mask. Resolve each
// changed compact leaf in its own full tree: projections may hide siblings.
func TinyPassiveTextChange(a, b *protocol.ReadTree, prev, next *protocol.Tree, width, height int) bool {
	if a == nil || b == nil || a.Root == nil || b.Root == nil || a.View != b.View || width <= 0 || height <= 0 || width > 16384 || height > 16384 {
		return false
	}
	if readTreeHasChain(a.Root) || readTreeHasChain(b.Root) {
		a, b = UnpackTree(a), UnpackTree(b)
	}
	var changes []textPair
	if !compareReadNodes(a.Root, b.Root, false, &changes) || len(changes) == 0 {
		return false
	}
	for _, p := range changes {
		if !tinyTextLeaf(prev, p.before, width, height) || !tinyTextLeaf(next, p.after, width, height) {
			return false
		}
	}
	return true
}

func tinyTextLeaf(tree *protocol.Tree, ref string, w, h int) bool {
	if tree == nil || ref == "" {
		return false
	}
	var leaf *protocol.Node
	var unique func(*protocol.Node) bool
	unique = func(n *protocol.Node) bool {
		if n == nil {
			return true
		}
		if n.Ref == ref {
			if leaf != nil {
				return false
			}
			leaf = n
		}
		for _, child := range n.Children {
			if !unique(child) {
				return false
			}
		}
		return true
	}
	if !unique(tree.Root) || leaf == nil || leaf.Bounds == nil || leaf.Role != protocol.RoleText || leaf.Context || len(leaf.Actions) != 0 || hasNonNilChild(leaf) {
		return false
	}
	rect, ok := compactRect(*leaf.Bounds, compactProjection{screenKnown: true, screen: protocol.Bounds{Right: w, Bottom: h}})
	return ok && rectArea(rect)*20 < int64(w)*int64(h)
}
