package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestNewRequestIDIsValid(t *testing.T) {
	id := NewRequestID()
	if !eventlog.IsValidRequestID(id) {
		t.Fatalf("NewRequestID() = %q, want valid request ID", id)
	}
	if other := NewRequestID(); other == id {
		t.Fatalf("NewRequestID() returned duplicate %q", id)
	}
}

func TestRequestIDHeaderPropagationAndPrecedence(t *testing.T) {
	captures := make(chan requestCapture, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captures <- captureRequest(t, r)
		switch r.URL.Path {
		case "/api/status":
			writeResponse(w, http.StatusOK, `{"operation_state":"not_seen","can_start":true}`)
		case "/api/inspect":
			writeResponse(w, http.StatusOK, `{}`)
		case "/api/diagnose":
			writeResponse(w, http.StatusOK, `{}`)
		default:
			writeResponse(w, http.StatusOK, `{"operation_id":"P1","outcome":"executed"}`)
		}
	}))
	defer server.Close()

	c := newTestClient(t, server.URL)

	t.Run("context forwards on status inspect diagnose and end", func(t *testing.T) {
		ctx := eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rctx01234567"})
		if _, err := c.Status(ctx, ""); err != nil {
			t.Fatalf("Status: %v", err)
		}
		if _, err := c.Inspect(ctx, &protocol.InspectRequest{Reference: "O1", HasNode: true, Node: "n1"}); err != nil {
			t.Fatalf("Inspect: %v", err)
		}
		if _, err := c.Diagnose(ctx, &protocol.DiagnoseRequest{}); err != nil {
			t.Fatalf("Diagnose: %v", err)
		}
		if _, err := c.EndWithOptions(ctx, &protocol.EndRequest{Reference: "P1", AllowBorrowed: true}); err != nil {
			t.Fatalf("EndWithOptions: %v", err)
		}
		for _, wantPath := range []string{"/api/status", "/api/inspect", "/api/diagnose", "/api/end"} {
			got := <-captures
			if got.path != wantPath {
				t.Fatalf("path = %q, want %q", got.path, wantPath)
			}
			if got.headers.Get(requestHeader) != "Rctx01234567" {
				t.Fatalf("%s header = %q, want Rctx01234567", wantPath, got.headers.Get(requestHeader))
			}
		}
	})

	t.Run("explicit option overrides context", func(t *testing.T) {
		ctx := eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rctx00000001"})
		if _, err := c.Start(ctx, WithRequestID("Ropt00000002")); err != nil {
			t.Fatalf("Start: %v", err)
		}
		got := <-captures
		if got.headers.Get(requestHeader) != "Ropt00000002" {
			t.Fatalf("header = %q, want Ropt00000002", got.headers.Get(requestHeader))
		}
	})

	t.Run("explicit invalid option wins and omits header", func(t *testing.T) {
		ctx := eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "Rctx00000003"})
		if _, err := c.Start(ctx, WithRequestID("bad id!")); err != nil {
			t.Fatalf("Start: %v", err)
		}
		got := <-captures
		if values := got.headers.Values(requestHeader); len(values) != 0 {
			t.Fatalf("expected no %s header, got %v", requestHeader, values)
		}
	})

	t.Run("invalid context id is silently omitted", func(t *testing.T) {
		ctx := eventlog.WithContext(context.Background(), eventlog.TraceContext{RequestID: "invalid header\r\n"})
		if _, err := c.Status(ctx, ""); err != nil {
			t.Fatalf("Status: %v", err)
		}
		got := <-captures
		if values := got.headers.Values(requestHeader); len(values) != 0 {
			t.Fatalf("expected no %s header, got %v", requestHeader, values)
		}
	})
}

func TestHTTPStatusPreservedOnStructuredAndNonJSONErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/start":
			writeResponse(w, http.StatusConflict, `{"error":{"code":"device_busy","message":"busy"}}`)
		case "/api/status":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("not json"))
		}
	}))
	defer server.Close()

	c := newTestClient(t, server.URL)

	resp, err := c.Start(context.Background())
	if resp == nil || resp.HTTPStatus != http.StatusConflict {
		t.Fatalf("Start response status = %v, want 409", resp)
	}
	clientErr := requireClientError(t, err)
	if clientErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("Start error HTTPStatus = %d, want 409", clientErr.HTTPStatus)
	}

	_, err = c.Status(context.Background(), "")
	statusErr := requireClientError(t, err)
	if statusErr.HTTPStatus != http.StatusBadGateway {
		t.Fatalf("Status error HTTPStatus = %d, want 502", statusErr.HTTPStatus)
	}
}
