package engine

import (
	"context"
	"encoding/base64"
	"errors"
	"image"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// actWatchObservationReserve is the fixed tail of the original act work window
// kept for the final tree observation when the request also asked for a burst.
const actWatchObservationReserve = 10 * time.Second

// actWatchBurst is one act post-action burst attempt. It is local to the call:
// the image bytes never enter the operation summary, and a late encode result
// is simply dropped.
type actWatchBurst struct {
	status                 string
	accepted               bool
	loopRan                bool
	loopEndedAt            time.Time
	captureStartAfterMS    *int64
	captureToObservationMS *int64
	summary                *protocol.WatchResult
	data                   []byte
	meta                   *protocol.ImageMeta
	lastCapturedAt         time.Time
	err                    *protocol.APIError
}

func (b *actWatchBurst) failed(apiErr *protocol.APIError) *actWatchBurst {
	b.status = protocol.ActWatchFailed
	b.err = apiErr
	return b
}

// admitActWatchSampling is the separate sampling-phase admission after the
// complete action was confirmed. A STOP, an end or the original work deadline
// that lands before this check leaves the burst not_started.
func (e *Engine) admitActWatchSampling(work *workState, op *operationState) bool {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if op == nil || op.State != OperationRunning || op.KnownOutcome != OutcomeExecuted ||
		!e.workAuthorizedLocked(work, now) ||
		(!work.Deadline.IsZero() && !now.Before(work.Deadline)) {
		return false
	}
	op.ActWatchAccepted = true
	return true
}

// runActWatchBurst samples the action's display on the same work position and
// the same display snapshot the action used. It only forms a candidate: the
// final commit happens with the operation terminal.
func (e *Engine) runActWatchBurst(work *workState, op *operationState, session *sessionState,
	fps float64, frames int) *actWatchBurst {
	burst := &actWatchBurst{status: protocol.ActWatchNotStarted}
	if work == nil || op == nil || session == nil {
		return burst
	}
	if !e.admitActWatchSampling(work, op) {
		return burst
	}
	burst.accepted = true
	burst.status = protocol.ActWatchFailed
	burst.err = protocol.NewError(503, protocol.CodeImageCapture, "连续观察未取得足够画面")

	started := time.Now()
	interval := time.Duration(float64(time.Second) / fps)
	reserve := e.cfg.WatchWorkReserve
	if reserve <= 0 {
		reserve = defaultWatchReserve
	}
	anchor := work.SettleAnchor
	if anchor.IsZero() {
		anchor = started
	}
	span := time.Duration(frames-1) * interval
	subDeadline := anchor.Add(span + reserve)
	if !work.Deadline.IsZero() {
		if hard := work.Deadline.Add(-actWatchObservationReserve); hard.Before(subDeadline) {
			subDeadline = hard
		}
	}
	if !time.Now().Before(subDeadline) {
		return burst.failed(protocol.NewError(503, protocol.CodeImageCapture, "连拍未在可用时间内开始"))
	}
	ctx, cancel := context.WithDeadline(work.Ctx, subDeadline)
	defer cancel()

	target := displayTarget(session.Display)
	probeCtx, probeCancel := context.WithTimeout(ctx, 5*time.Second)
	probe, probeErr := e.dev.ProbeDisplay(probeCtx, target)
	probeCancel()
	if probeErr != nil || !probe.Exists || probe.SFID == 0 {
		return burst.failed(protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用"))
	}
	// The action may just have triggered a rotation whose heartbeat has not
	// reached the session yet. The burst binds its geometry to the live probe
	// and aligns the session when the geometry truly moved, so the first frame
	// of a freshly rotated action is not rejected against its own old snapshot.
	burstDisplay := session.Display
	if probe.HasGeometry {
		burstDisplay.Width, burstDisplay.Height, burstDisplay.Rotation =
			probe.Width, probe.Height, probe.Rotation
	}
	if !sameScreenGeometry(burstDisplay, session.Display) {
		e.alignActWatchBurstDisplay(work, session, burstDisplay)
	}
	burstSession := *session
	burstSession.Display = burstDisplay
	if e.watchEncoder == nil {
		return burst.failed(imageEncodeError(nil))
	}
	geometry := imaging.Geometry{Width: burstDisplay.Width, Height: burstDisplay.Height}
	grid, gridErr := e.watchEncoder.PlanContactSheet(geometry, frames)
	if gridErr != nil {
		return burst.failed(imageEncodeError(gridErr))
	}
	t0 := time.Now()
	if t0.Add(span).After(subDeadline) {
		return burst.failed(protocol.NewError(503, protocol.CodeImageCapture, "连拍计划超出可用时间"))
	}
	offset := max(0, t0.Sub(anchor).Milliseconds())
	burst.captureStartAfterMS = &offset

	e.setOperationPhase(op, "watch_capture")
	e.setWorkPhase(work, "act.watch_capture")
	cells, offsets, lastCapturedAt, captureErr := e.captureActWatch(ctx, work, &burstSession,
		probe.SFID, frames, interval, geometry, grid, t0)
	burst.loopRan = true
	burst.loopEndedAt = time.Now()
	if captureErr != nil {
		return burst.failed(captureErr)
	}
	if apiErr := e.verifyImageTargetWithGeometry(ctx, target, probe.SFID, burstDisplay); apiErr != nil {
		return burst.failed(apiErr)
	}
	e.setOperationPhase(op, "watch_image")
	e.setWorkPhase(work, "act.watch_image")
	startedImage := time.Now()
	sheet, encodedGrid, encodeErr := e.encodeActWatchSheet(ctx, cells, geometry)
	e.finishStage(work, stageImage, startedImage)
	if encodeErr != nil {
		return burst.failed(encodeErr)
	}
	formatter := e.publicTimeFormatterSnapshot()
	burst.summary = &protocol.WatchResult{
		FPS: fps, RequestedFrames: frames, CapturedFrames: len(cells),
		DroppedFrames: frames - len(cells), Cols: encodedGrid.Cols, Rows: encodedGrid.Rows,
		FrameOffsetsMS: offsets,
		ElapsedMS:      max(0, time.Since(started).Milliseconds()),
	}
	burst.meta = &protocol.ImageMeta{
		CapturedAt: formatter.formatSeconds(lastCapturedAt), Width: sheet.Width, Height: sheet.Height,
		MediaType: sheet.MediaType, ReadOnly: true, Screen: screenOf(burstDisplay),
	}
	burst.data = sheet.Data
	burst.lastCapturedAt = lastCapturedAt
	burst.status = protocol.ActWatchComplete
	burst.err = nil
	return burst
}

// alignActWatchBurstDisplay folds the live probe geometry of the burst into the
// active session when the action's rotation is already visible on the display
// but no heartbeat or frame publication has reached the engine yet. It only
// touches the original live session and this work's still-authorized position.
func (e *Engine) alignActWatchBurstDisplay(work *workState, session *sessionState, display device.Display) {
	if session == nil {
		return
	}
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil || e.session.Epoch != session.Epoch ||
		e.session.State != SessionActive ||
		e.session.Display.ID != display.ID ||
		e.session.Display.Generation != display.Generation ||
		!e.workAuthorizedLocked(work, now) {
		return
	}
	e.session.Display.Width, e.session.Display.Height, e.session.Display.Rotation =
		display.Width, display.Height, display.Rotation
	e.session.pendingAppGeometry = nil
}

// captureActWatch is the act-side absolute-beat sampler. It reuses the watch
// frame rules (beat skipping, per-frame timeout, geometry check, two-frame
// minimum) but compares the live display against the action's own snapshot.
func (e *Engine) captureActWatch(ctx context.Context, work *workState, session *sessionState,
	sfid uint64, frames int, interval time.Duration, geometry imaging.Geometry,
	grid imaging.Grid, t0 time.Time) ([]*image.RGBA, []int64, time.Time, *protocol.APIError) {
	defer e.finishStage(work, stageWatch, time.Now())
	cells := make([]*image.RGBA, 0, frames)
	offsets := make([]int64, 0, frames)
	var lastCapturedAt time.Time
	for beat := range frames {
		targetAt := t0.Add(time.Duration(beat) * interval)
		if delay := time.Until(targetAt); delay > 0 {
			waitWatchBeat(ctx, delay)
		}
		if ctx.Err() != nil {
			break
		}
		// Slow frames never turn the remaining beats into a queue.
		if beat < frames-1 && !time.Now().Before(targetAt.Add(interval)) {
			continue
		}
		if e.actWatchDisplayChanged(session) {
			return nil, nil, time.Time{}, staleImageDisplay()
		}
		frameCtx, cancel := context.WithTimeout(ctx, watchFrameTimeout)
		startedCapture := time.Now()
		source, err := e.dev.CaptureImage(frameCtx, sfid)
		e.finishStage(work, stageCapture, startedCapture)
		timedOut := errors.Is(frameCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded)
		cancel()
		if ctx.Err() != nil {
			break
		}
		if timedOut {
			return nil, nil, time.Time{}, protocol.NewError(503, protocol.CodeImageCapture, "单帧截图读取已超时")
		}
		if e.actWatchDisplayChanged(session) {
			return nil, nil, time.Time{}, staleImageDisplay()
		}
		if err != nil || source.CapturedAt.IsZero() {
			continue
		}
		startedImage := time.Now()
		cell, err := e.watchEncoder.DecodeCell(source.Data, geometry, grid)
		e.finishStage(work, stageImage, startedImage)
		if errors.Is(err, imaging.ErrGeometry) {
			return nil, nil, time.Time{}, staleImageDisplay()
		}
		if err != nil || cell == nil {
			continue
		}
		cells = append(cells, cell)
		lastCapturedAt = source.CapturedAt
		offsets = append(offsets, max(0, lastCapturedAt.Sub(t0).Milliseconds()))
	}
	if ctx.Err() != nil {
		return nil, nil, time.Time{}, e.actWatchInterrupted(work)
	}
	if work.Ctx.Err() != nil {
		return nil, nil, time.Time{}, e.actWatchInterrupted(work)
	}
	if len(cells) < 2 {
		return nil, nil, time.Time{}, protocol.NewError(503, protocol.CodeImageCapture, "连续观察未取得足够画面")
	}
	return cells, offsets, lastCapturedAt, nil
}

// actWatchInterrupted classifies a sampling loop that ended on a cancelled
// context: session revocation keeps its own code, the burst sub-deadline is an
// image capture failure.
func (e *Engine) actWatchInterrupted(work *workState) *protocol.APIError {
	if e.workRevoked(work) {
		return protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	}
	return protocol.NewError(503, protocol.CodeImageCapture, "连拍未在子期限内完成")
}

func (e *Engine) actWatchDisplayChanged(session *sessionState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.session != nil && e.session.Epoch == session.Epoch &&
		!sameImageDisplay(e.session.Display, session.Display)
}

// actWatchEncodeSlot returns the one bounded in-flight encode slot shared by
// every act burst. A busy slot makes the new burst fail instead of queueing.
func (e *Engine) actWatchEncodeSlot() chan struct{} {
	e.actWatchSlotOnce.Do(func() {
		if e.actWatchEncode == nil {
			e.actWatchEncode = make(chan struct{}, 1)
		}
	})
	return e.actWatchEncode
}

// encodeActWatchSheet encodes the contact sheet on the bounded slot. The
// goroutine always releases the slot; a caller that stops waiting on its sub
// context drops the late result.
func (e *Engine) encodeActWatchSheet(ctx context.Context, cells []*image.RGBA,
	geometry imaging.Geometry) (imaging.Encoded, imaging.Grid, *protocol.APIError) {
	slot := e.actWatchEncodeSlot()
	select {
	case slot <- struct{}{}:
	case <-ctx.Done():
		return imaging.Encoded{}, imaging.Grid{},
			protocol.NewError(503, protocol.CodeImageCapture, "连拍编码未在子期限内完成")
	}
	type outcome struct {
		sheet imaging.Encoded
		grid  imaging.Grid
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() { <-slot }()
		sheet, grid, err := e.watchEncoder.EncodeContactSheet(cells, geometry)
		done <- outcome{sheet: sheet, grid: grid, err: err}
	}()
	select {
	case res := <-done:
		if res.err != nil || len(res.sheet.Data) == 0 {
			return imaging.Encoded{}, imaging.Grid{}, imageEncodeError(res.err)
		}
		return res.sheet, res.grid, nil
	case <-ctx.Done():
		return imaging.Encoded{}, imaging.Grid{},
			protocol.NewError(503, protocol.CodeImageCapture, "连拍编码未在子期限内完成")
	}
}

// actPostFrozenRecoveryLocked builds the terminal recovery of the combined
// act freeze exactly like finishOperationLocked would, so the clock and the
// handler project the same next step. The caller holds e.mu.
func (e *Engine) actPostFrozenRecoveryLocked(op *operationState) *protocol.Recovery {
	inputState := inputStateFor(op.Kind, op.AppKind, op.Reference, "", op.Claimed)
	recovery := planRecovery(recoveryInput{
		Tool: op.Kind, AppKind: op.AppKind, Reference: op.Reference,
		Phase: op.Phase, Outcome: op.Outcome, Claimed: op.Claimed,
		InputState: inputState, ActAction: op.ActAction,
		Cleanup: cleanupValue(e.cleanupForOriginLocked(op.SessionOrigin)),
	})
	if op.Kind == "act" && op.ActAction == "text" {
		return recovery
	}
	return e.durabilityRecoveryLocked(protocol.RecoveryReferenceP, inputState, recovery)
}

// actWatchFreezeLocked projects the bounded burst fact of a burst phase closed
// by STOP, end or the original work deadline. deadline selects the still-live
// session case. The caller holds e.mu.
func (e *Engine) actWatchFreezeLocked(op *operationState, deadline bool) {
	if op == nil || !op.ActWatchRequested || op.ActWatch != nil {
		return
	}
	if !op.ActWatchAccepted {
		op.ActWatch = &protocol.ActWatchResult{Status: protocol.ActWatchNotStarted}
		return
	}
	apiErr := protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	if deadline {
		apiErr = protocol.NewError(503, protocol.CodeImageCapture, "连拍后置阶段超出工作期限")
	}
	op.ActWatch = &protocol.ActWatchResult{Status: protocol.ActWatchFailed, Error: apiErr.Public()}
}

// actWatchTerminalResult derives the publishable burst fact at the final gate.
// The last retained frame age is checked at this moment; an expired candidate
// is reported as a failed burst and never delivers an image. The caller holds
// e.mu.
func (e *Engine) actWatchTerminalResult(op *operationState, burst *actWatchBurst,
	now time.Time) *protocol.ActWatchResult {
	if op == nil || !op.ActWatchRequested {
		return nil
	}
	if burst == nil || !burst.accepted {
		return &protocol.ActWatchResult{Status: protocol.ActWatchNotStarted}
	}
	if burst.status == protocol.ActWatchComplete && burst.summary != nil {
		if now.Sub(burst.lastCapturedAt) > e.cfg.CaptureMaxAge {
			return &protocol.ActWatchResult{
				Status:                    protocol.ActWatchFailed,
				Error:                     protocol.NewError(503, protocol.CodeImageStale, "分镜已过期").Public(),
				CaptureStartAfterActionMS: burst.captureStartAfterMS,
				CaptureToObservationMS:    burst.captureToObservationMS,
			}
		}
		return &protocol.ActWatchResult{
			Status:                    protocol.ActWatchComplete,
			Summary:                   protocol.CloneWatchResult(burst.summary),
			CaptureStartAfterActionMS: burst.captureStartAfterMS,
			CaptureToObservationMS:    burst.captureToObservationMS,
		}
	}
	apiErr := burst.err
	if apiErr == nil {
		apiErr = protocol.NewError(503, protocol.CodeImageCapture, "连续观察未取得足够画面")
	}
	return &protocol.ActWatchResult{
		Status:                    protocol.ActWatchFailed,
		Error:                     apiErr.Public(),
		CaptureStartAfterActionMS: burst.captureStartAfterMS,
		CaptureToObservationMS:    burst.captureToObservationMS,
	}
}

// commitActWatchTerminal finishes one executed act and decides its burst
// projection under the same short state lock. A work deadline that lands while
// the original session stays valid freezes the combined result without an
// error, tree or image; a revocation never delivers uncommitted material.
func (e *Engine) commitActWatchTerminal(work *workState, op *operationState,
	result *protocol.Result, phase string, burst *actWatchBurst) *protocol.Result {
	// The JPEG carrier is pure CPU work and stays outside the state lock.
	var carrier string
	if burst != nil && burst.status == protocol.ActWatchComplete && len(burst.data) > 0 {
		carrier = base64.StdEncoding.EncodeToString(burst.data)
	}
	e.mu.Lock()
	now := time.Now()
	if op.State != OperationRunning {
		frozen := e.operationViewLocked(op)
		e.mu.Unlock()
		return frozen
	}
	authorized := e.workAuthorizedLocked(work, now)
	deadlinePassed := (!work.Deadline.IsZero() && !now.Before(work.Deadline)) ||
		(work.Ctx != nil && errors.Is(work.Ctx.Err(), context.DeadlineExceeded))
	sessionValid := e.session != nil && e.session.State != SessionEnded && now.Before(e.session.ExpiresAt)
	if op.ActWaitRequested {
		if !authorized || deadlinePassed || phase == "executed_revoked" {
			terminal := "executed_revoked"
			if deadlinePassed && sessionValid && e.workAuthorizedIgnoringDeadlineLocked(work, now) {
				terminal = "work_deadline"
			}
			e.retireActWaitObservationLocked(op, work, now)
			e.finishOperationLocked(op, OutcomeExecuted, terminal, nil)
			frozen := e.operationViewLocked(op)
			e.mu.Unlock()
			return frozen
		}
		// The O commit already froze successful verification. A failure
		// can only freeze its actual trigger while this P is still live.
		if op.Wait == nil && result.Wait != nil {
			op.Wait = cloneWaitResult(result.Wait)
		}
	}
	if op.ActWatchRequested && deadlinePassed && sessionValid &&
		op.KnownOutcome == OutcomeExecuted &&
		e.workAuthorizedIgnoringDeadlineLocked(work, now) {
		e.actWatchFreezeLocked(op, true)
		e.finishOperationLocked(op, OutcomeExecuted, "work_deadline", nil)
		frozen := e.operationViewLocked(op)
		e.mu.Unlock()
		return frozen
	}
	if !authorized {
		e.actWatchFreezeLocked(op, false)
		result.Recovery = e.finishOperationLocked(op, result.Outcome, phase, nil)
		e.mu.Unlock()
		return result
	}
	watch := e.actWatchTerminalResult(op, burst, now)
	op.ActWatch = protocol.CloneActWatchResult(watch)
	if watch != nil && watch.Status == protocol.ActWatchComplete &&
		burst != nil && carrier != "" && burst.meta != nil {
		meta := *burst.meta
		meta.CapturedAt = e.publicTimeSecondsLocked(burst.lastCapturedAt)
		meta.Base64 = carrier
		result.Image = &meta
	}
	if result.ActWatch == nil {
		result.ActWatch = protocol.CloneActWatchResult(watch)
	}
	result.Recovery = e.finishOperationLocked(op, result.Outcome, phase, nil)
	e.mu.Unlock()
	e.logActWatch(op, watch, burst)
	return result
}

// finishActWatchProjection freezes not_started for a watch request whose burst
// phase never formed and attaches the bounded fact to the first result. It runs
// after the operation terminal is decided; a frozen operation already carries
// its own projection.
func (e *Engine) finishActWatchProjection(op *operationState, result **protocol.Result) {
	if op == nil {
		return
	}
	e.mu.Lock()
	if op.ActWatchRequested && op.ActWatch == nil {
		op.ActWatch = &protocol.ActWatchResult{Status: protocol.ActWatchNotStarted}
	}
	snapshot := protocol.CloneActWatchResult(op.ActWatch)
	e.mu.Unlock()
	if snapshot == nil || result == nil || *result == nil {
		return
	}
	first := *result
	if first.OperationID != "" && first.OperationID != op.ID {
		return
	}
	if first.ActWatch == nil {
		first.ActWatch = snapshot
	}
}

// logActWatch records the bounded burst facts after the terminal commit. Image
// bytes, refs, tree content and error text are never logged.
func (e *Engine) logActWatch(op *operationState, watch *protocol.ActWatchResult,
	burst *actWatchBurst) {
	if op == nil || watch == nil {
		return
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", op.ID),
		eventlog.Str("state", watch.Status),
	}
	if burst != nil && burst.summary != nil && watch.Summary != nil {
		fields = append(fields,
			eventlog.FramesPerSecond(watch.Summary.FPS),
			eventlog.Int("requested_frames", watch.Summary.RequestedFrames),
			eventlog.Int("captured_frames", watch.Summary.CapturedFrames),
			eventlog.Int("dropped_frames", watch.Summary.DroppedFrames),
			eventlog.Int64("elapsed_ms", watch.Summary.ElapsedMS))
	}
	if watch.CaptureStartAfterActionMS != nil {
		fields = append(fields, eventlog.Int64("capture_start_after_action_ms", *watch.CaptureStartAfterActionMS))
	}
	if watch.CaptureToObservationMS != nil {
		fields = append(fields, eventlog.Int64("capture_to_observation_ms", *watch.CaptureToObservationMS))
	}
	if watch.Error != nil {
		fields = append(fields, eventlog.Str("code", watch.Error.Code))
	}
	e.log.Event(eventlog.Info, "act.watch", fields...)
}
