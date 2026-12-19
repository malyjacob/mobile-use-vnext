package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Travel is a function of the complete clipped viewport. Obstacles constrain
// the down point; they never redefine the length of a page.
func scrollTravelForExtent(extent int, amount string) (int, bool) {
	normalized, ok := normalizeScrollAmount(amount)
	if !ok || extent <= 0 {
		return 0, false
	}
	percent := scrollPagePercent
	switch normalized {
	case protocol.ScrollAmountStep:
		percent = scrollStepPercent
	case protocol.ScrollAmountHalf:
		percent = scrollHalfPercent
	case protocol.ScrollAmountFull:
		percent = scrollFullPercent
	}

	usable := extent - 2*(extent/scrollEdgeMarginDivisor)
	if extent < scrollEdgeMarginMin*scrollEdgeMarginDivisor {
		usable = int(int64(extent) * 80 / 100)
	}
	return max(scrollMinimum(normalized), int(int64(usable)*int64(percent)/100)), true
}

func scrollMinimum(amount string) int {
	if amount == protocol.ScrollAmountStep {
		return minScrollStepTravel
	}
	return minScrollTravel
}

func scrollInterior(screen device.Rect, density int) device.Rect {
	short := min(screen.Width(), screen.Height())
	edge := short / 20
	if density > 0 {
		edge = int(int64(density) * 32 / 160)
	}
	edge = min(max(scrollEdgeMarginMin, edge), short/6)
	return device.Rect{Left: screen.Left + edge, Top: screen.Top + edge, Right: screen.Right - edge, Bottom: screen.Bottom - edge}
}

type scrollGeometry struct {
	base, screen, starts, interior device.Rect
	vertical                       bool
	sign                           int // finger motion, opposite the requested content direction
	travel, minimum                int
	ideal                          scrollPoint
}

func newScrollGeometry(base, screen device.Rect, density int, dir, amount string) (scrollGeometry, bool) {
	vertical, ok := scrollDirectionVertical(dir)
	base = base.Intersect(screen)
	span := axisSpan(base, vertical)
	travel, valid := scrollTravelForExtent(span.length(), amount)
	if !ok || !valid || base.Empty() {
		return scrollGeometry{}, false
	}
	g := scrollGeometry{base: base, screen: screen, starts: base, interior: scrollInterior(screen, density), vertical: vertical, sign: 1, travel: travel, minimum: scrollMinimum(amount)}
	ideal := span.start + span.length()/2 - travel/2
	switch dir {
	case protocol.ScrollDirectionDown:
		g.starts.Top = max(base.Top, screen.Top+g.minimum)
		g.sign = -1
	case protocol.ScrollDirectionRight:
		g.starts.Left = max(base.Left, screen.Left+g.minimum)
		g.sign = -1
	case protocol.ScrollDirectionUp:
		g.starts.Bottom = min(base.Bottom, screen.Bottom-g.minimum)
	case protocol.ScrollDirectionLeft:
		g.starts.Right = min(base.Right, screen.Right-g.minimum)
	}
	if g.sign < 0 {
		ideal += travel
	}
	g.ideal = g.point(ideal, orthogonalCenter(base, vertical))
	return g, true
}

func (g scrollGeometry) point(axis, other int) scrollPoint {
	if g.vertical {
		return scrollPoint{X: other, Y: axis}
	}
	return scrollPoint{X: axis, Y: other}
}
func (g scrollGeometry) distanceToEdge(axis int) int {
	limit := axisSpan(g.screen, g.vertical)
	if g.sign < 0 {
		return axis - limit.start
	}
	return limit.end - 1 - axis
}
func (g scrollGeometry) validPrior(a, b scrollPoint) bool {
	if !g.starts.Contains(a.X, a.Y) || !g.screen.Contains(b.X, b.Y) || orthogonalCoordinate(a, g.vertical) != orthogonalCoordinate(b, g.vertical) {
		return false
	}
	d := g.sign * (axisCoordinate(b, g.vertical) - axisCoordinate(a, g.vertical))
	return d >= g.minimum && d <= g.travel+max(8, g.travel/50)
}

func scrollClamp(n, lo, hi int) int { return max(lo, min(n, hi)) }

// Select a point in one homogeneous start block. Fix the longest possible
// travel first. Only then prefer an in-container end and an inset start.
func (g scrollGeometry) representative(sub device.Rect) (scrollPoint, scrollPoint, int) {
	span := axisSpan(sub, g.vertical)
	orth := axisSpan(sub, !g.vertical)
	box := axisSpan(g.base, g.vertical)
	screen := axisSpan(g.screen, g.vertical)
	lo, hi := span.start, span.end-1
	d := g.travel
	if g.sign < 0 {
		d = min(d, hi-screen.start)
		lo = max(lo, screen.start+d)
		if box.start+d <= hi {
			lo = max(lo, box.start+d)
		}
	} else {
		d = min(d, screen.end-1-lo)
		hi = min(hi, screen.end-1-d)
		if box.end-1-d >= lo {
			hi = min(hi, box.end-1-d)
		}
	}
	pad := min(16, span.length()/4)
	if a, b := max(lo, span.start+pad), min(hi, span.end-1-pad); a <= b {
		lo, hi = a, b
	}
	axis := scrollClamp(axisCoordinate(g.ideal, g.vertical), lo, hi)
	pad = min(16, orth.length()/4)
	cross := scrollClamp(orthogonalCoordinate(g.ideal, g.vertical), orth.start+pad, orth.end-1-pad)
	return g.point(axis, cross), g.point(axis+g.sign*d, cross), d
}
