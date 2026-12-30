package engine

import (
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type actRebindRequest struct {
	Kind      string
	Reason    string
	TargetRef string
	Obs       *observationState
	OrigView  *tapPublicView
	OrigRaw   *device.RawNode
	OrigPlan  *tapPlan
	Fresh     *device.Capture
	FreshView *tapPublicView
}

type actRebindDecision struct {
	ProofChanged bool // unique qualified replacement, before any point planning
	Attempted    bool
	Strategy     string
	RecoveredRef string
	Target       *protocol.Node
	Raw          *device.RawNode
	Frame        *tapFrame
}

const (
	actRebindText      = "text_rebind"
	actRebindContainer = "container_rebind"
)

const (
	maxTemplateCardDepth         = 6
	templateCardMaxScreenPercent = 50
	templateCardMaxRelXDelta     = 0.25
)

type actRebindContainerKind uint8

const (
	actRebindDirect actRebindContainerKind = iota
	actRebindBubbleChild
	actRebindCoextensive
)

type actRebindPoolItem struct {
	node     *protocol.Node
	raw      *device.RawNode
	rawIndex int
}

// planActRebind uses the caller's second revalidation capture. The caller owns
// foreground and work authorization checks before and after this planning step.
func planActRebind(req actRebindRequest) (actRebindDecision, *protocol.APIError) {
	decision, mode, ok := actRebindAdmission(req)
	if !ok {
		return actRebindDecision{}, nil
	}
	if req.Obs == nil || req.Obs.Projection == nil || req.OrigRaw == nil ||
		req.OrigView == nil || req.Fresh == nil || req.FreshView == nil {
		if decision.Strategy == actRebindText {
			return decision, nil
		}
		return actRebindDecision{}, nil
	}
	original := req.Obs.Projection.Capture
	oldView, oldTopology, ok := actRebindValidatedView(req.OrigView, original)
	if !ok {
		return actRebindEmpty(decision), nil
	}
	oldInput, ok := tapInputFromValidatedView(oldView, oldTopology, oldView.byRef[req.TargetRef])
	if !ok || oldInput.targetRaw != req.OrigRaw {
		return actRebindEmpty(decision), nil
	}
	freshView, freshTopology, ok := actRebindValidatedView(req.FreshView, req.Fresh)
	if !ok {
		return actRebindEmpty(decision), nil
	}

	if decision.Strategy == actRebindText {
		target, reason := actRebindTextTarget(oldInput, freshView, freshTopology)
		if reason != "" {
			return decision, tapTargetChangedReason(reason)
		}
		if target == nil {
			return decision, nil
		}
		return proveActRebindDirect(req, decision, target, freshView, freshTopology)
	}

	l := newActRebindLadder(req, mode, oldView, oldTopology, oldInput, freshView, freshTopology)
	if !l.hasAttemptableAnchor() {
		return actRebindDecision{}, nil
	}
	decision.Attempted = true
	target, ambiguous := l.run()
	if ambiguous {
		return decision, tapTargetChangedReason(targetChangedReasonTargetAmbiguous)
	}
	if target == nil {
		return decision, nil
	}
	switch mode {
	case actRebindBubbleChild:
		return proveBubbleRebind(req, decision, target, oldInput, freshView, freshTopology)
	case actRebindCoextensive:
		return proveCoextensiveRebind(req, decision, target, freshView, freshTopology)
	default:
		return proveActRebindDirect(req, decision, target, freshView, freshTopology)
	}
}

func actRebindAdmission(req actRebindRequest) (actRebindDecision, actRebindContainerKind, bool) {
	if req.TargetRef == "" || req.OrigPlan == nil || req.OrigPlan.relaxLevel > relaxLevelL2 {
		return actRebindDecision{}, 0, false
	}
	missingOrLineage := req.Reason == targetChangedReasonTargetMissing ||
		req.Reason == targetChangedReasonLineageChanged
	switch req.Kind {
	case "text":
		if !missingOrLineage || req.OrigPlan.delegateRaw != nil ||
			req.OrigPlan.bubbleAncestorRaw != nil || req.OrigPlan.colocatedRaw != nil {
			return actRebindDecision{}, 0, false
		}
		return actRebindDecision{Strategy: actRebindText, Attempted: true}, actRebindDirect, true
	case "tap", "long_press":
		if req.OrigPlan.colocatedRaw != nil {
			return actRebindDecision{}, 0, false
		}
		switch {
		case req.OrigPlan.bubbleAncestorRaw != nil:
			if !missingOrLineage && req.Reason != targetChangedReasonChildChanged {
				return actRebindDecision{}, 0, false
			}
			return actRebindDecision{Strategy: actRebindContainer}, actRebindBubbleChild, true
		case req.OrigPlan.delegateRaw != nil:
			if !missingOrLineage {
				return actRebindDecision{}, 0, false
			}
			return actRebindDecision{Strategy: actRebindContainer}, actRebindCoextensive, true
		default:
			if !missingOrLineage {
				return actRebindDecision{}, 0, false
			}
			return actRebindDecision{Strategy: actRebindContainer}, actRebindDirect, true
		}
	default:
		return actRebindDecision{}, 0, false
	}
}

func actRebindEmpty(decision actRebindDecision) actRebindDecision {
	if decision.Strategy == actRebindText {
		return decision
	}
	return actRebindDecision{}
}

// The existing validator fills source indexes in place. Build a local view
// when needed so the caller's views and both captures remain untouched.
func actRebindValidatedView(view *tapPublicView, capture *device.Capture) (*tapPublicView, *tapRawTopology, bool) {
	if capture == nil || view.capture != capture {
		return nil, nil, false
	}
	if !view.sourceValidated || view.topology == nil || view.topology.capture != capture {
		local, apiErr := buildDecorationView(view.tree, capture, view.source, view.decorations)
		if apiErr != nil {
			return nil, nil, false
		}
		local.stopped = view.stopped
		view = local
	}
	topology, ok := ensureTapViewTopology(nil, view)
	return view, topology, ok
}

func withActRebindTier4Accept(scope *tapScope, view *tapPublicView) {
	if scope == nil {
		return
	}
	previous := scope.accept
	scope.accept = func(x, y int) bool {
		if previous != nil && !previous(x, y) {
			return false
		}
		return scope.tier4Proven(view, x, y)
	}
}

func proveActRebindDirect(req actRebindRequest, decision actRebindDecision,
	target *protocol.Node, freshView *tapPublicView, freshTopology *tapRawTopology) (actRebindDecision, *protocol.APIError) {
	blocked := func() (actRebindDecision, *protocol.APIError) {
		return decision, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	input, ok := tapInputFromValidatedView(freshView, freshTopology, target)
	if !ok {
		return blocked()
	}
	// Never use the grade to narrow a candidate set or resolve ambiguity.
	if req.Kind == "tap" && req.OrigRaw.TapProof() != input.targetRaw.TapProof() {
		decision.ProofChanged = true
		return decision, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	scope, apiErr := collectTapScope(input)
	if apiErr != nil || !scope.bindTouch(freshView, req.OrigPlan.directRef) || scope.revalidateRelaxation(req.OrigPlan, 4) == nil {
		return blocked()
	}
	withActRebindTier4Accept(scope, freshView)
	// chooseTapPlan only selects within this direct scope. Its timing field is
	// unused here. The whole-tree proof is required for every rebind.
	plan, apiErr := chooseTapPlan(scope, input, target, protocol.Action(req.Kind), time.Time{})
	if apiErr != nil || !scope.tier4Proven(freshView, plan.x, plan.y) {
		return blocked()
	}
	decision.RecoveredRef, decision.Target, decision.Raw = target.Ref, target, input.targetRaw
	decision.Frame = &tapFrame{
		capture: req.Fresh, raw: input.targetRaw, x: plan.x, y: plan.y,
		carrier: plan.carrierRaw, tier: 4, strategy: plan.strategy,
	}
	return decision, nil
}

// ---------------------------------------------------------------- text rebind

func actRebindTextTarget(old *tapInput, view *tapPublicView, topology *tapRawTopology) (*protocol.Node, string) {
	original, fresh := old.capture, topology.capture
	want := old.targetRaw
	oldParent, freshParent := actRebindParentAnchor(old.view, view, want)
	if freshParent >= 0 {
		candidate, ambiguous := actRebindUniqueTextDescendant(view, freshParent)
		if ambiguous {
			return nil, targetChangedReasonTargetAmbiguous
		}
		if candidate == nil {
			return nil, ""
		}
		bounds := fresh.Nodes[view.info[candidate].rawIndex].Bounds
		if !actRebindHorizontalOverlap(bounds, fresh.Nodes[freshParent].Bounds) ||
			!actRebindHorizontalOverlap(bounds, original.Nodes[oldParent].Bounds) {
			return nil, ""
		}
		return candidate, ""
	}

	if !want.HasPassword || want.Password {
		return nil, ""
	}
	labels := actRebindNonDynamicTexts(actRebindTextLabels(original, want))
	labelKeys := stringSet(labels)
	oldC := newActRebindCensus(original, nil)
	freshC := newActRebindCensus(fresh, view.planningCancelled)
	oldSubExact := oldC.subtreeCounts(old.targetIndex, false)
	oldTotalExact := oldC.totalExactCounts()
	exactAnchors := make(map[string]struct{})
	for k := range oldSubExact {
		if _, isLabel := labelKeys[k]; isLabel && oldSubExact[k] > 0 && oldSubExact[k] == oldTotalExact[k] {
			exactAnchors[k] = struct{}{}
		}
	}
	type textCand struct {
		node     *protocol.Node
		rawIndex int
	}
	var pool []textCand
	for _, node := range view.nodes {
		if !isValidTextPublicTarget(node) {
			continue
		}
		rawIndex := view.info[node].rawIndex
		raw := &fresh.Nodes[rawIndex]
		if !freshTextTargetSafe(raw) || !actRebindGeometry(want.Bounds, raw.Bounds) {
			continue
		}
		pool = append(pool, textCand{node: node, rawIndex: rawIndex})
	}
	matchStage := func(skel bool, anchors map[string]struct{}, total map[string]int) []*protocol.Node {
		var out []*protocol.Node
		for _, item := range pool {
			if actRebindHasUniqueAnchorKey(freshC.subtreeCounts(item.rawIndex, skel), anchors, total) {
				out = append(out, item.node)
			}
		}
		return out
	}
	if cands := matchStage(false, exactAnchors, freshC.totalExactCounts()); len(cands) >= 2 {
		return nil, targetChangedReasonTargetAmbiguous
	} else if len(cands) == 1 {
		return cands[0], ""
	}
	if actRebindRepeatedExact(oldC, freshC, oldSubExact, labels) {
		return nil, ""
	}
	oldSubSkel := oldC.subtreeCounts(old.targetIndex, true)
	oldTotalSkel := oldC.totalSkelCounts()
	skelAnchors := make(map[string]struct{})
	for _, text := range labels {
		sk := numericSkeleton(text)
		if sk == text {
			continue
		}
		if _, seen := skelAnchors[sk]; seen {
			continue
		}
		if oldSubSkel[sk] > 0 && oldSubSkel[sk] == oldTotalSkel[sk] {
			skelAnchors[sk] = struct{}{}
		}
	}
	if cands := matchStage(true, skelAnchors, freshC.totalSkelCounts()); len(cands) >= 2 {
		return nil, targetChangedReasonTargetAmbiguous
	} else if len(cands) == 1 {
		return cands[0], ""
	}
	return nil, ""
}

func actRebindParentAnchor(oldView, freshView *tapPublicView, want *device.RawNode) (int, int) {
	original, fresh := oldView.capture, freshView.capture
	index := want.Parent
	for range maxParentAnchorDepth {
		if isRawWindowRoot(original, index) {
			break
		}
		anchor := &original.Nodes[index]
		if textParentAnchorBoundary(anchor) {
			break
		}
		if anchor.Visible && anchor.Package == want.Package && anchor.DisplayID == want.DisplayID {
			if _, hasRes := effectiveResourceID(anchor); hasRes && actRebindUniqueParent(original, anchor) == index {
				if match := actRebindUniqueParent(fresh, anchor); match >= 0 &&
					actRebindPublicParentMatches(oldView, index, freshView, match) &&
					actRebindOnlyOriginalEditor(oldView, index, want) {
					return index, match
				}
			}
		}
		index = anchor.Parent
	}
	return -1, -1
}

// Count original editor identities before capability checks. An old sibling
// can become writable in the fresh frame after the requested editor disappears.
func actRebindOnlyOriginalEditor(view *tapPublicView, parent int, want *device.RawNode) bool {
	found := false
	for index := range view.capture.Nodes {
		if !view.topology.isAncestor(parent, index) {
			continue
		}
		raw := &view.capture.Nodes[index]
		public := view.byRaw[index]
		publicInput := public != nil && !public.Context && public.Role == protocol.RoleInput &&
			public.Bounds != nil && public.Bounds.Width() > 0 && public.Bounds.Height() > 0
		if !raw.Editable && !publicInput {
			continue
		}
		if raw != want {
			return false
		}
		found = true
	}
	return found
}

// The boolean distinguishes multiple eligible fields from an empty subtree.
func actRebindUniqueTextDescendant(view *tapPublicView, parent int) (*protocol.Node, bool) {
	var candidate *protocol.Node
	for _, node := range view.nodes {
		if !isValidTextPublicTarget(node) {
			continue
		}
		index := view.info[node].rawIndex
		if !view.topology.isAncestor(parent, index) || !freshTextTargetSafe(&view.capture.Nodes[index]) {
			continue
		}
		if candidate != nil {
			return nil, true
		}
		candidate = node
	}
	return candidate, false
}

func actRebindPublicParentMatches(oldView *tapPublicView, oldIndex int, freshView *tapPublicView, freshIndex int) bool {
	old, fresh := oldView.byRaw[oldIndex], freshView.byRaw[freshIndex]
	if !actRebindSamePublicParent(old, fresh) {
		return false
	}
	for _, view := range []*tapPublicView{oldView, freshView} {
		count := 0
		for _, node := range view.nodes {
			if actRebindSamePublicParent(old, node) {
				count++
			}
		}
		if count != 1 {
			return false
		}
	}
	return true
}

func actRebindSamePublicParent(a, b *protocol.Node) bool {
	if a == nil || b == nil || a.Context || b.Context || a.Role == protocol.RoleRoot || a.Role != b.Role {
		return false
	}
	var left, right string
	if a.Resource != nil {
		left = *a.Resource
	}
	if b.Resource != nil {
		right = *b.Resource
	}
	return left == right
}

func actRebindUniqueParent(capture *device.Capture, anchor *device.RawNode) int {
	anchorRes, ok := effectiveResourceID(anchor)
	if !ok {
		return -1
	}
	match := -1
	for index := range capture.Nodes {
		node := &capture.Nodes[index]
		nodeRes, nok := effectiveResourceID(node)
		if node.Package != anchor.Package || node.ClassName != anchor.ClassName || !nok || nodeRes != anchorRes {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = index
	}
	if isRawWindowRoot(capture, match) {
		return -1
	}
	node := &capture.Nodes[match]
	if !node.Visible || node.DisplayID != anchor.DisplayID || textParentAnchorBoundary(node) {
		return -1
	}
	return match
}

// ---------------------------------------------------------------- text identity & census

// actRebindNodeTexts extracts visible unprotected non-blank Text (when allowed)
// and Description. Non-editable nodes with identical Text and Description emit
// one entry; editable Text is a draft value and is never deduplicated against
// Description.
func actRebindNodeTexts(node *device.RawNode, includeEditorValues bool) []string {
	if node == nil || !node.Visible || node.Password {
		return nil
	}
	var texts []string
	if (includeEditorValues || !node.Editable) && node.TextSet && strings.TrimSpace(node.Text) != "" {
		texts = append(texts, node.Text)
	}
	if node.DescSet && strings.TrimSpace(node.Description) != "" {
		texts = append(texts, node.Description)
	}
	if !node.Editable && len(texts) == 2 && texts[0] == texts[1] {
		return texts[:1]
	}
	return texts
}

func actRebindTextLabels(capture *device.Capture, node *device.RawNode) []string {
	// Editable Text is the field value. Only its description and passive
	// placeholder children can identify the control for A2.
	texts := actRebindNodeTexts(node, false)
	for _, index := range node.Children {
		if index < 0 || index >= len(capture.Nodes) {
			continue
		}
		child := &capture.Nodes[index]
		if len(child.Children) == 0 && !child.Editable && !child.EffectiveTap() &&
			!child.LongClickable && !child.Scrollable && child.Visible &&
			!child.Bounds.Intersect(node.Bounds).Empty() {
			texts = append(texts, actRebindNodeTexts(child, false)...)
		}
	}
	return texts
}

func actRebindIdentityTexts(capture *device.Capture, index int, stopped func() bool) []string {
	return actRebindSubtreeReadable(capture, index, false, stopped)
}

func actRebindSubtreeReadable(capture *device.Capture, index int, includeEditorValues bool, stopped func() bool) []string {
	if capture == nil || index < 0 || index >= len(capture.Nodes) {
		return nil
	}
	var texts []string
	stack := []int{index}
	visited := 0
	for len(stack) > 0 {
		visited++
		if visited%64 == 0 && stopped != nil && stopped() {
			return nil
		}
		index := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if index < 0 || index >= len(capture.Nodes) {
			continue
		}
		node := &capture.Nodes[index]
		texts = append(texts, actRebindNodeTexts(node, includeEditorValues)...)
		stack = append(stack, node.Children...)
	}
	return texts
}

func actRebindNonDynamicTexts(texts []string) []string {
	var out []string
	for _, text := range texts {
		if text != "" && !isDynamicNumericToken(text) {
			out = append(out, text)
		}
	}
	return out
}

func actRebindTextKey(text string, skel bool) (string, bool) {
	if text == "" || isDynamicNumericToken(text) {
		return "", false
	}
	if skel {
		return numericSkeleton(text), true
	}
	return text, true
}

func sharesReadableOrSkeleton(left, right []string) bool {
	if sharesReadableText(left, right) {
		return true
	}
	rightSkel := make(map[string]struct{}, len(right))
	for _, text := range right {
		if key, ok := actRebindTextKey(text, true); ok {
			rightSkel[key] = struct{}{}
		}
	}
	for _, text := range left {
		if key, ok := actRebindTextKey(text, true); ok {
			if _, found := rightSkel[key]; found {
				return true
			}
		}
	}
	return false
}

func stringSet(values []string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value != "" {
			out[value] = struct{}{}
		}
	}
	return out
}

func countKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	return out
}

func mapKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	return out
}

type actRebindCensus struct {
	capture    *device.Capture
	stopped    func() bool
	totalExact map[string]int
	totalSkel  map[string]int
	subExact   map[int]map[string]int
	subSkel    map[int]map[string]int
	topExact   map[string]int
	resCounts  map[resourceAnchor]int
}

func newActRebindCensus(capture *device.Capture, stopped func() bool) *actRebindCensus {
	return &actRebindCensus{
		capture: capture, stopped: stopped,
		subExact: make(map[int]map[string]int),
		subSkel:  make(map[int]map[string]int),
	}
}

func (c *actRebindCensus) isStopped() bool {
	return c.stopped != nil && c.stopped()
}

func (c *actRebindCensus) totalExactCounts() map[string]int {
	if c.totalExact == nil {
		c.totalExact = c.computeTotal(false)
	}
	return c.totalExact
}

func (c *actRebindCensus) totalSkelCounts() map[string]int {
	if c.totalSkel == nil {
		c.totalSkel = c.computeTotal(true)
	}
	return c.totalSkel
}

func (c *actRebindCensus) computeTotal(skel bool) map[string]int {
	counts := make(map[string]int)
	for i := range c.capture.Nodes {
		if i%64 == 0 && c.isStopped() {
			return counts
		}
		for _, text := range actRebindNodeTexts(&c.capture.Nodes[i], true) {
			if key, ok := actRebindTextKey(text, skel); ok {
				counts[key]++
			}
		}
	}
	return counts
}

func (c *actRebindCensus) subtreeCounts(rootIdx int, skel bool) map[string]int {
	cache := c.subExact
	if skel {
		cache = c.subSkel
	}
	if cached, ok := cache[rootIdx]; ok {
		return cached
	}
	counts := make(map[string]int)
	if rootIdx >= 0 && rootIdx < len(c.capture.Nodes) {
		stack := []int{rootIdx}
		visited := 0
		for len(stack) > 0 {
			visited++
			if visited%64 == 0 && c.isStopped() {
				break
			}
			index := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if index < 0 || index >= len(c.capture.Nodes) {
				continue
			}
			node := &c.capture.Nodes[index]
			for _, text := range actRebindNodeTexts(node, false) {
				if key, ok := actRebindTextKey(text, skel); ok {
					counts[key]++
				}
			}
			stack = append(stack, node.Children...)
		}
	}
	cache[rootIdx] = counts
	return counts
}

// topIdentityNode returns the shallowest raw node emitting exact key k through
// identity texts (excluding editable draft values), or -1 when absent.
func (c *actRebindCensus) topIdentityNode(k string) int {
	if c.topExact == nil {
		c.topExact = make(map[string]int)
		for i := range c.capture.Nodes {
			if i%64 == 0 && c.isStopped() {
				break
			}
			node := &c.capture.Nodes[i]
			seen := map[string]struct{}{}
			for _, text := range actRebindNodeTexts(node, false) {
				key, ok := actRebindTextKey(text, false)
				if !ok {
					continue
				}
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				if prev, exists := c.topExact[key]; !exists || node.Depth < c.capture.Nodes[prev].Depth {
					c.topExact[key] = i
				}
			}
		}
	}
	if idx, ok := c.topExact[k]; ok {
		return idx
	}
	return -1
}

func (c *actRebindCensus) resourceCounts() map[resourceAnchor]int {
	if c.resCounts == nil {
		c.resCounts = make(map[resourceAnchor]int)
		for i := range c.capture.Nodes {
			if i%64 == 0 && c.isStopped() {
				break
			}
			node := &c.capture.Nodes[i]
			res, ok := effectiveResourceID(node)
			if !ok {
				continue
			}
			c.resCounts[resourceAnchor{displayID: node.DisplayID, pkg: node.Package, resource: res}]++
		}
	}
	return c.resCounts
}

func actRebindHasUniqueAnchorKey(subCounts map[string]int, anchors map[string]struct{}, total map[string]int) bool {
	if len(anchors) == 0 {
		return false
	}
	for k := range anchors {
		if c := subCounts[k]; c > 0 && c == total[k] {
			return true
		}
	}
	return false
}

func actRebindRepeatedExact(oldC, freshC *actRebindCensus, oldSubExact map[string]int, keys []string) bool {
	oldTotal := oldC.totalExactCounts()
	newTotal := freshC.totalExactCounts()
	for _, k := range keys {
		oldSub := oldSubExact[k]
		if oldSub <= 0 {
			continue
		}
		top := freshC.topIdentityNode(k)
		if top < 0 {
			// Only editable draft values (or nothing) carry k in fresh: not a
			// repeated visible control identity.
			continue
		}
		if oldSub < oldTotal[k] {
			return true
		}
		if freshC.subtreeCounts(top, false)[k] < newTotal[k] {
			return true
		}
	}
	return false
}

func actRebindSubtreeHasReadable(capture *device.Capture, rootIdx int, stopped func() bool) bool {
	if capture == nil || rootIdx < 0 || rootIdx >= len(capture.Nodes) {
		return false
	}
	stack := []int{rootIdx}
	visited := 0
	for len(stack) > 0 {
		visited++
		if visited%64 == 0 && stopped != nil && stopped() {
			return false
		}
		index := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if index < 0 || index >= len(capture.Nodes) {
			continue
		}
		node := &capture.Nodes[index]
		if len(actRebindNodeTexts(node, true)) > 0 {
			return true
		}
		stack = append(stack, node.Children...)
	}
	return false
}

// Horizontal coverage is relative to the smaller span, so a field may sit
// inside a wider parent and vertical keyboard movement does not affect it.
func actRebindHorizontalOverlap(a, b device.Rect) bool {
	width := min(a.Width(), b.Width())
	overlap := min(a.Right, b.Right) - max(a.Left, b.Left)
	return width > 0 && overlap >= width-width/2
}

func actRebindGeometry(original, fresh device.Rect) bool {
	oldArea, freshArea := rectArea64(original), rectArea64(fresh)
	return oldArea > 0 && freshArea > 0 &&
		min(oldArea, freshArea) >= (max(oldArea, freshArea)-1)/4+1 &&
		actRebindHorizontalOverlap(original, fresh)
}

func actRebindNonFullScreen(rawBounds, pubBounds, screen device.Rect) bool {
	return rawBounds.Intersect(screen) != screen && pubBounds.Intersect(screen) != screen
}

// ---------------------------------------------------------------- container ladder

type actRebindLadder struct {
	req                  actRebindRequest
	mode                 actRebindContainerKind
	action               protocol.Action
	oldView              *tapPublicView
	oldTopology          *tapRawTopology
	oldInput             *tapInput
	freshView            *tapPublicView
	freshTopology        *tapRawTopology
	original, fresh      *device.Capture
	screen               device.Rect
	oldC, freshC         *actRebindCensus
	oldSubExact          map[string]int
	exactAnchors         map[string]struct{}
	skelAnchors          map[string]struct{}
	oldOwn               []string
	oldHasRes            bool
	oldRes               resourceAnchor
	pool                 []actRebindPoolItem
	oldIdentityNonDyn    []string
	templateCardComputed bool
	templateCard         *templateCardScope
}

func newActRebindLadder(req actRebindRequest, mode actRebindContainerKind,
	oldView *tapPublicView, oldTopology *tapRawTopology, oldInput *tapInput,
	freshView *tapPublicView, freshTopology *tapRawTopology) *actRebindLadder {
	l := &actRebindLadder{
		req: req, mode: mode, action: protocol.Action(req.Kind),
		oldView: oldView, oldTopology: oldTopology, oldInput: oldInput,
		freshView: freshView, freshTopology: freshTopology,
		original: oldView.capture, fresh: freshView.capture,
		screen: freshView.capture.Display.Bounds(),
	}
	l.oldC = newActRebindCensus(l.original, freshView.planningCancelled)
	l.freshC = newActRebindCensus(l.fresh, freshView.planningCancelled)
	l.oldSubExact = l.oldC.subtreeCounts(oldInput.targetIndex, false)
	l.exactAnchors = make(map[string]struct{})
	oldTotalExact := l.oldC.totalExactCounts()
	for k, count := range l.oldSubExact {
		if count > 0 && count == oldTotalExact[k] {
			l.exactAnchors[k] = struct{}{}
		}
	}
	l.skelAnchors = make(map[string]struct{})
	oldSubSkel := l.oldC.subtreeCounts(oldInput.targetIndex, true)
	oldTotalSkel := l.oldC.totalSkelCounts()
	for _, text := range countKeys(l.oldSubExact) {
		sk := numericSkeleton(text)
		if sk == text {
			continue
		}
		if oldSubSkel[sk] > 0 && oldSubSkel[sk] == oldTotalSkel[sk] {
			l.skelAnchors[sk] = struct{}{}
		}
	}
	oldRes, hasRes := effectiveResourceID(oldInput.targetRaw)
	l.oldHasRes = hasRes && oldInput.targetRaw.Package != ""
	if l.oldHasRes {
		l.oldRes = resourceAnchor{
			displayID: oldInput.targetRaw.DisplayID,
			pkg:       oldInput.targetRaw.Package,
			resource:  oldRes,
		}
	}
	l.oldOwn = actRebindNonDynamicTexts(actRebindNodeTexts(oldInput.targetRaw, false))
	l.oldIdentityNonDyn = countKeys(l.oldSubExact)
	l.pool = l.buildPool()
	return l
}

func (l *actRebindLadder) hasAttemptableAnchor() bool {
	// T1's templateControlMatches requires either non-dynamic identity text or a
	// non-empty ResourceID, so a target without both can never rebind via T1 either.
	return len(l.oldIdentityNonDyn) > 0 || l.oldHasRes
}

func (l *actRebindLadder) buildPool() []actRebindPoolItem {
	var pool []actRebindPoolItem
	oldDelegateRaw := l.req.OrigPlan.delegateRaw
	var oldUnionOwn []string
	if l.mode == actRebindCoextensive {
		oldUnionOwn = l.oldOwn
		if oldDelegateRaw != nil {
			oldUnionOwn = append(append([]string{}, l.oldOwn...), actRebindNodeTexts(oldDelegateRaw, false)...)
			oldUnionOwn = actRebindNonDynamicTexts(oldUnionOwn)
		}
	}
	for i, node := range l.freshView.nodes {
		if i%64 == 0 && l.freshView.planningCancelled() {
			return pool
		}
		if node == nil || node.Context || node.Role == protocol.RoleRoot {
			continue
		}
		info := l.freshView.info[node]
		if info == nil || !info.hasSource || info.rawIndex < 0 || info.rawIndex >= len(l.fresh.Nodes) {
			continue
		}
		rawIndex := info.rawIndex
		raw := &l.fresh.Nodes[rawIndex]
		if !raw.Visible || !actRebindNonFullScreen(raw.Bounds, rectFromBounds(node.Bounds), l.screen) {
			continue
		}
		switch l.mode {
		case actRebindDirect:
			if !l.req.OrigPlan.acceptsTarget(node, l.action) ||
				!actRebindGeometry(l.oldInput.targetRaw.Bounds, raw.Bounds) {
				continue
			}
			candOwn := actRebindNonDynamicTexts(actRebindNodeTexts(raw, false))
			if len(l.oldOwn) > 0 && len(candOwn) > 0 && !sharesReadableOrSkeleton(l.oldOwn, candOwn) {
				continue
			}
			pool = append(pool, actRebindPoolItem{node: node, raw: raw, rawIndex: rawIndex})
		case actRebindBubbleChild:
			if isTouchInteractive(node) || node.Role != l.oldInput.target.Role ||
				!actRebindGeometry(l.oldInput.targetRaw.Bounds, raw.Bounds) {
				continue
			}
			candOwn := actRebindNonDynamicTexts(actRebindNodeTexts(raw, false))
			if len(l.oldOwn) > 0 && len(candOwn) > 0 && !sharesReadableOrSkeleton(l.oldOwn, candOwn) {
				continue
			}
			pool = append(pool, actRebindPoolItem{node: node, raw: raw, rawIndex: rawIndex})
		case actRebindCoextensive:
			if !actRebindGeometry(l.oldInput.targetRaw.Bounds, raw.Bounds) {
				continue
			}
			branchOK := l.req.OrigPlan.acceptsTarget(node, l.action)
			var delegate *protocol.Node
			if !branchOK && !l.req.OrigPlan.actionAssumed && !explicitlyDisabledPublic(node) && isTouchInteractive(node) {
				if parentScope := l.coextParentScopeFor(node, rawIndex); parentScope != nil {
					delegate = findUniqueCoextensiveBlocker(parentScope, l.freshView, node, l.screen, l.action, false)
					branchOK = delegate != nil
				}
			}
			if !branchOK {
				continue
			}
			candOwn := actRebindNonDynamicTexts(actRebindNodeTexts(raw, false))
			if delegate != nil {
				candOwn = append(append([]string{}, candOwn...), actRebindNodeTexts(&l.fresh.Nodes[l.freshView.info[delegate].rawIndex], false)...)
				candOwn = actRebindNonDynamicTexts(candOwn)
			}
			if len(oldUnionOwn) > 0 && len(candOwn) > 0 && !sharesReadableOrSkeleton(oldUnionOwn, candOwn) {
				continue
			}
			pool = append(pool, actRebindPoolItem{node: node, raw: raw, rawIndex: rawIndex})
		}
	}
	return pool
}

func (l *actRebindLadder) coextParentScopeFor(node *protocol.Node, rawIndex int) *tapScope {
	input, ok := tapInputFromValidatedView(l.freshView, l.freshTopology, node)
	if !ok || input.targetRaw != &l.fresh.Nodes[rawIndex] {
		return nil
	}
	scope, apiErr := collectTapScope(input)
	if apiErr != nil {
		return nil
	}
	return scope
}

func (l *actRebindLadder) reduceCoext(matches []actRebindPoolItem) []actRebindPoolItem {
	if l.mode != actRebindCoextensive || len(matches) <= 1 {
		return matches
	}
	out := make([]actRebindPoolItem, 0, len(matches))
	for i, item := range matches {
		wrapped := false
		for j, other := range matches {
			if j%64 == 0 && l.freshView.planningCancelled() {
				return nil
			}
			if i == j {
				continue
			}
			if isPublicAncestor(l.freshView, item.node, other.node) &&
				isCoextensiveRect(rectFromBounds(item.node.Bounds), rectFromBounds(other.node.Bounds)) {
				wrapped = true
				break
			}
		}
		if !wrapped {
			out = append(out, item)
		}
	}
	return out
}

func (l *actRebindLadder) pickStage(matches []actRebindPoolItem) (node *protocol.Node, ambiguous bool, handled bool) {
	matches = l.reduceCoext(matches)
	if len(matches) >= 2 {
		return nil, true, true
	}
	if len(matches) == 1 {
		return matches[0].node, false, true
	}
	return nil, false, false
}

func (l *actRebindLadder) run() (*protocol.Node, bool) {
	freshTotalExact := l.freshC.totalExactCounts()
	stage1 := make([]actRebindPoolItem, 0, len(l.pool))
	for i, item := range l.pool {
		if i%64 == 0 && l.freshView.planningCancelled() {
			return nil, false
		}
		if len(l.exactAnchors) > 0 &&
			actRebindHasUniqueAnchorKey(l.freshC.subtreeCounts(item.rawIndex, false), l.exactAnchors, freshTotalExact) {
			stage1 = append(stage1, item)
		}
	}
	if node, amb, ok := l.pickStage(stage1); ok {
		return node, amb
	}

	if l.oldHasRes {
		resMatches := make([]actRebindPoolItem, 0, 1)
		resCountsOld, resCountsNew := l.oldC.resourceCounts(), l.freshC.resourceCounts()
		if resCountsOld[l.oldRes] == 1 && resCountsNew[l.oldRes] == 1 {
			for i, item := range l.pool {
				if i%64 == 0 && l.freshView.planningCancelled() {
					return nil, false
				}
				if res, ok := effectiveResourceID(item.raw); !ok || res != l.oldRes.resource ||
					item.raw.Package != l.oldRes.pkg || item.raw.DisplayID != l.oldRes.displayID {
					continue
				}
				// Anti-blank-placeholder guard: a text-bearing original must not
				// bind to a same-id empty loading shell.
				if len(l.oldOwn) > 0 && !actRebindSubtreeHasReadable(l.fresh, item.rawIndex, l.freshView.planningCancelled) {
					continue
				}
				resMatches = append(resMatches, item)
			}
		}
		if node, amb, ok := l.pickStage(resMatches); ok {
			return node, amb
		}

		// 2b: (DisplayID, Package, ResourceID, Role, t) unique across all
		// non-context public nodes including disabled ones, where t is a
		// non-dynamic exact identity text of T_orig's subtree and also carried
		// in the candidate's identity subtree.
		oldExactKeys := countKeys(l.oldSubExact)
		if len(oldExactKeys) > 0 {
			comboOld := l.comboCounts(l.oldView, l.oldC, l.oldSubExact)
			comboNew := l.comboCounts(l.freshView, l.freshC, l.oldSubExact)
			oldRole := l.oldInput.target.Role
			comboMatches := make([]actRebindPoolItem, 0, 1)
			for i, item := range l.pool {
				if i%64 == 0 && l.freshView.planningCancelled() {
					return nil, false
				}
				if res, ok := effectiveResourceID(item.raw); !ok || res != l.oldRes.resource ||
					item.raw.Package != l.oldRes.pkg || item.raw.DisplayID != l.oldRes.displayID ||
					item.node.Role != oldRole {
					continue
				}
				sub := l.freshC.subtreeCounts(item.rawIndex, false)
				found := false
				for _, t := range oldExactKeys {
					if sub[t] == 0 {
						continue
					}
					key := actRebindComboKey{
						displayID: item.raw.DisplayID, pkg: item.raw.Package,
						resource: item.raw.ResourceID, role: item.node.Role, text: t,
					}
					if comboOld[key] == 1 && comboNew[key] == 1 {
						found = true
						break
					}
				}
				if found {
					comboMatches = append(comboMatches, item)
				}
			}
			if node, amb, ok := l.pickStage(comboMatches); ok {
				return node, amb
			}
		}
	}

	repeated := actRebindRepeatedExact(l.oldC, l.freshC, l.oldSubExact,
		mapKeys(stringSet(l.oldIdentityNonDyn)))

	if !repeated {
		skelMatches := make([]actRebindPoolItem, 0, len(l.pool))
		freshTotalSkel := l.freshC.totalSkelCounts()
		for i, item := range l.pool {
			if i%64 == 0 && l.freshView.planningCancelled() {
				return nil, false
			}
			if len(l.skelAnchors) > 0 &&
				actRebindHasUniqueAnchorKey(l.freshC.subtreeCounts(item.rawIndex, true), l.skelAnchors, freshTotalSkel) {
				skelMatches = append(skelMatches, item)
			}
		}
		if node, amb, ok := l.pickStage(skelMatches); ok {
			return node, amb
		}
	}

	if l.mode != actRebindCoextensive {
		target, amb := l.runTemplateButton()
		if target != nil || amb {
			return target, amb
		}
	}
	if repeated {
		return nil, true
	}
	return nil, false
}

type actRebindComboKey struct {
	displayID int
	pkg       string
	resource  string
	role      protocol.Role
	text      string
}

func (l *actRebindLadder) comboCounts(view *tapPublicView, census *actRebindCensus, wanted map[string]int) map[actRebindComboKey]int {
	counts := make(map[actRebindComboKey]int)
	for i, node := range view.nodes {
		if i%64 == 0 && view.planningCancelled() {
			return counts
		}
		if node == nil || node.Context || node.Role == protocol.RoleRoot {
			continue
		}
		info := view.info[node]
		if info == nil || !info.hasSource || info.rawIndex < 0 || info.rawIndex >= len(view.capture.Nodes) {
			continue
		}
		raw := &view.capture.Nodes[info.rawIndex]
		res, ok := effectiveResourceID(raw)
		if !ok {
			continue
		}
		sub := census.subtreeCounts(info.rawIndex, false)
		for t := range sub {
			if _, ok := wanted[t]; !ok {
				continue
			}
			counts[actRebindComboKey{
				displayID: raw.DisplayID, pkg: raw.Package,
				resource: res, role: node.Role, text: t,
			}]++
		}
	}
	return counts
}

// ---------------------------------------------------------------- bubble / coextensive proof

func proveBubbleRebind(req actRebindRequest, decision actRebindDecision, child *protocol.Node,
	oldInput *tapInput, freshView *tapPublicView, freshTopology *tapRawTopology) (actRebindDecision, *protocol.APIError) {
	fresh, topology := freshView.capture, freshTopology
	action := protocol.Action(req.Kind)
	blocked := func() (actRebindDecision, *protocol.APIError) {
		return decision, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	info := freshView.info[child]
	if info == nil || !info.hasSource {
		return decision, nil
	}
	childIndex := info.rawIndex
	childRaw := &fresh.Nodes[childIndex]
	ancestorPub := nearestInteractiveAncestor(freshView, child)
	if ancestorPub == nil || ancestorPub.Bounds == nil {
		return decision, nil
	}
	aInfo := freshView.info[ancestorPub]
	if aInfo == nil || !aInfo.hasSource {
		return decision, nil
	}
	ancestorIndex := aInfo.rawIndex
	ancestorRaw := &fresh.Nodes[ancestorIndex]
	screen := fresh.Display.Bounds()
	oldAncestor := req.OrigPlan.bubbleAncestorRaw
	if oldAncestor == nil || !topology.isAncestor(ancestorIndex, childIndex) ||
		!validTapPublicTarget(ancestorPub, action) || isRawWindowRoot(fresh, ancestorIndex) ||
		!actRebindNonFullScreen(ancestorRaw.Bounds, rectFromBounds(ancestorPub.Bounds), screen) ||
		!actRebindGeometry(oldAncestor.Bounds, ancestorRaw.Bounds) {
		return decision, nil
	}
	if req.Kind == "tap" && (oldInput.targetRaw.TapProof() != childRaw.TapProof() ||
		oldAncestor.TapProof() != ancestorRaw.TapProof()) {
		decision.ProofChanged = true
		return decision, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	input, ok := tapInputFromValidatedView(freshView, freshTopology, ancestorPub)
	if !ok {
		return blocked()
	}
	scope, apiErr := collectTapScope(input)
	if apiErr != nil || !scope.bindTouch(freshView, false) || scope.revalidateRelaxation(req.OrigPlan, 4) == nil {
		return blocked()
	}
	withActRebindTier4Accept(scope, freshView)
	x, y, strategy, carrier, ok := chooseBubbleTapPoint(scope, freshView, ancestorPub, child)
	if !ok || !scope.tier4Proven(freshView, x, y) {
		return blocked()
	}
	if strategy == "" {
		strategy = req.OrigPlan.strategy
	}
	decision.Strategy = actRebindContainer
	decision.RecoveredRef = child.Ref
	decision.Target = ancestorPub
	decision.Raw = ancestorRaw
	decision.Frame = &tapFrame{
		capture: fresh, raw: ancestorRaw, x: x, y: y,
		carrier: carrierRaw(carrier), tier: 4, strategy: strategy,
	}
	return decision, nil
}

func proveCoextensiveRebind(req actRebindRequest, decision actRebindDecision, cand *protocol.Node,
	freshView *tapPublicView, freshTopology *tapRawTopology) (actRebindDecision, *protocol.APIError) {
	fresh := freshView.capture
	screen := fresh.Display.Bounds()
	action := protocol.Action(req.Kind)
	oldDelegate := req.OrigPlan.delegateRaw
	blocked := func() (actRebindDecision, *protocol.APIError) {
		return decision, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	candRaw := &fresh.Nodes[freshView.info[cand].rawIndex]
	parentScope := func() (*tapScope, bool) {
		parentInput, ok := tapInputFromValidatedView(freshView, freshTopology, cand)
		if !ok {
			return nil, false
		}
		scope, apiErr := collectTapScope(parentInput)
		if apiErr != nil {
			return nil, false
		}
		return scope, true
	}

	scopeForBlocker, ok := parentScope()
	if !ok {
		return blocked()
	}
	var delegate *protocol.Node
	if !freshView.planningCancelled() {
		delegate = findUniqueCoextensiveBlocker(scopeForBlocker, freshView, cand, screen, action, false)
	}
	if delegate != nil {
		// Step 3: drill down into the unique coextensive delegate B.
		delegateRaw := &fresh.Nodes[freshView.info[delegate].rawIndex]
		if req.Kind == "tap" && oldDelegate != nil && oldDelegate.TapProof() != delegateRaw.TapProof() {
			decision.ProofChanged = true
			return decision, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
		parentInput, ok := tapInputFromValidatedView(freshView, freshTopology, cand)
		if !ok {
			return blocked()
		}
		boundParentScope, apiErr := collectTapScope(parentInput)
		if apiErr != nil || !boundParentScope.bindTouch(freshView, req.OrigPlan.directRef) {
			return blocked()
		}
		delegateInput, ok := tapInputFromValidatedView(freshView, freshTopology, delegate)
		if !ok {
			return blocked()
		}
		delegateScope, apiErr := collectTapScope(delegateInput)
		if apiErr != nil || !delegateScope.bindDelegate(freshView, boundParentScope) ||
			delegateScope.revalidateRelaxation(req.OrigPlan, 4) == nil {
			return blocked()
		}
		withActRebindTier4Accept(delegateScope, freshView)
		plan, apiErr := chooseTapPlan(delegateScope, delegateInput, delegate, action, time.Time{})
		if apiErr != nil || !delegateScope.tier4Proven(freshView, plan.x, plan.y) {
			return blocked()
		}
		decision.RecoveredRef, decision.Target, decision.Raw = delegate.Ref, delegate, delegateRaw
		decision.Frame = &tapFrame{
			capture: fresh, raw: delegateRaw, x: plan.x, y: plan.y,
			carrier: plan.carrierRaw, tier: 4, strategy: plan.strategy,
		}
		return decision, nil
	}

	// Step 4: outer shell merged into one directly executable control.
	if !req.OrigPlan.acceptsTarget(cand, action) {
		return blocked()
	}
	if req.Kind == "tap" && oldDelegate != nil && oldDelegate.TapProof() != candRaw.TapProof() {
		decision.ProofChanged = true
		return decision, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	input, ok := tapInputFromValidatedView(freshView, freshTopology, cand)
	if !ok {
		return blocked()
	}
	scope, apiErr := collectTapScope(input)
	if apiErr != nil || !scope.bindTouch(freshView, false) || scope.revalidateRelaxation(req.OrigPlan, 4) == nil {
		return blocked()
	}
	withActRebindTier4Accept(scope, freshView)
	plan, apiErr := chooseTapPlan(scope, input, cand, action, time.Time{})
	if apiErr != nil || !scope.tier4Proven(freshView, plan.x, plan.y) {
		return blocked()
	}
	decision.RecoveredRef, decision.Target, decision.Raw = cand.Ref, cand, candRaw
	decision.Frame = &tapFrame{
		capture: fresh, raw: candRaw, x: plan.x, y: plan.y,
		carrier: plan.carrierRaw, tier: 4, strategy: plan.strategy,
	}
	return decision, nil
}

// ---------------------------------------------------------------- T1 template card

type templateCardScope struct {
	cardOrigRawIndex int
	cardOrigRaw      *device.RawNode
	exactAnchors     map[string]struct{}
	skelAnchors      map[string]struct{}
	hasResAnchor     bool
}

func (l *actRebindLadder) findTemplateCardOrig() *templateCardScope {
	if l.templateCardComputed {
		return l.templateCard
	}
	l.templateCardComputed = true
	original := l.original
	screen := l.screen
	screenArea := rectArea64(screen)
	oldC := l.oldC
	oldTotalExact := oldC.totalExactCounts()
	oldTotalSkel := oldC.totalSkelCounts()
	resCountsOld, resCountsNew := oldC.resourceCounts(), l.freshC.resourceCounts()

	for depth, index := 0, l.oldInput.targetRaw.Parent; depth < maxTemplateCardDepth; depth++ {
		if index < 0 || index >= len(original.Nodes) || isRawWindowRoot(original, index) {
			break
		}
		node := &original.Nodes[index]
		if node.Scrollable {
			break
		}
		clipped := node.Bounds.Intersect(screen)
		if rectArea64(clipped)*100 >= screenArea*templateCardMaxScreenPercent {
			break
		}
		if !node.Visible || node.DisplayID != l.oldInput.targetRaw.DisplayID ||
			node.Package != l.oldInput.targetRaw.Package || clipped.Empty() {
			index = node.Parent
			continue
		}
		card := &templateCardScope{cardOrigRawIndex: index, cardOrigRaw: node}
		subExact := oldC.subtreeCounts(index, false)
		card.exactAnchors = make(map[string]struct{})
		for k, count := range subExact {
			if count > 0 && count == oldTotalExact[k] {
				card.exactAnchors[k] = struct{}{}
			}
		}
		card.skelAnchors = make(map[string]struct{})
		subSkel := oldC.subtreeCounts(index, true)
		for _, text := range countKeys(subExact) {
			sk := numericSkeleton(text)
			if sk == text {
				continue
			}
			if _, seen := card.skelAnchors[sk]; !seen && subSkel[sk] > 0 && subSkel[sk] == oldTotalSkel[sk] {
				card.skelAnchors[sk] = struct{}{}
			}
		}
		if res, ok := effectiveResourceID(node); ok {
			rk := resourceAnchor{displayID: node.DisplayID, pkg: node.Package, resource: res}
			if resCountsOld[rk] == 1 && resCountsNew[rk] == 1 {
				card.hasResAnchor = true
			}
		}
		if len(card.exactAnchors) > 0 || len(card.skelAnchors) > 0 || card.hasResAnchor {
			l.templateCard = card
			return card
		}
		index = node.Parent
	}
	return nil
}

func (l *actRebindLadder) templateTargetGate(node *protocol.Node) bool {
	if node == nil || node.Context || node.Role == protocol.RoleRoot {
		return false
	}
	if l.mode == actRebindBubbleChild {
		return !isTouchInteractive(node) && node.Role == l.oldInput.target.Role
	}
	return l.req.OrigPlan.acceptsTarget(node, l.action)
}

func (l *actRebindLadder) templateControlMatches(oldRaw, candRaw *device.RawNode, oldPub, candPub *protocol.Node,
	candCensus *actRebindCensus, candRawIndex int) bool {
	if oldRaw == nil || candRaw == nil || candPub == nil || !candRaw.Visible ||
		candPub.Context || candPub.Role == protocol.RoleRoot {
		return false
	}
	if candRaw.DisplayID != oldRaw.DisplayID || candRaw.Package != oldRaw.Package || candPub.Role != oldPub.Role {
		return false
	}
	oldRes, oldHasRes := effectiveResourceID(oldRaw)
	candRes, candHasRes := effectiveResourceID(candRaw)
	if oldHasRes || candHasRes {
		if !oldHasRes || !candHasRes || oldRes != candRes {
			return false
		}
	}
	oldOwn := actRebindNonDynamicTexts(actRebindNodeTexts(oldRaw, false))
	candOwn := actRebindNonDynamicTexts(actRebindNodeTexts(candRaw, false))
	if len(l.oldIdentityNonDyn) > 0 {
		candIdentity := countKeys(candCensus.subtreeCounts(candRawIndex, false))
		if !sharesReadableOrSkeleton(l.oldIdentityNonDyn, candIdentity) {
			return false
		}
		if len(oldOwn) > 0 && len(candOwn) > 0 && !sharesReadableOrSkeleton(oldOwn, candOwn) {
			return false
		}
		return true
	}
	// Pure icon or pure numeric count: both sides must carry the same non-empty
	// ResourceID and ClassName, and the candidate must carry no non-dynamic own text.
	return oldHasRes && candHasRes && oldRaw.ClassName == candRaw.ClassName && len(candOwn) == 0
}

func relXWithin(rect, card device.Rect) float64 {
	if card.Width() <= 0 {
		return 0
	}
	center := rect.Left + rect.Width()/2
	return float64(center-card.Left) / float64(card.Width())
}

func (l *actRebindLadder) runTemplateButton() (*protocol.Node, bool) {
	card := l.findTemplateCardOrig()
	if card == nil {
		return nil, false
	}
	oldRaw := l.oldInput.targetRaw
	oldPub := l.oldInput.target
	freshTotalExact, freshTotalSkel := l.freshC.totalExactCounts(), l.freshC.totalSkelCounts()

	var freshCards []*protocol.Node
	for i, node := range l.freshView.nodes {
		if i%64 == 0 && l.freshView.planningCancelled() {
			return nil, false
		}
		if node == nil || node.Context || node.Role == protocol.RoleRoot {
			continue
		}
		info := l.freshView.info[node]
		if info == nil || !info.hasSource || info.rawIndex < 0 || info.rawIndex >= len(l.fresh.Nodes) {
			continue
		}
		rawIndex := info.rawIndex
		raw := &l.fresh.Nodes[rawIndex]
		clipped := raw.Bounds.Intersect(l.screen)
		if !raw.Visible || raw.DisplayID != card.cardOrigRaw.DisplayID ||
			raw.Package != card.cardOrigRaw.Package || isRawWindowRoot(l.fresh, rawIndex) ||
			raw.Scrollable || clipped.Empty() ||
			rectArea64(clipped)*100 >= rectArea64(l.screen)*templateCardMaxScreenPercent ||
			!actRebindGeometry(card.cardOrigRaw.Bounds, raw.Bounds) {
			continue
		}
		candCardRes, candCardHasRes := effectiveResourceID(raw)
		matched := (candCardHasRes && card.hasResAnchor && candCardRes == card.cardOrigRaw.ResourceID) ||
			(len(card.exactAnchors) > 0 &&
				actRebindHasUniqueAnchorKey(l.freshC.subtreeCounts(rawIndex, false), card.exactAnchors, freshTotalExact)) ||
			(len(card.skelAnchors) > 0 &&
				actRebindHasUniqueAnchorKey(l.freshC.subtreeCounts(rawIndex, true), card.skelAnchors, freshTotalSkel))
		if matched {
			freshCards = append(freshCards, node)
		}
	}
	// Reduce only container roots that can enclose template controls: a wide
	// inner title carrying the card anchor must not hijack the minimal card root,
	// while outer wrapper shells around the real card still collapse to it.
	gateContainer := make(map[*protocol.Node]bool)
	for i, node := range l.freshView.nodes {
		if i%64 == 0 && l.freshView.planningCancelled() {
			return nil, false
		}
		if !l.templateTargetGate(node) {
			continue
		}
		for cur := node; cur != nil; {
			info := l.freshView.info[cur]
			if info == nil || info.parent == nil {
				break
			}
			parent := info.parent
			if gateContainer[parent] {
				break
			}
			gateContainer[parent] = true
			cur = parent
		}
	}
	eligibleCards := make([]*protocol.Node, 0, len(freshCards))
	for _, node := range freshCards {
		if gateContainer[node] {
			eligibleCards = append(eligibleCards, node)
		}
	}
	minCards := innermostPublicNodes(l.freshView, eligibleCards)
	if len(minCards) >= 2 {
		return nil, true
	}
	if len(minCards) == 0 {
		return nil, false
	}
	cardFresh := minCards[0]
	cardFreshRawIndex := l.freshView.info[cardFresh].rawIndex
	cardFreshRaw := &l.fresh.Nodes[cardFreshRawIndex]

	// Card_orig strict descendants: template must be unique inside the card and be T_orig.
	origCount := 0
	origSelf := false
	for i, node := range l.oldView.nodes {
		if i%64 == 0 && l.oldView.planningCancelled() {
			return nil, false
		}
		info := l.oldView.info[node]
		if info == nil || !info.hasSource {
			continue
		}
		rawIndex := info.rawIndex
		if rawIndex == card.cardOrigRawIndex || !l.oldTopology.isAncestor(card.cardOrigRawIndex, rawIndex) {
			continue
		}
		if !l.templateTargetGate(node) {
			continue
		}
		if l.templateControlMatches(oldRaw, &l.original.Nodes[rawIndex], oldPub, node, l.oldC, rawIndex) {
			origCount++
			if rawIndex == l.oldInput.targetIndex {
				origSelf = true
			}
		}
	}
	if origCount != 1 || !origSelf {
		return nil, false
	}

	relOld := relXWithin(oldRaw.Bounds, card.cardOrigRaw.Bounds)
	var cands []*protocol.Node
	for i, node := range l.freshView.nodes {
		if i%64 == 0 && l.freshView.planningCancelled() {
			return nil, false
		}
		info := l.freshView.info[node]
		if info == nil || !info.hasSource {
			continue
		}
		rawIndex := info.rawIndex
		if rawIndex == cardFreshRawIndex || !l.freshTopology.isAncestor(cardFreshRawIndex, rawIndex) {
			continue
		}
		if !l.templateTargetGate(node) {
			continue
		}
		raw := &l.fresh.Nodes[rawIndex]
		if !l.templateControlMatches(oldRaw, raw, oldPub, node, l.freshC, rawIndex) ||
			!actRebindGeometry(oldRaw.Bounds, raw.Bounds) {
			continue
		}
		delta := relXWithin(raw.Bounds, cardFreshRaw.Bounds) - relOld
		if delta < 0 {
			delta = -delta
		}
		if delta > templateCardMaxRelXDelta+1e-9 {
			continue
		}
		cands = append(cands, node)
	}
	if len(cands) >= 2 {
		return nil, true
	}
	if len(cands) == 0 {
		return nil, false
	}
	return cands[0], false
}
