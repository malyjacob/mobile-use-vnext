package engine

import (
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestSyncAppStartingDisplayLostOrdering(t *testing.T) {
	const commandID = "33333333-3333-4333-8333-333333333333"
	for _, tc := range []struct {
		name       string
		stop       *protocol.AppStopPending
		results    []protocol.AppCommandResult
		wantReason string
	}{
		{
			name:       "same sync STOP wins",
			stop:       &protocol.AppStopPending{Seq: 1, Reason: "local_stop"},
			wantReason: "local_stop",
		},
		{
			name:       "display loss precedes failed result",
			results:    []protocol.AppCommandResult{{CommandID: commandID, OK: false, Dispatched: new(true)}},
			wantReason: "display_lost",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarnessWithClock(t, false)
			e := h.engine
			now := time.Now()
			session := &sessionState{
				Origin: "Pstart", Agent: "agent", State: SessionStarting, Mode: "virtual",
				AppInstanceID: h.appInstance, ModeGeneration: h.modeGen,
				Epoch: 1, StartedAt: now, ExpiresAt: now.Add(time.Minute),
				CreateCommand: commandID, CreateDelivered: true,
				Display: device.Display{Generation: commandID},
			}
			e.mu.Lock()
			e.session = session
			e.commands = append(e.commands, &appCommand{
				Command:     protocol.AppCommand{ID: commandID, Kind: "create_display"},
				RequestedAt: now, DeliveredAt: now, Ready: true,
				Kind: "create_display", AppInstance: h.appInstance,
			})
			e.mu.Unlock()

			req := readySync()
			req.AppInstanceID, req.ModeGeneration = h.appInstance, h.modeGen
			req.StopPending, req.CommandResults = tc.stop, tc.results
			req.DisplayLost = &protocol.AppDisplayLost{CreateCommandID: commandID, Generation: commandID, DisplayID: 61}
			response, apiErr := e.SyncApp(t.Context(), req)
			if apiErr != nil || response == nil || response.Control.Session == nil ||
				response.Control.Session.State != SessionEnded || response.Control.Session.Reason != tc.wantReason {
				t.Fatalf("SyncApp = %+v, %v; want terminal reason %q", response, apiErr, tc.wantReason)
			}

			e.mu.Lock()
			defer e.mu.Unlock()
			if !session.CleanupStarted || len(e.retired) != 1 || e.retired[0].session != session || e.retired[0].cleanup != e.cleanup {
				t.Fatal("expected exactly one cleanup for the original start")
			}
			target := targetOf(session)
			if target.display.ID != 0 || !target.displayLost || !displayAbsenceTerminal(target) {
				t.Fatal("the unknown-ID cleanup target lost its terminal display evidence")
			}
			if session.CreateResult != nil || session.CreateDispatched != nil {
				t.Fatal("the create result was accepted after revocation")
			}
		})
	}
}
