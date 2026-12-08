package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestShellAdmissionGapRejectsExpiredLease pins the original-session recheck
// that runs in the same critical section that installs the temporary shell
// protection. A lease that expires between reference resolution and work
// admission must be rejected; the protection must never revive it.
func TestShellAdmissionGapRejectsExpiredLease(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	session, apiErr := h.engine.shellAdmissionLocked("agent", first.Observation.ID)
	if apiErr != nil {
		t.Fatalf("shell admission: %v", apiErr)
	}
	// Simulate the gap: the lease expires after the reference was resolved and
	// before the work position is taken.
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = time.Now().Add(-time.Second)
	h.engine.mu.Unlock()

	work, busy := h.engine.acquireShellWork(&operationState{ID: "Pgap", Agent: "agent"},
		5*time.Second, session)
	if work != nil || busy == nil || busy.Code != protocol.CodeSessionExpired {
		t.Fatalf("expired admission gap = work=%+v error=%+v, want session_expired", work, busy)
	}
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if h.engine.work != nil {
		t.Fatal("expired admission installed a work position")
	}
	if h.engine.effectiveSessionExpiryLocked().After(time.Now()) {
		t.Fatal("temporary protection revived a session whose lease had already ended")
	}
}

// TestShellLateReceiptSettlesAtWorkDeadline drives one dispatched command past
// its work deadline and delivers the runner receipt only after that instant.
// The clock never runs, so the receipt handler wins the state lock; both orders
// must settle at the same work deadline and fill the ordinary activity window.
func TestShellLateReceiptSettlesAtWorkDeadline(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.cfg.ShellWorkMargin = 50 * time.Millisecond
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = time.Now().Add(200 * time.Millisecond)
	h.engine.mu.Unlock()

	settleAfter := time.Now().Add(1200 * time.Millisecond)
	h.device.shell.mu.Lock()
	h.device.shell.inspectHook = func(call int) {
		h.device.shell.mu.Lock()
		if call >= 2 {
			h.device.shell.hasDone = true
			h.device.shell.done = exitedDone(0, 0, false)
		}
		h.device.shell.mu.Unlock()
		if call >= 2 {
			// Return the receipt after the work deadline, before any clock tick.
			time.Sleep(time.Until(settleAfter))
		}
	}
	h.device.shell.mu.Unlock()

	result, apiErr := h.engine.Shell(context.Background(), "agent", "Plate-receipt",
		&protocol.ShellRequest{
			Reference: first.Observation.ID, Command: "sleep 1",
			TimeoutSeconds: 1, HasTimeoutSeconds: true,
		})
	if apiErr != nil || result == nil || result.Outcome != OutcomeExecuted ||
		result.Shell == nil || result.Shell.Termination != terminationExited {
		t.Fatalf("late receipt result = %+v error=%v", result, apiErr)
	}
	h.engine.mu.Lock()
	expires := h.engine.session.ExpiresAt
	selects := h.engine.session.State
	h.engine.mu.Unlock()
	if selects != SessionActive {
		t.Fatalf("late receipt revoked the session: %s", selects)
	}
	// The settlement instant is the work deadline (about now+1.05s), not the
	// late lock acquisition; the lease must be deadline+20min.
	now := time.Now()
	if expires.Before(now.Add(19*time.Minute)) || expires.After(now.Add(20*time.Minute+5*time.Second)) {
		t.Fatalf("late receipt settlement = %v from now, want about 20min", expires.Sub(now))
	}
}

// TestShellSettlementUsesLockTime proves an early exit before the work deadline
// settles at the lock instant and never borrows a later deadline.
func TestShellSettlementUsesLockTime(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = time.Now().Add(time.Second)
	h.engine.mu.Unlock()
	h.device.setShellDone(exitedDone(0, 0, false))
	settledAfter := time.Now()
	result, apiErr := h.engine.Shell(context.Background(), "agent", "Pearly",
		shellRequestFor(first.Observation, "true"))
	if apiErr != nil || result.Outcome != OutcomeExecuted {
		t.Fatalf("early shell = %+v %v", result, apiErr)
	}
	h.engine.mu.Lock()
	expires := h.engine.session.ExpiresAt
	h.engine.mu.Unlock()
	if expires.Before(settledAfter.Add(19*time.Minute)) ||
		expires.After(time.Now().Add(20*time.Minute+5*time.Second)) {
		t.Fatalf("early settlement = %v, want about lock+20min", expires.Sub(settledAfter))
	}
}

// TestObservationDeadlineUsesThePublicationRenewal proves one publication
// commit computes the renewed ordinary lease first and then caps the new O's
// fifteen-minute input window with it. An explicit keepalive that runs after
// observe admission but before publication must not cap the new O, and it must
// never rewrite an already published O.
func TestObservationDeadlineUsesThePublicationRenewal(t *testing.T) {
	h := newHarnessWithClock(t, false)
	first := h.startSession()
	h.engine.mu.Lock()
	oldUntil := h.engine.observations[first.Observation.ID].ActionableUntil
	h.engine.session.ExpiresAt = time.Now().Add(2 * time.Second)
	h.engine.mu.Unlock()

	base := h.engine.projector
	var keepaliveErr *protocol.APIError
	h.engine.projector = &hookedProjector{Projector: base, build: func(c *device.Capture) (*Projection, error) {
		// Admission renewal has happened; this explicit reset shortens the
		// ordinary lease before the publication commit.
		_, keepaliveErr = h.engine.Keepalive("agent", "Pka-hook", &protocol.KeepaliveRequest{
			Reference: first.OperationID, DurationMinutes: 5, HasDurationMinutes: true,
		})
		return base.Build(c)
	}}
	before := time.Now()
	result, apiErr := h.engine.Observe(context.Background(), "agent", "Pdeadline",
		&protocol.ObserveRequest{Reference: first.Observation.ID})
	if apiErr != nil || result.Observation == nil || result.Observation.ID == "" {
		t.Fatalf("observe: %+v %v", result, apiErr)
	}
	if keepaliveErr != nil {
		t.Fatalf("keepalive during publication: %v", keepaliveErr)
	}

	h.engine.mu.Lock()
	newObs := h.engine.observations[result.Observation.ID]
	oldObs := h.engine.observations[first.Observation.ID]
	expires := h.engine.session.ExpiresAt
	h.engine.mu.Unlock()
	if newObs == nil || oldObs == nil {
		t.Fatal("published observation missing")
	}
	until := newObs.ActionableUntil
	if until.Before(before.Add(14*time.Minute+50*time.Second)) ||
		until.After(before.Add(15*time.Minute+10*time.Second)) {
		t.Fatalf("new O deadline = %v from read, want fifteen minutes", until.Sub(before))
	}
	if !until.Before(expires) {
		t.Fatalf("new O deadline %v exceeds the publishing lease %v", until, expires)
	}
	assertActivityWindow(t, expires, "publication")
	if !oldObs.ActionableUntil.Equal(oldUntil) {
		t.Fatalf("already published O deadline changed: %v -> %v", oldUntil, oldObs.ActionableUntil)
	}
}

// offsetBeat sends one control sync with an optional UTC offset sample.
func offsetBeat(h *harness, instance string, offset *int, stop *protocol.AppStopPending) (*protocol.AppSyncResponse, *protocol.APIError) {
	power, keyguard := true, false
	req := &protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: instance,
		AppVersion: "test", SelectedMode: "virtual", ModeGeneration: h.modeGen,
		ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true,
		PowerInteractive: &power, KeyguardLocked: &keyguard,
		PrimaryDisplay: &protocol.AppDisplay{DisplayID: 0, Width: 1080, Height: 2400,
			Density: 420, Rotation: 0, Generation: h.modeGen},
		StopPending: stop,
	}
	if offset != nil {
		req.UTCOffsetMinutes, req.HasUTCOffset = *offset, true
	}
	return h.engine.SyncApp(context.Background(), req)
}

func intPtrValue(v int) *int { return &v }

func cachedOffset(h *harness) (int, bool) {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	return h.engine.utcOffsetMinutes, h.engine.utcOffsetValid
}

// TestIdleControlBeatAcceptsOneOffsetSamplePerFiveMinutes covers the server
// side of the calibration handshake: only a handshaked, idle beat inside the
// interval stores a legal sample, and every failed gate keeps the cached value.
func TestIdleControlBeatAcceptsOneOffsetSamplePerFiveMinutes(t *testing.T) {
	h := newHarnessWithClock(t, false)
	// Simulate a fresh service process: no handshaked App yet.
	h.engine.mu.Lock()
	h.engine.app = appState{}
	h.engine.mu.Unlock()

	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(480), nil); apiErr != nil {
		t.Fatalf("first beat: %v", apiErr)
	}
	if _, valid := cachedOffset(h); valid {
		t.Fatal("first unhandshaked beat was accepted")
	}
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(480), nil); apiErr != nil {
		t.Fatalf("second beat: %v", apiErr)
	}
	if minutes, valid := cachedOffset(h); !valid || minutes != 480 {
		t.Fatalf("first idle sample = %d valid=%v", minutes, valid)
	}
	// A second sample inside the same five-minute window is ignored.
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(330), nil); apiErr != nil {
		t.Fatalf("interval beat: %v", apiErr)
	}
	if minutes, _ := cachedOffset(h); minutes != 480 {
		t.Fatalf("interval beat replaced the offset: %d", minutes)
	}
	// Age the accepted instant; the next legal sample wins.
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(330), nil); apiErr != nil {
		t.Fatalf("aged beat: %v", apiErr)
	}
	if minutes, valid := cachedOffset(h); !valid || minutes != 330 {
		t.Fatalf("aged sample = %d valid=%v", minutes, valid)
	}
	// Explicit zero is UTC and distinct from an omitted member.
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(0), nil); apiErr != nil {
		t.Fatalf("zero beat: %v", apiErr)
	}
	if minutes, valid := cachedOffset(h); !valid || minutes != 0 {
		t.Fatalf("explicit zero = %d valid=%v", minutes, valid)
	}
}

// TestOffsetSampleIsIgnoredWhileBusyOrStopped proves the idle gate and the
// legal-integer range gate drop the sample without rejecting the beat.
func TestOffsetSampleIsIgnoredWhileBusyOrStopped(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Time{}
	h.engine.mu.Unlock()

	// An active session is not idle.
	first := h.startSession()
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(480), nil); apiErr != nil {
		t.Fatalf("active-session beat: %v", apiErr)
	}
	if _, valid := cachedOffset(h); valid {
		t.Fatal("active session accepted a sample")
	}

	// A current work position is not idle, even without a session.
	h.engine.mu.Lock()
	h.engine.session.State = SessionEnded
	h.engine.session = nil
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	op := &operationState{ID: "Pbusy", Agent: "agent"}
	work, busy := h.engine.acquireWork(op, WorkObserve)
	if busy != nil {
		t.Fatalf("acquire work: %+v", busy)
	}
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(480), nil); apiErr != nil {
		t.Fatalf("busy beat: %v", apiErr)
	}
	if _, valid := cachedOffset(h); valid {
		t.Fatal("busy service accepted a sample")
	}
	h.engine.releaseWork(work)
	// Once the work ends, the next eligible beat may accept.
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(480), nil); apiErr != nil {
		t.Fatalf("idle-after-work beat: %v", apiErr)
	}
	if minutes, valid := cachedOffset(h); !valid || minutes != 480 {
		t.Fatalf("idle-after-work sample = %d valid=%v", minutes, valid)
	}
	_ = first

	// A beat that carries STOP is not idle.
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	stop := &protocol.AppStopPending{Seq: 1, Reason: "user"}
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(330), stop); apiErr != nil {
		t.Fatalf("stop beat: %v", apiErr)
	}
	if minutes, _ := cachedOffset(h); minutes != 480 {
		t.Fatalf("stop beat replaced the offset: %d", minutes)
	}

	// A legal integer outside the documented range is ignored, never rejected.
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(1081), nil); apiErr != nil {
		t.Fatalf("out-of-range beat was rejected: %v", apiErr)
	}
	if minutes, _ := cachedOffset(h); minutes != 480 {
		t.Fatalf("out-of-range sample replaced the offset: %d", minutes)
	}
}

// TestOffsetSampleRequiresTheSameHandshakedAppInstance proves an App instance
// change drops the sample on the switching beat and the next beat of the new
// instance is eligible again.
func TestOffsetSampleRequiresTheSameHandshakedAppInstance(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	other := "33333333-3333-4333-8333-333333333333"
	if _, apiErr := offsetBeat(h, other, intPtrValue(480), nil); apiErr != nil {
		t.Fatalf("instance-change beat: %v", apiErr)
	}
	if _, valid := cachedOffset(h); valid {
		t.Fatal("switching beat accepted a sample")
	}
	h.engine.mu.Lock()
	h.engine.utcOffsetAcceptedAt = time.Now().Add(-5 * time.Minute)
	h.engine.mu.Unlock()
	if _, apiErr := offsetBeat(h, other, intPtrValue(480), nil); apiErr != nil {
		t.Fatalf("new-instance beat: %v", apiErr)
	}
	if minutes, valid := cachedOffset(h); !valid || minutes != 480 {
		t.Fatalf("new-instance sample = %d valid=%v", minutes, valid)
	}
}

// TestPublicTimestampsUseTheCachedOffset covers the projection helper directly:
// absolute instants keep their value, the rendered offset is the cached one,
// and a negative offset crosses the date boundary.
func TestPublicTimestampsUseTheCachedOffset(t *testing.T) {
	h := newHarnessWithClock(t, false)
	instant := time.Date(2026, 12, 8, 0, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		offset int
		want   string
	}{
		{330, "2026-12-08T06:00:00+05:30"},
		{-300, "2026-12-07T19:30:00-05:00"},
		{0, "2026-12-08T00:30:00Z"},
	} {
		h.engine.mu.Lock()
		h.engine.utcOffsetMinutes, h.engine.utcOffsetValid = tc.offset, true
		got := h.engine.publicTimeLocked(instant)
		h.engine.mu.Unlock()
		if got != tc.want {
			t.Fatalf("offset %d = %q, want %q", tc.offset, got, tc.want)
		}
		parsed, err := time.Parse(time.RFC3339Nano, got)
		if err != nil || !parsed.Equal(instant) {
			t.Fatalf("offset %d lost the absolute instant: %v", tc.offset, err)
		}
	}
	h.engine.mu.Lock()
	h.engine.utcOffsetValid = false
	got := h.engine.publicTimeLocked(instant)
	h.engine.mu.Unlock()
	if got != "2026-12-08T00:30:00Z" {
		t.Fatalf("uncalibrated projection = %q", got)
	}
}

// TestSampledOffsetFormatsPublicSessionAndObservation proves an accepted
// sample reaches the ordinary public projections without changing the private
// control projection.
func TestSampledOffsetFormatsPublicSessionAndObservation(t *testing.T) {
	h := newHarnessWithClock(t, false)
	h.engine.mu.Lock()
	h.engine.app.InstanceID = ""
	h.engine.app.ContractMatched = false
	h.engine.mu.Unlock()
	if _, apiErr := offsetBeat(h, h.appInstance, nil, nil); apiErr != nil {
		t.Fatalf("handshake beat: %v", apiErr)
	}
	if _, apiErr := offsetBeat(h, h.appInstance, intPtrValue(330), nil); apiErr != nil {
		t.Fatalf("sample beat: %v", apiErr)
	}
	if minutes, valid := cachedOffset(h); !valid || minutes != 330 {
		t.Fatalf("sample not cached: %d %v", minutes, valid)
	}
	h.reportDisplayAfter(20 * time.Millisecond)
	result, apiErr := h.engine.Start(context.Background(), "agent", "Poffset-start")
	if apiErr != nil || result.Session == nil || result.Observation == nil {
		t.Fatalf("start: %+v %v", result, apiErr)
	}
	for _, value := range []string{result.Session.StartedAt, result.Session.ExpiresAt,
		result.Observation.CapturedAt, result.Observation.ActionableUntil} {
		parsed, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			t.Fatalf("public timestamp %q: %v", value, err)
		}
		_, offset := parsed.Zone()
		if offset != 330*60 {
			t.Fatalf("public timestamp %q offset = %d, want +05:30", value, offset)
		}
	}
	// Image metadata keeps its whole-second precision but uses the offset.
	h.engine.mu.Lock()
	imageTime := time.Date(2026, 12, 8, 0, 30, 0, 0, time.UTC)
	imageStamp := h.engine.publicTimeSecondsLocked(imageTime)
	h.engine.mu.Unlock()
	if imageStamp != "2026-12-08T06:00:00+05:30" {
		t.Fatalf("image timestamp = %q", imageStamp)
	}
	// The control projection keeps its existing UTC convention.
	response, apiErr := offsetBeat(h, h.appInstance, nil, nil)
	if apiErr != nil || response.Control.Session == nil {
		t.Fatalf("control sync: %+v %v", response, apiErr)
	}
	if _, offset := mustParseOffset(t, response.Control.Session.ExpiresAt).Zone(); offset != 0 {
		t.Fatalf("control projection moved off UTC: %+v", response.Control.Session)
	}
}

func mustParseOffset(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("parse %q: %v", value, err)
	}
	return parsed
}
