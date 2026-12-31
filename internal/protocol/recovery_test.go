package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
)

func intPtr(v int) *int { return &v }

func TestRecoveryConstantsAndInputState(t *testing.T) {
	if MaxRecoveryMessageBytes != 192 || MaxStatusWaitMS != 5000 ||
		RecommendedSelfStatusWaitMS != 3000 || RecommendedOpStatusWaitMS != 5000 {
		t.Fatalf("unexpected recovery/status constants")
	}
	r := &Result{InputState: InputStateClaimed}
	raw, err := JSON(r)
	if err != nil {
		t.Fatalf("JSON(InputState): %v", err)
	}
	var decoded Result
	if err := Decode(raw, &decoded); err != nil {
		t.Fatalf("Decode(InputState): %v", err)
	}
	if decoded.InputState != InputStateClaimed || decoded.Recovery != nil {
		t.Fatalf("decoded = %+v", decoded)
	}
	for k, v := range map[string]string{
		InputStateEffective: "effective",
		InputStateExpired:   "expired",
		InputStateRevoked:   "revoked",
		InputStateClaimed:   "claimed",
		InputStateRetired:   "retired",
	} {
		if k != v {
			t.Fatalf("InputState constant %q != %q", k, v)
		}
	}
}

func TestReferenceValidators(t *testing.T) {
	maxP := "P" + strings.Repeat("a", MaxReferenceLen-1)
	maxO := "O" + strings.Repeat("9", MaxReferenceLen-1)
	for _, ref := range []string{"P1", "P_a-Z0", maxP} {
		if !ValidOperationReference(ref) || !ValidReferenceID(ref) || ValidObservationReference(ref) {
			t.Fatalf("operation ref %q misclassified", ref)
		}
	}
	for _, ref := range []string{"O1", "O_a-Z0", maxO} {
		if !ValidObservationReference(ref) || !ValidReferenceID(ref) || ValidOperationReference(ref) {
			t.Fatalf("observation ref %q misclassified", ref)
		}
	}
	for _, bad := range []string{"", "P", "O", "X1", "n1", "P 1", "O.1", "P:1", maxP + "x", maxO + "x"} {
		if ValidOperationReference(bad) || ValidObservationReference(bad) || ValidReferenceID(bad) {
			t.Fatalf("bad ref %q unexpectedly accepted", bad)
		}
	}
}

func TestRecoveryAllValidShapesAndFixedOrder(t *testing.T) {
	cases := []struct {
		name string
		rec  *Recovery
		want string
	}{
		{"retry", RecoveryRetry(), `{"action":"retry"}`},
		{"revise", RecoveryRevise(`Choose "Submit" and try again.`), `{"action":"revise","message":"Choose \"Submit\" and try again."}`},
		{"check_msg", RecoveryCheckMessage("Verify the result."), `{"action":"check","message":"Verify the result."}`},
		{"check_status_self", RecoveryCheckCall(RecoveryCallStatusSelf(), ""), `{"action":"check","call":{"tool":"status","arguments":{}}}`},
		{"check_status_wait", RecoveryCheckCall(RecoveryCallStatusWait(), ""), `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":3000}}}`},
		{"check_status_op", RecoveryCheckCall(RecoveryCallStatusOp("P123"), ""), `{"action":"check","call":{"tool":"status","arguments":{"reference":"P123"}}}`},
		{"check_status_op_wait", RecoveryCheckCall(RecoveryCallStatusOpWait("P123"), "Check the operation before repeating it."), `{"action":"check","call":{"tool":"status","arguments":{"reference":"P123","wait_ms":5000}},"message":"Check the operation before repeating it."}`},
		{"check_observe", RecoveryCheckCall(RecoveryCallObserve("P45"), "Observe again."), `{"action":"check","call":{"tool":"observe","arguments":{"reference":"P45"}},"message":"Observe again."}`},
		{"check_snap_O", RecoveryCheckCall(RecoveryCallSnap("O99"), ""), `{"action":"check","call":{"tool":"snap","arguments":{"reference":"O99"}}}`},
		{"check_snap_P", RecoveryCheckCall(RecoveryCallSnap("P99"), ""), `{"action":"check","call":{"tool":"snap","arguments":{"reference":"P99"}}}`},
		{"check_app_list_session", RecoveryCheckCall(RecoveryCallAppList("P7", AppScopeSession), ""), `{"action":"check","call":{"tool":"app","arguments":{"kind":"list","reference":"P7","scope":"session"}}}`},
		{"check_app_list_primary", RecoveryCheckCall(RecoveryCallAppList("P7", AppScopePrimary), ""), `{"action":"check","call":{"tool":"app","arguments":{"kind":"list","reference":"P7","scope":"primary"}}}`},
		{"check_app_find", RecoveryCheckCall(RecoveryCallAppFind(), ""), `{"action":"check","call":{"tool":"app","arguments":{"kind":"find"}}}`},
		{"user", RecoveryUser("Ask the user to unlock the device."), `{"action":"user","message":"Ask the user to unlock the device."}`},
		{"stop_bare", RecoveryStop(""), `{"action":"stop"}`},
		{"stop_msg", RecoveryStop("Stopped by user."), `{"action":"stop","message":"Stopped by user."}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !ValidRecovery(tc.rec) {
				t.Fatalf("ValidRecovery(%+v) = false", tc.rec)
			}
			raw, err := JSON(tc.rec)
			if err != nil {
				t.Fatalf("JSON: %v", err)
			}
			if string(raw) != tc.want {
				t.Fatalf("wire = %s, want %s", raw, tc.want)
			}
			var decoded Recovery
			if err := Decode(raw, &decoded); err != nil {
				t.Fatalf("Decode(%s): %v", raw, err)
			}
			reencoded, err := JSON(&decoded)
			if err != nil {
				t.Fatalf("re-encode: %v", err)
			}
			if string(reencoded) != tc.want {
				t.Fatalf("roundtrip = %s, want %s", reencoded, tc.want)
			}
			// Roundtrip inside Result envelope.
			resRaw, err := JSON(&Result{Recovery: tc.rec})
			if err != nil {
				t.Fatalf("JSON(Result): %v", err)
			}
			var res Result
			if err := Decode(resRaw, &res); err != nil {
				t.Fatalf("Decode(Result): %v", err)
			}
			if res.Recovery == nil {
				t.Fatalf("Result.Recovery lost")
			}
		})
	}
}

func TestRecoveryCallsAcceptedByRealStrictDecoders(t *testing.T) {
	calls := []*RecoveryCall{
		RecoveryCallStatusSelf(),
		RecoveryCallStatusWait(),
		RecoveryCallStatusOp("P123"),
		RecoveryCallStatusOpWait("P123"),
		RecoveryCallObserve("P123"),
		RecoveryCallSnap("O123"),
		RecoveryCallSnap("P123"),
		RecoveryCallAppList("P123", AppScopeSession),
		RecoveryCallAppList("P123", AppScopePrimary),
		RecoveryCallAppFind(),
	}
	for _, call := range calls {
		if !ValidRecoveryCall(call) {
			t.Fatalf("invalid call: %+v", call)
		}
		argsJSON, err := MarshalRecoveryCallArgs(call.Arguments)
		if err != nil {
			t.Fatalf("MarshalRecoveryCallArgs(%+v): %v", call, err)
		}
		decodedArgs, err := DecodeRecoveryCallArgs(argsJSON)
		if err != nil {
			t.Fatalf("DecodeRecoveryCallArgs(%s): %v", argsJSON, err)
		}
		reencoded, err := MarshalRecoveryCallArgs(decodedArgs)
		if err != nil || string(reencoded) != string(argsJSON) {
			t.Fatalf("args roundtrip = %s err=%v, want %s", reencoded, err, argsJSON)
		}
		switch call.Tool {
		case "status":
			if _, apiErr := DecodeStatus(argsJSON); apiErr != nil {
				t.Fatalf("DecodeStatus(%s): %v", argsJSON, apiErr)
			}
		case "observe":
			if _, apiErr := DecodeObserve(argsJSON); apiErr != nil {
				t.Fatalf("DecodeObserve(%s): %v", argsJSON, apiErr)
			}
		case "snap":
			if _, apiErr := DecodeSnap(argsJSON); apiErr != nil {
				t.Fatalf("DecodeSnap(%s): %v", argsJSON, apiErr)
			}
		case "app":
			if _, apiErr := DecodeApp(argsJSON); apiErr != nil {
				t.Fatalf("DecodeApp(%s): %v", argsJSON, apiErr)
			}
		default:
			t.Fatalf("unexpected tool %q", call.Tool)
		}
	}
}

func TestCloneRecoveryDeepCopy(t *testing.T) {
	if CloneRecovery(nil) != nil {
		t.Fatal("CloneRecovery(nil) != nil")
	}
	orig := RecoveryCheckCall(RecoveryCallStatusOpWait("P1"), "Check.")
	cp := CloneRecovery(orig)
	*cp.Call.Arguments.WaitMS = 1234
	cp.Call.Arguments.Reference = "P2"
	if *orig.Call.Arguments.WaitMS != 5000 || orig.Call.Arguments.Reference != "P1" {
		t.Fatalf("CloneRecovery mutated original: %+v / %+v", orig.Call, orig.Call.Arguments)
	}
}

func TestRecoveryDecodeRejectsInvalidInputs(t *testing.T) {
	// Top-level Result with recovery:null must fail.
	var res Result
	if err := Decode([]byte(`{"recovery":null}`), &res); err == nil {
		t.Fatal("Result accepted recovery:null")
	}
	// Non-canonical inputs to Recovery decoder.
	badRecoveries := []struct {
		name string
		raw  string
	}{
		{"empty_object", `{}`},
		{"null", `null`},
		{"array", `[]`},
		{"unknown_key", `{"action":"retry","extra":1}`},
		{"case_variant_action", `{"Action":"retry"}`},
		{"case_variant_call", `{"action":"check","Call":{"tool":"status","arguments":{}}}`},
		{"case_variant_message", `{"action":"user","Message":"Fix it."}`},
		{"case_variant_tool", `{"action":"check","call":{"Tool":"status","arguments":{}}}`},
		{"case_variant_arguments", `{"action":"check","call":{"tool":"status","Arguments":{}}}`},
		{"case_variant_arg_ref", `{"action":"check","call":{"tool":"observe","arguments":{"Reference":"P1"}}}`},
		{"dup_action", `{"action":"retry","action":"retry"}`},
		{"dup_call", `{"action":"check","call":{"tool":"status","arguments":{}},"call":{"tool":"status","arguments":{}}}`},
		{"dup_message", `{"action":"user","message":"a","message":"b"}`},
		{"dup_tool", `{"action":"check","call":{"tool":"status","tool":"status","arguments":{}}}`},
		{"dup_arguments", `{"action":"check","call":{"tool":"status","arguments":{},"arguments":{}}}`},
		{"dup_arg_key", `{"action":"check","call":{"tool":"observe","arguments":{"reference":"P1","reference":"P2"}}}`},
		{"trailing_value", `{"action":"retry"}{}`},
		{"old_entry", `{"entry":"observe","reference":"O"}`},
		{"old_input_state", `{"action":"retry","input_state":"expired"}`},
		{"old_cause", `{"action":"retry","cause":"running"}`},
		{"null_action", `{"action":null}`},
		{"null_call", `{"action":"check","call":null,"message":"Check."}`},
		{"null_message", `{"action":"stop","message":null}`},
		{"null_tool", `{"action":"check","call":{"tool":null,"arguments":{}}}`},
		{"null_arguments", `{"action":"check","call":{"tool":"status","arguments":null}}`},
		{"null_arg_kind", `{"action":"check","call":{"tool":"app","arguments":{"kind":null}}}`},
		{"null_arg_reference", `{"action":"check","call":{"tool":"observe","arguments":{"reference":null}}}`},
		{"null_arg_scope", `{"action":"check","call":{"tool":"app","arguments":{"kind":"list","reference":"P1","scope":null}}}`},
		{"null_arg_wait_ms", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":null}}}`},
		{"tool_act", `{"action":"check","call":{"tool":"act","arguments":{}}}`},
		{"tool_shell", `{"action":"check","call":{"tool":"shell","arguments":{}}}`},
		{"tool_inspect", `{"action":"check","call":{"tool":"inspect","arguments":{"reference":"O1"}}}`},
		{"tool_wait_for", `{"action":"check","call":{"tool":"wait_for","arguments":{"reference":"P1"}}}`},
		{"tool_watch", `{"action":"check","call":{"tool":"watch","arguments":{"reference":"O1"}}}`},
		{"nested_node", `{"action":"check","call":{"tool":"snap","arguments":{"reference":"O1","node":"n1"}}}`},
		{"bare_P_status", `{"action":"check","call":{"tool":"status","arguments":{"reference":"P"}}}`},
		{"bare_P_observe", `{"action":"check","call":{"tool":"observe","arguments":{"reference":"P"}}}`},
		{"bare_O_snap", `{"action":"check","call":{"tool":"snap","arguments":{"reference":"O"}}}`},
		{"observe_with_O", `{"action":"check","call":{"tool":"observe","arguments":{"reference":"O1"}}}`},
		{"app_list_with_O", `{"action":"check","call":{"tool":"app","arguments":{"kind":"list","reference":"O1","scope":"session"}}}`},
		{"missing_arguments", `{"action":"check","call":{"tool":"status"}}`},
		{"missing_tool", `{"action":"check","call":{"arguments":{}}}`},
		{"illegal_scope", `{"action":"check","call":{"tool":"app","arguments":{"kind":"list","reference":"P1","scope":"all"}}}`},
		{"app_find_with_scope", `{"action":"check","call":{"tool":"app","arguments":{"kind":"find","scope":"session"}}}`},
		{"status_self_wait_0", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":0}}}`},
		{"status_self_wait_1000", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":1000}}}`},
		{"status_self_wait_5000", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":5000}}}`},
		{"status_op_wait_3000", `{"action":"check","call":{"tool":"status","arguments":{"reference":"P1","wait_ms":3000}}}`},
		{"status_wait_float", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":3000.0}}}`},
		{"status_wait_exp", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":3e3}}}`},
		{"status_wait_string", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":"3000"}}}`},
		{"status_wait_bool", `{"action":"check","call":{"tool":"status","arguments":{"wait_ms":true}}}`},
		{"observe_with_wait_ms", `{"action":"check","call":{"tool":"observe","arguments":{"reference":"P1","wait_ms":3000}}}`},
		{"snap_with_wait_ms", `{"action":"check","call":{"tool":"snap","arguments":{"reference":"O1","wait_ms":3000}}}`},
		{"app_with_wait_ms", `{"action":"check","call":{"tool":"app","arguments":{"kind":"find","wait_ms":3000}}}`},
		{"check_empty", `{"action":"check"}`},
		{"user_with_call", `{"action":"user","call":{"tool":"status","arguments":{}},"message":"Fix it."}`},
		{"revise_with_call", `{"action":"revise","call":{"tool":"status","arguments":{}},"message":"Fix it."}`},
		{"stop_with_call", `{"action":"stop","call":{"tool":"status","arguments":{}}}`},
		{"retry_with_call", `{"action":"retry","call":{"tool":"status","arguments":{}}}`},
		{"retry_with_message", `{"action":"retry","message":"Retry now."}`},
		{"user_without_message", `{"action":"user"}`},
		{"revise_without_message", `{"action":"revise"}`},
		{"msg_empty", `{"action":"user","message":""}`},
		{"retry_empty_message", `{"action":"retry","message":""}`},
		{"stop_empty_message", `{"action":"stop","message":""}`},
		{"check_call_empty_message", `{"action":"check","call":{"tool":"status","arguments":{}},"message":""}`},
		{"status_empty_reference", `{"action":"check","call":{"tool":"status","arguments":{"reference":""}}}`},
		{"status_empty_kind", `{"action":"check","call":{"tool":"status","arguments":{"kind":""}}}`},
		{"status_empty_scope", `{"action":"check","call":{"tool":"status","arguments":{"scope":""}}}`},
		{"app_find_empty_scope", `{"action":"check","call":{"tool":"app","arguments":{"kind":"find","scope":""}}}`},
		{"msg_non_ascii", `{"action":"user","message":"请解锁设备"}`},
		{"msg_too_long", `{"action":"user","message":"` + strings.Repeat("a", MaxRecoveryMessageBytes+1) + `"}`},
		{"msg_leading_space", `{"action":"user","message":" Unlock."}`},
		{"msg_trailing_space", `{"action":"user","message":"Unlock. "}`},
		{"msg_newline", `{"action":"user","message":"Unlock\nnow."}`},
		{"msg_tab", `{"action":"user","message":"Unlock\tnow."}`},
		{"msg_del", `{"action":"user","message":"Unlock` + string(rune(0x7f)) + `."}`},
		{"unknown_action", `{"action":"update","message":"Update."}`},
	}

	for _, tc := range badRecoveries {
		t.Run(tc.name, func(t *testing.T) {
			var r Recovery
			if err := Decode([]byte(tc.raw), &r); err == nil {
				t.Fatalf("Decode(%s) succeeded: %+v", tc.raw, r)
			}
			// Also test wrapped in Result.
			if err := json.Unmarshal([]byte(`{"recovery":`+tc.raw+`}`), &res, json.RejectUnknownMembers(true)); err == nil && !strings.Contains(tc.name, "trailing") {
				t.Fatalf("Result accepted invalid recovery %s", tc.raw)
			}
		})
	}

	// Trailing data in DecodeRecoveryCallArgs.
	if _, err := DecodeRecoveryCallArgs([]byte(`{"reference":"P1"} {}`)); err == nil {
		t.Fatal("DecodeRecoveryCallArgs accepted trailing value")
	}
	// Duplicate key in DecodeRecoveryCallArgs.
	if _, err := DecodeRecoveryCallArgs([]byte(`{"reference":"P1","reference":"P2"}`)); err == nil {
		t.Fatal("DecodeRecoveryCallArgs accepted duplicate key")
	}
	// Negative-zero / float / exponent / empty-string wait_ms or fields in DecodeRecoveryCallArgs.
	for _, raw := range []string{`{"wait_ms":-0}`, `{"wait_ms":3000.0}`, `{"wait_ms":3e3}`, `{"wait_ms":"3000"}`, `{"wait_ms":true}`, `{"wait_ms":null}`, `{"kind":""}`, `{"reference":""}`, `{"scope":""}`} {
		if _, err := DecodeRecoveryCallArgs([]byte(raw)); err == nil {
			t.Fatalf("DecodeRecoveryCallArgs accepted %s", raw)
		}
	}
	// Message at exact limit 192 bytes is accepted.
	exact192 := strings.Repeat("x", MaxRecoveryMessageBytes)
	if !ValidRecoveryMessage(exact192) {
		t.Fatal("192-byte ASCII message rejected")
	}
}

func TestRecoveryOutboundMarshalRejectsInvalid(t *testing.T) {
	invalid := []*Recovery{
		{},
		{Action: RecoveryActionRetry, Message: "nope"},
		{Action: RecoveryActionRetry, Call: RecoveryCallStatusSelf()},
		{Action: RecoveryActionRevise},
		{Action: RecoveryActionUser, Message: " bad"},
		{Action: RecoveryActionCheck},
		{Action: RecoveryActionCheck, Call: &RecoveryCall{Tool: "status", Arguments: RecoveryCallArgs{WaitMS: intPtr(1000)}}},
		{Action: RecoveryActionCheck, Call: &RecoveryCall{Tool: "act"}},
		{Action: RecoveryActionStop, Call: RecoveryCallStatusSelf()},
	}
	for i, rec := range invalid {
		if ValidRecovery(rec) {
			t.Fatalf("case %d unexpectedly valid: %+v", i, rec)
		}
		if _, err := JSON(rec); err == nil {
			t.Fatalf("case %d MarshalJSON succeeded: %+v", i, rec)
		}
		if _, err := JSON(&Result{Recovery: rec}); err == nil {
			t.Fatalf("case %d Result MarshalJSON succeeded: %+v", i, rec)
		}
	}
	// Verify nil pointer writes null when called directly through MarshalJSONTo.
	var r *Recovery
	if b, err := encodeRequest(func(enc *jsontext.Encoder) error { return r.MarshalJSONTo(enc) }); err != nil || string(b) != "null" {
		t.Fatalf("nil Recovery.MarshalJSONTo = %q, %v", b, err)
	}
}

func TestStatusRequestWaitMS(t *testing.T) {
	valid := []struct {
		name      string
		body      string
		wantRef   string
		wantHasR  bool
		wantWait  int
		wantHasW  bool
		wantEnc   string
	}{
		{"omitted", `{}`, "", false, 0, false, `{}`},
		{"zero", `{"wait_ms":0}`, "", false, 0, true, `{"wait_ms":0}`},
		{"one", `{"wait_ms":1}`, "", false, 1, true, `{"wait_ms":1}`},
		{"self_3000", `{"wait_ms":3000}`, "", false, 3000, true, `{"wait_ms":3000}`},
		{"max_5000", `{"wait_ms":5000}`, "", false, 5000, true, `{"wait_ms":5000}`},
		{"O_omitted", `{"reference":"O1"}`, "O1", true, 0, false, `{"reference":"O1"}`},
		{"O_zero", `{"reference":"O1","wait_ms":0}`, "O1", true, 0, true, `{"reference":"O1","wait_ms":0}`},
		{"P_5000", `{"reference":"P1","wait_ms":5000}`, "P1", true, 5000, true, `{"reference":"P1","wait_ms":5000}`},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := DecodeStatus([]byte(tc.body))
			if apiErr != nil {
				t.Fatalf("DecodeStatus(%s): %v", tc.body, apiErr)
			}
			if req.Reference != tc.wantRef || req.HasRef != tc.wantHasR || req.WaitMS != tc.wantWait || req.HasWaitMS != tc.wantHasW {
				t.Fatalf("got %+v", req)
			}
			enc, err := req.Encode()
			if err != nil || string(enc) != tc.wantEnc {
				t.Fatalf("Encode = %q err=%v, want %q", enc, err, tc.wantEnc)
			}
		})
	}

	invalid := []struct {
		name   string
		body   string
		reason string
	}{
		{"over_max", `{"wait_ms":5001}`, "out_of_range"},
		{"negative", `{"wait_ms":-1}`, "out_of_range"},
		{"float", `{"wait_ms":1.0}`, "wrong_type"},
		{"exp", `{"wait_ms":1e3}`, "wrong_type"},
		{"null", `{"wait_ms":null}`, "null_not_allowed"},
		{"string", `{"wait_ms":"1000"}`, "wrong_type"},
		{"bool", `{"wait_ms":true}`, "wrong_type"},
		{"dup_key", `{"wait_ms":0,"wait_ms":1}`, "duplicate_field"},
		{"case_variant", `{"Wait_ms":1}`, "field_case"},
		{"extra_member", `{"wait_ms":1,"extra":true}`, "unknown_field"},
		{"O_positive", `{"reference":"O1","wait_ms":1}`, "conflicting_fields"},
		{"O_5000", `{"reference":"O1","wait_ms":5000}`, "conflicting_fields"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			_, apiErr := DecodeStatus([]byte(tc.body))
			if apiErr == nil {
				t.Fatalf("DecodeStatus(%s) succeeded", tc.body)
			}
			if apiErr.HTTPStatus != http.StatusUnprocessableEntity || apiErr.Code != CodeInvalidRequest {
				t.Fatalf("DecodeStatus(%s) = %d %s", tc.body, apiErr.HTTPStatus, apiErr.Code)
			}
			if got := apiErr.Details["reason"]; got != tc.reason {
				t.Fatalf("DecodeStatus(%s) reason = %v, want %s (details=%v)", tc.body, got, tc.reason, apiErr.Details)
			}
		})
	}

	// Encoder refuses invalid combinations.
	for _, bad := range []*StatusRequest{
		{WaitMS: -1, HasWaitMS: true},
		{WaitMS: MaxStatusWaitMS + 1, HasWaitMS: true},
		{Reference: "O1", HasRef: true, WaitMS: 1, HasWaitMS: true},
		{Reference: "", HasRef: true},
		{Reference: "X1", HasRef: true},
	} {
		if _, err := bad.Encode(); err == nil {
			t.Fatalf("Encode(%+v) succeeded", bad)
		}
	}
}

func TestAccessRecoveryMapping(t *testing.T) {
	got := AccessRecovery(CodeContractMismatch)
	if !ValidRecovery(got) || got.Action != RecoveryActionUser || got.Call != nil ||
		got.Message != "Ask the user to update the client and service to matching contract versions." {
		t.Fatalf("contract_mismatch = %+v", got)
	}
	got = AccessRecovery(CodeDeliveryUnavailable)
	if !ValidRecovery(got) || got.Action != RecoveryActionCheck || got.Call != nil ||
		got.Message != "Allow the current response to finish before requesting more data." {
		t.Fatalf("delivery_unavailable = %+v", got)
	}
	for _, code := range []string{
		CodeInvalidRequest, CodeUnauthorized, CodeDeviceBusy,
		CodeDeviceLocked, CodeReferenceInvalid, CodeOperationUnknown,
	} {
		if r := AccessRecovery(code); r != nil {
			t.Fatalf("AccessRecovery(%s) = %+v, want nil", code, r)
		}
	}
}
