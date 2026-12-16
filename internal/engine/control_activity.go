package engine

import (
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// controlActivity is the bounded, non-sensitive user-facing description of one
// ordinary operation. It never carries node text that may be a password, an
// input value or a command body: only a safe short label, a closed action kind
// and counts.
type controlActivity struct {
	Action       string
	Target       string
	TargetRole   string
	Direction    string
	Amount       string
	Key          string
	TextLen      *int
	AutoSubmit   *bool
	SubmitTarget string
	CommandLen   *int
	TimeoutSec   *int
	Count        *int
	WithImage    *bool

	// ShellTermination and ExitCode are private result facts for the last-work
	// projection. They are never written to control.work.
	ShellTermination string
	ExitCode         *int
}

// applyControlActivity copies the semantic facts into one wire work projection.
func applyControlActivity(work *protocol.ControlWork, activity controlActivity) {
	if work == nil {
		return
	}
	work.Action = activity.Action
	work.Target = activity.Target
	work.TargetRole = protocol.Role(activity.TargetRole)
	work.Direction = activity.Direction
	work.Amount = activity.Amount
	work.Key = activity.Key
	work.TextLen = cloneControlInt(activity.TextLen)
	work.AutoSubmit = cloneControlBool(activity.AutoSubmit)
	work.SubmitTarget = activity.SubmitTarget
	work.CommandLen = cloneControlInt(activity.CommandLen)
	work.TimeoutSec = cloneControlInt(activity.TimeoutSec)
	work.Count = cloneControlInt(activity.Count)
	work.WithImage = cloneControlBool(activity.WithImage)
}

func cloneControlInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneControlBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func controlInt(value int) *int { return &value }

func controlBool(value bool) *bool { return &value }

// normalizeControlText folds every whitespace run into one space. A newline or
// tab from a node label never reaches the single-line control projection.
func normalizeControlText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// clipControlText bounds one label by rune count. The ellipsis counts toward
// the limit so the wire never exceeds the agreed budget.
func clipControlText(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	if limit == 1 {
		return string(runes[:1])
	}
	return string(runes[:limit-1]) + "…"
}

// extractSafeNodeLabel derives one non-sensitive short label from a public
// node. A protected or context node short-circuits before any label fallback:
// an ancestor/child walk must never bypass the protection of the node itself.
func extractSafeNodeLabel(node *protocol.Node) string {
	return clipControlText(extractSafeNodeLabelUnclipped(node), protocol.MaxControlTargetRunes)
}

func extractSafeNodeLabelUnclipped(node *protocol.Node) string {
	if node == nil || node.Context || (node.Protected != nil && *node.Protected) {
		return ""
	}
	if node.Role == protocol.RoleInput {
		if node.Hint != nil {
			if hint := normalizeControlText(*node.Hint); hint != "" {
				return hint
			}
		}
		parts := make([]string, 0, len(node.Label))
		value := ""
		if node.Value != nil {
			value = normalizeControlText(*node.Value)
		}
		for _, label := range node.Label {
			normalized := normalizeControlText(label)
			if normalized == "" || (value != "" && normalized == value) {
				continue
			}
			parts = append(parts, normalized)
		}
		return strings.Join(parts, " ")
	}
	parts := make([]string, 0, len(node.Label))
	for _, label := range node.Label {
		if normalized := normalizeControlText(label); normalized != "" {
			parts = append(parts, normalized)
		}
	}
	if len(parts) == 0 && node.Hint != nil {
		if hint := normalizeControlText(*node.Hint); hint != "" {
			parts = append(parts, hint)
		}
	}
	return strings.Join(parts, " ")
}

// controlLabelForRef returns the safe label of one public ref, using the same
// fallback chain as an act target: the node itself, then its bubble ancestor,
// carrier, or a direct non-context child. Every fallback re-applies the
// protection short-circuit through extractSafeNodeLabel.
func controlLabelForRef(obs *observationState, ref string, plan *tapPlan) (string, string) {
	if obs == nil || obs.Projection == nil || obs.Projection.Tree == nil ||
		obs.Projection.Tree.Root == nil || ref == "" {
		return "", ""
	}
	node, ok := findPublicNodeBounded(obs.Projection.Tree.Root, ref)
	if !ok || node == nil {
		return "", ""
	}
	if node.Protected != nil && *node.Protected {
		return "", ""
	}
	if plan != nil {
		if passwordRawProtected(plan.delegateRaw) || passwordRawProtected(plan.colocatedRaw) {
			return "", ""
		}
	}
	role := string(node.Role)
	if label := extractSafeNodeLabel(node); label != "" {
		return label, role
	}
	if plan != nil {
		for _, fallback := range []string{plan.bubbleAncestorRef, plan.carrierRef} {
			if fallback == "" || fallback == ref {
				continue
			}
			if fallbackNode, found := findPublicNodeBounded(obs.Projection.Tree.Root, fallback); found &&
				fallbackNode != nil {
				if label := extractSafeNodeLabel(fallbackNode); label != "" {
					return label, role
				}
			}
		}
	}
	if label := controlLabelFromChildren(node); label != "" {
		return label, role
	}
	return "", role
}

// controlLabelFromChildren walks direct non-context children recursively. A
// protected child yields nothing and never falls back to its own subtree.
func controlLabelFromChildren(node *protocol.Node) string {
	if node == nil {
		return ""
	}
	for _, child := range node.Children {
		if child == nil || child.Context {
			continue
		}
		if label := extractSafeNodeLabel(child); label != "" {
			return label
		}
	}
	return ""
}

func passwordRawProtected(node *device.RawNode) bool {
	return node != nil && node.HasPassword && node.Password
}

// controlLabelForPoint resolves the unique public node under a coordinate
// target. A non-unique or empty point keeps an empty target: raw pixels never
// become a control projection.
func controlLabelForPoint(obs *observationState, point *pointCheck) (string, string) {
	if obs == nil || point == nil || point.state != pointUnique ||
		obs.Projection == nil || obs.Projection.Tree == nil || obs.Projection.Tree.Root == nil {
		return "", ""
	}
	var node *protocol.Node
	if len(point.indices) == 1 {
		node = publicNodeByRawIndex(obs.Projection, point.indices[0])
	} else if hits := resolvePointSet(obs.Projection.Tree.Root, point.x, point.y); len(hits) == 1 {
		node = hits[0]
	}
	if node == nil || node.Protected != nil && *node.Protected {
		return "", ""
	}
	return extractSafeNodeLabel(node), string(node.Role)
}

// controlSwipeDirection projects the dominant axis of one swipe vector.
func controlSwipeDirection(from, to *protocol.Point) string {
	if from == nil || to == nil {
		return ""
	}
	dx, dy := to.X-from.X, to.Y-from.Y
	if absInt(dy) >= absInt(dx) {
		switch {
		case dy < 0:
			return protocol.ScrollDirectionUp
		case dy > 0:
			return protocol.ScrollDirectionDown
		}
		return ""
	}
	switch {
	case dx < 0:
		return protocol.ScrollDirectionLeft
	case dx > 0:
		return protocol.ScrollDirectionRight
	}
	return ""
}

// controlKeySummary builds the non-sensitive control label of one key action.
// A bare letter/digit, or the same with SHIFT as its only modifier, collapses
// to CHAR/DIGIT so per-key input never publishes the typed characters. A bare
// function key keeps its name; every other combination is the canonical
// MOD+...+KEY form. Unknown values never reach here because admission has
// already validated the closed key and modifier sets.
func controlKeySummary(key string, modifiers []string) string {
	canonical := protocol.CanonicalizeKeyModifiers(modifiers)
	shiftOnly := len(canonical) == 1 && canonical[0] == protocol.KeyModifierShift
	if len(canonical) == 0 || shiftOnly {
		if protocol.IsLetterKey(key) {
			return "CHAR"
		}
		if protocol.IsDigitKey(key) {
			return "DIGIT"
		}
	}
	if len(canonical) == 0 {
		return key
	}
	return strings.Join(append(canonical, key), "+")
}

// controlActBaseActivity describes one act request before static planning, so
// a static rejection still reports the requested action kind and its controlled
// numeric facts (never a target label that was not proven).
func controlActBaseActivity(operation *protocol.Operation) controlActivity {
	if operation == nil {
		return controlActivity{}
	}
	activity := controlActivity{Action: operation.Type}
	switch operation.Type {
	case "text":
		textLen := len([]rune(operation.Text))
		activity.TextLen = &textLen
		activity.AutoSubmit = controlBool(operation.EffectiveAutoSubmit())
	case "scroll":
		activity.Direction = operation.Direction
		activity.Amount = operation.Amount
	case "pinch":
		activity.Direction = operation.Direction
		activity.Amount = operation.Amount
		if activity.Amount == "" {
			activity.Amount = gestureAmountNormal
		}
	case "swipe":
		activity.Direction = controlSwipeDirection(operation.From, operation.To)
	case "key":
		activity.Key = controlKeySummary(operation.Key, operation.Modifiers)
	}
	return activity
}

// controlActActivity builds the semantic projection of one act request after
// static planning succeeded. Both the request and the resolved plans are
// already bounded and device-I/O free.
func (e *Engine) controlActActivity(obs *observationState, operation *protocol.Operation,
	point *pointCheck, scroll *scrollPlan, tap *tapPlan, submit *textSubmitPlan) controlActivity {
	activity := controlActivity{Action: operation.Type}
	if operation.Target != nil && operation.Target.UseRef {
		if tap != nil {
			activity.Target, activity.TargetRole = controlLabelForRef(obs, tap.targetRef, tap)
		}
	} else if point != nil {
		activity.Target, activity.TargetRole = controlLabelForPoint(obs, point)
	}
	switch operation.Type {
	case "text":
		textLen := len([]rune(operation.Text))
		activity.TextLen = &textLen
		activity.AutoSubmit = controlBool(operation.EffectiveAutoSubmit())
		if operation.IsSubmitTap() {
			activity.SubmitTarget = e.controlSubmitTarget(obs, submit)
		}
	case "scroll":
		// A scroll has no single target; only direction and amount are shown.
		activity.Target, activity.TargetRole = "", ""
		activity.Direction = operation.Direction
		activity.Amount = operation.Amount
	case "pinch":
		// A coordinate gesture has no public target label; only direction and
		// the injected tier are shown.
		activity.Target, activity.TargetRole = "", ""
		activity.Direction = operation.Direction
		activity.Amount = operation.Amount
		if activity.Amount == "" {
			activity.Amount = gestureAmountNormal
		}
	case "double_tap":
		activity.Target, activity.TargetRole = "", ""
	case "swipe":
		activity.Target, activity.TargetRole = "", ""
		activity.Direction = controlSwipeDirection(operation.From, operation.To)
	case "key":
		activity.Target, activity.TargetRole = "", ""
		activity.Key = controlKeySummary(operation.Key, operation.Modifiers)
	case "tap", "long_press":
	}
	return activity
}

// controlSubmitTarget derives the safe submit-button label. It reuses the same
// protected short-circuit and child fallback as the input target.
func (e *Engine) controlSubmitTarget(obs *observationState, submit *textSubmitPlan) string {
	if submit == nil || submit.ref == "" || submit.ref == protocol.SubmitRefEnterKey {
		return ""
	}
	label, _ := controlLabelForRef(obs, submit.ref, submit.tap)
	return clipControlText(label, protocol.MaxControlSubmitTargetRunes)
}

// controlWaitActivity builds the wait_for projection from the request shape.
func controlWaitActivity(req *protocol.WaitForRequest) controlActivity {
	activity := controlActivity{TimeoutSec: controlInt(req.TimeoutSeconds)}
	if req.Image {
		activity.WithImage = controlBool(true)
	}
	switch {
	case req.HasQuery && req.HasAbsentQuery:
		activity.Action = "both"
	case req.HasQuery:
		activity.Action = protocol.WaitTriggerQuery
	case req.HasAbsentQuery:
		activity.Action = protocol.WaitTriggerAbsentQuery
	case req.Stable:
		activity.Action = protocol.WaitTriggerStable
	default:
		activity.Action = protocol.WaitTriggerTimeout
	}
	target := req.Query
	if strings.TrimSpace(target) == "" {
		target = req.AbsentQuery
	}
	activity.Target = clipControlText(normalizeControlText(target), protocol.MaxControlTargetRunes)
	return activity
}

// resolveControlAppTargetLocked maps one package to a bounded display name. It
// reads only the in-memory app cache and never triggers device I/O.
func (e *Engine) resolveControlAppTargetLocked(pkg string) string {
	if pkg == "" {
		return ""
	}
	if e.appsCache != nil && e.appsCache.appInstance == e.app.InstanceID {
		for _, entry := range e.appsCache.entries {
			if entry.Package == pkg && entry.Name != "" {
				return clipControlText(normalizeControlText(entry.Name), protocol.MaxControlTargetRunes)
			}
		}
	}
	return clipControlText(normalizeControlText(pkg), protocol.MaxControlTargetRunes)
}

// setControlActivity stores one request-local activity and mirrors it into the
// live work slot when this operation owns it.
func (e *Engine) setControlActivity(op *operationState, activity controlActivity) {
	if op == nil {
		return
	}
	e.mu.Lock()
	op.Activity = activity
	if e.work != nil && e.work.OperationID == op.ID {
		e.work.Activity = activity
		e.broadcastAppLocked()
	}
	e.mu.Unlock()
}

// updateControlActivity mutates the stored activity under the state lock and
// mirrors it to the live work slot.
func (e *Engine) updateControlActivity(op *operationState, update func(*controlActivity)) {
	if op == nil || update == nil {
		return
	}
	e.mu.Lock()
	update(&op.Activity)
	if e.work != nil && e.work.OperationID == op.ID {
		e.work.Activity = op.Activity
		e.broadcastAppLocked()
	}
	e.mu.Unlock()
}

// setControlAppTarget resolves and stores the app display name for one app
// operation. It is called once the package is proven, before the terminal.
func (e *Engine) setControlAppTarget(op *operationState, pkg string) {
	if op == nil || pkg == "" {
		return
	}
	e.mu.Lock()
	op.Activity.Target = e.resolveControlAppTargetLocked(pkg)
	if e.work != nil && e.work.OperationID == op.ID {
		e.work.Activity.Target = op.Activity.Target
		e.broadcastAppLocked()
	}
	e.mu.Unlock()
}

// controlLastWork is the session-local finished-operation summary. It lives in
// memory only and is cleared with its session.
type controlLastWork struct {
	OperationID string
	Kind        string
	AppKind     string
	Phase       string
	Activity    controlActivity
	Status      string
	Detail      string
	ExitCode    *int
	FinishedAt  time.Time
}

// controlWorkKind maps the internal work kind to the public tool name.
func controlWorkKind(kind string) string {
	switch kind {
	case WorkAppQuery, WorkAppAction:
		return appTool
	default:
		return kind
	}
}

// recordSessionLastWorkLocked writes the one terminal summary of an ordinary
// operation. The caller holds e.mu. The write is idempotent per operation and
// guarded against every late or unowned path.
func (e *Engine) recordSessionLastWorkLocked(op *operationState, code string, now time.Time) {
	if op == nil || op.LastWorkRecorded || e.session == nil {
		return
	}
	switch op.Kind {
	case WorkStart, WorkObserve, WorkSnap, WorkWatch, WorkWaitFor, WorkAct, appTool, WorkShell:
	default:
		return
	}
	if code == protocol.CodeDeviceBusy {
		return
	}
	session := e.session
	if op.Kind == appTool && op.AppKind == protocol.AppKindFind {
		// app(find) is detached and may be served from the cache without taking
		// the work slot. It may only describe a live session.
		if session.State != SessionActive {
			return
		}
	} else {
		// A failed start that never owned this session must never overwrite the
		// previous session's last work.
		if op.Kind == WorkStart && op.SessionOrigin != op.ID {
			return
		}
		if op.SessionOrigin != session.Origin {
			return
		}
		if session.State == SessionEnded && !op.EnteredWork && op.Kind != WorkStart {
			// A late static rejection that arrived after the session ended must
			// not rewrite the finished session's truthful summary.
			return
		}
	}
	phase := op.Phase
	if phase == "" {
		phase = "finished"
	}
	session.LastWork = &controlLastWork{
		OperationID: op.ID,
		Kind:        controlWorkKind(op.Kind),
		AppKind:     op.AppKind,
		Phase:       phase,
		Activity:    cloneControlActivity(op.Activity),
		Status:      controlLastWorkStatus(op, code),
		Detail:      controlLastWorkDetail(op, code),
		ExitCode:    cloneControlInt(op.Activity.ExitCode),
		FinishedAt:  now,
	}
	op.LastWorkRecorded = true
}

func cloneControlActivity(activity controlActivity) controlActivity {
	cloned := activity
	cloned.TextLen = cloneControlInt(activity.TextLen)
	cloned.AutoSubmit = cloneControlBool(activity.AutoSubmit)
	cloned.CommandLen = cloneControlInt(activity.CommandLen)
	cloned.TimeoutSec = cloneControlInt(activity.TimeoutSec)
	cloned.Count = cloneControlInt(activity.Count)
	cloned.WithImage = cloneControlBool(activity.WithImage)
	cloned.ExitCode = cloneControlInt(activity.ExitCode)
	return cloned
}

// controlLastWorkStatus applies the ordered status rule. The order is part of
// the contract: a partial write outranks a STOP, and uncertain outranks every
// later cancellation fact.
func controlLastWorkStatus(op *operationState, code string) string {
	switch {
	case op.Outcome == OutcomePartial:
		return "partial"
	case op.Outcome == OutcomeUncertain:
		return "uncertain"
	case op.Kind == WorkShell && op.Activity.ShellTermination == terminationCancelled:
		return "cancelled"
	case op.Outcome == OutcomeExecuted:
		return "succeeded"
	case code == protocol.CodeStopped || op.Phase == "cancelled" ||
		op.Phase == "revoked" || op.Phase == "query_cancelled":
		return "cancelled"
	case op.Outcome == "" && code == "" && op.Phase == "finished" &&
		(op.Kind == WorkObserve || isReadOnlyImageWork(op.Kind) || op.Kind == WorkWaitFor ||
			op.Kind == appTool):
		return "succeeded"
	default:
		return "failed"
	}
}

// controlLastWorkDetail derives the controlled result detail. Scroll effects
// reuse the committed public effect state so the control projection and MCP
// text never fork into two different conclusions.
func controlLastWorkDetail(op *operationState, code string) string {
	switch {
	case op.Kind == WorkAct && op.ActAction == "scroll":
		if op.Effect != nil {
			switch op.Effect.State {
			case protocol.EffectObserved:
				return "effect_observed"
			case protocol.EffectNotObserved:
				return "effect_not_observed"
			}
		}
		return "effect_unknown"
	case op.Kind == WorkWaitFor:
		if op.Wait != nil {
			switch op.Wait.Trigger {
			case protocol.WaitTriggerStable:
				return "wait_stable"
			case protocol.WaitTriggerTimeout:
				return "wait_timeout"
			case protocol.WaitTriggerQuery, protocol.WaitTriggerAbsentQuery:
				return "wait_matched"
			}
		}
	case op.Kind == WorkShell:
		switch op.Activity.ShellTermination {
		case terminationExited:
			return "shell_exited"
		case terminationTimeout:
			return "shell_timeout"
		case terminationCancelled:
			return "shell_cancelled"
		case terminationNotStarted:
			return "shell_not_started"
		case terminationUnknown:
			return "shell_unknown"
		}
	}
	return code
}

// controlCodeOf derives the controlled error code of a frozen operation.
func controlCodeOf(op *operationState) string {
	if op == nil || op.Error == nil {
		return ""
	}
	return op.Error.Code
}
