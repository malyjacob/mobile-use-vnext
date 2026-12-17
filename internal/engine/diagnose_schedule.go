package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// scheduleState lives only on the retained P. It never grants a work position.
// All transitions and snapshots are serialized by e.mu.
type scheduleState struct {
	item     protocol.DiagnosisSchedule
	queuedAt time.Time
	last     uint64
}

func (e *Engine) scheduleTransitionLocked(op *operationState) uint64 {
	s := &op.schedule
	if s.last == 0 {
		s.item.OperationID = op.ID
		s.item.Tool = op.Kind
		if op.Kind == appTool {
			s.item.Tool = "app." + op.AppKind
		}
	}
	e.scheduleSeq++
	s.last = e.scheduleSeq
	return s.last
}

func (e *Engine) scheduleCacheLocked(op *operationState, hit bool) {
	if op.schedule.last != 0 {
		return
	}
	e.scheduleTransitionLocked(op)
	op.schedule.item.CacheHit = &hit
}

func (e *Engine) scheduleEnqueueLocked(op *operationState, depth int, now time.Time) {
	s := &op.schedule
	if s.item.EnqueueSeq != 0 || s.item.AcquireSeq != 0 || s.item.ExitSeq != 0 {
		return
	}
	s.item.EnqueueSeq = e.scheduleTransitionLocked(op)
	s.item.QueueDepth = depth
	s.queuedAt = now
}

func (s *scheduleState) waitMS(now time.Time) int64 {
	if s.item.EnqueueSeq == 0 {
		return 0
	}
	return max(0, now.Sub(s.queuedAt).Milliseconds())
}

func (e *Engine) scheduleAcquireLocked(op *operationState, now time.Time) {
	s := &op.schedule
	if s.item.AcquireSeq != 0 || s.item.ExitSeq != 0 {
		return
	}
	s.item.WaitMS = s.waitMS(now)
	s.item.AcquireSeq = e.scheduleTransitionLocked(op)
}

func (e *Engine) scheduleReleaseLocked(op *operationState) {
	s := &op.schedule
	if s.item.AcquireSeq == 0 || s.item.ReleaseSeq != 0 {
		return
	}
	s.item.ReleaseSeq = e.scheduleTransitionLocked(op)
}

func (e *Engine) scheduleExitLocked(op *operationState, reason string, now time.Time) {
	s := &op.schedule
	if s.item.AcquireSeq != 0 || s.item.ExitSeq != 0 {
		return
	}
	if !protocol.ValidScheduleExitReason(reason) {
		reason = protocol.CodeInternal
	}
	s.item.WaitMS = s.waitMS(now)
	s.item.ExitReason = reason
	s.item.ExitSeq = e.scheduleTransitionLocked(op)
}

func (s *scheduleState) snapshot(now time.Time) protocol.DiagnosisSchedule {
	item := s.item
	if item.CacheHit != nil {
		item.CacheHit = new(*item.CacheHit)
	}
	if item.AcquireSeq == 0 && item.ExitSeq == 0 {
		item.WaitMS = s.waitMS(now)
	}
	return item
}

// Keep only the eight newest transitions during the existing per-agent scan.
type recentSchedules struct {
	entries [maxDiagnosisEntries]*scheduleState
	dropped bool
}

func (r *recentSchedules) add(s *scheduleState) {
	if s.last == 0 {
		return
	}
	if r.entries[len(r.entries)-1] != nil {
		r.dropped = true
	}
	for i, prev := range r.entries {
		if prev == nil || s.last > prev.last {
			copy(r.entries[i+1:], r.entries[i:])
			r.entries[i] = s
			break
		}
	}
}

func (r *recentSchedules) snapshot(now time.Time) []protocol.DiagnosisSchedule {
	var out []protocol.DiagnosisSchedule
	for _, s := range r.entries {
		if s == nil {
			break
		}
		out = append(out, s.snapshot(now))
	}
	return out
}
