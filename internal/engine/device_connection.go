package engine

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// SetDeviceGenerationReady publishes the prepared transport generation. The
// transport holds its generation open for this short, in-memory transition.
func (e *Engine) SetDeviceGenerationReady(generation device.TransportGeneration, done <-chan struct{}) bool {
	return e.SetDeviceGenerationReadyWithCapabilities(generation, false, done)
}

// SetDeviceGenerationReadyWithCapabilities publishes the prepared generation
// together with the root capability proved by that exact generation. The
// capability is a generation-local fact: a later disconnect or a newer
// generation always starts from false.
func (e *Engine) SetDeviceGenerationReadyWithCapabilities(generation device.TransportGeneration,
	rootAvailable bool, done <-chan struct{},
) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if generation <= e.deviceGeneration || e.shuttingDown {
		return false
	}
	e.deviceGeneration = generation
	e.deviceGenerationDone = done
	e.deviceReady = true
	e.deviceRootAvailable = rootAvailable
	e.deviceLinkLost = false
	e.deviceIdentityRevision++
	e.broadcastAppLocked()
	return true
}

// HandleDeviceDisconnected withdraws the closed connection's authority. The
// reason and pending cleanup are recorded by the same transition that ends the
// session, so a concurrent STOP preserves whichever boundary arrived first.
func (e *Engine) HandleDeviceDisconnected(generation device.TransportGeneration) {
	e.mu.Lock()
	if generation == 0 || generation < e.deviceGeneration ||
		(generation == e.deviceGeneration && e.deviceLinkLost) || e.shuttingDown {
		e.mu.Unlock()
		return
	}
	e.deviceGeneration = generation
	e.deviceReady = false
	e.deviceRootAvailable = false
	e.deviceLinkLost = true
	e.deviceIdentityRevision++
	now := time.Now()
	reason := protocol.CodeDeviceUnavailable
	var session *sessionState
	var cleanup *cleanupState
	if e.session != nil && e.session.State != SessionEnded {
		session = e.revokeSessionLocked(reason, now)
		cleanup = e.beginCleanupLocked(session, reason)
	} else if work := e.work; work != nil && !work.Revoked {
		// A start can already hold the work position before its session exists.
		work.Revoked = true
		work.RevokedAt = now
		if work.Cancel != nil {
			work.Cancel()
		}
	}
	if e.maintenanceCancel != nil {
		e.maintenanceCancel()
	}
	e.broadcastAppLocked()
	e.mu.Unlock()
	if cleanup != nil {
		e.launchPreparedCleanup(session, reason, cleanup)
		e.persistAsync()
	}
}

// deviceDisconnectedLocked fences commits even before the coordinator can
// acquire the engine lock to retire the session.
func (e *Engine) deviceDisconnectedLocked() bool {
	select {
	case <-e.deviceGenerationDone:
		return true
	default:
		return e.deviceLinkLost
	}
}

// bindDeviceGenerationLocked freezes the transport selected at work admission.
func (e *Engine) bindDeviceGenerationLocked(ctx context.Context) context.Context {
	if e.deviceReady {
		return device.WithTransportGeneration(ctx, e.deviceGeneration)
	}
	return ctx
}
