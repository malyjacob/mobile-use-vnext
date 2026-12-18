package engine

import (
	"sort"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func scrollSegmentHit(a, b scrollPoint) func(device.Rect) bool {
	return func(r device.Rect) bool {
		if a.X == b.X {
			return a.X >= r.Left && a.X < r.Right && max(a.Y, b.Y) >= r.Top && min(a.Y, b.Y) < r.Bottom
		}
		return a.Y >= r.Top && a.Y < r.Bottom && max(a.X, b.X) >= r.Left && min(a.X, b.X) < r.Right
	}
}
func (f *refEvidence) stampScrollPlan(p *scrollPlan) {
	p.relaxLevel = f.relaxedLevel
	p.enclosingSigs = f.enclosingSignatures()
	if p.relaxLevel == relaxLevelL3 {
		hit := scrollSegmentHit(p.start, p.end)
		p.partialSigs = f.partialSignatures(protocol.ActionSwipe, hit)
		p.warnings = []protocol.WarningView{f.warning("overlapped_trajectory", protocol.ActionSwipe, hit)}
	}
}
func (p *scrollPlan) revalidateScrollRelaxation(f *refEvidence) *refEvidence {
	if p.relaxLevel >= relaxLevelL2 && !signaturesCovered(f.enclosingSignatures(), p.enclosingSigs, f.view.planningCancelled) {
		return nil
	}
	out := f.atLevel(p.relaxLevel)
	out.acceptSegment = func(a, b scrollPoint) bool {
		return p.relaxLevel != relaxLevelL3 || signaturesCovered(out.partialSignatures(protocol.ActionSwipe, scrollSegmentHit(a, b)), p.partialSigs, out.view.planningCancelled)
	}
	return out
}
func planOverlapScroll(p *Projection, f *refEvidence, direction, amount, selector, mode string, extend bool) *scrollPlan {
	vertical, _ := scrollDirectionVertical(direction)
	clipped := p.Capture.Nodes[f.target].Bounds.Intersect(p.Capture.Display.Bounds())
	axes := scrollOrthogonalCoords(clipped, f.base, vertical)
	edgeFacts := *f
	edgeFacts.masks = append(append([]tapBlockedRect(nil), f.masks...), f.partial...)
	if extend {
		axes = append(axes, edgeFacts.extraAxes(vertical, axes)...)
	}
	var best *scrollPlan
	var bestScore overlapScore
	bestTravel, bestDist := 0, 0
	for _, axis := range axes {
		if f.view.planningCancelled() {
			return nil
		}
		space, ok := scrollSpansWithFacts(p, f.target, clipped, direction, axis, f)
		if !ok {
			continue
		}
		for _, span := range space.spans {
			edges := []int{span.start, span.end}
			for i, m := range f.partial {
				if i%64 == 0 && f.view.planningCancelled() {
					return nil
				}
				if orthogonalContains(m.rect, axis, vertical) {
					v := axisSpan(m.rect, vertical)
					if v.start > span.start && v.start < span.end {
						edges = append(edges, v.start)
					}
					if v.end > span.start && v.end < span.end {
						edges = append(edges, v.end)
					}
				}
				if len(edges) > 128 {
					edges = []int{span.start, span.end}
					break
				}
			}
			sort.Ints(edges)
			edges = uniqueScrollEdges(edges)
			for i := 0; i < len(edges)-1; i++ {
				for j := i + 1; j < len(edges); j++ {
					if (i*len(edges)+j)%64 == 0 && f.view.planningCancelled() {
						return nil
					}
					rect := space.safeRect(clipped, scrollSpan{start: edges[i], end: edges[j]})
					for _, minimum := range []bool{false, true} {
						if minimum && !extend {
							break
						}
						a, b, ok := scrollGeometryTravel(rect, p.Capture.Display.Bounds(), direction, amount, axis, minimum)
						if !ok || !space.provesSegment(a, b, clipped, p.Capture.Display.Bounds()) || f.acceptSegment != nil && !f.acceptSegment(a, b) {
							continue
						}
						score := f.score(protocol.ActionSwipe, scrollSegmentHit(a, b))
						travel := absInt(axisCoordinate(a, vertical) - axisCoordinate(b, vertical))
						dist := absInt(axis - orthogonalCenter(f.base, vertical))
						if best == nil || score.less(bestScore) || score == bestScore && (travel > bestTravel || travel == bestTravel && dist < bestDist) {
							best = &scrollPlan{containerIndex: f.target, container: &p.Capture.Nodes[f.target], selector: selector, direction: direction, amount: amount, start: a, end: b, orthogonalCoord: axis, mode: mode}
							bestScore, bestTravel, bestDist = score, travel, dist
						}
					}
				}
			}
		}
	}
	return best
}
func uniqueScrollEdges(xs []int) []int {
	out := xs[:0]
	for _, x := range xs {
		if len(out) == 0 || out[len(out)-1] != x {
			out = append(out, x)
		}
	}
	return out
}
