package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestQuerySchemaDrift(t *testing.T) {
	for _, tc := range []struct {
		tool, name string
		change     func(map[string]any)
	}{
		{"inspect", "old node", func(doc map[string]any) {
			doc["properties"].(map[string]any)["node"] = map[string]any{"type": "string"}
		}},
		{"inspect", "ref and target", func(doc map[string]any) { delete(doc, "not") }},
		{"inspect", "no target for state", func(doc map[string]any) { delete(doc, "then") }},
		{"inspect", "legacy resource", func(doc map[string]any) {
			target, _ := schemaProperty(doc, "target")
			target["properties"].(map[string]any)["resource"] = map[string]any{"type": "string"}
		}},
		{"wait_for", "empty state", func(doc map[string]any) { state, _ := schemaProperty(doc, "state"); delete(state, "minProperties") }},
		{"wait_for", "match without text", func(doc map[string]any) { target, _ := schemaProperty(doc, "target"); delete(target, "if") }},
		{"wait_for", "new mode", func(doc map[string]any) {
			until, _ := schemaProperty(doc, "until")
			until["enum"] = []any{"exists", "absent", "unique", "regex"}
		}},
		{"wait_for", "no target for until", func(doc map[string]any) { delete(doc, "if") }},
		{"wait_for", "standalone default", func(doc map[string]any) {
			timeout, _ := schemaProperty(doc, "timeout_s")
			timeout["default"] = 5
		}},
		{"act", "missing nested wait", func(doc map[string]any) { delete(doc["properties"].(map[string]any), "wait_for") }},
		{"act", "watch and wait allowed", func(doc map[string]any) { delete(doc, "not") }},
		{"act", "nested default", func(doc map[string]any) {
			wait, _ := schemaProperty(doc, "wait_for")
			timeout, _ := schemaProperty(wait, "timeout_s")
			timeout["default"] = 10
		}},
		{"act", "nested required timeout", func(doc map[string]any) {
			wait, _ := schemaProperty(doc, "wait_for")
			wait["required"] = []any{"timeout_s"}
		}},
		{"act", "nested image", func(doc map[string]any) {
			wait, _ := schemaProperty(doc, "wait_for")
			wait["properties"].(map[string]any)["image"] = map[string]any{"type": "boolean"}
		}},
		{"act", "nested state without target", func(doc map[string]any) {
			wait, _ := schemaProperty(doc, "wait_for")
			delete(wait, "then")
		}},
		{"act", "nested stability under two seconds", func(doc map[string]any) {
			wait, _ := schemaProperty(doc, "wait_for")
			delete(wait, "not")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := sourceCatalogTools(t)
			for _, tool := range tools {
				if tool.Name != tc.tool {
					continue
				}
				data, err := json.Marshal(tool.InputSchema)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]any
				if err := json.Unmarshal(data, &doc); err != nil {
					t.Fatal(err)
				}
				tc.change(doc)
				tool.InputSchema = doc
			}
			if checkSchemas(tools) == nil {
				t.Fatal("accepted altered selector schema")
			}
		})
	}
}

// Run the probe against the real adapter with a deterministic HTTP peer.
// The text projection may omit a successful P, so take the replay ID from
// the peer's request header instead of assuming a particular result mode.
func TestActWaitProbeDelivery(t *testing.T) {
	for _, mode := range []string{resultModeText, resultModeStructured, resultModeBoth} {
		t.Run(mode, func(t *testing.T) {
			fake := &fakeRecoveryService{token: "test-agent-token", revision: 2, sessionOrigin: "P1", image: testDisplayJPEG()}
			ids := make(chan string, 1)
			failedIDs := make(chan string, 1)
			wait := &protocol.WaitResult{Trigger: "timeout", ElapsedMS: 5097, ObservationID: "O2", Condition: "met", Matches: []string{"n2"}, Total: new(1)}
			fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				switch r.URL.Path {
				case "/api/act":
					act, err := protocol.DecodeAct(body)
					if err != nil || act.WaitFor == nil || !act.Image || act.WaitFor.TimeoutSeconds != nil || !act.WaitFor.Stable || act.WaitFor.Until != "unique" {
						t.Error("action wait plan lost")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					id := r.Header.Get("X-Mobile-Use-Operation")
					if act.WaitFor.Full {
						select {
						case failedIDs <- id:
						default:
						}
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusServiceUnavailable)
						fmt.Fprintf(w, `{"operation_id":%q,"outcome":"executed","wait":{"trigger":"timeout","elapsed_ms":5101},`+
							`"observation":{"status":"failed","missing":["tree"],"error":{"code":"hierarchy_unavailable","message":"No tree"}},`+
							`"recovery":{"action":"check","call":{"tool":"observe","arguments":{"reference":%q}},"message":"Check the current screen without repeating the action."}}`, id, id)
						return
					}
					select {
					case ids <- id:
					default:
						t.Error("repeated act")
					}
					obs := fake.observationLocked(true, &protocol.Quality{State: protocol.QualityUnstable, Samples: 7, StopReason: protocol.QualityStopTimeout})
					obs.Tree.Full.Root.Children = []*protocol.ReadNode{{Ref: "n2", Role: protocol.RoleText, Label: []string{"Ready"}, Bounds: protocol.HiddenBounds()}}
					fake.writeResult(w, &protocol.Result{OperationID: id, Outcome: outcomeExecuted, Observation: obs, Wait: wait})
				case "/api/status":
					status, err := protocol.DecodeStatus(body)
					if err != nil || status.Reference == "" {
						t.Error("missing replay reference")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					fake.writeResult(w, &protocol.Result{OperationID: status.Reference, OperationState: operationFinished, Outcome: outcomeExecuted, Wait: wait})
				default:
					t.Error("unexpected HTTP call")
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			t.Cleanup(fake.server.Close)
			session, service := newRealAdapterSession(t, fake, mode)
			p := &probe{session: session, service: service, resultMode: mode}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			args := map[string]any{
				"reference": "O1", "image": true, "kind": "key", "key": "BACK",
				"wait_for": map[string]any{"target": map[string]any{"text": "Ready"}, "until": "unique", "stable": true},
			}
			out, failure := p.call(ctx, "act", args)
			if failure != nil {
				t.Fatal(failure)
			}
			if out.result.IsError || resultOutcome(out) != outcomeExecuted || out.view.Wait == nil || out.view.Wait.Condition != "met" || len(out.images) != 1 {
				t.Fatal("expected execution, timeout with a matching page and one image")
			}
			var id string
			select {
			case id = <-ids:
			default:
				t.Fatal("missing HTTP action")
			}
			replay, failure := p.call(ctx, "status", map[string]any{"reference": id})
			if failure != nil {
				t.Fatal(failure)
			}
			if replay.view.Observation != nil || len(replay.images) > 0 || !reflect.DeepEqual(replay.view.Wait, out.view.Wait) {
				t.Fatal("status(P) changed the wait summary or replayed observation material")
			}
			out.images = nil
			if checkActWaitDelivery(out, args) == nil {
				t.Fatal("accepted missing image content")
			}
			args["reference"] = "O2"
			args["wait_for"].(map[string]any)["full"] = true
			failed, failure := p.call(ctx, "act", args)
			if failure != nil {
				t.Fatal(failure)
			}
			var failedID string
			select {
			case failedID = <-failedIDs:
			default:
				t.Fatal("missing HTTP 503 action")
			}
			if failed.result.IsError || resultOutcome(failed) != outcomeExecuted || failed.view.Wait == nil ||
				failed.view.Wait.Condition != "" || failed.view.Recovery == nil ||
				failed.view.Recovery.Action != "check" || failed.view.Recovery.Call == nil ||
				failed.view.Recovery.Call.Tool != "observe" || failed.view.Recovery.Call.Arguments.Reference != failedID {
				t.Fatal("HTTP 503 lost execution or recovery, or invented a condition without a final page")
			}
		})
	}
}

func TestActWaitProbeRejectsContradictions(t *testing.T) {
	for _, field := range []string{"image", "watch", "act_watch"} {
		if checkQueryFacts(map[string]any{"wait": map[string]any{"trigger": "elapsed", "elapsed_ms": 5001}, field: map[string]any{}}, false) == nil {
			t.Errorf("accepted wait with top-level %s", field)
		}
	}
	for _, test := range []struct {
		options map[string]any
		trigger string
		valid   bool
	}{
		{map[string]any{}, "elapsed", true},
		{map[string]any{}, "stable", false},
		{map[string]any{"stable": true}, "stable", true},
		{map[string]any{"stable": true}, "timeout", true},
		{map[string]any{"stable": true}, "elapsed", false},
		{map[string]any{"target": map[string]any{"role": "input"}}, "timeout", false},
	} {
		text := "result v4 ok\nobs O2\nwait trigger=" + test.trigger + " elapsed_ms=5010\n"
		if test.trigger == "timeout" {
			text += probeNoteLine("wait_timeout") + "\n"
		}
		text += "end result\n"
		payload := map[string]any{"outcome": outcomeExecuted, "observation": map[string]any{"id": "O2", "status": "complete"}, "wait": map[string]any{"trigger": test.trigger, "elapsed_ms": 5010}}
		out, failure := project(bothModeResult(t, text, payload), resultModeBoth)
		if failure != nil {
			t.Fatal(failure)
		}
		if failure := checkActWaitDelivery(out, map[string]any{"wait_for": test.options}); (failure == nil) != test.valid {
			t.Errorf("trigger %s for %v: %v", test.trigger, test.options, failure)
		}
	}
}

func TestQueryWaitTerminalProjection(t *testing.T) {
	text := `result v4 ok
obs O7

tree v8 delta base=O3

end tree
wait trigger=timeout observation=O7 condition=unmet matches=[n3 n4] total=2 target_total=6 unknown=[n6 n9] unknown_total=2 elapsed_ms=5432
` + probeNoteLine("wait_timeout") + `
end result
`
	payload := map[string]any{
		"observation": map[string]any{"id": "O7", "status": "complete", "tree": map[string]any{"format": "delta", "view": "compact", "base": "O3"}},
		"wait":        map[string]any{"trigger": "timeout", "observation_id": "O7", "condition": "unmet", "matches": []any{"n3", "n4"}, "total": 2, "target_total": 6, "unknown": []any{"n6", "n9"}, "unknown_total": 2, "elapsed_ms": 5432},
	}
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure != nil {
		t.Fatal(failure)
	}
	// Well-formed but inconsistent with the structured terminal frame.
	for _, change := range [][2]string{{"n3 n4", "n4 n3"}, {"n6 n9", "n6 n10"}, {"target_total=6", "target_total=4"}, {"unmet", "met"}} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := project(bothModeResult(t, altered, payload), resultModeBoth); failure == nil {
			t.Errorf("accepted mismatched %q", change[0])
		}
	}
	for _, change := range [][2]string{
		{"observation=O7", "observation=O3"}, {"n3 n4", "n3,n4"}, {"n3 n4", "n3  n4"}, {"n3 n4", "n3 n3"}, {"n6 n9", "n4 n9"},
		{"target_total=6", "target_total=3"}, {"unknown_total=2", "unknown_total=1"}, {"elapsed_ms=5432", "elapsed=5432ms"},
		{"trigger=timeout", "trigger=query"}, {"matches=[n3 n4]", "matched=query"},
	} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := decodeResultText(altered); failure == nil {
			t.Errorf("accepted malformed %q", change[1])
		}
	}
	for _, line := range []string{
		"trigger=timeout observation=O7 condition=unknown",
		"trigger=timeout observation=O7 condition=met matches=[n8] total=1",
		"trigger=absent observation=O7 condition=met matches=[] total=0 target_total=0",
		"trigger=elapsed",
	} {
		// Replay carries terminal facts without any current observation.
		body := "result v4 ok\nwait " + line + " elapsed_ms=1000\n"
		if strings.HasPrefix(line, "trigger=timeout") {
			kind := "wait_timeout"
			if strings.Contains(line, "condition=met") {
				kind = "wait_timeout_met"
			}
			body += probeNoteLine(kind) + "\n"
		}
		decoded, failure := decodeResultText(body + "end result\n")
		if failure != nil {
			t.Fatal(failure)
		}
		w := decoded.view.Wait
		if strings.Contains(line, "matches=[]") && (w.Matches == nil || len(w.Matches) != 0 || w.TargetTotal == nil || *w.TargetTotal != 0) {
			t.Fatalf("empty list or zero count lost: %+v", w)
		}
	}
}

func TestQueryInspectionV5Projection(t *testing.T) {
	text := `result v4 ok

inspect v5 scope=target observation=O7 revision=2 captured_at=22:00:00 tree_scope=reported_visible_with_context view=detailed matches=2 total=2 target_total=4 unknown=[n4 n9] unknown_total=2 truncated=true nodes=5 entries=5

match n2 hit n3 n5 context_truncated=true
context
  parent n1 view "旅行"
  before n8 text "上一个"
subtree
  n2 view [0,0,15,15] tap tap_confidence=declared
    n3 text [0,0,5,5] "城市 | match n4 hit n4"
    n4 switch - checked=null | unknown n4 hit n4
    n5 text [0,6,5,10] "城市\nend inspect"

match n6 hit n6
subtree
  n6 button [0,16,15,20] "城市" tap
end inspect
end result
`
	raw := `{"inspection":{"observation_id":"O7","origin":"P2","revision":2,"captured_at":"22:00:00","scope":"target","view":"detailed",
        "matches":2,"total":2,"target_total":4,"unknown":["n4","n9"],"unknown_total":2,"truncated":true,"blocks":[
        {"context":[{"relation":"parent","ref":"n1","role":"view","text":"旅行"},{"relation":"before","ref":"n8","role":"text","text":"上一个"}],"context_truncated":true,
         "root":{"ref":"n2","role":"view","bounds":[0,0,15,15],"actions":["tap"],"tap_confidence":"declared","children":[
         {"ref":"n3","role":"text","bounds":[0,0,5,5],"label":["城市 | match n4 hit n4"]},
         {"ref":"n4","role":"switch","bounds":null,"checked":null},
         {"ref":"n5","role":"text","bounds":[0,6,5,10],"label":["城市\nend inspect"]}]},
         "marks":[{"kind":"match","ref":"n2","hit":["n3","n5"]},{"kind":"unknown","ref":"n4","hit":["n4"]}]},
        {"root":{"ref":"n6","role":"button","bounds":[0,16,15,20],"label":["城市"],"actions":["tap"]},"marks":[{"kind":"match","ref":"n6","hit":["n6"]}]}
    ]}}`
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if _, failure := project(bothModeResult(t, text, payload), resultModeBoth); failure != nil {
		t.Fatal(failure)
	}
	for _, change := range [][2]string{
		{"n3 n5", "n3"}, {"unknown n4 hit n4", "unknown n4 hit n4 n4"}, {"旅行", "旅游"}, {"n8 text", "n7 text"},
		{"城市 | match", "城市 | unknown"}, {" context_truncated=true", ""}, {"15,20", "15,25"},
		{"tap_confidence=declared", "tap_confidence=inferred"},
	} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := project(bothModeResult(t, altered, payload), resultModeBoth); failure == nil {
			t.Errorf("accepted mismatched %q", change[0])
		}
	}
	for _, change := range [][2]string{
		{"inspect v5", "inspect v4"}, {"n2 view [", "n2 ["}, {"n3 n5", "n3 n6"}, {"unknown n4 hit n4", "unknown n4 hit n5"},
		{"n4 switch", "n7 switch"}, {"parent n1", "parent n2"}, {"before n8 text", "before n8 input"},
		{"unknown n4", "match n4"}, {"n3 n5", "n3 n3"}, {"n6 button", "n4 button"}, {"n3 text", "n3"},
		{"context_truncated=true", "context_truncated=false"}, {"  n2 view", "n2 view"}, {"nodes=5", "nodes=4"},
	} {
		altered := strings.Replace(text, change[0], change[1], 1)
		if _, failure := decodeResultText(altered); failure == nil {
			t.Errorf("accepted malformed %q", change[1])
		}
	}
}

func TestQueryWaitRefsOnFull(t *testing.T) {
	payload := compactFullTextPayload()
	wait := map[string]any{"trigger": "exists", "observation_id": "O4821_1", "condition": "met", "matches": []any{"n2"}, "total": 1, "elapsed_ms": 4}
	payload["wait"] = wait
	if failure := checkQueryFacts(payload, false); failure != nil {
		t.Fatal(failure)
	}
	for _, ref := range []string{"n1", "n99"} {
		wait["matches"] = []any{ref}
		if failure := checkQueryFacts(payload, false); failure == nil || failure.reason != "wait_refs_not_on_final_frame" {
			t.Fatal("accepted a non-target ref")
		}
	}
	// The same result is valid as a historical fact with no tree to inspect.
	delete(payload, "observation")
	if failure := checkQueryFacts(payload, false); failure != nil {
		t.Fatal(failure)
	}
}
