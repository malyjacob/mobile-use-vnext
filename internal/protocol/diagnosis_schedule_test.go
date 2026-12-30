package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestDecodeDiagnosisSchedule(t *testing.T) {
	roundTripDecode(t, &DiagnosisView{Summary: "own", Issues: []DiagnosisIssue{}, Coverage: "own_records", Window: emptyDiagnosisWindow(), Schedule: []DiagnosisSchedule{
		{OperationID: "P1", Tool: "app.find", CacheHit: new(true)},
		{OperationID: "P2", Tool: "app.find", CacheHit: new(false), QueueDepth: 1, WaitMS: 2, EnqueueSeq: 3, AcquireSeq: 4, ReleaseSeq: 5},
		{OperationID: "P3", Tool: "app.list", QueueDepth: 2, WaitMS: 45000, EnqueueSeq: 1, ExitSeq: 2, ExitReason: "queue_timeout"},
		{OperationID: "P4", Tool: "watch", ExitSeq: 6, ExitReason: "queue_full"},
	}})
	const item = `{"operation_id":"P1","tool":"app.list","wait_ms":0,"queue_depth":1,"enqueue_seq":1}`
	for _, items := range []string{"null", "[]", "[null]", "[" + item + "," + item + "]", "[" + strings.Repeat(item+",", 8) + item + "]"} {
		if json.Unmarshal([]byte(`{"summary":"s","coverage":"own_records","stats":{"coverage":"retained_records"},"operations":{"total":0,"retained":0,"finished":0,"running":0,"errors":0,"uncertain":0,"partial":0},"tools":{},"observation":{"published":0,"complete":0,"partial":0,"failed":0},"truncated":false,"issues":[],"schedule":`+items+"}"), &DiagnosisView{}) == nil {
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
	roundTripDecode(t, &DiagnosisView{Summary: "own", Coverage: "own_records", Window: emptyDiagnosisWindow(), Issues: []DiagnosisIssue{}, HistoricalIssues: []DiagnosisIssue{{Phase: "cleanup", Code: "retired_cleanup_dropped"}, {Phase: "cleanup", Code: "cleanup_unconfirmed"}}})
	const item = `{"phase":"cleanup","code":"retired_cleanup_dropped"}`
	const prefix = `{"summary":"own","issues":[],"truncated":false,"coverage":"own_records","stats":{"coverage":"retained_records"},"operations":{"total":0,"retained":0,"finished":0,"running":0,"errors":0,"uncertain":0,"partial":0},"tools":{},"observation":{"published":0,"complete":0,"partial":0,"failed":0},"historical_issues":`
	for _, bad := range []string{"null", "[]", "[null]", "true", "[" + item + "," + item + "]", "[" + item + "," + item + "," + item + "]", `[{"phase":"cleanup"}]`, `[{"phase":"cleanup","code":""}]`, `[{"phase":"session","code":"x"}]`, `[{"phase":"cleanup","code":"x","extra":0}]`, `[{"Phase":"cleanup","code":"x"}]`, `[{"phase":"cleanup","code":"x","code":"y"}]`} {
		if json.Unmarshal([]byte(prefix+bad+"}"), &DiagnosisView{}) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if json.Unmarshal([]byte(strings.Replace(prefix, "own_records", "original_record", 1)+"["+item+"]}"), &DiagnosisView{}) == nil {
		t.Fatal("accepted history on an explicit query")
	}
}

func TestDiagnosisWindowScopes(t *testing.T) {
	item := DiagnosisSchedule{OperationID: "P1", Tool: "snap", AcquireSeq: 1}
	history := []DiagnosisIssue{{Phase: "cleanup", Code: "cleanup_unconfirmed"}}
	for _, scope := range []string{"session", "last_session", "own_records", "original_record", "record_unavailable", "unknown"} {
		window := scope == "session" || scope == "last_session" || scope == "own_records"
		if (validateSchedule([]DiagnosisSchedule{item}, scope, "") == nil) != window {
			t.Errorf("schedule scope %s", scope)
		}
		if (validateHistoricalIssues(history, scope) == nil) != window {
			t.Errorf("history scope %s", scope)
		}
		if (validateSchedule([]DiagnosisSchedule{item}, scope, "P1") == nil) != (scope == "original_record") {
			t.Errorf("P schedule scope %s", scope)
		}
	}
}

func emptyDiagnosisWindow() *DiagnosisWindow {
	return &DiagnosisWindow{Stats: DiagnosisStats{Coverage: "retained_records"}, Tools: map[string]uint64{}}
}
