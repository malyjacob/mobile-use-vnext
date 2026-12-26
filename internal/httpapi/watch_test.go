package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func doWatchRequest(t *testing.T, server *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doAppRequest(t, server, http.MethodPost, "/api/watch", body, true)
}

// TestWatchRouteRejectsBodyOverLimit pins the 8 KiB admission bound of the
// route: the size gate runs before the strict decoder and before any engine
// work, exactly like snap.
func TestWatchRouteRejectsBodyOverLimit(t *testing.T) {
	raw := `{"reference":"O1"}`
	body := raw + strings.Repeat(" ", 8*1024-len(raw)+1)
	recorder := doWatchRequest(t, newAppTestServer(), body)
	result := decodeAppResult(t, recorder)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", recorder.Code)
	}
	if result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest {
		t.Fatalf("error = %+v, want invalid_request", result.Error)
	}
	if result.Error.Details["reason"] != "body_too_large" || !strings.Contains(result.Error.Message, "8192") {
		t.Fatalf("message = %q, want the size-limit rejection", result.Error.Message)
	}
	if result.Watch != nil || result.Image != nil || result.OperationID != "" {
		t.Fatalf("size rejection carried business facts: %+v", result)
	}
}

// TestWatchRouteAdmitsBodyAtLimitBeforeStrictDecode proves the size gate
// accepts exactly 8 KiB; the strict decoder then rejects the unknown member
// instead of readBody.
func TestWatchRouteAdmitsBodyAtLimitBeforeStrictDecode(t *testing.T) {
	raw := `{"reference":"O1","bogus":true}`
	body := raw + strings.Repeat(" ", 8*1024-len(raw))
	if len(body) != 8*1024 {
		t.Fatalf("fixture length = %d, want 8192", len(body))
	}
	recorder := doWatchRequest(t, newAppTestServer(), body)
	result := decodeAppResult(t, recorder)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", recorder.Code)
	}
	if result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest {
		t.Fatalf("error = %+v, want the strict-decode rejection", result.Error)
	}
	if result.Watch != nil || result.Image != nil || result.Observation != nil || result.Outcome != "" {
		t.Fatalf("strict rejection carried business facts: %+v", result)
	}
}

// TestWatchRouteKeepsStrictAdmission proves the route shares the one strict
// decoder: unknown or duplicate members, case variants, a trailing value and
// explicit null/out-of-set fps or frames are all refused before the engine is
// reached.
func TestWatchRouteKeepsStrictAdmission(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"unknown member", `{"reference":"O1","interval":1}`},
		{"missing reference", `{}`},
		{"empty reference", `{"reference":""}`},
		{"reference not O or P", `{"reference":"X1"}`},
		{"null fps", `{"reference":"O1","fps":null}`},
		{"null frames", `{"reference":"O1","frames":null}`},
		{"string fps", `{"reference":"O1","fps":"1"}`},
		{"boolean fps", `{"reference":"O1","fps":true}`},
		{"unsupported fps", `{"reference":"O1","fps":3}`},
		{"fps outside closed set", `{"reference":"O1","fps":1.5}`},
		{"fractional frames", `{"reference":"O1","frames":2.5}`},
		{"frames below range", `{"reference":"O1","frames":1}`},
		{"frames above range", `{"reference":"O1","frames":13}`},
		{"duplicate member", `{"reference":"O1","reference":"O2"}`},
		{"case variant", `{"Reference":"O1"}`},
		{"trailing value", `{"reference":"O1"}{"reference":"O1"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := doWatchRequest(t, newAppTestServer(), testCase.body)
			if recorder.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", recorder.Code)
			}
			result := decodeAppResult(t, recorder)
			if result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest {
				t.Fatalf("error = %+v, want invalid_request", result.Error)
			}
			if result.Watch != nil || result.Image != nil ||
				result.Observation != nil || result.Outcome != "" {
				t.Fatalf("admission rejection carried business facts: %+v", result)
			}
		})
	}
}

// TestWatchDeliveryReserveBudget pins the 3 MiB watch reservation inside the
// shared 4 MiB delivery ceiling.
func TestWatchDeliveryReserveBudget(t *testing.T) {
	if deliveryReserveWatch != 3<<20 {
		t.Fatalf("watch reserve = %d, want 3 MiB", deliveryReserveWatch)
	}
	if deliveryReserveWatch > deliveryMaxBytes {
		t.Fatalf("watch reserve = %d exceeds delivery max %d",
			deliveryReserveWatch, deliveryMaxBytes)
	}
}

// Two watch responses exceed the byte budget even with a free slot. A
// smaller delivery releasing first must wake the waiter for a fresh check.
func TestWatchDeliveryHandoff(t *testing.T) {
	s := newAppTestServer()
	first, ok := s.delivery.acquire(deliveryReserveWatch)
	if !ok {
		t.Fatal("first watch refused")
	}
	if release, changed := s.delivery.tryReserve(deliveryReserveImage + 1); release != nil || changed == nil {
		t.Fatal("admitted over budget")
	}
	small, ok := s.delivery.acquire(deliveryReserveImage)
	if !ok {
		t.Fatal("exact budget refused")
	}
	requireDelivery(t, s, 2, deliveryMaxBytes)
	tryWatch := func() <-chan struct{} {
		t.Helper()
		release, changed := s.delivery.tryReserve(deliveryReserveWatch)
		if release != nil || changed == nil {
			t.Fatal("second watch did not subscribe")
		}
		return changed
	}
	wait := tryWatch()
	small()
	select {
	case <-wait:
	default:
		t.Fatal("missed release before select")
	}
	wait = tryWatch()
	small()
	select {
	case <-wait:
		t.Fatal("stale signal or duplicate release")
	default:
	}
	first()
	select {
	case <-wait:
	default:
		t.Fatal("watch release did not wake subscriber")
	}
	second, changed := s.delivery.tryReserve(deliveryReserveWatch)
	if second == nil || changed != nil {
		t.Fatal("second watch refused")
	}
	first()
	requireDelivery(t, s, 1, deliveryReserveWatch)
	second()
	requireDelivery(t, s, 0, 0)
}

// TestWatchRouteKeepsAgentAdmission proves the shared agent gate applies: POST
// only, bearer identity and an exact ordinary contract header.
func TestWatchRouteKeepsAgentAdmission(t *testing.T) {
	server := newAppTestServer()

	if recorder := doAppRequest(t, server, http.MethodGet, "/api/watch", "", true); recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", recorder.Code)
	}
	if recorder := doAppRequest(t, server, http.MethodPost, "/api/watch", `{"reference":"O1"}`, false); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", recorder.Code)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/watch", strings.NewReader(`{"reference":"O1"}`))
	request.Header.Set("Authorization", "Bearer "+appTestToken)
	request.Header.Set(ContractHeader, "0")
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("contract mismatch status = %d, want 409", recorder.Code)
	}
	result := decodeAppResult(t, recorder)
	if result.Error == nil || result.Error.Code != protocol.CodeContractMismatch {
		t.Fatalf("error = %+v, want contract_mismatch", result.Error)
	}
}
