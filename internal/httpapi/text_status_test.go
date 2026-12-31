package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestFinishUsesPhaseSpecificTextStatus proves a controlled tool error can keep
// the documented 422 static-text status even when the same wire code maps to
// 409 after claim. The result JSON is unchanged.
func TestFinishUsesPhaseSpecificTextStatus(t *testing.T) {
	recorder := httptest.NewRecorder()
	server := &Server{}
	result := &protocol.Result{
		OperationID: "Pstatic", Outcome: "not_executed",
		Error:      &protocol.Error{Code: protocol.CodeTextTargetUnknown, Message: "文字操作需要可确认的真实输入对象"},
		HTTPStatus: 422,
	}
	server.finish(recorder, httptest.NewRequest(http.MethodPost, "/api/act", nil), result, nil)
	if recorder.Code != 422 {
		t.Fatalf("status = %d, want 422", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	result.HTTPStatus = 0
	server.finish(recorder, httptest.NewRequest(http.MethodPost, "/api/act", nil), result, nil)
	if recorder.Code != 409 {
		t.Fatalf("code-only status = %d, want 409", recorder.Code)
	}
}

// TestFinishTextSubmitNotExecutedIsConflict pins the partial text act on the
// HTTP boundary: the closed code maps to 409, the renamed write/submit snapshot
// stays in the body, and a delivered ready observation never changes the
// status of a confirmed partial outcome.
func TestFinishTextSubmitNotExecutedIsConflict(t *testing.T) {
	recorder := httptest.NewRecorder()
	server := &Server{}
	result := &protocol.Result{
		OperationID: "Ppartial",
		Outcome:     protocol.OutcomePartial,
		TextInput: &protocol.TextInputView{
			Write: protocol.TextInputExecuted, Submit: protocol.TextInputNotExecuted,
		},
		Error: &protocol.Error{
			Code:    protocol.CodeTextSubmitNotExecuted,
			Message: "写入已确认，提交未派发",
			Details: map[string]any{
				"stage": "submit", "reason": "submit_target_unconfirmed", "candidate_count": 0,
				"dispatch": map[string]any{
					"focus": "not_attempted", "write": "executed", "submit": "not_attempted",
				},
			},
		},
		Observation: &protocol.Observation{Status: "complete", ID: "O2"},
		Recovery: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("Ppartial"), "Check the current screen without repeating the action."),
	}
	server.finish(recorder, httptest.NewRequest(http.MethodPost, "/api/act", nil), result, nil)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
	var decoded protocol.Result
	if err := protocol.Decode(recorder.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if decoded.Outcome != protocol.OutcomePartial {
		t.Fatalf("outcome = %q, want partial", decoded.Outcome)
	}
	if decoded.TextInput == nil || decoded.TextInput.Write != protocol.TextInputExecuted ||
		decoded.TextInput.Submit != protocol.TextInputNotExecuted {
		t.Fatalf("text_input = %+v", decoded.TextInput)
	}
	if decoded.Error == nil || decoded.Error.Code != protocol.CodeTextSubmitNotExecuted {
		t.Fatalf("error = %+v", decoded.Error)
	}
	if decoded.Observation == nil || decoded.Observation.ID != "O2" {
		t.Fatalf("observation = %+v", decoded.Observation)
	}
	if decoded.Recovery == nil || decoded.Recovery.Action != protocol.RecoveryActionCheck ||
		decoded.Recovery.Call == nil || decoded.Recovery.Call.Tool != "observe" ||
		decoded.Recovery.Call.Arguments.Reference != "Ppartial" {
		t.Fatalf("recovery = %+v", decoded.Recovery)
	}
}

func TestFinishDecoratedPrefix(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusConflict} {
		r := &protocol.Result{OperationID: "Pverify", Outcome: "executed", Warnings: []protocol.WarningView{{
			Code: "text_readback_mismatch", Stage: "verify", Reason: "suspected_decorated_prefix", ExpectedLen: new(4), ActualLen: new(8),
		}}}
		if status == http.StatusConflict {
			r.Outcome = protocol.OutcomePartial
			r.TextInput = &protocol.TextInputView{Write: protocol.TextInputExecuted, Submit: protocol.TextInputNotExecuted}
			r.Error = &protocol.Error{Code: protocol.CodeTextSubmitNotExecuted, Message: "partial", Details: map[string]any{
				"stage": "verify", "reason": "readback_mismatch", "dispatch": map[string]any{"focus": "not_attempted", "write": "dispatched", "submit": "not_attempted"},
			}}
		}
		rec := httptest.NewRecorder()
		(&Server{}).finish(rec, httptest.NewRequest(http.MethodPost, "/api/act", nil), r, nil)
		var body protocol.Result
		if rec.Code != status || protocol.Decode(rec.Body.Bytes(), &body) != nil || body.Outcome != r.Outcome || len(body.Warnings) != 1 || body.Warnings[0].Reason != r.Warnings[0].Reason {
			t.Fatalf("prefix projection failed for HTTP %d", status)
		}
		if status == http.StatusConflict && (body.Error == nil || body.Error.Details["reason"] != "readback_mismatch") {
			t.Fatal("generic error reason changed")
		}
	}
}

// TestActRouteRejectsRetiredAndIllegalSubmitMembers proves the HTTP boundary
// shares the strict act decoder: retired press_enter/auto_submit/submit_ref
// names and illegal submit values all stop as 422 before any engine work.
func TestActRouteRejectsRetiredAndIllegalSubmitMembers(t *testing.T) {
	bodies := []string{
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","press_enter":false}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":null}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":"true"}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"n5"}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"enter_key"}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":null}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":true}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":""}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":"enter"}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":"Enter_Key"}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":"n0"}`,
		`{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":"n01"}`,
		`{"reference":"O1","kind":"key","key":"BACK","submit":"enter_key"}`,
		`{"reference":"O1","kind":"tap","target":{"ref":"n1"},"submit":"n5"}`,
	}
	for _, body := range bodies {
		server := newAppTestServer()
		reachedEngine, status, result := serveAdmissionRequest(t, server, "act", body)
		if reachedEngine {
			t.Fatalf("illegal act text member reached the engine: %s", body)
		}
		if status != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422: %s", status, body)
		}
		if result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest {
			t.Fatalf("error = %+v, want invalid_request: %s", result.Error, body)
		}
	}
}

func TestStatusWaitMSPassthroughAndValidation(t *testing.T) {
	s := newAppTestServer()
	s.engine = newControlSyncTestEngine(t)
	defer s.engine.Shutdown(t.Context())

	// Valid self wait_ms passes through to StatusWithRequest and returns without error.
	w := doAppRequest(t, s, http.MethodPost, "/api/status", `{"wait_ms":1}`, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	res := decodeAppResult(t, w)
	if res.Error != nil || res.CanStart == nil {
		t.Fatalf("unexpected status result: %+v", res)
	}

	// O reference with positive wait_ms is rejected 422 invalid_request with nil recovery.
	for _, body := range []string{
		`{"reference":"O1","wait_ms":1}`,
		`{"wait_ms":5001}`,
		`{"wait_ms":-1}`,
		`{"wait_ms":null}`,
	} {
		rec := doAppRequest(t, s, http.MethodPost, "/api/status", body, true)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422", body, rec.Code)
		}
		out := decodeAppResult(t, rec)
		if out.Error == nil || out.Error.Code != protocol.CodeInvalidRequest || out.Recovery != nil {
			t.Fatalf("%s: result = %+v, want invalid_request with nil recovery", body, out)
		}
	}
}

func TestAccessLayerRecovery(t *testing.T) {
	s := newAppTestServer()
	s.engine = newControlSyncTestEngine(t)
	defer s.engine.Shutdown(t.Context())

	// API contract_mismatch -> 409 + user recovery.
	req := httptest.NewRequest(http.MethodPost, "/api/status", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+s.cfg.AgentToken)
	req.Header.Set(ContractHeader, "old")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	out := decodeAppResult(t, w)
	if w.Code != http.StatusConflict || out.Error == nil || out.Error.Code != protocol.CodeContractMismatch ||
		out.Recovery == nil || out.Recovery.Action != protocol.RecoveryActionUser ||
		out.Recovery.Message != "Ask the user to update the client and service to matching contract versions." {
		t.Fatalf("api contract_mismatch = %d %+v", w.Code, out)
	}

	// Control sync contract_mismatch -> 409 + user recovery.
	syncBody := strings.Replace(installHeartbeat+`}`, `"contract_version":"`+protocol.ContractVersion+`"`, `"contract_version":"old"`, 1)
	req = httptest.NewRequest(http.MethodPost, "/v1/control/sync", strings.NewReader(syncBody))
	req.Header.Set("Authorization", "Bearer "+s.cfg.ControlToken)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	out = decodeAppResult(t, w)
	if w.Code != http.StatusConflict || out.Error == nil || out.Error.Code != protocol.CodeContractMismatch ||
		out.Recovery == nil || out.Recovery.Action != protocol.RecoveryActionUser ||
		out.Recovery.Message != "Ask the user to update the client and service to matching contract versions." {
		t.Fatalf("sync contract_mismatch = %d %+v", w.Code, out)
	}

	// Minimal STOP remains exempt from the normal contract check.
	req = httptest.NewRequest(http.MethodPost, "/v1/control/stop", strings.NewReader(`{"contract_version":"old","app_instance_id":"`+deliveryAppID+`","stop_seq":1,"reason":"user_stop"}`))
	req.Header.Set("Authorization", "Bearer "+s.cfg.ControlToken)
	req.Header.Set(ContractHeader, "old")
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("minimal stop status = %d, body = %s", w.Code, w.Body.String())
	}

	// delivery_unavailable -> 503 + check message recovery.
	w = httptest.NewRecorder()
	writeAPIError(w, protocol.NewError(http.StatusServiceUnavailable, protocol.CodeDeliveryUnavailable, "busy"))
	out = decodeAppResult(t, w)
	if w.Code != http.StatusServiceUnavailable || out.Recovery == nil ||
		out.Recovery.Action != protocol.RecoveryActionCheck || out.Recovery.Call != nil ||
		out.Recovery.Message != "Allow the current response to finish before requesting more data." {
		t.Fatalf("delivery_unavailable = %d %+v", w.Code, out)
	}

	// Auth / method / invalid_request -> nil recovery.
	for _, code := range []string{protocol.CodeUnauthorized, protocol.CodeInvalidRequest, protocol.CodeReferenceInvalid} {
		w = httptest.NewRecorder()
		writeAPIError(w, protocol.NewError(protocol.Status(code), code, "err"))
		out = decodeAppResult(t, w)
		if out.Recovery != nil {
			t.Fatalf("%s unexpectedly attached recovery: %+v", code, out.Recovery)
		}
	}
}
