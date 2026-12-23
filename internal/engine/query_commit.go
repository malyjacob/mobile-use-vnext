package engine

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func (e *Engine) queryAdmissionError(op *operationState, ctx context.Context, err *protocol.APIError) *protocol.Result {
	if err.Code == protocol.CodeRequestClosed && ctx.Err() != nil {
		return e.appQueryClosed(op, nil)
	}
	return e.finishAppQueryError(op, "admission", nil, err)
}

func (e *Engine) validQueryLocked(ctx context.Context, op *operationState, work *workState) bool {
	if _, closed := e.closed[op.ID]; closed || e.shuttingDown || op.State != OperationRunning || op.readEpoch != e.readFIFO.epoch || op.readInstance != e.app.InstanceID || ctx.Err() != nil {
		return false
	}
	if work == nil {
		return true
	}
	now := time.Now()
	if e.work != work || work.Revoked || work.Ctx.Err() != nil || !now.Before(work.Deadline) || !e.deviceReady || e.deviceDisconnectedLocked() || device.TransportGenerationOf(work.Ctx) != e.deviceGeneration {
		return false
	}
	return op.AppKind == protocol.AppKindFind || (e.workAuthorizedLocked(work, now) && sameDisplayIdentity(work.Display, e.session.Display))
}

// The public result and cache entry share a single publication point.
func (e *Engine) commitQuery(ctx context.Context, op *operationState, work *workState, cache *appListCache, view *protocol.AppView) *protocol.Result {
	e.mu.Lock()
	if !e.validQueryLocked(ctx, op, work) {
		e.mu.Unlock()
		return e.appQueryClosed(op, work)
	}
	if cache != nil {
		e.appsCache = cache
	}
	result := newResult(op)
	result.App = view
	e.logAppActionLocked(op, nil, view)
	e.finishOperationLocked(op, "", "finished", nil)
	e.mu.Unlock()
	return result
}
