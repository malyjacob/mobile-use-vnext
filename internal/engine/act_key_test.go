package engine

import (
	"context"
	"slices"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestSettleKeyExpansion pins the widened convergence matrix: editing, cursor,
// clipboard and alphanumeric keys stay in the light tier; navigation keys and
// every CTRL/ALT/META combination keep the ordinary tier.
func TestSettleKeyExpansion(t *testing.T) {
	cases := []struct {
		operation protocol.Operation
		want      string
	}{
		{protocol.Operation{Type: "key", Key: "DPAD_LEFT"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "DPAD_RIGHT"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "FORWARD_DEL"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "MOVE_HOME"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "MOVE_END"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "PAGE_UP"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "PAGE_DOWN"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "SPACE"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "COPY"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "CUT"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "PASTE"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "A"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "0"}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "ENTER", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "TAB", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "DPAD_LEFT", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "A", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionKeyEdit},
		{protocol.Operation{Type: "key", Key: "DPAD_CENTER"}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "MENU"}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "SEARCH"}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "A", Modifiers: []string{"CTRL"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "A", Modifiers: []string{"ALT"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "A", Modifiers: []string{"META"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "DPAD_LEFT", Modifiers: []string{"CTRL", "SHIFT"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "BACK", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "ESCAPE", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "MENU", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "SEARCH", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionAct},
		{protocol.Operation{Type: "key", Key: "DPAD_CENTER", Modifiers: []string{"SHIFT"}, HasModifiers: true}, settleActionAct},
	}
	for _, testCase := range cases {
		operation := testCase.operation
		if got := settleActionForOperation(&operation); got != testCase.want {
			t.Fatalf("%s %v action = %q, want %q", operation.Key, operation.Modifiers, got, testCase.want)
		}
	}
}

// TestControlKeySummaryMasking proves the control summary never publishes a
// single typed character and keeps the canonical combination order.
func TestControlKeySummaryMasking(t *testing.T) {
	cases := []struct {
		key       string
		modifiers []string
		want      string
	}{
		{"A", nil, "CHAR"},
		{"Z", nil, "CHAR"},
		{"A", []string{"SHIFT"}, "CHAR"},
		{"0", nil, "DIGIT"},
		{"9", []string{"SHIFT"}, "DIGIT"},
		{"A", []string{"CTRL"}, "CTRL+A"},
		{"A", []string{"SHIFT", "CTRL"}, "CTRL+SHIFT+A"},
		{"ENTER", []string{"SHIFT"}, "SHIFT+ENTER"},
		{"ENTER", nil, "ENTER"},
		{"DPAD_LEFT", nil, "DPAD_LEFT"},
		{"DPAD_LEFT", []string{"CTRL", "SHIFT"}, "CTRL+SHIFT+DPAD_LEFT"},
		{"COPY", nil, "COPY"},
	}
	for _, testCase := range cases {
		if got := controlKeySummary(testCase.key, testCase.modifiers); got != testCase.want {
			t.Fatalf("summary(%s,%v) = %q, want %q", testCase.key,
				testCase.modifiers, got, testCase.want)
		}
	}
	if activity := controlActBaseActivity(&protocol.Operation{
		Type: "key", Key: "A", Modifiers: []string{"SHIFT"}, HasModifiers: true,
	}); activity.Key != "CHAR" {
		t.Fatalf("base activity key = %q, want CHAR", activity.Key)
	}
}

// TestStaticActKeyDisplayGate pins the pre-claim display gate: HOME,
// APP_SWITCH and META combinations need the shared primary display, while the
// primary display admits META.
func TestStaticActKeyDisplayGate(t *testing.T) {
	virtual := &observationState{Screen: device.Display{ID: 12, Rotation: 0}}
	primary := &observationState{Screen: device.Display{ID: 0, Rotation: 0}}
	cases := []struct {
		name      string
		obs       *observationState
		operation protocol.Operation
		wantCode  string
	}{
		{"virtual home", virtual, protocol.Operation{Type: "key", Key: "HOME"}, protocol.CodeInvalidKey},
		{"virtual app switch", virtual, protocol.Operation{Type: "key", Key: "APP_SWITCH"}, protocol.CodeInvalidKey},
		{"virtual meta", virtual, protocol.Operation{Type: "key", Key: "A",
			Modifiers: []string{"META"}, HasModifiers: true}, protocol.CodeInvalidKey},
		{"virtual meta combination", virtual, protocol.Operation{Type: "key", Key: "DPAD_LEFT",
			Modifiers: []string{"CTRL", "META"}, HasModifiers: true}, protocol.CodeInvalidKey},
		{"primary meta", primary, protocol.Operation{Type: "key", Key: "A",
			Modifiers: []string{"META"}, HasModifiers: true}, ""},
		{"virtual ctrl", virtual, protocol.Operation{Type: "key", Key: "A",
			Modifiers: []string{"CTRL"}, HasModifiers: true}, ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			operation := testCase.operation
			_, _, apiErr := staticActContentCheck(testCase.obs, &operation)
			if testCase.wantCode == "" {
				if apiErr != nil {
					t.Fatalf("static check rejected: %+v", apiErr)
				}
				return
			}
			if apiErr == nil || apiErr.Code != testCase.wantCode {
				t.Fatalf("static check = %+v, want %s", apiErr, testCase.wantCode)
			}
		})
	}
}

// TestActKeyForwardsCanonicalModifiers proves the device call receives the
// canonical order and the caller's request is not mutated.
func TestActKeyForwardsCanonicalModifiers(t *testing.T) {
	h := newHarness(t)
	started := h.startSession()
	request := &protocol.ActRequest{
		Reference: started.Observation.ID,
		Operation: protocol.Operation{
			Type: "key", Key: "A", Modifiers: []string{"SHIFT", "CTRL"}, HasModifiers: true,
		},
	}
	result, apiErr := h.engine.Act(context.Background(), "agent", "", request)
	if apiErr != nil {
		t.Fatalf("act rejected at admission: %v", apiErr)
	}
	if result == nil || result.Outcome != OutcomeExecuted {
		t.Fatalf("result = %+v, want executed", result)
	}
	if len(h.device.keys) != 1 || h.device.keys[0] != "A" {
		t.Fatalf("device keys = %v, want [A]", h.device.keys)
	}
	if len(h.device.keyModifiers) != 1 ||
		!slices.Equal(h.device.keyModifiers[0], []string{"CTRL", "SHIFT"}) {
		t.Fatalf("device modifiers = %v, want [[CTRL SHIFT]]", h.device.keyModifiers)
	}
	if !slices.Equal(request.Operation.Modifiers, []string{"SHIFT", "CTRL"}) {
		t.Fatalf("caller request mutated: %v", request.Operation.Modifiers)
	}
}

// TestActKeyMetaRejectedBeforeClaimOnVirtualDisplay proves a static META
// rejection still leaves the O ready and dispatches nothing.
func TestActKeyMetaRejectedBeforeClaimOnVirtualDisplay(t *testing.T) {
	h := newHarness(t)
	started := h.startSession()
	observationID := started.Observation.ID
	result, apiErr := h.engine.Act(context.Background(), "agent", "",
		&protocol.ActRequest{Reference: observationID, Operation: protocol.Operation{
			Type: "key", Key: "A", Modifiers: []string{"META"}, HasModifiers: true,
		}})
	if apiErr != nil {
		t.Fatalf("act rejected at admission: %v", apiErr)
	}
	if result == nil || result.Outcome != OutcomeNotExecuted ||
		result.Error == nil || result.Error.Code != protocol.CodeInvalidKey {
		t.Fatalf("result = %+v, want not_executed unsupported_key", result)
	}
	h.engine.mu.Lock()
	status := h.engine.observations[observationID].Status
	h.engine.mu.Unlock()
	if status != ObservationReady {
		t.Fatalf("O status = %q, want ready", status)
	}
	if len(h.device.keys) != 0 {
		t.Fatalf("device keys = %v, want none", h.device.keys)
	}
}
