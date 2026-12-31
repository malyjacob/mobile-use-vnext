package engine

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// ---------------------------------------------------------------- page builder

// rawNodeSpec describes one raw node of a synthetic page. Every node carries
// enough source evidence to be published; scrollable nodes become public
// scroll containers.
type rawNodeSpec struct {
	Parent int
	Bounds device.Rect
	// Raw is the optional unclipped source rectangle. When nil, RawBounds equals
	// Bounds, which keeps ordinary fixtures free of a second geometry.
	Raw        *device.Rect
	Class      string
	Text       string
	Desc       string
	ResourceID string
	Scrollable bool
	Clickable  bool
	Checkable  bool
	Focused    bool
	Selected   bool
	Disabled   bool
	Hidden     bool
}

// buildCapture builds one raw capture from specs. Spec 0 is the root.
func buildCapture(display device.Display, specs []rawNodeSpec) device.Capture {
	nodes := make([]device.RawNode, 0, len(specs))
	for index, spec := range specs {
		rawBounds := spec.Bounds
		if spec.Raw != nil {
			rawBounds = *spec.Raw
		}
		node := device.RawNode{
			Index: index, Parent: spec.Parent, DisplayID: display.ID,
			RawBounds: rawBounds, Bounds: spec.Bounds, Visible: !spec.Hidden,
			Package: "com.example", ClassName: spec.Class,
			Text: spec.Text, TextSet: spec.Text != "",
			Description: spec.Desc, DescSet: spec.Desc != "",
			ResourceID: spec.ResourceID, ResourceSet: spec.ResourceID != "",
			HasEnabled: true, Enabled: !spec.Disabled,
			HasScrollable: spec.Scrollable, Scrollable: spec.Scrollable,
			HasClickable: spec.Clickable, Clickable: spec.Clickable,
			HasCheckable: spec.Checkable, Checkable: spec.Checkable,
			HasFocused: spec.Focused, Focused: spec.Focused,
			HasSelected: spec.Selected, Selected: spec.Selected,
		}
		if spec.Parent >= 0 && spec.Parent < len(nodes) {
			nodes[spec.Parent].Children = append(nodes[spec.Parent].Children, index)
		}
		nodes = append(nodes, node)
	}
	return device.Capture{
		Display: display, Nodes: nodes, Root: 0,
		Foreground: device.Foreground{State: device.ForegroundPresent,
			Package: "com.example", TaskID: intPtr(42)},
		CapturedAt: time.Now(),
	}
}

func screenRect() device.Rect {
	return device.Rect{Left: 0, Top: 0, Right: 1080, Bottom: 2400}
}

// scrollPageSpecs is the ordinary controlled-scroll page: a full-screen scroll
// container with three text units wrapping content.
func scrollPageSpecs(container, content device.Rect) []rawNodeSpec {
	return []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: container, Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: content.Top, Right: 1080, Bottom: content.Top + 200},
			Class: "android.widget.TextView", Text: "alpha"},
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: content.Top + 300, Right: 1080, Bottom: content.Top + 500},
			Class: "android.widget.TextView", Text: "bravo"},
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: content.Top + 600, Right: 1080, Bottom: content.Top + 800},
			Class: "android.widget.TextView", Text: "charlie"},
	}
}

func scrollPageStep(specs []rawNodeSpec) captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		return buildCapture(display, specs), nil
	}
}

// scrollPageTree returns a capture step plus a mutable spec slice so a test can
// derive the "content moved" post frame from the same page.
func scrollPageSpecsMoved(base []rawNodeSpec, delta int) []rawNodeSpec {
	moved := make([]rawNodeSpec, len(base))
	for index, spec := range base {
		if index >= 2 {
			spec.Bounds.Top += delta
			spec.Bounds.Bottom += delta
		}
		moved[index] = spec
	}
	return moved
}

// ---------------------------------------------------------------- test helpers

func (h *harness) actP(t *testing.T, p, observationID string, operation protocol.Operation) *protocol.Result {
	t.Helper()
	result, apiErr := h.engine.Act(context.Background(), "agent", p, &protocol.ActRequest{
		Reference: observationID,
		Operation: operation,
	})
	if apiErr != nil {
		t.Fatalf("act %s rejected at admission: %v", operation.Type, apiErr)
	}
	return result
}

func findPublic(root *protocol.Node, match func(*protocol.Node) bool) *protocol.Node {
	if root == nil {
		return nil
	}
	if match(root) {
		return root
	}
	for _, child := range root.Children {
		if found := findPublic(child, match); found != nil {
			return found
		}
	}
	return nil
}

func scrollContainerRef(t *testing.T, h *harness) string {
	t.Helper()
	node := findRole(currentTree(t, h.engine).Root, protocol.RoleScroll)
	if node == nil {
		t.Fatal("synthetic page has no scroll container")
	}
	return node.Ref
}

func swipeCount(h *harness) int {
	h.device.mu.Lock()
	defer h.device.mu.Unlock()
	return len(h.device.swipes)
}

func swipeCalls(h *harness) []swipeCall {
	h.device.mu.Lock()
	defer h.device.mu.Unlock()
	return append([]swipeCall(nil), h.device.swipes...)
}

func requireNoEffect(t *testing.T, result *protocol.Result) {
	t.Helper()
	if result.Effect != nil {
		t.Fatalf("result carries effect %+v, want omitted", result.Effect)
	}
}

func requireEffect(t *testing.T, result *protocol.Result, state string) {
	t.Helper()
	if result.Effect == nil || result.Effect.State != state {
		t.Fatalf("effect = %+v, want %s", result.Effect, state)
	}
}

func requireScrollRejected(t *testing.T, h *harness, observationID string, operation protocol.Operation, code string) {
	t.Helper()
	captures := h.device.captureCount()
	swipes := swipeCount(h)
	result := h.actP(t, "", observationID, operation)
	requireNotExecuted(t, result, code)
	requireNoEffect(t, result)
	var want *protocol.Recovery
	switch code {
	case protocol.CodeNodeUnsupported, protocol.CodeInvalidTarget:
		want = protocol.RecoveryRevise(msgActScrollUnsupported)
	case protocol.CodeAmbiguousPoint:
		want = protocol.RecoveryRevise(msgActScrollAmbiguous)
	case protocol.CodeNoSafePoint, protocol.CodeNoSafeTrajectory:
		want = protocol.RecoveryRevise(msgActScrollNoRoom)
	case protocol.CodeNodeNotFound:
		want = protocol.RecoveryRevise(msgActNodeNotFoundStatic)
	case protocol.CodeNodeDisabled:
		want = protocol.RecoveryRevise(msgActNodeDisabled)
	case protocol.CodeInvalidCoordinates:
		want = protocol.RecoveryRevise(msgActInvalidCoords)
	case protocol.CodeInvalidRequest:
		want = nil
	default:
		t.Fatalf("unexpected static scroll rejection code %q in requireScrollRejected", code)
	}
	requireRecoveryEqual(t, result, want)
	if got := h.device.captureCount(); got != captures {
		t.Fatalf("static rejection performed %d new capture(s)", got-captures)
	}
	if got := swipeCount(h); got != swipes {
		t.Fatalf("static rejection performed %d swipe(s)", got-swipes)
	}
	if status := observationStatus(h, observationID); status != ObservationReady {
		t.Fatalf("static rejection left observation %q, want ready", status)
	}
}

// ---------------------------------------------------------------- static tests

func TestScrollRefContainerAcceptedAndDispatched(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})))
	start := h.startSession()
	container := scrollContainerRef(t, h)
	h.device.scriptCaptures(
		scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})),
		scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})),
	)

	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("scroll outcome = %s error %+v", result.Outcome, result.Error)
	}
	if result.Observation == nil || result.Observation.ID == "" {
		t.Fatalf("scroll published no post observation")
	}
	calls := swipeCalls(h)
	if len(calls) != 1 {
		t.Fatalf("swipe count = %d, want exactly one dispatched scroll", len(calls))
	}
	want := swipeCall{displayID: 12, x1: 540, y1: 1776, x2: 540, y2: 624, durationMS: 400}
	if calls[0] != want {
		t.Fatalf("swipe = %+v, want %+v", calls[0], want)
	}
	requireEffect(t, result, protocol.EffectNotObserved)
}

func TestScrollRejectsNonContainersWithoutClaim(t *testing.T) {
	h := newHarness(t)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: 1000, Right: 1080, Bottom: 1200},
			Class: "android.widget.TextView", Text: "alpha"},
		// A disabled scroll container is still published, but is not authorized.
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 1500, Right: 1080, Bottom: 2300},
			Class: "android.widget.ScrollView", Scrollable: true, Disabled: true},
		// A scroll container fully outside the display has no public bounds.
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 3000, Right: 1080, Bottom: 4000},
			Class: "android.widget.ScrollView", Scrollable: true},
		// A hidden wrapper is published as context and is not a container.
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 2000, Right: 1080, Bottom: 2100},
			Class: "android.widget.FrameLayout", Hidden: true},
		{Parent: 5, Bounds: device.Rect{Left: 0, Top: 2000, Right: 1080, Bottom: 2100},
			Class: "android.widget.TextView", Text: "context-child"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 2250, Right: 1080, Bottom: 2350},
			Class: "android.widget.TextView", Text: "orphan"},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()
	root := currentTree(t, h.engine).Root

	leaf := findPublic(root, func(node *protocol.Node) bool {
		return node.Role == protocol.RoleText && len(node.Label) > 0 && node.Label[0] == "orphan"
	})
	disabled := findPublic(root, func(node *protocol.Node) bool {
		return node.Role == protocol.RoleScroll && node.Enabled != nil && !*node.Enabled
	})
	noBounds := findPublic(root, func(node *protocol.Node) bool {
		return node.Role == protocol.RoleScroll && node.Bounds == nil
	})
	contextNode := findPublic(root, func(node *protocol.Node) bool { return node.Context })
	if leaf == nil || disabled == nil || noBounds == nil || contextNode == nil {
		t.Fatalf("fixture published nodes missing: leaf=%v disabled=%v noBounds=%v context=%v",
			leaf != nil, disabled != nil, noBounds != nil, contextNode != nil)
	}

	for name, operation := range map[string]protocol.Operation{
		"root": {Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: root.Ref},
			Direction: protocol.ScrollDirectionDown},
		"leaf": {Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: leaf.Ref},
			Direction: protocol.ScrollDirectionDown},
		"disabled": {Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: disabled.Ref},
			Direction: protocol.ScrollDirectionDown},
		"no_bounds": {Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: noBounds.Ref},
			Direction: protocol.ScrollDirectionDown},
		"context": {Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: contextNode.Ref},
			Direction: protocol.ScrollDirectionDown},
		"missing": {Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: "n9999"},
			Direction: protocol.ScrollDirectionDown},
	} {
		t.Run(name, func(t *testing.T) {
			code := protocol.CodeNodeUnsupported
			switch name {
			case "missing":
				code = protocol.CodeNodeNotFound
			case "disabled":
				code = protocol.CodeNodeDisabled
			case "root", "no_bounds", "context":
				code = protocol.CodeInvalidTarget
			}
			requireScrollRejected(t, h, start.Observation.ID, operation, code)
		})
	}
}

func TestScrollPointSameContainerCandidatesAccepted(t *testing.T) {
	h := newHarness(t)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		// Two overlapping same-depth content candidates inside one container.
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: 1000, Right: 1080, Bottom: 1200},
			Class: "android.widget.TextView", Text: "alpha"},
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: 1000, Right: 1080, Bottom: 1200},
			Class: "android.view.View", Text: "overlay-text"},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()

	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{X: 540, Y: 1100},
		Direction: protocol.ScrollDirectionDown,
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("point scroll outcome = %s error %+v", result.Outcome, result.Error)
	}
	if calls := swipeCalls(h); len(calls) != 1 {
		t.Fatalf("swipe count = %d, want one", len(calls))
	}
}

func TestScrollPointTwoScrollScopesAmbiguous(t *testing.T) {
	h := newHarness(t)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 0, Right: 1080, Bottom: 1600},
			Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 800, Right: 1080, Bottom: 2400},
			Class: "androidx.recyclerview.widget.RecyclerView", Scrollable: true},
		{Parent: 2, Bounds: device.Rect{Left: 0, Top: 1000, Right: 1080, Bottom: 1200},
			Class: "android.widget.TextView", Text: "alpha"},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()

	root := currentTree(t, h.engine).Root
	competing := tapPublicNode(root, protocol.RoleScroll, specs[2].Bounds).Ref
	h.device.scriptCaptures(scrollPageStep(specs), scrollPageStep(specs))
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{X: 540, Y: 1100},
		Direction: protocol.ScrollDirectionDown,
	})
	proposalRequireExecuted(t, result)
	proposalRequireSwipe(t, h, swipeCall{displayID: 12, x1: 540, y1: 783, x2: 540, y2: 15, durationMS: 400})
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "ambiguous_point" || len(result.Warnings[0].Refs) != 1 || result.Warnings[0].Refs[0] != competing {
		t.Fatalf("competition warning: %+v", result.Warnings)
	}
	if observationStatus(h, start.Observation.ID) == ObservationReady {
		t.Fatal("executed selection left old observation ready")
	}
}

func TestScrollPointWithoutContainerUnsupported(t *testing.T) {
	h := newHarness(t)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 200, Right: 1080, Bottom: 2200},
			Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 2250, Right: 1080, Bottom: 2350},
			Class: "android.widget.TextView", Text: "footer"},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()

	requireScrollRejected(t, h, start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{X: 540, Y: 2300},
		Direction: protocol.ScrollDirectionDown,
	}, protocol.CodeInvalidTarget)
}

func TestScrollTooSmallContainerRejectedBeforeClaim(t *testing.T) {
	h := newHarness(t)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 0, Right: 1080, Bottom: 48},
			Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: 5, Right: 1080, Bottom: 42},
			Class: "android.widget.TextView", Text: "alpha"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 2200, Right: 1080, Bottom: 2300},
			Class: "android.widget.Button", Text: "retry", Clickable: true},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()
	container := scrollContainerRef(t, h)

	for _, amount := range []string{protocol.ScrollAmountPage, protocol.ScrollAmountHalf} {
		requireScrollRejected(t, h, start.Observation.ID, protocol.Operation{
			Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
			Direction: protocol.ScrollDirectionDown, Amount: amount,
		}, protocol.CodeNoSafeTrajectory)
	}

	// The same observation is still usable by a later action.
	button := findPublic(currentTree(t, h.engine).Root, func(node *protocol.Node) bool {
		return node.Role == protocol.RoleButton
	})
	if button == nil {
		t.Fatal("fixture button missing")
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	result := h.actP(t, "P-after", start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{UseRef: true, Ref: button.Ref},
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("reuse outcome = %s error %+v", result.Outcome, result.Error)
	}
}

func TestScrollDefensiveValidation(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})))
	start := h.startSession()
	container := &protocol.Target{UseRef: true, Ref: scrollContainerRef(t, h)}

	for name, operation := range map[string]protocol.Operation{
		"missing_target": {Type: "scroll", Direction: protocol.ScrollDirectionDown},
		"bad_direction":  {Type: "scroll", Target: container, Direction: "sideways"},
		"bad_amount":     {Type: "scroll", Target: container, Direction: protocol.ScrollDirectionDown, Amount: "wide"},
		"from": {Type: "scroll", Target: container, Direction: protocol.ScrollDirectionDown,
			From: &protocol.Point{X: 1, Y: 2}},
		"to": {Type: "scroll", Target: container, Direction: protocol.ScrollDirectionDown,
			To: &protocol.Point{X: 1, Y: 2}},
		"key": {Type: "scroll", Target: container, Direction: protocol.ScrollDirectionDown,
			Key: "BACK"},
		"text": {Type: "scroll", Target: container, Direction: protocol.ScrollDirectionDown,
			Text: "hello"},
		"duration": {Type: "scroll", Target: container, Direction: protocol.ScrollDirectionDown,
			DurationMS: 300},
	} {
		t.Run(name, func(t *testing.T) {
			requireScrollRejected(t, h, start.Observation.ID, operation, protocol.CodeInvalidRequest)
		})
	}

	// A static rejection never records the scroll action fact.
	root := currentTree(t, h.engine).Root
	rejected := h.actP(t, "Pstaticfail", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: root.Ref},
		Direction: protocol.ScrollDirectionDown,
	})
	requireNotExecuted(t, rejected, protocol.CodeInvalidTarget)
	h.engine.mu.Lock()
	action := h.engine.operations["Pstaticfail"].ActAction
	h.engine.mu.Unlock()
	if action != "" {
		t.Fatalf("static rejection recorded action %q, want none", action)
	}
}

func TestScrollBusyKeepsObservationReady(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})))
	start := h.startSession()
	container := scrollContainerRef(t, h)
	h.engine.mu.Lock()
	h.engine.work = &workState{OperationID: "Pblock", Agent: "agent", Kind: WorkObserve,
		Phase: "capture", SessionEpoch: h.engine.session.Epoch, Start: time.Now(),
		Ctx: context.Background(), Cancel: func() {}}
	h.engine.mu.Unlock()
	captures, swipes := h.device.captureCount(), swipeCount(h)

	result := h.actP(t, "Pbusy", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	requireNotExecuted(t, result, protocol.CodeDeviceBusy)
	requireNoEffect(t, result)
	if h.device.captureCount() != captures || swipeCount(h) != swipes {
		t.Fatal("busy scroll performed device work")
	}
	if status := observationStatus(h, start.Observation.ID); status != ObservationReady {
		t.Fatalf("busy scroll consumed the observation: %q", status)
	}
	// status(P) and duplicate P know the action but must not fabricate effect.
	status, apiErr := h.engine.Status("agent", "Pbusy")
	if apiErr != nil {
		t.Fatalf("status(P) after busy: %v", apiErr)
	}
	if status.Outcome != OutcomeNotExecuted || status.Effect != nil {
		t.Fatalf("busy status(P) = %+v, want not_executed without effect", status)
	}
	duplicate, apiErr := h.engine.Act(context.Background(), "agent", "Pbusy", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{Type: "scroll",
			Target: &protocol.Target{UseRef: true, Ref: container}, Direction: protocol.ScrollDirectionDown},
	})
	if apiErr != nil || duplicate.Outcome != OutcomeNotExecuted || duplicate.Effect != nil {
		t.Fatalf("duplicate busy P = %+v, apiErr=%v", duplicate, apiErr)
	}
	h.engine.mu.Lock()
	h.engine.work = nil
	h.engine.mu.Unlock()

	// The same observation is still usable by a new P.
	h.device.scriptCaptures(scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})))
	retry := h.actP(t, "Pretry", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	if retry.Outcome != OutcomeExecuted {
		t.Fatalf("retry outcome = %s error %+v", retry.Outcome, retry.Error)
	}
}

func TestScrollPlanRecordsControlledFacts(t *testing.T) {
	var buffer strings.Builder
	logger := eventlog.New(&buffer, "instance-test")
	h := newHarnessWithLogger(t, true, logger)
	h.device.scriptCaptures(scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})))
	start := h.startSession()
	container := scrollContainerRef(t, h)
	h.device.scriptCaptures(scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000})))
	result := h.actP(t, "P-log", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("scroll outcome = %s error %+v", result.Outcome, result.Error)
	}
	logger.Close()
	recorded := buffer.String()
	events := parseEngineEvents(t, recorded)
	if findEngineEvent(events, "scroll.plan", map[string]any{
		"operation_id":   "P-log",
		"direction":      "down",
		"amount":         "page",
		"container_role": "scroll",
		"start_edge":     "bottom",
		"end_edge":       "top",
	}) == nil {
		t.Fatalf("event log lacks expected scroll.plan:\n%s", recorded)
	}
	if findEngineEvent(events, "scroll.revalidate", map[string]any{
		"operation_id":       "P-log",
		"container_proven":   true,
		"start_scope_proven": true,
		"end_scope_proven":   true,
		"proven":             true,
	}) == nil {
		t.Fatalf("event log lacks expected scroll.revalidate:\n%s", recorded)
	}
	effect := findEngineEvent(events, "scroll.effect", map[string]any{
		"operation_id":  "P-log",
		"coverage":      100,
		"anchors":       3,
		"dominant_axis": "y",
	})
	if effect == nil {
		t.Fatalf("event log lacks expected scroll.effect:\n%s", recorded)
	}
	if _, hasReason := effect["reason"]; hasReason {
		t.Fatalf("a decided effect must not carry an unobserved reason: %v", effect)
	}
	for _, ev := range events {
		for _, forbidden := range []string{"ref", "x", "y", "text"} {
			if _, exists := ev[forbidden]; exists {
				t.Fatalf("event log carries forbidden key %q in %v", forbidden, ev)
			}
		}
	}
	for _, forbidden := range []string{"alpha", "bravo"} {
		if strings.Contains(recorded, forbidden) {
			t.Fatalf("event log carries %q:\n%s", forbidden, recorded)
		}
	}
}

// ---------------------------------------------------------------- safe span

// scrollTabPageSpecs is the synthetic geometry of the field report: a main list
// container whose upper part is covered by a same-level scrollable tab bar. The
// main container has no native axis evidence so both request axes stay plannable;
// this test isolates the safe-span selection, not the axis compatibility rule.
func scrollTabPageSpecs() []rawNodeSpec {
	return []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: device.Rect{Right: 1080, Bottom: 2242}, Class: "android.view.ViewGroup", Scrollable: true},
		{Parent: 0, Bounds: device.Rect{Left: 23, Top: 169, Right: 1058, Bottom: 304},
			Class: "androidx.recyclerview.widget.RecyclerView", Scrollable: true},
	}
}

// scrollContainerMatching returns the single public scroll container whose
// rectangle equals rect. It is used to select one container out of a page with
// several published scroll scopes.
func scrollContainerMatching(t *testing.T, h *harness, rect device.Rect) string {
	t.Helper()
	node := findPublic(currentTree(t, h.engine).Root, func(node *protocol.Node) bool {
		return node.Role == protocol.RoleScroll && node.Bounds != nil &&
			rectFromBounds(node.Bounds) == rect
	})
	if node == nil {
		t.Fatalf("no published scroll container at %+v", rect)
	}
	return node.Ref
}

// TestScrollSafeSpanAvoidsTabBar pins the fixed center-line span selection on
// the synthetic tab-bar page. The longest provable interval is [304,2242), so
// every direction and amount is planned relative to it. A plan that used the
// whole container rectangle would produce the old coordinates and fail here.
func TestScrollSafeSpanAvoidsTabBar(t *testing.T) {
	cases := []struct {
		name      string
		direction string
		amount    string
		want      swipeCall
	}{
		// Viewport extent 2242: usable 1794, page 1076, half 538.
		{"down_page", protocol.ScrollDirectionDown, protocol.ScrollAmountPage,
			swipeCall{displayID: 12, x1: 540, y1: 1659, x2: 540, y2: 583, durationMS: 400}},
		{"up_page", protocol.ScrollDirectionUp, protocol.ScrollAmountPage,
			swipeCall{displayID: 12, x1: 540, y1: 583, x2: 540, y2: 1659, durationMS: 400}},
		{"down_half", protocol.ScrollDirectionDown, protocol.ScrollAmountHalf,
			swipeCall{displayID: 12, x1: 540, y1: 1390, x2: 540, y2: 852, durationMS: 450}},
		{"up_half", protocol.ScrollDirectionUp, protocol.ScrollAmountHalf,
			swipeCall{displayID: 12, x1: 540, y1: 852, x2: 540, y2: 1390, durationMS: 450}},
		// The tab bar is off the horizontal center line, so the full width stays
		// provable: margin 108, usable 864, page 518, half 259.
		{"right_page", protocol.ScrollDirectionRight, protocol.ScrollAmountPage,
			swipeCall{displayID: 12, x1: 799, y1: 1121, x2: 281, y2: 1121, durationMS: 400}},
		{"left_page", protocol.ScrollDirectionLeft, protocol.ScrollAmountPage,
			swipeCall{displayID: 12, x1: 281, y1: 1121, x2: 799, y2: 1121, durationMS: 400}},
		{"right_half", protocol.ScrollDirectionRight, protocol.ScrollAmountHalf,
			swipeCall{displayID: 12, x1: 670, y1: 1121, x2: 411, y2: 1121, durationMS: 450}},
		{"left_half", protocol.ScrollDirectionLeft, protocol.ScrollAmountHalf,
			swipeCall{displayID: 12, x1: 411, y1: 1121, x2: 670, y2: 1121, durationMS: 450}},
	}
	for _, testCase := range cases {
		runWithVirtualTime(t, testCase.name, func(t *testing.T) {
			h := newHarness(t)
			page := scrollPageStep(scrollTabPageSpecs())
			h.device.scriptCaptures(page)
			start := h.startSession()
			container := scrollContainerMatching(t, h, device.Rect{Right: 1080, Bottom: 2242})
			h.device.scriptCaptures(page, page)

			result := h.actP(t, "", start.Observation.ID, protocol.Operation{
				Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
				Direction: testCase.direction, Amount: testCase.amount,
			})
			if result.Outcome != OutcomeExecuted {
				t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
			}
			calls := swipeCalls(h)
			if len(calls) != 1 {
				t.Fatalf("swipes = %d, want exactly one", len(calls))
			}
			if calls[0] != testCase.want {
				t.Fatalf("swipe = %+v, want %+v", calls[0], testCase.want)
			}
		})
	}
}

// Only starts in [0,length) remain. Distance to the display edge is y.
func scrollSpanLengthPage(length int) []rawNodeSpec {
	return []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Right: 1080, Top: length, Bottom: 1300},
			Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 1300, Bottom: 2400},
			Class: "android.widget.ScrollView", Scrollable: true},
	}
}

// At y=48 there is just enough room for a 48px stroke to y=0.
func TestScrollSafeSpanTravelThresholds(t *testing.T) {
	cases := []struct {
		length     int
		amount     string
		ok         bool
		start, end int
	}{
		{length: 48, amount: protocol.ScrollAmountPage, ok: false},
		{length: 49, amount: protocol.ScrollAmountPage, ok: true, start: 48},
		{length: 49, amount: protocol.ScrollAmountHalf, ok: true, start: 48},
		{length: 95, amount: protocol.ScrollAmountPage, ok: true, start: 94},
		{length: 96, amount: protocol.ScrollAmountHalf, ok: true, start: 95},
		{length: 127, amount: protocol.ScrollAmountPage, ok: true, start: 126},
		{length: 128, amount: protocol.ScrollAmountPage, ok: true, start: 127},
		{length: 207, amount: protocol.ScrollAmountHalf, ok: true, start: 206},
		{length: 208, amount: protocol.ScrollAmountHalf, ok: true, start: 207},
	}
	for _, testCase := range cases {
		runWithVirtualTime(t, fmt.Sprintf("%d_%s", testCase.length, testCase.amount), func(t *testing.T) {
			h := newHarness(t)
			page := scrollPageStep(scrollSpanLengthPage(testCase.length))
			h.device.scriptCaptures(page)
			start := h.startSession()
			container := scrollContainerRef(t, h)
			operation := protocol.Operation{
				Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
				Direction: protocol.ScrollDirectionDown, Amount: testCase.amount,
			}
			if !testCase.ok {
				requireScrollRejected(t, h, start.Observation.ID, operation,
					protocol.CodeNoSafeTrajectory)
				return
			}
			h.device.scriptCaptures(page, page)
			result := h.actP(t, "", start.Observation.ID, operation)
			if result.Outcome != OutcomeExecuted {
				t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
			}
			calls := swipeCalls(h)
			if len(calls) != 1 {
				t.Fatalf("swipes = %d, want one", len(calls))
			}
			// The half tier injects the slower 450ms gesture; page keeps 400ms.
			wantDuration := 400
			if testCase.amount == protocol.ScrollAmountHalf {
				wantDuration = 450
			}
			want := swipeCall{displayID: 12, x1: 540, y1: testCase.start, x2: 540,
				y2: testCase.end, durationMS: wantDuration}
			if calls[0] != want {
				t.Fatalf("swipe = %+v, want %+v", calls[0], want)
			}
		})
	}
}

// Two same-axis lists cover every start. Neither may be delegated implicitly.
func TestScrollSafeSpanFullyBlockedRejectedBeforeClaim(t *testing.T) {
	h := newHarness(t)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 0, Bottom: 1200},
			Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 1200, Bottom: 2400},
			Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 2, Bounds: device.Rect{Right: 1080, Top: 1000, Bottom: 1150},
			Class: "android.widget.TextView", Text: "inner"},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()
	container := scrollContainerMatching(t, h, screenRect())

	for _, amount := range []string{protocol.ScrollAmountPage, protocol.ScrollAmountHalf} {
		requireScrollRejected(t, h, start.Observation.ID, protocol.Operation{
			Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
			Direction: protocol.ScrollDirectionDown, Amount: amount,
		}, protocol.CodeNoSafeTrajectory)
	}
}

// TestScrollSafeSpanKeepsOuterAncestorAndNestedSelection proves the shared
// traversal classifies an outer wrapping scroll ancestor as allowed while an
// inner descendant blocks, and that selecting the inner container still works.
func TestScrollSafeSpanKeepsOuterAncestorAndNestedSelection(t *testing.T) {
	h := newHarness(t)
	inner := device.Rect{Left: 0, Top: 400, Right: 1080, Bottom: 2000}
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: inner, Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 2, Bounds: device.Rect{Right: 1080, Top: 500, Bottom: 700},
			Class: "android.widget.TextView", Text: "alpha"},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()
	outer := scrollContainerMatching(t, h, screenRect())
	nested := scrollContainerMatching(t, h, inner)

	// Start outside [400,2000) and traverse the nested list without shrinking.
	h.device.scriptCaptures(scrollPageStep(specs), scrollPageStep(specs))
	outerResult := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: outer},
		Direction: protocol.ScrollDirectionDown,
	})
	if outerResult.Outcome != OutcomeExecuted {
		t.Fatalf("outer span outcome = %s error %+v", outerResult.Outcome, outerResult.Error)
	}
	// Lower block starts at 2000, the 16px inset does not reduce travel.
	want := swipeCall{displayID: 12, x1: 540, y1: 2016, x2: 540, y2: 864, durationMS: 400}
	if calls := swipeCalls(h); len(calls) != 1 || calls[0] != want {
		t.Fatalf("outer swipe = %+v, want %+v", calls, want)
	}

	h.device.scriptCaptures(scrollPageStep(specs), scrollPageStep(specs))
	nestedResult := h.actP(t, "Pnested", outerResult.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: nested},
		Direction: protocol.ScrollDirectionDown,
	})
	if nestedResult.Outcome != OutcomeExecuted {
		t.Fatalf("nested span outcome = %s error %+v", nestedResult.Outcome, nestedResult.Error)
	}
	// [400,2000): extent 1600, margin 160, usable 1280, page 768.
	nestedWant := swipeCall{displayID: 12, x1: 540, y1: 1584, x2: 540, y2: 816, durationMS: 400}
	calls := swipeCalls(h)
	if len(calls) != 2 || calls[1] != nestedWant {
		t.Fatalf("nested swipe = %+v, want %+v", calls, nestedWant)
	}
}

// A passive overflowing label cannot expand its parent’s start exclusion.
func TestScrollSafeSpanDoesNotInheritNonCrossingParentScope(t *testing.T) {
	h := newHarness(t)
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		// The inner scroll scope stays left of the center line.
		{Parent: 1, Bounds: device.Rect{Left: 0, Top: 300, Right: 200, Bottom: 800},
			Class: "androidx.recyclerview.widget.RecyclerView", Scrollable: true},
		// The child spills into the center column but has no swipe action.
		{Parent: 2, Bounds: device.Rect{Left: 0, Top: 300, Right: 1080, Bottom: 1900},
			Class: "android.widget.TextView", Text: "spill"},
	}
	h.device.scriptCaptures(scrollPageStep(specs))
	start := h.startSession()
	container := scrollContainerRef(t, h)

	h.device.scriptCaptures(scrollPageStep(specs), scrollPageStep(specs))
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
	}
	want := swipeCall{displayID: 12, x1: 540, y1: 1776, x2: 540, y2: 624, durationMS: 400}
	calls := swipeCalls(h)
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("swipe = %+v, want %+v", calls, want)
	}
}

// A symmetric middle strip leaves both ideal start points available.
func TestScrollSafeSpanTieBreak(t *testing.T) {
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 1000, Bottom: 1400},
			Class: "androidx.recyclerview.widget.RecyclerView", Scrollable: true},
	}
	cases := []struct {
		direction string
		want      swipeCall
	}{
		// Both directions keep the full 1152px travel.
		{protocol.ScrollDirectionDown,
			swipeCall{displayID: 12, x1: 540, y1: 1776, x2: 540, y2: 624, durationMS: 400}},
		{protocol.ScrollDirectionUp,
			swipeCall{displayID: 12, x1: 540, y1: 624, x2: 540, y2: 1776, durationMS: 400}},
	}
	for _, testCase := range cases {
		runWithVirtualTime(t, testCase.direction, func(t *testing.T) {
			h := newHarness(t)
			page := scrollPageStep(specs)
			h.device.scriptCaptures(page)
			start := h.startSession()
			container := scrollContainerRef(t, h)
			h.device.scriptCaptures(page, page)
			result := h.actP(t, "", start.Observation.ID, protocol.Operation{
				Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
				Direction: testCase.direction,
			})
			if result.Outcome != OutcomeExecuted {
				t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
			}
			calls := swipeCalls(h)
			if len(calls) != 1 || calls[0] != testCase.want {
				t.Fatalf("swipe = %+v, want %+v", calls, testCase.want)
			}
		})
	}
}

// TestScrollSafeSpanSubtraction covers the interval algebra directly: clipping,
// ordering, merging of intersecting and adjacent intervals, zero-length and
// tangent inputs, and the resulting gaps.
func TestScrollSafeSpanSubtraction(t *testing.T) {
	cases := []struct {
		name    string
		base    scrollSpan
		blocked []scrollSpan
		want    []scrollSpan
	}{
		{"none", scrollSpan{0, 100}, nil, []scrollSpan{{0, 100}}},
		{"middle", scrollSpan{0, 100}, []scrollSpan{{40, 60}},
			[]scrollSpan{{0, 40}, {60, 100}}},
		{"start", scrollSpan{0, 100}, []scrollSpan{{0, 40}}, []scrollSpan{{40, 100}}},
		{"end", scrollSpan{0, 100}, []scrollSpan{{60, 100}}, []scrollSpan{{0, 60}}},
		{"full", scrollSpan{0, 100}, []scrollSpan{{0, 100}}, nil},
		{"overlapping_merge", scrollSpan{0, 100},
			[]scrollSpan{{20, 50}, {40, 70}}, []scrollSpan{{0, 20}, {70, 100}}},
		{"adjacent_merge", scrollSpan{0, 100},
			[]scrollSpan{{20, 40}, {40, 60}}, []scrollSpan{{0, 20}, {60, 100}}},
		{"nested", scrollSpan{0, 100},
			[]scrollSpan{{20, 80}, {40, 60}}, []scrollSpan{{0, 20}, {80, 100}}},
		{"duplicate", scrollSpan{0, 100},
			[]scrollSpan{{40, 60}, {40, 60}}, []scrollSpan{{0, 40}, {60, 100}}},
		{"unordered", scrollSpan{0, 100},
			[]scrollSpan{{70, 90}, {10, 20}}, []scrollSpan{{0, 10}, {20, 70}, {90, 100}}},
		{"zero_length", scrollSpan{0, 100}, []scrollSpan{{50, 50}}, []scrollSpan{{0, 100}}},
		{"one_pixel", scrollSpan{0, 100}, []scrollSpan{{50, 51}},
			[]scrollSpan{{0, 50}, {51, 100}}},
		{"clipped_outside", scrollSpan{0, 100},
			[]scrollSpan{{-50, 10}, {90, 150}}, []scrollSpan{{10, 90}}},
		{"tangent", scrollSpan{0, 100},
			[]scrollSpan{{100, 150}, {-50, 0}}, []scrollSpan{{0, 100}}},
		{"empty_base", scrollSpan{10, 10}, []scrollSpan{{0, 100}}, nil},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := subtractScrollSpans(testCase.base, testCase.blocked)
			if len(got) != len(testCase.want) {
				t.Fatalf("spans = %+v, want %+v", got, testCase.want)
			}
			for index := range got {
				if got[index] != testCase.want[index] {
					t.Fatalf("spans = %+v, want %+v", got, testCase.want)
				}
			}
		})
	}
}

// Compare every integer down point with an independent classifier on a
// small screen. The selected score must attain the best feasible travel.
func TestScrollSafeSpanPointCrossCheck(t *testing.T) {
	display := device.Display{ID: 12, Width: 100, Height: 110}
	hard := scrollOverlayTestRect(4, 8, 83, 90)
	ortho := scrollOverlayTestRect(0, 30, 100, 106)
	risk := scrollOverlayTestRect(0, 15, 100, 74)
	unknown := scrollOverlayTestList(1, risk)
	unknown.Class = "android.view.View"
	c := trajectoryFixture(display, display.Bounds(), horizontalChild(1, ortho), scrollOverlayTestList(2, hard), unknown)
	obs := intentObservation(t, c)
	for _, dir := range []string{"down", "right", "up", "left"} {
		for _, amount := range []string{"step", "half", "page", "full"} {
			v, e := collectTapPublicView(obs)
			if e != nil {
				t.Fatal(e)
			}
			n := publicNodeByRawIndex(obs.Projection, 1)
			scope := prepareScrollScope(obs.Projection, refFacts(v, n, true), dir, amount, false)
			if scope == nil {
				t.Fatal("missing scope")
			}
			best, level := 0, scrollBlocked
			for y := 0; y < display.Height; y++ {
				for x := 0; x < display.Width; x++ {
					point := scrollPoint{x, y}
					avail := map[string]int{"down": y, "right": x, "up": 109 - y, "left": 99 - x}[dir]
					a, b := hard, ortho
					if dir == "left" || dir == "right" {
						a, b = b, a
					}
					want := relaxLevelL1
					switch {
					case avail < scope.minimum || a.Contains(x, y):
						want = scrollBlocked
					case risk.Contains(x, y):
						want = relaxLevelL3
					case b.Contains(x, y):
						want = relaxLevelL2
					}
					if got := scope.cellAt(point).level; got != want {
						t.Fatalf("%s %+v want %d got %d", dir, point, want, got)
					}
					if want == scrollBlocked {
						continue
					}
					travel := min(avail, scope.travel)
					if level == scrollBlocked || level == relaxLevelL3 && want < level || ((level == relaxLevelL3) == (want == relaxLevelL3)) && (travel > best || travel == best && want < level) {
						best, level = travel, want
					}
				}
			}
			got := scope.search(relaxLevelL3, nil, false)
			if got.travel != best || best != 0 && got.level != level {
				t.Errorf("%s/%s got %+v want %d/%d", dir, amount, got, best, level)
			}
		}
	}
}

// Unmapped non-context evidence is a hierarchy error, never an exemption.
func TestScrollSafeSpanRejectsUnusableScopeSource(t *testing.T) {
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 1000, Bottom: 1200},
			Class: "androidx.recyclerview.widget.RecyclerView", Scrollable: true},
		{Parent: 2, Bounds: device.Rect{Right: 1080, Top: 1000, Bottom: 1200},
			Class: "android.widget.TextView", Text: "alpha"},
	}
	display := device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}
	capture := buildCapture(display, specs)
	obs := intentObservation(t, capture)
	op := trajectoryOp(t, obs, 1, "page")
	if plan, err := resolveScrollPlan(obs, op); plan == nil || err != nil {
		t.Fatalf("baseline: %v %v", plan, err)
	}
	inner := publicNodeByRawIndex(obs.Projection, 2)
	for _, i := range []int{-1, 1, 1000} {
		if i < 0 {
			delete(obs.Projection.Source, inner.Ref)
		} else {
			obs.Projection.Source[inner.Ref] = i
		}
		if plan, err := resolveScrollPlan(obs, op); plan != nil || err == nil || err.Code != protocol.CodeHierarchyFailed {
			t.Fatalf("damaged mapping %d accepted: %+v %v", i, plan, err)
		}
	}
}

// A blocked down point must not invalidate an in-screen end in the log.
func TestScrollRevalidateLogSeparatesSegment(t *testing.T) {
	var buffer strings.Builder
	logger := eventlog.New(&buffer, "instance-test")
	h := newHarnessWithLogger(t, true, logger)
	observed := scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000}))
	h.device.scriptCaptures(observed)
	start := h.startSession()
	container := scrollContainerRef(t, h)
	fresh := scrollPageSpecs(screenRect(), device.Rect{Top: 1000})
	for _, blocked := range []device.Rect{
		{Right: 1080, Top: 0, Bottom: 600},
		{Right: 1080, Top: 600, Bottom: 1800},
		{Right: 1080, Top: 1800, Bottom: 2400},
	} {
		fresh = append(fresh, rawNodeSpec{
			Parent: 1, Bounds: blocked,
			Class: "androidx.recyclerview.widget.RecyclerView", Scrollable: true,
		})
	}
	h.device.scriptCaptures(scrollPageStep(fresh), scrollPageStep(fresh))

	result := h.actP(t, "Psegment", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	requireNotExecuted(t, result, protocol.CodeTargetChanged)
	logger.Close()
	recorded := buffer.String()
	events := parseEngineEvents(t, recorded)
	revalEvents := filterEngineEvents(events, "scroll.revalidate")
	if len(revalEvents) == 0 {
		t.Fatalf("no scroll.revalidate event recorded:\n%s", recorded)
	}
	last := revalEvents[len(revalEvents)-1]
	if !hasEventFields(last, map[string]any{
		"start_scope_proven": false, "end_scope_proven": true, "proven": false,
	}) {
		t.Fatalf("scroll.revalidate lacks expected fields: %v", last)
	}
	for _, forbidden := range []string{"ref", "x", "y"} {
		if _, exists := last[forbidden]; exists {
			t.Fatalf("event log carries forbidden key %q in %v", forbidden, last)
		}
	}
	for _, forbidden := range []string{"alpha", "bravo"} {
		if strings.Contains(recorded, forbidden) {
			t.Fatalf("event log carries %q:\n%s", forbidden, recorded)
		}
	}
}

// TestScrollSafeSpanIgnoresDisabledScrollScope keeps the baseline candidate
// conditions: a disabled scroll node is not a usable scope, so it neither blocks
// the center line nor hides its descendants from the selected container.
func TestScrollSafeSpanIgnoresDisabledScrollScope(t *testing.T) {
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
		{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 1000, Bottom: 1400},
			Class: "androidx.recyclerview.widget.RecyclerView", Scrollable: true, Disabled: true},
		{Parent: 2, Bounds: device.Rect{Right: 1080, Top: 1000, Bottom: 1200},
			Class: "android.widget.TextView", Text: "alpha"},
	}
	h := newHarness(t)
	page := scrollPageStep(specs)
	h.device.scriptCaptures(page)
	start := h.startSession()
	container := scrollContainerRef(t, h)
	h.device.scriptCaptures(page, page)

	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
	}
	// An unusable scope blocks nothing: the whole container stays provable.
	want := swipeCall{displayID: 12, x1: 540, y1: 1776, x2: 540, y2: 624, durationMS: 400}
	calls := swipeCalls(h)
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("swipe = %+v, want %+v", calls, want)
	}
}

// ---------------------------------------------------------------- log facts

// TestActPointLogCarriesOperationID proves the existing coordinate decision
// event now names the operation and still carries no point, ref or text.
func TestActPointLogCarriesOperationID(t *testing.T) {
	var buffer bytes.Buffer
	logger := eventlog.New(&buffer, "instance-test")
	h := newHarnessWithLogger(t, true, logger)
	h.device.scriptCaptures(defaultCaptureStep)
	start := h.startSession()

	result := h.actP(t, "P-point-log", start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("tap outcome = %s error %+v", result.Outcome, result.Error)
	}
	logger.Close()
	recorded := buffer.String()
	events := parseEngineEvents(t, recorded)
	pointEvents := filterEngineEvents(events, "act.point")
	if len(pointEvents) == 0 {
		t.Fatalf("no act.point event recorded:\n%s", recorded)
	}
	for _, ev := range pointEvents {
		if ev["operation_id"] != "P-point-log" {
			t.Fatalf("act.point lacks operation_id: %v", ev)
		}
		if ev["proven"] != true {
			t.Fatalf("act.point lacks the proof fact: %v", ev)
		}
		for _, forbidden := range []string{"ref", "x", "y", "text"} {
			if _, exists := ev[forbidden]; exists {
				t.Fatalf("act.point log carries %q: %v", forbidden, ev)
			}
		}
	}
}

// TestScrollLogWhitelistDropsUncontrolledField is the reverse control of the
// single event whitelist: only controlled keys survive, so a free-text field
// can never reach the log even when an event asks for it.
func TestScrollLogWhitelistDropsUncontrolledField(t *testing.T) {
	var buffer bytes.Buffer
	logger := eventlog.New(&buffer, "instance-test")
	logger.Event(eventlog.Debug, "scroll.effect",
		eventlog.Str("operation_id", "P1"),
		eventlog.Str("state", protocol.EffectUnknown),
		eventlog.Int("coverage", 50),
		eventlog.Str("ref", "n1"),
		eventlog.Str("text", "secret"))
	logger.Close()
	recorded := buffer.String()
	events := parseEngineEvents(t, recorded)
	if findEngineEvent(events, "scroll.effect", map[string]any{
		"operation_id": "P1", "state": protocol.EffectUnknown, "coverage": 50,
	}) == nil {
		t.Fatalf("whitelisted fields dropped:\n%s", recorded)
	}
	for _, forbidden := range []string{"ref", "text"} {
		if _, exists := events[0][forbidden]; exists {
			t.Fatalf("uncontrolled field %q reached the log: %v", forbidden, events[0])
		}
	}
	if strings.Contains(recorded, "secret") {
		t.Fatalf("uncontrolled value reached the log:\n%s", recorded)
	}
}

func effectTextPage(delta int, texts ...string) []rawNodeSpec {
	specs := effectPage(nil)
	for index, text := range texts {
		spec := textUnit(1000+index*300, 200, text)
		spec.Bounds.Top += delta
		spec.Bounds.Bottom += delta
		specs = append(specs, spec)
	}
	return specs
}

func TestScrollEffectIndependentOfTreeChange(t *testing.T) {
	longTexts := []string{
		"alpha article paragraph line one",
		"bravo article paragraph line two",
		"charlie article paragraph line three",
	}
	h := newHarness(t)
	pre := effectTextPage(0, longTexts...)
	h.device.scriptCaptures(scrollPageStep(pre))
	start := h.startSession()
	container := scrollContainerRef(t, h)
	post := effectTextPage(-50, longTexts...)
	h.device.scriptCaptures(scrollPageStep(pre), scrollPageStep(post))
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	requireEffect(t, result, protocol.EffectObserved)
	if result.Observation == nil {
		t.Fatal("scroll published no post observation")
	}
	if result.Observation.TreeChange != protocol.TreeChangeDetailOnly {
		t.Fatalf("tree_change = %q, want detail_only", result.Observation.TreeChange)
	}
}

func TestScrollEffectOnSparseDelta(t *testing.T) {
	texts := []string{"alpha", "bravo", "charlie"}
	h := newHarness(t)
	h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
		return syntheticVisual(q), nil
	})
	pre := effectTextPage(0, texts...)
	h.device.scriptCaptures(scrollPageStep(pre))
	start := h.startSession()
	container := scrollContainerRef(t, h)
	post := effectTextPage(-50, texts...)
	h.device.scriptCaptures(scrollPageStep(pre), scrollPageStep(post))
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	requireEffect(t, result, protocol.EffectObserved)
	if result.Observation == nil {
		t.Fatal("scroll published no post observation")
	}
	requireChanges(t, result.Observation, protocol.TreeChangeDetailOnly, "unchanged")
}

func TestScrollEffectUnknownOnSparsePage(t *testing.T) {
	texts := []string{"alpha article paragraph line one"}
	h := newHarness(t)
	pre := effectTextPage(0, texts...)
	h.device.scriptCaptures(scrollPageStep(pre))
	start := h.startSession()
	container := scrollContainerRef(t, h)
	post := effectTextPage(-50, texts...)
	h.device.scriptCaptures(scrollPageStep(pre), scrollPageStep(post))
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	requireEffect(t, result, protocol.EffectUnknown)
	requireChanges(t, result.Observation, protocol.TreeChangeDetailOnly, "")
}
