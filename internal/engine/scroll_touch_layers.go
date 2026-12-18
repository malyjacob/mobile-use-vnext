package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// A scroll scope cannot vouch for a descendant in another window or on
// a damaged path. Preserve the older drawer rule only for that same branch.
func (f *refEvidence) scrollBackgroundNode(scope int, n *protocol.Node) bool {
	info := f.view.info[n]
	if info == nil || !info.hasSource {
		return false
	}
	i := info.rawIndex
	if f.background[i] || f.relaxedPassive(n) {
		return true
	}
	if f.background[scope] && f.sameWindow(i) && !rawTouchBlocker(&f.view.capture.Nodes[i]) {
		return f.passive(n)
	}
	if f.order.above(f.target, scope) || f.order.above(i, f.target) || !f.topo.isAncestor(scope, i) {
		return false
	}
	_, _, _, ok := f.branches(f.target, i)
	return ok
}

// The selector binds a container, not the injected start point. Keep the
// independent hits for identity checks only when one frame needs filtering.
type scrollPointSelection struct {
	x, y   int
	owners []int
	front  int
}

func (s *scrollPointSelection) filtered() bool { return s.front >= 0 && len(s.owners) > 1 }

func scrollPointHits(v *tapPublicView, x, y int) (*scrollPointSelection, []*protocol.Node, map[*protocol.Node]bool) {
	screen := v.capture.Display.Bounds()
	hits := make([]*protocol.Node, 0)
	hit := map[*protocol.Node]bool{}
	hasInner := map[*protocol.Node]bool{}
	for i, n := range v.nodes {
		if i%64 == 0 && v.planningCancelled() {
			return nil, nil, nil
		}
		if !isScrollContainer(n) || !v.info[n].hasSource {
			continue
		}
		if r, ok := publicNodeClippedRect(n, screen); ok && r.Contains(x, y) {
			hits = append(hits, n)
			hit[n] = true
		}
	}
	for i := len(v.nodes) - 1; i >= 0; i-- {
		if i%64 == 0 && v.planningCancelled() {
			return nil, nil, nil
		}
		n := v.nodes[i]
		if hit[n] || hasInner[n] {
			hasInner[v.info[n].parent] = true
		}
	}
	s := &scrollPointSelection{x: x, y: y, front: -1}
	for i, n := range hits {
		if i%64 == 0 && v.planningCancelled() {
			return nil, nil, nil
		}
		if !hasInner[n] {
			s.owners = append(s.owners, v.info[n].rawIndex)
		}
	}
	if len(s.owners) == 1 {
		s.front = s.owners[0]
	} else if len(s.owners) > 1 && len(s.owners) <= maxPointHitSet {
		s.front = newTouchLayers(v.capture, v.topology, v).front(s.owners)
		if v.planningCancelled() {
			return nil, nil, nil
		}
	}
	return s, hits, hit
}

func (s *scrollPointSelection) behind(view *tapPublicView, order *touchLayers, index int) bool {
	for k, i := range s.owners {
		if k%64 == 0 && view.planningCancelled() {
			return true
		}
		if order.above(i, index) {
			return true
		}
	}
	return false
}
