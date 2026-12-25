package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestQueryStrictNestedAdmission(t *testing.T) {
	long := strings.Repeat("🧪", MaxQueryRunes+1)
	shared := []string{
		`"query":"x"`, `"node":"n2"`, `"absent_query":"x"`, `"query_mode":"regex"`,
		`"target":{}`, `"target":null`, `"target":[]`, `"target":"x"`, `"Target":{"text":"x"}`,
		`"target":{"text":"x"},"target":{"text":"y"}`, `"target":{"text":"x","Text":"y"}`,
		`"target":{"text":"x","te\u0078t":"y"}`, `"target":{"role":"button","text":null}`,
		`"target":{"role":"button","text":""}`, `"target":{"role":"button","text":"　\t"}`,
		`"target":{"text":"` + long + `"}`, `"target":{"text":42}`, `"target":{"role":"root"}`,
		`"target":{"role":"Switch"}`, `"target":{"action":"click"}`, `"target":{"action":["tap"]}`,
		`"target":{"text":"x","action":""}`, `"target":{"text":"x","role":null}`,
		`"target":{"text":"x","resource":"a"}`, `"target":{"label":"x"}`, `"target":{"ref":"n3"}`,
		`"target":{"role":"view","within":"n1"}`, `"target":{"match":"exact"}`,
		`"target":{"role":"switch","match":"contains"}`, `"target":{"text":"x","match":"literal"}`,
		`"target":{"text":"x","match":"EXACT"}`, `"target":{"text":"x","match":"glob"}`,
		`"target":{"text":"x","match":""}`, `"target":{"text":"x","match":null}`,
		`"target":{"text":"x","match":1}`, `"target":{"text":"x","Match":"exact"}`,
		`"target":{"text":"x*","match":"regex"}`, `"target":{"text":"(","match":"regex"}`,
		`"state":{"checked":true}`, `"target":{"text":"x"},"state":null`,
		`"target":{"text":"x"},"state":{}`, `"target":{"text":"x"},"state":[]`,
		`"target":{"text":"x"},"state":{"checked":null}`, `"target":{"text":"x"},"state":{"Checked":true}`,
		`"target":{"text":"x"},"state":{"value":null}`, `"target":{"text":"x"},"state":{"checked":0}`,
		`"target":{"text":"x"},"state":{"checked":false,"checked":true}`,
		`"target":{"role":"input"},"state":{"value":"` + long + `"}`,
		`"target":{"text":"x"},"state":{"enabled":true,"protected":false}`,
		`"target":{"text":"x"}} {`,
	}
	check := func(body string, err *APIError) {
		t.Helper()
		if err == nil || err.Code != CodeInvalidRequest || err.HTTPStatus != 422 {
			t.Errorf("wrong admission for %s: %v", body, err)
		}
	}
	for _, tail := range shared {
		_, err := DecodeInspect([]byte(`{"reference":"O1",` + tail + `}`))
		check("inspect "+tail, err)
		_, err = DecodeWaitFor([]byte(`{"reference":"P1","timeout_s":1,` + tail + `}`))
		check("wait_for "+tail, err)
		_, err = DecodeAct([]byte(actWaitPrefix + `"wait_for":{` + tail + `}}`))
		check("act.wait_for "+tail, err)
	}
	for _, tail := range []string{
		`"ref":"n3"`, `"until":"exists"`, `"target":{"role":"input"},"until":null`,
		`"target":{"text":"x"},"until":""`, `"target":{"text":"x"},"until":"regex"`,
		`"target":{"text":"x"},"until":"stable"`, `"target":{"text":"x"},"until":"elapsed"`,
		`"timeout":2`, `"stable":true`, `"image":null`, `"full":null`,
	} {
		_, err := DecodeWaitFor([]byte(`{"reference":"P1","timeout_s":1,` + tail + `}`))
		check(tail, err)
		_, err = DecodeAct([]byte(actWaitPrefix + `"wait_for":{"timeout_s":1,` + tail + `}}`))
		check("act.wait_for "+tail, err)
	}
	for _, body := range []string{
		`{"reference":"P1"}`, `{"reference":"O1","ref":"n0"}`, `{"reference":"O1","ref":"n01"}`,
		`{"reference":"O1","ref":"n1a"}`, `{"reference":"O1","ref":"N3"}`,
		`{"reference":"O1","ref":"n` + strings.Repeat("1", MaxReferenceLen) + `"}`,
		`{"reference":"O1","ref":"n2","state":{"checked":false}}`,
		`{"reference":"O1","ref":"n2","target":{"action":"tap"}}`,
	} {
		_, err := DecodeInspect([]byte(body))
		check(body, err)
	}
}

func TestQuerySharedWireAndGoRequests(t *testing.T) {
	long := strings.Repeat("🧪", MaxQueryRunes)
	for _, target := range []*QueryTarget{
		{Text: long}, {Role: RoleGroup}, {Action: ActionSwipe},
		{Text: "a", Match: QueryMatchContains}, {Text: " a ", Match: QueryMatchExact},
		{Text: `\D+|城市`, Role: RoleInput, Action: ActionText, Match: QueryMatchRegex},
	} {
		state := &QueryState{Checked: new(false), Selected: new(true), Enabled: new(false), Focused: new(false), Value: new("")}
		if target.Text == long {
			state.Value = &long
		}
		inspect := &InspectRequest{Reference: "O1", Target: target, State: state}
		data, err := inspect.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if got, apiErr := DecodeInspect(data); apiErr != nil || !reflect.DeepEqual(got, inspect) {
			t.Fatalf("inspect lost a query field: %s (%v)", data, apiErr)
		}
		for _, until := range []string{"", WaitTriggerExists, WaitTriggerAbsent, WaitTriggerUnique} {
			wait := &WaitForRequest{Reference: "P1", Target: target, State: state, Until: until, TimeoutSeconds: 2, Stable: true}
			data, err = wait.Encode()
			if err != nil {
				t.Fatal(err)
			}
			if got, apiErr := DecodeWaitFor(data); apiErr != nil || !reflect.DeepEqual(got, wait) {
				t.Fatalf("wait lost a query field: %s (%v)", data, apiErr)
			}
		}
	}
	for _, target := range []*QueryTarget{
		{}, {Text: " "}, {Text: long + "!"}, {Text: "\xff"}, {Text: "x*", Match: QueryMatchRegex},
		{Role: RoleRoot}, {Action: "key"}, {Role: RoleInput, Match: QueryMatchExact},
	} {
		if _, err := (&InspectRequest{Reference: "O1", Target: target}).Encode(); err == nil {
			t.Errorf("inspect encoded bad query %+v", target)
		}
		if _, err := (&WaitForRequest{Reference: "O1", Target: target, TimeoutSeconds: 5}).Encode(); err == nil {
			t.Errorf("wait encoded bad query %+v", target)
		}
	}
	ref := "n" + strings.Repeat("1", MaxReferenceLen-1)
	if _, err := (&InspectRequest{Reference: "O1", Ref: ref}).Encode(); err != nil {
		t.Fatal(err)
	}
	if _, err := (&InspectRequest{Reference: "P1"}).Encode(); err == nil {
		t.Fatal("inspect admitted P reference")
	}
	if _, err := (&WaitForRequest{Reference: "O1", Until: WaitTriggerAbsent, TimeoutSeconds: 5}).Encode(); err == nil {
		t.Fatal("until without target")
	}
}

func TestWaitResultTerminalFacts(t *testing.T) {
	for _, wait := range []*WaitResult{
		{Trigger: WaitTriggerElapsed, ElapsedMS: 3001},
		{Trigger: WaitTriggerUnique, ElapsedMS: 2}, // terminal capture failed
		{Trigger: WaitTriggerTimeout, ObservationID: "O2", Condition: WaitConditionUnknown},
		{Trigger: WaitTriggerTimeout, ObservationID: "O2", Condition: WaitConditionUnknown, Matches: []string{}, Total: intptr(0), TargetTotal: intptr(1), Unknown: []string{"n7"}, UnknownTotal: intptr(1)},
		{Trigger: WaitTriggerAbsent, ObservationID: "O2", Condition: WaitConditionMet, Matches: []string{}, Total: intptr(0), TargetTotal: intptr(0)},
		{Trigger: WaitTriggerTimeout, ObservationID: "O2", Condition: WaitConditionUnmet, Matches: []string{"n7"}, Total: intptr(1), TargetTotal: intptr(2), Unknown: []string{"n9"}, UnknownTotal: intptr(1)},
		{Trigger: WaitTriggerTimeout, ObservationID: "O2", Condition: WaitConditionMet, Matches: []string{"n7"}, Total: intptr(1)},
	} {
		roundTripDecode(t, &Result{Wait: wait})
	}
	for _, n := range []int{20, 21} {
		w := &WaitResult{Trigger: WaitTriggerExists, ObservationID: "O1", Condition: WaitConditionMet, Total: intptr(n), TargetTotal: intptr(2 * n), UnknownTotal: intptr(n), Truncated: n > 20}
		for i := 1; i <= 20; i++ {
			w.Matches = append(w.Matches, fmt.Sprintf("n%d", i))
			w.Unknown = append(w.Unknown, fmt.Sprintf("n%d", n+i))
		}
		roundTripDecode(t, &Result{Observation: testObservation(), Wait: w})
		w.Truncated = !w.Truncated
		if w.Validate() == nil {
			t.Fatalf("wrong truncated flag accepted, n=%d", n)
		}
	}
	w := &WaitResult{Trigger: WaitTriggerExists, ObservationID: "O1", Condition: WaitConditionMet, Matches: []string{"n2"}, Total: intptr(1)}
	published := &Result{Observation: testObservation(), Wait: w}
	data, err := JSON(published)
	if err != nil {
		t.Fatal(err)
	}
	published.Observation.ID = "O2"
	if _, err := JSON(published); err == nil {
		t.Fatal("encoded mismatched wait observation")
	}
	wrong := strings.Replace(string(data), `"observation_id":"O1"`, `"observation_id":"O3"`, 1)
	if err := json.Unmarshal([]byte(wrong), new(Result)); err == nil {
		t.Fatal("decoded mismatched wait observation")
	}
}

func TestWaitResultRejectsInvalidSummaries(t *testing.T) {
	const prefix = `{"trigger":"timeout","elapsed_ms":3,`
	for _, tail := range []string{
		`"condition":"unknown"`, `"observation_id":"O1"`, `"observation_id":"P1","condition":"unknown"`,
		`"observation_id":"O1","condition":"met"`, `"matches":[],"total":0`,
		`"observation_id":"O1","condition":"unknown","total":0`,
		`"observation_id":"O1","condition":"unknown","matches":[],"total":0`,
		`"observation_id":"O1","condition":"unmet","matches":[],"total":1`,
		`"observation_id":"O1","condition":"met","matches":["n0"],"total":1`,
		`"observation_id":"O1","condition":"met","matches":["n1","n1"],"total":2`,
		`"observation_id":"O1","condition":"met","matches":["n1"],"total":1,"target_total":0`,
		`"observation_id":"O1","condition":"met","matches":["n1"],"total":1,"target_total":2,"unknown":["n1"],"unknown_total":1`,
		`"observation_id":"O1","condition":"met","matches":[],"total":0,"unknown":[]`,
		`"observation_id":"O1","condition":"met","matches":[],"total":0,"truncated":false`,
		`"observation_id":"O1","condition":"met","matches":[],"total":0,"target_total":1,"unknown_total":1`,
		`"observation_id":"O1","condition":"met","matches":[],"total":0,"unknown_total":1,"unknown":["n4"]`,
	} {
		if err := json.Unmarshal([]byte(prefix+tail+`}`), new(WaitResult)); err == nil {
			t.Errorf("invalid wait fact accepted: %s", tail)
		}
	}
}

func TestInspectionChargedBytes(t *testing.T) {
	node := testReadNode("n2", RoleButton)
	node.Label = []string{"城市\n\"漫步\""}
	for _, v := range []*InspectionView{
		{Scope: "tree", Tree: testReadFullTree(ViewDetailed)},
		{Scope: "target", View: ViewDetailed, Blocks: []InspectionBlock{}, TargetTotal: intptr(0)},
		{Scope: "ref", View: ViewDetailed, Matches: 1, Total: 1, Blocks: []InspectionBlock{{
			Root: node, Marks: []InspectionMark{{Kind: "match", Ref: "n2", Hit: []string{"n2"}}},
			Context: []InspectionContext{{Relation: "before", Role: RoleText, Ref: "n3", Text: strings.Repeat("🧪", 48), Shortened: true}}, ContextTruncated: true,
		}}},
	} {
		v.ObservationID, v.Origin, v.Revision, v.CapturedAt = "O1", "P2", 3, "2026-12-25T00:00:00Z"
		roundTripDecode(t, &Result{Inspection: v})
		data, err := JSON(v)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]jsontext.Value
		if err = json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		charged := fields["tree"]
		if v.Scope != "tree" {
			for _, k := range []string{"observation_id", "origin", "revision", "captured_at"} {
				delete(fields, k)
			}
			charged, err = JSON(fields)
			if err != nil {
				t.Fatal(err)
			}
		}
		if got, err := v.ContentSize(); err != nil || got != len(charged) {
			t.Fatalf("scope=%s size=%d want=%d error=%v", v.Scope, got, len(charged), err)
		}
	}
}

func TestWaitResultRejectsContradictoryCondition(t *testing.T) {
	for _, trigger := range []string{"absent", "unique"} {
		w := &WaitResult{Trigger: trigger, ObservationID: "O1", Condition: "met", Matches: []string{"n2"}, Total: new(1), TargetTotal: new(2)}
		if err := w.Validate(); err == nil {
			t.Errorf("%s accepted a contradictory terminal condition", trigger)
		}
	}
}

func TestInspectionRejectsMalformedBlocks(t *testing.T) {
	const valid = `{"observation_id":"O1","origin":"P1","revision":1,"captured_at":"22:00:00","scope":"target","view":"detailed",
    "matches":1,"total":1,"target_total":2,"unknown":["n3"],"unknown_total":1,"truncated":false,
    "blocks":[{"context":[{"relation":"parent","ref":"n1","role":"view"}],"context_truncated":true,
        "root":{"ref":"n2","role":"button","bounds":null,"children":[{"ref":"n3","role":"switch","bounds":null}]},
        "marks":[{"kind":"match","ref":"n2","hit":["n2"]},{"kind":"unknown","ref":"n3","hit":["n3"]}]}]}`
	if err := Decode([]byte(valid), new(InspectionView)); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{`"matches":1`, `"matches":[]`}, {`"matches":1,`, ""}, {`"total":1`, `"total":2`}, {`"truncated":false`, `"truncated":true`},
		{`"unknown":["n3"]`, `"unknown":["n2"]`}, {`"unknown_total":1`, `"unknown_total":null`}, {`"target_total":2`, `"target_total":1`},
		{`"role":"view"`, `"role":"view","shortened":false`}, {`"context_truncated":true`, `"context_truncated":false`},
		{`"relation":"parent"`, `"relation":"before"`}, {`"role":"button"`, `"role":"button","truncated":true`},
		{`"kind":"match"`, `"kind":"hit"`}, {`"hit":["n3"]`, `"hit":["n2"]`}, {`"hit":["n2"]`, `"hit":["n2","n2"]`},
		{`"hit":["n2"]`, `"hit":[]`}, {`"kind":"match","ref":"n2"`, `"kind":"match","ref":"n3"`},
	} {
		bad := strings.Replace(valid, change[0], change[1], 1)
		if err := Decode([]byte(bad), new(InspectionView)); err == nil {
			t.Errorf("accepted change %q", change)
		}
	}
}

func TestInspectionNestedUnknownPastPrefix(t *testing.T) {
	// Independent earlier unknowns can be omitted when match blocks use the
	// budget. A later unknown inside an expanded block must still be marked.
	unknown := make([]string, 20)
	for i := range unknown {
		unknown[i] = fmt.Sprintf("n%d", i+2)
	}
	root := testReadNode("n22", RoleGroup)
	root.Children = []*ReadNode{testReadNode("n23", RoleButton)}
	v := &InspectionView{
		ObservationID: "O1", Origin: "P1", Revision: 1, CapturedAt: "22:00:00",
		Scope: "target", View: ViewDetailed, Matches: 1, Total: 1,
		TargetTotal: intptr(22), Unknown: unknown, UnknownTotal: intptr(21), Truncated: true,
		Blocks: []InspectionBlock{{Root: root, Marks: []InspectionMark{
			{Kind: "match", Ref: "n22", Hit: []string{"n22"}},
			{Kind: "unknown", Ref: "n23", Hit: []string{"n23"}},
		}}},
	}
	roundTripDecode(t, v)
	root.Children = append(root.Children, testReadNode("n24", RoleText))
	v.Blocks[0].Marks = append(v.Blocks[0].Marks, InspectionMark{Kind: "unknown", Ref: "n24", Hit: []string{"n24"}})
	if err := v.Validate(); err == nil {
		t.Fatal("accepted more unlisted marks than the omitted prefix tail")
	}
}
