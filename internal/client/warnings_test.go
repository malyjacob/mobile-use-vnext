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

func TestExtendedWarningsOverHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeResponse(w, http.StatusOK, `{"operation_id":"Pw","outcome":"executed","warnings":[`+
			`{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors","refs":["n2"]},`+
			`{"code":"text_readback_mismatch","stage":"verify","reason":"length_changed","expected_len":7,"actual_len":5},`+
			`{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale"}]}`)
	}))
	defer server.Close()
	c := newTestClient(t, server.URL)
	response, err := c.Act(context.Background(), &protocol.ActRequest{Reference: "O1", Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n1"}}}, WithOperationID("Pw"))
	if err != nil {
		t.Fatal(err)
	}
	if response.Result == nil || len(response.Result.Warnings) != 3 {
		t.Fatalf("lost extended warnings: %+v", response)
	}
	mismatch := response.Result.Warnings[1]
	if mismatch.Stage != "verify" || mismatch.Reason != "length_changed" ||
		mismatch.ExpectedLen == nil || *mismatch.ExpectedLen != 7 ||
		mismatch.ActualLen == nil || *mismatch.ActualLen != 5 {
		t.Fatalf("mismatch warning = %+v", mismatch)
	}
}
