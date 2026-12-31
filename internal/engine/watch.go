package engine

import (
	"context"
	"encoding/base64"
	"errors"
	"image"
	"slices"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	defaultWatchReserve = 15 * time.Second
	watchFrameTimeout   = 5 * time.Second
)

// WatchEncoder plans cell sizes, shrinks each source and encodes the final
// contact sheet outside the engine's state lock.
type WatchEncoder interface {
	PlanContactSheet(imaging.Geometry, int) (imaging.Grid, error)
	DecodeCell([]byte, imaging.Geometry, imaging.Grid) (*image.RGBA, error)
	EncodeContactSheet([]*image.RGBA, imaging.Geometry) (imaging.Encoded, imaging.Grid, error)
}

func WithWatchEncoder(enc WatchEncoder) Option {
	return func(e *Engine) { e.watchEncoder = enc }
}

func isReadOnlyImageWork(kind string) bool {
	return kind == WorkSnap || kind == WorkWatch
}

// Watch samples the display bound to an existing session without producing a
// tree or renewing the lease. Only the summary is retained after delivery.
func (e *Engine) Watch(ctx context.Context, agent, p string, req *protocol.WatchRequest) (*protocol.Result, *protocol.APIError) {
	if req == nil {
		return nil, protocol.Invalid("watch 请求缺失")
	}
	fps, apiErr := req.EffectiveFPS()
	if apiErr != nil {
		return nil, apiErr
	}
	frames, apiErr := req.EffectiveFrames()
	if apiErr != nil {
		return nil, apiErr
	}
	interval := time.Duration(float64(time.Second) / fps)
	reserve := e.cfg.WatchWorkReserve
	if reserve <= 0 {
		reserve = defaultWatchReserve
	}
	budget := time.Duration(frames-1)*interval + reserve
	return e.withImageRead(ctx, agent, p, req.Reference, WorkWatch, budget, controlInt(frames), nil,
		func(work *workState, op *operationState) (*protocol.Result, *protocol.APIError) {
			return e.runWatch(work, op, fps, frames, interval), nil
		})
}

func (e *Engine) runWatch(work *workState, op *operationState, fps float64, frames int, interval time.Duration) *protocol.Result {
	started := time.Now()
	formatter := e.publicTimeFormatterSnapshot()
	e.setOperationPhase(op, "capture")
	e.setWorkPhase(work, "watch.capture")
	fail := func(err *protocol.APIError) *protocol.Result {
		return e.finishImageReadPhase(op, work, "failed", err)
	}
	target := displayTarget(work.Display)
	probeCtx, cancel := context.WithTimeout(work.Ctx, 5*time.Second)
	probe, probeErr := e.dev.ProbeDisplay(probeCtx, target)
	cancel()
	if probeErr != nil || !probe.Exists || probe.SFID == 0 {
		return fail(protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用"))
	}
	e.alignWorkDisplayFromProbe(work, probe)
	if e.watchEncoder == nil {
		return fail(imageEncodeError(nil))
	}
	geometry := imaging.Geometry{Width: work.Display.Width, Height: work.Display.Height}
	grid, err := e.watchEncoder.PlanContactSheet(geometry, frames)
	if err != nil {
		return fail(imageEncodeError(err))
	}
	cells, offsets, lastCapturedAt, captureErr := e.captureWatch(work, op, probe.SFID, frames, interval, geometry, grid)
	if captureErr != nil {
		return fail(captureErr)
	}
	if apiErr := e.verifyImageTargetWithGeometry(work.Ctx, target, probe.SFID, work.Display); apiErr != nil {
		return fail(apiErr)
	}
	e.setOperationPhase(op, "image")
	e.setWorkPhase(work, "watch.image")
	startedImage := time.Now()
	sheet, grid, err := e.watchEncoder.EncodeContactSheet(cells, geometry)
	e.finishStage(work, stageImage, startedImage)
	if err != nil || len(sheet.Data) == 0 {
		if errors.Is(err, imaging.ErrOutputTooLarge) && frames > 2 {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.ImageErrorCode = protocol.CodeImageTooLarge
				r.ImageErrorSource = imgErrOutputBudget
				r.WatchFailureReason = watchReasonOutputTooLargeShrinkable
			})
		}
		return fail(imageEncodeError(err))
	}
	meta := &protocol.ImageMeta{
		CapturedAt: formatter.formatSeconds(lastCapturedAt), Width: sheet.Width, Height: sheet.Height,
		MediaType: sheet.MediaType, ReadOnly: true, Screen: screenOf(work.Display),
		Base64: base64.StdEncoding.EncodeToString(sheet.Data),
	}
	summary := &protocol.WatchResult{
		FPS: fps, RequestedFrames: frames, CapturedFrames: len(cells), DroppedFrames: frames - len(cells),
		Cols: grid.Cols, Rows: grid.Rows, FrameOffsetsMS: offsets,
	}
	e.setOperationPhase(op, "commit")
	e.setWorkPhase(work, "watch.commit")
	result := e.commitWatch(work, op, started, lastCapturedAt, summary, meta)
	if result.Image != nil {
		e.log.Event(eventlog.Info, "watch.finished", eventlog.Str("operation_id", op.ID),
			eventlog.Str("tool", WorkWatch), eventlog.Str("phase", "finished"), eventlog.FramesPerSecond(fps),
			eventlog.Int("requested_frames", frames), eventlog.Int("captured_frames", summary.CapturedFrames),
			eventlog.Int("dropped_frames", summary.DroppedFrames), eventlog.Int64("elapsed_ms", summary.ElapsedMS),
			eventlog.Int("width", sheet.Width), eventlog.Int("height", sheet.Height), eventlog.Int("bytes", len(sheet.Data)))
	}
	return result
}

func (e *Engine) captureWatch(work *workState, op *operationState, sfid uint64, frames int, interval time.Duration,
	geometry imaging.Geometry, grid imaging.Grid) ([]*image.RGBA, []int64, time.Time, *protocol.APIError) {
	defer e.finishStage(work, stageWatch, time.Now())
	cells := make([]*image.RGBA, 0, frames)
	offsets := make([]int64, 0, frames)
	var lastCapturedAt time.Time
	t0 := time.Now()
	for beat := range frames {
		targetAt := t0.Add(time.Duration(beat) * interval)
		if delay := time.Until(targetAt); delay > 0 {
			waitWatchBeat(work.Ctx, delay)
		}
		if work.Ctx.Err() != nil {
			break
		}
		// Slow frames never turn the remaining beats into a queue.
		if beat < frames-1 && !time.Now().Before(targetAt.Add(interval)) {
			continue
		}
		if e.watchDisplayChanged(work) {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.WatchFailureReason = watchReasonGeometryChanged
			})
			return nil, nil, time.Time{}, staleImageDisplay()
		}
		frameCtx, cancel := context.WithTimeout(work.Ctx, watchFrameTimeout)
		startedCapture := time.Now()
		source, err := e.dev.CaptureImage(frameCtx, sfid)
		e.finishStage(work, stageCapture, startedCapture)
		timedOut := errors.Is(frameCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded)
		cancel()
		if work.Ctx.Err() != nil {
			break
		}
		if timedOut {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.WatchFailureReason = watchReasonSingleFrameTimeout
			})
			return nil, nil, time.Time{}, protocol.NewError(503, protocol.CodeImageCapture, "单帧截图读取已超时")
		}
		if e.watchDisplayChanged(work) {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.WatchFailureReason = watchReasonGeometryChanged
			})
			return nil, nil, time.Time{}, staleImageDisplay()
		}
		if err != nil || source.CapturedAt.IsZero() {
			continue
		}
		startedImage := time.Now()
		cell, err := e.watchEncoder.DecodeCell(source.Data, geometry, grid)
		e.finishStage(work, stageImage, startedImage)
		if errors.Is(err, imaging.ErrGeometry) {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.WatchFailureReason = watchReasonGeometryChanged
			})
			return nil, nil, time.Time{}, staleImageDisplay()
		}
		if err != nil || cell == nil {
			continue
		}
		cells = append(cells, cell)
		lastCapturedAt = source.CapturedAt
		offsets = append(offsets, max(0, lastCapturedAt.Sub(t0).Milliseconds()))
	}
	if work.Ctx.Err() != nil || len(cells) < 2 {
		if work.Ctx.Err() == nil && len(cells) == 1 {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.WatchFailureReason = watchReasonSingleFrameTimeout
			})
		}
		return nil, nil, time.Time{}, protocol.NewError(503, protocol.CodeImageCapture, "连续观察未取得足够画面")
	}
	return cells, offsets, lastCapturedAt, nil
}

func waitWatchBeat(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

func (e *Engine) watchDisplayChanged(work *workState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.session != nil && e.session.Epoch == work.SessionEpoch && !sameImageDisplay(e.session.Display, work.Display)
}

func (e *Engine) commitWatch(work *workState, op *operationState, started, lastCapturedAt time.Time,
	summary *protocol.WatchResult, meta *protocol.ImageMeta) *protocol.Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if rejected := e.rejectImageReadCommitLocked(work, op, now, lastCapturedAt); rejected != nil {
		return rejected
	}
	summary.ElapsedMS = max(0, now.Sub(started).Milliseconds())
	op.Watch = cloneWatchResult(summary)
	e.finishOperationLocked(op, "", "finished", nil)
	return &protocol.Result{OperationID: op.ID, Watch: summary, Image: meta}
}

func cloneWatchResult(summary *protocol.WatchResult) *protocol.WatchResult {
	copy := *summary
	copy.FrameOffsetsMS = slices.Clone(summary.FrameOffsetsMS)
	return &copy
}
