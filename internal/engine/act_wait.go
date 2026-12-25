package engine

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// enterActWait makes the transition once, without acquiring a second work
// position. A device call that kept the dispatch context cannot inherit the
// read budget. Both contexts descend from the same bound cancellation root.
func (e *Engine) enterActWait(work *workState, op *operationState, session *sessionState,
	options *protocol.ActWaitOptions) *sessionState {
	policy := e.actSettlePolicy(work.SettleAction)
	window := time.Duration(options.EffectiveTimeoutSeconds()) * time.Second
	end := work.SettleAnchor.Add(policy.InitialDelay + window + waitWorkReserve)

	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if work.actRoot == nil || work.actReadOnly || e.operations[work.OperationID] != op ||
		op.State != OperationRunning || op.KnownOutcome != OutcomeExecuted ||
		!e.workAuthorizedLocked(work, now) || !now.Before(end) ||
		e.session.State != SessionActive || e.session.Epoch != session.Epoch ||
		e.session.Display.ID != session.Display.ID || e.session.Display.Generation != session.Display.Generation {
		return nil
	}
	ctx, cancel := context.WithDeadline(work.actRoot, end)
	cancelAll := work.Cancel
	work.Cancel = func() { cancelAll(); cancel() }
	work.Ctx, work.Deadline, work.actReadOnly = ctx, end, true
	work.Phase = "act.wait.poll"
	e.broadcastAppLocked()
	snapshot := *e.session
	return &snapshot
}

func (e *Engine) captureActWait(work *workState, session *sessionState, previous *observationState,
	action *protocol.ActRequest, matcher *observation.Query) (*protocol.Observation, *observationState, *protocol.WaitResult, *protocol.APIError) {
	options := action.WaitFor
	req := &protocol.WaitForRequest{
		Target: options.Target, State: options.State, Until: options.Until,
		TimeoutSeconds: options.EffectiveTimeoutSeconds(), Stable: options.Stable,
		Full: options.Full, Image: action.Image,
	}
	delay := settleInitialWait(e.actSettlePolicy(work.SettleAction), work, time.Now())
	if !pauseInterruptible(work.Ctx, delay) || e.workRevoked(work) {
		return nil, nil, nil, stoppedWaitError()
	}
	started := time.Now()
	run := &waitRun{stopReason: protocol.QualityStopNotSampled}
	trigger, candidate, err := e.pollWaitConditions(work, session, req, matcher, run,
		started.Add(time.Duration(req.TimeoutSeconds)*time.Second))
	if err != nil {
		return nil, nil, nil, err
	}

	ctx, cancel := context.WithTimeout(work.Ctx, waitCaptureReserve)
	defer cancel()
	end, _ := ctx.Deadline()
	act := &actWaitCommit{ctx: ctx, deadline: end, started: started, trigger: trigger,
		previous: previous, matcher: matcher, req: req}
	e.setWorkPhase(work, "act.wait.capture")
	if e.workRevoked(work) {
		return nil, nil, nil, stoppedWaitError()
	}
	publication, err := e.completeWaitCapture(ctx, work, session, candidate, req, run, false, act)
	if err != nil {
		if e.workRevoked(work) {
			return nil, nil, nil, stoppedWaitError()
		}
		now := time.Now()
		wait := &protocol.WaitResult{Trigger: trigger, ElapsedMS: now.Sub(started).Milliseconds()}
		if act.expired(now) {
			return nil, nil, wait, waitCaptureExpired()
		}
		return publication.public, nil, wait, err
	}
	e.logWaitDone(work.OperationID, trigger, run, started)
	return publication.public, publication.obs, act.result, nil
}

// A published but undeliverable observation may be named by the historical
// summary. It must not authorize a follow-up input, even on a live session.
func (e *Engine) retireActWaitObservationLocked(op *operationState, work *workState, now time.Time) {
	if current := e.current; current != nil && current.Status == ObservationReady &&
		current.ID == op.ObservationID && current.SessionEpoch == work.SessionEpoch {
		current.Status, current.RetiredAt = ObservationRetired, now
	}
}

// actWaitCommit belongs to this acquisition alone. Only the bounded result
// for the winning numbering can be retained in P. No query is retained.
type actWaitCommit struct {
	ctx               context.Context
	started, deadline time.Time
	trigger           string
	previous          *observationState
	matcher           *observation.Query
	req               *protocol.WaitForRequest
	byTree            map[*protocol.ReadTree]*protocol.WaitResult
	result            *protocol.WaitResult
}

func (a *actWaitCommit) expired(now time.Time) bool {
	return a != nil && (!now.Before(a.deadline) || a.ctx.Err() != nil)
}

func waitCaptureExpired() *protocol.APIError {
	return protocol.NewError(503, protocol.CodeHierarchyFailed, "等待后的验证采集已超时")
}

func (a *actWaitCommit) prepare(full *protocol.ReadTree, candidates []baselineDeltaCandidate) *protocol.APIError {
	if a.matcher == nil {
		return nil
	}
	a.byTree = make(map[*protocol.ReadTree]*protocol.WaitResult, 1+len(candidates))
	add := func(tree *protocol.ReadTree) *protocol.APIError {
		q, err := a.matcher.EvaluateContext(a.ctx, tree)
		if err != nil {
			return waitCaptureExpired()
		}
		wait := &protocol.WaitResult{}
		setWaitCondition(wait, a.req, q)
		a.byTree[tree] = wait
		return nil
	}
	if err := add(full); err != nil {
		return err
	}
	for _, c := range candidates {
		if err := add(c.compact); err != nil {
			return err
		}
	}
	return nil
}

// bindLocked runs only at the existing O commit point. Failed validation
// instead retains a trigger at normal operation finish, never on revocation.
func (a *actWaitCommit) bindLocked(op *operationState, compact *protocol.ReadTree, id string, now time.Time) {
	wait := &protocol.WaitResult{}
	if a.matcher != nil {
		wait = a.byTree[compact]
		wait.ObservationID = id
	}
	wait.Trigger, wait.ElapsedMS = a.trigger, now.Sub(a.started).Milliseconds()
	a.result, op.Wait = wait, cloneWaitResult(wait)
}
