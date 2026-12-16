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
	for _, m := range f.masks {
		add(m.rect)
		if len(edges) > 128 {
			return nil
		}
	}
	for _, n := range f.view.nodes {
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
	blocked := scrollAxesFailure{reason: staticReasonTrajectoryBlocked}
	if f == nil || f.denied || f.base.Empty() {
		return nil, blocked
	}
	vertical, _ := scrollDirectionVertical(direction)
	clipped := projection.Capture.Nodes[f.target].Bounds.Intersect(projection.Capture.Display.Bounds())
	old := scrollOrthogonalCoords(clipped, f.base, vertical)
	if len(f.background) > 0 {
		strict := *f
		strict.background = nil
		if plan, _ := planScrollAxes(projection, f.target, clipped, direction, amount, "ref", scrollModeDirect, &strict, old, false); plan != nil {
			return plan, scrollAxesFailure{}
		}
	}
	plan, failure := planScrollAxes(projection, f.target, clipped, direction, amount, "ref", scrollModeDirect, f, old, false)
	if plan != nil {
		return plan, failure
	}
	axes := append(old, f.extraAxes(vertical, old)...)
	if len(axes) > len(old) {
		plan, failure = planScrollAxes(projection, f.target, clipped, direction, amount, "ref", scrollModeDirect, f, axes[len(old):], false)
		if plan != nil {
			return plan, failure
		}
	}
	return planScrollAxes(projection, f.target, clipped, direction, amount, "ref", scrollModeDirect, f, axes, true)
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

// A delegated container inherits exclusions, never the extra lines, reduced
// travel or background exemptions of a directly selected container.
func planGuardedDelegate(p *Projection, v *tapPublicView, n *protocol.Node, index int, clipped device.Rect, op *protocol.Operation, mode string) (*scrollPlan, scrollAxesFailure) {
	facts := refFacts(v, n, true)
	if facts == nil || facts.denied {
		return nil, scrollAxesFailure{reason: staticReasonTrajectoryBlocked}
	}
	facts.background = nil
	vertical, _ := scrollDirectionVertical(op.Direction)
	axes := scrollOrthogonalCoords(clipped, facts.base, vertical)
	plan, failure := planScrollAxes(p, index, clipped, op.Direction, op.Amount, "ref", mode, facts, axes, false)
	if plan != nil {
		plan.directRef = false
		plan.guardRef = true
	}
	return plan, failure
}
