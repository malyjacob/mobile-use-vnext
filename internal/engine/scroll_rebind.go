package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type scrollRebindDecision struct {
	Attempted    bool
	RecoveredRef string
	Frame        *scrollFrame
}

type scrollRebindRequest struct {
	OriginalRef string
	Obs         *observationState
	Scroll      *scrollPlan
	Fresh       *device.Capture
	FreshView   *tapPublicView
	Preview     *Projection
	Stopped     func() bool
}

func canRebindScrollTarget(originalRef, reason string, scroll *scrollPlan) bool {
	if originalRef == "" || scroll == nil || scroll.container == nil || scroll.relaxLevel > relaxLevelL2 {
		return false
	}
	return reason == targetChangedReasonTargetMissing || reason == targetChangedReasonLineageChanged
}

func (e *Engine) rebindScrollTarget(work *workState, op *operationState, obs *observationState,
	fresh *device.Capture, scroll *scrollPlan, originalRef, _ string) (scrollRebindDecision, *protocol.APIError) {
	if fresh == nil || scroll == nil || scroll.container == nil || obs == nil ||
		obs.Projection == nil || obs.Projection.Capture == nil || obs.Projection.Tree == nil {
		return scrollRebindDecision{}, nil
	}
	originalDisplay := obs.Projection.Capture.Display
	check := func() *protocol.APIError {
		if !e.actRevalidationAuthorized(work, op, obs) || fresh.Display.ID != originalDisplay.ID ||
			fresh.Display.Generation != originalDisplay.Generation {
			return stoppedActRevalidation()
		}
		return foregroundMatches(obs.Foreground, fresh.Foreground)
	}
	if apiErr := check(); apiErr != nil {
		return scrollRebindDecision{}, apiErr
	}
	if apiErr := validateScrollRebindWindows(fresh, scroll); apiErr != nil {
		return scrollRebindDecision{}, apiErr
	}
	if apiErr := check(); apiErr != nil {
		return scrollRebindDecision{}, apiErr
	}
	decision := scrollRebindDecision{Attempted: true}
	projector := work.Projector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return decision, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	preview, err := projector.Preview(fresh)
	if apiErr := check(); apiErr != nil {
		return scrollRebindDecision{}, apiErr
	}
	if err != nil || preview == nil || preview.Tree == nil {
		return decision, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	freshView, viewErr := buildProjectionView(preview, fresh)
	if viewErr != nil {
		return decision, viewErr
	}
	stopped := func() bool { return work.Ctx.Err() != nil || !e.actRevalidationAuthorized(work, op, obs) }
	freshView.stopped = stopped
	if topology, ok := ensureTapViewTopology(nil, freshView); ok {
		freshView.topology, freshView.sourceValidated = topology, true
	} else {
		return decision, tapHierarchyError()
	}
	out, planErr := planScrollRebind(scrollRebindRequest{
		OriginalRef: originalRef, Obs: obs, Scroll: scroll,
		Fresh: fresh, FreshView: freshView, Preview: preview, Stopped: stopped,
	})
	if boundaryErr := check(); boundaryErr != nil {
		return scrollRebindDecision{}, boundaryErr
	}
	return out, planErr
}

func validateScrollRebindWindows(capture *device.Capture, scroll *scrollPlan) *protocol.APIError {
	if capture == nil || scroll == nil {
		return tapHierarchyError()
	}
	if _, apiErr := validateTapRawTopology(capture); apiErr != nil {
		return apiErr
	}
	if capture.WindowListMalformed || capture.WindowListOverflow || len(capture.Windows) > gestureMaxWindowFacts ||
		(scroll.windowKnown && !capture.WindowListKnown) {
		return tapHierarchyError()
	}
	if capture.WindowListKnown {
		seen := make(map[int]bool, len(capture.Windows))
		for _, w := range capture.Windows {
			if w.ID < 0 || seen[w.ID] {
				return tapHierarchyError()
			}
			seen[w.ID] = true
		}
	}
	return nil
}

type scrollRebindCandidate struct {
	node     *protocol.Node
	raw      *device.RawNode
	rawIndex int
	rect     device.Rect
	best     scrollCandidate
}

func planScrollRebind(req scrollRebindRequest) (scrollRebindDecision, *protocol.APIError) {
	decision := scrollRebindDecision{Attempted: true}
	scroll := req.Scroll
	if scroll == nil || scroll.container == nil || req.Fresh == nil || req.FreshView == nil ||
		req.Preview == nil || req.Obs == nil || req.Obs.Projection == nil || req.Obs.Projection.Capture == nil {
		return decision, tapHierarchyError()
	}
	stopped := func() bool {
		return (req.Stopped != nil && req.Stopped()) || req.FreshView.planningCancelled()
	}
	if stopped() {
		return scrollRebindDecision{}, stoppedActRevalidation()
	}
	fresh := req.Fresh
	freshView := req.FreshView
	if apiErr := validateScrollRebindWindows(fresh, scroll); apiErr != nil {
		return decision, apiErr
	}
	original := req.Obs.Projection.Capture
	screen := fresh.Display.Bounds()
	overlayObs := &observationState{Projection: req.Preview, Screen: fresh.Display}
	overlayCtx := newScrollOverlayContext(overlayObs, freshView)
	if stopped() {
		return scrollRebindDecision{}, stoppedActRevalidation()
	}
	// Without a WindowID, multi-root captures have HashSet window order and
	// cannot prove cross-frame same-window identity.
	if !scroll.container.HasWindowID && overlayCtx.multiWindow {
		return decision, nil
	}

	pool := make([]scrollRebindCandidate, 0, 4)
	for i, node := range freshView.nodes {
		if i%64 == 0 && stopped() {
			return scrollRebindDecision{}, stoppedActRevalidation()
		}
		if !isScrollContainer(node) || node.Role != protocol.RoleScroll || node.Context ||
			node.Role == protocol.RoleRoot || !hasAction(node, protocol.ActionSwipe) ||
			(node.Enabled != nil && !*node.Enabled) {
			continue
		}
		info := freshView.info[node]
		if info == nil || !info.hasSource || info.rawIndex < 0 || info.rawIndex >= len(fresh.Nodes) {
			continue
		}
		rawIndex := info.rawIndex
		candRaw := &fresh.Nodes[rawIndex]
		rect, hasRect := publicNodeClippedRect(node, screen)
		if !hasRect || rect.Empty() {
			continue
		}
		axisOK := false
		if scroll.directRef {
			axisOK = directAxis(freshView, node, scroll.direction)
		} else {
			axisOK = scrollContainerAxisCompatible(freshView, node, scroll.direction)
		}
		if !axisOK {
			continue
		}
		if scroll.container.HasWindowID {
			if !candRaw.HasWindowID || candRaw.WindowID != scroll.container.WindowID ||
				!scrollWindowAssociated(fresh, candRaw) {
				continue
			}
		} else if !scrollWindowAssociated(fresh, candRaw) {
			continue
		}
		if isScrollCandidateOverlayOccluded(overlayCtx, nil, node, scroll.direction, scroll.amount) {
			continue
		}
		scope := prepareScrollScopeWithOverlay(req.Preview, refFacts(freshView, node, true), scroll.direction, scroll.amount, true, overlayCtx)
		if scope == nil {
			if stopped() {
				return scrollRebindDecision{}, stoppedActRevalidation()
			}
			continue
		}
		if scope.covered || scope.starts.Empty() || !scope.enclosingOK(scroll) || scope.stopped() {
			continue
		}
		best := scope.search(scroll.relaxLevel, nil, false)
		if best.travel <= 0 || best.travel < scope.minimum || best.level > relaxLevelL2 ||
			best.level > scroll.relaxLevel || !scope.screen.Contains(best.end.X, best.end.Y) {
			continue
		}
		pool = append(pool, scrollRebindCandidate{node: node, raw: candRaw, rawIndex: rawIndex, rect: rect, best: best})
	}

	// Collapse coextensive nested scroll wrappers (e.g. SwipeRefreshLayout around
	// a RecyclerView) to the innermost shell.
	collapsed := make([]scrollRebindCandidate, 0, len(pool))
	for i, candidate := range pool {
		wrapped := false
		for j, other := range pool {
			if j%64 == 0 && stopped() {
				return scrollRebindDecision{}, stoppedActRevalidation()
			}
			if i == j {
				continue
			}
			if isPublicAncestor(freshView, candidate.node, other.node) &&
				isCoextensiveRect(candidate.rect, other.rect) {
				wrapped = true
				break
			}
		}
		if !wrapped {
			collapsed = append(collapsed, candidate)
		}
	}

	// Stage 1: same resource identity or shared non-dynamic exact / N3 skeleton text.
	var oldResource *resourceAnchor
	if res, ok := effectiveResourceID(scroll.container); ok {
		rk := resourceAnchor{
			displayID: scroll.container.DisplayID, pkg: scroll.container.Package,
			resource: res,
		}
		if countScrollResourceAnchor(original, rk) == 1 && countScrollResourceAnchor(fresh, rk) == 1 {
			oldResource = &rk
		}
	}
	oldTexts := scrollRebindIdentityTexts(original, scroll.container, stopped)
	oldExact := stringSet(actRebindNonDynamicTexts(oldTexts))
	oldSkel := make(map[string]struct{})
	for _, text := range actRebindNonDynamicTexts(oldTexts) {
		if sk := numericSkeleton(text); sk != text {
			oldSkel[sk] = struct{}{}
		}
	}
	stage1 := make([]scrollRebindCandidate, 0, 1)
	for _, candidate := range collapsed {
		if stopped() {
			return scrollRebindDecision{}, stoppedActRevalidation()
		}
		matched := false
		if oldResource != nil {
			if candRes, ok := effectiveResourceID(candidate.raw); ok &&
				candRes == oldResource.resource &&
				candidate.raw.Package == oldResource.pkg && candidate.raw.DisplayID == oldResource.displayID {
				matched = true
			}
		}
		if !matched {
			candTexts := actRebindNonDynamicTexts(actRebindIdentityTexts(fresh, candidate.rawIndex, stopped))
			for _, text := range candTexts {
				if _, ok := oldExact[text]; ok {
					matched = true
					break
				}
				if sk := numericSkeleton(text); sk != text {
					if _, ok := oldSkel[sk]; ok {
						matched = true
						break
					}
				}
			}
		}
		if matched {
			stage1 = append(stage1, candidate)
		}
	}
	if len(stage1) == 1 {
		return scrollRebindSuccess(req, decision, stage1[0])
	}
	if len(stage1) >= 2 {
		return decision, tapTargetChangedReason(targetChangedReasonTargetAmbiguous)
	}

	// Stage 2: same viewport geometry replacement.
	oldScreen := original.Display.Bounds()
	oldClipped := scroll.container.Bounds.Intersect(oldScreen)
	stage2 := make([]scrollRebindCandidate, 0, 1)
	for _, candidate := range collapsed {
		if stopped() {
			return scrollRebindDecision{}, stoppedActRevalidation()
		}
		candClipped := candidate.raw.Bounds.Intersect(screen)
		oldArea, candArea := rectArea64(oldClipped), rectArea64(candClipped)
		if oldArea <= 0 || candArea <= 0 || candClipped.Empty() {
			continue
		}
		areaOK := min(oldArea, candArea) >= (max(oldArea, candArea)-1)/4+1
		if areaOK && overlapRatio(oldClipped, candClipped) >= 0.50 {
			stage2 = append(stage2, candidate)
		}
	}
	if len(stage2) == 1 {
		return scrollRebindSuccess(req, decision, stage2[0])
	}
	if len(stage2) >= 2 {
		return decision, tapTargetChangedReason(targetChangedReasonTargetAmbiguous)
	}

	// Stage 3: S3 unique foreground same-window same-axis container fallback.
	if len(collapsed) == 1 {
		return scrollRebindSuccess(req, decision, collapsed[0])
	}
	return decision, nil
}

func scrollRebindSuccess(req scrollRebindRequest, decision scrollRebindDecision,
	winner scrollRebindCandidate) (scrollRebindDecision, *protocol.APIError) {
	scroll := req.Scroll
	vertical, _ := scrollDirectionVertical(scroll.direction)
	selector := scroll.selector
	if selector == "" {
		selector = "ref"
	}
	freshView := req.FreshView
	decision.RecoveredRef = winner.node.Ref
	decision.Frame = &scrollFrame{
		stopped:         func() bool { return freshView.planningCancelled() },
		capture:         req.Fresh,
		projection:      req.Preview,
		container:       winner.raw,
		containerIndex:  winner.rawIndex,
		direction:       scroll.direction,
		amount:          scroll.amount,
		start:           winner.best.start,
		end:             winner.best.end,
		orthogonalCoord: orthogonalCoordinate(winner.best.start, vertical),
		relaxLevel:      winner.best.level,
		selector:        selector,
		mode:            scroll.mode,
	}
	return decision, nil
}

func countScrollResourceAnchor(capture *device.Capture, target resourceAnchor) int {
	if target.resource == "" || isPlaceholderResourceID(target.resource) {
		return 0
	}
	count := 0
	for i := range capture.Nodes {
		node := &capture.Nodes[i]
		if res, ok := effectiveResourceID(node); ok && res == target.resource &&
			node.Package == target.pkg && node.DisplayID == target.displayID {
			count++
		}
	}
	return count
}

func scrollRebindIdentityTexts(original *device.Capture, container *device.RawNode, stopped func() bool) []string {
	if original != nil {
		if idx := indexOf(original, container); idx >= 0 {
			return actRebindIdentityTexts(original, idx, stopped)
		}
	}
	return actRebindNodeTexts(container, false)
}
