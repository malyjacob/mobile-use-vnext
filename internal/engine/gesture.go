package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Coordinate gesture policy. These values are fixed server-side: one call
// produces one finite plan and the caller only chooses direction and tier.
const (
	gestureKindDoubleTap = "double_tap"
	gestureKindPinch     = "pinch"

	gestureAmountSmall  = "small"
	gestureAmountNormal = "normal"

	gestureDirectionExpand   = "expand"
	gestureDirectionContract = "contract"

	gestureAxisHorizontal = "horizontal"
	gestureAxisVertical   = "vertical"

	// gestureMaxWindowFacts bounds one frame's window inventory. The same
	// bound is enforced by the wrapper; the engine re-checks the parsed facts.
	gestureMaxWindowFacts = 64
	// gestureMaxDeepestHits bounds the deepest hit set of one center proof.
	gestureMaxDeepestHits = 64
	// gestureNearMinPixels is the fixed lower bound of the near half-distance.
	gestureNearMinPixels = 32
)

// gesturePoint is one integer display point of a finite gesture plan.
type gesturePoint struct {
	X, Y int
}

// gesturePlan is the static resolution of one coordinate gesture. It is
// computed before claim from the observed capture only and carries no live
// device state.
type gesturePlan struct {
	kind       string
	amount     string // pinch only: small or normal
	direction  string // pinch only: expand or contract
	screen     device.Display
	display    device.DisplayFact
	foreground device.Foreground
	taskID     *int
	window     device.WindowFact
	// windowOwned is true when the center had no interactive owner and the
	// window itself carries the canvas.
	windowOwned bool
	ownerIndex  int // raw index of the center owner; -1 when window-owned
	x, y        int

	axis string
	near int
	far  int
	// start1/start2 are the two contact starts; end1/end2 the two ends. All
	// four stay within the planned range.
	start1, start2 gesturePoint
	end1, end2     gesturePoint
}

// gestureFrame is the fresh revalidation result: the frame that was read, the
// plan re-proved on it, and the receiving UID confirmed for this attempt.
type gestureFrame struct {
	capture   *device.Capture
	plan      *gesturePlan
	targetUID int
}

// ----------------------------------------------------------------- errors

func gestureDisplayUnavailable() *protocol.APIError {
	return protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用")
}

func gestureStaleScreen() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeStaleScreen, "目标屏幕身份或几何已变化，本次未派发")
}

func gestureHierarchyUnavailable() *protocol.APIError {
	return protocol.NewError(503, protocol.CodeHierarchyFailed, "手势目标证据不可用，本次未派发")
}

func gestureInvalidTargetNoGeometry() *protocol.APIError {
	apiErr := protocol.NewError(422, protocol.CodeInvalidTarget, "目标点上没有可证明的前台应用窗口")
	apiErr.WithDetail("reason", "no_geometry")
	apiErr.WithDetail("scope", tapStaticScopePoint)
	return apiErr
}

func gestureAmbiguousPoint() *protocol.APIError {
	apiErr := protocol.NewError(422, protocol.CodeAmbiguousPoint, "坐标落在多个竞争目标上，请改用候选 ref")
	apiErr.WithDetail("reason", staticReasonCompetingTargets)
	apiErr.WithDetail("scope", tapStaticScopePoint)
	return apiErr
}

func gestureNoSafeTrajectory(reason string) *protocol.APIError {
	apiErr := protocol.NewError(422, protocol.CodeNoSafeTrajectory, "目标窗口内没有可证明的安全手势轨迹")
	apiErr.WithDetail("reason", reason)
	apiErr.WithDetail("scope", tapStaticScopePoint)
	return apiErr
}

func gestureTargetChangedPoint() *protocol.APIError {
	return targetChangedError(targetChangedReasonPointChanged,
		"目标窗口或中心归属已变化，本次未派发")
}

func gestureTargetChangedTrajectory() *protocol.APIError {
	return targetChangedError(targetChangedReasonTrajectoryBlocked,
		"原手势轨迹在最新界面上不再安全，本次未派发")
}

func gestureForegroundUnknown() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeForegroundUnknown,
		"无法确认目标窗口归属，本次未派发")
}

// ------------------------------------------------------------- static plan

// planStaticGesture resolves one double_tap or pinch request against the
// immutable observed capture. It performs no device I/O and never claims.
func planStaticGesture(obs *observationState, operation *protocol.Operation) (*gesturePlan, *protocol.APIError) {
	if obs == nil || obs.Projection == nil || obs.Projection.Capture == nil ||
		operation == nil || operation.Target == nil || operation.Target.UseRef {
		return nil, protocol.Invalid("手势操作需要坐标 target")
	}
	x, y := operation.Target.X, operation.Target.Y
	if !inScreen(x, y, obs.Screen) {
		return nil, protocol.NewError(422, protocol.CodeInvalidCoordinates, "坐标超出目标屏幕")
	}
	capture := obs.Projection.Capture
	if capture.Display.ID != obs.Screen.ID ||
		capture.Display.Width != obs.Screen.Width ||
		capture.Display.Height != obs.Screen.Height ||
		capture.Display.Rotation != obs.Screen.Rotation {
		return nil, gestureStaleScreen()
	}
	display, apiErr := gestureDisplayFact(obs)
	if apiErr != nil {
		return nil, apiErr
	}
	if obs.Foreground.State != device.ForegroundPresent || obs.Foreground.Package == "" {
		return nil, gestureForegroundUnknown()
	}
	window, apiErr := selectGestureWindow(capture, x, y, obs.Foreground.Package)
	if apiErr != nil {
		return nil, apiErr
	}
	owner, obstacles, rangeRect, apiErr := resolveGestureCenter(capture, window, x, y)
	if apiErr != nil {
		return nil, apiErr
	}
	plan := &gesturePlan{
		kind: operation.Type, screen: obs.Screen, display: display,
		foreground: obs.Foreground, taskID: obs.Foreground.TaskID,
		window: window, windowOwned: owner < 0, ownerIndex: owner,
		x: x, y: y,
	}
	if operation.Type == gestureKindDoubleTap {
		// A double tap proves only its one center; the center must still lie in
		// the window's usable touch range and the owner's clipped rectangle.
		if !rangeRect.Contains(x, y) {
			return nil, gestureInvalidTargetNoGeometry()
		}
		return plan, nil
	}
	plan.direction = operation.Direction
	plan.amount = operation.Amount
	if plan.amount == "" {
		plan.amount = gestureAmountNormal
	}
	if plan.amount != gestureAmountSmall && plan.amount != gestureAmountNormal {
		return nil, protocol.Invalid("pinch 的 amount 只接受 small 或 normal")
	}
	if plan.direction != gestureDirectionExpand && plan.direction != gestureDirectionContract {
		return nil, protocol.Invalid("pinch 的 direction 只接受 expand 或 contract")
	}
	near, far := gestureTravel(obs.Screen, plan.amount)
	if near < 1 || far <= near {
		return nil, gestureNoSafeTrajectory("insufficient_travel")
	}
	plan.near, plan.far = near, far
	layout, reason := chooseGestureAxis(plan, rangeRect, obstacles)
	if reason != "" {
		return nil, gestureNoSafeTrajectory(reason)
	}
	plan.axis = layout.axis
	plan.start1, plan.start2 = layout.start1, layout.start2
	plan.end1, plan.end2 = layout.end1, layout.end2
	return plan, nil
}

// gestureDisplayFact proves the two system readings around the observed frame
// and binds them to the session display.
func gestureDisplayFact(obs *observationState) (device.DisplayFact, *protocol.APIError) {
	evidence := obs.Projection.Capture.DisplayEvidence
	if evidence.Conflict {
		return device.DisplayFact{}, gestureStaleScreen()
	}
	if !evidence.Before.Present || !evidence.After.Present {
		return device.DisplayFact{}, gestureDisplayUnavailable()
	}
	if !evidence.Before.SameAs(evidence.After) {
		return device.DisplayFact{}, gestureStaleScreen()
	}
	fact := evidence.Before
	if fact.LogicalID != obs.Screen.ID || fact.Width != obs.Screen.Width ||
		fact.Height != obs.Screen.Height || fact.Rotation != obs.Screen.Rotation {
		return device.DisplayFact{}, gestureStaleScreen()
	}
	if obs.Screen.ID != 0 && fact.Name != "MobileUseAgent-"+obs.DisplayGeneration {
		return device.DisplayFact{}, gestureStaleScreen()
	}
	return fact, nil
}

// selectGestureWindow picks the unique highest window covering the point and
// proves it is the foreground package's application window.
func selectGestureWindow(capture *device.Capture, x, y int, foregroundPackage string) (
	device.WindowFact, *protocol.APIError,
) {
	if capture == nil || !capture.WindowListKnown || capture.WindowListMalformed {
		return device.WindowFact{}, gestureHierarchyUnavailable()
	}
	if capture.WindowListOverflow || len(capture.Windows) > gestureMaxWindowFacts {
		return device.WindowFact{}, gestureHierarchyUnavailable()
	}
	seen := make(map[int]struct{}, len(capture.Windows))
	bestLayer := 0
	var candidates []device.WindowFact
	for _, window := range capture.Windows {
		if _, duplicate := seen[window.ID]; duplicate {
			return device.WindowFact{}, gestureHierarchyUnavailable()
		}
		seen[window.ID] = struct{}{}
		if window.Bounds.Empty() || !window.Bounds.Contains(x, y) {
			continue
		}
		if len(candidates) == 0 || window.Layer > bestLayer {
			bestLayer = window.Layer
			candidates = []device.WindowFact{window}
			continue
		}
		if window.Layer == bestLayer {
			candidates = append(candidates, window)
		}
	}
	if len(candidates) == 0 {
		return device.WindowFact{}, gestureInvalidTargetNoGeometry()
	}
	if len(candidates) > 1 {
		return device.WindowFact{}, gestureAmbiguousPoint()
	}
	window := candidates[0]
	// AccessibilityWindowInfo.TYPE_APPLICATION is 1. The chosen top window must
	// be the foreground package's rectangle application window; a lower
	// qualifying window never rescues the point.
	if window.Type != 1 || window.Package != foregroundPackage || !window.SingleRect {
		return device.WindowFact{}, gestureInvalidTargetNoGeometry()
	}
	if window.Touchable.Empty() {
		window.Touchable = window.Bounds
	}
	return window, nil
}

// windowObstacles returns the external rectangles of same-or-higher-layer
// windows other than the selected one. Their enumeration order never matters.
func windowObstacles(windows []device.WindowFact, selected device.WindowFact) []device.Rect {
	var obstacles []device.Rect
	for _, window := range windows {
		if window.ID == selected.ID || window.Layer < selected.Layer || window.Bounds.Empty() {
			continue
		}
		obstacles = append(obstacles, window.Bounds)
	}
	return obstacles
}

// resolveGestureCenter proves the center owner inside the selected window. It
// returns the owner raw index (-1 when the window carries the canvas), the
// interactive obstacle rectangles, and the usable touch range.
func resolveGestureCenter(capture *device.Capture, window device.WindowFact, x, y int) (
	int, []device.Rect, device.Rect, *protocol.APIError,
) {
	if capture == nil || len(capture.Nodes) == 0 {
		return -1, nil, device.Rect{}, gestureHierarchyUnavailable()
	}
	if !gestureWindowEvidenceComplete(capture) {
		return -1, nil, device.Rect{}, gestureHierarchyUnavailable()
	}
	screen := capture.Display.Bounds()
	rects := make([]device.Rect, len(capture.Nodes))
	windowNodes := make([]bool, len(capture.Nodes))
	for index := range capture.Nodes {
		node := &capture.Nodes[index]
		if !node.HasWindowID || node.WindowID != window.ID {
			continue
		}
		windowNodes[index] = true
		if rect, ok := gestureNodeRect(node, screen, window.Bounds); ok {
			rects[index] = rect
		}
	}
	var hits []int
	bestDepth := -1
	for index := range capture.Nodes {
		if !windowNodes[index] || rects[index].Empty() || !capture.Nodes[index].Visible {
			continue
		}
		if !rects[index].Contains(x, y) {
			continue
		}
		depth := capture.Nodes[index].Depth
		switch {
		case depth > bestDepth:
			bestDepth = depth
			hits = []int{index}
		case depth == bestDepth:
			hits = append(hits, index)
		}
	}
	if len(hits) > gestureMaxDeepestHits {
		return -1, nil, device.Rect{}, gestureAmbiguousPoint()
	}
	owners := make([]int, 0, len(hits))
	seenOwners := make(map[int]struct{}, len(hits))
	for _, index := range hits {
		owner := nearestGestureOwner(capture, index, window.ID)
		if owner < 0 {
			continue
		}
		if _, duplicate := seenOwners[owner]; duplicate {
			continue
		}
		seenOwners[owner] = struct{}{}
		owners = append(owners, owner)
	}
	owners = innermostGestureOwners(capture, owners, window.ID)
	if len(owners) > 1 {
		return -1, nil, device.Rect{}, gestureAmbiguousPoint()
	}
	owner := -1
	if len(owners) == 1 {
		owner = owners[0]
	}
	lineage := gestureOwnerLineage(capture, owner, window.ID)
	obstacles := windowObstacles(capture.Windows, window)
	for index := range capture.Nodes {
		if !windowNodes[index] || rects[index].Empty() || !capture.Nodes[index].Visible {
			continue
		}
		if !gestureInteractive(&capture.Nodes[index]) || lineage[index] {
			continue
		}
		if rects[index].Contains(x, y) {
			return -1, nil, device.Rect{}, gestureAmbiguousPoint()
		}
		obstacles = append(obstacles, rects[index])
	}
	rangeRect := screen.Intersect(window.Touchable)
	if rangeRect.Empty() {
		return -1, nil, device.Rect{}, gestureNoSafeTrajectory("insufficient_travel")
	}
	if owner >= 0 {
		rangeRect = rangeRect.Intersect(rects[owner])
		if rangeRect.Empty() {
			return -1, nil, device.Rect{}, gestureNoSafeTrajectory("insufficient_travel")
		}
	}
	return owner, obstacles, rangeRect, nil
}

// gestureWindowEvidenceComplete requires window id and pre-clip screen bounds
// on every source node that belongs to a window. The synthetic display root
// added by the adapter is exempt; a legacy RPC frame without the private
// attributes is not complete evidence.
func gestureWindowEvidenceComplete(capture *device.Capture) bool {
	if capture == nil {
		return false
	}
	windowIDs := make(map[int]struct{}, len(capture.Windows))
	for _, window := range capture.Windows {
		windowIDs[window.ID] = struct{}{}
	}
	anyWindowNode := false
	for index := range capture.Nodes {
		node := &capture.Nodes[index]
		synthetic := node.Parent < 0 && !node.HasWindowID && len(node.Children) > 0
		if synthetic {
			continue
		}
		if node.RawBounds.Empty() && node.Bounds.Empty() && !node.HasScreenBounds {
			continue
		}
		if node.Truncated || node.EvidenceInvalid || !node.HasWindowID ||
			!node.HasScreenBounds {
			return false
		}
		if _, known := windowIDs[node.WindowID]; !known {
			return false
		}
		anyWindowNode = true
	}
	return anyWindowNode
}

// gestureNodeRect clips one source node to the screen and its window.
func gestureNodeRect(node *device.RawNode, screen, window device.Rect) (device.Rect, bool) {
	if node == nil {
		return device.Rect{}, false
	}
	raw := node.Bounds
	if node.HasScreenBounds {
		raw = node.ScreenBounds
	}
	if raw.Empty() {
		return device.Rect{}, false
	}
	clipped := raw.Intersect(screen).Intersect(window)
	if clipped.Empty() {
		return device.Rect{}, false
	}
	return clipped, true
}

// gestureInteractive reports whether one node is an interactive, editable or
// scrollable object for center ownership and obstacle purposes.
func gestureInteractive(node *device.RawNode) bool {
	if node == nil {
		return false
	}
	return node.Clickable || node.LongClickable || node.Scrollable || node.Editable
}

// nearestGestureOwner walks the raw parent chain inside one window and returns
// the nearest interactive node.
func nearestGestureOwner(capture *device.Capture, index, windowID int) int {
	if capture == nil || index < 0 || index >= len(capture.Nodes) {
		return -1
	}
	for count := 0; index >= 0 && index < len(capture.Nodes) && count < len(capture.Nodes); count++ {
		node := &capture.Nodes[index]
		if !node.HasWindowID || node.WindowID != windowID {
			return -1
		}
		if gestureInteractive(node) {
			return index
		}
		index = node.Parent
	}
	return -1
}

// innermostGestureOwners drops an owner that is a strict ancestor of another
// owner in the same window. Nested clickable wrappers are one interaction
// owner, not two competing targets.
func innermostGestureOwners(capture *device.Capture, owners []int, windowID int) []int {
	if capture == nil || len(owners) <= 1 {
		return owners
	}
	inner := make([]int, 0, len(owners))
	for _, owner := range owners {
		if owner < 0 || owner >= len(capture.Nodes) {
			continue
		}
		isOuter := false
		for _, other := range owners {
			if other == owner || other < 0 || other >= len(capture.Nodes) {
				continue
			}
			if gestureOwnerIsAncestor(capture, owner, other, windowID) {
				isOuter = true
				break
			}
		}
		if !isOuter {
			inner = append(inner, owner)
		}
	}
	if len(inner) == 0 {
		return owners
	}
	return inner
}

// gestureOwnerIsAncestor reports whether ancestor is on other's parent chain
// inside the same window.
func gestureOwnerIsAncestor(capture *device.Capture, ancestor, other, windowID int) bool {
	if capture == nil {
		return false
	}
	for count := 0; other >= 0 && other < len(capture.Nodes) && count < len(capture.Nodes); count++ {
		node := &capture.Nodes[other]
		if !node.HasWindowID || node.WindowID != windowID {
			return false
		}
		other = node.Parent
		if other == ancestor {
			return true
		}
	}
	return false
}

// gestureOwnerLineage marks the owner and its ancestors inside the window.
func gestureOwnerLineage(capture *device.Capture, owner, windowID int) []bool {
	lineage := make([]bool, len(capture.Nodes))
	if capture == nil || owner < 0 {
		return lineage
	}
	for count := 0; owner >= 0 && owner < len(capture.Nodes) && count < len(capture.Nodes); count++ {
		node := &capture.Nodes[owner]
		if !node.HasWindowID || node.WindowID != windowID {
			break
		}
		lineage[owner] = true
		owner = node.Parent
	}
	return lineage
}

// gestureTravel returns the near and far half-distances of one tier.
func gestureTravel(screen device.Display, amount string) (int, int) {
	extent := min(screen.Width, screen.Height)
	if extent <= 0 {
		return 0, 0
	}
	near := extent / 10
	if near < gestureNearMinPixels {
		near = gestureNearMinPixels
	}
	if amount == gestureAmountSmall {
		return near, near * 3 / 2
	}
	return near, near * 2
}

// gestureAxisLayout is one axis trial: the two contact segments, whether they
// fit the usable range, and whether a fixed obstacle intersects them.
type gestureAxisLayout struct {
	axis           string
	start1, start2 gesturePoint
	end1, end2     gesturePoint
	fits, blocked  bool
}

// chooseGestureAxis tries the horizontal axis first, then the vertical axis.
// A tier that cannot fit is never downgraded; a fitted axis that is blocked is
// not silently replaced by shortening the travel.
func chooseGestureAxis(plan *gesturePlan, rangeRect device.Rect, obstacles []device.Rect) (
	gestureAxisLayout, string,
) {
	center := gesturePoint{X: plan.x, Y: plan.y}
	horizontal := layoutGestureAxis(gestureAxisHorizontal, center, plan.near, plan.far,
		plan.direction, rangeRect, obstacles)
	if horizontal.fits && !horizontal.blocked {
		return horizontal, ""
	}
	vertical := layoutGestureAxis(gestureAxisVertical, center, plan.near, plan.far,
		plan.direction, rangeRect, obstacles)
	if vertical.fits && !vertical.blocked {
		return vertical, ""
	}
	if !horizontal.fits && !vertical.fits {
		return gestureAxisLayout{}, "insufficient_travel"
	}
	return gestureAxisLayout{}, "trajectory_blocked"
}

// layoutGestureAxis builds the two symmetric contact segments of one axis and
// proves the whole closed segments stay inside the range and clear obstacles.
func layoutGestureAxis(axis string, center gesturePoint, near, far int, direction string,
	rangeRect device.Rect, obstacles []device.Rect,
) gestureAxisLayout {
	layout := gestureAxisLayout{axis: axis}
	if !rangeRect.Contains(center.X, center.Y) || near <= 0 || far <= near {
		return layout
	}
	pointAt := func(sign, radius int) gesturePoint {
		if axis == gestureAxisHorizontal {
			return gesturePoint{X: center.X + sign*radius, Y: center.Y}
		}
		return gesturePoint{X: center.X, Y: center.Y + sign*radius}
	}
	nearA, farA := pointAt(-1, near), pointAt(-1, far)
	nearB, farB := pointAt(1, near), pointAt(1, far)
	if direction == gestureDirectionContract {
		nearA, farA = farA, nearA
		nearB, farB = farB, nearB
	}
	layout.start1, layout.end1 = nearA, farA
	layout.start2, layout.end2 = nearB, farB
	if !segmentWithinRect(nearA, farA, rangeRect) || !segmentWithinRect(nearB, farB, rangeRect) {
		return layout
	}
	layout.fits = true
	for _, obstacle := range obstacles {
		if obstacle.Empty() {
			continue
		}
		if segmentIntersectsRect(nearA, farA, obstacle) || segmentIntersectsRect(nearB, farB, obstacle) {
			layout.blocked = true
			break
		}
	}
	return layout
}

// segmentWithinRect proves one axis-aligned closed segment inside a half-open
// rectangle.
func segmentWithinRect(a, b gesturePoint, rect device.Rect) bool {
	if rect.Empty() {
		return false
	}
	switch {
	case a.Y == b.Y:
		low, high := a.X, b.X
		if low > high {
			low, high = high, low
		}
		return a.Y >= rect.Top && a.Y < rect.Bottom && low >= rect.Left && high < rect.Right
	case a.X == b.X:
		low, high := a.Y, b.Y
		if low > high {
			low, high = high, low
		}
		return a.X >= rect.Left && a.X < rect.Right && low >= rect.Top && high < rect.Bottom
	}
	return false
}

// segmentIntersectsRect reports whether one axis-aligned closed segment meets a
// half-open obstacle rectangle.
func segmentIntersectsRect(a, b gesturePoint, rect device.Rect) bool {
	if rect.Empty() {
		return false
	}
	switch {
	case a.Y == b.Y:
		if a.Y < rect.Top || a.Y >= rect.Bottom {
			return false
		}
		low, high := a.X, b.X
		if low > high {
			low, high = high, low
		}
		return low < rect.Right && high >= rect.Left
	case a.X == b.X:
		if a.X < rect.Left || a.X >= rect.Right {
			return false
		}
		low, high := a.Y, b.Y
		if low > high {
			low, high = high, low
		}
		return low < rect.Bottom && high >= rect.Top
	}
	return false
}

// ------------------------------------------------------- revalidation

// revalidateGestureTarget proves the plan against one fresh frame. The caller
// runs the bounded transient retry loop; this function never re-anchors, never
// changes the axis and never shortens the travel.
func (e *Engine) revalidateGestureTarget(work *workState, obs *observationState,
	plan *gesturePlan, attempt int,
) (*device.Capture, *gestureFrame, *protocol.APIError) {
	if work == nil || obs == nil || plan == nil {
		return nil, nil, gestureHierarchyUnavailable()
	}
	capture, _, apiErr := e.captureForActRevalidation(work)
	if apiErr != nil {
		return nil, nil, apiErr
	}
	if capture.DisplayEvidence.Conflict {
		return capture, nil, gestureStaleScreen()
	}
	if !capture.DisplayEvidence.Complete() {
		if !capture.DisplayEvidence.Before.Present || !capture.DisplayEvidence.After.Present {
			return capture, nil, gestureDisplayUnavailable()
		}
		return capture, nil, gestureStaleScreen()
	}
	if !capture.DisplayEvidence.Before.SameAs(plan.display) {
		return capture, nil, gestureStaleScreen()
	}
	if capture.Foreground.State != device.ForegroundPresent ||
		capture.Foreground.Package == "" {
		return capture, nil, gestureForegroundUnknown()
	}
	if capture.Foreground.Package != plan.foreground.Package {
		return capture, nil, protocol.NewError(409, protocol.CodeForegroundChanged,
			"前台窗口已变化，本次未派发")
	}
	if plan.foreground.TaskID != nil && capture.Foreground.TaskID != nil &&
		*plan.foreground.TaskID != *capture.Foreground.TaskID {
		return capture, nil, protocol.NewError(409, protocol.CodeForegroundChanged,
			"前台任务已变化，本次未派发")
	}
	userID, apiErr := e.gestureForegroundUser(work, plan, capture.Foreground)
	if apiErr != nil {
		return capture, nil, apiErr
	}
	if !capture.WindowListKnown || capture.WindowListOverflow ||
		len(capture.Windows) > gestureMaxWindowFacts {
		return capture, nil, gestureHierarchyUnavailable()
	}
	freshWindow, apiErr := selectGestureWindow(capture, plan.x, plan.y, plan.foreground.Package)
	if apiErr != nil {
		if apiErr.Code == protocol.CodeHierarchyFailed {
			return capture, nil, apiErr
		}
		return capture, nil, gestureTargetChangedPoint()
	}
	if freshWindow.ID != plan.window.ID || freshWindow.Type != plan.window.Type ||
		freshWindow.Package != plan.window.Package || freshWindow.Bounds != plan.window.Bounds ||
		freshWindow.SingleRect != plan.window.SingleRect {
		return capture, nil, gestureTargetChangedPoint()
	}
	owner, obstacles, rangeRect, apiErr := resolveGestureCenter(capture, freshWindow, plan.x, plan.y)
	if apiErr != nil {
		if apiErr.Code == protocol.CodeHierarchyFailed {
			return capture, nil, apiErr
		}
		return capture, nil, gestureTargetChangedPoint()
	}
	if plan.windowOwned {
		if owner >= 0 {
			return capture, nil, gestureTargetChangedPoint()
		}
	} else {
		if owner < 0 || plan.ownerIndex < 0 || plan.ownerIndex >= len(obs.Projection.Capture.Nodes) {
			return capture, nil, gestureTargetChangedPoint()
		}
		originalOwner := &obs.Projection.Capture.Nodes[plan.ownerIndex]
		revoked := func() bool { return e.workRevoked(work) }
		match, state := matchActTargetWithOptions(work.Ctx, revoked,
			obs.Projection.Capture, capture, originalOwner,
			defaultActMatchOptions().withoutTranslation())
		switch state {
		case actProbeUnique:
		case actProbeCancelled:
			return capture, nil, stoppedActRevalidation()
		case actProbeBudgetExhausted, actProbeMalformed:
			return capture, nil, gestureHierarchyUnavailable()
		default:
			return capture, nil, gestureTargetChangedPoint()
		}
		if indexOf(capture, match.raw) != owner {
			return capture, nil, gestureTargetChangedPoint()
		}
	}
	if plan.kind == gestureKindDoubleTap {
		if !rangeRect.Contains(plan.x, plan.y) {
			return capture, nil, gestureTargetChangedPoint()
		}
	} else {
		layout := checkGestureSegments(plan, rangeRect, obstacles)
		if !layout.fits || layout.blocked {
			return capture, nil, gestureTargetChangedTrajectory()
		}
	}
	identity, err := e.dev.PackageIdentity(work.Ctx, plan.foreground.Package, userID)
	if err != nil || !identity.Known || identity.AppUID <= 0 {
		return capture, nil, gestureForegroundUnknown()
	}
	updated := *plan
	updated.window = freshWindow
	updated.windowOwned = owner < 0
	updated.ownerIndex = owner
	return capture, &gestureFrame{capture: capture, plan: &updated, targetUID: identity.AppUID}, nil
}

// gestureForegroundUser resolves the unique same-display task and Android user
// of the foreground package.
func (e *Engine) gestureForegroundUser(work *workState, plan *gesturePlan,
	foreground device.Foreground,
) (int, *protocol.APIError) {
	if foreground.TaskID == nil {
		return 0, gestureForegroundUnknown()
	}
	snapshot, err := e.dev.TaskSnapshot(work.Ctx)
	if err != nil || !snapshot.Complete {
		return 0, gestureForegroundUnknown()
	}
	var matched []device.Task
	for _, task := range snapshot.Tasks {
		if task.DisplayID != plan.screen.ID || task.Package != plan.foreground.Package ||
			!task.Visible {
			continue
		}
		if task.TaskID != *foreground.TaskID ||
			(plan.taskID != nil && task.TaskID != *plan.taskID) {
			continue
		}
		matched = append(matched, task)
	}
	if len(matched) != 1 || !matched[0].HasUserID {
		return 0, gestureForegroundUnknown()
	}
	if plan.taskID == nil && foreground.TaskID != nil && matched[0].TaskID != *foreground.TaskID {
		return 0, gestureForegroundUnknown()
	}
	return matched[0].UserID, nil
}

// checkGestureSegments re-proves the original endpoints, tier and axis against
// a fresh usable range and fresh obstacles.
func checkGestureSegments(plan *gesturePlan, rangeRect device.Rect,
	obstacles []device.Rect,
) gestureAxisLayout {
	layout := gestureAxisLayout{
		axis: plan.axis, start1: plan.start1, end1: plan.end1,
		start2: plan.start2, end2: plan.end2,
	}
	if !rangeRect.Contains(plan.x, plan.y) ||
		!segmentWithinRect(plan.start1, plan.end1, rangeRect) ||
		!segmentWithinRect(plan.start2, plan.end2, rangeRect) {
		return layout
	}
	layout.fits = true
	for _, obstacle := range obstacles {
		if obstacle.Empty() {
			continue
		}
		if segmentIntersectsRect(plan.start1, plan.end1, obstacle) ||
			segmentIntersectsRect(plan.start2, plan.end2, obstacle) {
			layout.blocked = true
			break
		}
	}
	return layout
}

// ------------------------------------------------------------ dispatch

// dispatchGesture injects one confirmed gesture plan. The persistent ledger
// category stays tap for double_tap and swipe for pinch; the semantic action is
// carried by the operation fact.
func (e *Engine) dispatchGesture(work *workState, frame *gestureFrame) (string, *protocol.APIError) {
	if frame == nil || frame.plan == nil {
		return OutcomeNotExecuted, gestureTargetChangedPoint()
	}
	session := e.sessionForWork(work)
	if session == nil || e.workRevoked(work) {
		return OutcomeNotExecuted, protocol.NewError(409, protocol.CodeStopped, "会话已撤销")
	}
	kind := "tap"
	if frame.plan.kind == gestureKindPinch {
		kind = "swipe"
	}
	if apiErr := e.beginUIDispatch(work, kind); apiErr != nil {
		return OutcomeNotExecuted, apiErr
	}
	deadline := work.Deadline
	if deadline.IsZero() {
		deadline = time.Now().Add(2 * time.Second)
	}
	displayGeneration := device.DisplayGenerationOf(work.Ctx)
	if session.Mode == "primary" {
		// A primary display has no created-display generation; the App binds
		// the gesture to its current mode generation instead.
		displayGeneration = session.ModeGeneration
	}
	request := device.GestureRequest{
		DisplayID: session.Display.ID, Mode: session.Mode,
		AppInstance:       device.AppInstanceOf(work.Ctx),
		DisplayGeneration: displayGeneration,
		InputGeneration:   work.InputGeneration,
		Display:           frame.plan.display,
		Window:            frame.plan.window,
		TargetUID:         frame.targetUID,
		Deadline:          deadline,
		Kind:              frame.plan.kind,
		X:                 frame.plan.x, Y: frame.plan.y,
		Direction: frame.plan.direction,
		Near:      frame.plan.near, Far: frame.plan.far,
		Axis: frame.plan.axis,
	}
	receipt, dispatchErr := e.dev.Gesture(work.Ctx, request)
	e.recordUIReceipt(work, gestureDispatchReceipt(receipt))
	switch receipt {
	case device.GestureReceiptNotDispatched:
		if typed, ok := dispatchErr.(*protocol.APIError); ok && typed != nil {
			return OutcomeNotExecuted, typed
		}
		return OutcomeNotExecuted,
			protocol.NewError(503, protocol.CodeDeviceUnavailable, "手势未派发")
	case device.GestureReceiptCompleted:
		if !e.confirmGestureDispatch(work) {
			return OutcomeUncertain, actionUncertain()
		}
		return OutcomeExecuted, nil
	default:
		return OutcomeUncertain, actionUncertain()
	}
}

// confirmGestureDispatch validates the original work and records the known
// executed fact in the same critical section. A freeze that wins before this
// boundary keeps the honest unknown; a freeze that wins after it can no longer
// overwrite a timely completion.
func (e *Engine) confirmGestureDispatch(work *workState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.workAuthorizedLocked(work, time.Now()) {
		return false
	}
	work.DispatchUnknown = false
	if op := e.operations[work.OperationID]; op != nil && op.State == OperationRunning {
		op.KnownOutcome = OutcomeExecuted
	}
	return true
}

// gestureDispatchReceipt projects the gesture receipt onto the shared UI gate
// receipt. Completed gestures are terminated input calls, not unknown ones.
func gestureDispatchReceipt(receipt device.GestureReceipt) device.DispatchReceipt {
	switch receipt {
	case device.GestureReceiptNotDispatched:
		return device.DispatchNotDispatched
	case device.GestureReceiptCompleted:
		return device.DispatchTerminated
	default:
		return device.DispatchUnknown
	}
}
