package engine

import (
	"slices"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func (s *tapScope) acceptPoint(x, y int) bool {
	return s.accept == nil || s.accept(x, y)
}

// Use the same decision without constructing any rejection candidates during
// dry runs. A nil failed plan retains the original full-mask diagnostic.
func planBoundTap(scope *tapScope, input *tapInput, screen device.Rect, action protocol.Action,
	allowDelegate bool, started time.Time, options tapPlanOptions) (*tapPlan, bool) {
	var rejected *tapPlan
	if scope.base.Empty() {
		return nil, false
	}
	if !scope.direct || !scope.facts.denied {
		plan, err := chooseTapPlan(scope, input, input.target, action, started)
		if err == nil {
			plan.directRef = scope.direct
			return plan, true
		}
		if allowDelegate {
			if child := planCoextensiveTapChild(scope, input, screen, action, false, started, options); child != nil {
				return child, true
			}
		}
		rejected = plan
	}
	if !scope.direct || scope.cancelled() {
		return rejected, false
	}
	w := intentWalk{view: input.view}
	f := w.collect(scope.facts.order, input.targetIndex, scope.base, false, nil)
	if f == nil || len(f.yielding) == 0 {
		return rejected, false
	}
	local := scope.withYielding(f)
	if local == nil || local.facts.denied {
		return rejected, false
	}
	var atPoint intentSet
	local.accept = func(x, y int) bool {
		var ok bool
		atPoint, ok = f.at(&w, x, y, false, nil, nil)
		if !ok {
			return false
		}
		// Reject a coincidental point with only background overlaps.
		i := 0
		for _, behind := range atPoint {
			if !w.check(i) {
				return false
			}
			if !behind {
				return true
			}
			i++
		}
		return false
	}
	plan, err := chooseTapPlan(local, input, input.target, action, started)
	if err != nil || w.err != nil {
		return rejected, false
	}
	plan.directRef = true
	plan.intent = &tapIntent{original: f, atPoint: atPoint}
	return plan, true
}

// bindTouch appended the external masks after all internal boundaries. Fork
// both slices before changing them. Neither the ordinary scope nor the global
// layer comparison ever considers a yielding node to be proven background.
func (s *tapScope) withYielding(f *intentFrame) *tapScope {
	local, facts := *s, *s.facts
	local.facts = &facts
	local.yielding = f.yielding
	local.soft = slices.Clip(s.soft)
	local.blocked = slices.Clip(s.blocked[:len(s.blocked)-len(facts.masks)])
	masks := facts.masks
	facts.masks = nil
	facts.denied = facts.base.Empty()
	for i, m := range masks {
		if s.interrupted(i) {
			return nil
		}
		if m.owner != nil && f.yielding[facts.view.info[m.owner].rawIndex] {
			local.soft = append(local.soft, m)
		} else {
			facts.mask(m.rect, m.owner)
		}
	}
	facts.checkCoverage()
	local.blocked = append(local.blocked, facts.masks...)
	return &local
}

func (s *tapScope) occlusionOK(tier, x, y int) bool {
	v := s.facts.view
	return tier < 4 || s.tier4Proven(v, x, y) || s.direct && provesGuidancePointPassive(v, s.target, s, x, y)
}

// Only the exact original point can use a previously granted exception.
// Even when the order has flipped *behind* T, the original point must fail.
func (s *tapScope) recheckIntent(w *intentWalk, plan *tapPlan, tier int) *tapScope {
	f := w.collect(s.facts.order, s.facts.target, s.base, false, plan.intent)
	s.accept = func(x, y int) bool {
		return (x != plan.x || y != plan.y) && f.replacement(w, plan.intent, x, y) && s.occlusionOK(tier, x, y)
	}
	if _, ok := f.at(w, plan.x, plan.y, false, plan.intent.atPoint, nil); !ok {
		return nil
	}
	local := s.withYielding(f)
	if local == nil || !local.occlusionOK(tier, plan.x, plan.y) {
		return nil
	}
	return local
}
