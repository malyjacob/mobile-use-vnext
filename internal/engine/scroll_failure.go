package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type scrollFailure struct {
	invalid, noGeometry, covered bool
	reason                       string
	blockingScrollNodes          []*protocol.Node
	top                          [maxBlockingRefs]scrollContribution
}

type scrollContribution struct {
	ref   string
	order int
	area  int64
}

func (f *scrollFailure) record(c scrollContribution) {
	if c.ref == "" || c.area <= 0 {
		return
	}
	for i, old := range f.top {
		if old.ref == c.ref {
			if old.area >= c.area {
				return
			}
			copy(f.top[i:], f.top[i+1:])
			f.top[len(f.top)-1] = scrollContribution{}
			break
		}
	}
	for i, old := range f.top {
		if c.area > old.area || c.area == old.area && c.order < old.order {
			copy(f.top[i+1:], f.top[i:])
			f.top[i] = c
			break
		}
	}
}
func (f *scrollFailure) refs() []string {
	var out []string
	for _, c := range f.top {
		if c.area > 0 {
			out = append(out, c.ref)
		}
	}
	return out
}

// Only a real geometrically reachable down point can give a blocker credit.
// An ownerless region (window, synthetic panel) has no public ref to report.
func (s *scrollScope) failure(prior *scrollPlan) scrollFailure {
	if s.stopped() {
		return scrollFailure{invalid: true}
	}
	failure := scrollFailure{reason: staticReasonTrajectoryBlocked, covered: s.covered}
	domain := s.starts
	if domain.Empty() {
		if !s.covered {
			return scrollFailure{reason: staticReasonInsufficientTravel}
		}
		domain = s.base
	}
	var unowned []device.Rect
	for i, m := range s.hard {
		if i%64 == 0 && s.stopped() {
			return scrollFailure{invalid: true}
		}
		if m.owner == nil {
			if r := domain.Intersect(m.rect); !r.Empty() {
				unowned = append(unowned, r)
			}
		}
	}
	unownedArea := scrollUnionArea(unowned, s.stopped)
	if s.stopped() {
		return scrollFailure{invalid: true}
	}
	if unownedArea >= rectArea64(domain) {
		return failure
	}
	record := func(m tapBlockedRect, area int64) {
		if area <= 0 || m.owner == nil {
			return
		}
		failure.record(scrollContribution{ref: m.owner.Ref, order: m.ownerOrder, area: area})
		if isScrollContainer(m.owner) {
			failure.blockingScrollNodes = append(failure.blockingScrollNodes, m.owner)
		}
	}
	add := func(m tapBlockedRect) {
		if m.owner == nil || s.stopped() {
			return
		}
		r := domain.Intersect(m.rect)
		if r.Empty() {
			return
		}
		var covered []device.Rect
		for i, u := range unowned {
			if i%64 == 0 && s.stopped() {
				return
			}
			if clip := r.Intersect(u); !clip.Empty() {
				covered = append(covered, clip)
			}
		}
		coveredArea := scrollUnionArea(covered, s.stopped)
		if s.stopped() {
			return
		}
		record(m, rectArea64(r)-coveredArea)
	}
	if !s.enclosingOK(prior) {
		counts := s.facts.enclosingSignatures()
		for i, m := range s.facts.enclosing {
			if i%64 == 0 && s.stopped() {
				return scrollFailure{invalid: true}
			}
			k := s.facts.signature(m)
			if counts[k] > prior.enclosingSigs[k] {
				add(m)
			}
		}
		if s.stopped() {
			return scrollFailure{invalid: true}
		}
		return failure
	}
	hard := s.hard
	if s.covered {
		hard = hard[:s.external]
	}
	for i, m := range hard {
		if i%64 == 0 && s.stopped() {
			return scrollFailure{invalid: true}
		}
		add(m)
	}
	if s.stopped() {
		return scrollFailure{invalid: true}
	}
	if s.covered || prior == nil {
		return failure
	}
	if prior.relaxLevel == relaxLevelL1 {
		for _, group := range [][]tapBlockedRect{s.facts.enclosing, s.ortho} {
			for i, m := range group {
				if i%64 == 0 && s.stopped() {
					return scrollFailure{invalid: true}
				}
				add(m)
			}
		}
	}
	if prior.relaxLevel < relaxLevelL3 {
		for i, m := range s.risks {
			if i%64 == 0 && s.stopped() {
				return scrollFailure{invalid: true}
			}
			add(m.tapBlockedRect)
		}
	} else if len(s.risks) > 0 {
		s.excessContributions(prior, record)
	}
	if s.stopped() {
		return scrollFailure{invalid: true}
	}
	return failure
}

// Compute contribution only in cells where this exact key exceeds its
// allowance and the down point isn't already hard blocked. On overflow
// there is evidence only for the sampled pixels, never for the gaps.
func (s *scrollScope) excessContributions(prior *scrollPlan, record func(tapBlockedRect, int64)) {
	g := s.gridEdges()
	if g == nil {
		if s.stopped() {
			return
		}
		area := map[*protocol.Node]int64{}
		for _, pt := range s.samples() {
			if s.cellAt(pt).level != relaxLevelL3 {
				continue
			}
			keys := s.riskSignatures(pt)
			for i, m := range s.risks {
				if i%64 == 0 && s.stopped() {
					return
				}
				if keys[m.key] > prior.partialSigs[m.key] && m.rect.Contains(pt.X, pt.Y) {
					area[m.owner]++
				}
			}
		}
		for i, m := range s.risks {
			if i%64 == 0 && s.stopped() {
				return
			}
			record(m.tapBlockedRect, area[m.owner])
		}
		return
	}
	if g.fill(s) {
		g.checkAllowances(s, prior, record)
	}
}
