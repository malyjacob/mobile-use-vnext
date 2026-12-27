package mcp

import "testing"

func TestResultV4DiagnosisSchedule(t *testing.T) {
	const schedule = `[{"operation_id":"P1","tool":"app.find","cache_hit":false,"queue_depth":1,"wait_ms":0,"enqueue_seq":1},{"operation_id":"P2","tool":"app.list","wait_ms":0,"acquire_seq":2}]`
	text := assertResultTextParity(t, []byte(`{"diagnosis":{"summary":"s","coverage":"own_records","issues":[],"truncated":false,"schedule":`+schedule+"}}"), false)
	requireTestContains(t, text, "diagnosis.schedule="+schedule+"\n")
	for _, reason := range []string{"queue_timeout", "queue_full"} {
		assertResultTextParity(t, []byte(`{"operation_id":"P1","error":{"code":"device_busy","message":"busy","details":{"reason":"`+reason+`"}}}`), true)
	}
	assertResultTextParity(t, []byte(`{"operation_id":"P1","operation_state":"running","phase":"queued"}`), false)
}

func TestDiagnosisHistoricalIssues(t *testing.T) {
	const items = `[{"phase":"cleanup","code":"retired_cleanup_dropped"}]`
	text := assertResultTextParity(t, []byte(`{"diagnosis":{"summary":"s","coverage":"own_records","issues":[],"historical_issues":`+items+`,"truncated":false}}`), false)
	requireTestContains(t, text, "diagnosis.issues=[]\ndiagnosis.historical_issues="+items+"\n")
}
