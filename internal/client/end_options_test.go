package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestEndWithOptionsEncodesAllowBorrowed pins the only wire difference between
// End and the explicit override: the default request omits the member and the
// explicit request carries a boolean true.
func TestEndWithOptionsEncodesAllowBorrowed(t *testing.T) {
	var captured requestCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureRequest(t, r)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()
	c := newTestClient(t, server.URL)

	if _, err := c.EndWithOptions(context.Background(),
		&protocol.EndRequest{Reference: "O1", AllowBorrowed: true}); err != nil {
		t.Fatalf("EndWithOptions: %v", err)
	}
	if captured.path != "/api/end" || !strings.Contains(captured.body, `"allow_borrowed":true`) {
		t.Fatalf("explicit request: path=%q body=%s", captured.path, captured.body)
	}

	captured = requestCapture{}
	if _, err := c.End(context.Background(), "O1"); err != nil {
		t.Fatalf("End: %v", err)
	}
	if captured.path != "/api/end" || strings.Contains(captured.body, "allow_borrowed") {
		t.Fatalf("default request: path=%q body=%s", captured.path, captured.body)
	}
}