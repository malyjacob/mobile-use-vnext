package engine

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// ambiguousPointCode is the public wire code of a coordinate that resolves to
// more than one equally deep public node. It is spelled here (instead of using
// the service constant) so this file also states the contract it verifies.
const ambiguousPointCode = "ambiguous_point"

// defaultCaptureStep replays the ordinary synthetic page.
func defaultCaptureStep(f *fakeDevice, display device.Display) (device.Capture, error) {
	return f.captureLocked(display)
}

// overlayCaptureStep adds a visible sibling covering the whole display. The
// source button is unchanged, so content identity and ancestry still match;
// only point resolution sees the second same-depth candidate.
func overlayCaptureStep() captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		bounds := device.Rect{Left: 0, Top: 0, Right: 1080, Bottom: 2400}
		index := len(capture.Nodes)
		capture.Nodes = append(capture.Nodes, device.RawNode{
			Index: index, Parent: capture.Root, Depth: 1, DisplayID: display.ID,
			Visible: true, RawBounds: bounds, Bounds: bounds,
			Package: "com.example", ClassName: "android.widget.FrameLayout",
			Text: "sheet", TextSet: true,
			HasClickable: true, Clickable: true, HasEnabled: true, Enabled: true,
		})
		capture.Nodes[capture.Root].Children = append(capture.Nodes[capture.Root].Children, index)
		return capture, nil
	}
}

// nestedChildCaptureStep adds a deeper visible interactive child inside the
// observed button. The button itself keeps its identity and ancestry, but the
// point now resolves to a different (deeper) node.
//
// The child is interactive on purpose: a deeper passive decoration child (no
// readable content, no action) is tolerated by the coordinate single-owner
// conservation (§7.1.5, decoration growth under an unchanged unique owner), so
// only a deeper interactive owner exercises the rejection this test claims.
func nestedChildCaptureStep() captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		bounds := device.Rect{Left: 400, Top: 120, Right: 600, Bottom: 180}
		index := len(capture.Nodes)
		capture.Nodes = append(capture.Nodes, device.RawNode{
			Index: index, Parent: 1, Depth: 2, DisplayID: display.ID,
			Visible: true, RawBounds: bounds, Bounds: bounds,
			Package: "com.example", ClassName: "android.widget.TextView",
			Text: "tip", TextSet: true,
			HasClickable: true, Clickable: true, HasEnabled: true, Enabled: true,
		})
		capture.Nodes[1].Children = append(capture.Nodes[1].Children, index)
		return capture, nil
	}
}

// duplicateButtonCaptureStep publishes a second node with exactly the observed
// identity and ancestry, so no unique fresh match exists.
func duplicateButtonCaptureStep() captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		clone := capture.Nodes[1]
		clone.Index = len(capture.Nodes)
		clone.Children = nil
		capture.Nodes = append(capture.Nodes, clone)
		capture.Nodes[capture.Root].Children = append(capture.Nodes[capture.Root].Children, clone.Index)
		return capture, nil
	}
}

// previewErrorProjector keeps Build intact but fails Preview, which is the
// pure projection step of the freshness proof.
type previewErrorProjector struct{ Projector }

func (previewErrorProjector) Preview(*device.Capture) (*Projection, error) {
	return nil, errors.New("preview failed")
}

// movedButtonCaptureStep keeps the button content but changes its geometry.
func movedButtonCaptureStep() captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		bounds := device.Rect{Left: 100, Top: 400, Right: 900, Bottom: 500}
		capture.Nodes[1].RawBounds = bounds
		capture.Nodes[1].Bounds = bounds
		return capture, nil
	}
}

// invisibleButtonCaptureStep makes the button not visible while every source
// attribute compared by identityOf stays identical. Only point resolution can
// see that the observed target is no longer published.
func invisibleButtonCaptureStep() captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		capture.Nodes[1].Visible = false
		return capture, nil
	}
}

func (h *harness) actCoordinate(t *testing.T, observationID string, operation protocol.Operation) *protocol.Result {
	t.Helper()
	result, apiErr := h.engine.Act(context.Background(), "agent", "", &protocol.ActRequest{
		Reference: observationID,
		Operation: operation,
	})
	if apiErr != nil {
		t.Fatalf("act rejected at admission: %v", apiErr)
	}
	return result
}

func requireNotExecuted(t *testing.T, result *protocol.Result, code string) {
	t.Helper()
	if result == nil || result.Outcome != OutcomeNotExecuted {
		t.Fatalf("outcome = %+v, want not_executed", result)
	}
	if result.Error == nil || result.Error.Code != code {
		t.Fatalf("error = %+v, want %s", result.Error, code)
	}
}

func observationStatus(h *harness, id string) string {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	obs := h.engine.observations[id]
	if obs == nil {
		return ""
	}
	return obs.Status
}

// TestActCoordinatePointAllowsSameWindowOverlay is the reverse control of
// the proposal: on the baseline the unchanged source button still matches, the
// coordinate is dispatched, and the response is executed even though the point
// now resolves to an overlay.
func TestActCoordinatePointAllowsSameWindowOverlay(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	// Both revalidation frames must carry the change, so the single queued step
	// (which repeats forever) is the whole fixture.
	h.device.scriptCaptures(overlayCaptureStep())

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	proposalRequireExecuted(t, result)
	if len(result.Warnings) != 0 {
		t.Fatalf("fresh frame leaked planning warnings: %+v", result.Warnings)
	}
	if len(h.device.taps) != 1 {
		t.Fatalf("tap was dispatched: %v", h.device.taps)
	}
	if status := observationStatus(h, start.Observation.ID); status != ObservationRetired {
		t.Fatalf("observation status = %q, want retired", status)
	}
}

func TestActCoordinatePointAllowsDeeperNode(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	// Both revalidation frames must carry the deeper interactive owner.
	h.device.scriptCaptures(nestedChildCaptureStep())

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "long_press", Target: &protocol.Target{X: 500, Y: 150},
	})
	proposalRequireExecuted(t, result)
	if len(result.Warnings) != 0 {
		t.Fatalf("fresh frame leaked planning warnings: %+v", result.Warnings)
	}
	if len(h.device.taps) != 1 {
		t.Fatalf("long press was dispatched: %v", h.device.taps)
	}
}

func TestActCoordinatePointAllowsMovedNodeBounds(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	// A node-only geometry change does not change the authorized display point.
	h.device.scriptCaptures(movedButtonCaptureStep())

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	proposalRequireExecuted(t, result)
	if len(result.Warnings) != 0 {
		t.Fatalf("fresh frame leaked planning warnings: %+v", result.Warnings)
	}
	if len(h.device.taps) != 1 {
		t.Fatalf("tap was dispatched: %v", h.device.taps)
	}
}

func TestActCoordinatePointAllowsUnpublishedNode(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	// Both revalidation frames must keep the target unpublished.
	h.device.scriptCaptures(invisibleButtonCaptureStep())

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	proposalRequireExecuted(t, result)
	if len(result.Warnings) != 0 {
		t.Fatalf("fresh frame leaked planning warnings: %+v", result.Warnings)
	}
	if len(h.device.taps) != 1 {
		t.Fatalf("tap was dispatched: %v", h.device.taps)
	}
}

// Duplicate fresh nodes do not replace the window-level coordinate proof.
func TestActCoordinatePointAllowsDuplicateNodeIdentity(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	// Both revalidation frames must carry the duplicate node.
	h.device.scriptCaptures(duplicateButtonCaptureStep())

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	proposalRequireExecuted(t, result)
	if len(result.Warnings) != 0 {
		t.Fatalf("fresh frame leaked planning warnings: %+v", result.Warnings)
	}
	if len(h.device.taps) != 1 {
		t.Fatalf("tap was dispatched: %v", h.device.taps)
	}
}

func TestActCoordinatePointDoesNotRequireFreshProjection(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.device.scriptCaptures(defaultCaptureStep)
	h.engine.projector = previewErrorProjector{h.engine.projector}

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	proposalRequireExecuted(t, result)
	if len(h.device.taps) != 1 || len(result.Warnings) != 0 {
		t.Fatalf("window proof must not use preview identity: %+v taps=%v", result, h.device.taps)
	}
	if observationStatus(h, start.Observation.ID) != ObservationRetired {
		t.Fatal("claimed O returned to ready")
	}
}

// TestActCoordinatePointFallsBackWhenPointHasNoNode keeps the documented
// fallback: a point the public tree does not describe is still dispatched with
// only the foreground check, exactly as before this criterion existed.
func TestActCoordinatePointFallsBackWhenPointHasNoNode(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.device.scriptCaptures(defaultCaptureStep)

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 10, Y: 500},
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
	}
	if len(h.device.taps) != 1 || h.device.taps[0] != [2]int{10, 500} {
		t.Fatalf("taps = %v, want one tap at the requested point", h.device.taps)
	}
}

func TestActCoordinatePointWarnsOnAmbiguousObservation(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(overlayCaptureStep())
	start := h.startSession()
	original := currentTree(t, h.engine).Root
	var refs []string
	for _, label := range []string{"sheet"} {
		refs = append(refs, mustFindNodeByTextOrResource(t, original, label).Ref)
	}
	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{Type: "tap", Target: &protocol.Target{X: 500, Y: 150}})
	proposalRequireExecuted(t, result)
	requirePointPlanningWarning(t, result, original)
	if observationStatus(h, start.Observation.ID) != ObservationRetired || len(h.device.taps) != 1 {
		t.Fatalf("claim/dispatch: %+v", result)
	}
	for _, ref := range refs {
		found := false
		for _, got := range result.Warnings[0].Refs {
			found = found || got == ref
		}
		if !found {
			t.Fatalf("missing original overlay ref %s", ref)
		}
	}
}

func TestActCoordinatePointProvesTextFocusPoint(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.device.scriptCaptures(defaultCaptureStep)

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "text", Target: &protocol.Target{X: 500, Y: 350}, Text: "hello",
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
	}
	if len(h.device.taps) != 1 || h.device.taps[0] != [2]int{500, 350} {
		t.Fatalf("taps = %v, want the focus tap at the requested point", h.device.taps)
	}
	if len(h.device.texts) != 1 || h.device.texts[0] != "hello" {
		t.Fatalf("texts = %v", h.device.texts)
	}
}

func TestActCoordinatePointProvesSwipeStartOnly(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.device.scriptCaptures(defaultCaptureStep)

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "swipe", From: &protocol.Point{X: 500, Y: 150}, To: &protocol.Point{X: 500, Y: 1000},
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
	}
	if len(h.device.taps) != 0 {
		t.Fatalf("swipe dispatched a tap: %v", h.device.taps)
	}
}

func TestActCoordinatePointRecordsDecisionFacts(t *testing.T) {
	var buffer bytes.Buffer
	logger := eventlog.New(&buffer, "instance-test")
	h := newHarnessWithLogger(t, true, logger)
	start := h.startSession()
	h.device.scriptCaptures(defaultCaptureStep)

	first := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	if first.Outcome != OutcomeExecuted || first.Observation == nil {
		t.Fatalf("first act = %+v", first)
	}
	second := h.actCoordinate(t, first.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 10, Y: 500},
	})
	if second.Outcome != OutcomeExecuted {
		t.Fatalf("second act = %+v", second)
	}
	logger.Close()

	recorded := buffer.String()
	events := parseEngineEvents(t, recorded)
	if findEngineEvent(events, "act.point", map[string]any{"state": "unique", "proven": true}) == nil {
		t.Fatalf("event log lacks act.point state=unique proven=true:\n%s", recorded)
	}
	if findEngineEvent(events, "act.point", map[string]any{"state": "none"}) == nil {
		t.Fatalf("event log lacks act.point state=none:\n%s", recorded)
	}
	for _, ev := range filterEngineEvents(events, "act.point") {
		for _, forbidden := range []string{"x", "y", "ref", "text"} {
			if _, exists := ev[forbidden]; exists {
				t.Fatalf("event log carries forbidden key %q in %v", forbidden, ev)
			}
		}
	}
}

// TestActCoordinatePointKeepsObservationWhenProofFails verifies the claimed
// observation is never returned to ready after a failed fresh-side proof: the
// work release retires it instead.
func TestActCoordinatePointKeepsObservationWhenProofFails(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(pointWindowCaptureStep(7))
	start := h.startSession()
	// Both revalidation frames must carry the change; the proof keeps failing.
	h.device.scriptCaptures(pointWindowCaptureStep(8))

	first := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	requireNotExecuted(t, first, protocol.CodeTargetChanged)
	requireRecovery(t, first, protocol.RecoveryEntryRetry, protocol.RecoveryReferenceO, protocol.RecoveryInputEffective, "")

	second, apiErr := h.engine.Act(context.Background(), "agent", "", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{X: 500, Y: 150}},
	})
	if apiErr != nil {
		t.Fatalf("second act rejected: %v", apiErr)
	}
	if second.Error == nil || second.Error.Code != protocol.CodeObservationRetired {
		t.Fatalf("second act error = %+v, want observation_retired", second.Error)
	}
}

// TestActRefTargetStillUsesIdentityOnly guarantees the new point criterion did
// not change the ref path: the same ambiguous fresh frame is irrelevant when
// the caller named a node.
func TestActRefTargetStillUsesIdentityOnly(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("button not found in tree")
	}
	h.device.scriptCaptures(overlayCaptureStep(), defaultCaptureStep)

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{UseRef: true, Ref: button.Ref},
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("ref tap outcome = %s error %+v", result.Outcome, result.Error)
	}
	if len(h.device.taps) != 1 {
		t.Fatalf("taps = %v", h.device.taps)
	}
}

// TestActCoordinatePointRejectsChangedTextFocusPoint proves the text focus
// tap is not dispatched when the point proof fails.
func TestActCoordinatePointRejectsChangedTextFocusPoint(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(pointWindowCaptureStep(7))
	start := h.startSession()
	// Both revalidation frames must carry the change, so the focus point proof
	// fails on each of them.
	h.device.scriptCaptures(pointWindowCaptureStep(8))

	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "text", Target: &protocol.Target{X: 500, Y: 350}, Text: "hello",
	})
	requireNotExecuted(t, result, protocol.CodeTargetChanged)
	requireRecovery(t, result, protocol.RecoveryEntryRetry, protocol.RecoveryReferenceO, protocol.RecoveryInputEffective, "")
	if len(h.device.taps) != 0 {
		t.Fatalf("focus tap was dispatched: %v", h.device.taps)
	}
	if len(h.device.texts) != 0 {
		t.Fatalf("text was written: %v", h.device.texts)
	}
}

func TestActCoordinatePointWorkTimeoutUnchanged(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.device.scriptCaptures(defaultCaptureStep)

	// A point act still completes within the ordinary work window; this is a
	// guard that the extra projection does not change the phase accounting.
	deadline := time.Now().Add(2 * time.Second)
	result := h.actCoordinate(t, start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 500, Y: 150},
	})
	if time.Now().After(deadline) {
		t.Fatal("coordinate act exceeded the test budget")
	}
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
	}
}

// pointWindowCaptureStep changes only window identity, preserving node content.
func pointWindowCaptureStep(id int) captureStep {
	return func(f *fakeDevice, d device.Display) (device.Capture, error) {
		c, err := f.captureLocked(d)
		c.WindowListKnown = true
		c.Windows = []device.WindowFact{{ID: id, Layer: 1, Bounds: d.Bounds(), Touchable: d.Bounds()}}
		for i := range c.Nodes {
			c.Nodes[i].HasWindowID = true
			c.Nodes[i].WindowID = id
		}
		return c, err
	}
}
func requirePointPlanningWarning(t *testing.T, result *protocol.Result, original *protocol.Node) {
	t.Helper()
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "ambiguous_point" || len(result.Warnings[0].Refs) == 0 {
		t.Fatalf("warning = %+v", result.Warnings)
	}
	refs := map[string]bool{}
	var walk func(*protocol.Node)
	walk = func(n *protocol.Node) {
		refs[n.Ref] = true
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(original)
	for _, ref := range result.Warnings[0].Refs {
		if !refs[ref] {
			t.Fatalf("unpublished warning ref: %s", ref)
		}
	}
}
