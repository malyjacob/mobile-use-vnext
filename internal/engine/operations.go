package engine

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// validOperationID accepts the SDK-supplied P identity without granting any
// authority from its shape: ownership still comes from authentication and the
// service's own records.
func validOperationID(id string) bool {
	if len(id) < 2 || len(id) > protocol.MaxReferenceLen {
		return false
	}
	if id[0] != 'P' {
		return false
	}
	for i := 1; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

// workTraceContext copies only immutable correlation identifiers onto base so
// ordinary work contexts never inherit HTTP request cancellation.
func workTraceContext(base, reqCtx context.Context, op *operationState, origin string) context.Context {
	tc := eventlog.TraceContext{}
	if reqCtx != nil {
		tc.RequestID = eventlog.FromContext(reqCtx).RequestID
	}
	if tc.RequestID == "" && op != nil {
		tc.RequestID = op.RequestID
	}
	if op != nil {
		tc.OperationID = op.ID
		if origin == "" {
			origin = op.SessionOrigin
		}
	}
	tc.Origin = origin
	return eventlog.WithContext(base, tc)
}

// registerOperation atomically admits one P before any device side effect. A
// duplicate P returns the original operation view and never dispatches again.
func (e *Engine) registerOperation(p, agent, kind string) (*operationState, *protocol.Result, *protocol.APIError) {
	return e.registerOperationBoundCtx(context.Background(), p, agent, kind, true)
}

func (e *Engine) registerOperationCtx(ctx context.Context, p, agent, kind string) (*operationState, *protocol.Result, *protocol.APIError) {
	return e.registerOperationBoundCtx(ctx, p, agent, kind, true)
}

// registerDetachedOperation admits a P that is deliberately not bound to the
// current session (app.find and notify discovery calls). end(thatP)
// therefore cannot terminate an unrelated active session.
func (e *Engine) registerDetachedOperation(p, agent, kind string) (*operationState, *protocol.Result, *protocol.APIError) {
	return e.registerOperationBoundCtx(context.Background(), p, agent, kind, false)
}

func (e *Engine) registerDetachedOperationCtx(ctx context.Context, p, agent, kind string) (*operationState, *protocol.Result, *protocol.APIError) {
	return e.registerOperationBoundCtx(ctx, p, agent, kind, false)
}

func (e *Engine) registerOperationBound(p, agent, kind string, bindSession bool) (*operationState, *protocol.Result, *protocol.APIError) {
	return e.registerOperationBoundCtx(context.Background(), p, agent, kind, bindSession)
}

func (e *Engine) registerOperationBoundCtx(ctx context.Context, p, agent, kind string, bindSession bool) (*operationState, *protocol.Result, *protocol.APIError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.registerOperationLockedCtx(ctx, p, agent, kind, bindSession)
}

// registerOperationLocked is the same admission without taking the state lock,
// so snap can register its P, resolve the original reference and take the work
// position in one critical section. An explicit end(P) cannot close that P
// between registration and work binding.
func (e *Engine) registerOperationLocked(p, agent, kind string, bindSession bool) (*operationState, *protocol.Result, *protocol.APIError) {
	return e.registerOperationLockedCtx(context.Background(), p, agent, kind, bindSession)
}

func (e *Engine) registerOperationLockedCtx(ctx context.Context, p, agent, kind string, bindSession bool) (*operationState, *protocol.Result, *protocol.APIError) {
	if e.shuttingDown {
		return nil, nil, protocol.NewError(503, protocol.CodeDeviceUnavailable, "服务正在退出")
	}
	if p == "" {
		for {
			p = e.nextOperationIDLocked()
			if _, exists := e.operations[p]; exists {
				continue
			}
			if _, closed := e.closed[p]; !closed {
				break
			}
		}
	}
	if !validOperationID(p) {
		return nil, nil, protocol.Invalid("operation_id 格式无效")
	}
	reqID := eventlog.FromContext(ctx).RequestID
	e.expireEvidenceLocked(time.Now())
	if s := e.evidence; s != nil && s.status.OperationID == p {
		if s.agent != agent {
			return nil, nil, protocol.NewError(409, protocol.CodeOperationNotFound, "原操作不可用")
		}
		if e.log != nil {
			e.log.EventCtx(ctx, eventlog.Debug, "op.replayed",
				eventlog.Str("operation_id", p),
				eventlog.Str("tool", kind),
				eventlog.Str("state", "evidence"))
		}
		return nil, e.operationViewLocked(s.op), nil
	}
	if existing, ok := e.operations[p]; ok {
		if existing.Agent != agent {
			return nil, nil, protocol.NewError(409, protocol.CodeOperationNotFound, "原操作不可用")
		}
		if e.log != nil {
			e.log.EventCtx(ctx, eventlog.Debug, "op.replayed",
				eventlog.Str("operation_id", p),
				eventlog.Str("tool", kind),
				eventlog.Str("state", existing.State))
		}
		return nil, e.operationViewLocked(existing), nil
	}
	if closedAt, ok := e.closed[p]; ok {
		_ = closedAt
		closed := true
		if e.log != nil {
			e.log.EventCtx(ctx, eventlog.Debug, "op.replayed",
				eventlog.Str("operation_id", p),
				eventlog.Str("tool", kind),
				eventlog.Str("state", "closed"))
		}
		return nil, &protocol.Result{
			OperationID: p, OperationState: OperationFinished, Outcome: closedOutcome(e.closedKnown[p]),
			RequestClosed: &closed,
			Recovery: planRecovery(recoveryInput{
				Reference: protocol.RecoveryReferenceP, Code: protocol.CodeRequestClosed,
			}),
		}, nil
	}
	if len(e.operations) >= e.cfg.MaxOperations {
		e.evictOperationsLocked()
		if len(e.operations) >= e.cfg.MaxOperations {
			return nil, nil, protocol.NewError(503, protocol.CodeDeviceUnavailable, "操作记录容量不足")
		}
	}
	op := &operationState{
		ID: p, Agent: agent, Kind: kind, State: OperationRunning,
		Phase: "admitted", CreatedAt: time.Now(),
		RequestID: reqID,
		readEpoch: e.readFIFO.epoch, readInstance: e.app.InstanceID,
	}
	if bindSession && e.session != nil {
		op.SessionOrigin = e.session.Origin
	}
	op.diag.registration = e.nextRegistrationLocked()
	if e.session != nil && e.session.State != SessionEnded {
		op.bindDiagnosis(e.session)
	}
	e.operations[p] = op
	return op, nil, nil
}

func (e *Engine) evictOperationsLocked() {
	protected := map[string]bool{}
	if e.session != nil && e.session.State != SessionEnded {
		protected[e.session.Origin] = true
	}
	if e.work != nil {
		protected[e.work.OperationID] = true
	}
	if e.current != nil {
		protected[e.current.Origin] = true
	}
	var oldest *operationState
	for _, op := range e.operations {
		if protected[op.ID] || op.State != OperationFinished {
			continue
		}
		if oldest == nil || op.CreatedAt.Before(oldest.CreatedAt) {
			oldest = op
		}
	}
	if oldest != nil {
		if s := e.diagOwnerLocked(oldest); s != nil && s.diagnostics != nil && oldest.diag.sealed {
			s.diagnostics.inc(&s.diagnostics.evicted)
		}
		delete(e.operations, oldest.ID)
	}
}

// recordActAction records the semantic action of one act attempt before the
// work position is taken. The status lock is held only for the one bounded
// write; an existing action is never overwritten.
func (e *Engine) recordActAction(op *operationState, action string) {
	if op == nil || action == "" {
		return
	}
	e.mu.Lock()
	if op.State == OperationRunning && op.ActAction == "" {
		op.ActAction = action
	}
	e.mu.Unlock()
}

// setOperationSettleAction fixes the act convergence tier before the work
// position is taken, so the work record carries it into captureAndPublish.
func (e *Engine) setOperationSettleAction(op *operationState, action string, wait bool) {
	if op == nil {
		return
	}
	e.mu.Lock()
	if op.State == OperationRunning {
		op.SettleAction = action
		op.ActWaitRequested = wait
	}
	e.mu.Unlock()
}

// setOperationActWatch fixes the optional post-action burst plan before the
// work position is taken. It never grants sampling authority; the separate
// sampling admission runs only after the complete action is confirmed.
func (e *Engine) setOperationActWatch(op *operationState, fps float64, frames int) {
	if op == nil {
		return
	}
	e.mu.Lock()
	if op.State == OperationRunning {
		op.ActWatchRequested = true
		op.ActWatchFPS = fps
		op.ActWatchFrames = frames
	}
	e.mu.Unlock()
}

// recordScrollAction records the semantic action of one controlled-scroll
// attempt before the work position is taken.
func (e *Engine) recordScrollAction(op *operationState) {
	e.recordActAction(op, "scroll")
}

// commitScrollEffect saves the computed effect as a bounded operation fact. It
// is the last conditional gate before finishOperation: a revoked work, an
// ended/frozen operation or a changed owner leaves the fact uncommitted, so a
// late CPU result can never write back to a frozen P. No device I/O and no tree
// algorithm runs under the lock.
func (e *Engine) commitScrollEffect(work *workState, op *operationState, state string) bool {
	if op == nil || state == "" {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if op.State != OperationRunning || e.work != work ||
		!e.workAuthorizedLocked(work, time.Now()) || work.Ctx.Err() != nil ||
		op.ActAction != "scroll" {
		return false
	}
	op.Effect = &protocol.Effect{State: state}
	return true
}

func (e *Engine) setOperationPhase(op *operationState, phase string) {
	if op == nil {
		return
	}
	e.mu.Lock()
	if op.State == OperationRunning {
		op.Phase = phase
	}
	e.mu.Unlock()
}

func (e *Engine) finishOperation(op *operationState, outcome, phase string, apiErr *protocol.APIError) *protocol.Recovery {
	if op == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.finishOperationLocked(op, outcome, phase, apiErr)
}

// finishOperationLocked is the same terminal transition under a held state
// lock, so one commit decision can check every gate and finish the operation
// without an interleaving STOP. It only saves bounded operation facts.
func (e *Engine) finishOperationLocked(op *operationState, outcome, phase string, apiErr *protocol.APIError) *protocol.Recovery {
	if op == nil {
		return nil
	}
	if op.State == OperationFinished {
		return op.Recovery
	}
	op.State = OperationFinished
	op.Outcome = outcome
	finishWarningsLocked(op)
	op.Phase = phase
	op.FinishedAt = time.Now()
	code := ""
	if apiErr != nil {
		op.Error = apiErr.Public()
		code = apiErr.Code
		if apiErr.HTTPStatus != 0 && apiErr.HTTPStatus != protocol.Status(apiErr.Code) {
			op.HTTPStatus = apiErr.HTTPStatus
		}
	}
	// The terminal summary is written in the same critical section as the
	// operation's own finish, so a later completed operation always has a
	// truthful last_work even when the whole action was shorter than one
	// control heartbeat.
	e.sealDiagnosisLocked(op)
	e.recordSessionLastWorkLocked(op, code, op.FinishedAt)
	e.logOpFinishedLocked(op, apiErr)
	if op.Kind == WorkWatch && phase != "finished" {
		e.log.Event(eventlog.Info, "watch.finished", eventlog.Str("operation_id", op.ID),
			eventlog.Str("tool", WorkWatch), eventlog.Str("phase", phase), eventlog.Str("code", code))
	}
	if isReadOnlyImageWork(op.Kind) {
		// A read-only image terminal has no tool-level next step: the image is delivered
		// once in the first response, and a duplicate P or status(P) replays the
		// same bounded summary without guessing a retry.
		op.Recovery = nil
		return nil
	}
	inputState := op.InputState
	if inputState == "" {
		inputState = inputStateFor(op.Kind, op.AppKind, op.Reference, code, op.Claimed)
	}
	op.Recovery = planRecovery(recoveryInput{
		Tool: op.Kind, AppKind: op.AppKind, Reference: op.Reference, Code: code, Phase: phase,
		Outcome: outcome, Claimed: op.Claimed, Delivered: op.Delivered,
		InputState: inputState, ActAction: op.ActAction,
		Cleanup: cleanupValue(e.cleanupForOriginLocked(op.SessionOrigin)),
	})
	if op.Kind == "act" && (op.ActAction == "text" || outcome == OutcomeUncertain && op.Claimed) {
		// Act recovery is projected read-only from the saved semantic plan plus
		// live facts. Temporary durability blockers must not pollute the stored
		// observe base.
		return op.Recovery
	}
	op.Recovery = e.durabilityRecoveryLocked(protocol.RecoveryReferenceP, inputState, op.Recovery)
	return op.Recovery
}

// setOperationReference records the reference kind the request already used.
// It is a planning fact only and never grants authority.
func (e *Engine) setOperationReference(op *operationState, reference string, ids ...string) {
	if op == nil {
		return
	}
	e.mu.Lock()
	op.Reference = reference
	if len(ids) > 0 {
		e.diagnosisInputLocked(op, ids[0])
	}
	e.mu.Unlock()
}

// bindWorkDeviceLocked freezes the identities of the transport, App and display.
func (e *Engine) bindWorkDeviceLocked(ctx context.Context, session *sessionState) context.Context {
	ctx = device.WithAppInstance(e.bindDeviceGenerationLocked(ctx), e.app.InstanceID)
	generation := ""
	if session != nil && session.State != SessionEnded && session.Mode == "virtual" {
		generation = session.Display.Generation
	}
	return device.WithDisplayGeneration(ctx, generation)
}

// acquireWork takes the single ordinary device work position. Device I/O and
// tree work happen outside the state lock.
func (e *Engine) acquireWork(op *operationState, kind string) (*workState, *protocol.APIError) {
	return e.acquireWorkBudget(op, kind, 0, nil)
}

// acquireShellWork takes the ordinary position for one managed command. The
// request's own budget is bounded by the service margins; the resulting slot
// deadline is also the temporary session-protection deadline. The expected
// session resolved by the caller is re-proved in the same critical section
// that installs the protection, so an expiry or replacement in the admission
// gap can never be masked by the temporary window.
func (e *Engine) acquireShellWork(op *operationState, budget time.Duration,
	expected *sessionState) (*workState, *protocol.APIError) {
	return e.acquireWorkBudget(op, WorkShell, budget, expected)
}

func (e *Engine) acquireWorkBudget(op *operationState, kind string, shellBudget time.Duration,
	expectedShellSession *sessionState) (*workState, *protocol.APIError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	e.detachRetiredLocked(now)
	if e.shuttingDown {
		return nil, protocol.NewError(503, protocol.CodeDeviceUnavailable, "服务正在退出")
	}
	if barrier := e.ordinaryBarrierLocked(op, now); barrier != nil {
		return nil, barrier
	}
	if e.work != nil || e.readFIFO.busy() {
		var blocking string
		if e.work != nil && e.work.Agent == op.Agent {
			blocking = e.work.OperationID
		}
		return nil, &protocol.APIError{
			Code: protocol.CodeDeviceBusy, Message: "设备工作尚未完成",
			HTTPStatus: 409, Outcome: OutcomeNotExecuted,
			Details: map[string]any{"blocking_operation_id": blocking},
		}
	}
	// A managed shell installs a temporary protection below. The expected
	// original session and its lease before that protection are proved in this
	// same critical section, never from an earlier admission snapshot.
	if kind == WorkShell {
		if expectedShellSession == nil || e.session != expectedShellSession ||
			expectedShellSession.State != SessionActive ||
			expectedShellSession.Agent != op.Agent {
			return nil, protocol.NewError(409, protocol.CodeStopped, "命令未派发：原会话已撤销")
		}
		if !e.liveSessionBeforeDeadlineLocked(expectedShellSession, now) {
			return nil, protocol.NewError(409, protocol.CodeSessionExpired, "原会话已过期")
		}
	}
	timeout := e.cfg.WorkTimeout
	switch kind {
	case WorkStart:
		timeout = e.cfg.StartTimeout + e.cfg.WorkTimeout
	case WorkObserve:
		timeout = e.cfg.WorkTimeout + 15*time.Second
	case WorkAct:
		timeout = 2*e.cfg.WorkTimeout + 10*time.Second
	case WorkAppQuery:
		timeout = e.cfg.WorkTimeout + 10*time.Second
	case WorkAppAction:
		timeout = 2*e.cfg.WorkTimeout + 10*time.Second
	case WorkShell:
		if shellBudget <= 0 {
			shellBudget = e.cfg.ShellTimeout
		}
		timeout = shellBudget + e.cfg.ShellWorkMargin
	}
	if e.maintenanceCancel != nil {
		e.maintenanceCancel()
	}
	origin := op.SessionOrigin
	if e.session != nil {
		origin = e.session.Origin
	}
	baseCtx := workTraceContext(context.Background(), nil, op, origin)
	bound := e.bindWorkDeviceLocked(baseCtx, e.session)
	var root context.Context
	var cancelRoot context.CancelFunc
	if op.ActWaitRequested {
		root, cancelRoot = context.WithCancel(bound)
		bound = root
	}
	start := time.Now()
	ctx, cancel := context.WithDeadline(bound, start.Add(timeout))
	if cancelRoot != nil {
		cancelAction := cancel
		cancel = func() { cancelRoot(); cancelAction() }
	}
	work := &workState{
		OperationID: op.ID, Agent: op.Agent, Kind: kind, Phase: "admitted",
		Start: start, Deadline: start.Add(timeout), Ctx: ctx, Cancel: cancel, Projector: e.projector,
		Activity: op.Activity, SettleAction: op.SettleAction, actRoot: root,
		InputGeneration: e.app.InputGeneration,
	}
	op.EnteredWork = true
	if kind == WorkShell {
		// Protection exists in memory from admission, but only work that
		// crosses the dispatch boundary may renew the ordinary lease.
		work.ProtectionUntil = work.Deadline
	}
	if e.session != nil {
		work.SessionEpoch = e.session.Epoch
		work.SessionOrigin = e.session.Origin
		if e.projectorFactory != nil && e.session.State != SessionEnded && e.session.Projector != nil {
			work.Projector = e.session.Projector
		}
	}
	e.preemptPreviewLocked()
	e.work = work
	e.scheduleAcquireLocked(op, now)
	e.broadcastAppLocked()
	return work, nil
}

func (e *Engine) setWorkPhase(work *workState, phase string) {
	e.mu.Lock()
	if e.work == work && work.Phase != phase {
		work.Phase = phase
		e.broadcastAppLocked()
	}
	e.mu.Unlock()
}

// The two bounded prefixes and counts belong to P. In particular, [] is a
// readable zero-match frame and must survive both storage and replay.
func cloneWaitResult(wait *protocol.WaitResult) *protocol.WaitResult {
	out := *wait
	out.Matches = slices.Clone(wait.Matches)
	out.Unknown = slices.Clone(wait.Unknown)
	if wait.Total != nil {
		out.Total = new(*wait.Total)
	}
	if wait.TargetTotal != nil {
		out.TargetTotal = new(*wait.TargetTotal)
	}
	if wait.UnknownTotal != nil {
		out.UnknownTotal = new(*wait.UnknownTotal)
	}
	return &out
}

// setOperationWait saves the bounded condition-wait outcome of one operation.
// The write is conditional: a finished or frozen operation never accepts a
// later value, so a late phase-C result can never rewrite a closed P.
func (e *Engine) setOperationWait(op *operationState, wait *protocol.WaitResult) bool {
	if op == nil || wait == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if op.State != OperationRunning {
		return false
	}
	op.Wait = cloneWaitResult(wait)
	return true
}

// acquireWaitWork takes the single ordinary device work position for one
// condition wait. Reference resolution, the expired-session refusal, the
// ordinary barrier, the work conflict, the work record and the lease renewal
// all happen in one bounded critical section, so a wait can never be admitted
// into an already expired session and then killed halfway through its own
// window. The work context inherits the caller's request context, so a client
// disconnect or an MCP cancellation releases the position immediately. The
// second result is the force-full decision of the resolved reference.
func (e *Engine) acquireWaitWork(op *operationState, agent, reference string,
	parent context.Context, timeout time.Duration) (*workState, bool, *protocol.APIError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	e.detachRetiredLocked(now)
	if e.shuttingDown {
		return nil, false, protocol.NewError(503, protocol.CodeDeviceUnavailable, "服务正在退出")
	}
	target, resolveErr := e.resolveObserveTargetLocked(agent, reference)
	if resolveErr != nil {
		return nil, false, resolveErr
	}
	// A condition wait never revives a lease it found already expired. This is
	// the explicit difference from observe, which lets the work authorization
	// check report control_revoked instead.
	if !e.liveSessionBeforeDeadlineLocked(target.session, now) {
		return nil, false, protocol.NewError(409, protocol.CodeSessionExpired, "原会话已过期")
	}
	if barrier := e.ordinaryBarrierLocked(op, now); barrier != nil {
		return nil, false, barrier
	}
	if e.work != nil || e.readFIFO.busy() {
		var blocking string
		if e.work != nil && e.work.Agent == op.Agent {
			blocking = e.work.OperationID
		}
		return nil, false, &protocol.APIError{
			Code: protocol.CodeDeviceBusy, Message: "设备工作尚未完成",
			HTTPStatus: 409, Outcome: OutcomeNotExecuted,
			Details: map[string]any{"blocking_operation_id": blocking},
		}
	}
	workTimeout := timeout + waitWorkReserve
	if e.maintenanceCancel != nil {
		e.maintenanceCancel()
	}
	parent = workTraceContext(parent, parent, op, target.session.Origin)
	ctx, cancel := context.WithTimeout(e.bindWorkDeviceLocked(parent, target.session), workTimeout)
	work := &workState{
		OperationID: op.ID, Agent: op.Agent, Kind: WorkWaitFor, Phase: "admitted",
		Start: now, Deadline: now.Add(workTimeout), Ctx: ctx, Cancel: cancel,
		Projector: e.projector, SessionEpoch: target.session.Epoch,
		Activity: op.Activity,
	}
	op.EnteredWork = true
	if e.projectorFactory != nil && target.session.State != SessionEnded &&
		target.session.Projector != nil {
		work.Projector = target.session.Projector
	}
	e.preemptPreviewLocked()
	e.work = work
	e.scheduleAcquireLocked(op, now)
	// A successful wait(O) reads one still-usable full candidate, so it is the
	// same reading acknowledgement observe performs after admission.
	if target.obs != nil && target.obs == e.current &&
		target.obs.Full && target.obs.Status == ObservationReady {
		e.confirmBaselineLocked(target.obs)
	}
	e.extendSessionLocked(now, e.cfg.ActivityLeaseDuration)
	e.broadcastAppLocked()
	// A P reference reads a new tree from scratch, so the target carries the
	// same force-full decision observe already honours.
	return work, target.forceFull, nil
}

func (e *Engine) releaseWork(work *workState) {
	e.mu.Lock()
	if e.work == work {
		if obs := e.observations[work.ClaimedO]; obs != nil && obs.Status == ObservationClaimed && obs.ClaimedBy == work.OperationID {
			obs.Status = ObservationRetired
			obs.RetiredAt = time.Now()
		}
		// A geometry reported by the control heartbeat while this work position
		// was held is applied only now, after the last frame authority of this
		// work had its chance to replace it.
		e.applyPendingAppGeometryLocked()
		e.releaseReadPositionLocked(work)
		if work.Cancel != nil {
			work.Cancel()
		}
		e.detachRetiredLocked(time.Now())
		e.broadcastAppLocked()
	}
	e.mu.Unlock()
	e.launchExecutionCleanupRecheck()
}

// workRevoked reports whether STOP/end cancelled this work or its session.
func (e *Engine) workRevoked(work *workState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.workAuthorizedLocked(work, time.Now())
}

// detachedWorkRevoked is the session-free variant used by discovery work
// (apps): it checks the work position, revocation, shutdown and context only.
// It never requires an active session.
func (e *Engine) detachedWorkRevoked(work *workState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return work == nil || e.work != work || work.Revoked ||
		e.shuttingDown || work.Ctx.Err() != nil
}

// sessionForWork returns the session fixed by this work, if still the same.
func (e *Engine) sessionForWork(work *workState) *sessionState {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.workAuthorizedLocked(work, time.Now()) {
		return nil
	}
	// Only immutable snapshots cross the state lock. In particular, display
	// reports and STOP may mutate the original session while an adapter waits.
	snapshot := *e.session
	return &snapshot
}

func sessionBeforeDeadline(session *sessionState, now time.Time) bool {
	return now.Before(session.ExpiresAt)
}

func (e *Engine) workAuthorizedLocked(work *workState, now time.Time) bool {
	return work != nil && e.work == work && !work.Revoked && !e.shuttingDown && e.deviceReady &&
		!e.deviceDisconnectedLocked() && work.Ctx.Err() == nil &&
		(work.actRoot == nil || now.Before(work.Deadline)) &&
		device.TransportGenerationOf(work.Ctx) == e.deviceGeneration &&
		e.session != nil && e.session.State != SessionEnded && e.session.Epoch == work.SessionEpoch &&
		e.liveSessionBeforeDeadlineLocked(e.session, now) &&
		e.session.AppInstanceID == e.app.InstanceID && e.session.ModeGeneration == e.app.ModeGeneration &&
		e.session.Mode == e.app.Mode
}

// workAuthorizedIgnoringDeadlineLocked is the same work/session authority
// without the work-context deadline condition. A deadline that fires on the
// work context is the tool's own budget ending, not a revocation; the caller
// distinguishes the two to project the act deadline freeze.
func (e *Engine) workAuthorizedIgnoringDeadlineLocked(work *workState, now time.Time) bool {
	return work != nil && e.work == work && !work.Revoked && !e.shuttingDown && e.deviceReady &&
		!e.deviceDisconnectedLocked() && work.Ctx != nil &&
		device.TransportGenerationOf(work.Ctx) == e.deviceGeneration &&
		e.session != nil && e.session.State != SessionEnded && e.session.Epoch == work.SessionEpoch &&
		e.liveSessionBeforeDeadlineLocked(e.session, now) &&
		e.session.AppInstanceID == e.app.InstanceID && e.session.ModeGeneration == e.app.ModeGeneration &&
		e.session.Mode == e.app.Mode
}

// confirmDispatch accepts timely completion evidence only. A late adapter
// return cannot rewrite the unknown execution already observed by STOP.
func (e *Engine) confirmDispatch(work *workState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if !e.workAuthorizedLocked(work, now) || work.actReadOnly {
		return false
	}
	if op := e.operations[work.OperationID]; op != nil && op.ActWaitRequested && op.State == OperationRunning {
		op.KnownOutcome = OutcomeExecuted
		work.SettleAnchor = now
	}
	work.DispatchUnknown = false
	return true
}

func (e *Engine) markDispatchUnknown(work *workState) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if work == nil {
		return
	}
	// Semantic uncertainty never recreates a completed input responsibility:
	// only this call's own token can make its dispatch unproven.
	work.DispatchUnknown = work.UI != nil && e.ui == work.UI && e.ui.record.State != uiStateNotDispatched
	if e.session != nil && e.session.Epoch == work.SessionEpoch {
		e.session.ExecutionUnknown = e.executionUnknownLocked()
	}
}

func (e *Engine) clearDispatchUnknown(work *workState) {
	e.mu.Lock()
	defer e.mu.Unlock()
	work.DispatchUnknown = false
}

// busyError builds the controlled busy result for an operation that lost the
// work position.
func (e *Engine) busyError(op *operationState) *protocol.APIError {
	e.mu.Lock()
	defer e.mu.Unlock()
	apiErr := &protocol.APIError{
		Code: protocol.CodeDeviceBusy, Message: "设备工作尚未完成",
		HTTPStatus: 409, Outcome: OutcomeNotExecuted,
	}
	if e.work != nil && op != nil && e.work.Agent == op.Agent {
		apiErr.Details = map[string]any{"blocking_operation_id": e.work.OperationID}
	}
	return apiErr
}

// newResult builds a result owned by one operation. The immutable text_input
// snapshot, when present, is copied into every first result of that operation.
func newResult(op *operationState) *protocol.Result {
	if op == nil {
		return &protocol.Result{}
	}
	result := &protocol.Result{OperationID: op.ID, AutoRecovery: cloneAutoRecovery(op.AutoRecovery), Warnings: terminalWarnings(op)}
	if op.TextInput != nil {
		snapshot := *op.TextInput
		result.TextInput = &snapshot
	}
	return result
}

// newResult takes the same snapshot under the state lock so a concurrent
// stage advance cannot race the pointer/string copy.
func (e *Engine) newResult(op *operationState) *protocol.Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	return newResult(op)
}

// finishWithError marks the operation and returns the public error result. It
// is the single funnel for every tool failure: the recovery projection is
// planned once from the operation's own facts.
func (e *Engine) finishWithError(op *operationState, phase string, apiErr *protocol.APIError) *protocol.Result {
	if apiErr.Outcome == "" {
		apiErr.Outcome = OutcomeNotExecuted
	}
	result := e.newResult(op)
	result.Outcome = apiErr.Outcome
	result.Error = apiErr.Public()
	if apiErr.HTTPStatus != 0 && apiErr.HTTPStatus != protocol.Status(apiErr.Code) {
		// Preserve phase-specific HTTP status without changing the wire code.
		result.HTTPStatus = apiErr.HTTPStatus
	}
	result.Recovery = e.finishOperation(op, apiErr.Outcome, phase, apiErr)
	if apiErr.Details != nil {
		if blocking, ok := apiErr.Details["blocking_operation_id"].(string); ok {
			result.BlockingOperationID = blocking
		}
	}
	return result
}

func (e *Engine) logOpFinishedLocked(op *operationState, apiErr *protocol.APIError) {
	if e == nil || e.log == nil || op == nil {
		return
	}
	code := ""
	blocking := ""
	if apiErr != nil {
		code = apiErr.Code
		if apiErr.Code == protocol.CodeDeviceBusy && apiErr.Details != nil {
			blocking, _ = apiErr.Details["blocking_operation_id"].(string)
		}
	} else if op.Error != nil {
		code = op.Error.Code
	}
	level := eventlog.Info
	if apiErr != nil || op.Error != nil || op.Outcome == OutcomeUncertain || op.Outcome == OutcomePartial {
		level = eventlog.Warn
	}
	ms := op.FinishedAt.Sub(op.CreatedAt)
	if ms < 0 {
		ms = 0
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", op.ID),
		eventlog.Str("tool", op.Kind),
		eventlog.Bool("claimed", op.Claimed),
		eventlog.Int("warning_count", len(op.Warnings)),
		eventlog.Duration("ms", ms),
	}
	if op.RequestID != "" {
		fields = append(fields, eventlog.Str("request_id", op.RequestID))
	}
	if op.SessionOrigin != "" {
		fields = append(fields, eventlog.Str("origin", op.SessionOrigin))
	}
	if op.AppKind != "" {
		fields = append(fields, eventlog.Str("app_kind", op.AppKind))
	}
	if op.ActAction != "" {
		fields = append(fields, eventlog.Str("action", op.ActAction))
	}
	if op.Outcome != "" {
		fields = append(fields, eventlog.Str("outcome", op.Outcome))
	}
	if op.Phase != "" {
		fields = append(fields, eventlog.Str("phase", op.Phase))
	}
	if code != "" {
		fields = append(fields, eventlog.Str("code", code))
	}
	if op.ObservationID != "" {
		fields = append(fields, eventlog.Str("observation_id", op.ObservationID))
	}
	if blocking != "" {
		fields = append(fields, eventlog.Str("blocking_operation_id", blocking))
	}
	e.log.Event(level, "op.finished", fields...)
}

var _ = context.Background
var _ = strings.HasPrefix
