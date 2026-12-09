package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// A successful remote launch call and its failed task attribution are separate
// facts. The original P remains uncertain, while its ended call cannot hold a
// later session's execution barrier closed.
func TestOpenAppAttributionFailureDoesNotRetainUIExecution(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		name := "missing_task"
		if multiple {
			name = "multiple_tasks"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarnessWithClock(t, false)
			first := h.startSession()
			h.device.mu.Lock()
			h.device.launchTask = &device.Task{TaskID: 77, Package: "com.example"}
			h.device.recentKnown = true
			h.device.recentIDs = map[int]bool{77: true}
			h.device.mu.Unlock()
			var hide atomic.Bool
			hide.Store(true)
			h.engine.dev = &hookedDevice{Device: h.device, tasks: func(ctx context.Context) ([]device.Task, error) {
				// The whole-device pre-launch baseline stays the real fact; the
				// scripted missing/ambiguous attribution only starts after the
				// launch dispatch.
				if !hide.Load() || !h.launchDispatched() {
					return h.device.TaskList(ctx)
				}
				if multiple {
					return []device.Task{{TaskID: 77, DisplayID: 12, Package: "com.example"},
						{TaskID: 78, DisplayID: 12, Package: "com.example"}}, nil
				}
				return nil, nil
			}}
			opened, apiErr := h.engine.App(context.Background(), "agent", "Pattribution",
				appOpenRequest(first.Observation, "com.example"))
			if apiErr != nil || opened.Outcome != OutcomeUncertain || opened.Error == nil || opened.Error.Code != protocol.CodeAppLaunchUnknown {
				t.Fatal("launch did not reach task attribution failure")
			}
			hide.Store(false)
			observed, apiErr := h.engine.Observe(context.Background(), "agent", "Pafterattribution",
				&protocol.ObserveRequest{Reference: opened.OperationID})
			if apiErr != nil || observed.Observation == nil || observed.Observation.Tree == nil {
				t.Fatal("completed launch call incorrectly blocked observation")
			}
			h.device.mu.Lock()
			h.device.displayExists = false
			h.device.mu.Unlock()
			if _, apiErr := h.engine.End("agent", "Pendedattribution", opened.OperationID); apiErr != nil {
				t.Fatal(apiErr)
			}
			h.engine.mu.Lock()
			done := h.engine.cleanup.done
			h.engine.mu.Unlock()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("physical cleanup did not finish")
			}
			h.sync(nil, nil)
			status, apiErr := h.engine.Status("agent", "")
			if apiErr != nil || status.Cleanup == nil || status.Cleanup.Execution != protocol.CleanupConfirmed || status.Cleanup.State != protocol.CleanupComplete || status.CanStart == nil || !*status.CanStart {
				t.Fatal("ended launch call retained execution barrier after confirmed physical cleanup")
			}
			original, apiErr := h.engine.Status("agent", opened.OperationID)
			if apiErr != nil || original.Outcome != OutcomeUncertain {
				t.Fatal("cleanup rewrote original outcome")
			}
		})
	}
}

// A closed input window is a recorded fact, never an admission barrier: the
// uncertain call must not forbid the observation that is the only way to
// narrow it.
func TestUnknownUIReceiptAllowsSubsequentOrdinaryWork(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.dev = &hookedDevice{Device: h.device, tap: func(context.Context, int, int, int) error {
		return errors.New("synthetic transport failure")
	}}
	acted, apiErr := h.engine.Act(context.Background(), "agent", "Punknownui", tapRequest(first.Observation.ID))
	if apiErr != nil || acted.Outcome != OutcomeUncertain {
		t.Fatal("UI dispatch did not become uncertain")
	}
	h.engine.mu.Lock()
	token := h.engine.ui
	h.engine.mu.Unlock()
	if token == nil || token.record.State != uiStateUnknown {
		t.Fatalf("unknown receipt did not close the window: %+v", token)
	}
	before := h.device.captureCount()
	observed, apiErr := h.engine.Observe(context.Background(), "agent", "Pafterunknownobserve",
		&protocol.ObserveRequest{Reference: acted.OperationID})
	if apiErr != nil || observed.Error != nil || observed.Observation == nil || h.device.captureCount() == before {
		t.Fatalf("unknown receipt blocked the observation that narrows it: %+v %v", observed, apiErr)
	}
	if observed.Observation.ID == first.Observation.ID {
		t.Fatal("observation after the unknown receipt reused the consumed O")
	}
	h.device.setShellDone(exitedDone(0, 0, false))
	shelled, apiErr := h.engine.Shell(context.Background(), "agent", "Pafterunknownshell",
		&protocol.ShellRequest{Reference: acted.OperationID, Command: "true"})
	if apiErr != nil || shelled.Error != nil || shelled.Outcome != OutcomeExecuted {
		t.Fatalf("unknown receipt blocked a later shell: %+v %v", shelled, apiErr)
	}
	blockedStart, apiErr := h.engine.Start(context.Background(), "agent", "Pafterunknownstart")
	if apiErr != nil || blockedStart.Error == nil || blockedStart.Error.Code != protocol.CodeSessionExists {
		t.Error("an active session must still reject a second start as session_exists")
	}
	status, apiErr := h.engine.Status("agent", acted.OperationID)
	if apiErr != nil || status.Outcome != OutcomeUncertain {
		t.Fatal("read-only status unavailable or outcome rewritten")
	}
}

type uiGatedStore struct {
	Store
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *uiGatedStore) Save(ctx context.Context, record *Ledger) (int64, error) {
	if record.UI != nil && record.UI.OperationID == "Pgatedui" && record.UI.State == "may_dispatch" {
		s.once.Do(func() { close(s.entered) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	return s.Store.Save(ctx, record)
}

func TestUIPreWriteDoesNotDelayStopOrDispatchAfterRevocation(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	gated := &uiGatedStore{Store: h.store, entered: make(chan struct{}), release: make(chan struct{})}
	h.engine.persistMu.Lock()
	h.engine.store = gated
	h.engine.persistMu.Unlock()
	call := make(chan callResult, 1)
	go func() {
		r, err := h.engine.Act(context.Background(), "agent", "Pgatedui", tapRequest(first.Observation.ID))
		call <- callResult{r, err}
	}()
	awaitSignal(t, gated.entered)
	started := time.Now()
	stopNow(t, h)
	if time.Since(started) > time.Second {
		t.Error("STOP waited for UI intent durability")
	}
	close(gated.release)
	result := awaitCall(t, call)
	if result.Outcome != OutcomeNotExecuted || result.Observation != nil {
		t.Fatal("revoked prewrite admitted a dispatched action")
	}
	h.device.mu.Lock()
	taps := len(h.device.taps)
	h.device.mu.Unlock()
	if taps != 0 {
		t.Fatal("device was touched after STOP revoked the prewrite")
	}
}

func TestTextFocusReadFailureDoesNotReopenEndedTap(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.dev = &hookedDevice{Device: h.device, capture: func(ctx context.Context, display device.Display) (device.Capture, error) {
		h.device.mu.Lock()
		focused := h.device.inputFocused
		h.device.mu.Unlock()
		if focused {
			return device.Capture{}, errors.New("synthetic post-focus read failure")
		}
		return h.device.Capture(ctx, display)
	}}
	result, apiErr := h.engine.Act(context.Background(), "agent", "Pfocusread",
		&protocol.ActRequest{Reference: first.Observation.ID, Operation: protocol.Operation{
			Type: "text", Target: &protocol.Target{X: 500, Y: 350}, Text: "synthetic",
		}})
	if apiErr != nil || result.Outcome != OutcomeUncertain {
		t.Fatal("text target read failure did not preserve uncertain outcome")
	}
	h.engine.mu.Lock()
	pending := h.engine.uiPendingLocked()
	h.engine.mu.Unlock()
	h.device.mu.Lock()
	sets := len(h.device.texts)
	h.device.mu.Unlock()
	if pending || sets != 0 {
		t.Fatal("post-focus read failure reopened the terminated tap or wrote text")
	}
}

// Version 1 UI uncertainty is migrated into a v3 retired record. It remains
// unconfirmed without being copied into the current top-level ownership.
func TestLegacyUISyncRetiresMigrationNeed(t *testing.T) {
	record := oldLedger()
	record.Version = 1
	record.Session.State = SessionEnded
	record.Cleanup = &LedgerCleanup{State: protocol.CleanupUnconfirmed,
		Execution: protocol.CleanupUnconfirmed, ExecReason: "ui_input",
		Tasks: protocol.CleanupConfirmed, Recents: protocol.CleanupConfirmed, Display: protocol.CleanupConfirmed}
	e := recoveryEngine(t, record, newFakeDevice())
	if err := e.StartRecovery(context.Background()); err != nil {
		t.Fatal(err)
	}
	syncRecovery(t, e, readySync())
	waitRecoveryAttempt(t, e)
	waitRetiredCleanupStopped(t, e, "Pold")
	assertCanStart(t, e)
	retired := retiredLedgerForOrigin(t, e, "Pold")
	if retired.Record.Version != ledgerVersion ||
		retired.Record.Cleanup == nil ||
		retired.Record.Cleanup.ExecReason != "ui_input" ||
		retired.Record.Cleanup.Execution != protocol.CleanupUnconfirmed ||
		retired.Record.Cleanup.State == protocol.CleanupComplete {
		t.Fatalf("legacy UI migration lost or confirmed its unknown fact: %+v", retired.Record)
	}
	e.mu.Lock()
	snapshot := e.ledgerRecordLocked()
	e.mu.Unlock()
	if snapshot.Session != nil || snapshot.UI != nil || snapshot.Cleanup != nil {
		t.Fatalf("legacy UI responsibility remained in current fields: %+v", snapshot)
	}
}

type uiFailTerminalStore struct{ Store }

func (s uiFailTerminalStore) Save(ctx context.Context, record *Ledger) (int64, error) {
	if record.UI != nil && record.UI.State == uiStateTerminated {
		return 0, errors.New("synthetic terminal evidence write failure")
	}
	for _, retired := range record.Retired {
		if retired.Record != nil && retired.Record.UI != nil && retired.Record.UI.State == uiStateTerminated {
			return 0, errors.New("synthetic terminal evidence write failure")
		}
	}
	return s.Store.Save(ctx, record)
}

// A durability failure observed while a proven input is already complete stays
// a separate recovery fact: it never rewrites the executed outcome, and every
// projection keeps ordinary admission closed until the ledger is writable.
func TestUITerminalWriteFailurePreservesExecutedOutcome(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.dev = &hookedDevice{Device: h.device, tap: func(ctx context.Context, displayID, x, y int) error {
		h.engine.mu.Lock()
		h.engine.ledgerUnsafe = true
		h.engine.mu.Unlock()
		_, err := h.device.Tap(ctx, displayID, x, y)
		return err
	}}
	result, apiErr := h.engine.Act(context.Background(), "agent", "Pterminalwrite", tapRequest(first.Observation.ID))
	if apiErr != nil || result.Outcome != OutcomeExecuted {
		t.Error("a durability failure rewrote a proven completed input")
	}
	if result.Recovery == nil || result.Recovery.Entry != protocol.RecoveryEntryStatus || result.Recovery.Reference != protocol.RecoveryReferenceP {
		t.Error("terminal write failure omitted recovery from its executed result")
	}
	original, apiErr := h.engine.Status("agent", "Pterminalwrite")
	if apiErr != nil || original.Recovery == nil || original.Recovery.Entry != protocol.RecoveryEntryStatus || original.Recovery.Reference != protocol.RecoveryReferenceP {
		t.Error("status(P) omitted terminal durability recovery")
	}
	status, apiErr := h.engine.Status("agent", "")
	if apiErr != nil || status.CanStart == nil || *status.CanStart || status.BlockingCode != "ledger_unavailable" {
		t.Error("failed terminal durability did not keep ordinary admission closed")
	}
	if status.Recovery == nil || status.Recovery.Entry != protocol.RecoveryEntryStatus {
		t.Error("self status omitted ledger recovery guidance")
	}
	h.device.mu.Lock()
	h.device.displayExists = false
	h.device.mu.Unlock()
}

// uiAnchorStore records every durable snapshot taken through the harness store
// so a test can count exactly which UI states reached disk.
type uiAnchorStore struct {
	Store
	mu      sync.Mutex
	records []*Ledger
}

func (s *uiAnchorStore) Save(ctx context.Context, record *Ledger) (int64, error) {
	snapshot := copyUIRecoveryLedgerForTest(record)
	s.mu.Lock()
	s.records = append(s.records, snapshot)
	s.mu.Unlock()
	return s.Store.Save(ctx, record)
}

func (s *uiAnchorStore) countUIState(state string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, record := range s.records {
		if record != nil && record.UI != nil && record.UI.State == state {
			count++
		}
	}
	return count
}

func (s *uiAnchorStore) saveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

func installUIAnchorStore(h *harness) *uiAnchorStore {
	store := &uiAnchorStore{Store: h.store}
	h.engine.persistMu.Lock()
	h.engine.store = store
	h.engine.persistMu.Unlock()
	return store
}

// drainPersistQueue waits until no scheduled asynchronous save is still
// running, so a counting store sees only the writes the test itself triggers.
func drainPersistQueue(t *testing.T, e *Engine) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		e.persistScheduleMu.Lock()
		running := e.persistRunning
		e.persistScheduleMu.Unlock()
		if !running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("persist queue did not drain")
		}
		time.Sleep(time.Millisecond)
	}
}

// A session writes its may-dispatch anchor once. Later ordinary dispatches of
// the same session reuse it, including every primitive of a composite text
// action, so the hot path performs no ledger write at all.
func TestSessionUIAnchorSkipsHotPathPersistSync(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	drainPersistQueue(t, h.engine)
	store := installUIAnchorStore(h)
	current := first.Observation.ID
	for _, p := range []string{"Panchorone", "Panchortwo", "Panchorthree"} {
		result := h.actWith(t, p, tapRequest(current))
		if result.Outcome != OutcomeExecuted || result.Recovery != nil {
			t.Fatalf("%s: outcome=%s recovery=%+v", p, result.Outcome, result.Recovery)
		}
		if result.Observation == nil || result.Observation.ID == "" {
			t.Fatalf("%s: no post-action observation", p)
		}
		current = result.Observation.ID
	}
	textResult := h.actWith(t, "Panchortext", &protocol.ActRequest{
		Reference: current,
		Operation: protocol.Operation{
			Type: "text", Target: &protocol.Target{X: 500, Y: 350}, Text: "anchored",
		},
	})
	if textResult.Outcome != OutcomeExecuted || textResult.Recovery != nil {
		t.Fatalf("text: outcome=%s recovery=%+v error=%+v", textResult.Outcome, textResult.Recovery, textResult.Error)
	}
	if got := store.countUIState(uiStateMayDispatch); got != 1 {
		t.Fatalf("UI dispatch path wrote the ledger %d times, want the single session anchor", got)
	}
	if got := store.saveCount(); got != 1 {
		t.Fatalf("hot-path acts performed %d ledger writes, want exactly the first anchor", got)
	}
	h.engine.mu.Lock()
	anchored := h.engine.session.UIAnchorDurable
	tokenDurable := h.engine.ui != nil && h.engine.ui.durable
	h.engine.mu.Unlock()
	if !anchored || !tokenDurable {
		t.Fatalf("hot path did not retain the session anchor: durable=%v token=%v", anchored, tokenDurable)
	}
}

// Any non-UI snapshot of an active session projects the session anchor instead
// of the in-memory terminal state of the last window. Without that projection
// the durable may-dispatch evidence would silently degrade to "terminated".
func TestActiveSessionOtherSavePreservesUIAnchor(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	result := h.actWith(t, "Panchorheld", tapRequest(first.Observation.ID))
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome=%s error=%+v", result.Outcome, result.Error)
	}
	h.engine.mu.Lock()
	if h.engine.ui == nil || h.engine.ui.record.State != uiStateTerminated {
		h.engine.mu.Unlock()
		t.Fatal("the in-memory window did not close as terminated")
	}
	h.engine.mu.Unlock()
	// This stands for any unrelated snapshot (app, shell, task transfer,
	// keepalive) that persists while the session stays active.
	if err := h.engine.persistSync(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.store.mu.Lock()
	saved := copyUIRecoveryLedgerForTest(h.store.record)
	h.store.mu.Unlock()
	if saved.UI == nil || saved.UI.State != uiStateMayDispatch {
		t.Fatalf("an unrelated save overwrote the active session anchor: %+v", saved.UI)
	}
	h.engine.mu.Lock()
	liveState := h.engine.ui.record.State
	h.engine.mu.Unlock()
	if liveState != uiStateTerminated {
		t.Fatalf("the anchor projection rewrote the in-memory terminal state to %s", liveState)
	}
}

// The hot path skips writes only for definite receipts of an active session.
// An unknown receipt always persists and clears the anchor, and a late receipt
// of a retired window always persists with its recheck obligation.
func TestUnknownReceiptAndRetiredLateReceiptAlwaysPersistSync(t *testing.T) {
	t.Run("active_unknown", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		first := h.startSession()
		store := installUIAnchorStore(h)
		h.engine.dev = &hookedDevice{Device: h.device, tap: func(context.Context, int, int, int) error {
			return errors.New("synthetic transport failure")
		}}
		result := h.actWith(t, "Punknownanchor", tapRequest(first.Observation.ID))
		if result.Outcome != OutcomeUncertain {
			t.Fatalf("outcome=%s", result.Outcome)
		}
		h.engine.mu.Lock()
		anchor := h.engine.session.UIAnchorDurable
		state := h.engine.ui.record.State
		h.engine.mu.Unlock()
		if anchor || state != uiStateUnknown {
			t.Fatalf("unknown receipt did not clear the anchor: anchor=%v state=%s", anchor, state)
		}
		if got := store.countUIState(uiStateUnknown); got != 1 {
			t.Fatalf("unknown receipt reached disk %d times, want exactly once", got)
		}
		// The next definite dispatch has no reusable anchor and must write a
		// fresh may-dispatch record before touching the device.
		h.engine.dev = h.device
		anchorsBefore := store.countUIState(uiStateMayDispatch)
		observed, apiErr := h.engine.Observe(context.Background(), "agent", "Pafterunknownobs",
			&protocol.ObserveRequest{Reference: result.OperationID})
		if apiErr != nil || observed.Observation == nil || observed.Observation.ID == "" {
			t.Fatalf("observe after unknown failed: %+v %v", observed, apiErr)
		}
		next := h.actWith(t, "Punknownafter", tapRequest(observed.Observation.ID))
		if next.Outcome != OutcomeExecuted {
			t.Fatalf("post-unknown act outcome=%s error=%+v", next.Outcome, next.Error)
		}
		if got := store.countUIState(uiStateMayDispatch); got != anchorsBefore+1 {
			t.Fatalf("post-unknown dispatch wrote %d anchors, want exactly one re-anchor", got-anchorsBefore)
		}
	})
	t.Run("retired_late_receipt", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		h.startSession()
		installUIAnchorStore(h)
		session := &sessionState{
			Origin: "Pold", Agent: "agent", Mode: "virtual", State: SessionEnded,
			Epoch: 1, AppInstanceID: h.appInstance,
			Display: device.Display{ID: 12, Generation: testDisplayGen},
		}
		cleanup := &cleanupState{
			State: protocol.CleanupUnconfirmed, Execution: protocol.CleanupUnconfirmed,
			Tasks: protocol.CleanupConfirmed, Recents: protocol.CleanupConfirmed,
			Display: protocol.CleanupConfirmed, ExecReason: "ui_input",
		}
		token := &uiDispatchState{record: LedgerUI{
			OperationID: "Plate", Origin: "Pold", Epoch: 1, DisplayID: 12, State: uiStateMayDispatch,
		}}
		h.engine.mu.Lock()
		h.engine.retired = append(h.engine.retired, &retiredState{session: session, cleanup: cleanup, ui: token})
		// Model the crash window before any asynchronous physical recheck.
		h.engine.shuttingDown = true
		h.engine.mu.Unlock()
		h.engine.recordUIReceipt(&workState{UI: token}, device.DispatchTerminated)
		h.store.mu.Lock()
		saved := copyUIRecoveryLedgerForTest(h.store.record)
		h.store.mu.Unlock()
		if len(saved.Retired) != 1 || saved.Retired[0].Record == nil ||
			saved.Retired[0].Record.UI == nil || saved.Retired[0].Record.UI.State != uiStateTerminated {
			t.Fatalf("retired late receipt was not persisted: %+v", saved.Retired)
		}
		if saved.Retired[0].Record.Cleanup == nil || !saved.Retired[0].Record.Cleanup.ExecutionRecheckRequired {
			t.Fatalf("retired late receipt lost its recheck obligation: %+v", saved.Retired[0].Record.Cleanup)
		}
	})
}

// STOP retires the session in the same state transition that revokes it. Any
// durable snapshot taken after that transition already carries the retired
// record, including an in-flight UI window, instead of dropping the session
// and its dispatch evidence.
func TestStopRetiresSessionAndUIInSameTransition(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.startSession()
	h.engine.mu.Lock()
	origin := h.engine.session.Origin
	token := &uiDispatchState{record: LedgerUI{
		OperationID: "Pstopflight", Origin: origin, Epoch: h.engine.session.Epoch,
		Step: 1, Kind: "tap", DisplayID: h.engine.session.Display.ID,
		DisplayGeneration: h.engine.session.Display.Generation, State: uiStateMayDispatch,
	}}
	h.engine.ui = token
	accepted, session, cleanup := h.engine.bindStopLocked(h.appInstance, 1, "user_stop", time.Now())
	snapshot := h.engine.ledgerRecordLocked()
	h.engine.mu.Unlock()
	if !accepted || session == nil || cleanup == nil {
		t.Fatal("STOP did not revoke and retire the active session")
	}
	if snapshot.Session != nil {
		t.Fatalf("ended session stayed in the active top-level record: %+v", snapshot.Session)
	}
	if len(snapshot.Retired) != 1 || snapshot.Retired[0].Record == nil {
		t.Fatalf("STOP left no retired record for the immediate snapshot: %+v", snapshot.Retired)
	}
	retired := snapshot.Retired[0].Record
	if retired.Session == nil || retired.Session.State != SessionEnded ||
		retired.UI == nil || retired.UI.State != uiStateMayDispatch {
		t.Fatalf("retired snapshot lost the ended session or its UI anchor: %+v", retired)
	}
	h.device.mu.Lock()
	h.device.displayExists = false
	h.device.mu.Unlock()
	h.engine.launchPreparedCleanup(session, "user_stop", cleanup)
	h.engine.mu.Lock()
	done := cleanup.done
	h.engine.mu.Unlock()
	if done == nil {
		t.Fatal("STOP did not create a cleanup chain")
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("STOP cleanup did not finish")
	}
}

type uiFailMayDispatchStore struct {
	Store
	attempts int32
}

func (s *uiFailMayDispatchStore) Save(ctx context.Context, record *Ledger) (int64, error) {
	if record.UI != nil && record.UI.State == uiStateMayDispatch {
		atomic.AddInt32(&s.attempts, 1)
		return 0, errors.New("synthetic anchor write failure")
	}
	return s.Store.Save(ctx, record)
}

// A known-unsafe ledger invalidates the in-memory anchor. The next dispatch
// must re-anchor synchronously; a failed write refuses dispatch with no device
// call at all.
func TestLedgerUnsafeForcesReanchorAndRefusesDispatch(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	installUIAnchorStore(h)
	anchored := h.actWith(t, "Panchorvalid", tapRequest(first.Observation.ID))
	if anchored.Outcome != OutcomeExecuted || anchored.Observation == nil {
		t.Fatalf("outcome=%s error=%+v", anchored.Outcome, anchored.Error)
	}
	failing := &uiFailMayDispatchStore{Store: h.store}
	h.engine.persistMu.Lock()
	h.engine.store = failing
	h.engine.persistMu.Unlock()
	// The danger is observed after work admission but before the final
	// dispatch boundary, so the request itself cannot reject at admission.
	var once sync.Once
	h.engine.dev = &hookedDevice{Device: h.device, capture: func(ctx context.Context, d device.Display) (device.Capture, error) {
		once.Do(func() {
			h.engine.mu.Lock()
			h.engine.ledgerUnsafe = true
			h.engine.mu.Unlock()
		})
		return h.device.Capture(ctx, d)
	}}
	h.device.mu.Lock()
	tapsBefore := len(h.device.taps)
	h.device.mu.Unlock()
	refused := h.actWith(t, "Panchorrefused", tapRequest(anchored.Observation.ID))
	if refused.Outcome != OutcomeNotExecuted || refused.Error == nil ||
		refused.Error.Code != protocol.CodeDeviceUnavailable {
		t.Fatalf("unsafe ledger did not refuse dispatch: outcome=%s error=%+v", refused.Outcome, refused.Error)
	}
	if attempts := atomic.LoadInt32(&failing.attempts); attempts != 1 {
		t.Fatalf("dispatch did not enter the re-anchor write branch: %d attempts", attempts)
	}
	h.device.mu.Lock()
	tapsAfter := len(h.device.taps)
	h.device.mu.Unlock()
	if tapsAfter != tapsBefore {
		t.Fatalf("refused dispatch touched the device: %d -> %d", tapsBefore, tapsAfter)
	}
}

type uiFailUnknownStore struct{ Store }

func (s uiFailUnknownStore) Save(ctx context.Context, record *Ledger) (int64, error) {
	if record.UI != nil && record.UI.State == uiStateUnknown {
		return 0, errors.New("synthetic unknown evidence write failure")
	}
	return s.Store.Save(ctx, record)
}

// The two receipt paths that must persist keep their real in-memory terminal
// state when that write fails, and the failure is projected as an unavailable
// ledger rather than a rewritten execution fact.
func TestUnknownAndRetiredReceiptWriteFailureRetainsState(t *testing.T) {
	t.Run("active_unknown", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		first := h.startSession()
		h.engine.dev = &hookedDevice{Device: h.device, tap: func(context.Context, int, int, int) error {
			return errors.New("synthetic transport failure")
		}}
		h.engine.persistMu.Lock()
		h.engine.store = uiFailUnknownStore{Store: h.store}
		h.engine.persistMu.Unlock()
		result := h.actWith(t, "Punknownwrite", tapRequest(first.Observation.ID))
		if result.Outcome != OutcomeUncertain {
			t.Fatalf("outcome=%s", result.Outcome)
		}
		h.engine.mu.Lock()
		state := h.engine.ui.record.State
		unsafe := h.engine.ledgerUnsafe
		h.engine.mu.Unlock()
		if state != uiStateUnknown || !unsafe {
			t.Fatalf("failed unknown write rewrote state: state=%s unsafe=%v", state, unsafe)
		}
		status, apiErr := h.engine.Status("agent", "")
		if apiErr != nil || status.CanStart == nil || *status.CanStart || status.BlockingCode != "ledger_unavailable" {
			t.Fatalf("failed unknown write did not keep admission closed: %+v %v", status, apiErr)
		}
		h.device.mu.Lock()
		h.device.displayExists = false
		h.device.mu.Unlock()
	})
	t.Run("retired_late_terminated", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		h.startSession()
		session := &sessionState{
			Origin: "Pold", Agent: "agent", Mode: "virtual", State: SessionEnded,
			Epoch: 1, AppInstanceID: h.appInstance,
			Display: device.Display{ID: 12, Generation: testDisplayGen},
		}
		cleanup := &cleanupState{
			State: protocol.CleanupUnconfirmed, Execution: protocol.CleanupUnconfirmed,
			Tasks: protocol.CleanupConfirmed, Recents: protocol.CleanupConfirmed,
			Display: protocol.CleanupConfirmed, ExecReason: "ui_input",
		}
		token := &uiDispatchState{record: LedgerUI{
			OperationID: "Platewrite", Origin: "Pold", Epoch: 1, DisplayID: 12, State: uiStateMayDispatch,
		}}
		h.engine.mu.Lock()
		h.engine.retired = append(h.engine.retired, &retiredState{session: session, cleanup: cleanup, ui: token})
		h.engine.shuttingDown = true
		h.engine.mu.Unlock()
		h.engine.persistMu.Lock()
		h.engine.store = uiFailTerminalStore{Store: h.store}
		h.engine.persistMu.Unlock()
		h.engine.recordUIReceipt(&workState{UI: token}, device.DispatchTerminated)
		h.engine.mu.Lock()
		state := token.record.State
		execution := cleanup.Execution
		unsafe := h.engine.ledgerUnsafe
		h.engine.mu.Unlock()
		if state != uiStateTerminated || execution != protocol.CleanupConfirmed || !unsafe {
			t.Fatalf("failed retired write rewrote state: state=%s execution=%s unsafe=%v", state, execution, unsafe)
		}
	})
}

type uiNotSentDevice struct {
	Device
	focus bool
}

func (d uiNotSentDevice) FocusTask(ctx context.Context, taskID int) (device.DispatchReceipt, error) {
	if d.focus {
		return device.DispatchNotDispatched, errors.New("synthetic pre-dispatch rejection")
	}
	return d.Device.FocusTask(ctx, taskID)
}

func (d uiNotSentDevice) LaunchApp(context.Context, int, string) (device.LaunchResult, error) {
	return device.LaunchResult{State: device.LaunchNotStarted, Receipt: device.DispatchNotDispatched}, errors.New("synthetic pre-dispatch rejection")
}

func startUIEvidenceSession(t *testing.T, h *harness, primary bool) *protocol.Result {
	t.Helper()
	if !primary {
		return h.startSession()
	}
	h.engine.mu.Lock()
	h.engine.app.Mode = "primary"
	h.engine.app.Primary = &device.Display{ID: 0, Width: 1080, Height: 2400, Density: 420, Generation: h.modeGen}
	h.engine.mu.Unlock()
	first, apiErr := h.engine.Start(context.Background(), "agent", "Pprimaryevidence")
	if apiErr != nil || first.Outcome != OutcomeExecuted || first.Observation == nil {
		t.Fatal("primary test session did not start")
	}
	return first
}

func TestOpenAppNotDispatchedKeepsNotExecuted(t *testing.T) {
	for _, primary := range []bool{false, true} {
		for _, focus := range []bool{false, true} {
			t.Run(fmt.Sprintf("primary=%t/focus=%t", primary, focus), func(t *testing.T) {
				h := newHarnessWithClock(t, false)
				first := startUIEvidenceSession(t, h, primary)
				if focus {
					displayID := 12
					if primary {
						displayID = 0
					}
					h.device.tasks = []device.Task{{TaskID: 77, DisplayID: displayID, Package: "com.example"}}
				}
				h.engine.dev = uiNotSentDevice{Device: h.device, focus: focus}
				result, apiErr := h.engine.App(context.Background(), "agent", "Pnotdispatched", appOpenRequest(first.Observation, "com.example"))
				if apiErr != nil || result.Outcome != OutcomeNotExecuted {
					t.Fatal("explicit non-dispatch was reported as a possibly executed action")
				}
				h.engine.mu.Lock()
				pending := h.engine.uiPendingLocked()
				h.engine.mu.Unlock()
				if pending {
					t.Fatal("non-dispatch retained execution responsibility")
				}
			})
		}
	}
}

func TestPrimaryFocusRequiresForegroundEvidence(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := startUIEvidenceSession(t, h, true)
	h.device.tasks = []device.Task{{TaskID: 77, DisplayID: 0, Package: "com.example"}}
	h.device.foreground = &device.Foreground{State: device.ForegroundUnknown, Reason: "synthetic"}
	result, apiErr := h.engine.App(context.Background(), "agent", "Pprimaryfocus", appOpenRequest(first.Observation, "com.example"))
	if apiErr != nil || result.Outcome != OutcomeUncertain || result.Error == nil || result.Error.Code != protocol.CodeTaskFocus {
		t.Fatal("primary focus returned executed without foreground evidence")
	}
	h.engine.mu.Lock()
	pending := h.engine.uiPendingLocked()
	h.engine.mu.Unlock()
	if pending {
		t.Fatal("foreground read failure reopened a terminated focus call")
	}
}
