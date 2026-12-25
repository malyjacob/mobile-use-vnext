package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestDecoratedPrefixWarningsOverHTTP(t *testing.T) {
	const warning = `"warnings":[{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix","expected_len":4,"actual_len":8}]`
	for _, submit := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if submit {
				writeResponse(w, http.StatusConflict, `{"operation_id":"Pw","outcome":"partial","text_input":{"write":"executed","submit":"not_executed"},"error":{"code":"text_submit_not_executed","message":"partial","details":{"stage":"verify","reason":"readback_mismatch"}},`+warning+`}`)
			} else {
				writeResponse(w, http.StatusOK, `{"operation_id":"Pw","outcome":"executed",`+warning+`}`)
			}
		}))
		c := newTestClient(t, server.URL)
		resp, err := c.Act(context.Background(), &protocol.ActRequest{Reference: "O1", Operation: protocol.Operation{
			Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "test", HasAutoSubmit: true, AutoSubmit: submit,
		}}, WithOperationID("Pw"))
		server.Close()
		if resp == nil || resp.Result == nil || len(resp.Result.Warnings) != 1 || resp.Result.Warnings[0].Reason != "suspected_decorated_prefix" {
			t.Fatal("missing prefix warning")
		}
		if submit {
			var e *Error
			if !errors.As(err, &e) || e.HTTPStatus != 409 || e.Code != protocol.CodeTextSubmitNotExecuted || e.Result != resp.Result || e.Result.Error.Details["reason"] != "readback_mismatch" {
				t.Fatal("lost structured error")
			}
		} else if err != nil || resp.HTTPStatus != 200 || resp.Result.Outcome != "executed" {
			t.Fatal("unexpected write error")
		}
	}
}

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
