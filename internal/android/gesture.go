package android

import (
	"context"
	"encoding/json"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// gestureExecutor is the managed multi-touch boundary. It is separate from
// shortCommandExecutor because a gesture is one finite event plan, not a shell
// command, and its receipt has its own three states.
type gestureExecutor interface {
	Gesture(ctx context.Context, request device.GestureRequest) (device.GestureReceipt, error)
}

// Gesture dispatches one already-revalidated gesture plan to the managed
// Shizuku path. The plan is validated here before any bridge frame is written;
// an invalid plan can never reach the device.
func (d *Device) Gesture(ctx context.Context, request device.GestureRequest) (
	device.GestureReceipt, error,
) {
	if d == nil {
		return device.GestureReceiptNotDispatched, errNilDevice
	}
	if err := validateGestureRequest(request); err != nil {
		return device.GestureReceiptNotDispatched, err
	}
	executor := d.gestures
	if executor == nil {
		executor = &shizukuExecutor{device: d}
	}
	started := time.Now()
	receipt, err := executor.Gesture(ctx, request)
	d.logGesture(request.Kind, request.DisplayID, started, receipt)
	return receipt, err
}

// validateGestureRequest enforces the finite plan shape shared by the adapter
// and the managed path. It never reads the device.
func validateGestureRequest(request device.GestureRequest) error {
	if request.DisplayID < 0 {
		return newErr(CodeInvalidArgs, "invalid gesture display id", nil)
	}
	switch request.Mode {
	case "primary":
		if request.DisplayID != 0 {
			return newErr(CodeInvalidArgs, "the primary gesture display must be 0", nil)
		}
	case "virtual":
		if request.DisplayID == 0 {
			return newErr(CodeInvalidArgs, "a virtual gesture display must be positive", nil)
		}
	default:
		return newErr(CodeInvalidArgs, "invalid gesture display mode", nil)
	}
	if !uuidPattern.MatchString(request.AppInstance) ||
		!uuidPattern.MatchString(request.InputGeneration) {
		return newErr(CodeInvalidArgs, "invalid gesture identities", nil)
	}
	if request.DisplayGeneration == "" || len(request.DisplayGeneration) > 64 {
		return newErr(CodeInvalidArgs, "invalid gesture display generation", nil)
	}
	if !request.Display.Present || request.Display.LogicalID != request.DisplayID ||
		request.Display.UniqueID == "" || request.Display.Name == "" ||
		request.Display.Width <= 0 || request.Display.Height <= 0 {
		return newErr(CodeInvalidArgs, "invalid gesture display evidence", nil)
	}
	if request.Window.ID < 0 || request.Window.Bounds.Empty() {
		return newErr(CodeInvalidArgs, "invalid gesture window evidence", nil)
	}
	if request.TargetUID <= 0 {
		return newErr(CodeInvalidArgs, "invalid gesture target uid", nil)
	}
	if request.Deadline.IsZero() {
		return newErr(CodeInvalidArgs, "invalid gesture deadline", nil)
	}
	if request.X < 0 || request.Y < 0 {
		return newErr(CodeInvalidArgs, "gesture coordinates must not be negative", nil)
	}
	switch request.Kind {
	case "double_tap":
		if request.Direction != "" || request.Near != 0 || request.Far != 0 || request.Axis != "" {
			return newErr(CodeInvalidArgs, "double_tap carries no trajectory", nil)
		}
	case "pinch":
		switch request.Direction {
		case "expand", "contract":
		default:
			return newErr(CodeInvalidArgs, "invalid pinch direction", nil)
		}
		switch request.Axis {
		case "horizontal", "vertical":
		default:
			return newErr(CodeInvalidArgs, "invalid pinch axis", nil)
		}
		if request.Near < 1 || request.Far <= request.Near || request.Far > 4000 {
			return newErr(CodeInvalidArgs, "invalid pinch travel", nil)
		}
	default:
		return newErr(CodeInvalidArgs, "invalid gesture kind", nil)
	}
	return nil
}

// gestureWire* are the exact private request body handed to the App bridge.
// The App validates the same members again before the UserService call.
type gestureWireDisplay struct {
	ID       int    `json:"id"`
	UniqueID string `json:"unique_id"`
	Name     string `json:"name"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Rotation int    `json:"rotation"`
}

type gestureWireWindow struct {
	ID        int    `json:"id"`
	Type      int    `json:"type"`
	Layer     int    `json:"layer"`
	Package   string `json:"package"`
	Bounds    [4]int `json:"bounds"`
	Touchable [4]int `json:"touchable"`
}

type gestureWirePlan struct {
	Kind      string `json:"kind"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Direction string `json:"direction,omitempty"`
	Near      int    `json:"near,omitempty"`
	Far       int    `json:"far,omitempty"`
	Axis      string `json:"axis,omitempty"`
}

type gestureWireRequest struct {
	DisplayID         int                `json:"display_id"`
	Mode              string             `json:"mode"`
	AppInstance       string             `json:"app_instance"`
	DisplayGeneration string             `json:"display_generation"`
	InputGeneration   string             `json:"input_generation"`
	UID               int                `json:"uid"`
	Display           gestureWireDisplay `json:"display"`
	Window            gestureWireWindow  `json:"window"`
	DeadlineMS        int64              `json:"deadline_ms"`
	Gesture           gestureWirePlan    `json:"gesture"`
}

func rectWire(rect device.Rect) [4]int {
	return [4]int{rect.Left, rect.Top, rect.Right, rect.Bottom}
}

func encodeGestureRequest(request device.GestureRequest, deadlineMS int64) ([]byte, error) {
	wire := gestureWireRequest{
		DisplayID:         request.DisplayID,
		Mode:              request.Mode,
		AppInstance:       request.AppInstance,
		DisplayGeneration: request.DisplayGeneration,
		InputGeneration:   request.InputGeneration,
		UID:               request.TargetUID,
		Display: gestureWireDisplay{
			ID: request.Display.LogicalID, UniqueID: request.Display.UniqueID,
			Name: request.Display.Name, Width: request.Display.Width,
			Height: request.Display.Height, Rotation: request.Display.Rotation,
		},
		Window: gestureWireWindow{
			ID: request.Window.ID, Type: request.Window.Type,
			Layer: request.Window.Layer, Package: request.Window.Package,
			Bounds:    rectWire(request.Window.Bounds),
			Touchable: rectWire(request.Window.Touchable),
		},
		DeadlineMS: deadlineMS,
		Gesture: gestureWirePlan{
			Kind: request.Kind, X: request.X, Y: request.Y,
			Direction: request.Direction, Near: request.Near,
			Far: request.Far, Axis: request.Axis,
		},
	}
	payload, err := json.Marshal(wire)
	if err != nil || len(payload) == 0 || len(payload) > maxGestureRequestJSON {
		return nil, newErr(CodeInvalidArgs, "the gesture request could not be built", nil)
	}
	return payload, nil
}

const maxGestureRequestJSON = 2048

// Gesture implements gestureExecutor on the Shizuku bridge. The bridge round is
// bounded by min(2s, the caller's remaining budget); a reply that proves
// completion is the only completed receipt. An explicit rejection is the only
// not-dispatched receipt.
func (x *shizukuExecutor) Gesture(ctx context.Context,
	request device.GestureRequest,
) (device.GestureReceipt, error) {
	if x == nil || x.device == nil {
		return device.GestureReceiptNotDispatched, errNilDevice
	}
	if err := contextError(ctx); err != nil {
		return device.GestureReceiptNotDispatched, err
	}
	session, err := x.device.shizukuSessionFor(ctx)
	if err != nil {
		return device.GestureReceiptNotDispatched, err
	}
	if !session.capability() {
		return device.GestureReceiptNotDispatched,
			newErr(CodeAvailability, "the Shizuku command transport is not verified", nil)
	}
	budget := maxGestureBudget
	if request.Deadline.Before(time.Now().Add(budget)) {
		budget = time.Until(request.Deadline)
	}
	if budget <= 0 {
		return device.GestureReceiptNotDispatched,
			newErr(CodeCancelled, "the gesture budget is exhausted", nil)
	}
	deadlineMS := int64(0)
	if boot := boottimeMilliseconds(); boot > 0 {
		deadlineMS = boot + budget.Milliseconds()
	}
	payload, err := encodeGestureRequest(request, deadlineMS)
	if err != nil {
		return device.GestureReceiptNotDispatched, err
	}
	timeoutMS := durationMillisecondsWithin(budget, maxGestureTimeoutMS)
	reply, delivered, callErr := x.device.callShizuku(ctx, session, shizuku.Request{
		Kind: shizukuKindGesture, Command: string(payload), TimeoutMS: timeoutMS,
		AppInstance: request.AppInstance, CreateCommand: request.DisplayGeneration,
	}, nil)
	if callErr != nil {
		receipt, mapped := shizukuCallError(ctx, delivered, callErr)
		switch receipt {
		case device.DispatchNotDispatched:
			return device.GestureReceiptNotDispatched, mapped
		default:
			return device.GestureReceiptUnknown, mapped
		}
	}
	switch reply.Status {
	case shizukuStatusOK:
		if err := session.lockOrMatchUID(reply); err != nil {
			return device.GestureReceiptUnknown, err
		}
		if reply.ExitCode == nil || *reply.ExitCode != 0 {
			session.setCapability(false)
			return device.GestureReceiptUnknown,
				newErr(CodeTransport, "the gesture result is unknown", nil)
		}
		return device.GestureReceiptCompleted, nil
	case shizukuStatusRejected:
		return device.GestureReceiptNotDispatched,
			newErr(CodeAvailability, "the gesture was rejected before dispatch", nil)
	case shizukuStatusOverflow, shizukuStatusUnknown:
		// An unknown gesture is an injection outcome, not a loss of the
		// authenticated bridge, UID or capability. Clearing the capability here
		// would make every later ordinary input fail even though the transport
		// is still the verified one.
		return device.GestureReceiptUnknown,
			newErr(CodeTransport, "the gesture result is unknown", nil)
	default:
		session.setCapability(false)
		return device.GestureReceiptUnknown,
			newErr(CodeRPC, "the gesture reply is invalid", nil)
	}
}

const (
	maxGestureBudget    = 2 * time.Second
	maxGestureTimeoutMS = 3000
)

// logGesture records only the closed action, display id and duration.
func (d *Device) logGesture(kind string, displayID int, started time.Time, receipt device.GestureReceipt) {
	if d == nil || d.log == nil {
		return
	}
	state := "unknown"
	switch receipt {
	case device.GestureReceiptNotDispatched:
		state = "not_dispatched"
	case device.GestureReceiptCompleted:
		state = "completed"
	}
	d.log.Event(eventlog.Debug, "android.gesture.done",
		eventlog.Str("kind", kind),
		eventlog.Int("display_id", displayID),
		eventlog.Str("state", state),
		eventlog.Duration("ms", time.Since(started)))
}
