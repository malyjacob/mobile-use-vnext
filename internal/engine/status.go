package engine

import (
	"context"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Status is a read-only immediate report. It never captures a tree, renews a
// lease for self queries, acknowledges a baseline or changes input authority.
func (e *Engine) Status(agent, reference string) (*protocol.Result, *protocol.APIError) {
	req := &protocol.StatusRequest{Reference: reference, HasRef: reference != ""}
	return e.StatusWithRequest(context.Background(), agent, req)
}

// StatusWithRequest supports immediate (wait_ms=0) and bounded wait_ms status
// queries. The bounded wait loop lives in status_wait.go.
func (e *Engine) StatusWithRequest(ctx context.Context, agent string, req *protocol.StatusRequest) (*protocol.Result, *protocol.APIError) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req == nil {
		req = &protocol.StatusRequest{}
	}
	if req.WaitMS < 0 || req.WaitMS > protocol.MaxStatusWaitMS {
		return nil, protocol.Invalid("wait_ms 超出允许范围").WithDetail("limit_ms", protocol.MaxStatusWaitMS)
	}
	reference := req.Reference
	if reference != "" && !strings.HasPrefix(reference, "O") && !strings.HasPrefix(reference, "P") {
		return nil, protocol.Invalid("reference 类型无效")
	}
	if req.WaitMS > 0 && strings.HasPrefix(reference, "O") {
		return nil, protocol.Invalid("观察引用不允许正 wait_ms")
	}
	if req.WaitMS > 0 {
		return e.statusWait(ctx, agent, req)
	}

	now := statusNow()
	e.mu.Lock()
	defer e.mu.Unlock()
	if reference == "" {
		return e.statusSelfLocked(agent, now, statusWaitMeta{}, false), nil
	}
	kind, obs, op := e.findReferenceLocked(reference)
	switch kind {
	case "O":
		return e.statusObservationLocked(agent, reference, obs, now)
	case "P":
		return e.statusOperationLocked(agent, reference, op, now, statusWaitMeta{}, false)
	default:
		return nil, protocol.Invalid("reference 类型无效")
	}
}

func (e *Engine) statusSelfLocked(agent string, now time.Time, waitMeta statusWaitMeta, stopObserved bool) *protocol.Result {
	canStart, reason := e.canStartLocked(now)
	result := &protocol.Result{CanStart: &canStart}
	if !canStart {
		result.BlockingCode = reason
	}
	session := e.latestSessionForAgentLocked(agent)
	var cleanup *cleanupState
	if session != nil {
		result.IncludeSession = true
		result.Session = e.sessionViewLocked(session)
		result.StartOperation = session.Origin
		cleanup = e.cleanupForSessionLocked(session)
		result.Cleanup = cleanupViewOf(cleanup)
	}
	f := recoveryFacts{
		Tool:                "status",
		ViaStatus:           true,
		StatusView:          "self",
		StatusWaited:        waitMeta.Waited,
		StatusWaitMS:        waitMeta.WaitMS,
		StatusElapsed:       waitMeta.Elapsed,
		StatusWaitExhausted: waitMeta.Exhausted,
		StatusChanged:       waitMeta.Changed,
	}
	e.fillLiveFactsLocked(&f, agent, now)
	if stopObserved {
		f.LiveUserStop = true
	}
	if cleanup != nil {
		f.CleanupState = cleanup.State
	}
	result.Recovery = planRecovery(f)
	return result
}

func (e *Engine) latestSessionForAgentLocked(agent string) *sessionState {
	if e.session != nil && e.session.Agent == agent {
		return e.session
	}
	var latest *sessionState
	for _, retired := range e.retired {
		if retired == nil || retired.session == nil || retired.session.Agent != agent {
			continue
		}
		if latest == nil || retired.session.EndedAt.After(latest.EndedAt) {
			latest = retired.session
		}
	}
	if e.lastSession != nil && e.lastSession.Agent == agent &&
		(latest == nil || e.lastSession.EndedAt.After(latest.EndedAt)) {
		latest = e.lastSession
	}
	return latest
}

func (e *Engine) statusOperationLocked(agent, reference string,
	op *operationState, now time.Time, waitMeta statusWaitMeta, stopObserved bool) (*protocol.Result, *protocol.APIError) {
	if op != nil && op.Agent == agent && op.SessionOrigin != "" {
		// Only an explicit P that still resolves to this caller's current live
		// session renews; an unknown, closed, foreign or ended record is a read.
		e.renewCurrentSessionLocked(e.sessionByOriginLocked(op.SessionOrigin), now)
	}
	return e.statusOperationNoRenewLocked(agent, reference, op, now, waitMeta, stopObserved)
}

func (e *Engine) statusOperationNoRenewLocked(agent, reference string,
	op *operationState, now time.Time, waitMeta statusWaitMeta, stopObserved bool) (*protocol.Result, *protocol.APIError) {
	if op == nil {
		if _, closed := e.closed[reference]; closed && e.closedKnown[reference] {
			closedFlag := true
			res := &protocol.Result{
				OperationID: reference, OperationState: OperationFinished,
				Outcome: OutcomeNotExecuted, Phase: "closed_before_admission",
				RequestClosed:  &closedFlag,
				IncludeSession: true, Session: nil,
			}
			f := recoveryFacts{
				Tool:                     "status",
				ViaStatus:                true,
				StatusView:               "operation",
				Replay:                   true,
				StatusWaited:             waitMeta.Waited,
				StatusWaitMS:             waitMeta.WaitMS,
				StatusElapsed:            waitMeta.Elapsed,
				StatusWaitExhausted:      waitMeta.Exhausted,
				StatusChanged:            waitMeta.Changed,
				OpID:                     reference,
				OpState:                  OperationFinished,
				Outcome:                  OutcomeNotExecuted,
				Phase:                    "closed_before_admission",
				RequestClosed:            true,
				RequestClosedNotAdmitted: true,
			}
			e.fillLiveFactsLocked(&f, agent, now)
			if stopObserved {
				f.OrigSessionStop = true
			}
			res.Recovery = planRecovery(f)
			return res, nil
		}
		apiErr := protocol.NewError(409, protocol.CodeOperationUnknown, "原操作不可用")
		f := recoveryFacts{
			Tool:                "status",
			ViaStatus:           true,
			StatusView:          "operation",
			Replay:              true,
			StatusWaited:        waitMeta.Waited,
			StatusWaitMS:        waitMeta.WaitMS,
			StatusElapsed:       waitMeta.Elapsed,
			StatusWaitExhausted: waitMeta.Exhausted,
			StatusChanged:       waitMeta.Changed,
			OpID:                reference,
			OpFound:             false,
			ErrorCode:           apiErr.Code,
		}
		e.fillLiveFactsLocked(&f, agent, now)
		if stopObserved {
			f.OrigSessionStop = true
		}
		return &protocol.Result{Error: apiErr.Public(), HTTPStatus: 409, Recovery: planRecovery(f)}, nil
	}
	if op.Agent != agent {
		apiErr := protocol.NewError(409, protocol.CodeOperationNotFound, "原操作不可用")
		f := recoveryFacts{
			Tool:                "status",
			ViaStatus:           true,
			StatusView:          "operation",
			Replay:              true,
			StatusWaited:        waitMeta.Waited,
			StatusWaitMS:        waitMeta.WaitMS,
			StatusElapsed:       waitMeta.Elapsed,
			StatusWaitExhausted: waitMeta.Exhausted,
			StatusChanged:       waitMeta.Changed,
			OpID:                reference,
			OpFound:             false,
			ErrorCode:           apiErr.Code,
		}
		e.fillLiveFactsLocked(&f, agent, now)
		return &protocol.Result{Error: apiErr.Public(), HTTPStatus: 409, Recovery: planRecovery(f)}, nil
	}
	result := e.operationViewLocked(op)
	result.OperationID = reference
	if op.Error != nil && op.Error.Code == protocol.CodeOperationUnknown &&
		op.Phase == "reference_unknown" {
		closedFlag := true
		result.RequestClosed = &closedFlag
	}
	if op.State == OperationRunning {
		result.Phase = op.Phase
	} else {
		sessionEnded := result.Session != nil && result.Session.State == SessionEnded
		cleanup := e.cleanupForOriginLocked(op.SessionOrigin)
		refusedBorrowed := op.Error != nil && op.Error.Code == protocol.CodeEndBorrowed
		if !refusedBorrowed && (op.Kind == "end" || sessionEnded) {
			result.Cleanup = cleanupViewOf(cleanup)
		}
	}
	f := e.snapshotOperationFactsLocked(op, result, now, true, true, waitMeta)
	if stopObserved {
		f.OrigSessionStop = true
	}
	result.Recovery = planRecovery(f)
	return result, nil
}

func (e *Engine) statusObservationLocked(agent, reference string,
	obs *observationState, now time.Time) (*protocol.Result, *protocol.APIError) {
	if obs == nil || obs.Agent != agent {
		apiErr := protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
		f := recoveryFacts{
			Tool:       "status",
			ViaStatus:  true,
			StatusView: "observation",
			ObsFound:   false,
			ErrorCode:  apiErr.Code,
		}
		e.fillLiveFactsLocked(&f, agent, now)
		return &protocol.Result{Error: apiErr.Public(), HTTPStatus: 409, Recovery: planRecovery(f)}, nil
	}
	// An explicit O renews only the caller's current live session that still
	// owns this record. The observation's own input deadline never moves.
	e.renewCurrentSessionLocked(e.sessionByEpochLocked(obs.SessionEpoch), now)
	state := obs.Status
	if state == ObservationReady && now.After(obs.ActionableUntil) {
		obs.Status = ObservationExpired
		state = ObservationExpired
	}
	result := &protocol.Result{ObservationState: state, TargetReference: reference}
	session := e.sessionByEpochLocked(obs.SessionEpoch)
	if session != nil {
		result.IncludeSession = true
		result.Session = e.sessionViewLocked(session)
	}
	if session == nil && obs.SessionSnapshot != nil {
		copy := *obs.SessionSnapshot
		result.IncludeSession = true
		result.Session = &copy
		result.Cleanup = cloneCleanupSnapshot(obs.CleanupSnapshot)
	}
	cleanup := e.cleanupForSessionLocked(session)
	if session != nil && session.State == SessionEnded {
		result.Cleanup = cleanupViewOf(cleanup)
	}
	switch {
	case session == nil || session.State == SessionEnded:
		result.InputState = protocol.InputStateRevoked
	case state == ObservationReady && now.Before(obs.ActionableUntil):
		result.InputState = protocol.InputStateEffective
	case state == ObservationReady:
		result.InputState = protocol.InputStateExpired
	case state == ObservationExpired:
		result.InputState = protocol.InputStateExpired
	case state == ObservationClaimed:
		result.InputState = protocol.InputStateClaimed
	default:
		result.InputState = protocol.InputStateRetired
	}
	f := recoveryFacts{
		Tool:       "status",
		ViaStatus:  true,
		StatusView: "observation",
		ObsFound:   true,
		ObsState:   result.InputState,
	}
	e.fillLiveFactsLocked(&f, agent, now)
	f.ClaimingOpID = e.claimingRunningOpLocked(agent, reference)
	if session != nil {
		f.ObsSessionActive = !e.shuttingDown && session == e.session && session.State == SessionActive &&
			session.Agent == agent && e.liveSessionBeforeDeadlineLocked(session, now) &&
			session.AppInstanceID == e.app.InstanceID &&
			session.Mode == e.app.Mode && session.ModeGeneration == e.app.ModeGeneration
		f.ObsSessionEnded = session.State == SessionEnded
		f.ObsSessionReason = session.Reason
		f.ObsSessionStop = session.StoppedByUser || isUserStopReason(session.Reason)
		if !f.ObsSessionStop && session == e.session && session.State != SessionEnded &&
			session.AppInstanceID == e.app.InstanceID &&
			(session.Mode != e.app.Mode || session.ModeGeneration != e.app.ModeGeneration) {
			f.ObsSessionStop = true
		}
		if cleanup != nil && cleanup.State == protocol.CleanupPending {
			f.ObsCleanupPending = true
			f.ObsCleanupOpID = e.resolvableCleanupOpLocked(session, agent, "")
		}
		if f.ObsSessionActive {
			f.ObserveTargetP = e.resolvableSessionOpLocked(session, agent, "")
		}
	} else if obs.SessionSnapshot != nil {
		f.ObsSessionEnded = obs.SessionSnapshot.State == SessionEnded
		f.ObsSessionReason = obs.SessionSnapshot.Reason
		f.ObsSessionStop = isUserStopReason(obs.SessionSnapshot.Reason)
	}
	if f.LiveUserStop && session != nil && session == e.session {
		f.ObsSessionStop = true
	}
	result.Recovery = planRecovery(f)
	return result, nil
}
