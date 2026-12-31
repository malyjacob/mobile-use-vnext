package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func cloneAutoRecovery(recovery *protocol.AutoRecoveryView) *protocol.AutoRecoveryView {
	if recovery == nil {
		return nil
	}
	copy := *recovery
	return &copy
}

func actOriginalRef(operation *protocol.Operation) string {
	if operation.Target != nil && operation.Target.UseRef {
		return operation.Target.Ref
	}
	return ""
}

func hasActRevalidationDetails(kind string) bool {
	switch kind {
	case "tap", "long_press", "text", "scroll":
		return true
	}
	return false
}

func (e *Engine) actRevalidationAuthorizedLocked(work *workState, op *operationState,
	obs *observationState, now time.Time) bool {
	return op.State == OperationRunning && e.work == work && e.workAuthorizedLocked(work, now) &&
		work.Ctx.Err() == nil && (work.Deadline.IsZero() || now.Before(work.Deadline)) &&
		e.session.Display.ID == obs.DisplayID && e.session.Display.Generation == obs.DisplayGeneration
}

func (e *Engine) actRevalidationAuthorized(work *workState, op *operationState, obs *observationState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.actRevalidationAuthorizedLocked(work, op, obs, time.Now())
}

// commitActDispatch saves the recovery fact at the same boundary that admits
// the dispatch phase. Individual primitives still pass their own dispatch gates.
func (e *Engine) commitActDispatch(work *workState, op *operationState, obs *observationState,
	recovery *protocol.AutoRecoveryView) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.actRevalidationAuthorizedLocked(work, op, obs, time.Now()) {
		return false
	}
	op.Phase = "dispatch"
	op.AutoRecovery = cloneAutoRecovery(recovery)
	return true
}

type recoveryAttemptLog struct {
	strategy string
	attempt  int
	outcome  string
	reason   string
}

func apiErrReason(apiErr *protocol.APIError, fallback string) string {
	if apiErr != nil {
		if reason, ok := apiErr.Details["reason"].(string); ok && reason != "" {
			return reason
		}
	}
	return fallback
}

func recoveryFailureOutcome(apiErr *protocol.APIError) string {
	if apiErr != nil && apiErr.Code == protocol.CodeTargetChanged {
		return "rejected"
	}
	return "failed"
}

func canRebindActTarget(kind, ref, reason string, tap *tapPlan) bool {
	if ref == "" || tap == nil || tap.relaxLevel > relaxLevelL2 {
		return false
	}
	switch kind {
	case "text":
		if tap.delegateRaw != nil || tap.bubbleAncestorRaw != nil || tap.colocatedRaw != nil {
			return false
		}
		return reason == targetChangedReasonTargetMissing || reason == targetChangedReasonLineageChanged
	case "tap", "long_press":
		switch {
		case tap.colocatedRaw != nil:
			return false
		case tap.bubbleAncestorRaw != nil:
			return reason == targetChangedReasonTargetMissing ||
				reason == targetChangedReasonLineageChanged ||
				reason == targetChangedReasonChildChanged
		default:
			return reason == targetChangedReasonTargetMissing ||
				reason == targetChangedReasonLineageChanged
		}
	}
	return false
}

func (e *Engine) rebindActTarget(work *workState, op *operationState, obs *observationState,
	fresh *device.Capture, tap *tapPlan, kind, ref, reason string) (actRebindDecision, *protocol.APIError) {
	if fresh == nil {
		return actRebindDecision{}, nil
	}
	originalDisplay := obs.Projection.Capture.Display
	check := func() *protocol.APIError {
		if !e.actRevalidationAuthorized(work, op, obs) || fresh.Display.ID != originalDisplay.ID ||
			fresh.Display.Generation != originalDisplay.Generation {
			return stoppedActRevalidation()
		}
		return foregroundMatches(obs.Foreground, fresh.Foreground)
	}
	if apiErr := check(); apiErr != nil {
		return actRebindDecision{}, apiErr
	}
	origView, _ := collectTapPublicView(obs)
	var freshView *tapPublicView
	if work.Projector != nil {
		if preview, err := work.Projector.Preview(fresh); err == nil && preview != nil {
			freshView, _ = buildProjectionView(preview, fresh)
		}
	}
	if apiErr := check(); apiErr != nil {
		return actRebindDecision{}, apiErr
	}
	stopped := func() bool { return work.Ctx.Err() != nil || !e.actRevalidationAuthorized(work, op, obs) }
	if origView != nil {
		origView.stopped = stopped
	}
	if freshView != nil {
		freshView.stopped = stopped
	}
	decision, apiErr := planActRebind(actRebindRequest{
		Kind: kind, Reason: reason, TargetRef: ref,
		Obs: obs, OrigView: origView, OrigRaw: tap.targetRaw, OrigPlan: tap,
		Fresh: fresh, FreshView: freshView,
	})
	if boundaryErr := check(); boundaryErr != nil {
		return actRebindDecision{}, boundaryErr
	}
	return decision, apiErr
}

func (e *Engine) finishActRevalidation(work *workState, op *operationState, session *sessionState,
	obs *observationState, fresh *device.Capture, operation *protocol.Operation, tap *tapPlan,
	point *pointCheck, scroll *scrollPlan, apiErr *protocol.APIError, originalRef string) *protocol.Result {
	if !e.actRevalidationAuthorized(work, op, obs) {
		apiErr = stoppedActRevalidation()
	}
	unified := apiErr.Code == protocol.CodeTargetChanged && hasActRevalidationDetails(operation.Type)
	apiErr.Outcome = OutcomeNotExecuted
	var public *protocol.Observation
	var published *observationState
	if deliverableRejection(apiErr.Code) {
		public, published = deliverRejection(e, work, session, obs, fresh, apiErr.Code)
	}
	if public != nil {
		e.markDelivered(op)
		e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
			r.HasPublishedObs = true
			r.PublishedObsID = public.ID
		})
	} else if !e.actRevalidationAuthorized(work, op, obs) {
		apiErr = stoppedActRevalidation()
	}
	result := e.finishWithError(op, "revalidate", apiErr)
	result.Observation = public
	if unified && public != nil && published != nil {
		e.attachActRejectionDiagnostics(work.Ctx, result.Error, obs, published, operation, tap, point, scroll, originalRef)
	}
	e.projectResultRecovery(op, result)
	return result
}
