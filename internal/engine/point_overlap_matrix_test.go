package engine

import (
	"fmt"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"reflect"
	"testing"
)

func pointOverlapObservation(t *testing.T, c device.Capture) *observationState {
	t.Helper()
	s, err := observation.NewBuilder().Build(&c)
	if err != nil {
		t.Fatal(err)
	}
	return &observationState{Projection: &Projection{Tree: s.Tree, Capture: s.Capture, Source: s.Source}, Screen: c.Display, DisplayID: c.Display.ID, Foreground: c.Foreground, DisplayGeneration: c.Display.Generation}
}
func pointOverlapRef(obs *observationState, index int) string {
	for ref, i := range obs.Projection.Source {
		if i == index {
			return ref
		}
	}
	return ""
}

func TestPointOverlapActionsAndWindowRefs(t *testing.T) {
	for _, kind := range []string{"tap", "long_press", "text", "double_tap", "pinch"} {
		t.Run(kind, func(t *testing.T) {
			a := gestureLayerNode(1, 2, -1, screenRect())
			a.LongClickable = true
			a.HasLongClick = true
			b := a
			b.Clickable = false
			b.Editable = true
			b.ClassName = "android.widget.EditText"
			b.HasPassword = true
			c, _ := gestureLayerStep(true, a, b)(nil, gestureDisplay())
			c.Nodes[2].DrawingOrder = -1
			// A lower window is never reported as a same-window competitor.
			lower := gestureLayerNode(1, 2, -1, screenRect())
			lower.Index = len(c.Nodes)
			lower.DisplayID = c.Display.ID
			lower.HasWindowID = true
			lower.WindowID = 99
			lower.HasScreenBounds = true
			lower.ScreenBounds = lower.Bounds
			c.Nodes[1].Children = append(c.Nodes[1].Children, lower.Index)
			c.Nodes = append(c.Nodes, lower)
			c.Windows = append(c.Windows, device.WindowFact{ID: 99, Layer: 1, Bounds: screenRect()})
			obs := pointOverlapObservation(t, c)
			op := &protocol.Operation{Type: kind, Target: &protocol.Target{X: 540, Y: 1200}, Direction: "expand"}
			var warnings []protocol.WarningView
			if kind == "pinch" || kind == "double_tap" {
				p, err := planStaticGesture(obs, op)
				if err != nil {
					t.Fatal(err)
				}
				warnings = p.warnings
			} else {
				p, err := resolveObservedPoint(obs, op)
				if err != nil {
					t.Fatal(err)
				}
				warnings = p.warnings
			}
			if len(warnings) == 0 || warnings[0].Code != "ambiguous_point" {
				t.Fatalf("missing warning: %+v", warnings)
			}
			for _, ref := range warnings[0].Refs {
				if ref == pointOverlapRef(obs, lower.Index) {
					t.Fatalf("cross-window ref leaked: %+v", warnings)
				}
			}
			if kind == "long_press" && (len(warnings[0].Refs) == 0 || warnings[0].Refs[0] != pointOverlapRef(obs, 3)) {
				t.Fatalf("long-press owner not first: %+v", warnings)
			}
			if (kind == "tap" || kind == "double_tap") && (len(warnings[0].Refs) == 0 || warnings[0].Refs[0] != pointOverlapRef(obs, 2)) {
				t.Fatalf("tap owner not first: %+v", warnings)
			}
			if kind == "text" && len(warnings[0].Refs) > 0 && warnings[0].Refs[0] != pointOverlapRef(obs, 4) {
				t.Fatalf("text owner not first: %+v", warnings)
			}
		})
	}
}

func TestGesturePinchRelaxationLevels(t *testing.T) {
	h := device.Rect{Left: 324, Top: 1199, Right: 325, Bottom: 1202}
	v := device.Rect{Left: 539, Top: 984, Right: 542, Bottom: 985}
	for _, tc := range []struct {
		name       string
		rects      []device.Rect
		axis, code string
	}{
		{"L1 vertical clean", []device.Rect{h}, "vertical", ""},
		{"L2 enclosing axes", []device.Rect{{Left: 300, Top: 950, Right: 780, Bottom: 1450}}, "horizontal", ""},
		{"L3 tie horizontal", []device.Rect{h, v}, "horizontal", "overlapped_trajectory"},
		{"L3 fewer vertical", []device.Rect{h, {Left: 755, Top: 1199, Right: 757, Bottom: 1202}, v}, "vertical", "overlapped_trajectory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var extra []device.RawNode
			for _, r := range tc.rects {
				extra = append(extra, gestureLayerNode(1, 2, -1, r))
			}
			c, _ := gestureLayerStep(false, extra...)(nil, gestureDisplay())
			obs := pointOverlapObservation(t, c)
			p := &gesturePlan{x: 540, y: 1200, near: 108, far: 216, direction: "expand", window: c.Windows[0], gestureCenter: gestureCenter{ownerIndex: -1}}
			layout, reason := chooseRelaxedGestureAxis(obs, p, c.Display.Bounds(), func() bool { return false })
			if reason != "" || layout.axis != tc.axis {
				t.Fatalf("layout=%+v reason=%s", layout, reason)
			}
			if tc.code == "" {
				if len(p.warnings) != 0 {
					t.Fatalf("unexpected warning %+v", p.warnings)
				}
			} else {
				if len(p.warnings) != 1 || p.warnings[0].Code != tc.code || len(p.warnings[0].Refs) != 1 {
					t.Fatalf("warning %+v", p.warnings)
				}
			}
		})
	}
}

func TestGesturePinchExternalWindowsAndEndpoints(t *testing.T) {
	c, _ := gestureLayerStep(false)(nil, gestureDisplay())
	obs := pointOverlapObservation(t, c)
	p := &gesturePlan{x: 540, y: 1200, near: 108, far: 216, direction: "expand", window: c.Windows[0], gestureCenter: gestureCenter{ownerIndex: -1}}
	for _, r := range []device.Rect{{Left: 756, Top: 1200, Right: 757, Bottom: 1201}, {Left: 540, Top: 1416, Right: 541, Bottom: 1417}} {
		obs.Projection.Capture.Windows = append(obs.Projection.Capture.Windows, device.WindowFact{ID: len(obs.Projection.Capture.Windows) + 20, Layer: 2, Touchable: r})
	}
	if _, reason := chooseRelaxedGestureAxis(obs, p, c.Display.Bounds(), func() bool { return false }); reason != "trajectory_blocked" {
		t.Fatalf("closed endpoints bypassed: %s", reason)
	}
	for i := 1; i < len(obs.Projection.Capture.Windows); i++ {
		obs.Projection.Capture.Windows[i].Layer = 1
	}
	if l, reason := chooseRelaxedGestureAxis(obs, p, c.Display.Bounds(), func() bool { return false }); reason != "" || l.axis != "horizontal" {
		t.Fatalf("lower windows blocked: %+v %s", l, reason)
	}
	if _, reason := chooseRelaxedGestureAxis(obs, p, device.Rect{Left: 500, Top: 1100, Right: 600, Bottom: 1300}, func() bool { return false }); reason != "insufficient_travel" {
		t.Fatalf("tier shortened: %s", reason)
	}
}

func TestGestureWarningMappingDeterministicAndMissing(t *testing.T) {
	obs := &observationState{Projection: &Projection{Source: map[string]int{"n9": 1, "n2": 1, "n3": 2, "n4": 3, "n5": 4}}}
	for range 20 {
		w := rawCoordinateWarning(obs, "ambiguous_point", []int{1, 1, 99, 2, 3, 4})
		if !reflect.DeepEqual(w.Refs, []string{"n2", "n3", "n4"}) {
			t.Fatalf("unstable or duplicate refs %+v", w)
		}
	}
	if w := rawCoordinateWarning(obs, "overlapped_trajectory", []int{99}); w.Code != "overlapped_trajectory" || len(w.Refs) != 0 {
		t.Fatalf("unmapped refs %+v", w)
	}
}

func TestPointOverlapCancellation(t *testing.T) {
	c, _ := gestureLayerStep(true, gestureLayerNode(1, 2, -1, screenRect()))(nil, gestureDisplay())
	obs := pointOverlapObservation(t, c)
	obs.planningStopped = func() bool { return true }
	if _, err := resolveObservedPoint(obs, &protocol.Operation{Type: "tap", Target: &protocol.Target{X: 540, Y: 1200}}); err == nil || err.Code != protocol.CodeStopped {
		t.Fatalf("STOP ignored: %v", err)
	}
}

func TestPointOverlapCrossWindowStaticAllActions(t *testing.T) {
	for _, kind := range []string{"tap", "long_press", "text", "double_tap", "pinch"} {
		t.Run(kind, func(t *testing.T) {
			c, _ := gestureLayerStep(true)(nil, gestureDisplay())
			w := c.Windows[0]
			w.ID++
			c.Windows = append(c.Windows, w)
			obs := pointOverlapObservation(t, c)
			op := &protocol.Operation{Type: kind, Target: &protocol.Target{X: 540, Y: 1200}, Direction: "expand"}
			var err *protocol.APIError
			if kind == "double_tap" || kind == "pinch" {
				_, err = planStaticGesture(obs, op)
			} else {
				_, err = resolveObservedPoint(obs, op)
			}
			if err == nil || err.Code != protocol.CodeAmbiguousPoint {
				t.Fatalf("same-layer window competition admitted: %v", err)
			}
		})
	}
}

func TestGestureWarningPublishedTraversalAlias(t *testing.T) {
	obs := &observationState{Projection: &Projection{Source: map[string]int{"n9": 1, "n2": 1}, Tree: &protocol.Tree{Root: &protocol.Node{Ref: "n9", Children: []*protocol.Node{{Ref: "n2"}}}}}}
	if w := rawCoordinateWarning(obs, "ambiguous_point", []int{1}); !reflect.DeepEqual(w.Refs, []string{"n9"}) {
		t.Fatalf("alias must follow published traversal: %+v", w)
	}
}

func TestGesturePinchDrawingPriorityAndWarningRefs(t *testing.T) {
	// Both axes need L3. Horizontal has a drawing-front obstacle, vertical an
	// incomparable obstacle: prefer vertical even with equal total intersections.
	h := gestureLayerNode(1, 2, 3, device.Rect{Left: 324, Top: 1200, Right: 325, Bottom: 1201})
	v := gestureLayerNode(1, 2, -1, device.Rect{Left: 540, Top: 984, Right: 541, Bottom: 985})
	c, _ := gestureLayerStep(true, h, v)(nil, gestureDisplay())
	obs := pointOverlapObservation(t, c)
	p := &gesturePlan{x: 540, y: 1200, near: 108, far: 216, direction: "expand", window: c.Windows[0], gestureCenter: gestureCenter{ownerIndex: 2}}
	l, reason := chooseRelaxedGestureAxis(obs, p, c.Display.Bounds(), func() bool { return false })
	if reason != "" || l.axis != "vertical" || len(p.warnings) != 1 || !reflect.DeepEqual(p.warnings[0].Refs, []string{pointOverlapRef(obs, 4)}) {
		t.Fatalf("drawing priority or unrelated ref: %+v %s %+v", l, reason, p.warnings)
	}
}

func TestGestureWarningMappingCancellation(t *testing.T) {
	for _, phase := range []string{"source", "tree", "indices"} {
		t.Run(phase, func(t *testing.T) {
			obs := &observationState{Projection: &Projection{Source: map[string]int{}}}
			indices := []int{1}
			checks := 0
			obs.planningStopped = func() bool { checks++; return checks == 2 }
			switch phase {
			case "source":
				for i := 1; i <= 256; i++ {
					obs.Projection.Source[fmt.Sprintf("n%d", i)] = i
				}
			case "tree":
				root := &protocol.Node{Ref: "n1"}
				for i := 0; i < 256; i++ {
					root.Children = append(root.Children, &protocol.Node{})
				}
				obs.Projection.Tree = &protocol.Tree{Root: root}
			case "indices":
				indices = make([]int, 256)
			}
			if w := rawCoordinateWarning(obs, "ambiguous_point", indices); w.Code != "" || len(w.Refs) != 0 || checks != 2 {
				t.Fatalf("partial warning or ignored stop: %+v checks=%d", w, checks)
			}
		})
	}
}
