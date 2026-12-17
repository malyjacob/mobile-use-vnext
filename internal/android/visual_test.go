package android

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func TestVisualDisplayBinding(t *testing.T) {
	for _, tc := range []struct {
		id                 int
		generation, create string
		want               bool
	}{
		{0, "mode", "", true}, {0, "mode", "mode", false}, {1, "create", "create", true},
		{1, "create", "", false}, {1, "create", "other", false}, {0, "", "", false},
	} {
		if visualDisplayBound(device.Display{ID: tc.id, Generation: tc.generation}, tc.create) != tc.want {
			t.Errorf("invalid binding for %+v", tc)
		}
	}
}
