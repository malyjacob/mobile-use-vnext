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
	for _, submit := range []string{"", protocol.SubmitEnterKey} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if submit != "" {
				writeResponse(w, http.StatusOK, `{"operation_id":"Pw","outcome":"executed","text_input":{"write":"executed","submit":"executed"},`+warning+`}`)
			} else {
				writeResponse(w, http.StatusOK, `{"operation_id":"Pw","outcome":"executed",`+warning+`}`)
			}
		}))
		c := newTestClient(t, server.URL)
		op := protocol.Operation{
			Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "test",
		}
		if submit != "" {
			op.Submit, op.HasSubmit = submit, true
		}
		resp, err := c.Act(context.Background(), &protocol.ActRequest{Reference: "O1", Operation: op}, WithOperationID("Pw"))
		server.Close()
		if err != nil || resp == nil || resp.HTTPStatus != 200 || resp.Result == nil || resp.Result.Outcome != "executed" {
			t.Fatalf("unexpected result for submit=%q: resp=%+v err=%v", submit, resp, err)
		}
		if len(resp.Result.Warnings) != 1 || resp.Result.Warnings[0].Reason != "suspected_decorated_prefix" {
			t.Fatal("missing prefix warning")
		}
		if submit != "" && (resp.Result.TextInput == nil || resp.Result.TextInput.Submit != protocol.TextInputExecuted) {
			t.Fatalf("missing executed submit text_input: %+v", resp.Result.TextInput)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeResponse(w, http.StatusConflict, `{"operation_id":"Pw","outcome":"partial","text_input":{"write":"executed","submit":"not_executed"},"error":{"code":"text_submit_not_executed","message":"partial","details":{"stage":"submit","reason":"submit_target_unconfirmed"}},`+warning+`}`)
	}))
	defer server.Close()
	c := newTestClient(t, server.URL)
	resp, err := c.Act(context.Background(), &protocol.ActRequest{Reference: "O1", Operation: protocol.Operation{
		Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "test", Submit: protocol.SubmitEnterKey, HasSubmit: true,
	}}, WithOperationID("Pw"))
	var e *Error
	if !errors.As(err, &e) || e.HTTPStatus != 409 || e.Code != protocol.CodeTextSubmitNotExecuted || e.Result != resp.Result || e.Result.Error.Details["reason"] != "submit_target_unconfirmed" {
		t.Fatalf("lost structured error: %v", err)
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
			`{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale"},`+
			`{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"}]}`)
	}))
	defer server.Close()
	c := newTestClient(t, server.URL)
	response, err := c.Act(context.Background(), &protocol.ActRequest{Reference: "O1", Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n1"}}}, WithOperationID("Pw"))
	if err != nil {
		t.Fatal(err)
	}
	if response.Result == nil || len(response.Result.Warnings) != 4 {
		t.Fatalf("lost extended warnings: %+v", response)
	}
	if newline := response.Result.Warnings[3]; newline.Code != "text_enter_newline" || newline.Stage != "submit" || newline.Reason != "newline_inserted" {
		t.Fatalf("newline warning = %+v", newline)
	}
	mismatch := response.Result.Warnings[1]
	if mismatch.Stage != "verify" || mismatch.Reason != "length_changed" ||
		mismatch.ExpectedLen == nil || *mismatch.ExpectedLen != 7 ||
		mismatch.ActualLen == nil || *mismatch.ActualLen != 5 {
		t.Fatalf("mismatch warning = %+v", mismatch)
	}
}
