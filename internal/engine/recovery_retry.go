package engine

import (
	"context"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// RetryRecovery re-evaluates durable old ownership after the device becomes
// available. It is safe to call repeatedly; a resolved record stays cleared.
func (e *Engine) RetryRecovery(ctx context.Context) {
	if e.log != nil {
		e.log.EventCtx(ctx, eventlog.Info, "recovery.retry",
			eventlog.Uint64("generation", uint64(device.TransportGenerationOf(ctx))))
	}
	e.driveRecovery(ctx)
}
