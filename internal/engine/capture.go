package engine

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"sort"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

func displayTarget(display device.Display) device.DisplayTarget {
	if display.ID == 0 || display.Generation == "" {
		return device.DisplayTarget{}
	}
	return device.DisplayTarget{ID: display.ID, Generation: display.Generation}
}

// waitDisplayExists polls the display identity for a bounded grace period.
// SurfaceFlinger/DisplayManager can expose a newly created display a moment
// after the App reports it; a single transient miss is not absence. The first
// polls use short steps so a fast registration is observed immediately, then
// the interval settles at 150ms.
func (e *Engine) waitDisplayExists(ctx context.Context, target device.DisplayTarget,
	timeout time.Duration) (device.DisplayState, error) {
	deadline := time.Now().Add(timeout)
	steps := []time.Duration{40 * time.Millisecond, 80 * time.Millisecond, 150 * time.Millisecond}
	poll := 0
	var lastErr error
	for {
		probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		state, err := e.dev.ProbeDisplay(probeCtx, target)
		cancel()
		if err == nil && state.Exists {
			return state, nil
		}
		lastErr = err
		if time.Now().After(deadline) || ctx.Err() != nil {
			return device.DisplayState{}, lastErr
		}
		step := steps[len(steps)-1]
		if poll < len(steps) {
			step = steps[poll]
		}
		poll++
		timer := time.NewTimer(step)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return device.DisplayState{}, lastErr
		}
	}
}

// displayConfirmedAbsent requires two consecutive definitive absence probes so
// a transient listing gap is never reported as physical release.
func (e *Engine) displayConfirmedAbsent(ctx context.Context, target device.DisplayTarget) (bool, bool) {
	ctx = e.bindCleanupReadGeneration(ctx)
	if device.TransportGenerationOf(ctx) == 0 {
		return false, false
	}
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return false, false
			}
		}
		absent, known := e.displayAbsent(ctx, target)
		if !known {
			return false, false
		}
		if !absent {
			return false, true
		}
	}
	return true, true
}

// imageAttempt is the single source read and the single output encode of one
// acquisition. It is local to the call: neither the source bytes nor the
// encoded bytes are retained in the observation history.
type imageAttempt struct {
	read   bool
	source device.ImageSource
	meta   *protocol.ImageMeta
	data   []byte
	err    *protocol.APIError
	// rawErr keeps the original encoder error so the acquisition can tell a
	// pure geometry refusal (imaging.ErrGeometry) apart from every other
	// encode failure and re-encode once against the tree geometry.
	rawErr error
}

// imageEncodeOutcome is the single result of one background encode. The
// goroutine never writes the attempt; the caller applies the outcome only at
// the aggregation point after every STOP gate.
type imageEncodeOutcome struct {
	elapsed time.Duration
	meta    *protocol.ImageMeta
	data    []byte
	err     error
	// rawErr is the exact encoder error before mapping to the public code.
	rawErr error
}

// awaitImageEncode aggregates the optional background encode. A nil channel
// (no image, failed read or no encoder) returns immediately. A revoked work or
// an ended context never waits for the goroutine.
func (e *Engine) awaitImageEncode(ctx context.Context, work *workState,
	encodeCh <-chan imageEncodeOutcome, attempt *imageAttempt) bool {
	if encodeCh == nil {
		return true
	}
	select {
	case res := <-encodeCh:
		if e.workRevoked(work) || ctx.Err() != nil {
			return false
		}
		e.recordStage(work, stageImage, res.elapsed)
		applyImageEncodeOutcome(attempt, res)
		return true
	case <-ctx.Done():
		return false
	}
}

// applyImageEncodeOutcome maps one encode result onto the attempt with the same
// errors as the synchronous encoder.
func applyImageEncodeOutcome(attempt *imageAttempt, res imageEncodeOutcome) {
	if res.err != nil {
		attempt.rawErr = res.err
		attempt.err = imageEncodeError(res.err)
		return
	}
	attempt.rawErr = nil
	if res.meta == nil || len(res.data) == 0 {
		attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "图片编码结果为空")
		return
	}
	attempt.meta = res.meta
	attempt.data = res.data
}

// treeAttempt is one complete public tree candidate plus its source capture.
// The compact read tree and its canonical bytes are produced once, outside the
// state lock, and never recomputed at commit time. The action comparison
// is derived before baseline selection.
type treeAttempt struct {
	evidence     *evidenceAttempt
	evidenceCtx  context.Context
	capture      device.Capture
	projection   *Projection
	compact      *protocol.ReadTree
	compactBytes []byte
	cost         int
	// commit publishes the candidate's continuity state. It runs at the single
	// commit point; a rejected candidate is simply dropped.
	commit func()
}

// treeSelection is the publication policy of one acquisition. The zero value
// selects from every eligible confirmed full in the baseline pool. forceFull
// bypasses that selection, while allowedBaseID restricts it to the one full the
// caller actually referenced.
type treeSelection struct {
	actWait       *actWaitCommit
	forceFull     bool
	allowedBaseID string
}

// Each baseline describes the same numbered compact tree.
type baselineDeltaCandidate struct {
	baseline   *baselineState
	delta      *protocol.ReadDelta
	deltaBytes int
	current    bool
}

// planPublicationRetention is a test seam for deterministically exercising the
// post-planning commit checks. Production always uses the bounded dry-run.
var planPublicationRetention = (*Engine).planRetentionWithPoolPressureLocked

// captureAndPublish performs one complete read-only acquisition and, if all
// commit gates still hold, publishes exactly one new observation. The capture
// and tree work happen outside the state lock.
//
// wantImage asks for one additional read of the same target surface. The image
// and the tree share the single commit below: the image is never published on
// its own, and an image failure never aborts a valid tree. A failed tree leaves
// the image as read-only material without an observation identity.
func (e *Engine) captureAndPublish(ctx context.Context, work *workState, session *sessionState,
	forceFull bool, wantImage bool, phase string,
	previousObs *observationState) (*protocol.Observation, *observationState, *protocol.APIError) {
	return e.captureAndPublishWithOptions(ctx, work, session, forceFull, wantImage, phase,
		previousObs, previousObs, nil, false)
}

// captureAndPublishWithSettle is captureAndPublish with one explicit settle
// policy. A nil policy resolves the fixed policy from the phase and the work's
// action classification; an explicit policy is used by the text-partial
// fallback, whose acquisition belongs to the write tier even when the original
// text request was a submission.
func (e *Engine) captureAndPublishWithSettle(ctx context.Context, work *workState, session *sessionState,
	forceFull bool, wantImage bool, phase string, previousObs *observationState,
	explicit *SettlePolicy) (*protocol.Observation, *observationState, *protocol.APIError) {
	return e.captureAndPublishWithOptions(ctx, work, session, forceFull, wantImage, phase,
		previousObs, previousObs, explicit, false)
}

// captureAndPublishWithOptions separates sparsePrev (used solely as the sparse
// continuation baseline) from previousObs (which controls tree_change /
// visual_change diff emission).
func (e *Engine) captureAndPublishWithOptions(ctx context.Context, work *workState, session *sessionState,
	forceFull bool, wantImage bool, phase string, previousObs, sparsePrev *observationState,
	explicit *SettlePolicy, allowOpenSparse bool) (*protocol.Observation, *observationState, *protocol.APIError) {
	e.setWorkPhase(work, phase+".capture")
	snapshot := e.sessionForWork(work)
	if session == nil || snapshot == nil || snapshot.Epoch != session.Epoch {
		return nil, nil, protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	}
	session = snapshot
	formatter := e.publicTimeFormatterSnapshot()
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	probe, probeErr := e.dev.ProbeDisplay(probeCtx, displayTarget(session.Display))
	cancel()
	if probeErr != nil || !probe.Exists {
		coreErr := protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用")
		if !wantImage {
			return nil, nil, coreErr
		}
		// No image can be read without a bound target surface.
		imageErr := protocol.NewError(503, protocol.CodeImageCapture, "目标屏幕不可用")
		return failedObservation(coreErr, imageFailure(imageErr), nil), nil, coreErr
	}
	// The probe may already know the confirmed logical geometry of the display
	// (a completed rotation whose heartbeat has not arrived yet). It is the
	// best available geometry for the optimistic background encode.
	effectiveDisplay := session.Display
	if probe.HasGeometry {
		effectiveDisplay.Width, effectiveDisplay.Height, effectiveDisplay.Rotation =
			probe.Width, probe.Height, probe.Rotation
	}

	// A phase with a settle policy waits for a converged tree before anything
	// else is read. The settle loop must not sit between the image read and the
	// tree read: it would stretch the fixed image/tree span and turn a valid
	// acquisition into image_stale.
	policy := e.settlePolicyForSession(phase, work, session, explicit)
	var (
		attempt = &imageAttempt{}
		run     *settleRun
		tree    *treeAttempt
		coreErr *protocol.APIError
	)
	// encodeCh is non-nil only while one background encode owns the source.
	// A nil channel means there is no producer (no image, failed read or no
	// encoder), so the aggregation below never blocks.
	var encodeCh <-chan imageEncodeOutcome
	if policy.Enabled {
		guard := newSettleSparseGuard(phase, policy, sparsePrev, allowOpenSparse)
		if work.uncertain != nil && work.completionUnknown {
			run = &settleRun{started: work.SettleAnchor, completion: &completionSamples{guard: guard}}
			coreErr = e.sampleCompletion(ctx, work, session, run, wantImage)
		} else {
			run, coreErr = e.settleCaptureWithGuard(ctx, work, session, phase, policy, guard)
		}
		if coreErr != nil && coreErr.Code == protocol.CodeStopped {
			// Revoked work never publishes an observation.
			return nil, nil, coreErr
		}
		if run != nil && run.frame != nil {
			// The settled frame already carries its confirmed DisplayEvidence
			// geometry; it is the freshest authority before the tree read.
			effectiveDisplay = run.frame.capture.Display
		}
	}
	encodedDisplay := effectiveDisplay
	if wantImage {
		var reuse *visualReuse
		if previousObs != nil && phase == "act" {
			reuse = e.beginVisualReuse(work, session.Display, probe.SFID)
		}
		attempt = e.readImage(ctx, work, phase, probe.SFID)
		if reuse != nil {
			e.endVisualReuse(work, reuse, attempt)
		}
		if e.workRevoked(work) || ctx.Err() != nil {
			return nil, nil, protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
		}
		if attempt.read {
			if run != nil {
				run.imageAt = attempt.source.CapturedAt
			}
			// Start the pure-CPU encode before the target verification so the
			// image surface check and the refreshed tree overlap it. The
			// goroutine reads only immutable values and never touches engine
			// state, the attempt or the session.
			if attempt.err == nil && e.imaging != nil {
				ch := make(chan imageEncodeOutcome, 1)
				encodeCh = ch
				source := attempt.source
				display := encodedDisplay
				maxLong := e.cfg.ImageMaxLongSide
				quality := e.cfg.ImageQuality
				maxBytes := e.cfg.MaxImageBytes
				go func() {
					encStart := time.Now()
					meta, data, err := e.imaging.Encode(source, display, maxLong, quality, maxBytes)
					ch <- imageEncodeOutcome{elapsed: time.Since(encStart), meta: meta, data: data, err: err, rawErr: err}
				}()
			}
			targetOK := e.verifyImageTarget(ctx, displayTarget(session.Display), probe.SFID)
			// A STOP during the verification wins over the surface result: a
			// canceled probe is not evidence that the target disappeared.
			if e.workRevoked(work) || ctx.Err() != nil {
				return nil, nil, protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
			}
			if !targetOK {
				attempt.meta, attempt.data, attempt.read = nil, nil, false
				attempt.err = protocol.NewError(503, protocol.CodeImageCapture,
					"截图期间目标屏幕身份已变化")
				imageErr := protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用")
				return failedObservation(imageErr, imageFailure(attempt.err), nil), nil, imageErr
			}
		}
	}
	if coreErr == nil {
		if run != nil {
			run.inSparse = false
			run.sparseExhausted = true
			tree, coreErr = e.captureSettledTree(ctx, work, session, phase, policy, run, wantImage)
		} else {
			tree, coreErr = e.captureTree(ctx, work, session, phase)
		}
	}
	// STOP and cancellation never wait for the background encode: its buffered
	// channel lets the goroutine finish and be collected on its own. This check
	// is unconditional because a canceled captureTree may be mapped to
	// hierarchy_failed while the context is already done.
	if e.workRevoked(work) || ctx.Err() != nil ||
		(coreErr != nil && coreErr.Code == protocol.CodeStopped) {
		return nil, nil, protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	}
	if !e.awaitImageEncode(ctx, work, encodeCh, attempt) {
		return nil, nil, protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	}
	if tree == nil {
		// The tree attempt failed. An already read image may be returned as
		// read-only material of this acquisition.
		if attempt.meta != nil {
			attempt.meta.CapturedAt = formatter.formatSeconds(attempt.source.CapturedAt)
			attempt.meta.Base64 = base64.StdEncoding.EncodeToString(attempt.data)
			screen := screenOf(encodedDisplay)
			return failedObservation(coreErr, attempt.meta, screen), nil, coreErr
		}
		if !wantImage {
			return nil, nil, coreErr
		}
		if attempt.err == nil {
			attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "图片编码失败")
		}
		return failedObservation(coreErr, imageFailure(attempt.err), nil), nil, coreErr
	}

	// A rotation between the optimistic encode and the tree read leaves the two
	// materials on different geometries. A pure geometry refusal proves the
	// image itself was read at the new size, so one re-encode against the tree
	// geometry is safe; a successfully encoded old-direction image must never be
	// attached to a new-direction tree.
	if errors.Is(attempt.rawErr, imaging.ErrGeometry) &&
		!sameScreenGeometry(encodedDisplay, tree.capture.Display) {
		attempt.err, attempt.rawErr = nil, nil
		startedImage := time.Now()
		e.encodeImageForDisplay(attempt, tree.capture.Display)
		e.finishStage(work, stageImage, startedImage)
	} else if attempt.meta != nil &&
		!sameScreenGeometry(encodedDisplay, tree.capture.Display) {
		attempt.meta, attempt.data = nil, nil
		attempt.err = protocol.NewError(503, protocol.CodeImageCapture, "截图与目标屏幕不匹配")
	}

	// The image was encoded exactly once, in parallel with the tree attempt,
	// whatever its outcome. Only an image read from the verified target
	// surface and close in time to the tree may be attached.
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
		attempt.meta.Base64 = base64.StdEncoding.EncodeToString(attempt.data)
		image = attempt.meta
		e.log.EventCtx(ctx, eventlog.Debug, "observation.image",
			eventlog.Str("operation_id", work.OperationID),
			eventlog.Int("width", attempt.meta.Width),
			eventlog.Int("height", attempt.meta.Height),
			eventlog.Int("bytes", len(attempt.data)),
			eventlog.Duration("ms", time.Since(attempt.source.CapturedAt)))
	case wantImage:
		// The tree is still a valid observation; only the requested image is
		// missing, so the observation is published as partial.
		status = "partial"
		if attempt.err == nil {
			attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "图片编码失败")
		}
		if work != nil {
			e.mu.Lock()
			if op := e.operations[work.OperationID]; op != nil {
				op.rec.ImageErrorCode = attempt.err.Code
				switch {
				case errors.Is(attempt.rawErr, imaging.ErrOutputTooLarge):
					op.rec.ImageErrorSource = imgErrOutputBudget
				case errors.Is(attempt.rawErr, imaging.ErrTooLarge):
					op.rec.ImageErrorSource = imgErrSourceLimit
				case attempt.read && attempt.err.Code == protocol.CodeImageCapture:
					op.rec.ImageErrorSource = imgErrPathConfirmed
				}
			}
			e.mu.Unlock()
		}
		image = imageFailure(attempt.err)
		e.log.EventCtx(ctx, eventlog.Warn, "observation.image",
			eventlog.Str("operation_id", work.OperationID),
			eventlog.Str("code", attempt.err.Code), eventlog.Bool("available", attempt.read))
	}

	// The observation is actionable only while both attached materials are: the
	// earlier of the tree read start and the image read start.
	base := tree.capture.CapturedAt
	if attempt.meta != nil && attempt.source.CapturedAt.Before(base) {
		base = attempt.source.CapturedAt
	}
	if previousObs != nil && phase == "act" && work.visual != nil {
		work.visual.postSFID = probe.SFID
		work.visual.imageRequested = wantImage
	}
	// Quality describes only the settle run, independently of visual sampling.
	quality := qualityOf(policy, run)
	public, obs, publishErr := e.publishTreeAttempt(work, session, phase, tree, base,
		treeSelection{forceFull: forceFull}, status, image, quality, previousObs)
	// The quality fact is recorded after the commit outcome is known and outside
	// the state lock; a failed commit never invents an observation id.
	e.logQuality(work.OperationID, phase, public, quality)
	return public, obs, publishErr
}

// Baseline pool policy. The current baseline stays eligible for twelve
// revisions, while every backup and every page-return probe stays inside ten.
// The pool keeps at most one current plus four backups, and all entries share
// the same strict age and tree-v8 size rules. A backup selected back into
// service becomes the current baseline and inherits the longer window from the
// next revision on; its selection itself still has to satisfy the backup span.
const (
	currentBaselineRevisionSpan = 12
	backupBaselineRevisionSpan  = 10
	maxBaselines                = 5
	maxBackupBaselines          = maxBaselines - 1
	maxBaselineAge              = 180 * time.Second
	baselineDeltaNumerator      = 8
	baselineDeltaDenominator    = 10
)

// publishTreeAttempt commits exactly one already-read frame as the session's
// current observation and returns its public projection. Multi-baseline delta
// selection and every commit gate live here, so the ordinary acquisition and
// the frame a rejected act delivers share one funnel: a candidate never reaches
// the public state unless the session, the work ownership, the display
// generation and the capture age all still hold at this moment. quality is the
// fixed quality fact of the attempt; the object is immutable per call and
// shared with the public projection.
//
// All eligible full baselines share the same current projection,
// encoded as tree v8 text and a delta is eligible only when it is strictly below
// 80% of the matching full block. The smallest eligible delta wins, with the
// current baseline and then the newer full breaking ties. If no candidate
// qualifies, the default full tree is published.
func (e *Engine) publishTreeAttempt(work *workState, session *sessionState, phase string,
	tree *treeAttempt, base time.Time, selection treeSelection,
	status string, image *protocol.ImageMeta, quality *protocol.Quality,
	previousObs *observationState) (*protocol.Observation, *observationState, *protocol.APIError) {
	stopped := protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	if tree == nil || tree.projection == nil || session == nil {
		return nil, nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	e.mu.Lock()
	currentSession := e.session
	if currentSession == nil || currentSession.State != SessionActive ||
		!e.workAuthorizedLocked(work, time.Now()) {
		e.mu.Unlock()
		return nil, nil, stopped
	}
	prior := e.current
	if prior != nil && (prior.SessionEpoch != currentSession.Epoch || prior.DisplayGeneration != currentSession.Display.Generation) {
		prior = nil
	}
	nextRevision := currentSession.Revision + 1
	// Snapshot the baselines usable by the revision being published. This is a
	// non-mutating filter: a rejected acquisition must not prune a baseline
	// that is still the base of the current observation, so the pool is only
	// rewritten after every commit gate has passed.
	pool := e.baselinePoolForRevisionLocked(nextRevision, time.Now())
	activeBaselineID := e.activeBaselineID
	previewObservationID := e.previewObservationIDLocked()
	e.mu.Unlock()

	if selection.forceFull {
		pool = nil
	} else if selection.allowedBaseID != "" {
		allowed := baselineWithID(pool, selection.allowedBaseID)
		if allowed == nil || !sameScreenGeometry(allowed.Screen, tree.capture.Display) {
			pool = nil
		} else {
			pool = []*baselineState{allowed}
		}
	}

	var priorTree *protocol.ReadTree
	if prior != nil {
		priorTree = prior.Compact
	}
	nodeCount, comparison, identity := diagnosisNodes(work.Ctx, priorTree, tree.compact)
	visualChange := ""
	compactSame, fullSame := false, false
	if previousObs != nil &&
		sameForeground(previousObs.Foreground, tree.capture.Foreground) &&
		sameScreenGeometry(previousObs.Screen, tree.capture.Display) {
		compactSame = observation.EqualCompactContent(previousObs.Compact, tree.compact)
		if compactSame && previousObs.Projection != nil {
			fullSame = observation.EqualPublicTreeContent(previousObs.Projection.Tree, tree.projection.Tree)
		}
		if (phase == "act" || selection.actWait != nil) && work.visual != nil {
			visualChange = e.compareActionVisual(work, previousObs, tree, compactSame)
		}
	}
	deltaStart := time.Now()
	var candidates []baselineDeltaCandidate
	if len(pool) > 0 {
		e.setWorkPhase(work, phase+".baseline")
		fullText, ok := treetext.EncodeFull(previewObservationID, tree.compact)
		if !ok {
			pool = nil
		}
		for _, baseline := range pool {
			if selection.actWait.expired(time.Now()) {
				return nil, nil, waitCaptureExpired()
			}
			if e.treeSelectionTerminated(work) {
				return nil, nil, stopped
			}
			// A cross-geometry baseline can never express a valid delta: the
			// first publication of a new geometry is always a full tree. The
			// pool itself is not pruned so a return to the old direction can
			// still reuse its historical baseline.
			if !sameScreenGeometry(baseline.Screen, tree.capture.Display) {
				continue
			}
			delta, deltaBytes, ok := e.deltaForFullSize(previewObservationID, baseline, tree.compact, len(fullText))
			if !ok {
				continue
			}
			candidates = append(candidates, baselineDeltaCandidate{
				baseline: baseline,
				delta:    delta, deltaBytes: deltaBytes,
				current: baseline.ObservationID == activeBaselineID,
			})
		}
	}

	sortBaselineDeltaCandidates(candidates)
	if len(pool) > 0 {
		e.finishStage(work, stageProjection, deltaStart)
	}
	if selection.actWait != nil {
		if err := selection.actWait.prepare(tree.compact); err != nil {
			return nil, nil, err
		}
	}

	if tree.evidence != nil {
		prepareEvidence(tree.evidenceCtx, tree.evidence, tree)
		e.prepareEvidenceManifest(tree.evidenceCtx, tree.evidence, tree, session)
	}
	preview := previewObservation(&tree.capture)
	e.setWorkPhase(work, phase+".commit")
	e.mu.Lock()
	if a := tree.evidence; a != nil && (e.evidence != a.slot || a.slot.removed || tree.evidenceCtx.Err() != nil || a.slot.ctx.Err() != nil || a.requestCtx.Err() != nil) {
		e.mu.Unlock()
		return nil, nil, stopped
	}
	now := time.Now()
	if e.session == nil || e.session.State != SessionActive ||
		!e.workAuthorizedLocked(work, now) {
		e.mu.Unlock()
		return nil, nil, stopped
	}
	// Bind publication to the captured material as well as the caller's session
	// snapshot. Some callers hold the live session pointer, which a display
	// report can update while projection is outside the lock.
	if e.session.Display.Generation != session.Display.Generation ||
		e.session.Display.ID != session.Display.ID ||
		e.session.Display.Generation != tree.capture.Display.Generation ||
		e.session.Display.ID != tree.capture.Display.ID {
		e.mu.Unlock()
		return nil, nil, protocol.NewError(409, protocol.CodeStaleScreen, "目标屏幕代次已变化；请先 observe 刷新页面并重新定位")
	}
	if now.Sub(tree.capture.CapturedAt) > e.cfg.CaptureMaxAge {
		e.mu.Unlock()
		return nil, nil, protocol.NewError(409, protocol.CodeStaleScreen, "节点采集已过期")
	}
	// Use one commit-time pool for choosing, protecting and retaining bases.
	// An entry that expired while the probes ran cannot back this observation.
	commitPool := e.baselinePoolForRevisionLocked(e.session.Revision+1, now)
	allocationPreviewValid := e.previewObservationIDLocked() == previewObservationID

	var (
		delta      *protocol.ReadDelta
		poolSource = "full"
		victims    []*observationState
		finalPool  []*baselineState
		fits       bool
	)
	if allocationPreviewValid {
		for _, candidate := range candidates {
			if e.treeSelectionTerminatedLocked(work, now) {
				e.mu.Unlock()
				return nil, nil, stopped
			}
			if baselineWithID(commitPool, candidate.baseline.ObservationID) == nil {
				continue
			}
			postPool := e.baselinePoolForActiveLocked(nextRevision,
				candidate.baseline.ObservationID, now)
			candidateVictims, candidatePool, candidateFits :=
				planPublicationRetention(e, tree.cost, postPool,
					candidate.baseline.ObservationID)
			postPlanNow := time.Now()
			if e.treeSelectionTerminatedLocked(work, postPlanNow) {
				e.mu.Unlock()
				return nil, nil, stopped
			}
			if postPlanNow.Sub(tree.capture.CapturedAt) > e.cfg.CaptureMaxAge {
				e.mu.Unlock()
				return nil, nil, protocol.NewError(409, protocol.CodeStaleScreen,
					"节点采集已过期")
			}
			if !e.baselineEligibleLocked(candidate.baseline, nextRevision,
				e.activeBaselineID, postPlanNow) {
				continue
			}
			candidatePool = e.postPlanBaselinePoolLocked(candidatePool, nextRevision,
				candidate.baseline.ObservationID, postPlanNow)
			if !candidateFits {
				continue
			}

			delta = candidate.delta
			if candidate.current {
				poolSource = "primary"
			} else {
				poolSource = "historical"
			}
			victims, finalPool, fits = candidateVictims, candidatePool, true
			break
		}
	}
	if !fits {
		// The default full is numbered from the projector's previous published
		// tree. A full commit clears the active pointer and leaves at most four
		// backups for the next confirmation.
		postPool := e.baselinePoolForActiveLocked(nextRevision, "", now)
		postPool = boundedBackupBaselinePool(postPool)
		victims, finalPool, fits = planPublicationRetention(e, tree.cost, postPool, "")
		postPlanNow := time.Now()
		if e.treeSelectionTerminatedLocked(work, postPlanNow) {
			e.mu.Unlock()
			return nil, nil, stopped
		}
		if postPlanNow.Sub(tree.capture.CapturedAt) > e.cfg.CaptureMaxAge {
			e.mu.Unlock()
			return nil, nil, protocol.NewError(409, protocol.CodeStaleScreen,
				"节点采集已过期")
		}
		if fits {
			finalPool = e.postPlanBaselinePoolLocked(finalPool, nextRevision, "", postPlanNow)
		}
	}
	if !fits {
		e.mu.Unlock()
		return nil, nil, budgetError("retained_snapshots", e.cfg.MaxRetainedSnapshotCostBytes)
	}
	publishedTreeChange := ""
	if previousObs != nil {
		switch {
		case compactSame && fullSame:
			publishedTreeChange = protocol.TreeChangeUnchanged
		case compactSame:
			publishedTreeChange = protocol.TreeChangeDetailOnly
		case delta != nil && delta.IsEmpty():
			publishedTreeChange = protocol.TreeChangeMatchedBase
			visualChange = ""
		}
	}
	prunedBaselines := baselineIDsMissingFrom(e.baselines, finalPool)
	retainedBefore := len(e.observations)
	commitAt := time.Now()
	if u := work.uncertain; u != nil {
		if e.operations[work.OperationID] != u.op || u.op.State != OperationRunning || !u.op.Claimed ||
			e.treeSelectionTerminatedLocked(work, commitAt) || !e.textStageAuthorizedLocked(work) ||
			!commitAt.Before(base.Add(e.cfg.ObservationLifetime)) || e.session.Display.Generation != session.Display.Generation || e.session.Display.ID != session.Display.ID {
			e.mu.Unlock()
			return nil, nil, stopped
		}
	}
	if a := selection.actWait; a != nil {
		op := e.operations[work.OperationID]
		if op == nil || op.State != OperationRunning || !work.actReadOnly || e.treeSelectionTerminatedLocked(work, commitAt) {
			e.mu.Unlock()
			return nil, nil, stopped
		}
		if a.expired(commitAt) {
			e.mu.Unlock()
			return nil, nil, waitCaptureExpired()
		}
	}
	e.baselines = finalPool
	e.session.Revision++
	observationID := e.nextObservationIDLocked()
	// The same commit instant decides both the renewed ordinary lease and the
	// observation's actionable window. The window starts at the earliest
	// material read and never extends past that renewed lease; an explicit
	// keepalive that ran before this commit is therefore re-raised only by the
	// ordinary publish renewal, and every already published O keeps its own
	// deadline.
	renewal := e.cfg.ActivityLeaseDuration
	if work.Kind == WorkStart {
		renewal = e.cfg.StartLeaseDuration
	}
	e.extendSessionLocked(commitAt, renewal)
	actionableUntil := base.Add(e.cfg.ObservationLifetime)
	if actionableUntil.After(e.session.ExpiresAt) {
		actionableUntil = e.session.ExpiresAt
	}
	if actionableUntil.Before(base) {
		actionableUntil = base
	}
	if e.current != nil && e.current.Status == ObservationReady {
		e.current.Status = ObservationRetired
		e.current.RetiredAt = commitAt
	}
	// The published frame is the geometry authority of the session. It
	// supersedes any older heartbeat geometry still pending for the work
	// position release, and the observation carries the frame's own display.
	geometryChanged := !sameScreenGeometry(e.session.Display, tree.capture.Display)
	e.session.Display.Width = tree.capture.Display.Width
	e.session.Display.Height = tree.capture.Display.Height
	e.session.Display.Rotation = tree.capture.Display.Rotation
	e.session.pendingAppGeometry = nil
	if geometryChanged {
		e.logDisplayGeometryChangedLocked(e.session.Display, "capture")
	}
	if op := e.operations[work.OperationID]; op != nil {
		op.ObservationID = observationID
		if a := selection.actWait; a != nil {
			a.bindLocked(op, observationID, commitAt)
		}
	}
	obs := &observationState{
		ID: observationID, Origin: e.session.Origin, Revision: e.session.Revision,
		Agent: e.session.Agent, SessionEpoch: e.session.Epoch,
		DisplayID: e.session.Display.ID, DisplayGeneration: e.session.Display.Generation,
		CapturedAt: tree.capture.CapturedAt, ActionableUntil: actionableUntil,
		Quality: quality,
		Screen:  tree.capture.Display, Foreground: tree.capture.Foreground,
		Projection: tree.projection, Compact: tree.compact, Cost: tree.cost,
		Status: ObservationReady, Full: delta == nil,
	}
	frame := &diagFrame{obs: protocol.DiagnosisObservation{ID: obs.ID, Status: status}, quality: quality, tree: protocol.DiagnosisTree{Format: "full", Nodes: nodeCount, TreeChange: publishedTreeChange}, comparison: comparison, identity: identity, visual: visualChange}
	if delta != nil {
		frame.tree.Format = "delta"
		frame.tree.Base = delta.Base
	}
	if image != nil {
		frame.obs.ImageMissing = new(image.Error != nil)
		if image.Error != nil {
			frame.obs.ImageError = image.Error.Code
		}
	}
	e.commitDiagnosisFrameLocked(work, obs, prior, frame)
	for _, victim := range victims {
		delete(e.observations, victim.ID)
	}
	// The candidate's continuity state becomes visible only here: every commit
	// gate and the retention dry-run already passed.
	if tree.commit != nil {
		tree.commit()
	}
	// Only a delta keeps an active baseline. A published full tree clears it
	// until the next confirmed full observation; the pool itself stays.
	if delta != nil {
		e.activeBaselineID = delta.Base
	} else {
		e.activeBaselineID = ""
	}
	if tree.evidence != nil {
		e.commitEvidenceLocked(tree.evidence, obs, commitAt)
	}
	e.current = obs
	e.commitPreviewObservationLocked(preview)
	e.observations[observationID] = obs
	if u := work.uncertain; u != nil {
		if old := e.observations[work.ClaimedO]; old != nil && old.ClaimedBy == u.op.ID && old.Status == ObservationClaimed {
			old.Status = ObservationRetired
			old.RetiredAt = commitAt
		}
		u.op.Delivered = true
		e.actWatchFreezeLocked(u.op, false)
		e.finishOperationLocked(u.op, OutcomeUncertain, u.phase, u.err)
	}
	e.pruneObservationsLocked()
	prunedObservations := retainedBefore - len(e.observations) + 1
	public := e.observationPublicLocked(obs, status, tree.compact, delta, image,
		quality, publishedTreeChange, visualChange)
	e.mu.Unlock()
	// The baseline path is a diagnostic fact of a certain commit; it is
	// recorded outside the state lock.
	e.logBaseline(work.OperationID, poolSource, delta != nil)
	if prunedBaselines > 0 || prunedObservations > 0 {
		e.logRetention(work.OperationID, prunedBaselines, prunedObservations)
	}
	return public, obs, nil
}

// sameForeground reports whether two foregrounds have the same public fields.
func sameForeground(a, b device.Foreground) bool {
	if a.State != b.State {
		return false
	}
	switch a.State {
	case device.ForegroundPresent:
		return a.Package == b.Package && (a.TaskID == b.TaskID ||
			a.TaskID != nil && b.TaskID != nil && *a.TaskID == *b.TaskID)
	case device.ForegroundUnknown:
		return publicForegroundReason(a.Reason) == publicForegroundReason(b.Reason)
	default:
		return true
	}
}

// publicForegroundReason supplies the default reason for an unknown foreground.
func publicForegroundReason(reason string) string {
	if reason == "" {
		return "foreground_unknown"
	}
	return reason
}

// sameScreenGeometry compares the public dimensions and rotation of two screens.
func sameScreenGeometry(a, b device.Display) bool {
	return a.Width == b.Width && a.Height == b.Height && a.Rotation == b.Rotation
}

// logBaseline records which delta path produced one published observation. The
// pool value is the closed enum primary/historical/full and format is
// delta/full; a ref, a base identity, tree content or text is never logged.
func (e *Engine) logBaseline(operationID, pool string, delta bool) {
	format := "full"
	if delta {
		format = "delta"
	}
	e.log.Event(eventlog.Debug, "observation.baseline",
		eventlog.Str("operation_id", operationID),
		eventlog.Str("baseline_pool", pool),
		eventlog.Str("format", format))
}

// logRetention records the separate baseline-pool and retained-snapshot
// eviction counts after a successful commit. Neither event carries an O, a
// ref or tree content.
func (e *Engine) logRetention(operationID string, baselines, observations int) {
	e.log.Event(eventlog.Debug, "observation.retention",
		eventlog.Str("operation_id", operationID),
		eventlog.Int("count", baselines),
		eventlog.Int("dropped", observations))
}

// baselineWithID returns the pool entry with the given observation identity, or
// nil when the identity is empty or no longer pooled. The pool is ordered
// newest first, so a caller that does not find the active identity falls back
// to the newest confirmed baseline.
func baselineWithID(pool []*baselineState, id string) *baselineState {
	if id == "" {
		return nil
	}
	for _, b := range pool {
		if b != nil && b.ObservationID == id {
			return b
		}
	}
	return nil
}

// hasBaselineLocked reports whether the pool still holds the given baseline.
func (e *Engine) hasBaselineLocked(id string) bool {
	return baselineWithID(e.baselines, id) != nil
}

// treeSelectionTerminated checks the caller-visible stop and work deadline
// between baseline probes without taking the state lock.
func (e *Engine) treeSelectionTerminated(work *workState) bool {
	if work == nil || work.Ctx == nil || work.Ctx.Err() != nil {
		return true
	}
	if !work.Deadline.IsZero() && !time.Now().Before(work.Deadline) {
		return true
	}
	return e.workRevoked(work)
}

// treeSelectionTerminatedLocked is the lock-held form used at the commit gate.
// The caller already holds e.mu, so only immutable work/context fields are read.
func (e *Engine) treeSelectionTerminatedLocked(work *workState, now time.Time) bool {
	return work == nil || work.Ctx == nil || work.Ctx.Err() != nil ||
		!work.Deadline.IsZero() && !now.Before(work.Deadline) ||
		!e.workAuthorizedLocked(work, now)
}

// sortBaselinesLocked keeps the pool ordered by Revision descending. Two
// confirmed observations never share a revision, so the order is total.
func (e *Engine) sortBaselinesLocked() {
	sort.SliceStable(e.baselines, func(left, right int) bool {
		return e.baselines[left].Revision > e.baselines[right].Revision
	})
}

// baselineEligibleLocked reports whether one pool entry may back a delta of
// the observation at nextRevision. The active baseline keeps a twelve-revision
// window. Every backup has the ten-revision return window, so a baseline first
// has to be selected as a backup before it can inherit the longer window.
func (e *Engine) baselineEligibleLocked(b *baselineState, nextRevision int,
	activeBaselineID string, now time.Time) bool {
	if b == nil || b.Tree == nil || e.session == nil {
		return false
	}
	span := nextRevision - b.Revision
	maxSpan := backupBaselineRevisionSpan
	if b.ObservationID == activeBaselineID {
		maxSpan = currentBaselineRevisionSpan
	}
	return b.Origin == e.session.Origin &&
		b.DisplayID == e.session.Display.ID &&
		b.DisplayGeneration == e.session.Display.Generation &&
		span >= 1 && span <= maxSpan &&
		now.Sub(b.CapturedAt) < maxBaselineAge
}

// baselinePoolForRevisionLocked returns the confirmed baselines usable by the
// observation at nextRevision, in pool order, without changing the pool. A
// rejected acquisition therefore never prunes the base of the current
// observation; only a certain commit rewrites the pool.
func (e *Engine) baselinePoolForRevisionLocked(nextRevision int, now time.Time) []*baselineState {
	return e.baselinePoolForActiveLocked(nextRevision, e.activeBaselineID, now)
}

// baselinePoolForActiveLocked is the pure form used to preview the pool after a
// particular delta base or full result would win the current revision.
func (e *Engine) baselinePoolForActiveLocked(nextRevision int, activeBaselineID string,
	now time.Time) []*baselineState {
	if len(e.baselines) == 0 {
		return nil
	}
	pool := make([]*baselineState, 0, len(e.baselines))
	for _, b := range e.baselines {
		if e.baselineEligibleLocked(b, nextRevision, activeBaselineID, now) {
			pool = append(pool, b)
		}
	}
	return pool
}

// pruneBaselinesLocked drops every pool entry that can no longer serve the
// observation at nextRevision and keeps the remaining entries newest first,
// bounded to maxBaselines. The active identity is cleared when its entry is
// pruned. The survivor slice is rebuilt so a dropped entry never stays
// reachable through the pool's backing array.
func (e *Engine) pruneBaselinesLocked(nextRevision int) {
	e.baselines = e.baselinePoolForRevisionLocked(nextRevision, time.Now())
	if e.activeBaselineID != "" && !e.hasBaselineLocked(e.activeBaselineID) {
		e.activeBaselineID = ""
	}
	e.truncateBaselinesLocked()
}

// truncateBaselinesLocked keeps at most one current and four backups. With no
// current baseline the fifth slot stays empty for the next confirmation. The
// dropped tail references are cleared so a removed snapshot cannot stay
// reachable through the pool's backing array.
func (e *Engine) truncateBaselinesLocked() {
	limit := maxBackupBaselines
	if e.activeBaselineID != "" && e.hasBaselineLocked(e.activeBaselineID) {
		limit = maxBaselines
	}
	if len(e.baselines) <= limit {
		return
	}
	for i := limit; i < len(e.baselines); i++ {
		e.baselines[i] = nil
	}
	e.baselines = e.baselines[:limit]
}

// treeTextBaselineDelta computes the fixed-baseline delta and measures the two
// exact tree v8 blocks the caller would receive. Both blocks use the live
// preview observation ID, so the complete baseline ID and every UTF-8 byte count are
// represented by the final selector. A delta is eligible only while it is
// strictly below 80% of the full block; the exactly-80% case falls back to full.
func (e *Engine) treeTextBaselineDelta(previewObservationID string, b *baselineState,
	compact *protocol.ReadTree) (*protocol.ReadDelta, int, bool) {
	if b == nil || b.Tree == nil || compact == nil {
		return nil, 0, false
	}
	full, ok := treetext.EncodeFull(previewObservationID, compact)
	if !ok {
		return nil, 0, false
	}
	return e.deltaForFullSize(previewObservationID, b, compact, len(full))
}
func (e *Engine) deltaForFullSize(previewObservationID string, b *baselineState, compact *protocol.ReadTree, fullBytes int) (*protocol.ReadDelta, int, bool) {
	if b == nil || b.Tree == nil {
		return nil, 0, false
	}
	diff, err := e.differ.Diff(b.ObservationID, b.Tree, compact)
	if err != nil {
		return nil, 0, false
	}
	deltaText, ok := treetext.EncodeDelta(previewObservationID, diff)
	if !ok {
		return nil, 0, false
	}
	deltaBytes := len(deltaText)

	if int64(deltaBytes)*baselineDeltaDenominator >=
		int64(fullBytes)*baselineDeltaNumerator {
		return nil, 0, false
	}
	return diff, deltaBytes, true
}

// sortBaselineDeltaCandidates orders by actual tree-text delta bytes. Equal
// lengths prefer the current baseline, then the newer confirmed full.
func sortBaselineDeltaCandidates(candidates []baselineDeltaCandidate) {
	sort.SliceStable(candidates, func(left, right int) bool {
		if candidates[left].deltaBytes != candidates[right].deltaBytes {
			return candidates[left].deltaBytes < candidates[right].deltaBytes
		}
		if candidates[left].current != candidates[right].current {
			return candidates[left].current
		}
		return candidates[left].baseline.Revision > candidates[right].baseline.Revision
	})
}

// budgetError builds the controlled tree budget failure. The details name the
// budget and its numeric limit; no tree content is ever attached.
func budgetError(budget string, limit int) *protocol.APIError {
	message := "完整公开树超过服务上限"
	switch budget {
	case "internal_snapshot":
		message = "节点快照超过服务上限"
	case "retained_snapshots":
		message = "留存节点快照超过服务上限"
	}
	return protocol.NewError(503, protocol.CodeTreeTooLarge, message).
		WithDetail("budget", budget).WithDetail("limit", limit)
}

// planRetentionLocked is a bounded dry-run over the retained observation
// metadata. It returns the oldest unprotected victims that make room for one
// new snapshot, or fits=false without changing anything. Only baselines that
// can still serve the observation being published are protected: an O that may
// be emitted as a delta base must stay readable with inspect, while an
// out-of-window entry no longer carries that guarantee. The pool itself is
// rewritten only after this dry-run passes.
func (e *Engine) planRetentionLocked(newCost int, pool []*baselineState) ([]*observationState, bool) {
	total := 0
	for _, obs := range e.observations {
		if obs != nil {
			total += obs.Cost
		}
	}
	if total+newCost <= e.cfg.MaxRetainedSnapshotCostBytes {
		return nil, true
	}
	protected := map[string]bool{}
	if e.current != nil {
		protected[e.current.ID] = true
	}
	for _, b := range pool {
		if b != nil && b.ObservationID != "" {
			protected[b.ObservationID] = true
		}
	}
	for id, obs := range e.observations {
		if obs != nil && obs.Status == ObservationClaimed {
			protected[id] = true
		}
	}
	candidates := make([]*observationState, 0, len(e.observations))
	for id, obs := range e.observations {
		if obs == nil || protected[id] {
			continue
		}
		candidates = append(candidates, obs)
	}
	sort.Slice(candidates, func(left, right int) bool {
		return candidates[left].CapturedAt.Before(candidates[right].CapturedAt)
	})
	var victims []*observationState
	for _, victim := range candidates {
		total -= victim.Cost
		victims = append(victims, victim)
		if total+newCost <= e.cfg.MaxRetainedSnapshotCostBytes {
			return victims, true
		}
	}
	return nil, false
}

// planRetentionWithPoolPressureLocked first protects every baseline that would
// remain after the candidate commits. If the snapshot budget still does not
// fit, it removes the oldest unselected backup from the prospective pool and
// repeats the bounded dry-run. The selected delta base is never removed, and no
// public state changes until the caller passes the commit gate.
func (e *Engine) planRetentionWithPoolPressureLocked(newCost int, pool []*baselineState,
	selectedBaseID string) ([]*observationState, []*baselineState, bool) {
	working := make([]*baselineState, 0, len(pool))
	for _, entry := range pool {
		if entry != nil {
			working = append(working, entry)
		}
	}
	for {
		victims, fits := e.planRetentionLocked(newCost, working)
		if fits {
			return victims, working, true
		}
		index := e.oldestRemovableBaselineLocked(working, selectedBaseID)
		if index < 0 {
			return nil, nil, false
		}
		copy(working[index:], working[index+1:])
		working[len(working)-1] = nil
		working = working[:len(working)-1]
	}
}

// oldestRemovableBaselineLocked chooses the oldest backup whose retained
// observation can actually be released. The current observation, claimed
// observations and the selected delta base are never pressure victims.
func (e *Engine) oldestRemovableBaselineLocked(pool []*baselineState,
	selectedBaseID string) int {
	index := -1
	for i, entry := range pool {
		if entry == nil || entry.ObservationID == selectedBaseID {
			continue
		}
		if e.current != nil && entry.ObservationID == e.current.ID {
			continue
		}
		obs := e.observations[entry.ObservationID]
		if obs == nil || obs.Status == ObservationClaimed {
			continue
		}
		if index < 0 || entry.Revision < pool[index].Revision {
			index = i
		}
	}
	return index
}

// baselineIDsMissingFrom counts pool exits separately from retained snapshot
// victims for the post-commit diagnostic.
func baselineIDsMissingFrom(before, after []*baselineState) int {
	retained := make(map[string]bool, len(after))
	for _, entry := range after {
		if entry != nil {
			retained[entry.ObservationID] = true
		}
	}
	missing := 0
	for _, entry := range before {
		if entry != nil && !retained[entry.ObservationID] {
			missing++
		}
	}
	return missing
}

// boundedBackupBaselinePool applies the backup-only capacity without touching
// the live pool. It keeps the four newest revisions, so a later failed commit
// cannot partially trim the authoritative pool.
func boundedBackupBaselinePool(pool []*baselineState) []*baselineState {
	if len(pool) <= maxBackupBaselines {
		return pool
	}
	bounded := append([]*baselineState(nil), pool...)
	sort.SliceStable(bounded, func(left, right int) bool {
		return bounded[left].Revision > bounded[right].Revision
	})
	for index := maxBackupBaselines; index < len(bounded); index++ {
		bounded[index] = nil
	}
	return bounded[:maxBackupBaselines]
}

// postPlanBaselinePoolLocked filters the already pressure-planned pool with a
// fresh eligibility time. It preserves removals made by the dry-run while
// dropping any entry that reached an age or revision boundary during planning.
func (e *Engine) postPlanBaselinePoolLocked(pool []*baselineState, nextRevision int,
	activeBaselineID string, now time.Time) []*baselineState {
	filtered := make([]*baselineState, 0, len(pool))
	for _, entry := range pool {
		if e.baselineEligibleLocked(entry, nextRevision, activeBaselineID, now) {
			filtered = append(filtered, entry)
		}
	}
	if baselineWithID(filtered, activeBaselineID) != nil {
		return filtered
	}
	return boundedBackupBaselinePool(filtered)
}

// captureTree reads the hierarchy and builds the complete public tree
// candidate. It performs no commit and no image work.
func (e *Engine) captureTree(ctx context.Context, work *workState, session *sessionState,
	phase string) (*treeAttempt, *protocol.APIError) {
	cap, apiErr := e.readCapture(ctx, work, session, phase)
	if apiErr != nil {
		return nil, apiErr
	}
	tree, projectErr := e.projectCaptureContext(ctx, work, phase, cap)
	if tree != nil {
		tree.evidence, _ = ctx.Value(evidenceContextKey{}).(*evidenceAttempt)
		tree.evidenceCtx = ctx
	}
	return tree, projectErr
}

// captureSettledTree turns a converged frame into the acquisition's tree.
// When an image was read after the settle loop one more read refreshes the
// tree so both materials describe nearly the same moment. The refresh is part
// of the same quality accounting: an equal refresh frame is the later frame of
// the pair and makes the run stable, a different one invalidates the earlier
// pair and continues the loop inside the remaining policy. The image refresh is
// the only sample that may take an act run past MaxSamples, and it may do so at
// most once.
func (e *Engine) captureSettledTree(ctx context.Context, work *workState, session *sessionState,
	phase string, policy SettlePolicy, run *settleRun, imageRead bool) (*treeAttempt, *protocol.APIError) {
	run.inSparse = false
	run.sparseExhausted = true
	if run.completion != nil && imageRead {
		if err := e.sampleCompletion(ctx, work, session, run, false); err != nil {
			return nil, err
		}
	} else if imageRead {
		frame, apiErr := e.captureSample(ctx, work, session, phase, run.sparseEntered)
		switch {
		case apiErr != nil && apiErr.Code == protocol.CodeStopped:
			return nil, apiErr
		case apiErr != nil:
			// The refresh failed; the settled frame remains valid evidence and
			// the image stays paired with the tree that gets published. A failed
			// read is not a sample: the run and its quality are untouched.
		default:
			// A refresh frame may complete an exact pair at any count, but the
			// three-frame relaxation only applies while the ordinary frame cap
			// still holds, the ordinary loop did not exit on budget and enough
			// budget remains for the bounded comparison.
			maxTotal := policy.MaxSamples + policy.SparseMaxSamples
			allowRelax := work.GestureSettle != nil &&
				run.normalSamples+1 <= policy.MaxSamples &&
				run.samples+1 <= maxTotal &&
				!run.budgetExited &&
				time.Since(run.started)+gestureProofBudget <= policy.MaxBudget
			if e.acceptSettleFrame(policy, run, frame, work.GestureSettle, allowRelax) {
				e.logSettle(work.OperationID, phase, run)
				return e.projectCapture(work, phase, run.frame.capture)
			}
			if apiErr := e.settleUntilStable(ctx, work, session, phase, policy, settleSparseGuard{}, run); apiErr != nil {
				return nil, apiErr
			}
		}
	}
	e.logSettle(work.OperationID, phase, run)
	return e.projectCapture(work, phase, run.frame.capture)
}

// readCapture reads one target hierarchy and applies the fixed per-capture
// validation that every acquisition path shares. It projects and commits
// nothing.
func (e *Engine) readCapture(ctx context.Context, work *workState, session *sessionState,
	phase string) (device.Capture, *protocol.APIError) {
	e.setWorkPhase(work, phase+".tree")
	capStart := time.Now()
	var cap device.Capture
	var err error
	if a, ok := ctx.Value(evidenceContextKey{}).(*evidenceAttempt); ok {
		if source, supported := e.dev.(interface {
			CaptureWithEvidence(context.Context, device.Display) (device.Capture, device.CaptureEvidence, error)
		}); supported {
			cap, a.sidecar, err = source.CaptureWithEvidence(ctx, session.Display)
		} else {
			cap, err = e.dev.Capture(ctx, session.Display)
		}
	} else {
		cap, err = e.dev.Capture(ctx, session.Display)
	}
	e.finishStage(work, stageCapture, capStart)
	if err != nil {
		return device.Capture{}, protocol.NewError(503, protocol.CodeHierarchyFailed, "未能取得节点树")
	}
	return e.captureValidated(ctx, cap, session)
}

// readPollCapture reads one frame of the condition-wait poll loop. It is a
// deliberate sibling of readCapture and applies exactly the same per-capture
// validation through captureValidated; only the phase naming differs, because a
// poll sample must not rebroadcast a new work phase on every frame.
func (e *Engine) readPollCapture(ctx context.Context, session *sessionState) (device.Capture, *protocol.APIError) {
	cap, err := e.dev.Capture(ctx, session.Display)
	if err != nil {
		return device.Capture{}, protocol.NewError(503, protocol.CodeHierarchyFailed, "未能取得节点树")
	}
	return e.captureValidated(ctx, cap, session)
}

// resolveCaptureDisplay resolves the authoritative logical geometry of one
// capture frame from its paired DisplayEvidence. A conflicting or identity-
// mismatched evidence pair is a stale screen (409). Missing evidence on both
// readings (unit fixtures and older adapters) or a half reading falls back to
// the session display expected by the request.
func resolveCaptureDisplay(expected device.Display,
	evidence device.DisplayEvidence) (device.Display, *protocol.APIError) {
	stale := protocol.NewError(409, protocol.CodeStaleScreen, "目标屏幕身份或几何已变化；请先 observe 刷新页面并重新定位")
	if evidence.Conflict {
		return device.Display{}, stale
	}
	if evidence.Before.Present && evidence.After.Present {
		if !evidence.Before.SameAs(evidence.After) {
			return device.Display{}, stale
		}
		fact := evidence.Before
		if fact.LogicalID != expected.ID || fact.Width <= 0 || fact.Height <= 0 ||
			fact.Rotation < 0 || fact.Rotation > 3 {
			return device.Display{}, stale
		}
		if expected.ID > 0 && fact.Name != "MobileUseAgent-"+expected.Generation {
			return device.Display{}, stale
		}
		resolved := expected
		resolved.Width, resolved.Height, resolved.Rotation =
			fact.Width, fact.Height, fact.Rotation
		return resolved, nil
	}
	return expected, nil
}

// captureValidated is the single per-capture validation source of every
// acquisition path: capture age, target display binding and the control-UI
// exclusion. It never projects, publishes or waits.
func (e *Engine) captureValidated(ctx context.Context, cap device.Capture, session *sessionState) (device.Capture, *protocol.APIError) {
	now := time.Now()
	if cap.CapturedAt.IsZero() {
		cap.CapturedAt = now
	}
	resolved, apiErr := resolveCaptureDisplay(session.Display, cap.DisplayEvidence)
	if apiErr != nil {
		return device.Capture{}, apiErr
	}
	cap.Display = resolved
	if now.Sub(cap.CapturedAt) > e.cfg.CaptureMaxAge {
		return device.Capture{}, protocol.NewError(409, protocol.CodeStaleScreen, "节点采集已过期")
	}
	if session.Display.ID != 0 {
		for _, node := range cap.Nodes {
			if node.Package == e.cfg.ControlPackage && node.Visible {
				return device.Capture{}, protocol.NewError(409, "control_ui_on_virtual_display",
					"控制界面出现在目标虚拟屏上")
			}
		}
	}
	if apiErr := prepareCaptureTap(ctx, &cap); apiErr != nil {
		return device.Capture{}, apiErr
	}
	return cap, nil
}

// prepareCaptureTap replaces only the caller's local frame header. Device
// buffers, previous captures and their proofs must never be modified.
func prepareCaptureTap(ctx context.Context, frame *device.Capture) *protocol.APIError {
	prepared, err := observation.PrepareTap(frame, func() bool { return ctx.Err() != nil })
	if ctx.Err() != nil {
		return stoppedActRevalidation()
	}
	if err != nil {
		return tapHierarchyError()
	}
	if prepared != frame {
		*frame = *prepared
	}
	return nil
}

// projectCapture builds the public reading tree candidate: the complete
// internal projection, its compact public representation, the canonical bytes
// of that representation and the internal accounting size. The public budget
// is checked on the compact encoding and the internal budget on the complete
// snapshot.
// Neither check may delete or crop content.
func (e *Engine) projectCapture(work *workState, phase string, cap device.Capture) (*treeAttempt, *protocol.APIError) {
	return e.projectCaptureContext(work.Ctx, work, phase, cap)
}

func (e *Engine) projectCaptureContext(ctx context.Context, work *workState, phase string, cap device.Capture) (*treeAttempt, *protocol.APIError) {
	defer e.finishStage(work, stageProjection, time.Now())
	e.setWorkPhase(work, phase+".project")
	// Foreground-changed rejections can arrive here before identity matching.
	if apiErr := prepareCaptureTap(ctx, &cap); apiErr != nil {
		return nil, apiErr
	}
	projection, commit, err := work.Projector.Candidate(ctx, &cap, e.identityHistory(work, cap.Display))
	if ctx.Err() != nil {
		return nil, stoppedActRevalidation()
	}
	if err != nil {
		return nil, protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	compact, compactBytes, cost, apiErr := e.publicCandidate(cap, projection)
	if apiErr != nil {
		return nil, apiErr
	}
	return &treeAttempt{
		capture: cap, projection: projection, compact: compact,
		compactBytes: compactBytes, cost: cost, commit: commit,
	}, nil
}

// publicCandidate validates one projected public tree against the public compact
// and internal snapshot budgets and returns its compact representation, its
// canonical bytes and the internal accounting cost. It is the single budget
// gate shared by full and all delta encodings.
func (e *Engine) publicCandidate(cap device.Capture, projection *Projection) (*protocol.ReadTree, []byte, int, *protocol.APIError) {
	if projection == nil || projection.Tree == nil {
		return nil, nil, 0,
			protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	compact := observation.ProjectCompactTreeWithDecorations(projection.Tree, projection.DecorationSource)
	if compact == nil || compact.Validate() != nil {
		return nil, nil, 0,
			protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	compactBytes, err := json.Marshal(compact)
	if err != nil {
		return nil, nil, 0,
			protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	if len(compactBytes) > e.cfg.MaxFullTreeBytes {
		return nil, nil, 0, budgetError("public_full", e.cfg.MaxFullTreeBytes)
	}
	cost, crops, err := observation.SnapshotCostAndCrops(&cap, projection.Tree, compact)
	if err != nil {
		return nil, nil, 0,
			protocol.NewError(503, protocol.CodeHierarchyFailed, "公开树构造失败")
	}
	if cost > e.cfg.MaxSnapshotCostBytes {
		return nil, nil, 0,
			budgetError("internal_snapshot", e.cfg.MaxSnapshotCostBytes)
	}
	projection.Crops = crops
	return compact, compactBytes, cost, nil
}

// readImageForAcquisition reads the requested image and confirms that the
// target surface did not change during the read. A changed surface discards
// the material and fails the whole acquisition: image and tree would belong to
// different surfaces.
func (e *Engine) readImageForAcquisition(ctx context.Context, work *workState,
	session *sessionState, phase string, sfid uint64) (*imageAttempt, *protocol.APIError) {
	return e.readImageForAcquisitionOnDisplay(ctx, work, displayTarget(session.Display), phase, sfid)
}

// readImageForAcquisitionOnDisplay is the same verified read bound to an
// explicit display target. Snap uses the target fixed at admission instead of a
// live session snapshot.
func (e *Engine) readImageForAcquisitionOnDisplay(ctx context.Context, work *workState,
	target device.DisplayTarget, phase string, sfid uint64) (*imageAttempt, *protocol.APIError) {
	attempt := e.readImage(ctx, work, phase, sfid)
	if attempt.read && !e.verifyImageTarget(ctx, target, sfid) {
		attempt.meta, attempt.data, attempt.read = nil, nil, false
		attempt.err = protocol.NewError(503, protocol.CodeImageCapture, "截图期间目标屏幕身份已变化")
		return attempt, protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用")
	}
	return attempt, nil
}

// readImage performs the bounded source read for one acquisition using the
// runtime display surface id, never a value carried by the session snapshot. A
// failure is recorded on the attempt and never aborts the core tree flow.
func (e *Engine) readImage(ctx context.Context, work *workState, phase string,
	sfid uint64) *imageAttempt {
	attempt := &imageAttempt{}
	if e.imaging == nil {
		attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "图片编码不可用")
		return attempt
	}
	if sfid == 0 {
		attempt.err = protocol.NewError(503, protocol.CodeImageCapture, "目标屏幕没有可读的图形标识")
		return attempt
	}
	e.setWorkPhase(work, phase+".image")
	imageCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	startedCapture := time.Now()
	source, err := e.dev.CaptureImage(imageCtx, sfid)
	e.finishStage(work, stageCapture, startedCapture)
	cancel()
	if err != nil || len(source.Data) == 0 {
		attempt.err = protocol.NewError(503, protocol.CodeImageCapture, "未能读取目标屏幕截图")
		return attempt
	}
	attempt.read = true
	attempt.source = source
	return attempt
}

// verifyImageTarget re-reads the display identity after the image read so the
// image and the tree belong to the same target surface.
func (e *Engine) verifyImageTarget(ctx context.Context, target device.DisplayTarget, sfid uint64) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	state, err := e.dev.ProbeDisplay(probeCtx, target)
	return err == nil && state.Exists && state.SFID == sfid
}

// verifyImageTargetWithGeometry re-reads the display identity after an image
// read and also proves the live geometry still matches the image's bound
// geometry when the probe can report it. A missing display or changed surface
// is 503 display_unavailable; a rotated/resized display is 409 stale_screen.
func (e *Engine) verifyImageTargetWithGeometry(ctx context.Context,
	target device.DisplayTarget, sfid uint64, want device.Display) *protocol.APIError {
	return e.verifyImageGeometry(ctx, target, sfid, want, false)
}

func (e *Engine) verifyImageGeometry(ctx context.Context, target device.DisplayTarget, sfid uint64, want device.Display, requireGeometry bool) *protocol.APIError {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	state, err := e.dev.ProbeDisplay(probeCtx, target)
	if err != nil || !state.Exists || state.SFID != sfid || requireGeometry && !validSnapGeometry(state) {
		return protocol.NewError(503, protocol.CodeDisplayUnavailable, "目标屏幕不可用")
	}
	if state.HasGeometry && !sameScreenGeometry(device.Display{
		Width: state.Width, Height: state.Height, Rotation: state.Rotation,
	}, want) {
		return protocol.NewError(409, protocol.CodeStaleScreen, "目标屏幕身份或几何已变化；请先 observe 刷新页面并重新定位")
	}
	return nil
}

// encodeImage performs the single output encode of one attempt. It runs after
// the tree attempt, whether that attempt succeeded or failed.
func (e *Engine) encodeImage(attempt *imageAttempt, session *sessionState) {
	e.encodeImageForDisplay(attempt, session.Display)
}

// encodeImageForDisplay is the same single encode bound to an explicit display
// snapshot. Snap encodes against the geometry fixed at admission.
func (e *Engine) encodeImageForDisplay(attempt *imageAttempt, display device.Display) {
	e.encodeImageSelection(attempt, display, nil)
}

func (e *Engine) encodeImageSelection(attempt *imageAttempt, display device.Display, crop *protocol.Bounds) {
	if !attempt.read || attempt.err != nil {
		return
	}
	var meta *protocol.ImageMeta
	var data []byte
	var err error
	if crop == nil {
		meta, data, err = e.imaging.Encode(attempt.source, display, e.cfg.ImageMaxLongSide, e.cfg.ImageQuality, e.cfg.MaxImageBytes)
	} else {
		enc, ok := e.imaging.(CropEncoder)
		if !ok {
			attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "局部图片编码不可用")
			return
		}
		meta, data, err = enc.EncodeCrop(attempt.source, display, *crop, e.cfg.ImageMaxLongSide, e.cfg.ImageQuality, e.cfg.MaxImageBytes)
	}
	if err != nil {
		attempt.rawErr = err
		attempt.err = imageEncodeError(err)
		return
	}
	attempt.rawErr = nil
	if meta == nil || len(data) == 0 {
		attempt.err = protocol.NewError(503, protocol.CodeImageEncode, "图片编码结果为空")
		return
	}
	bound := *meta
	bound.Crop = crop
	attempt.meta = &bound
	attempt.data = data
}

// staleImage rejects an image whose source read start is further from the tree
// read start than the fixed span budget. Both reads belong to one acquisition,
// so the image read normally starts slightly before the tree read.
func (e *Engine) staleImage(source device.ImageSource, treeCapturedAt time.Time) *protocol.APIError {
	span := treeCapturedAt.Sub(source.CapturedAt)
	if span < 0 {
		span = -span
	}
	if span > e.cfg.ImageMaxSpan {
		return protocol.NewError(503, protocol.CodeImageStale, "截图与节点树的时间跨度过大")
	}
	return nil
}

// imageEncodeError maps one encoder failure to the public image code. The
// encoder is a pure algorithm from internal/imaging; the engine matches its
// sentinel errors instead of inspecting messages.
func imageEncodeError(err error) *protocol.APIError {
	switch {
	case errors.Is(err, imaging.ErrTooLarge):
		return protocol.NewError(503, protocol.CodeImageTooLarge, "图片超过服务上限")
	case errors.Is(err, imaging.ErrGeometry):
		return protocol.NewError(503, protocol.CodeImageCapture, "截图与目标屏幕不匹配")
	case errors.Is(err, imaging.ErrInvalidSource):
		return protocol.NewError(503, protocol.CodeImageCapture, "截图来源无效")
	default:
		return protocol.NewError(503, protocol.CodeImageEncode, "图片编码失败")
	}
}

// imageFailure is the placeholder image slot of a requested image that could
// not be attached. It carries only the controlled error, never dimensions,
// capture time or bytes.
func imageFailure(apiErr *protocol.APIError) *protocol.ImageMeta {
	return &protocol.ImageMeta{Error: apiErr.Public()}
}

// failedObservation is the public shape of an acquisition whose tree did not
// reach the commit gate. Read-only image material keeps the acquisition
// partial but never assigns an observation identity.
func failedObservation(coreErr *protocol.APIError, image *protocol.ImageMeta,
	screen *protocol.Screen) *protocol.Observation {
	observation := &protocol.Observation{
		Status: "failed", Missing: []string{"tree"}, Error: coreErr.Public(),
	}
	if image == nil {
		return observation
	}
	if image.Error != nil {
		observation.Image = image
		return observation
	}
	observation.Status = "partial"
	observation.Screen = screen
	image.ReadOnly = true
	image.Screen = screen
	observation.Image = image
	return observation
}

// screenOf projects a device display onto the public screen description. The
// display identity travels with the geometry so a caller can address the same
// display from a managed shell without a second app lookup.
func screenOf(display device.Display) *protocol.Screen {
	id := display.ID
	return &protocol.Screen{
		Width: display.Width, Height: display.Height,
		Rotation: display.Rotation, DisplayID: &id,
	}
}

// observationPublicLocked is the single committed observation projection. The
// acquisition supplies the status, optional image, settle quality, and the
// two independently derived changes.
func (e *Engine) observationPublicLocked(obs *observationState, status string, full *protocol.ReadTree,
	delta *protocol.ReadDelta, image *protocol.ImageMeta, quality *protocol.Quality,
	treeChange, visualChange string) *protocol.Observation {
	observation := &protocol.Observation{
		Status: status, ID: obs.ID, Origin: obs.Origin, Revision: obs.Revision,
		CapturedAt: e.publicTimeLocked(obs.CapturedAt), ActionableUntil: e.publicTimeLocked(obs.ActionableUntil),
		Quality:    quality,
		Screen:     screenOf(obs.Screen),
		TreeChange: treeChange, VisualChange: visualChange,
	}
	foreground := &protocol.Foreground{State: obs.Foreground.State}
	switch obs.Foreground.State {
	case device.ForegroundPresent:
		foreground.Package = obs.Foreground.Package
		foreground.TaskID = obs.Foreground.TaskID
	case device.ForegroundUnknown:
		foreground.Reason = publicForegroundReason(obs.Foreground.Reason)
	}
	observation.Foreground = foreground
	if delta != nil {
		observation.Tree = &protocol.ReadTreeValue{Delta: delta}
	} else {
		observation.Tree = &protocol.ReadTreeValue{Full: full}
	}
	if image != nil {
		observation.Image = image
		if image.Error != nil {
			observation.Missing = []string{"image"}
		}
	}
	return observation
}

func (e *Engine) pruneObservationsLocked() {
	if len(e.observations) <= e.cfg.MaxObservations {
		return
	}
	protected := map[string]bool{}
	if e.current != nil {
		protected[e.current.ID] = true
	}
	for _, b := range e.baselines {
		if b != nil && b.ObservationID != "" {
			protected[b.ObservationID] = true
		}
	}
	for id, obs := range e.observations {
		if obs.Status == ObservationClaimed {
			protected[id] = true
		}
	}
	for len(e.observations) > e.cfg.MaxObservations {
		var oldest *observationState
		for _, obs := range e.observations {
			if protected[obs.ID] {
				continue
			}
			if oldest == nil || obs.CapturedAt.Before(oldest.CapturedAt) {
				oldest = obs
			}
		}
		if oldest == nil {
			return
		}
		delete(e.observations, oldest.ID)
	}
}

// confirmBaselineLocked promotes one received full candidate into the bounded
// baseline pool. Only an admitted observe(O), wait_for(O) or a successful act
// claim may call it. The baseline keeps the compact public read tree the delta
// is expressed against. Historical evidence stays on the retained O.
//
// A baseline must stay retained: the pool protects its observation from
// eviction and inspect(reference=base) has to remain readable, so a candidate
// that is no longer the retained observation never enters. Only the current
// observation can promote its full to active. Replayed acknowledgements
// must not displace the current base.
func (e *Engine) confirmBaselineLocked(obs *observationState) {
	if obs == nil || !obs.Full || obs.Compact == nil || obs.Projection == nil {
		return
	}
	if e.observations[obs.ID] != obs {
		return
	}
	nextRevision := obs.Revision + 1
	if e.session != nil {
		nextRevision = e.session.Revision + 1
		if obs.Origin != e.session.Origin ||
			obs.DisplayID != e.session.Display.ID ||
			obs.DisplayGeneration != e.session.Display.Generation {
			return
		}
	}
	maxSpan := backupBaselineRevisionSpan
	if e.current == obs {
		maxSpan = currentBaselineRevisionSpan
	}
	if nextRevision-obs.Revision > maxSpan ||
		time.Since(obs.CapturedAt) >= maxBaselineAge {
		return
	}
	e.pruneBaselinesLocked(nextRevision)
	entry := &baselineState{
		ObservationID: obs.ID, Origin: obs.Origin, Revision: obs.Revision,
		CapturedAt: obs.CapturedAt, DisplayID: obs.DisplayID,
		DisplayGeneration: obs.DisplayGeneration,
		Screen:            obs.Screen,
		Tree:              obs.Compact,
	}
	replaced := false
	for i, b := range e.baselines {
		if b != nil && b.ObservationID == obs.ID {
			e.baselines[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		e.baselines = append(e.baselines, entry)
	}
	e.sortBaselinesLocked()
	if e.current == obs {
		e.activeBaselineID = obs.ID
	}
	e.truncateBaselinesLocked()
}

// identityHistory borrows immutable snapshots for this projection only.
// Even a forced full uses the same evidence. No observation gains protection.
func (e *Engine) identityHistory(work *workState, display device.Display) []*Projection {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil || e.session.Epoch != work.SessionEpoch || work.Revoked {
		return nil
	}
	return e.identityHistoryLocked(display, time.Now())
}

func (e *Engine) identityHistoryLocked(display device.Display, now time.Time) []*Projection {
	s := e.session
	r := s.Revision
	var history []*Projection
	add := func(o *observationState) {
		if o == nil || o.Revision >= r || o.Projection == nil || o.Origin != s.Origin || o.SessionEpoch != s.Epoch ||
			o.DisplayID != s.Display.ID || o.DisplayGeneration != s.Display.Generation ||
			!sameScreenGeometry(o.Screen, display) || now.Sub(o.CapturedAt) >= maxBaselineAge {
			return
		}
		history = append(history, o.Projection)
	}
	for _, o := range e.observations {
		if o.Revision >= r-2 {
			add(o)
		}
	}
	for _, b := range e.baselinePoolForRevisionLocked(r+1, now) {
		if b.Revision < r-2 {
			add(e.observations[b.ObservationID])
		}
	}
	return history
}
