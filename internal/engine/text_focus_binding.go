package engine

import (
	"regexp"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

var textFocusPollDelays = []time.Duration{60 * time.Millisecond, 120 * time.Millisecond}

const (
	textFocusRecheckMaxElapsed = 1200 * time.Millisecond
	textFocusMaxAttempts       = 3
	maxParentAnchorDepth       = 8
)

// The static plan may authorize a child editor instead of the public ref.
func plannedTextEditor(plan *tapPlan) *device.RawNode {
	if plan == nil {
		return nil
	}
	if plan.colocatedRaw != nil {
		return plan.colocatedRaw
	}
	if plan.delegateRaw != nil {
		return plan.delegateRaw
	}
	return plan.targetRaw
}

// Count before filtering for focus, visibility or other attributes. A second
// copy of the source invalidates the frame even if only one copy is usable.
func uniqueTextSource(c *device.Capture, want *device.RawNode) *device.RawNode {
	if c == nil || want == nil || want.TextSource == "" || !want.HasWindowID || want.WindowID < 0 ||
		want.DisplayID != c.Display.ID || want.Package == "" || want.Package != c.Foreground.Package {
		return nil
	}
	var match *device.RawNode
	for i := range c.Nodes {
		n := &c.Nodes[i]
		if n.TextSource != want.TextSource {
			continue
		}
		if match != nil || !n.HasWindowID || n.WindowID != want.WindowID || n.DisplayID != want.DisplayID ||
			!sameTextSourcePresence(want, n) || !freshTextTargetSafe(n) || n.Truncated || n.EvidenceInvalid ||
			!rectValidOnScreen(n.Bounds, c.Display.Bounds()) {
			return nil
		}
		match = n
	}
	return match
}

func continuedTextSource(before, after *device.Capture, want *device.RawNode) *device.RawNode {
	if before == nil || !textSubmitCaptureTrusted(after, before.Display) || !sameTextTaskContext(before.Foreground, after.Foreground) ||
		uniqueTextSource(before, want) == nil {
		return nil
	}
	return uniqueTextSource(after, want)
}

func conflictingFocusedNodes(c *device.Capture, target *device.RawNode) []*device.RawNode {
	var conflicts []*device.RawNode
	if c == nil || target == nil {
		return conflicts
	}
	for i := range c.Nodes {
		n := &c.Nodes[i]
		if n != target && n.DisplayID == target.DisplayID && n.Editable && n.HasFocused && n.Focused {
			conflicts = append(conflicts, n)
		}
	}
	return conflicts
}

func conflictingTextFocus(c *device.Capture, target *device.RawNode) bool {
	return len(conflictingFocusedNodes(c, target)) > 0
}

var engineWarningRef = regexp.MustCompile(`^n[1-9][0-9]*$`)

// observationRefForRaw maps one live conflict node conservatively back to the
// public ref of the request observation. It prefers a unique non-empty source
// identity, then a unique raw identity with the same bounds, and never returns
// a ref from the fresh frame.
func observationRefForRaw(obs *observationState, node *device.RawNode) (string, bool) {
	if obs == nil || obs.Projection == nil || obs.Projection.Capture == nil || node == nil {
		return "", false
	}
	capture := obs.Projection.Capture
	match := -1
	if node.TextSource != "" {
		count := 0
		for i := range capture.Nodes {
			if capture.Nodes[i].TextSource == node.TextSource {
				count++
				match = i
			}
		}
		if count != 1 {
			match = -1
		}
	}
	if match < 0 {
		want := identityOf(node)
		count := 0
		for i := range capture.Nodes {
			n := &capture.Nodes[i]
			if identityOf(n) == want && n.Bounds == node.Bounds {
				count++
				match = i
			}
		}
		if count != 1 {
			match = -1
		}
	}
	if match < 0 {
		return "", false
	}
	ref := ""
	for candidate, index := range obs.Projection.Source {
		if index != match {
			continue
		}
		if ref != "" || !engineWarningRef.MatchString(candidate) {
			return "", false
		}
		ref = candidate
	}
	for candidate, index := range obs.Projection.ContextSource {
		if index != match {
			continue
		}
		if ref != "" || !engineWarningRef.MatchString(candidate) {
			return "", false
		}
		ref = candidate
	}
	if ref == "" {
		return "", false
	}
	return ref, true
}

// detectTextFocusConflict reports whether the bound frame contains other
// focused editable nodes on the same display and, when every conflict maps
// uniquely back to the request observation, their public refs.
func detectTextFocusConflict(obs *observationState, capture *device.Capture,
	target *device.RawNode) ([]string, bool) {
	conflicts := conflictingFocusedNodes(capture, target)
	if len(conflicts) == 0 {
		return nil, false
	}
	refs := make([]string, 0, len(conflicts))
	seen := map[string]bool{}
	for _, conflict := range conflicts {
		ref, ok := observationRefForRaw(obs, conflict)
		if !ok {
			return nil, true
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if len(refs) < 3 {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 {
		return nil, true
	}
	return refs, true
}

// expandedTextGeometry permits vertical movement and growth while still
// requiring the new field to cover at least half of the old horizontal span.
func expandedTextGeometry(oldRect, freshRect device.Rect) bool {
	oldWidth, oldHeight := oldRect.Width(), oldRect.Height()
	freshWidth, freshHeight := freshRect.Width(), freshRect.Height()
	if oldWidth <= 0 || oldHeight <= 0 || freshWidth <= 0 || freshHeight <= 0 {
		return false
	}
	if freshWidth < oldWidth-max(8, oldWidth/5) || freshHeight < oldHeight-max(8, oldHeight/5) {
		return false
	}
	interW := min(oldRect.Right, freshRect.Right) - max(oldRect.Left, freshRect.Left)
	return interW > 0 && interW*2 >= oldWidth
}

// isRawWindowRoot recognizes both single-window roots and the real window
// roots immediately below a synthetic display root, as in lineageL1.
func isRawWindowRoot(capture *device.Capture, index int) bool {
	if capture == nil || index < 0 || index >= len(capture.Nodes) {
		return true
	}
	node := &capture.Nodes[index]
	return index == capture.Root || node.Parent == -1 || isSyntheticDisplayRoot(node) ||
		(node.Parent >= 0 && node.Parent < len(capture.Nodes) && isSyntheticDisplayRoot(&capture.Nodes[node.Parent]))
}

func textParentAnchorBoundary(node *device.RawNode) bool {
	return node.Editable || (node.HasScrollable && node.Scrollable)
}

func nearestParentResourceAnchor(capture *device.Capture, wantIdx int) *device.RawNode {
	want := &capture.Nodes[wantIdx]
	seen := map[int]struct{}{wantIdx: {}}
	parent := want.Parent
	for range maxParentAnchorDepth {
		if isRawWindowRoot(capture, parent) {
			break
		}
		if _, visited := seen[parent]; visited {
			break
		}
		seen[parent] = struct{}{}
		ancestor := &capture.Nodes[parent]
		if textParentAnchorBoundary(ancestor) {
			break
		}
		if ancestor.DisplayID == want.DisplayID && ancestor.Package == want.Package {
			if _, ok := effectiveResourceID(ancestor); ok {
				return ancestor
			}
		}
		parent = ancestor.Parent
	}
	return nil
}

func uniqueTextParentAnchor(capture *device.Capture, anchor *device.RawNode) int {
	anchorRes, ok := effectiveResourceID(anchor)
	if !ok {
		return -1
	}
	match := -1
	for index := range capture.Nodes {
		node := &capture.Nodes[index]
		nodeRes, nok := effectiveResourceID(node)
		if node.DisplayID != anchor.DisplayID || node.Package != anchor.Package ||
			node.ClassName != anchor.ClassName || !nok || nodeRes != anchorRes ||
			isRawWindowRoot(capture, index) || textParentAnchorBoundary(node) {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = index
	}
	return match
}

// uniqueTextDescendant checks the editable class before any focus or source
// filtering. An editable descendant can match, but its children are off limits.
func uniqueTextDescendant(capture *device.Capture, parent int, want *device.RawNode) int {
	if parent < 0 {
		return -1
	}
	seen := map[int]struct{}{parent: {}}
	match := -1
	var visit func(index, depth int) bool
	visit = func(index, depth int) bool {
		if index < 0 || index >= len(capture.Nodes) {
			return false
		}
		if _, visited := seen[index]; visited {
			return false
		}
		seen[index] = struct{}{}
		node := &capture.Nodes[index]
		if node.Editable && node.DisplayID == want.DisplayID && node.Package == want.Package &&
			node.ClassName == want.ClassName {
			if match >= 0 {
				return false
			}
			match = index
		}
		if depth == maxParentAnchorDepth || textParentAnchorBoundary(node) {
			return true
		}
		for _, child := range node.Children {
			if !visit(child, depth+1) {
				return false
			}
		}
		return true
	}
	for _, child := range capture.Nodes[parent].Children {
		if !visit(child, 1) {
			return -1
		}
	}
	return match
}

func bindFocusedTextByParentAnchor(original, fresh *device.Capture, wantIdx int, want *device.RawNode) (textBinding, bool) {
	anchor := nearestParentResourceAnchor(original, wantIdx)
	if anchor == nil {
		return textBinding{}, false
	}
	oldParent := uniqueTextParentAnchor(original, anchor)
	if uniqueTextDescendant(original, oldParent, want) != wantIdx {
		return textBinding{}, false
	}
	freshParent := uniqueTextParentAnchor(fresh, anchor)
	candIdx := uniqueTextDescendant(fresh, freshParent, want)
	if candIdx < 0 {
		return textBinding{}, false
	}
	cand := &fresh.Nodes[candIdx]
	if !sameTextSourcePresence(want, cand) || !textCandidateSafe(cand) ||
		!rectValidOnScreen(cand.Bounds, fresh.Display.Bounds()) ||
		(!sameHorizontalBand(want.Bounds, cand.Bounds) && !expandedTextGeometry(want.Bounds, cand.Bounds)) {
		return textBinding{}, false
	}
	return textBinding{raw: cand, mode: textParentAnchor, capture: fresh}, true
}

func (e *Engine) logTextFocus(operationID string, mode textBindingMode, attempt int, elapsed time.Duration, apiErr *protocol.APIError) {
	outcome, reason := "proven", ""
	if apiErr != nil {
		mode = "none"
		outcome, reason = OutcomeUncertain, textReasonFocusUnconfirmed
		if apiErr.Details != nil {
			if detail, ok := apiErr.Details["reason"].(string); ok && detail != "" {
				reason = detail
			}
		}
		if apiErr.Code == protocol.CodeStopped {
			outcome, reason = "stopped", textReasonAuthorizationRevoked
		}
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", operationID),
		eventlog.Str("mode", string(mode)),
		eventlog.Int("attempt", attempt),
		eventlog.Str("outcome", outcome),
		eventlog.Duration("ms", elapsed),
	}
	if reason != "" {
		fields = append(fields, eventlog.Str("reason", reason))
	}
	e.log.Event(eventlog.Debug, "engine.text.focus", fields...)
}
