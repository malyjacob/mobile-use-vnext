package client

import (
	"context"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWarningsOverHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeResponse(w, http.StatusOK, `{"operation_id":"Pw","outcome":"executed","warnings":[{"code":"overlapped_point","refs":["n1"]}]}`)
	}))
	defer server.Close()
	c := newTestClient(t, server.URL)
	response, err := c.Act(context.Background(), &protocol.ActRequest{Reference: "O1", Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n1"}}}, WithOperationID("Pw"))
	if err != nil {
		t.Fatal(err)
	}
	if response.Result == nil || len(response.Result.Warnings) != 1 || response.Result.Warnings[0].Refs[0] != "n1" {
		t.Fatalf("lost warning: %+v", response)
	}
}
