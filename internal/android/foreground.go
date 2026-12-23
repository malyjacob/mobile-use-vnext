package android

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// longPressDurationMS is the swipe duration used to express a long press.
const longPressDurationMS = 700

// foregroundTimeout allows the two primary dumpsys reads.
func (d *Device) foregroundTimeout() time.Duration {
	if d.timeout < 10*time.Second {
		return 10 * time.Second
	}
	return d.timeout
}

// Foreground reads the target display foreground record.
//
// Virtual displays are read from the activity manager because their window
// focus is intentionally null. The primary display keeps its window-focus
// source; its task id comes from the activity dump only when both name the same
// component. A read failure of a source is unknown evidence, not a failure.
func (d *Device) Foreground(ctx context.Context, displayID int) (device.Foreground, error) {
	if d == nil {
		return device.Foreground{}, errNilDevice
	}
	if displayID < 0 {
		return device.Foreground{}, newErr(CodeInvalidArgs, "invalid display id", nil)
	}
	started := time.Now()
	timeout := d.foregroundTimeout()
	defer func() {
		d.logEventCtx(ctx, eventlog.Debug, "android.foreground.read",
			eventlog.Int("display_id", displayID),
			eventlog.Duration("ms", time.Since(started)))
	}()
	if displayID != 0 {
		activities, _, err := d.readCommand(ctx, "dumpsys activity activities", timeout)
		if err != nil {
			return unknownForeground("activities_unreadable"), nil
		}
		return parseActivityForeground(activities, displayID), nil
	}
	windowListing, haveWindow, err := d.readCommand(ctx, "dumpsys window displays", timeout)
	if err != nil {
		return unknownForeground("window_unreadable"), nil
	}
	activities, haveActivities, err := d.readCommand(ctx, "dumpsys activity activities", timeout)
	if err != nil {
		haveActivities = false
	}
	return foregroundFromSources(0, windowListing, activities, haveWindow, haveActivities), nil
}

// readCommand runs one read-only dumpsys command. ok is false when the command
// itself failed; the output is returned regardless so partial evidence can be
// inspected by the parser.
func (d *Device) readCommand(ctx context.Context, command string, timeout time.Duration) (string, bool, error) {
	result, err := d.shellWith(ctx, timeout, command)
	if err != nil {
		return "", false, err
	}
	return string(result.Stdout), result.ExitCode == 0, nil
}

// TaskSnapshot reads current application tasks together with the completeness of
// the parse. The engine must never treat an incomplete enumeration as a full
// one, so the fact is reported instead of hidden; only an unreadable command is
// an error.
func (d *Device) TaskSnapshot(ctx context.Context) (device.TaskSnapshot, error) {
	if d == nil {
		return device.TaskSnapshot{}, errNilDevice
	}
	started := time.Now()
	result, err := d.shellWith(ctx, d.timeout*2, "am stack list")
	if err != nil {
		return device.TaskSnapshot{}, err
	}
	if result.ExitCode != 0 {
		return device.TaskSnapshot{}, exitDetail(result.ExitCode)
	}
	snapshot := parseTaskSnapshot(string(result.Stdout))
	state := "incomplete"
	if snapshot.Complete {
		state = "complete"
	}
	d.logEventCtx(ctx, eventlog.Debug, "android.tasks.read",
		eventlog.Str("state", state),
		eventlog.Int("count", len(snapshot.Tasks)),
		eventlog.Duration("ms", time.Since(started)))
	return snapshot, nil
}

// TaskList reads current application tasks (not historical recents entries).
// Unknown leaves are not tasks: they carry no package identity.
func (d *Device) TaskList(ctx context.Context) ([]device.Task, error) {
	snapshot, err := d.TaskSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return packagedTasks(snapshot.Tasks), nil
}

// Tap issues one display-bound tap. It never retries or changes display.
func (d *Device) Tap(ctx context.Context, displayID, x, y int) (device.DispatchReceipt, error) {
	return d.dispatchInput(ctx, device.InputTap, displayID, x, y, x, y, 0, "", nil)
}

// LongPress issues one 700 ms swipe at the point.
func (d *Device) LongPress(ctx context.Context, displayID, x, y int) (device.DispatchReceipt, error) {
	return d.dispatchInput(ctx, device.InputLongPress, displayID, x, y, x, y, longPressDurationMS, "", nil)
}

// Swipe issues one display-bound swipe gesture with an explicit bounded
// duration. The adapter rejects an out-of-range duration instead of silently
// substituting a default; the engine always sends the decoded/default value.
func (d *Device) Swipe(ctx context.Context, displayID, x1, y1, x2, y2, durationMS int) (device.DispatchReceipt, error) {
	if durationMS < minSwipeDurationMS || durationMS > maxSwipeDurationMS {
		return device.DispatchNotDispatched,
			newErr(CodeInvalidArgs, "swipe duration is outside the allowed range", nil)
	}
	return d.dispatchInput(ctx, device.InputSwipe, displayID, x1, y1, x2, y2, durationMS, "", nil)
}

// Bounded duration range of the raw swipe gesture.
const (
	minSwipeDurationMS = 50
	maxSwipeDurationMS = 2000
)

// modifierKeycodes maps each admitted modifier to its left-hand Android
// keycode. The map order is irrelevant because dispatch uses the canonical
// protocol order.
var modifierKeycodes = map[string]string{
	protocol.KeyModifierCtrl:  "KEYCODE_CTRL_LEFT",
	protocol.KeyModifierAlt:   "KEYCODE_ALT_LEFT",
	protocol.KeyModifierShift: "KEYCODE_SHIFT_LEFT",
	protocol.KeyModifierMeta:  "KEYCODE_META_LEFT",
}

// validateKeyDispatch enforces the closed key and modifier sets before any
// transport is touched. It rejects naked KEYCODE_ names, duplicate or unknown
// modifiers, over-long modifier lists and HOME/APP_SWITCH combinations, then
// returns the canonical modifier order.
func validateKeyDispatch(key string, modifiers []string) ([]string, error) {
	if !protocol.Keys[key] {
		return nil, newErr(CodeInvalidKey, "the key is not in the fixed whitelist", nil)
	}
	if len(modifiers) == 0 {
		return nil, nil
	}
	if len(modifiers) > len(protocol.KeyModifierOrder) {
		return nil, newErr(CodeInvalidKey, "too many key modifiers", nil)
	}
	seen := make(map[string]bool, len(modifiers))
	for _, modifier := range modifiers {
		if _, ok := modifierKeycodes[modifier]; !ok {
			return nil, newErr(CodeInvalidKey, "the key modifier is not admitted", nil)
		}
		if seen[modifier] {
			return nil, newErr(CodeInvalidKey, "duplicate key modifier", nil)
		}
		seen[modifier] = true
	}
	if key == "HOME" || key == "APP_SWITCH" {
		return nil, newErr(CodeInvalidKey, "HOME/APP_SWITCH accept no modifiers", nil)
	}
	return protocol.CanonicalizeKeyModifiers(modifiers), nil
}

// Key issues one display-bound key event or modifier combination. The key is
// one fixed whitelist name (BACK, A, 0, ...), never a naked KEYCODE_ token; the
// adapter always adds the KEYCODE_ prefix itself. A combination is one
// keycombination call with the modifiers in canonical order and the main key
// last.
func (d *Device) Key(ctx context.Context, displayID int, key string, modifiers []string) (device.DispatchReceipt, error) {
	if d == nil {
		return device.DispatchNotDispatched, errNilDevice
	}
	if displayID < 0 {
		return device.DispatchNotDispatched, newErr(CodeInvalidArgs, "invalid display id", nil)
	}
	canonical, err := validateKeyDispatch(key, modifiers)
	if err != nil {
		return device.DispatchNotDispatched, err
	}
	return d.dispatchInput(ctx, device.InputKey, displayID, 0, 0, 0, 0, 0, key, canonical)
}

func (d *Device) validatePoint(displayID, x, y int) error {
	if d == nil {
		return errNilDevice
	}
	if displayID < 0 {
		return newErr(CodeInvalidArgs, "invalid display id", nil)
	}
	if x < 0 || y < 0 {
		return newErr(CodeInvalidArgs, "input coordinates must not be negative", nil)
	}
	return nil
}

// dispatchInput validates one primitive, builds its exact argv and runs it.
func (d *Device) dispatchInput(ctx context.Context, kind device.InputKind,
	displayID, x, y, toX, toY, durationMS int, key string, modifiers []string,
) (device.DispatchReceipt, error) {
	if kind != device.InputKey {
		if err := d.validatePoint(displayID, x, y); err != nil {
			return device.DispatchNotDispatched, err
		}
		if kind == device.InputSwipe {
			if err := d.validatePoint(displayID, toX, toY); err != nil {
				return device.DispatchNotDispatched, err
			}
		}
	}
	argv, err := inputArgv(kind, displayID, x, y, toX, toY, durationMS, key, modifiers)
	if err != nil {
		return device.DispatchNotDispatched, err
	}
	return d.inputCommand(ctx, kind, displayID, argv...)
}

// inputCommand runs one already-validated input argv. Any non-zero status or
// transport failure is returned as an error and never retried.
func (d *Device) inputCommand(ctx context.Context, kind device.InputKind,
	displayID int, argv ...string,
) (device.DispatchReceipt, error) {
	started := time.Now()
	result, receipt, err := d.runShellV2(ctx, d.timeout, strings.Join(argv, " "))
	if err != nil {
		d.logEventCtx(ctx, eventlog.Warn, "android.input.failed",
			eventlog.Str("kind", string(kind)),
			eventlog.Int("display_id", displayID),
			eventlog.Str("code", CodeOf(err)),
			eventlog.Duration("ms", time.Since(started)))
		return receipt, err
	}
	if result.ExitCode != 0 {
		d.logEventCtx(ctx, eventlog.Warn, "android.input.failed",
			eventlog.Str("kind", string(kind)),
			eventlog.Int("display_id", displayID),
			eventlog.Str("code", "exit_code"),
			eventlog.Duration("ms", time.Since(started)))
		return receipt, exitDetail(result.ExitCode)
	}
	d.logEventCtx(ctx, eventlog.Debug, "android.input.done",
		eventlog.Str("kind", string(kind)),
		eventlog.Int("display_id", displayID),
		eventlog.Duration("ms", time.Since(started)))
	return receipt, nil
}

// inputArgv builds the argv for one input primitive. It exists so the command
// construction is unit-testable without a device. A swipe keeps the explicit
// duration it was given; a long press keeps its fixed 700 ms.
func inputArgv(kind device.InputKind, displayID, x, y, toX, toY, durationMS int, key string,
	modifiers []string,
) ([]string, error) {
	if displayID < 0 {
		return nil, newErr(CodeInvalidArgs, "invalid display id", nil)
	}
	prefix := []string{"input", "-d", strconv.Itoa(displayID)}
	switch kind {
	case device.InputTap:
		return append(prefix, "tap", strconv.Itoa(x), strconv.Itoa(y)), nil
	case device.InputLongPress:
		return append(prefix, "swipe",
			strconv.Itoa(x), strconv.Itoa(y), strconv.Itoa(x), strconv.Itoa(y),
			strconv.Itoa(longPressDurationMS)), nil
	case device.InputSwipe:
		return append(prefix, "swipe",
			strconv.Itoa(x), strconv.Itoa(y), strconv.Itoa(toX), strconv.Itoa(toY),
			strconv.Itoa(durationMS)), nil
	case device.InputKey:
		canonical, err := validateKeyDispatch(key, modifiers)
		if err != nil {
			return nil, err
		}
		if len(canonical) == 0 {
			return append(prefix, "keyevent", "KEYCODE_"+key), nil
		}
		argv := append(prefix, "keycombination")
		for _, modifier := range canonical {
			argv = append(argv, modifierKeycodes[modifier])
		}
		return append(argv, "KEYCODE_"+key), nil
	}
	return nil, newErr(CodeInvalidArgs, "unsupported input kind", nil)
}
