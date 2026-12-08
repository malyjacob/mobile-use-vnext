package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestShellProtectionViewSettlesOnceAndKeepsLongerKeepalive proves the
// two-phase lease rule: protection is visible while the runner occupies the
// slot, a longer explicit keepalive survives settlement, and the protection is
// gone after one settlement.
func TestShellProtectionViewSettlesOnceAndKeepsLongerKeepalive(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = time.Now().Add(time.Second)
	h.engine.mu.Unlock()

	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce sync.Once
	h.device.shell.mu.Lock()
	h.device.shell.prepareHook = func() {
		enteredOnce.Do(func() { close(entered) })
		<-release
	}
	h.device.shell.hasDone = true
	h.device.shell.done = exitedDone(0, 0, false)
	h.device.shell.mu.Unlock()

	calls := make(chan callResult, 1)
	go func() {
		result, apiErr := h.engine.Shell(context.Background(), "agent", "Pprotect",
			&protocol.ShellRequest{
				Reference: first.Observation.ID, Command: "sleep 30",
				TimeoutSeconds: 30, HasTimeoutSeconds: true,
			})
		calls <- callResult{result: result, err: apiErr}
	}()
	awaitSignal(t, entered)

	now := time.Now()
	h.engine.mu.Lock()
	effective := h.engine.effectiveSessionExpiryLocked()
	view := h.engine.sessionViewLocked(h.engine.session)
	h.engine.mu.Unlock()
	if !effective.After(now.Add(25 * time.Second)) {
		t.Fatalf("running protection = %v, want about now+30s+90s", effective.Sub(now))
	}
	if view == nil || view.ExpiresAt != formatTimeUTC(effective) {
		t.Fatalf("session view = %+v, want effective expiry", view)
	}

	keepalive, apiErr := h.engine.Keepalive("agent", "Pka", &protocol.KeepaliveRequest{
		Reference: first.Observation.ID, DurationMinutes: 30, HasDurationMinutes: true,
	})
	if apiErr != nil {
		t.Fatalf("Keepalive: %v", apiErr)
	}
	if keepalive.Session == nil {
		t.Fatal("keepalive omitted the session view")
	}
	keptExpiry, err := time.Parse(time.RFC3339Nano, keepalive.Session.ExpiresAt)
	if err != nil || !keptExpiry.After(now.Add(29*time.Minute)) {
		t.Fatalf("keepalive expiry = %q err=%v", keepalive.Session.ExpiresAt, err)
	}

	close(release)
	result := awaitCall(t, calls)
	if result.Outcome != OutcomeExecuted || result.Shell == nil || result.Shell.Termination != terminationExited {
		t.Fatalf("shell result = %+v", result)
	}
	h.engine.mu.Lock()
	after := h.engine.session.ExpiresAt
	effectiveAfter := h.engine.effectiveSessionExpiryLocked()
	h.engine.mu.Unlock()
	if after.Before(now.Add(29 * time.Minute)) {
		t.Fatalf("settlement overwrote a longer keepalive: %v", after.Sub(now))
	}
	if !effectiveAfter.Equal(after) {
		t.Fatalf("settled protection still active: effective=%v expires=%v", effectiveAfter, after)
	}

	// A second early exit without keepalive falls back to the settlement
	// renewal only.
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = time.Now().Add(time.Second)
	h.engine.mu.Unlock()
	settleAt := time.Now()
	result, apiErr = h.engine.Shell(context.Background(), "agent", "Psettle",
		&protocol.ShellRequest{Reference: first.Observation.ID, Command: "true"})
	if apiErr != nil || result.Outcome != OutcomeExecuted {
		t.Fatalf("second shell: %+v %v", result, apiErr)
	}
	h.engine.mu.Lock()
	fallback := h.engine.session.ExpiresAt
	effectiveFallback := h.engine.effectiveSessionExpiryLocked()
	h.engine.mu.Unlock()
	if fallback.Before(settleAt.Add(19*time.Minute + 50*time.Second)) {
		t.Fatalf("early-exit renewal = %v, want about settleAt+20min", fallback.Sub(settleAt))
	}
	if fallback.After(settleAt.Add(20*time.Minute + 10*time.Second)) {
		t.Fatalf("early-exit renewal = %v, too far past settleAt+20min", fallback.Sub(settleAt))
	}
	if !effectiveFallback.Equal(fallback) {
		t.Fatalf("protection survived settlement: effective=%v expires=%v", effectiveFallback, fallback)
	}
}

// TestShellPreDispatchFailureNeverRenews proves a work slot that fails before
// its dispatch boundary leaves the ordinary lease untouched.
func TestShellPreDispatchFailureNeverRenews(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	expires := time.Now().Add(time.Second)
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = expires
	h.engine.mu.Unlock()

	gate := &shellPreWriteGateStore{
		Store: h.store, targetP: "Ppredispatch", fail: true,
		entered: make(chan struct{}), release: make(chan struct{}),
	}
	close(gate.release)
	h.engine.persistMu.Lock()
	h.engine.store = gate
	h.engine.persistMu.Unlock()

	calls := make(chan callResult, 1)
	go func() {
		result, apiErr := h.engine.Shell(context.Background(), "agent", "Ppredispatch",
			shellRequestFor(first.Observation, "unused"))
		calls <- callResult{result: result, err: apiErr}
	}()
	awaitSignal(t, gate.entered)
	result := awaitCall(t, calls)
	if result.Outcome != OutcomeNotExecuted || result.Error == nil ||
		result.Error.Code != protocol.CodeDeviceUnavailable {
		t.Fatalf("pre-dispatch failure = %+v", result)
	}
	h.engine.mu.Lock()
	got := h.engine.session.ExpiresAt
	h.engine.mu.Unlock()
	if !got.Equal(expires) {
		t.Fatalf("pre-dispatch failure renewed the lease: got %v want %v", got, expires)
	}
}

// TestShellPostDispatchFailureRenewsOnce proves a failure after the dispatch
// boundary settles like any other terminal outcome.
func TestShellPostDispatchFailureRenewsOnce(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = time.Now().Add(time.Second)
	h.engine.mu.Unlock()

	h.device.shell.mu.Lock()
	h.device.shell.prepareErr = errors.New("synthetic prepare failure")
	h.device.shell.mu.Unlock()

	settleAt := time.Now()
	result, apiErr := h.engine.Shell(context.Background(), "agent", "Pdispatchfail",
		shellRequestFor(first.Observation, "unused"))
	if apiErr != nil {
		t.Fatalf("Shell: %v", apiErr)
	}
	if result.Outcome != OutcomeNotExecuted || result.Error == nil ||
		result.Error.Code != protocol.CodeShellStartFailed ||
		result.Shell == nil || result.Shell.Termination != terminationNotStarted {
		t.Fatalf("post-dispatch prepare failure = %+v", result)
	}
	h.engine.mu.Lock()
	got := h.engine.session.ExpiresAt
	h.engine.mu.Unlock()
	if got.Before(settleAt.Add(19*time.Minute+50*time.Second)) || got.After(settleAt.Add(20*time.Minute+10*time.Second)) {
		t.Fatalf("post-dispatch failure renewal = %v, want about settleAt+20min", got.Sub(settleAt))
	}
}

// TestShellRunnerBudgetPassesThrough proves the caller's timeout is the runner
// budget and is not silently replaced by the service default.
func TestShellRunnerBudgetPassesThrough(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.device.setShellDone(exitedDone(0, 0, false))

	result, apiErr := h.engine.Shell(context.Background(), "agent", "Pbudget",
		&protocol.ShellRequest{
			Reference: first.Observation.ID, Command: "sleep 120",
			TimeoutSeconds: 120, HasTimeoutSeconds: true,
		})
	if apiErr != nil || result.Outcome != OutcomeExecuted {
		t.Fatalf("shell = %+v %v", result, apiErr)
	}
	h.device.shell.mu.Lock()
	deadlines := append([]time.Duration(nil), h.device.shell.startDeadline...)
	h.device.shell.mu.Unlock()
	if len(deadlines) != 1 || deadlines[0] != 120*time.Second {
		t.Fatalf("runner deadline = %v, want one 120s budget", deadlines)
	}
}

// TestShellWorkDeadlineFreezesUncertainWithoutRevocation drives the work slot
// past its deadline while the original session stays live. The frozen view must
// keep the shell fact, never claim control_revoked, move the chain to the
// orphan slot and renew the lease.
func TestShellWorkDeadlineFreezesUncertainWithoutRevocation(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.cfg.ShellWorkMargin = 50 * time.Millisecond

	entered := make(chan struct{})
	var enteredOnce sync.Once
	h.device.shell.mu.Lock()
	h.device.shell.prepareHook = func() {
		enteredOnce.Do(func() { close(entered) })
		time.Sleep(300 * time.Millisecond)
	}
	h.device.shell.mu.Unlock()

	startedAt := time.Now()
	calls := make(chan callResult, 1)
	go func() {
		result, apiErr := h.engine.Shell(context.Background(), "agent", "Pdeadline",
			&protocol.ShellRequest{
				Reference: first.Observation.ID, Command: "sleep 60",
				TimeoutSeconds: 2, HasTimeoutSeconds: true,
			})
		calls <- callResult{result: result, err: apiErr}
	}()
	awaitSignal(t, entered)

	// The work deadline is T0+2s+50ms. Prepare sleeps 300ms, so the runner
	// budget (start+2s) is later than the work deadline.
	time.Sleep(time.Until(startedAt.Add(2150 * time.Millisecond)))
	h.engine.housekeeping(context.Background())

	result := awaitCall(t, calls)
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeShellUnknown || result.Phase != "work_deadline" {
		t.Fatalf("work-deadline result = %+v", result)
	}
	if result.Error.Code == protocol.CodeStopped {
		t.Fatal("work deadline was reported as a user revocation")
	}
	if result.Shell == nil || result.Shell.Termination != terminationUnknown {
		t.Fatalf("work-deadline shell view = %+v", result.Shell)
	}

	status, apiErr := h.engine.Status("agent", "Pdeadline")
	if apiErr != nil {
		t.Fatalf("Status: %v", apiErr)
	}
	if status.Outcome != OutcomeUncertain || status.Error == nil ||
		status.Error.Code != protocol.CodeShellUnknown ||
		status.Shell == nil || status.Shell.Termination != terminationUnknown {
		t.Fatalf("status(P) = %+v", status)
	}

	h.engine.mu.Lock()
	sessionState := h.engine.session.State
	expires := h.engine.session.ExpiresAt
	orphan := h.engine.shellOrphan
	live := h.engine.shell
	work := h.engine.work
	h.engine.mu.Unlock()
	if sessionState != SessionActive {
		t.Fatalf("session state = %s, want active", sessionState)
	}
	if live != nil {
		t.Fatal("work-deadline chain stayed in the live slot")
	}
	if orphan == nil || orphan.OperationID != "Pdeadline" {
		t.Fatalf("work-deadline chain did not move to the orphan slot: %+v", orphan)
	}
	if work != nil {
		t.Fatal("work position was not released")
	}
	deadline := startedAt.Add(2050 * time.Millisecond)
	if !expires.After(deadline.Add(19 * time.Minute)) {
		t.Fatalf("work-deadline settlement did not renew the lease: %v", expires.Sub(deadline))
	}
}
