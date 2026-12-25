package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func actWaitRequest() *protocol.ActRequest {
	return &protocol.ActRequest{
		Reference: "O1", Operation: protocol.Operation{Type: "key", Key: "BACK"},
		Image: true, WaitFor: &protocol.ActWaitOptions{
			Target: &protocol.QueryTarget{Role: protocol.RoleInput},
			State:  &protocol.QueryState{Enabled: new(false), Value: new("")},
			Until:  protocol.WaitTriggerUnique, Stable: true, Full: true,
		},
	}
}

func TestActWaitClientBudget(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		wait                   *protocol.ActWaitOptions
		explicit, parent, want time.Duration
	}{
		{"ordinary", nil, 0, 0, 90 * time.Second},
		{"default", &protocol.ActWaitOptions{}, 0, 0, 155 * time.Second},
		{"short", &protocol.ActWaitOptions{TimeoutSeconds: new(1)}, 0, 0, 151 * time.Second},
		{"long", &protocol.ActWaitOptions{TimeoutSeconds: new(40)}, 0, 0, 190 * time.Second},
		{"explicit", &protocol.ActWaitOptions{}, 5 * time.Second, 0, 5 * time.Second},
		{"parent", &protocol.ActWaitOptions{}, 0, 3 * time.Second, 3 * time.Second},
	} {
		synctest.Test(t, func(t *testing.T) {
			var budget time.Duration
			client := newTestClient(t, "http://fixture", func(c *Config) {
				c.Timeout = tc.explicit
				c.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					defer r.Body.Close()
					deadline, _ := r.Context().Deadline()
					budget = time.Until(deadline)
					w := httptest.NewRecorder()
					writeResponse(w, http.StatusOK, `{"outcome":"executed"}`)
					return w.Result(), nil
				})}
			})
			ctx := t.Context()
			if tc.parent > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.parent)
				defer cancel()
			}
			request := actWaitRequest()
			request.WaitFor = tc.wait
			if _, err := client.Act(ctx, request); err != nil {
				t.Fatal(err)
			}
			if budget != tc.want {
				t.Fatalf("%s: outgoing request has budget %v, want %v", tc.name, budget, tc.want)
			}
		})
	}
}

func TestActWaitClientRejectsBeforeTransport(t *testing.T) {
	client := newTestClient(t, "http://fixture", func(c *Config) {
		c.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			t.Error("invalid wait reached transport")
			return nil, http.ErrAbortHandler
		})}
	})
	for _, wait := range []*protocol.ActWaitOptions{
		{TimeoutSeconds: new(0)}, {TimeoutSeconds: new(41)}, {TimeoutSeconds: new(1), Stable: true},
		{Target: &protocol.QueryTarget{Text: "(", Match: protocol.QueryMatchRegex}},
		{State: &protocol.QueryState{Enabled: new(false)}}, {Until: protocol.WaitTriggerExists},
		{}, // also set watch below
	} {
		request := actWaitRequest()
		request.WaitFor = wait
		if *wait == (protocol.ActWaitOptions{}) {
			request.Image = false
			request.Watch = &protocol.ActWatchOptions{}
		}
		_, err := client.Act(t.Context(), request, WithOperationID("Pbad"))
		if e := requireClientError(t, err); e.Code != protocol.CodeInvalidRequest || e.OperationID != "Pbad" {
			t.Fatalf("unexpected admission error: %+v", e)
		}
	}
}

func TestActWaitClientImageAndRecovery(t *testing.T) {
	const prefix = `{"operation_id":"Pact","outcome":"executed",`
	const wait = `"wait":{"trigger":"timeout","elapsed_ms":5001,"condition":"met","observation_id":"O2","matches":["n3"],"total":1,"target_total":1}`
	const noTree = `"wait":{"trigger":"unique","elapsed_ms":2}`
	for _, tc := range []struct {
		name                   string
		code                   int
		body                   string
		bound, image, readOnly bool
	}{
		{"complete", 200, prefix + wait + `,"observation":{"status":"complete","id":"O2","image":{"captured_at":"2026-12-10T00:00:05Z","width":400,"height":800,"media_type":"image/jpeg","base64":"QUJD"}}}`, true, true, false},
		{"image missing", 200, prefix + wait + `,"observation":{"status":"partial","id":"O2","missing":["image"]}}`, true, false, false},
		{"read-only image", 503, prefix + noTree + `,"observation":{"status":"partial","missing":["tree"],"image":` + actWatchImageJSON + `}}`, false, true, true},
		{"failed", 503, prefix + noTree + `,"observation":{"status":"failed","missing":["tree"],"error":{"code":"hierarchy_unavailable","message":"failed"}}}`, false, false, false},
		{"duplicate", 200, prefix + wait + `}`, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := make(chan requestCapture, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent <- captureRequest(t, r)
				writeResponse(w, tc.code, tc.body)
			}))
			defer server.Close()
			request := actWaitRequest()
			response, err := newTestClient(t, server.URL).Act(t.Context(), request, WithOperationID("Pact"))
			if err != nil {
				t.Fatal(err)
			}
			capture := <-sent
			assertToolRequest(t, capture, "/api/act")
			wire, apiErr := protocol.DecodeAct([]byte(capture.body))
			if apiErr != nil || !reflect.DeepEqual(request, wire) || capture.headers.Get(operationHeader) != "Pact" {
				t.Fatal("lost request fields or P")
			}
			result := response.Result
			if response.HTTPStatus != tc.code || response.OperationID != "Pact" || result.Outcome != "executed" || result.Wait == nil ||
				(result.Wait.ObservationID == "O2") != tc.bound || (response.Image != nil) != tc.image || result.Image != nil {
				t.Fatalf("unexpected response: %+v wait=%+v", response, result.Wait)
			}
			if tc.bound && (result.Wait.Trigger != protocol.WaitTriggerTimeout || result.Wait.Condition != protocol.WaitConditionMet) ||
				!tc.bound && (result.Wait.Trigger != protocol.WaitTriggerUnique || result.Wait.Condition != "") {
				t.Fatalf("unexpected wait summary: %+v", result.Wait)
			}
			if tc.image && (response.Image.ReadOnly != tc.readOnly || string(response.Image.Data) != "ABC" || result.Observation.Image.Base64 != "") {
				t.Fatal("observation image incorrectly projected")
			}
		})
	}
}

func TestActWaitClientRetainsOperationAfterDisconnect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(operationHeader) != "Plost" {
			t.Error("missing operation ID")
		}
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()
	_, err := newTestClient(t, server.URL).Act(t.Context(), actWaitRequest(), WithOperationID("Plost"))
	if e := requireClientError(t, err); e.Code != ErrorTransport || e.OperationID != "Plost" {
		t.Fatalf("transport failure lost operation: %+v", e)
	}
}
