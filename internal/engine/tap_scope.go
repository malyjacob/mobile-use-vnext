package engine

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	tapModeDefaultCenter = "default_center"
	tapModeCarrierNode   = "carrier_node"
	tapModeCenterSpan    = "center_span"
	tapModeResidualPatch = "residual_patch"
	tapModeRejected      = "rejected"

	tapResidualMaxCoords              = 128
	tapResidualMinPatchPx             = 16
	tapResidualMaxCandidates          = 8
	coextensiveMinorBlockerMaxPercent = 25
)

// Static tap/long_press ref reasons. They are a closed enum on the three
// static error codes and never extend another tool's same-named code.
const (
	tapStaticReasonRoot                  = "root"
	tapStaticReasonContext               = "context"
	tapStaticReasonNoGeometry            = "no_geometry"
	tapStaticReasonTargetMissingAction   = "target_missing_action"
	tapStaticReasonTargetHasOtherAction  = "target_has_other_action"
	tapStaticReasonAncestorMissingAction = "ancestor_missing_action"
	tapStaticReasonAncestorInvalid       = "ancestor_invalid"
	tapStaticReasonNoInteractiveAncestor = "no_interactive_ancestor"
	tapStaticReasonBlocked               = "blocked"
	tapStaticReasonAmbiguous             = "ambiguous"
	tapStaticReasonOwnerMismatch         = "owner_mismatch"
	tapStaticReasonMixed                 = "mixed"
)

const (
	tapStaticScopeTarget   = "target"
	tapStaticScopeAncestor = "ancestor"
)

// tapPlanOptions qualifies one static tap planning call. Its zero value is the
// ordinary tap/long_press contract; allowInitiallyDisabled is only set by the
// text submit_ref planner so a write-time greyed button can still be planned
// without ever relaxing the normal tap/long_press gates.
type tapPlanOptions struct {
	allowInitiallyDisabled bool
}

// tapPlan is the immutable request-local result of static planning. It never
// enters the public tree, the session or the recovery ledger.
type tapPlan struct {
	actionAssumed             bool // Only the original target lacks the requested action.
	relaxLevel                int
	enclosingSigs             overlapSignatures
	partialSigs               overlapSignatures
	warnings                  []protocol.WarningView
	directRef                 bool
	x, y                      int
	strategy                  string
	action                    string
	targetRef                 string
	targetRaw                 *device.RawNode
	carrierRef                string
	carrierRaw                *device.RawNode
	bubbleAncestorRef         string
	bubbleAncestorRaw         *device.RawNode
	delegateRaw               *device.RawNode
	delegateParentOtherAction bool
	residual                  bool
	delegateResidual          bool
	colocatedRaw              *device.RawNode
	colocatedInChild          bool
	took                      time.Duration
}

// The immutable original raw bindings point into the observation's sealed
// table. Compare only after the existing matcher has identified each new
// binding. A change of inference rule matters even within the same grade.
func (p *tapPlan) changedTapProof(original, fresh *device.RawNode) bool {
	return p.action == string(protocol.ActionTap) && original.TapProof() != fresh.TapProof()
}

type tapRawTopology struct {
	capture *device.Capture
	tin     []int
	tout    []int
}

func (t *tapRawTopology) isAncestor(ancestor, descendant int) bool {
	if t == nil || ancestor < 0 || descendant < 0 ||
		ancestor >= len(t.tin) || descendant >= len(t.tin) {
		return false
	}
	return t.tin[ancestor] <= t.tin[descendant] && t.tout[descendant] <= t.tout[ancestor]
}

type tapPublicInfo struct {
	node      *protocol.Node
	parent    *protocol.Node
	depth     int
	order     int
	rawIndex  int
	hasSource bool
}

type tapPublicView struct {
	decorations     map[string][]int
	members         map[*protocol.Node]int
	expanded        map[*protocol.Node][]*protocol.Node
	stopped         func() bool
	tree            *protocol.Tree
	capture         *device.Capture
	source          map[string]int
	byRef           map[string]*protocol.Node
	info            map[*protocol.Node]*tapPublicInfo
	byRaw           map[int]*protocol.Node
	nodes           []*protocol.Node
	topology        *tapRawTopology
	sourceValidated bool
}

type tapInput struct {
	view        *tapPublicView
	capture     *device.Capture
	topology    *tapRawTopology
	target      *protocol.Node
	targetRaw   *device.RawNode
	targetIndex int
}

type tapBlockedRect struct {
	full       device.Rect
	source     touchOrderSource
	hard       bool
	rect       device.Rect
	owner      *protocol.Node
	ownerDepth int
	ownerOrder int
}

type tapCarrier struct {
	node     *protocol.Node
	raw      *device.RawNode
	rawIndex int
	order    int
}

type tapScope struct {
	view           *tapPublicView
	internalBlocks []tapBlockedRect
	delegateParent *tapScope
	relaxLevel     int
	fixedLevel     bool
	action         protocol.Action
	yielding       map[int]bool
	accept         func(x, y int) bool
	facts          *refEvidence
	direct         bool
	windowClipped  bool
	soft           []tapBlockedRect
	target         *protocol.Node
	base           device.Rect
	blocked        []tapBlockedRect
	carriers       []*tapCarrier
	carrierByRef   map[string]*tapCarrier
	carrierByNode  map[*protocol.Node]*tapCarrier
}

type tapCandidate struct {
	x, y     int
	strategy string
	carrier  *tapCarrier
}

type tapSourceCheck int

const (
	tapSourceValid tapSourceCheck = iota
	tapSourceTargetMissing
	tapSourceDamaged
)

func tapHierarchyError() *protocol.APIError {
	return protocol.NewError(503, protocol.CodeHierarchyFailed, "层级结构不可用")
}

func tapTargetSourceMissing() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeNodeNotFound, "目标节点来源不可用")
}

func tapTargetChanged() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeTargetChanged, "目标元素已变化，本次未派发"+targetChangedSuffix)
}

func tapTargetGeometryError() *protocol.APIError {
	return protocol.NewError(422, protocol.CodeInvalidTarget, "目标节点没有可用几何")
}

const noSafeCandidateSuffix = "；请先 inspect、清除遮挡或滚动，勿直接用坐标硬穿遮挡"

func tapNoCandidateError(action protocol.Action) *protocol.APIError {
	message := "无法在该节点作用域内生成可证明的点击落点" + noSafeCandidateSuffix
	if action == protocol.ActionLongPress {
		message = "无法在该节点作用域内生成可证明的长按落点" + noSafeCandidateSuffix
	}
	return protocol.NewError(422, protocol.CodeNoSafePoint, message)
}

// validateTapRawTopology bounds every parent and child lookup before the new
// ref path calls the identity matcher or the projector. It requires one root,
// reciprocal child indexes, exactly one parent per non-root node, no duplicate
// mounting, no disconnected cycle and no unreachable node.
func validateTapRawTopology(capture *device.Capture) (*tapRawTopology, *protocol.APIError) {
	if capture == nil || capture.Display.Width <= 0 || capture.Display.Height <= 0 {
		return nil, tapHierarchyError()
	}
	nodes := capture.Nodes
	if len(nodes) == 0 || capture.Root < 0 || capture.Root >= len(nodes) ||
		nodes[capture.Root].Parent != -1 {
		return nil, tapHierarchyError()
	}
	root := capture.Root
	parentOf := make([]int, len(nodes))
	for i := range parentOf {
		parentOf[i] = -2
	}
	for index := range nodes {
		node := &nodes[index]
		if node.Parent == -1 {
			if index != root {
				return nil, tapHierarchyError()
			}
		} else if node.Parent < 0 || node.Parent >= len(nodes) {
			return nil, tapHierarchyError()
		}
		for _, child := range node.Children {
			if child < 0 || child >= len(nodes) || child == index {
				return nil, tapHierarchyError()
			}
			if parentOf[child] != -2 {
				return nil, tapHierarchyError()
			}
			parentOf[child] = index
			if nodes[child].Parent != index {
				return nil, tapHierarchyError()
			}
		}
	}
	if parentOf[root] != -2 {
		return nil, tapHierarchyError()
	}
	for index := range nodes {
		if index == root {
			continue
		}
		if parentOf[index] == -2 || nodes[index].Parent != parentOf[index] {
			return nil, tapHierarchyError()
		}
	}

	tin := make([]int, len(nodes))
	tout := make([]int, len(nodes))
	seen := make([]bool, len(nodes))
	type frame struct {
		index int
		next  int
	}
	stack := []frame{{index: root}}
	seen[root] = true
	timer := 0
	timer++
	tin[root] = timer
	visited := 1
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		children := nodes[top.index].Children
		if top.next < len(children) {
			child := children[top.next]
			top.next++
			if seen[child] {
				return nil, tapHierarchyError()
			}
			seen[child] = true
			timer++
			tin[child] = timer
			visited++
			stack = append(stack, frame{index: child})
			continue
		}
		timer++
		tout[top.index] = timer
		stack = stack[:len(stack)-1]
	}
	if visited != len(nodes) {
		return nil, tapHierarchyError()
	}
	return &tapRawTopology{capture: capture, tin: tin, tout: tout}, nil
}

func collectTapPublicView(obs *observationState) (*tapPublicView, *protocol.APIError) {
	if obs == nil || obs.Projection == nil || obs.Projection.Tree == nil ||
		obs.Projection.Tree.Root == nil || obs.Projection.Capture == nil {
		return nil, tapHierarchyError()
	}
	capture := obs.Projection.Capture
	if capture.Display.ID != obs.DisplayID ||
		capture.Display.Width != obs.Screen.Width ||
		capture.Display.Height != obs.Screen.Height {
		return nil, tapHierarchyError()
	}
	v, err := buildProjectionView(obs.Projection, capture)
	if v != nil {
		v.stopped = obs.planningStopped
	}
	return v, err
}

// buildTapPublicView validates the public graph before any node lookup. The
// traversal is bounded by the raw node count and rejects pointer cycles,
// duplicate refs, nil children and multiple parents.
func buildTapPublicView(tree *protocol.Tree, capture *device.Capture,
	source map[string]int) (*tapPublicView, *protocol.APIError) {
	return buildDecorationView(tree, capture, source, nil)
}

func buildProjectionView(p *Projection, c *device.Capture) (*tapPublicView, *protocol.APIError) {
	return buildDecorationView(p.Tree, c, p.Source, p.DecorationSource)
}

func buildDecorationView(tree *protocol.Tree, capture *device.Capture, source map[string]int, decorations map[string][]int) (*tapPublicView, *protocol.APIError) {
	if tree == nil || tree.Root == nil || capture == nil || len(capture.Nodes) == 0 ||
		capture.Display.Width <= 0 || capture.Display.Height <= 0 {
		return nil, tapHierarchyError()
	}
	if tree.Root.Role != protocol.RoleRoot {
		return nil, tapHierarchyError()
	}
	view := &tapPublicView{
		tree: tree, capture: capture, source: source, decorations: decorations,
		byRef: map[string]*protocol.Node{},
		info:  map[*protocol.Node]*tapPublicInfo{},
		byRaw: map[int]*protocol.Node{},
	}
	if len(decorations) > 0 {
		view.members = make(map[*protocol.Node]int)
		view.expanded = make(map[*protocol.Node][]*protocol.Node)
	}
	limit := len(capture.Nodes) + 1
	var walk func(node, parent *protocol.Node, depth int) *protocol.APIError
	walk = func(node, parent *protocol.Node, depth int) *protocol.APIError {
		if node == nil || len(view.nodes) >= limit || node.Ref == "" {
			return tapHierarchyError()
		}
		if _, exists := view.info[node]; exists {
			return tapHierarchyError()
		}
		if _, exists := view.byRef[node.Ref]; exists {
			return tapHierarchyError()
		}
		view.byRef[node.Ref] = node
		if indices, ok := decorations[node.Ref]; ok {
			if parent == nil || len(indices) == 0 || node.Context || node.Role != protocol.RoleText || len(node.Children) != 0 || len(node.Actions) != 0 || len(indices) > limit-len(view.nodes) {
				return tapHierarchyError()
			}
			if _, mapped := source[node.Ref]; mapped {
				return tapHierarchyError()
			}
			for _, i := range indices {
				if i < 0 || i >= len(capture.Nodes) || len(capture.Nodes[i].Children) != 0 || capture.Nodes[i].Parent != capture.Nodes[indices[0]].Parent {
					return tapHierarchyError()
				}
				member := *node
				member.Bounds = nil
				if r := capture.Nodes[i].Bounds.Intersect(capture.Display.Bounds()); !r.Empty() {
					b := snapBounds(r)
					member.Bounds = &b
				}
				view.members[&member] = i
				view.info[&member] = &tapPublicInfo{node: &member, parent: parent, depth: depth, order: len(view.nodes), rawIndex: i}
				view.nodes = append(view.nodes, &member)
			}
			return nil
		}
		view.info[node] = &tapPublicInfo{
			node: node, parent: parent, depth: depth, order: len(view.nodes),
			rawIndex: -1,
		}
		view.nodes = append(view.nodes, node)
		for j, child := range node.Children {
			first := len(view.nodes)
			if child == nil {
				return tapHierarchyError()
			}
			if apiErr := walk(child, node, depth+1); apiErr != nil {
				return apiErr
			}
			if decorations[child.Ref] != nil {
				if view.expanded[node] == nil {
					view.expanded[node] = append([]*protocol.Node(nil), node.Children[:j]...)
				}
				view.expanded[node] = append(view.expanded[node], view.nodes[first:]...)
			} else if view.expanded[node] != nil {
				view.expanded[node] = append(view.expanded[node], child)
			}
		}
		return nil
	}
	if apiErr := walk(tree.Root, nil, 0); apiErr != nil {
		return nil, apiErr
	}
	for ref := range decorations {
		if view.byRef[ref] == nil {
			return nil, tapHierarchyError()
		}
	}
	return view, nil
}

// Only geometry walkers see the member leaves. byRef keeps the inert summary,
// and the projection's Source never acquires synthetic targets.
func (v *tapPublicView) children(n *protocol.Node) []*protocol.Node {
	if v != nil && v.expanded[n] != nil {
		return v.expanded[n]
	}
	return n.Children
}

func (v *tapPublicView) sourceIndex(n *protocol.Node) (int, bool) {
	if i, ok := v.members[n]; ok {
		return i, true
	}
	i, ok := v.source[n.Ref]
	return i, ok
}

// checkTapSourceMapping validates the complete source map and fills the
// unique raw-index lookup. A target that has no mapping is distinguished from
// other mapping damage so static calls can keep node_not_found while fresh
// calls can convert it to target_changed.
func checkTapSourceMapping(view *tapPublicView, topology *tapRawTopology,
	targetRaw int) tapSourceCheck {
	if view == nil || topology == nil || topology.capture == nil {
		return tapSourceDamaged
	}
	view.byRaw = map[int]*protocol.Node{}
	for _, info := range view.info {
		info.rawIndex = -1
		info.hasSource = false
	}
	if targetRaw >= 0 {
		found := false
		for _, info := range view.info {
			if info.node.Context {
				continue
			}
			if index, ok := view.source[info.node.Ref]; ok && index == targetRaw {
				found = true
				break
			}
		}
		if !found {
			return tapSourceTargetMissing
		}
	}
	if view.source == nil {
		return tapSourceDamaged
	}
	for _, info := range view.info {
		node := info.node
		index, mapped := view.sourceIndex(node)
		if node.Context {
			if mapped {
				return tapSourceDamaged
			}
			continue
		}
		if !mapped || index < 0 || index >= len(topology.capture.Nodes) {
			return tapSourceDamaged
		}
		if node.Role == protocol.RoleRoot {
			if index != topology.capture.Root {
				return tapSourceDamaged
			}
		} else if index == topology.capture.Root {
			return tapSourceDamaged
		}
		if previous, exists := view.byRaw[index]; exists && previous != node {
			return tapSourceDamaged
		}
		view.byRaw[index] = node
		info.rawIndex = index
		info.hasSource = true
	}
	for ref, index := range view.source {
		node, exists := view.byRef[ref]
		if !exists || node.Context || index < 0 || index >= len(topology.capture.Nodes) {
			return tapSourceDamaged
		}
	}
	for _, info := range view.info {
		if info.node.Context || !info.hasSource {
			continue
		}
		for parent := info.parent; parent != nil; {
			parentInfo := view.info[parent]
			if parentInfo == nil {
				return tapSourceDamaged
			}
			if !parent.Context {
				if !parentInfo.hasSource ||
					!topology.isAncestor(parentInfo.rawIndex, info.rawIndex) {
					return tapSourceDamaged
				}
				break
			}
			parent = parentInfo.parent
		}
	}
	if targetRaw >= 0 && view.byRaw[targetRaw] == nil {
		return tapSourceTargetMissing
	}
	return tapSourceValid
}

func buildTapInput(obs *observationState, view *tapPublicView,
	target *protocol.Node) (*tapInput, *protocol.APIError) {
	if obs == nil || obs.Projection == nil || obs.Projection.Capture == nil ||
		obs.Projection.Source == nil || view == nil || target == nil {
		return nil, tapHierarchyError()
	}
	if target.Context || target.Role == protocol.RoleRoot {
		return nil, protocol.NewError(422, protocol.CodeInvalidTarget, "该节点不能作为操作目标")
	}
	index, mapped := obs.Projection.Source[target.Ref]
	if !mapped || index < 0 || index >= len(obs.Projection.Capture.Nodes) {
		return nil, tapTargetSourceMissing()
	}
	topology, apiErr := validateTapRawTopology(obs.Projection.Capture)
	if apiErr != nil {
		return nil, apiErr
	}
	switch checkTapSourceMapping(view, topology, index) {
	case tapSourceTargetMissing:
		return nil, tapTargetSourceMissing()
	case tapSourceDamaged:
		return nil, tapHierarchyError()
	}
	if view.byRaw[index] != target {
		return nil, tapHierarchyError()
	}
	view.topology = topology
	view.sourceValidated = true
	return &tapInput{
		view: view, capture: obs.Projection.Capture, topology: topology,
		target: target, targetRaw: &obs.Projection.Capture.Nodes[index],
		targetIndex: index,
	}, nil
}

func ensureTapViewTopology(obs *observationState, view *tapPublicView) (*tapRawTopology, bool) {
	if view == nil {
		return nil, false
	}
	capture := view.capture
	if capture == nil && obs != nil && obs.Projection != nil {
		capture = obs.Projection.Capture
	}
	if capture == nil {
		return nil, false
	}
	if view.sourceValidated && view.topology != nil && view.topology.capture == capture {
		return view.topology, true
	}
	if view.source == nil && obs != nil && obs.Projection != nil {
		view.source = obs.Projection.Source
	}
	topology, apiErr := validateTapRawTopology(capture)
	if apiErr != nil {
		return nil, false
	}
	if checkTapSourceMapping(view, topology, -1) != tapSourceValid {
		return nil, false
	}
	view.topology = topology
	view.sourceValidated = true
	return topology, true
}

func tapInputFromValidatedView(view *tapPublicView, topology *tapRawTopology,
	target *protocol.Node) (*tapInput, bool) {
	if view == nil || topology == nil || topology.capture == nil || target == nil {
		return nil, false
	}
	info := view.info[target]
	if info == nil || !info.hasSource || info.rawIndex < 0 ||
		info.rawIndex >= len(topology.capture.Nodes) {
		return nil, false
	}
	if view.byRaw[info.rawIndex] != target {
		return nil, false
	}
	return &tapInput{
		view: view, capture: topology.capture, topology: topology,
		target: target, targetRaw: &topology.capture.Nodes[info.rawIndex],
		targetIndex: info.rawIndex,
	}, true
}

// isTouchInteractive is the conservative public capability boundary. It does
// not exempt disabled nodes and does not treat swipe alone as interaction.
func isTouchInteractive(node *protocol.Node) bool {
	if node == nil || node.Context || node.Role == protocol.RoleRoot {
		return false
	}
	return hasAction(node, protocol.ActionTap) ||
		hasAction(node, protocol.ActionLongPress) ||
		hasAction(node, protocol.ActionText)
}

func anonymousPlainNode(node *protocol.Node) bool {
	if node == nil || node.Context {
		return false
	}
	if node.Role != protocol.RoleView && node.Role != protocol.RoleGroup {
		return false
	}
	if len(node.Label) != 0 || len(node.Actions) != 0 ||
		node.Value != nil || node.Hint != nil || node.Resource != nil || node.Axis != "" {
		return false
	}
	if node.Enabled == nil || !*node.Enabled {
		return false
	}
	for _, flag := range []*bool{node.Focused, node.Selected, node.Protected, node.Checked} {
		if flag == nil || *flag {
			return false
		}
	}
	return true
}

// tapSafeAverage returns the same truncated integer midpoint as
// (a+b)/2 without overflowing for same-sign extremes.
func tapSafeAverage(a, b int) int {
	if (a < 0) != (b < 0) {
		return (a + b) / 2
	}
	return a/2 + b/2 + (a%2+b%2)/2
}

func tapSafeCenter(rect device.Rect) (int, int, bool) {
	if rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return 0, 0, false
	}
	return tapSafeAverage(rect.Left, rect.Right),
		tapSafeAverage(rect.Top, rect.Bottom), true
}

func collectTapScope(input *tapInput) (*tapScope, *protocol.APIError) {
	if input == nil || input.capture == nil || input.view == nil ||
		input.target == nil || input.targetRaw == nil || input.target.Bounds == nil {
		return nil, tapHierarchyError()
	}
	if input.capture.Display.Width <= 0 || input.capture.Display.Height <= 0 {
		return nil, tapHierarchyError()
	}
	public := rectFromBounds(input.target.Bounds)
	if public.Width() <= 0 || public.Height() <= 0 || input.targetRaw.Bounds.Empty() {
		return nil, tapTargetGeometryError()
	}
	screen := input.capture.Display.Bounds()
	base := input.targetRaw.Bounds.Intersect(screen).Intersect(public)
	if base.Empty() {
		return nil, tapTargetGeometryError()
	}
	scope := &tapScope{
		target: input.target, base: base, view: input.view,
		carrierByRef:  map[string]*tapCarrier{},
		carrierByNode: map[*protocol.Node]*tapCarrier{},
	}
	order := 0
	var walk func(node *protocol.Node, depth int, inBlocked bool, owner *protocol.Node,
		ownerDepth, ownerOrder int) *protocol.APIError
	walk = func(node *protocol.Node, depth int, inBlocked bool, owner *protocol.Node,
		ownerDepth, ownerOrder int) *protocol.APIError {
		if node == nil || order%64 == 0 && input.view.planningCancelled() {
			return tapHierarchyError()
		}
		order++
		boundary := isTouchInteractive(node) || node.Context
		blockedHere := inBlocked || boundary
		if boundary {
			owner = node
			ownerDepth = depth
			ownerOrder = order
		}
		if blockedHere {
			if !node.Context && node.Bounds != nil {
				rect := rectFromBounds(node.Bounds)
				if rect.Width() > 0 && rect.Height() > 0 {
					if clipped := rect.Intersect(base); !clipped.Empty() {
						scope.blocked = append(scope.blocked, tapBlockedRect{
							rect: clipped, owner: owner,
							ownerDepth: ownerDepth, ownerOrder: ownerOrder,
						})
					}
				}
			}
		} else if node.Role != protocol.RoleRoot && node.Bounds != nil {
			rect := rectFromBounds(node.Bounds)
			if rect.Width() > 0 && rect.Height() > 0 {
				info := input.view.info[node]
				if info == nil || !info.hasSource ||
					info.rawIndex < 0 || info.rawIndex >= len(input.capture.Nodes) {
					return tapHierarchyError()
				}
				carrier := &tapCarrier{
					node: node, raw: &input.capture.Nodes[info.rawIndex],
					rawIndex: info.rawIndex, order: order,
				}
				scope.carriers = append(scope.carriers, carrier)
				if input.view.decorations[node.Ref] == nil {
					scope.carrierByRef[node.Ref] = carrier
				}
				scope.carrierByNode[node] = carrier
			}
		}
		for _, child := range scope.view.children(node) {
			if apiErr := walk(child, depth+1, blockedHere, owner,
				ownerDepth, ownerOrder); apiErr != nil {
				return apiErr
			}
		}
		return nil
	}
	for _, child := range input.view.children(input.target) {
		if apiErr := walk(child, 1, false, nil, -1, -1); apiErr != nil {
			return nil, apiErr
		}
	}
	return scope, nil
}

func provesSubtreeTapPoint(scope *tapScope, x, y int) bool {
	_, ok := pointOwner(scope, x, y)
	return ok
}

// provesSubtreeTapPointPassive accepts any number of deepest hits when all
// belong to the target or its non-blocking passive carriers.
func provesSubtreeTapPointPassive(scope *tapScope, x, y int) bool {
	if !scope.available(x, y) {
		return false
	}
	_, ties, ok := tapSubtreePointOwners(scope, x, y)
	if !ok || len(ties) == 0 {
		return false
	}
	for _, hit := range ties {
		if hit != scope.target && scope.carrierByNode[hit] == nil {
			return false
		}
	}
	return true
}

func longestTapSpan(spans []scrollSpan) (scrollSpan, bool) {
	if len(spans) == 0 {
		return scrollSpan{}, false
	}
	best := spans[0]
	bestLength := best.end - best.start
	for _, span := range spans[1:] {
		length := span.end - span.start
		if length > bestLength || (length == bestLength && span.start < best.start) {
			best, bestLength = span, length
		}
	}
	return best, bestLength > 0
}

func tapCenterLineSpan(scope *tapScope, vertical bool, coordinate int) (scrollSpan, bool) {
	if scope == nil {
		return scrollSpan{}, false
	}
	return tapRectCenterLineSpan(scope, scope.base, vertical, coordinate)
}

func tapRectCenterLineSpan(scope *tapScope, region device.Rect,
	vertical bool, coordinate int) (scrollSpan, bool) {
	if scope == nil || region.Empty() {
		return scrollSpan{}, false
	}
	var base scrollSpan
	if vertical {
		base = scrollSpan{start: region.Top, end: region.Bottom}
	} else {
		base = scrollSpan{start: region.Left, end: region.Right}
	}
	var blocked []scrollSpan
	for i, item := range scope.blocked {
		if scope.interrupted(i) {
			return scrollSpan{}, false
		}
		if vertical {
			if coordinate >= item.rect.Left && coordinate < item.rect.Right {
				blocked = append(blocked, scrollSpan{start: item.rect.Top, end: item.rect.Bottom})
			}
		} else if coordinate >= item.rect.Top && coordinate < item.rect.Bottom {
			blocked = append(blocked, scrollSpan{start: item.rect.Left, end: item.rect.Right})
		}
	}
	return longestTapSpan(subtractScrollSpans(base, blocked))
}

func enumerateTapCandidates(scope *tapScope, raw *device.RawNode) []tapCandidate {
	if scope == nil {
		return nil
	}
	var candidates []tapCandidate
	seen := map[[2]int]bool{}
	add := func(x, y int, strategy string, carrier *tapCarrier) {
		if !scope.base.Contains(x, y) || seen[[2]int{x, y}] {
			return
		}
		seen[[2]int{x, y}] = true
		candidates = append(candidates, tapCandidate{
			x: x, y: y, strategy: strategy, carrier: carrier,
		})
	}
	if raw != nil {
		if x, y, ok := tapSafeCenter(raw.Bounds); ok {
			if !scope.base.Contains(x, y) {
				x, y, ok = tapSafeCenter(scope.base)
			}
			if ok {
				add(x, y, tapModeDefaultCenter, nil)
			}
		}
	} else if x, y, ok := tapSafeCenter(scope.base); ok {
		add(x, y, tapModeDefaultCenter, nil)
	}
	var named, anonymous []*tapCarrier
	for i, carrier := range scope.carriers {
		if scope.interrupted(i) {
			return nil
		}
		if anonymousPlainNode(carrier.node) {
			anonymous = append(anonymous, carrier)
		} else {
			named = append(named, carrier)
		}
	}
	for i, carrier := range append(named, anonymous...) {
		if scope.interrupted(i) {
			return nil
		}
		if carrier.node.Bounds == nil {
			continue
		}
		rect := rectFromBounds(carrier.node.Bounds)
		clip := rect.Intersect(scope.base)
		if clip.Empty() {
			continue
		}
		x, y, ok := tapSafeCenter(rect)
		if ok && !scope.base.Contains(x, y) {
			x, y, ok = tapSafeCenter(clip)
		}
		if !ok {
			continue
		}
		add(x, y, tapModeCarrierNode, carrier)
	}
	if scope.base.Width() > 0 && scope.base.Height() > 0 {
		x := scope.base.Left + scope.base.Width()/2
		if span, ok := tapCenterLineSpan(scope, true, x); ok {
			add(x, span.start+(span.end-span.start)/2, tapModeCenterSpan, nil)
		}
		y := scope.base.Top + scope.base.Height()/2
		if span, ok := tapCenterLineSpan(scope, false, y); ok {
			add(span.start+(span.end-span.start)/2, y, tapModeCenterSpan, nil)
		}
	}
	for _, point := range tapStaticGridPoints(scope.base) {
		add(point.x, point.y, tapModeGrid3x3, nil)
	}
	return candidates
}

// residualPatchPoints finds maximal free rectangles on a bounded grid of
// blocker edges. Histogram heights use pixels because compressed rows vary
// in height. All grid cells and output rectangles use half-open bounds.
func residualPatchPoints(scope *tapScope, region device.Rect) []tapStaticPoint {
	if scope == nil {
		return nil
	}
	region = region.Intersect(scope.base)
	if region.Empty() {
		return nil
	}
	xEdges := map[int64]int{int64(region.Left): 0, int64(region.Right): 0}
	yEdges := map[int64]int{int64(region.Top): 0, int64(region.Bottom): 0}
	for i, blocked := range scope.blocked {
		if scope.interrupted(i) {
			return nil
		}
		if r := blocked.rect.Intersect(region); !r.Empty() {
			xEdges[int64(r.Left)], xEdges[int64(r.Right)] = 0, 0
			yEdges[int64(r.Top)], yEdges[int64(r.Bottom)] = 0, 0
			if len(xEdges) > tapResidualMaxCoords || len(yEdges) > tapResidualMaxCoords {
				return nil
			}
		}
	}
	sortEdges := func(edges map[int64]int) []int64 {
		coords := make([]int64, 0, len(edges))
		for edge := range edges {
			coords = append(coords, edge)
		}
		slices.Sort(coords)
		for i, edge := range coords {
			edges[edge] = i
		}
		return coords
	}
	xs, ys := sortEdges(xEdges), sortEdges(yEdges)
	width, height := len(xs)-1, len(ys)-1
	stride := len(xs)

	// A two-dimensional difference grid marks each blocker in constant time.
	// Build its prefix sums, then count blocked cells across each row so a
	// histogram rectangle can check if it extends down in constant time.
	coverage := make([]int, len(xs)*len(ys))
	for i, blocked := range scope.blocked {
		if scope.interrupted(i) {
			return nil
		}
		r := blocked.rect.Intersect(region)
		if r.Empty() {
			continue
		}
		left, right := xEdges[int64(r.Left)], xEdges[int64(r.Right)]
		top, bottom := yEdges[int64(r.Top)], yEdges[int64(r.Bottom)]
		coverage[top*stride+left]++
		coverage[top*stride+right]--
		coverage[bottom*stride+left]--
		coverage[bottom*stride+right]++
	}
	rowBlocked := make([]int, len(coverage))
	for row := range height {
		delta := 0
		for col := range width {
			index := row*stride + col
			delta += coverage[index]
			coverage[index] = delta
			if row > 0 {
				coverage[index] += coverage[index-stride]
			}
			rowBlocked[index+1] = rowBlocked[index]
			if coverage[index] > 0 {
				rowBlocked[index+1]++
			}
		}
	}

	type patch struct {
		rect            device.Rect
		shortSide, area int64
	}
	patches := make([]patch, 0, tapResidualMaxCandidates)
	better := func(a, b patch) bool {
		switch {
		case a.shortSide != b.shortSide:
			return a.shortSide > b.shortSide
		case a.area != b.area:
			return a.area > b.area
		case a.rect.Top != b.rect.Top:
			return a.rect.Top < b.rect.Top
		default:
			return a.rect.Left < b.rect.Left
		}
	}
	keep := func(candidate patch) {
		index := sort.Search(len(patches), func(i int) bool { return better(candidate, patches[i]) })
		if index == tapResidualMaxCandidates {
			return
		}
		if len(patches) < tapResidualMaxCandidates {
			patches = append(patches, patch{})
		}
		copy(patches[index+1:], patches[index:])
		patches[index] = candidate
	}
	type bar struct {
		left   int
		height int64
	}
	stack := make([]bar, 0, width)
	heights := make([]int64, width+1) // The last bar flushes the stack.
	for row := range height {
		bottom := ys[row+1]
		for col := range width {
			if coverage[row*stride+col] == 0 {
				heights[col] += bottom - ys[row]
			} else {
				heights[col] = 0
			}
		}
		stack = stack[:0]
		for col, h := range heights {
			left := col
			for len(stack) > 0 && stack[len(stack)-1].height > h {
				last := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				left = last.left
				w := xs[col] - xs[left]
				if min(w, last.height) < tapResidualMinPatchPx {
					continue
				}
				if row+1 < height {
					next := (row + 1) * stride
					if rowBlocked[next+col] == rowBlocked[next+left] {
						continue // This rectangle can still extend down.
					}
				}
				keep(patch{
					rect: device.Rect{Left: int(xs[left]), Right: int(xs[col]),
						Top: int(bottom - last.height), Bottom: int(bottom)},
					shortSide: min(w, last.height), area: w * last.height,
				})
			}
			if h > 0 && (len(stack) == 0 || stack[len(stack)-1].height < h) {
				stack = append(stack, bar{left: left, height: h})
			}
		}
	}
	points := make([]tapStaticPoint, 0, len(patches))
	for _, patch := range patches {
		x, y, _ := tapSafeCenter(patch.rect)
		points = append(points, tapStaticPoint{x: x, y: y})
	}
	return points
}

// chooseTapCandidate exhausts single-hit evidence before trying passive
// ownership. Passive ownership never binds a specific carrier. The optional
// residualSafe proof applies to residual points in both passes.
func chooseTapCandidate(scope *tapScope, region device.Rect, fixed []tapCandidate,
	single, passive, residualSafe func(x, y int) bool) (tapCandidate, bool) {
	for i, candidate := range fixed {
		if scope.interrupted(i) {
			return tapCandidate{}, false
		}
		if single(candidate.x, candidate.y) && scope.acceptPoint(candidate.x, candidate.y) {
			return candidate, true
		}
	}
	var residual []tapCandidate
	seen := make(map[tapStaticPoint]bool, len(fixed))
	for _, candidate := range fixed {
		seen[tapStaticPoint{x: candidate.x, y: candidate.y}] = true
	}
	for _, point := range residualPatchPoints(scope, region) {
		if seen[point] || (residualSafe != nil && !residualSafe(point.x, point.y)) {
			continue
		}
		seen[point] = true
		candidate := tapCandidate{x: point.x, y: point.y, strategy: tapModeResidualPatch}
		if single(point.x, point.y) && scope.acceptPoint(point.x, point.y) {
			return candidate, true
		}
		residual = append(residual, candidate)
	}
	for _, candidates := range [][]tapCandidate{fixed, residual} {
		for i, candidate := range candidates {
			if scope.interrupted(i) {
				return tapCandidate{}, false
			}
			if passive(candidate.x, candidate.y) && scope.acceptPoint(candidate.x, candidate.y) {
				candidate.carrier = nil
				return candidate, true
			}
		}
	}
	return tapCandidate{}, false
}

func chooseDirectTapCandidate(scope *tapScope, view *tapPublicView,
	raw *device.RawNode) (tapCandidate, bool) {
	for round := range scope.rounds {
		if c, ok := directTapRound(round, view, raw); ok && !round.cancelled() {
			*scope = *round
			return c, true
		}
	}
	return tapCandidate{}, false
}

func directTapRound(scope *tapScope, view *tapPublicView, raw *device.RawNode) (tapCandidate, bool) {
	return chooseTapCandidate(scope, scope.base, enumerateTapCandidates(scope, raw),
		func(x, y int) bool { return provesSubtreeTapPoint(scope, x, y) && scope.acceptPoint(x, y) },
		func(x, y int) bool {
			return provesGuidancePointPassive(view, scope.target, scope, x, y) && scope.acceptPoint(x, y)
		},
		func(x, y int) bool { return len(scope.externalOwners(view, x, y)) == 0 })
}

// tapBlockingOwnerAt returns the blocking boundary owner of one point. It is
// the single owner-selection rule shared by the legacy center hint and the
// static candidate diagnosis: deepest owner first, then earliest preorder.
func tapBlockingOwnerAt(scope *tapScope, x, y int) (*protocol.Node, int, int) {
	if scope == nil {
		return nil, -1, 0
	}
	var best *protocol.Node
	bestDepth, bestOrder := -1, 0
	for _, blocked := range scope.blocked {
		if blocked.owner == nil || !blocked.rect.Contains(x, y) {
			continue
		}
		if best == nil || blocked.ownerDepth > bestDepth ||
			(blocked.ownerDepth == bestDepth && blocked.ownerOrder < bestOrder) {
			best = blocked.owner
			bestDepth, bestOrder = blocked.ownerDepth, blocked.ownerOrder
		}
	}
	return best, bestDepth, bestOrder
}

func chooseTapPlan(scope *tapScope, input *tapInput, target *protocol.Node,
	action protocol.Action, started time.Time) (*tapPlan, *protocol.APIError) {
	plan := &tapPlan{
		strategy: tapModeRejected, action: string(action),
		targetRef: target.Ref, targetRaw: input.targetRaw,
	}
	if candidate, ok := chooseDirectTapCandidate(scope, input.view, input.targetRaw); ok {
		plan.x, plan.y = candidate.x, candidate.y
		plan.strategy = candidate.strategy
		plan.residual = candidate.strategy == tapModeResidualPatch
		if candidate.carrier != nil {
			plan.carrierRef = candidate.carrier.node.Ref
			plan.carrierRaw = candidate.carrier.raw
		}
		scope.stampTapPlan(plan)
		plan.took = time.Since(started)
		return plan, nil
	}
	plan.took = time.Since(started)
	return plan, tapNoCandidateError(action)
}

func tryPlanTapDirectBase(obs *observationState, view *tapPublicView,
	node *protocol.Node, action protocol.Action) bool {
	if obs == nil || view == nil || !validTapPublicTarget(node, action) {
		return false
	}
	topology, ok := ensureTapViewTopology(obs, view)
	if !ok {
		return false
	}
	input, ok := tapInputFromValidatedView(view, topology, node)
	if !ok {
		return false
	}
	scope, apiErr := collectTapScope(input)
	if apiErr != nil {
		return false
	}
	if !scope.bindTouch(view, true) {
		return false
	}
	_, ok = planBoundTap(scope, input, screenRectFromDisplay(obs.Screen), action, true, time.Now(), tapPlanOptions{})
	return ok
}

func tryPlanTextDirectBase(obs *observationState, view *tapPublicView,
	node *protocol.Node) bool {
	if !isValidTextPublicTarget(node) {
		return false
	}
	return tryPlanTapDirectBase(obs, view, node, protocol.ActionText)
}

func externalInteractiveOwnersAt(view *tapPublicView, ancestor *protocol.Node,
	x, y int) []*protocol.Node {
	return (&tapScope{target: ancestor}).externalOwners(view, x, y)
}

func (scope *tapScope) externalOwners(view *tapPublicView, x, y int) []*protocol.Node {
	ancestor := scope.target
	if view == nil || ancestor == nil {
		return nil
	}
	var owners []*protocol.Node
	for i, node := range view.nodes {
		if i%64 == 0 && scope.cancelled() {
			return nil
		}
		if node == nil || node == ancestor || !isTouchInteractive(node) || node.Bounds == nil {
			continue
		}
		rect := rectFromBounds(node.Bounds)
		if rect.Width() <= 0 || rect.Height() <= 0 || !rect.Contains(x, y) {
			continue
		}
		if scope.backgroundAt(node, x, y) || isPublicAncestor(view, ancestor, node) || isPublicAncestor(view, node, ancestor) {
			continue
		}
		owners = append(owners, node)
	}
	return owners
}

func provesGuidancePoint(view *tapPublicView, ancestor *protocol.Node,
	scope *tapScope, x, y int) bool {
	if view == nil || view.tree == nil || view.tree.Root == nil ||
		ancestor == nil || !provesSubtreeTapPoint(scope, x, y) {
		return false
	}
	hit, _, state := scope.wholeOwners(view, x, y)
	if state != pointUnique || hit == nil {
		return false
	}
	info := view.info[hit]
	if info == nil || !info.hasSource {
		return false
	}
	if hit != ancestor {
		carrier := scope.carrierByNode[hit]
		if carrier == nil || carrier.node != hit {
			return false
		}
	}
	return len(scope.externalOwners(view, x, y)) == 0 && !scope.cancelled()
}

// provesGuidancePointPassive also excludes whole-tree hits outside the
// ancestor's scope and external controls that can consume the touch.
func provesGuidancePointPassive(view *tapPublicView, ancestor *protocol.Node,
	scope *tapScope, x, y int) bool {
	if view == nil || view.tree == nil || view.tree.Root == nil || ancestor == nil ||
		!provesSubtreeTapPointPassive(scope, x, y) {
		return false
	}
	hits := scope.wholeHits(view, x, y)
	if len(hits) == 0 {
		return false
	}
	for _, hit := range hits {
		if hit == ancestor {
			continue
		}
		carrier, info := scope.carrierByNode[hit], view.info[hit]
		if carrier == nil || carrier.raw == nil || info == nil || !info.hasSource {
			if scope.direct && scope.facts.passiveAt(hit, &tapStaticPoint{x: x, y: y}) {
				continue
			}
			return false
		}
	}
	return scope.direct || len(scope.externalOwners(view, x, y)) == 0 && !scope.cancelled()
}

func validTapPublicTarget(node *protocol.Node, action protocol.Action) bool {
	return validTapPublicTargetAllowed(node, action, false)
}

// validTapPublicTargetAllowed is the submit_ref static relaxation: a target
// that is explicitly disabled before the write may still be planned. The
// enabled gate is only skipped, never inverted: an explicitly enabled target is
// unchanged and the fresh post-write frame still has to prove the transition.
func validTapPublicTargetAllowed(node *protocol.Node, action protocol.Action,
	allowInitiallyDisabled bool) bool {
	return eligibleTapTarget(node, allowInitiallyDisabled) && hasAction(node, action)
}

func eligibleTapTarget(node *protocol.Node, allowInitiallyDisabled bool) bool {
	if node == nil || node.Context || node.Role == protocol.RoleRoot ||
		node.Bounds == nil || node.Bounds.Width() <= 0 || node.Bounds.Height() <= 0 {
		return false
	}
	if !allowInitiallyDisabled && node.Enabled != nil && !*node.Enabled {
		return false
	}
	return true
}

// A stable absence on the original target can satisfy this plan only.
// Never change the public tree, raw proof or capabilities of a delegate.
func (p *tapPlan) acceptsTarget(node *protocol.Node, action protocol.Action) bool {
	if p == nil || !p.actionAssumed {
		return validTapPublicTarget(node, action)
	}
	return eligibleTapTarget(node, false) && !hasAction(node, action)
}

// nearestInteractiveAncestor returns the first touch-interactive public
// ancestor above target. Context wrappers and plain containers are skipped;
// the root is never a candidate. It never looks beyond that first ancestor.
func nearestInteractiveAncestor(view *tapPublicView, target *protocol.Node) *protocol.Node {
	if view == nil || target == nil {
		return nil
	}
	info := view.info[target]
	if info == nil {
		return nil
	}
	for parent := info.parent; parent != nil; {
		parentInfo := view.info[parent]
		if parentInfo == nil || parent.Role == protocol.RoleRoot {
			return nil
		}
		if parent.Context || !isTouchInteractive(parent) {
			parent = parentInfo.parent
			continue
		}
		return parent
	}
	return nil
}

// samePublicLabel compares the complete public label, not only a prefix.
func samePublicLabel(a, b []string) bool {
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

func tapVisualRegionPoints(scope *tapScope, childRect, region device.Rect) []tapStaticPoint {
	if scope == nil || region.Empty() {
		return nil
	}
	var points []tapStaticPoint
	seen := map[[2]int]bool{}
	add := func(x, y int) {
		key := [2]int{x, y}
		if !region.Contains(x, y) || !scope.base.Contains(x, y) || seen[key] {
			return
		}
		seen[key] = true
		points = append(points, tapStaticPoint{x: x, y: y})
	}
	if x, y, ok := tapSafeCenter(childRect); ok {
		if !region.Contains(x, y) {
			x, y, ok = tapSafeCenter(region)
		}
		if ok {
			add(x, y)
		}
	} else if x, y, ok := tapSafeCenter(region); ok {
		add(x, y)
	}
	if region.Width() > 0 && region.Height() > 0 {
		midX := region.Left + region.Width()/2
		if span, ok := tapRectCenterLineSpan(scope, region, true, midX); ok {
			add(midX, span.start+(span.end-span.start)/2)
		}
		midY := region.Top + region.Height()/2
		if span, ok := tapRectCenterLineSpan(scope, region, false, midY); ok {
			add(span.start+(span.end-span.start)/2, midY)
		}
	}
	for _, point := range tapStaticGridPoints(region) {
		add(point.x, point.y)
	}
	return points
}

func tapVisualCandidates(scope *tapScope, childRect, region device.Rect) []tapCandidate {
	points := tapVisualRegionPoints(scope, childRect, region)
	candidates := make([]tapCandidate, 0, len(points))
	for _, point := range points {
		candidates = append(candidates, tapCandidate{x: point.x, y: point.y})
	}
	return candidates
}

func hasCompetingControlOverlap(view *tapPublicView, scope *tapScope,
	ancestor *protocol.Node, probeRect device.Rect) bool {
	if view == nil || scope == nil || ancestor == nil || probeRect.Empty() {
		return false
	}
	for _, blocked := range scope.blocked {
		if !blocked.rect.Intersect(probeRect).Empty() {
			return true
		}
	}
	for _, node := range view.nodes {
		if node == nil || node == ancestor || !isTouchInteractive(node) || node.Bounds == nil {
			continue
		}
		rect := rectFromBounds(node.Bounds)
		if rect.Width() <= 0 || rect.Height() <= 0 || rect.Intersect(probeRect).Empty() {
			continue
		}
		if scope.background(node) || isPublicAncestor(view, ancestor, node) || isPublicAncestor(view, node, ancestor) {
			continue
		}
		return true
	}
	return false
}

func chooseBubbleTapPoint(scope *tapScope, view *tapPublicView,
	ancestor, child *protocol.Node) (int, int, string, *tapCarrier, bool) {
	for round := range scope.rounds {
		if x, y, strategy, carrier, ok := bubbleTapRound(round, view, ancestor, child); ok && !round.cancelled() {
			*scope = *round
			return x, y, strategy, carrier, true
		}
	}
	return 0, 0, "", nil, false
}

func bubbleTapRound(scope *tapScope, view *tapPublicView,
	ancestor, child *protocol.Node) (int, int, string, *tapCarrier, bool) {
	if scope == nil || view == nil || ancestor == nil || child == nil {
		return 0, 0, "", nil, false
	}
	var childRect device.Rect
	if child.Bounds != nil {
		rect := rectFromBounds(child.Bounds)
		if rect.Width() > 0 && rect.Height() > 0 {
			childRect = rect
		}
	}
	cClip := childRect.Intersect(scope.base)
	if cClip.Empty() {
		return 0, 0, "", nil, false
	}
	var carrier *tapCarrier
	single := func(x, y int) bool {
		if !provesGuidancePoint(view, ancestor, scope, x, y) {
			return false
		}
		carrier, _ = pointOwner(scope, x, y)
		return true
	}
	passive := func(x, y int) bool {
		return provesGuidancePointPassive(view, ancestor, scope, x, y)
	}
	point, ok := chooseTapCandidate(scope, cClip, tapVisualCandidates(scope, childRect, cClip), single, passive, nil)
	if !ok && !hasCompetingControlOverlap(view, scope, ancestor, cClip) {
		var ancestorRaw *device.RawNode
		if info := view.info[ancestor]; info != nil && info.hasSource &&
			info.rawIndex >= 0 && view.capture != nil && info.rawIndex < len(view.capture.Nodes) {
			ancestorRaw = &view.capture.Nodes[info.rawIndex]
		}
		point, ok = chooseTapCandidate(scope, scope.base, enumerateTapCandidates(scope, ancestorRaw), single, passive, nil)
	}
	if !ok {
		return 0, 0, "", nil, false
	}
	strategy := tapModeBubbleAncestor
	if point.strategy == tapModeResidualPatch {
		strategy = tapModeResidualPatch
	}
	return point.x, point.y, strategy, carrier, true
}

func chooseColocatedTapPoint(scope *tapScope, view *tapPublicView,
	child, candidate *protocol.Node, screen device.Rect) (x, y int, strategy string,
	carrier *tapCarrier, inChild bool, ok bool) {
	for round := range scope.rounds {
		if x, y, strategy, carrier, inChild, ok := colocatedTapRound(round, view, child, candidate, screen); ok && !round.cancelled() {
			*scope = *round
			return x, y, strategy, carrier, inChild, true
		}
	}
	return 0, 0, "", nil, false, false
}

func colocatedTapRound(scope *tapScope, view *tapPublicView,
	child, candidate *protocol.Node, screen device.Rect) (x, y int, strategy string,
	carrier *tapCarrier, inChild bool, ok bool) {
	if scope == nil || view == nil || child == nil || candidate == nil || scope.base.Empty() {
		return 0, 0, "", nil, false, false
	}
	var childRect device.Rect
	if clipped, hasRect := publicNodeClippedRect(child, screen); hasRect {
		childRect = clipped
	} else if child.Bounds != nil {
		rect := rectFromBounds(child.Bounds)
		if rect.Width() > 0 && rect.Height() > 0 {
			childRect = rect
		}
	}
	if inter := childRect.Intersect(scope.base); !inter.Empty() {
		var owner *tapCarrier
		point, found := chooseTapCandidate(scope, inter, tapVisualCandidates(scope, childRect, inter),
			func(x, y int) bool {
				if !provesSubtreeTapPoint(scope, x, y) {
					return false
				}
				owner, _ = pointOwner(scope, x, y)
				return true
			},
			func(x, y int) bool { return provesGuidancePointPassive(view, candidate, scope, x, y) },
			func(x, y int) bool { return len(scope.externalOwners(view, x, y)) == 0 })
		if found {
			strategy := tapModeBubbleColocated
			if point.strategy == tapModeResidualPatch {
				strategy = tapModeResidualPatch
			}
			return point.x, point.y, strategy, owner, true, true
		}
	}
	var candidateRaw *device.RawNode
	if candidateInfo := view.info[candidate]; candidateInfo != nil && candidateInfo.hasSource &&
		candidateInfo.rawIndex >= 0 && view.capture != nil &&
		candidateInfo.rawIndex < len(view.capture.Nodes) {
		candidateRaw = &view.capture.Nodes[candidateInfo.rawIndex]
	}
	if option, found := directTapRound(scope, view, candidateRaw); found {
		strategy := tapModeBubbleColocated
		if option.strategy == tapModeResidualPatch {
			strategy = tapModeResidualPatch
		}
		return option.x, option.y, strategy, option.carrier, false, true
	}
	return 0, 0, "", nil, false, false
}

func subtreeIntersectsRect(view *tapPublicView, root *protocol.Node, base device.Rect) bool {
	if root == nil || base.Empty() {
		return false
	}
	visited := make(map[*protocol.Node]struct{})
	stack := []*protocol.Node{root}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == nil {
			continue
		}
		if _, seen := visited[current]; seen {
			continue
		}
		visited[current] = struct{}{}
		if !current.Context && current.Bounds != nil {
			rect := rectFromBounds(current.Bounds)
			if rect.Width() > 0 && rect.Height() > 0 && !rect.Intersect(base).Empty() {
				return true
			}
		}
		for _, child := range view.children(current) {
			stack = append(stack, child)
		}
	}
	return false
}

func topLevelTapScopeBlockers(scope *tapScope, parent *protocol.Node) []*protocol.Node {
	if scope == nil || parent == nil || scope.base.Empty() {
		return nil
	}
	var blockers []*protocol.Node
	visited := make(map[*protocol.Node]struct{})
	visited[parent] = struct{}{}
	var walk func(node *protocol.Node)
	walk = func(node *protocol.Node) {
		if node == nil {
			return
		}
		if _, seen := visited[node]; seen {
			return
		}
		visited[node] = struct{}{}
		if isTouchInteractive(node) || node.Context {
			if subtreeIntersectsRect(scope.view, node, scope.base) {
				blockers = append(blockers, node)
			}
			return
		}
		for _, child := range scope.view.children(node) {
			walk(child)
		}
	}
	for _, child := range scope.view.children(parent) {
		walk(child)
	}
	return blockers
}

// findUniqueCoextensiveBlocker finds the only coextensive top-level blocker
// when it can perform action and all other blockers have small clipped bounds.
// Same-action coextensive delegation is independent of the bubble setting.
// If there are other blockers, callers must separately prove that the chosen
// point has no external interactive owner.
func findUniqueCoextensiveBlocker(scope *tapScope, view *tapPublicView,
	parent *protocol.Node, screen device.Rect, action protocol.Action,
	allowInitiallyDisabled bool) *protocol.Node {
	if scope == nil || view == nil || parent == nil {
		return nil
	}
	parentRect, ok := publicNodeClippedRect(parent, screen)
	if !ok {
		return nil
	}
	var delegate *protocol.Node
	for _, blocker := range topLevelTapScopeBlockers(scope, parent) {
		clipped, ok := publicNodeClippedRect(blocker, screen)
		if blocker.Context || !ok {
			return nil
		}
		if isCoextensiveRect(clipped, parentRect) {
			if delegate != nil {
				return nil
			}
			delegate = blocker
		} else if rectArea64(clipped) > rectArea64(parentRect)/(100/coextensiveMinorBlockerMaxPercent) {
			return nil
		}
	}
	if action == protocol.ActionText {
		if isValidTextPublicTarget(delegate) {
			return delegate
		}
	} else if validTapPublicTargetAllowed(delegate, action, allowInitiallyDisabled) {
		return delegate
	}
	return nil
}

// tapStaticPoint is a logical point probed by selection or diagnostics.
type tapStaticPoint struct {
	x, y int
}

type tapStaticPointFailure struct {
	kind       string
	owner      *protocol.Node
	ownerDepth int
	ownerOrder int
	related    []*protocol.Node
}

type tapStaticOwnerFact struct {
	depth int
	order int
}

// tapStaticDiagnosis is the bounded failure summary of the original fixed
// candidates. Node slices are deduplicated and ordered for unified candidate
// and blocking_refs construction.
type tapStaticDiagnosis struct {
	reason         string
	occludingNodes []*protocol.Node
	ambiguousNodes []*protocol.Node
	ownerNodes     []*protocol.Node
}

func tapPublicOrder(view *tapPublicView, node *protocol.Node) int {
	if view != nil && node != nil {
		if info := view.info[node]; info != nil {
			return info.order
		}
	}
	return int(^uint(0) >> 1)
}

// tapSubtreePointOwners replays the deepest-node rule of
// provesSubtreeTapPoint and also returns every tied deepest node in public
// preorder. The boolean is false when the walk cannot complete.
func tapSubtreePointOwners(scope *tapScope, x, y int) (*protocol.Node, []*protocol.Node, bool) {
	if scope == nil || scope.target == nil {
		return nil, nil, false
	}
	bestDepth, bestCount := -1, 0
	var best *protocol.Node
	var ties []*protocol.Node
	visited := map[*protocol.Node]bool{}
	var walk func(node *protocol.Node, depth int) bool
	walk = func(node *protocol.Node, depth int) bool {
		if node == nil || visited[node] || scope.interrupted(len(visited)) {
			return false
		}
		visited[node] = true
		if !node.Context && node.Role != protocol.RoleRoot && node.Bounds != nil {
			rect := rectFromBounds(node.Bounds)
			if rect.Width() > 0 && rect.Height() > 0 && rect.Contains(x, y) {
				switch {
				case depth > bestDepth:
					bestDepth, best, bestCount = depth, node, 1
					ties = []*protocol.Node{node}
				case depth == bestDepth:
					bestCount++
					ties = append(ties, node)
				}
			}
		}
		for _, child := range scope.view.children(node) {
			if !walk(child, depth+1) {
				return false
			}
		}
		return true
	}
	if !walk(scope.target, 0) {
		return best, ties, false
	}
	return best, ties, true
}

// wholeOwners replays resolvePoint and returns the tied deepest
// nodes for the ambiguity diagnosis.
func (scope *tapScope) wholeOwners(view *tapPublicView, x, y int) (*protocol.Node, []*protocol.Node, pointState) {
	if view == nil || view.tree == nil || view.tree.Root == nil {
		return nil, nil, pointNone
	}
	hits := scope.wholeHits(view, x, y)
	switch len(hits) {
	case 0:
		return nil, nil, pointNone
	case 1:
		return hits[0], nil, pointUnique
	default:
		return nil, hits, pointAmbiguous
	}
}

// classifyTapStaticPoint replays the original predicate short-circuit order:
// blocking first, then the subtree deepest-node rule, then, for a lifted
// bubble target, the whole-tree ownership rule.
func classifyTapStaticPoint(view *tapPublicView, scope *tapScope,
	object *protocol.Node, bubble bool, x, y int) tapStaticPointFailure {
	if object == nil || scope == nil {
		return tapStaticPointFailure{kind: tapStaticReasonAmbiguous}
	}
	if owner, ownerDepth, ownerOrder := tapBlockingOwnerAt(scope, x, y); owner != nil {
		return tapStaticPointFailure{
			kind: tapStaticReasonBlocked, owner: owner,
			ownerDepth: ownerDepth, ownerOrder: ownerOrder,
		}
	}
	best, ties, ok := tapSubtreePointOwners(scope, x, y)
	if !ok || best == nil || len(ties) != 1 {
		if len(ties) > 1 && provesSubtreeTapPointPassive(scope, x, y) {
			if _, wholeTies, state := scope.wholeOwners(view, x, y); state == pointAmbiguous {
				ties = wholeTies
			}
		}
		return tapStaticPointFailure{kind: tapStaticReasonAmbiguous, related: ties}
	}
	if best != object && scope.carrierByNode[best] == nil {
		return tapStaticPointFailure{kind: tapStaticReasonAmbiguous, related: ties}
	}
	if !bubble {
		return tapStaticPointFailure{}
	}
	hit, wholeTies, state := scope.wholeOwners(view, x, y)
	switch state {
	case pointAmbiguous:
		return tapStaticPointFailure{kind: tapStaticReasonAmbiguous, related: wholeTies}
	case pointNone:
		return tapStaticPointFailure{kind: tapStaticReasonAmbiguous}
	}
	if hit == nil {
		return tapStaticPointFailure{kind: tapStaticReasonAmbiguous}
	}
	if info := view.info[hit]; info == nil || !info.hasSource {
		return tapStaticPointFailure{kind: tapStaticReasonAmbiguous}
	}
	if hit != object {
		carrier := scope.carrierByNode[hit]
		if carrier == nil || carrier.node != hit {
			return tapStaticPointFailure{
				kind: tapStaticReasonOwnerMismatch, related: []*protocol.Node{hit},
			}
		}
	}
	if external := scope.externalOwners(view, x, y); len(external) > 0 {
		return tapStaticPointFailure{
			kind: tapStaticReasonOwnerMismatch, related: external,
		}
	}
	return tapStaticPointFailure{}
}

// tapStaticCandidatePoints replays the fixed direct-target samples for the
// existing static failure classification.
func tapStaticCandidatePoints(scope *tapScope, raw *device.RawNode) []tapStaticPoint {
	var points []tapStaticPoint
	for _, candidate := range enumerateTapCandidates(scope, raw) {
		points = append(points, tapStaticPoint{x: candidate.x, y: candidate.y})
	}
	return points
}

// tapStaticBubbleCandidatePoints replays the child center (including its clip
// visual-region points and, when no competing control overlaps cClip, the
// ancestor's 4-tier candidate sequence.
func tapStaticBubbleCandidatePoints(scope *tapScope, view *tapPublicView,
	ancestor, child *protocol.Node) []tapStaticPoint {
	var points []tapStaticPoint
	if scope == nil || view == nil || ancestor == nil || child == nil {
		return points
	}
	var childRect device.Rect
	if child.Bounds != nil {
		rect := rectFromBounds(child.Bounds)
		if rect.Width() > 0 && rect.Height() > 0 {
			childRect = rect
		}
	}
	cClip := childRect.Intersect(scope.base)
	if cClip.Empty() {
		return points
	}
	points = append(points, tapVisualRegionPoints(scope, childRect, cClip)...)
	if hasCompetingControlOverlap(view, scope, ancestor, cClip) {
		return points
	}
	var ancestorRaw *device.RawNode
	if ancestorInfo := view.info[ancestor]; ancestorInfo != nil && ancestorInfo.hasSource &&
		ancestorInfo.rawIndex >= 0 && view.capture != nil &&
		ancestorInfo.rawIndex < len(view.capture.Nodes) {
		ancestorRaw = &view.capture.Nodes[ancestorInfo.rawIndex]
	}
	for _, candidate := range enumerateTapCandidates(scope, ancestorRaw) {
		points = append(points, tapStaticPoint{x: candidate.x, y: candidate.y})
	}
	return points
}

// tapFiveSixths returns floor(5*width/6) without computing 5*width.
func tapFiveSixths(width int) int {
	quotient, remainder := width/6, width%6
	result := quotient*5 + remainder
	if remainder > 0 {
		result--
	}
	return result
}

// tapStaticGridPoints returns the fixed 3x3 probe over the half-open scope
// base, y outer and x inner. Duplicate coordinates are removed.
func tapStaticGridPoints(base device.Rect) []tapStaticPoint {
	width, height := base.Width(), base.Height()
	if width <= 0 || height <= 0 {
		return nil
	}
	xs := [3]int{base.Left + width/6, base.Left + width/2, base.Left + tapFiveSixths(width)}
	ys := [3]int{base.Top + height/6, base.Top + height/2, base.Top + tapFiveSixths(height)}
	var points []tapStaticPoint
	seen := map[[2]int]bool{}
	for _, y := range ys {
		for _, x := range xs {
			key := [2]int{x, y}
			if seen[key] {
				continue
			}
			seen[key] = true
			points = append(points, tapStaticPoint{x: x, y: y})
		}
	}
	return points
}

func tapStaticOrderedRefs(view *tapPublicView, orders map[string]int) []string {
	refs := make([]string, 0, len(orders))
	for ref := range orders {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool {
		if orders[refs[i]] != orders[refs[j]] {
			return orders[refs[i]] < orders[refs[j]]
		}
		return refs[i] < refs[j]
	})
	if len(refs) > 3 {
		refs = refs[:3]
	}
	return refs
}

func tapStaticOccludingRefs(view *tapPublicView,
	facts map[string]tapStaticOwnerFact) []string {
	refs := make([]string, 0, len(facts))
	for ref := range facts {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool {
		left, right := facts[refs[i]], facts[refs[j]]
		if left.depth != right.depth {
			return left.depth > right.depth
		}
		if left.order != right.order {
			return left.order < right.order
		}
		return refs[i] < refs[j]
	})
	if len(refs) > 3 {
		refs = refs[:3]
	}
	return refs
}

// tapSuggestStaticPoint probes at most nine new grid points. A point is
func tapStaticOrderedNodes(nodes map[string]*protocol.Node, orders map[string]int) []*protocol.Node {
	refs := make([]string, 0, len(nodes))
	for ref := range nodes {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(left, right int) bool {
		if orders[refs[left]] != orders[refs[right]] {
			return orders[refs[left]] < orders[refs[right]]
		}
		return refs[left] < refs[right]
	})
	out := make([]*protocol.Node, 0, len(refs))
	for _, ref := range refs {
		out = append(out, nodes[ref])
	}
	return out
}

func tapStaticOccludingNodes(nodes map[string]*protocol.Node,
	facts map[string]tapStaticOwnerFact) []*protocol.Node {
	refs := make([]string, 0, len(nodes))
	for ref := range nodes {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(left, right int) bool {
		leftFact, rightFact := facts[refs[left]], facts[refs[right]]
		if leftFact.depth != rightFact.depth {
			return leftFact.depth > rightFact.depth
		}
		if leftFact.order != rightFact.order {
			return leftFact.order < rightFact.order
		}
		return refs[left] < refs[right]
	})
	out := make([]*protocol.Node, 0, len(refs))
	for _, ref := range refs {
		out = append(out, nodes[ref])
	}
	return out
}

func diagnoseTapStaticFailure(view *tapPublicView, scope *tapScope,
	object *protocol.Node, bubble bool, original []tapStaticPoint) *tapStaticDiagnosis {
	occluding := map[string]tapStaticOwnerFact{}
	occludingByRef := map[string]*protocol.Node{}
	ambiguous := map[string]int{}
	ambiguousByRef := map[string]*protocol.Node{}
	owners := map[string]int{}
	ownersByRef := map[string]*protocol.Node{}
	categories := map[string]bool{}
	for _, point := range original {
		failure := classifyTapStaticPoint(view, scope, object, bubble, point.x, point.y)
		if failure.kind == "" {
			continue
		}
		categories[failure.kind] = true
		switch failure.kind {
		case tapStaticReasonBlocked:
			if failure.owner == nil || failure.owner.Ref == "" {
				continue
			}
			previous, exists := occluding[failure.owner.Ref]
			if !exists || failure.ownerDepth > previous.depth ||
				(failure.ownerDepth == previous.depth && failure.ownerOrder < previous.order) {
				occluding[failure.owner.Ref] = tapStaticOwnerFact{
					depth: failure.ownerDepth, order: failure.ownerOrder,
				}
				occludingByRef[failure.owner.Ref] = failure.owner
			}
		case tapStaticReasonAmbiguous:
			for _, node := range failure.related {
				if node == nil || node.Ref == "" {
					continue
				}
				ambiguous[node.Ref] = tapPublicOrder(view, node)
				ambiguousByRef[node.Ref] = node
			}
		case tapStaticReasonOwnerMismatch:
			for _, node := range failure.related {
				if node == nil || node.Ref == "" {
					continue
				}
				owners[node.Ref] = tapPublicOrder(view, node)
				ownersByRef[node.Ref] = node
			}
		}
	}
	reason := ""
	for kind := range categories {
		if reason == "" {
			reason = kind
			continue
		}
		reason = tapStaticReasonMixed
		break
	}
	if reason == "" {
		// The healthy scope always classifies at least one original candidate.
		// Keep the closed enum and do not invent a success for this path.
		reason = tapStaticReasonMixed
	}
	return &tapStaticDiagnosis{
		reason:         reason,
		occludingNodes: tapStaticOccludingNodes(occludingByRef, occluding),
		ambiguousNodes: tapStaticOrderedNodes(ambiguousByRef, ambiguous),
		ownerNodes:     tapStaticOrderedNodes(ownersByRef, owners),
	}
}

func tapStaticScopeNoun(scope string) string {
	if scope == tapStaticScopeAncestor {
		return "提升祖先"
	}
	return "目标节点"
}

func tapStaticActionLabel(action protocol.Action) string {
	switch action {
	case protocol.ActionTap:
		return "点击"
	case protocol.ActionLongPress:
		return "长按"
	case protocol.ActionText:
		return "文本输入"
	case protocol.ActionSwipe:
		return "滑动"
	}
	return string(action)
}

// tapPublicActions returns the complete public action list in the fixed
// tap/long_press/text/swipe order, deduplicated and never nil.
func tapPublicActions(node *protocol.Node) []string {
	actions := make([]string, 0, 4)
	if node == nil {
		return actions
	}
	for _, action := range []protocol.Action{
		protocol.ActionTap, protocol.ActionLongPress,
		protocol.ActionText, protocol.ActionSwipe,
	} {
		if hasAction(node, action) {
			actions = append(actions, string(action))
		}
	}
	return actions
}

func tapActionsText(actions []string) string {
	if len(actions) == 0 {
		return "无"
	}
	labels := make([]string, 0, len(actions))
	for _, action := range actions {
		labels = append(labels, tapStaticActionLabel(protocol.Action(action)))
	}
	result := ""
	for index, label := range labels {
		if index > 0 {
			result += "、"
		}
		result += label
	}
	return result
}

func newTapInvalidTargetError(reason, scope, scopeRef string) *protocol.APIError {
	message := tapStaticScopeNoun(scope) + "没有可用几何"
	switch reason {
	case tapStaticReasonRoot:
		message = "root 节点不能作为操作目标"
	case tapStaticReasonContext:
		message = "context 节点不能作为操作目标"
	}
	apiErr := protocol.NewError(422, protocol.CodeInvalidTarget, message).
		WithDetail("reason", reason).
		WithDetail("scope", scope).
		WithDetail("scope_ref", scopeRef)
	if scope == tapStaticScopeAncestor && scopeRef != "" {
		apiErr.WithDetail("ancestor_ref", scopeRef)
	}
	return apiErr
}

func newTapStaticUnsupportedError(reason string, action protocol.Action,
	scope, scopeRef string, targetActions, ancestorActions []string,
	ancestorRef string) *protocol.APIError {
	message := "目标节点不含点击、长按或文本输入能力"
	switch reason {
	case tapStaticReasonTargetHasOtherAction:
		message = fmt.Sprintf("目标节点不支持%s，公开动作：%s",
			tapStaticActionLabel(action), tapActionsText(targetActions))
	case tapStaticReasonAncestorMissingAction:
		message = fmt.Sprintf("最近的交互祖先不支持%s，公开动作：%s",
			tapStaticActionLabel(action), tapActionsText(ancestorActions))
	case tapStaticReasonAncestorInvalid:
		message = "最近的交互祖先不可用"
	case tapStaticReasonNoInteractiveAncestor:
		message = "没有可提升的交互祖先"
	}
	apiErr := protocol.NewError(422, protocol.CodeNodeUnsupported, message).
		WithDetail("reason", reason).
		WithDetail("scope", scope).
		WithDetail("scope_ref", scopeRef).
		WithDetail("target_actions", targetActions)
	if ancestorRef != "" {
		apiErr.WithDetail("ancestor_ref", ancestorRef)
	}
	if ancestorActions != nil {
		apiErr.WithDetail("ancestor_actions", ancestorActions)
	}
	return apiErr
}

// attachStaticTargetCenter records the objective center of the original target
// on the no_interactive_ancestor static rejection. The value is the truncated
// midpoint (x, y) of the target's screen-clipped rectangle, computed by
// publicNodeClippedRect and tapSafeCenter in the same planner, so it is always
// an on-screen integer pair. It states geometry only: it is not a safe point, it
// does not prove any business response, and no other static reason may carry it.
// A target whose clipped rectangle has no positive area has no center, and the
// key must be omitted entirely rather than written as null or [0, 0].
func attachStaticTargetCenter(apiErr *protocol.APIError, centerX, centerY int,
	hasCenter bool) {
	if apiErr == nil || !hasCenter {
		return
	}
	apiErr.WithDetail("target_center", []int{centerX, centerY})
}

func newTapNoSafePointError(action protocol.Action, scope, scopeRef,
	ancestorRef, reason string) *protocol.APIError {
	if reason == "" {
		reason = tapStaticReasonMixed
	}
	suffix := "存在多类失败"
	switch reason {
	case tapStaticReasonBlocked:
		suffix = "候选点均受阻塞"
	case tapStaticReasonAmbiguous:
		suffix = "候选点均有归属歧义"
	case tapStaticReasonOwnerMismatch:
		suffix = "候选点归属不符"
	case staticReasonColocatedAmbiguous:
		message := fmt.Sprintf("目标位置存在多个可%s的共位候选，无法唯一确定落点",
			tapStaticActionLabel(action)) + noSafeCandidateSuffix
		apiErr := protocol.NewError(422, protocol.CodeNoSafePoint, message).
			WithDetail("reason", reason).
			WithDetail("scope", scope).
			WithDetail("scope_ref", scopeRef)
		if ancestorRef != "" {
			apiErr.WithDetail("ancestor_ref", ancestorRef)
		}
		return apiErr
	}
	message := fmt.Sprintf("未能从%s的固定候选中证明%s落点：%s",
		tapStaticScopeNoun(scope), tapStaticActionLabel(action), suffix) + noSafeCandidateSuffix
	apiErr := protocol.NewError(422, protocol.CodeNoSafePoint, message).
		WithDetail("reason", reason).
		WithDetail("scope", scope).
		WithDetail("scope_ref", scopeRef)
	if ancestorRef != "" {
		apiErr.WithDetail("ancestor_ref", ancestorRef)
	}
	return apiErr
}

func pointDistSq64(x1, y1, x2, y2 int) int64 {
	dx := int64(x1) - int64(x2)
	dy := int64(y1) - int64(y2)
	return dx*dx + dy*dy
}

func nearestActionableTapAncestor(view *tapPublicView, target *protocol.Node,
	action protocol.Action) *protocol.Node {
	if view == nil || target == nil {
		return nil
	}
	info := view.info[target]
	if info == nil {
		return nil
	}
	visited := make(map[*protocol.Node]struct{})
	for parent := info.parent; parent != nil; {
		if _, seen := visited[parent]; seen {
			return nil
		}
		visited[parent] = struct{}{}
		parentInfo := view.info[parent]
		if parentInfo == nil || parent.Role == protocol.RoleRoot {
			return nil
		}
		if !parent.Context && validTapPublicTarget(parent, action) {
			return parent
		}
		parent = parentInfo.parent
	}
	return nil
}

func isValidTextPublicTarget(node *protocol.Node) bool {
	if node == nil || node.Context || node.Role != protocol.RoleInput {
		return false
	}
	if node.Bounds == nil || node.Bounds.Width() <= 0 || node.Bounds.Height() <= 0 {
		return false
	}
	if node.Enabled != nil && !*node.Enabled {
		return false
	}
	if node.Protected == nil || *node.Protected {
		return false
	}
	return hasAction(node, protocol.ActionText)
}

func collectTapFallbackCandidates(view *tapPublicView, target *protocol.Node,
	action protocol.Action, screen device.Rect, includeAncestor bool) []candidateEntry {
	if view == nil || target == nil || screen.Empty() {
		return nil
	}
	var entries []candidateEntry
	if includeAncestor {
		if ancestor := nearestActionableTapAncestor(view, target, action); ancestor != nil {
			entries = append(entries, candidateEntry{
				node:     ancestor,
				relation: candidateRelationAncestor,
			})
		}
	}
	targetRect, hasTargetRect := publicNodeClippedRect(target, screen)
	centerX, centerY, hasCenter := tapSafeCenter(targetRect)
	type scored struct {
		node           *protocol.Node
		relation       string
		containsCenter bool
		overlapArea    int64
		area           int64
		order          int
	}
	var nearby []scored
	for _, node := range view.nodes {
		if node == nil || node == target || !validTapPublicTarget(node, action) {
			continue
		}
		if isPublicAncestor(view, node, target) {
			continue
		}
		clipped, ok := publicNodeClippedRect(node, screen)
		if !ok {
			continue
		}
		isChild := isPublicAncestor(view, target, node)
		var overlapArea int64
		contains := false
		if hasTargetRect {
			inter := clipped.Intersect(targetRect)
			if inter.Empty() {
				continue
			}
			overlapArea = rectArea64(inter)
			contains = hasCenter && clipped.Contains(centerX, centerY)
		} else if !isChild {
			continue
		}
		relation := candidateRelationOverlapping
		if isChild {
			relation = candidateRelationChild
		}
		nearby = append(nearby, scored{
			node:           node,
			relation:       relation,
			containsCenter: contains,
			overlapArea:    overlapArea,
			area:           rectArea64(clipped),
			order:          tapPublicOrder(view, node),
		})
	}
	sort.Slice(nearby, func(left, right int) bool {
		if nearby[left].containsCenter != nearby[right].containsCenter {
			return nearby[left].containsCenter
		}
		if nearby[left].overlapArea != nearby[right].overlapArea {
			return nearby[left].overlapArea > nearby[right].overlapArea
		}
		if nearby[left].area != nearby[right].area {
			return nearby[left].area < nearby[right].area
		}
		return nearby[left].order < nearby[right].order
	})
	for _, item := range nearby {
		entries = append(entries, candidateEntry{
			node:     item.node,
			relation: item.relation,
		})
	}
	return entries
}

func collectTextFallbackCandidates(view *tapPublicView, target *protocol.Node,
	screen device.Rect) []candidateEntry {
	if view == nil || target == nil || screen.Empty() {
		return nil
	}
	var entries []candidateEntry
	if info := view.info[target]; info != nil {
		visited := make(map[*protocol.Node]struct{})
		for parent := info.parent; parent != nil; {
			if _, seen := visited[parent]; seen {
				break
			}
			visited[parent] = struct{}{}
			parentInfo := view.info[parent]
			if parentInfo == nil || parent.Role == protocol.RoleRoot {
				break
			}
			if isValidTextPublicTarget(parent) {
				entries = append(entries, candidateEntry{
					node:     parent,
					relation: candidateRelationAncestor,
				})
				break
			}
			parent = parentInfo.parent
		}
	}
	targetRect, hasTargetRect := publicNodeClippedRect(target, screen)
	centerX, centerY, hasCenter := tapSafeCenter(targetRect)
	type scored struct {
		node           *protocol.Node
		relation       string
		containsCenter bool
		overlapArea    int64
		area           int64
		order          int
	}
	var nearby []scored
	for _, node := range view.nodes {
		if node == nil || node == target || !isValidTextPublicTarget(node) {
			continue
		}
		if isPublicAncestor(view, node, target) {
			continue
		}
		clipped, ok := publicNodeClippedRect(node, screen)
		if !ok {
			continue
		}
		isChild := isPublicAncestor(view, target, node)
		var overlapArea int64
		contains := false
		if hasTargetRect {
			inter := clipped.Intersect(targetRect)
			if inter.Empty() {
				continue
			}
			overlapArea = rectArea64(inter)
			contains = hasCenter && clipped.Contains(centerX, centerY)
		} else if !isChild {
			continue
		}
		relation := candidateRelationOverlapping
		if isChild {
			relation = candidateRelationChild
		}
		nearby = append(nearby, scored{
			node:           node,
			relation:       relation,
			containsCenter: contains,
			overlapArea:    overlapArea,
			area:           rectArea64(clipped),
			order:          tapPublicOrder(view, node),
		})
	}
	sort.Slice(nearby, func(left, right int) bool {
		if nearby[left].containsCenter != nearby[right].containsCenter {
			return nearby[left].containsCenter
		}
		if nearby[left].overlapArea != nearby[right].overlapArea {
			return nearby[left].overlapArea > nearby[right].overlapArea
		}
		if nearby[left].area != nearby[right].area {
			return nearby[left].area < nearby[right].area
		}
		return nearby[left].order < nearby[right].order
	})
	for _, item := range nearby {
		entries = append(entries, candidateEntry{
			node:     item.node,
			relation: item.relation,
		})
	}
	return entries
}

// directBlockingCandidate uses the editable-input gate for text candidates and
// the ordinary public action gate for tap and long_press candidates.
func directBlockingCandidate(node *protocol.Node, action protocol.Action) bool {
	if action == protocol.ActionText {
		return isValidTextPublicTarget(node)
	}
	return validTapPublicTarget(node, action)
}

func collectDirectBlockingDiagnostics(view *tapPublicView, target *protocol.Node,
	action protocol.Action, screen device.Rect, diagnosis *tapStaticDiagnosis) ([]candidateEntry, []string) {
	if view == nil || target == nil || diagnosis == nil {
		return nil, nil
	}
	targetRect, _ := publicNodeClippedRect(target, screen)
	targetCenterX, targetCenterY, hasCenter := tapSafeCenter(targetRect)
	type scoredChild struct {
		node  *protocol.Node
		dist2 int64
		area  int64
		order int
	}
	var childCandidates []scoredChild
	var blockingRefs []string
	seenCandidate := map[string]struct{}{}
	for _, owner := range diagnosis.occludingNodes {
		if owner == nil || owner.Ref == "" || owner == target {
			continue
		}
		if directBlockingCandidate(owner, action) {
			if _, dup := seenCandidate[owner.Ref]; dup {
				continue
			}
			clipped, ok := publicNodeClippedRect(owner, screen)
			if !ok {
				blockingRefs = append(blockingRefs, owner.Ref)
				continue
			}
			seenCandidate[owner.Ref] = struct{}{}
			var dist2 int64
			if hasCenter {
				if ownerCenterX, ownerCenterY, ok := tapSafeCenter(clipped); ok {
					dist2 = pointDistSq64(ownerCenterX, ownerCenterY, targetCenterX, targetCenterY)
				}
			}
			childCandidates = append(childCandidates, scoredChild{
				node:  owner,
				dist2: dist2,
				area:  rectArea64(clipped),
				order: tapPublicOrder(view, owner),
			})
		} else {
			blockingRefs = append(blockingRefs, owner.Ref)
		}
	}
	sort.Slice(childCandidates, func(left, right int) bool {
		if childCandidates[left].dist2 != childCandidates[right].dist2 {
			return childCandidates[left].dist2 < childCandidates[right].dist2
		}
		if childCandidates[left].area != childCandidates[right].area {
			return childCandidates[left].area < childCandidates[right].area
		}
		return childCandidates[left].order < childCandidates[right].order
	})
	entries := make([]candidateEntry, 0, len(childCandidates))
	for _, item := range childCandidates {
		relation := candidateRelationChild
		if !isPublicAncestor(view, target, item.node) {
			relation = candidateRelationOverlapping
		}
		entries = append(entries, candidateEntry{
			node:     item.node,
			relation: relation,
		})
	}
	for _, node := range diagnosis.ambiguousNodes {
		if node == nil || node.Ref == "" || node == target {
			continue
		}
		if _, isCand := seenCandidate[node.Ref]; isCand {
			continue
		}
		if !directBlockingCandidate(node, action) {
			blockingRefs = append(blockingRefs, node.Ref)
		}
	}
	return entries, blockingRefs
}

func planCoextensiveTapChild(scope *tapScope, input *tapInput, screen device.Rect,
	action protocol.Action, parentOtherAction bool, started time.Time, options tapPlanOptions) *tapPlan {
	parent, view := input.target, input.view
	delegate := findUniqueCoextensiveBlocker(scope, view, parent, screen, action, options.allowInitiallyDisabled)
	delegateInput, ok := tapInputFromValidatedView(view, input.topology, delegate)
	if !ok {
		return nil
	}
	delegateScope, apiErr := collectTapScope(delegateInput)
	if apiErr != nil || !delegateScope.bindDelegate(view, scope) {
		return nil
	}
	plan, apiErr := chooseTapPlan(delegateScope, delegateInput, delegate, action, started)
	if apiErr != nil {
		return nil
	}
	if len(topLevelTapScopeBlockers(scope, parent)) > 1 &&
		len(delegateScope.externalOwners(view, plan.x, plan.y)) != 0 {
		return nil
	}
	plan.directRef = scope.direct
	plan.delegateResidual = plan.residual
	plan.strategy = tapModeCoextensiveChild
	plan.targetRef, plan.targetRaw = parent.Ref, input.targetRaw
	plan.delegateRaw = delegateInput.targetRaw
	plan.delegateParentOtherAction = parentOtherAction
	return plan
}

func (scope *tapScope) blockedTargetError(action protocol.Action, ref string) *protocol.APIError {
	err := newTapNoSafePointError(action, tapStaticScopeTarget, ref, "", tapStaticReasonBlocked)
	var refs []string
	for _, m := range scope.externalMasks() {
		if m.owner != nil {
			refs = append(refs, m.owner.Ref)
		}
	}
	attachStaticBlockingRefs(err, refs)
	return err
}

func planDirectTapRef(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, target *protocol.Node, action protocol.Action,
	allowCoextensiveChild bool, started time.Time, options tapPlanOptions) (*pointCheck, *scrollPlan, *tapPlan, *protocol.APIError) {
	input, apiErr := buildTapInput(obs, view, target)
	if apiErr != nil {
		return nil, nil, nil, apiErr
	}
	screen := screenRectFromDisplay(obs.Screen)
	scope, apiErr := collectTapScope(input)
	if apiErr != nil {
		if apiErr.HTTPStatus == 422 {
			plan := &tapPlan{
				strategy: tapModeRejected, action: string(action),
				targetRef: target.Ref, targetRaw: input.targetRaw,
				took: time.Since(started),
			}
			errOut := newTapInvalidTargetError(
				tapStaticReasonNoGeometry, tapStaticScopeTarget, target.Ref)
			if operation != nil && operation.Type == "text" {
				attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation,
					collectTextFallbackCandidates(view, target, screen)))
			} else {
				attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation,
					collectTapFallbackCandidates(view, target, action, screen, true)))
			}
			return nil, nil, plan, errOut
		}
		return nil, nil, nil, apiErr
	}
	direct := true
	if !scope.bindTouch(view, direct) {
		return nil, nil, nil, tapHierarchyError()
	}
	plan, ok := planBoundTap(scope, input, screen, action, allowCoextensiveChild, started, options)
	if ok {
		return nil, nil, plan, nil
	}
	if plan == nil {
		return nil, nil, nil, scope.blockedTargetError(action, target.Ref)
	}
	original := tapStaticCandidatePoints(scope, input.targetRaw)
	diagnosis := diagnoseTapStaticFailure(view, scope, target, false, original)
	plan.took = time.Since(started)
	errOut := newTapNoSafePointError(action, tapStaticScopeTarget, target.Ref, "", diagnosis.reason)
	entries, blockingRefs := collectDirectBlockingDiagnostics(view, target, action, screen, diagnosis)
	attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, entries))
	attachStaticBlockingRefs(errOut, blockingRefs)
	return nil, nil, plan, errOut
}

type bubbleStepAStatus int

const (
	bubbleStepANoAncestor bubbleStepAStatus = iota
	bubbleStepAAncestorInvalid
	bubbleStepAAncestorMissingAction
	bubbleStepAAncestorNoGeometry
	bubbleStepANoSafePoint
)

// innermostPublicNodes keeps the input order while dropping ancestors of
// any other node in the set. isPublicAncestor bounds each parent walk.
func innermostPublicNodes(view *tapPublicView, nodes []*protocol.Node) []*protocol.Node {
	inner := make([]*protocol.Node, 0, len(nodes))
	for _, node := range nodes {
		if !slices.ContainsFunc(nodes, func(other *protocol.Node) bool {
			return isPublicAncestor(view, node, other)
		}) {
			inner = append(inner, node)
		}
	}
	return inner
}

func planBubbleOrColocated(obs *observationState, view *tapPublicView,
	operation *protocol.Operation, child *protocol.Node, action protocol.Action,
	started time.Time, options tapPlanOptions) (*tapPlan, *protocol.APIError) {
	if obs == nil || view == nil || child == nil {
		return nil, tapHierarchyError()
	}
	screen := screenRectFromDisplay(obs.Screen)
	targetActions := tapPublicActions(child)

	ancestor := nearestInteractiveAncestor(view, child)
	status := bubbleStepANoAncestor
	var ancestorScope *tapScope
	if ancestor != nil {
		if (!options.allowInitiallyDisabled &&
			ancestor.Enabled != nil && !*ancestor.Enabled) ||
			ancestor.Bounds == nil || ancestor.Bounds.Width() <= 0 || ancestor.Bounds.Height() <= 0 {
			status = bubbleStepAAncestorInvalid
		} else if !hasAction(ancestor, action) {
			status = bubbleStepAAncestorMissingAction
		} else {
			ancestorInput, apiErr := buildTapInput(obs, view, ancestor)
			if apiErr != nil {
				if apiErr.Code == protocol.CodeHierarchyFailed ||
					apiErr.Code == protocol.CodeNodeNotFound {
					return nil, apiErr
				}
				status = bubbleStepAAncestorNoGeometry
			} else {
				childInfo := view.info[child]
				if childInfo == nil || !childInfo.hasSource || childInfo.rawIndex < 0 ||
					childInfo.rawIndex >= len(view.capture.Nodes) {
					return nil, tapTargetSourceMissing()
				}
				scope, scopeErr := collectTapScope(ancestorInput)
				if scopeErr != nil {
					if scopeErr.Code == protocol.CodeHierarchyFailed {
						return nil, scopeErr
					}
					status = bubbleStepAAncestorNoGeometry
				} else {
					if !scope.bindTouch(view, false) {
						return nil, tapHierarchyError()
					}
					ancestorScope = scope
					if x, y, strategy, carrier, ok := chooseBubbleTapPoint(
						scope, view, ancestor, child); ok {
						plan := &tapPlan{
							x:                 x,
							y:                 y,
							strategy:          strategy,
							residual:          strategy == tapModeResidualPatch,
							action:            string(action),
							targetRef:         child.Ref,
							targetRaw:         &view.capture.Nodes[childInfo.rawIndex],
							bubbleAncestorRef: ancestor.Ref,
							bubbleAncestorRaw: ancestorInput.targetRaw,
							took:              time.Since(started),
						}
						if carrier != nil {
							plan.carrierRef = carrier.node.Ref
							plan.carrierRaw = carrier.raw
						}
						scope.stampTapPlan(plan)
						return plan, nil
					}
					status = bubbleStepANoSafePoint
				}
			}
		}
	}

	// Step B: co-located local clickable control absorption.
	type colocatedMatch struct {
		node           *protocol.Node
		input          *tapInput
		inChild        bool
		clipped        device.Rect
		containsCenter bool
		overlapArea    int64
		area           int64
		order          int
	}
	var matched []colocatedMatch
	childRect, hasChildRect := publicNodeClippedRect(child, screen)
	centerX, centerY, hasCenter := tapSafeCenter(childRect)
	// A foreground control covering the ancestor's visual anchor is an
	// obstruction, not an alternative binding for the same label.
	coveredAnchor := false
	if ancestorScope != nil {
		clip := childRect.Intersect(ancestorScope.base)
		coveredAnchor = ancestorScope.windowClipped && clip.Empty()
		for i, mask := range ancestorScope.externalMasks() {
			if ancestorScope.interrupted(i) {
				return nil, stoppedActRevalidation()
			}
			if !mask.rect.Intersect(clip).Empty() {
				coveredAnchor = true
				break
			}
		}
	}
	if topology, ok := ensureTapViewTopology(obs, view); ok && hasChildRect {
		for i, node := range view.nodes {
			if i%64 == 0 && view.planningCancelled() {
				return nil, stoppedActRevalidation()
			}
			if node == nil || node == child ||
				!validTapPublicTargetAllowed(node, action, options.allowInitiallyDisabled) {
				continue
			}
			if coveredAnchor && !isPublicAncestor(view, ancestor, node) {
				continue
			}
			if !colocatedMatchGuard(view, child, node, screen) {
				continue
			}
			candInput, ok := tapInputFromValidatedView(view, topology, node)
			if !ok {
				continue
			}
			candRect, _ := publicNodeClippedRect(node, screen)
			matched = append(matched, colocatedMatch{
				node:           node,
				input:          candInput,
				clipped:        candRect,
				containsCenter: hasCenter && candRect.Contains(centerX, centerY),
				overlapArea:    rectArea64(candRect.Intersect(childRect)),
				area:           rectArea64(candRect),
				order:          tapPublicOrder(view, node),
			})
		}
	}
	// Paint order cannot establish which of two buttons a label names.
	// Preserve the original eligibility and in-child tie break before
	// applying external layer masks to the single selected binding.
	if len(matched) > 1 {
		eligible := matched[:0]
		for _, candidate := range matched {
			if view.planningCancelled() {
				return nil, stoppedActRevalidation()
			}
			scope, err := collectTapScope(candidate.input)
			if err != nil {
				continue
			}
			_, _, _, _, inside, ok := colocatedTapRound(scope, view, child, candidate.node, screen)
			if ok {
				candidate.inChild = inside
				eligible = append(eligible, candidate)
			}
		}
		matched = eligible
	}
	folded := make([]colocatedMatch, 0, len(matched))
	for idx, candidate := range matched {
		superseded := false
		for otherIdx, other := range matched {
			if otherIdx%64 == 0 && view.planningCancelled() {
				return nil, stoppedActRevalidation()
			}
			if idx == otherIdx {
				continue
			}
			if isPublicAncestor(view, candidate.node, other.node) &&
				isCoextensiveRect(other.clipped, candidate.clipped) {
				superseded = true
				break
			}
		}
		if !superseded {
			folded = append(folded, candidate)
		}
	}

	buildColocatedPlan := func(chosen colocatedMatch) (*tapPlan, *protocol.APIError) {
		childInfo := view.info[child]
		if childInfo == nil || !childInfo.hasSource || childInfo.rawIndex < 0 ||
			childInfo.rawIndex >= len(view.capture.Nodes) {
			return nil, tapTargetSourceMissing()
		}
		scope, err := collectTapScope(chosen.input)
		if err != nil {
			return nil, nil
		}
		if !scope.bindTouch(view, false) {
			return nil, tapHierarchyError()
		}
		x, y, strategy, carrier, inside, ok := chooseColocatedTapPoint(scope, view, child, chosen.node, screen)
		if !ok {
			if !scope.windowClipped && len(scope.externalMasks()) == 0 {
				return nil, nil // Preserve Step A's original rejection.
			}
			return nil, scope.blockedTargetError(action, child.Ref)
		}
		plan := &tapPlan{
			x:                x,
			y:                y,
			strategy:         strategy,
			residual:         strategy == tapModeResidualPatch,
			action:           string(action),
			targetRef:        child.Ref,
			targetRaw:        &view.capture.Nodes[childInfo.rawIndex],
			colocatedRaw:     chosen.input.targetRaw,
			colocatedInChild: inside,
			took:             time.Since(started),
		}
		if carrier != nil {
			plan.carrierRef = carrier.node.Ref
			plan.carrierRaw = carrier.raw
		}
		scope.stampTapPlan(plan)
		return plan, nil
	}

	if len(folded) == 1 {
		if plan, err := buildColocatedPlan(folded[0]); plan != nil || err != nil {
			return plan, err
		}
	}
	if len(folded) >= 2 {
		var center, inChildCenter []*protocol.Node
		for _, candidate := range folded {
			if candidate.containsCenter {
				center = append(center, candidate.node)
				if candidate.inChild {
					inChildCenter = append(inChildCenter, candidate.node)
				}
			}
		}
		if len(inChildCenter) > 0 {
			center = inChildCenter
		}
		if inner := innermostPublicNodes(view, center); len(inner) == 1 {
			for _, candidate := range folded {
				if candidate.node == inner[0] {
					if plan, err := buildColocatedPlan(candidate); plan != nil || err != nil {
						return plan, err
					}
				}
			}
		}
		sort.Slice(folded, func(left, right int) bool {
			if folded[left].containsCenter != folded[right].containsCenter {
				return folded[left].containsCenter
			}
			if folded[left].overlapArea != folded[right].overlapArea {
				return folded[left].overlapArea > folded[right].overlapArea
			}
			if folded[left].area != folded[right].area {
				return folded[left].area < folded[right].area
			}
			return folded[left].order < folded[right].order
		})
		entries := make([]candidateEntry, 0, len(folded))
		for _, candidate := range folded {
			relation := candidateRelationOverlapping
			if isPublicAncestor(view, child, candidate.node) {
				relation = candidateRelationChild
			}
			entries = append(entries, candidateEntry{
				node:     candidate.node,
				relation: relation,
			})
		}
		errOut := newTapNoSafePointError(action, tapStaticScopeTarget, child.Ref, "",
			staticReasonColocatedAmbiguous)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, entries))
		return nil, errOut
	}

	// Step B found no match: report Step A failure with unified error details.
	fallback := collectTapFallbackCandidates(view, child, action, screen, false)
	switch status {
	case bubbleStepANoAncestor:
		errOut := newTapStaticUnsupportedError(tapStaticReasonNoInteractiveAncestor,
			action, tapStaticScopeTarget, child.Ref, targetActions, nil, "")
		// This is the one reason that states the objective clipped center of the
		// untouched target: Step B already computed it from the same screen-clipped
		// rectangle the tree delivers for a known rectangle. It stays pure
		// geometry, so it is never attached to a reason that already proved a
		// blocked, ambiguous or otherwise unsafe area.
		attachStaticTargetCenter(errOut, centerX, centerY, hasCenter)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, fallback))
		return nil, errOut
	case bubbleStepAAncestorInvalid:
		errOut := newTapStaticUnsupportedError(tapStaticReasonAncestorInvalid,
			action, tapStaticScopeAncestor, ancestor.Ref, targetActions,
			tapPublicActions(ancestor), ancestor.Ref)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, fallback))
		return nil, errOut
	case bubbleStepAAncestorMissingAction:
		errOut := newTapStaticUnsupportedError(tapStaticReasonAncestorMissingAction,
			action, tapStaticScopeAncestor, ancestor.Ref, targetActions,
			tapPublicActions(ancestor), ancestor.Ref)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, fallback))
		return nil, errOut
	case bubbleStepAAncestorNoGeometry:
		errOut := newTapInvalidTargetError(tapStaticReasonNoGeometry,
			tapStaticScopeAncestor, ancestor.Ref)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, fallback))
		return nil, errOut
	default:
		original := tapStaticBubbleCandidatePoints(ancestorScope, view, ancestor, child)
		diagnosis := diagnoseTapStaticFailure(view, ancestorScope, ancestor, true, original)
		errOut := newTapNoSafePointError(action, tapStaticScopeAncestor,
			ancestor.Ref, ancestor.Ref, diagnosis.reason)
		entries := append([]candidateEntry(nil), fallback...)
		var blockingRefs []string
		for _, owner := range diagnosis.occludingNodes {
			if owner == nil || owner.Ref == "" || owner == child || owner == ancestor {
				continue
			}
			if validTapPublicTarget(owner, action) {
				relation := candidateRelationOverlapping
				if isPublicAncestor(view, child, owner) || isPublicAncestor(view, ancestor, owner) {
					relation = candidateRelationChild
				}
				entries = append(entries, candidateEntry{node: owner, relation: relation})
			} else {
				blockingRefs = append(blockingRefs, owner.Ref)
			}
		}
		for _, owner := range diagnosis.ownerNodes {
			if owner == nil || owner.Ref == "" || owner == child || owner == ancestor {
				continue
			}
			if validTapPublicTarget(owner, action) {
				relation := candidateRelationOverlapping
				if isPublicAncestor(view, child, owner) {
					relation = candidateRelationChild
				}
				entries = append(entries, candidateEntry{node: owner, relation: relation})
			} else {
				blockingRefs = append(blockingRefs, owner.Ref)
			}
		}
		for _, node := range diagnosis.ambiguousNodes {
			if node == nil || node.Ref == "" || node == child || node == ancestor {
				continue
			}
			if !validTapPublicTarget(node, action) {
				blockingRefs = append(blockingRefs, node.Ref)
			}
		}
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, entries))
		attachStaticBlockingRefs(errOut, blockingRefs)
		return nil, errOut
	}
}

func staticTapRefCheck(obs *observationState, operation *protocol.Operation) (
	*pointCheck, *scrollPlan, *tapPlan, *protocol.APIError) {
	point, scroll, plan, apiErr := staticTapRefCheckWithOptions(obs, operation, tapPlanOptions{})
	// text.submit_ref shares the planner but cannot accept assume_action.
	if apiErr != nil && apiErr.Code == protocol.CodeNodeUnsupported &&
		apiErr.Details["reason"] == tapStaticReasonNoInteractiveAncestor {
		apiErr.Message += "。仅在有明确依据判断目标本身支持该动作时，才可保留原 ref，设置 assume_action=true 重试"
	}
	return point, scroll, plan, apiErr
}

// staticTapRefCheckWithOptions is the one static tap planner. The ordinary
// tap/long_press path passes the zero options; the text submit_ref planner
// passes allowInitiallyDisabled so a write-time disabled button can still be
// planned without changing any other gate.
func staticTapRefCheckWithOptions(obs *observationState, operation *protocol.Operation,
	options tapPlanOptions) (*pointCheck, *scrollPlan, *tapPlan, *protocol.APIError) {
	started := time.Now()
	view, apiErr := collectTapPublicView(obs)
	if apiErr != nil {
		return nil, nil, nil, apiErr
	}
	if _, apiErr := validateTapRawTopology(obs.Projection.Capture); apiErr != nil {
		return nil, nil, nil, apiErr
	}
	target := view.byRef[operation.Target.Ref]
	if target == nil {
		return nil, nil, nil, protocol.NewError(409, protocol.CodeNodeNotFound, "目标节点不存在")
	}
	action := protocol.ActionTap
	if operation.Type == "long_press" {
		action = protocol.ActionLongPress
	}
	if view.decorations[target.Ref] != nil {
		return nil, nil, nil, newTapStaticUnsupportedError(tapStaticReasonTargetMissingAction, action, tapStaticScopeTarget, target.Ref, nil, nil, "")
	}
	screen := screenRectFromDisplay(obs.Screen)
	if target.Role == protocol.RoleRoot {
		return nil, nil, nil, newTapInvalidTargetError(tapStaticReasonRoot,
			tapStaticScopeTarget, target.Ref)
	}
	if target.Context {
		return nil, nil, nil, newTapInvalidTargetError(tapStaticReasonContext,
			tapStaticScopeTarget, target.Ref)
	}
	if target.Bounds == nil || target.Bounds.Width() <= 0 || target.Bounds.Height() <= 0 {
		errOut := newTapInvalidTargetError(tapStaticReasonNoGeometry,
			tapStaticScopeTarget, target.Ref)
		entries := collectTapFallbackCandidates(view, target, action, screen, true)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, entries))
		return nil, nil, nil, errOut
	}
	if !options.allowInitiallyDisabled && target.Enabled != nil && !*target.Enabled {
		return nil, nil, nil, protocol.NewError(409, protocol.CodeNodeDisabled, "目标节点已禁用")
	}
	targetActions := tapPublicActions(target)
	missing := !hasAction(target, action)
	assumed := missing && operation.HasAssumeAction && operation.AssumeAction
	if missing && !assumed {
		if operation.EffectiveBubble() && !isTouchInteractive(target) {
			bubblePlan, bubbleErr := planBubbleOrColocated(obs, view, operation, target,
				action, started, options)
			return nil, nil, bubblePlan, bubbleErr
		}
		reason := tapStaticReasonTargetMissingAction
		if isTouchInteractive(target) {
			reason = tapStaticReasonTargetHasOtherAction
			if operation.EffectiveBubble() && !explicitlyDisabledPublic(target) {
				if input, err := buildTapInput(obs, view, target); err == nil {
					if scope, err := collectTapScope(input); err == nil && scope.bindTouch(view, false) {
						if plan := planCoextensiveTapChild(scope, input, screen, action, true, started, options); plan != nil {
							return nil, nil, plan, nil
						}
					}
				}
			}
		}
		errOut := newTapStaticUnsupportedError(reason, action, tapStaticScopeTarget,
			target.Ref, targetActions, nil, "")
		entries := collectTapFallbackCandidates(view, target, action, screen, true)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, entries))
		return nil, nil, nil, errOut
	}
	point, scroll, plan, err := planDirectTapRef(obs, view, operation, target, action, true, started, options)
	if err == nil && assumed {
		plan.actionAssumed = true
		plan.warnings = append(plan.warnings, protocol.WarningView{Code: "action_assumed", Refs: []string{target.Ref}})
	}
	return point, scroll, plan, err
}

// resolveEditableTextTarget finds a replacement only for a non-input ref.
// Each branch counts potential inputs before checking editability.
func resolveEditableTextTarget(obs *observationState, view *tapPublicView, target *protocol.Node,
	targetRect, screen device.Rect, started time.Time) *tapPlan {
	if target.Role == protocol.RoleInput {
		return nil
	}
	topology, ok := ensureTapViewTopology(obs, view)
	if !ok {
		return nil
	}
	tryFocus := func(node *protocol.Node) *tapPlan {
		if !isValidTextPublicTarget(node) {
			return nil
		}
		input, ok := tapInputFromValidatedView(view, topology, node)
		if !ok {
			return nil
		}
		scope, apiErr := collectTapScope(input)
		if apiErr != nil || !scope.bindTouch(view, true) {
			return nil
		}
		plan, ok := planBoundTap(scope, input, screen, protocol.ActionText, true, started, tapPlanOptions{})
		if ok {
			return plan
		}
		return nil
	}

	smallTarget := rectAreaLessThanPercent(targetRect, screen, 50)
	// D1a: wrapper. Context and root boundaries exclude their whole subtree.
	if smallTarget {
		var input *protocol.Node
		stack := append([]*protocol.Node(nil), target.Children...)
		for len(stack) > 0 {
			node := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if node.Context || node.Role == protocol.RoleRoot {
				continue
			}
			if node.Role == protocol.RoleInput {
				if input != nil {
					return nil // Ambiguous wrapper evidence also rules out external fallback.
				}
				input = node
			}
			stack = append(stack, node.Children...)
		}
		if input != nil {
			if rect, ok := publicNodeClippedRect(input, screen); ok && !rect.Intersect(targetRect).Empty() {
				if plan := tryFocus(input); plan != nil {
					return plan
				}
			}
			// The wrapper exposes exactly one input but it is not a usable text
			// target: never fall through to an unrelated co-located field.
			return nil
		}
	}
	if isTouchInteractive(target) {
		return nil
	}

	// D1b: a nearest interactive ancestor rules out binding to an unrelated
	// input, even when the ancestor cannot accept text or prove a focus point.
	if ancestor := nearestInteractiveAncestor(view, target); ancestor != nil {
		return tryFocus(ancestor)
	}

	// D1c: flat co-located layout. Descendants belong to D1a and a large
	// target must not absorb an unrelated floating input.
	if !smallTarget {
		return nil
	}
	var match *protocol.Node
	for _, node := range view.nodes {
		if node == target || node.Context || node.Role != protocol.RoleInput ||
			isPublicAncestor(view, node, target) || isPublicAncestor(view, target, node) ||
			!colocatedMatchGuard(view, target, node, screen) {
			continue
		}
		if match != nil {
			return nil
		}
		match = node
	}
	return tryFocus(match)
}

// staticTextRefCheck validates the requested ref, resolves eligible wrappers
// and placeholders, then plans a focus point using the text capability.
func staticTextRefCheck(obs *observationState, operation *protocol.Operation) (
	*pointCheck, *scrollPlan, *tapPlan, *protocol.APIError) {
	if operation == nil || operation.Type != "text" ||
		operation.Target == nil || !operation.Target.UseRef {
		return nil, nil, nil, protocol.Invalid("文字操作缺少 ref target")
	}
	started := time.Now()
	view, apiErr := collectTapPublicView(obs)
	if apiErr != nil {
		return nil, nil, nil, apiErr
	}
	if _, apiErr := validateTapRawTopology(obs.Projection.Capture); apiErr != nil {
		return nil, nil, nil, apiErr
	}
	target := view.byRef[operation.Target.Ref]
	if target == nil {
		return nil, nil, nil, protocol.NewError(409, protocol.CodeNodeNotFound, "目标节点不存在")
	}
	if view.decorations[target.Ref] != nil {
		return nil, nil, nil, staticTextError(textReasonTargetNotEditable)
	}
	screen := screenRectFromDisplay(obs.Screen)
	if target.Role == protocol.RoleRoot {
		return nil, nil, nil, newTapInvalidTargetError(tapStaticReasonRoot,
			tapStaticScopeTarget, target.Ref)
	}
	if target.Context {
		return nil, nil, nil, newTapInvalidTargetError(tapStaticReasonContext,
			tapStaticScopeTarget, target.Ref)
	}
	targetRect, hasGeometry := publicNodeClippedRect(target, screen)
	if !hasGeometry {
		errOut := newTapInvalidTargetError(tapStaticReasonNoGeometry,
			tapStaticScopeTarget, target.Ref)
		entries := collectTextFallbackCandidates(view, target, screen)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, entries))
		return nil, nil, nil, errOut
	}
	if target.Enabled != nil && !*target.Enabled {
		return nil, nil, nil, protocol.NewError(409, protocol.CodeNodeDisabled, "目标节点已禁用")
	}
	if target.Role != protocol.RoleInput || !hasAction(target, protocol.ActionText) {
		if plan := resolveEditableTextTarget(obs, view, target, targetRect, screen, started); plan != nil {
			return nil, nil, plan, nil
		}
		errOut := staticTextError(textReasonTargetNotEditable)
		entries := collectTextFallbackCandidates(view, target, screen)
		attachStaticCandidates(errOut, buildStaticCandidates(obs, view, operation, entries))
		return nil, nil, nil, errOut
	}
	if target.Protected == nil || *target.Protected {
		return nil, nil, nil, staticTextError(textReasonTargetProtected)
	}
	return planDirectTapRef(obs, view, operation, target, protocol.ActionText, true, started,
		tapPlanOptions{})
}
