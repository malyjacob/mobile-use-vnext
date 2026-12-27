package mcp

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Only an explicit MCP end waits. The original receipt stays authoritative
// for execution and identity, even when a later status request fails.
func waitEndCleanup(ctx context.Context, p string, end *protocol.Result,
	status func(context.Context, string) (*client.Response, error)) {
	if end == nil || end.Error != nil || end.Outcome != "executed" || p == "" ||
		end.OperationID != p || end.Cleanup == nil || end.Cleanup.State != protocol.CleanupPending {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for delay := 100 * time.Millisecond; ; delay = min(2*delay, time.Second) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if ctx.Err() != nil {
			return
		}
		response, err := status(ctx, p)
		if err != nil || ctx.Err() != nil || response == nil || response.Result == nil {
			return
		}
		next := response.Result
		if next.Error != nil || next.OperationID != p || next.OperationState != "finished" ||
			next.Outcome != end.Outcome || next.Cleanup == nil {
			return
		}
		switch next.Cleanup.State {
		case protocol.CleanupPending, protocol.CleanupComplete, protocol.CleanupUnconfirmed, protocol.CleanupNotApplicable:
			end.Cleanup, end.Recovery = next.Cleanup, next.Recovery
		default:
			return
		}
		if end.Cleanup.State != protocol.CleanupPending {
			return
		}
	}
}
