package engine

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	readCapacity = 6
	readWait     = 45 * time.Second
)

type readDeliveryKey struct{}
type reserveRead func() (release func(), changed <-chan struct{})

// WithReadDelivery lets the transport reserve a response without holding an
// engine lock. The transport also owns the idempotent release through write.
func WithReadDelivery(ctx context.Context, try func() (func(), <-chan struct{})) context.Context {
	return context.WithValue(ctx, readDeliveryKey{}, reserveRead(try))
}

type readQueue struct {
	epoch  uint64
	direct *readTicket // position reserved while trying delivery outside mu
	wait   []*readTicket
	// Cache hits own no work position or FIFO ticket. Count their delivery
	// checks only for installation, never to serialize ordinary reads.
	cacheDelivery int
}

type readTicket struct {
	op       *operationState
	session  *sessionState // original identity, not public P binding
	ctx      context.Context
	wake     chan struct{}
	deadline time.Time
	err      *protocol.APIError
}

func (q *readQueue) busy() bool { return q.direct != nil || len(q.wait) != 0 }
func (t *readTicket) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}
func (e *Engine) notifyReadLocked() {
	q := &e.readFIFO
	if e.work == nil && q.direct == nil && len(q.wait) > 0 {
		q.wait[0].signal()
	}
}

func (e *Engine) releaseReadPositionLocked(work *workState) {
	if e.work != work {
		return
	}
	if op := e.operations[work.OperationID]; op != nil {
		e.scheduleReleaseLocked(op)
	}
	e.work = nil
	e.notifyReadLocked()
	e.schedulePreviewLocked()
	e.broadcastStatusLocked()
}

func readStopped() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeStopped, "读取已撤权")
}
func readClosed() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeRequestClosed, "读取请求已关闭")
}
func queueBusy(reason string) *protocol.APIError {
	message := "设备读取队列繁忙"
	switch reason {
	case "queue_full":
		message = "只读排队已满（最多 6 项，本项未入队，无 blocking_operation_id）；请待在途工作完成后重试"
	case "queue_timeout":
		message = "只读排队等待 45 秒超时（无 blocking_operation_id）；请查 status 或 diagnose.schedule 后重试"
	}
	return protocol.NewError(409, protocol.CodeDeviceBusy, message).WithDetail("reason", reason)
}

func (q *readQueue) remove(t *readTicket) {
	if q.direct == t {
		q.direct = nil
		return
	}
	for i, w := range q.wait {
		if w == t {
			copy(q.wait[i:], q.wait[i+1:])
			q.wait[len(q.wait)-1] = nil
			q.wait = q.wait[:len(q.wait)-1]
			return
		}
	}
}

// Withdraw without waiting for the handler (even if it is inside tryReserve).
func (e *Engine) withdrawReadLocked(t *readTicket, err *protocol.APIError) {
	if t.err != nil {
		return
	}
	t.err = err
	reason := err.Code
	if reason == protocol.CodeDeviceBusy && err.Details["reason"] == "queue_timeout" {
		reason = "queue_timeout"
	}
	if reason == protocol.CodeRequestClosed && t.ctx.Err() != nil {
		reason = "cancelled"
	}
	e.scheduleExitLocked(t.op, reason, time.Now())
	e.readFIFO.remove(t)
	t.signal()
	e.notifyReadLocked()
	e.broadcastStatusLocked()
}

func (e *Engine) cancelReadsLocked(session *sessionState, op *operationState) {
	q := &e.readFIFO
	cancel := func(t *readTicket) {
		switch {
		case op != nil && t.op == op:
			e.withdrawReadLocked(t, readClosed())
		case session != nil && t.session == session:
			e.withdrawReadLocked(t, readStopped())
		}
	}
	if q.direct != nil {
		cancel(q.direct)
	}
	for i := len(q.wait) - 1; i >= 0; i-- {
		cancel(q.wait[i])
	}
	if op != nil && e.work != nil && e.work.OperationID == op.ID && e.work.Kind == WorkAppQuery {
		e.work.Revoked = true
		e.work.RevokedAt = time.Now()
		e.work.Cancel()
		e.broadcastStatusLocked()
	}
}

// Called once per accepted STOP (including a STOP without an active session).
func (e *Engine) stopReadsLocked(now time.Time) {
	q := &e.readFIFO
	q.epoch++
	q.cacheDelivery = 0
	if q.direct != nil {
		e.withdrawReadLocked(q.direct, readStopped())
	}
	for len(q.wait) > 0 {
		e.withdrawReadLocked(q.wait[0], readStopped())
	}
	if w := e.work; w != nil && (w.Kind == WorkAppQuery || isReadOnlyImageWork(w.Kind)) && !w.Revoked {
		w.Revoked = true
		w.RevokedAt = now
		if w.Cancel != nil {
			w.Cancel()
		}
	}
	e.broadcastStatusLocked()
}

func (e *Engine) readGuardLocked(t *readTicket, now time.Time) *protocol.APIError {
	if t.err != nil {
		return t.err
	}
	if t.op.readEpoch != e.readFIFO.epoch || e.shuttingDown || t.op.readInstance != e.app.InstanceID {
		return readStopped()
	}
	if _, closed := e.closed[t.op.ID]; closed || t.op.State != OperationRunning || t.ctx.Err() != nil {
		return readClosed()
	}
	if !t.deadline.IsZero() && !now.Before(t.deadline) {
		return queueBusy("queue_timeout")
	}
	return nil
}

// awaitReadLocked enters and returns holding mu. Only the FIFO head can try
// delivery. Every lock drop invalidates the previous authorization check.
// The caller installs its work before unlocking on success.
func (e *Engine) awaitReadLocked(ctx context.Context, op *operationState, session *sessionState, cache bool, validate func(time.Time) *protocol.APIError) *protocol.APIError {
	t := &readTicket{op: op, session: session, ctx: ctx, wake: make(chan struct{}, 1)}
	q := &e.readFIFO
	now := time.Now()
	check := func(now time.Time) *protocol.APIError {
		if err := e.readGuardLocked(t, now); err != nil {
			return err
		}
		if b := e.ordinaryBarrierLocked(op, now); b != nil {
			return b
		}
		return validate(now)
	}
	if err := check(now); err != nil {
		return err
	}
	var timer *time.Timer
	var timeout <-chan time.Time
	if !cache {
		if q.direct != nil {
			if err := e.readGuardLocked(q.direct, now); err != nil {
				e.withdrawReadLocked(q.direct, err)
			}
		}
		for i := len(q.wait) - 1; i >= 0; i-- {
			if err := e.readGuardLocked(q.wait[i], now); err != nil {
				e.withdrawReadLocked(q.wait[i], err)
			}
		}
		e.preemptPreviewLocked()
		if e.work == nil && !q.busy() {
			q.direct = t
			e.broadcastStatusLocked()
		} else {
			if len(q.wait) >= readCapacity {
				e.scheduleExitLocked(op, "queue_full", now)
				return queueBusy("queue_full")
			}
			t.deadline = now.Add(readWait)
			timer = time.NewTimer(time.Until(t.deadline))
			defer timer.Stop()
			timeout = timer.C
			q.wait = append(q.wait, t)
			op.Phase = "queued"
			e.scheduleEnqueueLocked(op, len(q.wait), now)
			e.broadcastStatusLocked()
		}
	}
	try, _ := ctx.Value(readDeliveryKey{}).(reserveRead)
	for {
		var changed <-chan struct{}
		if cache || (e.work == nil && (q.direct == t || (q.direct == nil && len(q.wait) > 0 && q.wait[0] == t))) {
			var release func()
			if try != nil {
				if cache {
					q.cacheDelivery++
				}
				e.mu.Unlock()
				release, changed = try()
				e.mu.Lock()
				if cache && t.op.readEpoch == q.epoch {
					q.cacheDelivery--
				}
			}
			err := check(time.Now())
			if err == nil && !cache && (e.work != nil || (q.direct != t && (q.direct != nil || len(q.wait) == 0 || q.wait[0] != t))) {
				err = readStopped()
			}
			if err == nil && try != nil && release == nil && timeout == nil {
				err = protocol.NewError(503, protocol.CodeDeliveryUnavailable, "结果交付容量不足")
			}
			if err != nil {
				e.withdrawReadLocked(t, err)
				if release != nil {
					e.mu.Unlock()
					release()
					e.mu.Lock()
				}
				return err
			}
			if try == nil || release != nil {
				q.remove(t)
				op.Phase = "admitted"
				return nil
			}
		}
		e.mu.Unlock()
		select {
		case <-t.wake:
		case <-changed:
		case <-ctx.Done():
		case <-timeout:
		}
		e.mu.Lock()
		if err := check(time.Now()); err != nil {
			e.withdrawReadLocked(t, err)
			return err
		}
	}
}
