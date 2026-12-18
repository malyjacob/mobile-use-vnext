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

type touchOrderSource uint8

const (
	orderUnknown touchOrderSource = iota
	orderWindow
	orderDrawing
	orderSibling
)

func (l *touchLayers) above(a, b int) bool {
	higher, _ := l.compare(a, b)
	return higher
}

// Only the two raw siblings at the fork have comparable paint indices.
// An unavailable path never qualifies for the sibling-order fallback.
func (l *touchLayers) compare(a, b int) (bool, touchOrderSource) {
	return l.compareFork(a, b, nil)
}

// An optional walk accounts for extra lineage work and returns the sibling
// on b's side, so intent checks use exactly the same fork as ordinary order.
func (l *touchLayers) compareFork(a, b int, walk *intentWalk) (bool, touchOrderSource) {
	if a == b || !l.valid(a) || !l.valid(b) {
		return false, orderUnknown
	}
	ns := l.c.Nodes
	id := ns[a].WindowID
	if ns[b].WindowID != id {
		if l.layers == nil || l.layers[id] == l.layers[ns[b].WindowID] {
			return false, orderUnknown
		}
		return l.lowerWindow(b, a), orderWindow
	}
	if l.topo.isAncestor(a, b) || l.topo.isAncestor(b, a) {
		return false, orderUnknown
	}
	x, y := a, b
	depth := 0
	for !l.topo.isAncestor(ns[x].Parent, b) {
		depth++
		if walk != nil && !walk.step(depth) {
			return false, orderUnknown
		}
		x = ns[x].Parent
		if !l.valid(x) || ns[x].WindowID != id {
			return false, orderUnknown
		}
	}
	fork := ns[x].Parent
	if !l.valid(fork) || ns[fork].WindowID != id || (fork == l.c.Root && ns[fork].ClassName == "") {
		return false, orderUnknown
	}
	depth = 0
	for ns[y].Parent != fork {
		depth++
		if walk != nil && !walk.step(depth) {
			return false, orderUnknown
		}
		y = ns[y].Parent
		if !l.valid(y) || ns[y].WindowID != id {
			return false, orderUnknown
		}
	}
	left, right := &ns[x], &ns[y]
	if walk != nil {
		walk.branch = y
	}
	if left.HasDrawingOrder && left.DrawingOrder < 0 || right.HasDrawingOrder && right.DrawingOrder < 0 {
		return false, orderUnknown
	}
	if left.HasDrawingOrder && right.HasDrawingOrder && left.DrawingOrder != right.DrawingOrder {
		return left.DrawingOrder > right.DrawingOrder, orderDrawing
	}
	// Validation assigns entry times in Children order. Use them only for
	// these siblings, never for arbitrary leaves or across captures.
	return l.topo.tin[x] > l.topo.tin[y], orderSibling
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
