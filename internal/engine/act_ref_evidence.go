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
	provenMasks, provenSoft  []tapBlockedRect
	denied                   bool
	hard, enclosing, partial []tapBlockedRect
	relaxedLevel             int
}

func (f *refEvidence) mask(r device.Rect, owner *protocol.Node) {
	if r = r.Intersect(f.base); !r.Empty() {
		m := tapBlockedRect{rect: r, owner: owner, hard: true}
		f.masks = append(f.masks, m)
		f.hard = append(f.hard, m)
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
	steps := 0
	for !f.topo.isAncestor(ns[x].Parent, b) {
		if steps%64 == 0 && f.view.planningCancelled() {
			return
		}
		steps++
		x = ns[x].Parent
	}
	l = ns[x].Parent
	if ns[l].Parent < 0 && ns[l].ClassName == "" && !ns[l].HasWindowID {
		return
	}
	y = b
	for ns[y].Parent != l {
		if steps%64 == 0 && f.view.planningCancelled() {
			return
		}
		steps++
		y = ns[y].Parent
	}
	id := -1
	for _, start := range []int{a, b} {
		for i := start; ; i = ns[i].Parent {
			if steps%64 == 0 && f.view.planningCancelled() {
				return
			}
			steps++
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
				if o != nil && !isScrollContainer(o) && sidePanel(ns[other].Bounds.Intersect(screen), outer) && f.view.isSolidOverlayPanel(o, ns[other].Bounds, screen) {
					return 0, false
				}
			}
		}
		extra := !f.view.walkScrollOverlayContent(panel, func(n *protocol.Node) (bool, bool) {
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
		if extra && f.view.isSolidOverlayPanel(panel, m, screen) {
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
	if f.order == nil || f.order.inconsistent {
		return nil
	}
	f.windows()
	f.provenMasks = append(f.provenMasks, f.masks...)
	var drawerBackground []int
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
		full := rectFromBounds(node.Bounds).Intersect(view.capture.Display.Bounds())
		if ns[idx].HasWindowID {
			for _, w := range view.capture.Windows {
				if w.ID == ns[idx].WindowID && w.SingleRect {
					full = full.Intersect(w.Touchable)
				}
			}
		}
		r := full.Intersect(f.base)
		if r.Empty() {
			continue
		}
		blocker := isTouchInteractive(node) || isScrollContainer(node) || rawTouchBlocker(&ns[j])
		if !blocker {
			continue
		}
		higher, source := f.order.compare(idx, j)
		same := f.sameWindow(j)
		hard := !same || explicitlyDisabledPublic(node) || ns[j].HasEnabled && !ns[j].Enabled || ns[j].Password || node.Protected != nil && *node.Protected
		// A known lower window is outside the touch surface, not a hard obstacle.
		if higher && source == orderWindow {
			f.recordBackground(j, node, r, true, true)
			continue
		}
		if scroll && isScrollContainer(node) && !explicitlyDisabledPublic(node) && !ns[j].Password {
			behind := false
			if _, found := f.panelAbove(idx, j); found {
				behind = true
			}
			if source == orderUnknown {
				for step, root := range drawerBackground {
					if step%64 == 0 && view.planningCancelled() {
						return nil
					}
					if topo.isAncestor(root, j) {
						if _, _, _, valid := f.branches(idx, j); valid {
							behind = true
							break
						}
					}
				}
			}
			if behind {
				drawerBackground = append(drawerBackground, j)
				f.recordBackground(j, node, r, true, false)
				continue
			}
		}
		drawer := false
		if scroll {
			if _, found := f.panelAbove(j, idx); found {
				l, _, _, valid := f.branches(j, idx)
				if valid && strings.HasSuffix(ns[l].ClassName, "DrawerLayout") {
					r = f.base
					drawer = true
				}
			}
		}
		hard = hard || drawer
		if !drawer && higher {
			f.recordBackground(j, node, r, true, true)
			continue
		}
		// The scroll planner applies the direction-dependent foreground rule
		// after separating enclosing layers from local overlap.
		hard = hard || full != f.base && full.Intersect(f.base) == full
		m := tapBlockedRect{rect: r, owner: node, full: full, source: source, hard: hard, ownerOrder: info.order}
		f.masks = append(f.masks, m)
		if source != orderUnknown {
			f.provenMasks = append(f.provenMasks, m)
		}
	}
	f.classify()
	// Scroll checks coverage only after direction-specific classification.
	if !scroll {
		f.checkCoverage()
	}
	return f
}

func (f *refEvidence) checkCoverage() {
	if !f.denied && len(f.masks) > 0 {
		rects := make([]device.Rect, 0, len(f.masks))
		for i, m := range f.masks {
			if i%64 == 0 && f.view.planningCancelled() {
				f.denied = true
				return
			}
			rects = append(rects, m.rect)
		}
		f.denied = rectUnionArea64(rects) >= rectArea64(f.base)
	}
}

func (f *refEvidence) passive(hit *protocol.Node) bool { return f.passiveAt(hit, nil) }

func (f *refEvidence) passiveAt(hit *protocol.Node, point *tapStaticPoint) bool {
	info := f.view.info[hit]
	if info == nil || !info.hasSource {
		return false
	}
	i := info.rawIndex
	if f.exemptAt(i, point) {
		return true
	}
	l, _, _, ok := f.branches(f.target, i)
	if !ok {
		return false
	}
	ns := f.view.capture.Nodes
	for step := 0; i != l; i, step = ns[i].Parent, step+1 {
		if step%64 == 0 && f.view.planningCancelled() {
			return false
		}
		n := &ns[i]
		if f.exemptAt(i, point) {
			continue
		}
		if !n.HasClickable || n.Clickable || n.EffectiveTap() || !n.HasLongClick || n.LongClickable ||
			!n.HasScrollable || n.Scrollable || !n.HasCheckable || n.Checkable || n.Editable || n.Password {
			return false
		}
		if p := f.view.byRaw[i]; p != nil && p.Context {
			return false
		}
	}
	return true
}
