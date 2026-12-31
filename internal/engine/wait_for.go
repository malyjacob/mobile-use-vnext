package engine

import (
	"context"
	"encoding/base64"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// probeOnFailTimeout bounds the early-exit display probe the waiting phase runs
// after a run of consecutive failed reads.
const probeOnFailTimeout = 5 * time.Second

// waitCaptureReserve bounds the whole verification acquisition of one condition
// wait. It is the fixed reserve the public time budget is derived from: the
// waiting window plus this reserve stays inside the work window, and the work
// window stays inside the synchronous HTTP ceiling. The individual step
// budgets (display probe, image read, image target re-check, hierarchy read)
// may add up to more than this reserve on a very slow device, in which case the
// acquisition fails as a bounded failure instead of overrunning the budget.
const waitCaptureReserve = 35 * time.Second

// waitFrame is one valid readable sample of a condition wait. It carries the
// complete public tree of that frame without advancing ref continuity, so a
// discarded sample can never shift the refs of a published observation.
type waitFrame struct {
	decorations map[string][]int
	capture     device.Capture
	tree        *protocol.Tree
	digest      [32]byte
}

// waitFrameSource is the closed set of origins of the frame a wait publishes.
// It stays internal: the public result expresses the same fact through the
// frozen trigger, the quality and the observation id alone.
type waitFrameSource string

const (
	// waitFrameMatched is the frame that satisfied a target condition or the
	// stability gate during the waiting phase.
	waitFrameMatched waitFrameSource = "matched"
	// waitFrameTerminalReuse is the last successful poll frame, published
	// without another device read because it is still fresh and no later
	// attempt failed.
	waitFrameTerminalReuse waitFrameSource = "terminal_reuse"
	// waitFrameTerminalCapture is a fresh read performed by the verification
	// acquisition.
	waitFrameTerminalCapture waitFrameSource = "terminal_capture"
)

// waitRun accumulates the facts of one waiting phase. Only the three bounded
// quality facts and the frozen trigger reach the result; the frames themselves
// stay local to the call.
type waitRun struct {
	samples     int
	consecutive int
	lastDigest  [32]byte
	// lastFrame is the latest successful Capture+Preview+digest frame. It is
	// cleared by every failed polling attempt, so it exists only while the
	// most recent attempt succeeded.
	lastFrame *waitFrame
	// reuse records that the selection returned lastFrame as terminal_reuse
	// instead of a matched candidate or a fresh terminal read.
	reuse bool
	// stopReason is the real reason the waiting phase ended: condition, stable,
	// timeout or max_samples. It is fixed before the verification acquisition.
	stopReason string
}

// waitPublication is one completed verification acquisition: what was
// published, the quality fact that describes exactly that frame, and the
// single-frame conditions that hold on that same frame.
type waitPublication struct {
	public  *protocol.Observation
	quality *protocol.Quality
	obs     *observationState
}

// WaitFor waits for a compact target or a fixed stability gate on
// the current ordinary work flow and then delivers one new observation.
//
// The waiting phase never publishes: it only samples the target display in
// memory. The single commit point stays in publishTreeAttempt, so STOP, end, a
// client disconnect, a display-generation change or an over-age capture all
// still refuse the publication after the wait returned.
func (e *Engine) WaitFor(ctx context.Context, agent, p string,
	req *protocol.WaitForRequest) (finalResult *protocol.Result, finalErr *protocol.APIError) {
	if req == nil {
		return nil, protocol.Invalid("wait_for 请求缺失")
	}
	op, duplicate, apiErr := e.registerOperationCtx(ctx, p, agent, "wait_for")
	if apiErr != nil {
		return nil, apiErr
	}
	if duplicate != nil {
		return duplicate, nil
	}
	defer func() { e.applyFrozenResult(op, &finalResult) }()
	e.setOperationReference(op, referenceKind(req.Reference), req.Reference)
	e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
		r.ImageRequested = req.Image
	})
	if apiErr := req.ValidateOptions(); apiErr != nil {
		return e.finishObserveError(op, "admission", apiErr), nil
	}
	matcher, matcherErr := observation.CompileQuery(req.Target, req.State)
	if matcherErr != nil {
		return e.finishObserveError(op, "admission", matcherErr), nil
	}

	e.mu.Lock()
	op.diag.plan = diagnosisPlan(req)
	e.mu.Unlock()
	e.setControlActivity(op, controlWaitActivity(req))
	timeout := time.Duration(req.TimeoutSeconds) * time.Second
	work, forceFull, admissionErr := e.acquireWaitWork(op, agent, req.Reference, ctx, timeout)
	if admissionErr != nil {
		return e.finishObserveError(op, "admission", admissionErr), nil
	}
	defer e.releaseWork(work)

	// T0: admission is complete and the caller's own wait window starts here.
	started := time.Now()
	e.setOperationPhase(op, "wait")
	e.setWorkPhase(work, "wait_for.poll")

	session := e.sessionForWork(work)
	if session == nil {
		return e.finishObserveError(op, "wait", stoppedWaitError()), nil
	}
	e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
		r.OrigSessionEpoch = session.Epoch
	})
	run := &waitRun{stopReason: protocol.QualityStopNotSampled}
	trigger, candidate, pollErr := e.pollWaitConditions(work, session, req, matcher, run,
		started.Add(timeout))
	e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
		r.WaitHadValidSample = run.samples > 0
	})
	if pollErr != nil {
		return e.finishObserveError(op, "wait", pollErr), nil
	}
	e.setOperationPhase(op, "capture")
	e.setWorkPhase(work, "wait_for.capture")
	// Keep the display identity under which the waiting candidate was read.
	// A fresh session snapshot cannot reauthorize an old Preview after a
	// display-generation change; publication rechecks this original identity.
	if e.workRevoked(work) {
		return e.finishObserveError(op, "capture", stoppedWaitError()), nil
	}
	captureCtx, captureCancel := context.WithTimeout(work.Ctx, waitCaptureReserve)
	publication, captureErr := e.completeWaitCapture(captureCtx, work, session, candidate,
		req, run, forceFull, nil)
	captureCancel()
	// T2: the elapsed fact covers admission through publication, including the
	// verification acquisition.
	wait := &protocol.WaitResult{
		Trigger:   trigger,
		ElapsedMS: time.Since(started).Milliseconds(),
	}
	result := newResult(op)
	if captureErr != nil {
		// The acquisition may still return read-only image material of its own
		// failed tree; never replace that with a synthetic shape.
		if publication != nil && publication.public != nil {
			result.Observation = publication.public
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
		// The frozen trigger and the elapsed time stay visible; nothing was
		// published, so no condition can be reported as matched on a frame.
		result.Wait = wait
		e.setOperationWait(op, wait)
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
	result.Observation = publication.public
	waitEmpty := false
	if matcher != nil {
		// The winning historical baseline may have renumbered the preview.
		// Only the compact snapshot actually bound to this O can supply refs.
		wait.ObservationID = publication.public.ID
		q := matcher.Evaluate(publication.obs.Compact)
		setWaitCondition(wait, req, q)
		waitEmpty = wait.Condition == protocol.WaitConditionUnknown && !hasReadableCompactObject(publication.obs.Compact)
	}
	e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
		r.HasPublishedObs = true
		r.WaitEmptyTree = waitEmpty
		if publication.public != nil {
			r.PublishedObsID = publication.public.ID
			if publication.public.Image != nil && publication.public.Image.Error != nil {
				r.ImageErrorCode = publication.public.Image.Error.Code
			}
		}
	})
	result.Wait = wait
	e.setOperationWait(op, wait)
	e.logWaitDone(op.ID, trigger, run, started)
	e.finishOperation(op, "", "finished", nil)
	e.projectResultRecovery(op, result)
	return result, nil
}

func setWaitCondition(wait *protocol.WaitResult, req *protocol.WaitForRequest, q observation.QueryResult) {
	wait.Condition = q.Condition(req.EffectiveUntil())
	if q.Readable {
		wait.Matches, wait.Total = q.Matches, new(q.Total)
		if req.State != nil {
			wait.TargetTotal = new(q.TargetTotal)
		}
		if q.UnknownTotal > 0 {
			wait.Unknown, wait.UnknownTotal = q.Unknown, new(q.UnknownTotal)
		}
		wait.Truncated = q.Total > len(q.Matches) || q.UnknownTotal > len(q.Unknown)
	}
}

// hasReadableCompactObject reports whether compact carries at least one
// non-root, non-context object (computed outside e.mu on the already-published
// immutable snapshot).
func hasReadableCompactObject(compact *protocol.ReadTree) bool {
	if compact == nil || compact.Root == nil {
		return false
	}
	var walk func(n *protocol.ReadNode) bool
	walk = func(n *protocol.ReadNode) bool {
		if n == nil {
			return false
		}
		if n != compact.Root && !n.Context {
			return true
		}
		for _, child := range n.Children {
			if walk(child) {
				return true
			}
		}
		return false
	}
	return walk(compact.Root)
}

func (e *Engine) logWaitDone(id, trigger string, run *waitRun, started time.Time) {
	e.log.Event(eventlog.Debug, "wait.done",
		eventlog.Str("operation_id", id),
		eventlog.Str("trigger", trigger),
		eventlog.Int("samples", run.samples),
		eventlog.Bool("stable", run.consecutive >= e.cfg.Wait.StableFrames),
		eventlog.Duration("ms", time.Since(started)))
}

// pollWaitConditions runs the waiting phase. It returns the frozen trigger and,
// only when a condition or the stability gate actually held, the frame to
// publish. A timeout or sample-guard exit may still return the last successful
// poll frame for terminal_reuse; a pure sleep, a revoked wait or a run whose
// last attempt failed returns a nil candidate, which the verification
// acquisition re-reads exactly once.
func (e *Engine) pollWaitConditions(work *workState, session *sessionState,
	req *protocol.WaitForRequest, matcher *observation.Query, run *waitRun, deadline time.Time) (string, *waitFrame, *protocol.APIError) {
	policy := e.cfg.Wait
	conditioned := matcher != nil
	if !conditioned && !req.Stable {
		// Pure sleep: one terminal acquisition is the only device work.
		if !pauseInterruptible(work.Ctx, time.Until(deadline)) {
			return "", nil, stoppedWaitError()
		}
		return protocol.WaitTriggerElapsed, nil, nil
	}
	failStreak := 0
	for {
		if work.Ctx.Err() != nil || e.workRevoked(work) {
			return "", nil, stoppedWaitError()
		}
		if time.Until(deadline) <= 0 {
			run.stopReason = protocol.QualityStopTimeout
			return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
		}
		// The guard counts valid readable frames only, so a device that never
		// produces a frame is bounded by its own deadline, not by this counter.
		if run.samples >= policy.MaxSamples {
			run.stopReason = protocol.QualityStopMaxSamples
			return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
		}

		frame, frameTimeout, attempted := e.sampleWaitFrame(work, session, deadline, req.Stable)
		if frame == nil {
			// A slow (capped) read, a device error, a Preview/digest failure or
			// a display-probe failure all end the chain: a frame read before the
			// failed attempt is never published as still-fresh evidence. Running
			// out of the caller's window before a read starts is not an attempt,
			// so it must not invalidate the last success.
			if attempted {
				run.lastFrame = nil
			}
			if work.Ctx.Err() != nil {
				return "", nil, stoppedWaitError()
			}
			// Running out of the caller's own window is never a device failure.
			if time.Until(deadline) <= 0 {
				if req.Stable && attempted {
					// An attempted failure breaks the content-stability chain
					// even when the caller's deadline expires on the same return.
					run.consecutive = 0
				}
				run.stopReason = protocol.QualityStopTimeout
				return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
			}
			// A frame that hit only its own single-read cap is a transient miss:
			// it resets the stability counter but never the caller's deadline.
			run.consecutive = 0
			failStreak++
			if !frameTimeout && failStreak >= policy.ProbeOnFailStreak {
				remProbe := min(probeOnFailTimeout, time.Until(deadline))
				if remProbe <= 0 {
					run.stopReason = protocol.QualityStopTimeout
					return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
				}
				probeCtx, cancel := context.WithTimeout(work.Ctx, remProbe)
				state, probeErr := e.dev.ProbeDisplay(probeCtx, displayTarget(session.Display))
				cancel()
				switch {
				case probeErr == nil && state.Exists:
					failStreak = 0
				case work.Ctx.Err() != nil:
					return "", nil, stoppedWaitError()
				case time.Until(deadline) <= 0:
					run.stopReason = protocol.QualityStopTimeout
					return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
				default:
					return "", nil, protocol.NewError(503, protocol.CodeDisplayUnavailable,
						"目标屏幕不可用")
				}
			}
			if !pauseInterruptible(work.Ctx, min(policy.MinDwell, time.Until(deadline))) {
				return "", nil, stoppedWaitError()
			}
			continue
		}

		failStreak = 0
		if run.consecutive > 0 && frame.digest == run.lastDigest {
			run.consecutive++
		} else {
			run.consecutive = 1
		}
		run.samples++
		run.lastDigest = frame.digest
		// Only the latest successful attempt may be reused, so the candidate is
		// replaced on every readable frame and cleared on every failure above.
		run.lastFrame = frame

		// Stability counts all good frames. Only the current frame needs to
		// satisfy the target, so there is no query work before the gate opens.
		if !req.Stable || run.consecutive >= policy.StableFrames {
			if !conditioned {
				if !time.Now().Before(deadline) {
					run.stopReason = protocol.QualityStopTimeout
					return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
				}
				run.stopReason = protocol.QualityStopStable
				return protocol.WaitTriggerStable, frame, nil
			}
			if work.Ctx.Err() != nil {
				return "", nil, stoppedWaitError()
			}
			q, err := matcher.EvaluateContext(work.Ctx, observation.ProjectCompactTreeWithDecorations(frame.tree, frame.decorations))
			if err != nil || work.Ctx.Err() != nil {
				return "", nil, stoppedWaitError()
			}
			if time.Until(deadline) <= 0 {
				run.stopReason = protocol.QualityStopTimeout
				return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
			}
			if q.Condition(req.EffectiveUntil()) == protocol.WaitConditionMet {
				run.stopReason = protocol.QualityStopCondition
				return req.EffectiveUntil(), frame, nil
			}
		}

		// The quiet window is a minimum distance between two sample starts; a
		// read that already took longer than the window is not padded.
		gap := policy.MinDwell - time.Since(frame.capture.CapturedAt)
		if gap <= 0 {
			continue
		}
		remaining := time.Until(deadline)
		if gap >= remaining {
			if !pauseInterruptible(work.Ctx, remaining) {
				return "", nil, stoppedWaitError()
			}
			run.stopReason = protocol.QualityStopTimeout
			return protocol.WaitTriggerTimeout, e.terminalReuse(run), nil
		}
		if !pauseInterruptible(work.Ctx, gap) {
			return "", nil, stoppedWaitError()
		}
	}
}

// terminalReuse returns the frame selected for a terminal_reuse publication, or
// nil when the verification acquisition must read a fresh terminal frame.
//
// The frame qualifies only when the most recent polling attempt succeeded (a
// later failure cleared it), it is still inside the publish age at selection
// time, and the waiting phase ended by its frozen timeout or sample guard. A
// revocation, lease loss or work loss ends the poll with an error before this
// selector; the commit gate re-checks all of them, the display identity and the
// age again.
func (e *Engine) terminalReuse(run *waitRun) *waitFrame {
	if run == nil || run.lastFrame == nil {
		return nil
	}
	if time.Since(run.lastFrame.capture.CapturedAt) > e.cfg.CaptureMaxAge {
		return nil
	}
	run.reuse = true
	return run.lastFrame
}

// sampleWaitFrame reads, projects and digests exactly one poll frame under the
// lesser of the caller's remaining window and the fixed single-read cap. The
// second result reports whether the failure was that cap rather than a device
// or tree failure. The third result reports whether a device read was actually
// attempted: a window that expired before the read started is not a failed
// attempt and must not invalidate the previous successful frame.
func (e *Engine) sampleWaitFrame(work *workState, session *sessionState,
	deadline time.Time, stable bool) (*waitFrame, bool, bool) {
	now := time.Now()
	if !now.Before(deadline) {
		return nil, false, false
	}
	if capEnd := now.Add(e.cfg.Wait.FrameTimeout); capEnd.Before(deadline) {
		deadline = capEnd
	}
	frameCtx, cancel := context.WithDeadline(work.Ctx, deadline)
	defer cancel()
	startedCapture := time.Now()
	cap, apiErr := e.readPollCapture(frameCtx, session)
	e.finishStage(work, stageCapture, startedCapture)
	if apiErr != nil {
		return nil, frameCtx.Err() != nil, true
	}
	startedProjection := time.Now()
	projection, projectErr := work.Projector.Preview(&cap)
	e.finishStage(work, stageProjection, startedProjection)
	if projectErr != nil {
		return nil, false, true
	}
	digest, digestErr := waitDigestOf(&cap, projection.Tree, stable)
	if digestErr != nil {
		return nil, false, true
	}
	// Preview and digest are synchronous CPU work. A late frame cannot
	// open the stability gate or survive as the last reusable sample.
	if frameCtx.Err() != nil || !time.Now().Before(deadline) {
		return nil, true, true
	}
	return &waitFrame{capture: cap, tree: projection.Tree, decorations: projection.DecorationSource, digest: digest}, false, true
}

// completeWaitCapture runs the verification acquisition that publishes the one
// new observation and returns the quality fact of exactly that frame.
//
// A matched or reused candidate frame is never re-read from the device: a
// second read could no longer satisfy the condition, and it would break the
// stability result the caller was promised. Only a wait that ended without a
// reusable candidate reads the terminal frame itself, exactly once. All three
// sources share projectCapture and the single publishTreeAttempt commit gate.
func (e *Engine) completeWaitCapture(ctx context.Context, work *workState,
	session *sessionState, candidate *waitFrame, req *protocol.WaitForRequest,
	run *waitRun, forceFull bool, act *actWaitCommit) (*waitPublication, *protocol.APIError) {
	source := waitFrameTerminalCapture
	if candidate != nil {
		source = waitFrameMatched
		if run.reuse {
			source = waitFrameTerminalReuse
		}
	}
	phase := "wait_for"
	var previous *observationState
	if act != nil {
		phase, previous = "act.wait", act.previous
	}
	publication := &waitPublication{}
	formatter := e.publicTimeFormatterSnapshot()

	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	probe, probeErr := e.dev.ProbeDisplay(probeCtx, displayTarget(session.Display))
	cancel()
	if probeErr != nil || !probe.Exists {
		coreErr := protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用")
		if !req.Image {
			return publication, coreErr
		}
		// No image can be read without a bound target surface.
		imageErr := protocol.NewError(503, protocol.CodeImageCapture, "目标屏幕不可用")
		publication.public = failedObservation(coreErr, imageFailure(imageErr), nil)
		return publication, coreErr
	}
	// The probe may already carry the confirmed geometry of a completed
	// rotation whose heartbeat has not reached the session yet. It is the best
	// available geometry for a read-only image when the tree read fails.
	effectiveDisplay := session.Display
	if probe.HasGeometry {
		effectiveDisplay.Width, effectiveDisplay.Height, effectiveDisplay.Rotation =
			probe.Width, probe.Height, probe.Rotation
	}

	attempt := &imageAttempt{}
	if act != nil && work.visual != nil {
		work.visual.postSFID, work.visual.imageRequested = probe.SFID, req.Image
		work.visual.end = act.deadline
	}
	if req.Image {
		var reuse *visualReuse
		if act != nil {
			reuse = e.beginVisualReuse(work, session.Display, probe.SFID)
		}
		var imageErr *protocol.APIError
		attempt, imageErr = e.readImageForAcquisition(ctx, work, session, phase, probe.SFID)
		if reuse != nil {
			e.endVisualReuse(work, reuse, attempt)
		}
		if imageErr != nil {
			publication.public = failedObservation(imageErr, imageFailure(attempt.err), nil)
			return publication, imageErr
		}
	}

	var (
		tree    *treeAttempt
		coreErr *protocol.APIError
	)
	if candidate != nil {
		// The frame that satisfied the condition is published as it was read;
		// the projection is local CPU work and never touches the device again.
		tree, coreErr = e.projectCaptureContext(ctx, work, phase, candidate.capture)
	} else {
		tree, coreErr = e.captureTree(ctx, work, session, phase)
		if tree != nil {
			absorbWaitTerminalFrame(run, tree, req.Stable)
		}
	}
	publication.quality = waitQualityOf(e.cfg.Wait, run, source)
	if tree == nil {
		startedImage := time.Now()
		e.encodeImageForDisplay(attempt, effectiveDisplay)
		e.finishStage(work, stageImage, startedImage)
		if attempt.meta != nil {
			attempt.meta.CapturedAt = formatter.formatSeconds(attempt.source.CapturedAt)
			attempt.meta.Base64 = encodeBase64(attempt.data)
			screen := screenOf(effectiveDisplay)
			publication.public = failedObservation(coreErr, attempt.meta, screen)
			return publication, coreErr
		}
		if !req.Image {
			return publication, coreErr
		}
		if attempt.err == nil {
			attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "图片编码失败")
		}
		publication.public = failedObservation(coreErr, imageFailure(attempt.err), nil)
		return publication, coreErr
	}

	startedImage := time.Now()
	e.encodeImageForDisplay(attempt, tree.capture.Display)
	e.finishStage(work, stageImage, startedImage)
	if attempt.meta != nil {
		if staleErr := e.staleImage(attempt.source, tree.capture.CapturedAt); staleErr != nil {
			attempt.meta, attempt.data = nil, nil
			attempt.err = staleErr
		}
	}
	status := "complete"
	var image *protocol.ImageMeta
	switch {
	case attempt.meta != nil:
		attempt.meta.ReadOnly = false
		attempt.meta.Screen = nil
		attempt.meta.Error = nil
		attempt.meta.CapturedAt = formatter.formatSeconds(attempt.source.CapturedAt)
		attempt.meta.Base64 = encodeBase64(attempt.data)
		image = attempt.meta
		e.log.EventCtx(work.Ctx, eventlog.Debug, "observation.image",
			eventlog.Str("operation_id", work.OperationID),
			eventlog.Int("width", attempt.meta.Width),
			eventlog.Int("height", attempt.meta.Height),
			eventlog.Int("bytes", len(attempt.data)),
			eventlog.Duration("ms", time.Since(attempt.source.CapturedAt)))
	case req.Image:
		status = "partial"
		if attempt.err == nil {
			attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "图片编码失败")
		}
		image = imageFailure(attempt.err)
		e.log.EventCtx(work.Ctx, eventlog.Warn, "observation.image",
			eventlog.Str("operation_id", work.OperationID),
			eventlog.Str("code", attempt.err.Code), eventlog.Bool("available", attempt.read))
	}

	base := tree.capture.CapturedAt
	if attempt.meta != nil && attempt.source.CapturedAt.Before(base) {
		base = attempt.source.CapturedAt
	}
	public, obs, publishErr := e.publishTreeAttempt(work, session, phase, tree, base,
		treeSelection{forceFull: forceFull || req.Full, actWait: act}, status, image, publication.quality, previous)
	e.logQuality(work.OperationID, phase, public, publication.quality)
	if publishErr != nil {
		return publication, publishErr
	}
	publication.public = public
	publication.obs = obs
	return publication, nil
}

// absorbWaitTerminalFrame lets the terminal frame of a timed-out wait take part
// in the same comparison the waiting phase used. A run without any valid frame
// stays exactly not_sampled: a pure sleep never sampled anything.
func absorbWaitTerminalFrame(run *waitRun, tree *treeAttempt, stable bool) {
	if run.samples == 0 {
		return
	}
	digest, err := waitDigestOf(&tree.capture, tree.projection.Tree, stable)
	if err != nil {
		run.consecutive = 0
		if stable {
			// A content digest failure is not a readable terminal sample.
			return
		}
		// Tree-digest failures keep the existing stable=false accounting so
		// its state, samples and stop_reason remain unchanged.
	} else if run.consecutive > 0 && digest == run.lastDigest {
		run.consecutive++
	} else {
		run.consecutive = 1
		run.lastDigest = digest
	}
	run.samples++
}

// waitQualityOf projects one waiting phase onto the quality of exactly the frame
// that is published. A matched candidate keeps the condition/stable comparison
// it was chosen by; a reused terminal frame reports the comparison the run
// already contains without counting the frame again; a re-read terminal frame
// has already been folded into the run by the caller.
func waitQualityOf(policy WaitPolicy, run *waitRun, source waitFrameSource) *protocol.Quality {
	if run == nil {
		return &protocol.Quality{
			State: protocol.QualityUnknown, Samples: 0,
			StopReason: protocol.QualityStopNotSampled,
		}
	}
	if source == waitFrameMatched {
		switch {
		case run.consecutive >= policy.StableFrames:
			return &protocol.Quality{
				State: protocol.QualityStable, Samples: run.samples,
				StopReason: protocol.QualityStopStable,
			}
		case run.samples >= 2:
			return &protocol.Quality{
				State: protocol.QualityUnstable, Samples: run.samples,
				StopReason: protocol.QualityStopCondition,
			}
		default:
			return &protocol.Quality{
				State: protocol.QualityUnknown, Samples: run.samples,
				StopReason: protocol.QualityStopCondition,
			}
		}
	}
	if source == waitFrameTerminalReuse {
		// The frame is already one of the counted samples; only the frozen stop
		// reason of the waiting phase describes why the run ended.
		stopReason := run.stopReason
		switch stopReason {
		case protocol.QualityStopTimeout, protocol.QualityStopMaxSamples:
		default:
			// Defensive: reuse is selected only on a timeout or a sample-guard
			// exit, and an empty reason must never escape as an enum gap.
			stopReason = protocol.QualityStopTimeout
		}
		switch {
		case run.consecutive >= policy.StableFrames:
			return &protocol.Quality{
				State: protocol.QualityStable, Samples: run.samples,
				StopReason: protocol.QualityStopStable,
			}
		case run.samples >= 2:
			return &protocol.Quality{
				State: protocol.QualityUnstable, Samples: run.samples,
				StopReason: stopReason,
			}
		default:
			return &protocol.Quality{
				State: protocol.QualityUnknown, Samples: run.samples,
				StopReason: stopReason,
			}
		}
	}
	if run.samples == 0 {
		return &protocol.Quality{
			State: protocol.QualityUnknown, Samples: 0,
			StopReason: protocol.QualityStopNotSampled,
		}
	}
	stopReason := run.stopReason
	switch stopReason {
	case protocol.QualityStopTimeout, protocol.QualityStopMaxSamples:
	default:
		// Defensive: a run without a candidate ended by its deadline or by the
		// sample guard, and an empty reason must never escape as an enum gap.
		stopReason = protocol.QualityStopTimeout
	}
	switch {
	case run.consecutive >= policy.StableFrames:
		return &protocol.Quality{
			State: protocol.QualityStable, Samples: run.samples,
			StopReason: protocol.QualityStopStable,
		}
	case run.samples >= 2:
		return &protocol.Quality{
			State: protocol.QualityUnstable, Samples: run.samples,
			StopReason: stopReason,
		}
	default:
		return &protocol.Quality{
			State: protocol.QualityUnknown, Samples: run.samples,
			StopReason: stopReason,
		}
	}
}

// encodeBase64 is the transport carrier of one already-encoded image.
func encodeBase64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

// stoppedWaitError is the controlled revocation fact of a condition wait. It is
// the same code every other work tool reports and never the read-only query
// cancellation vocabulary.
func stoppedWaitError() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeStopped, "等待已撤销")
}
