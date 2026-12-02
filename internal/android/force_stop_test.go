package android

import (
	"strconv"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// A force-stop is never replayed: every case also counts the dispatched
// commands at the short-command boundary.

func forceStopDevice(t *testing.T, transcript string) (*Device, *transcriptExecutor) {
	t.Helper()
	d := newStubDevice(t, transcript)
	return d, d.exec.(*transcriptExecutor)
}

// TestForceStopPackageDispatchesExactCommand proves one call is one exact
// `am force-stop --user <id> <pkg>` dispatch, with no second invocation.
func TestForceStopPackageDispatchesExactCommand(t *testing.T) {
	cases := []struct {
		name string
		user int
		want string
	}{
		{"user zero", 0, "am force-stop --user 0 'com.example.app'"},
		{"user ten", 10, "am force-stop --user 10 'com.example.app'"},
		{"user with many digits", 999, "am force-stop --user 999 'com.example.app'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, scripted := forceStopDevice(t, "force-stop")
			got, err := d.ForceStopPackage(t.Context(), "com.example.app", tc.user)
			if err != nil {
				t.Fatalf("ForceStopPackage: %v", err)
			}
			if got.Receipt != device.DispatchTerminated || !got.HasExitCode || got.ExitCode != 0 {
				t.Fatalf("result=%+v", got)
			}
			if scripted.callCount() != 1 || scripted.commands[0] != tc.want {
				t.Fatalf("commands=%q want [%q]", scripted.commands, tc.want)
			}
		})
	}
}

// TestForceStopPackageNonZeroExitIsCompleted proves a device-side failure is a
// terminated command with its exit status, never an unknown receipt and never a
// second dispatch.
func TestForceStopPackageNonZeroExitIsCompleted(t *testing.T) {
	d, scripted := forceStopDevice(t, "force-stop-exit")
	got, err := d.ForceStopPackage(t.Context(), "com.example.app", 0)
	if err != nil {
		t.Fatalf("a completed non-zero exit is a fact, not a transport error: %v", err)
	}
	if got.Receipt != device.DispatchTerminated || !got.HasExitCode || got.ExitCode != 5 {
		t.Fatalf("result=%+v", got)
	}
	if scripted.callCount() != 1 {
		t.Fatalf("calls=%d want one", scripted.callCount())
	}
}

// TestForceStopPackageTransportFailureIsUnknown proves a transport failure after
// start stays an unknown receipt: nothing at the command boundary proved the
// force-stop landed.
func TestForceStopPackageTransportFailureIsUnknown(t *testing.T) {
	d, _ := forceStopDevice(t, "force-stop-transport")
	got, err := d.ForceStopPackage(t.Context(), "com.example.app", 0)
	if got.Receipt != device.DispatchUnknown {
		t.Fatalf("receipt=%d", got.Receipt)
	}
	if CodeOf(err) != CodeTransport {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
	if got.HasExitCode || got.ExitCode != 0 {
		t.Fatalf("an unknown receipt carries no exit status: %+v", got)
	}
}

// TestForceStopPackageRequiresReceiptCapability proves the composed command is
// never sent before the transport proved it reports a remote exit.
func TestForceStopPackageRequiresReceiptCapability(t *testing.T) {
	d, scripted := forceStopDevice(t, "force-stop")
	scripted.InvalidateReceiptCapability(t.Context())
	got, err := d.ForceStopPackage(t.Context(), "com.example.app", 0)
	if got.Receipt != device.DispatchNotDispatched {
		t.Fatalf("receipt=%d", got.Receipt)
	}
	if CodeOf(err) != CodeAvailability {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
	if scripted.callCount() != 0 {
		t.Fatal("a refused dispatch must not run a shell command")
	}
}

func TestForceStopPackageRejectsInvalidArguments(t *testing.T) {
	cases := []struct {
		name string
		pkg  string
		user int
	}{
		{"invalid package", "com.example app", 0},
		{"empty package", "", 0},
		{"negative user", "com.example.app", -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, scripted := forceStopDevice(t, "force-stop")
			got, err := d.ForceStopPackage(t.Context(), tc.pkg, tc.user)
			if got.Receipt != device.DispatchNotDispatched || CodeOf(err) != CodeInvalidArgs {
				t.Fatalf("receipt=%d code=%q err=%v", got.Receipt, CodeOf(err), err)
			}
			if got.HasExitCode {
				t.Fatalf("a refused dispatch carries no exit status: %+v", got)
			}
			if scripted.callCount() != 0 {
				t.Fatal("a refused dispatch must not run a shell command")
			}
		})
	}
}

func TestForceStopPackageNilDevice(t *testing.T) {
	var d *Device
	got, err := d.ForceStopPackage(t.Context(), "com.example.app", 0)
	if got.Receipt != device.DispatchNotDispatched || CodeOf(err) != CodeInvalidArgs {
		t.Fatalf("receipt=%d code=%q err=%v", got.Receipt, CodeOf(err), err)
	}
}

// TestForceStopPackageUserAppearsInCommandOnlyAsADecimal proves the user
// component of the command is a bare decimal integer, so a caller cannot smuggle
// shell text through it.
func TestForceStopPackageUserAppearsInCommandOnlyAsADecimal(t *testing.T) {
	d, scripted := forceStopDevice(t, "force-stop")
	if _, err := d.ForceStopPackage(t.Context(), "com.example.app", 10); err != nil {
		t.Fatalf("ForceStopPackage: %v", err)
	}
	if scripted.callCount() != 1 ||
		scripted.commands[0] != "am force-stop --user "+strconv.Itoa(10)+" 'com.example.app'" {
		t.Fatalf("commands=%q", scripted.commands)
	}
}
