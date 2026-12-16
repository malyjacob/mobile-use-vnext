package engine

import (
	"sort"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Only explicit direct refs can discount a layout-only axis disagreement.
func directAxis(view *tapPublicView, n *protocol.Node, direction string) bool {
	if n == nil || view == nil || view.capture == nil {
		return false
	}
	if n.Axis != "" && scrollContainerAxisCompatible(nil, view, n, direction) {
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

func refTravel(extent int, amount string, minimum bool) (int, bool) {
	if !minimum {
		return scrollTravelForExtent(extent, amount)
	}
	d := minScrollTravel
	if amount == protocol.ScrollAmountStep {
		d = minScrollStepTravel
	}
	return d, extent-2*max(scrollEdgeMarginMin, extent/scrollEdgeMarginDivisor) >= d
}

func (f *refEvidence) extraAxes(vertical bool, old []int) []int {
	edges := map[int]bool{}
	add := func(r device.Rect) {
		r = r.Intersect(f.base)
		if r.Empty() {
			return
		}
		span := axisSpan(r, !vertical)
		edges[span.start] = true
		edges[span.end] = true
	}
	add(f.base)
	for i, m := range f.masks {
		if i%64 == 0 && f.view.planningCancelled() {
			return nil
		}
		add(m.rect)
		if len(edges) > 128 {
			return nil
		}
	}
	for i, n := range f.view.nodes {
		if i%64 == 0 && f.view.planningCancelled() {
			return nil
		}
		if n.Bounds == nil || f.background[f.view.info[n].rawIndex] {
			continue
		}
		if isScrollContainer(n) {
			add(rectFromBounds(n.Bounds))
		}
		if len(edges) > 128 {
			return nil
		}
	}
	sorted := make([]int, 0, len(edges))
	for x := range edges {
		sorted = append(sorted, x)
	}
	sort.Ints(sorted)
	type band struct{ width, dist, coord int }
	var bands []band
	center := orthogonalCenter(f.base, vertical)
	for i := 1; i < len(sorted); i++ {
		width := sorted[i] - sorted[i-1]
		if width < 16 {
			continue
		}
		x := sorted[i-1] + width/2
		duplicate := false
		for _, c := range old {
			if c == x {
				duplicate = true
			}
		}
		if !duplicate {
			bands = append(bands, band{width, max(center-x, x-center), x})
		}
	}
	sort.SliceStable(bands, func(i, j int) bool {
		if bands[i].width != bands[j].width {
			return bands[i].width > bands[j].width
		}
		return bands[i].dist < bands[j].dist
	})
	var out []int
	for _, b := range bands[:min(8, len(bands))] {
		out = append(out, b.coord)
	}
	return out
}

func planDirectScroll(projection *Projection, f *refEvidence, direction, amount string) (*scrollPlan, scrollAxesFailure) {
	return planScrollRoute(projection, f, direction, amount, "ref", scrollModeDirect, true, false)
}

// Only direct refs inherit the shape-based drawer exemption. Guarded
// delegates retain the original hard masks. Other selectors add only
// independently proven layer facts to the ordinary scroll-scope proof.
func scrollRouteFacts(v *tapPublicView, n *protocol.Node, direct, guard bool) *refEvidence {
	f := refFacts(v, n, true)
	if f == nil || direct {
		return f
	}
	i := 0
	for j := range f.background {
		if i%64 == 0 && v.planningCancelled() {
			return nil
		}
		i++
		if !f.order.above(f.target, j) {
			delete(f.background, j)
		}
	}
	f.soft = f.provenSoft
	if !guard {
		f.masks = f.provenMasks
		if f.denied && !f.base.Empty() {
			// Unknown-order masks are direct-ref guards only. Recheck
			// coverage without those masks before denying a fallback.
			rects := make([]device.Rect, 0, len(f.masks))
			for i, m := range f.masks {
				if i%64 == 0 && v.planningCancelled() {
					return nil
				}
				rects = append(rects, m.rect)
			}
			f.denied = rectUnionArea64(rects) >= rectArea64(f.base)
		}
	}
	return f
}

func scrollMaskFailure(f *refEvidence) scrollAxesFailure {
	blocked := scrollAxesFailure{reason: staticReasonTrajectoryBlocked}
	if f != nil {
		for i, m := range f.masks {
			if i%64 == 0 && f.view.planningCancelled() {
				return blocked
			}
			if m.owner != nil {
				blocked.blockingRefs = append(blocked.blockingRefs, m.owner.Ref)
			}
		}
	}
	return blocked
}

func planScrollRoute(projection *Projection, f *refEvidence, direction, amount, selector, mode string, direct, guard bool) (*scrollPlan, scrollAxesFailure) {
	if f == nil || f.denied || f.base.Empty() {
		return nil, scrollMaskFailure(f)
	}
	vertical, _ := scrollDirectionVertical(direction)
	clipped := projection.Capture.Nodes[f.target].Bounds.Intersect(projection.Capture.Display.Bounds())
	old := scrollOrthogonalCoords(clipped, f.base, vertical)
	// Search every allowed axis before relaxing background overlap. Only
	// the final pass can supply a rejection reason or blocking refs.
	passes := []*refEvidence{f}
	if len(f.soft) != 0 && f.soft[0].rect != f.base {
		strict := *f
		strict.masks = append(f.masks[:len(f.masks):len(f.masks)], f.soft...)
		passes = []*refEvidence{&strict, f}
	}
	var failure scrollAxesFailure
	for _, minimum := range []bool{false, true} {
		if minimum && !direct {
			break
		}
		for _, pass := range passes {
			if f.view.planningCancelled() {
				return nil, scrollAxesFailure{reason: staticReasonTrajectoryBlocked}
			}
			plan, fail := planScrollAxes(projection, f.target, clipped, direction, amount, selector, mode, pass, old, minimum)
			if plan == nil && direct {
				if extra := pass.extraAxes(vertical, old); len(extra) > 0 {
					var more scrollAxesFailure
					plan, more = planScrollAxes(projection, f.target, clipped, direction, amount, selector, mode, pass, extra, minimum)
					fail.blockingRefs = append(fail.blockingRefs, more.blockingRefs...)
					fail.blockingScrollNodes = append(fail.blockingScrollNodes, more.blockingScrollNodes...)
					if more.reason == staticReasonInsufficientTravel {
						fail.reason = more.reason
					}
				}
			}
			if plan != nil {
				plan.directRef, plan.guardRef = direct, guard
				return plan, scrollAxesFailure{}
			}
			failure = fail
		}
	}
	return nil, failure
}

func (f *refEvidence) supportsPrior(space *scrollScopeSpace, start, end scrollPoint, amount string) bool {
	if f == nil {
		return true
	}
	lo, hi := axisCoordinate(start, space.vertical), axisCoordinate(end, space.vertical)
	for _, s := range space.spans {
		if min(lo, hi) >= s.start && max(lo, hi) < s.end {
			_, ok := refTravel(s.length(), amount, true)
			return ok
		}
	}
	return false
}

func planStandardScroll(p *Projection, v *tapPublicView, n *protocol.Node, direction, amount, selector, mode string, guard bool) (*scrollPlan, scrollAxesFailure) {
	return planScrollRoute(p, scrollRouteFacts(v, n, false, guard), direction, amount, selector, mode, false, guard)
}
