package httpapi

import (
	"net/http"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestActWatchDeliveryReserveBudget pins the combined act burst reservation:
// the existing 3 MiB storyboard slot plus the 256 KiB tree slot, inside the
// shared 4 MiB delivery ceiling.
func TestActWatchDeliveryReserveBudget(t *testing.T) {
	if deliveryReserveActWatch != deliveryReserveWatch+deliveryReserveTree {
		t.Fatalf("act watch reserve = %d, want %d",
			deliveryReserveActWatch, deliveryReserveWatch+deliveryReserveTree)
	}
	if deliveryReserveActWatch > deliveryMaxBytes {
		t.Fatalf("act watch reserve = %d exceeds delivery max %d",
			deliveryReserveActWatch, deliveryMaxBytes)
	}
}

// TestActWatchRouteRejectsMutualExclusionBeforeEngine proves the route shares
// the strict decoder: the watch/image combination, explicit null, unknown
// members and out-of-set values are refused before the (nil) engine is reached.
func TestActWatchRouteRejectsMutualExclusionBeforeEngine(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"watch with image", `{"reference":"O1","operation":{"type":"key","key":"BACK"},"image":true,"watch":{"fps":1}}`},
		{"null watch", `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":null}`},
		{"unknown watch member", `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":1,"interval":2}}`},
		{"unsupported fps", `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":1.5}}`},
		{"frames out of range", `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"frames":13}}`},
		{"null fps", `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":null}}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := doAppRequest(t, newAppTestServer(), http.MethodPost, "/api/act",
				testCase.body, true)
			if recorder.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", recorder.Code)
			}
			result := decodeAppResult(t, recorder)
			if result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest {
				t.Fatalf("error = %+v", result.Error)
			}
			if result.ActWatch != nil || result.Image != nil || result.Outcome != "" {
				t.Fatalf("rejection carried business facts: %+v", result)
			}
		})
	}
}

// TestActWatchRouteReachesEngine proves a legal watch plan survives admission
// and reaches the engine (the nil engine panics on first state access).
func TestActWatchRouteReachesEngine(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("valid act watch request did not reach the engine")
		}
	}()
	recorder := doAppRequest(t, newAppTestServer(), http.MethodPost, "/api/act",
		`{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":2,"frames":4}}`, true)
	t.Fatalf("request did not reach the engine: status=%d", recorder.Code)
}
