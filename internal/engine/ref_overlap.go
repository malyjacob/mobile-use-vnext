package engine

import (
	"sort"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	relaxLevelL1 = iota
	relaxLevelL2
	relaxLevelL3
)

type overlapSignature struct {
	window                                                      int
	class, resource                                             string
	resourceSet, clickable, longClickable, editable, scrollable bool
}
type overlapSignatures map[overlapSignature]int

func (f *refEvidence) signature(m tapBlockedRect) overlapSignature {
	n := f.view.capture.Nodes[f.view.info[m.owner].rawIndex]
	return overlapSignature{n.WindowID, n.ClassName, n.ResourceID, n.ResourceSet, n.EffectiveTap(), n.LongClickable, n.Editable, n.Scrollable}
}
func signaturesCovered(fresh, old overlapSignatures, stops ...func() bool) bool {
	if len(stops) > 0 && stops[0]() {
		return false
	}
	step := 0
	for s, n := range fresh {
		if step%64 == 0 && len(stops) > 0 && stops[0]() {
			return false
		}
		step++
		if n > old[s] {
			return false
		}
	}
	return true
}
func (f *refEvidence) sameWindow(j int) bool {
	ns := f.view.capture.Nodes
	a, b := ns[f.target], ns[j]
	if !a.HasWindowID || !b.HasWindowID || a.WindowID < 0 || a.WindowID != b.WindowID {
		return false
	}
	_, _, _, ok := f.branches(f.target, j)
	return ok && !a.Truncated && !b.Truncated && !a.EvidenceInvalid && !b.EvidenceInvalid
}
func (f *refEvidence) classify() {
	f.hard, f.enclosing, f.partial = nil, nil, nil
	for i, m := range f.masks {
		if i%64 == 0 && f.view.planningCancelled() {
			return
		}
		if m.owner == nil || m.hard {
			f.hard = append(f.hard, m)
		} else if m.full.Intersect(f.base) == f.base {
			f.enclosing = append(f.enclosing, m)
		} else {
			f.partial = append(f.partial, m)
		}
	}
}
func (f *refEvidence) enclosingSignatures() overlapSignatures {
	out := overlapSignatures{}
	for i, m := range f.enclosing {
		if i%64 == 0 && f.view.planningCancelled() {
			return nil
		}
		out[f.signature(m)]++
	}
	return out
}
func overlapSameAction(f *refEvidence, m tapBlockedRect, action protocol.Action) bool {
	if m.owner == nil {
		return false
	}
	n := f.view.capture.Nodes[f.view.info[m.owner].rawIndex]
	switch action {
	case protocol.ActionLongPress:
		return n.LongClickable || hasAction(m.owner, protocol.ActionLongPress)
	case protocol.ActionText:
		return n.EffectiveTap() || hasAction(m.owner, protocol.ActionTap)
	case protocol.ActionSwipe:
		return n.Scrollable || hasAction(m.owner, protocol.ActionSwipe)
	default:
		return n.EffectiveTap() || hasAction(m.owner, protocol.ActionTap)
	}
}
func (f *refEvidence) partialSignatures(action protocol.Action, hit func(device.Rect) bool) overlapSignatures {
	out := overlapSignatures{}
	for i, m := range f.partial {
		if i%64 == 0 && f.view.planningCancelled() {
			return nil
		}
		if hit(m.rect) && (m.source == orderDrawing || overlapSameAction(f, m, action)) {
			out[f.signature(m)]++
		}
	}
	return out
}
func (f *refEvidence) warning(code string, action protocol.Action, hit func(device.Rect) bool) protocol.WarningView {
	var masks []tapBlockedRect
	for i, m := range f.partial {
		if i%64 == 0 && f.view.planningCancelled() {
			return protocol.WarningView{Code: code}
		}
		if hit(m.rect) {
			masks = append(masks, m)
		}
	}
	sort.SliceStable(masks, func(i, j int) bool {
		a, b := masks[i], masks[j]
		if (a.source == orderDrawing) != (b.source == orderDrawing) {
			return a.source == orderDrawing
		}
		if overlapSameAction(f, a, action) != overlapSameAction(f, b, action) {
			return overlapSameAction(f, a, action)
		}
		return a.ownerOrder < b.ownerOrder
	})
	var refs []string
	for i, m := range masks {
		if i%64 == 0 && f.view.planningCancelled() {
			return protocol.WarningView{Code: code}
		}
		if m.owner != nil && m.owner.Ref != "" {
			refs = append(refs, m.owner.Ref)
		}
	}
	return protocol.WarningView{Code: code, Refs: boundedBlockingRefs(refs)}
}
func (f *refEvidence) atLevel(level int) *refEvidence {
	out := *f
	out.relaxedLevel = level
	out.background = map[int]bool{}
	step := 0
	for i, b := range f.background {
		if step%64 == 0 && f.view.planningCancelled() {
			out.denied = true
			return &out
		}
		step++
		out.background[i] = b
	}
	out.masks = append([]tapBlockedRect(nil), f.hard...)
	if level == relaxLevelL1 {
		out.masks = append(out.masks, f.enclosing...)
	}
	if level < relaxLevelL3 {
		out.masks = append(out.masks, f.partial...)
	}
	if level >= relaxLevelL2 {
		for i, m := range f.enclosing {
			if i%64 == 0 && f.view.planningCancelled() {
				out.denied = true
				return &out
			}
			out.background[f.view.info[m.owner].rawIndex] = true
		}
	}
	if level >= relaxLevelL3 {
		for i, m := range f.partial {
			if i%64 == 0 && f.view.planningCancelled() {
				out.denied = true
				return &out
			}
			out.background[f.view.info[m.owner].rawIndex] = true
		}
	}
	out.provenMasks = out.masks
	out.denied = out.base.Empty()
	out.checkCoverage()
	return &out
}
func (s *tapScope) atLevel(level int) *tapScope {
	out := *s
	out.facts = s.facts.atLevel(level)
	out.blocked = append([]tapBlockedRect(nil), s.internalBlocks...)
	out.blocked = append(out.blocked, out.facts.masks...)
	if s.delegateParent != nil && s.delegateParent.facts != nil {
		out.blocked = append(out.blocked, s.delegateParent.facts.atLevel(min(level, relaxLevelL2)).masks...)
	}
	out.relaxLevel = level
	out.yielding = out.facts.background
	return &out
}
func (s *tapScope) acceptPoint(x, y int) bool { return s.accept == nil || s.accept(x, y) }
func (s *tapScope) occlusionOK(tier, x, y int) bool {
	return tier < 4 || s.tier4Proven(s.facts.view, x, y) || s.direct && provesGuidancePointPassive(s.facts.view, s.target, s, x, y)
}

// Mutates the original scope: outer delegate and Tier 4/5 gates share exactly
// the same exemptions as the point search. Both reuse and reselection call acceptPoint.
func (s *tapScope) revalidateRelaxation(plan *tapPlan, tier int) *tapScope {
	if s == nil || s.facts == nil || plan == nil || s.cancelled() {
		return nil
	}
	if plan.relaxLevel >= relaxLevelL2 && !signaturesCovered(s.facts.enclosingSignatures(), plan.enclosingSigs, s.cancelled) {
		return nil
	}
	local := s.atLevel(plan.relaxLevel)
	*s = *local
	s.fixedLevel = true
	s.action = protocol.Action(plan.action)
	previous := s.accept
	s.accept = func(x, y int) bool {
		if s.cancelled() {
			return false
		}
		if previous != nil && !previous(x, y) {
			return false
		}
		if plan.relaxLevel == relaxLevelL3 && !signaturesCovered(s.facts.partialSignatures(s.action, func(r device.Rect) bool { return r.Contains(x, y) }), plan.partialSigs, s.cancelled) {
			return false
		}
		return s.occlusionOK(tier, x, y)
	}
	return s
}
func (s *tapScope) stampTapPlan(p *tapPlan) {
	p.relaxLevel = s.relaxLevel
	if s.facts == nil {
		return
	}
	p.enclosingSigs = s.facts.enclosingSignatures()
	if p.relaxLevel == relaxLevelL3 {
		hit := func(r device.Rect) bool { return r.Contains(p.x, p.y) }
		p.partialSigs = s.facts.partialSignatures(protocol.Action(p.action), hit)
		p.warnings = []protocol.WarningView{s.facts.warning("overlapped_point", protocol.Action(p.action), hit)}
	}
}
func planBoundTap(scope *tapScope, input *tapInput, screen device.Rect, action protocol.Action, allowDelegate bool, started time.Time, options tapPlanOptions) (*tapPlan, bool) {
	scope.action = action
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
	if !scope.direct || len(scope.facts.partial) == 0 || scope.cancelled() {
		return plan, false
	}
	local := scope.atLevel(relaxLevelL3)
	local.fixedLevel = true
	for _, point := range rankedOverlapPoints(local, action) {
		if local.cancelled() {
			return plan, false
		}
		if !local.available(point.x, point.y) || !local.acceptPoint(point.x, point.y) {
			continue
		}
		carrier, _ := pointOwner(local, point.x, point.y)
		if !provesGuidancePoint(input.view, input.target, local, point.x, point.y) && !provesGuidancePointPassive(input.view, input.target, local, point.x, point.y) {
			continue
		}
		if len(local.externalOwners(input.view, point.x, point.y)) > 0 {
			continue
		}
		p := &tapPlan{x: point.x, y: point.y, action: string(action), targetRef: input.target.Ref, targetRaw: input.targetRaw, strategy: tapModeResidualPatch, residual: true, directRef: true, took: time.Since(started)}
		if carrier != nil {
			p.carrierRef = carrier.node.Ref
			p.carrierRaw = carrier.raw
		}
		local.stampTapPlan(p)
		*scope = *local
		return p, true
	}
	return plan, false
}

func (f *refEvidence) relaxedPassive(n *protocol.Node) bool {
	if n == nil {
		return false
	}
	info := f.view.info[n]
	if info == nil || !info.hasSource {
		return false
	}
	raw := &f.view.capture.Nodes[info.rawIndex]
	if rawTouchBlocker(raw) || isTouchInteractive(n) || isScrollContainer(n) {
		return false
	}
	return f.passiveThroughExempt(n, nil)
}

// The new descendant exemption needs an actual yielded layer. A wholly
// passive external branch keeps the original direct/non-direct proof rules.
func (f *refEvidence) passiveThroughExempt(n *protocol.Node, point *tapStaticPoint) bool {
	if !f.passiveAt(n, point) {
		return false
	}
	i := f.view.info[n].rawIndex
	l, _, _, ok := f.branches(f.target, i)
	if !ok {
		return false
	}
	for step := 0; i != l; i, step = f.view.capture.Nodes[i].Parent, step+1 {
		if step%64 == 0 && f.view.planningCancelled() {
			return false
		}
		if f.exemptAt(i, point) {
			return true
		}
	}
	return false
}

func reselectRelaxedTapPoint(scope *tapScope, input *tapInput, fixed *tapCarrier, allowUnbound bool) (tapCandidate, bool) {
	if !allowUnbound && fixed == nil {
		return tapCandidate{}, false
	}
	for _, p := range rankedOverlapPoints(scope, scope.action) {
		if scope.cancelled() {
			return tapCandidate{}, false
		}
		if !scope.available(p.x, p.y) || !scope.acceptPoint(p.x, p.y) {
			continue
		}
		carrier, _ := pointOwner(scope, p.x, p.y)
		if !provesGuidancePoint(input.view, input.target, scope, p.x, p.y) && !provesGuidancePointPassive(input.view, input.target, scope, p.x, p.y) {
			continue
		}
		if !allowUnbound && carrier != fixed {
			continue
		}
		if len(scope.externalOwners(input.view, p.x, p.y)) != 0 {
			continue
		}
		return tapCandidate{x: p.x, y: p.y, strategy: tapModeResidualPatch, carrier: carrier}, true
	}
	return tapCandidate{}, false
}

func (f *refEvidence) exemptAt(index int, p *tapStaticPoint) bool {
	if !f.background[index] {
		return false
	}
	if f.relaxedLevel != relaxLevelL3 || p == nil {
		return true
	}
	for i, m := range f.partial {
		if i%64 == 0 && f.view.planningCancelled() {
			return false
		}
		if f.view.info[m.owner].rawIndex == index {
			return m.rect.Contains(p.x, p.y)
		}
	}
	return true
}
func (s *tapScope) backgroundAt(n *protocol.Node, x, y int) bool {
	if s == nil || s.facts == nil {
		return false
	}
	info := s.facts.view.info[n]
	if info == nil || !info.hasSource {
		return false
	}
	point := &tapStaticPoint{x: x, y: y}
	if s.facts.exemptAt(info.rawIndex, point) {
		return true
	}
	if rawTouchBlocker(&s.facts.view.capture.Nodes[info.rawIndex]) || isTouchInteractive(n) || isScrollContainer(n) {
		return false
	}
	return s.facts.passiveThroughExempt(n, point)
}
