package engine

import (
	"context"
	"sort"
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
		sameScreenGeometry(original.Screen, published.Screen) {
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
		candidates = buildRectRejectionCandidates(published, view, operation, matched, region)
		if len(candidates) == 0 && !region.Empty() {
			candidates = buildRectRejectionCandidates(published, view, operation, matched, device.Rect{})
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
	facts := scrollRouteFacts(view, target, plan.directRef, plan.guardRef)
	if facts == nil {
		return nil
	}
	// Diagnostics explain the refused original level, not a new static plan
	// that may silently upgrade and hide the published blockers.
	fixed := plan.revalidateScrollRelaxation(facts)
	failure := scrollMaskFailure(facts.atLevel(plan.relaxLevel))
	if fixed != nil {
		_, failure = planScrollRoute(obs.Projection, fixed, plan.direction, plan.amount,
			plan.selector, plan.mode, plan.directRef, plan.guardRef)
	} else {
		for _, mask := range facts.enclosing {
			if mask.owner != nil {
				failure.blockingRefs = append(failure.blockingRefs, mask.owner.Ref)
			}
		}
	}
	refs := failure.blockingRefs
	for _, node := range failure.blockingScrollNodes {
		refs = append(refs, node.Ref)
	}
	return refs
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
	if operation.Type == "scroll" {
		target = operation.Container
	}
	if target != nil && inScreen(target.X, target.Y, published.Screen) {
		return device.Rect{Left: target.X, Top: target.Y, Right: target.X + 1, Bottom: target.Y + 1}
	}
	return device.Rect{}
}

func buildRectRejectionCandidates(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, exclude *protocol.Node, region device.Rect) []map[string]any {
	entries := collectRectRejectionCandidates(obs, view, operation, exclude, region)
	if operation.Type == "scroll" {
		entries = filterScrollCandidateEntries(obs, view, operation, nil, entries)
	}
	return buildActionCandidates(obs, view, operation, entries, true)
}

func collectRectRejectionCandidates(obs *observationState, view *tapPublicView,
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
	isScroll := operation.Type == "scroll"
	var point *pointHitFrame
	if local && !isScroll && operation.Target != nil && !operation.Target.UseRef {
		if topo, ok := ensureTapViewTopology(obs, view); ok {
			point, _ = resolvePointFrame(view, topo, x, y, operation)
		}
	}
	var scored []scoredCandidate
	for _, node := range view.nodes {
		if node == exclude || point != nil && point.behind(view.info[node].rawIndex) {
			continue
		}
		relation := candidateRelationCompeting
		if isScroll {
			if !isScrollContainer(node) || !directAxis(view, node, operation.Direction) {
				continue
			}
			relation = candidateRelationPageScroll
		} else if !directBlockingCandidate(node, protocol.Action(operation.Type)) {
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
		if isScroll {
			return a.area > b.area
		}
		return a.area < b.area
	})
	entries := make([]candidateEntry, 0, len(scored))
	for _, candidate := range scored {
		entries = append(entries, candidate.entry)
	}
	return entries
}
