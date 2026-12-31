package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// App is the single application lifecycle entry. The kind selects exactly one
// closed branch; every branch reuses the same session, observation and work
// authority. Queries (find/list) never consume the observation and have no
// action outcome; the five mutating kinds claim one current ready observation
// and report outcome, post-observation and recovery.
func (e *Engine) App(ctx context.Context, agent, p string, req *protocol.AppRequest) (finalResult *protocol.Result, finalErr *protocol.APIError) {
	if req == nil {
		return nil, protocol.Invalid("app 请求缺失")
	}
	switch req.Kind {
	case protocol.AppKindOpen:
		if req.Reference == "" || req.Target == nil || req.Target.UseTask || req.Target.App == "" {
			return nil, protocol.Invalid("open 需要 reference 与 target.app")
		}
	case protocol.AppKindClaim, protocol.AppKindHandoff, protocol.AppKindClose:
		if req.Reference == "" || req.Target == nil {
			return nil, protocol.Invalid(req.Kind + " 需要 reference 与 target")
		}
	case protocol.AppKindKill:
		if req.Reference == "" {
			return nil, protocol.Invalid("kill 需要 reference").WithDetail("field", "reference")
		}
		target := req.Target
		if target == nil ||
			target.UseTask && (target.TaskID <= 0 || target.App != "") ||
			!target.UseTask && (target.TaskID != 0 || !protocol.ValidPackageName(target.App)) {
			return nil, protocol.Invalid("kill 需要 target.task_id 或 target.app，二选一")
		}
	}
	var (
		op        *operationState
		duplicate *protocol.Result
		apiErr    *protocol.APIError
	)
	switch req.Kind {
	case protocol.AppKindFind:
		op, duplicate, apiErr = e.registerDetachedOperationCtx(ctx, p, agent, appTool)
	case protocol.AppKindList:
		op, duplicate, apiErr = e.registerOperationCtx(ctx, p, agent, appTool)
	case protocol.AppKindOpen, protocol.AppKindClaim, protocol.AppKindHandoff,
		protocol.AppKindClose, protocol.AppKindKill:
		op, duplicate, apiErr = e.registerOperationCtx(ctx, p, agent, appTool)
	default:
		return nil, protocol.Invalid("不支持的 app kind").WithDetail("allowed_kinds", protocol.AppKinds)
	}
	if apiErr != nil {
		return nil, apiErr
	}
	if duplicate != nil {
		return duplicate, nil
	}
	e.setOperationAppKind(op, req.Kind)
	// The initial app target is known before the work position: a package or
	// task selector yields the display name from the in-memory cache only.
	switch req.Kind {
	case protocol.AppKindOpen:
		e.setControlAppTarget(op, req.Target.App)
	case protocol.AppKindClose, protocol.AppKindKill:
		if req.Target != nil && !req.Target.UseTask && req.Target.App != "" {
			e.setControlAppTarget(op, req.Target.App)
		}
	case protocol.AppKindFind:
		if req.QueryTerms != nil {
			e.updateControlActivity(op, func(activity *controlActivity) {
				activity.Target = strconv.Itoa(len(req.QueryTerms)) + " 个关键词"
			})
		} else if req.HasQuery && strings.TrimSpace(req.Query) != "" {
			e.updateControlActivity(op, func(activity *controlActivity) {
				activity.Target = clipControlText(normalizeControlText(req.Query),
					protocol.MaxControlTargetRunes)
			})
		}
	}
	defer func() {
		e.applyFrozenResult(op, &finalResult)
	}()
	switch req.Kind {
	case protocol.AppKindFind, protocol.AppKindList:
		e.setOperationReference(op, referenceKind(req.Reference), req.Reference)
		return e.appQuery(ctx, op, req)
	case protocol.AppKindOpen:
		e.setOperationReference(op, opRefO, req.Reference)
		return e.appOpen(ctx, op, req)
	}
	e.setOperationReference(op, opRefO, req.Reference)
	switch req.Kind {
	case protocol.AppKindClaim:
		return e.appClaim(ctx, op, req)
	case protocol.AppKindHandoff:
		return e.appHandoff(ctx, op, req)
	case protocol.AppKindClose:
		return e.appClose(ctx, op, req)
	case protocol.AppKindKill:
		return e.appKill(ctx, op, req)
	}
	return nil, protocol.Invalid("不支持的 app kind").WithDetail("allowed_kinds", protocol.AppKinds)
}

// setOperationAppKind records the app branch before terminal facts are available.
func (e *Engine) setOperationAppKind(op *operationState, kind string) {
	if op == nil {
		return
	}
	e.mu.Lock()
	op.AppKind = kind
	e.mu.Unlock()
}

// appStaticCheckLocked validates the active session and the current ready
// observation without claiming or dispatching anything.
func (e *Engine) appStaticCheckLocked(agent, observationID string, now time.Time) (*observationState, *sessionState, *protocol.APIError) {
	session := e.session
	if session == nil || session.State != SessionActive {
		return nil, nil, protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	}
	if !e.liveSessionBeforeDeadlineLocked(session, now) {
		return nil, nil, protocol.NewError(409, protocol.CodeSessionExpired, "原会话已过期")
	}
	obs := e.observations[observationID]
	if obs == nil || obs.Agent != agent || obs.SessionEpoch != session.Epoch {
		return nil, nil, protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
	}
	if e.current != obs {
		return nil, nil, protocol.NewError(409, protocol.CodeObservationRetired, "观察已被替换")
	}
	switch obs.Status {
	case ObservationReady:
	case ObservationClaimed:
		return nil, nil, protocol.NewError(409, protocol.CodeObservationClaimed, "观察已被消费")
	case ObservationExpired:
		return nil, nil, protocol.NewError(409, protocol.CodeObservationExpired, "观察已过期")
	default:
		return nil, nil, protocol.NewError(409, protocol.CodeObservationRetired, "观察已退役")
	}
	if now.After(obs.ActionableUntil) {
		obs.Status = ObservationExpired
		return nil, nil, protocol.NewError(409, protocol.CodeObservationExpired, "观察已过期")
	}
	return obs, session, nil
}

// appModeGuardLocked checks the display mode before any observation is claimed.
// The four window and process kinds require a virtual session.
func (e *Engine) appModeGuardLocked(session *sessionState, kind string) *protocol.APIError {
	switch kind {
	case protocol.AppKindFind, protocol.AppKindList, protocol.AppKindOpen:
		return nil
	}
	if session == nil || session.Mode != "virtual" {
		return protocol.NewError(409, protocol.CodeWindowActionPrimary,
			"主屏模式不支持该应用生命周期操作")
	}
	return nil
}

// appKindOnly builds the minimum app object a rejected or summary result may
// carry. It never invents an identity or a landing point.
func appKindOnly(kind string) *protocol.AppView {
	if kind == "" {
		return nil
	}
	return &protocol.AppView{Kind: kind}
}

// appViewWithDisplay adds one already-proven display identity.
func appViewWithDisplay(kind string, displayID int) *protocol.AppView {
	view := appKindOnly(kind)
	if view == nil {
		return nil
	}
	value := displayID
	view.DisplayID = &value
	return view
}

func appIntPtr(value int) *int {
	copy := value
	return &copy
}

func appBoolPtr(value bool) *bool {
	copy := value
	return &copy
}

func cloneAppScalar[T int | bool](value *T) *T {
	if value == nil {
		return nil
	}
	return new(*value)
}

// cloneAppSummary copies the facts of a mutating app branch and preserves their
// presence flags. Query inventories are only returned on the original call.
func cloneAppSummary(view *protocol.AppView) *protocol.AppView {
	if view == nil {
		return nil
	}
	switch view.Kind {
	case protocol.AppKindOpen, protocol.AppKindClaim, protocol.AppKindHandoff,
		protocol.AppKindClose, protocol.AppKindKill:
	default:
		return nil
	}

	cloned := &protocol.AppView{
		Kind:                view.Kind,
		DisplayID:           cloneAppScalar(view.DisplayID),
		Package:             view.Package,
		TaskID:              cloneAppScalar(view.TaskID),
		Ownership:           view.Ownership,
		Reused:              cloneAppScalar(view.Reused),
		StatePreserved:      cloneAppScalar(view.StatePreserved),
		HasStatePreserved:   view.HasStatePreserved,
		SourceDisplayID:     cloneAppScalar(view.SourceDisplayID),
		ForegroundRestore:   view.ForegroundRestore,
		Tasks:               slices.Clone(view.Tasks),
		HasTasks:            view.HasTasks,
		Complete:            cloneAppScalar(view.Complete),
		AndroidUserID:       cloneAppScalar(view.AndroidUserID),
		SourceTaskID:        cloneAppScalar(view.SourceTaskID),
		TargetTaskIDs:       slices.Clone(view.TargetTaskIDs),
		HasTargetTaskIDs:    view.HasTargetTaskIDs,
		RemainingTaskIDs:    slices.Clone(view.RemainingTaskIDs),
		HasRemainingTaskIDs: view.HasRemainingTaskIDs,
		TargetPIDs:          slices.Clone(view.TargetPIDs),
		KilledPIDs:          slices.Clone(view.KilledPIDs),
		RemainingPIDs:       slices.Clone(view.RemainingPIDs),
		HasTargetPIDs:       view.HasTargetPIDs,
		HasKilledPIDs:       view.HasKilledPIDs,
		HasRemainingPIDs:    view.HasRemainingPIDs,
		Restarted:           cloneAppScalar(view.Restarted),
		HasRestarted:        view.HasRestarted,
		PackageState:        view.PackageState,
	}
	for i := range cloned.Tasks {
		item := &cloned.Tasks[i]
		item.RecentsCleaned = cloneAppScalar(item.RecentsCleaned)
		if item.Error != nil {
			clonedError := *item.Error
			clonedError.Details = protocol.CloneErrorDetails(item.Error.Details)
			item.Error = &clonedError
		}
	}
	return cloned
}

// finishAppOperation commits the snapshot and terminal state together. A
// callback that arrives after the work was frozen cannot publish new facts.
func (e *Engine) finishAppOperation(op *operationState, outcome, phase string,
	apiErr *protocol.APIError, view *protocol.AppView) *protocol.Recovery {
	if op == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if op.State == OperationFinished {
		return e.projectFirstResponseRecoveryLocked(op, nil, time.Now())
	}
	op.App = cloneAppSummary(view)
	recovery := e.finishOperationLocked(op, outcome, phase, apiErr)
	e.logAppActionLocked(op, apiErr, view)
	return recovery
}

func (e *Engine) logAppActionLocked(op *operationState, apiErr *protocol.APIError, view *protocol.AppView) {
	if e == nil || e.log == nil || op == nil || op.AppKind == "" {
		return
	}
	level := eventlog.Info
	if apiErr != nil || op.Outcome == OutcomeUncertain {
		level = eventlog.Warn
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", op.ID),
		eventlog.Str("app_kind", op.AppKind),
	}
	if op.RequestID != "" {
		fields = append(fields, eventlog.Str("request_id", op.RequestID))
	}
	if op.Outcome != "" {
		fields = append(fields, eventlog.Str("outcome", op.Outcome))
	}
	if apiErr != nil {
		fields = append(fields, eventlog.Str("code", apiErr.Code))
	}
	if op.AppKind == protocol.AppKindFind && op.schedule.item.CacheHit != nil {
		fields = append(fields, eventlog.Bool("cache_hit", *op.schedule.item.CacheHit))
	}
	if view != nil {
		if view.Reused != nil {
			fields = append(fields, eventlog.Bool("reused", *view.Reused))
		}
		if view.TaskID != nil {
			fields = append(fields, eventlog.Int("task_id", *view.TaskID))
		}
		if view.Complete != nil {
			fields = append(fields, eventlog.Bool("complete", *view.Complete))
		}
		switch op.AppKind {
		case protocol.AppKindFind:
			if view.HasItems {
				fields = append(fields, eventlog.Int("count", len(view.Items)))
			}
		case protocol.AppKindList:
			if view.HasItems {
				fields = append(fields, eventlog.Int("count", len(view.TaskItems)))
			}
		case protocol.AppKindClose:
			if view.HasTasks {
				fields = append(fields, eventlog.Int("count", len(view.Tasks)))
			}
		case protocol.AppKindKill:
			if view.HasKilledPIDs {
				fields = append(fields, eventlog.Int("count", len(view.KilledPIDs)))
			}
		}
	}
	e.log.Event(level, "app.action", fields...)
}

// finishAppError is the single funnel of a mutating app branch that did not
// execute. The outcome must be explicit; the app object carries only the facts
// the caller had already proven.
func (e *Engine) finishAppError(op *operationState, phase string, view *protocol.AppView, apiErr *protocol.APIError) (*protocol.Result, *protocol.APIError) {
	if apiErr.Outcome == "" {
		apiErr.Outcome = OutcomeNotExecuted
	}
	if view == nil {
		view = appKindOnly(op.AppKind)
	}
	result := newResult(op)
	result.Outcome = apiErr.Outcome
	result.App = cloneAppSummary(view)
	result.Error = apiErr.Public()
	result.Recovery = e.finishAppOperation(op, apiErr.Outcome, phase, apiErr, view)
	if apiErr.Details != nil {
		if blocking, ok := apiErr.Details["blocking_operation_id"].(string); ok {
			result.BlockingOperationID = blocking
		}
	}
	return result, nil
}

// appPostObservation performs the single full, image-free observation of the
// original session display after one app action. A revoked session publishes
// nothing; a failed capture is reported without rewriting the action outcome.
func (e *Engine) appPostObservation(work *workState, op *operationState, allowSparse bool) (*protocol.Observation, string) {
	if e.detachedWorkRevoked(work) {
		return nil, ""
	}
	session := e.sessionForWork(work)
	if session == nil {
		return nil, ""
	}
	public, _, postErr := e.captureAndPublishWithOptions(work.Ctx, work, session, true, false,
		appTool+"."+op.AppKind, nil, nil, nil, allowSparse)
	if postErr != nil {
		e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
			r.ObsErrorCode = postErr.Code
		})
		return &protocol.Observation{
			Status: "failed", Missing: []string{"tree"}, Error: postErr.Public(),
		}, "post_observation_failed"
	}
	e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
		r.HasPublishedObs = true
		if public != nil {
			r.PublishedObsID = public.ID
		}
	})
	return public, "dispatch"
}

// finishAppExecuted commits one confirmed mutating action and performs exactly
// one full post observation. A post-observation failure never rewrites executed.
func (e *Engine) finishAppExecuted(work *workState, op *operationState, view *protocol.AppView) (*protocol.Result, *protocol.APIError) {
	e.noteKnownOutcome(op, OutcomeExecuted)
	result := newResult(op)
	result.Outcome = OutcomeExecuted
	result.App = cloneAppSummary(view)
	if e.detachedWorkRevoked(work) {
		result.Recovery = e.finishAppOperation(op, OutcomeExecuted, "executed_revoked", nil, view)
		e.addSessionIfEnded(result)
		return result, nil
	}
	if e.sessionForWork(work) == nil {
		result.Recovery = e.finishAppOperation(op, OutcomeExecuted, "executed_revoked", nil, view)
		e.addSessionIfEnded(result)
		return result, nil
	}
	public, phase := e.appPostObservation(work, op, true)
	if public != nil {
		result.Observation = public
		e.diagnosisFailure(op, public)
	}
	if phase == "post_observation_failed" {
		result.Recovery = e.finishAppOperation(op, OutcomeExecuted, "post_observation_failed", nil, view)
		return result, nil
	}
	result.Recovery = e.finishAppOperation(op, OutcomeExecuted, "finished", nil, view)
	return result, nil
}

// finishAppUncertainWork keeps every proven fact of a dispatched-but-unconfirmed
// action and still delivers the post observation of the original display.
func (e *Engine) finishAppUncertainWork(work *workState, op *operationState, view *protocol.AppView,
	code, message string, details map[string]any) (*protocol.Result, *protocol.APIError) {
	return e.finishAppUncertainWorkAfter(work, op, view, code, message, details, nil)
}

// finishAppUncertainWorkAfter is the same close-out with one conditional hook
// that runs after the post observation and before the operation is frozen. A
// branch that can still prove a bounded fact from a later read reconciles it
// there, so the frozen result carries every proven fact without changing the
// uncertain outcome.
func (e *Engine) finishAppUncertainWorkAfter(work *workState, op *operationState, view *protocol.AppView,
	code, message string, details map[string]any, after func()) (*protocol.Result, *protocol.APIError) {
	apiErr := protocol.NewError(protocol.Status(code), code, message)
	if apiErr.HTTPStatus == 500 {
		apiErr.HTTPStatus = 409
	}
	apiErr.Outcome = OutcomeUncertain
	for key, value := range details {
		apiErr.WithDetail(key, value)
	}
	if view == nil {
		view = appKindOnly(op.AppKind)
	}
	result := newResult(op)
	result.Outcome = OutcomeUncertain
	result.Error = apiErr.Public()
	phase := "dispatch"
	if work != nil {
		if public, postPhase := e.appPostObservation(work, op, false); public != nil {
			result.Observation = public
			e.diagnosisFailure(op, public)
			phase = postPhase
		}
	}
	if after != nil {
		after()
	}
	result.App = cloneAppSummary(view)
	result.Recovery = e.finishAppOperation(op, OutcomeUncertain, phase, apiErr, view)
	e.addSessionIfEnded(result)
	return result, nil
}

// finishAppQueryError returns the query failure facts: no outcome, no invented
// collection, and only the facts that were actually read.
func (e *Engine) finishAppQueryError(op *operationState, phase string, view *protocol.AppView, apiErr *protocol.APIError) *protocol.Result {
	if view == nil {
		view = appKindOnly(op.AppKind)
	}
	result := newResult(op)
	result.App = view
	result.Error = apiErr.Public()
	result.Recovery = e.finishOperation(op, "", phase, apiErr)
	if apiErr.Details != nil {
		if blocking, ok := apiErr.Details["blocking_operation_id"].(string); ok {
			result.BlockingOperationID = blocking
		}
	}
	e.addSessionIfEnded(result)
	return result
}

// appQueryClosed closes one query that may not publish. A cancelled request is
// only a closed query; an expired work budget is a read failure. Neither carries
// an action outcome.
func (e *Engine) appQueryClosed(op *operationState, work *workState) *protocol.Result {
	e.mu.Lock()
	stopped := op.readEpoch != e.readFIFO.epoch || op.readInstance != e.app.InstanceID
	_, closed := e.closed[op.ID]
	e.mu.Unlock()
	if stopped {
		return e.finishAppQueryError(op, "revoked", nil, readStopped())
	}
	if closed {
		return e.finishAppQueryError(op, "admission", nil, readClosed())
	}
	if work != nil && errors.Is(work.Ctx.Err(), context.DeadlineExceeded) {
		apiErr := protocol.NewError(503, protocol.CodeDeviceUnavailable,
			"查询已超出工作期限")
		e.mu.Lock()
		if op.State == OperationRunning {
			op.State = OperationFinished
			op.Phase = "query_timeout"
			op.FinishedAt = time.Now()
			op.Outcome = ""
			op.Error = apiErr.Public()
			e.sealDiagnosisLocked(op)
			e.recordSessionLastWorkLocked(op, apiErr.Code, op.FinishedAt)
			e.logOpFinishedLocked(op, apiErr)
			e.broadcastStatusLocked()
		}
		e.mu.Unlock()
		result := newResult(op)
		result.OperationState = OperationFinished
		result.Phase = "query_timeout"
		result.App = appKindOnly(op.AppKind)
		result.Error = apiErr.Public()
		e.addSessionIfEnded(result)
		e.projectResultRecovery(op, result)
		return result
	}
	return e.appQueryCancelled(op, "query_cancelled")
}

// appQueryCancelled closes one query without an outcome or a business error. It
// proves only that this query was closed and read nothing publishable.
func (e *Engine) appQueryCancelled(op *operationState, phase string) *protocol.Result {
	e.mu.Lock()
	if op.State == OperationRunning {
		op.State = OperationFinished
		op.Phase = phase
		op.FinishedAt = time.Now()
		op.Outcome = ""
		op.Error = nil
		e.sealDiagnosisLocked(op)
		e.recordSessionLastWorkLocked(op, "", op.FinishedAt)
		e.logOpFinishedLocked(op, nil)
		e.broadcastStatusLocked()
	}
	e.mu.Unlock()
	result := newResult(op)
	result.OperationState = OperationFinished
	result.Phase = phase
	result.App = appKindOnly(op.AppKind)
	e.addSessionIfEnded(result)
	return result
}

// acquireAppQueryWorkLocked takes the query work position with the request context
// inherited. A caller cancellation therefore stops the read instead of holding
// the ordinary position for the full work budget.
func (e *Engine) acquireAppQueryWorkLocked(op *operationState, parent context.Context, session *sessionState, req *protocol.AppRequest) (*workState, *protocol.APIError) {
	e.detachRetiredLocked(time.Now())
	var display device.Display
	if session != nil {
		display = session.Display
	}
	err := e.awaitReadLocked(parent, op, session, false, func(now time.Time) *protocol.APIError {
		if session == nil {
			if state, reason := e.availabilityLocked(now); state != AvailabilityReady {
				return appsUnavailable(reason)
			}
			return nil
		}
		var current *sessionState
		var err *protocol.APIError
		if len(req.Reference) > 0 && req.Reference[0] == 'P' {
			current, err = e.appListSessionByOperationLocked(op.Agent, req.Reference, now)
		} else {
			_, current, err = e.appStaticCheckLocked(op.Agent, req.Reference, now)
		}
		if err != nil {
			return err
		}
		if current != session || session != e.session || session.Origin != op.SessionOrigin || session.AppInstanceID != e.app.InstanceID || !e.deviceReady || e.deviceDisconnectedLocked() || session.Mode != e.app.Mode || session.ModeGeneration != e.app.ModeGeneration {
			return readStopped()
		}
		if !sameDisplayIdentity(display, session.Display) {
			return staleImageDisplay()
		}
		return nil
	})
	if err != nil {

		return nil, err
	}
	timeout := e.cfg.WorkTimeout + 10*time.Second
	origin := op.SessionOrigin
	if e.session != nil {
		origin = e.session.Origin
	}
	parent = workTraceContext(parent, parent, op, origin)
	ctx, cancel := context.WithTimeout(e.bindWorkDeviceLocked(parent, e.session), timeout)
	if e.maintenanceCancel != nil {
		e.maintenanceCancel()
	}
	work := &workState{
		OperationID: op.ID, Agent: op.Agent, Kind: WorkAppQuery, Phase: "admitted",
		Start: time.Now(), Deadline: time.Now().Add(timeout), Ctx: ctx, Cancel: cancel,
		Projector: e.projector, Activity: op.Activity, Display: display, Parent: parent,
	}
	op.EnteredWork = true
	if e.session != nil {
		work.SessionEpoch = e.session.Epoch
		work.Projector = e.session.Projector
	}
	e.preemptPreviewLocked()
	e.work = work
	e.scheduleAcquireLocked(op, work.Start)
	if session != nil {
		e.extendSessionLocked(work.Start, e.cfg.ActivityLeaseDuration)
	}
	e.broadcastAppLocked()

	// The caller's cancellation releases the ordinary position immediately: a
	// read that ignores its context can never hold the device for the whole
	// work budget after its request is gone. The watcher ends when the work
	// context is cancelled by this release or by STOP.
	go e.watchQueryCancel(work)
	return work, nil
}

// watchQueryCancel freezes a cancelled query and releases the work position.
func (e *Engine) watchQueryCancel(work *workState) {
	if work == nil || work.Ctx.Done() == nil {
		return
	}
	<-work.Ctx.Done()
	e.mu.Lock()
	if e.work == work {
		e.detachWorkLocked(work)
	}
	e.mu.Unlock()
}

// appQueryContextRevoked reports a query whose caller or session ended. The
// query may publish nothing after this point.
func (e *Engine) appQueryContextRevoked(work *workState) bool {
	if work == nil {
		return true
	}
	if work.Ctx.Err() != nil {
		return true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.work != work || work.Revoked || e.shuttingDown
}

// appCapacityRefusal refuses a new ownership or transfer record before any
// observation is claimed and before any side effect. The complete serialized
// ledger is the final gate; the array bounds are checked first so a refusal
// names the real limit.
func (e *Engine) appCapacityRefusalLocked(extraTask *LedgerTask, extraTransfer *LedgerTransfer) *protocol.APIError {
	if extraTask != nil && e.session != nil && len(e.session.Tasks) >= 16 {
		return capacityError("会话自有任务数量达到上限", 16)
	}
	if extraTransfer != nil {
		if len(e.transfers) >= e.cfg.MaxAppTransfers {
			return capacityError("迁移记录数量达到上限", e.cfg.MaxAppTransfers)
		}
		if encoded, err := json.Marshal(*extraTransfer); err != nil || len(encoded) > 1000 {
			return capacityError("迁移记录超过单条上限", 1000)
		}
	}
	record := e.ledgerRecordLocked()
	if record == nil {
		return protocol.NewError(503, protocol.CodeDeviceUnavailable, "恢复账本不可用")
	}
	record = CloneLedger(record)
	if extraTask != nil {
		record.Tasks = append(record.Tasks, *extraTask)
	}
	if extraTransfer != nil {
		record.TaskTransfers = append(record.TaskTransfers, *extraTransfer)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return protocol.NewError(503, protocol.CodeDeviceUnavailable, "恢复账本编码失败")
	}
	if len(encoded) > e.cfg.MaxLedgerBytes {
		return capacityError("恢复账本超过总容量", e.cfg.MaxLedgerBytes)
	}
	return nil
}

func capacityError(message string, limit int) *protocol.APIError {
	apiErr := protocol.NewError(protocol.Status(protocol.CodeAppCapacity),
		protocol.CodeAppCapacity, message)
	apiErr.WithDetail("limit", limit)
	return apiErr
}

// liveTasksByPackage returns the live tasks of one package on one display in
// ascending task-id order. known is false when the list could not be read.
func (e *Engine) liveTasksByPackage(ctx context.Context, displayID int, pkg string) ([]device.Task, bool) {
	all, err := e.dev.TaskList(ctx)
	if err != nil {
		return nil, false
	}
	var matches []device.Task
	for _, task := range all {
		if task.DisplayID == displayID && task.Package == pkg && task.TaskID > 0 {
			matches = append(matches, task)
		}
	}
	sortTasks(matches)
	return matches, true
}

// sortTasks orders tasks by ascending task id, the deterministic selector order.
func sortTasks(tasks []device.Task) {
	for i := 1; i < len(tasks); i++ {
		for j := i; j > 0 && tasks[j].TaskID < tasks[j-1].TaskID; j-- {
			tasks[j], tasks[j-1] = tasks[j-1], tasks[j]
		}
	}
}

// resolveAppTarget resolves one admitted selector against the live task list of
// the source display. Zero matches is task_not_found; several matches is a
// controlled ambiguity carrying the sorted candidate ids. The complete snapshot
// is returned with the resolved task so callers can reconcile the live
// dual-display fact without a second device read.
func (e *Engine) resolveAppTarget(ctx context.Context, sourceDisplayID int, target *protocol.AppTarget) (*device.Task, []device.Task, *protocol.APIError) {
	all, err := e.dev.TaskList(ctx)
	if err != nil {
		return nil, nil, protocol.NewError(503, protocol.CodeDeviceUnavailable, "无法读取任务清单")
	}
	if target.UseTask {
		for i := range all {
			if all[i].TaskID != target.TaskID {
				continue
			}
			if all[i].DisplayID != sourceDisplayID {
				return nil, all, protocol.NewError(409, protocol.CodeTaskNotTracked,
					"该任务不在预期显示屏上")
			}
			return &all[i], all, nil
		}
		return nil, all, protocol.NewError(409, protocol.CodeTaskNotFound, "找不到该任务")
	}
	var matches []device.Task
	for _, task := range all {
		if task.DisplayID != sourceDisplayID || task.Package != target.App || task.TaskID <= 0 {
			continue
		}
		matches = append(matches, task)
	}
	sortTasks(matches)
	switch len(matches) {
	case 0:
		return nil, all, protocol.NewError(409, protocol.CodeTaskNotFound, "该应用没有可管理的任务")
	case 1:
		return &matches[0], all, nil
	default:
		ids := make([]int, 0, len(matches))
		for _, task := range matches {
			ids = append(ids, task.TaskID)
		}
		apiErr := protocol.NewError(409, protocol.CodeTaskAmbiguous,
			"包名匹配到多个任务，请用精确 task_id 选择")
		apiErr.WithDetail("task_ids", ids)
		return nil, all, apiErr
	}
}

// rootSingleLeaf proves that root contains exactly one leaf task, which is the
// only movable case. A shared, unknown or unreadable root is refused.
func (e *Engine) rootSingleLeaf(ctx context.Context, task device.Task) *protocol.APIError {
	if task.RootID <= 0 {
		return protocol.NewError(409, protocol.CodeTaskRootShared,
			"任务根容器不可识别，拒绝搬移")
	}
	all, err := e.dev.TaskList(ctx)
	if err != nil {
		return protocol.NewError(503, protocol.CodeDeviceUnavailable, "无法读取任务清单")
	}
	count := 0
	for _, other := range all {
		if other.RootID == task.RootID {
			count++
		}
	}
	if count != 1 {
		return protocol.NewError(409, protocol.CodeTaskRootShared,
			"任务根容器包含多个窗口，无法安全搬移")
	}
	return nil
}

// sessionTaskLocked returns the current session registry entry of one task.
func (e *Engine) sessionTaskLocked(session *sessionState, taskID int) *taskEntry {
	if session == nil {
		return nil
	}
	for i := range session.Tasks {
		if session.Tasks[i].TaskID == taskID {
			return &session.Tasks[i]
		}
	}
	return nil
}

// appTargetView is the already-proven part of one claim/handoff/close target.
type appTargetView struct {
	task      device.Task
	entry     *taskEntry
	ownership string
	origin    *int
}
