package android

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

const maxDeviceIDLength = 128

var bootIDPattern = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`,
)

// receiptCapabilityEnsurer is the optional same-generation fast path. An
// executor that implements it may skip a repeated proof when the current
// generation already passed one; an executor without it keeps the explicit
// VerifyReceiptCapability behavior.
type receiptCapabilityEnsurer interface {
	EnsureReceiptCapability(ctx context.Context) error
}

// ExecutionIdentity verifies the input transport and returns the private
// identity needed to recognize a later Android boot. Raw values are returned
// only as device facts and are never included in errors or logs.
func (d *Device) ExecutionIdentity(ctx context.Context) (device.BootIdentity, error) {
	if d == nil {
		return device.BootIdentity{}, errNilDevice
	}
	executor := d.executor()
	if ensurer, ok := executor.(receiptCapabilityEnsurer); ok {
		if err := ensurer.EnsureReceiptCapability(ctx); err != nil {
			return device.BootIdentity{}, err
		}
	} else if err := executor.VerifyReceiptCapability(ctx); err != nil {
		return device.BootIdentity{}, err
	}

	deviceID, err := d.readExecutionToken(ctx, "getprop ro.serialno")
	if err != nil {
		return device.BootIdentity{}, err
	}
	bootID, err := d.readExecutionToken(ctx, "cat /proc/sys/kernel/random/boot_id")
	if err != nil {
		return device.BootIdentity{}, err
	}
	if !bootIDPattern.MatchString(bootID) {
		d.executor().InvalidateReceiptCapability(ctx)
		return device.BootIdentity{}, newErr(CodeAvailability,
			"the Android boot identity is unreadable", nil)
	}
	return device.BootIdentity{
		DeviceID: deviceID,
		BootID:   strings.ToLower(bootID),
	}, nil
}

func (d *Device) readExecutionToken(ctx context.Context, command string) (string, error) {
	result, receipt, err := d.runShellV2(ctx, d.timeout, command)
	if err != nil {
		return "", err
	}
	if receipt != device.DispatchTerminated || result.ExitCode != 0 {
		d.executor().InvalidateReceiptCapability(ctx)
		return "", newErr(CodeAvailability, "the device identity is unreadable", nil)
	}
	token := strings.TrimSpace(string(result.Stdout))
	if token == "" || len(token) > maxDeviceIDLength ||
		strings.IndexFunc(token, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		}) >= 0 {
		d.executor().InvalidateReceiptCapability(ctx)
		return "", newErr(CodeAvailability, "the device identity is malformed", nil)
	}
	return token, nil
}

// runShellV2 delegates one receipted short command to the configured executor,
// after ExecutionIdentity has proved that the transport forwards remote exits.
// The receipt rules live in the executor.
func (d *Device) runShellV2(ctx context.Context, timeout time.Duration, command string) (
	ShellResult, device.DispatchReceipt, error,
) {
	if d == nil {
		return ShellResult{}, device.DispatchNotDispatched, errNilDevice
	}
	return d.executor().RunReceipted(ctx, timeout, command)
}
