package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// leaseWindowFromNow asserts one renewal filled the ordinary activity window
// and never exceeded it materially.
func assertActivityWindow(t *testing.T, renewed time.Time, label string) {
	t.Helper()
	now := time.Now()
	if renewed.Before(now.Add(19*time.Minute+50*time.Second)) ||
		renewed.After(now.Add(20*time.Minute+10*time.Second)) {
		t.Fatalf("%s lease = %v from now, want about 20min", label, renewed.Sub(now))
	}
}

func shortenLease(h *harness, remaining time.Duration) time.Time {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	h.engine.session.ExpiresAt = time.Now().Add(remaining)
	return h.engine.session.ExpiresAt
}

func sessionExpiryOf(h *harness) time.Time {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	return h.engine.session.ExpiresAt
}

// TestReadOnlyReferencesRenewTheOrdinaryWindow covers every new read-only
// renewal entry with a near-expiry lease. Each entry is separately observable:
// snap/watch do not publish, and the failing observe only reaches admission.
func TestReadOnlyReferencesRenewTheOrdinaryWindow(t *testing.T) {
	t.Run("observe admission", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		first := h.startSession()
		shortenLease(h, 2*time.Second)
		h.device.mu.Lock()
		h.device.captureErrs = true
		h.device.mu.Unlock()
		_, apiErr := h.engine.Observe(context.Background(), "agent", "Pobs",
			&protocol.ObserveRequest{Reference: first.Observation.ID})
		if apiErr != nil {
			t.Fatalf("observe: %v", apiErr)
		}
		assertActivityWindow(t, sessionExpiryOf(h), "observe admission")
	})

	t.Run("status O and P", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		first := h.startSession()
		shortenLease(h, 2*time.Second)
		if _, apiErr := h.engine.Status("agent", first.Observation.ID); apiErr != nil {
			t.Fatalf("status(O): %v", apiErr)
		}
		assertActivityWindow(t, sessionExpiryOf(h), "status(O)")
		shortenLease(h, 2*time.Second)
		result, apiErr := h.engine.Status("agent", first.OperationID)
		if apiErr != nil || result.Session == nil {
			t.Fatalf("status(P): %+v %v", result, apiErr)
		}
		expires, err := time.Parse(time.RFC3339Nano, result.Session.ExpiresAt)
		if err != nil {
			t.Fatalf("status(P) expires_at: %v", err)
		}
		assertActivityWindow(t, expires, "status(P)")
		assertActivityWindow(t, sessionExpiryOf(h), "status(P) store")
	})

	t.Run("diagnose O and P", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		first := h.startSession()
		shortenLease(h, 2*time.Second)
		if _, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{
			Reference: first.Observation.ID, HasRef: true,
		}); apiErr != nil {
			t.Fatalf("diagnose(O): %v", apiErr)
		}
		assertActivityWindow(t, sessionExpiryOf(h), "diagnose(O)")
		shortenLease(h, 2*time.Second)
		if _, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{
			Reference: first.OperationID, HasRef: true,
		}); apiErr != nil {
			t.Fatalf("diagnose(P): %v", apiErr)
		}
		assertActivityWindow(t, sessionExpiryOf(h), "diagnose(P)")
	})

	t.Run("inspect", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		first := h.startSession()
		shortenLease(h, 2*time.Second)
		if _, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
			Reference: first.Observation.ID,
		}); apiErr != nil {
			t.Fatalf("inspect: %v", apiErr)
		}
		assertActivityWindow(t, sessionExpiryOf(h), "inspect")
	})

	t.Run("snap", func(t *testing.T) {
		h, _ := imageTestHarness(t)
		first := h.startSession()
		setFakeImageSource(h, time.Now())
		shortenLease(h, 2*time.Second)
		if result, apiErr := snapCall(h, nil, "", first.Observation.ID); apiErr != nil || result.Error != nil {
			t.Fatalf("snap: %+v %v", result, apiErr)
		}
		assertActivityWindow(t, sessionExpiryOf(h), "snap")
	})

	t.Run("watch", func(t *testing.T) {
		h, _, _, ref := newWatchHarness(t)
		shortenLease(h, 2*time.Second)
		watchCall(t, h, t.Context(), "", ref, 1, 2)
		assertActivityWindow(t, sessionExpiryOf(h), "watch")
	})
}

func TestAppListAndClaimRenewTheOrdinaryWindow(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	shortenLease(h, 2*time.Second)
	if _, apiErr := h.engine.App(context.Background(), "agent", "Pmat-list",
		appListRequest(first.Observation)); apiErr != nil {
		t.Fatalf("app list: %v", apiErr)
	}
	assertActivityWindow(t, sessionExpiryOf(h), "app list")

	// Every mutating app kind and act share claimObservationLocked; exercising
	// that one-way claim proves the shared entry without dispatching a device
	// action for each kind.
	shortenLease(h, 2*time.Second)
	op := &operationState{ID: "Pmat-claim", Agent: "agent"}
	work, busy := h.engine.acquireWork(op, WorkAct)
	if busy != nil {
		t.Fatalf("acquire act work: %+v", busy)
	}
	defer h.engine.releaseWork(work)
	h.engine.mu.Lock()
	claimErr := h.engine.claimObservationLocked(op, "agent", work, h.engine.current, h.engine.session, time.Now())
	h.engine.mu.Unlock()
	if claimErr != nil {
		t.Fatalf("claim: %+v", claimErr)
	}
	assertActivityWindow(t, sessionExpiryOf(h), "claim")
}

func TestUnreferencedQueriesNeverRenewTheLease(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.startSession()
	shortenLease(h, 30*time.Second)
	before := sessionExpiryOf(h)

	if _, apiErr := h.engine.Status("agent", ""); apiErr != nil {
		t.Fatalf("status({}): %v", apiErr)
	}
	if _, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{}); apiErr != nil {
		t.Fatalf("diagnose({}): %v", apiErr)
	}
	if _, apiErr := h.engine.App(context.Background(), "agent", "Pfind",
		&protocol.AppRequest{Kind: protocol.AppKindFind}); apiErr != nil {
		t.Fatalf("app find: %v", apiErr)
	}
	if _, apiErr := h.engine.Notify("agent", "Pnotify",
		&protocol.NotifyRequest{Title: "hello", Message: "world"}); apiErr != nil {
		t.Fatalf("notify: %v", apiErr)
	}
	if got := sessionExpiryOf(h); !got.Equal(before) {
		t.Fatalf("unreferenced read moved the lease: %v -> %v", before, got)
	}
	// An unknown reference is a normal negative answer, never a renewal.
	if unknownObs, apiErr := h.engine.Status("agent", "Odoes-not-exist"); apiErr != nil ||
		unknownObs == nil || unknownObs.Error == nil ||
		unknownObs.Error.Code != protocol.CodeObservationGone || unknownObs.HTTPStatus != 409 {
		t.Fatalf("unknown status reference = %+v err=%+v, want observation_not_found/409", unknownObs, apiErr)
	} else {
		requireRecoveryCall(t, unknownObs, protocol.RecoveryCallStatusSelf(), msgStatusObsNotFound)
	}
	if _, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{
		Reference: "Pdoes-not-exist", HasRef: true,
	}); apiErr != nil {
		t.Fatalf("unknown diagnose: %v", apiErr)
	}
	if got := sessionExpiryOf(h); !got.Equal(before) {
		t.Fatalf("unknown reference moved the lease: %v -> %v", before, got)
	}
}

// TestExpiredReferenceCannotRenewAfterWaitingForTheLock proves the renewal
// decision uses the instant of the state lock, not an earlier admission fact.
func TestExpiredReferenceCannotRenewAfterWaitingForTheLock(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = time.Now().Add(-time.Second)
	expired := h.engine.session.ExpiresAt
	h.engine.mu.Unlock()

	h.engine.mu.Lock()
	renewed := h.engine.renewCurrentSessionLocked(h.engine.session, time.Now())
	h.engine.mu.Unlock()
	if renewed {
		t.Fatal("expired session was renewed")
	}
	if got := sessionExpiryOf(h); !got.Equal(expired) {
		t.Fatalf("expired reference moved the lease: %v -> %v", expired, got)
	}
	if _, apiErr := h.engine.Status("agent", first.Observation.ID); apiErr != nil {
		t.Fatalf("status on expired record: %v", apiErr)
	}
	if got := sessionExpiryOf(h); !got.Equal(expired) {
		t.Fatalf("status renewed an expired lease: %v -> %v", expired, got)
	}
}
