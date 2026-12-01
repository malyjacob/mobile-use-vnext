package engine

import (
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestShizukuWindowOperationsRejectBeforeClaim(t *testing.T) {
	for _, mode := range []struct{ name, code string }{
		{"primary", protocol.CodeWindowActionPrimary},
		{"virtual", protocol.CodeUnsupported},
	} {
		t.Run(mode.name, func(t *testing.T) {
			cfg := DefaultConfig("instance-test", "agent")
			cfg.ShizukuBackend, cfg.ShizukuVirtualDisplay = true, true
			e := New(cfg, nil, nil, nil, nil, nil)
			deadline := time.Now().Add(time.Minute)
			e.session = &sessionState{Origin: "Pstart", Agent: "agent", Mode: mode.name, State: SessionActive, Epoch: 1, ExpiresAt: deadline}
			obs := &observationState{ID: "Oready", Origin: "Pstart", Agent: "agent", SessionEpoch: 1, Status: ObservationReady, ActionableUntil: deadline}
			e.current = obs
			e.observations[obs.ID] = obs
			for _, kind := range []string{protocol.AppKindClaim, protocol.AppKindHandoff, protocol.AppKindClose, protocol.AppKindKill} {
				t.Run(kind, func(t *testing.T) {
					result, apiErr := e.App(t.Context(), "agent", "P"+kind, &protocol.AppRequest{
						Kind: kind, Reference: obs.ID,
						Target: &protocol.AppTarget{TaskID: 7, UseTask: true},
					})
					if apiErr != nil || result == nil || result.Error == nil || result.Error.Code != mode.code || result.Outcome != OutcomeNotExecuted {
						t.Fatalf("App = %+v, %v; want %s and not_executed", result, apiErr, mode.code)
					}
					if obs.Status != ObservationReady || obs.ClaimedBy != "" || e.operations[result.OperationID].Claimed || e.work != nil {
						t.Fatal("admission rejection claimed the observation or acquired work")
					}
				})
			}
		})
	}
}
