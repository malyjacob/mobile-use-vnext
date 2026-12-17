package client

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestActObservationChanges(t *testing.T) {
	const tree = `,"tree":{"format":"full","scope":"reported_visible_with_context","view":"compact",` +
		`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}`
	for _, tc := range []struct {
		name, members string
		valid         bool
	}{
		{"separate evidence", `"tree_change":"unchanged","visual_change":"major","future":{"hint":null}` + tree, true},
		{"retired visual", `"visual":"loading"` + tree, false},
		{"retired hint", `"hint":null` + tree, false},
		{"invalid tree change", `"tree_change":"minor"` + tree, false},
		{"empty", `"visual_change":""` + tree, false},
		{"null", `"visual_change":null` + tree, false},
		{"without tree", `"visual_change":"unknown"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeResponse(w, http.StatusOK, `{"operation_id":"P1","outcome":"executed",`+
					`"observation":{"status":"complete","id":"O2",`+tc.members+`}}`)
			}))
			defer server.Close()
			response, err := newTestClient(t, server.URL).Act(t.Context(), &protocol.ActRequest{
				Reference: "O1", Operation: protocol.Operation{Type: "key", Key: "BACK"},
			}, WithOperationID("P1"))
			if !tc.valid {
				if clientErr := requireClientError(t, err); clientErr.Code != ErrorResponse || clientErr.OperationID != "P1" {
					t.Fatalf("unexpected client error: %+v", clientErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			obs := response.Result.Observation
			if obs == nil || obs.TreeChange != protocol.TreeChangeUnchanged || obs.VisualChange != protocol.VisualChangeMajor {
				t.Fatalf("changes lost: %+v", obs)
			}
		})
	}
}
