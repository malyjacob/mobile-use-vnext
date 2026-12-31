package engine

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type imageReadAdmission struct {
	work      *workState
	op        *operationState
	duplicate *protocol.Result
	apiErr    *protocol.APIError
	cancelled bool
}

// Snap reads one image of the display bound to the referenced original session.
// Only strict node reads capture a tree. Snap dispatches no input, publishes no observation,
// renews the lease at admission and changes no observation revision. Success
// delivers one top-level image exactly once; a duplicate P or status(P) replays
// only the bounded operation summary.
func (e *Engine) Snap(ctx context.Context, agent, p string,
	req *protocol.SnapRequest) (*protocol.Result, *protocol.APIError) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	timeout := e.cfg.SnapTimeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	var selection *snapSelection
	if req.Node != nil || req.Region != nil {
		selection = &snapSelection{request: req}
	}
	return e.withImageRead(ctx, agent, p, req.Reference, WorkSnap, timeout, nil, selection, func(w *workState, op *operationState) (*protocol.Result, *protocol.APIError) {
		return e.runSnap(w, op, selection)
	})
}

func (e *Engine) withImageRead(ctx context.Context, agent, p, reference, kind string,
	timeout time.Duration, count *int, selection *snapSelection, run func(*workState, *operationState) (*protocol.Result, *protocol.APIError),
) (finalResult *protocol.Result, finalErr *protocol.APIError) {
	admission := e.admitImageRead(ctx, agent, p, reference, kind, timeout, count, selection)
	if admission.duplicate != nil {
		return admission.duplicate, nil
	}
	if admission.apiErr != nil {
		if admission.op == nil {
			return nil, admission.apiErr
		}
		return e.finishImageReadPhase(admission.op, nil, "admission", admission.apiErr), nil
	}
	op := admission.op
	defer func() { e.applyFrozenResult(op, &finalResult) }()
	if admission.cancelled {
		e.mu.Lock()
		e.finishOperationLocked(op, "", "cancelled", nil)
		e.mu.Unlock()
		return &protocol.Result{OperationID: op.ID}, nil
	}
	work := admission.work
	defer e.releaseWork(work)
	if e.workRevoked(work) {
		return e.finishImageReadPhase(op, work, "revoked", readStopped()), nil
	}
	return run(work, op)
}

// A queued image P has no public session binding until it takes the position.
func (e *Engine) admitImageRead(parent context.Context, agent, p, reference, kind string,
	timeout time.Duration, count *int, selection *snapSelection) imageReadAdmission {
	now := time.Now()
	parentCtx := parent
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	op, duplicate, apiErr := e.registerOperationLockedCtx(parentCtx, p, agent, kind, false)
	if apiErr != nil || duplicate != nil {
		return imageReadAdmission{op: op, duplicate: duplicate, apiErr: apiErr}
	}
	e.detachRetiredLocked(now)
	if e.shuttingDown {
		return imageReadAdmission{op: op,
			apiErr: protocol.NewError(503, protocol.CodeDeviceUnavailable, "服务正在退出")}
	}
	op.rec.RequestRef = reference
	if kind == WorkSnap {
		switch {
		case selection == nil || selection.request == nil:
			op.rec.SnapSelectionKind = snapKindFull
		case selection.request.Node != nil && selection.request.Strict != nil && *selection.request.Strict:
			op.rec.SnapSelectionKind = snapKindStrictNode
		case selection.request.Node != nil:
			op.rec.SnapSelectionKind = snapKindNode
		case selection.request.Region != nil && selection.request.Region.Preset != "":
			op.rec.SnapSelectionKind = snapKindPreset
		case selection.request.Region != nil:
			op.rec.SnapSelectionKind = snapKindRect
		default:
			op.rec.SnapSelectionKind = snapKindFull
		}
	}
	// This request's own pre-assigned P was never a usable prior reference.
	// A previously closed P is identified by registration before this point.
	if reference == op.ID {
		return imageReadAdmission{op: op,
			apiErr: protocol.NewError(409, protocol.CodeOperationUnknown, "原操作不可用")}
	}
	e.diagnosisInputLocked(op, reference)
	target, resolveErr := e.resolveObserveTargetLocked(agent, reference)
	if resolveErr != nil {
		return imageReadAdmission{op: op, apiErr: resolveErr}
	}
	// A read never revives a lease it found already expired.
	if !e.liveSessionBeforeDeadlineLocked(target.session, now) {
		return imageReadAdmission{op: op,
			apiErr: protocol.NewError(409, protocol.CodeSessionExpired, "原会话已过期")}
	}
	if !e.deviceReady {
		return imageReadAdmission{op: op,
			apiErr: protocol.NewError(503, protocol.CodeDeviceUnavailable, "设备不可用")}
	}
	if target.session.AppInstanceID != e.app.InstanceID {
		return imageReadAdmission{op: op,
			apiErr: protocol.NewError(409, protocol.CodeControlUnavailable, "控制端不可用")}
	}
	if target.session.Mode != e.app.Mode || target.session.ModeGeneration != e.app.ModeGeneration {
		return imageReadAdmission{op: op,
			apiErr: protocol.NewError(409, protocol.CodeModeNotSelected, "尚未选择可用模式")}
	}
	if barrier := e.ordinaryBarrierLocked(op, now); barrier != nil {
		return imageReadAdmission{op: op, apiErr: barrier}
	}
	// Never pin a historical observation through a FIFO or delivery wait.
	target.obs = nil
	target.p = nil
	display := target.session.Display
	err := e.awaitReadLocked(parentCtx, op, target.session, false, func(now time.Time) *protocol.APIError {
		current, err := e.resolveObserveTargetLocked(agent, reference)
		if err != nil {
			return err
		}
		if current.session != target.session || !e.liveSessionBeforeDeadlineLocked(target.session, now) ||
			!e.deviceReady || e.deviceDisconnectedLocked() || target.session.AppInstanceID != e.app.InstanceID ||
			target.session.Mode != e.app.Mode || target.session.ModeGeneration != e.app.ModeGeneration {
			return readStopped()
		}
		if !sameDisplayIdentity(display, current.session.Display) {
			if kind == WorkSnap {
				op.rec.SnapFailureReason = snapReasonDisplayConflict
			} else if kind == WorkWatch {
				op.rec.WatchFailureReason = snapReasonDisplayConflict
			}
			return staleImageDisplay()
		}
		return nil
	})
	if err != nil {
		if err.Code == protocol.CodeRequestClosed && parentCtx.Err() != nil {
			return imageReadAdmission{op: op, cancelled: true}
		}
		return imageReadAdmission{op: op, apiErr: err}
	}
	if selection != nil && reference[0] == 'O' {
		// awaitReadLocked just revalidated the reference under this same lock.
		obs := e.observations[reference]
		if obs == nil {
			return imageReadAdmission{op: op, apiErr: protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")}
		}
		selection.original = &observationState{DisplayID: obs.DisplayID, DisplayGeneration: obs.DisplayGeneration, Screen: obs.Screen, Foreground: obs.Foreground}
		if selection.request.Node != nil {
			selection.original.Projection = obs.Projection
			selection.original.Compact = obs.Compact
		}
	}
	now = time.Now()
	// A queued request keeps its display identity while waiting; when it takes
	// the work position it binds the latest session geometry instead of the
	// geometry that was current at admission.
	display = target.session.Display
	if e.maintenanceCancel != nil {
		e.maintenanceCancel()
	}
	parentCtx = workTraceContext(parentCtx, parentCtx, op, target.session.Origin)
	workCtx, cancel := context.WithTimeout(e.bindWorkDeviceLocked(parentCtx, target.session), timeout)
	op.Activity.Count = count
	work := &workState{
		OperationID: op.ID, Agent: op.Agent, Kind: kind, Phase: "admitted",
		Start: now, Deadline: now.Add(timeout), Ctx: workCtx, Cancel: cancel,
		Projector: e.projector, SessionEpoch: target.session.Epoch,
		Parent: parentCtx, Display: display, Activity: op.Activity,
	}
	op.SessionOrigin = target.session.Origin
	op.rec.OrigSessionEpoch = target.session.Epoch
	op.bindDiagnosis(target.session)
	op.EnteredWork = true
	e.preemptPreviewLocked()
	e.work = work
	e.scheduleAcquireLocked(op, now)
	// Admission proved the reference still names the caller's current live
	// session and this request owns the work position; that is the single point
	// where a read-only image request fills the ordinary activity window.
	e.extendSessionLocked(now, e.cfg.ActivityLeaseDuration)
	e.broadcastAppLocked()
	return imageReadAdmission{work: work, op: op}
}

// runSnap performs the one source read of the request and its single encode.
// The commit remains the only publication point.
func (e *Engine) runSnap(work *workState, op *operationState, selection *snapSelection) (*protocol.Result, *protocol.APIError) {
	e.setOperationPhase(op, "capture")
	e.setWorkPhase(work, "snap.capture")
	probeCtx, cancel := context.WithTimeout(work.Ctx, 5*time.Second)
	probe, probeErr := e.dev.ProbeDisplay(probeCtx, displayTarget(work.Display))
	cancel()
	if probeErr != nil || !probe.Exists || probe.SFID == 0 || selection != nil && !validSnapGeometry(probe) {
		return e.finishImageReadPhase(op, work, "failed",
			protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用")), nil
	}
	e.alignWorkDisplayFromProbe(work, probe)
	var crop *protocol.Bounds
	var treeTime time.Time
	if selection != nil {
		var err *protocol.APIError
		crop, treeTime, err = e.resolveSnapCrop(work, op, selection)
		if err != nil {
			return e.finishImageReadPhase(op, work, "failed", err), nil
		}
	}
	if selection != nil && work.Ctx.Err() != nil {
		return e.finishImageReadPhase(op, work, "failed", readStopped()), nil
	}
	target := displayTarget(work.Display)
	attempt := e.readImage(work.Ctx, work, "snap", probe.SFID)
	if attempt.read {
		if verifyErr := e.verifyImageGeometry(work.Ctx, target, probe.SFID, work.Display, crop != nil); verifyErr != nil {
			attempt.meta, attempt.data, attempt.read = nil, nil, false
			return e.finishImageReadPhase(op, work, "failed", verifyErr), nil
		}
	}
	if attempt.read && !treeTime.IsZero() {
		if err := e.staleImage(attempt.source, treeTime); err != nil {
			return e.finishImageReadPhase(op, work, "failed", err), nil
		}
	}
	if selection != nil && work.Ctx.Err() != nil {
		return e.finishImageReadPhase(op, work, "failed", readStopped()), nil
	}
	e.setOperationPhase(op, "image")
	// The encode happens exactly once, outside the state lock, against the
	// display geometry aligned with the live probe.
	startedImage := time.Now()
	e.encodeImageSelection(attempt, work.Display, crop)
	e.finishStage(work, stageImage, startedImage)
	if selection != nil && work.Ctx.Err() != nil {
		return e.finishImageReadPhase(op, work, "failed", readStopped()), nil
	}
	if errors.Is(attempt.rawErr, imaging.ErrGeometry) {
		return e.finishImageReadPhase(op, work, "failed", staleImageDisplay()), nil
	}
	if attempt.err != nil {
		if attempt.err.Code == protocol.CodeImageTooLarge {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.ImageErrorCode = protocol.CodeImageTooLarge
				if errors.Is(attempt.rawErr, imaging.ErrOutputTooLarge) {
					r.ImageErrorSource = imgErrOutputBudget
					// snap.md: only shrinkable selections (full, preset, or rect)
					// suggest capturing a smaller region or specific node.
					if r.SnapSelectionKind == snapKindFull || r.SnapSelectionKind == snapKindPreset || r.SnapSelectionKind == snapKindRect {
						r.SnapFailureReason = snapReasonOutputTooLarge
					}
				} else {
					r.ImageErrorSource = imgErrSourceLimit
				}
			})
		}
		return e.finishImageReadPhase(op, work, "failed", attempt.err), nil
	}
	if attempt.read {
		if verifyErr := e.verifyImageGeometry(work.Ctx, target, probe.SFID, work.Display, crop != nil); verifyErr != nil {
			attempt.meta, attempt.data, attempt.read = nil, nil, false
			return e.finishImageReadPhase(op, work, "failed", verifyErr), nil
		}
	}
	if attempt.meta == nil || len(attempt.data) == 0 {
		return e.finishImageReadPhase(op, work, "failed",
			protocol.NewError(503, protocol.CodeImageEncode, "图片编码失败")), nil
	}
	e.setOperationPhase(op, "commit")
	e.setWorkPhase(work, "snap.commit")
	return e.commitSnap(work, op, attempt), nil
}

// commitSnap is the single publication point of one snap. Every gate and the
// terminal transition run under one short state lock: a STOP, display change,
// cancellation or deadline that arrives first discards the candidate image.
func (e *Engine) commitSnap(work *workState, op *operationState, attempt *imageAttempt) *protocol.Result {
	carrier := base64.StdEncoding.EncodeToString(attempt.data)
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if rejected := e.rejectImageReadCommitLocked(work, op, now, attempt.source.CapturedAt); rejected != nil {
		return rejected
	}
	meta := *attempt.meta
	meta.CapturedAt = e.publicTimeSecondsLocked(attempt.source.CapturedAt)
	meta.ReadOnly = true
	meta.Screen = screenOf(work.Display)
	meta.Error = nil
	meta.Base64 = carrier
	e.finishOperationLocked(op, "", "finished", nil)
	if e.log != nil {
		e.log.EventCtx(work.Ctx, eventlog.Info, "snap.finished",
			eventlog.Int("width", meta.Width),
			eventlog.Int("height", meta.Height),
			eventlog.Int("bytes", len(attempt.data)),
			eventlog.Duration("ms", op.FinishedAt.Sub(op.CreatedAt)))
	}
	return &protocol.Result{OperationID: op.ID, Image: &meta}
}

// rejectImageReadCommitLocked revalidates the original display, ownership and
// capture age before any read-only image is published. The caller holds e.mu.
func (e *Engine) rejectImageReadCommitLocked(work *workState, op *operationState, now, capturedAt time.Time) *protocol.Result {
	if op.State == OperationFinished {
		return e.operationViewLocked(op)
	}
	if phase, apiErr := e.imageReadUncommittedOutcomeLocked(work, now); phase != "" {
		return e.finishImageReadPhaseLocked(op, phase, apiErr)
	}
	if !sameImageDisplay(e.session.Display, work.Display) {
		return e.finishImageReadPhaseLocked(op, "failed", staleImageDisplay())
	}
	if now.Sub(capturedAt) > e.cfg.CaptureMaxAge {
		return e.finishImageReadPhaseLocked(op, "failed",
			protocol.NewError(503, protocol.CodeImageStale, "截图已过期"))
	}
	return nil
}

// sameDisplayIdentity compares only the stable display identity. FIFO waits and
// app.list revalidation must not be killed by a geometry change that the capture
// itself re-aligns or rejects with a typed stale_screen.
func sameDisplayIdentity(a, b device.Display) bool {
	return a.ID == b.ID && a.Generation == b.Generation
}

// sameImageDisplay compares display identity and public geometry. Snap and
// watch commit gates bind the encoded image to the exact geometry they used.
func sameImageDisplay(a, b device.Display) bool {
	return sameDisplayIdentity(a, b) && sameScreenGeometry(a, b)
}

// alignWorkDisplayFromProbe aligns the capture geometry of a snap or watch with
// a completed rotation that the heartbeat has not delivered yet. The short
// state lock proves the work still belongs to the same live session and display
// generation before both the session and the work geometry move.
func (e *Engine) alignWorkDisplayFromProbe(work *workState, probe device.DisplayState) {
	if work == nil || !probe.HasGeometry {
		return
	}
	live := device.Display{Width: probe.Width, Height: probe.Height, Rotation: probe.Rotation}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.workAuthorizedLocked(work, time.Now()) || e.session == nil ||
		e.session.Display.ID != work.Display.ID ||
		e.session.Display.Generation != work.Display.Generation {
		return
	}
	if sameScreenGeometry(work.Display, live) && sameScreenGeometry(e.session.Display, live) {
		return
	}
	changedSession := !sameScreenGeometry(e.session.Display, live)
	e.session.Display.Width, e.session.Display.Height, e.session.Display.Rotation =
		probe.Width, probe.Height, probe.Rotation
	e.session.pendingAppGeometry = nil
	work.Display.Width, work.Display.Height, work.Display.Rotation =
		probe.Width, probe.Height, probe.Rotation
	if changedSession {
		e.logDisplayGeometryChangedLocked(e.session.Display, "capture")
	}
}

func staleImageDisplay() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeStaleScreen, "目标屏幕代次已变化；请先 observe 刷新页面并重新定位")
}

// imageReadUncommittedOutcomeLocked classifies an uncommitted read in the
// fixed order: session revocation and lease first, then the caller's request
// cancellation and this tool's own deadline. It returns an empty phase when the
// read may still commit.
func (e *Engine) imageReadUncommittedOutcomeLocked(work *workState, now time.Time) (string, *protocol.APIError) {
	// Prove the same transport generation and work authority used at
	// admission. A concurrent caller cancellation cannot mask revocation.
	return imageReadOutcome(work, now, e.workAuthorizedIgnoringDeadlineLocked(work, now))
}

// The freeze path takes the same authority snapshot before setting Revoked.
func imageReadOutcome(work *workState, now time.Time, authorityHeld bool) (string, *protocol.APIError) {
	if !authorityHeld {
		return "revoked", protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	}
	if work.Parent != nil && work.Parent.Err() != nil {
		return "cancelled", nil
	}
	if !work.Deadline.IsZero() && !now.Before(work.Deadline) {
		return "work_deadline", protocol.NewError(503, protocol.CodeImageCapture,
			"整次截图读取已超时")
	}
	if work.Ctx != nil && work.Ctx.Err() == context.DeadlineExceeded {
		return "work_deadline", protocol.NewError(503, protocol.CodeImageCapture,
			"整次截图读取已超时")
	}
	return "", nil
}

// finishImageReadPhase records one phase failure, re-checking the stop conditions
// first so a revoked or cancelled read never reports a device-phase error.
func (e *Engine) finishImageReadPhase(op *operationState, work *workState,
	phase string, apiErr *protocol.APIError) *protocol.Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	if op.State == OperationFinished {
		return e.operationViewLocked(op)
	}
	if work != nil {
		if stopPhase, stopErr := e.imageReadUncommittedOutcomeLocked(work, time.Now()); stopPhase != "" {
			phase, apiErr = stopPhase, stopErr
		}
	}
	return e.finishImageReadPhaseLocked(op, phase, apiErr)
}

// finishImageReadPhaseLocked is the terminal builder. The caller holds e.mu.
func (e *Engine) finishImageReadPhaseLocked(op *operationState, phase string,
	apiErr *protocol.APIError) *protocol.Result {
	if op.State == OperationFinished {
		return e.operationViewLocked(op)
	}
	if apiErr == nil {
		e.finishOperationLocked(op, "", phase, nil)
		if op.Kind == WorkSnap && e.log != nil {
			fields := []eventlog.Field{
				eventlog.Str("operation_id", op.ID),
				eventlog.Str("phase", phase),
				eventlog.Duration("ms", op.FinishedAt.Sub(op.CreatedAt)),
			}
			if op.RequestID != "" {
				fields = append(fields, eventlog.Str("request_id", op.RequestID))
			}
			e.log.Event(eventlog.Warn, "snap.finished", fields...)
		}
		return &protocol.Result{OperationID: op.ID}
	}
	e.finishOperationLocked(op, "", phase, apiErr)
	if op.Kind == WorkSnap && e.log != nil {
		fields := []eventlog.Field{
			eventlog.Str("operation_id", op.ID),
			eventlog.Str("phase", phase),
			eventlog.Str("code", apiErr.Code),
			eventlog.Duration("ms", op.FinishedAt.Sub(op.CreatedAt)),
		}
		if op.RequestID != "" {
			fields = append(fields, eventlog.Str("request_id", op.RequestID))
		}
		e.log.Event(eventlog.Warn, "snap.finished", fields...)
	}
	result := &protocol.Result{OperationID: op.ID, Error: apiErr.Public()}
	if apiErr.HTTPStatus != 0 && apiErr.HTTPStatus != protocol.Status(apiErr.Code) {
		result.HTTPStatus = apiErr.HTTPStatus
	}
	if blocking, ok := apiErr.Details["blocking_operation_id"].(string); ok {
		result.BlockingOperationID = blocking
	}
	result.Recovery = e.projectFirstResponseRecoveryLocked(op, result, op.FinishedAt)
	return result
}
