package engine

import (
	"context"
	"sort"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Controlled-scroll policy. These are service constants, never request fields;
// the static check and the fresh revalidation call the same geometry function.
const (
	scrollStepPercent       = 15
	scrollHalfPercent       = 30
	scrollPagePercent       = 60
	scrollFullPercent       = 85
	scrollEdgeMarginMin     = 24
	scrollEdgeMarginDivisor = 10
	minScrollTravel         = 48
	minScrollStepTravel     = 32
)

// A non-scroll wrapper delegates only to a scope covering at least half of it.
const scrollInnerFallbackMinCoverPercent int64 = 50

// The four travel-amount tiers drive one service-controlled gesture duration:
// a short step is deliberately slow so a released finger does not fling, and a
// full-page push is deliberately quick. The request never supplies a duration.
const (
	scrollDurationStepMS = 500
	scrollDurationHalfMS = 450
	scrollDurationPageMS = 400
	scrollDurationFullMS = 300
)

// Effect inference policy. coverage is an integer percent and consensus is an
// integer percent, so the decision is exact integer arithmetic.
const (
	effectMinAnchors         = 2
	effectMinDisplacementPx  = 4
	effectConsensusPercent   = 75
	effectNoMoveTolerancePx  = 1
	effectMaxSizeDeltaPx     = 1
	effectTurnoverMinPercent = 40
	effectCPUBudgetMS        = 100
	effectReasonPostFailed   = "post_observation_failed"
	effectReasonContainer    = "container_changed"
	effectReasonInsufficient = "insufficient_anchors"
	effectReasonCoverage     = "incomplete_coverage"
	effectReasonUnstable     = "unstable_post_frame"
	effectReasonMotion       = "ambiguous_motion"
	effectReasonSize         = "size_changed"
	effectReasonCPUBudget    = "cpu_budget"
)

// scrollPoint is one logical display point of a planned trajectory.
type scrollPoint struct {
	X, Y int
}

// scrollSpan is one half-open interval on the controlled-scroll axis. All
// interval algebra in this file uses half-open boundaries.
type scrollSpan struct {
	start, end int
}

func (s scrollSpan) length() int { return s.end - s.start }

// Nearest-scope sentinels of the shared traversal. A candidate whose nearest
// scroll scope has no usable source is blocked rather than promoted outward.
const (
	scrollScopeNone     = -1
	scrollScopeUnusable = -2
)

// scrollScopeSpace is the center-line scope reduction of one immutable public
// tree. The static planner and the fresh revalidation both reduce exactly this
// way; neither scans an ancestor chain per point.
type scrollScopeSpace struct {
	vertical            bool
	center              int
	public              device.Rect // published rectangle of the selected container
	base                scrollSpan  // axis interval of the raw clip intersected with public
	spans               []scrollSpan
	usedCoextensive     bool
	blockingScrollNodes []*protocol.Node
	blockingRefs        []string
}

func scrollDirectionVertical(direction string) (bool, bool) {
	switch direction {
	case protocol.ScrollDirectionUp, protocol.ScrollDirectionDown:
		return true, true
	case protocol.ScrollDirectionLeft, protocol.ScrollDirectionRight:
		return false, true
	default:
		return false, false
	}
}

func normalizeScrollAmount(amount string) (string, bool) {
	switch amount {
	case "", protocol.ScrollAmountPage:
		return protocol.ScrollAmountPage, true
	case protocol.ScrollAmountStep, protocol.ScrollAmountHalf, protocol.ScrollAmountFull:
		return amount, true
	default:
		return "", false
	}
}

func rectFromBounds(bounds *protocol.Bounds) device.Rect {
	return device.Rect{Left: bounds.Left, Top: bounds.Top,
		Right: bounds.Right, Bottom: bounds.Bottom}
}

// orthogonalCenter is the fixed off-axis coordinate of the trajectory. Only this
// coordinate is fixed by the service; the axis is planned from the safe spans.
func orthogonalCenter(rect device.Rect, vertical bool) int {
	if vertical {
		return rect.Left + rect.Width()/2
	}
	return rect.Top + rect.Height()/2
}

func orthogonalContains(rect device.Rect, center int, vertical bool) bool {
	if vertical {
		return center >= rect.Left && center < rect.Right
	}
	return center >= rect.Top && center < rect.Bottom
}

func axisSpan(rect device.Rect, vertical bool) scrollSpan {
	if vertical {
		return scrollSpan{start: rect.Top, end: rect.Bottom}
	}
	return scrollSpan{start: rect.Left, end: rect.Right}
}

func axisCoordinate(point scrollPoint, vertical bool) int {
	if vertical {
		return point.Y
	}
	return point.X
}

func orthogonalCoordinate(point scrollPoint, vertical bool) int {
	if vertical {
		return point.X
	}
	return point.Y
}

// subtractScrollSpans removes the union of the blocking intervals from the base
// interval. Empty, unordered, nested, duplicated and adjacent intervals are all
// handled by clip-sort-merge; adjacent intervals merge, so a one-pixel conflict
// never leaves a zero-width gap.
func subtractScrollSpans(base scrollSpan, blocked []scrollSpan) []scrollSpan {
	clipped := make([]scrollSpan, 0, len(blocked))
	for _, span := range blocked {
		start, end := span.start, span.end
		if start < base.start {
			start = base.start
		}
		if end > base.end {
			end = base.end
		}
		if start >= end {
			continue
		}
		clipped = append(clipped, scrollSpan{start: start, end: end})
	}
	sort.Slice(clipped, func(i, j int) bool {
		if clipped[i].start != clipped[j].start {
			return clipped[i].start < clipped[j].start
		}
		return clipped[i].end < clipped[j].end
	})
	var spans []scrollSpan
	cursor := base.start
	for _, span := range clipped {
		if span.end <= cursor {
			continue
		}
		if span.start > cursor {
			spans = append(spans, scrollSpan{start: cursor, end: span.start})
		}
		cursor = span.end
	}
	if cursor < base.end {
		spans = append(spans, scrollSpan{start: cursor, end: base.end})
	}
	return spans
}

// rawAncestorSet builds the raw ancestor set of the selected container once. A
// malformed parent relation fails closed instead of walking without a bound.
func rawAncestorSet(capture *device.Capture, want int) (map[int]bool, bool) {
	if capture == nil || want < 0 || want >= len(capture.Nodes) {
		return nil, false
	}
	ancestors := make(map[int]bool, 8)
	for parent := capture.Nodes[want].Parent; parent >= 0; {
		if parent >= len(capture.Nodes) || ancestors[parent] {
			return nil, false
		}
		ancestors[parent] = true
		parent = capture.Nodes[parent].Parent
	}
	return ancestors, true
}

func rawIsStrictDescendant(capture *device.Capture, ancestor, candidate int, state []uint8) (bool, bool) {
	if capture == nil || ancestor < 0 || ancestor >= len(capture.Nodes) ||
		candidate < 0 || candidate >= len(capture.Nodes) {
		return false, false
	}
	if candidate == ancestor {
		return false, true
	}
	var trail []int
	current := candidate
	for current >= 0 {
		if current >= len(capture.Nodes) {
			return false, false
		}
		switch state[current] {
		case 1:
			return false, false
		case 2:
			for _, visitedIndex := range trail {
				state[visitedIndex] = 2
			}
			return false, true
		case 3:
			for _, visitedIndex := range trail {
				state[visitedIndex] = 3
			}
			return true, true
		}
		if current == ancestor {
			for _, visitedIndex := range trail {
				state[visitedIndex] = 3
			}
			return true, true
		}
		state[current] = 1
		trail = append(trail, current)
		current = capture.Nodes[current].Parent
	}
	for _, visitedIndex := range trail {
		state[visitedIndex] = 2
	}
	return false, true
}

// scrollSafeSpansAt reduces the whole public tree to the provable intervals of
// the selected container along an explicit orthogonal coordinate. Coextensive
// descendant scroll containers (>=85% mutual width and height overlap) do not
// block the selected container.
func scrollSafeSpansAt(projection *Projection, want int, clipped device.Rect,
	direction string, orthogonalCoord int) (*scrollScopeSpace, bool) {
	return scrollSpansWithFacts(projection, want, clipped, direction, orthogonalCoord, nil)
}
func scrollSpansWithFacts(projection *Projection, want int, clipped device.Rect, direction string, orthogonalCoord int, f *refEvidence) (*scrollScopeSpace, bool) {
	vertical, ok := scrollDirectionVertical(direction)
	if !ok {
		return nil, false
	}
	space := &scrollScopeSpace{vertical: vertical, center: orthogonalCoord}
	if projection == nil || projection.Tree == nil || projection.Tree.Root == nil ||
		projection.Capture == nil || want < 0 || want >= len(projection.Capture.Nodes) {
		return nil, false
	}
	if clipped.Empty() {
		return nil, false
	}
	public, ok := publicBoundsByRawIndex(projection, want)
	if !ok {
		return nil, false
	}
	space.public = rectFromBounds(public)
	shared := clipped.Intersect(space.public)
	if f != nil {
		shared = shared.Intersect(f.base)
		if f.denied {
			return nil, false
		}
	}
	if shared.Empty() {
		return nil, false
	}
	if !orthogonalContains(shared, space.center, space.vertical) {
		return nil, false
	}
	space.base = axisSpan(shared, space.vertical)
	ancestors, ok := rawAncestorSet(projection.Capture, want)
	if !ok {
		return nil, false
	}
	screen := projection.Capture.Display.Bounds()
	wantRect := space.public
	if !screen.Empty() {
		wantRect = clipRectToScreen(space.public, screen)
	}
	if wantRect.Empty() {
		wantRect = shared
	}
	var coextensive map[int]bool
	var descendantState []uint8
	var blocked []scrollSpan
	var blockingScrollSeen map[string]struct{}
	var blockingRefSeen map[string]struct{}
	visited := make(map[*protocol.Node]struct{})
	nodeLimit := len(projection.Capture.Nodes) + 1
	malformed := false
	recordBlockingRef := func(ref string) {
		if ref == "" {
			return
		}
		if blockingRefSeen == nil {
			blockingRefSeen = map[string]struct{}{}
		}
		if _, exists := blockingRefSeen[ref]; exists {
			return
		}
		blockingRefSeen[ref] = struct{}{}
		space.blockingRefs = append(space.blockingRefs, ref)
	}
	var walk func(node *protocol.Node, depth, nearest int, nearestNode *protocol.Node)
	walk = func(node *protocol.Node, depth, nearest int, nearestNode *protocol.Node) {
		if node == nil || malformed {
			return
		}
		if f != nil && len(visited)%64 == 0 && f.view.planningCancelled() {
			malformed = true
			return
		}
		if _, seen := visited[node]; seen || len(visited) >= nodeLimit {
			malformed = true
			return
		}
		visited[node] = struct{}{}
		scope := nearest
		scopeNode := nearestNode
		if isScrollContainer(node) {
			if index, mapped := projection.Source[node.Ref]; mapped &&
				index >= 0 && index < len(projection.Capture.Nodes) {
				scope = index
				scopeNode = node
				if index != want && !ancestors[index] &&
					(coextensive == nil || !coextensive[index]) {
					descRect := rectFromBounds(node.Bounds)
					if !screen.Empty() {
						descRect = clipRectToScreen(descRect, screen)
					}
					if !descRect.Empty() && isCoextensiveRect(wantRect, descRect) {
						if descendantState == nil {
							descendantState = make([]uint8, len(projection.Capture.Nodes))
						}
						isDescendant, valid := rawIsStrictDescendant(
							projection.Capture, want, index, descendantState)
						if !valid {
							malformed = true
							return
						}
						if isDescendant {
							if coextensive == nil {
								coextensive = map[int]bool{}
							}
							coextensive[index] = true
							space.usedCoextensive = true
						}
					}
				}
			} else {
				scope = scrollScopeUnusable
				scopeNode = node
			}
		}
		if depth > 0 && !node.Context && node.Role != protocol.RoleRoot &&
			node.Bounds != nil && node.Bounds.Width() > 0 && node.Bounds.Height() > 0 &&
			orthogonalContains(rectFromBounds(node.Bounds), space.center, space.vertical) {
			nodeSpan := axisSpan(rectFromBounds(node.Bounds), space.vertical)
			overlapsBase := nodeSpan.end > space.base.start && nodeSpan.start < space.base.end
			switch {
			case f != nil && f.background[scope]:
				if !f.scrollBackgroundNode(scope, node) {
					blocked = append(blocked, nodeSpan)
					if overlapsBase {
						recordBlockingRef(node.Ref)
					}
				}
			case scope == scrollScopeNone:
			case scope == scrollScopeUnusable:
				blocked = append(blocked, nodeSpan)
				if overlapsBase {
					blockerRef := node.Ref
					if scopeNode != nil && scopeNode.Ref != "" {
						blockerRef = scopeNode.Ref
					}
					recordBlockingRef(blockerRef)
				}
			case scope == want || ancestors[scope] || (coextensive != nil && coextensive[scope]):
			default:
				blocked = append(blocked, nodeSpan)
				if overlapsBase {
					if scopeNode != nil && isScrollContainer(scopeNode) {
						if _, hasRect := publicNodeClippedRect(scopeNode, screen); hasRect {
							if blockingScrollSeen == nil {
								blockingScrollSeen = map[string]struct{}{}
							}
							if _, exists := blockingScrollSeen[scopeNode.Ref]; !exists {
								blockingScrollSeen[scopeNode.Ref] = struct{}{}
								space.blockingScrollNodes = append(space.blockingScrollNodes, scopeNode)
							}
						} else {
							recordBlockingRef(scopeNode.Ref)
						}
					} else {
						blockerRef := node.Ref
						if scopeNode != nil && scopeNode.Ref != "" {
							blockerRef = scopeNode.Ref
						}
						recordBlockingRef(blockerRef)
					}
				}
			}
		}
		for _, child := range node.Children {
			walk(child, depth+1, scope, scopeNode)
		}
	}
	walk(projection.Tree.Root, 0, scrollScopeNone, nil)
	if malformed {
		return nil, false
	}
	if f != nil {
		for i, m := range f.masks {
			if i%64 == 0 && f.view.planningCancelled() {
				return nil, false
			}
			if orthogonalContains(m.rect, orthogonalCoord, vertical) {
				blocked = append(blocked, axisSpan(m.rect, vertical))
				if m.owner != nil {
					recordBlockingRef(m.owner.Ref)
				}
			}
		}
	}
	space.spans = subtractScrollSpans(space.base, blocked)
	return space, true
}

// scrollSafeSpans reduces the whole public tree along the container's center line.
func scrollSafeSpans(projection *Projection, want int, clipped device.Rect,
	direction string) (*scrollScopeSpace, bool) {
	vertical, ok := scrollDirectionVertical(direction)
	if !ok || clipped.Empty() {
		return nil, false
	}
	return scrollSafeSpansAt(projection, want, clipped, direction, orthogonalCenter(clipped, vertical))
}

// longestSpan picks the longest provable interval. Equal lengths are ordered by
// the start side of the gesture, so the choice is deterministic.
func (space *scrollScopeSpace) longestSpan(direction string) (scrollSpan, bool) {
	preferLater := direction == protocol.ScrollDirectionDown ||
		direction == protocol.ScrollDirectionRight
	best := scrollSpan{}
	found := false
	for _, span := range space.spans {
		if !found {
			best, found = span, true
			continue
		}
		switch {
		case span.length() > best.length():
		case span.length() == best.length() && preferLater:
		case span.length() == best.length() && !preferLater && span.start < best.start:
		default:
			continue
		}
		best = span
	}
	return best, found
}

// safeRect replaces only the axis bounds of the clipped rectangle, so the fixed
// orthogonal edges of the container are preserved.
func (space *scrollScopeSpace) safeRect(clipped device.Rect, span scrollSpan) device.Rect {
	if space.vertical {
		return device.Rect{Left: clipped.Left, Top: span.start, Right: clipped.Right, Bottom: span.end}
	}
	return device.Rect{Left: span.start, Top: clipped.Top, Right: span.end, Bottom: clipped.Bottom}
}

// provesPoint reports whether one point is inside the screen, the raw clipped
// rectangle and the published container, sits exactly on the fixed center line
// and falls inside a provable interval.
func (space *scrollScopeSpace) provesPoint(point scrollPoint, clipped, screen device.Rect) bool {
	if !insideScrollRect(point, clipped) || !insideScrollRect(point, space.public) ||
		!insideScrollRect(point, screen) {
		return false
	}
	if orthogonalCoordinate(point, space.vertical) != space.center {
		return false
	}
	value := axisCoordinate(point, space.vertical)
	for _, span := range space.spans {
		if value >= span.start && value < span.end {
			return true
		}
	}
	return false
}

// provesSegment is the whole-segment proof: both endpoints must be provable and
// the closed segment between them must fit inside one single provable interval.
func (space *scrollScopeSpace) provesSegment(start, end scrollPoint, clipped, screen device.Rect) bool {
	if !space.provesPoint(start, clipped, screen) || !space.provesPoint(end, clipped, screen) {
		return false
	}
	low := axisCoordinate(start, space.vertical)
	high := axisCoordinate(end, space.vertical)
	if low > high {
		low, high = high, low
	}
	for _, span := range space.spans {
		if span.start <= low && high < span.end {
			return true
		}
	}
	return false
}

// scrollPlan is the static resolution of one controlled scroll attempt. It is
// computed before the work position is taken and never carries device state.
type scrollPlan struct {
	selection       *scrollPointSelection
	directRef       bool
	guardRef        bool
	containerIndex  int
	container       *device.RawNode
	selector        string // "ref" or "point"
	direction       string
	amount          string // never empty: one of step, half, page, full
	start, end      scrollPoint
	orthogonalCoord int
	mode            string
}

// scrollFrame is the fresh revalidation result: the frame that was read, its
// pure projection, the proven container and the actual injected trajectory.
type scrollFrame struct {
	capture         *device.Capture
	projection      *Projection
	container       *device.RawNode
	containerIndex  int
	direction       string
	amount          string // never empty: one of step, half, page, full
	start, end      scrollPoint
	orthogonalCoord int
	selector        string
	mode            string
}

func scrollTravelForExtent(extent int, amount string) (int, bool) {
	normalized, ok := normalizeScrollAmount(amount)
	if !ok || extent <= 0 {
		return 0, false
	}
	percent := scrollPagePercent
	minTravel := minScrollTravel
	switch normalized {
	case protocol.ScrollAmountStep:
		percent, minTravel = scrollStepPercent, minScrollStepTravel
	case protocol.ScrollAmountHalf:
		percent = scrollHalfPercent
	case protocol.ScrollAmountFull:
		percent = scrollFullPercent
	}
	margin := extent / scrollEdgeMarginDivisor
	if margin < scrollEdgeMarginMin {
		margin = scrollEdgeMarginMin
	}
	usable := extent - 2*margin
	if usable <= 0 {
		return 0, false
	}
	travel := int(int64(usable) * int64(percent) / 100)
	if travel < minTravel {
		return 0, false
	}
	return travel, true
}

// scrollDurationForAmount is the only mapping from one normalized travel amount
// to the injected gesture duration. An unknown amount keeps the page default so
// the caller never depends on the decimal value of an unvalidated string.
func scrollDurationForAmount(amount string) int {
	normalized, ok := normalizeScrollAmount(amount)
	if !ok {
		return scrollDurationPageMS
	}
	switch normalized {
	case protocol.ScrollAmountStep:
		return scrollDurationStepMS
	case protocol.ScrollAmountHalf:
		return scrollDurationHalfMS
	case protocol.ScrollAmountFull:
		return scrollDurationFullMS
	default:
		return scrollDurationPageMS
	}
}

// scrollGeometryAt computes a centered symmetric trajectory on an explicit
// orthogonal coordinate inside rect and screen without clamping.
func scrollGeometryAt(rect, screen device.Rect, direction, amount string,
	orthogonalCoord int) (scrollPoint, scrollPoint, bool) {
	return scrollGeometryTravel(rect, screen, direction, amount, orthogonalCoord, false)
}
func scrollGeometryTravel(rect, screen device.Rect, direction, amount string, orthogonalCoord int, minimum bool) (scrollPoint, scrollPoint, bool) {
	var start, end scrollPoint
	if rect.Empty() {
		return start, end, false
	}
	vertical, ok := scrollDirectionVertical(direction)
	if !ok {
		return start, end, false
	}
	safeStart, safeEnd := rect.Left, rect.Right
	if vertical {
		safeStart, safeEnd = rect.Top, rect.Bottom
	}
	travel, ok := refTravel(safeEnd-safeStart, amount, minimum)
	if !ok {
		return start, end, false
	}
	mid := tapSafeAverage(safeStart, safeEnd)
	low := mid - travel/2
	high := low + travel
	if vertical {
		switch direction {
		case protocol.ScrollDirectionDown:
			start = scrollPoint{X: orthogonalCoord, Y: high}
			end = scrollPoint{X: orthogonalCoord, Y: low}
		case protocol.ScrollDirectionUp:
			start = scrollPoint{X: orthogonalCoord, Y: low}
			end = scrollPoint{X: orthogonalCoord, Y: high}
		}
	} else {
		switch direction {
		case protocol.ScrollDirectionRight:
			start = scrollPoint{X: high, Y: orthogonalCoord}
			end = scrollPoint{X: low, Y: orthogonalCoord}
		case protocol.ScrollDirectionLeft:
			start = scrollPoint{X: low, Y: orthogonalCoord}
			end = scrollPoint{X: high, Y: orthogonalCoord}
		}
	}
	if !insideScrollRect(start, rect) || !insideScrollRect(end, rect) ||
		!insideScrollRect(start, screen) || !insideScrollRect(end, screen) {
		return scrollPoint{}, scrollPoint{}, false
	}
	return start, end, true
}

// scrollGeometry computes a centered symmetric trajectory on rect's center axis.
func scrollGeometry(rect, screen device.Rect, direction, amount string) (scrollPoint, scrollPoint, bool) {
	vertical, ok := scrollDirectionVertical(direction)
	if !ok || rect.Empty() {
		return scrollPoint{}, scrollPoint{}, false
	}
	return scrollGeometryAt(rect, screen, direction, amount, orthogonalCenter(rect, vertical))
}

func insideScrollRect(point scrollPoint, rect device.Rect) bool {
	return point.X >= rect.Left && point.X < rect.Right &&
		point.Y >= rect.Top && point.Y < rect.Bottom
}

// scrollEdges names the moving edge of one direction for the controlled plan
// log; it is a closed enum and never a coordinate.
func scrollEdges(direction string) (string, string) {
	switch direction {
	case protocol.ScrollDirectionDown:
		return "bottom", "top"
	case protocol.ScrollDirectionUp:
		return "top", "bottom"
	case protocol.ScrollDirectionRight:
		return "right", "left"
	case protocol.ScrollDirectionLeft:
		return "left", "right"
	}
	return "", ""
}

// isScrollContainer is the single container predicate: a public node directly
// usable as the scope of one controlled scroll attempt. No ancestor promotion.
func isScrollContainer(node *protocol.Node) bool {
	return node != nil && node.Role == protocol.RoleScroll && node.Role != protocol.RoleRoot &&
		!node.Context && node.Bounds != nil && hasAction(node, protocol.ActionSwipe) &&
		(node.Enabled == nil || *node.Enabled)
}

// scrollContainerAxisCompatible decides whether one published scroll container
// can carry the requested direction. It combines the explicit published axis
// (A) with the nested orthogonal flat-strip guard (C) that only applies while the
// axis is unknown. An explicit axis that proves the requested axis is never
// second-guessed by geometry, so a short vertical wheel stays usable.
func scrollContainerAxisCompatible(obs *observationState, view *tapPublicView,
	node *protocol.Node, direction string) bool {
	vertical, ok := scrollDirectionVertical(direction)
	if !ok || node == nil {
		return false
	}
	// A: an explicit axis is decisive. A conflict is rejected; an explicit match
	// is accepted without the C guard, so a short vertical wheel never fails the
	// flat-strip geometry rule.
	if node.Axis == protocol.AxisX || node.Axis == protocol.AxisY || node.Axis == protocol.AxisBoth {
		if vertical {
			return node.Axis == protocol.AxisY || node.Axis == protocol.AxisBoth
		}
		return node.Axis == protocol.AxisX || node.Axis == protocol.AxisBoth
	}
	// C: only the unknown axis is checked against nested orthogonal flat strips.
	if obs == nil || obs.Projection == nil || obs.Projection.Capture == nil ||
		view == nil || view.info == nil {
		return true
	}
	screen := obs.Projection.Capture.Display.Bounds()
	if screen.Empty() {
		return true
	}
	nodeRect, hasNodeRect := publicNodeClippedRect(node, screen)
	if !hasNodeRect {
		return true
	}
	outerRect, hasOuter := nearestNonCoextensiveScrollAncestorRect(view, node, nodeRect, screen)
	if !hasOuter {
		// A standalone scroll container is never rejected by its own flat ratio.
		return true
	}
	if vertical {
		if int64(nodeRect.Width()) >= 2*int64(nodeRect.Height()) &&
			int64(nodeRect.Height())*4 < int64(max(outerRect.Height(), screen.Height())) {
			return false
		}
		return true
	}
	if int64(nodeRect.Height()) >= 2*int64(nodeRect.Width()) &&
		int64(nodeRect.Width())*4 < int64(max(outerRect.Width(), screen.Width())) {
		return false
	}
	return true
}

// nearestNonCoextensiveScrollAncestorRect returns the clipping rectangle of the
// nearest published scroll-role ancestor that is not coextensive with node.
// Context nodes and the synthetic root are never candidates.
func nearestNonCoextensiveScrollAncestorRect(view *tapPublicView, node *protocol.Node,
	nodeRect, screen device.Rect) (device.Rect, bool) {
	if view == nil || node == nil || view.info == nil || nodeRect.Empty() {
		return device.Rect{}, false
	}
	visited := map[*protocol.Node]struct{}{node: {}}
	current := node
	for {
		info := view.info[current]
		if info == nil || info.parent == nil {
			return device.Rect{}, false
		}
		parent := info.parent
		if _, seen := visited[parent]; seen {
			return device.Rect{}, false
		}
		visited[parent] = struct{}{}
		if parent.Role == protocol.RoleRoot {
			return device.Rect{}, false
		}
		if !parent.Context && isScrollContainer(parent) {
			if outerRect, ok := publicNodeClippedRect(parent, screen); ok &&
				!isCoextensiveRect(nodeRect, outerRect) {
				return outerRect, true
			}
		}
		current = parent
	}
}

type scrollAxesFailure struct {
	noGeometry          bool
	reason              string
	blockingScrollNodes []*protocol.Node
	blockingRefs        []string
}

func scrollOrthogonalCoords(clipped, shared device.Rect, vertical bool) []int {
	if clipped.Empty() || shared.Empty() {
		return nil
	}
	var rawCoords [3]int
	if vertical {
		width := int64(clipped.Width())
		rawCoords = [3]int{
			clipped.Left + int(width/2),
			clipped.Left + int(width/4),
			clipped.Left + int(width*3/4),
		}
	} else {
		height := int64(clipped.Height())
		rawCoords = [3]int{
			clipped.Top + int(height/2),
			clipped.Top + int(height/4),
			clipped.Top + int(height*3/4),
		}
	}
	coords := make([]int, 0, 3)
	for _, coord := range rawCoords {
		if !orthogonalContains(shared, coord, vertical) {
			continue
		}
		duplicate := false
		for _, existing := range coords {
			if existing == coord {
				duplicate = true
				break
			}
		}
		if !duplicate {
			coords = append(coords, coord)
		}
	}
	return coords
}

func planScrollOnAxes(projection *Projection, wantIndex int, clipped device.Rect,
	direction, amount, selector, baseMode string) (*scrollPlan, scrollAxesFailure) {
	return planScrollAxes(projection, wantIndex, clipped, direction, amount, selector, baseMode, nil, nil, false)
}
func planScrollAxes(projection *Projection, wantIndex int, clipped device.Rect, direction, amount, selector, baseMode string, f *refEvidence, coords []int, minimum bool) (*scrollPlan, scrollAxesFailure) {
	vertical, ok := scrollDirectionVertical(direction)
	if !ok || projection == nil || projection.Capture == nil ||
		wantIndex < 0 || wantIndex >= len(projection.Capture.Nodes) || clipped.Empty() {
		return nil, scrollAxesFailure{noGeometry: true}
	}
	normalizedAmount, ok := normalizeScrollAmount(amount)
	if !ok {
		return nil, scrollAxesFailure{noGeometry: true}
	}
	public, ok := publicBoundsByRawIndex(projection, wantIndex)
	if !ok {
		return nil, scrollAxesFailure{noGeometry: true}
	}
	screen := projection.Capture.Display.Bounds()
	shared := clipped.Intersect(rectFromBounds(public))
	if shared.Empty() {
		return nil, scrollAxesFailure{noGeometry: true}
	}
	if coords == nil && f == nil {
		coords = scrollOrthogonalCoords(clipped, shared, vertical)
	}
	hadPositiveSpan := false
	allInsufficientTravel := true
	var blockingScrollNodes []*protocol.Node
	var blockingRefs []string
	seenScroll := map[string]struct{}{}
	seenRef := map[string]struct{}{}
	for _, coord := range coords {
		if f != nil && f.view.planningCancelled() {
			return nil, scrollAxesFailure{reason: staticReasonTrajectoryBlocked}
		}
		space, spaceOK := scrollSpansWithFacts(projection, wantIndex, clipped, direction, coord, f)
		if !spaceOK {
			allInsufficientTravel = false
			continue
		}
		for _, blocker := range space.blockingScrollNodes {
			if blocker == nil || blocker.Ref == "" {
				continue
			}
			if _, exists := seenScroll[blocker.Ref]; !exists {
				seenScroll[blocker.Ref] = struct{}{}
				blockingScrollNodes = append(blockingScrollNodes, blocker)
			}
		}
		for _, ref := range space.blockingRefs {
			if ref == "" {
				continue
			}
			if _, exists := seenRef[ref]; !exists {
				seenRef[ref] = struct{}{}
				blockingRefs = append(blockingRefs, ref)
			}
		}
		span, hasSpan := space.longestSpan(direction)
		if !hasSpan || span.length() <= 0 {
			if f == nil {
				allInsufficientTravel = false
			}
			continue
		}
		hadPositiveSpan = true
		if _, enoughTravel := refTravel(span.length(), normalizedAmount, minimum); !enoughTravel {
			continue
		}
		safe := space.safeRect(clipped, span)
		start, end, geometryOK := scrollGeometryTravel(safe, screen, direction, normalizedAmount, coord, minimum)
		if geometryOK && space.provesSegment(start, end, clipped, screen) {
			mode := baseMode
			if mode == scrollModeDirect && space.usedCoextensive {
				mode = scrollModeCoextensive
			}
			return &scrollPlan{
				containerIndex:  wantIndex,
				container:       &projection.Capture.Nodes[wantIndex],
				selector:        selector,
				direction:       direction,
				amount:          normalizedAmount,
				start:           start,
				end:             end,
				orthogonalCoord: coord,
				mode:            mode,
			}, scrollAxesFailure{}
		}
		allInsufficientTravel = false
	}
	reason := staticReasonTrajectoryBlocked
	if hadPositiveSpan && allInsufficientTravel {
		reason = staticReasonInsufficientTravel
	}
	return nil, scrollAxesFailure{
		reason:              reason,
		blockingScrollNodes: blockingScrollNodes,
		blockingRefs:        blockingRefs,
	}
}

// tryPlanScrollBase evaluates one scroll container on the 3 centered axes
// without triggering inner-scroll fallback or candidate dry-runs.
func tryPlanScrollBase(obs *observationState, view *tapPublicView, node *protocol.Node,
	direction string, amount string) bool {
	if obs == nil || obs.Projection == nil || obs.Projection.Capture == nil ||
		obs.Projection.Tree == nil || obs.Projection.Tree.Root == nil || node == nil {
		return false
	}
	normalizedAmount, ok := normalizeScrollAmount(amount)
	if !ok {
		return false
	}
	if _, validDir := scrollDirectionVertical(direction); !validDir {
		return false
	}
	if !isScrollContainer(node) {
		return false
	}
	if !scrollContainerAxisCompatible(obs, view, node, direction) {
		return false
	}
	screen := obs.Projection.Capture.Display.Bounds()
	if _, hasPublic := publicNodeClippedRect(node, screen); !hasPublic {
		return false
	}
	index, mapped := obs.Projection.Source[node.Ref]
	if !mapped || index < 0 || index >= len(obs.Projection.Capture.Nodes) {
		return false
	}
	clipped := obs.Projection.Capture.Nodes[index].Bounds.Intersect(screen)
	if clipped.Empty() {
		return false
	}
	plan, _ := planStandardScroll(obs.Projection, view, node, direction, normalizedAmount, "", "", false)
	return plan != nil
}

// resolveScrollPlan validates the scroll branch against the observation the
// caller read and computes the initial trajectory. It performs no device I/O
// and never claims; the returned plan is the only input of fresh revalidation.
func resolveScrollPlan(obs *observationState, operation *protocol.Operation) (*scrollPlan, *protocol.APIError) {
	if operation.Container == nil {
		return nil, protocol.Invalid("scroll 缺少 container")
	}
	if operation.Target != nil || operation.From != nil || operation.To != nil ||
		operation.Key != "" || operation.Text != "" || operation.DurationMS != 0 {
		return nil, protocol.Invalid("scroll 不接受 target/from/to/key/text/duration_ms")
	}
	direction := operation.Direction
	switch direction {
	case protocol.ScrollDirectionUp, protocol.ScrollDirectionDown,
		protocol.ScrollDirectionLeft, protocol.ScrollDirectionRight:
	default:
		return nil, protocol.Invalid("scroll direction 无效")
	}
	amount, ok := normalizeScrollAmount(operation.Amount)
	if !ok {
		return nil, protocol.Invalid("scroll amount 无效")
	}
	view, apiErr := collectTapPublicView(obs)
	if apiErr != nil {
		return nil, apiErr
	}
	if _, ok := ensureTapViewTopology(obs, view); !ok {
		return nil, tapHierarchyError()
	}
	normalizedOp := protocol.Operation{
		Type:      "scroll",
		Direction: direction,
		Amount:    amount,
	}
	if operation.Container.UseRef {
		return resolveScrollRefPlan(obs, view, &normalizedOp, operation.Container.Ref)
	}
	return resolveScrollPointPlan(obs, view, &normalizedOp,
		operation.Container.X, operation.Container.Y)
}

func resolveScrollRefPlan(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, ref string) (*scrollPlan, *protocol.APIError) {
	projection := obs.Projection
	screen := screenRectFromDisplay(obs.Screen)
	target, ok := findPublicNodeBounded(projection.Tree.Root, ref)
	if !ok {
		return nil, tapHierarchyError()
	}
	if target == nil {
		return nil, protocol.NewError(409, protocol.CodeNodeNotFound, "目标节点不存在")
	}
	if target.Role == protocol.RoleRoot {
		return nil, newScrollInvalidTargetError(tapStaticReasonRoot,
			tapStaticScopeTarget, target.Ref, "")
	}
	if target.Context {
		return nil, newScrollInvalidTargetError(tapStaticReasonContext,
			tapStaticScopeTarget, target.Ref, "")
	}
	targetRect, hasPublic := publicNodeClippedRect(target, screen)
	if !hasPublic {
		apiErr := newScrollInvalidTargetError(tapStaticReasonNoGeometry,
			tapStaticScopeTarget, target.Ref, "")
		entries := collectScrollAncestorAndPageCandidates(obs, view, target)
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, target, entries))
		return nil, apiErr
	}
	if target.Enabled != nil && !*target.Enabled {
		return nil, protocol.NewError(409, protocol.CodeNodeDisabled, "目标节点已禁用")
	}
	targetActions := tapPublicActions(target)
	if isScrollContainer(target) {
		facts := refFacts(view, target, true)
		if facts == nil {
			return nil, tapHierarchyError()
		}
		if facts.denied {
			if !directAxis(view, target, operation.Direction) {
				return nil, newScrollUnsupportedError(staticReasonAxisMismatch, tapStaticScopeTarget, target.Ref, "", targetActions, nil)
			}
			apiErr := newScrollNoSafeTrajectoryError(staticReasonTrajectoryBlocked, target.Ref)
			attachStaticBlockingRefs(apiErr, scrollMaskFailure(facts).blockingRefs)
			return nil, apiErr
		}
		var directErr *protocol.APIError
		if directAxis(view, target, operation.Direction) {
			plan, failure := planDirectScroll(projection, facts, operation.Direction, operation.Amount)
			if plan != nil {
				return plan, nil
			}
			directErr = newScrollNoSafeTrajectoryError(failure.reason, target.Ref)
			attachStaticBlockingRefs(directErr, failure.blockingRefs)
			if scrollContainerAxisCompatible(obs, view, target, operation.Direction) {
				if inner := tryUniqueInnerScrollFallback(obs, view, operation, target, targetRect, false, 0); inner != nil {
					return inner, nil
				}
				entries := collectNoSafeTrajectoryCandidates(obs, view, target, failure.blockingScrollNodes)
				attachStaticCandidates(directErr, buildFilteredScrollCandidates(obs, view, operation, target, entries))
				return nil, directErr
			}
		}
		// Step 1: fall back to the nearest axis-compatible parent scroll
		// container. The first container that proves a safe trajectory wins.
		var firstCompatErr *protocol.APIError
		for _, parent := range scrollRoleAncestors(view, target) {
			if !isScrollContainer(parent) {
				continue
			}
			if _, hasParentGeom := publicNodeClippedRect(parent, screen); !hasParentGeom {
				continue
			}
			if !scrollContainerAxisCompatible(obs, view, parent, operation.Direction) {
				continue
			}
			plan, planErr := planScrollContainer(obs, view, operation, parent, target, "ref",
				scrollModeAxisFallback, false)
			if planErr == nil {
				return plan, nil
			}
			if firstCompatErr == nil {
				firstCompatErr = planErr
			}
		}
		// Step 2: one uniquely executable axis-compatible inner container may
		// take over (for example a vertical list inside a horizontal pager).
		if innerPlan := tryUniqueInnerScrollFallback(obs, view, operation, target,
			targetRect, true, 0); innerPlan != nil {
			return innerPlan, nil
		}
		// Step 3: a compatible container that entered planning keeps its error.
		// Otherwise the mismatch is rejected before any claim.
		if firstCompatErr != nil {
			return nil, firstCompatErr
		}
		if directErr != nil {
			return nil, directErr
		}
		apiErr := newScrollUnsupportedError(staticReasonAxisMismatch,
			tapStaticScopeTarget, target.Ref, "", targetActions, nil)
		entries := collectScrollAncestorAndPageCandidates(obs, view, target)
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, target, entries))
		return nil, apiErr
	}
	// The normal projection emits RoleScroll with swipe. Defend against a
	// wire tree that has the role without the action.
	targetMissingSwipe := target.Role == protocol.RoleScroll
	ancestors := scrollRoleAncestors(view, target)
	if len(ancestors) == 0 {
		reason := staticReasonNotScrollable
		if targetMissingSwipe {
			reason = tapStaticReasonTargetMissingAction
		} else if innerPlan := tryUniqueInnerScrollFallback(obs, view, operation, target,
			targetRect, true, scrollInnerFallbackMinCoverPercent); innerPlan != nil {
			return innerPlan, nil
		}
		apiErr := newScrollUnsupportedError(reason,
			tapStaticScopeTarget, target.Ref, "", targetActions, nil)
		entries := collectPageScrollCandidates(obs, view, target.Ref)
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, target, entries))
		return nil, apiErr
	}
	nearest := ancestors[0]
	ancestorActions := tapPublicActions(nearest)
	_, hasAncestorGeom := publicNodeClippedRect(nearest, screen)
	if (nearest.Enabled != nil && !*nearest.Enabled) || !hasAncestorGeom {
		apiErr := newScrollUnsupportedError(tapStaticReasonAncestorInvalid,
			tapStaticScopeAncestor, nearest.Ref, nearest.Ref, targetActions, ancestorActions)
		entries := collectPageScrollCandidates(obs, view, nearest.Ref)
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, target, entries))
		return nil, apiErr
	}
	// For a wire scroll role without swipe, allow a compatible ancestor to
	// take over after the nearest scroll-role ancestor passes the checks above.
	missingSwipe := targetMissingSwipe || !hasAction(nearest, protocol.ActionSwipe)
	var firstCompatErr *protocol.APIError
	axisMismatch := false
	for index, ancestor := range ancestors {
		if !isScrollContainer(ancestor) {
			continue
		}
		if _, hasGeom := publicNodeClippedRect(ancestor, screen); !hasGeom {
			continue
		}
		if !scrollContainerAxisCompatible(obs, view, ancestor, operation.Direction) {
			axisMismatch = true
			continue
		}
		mode := scrollModeAncestorLift
		if index > 0 && !missingSwipe {
			mode = scrollModeAxisFallback
		}
		plan, planErr := planScrollContainer(obs, view, operation, ancestor, target, "ref", mode, true)
		if planErr == nil {
			return plan, nil
		}
		if firstCompatErr == nil {
			firstCompatErr = planErr
		}
	}
	if firstCompatErr != nil {
		return nil, firstCompatErr
	}
	if axisMismatch && !targetMissingSwipe {
		if innerPlan := tryUniqueInnerScrollFallback(obs, view, operation, target,
			targetRect, true, scrollInnerFallbackMinCoverPercent); innerPlan != nil {
			return innerPlan, nil
		}
	}
	if !axisMismatch && targetMissingSwipe {
		apiErr := newScrollUnsupportedError(tapStaticReasonTargetMissingAction,
			tapStaticScopeTarget, target.Ref, "", targetActions, nil)
		entries := collectScrollAncestorAndPageCandidates(obs, view, target)
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, target, entries))
		return nil, apiErr
	}
	reason := tapStaticReasonAncestorMissingAction
	if axisMismatch {
		reason = staticReasonAxisMismatch
	}
	apiErr := newScrollUnsupportedError(reason,
		tapStaticScopeAncestor, nearest.Ref, nearest.Ref, targetActions, ancestorActions)
	entries := collectPageScrollCandidates(obs, view, nearest.Ref)
	attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, target, entries))
	return nil, apiErr
}

func resolveScrollPointPlan(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, pointX, pointY int) (*scrollPlan, *protocol.APIError) {
	if !inScreen(pointX, pointY, obs.Screen) {
		return nil, protocol.NewError(422, protocol.CodeInvalidCoordinates, "坐标超出目标屏幕")
	}
	projection := obs.Projection
	screen := screenRectFromDisplay(obs.Screen)
	selection, hitNodes, hitSet := scrollPointHits(view, pointX, pointY)
	if selection == nil {
		return nil, tapHierarchyError()
	}
	if len(hitNodes) == 0 {
		apiErr := newScrollInvalidTargetError(staticReasonNoScrollContainer,
			tapStaticScopePoint, "", "")
		entries := collectPageScrollCandidates(obs, view, "")
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, nil, entries))
		return nil, apiErr
	}
	indices := selection.owners
	if selection.filtered() {
		indices = []int{selection.front}
	}
	innermost := make([]*protocol.Node, 0, len(indices))
	for i, index := range indices {
		if i%64 == 0 && view.planningCancelled() {
			return nil, tapHierarchyError()
		}
		innermost = append(innermost, view.byRaw[index])
	}
	if len(innermost) == 1 {
		primary := innermost[0]
		var primaryErr *protocol.APIError
		compatibleAttempted := false
		if scrollContainerAxisCompatible(obs, view, primary, operation.Direction) {
			compatibleAttempted = true
			plan, planErr := planScrollContainer(obs, view, operation, primary, primary, "point",
				scrollModePointInnermost, false)
			if planErr == nil {
				plan.selection = selection
				return plan, nil
			}
			primaryErr = planErr
		}
		// A failed line search may fall back to an ancestor. A proven
		// full cover of the selected container cannot be bypassed that way.
		if len(hitNodes) > 1 && view.info[primary].parent != view.tree.Root {
			f := scrollRouteFacts(view, primary, false, false)
			if f == nil {
				return nil, tapHierarchyError()
			}
			if f.denied {
				if primaryErr != nil {
					return nil, primaryErr
				}
				return nil, newScrollUnsupportedError(staticReasonAxisMismatch,
					tapStaticScopePoint, "", "", tapPublicActions(primary), nil)
			}
		}
		var fallbackTrajectoryErr *protocol.APIError
		visited := map[*protocol.Node]struct{}{}
		for current := view.info[primary]; current != nil && current.parent != nil; {
			parent := current.parent
			if _, seen := visited[parent]; seen {
				break
			}
			visited[parent] = struct{}{}
			if parent.Role == protocol.RoleRoot {
				break
			}
			if hitSet[parent] &&
				scrollContainerAxisCompatible(obs, view, parent, operation.Direction) {
				compatibleAttempted = true
				fallbackPlan, fallbackErr := planScrollContainer(obs, view, operation, parent, primary,
					"point", scrollModePointFallback, false)
				if fallbackErr == nil {
					fallbackPlan.selection = selection
					return fallbackPlan, nil
				}
				if fallbackTrajectoryErr == nil && fallbackErr.Code == protocol.CodeNoSafeTrajectory {
					fallbackTrajectoryErr = fallbackErr
				}
				if primaryErr == nil {
					primaryErr = fallbackErr
				}
			}
			current = view.info[parent]
		}
		if !compatibleAttempted {
			// No compatible container ever reached trajectory planning: the
			// point only sits on an axis-conflicting scroll stack.
			apiErr := newScrollUnsupportedError(staticReasonAxisMismatch,
				tapStaticScopePoint, "", "", tapPublicActions(primary), nil)
			entries := collectPageScrollCandidates(obs, view, primary.Ref)
			attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, primary, entries))
			return nil, apiErr
		}
		if primaryErr != nil &&
			primaryErr.Code != protocol.CodeNoSafeTrajectory && fallbackTrajectoryErr != nil {
			return nil, fallbackTrajectoryErr
		}
		if primaryErr != nil {
			return nil, primaryErr
		}
		return nil, newScrollNoSafeTrajectoryError(staticReasonTrajectoryBlocked, primary.Ref)
	}
	type pointCandidate struct {
		node       *protocol.Node
		area       int64
		order      int
		plan       *scrollPlan
		executable bool
	}
	evaluated := make([]pointCandidate, 0, len(innermost))
	var uniquePlan *scrollPlan
	executableCount := 0
	compatibleCount := 0
	for i, candidate := range innermost {
		if i%64 == 0 && view.planningCancelled() {
			return nil, tapHierarchyError()
		}
		clipped, _ := publicNodeClippedRect(candidate, screen)
		compatible := scrollContainerAxisCompatible(obs, view, candidate, operation.Direction)
		if compatible {
			compatibleCount++
		}
		var plan *scrollPlan
		if compatible {
			plan, _ = planStandardScroll(projection, view, candidate,
				operation.Direction, operation.Amount, "point", scrollModePointDisambiguated, false)
		}
		executable := plan != nil
		if executable {
			executableCount++
			uniquePlan = plan
		}
		evaluated = append(evaluated, pointCandidate{
			node:       candidate,
			area:       rectArea64(clipped),
			order:      tapPublicOrder(view, candidate),
			plan:       plan,
			executable: executable,
		})
	}
	if compatibleCount == 0 {
		// Every competing innermost container conflicts with the request axis, so
		// no disambiguation or common-ancestor planning is meaningful.
		apiErr := newScrollUnsupportedError(staticReasonAxisMismatch,
			tapStaticScopePoint, "", "", tapPublicActions(innermost[0]), nil)
		entries := collectPageScrollCandidates(obs, view, "")
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, nil, entries))
		return nil, apiErr
	}
	if executableCount == 1 && uniquePlan != nil &&
		!selection.behind(view, newTouchLayers(view.capture, view.topology, view), uniquePlan.containerIndex) {
		uniquePlan.selection = selection
		return uniquePlan, nil
	}
	sort.Slice(evaluated, func(left, right int) bool {
		if evaluated[left].area != evaluated[right].area {
			return evaluated[left].area < evaluated[right].area
		}
		return evaluated[left].order < evaluated[right].order
	})
	type scoredAncestor struct {
		node  *protocol.Node
		area  int64
		order int
	}
	var commonAncestors []scoredAncestor
	for i, node := range hitNodes {
		if i%64 == 0 && view.planningCancelled() {
			return nil, tapHierarchyError()
		}
		isCommon := true
		for j, leaf := range innermost {
			if j%64 == 0 && view.planningCancelled() {
				return nil, tapHierarchyError()
			}
			if !isPublicAncestor(view, node, leaf) {
				isCommon = false
				break
			}
		}
		if !isCommon {
			continue
		}
		if !tryPlanScrollBase(obs, view, node, operation.Direction, operation.Amount) {
			continue
		}
		clipped, ok := publicNodeClippedRect(node, screen)
		if !ok {
			continue
		}
		commonAncestors = append(commonAncestors, scoredAncestor{
			node:  node,
			area:  rectArea64(clipped),
			order: tapPublicOrder(view, node),
		})
	}
	sort.Slice(commonAncestors, func(left, right int) bool {
		if commonAncestors[left].area != commonAncestors[right].area {
			return commonAncestors[left].area < commonAncestors[right].area
		}
		return commonAncestors[left].order < commonAncestors[right].order
	})
	entries := make([]candidateEntry, 0, len(evaluated)+len(commonAncestors))
	for _, item := range evaluated {
		if item.executable {
			entries = append(entries, candidateEntry{
				node:     item.node,
				relation: candidateRelationCompeting,
			})
		}
	}
	for _, item := range commonAncestors {
		entries = append(entries, candidateEntry{
			node:     item.node,
			relation: candidateRelationAncestor,
		})
	}
	for _, item := range evaluated {
		if !item.executable {
			entries = append(entries, candidateEntry{
				node:     item.node,
				relation: candidateRelationCompeting,
			})
		}
	}
	apiErr := newScrollAmbiguousPointError()
	attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, nil, entries))
	return nil, apiErr
}

func planScrollContainer(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, container, want *protocol.Node, selector, baseMode string,
	liftedFromAncestor bool) (*scrollPlan, *protocol.APIError) {
	projection := obs.Projection
	screen := projection.Capture.Display.Bounds()
	index, mapped := projection.Source[container.Ref]
	if !mapped || index < 0 || index >= len(projection.Capture.Nodes) {
		return nil, tapHierarchyError()
	}
	raw := &projection.Capture.Nodes[index]
	clipped := raw.Bounds.Intersect(screen)
	publicRect, hasPublic := publicNodeClippedRect(container, screen)
	if !hasPublic || clipped.Empty() || clipped.Intersect(publicRect).Empty() {
		if liftedFromAncestor {
			apiErr := newScrollInvalidTargetError(tapStaticReasonNoGeometry,
				tapStaticScopeAncestor, container.Ref, container.Ref)
			entries := collectPageScrollCandidates(obs, view, container.Ref)
			attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, want, entries))
			return nil, apiErr
		}
		apiErr := newScrollInvalidTargetError(tapStaticReasonNoGeometry,
			tapStaticScopeTarget, container.Ref, "")
		entries := collectScrollAncestorAndPageCandidates(obs, view, container)
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, want, entries))
		return nil, apiErr
	}
	plan, failure := planStandardScroll(projection, view, container, operation.Direction,
		operation.Amount, selector, baseMode, selector == "ref" && isScrollContainer(want))
	if plan != nil {
		return plan, nil
	}
	if failure.noGeometry {
		if liftedFromAncestor {
			apiErr := newScrollInvalidTargetError(tapStaticReasonNoGeometry,
				tapStaticScopeAncestor, container.Ref, container.Ref)
			entries := collectPageScrollCandidates(obs, view, container.Ref)
			attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, want, entries))
			return nil, apiErr
		}
		apiErr := newScrollInvalidTargetError(tapStaticReasonNoGeometry,
			tapStaticScopeTarget, container.Ref, "")
		entries := collectScrollAncestorAndPageCandidates(obs, view, container)
		attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, want, entries))
		return nil, apiErr
	}
	apiErr := newScrollNoSafeTrajectoryError(failure.reason, container.Ref)
	entries := collectNoSafeTrajectoryCandidates(obs, view, container, failure.blockingScrollNodes)
	attachStaticCandidates(apiErr, buildFilteredScrollCandidates(obs, view, operation, want, entries))
	attachStaticBlockingRefs(apiErr, failure.blockingRefs)
	return nil, apiErr
}

func tryUniqueInnerScrollFallback(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, want *protocol.Node, wantRect device.Rect,
	allowCoextensive bool, minCoverPercent int64) *scrollPlan {
	projection := obs.Projection
	screen := projection.Capture.Display.Bounds()
	var overlayCtx *scrollOverlayContext
	type innerCandidate struct {
		node *protocol.Node
		rect device.Rect
		plan *scrollPlan
	}
	var executable []innerCandidate
	var walk func(node *protocol.Node)
	walk = func(parent *protocol.Node) {
		if view.planningCancelled() {
			return
		}
		for _, node := range parent.Children {
			if node == nil {
				continue
			}
			walk(node)
			if !isScrollContainer(node) || !scrollContainerAxisCompatible(obs, view, node, operation.Direction) {
				continue
			}
			descRect, ok := publicNodeClippedRect(node, screen)
			if !ok || (!allowCoextensive && isCoextensiveRect(wantRect, descRect)) ||
				(minCoverPercent > 0 && !rectOverlapAtLeast(wantRect, descRect, minCoverPercent)) {
				continue
			}
			index, mapped := projection.Source[node.Ref]
			if !mapped || index < 0 || index >= len(projection.Capture.Nodes) {
				continue
			}
			if overlayCtx == nil {
				overlayCtx = newScrollOverlayContext(obs, view)
			}
			// Keep the diagnostic exemption for external scrims out of admission.
			if isScrollCandidateOverlayOccluded(overlayCtx, nil, node, operation.Direction, operation.Amount) {
				continue
			}
			plan, _ := planStandardScroll(projection, view, node, operation.Direction,
				operation.Amount, "ref", scrollModeInnerFallback, isScrollContainer(want))
			if plan != nil {
				executable = append(executable, innerCandidate{node: node, rect: descRect, plan: plan})
			}
		}
	}
	walk(want)
	if len(executable) == 0 || view.planningCancelled() {
		return nil
	}
	collapsed := make([]innerCandidate, 0, len(executable))
	for _, candidate := range executable {
		wrappedByDescendant := false
		for j, other := range executable {
			if j%64 == 0 && view.planningCancelled() {
				return nil
			}
			if other.node == candidate.node {
				continue
			}
			if isPublicAncestor(view, candidate.node, other.node) &&
				isCoextensiveRect(candidate.rect, other.rect) {
				wrappedByDescendant = true
				break
			}
		}
		if !wrappedByDescendant {
			collapsed = append(collapsed, candidate)
		}
	}
	if len(collapsed) == 1 {
		return collapsed[0].plan
	}
	return nil
}

// scrollRoleAncestors lists every published scroll-role ancestor of node,
// nearest first. Context subtrees and the synthetic root are never included; the
// walk is bounded by a visited set so a malformed parent cycle cannot loop.
func scrollRoleAncestors(view *tapPublicView, node *protocol.Node) []*protocol.Node {
	if view == nil || node == nil || view.info == nil {
		return nil
	}
	var ancestors []*protocol.Node
	visited := map[*protocol.Node]struct{}{node: {}}
	for current := node; ; {
		info := view.info[current]
		if info == nil || info.parent == nil {
			return ancestors
		}
		parent := info.parent
		if _, seen := visited[parent]; seen {
			return ancestors
		}
		visited[parent] = struct{}{}
		if parent.Role == protocol.RoleRoot {
			return ancestors
		}
		if !parent.Context && parent.Role == protocol.RoleScroll {
			ancestors = append(ancestors, parent)
		}
		current = parent
	}
}

func collectScrollAncestorAndPageCandidates(obs *observationState, view *tapPublicView,
	target *protocol.Node) []candidateEntry {
	if obs == nil || view == nil || target == nil {
		return nil
	}
	screen := screenRectFromDisplay(obs.Screen)
	var entries []candidateEntry
	visited := map[*protocol.Node]struct{}{}
	for current := view.info[target]; current != nil && current.parent != nil; {
		parent := current.parent
		if _, seen := visited[parent]; seen {
			break
		}
		visited[parent] = struct{}{}
		if parent.Role == protocol.RoleRoot {
			break
		}
		if isScrollContainer(parent) {
			if _, ok := publicNodeClippedRect(parent, screen); ok {
				entries = append(entries, candidateEntry{
					node:     parent,
					relation: candidateRelationAncestor,
				})
			}
		}
		current = view.info[parent]
	}
	entries = append(entries, collectPageScrollCandidates(obs, view, target.Ref)...)
	return entries
}

func collectNoSafeTrajectoryCandidates(obs *observationState, view *tapPublicView,
	want *protocol.Node, blockingScrollNodes []*protocol.Node) []candidateEntry {
	if obs == nil || view == nil || want == nil {
		return nil
	}
	screen := screenRectFromDisplay(obs.Screen)
	type scoredCandidate struct {
		node     *protocol.Node
		relation string
		area     int64
		order    int
	}
	seen := map[string]struct{}{}
	found := make([]scoredCandidate, 0)
	var walk func(node *protocol.Node)
	walk = func(node *protocol.Node) {
		if node == nil {
			return
		}
		if isScrollContainer(node) && node.Ref != "" {
			if _, exists := seen[node.Ref]; !exists {
				if clipped, ok := publicNodeClippedRect(node, screen); ok {
					seen[node.Ref] = struct{}{}
					found = append(found, scoredCandidate{
						node:     node,
						relation: candidateRelationChild,
						area:     rectArea64(clipped),
						order:    tapPublicOrder(view, node),
					})
				}
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, child := range want.Children {
		walk(child)
	}
	for _, blocker := range blockingScrollNodes {
		if blocker == nil || blocker == want || blocker.Ref == "" || !isScrollContainer(blocker) {
			continue
		}
		if _, exists := seen[blocker.Ref]; exists {
			continue
		}
		if isPublicAncestor(view, want, blocker) {
			continue
		}
		if clipped, ok := publicNodeClippedRect(blocker, screen); ok {
			seen[blocker.Ref] = struct{}{}
			found = append(found, scoredCandidate{
				node:     blocker,
				relation: candidateRelationOverlapping,
				area:     rectArea64(clipped),
				order:    tapPublicOrder(view, blocker),
			})
		}
	}
	sort.Slice(found, func(left, right int) bool {
		if found[left].area != found[right].area {
			return found[left].area > found[right].area
		}
		return found[left].order < found[right].order
	})
	entries := make([]candidateEntry, 0, len(found))
	for _, item := range found {
		entries = append(entries, candidateEntry{
			node:     item.node,
			relation: item.relation,
		})
	}
	return entries
}

func newScrollInvalidTargetError(reason, scope, scopeRef, ancestorRef string) *protocol.APIError {
	message := "目标节点没有可用几何"
	switch reason {
	case tapStaticReasonRoot:
		message = "root 节点不能作为滚动目标"
	case tapStaticReasonContext:
		message = "context 节点不能作为滚动目标"
	case staticReasonNoScrollContainer:
		message = "该坐标不落在可滚动容器内"
	case tapStaticReasonNoGeometry:
		if scope == tapStaticScopeAncestor {
			message = "滚动祖先没有可用几何"
		}
	}
	apiErr := protocol.NewError(422, protocol.CodeInvalidTarget, message).
		WithDetail("reason", reason).
		WithDetail("scope", scope)
	if scope != tapStaticScopePoint && scopeRef != "" {
		apiErr.WithDetail("scope_ref", scopeRef)
	}
	if ancestorRef != "" {
		apiErr.WithDetail("ancestor_ref", ancestorRef)
	}
	return apiErr
}

func newScrollUnsupportedError(reason, scope, scopeRef, ancestorRef string,
	targetActions, ancestorActions []string) *protocol.APIError {
	message := "目标节点不支持滚动操作"
	switch reason {
	case tapStaticReasonTargetMissingAction:
		message = "滚动容器缺少滑动能力"
	case staticReasonNotScrollable:
		message = "目标节点及其祖先中不存在可滚动容器"
	case tapStaticReasonAncestorInvalid:
		message = "最近的滚动祖先不可用"
	case tapStaticReasonAncestorMissingAction:
		message = "最近的滚动祖先缺少滑动能力"
	case staticReasonAxisMismatch:
		message = "滚动容器轴向与请求方向不匹配"
	}
	apiErr := protocol.NewError(422, protocol.CodeNodeUnsupported, message).
		WithDetail("reason", reason).
		WithDetail("scope", scope).
		WithDetail("target_actions", targetActions)
	if scopeRef != "" {
		apiErr.WithDetail("scope_ref", scopeRef)
	}
	if ancestorRef != "" {
		apiErr.WithDetail("ancestor_ref", ancestorRef)
	}
	if ancestorActions != nil {
		apiErr.WithDetail("ancestor_actions", ancestorActions)
	}
	return apiErr
}

func newScrollAmbiguousPointError() *protocol.APIError {
	return protocol.NewError(422, protocol.CodeAmbiguousPoint,
		"坐标落在多个竞争的可滚动容器上，请使用 container.ref 指定容器").
		WithDetail("reason", staticReasonCompetingScrollContainers).
		WithDetail("scope", tapStaticScopePoint)
}

func newScrollNoSafeTrajectoryError(reason, scopeRef string) *protocol.APIError {
	message := "滚动容器各探测轴线均被阻塞，无法生成可证明的滚动轨迹"
	if reason == staticReasonInsufficientTravel {
		message = "滚动容器安全区间不足，无法生成满足最小行程的滚动轨迹"
	}
	return protocol.NewError(422, protocol.CodeNoSafeTrajectory, message).
		WithDetail("reason", reason).
		WithDetail("scope", tapStaticScopeTarget).
		WithDetail("scope_ref", scopeRef)
}

// publicNodeByRawIndex maps one raw capture node back to its published node.
// Only published, non-context nodes are mapped; the synthetic root maps to the
// raw root.
func publicNodeByRawIndex(projection *Projection, index int) *protocol.Node {
	if projection == nil || projection.Tree == nil || projection.Tree.Root == nil {
		return nil
	}
	for ref, rawIndex := range projection.Source {
		if rawIndex == index {
			node, ok := findPublicNodeBounded(projection.Tree.Root, ref)
			if !ok {
				return nil
			}
			return node
		}
	}
	return nil
}

// publicBoundsByRawIndex returns the published bounds of one raw node. A node
// without a positive published rectangle has no usable public bounds.
func publicBoundsByRawIndex(projection *Projection, index int) (*protocol.Bounds, bool) {
	node := publicNodeByRawIndex(projection, index)
	if node == nil || node.Bounds == nil {
		return nil, false
	}
	return node.Bounds, true
}

// intervalOverlapRatio is relative to the shorter interval, so an axial
// stretch does not by itself make a scroll container look like a different
// scope. Bounds are half-open.
func intervalOverlapRatio(a, b scrollSpan) float64 {
	if a.length() <= 0 || b.length() <= 0 {
		return 0
	}
	overlap := min(a.end, b.end) - max(a.start, b.start)
	if overlap <= 0 {
		return 0
	}
	return float64(overlap) / float64(min(a.length(), b.length()))
}

// sameScrollScope separates container identity from trajectory planning. The
// container may stretch or move along the requested axis, but a meaningful
// axial overlap and stable cross-axis edges are both required.
func sameScrollScope(oldRect, freshRect, oldScreen, freshScreen device.Rect,
	direction string) bool {
	if oldRect.Empty() || freshRect.Empty() {
		return false
	}
	oldClipped := oldRect.Intersect(oldScreen)
	freshClipped := freshRect.Intersect(freshScreen)
	if oldClipped.Empty() || freshClipped.Empty() {
		return false
	}
	switch direction {
	case protocol.ScrollDirectionUp, protocol.ScrollDirectionDown:
		oldAxis := scrollSpan{start: oldClipped.Top, end: oldClipped.Bottom}
		freshAxis := scrollSpan{start: freshClipped.Top, end: freshClipped.Bottom}
		if intervalOverlapRatio(oldAxis, freshAxis) < 0.5 {
			return false
		}
		tolerance := max(8, min(oldClipped.Width(), freshClipped.Width())/50)
		return absInt(oldClipped.Left-freshClipped.Left) <= tolerance &&
			absInt(oldClipped.Right-freshClipped.Right) <= tolerance
	case protocol.ScrollDirectionLeft, protocol.ScrollDirectionRight:
		oldAxis := scrollSpan{start: oldClipped.Left, end: oldClipped.Right}
		freshAxis := scrollSpan{start: freshClipped.Left, end: freshClipped.Right}
		if intervalOverlapRatio(oldAxis, freshAxis) < 0.5 {
			return false
		}
		tolerance := max(8, min(oldClipped.Height(), freshClipped.Height())/50)
		return absInt(oldClipped.Top-freshClipped.Top) <= tolerance &&
			absInt(oldClipped.Bottom-freshClipped.Bottom) <= tolerance
	}
	return false
}

// revalidateScrollTarget proves the container is still the same source node,
// then proves or replans its trajectory from the fresh public tree. A rejection
// returns the frame it already read so the caller path can deliver it as fresh
// evidence.
func (e *Engine) revalidateScrollTarget(work *workState, obs *observationState,
	plan *scrollPlan, attempt int) (*device.Capture, *scrollFrame, *protocol.APIError) {
	if work == nil || plan == nil || plan.container == nil {
		return nil, nil, protocol.NewError(503, protocol.CodeHierarchyFailed,
			"实时目标重验失败")
	}
	if obs == nil || obs.Projection == nil || obs.Projection.Capture == nil ||
		obs.Projection.Tree == nil {
		return nil, nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "实时目标重验失败")
	}
	capture, _, apiErr := e.captureForActRevalidation(work)
	if apiErr != nil {
		return nil, nil, apiErr
	}
	if err := foregroundMatches(obs.Foreground, capture.Foreground); err != nil {
		return capture, nil, err
	}
	if _, topoErr := validateTapRawTopology(capture); topoErr != nil {
		return capture, nil, topoErr
	}
	qualityState := protocol.QualityUnknown
	if obs.Quality != nil && obs.Quality.State != "" {
		qualityState = obs.Quality.State
	}
	revoked := func() bool { return e.workRevoked(work) }
	match, matchState := e.probeActNodeWith(work.Ctx, revoked,
		obs.Projection.Capture, capture, plan.container,
		actMatchOptionsForOperation("scroll"))
	switch matchState {
	case actProbeUnique:
	case actProbeCancelled:
		e.actTargetLog(work.OperationID, actTargetProbeOutcome(matchState), 0, attempt)
		return capture, nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		e.actTargetLog(work.OperationID, actTargetProbeOutcome(matchState), 0, attempt)
		return capture, nil, protocol.NewError(503, protocol.CodeHierarchyFailed,
			"实时目标重验失败")
	case actProbeNone, actProbeAmbiguous:
		e.actTargetLog(work.OperationID, actTargetProbeOutcome(matchState), 0, attempt)
		changedErr := probeTargetChangedError(matchState, match, "滚动容器或实际轨迹已变化，本次未派发")
		attachChangedRef(work.Ctx, changedErr, obs, capture, plan.container,
			actMatchOptionsForOperation("scroll"))
		reason, _ := changedErr.Details["reason"].(string)
		e.logScrollRevalidate(work.OperationID, false, false, false, false, qualityState, reason)
		return capture, nil, changedErr
	default:
		e.actTargetLog(work.OperationID, actTargetProbeOutcome(matchState), 0, attempt)
		return capture, nil, protocol.NewError(503, protocol.CodeHierarchyFailed,
			"实时目标重验失败")
	}
	e.actTargetLog(work.OperationID, actTargetProbeOutcome(matchState), match.tier, attempt)
	freshContainer := match.raw
	freshIndex := indexOf(capture, freshContainer)
	if freshIndex < 0 {
		return capture, nil, protocol.NewError(503, protocol.CodeHierarchyFailed,
			"实时目标重验失败")
	}
	projector := work.Projector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return capture, nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	// Preview never advances ref continuity: the container proof authorizes
	// this attempt and must not shift the refs of already published trees.
	projection, err := projector.Preview(capture)
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return capture, nil, stoppedActRevalidation()
	}
	if err != nil || projection == nil || projection.Tree == nil {
		return capture, nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	view, viewErr := buildTapPublicView(projection.Tree, capture, projection.Source)
	if viewErr != nil {
		return capture, nil, viewErr
	}
	view.stopped = func() bool { return work.Ctx.Err() != nil || revoked() }
	containerPublic := publicNodeByRawIndex(projection, freshIndex)
	if containerPublic == nil || containerPublic.Role != protocol.RoleScroll ||
		containerPublic.Role == protocol.RoleRoot || containerPublic.Context ||
		!hasAction(containerPublic, protocol.ActionSwipe) ||
		(containerPublic.Enabled != nil && !*containerPublic.Enabled) {
		e.logScrollRevalidate(work.OperationID, true, false, false, false,
			qualityState, targetChangedReasonCapabilityChanged)
		return capture, nil, targetChangedError(targetChangedReasonCapabilityChanged,
			"滚动容器已失去滚动能力，本次未派发")
	}
	oldScreen := obs.Projection.Capture.Display.Bounds()
	newScreen := capture.Display.Bounds()
	freshClipped := freshContainer.Bounds.Intersect(newScreen)
	if freshClipped.Empty() ||
		!sameScrollScope(plan.container.Bounds, freshContainer.Bounds,
			oldScreen, newScreen, plan.direction) {
		e.logScrollRevalidate(work.OperationID, true, false, false, false,
			qualityState, targetChangedReasonScrollScopeChanged)
		return capture, nil, targetChangedError(targetChangedReasonScrollScopeChanged,
			"滚动容器作用域已变化，本次未派发")
	}
	if containerPublic.Bounds == nil || !isScrollContainer(containerPublic) {
		e.logScrollRevalidate(work.OperationID, true, false, false, false,
			qualityState, targetChangedReasonCapabilityChanged)
		return capture, nil, targetChangedError(targetChangedReasonCapabilityChanged,
			"滚动容器已失去滚动能力，本次未派发")
	}
	// The fresh published axis may now explicitly conflict with the planned
	// direction. sameScrollScope already pinned the container geometry, so only
	// the explicit axis conflict is checked here and nothing is dispatched.
	if vertical, validDir := scrollDirectionVertical(plan.direction); validDir {
		conflict := (vertical && containerPublic.Axis == protocol.AxisX) || (!vertical && containerPublic.Axis == protocol.AxisY)
		if plan.directRef {
			conflict = !directAxis(view, containerPublic, plan.direction)
		}
		if conflict {
			e.logScrollRevalidate(work.OperationID, true, false, false, false,
				qualityState, targetChangedReasonCapabilityChanged)
			return capture, nil, targetChangedError(targetChangedReasonCapabilityChanged,
				"滚动容器已失去请求方向的滚动能力，本次未派发")
		}
	}
	start, end := plan.start, plan.end
	vertical, validDir := scrollDirectionVertical(plan.direction)
	if !validDir {
		e.logScrollRevalidate(work.OperationID, true, false, false, false,
			qualityState, targetChangedReasonTrajectoryBlocked)
		return capture, nil, targetChangedError(targetChangedReasonTrajectoryBlocked,
			"滚动容器在最新界面上无可证明的安全轨迹，本次未派发")
	}
	probeCoord := plan.orthogonalCoord
	if probeCoord == 0 && orthogonalCoordinate(start, vertical) != 0 {
		probeCoord = orthogonalCoordinate(start, vertical)
	}
	startProven := false
	endProven := false
	proven := false
	facts := scrollRouteFacts(view, containerPublic, plan.directRef, plan.guardRef)
	if facts == nil {
		if view.planningCancelled() {
			return capture, nil, stoppedActRevalidation()
		}
		return capture, nil, tapHierarchyError()
	}
	if err := plan.checkScrollSelection(work.Ctx, revoked, obs.Projection.Capture, facts); err != nil {
		return capture, nil, err
	}
	if space, ok := scrollSpansWithFacts(projection, freshIndex, freshClipped, plan.direction, probeCoord, facts); ok {
		startProven = space.provesPoint(start, freshClipped, newScreen)
		endProven = space.provesPoint(end, freshClipped, newScreen)
		proven = space.provesSegment(start, end, freshClipped, newScreen) &&
			(!(plan.directRef || plan.guardRef) || facts.supportsPrior(space, start, end, plan.amount))
	}
	if !proven {
		replanned, _ := planScrollRoute(projection, facts, plan.direction, plan.amount,
			plan.selector, plan.mode, plan.directRef, plan.guardRef)
		if replanned == nil {
			if view.planningCancelled() {
				return capture, nil, stoppedActRevalidation()
			}
			e.logScrollRevalidate(work.OperationID, true, startProven, endProven, false,
				qualityState, targetChangedReasonTrajectoryBlocked)
			return capture, nil, targetChangedError(targetChangedReasonTrajectoryBlocked,
				"滚动容器在最新界面上无可证明的安全轨迹，本次未派发")
		}
		start, end = replanned.start, replanned.end
		probeCoord = replanned.orthogonalCoord
		startProven, endProven, proven = true, true, true
	}
	e.logScrollRevalidate(work.OperationID, true, startProven, endProven, proven, qualityState, "")
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return capture, nil, stoppedActRevalidation()
	}
	return capture, &scrollFrame{
		capture: capture, projection: projection, container: freshContainer,
		containerIndex: freshIndex, direction: plan.direction, amount: plan.amount,
		start: start, end: end, orthogonalCoord: probeCoord,
		selector: plan.selector, mode: plan.mode,
	}, nil
}

// dispatchScroll injects the fresh center-line trajectory. The physical
// primitive and the ledger kind stay "swipe"; the semantic action is carried by
// the operation fact. The outcome mapping is exactly the swipe mapping: nothing
// dispatched is not_executed, anything unconfirmed after dispatch is uncertain.
func (e *Engine) dispatchScroll(work *workState, frame *scrollFrame) (string, *protocol.APIError) {
	if frame == nil {
		return OutcomeNotExecuted, targetChangedError(targetChangedReasonTrajectoryBlocked,
			"滚动容器或实际轨迹已变化，本次未派发")
	}
	session := e.sessionForWork(work)
	if session == nil || e.workRevoked(work) {
		return OutcomeNotExecuted, protocol.NewError(409, protocol.CodeStopped, "会话已撤销")
	}
	if apiErr := e.beginUIDispatch(work, "swipe"); apiErr != nil {
		return OutcomeNotExecuted, apiErr
	}
	receipt, dispatchErr := e.dev.Swipe(work.Ctx, session.Display.ID,
		frame.start.X, frame.start.Y, frame.end.X, frame.end.Y,
		scrollDurationForAmount(frame.amount))
	e.recordUIReceipt(work, receipt)
	if receipt == device.DispatchNotDispatched {
		return OutcomeNotExecuted, protocol.NewError(503, protocol.CodeDeviceUnavailable, "输入未派发")
	}
	if dispatchErr != nil || receipt != device.DispatchTerminated {
		return OutcomeUncertain, actionUncertain()
	}
	if !e.confirmDispatch(work) {
		return OutcomeUncertain, actionUncertain()
	}
	return OutcomeExecuted, nil
}

// ---------------------------------------------------------------- effect

// contentKey is the bounds-free content identity of one source node. A key must
// be unique on both sides before a unit may be matched.
type contentKey struct {
	Package, Class, ResourceID, Text, Description string
}

func contentKeyOf(node *device.RawNode) contentKey {
	return contentKey{
		Package: node.Package, Class: node.ClassName, ResourceID: node.ResourceID,
		Text: node.Text, Description: node.Description,
	}
}

// contentChainOf returns the content keys of the ancestors, nearest first. It is
// bounded by the capture length so a malformed parent cycle cannot loop.
func contentChainOf(capture *device.Capture, index int) []contentKey {
	if capture == nil || index < 0 || index >= len(capture.Nodes) {
		return nil
	}
	var chain []contentKey
	parent := capture.Nodes[index].Parent
	for count := 0; parent >= 0 && parent < len(capture.Nodes) && count < len(capture.Nodes); count++ {
		chain = append(chain, contentKeyOf(&capture.Nodes[parent]))
		parent = capture.Nodes[parent].Parent
	}
	return chain
}

func sameContentChain(a, b []contentKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// structuralKeyOf is the bounds-free identity used by the resilient container
// match. It deliberately drops Text and Description so a collapsing title or a
// badge refresh on the container or an ancestor cannot hide the same scope.
func structuralKeyOf(node *device.RawNode) contentKey {
	return contentKey{
		Package: node.Package, Class: node.ClassName, ResourceID: node.ResourceID,
	}
}

// structuralChainOf returns the structural keys of the ancestors, nearest
// first. It is bounded by the capture length so a malformed parent cycle cannot
// loop.
func structuralChainOf(capture *device.Capture, index int) []contentKey {
	if capture == nil || index < 0 || index >= len(capture.Nodes) {
		return nil
	}
	var chain []contentKey
	parent := capture.Nodes[index].Parent
	for count := 0; parent >= 0 && parent < len(capture.Nodes) && count < len(capture.Nodes); count++ {
		chain = append(chain, structuralKeyOf(&capture.Nodes[parent]))
		parent = capture.Nodes[parent].Parent
	}
	return chain
}

func sameStructuralChain(a, b []contentKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// publicNodesByRawIndex maps every published node to its raw index in one
// traversal, so resilient matching never re-scans the whole public tree for
// every candidate node.
func publicNodesByRawIndex(projection *Projection) map[int]*protocol.Node {
	mapping := make(map[int]*protocol.Node)
	if projection == nil || projection.Tree == nil || projection.Tree.Root == nil {
		return mapping
	}
	byRef := make(map[string]*protocol.Node, len(projection.Source))
	var walk func(node *protocol.Node)
	walk = func(node *protocol.Node) {
		if node == nil {
			return
		}
		byRef[node.Ref] = node
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(projection.Tree.Root)
	for ref, index := range projection.Source {
		if node := byRef[ref]; node != nil {
			mapping[index] = node
		}
	}
	return mapping
}

// matchScrollContainer looks for exactly one post node that is the same scroll
// scope. The exact pass keeps the full content key and content-key ancestry. A
// zero-hit exact pass falls back to the structural key (package/class/resource)
// with the structural ancestry, still gated by the published scroll capability
// and the scope geometry. Two or more hits on either level are ambiguous and
// never guessed.
func matchScrollContainer(pre *scrollFrame, post *Projection, direction string) (int, bool) {
	if pre == nil || pre.capture == nil || pre.containerIndex < 0 ||
		pre.containerIndex >= len(pre.capture.Nodes) || post == nil || post.Capture == nil {
		return -1, false
	}
	wantKey := contentKeyOf(&pre.capture.Nodes[pre.containerIndex])
	wantChain := contentChainOf(pre.capture, pre.containerIndex)
	found := -1
	for index := range post.Capture.Nodes {
		if contentKeyOf(&post.Capture.Nodes[index]) != wantKey {
			continue
		}
		if !sameContentChain(contentChainOf(post.Capture, index), wantChain) {
			continue
		}
		if found >= 0 {
			return -1, false
		}
		found = index
	}
	if found >= 0 {
		return found, true
	}
	prePublic := publicNodeByRawIndex(pre.projection, pre.containerIndex)
	if prePublic == nil || prePublic.Bounds == nil {
		return -1, false
	}
	preRect := rectFromBounds(prePublic.Bounds)
	preScreen := pre.capture.Display.Bounds()
	postScreen := post.Capture.Display.Bounds()
	wantStruct := structuralKeyOf(&pre.capture.Nodes[pre.containerIndex])
	wantStructChain := structuralChainOf(pre.capture, pre.containerIndex)
	publicByRaw := publicNodesByRawIndex(post)
	found = -1
	for index := range post.Capture.Nodes {
		raw := &post.Capture.Nodes[index]
		if !raw.Scrollable || !raw.Visible {
			continue
		}
		if structuralKeyOf(raw) != wantStruct {
			continue
		}
		if !sameStructuralChain(structuralChainOf(post.Capture, index), wantStructChain) {
			continue
		}
		public := publicByRaw[index]
		if public == nil || !isScrollContainer(public) || public.Bounds == nil {
			continue
		}
		if !sameScrollScope(preRect, rectFromBounds(public.Bounds), preScreen, postScreen, direction) {
			continue
		}
		if found >= 0 {
			return -1, false
		}
		found = index
	}
	return found, found >= 0
}

// scrollContentUnit is one leaf content unit of the container subtree. Its
// clipped rectangle is used for visible geometry, while raw keeps the source
// rectangle before the screen and container clipping. hasRaw records whether
// RawBounds carried real source geometry, so a missing RawBounds never turns a
// display-clipped rectangle into false off-screen evidence.
type scrollContentUnit struct {
	key         contentKey
	structKey   contentKey
	role        protocol.Role
	interactive bool
	rect        device.Rect
	raw         device.Rect
	hasRaw      bool
}

func (u scrollContentUnit) width() int  { return u.rect.Width() }
func (u scrollContentUnit) height() int { return u.rect.Height() }

// axisCenter uses Top+(Bottom-Top)/2 so negative raw coordinates cannot be
// skewed by integer division toward zero.
func (u scrollContentUnit) axisCenter(vertical bool) int {
	return boxAxisCenter(u.rect, vertical)
}

func (u scrollContentUnit) rawAxisCenter(vertical bool) int {
	return boxAxisCenter(u.raw, vertical)
}

func (u scrollContentUnit) rawAxisExtent(vertical bool) int {
	if vertical {
		return u.raw.Height()
	}
	return u.raw.Width()
}

// axisClipped reports whether the axis endpoints differ from the source
// rectangle, that is whether a clipping window changed them.
func (u scrollContentUnit) axisClipped(vertical bool) bool {
	if vertical {
		return u.rect.Top != u.raw.Top || u.rect.Bottom != u.raw.Bottom
	}
	return u.rect.Left != u.raw.Left || u.rect.Right != u.raw.Right
}

// boxAxisCenter is the midpoint of one box along the request axis.
func boxAxisCenter(rect device.Rect, vertical bool) int {
	if vertical {
		return rect.Top + (rect.Bottom-rect.Top)/2
	}
	return rect.Left + (rect.Right-rect.Left)/2
}

// rectRigid reports whether two rectangles keep the same width and height
// within the fixed size tolerance.
func rectRigid(a, b device.Rect) bool {
	return absInt(a.Width()-b.Width()) <= effectMaxSizeDeltaPx &&
		absInt(a.Height()-b.Height()) <= effectMaxSizeDeltaPx
}

// scrollContentUnits collects the leaf content units of one published container
// subtree: non-context, non-root, non-input, unprotected, positive clipped
// bounds, a non-empty label or a public resource, and no descendant that is
// itself a content unit.
func scrollContentUnits(projection *Projection, containerIndex int) []scrollContentUnit {
	if projection == nil || projection.Capture == nil || projection.Tree == nil ||
		projection.Tree.Root == nil {
		return nil
	}
	container := publicNodeByRawIndex(projection, containerIndex)
	if container == nil || container.Bounds == nil {
		return nil
	}
	containerRect := device.Rect{
		Left: container.Bounds.Left, Top: container.Bounds.Top,
		Right: container.Bounds.Right, Bottom: container.Bounds.Bottom,
	}
	var units []scrollContentUnit
	var walk func(node *protocol.Node) bool
	walk = func(node *protocol.Node) bool {
		if node == nil {
			return false
		}
		childUnit := false
		for _, child := range node.Children {
			if walk(child) {
				childUnit = true
			}
		}
		clip, eligible := scrollUnitBounds(node, containerRect)
		if eligible && !childUnit {
			if index, mapped := projection.Source[node.Ref]; mapped &&
				index >= 0 && index < len(projection.Capture.Nodes) {
				raw := &projection.Capture.Nodes[index]
				source := raw.RawBounds
				hasRaw := !source.Empty()
				if !hasRaw {
					source = raw.Bounds
				}
				units = append(units, scrollContentUnit{
					key:       contentKeyOf(raw),
					structKey: structuralKeyOf(raw),
					role:      node.Role,
					// Public actions are the published interaction capability; an
					// input role is interactive even when its action list is empty.
					interactive: len(node.Actions) > 0 || node.Role == protocol.RoleInput,
					rect:        clip, raw: source, hasRaw: hasRaw,
				})
			}
		}
		return eligible || childUnit
	}
	for _, child := range container.Children {
		walk(child)
	}
	return units
}

func scrollUnitBounds(node *protocol.Node, container device.Rect) (device.Rect, bool) {
	if node == nil || node.Context || node.Role == protocol.RoleRoot ||
		node.Role == protocol.RoleInput || node.Bounds == nil {
		return device.Rect{}, false
	}
	if node.Protected != nil && *node.Protected {
		return device.Rect{}, false
	}
	if len(node.Label) == 0 && node.Resource == nil {
		return device.Rect{}, false
	}
	clip := device.Rect{
		Left: node.Bounds.Left, Top: node.Bounds.Top,
		Right: node.Bounds.Right, Bottom: node.Bounds.Bottom,
	}.Intersect(container)
	if clip.Empty() {
		return device.Rect{}, false
	}
	return clip, true
}

type matchedScrollUnit struct {
	pre, post scrollContentUnit
}

// scrollUnitPairing is the isolated four-pass classification of one frame pair.
// unique anchors are the only displacement evidence; static duplicate pairs
// only prove reproducible slots stood still; one isolated in-place update is a
// tolerated live indicator.
type scrollUnitPairing struct {
	unique        []matchedScrollUnit
	static        []matchedScrollUnit
	inPlaceCount  int
	settled       int
	remAfterPre   int
	remAfterPost  int
	excessPre     int
	excessPost    int
	turnoverUnits int
}

// pairScrollContentUnits applies the four isolated matching passes in order:
//  1. content keys that are exactly unique on both sides;
//  2. repeated keys that occupy the same rectangle (0px first, then the fixed
//     tolerance), never promoted into displacement anchors;
//  3. one leftover pair whose text changed in place, only when at least three
//     settled anchors surround it;
//  4. the multiset difference of everything still unmatched, which is the
//     turnover evidence.
//
// The budget callback is sampled inside the quadratic duplicate-key scan; a
// pathological repeated bucket must return cpu_budget instead of running past
// the fixed lock-free inference budget.
func pairScrollContentUnits(pre, post []scrollContentUnit,
	expired func() bool) (scrollUnitPairing, bool) {
	pairing := scrollUnitPairing{}
	preUsed := make([]bool, len(pre))
	postUsed := make([]bool, len(post))
	checks := 0
	budgetExceeded := func() bool {
		if expired == nil {
			return false
		}
		checks++
		if checks&63 != 0 {
			return false
		}
		return expired()
	}

	// Pass 1: exactly unique content keys on both sides.
	preCount := make(map[contentKey]int, len(pre))
	postCount := make(map[contentKey]int, len(post))
	postByKey := make(map[contentKey]int, len(post))
	for index := range pre {
		preCount[pre[index].key]++
	}
	for index := range post {
		postCount[post[index].key]++
		postByKey[post[index].key] = index
	}
	for index := range pre {
		if budgetExceeded() {
			return pairing, true
		}
		key := pre[index].key
		if preCount[key] != 1 || postCount[key] != 1 {
			continue
		}
		other, ok := postByKey[key]
		if !ok {
			continue
		}
		preUsed[index], postUsed[other] = true, true
		pairing.unique = append(pairing.unique,
			matchedScrollUnit{pre: pre[index], post: post[other]})
	}

	// Pass 2: repeated keys sitting in the same clipped and raw rectangle are
	// static duplicate slots, never displacement evidence. Two deterministic
	// rounds (exact first, then the fixed tolerance) remove the order ambiguity
	// a non-transitive tolerance alone would introduce.
	preRemaining := make(map[contentKey][]int, len(pre))
	postRemaining := make(map[contentKey][]int, len(post))
	for index := range pre {
		if !preUsed[index] {
			preRemaining[pre[index].key] = append(preRemaining[pre[index].key], index)
		}
	}
	for index := range post {
		if !postUsed[index] {
			postRemaining[post[index].key] = append(postRemaining[post[index].key], index)
		}
	}
	for key, preIndexes := range preRemaining {
		postIndexes, ok := postRemaining[key]
		if !ok {
			continue
		}
		postPaired := make([]bool, len(postIndexes))
		matchStatic := func(index, postIndex int) {
			preUsed[index], postUsed[postIndex] = true, true
			pairing.static = append(pairing.static,
				matchedScrollUnit{pre: pre[index], post: post[postIndex]})
		}
		for _, index := range preIndexes {
			for position, postIndex := range postIndexes {
				if budgetExceeded() {
					return pairing, true
				}
				if postPaired[position] {
					continue
				}
				if !rectsEqualWithin(pre[index].rect, post[postIndex].rect, 0) {
					continue
				}
				if pre[index].hasRaw && post[postIndex].hasRaw &&
					!rectsEqualWithin(pre[index].raw, post[postIndex].raw, 0) {
					continue
				}
				postPaired[position] = true
				matchStatic(index, postIndex)
				break
			}
		}
		for _, index := range preIndexes {
			if preUsed[index] {
				continue
			}
			for position, postIndex := range postIndexes {
				if budgetExceeded() {
					return pairing, true
				}
				if postPaired[position] {
					continue
				}
				if !rectsEqualWithin(pre[index].rect, post[postIndex].rect,
					effectNoMoveTolerancePx) ||
					!rectRigid(pre[index].rect, post[postIndex].rect) {
					continue
				}
				if pre[index].hasRaw && post[postIndex].hasRaw &&
					(!rectsEqualWithin(pre[index].raw, post[postIndex].raw,
						effectNoMoveTolerancePx) ||
						!rectRigid(pre[index].raw, post[postIndex].raw)) {
					continue
				}
				postPaired[position] = true
				matchStatic(index, postIndex)
				break
			}
		}
	}
	pairing.settled = len(pairing.unique) + len(pairing.static)

	// Pass 3: one isolated in-place text update, only when the settled anchors
	// dominate and exactly one unit is left on each side.
	var remPre, remPost []int
	for index := range pre {
		if !preUsed[index] {
			remPre = append(remPre, index)
		}
	}
	for index := range post {
		if !postUsed[index] {
			remPost = append(remPost, index)
		}
	}
	if pairing.settled >= 3 && len(remPre) == 1 && len(remPost) == 1 {
		index, postIndex := remPre[0], remPost[0]
		if pre[index].structKey == post[postIndex].structKey &&
			pre[index].role == post[postIndex].role &&
			pre[index].interactive == post[postIndex].interactive &&
			rectsEqualWithin(pre[index].rect, post[postIndex].rect,
				effectNoMoveTolerancePx) &&
			rectRigid(pre[index].rect, post[postIndex].rect) &&
			(!pre[index].hasRaw || !post[postIndex].hasRaw ||
				(rectsEqualWithin(pre[index].raw, post[postIndex].raw,
					effectNoMoveTolerancePx) &&
					rectRigid(pre[index].raw, post[postIndex].raw))) {
			preUsed[index], postUsed[postIndex] = true, true
			pairing.inPlaceCount = 1
		}
	}

	// Pass 4: the multiset difference of everything still unmatched. Same-key
	// leftovers cancel each other, so a translated repeated key never becomes
	// both an exit and an entry.
	preRemCount := make(map[contentKey]int, len(pre))
	postRemCount := make(map[contentKey]int, len(post))
	for index := range pre {
		if budgetExceeded() {
			return pairing, true
		}
		if !preUsed[index] {
			preRemCount[pre[index].key]++
			pairing.remAfterPre++
		}
	}
	for index := range post {
		if budgetExceeded() {
			return pairing, true
		}
		if !postUsed[index] {
			postRemCount[post[index].key]++
			pairing.remAfterPost++
		}
	}
	for key, count := range preRemCount {
		if count > postRemCount[key] {
			pairing.excessPre += count - postRemCount[key]
		}
	}
	for key, count := range postRemCount {
		if count > preRemCount[key] {
			pairing.excessPost += count - preRemCount[key]
		}
	}
	pairing.turnoverUnits = len(pre) + len(post) - 2*len(pairing.static)
	return pairing, false
}

// scrollEffectResult is the complete diagnostic of one effect inference. Only
// State reaches the public result; the counters and the reason stay in logs.
type scrollEffectResult struct {
	State    string
	Anchors  int
	Coverage int
	Axis     string
	Reason   string
}

func scrollAxis(direction string) string {
	switch direction {
	case protocol.ScrollDirectionLeft, protocol.ScrollDirectionRight:
		return "x"
	default:
		return "y"
	}
}

// touchScrollAxisEdge reports whether a unit sits on the low or high axial edge
// of the viewport. Only the request axis is inspected: filling the orthogonal
// axis is not an axial edge.
func touchScrollAxisEdge(rect, viewport device.Rect, vertical bool) bool {
	if vertical {
		return rect.Top-viewport.Top <= effectMaxSizeDeltaPx ||
			viewport.Bottom-rect.Bottom <= effectMaxSizeDeltaPx
	}
	return rect.Left-viewport.Left <= effectMaxSizeDeltaPx ||
		viewport.Right-rect.Right <= effectMaxSizeDeltaPx
}

// orthogonalScrollEdgesStable is the container guard of the request axis: the
// two off-axis edges must not move, while the axial edges may change.
func orthogonalScrollEdgesStable(pre, post device.Rect, vertical bool) bool {
	if vertical {
		return absInt(pre.Left-post.Left) <= effectMaxSizeDeltaPx &&
			absInt(pre.Right-post.Right) <= effectMaxSizeDeltaPx
	}
	return absInt(pre.Top-post.Top) <= effectMaxSizeDeltaPx &&
		absInt(pre.Bottom-post.Bottom) <= effectMaxSizeDeltaPx
}

// rectsEqualWithin reports whether all four edges stay inside the tolerance.
func rectsEqualWithin(a, b device.Rect, tolerance int) bool {
	return absInt(a.Left-b.Left) <= tolerance && absInt(a.Top-b.Top) <= tolerance &&
		absInt(a.Right-b.Right) <= tolerance && absInt(a.Bottom-b.Bottom) <= tolerance
}

// scrollEligibleUnit is case I of positive evidence: one matched pair inside
// the viewport, size stable on the clipped rectangle, not touching an axial
// viewport edge in either frame, and not clipped by the container window.
func scrollEligibleUnit(pair matchedScrollUnit, preViewport, postViewport device.Rect,
	vertical bool) bool {
	if absInt(pair.post.width()-pair.pre.width()) > effectMaxSizeDeltaPx ||
		absInt(pair.post.height()-pair.pre.height()) > effectMaxSizeDeltaPx {
		return false
	}
	if touchScrollAxisEdge(pair.pre.rect, preViewport, vertical) ||
		touchScrollAxisEdge(pair.post.rect, postViewport, vertical) {
		return false
	}
	return !pair.pre.axisClipped(vertical) && !pair.post.axisClipped(vertical)
}

// scrollRawEligibleUnit is case II of positive evidence: an oversized text unit
// whose clipped rectangle contributes no movement proof may use its unclipped
// RawBounds. Both source rectangles must stay rigid; a static container accepts
// one-sided clipping as proof that the OS reported real off-screen content,
// while a resized container requires both frames clipped so a shrunken viewport
// cannot expose a static bottom node as a false raw anchor.
func scrollRawEligibleUnit(pair matchedScrollUnit, containerUnchanged, vertical bool) bool {
	if !pair.pre.hasRaw || !pair.post.hasRaw {
		return false
	}
	if !rectRigid(pair.pre.raw, pair.post.raw) {
		return false
	}
	preClipped := pair.pre.axisClipped(vertical)
	postClipped := pair.post.axisClipped(vertical)
	if containerUnchanged {
		return preClipped || postClipped
	}
	return preClipped && postClipped
}

// signedSign returns the direction of value: -1, 0 or +1.
func signedSign(value int) int {
	switch {
	case value < 0:
		return -1
	case value > 0:
		return 1
	}
	return 0
}

// expectedScrollSign maps the request direction to the expected content
// displacement sign. A finger moving up (down scroll) moves content up
// (negative), and the transposed horizontal directions follow the same rule.
func expectedScrollSign(direction string) int {
	switch direction {
	case protocol.ScrollDirectionDown, protocol.ScrollDirectionRight:
		return -1
	case protocol.ScrollDirectionUp, protocol.ScrollDirectionLeft:
		return 1
	}
	return 0
}

// computeScrollEffect is the pure CPU effect inference. It reads only the two
// captured frames, performs no device I/O and never rewrites the outcome.
func computeScrollEffect(pre *scrollFrame, post *observationState,
	quality *protocol.Quality, direction string, ctx context.Context, deadline time.Time) scrollEffectResult {
	result := scrollEffectResult{
		State: protocol.EffectUnknown, Axis: scrollAxis(direction),
		Reason: effectReasonPostFailed,
	}
	if pre == nil || pre.capture == nil || pre.projection == nil || pre.direction == "" ||
		pre.containerIndex < 0 || pre.containerIndex >= len(pre.capture.Nodes) ||
		post == nil || post.Projection == nil || post.Projection.Capture == nil ||
		post.Projection.Tree == nil || post.Projection.Tree.Root == nil {
		return result
	}
	expired := func() bool {
		if ctx != nil && ctx.Err() != nil {
			return true
		}
		return time.Now().After(deadline)
	}
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	postIndex, matchedContainer := matchScrollContainer(pre, post.Projection, direction)
	if !matchedContainer {
		// A scan that ran out of budget must say so, not pretend the container
		// changed.
		if expired() {
			result.Reason = effectReasonCPUBudget
		} else {
			result.Reason = effectReasonContainer
		}
		return result
	}
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	// The container guard allows the viewport to stretch along the request axis,
	// because a collapsing or expanding bar is a legitimate accompaniment of the
	// gesture. The off-axis edges and a positive overlap must still hold, and the
	// public container must still be a scroll container on both sides.
	preContainer := publicNodeByRawIndex(pre.projection, pre.containerIndex)
	postContainer := publicNodeByRawIndex(post.Projection, postIndex)
	if preContainer == nil || postContainer == nil ||
		!isScrollContainer(preContainer) || !isScrollContainer(postContainer) ||
		preContainer.Bounds == nil || postContainer.Bounds == nil {
		result.Reason = effectReasonContainer
		return result
	}
	vertical := scrollAxis(direction) == "y"
	preRect := rectFromBounds(preContainer.Bounds)
	postRect := rectFromBounds(postContainer.Bounds)
	if !orthogonalScrollEdgesStable(preRect, postRect, vertical) ||
		preRect.Intersect(postRect).Empty() {
		result.Reason = effectReasonContainer
		return result
	}
	containerUnchanged := rectsEqualWithin(preRect, postRect, effectMaxSizeDeltaPx)
	preUnits := scrollContentUnits(pre.projection, pre.containerIndex)
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	postUnits := scrollContentUnits(post.Projection, postIndex)
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	units := max(len(preUnits), len(postUnits))
	pairing, pairingBudgetExceeded := pairScrollContentUnits(preUnits, postUnits, expired)
	if pairingBudgetExceeded {
		result.Reason = effectReasonCPUBudget
		return result
	}
	// The published counters describe the unique displacement anchors, except
	// for a not_observed conclusion where they describe every settled anchor.
	result.Anchors = len(pairing.unique)
	if units > 0 {
		result.Coverage = len(pairing.unique) * 100 / units
	}
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	// The full settled set (unique anchors and static repeated slots) must keep
	// its visible and raw size; only the unique set contributes movement.
	allUnitsRigid := true
	maxMoveAll := 0
	updateRigidity := func(pair matchedScrollUnit) {
		if !rectRigid(pair.pre.rect, pair.post.rect) ||
			(pair.pre.hasRaw && pair.post.hasRaw &&
				!rectRigid(pair.pre.raw, pair.post.raw)) {
			allUnitsRigid = false
		}
		move := absInt(pair.post.axisCenter(vertical) - pair.pre.axisCenter(vertical))
		if pair.pre.hasRaw && pair.post.hasRaw {
			rawMove := absInt(pair.post.rawAxisCenter(vertical) -
				pair.pre.rawAxisCenter(vertical))
			if rawMove > move {
				move = rawMove
			}
		}
		if move > maxMoveAll {
			maxMoveAll = move
		}
	}
	for _, pair := range pairing.unique {
		updateRigidity(pair)
	}
	for _, pair := range pairing.static {
		updateRigidity(pair)
	}
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	// Positive evidence needs a measurement rectangle per pair: the clipped
	// rectangle when the pair is fully inside and stable, or the raw source
	// rectangle when a clipping window hides an oversized unit.
	type eligibleScrollUnit struct {
		preBox, postBox device.Rect
	}
	var eligible []eligibleScrollUnit
	deformed := 0
	for _, pair := range pairing.unique {
		if scrollEligibleUnit(pair, preRect, postRect, vertical) {
			eligible = append(eligible, eligibleScrollUnit{preBox: pair.pre.rect, postBox: pair.post.rect})
			continue
		}
		if scrollRawEligibleUnit(pair, containerUnchanged, vertical) {
			eligible = append(eligible, eligibleScrollUnit{preBox: pair.pre.raw, postBox: pair.post.raw})
			continue
		}
		// A deformation away from the axial viewport edges cannot be explained
		// by clipping, so it vetoes the consensus. A pure axial clipping change
		// on an edge is safely skipped instead.
		useRaw := pair.pre.hasRaw && pair.post.hasRaw &&
			(pair.pre.axisClipped(vertical) || pair.post.axisClipped(vertical))
		preBox, postBox := pair.pre.rect, pair.post.rect
		if useRaw {
			preBox, postBox = pair.pre.raw, pair.post.raw
		}
		widthDelta := absInt(postBox.Width() - preBox.Width())
		heightDelta := absInt(postBox.Height() - preBox.Height())
		axisDelta, orthogonalDelta := widthDelta, heightDelta
		if vertical {
			axisDelta, orthogonalDelta = heightDelta, widthDelta
		}
		if orthogonalDelta > effectMaxSizeDeltaPx ||
			(axisDelta > effectMaxSizeDeltaPx &&
				!touchScrollAxisEdge(pair.pre.rect, preRect, vertical) &&
				!touchScrollAxisEdge(pair.post.rect, postRect, vertical)) {
			deformed++
		}
	}
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	// Positive evidence needs both frames of reference and the requested
	// direction: screen displacement alone would count content that merely
	// follows the container, container-relative displacement alone would count a
	// viewport that only changed size, and an opposite sign is a rebound.
	preOrigin, postOrigin := preRect.Top, postRect.Top
	if !vertical {
		preOrigin, postOrigin = preRect.Left, postRect.Left
	}
	expectedSign := expectedScrollSign(direction)
	expectedMovers := 0
	for _, unit := range eligible {
		preCenter := boxAxisCenter(unit.preBox, vertical)
		postCenter := boxAxisCenter(unit.postBox, vertical)
		absolute := postCenter - preCenter
		relative := (postCenter - postOrigin) - (preCenter - preOrigin)
		if absInt(absolute) < effectMinDisplacementPx || absInt(relative) < effectMinDisplacementPx {
			continue
		}
		if signedSign(absolute) == expectedSign && signedSign(relative) == expectedSign {
			expectedMovers++
		}
	}
	if expired() {
		result.Reason = effectReasonCPUBudget
		return result
	}
	// P1: multi-anchor consensus or the single dominant content unit.
	if len(eligible) >= effectMinAnchors && expectedMovers >= effectMinAnchors &&
		expectedMovers*100 >= (len(eligible)+deformed)*effectConsensusPercent {
		result.State = protocol.EffectObserved
		result.Reason = ""
		return result
	}
	if len(pairing.unique) == 1 && len(pairing.static) == 0 && pairing.inPlaceCount == 0 &&
		deformed == 0 && len(eligible) == 1 && expectedMovers == 1 &&
		(pairing.excessPre == 0 || pairing.excessPost == 0) &&
		pairing.excessPre == pairing.remAfterPre &&
		pairing.excessPost == pairing.remAfterPost {
		pair := pairing.unique[0]
		containerExtent := preRect.Height()
		if !vertical {
			containerExtent = preRect.Width()
		}
		if pair.pre.axisClipped(vertical) || pair.post.axisClipped(vertical) ||
			int64(pair.pre.rawAxisExtent(vertical))*2 >= int64(containerExtent) {
			result.State = protocol.EffectObserved
			result.Reason = ""
			return result
		}
	}
	// P2: two-way content turnover inside the same container. The duplicate
	// static slots are removed from the denominator, and same-key leftovers
	// cancel in the multiset difference so a translated repeated control never
	// fabricates turnover. The zero-anchor branch requires every remaining unit
	// to be a real net replacement, not a same-key leftover hiding inside a
	// partially refreshed page.
	if pairing.excessPre >= 1 && pairing.excessPost >= 1 {
		if (pairing.excessPre >= 2 && pairing.excessPost >= 2 &&
			pairing.turnoverUnits > 0 &&
			(pairing.excessPre+pairing.excessPost)*100 >=
				pairing.turnoverUnits*effectTurnoverMinPercent) ||
			(len(pairing.unique) == 0 && len(pairing.static) == 0 &&
				pairing.inPlaceCount == 0 &&
				pairing.excessPre == pairing.remAfterPre &&
				pairing.excessPost == pairing.remAfterPost) {
			result.State = protocol.EffectObserved
			result.Reason = ""
			return result
		}
	}
	// Negative evidence: every settled anchor is still, the container did not
	// move, the post frame really converged (stable or at least two samples),
	// and no unmatched unit hides a clipped movement.
	stableFrame := quality != nil &&
		(quality.State == protocol.QualityStable || quality.State == protocol.QualityUnstable)
	if containerUnchanged && allUnitsRigid && stableFrame &&
		len(preUnits) >= effectMinAnchors && len(postUnits) >= effectMinAnchors &&
		pairing.settled >= effectMinAnchors &&
		pairing.remAfterPre == 0 && pairing.remAfterPost == 0 &&
		pairing.inPlaceCount <= 1 && pairing.inPlaceCount*3 <= pairing.settled &&
		maxMoveAll <= effectNoMoveTolerancePx {
		if expired() {
			result.Reason = effectReasonCPUBudget
			return result
		}
		result.State = protocol.EffectNotObserved
		result.Reason = ""
		result.Anchors = pairing.settled
		if units > 0 {
			result.Coverage = pairing.settled * 100 / units
		}
		return result
	}
	switch {
	case !containerUnchanged:
		result.Reason = effectReasonContainer
	case deformed > 0 || !allUnitsRigid:
		result.Reason = effectReasonSize
	case len(preUnits) != len(postUnits) || pairing.settled != units ||
		pairing.inPlaceCount > 0 || pairing.remAfterPre > 0 || pairing.remAfterPost > 0:
		result.Reason = effectReasonCoverage
	case !stableFrame:
		result.Reason = effectReasonUnstable
	case pairing.settled < effectMinAnchors || len(preUnits) < effectMinAnchors ||
		len(postUnits) < effectMinAnchors || len(eligible) < effectMinAnchors:
		result.Reason = effectReasonInsufficient
	default:
		result.Reason = effectReasonMotion
	}
	return result
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// inferScrollEffect runs the pure inference and records the controlled log. The
// public result only ever carries the three-state fact.
func (e *Engine) inferScrollEffect(work *workState, pre *scrollFrame, post *observationState,
	public *protocol.Observation, direction string) string {
	ctx := context.Background()
	operationID := ""
	if work != nil {
		operationID = work.OperationID
		if work.Ctx != nil {
			ctx = work.Ctx
		}
	}
	var quality *protocol.Quality
	if public != nil {
		quality = public.Quality
	}
	result := computeScrollEffect(pre, post, quality, direction, ctx,
		time.Now().Add(effectCPUBudgetMS*time.Millisecond))
	e.logScrollEffect(operationID, result)
	return result.State
}

// ---------------------------------------------------------------- logging

func (e *Engine) logScrollPlan(operationID string, plan *scrollPlan) {
	if plan == nil {
		return
	}
	startEdge, endEdge := scrollEdges(plan.direction)
	fields := []eventlog.Field{
		eventlog.Str("operation_id", operationID),
		eventlog.Str("direction", plan.direction),
		eventlog.Str("amount", plan.amount),
		eventlog.Str("container_role", string(protocol.RoleScroll)),
		eventlog.Str("start_edge", startEdge),
		eventlog.Str("end_edge", endEdge),
	}
	if plan.mode != "" {
		fields = append(fields, eventlog.Str("mode", plan.mode))
	}
	e.log.Event(eventlog.Debug, "scroll.plan", fields...)
}

// logScrollRevalidate records the container proof, both endpoint scope proofs and
// the whole-segment proof. The endpoint flags never stand for the segment: a
// segment rejection can carry proven endpoints.
func (e *Engine) logScrollRevalidate(operationID string, containerProven, startProven,
	endProven, proven bool, quality, reason string) {
	fields := []eventlog.Field{
		eventlog.Str("operation_id", operationID),
		eventlog.Bool("container_proven", containerProven),
		eventlog.Bool("start_scope_proven", startProven),
		eventlog.Bool("end_scope_proven", endProven),
		eventlog.Bool("proven", proven),
		eventlog.Str("quality", quality),
	}
	if reason != "" {
		fields = append(fields, eventlog.Str("reason", reason))
	}
	e.log.Event(eventlog.Debug, "scroll.revalidate", fields...)
}

func (e *Engine) logScrollEffect(operationID string, result scrollEffectResult) {
	fields := []eventlog.Field{
		eventlog.Str("operation_id", operationID),
		eventlog.Str("state", result.State),
		eventlog.Int("anchors", result.Anchors),
		eventlog.Int("coverage", result.Coverage),
		eventlog.Str("dominant_axis", result.Axis),
	}
	if result.Reason != "" {
		fields = append(fields, eventlog.Str("reason", result.Reason))
	}
	e.log.Event(eventlog.Debug, "scroll.effect", fields...)
}
