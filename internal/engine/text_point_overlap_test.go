package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"testing"
)

func TestTextPointOverlapBindingRejectsConflictingFocus(t *testing.T) {
	c := device.Capture{Display: device.Display{ID: 0}}
	safe := device.RawNode{DisplayID: 0, Visible: true, Editable: true, HasFocused: true, Focused: true, HasEnabled: true, Enabled: true, HasPassword: true, Bounds: device.Rect{Right: 100, Bottom: 100}}
	c.Nodes = []device.RawNode{safe, safe}
	c.Nodes[1].Bounds = device.Rect{Left: 200, Top: 200, Right: 300, Bottom: 300}
	if node, ok := bindFocusedTextAtPoint(&c, nil, 50, 50); !ok || node != &c.Nodes[0] {
		t.Fatal("coordinate focus must allow another focused editor outside the point")
	}
}

func TestTextPointOverlapBindingRejectsOtherDisplay(t *testing.T) {
	c := device.Capture{Display: device.Display{ID: 0}, Nodes: []device.RawNode{{DisplayID: 1, Visible: true, Editable: true, HasFocused: true, Focused: true, HasEnabled: true, Enabled: true, HasPassword: true, Bounds: device.Rect{Right: 100, Bottom: 100}}}}
	if _, ok := bindFocusedTextAtPoint(&c, nil, 50, 50); ok {
		t.Fatal("coordinate focus bound an editor from another display")
	}
}
