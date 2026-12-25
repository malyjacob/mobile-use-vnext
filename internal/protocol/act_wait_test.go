package protocol

import (
	"reflect"
	"testing"
)

const actWaitPrefix = `{"reference":"O1","operation":{"type":"key","key":"BACK"},`

func TestActWaitRoundTrip(t *testing.T) {
	operations := []string{
		`{"type":"tap","target":{"ref":"n1"}}`,
		`{"type":"long_press","target":{"ref":"n1"}}`,
		`{"type":"text","target":{"ref":"n1"},"text":"abc"}`,
		`{"type":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4}}`,
		`{"type":"scroll","container":{"ref":"n1"},"direction":"down"}`,
		`{"type":"double_tap","target":{"x":1,"y":2}}`,
		`{"type":"pinch","target":{"x":1,"y":2},"direction":"expand"}`,
		`{"type":"key","key":"BACK"}`,
	}
	for _, op := range operations {
		for _, tc := range []struct {
			tail string
			want *ActWaitOptions
		}{
			{``, nil},
			{`,"wait_for":{}`, &ActWaitOptions{}},
			{`,"wait_for":{"timeout_s":1}`, &ActWaitOptions{TimeoutSeconds: new(1)}},
			{`,"wait_for":{"timeout_s":2,"stable":true}`, &ActWaitOptions{TimeoutSeconds: new(2), Stable: true}},
			{`,"wait_for":{"target":{"role":"input"},"stable":false}`, &ActWaitOptions{Target: &QueryTarget{Role: RoleInput}}},
			{`,"wait_for":{"target":{"role":"input","text":"abc","match":"regex","action":"text"},"state":{"checked":false,"value":""},"until":"unique","timeout_s":40,"stable":true,"full":true}`,
				&ActWaitOptions{Target: &QueryTarget{Role: RoleInput, Text: "abc", Match: QueryMatchRegex, Action: ActionText},
					State: &QueryState{Checked: new(false), Value: new("")}, Until: WaitTriggerUnique, TimeoutSeconds: new(40), Stable: true, Full: true}},
		} {
			body := `{"reference":"O1","operation":` + op + `,"image":true` + tc.tail + `}`
			req, err := DecodeAct([]byte(body))
			if err != nil || !req.Image || !reflect.DeepEqual(req.WaitFor, tc.want) {
				t.Fatalf("act admission %s: %+v (%v)", body, req, err)
			}
			if tc.want != nil && tc.want.TimeoutSeconds == nil && req.WaitFor.EffectiveTimeoutSeconds() != 5 {
				t.Fatal("act.wait_for did not default to five seconds")
			}
			encoded, encodeErr := req.Encode()
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			got, err := DecodeAct(encoded)
			if err != nil || !reflect.DeepEqual(req, got) {
				t.Fatalf("act round-trip %s: %+v (%v)", encoded, got, err)
			}
		}
	}
}

func TestActWaitStrictAdmission(t *testing.T) {
	for _, tail := range []string{
		`"wait_for":null`, `"wait_for":0`, `"wait_for":false`, `"wait_for":[]`, `"Wait_for":{}`,
		`"watch":{},"wait_for":{}`, `"wait_for":{},"image":false,"watch":{"frames":2}`,
		`"wait_for":{},"wait_for":{}`, `"wait_for":{},"full":true`, `"wait_for":{}}{`,
		`"wait_for":{"reference":"O1"}`, `"wait_for":{"image":false}`, `"wait_for":{"watch":{}}`,
		`"wait_for":{"timeout_s":null}`, `"wait_for":{"timeout_s":0}`, `"wait_for":{"timeout_s":41}`,
		`"wait_for":{"timeout_s":1.5}`, `"wait_for":{"timeout_s":"2"}`, `"wait_for":{"Timeout_s":2}`,
		`"wait_for":{"timeout_s":1,"timeout_s":2}`, `"wait_for":{"stable":null}`,
		`"wait_for":{"stable":1}`, `"wait_for":{"full":"true"}`, `"wait_for":{"ref":"n1"}`,
	} {
		if _, err := DecodeAct([]byte(actWaitPrefix + tail + `}`)); err == nil || err.Code != CodeInvalidRequest || err.HTTPStatus != 422 {
			t.Errorf("act admitted %s (%v)", tail, err)
		}
	}
	if _, err := DecodeAct([]byte(`{"reference":"O1","operation":{"type":"key","key":"BACK","wait_for":{}}}`)); err == nil {
		t.Fatal("operation admitted wait_for")
	}
	if _, err := DecodeWaitFor([]byte(`{"reference":"O1","stable":true}`)); err == nil {
		t.Fatal("standalone wait defaulted timeout_s")
	}
	if _, err := DecodeWaitFor([]byte(`{"timeout_s":5}`)); err == nil {
		t.Fatal("standalone wait omitted reference")
	}
}

func TestActWaitResultPlansExclusive(t *testing.T) {
	result := &Result{Outcome: "executed", Wait: &WaitResult{Trigger: WaitTriggerElapsed, ElapsedMS: 1000}}
	roundTripDecode(t, result)
	result.ActWatch = &ActWatchResult{Status: ActWatchNotStarted}
	if _, err := JSON(result); err == nil {
		t.Fatal("encoded conflicting post-action summaries")
	}
	for _, watch := range []string{`{"status":"not_started"}`, `null`} {
		if err := Decode([]byte(`{"outcome":"executed","wait":{"trigger":"elapsed","elapsed_ms":1000},"act_watch":`+watch+`}`), new(Result)); err == nil {
			t.Fatal("accepted conflicting post-action summaries")
		}
	}
}
