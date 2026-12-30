package engine

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func diagnosisForTest(t *testing.T, e *Engine, reference string) *protocol.DiagnosisView {
	t.Helper()
	result, apiErr := e.Diagnose("agent", &protocol.DiagnoseRequest{
		Reference: reference, HasRef: reference != "", Detail: true,
	})
	if apiErr != nil {
		t.Fatalf("diagnose: %v", apiErr)
	}
	return result.Diagnosis
}

func TestDiagnoseOwnCurrentSession(t *testing.T) {
	started := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	previous := &sessionState{
		Origin: "Pold", Agent: "agent", State: SessionEnded,
		StartedAt: started.Add(-time.Hour), EndedAt: started.Add(-time.Minute),
	}
	current := &sessionState{
		Origin: "Pnew", Agent: "agent", State: SessionActive, StartedAt: started,
	}
	e := &Engine{
		session: current, lastSession: previous, deviceReady: true,
		app:        appState{LastSync: started, Background: true, Notifications: true, StopReady: true, ModeReady: true},
		operations: make(map[string]*operationState),
	}
	add := func(id, agent, origin, code string, created time.Time) {
		e.operations[id] = &operationState{
			ID: id, Agent: agent, SessionOrigin: origin, Kind: "observe",
			State: OperationFinished, Phase: "admission", Outcome: OutcomeNotExecuted,
			Error: &protocol.Error{Code: code}, CreatedAt: created,
			FinishedAt: created.Add(2 * time.Minute),
		}
	}
	add("PoldFailure", "agent", previous.Origin, protocol.CodeOperationUnknown, previous.EndedAt)
	add("PoldDetached", "agent", "", protocol.CodeDeviceBusy, started.Add(-time.Second))
	add("PnewFailure", "agent", current.Origin, protocol.CodeSessionExists, started)
	add("PnewDetached", "agent", "", protocol.CodeNotificationUnavailable, started)
	add("Pforeign", "other", current.Origin, protocol.CodeDeviceUnavailable, started)
	e.operations["PoldRunning"] = &operationState{
		ID: "PoldRunning", Agent: "agent", SessionOrigin: previous.Origin,
		Kind: "act", State: OperationRunning, CreatedAt: started,
	}

	check := func(events int, codes ...string) {
		t.Helper()
		view := diagnosisForTest(t, e, "")
		if len(view.Issues) != len(codes) || len(view.Timeline) != events || view.Truncated {
			t.Fatalf("diagnosis scope: %+v, want %d events and codes %v", view, events, codes)
		}
		wantCounts := make(map[string]uint64, len(codes))
		for _, code := range codes {
			if !hasDiagnosisIssue(view, "admission", code) {
				t.Fatalf("issues = %+v, missing %q", view.Issues, code)
			}
			wantCounts[code]++
		}
		if !maps.Equal(view.ErrorCounts, wantCounts) {
			t.Fatalf("error_counts = %v, want %v", view.ErrorCounts, wantCounts)
		}
	}
	check(2, protocol.CodeSessionExists, protocol.CodeNotificationUnavailable)

	original := diagnosisForTest(t, e, "PoldFailure")
	if original.Coverage != "original_record" || original.Operation != "PoldFailure" || original.ErrorCounts != nil ||
		!hasDiagnosisIssue(original, "admission", protocol.CodeOperationUnknown) ||
		hasDiagnosisIssue(original, "session", protocol.CodeSessionEnded) {
		t.Fatalf("old reference: %+v", original)
	}

	current.State = SessionStarting
	current.StartedAt = time.Time{}
	check(1, protocol.CodeSessionExists)

	current.State = SessionEnded
	current.EndedAt = started.Add(time.Minute)
	current.StartedAt = started
	check(2, protocol.CodeSessionExists, protocol.CodeNotificationUnavailable)
}

func TestDiagnoseOwnDeduplicatesRepeatedIssues(t *testing.T) {
	e := &Engine{
		deviceReady: true,
		app:         appState{LastSync: time.Now(), Background: true, Notifications: true, StopReady: true, ModeReady: true},
		operations:  make(map[string]*operationState),
	}
	for i := range 10 {
		id := fmt.Sprintf("P%d", i)
		e.operations[id] = &operationState{
			ID: id, Agent: "agent", Kind: "observe", State: OperationFinished,
			Phase: "admission", Error: &protocol.Error{Code: protocol.CodeDeviceBusy},
			FinishedAt: time.Unix(int64(i+1), 0),
		}
	}
	view := diagnosisForTest(t, e, "")
	if len(view.Issues) != 1 || !hasDiagnosisIssue(view, "admission", protocol.CodeDeviceBusy) {
		t.Fatalf("issues = %+v, want one admission/device_busy issue", view.Issues)
	}
	if len(view.Timeline) != maxDiagnosisEntries || view.Truncated {
		t.Fatalf("timeline should keep only the latest %d events: %+v", maxDiagnosisEntries, view)
	}
	if first := view.Timeline[0].At; first != formatTimeUTC(time.Unix(3, 0)) {
		t.Fatalf("earliest retained event = %q, want third event", first)
	}
	if want := map[string]uint64{protocol.CodeDeviceBusy: 10}; !maps.Equal(view.ErrorCounts, want) {
		t.Fatalf("error_counts = %v, want %v", view.ErrorCounts, want)
	}
}

func TestDiagnoseOwnUniqueIssueOverflow(t *testing.T) {
	// An unavailable engine contributes one global issue, leaving seven slots.
	e := &Engine{droppedUnconfirmed: 1, operations: make(map[string]*operationState)}
	codes := []string{
		protocol.CodeOperationUnknown, protocol.CodeDeviceBusy, protocol.CodeDeviceBusy,
		protocol.CodeSessionExists, protocol.CodeSessionExpired, protocol.CodeTargetChanged,
		protocol.CodeInvalidRequest, protocol.CodeDeviceUnavailable,
	}
	wantCounts := make(map[string]uint64)
	wantIssues := []protocol.DiagnosisIssue{{Phase: "availability", Code: protocol.CodeDeviceUnavailable}}
	for i, code := range codes {
		id := fmt.Sprintf("P%d", i)
		phase := fmt.Sprintf("phase%d", i)
		e.operations[id] = &operationState{
			ID: id, Agent: "agent", Kind: "observe", State: OperationFinished,
			Phase: phase, Error: &protocol.Error{Code: code}, FinishedAt: time.Unix(1, 0),
		}
		wantCounts[code]++
	}
	for i := len(codes) - 1; i > 0; i-- {
		wantIssues = append(wantIssues, protocol.DiagnosisIssue{Phase: fmt.Sprintf("phase%d", i), Code: codes[i]})
	}

	check := func(t *testing.T, truncated bool) {
		t.Helper()
		view := diagnosisForTest(t, e, "")
		if len(view.HistoricalIssues) != 1 || !slices.Equal(view.Issues, wantIssues) || len(view.Timeline) != len(codes) {
			t.Fatalf("diagnosis = %+v, want issues %v and %d timeline entries", view, wantIssues, len(codes))
		}
		if view.Truncated != truncated {
			t.Fatalf("truncated = %v, want %v with %d timeline entries", view.Truncated, truncated, len(view.Timeline))
		}
		if !maps.Equal(view.ErrorCounts, wantCounts) {
			t.Fatalf("error_counts = %v, want %v", view.ErrorCounts, wantCounts)
		}
	}
	t.Run("distinct issue overflows", func(t *testing.T) { check(t, true) })

	// Eight events still fit the timeline. The oldest now repeats a newer
	// issue, so all distinct pairs fit despite the same number of operations.
	e.operations["P0"].Phase = e.operations["P7"].Phase
	e.operations["P0"].Error.Code = e.operations["P7"].Error.Code
	delete(wantCounts, codes[0])
	wantCounts[codes[7]]++
	t.Run("duplicate fits", func(t *testing.T) { check(t, false) })
}

func TestDiagnoseOwnErrorCountFallback(t *testing.T) {
	e := &Engine{operations: map[string]*operationState{
		"P1": {ID: "P1", Agent: "agent", State: OperationFinished, Outcome: OutcomeUncertain},
		"P2": {ID: "P2", Agent: "agent", State: OperationFinished, Outcome: OutcomeUncertain, Error: &protocol.Error{}},
		"P3": {ID: "P3", Agent: "agent", State: OperationFinished, Error: &protocol.Error{}},
		"P4": {ID: "P4", Agent: "agent", State: OperationRunning, Outcome: OutcomeUncertain, Error: &protocol.Error{Code: protocol.CodeDeviceBusy}},
		"P5": {ID: "P5", Agent: "agent", State: OperationFinished, Outcome: OutcomeExecuted},
	}}
	view := diagnosisForTest(t, e, "")
	if want := map[string]uint64{OutcomeUncertain: 2}; !maps.Equal(view.ErrorCounts, want) {
		t.Fatalf("error_counts = %v, want %v", view.ErrorCounts, want)
	}
}

func TestDiagnoseBudgetTrimsCountsLast(t *testing.T) {
	view := &protocol.DiagnosisView{
		Summary: "记录到近期问题", Coverage: "own_records", Window: emptyWindowForBudget(),
		ErrorCounts:      map[string]uint64{protocol.CodeDeviceBusy: 10},
		HistoricalIssues: []protocol.DiagnosisIssue{{Phase: "cleanup", Code: "retired_cleanup_dropped"}},
		Issues: []protocol.DiagnosisIssue{
			{Phase: "availability", Code: protocol.CodeDeviceUnavailable},
			{Phase: "admission", Code: protocol.CodeDeviceBusy},
		},
		Timeline: []protocol.DiagnosisEvent{
			{At: "2026-11-28T00:00:00Z", Tool: "observe", OperationID: "P1", Retained: new(true), Error: protocol.CodeDeviceBusy},
			{At: "2026-11-28T00:00:01Z", Tool: "observe", OperationID: "P1", Retained: new(true), Error: protocol.CodeDeviceBusy},
		},
	}
	full, err := protocol.JSON(view)
	if err != nil {
		t.Fatal(err)
	}
	trimDiagnosisBudget(view, len(full))
	if view.Truncated {
		t.Fatal("exact fit reported a cut")
	}
	want := *view
	want.Truncated = true
	steps := []struct {
		name string
		drop func()
	}{
		{"first event", func() { want.Timeline = want.Timeline[1:] }},
		{"second event", func() { want.Timeline = nil }},
		{"historical issue", func() { want.HistoricalIssues = nil }},
		{"last issue", func() { want.Issues = want.Issues[:1] }},

		{"counts", func() { want.ErrorCounts = nil }},
	}
	for _, step := range steps {
		step.drop()
		encoded, err := protocol.JSON(&want)
		if err != nil {
			t.Fatalf("encode expected diagnosis: %v", err)
		}
		view.Truncated = false
		trimDiagnosisBudget(view, len(encoded))
		got, err := protocol.JSON(view)
		if err != nil {
			t.Fatalf("encode trimmed diagnosis: %v", err)
		}
		if string(got) != string(encoded) {
			t.Fatalf("after dropping %s\ngot  %s\nwant %s", step.name, got, encoded)
		}
	}
}

func TestDiagnoseHistoryScope(t *testing.T) {
	h := newHarness(t)
	e := h.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	e.droppedUnconfirmed = 2
	e.session = &sessionState{Origin: "P1", Agent: "agent", State: SessionActive, StartedAt: now}
	e.operations["Pother"] = &operationState{Agent: "other", State: OperationFinished, Error: &protocol.Error{Code: "foreign"}}
	check := func(summary string, issues, history int) {
		t.Helper()
		q := diagnosisQuery{d: &protocol.DiagnosisView{}, now: now}
		q.windowLocked(e, "agent")
		q.projectWindow()
		d := q.d
		if d.Summary != summary || len(d.Issues) != issues || len(d.HistoricalIssues) != history || d.HistoricalIssues[0].Code != "retired_cleanup_dropped" || d.Truncated || len(d.ErrorCounts) != 0 {
			t.Fatalf("unexpected diagnosis %+v", d)
		}
	}
	check("当前会话（统计不完整）中没有操作", 0, 1)
	e.operations["P2"] = &operationState{ID: "P2", Agent: "agent", State: OperationRunning, Kind: "observe", CreatedAt: now}
	check("当前会话（统计不完整）有操作仍在进行", 0, 1)
	e.cleanup = &cleanupState{State: protocol.CleanupUnconfirmed}
	check("当前会话（统计不完整）存在可用性或收尾问题", 1, 1)
	e.session.State = SessionEnded
	check("最近结束的会话（统计不完整）有操作仍在进行", 0, 2)
	delete(e.operations, "P2")
	check("最近结束的会话（统计不完整）中没有操作", 0, 2)
	e.cleanup.State = protocol.CleanupPending
	check("最近结束的会话（统计不完整）中没有操作", 0, 1)
	e.cleanup.Error = &protocol.Error{Code: "execution_unconfirmed"}
	check("最近结束的会话（统计不完整）中没有操作", 0, 2)
	e.deviceReady = false
	check("最近结束的会话（统计不完整）存在可用性或收尾问题", 1, 2)
}
