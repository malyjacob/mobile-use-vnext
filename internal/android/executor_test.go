package android

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// recordedCall is one call observed at the short-command boundary.
type recordedCall struct {
	method  string
	command string
	timeout time.Duration
}

// recordingExecutor is a test double for shortCommandExecutor. It records every
// call and answers from the same table shape the adb stub uses, so a caller's
// routing, budgets and result mapping can be checked without a device.
type recordingExecutor struct {
	calls   []recordedCall
	answers []stubAnswer

	verifyErr error
	shellErr  error

	receipt    device.DispatchReceipt
	receiptSet bool
	receiptErr error

	invalidations int
}

func (r *recordingExecutor) RunShell(ctx context.Context, timeout time.Duration, command string) (ShellResult, error) {
	r.calls = append(r.calls, recordedCall{method: "shell", command: command, timeout: timeout})
	if err := contextError(ctx); err != nil {
		return ShellResult{}, err
	}
	if r.shellErr != nil {
		return ShellResult{}, r.shellErr
	}
	return answerFor(r.answers, command), nil
}

func (r *recordingExecutor) RunReceipted(ctx context.Context, timeout time.Duration, command string) (
	ShellResult, device.DispatchReceipt, error,
) {
	r.calls = append(r.calls, recordedCall{method: "receipted", command: command, timeout: timeout})
	result := answerFor(r.answers, command)
	receipt := device.DispatchTerminated
	if r.receiptSet {
		receipt = r.receipt
	}
	if r.receiptErr != nil {
		return result, receipt, r.receiptErr
	}
	return result, receipt, nil
}

func (r *recordingExecutor) VerifyReceiptCapability(_ context.Context) error {
	r.calls = append(r.calls, recordedCall{method: "verify"})
	return r.verifyErr
}

func (r *recordingExecutor) InvalidateReceiptCapability(context.Context) {
	r.calls = append(r.calls, recordedCall{method: "invalidate"})
	r.invalidations++
}

// reset drops the recorded calls and keeps the configured answers.
func (r *recordingExecutor) reset() {
	r.calls = nil
	r.invalidations = 0
}

// count returns how often one method ran, with an optional command substring.
func (r *recordingExecutor) count(method, contains string) int {
	total := 0
	for _, call := range r.calls {
		if call.method != method {
			continue
		}
		if contains == "" || strings.Contains(call.command, contains) {
			total++
		}
	}
	return total
}

// find returns the first recorded call of one method carrying the substring.
func (r *recordingExecutor) find(t *testing.T, method, contains string) recordedCall {
	t.Helper()
	for _, call := range r.calls {
		if call.method == method && strings.Contains(call.command, contains) {
			return call
		}
	}
	t.Fatalf("no %s call carrying %q in %+v", method, contains, r.calls)
	return recordedCall{}
}

// answerFor returns the longest-substring answer of one table.
func answerFor(answers []stubAnswer, command string) ShellResult {
	best := stubAnswer{}
	bestLength := -1
	for _, reply := range answers {
		if strings.Contains(command, reply.contains) && len(reply.contains) > bestLength {
			best, bestLength = reply, len(reply.contains)
		}
	}
	return ShellResult{
		Stdout:   []byte(best.stdout),
		Stderr:   []byte(best.stderr),
		ExitCode: best.exit,
	}
}

// routingAnswers covers the reads the routing test needs from RunShell and from
// identity RunReceipted commands.
func routingAnswers() []stubAnswer {
	return []stubAnswer{
		{contains: "getprop ro.serialno", stdout: "device-test\n"},
		{contains: "/proc/sys/kernel/random/boot_id", stdout: testBootID + "\n"},
		{contains: "getprop ro.product.model", stdout: "stub-model\n"},
		{contains: "getprop ro.build.version.release", stdout: "16\n"},
		{contains: "getprop ro.build.version.sdk", stdout: "36\n"},
		{contains: "wm size", stdout: "Physical size: 1080x2400\n"},
		{contains: "wm density", stdout: "Physical density: 450\n"},
		{contains: "am stack list", stdout: launchStackListing},
		{contains: "dumpsys SurfaceFlinger --display-id", stdout: probeSurfaceFlinger},
		{contains: "dumpsys display", stdout: probeDisplay},
		{contains: "sha256sum", stdout: U2JarSHA256 + "  /data/local/tmp/u2.jar\n"},
		{contains: "am start", stdout: "Status: ok\n"},
		{contains: "for p in 101; do",
			stdout: "stat " + processStatFixture(101, "com.example.app", 98765) + "\n"},
		{contains: "grep '^Name:'", stdout: "com.example.app\n10140\n"},
	}
}

// TestExecutorRoutesEveryShortCommand pins which caller reaches which boundary
// method, with which command and budget, and that the final result keeps the
// baseline mapping. Each caller runs once; nothing retries.
func TestExecutorRoutesEveryShortCommand(t *testing.T) {
	newRecording := func() (*Device, *recordingExecutor) {
		d := newStubDevice(t, "input")
		recording := &recordingExecutor{answers: routingAnswers()}
		d.exec = recording
		return d, recording
	}

	t.Run("execution identity", func(t *testing.T) {
		d, recording := newRecording()
		identity, err := d.ExecutionIdentity(t.Context())
		if err != nil {
			t.Fatalf("ExecutionIdentity: %v", err)
		}
		if identity.DeviceID != "device-test" || identity.BootID != testBootID {
			t.Fatalf("identity=%+v", identity)
		}
		if recording.count("verify", "") != 1 || recording.count("receipted", "") != 2 {
			t.Fatalf("calls=%+v, want one verify and two receipted", recording.calls)
		}
		if recording.count("shell", "") != 0 {
			t.Fatalf("identity ran %d plain commands", recording.count("shell", ""))
		}
		if got := recording.find(t, "receipted", "getprop ro.serialno").timeout; got != d.timeout {
			t.Fatalf("serial timeout=%v want %v", got, d.timeout)
		}
	})

	t.Run("identity reads", func(t *testing.T) {
		d, recording := newRecording()
		if _, _, _, _, _, _, err := d.Identity(t.Context()); err != nil {
			t.Fatalf("Identity: %v", err)
		}
		if got := recording.count("shell", ""); got != 5 {
			t.Fatalf("shell calls=%d want 5: %+v", got, recording.calls)
		}
		if recording.count("receipted", "") != 0 {
			t.Fatalf("identity read used a receipted command: %+v", recording.calls)
		}
	})

	t.Run("task snapshot", func(t *testing.T) {
		d, recording := newRecording()
		if _, err := d.TaskList(t.Context()); err != nil {
			t.Fatalf("TaskList: %v", err)
		}
		call := recording.find(t, "shell", "am stack list")
		if call.timeout != d.timeout*2 {
			t.Fatalf("tasks timeout=%v want %v", call.timeout, d.timeout*2)
		}
	})

	t.Run("display probe", func(t *testing.T) {
		d, recording := newRecording()
		if _, err := d.ProbeDisplay(t.Context(), device.DisplayTarget{}); err != nil {
			t.Fatalf("ProbeDisplay: %v", err)
		}
		if got := recording.count("shell", "dumpsys display"); got != 1 {
			t.Fatalf("display reads=%d want 1", got)
		}
		if got := recording.count("shell", "SurfaceFlinger --display-id"); got != 1 {
			t.Fatalf("surface reads=%d want 1", got)
		}
	})

	t.Run("remote hash", func(t *testing.T) {
		d, recording := newRecording()
		if got := d.remoteHashOf(t.Context(), d.remoteJarPath); got != U2JarSHA256 {
			t.Fatalf("remote hash=%q", got)
		}
		if recording.count("shell", "sha256sum") != 1 {
			t.Fatalf("calls=%+v", recording.calls)
		}
	})

	t.Run("input", func(t *testing.T) {
		d, recording := newRecording()
		receipt, err := d.Tap(t.Context(), 61, 10, 20)
		if err != nil || receipt != device.DispatchTerminated {
			t.Fatalf("Tap: receipt=%d err=%v", receipt, err)
		}
		call := recording.find(t, "receipted", "input -d 61 tap")
		if call.command != "input -d 61 tap 10 20" {
			t.Fatalf("command=%q", call.command)
		}
		if call.timeout != d.timeout {
			t.Fatalf("input timeout=%v want %v", call.timeout, d.timeout)
		}
		if recording.count("receipted", "") != 1 {
			t.Fatalf("one tap started %d commands", recording.count("receipted", ""))
		}
	})

	t.Run("force stop", func(t *testing.T) {
		d, recording := newRecording()
		result, err := d.ForceStopPackage(t.Context(), "com.example.app", 0)
		if err != nil || result.Receipt != device.DispatchTerminated || !result.HasExitCode {
			t.Fatalf("ForceStopPackage: %+v err=%v", result, err)
		}
		call := recording.find(t, "receipted", "am force-stop --user 0")
		if call.command != "am force-stop --user 0 'com.example.app'" {
			t.Fatalf("command=%q", call.command)
		}
		if call.timeout != d.processTimeout() {
			t.Fatalf("force-stop timeout=%v want %v", call.timeout, d.processTimeout())
		}
	})

	t.Run("launch", func(t *testing.T) {
		d, recording := newRecording()
		launch, err := d.LaunchApp(t.Context(), 61, "com.example.app/.Main")
		if err != nil || launch.Receipt != device.DispatchTerminated ||
			launch.State != device.LaunchAccepted {
			t.Fatalf("LaunchApp: %+v err=%v", launch, err)
		}
		if recording.find(t, "receipted", "am start -W --display 61").timeout != launchTimeout {
			t.Fatalf("launch budget changed: %+v", recording.calls)
		}
	})

	t.Run("focus and remove", func(t *testing.T) {
		d, recording := newRecording()
		if receipt, err := d.FocusTask(t.Context(), 42); err != nil || receipt != device.DispatchTerminated {
			t.Fatalf("FocusTask: receipt=%d err=%v", receipt, err)
		}
		if recording.find(t, "receipted", "am task focus 42").timeout != taskTimeout {
			t.Fatalf("focus budget changed: %+v", recording.calls)
		}
		recording.reset()
		if result, err := d.RemoveTask(t.Context(), 42); err != nil || result.Receipt != device.DispatchTerminated {
			t.Fatalf("RemoveTask: %+v err=%v", result, err)
		}
		if recording.count("receipted", "am stack remove 42") != 1 {
			t.Fatalf("calls=%+v", recording.calls)
		}
	})

	t.Run("move", func(t *testing.T) {
		d, recording := newRecording()
		result, err := d.MoveTask(t.Context(), 42, 42, 61)
		if err != nil || result.Receipt != device.DispatchTerminated {
			t.Fatalf("MoveTask: %+v err=%v", result, err)
		}
		if recording.count("receipted", "am display move-stack 42 61") != 1 {
			t.Fatalf("calls=%+v", recording.calls)
		}
	})

	t.Run("kill process", func(t *testing.T) {
		d, recording := newRecording()
		receipt, err := d.KillProcess(t.Context(), 101, 98765)
		if err != nil || receipt != device.DispatchTerminated {
			t.Fatalf("KillProcess: receipt=%d err=%v", receipt, err)
		}
		if got := recording.count("shell", ""); got < 2 {
			t.Fatalf("identity re-reads=%d want at least 2", got)
		}
		if recording.count("receipted", "kill -9 101") != 1 {
			t.Fatalf("calls=%+v", recording.calls)
		}
	})
}

// TestExecutorCapabilityGateAndInvalidation pins the caller-owned invalidation
// branches. The executor-owned branches (started-then-failed) use the real ADB
// implementation in TestExecutorStartedFailureInvalidatesCapability.
func TestExecutorCapabilityGateAndInvalidation(t *testing.T) {
	newRecording := func() (*Device, *recordingExecutor) {
		d := newStubDevice(t, "input")
		recording := &recordingExecutor{answers: routingAnswers()}
		d.exec = recording
		return d, recording
	}

	t.Run("verify failure stops before identity commands", func(t *testing.T) {
		d, recording := newRecording()
		recording.verifyErr = newErr(CodeAvailability, "the device does not negotiate shell v2", nil)
		if _, err := d.ExecutionIdentity(t.Context()); CodeOf(err) != CodeAvailability {
			t.Fatalf("code=%q err=%v", CodeOf(err), err)
		}
		if recording.count("receipted", "") != 0 {
			t.Fatalf("identity commands ran after a failed capability check: %+v", recording.calls)
		}
	})

	// ADB never returns a nil error together with a non-terminated receipt; the
	// fake does, as a shape guard for a second transport.
	t.Run("unknown receipt invalidates", func(t *testing.T) {
		d, recording := newRecording()
		recording.receipt = device.DispatchUnknown
		recording.receiptSet = true
		if _, err := d.ExecutionIdentity(t.Context()); CodeOf(err) != CodeAvailability {
			t.Fatalf("code=%q err=%v", CodeOf(err), err)
		}
		if recording.invalidations != 1 {
			t.Fatalf("invalidations=%d want 1", recording.invalidations)
		}
	})

	t.Run("non-zero identity exit invalidates", func(t *testing.T) {
		d, recording := newRecording()
		recording.answers = append([]stubAnswer{
			{contains: "getprop ro.serialno", stdout: "device-test\n", exit: 1},
		}, routingAnswers()...)
		if _, err := d.ExecutionIdentity(t.Context()); CodeOf(err) != CodeAvailability {
			t.Fatalf("code=%q err=%v", CodeOf(err), err)
		}
		if recording.invalidations != 1 {
			t.Fatalf("invalidations=%d want 1", recording.invalidations)
		}
	})

	t.Run("malformed token invalidates", func(t *testing.T) {
		d, recording := newRecording()
		recording.answers = append([]stubAnswer{
			{contains: "getprop ro.serialno", stdout: "device test\n"},
		}, routingAnswers()...)
		if _, err := d.ExecutionIdentity(t.Context()); CodeOf(err) != CodeAvailability {
			t.Fatalf("code=%q err=%v", CodeOf(err), err)
		}
		if recording.invalidations != 1 {
			t.Fatalf("invalidations=%d want 1", recording.invalidations)
		}
	})

	t.Run("malformed boot id invalidates", func(t *testing.T) {
		d, recording := newRecording()
		recording.answers = append([]stubAnswer{
			{contains: "/proc/sys/kernel/random/boot_id", stdout: "not-a-boot-id\n"},
		}, routingAnswers()...)
		if _, err := d.ExecutionIdentity(t.Context()); CodeOf(err) != CodeAvailability {
			t.Fatalf("code=%q err=%v", CodeOf(err), err)
		}
		if recording.invalidations != 1 {
			t.Fatalf("invalidations=%d want 1", recording.invalidations)
		}
	})
}

// TestExecutorStartedFailureInvalidatesCapability uses the real ADB executor
// against the stubbed adb process. The capability must be cleared only after a
// command that crossed Start, and each capability-verification failure branch
// must clear it too. Every branch starts from a confirmed capability, because a
// fresh Device is already unconfirmed.
func TestExecutorStartedFailureInvalidatesCapability(t *testing.T) {
	t.Run("started then transport failure", func(t *testing.T) {
		d := newStubDevice(t, "input-transport")
		d.setShellV2(true)
		receipt, err := d.Tap(t.Context(), 61, 10, 20)
		if receipt != device.DispatchUnknown || CodeOf(err) != CodeTransport {
			t.Fatalf("receipt=%d code=%q err=%v", receipt, CodeOf(err), err)
		}
		if d.shellV2Confirmed() {
			t.Fatal("a started transport failure must clear the capability")
		}
	})

	t.Run("started then cancelled", func(t *testing.T) {
		d := newStubDevice(t, "hang")
		d.setShellV2(true)
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		receipt, err := d.Tap(ctx, 61, 10, 20)
		if receipt != device.DispatchUnknown || CodeOf(err) != CodeCancelled {
			t.Fatalf("receipt=%d code=%q err=%v", receipt, CodeOf(err), err)
		}
		if d.shellV2Confirmed() {
			t.Fatal("a cancelled dispatch must clear the capability")
		}
	})

	for _, testCase := range []struct {
		transcript string
		code       string
	}{
		{"features-missing", CodeAvailability},
		{"features-partial", CodeAvailability},
		{"features-exit", CodeAvailability},
		// An adb diagnostic stays a transport error instead of being rewritten
		// as an availability fact; the capability is cleared either way.
		{"features-transport", CodeTransport},
	} {
		t.Run("verify "+testCase.transcript, func(t *testing.T) {
			d := newStubDevice(t, testCase.transcript)
			d.setShellV2(true)
			if _, err := d.ExecutionIdentity(t.Context()); CodeOf(err) != testCase.code {
				t.Fatalf("code=%q err=%v want %s", CodeOf(err), err, testCase.code)
			}
			if d.shellV2Confirmed() {
				t.Fatal("a failed capability check must clear the capability")
			}
		})
	}

	t.Run("verify missing executable", func(t *testing.T) {
		d, err := New(Config{AdbPath: "definitely-not-adb-xyz" + exeSuffix(), Serial: "s"}, nil)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		d.setShellV2(true)
		if _, err := d.ExecutionIdentity(t.Context()); CodeOf(err) != CodeAvailability {
			t.Fatalf("code=%q err=%v", CodeOf(err), err)
		}
		if d.shellV2Confirmed() {
			t.Fatal("an unresolvable adb executable must clear the capability")
		}
	})
}

// TestPreDispatchCancelIsNotDispatched covers the stage exit requirement that a
// cancel before dispatch reaches no device command and keeps the capability.
func TestPreDispatchCancelIsNotDispatched(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	d := newStubDevice(t, "input")
	d.testEnv = append(d.testEnv, "MOBILE_USE_FAKE_ADB_CALLS="+calls)
	d.setShellV2(true)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	receipt, err := d.Tap(ctx, 61, 10, 20)
	if receipt != device.DispatchNotDispatched || CodeOf(err) != CodeCancelled {
		t.Fatalf("Tap: receipt=%d code=%q err=%v", receipt, CodeOf(err), err)
	}
	forced, err := d.ForceStopPackage(ctx, "com.example.app", 0)
	if forced.Receipt != device.DispatchNotDispatched || CodeOf(err) != CodeCancelled {
		t.Fatalf("ForceStopPackage: %+v code=%q err=%v", forced, CodeOf(err), err)
	}
	if !d.shellV2Confirmed() {
		t.Fatal("a pre-dispatch cancel must keep the capability")
	}
	if raw, readErr := os.ReadFile(calls); readErr == nil && len(raw) != 0 {
		t.Fatalf("pre-dispatch cancel reached the transport %d time(s)", len(raw))
	}
}
