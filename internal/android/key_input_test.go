package android

import (
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// TestKeyInputArgvAddsKeycodePrefix is the reverse control for the numeric
// keycode trap: bare "0" and "3" must never reach input keyevent unchanged.
func TestKeyInputArgvAddsKeycodePrefix(t *testing.T) {
	cases := []struct {
		key  string
		want []string
	}{
		{"0", []string{"input", "-d", "0", "keyevent", "KEYCODE_0"}},
		{"3", []string{"input", "-d", "12", "keyevent", "KEYCODE_3"}},
		{"BACK", []string{"input", "-d", "12", "keyevent", "KEYCODE_BACK"}},
		{"A", []string{"input", "-d", "12", "keyevent", "KEYCODE_A"}},
		{"FORWARD_DEL", []string{"input", "-d", "12", "keyevent", "KEYCODE_FORWARD_DEL"}},
	}
	for _, testCase := range cases {
		displayID := 12
		if testCase.key == "0" {
			displayID = 0
		}
		argv, err := inputArgv(device.InputKey, displayID, 0, 0, 0, 0, 0, testCase.key, nil)
		if err != nil {
			t.Fatalf("inputArgv(%s): %v", testCase.key, err)
		}
		if !reflect.DeepEqual(argv, testCase.want) {
			t.Fatalf("inputArgv(%s) = %v, want %v", testCase.key, argv, testCase.want)
		}
	}
}

// TestKeyInputArgvCombination pins the canonical modifier mapping and order.
func TestKeyInputArgvCombination(t *testing.T) {
	argv, err := inputArgv(device.InputKey, 12, 0, 0, 0, 0, 0, "A",
		[]string{"SHIFT", "CTRL"})
	if err != nil {
		t.Fatalf("inputArgv: %v", err)
	}
	want := []string{"input", "-d", "12", "keycombination",
		"KEYCODE_CTRL_LEFT", "KEYCODE_SHIFT_LEFT", "KEYCODE_A"}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("argv = %v, want %v", argv, want)
	}
	argv, err = inputArgv(device.InputKey, 0, 0, 0, 0, 0, 0, "DPAD_LEFT",
		[]string{"META", "CTRL"})
	if err != nil {
		t.Fatalf("inputArgv meta: %v", err)
	}
	want = []string{"input", "-d", "0", "keycombination",
		"KEYCODE_CTRL_LEFT", "KEYCODE_META_LEFT", "KEYCODE_DPAD_LEFT"}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("meta argv = %v, want %v", argv, want)
	}
}

// TestKeyRejectsInvalidBeforeTransport proves invalid keys and modifiers fail
// in the adapter with zero commands dispatched.
func TestKeyRejectsInvalidBeforeTransport(t *testing.T) {
	d := newStubDevice(t, "input")
	scripted := d.exec.(*transcriptExecutor)
	cases := []struct {
		key       string
		modifiers []string
	}{
		{"KEYCODE_BACK", nil},
		{"", nil},
		{"VOLUME_UP", nil},
		{"VOLUME_UP", []string{"CTRL"}},
		{"A", []string{"ctrl"}},
		{"A", []string{"CTRL_LEFT"}},
		{"A", []string{"CTRL", "CTRL"}},
		{"A", []string{"CTRL", "ALT", "SHIFT", "META", "CTRL"}},
		{"HOME", []string{"SHIFT"}},
		{"APP_SWITCH", []string{"META"}},
	}
	for _, testCase := range cases {
		receipt, err := d.Key(generationContext(), 0, testCase.key, testCase.modifiers)
		if CodeOf(err) != CodeInvalidKey {
			t.Fatalf("Key(%q,%v) code = %q error = %v", testCase.key,
				testCase.modifiers, CodeOf(err), err)
		}
		if receipt != device.DispatchNotDispatched {
			t.Fatalf("Key(%q,%v) receipt = %d, want not dispatched", testCase.key,
				testCase.modifiers, receipt)
		}
	}
	if scripted.callCount() != 0 {
		t.Fatalf("invalid key reached transport %d time(s)", scripted.callCount())
	}
}

// TestKeyDispatchCommand proves one admitted combination becomes exactly one
// keycombination command line with the main key last.
func TestKeyDispatchCommand(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "input")
	receipt, err := d.Key(ctx, 12, "A", []string{"SHIFT", "CTRL"})
	if err != nil {
		t.Fatalf("Key: %v (receipt %d)", err, receipt)
	}
	if receipt != device.DispatchTerminated {
		t.Fatalf("receipt = %d, want terminated", receipt)
	}
	scripted := d.exec.(*transcriptExecutor)
	scripted.mu.Lock()
	defer scripted.mu.Unlock()
	if len(scripted.commands) != 1 {
		t.Fatalf("commands = %v, want one", scripted.commands)
	}
	want := "input -d 12 keycombination KEYCODE_CTRL_LEFT KEYCODE_SHIFT_LEFT KEYCODE_A"
	if scripted.commands[0] != want {
		t.Fatalf("command = %q, want %q", scripted.commands[0], want)
	}
}

// TestKeyDispatchSingleCommand proves a bare key is one keyevent command.
func TestKeyDispatchSingleCommand(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "input")
	if _, err := d.Key(ctx, 0, "3", nil); err != nil {
		t.Fatalf("Key: %v", err)
	}
	scripted := d.exec.(*transcriptExecutor)
	scripted.mu.Lock()
	defer scripted.mu.Unlock()
	if len(scripted.commands) != 1 || scripted.commands[0] != "input -d 0 keyevent KEYCODE_3" {
		t.Fatalf("commands = %v", scripted.commands)
	}
}
