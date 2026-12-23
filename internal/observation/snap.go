package observation

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

type cropEntry struct {
	Ref  string          `json:"ref"`
	Crop protocol.Bounds `json:"crop"`
}

// visitCrops indexes only final compact leaves, then walks the full tree once
// in preorder. On reaching a folded leaf the walk switches to accumulating
// content for that leaf. These subtrees are disjoint, including when an
// intermediate hoisted leaf was itself pruned. No per-ancestor slices survive.
// The returned count covers both walks, including each absorbed descendant.
func visitCrops(tree *protocol.Tree, compact *protocol.ReadTree, visit func(string, protocol.Bounds)) (visited int) {
	if tree == nil || tree.Root == nil || compact == nil {
		return
	}
	screen := newCompactProjection(tree.Root)
	if !screen.screenKnown {
		return
	}
	leaves := map[string]bool{}
	var index func(*protocol.ReadNode)
	index = func(n *protocol.ReadNode) {
		if n == nil {
			return
		}
		visited++
		if len(n.Children) == 0 {
			leaves[n.Ref] = true
		}
		for _, c := range n.Children {
			index(c)
		}
	}
	index(compact.Root)
	var walk func(*protocol.Node)
	walk = func(n *protocol.Node) {
		if n == nil {
			return
		}
		visited++
		if leaves[n.Ref] && !n.Context && n.Bounds != nil && hasNonNilChild(n) {
			if base, ok := compactRect(*n.Bounds, screen); ok {
				crop, count := foldedCrop(n, base, screen)
				visited += count
				if crop != base {
					visit(n.Ref, crop)
				}
			}
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(tree.Root)
	return visited
}

func foldedCrop(n *protocol.Node, base protocol.Bounds, screen compactProjection) (protocol.Bounds, int) {
	crop := base
	visited := 0
	dx, dy := base.Width()/10, base.Height()/10
	var collect func(*protocol.Node)
	collect = func(child *protocol.Node) {
		if child == nil {
			return
		}
		visited++
		if !child.Context && child.Bounds != nil && (len(child.Label) > 0 || child.Role == protocol.RoleImage || child.Value != nil || child.Hint != nil) {
			b, ok := compactRect(*child.Bounds, screen)
			// Compare every candidate with the unmodified visible parent. Reject an
			// oversize candidate in full, even if just one of its edges is out.
			if ok && b.Left < base.Right && b.Right > base.Left && b.Top < base.Bottom && b.Bottom > base.Top &&
				base.Left-b.Left <= dx && b.Right-base.Right <= dx && base.Top-b.Top <= dy && b.Bottom-base.Bottom <= dy {
				crop.Left = min(crop.Left, b.Left)
				crop.Top = min(crop.Top, b.Top)
				crop.Right = max(crop.Right, b.Right)
				crop.Bottom = max(crop.Bottom, b.Bottom)
			}
		}
		for _, c := range child.Children {
			collect(c)
		}
	}
	for _, child := range n.Children {
		collect(child)
	}
	return crop, visited
}

// Folded reports actual absorption, including leaves whose crop did not grow.
// Only a strict read needs this distinction. Ordinary reads use Source and
// the sparse table directly.
func Folded(tree *protocol.Tree, compact *protocol.ReadTree, ref string) bool {
	if tree == nil || compact == nil {
		return false
	}
	var full func(*protocol.Node) bool
	full = func(n *protocol.Node) bool {
		if n == nil {
			return false
		}
		if n.Ref == ref {
			return hasNonNilChild(n)
		}
		for _, c := range n.Children {
			if full(c) {
				return true
			}
		}
		return false
	}
	return full(tree.Root) && compactLeaf(compact.Root, ref)
}

func compactLeaf(root *protocol.ReadNode, ref string) bool {
	var leaf func(*protocol.ReadNode) bool
	leaf = func(n *protocol.ReadNode) bool {
		if n == nil {
			return false
		}
		if n.Ref == ref {
			return len(n.Children) == 0
		}
		for _, c := range n.Children {
			if leaf(c) {
				return true
			}
		}
		return false
	}
	return leaf(root)
}

// PreviewCrop resolves just the temporary target, including whether it folded
// content without growing the rectangle. Preview never builds a retained table.
func PreviewCrop(tree *protocol.Tree, compact *protocol.ReadTree, node *protocol.Node) (protocol.Bounds, bool) {
	base := *node.Bounds
	if !hasNonNilChild(node) || !compactLeaf(compact.Root, node.Ref) {
		return base, false
	}
	screen := newCompactProjection(tree.Root)
	crop, _ := foldedCrop(node, base, screen)
	return crop, true
}
