package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// waitCleanupDone waits for the bounded closure record of the current session.
func waitCleanupDone(t *testing.T, h *harness) {
	t.Helper()
	h.engine.mu.Lock()
	cleanup := h.engine.cleanup
	h.engine.mu.Unlock()
	if cleanup == nil || cleanup.done == nil {
		return
	}
	select {
	case <-cleanup.done:
	case <-time.After(3 * time.Second):
		t.Fatal("bounded cleanup did not finish")
	}
}

// freshObservation acquires one new ready observation of the active session.
// Each mutating app branch consumes its observation, so a follow-up action in
// the same session needs this exact one-read renewal.
func (h *harness) freshObservation(t *testing.T, p, reference string) *protocol.Observation {
	t.Helper()
	result, apiErr := h.engine.Observe(context.Background(), "agent", p,
		&protocol.ObserveRequest{Reference: reference})
	if apiErr != nil {
		t.Fatalf("observe %s: %v", p, apiErr)
	}
	if result.Observation == nil {
		t.Fatalf("observe %s returned no observation", p)
	}
	return result.Observation
}

// TestAppEscapedOwnedTaskSkippedByEndAndClaimable is the scenario-one
// regression: a virtual owned task that the user pulled to the primary display
// is no longer managed, must not abort the closure of the remaining virtual
// windows, and must not lock a later claim.
func TestAppEscapedOwnedTaskSkippedByEndAndClaimable(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.device.mu.Lock()
	h.device.recentKnown = true
	h.device.recentIDs = map[int]bool{}
	h.device.mu.Unlock()
	h.addTask(device.Task{TaskID: 41, RootID: 41, DisplayID: 0, Package: "com.example.app"})
	h.addTask(device.Task{TaskID: 42, RootID: 42, DisplayID: 12, Package: "com.other"})
	h.ownTask(device.Task{TaskID: 41, RootID: 41, DisplayID: 12, Package: "com.example.app"}, TaskOwned, nil)

	listed, apiErr := h.engine.App(context.Background(), "agent", "Plistescape", appListRequest(first.Observation))
	if apiErr != nil {
		t.Fatalf("app list: %v", apiErr)
	}
	if len(listed.App.TaskItems) != 1 || listed.App.TaskItems[0].TaskID != 42 ||
		listed.App.TaskItems[0].Ownership != TaskOwned {
		t.Fatalf("escaped task still managed: %+v", listed.App.TaskItems)
	}
	h.engine.mu.Lock()
	registered := len(h.engine.session.Tasks)
	h.engine.mu.Unlock()
	if registered != 0 {
		t.Fatalf("escaped cache entry was not pruned: %d entries", registered)
	}

	h.device.mu.Lock()
	h.device.displayExists = false
	h.device.mu.Unlock()
	ended, err := h.engine.End("agent", "Pendescape", first.Observation.ID)
	if err != nil || ended.Outcome != OutcomeExecuted {
		t.Fatalf("end: %+v err=%v", ended, err)
	}
	waitCleanupDone(t, h)
	status, _ := h.engine.Status("agent", "")
	if status.Cleanup == nil || status.Cleanup.State != protocol.CleanupComplete ||
		status.Cleanup.Tasks != protocol.CleanupConfirmed {
		h.device.mu.Lock()
		removes := append([]int(nil), h.device.removeCalls...)
		tasks := append([]device.Task(nil), h.device.tasks...)
		h.device.mu.Unlock()
		code := ""
		if status.Cleanup.Error != nil {
			code = status.Cleanup.Error.Code
		}
		t.Fatalf("escaped task blocked closure: %+v code=%s removes=%v tasks=%+v", status.Cleanup, code, removes, tasks)
	}
	h.device.mu.Lock()
	remaining := append([]device.Task(nil), h.device.tasks...)
	h.device.displayExists = true
	h.device.mu.Unlock()
	var hasEscaped, hasVirtual bool
	for _, task := range remaining {
		if task.TaskID == 41 {
			hasEscaped = true
		}
		if task.TaskID == 42 {
			hasVirtual = true
		}
	}
	if !hasEscaped || hasVirtual {
		t.Fatalf("bounded removal touched the wrong windows: %+v", remaining)
	}

	second := h.startSession()
	claimed, apiErr := h.engine.App(context.Background(), "agent", "Pclaimescape2",
		&protocol.AppRequest{Kind: protocol.AppKindClaim, Reference: second.Observation.ID,
			Target: &protocol.AppTarget{TaskID: 41, UseTask: true}})
	if apiErr != nil {
		t.Fatalf("claim: %v", apiErr)
	}
	if claimed.Outcome != OutcomeExecuted || claimed.App == nil ||
		claimed.App.Ownership != TaskBorrowed || claimed.App.TaskID == nil || *claimed.App.TaskID != 41 {
		t.Fatalf("new session could not claim escaped task: %+v", claimed)
	}
}

// TestAppClaimIgnoresStoppedRetiredCleanup proves an unconfirmed-but-stopped
// retired snapshot is evidence only and no longer blocks a legitimate claim.
func TestAppClaimIgnoresStoppedRetiredCleanup(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.addTask(device.Task{TaskID: 41, RootID: 41, DisplayID: 0, Package: "com.example.app"})
	h.engine.mu.Lock()
	h.engine.retired = append(h.engine.retired, &retiredState{
		session: &sessionState{
			Origin: "Poldstopped", Agent: "agent", Mode: "virtual", State: SessionEnded,
			Epoch: 1, EndedAt: time.Now(), Display: device.Display{ID: 99, Generation: "old"},
			Tasks: []taskEntry{{TaskID: 41, DisplayID: 99, Ownership: TaskOwned, Proven: true}},
		},
		cleanup: &cleanupState{State: protocol.CleanupUnconfirmed, Execution: protocol.CleanupUnconfirmed,
			Tasks: protocol.CleanupUnconfirmed, Recents: protocol.CleanupUnconfirmed,
			Display: protocol.CleanupUnconfirmed, StartedAt: time.Now()},
	})
	h.engine.mu.Unlock()

	result, apiErr := h.engine.App(context.Background(), "agent", "Pclaimstopped",
		&protocol.AppRequest{Kind: protocol.AppKindClaim, Reference: first.Observation.ID,
			Target: &protocol.AppTarget{TaskID: 41, UseTask: true}})
	if apiErr != nil {
		t.Fatalf("claim: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted || result.App == nil || result.App.Ownership != TaskBorrowed {
		t.Fatalf("stopped retired cleanup blocked claim: %+v", result)
	}
}

// TestAppShellCreatedVirtualTaskIsManageable is the scenario-two regression: a
// window created outside app.open on the virtual display is softly owned and
// can be listed, closed, handed off and killed. The control App stays refused.
func TestAppShellCreatedVirtualTaskIsManageable(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.addTask(device.Task{TaskID: 88, RootID: 88, DisplayID: 12, Package: "com.example.app"})

	listed, apiErr := h.engine.App(context.Background(), "agent", "Plist88", appListRequest(first.Observation))
	if apiErr != nil {
		t.Fatalf("list: %v", apiErr)
	}
	if len(listed.App.TaskItems) != 1 || listed.App.TaskItems[0].Ownership != TaskOwned {
		t.Fatalf("shell task was not softly owned: %+v", listed.App.TaskItems)
	}

	closed, apiErr := h.engine.App(context.Background(), "agent", "Pclose88",
		&protocol.AppRequest{Kind: protocol.AppKindClose, Reference: first.Observation.ID,
			Target: &protocol.AppTarget{App: "com.example.app"}})
	if apiErr != nil {
		t.Fatalf("close: %v", apiErr)
	}
	if closed.Outcome != OutcomeExecuted || closed.App == nil || len(closed.App.Tasks) != 1 ||
		closed.App.Tasks[0].Outcome != OutcomeExecuted {
		t.Fatalf("shell task close: %+v", closed)
	}

	h.addTask(device.Task{TaskID: 89, RootID: 89, DisplayID: 12, Package: "com.example.app"})
	obs89 := h.freshObservation(t, "Pobs89", first.OperationID)
	handed, apiErr := h.engine.App(context.Background(), "agent", "Phand89",
		&protocol.AppRequest{Kind: protocol.AppKindHandoff, Reference: obs89.ID,
			Target: &protocol.AppTarget{App: "com.example.app"}})
	if apiErr != nil {
		t.Fatalf("handoff: %v", apiErr)
	}
	if handed.Outcome != OutcomeExecuted || handed.App == nil || handed.App.DisplayID == nil ||
		*handed.App.DisplayID != 0 {
		code, phase := "", ""
		if handed.Error != nil {
			code = handed.Error.Code
		}
		phase = handed.Phase
		t.Fatalf("shell task handoff: %+v code=%s phase=%s", handed, code, phase)
	}

	h.addTask(device.Task{TaskID: 90, RootID: 90, DisplayID: 12, Package: "com.kill.app"})
	obs90 := h.freshObservation(t, "Pobs90", first.OperationID)
	killed, apiErr := h.engine.App(context.Background(), "agent", "Pkill90",
		&protocol.AppRequest{Kind: protocol.AppKindKill, Reference: obs90.ID,
			Target: &protocol.AppTarget{TaskID: 90, UseTask: true}})
	if apiErr != nil {
		t.Fatalf("kill: %v", apiErr)
	}
	if killed.Outcome != OutcomeExecuted {
		t.Fatalf("shell task kill: %+v", killed)
	}
	h.device.mu.Lock()
	forceStops := append([]forceStopCall(nil), h.device.forceStopCalls...)
	h.device.mu.Unlock()
	if len(forceStops) != 1 || forceStops[0].pkg != "com.kill.app" {
		t.Fatalf("force stops=%+v", forceStops)
	}

	obsControl := h.freshObservation(t, "Pobscontrol", first.OperationID)
	control, apiErr := h.engine.App(context.Background(), "agent", "Pclosecontrol",
		&protocol.AppRequest{Kind: protocol.AppKindClose, Reference: obsControl.ID,
			Target: &protocol.AppTarget{App: h.engine.cfg.ControlPackage}})
	if apiErr != nil {
		t.Fatalf("control close: %v", apiErr)
	}
	if control.Error == nil || control.Error.Code != protocol.CodeControlUI {
		t.Fatalf("control close was not refused: %+v", control)
	}
}

// TestAppOpenB2PrimaryForegroundRefusals covers both B2 pre-claim refusals: a
// proven primary foreground and an unreadable primary foreground.
func TestAppOpenB2PrimaryForegroundRefusals(t *testing.T) {
	t.Run("primary foreground in use", func(t *testing.T) {
		h := newHarness(t)
		first := h.startSession()
		h.addTask(device.Task{TaskID: 213, RootID: 213, DisplayID: 0, Package: "com.example.app"})
		h.device.mu.Lock()
		h.device.foreground = &device.Foreground{State: device.ForegroundPresent,
			Package: "com.example.app", TaskID: intPtr(213)}
		h.device.mu.Unlock()

		result, apiErr := h.engine.App(context.Background(), "agent", "Pappfg",
			appOpenRequest(first.Observation, "com.example.app"))
		if apiErr != nil {
			t.Fatalf("app open: %v", apiErr)
		}
		if result.Error == nil || result.Error.Code != protocol.CodeOpenPrimaryForeground ||
			result.Outcome != OutcomeNotExecuted {
			t.Fatalf("primary foreground protection: %+v", result)
		}
		requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgAppOpenPrimaryForeground)
		if ids, _ := result.Error.Details["task_ids"].([]int); len(ids) != 1 || ids[0] != 213 {
			t.Fatalf("task ids=%+v", result.Error.Details)
		}
		h.engine.mu.Lock()
		ready := h.engine.observations[first.Observation.ID].Status == ObservationReady
		h.engine.mu.Unlock()
		if !ready {
			t.Fatal("B2 refusal consumed the observation")
		}
		h.device.mu.Lock()
		launches := h.device.launchCalls
		h.device.mu.Unlock()
		if launches != 0 {
			t.Fatalf("B2 refusal dispatched %d launches", launches)
		}
	})

	t.Run("primary foreground unknown", func(t *testing.T) {
		h := newHarness(t)
		first := h.startSession()
		h.addTask(device.Task{TaskID: 213, RootID: 213, DisplayID: 0, Package: "com.example.app"})
		h.device.mu.Lock()
		h.device.foreground = &device.Foreground{State: device.ForegroundUnknown, Reason: "timeout"}
		h.device.mu.Unlock()

		result, apiErr := h.engine.App(context.Background(), "agent", "Pappfgunknown",
			appOpenRequest(first.Observation, "com.example.app"))
		if apiErr != nil {
			t.Fatalf("app open: %v", apiErr)
		}
		if result.Error == nil || result.Error.Code != protocol.CodeForegroundUnknown ||
			result.Outcome != OutcomeNotExecuted {
			t.Fatalf("unknown foreground protection: %+v", result)
		}
		requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgAppOpenForegroundUnknown)
		h.engine.mu.Lock()
		ready := h.engine.observations[first.Observation.ID].Status == ObservationReady
		h.engine.mu.Unlock()
		if !ready {
			t.Fatal("B2 unknown foreground refusal consumed the observation")
		}
	})
}

// TestAppOpenReusedBorrowedTaskStaysBorrowed proves a reused virtual window
// keeps its explicit borrowed protection instead of being reported as owned.
func TestAppOpenReusedBorrowedTaskStaysBorrowed(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	task := device.Task{TaskID: 300, RootID: 300, DisplayID: 12, Package: "com.example.app"}
	h.addTask(task)
	origin := 0
	h.ownTask(task, TaskBorrowed, &origin)
	h.device.mu.Lock()
	h.device.foreground = &device.Foreground{State: device.ForegroundPresent,
		Package: "com.example.app", TaskID: intPtr(300)}
	h.device.mu.Unlock()

	result, apiErr := h.engine.App(context.Background(), "agent", "Pappreuseborrowed",
		appOpenRequest(first.Observation, "com.example.app"))
	if apiErr != nil {
		t.Fatalf("app open: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted || result.App == nil ||
		result.App.Ownership != TaskBorrowed || result.App.Reused == nil || !*result.App.Reused {
		t.Fatalf("reused borrowed task=%+v outcome=%s", result.App, result.Outcome)
	}
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if len(h.engine.session.Tasks) != 1 || h.engine.session.Tasks[0].Ownership != TaskBorrowed {
		t.Fatalf("reused borrowed ledger=%+v", h.engine.session.Tasks)
	}
}

// TestAppOpenStayedOnPrimaryReportsMoved covers B2 path 3b: a known primary
// task that the launch left in place is a proven moved fact, never a new owned
// window.
func TestAppOpenStayedOnPrimaryReportsMoved(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	base := []device.Task{
		{TaskID: 213, RootID: 213, DisplayID: 0, Package: "com.example.app"},
		{TaskID: 212, RootID: 212, DisplayID: 12, Package: "com.other"},
	}
	h.device.mu.Lock()
	h.device.tasks = append([]device.Task(nil), base...)
	h.device.foreground = &device.Foreground{State: device.ForegroundPresent,
		Package: "com.other", TaskID: intPtr(212)}
	h.device.mu.Unlock()
	h.engine.dev = h.lateTaskList(base)

	result, apiErr := h.engine.App(context.Background(), "agent", "Pappstayed",
		appOpenRequest(first.Observation, "com.example.app"))
	if apiErr != nil {
		t.Fatalf("app open: %v", apiErr)
	}
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeAppMoved || result.App == nil ||
		result.App.TaskID == nil || *result.App.TaskID != 213 ||
		result.App.Reused == nil || *result.App.Reused ||
		result.App.StatePreserved != nil || !result.App.HasStatePreserved ||
		result.App.DisplayID != nil || result.App.Ownership != "" {
		t.Fatalf("stayed primary attribution=%+v", result)
	}
	if ids, _ := result.Error.Details["task_ids"].([]int); len(ids) != 1 || ids[0] != 213 {
		t.Fatalf("task ids=%+v", result.Error.Details)
	}
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if len(h.engine.session.Tasks) != 0 {
		t.Fatalf("stayed primary task was registered: %+v", h.engine.session.Tasks)
	}
}

// TestAppOpenIgnoresPrimaryCloneUserInForeground proves a userId=999 clone on
// the primary display never blocks the user-0 virtual launch.
func TestAppOpenIgnoresPrimaryCloneUserInForeground(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.device.mu.Lock()
	h.device.tasks = []device.Task{
		{TaskID: 213, RootID: 213, DisplayID: 0, Package: "com.example.app",
			HasUserID: true, UserID: 999},
	}
	h.device.foreground = &device.Foreground{State: device.ForegroundPresent,
		Package: "com.example.app", TaskID: intPtr(213)}
	h.device.mu.Unlock()
	h.engine.dev = h.lateTaskList([]device.Task{
		{TaskID: 213, RootID: 213, DisplayID: 0, Package: "com.example.app",
			HasUserID: true, UserID: 999},
		{TaskID: 250, RootID: 250, DisplayID: 12, Package: "com.example.app"},
	})

	result, apiErr := h.engine.App(context.Background(), "agent", "Pappclone",
		appOpenRequest(first.Observation, "com.example.app"))
	if apiErr != nil {
		t.Fatalf("app open: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted || result.App == nil ||
		result.App.TaskID == nil || *result.App.TaskID != 250 ||
		result.App.Ownership != TaskOwned {
		t.Fatalf("user-0 launch after user-999 foreground: %+v", result)
	}
}

// TestAppOpenUncertainReconcilesPulledBorrowed covers the post-observation
// fallback of B2 path 2: the outcome stays uncertain while the borrowed
// ownership fact is still proven.
func TestAppOpenUncertainReconcilesPulledBorrowed(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.device.mu.Lock()
	h.device.tasks = []device.Task{
		{TaskID: 213, RootID: 213, DisplayID: 0, Package: "com.example.app"},
	}
	h.device.launchState = device.LaunchUnknown
	h.device.foreground = &device.Foreground{State: device.ForegroundPresent,
		Package: "com.other", TaskID: intPtr(212)}
	h.device.mu.Unlock()
	h.engine.dev = h.lateTaskList([]device.Task{
		{TaskID: 213, RootID: 213, DisplayID: 12, Package: "com.example.app"},
	})

	result, apiErr := h.engine.App(context.Background(), "agent", "Pappunknownpulled",
		appOpenRequest(first.Observation, "com.example.app"))
	if apiErr != nil {
		t.Fatalf("app open: %v", apiErr)
	}
	if result.Outcome != OutcomeUncertain || result.App == nil ||
		result.App.TaskID == nil || *result.App.TaskID != 213 ||
		result.App.Ownership != TaskBorrowed || result.App.Reused == nil || !*result.App.Reused {
		t.Fatalf("uncertain borrowed reconciliation: %+v", result)
	}
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if len(h.engine.session.Tasks) != 1 || h.engine.session.Tasks[0].Ownership != TaskBorrowed {
		t.Fatalf("uncertain borrowed ledger=%+v", h.engine.session.Tasks)
	}
}

// TestEndRefusesBorrowedUntilAllowed covers the pure-memory admission refusal,
// the explicit override, and the replay projection that must stay cleanup-free.
func TestEndRefusesBorrowedUntilAllowed(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.addTask(device.Task{TaskID: 61, RootID: 61, DisplayID: 12, Package: "com.example.app"})
	h.addTask(device.Task{TaskID: 62, RootID: 62, DisplayID: 12, Package: "com.other"})
	h.ownTask(device.Task{TaskID: 61, RootID: 61, DisplayID: 12, Package: "com.example.app"}, TaskBorrowed, intPtr(0))
	h.device.mu.Lock()
	beforeIO := [5]int{len(h.device.moveCalls), len(h.device.removeCalls),
		h.device.launchCalls, h.device.captureCalls, len(h.device.forceStopCalls)}
	h.device.mu.Unlock()

	refused, apiErr := h.engine.EndWithOptions("agent", "Pendborrowed", &protocol.EndRequest{
		Reference: first.Observation.ID,
	})
	if apiErr != nil {
		t.Fatalf("end: %v", apiErr)
	}
	if refused.Error == nil || refused.Error.Code != protocol.CodeEndBorrowed ||
		refused.Outcome != OutcomeNotExecuted || refused.Cleanup != nil ||
		refused.Phase != "admission" ||
		!refused.IncludeSession || refused.Session == nil || refused.Session.State != SessionActive {
		t.Fatalf("borrowed refusal=%+v", refused)
	}
	requireRecoveryAction(t, refused, protocol.RecoveryActionUser, msgEndBorrowedUser)
	if ids, _ := refused.Error.Details["task_ids"].([]int); len(ids) != 1 || ids[0] != 61 {
		t.Fatalf("borrowed task ids=%+v", refused.Error.Details)
	}
	if retry, _ := refused.Error.Details["retry_parameter"].(string); retry != "allow_borrowed" {
		t.Fatalf("retry parameter=%+v", refused.Error.Details)
	}
	requireControlledMessage(t, refused.Error.Message, slimMsgEndBorrowed,
		"com.example.app", "com.other", "Pendborrowed", "agent", "61")
	h.engine.mu.Lock()
	active := h.engine.session != nil && h.engine.session.State == SessionActive
	ready := h.engine.observations[first.Observation.ID].Status == ObservationReady
	h.engine.mu.Unlock()
	if !active || !ready {
		t.Fatalf("refusal changed session state: active=%v ready=%v", active, ready)
	}
	h.device.mu.Lock()
	afterIO := [5]int{len(h.device.moveCalls), len(h.device.removeCalls),
		h.device.launchCalls, h.device.captureCalls, len(h.device.forceStopCalls)}
	h.device.mu.Unlock()
	if beforeIO != afterIO {
		t.Fatalf("refusal performed device I/O: before=%v after=%v", beforeIO, afterIO)
	}

	h.device.mu.Lock()
	h.device.displayExists = false
	h.device.mu.Unlock()
	ended, apiErr := h.engine.EndWithOptions("agent", "Pendallowed", &protocol.EndRequest{
		Reference: first.Observation.ID, AllowBorrowed: true,
	})
	if apiErr != nil || ended.Outcome != OutcomeExecuted {
		t.Fatalf("allow_borrowed end: %+v err=%v", ended, apiErr)
	}
	waitCleanupDone(t, h)

	replayed, apiErr := h.engine.End("agent", "Pendborrowed", first.Observation.ID)
	if apiErr != nil {
		t.Fatalf("duplicate refused end: %v", apiErr)
	}
	if replayed.Cleanup != nil {
		t.Fatalf("refused end replay inherited a closure fact: %+v", replayed.Cleanup)
	}
	status, apiErr := h.engine.Status("agent", "Pendborrowed")
	if apiErr != nil {
		t.Fatalf("status refused end: %v", apiErr)
	}
	if status.Cleanup != nil {
		t.Fatalf("status of refused end inherited a closure fact: %+v", status.Cleanup)
	}
}

// TestTransferPoolPrunesReleasedBootChangedAndExpired pins the deterministic
// recycling rules and the active-cleanup protection.
func TestTransferPoolPrunesReleasedBootChangedAndExpired(t *testing.T) {
	h := newHarnessWithClock(t, false)
	now := time.Now()
	h.engine.mu.Lock()
	h.engine.session = &sessionState{
		Origin: "Pactive", Agent: "agent", Mode: "virtual", State: SessionActive,
		Epoch: 7, Display: device.Display{ID: 12, Generation: "active"},
	}
	h.engine.cleanup = &cleanupState{State: protocol.CleanupPending,
		Tasks: protocol.CleanupPending, checkedTaskIDs: []int{11}}
	h.engine.transfers = []*transferState{
		{record: LedgerTransfer{LeafTaskID: 10, State: TransferReleased}},
		{record: LedgerTransfer{LeafTaskID: 11, State: TransferReleased}},
		{record: LedgerTransfer{LeafTaskID: 12, State: TransferUnknown, Epoch: 6,
			CreatedAt: now.Add(-6 * time.Minute)}},
		{record: LedgerTransfer{LeafTaskID: 13, State: TransferUnknown, Epoch: 7,
			CreatedAt: now.Add(-6 * time.Minute)}},
		{record: LedgerTransfer{LeafTaskID: 14, State: TransferPrepared,
			BootID: "old-boot", CreatedAt: now}},
	}
	counts := h.engine.pruneTransfersLocked(now, "new-boot")
	left := make([]int, 0, len(h.engine.transfers))
	for _, transfer := range h.engine.transfers {
		left = append(left, transfer.record.LeafTaskID)
	}
	h.engine.mu.Unlock()
	if counts.released != 1 || counts.bootChanged != 1 || counts.expired != 1 ||
		len(left) != 2 || left[0] != 11 || left[1] != 13 {
		t.Fatalf("prune counts=%+v left=%v", counts, left)
	}

	h.engine.mu.Lock()
	h.engine.cleanup.State = protocol.CleanupComplete
	h.engine.session = nil
	counts = h.engine.pruneTransfersLocked(now, "")
	remaining := len(h.engine.transfers)
	h.engine.mu.Unlock()
	if counts.released != 1 || counts.expired != 1 || remaining != 0 {
		t.Fatalf("second prune counts=%+v remaining=%d", counts, remaining)
	}
}

// TestTransferRecoveryNormalizesPreDispatchStates proves a previous process
// never leaves prepared/may-dispatch records permanently occupying slots.
func TestTransferRecoveryNormalizesPreDispatchStates(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	h.engine.transfers = []*transferState{
		{record: LedgerTransfer{LeafTaskID: 1, State: TransferPrepared}},
		{record: LedgerTransfer{LeafTaskID: 2, State: TransferMayDispatch}},
		{record: LedgerTransfer{LeafTaskID: 3, State: TransferUnknown}},
	}
	h.engine.normalizeRecoveredTransfersLocked()
	if h.engine.transfers[0].record.State != TransferNotDispatched ||
		h.engine.transfers[1].record.State != TransferUnknown ||
		h.engine.transfers[2].record.State != TransferUnknown {
		t.Fatalf("normalized states=%q %q %q",
			h.engine.transfers[0].record.State, h.engine.transfers[1].record.State,
			h.engine.transfers[2].record.State)
	}
}

// TestAppShellTaskCloseEstablishesEligibilityForPackageKill proves a window
// that was never pre-registered still builds the bounded close eligibility and
// that a later package kill can use it after the window is gone.
func TestAppShellTaskCloseEstablishesEligibilityForPackageKill(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.addTask(device.Task{TaskID: 88, RootID: 88, DisplayID: 12, Package: "com.example.app"})
	closed, apiErr := h.engine.App(context.Background(), "agent", "Pcloseeligible",
		&protocol.AppRequest{Kind: protocol.AppKindClose, Reference: first.Observation.ID,
			Target: &protocol.AppTarget{TaskID: 88, UseTask: true}})
	if apiErr != nil || closed.Outcome != OutcomeExecuted {
		t.Fatalf("close: %+v err=%v", closed, apiErr)
	}
	h.engine.mu.Lock()
	records := len(h.engine.session.CloseEligibilities)
	h.engine.mu.Unlock()
	if records != 1 {
		t.Fatalf("close eligibility records=%d, want 1", records)
	}

	obs := h.freshObservation(t, "Pobseligible", first.OperationID)
	killed, apiErr := h.engine.App(context.Background(), "agent", "Pkilleligible",
		&protocol.AppRequest{Kind: protocol.AppKindKill, Reference: obs.ID,
			Target: &protocol.AppTarget{App: "com.example.app"}})
	if apiErr != nil || killed.Outcome != OutcomeExecuted {
		t.Fatalf("package kill through eligibility: %+v err=%v", killed, apiErr)
	}
	h.device.mu.Lock()
	stops := append([]forceStopCall(nil), h.device.forceStopCalls...)
	h.device.mu.Unlock()
	if len(stops) != 1 || stops[0].pkg != "com.example.app" {
		t.Fatalf("force stops=%+v", stops)
	}
}

// TestAppShellTaskKillRefusedByPrimaryTwin proves a live same-package task on
// the primary display keeps the escaped-task priority and blocks dispatch.
func TestAppShellTaskKillRefusedByPrimaryTwin(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.addTask(device.Task{TaskID: 88, RootID: 88, DisplayID: 12, Package: "com.example.app"})
	h.addTask(device.Task{TaskID: 89, RootID: 89, DisplayID: 0, Package: "com.example.app"})
	obs := h.freshObservation(t, "Pobstwin", first.OperationID)
	result, apiErr := h.engine.App(context.Background(), "agent", "Pkilltwin",
		&protocol.AppRequest{Kind: protocol.AppKindKill, Reference: obs.ID,
			Target: &protocol.AppTarget{App: "com.example.app"}})
	if apiErr != nil {
		t.Fatalf("kill: %v", apiErr)
	}
	if result.Outcome != OutcomeNotExecuted || result.Error == nil ||
		result.Error.Code != protocol.CodeKillTaskElsewhere {
		t.Fatalf("primary twin did not take priority: %+v", result)
	}
	h.device.mu.Lock()
	stops := len(h.device.forceStopCalls)
	h.device.mu.Unlock()
	if stops != 0 {
		t.Fatalf("refused kill dispatched %d force stops", stops)
	}
}

// TestAppClaimActiveRetiredCleanupBlocks is the reverse control of the stopped
// retired record: an active pending cleanup still owns the delete path.
func TestAppClaimActiveRetiredCleanupBlocks(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.addTask(device.Task{TaskID: 41, RootID: 41, DisplayID: 0, Package: "com.example.app"})
	h.engine.mu.Lock()
	h.engine.retired = append(h.engine.retired, &retiredState{
		session: &sessionState{
			Origin: "Poldpending", Agent: "agent", Mode: "virtual", State: SessionEnded,
			Epoch: 1, EndedAt: time.Now(), Display: device.Display{ID: 99, Generation: "old"},
			Tasks: []taskEntry{{TaskID: 41, DisplayID: 99, Ownership: TaskOwned, Proven: true}},
		},
		cleanup: &cleanupState{State: protocol.CleanupPending, Execution: protocol.CleanupPending,
			Tasks: protocol.CleanupPending, Recents: protocol.CleanupPending,
			Display: protocol.CleanupPending, StartedAt: time.Now()},
	})
	h.engine.mu.Unlock()
	result, apiErr := h.engine.App(context.Background(), "agent", "Pclaimpending",
		&protocol.AppRequest{Kind: protocol.AppKindClaim, Reference: first.Observation.ID,
			Target: &protocol.AppTarget{TaskID: 41, UseTask: true}})
	if apiErr != nil {
		t.Fatalf("claim: %v", apiErr)
	}
	if result.Outcome != OutcomeNotExecuted || result.Error == nil ||
		result.Error.Code != protocol.CodeTaskLifecycleBusy {
		t.Fatalf("active pending retired cleanup no longer blocks: %+v", result)
	}
}

// TestEndPrimarySessionIgnoresBorrowedProtection proves the gate applies only
// to an active virtual session.
func TestEndPrimarySessionIgnoresBorrowedProtection(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.mu.Lock()
	h.engine.session.Mode = "primary"
	h.engine.session.Tasks = []taskEntry{{
		TaskID: 61, DisplayID: 12, Ownership: TaskBorrowed, OriginDisplay: intPtr(0), Proven: true,
	}}
	h.engine.mu.Unlock()
	ended, apiErr := h.engine.EndWithOptions("agent", "Pprimend", &protocol.EndRequest{
		Reference: first.Observation.ID,
	})
	if apiErr != nil || ended.Outcome != OutcomeExecuted || ended.Error != nil {
		t.Fatalf("primary end was blocked: %+v err=%v", ended, apiErr)
	}
}

// TestCleanupTaskConflictOnlyPendingBlocks proves a stopped unconfirmed record
// no longer blocks a later closure of the same task id.
func TestCleanupTaskConflictOnlyPendingBlocks(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	h.engine.retired = []*retiredState{
		{session: &sessionState{Epoch: 1, Tasks: []taskEntry{{TaskID: 41}}},
			cleanup: &cleanupState{State: protocol.CleanupPending}},
		{session: &sessionState{Epoch: 2, Tasks: []taskEntry{{TaskID: 42}}},
			cleanup: &cleanupState{State: protocol.CleanupUnconfirmed}},
	}
	if !h.engine.cleanupTaskConflictLocked(9, 41) {
		t.Fatal("pending cleanup no longer blocks")
	}
	if h.engine.cleanupTaskConflictLocked(9, 42) {
		t.Fatal("stopped unconfirmed cleanup still blocks")
	}
}
