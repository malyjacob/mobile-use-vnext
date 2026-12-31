package engine

import (
	"context"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// statusTimer abstracts time.Timer so unit tests can drive deadlines and pure
// time boundaries deterministically without flaky wall-clock sleeps.
type statusTimer interface {
	Chan() <-chan time.Time
	Stop() bool
}

type realStatusTimer struct {
	t *time.Timer
}

func (r realStatusTimer) Chan() <-chan time.Time { return r.t.C }
func (r realStatusTimer) Stop() bool             { return r.t.Stop() }

var (
	statusNow      = time.Now
	statusNewTimer = func(d time.Duration) statusTimer {
		return realStatusTimer{t: time.NewTimer(d)}
	}
)

func statusCanceledError() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeRequestClosed, "状态查询已取消")
}

// selfWaitBaseline is the state tuple compared across wakeups for self status
// waiting. Ordinary heartbeats (LastSync advancing with the same readiness and
// ownership) leave the tuple unchanged and do not exit the wait.
type selfWaitBaseline struct {
	canStart       bool
	blockingCode   string
	workPtr        *workState
	workOpID       string
	workAgent      string
	fifoBusy       bool
	installHeld    bool
	sessionEpoch   int64
	appInstanceID  string
	modeGeneration string
	stopEventSeq   uint64
}

func (e *Engine) captureSelfBaselineLocked(now time.Time) selfWaitBaseline {
	canStart, blocking := e.canStartLocked(now)
	b := selfWaitBaseline{
		canStart:       canStart,
		blockingCode:   blocking,
		fifoBusy:       e.readFIFO.busy(),
		installHeld:    e.install.held,
		appInstanceID:  e.app.InstanceID,
		modeGeneration: e.app.ModeGeneration,
		stopEventSeq:   e.stopEventSeq,
	}
	if e.work != nil && !workBeyondHandover(e.work, now) {
		b.workPtr = e.work
		b.workOpID = e.work.OperationID
		b.workAgent = e.work.Agent
	}
	if e.session != nil && e.session.State != SessionEnded {
		b.sessionEpoch = e.session.Epoch
	}
	return b
}

// selfStateWaitableLocked reports whether the current self state is one of the
// W-waitable blocking rows defined in status.md.
func (e *Engine) selfStateWaitableLocked(b selfWaitBaseline) bool {
	if b.canStart || e.shuttingDown {
		return false
	}
	if e.app.StopPending != nil || e.stopPendingLocked() {
		return false
	}
	switch b.blockingCode {
	case protocol.CodeDeviceBusy, "shell_pending",
		protocol.CodeRecovering, "recovery_pending",
		"control_sync_pending":
		return true
	case protocol.CodeDeviceUnavailable:
		return e.blockedReason == "" && !e.shuttingDown
	case "ledger_unavailable":
		e.persistScheduleMu.Lock()
		persistAdvancing := e.persistRunning || e.persistRequested
		e.persistScheduleMu.Unlock()
		return persistAdvancing ||
			(e.ui != nil && e.ui.saving) || e.recoveryRunning
	default:
		return false
	}
}

func earlierBoundary(best, cand time.Time, now time.Time) time.Time {
	if cand.IsZero() || !cand.After(now) {
		return best
	}
	if best.IsZero() || cand.Before(best) {
		return cand
	}
	return best
}

func (e *Engine) nextSelfBoundaryLocked(now time.Time) time.Time {
	var best time.Time
	if e.session != nil && e.session.State != SessionEnded {
		best = earlierBoundary(best, e.effectiveSessionExpiryLocked(), now)
	}
	if !e.app.LastSync.IsZero() && e.cfg.AppFreshness > 0 {
		// appFreshLocked uses <= AppFreshness, so add 1ns to wake past expiry.
		best = earlierBoundary(best, e.app.LastSync.Add(e.cfg.AppFreshness).Add(time.Nanosecond), now)
	}
	if e.work != nil {
		if !e.work.Deadline.IsZero() {
			best = earlierBoundary(best, e.work.Deadline, now)
		}
		if e.work.Revoked && !e.work.RevokedAt.IsZero() {
			best = earlierBoundary(best, e.work.RevokedAt.Add(retirementHandover), now)
		}
	}
	if e.shell != nil && !e.shell.settled() {
		best = earlierBoundary(best, e.shellBarrierLimit(e.shell), now)
	}
	return best
}

func (e *Engine) nextOpBoundaryLocked(op *operationState, now time.Time, waitingCleanup bool) time.Time {
	var best time.Time
	if op == nil {
		return best
	}
	if e.session != nil && e.session.State != SessionEnded &&
		op.SessionOrigin != "" && e.session.Origin == op.SessionOrigin {
		best = earlierBoundary(best, e.effectiveSessionExpiryLocked(), now)
	}
	if e.work != nil && e.work.OperationID == op.ID {
		if !e.work.Deadline.IsZero() {
			best = earlierBoundary(best, e.work.Deadline, now)
		}
		if e.work.Revoked && !e.work.RevokedAt.IsZero() {
			best = earlierBoundary(best, e.work.RevokedAt.Add(retirementHandover), now)
		}
	}
	if waitingCleanup && e.cfg.CleanupTimeout > 0 {
		if cleanup := e.cleanupForOriginLocked(op.SessionOrigin); cleanup != nil &&
			cleanup.State == protocol.CleanupPending && !cleanup.StartedAt.IsZero() {
			best = earlierBoundary(best, cleanup.StartedAt.Add(e.cfg.CleanupTimeout), now)
		}
	}
	return best
}

func (e *Engine) opStopActiveLocked(op *operationState) bool {
	if op == nil {
		return false
	}
	if op.rec.StoppedByUser {
		return true
	}
	if op.SessionOrigin != "" {
		if s := e.sessionByOriginLocked(op.SessionOrigin); s != nil {
			if s.StoppedByUser || isUserStopReason(s.Reason) {
				return true
			}
			if s == e.session && s.Agent == op.Agent &&
				(e.app.StopPending != nil || e.stopPendingLocked()) {
				return true
			}
		}
	}
	return false
}

func (e *Engine) statusWait(ctx context.Context, agent string, req *protocol.StatusRequest) (*protocol.Result, *protocol.APIError) {
	if err := ctx.Err(); err != nil {
		return nil, statusCanceledError()
	}
	started := statusNow()
	deadline := started.Add(time.Duration(req.WaitMS) * time.Millisecond)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if req.Reference == "" {
		return e.statusWaitSelf(ctx, agent, req.WaitMS, started, deadline)
	}
	if strings.HasPrefix(req.Reference, "P") {
		return e.statusWaitOp(ctx, agent, req.Reference, req.WaitMS, started, deadline)
	}
	return nil, protocol.Invalid("reference 类型无效")
}

func (e *Engine) statusWaitSelf(ctx context.Context, agent string, waitMS int, started, deadline time.Time) (*protocol.Result, *protocol.APIError) {
	e.mu.Lock()
	now := statusNow()
	startStopSeq := e.stopEventSeq
	base := e.captureSelfBaselineLocked(now)
	if !e.selfStateWaitableLocked(base) {
		meta := statusWaitMeta{
			Waited:  true,
			WaitMS:  waitMS,
			Elapsed: now.Sub(started),
		}
		res := e.statusSelfLocked(agent, now, meta, false)
		e.mu.Unlock()
		return res, nil
	}

	ch := make(chan struct{}, 1)
	e.registerStatusWaiterLocked(ch)

	for {
		if err := ctx.Err(); err != nil {
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return nil, statusCanceledError()
		}
		if !now.Before(deadline) {
			meta := statusWaitMeta{
				Waited:    true,
				WaitMS:    waitMS,
				Elapsed:   now.Sub(started),
				Exhausted: true,
				Changed:   false,
			}
			res := e.statusSelfLocked(agent, now, meta, false)
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return res, nil
		}

		// Drain any prior signal while still holding e.mu and immediately after
		// evaluating base so no wakeup can be lost.
		select {
		case <-ch:
		default:
		}
		waitUntil := deadline
		if b := e.nextSelfBoundaryLocked(now); !b.IsZero() && b.Before(waitUntil) {
			waitUntil = b
		}
		waitDur := waitUntil.Sub(now)
		e.mu.Unlock()

		timer := statusNewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			e.mu.Lock()
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return nil, statusCanceledError()
		case <-ch:
			timer.Stop()
		case <-timer.Chan():
			timer.Stop()
		}

		e.mu.Lock()
		now = statusNow()
		stopObserved := e.stopEventSeq != startStopSeq
		cur := e.captureSelfBaselineLocked(now)
		if stopObserved || e.shuttingDown || cur != base || !e.selfStateWaitableLocked(cur) {
			changed := stopObserved || e.shuttingDown || cur != base || !e.selfStateWaitableLocked(cur)
			meta := statusWaitMeta{
				Waited:    true,
				WaitMS:    waitMS,
				Elapsed:   now.Sub(started),
				Exhausted: false,
				Changed:   changed,
			}
			res := e.statusSelfLocked(agent, now, meta, stopObserved)
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return res, nil
		}
	}
}

const (
	opWaitNone = iota
	opWaitRunning
	opWaitCleanupPending
)

func (e *Engine) statusWaitOp(ctx context.Context, agent, reference string, waitMS int, started, deadline time.Time) (*protocol.Result, *protocol.APIError) {
	e.mu.Lock()
	now := statusNow()
	startStopSeq := e.stopEventSeq
	_, _, op := e.findReferenceLocked(reference)
	if op == nil || op.Agent != agent {
		meta := statusWaitMeta{
			Waited:  true,
			WaitMS:  waitMS,
			Elapsed: now.Sub(started),
		}
		res, apiErr := e.statusOperationNoRenewLocked(agent, reference, op, now, meta, false)
		e.mu.Unlock()
		return res, apiErr
	}

	// Pin this exact operation record; never rebind if evicted or replaced.
	pinnedOp := op
	pinnedSession := e.sessionByOriginLocked(pinnedOp.SessionOrigin)

	// Renew the caller's live session ONCE at entry only, never inside the wait loop.
	if pinnedOp.SessionOrigin != "" {
		e.renewCurrentSessionLocked(pinnedSession, now)
	}

	// Choose at most one waiting stage (single-stage rule in status.md).
	mode := opWaitNone
	if !e.shuttingDown && !e.opStopActiveLocked(pinnedOp) {
		switch pinnedOp.State {
		case OperationRunning:
			mode = opWaitRunning
		case OperationFinished:
			refusedBorrowed := pinnedOp.Error != nil && pinnedOp.Error.Code == protocol.CodeEndBorrowed
			if !refusedBorrowed {
				if cleanup := e.cleanupForOriginLocked(pinnedOp.SessionOrigin); cleanup != nil && cleanup.State == protocol.CleanupPending {
					mode = opWaitCleanupPending
				}
			}
		}
	}

	if mode == opWaitNone {
		meta := statusWaitMeta{
			Waited:  true,
			WaitMS:  waitMS,
			Elapsed: now.Sub(started),
		}
		res, apiErr := e.statusOperationNoRenewLocked(agent, reference, pinnedOp, now, meta, false)
		e.mu.Unlock()
		return res, apiErr
	}

	ch := make(chan struct{}, 1)
	e.registerStatusWaiterLocked(ch)

	for {
		if err := ctx.Err(); err != nil {
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return nil, statusCanceledError()
		}
		if !now.Before(deadline) {
			meta := statusWaitMeta{
				Waited:    true,
				WaitMS:    waitMS,
				Elapsed:   now.Sub(started),
				Exhausted: true,
				Changed:   false,
			}
			res, apiErr := e.statusOperationNoRenewLocked(agent, reference, pinnedOp, now, meta, false)
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return res, apiErr
		}

		select {
		case <-ch:
		default:
		}
		waitUntil := deadline
		if b := e.nextOpBoundaryLocked(pinnedOp, now, mode == opWaitCleanupPending); !b.IsZero() && b.Before(waitUntil) {
			waitUntil = b
		}
		waitDur := waitUntil.Sub(now)
		e.mu.Unlock()

		timer := statusNewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			e.mu.Lock()
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return nil, statusCanceledError()
		case <-ch:
			timer.Stop()
		case <-timer.Chan():
			timer.Stop()
		}

		e.mu.Lock()
		now = statusNow()
		evicted := e.operations[reference] != pinnedOp
		stopObserved := e.opStopActiveLocked(pinnedOp) ||
			(e.stopEventSeq != startStopSeq && e.stopEventAffectsOpLocked(pinnedOp, pinnedSession))
		if evicted {
			meta := statusWaitMeta{
				Waited:    true,
				WaitMS:    waitMS,
				Elapsed:   now.Sub(started),
				Exhausted: false,
				Changed:   true,
			}
			res, apiErr := e.statusOperationNoRenewLocked(agent, reference, nil, now, meta, stopObserved)
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return res, apiErr
		}
		if stopObserved || e.shuttingDown {
			meta := statusWaitMeta{
				Waited:    true,
				WaitMS:    waitMS,
				Elapsed:   now.Sub(started),
				Exhausted: false,
				Changed:   true,
			}
			res, apiErr := e.statusOperationNoRenewLocked(agent, reference, pinnedOp, now, meta, stopObserved)
			e.unregisterStatusWaiterLocked(ch)
			e.mu.Unlock()
			return res, apiErr
		}
		switch mode {
		case opWaitRunning:
			// Only exit when leaving OperationRunning. Phase changes alone keep waiting.
			if pinnedOp.State != OperationRunning {
				meta := statusWaitMeta{
					Waited:    true,
					WaitMS:    waitMS,
					Elapsed:   now.Sub(started),
					Exhausted: false,
					Changed:   true,
				}
				res, apiErr := e.statusOperationNoRenewLocked(agent, reference, pinnedOp, now, meta, false)
				e.unregisterStatusWaiterLocked(ch)
				e.mu.Unlock()
				return res, apiErr
			}
		case opWaitCleanupPending:
			cleanup := e.cleanupForOriginLocked(pinnedOp.SessionOrigin)
			if cleanup == nil || cleanup.State != protocol.CleanupPending {
				meta := statusWaitMeta{
					Waited:    true,
					WaitMS:    waitMS,
					Elapsed:   now.Sub(started),
					Exhausted: false,
					Changed:   true,
				}
				res, apiErr := e.statusOperationNoRenewLocked(agent, reference, pinnedOp, now, meta, false)
				e.unregisterStatusWaiterLocked(ch)
				e.mu.Unlock()
				return res, apiErr
			}
		}
	}
}

// stopEventAffectsOpLocked avoids attributing a later unrelated session's STOP
// to an already-ended independent operation while still catching a STOP that
// hit the pinned operation's own session immediately before a new sync.
func (e *Engine) stopEventAffectsOpLocked(op *operationState, pinnedSession *sessionState) bool {
	if op == nil {
		return false
	}
	if op.SessionOrigin == "" {
		return true
	}
	if e.session != nil && e.session.State != SessionEnded && e.session.Origin == op.SessionOrigin {
		return true
	}
	if pinnedSession != nil && (pinnedSession.StoppedByUser || isUserStopReason(pinnedSession.Reason)) {
		return true
	}
	if e.lastSession != nil && e.lastSession.Origin == op.SessionOrigin &&
		(e.lastSession.StoppedByUser || isUserStopReason(e.lastSession.Reason)) {
		return true
	}
	return false
}
