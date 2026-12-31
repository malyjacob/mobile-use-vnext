package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// installAttempt is scoped to this engine's immutable ServiceInstanceID. A
// terminal attempt remains as a high-water mark: a delayed prepare must never
// re-acquire admission after refusal, cancellation or release.
type installAttempt struct {
	app  string
	seq  int64
	held bool
}

// In addition to an idle control beat, require the actual Start gates (including
// freshness, FIFO and direct delivery) and no outstanding cache delivery check.
func (e *Engine) installReadyLocked(now time.Time) bool {
	ready, _ := e.canStartLocked(now)
	return ready && e.readFIFO.cacheDelivery == 0
}

// installAckLocked runs after STOP handling under the same lock as both Start
// checks. A held attempt has no time-based unlock: the App must release it or
// verify this service exited before it submits an Android install session.
func (e *Engine) installAckLocked(req *protocol.AppSyncRequest, eligible bool) *protocol.AppInstallAck {
	in := req.Install
	ack := &protocol.AppInstallAck{Seq: in.Seq, State: "refused"}
	if in.ServiceInstanceID != e.cfg.ServiceInstanceID {
		return ack
	}
	current := &e.install
	owner := current.app == req.AppInstanceID
	if current.held {
		// Even higher conflicting sequences must leave the owner's release usable.
		if !owner || in.Seq != current.seq {
			return ack
		}
		if in.Action == "release" {
			current.held = false
			ack.State = "released"
			e.broadcastStatusLocked()
		} else if req.AppInstanceID == e.app.InstanceID && req.StopPending == nil {
			ack.State = "held"
		}
		return ack
	}
	if req.AppInstanceID != e.app.InstanceID || owner && in.Seq < current.seq {
		return ack
	}
	if in.Action == "release" {
		// Cancellations can arrive before prepare, or be repeated after reply loss.
		*current = installAttempt{app: req.AppInstanceID, seq: in.Seq}
		ack.State = "released"
	} else if !owner || in.Seq > current.seq {
		*current = installAttempt{app: req.AppInstanceID, seq: in.Seq, held: eligible}
		if eligible {
			ack.State = "held"
			e.broadcastStatusLocked()
		}
	}
	return ack
}
