package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestDecodeDiagnosisSchedule(t *testing.T) {
	roundTripDecode(t, &DiagnosisView{Summary: "own", Issues: []DiagnosisIssue{}, Coverage: "own_records", Schedule: []DiagnosisSchedule{
		{OperationID: "P1", Tool: "app.find", CacheHit: new(true)},
		{OperationID: "P2", Tool: "app.find", CacheHit: new(false), QueueDepth: 1, WaitMS: 2, EnqueueSeq: 3, AcquireSeq: 4, ReleaseSeq: 5},
		{OperationID: "P3", Tool: "app.list", QueueDepth: 2, WaitMS: 45000, EnqueueSeq: 1, ExitSeq: 2, ExitReason: "queue_timeout"},
		{OperationID: "P4", Tool: "watch", ExitSeq: 6, ExitReason: "queue_full"},
	}})
	const item = `{"operation_id":"P1","tool":"app.list","wait_ms":0,"queue_depth":1,"enqueue_seq":1}`
	for _, items := range []string{"null", "[]", "[null]", "[" + item + "," + item + "]", "[" + strings.Repeat(item+",", 8) + item + "]"} {
		if json.Unmarshal([]byte(`{"summary":"s","coverage":"own_records","truncated":false,"issues":[],"schedule":`+items+"}"), &DiagnosisView{}) == nil {
			t.Errorf("accepted %s", items)
		}
	}
	for _, test := range [][2]string{
		{`"app.list"`, `"app.find"`}, {`"app.list"`, `"app"`}, {`"app.list"`, `"app.list","cache_hit":false`},
		{`"app.list"`, `"app.find","cache_hit":true`}, {`"app.list"`, `"app.find","cache_hit":null`},
		{`"wait_ms":0,`, ""}, {`"wait_ms":0`, `"wait_ms":-1`}, {`"queue_depth":1`, `"queue_depth":7`},
		{`"enqueue_seq":1`, `"enqueue_seq":0`}, {`"enqueue_seq":1`, `"enqueue_seq":1,"release_seq":2`},
		{`"enqueue_seq":1`, `"enqueue_seq":1,"exit_seq":2,"exit_reason":"untrusted"`},
		{`"enqueue_seq":1`, `"enqueue_seq":1,"acquire_seq":2,"exit_seq":3,"exit_reason":"cancelled"`},
	} {
		raw := strings.Replace(item, test[0], test[1], 1)
		if json.Unmarshal([]byte(raw), &DiagnosisSchedule{}) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestDiagnosisHistoricalIssues(t *testing.T) {
	roundTripDecode(t, &DiagnosisView{Summary: "own", Coverage: "own_records", Issues: []DiagnosisIssue{}, HistoricalIssues: []DiagnosisIssue{{Phase: "cleanup", Code: "retired_cleanup_dropped"}, {Phase: "cleanup", Code: "cleanup_unconfirmed"}}})
	const item = `{"phase":"cleanup","code":"retired_cleanup_dropped"}`
	const prefix = `{"summary":"own","issues":[],"truncated":false,"coverage":"own_records","historical_issues":`
	for _, bad := range []string{"null", "[]", "[null]", "true", "[" + item + "," + item + "]", "[" + item + "," + item + "," + item + "]", `[{"phase":"cleanup"}]`, `[{"phase":"cleanup","code":""}]`, `[{"phase":"session","code":"x"}]`, `[{"phase":"cleanup","code":"x","extra":0}]`, `[{"Phase":"cleanup","code":"x"}]`, `[{"phase":"cleanup","code":"x","code":"y"}]`} {
		if json.Unmarshal([]byte(prefix+bad+"}"), &DiagnosisView{}) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if json.Unmarshal([]byte(strings.Replace(prefix, "own_records", "original_record", 1)+"["+item+"]}"), &DiagnosisView{}) == nil {
		t.Fatal("accepted history on an explicit query")
	}
}
