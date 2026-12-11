package android

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

type fakeGestureExecutor struct {
	request device.GestureRequest
	receipt device.GestureReceipt
	err     error
	calls   int
}

func (f *fakeGestureExecutor) Gesture(_ context.Context,
	request device.GestureRequest,
) (device.GestureReceipt, error) {
	f.calls++
	f.request = request
	return f.receipt, f.err
}

func validGestureRequest() device.GestureRequest {
	return device.GestureRequest{
		DisplayID: 12, Mode: "virtual",
		AppInstance:       "11111111-1111-4111-8111-111111111111",
		DisplayGeneration: "22222222-2222-4222-8222-222222222222",
		InputGeneration:   "33333333-3333-4333-8333-333333333333",
		Display: device.DisplayFact{
			Present: true, LogicalID: 12, UniqueID: "local:12",
			Name:  "MobileUseAgent-22222222-2222-4222-8222-222222222222",
			Width: 1080, Height: 2400, Rotation: 0,
		},
		Window: device.WindowFact{
			ID: 42, Type: 3, Layer: 2, Package: "com.example",
			Bounds:    device.Rect{Right: 1080, Bottom: 2400},
			Touchable: device.Rect{Right: 1080, Bottom: 2400},
		},
		TargetUID: 10123,
		Deadline:  time.Now().Add(2 * time.Second),
		Kind:      "pinch", X: 540, Y: 1200,
		Direction: "expand", Near: 108, Far: 216, Axis: "horizontal",
	}
}

func TestDeviceGestureForwardsValidatedPlan(t *testing.T) {
	executor := &fakeGestureExecutor{receipt: device.GestureReceiptCompleted}
	d := &Device{gestures: executor}
	request := validGestureRequest()
	receipt, err := d.Gesture(context.Background(), request)
	if err != nil || receipt != device.GestureReceiptCompleted {
		t.Fatalf("Gesture = %v, %v", receipt, err)
	}
	if executor.calls != 1 || executor.request != request {
		t.Fatalf("executor = calls:%d request:%+v", executor.calls, executor.request)
	}
}

func TestDeviceGestureRejectsInvalidPlansBeforeDispatch(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*device.GestureRequest)
	}{
		{"primary with positive id", func(r *device.GestureRequest) { r.Mode = "primary" }},
		{"virtual with zero id", func(r *device.GestureRequest) { r.DisplayID = 0 }},
		{"unknown mode", func(r *device.GestureRequest) { r.Mode = "mirror" }},
		{"bad app instance", func(r *device.GestureRequest) { r.AppInstance = "nope" }},
		{"bad input generation", func(r *device.GestureRequest) { r.InputGeneration = "" }},
		{"missing display evidence", func(r *device.GestureRequest) { r.Display.Present = false }},
		{"display id mismatch", func(r *device.GestureRequest) { r.Display.LogicalID = 13 }},
		{"empty window", func(r *device.GestureRequest) { r.Window.Bounds = device.Rect{} }},
		{"zero uid", func(r *device.GestureRequest) { r.TargetUID = 0 }},
		{"missing deadline", func(r *device.GestureRequest) { r.Deadline = time.Time{} }},
		{"negative point", func(r *device.GestureRequest) { r.X = -1 }},
		{"double tap with trajectory", func(r *device.GestureRequest) {
			r.Kind = "double_tap"
		}},
		{"pinch missing direction", func(r *device.GestureRequest) { r.Direction = "" }},
		{"pinch bad axis", func(r *device.GestureRequest) { r.Axis = "diagonal" }},
		{"pinch far not greater", func(r *device.GestureRequest) { r.Far = r.Near }},
		{"unknown kind", func(r *device.GestureRequest) { r.Kind = "swipe" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			executor := &fakeGestureExecutor{receipt: device.GestureReceiptCompleted}
			d := &Device{gestures: executor}
			request := validGestureRequest()
			tc.mutate(&request)
			receipt, err := d.Gesture(context.Background(), request)
			if err == nil || receipt != device.GestureReceiptNotDispatched {
				t.Fatalf("Gesture = %v, %v, want a pre-dispatch rejection", receipt, err)
			}
			if executor.calls != 0 {
				t.Fatalf("invalid plan reached the executor")
			}
		})
	}
}

func TestDeviceGesturePropagatesReceipt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		receipt device.GestureReceipt
		err     error
	}{
		{"not dispatched", device.GestureReceiptNotDispatched, errors.New("rejected")},
		{"unknown", device.GestureReceiptUnknown, errors.New("lost")},
		{"completed", device.GestureReceiptCompleted, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &Device{gestures: &fakeGestureExecutor{receipt: tc.receipt, err: tc.err}}
			receipt, err := d.Gesture(context.Background(), validGestureRequest())
			if receipt != tc.receipt || (err == nil) != (tc.err == nil) {
				t.Fatalf("Gesture = %v, %v", receipt, err)
			}
		})
	}
}

func TestEncodeGestureRequestCarriesOnlyFinitePlan(t *testing.T) {
	payload, err := encodeGestureRequest(validGestureRequest(), 123456)
	if err != nil {
		t.Fatalf("encodeGestureRequest: %v", err)
	}
	var decoded struct {
		DisplayID  int            `json:"display_id"`
		Mode       string         `json:"mode"`
		UID        int            `json:"uid"`
		DeadlineMS int64          `json:"deadline_ms"`
		Display    map[string]any `json:"display"`
		Window     map[string]any `json:"window"`
		Gesture    map[string]any `json:"gesture"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if decoded.DisplayID != 12 || decoded.Mode != "virtual" || decoded.UID != 10123 ||
		decoded.DeadlineMS != 123456 {
		t.Fatalf("decoded = %+v", decoded)
	}
	if decoded.Gesture["kind"] != "pinch" || decoded.Gesture["axis"] != "horizontal" ||
		decoded.Gesture["near"].(float64) != 108 || decoded.Gesture["far"].(float64) != 216 {
		t.Fatalf("gesture = %+v", decoded.Gesture)
	}
	if decoded.Display["unique_id"] != "local:12" {
		t.Fatalf("display = %+v", decoded.Display)
	}
	if len(decoded.Window["bounds"].([]any)) != 4 {
		t.Fatalf("window = %+v", decoded.Window)
	}
}
