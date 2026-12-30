package engine

import (
	"context"
	"errors"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// VisualSampler reads a bounded sample or verifies live display geometry.
// Implementations must stop waiting when the supplied context is cancelled.
type VisualSampler interface {
	SampleVisual(context.Context, device.VisualRequest) (device.VisualSample, error)
}

func WithVisualSampler(s VisualSampler) Option {
	return func(e *Engine) { e.visualSampler = s }
}

type actVisual struct {
	end                                time.Time // Optional, tighter verification deadline.
	gesture, attempted, imageRequested bool
	noFrame                            bool // Explicit skip for this action, distinct from a failed pre-read.
	pre                                *device.VisualSample
	postSFID                           uint64
	reuse                              *visualReuse
}

type visualReuse struct {
	deadline time.Time
	q        device.VisualRequest
	source   device.ImageSource
}

const visualMax = 160

func visualDeadline(now, workEnd, treeEnd time.Time) time.Time {
	end := now.Add(2 * time.Second)
	for _, limit := range []time.Time{workEnd, treeEnd} {
		if !limit.IsZero() {
			limit = limit.Add(-250 * time.Millisecond)
			if limit.Before(end) {
				end = limit
			}
		}
	}
	return end
}

func (e *Engine) visualAuthorized(w *workState, d device.Display) bool {
	s := e.sessionForWork(w)
	return s != nil && s.Display.ID == d.ID && s.Display.Generation == d.Generation &&
		sameScreenGeometry(s.Display, d) && (w.Deadline.IsZero() || time.Now().Before(w.Deadline))
}

func (e *Engine) logVisual(w *workState, stage, strategy, reason string, start time.Time) {
	e.log.Event(eventlog.Debug, "observation.visual_sample", eventlog.Str("operation_id", w.OperationID),
		eventlog.Str("stage", stage), eventlog.Str("strategy", strategy),
		eventlog.Str("reason", reason), eventlog.Duration("ms", time.Since(start)))
}

// sampleBeforeProof runs only after the original display probe. Even a failed
// attempt consumes the one pre-sample opportunity; retries discard its result.
func (e *Engine) sampleBeforeProof(w *workState, d device.Display, sfid uint64) bool {
	v := w.visual
	if v == nil || v.attempted {
		return true
	}
	v.attempted = true
	d.SFID = sfid
	start := time.Now()
	q := device.VisualRequest{Display: d, Track: device.VisualAuto, Max: visualMax}
	sample, reason := e.readVisual(w, q, visualDeadline(start, w.Deadline, time.Time{}), time.Time{})
	track := "unavailable"
	if reason == "sampled" {
		track = sample.Track
		if sample.NoFrame {
			v.noFrame = true
			reason = "no_frame"
		} else {
			v.pre = &sample
		}
	}
	e.logVisual(w, "pre", track, reason, start)
	// Geometry is sample evidence only. Keep the original input authorization
	// and let the fresh target proof resolve any geometry change.
	current := e.sessionForWork(w)
	return current != nil && current.Display.ID == d.ID && current.Display.Generation == d.Generation &&
		(w.Deadline.IsZero() || time.Now().Before(w.Deadline))
}

func (e *Engine) readVisual(w *workState, q device.VisualRequest, end, treeTime time.Time) (device.VisualSample, string) {
	var empty device.VisualSample
	if v := w.visual; v != nil && !v.end.IsZero() && v.end.Before(end) {
		end = v.end
	}
	if time.Until(end) < time.Millisecond {
		return empty, "budget"
	}
	if !q.Valid() || !e.visualAuthorized(w, q.Display) {
		return empty, "invalid"
	}
	ctx, cancel := context.WithDeadline(w.Ctx, end)
	defer cancel()
	target := displayTarget(q.Display)
	// The first probe is the revalidation probe. A separate post screenshot
	// needs a fresh identity check after settling and any requested images.
	if q.Track == device.VisualScreencap && !e.verifyImageTarget(device.WithVisualProbe(ctx), target, q.Display.SFID) {
		return empty, "invalid"
	}
	if !treeTime.IsZero() && time.Since(treeTime).Abs() > e.cfg.ImageMaxSpan {
		return empty, "budget"
	}
	if ctx.Err() != nil || time.Until(end) < time.Millisecond {
		return empty, "budget"
	}
	startedCapture := time.Now()
	s, err := e.visualSampler.SampleVisual(ctx, q)
	e.finishStage(w, stageCapture, startedCapture)
	if err == nil && ctx.Err() == nil && s.Track == device.VisualScreencap && q.Track != device.VisualGeometry &&
		!e.verifyImageTarget(device.WithVisualProbe(ctx), target, q.Display.SFID) {
		return empty, "invalid"
	}
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || !time.Now().Before(end) {
		return empty, "timeout"
	}
	if err != nil || !e.visualAuthorized(w, q.Display) {
		return empty, "invalid"
	}
	if q.Track == device.VisualGeometry {
		return empty, "sampled"
	}
	if !imaging.ValidVisual(q, s) {
		return empty, "invalid"
	}
	return s, "sampled"
}

// Geometry checks flank the original image read without shortening its own
// deadline. A failure never changes the image slot or causes a second read.
func (e *Engine) beginVisualReuse(w *workState, d device.Display, sfid uint64) *visualReuse {
	v := w.visual
	if v == nil || v.pre == nil || v.pre.Track != device.VisualScreencap {
		return nil
	}
	d.SFID = sfid
	if v.pre.Display != d {
		return nil
	}
	r := &visualReuse{
		q:        device.VisualRequest{Display: d, Track: device.VisualGeometry, Max: visualMax},
		deadline: visualDeadline(time.Now(), w.Deadline, time.Time{}),
	}
	if _, reason := e.readVisual(w, r.q, r.deadline, time.Time{}); reason != "sampled" {
		return nil
	}
	return r
}

func (e *Engine) endVisualReuse(w *workState, r *visualReuse, a *imageAttempt) {
	if !a.read {
		return
	}
	if _, reason := e.readVisual(w, r.q, r.deadline, time.Time{}); reason == "sampled" {
		r.source = a.source
		w.visual.reuse = r
	}
}

func (e *Engine) compareActionVisual(w *workState, prev *observationState, tree *treeAttempt, compactSame bool) string {
	v := w.visual
	if v.noFrame {
		return ""
	}
	d := tree.capture.Display
	d.SFID = v.postSFID
	if !compactSame && !v.gesture && (prev.Projection == nil ||
		!observation.TinyPassiveTextChange(prev.Compact, tree.compact, prev.Projection.Tree, tree.projection.Tree, d.Width, d.Height)) {
		return ""
	}
	if v.pre == nil || v.pre.Display != d {
		return protocol.VisualChangeUnknown
	}
	start := time.Now()
	treeTime := tree.capture.CapturedAt
	end := visualDeadline(start, w.Deadline, treeTime.Add(e.cfg.CaptureMaxAge))
	q := device.VisualRequest{Display: d, Max: visualMax, Track: v.pre.Track, Since: v.pre.Frame}
	strategy, reason := q.Track, "invalid"
	defer func() { e.logVisual(w, "post", strategy, reason, start) }()
	var post device.VisualSample
	if q.Track == device.VisualScreencap && v.imageRequested {
		strategy = "image_reuse"
		r := v.reuse
		if r == nil || r.source.CapturedAt.IsZero() || r.source.CapturedAt.Sub(treeTime).Abs() > e.cfg.ImageMaxSpan {
			return protocol.VisualChangeUnknown
		}
		if r.deadline.Before(end) {
			end = r.deadline
		}
		if time.Until(end) < time.Millisecond {
			reason = "budget"
			return protocol.VisualChangeUnknown
		}
		var err error
		post, err = imaging.VisualFromSource(q, r.source)
		if err != nil {
			return protocol.VisualChangeUnknown
		}
		reason = "sampled"
	} else {
		post, reason = e.readVisual(w, q, end, treeTime)
		if reason != "sampled" {
			return protocol.VisualChangeUnknown
		}
	}
	grade, black := imaging.VisualChange(*v.pre, post)
	if !time.Now().Before(end) {
		reason = "timeout"
		return protocol.VisualChangeUnknown
	}
	if black {
		reason = "black"
	} else if post.SameFrame {
		reason = "same_frame"
	}
	return grade
}
