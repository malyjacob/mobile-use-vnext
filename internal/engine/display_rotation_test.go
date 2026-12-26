package engine

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	displayRotationW = 2780
	displayRotationH = 1264
)

// displayRotationStep returns a capture step carrying a confirmed display
// geometry different from the session's original portrait geometry.
func displayRotationStep(width, height, rotation int) captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		capture.Display.Width, capture.Display.Height, capture.Display.Rotation = width, height, rotation
		capture.DisplayEvidence = gestureDisplayEvidence(capture.Display)
		return capture, nil
	}
}

func displayRotationWrapStep(base captureStep, width, height, rotation int) captureStep {
	return func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := base(f, display)
		if err != nil {
			return capture, err
		}
		capture.Display.Width, capture.Display.Height, capture.Display.Rotation = width, height, rotation
		capture.DisplayEvidence = gestureDisplayEvidence(capture.Display)
		return capture, nil
	}
}

func displayRotationSessionDisplay(h *harness) device.Display {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	return h.engine.session.Display
}

func TestDisplayRotationCaptureValidatedEvidence(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	h.engine.mu.Lock()
	session := *h.engine.session
	h.engine.mu.Unlock()

	baseCapture := func() device.Capture {
		h.device.mu.Lock()
		defer h.device.mu.Unlock()
		capture, err := h.device.captureLocked(session.Display)
		if err != nil {
			t.Fatal(err)
		}
		return capture
	}

	t.Run("valid evidence replaces stale portrait geometry", func(t *testing.T) {
		capture := baseCapture()
		rotated := session.Display
		rotated.Width, rotated.Height, rotated.Rotation = displayRotationW, displayRotationH, 1
		capture.DisplayEvidence = gestureDisplayEvidence(rotated)
		got, apiErr := h.engine.captureValidated(context.Background(), capture, &session)
		if apiErr != nil {
			t.Fatalf("captureValidated rejected valid evidence: %+v", apiErr)
		}
		if got.Display.Width != displayRotationW || got.Display.Height != displayRotationH || got.Display.Rotation != 1 {
			t.Fatalf("resolved display = %+v, want 2780x1264 rot=1", got.Display)
		}
	})

	t.Run("conflict is stale screen", func(t *testing.T) {
		capture := baseCapture()
		capture.DisplayEvidence.Conflict = true
		_, apiErr := h.engine.captureValidated(context.Background(), capture, &session)
		if apiErr == nil || apiErr.Code != protocol.CodeStaleScreen {
			t.Fatalf("conflict apiErr = %+v, want 409 stale_screen", apiErr)
		}
		requireControlledMessage(t, apiErr.Message,
			"目标屏幕身份或几何已变化"+slimSuffixStaleScreen, "PRIVACY_CANARY_DISPLAY")
	})

	t.Run("identity mismatch is stale screen", func(t *testing.T) {
		capture := baseCapture()
		rotated := session.Display
		rotated.Width, rotated.Height, rotated.Rotation = displayRotationW, displayRotationH, 1
		capture.DisplayEvidence = gestureDisplayEvidence(rotated)
		capture.DisplayEvidence.Before.LogicalID = session.Display.ID + 1
		capture.DisplayEvidence.After.LogicalID = session.Display.ID + 1
		_, apiErr := h.engine.captureValidated(context.Background(), capture, &session)
		if apiErr == nil || apiErr.Code != protocol.CodeStaleScreen {
			t.Fatalf("mismatch apiErr = %+v, want 409 stale_screen", apiErr)
		}
		requireControlledMessage(t, apiErr.Message,
			"目标屏幕身份或几何已变化"+slimSuffixStaleScreen, "PRIVACY_CANARY_DISPLAY")
	})

	t.Run("invalid rotation is stale screen", func(t *testing.T) {
		capture := baseCapture()
		rotated := session.Display
		rotated.Width, rotated.Height, rotated.Rotation = displayRotationW, displayRotationH, 4
		capture.DisplayEvidence = gestureDisplayEvidence(rotated)
		_, apiErr := h.engine.captureValidated(context.Background(), capture, &session)
		if apiErr == nil || apiErr.Code != protocol.CodeStaleScreen {
			t.Fatalf("invalid rotation apiErr = %+v, want 409 stale_screen", apiErr)
		}
		requireControlledMessage(t, apiErr.Message,
			"目标屏幕身份或几何已变化"+slimSuffixStaleScreen, "PRIVACY_CANARY_DISPLAY")
	})

	t.Run("missing evidence falls back to expected", func(t *testing.T) {
		capture := baseCapture()
		got, apiErr := h.engine.captureValidated(context.Background(), capture, &session)
		if apiErr != nil {
			t.Fatalf("missing-evidence fallback rejected: %+v", apiErr)
		}
		if got.Display != session.Display {
			t.Fatalf("fallback display = %+v, want %+v", got.Display, session.Display)
		}
	})
}

func TestDisplayRotationActRevalidationGate(t *testing.T) {
	t.Run("tap", func(t *testing.T) {
		h := newHarness(t)
		start := h.startSession()
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		h.device.scriptCaptures(displayRotationStep(displayRotationW, displayRotationH, 1))
		result := h.actP(t, "", start.Observation.ID, protocol.Operation{
			Type: "tap", Target: &protocol.Target{UseRef: true, Ref: button.Ref},
		})
		requireNotExecuted(t, result, protocol.CodeStaleScreen)
		requireControlledMessage(t, result.Error.Message,
			"目标屏幕身份或几何已变化，本次未派发"+slimSuffixStaleScreen,
			"com.example")
		requireRecovery(t, result, protocol.RecoveryEntryObserve, protocol.RecoveryReferenceP,
			protocol.RecoveryInputRetired, "")
		if len(h.device.taps) != 0 {
			t.Fatalf("tap dispatched after rotation: %v", h.device.taps)
		}
	})
	t.Run("long press", func(t *testing.T) {
		h := newHarness(t)
		h.device.scriptCaptures(func(f *fakeDevice, display device.Display) (device.Capture, error) {
			capture, err := f.captureLocked(display)
			if err != nil {
				return capture, err
			}
			capture.Nodes[1].HasLongClick = true
			capture.Nodes[1].LongClickable = true
			return capture, nil
		})
		start := h.startSession()
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		h.device.scriptCaptures(displayRotationStep(displayRotationW, displayRotationH, 1))
		result := h.actP(t, "", start.Observation.ID, protocol.Operation{
			Type: "long_press", Target: &protocol.Target{UseRef: true, Ref: button.Ref},
		})
		requireNotExecuted(t, result, protocol.CodeStaleScreen)
	})
	t.Run("text", func(t *testing.T) {
		h := newHarness(t)
		start := h.startSession()
		input := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
		h.device.scriptCaptures(displayRotationStep(displayRotationW, displayRotationH, 1))
		result := h.actP(t, "", start.Observation.ID, protocol.Operation{
			Type: "text", Target: &protocol.Target{UseRef: true, Ref: input.Ref}, Text: "rotated",
		})
		requireNotExecuted(t, result, protocol.CodeStaleScreen)
		if len(h.device.texts) != 0 {
			t.Fatalf("text written after rotation: %v", h.device.texts)
		}
	})
	t.Run("swipe", func(t *testing.T) {
		h := newHarness(t)
		start := h.startSession()
		h.device.scriptCaptures(displayRotationStep(displayRotationW, displayRotationH, 1))
		result := h.actP(t, "", start.Observation.ID, protocol.Operation{
			Type: "swipe", From: &protocol.Point{X: 500, Y: 150}, To: &protocol.Point{X: 500, Y: 1000},
		})
		requireNotExecuted(t, result, protocol.CodeStaleScreen)
		if swipeCount(h) != 0 {
			t.Fatal("swipe dispatched after rotation")
		}
	})
	t.Run("scroll", func(t *testing.T) {
		h := newHarness(t)
		specs := scrollPageSpecs(screenRect(), device.Rect{Top: 1000})
		h.device.scriptCaptures(scrollPageStep(specs))
		start := h.startSession()
		container := scrollContainerRef(t, h)
		h.device.scriptCaptures(displayRotationWrapStep(scrollPageStep(specs), displayRotationW, displayRotationH, 1))
		result := h.actP(t, "", start.Observation.ID, protocol.Operation{
			Type: "scroll", Container: &protocol.Target{UseRef: true, Ref: container}, Direction: "down",
		})
		requireNotExecuted(t, result, protocol.CodeStaleScreen)
		if swipeCount(h) != 0 {
			t.Fatal("scroll dispatched after rotation")
		}
	})
	t.Run("double_tap", func(t *testing.T) {
		h := newHarness(t)
		page := gesturePage{}
		h.device.scriptCaptures(gesturePageStep(page))
		start := h.startSession()
		h.armGestureTasks()
		h.device.scriptCaptures(displayRotationWrapStep(gesturePageStep(page), displayRotationW, displayRotationH, 1))
		result := h.actP(t, "", start.Observation.ID, protocol.Operation{
			Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
		})
		requireNotExecuted(t, result, protocol.CodeStaleScreen)
		requireControlledMessage(t, result.Error.Message,
			"目标屏幕身份或几何已变化，本次未派发"+slimSuffixStaleScreen,
			"com.example")
		if len(gestureCalls(h)) != 0 {
			t.Fatal("gesture dispatched after rotation")
		}
	})
	t.Run("pinch", func(t *testing.T) {
		h := newHarness(t)
		page := gesturePage{}
		h.device.scriptCaptures(gesturePageStep(page))
		start := h.startSession()
		h.armGestureTasks()
		h.device.scriptCaptures(displayRotationWrapStep(gesturePageStep(page), displayRotationW, displayRotationH, 1))
		result := h.actP(t, "", start.Observation.ID, protocol.Operation{
			Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200}, Direction: "expand", Amount: "normal",
		})
		requireNotExecuted(t, result, protocol.CodeStaleScreen)
		if len(gestureCalls(h)) != 0 {
			t.Fatal("gesture dispatched after rotation")
		}
	})
}

func TestDisplayRotationTextSubmitGeometryCheck(t *testing.T) {
	display := device.Display{ID: 12, Width: 1080, Height: 2400, Rotation: 0, Generation: "gen"}
	capture := &device.Capture{Display: display}
	if !textSubmitCaptureTrusted(capture, display) {
		t.Fatal("same-geometry capture was not trusted")
	}
	rotated := display
	rotated.Rotation = 2
	if textSubmitCaptureTrusted(capture, rotated) {
		t.Fatal("rotated capture was trusted")
	}
	conflict := *capture
	conflict.DisplayEvidence.Conflict = true
	if textSubmitCaptureTrusted(&conflict, display) {
		t.Fatal("conflict capture was trusted")
	}
}

func TestDisplayRotationTextSubmitDisplayCurrentGeometry(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	ctx := generationContextFor(h.engine)
	h.engine.mu.Lock()
	display := h.engine.session.Display
	work := &workState{
		OperationID: "Ptextgeom", Agent: "agent", Kind: WorkAct, Phase: "act",
		Start: time.Now(), Deadline: time.Now().Add(time.Minute),
		Ctx: ctx, Cancel: func() {},
		SessionEpoch: h.engine.session.Epoch, SessionOrigin: h.engine.session.Origin,
	}
	h.engine.work = work
	h.engine.mu.Unlock()
	if !h.engine.textSubmitDisplayCurrent(work, display) {
		t.Fatal("same-geometry display was rejected")
	}
	rotated := display
	rotated.Rotation = 2
	if h.engine.textSubmitDisplayCurrent(work, rotated) {
		t.Fatal("rotated display was accepted as current")
	}
}

func TestDisplayRotationActRevalidationGateReverseControl(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	h.device.scriptCaptures(displayRotationStep(displayRotationW, displayRotationH, 1))
	saved := actRevalidationGeometryGuard
	actRevalidationGeometryGuard = func(*device.Capture, *observationState) *protocol.APIError { return nil }
	t.Cleanup(func() { actRevalidationGeometryGuard = saved })
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "tap", Target: &protocol.Target{UseRef: true, Ref: button.Ref},
	})
	if result.Error != nil && result.Error.Code == protocol.CodeStaleScreen {
		t.Fatal("removing the shared geometry guard did not change the outcome: the guard is not load-bearing")
	}
}

func TestDisplayRotationActSuccessPublishesFullRotatedObservation(t *testing.T) {
	h, _ := imageTestHarness(t)
	start := h.startSession()
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)

	calls := 0
	oldStep := defaultCaptureStep
	rotatedStep := displayRotationStep(displayRotationW, displayRotationH, 1)
	h.device.scriptCaptures(func(f *fakeDevice, display device.Display) (device.Capture, error) {
		calls++
		if calls == 1 {
			return oldStep(f, display)
		}
		return rotatedStep(f, display)
	})
	setFakeImageSource(h, time.Now())

	result, apiErr := h.engine.Act(context.Background(), "agent", "", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: button.Ref}},
		Image:     true,
	})
	if apiErr != nil {
		t.Fatalf("act rejected: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("act outcome = %s error %+v", result.Outcome, result.Error)
	}
	obs := result.Observation
	if obs == nil || obs.Screen == nil {
		t.Fatalf("rotated act returned no observation: %+v", result)
	}
	if obs.Screen.Width != displayRotationW || obs.Screen.Height != displayRotationH || obs.Screen.Rotation != 1 {
		t.Fatalf("post observation screen = %+v, want 2780x1264 rot=1", obs.Screen)
	}
	if obs.Tree == nil || obs.Tree.Full == nil {
		t.Fatalf("cross-geometry publication must be a full tree")
	}
	if obs.VisualChange != "" {
		t.Fatalf("cross-geometry visual_change = %q, want omitted", obs.VisualChange)
	}
	if obs.Status != "complete" || obs.Image == nil || obs.Image.Error != nil {
		t.Fatalf("rotated act image status = %+v", obs)
	}
	if got := displayRotationSessionDisplay(h); got.Width != displayRotationW || got.Height != displayRotationH || got.Rotation != 1 {
		t.Fatalf("session.Display was not synced: %+v", got)
	}

	// Returning to portrait must still find the old portrait baseline in the pool.
	h.device.scriptCaptures(displayRotationStep(1080, 2400, 0))
	back, apiErr := h.engine.Observe(context.Background(), "agent", "", &protocol.ObserveRequest{Reference: obs.ID})
	if apiErr != nil {
		t.Fatalf("observe after return rejected: %v", apiErr)
	}
	if back.Observation == nil || back.Observation.Tree == nil || back.Observation.Tree.Delta == nil {
		t.Fatalf("return to portrait did not reuse the old baseline: %+v", back.Observation)
	}
}

type displayRotationEncoder struct {
	mu          sync.Mutex
	calls       int
	displays    []device.Display
	rejectSmall bool
}

func (e *displayRotationEncoder) Encode(source device.ImageSource, display device.Display,
	maxLongSide, quality, maxBytes int) (*protocol.ImageMeta, []byte, error) {
	e.mu.Lock()
	e.calls++
	e.displays = append(e.displays, display)
	e.mu.Unlock()
	if e.rejectSmall && display.Width != displayRotationW {
		return nil, nil, imaging.ErrGeometry
	}
	return &protocol.ImageMeta{
		CapturedAt: source.CapturedAt.UTC().Format(time.RFC3339),
		Width:      display.Width, Height: display.Height, MediaType: imaging.MediaTypeJPEG,
	}, []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46}, nil
}

func TestDisplayRotationObserveImageCrossGeometryRaces(t *testing.T) {
	t.Run("new image old encode geometry re-encodes once", func(t *testing.T) {
		encoder := &displayRotationEncoder{rejectSmall: true}
		h := imageHarness(t, encoder)
		start := h.startSession()
		setFakeImageSource(h, time.Now())
		h.device.scriptCaptures(displayRotationStep(displayRotationW, displayRotationH, 1))

		result, apiErr := h.engine.Observe(context.Background(), "agent", "", &protocol.ObserveRequest{
			Reference: start.Observation.ID, Image: true,
		})
		if apiErr != nil {
			t.Fatalf("observe rejected: %v", apiErr)
		}
		obs := result.Observation
		if obs == nil || obs.Status != "complete" || obs.Image == nil || obs.Image.Error != nil {
			t.Fatalf("re-encode observation = %+v", obs)
		}
		if encoder.calls != 2 || encoder.displays[1].Width != displayRotationW {
			t.Fatalf("encoder calls = %d displays = %+v", encoder.calls, encoder.displays)
		}
		if displayRotationSessionDisplay(h).Width != displayRotationW {
			t.Fatal("session.Display not synced by observe")
		}
	})

	t.Run("old image new tree is dropped as partial", func(t *testing.T) {
		encoder := &displayRotationEncoder{}
		h := imageHarness(t, encoder)
		start := h.startSession()
		setFakeImageSource(h, time.Now())
		h.device.scriptCaptures(displayRotationStep(displayRotationW, displayRotationH, 1))

		result, apiErr := h.engine.Observe(context.Background(), "agent", "", &protocol.ObserveRequest{
			Reference: start.Observation.ID, Image: true,
		})
		if apiErr != nil {
			t.Fatalf("observe rejected: %v", apiErr)
		}
		obs := result.Observation
		if obs == nil || obs.Status != "partial" || obs.Image == nil || obs.Image.Error == nil ||
			obs.Image.Error.Code != protocol.CodeImageCapture {
			t.Fatalf("old-image observation = %+v", obs)
		}
		if encoder.calls != 1 {
			t.Fatalf("old-image should not re-encode: calls=%d", encoder.calls)
		}
	})
}

func TestDisplayRotationSyncAppGeometryAntiRollback(t *testing.T) {
	appDisplay := func(display device.Display) *protocol.AppDisplay {
		return &protocol.AppDisplay{
			DisplayID: display.ID, Width: display.Width, Height: display.Height,
			Density: display.Density, Rotation: display.Rotation, Generation: display.Generation,
		}
	}
	t.Run("idle heartbeat updates session geometry", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		old := displayRotationSessionDisplay(h)
		changed := old
		changed.Width, changed.Height, changed.Rotation = displayRotationW, displayRotationH, 1
		h.sync(appDisplay(changed), nil)
		got := displayRotationSessionDisplay(h)
		if got.Width != displayRotationW || got.Height != displayRotationH || got.Rotation != 1 {
			t.Fatalf("idle heartbeat did not update geometry: %+v", got)
		}
	})
	t.Run("stale in-flight heartbeat cannot roll fresh frame", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		old := displayRotationSessionDisplay(h)
		h.engine.mu.Lock()
		h.engine.session.Display.Width, h.engine.session.Display.Height, h.engine.session.Display.Rotation = displayRotationW, displayRotationH, 1
		h.engine.session.lastAppGeometry = old
		h.engine.mu.Unlock()
		h.sync(appDisplay(old), nil)
		got := displayRotationSessionDisplay(h)
		if got.Width != displayRotationW || got.Height != displayRotationH || got.Rotation != 1 {
			t.Fatalf("stale heartbeat rolled the fresh geometry: %+v", got)
		}
	})
	t.Run("work-held heartbeat is pending until release", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		old := displayRotationSessionDisplay(h)
		changed := old
		changed.Width, changed.Height, changed.Rotation = displayRotationW, displayRotationH, 1
		h.engine.mu.Lock()
		h.engine.work = &workState{OperationID: "Ptest", Agent: "agent", Kind: WorkAct, Ctx: context.Background(), Cancel: func() {}}
		h.engine.mu.Unlock()
		h.sync(appDisplay(changed), nil)
		if got := displayRotationSessionDisplay(h); got.Width != old.Width {
			t.Fatalf("pending heartbeat applied while work held: %+v", got)
		}
		h.engine.mu.Lock()
		h.engine.applyPendingAppGeometryLocked()
		h.engine.work = nil
		h.engine.mu.Unlock()
		got := displayRotationSessionDisplay(h)
		if got.Width != displayRotationW || got.Rotation != 1 {
			t.Fatalf("pending geometry not applied on release: %+v", got)
		}
	})
	t.Run("sameDisplayIdentity ignores geometry", func(t *testing.T) {
		a := device.Display{ID: 1, Generation: "g", Width: 100, Height: 200, Rotation: 0}
		b := a
		b.Width, b.Height, b.Rotation = 200, 100, 1
		if !sameDisplayIdentity(a, b) {
			t.Fatal("sameDisplayIdentity rejected same identity")
		}
		if sameImageDisplay(a, b) {
			t.Fatal("sameImageDisplay accepted a geometry change")
		}
	})
}

func TestDisplayRotationVerifyImageTargetWithGeometry(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	display := displayRotationSessionDisplay(h)
	h.device.mu.Lock()
	h.device.probeHasGeometry = true
	h.device.probeWidth, h.device.probeHeight, h.device.probeRotation = display.Width, display.Height, display.Rotation
	h.device.mu.Unlock()
	target := displayTarget(display)
	if apiErr := h.engine.verifyImageTargetWithGeometry(context.Background(), target, 7, display); apiErr != nil {
		t.Fatalf("matching geometry rejected: %+v", apiErr)
	}
	h.device.mu.Lock()
	h.device.probeRotation = 1
	h.device.mu.Unlock()
	if apiErr := h.engine.verifyImageTargetWithGeometry(context.Background(), target, 7, display); apiErr == nil ||
		apiErr.Code != protocol.CodeStaleScreen {
		t.Fatalf("geometry change apiErr = %+v, want 409 stale_screen", apiErr)
	}
	h.device.mu.Lock()
	h.device.displayExists = false
	h.device.mu.Unlock()
	if apiErr := h.engine.verifyImageTargetWithGeometry(context.Background(), target, 7, display); apiErr == nil ||
		apiErr.Code != protocol.CodeDisplayUnavailable {
		t.Fatalf("missing display apiErr = %+v, want 503 display_unavailable", apiErr)
	}
}

func TestDisplayRotationPrimarySeedingAndAntiRollback(t *testing.T) {
	h := newHarness(t)
	startPrimarySession(t, h)
	h.engine.mu.Lock()
	display := h.engine.session.Display
	last := h.engine.session.lastAppGeometry
	h.engine.mu.Unlock()
	if !sameScreenGeometry(last, display) {
		t.Fatalf("primary session lastAppGeometry = %+v, want initial display geometry %+v", last, display)
	}

	changed := display
	changed.Width, changed.Height, changed.Rotation = displayRotationW, displayRotationH, 1
	h.engine.mu.Lock()
	h.engine.session.Display = changed
	h.engine.mu.Unlock()

	power, keyguard := true, false
	req := &protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: h.appInstance,
		AppVersion: "test", SelectedMode: "primary", ModeGeneration: h.modeGen,
		ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true,
		PowerInteractive: &power, KeyguardLocked: &keyguard,
		PrimaryDisplay: &protocol.AppDisplay{DisplayID: 0, Width: display.Width,
			Height: display.Height, Density: display.Density, Rotation: display.Rotation,
			Generation: h.modeGen},
	}
	if _, apiErr := h.engine.SyncApp(context.Background(), req); apiErr != nil {
		t.Fatalf("primary sync rejected: %v", apiErr)
	}
	if got := displayRotationSessionDisplay(h); got != changed {
		t.Fatalf("stale primary heartbeat rolled the fresh frame: %+v", got)
	}
}

func TestDisplayRotationSnapMidReadStale(t *testing.T) {
	h, _ := imageTestHarness(t)
	start := h.startSession()
	display := displayRotationSessionDisplay(h)
	h.device.mu.Lock()
	h.device.probeHasGeometry = true
	h.device.probeWidth, h.device.probeHeight, h.device.probeRotation = display.Width, display.Height, display.Rotation
	h.device.imageHook = func() {
		h.device.mu.Lock()
		h.device.probeWidth, h.device.probeHeight, h.device.probeRotation = displayRotationW, displayRotationH, 1
		h.device.mu.Unlock()
	}
	h.device.mu.Unlock()
	setFakeImageSource(h, time.Now())
	result, apiErr := snapCall(h, nil, "", start.Observation.ID)
	if apiErr != nil {
		t.Fatalf("snap access error: %v", apiErr)
	}
	if result.Error == nil || result.Error.Code != protocol.CodeStaleScreen {
		t.Fatalf("snap mid-read rotation = %+v, want 409 stale_screen", result)
	}
	requireControlledMessage(t, result.Error.Message,
		"目标屏幕身份或几何已变化"+slimSuffixStaleScreen, "PRIVACY_CANARY_DISPLAY")
}

func TestDisplayRotationWatchMidBurstStale(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		dev.read = func(_ context.Context, call int) (device.ImageSource, error) {
			if call == 1 {
				h.engine.mu.Lock()
				h.engine.session.Display.Width, h.engine.session.Display.Height, h.engine.session.Display.Rotation = displayRotationW, displayRotationH, 1
				h.engine.mu.Unlock()
			}
			return device.ImageSource{CapturedAt: time.Now()}, nil
		}
		result := watchCall(t, h, t.Context(), "", ref, 2, 3)
		if result.Error == nil || result.Error.Code != protocol.CodeStaleScreen {
			t.Fatalf("watch mid-burst rotation = %+v, want 409 stale_screen", result)
		}
	})
}

func TestDisplayRotationActWatchMidBurstStale(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		dev.read = func(_ context.Context, call int) (device.ImageSource, error) {
			if call == 1 {
				h.engine.mu.Lock()
				h.engine.session.Display.Width, h.engine.session.Display.Height, h.engine.session.Display.Rotation = displayRotationW, displayRotationH, 1
				h.engine.mu.Unlock()
			}
			return device.ImageSource{CapturedAt: time.Now()}, nil
		}
		result := h.actWith(t, "Pwatch", actWatchRequest(t, h, ref, button.Ref, 2, 3))
		if result.Outcome != OutcomeExecuted {
			t.Fatalf("act outcome = %q error=%+v, want executed", result.Outcome, result.Error)
		}
		if result.ActWatch == nil || result.ActWatch.Status != protocol.ActWatchFailed ||
			result.ActWatch.Error == nil || result.ActWatch.Error.Code != protocol.CodeStaleScreen {
			t.Fatalf("act_watch mid-burst rotation = %+v, want failed stale_screen", result.ActWatch)
		}
	})
}
