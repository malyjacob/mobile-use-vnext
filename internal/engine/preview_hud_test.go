package engine

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// hudProbeDevice wraps *fakeDevice so tests can snapshot engine preview_hud
// events right at dispatch and post-capture boundaries without altering
// existing fakeDevice helpers.
type hudProbeDevice struct {
	*fakeDevice
	mu         sync.Mutex
	onTap      func(displayID, x, y int) (device.DispatchReceipt, error, bool)
	onLong     func(displayID, x, y int) (device.DispatchReceipt, error, bool)
	onSwipe    func(displayID, x1, y1, x2, y2, dur int) (device.DispatchReceipt, error, bool)
	onGesture  func(req device.GestureRequest) (device.GestureReceipt, error, bool)
	onKey      func(displayID int, key string, mods []string) (device.DispatchReceipt, error, bool)
	onSetText  func(target device.TextTarget, text string) (device.TextResult, error, bool)
	onGetText  func(target device.TextTarget) (device.TextResult, error, bool)
	onCapture  func(call int, display device.Display)
	onFg       func(displayID int) (device.Foreground, error, bool)
	captureSeq int
}

func (d *hudProbeDevice) Tap(ctx context.Context, displayID, x, y int) (device.DispatchReceipt, error) {
	d.mu.Lock()
	fn := d.onTap
	d.mu.Unlock()
	if fn != nil {
		if r, err, handled := fn(displayID, x, y); handled {
			return r, err
		}
	}
	return d.fakeDevice.Tap(ctx, displayID, x, y)
}

func (d *hudProbeDevice) LongPress(ctx context.Context, displayID, x, y int) (device.DispatchReceipt, error) {
	d.mu.Lock()
	fn := d.onLong
	d.mu.Unlock()
	if fn != nil {
		if r, err, handled := fn(displayID, x, y); handled {
			return r, err
		}
	}
	return d.fakeDevice.LongPress(ctx, displayID, x, y)
}

func (d *hudProbeDevice) Swipe(ctx context.Context, displayID, x1, y1, x2, y2, durationMS int) (device.DispatchReceipt, error) {
	d.mu.Lock()
	fn := d.onSwipe
	d.mu.Unlock()
	if fn != nil {
		if r, err, handled := fn(displayID, x1, y1, x2, y2, durationMS); handled {
			return r, err
		}
	}
	return d.fakeDevice.Swipe(ctx, displayID, x1, y1, x2, y2, durationMS)
}

func (d *hudProbeDevice) Gesture(ctx context.Context, request device.GestureRequest) (device.GestureReceipt, error) {
	d.mu.Lock()
	fn := d.onGesture
	d.mu.Unlock()
	if fn != nil {
		if r, err, handled := fn(request); handled {
			return r, err
		}
	}
	return d.fakeDevice.Gesture(ctx, request)
}

func (d *hudProbeDevice) Key(ctx context.Context, displayID int, key string, modifiers []string) (device.DispatchReceipt, error) {
	d.mu.Lock()
	fn := d.onKey
	d.mu.Unlock()
	if fn != nil {
		if r, err, handled := fn(displayID, key, modifiers); handled {
			return r, err
		}
	}
	return d.fakeDevice.Key(ctx, displayID, key, modifiers)
}

func (d *hudProbeDevice) SetTextOnDisplay(ctx context.Context, target device.TextTarget, text string) (device.TextResult, error) {
	d.mu.Lock()
	fn := d.onSetText
	d.mu.Unlock()
	if fn != nil {
		if r, err, handled := fn(target, text); handled {
			return r, err
		}
	}
	return d.fakeDevice.SetTextOnDisplay(ctx, target, text)
}

func (d *hudProbeDevice) GetTextOnDisplay(ctx context.Context, target device.TextTarget) (device.TextResult, error) {
	d.mu.Lock()
	fn := d.onGetText
	d.mu.Unlock()
	if fn != nil {
		if r, err, handled := fn(target); handled {
			return r, err
		}
	}
	return d.fakeDevice.GetTextOnDisplay(ctx, target)
}

func (d *hudProbeDevice) Foreground(ctx context.Context, displayID int) (device.Foreground, error) {
	d.mu.Lock()
	fn := d.onFg
	d.mu.Unlock()
	if fn != nil {
		if fg, err, handled := fn(displayID); handled {
			return fg, err
		}
	}
	return d.fakeDevice.Foreground(ctx, displayID)
}

func (d *hudProbeDevice) Capture(ctx context.Context, display device.Display) (device.Capture, error) {
	d.mu.Lock()
	d.captureSeq++
	call := d.captureSeq
	fn := d.onCapture
	d.mu.Unlock()
	if fn != nil {
		fn(call, display)
	}
	return d.fakeDevice.Capture(ctx, display)
}

type hudHarness struct {
	*harness
	probe *hudProbeDevice
	logs  *bytes.Buffer
}

func newHudHarness(t *testing.T) *hudHarness {
	t.Helper()
	var buf bytes.Buffer
	logger := eventlog.New(&buf, "instance-test")
	base := newFakeDevice()
	probe := &hudProbeDevice{fakeDevice: base}
	cfg := DefaultConfig("instance-test", "agent")
	cfg.CleanupTimeout = 700 * time.Millisecond
	cfg.LedgerTimeout = 200 * time.Millisecond
	projector := &testProjector{builder: observation.NewBuilder()}
	store := &fakeStore{}
	eng := New(cfg, logger, probe, store, projector, testDiffer{})
	eng.SetDeviceGenerationReady(1, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		eng.Shutdown(ctx)
	})
	h := &harness{
		t: t, engine: eng, device: base, store: store,
		appInstance: "11111111-1111-4111-8111-111111111111",
		modeGen:     "22222222-2222-4222-8222-222222222222",
	}
	h.sync(nil, nil)
	return &hudHarness{harness: h, probe: probe, logs: &buf}
}

func (h *hudHarness) snapshotHud() []protocol.PreviewHudEvent {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	return h.engine.previewHudSnapshotLocked(time.Now())
}

func (h *hudHarness) currentDisplay() *protocol.AppDisplay {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	d := h.engine.session.Display
	return &protocol.AppDisplay{
		DisplayID: d.ID, Width: d.Width, Height: d.Height,
		Density: d.Density, Rotation: d.Rotation, Generation: d.Generation,
	}
}

func (h *hudHarness) currentObsID() string {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	return h.engine.current.ID
}

func hudScrollCaptureStep(display device.Display) device.Capture {
	listBounds := device.Rect{Left: 40, Top: 200, Right: 1040, Bottom: 2200}
	root := device.RawNode{
		Index: 0, Parent: -1, Children: []int{1}, Depth: 0, DisplayID: display.ID,
		Visible: true, RawBounds: screenRect(), Bounds: screenRect(),
		Package: "com.example", ClassName: "android.widget.FrameLayout", HasEnabled: true, Enabled: true,
	}
	list := device.RawNode{
		Index: 1, Parent: 0, Children: []int{2}, Depth: 1, DisplayID: display.ID,
		Visible: true, RawBounds: listBounds, Bounds: listBounds,
		Package: "com.example", ClassName: "android.widget.ScrollView",
		ResourceID: "com.example:id/list",
		HasScrollable: true, Scrollable: true, HasEnabled: true, Enabled: true,
	}
	item := device.RawNode{
		Index: 2, Parent: 1, Depth: 2, DisplayID: display.ID,
		Visible: true, RawBounds: device.Rect{Left: 80, Top: 240, Right: 1000, Bottom: 360},
		Bounds: device.Rect{Left: 80, Top: 240, Right: 1000, Bottom: 360},
		Package: "com.example", ClassName: "android.widget.TextView", Text: "Row 1", TextSet: true,
		HasEnabled: true, Enabled: true,
	}
	return device.Capture{
		Display: display, Nodes: []device.RawNode{root, list, item}, Root: 0,
		Foreground: device.Foreground{State: device.ForegroundPresent, Package: "com.example", TaskID: intPtr(42)},
		CapturedAt: time.Now(),
	}
}

func hudFindRefByRole(t *testing.T, e *Engine, role protocol.Role) string {
	t.Helper()
	n := findRole(currentTree(t, e).Root, role)
	if n == nil {
		t.Fatalf("role %s not found", role)
	}
	return n.Ref
}

func TestPreviewHudAllEightActKindsAndNoLeak(t *testing.T) {
	hh := newHudHarness(t)
	start := hh.startSession()
	obsID := start.Observation.ID
	buttonRef := hudFindRefByRole(t, hh.engine, protocol.RoleButton)

	// 1. tap (ref) -> active snapshot + succeeded final + revision unchanged by HUD mutation.
	var tapActive []protocol.PreviewHudEvent
	hh.probe.onTap = func(_, _, _ int) (device.DispatchReceipt, error, bool) {
		tapActive = hh.snapshotHud()
		return device.DispatchTerminated, nil, true
	}
	res, err := hh.engine.Act(context.Background(), "agent", "P-tap", &protocol.ActRequest{
		Reference: obsID,
		Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: buttonRef}},
	})
	if err != nil || res.Outcome != OutcomeExecuted {
		t.Fatalf("tap failed: res=%+v err=%v", res, err)
	}
	hh.probe.onTap = nil
	if len(tapActive) != 1 || tapActive[0].Kind != protocol.PreviewHudKindTap ||
		tapActive[0].Stage != protocol.PreviewHudStageActive ||
		tapActive[0].TargetRect == nil || tapActive[0].Point == nil {
		t.Fatalf("tap active HUD = %+v", tapActive)
	}
	events := hh.snapshotHud()
	last := events[len(events)-1]
	if last.Stage != protocol.PreviewHudStageSucceeded || last.ID != tapActive[0].ID || last.Seq <= tapActive[0].Seq {
		t.Fatalf("tap final HUD = %+v (active=%+v)", last, tapActive[0])
	}
	obsID = res.Observation.ID

	// 2. long_press (ref on a long-clickable button) -> duration_ms=700.
	hh.device.scriptCaptures(func(f *fakeDevice, d device.Display) (device.Capture, error) {
		c, err := f.captureLocked(d)
		if err != nil {
			return c, err
		}
		c.Nodes[1].HasLongClick = true
		c.Nodes[1].LongClickable = true
		return c, nil
	})
	longObs, err := hh.engine.Observe(context.Background(), "agent", "P-obs-long", &protocol.ObserveRequest{Reference: obsID, Full: true})
	if err != nil || longObs.Observation == nil {
		t.Fatalf("observe for long_press failed: res=%+v err=%v", longObs, err)
	}
	longRef := hudFindRefByRole(t, hh.engine, protocol.RoleButton)
	var longActive []protocol.PreviewHudEvent
	hh.probe.onLong = func(_, _, _ int) (device.DispatchReceipt, error, bool) {
		longActive = hh.snapshotHud()
		return device.DispatchTerminated, nil, true
	}
	res, err = hh.engine.Act(context.Background(), "agent", "P-long", &protocol.ActRequest{
		Reference: longObs.Observation.ID,
		Operation: protocol.Operation{Type: "long_press", Target: &protocol.Target{UseRef: true, Ref: longRef}},
	})
	if err != nil || res.Outcome != OutcomeExecuted {
		t.Fatalf("long_press failed: res=%+v err=%v", res, err)
	}
	hh.device.scriptCaptures()
	hh.probe.onLong = nil
	lastLong := longActive[len(longActive)-1]
	if lastLong.Kind != protocol.PreviewHudKindLongPress || lastLong.Stage != protocol.PreviewHudStageActive ||
		lastLong.DurationMS == nil || *lastLong.DurationMS != 700 {
		t.Fatalf("long_press active HUD = %+v", lastLong)
	}
	obsID = res.Observation.ID

	// 3. swipe (default duration_ms=300).
	var swipeActive []protocol.PreviewHudEvent
	hh.probe.onSwipe = func(_, _, _, _, _, _ int) (device.DispatchReceipt, error, bool) {
		swipeActive = hh.snapshotHud()
		return device.DispatchTerminated, nil, true
	}
	res, err = hh.engine.Act(context.Background(), "agent", "P-swipe", &protocol.ActRequest{
		Reference: obsID,
		Operation: protocol.Operation{
			Type: "swipe",
			From: &protocol.Point{X: 200, Y: 1400},
			To:   &protocol.Point{X: 800, Y: 1400},
		},
	})
	if err != nil || res.Outcome != OutcomeExecuted {
		t.Fatalf("swipe failed: res=%+v err=%v", res, err)
	}
	hh.probe.onSwipe = nil
	lastSwipe := swipeActive[len(swipeActive)-1]
	if lastSwipe.Kind != protocol.PreviewHudKindSwipe || lastSwipe.Stage != protocol.PreviewHudStageActive ||
		lastSwipe.From == nil || lastSwipe.To == nil || lastSwipe.DurationMS == nil || *lastSwipe.DurationMS != 300 {
		t.Fatalf("swipe active HUD = %+v", lastSwipe)
	}
	obsID = res.Observation.ID

	// 4. key (A -> CHAR, 1 -> DIGIT, CTRL+C -> CTRL+C) — no aim, redacted label.
	for _, tc := range []struct {
		p, key string
		mods   []string
		want   string
	}{
		{"P-key-a", "A", nil, "CHAR"},
		{"P-key-1", "1", nil, "DIGIT"},
		{"P-key-ctrlc", "C", []string{"CTRL"}, "CTRL+C"},
	} {
		var keyActive []protocol.PreviewHudEvent
		hh.probe.onKey = func(_ int, _ string, _ []string) (device.DispatchReceipt, error, bool) {
			keyActive = hh.snapshotHud()
			return device.DispatchTerminated, nil, true
		}
		res, err = hh.engine.Act(context.Background(), "agent", tc.p, &protocol.ActRequest{
			Reference: obsID,
			Operation: protocol.Operation{Type: "key", Key: tc.key, Modifiers: tc.mods},
		})
		if err != nil || res.Outcome != OutcomeExecuted {
			t.Fatalf("key %s failed: res=%+v err=%v", tc.p, res, err)
		}
		hh.probe.onKey = nil
		got := keyActive[len(keyActive)-1]
		if got.Kind != protocol.PreviewHudKindKey || got.Stage != protocol.PreviewHudStageActive || got.Key != tc.want {
			t.Fatalf("key %s active HUD = %+v, want %s", tc.p, got, tc.want)
		}
		after := hh.snapshotHud()
		if after[len(after)-1].Stage != protocol.PreviewHudStageSucceeded || after[len(after)-1].Key != tc.want {
			t.Fatalf("key %s final HUD = %+v", tc.p, after[len(after)-1])
		}
		obsID = res.Observation.ID
	}

	// 5. double_tap & 6. pinch (use gesturePageStep fixture).
	hh.armGestureTasks()
	hh.device.scriptCaptures(gesturePageStep(gesturePage{owner: true}))
	obsRes, err := hh.engine.Observe(context.Background(), "agent", "P-obs-gesture", &protocol.ObserveRequest{Reference: obsID, Full: true})
	if err != nil || obsRes.Observation == nil {
		t.Fatalf("observe for gestures failed: res=%+v err=%v", obsRes, err)
	}
	obsID = obsRes.Observation.ID
	var dblActive []protocol.PreviewHudEvent
	hh.probe.onGesture = func(_ device.GestureRequest) (device.GestureReceipt, error, bool) {
		dblActive = hh.snapshotHud()
		return device.GestureReceiptCompleted, nil, true
	}
	res, err = hh.engine.Act(context.Background(), "agent", "P-dbl", &protocol.ActRequest{
		Reference: obsID,
		Operation: protocol.Operation{Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200}},
	})
	if err != nil || res.Outcome != OutcomeExecuted {
		t.Fatalf("double_tap failed: res=%+v resErr=%+v err=%v", res, res.Error, err)
	}
	lastDbl := dblActive[len(dblActive)-1]
	if lastDbl.Kind != protocol.PreviewHudKindDoubleTap || lastDbl.Stage != protocol.PreviewHudStageActive ||
		lastDbl.Point == nil || lastDbl.Point.X != 540 || lastDbl.Point.Y != 1200 {
		t.Fatalf("double_tap active HUD = %+v", lastDbl)
	}
	obsID = res.Observation.ID

	var pinchActive []protocol.PreviewHudEvent
	hh.probe.onGesture = func(_ device.GestureRequest) (device.GestureReceipt, error, bool) {
		pinchActive = hh.snapshotHud()
		return device.GestureReceiptCompleted, nil, true
	}
	res, err = hh.engine.Act(context.Background(), "agent", "P-pinch", &protocol.ActRequest{
		Reference: obsID,
		Operation: protocol.Operation{
			Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200},
			Direction: "expand", Amount: "normal",
		},
	})
	if err != nil || res.Outcome != OutcomeExecuted {
		t.Fatalf("pinch failed: res=%+v err=%v", res, err)
	}
	hh.probe.onGesture = nil
	lastPinch := pinchActive[len(pinchActive)-1]
	if lastPinch.Kind != protocol.PreviewHudKindPinch || lastPinch.Stage != protocol.PreviewHudStageActive ||
		lastPinch.From == nil || lastPinch.To == nil || lastPinch.From2 == nil || lastPinch.To2 == nil ||
		lastPinch.DurationMS == nil || *lastPinch.DurationMS != 450 {
		t.Fatalf("pinch active HUD = %+v", lastPinch)
	}

	// 7. scroll -> container target_rect + from/to + scrollDurationForAmount(page=400).
	hh.device.scriptCaptures(func(_ *fakeDevice, d device.Display) (device.Capture, error) {
		return hudScrollCaptureStep(d), nil
	})
	obsRes, err = hh.engine.Observe(context.Background(), "agent", "P-obs-scroll", &protocol.ObserveRequest{Reference: obsID, Full: true})
	if err != nil || obsRes.Observation == nil {
		t.Fatalf("observe for scroll failed: res=%+v err=%v", obsRes, err)
	}
	scrollRef := hudFindRefByRole(t, hh.engine, protocol.RoleScroll)
	var scrollActive []protocol.PreviewHudEvent
	hh.probe.onSwipe = func(_, _, _, _, _, _ int) (device.DispatchReceipt, error, bool) {
		scrollActive = hh.snapshotHud()
		return device.DispatchTerminated, nil, true
	}
	res, err = hh.engine.Act(context.Background(), "agent", "P-scroll", &protocol.ActRequest{
		Reference: obsRes.Observation.ID,
		Operation: protocol.Operation{
			Type: "scroll", Container: &protocol.Target{UseRef: true, Ref: scrollRef},
			Direction: "down", Amount: "page",
		},
	})
	if err != nil || res.Outcome != OutcomeExecuted {
		t.Fatalf("scroll failed: res=%+v err=%v", res, err)
	}
	hh.probe.onSwipe = nil
	lastScroll := scrollActive[len(scrollActive)-1]
	if lastScroll.Kind != protocol.PreviewHudKindScroll || lastScroll.Stage != protocol.PreviewHudStageActive ||
		lastScroll.TargetRect == nil || lastScroll.From == nil || lastScroll.To == nil ||
		lastScroll.DurationMS == nil || *lastScroll.DurationMS != scrollDurationForAmount("page") {
		t.Fatalf("scroll active HUD = %+v", lastScroll)
	}

	// Ring buffer capped at MaxPreviewHudEvents (8) — we emitted 9 events above.
	ring := hh.snapshotHud()
	if len(ring) != protocol.MaxPreviewHudEvents {
		t.Fatalf("ring length = %d, want %d", len(ring), protocol.MaxPreviewHudEvents)
	}
	if ring[0].ID != 2 || ring[len(ring)-1].ID != 9 {
		t.Fatalf("ring eviction wrong: first=%d last=%d", ring[0].ID, ring[len(ring)-1].ID)
	}

	// Verify eventlog and Ledger contain zero preview_hud / coordinate leaks.
	logText := hh.logs.String()
	for _, forbidden := range []string{"preview_hud", "target_rect", "from2", "1400", "CTRL+C"} {
		if strings.Contains(logText, forbidden) {
			t.Fatalf("eventlog leaked %q: %s", forbidden, logText)
		}
	}
	hh.engine.mu.Lock()
	snap := hh.engine.ledgerRecordLocked()
	hh.engine.mu.Unlock()
	ledgerBytes, marshalErr := json.Marshal(snap)
	if marshalErr != nil {
		t.Fatalf("marshal ledger snapshot: %v", marshalErr)
	}
	for _, forbidden := range []string{"preview_hud", "target_rect", "hudEvents"} {
		if strings.Contains(string(ledgerBytes), forbidden) {
			t.Fatalf("ledger leaked %q", forbidden)
		}
	}
}

func TestPreviewHudTextFastPathSubmitRefEnterAndPartialOrdering(t *testing.T) {
	// Subtest A: focused no-tap fast path + submit_ref tap.
	t.Run("no_tap_fast_path_and_submit_ref", func(t *testing.T) {
		hh := newHudHarness(t)
		hh.device.scriptCaptures(func(_ *fakeDevice, d device.Display) (device.Capture, error) {
			return submitTestPage(d, true), nil
		})
		start := hh.startSession()
		root := currentTree(t, hh.engine).Root
		inputRef := tapPublicBoundsNode(root, device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}).Ref
		submitRef := submitTestNodeByLabel(t, root, "Search").Ref

		var writeActive []protocol.PreviewHudEvent
		hh.probe.onSetText = func(target device.TextTarget, text string) (device.TextResult, error, bool) {
			writeActive = hh.snapshotHud()
			hh.device.mu.Lock()
			hh.device.inputText = text
			hh.device.mu.Unlock()
			return device.TextResult{CandidateCount: 1, Value: &text, Issued: true, Accepted: true,
				Receipt: device.DispatchTerminated}, nil, true
		}
		var submitTapActive []protocol.PreviewHudEvent
		hh.probe.onTap = func(_, _, _ int) (device.DispatchReceipt, error, bool) {
			submitTapActive = hh.snapshotHud()
			return device.DispatchTerminated, nil, true
		}
		res, err := hh.engine.Act(context.Background(), "agent", "P-txt-sub", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: inputRef},
				Text: "hello", AutoSubmit: true, HasAutoSubmit: true,
				SubmitRef: submitRef, HasSubmitRef: true,
			},
		})
		if err != nil || res.Outcome != OutcomeExecuted {
			t.Fatalf("text+submit_ref failed: res=%+v err=%v", res, err)
		}
		// No-tap fast path write MUST have target_rect and NO point.
		if len(writeActive) != 1 || writeActive[0].Kind != protocol.PreviewHudKindText ||
			writeActive[0].Stage != protocol.PreviewHudStageActive ||
			writeActive[0].TargetRect == nil || writeActive[0].Point != nil {
			t.Fatalf("no-tap write HUD = %+v", writeActive)
		}
		// Submit tap emits a separate kind="tap" event after write succeeded.
		if len(submitTapActive) != 2 ||
			submitTapActive[0].Kind != protocol.PreviewHudKindText ||
			submitTapActive[0].Stage != protocol.PreviewHudStageSucceeded ||
			submitTapActive[1].Kind != protocol.PreviewHudKindTap ||
			submitTapActive[1].Stage != protocol.PreviewHudStageActive {
			t.Fatalf("submit_ref active HUD = %+v", submitTapActive)
		}
		final := hh.snapshotHud()
		if len(final) != 2 || final[1].Stage != protocol.PreviewHudStageSucceeded {
			t.Fatalf("final text+submit_ref HUD = %+v", final)
		}
	})

	// Subtest B: ENTER pre-check zero-dispatch direct partial (never flashes active)
	// and HUD updated BEFORE finishPartialText post-capture starts!
	t.Run("enter_precheck_direct_partial_before_post_capture", func(t *testing.T) {
		hh := newHudHarness(t)
		hh.device.scriptCaptures(func(_ *fakeDevice, d device.Display) (device.Capture, error) {
			return submitTestPage(d, true), nil
		})
		start := hh.startSession()
		root := currentTree(t, hh.engine).Root
		inputRef := tapPublicBoundsNode(root, device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}).Ref

		wrote := false
		var hudDuringPostPartial []protocol.PreviewHudEvent
		hh.probe.onSetText = func(_ device.TextTarget, text string) (device.TextResult, error, bool) {
			wrote = true
			return device.TextResult{CandidateCount: 1, Value: &text, Issued: true, Accepted: true,
				Receipt: device.DispatchTerminated}, nil, true
		}
		hh.probe.onFg = func(_ int) (device.Foreground, error, bool) {
			if wrote {
				return device.Foreground{State: device.ForegroundPresent, Package: "com.other", TaskID: intPtr(99)}, nil, true
			}
			return device.Foreground{}, nil, false
		}
		hh.probe.onCapture = func(_ int, _ device.Display) {
			if wrote {
				hudDuringPostPartial = hh.snapshotHud()
			}
		}
		keyDispatched := false
		hh.probe.onKey = func(_ int, _ string, _ []string) (device.DispatchReceipt, error, bool) {
			keyDispatched = true
			return device.DispatchTerminated, nil, true
		}
		res, err := hh.engine.Act(context.Background(), "agent", "P-enter-partial", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: inputRef},
				Text: "hello", AutoSubmit: true, HasAutoSubmit: true,
				SubmitRef: protocol.SubmitRefEnterKey, HasSubmitRef: true,
			},
		})
		if err != nil || res.Outcome != OutcomePartial {
			t.Fatalf("expected partial, got res=%+v err=%v", res, err)
		}
		if keyDispatched {
			t.Fatal("ENTER must not have dispatched on foreground mismatch")
		}
		// Must already be settled as key/ENTER/partial inside finishPartialText's Capture!
		if len(hudDuringPostPartial) != 2 ||
			hudDuringPostPartial[0].Stage != protocol.PreviewHudStageSucceeded ||
			hudDuringPostPartial[1].Kind != protocol.PreviewHudKindKey ||
			hudDuringPostPartial[1].Key != "ENTER" ||
			hudDuringPostPartial[1].Stage != protocol.PreviewHudStagePartial {
			t.Fatalf("HUD during post-partial capture = %+v", hudDuringPostPartial)
		}
	})

	// Subtest C: focus unconfirmed finishes HUD BEFORE finishTextFocusUnconfirmed post-capture.
	t.Run("focus_unconfirmed_finishes_before_post_capture", func(t *testing.T) {
		hh := newHudHarness(t)
		start := hh.startSession()
		inputRef := hudFindRefByRole(t, hh.engine, protocol.RoleInput)

		tapped := false
		var lastCaptureHud []protocol.PreviewHudEvent
		hh.probe.onTap = func(_, _, _ int) (device.DispatchReceipt, error, bool) {
			tapped = true
			// Do NOT focus the input so focus polling exhausts -> focus_unconfirmed.
			return device.DispatchTerminated, nil, true
		}
		hh.probe.onCapture = func(_ int, _ device.Display) {
			if tapped {
				lastCaptureHud = hh.snapshotHud()
			}
		}
		res, err := hh.engine.Act(context.Background(), "agent", "P-focus-unc", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: inputRef}, Text: "hi",
			},
		})
		if err != nil || res.Outcome != OutcomeUncertain {
			t.Fatalf("expected uncertain focus, got res=%+v err=%v", res, err)
		}
		if len(lastCaptureHud) != 1 || lastCaptureHud[0].Stage != protocol.PreviewHudStageUncertain {
			t.Fatalf("HUD during finishTextFocusUnconfirmed post-capture = %+v, want uncertain", lastCaptureHud)
		}
	})

	// Subtest D: planTextSubmitRef static failure attributes target_rect to submit_ref (NOT input box).
	t.Run("planTextSubmitRef_static_failure_uses_submit_rect", func(t *testing.T) {
		hh := newHudHarness(t)
		hh.device.scriptCaptures(func(_ *fakeDevice, d device.Display) (device.Capture, error) {
			input := revalEditText(1, 0, 1, d.ID, device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}, "", "", "box", true)
			submitBtn := proposalClickableNode(2, 0, 1, d, device.Rect{Left: 700, Top: 900, Right: 1000, Bottom: 1050}, "android.widget.Button", "Submit")
			cover := proposalClickableNode(3, 0, 1, d, device.Rect{Left: 650, Top: 880, Right: 1020, Bottom: 1080}, "android.view.View", "Cover")
			return revalCapture(d, revalRoot(d.ID, 1, 2, 3), input, submitBtn, cover), nil
		})
		start := hh.startSession()
		root := currentTree(t, hh.engine).Root
		inputRef := tapPublicBoundsNode(root, device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}).Ref
		submitRef := submitTestNodeByLabel(t, root, "Submit").Ref

		res, err := hh.engine.Act(context.Background(), "agent", "P-sub-static-fail", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: inputRef},
				Text: "hi", AutoSubmit: true, HasAutoSubmit: true,
				SubmitRef: submitRef, HasSubmitRef: true,
			},
		})
		if err != nil || res.Error == nil {
			t.Fatalf("expected static submit rejection, got res=%+v err=%v", res, err)
		}
		events := hh.snapshotHud()
		if len(events) != 1 || events[0].Stage != protocol.PreviewHudStageFailed || events[0].TargetRect == nil {
			t.Fatalf("submit_ref static failure HUD = %+v", events)
		}
		if events[0].TargetRect.Top != 900 || events[0].TargetRect.Bottom != 1050 {
			t.Fatalf("expected submit_ref rect [700,900,1000,1050], got %+v (input box leaked!)", events[0].TargetRect)
		}
	})
}

func TestPreviewHudRevalidateFailureStaticAndRevision(t *testing.T) {
	hh := newHudHarness(t)
	start := hh.startSession()
	obsID := start.Observation.ID
	buttonRef := hudFindRefByRole(t, hh.engine, protocol.RoleButton)

	initialSync := hh.sync(hh.currentDisplay(), nil)
	baseRev := initialSync.Control.Revision

	// Revalidate target_changed flips aim -> failed in place (button disappears/replaced by disabled node).
	hh.device.scriptCaptures(func(f *fakeDevice, d device.Display) (device.Capture, error) {
		c, err := f.captureLocked(d)
		if err != nil {
			return c, err
		}
		c.Nodes[1].Text = "Gone"
		c.Nodes[1].Enabled = false
		c.Nodes[1].Clickable = false
		return c, nil
	})
	res, err := hh.engine.Act(context.Background(), "agent", "P-reval-fail", &protocol.ActRequest{
		Reference: obsID,
		Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: buttonRef}},
	})
	if err != nil || res.Error == nil || res.Error.Code != protocol.CodeTargetChanged {
		t.Fatalf("expected target_changed, got res=%+v err=%v", res, err)
	}
	events := hh.snapshotHud()
	if len(events) != 1 || events[0].Stage != protocol.PreviewHudStageFailed || events[0].Seq <= 1 {
		t.Fatalf("reval failure HUD = %+v", events)
	}

	// Verify ControlView.revision does NOT bump when only HUD events change.
	sync1 := hh.sync(hh.currentDisplay(), nil)
	rev1 := sync1.Control.Revision
	hh.engine.mu.Lock()
	hh.engine.appendHudLocked(protocol.PreviewHudEvent{
		OperationID:       "P-rev-check",
		DisplayGeneration: hh.engine.session.Display.Generation,
		ScreenWidth:       hh.engine.session.Display.Width,
		ScreenHeight:      hh.engine.session.Display.Height,
		Rotation:          hh.engine.session.Display.Rotation,
		Kind:              protocol.PreviewHudKindTap,
		Stage:             protocol.PreviewHudStageActive,
		Point:             &protocol.Point{X: 100, Y: 100},
	})
	hh.engine.mu.Unlock()
	sync2 := hh.sync(hh.currentDisplay(), nil)
	if sync2.Control.Revision != rev1 {
		t.Fatalf("ControlView.revision bumped from %d to %d on HUD-only change (baseRev=%d)", rev1, sync2.Control.Revision, baseRev)
	}
	if len(sync2.PreviewHUD) != 2 {
		t.Fatalf("expected 2 preview_hud events on sync, got %d", len(sync2.PreviewHUD))
	}

	// Static node_not_found emits nothing; static invalid_coordinates emits nothing; static key emits nothing.
	hh.engine.mu.Lock()
	hh.engine.session.hudEvents = nil
	obsID = hh.engine.current.ID
	hh.engine.mu.Unlock()
	for _, tc := range []struct {
		p  string
		op protocol.Operation
	}{
		{"P-nf", protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n9999"}}},
		{"P-oob", protocol.Operation{Type: "tap", Target: &protocol.Target{X: 5000, Y: 100}}},
		{"P-badkey", protocol.Operation{Type: "key", Key: "HOME"}},
	} {
		_, _ = hh.engine.Act(context.Background(), "agent", tc.p, &protocol.ActRequest{Reference: obsID, Operation: tc.op})
		if got := hh.snapshotHud(); len(got) != 0 {
			t.Fatalf("static rejection %s unexpectedly emitted HUD: %+v", tc.p, got)
		}
	}

	// Static no_safe_point on occluded node DOES emit stage="failed" with target_rect.
	hh.device.scriptCaptures(func(_ *fakeDevice, d device.Display) (device.Capture, error) {
		btn := proposalClickableNode(1, 0, 1, d, device.Rect{Left: 200, Top: 500, Right: 600, Bottom: 620}, "android.widget.Button", "Blocked")
		cover := proposalClickableNode(2, 0, 1, d, device.Rect{Left: 180, Top: 480, Right: 620, Bottom: 640}, "android.view.View", "Cover")
		return revalCapture(d, revalRoot(d.ID, 1, 2), btn, cover), nil
	})
	obsRes, _ := hh.engine.Observe(context.Background(), "agent", "P-obs-occ", &protocol.ObserveRequest{Reference: obsID, Full: true})
	blockedRef := submitTestNodeByLabel(t, currentTree(t, hh.engine).Root, "Blocked").Ref
	res, err = hh.engine.Act(context.Background(), "agent", "P-occ", &protocol.ActRequest{
		Reference: obsRes.Observation.ID,
		Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: blockedRef}},
	})
	if err != nil || res.Error == nil || res.Error.Code != protocol.CodeNoSafePoint {
		t.Fatalf("expected no_safe_point, got res=%+v err=%v", res, err)
	}
	occ := hh.snapshotHud()
	if len(occ) != 1 || occ[0].Stage != protocol.PreviewHudStageFailed || occ[0].TargetRect == nil ||
		occ[0].TargetRect.Left != 200 || occ[0].TargetRect.Top != 500 || occ[0].Point != nil {
		t.Fatalf("no_safe_point HUD = %+v (want target_rect=[200,500,...] and nil point)", occ)
	}
}

func TestPreviewHudDeadlineExpiryAndRevocationGuards(t *testing.T) {
	hh := newHudHarness(t)
	hh.startSession()
	baseCtx := generationContextFor(hh.engine)
	ctx, cancel := context.WithDeadline(baseCtx, time.Now().Add(-time.Second))
	defer cancel()
	hh.engine.mu.Lock()
	work := &workState{
		OperationID:  "P-dl",
		Kind:         WorkAct,
		SessionEpoch: hh.engine.session.Epoch,
		Ctx:          ctx,
	}
	hh.engine.work = work
	// Seed an aim event directly under e.mu.
	hudID := hh.engine.appendHudLocked(protocol.PreviewHudEvent{
		OperationID:       "P-dl",
		DisplayGeneration: hh.engine.session.Display.Generation,
		ScreenWidth:       hh.engine.session.Display.Width,
		ScreenHeight:      hh.engine.session.Display.Height,
		Rotation:          hh.engine.session.Display.Rotation,
		Kind:              protocol.PreviewHudKindTap,
		Stage:             protocol.PreviewHudStageAim,
		Point:             &protocol.Point{X: 200, Y: 200},
	})
	hh.engine.mu.Unlock()

	// Expired work.Ctx MUST refuse succeeded, MUST refuse emitWorkHud, MUST allow failed/uncertain/partial.
	hh.engine.finishWorkHud(work, hudID, protocol.PreviewHudStageSucceeded)
	if got := hh.snapshotHud(); got[0].Stage != protocol.PreviewHudStageAim {
		t.Fatalf("succeeded must be refused after work deadline, got %s", got[0].Stage)
	}
	if id := hh.engine.emitWorkHud(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
		return buildKeyHudEvent(d, "P-dl", "ENTER", nil, protocol.PreviewHudStageActive)
	}); id != 0 {
		t.Fatal("emitWorkHud must be refused after work deadline")
	}
	hh.engine.finishWorkHud(work, hudID, protocol.PreviewHudStageFailed)
	if got := hh.snapshotHud(); got[0].Stage != protocol.PreviewHudStageFailed {
		t.Fatalf("failed must settle after work deadline expiry, got %s", got[0].Stage)
	}
	// Direct ENTER partial after work deadline expiry MUST succeed on live session.
	enterID := hh.engine.emitWorkHudIgnoringDeadline(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
		return buildKeyHudEvent(d, "P-dl", "ENTER", nil, protocol.PreviewHudStagePartial)
	})
	if enterID == 0 {
		t.Fatal("emitWorkHudIgnoringDeadline must allow direct ENTER partial on live session")
	}

	// Revoke via STOP: must clear immediately and block ALL late writes (including IgnoringDeadline).
	hh.sync(hh.currentDisplay(), &protocol.AppStopPending{Seq: 1, Reason: "user_stop"})
	if got := hh.snapshotHud(); len(got) != 0 {
		t.Fatalf("STOP must clear preview_hud immediately, got %+v", got)
	}
	hh.engine.finishWorkHud(work, hudID, protocol.PreviewHudStageUncertain)
	if id := hh.engine.emitWorkHudIgnoringDeadline(work, func(d device.Display) (protocol.PreviewHudEvent, bool) {
		return buildKeyHudEvent(d, "P-dl", "ENTER", nil, protocol.PreviewHudStagePartial)
	}); id != 0 {
		t.Fatal("late HUD write after STOP must be rejected")
	}
	if got := hh.snapshotHud(); len(got) != 0 {
		t.Fatalf("STOPped session leaked HUD events: %+v", got)
	}
}

func TestPreviewHudGeometryChangePrimaryModeAndExpiredSession(t *testing.T) {
	// Geometry change clears HUD immediately when idle and on pending release when busy.
	hh := newHudHarness(t)
	hh.startSession()
	seed := func() {
		hh.engine.mu.Lock()
		hh.engine.appendHudLocked(protocol.PreviewHudEvent{
			OperationID:       "P-geo",
			DisplayGeneration: hh.engine.session.Display.Generation,
			ScreenWidth:       hh.engine.session.Display.Width,
			ScreenHeight:      hh.engine.session.Display.Height,
			Rotation:          hh.engine.session.Display.Rotation,
			Kind:              protocol.PreviewHudKindTap,
			Stage:             protocol.PreviewHudStageActive,
			Point:             &protocol.Point{X: 100, Y: 100},
		})
		hh.engine.mu.Unlock()
	}
	seed()
	rotated := hh.currentDisplay()
	rotated.Width, rotated.Height, rotated.Rotation = 2400, 1080, 1
	resp := hh.sync(rotated, nil)
	if len(resp.PreviewHUD) != 0 {
		t.Fatalf("idle geometry change must clear preview_hud, got %+v", resp.PreviewHUD)
	}

	// Deferred geometry change clears on applyPendingAppGeometryLocked.
	seed()
	hh.engine.mu.Lock()
	hh.engine.work = &workState{OperationID: "P-busy"}
	hh.engine.mu.Unlock()
	rotatedBack := hh.currentDisplay()
	rotatedBack.Width, rotatedBack.Height, rotatedBack.Rotation = 1080, 2400, 0
	hh.sync(rotatedBack, nil)
	hh.engine.mu.Lock()
	hh.engine.work = nil
	hh.engine.applyPendingAppGeometryLocked()
	hh.engine.mu.Unlock()
	if got := hh.snapshotHud(); len(got) != 0 {
		t.Fatalf("applyPendingAppGeometryLocked must clear preview_hud, got %+v", got)
	}

	// Expired session returns empty preview_hud even before housekeeping runs.
	seed()
	hh.engine.mu.Lock()
	hh.engine.session.ExpiresAt = time.Now().Add(-time.Second)
	hh.engine.mu.Unlock()
	if got := hh.snapshotHud(); len(got) != 0 {
		t.Fatalf("expired session must return empty preview_hud, got %+v", got)
	}

	// Primary mode always returns empty preview_hud.
	hp := newHarnessWithClock(t, false)
	startUIEvidenceSession(t, hp, true)
	hp.engine.mu.Lock()
	hp.engine.session.hudEvents = []protocol.PreviewHudEvent{{
		ID: 1, Seq: 1, OperationID: "P-prim",
		DisplayGeneration: "11111111-1111-4111-8111-111111111111",
		ScreenWidth:       1080, ScreenHeight: 2400, Rotation: 0,
		Kind: protocol.PreviewHudKindTap, Stage: protocol.PreviewHudStageActive,
		Point: &protocol.Point{X: 10, Y: 10},
	}}
	gotPrim := hp.engine.previewHudSnapshotLocked(time.Now())
	hp.engine.mu.Unlock()
	if len(gotPrim) != 0 {
		t.Fatalf("primary mode must always return empty preview_hud, got %+v", gotPrim)
	}

	// Wait: verify display_lost also clears HUD.
	seed()
	hh.engine.mu.Lock()
	hh.engine.session.ExpiresAt = time.Now().Add(time.Minute)
	hh.engine.revokeSessionLocked("display_lost", time.Now())
	hh.engine.mu.Unlock()
	if got := hh.snapshotHud(); len(got) != 0 {
		t.Fatalf("display_lost must clear preview_hud, got %+v", got)
	}
	_ = errors.New
}
