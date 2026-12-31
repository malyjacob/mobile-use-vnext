package engine

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// observeTarget is the resolved original owner of an observe request.
type observeTarget struct {
	session   *sessionState
	obs       *observationState
	p         *operationState
	forceFull bool
}

// Observe performs one new read-only acquisition for an existing session. It
// never creates a session, never changes ownership and never confirms another
// caller's baseline.
func (e *Engine) Observe(ctx context.Context, agent, p string, req *protocol.ObserveRequest) (finalResult *protocol.Result, finalErr *protocol.APIError) {
	op, duplicate, apiErr := e.registerOperationCtx(ctx, p, agent, "observe")
	if apiErr != nil {
		return nil, apiErr
	}
	if duplicate != nil {
		return duplicate, nil
	}
	return e.observeRegistered(ctx, agent, op, req, nil)
}

func (e *Engine) observeRegistered(ctx context.Context, agent string, op *operationState, req *protocol.ObserveRequest, evidence *evidenceAttempt) (finalResult *protocol.Result, finalErr *protocol.APIError) {
	defer func() { e.applyFrozenResult(op, &finalResult) }()
	if evidence != nil && (ctx.Err() != nil || evidence.slot.ctx.Err() != nil) {
		return e.finishObserveError(op, "admission", protocol.NewError(409, protocol.CodeStopped, "观察已撤销")), nil
	}
	e.setOperationReference(op, referenceKind(req.Reference), req.Reference)
	e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
		r.ImageRequested = req.Image
	})
	observeAction := "capture"
	if req.WaitMS > 0 {
		observeAction = "wait"
	}
	activity := controlActivity{Action: observeAction}
	if req.Image {
		activity.WithImage = controlBool(true)
	}
	e.setControlActivity(op, activity)
	target, resolveErr := e.resolveObserveTarget(agent, req.Reference)
	if resolveErr != nil {
		return e.finishObserveError(op, "admission", resolveErr), nil
	}
	work, busy := e.acquireWork(op, WorkObserve)
	if busy != nil {
		return e.finishObserveError(op, "admission", busy), nil
	}
	defer e.releaseWork(work)
	e.setOperationPhase(op, "admission")

	// Re-prove the reference and this request's work ownership under one lock
	// before renewing. A reference that stopped naming the caller's current live
	// session during admission (expiry, replacement, revocation) must not renew
	// whatever session happens to be current now.
	e.mu.Lock()
	stillTarget, renewErr := e.resolveObserveTargetLocked(agent, req.Reference)
	if renewErr != nil {
		e.mu.Unlock()
		return e.finishObserveError(op, "admission", renewErr), nil
	}
	if stillTarget.session != target.session || stillTarget.obs != target.obs ||
		stillTarget.p != target.p {
		e.mu.Unlock()
		return e.finishObserveError(op, "admission",
			protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")), nil
	}
	if renewErr = e.renewAdmittedActivityLocked(target.session, work, time.Now()); renewErr != nil {
		e.mu.Unlock()
		return e.finishObserveError(op, "admission", renewErr), nil
	}
	op.rec.OrigSessionEpoch = target.session.Epoch
	// A successful observe(O) is a reading acknowledgement of one still-usable
	// full candidate. It happens only after work admission.
	if target.obs != nil && target.obs == e.current &&
		target.obs.Full && target.obs.Status == ObservationReady {
		e.confirmBaselineLocked(target.obs)
	}
	e.mu.Unlock()

	if req.WaitMS > 0 {
		e.setOperationPhase(op, "wait")
		timer := time.NewTimer(time.Duration(req.WaitMS) * time.Millisecond)
		select {
		case <-timer.C:
		case <-work.Ctx.Done():
			timer.Stop()
			return e.finishObserveError(op, "wait",
				protocol.NewError(409, protocol.CodeStopped, "观察已撤销")), nil
		}
		timer.Stop()
	}
	if e.workRevoked(work) {
		return e.finishObserveError(op, "admission",
			protocol.NewError(409, protocol.CodeStopped, "观察已撤销")), nil
	}

	captureCtx := work.Ctx
	if evidence != nil {
		combined, cancel := context.WithCancel(work.Ctx)
		stopRequest := context.AfterFunc(ctx, cancel)
		stopSlot := context.AfterFunc(evidence.slot.ctx, cancel)
		defer func() { stopRequest(); stopSlot(); cancel() }()
		captureCtx = context.WithValue(combined, evidenceContextKey{}, evidence)
	}
	e.setOperationPhase(op, "capture")
	public, _, captureErr := e.captureAndPublish(captureCtx, work, target.session,
		target.forceFull || req.Full, req.Image, "observe", nil)
	result := newResult(op)
	if captureErr != nil {
		// The acquisition may still return read-only image material of its own
		// failed tree; never replace that with a synthetic shape.
		if public != nil {
			result.Observation = public
		} else {
			result.Observation = &protocol.Observation{
				Status: "failed", Missing: []string{"tree"}, Error: captureErr.Public(),
			}
		}
		e.mu.Lock()
		if e.session != nil && e.session.State == SessionEnded {
			result.IncludeSession = true
			result.Session = e.sessionViewLocked(e.session)
		}
		e.mu.Unlock()
		e.diagnosisFailure(op, result.Observation)
		e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
			r.ObsErrorCode = captureErr.Code
			if result.Observation != nil && result.Observation.Image != nil && result.Observation.Image.Error != nil {
				r.ImageErrorCode = result.Observation.Image.Error.Code
			}
		})
		e.finishOperation(op, "", "failed", captureErr)
		e.projectResultRecovery(op, result)
		return result, nil
	}
	e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
		r.HasPublishedObs = true
		if public != nil {
			r.PublishedObsID = public.ID
			if public.Image != nil && public.Image.Error != nil {
				r.ImageErrorCode = public.Image.Error.Code
			}
		}
	})
	result.Observation = public
	e.finishOperation(op, "", "finished", nil)
	e.projectResultRecovery(op, result)
	return result, nil
}

func (e *Engine) resolveObserveTarget(agent, reference string) (*observeTarget, *protocol.APIError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.resolveObserveTargetLocked(agent, reference)
}

// resolveObserveTargetLocked is the same resolution without taking the state
// lock, so a single admission critical section can resolve a reference and take
// the work position atomically. The caller holds e.mu.
func (e *Engine) resolveObserveTargetLocked(agent, reference string) (*observeTarget, *protocol.APIError) {
	session := e.session
	kind, obs, p := e.findReferenceLocked(reference)
	target := &observeTarget{session: session, obs: obs, p: p}
	switch kind {
	case "O":
		if obs == nil {
			return nil, protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
		}
		if obs.Agent != agent {
			return nil, protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
		}
		if session == nil || session.State == SessionEnded ||
			obs.SessionEpoch != session.Epoch {
			return nil, protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
		}
	case "P":
		if p == nil {
			if _, closed := e.closed[reference]; closed {
				return nil, protocol.NewError(409, protocol.CodeRequestClosed, "原请求已封闭")
			}
			return nil, protocol.NewError(409, protocol.CodeOperationUnknown, "原操作不可用")
		}
		if p.Agent != agent {
			return nil, protocol.NewError(409, protocol.CodeOperationUnknown, "原操作不可用")
		}
		if session == nil || session.State == SessionEnded ||
			p.SessionOrigin != session.Origin {
			return nil, protocol.NewError(409, protocol.CodeReferenceNoSession,
				"原操作没有可用的活动会话")
		}
		target.forceFull = true
	default:
		return nil, protocol.Invalid("reference 类型无效")
	}
	if session == nil || session.State == SessionEnded {
		return nil, protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	}
	return target, nil
}

// finishObserveError marks a read-only request failed without inventing an
// action outcome.
func (e *Engine) finishObserveError(op *operationState, phase string, apiErr *protocol.APIError) *protocol.Result {
	result := newResult(op)
	result.Error = apiErr.Public()
	result.Recovery = e.finishOperation(op, "", phase, apiErr)
	if apiErr.Details != nil {
		if blocking, ok := apiErr.Details["blocking_operation_id"].(string); ok {
			result.BlockingOperationID = blocking
		}
	}
	return result
}
