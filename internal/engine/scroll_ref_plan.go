package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Only explicit direct refs can discount a layout-only axis disagreement.
func directAxis(view *tapPublicView, n *protocol.Node, direction string) bool {
	if n == nil || view == nil || view.capture == nil {
		return false
	}
	if n.Axis != "" && scrollContainerAxisCompatible(view, n, direction) {
		return true
	}
	r, ok := publicNodeClippedRect(n, view.capture.Display.Bounds())
	if !ok {
		return false
	}
	i, ok := view.source[n.Ref]
	if !ok || i < 0 || i >= len(view.capture.Nodes) {
		return false
	}
	vertical, _ := scrollDirectionVertical(direction)
	desired := protocol.AxisX
	if vertical {
		desired = protocol.AxisY
	}
	hint := observation.ScrollClassAxis(view.capture.Nodes[i].ClassName)
	screen := view.capture.Display.Bounds()
	outer, nested := nearestNonCoextensiveScrollAncestorRect(view, n, r, screen)
	if n.Axis != "" {
		if hint != "" {
			return hint == desired
		}
	} else if !nested {
		return true
	}
	span, cross, ref := r.Width(), r.Height(), max(screen.Width(), outer.Width())
	if vertical {
		span, cross, ref = r.Height(), r.Width(), max(screen.Height(), outer.Height())
	}
	return int64(cross) < 2*int64(span) || int64(span)*4 >= int64(ref)
}

type scrollCandidate struct {
	scrollCell
	start, end                 scrollPoint
	travel, hits               int
	interior, endInside, large bool
	area, distance             int64
}

func (s *scrollScope) pathHits(p *scrollCandidate) int {
	if p.hits >= 0 {
		return p.hits
	}
	hit := scrollSegmentHit(p.start, p.end)
	p.hits = 0
	for _, group := range [][]tapBlockedRect{s.hard, s.ortho} {
		for i := range group {
			if i%64 == 0 && s.stopped() {
				return 0
			}
			if hit(group[i].rect) {
				p.hits++
			}
		}
	}
	for i := range s.risks {
		if i%64 == 0 && s.stopped() {
			return 0
		}
		if hit(s.risks[i].rect) {
			p.hits++
		}
	}
	return p.hits
}

func (s *scrollScope) better(a, b *scrollCandidate) bool {
	if b.travel == 0 {
		return true
	}
	// Benign starts always precede risky ones. Between L1 and L2 maximize
	// actual travel, not just whether the entire target was reached.
	if (a.level == relaxLevelL3) != (b.level == relaxLevelL3) {
		return a.level < b.level
	}
	if a.risk != b.risk {
		return a.risk.less(b.risk)
	}
	if a.travel != b.travel {
		return a.travel > b.travel
	}
	if a.level != b.level {
		return a.level < b.level
	}
	if a.soft != b.soft {
		return !a.soft
	}
	if a.interior != b.interior {
		return a.interior
	}
	if a.endInside != b.endInside {
		return a.endInside
	}
	if a.large != b.large {
		return a.large
	}
	// If the incumbent touches nothing, an inferior tiebreak can never
	// win. Large sparse grids produce many such overlapping blocks.
	if a.start != b.start {
		if s.pathHits(b) == 0 && !a.preferredGeometry(b) {
			return false
		}
		if s.pathHits(a) != b.hits {
			return a.hits < b.hits
		}
	}
	return a.preferredGeometry(b)
}
func (a *scrollCandidate) preferredGeometry(b *scrollCandidate) bool {
	if a.area != b.area {
		return a.area > b.area
	}
	if a.distance != b.distance {
		return a.distance < b.distance
	}
	if a.start.Y != b.start.Y {
		return a.start.Y < b.start.Y
	}
	return a.start.X < b.start.X
}

func (s *scrollScope) search(maxLevel int, prior *scrollPlan, forceSample bool) scrollCandidate {
	var best scrollCandidate
	visit := func(block device.Rect, c scrollCell) {
		if s.stopped() {
			return
		}
		// A smaller block of the same class cannot beat a full, inset,
		// self-contained stroke that has already minimized path hits.
		area := rectArea64(block)
		if c == best.scrollCell && best.travel == s.travel && best.interior && best.endInside && best.large && area < best.area && s.pathHits(&best) == 0 {
			return
		}
		safe := block.Intersect(s.interior)
		for _, r := range [2]device.Rect{safe, block} {
			if r.Empty() {
				continue
			}
			a, b, d := s.representative(r)
			candidate := scrollCandidate{scrollCell: c, start: a, end: b, travel: d, hits: -1,
				interior: s.interior.Contains(a.X, a.Y), endInside: s.base.Contains(b.X, b.Y),
				large: min(block.Width(), block.Height()) >= 16, area: area,
				distance: pointDistSq64(a.X, a.Y, s.ideal.X, s.ideal.Y)}
			if s.better(&candidate, &best) {
				best = candidate
			}
			if safe == block {
				break
			}
		}
	}
	if s.starts.Empty() || s.covered || s.stopped() {
		return best
	}
	if len(s.hard)+len(s.ortho)+len(s.risks)+len(s.facts.soft)+len(s.facts.enclosing) == 0 && !forceSample {
		visit(s.starts, scrollCell{level: relaxLevelL1})
	} else {
		var grid *scrollGrid
		if !forceSample {
			grid = s.gridEdges()
		}
		if grid == nil {
			for _, pt := range s.samples() {
				if s.stopped() {
					return scrollCandidate{}
				}
				c := s.cellAt(pt)
				if c.level == scrollBlocked || c.level > maxLevel || c.level == relaxLevelL3 && !s.riskAllowed(pt, prior) {
					continue
				}
				visit(device.Rect{Left: pt.X, Top: pt.Y, Right: pt.X + 1, Bottom: pt.Y + 1}, c)
			}
		} else if grid.fill(s) {
			grid.blocks(s, relaxLevelL1, min(maxLevel, relaxLevelL2), visit)
			if best.travel == 0 && maxLevel == relaxLevelL3 && (prior == nil || grid.checkAllowances(s, prior, nil)) {
				grid.blocks(s, relaxLevelL3, relaxLevelL3, visit)
			}
		}
	}
	if best.travel < s.minimum || s.stopped() || s.cellAt(best.start) != best.scrollCell ||
		!s.screen.Contains(best.end.X, best.end.Y) || best.level == relaxLevelL3 && !s.riskAllowed(best.start, prior) {
		return scrollCandidate{}
	}
	return best
}

func (s *scrollScope) acceptStart(pt scrollPoint, limit int, prior *scrollPlan) bool {
	c := s.cellAt(pt)
	return c.level != scrollBlocked && c.level <= limit && (c.level != relaxLevelL3 || s.riskAllowed(pt, prior)) && !s.stopped()
}

// A prior is always the original plan, including on the second capture.
// Reuse and reselection apply the same frame-local masks and risk ceiling.
func (s *scrollScope) plan(selector, mode string, prior *scrollPlan) (*scrollPlan, scrollFailure) {
	if s == nil {
		return nil, scrollFailure{invalid: true}
	}
	if s.base.Empty() {
		return nil, scrollFailure{noGeometry: true}
	}
	limit := relaxLevelL3
	if prior != nil {
		limit = prior.relaxLevel
	}
	if !s.enclosingOK(prior) || s.covered || s.starts.Empty() {
		return nil, s.failure(prior)
	}
	if prior != nil && s.validPrior(prior.start, prior.end) && s.acceptStart(prior.start, limit, prior) {
		return prior, scrollFailure{}
	}
	best := s.search(limit, prior, false)
	if best.travel == 0 {
		return nil, s.failure(prior)
	}
	f := s.facts
	direct := mode == scrollModeDirect || mode == scrollModeCoextensive
	if direct && s.coextensive {
		mode = scrollModeCoextensive
	}
	plan := &scrollPlan{containerIndex: f.target, container: &f.view.capture.Nodes[f.target],
		selector: selector, mode: mode, direction: s.dir, amount: s.amount,
		directRef: direct, windowKnown: f.view.capture.WindowListKnown,
		start: best.start, end: best.end, orthogonalCoord: orthogonalCoordinate(best.start, s.vertical),
		relaxLevel: best.level}
	if prior == nil {
		if best.level >= relaxLevelL2 {
			plan.enclosingSigs = f.enclosingSignatures()
		}
		if best.level == relaxLevelL3 {
			plan.partialSigs = s.riskSignatures(plan.start)
			plan.warnings = []protocol.WarningView{s.warning(plan.start)}
		}
	}
	if s.stopped() {
		return nil, scrollFailure{invalid: true}
	}
	return plan, scrollFailure{}
}

func planDirectScroll(p *Projection, f *refEvidence, dir, amount string) (*scrollPlan, scrollFailure) {
	return prepareScrollScope(p, f, dir, amount, false).plan("ref", scrollModeDirect, nil)
}

func planStandardScroll(p *Projection, v *tapPublicView, n *protocol.Node, dir, amount, selector, mode string) (*scrollPlan, scrollFailure) {
	return prepareScrollScope(p, refFacts(v, n, true), dir, amount, mode == scrollModeInnerFallback).plan(selector, mode, nil)
}
