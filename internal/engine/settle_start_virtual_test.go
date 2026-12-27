package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestDefaultSettleStartVirtualAndOpenAppCalibration pins the calibrated
// defaults: the main-screen start keeps 300ms, a new virtual display uses
// 100ms, and open_app consumes its transition through a 150ms initial delay.
func TestDefaultSettleStartVirtualAndOpenAppCalibration(t *testing.T) {
	policies := DefaultSettlePolicies()
	if policies.Start.MinDwell != 300*time.Millisecond ||
		policies.Start.MinSamples != 2 || policies.Start.MaxSamples != 4 ||
		policies.Start.MaxBudget != 1500*time.Millisecond {
		t.Fatalf("start policy=%+v", policies.Start)
	}
	if !policies.StartVirtual.Enabled || policies.StartVirtual.MinDwell != 100*time.Millisecond ||
		policies.StartVirtual.MinSamples != 2 || policies.StartVirtual.MaxSamples != 4 ||
		policies.StartVirtual.MaxBudget != 1500*time.Millisecond ||
		policies.StartVirtual.InitialDelay != 0 {
		t.Fatalf("start_virtual policy=%+v", policies.StartVirtual)
	}
	if !policies.OpenApp.Enabled || policies.OpenApp.InitialDelay != 150*time.Millisecond ||
		policies.OpenApp.MinDwell != 300*time.Millisecond ||
		policies.OpenApp.MinSamples != 2 || policies.OpenApp.MaxSamples != 5 ||
		policies.OpenApp.MaxBudget != 4500*time.Millisecond ||
		policies.OpenApp.SparseMaxWait != 2800*time.Millisecond ||
		policies.OpenApp.SparsePollInterval != 400*time.Millisecond ||
		policies.OpenApp.SparseMaxSamples != 7 {
		t.Fatalf("open_app policy=%+v", policies.OpenApp)
	}
	if err := policies.Validate(); err != nil {
		t.Fatalf("defaults rejected: %v", err)
	}
}

// TestSettlePolicySplitsStartBySessionMode pins the virtual/primary split and
// the zero-value fallback.
func TestSettlePolicySplitsStartBySessionMode(t *testing.T) {
	h := newHarness(t)
	policies := DefaultSettlePolicies()
	h.engine.cfg.Settle = policies
	virtual := &sessionState{Mode: "virtual"}
	primary := &sessionState{Mode: "primary"}
	if got := h.engine.settlePolicyForSession("start", &workState{}, virtual, nil); got != policies.StartVirtual {
		t.Fatalf("virtual start policy=%+v", got)
	}
	if got := h.engine.settlePolicyForSession("start", &workState{}, primary, nil); got != policies.Start {
		t.Fatalf("primary start policy=%+v", got)
	}
	if got := h.engine.settlePolicyForSession("start", &workState{}, nil, nil); got != policies.Start {
		t.Fatalf("nil session policy=%+v", got)
	}
	open := &sessionState{Mode: "virtual"}
	if got := h.engine.settlePolicyForSession("open_app", &workState{}, open, nil); got != policies.OpenApp {
		t.Fatalf("open_app policy=%+v", got)
	}

	disabled := policies
	disabled.StartVirtual = SettlePolicy{}
	h.engine.cfg.Settle = disabled
	if got := h.engine.settlePolicyForSession("start", &workState{}, virtual, nil); got != disabled.Start {
		t.Fatalf("disabled start_virtual must fall back to Start, got %+v", got)
	}

	explicit := SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
		MinDwell: 5 * time.Millisecond, MaxBudget: time.Second}
	h.engine.cfg.Settle = policies
	if got := h.engine.settlePolicyForSession("start", &workState{}, virtual, &explicit); got != explicit {
		t.Fatalf("explicit policy was overridden: %+v", got)
	}
}

// TestVirtualStartUsesStartVirtualTier proves the first observation of a
// virtual session selects the lighter tier end to end.
func TestVirtualStartUsesStartVirtualTier(t *testing.T) {
	h := newHarness(t)
	h.engine.cfg.Settle = SettlePolicies{
		Start: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
			MinDwell: 900 * time.Millisecond, MaxBudget: 1500 * time.Millisecond},
		StartVirtual: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 2,
			MinDwell: 20 * time.Millisecond, MaxBudget: time.Second},
	}
	begin := time.Now()
	h.startSession()
	if elapsed := time.Since(begin); elapsed > 700*time.Millisecond {
		t.Fatalf("virtual start took %s; the primary Start tier was used", elapsed)
	}
}

// settleAnchorObservedAt blocks one verification step and returns the current
// work anchor observed while it is blocked.
type settleAnchorObservedAt struct {
	observed chan time.Time
	release  chan struct{}
	once     sync.Once
}

func (s *settleAnchorObservedAt) block(h *harness) {
	s.once.Do(func() { close(s.observed) })
	<-s.release
}

func readCurrentSettleAnchor(h *harness) time.Time {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if h.engine.work == nil {
		return time.Time{}
	}
	return h.engine.work.SettleAnchor
}

// TestOpenAppLaunchRecordsSettleAnchor proves the anchor is written after the
// accepted launch and before task verification: the verification hook sees a
// non-zero anchor while it is still blocked.
func TestOpenAppLaunchRecordsSettleAnchor(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.engine.cfg.Settle.OpenApp = SettlePolicy{Enabled: true, MinSamples: 2,
		MaxSamples: 2, InitialDelay: 150 * time.Millisecond,
		MinDwell: 50 * time.Millisecond, MaxBudget: time.Second}
	h.device.launchTask = &device.Task{TaskID: 77, Package: "com.example.app"}
	marker := &settleAnchorObservedAt{observed: make(chan time.Time, 1), release: make(chan struct{})}
	h.device.taskListHook = func() {
		h.device.mu.Lock()
		launched := h.device.launchCalls > 0
		h.device.mu.Unlock()
		if !launched {
			return
		}
		marker.block(h)
	}
	done := make(chan *protocol.APIError, 1)
	go func() {
		_, apiErr := h.engine.App(context.Background(), "agent", "Papp",
			appOpenRequest(first.Observation, "com.example.app"))
		done <- apiErr
	}()
	select {
	case <-marker.observed:
	case <-time.After(3 * time.Second):
		t.Fatal("launch verification was never reached")
	}
	anchor := readCurrentSettleAnchor(h)
	close(marker.release)
	if apiErr := <-done; apiErr != nil {
		t.Fatalf("app open: %+v", apiErr)
	}
	if anchor.IsZero() {
		t.Fatal("app.open did not record SettleAnchor before verification")
	}
	if time.Since(anchor) > 3*time.Second {
		t.Fatalf("anchor is stale: %v", anchor)
	}
}

// TestOpenAppReuseRecordsSettleAnchor proves the reuse (focus) branch records
// the anchor before the foreground verification.
func TestOpenAppReuseRecordsSettleAnchor(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.engine.cfg.Settle.OpenApp = SettlePolicy{Enabled: true, MinSamples: 2,
		MaxSamples: 2, InitialDelay: 150 * time.Millisecond,
		MinDwell: 50 * time.Millisecond, MaxBudget: time.Second}
	h.device.tasks = []device.Task{{
		TaskID: 55, Package: "com.example.app", DisplayID: 12,
	}}
	h.device.foreground = &device.Foreground{
		State: device.ForegroundPresent, Package: "com.example.app", TaskID: intPtr(55),
	}
	marker := &settleAnchorObservedAt{observed: make(chan time.Time, 1), release: make(chan struct{})}
	h.device.foregroundHook = func() {
		h.device.mu.Lock()
		focused := len(h.device.focusCalls) > 0
		h.device.mu.Unlock()
		if !focused {
			return
		}
		marker.block(h)
	}
	done := make(chan *protocol.APIError, 1)
	var result *protocol.Result
	go func() {
		var apiErr *protocol.APIError
		result, apiErr = h.engine.App(context.Background(), "agent", "Papp",
			appOpenRequest(first.Observation, "com.example.app"))
		done <- apiErr
	}()
	select {
	case <-marker.observed:
	case <-time.After(3 * time.Second):
		t.Fatal("foreground verification was never reached")
	}
	anchor := readCurrentSettleAnchor(h)
	close(marker.release)
	if apiErr := <-done; apiErr != nil {
		t.Fatalf("app open reuse: %+v", apiErr)
	}
	if anchor.IsZero() {
		t.Fatal("app.open reuse did not record SettleAnchor before verification")
	}
	if result == nil || result.App == nil || result.App.Reused == nil || !*result.App.Reused {
		t.Fatalf("reuse result=%+v", result)
	}
}

// startPrimarySession makes the harness report primary mode and starts one
// primary session without the virtual-display create callback.
func startPrimarySession(t *testing.T, h *harness) *protocol.Result {
	t.Helper()
	h.syncPrimary()
	result, apiErr := h.engine.Start(context.Background(), "agent", "Pprimary")
	if apiErr != nil {
		t.Fatalf("primary start rejected: %+v", apiErr)
	}
	if result.Outcome != OutcomeExecuted || result.Observation == nil {
		t.Fatalf("primary start result=%+v", result)
	}
	return result
}

// TestOpenAppPrimaryLaunchRecordsSettleAnchor covers the primary launch branch.
func TestOpenAppPrimaryLaunchRecordsSettleAnchor(t *testing.T) {
	h := newHarness(t)
	first := startPrimarySession(t, h)
	h.engine.cfg.Settle.OpenApp = SettlePolicy{Enabled: true, MinSamples: 2,
		MaxSamples: 2, InitialDelay: 150 * time.Millisecond,
		MinDwell: 50 * time.Millisecond, MaxBudget: time.Second}
	h.device.launchTask = &device.Task{TaskID: 88, Package: "com.example.app"}
	marker := &settleAnchorObservedAt{observed: make(chan time.Time, 1), release: make(chan struct{})}
	h.device.taskListHook = func() {
		h.device.mu.Lock()
		launched := h.device.launchCalls > 0
		h.device.mu.Unlock()
		if launched {
			marker.block(h)
		}
	}
	done := make(chan *protocol.APIError, 1)
	go func() {
		_, apiErr := h.engine.App(context.Background(), "agent", "Pprimaryopen",
			appOpenRequest(first.Observation, "com.example.app"))
		done <- apiErr
	}()
	select {
	case <-marker.observed:
	case <-time.After(3 * time.Second):
		t.Fatal("primary launch verification was never reached")
	}
	anchor := readCurrentSettleAnchor(h)
	close(marker.release)
	if apiErr := <-done; apiErr != nil {
		t.Fatalf("primary app open: %+v", apiErr)
	}
	if anchor.IsZero() {
		t.Fatal("primary app.open did not record SettleAnchor before verification")
	}
}

// TestOpenAppPrimaryReuseRecordsSettleAnchor covers the primary focus branch.
func TestOpenAppPrimaryReuseRecordsSettleAnchor(t *testing.T) {
	h := newHarness(t)
	first := startPrimarySession(t, h)
	h.engine.cfg.Settle.OpenApp = SettlePolicy{Enabled: true, MinSamples: 2,
		MaxSamples: 2, InitialDelay: 150 * time.Millisecond,
		MinDwell: 50 * time.Millisecond, MaxBudget: time.Second}
	h.device.tasks = []device.Task{{TaskID: 66, Package: "com.example.app", DisplayID: 0}}
	h.device.foreground = &device.Foreground{
		State: device.ForegroundPresent, Package: "com.example.app", TaskID: intPtr(66),
	}
	marker := &settleAnchorObservedAt{observed: make(chan time.Time, 1), release: make(chan struct{})}
	h.device.foregroundHook = func() {
		h.device.mu.Lock()
		focused := len(h.device.focusCalls) > 0
		h.device.mu.Unlock()
		if focused {
			marker.block(h)
		}
	}
	var result *protocol.Result
	done := make(chan *protocol.APIError, 1)
	go func() {
		var apiErr *protocol.APIError
		result, apiErr = h.engine.App(context.Background(), "agent", "Pprimaryreuse",
			appOpenRequest(first.Observation, "com.example.app"))
		done <- apiErr
	}()
	select {
	case <-marker.observed:
	case <-time.After(3 * time.Second):
		t.Fatal("primary foreground verification was never reached")
	}
	anchor := readCurrentSettleAnchor(h)
	close(marker.release)
	if apiErr := <-done; apiErr != nil {
		t.Fatalf("primary app reuse: %+v", apiErr)
	}
	if anchor.IsZero() {
		t.Fatal("primary app.open reuse did not record SettleAnchor before verification")
	}
	if result == nil || result.App == nil || result.App.Reused == nil || !*result.App.Reused {
		t.Fatalf("reuse result=%+v", result)
	}
}
