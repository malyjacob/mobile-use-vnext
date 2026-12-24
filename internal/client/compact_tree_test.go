package client

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// The response fixtures are canonical wire literals. They exercise typed
// decoding and re-encoding independently of the service's delta generator.
func TestObserveCompactDeltaRoundTrip(t *testing.T) {
	const full = `{"format":"full","scope":"reported_visible_with_context","view":"compact","root":{"ref":"n1","role":"root","bounds":[0,0,400,800],"children":[`
	const card = `{"ref":"n2","role":"button","label":["精选","城市漫步"],"actions":["tap"],"children":[{"ref":"n3","role":"view","actions":["tap"]}]}`
	const number = `{"ref":"n5","role":"button","label":["28"],"actions":["tap"],"resource":"number"}`
	const base = full + card + `,{"ref":"n4","role":"group","label":["分类"],"children":[` + number + `]}]}}`
	const delta = `{"format":"delta","base":"O100_1","view":"compact"`
	const first = delta + `,"updates":[{"ref":"n2","role":"button","label":["标题"],"actions":["tap"],"selected":true}],` +
		`"children":{"n2":[],"n4":[{"rest":true,"except":["n5"]},{"ref":"n6","role":"group","label":["更多"],"children":[` +
		`{"refs":["n5","n3"]},{"ref":"n7","role":"button","label":["新项目"],"actions":["tap"],"checked":null}]}]}}`
	const afterFirst = full + `{"ref":"n2","role":"button","label":["标题"],"actions":["tap"],"selected":true},` +
		`{"ref":"n4","role":"group","label":["分类"],"children":[{"ref":"n6","role":"group","label":["更多"],"children":[` +
		number + `,{"ref":"n3","role":"view","actions":["tap"]},{"ref":"n7","role":"button","label":["新项目"],"actions":["tap"],"checked":null}]}]}]}}`
	const second = delta + `,"updates":[{"ref":"n5","role":"button","label":["搜索"],"actions":["tap"]}]}`
	const afterSecond = full + card + `,{"ref":"n4","role":"group","label":["分类"],"children":[{"ref":"n5","role":"button","label":["搜索"],"actions":["tap"]}]}]}}`
	const empty = delta + `}`
	frames := []struct{ wire, want string }{{base, base}, {first, afterFirst}, {second, afterSecond}, {empty, base}}
	captures := make(chan requestCapture, len(frames))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captures <- captureRequest(t, r)
		for i, frame := range frames {
			if r.Header.Get(operationHeader) == fmt.Sprintf("P100_%d", i+1) {
				writeResponse(w, http.StatusOK, fmt.Sprintf(`{"observation":{"status":"complete","id":"O100_%d","tree":%s}}`, i+1, frame.wire))
				return
			}
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	c := newTestClient(t, server.URL)
	var baseline *protocol.Observation
	reference := "P100_0"
	for i, frame := range frames {
		reply, err := c.Observe(t.Context(), &protocol.ObserveRequest{Reference: reference}, WithOperationID(fmt.Sprintf("P100_%d", i+1)))
		if err != nil {
			t.Fatal(err)
		}
		assertToolRequest(t, <-captures, "/api/observe")
		obs := reply.Result.Observation
		if obs == nil || obs.Tree == nil || obs.ID != fmt.Sprintf("O100_%d", i+1) {
			t.Fatalf("invalid observation at %d", i)
		}
		reference = obs.ID
		if got, err := protocol.JSON(obs.Tree); err != nil || string(got) != frame.wire {
			t.Fatalf("frame %d changed on typed round trip: %v, %s", i, err, got)
		}
		if i == 0 {
			if obs.Tree.Full == nil {
				t.Fatal("missing full baseline")
			}
			baseline = obs
			continue
		}
		d := obs.Tree.Delta
		if d == nil || d.Base != baseline.ID {
			t.Fatalf("frame %d bound to wrong baseline", i)
		}
		restored, err := observation.ReadApply(baseline.Tree.Full, d)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := protocol.JSON(restored); err != nil || string(got) != frame.want {
			t.Fatalf("frame %d reconstructed incorrectly: %v, %s", i, err, got)
		}
	}
}

func TestObserveRejectsMalformedCompactDelta(t *testing.T) {
	for _, member := range []string{
		`"set":{"n2":{"selected":true}}`, `"children":{"n2":["n3"]}`, `"updates":[]`,
		`"updates":[{"ref":"n2","role":"button","children":[]}]`,
		`"updates":[{"ref":"n2","role":"button","actions":["tap"],"tap_confidence":null}]`,
		`"children":{"n2":null}`, `"children":{"n2":[{"rest":true,"refs":["n3"]}]}`,
		`"children":{"n2":[{"ref":"n6","role":"group","children":[{"rest":true}]}]}`,
	} {
		t.Run(member, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeResponse(w, http.StatusOK, `{"observation":{"status":"complete","id":"O100_2","tree":{"format":"delta","base":"O100_1","view":"compact",`+member+`}}}`)
			}))
			defer server.Close()
			result, err := newTestClient(t, server.URL).Observe(t.Context(), &protocol.ObserveRequest{Reference: "O100_1"}, WithOperationID("P100_2"))
			clientErr := requireClientError(t, err)
			if result != nil || clientErr.Result != nil || clientErr.Code != ErrorResponse || clientErr.OperationID != "P100_2" {
				t.Fatal("malformed delta crossed the client response boundary")
			}
		})
	}
}
