package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func visualTextPage() []rawNodeSpec { return baselineRows("row", 12) }

// visualPollutedPage is one card whose source text interleaves zero-width
// padding. Only the public label is cleaned; the raw capture keeps its bytes.
func visualPollutedPage() ([]rawNodeSpec, string) {
	const raw = "个\u200b人\u200b闲\u200b置"
	specs := []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{
			Parent: 0, Class: "android.widget.TextView", Text: raw,
			Bounds: device.Rect{Left: 40, Top: 100, Right: 1040, Bottom: 220},
		},
	}
	return specs, raw
}

func TestFailedTreeObservationOmitsChanges(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	h.device.scriptCaptures(failingCapture())
	result, apiErr := h.engine.Observe(context.Background(), "agent", "PvisualFailed",
		&protocol.ObserveRequest{Reference: start.Observation.ID})
	if apiErr != nil {
		t.Fatalf("observe rejected: %v", apiErr)
	}
	if result.Observation == nil || result.Observation.Status != "failed" {
		t.Fatalf("failed acquisition = %+v", result.Observation)
	}
	requireChanges(t, result.Observation, "", "")
}

func TestPartialObservationOmitsActionChanges(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	result, apiErr := h.engine.Observe(context.Background(), "agent", "PvisualPartial",
		&protocol.ObserveRequest{Reference: start.Observation.ID, Full: true, Image: true})
	if apiErr != nil {
		t.Fatalf("observe rejected: %v", apiErr)
	}
	observation := result.Observation
	if observation == nil || observation.Status != "partial" || observation.Tree == nil ||
		observation.Tree.Full == nil {
		t.Fatalf("partial acquisition = %+v", observation)
	}
	if observation.Image == nil || observation.Image.Error == nil {
		t.Fatalf("partial acquisition lost its image failure: %+v", observation.Image)
	}
	requireChanges(t, observation, "", "")
}

// TestWaitForQueryMatchesPurifiedPublicLabel proves the query contract of the
// condition wait: the literal query is matched against the cleaned public label,
// while the captured source text stays exactly as the device reported it, so act
// revalidation and text read-back keep their original evidence.
func TestWaitForQueryMatchesPurifiedPublicLabel(t *testing.T) {
	h, reference := waitForTestHarness(t)
	specs, raw := visualPollutedPage()
	h.device.scriptCaptures(baselinePageStep(specs))
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		&protocol.WaitForRequest{
			Reference: reference, Target: &protocol.QueryTarget{Text: "个人闲置"}, TimeoutSeconds: 10,
		})
	if apiErr != nil {
		t.Fatalf("wait_for rejected: %v", apiErr)
	}
	if result.Error != nil {
		t.Fatalf("wait_for failed: %+v", result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerExists {
		t.Fatalf("trigger = %+v, want the literal query hit", result.Wait)
	}

	requireChanges(t, result.Observation, "", "")

	h.engine.mu.Lock()
	current := h.engine.current
	h.engine.mu.Unlock()
	if current == nil || current.Projection == nil || current.Projection.Tree == nil {
		t.Fatal("query hit published no public tree")
	}
	label := publicLabelOf(current.Projection.Tree.Root, "个人闲置")
	if label == "" {
		t.Fatalf("public tree did not expose the cleaned label")
	}
	if strings.Contains(label, "\u200b") {
		t.Fatalf("public label kept a zero-width character")
	}
	if current.Projection.Capture == nil {
		t.Fatal("public projection lost its source capture")
	}
	rawKept := false
	for _, node := range current.Projection.Capture.Nodes {
		if node.Text == raw {
			rawKept = true
			break
		}
	}
	if !rawKept {
		t.Fatalf("source capture text was rewritten instead of only re-projected")
	}

	// The same literal query addresses the retained history through inspect, so
	// the cleaned label is the one query surface both tools share.
	inspection, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: current.ID, Target: &protocol.QueryTarget{Text: "个人闲置"},
	})
	if apiErr != nil {
		t.Fatalf("inspect query rejected: %v", apiErr)
	}
	if inspection.Inspection == nil || inspection.Inspection.Total < 1 ||
		inspection.Inspection.Matches == 0 {
		t.Fatalf("inspect query did not match the cleaned label: %+v", inspection.Inspection)
	}
}

// publicLabelOf returns the first public label that contains the folded needle.
func publicLabelOf(root *protocol.Node, needle string) string {
	if root == nil {
		return ""
	}
	for _, value := range root.Label {
		if strings.Contains(value, needle) {
			return value
		}
	}
	for _, child := range root.Children {
		if found := publicLabelOf(child, needle); found != "" {
			return found
		}
	}
	return ""
}
