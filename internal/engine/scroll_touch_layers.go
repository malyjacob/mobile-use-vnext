package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type scrollPointOwner struct {
	node *protocol.Node
	rect device.Rect
	plan *scrollPlan
}

type scrollPointSelection struct {
	view   *tapPublicView
	x, y   int
	owners []int
	front  int
	hits   map[*protocol.Node]device.Rect
}

// Window filtering must run before computing the innermost owners, even if
// the highest window has no public scroll nodes at all.
func scrollPointHits(v *tapPublicView, x, y int) (*scrollPointSelection, *protocol.APIError) {
	c := v.capture
	known, present, id, err := coordinateWindow(c, x, y)
	if err != nil {
		return nil, err
	}
	s := &scrollPointSelection{view: v, x: x, y: y, front: -1, hits: map[*protocol.Node]device.Rect{}}
	layers := newTouchLayers(c, v.topology, v)
	if layers == nil || layers.inconsistent {
		return nil, tapHierarchyError()
	}
	clip := c.Display.Bounds()
	if known && present {
		for _, w := range c.Windows {
			if w.ID == id && w.SingleRect {
				clip = clip.Intersect(w.Touchable)
			}
		}
	}
	var geometric, unmapped bool
	for i, n := range v.nodes {
		if i%64 == 0 && v.planningCancelled() {
			return nil, stoppedActRevalidation()
		}
		if !isScrollContainer(n) {
			continue
		}
		r, ok := publicNodeClippedRect(n, c.Display.Bounds())
		if !ok || !r.Contains(x, y) {
			continue
		}
		geometric = true
		raw := &c.Nodes[v.info[n].rawIndex]
		if known {
			if _, ok := layers.layers[raw.WindowID]; !ok || !raw.HasWindowID {
				unmapped = true
				continue
			}
			if !present || raw.WindowID != id {
				continue
			}
		}
		r = r.Intersect(raw.Bounds).Intersect(clip)
		if r.Contains(x, y) {
			s.hits[n] = r
		}
	}
	if len(s.hits) == 0 && geometric && known {
		if present && unmapped {
			return nil, tapHierarchyError()
		}
		return nil, newScrollNoSafeTrajectoryError(staticReasonTrajectoryBlocked, "")
	}
	inner := map[*protocol.Node]bool{}
	for i := len(v.nodes) - 1; i >= 0; i-- {
		if i%64 == 0 && v.planningCancelled() {
			return nil, stoppedActRevalidation()
		}
		n := v.nodes[i]
		_, hit := s.hits[n]
		if hit || inner[n] {
			inner[v.info[n].parent] = true
		}
	}
	for i, n := range v.nodes {
		if i%64 == 0 && v.planningCancelled() {
			return nil, stoppedActRevalidation()
		}
		if _, hit := s.hits[n]; hit && !inner[n] {
			s.owners = append(s.owners, v.info[n].rawIndex)
		}
	}
	if len(s.owners) <= maxPointHitSet {
		s.front = layers.front(s.owners)
	}
	return s, nil
}

func (s *scrollPointSelection) less(a, b scrollPointOwner) bool {
	if aa, ab := rectArea64(a.rect), rectArea64(b.rect); aa != ab {
		return aa < ab
	}
	ax, ay, _ := tapSafeCenter(a.rect)
	bx, by, _ := tapSafeCenter(b.rect)
	if da, db := pointDistSq64(ax, ay, s.x, s.y), pointDistSq64(bx, by, s.x, s.y); da != db {
		return da < db
	}
	return s.view.info[a.node].order > s.view.info[b.node].order
}

// A branch may not nominate its shared outer scroll ancestor as an implicit
// tiebreaker. Count all owners, including ones blocked from planning.
func (s *scrollPointSelection) ancestorCounts() map[*protocol.Node]int {
	counts := map[*protocol.Node]int{}
	for _, idx := range s.owners {
		if s.view.planningCancelled() {
			return nil
		}
		n := s.view.byRaw[idx]
		for n != nil {
			if s.view.planningCancelled() {
				return nil
			}
			n = s.view.info[n].parent
			counts[n]++
		}
	}
	return counts
}

type scrollPointFailures struct {
	count    int
	ref      string
	combined scrollFailure
}

func (f *scrollPointFailures) add(n *protocol.Node, fail scrollFailure) {
	if f.count == 0 {
		f.ref = n.Ref
		f.combined.reason = fail.reason
	} else {
		f.ref = ""
	}
	f.count++
	if fail.reason != staticReasonInsufficientTravel {
		f.combined.reason = staticReasonTrajectoryBlocked
	}
	// The global top three by maximum contribution must occur in at least
	// one per-target top three.
	for _, item := range fail.top {
		f.combined.record(item)
	}
}
func (f *scrollPointFailures) apiError() *protocol.APIError {
	err := newScrollNoSafeTrajectoryError(f.combined.reason, f.ref)
	attachStaticBlockingRefs(err, f.combined.refs())
	return err
}

func resolveScrollPointPlan(obs *observationState, v *tapPublicView, op *protocol.Operation, x, y int) (*scrollPlan, *protocol.APIError) {
	if !inScreen(x, y, obs.Screen) {
		return nil, protocol.NewError(422, protocol.CodeInvalidCoordinates, "坐标超出目标屏幕")
	}
	s, err := scrollPointHits(v, x, y)
	if err != nil {
		return nil, err
	}
	if len(s.owners) == 0 {
		err := newScrollInvalidTargetError(staticReasonNoScrollContainer, tapStaticScopePoint, "", "")
		entries := collectPageScrollCandidates(obs, v, "")
		candidates := buildFilteredScrollCandidates(obs, v, op, nil, entries)
		err.Message = scrollNoContainerMessage(err.Message, entries, candidates)
		attachStaticCandidates(err, candidates)
		return nil, err
	}
	multi := len(s.owners) > 1
	compatible := func(n *protocol.Node) bool { return scrollContainerAxisCompatible(v, n, op.Direction) }
	var candidates []scrollPointOwner
	var failures, cutoffs scrollPointFailures
	var selected *scrollPlan
	try := func(n *protocol.Node, mode string) (bool, *protocol.APIError) {
		p, f := planStandardScroll(obs.Projection, v, n, op.Direction, op.Amount, "point", mode)
		if v.planningCancelled() {
			return true, stoppedActRevalidation()
		}
		if f.invalid || f.noGeometry {
			return true, tapHierarchyError()
		}
		candidates = append(candidates, scrollPointOwner{node: n, rect: s.hits[n], plan: p})
		if p == nil {
			failures.add(n, f)
			return f.covered, nil
		}
		if !multi || p.containerIndex == s.front {
			selected = p
		}
		return true, nil
	}
	var direct []*protocol.Node
	for i, idx := range s.owners {
		if i%64 == 0 && v.planningCancelled() {
			return nil, stoppedActRevalidation()
		}
		if n := v.byRaw[idx]; compatible(n) {
			direct = append(direct, n)
		}
	}
	fallback := multi && len(direct) == 0
	if multi && len(direct) > 0 {
		if n := v.byRaw[s.front]; n != nil && compatible(n) {
			if _, err := try(n, scrollModePointInnermost); err != nil || selected != nil {
				return selected, err
			}
		}
		for _, n := range direct {
			if v.info[n].rawIndex == s.front {
				continue
			}
			if _, err := try(n, scrollModePointDisambiguated); err != nil {
				return nil, err
			}
		}
	} else {
		counts := s.ancestorCounts()
		for _, idx := range s.owners {
			if v.planningCancelled() {
				return nil, stoppedActRevalidation()
			}
			owner := v.byRaw[idx]
			if compatible(owner) {
				stop, err := try(owner, scrollModePointInnermost)
				if err != nil || selected != nil {
					return selected, err
				}
				if stop {
					continue
				}
			} else {
				scope := prepareScrollScope(obs.Projection, refFacts(v, owner, true), op.Direction, op.Amount, false)
				if v.planningCancelled() {
					return nil, stoppedActRevalidation()
				}
				if scope == nil {
					return nil, tapHierarchyError()
				}
				if scope.covered {
					fail := scope.failure(nil)
					if v.planningCancelled() {
						return nil, stoppedActRevalidation()
					}
					if fail.invalid {
						return nil, tapHierarchyError()
					}
					cutoffs.add(owner, fail)
					continue
				}
			}
			for _, a := range scrollRoleAncestors(v, owner) {
				if v.planningCancelled() {
					return nil, stoppedActRevalidation()
				}
				if counts[a] > 1 {
					break
				}
				if _, hit := s.hits[a]; !hit || !compatible(a) {
					continue
				}
				stop, err := try(a, scrollModePointFallback)
				if err != nil || selected != nil {
					return selected, err
				}
				if stop {
					break
				}
			}
		}
	}
	// Only the winning plan and the first three competitors matter.
	var best scrollPointOwner
	var successes int
	for i, c := range candidates {
		if i%64 == 0 && v.planningCancelled() {
			return nil, stoppedActRevalidation()
		}
		if c.plan != nil {
			successes++
			if selected == nil || s.less(c, best) {
				best = c
				selected = c.plan
			}
		}
	}
	if selected != nil {
		if multi && (successes > 1 || fallback || s.front >= 0 && s.front != selected.containerIndex) {
			w := protocol.WarningView{Code: "ambiguous_point"}
			var top [maxBlockingRefs]scrollPointOwner
			for i, c := range candidates {
				if i%64 == 0 && v.planningCancelled() {
					return nil, stoppedActRevalidation()
				}
				j := v.info[c.node].rawIndex
				if !v.topology.isAncestor(j, selected.containerIndex) && !v.topology.isAncestor(selected.containerIndex, j) {
					for k, other := range top {
						if other.node == c.node {
							break
						}
						if other.node == nil || s.less(c, other) {
							top[k], c = c, other
						}
						if c.node == nil {
							break
						}
					}
				}
			}
			for _, c := range top {
				if c.node != nil {
					w.Refs = append(w.Refs, c.node.Ref)
				}
			}
			selected.warnings = append([]protocol.WarningView{w}, selected.warnings...)
		}
		return selected, nil
	}
	if failures.count > 0 {
		return nil, failures.apiError()
	}
	if cutoffs.count > 0 {
		return nil, cutoffs.apiError()
	}
	err = newScrollUnsupportedError(staticReasonAxisMismatch, tapStaticScopePoint, "", "", nil, nil)
	attachStaticCandidates(err, buildFilteredScrollCandidates(obs, v, op, nil, collectPageScrollCandidates(obs, v, "")))
	return nil, err
}
