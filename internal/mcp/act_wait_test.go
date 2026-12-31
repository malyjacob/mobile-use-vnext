package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestActWaitForwardingAndProjection(t *testing.T) {
	for _, tc := range []struct {
		name, options, wait, line string
		captureFailed             bool
	}{
		{"matched at timeout", `{"target":{"text":"Search","role":"input","action":"text"},"state":{"focused":false,"value":""},"until":"unique","stable":true,"timeout_s":2}`,
			`{"trigger":"timeout","observation_id":"O2","condition":"met","matches":["n3"],"total":1,"target_total":1,"elapsed_ms":2134}`,
			"trigger=timeout observation=O2 condition=met matches=[n3] total=1 target_total=1 elapsed_ms=2134", false},
		{"first hit", `{"target":{"role":"input"}}`,
			`{"trigger":"exists","observation_id":"O2","condition":"met","matches":["n3"],"total":1,"elapsed_ms":203}`,
			"trigger=exists observation=O2 condition=met matches=[n3] total=1 elapsed_ms=203", false},
		{"stable only", `{"stable":true}`, `{"trigger":"stable","elapsed_ms":650}`, "trigger=stable elapsed_ms=650", false},
		{"empty timed", `{}`, `{"trigger":"elapsed","elapsed_ms":5020}`, "trigger=elapsed elapsed_ms=5020", false},
		{"no tree", `{"target":{"text":"Ready"},"full":true}`, `{"trigger":"exists","elapsed_ms":400}`, "trigger=exists elapsed_ms=400", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler("act", func(w http.ResponseWriter, r *http.Request, body string) {
				status := http.StatusOK
				post := fmt.Sprintf(`"observation":{"id":"O2","status":"complete","revision":2,"tree":%s,"image":%s}`, testDeltaTreeJSON, actWatchImageJSON)
				if tc.captureFailed {
					status = http.StatusServiceUnavailable
					post = `"observation":{"status":"failed","missing":["tree","image"],"error":{"code":"hierarchy_unavailable","message":"No tree"}}` +
						`,"recovery":{"action":"check","call":{"tool":"snap","arguments":{"reference":` + fmt.Sprintf("%q", testOperationHeader(r)) + `}},"message":"Inspect the screen visually. Input requires a ready observation."}`
				}
				writeTestJSON(w, status, fmt.Sprintf(`{"operation_id":%q,"outcome":"executed","wait":%s,%s}`, testOperationHeader(r), tc.wait, post))
			})
			a := &adapter{client: newTestDeviceClient(t, fake)}
			body := []byte(`{"reference":"O1","kind":"tap","target":{"ref":"n6"},"image":true,"wait_for":` + tc.options + `}`)
			e := a.run(context.Background(), testDefinitionByName(t, "act"), body)
			requests := fake.requestsFor("act")
			if len(requests) != 1 || fake.requestCount("wait_for") != 0 {
				t.Fatal("expected exactly one act and no standalone wait")
			}
			sent, err := protocol.DecodeAct([]byte(requests[0].Body))
			want, _ := protocol.DecodeAct(body)
			if err != nil || !reflect.DeepEqual(sent, want) {
				t.Fatalf("act forwarding changed the request: %s", requests[0].Body)
			}
			for _, mode := range []ResultMode{ResultModeText, ResultModeStructured, ResultModeBoth} {
				out := projectExecution(e, "act", mode)
				if out.IsError {
					t.Fatalf("%s: executed act became an error: %+v", mode, e.result)
				}
				images := testImageContents(out)
				if tc.captureFailed && len(images) != 0 || !tc.captureFailed && (len(images) != 1 || string(images[0].Data) != "ABC") {
					t.Fatalf("%s: wrong image delivery", mode)
				}
				if mode != ResultModeStructured {
					text := testTextContent(t, out)
					requireTestContains(t, text, "\nwait "+tc.line+"\n")
					if tc.captureFailed {
						requireTestContains(t, text, `recovery check snap(`)
					}
				}
				if mode != ResultModeText {
					result := testStructuredObject(t, out)
					wait, err := json.Marshal(result["wait"])
					if err != nil || !sameResultJSON(wait, []byte(tc.wait)) || result["outcome"] != "executed" || result["image"] != nil {
						t.Fatalf("%s: wrong structured result: %+v", mode, result)
					}
					obs := result["observation"].(map[string]any)
					if (obs["image"] == nil) != tc.captureFailed || (result["recovery"] != nil) != tc.captureFailed {
						t.Fatalf("%s: wrong image location or recovery", mode)
					}
				}
			}
		})
	}
}

func TestActWaitCancellation(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("end", func(w http.ResponseWriter, r *http.Request, body string) {
		writeTestJSON(w, http.StatusOK, `{"operation_id":"P7","request_closed":true}`)
	})
	a := &adapter{client: newTestDeviceClient(t, fake)}
	call, err := prepareCall(a.client, testDefinitionByName(t, "act"), []byte(`{"reference":"O1","kind":"key","key":"BACK","wait_for":{},"image":true}`))
	if err != nil {
		t.Fatal(err)
	}
	original := &protocol.Result{
		OperationID: "P7", Outcome: "executed",
		Observation: &protocol.Observation{ID: "O2", Status: "complete", Image: &protocol.ImageMeta{}},
		Wait:        &protocol.WaitResult{Trigger: "elapsed", ElapsedMS: 5000},
	}
	known := callOutcome{response: &client.Response{Result: original, Image: &client.Image{Data: []byte("ABC"), MediaType: "image/jpeg"}}}
	e := a.cancelled(call, "P7", nil, known, true)
	if fake.requestCount("end") != 1 || e.result.Outcome != "executed" || e.result.OperationID != "P7" ||
		e.result.Observation != nil || e.image != nil || e.result.Wait != nil || original.Wait == nil || original.Observation == nil {
		t.Fatalf("unexpected cancelled result: %+v", e.result)
	}
	out := projectExecution(e, "act", ResultModeBoth)
	if !out.IsError || len(testImageContents(out)) != 0 || testStructuredObject(t, out)["wait"] != nil {
		t.Fatal("cancellation delivered action material or lost isError")
	}
	requireTestNotContains(t, testTextContent(t, out), "\nwait ")
}
