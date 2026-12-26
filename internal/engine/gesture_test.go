package engine

import (
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// ---------------------------------------------------------- gesture fixtures

// gesturePage builds one frame with the private window/display evidence the
// coordinate gesture planner requires. The synthetic display root is parent
// -1; every real node carries a window id and pre-clip screen bounds.
type gesturePage struct {
	window       device.WindowFact
	evidence     device.DisplayEvidence
	windowKnown  bool
	owner        bool
	extra        []device.RawNode
	windowBounds device.Rect
}

func gestureDisplayEvidence(display device.Display) device.DisplayEvidence {
	name := "Built-in Screen"
	if display.ID != 0 {
		name = "MobileUseAgent-" + display.Generation
	}
	fact := device.DisplayFact{
		Present: true, LogicalID: display.ID, UniqueID: "local:" + display.Generation,
		Name: name, Width: display.Width, Height: display.Height, Rotation: display.Rotation,
	}
	return device.DisplayEvidence{Before: fact, After: fact}
}

func gesturePageStep(page gesturePage) captureStep {
	return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		if !page.windowKnown && page.window.ID == 0 {
			page.window = device.WindowFact{
				ID: 12, Type: 1, Layer: 2, Package: "com.example",
				Bounds: screenRect(), Touchable: screenRect(), SingleRect: true,
			}
		}
		if page.window.Touchable.Empty() {
			page.window.Touchable = page.window.Bounds
		}
		evidence := page.evidence
		if !evidence.Before.Present && !evidence.After.Present {
			evidence = gestureDisplayEvidence(display)
		}
		nodes := []device.RawNode{
			{
				Index: 0, Parent: -1, Children: []int{1}, Depth: 0, DisplayID: display.ID,
				Visible: true, RawBounds: screenRect(), Bounds: screenRect(),
			},
			{
				Index: 1, Parent: 0, Children: []int{2}, Depth: 1, DisplayID: display.ID,
				Visible: true, RawBounds: page.window.Bounds, Bounds: page.window.Bounds,
				ScreenBounds: page.window.Bounds, HasScreenBounds: true,
				WindowID: page.window.ID, HasWindowID: true,
				Package: "com.example", ClassName: "android.widget.FrameLayout",
				HasEnabled: true, Enabled: true,
			},
			{
				Index: 2, Parent: 1, Depth: 2, DisplayID: display.ID,
				Visible: true, RawBounds: page.window.Bounds, Bounds: page.window.Bounds,
				ScreenBounds: page.window.Bounds, HasScreenBounds: true,
				WindowID: page.window.ID, HasWindowID: true,
				Package: "com.example", ClassName: "android.widget.ImageView",
				HasEnabled: true, Enabled: true,
				HasClickable: page.owner, Clickable: page.owner,
			},
		}
		for _, extra := range page.extra {
			extra.Index = len(nodes)
			extra.DisplayID = display.ID
			if !extra.HasWindowID {
				extra.WindowID, extra.HasWindowID = page.window.ID, true
			}
			if !extra.HasScreenBounds {
				extra.ScreenBounds, extra.HasScreenBounds = extra.RawBounds, true
			}
			nodes[extra.Parent].Children = append(nodes[extra.Parent].Children, extra.Index)
			nodes = append(nodes, extra)
		}
		return device.Capture{
			Display: display, Nodes: nodes, Root: 0,
			Foreground:      device.Foreground{State: device.ForegroundPresent, Package: "com.example", TaskID: intPtr(42)},
			CapturedAt:      time.Now(),
			DisplayEvidence: evidence,
			Windows:         []device.WindowFact{page.window},
			WindowListKnown: true,
		}, nil
	}
}

func gestureWindowWithTouchable(touchable device.Rect) device.WindowFact {
	return device.WindowFact{
		ID: 12, Type: 1, Layer: 2, Package: "com.example",
		Bounds: screenRect(), Touchable: touchable, SingleRect: true,
	}
}

func (h *harness) armGestureTasks() {
	h.device.mu.Lock()
	defer h.device.mu.Unlock()
	h.device.tasks = []device.Task{{
		TaskID: 42, DisplayID: 12, Package: "com.example",
		UserID: 0, HasUserID: true, Visible: true,
	}}
}

func gestureCalls(h *harness) []device.GestureRequest {
	h.device.mu.Lock()
	defer h.device.mu.Unlock()
	return append([]device.GestureRequest(nil), h.device.gestures...)
}

func gestureObservationStatus(h *harness, id string) string {
	return observationStatus(h, id)
}

// ------------------------------------------------------------ static plans

func TestGestureDoubleTapDispatchesOnePlan(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	h.device.scriptCaptures(gesturePageStep(page), gesturePageStep(page), gesturePageStep(page))

	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("double_tap outcome = %s error %+v", result.Outcome, result.Error)
	}
	calls := gestureCalls(h)
	if len(calls) != 1 {
		t.Fatalf("gesture count = %d, want exactly one", len(calls))
	}
	got := calls[0]
	if got.Kind != "double_tap" || got.X != 540 || got.Y != 1200 ||
		got.Direction != "" || got.Near != 0 || got.Far != 0 ||
		got.TargetUID != 10123 || got.InputGeneration != "33333333-3333-4333-8333-333333333333" {
		t.Fatalf("gesture request = %+v", got)
	}
}

func TestGesturePinchTierPlansAndEndpoints(t *testing.T) {
	cases := []struct {
		name      string
		direction string
		amount    string
		wantAxis  string
		wantNear  int
		wantFar   int
	}{
		{
			name: "normal-expand", direction: "expand", amount: "normal", wantAxis: "horizontal",
			wantNear: 108, wantFar: 216,
		},
		{
			name: "small-expand", direction: "expand", amount: "small", wantAxis: "horizontal",
			wantNear: 108, wantFar: 162,
		},
		{
			name: "small-contract", direction: "contract", amount: "small", wantAxis: "horizontal",
			wantNear: 108, wantFar: 162,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			page := gesturePage{}
			h.device.scriptCaptures(gesturePageStep(page))
			start := h.startSession()
			h.armGestureTasks()
			h.device.scriptCaptures(gesturePageStep(page), gesturePageStep(page), gesturePageStep(page))
			operation := protocol.Operation{
				Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200},
				Direction: tc.direction, Amount: tc.amount,
			}
			result := h.actP(t, "", start.Observation.ID, operation)
			if result.Outcome != OutcomeExecuted {
				t.Fatalf("pinch outcome = %s error %+v", result.Outcome, result.Error)
			}
			calls := gestureCalls(h)
			if len(calls) != 1 {
				t.Fatalf("gesture count = %d, want one", len(calls))
			}
			got := calls[0]
			if got.Kind != "pinch" || got.Axis != tc.wantAxis ||
				got.Near != tc.wantNear || got.Far != tc.wantFar ||
				got.Direction != tc.direction {
				t.Fatalf("gesture = %+v", got)
			}
		})
	}
}

func TestGestureLayoutEndpointsAndTimingPlan(t *testing.T) {
	center := gesturePoint{X: 540, Y: 1200}
	horizontal := layoutGestureAxis(gestureAxisHorizontal, center, 108, 216,
		gestureDirectionExpand, screenRect(), nil)
	if !horizontal.fits || horizontal.blocked {
		t.Fatalf("horizontal layout = %+v", horizontal)
	}
	if horizontal.start1 != (gesturePoint{432, 1200}) || horizontal.end1 != (gesturePoint{324, 1200}) ||
		horizontal.start2 != (gesturePoint{648, 1200}) || horizontal.end2 != (gesturePoint{756, 1200}) {
		t.Fatalf("horizontal endpoints = %+v", horizontal)
	}
	contract := layoutGestureAxis(gestureAxisHorizontal, center, 108, 162,
		gestureDirectionContract, screenRect(), nil)
	if contract.start1 != (gesturePoint{378, 1200}) || contract.end1 != (gesturePoint{432, 1200}) ||
		contract.start2 != (gesturePoint{702, 1200}) || contract.end2 != (gesturePoint{648, 1200}) {
		t.Fatalf("contract endpoints = %+v", contract)
	}
	vertical := layoutGestureAxis(gestureAxisVertical, center, 108, 162,
		gestureDirectionExpand, screenRect(), nil)
	if vertical.start1 != (gesturePoint{540, 1092}) || vertical.end1 != (gesturePoint{540, 1038}) ||
		vertical.start2 != (gesturePoint{540, 1308}) || vertical.end2 != (gesturePoint{540, 1362}) {
		t.Fatalf("vertical endpoints = %+v", vertical)
	}
}

func TestGesturePinchNarrowHorizontalFallsBackToVertical(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{window: gestureWindowWithTouchable(device.Rect{Left: 400, Top: 0, Right: 690, Bottom: 2400})}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	h.device.scriptCaptures(gesturePageStep(page), gesturePageStep(page), gesturePageStep(page))
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200},
		Direction: "expand", Amount: "normal",
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("pinch outcome = %s error %+v", result.Outcome, result.Error)
	}
	got := gestureCalls(h)[0]
	if got.Axis != "vertical" || got.Near != 108 || got.Far != 216 {
		t.Fatalf("gesture = %+v, want vertical normal plan", got)
	}
}

func TestGestureNormalRejectedWhenOnlySmallFits(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{window: gestureWindowWithTouchable(device.Rect{Left: 373, Top: 973, Right: 707, Bottom: 1400})}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200},
		Direction: "expand", Amount: "normal",
	})
	requireNotExecuted(t, result, protocol.CodeNoSafeTrajectory)
	if reason, _ := result.Error.Details["reason"].(string); reason != "insufficient_travel" {
		t.Fatalf("reason = %q, want insufficient_travel (%+v)", reason, result.Error)
	}
	requireControlledMessage(t, result.Error.Message,
		"目标窗口内没有可证明的安全手势轨迹"+slimSuffixNoSafeCandidate,
		"com.example", "PRIVACY_CANARY")
	if len(gestureCalls(h)) != 0 {
		t.Fatalf("a static rejection dispatched a gesture")
	}
	if status := gestureObservationStatus(h, start.Observation.ID); status != ObservationReady {
		t.Fatalf("static rejection left O %q, want ready", status)
	}
	// The same O can still plan the smaller tier explicitly.
	h.device.scriptCaptures(gesturePageStep(page), gesturePageStep(page), gesturePageStep(page))
	small := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200},
		Direction: "expand", Amount: "small",
	})
	if small.Outcome != OutcomeExecuted {
		t.Fatalf("small pinch outcome = %s error %+v", small.Outcome, small.Error)
	}
	if got := gestureCalls(h); len(got) != 1 || got[0].Far != 162 {
		t.Fatalf("small gesture = %+v", got)
	}
}

func TestGestureLocalOverlapBothAxesWarns(t *testing.T) {
	h := newHarness(t)
	// Two clickable obstacles cover the normal far segments on both axes but
	// not the center.
	extra := []device.RawNode{
		{
			Parent: 1, Depth: 2, RawBounds: device.Rect{Left: 300, Top: 1190, Right: 340, Bottom: 1210},
			Bounds:  device.Rect{Left: 300, Top: 1190, Right: 340, Bottom: 1210},
			Visible: true, ClassName: "android.widget.Button", Package: "com.example",
			HasEnabled: true, Enabled: true, HasClickable: true, Clickable: true,
		},
		{
			Parent: 1, Depth: 2, RawBounds: device.Rect{Left: 530, Top: 975, Right: 550, Bottom: 995},
			Bounds:  device.Rect{Left: 530, Top: 975, Right: 550, Bottom: 995},
			Visible: true, ClassName: "android.widget.Button", Package: "com.example",
			HasEnabled: true, Enabled: true, HasClickable: true, Clickable: true,
		},
	}
	page := gesturePage{extra: extra}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200},
		Direction: "expand", Amount: "normal",
	})
	if result.Outcome != OutcomeExecuted || len(gestureCalls(h)) != 1 || len(result.Warnings) != 1 || result.Warnings[0].Code != "overlapped_trajectory" {
		t.Fatalf("local overlap: %+v", result)
	}

}

func TestGestureAmbiguousTopWindowRejected(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{}
	step := gesturePageStep(page)
	conflict := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := step(f, display)
		if err != nil {
			return capture, err
		}
		second := device.WindowFact{
			ID: 13, Type: 1, Layer: 2, Package: "com.example",
			Bounds: screenRect(), Touchable: screenRect(), SingleRect: true,
		}
		capture.Windows = append(capture.Windows, second)
		return capture, nil
	}
	h.device.scriptCaptures(conflict)
	start := h.startSession()
	h.armGestureTasks()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	requireNotExecuted(t, result, protocol.CodeAmbiguousPoint)
	if status := gestureObservationStatus(h, start.Observation.ID); status != ObservationReady {
		t.Fatalf("O status = %q, want ready", status)
	}
}

func TestGestureMissingDisplayEvidenceRejected(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{evidence: device.DisplayEvidence{}}
	// Force a genuinely empty evidence pair.
	step := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := gesturePageStep(page)(f, display)
		if err == nil {
			capture.DisplayEvidence = device.DisplayEvidence{}
		}
		return capture, err
	}
	h.device.scriptCaptures(step)
	start := h.startSession()
	h.armGestureTasks()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	requireNotExecuted(t, result, protocol.CodeDisplayUnavailable)
}

func TestGestureRequiresInputGeneration(t *testing.T) {
	h := newHarness(t)
	h.device.mu.Lock()
	h.device.tasks = nil
	h.device.mu.Unlock()
	// Remove the App's generation from the engine's control snapshot.
	power, keyguard := true, false
	req := &protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: h.appInstance,
		AppVersion: "test", SelectedMode: "virtual", ModeGeneration: h.modeGen,
		ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true,
		PowerInteractive: &power, KeyguardLocked: &keyguard,
		PrimaryDisplay: &protocol.AppDisplay{DisplayID: 0, Width: 1080, Height: 2400,
			Density: 420, Rotation: 0, Generation: h.modeGen},
	}
	if _, apiErr := h.engine.SyncApp(t.Context(), req); apiErr != nil {
		t.Fatalf("sync without input generation rejected: %v", apiErr)
	}
	page := gesturePage{}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	requireNotExecuted(t, result, protocol.CodeDeviceUnavailable)
	if status := gestureObservationStatus(h, start.Observation.ID); status != ObservationReady {
		t.Fatalf("O status = %q, want ready", status)
	}
}

// ---------------------------------------------------------- revalidation

func TestGestureRevalidationSameWindowOwnerChangeAllowed(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{}
	changed := gesturePage{owner: true}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	h.device.scriptCaptures(gesturePageStep(changed))
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	if result.Outcome != OutcomeExecuted || len(gestureCalls(h)) != 1 {
		t.Fatalf("same-window owner change: %+v", result)
	}

}

func TestGestureRevalidationTrajectoryBlockedConsumesO(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{}
	extra := device.RawNode{
		Parent: 1, Depth: 2, RawBounds: device.Rect{Left: 330, Top: 1150, Right: 350, Bottom: 1250},
		Bounds:  device.Rect{Left: 330, Top: 1150, Right: 350, Bottom: 1250},
		Visible: true, ClassName: "android.widget.Button", Package: "com.example",
		HasEnabled: true, Enabled: true, HasClickable: true, Clickable: true,
	}
	changed := gesturePage{extra: []device.RawNode{extra}}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	h.device.scriptCaptures(func(f *fakeDevice, d device.Display) (device.Capture, error) {
		c, e := gesturePageStep(changed)(f, d)
		c.Windows = append(c.Windows, device.WindowFact{ID: 13, Layer: 2, Bounds: extra.Bounds})
		return c, e
	})
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "pinch", Target: &protocol.Target{X: 540, Y: 1200},
		Direction: "expand", Amount: "normal",
	})
	requireNotExecuted(t, result, protocol.CodeTargetChanged)
	if reason, _ := result.Error.Details["reason"].(string); reason != targetChangedReasonTrajectoryBlocked {
		t.Fatalf("reason = %q (%+v)", reason, result.Error)
	}
	if len(gestureCalls(h)) != 0 {
		t.Fatalf("a failed revalidation dispatched a gesture")
	}
}

// -------------------------------------------------------------- dispatch

func TestGestureReceiptProjection(t *testing.T) {
	cases := []struct {
		name    string
		receipt device.GestureReceipt
		outcome string
		code    string
	}{
		{"not-dispatched", device.GestureReceiptNotDispatched, OutcomeNotExecuted, protocol.CodeDeviceUnavailable},
		{"unknown", device.GestureReceiptUnknown, OutcomeUncertain, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			page := gesturePage{}
			receipt := tc.receipt
			h.device.mu.Lock()
			h.device.gestureReceipt = &receipt
			h.device.mu.Unlock()
			h.device.scriptCaptures(gesturePageStep(page))
			start := h.startSession()
			h.armGestureTasks()
			h.device.scriptCaptures(gesturePageStep(page), gesturePageStep(page), gesturePageStep(page))
			result := h.actP(t, "", start.Observation.ID, protocol.Operation{
				Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
			})
			if result.Outcome != tc.outcome {
				t.Fatalf("outcome = %s error %+v, want %s", result.Outcome, result.Error, tc.outcome)
			}
			if tc.code != "" && (result.Error == nil || result.Error.Code != tc.code) {
				t.Fatalf("error = %+v, want code %s", result.Error, tc.code)
			}
		})
	}
}

func TestGestureSyncRejectsInvalidInputGeneration(t *testing.T) {
	h := newHarness(t)
	power, keyguard := true, false
	req := &protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: h.appInstance,
		AppVersion: "test", SelectedMode: "virtual", ModeGeneration: h.modeGen,
		ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true,
		PowerInteractive: &power, KeyguardLocked: &keyguard,
		InputGeneration: "not-a-uuid", HasInputGeneration: true,
	}
	if _, apiErr := h.engine.SyncApp(t.Context(), req); apiErr == nil ||
		apiErr.Code != protocol.CodeInvalidRequest {
		t.Fatalf("invalid input_generation was not rejected: %+v", apiErr)
	}
}

func TestGestureDisplayConflictRejectedAfterClaim(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{}
	base := gesturePageStep(page)
	conflict := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := base(f, display)
		if err != nil {
			return capture, err
		}
		capture.DisplayEvidence.After.UniqueID = "local:other"
		capture.DisplayEvidence.Conflict = true
		return capture, nil
	}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	h.device.scriptCaptures(conflict)
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	requireNotExecuted(t, result, protocol.CodeStaleScreen)
	if status := gestureObservationStatus(h, start.Observation.ID); status == ObservationReady {
		t.Fatal("conflict after claim left the observation ready")
	}
}

func TestGestureWindowIdentitySurvivesEnumerationOrder(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{}
	base := gesturePageStep(page)
	withLowerWindow := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := base(f, display)
		if err != nil {
			return capture, err
		}
		lower := device.WindowFact{
			ID: 20, Type: 2, Layer: 1, Package: "",
			Bounds: device.Rect{Right: 1080, Bottom: 100}, Touchable: device.Rect{Right: 1080, Bottom: 100},
			SingleRect: true,
		}
		capture.Windows = append([]device.WindowFact{lower}, capture.Windows...)
		return capture, nil
	}
	h.device.scriptCaptures(withLowerWindow, withLowerWindow, withLowerWindow)
	start := h.startSession()
	h.armGestureTasks()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %s error %+v", result.Outcome, result.Error)
	}
}

func TestGestureRevalidationWindowReplacementRejected(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{}
	base := gesturePageStep(page)
	replaced := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := base(f, display)
		if err != nil {
			return capture, err
		}
		capture.Windows[0].ID = 13
		for index := range capture.Nodes {
			if capture.Nodes[index].HasWindowID {
				capture.Nodes[index].WindowID = 13
			}
		}
		return capture, nil
	}
	h.device.scriptCaptures(base)
	start := h.startSession()
	h.armGestureTasks()
	h.device.scriptCaptures(replaced)
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	requireNotExecuted(t, result, protocol.CodeTargetChanged)
	if reason, _ := result.Error.Details["reason"].(string); reason != targetChangedReasonPointChanged {
		t.Fatalf("reason = %q", reason)
	}
	if len(gestureCalls(h)) != 0 {
		t.Fatalf("a replaced window dispatched a gesture")
	}
}

func TestGestureRejectsNonApplicationWindowType(t *testing.T) {
	h := newHarness(t)
	page := gesturePage{window: device.WindowFact{
		ID: 12, Type: 3, Layer: 9, Package: "com.example",
		Bounds: screenRect(), Touchable: screenRect(), SingleRect: true,
	}}
	h.device.scriptCaptures(gesturePageStep(page))
	start := h.startSession()
	h.armGestureTasks()
	result := h.actP(t, "", start.Observation.ID, protocol.Operation{
		Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
	})
	requireNotExecuted(t, result, protocol.CodeInvalidTarget)
	if reason, _ := result.Error.Details["reason"].(string); reason != "no_geometry" {
		t.Fatalf("reason = %q", reason)
	}
	if status := gestureObservationStatus(h, start.Observation.ID); status != ObservationReady {
		t.Fatalf("O status = %q, want ready", status)
	}
}
