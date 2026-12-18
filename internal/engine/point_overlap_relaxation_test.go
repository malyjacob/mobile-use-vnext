package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"testing"
)

func TestGestureOverlapRelaxationCenter(t *testing.T) {
	c, _ := gesturePageStep(gesturePage{owner: true, extra: []device.RawNode{{Parent: 1, Depth: 2, Visible: true, Clickable: true, HasClickable: true, Enabled: true, HasEnabled: true, RawBounds: screenRect(), Bounds: screenRect()}}})(nil, device.Display{ID: 12, Width: 1080, Height: 1920})
	_, _, _, err := resolveGestureCenter(&c, c.Windows[0], 500, 500, func() bool { return false })
	if err != nil {
		t.Fatalf("same-window competition rejected: %v", err)
	}
}
func TestGestureOverlapRelaxationWindowRange(t *testing.T) {
	c, _ := gesturePageStep(gesturePage{owner: true})(nil, device.Display{ID: 12, Width: 1080, Height: 1920})
	c.Nodes[2].Bounds = device.Rect{Left: 490, Top: 490, Right: 510, Bottom: 510}
	c.Nodes[2].ScreenBounds = c.Nodes[2].Bounds
	_, _, area, err := resolveGestureCenter(&c, c.Windows[0], 500, 500, func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if area != c.Display.Bounds().Intersect(c.Windows[0].Touchable) {
		t.Fatalf("range clipped to incidental owner: %+v", area)
	}
}

func TestPointWindowEvidenceTransitions(t *testing.T) {
	r := device.Rect{Right: 100, Bottom: 100}
	old := &device.Capture{WindowListKnown: true, Windows: []device.WindowFact{{ID: 7, Layer: 2, Bounds: r}}}
	known, present, id, err := coordinateWindow(old, 50, 50)
	if err != nil || !known || !present || id != 7 {
		t.Fatalf("selection: %v %v %d %v", known, present, id, err)
	}
	for _, tc := range []struct {
		name string
		c    device.Capture
		code string
	}{
		{"lost", device.Capture{}, "hierarchy_unavailable"},
		{"changed", device.Capture{WindowListKnown: true, Windows: []device.WindowFact{{ID: 8, Bounds: r}}}, "target_changed"},
		{"competition", device.Capture{WindowListKnown: true, Windows: []device.WindowFact{{ID: 7, Bounds: r}, {ID: 8, Bounds: r}}}, "target_changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.c.Display = device.Display{Width: 100, Height: 100}
			tc.c.Nodes = []device.RawNode{{Parent: -1}}
			p := &pointCheck{x: 50, y: 50, windowKnown: true, windowPresent: true, windowID: 7}
			err := revalidatePointWindow(p, old, &tc.c)
			if err == nil || string(err.Code) != tc.code {
				t.Fatalf("got %v", err)
			}
		})
	}
}
func TestPointWindowTouchableAndIME(t *testing.T) {
	c := &device.Capture{WindowListKnown: true, Windows: []device.WindowFact{{ID: 7, Layer: 2, Bounds: device.Rect{Right: 100, Bottom: 100}, Touchable: device.Rect{Left: 50, Right: 100, Bottom: 100}, Type: 2, Package: "ime"}}}
	_, present, _, err := coordinateWindow(c, 25, 50)
	if err != nil || present {
		t.Fatalf("bounds incorrectly used: %v", err)
	}
	_, present, id, err := coordinateWindow(c, 75, 50)
	if err != nil || !present || id != 7 {
		t.Fatalf("IME rejected: %v", err)
	}
	c.Windows = append(c.Windows, c.Windows[0])
	if _, _, _, err := coordinateWindow(c, 75, 50); err == nil {
		t.Fatal("duplicate IDs accepted")
	}
}
