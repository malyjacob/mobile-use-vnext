package engine

import (
	"context"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// The three-frame gesture relaxation is deliberately conservative: every
// number below is a fixed service calibration, never a request field.
const (
	// gestureGeometryErrorPx is the calibrated rounding/geometry error of one
	// hierarchy read. Displacement intervals expand by it and the anchor
	// spread may reach twice it (the error of a difference).
	gestureGeometryErrorPx = 1
	gestureAnchorSpreadPx  = 2 * gestureGeometryErrorPx
	// gesturePredictionHorizon is the calibrated window from the proving C read
	// start to the first live revalidation read of the next action. It bounds
	// the short-term drift the relaxation may accept.
	gesturePredictionHorizon = 250 * time.Millisecond
	// gestureReadUncertainty is the calibrated jitter of a hierarchy read's
	// effective content time. The effective interval of one start-to-start gap
	// is [gap-u, gap+u]; the systematic read cost cancels because adjacent
	// frames share the same read pipeline.
	gestureReadUncertainty = 5 * time.Millisecond
	// gestureMaxReadCost rejects a frame whose hierarchy read is too slow for
	// the calibrated time uncertainty.
	gestureMaxReadCost = 500 * time.Millisecond
	// maxGestureProofNodes bounds the pure-CPU proof. A larger frame falls back
	// to strict comparison instead of delaying the acquisition.
	maxGestureProofNodes = 4096
	maxGestureAnchors    = 512
	// gestureProofBudget is the budget reservation an image refresh must leave
	// before the three-frame relaxation may run.
	gestureProofBudget = 100 * time.Millisecond
	// gestureMarginUnbounded is the "no failing boundary" margin.
	gestureMarginUnbounded = 1 << 29
	gestureIntervalMin     = -1 << 29
	gestureIntervalMax     = 1 << 29
)

// gestureSettleClue is the dispatch-time evidence of a confirmed gesture. It
// is written once after the dispatch receipt and cleared when the post
// observation finishes. It never authorizes input.
type gestureSettleClue struct {
	// kind is "scroll" or "swipe".
	kind string
	// vertical selects the compared axis. contentSign is the direction the
	// visible content moves along that axis (+1 increasing coordinate).
	vertical    bool
	contentSign int
	scroll      *scrollFrame
	swipe       *swipeSettleClue
}

// swipeSettleClue is the immutable raw evidence of one dispatched bare swipe.
// The dispatch capture is retained only for the bounded settle comparison.
type swipeSettleClue struct {
	capture       *device.Capture
	fromX, fromY  int
	viewportIndex int
	viewportKey   contentKey
	viewportChain []contentKey
	viewportRect  device.Rect
	hitIndices    []int
	foreground    pointForeground
}

// newScrollGestureSettleClue derives the comparison clue of a confirmed
// controlled scroll. The dispatched frame already carries the proven container
// and the exact trajectory.
func newScrollGestureSettleClue(frame *scrollFrame) *gestureSettleClue {
	if frame == nil || frame.capture == nil || frame.projection == nil ||
		frame.containerIndex < 0 || frame.containerIndex >= len(frame.capture.Nodes) ||
		frame.container == nil {
		return nil
	}
	vertical, ok := scrollDirectionVertical(frame.direction)
	if !ok {
		return nil
	}
	// The reading direction is the inverse of the content displacement: a
	// "down" scroll drags the content toward smaller y.
	sign := 1
	if frame.direction == protocol.ScrollDirectionDown ||
		frame.direction == protocol.ScrollDirectionRight {
		sign = -1
	}
	return &gestureSettleClue{
		kind: "scroll", vertical: vertical, contentSign: sign, scroll: frame,
	}
}

// newSwipeGestureSettleClue derives the comparison clue of a confirmed bare
// swipe. It only succeeds when the fresh pre-dispatch frame proves a unique
// axis-aligned origin, a unique nearest scroll viewport and a non-empty hit
// set. Every other case keeps the strict comparison.
func (e *Engine) newSwipeGestureSettleClue(work *workState, capture *device.Capture,
	operation *protocol.Operation, point *pointCheck) *gestureSettleClue {
	if work == nil || capture == nil || operation == nil || operation.Type != "swipe" ||
		operation.From == nil || operation.To == nil || point == nil {
		return nil
	}
	if point.state != pointUnique && point.state != pointSet {
		return nil
	}
	dx := operation.To.X - operation.From.X
	dy := operation.To.Y - operation.From.Y
	var vertical bool
	switch {
	case dx == 0 && dy != 0:
		vertical = true
	case dy == 0 && dx != 0:
		vertical = false
	default:
		// A diagonal or zero-length gesture has no single-axis evidence.
		return nil
	}
	sign := 1
	if (vertical && dy < 0) || (!vertical && dx < 0) {
		sign = -1
	}
	projector := work.Projector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return nil
	}
	projection, err := projector.Preview(capture)
	if err != nil || projection == nil || projection.Tree == nil ||
		projection.Tree.Root == nil || projection.Source == nil {
		return nil
	}
	origin := swipeSettlePoint(capture, projection, operation.From.X, operation.From.Y,
		func() bool { return work.Ctx != nil && work.Ctx.Err() != nil })
	if origin == nil {
		return nil
	}
	hits := origin.hits
	indices := make([]int, 0, len(hits))
	seen := make(map[int]struct{}, len(hits))
	for _, node := range hits {
		index, mapped := origin.view.sourceIndex(node)
		if !mapped || index < 0 || index >= len(capture.Nodes) {
			return nil
		}
		if _, duplicate := seen[index]; duplicate {
			return nil
		}
		seen[index] = struct{}{}
		indices = append(indices, index)
	}
	viewport := -1
	for _, index := range indices {
		candidate, ok := nearestSwipeViewport(capture, index)
		if !ok {
			return nil
		}
		if viewport >= 0 && viewport != candidate {
			return nil
		}
		viewport = candidate
	}
	if viewport < 0 || viewport >= len(capture.Nodes) {
		return nil
	}
	raw := &capture.Nodes[viewport]
	if !raw.Scrollable || !raw.Visible || raw.Bounds.Empty() ||
		!raw.Bounds.Contains(operation.From.X, operation.From.Y) {
		return nil
	}
	public := publicNodeByRawIndex(projection, viewport)
	if !swipeViewportCapable(public, vertical) {
		return nil
	}
	states := make([]uint8, len(capture.Nodes))
	for _, index := range indices {
		descendant, valid := rawIsStrictDescendant(capture, viewport, index, states)
		if !valid || (!descendant && index != viewport) {
			return nil
		}
	}
	return &gestureSettleClue{
		kind: "swipe", vertical: vertical, contentSign: sign,
		swipe: &swipeSettleClue{
			capture: capture, fromX: operation.From.X, fromY: operation.From.Y,
			viewportIndex: viewport,
			viewportKey:   structuralKeyOf(raw),
			viewportChain: structuralChainOf(capture, viewport),
			viewportRect:  raw.Bounds,
			hitIndices:    indices,
			foreground:    origin.pointForeground,
		},
	}
}

// nearestSwipeViewport walks the raw hit node and its ancestors and returns
// the nearest scrollable node. The source tree is the only scope authority.
func nearestSwipeViewport(capture *device.Capture, index int) (int, bool) {
	if capture == nil || index < 0 || index >= len(capture.Nodes) {
		return -1, false
	}
	if node := &capture.Nodes[index]; node.Scrollable && node.Visible && !node.Bounds.Empty() {
		return index, true
	}
	parent := capture.Nodes[index].Parent
	for count := 0; parent >= 0 && parent < len(capture.Nodes) && count < len(capture.Nodes); count++ {
		node := &capture.Nodes[parent]
		if node.Scrollable && node.Visible && !node.Bounds.Empty() {
			return parent, true
		}
		parent = node.Parent
	}
	return -1, false
}

// swipeViewportCapable reports whether the published viewport still carries
// the scroll capability and can support the gesture axis.
func swipeViewportCapable(node *protocol.Node, vertical bool) bool {
	if node == nil || !isScrollContainer(node) {
		return false
	}
	return scrollAxisCompatiblePublic(node, vertical)
}

func scrollAxisCompatiblePublic(node *protocol.Node, vertical bool) bool {
	switch node.Axis {
	case protocol.AxisY:
		return vertical
	case protocol.AxisX:
		return !vertical
	case protocol.AxisBoth, "":
		return true
	}
	return false
}

// gestureFrameView is one settle frame plus the uniquely located viewport.
type gestureFrameView struct {
	frame        *sampleFrame
	scope        *scrollScope
	viewport     int
	viewportRect device.Rect // display-clipped published viewport
	viewportRaw  device.Rect // source rectangle
}

// gestureSettleProves evaluates the three-frame displacement relaxation. It
// is pure CPU, bounded by maxGestureProofNodes, and never touches the state
// lock or the device. A false result always leaves the strict comparison in
// charge.
func (e *Engine) gestureSettleProves(clue *gestureSettleClue, window []*sampleFrame,
	policy SettlePolicy) bool {
	if clue == nil || len(window) != 3 || policy.MinDwell <= 0 {
		return false
	}
	frames := [3]*sampleFrame{window[0], window[1], window[2]}
	for _, frame := range frames {
		if frame == nil || frame.projection == nil || frame.projection.Tree == nil ||
			frame.projection.Capture == nil || len(frame.capture.Nodes) == 0 ||
			len(frame.capture.Nodes) > maxGestureProofNodes {
			return false
		}
		if frame.capture.CapturedAt.IsZero() {
			return false
		}
		read := frame.readTook
		if read <= 0 {
			read = frame.took
		}
		if read <= 0 || read > gestureMaxReadCost {
			return false
		}
	}
	if frames[0].digest.screen != frames[1].digest.screen ||
		frames[0].digest.screen != frames[2].digest.screen {
		return false
	}
	display := frames[0].capture.Display
	for _, frame := range frames[1:] {
		if frame.capture.Display.ID != display.ID ||
			frame.capture.Display.Generation != display.Generation ||
			frame.capture.Display.Width != display.Width ||
			frame.capture.Display.Height != display.Height ||
			frame.capture.Display.Rotation != display.Rotation {
			return false
		}
	}
	for index := 0; index < 2; index++ {
		if frames[index+1].capture.CapturedAt.Sub(frames[index].capture.CapturedAt) < policy.MinDwell {
			return false
		}
	}
	views := [3]gestureFrameView{}
	for index := range frames {
		view, ok := gestureViewportAt(clue, frames[index])
		if !ok {
			return false
		}
		views[index] = view
	}
	for index := 1; index < 3; index++ {
		if views[index].viewportRect != views[0].viewportRect ||
			views[index].viewportRaw != views[0].viewportRaw {
			return false
		}
	}
	if clue.kind == "swipe" {
		for index := range frames {
			if _, ok := gestureSwipeHitSet(clue.swipe, frames[index],
				views[index].viewport); !ok {
				return false
			}
		}
	}
	if !sameGestureOutside(&frames[0].capture, views[0].viewport,
		&frames[1].capture, views[1].viewport) ||
		!sameGestureOutside(&frames[0].capture, views[0].viewport,
			&frames[2].capture, views[2].viewport) {
		return false
	}
	trees := [3]*gestureTree{}
	budget := maxGestureProofNodes
	for index := range frames {
		tree, ok := buildGestureTree(&frames[index].capture, views[index].viewport,
			views[index].viewportRect, &budget)
		if !ok {
			return false
		}
		trees[index] = tree
	}
	samples := make([]*gestureMotionSample, 0, 64)
	if !alignGestureTrees(trees[0], trees[1], trees[2], clue.vertical,
		clue.contentSign, &samples, &budget) {
		return false
	}
	keyCount := make(map[gestureNodeKey]int, len(samples))
	for _, sample := range samples {
		keyCount[sample.c.key]++
	}
	anchors := 0
	moving := 0
	minimumAB, maximumAB, minimumBC, maximumBC := 0, 0, 0, 0
	for _, sample := range samples {
		if !sample.moving {
			continue
		}
		moving++
		if !sample.c.key.gestureContent() || keyCount[sample.c.key] != 1 {
			continue
		}
		anchors++
		spanAB, spanBC := sample.displacementAB, sample.displacementBC
		if anchors == 1 {
			minimumAB, maximumAB = spanAB, spanAB
			minimumBC, maximumBC = spanBC, spanBC
		} else {
			minimumAB, maximumAB = min(minimumAB, spanAB), max(maximumAB, spanAB)
			minimumBC, maximumBC = min(minimumBC, spanBC), max(maximumBC, spanBC)
		}
	}
	if anchors < 3 || anchors > maxGestureAnchors || moving == 0 {
		return false
	}
	if maximumAB-minimumAB > gestureAnchorSpreadPx ||
		maximumBC-minimumBC > gestureAnchorSpreadPx {
		return false
	}
	lowAB := minimumAB - gestureGeometryErrorPx
	lowBC := minimumBC - gestureGeometryErrorPx
	highBC := maximumBC + gestureGeometryErrorPx
	if lowAB <= 0 || lowBC <= 0 {
		return false
	}
	startA, startB, startC := frames[0].capture.CapturedAt,
		frames[1].capture.CapturedAt, frames[2].capture.CapturedAt
	gapAB := startB.Sub(startA)
	gapBC := startC.Sub(startB)
	dtLoAB := gapAB - gestureReadUncertainty
	dtHiAB := gapAB + gestureReadUncertainty
	dtLoBC := gapBC - gestureReadUncertainty
	dtHiBC := gapBC + gestureReadUncertainty
	if dtLoAB <= 0 || dtHiAB <= 0 || dtLoBC <= 0 || dtHiBC <= 0 {
		return false
	}
	lowSpeedAB := float64(lowAB) / dtHiAB.Seconds()
	highSpeedBC := float64(highBC) / dtLoBC.Seconds()
	// Recent deceleration is the positive trend: the fastest C segment is
	// still slower than the slowest A->B segment.
	if !(highSpeedBC < lowSpeedAB) {
		return false
	}
	drift := highSpeedBC*gesturePredictionHorizon.Seconds() + float64(gestureGeometryErrorPx)
	if clue.kind == "scroll" {
		deadline := time.Now().Add(gestureProofBudget)
		stopped := func() bool { return clue.scroll.stopped != nil && clue.scroll.stopped() || time.Now().After(deadline) }
		for i := range views {
			v := &views[i]
			p := v.frame.projection
			if stopped() || clue.scroll.capture.WindowListKnown && !p.Capture.WindowListKnown {
				return false
			}
			pub, err := buildProjectionView(p, p.Capture)
			if err != nil {
				return false
			}
			pub.stopped = stopped
			if _, ok := ensureTapViewTopology(nil, pub); !ok {
				return false
			}
			v.scope = prepareScrollScope(p, refFacts(pub, pub.byRaw[v.viewport], true), clue.scroll.direction, clue.scroll.amount, clue.scroll.mode == scrollModeInnerFallback)
			if v.scope == nil || v.scope.base.Empty() || i < 2 && !gestureScrollAxisUsable(clue, *v) {
				return false
			}
		}
	}
	margin, ok := gestureMarginAtC(clue, &views[2], samples)
	if !ok {
		return false
	}
	return drift < float64(margin) && (clue.kind != "scroll" || !views[2].scope.stopped())
}

// gestureViewportAt locates the one viewport every frame must agree on.
func gestureViewportAt(clue *gestureSettleClue,
	frame *sampleFrame) (gestureFrameView, bool) {
	view := gestureFrameView{frame: frame}
	capture := &frame.capture
	switch clue.kind {
	case "scroll":
		index, ok := matchScrollContainer(clue.scroll, frame.projection,
			clue.scroll.direction)
		if !ok || index < 0 || index >= len(capture.Nodes) {
			return view, false
		}
		raw := &capture.Nodes[index]
		if !raw.Scrollable || !raw.Visible || raw.Bounds.Empty() ||
			!gestureRawValid(raw.RawBounds) {
			return view, false
		}
		if !sameScrollScope(clue.scroll.container.Bounds, raw.Bounds,
			clue.scroll.capture.Display.Bounds(), capture.Display.Bounds(),
			clue.scroll.direction) {
			return view, false
		}
		public := publicNodeByRawIndex(frame.projection, index)
		if !isScrollContainer(public) ||
			!scrollAxisCompatiblePublic(public, clue.vertical) {
			return view, false
		}
		view.viewport = index
		view.viewportRect = raw.Bounds
		view.viewportRaw = raw.RawBounds
		return view, true
	case "swipe":
		swipe := clue.swipe
		if swipe == nil || !swipe.viewportRect.Contains(swipe.fromX, swipe.fromY) {
			return view, false
		}
		found := -1
		for index := range capture.Nodes {
			raw := &capture.Nodes[index]
			if !raw.Scrollable || !raw.Visible || raw.Bounds.Empty() ||
				!gestureRawValid(raw.RawBounds) {
				continue
			}
			if structuralKeyOf(raw) != swipe.viewportKey ||
				!sameStructuralChain(structuralChainOf(capture, index), swipe.viewportChain) {
				continue
			}
			if found >= 0 {
				return view, false
			}
			found = index
		}
		if found < 0 {
			return view, false
		}
		raw := &capture.Nodes[found]
		if !sameScrollScope(swipe.viewportRect, raw.Bounds,
			swipe.capture.Display.Bounds(), capture.Display.Bounds(),
			gestureSwipeDirection(clue.vertical, clue.contentSign)) {
			return view, false
		}
		if !raw.Bounds.Contains(swipe.fromX, swipe.fromY) {
			return view, false
		}
		public := publicNodeByRawIndex(frame.projection, found)
		if !swipeViewportCapable(public, clue.vertical) {
			return view, false
		}
		view.viewport = found
		view.viewportRect = raw.Bounds
		view.viewportRaw = raw.RawBounds
		return view, true
	}
	return view, false
}

func gestureSwipeDirection(vertical bool, sign int) string {
	if vertical {
		if sign > 0 {
			return protocol.ScrollDirectionUp
		}
		return protocol.ScrollDirectionDown
	}
	if sign > 0 {
		return protocol.ScrollDirectionLeft
	}
	return protocol.ScrollDirectionRight
}

// sameGestureOutside compares the source structure and geometry outside the
// viewport subtree. Readable text is deliberately excluded so a clock or a
// feedback label cannot block the relaxation; any window, overlay or geometry
// change still does.
func sameGestureOutside(a *device.Capture, viewA int,
	b *device.Capture, viewB int) bool {
	if a == nil || b == nil || a.Root < 0 || b.Root < 0 ||
		a.Root >= len(a.Nodes) || b.Root >= len(b.Nodes) {
		return false
	}
	budget := maxGestureProofNodes
	var walk func(ia, ib int) bool
	walk = func(ia, ib int) bool {
		if budget <= 0 {
			return false
		}
		budget--
		if ia == viewA || ib == viewB {
			return ia == viewA && ib == viewB
		}
		if ia < 0 || ia >= len(a.Nodes) || ib < 0 || ib >= len(b.Nodes) {
			return false
		}
		na, nb := &a.Nodes[ia], &b.Nodes[ib]
		if na.Visible != nb.Visible || na.Bounds != nb.Bounds ||
			gestureOutsideKey(*na) != gestureOutsideKey(*nb) {
			return false
		}
		if len(na.Children) != len(nb.Children) {
			return false
		}
		for index := range na.Children {
			if !walk(na.Children[index], nb.Children[index]) {
				return false
			}
		}
		return true
	}
	return walk(a.Root, b.Root)
}

// gestureOutsideIdentity is the bounds-free structural identity of the
// non-viewport part of a frame. Text and description are excluded on purpose.
type gestureOutsideIdentity struct {
	Package, Class, ResourceID string
	Clickable, LongClickable   bool
	Scrollable, Editable       bool
	Checkable, Password        bool
	HasEnabled, Enabled        bool
	HasChecked, Checked        bool
	HasSelected, Selected      bool
	HasFocused, Focused        bool
}

func gestureOutsideKey(node device.RawNode) gestureOutsideIdentity {
	return gestureOutsideIdentity{
		Package: node.Package, Class: node.ClassName, ResourceID: node.ResourceID,
		Clickable: node.EffectiveTap(), LongClickable: node.LongClickable,
		Scrollable: node.Scrollable, Editable: node.Editable,
		Checkable: node.Checkable, Password: node.Password,
		HasEnabled: node.HasEnabled, Enabled: node.Enabled,
		HasChecked: node.HasChecked, Checked: node.Checked,
		HasSelected: node.HasSelected, Selected: node.Selected,
		HasFocused: node.HasFocused, Focused: node.Focused,
	}
}

// gestureNodeKey is the complete semantic identity inside the viewport. It
// keeps every readable and action-bearing attribute so a text, focus, checked
// or selected change is never mistaken for the same object.
type gestureNodeKey struct {
	Package, Class, ResourceID, Text, Description string
	Clickable, LongClickable, Scrollable          bool
	Editable, Checkable, Password                 bool
	HasEnabled, Enabled                           bool
	HasChecked, Checked                           bool
	HasSelected, Selected                         bool
	HasFocused, Focused                           bool
}

func gestureNodeKeyOf(node *device.RawNode) gestureNodeKey {
	return gestureNodeKey{
		Package: node.Package, Class: node.ClassName,
		ResourceID: node.ResourceID, Text: node.Text, Description: node.Description,
		Clickable: node.EffectiveTap(), LongClickable: node.LongClickable,
		Scrollable: node.Scrollable, Editable: node.Editable,
		Checkable: node.Checkable, Password: node.Password,
		HasEnabled: node.HasEnabled, Enabled: node.Enabled,
		HasChecked: node.HasChecked, Checked: node.Checked,
		HasSelected: node.HasSelected, Selected: node.Selected,
		HasFocused: node.HasFocused, Focused: node.Focused,
	}
}

func (key gestureNodeKey) gestureContent() bool {
	return key.Text != "" || key.Description != "" || (key.ResourceID != "" && !isPlaceholderResourceID(key.ResourceID))
}

func (key gestureNodeKey) gestureSignificant() bool {
	return key.gestureContent() || key.Clickable || key.LongClickable ||
		key.Scrollable || key.Editable || key.Checkable
}

func (key gestureNodeKey) gestureInteractive() bool {
	return key.Clickable || key.LongClickable || key.Scrollable ||
		key.Editable || key.Checkable
}

// gestureTree is the visible viewport subtree of one frame. The Free flags
// record whether a source edge is unclipped by the viewport; a partially
// visible row keeps the opposite edge as its displacement evidence.
type gestureTree struct {
	index            int
	key              gestureNodeKey
	raw              device.Rect
	clipped          device.Rect
	rawValid         bool
	topFree          bool
	bottomFree       bool
	leftFree         bool
	rightFree        bool
	interactiveBelow bool
	children         []*gestureTree
}

func buildGestureTree(capture *device.Capture, viewport int,
	viewportRect device.Rect, budget *int) (*gestureTree, bool) {
	if capture == nil || viewport < 0 || viewport >= len(capture.Nodes) {
		return nil, false
	}
	raw := &capture.Nodes[viewport]
	root := &gestureTree{
		index: viewport, key: gestureNodeKeyOf(raw),
		raw: raw.RawBounds, clipped: raw.Bounds,
		rawValid: gestureRawValid(raw.RawBounds),
	}
	var build func(node *gestureTree) bool
	build = func(parent *gestureTree) bool {
		source := &capture.Nodes[parent.index]
		for _, childIndex := range source.Children {
			if *budget <= 0 {
				return false
			}
			*budget--
			if childIndex < 0 || childIndex >= len(capture.Nodes) {
				return false
			}
			childRaw := &capture.Nodes[childIndex]
			if !childRaw.Visible || childRaw.Bounds.Empty() ||
				gestureScrollbarNode(childRaw) {
				continue
			}
			visible := childRaw.Bounds.Intersect(viewportRect)
			if visible.Empty() {
				continue
			}
			child := &gestureTree{
				index: childIndex, key: gestureNodeKeyOf(childRaw),
				raw: childRaw.RawBounds, clipped: visible,
				rawValid:   gestureRawValid(childRaw.RawBounds),
				topFree:    childRaw.Bounds.Top > viewportRect.Top,
				bottomFree: childRaw.Bounds.Bottom < viewportRect.Bottom,
				leftFree:   childRaw.Bounds.Left > viewportRect.Left,
				rightFree:  childRaw.Bounds.Right < viewportRect.Right,
			}
			if !build(child) {
				return false
			}
			if child.key.gestureInteractive() || child.interactiveBelow {
				parent.interactiveBelow = true
			}
			parent.children = append(parent.children, child)
		}
		return true
	}
	if !build(root) {
		return nil, false
	}
	return root, true
}

func gestureScrollbarNode(node *device.RawNode) bool {
	if node == nil {
		return false
	}
	return strings.Contains(strings.ToLower(node.ClassName), "scrollbar") ||
		strings.Contains(strings.ToLower(node.ResourceID), "scrollbar")
}

func gestureRawValid(rect device.Rect) bool {
	return rect.Width() > 0 && rect.Height() > 0
}

// gestureMotionSample is one node matched across the three frames. Moving
// nodes must translate rigidly on the compared axis; fixed nodes must not move
// at all.
type gestureMotionSample struct {
	a, b, c        *gestureTree
	parent         *gestureMotionSample
	displacementAB int // along the predicted content direction, always > 0
	displacementBC int
	moving         bool
	rawValid       bool
}

// alignGestureTrees proves that A, B and C describe the same visible viewport
// subtree under one rigid axial translation. A content-bearing sibling must be
// unique, so a repeated or reordered row is rejected instead of guessed;
// anonymous structural wrappers may repeat because their subtrees disambiguate
// them.
func alignGestureTrees(a, b, c *gestureTree, vertical bool, sign int,
	samples *[]*gestureMotionSample, budget *int) bool {
	return alignGestureTreesUnder(a, b, c, vertical, sign, false, nil,
		samples, budget)
}

func alignGestureTreesUnder(a, b, c *gestureTree, vertical bool, sign int,
	parentMoving bool, parent *gestureMotionSample,
	samples *[]*gestureMotionSample, budget *int) bool {
	if a == nil || b == nil || c == nil {
		return false
	}
	if *budget <= 0 {
		return false
	}
	*budget--
	if a.key != b.key || a.key != c.key {
		return false
	}
	if len(a.children) != len(b.children) || len(a.children) != len(c.children) {
		return false
	}
	seen := make(map[gestureNodeKey]struct{}, len(a.children))
	for _, child := range a.children {
		if !child.key.gestureContent() {
			continue
		}
		if _, duplicate := seen[child.key]; duplicate {
			return false
		}
		seen[child.key] = struct{}{}
	}
	for index := range a.children {
		childA, childB, childC := a.children[index], b.children[index], c.children[index]
		sample := &gestureMotionSample{a: childA, b: childB, c: childC, parent: parent}
		valid := childA.rawValid && childB.rawValid && childC.rawValid
		if !valid {
			if childA.rawValid || childB.rawValid || childC.rawValid {
				// A partially unreadable geometry cannot prove motion.
				return false
			}
			if childA.key.gestureSignificant() || childA.key.gestureInteractive() {
				return false
			}
		} else {
			topAll := childA.topFree && childB.topFree && childC.topFree
			bottomAll := childA.bottomFree && childB.bottomFree && childC.bottomFree
			leftAll := childA.leftFree && childB.leftFree && childC.leftFree
			rightAll := childA.rightFree && childB.rightFree && childC.rightFree
			widthA, widthB, widthC := childA.raw.Width(), childB.raw.Width(), childC.raw.Width()
			heightA, heightB, heightC := childA.raw.Height(), childB.raw.Height(), childC.raw.Height()
			if widthA != widthB || widthA != widthC ||
				(topAll && bottomAll && (heightA != heightB || heightA != heightC)) {
				return false
			}
			if vertical {
				if childA.raw.Left != childB.raw.Left || childA.raw.Left != childC.raw.Left {
					return false
				}
			} else if childA.raw.Top != childB.raw.Top || childA.raw.Top != childC.raw.Top {
				return false
			}
			var axisEdge func(device.Rect) int
			if vertical {
				switch {
				case topAll:
					axisEdge = func(rect device.Rect) int { return rect.Top }
				case bottomAll:
					axisEdge = func(rect device.Rect) int { return rect.Bottom }
				}
			} else {
				switch {
				case leftAll:
					axisEdge = func(rect device.Rect) int { return rect.Left }
				case rightAll:
					axisEdge = func(rect device.Rect) int { return rect.Right }
				}
			}
			if axisEdge == nil {
				if childA.key.gestureInteractive() || childA.key.gestureContent() {
					return false
				}
				sample.rawValid = false
				*samples = append(*samples, sample)
				if !alignGestureTreesUnder(childA, childB, childC, vertical, sign,
					false, sample, samples, budget) {
					return false
				}
				continue
			}
			moveAB := sign * (axisEdge(childB.raw) - axisEdge(childA.raw))
			moveBC := sign * (axisEdge(childC.raw) - axisEdge(childB.raw))
			if moveAB < 0 || moveBC < 0 {
				return false
			}
			if (moveAB == 0) != (moveBC == 0) {
				return false
			}
			sample.moving = moveAB > 0
			sample.displacementAB, sample.displacementBC = moveAB, moveBC
			sample.rawValid = true
			if parentMoving && !sample.moving {
				return false
			}
		}
		*samples = append(*samples, sample)
		if !alignGestureTreesUnder(childA, childB, childC, vertical, sign,
			sample.moving, sample, samples, budget) {
			return false
		}
	}
	return true
}

// A and B require an available start at or below the static tier. This
// observation-only proof does not grant another dispatch or use old risk IDs.
func gestureScrollAxisUsable(clue *gestureSettleClue, view gestureFrameView) bool {
	return view.scope != nil && view.scope.search(clue.scroll.relaxLevel, nil, false).travel > 0
}

// gestureMarginAtC computes the conservative safety margin M at C. Every
// moving branch translates toward the predicted direction; fixed branches stay
// put. The returned margin is the first integer pixel of predicted travel at
// which a hit, visibility, overlap or trajectory proof would fail.
func gestureMarginAtC(clue *gestureSettleClue, view *gestureFrameView,
	samples []*gestureMotionSample) (int, bool) {
	if clue == nil || view == nil || view.frame == nil {
		return 0, false
	}
	margin := gestureMarginUnbounded
	if clue.kind == "scroll" {
		path, ok := gesturePathAtC(clue, view)
		if !ok {
			return 0, false
		}
		s := view.scope
		for i, sample := range samples {
			if i%64 == 0 && s.stopped() {
				return 0, false
			}
			if !sample.c.key.Scrollable || sample.c.index == view.viewport {
				continue
			}
			v := s.facts.view
			n := v.byRaw[sample.c.index]
			if !sample.rawValid || n == nil {
				return 0, false
			}
			if !isScrollContainer(n) {
				continue
			}
			r, ok := publicNodeClippedRect(n, s.screen)
			if !ok {
				return 0, false
			}
			target, _ := publicNodeClippedRect(v.byRaw[view.viewport], s.screen)
			if isCoextensiveRect(r, target) {
				continue
			}
			class := classifyScrollChild(v, n, s.dir)
			if class == scrollChildOrtho && clue.scroll.relaxLevel >= relaxLevelL2 || class == scrollChildUnknown && clue.scroll.relaxLevel >= relaxLevelL3 {
				continue
			}
			blocked, first, ok := gesturePathBlockMargin(sample.c.raw, clue.vertical, gestureNodeSign(sample, clue.contentSign), path.start, path.start)
			if !ok || blocked {
				return 0, false
			}
			// Zero with blocked=false means no future intersection.
			if first > 0 {
				margin = min(margin, first)
			}
		}
	}
	if clue.kind == "swipe" {
		hitMargin, ok := gestureSwipeHitMargin(clue, view, samples)
		if !ok {
			return 0, false
		}
		if hitMargin < margin {
			margin = hitMargin
		}
	}
	for _, sample := range samples {
		if !sample.rawValid || !sample.c.key.gestureInteractive() ||
			sample.c.key.Scrollable || sample.c.interactiveBelow ||
			sample.c.key.HasEnabled && !sample.c.key.Enabled {
			continue
		}
		landing, ok := gestureLandingMargin(sample, samples, clue.vertical,
			clue.contentSign, view.viewportRect)
		if !ok {
			return 0, false
		}
		if landing < margin {
			margin = landing
		}
	}
	return margin, true
}

// gesturePathAtC fixes the trajectory the margin applies to. The dispatched
// path is reused when C still proves it; otherwise the same container is
// replanned with the existing pure planner.
func gesturePathAtC(clue *gestureSettleClue,
	view *gestureFrameView) (scrollPlan, bool) {
	if view == nil || view.scope == nil {
		return scrollPlan{}, false
	}
	s, frame := view.scope, clue.scroll
	if !s.covered && s.validPrior(frame.start, frame.end) && s.acceptStart(frame.start, frame.relaxLevel, nil) {
		return scrollPlan{start: frame.start, end: frame.end}, true
	}
	p := s.search(frame.relaxLevel, nil, false)
	return scrollPlan{start: p.start, end: p.end}, p.travel > 0
}

// gesturePathBlockMargin checks one moving nested scroll scope against the
// fixed trajectory. It returns the first blocked pixel (strictly after the
// current safe state) or false for "never blocked in the predicted direction".
func gesturePathBlockMargin(rect device.Rect, vertical bool, sign int,
	start, end scrollPoint) (blocked bool, first int, ok bool) {
	rect = gestureExpandRect(rect, gestureGeometryErrorPx)
	low, high, exists := gesturePathBlockRange(rect, vertical, sign, start, end)
	if !exists {
		return false, 0, true
	}
	firstBad := max(low, 0)
	if firstBad >= high {
		return false, 0, true
	}
	if firstBad <= 0 {
		return true, 0, true
	}
	return false, firstBad, true
}

// gesturePathBlockRange is the integer delta interval in which the shifted
// blocking rectangle intersects the closed trajectory segment.
func gesturePathBlockRange(rect device.Rect, vertical bool, sign int,
	start, end scrollPoint) (low, high int, ok bool) {
	if vertical {
		if start.X < rect.Left || start.X >= rect.Right {
			return 0, 0, false
		}
		segmentLow, segmentHigh := min(start.Y, end.Y), max(start.Y, end.Y)
		switch {
		case sign > 0:
			return segmentLow - rect.Bottom + 1, segmentHigh - rect.Top + 1, true
		case sign < 0:
			return rect.Top - segmentHigh, rect.Bottom - segmentLow, true
		default:
			if segmentLow < rect.Bottom && segmentHigh >= rect.Top {
				return gestureIntervalMin, gestureIntervalMax, true
			}
			return 0, 0, false
		}
	}
	if start.Y < rect.Top || start.Y >= rect.Bottom {
		return 0, 0, false
	}
	segmentLow, segmentHigh := min(start.X, end.X), max(start.X, end.X)
	switch {
	case sign > 0:
		return segmentLow - rect.Right + 1, segmentHigh - rect.Left + 1, true
	case sign < 0:
		return rect.Left - segmentHigh, rect.Right - segmentLow, true
	default:
		if segmentLow < rect.Right && segmentHigh >= rect.Left {
			return gestureIntervalMin, gestureIntervalMax, true
		}
		return 0, 0, false
	}
}

// gestureSwipeHitMargin proves the fixed origin keeps the same unique hit set
// and that no moving object can sweep into it.
func gestureSwipeHitMargin(clue *gestureSettleClue, view *gestureFrameView,
	samples []*gestureMotionSample) (int, bool) {
	if clue == nil || clue.swipe == nil || view == nil {
		return 0, false
	}
	margin := gestureMarginUnbounded
	byIndex := make(map[int]*gestureMotionSample, len(samples))
	for _, sample := range samples {
		byIndex[sample.c.index] = sample
	}
	hits, ok := gestureSwipeHitSet(clue.swipe, view.frame, view.viewport)
	if !ok {
		return 0, false
	}
	hitSamples := make([]*gestureMotionSample, 0, len(hits))
	for _, index := range hits {
		sample := byIndex[index]
		if sample == nil || !sample.rawValid {
			return 0, false
		}
		hitSamples = append(hitSamples, sample)
		shrunk := gestureShrinkRect(sample.c.raw, gestureGeometryErrorPx)
		if shrunk.Empty() {
			return 0, false
		}
		low, high, inside := gesturePointInsideRange(shrunk, clue.vertical,
			gestureNodeSign(sample, clue.contentSign), clue.swipe.fromX, clue.swipe.fromY)
		if !inside || low > 0 || high <= 0 {
			return 0, false
		}
		if high < margin {
			margin = high
		}
	}
	for _, sample := range samples {
		if !sample.rawValid || gestureContainsInt(hits, sample.c.index) ||
			gestureSwipeHitContainer(sample, hitSamples) {
			continue
		}
		expanded := gestureExpandRect(sample.c.raw, gestureGeometryErrorPx)
		low, high, covered := gesturePointInsideRange(expanded, clue.vertical,
			gestureNodeSign(sample, clue.contentSign), clue.swipe.fromX, clue.swipe.fromY)
		if !covered {
			continue
		}
		first := max(low, 0)
		if first >= high {
			continue
		}
		if first <= 0 {
			return 0, false
		}
		if first < margin {
			margin = first
		}
	}
	return margin, true
}

// gestureSwipeHitContainer reports whether one sample is an ancestor or a
// geometric container of a hit node. Such a node is hit-testing structure, not
// a competing new owner.
func gestureSwipeHitContainer(sample *gestureMotionSample,
	hits []*gestureMotionSample) bool {
	for _, hit := range hits {
		if sample == hit || gestureSampleAncestor(sample, hit) ||
			gestureRectContains(sample.c.raw, hit.c.raw) {
			return true
		}
	}
	return false
}

// gestureSwipeHitSet resolves the origin hit set of one settle frame and
// proves it is the unique structural counterpart of the dispatch set.
func gestureSwipeHitSet(clue *swipeSettleClue, frame *sampleFrame,
	viewport int) ([]int, bool) {
	if clue == nil || frame == nil || frame.projection == nil ||
		frame.projection.Tree == nil || frame.projection.Tree.Root == nil ||
		clue.capture == nil {
		return nil, false
	}
	origin := swipeSettlePoint(&frame.capture, frame.projection, clue.fromX, clue.fromY, nil)
	if origin == nil || len(origin.hits) != len(clue.hitIndices) {
		return nil, false
	}
	hits := origin.hits
	screen := frame.capture.Display.Bounds()
	if clue.foreground.filtered || origin.filtered {
		proof := newPointProof(context.Background(), nil, clue.capture, &frame.capture, screen, defaultActMatchOptions())
		if proof.proveForeground(clue.foreground, origin.pointForeground, clue.fromX, clue.fromY, true) != nil {
			return nil, false
		}
	}
	viewportRect := frame.capture.Nodes[viewport].Bounds
	seenDispatch := make(map[gestureNodeKey]struct{}, len(clue.hitIndices))
	for _, oldIndex := range clue.hitIndices {
		if oldIndex < 0 || oldIndex >= len(clue.capture.Nodes) {
			return nil, false
		}
		key := gestureNodeKeyOf(&clue.capture.Nodes[oldIndex])
		if _, duplicate := seenDispatch[key]; duplicate {
			return nil, false
		}
		seenDispatch[key] = struct{}{}
	}
	indices := make([]int, 0, len(hits))
	used := make([]bool, len(clue.hitIndices))
	states := make([]uint8, len(frame.capture.Nodes))
	for _, node := range hits {
		index, mapped := origin.view.sourceIndex(node)
		if !mapped || index < 0 || index >= len(frame.capture.Nodes) {
			return nil, false
		}
		if nearest, ok := nearestSwipeViewport(&frame.capture, index); !ok || nearest != viewport {
			return nil, false
		}
		descendant, valid := rawIsStrictDescendant(&frame.capture, viewport, index, states)
		if !valid || (!descendant && index != viewport) {
			return nil, false
		}
		matched := -1
		for position, oldIndex := range clue.hitIndices {
			if used[position] || oldIndex < 0 || oldIndex >= len(clue.capture.Nodes) {
				continue
			}
			oldRaw := &clue.capture.Nodes[oldIndex]
			newRaw := &frame.capture.Nodes[index]
			if gestureNodeKeyOf(oldRaw) != gestureNodeKeyOf(newRaw) ||
				!sameStructuralChain(structuralChainOf(clue.capture, oldIndex),
					structuralChainOf(&frame.capture, index)) {
				continue
			}
			if !gestureSwipePointCompatible(oldRaw, newRaw, clue.fromX, clue.fromY,
				screen, viewportRect) {
				continue
			}
			if matched >= 0 {
				// More than one identical candidate makes the pairing
				// ambiguous and the relaxation inapplicable.
				return nil, false
			}
			matched = position
		}
		if matched < 0 {
			return nil, false
		}
		used[matched] = true
		indices = append(indices, index)
	}
	for _, paired := range used {
		if !paired {
			return nil, false
		}
	}
	return indices, true
}

func swipeSettlePoint(c *device.Capture, p *Projection, x, y int, stopped func() bool) *pointHitFrame {
	view, err := buildProjectionView(p, c)
	if err != nil {
		return nil
	}
	view.stopped = stopped
	topo, ok := ensureTapViewTopology(nil, view)
	if !ok {
		return nil
	}
	frame, err := resolvePointFrame(view, topo, x, y, &protocol.Operation{Type: "swipe"})
	if err != nil || len(frame.hits) == 0 || len(frame.hits) > maxPointHitSet {
		return nil
	}
	return frame
}

// gestureSwipePointCompatible keeps the existing swipe point rule for a fully
// visible node and allows an axial translation of the same node: after an
// inertial frame the origin row may move, but it must keep its identity, size
// and the fixed origin point.
func gestureSwipePointCompatible(oldRaw, newRaw *device.RawNode, x, y int,
	screen, viewport device.Rect) bool {
	if swipePointNodeCompatible(oldRaw, newRaw, x, y, screen) {
		return true
	}
	if oldRaw == nil || newRaw == nil {
		return false
	}
	if oldRaw.DisplayID != newRaw.DisplayID ||
		oldRaw.Package != newRaw.Package || oldRaw.ClassName != newRaw.ClassName ||
		oldRaw.Editable != newRaw.Editable {
		return false
	}
	left, right := structureKeyOf(oldRaw), structureKeyOf(newRaw)
	if compareOptional(left.Resource, right.Resource) == triMismatch {
		return false
	}
	for _, pair := range [][2]tri{
		{left.Clickable, right.Clickable},
		{left.LongClickable, right.LongClickable},
		{left.Scrollable, right.Scrollable},
		{left.Enabled, right.Enabled},
		{left.Password, right.Password},
		{left.Checkable, right.Checkable},
	} {
		if compareTri(pair[0], pair[1]) == triMismatch {
			return false
		}
	}
	oldActive := left.EffectiveTap || knownTrue(left.LongClickable) ||
		knownTrue(left.Scrollable) || oldRaw.Editable
	newActive := right.EffectiveTap || knownTrue(right.LongClickable) ||
		knownTrue(right.Scrollable) || newRaw.Editable
	if oldActive || newActive {
		if compareOptional(left.Text, right.Text) == triMismatch ||
			compareOptional(left.Description, right.Description) == triMismatch {
			return false
		}
	}
	if !rectValidOnScreen(newRaw.Bounds, screen) || !newRaw.Bounds.Contains(x, y) {
		return false
	}
	if oldRaw.RawBounds.Width() != newRaw.RawBounds.Width() {
		return false
	}
	clipped := newRaw.Bounds.Top <= viewport.Top || newRaw.Bounds.Bottom >= viewport.Bottom
	if !clipped && oldRaw.RawBounds.Height() != newRaw.RawBounds.Height() {
		return false
	}
	return true
}

// gestureLandingMargin picks the landing point the current tap rules would
// accept first and returns the first predicted pixel at which that point leaves
// the same owner.
func gestureLandingMargin(target *gestureMotionSample,
	samples []*gestureMotionSample, vertical bool, sign int,
	viewport device.Rect) (int, bool) {
	if target == nil || !target.rawValid {
		return 0, false
	}
	visible := target.c.clipped.Intersect(viewport)
	if visible.Empty() {
		return 0, false
	}
	var candidates []tapStaticPoint
	if x, y, ok := tapSafeCenter(visible); ok {
		candidates = append(candidates, tapStaticPoint{x: x, y: y})
	}
	candidates = append(candidates, tapStaticGridPoints(visible)...)
	seen := make(map[[2]int]struct{}, len(candidates))
	for _, candidate := range candidates {
		if _, duplicate := seen[[2]int{candidate.x, candidate.y}]; duplicate {
			continue
		}
		seen[[2]int{candidate.x, candidate.y}] = struct{}{}
		if !target.c.raw.Contains(candidate.x, candidate.y) {
			continue
		}
		covered := false
		for _, other := range samples {
			if other == target || !other.rawValid ||
				!other.c.key.gestureInteractive() || other.c.key.Scrollable ||
				gestureSampleAncestor(other, target) ||
				gestureRectContains(other.c.clipped, target.c.clipped) {
				continue
			}
			if other.c.clipped.Contains(candidate.x, candidate.y) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		shrunk := gestureShrinkRect(target.c.raw, gestureGeometryErrorPx)
		if shrunk.Empty() {
			return 0, false
		}
		low, high, inside := gesturePointInsideRange(shrunk, vertical,
			gestureNodeSign(target, sign), candidate.x, candidate.y)
		if !inside || low > 0 || high <= 0 {
			continue
		}
		margin := high
		valid := true
		for _, other := range samples {
			if other == target || !other.rawValid ||
				!other.c.key.gestureInteractive() || other.c.key.Scrollable ||
				gestureSampleAncestor(other, target) ||
				gestureRectContains(other.c.raw, target.c.raw) {
				continue
			}
			expanded := gestureExpandRect(other.c.raw, gestureGeometryErrorPx)
			otherLow, otherHigh, otherCovered := gesturePointInsideRange(
				expanded, vertical, gestureNodeSign(other, sign), candidate.x, candidate.y)
			if !otherCovered {
				continue
			}
			first := max(otherLow, 0)
			if first >= otherHigh {
				continue
			}
			if first <= 0 {
				valid = false
				break
			}
			if first < margin {
				margin = first
			}
		}
		if valid {
			return margin, true
		}
	}
	return 0, false
}

// gesturePointInsideRange is the integer delta interval in which the fixed
// point stays inside the moving rectangle.
func gesturePointInsideRange(rect device.Rect, vertical bool, sign int,
	x, y int) (low, high int, ok bool) {
	if sign == 0 {
		if rect.Contains(x, y) {
			return gestureIntervalMin, gestureIntervalMax, true
		}
		return 0, 0, false
	}
	if vertical {
		if x < rect.Left || x >= rect.Right {
			return 0, 0, false
		}
		if sign > 0 {
			low, high = y-rect.Bottom+1, y-rect.Top+1
		} else {
			low, high = rect.Top-y, rect.Bottom-y
		}
		return low, high, low < high
	}
	if y < rect.Top || y >= rect.Bottom {
		return 0, 0, false
	}
	if sign > 0 {
		low, high = x-rect.Right+1, x-rect.Left+1
	} else {
		low, high = rect.Left-x, rect.Right-x
	}
	return low, high, low < high
}

// gestureNodeSign returns the translation sign of one matched node. Fixed
// branches stay fixed for the whole predicted interval.
func gestureNodeSign(sample *gestureMotionSample, contentSign int) int {
	if sample == nil || !sample.moving {
		return 0
	}
	return contentSign
}

func gestureSampleAncestor(ancestor, node *gestureMotionSample) bool {
	for current := node; current != nil; current = current.parent {
		if current == ancestor {
			return true
		}
	}
	return false
}

func gestureRectContains(outer, inner device.Rect) bool {
	return !inner.Empty() && outer.Left <= inner.Left && outer.Top <= inner.Top &&
		outer.Right >= inner.Right && outer.Bottom >= inner.Bottom
}

func gestureContainsInt(values []int, want int) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func gestureExpandRect(rect device.Rect, amount int) device.Rect {
	return device.Rect{Left: rect.Left - amount, Top: rect.Top - amount,
		Right: rect.Right + amount, Bottom: rect.Bottom + amount}
}

func gestureShrinkRect(rect device.Rect, amount int) device.Rect {
	return device.Rect{Left: rect.Left + amount, Top: rect.Top + amount,
		Right: rect.Right - amount, Bottom: rect.Bottom - amount}
}
