package android

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// Device-level check of the short-command boundary. It runs only when an
// operator names one explicitly selected device, so the ordinary test run never
// touches hardware. The probe package and its APK are build products; the setup
// and teardown steps live in the stage verification record, not in this test.
const (
	liveADBSerialEnv   = "MOBILE_USE_LIVE_ADB_SERIAL"
	liveADBPathEnv     = "MOBILE_USE_LIVE_ADB_PATH"
	liveProbePackage   = "com.mobileuse.probe"
	liveProbeComponent = liveProbePackage + "/.ProbeActivity"
	liveCommandTimeout = 20 * time.Second
	liveOverallTimeout = 3 * time.Minute
	// liveRemovalSettle bounds the wait for the ROM to finish one task removal.
	liveRemovalSettle = 3 * time.Second
)

// liveRecorder wraps the real ADB executor and records the boundary facts a
// device check has to prove: how often the capability was verified and which
// receipt each command returned. Execution itself is never replaced.
type liveRecorder struct {
	inner         shortCommandExecutor
	verifications int
	receipted     int
	receipts      []device.DispatchReceipt
}

func (r *liveRecorder) RunShell(ctx context.Context, timeout time.Duration, command string) (ShellResult, error) {
	return r.inner.RunShell(ctx, timeout, command)
}

func (r *liveRecorder) VerifyReceiptCapability(ctx context.Context) error {
	r.verifications++
	return r.inner.VerifyReceiptCapability(ctx)
}

func (r *liveRecorder) InvalidateReceiptCapability(ctx context.Context) {
	r.inner.InvalidateReceiptCapability(ctx)
}

func (r *liveRecorder) RunReceipted(ctx context.Context, timeout time.Duration, command string) (
	ShellResult, device.DispatchReceipt, error,
) {
	r.receipted++
	result, receipt, err := r.inner.RunReceipted(ctx, timeout, command)
	r.receipts = append(r.receipts, receipt)
	return result, receipt, err
}

// TestLiveADBReceiptBoundary proves the receipt boundary on one real device:
// identity, a primary-display launch, a focus, one tap, one task removal and the
// adapter-level force-stop. Stop and exact-PID signalling stay out of scope on a
// no-root phone; they are covered by the stubbed unit and engine regressions.
func TestLiveADBReceiptBoundary(t *testing.T) {
	serial := os.Getenv(liveADBSerialEnv)
	if serial == "" {
		t.Skip("set " + liveADBSerialEnv + " to run the live ADB boundary check")
	}
	adbPath := os.Getenv(liveADBPathEnv)
	if adbPath == "" {
		adbPath = defaultADBPath
	}
	d, err := New(Config{AdbPath: adbPath, Serial: serial, Timeout: liveCommandTimeout}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	recorder := &liveRecorder{inner: d.executor()}
	d.exec = recorder

	ctx, cancel := context.WithTimeout(context.Background(), liveOverallTimeout)
	defer cancel()

	identity, err := d.ExecutionIdentity(ctx)
	if err != nil {
		t.Fatalf("ExecutionIdentity: %v", err)
	}
	if identity.DeviceID == "" || !bootIDPattern.MatchString(identity.BootID) {
		t.Fatal("the device identity is unusable")
	}
	if recorder.verifications != 1 || recorder.receipted != 2 {
		t.Fatalf("identity boundary: verifications=%d receipted=%d", recorder.verifications, recorder.receipted)
	}
	if got := d.shellV2Confirmed(); !got {
		t.Fatal("the capability stays unconfirmed after a successful identity read")
	}

	launch, err := d.LaunchApp(ctx, 0, liveProbeComponent)
	if err != nil || launch.Receipt != device.DispatchTerminated {
		t.Fatalf("LaunchApp: %+v err=%v", launch, err)
	}
	if launch.State != device.LaunchAccepted && launch.State != device.LaunchUnknown {
		t.Fatalf("launch state=%v, want accepted or unknown", launch.State)
	}
	taskID, complete := liveTaskOnPrimary(ctx, t, d)
	if !complete {
		t.Fatal("the task enumeration was incomplete")
	}
	if taskID == 0 {
		t.Fatal("the probe task is not listed on the primary display")
	}

	if receipt, err := d.FocusTask(ctx, taskID); err != nil || receipt != device.DispatchTerminated {
		t.Fatalf("FocusTask: receipt=%d err=%v", receipt, err)
	}

	width, height, _, err := d.LogicalSize(ctx)
	if err != nil {
		t.Fatalf("LogicalSize: %v", err)
	}
	// The probe page stacks its controls at the top; the tail of the content is
	// blank, so the tap has no handler and no navigation side effect.
	tapX, tapY := width/2, height-height/20
	if receipt, err := d.Tap(ctx, 0, tapX, tapY); err != nil || receipt != device.DispatchTerminated {
		t.Fatalf("Tap: receipt=%d err=%v", receipt, err)
	}

	removed, err := d.RemoveTask(ctx, taskID)
	if err != nil || removed.Receipt != device.DispatchTerminated {
		t.Fatalf("RemoveTask: %+v err=%v", removed, err)
	}
	// The command boundary does not prove the task is gone; the ROM finishes the
	// removal asynchronously, so the confirmation is polled within a bound.
	settleStarted := time.Now()
	deadline := settleStarted.Add(liveRemovalSettle)
	var remaining int
	for {
		var completeAfter bool
		remaining, completeAfter = liveTaskOnPrimary(ctx, t, d)
		if !completeAfter {
			t.Fatal("the post-removal task enumeration was incomplete")
		}
		if remaining == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the task %d is still listed after removal", remaining)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("removal settled after %v", time.Since(settleStarted))

	stopped, err := d.ForceStopPackage(ctx, liveProbePackage, 0)
	if err != nil || stopped.Receipt != device.DispatchTerminated || !stopped.HasExitCode {
		t.Fatalf("ForceStopPackage: %+v err=%v", stopped, err)
	}
	t.Logf("boundary receipts: identity=%d launch=%d focus/remove/tap=%d force-stop-exit=%d",
		recorder.receipted, launch.Receipt, removed.Receipt, stopped.ExitCode)
}

// liveTaskOnPrimary returns the first task of the probe package on the primary
// display. It reports the enumeration completeness separately, because an
// incomplete listing can never prove a task absent.
func liveTaskOnPrimary(ctx context.Context, t *testing.T, d *Device) (int, bool) {
	t.Helper()
	snapshot, err := d.TaskSnapshot(ctx)
	if err != nil {
		t.Fatalf("TaskSnapshot: %v", err)
	}
	for _, task := range snapshot.Tasks {
		if task.Package == liveProbePackage && task.DisplayID == 0 {
			return task.TaskID, snapshot.Complete
		}
	}
	return 0, snapshot.Complete
}
