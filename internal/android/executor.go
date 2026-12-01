package android

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// shortCommandExecutor is the internal boundary for one-shot Android commands.
//
// Every short command of the adapter crosses exactly one of these methods, so a
// second transport can replace the implementation without touching a caller.
// The interface carries no stdin, no long-lived process and no image bytes: the
// managed shell, the uiautomator server and screenshots keep their own paths.
//
// The boundary reports only what the transport proves. RunShell returns device
// output and errors; RunReceipted additionally reports whether the command may
// have reached the device. Neither retries, and neither interprets a device
// action.
type shortCommandExecutor interface {
	// RunShell runs one plain short command through the transport.
	RunShell(ctx context.Context, timeout time.Duration, command string) (ShellResult, error)
	// VerifyReceiptCapability proves the transport can report a remote exit.
	VerifyReceiptCapability(ctx context.Context) error
	// InvalidateReceiptCapability drops a confirmed capability after an
	// ambiguous failure. It is idempotent and performs no I/O. The context
	// selects the generation whose capability is cleared, so a late failure
	// from old work cannot clear a newer generation.
	InvalidateReceiptCapability(ctx context.Context)
	// RunReceipted runs one command whose dispatch receipt is reported.
	RunReceipted(ctx context.Context, timeout time.Duration, command string) (
		ShellResult, device.DispatchReceipt, error)
}

// adbExecutor runs short commands through one selected adb child process. It
// owns the capability gate and the receipt rules; the ADB capability value stays
// on the Device, while the Shizuku implementation keeps an equivalent value on
// the authenticated generation.
type adbExecutor struct {
	device *Device
}

// RunShell executes one bounded adb shell command. The command is passed as
// exactly one argv element, which is how adb shell forwards it to the device
// shell; the host never uses sh -c.
func (x *adbExecutor) RunShell(ctx context.Context, timeout time.Duration, command string) (ShellResult, error) {
	if x == nil || x.device == nil {
		return ShellResult{}, errNilDevice
	}
	if command == "" {
		return ShellResult{}, newErr(CodeInvalidArgs, "empty shell command", nil)
	}
	exe, err := x.device.exePath()
	if err != nil {
		return ShellResult{}, err
	}
	return x.device.runInputMode(ctx, timeout, nil, false,
		exe, x.device.adbArgs("shell", command)...)
}

// VerifyReceiptCapability negotiates shell_v2 and fails when a completed adb
// shell process cannot carry the remote exit status. A failure always clears
// the confirmed capability.
func (x *adbExecutor) VerifyReceiptCapability(ctx context.Context) error {
	if x == nil || x.device == nil {
		return errNilDevice
	}
	return x.device.verifyShellV2(ctx)
}

// InvalidateReceiptCapability clears the confirmed capability. Callers use it
// when a command may have reached the device without a readable exit status.
func (x *adbExecutor) InvalidateReceiptCapability(_ context.Context) {
	if x == nil || x.device == nil {
		return
	}
	x.device.setShellV2(false)
}

// RunReceipted executes one command after the transport proved that it reports
// remote exits. A completed call is terminated even when its device exit status
// is non-zero; transport, cancellation, timeout and wait failures remain unknown
// unless they are provably pre-dispatch. One call starts at most one process.
func (x *adbExecutor) RunReceipted(ctx context.Context, timeout time.Duration, command string) (
	ShellResult, device.DispatchReceipt, error,
) {
	if x == nil || x.device == nil {
		return ShellResult{}, device.DispatchNotDispatched, errNilDevice
	}
	if command == "" {
		return ShellResult{}, device.DispatchNotDispatched,
			newErr(CodeInvalidArgs, "empty shell command", nil)
	}
	if err := contextError(ctx); err != nil {
		return ShellResult{}, device.DispatchNotDispatched, err
	}
	if !x.device.shellV2Confirmed() {
		return ShellResult{}, device.DispatchNotDispatched,
			newErr(CodeAvailability, "the input transport has not negotiated shell v2", nil)
	}
	exe, err := x.device.exePath()
	if err != nil {
		return ShellResult{}, device.DispatchNotDispatched, err
	}
	result, started, err := x.device.runInputModeStarted(ctx, timeout, nil, true,
		exe, x.device.adbArgs("shell", command)...)
	if err != nil {
		if !started {
			return result, device.DispatchNotDispatched, err
		}
		x.InvalidateReceiptCapability(ctx)
		return result, device.DispatchUnknown, err
	}
	return result, device.DispatchTerminated, nil
}

// executor returns the configured short-command executor. New always installs
// the ADB implementation; the fallback exists so a Device built outside New
// still reaches a real transport instead of a nil interface.
func (d *Device) executor() shortCommandExecutor {
	if d == nil {
		return nil
	}
	if d.exec != nil {
		return d.exec
	}
	return &adbExecutor{device: d}
}
