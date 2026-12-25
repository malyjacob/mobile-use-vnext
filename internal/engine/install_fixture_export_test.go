package engine

import (
	"context"
	"errors"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/observation"
)

// The cross-device fixture exercises control heartbeats, not Android execution.
// Even if mode changes after the host's check, fail before creating a virtual
// display command that the test App might act upon.
type installFixtureDevice struct{ *fakeDevice }

func (installFixtureDevice) LogicalSize(context.Context) (int, int, int, error) {
	return 0, 0, 0, errors.New("fixture requires primary mode")
}

func NewInstallFixtureEngine(id, agent string, ledger Store) *Engine {
	return New(DefaultConfig(id, agent), nil, installFixtureDevice{newFakeDevice()}, ledger,
		&testProjector{builder: observation.NewBuilder()}, testDiffer{})
}

// InstallFixtureStatus is test-only. Return scalar observations, never raw
// control data, authorization, device identity, or message contents.
func (e *Engine) InstallFixtureStatus() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	ready, blocked := e.canStartLocked(now)
	session := "none"
	if e.session != nil {
		session = e.session.State
	}
	var seq, stoppedAt int64
	var state string
	if stop := e.stopBoundary; stop != nil {
		seq, state, stoppedAt = stop.Seq, stop.State, stop.AcceptedAt.UnixMilli()
	}
	return map[string]any{
		"service_instance_id": e.cfg.ServiceInstanceID, "mode": e.app.Mode, "app_fresh": e.appFreshLocked(now),
		"can_start": ready, "blocking_code": blocked, "session_state": session,
		"session_active": session == SessionActive, "session_starting": session == SessionStarting,
		"stop_accepted": seq > 0, "stop_seq": seq, "stop_state": state, "stop_at_ms": stoppedAt,
		"install_held": e.install.held, "install_seq": e.install.seq,
	}
}
