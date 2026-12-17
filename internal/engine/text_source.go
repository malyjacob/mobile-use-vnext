package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"
	"unicode/utf16"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	sourceQuiet    = 150 * time.Millisecond
	sourceFreshMS  = 500
	probeBudget    = 400 * time.Millisecond
	restoreReserve = 200 * time.Millisecond
	probeWait      = 50 * time.Millisecond
)

// This evidence is local to the action goroutine. It cannot authorize input.
type sourceProof struct {
	target           device.TextTarget
	accepted, probed bool
	last             device.TextResult
}

type selectionDevice interface {
	SelectSourceText(context.Context, device.TextTarget, int, bool) (device.TextResult, error)
	CloseSourceText(context.Context, device.TextTarget) error
}

func newTextWatch() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func (e *Engine) closeTextWatch(work *workState, target device.TextTarget) {
	if d, ok := e.dev.(selectionDevice); ok && work.Ctx.Err() == nil {
		ctx, cancel := context.WithTimeout(work.Ctx, 150*time.Millisecond)
		defer cancel()
		// A revoked or broken connection also has a device-side expiry.
		_ = d.CloseSourceText(ctx, target)
	}
}

func sourceExact(r device.TextResult, text string) bool {
	v := r.Evidence
	return r.CandidateCount == 1 && r.Value != nil && *r.Value == text && v != nil && v.Stable && !v.Conflict && v.Event != "mismatch"
}

func sourceCursor(r device.TextResult, k int) bool {
	v := r.Evidence
	return r.CandidateCount == 1 && v != nil && v.Start == k && v.End == k
}

func sourceEvent(r device.TextResult, k int, active bool) bool {
	v := r.Evidence
	return sourceCursor(r, k) && v.Stable && v.Listening && !v.Conflict &&
		v.Event == "exact" && v.Seq > 0 && v.Age >= 0 && v.Age <= sourceFreshMS &&
		(v.Position == k || active && v.Position == 0)
}

func samePresentation(a, b device.TextResult) bool {
	return a.Value != nil && b.Value != nil && *a.Value != "" && *a.Value == *b.Value
}

func (e *Engine) readSource(ctx context.Context, w *workState, p *sourceProof) (device.TextResult, bool) {
	if ctx.Err() != nil || !e.textSubmitWorkUsable(w) {
		return device.TextResult{}, false
	}
	r, err := e.dev.GetTextOnDisplay(ctx, p.target)
	return r, err == nil && ctx.Err() == nil && e.textSubmitWorkUsable(w) && r.CandidateCount == 1 && r.Evidence != nil
}

func (e *Engine) verifySource(w *workState, op *operationState, obs *observationState, p *sourceProof, text string, r device.TextResult, started time.Time, mode *string, attempt *int) *protocol.APIError {
	p.accepted = r.Accepted
	if p.accepted && sourceExact(r, text) {
		p.last = r
		return nil
	}
	*mode = "poll"
	ctx, cancel := context.WithDeadline(w.Ctx, started.Add(textVerifyMaxElapsed))
	defer cancel()
	k := len(utf16.Encode([]rune(text)))
	var changed time.Time
	var pair bool
	for _, delay := range textVerifyDelays {
		if !pauseInterruptible(ctx, delay) {
			break
		}
		*attempt++
		prev := r
		var ok bool
		r, ok = e.readSource(ctx, w, p)
		if !ok {
			if !e.textSubmitWorkUsable(w) {
				return e.textVerifyStopped(op)
			}
			return e.textVerifyError(op, textReasonReadbackUnavailable, nil)
		}
		v := r.Evidence
		if prev.Evidence != nil && v.Seq < prev.Evidence.Seq {
			return e.textVerifyError(op, textReasonReadbackUnavailable, nil)
		}
		if !v.Stable || prev.Value != nil && r.Value != nil && *prev.Value != *r.Value ||
			prev.Evidence != nil && v.Seq != prev.Evidence.Seq && (v.Conflict || v.Event == "changed" || v.Event == "empty" || v.Event == "mismatch") {
			changed = time.Now()
		}
		pair = samePresentation(prev, r) && sourceCursor(prev, k) && prev.Evidence.Stable && sourceCursor(r, k)
		if time.Since(changed) < sourceQuiet {
			continue
		}
		if sourceExact(r, text) {
			p.last = r
			return nil
		}
		if p.accepted && k > 0 && pair && sourceEvent(r, k, false) && time.Since(started) >= sourceQuiet {
			p.last = r
			*mode = "passive"
			return nil
		}
	}
	if !e.textSubmitWorkUsable(w) {
		return e.textVerifyStopped(op)
	}
	if ctx.Err() == nil && pair && time.Since(changed) >= sourceQuiet {
		ok, apiErr := e.probeSource(ctx, w, op, obs, p, r, k)
		if p.probed {
			*mode = "selection"
		}
		if apiErr != nil {
			return apiErr
		}
		if ok {
			return nil
		}
	}
	return e.textVerifyError(op, textVerifyReadbackReason(r.Value), nil)
}

// checkSourceSubmit refreshes even a previously exact write. A failed
// restoration takes precedence over a normal absent submission.
func (e *Engine) checkSourceSubmit(w *workState, op *operationState, obs *observationState, p *sourceProof, text string, allowProbe bool) *protocol.APIError {
	r, ok := e.readSource(w.Ctx, w, p)
	if ok && sourceExact(r, text) {
		return nil
	}
	k := len(utf16.Encode([]rune(text)))
	if ok && k > 0 && p.accepted && samePresentation(p.last, r) && sourceCursor(p.last, k) && sourceCursor(r, k) && r.Evidence.Seq >= p.last.Evidence.Seq {
		if sourceEvent(r, k, p.probed) && r.Evidence.Seq == p.last.Evidence.Seq && sourceEvent(p.last, k, p.probed) {
			return nil
		}
		if allowProbe {
			valid, err := e.probeSource(w.Ctx, w, op, obs, p, r, k)
			if err != nil {
				return err
			}
			if valid {
				return e.checkSourceSubmit(w, op, obs, p, text, false)
			}
		}
	}
	if !e.textSubmitWorkUsable(w) {
		_, _, err := e.textSubmitStopped(op, nil)
		return err
	}
	return e.textSubmitError(op, textReasonSubmitTargetUnconfirmed, nil)
}

func (e *Engine) selectionSettled(w *workState, op *operationState) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if op.State != OperationRunning || !e.workAuthorizedLocked(w, time.Now()) || !e.textStageAuthorizedLocked(w) {
		return false
	}
	op.TextStage.selectionPending = false
	e.publishTextInputLocked(op)
	return true
}

func (e *Engine) selectOnce(ctx context.Context, w *workState, op *operationState, d selectionDevice, p *sourceProof, pos int, move bool) (device.TextResult, bool) {
	primitive := "restore"
	if move {
		primitive = "move"
	}
	if ctx.Err() != nil || e.beginUIDispatchStage(w, "text", primitive) != nil {
		return device.TextResult{}, false
	}
	r := device.TextResult{Receipt: device.DispatchNotDispatched}
	err := ctx.Err()
	if err == nil {
		r, err = d.SelectSourceText(ctx, p.target, pos, move)
	}
	e.recordUIReceipt(w, r.Receipt)
	receipt := r.Receipt
	if receipt == device.DispatchTerminated && err == nil && !r.Issued {
		receipt = device.DispatchNotDispatched
	}
	committed := e.commitTextReceipt(w, op, primitive, receipt, err)
	return r, committed && err == nil && receipt == device.DispatchTerminated && r.Issued && r.Accepted
}

func (e *Engine) probeSource(ctx context.Context, w *workState, op *operationState, obs *observationState, p *sourceProof, before device.TextResult, k int) (bool, *protocol.APIError) {
	d, ok := e.dev.(selectionDevice)
	v := before.Evidence
	// The requested UTF-16 end must already be a valid collapsed offset.
	// Never infer a second valid position from a transformed display string.
	if !ok || !p.accepted || p.probed || k <= 0 || !sourceCursor(before, k) || !v.Stable || !v.Selectable || v.Composing || !v.Listening || v.Conflict || v.Event == "mismatch" || v.Event == "lost" || obs == nil {
		return false, nil
	}
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline || time.Until(deadline) < probeBudget {
		return false, nil
	}
	sameTask := func(c context.Context) bool {
		fg, err := e.dev.Foreground(c, p.target.DisplayID)
		return err == nil && sameTextTaskContext(obs.Foreground, fg) && c.Err() == nil && e.textSubmitWorkUsable(w)
	}
	if !sameTask(ctx) || time.Until(deadline) < probeBudget {
		return false, nil
	}
	p.probed = true
	if limit := time.Now().Add(650 * time.Millisecond); limit.Before(deadline) {
		deadline = limit
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	moveCtx, stop := context.WithDeadline(ctx, deadline.Add(-restoreReserve))
	defer stop()
	moved, issued := e.selectOnce(moveCtx, w, op, d, p, 0, true)
	failure := func() (bool, *protocol.APIError) {
		if !e.textSubmitWorkUsable(w) {
			return false, e.textVerifyStopped(op)
		}
		e.mu.Lock()
		pending := op.TextStage.selectionPending
		e.mu.Unlock()
		if !pending {
			return false, nil
		}
		return false, e.textError(op, 409, protocol.CodeTextResultUnknown, "无法确认光标恢复，未提交", e.textCurrentStage(op), "selection_restore_unconfirmed", OutcomeUncertain, nil)
	}
	// Even when the event is missing or disagrees, restore a proven move.
	// An unknown transport receipt may still be in flight; do not race it.
	if moved.Receipt != device.DispatchTerminated || !moved.Issued {
		return failure()
	}
	if moved.Evidence == nil || moved.Evidence.Event != "exact" {
		pauseInterruptible(moveCtx, probeWait)
	}
	if !e.textSubmitWorkUsable(w) || ctx.Err() != nil || !sameTask(ctx) {
		return failure()
	}
	at, valid := e.readSource(ctx, w, p)
	if !valid {
		return failure()
	}
	if sourceCursor(at, k) {
		e.selectionSettled(w, op)
		return failure()
	}
	if !sourceCursor(at, 0) || at.Evidence.Composing {
		return failure()
	}
	restored, sent := e.selectOnce(ctx, w, op, d, p, k, false)
	if restored.Receipt != device.DispatchTerminated {
		return failure()
	}
	if restored.Evidence == nil || restored.Evidence.Event != "exact" || !restored.Evidence.Stable {
		pauseInterruptible(ctx, probeWait)
	}
	final, valid := e.readSource(ctx, w, p)
	if !valid || !sourceCursor(final, k) || !e.selectionSettled(w, op) {
		return failure()
	}
	if !issued || !sent || !samePresentation(before, at) || !samePresentation(before, final) ||
		!at.Evidence.Listening || at.Evidence.Conflict || at.Evidence.Event == "mismatch" ||
		at.Evidence.Seq < v.Seq || final.Evidence.Seq < at.Evidence.Seq || final.Evidence.Seq <= v.Seq ||
		!sourceEvent(final, k, true) || !sameTask(ctx) {
		return false, nil
	}
	p.last = final
	return true, nil
}
