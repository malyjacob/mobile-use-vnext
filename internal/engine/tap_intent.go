package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// tapIntent is confined to a supplemental ordinary tap plan. Keep the original
// coverage as well as the proof at p: a replacement q has its own history.
type tapIntent struct {
	original *intentFrame
	atPoint  intentSet
}

type intentWalk struct {
	view          *tapPublicView
	steps, branch int
	err           *protocol.APIError
}

func (w *intentWalk) check(i int) bool {
	if w.err == nil && i%64 == 0 && w.view.planningCancelled() {
		w.err = stoppedActRevalidation()
	}
	return w.err == nil
}

func (w *intentWalk) step(depth int) bool {
	if !w.check(w.steps) {
		return false
	}
	w.steps++
	if depth > maxActLineageDepth || w.steps > maxActLineageSteps {
		w.err = tapHierarchyError()
		return false
	}
	return true
}

// Intern complete ancestor keys, including the fork. IDs only name paths in
// the original frame's table. Fresh walks may look them up but never add any.
type intentLink struct {
	parent int
	key    ancestorStructureKey
}

type intentKey struct {
	path   int
	bounds device.Rect
	node   structureKey
}

type intentContact struct {
	index, branch  int
	rect           device.Rect
	source         touchOrderSource
	behind, yields bool
	key            intentKey
}

type intentFrame struct {
	window   int
	base     device.Rect
	capture  *device.Capture
	topo     *tapRawTopology
	paths    map[intentLink]int
	contacts []intentContact
	yielding map[int]bool
}

func canYieldTap(n *protocol.Node, r *device.RawNode, coordinate bool) bool {
	if r.HasEnabled && !r.Enabled || explicitlyDisabledPublic(n) || r.Password || n.Protected != nil && *n.Protected {
		return false
	}
	if r.Clickable {
		return !coordinate && r.HasClickable && validTapPublicTarget(n, protocol.ActionTap)
	}
	return r.HasClickable && r.HasCheckable && !r.Checkable && r.HasPassword && !r.Editable &&
		(r.HasScrollable && r.Scrollable || r.HasLongClick && r.LongClickable)
}

// For one target each off-path ancestor belongs to precisely one fork.
// Memoizing from that fork down keeps shared paths linear in the tree size.
func (f *intentFrame) path(w *intentWalk, memo map[int]int, i, fork, depth int, readOnly bool) int {
	if id, ok := memo[i]; ok {
		return id
	}
	if !w.step(depth) {
		return -1
	}
	raw := &f.capture.Nodes[i]
	parent := 0
	if i != fork {
		parent = f.path(w, memo, raw.Parent, fork, depth+1, readOnly)
		if parent < 0 {
			return -1
		}
	}
	link := intentLink{parent, ancestorStructureKeyOf(raw)}
	id, ok := f.paths[link]
	if !ok {
		if readOnly {
			return -1
		}
		id = len(f.paths) + 1
		f.paths[link] = id
	}
	memo[i] = id
	return id
}

func (w *intentWalk) collect(l *touchLayers, target int, base device.Rect, coordinate bool, old *tapIntent) *intentFrame {
	if !l.valid(target) || base.Empty() {
		return nil
	}
	ns := l.c.Nodes
	f := &intentFrame{window: ns[target].WindowID, base: base, capture: l.c, topo: l.topo,
		paths: make(map[intentLink]int), yielding: make(map[int]bool)}
	if old != nil {
		if f.window != old.original.window {
			return nil
		}
		f.paths = old.original.paths
	}
	memo := make(map[int]int)
	for k, n := range w.view.nodes {
		if !w.check(k) {
			return nil
		}
		info := w.view.info[n]
		if !info.hasSource || n.Bounds == nil || n.Context || n.Role == protocol.RoleRoot {
			continue
		}
		i := info.rawIndex
		if l.topo.isAncestor(i, target) || l.topo.isAncestor(target, i) {
			continue
		}
		raw := &ns[i]
		if !isTouchInteractive(n) && !isScrollContainer(n) && !rawTouchBlocker(raw) {
			continue
		}
		rect := rectFromBounds(n.Bounds).Intersect(base)
		if rect.Empty() {
			continue
		}
		if coordinate && (!raw.Visible || rect.Intersect(raw.Bounds).Empty()) {
			continue
		}
		behind, source := l.compareFork(target, i, w)
		if w.err != nil {
			return nil
		}
		if source == orderWindow && behind {
			continue
		}
		c := intentContact{index: i, branch: w.branch, rect: rect, source: source, behind: behind}
		if source == orderSibling {
			if !w.step(1) {
				return nil
			}
			path := f.path(w, memo, raw.Parent, ns[c.branch].Parent, 1, old != nil)
			if w.err != nil {
				return nil
			}
			c.key = intentKey{path, raw.Bounds.Intersect(l.c.Display.Bounds()), structureKeyOf(raw)}
			c.yields = !behind && canYieldTap(n, raw, coordinate)
			if c.yields {
				f.yielding[i] = true
			}
		}
		f.contacts = append(f.contacts, c)
	}
	return f
}

// Directions are relative to T, never to the position of a key in the scan.
type intentSet map[intentKey]bool

// For each fork summarize the branches ahead of T. A branch behind T
// beating any one of them closes a three-way cycle involving T.
type intentFront struct {
	first, missing, minPaint int
	byPaint                  map[int]int
}

func (g *intentFront) add(pos int, r *device.RawNode) {
	if g.first == 0 || pos < g.first {
		g.first = pos
	}
	if !r.HasDrawingOrder {
		if g.missing == 0 || pos < g.missing {
			g.missing = pos
		}
		return
	}
	if g.byPaint == nil {
		g.byPaint = make(map[int]int)
		g.minPaint = r.DrawingOrder
	}
	g.minPaint = min(g.minPaint, r.DrawingOrder)
	if p := g.byPaint[r.DrawingOrder]; p == 0 || pos < p {
		g.byPaint[r.DrawingOrder] = pos
	}
}

func (g *intentFront) cycle(pos int, r *device.RawNode) bool {
	if g == nil {
		return false
	}
	if !r.HasDrawingOrder {
		return pos > g.first
	}
	same := g.byPaint[r.DrawingOrder]
	return g.byPaint != nil && r.DrawingOrder > g.minPaint || g.missing != 0 && pos > g.missing || same != 0 && pos > same
}

// At an original replacement coordinate only the history is needed. It
// grants no permission to cross an obstruction in the fresh strict scope.
func (f *intentFrame) at(w *intentWalk, x, y int, history bool, prior intentSet, blockers *[]string) (intentSet, bool) {
	if f == nil || !f.base.Contains(x, y) {
		return nil, false
	}
	set := make(intentSet)
	front := make(map[int]*intentFront)
	var back []int
	valid := true
	for k, c := range f.contacts {
		if !w.check(k) {
			return nil, false
		}
		if !c.rect.Contains(x, y) {
			continue
		}
		bad := c.source == orderUnknown || !history && !c.behind && !c.yields
		if c.source == orderSibling {
			// A projected rectangle alone cannot authorize a touch outside
			// the corresponding raw control.
			if !c.key.bounds.Contains(x, y) {
				bad = true
			}
			_, duplicate := set[c.key]
			set[c.key] = c.behind
			bad = bad || duplicate
			if prior != nil {
				direction, ok := prior[c.key]
				bad = bad || !ok || direction != c.behind
			}
		}
		if bad {
			if blockers == nil {
				return nil, false
			}
			*blockers = append(*blockers, w.view.byRaw[c.index].Ref)
			valid = false
		}
		if c.source != orderSibling && c.source != orderDrawing {
			continue
		}
		if c.behind {
			back = append(back, c.branch)
			continue
		}
		r := &f.capture.Nodes[c.branch]
		if front[r.Parent] == nil {
			front[r.Parent] = &intentFront{}
		}
		// Repeated descendants contribute the same minima as one branch.
		front[r.Parent].add(f.topo.tin[c.branch]+1, r)
	}
	for k, i := range back {
		if !w.check(k) {
			return nil, false
		}
		r := &f.capture.Nodes[i]
		if front[r.Parent].cycle(f.topo.tin[i]+1, r) {
			return nil, false
		}
	}
	return set, valid
}

func (f *intentFrame) replacement(w *intentWalk, old *tapIntent, x, y int) bool {
	now, ok := f.at(w, x, y, false, nil, nil)
	if !ok || len(now) == 0 {
		return ok
	}
	before, ok := old.original.at(w, x, y, true, nil, nil)
	if !ok {
		return false
	}
	i := 0
	for key, behind := range now {
		if !w.check(i) {
			return false
		}
		i++
		if direction, found := before[key]; !found || direction != behind {
			return false
		}
	}
	return true
}
