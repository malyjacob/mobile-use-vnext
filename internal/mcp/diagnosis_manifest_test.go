package mcp

import (
	"fmt"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
)

func manifestWindow() *p.DiagnosisWindow {
	return &p.DiagnosisWindow{Stats: p.DiagnosisStats{Coverage: "retained_records"}, Tools: map[string]uint64{}}
}
func diagnosisFixtures() []rmfFixture {
	const at = "2026-12-30T01:23:45+08:00"
	z := new(uint64)
	one := new(uint64(1))
	two := new(uint64(2))
	m := p.DiagnosisMetric{Max: two, P50LowerMS: one, P50UpperMS: two, P95LowerMS: one, P95UpperMS: two, MetricLimited: true, OverflowCount: 2}
	w := &p.DiagnosisWindow{Stats: p.DiagnosisStats{Coverage: "partial_session"}, Operations: p.DiagnosisOperations{Total: 2, Retained: 1, Finished: 2}, Tools: map[string]uint64{"act": 1, "app": 1}, Actions: map[string]uint64{"text": 1}, AppActions: map[string]uint64{"find": 1}, Retention: &p.DiagnosisRetention{ObservationsRetained: 1}, WarningCounts: map[string]uint64{"action_assumed": 1}, Wait: &p.DiagnosisWaitCounts{Total: 1}, WaitBreakdown: &p.DiagnosisBreakdown{Attached: 1, Stable: 1}, WaitMS: &p.DiagnosisWaitMS{}, Quality: &p.DiagnosisQualityCounts{Stable: 1}, QualityStop: map[string]uint64{"stable": 1}, Tree: &p.DiagnosisTreeCounts{}, Visual: &p.DiagnosisVisualCounts{}, Nodes: &p.DiagnosisNodes{}, Identity: &p.DiagnosisIdentityCounts{}, Scroll: &p.DiagnosisScrollCounts{}, Text: &p.DiagnosisTextCounts{}, AutoRecovery: &p.DiagnosisRecoveryCounts{}, Watch: &p.DiagnosisWatchCounts{}, Queue: &p.DiagnosisQueue{}, Cache: &p.DiagnosisCache{}, PerformanceMS: &m,
		Performance: []p.DiagnosisMetric{{Tool: "all", Count: 2, Avg: one, P50: one, P95: two, Max: two}},
		Slowest:     []p.DiagnosisSlow{{OperationID: "P2", Tool: "act", Action: "text", OperationMS: 2, QueueWaitMS: z, WaitMS: one, SettleMS: z}},
		Events:      []p.DiagnosisRepresentative{{OperationID: "P2", Tool: "act", Action: "text", Kind: "wait", Code: "timeout", Condition: "unmet", ElapsedMS: one, Count: 2, At: at}, {OperationID: "P1", Tool: "act", Action: "text", Kind: "warning", Code: "text_enter_newline", Reason: "newline_inserted", ElapsedMS: z, At: at}}}
	d := &p.DiagnosisView{Summary: "最近结束的会话", Coverage: "last_session", Session: &p.DiagnosisSession{Origin: "P1", Mode: "virtual", State: "ended", Reason: "client_end", ElapsedMS: two, Started: at, Ended: at}, Cleanup: &p.DiagnosisCleanup{State: "complete", Exec: "confirmed", Tasks: "confirmed", Display: "confirmed", Recents: "confirmed"}, Window: w, Issues: []p.DiagnosisIssue{}, ArithmeticLimited: true, EventsLimited: true,
		Stages:   []p.DiagnosisMetric{{Name: "capture", Count: 2, Calls: 5, Avg: one, Max: two, P50: one, P95: two}},
		Timeline: []p.DiagnosisEvent{{Seq: 2, At: at, OperationID: "P2", Tool: "act", Action: "text", Phase: "finished", Outcome: "uncertain", Error: "device_busy", WaitTrigger: "timeout", Condition: "unmet", WarningCodes: []string{"action_completion_unknown"}, ObservationStatus: "partial", Retained: new(false)}}}
	r := &p.DiagnosisRecord{OperationInfo: &p.DiagnosisOperation{Tool: "act", Action: "text", State: "finished", Phase: "dispatch", Origin: "P1", StagesPartial: true}, References: &p.DiagnosisReferences{Input: "P1", InputRetained: new(false), Output: "O2"}, Input: &p.DiagnosisInput{Claimed: true}, Lifecycle: &p.DiagnosisLifecycle{CreatedAt: at, FinishedAt: at}, TextInput: &p.DiagnosisText{Write: "executed", Submit: "executed", Method: "enter_key"}, AutoRecovery: &p.AutoRecoveryView{Strategy: "transient_retry", OriginalRef: "n1", RecoveredRef: "n1", Attempts: 1}, WaitPlan: &p.DiagnosisPlan{Until: "absent", TimeoutMS: 1000}, Wait: &p.DiagnosisWait{Until: "absent", Trigger: "timeout", Condition: "unmet", Total: new(1), ElapsedMS: 8026, ObservationID: "O2", Matches: []string{"n1"}},
		Warnings: []p.WarningView{{Code: "action_assumed", Refs: []string{"n1"}}, {Code: "text_readback_mismatch", Stage: "verify", Reason: "length_changed", ExpectedLen: new(2), ActualLen: new(1)}}, Error: &p.DiagnosisError{Phase: "dispatch", Code: "device_busy", Reason: "queue_timeout"}, Observation: &p.DiagnosisObservation{ID: "O2", Status: "partial", Retained: new(false), ImageMissing: new(true), ImageError: p.CodeImageCapture}, Quality: &p.Quality{State: "stable", Samples: 2, StopReason: "stable"}, Tree: &p.DiagnosisTree{Format: "delta", Base: "O1", Previous: "O1", Nodes: one, TreeChange: "unchanged"}, Comparison: &p.DiagnosisComparison{PreviousNodes: 2, NodeDelta: -1}, Identity: &p.DiagnosisIdentity{Retained: 1, Retired: 1}, Visual: &p.DiagnosisVisual{Change: "minor"}}
	op := &p.DiagnosisView{Summary: "等待超时", Coverage: "original_record", Operation: "P2", Outcome: "uncertain", Record: r, Issues: []p.DiagnosisIssue{}, Stages: []p.DiagnosisMetric{{Name: "wait", Calls: 1, Elapsed: one}}, Timeline: []p.DiagnosisEvent{{At: at, Phase: "operation", Code: "finished", OperationID: "P2"}}}
	obs := &p.DiagnosisView{Summary: "观察已退休", Coverage: "original_record", Issues: []p.DiagnosisIssue{}, Record: &p.DiagnosisRecord{Observation: &p.DiagnosisObservation{ID: "O2", Status: "complete", Origin: "P1", Revision: one}, Source: &p.DiagnosisSource{OperationID: "P2", Tool: "act", Action: "tap", Retained: new(false)}, Capture: &p.DiagnosisCapture{AgeMS: 1, CapturedAt: at}, Screen: &p.DiagnosisScreen{Width: 100, Height: 200}, Lifecycle: &p.DiagnosisLifecycle{State: "retired", ClaimedBy: "P3", ClaimedByRetained: new(false), RetiredAt: at, ActionableUntil: at}}}
	var out []rmfFixture
	add := func(name string, v *p.DiagnosisView) {
		out = append(out, rmfFixture{name: name, result: p.Result{Diagnosis: v}})
	}
	add("session_detail", d)
	add("operation_detail", op)
	add("observation_detail", obs)
	more := *d
	full := *w
	more.Window = &full
	more.ArithmeticLimited = false
	full.Stats.Coverage = "full_session"
	full.Retention = &p.DiagnosisRetention{OperationsEvicted: one}
	full.PerformanceMS = &p.DiagnosisMetric{Max: two, P50: one, P95: two}
	perf := m
	perf.Tool = "all"
	perf.Count = 2
	perf.Avg = one
	full.Performance = []p.DiagnosisMetric{perf}
	stage := perf
	stage.Tool = ""
	stage.Name = "capture"
	stage.Calls = 3
	more.Stages = []p.DiagnosisMetric{stage}
	sheet := &p.WatchResult{FPS: 2, RequestedFrames: 6, CapturedFrames: 5, DroppedFrames: 1, Cols: 3, Rows: 2, ElapsedMS: 2720, FrameOffsetsMS: []int64{0, 500, 1000, 1500, 2000}}
	record := func(name, tool, action string, record p.DiagnosisRecord) {
		record.OperationInfo = &p.DiagnosisOperation{Tool: tool, Action: action, State: "finished"}
		add(name, &p.DiagnosisView{Operation: "P2", Summary: name, Issues: []p.DiagnosisIssue{}, Coverage: "original_record", Record: &record})
	}
	record("watch_record", "watch", "", p.DiagnosisRecord{Watch: sheet})
	record("scroll_record", "act", "scroll", p.DiagnosisRecord{Scroll: &p.DiagnosisScroll{Direction: "down", Amount: "page", Effect: "observed"}, ActWatch: &p.DiagnosisBurst{Status: "complete", CaptureStartAfterActionMS: new(int64(10)), CaptureToObservationMS: new(int64(3000)), Summary: sheet}})
	record("burst_failure", "act", "tap", p.DiagnosisRecord{ActWatch: &p.DiagnosisBurst{Status: "failed", Error: p.CodeImageCapture}, Observation: &p.DiagnosisObservation{Status: "failed", Error: p.CodeHierarchyFailed}})
	record("refusal", "app", "close", p.DiagnosisRecord{Error: &p.DiagnosisError{Phase: "admission", Code: "close_refused_borrowed", RetryParameter: "allow_borrowed"}})
	record("blocked", "act", "tap", p.DiagnosisRecord{Error: &p.DiagnosisError{Phase: "admission", Code: "no_safe_point", Scope: "point"}})
	record("write", "act", "text", p.DiagnosisRecord{Error: &p.DiagnosisError{Phase: "dispatch", Code: "text_result_uncertain", Stage: "write"}})
	var matches []string
	for n := range p.QueryRefLimit {
		matches = append(matches, fmt.Sprintf("n%d", n+1))
	}
	record("wait_record", "wait_for", "", p.DiagnosisRecord{Wait: &p.DiagnosisWait{Trigger: "timeout", Condition: "unmet", ObservationID: "O2", Matches: matches, Total: new(len(matches) + 1), TargetTotal: new(len(matches) + 2), Unknown: []string{"n9999"}, UnknownTotal: new(1), Truncated: true}})
	add("full_session", &more)
	return out
}
func TestDiagnosisTextModes(t *testing.T) {
	for _, f := range diagnosisFixtures() {
		t.Run(f.name, func(t *testing.T) {
			b, err := p.JSON(&f.result)
			if err != nil {
				t.Fatal(err)
			}
			assertResultTextParity(t, b, false)
		})
	}
}
