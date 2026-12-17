package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestShizukuWindowOperationsRejectBeforeClaim(t *testing.T) {
	cfg := DefaultConfig("instance-test", "agent")
	e := New(cfg, nil, nil, nil, nil, nil)
	deadline := time.Now().Add(time.Minute)
	e.session = &sessionState{Origin: "Pstart", Agent: "agent", Mode: "primary", State: SessionActive, Epoch: 1, ExpiresAt: deadline}
	obs := &observationState{ID: "Oready", Origin: "Pstart", Agent: "agent", SessionEpoch: 1, Status: ObservationReady, ActionableUntil: deadline}
	e.current = obs
	e.observations[obs.ID] = obs
	for _, kind := range []string{protocol.AppKindClaim, protocol.AppKindHandoff, protocol.AppKindClose, protocol.AppKindKill} {
		t.Run(kind, func(t *testing.T) {
			result, apiErr := e.App(t.Context(), "agent", "P"+kind, &protocol.AppRequest{
				Kind: kind, Reference: obs.ID,
				Target: &protocol.AppTarget{TaskID: 7, UseTask: true},
			})
			if apiErr != nil || result == nil || result.Error == nil || result.Error.Code != protocol.CodeWindowActionPrimary || result.Outcome != OutcomeNotExecuted {
				t.Fatalf("App = %+v, %v; want %s and not_executed", result, apiErr, protocol.CodeWindowActionPrimary)
			}
			if obs.Status != ObservationReady || obs.ClaimedBy != "" || e.operations[result.OperationID].Claimed || e.work != nil {
				t.Fatal("admission rejection claimed the observation or acquired work")
			}
		})
	}
}

func TestShizukuVirtualAppAndShellAdmissionEnabled(t *testing.T) {
	cfg := DefaultConfig("instance-test", "agent")
	e := New(cfg, nil, nil, nil, nil, nil)
	e.SetDeviceGenerationReady(1, nil)
	deadline := time.Now().Add(time.Minute)
	e.app = appState{
		InstanceID: "app-1", Mode: "virtual", ModeGeneration: "mode-1",
		ModeReady: true, StopReady: true, Notifications: true, Background: true,
		LastSync: time.Now(),
	}
	e.session = &sessionState{
		Origin: "Pstart", Agent: "agent", Mode: "virtual", State: SessionActive, Epoch: 1,
		AppInstanceID: "app-1", ModeGeneration: "mode-1", ExpiresAt: deadline,
	}
	obs := &observationState{ID: "Oready", Origin: "Pstart", Agent: "agent", SessionEpoch: 1, Status: ObservationReady, ActionableUntil: deadline}
	e.current = obs
	e.observations[obs.ID] = obs
	e.work = &workState{OperationID: "Pother", Agent: "agent", Kind: WorkObserve, SessionEpoch: 1, Ctx: context.Background(), Cancel: func() {}}

	for _, kind := range protocol.AppKinds {
		t.Run("app_"+kind, func(t *testing.T) {
			if err := e.appModeGuardLocked(e.session, kind); err != nil {
				t.Fatalf("appModeGuardLocked(%s) = %v, want nil", kind, err)
			}
			target := &protocol.AppTarget{TaskID: 7, UseTask: true}
			if kind == protocol.AppKindOpen {
				target = &protocol.AppTarget{App: "com.example.app"}
			}
			if kind == protocol.AppKindFind || kind == protocol.AppKindList {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan *protocol.Result, 1)
				go func() {
					v, _ := e.App(ctx, "agent", "Pv_"+kind, &protocol.AppRequest{Kind: kind, Reference: obs.ID})
					done <- v
				}()
				waitReadQueued(t, e, "Pv_"+kind)
				cancel()
				if v := <-done; v == nil || v.Phase != "query_cancelled" {
					t.Fatalf("read cancellation: %+v", v)
				}
				return
			}
			result, apiErr := e.App(t.Context(), "agent", "Pv_"+kind, &protocol.AppRequest{
				Kind: kind, Reference: obs.ID, Target: target,
			})
			if apiErr != nil || result == nil || result.Error == nil {
				t.Fatalf("App(%s) = %+v, %v; want controlled busy error", kind, result, apiErr)
			}
			if result.Error.Code == protocol.CodeUnsupported || result.Error.Code == protocol.CodeWindowActionPrimary {
				t.Fatalf("App(%s) unexpectedly rejected at mode/backend gate: %+v", kind, result.Error)
			}
			if result.Error.Code != protocol.CodeDeviceBusy {
				t.Fatalf("App(%s) error = %s, want %s", kind, result.Error.Code, protocol.CodeDeviceBusy)
			}
		})
	}

	t.Run("shell_root_denied", func(t *testing.T) {
		result, apiErr := e.Shell(t.Context(), "agent", "Pshellroot", &protocol.ShellRequest{
			Reference: obs.ID, Command: "id", Root: true,
		})
		if apiErr != nil || result == nil || result.Error == nil || result.Error.Code != protocol.CodeRootUnavailable {
			t.Fatalf("Shell(root=true) = %+v, %v; want %s", result, apiErr, protocol.CodeRootUnavailable)
		}
	})

	t.Run("shell_non_root_admitted", func(t *testing.T) {
		result, apiErr := e.Shell(t.Context(), "agent", "Pshell", &protocol.ShellRequest{
			Reference: obs.ID, Command: "id", Root: false,
		})
		if apiErr != nil || result == nil || result.Error == nil {
			t.Fatalf("Shell(root=false) = %+v, %v; want controlled busy error", result, apiErr)
		}
		if result.Error.Code != protocol.CodeDeviceBusy {
			t.Fatalf("Shell(root=false) error = %s, want %s", result.Error.Code, protocol.CodeDeviceBusy)
		}
	})
}
