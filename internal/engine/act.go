package engine

import (
	"context"
	"errors"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	actRevalidateMaxAttempts = 2
	actRevalidateRetryDelay  = 150 * time.Millisecond
)

// isTransientRevalidateError reports whether one revalidation rejection may be
// re-checked once on a second frame.
func isTransientRevalidateError(apiErr *protocol.APIError) bool {
	if apiErr == nil || apiErr.Code != protocol.CodeTargetChanged {
		return false
	}
	reason, _ := apiErr.Details["reason"].(string)
	switch reason {
	case targetChangedReasonTargetMissing, targetChangedReasonLineageChanged,
		targetChangedReasonChildChanged, targetChangedReasonScopeBlocked,
		targetChangedReasonScrollScopeChanged, targetChangedReasonTrajectoryBlocked,
		targetChangedReasonPointChanged:
		return true
	default:
		return false
	}
}

// Act performs one strict action branch against the current ready observation.
// Static rejection happens before claiming; after claiming the old observation
// is never returned to ready, even when no input was dispatched.
func (e *Engine) Act(ctx context.Context, agent, p string, req *protocol.ActRequest) (finalResult *protocol.Result, finalErr *protocol.APIError) {
	if req == nil {
		return nil, protocol.Invalid("act 请求缺失")
	}
	if apiErr := req.Operation.ValidateEffectiveDefaults(); apiErr != nil {
		return nil, apiErr
	}
	// The optional burst plan is validated before any operation registration or
	// observation claim. watch and image=true are mutually exclusive.
	var watchFPS float64
	var watchFrames int
	watchRequested := req.Watch != nil
	var matcher *observation.Query
	if options := req.WaitFor; options != nil {
		if watchRequested {
			return nil, protocol.Invalid("watch 与 wait_for 互斥")
		}
		if err := options.ValidateOptions(); err != nil {
			return nil, err
		}
		var err *protocol.APIError
		matcher, err = observation.CompileQuery(options.Target, options.State)
		if err != nil {
			return nil, err
		}
	}
	if watchRequested {
		if req.Image {
			return nil, protocol.Invalid("watch 与 image=true 互斥")
		}
		var apiErr *protocol.APIError
		watchFPS, apiErr = req.Watch.EffectiveFPS()
		if apiErr != nil {
			return nil, apiErr
		}
		watchFrames, apiErr = req.Watch.EffectiveFrames()
		if apiErr != nil {
			return nil, apiErr
		}
	}
	// Work on a shallow copy so the canonical modifier order never mutates the
	// caller's request. The tier, the control summary and the device call all
	// observe the same canonical copy.
	operation := req.Operation
	operation.Modifiers = protocol.CanonicalizeKeyModifiers(operation.Modifiers)
	op, duplicate, apiErr := e.registerOperationCtx(ctx, p, agent, "act")
	if apiErr != nil {
		return nil, apiErr
	}
	if duplicate != nil {
		return duplicate, nil
	}
	defer func() {
		e.finishActWatchProjection(op, &finalResult)
		e.applyFrozenResult(op, &finalResult)
		e.applyLiveTextProjection(op, &finalResult)
		e.applyTerminalWarnings(op, &finalResult)
		e.logTextFinished(op, finalResult)
	}()
	e.setOperationReference(op, protocol.RecoveryReferenceO)
	// The convergence tier is fixed before the work position is taken, so the
	// post observation of this act can never inherit another action's policy.
	e.setOperationSettleAction(op, settleActionForOperation(&operation), req.WaitFor != nil)
	if watchRequested {
		// The burst plan is a request fact only; sampling needs its own separate
		// admission after the complete action is confirmed.
		e.setOperationActWatch(op, watchFPS, watchFrames)
	}
	// The request shape is known before static planning: a rejection still
	// reports the action, text length and direction without inventing a target.
	e.setControlActivity(op, controlActBaseActivity(&operation))
	if operation.Type == "text" {
		// Record the semantic action before the work position is taken so a
		// static rejection, busy exit or frozen P still knows it was text.
		e.recordActAction(op, "text")
	}

	e.mu.Lock()
	staticErr := e.staticActCheckLocked(agent, req.Reference, &operation, time.Now())
	staticObs := e.observations[req.Reference]
	var local observationState
	if staticErr == nil {
		local = *staticObs
	}
	e.mu.Unlock()
	var point *pointCheck
	var scroll *scrollPlan
	var tap *tapPlan
	var submit *textSubmitPlan
	var gesture *gesturePlan
	planAttempted := false
	submitFailed := false
	if staticErr == nil {
		planAttempted = true
		local.planningStopped = func() bool { return ctx != nil && ctx.Err() != nil }
		switch operation.Type {
		case gestureKindDoubleTap, gestureKindPinch:
			gesture, staticErr = planStaticGesture(&local, &operation)
			if e.log != nil {
				if staticErr != nil {
					fields := []eventlog.Field{
						eventlog.Str("operation_id", op.ID),
						eventlog.Str("action", operation.Type),
						eventlog.Str("code", staticErr.Code),
					}
					if reason, ok := staticErr.Details["reason"].(string); ok && reason != "" {
						fields = append(fields, eventlog.Str("reason", reason))
					}
					e.log.EventCtx(ctx, eventlog.Warn, "gesture.rejected", fields...)
				} else if gesture != nil {
					fields := []eventlog.Field{
						eventlog.Str("operation_id", op.ID),
						eventlog.Str("action", gesture.kind),
					}
					if gesture.direction != "" {
						fields = append(fields, eventlog.Str("direction", gesture.direction))
					}
					if gesture.amount != "" {
						fields = append(fields, eventlog.Str("amount", gesture.amount))
					}
					if gesture.axis != "" {
						fields = append(fields, eventlog.Str("dominant_axis", gesture.axis))
					}
					e.log.EventCtx(ctx, eventlog.Debug, "gesture.plan", fields...)
				}
			}
		default:
			point, scroll, tap, submit, submitFailed, staticErr = staticActContentCheckWithTapDetailed(&local, &operation)
		}
		if local.planningStopped() {
			staticErr = stoppedActRevalidation()
		}
	}
	if staticErr != nil {
		if planAttempted && staticErr.Code != protocol.CodeStopped {
			e.emitStaticFailedHud(staticObs, &local, op.ID, &operation, point, scroll, tap, gesture, submitFailed, staticErr)
		}
		e.logActPoint(op.ID, point, false, 0)
		if tap != nil {
			e.logTapPlan(op.ID, tap.action, tap.strategy, false, tap.took, tap)
		}
		return e.finishWithError(op, "admission", staticErr), nil
	}
	// The safe user-facing activity is fixed before the work position is taken:
	// busy, revoked and post-failure exits still describe the same action.
	e.setControlActivity(op, e.controlActActivity(staticObs, &operation, point, scroll, tap, submit))
	var tapTook time.Duration
	tapProven := false
	if tap != nil {
		tapTook = tap.took
		defer func() {
			e.logTapPlan(op.ID, tap.action, tap.strategy, tapProven, tapTook, tap)
		}()
	}
	if scroll != nil {
		e.logScrollPlan(op.ID, scroll)
		// The action fact must exist before the work position is taken: busy,
		// dispatch-unknown, revoked and post-failure exits must still let
		// status(P) know the original action.
		e.recordScrollAction(op)
	}

	work, busy := e.acquireWork(op, WorkAct)
	if busy != nil {
		return e.finishWithError(op, "admission", busy), nil
	}
	defer e.releaseWork(work)

	e.mu.Lock()
	session := e.session
	obs := e.observations[req.Reference]
	claimErr := e.claimObservationLocked(op, agent, work, obs, session, time.Now())
	if claimErr != nil {
		e.mu.Unlock()
		return e.finishWithError(op, "claim", claimErr), nil
	}
	if operation.Type == "text" {
		op.TextStageAutoSubmit = operation.EffectiveAutoSubmit()
		e.initTextStageLocked(op, session)
	}
	// The composite text branch keeps one session for the whole flow. Snapshot
	// the locked session before unlocking so control sync cannot mutate Display
	// under it; the rest of the engine already works from sessionForWork copies.
	if session != nil {
		sessionSnapshot := *session
		session = &sessionSnapshot
	}
	e.mu.Unlock()

	if e.visualSampler != nil && (operation.Type != "text" || operation.EffectiveAutoSubmit()) {
		work.visual = &actVisual{gesture: operation.Type == "pinch" || operation.Type == "double_tap"}
		defer func() { work.visual = nil }()
	}
	e.setOperationPhase(op, "revalidate")
	e.setWorkPhase(work, "act.revalidate")
	var hudID int64
	if operation.Type != protocol.PreviewHudKindKey {
		hudID = e.emitWorkHud(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
			return buildAimHudEvent(d, op.ID, &operation, point, scroll, tap, gesture)
		})
	}
	revalidationStarted := time.Now()
	originalRef := actOriginalRef(&operation)
	var retryReason string
	var fresh *device.Capture
	var tapFrame *tapFrame
	var frame *scrollFrame
	var gestureFrame *gestureFrame
	var revalidateErr *protocol.APIError
	var autoRecovery *protocol.AutoRecoveryView
	var attempted []string
	attempt := 1
	for ; attempt <= actRevalidateMaxAttempts; attempt++ {
		if !e.actRevalidationAuthorized(work, op, obs) {
			revalidateErr = stoppedActRevalidation()
			break
		}
		if attempt > 1 && work.visual != nil {
			work.visual.pre = nil
		}
		if gesture != nil {
			fresh, gestureFrame, revalidateErr = e.revalidateGestureTarget(work, obs, gesture, attempt)
		} else if scroll != nil {
			fresh, frame, revalidateErr = e.revalidateScrollTarget(work, obs, scroll, attempt)
		} else {
			var proofTook time.Duration
			fresh, tapFrame, proofTook, revalidateErr =
				e.revalidateActTarget(work, obs, &operation, point, tap, attempt)
			tapTook += proofTook
		}
		if revalidateErr == nil {
			break
		}
		// Attempt 1 already holds a complete legal fresh frame. When the only
		// failure is a lost target or lineage and the plan is rebindable, try the
		// pure in-memory rebind before paying the transient 150ms wait and a
		// second device read. A rebind that finds no unique replacement leaves
		// the original transient error in place, so Attempt 2 still runs.
		if attempt == 1 && revalidateErr.Code == protocol.CodeTargetChanged &&
			hasActRevalidationDetails(operation.Type) && fresh != nil {
			reason, _ := revalidateErr.Details["reason"].(string)
			if operation.Type == "scroll" {
				if canRebindScrollTarget(originalRef, reason, scroll) {
					decision, rebindErr := e.rebindScrollTarget(work, op, obs, fresh, scroll, originalRef, reason)
					switch {
					case rebindErr != nil && rebindErr.Code != protocol.CodeTargetChanged:
						revalidateErr = rebindErr
					case rebindErr == nil && decision.Frame != nil:
						frame = decision.Frame
						fresh = decision.Frame.capture
						revalidateErr = nil
						retryReason = reason
						autoRecovery = &protocol.AutoRecoveryView{
							Strategy: protocol.AutoRecoveryScrollRebind, Attempts: 1,
							OriginalRef: originalRef, RecoveredRef: decision.RecoveredRef,
						}
					default:
						if decision.Attempted {
							attempted = appendRecoveryAttempt(attempted, protocol.AutoRecoveryScrollRebind)
						}
					}
					if revalidateErr == nil || revalidateErr.Code != protocol.CodeTargetChanged {
						break
					}
				}
			} else if canRebindActTarget(operation.Type, originalRef, reason, tap) {
				decision, rebindErr := e.rebindActTarget(work, op, obs, fresh, tap,
					operation.Type, tap.targetRef, reason)
				switch {
				case rebindErr != nil && rebindErr.Code != protocol.CodeTargetChanged:
					// A STOP, display or foreground terminal owns the result:
					// never wait, never open Attempt 2.
					revalidateErr = rebindErr
				case decision.ProofChanged:
					// A unique replacement was found by the original rules.
					// Do not let a later frame hide its different tap identity.
					attempted = appendRecoveryAttempt(attempted, decision.Strategy)
					revalidateErr = rebindErr
				case rebindErr == nil && decision.Frame != nil:
					tapFrame, revalidateErr = decision.Frame, nil
					tapFrame.rebound = true
					retryReason = reason
					autoRecovery = &protocol.AutoRecoveryView{
						Strategy: decision.Strategy, Attempts: 1,
						OriginalRef: originalRef, RecoveredRef: decision.RecoveredRef,
					}
				default:
					if decision.Attempted {
						attempted = appendRecoveryAttempt(attempted, decision.Strategy)
					}
				}
				if revalidateErr == nil || revalidateErr.Code != protocol.CodeTargetChanged {
					break
				}
			}
		}
		if attempt == actRevalidateMaxAttempts ||
			!isTransientRevalidateError(revalidateErr) || !e.actRevalidationAuthorized(work, op, obs) {
			break
		}
		retryReason, _ = revalidateErr.Details["reason"].(string)
		attempted = appendRecoveryAttempt(attempted, protocol.AutoRecoveryTransientRetry)
		if !pauseInterruptible(work.Ctx, actRevalidateRetryDelay) {
			break
		}
		// The next attempt owns every result, including a capture failure.
		fresh, tapFrame, frame, gestureFrame = nil, nil, nil, nil
	}

	if !e.actRevalidationAuthorized(work, op, obs) {
		revalidateErr = stoppedActRevalidation()
	} else if attempt == actRevalidateMaxAttempts && hasActRevalidationDetails(operation.Type) {
		if revalidateErr == nil {
			autoRecovery = &protocol.AutoRecoveryView{
				Strategy: protocol.AutoRecoveryTransientRetry, Attempts: attempt,
				OriginalRef: originalRef, RecoveredRef: originalRef,
			}
		} else if revalidateErr.Code == protocol.CodeTargetChanged {
			reason, _ := revalidateErr.Details["reason"].(string)
			if operation.Type == "scroll" {
				if canRebindScrollTarget(originalRef, reason, scroll) {
					decision, rebindErr := e.rebindScrollTarget(work, op, obs, fresh, scroll, originalRef, reason)
					if decision.Attempted {
						attempted = appendRecoveryAttempt(attempted, protocol.AutoRecoveryScrollRebind)
					}
					if rebindErr != nil {
						revalidateErr = rebindErr
					} else if decision.Frame != nil {
						frame = decision.Frame
						fresh = decision.Frame.capture
						revalidateErr = nil
						retryReason = reason
						autoRecovery = &protocol.AutoRecoveryView{
							Strategy: protocol.AutoRecoveryScrollRebind, Attempts: attempt,
							OriginalRef: originalRef, RecoveredRef: decision.RecoveredRef,
						}
					}
				}
			} else if canRebindActTarget(operation.Type, originalRef, reason, tap) {
				decision, rebindErr := e.rebindActTarget(work, op, obs, fresh, tap, operation.Type, tap.targetRef, reason)
				if decision.Attempted {
					attempted = appendRecoveryAttempt(attempted, decision.Strategy)
				}
				if rebindErr != nil {
					revalidateErr = rebindErr
				} else if decision.Frame != nil {
					tapFrame, revalidateErr = decision.Frame, nil
					tapFrame.rebound = true
					retryReason = reason
					autoRecovery = &protocol.AutoRecoveryView{
						Strategy: decision.Strategy, Attempts: attempt,
						OriginalRef: originalRef, RecoveredRef: decision.RecoveredRef,
					}
				}
			}
		}
	}
	// Both recovery attempts may replace the frame after ordinary revalidation.
	// A geometric replacement cannot inherit the observed editor's source.
	if revalidateErr == nil && operation.Type == "text" && tapFrame != nil && tapFrame.rebound {
		if old := plannedTextEditor(tap); old != nil && old.TextSource != "" &&
			(tapFrame.raw == nil || continuedTextSource(obs.Projection.Capture, fresh, old) != tapFrame.raw) {
			revalidateErr = tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	}
	if revalidateErr != nil {
		if e.log != nil && len(attempted) > 0 {
			outcome := "failed"
			if revalidateErr.Code == protocol.CodeTargetChanged {
				outcome = "rejected"
			}
			fields := []eventlog.Field{
				eventlog.Str("strategy", attempted[len(attempted)-1]),
				eventlog.Int("attempt", attempt),
				eventlog.Str("outcome", outcome),
				eventlog.Duration("ms", time.Since(revalidationStarted)),
				eventlog.Str("operation_id", op.ID),
				eventlog.Str("observation_id", obs.ID),
			}
			if reason, ok := revalidateErr.Details["reason"].(string); ok && reason != "" {
				fields = append(fields, eventlog.Str("reason", reason))
			} else if retryReason != "" {
				fields = append(fields, eventlog.Str("reason", retryReason))
			}
			e.log.EventCtx(work.Ctx, eventlog.Warn, "act.auto_recovery", fields...)
		}
		e.finishWorkHud(work, hudID, protocol.PreviewHudStageFailed)
		e.logActPoint(op.ID, point, false, attempt)
		return e.finishActRevalidation(work, op, session, obs, fresh, &operation, tap, point, scroll,
			revalidateErr, originalRef, attempted), nil
	}
	if !e.commitActDispatch(work, op, obs, autoRecovery) {
		e.finishWorkHud(work, hudID, protocol.PreviewHudStageFailed)
		return e.finishWithError(op, "revalidate", stoppedActRevalidation()), nil
	}
	e.setWorkPhase(work, "act.dispatch")
	if autoRecovery != nil {
		e.log.Event(eventlog.Debug, "act.auto_recovery",
			eventlog.Str("strategy", autoRecovery.Strategy), eventlog.Int("attempt", autoRecovery.Attempts),
			eventlog.Str("outcome", "proven"), eventlog.Str("reason", retryReason),
			eventlog.Duration("ms", time.Since(revalidationStarted)),
			eventlog.Str("operation_id", op.ID), eventlog.Str("observation_id", obs.ID))
	}
	tapProven = true
	e.logActPoint(op.ID, point, point != nil && (operation.Type != "swipe" || point.state == pointUnique || point.state == pointSet), attempt)
	var plannedWarnings []protocol.WarningView
	if tap != nil {
		plannedWarnings = mergeWarnings(plannedWarnings, tap.warnings)
	}
	if point != nil {
		plannedWarnings = mergeWarnings(plannedWarnings, point.warnings)
	}
	if scroll != nil {
		plannedWarnings = mergeWarnings(plannedWarnings, scroll.warnings)
	}
	if gesture != nil {
		plannedWarnings = mergeWarnings(plannedWarnings, gesture.warnings)
	}
	e.setDispatchWarnings(work, plannedWarnings)
	var outcome string
	var dispatchErr *protocol.APIError
	var partialCapture *device.Capture
	var focusTapEndedAt time.Time
	switch {
	case gesture != nil:
		e.updateWorkHud(work, hudID, func(d device.Display, ev *protocol.PreviewHudEvent) {
			applyFreshGestureHud(d, ev, gestureFrame)
		})
		outcome, dispatchErr = e.dispatchGesture(work, gestureFrame)
		e.finishWorkHud(work, hudID, previewHudStageForOutcome(outcome))
	case scroll != nil:
		e.updateWorkHud(work, hudID, func(d device.Display, ev *protocol.PreviewHudEvent) {
			applyFreshScrollHud(d, ev, frame)
		})
		outcome, dispatchErr = e.dispatchScroll(work, frame)
		e.finishWorkHud(work, hudID, previewHudStageForOutcome(outcome))
		if outcome == OutcomeExecuted {
			work.GestureSettle = newScrollGestureSettleClue(frame)
		}
	case operation.Type == "text":
		// The composite text branch owns its own submission plan and may hand
		// back the last legal post-write frame for partial delivery.
		outcome, partialCapture, focusTapEndedAt, dispatchErr = e.dispatchText(work, op, session, obs,
			&operation, fresh, tapFrame, submit, hudID)
	default:
		if operation.Type == protocol.PreviewHudKindKey {
			hudID = e.emitWorkHud(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
				return buildKeyHudEvent(d, op.ID, operation.Key, operation.Modifiers, protocol.PreviewHudStageActive)
			})
		} else {
			e.updateWorkHud(work, hudID, func(d device.Display, ev *protocol.PreviewHudEvent) {
				applyFreshActHud(d, ev, &operation, tapFrame)
			})
		}
		outcome, dispatchErr = e.dispatchAct(work, &operation, tapFrame)
		e.finishWorkHud(work, hudID, previewHudStageForOutcome(outcome))
		if outcome == OutcomeExecuted && operation.Type == "swipe" {
			work.GestureSettle = e.newSwipeGestureSettleClue(work, fresh,
				&operation, point)
		}
	}
	if operation.Type == "text" && !focusTapEndedAt.IsZero() && isFocusUnconfirmedError(dispatchErr) {
		return e.finishTextFocusUnconfirmed(work, op, session, focusTapEndedAt, dispatchErr, req.Image), nil
	}
	if outcome == OutcomeUncertain {
		e.markDispatchUnknown(work)
		result := e.newResult(op)
		result.Outcome = OutcomeUncertain
		result.Error = dispatchErr.Public()
		if scroll != nil {
			// A dispatched scroll whose receipt is unconfirmed has no effect
			// fact: unknown is the honest projection, never not_observed.
			result.Effect = &protocol.Effect{State: protocol.EffectUnknown}
		}
		result.Recovery = e.finishOperation(op, OutcomeUncertain, "dispatch", dispatchErr)
		e.addSessionIfEnded(result)
		return result, nil
	}
	if outcome == OutcomePartial {
		// A confirmed write whose submission certainly never left the engine is
		// neither executed nor uncertain: it is the honest partial fact, with no
		// unknown physical side effect. The delivery path clears the unknown
		// dispatch marker itself before publishing.
		return e.finishPartialText(work, op, session, partialCapture, dispatchErr, req.Image), nil
	}
	if outcome == OutcomeNotExecuted {
		dispatchErr.Outcome = OutcomeNotExecuted
		return e.finishWithError(op, "dispatch", dispatchErr), nil
	}

	e.clearDispatchUnknown(work)
	e.noteKnownOutcome(op, OutcomeExecuted)
	if req.WaitFor == nil || work.SettleAnchor.IsZero() {
		work.SettleAnchor = time.Now()
	}
	e.setOperationPhase(op, "post_observation")
	var burst *actWatchBurst
	if req.WaitFor != nil {
		session = e.enterActWait(work, op, session, req.WaitFor)
	} else {
		session = e.sessionForWork(work)
	}
	if session == nil {
		result := e.newResult(op)
		result.Outcome = OutcomeExecuted
		addScrollUnknownEffect(result, scroll)
		e.addSessionIfEnded(result)
		return e.commitActWatchTerminal(work, op, result, "executed_revoked", burst), nil
	}
	// The optional burst starts on this work position and this action's display
	// snapshot, immediately after the confirmed action and before the original
	// post observation.
	if watchRequested {
		burst = e.runActWatchBurst(work, op, session, watchFPS, watchFrames)
	}
	var public *protocol.Observation
	var postObs *observationState
	var wait *protocol.WaitResult
	var postErr *protocol.APIError
	if req.WaitFor != nil {
		public, postObs, wait, postErr = e.captureActWait(work, session, obs, req, matcher)
	} else {
		public, postObs, postErr = e.captureAndPublish(work.Ctx, work, session, false, req.Image, "act", obs)
	}
	// The settle clue is local to this post observation and must not outlive it.
	work.GestureSettle = nil
	if burst != nil && burst.loopRan {
		elapsed := max(0, time.Since(burst.loopEndedAt).Milliseconds())
		burst.captureToObservationMS = &elapsed
	}
	if postErr != nil && postErr.Code == protocol.CodeStopped {
		// A revoked session has no post observation to publish; the action
		// itself stays executed. This is the same fact as the pre-capture
		// revocation check above, only observed one step later.
		result := e.newResult(op)
		result.Outcome = OutcomeExecuted
		addScrollUnknownEffect(result, scroll)
		e.addSessionIfEnded(result)
		return e.commitActWatchTerminal(work, op, result, "executed_revoked", burst), nil
	}
	result := e.newResult(op)
	result.Outcome = OutcomeExecuted
	result.Wait = wait
	if postErr != nil {
		// The action outcome stays executed; the post observation only reports
		// the failed tree, or read-only image material of that failed tree.
		if public != nil {
			result.Observation = public
		} else {
			result.Observation = &protocol.Observation{
				Status: "failed", Missing: []string{"tree"}, Error: postErr.Public(),
			}
		}
		addScrollUnknownEffect(result, scroll)
		return e.commitActWatchTerminal(work, op, result, "post_observation_failed", burst), nil
	}
	result.Outcome = OutcomeExecuted
	result.Observation = public
	if scroll != nil {
		state := e.inferScrollEffect(work, frame, postObs, public, scroll.direction)
		if e.commitScrollEffect(work, op, state) {
			result.Effect = &protocol.Effect{State: state}
		} else {
			// The effect was computed outside the state lock but its commit
			// gate no longer holds (revoked/frozen): the first result must not
			// claim a fact the retained P cannot project.
			result.Effect = &protocol.Effect{State: protocol.EffectUnknown}
		}
	}
	return e.commitActWatchTerminal(work, op, result, "finished", burst), nil
}

// addScrollUnknownEffect projects the bounded unknown effect of a scroll
// attempt that ended before any effect could be computed.
func addScrollUnknownEffect(result *protocol.Result, plan *scrollPlan) {
	if result != nil && plan != nil {
		result.Effect = &protocol.Effect{State: protocol.EffectUnknown}
	}
}

func (e *Engine) addSessionIfEnded(result *protocol.Result) {
	e.mu.Lock()
	defer e.mu.Unlock()
	op := e.operations[result.OperationID]
	if op == nil {
		return
	}
	if session := e.sessionByOriginLocked(op.SessionOrigin); session != nil {
		result.IncludeSession = true
		result.Session = e.sessionViewLocked(session)
	}
}

// staticActCheckLocked validates the operation against the immutable observation
// content. It performs no claim and no device I/O.
func (e *Engine) staticActCheckLocked(agent, observationID string, operation *protocol.Operation, now time.Time) *protocol.APIError {
	if operation != nil &&
		(operation.Type == gestureKindDoubleTap || operation.Type == gestureKindPinch) &&
		e.app.InputGeneration == "" {
		// The App must report its local input generation before any coordinate
		// gesture can be admitted. A missing value makes the device evidence
		// unavailable without touching the observation.
		return protocol.NewError(503, protocol.CodeDeviceUnavailable,
			"手势输入代次不可用，本次未派发")
	}
	session := e.session
	if session == nil || session.State != SessionActive {
		return protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	}
	if !e.liveSessionBeforeDeadlineLocked(session, now) {
		return protocol.NewError(409, protocol.CodeSessionExpired, "原会话已过期")
	}
	obs := e.observations[observationID]
	if obs == nil || obs.Agent != agent || obs.SessionEpoch != session.Epoch {
		return protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
	}
	if e.current != obs {
		return protocol.NewError(409, protocol.CodeObservationRetired, "观察已被替换")
	}
	switch obs.Status {
	case ObservationReady:
	case ObservationClaimed:
		return protocol.NewError(409, protocol.CodeObservationClaimed, "观察已被消费")
	case ObservationExpired:
		return protocol.NewError(409, protocol.CodeObservationExpired, "观察已过期")
	default:
		return protocol.NewError(409, protocol.CodeObservationRetired, "观察已退役")
	}
	if now.After(obs.ActionableUntil) {
		obs.Status = ObservationExpired
		return protocol.NewError(409, protocol.CodeObservationExpired, "观察已过期")
	}
	return nil
}

// The projection is immutable; all node traversal happens outside e.mu.
func staticActContentCheck(obs *observationState, operation *protocol.Operation) (*pointCheck, *scrollPlan, *protocol.APIError) {
	screen := obs.Screen
	switch operation.Type {
	case "tap", "long_press", "text":
		if operation.Target == nil {
			return nil, nil, protocol.Invalid("操作缺少 target")
		}
		if operation.Target.UseRef {
			if obs == nil || obs.Projection == nil || obs.Projection.Tree == nil ||
				obs.Projection.Tree.Root == nil {
				return nil, nil, tapHierarchyError()
			}
			node, ok := findPublicNodeBounded(obs.Projection.Tree.Root, operation.Target.Ref)
			if !ok {
				return nil, nil, tapHierarchyError()
			}
			if node == nil {
				return nil, nil, protocol.NewError(409, protocol.CodeNodeNotFound, "目标节点不存在")
			}
			if node.Role == protocol.RoleRoot {
				return nil, nil, newStaticActInvalidTargetError("root", node.Ref, "根节点不能作为操作目标")
			}
			if node.Context {
				return nil, nil, newStaticActInvalidTargetError("context", node.Ref, "上下文节点不能作为操作目标")
			}
			if node.Bounds == nil || node.Bounds.Width() <= 0 || node.Bounds.Height() <= 0 {
				return nil, nil, newStaticActInvalidTargetError("no_geometry", node.Ref, "目标节点没有可用几何")
			}
			if node.Enabled != nil && !*node.Enabled {
				return nil, nil, protocol.NewError(409, protocol.CodeNodeDisabled, "目标节点已禁用")
			}
			switch operation.Type {
			case "tap":
				if !hasAction(node, protocol.ActionTap) {
					return nil, nil, protocol.NewError(422, protocol.CodeNodeUnsupported, "目标节点不支持点击")
				}
			case "long_press":
				if !hasAction(node, protocol.ActionLongPress) {
					return nil, nil, protocol.NewError(422, protocol.CodeNodeUnsupported, "目标节点不支持长按")
				}
			case "text":
				if node.Role != protocol.RoleInput || !hasAction(node, protocol.ActionText) {
					return nil, nil, staticTextError(textReasonTargetNotEditable)
				}
				if node.Protected == nil || *node.Protected {
					return nil, nil, staticTextError(textReasonTargetProtected)
				}
			}
			return nil, nil, nil
		}
		if !inScreen(operation.Target.X, operation.Target.Y, screen) {
			return nil, nil, protocol.NewError(422, protocol.CodeInvalidCoordinates, "坐标超出目标屏幕")
		}
		check, apiErr := resolveObservedPoint(obs, operation)
		return check, nil, apiErr
	case "swipe":
		if operation.From == nil || operation.To == nil {
			return nil, nil, protocol.Invalid("swipe 缺少起终点")
		}
		if operation.Target != nil || operation.Container != nil || operation.Key != "" ||
			operation.Text != "" || operation.Direction != "" || operation.Amount != "" {
			return nil, nil, protocol.Invalid("swipe 不接受 target/container/key/text/direction/amount")
		}
		if !inScreen(operation.From.X, operation.From.Y, screen) ||
			!inScreen(operation.To.X, operation.To.Y, screen) {
			return nil, nil, protocol.NewError(422, protocol.CodeInvalidCoordinates, "坐标超出目标屏幕")
		}
		check, apiErr := resolveObservedPoint(obs, operation)
		return check, nil, apiErr
	case "scroll":
		plan, apiErr := resolveScrollPlan(obs, operation)
		return nil, plan, apiErr
	case "key":
		if screen.Rotation < 0 {
			return nil, nil, protocol.Invalid("屏幕信息无效")
		}
		if screen.ID != 0 && (operation.Key == "HOME" || operation.Key == "APP_SWITCH") {
			return nil, nil, protocol.NewError(422, protocol.CodeInvalidKey,
				"HOME/APP_SWITCH 需要共享主屏")
		}
		if screen.ID != 0 && protocol.HasKeyModifier(operation.Modifiers, protocol.KeyModifierMeta) {
			return nil, nil, protocol.NewError(422, protocol.CodeInvalidKey,
				"META 修饰键需要共享主屏")
		}
	}
	return nil, nil, nil
}

func newStaticActInvalidTargetError(reason, ref, message string) *protocol.APIError {
	apiErr := protocol.NewError(422, protocol.CodeInvalidTarget, message)
	apiErr.WithDetail("reason", reason)
	apiErr.WithDetail("scope", "target")
	if ref != "" {
		apiErr.WithDetail("scope_ref", ref)
	}
	return apiErr
}

// staticActContentCheckWithTap routes tap, long_press and text ref targets to
// their bounded planners while keeping coordinate, swipe, scroll and key
// validation on staticActContentCheck. A text operation whose effective
// submit_ref names a public node additionally plans that submit tap here, so a
// missing or unsuitable submit target still rejects before the observation is
// claimed and no device I/O happens.
func staticActContentCheckWithTap(obs *observationState, operation *protocol.Operation) (
	*pointCheck, *scrollPlan, *tapPlan, *textSubmitPlan, *protocol.APIError) {
	point, scroll, tap, submit, _, apiErr := staticActContentCheckWithTapDetailed(obs, operation)
	return point, scroll, tap, submit, apiErr
}

func staticActContentCheckWithTapDetailed(obs *observationState, operation *protocol.Operation) (
	*pointCheck, *scrollPlan, *tapPlan, *textSubmitPlan, bool, *protocol.APIError) {
	if operation != nil && operation.Target != nil && operation.Target.UseRef {
		switch operation.Type {
		case "tap", "long_press":
			point, scroll, tap, apiErr := staticTapRefCheck(obs, operation)
			return point, scroll, tap, nil, false, apiErr
		case "text":
			point, scroll, tap, apiErr := staticTextRefCheck(obs, operation)
			if apiErr != nil {
				return point, scroll, tap, nil, false, apiErr
			}
			submit, apiErr := planTextSubmitRef(obs, operation)
			return point, scroll, tap, submit, apiErr != nil, apiErr
		}
	}
	point, scroll, apiErr := staticActContentCheck(obs, operation)
	if apiErr != nil {
		return point, scroll, nil, nil, false, apiErr
	}
	var submit *textSubmitPlan
	submitFailed := false
	if operation != nil && operation.Type == "text" {
		submit, apiErr = planTextSubmitRef(obs, operation)
		submitFailed = apiErr != nil
	}
	return point, scroll, nil, submit, submitFailed, apiErr
}

// claimObservationLocked performs the one-way ready->claimed transition and
// processes the reading acknowledgement of a full candidate.
func (e *Engine) claimObservationLocked(op *operationState, agent string, work *workState, obs *observationState,
	session *sessionState, now time.Time) *protocol.APIError {
	if session == nil || session.State != SessionActive || e.session != session {
		return protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	}
	if !e.workAuthorizedLocked(work, now) {
		return protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	}
	if obs == nil || obs.Agent != agent || obs.SessionEpoch != session.Epoch {
		return protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
	}
	if e.current != obs || obs.Status != ObservationReady {
		return protocol.NewError(409, protocol.CodeObservationRetired, "观察已被替换")
	}
	if now.After(obs.ActionableUntil) {
		obs.Status = ObservationExpired
		return protocol.NewError(409, protocol.CodeObservationExpired, "观察已过期")
	}
	obs.Status = ObservationClaimed
	obs.ClaimedBy = work.OperationID
	work.ClaimedO = obs.ID
	if op != nil {
		op.Claimed = true
	}
	if obs.Full && work.Kind == WorkAct {
		e.confirmBaselineLocked(obs)
	}
	// The one-way claim is the successful admission point of act and of every
	// mutating app kind; it fills the ordinary activity window exactly once.
	e.extendSessionLocked(now, e.cfg.ActivityLeaseDuration)
	return nil
}

// captureForActRevalidation is the common ProbeDisplay/Capture prefix. A STOP
// that lands while a device call is in flight wins over the device error, and
// a frame obtained after revocation is never handed back for delivery. Every
// geometry-dependent action shares this exit: a fresh frame whose display
// geometry no longer matches the referenced observation, or whose own display
// readings conflict, is rejected before dispatch as a stale screen.
func (e *Engine) captureForActRevalidation(work *workState, obs *observationState) (
	*device.Capture, *sessionState, *protocol.APIError) {
	if work == nil || work.Ctx == nil || e.workRevoked(work) ||
		work.Ctx.Err() != nil {
		return nil, nil, stoppedActRevalidation()
	}
	session := e.sessionForWork(work)
	if session == nil {
		return nil, nil, protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	}
	probeCtx, cancel := context.WithTimeout(work.Ctx, 5*time.Second)
	state, err := e.dev.ProbeDisplay(probeCtx, displayTarget(session.Display))
	cancel()
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return nil, nil, stoppedActRevalidation()
	}
	if err != nil || !state.Exists {
		return nil, nil, protocol.NewError(503, protocol.CodeDisplayUnavailable,
			"目标屏幕不可用")
	}
	if !e.sampleBeforeProof(work, session.Display, state.SFID) {
		return nil, nil, stoppedActRevalidation()
	}
	capture, err := e.dev.Capture(work.Ctx, session.Display)
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return nil, nil, stoppedActRevalidation()
	}
	if err != nil {
		return nil, nil, protocol.NewError(503, protocol.CodeHierarchyFailed,
			"实时目标重验失败")
	}
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return nil, nil, stoppedActRevalidation()
	}
	if apiErr := actRevalidationGeometryGuard(&capture, obs); apiErr != nil {
		return nil, nil, apiErr
	}
	return &capture, session, nil
}

// actRevalidationGeometryGuard is a variable only so the reverse-control test
// can prove every geometry-dependent act depends on this shared exit gate.
// Production never assigns it.
var actRevalidationGeometryGuard = func(capture *device.Capture, obs *observationState) *protocol.APIError {
	if capture != nil && obs != nil && (capture.DisplayEvidence.Conflict ||
		!sameScreenGeometry(capture.Display, obs.Screen)) {
		return actStaleScreen()
	}
	return nil
}

// actStaleScreen is the standard undelivered stale_screen rejection of a
// geometry-dependent act whose pre-dispatch frame moved to another screen
// geometry. The caller keeps the standard not_executed outcome and observe
// recovery of every capture failure.
func actStaleScreen() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeStaleScreen, "目标屏幕身份或几何已变化，本次未派发；请先 observe 刷新页面并重新定位")
}

func stoppedActRevalidation() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeStopped, "会话已撤销")
}

// revalidateKeyTarget is the light pre-dispatch proof of a key action. The
// normal path reads only the live display identity and the foreground package
// (no node tree at all). A changed foreground earns one best-effort frame as
// delivery evidence; an unreadable foreground never pays for a tree it cannot
// deliver. The control App may not become the virtual-display foreground.
func (e *Engine) revalidateKeyTarget(work *workState, obs *observationState) (
	*device.Capture, *tapFrame, time.Duration, *protocol.APIError) {
	if work == nil || work.Ctx == nil || e.workRevoked(work) || work.Ctx.Err() != nil {
		return nil, nil, 0, stoppedActRevalidation()
	}
	session := e.sessionForWork(work)
	if session == nil {
		return nil, nil, 0, protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	}
	probeCtx, cancel := context.WithTimeout(work.Ctx, 5*time.Second)
	state, err := e.dev.ProbeDisplay(probeCtx, displayTarget(session.Display))
	cancel()
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return nil, nil, 0, stoppedActRevalidation()
	}
	if err != nil || !state.Exists {
		return nil, nil, 0, protocol.NewError(503, protocol.CodeDisplayUnavailable,
			"目标屏幕不可用")
	}
	if !e.sampleBeforeProof(work, session.Display, state.SFID) {
		return nil, nil, 0, stoppedActRevalidation()
	}
	foreground, foregroundErr := e.dev.Foreground(work.Ctx, session.Display.ID)
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return nil, nil, 0, stoppedActRevalidation()
	}
	if foregroundErr != nil {
		foreground = device.Foreground{
			State: device.ForegroundUnknown, Reason: "foreground_unreadable",
		}
	}
	if session.Display.ID != 0 && foreground.State == device.ForegroundPresent &&
		foreground.Package == e.cfg.ControlPackage {
		return nil, nil, 0, protocol.NewError(409, "control_ui_on_virtual_display",
			"控制界面出现在目标虚拟屏上")
	}
	revalidateErr := foregroundMatches(obs.Foreground, foreground)
	if revalidateErr == nil {
		return nil, nil, 0, nil
	}
	// Only a deliverable rejection code is worth one evidence frame. A STOP
	// that lands before the read, or an unreadable foreground, must not pay for
	// a tree that cannot be handed back.
	if !deliverableRejection(revalidateErr.Code) || e.workRevoked(work) ||
		work.Ctx.Err() != nil {
		return nil, nil, 0, revalidateErr
	}
	freshCap, capErr := e.dev.Capture(work.Ctx, session.Display)
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return nil, nil, 0, stoppedActRevalidation()
	}
	if capErr != nil {
		return nil, nil, 0, revalidateErr
	}
	return &freshCap, nil, 0, revalidateErr
}

// probeActNode checks STOP before the matcher, at every Tier boundary inside
// it, and once more before its unique result may reach a caller.
func (e *Engine) probeActNode(ctx context.Context, revoked func() bool,
	original, fresh *device.Capture, want *device.RawNode) (actMatch, actProbeState) {
	return e.probeActNodeWith(ctx, revoked, original, fresh, want,
		defaultActMatchOptions())
}

// probeActNodeWith probes one ref binding under an explicit match policy. STOP
// is checked before the matcher, at every Tier boundary inside it, and once more
// before the result reaches the caller.
func (e *Engine) probeActNodeWith(ctx context.Context, revoked func() bool,
	original, fresh *device.Capture, want *device.RawNode,
	opts actMatchOptions) (actMatch, actProbeState) {
	if ctx == nil || ctx.Err() != nil || (revoked != nil && revoked()) {
		return actMatch{}, actProbeCancelled
	}
	match, state := matchActTargetWithOptions(ctx, revoked, original, fresh, want, opts)
	if ctx.Err() != nil || (revoked != nil && revoked()) {
		return actMatch{}, actProbeCancelled
	}
	return match, state
}

// tapFrameOptions is the optional policy of one tap-frame revalidation. The zero
// value is the ordinary tap/long_press contract: Tier 1-5 with no enabled
// transition, no soft-keyboard shift and no write-submit classification.
type tapFrameOptions struct {
	// match selects the target policy of every binding probe. Its
	// allowEnabledTransition field is applied to the execution binding only.
	match actMatchOptions
	// submit enables the write-submit classifications: an execution target that
	// is still explicitly disabled is reported as submit_disabled instead of a
	// generic capability change. It never relaxes the enabled gate.
	submit bool
	// requireExecutionEnabled demands an explicitly enabled execution target on
	// the fresh frame because the write-time plan observed it disabled.
	requireExecutionEnabled bool
	// keyboardShift enables the bounded soft-keyboard vertical-shift fallback for
	// the plan's binding nodes.
	keyboardShift bool
}

// submitTapFrameOptions is the complete write-submit revalidation policy. The
// write-submit path keeps exactly the Tier 1-4 surface and the exact readable
// multiset evidence it had before the tap-like numeric-skeleton policy: Tier 5
// translation recovery stays disabled and its own single 150ms re-capture keeps
// the soft-keyboard horizontal-band fallback with exact subtree evidence.
func submitTapFrameOptions(initiallyDisabled bool) tapFrameOptions {
	options := tapFrameOptions{
		match:         defaultActMatchOptions().withExactTapLikeEvidence().withoutTranslation(),
		submit:        true,
		keyboardShift: true,
	}
	if initiallyDisabled {
		options.match = options.match.withEnabledTransition()
		options.requireExecutionEnabled = true
	}
	return options
}

// probeTapFrameNode probes one binding node of a tap-frame plan under the frame
// policy. Only the execution binding may accept the disabled -> enabled
// transition; every other binding keeps the ordinary structure comparison. The
// soft-keyboard fallback applies to each binding because the whole page moves.
func (e *Engine) probeTapFrameNode(ctx context.Context, revoked func() bool,
	original, fresh *device.Capture, want *device.RawNode,
	execution bool, opts tapFrameOptions) (actMatch, actProbeState) {
	matchOpts := opts.match
	if !execution {
		matchOpts.allowEnabledTransition = false
	}
	if ctx == nil || ctx.Err() != nil || (revoked != nil && revoked()) {
		return actMatch{}, actProbeCancelled
	}
	match, state := matchActTargetWithOptions(ctx, revoked, original, fresh, want, matchOpts)
	if state == actProbeNone && opts.keyboardShift {
		shifted, shiftedState := matchKeyboardShiftedSubmitNode(ctx, revoked,
			original, fresh, want, matchOpts.allowEnabledTransition, matchOpts.limits)
		switch shiftedState {
		case actProbeNone:
		case actProbeUnique:
			match, state = shifted, shiftedState
		default:
			return shifted, shiftedState
		}
	}
	if ctx.Err() != nil || (revoked != nil && revoked()) {
		return actMatch{}, actProbeCancelled
	}
	return match, state
}

// framePublicTargetError checks the fresh public action capability. Text input
// also requires an editable role and explicit proof the node is unprotected.
// A write-submit plan reports an explicitly disabled execution target as
// submit_disabled.
func framePublicTargetError(node *protocol.Node, action protocol.Action,
	execution bool, opts tapFrameOptions) *protocol.APIError {
	if action == protocol.ActionText && !opts.submit {
		if isValidTextPublicTarget(node) {
			return nil
		}
	} else if validTapPublicTarget(node, action) {
		return nil
	}
	if execution && opts.submit && explicitlyDisabledPublic(node) {
		return submitFrameDisabledError()
	}
	return tapTargetChangedReason(targetChangedReasonCapabilityChanged)
}

// explicitlyDisabledPublic reports an explicitly disabled public target. A
// missing flag is never treated as disabled here.
func explicitlyDisabledPublic(node *protocol.Node) bool {
	return node != nil && node.Enabled != nil && !*node.Enabled
}

// revalidateActTarget re-reads the live display and maps a requested target to
// the fresh frame. Coordinate targets keep the original point proof. Ref tap,
// long_press and text targets go through the Tier 1-5 matcher and receive an
// immutable frame carrying the actual point and carrier used by dispatch. A
// content rejection returns the fresh capture already read so the caller may
// deliver it as evidence, unless STOP has since revoked the work.
func (e *Engine) revalidateActTarget(work *workState, obs *observationState,
	operation *protocol.Operation, point *pointCheck, tap *tapPlan,
	attempt int) (
	*device.Capture, *tapFrame, time.Duration, *protocol.APIError) {
	// A key operation carries no ref target and dispatches nothing from the
	// fresh tree. Its pre-dispatch proof therefore needs only the live display
	// and the foreground package; the post observation still reads a full tree.
	if operation != nil && operation.Type == "key" {
		return e.revalidateKeyTarget(work, obs)
	}
	capture, _, apiErr := e.captureForActRevalidation(work, obs)
	if apiErr != nil {
		return nil, nil, 0, apiErr
	}
	if apiErr := foregroundMatches(obs.Foreground, capture.Foreground); apiErr != nil {
		return capture, nil, 0, apiErr
	}
	if apiErr := prepareCaptureTap(work.Ctx, capture); apiErr != nil {
		return nil, nil, 0, apiErr
	}
	if point != nil && (operation.Type != "swipe" || point.state == pointUnique || point.state == pointSet ||
		(point.state == pointNone && point.empty)) {
		revokedPoint := func() bool { return e.workRevoked(work) }
		if apiErr := e.provePointTarget(work.Ctx, revokedPoint, work.Projector,
			capture, obs, point, operation); apiErr != nil {
			return capture, nil, 0, apiErr
		}
		if operation.Type == "text" && point.freshEditor > 0 {
			return capture, &tapFrame{capture: capture, raw: &capture.Nodes[point.freshEditor-1],
				x: point.x, y: point.y}, 0, nil
		}
	}
	if operation.Target == nil || !operation.Target.UseRef {
		return capture, nil, 0, nil
	}
	if tap == nil {
		return capture, nil, 0, tapHierarchyError()
	}
	started := time.Now()
	revoked := func() bool { return e.workRevoked(work) }
	options := tapFrameOptions{}
	var sourceEditor *device.RawNode
	if operation.Type == "text" {
		// Fail before transient retry or geometric rebind can hide source loss.
		if old := plannedTextEditor(tap); old != nil && old.TextSource != "" {
			sourceEditor = continuedTextSource(obs.Projection.Capture, capture, old)
			if sourceEditor == nil {
				return capture, nil, time.Since(started), tapTargetChangedReason(targetChangedReasonCapabilityChanged)
			}
		}
		// The pre-claim target of a text action is always the write target, not
		// the submit binding. Its own value and focus-dependent tap
		// capabilities may legitimately change between the observed and the
		// fresh frame.
		options.match = actMatchOptionsForOperation(operation.Type)
	}
	frame, apiErr := e.revalidateTapTargetFrameWith(
		work.Ctx, revoked, work.Projector, obs, capture, tap, options)
	took := time.Since(started)
	if apiErr != nil {
		if apiErr.Code == protocol.CodeTargetChanged {
			reason, _ := apiErr.Details["reason"].(string)
			e.actTargetLogWithReason(work.OperationID, "rejected", 0, attempt, reason)
		}
		return capture, nil, took, apiErr
	}
	if operation.Type == "text" {
		if frame == nil || !freshTextTargetSafe(frame.raw) || (sourceEditor != nil && frame.raw != sourceEditor) {
			return capture, nil, took, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	}
	if frame != nil {
		e.actTargetLog(work.OperationID, actTargetProbeOutcome(actProbeUnique),
			frame.tier, attempt)
	}
	if e.workRevoked(work) || work.Ctx.Err() != nil {
		return capture, nil, took, stoppedActRevalidation()
	}
	return capture, frame, took, nil
}

func freshTextTargetSafe(raw *device.RawNode) bool {
	return raw != nil && raw.Visible && raw.Editable &&
		raw.HasEnabled && raw.Enabled &&
		raw.HasPassword && !raw.Password
}

const targetChangedMessage = "目标元素已变化，本次未派发"

func tapTargetChangedReason(reason string) *protocol.APIError {
	return targetChangedError(reason, targetChangedMessage)
}

// sameNonCapabilityStructure reports whether two nodes have the same
// non-capability identity and, when they do, whether they differ only in a
// capability field. The text target policy relaxes the editable node's own Text
// value and its focus-dependent Clickable/LongClickable flags; everything else
// keeps the strict comparison.
func sameNonCapabilityStructure(leftNode, rightNode *device.RawNode,
	options actMatchOptions) (sameIdentity, capabilityChanged bool) {
	if leftNode == nil || rightNode == nil {
		return false, false
	}
	if leftNode.DisplayID != rightNode.DisplayID ||
		leftNode.Package != rightNode.Package ||
		leftNode.ClassName != rightNode.ClassName {
		return false, false
	}
	left := structureKeyOf(leftNode)
	right := structureKeyOf(rightNode)
	if !(options.ignoreEditableText && left.Editable && right.Editable) {
		if compareOptional(left.Text, right.Text) == triMismatch {
			return false, false
		}
	}
	if compareOptional(left.Description, right.Description) == triMismatch ||
		compareOptional(left.Resource, right.Resource) == triMismatch {
		return false, false
	}
	if compareTri(left.Checked, right.Checked) == triMismatch ||
		compareTri(left.Checkable, right.Checkable) == triMismatch {
		return false, false
	}
	if left.Editable != right.Editable {
		return true, true
	}
	relaxedCaps := options.ignoreTextTapCapabilities && left.Editable && right.Editable
	for _, pair := range []struct {
		left, right tri
		capability  bool
	}{
		{left.Clickable, right.Clickable, true},
		{left.LongClickable, right.LongClickable, true},
		{left.Scrollable, right.Scrollable, false},
		{left.Enabled, right.Enabled, false},
		{left.Password, right.Password, false},
	} {
		if relaxedCaps && pair.capability {
			continue
		}
		if compareTri(pair.left, pair.right) == triMismatch {
			return true, true
		}
	}
	return true, false
}

func equalLineageEntries(left, right []lineageEntry) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].root != right[index].root || left[index].key != right[index].key {
			return false
		}
	}
	return true
}

func sameRawLineageKeys(original *device.Capture, oldIndex int,
	fresh *device.Capture, newIndex int, budget *matchBudget) bool {
	if original == nil || fresh == nil || budget == nil ||
		oldIndex < 0 || oldIndex >= len(original.Nodes) ||
		newIndex < 0 || newIndex >= len(fresh.Nodes) {
		return false
	}
	oldL1, ok := lineageL1(original, oldIndex, budget)
	if !ok {
		return false
	}
	newL1, ok := lineageL1(fresh, newIndex, budget)
	if !ok {
		return false
	}
	if equalLineageEntries(oldL1, newL1) {
		return true
	}
	oldL2, ok := lineageL2(original, oldIndex, budget)
	if !ok {
		return false
	}
	newL2, ok := lineageL2(fresh, newIndex, budget)
	if !ok {
		return false
	}
	return equalLineageEntries(oldL2, newL2)
}

func hasCapabilityOnlyFreshNode(ctx context.Context, original, fresh *device.Capture,
	want *device.RawNode, options actMatchOptions) (bool, bool) {
	if original == nil || fresh == nil || want == nil {
		return false, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	wantIndex := indexOf(original, want)
	if wantIndex < 0 {
		return false, false
	}
	screen := screenRectFromDisplay(fresh.Display)
	limits := defaultActMatchLimits()
	budget := &matchBudget{
		ctx:            ctx,
		candidateLimit: len(fresh.Nodes) + len(original.Nodes),
		lineageLimit:   limits.lineageLimit,
		lineageDepth:   limits.lineageDepth,
	}
	matchedCount := 0
	for freshIndex := range fresh.Nodes {
		if !budget.consumeCandidate() {
			return false, budget.stop == matchCancelled
		}
		candidate := &fresh.Nodes[freshIndex]
		sameIdentity, capChanged := sameNonCapabilityStructure(want, candidate, options)
		if !sameIdentity || !capChanged {
			continue
		}
		if want.Bounds != candidate.Bounds &&
			!geometryCompatible(want.Bounds, candidate.Bounds, screen, actTier2MinOverlap) {
			continue
		}
		if !sameRawLineageKeys(original, wantIndex, fresh, freshIndex, budget) {
			if budget.stop != matchProceed {
				return false, budget.stop == matchCancelled
			}
			continue
		}
		matchedCount++
		if matchedCount > 1 {
			return false, false
		}
	}
	return matchedCount == 1, false
}

func probeTapTargetChangedError(ctx context.Context, obs *observationState,
	fresh *device.Capture, want *device.RawNode, state actProbeState, match actMatch,
	options actMatchOptions) *protocol.APIError {
	var original *device.Capture
	if obs != nil && obs.Projection != nil {
		original = obs.Projection.Capture
	}
	if state == actProbeNone && !match.lineageMismatch {
		capChanged, cancelled := hasCapabilityOnlyFreshNode(ctx, original, fresh, want, options)
		if cancelled {
			return stoppedActRevalidation()
		}
		if capChanged {
			return tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	}
	apiErr := probeTargetChangedError(state, match, targetChangedMessage)
	attachChangedRef(ctx, apiErr, obs, fresh, want, options)
	return apiErr
}

// revalidateBubbleTapFrame re-proves both identities of a C->A target lift on
// the fresh frame. The child stays the authorization selector: if it is lost,
// even a uniquely matched ancestor cannot silently inherit the action. A
// Tier 4 or higher ancestor match requires a whole-tree occlusion proof.
func (e *Engine) revalidateBubbleTapFrame(ctx context.Context,
	revoked func() bool, workProjector Projector, obs *observationState,
	fresh *device.Capture, plan *tapPlan,
	opts tapFrameOptions) (*tapFrame, *protocol.APIError) {
	stop := func() bool {
		return ctx == nil || ctx.Err() != nil || (revoked != nil && revoked())
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	topology, apiErr := validateTapRawTopology(fresh)
	if apiErr != nil {
		return nil, apiErr
	}
	matchChild, childState := e.probeTapFrameNode(
		ctx, revoked, obs.Projection.Capture, fresh, plan.targetRaw, false, opts)
	switch childState {
	case actProbeUnique:
		if plan.changedTapProof(plan.targetRaw, matchChild.raw) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	case actProbeCancelled:
		return nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		return nil, tapHierarchyError()
	case actProbeNone, actProbeAmbiguous:
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	default:
		return nil, tapHierarchyError()
	}
	matchAncestor, ancestorState := e.probeTapFrameNode(
		ctx, revoked, obs.Projection.Capture, fresh, plan.bubbleAncestorRaw, true, opts)
	switch ancestorState {
	case actProbeUnique:
		if plan.changedTapProof(plan.bubbleAncestorRaw, matchAncestor.raw) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	case actProbeCancelled:
		return nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		return nil, tapHierarchyError()
	case actProbeNone, actProbeAmbiguous:
		return nil, probeTapTargetChangedError(
			ctx, obs, fresh, plan.bubbleAncestorRaw, ancestorState, matchAncestor, opts.match)
	default:
		return nil, tapHierarchyError()
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	projector := workProjector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return nil, tapHierarchyError()
	}
	projection, err := projector.Preview(fresh)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if err != nil || projection == nil || projection.Tree == nil ||
		projection.Tree.Root == nil || projection.Source == nil ||
		projection.Capture == nil {
		return nil, tapHierarchyError()
	}
	view, apiErr := buildTapPublicView(projection.Tree, fresh, projection.Source)
	if apiErr != nil {
		return nil, apiErr
	}
	childIndex := indexOf(fresh, matchChild.raw)
	ancestorIndex := indexOf(fresh, matchAncestor.raw)
	if childIndex < 0 || ancestorIndex < 0 {
		return nil, tapHierarchyError()
	}
	switch checkTapSourceMapping(view, topology, childIndex) {
	case tapSourceTargetMissing:
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	case tapSourceDamaged:
		return nil, tapHierarchyError()
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	childPublic := view.byRaw[childIndex]
	if childPublic == nil {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	if obs.Projection.Tree == nil || obs.Projection.Tree.Root == nil {
		return nil, tapHierarchyError()
	}
	originalPublic, ok := findPublicNodeBounded(obs.Projection.Tree.Root, plan.targetRef)
	if !ok {
		return nil, tapHierarchyError()
	}
	if originalPublic == nil {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	if childPublic.Role != originalPublic.Role ||
		!samePublicLabel(childPublic.Label, originalPublic.Label) {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	if isTouchInteractive(childPublic) {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	ancestorPublic := view.byRaw[ancestorIndex]
	if ancestorPublic == nil {
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	if !topology.isAncestor(ancestorIndex, childIndex) {
		return nil, bubbleRelationChangedError(plan.bubbleAncestorRef)
	}
	if nearestInteractiveAncestor(view, childPublic) != ancestorPublic {
		return nil, bubbleRelationChangedError(plan.bubbleAncestorRef)
	}
	if apiErr := framePublicTargetError(ancestorPublic,
		protocol.Action(plan.action), true, opts); apiErr != nil {
		return nil, apiErr
	}
	ancestorInput := &tapInput{
		view: view, capture: fresh, topology: topology,
		target: ancestorPublic, targetRaw: matchAncestor.raw, targetIndex: ancestorIndex,
	}
	view.stopped = stop
	view.topology, view.sourceValidated = topology, true
	scope, apiErr := collectTapScope(ancestorInput)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if apiErr != nil {
		if apiErr.Code == protocol.CodeHierarchyFailed {
			return nil, apiErr
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if !scope.bindTouch(view, false) {
		return nil, stoppedActRevalidation()
	}
	if scope.revalidateRelaxation(plan, matchAncestor.tier) == nil {
		if stop() {
			return nil, stoppedActRevalidation()
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	x, y, strategy, carrier, ok := revalidateBubblePoint(scope, view, childPublic, plan)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if !ok {
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if matchAncestor.tier >= 4 &&
		!scope.tier4Proven(view, x, y) {
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	frame := &tapFrame{
		capture: fresh, raw: matchAncestor.raw, x: x, y: y,
		tier: matchAncestor.tier, strategy: strategy,
	}
	if carrier != nil {
		frame.carrier = carrier.raw
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	return frame, nil
}

// revalidateCoextensiveChildFrame re-proves both identities of a C->B
// coextensive child delegation on the fresh frame before tapping inside B.
func (e *Engine) revalidateCoextensiveChildFrame(ctx context.Context,
	revoked func() bool, workProjector Projector, obs *observationState,
	fresh *device.Capture, plan *tapPlan,
	opts tapFrameOptions) (*tapFrame, *protocol.APIError) {
	stop := func() bool {
		return ctx == nil || ctx.Err() != nil || (revoked != nil && revoked())
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	topology, apiErr := validateTapRawTopology(fresh)
	if apiErr != nil {
		return nil, apiErr
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	matchParent, parentState := e.probeTapFrameNode(
		ctx, revoked, obs.Projection.Capture, fresh, plan.targetRaw, false, opts)
	switch parentState {
	case actProbeUnique:
		if plan.changedTapProof(plan.targetRaw, matchParent.raw) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	case actProbeCancelled:
		return nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		return nil, tapHierarchyError()
	case actProbeNone, actProbeAmbiguous:
		return nil, probeTapTargetChangedError(
			ctx, obs, fresh, plan.targetRaw, parentState, matchParent, opts.match)
	default:
		return nil, tapHierarchyError()
	}
	matchDelegate, delegateState := e.probeTapFrameNode(
		ctx, revoked, obs.Projection.Capture, fresh, plan.delegateRaw, true, opts)
	switch delegateState {
	case actProbeUnique:
		if plan.changedTapProof(plan.delegateRaw, matchDelegate.raw) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	case actProbeCancelled:
		return nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		return nil, tapHierarchyError()
	case actProbeNone, actProbeAmbiguous:
		return nil, probeTapTargetChangedError(
			ctx, obs, fresh, plan.delegateRaw, delegateState, matchDelegate, opts.match)
	default:
		return nil, tapHierarchyError()
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	projector := workProjector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return nil, tapHierarchyError()
	}
	projection, err := projector.Preview(fresh)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if err != nil || projection == nil || projection.Tree == nil ||
		projection.Tree.Root == nil || projection.Source == nil ||
		projection.Capture == nil {
		return nil, tapHierarchyError()
	}
	view, apiErr := buildTapPublicView(projection.Tree, fresh, projection.Source)
	if apiErr != nil {
		return nil, apiErr
	}
	parentIndex := indexOf(fresh, matchParent.raw)
	delegateIndex := indexOf(fresh, matchDelegate.raw)
	if parentIndex < 0 || delegateIndex < 0 {
		return nil, tapHierarchyError()
	}
	switch checkTapSourceMapping(view, topology, parentIndex) {
	case tapSourceTargetMissing:
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	case tapSourceDamaged:
		return nil, tapHierarchyError()
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	freshParent := view.byRaw[parentIndex]
	freshDelegate := view.byRaw[delegateIndex]
	if freshParent == nil || freshDelegate == nil {
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	action := protocol.Action(plan.action)
	screen := screenRectFromDisplay(fresh.Display)
	if plan.delegateParentOtherAction {
		if _, ok := publicNodeClippedRect(freshParent, screen); !ok ||
			freshParent.Role == protocol.RoleRoot || freshParent.Context ||
			explicitlyDisabledPublic(freshParent) || !isTouchInteractive(freshParent) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	} else if apiErr := framePublicTargetError(freshParent, action, false, opts); apiErr != nil {
		return nil, apiErr
	}
	if apiErr := framePublicTargetError(freshDelegate, action, true, opts); apiErr != nil {
		return nil, apiErr
	}
	parentInput := &tapInput{
		view: view, capture: fresh, topology: topology,
		target: freshParent, targetRaw: matchParent.raw, targetIndex: parentIndex,
	}
	view.stopped = stop
	view.topology, view.sourceValidated = topology, true
	parentScope, apiErr := collectTapScope(parentInput)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if apiErr != nil {
		if apiErr.Code == protocol.CodeHierarchyFailed {
			return nil, apiErr
		}
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	// Submit planning may admit an initially disabled delegate. The fresh
	// execution binding has already passed framePublicTargetError above.
	if findUniqueCoextensiveBlocker(parentScope, view, freshParent, screen, action, opts.submit) != freshDelegate {
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	delegateInput := &tapInput{
		view: view, capture: fresh, topology: topology,
		target: freshDelegate, targetRaw: matchDelegate.raw, targetIndex: delegateIndex,
	}
	delegateScope, apiErr := collectTapScope(delegateInput)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if apiErr != nil {
		if apiErr.Code == protocol.CodeHierarchyFailed {
			return nil, apiErr
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if !parentScope.bindTouch(view, plan.directRef) || !delegateScope.bindDelegate(view, parentScope) {
		if stop() {
			return nil, stoppedActRevalidation()
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	frame, apiErr := e.resolveDirectTapScopeFrame(ctx, revoked, obs, fresh, topology, view,
		plan, matchDelegate, freshDelegate, delegateIndex, delegateInput,
		delegateScope, opts)
	if frame == nil {
		return nil, apiErr
	}
	if (plan.delegateResidual || len(topLevelTapScopeBlockers(parentScope, freshParent)) > 1) &&
		len(delegateScope.externalOwners(view, frame.x, frame.y)) != 0 {
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if matchParent.tier >= 4 &&
		!delegateScope.tier4Proven(view, frame.x, frame.y) {
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	return frame, apiErr
}

// revalidateColocatedTapFrame re-proves both identities and the co-location
// guard of a C->B bubble_colocated plan on the fresh frame.
func (e *Engine) revalidateColocatedTapFrame(ctx context.Context,
	revoked func() bool, workProjector Projector, obs *observationState,
	fresh *device.Capture, plan *tapPlan,
	opts tapFrameOptions) (*tapFrame, *protocol.APIError) {
	stop := func() bool {
		return ctx == nil || ctx.Err() != nil || (revoked != nil && revoked())
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	topology, apiErr := validateTapRawTopology(fresh)
	if apiErr != nil {
		return nil, apiErr
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	matchChild, childState := e.probeTapFrameNode(
		ctx, revoked, obs.Projection.Capture, fresh, plan.targetRaw, false, opts)
	switch childState {
	case actProbeUnique:
		if plan.changedTapProof(plan.targetRaw, matchChild.raw) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	case actProbeCancelled:
		return nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		return nil, tapHierarchyError()
	case actProbeNone, actProbeAmbiguous:
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	default:
		return nil, tapHierarchyError()
	}
	matchColocated, colocatedState := e.probeTapFrameNode(
		ctx, revoked, obs.Projection.Capture, fresh, plan.colocatedRaw, true, opts)
	switch colocatedState {
	case actProbeUnique:
		if plan.changedTapProof(plan.colocatedRaw, matchColocated.raw) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	case actProbeCancelled:
		return nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		return nil, tapHierarchyError()
	case actProbeNone, actProbeAmbiguous:
		return nil, probeTapTargetChangedError(
			ctx, obs, fresh, plan.colocatedRaw, colocatedState, matchColocated, opts.match)
	default:
		return nil, tapHierarchyError()
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if (matchChild.tier == 5 || matchColocated.tier == 5) &&
		!colocatedSyncShiftOK(plan.targetRaw.Bounds, matchChild.raw.Bounds,
			plan.colocatedRaw.Bounds, matchColocated.raw.Bounds) {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	projector := workProjector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return nil, tapHierarchyError()
	}
	projection, err := projector.Preview(fresh)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if err != nil || projection == nil || projection.Tree == nil ||
		projection.Tree.Root == nil || projection.Source == nil ||
		projection.Capture == nil {
		return nil, tapHierarchyError()
	}
	view, apiErr := buildTapPublicView(projection.Tree, fresh, projection.Source)
	if apiErr != nil {
		return nil, apiErr
	}
	childIndex := indexOf(fresh, matchChild.raw)
	colocatedIndex := indexOf(fresh, matchColocated.raw)
	if childIndex < 0 || colocatedIndex < 0 {
		return nil, tapHierarchyError()
	}
	switch checkTapSourceMapping(view, topology, childIndex) {
	case tapSourceTargetMissing:
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	case tapSourceDamaged:
		return nil, tapHierarchyError()
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	freshChild := view.byRaw[childIndex]
	if freshChild == nil {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	if obs.Projection.Tree == nil || obs.Projection.Tree.Root == nil {
		return nil, tapHierarchyError()
	}
	originalChild, ok := findPublicNodeBounded(obs.Projection.Tree.Root, plan.targetRef)
	if !ok {
		return nil, tapHierarchyError()
	}
	if originalChild == nil {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	if freshChild.Role != originalChild.Role ||
		!samePublicLabel(freshChild.Label, originalChild.Label) ||
		isTouchInteractive(freshChild) {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	freshColocated := view.byRaw[colocatedIndex]
	if freshColocated == nil {
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	if freshColocated == freshChild ||
		isPublicAncestor(view, freshColocated, freshChild) {
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	}
	if apiErr := framePublicTargetError(freshColocated,
		protocol.Action(plan.action), true, opts); apiErr != nil {
		return nil, apiErr
	}
	screen := screenRectFromDisplay(fresh.Display)
	if !colocatedMatchGuard(view, freshChild, freshColocated, screen) {
		return nil, tapTargetChangedReason(targetChangedReasonChildChanged)
	}
	colocatedInput := &tapInput{
		view: view, capture: fresh, topology: topology,
		target: freshColocated, targetRaw: matchColocated.raw, targetIndex: colocatedIndex,
	}
	view.stopped = stop
	view.topology, view.sourceValidated = topology, true
	colocatedScope, apiErr := collectTapScope(colocatedInput)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if apiErr != nil {
		if apiErr.Code == protocol.CodeHierarchyFailed {
			return nil, apiErr
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if !colocatedScope.bindTouch(view, false) {
		return nil, stoppedActRevalidation()
	}
	if colocatedScope.revalidateRelaxation(plan, max(matchColocated.tier, matchChild.tier)) == nil {
		if stop() {
			return nil, stoppedActRevalidation()
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	fixedPointOK := false
	var fixedPointCarrier *tapCarrier
	if carrier, ok := revalidatedPointOwner(view, colocatedScope, plan.x, plan.y); ok && colocatedScope.acceptPoint(plan.x, plan.y) {
		fixedPointOK = true
		fixedPointCarrier = carrier
		if plan.colocatedInChild {
			if freshChild.Bounds == nil {
				fixedPointOK = false
			} else {
				childClip := rectFromBounds(freshChild.Bounds).Intersect(colocatedScope.base)
				if childClip.Empty() || !childClip.Contains(plan.x, plan.y) {
					fixedPointOK = false
				}
			}
		}
	}
	if fixedPointOK {
		if stop() {
			return nil, stoppedActRevalidation()
		}
		if plan.residual && len(colocatedScope.externalOwners(view, plan.x, plan.y)) != 0 {
			return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
		}
		if (matchColocated.tier >= 4 || matchChild.tier >= 4) &&
			!colocatedScope.tier4Proven(view, plan.x, plan.y) {
			return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
		}
		if stop() {
			return nil, stoppedActRevalidation()
		}
		return &tapFrame{
			capture: fresh, raw: matchColocated.raw, x: plan.x, y: plan.y,
			carrier: carrierRaw(fixedPointCarrier), tier: matchColocated.tier,
			strategy: inputPlanStrategyForPoint(colocatedScope, fixedPointCarrier),
		}, nil
	}
	x, y, strategy, carrier, _, ok := chooseColocatedTapPoint(
		colocatedScope, view, freshChild, freshColocated, screen)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if !ok || !(provesSubtreeTapPoint(colocatedScope, x, y) ||
		provesGuidancePointPassive(view, freshColocated, colocatedScope, x, y)) {
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if (matchColocated.tier >= 4 || matchChild.tier >= 4) &&
		!colocatedScope.tier4Proven(view, x, y) {
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	return &tapFrame{
		capture: fresh, raw: matchColocated.raw, x: x, y: y,
		carrier: carrierRaw(carrier), tier: matchColocated.tier, strategy: strategy,
	}, nil
}

// revalidateTapTargetFrame proves one fresh ref target and computes the exact
// point dispatch is allowed to use. The returned frame is immutable: target,
// carrier, coordinates, Tier and strategy are fixed before the first primitive.
func (e *Engine) revalidateTapTargetFrame(ctx context.Context,
	revoked func() bool, workProjector Projector, obs *observationState,
	fresh *device.Capture, plan *tapPlan) (*tapFrame, *protocol.APIError) {
	return e.revalidateTapTargetFrameWith(ctx, revoked, workProjector, obs, fresh,
		plan, tapFrameOptions{})
}

// revalidateSubmitTapFrame is the write-submit entry: it re-proves the static
// submit tap plan on the post-write frame with the submit policy and refuses a
// disabled execution target. It reuses every four-mode relationship guard and
// recomputes the landing point exactly like an ordinary tap. The returned error
// keeps the ordinary code; a still-disabled execution target carries the
// submit_disabled classification.
func (e *Engine) revalidateSubmitTapFrame(ctx context.Context, revoked func() bool,
	workProjector Projector, obs *observationState, fresh *device.Capture,
	plan *tapPlan, initiallyDisabled bool) (*tapFrame, *protocol.APIError) {
	frame, apiErr := e.revalidateTapTargetFrameWith(ctx, revoked, workProjector,
		obs, fresh, plan, submitTapFrameOptions(initiallyDisabled))
	if apiErr != nil {
		// When the target itself cannot be matched any more, the only extra
		// distinction this entry adds is the reason: a uniquely attributable
		// explicitly disabled execution target is reported as submit_disabled.
		// The frame is still rejected; nothing here authorizes dispatch.
		if apiErr.Code == protocol.CodeTargetChanged &&
			apiErr.Details["reason"] != targetChangedReasonScopeBlocked &&
			obs != nil && obs.Projection != nil &&
			submitExecutionDisabledOnFresh(fresh, tapPlanExecutionRaw(plan)) {
			return nil, submitFrameDisabledError()
		}
		return nil, apiErr
	}
	if !submitExecutionEnabled(frame, initiallyDisabled) {
		return nil, submitFrameDisabledError()
	}
	return frame, nil
}

// revalidateTapTargetFrameWith re-proves one tap-frame plan under an explicit
// policy. Only the execution binding of a write-submit plan receives the enabled
// transition and the submit classification; every relationship guard, scope
// proof and landing-point recomputation is shared with the ordinary tap path.
func (e *Engine) revalidateTapTargetFrameWith(ctx context.Context,
	revoked func() bool, workProjector Projector, obs *observationState,
	fresh *device.Capture, plan *tapPlan,
	opts tapFrameOptions) (*tapFrame, *protocol.APIError) {
	stop := func() bool {
		return ctx == nil || ctx.Err() != nil || (revoked != nil && revoked())
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if ctx == nil || fresh == nil || plan == nil || plan.targetRaw == nil ||
		obs == nil || obs.Projection == nil || obs.Projection.Capture == nil {
		return nil, tapHierarchyError()
	}
	// A passive carrier can be a third binding in addition to the anchor
	// and executor. Direct and delegated paths probe it during point proof.
	if plan.action == "tap" && (plan.bubbleAncestorRaw != nil || plan.colocatedRaw != nil) && plan.carrierRaw != nil && plan.carrierRaw != plan.targetRaw {
		match, state := e.probeTapFrameNode(ctx, revoked, obs.Projection.Capture, fresh, plan.carrierRaw, false, opts)
		switch state {
		case actProbeUnique:
			if plan.changedTapProof(plan.carrierRaw, match.raw) {
				return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
			}
		case actProbeCancelled:
			return nil, stoppedActRevalidation()
		case actProbeBudgetExhausted, actProbeMalformed:
			return nil, tapHierarchyError()
		}
	}
	if plan.bubbleAncestorRaw != nil {
		return e.revalidateBubbleTapFrame(ctx, revoked, workProjector, obs, fresh, plan, opts)
	}
	if plan.colocatedRaw != nil {
		return e.revalidateColocatedTapFrame(ctx, revoked, workProjector, obs, fresh, plan, opts)
	}
	if plan.delegateRaw != nil {
		return e.revalidateCoextensiveChildFrame(ctx, revoked, workProjector, obs, fresh, plan, opts)
	}
	topology, apiErr := validateTapRawTopology(fresh)
	if apiErr != nil {
		return nil, apiErr
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}

	match, matchState := e.probeTapFrameNode(
		ctx, revoked, obs.Projection.Capture, fresh, plan.targetRaw, true, opts)
	switch matchState {
	case actProbeUnique:
		if plan.changedTapProof(plan.targetRaw, match.raw) {
			return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
		}
	case actProbeCancelled:
		return nil, stoppedActRevalidation()
	case actProbeBudgetExhausted, actProbeMalformed:
		return nil, tapHierarchyError()
	case actProbeNone, actProbeAmbiguous:
		return nil, probeTapTargetChangedError(
			ctx, obs, fresh, plan.targetRaw, matchState, match, opts.match)
	default:
		return nil, tapHierarchyError()
	}
	targetRaw := match.raw

	projector := workProjector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return nil, tapHierarchyError()
	}
	projection, err := projector.Preview(fresh)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if err != nil || projection == nil || projection.Tree == nil ||
		projection.Tree.Root == nil || projection.Source == nil ||
		projection.Capture == nil {
		return nil, tapHierarchyError()
	}
	view, apiErr := buildTapPublicView(projection.Tree, fresh, projection.Source)
	if apiErr != nil {
		return nil, apiErr
	}
	targetIndex := indexOf(fresh, targetRaw)
	if targetIndex < 0 {
		return nil, tapHierarchyError()
	}
	switch checkTapSourceMapping(view, topology, targetIndex) {
	case tapSourceTargetMissing:
		return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
	case tapSourceDamaged:
		return nil, tapHierarchyError()
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}
	targetPublic := view.byRaw[targetIndex]
	if apiErr := framePublicTargetError(targetPublic,
		protocol.Action(plan.action), true, opts); apiErr != nil {
		return nil, apiErr
	}
	input := &tapInput{
		view: view, capture: fresh, topology: topology,
		target: targetPublic, targetRaw: targetRaw, targetIndex: targetIndex,
	}
	view.stopped = stop
	view.topology, view.sourceValidated = topology, true
	scope, apiErr := collectTapScope(input)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if apiErr != nil {
		if apiErr.Code == protocol.CodeHierarchyFailed {
			return nil, apiErr
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	return e.resolveDirectTapScopeFrame(ctx, revoked, obs, fresh, topology, view,
		plan, match, targetPublic, targetIndex, input, scope, opts)
}

func (e *Engine) resolveDirectTapScopeFrame(ctx context.Context,
	revoked func() bool, obs *observationState, fresh *device.Capture,
	topology *tapRawTopology, view *tapPublicView, plan *tapPlan,
	match actMatch, targetPublic *protocol.Node, targetIndex int,
	input *tapInput, scope *tapScope, opts tapFrameOptions) (*tapFrame, *protocol.APIError) {
	stop := func() bool {
		return ctx == nil || ctx.Err() != nil || (revoked != nil && revoked())
	}
	targetRaw := match.raw
	view.stopped = stop
	if plan.delegateRaw == nil && !scope.bindTouch(view, plan.directRef) {
		if stop() {
			return nil, stoppedActRevalidation()
		}
		return nil, tapHierarchyError()
	}
	if scope.revalidateRelaxation(plan, match.tier) == nil {
		if stop() {
			return nil, stoppedActRevalidation()
		}
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	strict := scope
	originalPointCarrier, originalPointOK := revalidatedPointOwner(view, scope, plan.x, plan.y)
	originalPointOK = originalPointOK && scope.acceptPoint(plan.x, plan.y)

	var fixedCarrier *tapCarrier
	if plan.carrierRaw != nil {
		carrierMatch, carrierState := e.probeTapFrameNode(
			ctx, revoked, obs.Projection.Capture, fresh, plan.carrierRaw, false, opts)
		switch carrierState {
		case actProbeUnique:
			if plan.changedTapProof(plan.carrierRaw, carrierMatch.raw) {
				return nil, tapTargetChangedReason(targetChangedReasonCapabilityChanged)
			}
			carrierIndex := indexOf(fresh, carrierMatch.raw)
			if carrierIndex < 0 {
				return nil, tapHierarchyError()
			}
			if carrierIndex != targetIndex &&
				topology.isAncestor(targetIndex, carrierIndex) {
				if carrierPublic := view.byRaw[carrierIndex]; carrierPublic != nil &&
					!carrierPublic.Context &&
					carrierPublic.Role != protocol.RoleRoot &&
					carrierPublic.Bounds != nil {
					fixedCarrier = strict.carrierByRef[carrierPublic.Ref]
				}
			}
		case actProbeCancelled:
			return nil, stoppedActRevalidation()
		case actProbeBudgetExhausted, actProbeMalformed:
			return nil, tapHierarchyError()
		case actProbeNone, actProbeAmbiguous:
		default:
			return nil, tapHierarchyError()
		}
	}
	if stop() {
		return nil, stoppedActRevalidation()
	}

	allowUnbound := plan.carrierRaw == nil || match.independentContent || match.independentSubtree
	point := tapCandidate{x: plan.x, y: plan.y, carrier: originalPointCarrier,
		strategy: inputPlanStrategyForPoint(strict, originalPointCarrier)}
	if !originalPointOK || (!allowUnbound && fixedCarrier == nil) {
		scope = strict
		var found bool
		point, found = reselectTapPoint(scope, input, fixedCarrier, allowUnbound)
		if stop() {
			return nil, stoppedActRevalidation()
		}
		if !found {
			return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
		}
	}
	residual := point.strategy == tapModeResidualPatch ||
		plan.residual && point.x == plan.x && point.y == plan.y
	safe := (!residual || len(scope.externalOwners(view, point.x, point.y)) == 0) &&
		scope.occlusionOK(match.tier, point.x, point.y) && scope.acceptPoint(point.x, point.y)
	if stop() {
		return nil, stoppedActRevalidation()
	}
	if !safe {
		return nil, tapTargetChangedReason(targetChangedReasonScopeBlocked)
	}
	return &tapFrame{
		capture: fresh, raw: targetRaw, x: point.x, y: point.y,
		carrier: carrierRaw(point.carrier), tier: match.tier, strategy: point.strategy,
	}, nil
}

// provePointTarget re-proves the coordinate target on the fresh frame. The
// fresh deepest hit set must map one-to-one onto raw indices whose count equals
// the observed set, and a bounded bipartite maximum matching must pair every
// observed node with a distinct fresh node:
//
//   - bare swipe: structural compatibility plus an anti-occlusion geometry gate,
//     deliberately ignoring passive leaf text and ancestor wrappers;
//   - coordinate tap/long_press/text: the target's own structure stays strictly
//     equal (coordinate text applies the same both-editable Text and
//     Clickable/LongClickable relaxation as its ref path), ancestors and
//     geometry follow the ref tiers, and the fresh point must not introduce a
//     new competing interactive owner.
//
// A coordinate tap/long_press whose strict hit set no longer pairs may still
// keep its original point under the owner-conservation fallback: the point must
// name one and the same interactive owner that carries the requested action on
// both frames, the two owners must bind through Tier 1-4 with translation
// disabled, and an owner without independent content must also conserve its
// readable subtree. The fallback never yields coordinates and never runs for
// raw swipe, coordinate text or a point that is not authorized to begin with.
//
// The projection is pure CPU and never advances ref continuity.
func (e *Engine) provePointTarget(ctx context.Context, revoked func() bool,
	workProjector Projector, fresh *device.Capture, obs *observationState,
	point *pointCheck, operation *protocol.Operation) *protocol.APIError {
	if point == nil || operation == nil || obs == nil || obs.Projection == nil || obs.Projection.Capture == nil {
		return targetChangedAtPoint()
	}
	started := time.Now()
	finish := func(apiErr *protocol.APIError) *protocol.APIError {
		point.took += time.Since(started)
		if ctx.Err() != nil || revoked != nil && revoked() {
			return stoppedActRevalidation()
		}
		return apiErr
	}
	point.freshEditor = 0
	if operation.Type != "swipe" {
		return finish(revalidatePointWindow(point, obs.Projection.Capture, fresh))
	}
	topo, apiErr := validateTapRawTopology(fresh)
	if apiErr != nil {
		return finish(apiErr)
	}
	observedIndices := point.indices
	if len(observedIndices) == 0 && point.index >= 0 {
		observedIndices = []int{point.index}
	}
	emptyPoint := len(observedIndices) == 0
	if !emptyPoint && len(observedIndices) > maxPointHitSet {
		return finish(targetChangedAtPoint())
	}
	projector := workProjector
	if projector == nil {
		projector = e.projector
	}
	if projector == nil {
		return finish(protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败"))
	}
	options := actMatchOptionsForOperation(operation.Type)
	projection, err := projector.Preview(fresh)
	if err != nil || projection == nil || projection.Tree == nil ||
		projection.Tree.Root == nil || projection.Source == nil {
		return finish(protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败"))
	}
	view, viewErr := buildTapPublicView(projection.Tree, fresh, projection.Source)
	if viewErr != nil {
		return finish(pointFallbackViewError(viewErr))
	}
	view.stopped = func() bool { return ctx.Err() != nil || revoked != nil && revoked() }
	frame, apiErr := resolvePointFrame(view, topo, point.x, point.y, operation)
	if apiErr != nil {
		return finish(apiErr)
	}

	freshNodes := frame.hits
	if frame.blocked || len(freshNodes) > maxPointHitSet {
		return finish(targetChangedAtPoint())
	}
	proof := newPointProof(ctx, revoked, obs.Projection.Capture, fresh,
		fresh.Display.Bounds(), options)
	proof.freshFrame = frame
	if apiErr := proof.proveForeground(point.foreground, frame.pointForeground,
		point.x, point.y, operation.Type == "swipe"); apiErr != nil {
		return finish(apiErr)
	}
	if len(freshNodes) != len(observedIndices) {
		if emptyPoint {
			// A blank observed point never gains an owner fallback: an
			// authorized blank point stays authorized only while it is still
			// blank.
			return finish(targetChangedAtPoint())
		}
		// The hit-set size changed. A coordinate tap/long_press may still keep
		// its original point when that point still names one and the same
		// interactive owner on both frames; nothing else is relaxed and the
		// coordinates never move.
		return finish(proof.provePointOwnerFallback(obs, projection,
			freshNodes, point.x, point.y, operation))
	}
	if emptyPoint {
		// A blank point stays authorized only while it is still blank. A node
		// or overlay that now covers it would receive an input the caller never
		// aimed at, so the proof fails exactly like a changed hit set.
		return finish(nil)
	}
	freshIndices := make([]int, 0, len(freshNodes))
	seen := make(map[int]struct{}, len(freshNodes))
	for _, node := range freshNodes {
		if node == nil || node.Ref == "" {
			return finish(targetChangedAtPoint())
		}
		index, mapped := projection.Source[node.Ref]
		if !mapped || index < 0 || index >= len(fresh.Nodes) {
			return finish(targetChangedAtPoint())
		}
		if _, duplicate := seen[index]; duplicate {
			return finish(targetChangedAtPoint())
		}
		seen[index] = struct{}{}
		freshIndices = append(freshIndices, index)
	}
	if operation.Type == "swipe" {
		return finish(proof.proveSwipeSet(observedIndices, freshIndices, point.x, point.y))
	}
	apiErr = proof.proveTargetSet(observedIndices, freshIndices, point.x, point.y,
		view, freshNodes, operation)
	if apiErr == nil {
		if operation.Type == "text" && (point.foreground.filtered || frame.filtered) {
			old := &proof.original.Nodes[point.foreground.anchor]
			if old.TextSource != "" && continuedTextSource(proof.original, fresh, old) != &fresh.Nodes[frame.anchor] {
				return finish(tapTargetChangedReason(targetChangedReasonCapabilityChanged))
			}
			if !sameTextTaskContext(proof.original.Foreground, fresh.Foreground) ||
				!freshTextTargetSafe(&fresh.Nodes[frame.anchor]) {
				return finish(targetChangedAtPoint())
			}
			point.freshEditor = frame.anchor + 1
		}
		return finish(nil)
	}
	if apiErr.Code != protocol.CodeTargetChanged ||
		apiErr.Details["reason"] != targetChangedReasonPointChanged {
		// STOP, a hierarchy failure and every other attribution keep their own
		// category: the owner fallback only ever re-checks the plain
		// point_changed content rejection.
		return finish(apiErr)
	}
	if owners := collectPointOwners(view, freshNodes); len(owners) > 1 &&
		len(innermostPointOwners(view, filterMatchingPointOwners(owners, operation))) != 1 {
		// A competing interactive owner is never re-checked by the fallback.
		return finish(apiErr)
	}
	return finish(proof.provePointOwnerFallback(obs, projection, freshNodes,
		point.x, point.y, operation))
}

func targetChangedAtPoint() *protocol.APIError {
	return targetChangedError(targetChangedReasonPointChanged, "目标点上的节点已变化，本次未派发")
}

// logActPoint records one coordinate-target decision. Only the operation, the
// resolution state, whether the node-level proof succeeded and the pure-CPU
// cost are written; the point, refs, labels and tree content never are.
func (e *Engine) logActPoint(operationID string, point *pointCheck, proven bool, attempt int) {
	if point == nil {
		return
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", operationID),
		eventlog.Str("state", string(point.state)),
		eventlog.Bool("proven", proven),
		eventlog.Duration("ms", point.took),
		eventlog.Int("warning_count", len(point.warnings)),
	}
	if attempt >= 1 && attempt <= 2 {
		fields = append(fields, eventlog.Int("attempt", attempt))
	}
	if point.mode != "" {
		fields = append(fields, eventlog.Str("mode", point.mode))
	}
	e.log.Event(eventlog.Debug, "act.point", fields...)
}

// logTapPlan records one subtree-plan decision. The coordinates, refs, labels
// and tree content are deliberately absent.
func (e *Engine) logTapPlan(operationID, action, mode string, proven bool, took time.Duration, plans ...*tapPlan) {
	if mode == "" {
		return
	}
	level, count := 1, 0
	if len(plans) > 0 && plans[0] != nil {
		level, count = plans[0].relaxLevel+1, len(plans[0].warnings)
	}
	e.log.Event(eventlog.Debug, "act.tap_plan",
		eventlog.Int("relax_level", level), eventlog.Int("warning_count", count),
		eventlog.Str("operation_id", operationID),
		eventlog.Str("action", action),
		eventlog.Str("mode", mode),
		eventlog.Bool("proven", proven),
		eventlog.Duration("ms", took))
}

func foregroundMatches(observed, fresh device.Foreground) *protocol.APIError {
	switch observed.State {
	case device.ForegroundPresent:
		if fresh.State != device.ForegroundPresent || fresh.Package != observed.Package {
			return protocol.NewError(409, protocol.CodeForegroundChanged,
				"前台窗口已变化，本次未派发；若已返回新 O 请先读新页辨认弹窗或任务，否则 observe 刷新，勿跨窗追点")
		}
		if observed.TaskID != nil && fresh.TaskID != nil && *observed.TaskID != *fresh.TaskID {
			return protocol.NewError(409, protocol.CodeForegroundChanged,
				"前台任务已变化，本次未派发；若已返回新 O 请先读新页辨认弹窗或任务，否则 observe 刷新，勿跨窗追点")
		}
		return nil
	case device.ForegroundNone:
		if fresh.State != device.ForegroundNone {
			return protocol.NewError(409, protocol.CodeForegroundChanged,
				"前台窗口已变化，本次未派发；若已返回新 O 请先读新页辨认弹窗或任务，否则 observe 刷新，勿跨窗追点")
		}
		return nil
	default:
		return protocol.NewError(409, protocol.CodeForegroundUnknown,
			"无法确认目标窗口归属，本次未派发")
	}
}

// dispatchAct executes exactly one non-text input branch and reports whether
// the device accepted it. Anything after the first dispatched primitive that
// cannot be confirmed is uncertain; nothing is replayed. Text is a composite
// branch with its own dispatchText entry.
func (e *Engine) dispatchAct(work *workState, operation *protocol.Operation,
	frame *tapFrame) (string, *protocol.APIError) {
	session := e.sessionForWork(work)
	if session == nil || e.workRevoked(work) {
		return OutcomeNotExecuted, protocol.NewError(409, protocol.CodeStopped, "会话已撤销")
	}
	displayID := session.Display.ID
	x, y := 0, 0
	if operation.Target != nil {
		x, y = operation.Target.X, operation.Target.Y
	}
	if operation.Target != nil && operation.Target.UseRef {
		if frame == nil || (operation.Type == "tap" || operation.Type == "long_press") == false {
			return OutcomeNotExecuted, tapTargetChangedReason(targetChangedReasonTargetMissing)
		}
		x, y = frame.x, frame.y
	}
	if apiErr := e.beginUIDispatch(work, operation.Type); apiErr != nil {
		return OutcomeNotExecuted, apiErr
	}
	var receipt device.DispatchReceipt
	var dispatchErr error
	dispatchStarted := time.Now()
	switch operation.Type {
	case "key":
		receipt, dispatchErr = e.dev.Key(work.Ctx, displayID, operation.Key, operation.Modifiers)
	case "tap":
		receipt, dispatchErr = e.dev.Tap(work.Ctx, displayID, x, y)
	case "long_press":
		receipt, dispatchErr = e.dev.LongPress(work.Ctx, displayID, x, y)
	case "swipe":
		duration := operation.DurationMS
		if duration == 0 {
			// An engine-internal construction may omit the decoded default;
			// the adapter requires an explicit bounded duration.
			duration = protocol.DefaultSwipeDurationMS
		}
		receipt, dispatchErr = e.dev.Swipe(work.Ctx, displayID, operation.From.X, operation.From.Y,
			operation.To.X, operation.To.Y, duration)
	default:
		receipt = device.DispatchNotDispatched
		dispatchErr = protocol.Invalid("不支持的操作")
	}
	e.recordUIReceipt(work, receipt)
	dispatchElapsed := time.Since(dispatchStarted)
	if receipt == device.DispatchNotDispatched {
		e.log.EventCtx(work.Ctx, eventlog.Debug, "act.dispatched",
			eventlog.Str("action", operation.Type), eventlog.Str("outcome", OutcomeNotExecuted),
			eventlog.Duration("ms", dispatchElapsed))
		return OutcomeNotExecuted, protocol.NewError(503, protocol.CodeDeviceUnavailable, "输入未派发")
	}
	if dispatchErr != nil || receipt != device.DispatchTerminated {
		e.log.EventCtx(work.Ctx, eventlog.Debug, "act.dispatched",
			eventlog.Str("action", operation.Type), eventlog.Str("outcome", OutcomeUncertain),
			eventlog.Duration("ms", dispatchElapsed))
		return OutcomeUncertain, actionUncertain()
	}
	if !e.confirmDispatch(work) {
		e.log.EventCtx(work.Ctx, eventlog.Debug, "act.dispatched",
			eventlog.Str("action", operation.Type), eventlog.Str("outcome", OutcomeUncertain),
			eventlog.Duration("ms", dispatchElapsed))
		return OutcomeUncertain, actionUncertain()
	}
	e.log.EventCtx(work.Ctx, eventlog.Debug, "act.dispatched",
		eventlog.Str("action", operation.Type), eventlog.Str("outcome", OutcomeExecuted),
		eventlog.Duration("ms", dispatchElapsed))
	return OutcomeExecuted, nil
}

// dispatchText performs at most one focus tap, one display-bound set and one
// independent submission. A ref that is already focused in the fresh frame and
// passes the complete binding gate skips the focus tap. A unique issued set
// requires exact readback, either in its receipt or through bounded read-only
// verification. The set is never replayed. A confirmed write whose submission
// definitely never left the engine returns OutcomePartial with the last fresh
// capture for on-the-spot delivery.
func (e *Engine) dispatchText(work *workState, op *operationState, session *sessionState,
	obs *observationState, operation *protocol.Operation,
	fresh *device.Capture, frame *tapFrame,
	submit *textSubmitPlan, hudID int64) (outcome string, partialCapture *device.Capture,
	focusTapEndedAt time.Time, dispatchErr *protocol.APIError) {
	writeSettled := false
	defer func() {
		if hudID > 0 && !writeSettled {
			stage := previewHudStageForOutcome(outcome)
			if outcome == "" && dispatchErr != nil {
				stage = previewHudStageForOutcome(dispatchErr.Outcome)
			}
			e.finishWorkHud(work, hudID, stage)
		}
	}()
	if operation == nil || operation.Target == nil || fresh == nil {
		return OutcomeNotExecuted, nil, time.Time{}, e.textError(op, 409, protocol.CodeTextTargetUnknown,
			"无法唯一绑定目标输入对象", textStageTarget, textReasonTargetUnconfirmed,
			OutcomeNotExecuted, nil)
	}
	autoSubmit := operation.EffectiveAutoSubmit()

	var bound textBinding
	var apiErr *protocol.APIError
	if operation.Target.UseRef {
		if frame == nil || obs == nil || obs.Projection == nil || obs.Projection.Capture == nil {
			return OutcomeNotExecuted, nil, time.Time{}, e.textError(op, 409, protocol.CodeTextTargetUnknown,
				"无法唯一绑定目标输入对象", textStageTarget, textReasonTargetUnconfirmed,
				OutcomeNotExecuted, nil)
		}
		tapX, tapY := frame.x, frame.y
		want := frame.raw
		// The no-tap fast path is allowed only for a ref that is already known
		// focused and safe in the fresh frame, and only through the complete
		// binder, including the original task and identity checks.
		if want != nil && want.Visible && want.Editable && want.HasFocused && want.Focused &&
			want.HasEnabled && want.Enabled && want.HasPassword && !want.Password {
			anchorFrame := obs.Projection.Capture
			if frame.rebound {
				// Rebind proved the replacement on the Attempt 1 or Attempt 2
				// frame. The ordinary focus binder still checks uniqueness and
				// the original task.
				anchorFrame = frame.capture
			}
			var ok bool
			bound, ok = bindFocusedText(anchorFrame, fresh, want, obs.Foreground, tapX, tapY)
			if !ok {
				bound = textBinding{}
			}
		}
		if bound.raw == nil {
			e.updateWorkHud(work, hudID, func(d device.Display, ev *protocol.PreviewHudEvent) {
				applyTextFocusHud(d, ev, frame, tapX, tapY)
			})
			bound, focusTapEndedAt, apiErr = e.focusTextRef(work, op, session, fresh, want, tapX, tapY)
			if apiErr != nil {
				return apiErr.Outcome, nil, focusTapEndedAt, apiErr
			}
		}
	} else {
		tapX, tapY := operation.Target.X, operation.Target.Y
		var editor *device.RawNode
		if frame != nil {
			editor = frame.raw
		}
		e.updateWorkHud(work, hudID, func(d device.Display, ev *protocol.PreviewHudEvent) {
			applyTextFocusHud(d, ev, frame, tapX, tapY)
		})
		bound, focusTapEndedAt, apiErr = e.focusTextPoint(work, op, session, fresh, editor, tapX, tapY)
		if apiErr != nil {
			return apiErr.Outcome, nil, focusTapEndedAt, apiErr
		}
	}
	e.setDispatchWarnings(work, nil)
	if bound.raw == nil || bound.capture == nil {
		return OutcomeNotExecuted, nil, time.Time{}, e.textError(op, 409, protocol.CodeTextTargetUnknown,
			"无法唯一绑定目标输入对象", textStageTarget, textReasonTargetUnconfirmed,
			OutcomeNotExecuted, nil)
	}
	if refs, conflict := detectTextFocusConflict(obs, bound.capture, bound.raw); conflict {
		bound.focusConflict = true
		e.recordOperationWarning(work, op, protocol.WarningView{
			Code: "text_focus_conflict", Stage: textStageFocus,
			Reason: "multiple_focused_editors", Refs: refs,
		})
	}
	target := textTargetOf(bound.raw, session.Display)

	if !e.setTextStage(work, op, textStageWrite) {
		return OutcomeUncertain, nil, time.Time{}, e.textError(op, 409, protocol.CodeStopped,
			"原工作已撤销", e.textCurrentStage(op), textReasonAuthorizationRevoked,
			OutcomeUncertain, nil)
	}
	e.updateWorkHud(work, hudID, func(d device.Display, ev *protocol.PreviewHudEvent) {
		applyTextWriteHud(d, ev, bound.raw)
	})
	if apiErr := e.beginUIDispatchStage(work, "text", "write"); apiErr != nil {
		if apiErr.Code == protocol.CodeStopped {
			return e.textFailureOutcome(op), nil, time.Time{}, e.textError(op, 409, protocol.CodeStopped,
				"输入未派发：原工作已撤销", textStageWrite, textReasonAuthorizationRevoked,
				e.textFailureOutcome(op), nil)
		}
		return e.textFailureOutcome(op), nil, time.Time{}, e.textError(op, 503, protocol.CodeDeviceUnavailable,
			"输入未派发", textStageWrite, textReasonDispatchNotSent,
			e.textFailureOutcome(op), nil)
	}
	result, err := e.dev.SetTextOnDisplay(work.Ctx, target, operation.Text)
	e.recordUIReceipt(work, result.Receipt)
	if result.Receipt == device.DispatchNotDispatched {
		e.commitTextReceipt(work, op, "write", result.Receipt, err)
		return e.textFailureOutcome(op), nil, time.Time{}, e.textError(op, 503, protocol.CodeDeviceUnavailable,
			"输入未派发", textStageWrite, textReasonDispatchNotSent,
			e.textFailureOutcome(op), nil)
	}
	if result.Receipt != device.DispatchTerminated {
		e.commitTextReceipt(work, op, "write", result.Receipt, err)
		reason := textReasonReceiptUnknown
		if err != nil && errors.Is(err, device.ErrTextResultInvalid) {
			reason = textReasonRPCResultInvalid
		}
		return OutcomeUncertain, nil, time.Time{}, e.textError(op, 409, protocol.CodeTextResultUnknown,
			"文字写入结果无法确认", textStageWrite, reason, OutcomeUncertain, nil)
	}
	e.commitTextReceipt(work, op, "write", device.DispatchTerminated, err)
	if err != nil {
		reason := textReasonReceiptUnknown
		if errors.Is(err, device.ErrTextResultInvalid) {
			reason = textReasonRPCResultInvalid
		}
		return OutcomeUncertain, nil, time.Time{}, e.textError(op, 409, protocol.CodeTextResultUnknown,
			"文字写入结果无法确认", textStageWrite, reason, OutcomeUncertain, nil)
	}
	if result.CandidateCount != 1 {
		// A complete response with zero or multiple candidates proves the fixed
		// helper never called the write primitive for this target. A response
		// that nevertheless claims issuance or a value is contradictory and
		// stays an unknown receipt.
		if result.Issued || result.Accepted || result.Value != nil {
			return OutcomeUncertain, nil, time.Time{}, e.textError(op, 409, protocol.CodeTextResultUnknown,
				"文字写入结果无法确认", textStageWrite, textReasonRPCResultInvalid,
				OutcomeUncertain, nil)
		}
		e.setTextWriteNotDispatched(work, op)
		count := result.CandidateCount
		return e.textFailureOutcome(op), nil, time.Time{}, e.textError(op, 409, protocol.CodeTextTargetUnknown,
			"目标输入对象无法唯一确认", textStageWrite, textReasonNoUniqueTarget,
			e.textFailureOutcome(op), &count)
	}
	if !result.Issued {
		// The decode layer rejects this contradiction; keep the same unknown
		// receipt classification if a different adapter ever produces it.
		return OutcomeUncertain, nil, time.Time{}, e.textError(op, 409, protocol.CodeTextResultUnknown,
			"文字写入结果无法确认", textStageWrite, textReasonRPCResultInvalid,
			OutcomeUncertain, nil)
	}
	if !e.noteTextWriteDispatched(work, op) {
		return OutcomeUncertain, nil, time.Time{}, e.textError(op, 409, protocol.CodeStopped,
			"原工作已撤销", e.textCurrentStage(op), textReasonAuthorizationRevoked,
			OutcomeUncertain, nil)
	}
	verify := e.verifyTextWriteReadback(work, op, session, obs, &bound, operation.Text, result)
	if verify.apiErr != nil {
		return OutcomeUncertain, nil, time.Time{}, verify.apiErr
	}
	if verify.matched {
		if !e.commitTextWrite(work, op, autoSubmit) {
			return OutcomeUncertain, nil, time.Time{}, e.textPostWriteAuthorityError(op, work)
		}
		if autoSubmit || !op.ActWaitRequested {
			work.SettleAnchor = time.Now()
		}
		if !autoSubmit {
			return OutcomeExecuted, nil, time.Time{}, nil
		}
		e.finishWorkHud(work, hudID, protocol.PreviewHudStageSucceeded)
		writeSettled = true
		if operation.IsSubmitTap() {
			outcome, capture, submitErr := e.dispatchTextSubmitTap(work, op, session, obs, submit,
				bound, operation.Text, result.Accepted)
			return outcome, capture, time.Time{}, submitErr
		}
		outcome, capture, submitErr := e.dispatchTextEnterSubmit(work, op, session, obs,
			bound, operation.Text, result.Accepted)
		return outcome, capture, time.Time{}, submitErr
	}
	if result.Accepted {
		if warning := verify.warning(); warning != nil {
			e.recordOperationWarning(work, op, *warning)
		}
		if !e.commitTextWrite(work, op, false) {
			return OutcomeUncertain, nil, time.Time{}, e.textPostWriteAuthorityError(op, work)
		}
		if autoSubmit || !op.ActWaitRequested {
			work.SettleAnchor = time.Now()
		}
		if !autoSubmit {
			return OutcomeExecuted, nil, time.Time{}, nil
		}
		return OutcomePartial, nil, time.Time{}, e.textSubmitVerifyError(op, verify.genericReason(), verify.count)
	}
	return OutcomeUncertain, nil, time.Time{}, e.textVerifyError(op, verify.genericReason(), verify.count)
}

// focusTextRef binds a ref against the frame that authorized its focus point.
func (e *Engine) focusTextRef(work *workState, op *operationState, session *sessionState,
	fresh *device.Capture, want *device.RawNode, tapX, tapY int) (textBinding, time.Time, *protocol.APIError) {
	return e.focusTextWithPointGuard(work, op, session, fresh, tapX, tapY, true, want,
		func(afterTap *device.Capture) (textBinding, bool) {
			return bindFocusedText(fresh, afterTap, want, fresh.Foreground, tapX, tapY)
		})
}

// focusTextPoint requires a unique safe focused field covering the authorized point.
func (e *Engine) focusTextPoint(work *workState, op *operationState, session *sessionState,
	fresh *device.Capture, editor *device.RawNode, tapX, tapY int) (textBinding, time.Time, *protocol.APIError) {
	return e.focusTextWithPointGuard(work, op, session, fresh, tapX, tapY, false, editor,
		func(afterTap *device.Capture) (textBinding, bool) {
			raw, ok := bindFocusedTextAtPoint(afterTap, nil, tapX, tapY)
			if !ok || raw.DisplayID != fresh.Display.ID || !freshTextTargetSafe(raw) {
				return textBinding{}, false
			}
			known, present, id, windowErr := coordinateWindow(fresh, tapX, tapY)
			if windowErr != nil || known && (!present || !raw.HasWindowID || raw.WindowID != id) {
				return textBinding{}, false
			}
			return textBinding{raw: raw, mode: textPoint, capture: afterTap}, true
		})
}

func (e *Engine) focusTextWithPointGuard(work *workState, op *operationState, session *sessionState,
	fresh *device.Capture, tapX, tapY int, isRef bool, editor *device.RawNode,
	bind func(*device.Capture) (textBinding, bool)) (bound textBinding, focusTapEndedAt time.Time, apiErr *protocol.APIError) {
	if !e.setTextStage(work, op, textStageFocus) {
		return textBinding{}, time.Time{}, e.focusTextStopped(op)
	}
	if apiErr := e.beginUIDispatchStage(work, "tap", "focus"); apiErr != nil {
		return textBinding{}, time.Time{}, e.focusTextBeginError(op, apiErr)
	}
	receipt, tapErr := e.dev.Tap(work.Ctx, session.Display.ID, tapX, tapY)
	focusTapEndedAt = time.Now()
	e.recordUIReceipt(work, receipt)
	e.commitTextReceipt(work, op, "focus", receipt, tapErr)
	if receipt == device.DispatchNotDispatched {
		return textBinding{}, time.Time{}, e.textError(op, 503, protocol.CodeDeviceUnavailable,
			"输入未派发", textStageFocus, textReasonFocusNotSent,
			e.textFailureOutcome(op), nil)
	}
	if tapErr != nil || receipt != device.DispatchTerminated {
		return textBinding{}, time.Time{}, e.textError(op, 504, protocol.CodeActionUnknown,
			"聚焦点击已派发但结果超时未确认，未写入文字；请查 status(P) 或按 recovery 核验现场，勿盲目重写", textStageFocus, textReasonFocusUnconfirmed,
			OutcomeUncertain, nil)
	}

	started := time.Now()
	attempt := 1
	defer func() {
		e.logTextFocus(op.ID, bound.mode, attempt, time.Since(started), apiErr)
	}()
	var deadline time.Time
	for {
		if e.workRevoked(work) || work.Ctx.Err() != nil {
			return textBinding{}, focusTapEndedAt, e.focusTextAuthorityError(op, work)
		}
		afterTap, captureErr := e.dev.Capture(work.Ctx, session.Display)
		if e.workRevoked(work) || work.Ctx.Err() != nil {
			return textBinding{}, focusTapEndedAt, e.focusTextAuthorityError(op, work)
		}
		if captureErr != nil || !textSubmitCaptureTrusted(&afterTap, session.Display) ||
			!e.textSubmitDisplayCurrent(work, session.Display) {
			break
		}
		if !sameTextTaskContext(fresh.Foreground, afterTap.Foreground) {
			break
		}
		if _, topologyErr := validateTapRawTopology(&afterTap); topologyErr != nil {
			break
		}
		if err := prepareCaptureTap(work.Ctx, &afterTap); err != nil {
			if e.workRevoked(work) || work.Ctx.Err() != nil {
				return textBinding{}, focusTapEndedAt, e.focusTextAuthorityError(op, work)
			}
			break
		}
		binding, ok := bind(&afterTap)
		if !ok && !isRef {
			// Only an unresolved coordinate whose own tap point is already
			// covered by a focused editable field is a failed identity/safety
			// proof. A focused editor elsewhere on a mixed page must not stop
			// the bounded focus poll.
			focusedAtPoint := false
			for i := range afterTap.Nodes {
				if i%64 == 0 && (work.Ctx.Err() != nil || e.workRevoked(work)) {
					return textBinding{}, focusTapEndedAt, e.focusTextAuthorityError(op, work)
				}
				n := &afterTap.Nodes[i]
				if n.DisplayID == fresh.Display.ID && n.Editable && n.HasFocused && n.Focused &&
					n.Bounds.Contains(tapX, tapY) {
					focusedAtPoint = true
					break
				}
			}
			if focusedAtPoint {
				break
			}
		}
		// Only pending focus may be polled. Never revive a lost source.
		if !ok && editor != nil && editor.TextSource != "" {
			candidate := continuedTextSource(fresh, &afterTap, editor)
			if candidate == nil {
				break
			}
		}
		if ok && binding.raw.TextSource != "" && (editor == nil || editor.TextSource == "") &&
			(!sameTextTaskContext(fresh.Foreground, afterTap.Foreground) ||
				uniqueTextSource(&afterTap, binding.raw) != binding.raw) {
			break
		}
		// Poll only while the original focus binder is unresolved. Once it
		// identifies a field, an identity mismatch is final on this same read.
		mismatch := ok && !isRef && editor != nil && !samePointEditor(work.Ctx,
			func() bool { return e.workRevoked(work) }, fresh, &afterTap, editor, binding.raw, tapX, tapY)
		if e.workRevoked(work) || work.Ctx.Err() != nil {
			return textBinding{}, focusTapEndedAt, e.focusTextAuthorityError(op, work)
		}
		if mismatch {
			break
		}
		if ok {
			return binding, focusTapEndedAt, nil
		}
		if attempt == 1 {
			// The first capture does not consume the retry window.
			deadline = time.Now().Add(textFocusRecheckMaxElapsed)
		}
		remaining := time.Until(deadline)
		if attempt >= textFocusMaxAttempts || attempt > len(textFocusPollDelays) || remaining <= 0 {
			break
		}
		if !pauseInterruptible(work.Ctx, min(textFocusPollDelays[attempt-1], remaining)) ||
			e.workRevoked(work) || work.Ctx.Err() != nil {
			return textBinding{}, focusTapEndedAt, e.focusTextAuthorityError(op, work)
		}
		if time.Until(deadline) <= 0 {
			break
		}
		attempt++
	}
	return textBinding{}, focusTapEndedAt, e.textError(op, 409, protocol.CodeTextTargetUnknown,
		"聚焦点击已派发但未确认焦点，未写入文字；若已返回新 ready O 请直接读新页，否则按 recovery 核验现场", textStageFocus, textReasonFocusUnconfirmed,
		OutcomeUncertain, nil)
}

func (e *Engine) focusTextStopped(op *operationState) *protocol.APIError {
	return e.textError(op, 409, protocol.CodeStopped,
		"原工作已撤销", textStageFocus, textReasonAuthorizationRevoked, OutcomeUncertain, nil)
}

// focusTextAuthorityError distinguishes a live session whose own work budget
// expired from a revocation during the focus poll.
func (e *Engine) focusTextAuthorityError(op *operationState, work *workState) *protocol.APIError {
	e.mu.Lock()
	revoked, deadline := e.textDeliveryAuthorityLocked(work, time.Now())
	e.mu.Unlock()
	if deadline && !revoked {
		return e.textError(op, 409, protocol.CodeTextResultUnknown, "文字写入结果无法确认",
			textStageFocus, textReasonDeadlineExceeded, OutcomeUncertain, nil)
	}
	return e.focusTextStopped(op)
}

func (e *Engine) focusTextBeginError(op *operationState, apiErr *protocol.APIError) *protocol.APIError {
	if apiErr.Code == protocol.CodeStopped {
		return e.textError(op, 409, protocol.CodeStopped,
			"输入未派发：原工作已撤销", textStageFocus, textReasonAuthorizationRevoked,
			e.textFailureOutcome(op), nil)
	}
	return e.textError(op, 503, protocol.CodeDeviceUnavailable,
		"输入未派发", textStageFocus, textReasonFocusNotSent,
		e.textFailureOutcome(op), nil)
}

func actionUncertain() *protocol.APIError {
	return &protocol.APIError{
		Code: protocol.CodeActionUnknown, Message: "输入已派发，但完成结果无法确认",
		HTTPStatus: 504, Outcome: OutcomeUncertain,
	}
}

func staticTextError(reason string) *protocol.APIError {
	message := "文字操作需要可确认的真实输入对象"
	if reason == textReasonTargetProtected {
		message = "无法确认该输入对象不受保护"
	}
	return &protocol.APIError{
		Code: protocol.CodeTextTargetUnknown, Message: message,
		HTTPStatus: 422, Outcome: OutcomeNotExecuted,
		Details: map[string]any{
			"stage":  textStageTarget,
			"reason": reason,
			"dispatch": map[string]any{
				"focus":  textDispatchNotAttempted,
				"write":  textDispatchNotAttempted,
				"submit": textDispatchNotAttempted,
			},
		},
	}
}

// textDetails builds the fixed core detail group from the frozen dispatch
// facts without changing the error or operation state.
func (e *Engine) textDetails(op *operationState, stage, reason string, count *int) map[string]any {
	e.mu.Lock()
	dispatch := textDispatchSnapshotLocked(op)
	e.mu.Unlock()
	details := map[string]any{
		"stage":    stage,
		"reason":   reason,
		"dispatch": dispatch,
	}
	if count != nil {
		details["candidate_count"] = *count
	}
	return details
}

type textBindingMode string

const (
	textExact        textBindingMode = "exact"
	textNear         textBindingMode = "near"
	textShifted      textBindingMode = "shifted"
	textExpanded     textBindingMode = "expanded"
	textParentAnchor textBindingMode = "parent_anchor"
	textPoint        textBindingMode = "point"
)

type textBinding struct {
	raw           *device.RawNode
	mode          textBindingMode
	focusConflict bool
	anchor        optionalString
	anchorKind    string
	// capture is the complete pre-write frame that owns raw. The write-after
	// rebind needs both frames to prove anchor uniqueness; a raw pointer alone
	// cannot answer how many same-anchor fields the pre-write frame had.
	capture *device.Capture
}

func textCandidateSafe(node *device.RawNode) bool {
	return node != nil && node.Visible &&
		node.HasFocused && node.Focused && node.Editable &&
		node.HasEnabled && node.Enabled &&
		node.HasPassword && !node.Password
}

func stableTextAnchor(raw *device.RawNode) (string, optionalString, bool) {
	if raw == nil {
		return "", optionalString{}, false
	}
	if raw.ResourceSet && raw.ResourceID != "" {
		return "resource", optionalString{set: true, value: raw.ResourceID}, true
	}
	if raw.DescSet && raw.Description != "" {
		return "description", optionalString{set: true, value: raw.Description}, true
	}
	return "", optionalString{}, false
}

func anchorCount(capture *device.Capture, want *device.RawNode,
	kind string, anchor optionalString) int {
	if capture == nil || want == nil || capture.Display.ID != want.DisplayID {
		return 0
	}
	count := 0
	for i := range capture.Nodes {
		node := &capture.Nodes[i]
		if node.DisplayID != want.DisplayID || !node.Editable ||
			node.Package != want.Package || node.ClassName != want.ClassName {
			continue
		}
		gotKind, gotAnchor, ok := stableTextAnchor(node)
		if ok && gotKind == kind && gotAnchor == anchor {
			count++
		}
	}
	return count
}

// sameTextSourcePresence deliberately omits Text/value: a successful set
// changes that value, and readback still has to identify the same source field.
func sameTextSourcePresence(want, node *device.RawNode) bool {
	if want == nil || node == nil ||
		want.Package != node.Package || want.ClassName != node.ClassName {
		return false
	}
	if want.ResourceSet != node.ResourceSet ||
		(want.ResourceSet && want.ResourceID != node.ResourceID) {
		return false
	}
	if want.DescSet != node.DescSet ||
		(want.DescSet && want.Description != node.Description) {
		return false
	}
	return true
}

func noAnchorNearCount(capture *device.Capture, want *device.RawNode,
	tapX, tapY int) int {
	if capture == nil || want == nil || capture.Display.ID != want.DisplayID {
		return 0
	}
	count := 0
	for i := range capture.Nodes {
		node := &capture.Nodes[i]
		if node.DisplayID != want.DisplayID || !node.Editable ||
			!sameTextSourcePresence(want, node) {
			continue
		}
		if node.Bounds.Contains(tapX, tapY) &&
			overlapRatio(node.Bounds, want.Bounds) >= 0.8 {
			count++
		}
	}
	return count
}

func sameHorizontalBand(a, b device.Rect) bool {
	if a.Width() <= 0 || b.Width() <= 0 || a.Height() <= 0 || b.Height() <= 0 {
		return false
	}
	tolX := max(8, max(a.Width(), b.Width())/50)
	return absInt(a.Left-b.Left) <= tolX &&
		absInt(a.Right-b.Right) <= tolX &&
		absInt(a.Width()-b.Width()) <= max(8, max(a.Width(), b.Width())/5) &&
		absInt(a.Height()-b.Height()) <= max(8, max(a.Height(), b.Height())/5)
}

func sameTextTaskContext(expected, fresh device.Foreground) bool {
	return foregroundMatches(expected, fresh) == nil &&
		expected.State == device.ForegroundPresent &&
		fresh.State == device.ForegroundPresent &&
		expected.TaskID != nil && fresh.TaskID != nil &&
		*expected.TaskID == *fresh.TaskID
}

// bindFocusedText counts identity matches before filtering for focus, so focus
// alone cannot disambiguate fields with the same source identity.
func bindFocusedText(original, fresh *device.Capture, want *device.RawNode,
	expected device.Foreground, tapX, tapY int) (textBinding, bool) {
	if original == nil || fresh == nil || !freshTextTargetSafe(want) ||
		original.Display.ID != fresh.Display.ID || want.DisplayID != fresh.Display.ID ||
		!sameTextTaskContext(expected, fresh.Foreground) {
		return textBinding{}, false
	}
	if want.TextSource != "" {
		node := continuedTextSource(original, fresh, want)
		if !textCandidateSafe(node) {
			return textBinding{}, false
		}
		return textBinding{raw: node, mode: textExact, capture: fresh}, true
	}
	kind, anchor, hasAnchor := stableTextAnchor(want)
	near := func(node *device.RawNode) bool {
		return node.Bounds.Contains(tapX, tapY) && overlapRatio(node.Bounds, want.Bounds) >= 0.8
	}
	if hasAnchor {
		if anchorCount(original, want, kind, anchor) != 1 || anchorCount(fresh, want, kind, anchor) != 1 {
			return textBinding{}, false
		}
		for i := range fresh.Nodes {
			node := &fresh.Nodes[i]
			if node.DisplayID != want.DisplayID || !textCandidateSafe(node) ||
				!sameTextSourcePresence(want, node) {
				continue
			}
			gotKind, gotAnchor, ok := stableTextAnchor(node)
			if !ok || gotKind != kind || gotAnchor != anchor {
				continue
			}
			// The pre-focus count proves this is the only anchor match.
			binding := textBinding{raw: node, anchor: anchor, anchorKind: kind, capture: fresh}
			switch {
			case want.Bounds == node.Bounds:
				binding.mode = textExact
			case near(node):
				return textBinding{raw: node, mode: textNear, capture: fresh}, true
			case sameHorizontalBand(want.Bounds, node.Bounds):
				binding.mode = textShifted
			case rectValidOnScreen(node.Bounds, fresh.Display.Bounds()) && expandedTextGeometry(want.Bounds, node.Bounds):
				binding.mode = textExpanded
			default:
				return textBinding{}, false
			}
			return binding, true
		}
		return textBinding{}, false
	}

	if noAnchorNearCount(original, want, tapX, tapY) != 1 {
		return textBinding{}, false
	}
	freshNear := noAnchorNearCount(fresh, want, tapX, tapY)
	if freshNear > 1 {
		return textBinding{}, false
	}
	if freshNear == 1 {
		for i := range fresh.Nodes {
			node := &fresh.Nodes[i]
			if node.DisplayID == want.DisplayID && textCandidateSafe(node) &&
				sameTextSourcePresence(want, node) && near(node) {
				return textBinding{raw: node, mode: textNear, capture: fresh}, true
			}
		}
	}
	// The no-tap path passes a fresh node with a different original frame.
	if wantIdx := indexOf(original, want); wantIdx >= 0 {
		return bindFocusedTextByParentAnchor(original, fresh, wantIdx, want)
	}
	return textBinding{}, false
}

// bindFocusedTextAtPoint preserves the coordinate-text path: no ref anchor
// exists, so shifted is never enabled and only a unique safe focused field
// covering the authorized point can bind.
func bindFocusedTextAtPoint(capture *device.Capture, want *device.RawNode,
	tapX, tapY int) (*device.RawNode, bool) {
	if capture == nil {
		return nil, false
	}
	var strong []*device.RawNode
	var weak []*device.RawNode
	for i := range capture.Nodes {
		node := &capture.Nodes[i]
		if node.DisplayID != capture.Display.ID || !node.Visible || !node.HasFocused || !node.Focused || !node.Editable {
			continue
		}
		if !node.HasEnabled || !node.Enabled {
			continue
		}
		if !node.HasPassword || node.Password {
			continue
		}
		if want != nil && want.Package != "" && node.Package != want.Package {
			continue
		}
		if want != nil && want.ResourceID != "" && node.ResourceID == want.ResourceID &&
			node.ClassName == want.ClassName && node.Description == want.Description {
			strong = append(strong, node)
			continue
		}
		if node.Bounds.Empty() || !node.Bounds.Contains(tapX, tapY) {
			continue
		}
		if want != nil && overlapRatio(node.Bounds, want.Bounds) >= 0.8 {
			weak = append(weak, node)
			continue
		}
		if want == nil {
			weak = append(weak, node)
		}
	}
	if len(strong) == 1 {
		return strong[0], true
	}
	if len(strong) == 0 && len(weak) == 1 {
		if node := weak[0]; node.TextSource != "" && uniqueTextSource(capture, node) != node {
			return nil, false
		}
		return weak[0], true
	}
	return nil, false
}

func overlapRatio(a, b device.Rect) float64 {
	intersection := a.Intersect(b)
	if intersection.Empty() {
		return 0
	}
	smaller := a.Width() * a.Height()
	if other := b.Width() * b.Height(); other < smaller {
		smaller = other
	}
	if smaller <= 0 {
		return 0
	}
	return float64(intersection.Width()*intersection.Height()) / float64(smaller)
}

func textTargetOf(node *device.RawNode, display device.Display) device.TextTarget {
	target := device.TextTarget{
		DisplayID: display.ID, Package: node.Package, ResourceID: node.ResourceID,
		ClassName: node.ClassName, Description: node.Description,
		Bounds: node.Bounds, Width: display.Width, Height: display.Height,
	}
	if node.TextSource != "" {
		target.Source, target.WindowID = node.TextSource, node.WindowID
	}
	return target
}

// rawIdentity and identityOf live in identity.go: live revalidation and the
// settle criterion must share exactly one identity function.

func lineageOf(capture *device.Capture, index int) []rawIdentity {
	if capture == nil || index < 0 || index >= len(capture.Nodes) {
		return nil
	}
	var lineage []rawIdentity
	visited := make(map[int]struct{})
	visited[index] = struct{}{}
	for parent := capture.Nodes[index].Parent; parent >= 0 && parent < len(capture.Nodes); parent = capture.Nodes[parent].Parent {
		if _, seen := visited[parent]; seen {
			break
		}
		visited[parent] = struct{}{}
		lineage = append(lineage, identityOf(&capture.Nodes[parent]))
	}
	return lineage
}

func sameLineage(a, b []rawIdentity) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// matchFreshNode finds exactly one fresh node with identical content identity
// and identical ancestry. Ambiguity is a rejection, never a guess.
func matchFreshNode(fresh *device.Capture, original *device.Capture, raw *device.RawNode) (*device.RawNode, bool) {
	originalIndex := -1
	for i := range original.Nodes {
		if &original.Nodes[i] == raw {
			originalIndex = i
			break
		}
	}
	if originalIndex < 0 {
		return nil, false
	}
	want := identityOf(raw)
	wantLineage := lineageOf(original, originalIndex)
	var found *device.RawNode
	for i := range fresh.Nodes {
		node := &fresh.Nodes[i]
		if identityOf(node) != want {
			continue
		}
		if !sameLineage(lineageOf(fresh, i), wantLineage) {
			continue
		}
		if found != nil {
			return nil, false
		}
		found = node
	}
	return found, found != nil
}

func sourceNode(obs *observationState, ref string) *device.RawNode {
	if obs == nil || obs.Projection == nil || obs.Projection.Capture == nil {
		return nil
	}
	index, ok := obs.Projection.Source[ref]
	if !ok || index < 0 || index >= len(obs.Projection.Capture.Nodes) {
		return nil
	}
	return &obs.Projection.Capture.Nodes[index]
}

func findPublicNode(root *protocol.Node, ref string) *protocol.Node {
	if root == nil {
		return nil
	}
	if root.Ref == ref {
		return root
	}
	for _, child := range root.Children {
		if found := findPublicNode(child, ref); found != nil {
			return found
		}
	}
	return nil
}

func hasAction(node *protocol.Node, action protocol.Action) bool {
	for _, candidate := range node.Actions {
		if candidate == action {
			return true
		}
	}
	return false
}

func inScreen(x, y int, screen device.Display) bool {
	return x >= 0 && y >= 0 && x < screen.Width && y < screen.Height
}
