package engine

import (
	"slices"
	"sort"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const scrollOverlayMinPercent = 50

type scrollOverlayNode struct {
	winID, childIndex, subtreeEnd int
	rect                          device.Rect
	underScroll, contentBelow     bool
	hasInteractive                bool
	solid, solidKnown             bool
}

// scrollOverlayContext belongs to one static rejection. The validated view
// already provides public parents, depth and preorder, including Tree.Root.
type scrollOverlayContext struct {
	order       *touchLayers
	projection  *Projection
	view        *tapPublicView
	screen      device.Rect
	multiWindow bool
	nodes       []scrollOverlayNode
	scrims      []*tapPublicInfo
}

func newScrollOverlayContext(obs *observationState, view *tapPublicView) *scrollOverlayContext {
	ctx := &scrollOverlayContext{
		projection: obs.Projection, view: view,
		screen: screenRectFromDisplay(obs.Screen), nodes: make([]scrollOverlayNode, len(view.nodes)),
	}
	windows := scrollOverlayRawWindows(view.capture, view.stopped)
	if topo, ok := ensureTapViewTopology(obs, view); ok {
		ctx.order = newTouchLayers(view.capture, topo, view)
	}
	ctx.multiWindow = windows != nil
	for order, node := range view.nodes {
		if order%64 == 0 && view.planningCancelled() {
			return ctx
		}
		info, entry := view.info[node], &ctx.nodes[order]
		entry.rect, _ = publicNodeClippedRect(node, ctx.screen)
		entry.subtreeEnd = order + 1
		entry.hasInteractive = isTouchInteractive(node) || isScrollContainer(node)
		if info.parent != nil {
			parent := ctx.nodes[view.info[info.parent].order]
			entry.underScroll = parent.underScroll || info.parent.Role == protocol.RoleScroll
			entry.winID = parent.winID
		}
		if ctx.multiWindow {
			raw, mapped := view.sourceIndex(node)
			if node.Context {
				raw, mapped = obs.Projection.ContextSource[node.Ref]
			}
			if mapped && raw >= 0 && raw < len(windows) {
				entry.winID = windows[raw]
			}
		}
		for childIndex, child := range ctx.view.children(node) {
			if childIndex%64 == 0 && view.planningCancelled() {
				return ctx
			}
			ctx.nodes[view.info[child].order].childIndex = childIndex
		}
	}
	for order := len(view.nodes) - 1; order >= 0; order-- {
		if order%64 == 0 && view.planningCancelled() {
			return ctx
		}
		node := view.nodes[order]
		info, entry := view.info[node], &ctx.nodes[order]
		if info.parent != nil {
			parent := &ctx.nodes[view.info[info.parent].order]
			parent.subtreeEnd = max(parent.subtreeEnd, entry.subtreeEnd)
			parent.contentBelow = parent.contentBelow || entry.contentBelow || scrollOverlayHasContent(node)
			parent.hasInteractive = parent.hasInteractive || entry.hasInteractive
		}
		// Reject content-bearing descendants from their cached subtree facts.
		// Any remaining scrim searches visit disjoint public subtrees.
		if !entry.underScroll && !entry.rect.Empty() && !entry.contentBelow && view.isBackdropScrimNode(node) {
			ctx.scrims = append(ctx.scrims, info)
		}
	}
	return ctx
}

// Raw membership survives public projection dropping window wrappers. Window
// IDs are used only for equality: the capture's root order is a HashSet order.
func scrollOverlayRawWindows(capture *device.Capture, stopped func() bool) []int {
	if capture == nil || capture.Root < 0 || capture.Root >= len(capture.Nodes) {
		return nil
	}
	root := &capture.Nodes[capture.Root]
	if !isSyntheticDisplayRoot(root) || len(root.Children) < 2 {
		return nil
	}
	windows := make([]int, len(capture.Nodes))
	stack := make([]int, 0, len(root.Children))
	visited := 0
	for index, window := range root.Children {
		stack = append(stack, window)
		for len(stack) > 0 {
			if visited%64 == 0 && stopped != nil && stopped() {
				return nil
			}
			visited++
			raw := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if raw < 0 || raw >= len(windows) || raw == capture.Root || windows[raw] != 0 {
				continue
			}
			windows[raw] = index + 1
			stack = append(stack, capture.Nodes[raw].Children...)
		}
	}
	return windows
}

func (ctx *scrollOverlayContext) commonAncestorDepth(want, cand *protocol.Node) int {
	left, right := ctx.view.info[want], ctx.view.info[cand]
	for left != nil && right != nil {
		if left == right {
			return left.depth
		}
		switch {
		case left.depth > right.depth:
			left = ctx.view.info[left.parent]
		case right.depth > left.depth:
			right = ctx.view.info[right.parent]
		default:
			left, right = ctx.view.info[left.parent], ctx.view.info[right.parent]
		}
	}
	return -1
}

func (ctx *scrollOverlayContext) contains(ancestor, descendant *tapPublicInfo) bool {
	return descendant != nil && ancestor.order <= descendant.order &&
		descendant.order < ctx.nodes[ancestor.order].subtreeEnd
}

func scrollOverlayHasContent(node *protocol.Node) bool {
	return len(node.Actions) != 0 || len(node.Label) != 0 || (node.Value != nil && *node.Value != "")
}

func (v *tapPublicView) isBackdropScrimNode(node *protocol.Node) bool {
	if !isTouchInteractive(node) || isScrollContainer(node) || len(node.Label) != 0 || node.Value != nil {
		return false
	}
	if len(node.Children) == 0 {
		return true
	}
	return v.walkScrollOverlayContent(node, func(child *protocol.Node) (descend, stop bool) {
		return true, scrollOverlayHasContent(child)
	})
}

func (v *tapPublicView) isSolidOverlayPanel(node *protocol.Node, nodeRect, screen device.Rect) bool {
	if isTouchInteractive(node) || isScrollContainer(node) {
		return true
	}
	if node == nil || nodeRect.Empty() {
		return false
	}
	clip := nodeRect.Intersect(screen)
	var rects []device.Rect
	v.walkScrollOverlayContent(node, func(child *protocol.Node) (descend, stop bool) {
		if isTouchInteractive(child) || isScrollContainer(child) ||
			(len(child.Children) == 0 && !anonymousPlainNode(child)) {
			if clipped, ok := publicNodeClippedRect(child, clip); ok {
				rects = append(rects, clipped)
			}
			return false, false
		}
		return true, false
	})
	return rectUnionArea64(rects) >= scrollOverlayHalfArea(nodeRect)
}

// walkScrollOverlayContent visits each descendant at most once and lets the
// caller prune covered branches or terminate the traversal early.
func (v *tapPublicView) walkScrollOverlayContent(root *protocol.Node, visit func(*protocol.Node) (descend, stop bool)) bool {
	seen := map[*protocol.Node]struct{}{root: {}}
	stack := append([]*protocol.Node(nil), v.children(root)...)
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, visited := seen[node]; node == nil || visited {
			continue
		}
		seen[node] = struct{}{}
		descend, stop := visit(node)
		if stop {
			return false
		}
		if descend {
			stack = append(stack, v.children(node)...)
		}
	}
	return true
}

func scrollOverlayHalfArea(rect device.Rect) int64 {
	area := rectArea64(rect)
	return area/2 + area%2
}

// rectUnionArea64 sweeps x while tracking the covered length between adjacent
// y endpoints. Coverage counts keep overlapping rectangles from double counting.
func rectUnionArea64(rects []device.Rect) int64 {
	return scrollUnionArea(rects, nil)
}

func scrollUnionArea(rects []device.Rect, stopped func() bool) int64 {
	if len(rects) == 0 {
		return 0
	}
	if len(rects) == 1 {
		return rectArea64(rects[0])
	}
	type edge struct {
		x, top, bottom int
		delta          int
	}
	edges := make([]edge, 0, 2*len(rects))
	ys := make([]int, 0, 2*len(rects))
	for i, rect := range rects {
		if i%64 == 0 && stopped != nil && stopped() {
			return 0
		}
		if !rect.Empty() {
			edges = append(edges, edge{rect.Left, rect.Top, rect.Bottom, 1},
				edge{rect.Right, rect.Top, rect.Bottom, -1})
			ys = append(ys, rect.Top, rect.Bottom)
		}
	}
	if len(edges) == 0 {
		return 0
	}
	sort.Ints(ys)
	ys = slices.Compact(ys)
	sort.Slice(edges, func(i, j int) bool { return edges[i].x < edges[j].x })
	type coverage struct {
		count  int
		length int64
	}
	covered := make([]coverage, 4*(len(ys)-1))
	var update func(index, lo, hi, from, to, delta int)
	update = func(index, lo, hi, from, to, delta int) {
		entry := &covered[index]
		mid := lo + (hi-lo)/2
		if from <= lo && hi <= to {
			entry.count += delta
		} else {
			if from < mid {
				update(index*2, lo, mid, from, to, delta)
			}
			if mid < to {
				update(index*2+1, mid, hi, from, to, delta)
			}
		}
		switch {
		case entry.count > 0:
			entry.length = int64(ys[hi]) - int64(ys[lo])
		case hi-lo > 1:
			entry.length = covered[index*2].length + covered[index*2+1].length
		default:
			entry.length = 0
		}
	}
	var area int64
	previousX := edges[0].x
	for i, event := range edges {
		if i%64 == 0 && stopped != nil && stopped() {
			return 0
		}
		area += (int64(event.x) - int64(previousX)) * covered[1].length
		update(1, 0, len(ys)-1, sort.SearchInts(ys, event.top), sort.SearchInts(ys, event.bottom), event.delta)
		previousX = event.x
	}
	return area
}

func (ctx *scrollOverlayContext) admissionMasks(cand *protocol.Node) []device.Rect {
	var rects []device.Rect
	if ctx.collectMasks(nil, cand, &rects, true) {
		return []device.Rect{ctx.screen}
	}
	return rects
}

func (ctx *scrollOverlayContext) collectMasks(want, cand *protocol.Node, out *[]device.Rect, admissionOnly bool) bool {
	candInfo, wantInfo := ctx.view.info[cand], ctx.view.info[want]
	if ctx.view.planningCancelled() {
		return true
	}
	if candInfo == nil {
		return false
	}
	candidate := &ctx.nodes[candInfo.order]
	if ctx.multiWindow && wantInfo != nil && candidate.winID != ctx.nodes[wantInfo.order].winID {
		return true
	}
	if candidate.rect.Empty() {
		return false
	}

	wantDepth := ctx.commonAncestorDepth(want, cand)
	for i, scrim := range ctx.scrims {
		if i%64 == 0 && ctx.view.planningCancelled() {
			return true
		}
		rect := ctx.nodes[scrim.order].rect
		if ctx.contains(scrim, candInfo) || ctx.contains(candInfo, scrim) ||
			ctx.behindCandidate(candInfo, scrim) ||
			!rectOverlapAtLeast(candidate.rect, rect, scrollOverlayMinPercent) {
			continue
		}
		if wantInfo == nil || wantDepth <= ctx.commonAncestorDepth(want, scrim.node) {
			*out = append(*out, candidate.rect.Intersect(rect))
		}
	}

	for branch := candInfo; branch.parent != nil; branch = ctx.view.info[branch.parent] {
		childIndex := ctx.nodes[branch.order].childIndex
		for i, sibling := range ctx.view.children(branch.parent) {
			if i%64 == 0 && ctx.view.planningCancelled() {
				return true
			}
			// Retain the old later-sibling guard when order is unknown.
			// An earlier sibling needs affirmative foreground evidence.
			if i == childIndex || i < childIndex && !ctx.behindCandidate(ctx.view.info[sibling], candInfo) {
				continue
			}
			if ctx.collectScrollOverlay(sibling, wantInfo, candInfo, out, admissionOnly) {
				return true
			}
		}
	}
	return false
}

func isScrollCandidateOverlayOccluded(ctx *scrollOverlayContext, want, cand *protocol.Node, direction, amount string) bool {
	var maskRects []device.Rect
	if ctx.collectMasks(want, cand, &maskRects, false) {
		return true
	}
	if len(maskRects) == 0 {
		return false
	}
	if want != nil && isScrollContainer(cand) && directAxis(ctx.view, cand, direction) {
		if facts := refFacts(ctx.view, cand, true); facts != nil {
			for i, r := range maskRects {
				if i%64 == 0 && ctx.view.planningCancelled() {
					return true
				}
				facts.mask(r, nil)
			}
			if plan, _ := planDirectScroll(ctx.projection, facts, direction, amount); plan != nil {
				return false
			}
		}
	}
	return ctx.masksBlockScroll(cand, ctx.nodes[ctx.view.info[cand].order].rect, maskRects, direction, amount)
}

func (ctx *scrollOverlayContext) behindCandidate(cand, other *tapPublicInfo) bool {
	return cand.hasSource && other.hasSource && ctx.order.above(cand.rawIndex, other.rawIndex)
}

func (ctx *scrollOverlayContext) collectScrollOverlay(node *protocol.Node, want, cand *tapPublicInfo,
	maskRects *[]device.Rect, admissionOnly bool) bool {
	candidate := &ctx.nodes[cand.order]
	info := ctx.view.info[node]
	if info.order%64 == 0 && ctx.view.planningCancelled() {
		return true
	}
	entry := &ctx.nodes[info.order]
	if (ctx.multiWindow && entry.winID != candidate.winID) || entry.rect.Empty() || !entry.hasInteractive {
		return false
	}
	// A background panel cannot hide a foreground candidate. Examine its
	// children independently in case their order cannot be established.
	behind := ctx.behindCandidate(cand, info)
	if !behind && !entry.solidKnown {
		entry.solid = ctx.view.isSolidOverlayPanel(node, entry.rect, ctx.screen)
		entry.solidKnown = true
	}
	if !behind && entry.solid {
		if ctx.contains(info, want) && rectOverlapAtLeast(candidate.rect, entry.rect, scrollOverlayMinPercent) {
			return true
		}
		// Interactive siblings are classified by refFacts. Only a panel
		// whose descendants establish solidity adds a synthetic hard area.
		if admissionOnly && (isTouchInteractive(node) || isScrollContainer(node)) {
			return false
		}
		if clipped := entry.rect.Intersect(candidate.rect); !clipped.Empty() {
			*maskRects = append(*maskRects, clipped)
		}
		return false
	}
	for _, child := range ctx.view.children(node) {
		if ctx.collectScrollOverlay(child, want, cand, maskRects, admissionOnly) {
			return true
		}
	}
	return false
}

// The overlay-only threshold is independent of whether this candidate
// already had a usable plan. The counterfactual probes must share geometry
// and a sampling budget, with non-scroll controls removed on both sides.
func (ctx *scrollOverlayContext) masksBlockScroll(cand *protocol.Node, r device.Rect, masks []device.Rect, dir, amount string) bool {
	v := ctx.view
	f := refFacts(v, cand, true)
	if f != nil {
		r = r.Intersect(f.base)
	}
	geom, ok := newScrollGeometry(r, ctx.screen, v.capture.Display.Density, dir, amount)
	if !ok || geom.starts.Empty() {
		return false
	}
	clips := make([]device.Rect, 0, len(masks))
	baseClips := make([]device.Rect, 0, len(masks))
	for i, m := range masks {
		if i%64 == 0 && v.planningCancelled() {
			return true
		}
		if clip := m.Intersect(geom.starts); !clip.Empty() {
			clips = append(clips, clip)
		}
		if clip := m.Intersect(r); !clip.Empty() {
			baseClips = append(baseClips, clip)
		}
	}
	startsArea := scrollUnionArea(clips, v.planningCancelled)
	baseArea := scrollUnionArea(baseClips, v.planningCancelled)
	if v.planningCancelled() {
		return true
	}
	if startsArea >= rectArea64(geom.starts) && baseArea >= scrollOverlayHalfArea(r) {
		return true
	}
	if f == nil {
		return false
	}
	kept := make([]tapBlockedRect, 0, len(f.masks))
	for i, m := range f.masks {
		if i%64 == 0 && v.planningCancelled() {
			return true
		}
		if m.owner == nil || isScrollContainer(m.owner) {
			kept = append(kept, m)
		}
	}
	f.masks = kept
	f.classify()
	before := prepareScrollScope(ctx.projection, f, dir, amount, false)
	if before == nil {
		return v.planningCancelled()
	}
	afterFacts := *f
	afterFacts.hard = slices.Clone(f.hard)
	for i, m := range masks {
		if i%64 == 0 && v.planningCancelled() {
			return true
		}
		afterFacts.mask(m, nil)
	}
	after := prepareScrollScope(ctx.projection, &afterFacts, dir, amount, false)
	if after == nil {
		return v.planningCancelled()
	}
	// All before edges are a subset of the after edges.
	sample := after.gridEdges() == nil
	return before.search(relaxLevelL3, nil, sample).travel > 0 && after.search(relaxLevelL3, nil, sample).travel == 0
}

func buildFilteredScrollCandidates(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, want *protocol.Node, entries []candidateEntry) []map[string]any {
	return buildStaticCandidates(obs, view, operation, filterScrollCandidateEntries(obs, view, operation, want, entries))
}

func filterScrollCandidateEntries(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, want *protocol.Node, entries []candidateEntry) []candidateEntry {
	if obs == nil || obs.Projection == nil || view == nil || operation == nil || len(entries) == 0 {
		return nil
	}
	ctx := newScrollOverlayContext(obs, view)
	kept := make([]candidateEntry, 0, len(entries))
	for _, entry := range entries {
		if view.planningCancelled() {
			return nil
		}
		if !isScrollCandidateOverlayOccluded(ctx, want, entry.node, operation.Direction, operation.Amount) {
			kept = append(kept, entry)
		}
	}
	if want != nil {
		sort.SliceStable(kept, func(i, j int) bool {
			return ctx.commonAncestorDepth(want, kept[i].node) > ctx.commonAncestorDepth(want, kept[j].node)
		})
	}
	return kept
}
