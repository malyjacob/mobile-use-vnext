package engine

import (
	"strings"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// refEvidence is confined to one projection. Indices never cross a preview.
type refEvidence struct {
	view       *tapPublicView
	topo       *tapRawTopology
	target     int
	base       device.Rect
	masks      []tapBlockedRect
	background map[int]bool
	order      *touchLayers
	// soft is excluded only while searching for an uncontested point.
	soft []tapBlockedRect
	// Legacy paths opt in to proven layer conflicts only.
	provenMasks, provenSoft []tapBlockedRect
	denied                  bool
}

func (f *refEvidence) mask(r device.Rect, owner *protocol.Node) {
	if r = r.Intersect(f.base); !r.Empty() {
		f.masks = append(f.masks, tapBlockedRect{rect: r, owner: owner})
		if r == f.base {
			f.denied = true
		}
	}
}

func (f *refEvidence) windows() {
	c := f.view.capture
	t := c.Nodes[f.target]
	if !t.HasWindowID || f.order == nil {
		return
	}
	layer, ok := f.order.layers[t.WindowID]
	if !ok {
		return
	}
	for _, w := range c.Windows {
		if w.ID == t.WindowID && w.SingleRect {
			f.base = f.base.Intersect(w.Touchable)
			f.denied = f.base.Empty()
		}
	}
	for _, w := range c.Windows {
		if w.ID == t.WindowID || w.Layer < layer {
			continue
		}
		r := w.Touchable
		if !w.SingleRect && r.Empty() {
			r = w.Bounds
		}
		f.mask(r, nil)
	}
}

// Each descendant must prove the same relationship independently.
func (f *refEvidence) recordBackground(j int, node *protocol.Node, r device.Rect, blocker, proven bool) {
	f.background[j] = true
	if !blocker || r.Empty() {
		return
	}
	// A full-screen list often has dozens of descendants under the very
	// same button. Keep their identities, but do not repeatedly partition
	// the same unavailable space during the exclusive pass.
	add := func(rects []tapBlockedRect) []tapBlockedRect {
		if len(rects) > 0 && rects[0].rect == f.base {
			return rects
		}
		if r == f.base {
			rects = rects[:0]
		}
		return append(rects, tapBlockedRect{rect: r, owner: node})
	}
	f.soft = add(f.soft)
	if proven {
		f.provenSoft = add(f.provenSoft)
	}
}

// branches returns LCA and the two immediate children. Topology was checked
// before the walk; a synthetic display root is never a sibling-order witness.
func (f *refEvidence) branches(a, b int) (l, x, y int, ok bool) {
	ns := f.view.capture.Nodes
	if f.topo.isAncestor(a, b) || f.topo.isAncestor(b, a) {
		return
	}
	x = a
	for !f.topo.isAncestor(ns[x].Parent, b) {
		x = ns[x].Parent
	}
	l = ns[x].Parent
	if ns[l].Parent < 0 && ns[l].ClassName == "" && !ns[l].HasWindowID {
		return
	}
	y = b
	for ns[y].Parent != l {
		y = ns[y].Parent
	}
	id := -1
	for _, start := range []int{a, b} {
		for i := start; ; i = ns[i].Parent {
			n := &ns[i]
			if n.Truncated || n.EvidenceInvalid {
				return
			}
			if n.HasWindowID {
				if id >= 0 && id != n.WindowID {
					return
				}
				id = n.WindowID
			}
			if i == l {
				break
			}
		}
	}
	return l, x, y, true
}

// panelAbove requires a separate header/footer in addition to the list.
// With no paint order, only a unique DrawerLayout side panel qualifies.
func (f *refEvidence) panelAbove(list, back int) (int, bool) {
	l, x, y, ok := f.branches(list, back)
	if !ok {
		return 0, false
	}
	ns := f.view.capture.Nodes
	a, b := ns[x], ns[y]
	ordered := a.HasDrawingOrder && b.HasDrawingOrder && a.DrawingOrder != b.DrawingOrder
	if ordered && !f.order.above(list, back) {
		return 0, false
	}
	drawer := ns[l].ClassName == "DrawerLayout" || strings.HasSuffix(ns[l].ClassName, ".DrawerLayout")
	if !ordered && !drawer {
		return 0, false
	}
	screen := f.view.capture.Display.Bounds()
	outer := ns[l].Bounds.Intersect(screen)
	r := ns[list].Bounds.Intersect(screen)
	bg := ns[back].Bounds.Intersect(screen)
	if !rectOverlapAtLeast(r, bg, 85) {
		return 0, false
	}
	for p := ns[list].Parent; p != l; p = ns[p].Parent {
		panel := f.view.byRaw[p]
		m := ns[p].Bounds.Intersect(screen)
		if panel == nil || m.Empty() || !rectOverlapAtLeast(m, r, 50) || !rectOverlapAtLeast(m, bg, 85) {
			continue
		}
		if !ordered {
			if !sidePanel(m, outer) || !rectOverlapAtLeast(outer, bg, 85) {
				continue
			}
			for _, other := range ns[l].Children {
				if other == x || other == y {
					continue
				}
				o := f.view.byRaw[other]
				if o != nil && !isScrollContainer(o) && sidePanel(ns[other].Bounds.Intersect(screen), outer) && isSolidOverlayPanel(o, ns[other].Bounds, screen) {
					return 0, false
				}
			}
		}
		extra := !walkScrollOverlayContent(panel, func(n *protocol.Node) (bool, bool) {
			if n == f.view.byRaw[list] {
				return false, false
			}
			if n.Bounds != nil && scrollOverlayHasContent(n) {
				d := rectFromBounds(n.Bounds).Intersect(m)
				if !d.Empty() && d.Intersect(r).Empty() {
					return false, true
				}
			}
			return true, false
		})
		if extra && isSolidOverlayPanel(panel, m, screen) {
			return p, true
		}
	}
	return 0, false
}

func sidePanel(m, outer device.Rect) bool {
	return !m.Empty() && m.Width() < outer.Width() && (m.Left == outer.Left || m.Right == outer.Right) && int64(m.Height())*100 >= int64(outer.Height())*85
}

func (v *tapPublicView) planningCancelled() bool { return v.stopped != nil && v.stopped() }

func refFacts(view *tapPublicView, target *protocol.Node, scroll bool) *refEvidence {
	topo, ok := ensureTapViewTopology(nil, view)
	if !ok || view.info[target] == nil || !view.info[target].hasSource || target.Bounds == nil {
		return nil
	}
	idx := view.info[target].rawIndex
	ns := view.capture.Nodes
	base := ns[idx].Bounds.Intersect(view.capture.Display.Bounds()).Intersect(rectFromBounds(target.Bounds))
	f := &refEvidence{view: view, topo: topo, target: idx, base: base, background: map[int]bool{}}
	f.order = newTouchLayers(view.capture, topo, view)
	if f.order == nil {
		return nil
	}
	f.windows()
	f.provenMasks = append(f.provenMasks, f.masks...)
	var behind []int
	for k, node := range view.nodes {
		if k%64 == 0 && view.planningCancelled() {
			return nil
		}
		info := view.info[node]
		if !info.hasSource || node.Bounds == nil || node.Context {
			continue
		}
		j := info.rawIndex
		if topo.isAncestor(j, idx) || topo.isAncestor(idx, j) {
			continue
		}
		r := rectFromBounds(node.Bounds).Intersect(f.base)
		if r.Empty() && !scroll {
			continue
		}
		blocker := isTouchInteractive(node) || isScrollContainer(node) || rawTouchBlocker(&ns[j])
		higher, source := f.order.compare(idx, j)
		// A physical drawer may precede its backdrop in accessibility order.
		// Keep the existing full-width reverse guard ahead of inference.
		if scroll && source == orderSibling && isScrollContainer(node) {
			if higher {
				if _, found := f.panelAbove(j, idx); found {
					f.mask(f.base, node)
					continue
				}
			} else if _, found := f.panelAbove(idx, j); found {
				behind = append(behind, j)
				f.recordBackground(j, node, r, true, false)
				continue
			}
		}
		if higher {
			f.recordBackground(j, node, r, blocker, true)
			continue
		}
		if r.Empty() {
			continue
		}
		foreground := source != orderUnknown
		if scroll && isScrollContainer(node) {
			// Opening a drawer can make even the exposed strip of the
			// underlying list unsafe. Preserve that stronger reverse guard.
			if panel, found := f.panelAbove(j, idx); found {
				before := len(f.masks)
				l, _, _, _ := f.branches(j, idx)
				if strings.HasSuffix(ns[l].ClassName, "DrawerLayout") {
					f.mask(f.base, node)
				} else {
					f.mask(ns[panel].Bounds, node)
				}
				if foreground && len(f.masks) > before {
					f.provenMasks = append(f.provenMasks, f.masks[len(f.masks)-1])
				}
				continue
			}
			if !foreground {
				inherited := false
				for _, root := range behind {
					if topo.isAncestor(root, j) {
						if _, _, _, ok := f.branches(idx, j); ok {
							inherited = true
							break
						}
					}
				}
				if inherited {
					f.recordBackground(j, node, r, true, false)
					continue
				}
				if _, found := f.panelAbove(idx, j); found {
					behind = append(behind, j)
					f.recordBackground(j, node, r, true, false)
					continue
				}
			}
		}
		if foreground && blocker {
			f.mask(r, node)
			f.provenMasks = append(f.provenMasks, f.masks[len(f.masks)-1])
			continue
		}
		if !isTouchInteractive(node) && !isScrollContainer(node) && !ns[j].Checkable {
			continue
		}
		if scroll && !isScrollContainer(node) {
			// A wrapper with separate controls is not itself a backdrop.
			if len(node.Children) > 0 && !isBackdropScrimNode(node) {
				continue
			}
			// Ignore normal rows of another list; the enclosing scroll scope
			// participates in the segment proof instead.
			inside := false
			for p := ns[j].Parent; p >= 0 && !topo.isAncestor(p, idx); p = ns[p].Parent {
				if ns[p].Scrollable {
					inside = true
					break
				}
			}
			if inside {
				continue
			}
		}
		if !scroll || !isScrollContainer(node) {
			f.mask(r, node)
		}
	}
	f.checkCoverage()
	return f
}

func (f *refEvidence) checkCoverage() {
	if !f.denied && len(f.masks) > 1 {
		rects := make([]device.Rect, 0, len(f.masks))
		for _, m := range f.masks {
			rects = append(rects, m.rect)
		}
		f.denied = rectUnionArea64(rects) >= rectArea64(f.base)
	}
}

func (f *refEvidence) passive(hit *protocol.Node) bool {
	info := f.view.info[hit]
	if info == nil || !info.hasSource {
		return false
	}
	i := info.rawIndex
	if f.background[i] || f.order.above(f.target, i) {
		return true
	}
	l, _, _, ok := f.branches(f.target, i)
	if !ok {
		return false
	}
	ns := f.view.capture.Nodes
	for ; i != l; i = ns[i].Parent {
		n := &ns[i]
		if !n.HasClickable || n.Clickable || !n.HasLongClick || n.LongClickable ||
			!n.HasScrollable || n.Scrollable || !n.HasCheckable || n.Checkable || n.Editable || n.Password {
			return false
		}
		if p := f.view.byRaw[i]; p != nil && p.Context {
			return false
		}
	}
	return true
}
