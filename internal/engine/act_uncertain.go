package engine

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Only the original work can commit this terminal, together with its new O.
// The immutable error is also the freeze fallback on a live work deadline.
type uncertainDelivery struct {
	op    *operationState
	err   *protocol.APIError
	phase string
}

func markCompletionRisk(op *operationState) {
	op.Warnings = mergeWarnings(op.Warnings, []protocol.WarningView{{Code: protocol.WarningActionCompletionUnknown}})
}

func (e *Engine) finishUncertainAct(work *workState, op *operationState, session *sessionState, prev *observationState, ended time.Time, err *protocol.APIError, image bool) *protocol.Result {
	e.mu.Lock()
	u := &uncertainDelivery{op: op, err: err, phase: "dispatch"}
	tier := op.SettleAction
	if op.TextStage != nil {
		tier = settleActionAct
		if op.TextStage.currentStage == textStageWrite || op.TextStage.currentStage == textStageVerify {
			tier = settleActionTextWrite
		}
		switch {
		case isFocusUnconfirmedError(err):
			u.phase = "focus_unconfirmed"
		case isWriteRejectedError(err):
			u.phase = "write_rejected"
			tier = settleActionTextWrite
		}
	}
	revoked, deadline := e.textDeliveryAuthorityLocked(work, time.Now())
	canRead := false
	if op.State == OperationRunning {
		work.uncertain = u
		work.actReadOnly = true
		op.KnownOutcome = OutcomeUncertain
		pending := work.UI != nil && work.UI.record.State == uiStateMayDispatch
		if work.completionUnknown || pending {
			markCompletionRisk(op)
		}
		if ended.IsZero() || work.completionUnknown {
			ended = work.inputReturnedAt
		}
		if ended.IsZero() {
			ended = time.Now()
		}
		work.SettleAnchor = ended
		canRead = op.Claimed && !pending && !revoked && !deadline
	}
	e.mu.Unlock()
	var public *protocol.Observation
	if canRead {
		policy := e.actSettlePolicy(tier)
		if work.completionUnknown {
			policy = completionPolicy()
		}
		public, _, _ = e.captureAndPublishWithOptions(work.Ctx, work, session, false, image, "act", nil, prev, &policy, false)
	}
	e.mu.Lock()
	if op.State == OperationRunning {
		revoked, _ = e.textDeliveryAuthorityLocked(work, time.Now())
		if revoked {
			if op.TextStage != nil {
				u.err = e.textErrorLocked(op, 409, protocol.CodeStopped, "原工作已撤销", op.TextStage.currentStage, textReasonAuthorizationRevoked, OutcomeUncertain, nil)
			} else {
				u.err = protocol.NewError(409, protocol.CodeStopped, "原工作已撤销")
			}
			if u.phase != "dispatch" {
				u.phase += "_revoked"
			}
		}
		e.actWatchFreezeLocked(op, false)
		e.finishOperationLocked(op, OutcomeUncertain, u.phase, u.err)
	}
	result := newResult(op)
	result.Outcome = op.Outcome
	if op.Error != nil {
		copyErr := *op.Error
		copyErr.Details = protocol.CloneErrorDetails(op.Error.Details)
		result.Error = &copyErr
	}
	if op.Delivered && deliveredReadyObservation(public) {
		op.rec.HasPublishedObs = true
		op.rec.PublishedObsID = public.ID
		result.Observation = public
	}
	if op.ActAction == "scroll" {
		result.Effect = &protocol.Effect{State: protocol.EffectUnknown}
	}
	result.Recovery = e.projectFirstResponseRecoveryLocked(op, result, time.Now())
	e.mu.Unlock()
	e.addSessionIfEnded(result)
	return result
}

const (
	completionWindow   = 800 * time.Millisecond
	completionGap      = 200 * time.Millisecond
	completionBudget   = 2500 * time.Millisecond
	completionAttempts = 1 + int(completionBudget/completionGap)
)

func completionPolicy() SettlePolicy {
	return SettlePolicy{Enabled: true, MinSamples: 3, MaxSamples: completionAttempts, MinDwell: completionGap, MaxBudget: completionBudget, SparseMaxWait: completionBudget - completionWindow, SparsePollInterval: completionGap, SparseMaxSamples: 1}
}

// One clock, attempt cap and streak span both the tree pass and image refresh.
// A transient read breaks the streak but does not invalidate a prior candidate.
type completionSamples struct {
	guard            settleSparseGuard
	last             time.Time
	attempts, streak int
}

func (c *completionSamples) accept(run *settleRun, frame *sampleFrame, at time.Time) {
	run.stable = false
	if frame == nil {
		c.streak = 0
		return
	}
	if c.streak > 0 && stablePair(run.frame, frame) {
		c.streak++
	} else {
		c.streak = 1
	}
	run.samples++
	run.frame = frame
	run.stable = c.streak >= 3 && at.Sub(run.started) >= completionWindow
}

func (e *Engine) sampleCompletion(ctx context.Context, work *workState, session *sessionState, run *settleRun, reserveImage bool) *protocol.APIError {
	c := run.completion
	limit := completionAttempts
	if reserveImage {
		limit--
	}
	end := run.started.Add(completionBudget)
	budget, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	run.stopReason = protocol.QualityStopBudget
	for c.attempts < limit {
		if gap := time.Until(c.last.Add(completionGap)); gap > 0 && !pauseInterruptible(budget, gap) {
			break
		}
		at := time.Now()
		if !at.Before(end) || budget.Err() != nil {
			break
		}
		c.last = at
		c.attempts++
		frame, err := e.captureSample(budget, work, session, "act", c.guard.enabled)
		if err != nil && err.Code != protocol.CodeHierarchyFailed {
			return err
		}
		if !time.Now().Before(end) || budget.Err() != nil {
			break
		}
		c.accept(run, frame, at)
		if run.stable && !sparseEligible(c.guard, frame) {
			break
		}
	}
	if ctx.Err() != nil || e.workRevoked(work) {
		return protocol.NewError(409, protocol.CodeStopped, "原工作已撤销")
	}
	if run.frame == nil {
		return protocol.NewError(503, protocol.CodeHierarchyFailed, "未能取得节点树")
	}
	if run.stable {
		run.stopReason = protocol.QualityStopStable
	} else if c.attempts >= limit {
		run.stopReason = protocol.QualityStopMaxSamples
	}
	return nil
}
