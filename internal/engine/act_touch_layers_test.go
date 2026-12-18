package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func orderedTouchCapture(depth, count int) device.Capture {
	rect := screenRect()
	wrapper := rawNodeSpec{Class: "android.widget.FrameLayout", Bounds: rect, Parent: -1}
	specs := []rawNodeSpec{wrapper, scrollOverlayTestList(0, rect)}
	for range depth {
		wrapper.Parent = len(specs) - 1
		specs = append(specs, wrapper)
	}
	parent := len(specs) - 1
	for range count {
		specs = append(specs, scrollOverlayTestButton(parent, rect, "behind"))
	}
	wrapper.Parent = 0
	specs = append(specs, wrapper, scrollOverlayTestButton(len(specs), scrollOverlayTestRect(100, 140, 660, 280), "search"))
	c := buildCapture(device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}, specs)
	for i := range c.Nodes {
		n := &c.Nodes[i]
		n.HasWindowID, n.WindowID, n.HasDrawingOrder = true, 7, true
		n.HasLongClick, n.HasClickable, n.HasScrollable, n.HasCheckable = true, true, true, true
		n.DrawingOrder = 99
	}
	c.Nodes[1].DrawingOrder = 0
	c.Nodes[len(specs)-2].DrawingOrder = 1
	c.Nodes[len(specs)-1].DrawingOrder = 0
	return c
}

func TestActTapLayerForegroundSearch(t *testing.T) {
	c := orderedTouchCapture(1, 2)
	p := scrollProjection(t, c)
	n := publicNodeByRawIndex(p, len(c.Nodes)-1)
	v, err := buildTapPublicView(p.Tree, p.Capture, p.Source)
	if err != nil || n == nil {
		t.Fatal("missing fixture")
	}
	obs := &observationState{Projection: p, Screen: c.Display, DisplayID: c.Display.ID}
	if !tryPlanTapDirectBase(obs, v, n, protocol.ActionTap) {
		t.Fatal("foreground search button blocked by lower scroll branch")
	}
}

func TestActCoordinateLayerFABForeground(t *testing.T) {
	c := orderedTouchCapture(0, 1)
	// Keep both controls equally deep in the public tree.
	c.Nodes[1].Scrollable = false
	c.Nodes[1].ClassName = "android.widget.FrameLayout"
	p := scrollProjection(t, c)
	obs := &observationState{Projection: p, Screen: c.Display, DisplayID: c.Display.ID}
	point, err := resolveObservedPoint(obs, &protocol.Operation{Type: "tap", Target: &protocol.Target{X: 380, Y: 210}})
	if err != nil || point == nil || len(point.indices) != 1 || point.indices[0] != len(c.Nodes)-1 {
		t.Fatalf("fixed point did not select foreground: %+v %v", point, err)
	}
}

func BenchmarkTouchLayerPlanning(b *testing.B) {
	for _, tc := range []struct {
		name               string
		depth, count, runs int
	}{
		{"plain", 0, 0, 1}, {"deep", 42, 4, 1}, {"overlap", 0, 256, 1}, {"dryRuns", 2, 64, 16},
	} {
		b.Run(tc.name, func(b *testing.B) {
			c := orderedTouchCapture(tc.depth, tc.count)
			if tc.name == "plain" {
				c.Nodes[1].Bounds = scrollOverlayTestRect(0, 500, 1080, 2400)
			}
			snap, err := observation.NewBuilder().Build(&c)
			if err != nil {
				b.Fatal(err)
			}
			p := &Projection{Tree: snap.Tree, Capture: snap.Capture, Source: snap.Source}
			n := publicNodeByRawIndex(p, len(c.Nodes)-1)
			if n == nil {
				b.Fatal("target missing")
			}
			obs := &observationState{Projection: p, Screen: c.Display, DisplayID: c.Display.ID}
			b.ReportAllocs()
			for b.Loop() {
				v, _ := buildTapPublicView(p.Tree, p.Capture, p.Source)
				for range tc.runs {
					tryPlanTapDirectBase(obs, v, n, protocol.ActionTap)
				}
			}
		})
	}
}

func TestActTouchLayerOrderEvidence(t *testing.T) {
	// Root, list, wrapper, detail, toolbar, button. Leaf order is
	// deliberately opposite to that of the actual sibling branches.
	for _, tc := range []struct {
		name   string
		mutate func(*device.Capture)
		want   int
	}{
		{"ordered", func(c *device.Capture) {}, 5},
		{"xml_reversed", func(c *device.Capture) { c.Nodes[0].Children = []int{4, 1} }, 5},
		{"paint_reversed", func(c *device.Capture) { c.Nodes[1].DrawingOrder = 2 }, 3},
		{"equal", func(c *device.Capture) { c.Nodes[1].DrawingOrder = 1 }, 5},
		{"missing", func(c *device.Capture) { c.Nodes[1].HasDrawingOrder = false }, 5},
		{"missing_reversed", func(c *device.Capture) {
			c.Nodes[1].HasDrawingOrder = false
			c.Nodes[4].HasDrawingOrder = false
			c.Nodes[0].Children = []int{4, 1}
		}, 3},
		{"negative", func(c *device.Capture) { c.Nodes[1].DrawingOrder = -1 }, -1},
		{"truncated_wrapper", func(c *device.Capture) { c.Nodes[2].Truncated = true }, -1},
		{"context_wrapper", func(c *device.Capture) { c.Nodes[2].Visible = false }, -1},
		{"bad_wrapper", func(c *device.Capture) { c.Nodes[2].EvidenceInvalid = true }, -1},
		{"conflicting_id", func(c *device.Capture) { c.Nodes[2].WindowID = 9 }, -1},
		{"no_id", func(c *device.Capture) { c.Nodes[2].HasWindowID = false }, -1},
		{"synthetic", func(c *device.Capture) { c.Nodes[0].ClassName = ""; c.Nodes[0].HasWindowID = false }, -1},
		{"unknown_root", func(c *device.Capture) { c.Nodes[0].HasWindowID = false }, -1},
		{"missing_record", func(c *device.Capture) { c.WindowListKnown = true }, -1},
		{"malformed", func(c *device.Capture) { c.WindowListMalformed = true }, -1},
		{"display", func(c *device.Capture) { c.Nodes[4].DisplayID++ }, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := orderedTouchCapture(1, 1)
			tc.mutate(&c)
			l := newTouchLayers(&c, nil, nil)
			for _, indices := range [][]int{{5, 3}, {3, 5}} {
				if got := l.front(indices); got != tc.want {
					t.Fatalf("front=%d want %d", got, tc.want)
				}
			}
			if l.above(1, 3) || l.above(3, 1) || l.above(3, 3) || l.above(-1, 5) || l.above(5, 6) {
				t.Fatal("unrelated proof")
			}
		})
	}
}

func TestActTouchLayerWindowEvidence(t *testing.T) {
	c := orderedTouchCapture(1, 1)
	for i := 4; i <= 5; i++ {
		c.Nodes[i].WindowID = 8
	}
	c.WindowListKnown = true
	c.Windows = []device.WindowFact{{ID: 8, Layer: 3}, {ID: 7, Layer: 1}}
	for i := 0; i < 2; i++ {
		l := newTouchLayers(&c, nil, nil)
		if !l.lowerWindow(3, 5) || l.front([]int{3, 5}) != 5 {
			t.Fatal("layer order lost")
		}
		c.Windows[0], c.Windows[1] = c.Windows[1], c.Windows[0]
	}
	c.Windows[0].Layer = 1
	if newTouchLayers(&c, nil, nil).front([]int{5, 3}) != -1 {
		t.Fatal("equal layers")
	}
	c.Windows[0].Layer = 3
	c.WindowListOverflow = true
	if newTouchLayers(&c, nil, nil).above(5, 3) {
		t.Fatal("overflow")
	}
	c.WindowListOverflow = false
	c.Windows = append(c.Windows, c.Windows[0])
	if newTouchLayers(&c, nil, nil).above(5, 3) {
		t.Fatal("duplicate window")
	}
	c.Nodes[4].Children = nil
	if newTouchLayers(&c, nil, nil) != nil {
		t.Fatal("broken parent accepted")
	}
}

func TestActTouchLayerThirdBranch(t *testing.T) {
	c := orderedTouchCapture(1, 1)
	n := c.Nodes[1]
	n.Children = nil
	n.Index = 6
	n.DrawingOrder = 1
	n.EvidenceInvalid = true
	c.Nodes = append(c.Nodes, n)
	c.Nodes[0].Children = append(c.Nodes[0].Children, 6)
	l := newTouchLayers(&c, nil, nil)
	for _, order := range [][]int{{5, 3, 6}, {6, 3, 5}, {3, 5, 6}} {
		if l.front(order) != -1 {
			t.Fatal("unresolved third party discarded")
		}
	}
	c.Nodes[6].EvidenceInvalid = false
	c.Nodes[6].DrawingOrder = 2
	if newTouchLayers(&c, nil, nil).front([]int{3, 6, 5}) != 6 {
		t.Fatal("unique highest missing")
	}
}

func TestActSiblingOrderDialog(t *testing.T) {
	for _, missing := range []bool{false, true} {
		c := orderedTouchCapture(0, 0)
		c.Nodes[2].DrawingOrder = 0
		c.Nodes[2].HasDrawingOrder = !missing
		p := scrollProjection(t, c)
		obs := &observationState{Projection: p, Screen: c.Display, DisplayID: c.Display.ID}
		n := publicNodeByRawIndex(p, 3)
		_, _, plan, e := staticTapRefCheck(obs, &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: n.Ref}})
		if e != nil || plan == nil {
			t.Errorf("dialog missing=%v: %+v", missing, e)
		}
	}
}

func TestActSiblingOrderFixed(t *testing.T) {
	for _, kind := range []string{"tap", "long_press", "text", "swipe"} {
		t.Run(kind, func(t *testing.T) {
			c := pointLayerFrame(kind)
			c.Nodes[2].DrawingOrder = 1
			op := pointLayerOp(kind)
			run := pointFallbackPrepare(t, c, c, 1089, 2402, op)
			check, err := resolveObservedPoint(run.obs, op)
			if err != nil || check.index != 2 || !check.foreground.filtered {
				t.Fatalf("expected later owner: %+v %v", check, err)
			}
			explicit := pointLayerFrame(kind)
			pointFallbackRequireAllowed(t, pointLayerProof(t, kind, explicit, c))
			pointFallbackRequireAllowed(t, pointLayerProof(t, kind, c, explicit))
			flipped := pointLayerFrame(kind)
			flipped.Nodes[1].HasDrawingOrder = false
			flipped.Nodes[0].Children = []int{2, 1}
			if kind == "swipe" {
				pointFallbackRequirePointChanged(t, pointLayerProof(t, kind, c, flipped))
			} else {
				pointFallbackRequireAllowed(t, pointLayerProof(t, kind, c, flipped))
			}
		})
	}
}

func TestActSiblingOrderCycle(t *testing.T) {
	c := pointLayerFrame("tap")
	n := c.Nodes[1]
	n.Index, n.Text = 3, "third"
	c.Nodes[1].DrawingOrder = 2
	c.Nodes[2].HasDrawingOrder = false
	c.Nodes[0].Children = append(c.Nodes[0].Children, 3)
	c.Nodes = append(c.Nodes, n)
	l := newTouchLayers(&c, nil, nil)
	for _, ids := range [][]int{{1, 2, 3}, {2, 3, 1}, {3, 1, 2}} {
		if !l.above(ids[1], ids[0]) || l.front(ids) != -1 {
			t.Fatal("cycle", ids)
		}
	}
	for _, kind := range []string{"tap", "swipe"} {
		op := pointLayerOp(kind)
		run := pointFallbackPrepare(t, c, c, 1089, 2402, op)
		check, err := resolveObservedPoint(run.obs, op)
		if kind == "tap" && (err != nil || len(check.warnings) != 1 || check.warnings[0].Code != "ambiguous_point") || kind == "swipe" && (err != nil || len(check.indices) != 3 || check.foreground.filtered) {
			t.Fatalf("%s cycle: %+v %v", kind, check, err)
		}
	}
	center, err := gestureCenterOwner(&c, c.Nodes[1].WindowID, l, []int{1, 2, 3}, nil, 1089, 2402, func() bool { return false })
	if err != nil || !center.ambiguous || len(center.competitors) != 3 {
		t.Fatalf("gesture cycle: %+v %v", center, err)
	}
}
