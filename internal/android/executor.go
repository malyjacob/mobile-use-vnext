package android

import (
	"context"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// shortCommandExecutor is the internal boundary for one-shot Android commands.
//
// Every short command of the adapter crosses exactly one of these methods, so
// the transport implementation stays replaceable without touching a caller.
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

// executor returns the configured short-command executor. NewShizuku always
// installs the bridge implementation; the fallback keeps a Device built outside
// it working.
func (d *Device) executor() shortCommandExecutor {
	if d == nil {
		return nil
	}
	if d.exec != nil {
		return d.exec
	}
	return &shizukuExecutor{device: d}
}
