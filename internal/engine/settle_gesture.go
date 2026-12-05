package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// The three-frame gesture relaxation is deliberately conservative: every
// number below is a fixed service calibration, never a request field.
const (
	// gestureGeometryErrorPx is the calibrated displacement/geometry error of
	// one hierarchy read. Anchor spread and interval expansion use it.
	gestureGeometryErrorPx = 2
	// gesturePredictionHorizon is the calibrated window from the C read start
	// to the first live revalidation read of the next action. It bounds the
	// short-term drift the relaxation may accept.
	gesturePredictionHorizon = 250 * time.Millisecond
	// gestureMaxReadCost rejects a frame whose hierarchy read is too slow for
	// the calibrated time uncertainty. Such a frame falls back to strict
	// comparison.
	gestureMaxReadCost = 500 * time.Millisecond
	// gestureReadUncertainty is the calibrated jitter of a hierarchy read's
	// effective content time. The effective interval of one start-to-start gap
	// is [gap-u, gap+u]; the systematic read cost cancels because adjacent
	// frames share the same read pipeline.
	gestureReadUncertainty = 20 * time.Millisecond
	// maxGestureProofNodes and maxGestureAnchors bound the pure-CPU proof. A
	// larger frame falls back to strict comparison instead of delaying the
	// acquisition.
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
	// operationID is the owning P. It is only used by the isolated experiment
	// build to correlate bounded facts; the shipped build never logs it here.
	operationID string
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
}

// newScrollGestureSettleClue derives the comparison clue of a confirmed
// controlled scroll. The dispatched frame already carries the proven container
// and the exact trajectory.
func newScrollGestureSettleClue(work *workState, frame *scrollFrame) *gestureSettleClue {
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
		operationID: workOperationID(work),
		kind:        "scroll", vertical: vertical, contentSign: sign, scroll: frame,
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
	hits := resolvePointSet(projection.Tree.Root, operation.From.X, operation.From.Y)
	if len(hits) == 0 || len(hits) > maxPointHitSet {
		return nil
	}
	indices := make([]int, 0, len(hits))
	seen := make(map[int]struct{}, len(hits))
	for _, node := range hits {
		index, mapped := projection.Source[node.Ref]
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
	for _, index := range indices {
		descendant, valid := rawIsStrictDescendant(capture, viewport, index,
			make([]uint8, len(capture.Nodes)))
		if !valid || (!descendant && index != viewport) {
			return nil
		}
	}
	return &gestureSettleClue{
		operationID: work.OperationID,
		kind:        "swipe", vertical: vertical, contentSign: sign,
		swipe: &swipeSettleClue{
			capture: capture, fromX: operation.From.X, fromY: operation.From.Y,
			viewportIndex: viewport,
			viewportKey:   structuralKeyOf(raw),
			viewportChain: structuralChainOf(capture, viewport),
			viewportRect:  raw.Bounds,
			hitIndices:    indices,
		},
	}
}

// nearestSwipeViewport walks the raw ancestors of one origin hit and returns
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
	viewport     int
	viewportRect device.Rect // display-clipped published viewport
	viewportRaw  device.Rect // source rectangle
}

// gestureSettleFacts is the bounded numeric outcome of one three-frame
// comparison. The shipped build uses only ok; the isolated experiment build
// serializes these closed facts to correlate calibration.
type gestureSettleFacts struct {
	ok                             bool
	reason                         string
	anchors, moving, nodes         int
	dABMin, dABMax, dBCMin, dBCMax int
	speedABLo, speedBCLo           float64
	drift                          float64
	margin                         int
	elapsed                        time.Duration
}

// gestureSettleProves evaluates the three-frame displacement relaxation. It
// is pure CPU, bounded by maxGestureProofNodes, and never touches the state
// lock or the device. A false result always leaves the strict comparison in
// charge.
func (e *Engine) gestureSettleProves(clue *gestureSettleClue, window []*sampleFrame,
	policy SettlePolicy) bool {
	ok, _ := e.gestureSettleCheck(clue, window, policy)
	return ok
}

// gestureSettleCheck is gestureSettleProves with its bounded numeric facts.
func (e *Engine) gestureSettleCheck(clue *gestureSettleClue, window []*sampleFrame,
	policy SettlePolicy) (bool, gestureSettleFacts) {
	started := time.Now()
	facts := gestureSettleFacts{reason: "clue", margin: gestureMarginUnbounded}
	fail := func(reason string) (bool, gestureSettleFacts) {
		facts.reason = reason
		facts.elapsed = time.Since(started)
		return false, facts
	}
	if clue == nil || len(window) != 3 || policy.MinDwell <= 0 {
		return fail("clue")
	}
	frames := [3]*sampleFrame{window[0], window[1], window[2]}
	for _, frame := range frames {
		if frame == nil || frame.projection == nil || frame.projection.Tree == nil ||
			frame.projection.Capture == nil || len(frame.capture.Nodes) == 0 ||
			len(frame.capture.Nodes) > maxGestureProofNodes {
			return fail("frame")
		}
		if frame.capture.CapturedAt.IsZero() {
			return fail("frame")
		}
		read := frame.readTook
		if read <= 0 {
			read = frame.took
		}
		if read <= 0 || read > gestureMaxReadCost {
			return fail("read")
		}
	}
	if frames[0].digest.screen != frames[1].digest.screen ||
		frames[0].digest.screen != frames[2].digest.screen {
		return fail("screen")
	}
	display := frames[0].capture.Display
	for _, frame := range frames[1:] {
		if frame.capture.Display.ID != display.ID ||
			frame.capture.Display.Generation != display.Generation ||
			frame.capture.Display.Width != display.Width ||
			frame.capture.Display.Height != display.Height ||
			frame.capture.Display.Rotation != display.Rotation {
			return fail("display")
		}
	}
	for index := 0; index < 2; index++ {
		if frames[index+1].capture.CapturedAt.Sub(frames[index].capture.CapturedAt) < policy.MinDwell {
			return fail("dwell")
		}
	}
	views := [3]gestureFrameView{}
	for index := range frames {
		view, ok := gestureViewportAt(clue, frames[index])
		if !ok {
			return fail("viewport")
		}
		views[index] = view
	}
	if clue.kind == "swipe" {
		for index := range frames {
			if _, ok := gestureSwipeHitSet(clue.swipe, frames[index],
				views[index].viewport); !ok {
				return fail("hits")
			}
		}
	}
	if !sameGestureOutside(&frames[0].capture, views[0].viewport,
		&frames[1].capture, views[1].viewport) ||
		!sameGestureOutside(&frames[0].capture, views[0].viewport,
			&frames[2].capture, views[2].viewport) {
		return fail("outside")
	}
	trees := [3]*gestureTree{}
	budget := maxGestureProofNodes
	for index := range frames {
		tree, ok := buildGestureTree(&frames[index].capture, views[index].viewport,
			views[index].viewportRect, &budget)
		if !ok {
			return fail("tree")
		}
		trees[index] = tree
	}
	samples := make([]*gestureMotionSample, 0, 64)
	if !alignGestureTrees(trees[0], trees[1], trees[2], clue.vertical,
		clue.contentSign, false, &samples, &budget) {
		return fail("align")
	}
	facts.nodes = len(samples)
	minimumAB, maximumAB, minimumBC, maximumBC := 0, 0, 0, 0
	anchors := 0
	moving := 0
	for _, sample := range samples {
		if !sample.moving {
			continue
		}
		moving++
		spanAB, spanBC := sample.displacementAB, sample.displacementBC
		if moving == 1 {
			minimumAB, maximumAB = spanAB, spanAB
			minimumBC, maximumBC = spanBC, spanBC
		} else {
			minimumAB, maximumAB = min(minimumAB, spanAB), max(maximumAB, spanAB)
			minimumBC, maximumBC = min(minimumBC, spanBC), max(maximumBC, spanBC)
		}
		if sample.c.key.gestureContent() {
			anchors++
		}
	}
	facts.anchors, facts.moving = anchors, moving
	facts.dABMin, facts.dABMax = minimumAB, maximumAB
	facts.dBCMin, facts.dBCMax = minimumBC, maximumBC
	if anchors < 3 || anchors > maxGestureAnchors || moving == 0 {
		return fail("anchors")
	}
	if maximumAB-minimumAB > gestureGeometryErrorPx ||
		maximumBC-minimumBC > gestureGeometryErrorPx {
		return fail("spread")
	}
	lowAB := minimumAB - gestureGeometryErrorPx
	lowBC := minimumBC - gestureGeometryErrorPx
	highBC := maximumBC + gestureGeometryErrorPx
	if lowAB <= 0 || lowBC <= 0 {
		return fail("movement")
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
		return fail("time")
	}
	lowSpeedAB := float64(lowAB) / dtHiAB.Seconds()
	highSpeedBC := float64(highBC) / dtLoBC.Seconds()
	facts.speedABLo, facts.speedBCLo = lowSpeedAB, highSpeedBC
	// Recent deceleration is the positive trend: the fastest C segment is
	// still slower than the slowest A->B segment.
	if !(highSpeedBC < lowSpeedAB) {
		return fail("decel")
	}
	drift := highSpeedBC*gesturePredictionHorizon.Seconds() + float64(gestureGeometryErrorPx)
	facts.drift = drift
	if clue.kind == "scroll" {
		for index := 0; index < 2; index++ {
			if !gestureScrollAxisUsable(clue, views[index]) {
				return fail("axis")
			}
		}
	}
	margin, ok := gestureMarginAtC(clue, &views[2], samples)
	if !ok {
		return fail("margin")
	}
	facts.margin = margin
	if !(drift < float64(margin)) {
		return fail("drift")
	}
	facts.ok = true
	facts.reason = "ok"
	facts.elapsed = time.Since(started)
	return true, facts
}

func workOperationID(work *workState) string {
	if work == nil {
		return ""
	}
	return work.OperationID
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
			raw.Bounds != clue.scroll.container.Bounds ||
			raw.RawBounds != clue.scroll.container.RawBounds {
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
				raw.Bounds != swipe.viewportRect {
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

// gestureOutsideKey is the bounds-free structural identity of the non-viewport
// part of a frame. Text and description are excluded on purpose.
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
		Clickable: node.Clickable, LongClickable: node.LongClickable,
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
		Clickable: node.Clickable, LongClickable: node.LongClickable,
		Scrollable: node.Scrollable, Editable: node.Editable,
		Checkable: node.Checkable, Password: node.Password,
		HasEnabled: node.HasEnabled, Enabled: node.Enabled,
		HasChecked: node.HasChecked, Checked: node.Checked,
		HasSelected: node.HasSelected, Selected: node.Selected,
		HasFocused: node.HasFocused, Focused: node.Focused,
	}
}

func (key gestureNodeKey) gestureContent() bool {
	return key.Text != "" || key.Description != "" || key.ResourceID != ""
}

func (key gestureNodeKey) gestureSignificant() bool {
	return key.gestureContent() || key.Clickable || key.LongClickable ||
		key.Scrollable || key.Editable || key.Checkable
}

func (key gestureNodeKey) gestureInteractive() bool {
	return key.Clickable || key.LongClickable || key.Scrollable ||
		key.Editable || key.Checkable
}

// gestureTree is the visible viewport subtree of one frame.
type gestureTree struct {
	index    int
	key      gestureNodeKey
	raw      device.Rect
	clipped  device.Rect
	rawValid bool
	children []*gestureTree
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
		rawValid: gestureRawValid(raw.RawBounds), children: nil,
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
			if !childRaw.Visible || childRaw.Bounds.Empty() {
				continue
			}
			visible := childRaw.Bounds.Intersect(viewportRect)
			if visible.Empty() {
				continue
			}
			child := &gestureTree{
				index: childIndex, key: gestureNodeKeyOf(childRaw),
				raw: childRaw.RawBounds, clipped: visible,
				rawValid: gestureRawValid(childRaw.RawBounds),
			}
			if !build(child) {
				return false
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

func gestureRawValid(rect device.Rect) bool {
	return rect.Width() > 0 && rect.Height() > 0
}

// gestureMotionSample is one node matched across the three frames. Moving
// nodes must translate rigidly on the compared axis; fixed nodes must not move
// at all.
type gestureMotionSample struct {
	a, b, c        *gestureTree
	displacementAB int // along the predicted content direction, always > 0
	displacementBC int
	moving         bool
	rawValid       bool
}

// alignGestureTrees proves that A, B and C describe the same visible viewport
// subtree under one rigid axial translation. Significant siblings must be
// unique at every level, so a reorder, a duplicate row, an entering row or an
// exiting row is rejected instead of guessed.
func alignGestureTrees(a, b, c *gestureTree, vertical bool, sign int,
	parentMoving bool, samples *[]*gestureMotionSample, budget *int) bool {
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
		if !child.key.gestureSignificant() {
			continue
		}
		if _, duplicate := seen[child.key]; duplicate {
			return false
		}
		seen[child.key] = struct{}{}
	}
	for index := range a.children {
		childA, childB, childC := a.children[index], b.children[index], c.children[index]
		sample := &gestureMotionSample{a: childA, b: childB, c: childC}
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
			if childA.raw.Width() != childB.raw.Width() ||
				childA.raw.Width() != childC.raw.Width() ||
				childA.raw.Height() != childB.raw.Height() ||
				childA.raw.Height() != childC.raw.Height() {
				return false
			}
			if gestureCrossStart(childA.raw, vertical) != gestureCrossStart(childB.raw, vertical) ||
				gestureCrossStart(childA.raw, vertical) != gestureCrossStart(childC.raw, vertical) {
				return false
			}
			moveAB := sign * (gestureAxisStart(childB.raw, vertical) -
				gestureAxisStart(childA.raw, vertical))
			moveBC := sign * (gestureAxisStart(childC.raw, vertical) -
				gestureAxisStart(childB.raw, vertical))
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
		if !alignGestureTrees(childA, childB, childC, vertical, sign,
			sample.moving, samples, budget) {
			return false
		}
	}
	return true
}

func gestureAxisStart(rect device.Rect, vertical bool) int {
	if vertical {
		return rect.Top
	}
	return rect.Left
}

func gestureCrossStart(rect device.Rect, vertical bool) int {
	if vertical {
		return rect.Left
	}
	return rect.Top
}

// gestureScrollAxisUsable proves that the same scope still offers a non-empty
// safe interval for the requested axis. The exact dispatched path may be
// replanned at C, but every frame must keep the same scroll scope usable.
func gestureScrollAxisUsable(clue *gestureSettleClue,
	view gestureFrameView) bool {
	if clue == nil || clue.scroll == nil || view.frame == nil {
		return false
	}
	screen := view.frame.capture.Display.Bounds()
	clipped := view.viewportRect.Intersect(screen)
	if clipped.Empty() {
		return false
	}
	coord := clue.scroll.orthogonalCoord
	if coord == 0 {
		coord = orthogonalCenter(clipped, clue.vertical)
	}
	space, ok := scrollSafeSpansAt(view.frame.projection, view.viewport, clipped,
		clue.scroll.direction, coord)
	if !ok {
		return false
	}
	span, ok := space.longestSpan(clue.scroll.direction)
	return ok && span.length() > 0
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
		for _, sample := range samples {
			if !sample.rawValid || !sample.c.key.Scrollable ||
				sample.c.index == view.viewport {
				continue
			}
			blocked, first, ok := gesturePathBlockMargin(sample.c.raw,
				clue.vertical, gestureNodeSign(sample, clue.contentSign), path.start, path.end)
			if !ok {
				return 0, false
			}
			if blocked {
				return 0, false
			}
			if first < margin {
				margin = first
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
			sample.c.key.Scrollable || sample.c.key.HasEnabled && !sample.c.key.Enabled {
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
	if clue == nil || clue.scroll == nil || view == nil || view.frame == nil {
		return scrollPlan{}, false
	}
	frame := view.frame
	screen := frame.capture.Display.Bounds()
	clipped := view.viewportRect.Intersect(screen)
	if clipped.Empty() {
		return scrollPlan{}, false
	}
	coord := clue.scroll.orthogonalCoord
	if coord == 0 {
		coord = orthogonalCenter(clipped, clue.vertical)
	}
	space, ok := scrollSafeSpansAt(frame.projection, view.viewport, clipped,
		clue.scroll.direction, coord)
	if ok && space.provesSegment(clue.scroll.start, clue.scroll.end, clipped, screen) {
		return scrollPlan{start: clue.scroll.start, end: clue.scroll.end}, true
	}
	replanned, _ := planScrollOnAxes(frame.projection, view.viewport, clipped,
		clue.scroll.direction, clue.scroll.amount, clue.scroll.selector,
		clue.scroll.mode)
	if replanned == nil {
		return scrollPlan{}, false
	}
	return *replanned, true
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
	C, ok := gestureSwipeHitSet(clue.swipe, view.frame, view.viewport)
	if !ok {
		return 0, false
	}
	cHits := C
	for _, index := range cHits {
		sample := byIndex[index]
		if sample == nil || !sample.rawValid {
			return 0, false
		}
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
		if !sample.rawValid {
			continue
		}
		if isHit := gestureContainsInt(cHits, sample.c.index); isHit {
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

func gestureContainsInt(values []int, want int) bool {
	for _, value := range values {
		if value == want {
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
	hits := resolvePointSet(frame.projection.Tree.Root, clue.fromX, clue.fromY)
	if len(hits) != len(clue.hitIndices) {
		return nil, false
	}
	screen := frame.capture.Display.Bounds()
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
		index, mapped := frame.projection.Source[node.Ref]
		if !mapped || index < 0 || index >= len(frame.capture.Nodes) {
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
			if !swipePointNodeCompatible(oldRaw, newRaw, clue.fromX, clue.fromY, screen) {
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
				!other.c.key.gestureInteractive() || other.c.key.Scrollable {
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
				!other.c.key.gestureInteractive() || other.c.key.Scrollable {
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

func gestureExpandRect(rect device.Rect, amount int) device.Rect {
	return device.Rect{Left: rect.Left - amount, Top: rect.Top - amount,
		Right: rect.Right + amount, Bottom: rect.Bottom + amount}
}

func gestureShrinkRect(rect device.Rect, amount int) device.Rect {
	return device.Rect{Left: rect.Left + amount, Top: rect.Top + amount,
		Right: rect.Right - amount, Bottom: rect.Bottom - amount}
}
