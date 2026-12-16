package engine

import "github.com/malyjacob/mobile-use-vnext/internal/device"

// touchLayers belongs to exactly one capture. Geometry, action eligibility
// and input authority are deliberately left to the caller.
type touchLayers struct {
	c            *device.Capture
	topo         *tapRawTopology
	view         *tapPublicView
	layers       map[int]int
	inconsistent bool
}

func newTouchLayers(c *device.Capture, topo *tapRawTopology, view *tapPublicView) *touchLayers {
	if c == nil || (view != nil && view.capture != c) {
		return nil
	}
	if topo == nil {
		topo, _ = validateTapRawTopology(c)
	}
	if topo == nil || topo.capture != c {
		return nil
	}
	l := &touchLayers{c: c, topo: topo, view: view}
	if c.WindowListOverflow || c.WindowListMalformed || len(c.Windows) > gestureMaxWindowFacts {
		l.inconsistent = true
		return l
	}
	if !c.WindowListKnown {
		return l
	}
	layers := make(map[int]int, len(c.Windows))
	for _, w := range c.Windows {
		if _, duplicate := layers[w.ID]; duplicate || w.ID < 0 {
			l.inconsistent = true
			return l
		}
		layers[w.ID] = w.Layer
	}
	l.layers = layers
	return l
}

func rawTouchBlocker(n *device.RawNode) bool {
	return n != nil && (n.Clickable || n.LongClickable || n.Scrollable || n.Editable || n.Checkable || n.Password)
}

func (l *touchLayers) valid(i int) bool {
	if l == nil || l.inconsistent || i < 0 || i >= len(l.c.Nodes) {
		return false
	}
	n := &l.c.Nodes[i]
	// Invisible wrappers with visible descendants become context nodes in
	// the public projection. Raw gestures must respect that boundary too.
	if !n.Visible || n.DisplayID != l.c.Display.ID || !n.HasWindowID || n.WindowID < 0 || n.Truncated || n.EvidenceInvalid {
		return false
	}
	if l.view != nil {
		if p := l.view.byRaw[i]; p != nil {
			if p.Context {
				return false
			}
			if info := l.view.info[p]; info != nil && info.parent != nil && info.parent.Context {
				return false
			}
		}
	}
	if l.layers != nil {
		_, ok := l.layers[n.WindowID]
		return ok
	}
	return true
}

func (l *touchLayers) lowerWindow(a, b int) bool {
	return l != nil && l.layers != nil && l.valid(a) && l.valid(b) && l.layers[l.c.Nodes[a].WindowID] < l.layers[l.c.Nodes[b].WindowID]
}

// above compares window layers first. Within a window only the two raw
// siblings at the fork carry comparable paint indices. Missing evidence
// anywhere between a leaf and the fork defeats this proof.
func (l *touchLayers) above(a, b int) bool {
	if a == b || !l.valid(a) || !l.valid(b) {
		return false
	}
	ns := l.c.Nodes
	id := ns[a].WindowID
	if ns[b].WindowID != id {
		return l.lowerWindow(b, a)
	}
	if l.topo.isAncestor(a, b) || l.topo.isAncestor(b, a) {
		return false
	}
	x, y := a, b
	for !l.topo.isAncestor(ns[x].Parent, b) {
		x = ns[x].Parent
		if !l.valid(x) || ns[x].WindowID != id {
			return false
		}
	}
	fork := ns[x].Parent
	if !l.valid(fork) || ns[fork].WindowID != id || (fork == l.c.Root && ns[fork].ClassName == "") {
		return false
	}
	for ns[y].Parent != fork {
		y = ns[y].Parent
		if !l.valid(y) || ns[y].WindowID != id {
			return false
		}
	}
	return ns[x].HasDrawingOrder && ns[y].HasDrawingOrder && ns[y].DrawingOrder >= 0 && ns[x].DrawingOrder > ns[y].DrawingOrder
}

// front nominates a possible winner, then verifies every comparison.
// Incomparable branches cannot win by being visited first.
func (l *touchLayers) front(indices []int) int {
	var stopped func() bool
	if l != nil && l.view != nil {
		stopped = l.view.stopped
	}
	return l.frontWhile(indices, stopped)
}

func (l *touchLayers) frontWhile(indices []int, stopped func() bool) int {
	if l == nil || len(indices) == 0 {
		return -1
	}
	candidate := indices[0]
	for k, i := range indices[1:] {
		if k%64 == 0 && stopped != nil && stopped() {
			return -1
		}
		if l.above(i, candidate) {
			candidate = i
		}
	}
	if !l.valid(candidate) {
		return -1
	}
	for k, i := range indices {
		if k%64 == 0 && stopped != nil && stopped() {
			return -1
		}
		if i != candidate && !l.above(candidate, i) {
			return -1
		}
	}
	return candidate
}
