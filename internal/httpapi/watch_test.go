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
	if result.Error.Message != "请求体超过大小上限" {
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

// watchReachedEngine reports whether a well-formed watch request survived
// admission and reached the (nil) engine. The nil engine panics on the first
// state access, so a panic is the proof of arrival.
func watchReachedEngine(t *testing.T, server *Server, body string) (reached bool) {
	t.Helper()
	defer func() {
		if recover() != nil {
			reached = true
		}
	}()
	recorder := doWatchRequest(t, server, body)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want the nil-engine call to be reached", recorder.Code)
	}
	return false
}

// TestWatchRouteReservesThreeMiB pins the exact reservation size through the
// shared limiter: 1 MiB held still admits the watch call, while one byte more
// makes the same call overflow the 4 MiB ceiling and fail before the engine.
func TestWatchRouteReservesThreeMiB(t *testing.T) {
	t.Run("exact budget is admitted", func(t *testing.T) {
		server := newAppTestServer()
		hold, ok := server.delivery.acquire(1 << 20)
		if !ok {
			t.Fatal("hold reservation refused")
		}
		defer hold()

		if !watchReachedEngine(t, server, `{"reference":"O1"}`) {
			t.Fatal("watch request with 1 MiB held did not reach the engine")
		}
		// The handler's deferred release runs while the panic unwinds.
		active, reserved := server.delivery.stats()
		if active != 1 || reserved != 1<<20 {
			t.Fatalf("delivery stats = (%d, %d), want (1, %d)", active, reserved, 1<<20)
		}
	})

	t.Run("one byte over is refused", func(t *testing.T) {
		server := newAppTestServer()
		hold, ok := server.delivery.acquire(1<<20 + 1)
		if !ok {
			t.Fatal("hold reservation refused")
		}
		defer hold()

		recorder := doWatchRequest(t, server, `{"reference":"O1"}`)
		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", recorder.Code)
		}
		result := decodeAppResult(t, recorder)
		if result.Error == nil || result.Error.Code != protocol.CodeDeliveryUnavailable {
			t.Fatalf("error = %+v, want delivery_unavailable", result.Error)
		}
		if result.Watch != nil || result.Image != nil {
			t.Fatalf("delivery rejection carried business facts: %+v", result)
		}
		active, reserved := server.delivery.stats()
		if active != 1 || reserved != 1<<20+1 {
			t.Fatalf("delivery stats = (%d, %d), want (1, %d)",
				active, reserved, 1<<20+1)
		}
	})
}

// TestWatchRouteReservesDeliverySlot proves the route takes delivery capacity
// before the engine is reached: with both active slots held, the third
// delivery is refused with the controlled 503 instead of queueing.
func TestWatchRouteReservesDeliverySlot(t *testing.T) {
	server := newAppTestServer()
	first, ok := server.delivery.acquire(deliveryReserveTree)
	if !ok {
		t.Fatal("first reservation refused")
	}
	defer first()
	second, ok := server.delivery.acquire(deliveryReserveTree)
	if !ok {
		t.Fatal("second reservation refused")
	}
	defer second()

	recorder := doWatchRequest(t, server, `{"reference":"O1"}`)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
	result := decodeAppResult(t, recorder)
	if result.Error == nil || result.Error.Code != protocol.CodeDeliveryUnavailable {
		t.Fatalf("error = %+v, want delivery_unavailable", result.Error)
	}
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
