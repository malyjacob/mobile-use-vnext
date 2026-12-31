package mcp

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func endReceipt(state string) *protocol.Result {
	return &protocol.Result{OperationID: "P2", Outcome: "executed", Cleanup: &protocol.Cleanup{State: state}}
}

func TestExplicitEndBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var calls []int64
		end := endReceipt("pending")
		waitEndCleanup(t.Context(), "P2", end, func(ctx context.Context, p string) (*client.Response, error) {
			calls = append(calls, time.Since(start).Milliseconds())
			next := endReceipt("pending")
			next.OperationState = "finished"
			next.Cleanup.Tasks = "pending"
			if len(calls) == 6 {
				next.Cleanup.Tasks = "confirmed"
			}
			if len(calls) == 7 {
				<-ctx.Done()
				next.Cleanup.State = "complete"
			}
			return &client.Response{Result: next}, nil
		})
		if time.Since(start) != 5*time.Second || !slices.Equal(calls, []int64{100, 300, 700, 1500, 2500, 3500, 4500}) ||
			end.Cleanup.State != "pending" || end.Cleanup.Tasks != "confirmed" {
			t.Fatalf("calls=%v elapsed=%v cleanup=%+v", calls, time.Since(start), end.Cleanup)
		}
	})
}

func TestExplicitEndStopConditions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, state := range []string{"complete", "unconfirmed", "not_applicable", "pending"} {
			end := endReceipt(state)
			if state == "pending" {
				end.Error = &protocol.Error{Code: protocol.CodeEndBorrowed}
			}
			waitEndCleanup(t.Context(), "P2", end, func(context.Context, string) (*client.Response, error) {
				t.Fatal("unexpected status call")
				return nil, nil
			})
		}
		for _, mode := range []string{"error", "wrongP", "unconfirmed", "cancel"} {
			ctx, cancel := context.WithCancel(t.Context())
			end := endReceipt("pending")
			calls := 0
			waitEndCleanup(ctx, "P2", end, func(context.Context, string) (*client.Response, error) {
				calls++
				next := endReceipt("pending")
				next.OperationState = "finished"
				next.Cleanup.Execution = "confirmed"
				next.Recovery = protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P2"), "")
				if calls == 2 {
					switch mode {
					case "error":
						return nil, context.DeadlineExceeded
					case "wrongP":
						next.OperationID = "P3"
					case "cancel":
						cancel()
					}
					next.Cleanup.State = "unconfirmed"
					next.Recovery = nil
				}
				return &client.Response{Result: next}, nil
			})
			cancel()
			want := "pending"
			if mode == "unconfirmed" {
				want = mode
			}
			if calls != 2 || end.Cleanup.Execution != "confirmed" || end.Cleanup.State != want || (end.Recovery == nil) != (want == "unconfirmed") {
				t.Fatalf("%s calls=%d result=%+v", mode, calls, end)
			}
		}
	})
}

func TestExplicitEndRefreshesCleanup(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("end", func(w http.ResponseWriter, r *http.Request, _ string) {
		writeTestJSON(w, 200, fmt.Sprintf(`{"operation_id":%q,"outcome":"executed","target_reference":"P1","cleanup":{"state":"pending","execution":"confirmed","tasks":"pending","recents":"pending","display":"pending"},"recovery":{"action":"check","call":{"tool":"status","arguments":{"reference":%q,"wait_ms":5000}}}}`, testOperationHeader(r), testOperationHeader(r)))
	})
	fake.setHandler("status", func(w http.ResponseWriter, r *http.Request, body string) {
		p := fake.requestsFor("end")[0].OperationID
		if body != fmt.Sprintf(`{"reference":%q}`, p) {
			t.Errorf("wrong status reference: %s", body)
		}
		writeTestJSON(w, 200, fmt.Sprintf(`{"operation_id":%q,"operation_state":"finished","outcome":"executed","phase":"ended","cleanup":{"state":"complete","execution":"confirmed","tasks":"confirmed","recents":"confirmed","display":"confirmed"}}`, p))
	})
	a := adapter{client: newTestDeviceClient(t, fake)}
	exec := a.run(t.Context(), testDefinitionByName(t, "end"), []byte(`{"reference":"P1"}`))
	result := exec.result
	if result.Cleanup == nil || result.Cleanup.State != "complete" || result.Recovery != nil || result.TargetReference != "P1" || result.OperationState != "" || result.Outcome != "executed" || result.OperationID != fake.requestsFor("end")[0].OperationID || fake.requestCount("end") != 1 || fake.requestCount("status") != 1 {
		t.Fatalf("end result=%+v, status calls=%d", result, fake.requestCount("status"))
	}
}
