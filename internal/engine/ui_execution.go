package engine

import (
	"context"
	"regexp"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// UI input window states. One dispatch owns exactly one window: it is open
// while the call is in flight and closed once the call returned, whatever its
// receipt was. "unknown" is a closed window whose dispatch end could not be
// confirmed; it is a recorded fact, never an admission barrier.
const (
	uiStateMayDispatch   = "may_dispatch"
	uiStateTerminated    = "terminated"
	uiStateNotDispatched = "not_dispatched"
	uiStateUnknown       = "unknown"
)

// uiDispatchState belongs to the engine, independently of the ordinary work
// slot and of the action's outcome. Every snapshot copies record by value.
type uiDispatchState struct {
	record   LedgerUI
	durable  bool
	returned bool
	saving   bool
}

var uiBootUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validUIIdentity(identity device.BootIdentity) bool {
	return len(identity.DeviceID) > 0 && len(identity.DeviceID) <= 128 && uiBootUUID.MatchString(identity.BootID)
}

// uiPendingLocked reports one input call that has not returned yet. That is the
// whole meaning of a pending input: a call that returned is a closed window,
// whatever receipt it carried.
func (e *Engine) uiPendingLocked() bool {
	return e.ui != nil && e.ui.record.State == uiStateMayDispatch
}

// executionUnknownLocked projects the unproven execution facts: an input call
// still in flight, one whose end receipt was unusable, or a managed chain that
// may still be running. The caller holds e.mu.
func (e *Engine) executionUnknownLocked() bool {
	uiUnproven := e.ui != nil && (e.ui.record.State == uiStateMayDispatch || e.ui.record.State == uiStateUnknown)
	return uiUnproven || e.shellUnprovenLocked()
}

// refreshExecutionUnknownLocked keeps the diagnostic projection in step with
// the token and shell facts. The caller holds e.mu.
func (e *Engine) refreshExecutionUnknownLocked() {
	if e.session != nil {
		e.session.ExecutionUnknown = e.executionUnknownLocked()
	}
}

// Durable storage is a separate gate; it cannot rewrite the action outcome.
func (e *Engine) durabilityRecoveryLocked(reference, inputState string, previous *protocol.Recovery) *protocol.Recovery {
	if !e.ledgerUnsafe && !(e.ui != nil && e.ui.record.State != uiStateMayDispatch && !e.ui.durable) {
		return previous
	}
	cause := ""
	if previous != nil {
		cause = previous.Cause
	}
	return newRecovery(protocol.RecoveryEntryStatus, reference, inputState, cause)
}

func (e *Engine) noteShellTerminalLocked(run *shellState) {
	if run == nil || run.settled() {
		return
	}
	e.executionEvidenceRevision++
	if e.cleanup != nil && e.session != nil && e.session.Origin == run.Origin && e.session.State == SessionEnded {
		e.cleanup.needsExecutionRecheck = true
	}
}

// beginUIDispatch saves a may-dispatch record before competing with STOP at
// the final in-memory boundary. No disk or device wait holds the state lock.
func (e *Engine) beginUIDispatch(work *workState, kind string) *protocol.APIError {
	return e.beginUIDispatchStage(work, kind, "")
}

// beginUIDispatchStage is the text-aware form. When primitive is not empty,
// the corresponding text stage advances to uncertain in the same short lock
// that grants the final dispatch authorization, so status/freeze can never see
// not_executed while the device command is already runnable.
//
// One active session writes its first may-dispatch anchor to the durable
// ledger; later ordinary dispatch of the same session reuses that anchor while
// it still matches the display generation and execution identity. The hot path
// therefore performs no ledger write, and the retirement path persists the
// exact terminal states that the anchor conservatively covers.
func (e *Engine) beginUIDispatchStage(work *workState, kind, primitive string) *protocol.APIError {
	e.mu.Lock()
	if !e.workAuthorizedLocked(work, time.Now()) || work.actReadOnly || !e.textStageAuthorizedLocked(work) {
		e.mu.Unlock()
		return protocol.NewError(409, protocol.CodeStopped, "输入未派发：原工作已撤销")
	}
	identity := e.session.InputIdentity
	identityRevision := e.deviceIdentityRevision
	e.mu.Unlock()
	if !validUIIdentity(identity) {
		var err error
		identity, err = e.dev.ExecutionIdentity(work.Ctx)
		if err != nil || !validUIIdentity(identity) {
			return protocol.NewError(503, protocol.CodeDeviceUnavailable, "输入未派发：无法确认设备执行身份")
		}
	}
	e.mu.Lock()
	if !e.workAuthorizedLocked(work, time.Now()) || work.actReadOnly || e.deviceIdentityRevision != identityRevision ||
		!e.textStageAuthorizedLocked(work) {
		e.mu.Unlock()
		return protocol.NewError(409, protocol.CodeStopped, "输入未派发：原会话已撤销")
	}
	e.session.InputIdentity = identity
	if identity.BootID != "" {
		e.lastBootID = identity.BootID
	}
	work.UIStep++
	token := &uiDispatchState{record: LedgerUI{
		OperationID: work.OperationID, Origin: e.session.Origin,
		Epoch: work.SessionEpoch, Step: work.UIStep, Kind: kind,
		DisplayID: e.session.Display.ID, DisplayGeneration: e.session.Display.Generation,
		DeviceID: identity.DeviceID, BootID: identity.BootID, State: uiStateMayDispatch,
	}}
	e.ui, work.UI = token, token
	if op := e.operations[work.OperationID]; op != nil && op.State == OperationRunning {
		op.PendingWarnings = cloneWarnings(work.dispatchWarnings)
	}
	e.session.ExecutionUnknown = true
	e.executionEvidenceRevision++
	// The primitive becomes uncertain in the same lock that creates the
	// may-dispatch token. A freeze that wins here cannot project not_executed
	// for a command that may already be runnable. The dispatch fact moves to
	// unknown for the same reason.
	e.markTextPrimitiveLocked(work, primitive, protocol.TextInputUncertain)
	if op := e.operations[work.OperationID]; op != nil && op.TextStage != nil && primitive != "" {
		textDispatchField(op.TextStage, primitive, textDispatchUnknown)
	}
	// Reusing the session anchor is the hot path: the durable ledger already
	// carries a may-dispatch record for this session, display generation and
	// execution identity, so no write is needed before the device call.
	anchorValid := e.session.UIAnchorDurable && !e.ledgerUnsafe &&
		e.session.UIAnchorDisplayGen == e.session.Display.Generation &&
		e.session.UIAnchorIdentity == identity
	if anchorValid {
		token.durable = true
		work.DispatchUnknown = true
		e.mu.Unlock()
		return nil
	}
	e.mu.Unlock()
	if err := e.persistSync(work.Ctx); err != nil {
		e.recordUIReceipt(work, device.DispatchNotDispatched)
		e.clearTextPrimitive(work, primitive)
		return protocol.NewError(503, protocol.CodeDeviceUnavailable, "输入未派发：恢复账本不可用")
	}
	e.mu.Lock()
	if e.ui == token {
		token.durable = true
	}
	authorized := e.workAuthorizedLocked(work, time.Now()) && e.ui == token &&
		e.deviceIdentityRevision == identityRevision && e.textStageAuthorizedLocked(work)
	if authorized {
		work.DispatchUnknown = true
		e.session.UIAnchorDurable = true
		e.session.UIAnchorDisplayGen = e.session.Display.Generation
		e.session.UIAnchorIdentity = identity
	}
	e.mu.Unlock()
	if !authorized {
		e.recordUIReceipt(work, device.DispatchNotDispatched)
		e.clearTextPrimitive(work, primitive)
		return protocol.NewError(409, protocol.CodeStopped, "输入未派发：原会话已撤销")
	}
	return nil
}

// clearTextPrimitive returns a primitive to not_executed after a definite
// pre-dispatch failure. If STOP already froze the operation, the frozen
// conservative snapshot is left untouched.
func (e *Engine) clearTextPrimitive(work *workState, primitive string) {
	if work == nil || primitive == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	op := e.operations[work.OperationID]
	if op == nil || op.State != OperationRunning || op.TextStage == nil {
		return
	}
	switch primitive {
	case "focus":
		op.TextStage.focus = textFocusNotExecuted
		op.TextStage.dispatchFocus = textDispatchNotDispatched
	case "write":
		op.TextStage.write = protocol.TextInputNotExecuted
		op.TextStage.dispatchWrite = textDispatchNotDispatched
	case "submit":
		op.TextStage.submit = protocol.TextInputNotExecuted
		op.TextStage.dispatchSubmit = textDispatchNotDispatched
	default:
		return
	}
	e.publishTextInputLocked(op)
}

// recordUIReceipt closes the dispatch window of the original token even after
// STOP. The window closes when the call returns: a usable receipt records its
// own state, an unusable one records the terminal "unknown" state. The receipt
// is recorded once and never rewritten. It accumulates bounded warning facts
// only for a running P; it never changes a frozen result, renews authority or
// publishes an observation.
//
// A definite receipt of an active session stays in memory: the durable ledger
// already carries the session-level may-dispatch anchor, and any later
// non-UI snapshot projects that anchor instead of this terminal state. An
// unknown receipt or a receipt of an ended/retired token is persisted
// synchronously, because the anchor can no longer stand for it.
func (e *Engine) recordUIReceipt(work *workState, receipt device.DispatchReceipt) {
	returnedAt := time.Now()
	e.mu.Lock()
	if work == nil || work.UI == nil || !e.ownsUITokenLocked(work.UI) {
		e.mu.Unlock()
		return
	}
	token := work.UI
	if op := e.operations[work.OperationID]; op != nil && op.State == OperationRunning {
		if receipt != device.DispatchNotDispatched {
			op.Warnings = mergeWarnings(op.Warnings, op.PendingWarnings)
		}
		op.PendingWarnings = nil
	}
	token.returned = true
	if token.record.State != uiStateMayDispatch {
		e.mu.Unlock()
		return
	}
	switch receipt {
	case device.DispatchTerminated:
		token.record.State = uiStateTerminated
		work.DispatchUnknown = false
	case device.DispatchNotDispatched:
		token.record.State = uiStateNotDispatched
		work.DispatchUnknown = false
	default:
		// The call returned without a usable end receipt. The window is over;
		// the unproven end stays as one recorded fact on this token.
		token.record.State = uiStateUnknown
		work.DispatchUnknown = true
	}
	work.inputReturnedAt = returnedAt
	work.completionUnknown = work.completionUnknown || token.record.State == uiStateUnknown
	token.durable = false
	e.executionEvidenceRevision++
	e.refreshExecutionUnknownLocked()
	origin, state := token.record.Origin, token.record.State
	needPersist := state == uiStateUnknown || e.session == nil ||
		e.session.State == SessionEnded || e.ui != token || e.retiredOwnsUITokenLocked(token)
	if state == uiStateUnknown && e.session != nil && e.session.Origin == origin {
		// The durable anchor must never keep standing for an unknown end. A
		// later dispatch of the same session writes a fresh may-dispatch anchor.
		e.session.UIAnchorDurable = false
	}
	if needPersist {
		// The physical recheck obligation belongs to the same snapshot as the
		// terminal receipt. Publishing it in this first lock means an unrelated
		// save can never persist the terminal state with stale cleanup facts
		// while persistUIReceipt is still waiting for the write slot.
		for _, r := range e.retired {
			if r != nil && r.ui == token && r.cleanup != nil {
				r.cleanup.evidenceRevision++
				r.cleanup.needsExecutionRecheck = true
			}
		}
		if e.cleanup != nil && e.session != nil && e.session.State == SessionEnded &&
			e.session.Origin == origin {
			e.cleanup.needsExecutionRecheck = true
		}
	}
	if !needPersist {
		token.durable = true
	}
	e.mu.Unlock()
	if e.log != nil {
		e.log.Event(eventlog.Info, "ui.window_closed",
			eventlog.Str("state", state), eventlog.Str("origin", origin))
	}
	if needPersist {
		e.persistUIReceipt(token)
	}
}

// retiredOwnsUITokenLocked reports whether the token belongs to a retired
// record. Its terminal receipt must reach the ledger even though the live
// session no longer owns it. The caller holds e.mu.
func (e *Engine) retiredOwnsUITokenLocked(token *uiDispatchState) bool {
	if token == nil {
		return false
	}
	for _, r := range e.retired {
		if r != nil && r.ui == token {
			return true
		}
	}
	return false
}

func (e *Engine) persistUIReceipt(token *uiDispatchState) {
	e.mu.Lock()
	if !e.ownsUITokenLocked(token) || token.record.State == uiStateMayDispatch || token.durable || token.saving {
		e.mu.Unlock()
		return
	}
	token.saving = true
	for _, r := range e.retired {
		if r.ui == token {
			r.cleanup.evidenceRevision++
			r.cleanup.Execution = protocol.CleanupConfirmed
			if r.shell != nil && !r.shell.provenGone() {
				r.cleanup.Execution = protocol.CleanupUnconfirmed
			}
			if r.session.Mode == "virtual" {
				r.cleanup.Tasks = protocol.CleanupUnconfirmed
				r.cleanup.Recents = protocol.CleanupUnconfirmed
				r.cleanup.needsExecutionRecheck = true
			}
			if r.cleanup.State != protocol.CleanupPending {
				stopCleanup(r.cleanup, "execution_boundary_changed")
			}
		}
	}
	// Persist the physical recheck obligation in the same snapshot as the
	// terminal receipt. A crash cannot leave only the old confirmed facts.
	if e.cleanup != nil && e.session != nil && e.session.Origin == token.record.Origin &&
		e.session.State == SessionEnded {
		e.cleanup.needsExecutionRecheck = true
		if !e.shellUnprovenLocked() {
			e.cleanup.Execution = protocol.CleanupConfirmed
			if e.cleanup.Error != nil && e.cleanup.Error.Code == "execution_unconfirmed" {
				e.cleanup.Error = nil
			}
		}
	}
	e.mu.Unlock()
	err := e.persistSync(context.Background())
	e.mu.Lock()
	token.saving = false
	if err == nil && e.ownsUITokenLocked(token) {
		token.durable = true
		if e.session != nil && e.session.Origin == token.record.Origin {
			e.session.ExecutionUnknown = e.executionUnknownLocked()
		}
	}
	e.broadcastAppLocked()
	e.mu.Unlock()
	e.launchExecutionCleanupRecheck()
}

// launchExecutionCleanupRecheck only reads the original scope after its execution
// boundary. It never repeats an input or starts another destructive chain.
func (e *Engine) launchExecutionCleanupRecheck() {
	e.mu.Lock()
	cleanup := e.cleanup
	if e.retiredForCleanupLocked(cleanup) != nil {
		e.mu.Unlock()
		return
	}
	if cleanup == nil || !cleanup.needsExecutionRecheck || cleanup.State == protocol.CleanupPending ||
		e.uiReconciling || e.uiPendingLocked() || e.work != nil || e.shuttingDown || e.recovery != nil ||
		e.session == nil || e.session.State != SessionEnded ||
		e.shell != nil && !e.shell.settled() {
		e.mu.Unlock()
		return
	}
	target := targetOf(e.session)
	revision := e.executionEvidenceRevision
	ids := append([]int(nil), cleanup.checkedTaskIDs...)
	for _, task := range target.tasks {
		ids = append(ids, task.TaskID)
	}
	e.uiReconciling = true
	e.wg.Add(1)
	e.mu.Unlock()
	go func() {
		defer e.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), e.cfg.CleanupTimeout)
		defer cancel()
		tasks, recents, display := e.verifyClosedExecutionTarget(ctx, target, ids)
		e.mu.Lock()
		e.uiReconciling = false
		if e.cleanup != cleanup || e.session == nil || e.session.Epoch != target.epoch ||
			e.executionEvidenceRevision != revision || e.uiPendingLocked() || e.shuttingDown ||
			!e.appFreshLocked(time.Now()) || e.app.Display != nil {
			e.mu.Unlock()
			return
		}
		result := *cleanup
		result.Tasks, result.Recents, result.Display = tasks, recents, display
		result.evidenceRevision, result.needsExecutionRecheck = revision, false
		e.mu.Unlock()
		e.finishCleanup(target, cleanup, result)
	}()
}

func (e *Engine) verifyClosedExecutionTarget(ctx context.Context, target cleanupTarget, ids []int) (string, string, string) {
	if target.mode != "virtual" {
		return protocol.CleanupNotApplicable, protocol.CleanupNotApplicable, protocol.CleanupNotApplicable
	}
	tasks, recents, display := protocol.CleanupUnconfirmed, protocol.CleanupUnconfirmed, protocol.CleanupUnconfirmed
	ctx = e.bindCleanupReadGeneration(ctx)
	if displayAbsenceTerminal(target) {
		if absent, known := e.displayConfirmedAbsent(ctx, cleanupDisplayTarget(target)); known && absent {
			display = protocol.CleanupConfirmed
		}
	}
	if target.display.ID <= 0 || device.TransportGenerationOf(ctx) == 0 {
		return tasks, recents, display
	}
	if live, err := e.tasksOnDisplayByTaskList(ctx, target.display.ID); err == nil && len(live) == 0 {
		tasks = protocol.CleanupConfirmed
	}
	if recent, known := e.readCleanupRecents(ctx); known {
		recents = protocol.CleanupConfirmed
		for _, id := range ids {
			if recent[id] {
				recents = protocol.CleanupUnconfirmed
				break
			}
		}
	}
	return tasks, recents, display
}
