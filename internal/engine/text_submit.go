package engine

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

var textVerifyDelays = []time.Duration{40 * time.Millisecond, 80 * time.Millisecond, 150 * time.Millisecond}

const textVerifyMaxElapsed = 1000 * time.Millisecond

const (
	textMismatchClearedNonEmpty    = "cleared_non_empty"
	textMismatchDecoratedPrefix    = "suspected_decorated_prefix"
	textMismatchWhitespace         = "whitespace_normalized"
	textMismatchLengthChanged      = "length_changed"
	textMismatchContentChanged     = "content_changed"
	textUnavailableNodeStale       = "node_stale"
	textUnavailableReadbackTimeout = "readback_timeout"
	textUnavailableReadbackFailed  = "readback_failed"
	textLogReadbackUnavailable     = "readback_unavailable"
	textLogReadbackMismatch        = "readback_mismatch"
)

// readbackMatches is the single readback agreement predicate for one write.
// A write that the device did not accept (writeAccepted == false) never matches.
// hintMatchesText is trusted only for an empty write that the device accepted.
func readbackMatches(expected string, value *string, hintMatches bool, writeAccepted bool) bool {
	if !writeAccepted || value == nil {
		return false
	}
	if *value == expected {
		return true
	}
	return expected == "" && hintMatches
}

// classifyReadbackMismatch orders the closed mismatch reasons without exposing
// any text: an empty expectation that stays non-empty is cleared_non_empty;
// equal whitespace-collapsed fields are whitespace_normalized; a changed code
// point length is length_changed; everything else is content_changed.
func classifyReadbackMismatch(expected, actual string) (reason string, expectedLen, actualLen int) {
	expectedLen = utf8.RuneCountInString(expected)
	actualLen = utf8.RuneCountInString(actual)
	switch {
	case expected == "":
		reason = textMismatchClearedNonEmpty
	case strings.Join(strings.Fields(expected), " ") == strings.Join(strings.Fields(actual), " "):
		reason = textMismatchWhitespace
	case expectedLen != actualLen:
		reason = textMismatchLengthChanged
	default:
		reason = textMismatchContentChanged
	}
	return reason, expectedLen, actualLen
}

// A hint shown before this write may explain a mismatch, but the same
// readback can also be the actual buffer. Never use this to confirm a write.
func classifyWriteMismatch(expected, actual string, before *string) (string, int, int) {
	if before != nil && *before != "" && expected != "" {
		if rest, ok := strings.CutPrefix(actual, *before); ok && rest == expected {
			return textMismatchDecoratedPrefix, utf8.RuneCountInString(expected), utf8.RuneCountInString(actual)
		}
	}
	return classifyReadbackMismatch(expected, actual)
}

type textVerifyOutcome struct {
	matched       bool
	unavailable   bool
	writeAccepted bool
	reason        string
	expectedLen   int
	actualLen     int
	count         *int
	apiErr        *protocol.APIError
}

func (o textVerifyOutcome) genericReason() string {
	if o.unavailable {
		return textLogReadbackUnavailable
	}
	return textLogReadbackMismatch
}

func (o textVerifyOutcome) warning() *protocol.WarningView {
	if o.matched || o.apiErr != nil {
		return nil
	}
	if o.unavailable {
		return &protocol.WarningView{
			Code: "text_readback_unavailable", Stage: textStageVerify, Reason: o.reason,
		}
	}
	expectedLen, actualLen := o.expectedLen, o.actualLen
	return &protocol.WarningView{
		Code: "text_readback_mismatch", Stage: textStageVerify, Reason: o.reason,
		ExpectedLen: &expectedLen, ActualLen: &actualLen,
	}
}

func stringPointer(value string) *string {
	copied := value
	return &copied
}

func intPointer(value int) *int {
	copied := value
	return &copied
}

// verifyTextWriteReadback performs the lightweight direct readback of the
// accepted set response and, when it does not match, at most three bounded
// read-only polls. It never moves a cursor and never mutates the device. A
// source node that disappears after the write stops immediately as node_stale;
// the legacy target keeps its single read-only post-write rebind.
func (e *Engine) verifyTextWriteReadback(work *workState, op *operationState, session *sessionState,
	obs *observationState, bound *textBinding, text string, result device.TextResult) (out textVerifyOutcome) {
	started := time.Now()
	mode, attempt := "direct", 0
	writeAccepted := result.Accepted
	defer func() {
		out.writeAccepted = writeAccepted
		e.logTextVerify(op, mode, attempt, time.Since(started), out)
	}()
	if readbackMatches(text, result.Value, result.HintMatchesText, writeAccepted) {
		return textVerifyOutcome{matched: true, writeAccepted: writeAccepted}
	}

	mode = "poll"
	deadline := started.Add(textVerifyMaxElapsed)
	var before *string
	if bound.raw.TextSource != "" && writeAccepted {
		before = result.TextBeforeWhenShowingHint
	}
	lastValue := (*string)(nil)
	lastMismatchReason := ""
	lastMismatchExpected, lastMismatchActual := 0, 0
	lastValueCount := 1
	lastUnavailable := ""
	lastCount := result.CandidateCount
	if lastCount <= 0 {
		lastCount = 1
	}
	if result.Value != nil {
		lastValue = stringPointer(*result.Value)
		lastValueCount = lastCount
		lastMismatchReason, lastMismatchExpected, lastMismatchActual =
			classifyWriteMismatch(text, *result.Value, before)
	} else {
		lastUnavailable = textUnavailableReadbackFailed
		lastValue = nil
	}

	for _, delay := range textVerifyDelays {
		if !e.textSubmitWorkUsable(work) {
			return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		if !pauseInterruptible(work.Ctx, min(delay, remaining)) || !e.textSubmitWorkUsable(work) {
			return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
		}
		if time.Until(deadline) <= 0 {
			break
		}
		attempt++
		readCtx, cancel := context.WithDeadline(work.Ctx, deadline)
		read, readErr := e.dev.GetTextOnDisplay(readCtx, textTargetOf(bound.raw, session.Display))
		readTimedOut := readCtx.Err() == context.DeadlineExceeded
		cancel()
		if !e.textSubmitWorkUsable(work) {
			return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
		}
		if readErr != nil {
			if readTimedOut || time.Until(deadline) <= 0 {
				lastUnavailable = textUnavailableReadbackTimeout
				break
			}
			lastUnavailable = textUnavailableReadbackFailed
			continue
		}
		switch read.CandidateCount {
		case 1:
			lastCount = 1
			if readbackMatches(text, read.Value, read.HintMatchesText, writeAccepted) {
				return textVerifyOutcome{matched: true}
			}
			if read.Value != nil {
				lastValue = stringPointer(*read.Value)
				lastValueCount = 1
				lastMismatchReason, lastMismatchExpected, lastMismatchActual =
					classifyWriteMismatch(text, *read.Value, before)
			} else {
				lastUnavailable = textUnavailableReadbackFailed
			}
		case 0:
			lastCount = 0
			if bound.raw.TextSource != "" {
				return textVerifyOutcome{
					unavailable: true, reason: textUnavailableNodeStale,
					count: intPointer(0),
				}
			}
			mode = "rebind"
			rebound := e.verifyViaPostWriteRebind(work, op, session, obs, bound, text,
				writeAccepted, deadline)
			if rebound.apiErr != nil || rebound.matched ||
				!rebound.unavailable || rebound.reason == textUnavailableNodeStale ||
				lastValue == nil {
				return rebound
			}
			return textVerifyOutcome{
				reason: lastMismatchReason, expectedLen: lastMismatchExpected,
				actualLen: lastMismatchActual, count: intPointer(lastValueCount),
			}
		default:
			lastCount = read.CandidateCount
			lastUnavailable = textUnavailableReadbackFailed
		}
		if time.Until(deadline) <= 0 {
			break
		}
	}

	if lastUnavailable == textUnavailableNodeStale {
		return textVerifyOutcome{
			unavailable: true, reason: textUnavailableNodeStale,
			count: intPointer(lastCount),
		}
	}
	if lastValue != nil {
		return textVerifyOutcome{
			reason: lastMismatchReason, expectedLen: lastMismatchExpected,
			actualLen: lastMismatchActual, count: intPointer(lastValueCount),
		}
	}
	if lastUnavailable == "" {
		if time.Until(deadline) <= 0 {
			lastUnavailable = textUnavailableReadbackTimeout
		} else {
			lastUnavailable = textUnavailableReadbackFailed
		}
	}
	return textVerifyOutcome{
		unavailable: true, reason: lastUnavailable, count: intPointer(lastCount),
	}
}

// verifyViaPostWriteRebind keeps the one bounded read-only post-write rebind
// for the legacy non-source target only.
func (e *Engine) verifyViaPostWriteRebind(work *workState, op *operationState, session *sessionState,
	obs *observationState, bound *textBinding, text string, writeAccepted bool,
	deadline time.Time) textVerifyOutcome {
	if !e.textSubmitWorkUsable(work) {
		return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
	}
	if obs == nil {
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackFailed}
	}
	if time.Until(deadline) <= 0 {
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackTimeout}
	}
	readCtx, cancel := context.WithDeadline(work.Ctx, deadline)
	defer cancel()
	afterWrite, captureErr := e.dev.Capture(readCtx, session.Display)
	if !e.textSubmitWorkUsable(work) {
		return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
	}
	if captureErr != nil || readCtx.Err() != nil ||
		!textSubmitCaptureTrusted(&afterWrite, session.Display) ||
		!e.textSubmitDisplayCurrent(work, session.Display) {
		if readCtx.Err() == context.DeadlineExceeded || time.Until(deadline) <= 0 {
			return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackTimeout}
		}
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackFailed}
	}
	if _, topologyErr := validateTapRawTopology(&afterWrite); topologyErr != nil {
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackFailed}
	}
	if !sameTextTaskContext(obs.Foreground, afterWrite.Foreground) {
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackFailed}
	}
	if err := prepareCaptureTap(readCtx, &afterWrite); err != nil {
		if !e.textSubmitWorkUsable(work) {
			return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
		}
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackFailed}
	}
	rebound, ok := rebindPostWriteTextTarget(bound.capture, bound.raw, &afterWrite, text)
	if !e.textSubmitWorkUsable(work) {
		return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
	}
	if time.Until(deadline) <= 0 {
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackTimeout}
	}
	if !ok {
		return textVerifyOutcome{unavailable: true, reason: textUnavailableNodeStale, count: intPointer(0)}
	}

	read, readErr := e.dev.GetTextOnDisplay(readCtx, textTargetOf(rebound, session.Display))
	if !e.textSubmitWorkUsable(work) {
		return textVerifyOutcome{apiErr: e.textVerifyAuthorityError(op, work)}
	}
	if readErr != nil {
		if readCtx.Err() == context.DeadlineExceeded || time.Until(deadline) <= 0 {
			return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackTimeout}
		}
		return textVerifyOutcome{unavailable: true, reason: textUnavailableReadbackFailed}
	}
	switch read.CandidateCount {
	case 1:
		if readbackMatches(text, read.Value, read.HintMatchesText, writeAccepted) {
			bound.raw, bound.capture = rebound, &afterWrite
			return textVerifyOutcome{matched: true}
		}
		if read.Value == nil {
			return textVerifyOutcome{
				unavailable: true, reason: textUnavailableReadbackFailed, count: intPointer(1),
			}
		}
		reason, expectedLen, actualLen := classifyReadbackMismatch(text, *read.Value)
		return textVerifyOutcome{
			reason: reason, expectedLen: expectedLen, actualLen: actualLen,
			count: intPointer(1),
		}
	case 0:
		return textVerifyOutcome{
			unavailable: true, reason: textUnavailableNodeStale, count: intPointer(0),
		}
	default:
		return textVerifyOutcome{
			unavailable: true, reason: textUnavailableReadbackFailed,
			count: intPointer(read.CandidateCount),
		}
	}
}

func (e *Engine) textVerifyStopped(op *operationState) *protocol.APIError {
	return e.textError(op, 409, protocol.CodeStopped, "原工作已撤销",
		e.textCurrentStage(op), textReasonAuthorizationRevoked, OutcomeUncertain, nil)
}

// textVerifyAuthorityError projects an unusable work position during write
// verification: a live session whose own work budget ran out reports
// deadline_exceeded; a revoked session or other lost authority reports
// control_revoked.
func (e *Engine) textVerifyAuthorityError(op *operationState, work *workState) *protocol.APIError {
	e.mu.Lock()
	revoked, deadline := e.textDeliveryAuthorityLocked(work, time.Now())
	e.mu.Unlock()
	if deadline && !revoked {
		return e.textError(op, 409, protocol.CodeTextResultUnknown, "文字写入结果无法确认",
			textStageVerify, textReasonDeadlineExceeded, OutcomeUncertain, nil)
	}
	return e.textVerifyStopped(op)
}

func (e *Engine) logTextVerify(op *operationState, mode string, attempt int, elapsed time.Duration,
	outcome textVerifyOutcome) {
	if e.log == nil {
		return
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", op.ID),
		eventlog.Str("mode", mode),
		eventlog.Int("attempt", attempt),
		eventlog.Duration("ms", elapsed),
	}
	var resultOutcome, reason string
	var count *int
	switch {
	case outcome.apiErr != nil:
		resultOutcome = OutcomeUncertain
		if outcome.apiErr.Code == protocol.CodeStopped {
			resultOutcome = "stopped"
		}
		if outcome.apiErr.Details != nil {
			reason, _ = outcome.apiErr.Details["reason"].(string)
			if c, ok := outcome.apiErr.Details["candidate_count"].(int); ok {
				count = &c
			}
		}
	case outcome.matched:
		resultOutcome = OutcomeExecuted
		count = intPointer(1)
	case outcome.writeAccepted:
		resultOutcome = OutcomeExecuted
		reason = outcome.genericReason()
		count = outcome.count
	default:
		resultOutcome = OutcomeUncertain
		reason = outcome.genericReason()
		count = outcome.count
	}
	fields = append(fields, eventlog.Str("outcome", resultOutcome))
	if reason != "" {
		fields = append(fields, eventlog.Str("reason", reason))
	}
	if count != nil {
		fields = append(fields, eventlog.Int("count", *count))
	}
	e.log.Event(eventlog.Debug, "engine.text.verify", fields...)
}

// textSubmitRetryDelay bounds the one post-write re-capture a node submit tap
// may use. It covers an App enabling a greyed button and the keyboard animation
// settling without turning a definite rejection into a retry loop.
const textSubmitRetryDelay = 150 * time.Millisecond

// textSubmitMaxCaptures is the first post-write frame plus at most one retry.
const textSubmitMaxCaptures = 2

// textSubmitPlan is the immutable static plan of one text submit node target.
// initiallyDisabled records whether the actual execution target was explicitly
// disabled before the write: only that fact permits (and requires) a fresh
// disabled->enabled transition after the write.
type textSubmitPlan struct {
	ref               string
	tap               *tapPlan
	initiallyDisabled bool
}

// planTextSubmitRef statically plans the submit="n..." tap through the complete
// tap planner with the bubble=true semantics. It runs before claiming the
// observation, performs no device I/O, and is the only place that relaxes the
// initial enabled gate for a text submit target.
func planTextSubmitRef(obs *observationState,
	operation *protocol.Operation) (*textSubmitPlan, *protocol.APIError) {
	if operation == nil || operation.Type != "text" || !operation.IsSubmitTap() {
		return nil, nil
	}
	ref := operation.EffectiveSubmit()
	if ref == "" || ref == protocol.SubmitEnterKey {
		return nil, nil
	}
	// A synthetic tap operation reuses the one static tap planner: bubble is
	// effectively true for submit, and allowInitiallyDisabled is the only
	// relaxed gate. Every other structural/capability/safe-point check is
	// identical to an ordinary ref tap.
	submitOp := &protocol.Operation{
		Type:      "tap",
		Target:    &protocol.Target{UseRef: true, Ref: ref},
		Bubble:    true,
		HasBubble: true,
	}
	_, _, plan, apiErr := staticTapRefCheckWithOptions(obs, submitOp,
		tapPlanOptions{allowInitiallyDisabled: true})
	if apiErr != nil {
		return nil, apiErr
	}
	if plan == nil {
		return nil, tapHierarchyError()
	}
	return &textSubmitPlan{
		ref:               ref,
		tap:               plan,
		initiallyDisabled: tapPlanInitiallyDisabled(plan),
	}, nil
}

// tapPlanInitiallyDisabled reports the explicit pre-write disabled fact of the
// actual execution target. Unknown enabled state is never treated as disabled.
func tapPlanInitiallyDisabled(plan *tapPlan) bool {
	raw := tapPlanExecutionRaw(plan)
	return raw != nil && raw.HasEnabled && !raw.Enabled
}

// sameVerticalBandResize is the post-write rebind geometry for a field whose
// top and bottom barely moved while its horizontal extent shrank or grew (the
// inline clear button appearing inside a search box). It is deliberately
// narrower than sameHorizontalBand: only the X extent may change materially.
func sameVerticalBandResize(a, b device.Rect) bool {
	if a.Width() <= 0 || b.Width() <= 0 || a.Height() <= 0 || b.Height() <= 0 {
		return false
	}
	tolY := max(8, max(a.Height(), b.Height())/5)
	if absInt(a.Top-b.Top) > tolY || absInt(a.Bottom-b.Bottom) > tolY {
		return false
	}
	if absInt(a.Height()-b.Height()) > tolY {
		return false
	}
	inter := a.Intersect(b)
	if inter.Empty() {
		return false
	}
	return inter.Width()*2 >= min(a.Width(), b.Width())
}

// textWriteCandidateSafe is the post-write identity/state filter for the one
// rebound input. It is stricter than textCandidateSafe because a fresh capture
// after the write must still prove focus, enablement and a non-password field.
func textWriteCandidateSafe(node *device.RawNode) bool {
	return node != nil && node.Visible && node.Editable &&
		node.HasFocused && node.Focused &&
		node.HasEnabled && node.Enabled &&
		node.HasPassword && !node.Password
}

// textWriteAnchorCount counts the same-display/package/class editable nodes
// that carry the exact anchor field named by want. It compares the chosen
// field directly instead of re-deriving an anchor precedence: a description
// anchor stays a description anchor even when the fresh frame adds a
// resource-id to the same field.
func textWriteAnchorCount(capture *device.Capture, want *device.RawNode,
	kind string, anchor optionalString) int {
	if capture == nil || want == nil || capture.Display.ID != want.DisplayID {
		return 0
	}
	count := 0
	for index := range capture.Nodes {
		node := &capture.Nodes[index]
		if node.DisplayID != want.DisplayID || !node.Editable ||
			node.Package != want.Package || node.ClassName != want.ClassName {
			continue
		}
		switch kind {
		case "resource":
			if res, ok := effectiveResourceID(node); ok && res == anchor.value {
				count++
			}
		case "description":
			if node.DescSet && node.Description == anchor.value {
				count++
			}
		}
	}
	return count
}

// textWriteAnchorMatch applies the direct field comparison of the chosen
// anchor to one post-write candidate.
func textWriteAnchorMatch(node *device.RawNode, kind string, anchor optionalString) bool {
	if node == nil {
		return false
	}
	switch kind {
	case "resource":
		res, ok := effectiveResourceID(node)
		return ok && res == anchor.value
	case "description":
		return node.DescSet && node.Description == anchor.value
	}
	return false
}

// textWriteGeometryCompatible is the three-way post-write geometry gate:
// keyboard vertical shift, inline resize, or a plain overlap.
func textWriteGeometryCompatible(oldBounds, newBounds device.Rect) bool {
	return sameHorizontalBand(oldBounds, newBounds) ||
		sameVerticalBandResize(oldBounds, newBounds) ||
		overlapRatio(oldBounds, newBounds) >= 0.5
}

// textWriteBoundsUsable requires a positive-area rectangle with at least one
// clipped pixel on the target screen. A focused field may be partially clipped
// by the keyboard, so full containment is not required for the write-after
// anchor; a rectangle with no on-screen intersection can never name it.
func textWriteBoundsUsable(bounds, screen device.Rect) bool {
	if bounds.Empty() || screen.Empty() {
		return false
	}
	return !bounds.Intersect(screen).Empty()
}

// rebindPostWriteTextTarget performs the single bounded write-after rebind of
// the input that carried the confirmed write. Anchor uniqueness is counted in
// both the pre-write frame and the fresh frame so two same-shaped fields can
// never be disambiguated by the write itself. Without an anchor, the global
// count of safe same-source fields with the exact text is decided before any
// geometry is considered, so a far-away duplicate can never be filtered away by
// distance. Empty text is a legal write value and is treated like any other.
func rebindPostWriteTextTarget(before *device.Capture, want *device.RawNode,
	afterWrite *device.Capture, text string) (*device.RawNode, bool) {
	return rebindPostWriteTextTargetWithMode(before, want, afterWrite, text, false)
}

func rebindPostWriteTextTargetWithMode(before *device.Capture, want *device.RawNode,
	afterWrite *device.Capture, text string, allowAnchoredTextMismatch bool) (*device.RawNode, bool) {
	if before == nil || want == nil || afterWrite == nil ||
		before.Display.ID != afterWrite.Display.ID ||
		want.DisplayID != afterWrite.Display.ID {
		return nil, false
	}
	screen := afterWrite.Display.Bounds()
	if !textWriteBoundsUsable(want.Bounds, screen) {
		return nil, false
	}
	kind, anchor, hasAnchor := stableTextAnchor(want)
	if hasAnchor {
		if textWriteAnchorCount(before, want, kind, anchor) != 1 ||
			textWriteAnchorCount(afterWrite, want, kind, anchor) != 1 {
			return nil, false
		}
	}
	var matched []*device.RawNode
	for i := range afterWrite.Nodes {
		node := &afterWrite.Nodes[i]
		if node.DisplayID != want.DisplayID || !textWriteCandidateSafe(node) ||
			node.Package != want.Package || node.ClassName != want.ClassName ||
			!textWriteBoundsUsable(node.Bounds, screen) {
			continue
		}
		if !(hasAnchor && allowAnchoredTextMismatch) && (!node.TextSet || node.Text != text) {
			continue
		}
		if hasAnchor && !textWriteAnchorMatch(node, kind, anchor) {
			continue
		}
		if hasAnchor && !textWriteGeometryCompatible(want.Bounds, node.Bounds) {
			continue
		}
		matched = append(matched, node)
	}
	if len(matched) != 1 {
		return nil, false
	}
	if !hasAnchor && !textWriteGeometryCompatible(want.Bounds, matched[0].Bounds) {
		return nil, false
	}
	return matched[0], true
}

// textSubmitCaptureTrusted requires the post-write frame to carry the exact
// display identity and geometry the submission was authorized for, with no
// conflicting display readings. A frame from another display instance, another
// orientation or with a display conflict cannot name the same window.
func textSubmitCaptureTrusted(capture *device.Capture, display device.Display) bool {
	return capture != nil && capture.Display.ID == display.ID &&
		capture.Display.Generation == display.Generation &&
		sameScreenGeometry(capture.Display, display) &&
		!capture.DisplayEvidence.Conflict
}

// textSubmitDisplayCurrent compares the admission-time display snapshot with
// the live session display. A recreated or switched display invalidates every
// pending submission primitive: the capture adapter stamps the requested
// display, so only the live session can prove the generation did not change.
func (e *Engine) textSubmitDisplayCurrent(work *workState, display device.Display) bool {
	current := e.sessionForWork(work)
	return current != nil && current.Display.ID == display.ID &&
		current.Display.Generation == display.Generation &&
		sameScreenGeometry(current.Display, display)
}

// textSubmitError builds the one controlled partial submission error. The
// confirmed write stays executed; only the submission is not_executed.
func (e *Engine) textSubmitError(op *operationState, reason string, count *int) *protocol.APIError {
	return e.textError(op, 409, protocol.CodeTextSubmitNotExecuted,
		"文字已写入、提交未执行（提交目标或上下文未确认）；若已返回新 O 请先读新页（否则按 recovery 刷新）核对全文与按钮，仅确认未提交且授权仍在时单独补交，勿重写文字", textStageSubmit, reason, OutcomePartial, count)
}

// textSubmitStopped is the STOP-first projection of a confirmed write whose
// submission definitely never left the engine.
func (e *Engine) textSubmitStopped(op *operationState, capture *device.Capture) (string, *device.Capture, *protocol.APIError) {
	return OutcomePartial, capture, e.textError(op, 409, protocol.CodeStopped,
		"原工作已撤销", textStageSubmit, textReasonAuthorizationRevoked,
		OutcomePartial, nil)
}

// textSubmitWorkUsable re-checks the original work immediately before one
// authorized submission step. A revoked or cancelled context always wins.
func (e *Engine) textSubmitWorkUsable(work *workState) bool {
	return work != nil && !e.workRevoked(work) && work.Ctx != nil && work.Ctx.Err() == nil
}

// focusedSubmitTarget locates the one still-focused field for the enter_key
// collision recheck. It never mutates the binding or the fresh frame.
func focusedSubmitTarget(bound textBinding, fresh *device.Capture, text string) (*device.RawNode, bool) {
	if fresh == nil || bound.raw == nil {
		return nil, false
	}
	if bound.raw.TextSource != "" {
		node := uniqueTextSource(fresh, bound.raw)
		if node == nil || !textWriteCandidateSafe(node) {
			return nil, false
		}
		return node, true
	}
	rebound, ok := rebindPostWriteTextTargetWithMode(bound.capture, bound.raw, fresh, text, true)
	if !ok || !textWriteCandidateSafe(rebound) {
		return nil, false
	}
	return rebound, true
}

// dispatchTextEnterSubmit runs the enter_key submission path. The write is
// already confirmed. It performs one foreground check, one target liveness and
// focus check (without requiring readback equality), keeps the one legacy
// non-source post-write rebind (writing it back to bound), optionally rechecks
// a focus conflict on a fresh frame, supplements a late verify warning only
// when verify matched, and then sends at most one ENTER.
func (e *Engine) dispatchTextEnterSubmit(work *workState, op *operationState, session *sessionState,
	obs *observationState, bound *textBinding, text string, verifyMatched bool,
	writeBefore *string) (outcome string, outCapture *device.Capture, preEnterValue *string,
	apiErr *protocol.APIError) {
	keyAttempted := false
	defer func() {
		if !keyAttempted && outcome == OutcomePartial {
			e.emitWorkHudIgnoringDeadline(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
				return buildKeyHudEvent(d, op.ID, "ENTER", nil, protocol.PreviewHudStagePartial)
			})
		}
	}()
	if bound == nil || bound.raw == nil {
		return OutcomePartial, nil, nil, e.textSubmitError(op, textReasonSubmitTargetUnconfirmed, nil)
	}
	if !e.textSubmitWorkUsable(work) {
		out, cap, err := e.textSubmitStopped(op, nil)
		return out, cap, nil, err
	}
	if !e.setTextStage(work, op, textStageSubmit) {
		out, cap, err := e.textSubmitStageLost(work, op, nil)
		return out, cap, nil, err
	}
	foreground, foregroundErr := e.dev.Foreground(work.Ctx, session.Display.ID)
	if foregroundErr != nil || !sameTextTaskContext(obs.Foreground, foreground) {
		if !e.textSubmitWorkUsable(work) {
			out, cap, err := e.textSubmitStopped(op, nil)
			return out, cap, nil, err
		}
		return OutcomePartial, nil, nil, e.textSubmitError(op,
			textReasonSubmitContextUnconfirmed, nil)
	}
	if !e.textSubmitWorkUsable(work) {
		out, cap, err := e.textSubmitStopped(op, nil)
		return out, cap, nil, err
	}

	read, readErr := e.getTextOnDisplayBounded(work.Ctx, textTargetOf(bound.raw, session.Display))
	if !e.textSubmitWorkUsable(work) {
		out, cap, err := e.textSubmitStopped(op, nil)
		return out, cap, nil, err
	}
	var finalRead device.TextResult
	if bound.raw.TextSource != "" {
		// Source-bound paths never fall into the legacy rebind. Any failure,
		// including CandidateCount == 0 or a lost focus fact, withholds ENTER.
		if readErr != nil || read.CandidateCount != 1 {
			var count *int
			if readErr == nil {
				c := read.CandidateCount
				count = &c
			}
			return OutcomePartial, nil, nil, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, count)
		}
		one := 1
		if !read.Focused {
			return OutcomePartial, nil, nil, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, &one)
		}
		finalRead = read
	} else if readErr == nil && read.CandidateCount == 1 {
		finalRead = read
	} else {
		var count *int
		if readErr == nil {
			c := read.CandidateCount
			count = &c
		}
		if readErr != nil || read.CandidateCount != 0 {
			return OutcomePartial, nil, nil, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, count)
		}

		startedCapture := time.Now()
		afterWrite, captureErr := e.dev.Capture(work.Ctx, session.Display)
		e.finishStage(work, stageCapture, startedCapture)
		if captureErr != nil {
			if !e.textSubmitWorkUsable(work) {
				out, cap, err := e.textSubmitStopped(op, nil)
				return out, cap, nil, err
			}
			zero := 0
			return OutcomePartial, nil, nil, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, &zero)
		}
		if !e.textSubmitWorkUsable(work) {
			out, cap, err := e.textSubmitStopped(op, &afterWrite)
			return out, cap, nil, err
		}
		if !textSubmitCaptureTrusted(&afterWrite, session.Display) ||
			!e.textSubmitDisplayCurrent(work, session.Display) {
			return OutcomePartial, &afterWrite, nil, e.textSubmitError(op,
				textReasonSubmitContextUnconfirmed, nil)
		}
		if _, topologyErr := validateTapRawTopology(&afterWrite); topologyErr != nil {
			return OutcomePartial, &afterWrite, nil, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, nil)
		}
		if !sameTextTaskContext(obs.Foreground, afterWrite.Foreground) {
			return OutcomePartial, &afterWrite, nil, e.textSubmitError(op,
				textReasonSubmitContextUnconfirmed, nil)
		}
		if err := prepareCaptureTap(work.Ctx, &afterWrite); err != nil {
			if !e.textSubmitWorkUsable(work) {
				out, cap, err := e.textSubmitStopped(op, nil)
				return out, cap, nil, err
			}
			return OutcomePartial, nil, nil, e.textSubmitError(op, textReasonSubmitTargetUnconfirmed, nil)
		}
		rebound, ok := rebindPostWriteTextTargetWithMode(bound.capture, bound.raw, &afterWrite, text, true)
		if !ok {
			zero := 0
			return OutcomePartial, &afterWrite, nil, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, &zero)
		}
		if !e.textSubmitWorkUsable(work) {
			out, cap, err := e.textSubmitStopped(op, &afterWrite)
			return out, cap, nil, err
		}
		read2, read2Err := e.getTextOnDisplayBounded(work.Ctx,
			textTargetOf(rebound, session.Display))
		if !e.textSubmitWorkUsable(work) {
			out, cap, err := e.textSubmitStopped(op, &afterWrite)
			return out, cap, nil, err
		}
		if read2Err != nil || read2.CandidateCount != 1 {
			var count2 *int
			if read2Err == nil {
				c := read2.CandidateCount
				count2 = &c
			}
			return OutcomePartial, &afterWrite, nil, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, count2)
		}
		bound.raw, bound.capture = rebound, &afterWrite
		finalRead = read2
	}

	if finalRead.Value != nil {
		preEnterValue = stringPointer(*finalRead.Value)
	}
	if verifyMatched && !readbackMatches(text, finalRead.Value, finalRead.HintMatchesText, true) {
		if finalRead.Value != nil {
			reason, expLen, actLen := classifyWriteMismatch(text, *finalRead.Value, writeBefore)
			e.recordOperationWarning(work, op, protocol.WarningView{
				Code: "text_readback_mismatch", Stage: textStageVerify, Reason: reason,
				ExpectedLen: &expLen, ActualLen: &actLen,
			})
		} else {
			e.recordOperationWarning(work, op, protocol.WarningView{
				Code: "text_readback_unavailable", Stage: textStageVerify,
				Reason: textUnavailableReadbackFailed,
			})
		}
	}

	var conflictCapture *device.Capture
	if bound.focusConflict {
		startedCapture := time.Now()
		afterConflict, captureErr := e.dev.Capture(work.Ctx, session.Display)
		e.finishStage(work, stageCapture, startedCapture)
		if !e.textSubmitWorkUsable(work) {
			var capture *device.Capture
			if captureErr == nil {
				capture = &afterConflict
			}
			out, cap, err := e.textSubmitStopped(op, capture)
			return out, cap, preEnterValue, err
		}
		if captureErr != nil {
			return OutcomePartial, nil, preEnterValue, e.textSubmitError(op,
				textReasonSubmitContextUnconfirmed, nil)
		}
		conflictCapture = &afterConflict
		trusted := textSubmitCaptureTrusted(conflictCapture, session.Display) &&
			e.textSubmitDisplayCurrent(work, session.Display) &&
			sameTextTaskContext(obs.Foreground, afterConflict.Foreground)
		if trusted {
			if _, topologyErr := validateTapRawTopology(conflictCapture); topologyErr != nil {
				trusted = false
			}
		}
		if trusted {
			if err := prepareCaptureTap(work.Ctx, conflictCapture); err != nil {
				if !e.textSubmitWorkUsable(work) {
					out, cap, err := e.textSubmitStopped(op, conflictCapture)
					return out, cap, preEnterValue, err
				}
				trusted = false
			}
		}
		if !trusted {
			return OutcomePartial, conflictCapture, preEnterValue, e.textSubmitError(op,
				textReasonSubmitContextUnconfirmed, nil)
		}
		target, ok := focusedSubmitTarget(*bound, conflictCapture, text)
		if !ok || target == nil || !target.HasFocused || !target.Focused ||
			conflictingTextFocus(conflictCapture, target) {
			return OutcomePartial, conflictCapture, preEnterValue, e.textSubmitError(op,
				textReasonSubmitContextUnconfirmed, nil)
		}
	}
	out, cap, err := e.dispatchSubmitKey(work, op, session, conflictCapture, &keyAttempted)
	return out, cap, preEnterValue, err
}

// singleNewlineInserted reports whether after equals before with exactly one
// LF ("\n") or CRLF ("\r\n") inserted anywhere in the byte sequence.
func singleNewlineInserted(before, after string) bool {
	diff := len(after) - len(before)
	if diff != 1 && diff != 2 {
		return false
	}
	lcp := 0
	for lcp < len(before) && lcp < len(after) && before[lcp] == after[lcp] {
		lcp++
	}
	if diff == 1 {
		return lcp < len(after) && after[lcp] == '\n' && after[lcp+1:] == before[lcp:]
	}
	if lcp+2 <= len(after) && after[lcp:lcp+2] == "\r\n" && after[lcp+2:] == before[lcp:] {
		return true
	}
	return lcp >= 1 && lcp+1 <= len(after) && after[lcp-1:lcp+1] == "\r\n" && after[lcp+1:] == before[lcp-1:]
}

func findPostEnterTextNode(bound *textBinding, postCapture *device.Capture) *device.RawNode {
	if bound == nil || bound.raw == nil || postCapture == nil {
		return nil
	}
	if bound.raw.TextSource != "" {
		return uniqueTextSource(postCapture, bound.raw)
	}
	kind, anchor, hasAnchor := stableTextAnchor(bound.raw)
	if !hasAnchor || bound.capture == nil {
		return nil
	}
	if textWriteAnchorCount(bound.capture, bound.raw, kind, anchor) != 1 ||
		textWriteAnchorCount(postCapture, bound.raw, kind, anchor) != 1 {
		return nil
	}
	var match *device.RawNode
	for i := range postCapture.Nodes {
		n := &postCapture.Nodes[i]
		if n.DisplayID != bound.raw.DisplayID || !n.Editable ||
			n.Package != bound.raw.Package || n.ClassName != bound.raw.ClassName ||
			!textWriteAnchorMatch(n, kind, anchor) {
			continue
		}
		if !n.TextSet || !n.HasPassword || n.Password {
			return nil
		}
		if !textWriteGeometryCompatible(bound.raw.Bounds, n.Bounds) &&
			!expandedTextGeometry(bound.raw.Bounds, n.Bounds) {
			return nil
		}
		if match != nil {
			return nil
		}
		match = n
	}
	return match
}

// detectTextEnterNewline compares the same-source non-password editor value in
// postObs against the pre-ENTER baseline without issuing any extra device RPC.
func detectTextEnterNewline(obs *observationState, displayID int, bound *textBinding,
	preEnterValue *string, verifyMatched bool, writtenText string,
	postObs *observationState) bool {
	if obs == nil || bound == nil || bound.raw == nil ||
		postObs == nil || postObs.Projection == nil || postObs.Projection.Capture == nil {
		return false
	}
	postCapture := postObs.Projection.Capture
	if postCapture.Display.ID != displayID || postCapture.Display.ID != bound.raw.DisplayID ||
		!sameTextTaskContext(obs.Foreground, postCapture.Foreground) {
		return false
	}
	var before string
	switch {
	case preEnterValue != nil:
		before = *preEnterValue
	case verifyMatched:
		before = writtenText
	default:
		return false
	}
	afterNode := findPostEnterTextNode(bound, postCapture)
	if afterNode == nil || !afterNode.TextSet ||
		!afterNode.HasPassword || afterNode.Password {
		return false
	}
	return singleNewlineInserted(before, afterNode.Text)
}

// getTextOnDisplayBounded caps a single submit-stage liveness/focus readback to
// textVerifyMaxElapsed (or the earlier work.Ctx deadline) so a persistently
// unresponsive read fails promptly as partial submit_target_unconfirmed while
// leaving work budget to deliver a fresh ready O.
func (e *Engine) getTextOnDisplayBounded(ctx context.Context, target device.TextTarget) (device.TextResult, error) {
	readCtx, cancel := context.WithTimeout(ctx, textVerifyMaxElapsed)
	defer cancel()
	return e.dev.GetTextOnDisplay(readCtx, target)
}

// dispatchTextSubmitTap runs the node submit="n..." path. Each attempt reads one
// fresh frame, proves its window context, revalidates the complete tap plan on
// that frame, and only a fully fresh safe point may be tapped. A failed attempt
// is retried at most once after the fixed short delay, and only for reasons the
// proposal classifies as an unsettled post-write frame. It relies on the button's
// own fresh revalidation and performs no secondary input readback check.
func (e *Engine) dispatchTextSubmitTap(work *workState, op *operationState, session *sessionState,
	obs *observationState, submit *textSubmitPlan) (outcome string, outCapture *device.Capture,
	submitErr *protocol.APIError) {
	var submitHudID int64
	defer func() {
		if submitHudID > 0 {
			e.finishWorkHud(work, submitHudID, previewHudStageForOutcome(outcome))
		}
	}()
	if submit == nil || submit.tap == nil {
		return OutcomePartial, nil, e.textSubmitError(op,
			textReasonSubmitTargetUnconfirmed, nil)
	}
	if !e.textSubmitWorkUsable(work) {
		return e.textSubmitStopped(op, nil)
	}
	if !e.setTextStage(work, op, textStageSubmit) {
		return e.textSubmitStageLost(work, op, nil)
	}
	submitHudID = e.emitWorkHud(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
		return buildSubmitTapAimHudEvent(d, op.ID, submit.tap)
	})
	var lastCapture *device.Capture
	for attempt := 0; attempt < textSubmitMaxCaptures; attempt++ {
		if attempt > 0 {
			if !pauseInterruptible(work.Ctx, textSubmitRetryDelay) ||
				!e.textSubmitWorkUsable(work) {
				return e.textSubmitStopped(op, lastCapture)
			}
		}
		startedCapture := time.Now()
		afterWrite, captureErr := e.dev.Capture(work.Ctx, session.Display)
		e.finishStage(work, stageCapture, startedCapture)
		if captureErr != nil {
			if !e.textSubmitWorkUsable(work) {
				return e.textSubmitStopped(op, lastCapture)
			}
			return OutcomePartial, lastCapture, e.textSubmitError(op,
				textReasonSubmitTargetUnconfirmed, nil)
		}
		lastCapture = &afterWrite
		if !e.textSubmitWorkUsable(work) {
			return e.textSubmitStopped(op, lastCapture)
		}
		if !textSubmitCaptureTrusted(&afterWrite, session.Display) ||
			!e.textSubmitDisplayCurrent(work, session.Display) {
			return OutcomePartial, lastCapture, e.textSubmitError(op,
				textReasonSubmitContextUnconfirmed, nil)
		}
		if !sameTextTaskContext(obs.Foreground, afterWrite.Foreground) {
			return OutcomePartial, lastCapture, e.textSubmitError(op,
				textReasonSubmitContextUnconfirmed, nil)
		}
		if err := prepareCaptureTap(work.Ctx, &afterWrite); err != nil {
			if !e.textSubmitWorkUsable(work) {
				return e.textSubmitStopped(op, nil)
			}
			return OutcomePartial, nil, e.textSubmitError(op, textReasonSubmitTargetUnconfirmed, nil)
		}
		frame, apiErr := e.revalidateSubmitTapFrame(work.Ctx, func() bool {
			return e.workRevoked(work)
		}, work.Projector, obs, &afterWrite, submit.tap, submit.initiallyDisabled)
		if apiErr == nil && frame != nil {
			e.setDispatchWarnings(work, submit.tap.warnings)
			return e.dispatchSubmitTapPrimitive(work, op, session, frame, lastCapture, submitHudID)
		}
		if !e.textSubmitWorkUsable(work) ||
			(apiErr != nil && apiErr.Code == protocol.CodeStopped) {
			return e.textSubmitStopped(op, lastCapture)
		}
		reason, retryable := textSubmitRevalidationReason(apiErr)
		if !retryable || attempt+1 >= textSubmitMaxCaptures {
			return OutcomePartial, lastCapture, e.textSubmitError(op, reason, nil)
		}
	}
	return OutcomePartial, lastCapture, e.textSubmitError(op,
		textReasonSubmitTargetUnconfirmed, nil)
}

// textSubmitStageLost uses the retained primitive facts when an authorization
// check fails. A display change can invalidate the text binding before the
// work position itself is revoked.
func (e *Engine) textSubmitStageLost(work *workState, op *operationState,
	capture *device.Capture) (string, *device.Capture, *protocol.APIError) {
	if e.textFailureOutcome(op) == OutcomePartial {
		if !e.textSubmitWorkUsable(work) {
			return e.textSubmitStopped(op, capture)
		}
		return OutcomePartial, capture, e.textSubmitError(op, textReasonSubmitContextUnconfirmed, nil)
	}
	return OutcomeUncertain, nil, e.textError(op, 504, protocol.CodeActionUnknown,
		"提交结果无法确认", textStageSubmit, textReasonSubmitUnconfirmed,
		OutcomeUncertain, nil)
}

// textSubmitRevalidationReason maps the fresh-frame revalidation result to the
// closed submit reasons. Only a frame that is still settling may be recaptured:
// scope/context/structural/STOP failures are definite and never retried.
func textSubmitRevalidationReason(apiErr *protocol.APIError) (string, bool) {
	if apiErr == nil {
		return textReasonSubmitTargetUnconfirmed, false
	}
	if apiErr.Code == protocol.CodeStopped {
		return textReasonAuthorizationRevoked, false
	}
	reason := ""
	if apiErr.Details != nil {
		if value, ok := apiErr.Details["reason"].(string); ok {
			reason = value
		}
	}
	switch reason {
	case targetChangedReasonScopeBlocked:
		return textReasonSubmitScopeBlocked, false
	case submitFrameReasonDisabled:
		return textReasonSubmitDisabled, true
	}
	if apiErr.Code == protocol.CodeTargetChanged ||
		apiErr.Code == protocol.CodeNoSafePoint {
		return textReasonSubmitTargetUnconfirmed, true
	}
	return textReasonSubmitTargetUnconfirmed, false
}

// dispatchSubmitKey sends the one bounded ENTER submission. Every pre-dispatch
// gate has already passed; a definite non-dispatch is a partial, a dispatched
// but unconfirmed receipt is uncertain, and no path replays the key.
func (e *Engine) dispatchSubmitKey(work *workState, op *operationState,
	session *sessionState, capture *device.Capture, keyAttempted *bool) (string, *device.Capture, *protocol.APIError) {
	if !e.textSubmitWorkUsable(work) {
		return e.textSubmitStopped(op, capture)
	}
	if !e.beginTextSubmit(work, op) {
		return e.textSubmitStageLost(work, op, capture)
	}
	if apiErr := e.beginUIDispatchStage(work, "key", "submit"); apiErr != nil {
		if apiErr.Code == protocol.CodeStopped || !e.textSubmitWorkUsable(work) {
			return e.textSubmitStopped(op, capture)
		}
		return OutcomePartial, capture, e.textSubmitError(op,
			textReasonSubmitNotSent, nil)
	}
	if keyAttempted != nil {
		*keyAttempted = true
	}
	enterHudID := e.emitWorkHud(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
		return buildKeyHudEvent(d, op.ID, "ENTER", nil, protocol.PreviewHudStageActive)
	})
	startedDispatch := time.Now()
	receipt, keyErr := e.dev.Key(work.Ctx, session.Display.ID, "ENTER", nil)
	e.finishStage(work, stageDispatch, startedDispatch)
	outcome, outCapture, submitErr := e.completeTextSubmit(work, op, capture, receipt, keyErr)
	e.finishWorkHud(work, enterHudID, previewHudStageForOutcome(outcome))
	return outcome, outCapture, submitErr
}

// dispatchSubmitTapPrimitive sends the one bounded submit="n..." tap at the fresh
// safe point. The tap is never replayed and never followed by an ENTER.
func (e *Engine) dispatchSubmitTapPrimitive(work *workState, op *operationState,
	session *sessionState, frame *tapFrame, capture *device.Capture, submitHudID int64) (string, *device.Capture, *protocol.APIError) {
	if frame == nil {
		return OutcomePartial, capture, e.textSubmitError(op,
			textReasonSubmitTargetUnconfirmed, nil)
	}
	if !e.textSubmitWorkUsable(work) {
		return e.textSubmitStopped(op, capture)
	}
	if !e.beginTextSubmit(work, op) {
		return e.textSubmitStageLost(work, op, capture)
	}
	if apiErr := e.beginUIDispatchStage(work, "tap", "submit"); apiErr != nil {
		if apiErr.Code == protocol.CodeStopped || !e.textSubmitWorkUsable(work) {
			return e.textSubmitStopped(op, capture)
		}
		return OutcomePartial, capture, e.textSubmitError(op,
			textReasonSubmitNotSent, nil)
	}
	e.updateWorkHud(work, submitHudID, func(d device.Display, ev *protocol.PreviewHudEvent) {
		applyFreshSubmitTapHud(d, ev, frame)
	})
	startedDispatch := time.Now()
	receipt, tapErr := e.dev.Tap(work.Ctx, session.Display.ID, frame.x, frame.y)
	e.finishStage(work, stageDispatch, startedDispatch)
	return e.completeTextSubmit(work, op, capture, receipt, tapErr)
}

// completeTextSubmit records the one physical submission receipt. The public
// facts are committed in the same order for ENTER and tap.
func (e *Engine) completeTextSubmit(work *workState, op *operationState,
	capture *device.Capture, receipt device.DispatchReceipt,
	dispatchErr error) (string, *device.Capture, *protocol.APIError) {
	e.recordUIReceipt(work, receipt)
	if receipt == device.DispatchNotDispatched {
		if !e.commitTextReceipt(work, op, "submit", receipt, dispatchErr) {
			return e.textSubmitStageLost(work, op, capture)
		}
		return OutcomePartial, capture, e.textSubmitError(op,
			textReasonSubmitNotSent, nil)
	}
	if receipt == device.DispatchTerminated && dispatchErr == nil {
		e.commitTextReceipt(work, op, "submit", receipt, nil)
		if e.confirmTextSubmit(work, op) {
			return OutcomeExecuted, nil, nil
		}
		return OutcomeUncertain, nil, e.textError(op, 409, protocol.CodeStopped,
			"原工作已撤销", textStageSubmit, textReasonAuthorizationRevoked,
			OutcomeUncertain, nil)
	}
	e.commitTextReceipt(work, op, "submit", receipt, dispatchErr)
	return OutcomeUncertain, capture, e.textError(op, 504, protocol.CodeActionUnknown,
		"提交已派发，但完成结果无法确认", textStageSubmit,
		textReasonSubmitUnconfirmed, OutcomeUncertain, nil)
}

// textPostWriteAuthorityError classifies a lost work authority immediately
// after the confirmed write: a live session whose own work budget ran out is
// deadline_exceeded; any revoked or otherwise lost authority is control_revoked.
func (e *Engine) textPostWriteAuthorityError(op *operationState, work *workState) *protocol.APIError {
	e.mu.Lock()
	revoked, deadline := e.textDeliveryAuthorityLocked(work, time.Now())
	e.mu.Unlock()
	if deadline && !revoked {
		return e.textError(op, 409, protocol.CodeTextResultUnknown, "文字写入结果无法确认",
			textStageVerify, textReasonDeadlineExceeded, OutcomeUncertain, nil)
	}
	return e.textVerifyStopped(op)
}
