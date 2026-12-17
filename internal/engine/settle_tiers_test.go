package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestSettleInitialDelayDelaysFirstSample proves the initial delay runs before
// the first capture and is part of the run clock.
func TestSettleInitialDelayDelaysFirstSample(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Psettledelay")
	var firstCaptureAt time.Time
	h.device.scriptCaptures(func(f *fakeDevice, display device.Display) (device.Capture, error) {
		if firstCaptureAt.IsZero() {
			firstCaptureAt = time.Now()
		}
		return markerCapture("A")(f, display)
	})
	begin := time.Now()
	run, apiErr := h.engine.settleCapture(work.Ctx, work, session, "act", SettlePolicy{
		Enabled: true, MinSamples: 2, MaxSamples: 3,
		InitialDelay: 80 * time.Millisecond, MinDwell: 40 * time.Millisecond,
		MaxBudget: time.Second,
	})
	if apiErr != nil {
		t.Fatalf("settle failed: %v", apiErr)
	}
	if run.samples != 2 || !run.stable {
		t.Fatalf("run = %d samples stable=%v, want 2 stable", run.samples, run.stable)
	}
	if firstCaptureAt.IsZero() || firstCaptureAt.Sub(begin) < 80*time.Millisecond {
		t.Fatalf("first capture at %s after start, want the 80ms initial delay",
			firstCaptureAt.Sub(begin))
	}
	if elapsed := time.Since(begin); elapsed < 120*time.Millisecond {
		t.Fatalf("settle elapsed = %s, want delay and quiet window included", elapsed)
	}
}

// TestSettleInitialDelayStopsBeforeFirstCapture proves STOP interrupts the
// delay before any frame is read.
func TestSettleInitialDelayStopsBeforeFirstCapture(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Psettledelaystop")
	h.device.scriptCaptures(markerCapture("A"))
	probes, captures := h.device.probeCount(), h.device.captureCount()
	done := make(chan *protocol.APIError, 1)
	go func() {
		_, apiErr := h.engine.settleCapture(work.Ctx, work, session, "act", SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 3,
			InitialDelay: time.Second, MinDwell: 10 * time.Millisecond,
			MaxBudget: 2 * time.Second,
		})
		done <- apiErr
	}()
	go func() {
		time.Sleep(30 * time.Millisecond)
		_, _ = h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
			AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop",
		})
	}()
	select {
	case apiErr := <-done:
		if apiErr == nil || apiErr.Code != protocol.CodeStopped {
			t.Fatalf("settle error = %+v, want stopped", apiErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("initial delay did not stop")
	}
	if got := h.device.captureCount() - captures; got != 0 {
		t.Fatalf("captures after a stopped initial delay = %d, want 0", got)
	}
	if got := h.device.probeCount() - probes; got != 0 {
		t.Fatalf("probes after a stopped initial delay = %d, want 0", got)
	}
}

// TestSettleActionForOperation pins the fixed action classification, including
// the omitted auto_submit default of false.
func TestSettleActionForOperation(t *testing.T) {
	cases := []struct {
		name      string
		operation protocol.Operation
		want      string
	}{
		{"tap", protocol.Operation{Type: "tap"}, settleActionAct},
		{"long_press", protocol.Operation{Type: "long_press"}, settleActionAct},
		{"scroll", protocol.Operation{Type: "scroll"}, settleActionGesture},
		{"swipe", protocol.Operation{Type: "swipe"}, settleActionGesture},
		{"text_default_auto_submit", protocol.Operation{Type: "text"}, settleActionTextWrite},
		{"text_auto_submit_true", protocol.Operation{Type: "text", AutoSubmit: true, HasAutoSubmit: true}, settleActionAct},
		{"text_auto_submit_false", protocol.Operation{Type: "text", AutoSubmit: false, HasAutoSubmit: true}, settleActionTextWrite},
		{"key_enter", protocol.Operation{Type: "key", Key: "ENTER"}, settleActionAct},
		{"key_back", protocol.Operation{Type: "key", Key: "BACK"}, settleActionAct},
		{"key_home", protocol.Operation{Type: "key", Key: "HOME"}, settleActionAct},
		{"key_app_switch", protocol.Operation{Type: "key", Key: "APP_SWITCH"}, settleActionAct},
		{"key_escape", protocol.Operation{Type: "key", Key: "ESCAPE"}, settleActionAct},
		{"key_del", protocol.Operation{Type: "key", Key: "DEL"}, settleActionKeyEdit},
		{"key_tab", protocol.Operation{Type: "key", Key: "TAB"}, settleActionKeyEdit},
		{"key_dpad_up", protocol.Operation{Type: "key", Key: "DPAD_UP"}, settleActionKeyEdit},
		{"key_dpad_down", protocol.Operation{Type: "key", Key: "DPAD_DOWN"}, settleActionKeyEdit},
	}
	if got := settleActionForOperation(nil); got != settleActionAct {
		t.Fatalf("nil operation action = %q, want %q", got, settleActionAct)
	}
	for _, tc := range cases {
		operation := tc.operation
		if got := settleActionForOperation(&operation); got != tc.want {
			t.Fatalf("%s action = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestCaptureSettlePolicyFollowsWorkAction proves captureAndPublish reads the
// work's action classification, not just its phase string.
func TestCaptureSettlePolicyFollowsWorkAction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action string
		delay  time.Duration
	}{
		{name: "transition_act", action: settleActionAct, delay: 60 * time.Millisecond},
		{name: "text_write", action: settleActionTextWrite, delay: 0},
		{name: "key_edit", action: settleActionKeyEdit, delay: 0},
		{name: "gesture", action: settleActionGesture, delay: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := settleHarness(t)
			h.startSession()
			h.engine.cfg.Settle = SettlePolicies{
				Act: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
					InitialDelay: tc.delay, MaxBudget: time.Second},
				ActGesture: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
					MaxBudget: time.Second},
				ActTextWrite: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
					MaxBudget: time.Second},
				ActKeyEdit: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
					MaxBudget: time.Second},
				AppAction: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
					MaxBudget: time.Second},
			}
			work, session := h.settleWork(t, "Psettletier"+tc.action)
			work.SettleAction = tc.action
			h.device.scriptCaptures(markerCapture("A"), markerCapture("A"))
			begin := time.Now()
			public := h.publishQuality(t, work, session, "act")
			requireQuality(t, public.Quality, protocol.QualityStable, 2, protocol.QualityStopStable)
			elapsed := time.Since(begin)
			if tc.delay > 0 {
				if elapsed < tc.delay {
					t.Fatalf("elapsed = %s, want at least the %s initial delay", elapsed, tc.delay)
				}
			} else if elapsed >= 50*time.Millisecond {
				t.Fatalf("elapsed = %s, want no transition initial delay", elapsed)
			}
		})
	}
}

// TestScrollSlowCaptureStillProducesNotObserved is the reverse control of the
// budget pre-check: a 450ms frame read must not skip the second sample, which
// would degrade a real not_observed scroll into unknown.
func TestScrollSlowCaptureStillProducesNotObserved(t *testing.T) {
	h := newHarness(t)
	page := scrollPageStep(scrollPageSpecs(screenRect(), device.Rect{Top: 1000}))
	h.device.scriptCaptures(page)
	start := h.startSession()
	container := scrollContainerRef(t, h)
	h.device.scriptCaptures(slowCapture(450*time.Millisecond, page))

	result := h.actP(t, "Pslowscroll", start.Observation.ID, protocol.Operation{
		Type: "scroll", Container: &protocol.Target{UseRef: true, Ref: container},
		Direction: protocol.ScrollDirectionDown,
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s, want executed", result.Outcome)
	}
	requireEffect(t, result, protocol.EffectNotObserved)
	if result.Observation == nil || result.Observation.Quality == nil {
		t.Fatalf("scroll result lost its quality: %+v", result.Observation)
	}
	if result.Observation.Quality.State != protocol.QualityStable ||
		result.Observation.Quality.Samples != 2 {
		t.Fatalf("quality = %+v, want a stable two-frame pair under slow reads", result.Observation.Quality)
	}
}

// TestActTextWriteSettleTierSkipsTransitionDelay proves the split is wired
// through the real text path: both omitted auto_submit and explicit
// auto_submit=false skip the transition initial delay.
func TestActTextWriteSettleTierSkipsTransitionDelay(t *testing.T) {
	falseValue := false
	for _, tc := range []struct {
		name       string
		autoSubmit *bool
	}{
		{name: "omitted", autoSubmit: nil},
		{name: "explicit_false", autoSubmit: &falseValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, obsRef, inputRef := newTextFlowHarness(t, device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400})
			policies := DefaultSettlePolicies()
			policies.Act.InitialDelay = 200 * time.Millisecond
			policies.Act.MinDwell = 0
			policies.ActTextWrite.InitialDelay = 0
			policies.ActTextWrite.MinDwell = 0
			h.engine.cfg.Settle = policies
			h.device.scriptCaptures(textFlowBuild(0, device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}, "", true))
			begin := time.Now()
			result := h.actWith(t, "Ptextwritesettle", textFlowRequest(obsRef, inputRef, "value", tc.autoSubmit))
			proposalRequireExecuted(t, result)
			if elapsed := time.Since(begin); elapsed >= 200*time.Millisecond {
				t.Fatalf("text write (%s) paid the transition initial delay: %s", tc.name, elapsed)
			}
		})
	}
}

// TestTextPartialFallbackUsesTextWriteTier proves the on-the-spot partial
// fallback explicitly selects the write tier even though the logged phase stays
// "act" and the original text request had auto_submit=true.
func TestTextPartialFallbackUsesTextWriteTier(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	policies := DefaultSettlePolicies()
	policies.Act.InitialDelay = 300 * time.Millisecond
	policies.ActTextWrite.InitialDelay = 0
	h.engine.cfg.Settle = policies
	work, session := h.settleWork(t, "Ppartialtier")
	work.SettleAction = settleActionAct
	h.device.scriptCaptures(markerCapture("A"), markerCapture("A"))
	begin := time.Now()
	public, apiErr := h.engine.deliverTextPartialObservation(work, session, nil, false)
	if apiErr != nil {
		t.Fatalf("partial delivery failed: %v", apiErr)
	}
	if elapsed := time.Since(begin); elapsed >= 300*time.Millisecond {
		t.Fatalf("partial fallback paid the transition initial delay: %s", elapsed)
	}
	requireQuality(t, public.Quality, protocol.QualityStable, 2, protocol.QualityStopStable)
}

// settleAnchorFirstCapture runs settleCapture with the given anchor offset and
// returns the delay before the first capture.
func settleAnchorFirstCapture(t *testing.T, anchorAgo time.Duration, useAnchor bool, delay time.Duration) time.Duration {
	t.Helper()
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Psettleanchor")
	var first time.Time
	h.device.scriptCaptures(func(f *fakeDevice, display device.Display) (device.Capture, error) {
		if first.IsZero() {
			first = time.Now()
		}
		return markerCapture("A")(f, display)
	})
	if useAnchor {
		work.SettleAnchor = time.Now().Add(-anchorAgo)
	}
	begin := time.Now()
	if _, apiErr := h.engine.settleCapture(work.Ctx, work, session, "act", SettlePolicy{
		Enabled: true, MinSamples: 2, MaxSamples: 3, InitialDelay: delay,
		MinDwell: 10 * time.Millisecond, MaxBudget: 2 * time.Second,
	}); apiErr != nil {
		t.Fatalf("settle failed: %v", apiErr)
	}
	return first.Sub(begin)
}

func TestSettleAnchorDeductsElapsedDelay(t *testing.T) {
	got := settleAnchorFirstCapture(t, 100*time.Millisecond, true, 200*time.Millisecond)
	if got < 80*time.Millisecond || got > 180*time.Millisecond {
		t.Fatalf("first capture after %s, want about the 100ms remainder", got)
	}
}

func TestSettleAnchorExhaustedDelayWaitsNothing(t *testing.T) {
	got := settleAnchorFirstCapture(t, 500*time.Millisecond, true, 200*time.Millisecond)
	if got > 100*time.Millisecond {
		t.Fatalf("first capture after %s, want no extra wait", got)
	}
}

func TestSettleAnchorUnsetOrNilWorkWaitsFullDelay(t *testing.T) {
	if got := settleAnchorFirstCapture(t, 0, false, 150*time.Millisecond); got < 150*time.Millisecond {
		t.Fatalf("unset anchor waited %s, want full 150ms", got)
	}
	now := time.Now()
	if got := settleInitialWait(SettlePolicy{InitialDelay: 150 * time.Millisecond}, nil, now); got != 150*time.Millisecond {
		t.Fatalf("nil work wait = %s, want full 150ms", got)
	}
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Psettleanchornil")
	if _, apiErr := h.engine.settleCapture(work.Ctx, nil, session, "act", SettlePolicy{
		Enabled: true, MinSamples: 2, MaxSamples: 3, InitialDelay: 150 * time.Millisecond,
		MinDwell: 10 * time.Millisecond, MaxBudget: 2 * time.Second,
	}); apiErr == nil || apiErr.Code != protocol.CodeStopped {
		t.Fatalf("nil work settle error = %+v, want stopped", apiErr)
	}
}

type actAnchorDevice struct {
	*fakeDevice
	mu               sync.Mutex
	probeDelay       time.Duration
	tapDone          time.Time
	firstPostCapture time.Time
}

func (d *actAnchorDevice) Tap(ctx context.Context, displayID, x, y int) (device.DispatchReceipt, error) {
	receipt, err := d.fakeDevice.Tap(ctx, displayID, x, y)
	d.mu.Lock()
	d.tapDone = time.Now()
	d.mu.Unlock()
	return receipt, err
}

func (d *actAnchorDevice) ProbeDisplay(ctx context.Context, target device.DisplayTarget) (device.DisplayState, error) {
	d.mu.Lock()
	afterTap := !d.tapDone.IsZero()
	delay := d.probeDelay
	d.mu.Unlock()
	if afterTap && delay > 0 {
		time.Sleep(delay)
	}
	return d.fakeDevice.ProbeDisplay(ctx, target)
}

func (d *actAnchorDevice) Capture(ctx context.Context, display device.Display) (device.Capture, error) {
	d.mu.Lock()
	if !d.tapDone.IsZero() && d.firstPostCapture.IsZero() {
		d.firstPostCapture = time.Now()
	}
	d.mu.Unlock()
	return d.fakeDevice.Capture(ctx, display)
}

// TestSettleAnchorDeductsPostProbeInAct proves Act records SettleAnchor after
// dispatch confirmation so post_probe duration is deducted from InitialDelay.
func TestSettleAnchorDeductsPostProbeInAct(t *testing.T) {
	h := newHarness(t)
	h.engine.cfg.Settle.Act = SettlePolicy{
		Enabled: true, MinSamples: 2, MaxSamples: 3,
		InitialDelay: 200 * time.Millisecond, MinDwell: 0, MaxBudget: 2 * time.Second,
	}
	dev := &actAnchorDevice{fakeDevice: h.device, probeDelay: 120 * time.Millisecond}
	h.engine.dev = dev
	start := h.startSession()
	result := h.actP(t, "Pactanchor", start.Observation.ID, tapButtonRequest(t, h, start.Observation.ID).Operation)
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("act outcome = %s, want executed", result.Outcome)
	}
	dev.mu.Lock()
	elapsed := dev.firstPostCapture.Sub(dev.tapDone)
	dev.mu.Unlock()
	if elapsed < 180*time.Millisecond || elapsed >= 290*time.Millisecond {
		t.Fatalf("first capture after tap = %s (probe 120ms, InitialDelay 200ms), want deducted remainder", elapsed)
	}
}

type partialAnchorDevice struct {
	*textEvDevice
	mu              sync.Mutex
	writeDone       bool
	submitStartedAt time.Time
	firstSettleAt   time.Time
	submitDelay     time.Duration
}

func (d *partialAnchorDevice) SetTextOnDisplay(ctx context.Context, target device.TextTarget, text string) (device.TextResult, error) {
	res, err := d.textEvDevice.SetTextOnDisplay(ctx, target, text)
	d.mu.Lock()
	d.writeDone = true
	d.mu.Unlock()
	return res, err
}

func (d *partialAnchorDevice) Foreground(ctx context.Context, displayID int) (device.Foreground, error) {
	d.mu.Lock()
	afterWrite := d.writeDone
	delay := d.submitDelay
	if afterWrite && d.submitStartedAt.IsZero() {
		d.submitStartedAt = time.Now()
	}
	d.mu.Unlock()
	if afterWrite {
		time.Sleep(delay)
		return device.Foreground{}, errors.New("submit context lost")
	}
	return d.textEvDevice.Foreground(ctx, displayID)
}

func (d *partialAnchorDevice) Capture(ctx context.Context, display device.Display) (device.Capture, error) {
	d.mu.Lock()
	if !d.submitStartedAt.IsZero() && d.firstSettleAt.IsZero() {
		d.firstSettleAt = time.Now()
	}
	d.mu.Unlock()
	return d.textEvDevice.Capture(ctx, display)
}

// TestSettleAnchorPartialKeepsWriteAnchor proves OutcomePartial keeps the
// commitTextWrite anchor across failed submission so the fallback settle deducts
// time already spent in the submit stage.
func TestSettleAnchorPartialKeepsWriteAnchor(t *testing.T) {
	bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	h, baseDev, obsRef, ref := newTextEvidenceHarness(t, bounds)
	policies := DefaultSettlePolicies()
	policies.Act.InitialDelay = 500 * time.Millisecond
	policies.ActTextWrite.InitialDelay = 200 * time.Millisecond
	policies.ActTextWrite.MinDwell = 0
	h.engine.cfg.Settle = policies
	h.device.scriptCaptures(
		textFlowBuild(0, bounds, "", false),
		textFlowBuild(0, bounds, "", true),
	)
	baseDev.setSteps = []textSetStep{{result: exactText("hello")}}
	dev := &partialAnchorDevice{textEvDevice: baseDev, submitDelay: 120 * time.Millisecond}
	h.engine.dev = dev

	trueValue := true
	result := h.actWith(t, "Ppartialanchor", textFlowRequest(obsRef, ref, "hello", &trueValue))
	if result.Outcome != OutcomePartial {
		t.Fatalf("outcome = %s, want partial", result.Outcome)
	}
	dev.mu.Lock()
	elapsed := dev.firstSettleAt.Sub(dev.submitStartedAt)
	dev.mu.Unlock()
	if elapsed < 180*time.Millisecond || elapsed >= 290*time.Millisecond {
		t.Fatalf("partial fallback first capture after write = %s (submit 120ms, InitialDelay 200ms), want deducted remainder", elapsed)
	}
}

func TestSettleAnchorStopInterruptsRemainder(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Psettleanchorstop")
	h.device.scriptCaptures(markerCapture("A"))
	work.SettleAnchor = time.Now()
	done := make(chan *protocol.APIError, 1)
	go func() {
		_, apiErr := h.engine.settleCapture(work.Ctx, work, session, "act", SettlePolicy{
			Enabled: true, MinSamples: 2, MaxSamples: 3, InitialDelay: time.Second,
			MinDwell: 10 * time.Millisecond, MaxBudget: 2 * time.Second,
		})
		done <- apiErr
	}()
	time.Sleep(30 * time.Millisecond)
	_, _ = h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
		AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop",
	})
	select {
	case apiErr := <-done:
		if apiErr == nil || apiErr.Code != protocol.CodeStopped {
			t.Fatalf("settle error = %+v, want stopped", apiErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("anchored delay did not stop")
	}
}
