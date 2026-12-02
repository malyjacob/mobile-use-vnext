package android

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func TestSwipeRejectsNegativeEndpointBeforeTransport(t *testing.T) {
	d := newStubDevice(t, "input")
	scripted := d.exec.(*transcriptExecutor)

	cases := []struct {
		name   string
		x1, y1 int
		x2, y2 int
	}{
		{name: "negative destination x", x1: 10, y1: 20, x2: -1, y2: 40},
		{name: "negative destination y", x1: 10, y1: 20, x2: 30, y2: -1},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			receipt, err := d.Swipe(t.Context(), 61, testCase.x1, testCase.y1,
				testCase.x2, testCase.y2, 300)
			if CodeOf(err) != CodeInvalidArgs {
				t.Fatalf("code = %q error = %v", CodeOf(err), err)
			}
			if receipt != device.DispatchNotDispatched {
				t.Fatalf("receipt = %d, want not dispatched", receipt)
			}
		})
	}

	if scripted.callCount() != 0 {
		t.Fatalf("negative endpoint reached transport %d time(s)", scripted.callCount())
	}
}
