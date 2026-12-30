package engine

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// attachActRejectionDiagnostics only annotates the first result's error copy.
// All refs here belong to the projection actually published with that result.
func (e *Engine) attachActRejectionDiagnostics(ctx context.Context, resultErr *protocol.Error,
	original, published *observationState, operation *protocol.Operation, tap *tapPlan,
	point *pointCheck, scroll *scrollPlan, originalRef string) {
	if ctx.Err() != nil || resultErr.Code != protocol.CodeTargetChanged {
		return
	}
	view, apiErr := collectTapPublicView(published)
	if apiErr != nil {
		return
	}
	view.stopped = func() bool { return ctx.Err() != nil }
	if _, ok := ensureTapViewTopology(published, view); !ok {
		return
	}
	reason, _ := resultErr.Details["reason"].(string)
	var candidates []map[string]any
	var blockers []string
	var matched *protocol.Node
	if originalRef != "" {
		var want *device.RawNode
		if scroll != nil {
			want = sourceNode(original, originalRef)
		} else if tap != nil {
			want = tap.targetRaw
		}
		matched = e.matchRejectedPublicTarget(ctx, original, published, operation.Type, want)
		if matched != nil && scroll != nil {
			entries := collectScrollAncestorAndPageCandidates(published, view, matched)
			candidates = buildFilteredScrollCandidates(published, view, operation, matched, entries)
		} else if matched != nil {
			execution := matched
			if raw := tapPlanExecutionRaw(tap); reason == targetChangedReasonScopeBlocked && raw != nil && raw != want {
				execution = e.matchRejectedPublicTarget(ctx, original, published, operation.Type, raw)
			}
			entries, refs := matchedTapRejectionDiagnostics(published, view, operation, matched, execution, tap, reason)
			candidates = buildStaticCandidates(published, view, operation, entries)
			blockers = refs
		}
	} else if reason == targetChangedReasonPointChanged && operation.Target != nil &&
		operation.Type != "scroll" && sameScreenGeometry(original.Screen, published.Screen) {
		blockers = e.changedPointBlockingRefs(ctx, original, published, view, operation)
	}
	if scroll != nil && reason == targetChangedReasonTrajectoryBlocked {
		// The chosen container can differ from the request's selector. Only the
		// chosen container's fresh trajectory can name blockers.
		container := matched
		if container == nil || scroll.container != sourceNode(original, originalRef) {
			container = e.matchRejectedPublicTarget(ctx, original, published, operation.Type, scroll.container)
		}
		if container != nil {
			blockers = rejectedScrollBlockingRefs(published, view, container, scroll)
		}
	}

	// A matched scroll target already checked page entries in its own window.
	// A geometry-only fallback must not undo that window filter.
	if len(candidates) == 0 && ctx.Err() == nil && (scroll == nil || matched == nil) {
		region := actDiagnosticRegion(original, published, operation, originalRef)
		if operation.Type == "scroll" {
			candidates = buildScrollRectRejectionCandidates(published, view, operation, matched, region)
			if len(candidates) == 0 && !region.Empty() {
				candidates = buildScrollRectRejectionCandidates(published, view, operation, matched, device.Rect{})
			}
		} else {
			candidates = buildRectRejectionCandidates(original, published, view, operation, matched, region, originalRef)
		}
	}
	if len(candidates) > 0 {
		resultErr.Details["candidates"] = candidates
	}
	if clean := boundedBlockingRefs(blockers); len(clean) > 0 {
		resultErr.Details["blocking_refs"] = clean
	}
}

func (e *Engine) matchRejectedPublicTarget(ctx context.Context, original, published *observationState,
	kind string, want *device.RawNode) *protocol.Node {
	if want == nil || original.Projection == nil || original.Projection.Capture == nil {
		return nil
	}
	before, after := original.Projection.Capture, published.Projection.Capture
	var match actMatch
	var state actProbeState
	if kind == "scroll" {
		match, state = e.probeActNodeWith(ctx, nil, before, after, want, actMatchOptionsForOperation(kind))
	} else {
		// A text rejection must locate its public target under the same
		// relaxation the live revalidation used, otherwise a changed editable
		// value would drop the blocking_refs/candidates attribution.
		options := tapFrameOptions{}
		if kind == "text" {
			options.match = actMatchOptionsForOperation(kind)
		}
		match, state = e.probeTapFrameNode(ctx, nil, before, after, want, false, options)
	}
	if state != actProbeUnique {
		return nil
	}
	return publicNodeByRawIndex(published.Projection, indexOf(after, match.raw))
}

func matchedTapRejectionDiagnostics(obs *observationState, view *tapPublicView, operation *protocol.Operation,
	target, execution *protocol.Node, tap *tapPlan, reason string) ([]candidateEntry, []string) {
	screen := screenRectFromDisplay(obs.Screen)
	action := protocol.Action(operation.Type)
	var entries []candidateEntry
	if action == protocol.ActionText {
		entries = collectTextFallbackCandidates(view, target, screen)
	} else {
		entries = collectTapFallbackCandidates(view, target, action, screen, true)
	}
	if reason != targetChangedReasonScopeBlocked || execution == nil {
		return entries, nil
	}
	input, apiErr := buildTapInput(obs, view, execution)
	if apiErr != nil {
		return entries, nil
	}
	scope, apiErr := collectTapScope(input)
	if apiErr != nil {
		return entries, nil
	}
	if !scope.bindTouch(view, tap != nil && tap.directRef && tap.delegateRaw == nil) {
		return entries, nil
	}

	points := tapStaticCandidatePoints(scope, input.targetRaw)
	if tap != nil && scope.base.Contains(tap.x, tap.y) {
		points = append(points, tapStaticPoint{x: tap.x, y: tap.y})
	}
	diagnosis := diagnoseTapStaticFailure(view, scope, execution, false, points)
	blockedEntries, blockers := collectDirectBlockingDiagnostics(view, execution, action, screen, diagnosis)
	// Revalidation can also fail the whole-tree occlusion proof after direct
	// scope planning passes. Check its old point and freshly planned point.
	if tap != nil && scope.base.Contains(tap.x, tap.y) {
		for _, owner := range scope.externalOwners(view, tap.x, tap.y) {
			blockers = append(blockers, owner.Ref)
		}
	}
	if plan, planErr := chooseTapPlan(scope, input, execution, action, time.Time{}); planErr == nil {
		for _, owner := range scope.externalOwners(view, plan.x, plan.y) {
			blockers = append(blockers, owner.Ref)
		}
	}
	return append(blockedEntries, entries...), blockers
}

func rejectedScrollBlockingRefs(obs *observationState, view *tapPublicView, target *protocol.Node,
	plan *scrollPlan) []string {
	info := view.info[target]
	if info == nil || !info.hasSource || info.rawIndex < 0 || info.rawIndex >= len(view.capture.Nodes) {
		return nil
	}
	scope := prepareScrollScope(obs.Projection, refFacts(view, target, true), plan.direction, plan.amount, plan.mode == scrollModeInnerFallback)
	if scope == nil || scope.base.Empty() {
		return nil
	}
	failure := scope.failure(plan)
	if scope.stopped() {
		return nil
	}
	return failure.refs()
}

func (e *Engine) changedPointBlockingRefs(ctx context.Context, original, published *observationState,
	view *tapPublicView, operation *protocol.Operation) []string {
	x, y := operation.Target.X, operation.Target.Y
	if !inScreen(x, y, published.Screen) {
		return nil
	}
	// A coordinate content rejection now names only cross-window evidence.
	// Same-window nodes are not the cause and must not be blamed as blockers.
	oldCapture := original.Projection.Capture
	freshCapture := published.Projection.Capture
	if oldCapture == nil || freshCapture == nil || !oldCapture.WindowListKnown || !freshCapture.WindowListKnown {
		return nil
	}
	oldID, oldLayer, oldFound := -1, -int(^uint(0)>>1), false
	for _, w := range oldCapture.Windows {
		r := w.Touchable
		if r.Empty() {
			r = w.Bounds
		}
		if r.Contains(x, y) && (!oldFound || w.Layer > oldLayer) {
			oldID, oldLayer, oldFound = w.ID, w.Layer, true
		}
	}
	var blockers []string
	for i, node := range view.nodes {
		if i%64 == 0 && ctx.Err() != nil {
			return nil
		}
		info := view.info[node]
		if info == nil || !info.hasSource || node.Bounds == nil || !node.Bounds.Contains(x, y) {
			continue
		}
		raw := &freshCapture.Nodes[info.rawIndex]
		if !raw.HasWindowID || raw.WindowID == oldID {
			continue
		}
		for _, w := range freshCapture.Windows {
			r := w.Touchable
			if r.Empty() {
				r = w.Bounds
			}
			if w.ID == raw.WindowID && r.Contains(x, y) && (!oldFound || w.Layer >= oldLayer) {
				blockers = append(blockers, node.Ref)
				break
			}
		}
	}
	return blockers
}

func actDiagnosticRegion(original, published *observationState, operation *protocol.Operation,
	originalRef string) device.Rect {
	if !sameScreenGeometry(original.Screen, published.Screen) {
		return device.Rect{}
	}
	if originalRef != "" {
		if original.Projection != nil && original.Projection.Tree != nil {
			node, _ := findPublicNodeBounded(original.Projection.Tree.Root, originalRef)
			bounds, _ := publicNodeClippedRect(node, screenRectFromDisplay(original.Screen))
			return bounds
		}
		return device.Rect{}
	}
	target := operation.Target
	if target != nil && inScreen(target.X, target.Y, published.Screen) {
		return device.Rect{Left: target.X, Top: target.Y, Right: target.X + 1, Bottom: target.Y + 1}
	}
	return device.Rect{}
}

func buildScrollRectRejectionCandidates(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, exclude *protocol.Node, region device.Rect) []map[string]any {
	entries := collectScrollRectRejectionCandidates(obs, view, operation, exclude, region)
	entries = filterScrollCandidateEntries(obs, view, operation, nil, entries)
	return buildActionCandidates(obs, view, operation, entries, true)
}

// collectScrollRectRejectionCandidates preserves the scroll-specific collection
// and area-descending order unchanged.
func collectScrollRectRejectionCandidates(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, exclude *protocol.Node, region device.Rect) []candidateEntry {
	type scoredCandidate struct {
		entry    candidateEntry
		readable bool
		area     int64
		overlap  int64
		distance int64
	}
	screen := screenRectFromDisplay(obs.Screen)
	local := !region.Empty()
	x, y := region.Center()
	var scored []scoredCandidate
	for _, node := range view.nodes {
		if node == exclude || !isScrollContainer(node) || !directAxis(view, node, operation.Direction) {
			continue
		}
		bounds, ok := publicNodeClippedRect(node, screen)
		if !ok {
			continue
		}
		overlap := rectArea64(bounds.Intersect(region))
		if local && overlap == 0 {
			continue
		}
		relation := candidateRelationPageScroll
		if local {
			relation = candidateRelationOverlapping
		}
		centerX, centerY := bounds.Center()
		scored = append(scored, scoredCandidate{
			entry:    candidateEntry{node: node, relation: relation},
			readable: !anonymousPlainNode(node), area: rectArea64(bounds),
			overlap: overlap, distance: pointDistSq64(centerX, centerY, x, y),
		})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		a, b := scored[i], scored[j]
		if local && a.overlap != b.overlap {
			return a.overlap > b.overlap
		}
		if local && a.distance != b.distance {
			return a.distance < b.distance
		}
		if a.readable != b.readable {
			return a.readable
		}
		return a.area > b.area
	})
	entries := make([]candidateEntry, 0, len(scored))
	for _, candidate := range scored {
		entries = append(entries, candidate.entry)
	}
	return entries
}

const (
	oversizedAncestorAreaRatio = 4
	maxCandidateReadableNodes  = 64
	maxCandidateProfileNodes   = 64
)

// candidateHasReadableIdentity reports a real non-blank label/value/hint/resource
// or a bounded non-editable visible unprotected raw subtree text/description.
func candidateHasReadableIdentity(view *tapPublicView, node *protocol.Node) bool {
	if view == nil || node == nil {
		return false
	}
	for _, label := range node.Label {
		if strings.TrimSpace(label) != "" {
			return true
		}
	}
	for _, value := range []*string{node.Value, node.Hint, node.Resource} {
		if value != nil && strings.TrimSpace(*value) != "" {
			return true
		}
	}
	info := view.info[node]
	if info == nil || !info.hasSource || view.capture == nil ||
		info.rawIndex < 0 || info.rawIndex >= len(view.capture.Nodes) {
		return false
	}
	stack := []int{info.rawIndex}
	seen := make(map[int]struct{}, 8)
	visited := 0
	for len(stack) > 0 && visited < maxCandidateReadableNodes {
		if view.planningCancelled() {
			return false
		}
		index := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if index < 0 || index >= len(view.capture.Nodes) {
			continue
		}
		if _, dup := seen[index]; dup {
			continue
		}
		seen[index] = struct{}{}
		visited++
		raw := &view.capture.Nodes[index]
		if raw.Visible && !raw.Password && !raw.Editable {
			if raw.TextSet && strings.TrimSpace(raw.Text) != "" ||
				raw.DescSet && strings.TrimSpace(raw.Description) != "" {
				return true
			}
		}
		stack = append(stack, raw.Children...)
	}
	return false
}

// boundedCandidateTexts collects non-dynamic identity exact strings and N3
// skeletons over at most maxNodes raw nodes of the subtree (including root).
func boundedCandidateTexts(capture *device.Capture, rootIdx, maxNodes int,
	stopped func() bool) (map[string]struct{}, map[string]struct{}) {
	exactSet := make(map[string]struct{})
	skelSet := make(map[string]struct{})
	if capture == nil || rootIdx < 0 || rootIdx >= len(capture.Nodes) {
		return exactSet, skelSet
	}
	stack := []int{rootIdx}
	seen := make(map[int]struct{}, 16)
	visited := 0
	for len(stack) > 0 && visited < maxNodes {
		if stopped != nil && stopped() {
			return exactSet, skelSet
		}
		index := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if index < 0 || index >= len(capture.Nodes) {
			continue
		}
		if _, dup := seen[index]; dup {
			continue
		}
		seen[index] = struct{}{}
		visited++
		for _, text := range actRebindNodeTexts(&capture.Nodes[index], false) {
			if text == "" || isDynamicNumericToken(text) {
				continue
			}
			exactSet[text] = struct{}{}
			if sk := numericSkeleton(text); sk != text {
				skelSet[sk] = struct{}{}
			}
		}
		stack = append(stack, capture.Nodes[index].Children...)
	}
	return exactSet, skelSet
}

type actRejectionOriginalProfile struct {
	valid    bool
	role     protocol.Role
	resource string
	subExact map[string]struct{}
	skels    map[string]struct{}
	oldArea  int64
}

func buildActRejectionOriginalProfile(original *observationState, originalRef string, region device.Rect) actRejectionOriginalProfile {
	profile := actRejectionOriginalProfile{
		subExact: make(map[string]struct{}),
		skels:    make(map[string]struct{}),
	}
	if originalRef != "" && !region.Empty() {
		profile.oldArea = rectArea64(region)
	}
	if originalRef == "" || original == nil || original.Projection == nil ||
		original.Projection.Capture == nil {
		return profile
	}
	capture := original.Projection.Capture
	raw := sourceNode(original, originalRef)
	rawIndex := indexOf(capture, raw)
	if raw == nil || rawIndex < 0 {
		return profile
	}
	profile.valid = true
	if original.Projection.Tree != nil {
		if pub, ok := findPublicNodeBounded(original.Projection.Tree.Root, originalRef); ok && pub != nil {
			profile.role = pub.Role
			if pub.Resource != nil && *pub.Resource != "" && !isPlaceholderResourceID(*pub.Resource) {
				profile.resource = *pub.Resource
			}
		}
	}
	if res, ok := effectiveResourceID(raw); ok {
		profile.resource = res
	}
	profile.subExact, profile.skels = boundedCandidateTexts(capture, rawIndex, maxCandidateProfileNodes, nil)
	return profile
}

func intersectsTwoSets(a, b map[string]struct{}) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for key := range a {
		if _, ok := b[key]; ok {
			return true
		}
	}
	return false
}

func windowTouchableRect(w device.WindowFact) device.Rect {
	r := w.Touchable
	if r.Empty() {
		r = w.Bounds
	}
	return r
}

// rectForegroundClassifier computes exact window-layer foreground membership
// against region.Center() and each candidate's own center.
type rectForegroundClassifier struct {
	known          bool
	windows        []device.WindowFact
	layerByID      map[int]int
	regionCovered  bool
	regionTopLayer int
}

func newRectForegroundClassifier(capture *device.Capture, region device.Rect) rectForegroundClassifier {
	c := rectForegroundClassifier{}
	if capture == nil || !capture.WindowListKnown {
		return c
	}
	c.known = true
	c.windows = capture.Windows
	c.layerByID = make(map[int]int, len(capture.Windows))
	for _, w := range capture.Windows {
		c.layerByID[w.ID] = w.Layer
	}
	if !region.Empty() {
		rx, ry := region.Center()
		for _, w := range capture.Windows {
			if windowTouchableRect(w).Contains(rx, ry) && (!c.regionCovered || w.Layer > c.regionTopLayer) {
				c.regionCovered = true
				c.regionTopLayer = w.Layer
			}
		}
	}
	return c
}

func (c *rectForegroundClassifier) inForeground(raw *device.RawNode, centerX, centerY int) bool {
	if c == nil || !c.known {
		return true
	}
	nodeLayer, layerFound, nodeWinID := 0, false, -1
	if raw != nil && raw.HasWindowID {
		nodeWinID = raw.WindowID
		if layer, ok := c.layerByID[raw.WindowID]; ok {
			nodeLayer, layerFound = layer, true
		}
	}
	if !layerFound {
		const lowestLayer = -int(^uint(0)>>1) - 1
		nodeLayer = lowestLayer
		for _, w := range c.windows {
			if windowTouchableRect(w).Contains(centerX, centerY) && (!layerFound || w.Layer > nodeLayer) {
				nodeLayer = w.Layer
				layerFound = true
				if raw == nil || !raw.HasWindowID {
					nodeWinID = w.ID
				}
			}
		}
	}
	centerClear := true
	for _, w := range c.windows {
		if w.Layer <= nodeLayer || (nodeWinID >= 0 && w.ID == nodeWinID) {
			continue
		}
		if windowTouchableRect(w).Contains(centerX, centerY) {
			centerClear = false
			break
		}
	}
	if c.regionCovered {
		return layerFound && nodeLayer >= c.regionTopLayer && centerClear
	}
	return centerClear
}

func buildRectRejectionCandidates(original, obs *observationState, view *tapPublicView,
	operation *protocol.Operation, exclude *protocol.Node, region device.Rect, originalRef string) []map[string]any {
	groups := collectRectRejectionGroups(original, obs, view, operation, exclude, region, originalRef)
	for group := range groups {
		if view.planningCancelled() {
			return nil
		}
		if candidates := buildActionCandidates(obs, view, operation, groups[group], true); len(candidates) > 0 {
			return candidates
		}
	}
	return nil
}

func collectRectRejectionGroups(original, obs *observationState, view *tapPublicView,
	operation *protocol.Operation, exclude *protocol.Node, region device.Rect, originalRef string) [4][]candidateEntry {
	var groups [4][]candidateEntry
	if obs == nil || view == nil || operation == nil {
		return groups
	}
	type scoredCandidate struct {
		node         *protocol.Node
		relation     string
		readable     bool
		inForeground bool
		isGiant      bool
		oversized    bool
		semScore     int
		area         int64
		overlap      int64
		iouPermille  int64
		sizeMatch    bool
		distance     int64
		order        int
	}
	screen := screenRectFromDisplay(obs.Screen)
	if screen.Empty() {
		return groups
	}
	sameGeo := original != nil && sameScreenGeometry(original.Screen, obs.Screen)
	if !sameGeo {
		region = device.Rect{}
	}
	profile := buildActRejectionOriginalProfile(original, originalRef, region)
	local := !region.Empty()
	regionCenterX, regionCenterY := 0, 0
	if local {
		regionCenterX, regionCenterY = region.Center()
	}
	foreground := newRectForegroundClassifier(obs.Projection.Capture, region)
	var point *pointHitFrame
	if local && operation.Target != nil && !operation.Target.UseRef {
		if topo, ok := ensureTapViewTopology(obs, view); ok {
			point, _ = resolvePointFrame(view, topo, regionCenterX, regionCenterY, operation)
		}
	}
	screenArea := rectArea64(screen)
	action := protocol.Action(operation.Type)
	var scored []scoredCandidate
	for i, node := range view.nodes {
		if i%64 == 0 && view.planningCancelled() {
			return groups
		}
		if node == exclude || point != nil && point.behind(view.info[node].rawIndex) ||
			!directBlockingCandidate(node, action) {
			continue
		}
		bounds, ok := publicNodeClippedRect(node, screen)
		if !ok {
			continue
		}
		info := view.info[node]
		if info == nil || !info.hasSource || obs.Projection.Capture == nil ||
			info.rawIndex < 0 || info.rawIndex >= len(obs.Projection.Capture.Nodes) {
			continue
		}
		raw := &obs.Projection.Capture.Nodes[info.rawIndex]
		area := rectArea64(bounds)
		overlap := rectArea64(bounds.Intersect(region))
		centerX, centerY := bounds.Center()
		relation := candidateRelationCompeting
		if overlap > 0 {
			relation = candidateRelationOverlapping
		}
		sc := scoredCandidate{
			node: node, relation: relation, area: area, overlap: overlap,
			readable: candidateHasReadableIdentity(view, node), isGiant: area*2 >= screenArea,
			inForeground: foreground.inForeground(raw, centerX, centerY), order: tapPublicOrder(view, node),
		}
		if local {
			sc.distance = pointDistSq64(centerX, centerY, regionCenterX, regionCenterY)
		}
		if profile.oldArea > 0 {
			unionArea := area + profile.oldArea - overlap
			if unionArea > 0 {
				sc.iouPermille = overlap * 1000 / unionArea
			}
			sc.sizeMatch = min(area, profile.oldArea)*4 >= max(area, profile.oldArea)
		}
		if profile.valid {
			sc.semScore = rectCandidateSemanticScore(node, raw, info.rawIndex, obs.Projection.Capture, profile, sc.isGiant, view.planningCancelled)
		}
		scored = append(scored, sc)
	}

	var smallTargets []*protocol.Node
	for _, sc := range scored {
		if !sc.isGiant && (sc.overlap > 0 || sc.semScore > 0) {
			smallTargets = append(smallTargets, sc.node)
		}
	}
	smallTargetAncestors := make(map[*protocol.Node]struct{})
	for i, target := range smallTargets {
		if i%64 == 0 && view.planningCancelled() {
			return groups
		}
		visited := map[*protocol.Node]bool{target: true}
		for cur := target; cur != nil; {
			info := view.info[cur]
			if info == nil || info.parent == nil {
				break
			}
			parent := info.parent
			if visited[parent] {
				break
			}
			visited[parent] = true
			smallTargetAncestors[parent] = struct{}{}
			cur = parent
		}
	}
	for i := range scored {
		if i%64 == 0 && view.planningCancelled() {
			return groups
		}
		sc := &scored[i]
		if profile.oldArea > 0 && sc.area >= profile.oldArea*oversizedAncestorAreaRatio {
			_, sc.oversized = smallTargetAncestors[sc.node]
		}
	}

	sort.SliceStable(scored, func(i, j int) bool {
		a, b := scored[i], scored[j]
		if a.inForeground != b.inForeground {
			return a.inForeground
		}
		if a.semScore != b.semScore {
			return a.semScore > b.semScore
		}
		if local {
			if profile.oldArea > 0 && a.iouPermille != b.iouPermille {
				return a.iouPermille > b.iouPermille
			}
			if profile.oldArea == 0 && (a.overlap > 0) != (b.overlap > 0) {
				return a.overlap > 0
			}
		}
		if profile.oldArea > 0 && a.sizeMatch != b.sizeMatch {
			return a.sizeMatch
		}
		if local && a.distance != b.distance {
			return a.distance < b.distance
		}
		if a.readable != b.readable {
			return a.readable
		}
		if a.area != b.area {
			return a.area < b.area
		}
		return a.order < b.order
	})

	for _, sc := range scored {
		entry := candidateEntry{node: sc.node, relation: sc.relation}
		switch {
		case sc.inForeground && !sc.isGiant && !sc.oversized:
			groups[0] = append(groups[0], entry)
		case sc.inForeground && (sc.isGiant || sc.oversized):
			groups[1] = append(groups[1], entry)
		case !sc.inForeground && !sc.isGiant && !sc.oversized:
			groups[2] = append(groups[2], entry)
		default:
			groups[3] = append(groups[3], entry)
		}
	}
	return groups
}

func rectCandidateSemanticScore(node *protocol.Node, candRaw *device.RawNode, rawIndex int,
	fresh *device.Capture, profile actRejectionOriginalProfile, isGiant bool, stopped func() bool) int {
	if !profile.valid || candRaw == nil {
		return 0
	}
	candOwnList := actRebindNonDynamicTexts(actRebindNodeTexts(candRaw, false))
	candOwnSet := stringSet(candOwnList)
	candSub, candSkel := boundedCandidateTexts(fresh, rawIndex, maxCandidateProfileNodes, stopped)
	candRes := ""
	if res, ok := effectiveResourceID(candRaw); ok {
		candRes = res
	} else if node.Resource != nil && !isPlaceholderResourceID(*node.Resource) {
		candRes = *node.Resource
	}
	sameRes := profile.resource != "" && candRes != "" && profile.resource == candRes
	sameRole := profile.role != protocol.Role("") && node.Role == profile.role
	hitOwnExact := intersectsTwoSets(candOwnSet, profile.subExact)
	hitSubExact := intersectsTwoSets(candSub, profile.subExact)
	hitSkel := intersectsTwoSets(candSkel, profile.skels)

	switch {
	case hitOwnExact && (sameRes || sameRole):
		return 5
	case hitOwnExact || (hitSubExact && sameRes):
		return 4
	case hitSubExact:
		return 3
	case (sameRes && sameRole && !isGiant) || (hitSkel && sameRole):
		return 2
	case sameRes || hitSkel:
		return 1
	default:
		return 0
	}
}
