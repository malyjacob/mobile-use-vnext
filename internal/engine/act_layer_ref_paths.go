package engine

import (
	"slices"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Only a direct tap has the full external mask and the passive-path exception.
// Other bindings keep their own rules for incomparable branches.
func (s *tapScope) bindTouch(view *tapPublicView, direct bool) bool {
	f := refFacts(view, s.target, false)
	if f == nil {
		return false
	}
	s.windowClipped = s.base != f.base
	if !direct {
		f.masks = f.provenMasks
		f.classify()
		f.denied = f.base.Empty()
		f.checkCoverage()
	}
	s.facts, s.direct, s.base = f, direct, f.base
	s.soft = f.provenSoft
	if direct {
		s.soft = f.soft
	}
	s.internalBlocks = append([]tapBlockedRect(nil), s.blocked...)
	s.blocked = append(s.blocked, s.externalMasks()...)
	return true
}

func (s *tapScope) externalMasks() []tapBlockedRect {
	if s.direct {
		return s.facts.masks
	}
	return s.facts.provenMasks
}

// The parent still constrains a delegation, but its internal blockers include
// the delegate itself. Only external exclusions carry over. Independently
// classify the delegate, including its siblings below the parent.
func (s *tapScope) bindDelegate(view *tapPublicView, parent *tapScope) bool {
	if !s.bindTouch(view, false) {
		return false
	}
	if parent.direct || parent.windowClipped || len(parent.externalMasks()) != 0 {
		s.base = s.base.Intersect(parent.base)
	}
	s.delegateParent = parent
	s.blocked = append(s.blocked, parent.externalMasks()...)
	return !s.base.Empty()
}

func (s *tapScope) cancelled() bool {
	return s.facts != nil && s.facts.view.planningCancelled()
}

func (s *tapScope) interrupted(i int) bool {
	return i > 0 && i%64 == 0 && s.cancelled()
}

func (s *tapScope) available(x, y int) bool {
	if s == nil || !s.base.Contains(x, y) {
		return false
	}
	for i, m := range s.blocked {
		if s.interrupted(i) || m.rect.Contains(x, y) {
			return false
		}
	}
	return true
}

func revalidateBubblePoint(scope *tapScope, view *tapPublicView, child *protocol.Node,
	plan *tapPlan) (int, int, string, *tapCarrier, bool) {
	x, y := plan.x, plan.y
	if child.Bounds != nil && child.Bounds.Contains(x, y) && scope.acceptPoint(x, y) {
		if provesGuidancePoint(view, scope.target, scope, x, y) {
			carrier, _ := pointOwner(scope, x, y)
			return x, y, plan.strategy, carrier, true
		}
		if provesGuidancePointPassive(view, scope.target, scope, x, y) {
			return x, y, plan.strategy, nil, true
		}
	}
	return chooseBubbleTapPoint(scope, view, scope.target, child)
}

// A failed exclusive search cannot change the final masks, diagnostics or
// delegation eligibility. Revalidation checks the original point before this.
func (s *tapScope) rounds(yield func(*tapScope) bool) {
	if s == nil || s.base.Empty() || s.cancelled() {
		return
	}
	if s.fixedLevel {
		yield(s)
		return
	}
	for _, level := range []int{relaxLevelL1, relaxLevelL2} {
		round := s
		if s.facts != nil {
			round = s.atLevel(level)
		} else if level == relaxLevelL2 {
			return
		}
		if level == relaxLevelL1 && len(round.soft) > 0 {
			exclusive := *round
			exclusive.blocked = append(slices.Clip(round.blocked), round.soft...)
			if !yield(&exclusive) || s.cancelled() {
				return
			}
		}
		if !yield(round) || s.cancelled() {
			return
		}
	}
}

func (s *tapScope) background(n *protocol.Node) bool {
	if s == nil || s.facts == nil {
		return false
	}
	info := s.facts.view.info[n]
	return info != nil && info.hasSource && (s.facts.background[info.rawIndex] || s.yielding[info.rawIndex] || s.facts.relaxedPassive(n))
}

// Recompute depth after exclusion. A deeper background hit could otherwise
// hide either the target itself or an unrelated, incomparable foreground hit.
func (s *tapScope) wholeHits(view *tapPublicView, x, y int) []*protocol.Node {
	var hits []*protocol.Node
	depth := 0
	for i, n := range view.nodes {
		if i%64 == 0 && view.planningCancelled() {
			return nil
		}
		info := view.info[n]
		if n.Context || n.Role == protocol.RoleRoot || n.Bounds == nil ||
			info.depth < depth || !n.Bounds.Contains(x, y) || s.backgroundAt(n, x, y) {
			continue
		}
		if info.depth > depth {
			depth, hits = info.depth, hits[:0]
		}
		hits = append(hits, n)
	}
	return hits
}
