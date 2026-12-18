package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestRefIntentScroll(t *testing.T) {
	for _, tc := range []struct {
		name   string
		height int
		strips bool
	}{
		{"step", 200, false}, {"side", 1200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := scrollOverlayTestRect(0, 0, 1000, tc.height)
			specs := []rawNodeSpec{{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"}, scrollOverlayTestList(0, r)}
			if tc.strips {
				for _, x := range []int{250, 500, 750} {
					specs = append(specs, scrollOverlayTestList(0, scrollOverlayTestRect(x-40, 0, x+40, tc.height)))
				}
			}
			h := newHarness(t)
			step := scrollPageStep(specs)
			h.device.scriptCaptures(step, step, step)
			start := h.startSession()
			target := scrollOverlayRefTarget(t, h, protocol.RoleScroll, r)
			result := h.actP(t, "", start.Observation.ID, protocol.Operation{Type: "scroll", Container: target, Direction: "down", Amount: "step"})
			issue42RequireExecutedScroll(t, result)
			if !tc.strips {
				proposalRequireSwipe(t, h, swipeCall{displayID: 12, x1: 500, y1: 116, x2: 500, y2: 84, durationMS: 500})
			}
		})
	}
}
func TestRefIntentPassiveTap(t *testing.T) {
	h := newTapScopeHarness(t)
	step := func(f *fakeDevice, d device.Display) (device.Capture, error) {
		c, err := tapAmbiguousCardWithExternalPeerStep()(f, d)
		for i := range c.Nodes {
			n := &c.Nodes[i]
			n.HasClickable = true
			n.HasLongClick = true
			n.HasScrollable = true
			n.HasCheckable = true
		}
		return c, err
	}
	h.device.scriptCaptures(step, step, step)
	start := h.startSession()
	card := tapCardNode(t, h)
	result := h.actWith(t, "Ppassiveintent", tapRefRequest(start.Observation.ID, card.Ref))
	if result.Outcome != OutcomeExecuted || len(h.device.taps) != 1 {
		t.Fatalf("passive tap: %v %v", result.Outcome, result.Error)
	}
}

func TestRefIntentWindowAndOrder(t *testing.T) {
	r := screenRect()
	small := scrollOverlayTestRect(0, 200, 864, 2200)
	for _, tc := range []struct {
		name                       string
		layer                      int
		overflow, duplicate, allow bool
	}{
		{"lower", 1, false, false, true}, {"equal", 2, false, false, false}, {"higher", 3, false, false, false}, {"overflow", 1, true, false, false}, {"duplicate", 1, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs, v := scrollAxisTestInputs(t, []rawNodeSpec{{Parent: -1, Bounds: r}, scrollOverlayTestList(0, r), scrollOverlayTestList(0, small)})
			c := v.capture
			for i := 1; i < 3; i++ {
				c.Nodes[i].HasWindowID = true
				c.Nodes[i].WindowID = i
			}
			c.WindowListKnown = true
			c.WindowListOverflow = tc.overflow
			c.Windows = []device.WindowFact{{ID: 2, Layer: 2, SingleRect: true, Touchable: small}, {ID: 1, Layer: tc.layer, SingleRect: true, Touchable: r}}
			if tc.duplicate {
				c.Windows = append(c.Windows, c.Windows[1])
			}
			n := scrollAxisTestNode(t, v, small)
			for k := 0; k < 2; k++ {
				p, _ := planDirectScroll(obs.Projection, refFacts(v, n, true), "down", "half")
				if (p != nil) != tc.allow {
					t.Fatalf("window order %d: plan=%v", k, p != nil)
				}
				c.Windows[0], c.Windows[1] = c.Windows[1], c.Windows[0]
			}
		})
	}
	for _, tc := range []struct {
		name          string
		drawer, known bool
		back, front   int
		ok            bool
	}{
		{"ordered", false, true, 0, 1, true}, {"equal", false, true, 1, 1, true}, {"absent", false, false, 0, 0, true}, {"reversed", true, true, 2, 1, true}, {"drawer", true, false, 0, 0, true}, {"drawer_first", true, false, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			class := "android.widget.FrameLayout"
			if tc.drawer {
				class = "androidx.drawerlayout.widget.DrawerLayout"
			}
			obs, v := scrollAxisTestInputs(t, []rawNodeSpec{{Parent: -1, Bounds: r, Class: class}, scrollOverlayTestList(0, r),
				{Parent: 0, Class: "android.widget.FrameLayout", Bounds: scrollOverlayTestRect(0, 0, 864, 2400)},
				scrollOverlayTestButton(2, scrollOverlayTestRect(0, 0, 864, 200), "header"), scrollOverlayTestList(2, small)})
			for i := range v.capture.Nodes {
				n := &v.capture.Nodes[i]
				n.WindowID = 3
				n.HasWindowID = true
				n.HasDrawingOrder = tc.known
			}
			if tc.name == "drawer_first" {
				v.capture.Nodes[0].Children = []int{2, 1}
				v.topology = nil
				v.sourceValidated = false
			}
			v.capture.Nodes[1].DrawingOrder = tc.back
			v.capture.Nodes[2].DrawingOrder = tc.front
			n := scrollAxisTestNode(t, v, small)
			p, _ := planDirectScroll(obs.Projection, refFacts(v, n, true), "down", "half")
			if (p != nil) != tc.ok {
				t.Fatalf("panel allowed=%v", p != nil)
			}
			if tc.name == "reversed" && (p.relaxLevel != relaxLevelL2 || len(p.warnings) != 0) {
				t.Fatal("enclosing foreground scroll must use silent L2")
			}
			if tc.drawer && tc.ok && tc.name != "reversed" {
				bg := scrollAxisTestNode(t, v, r)
				if !refFacts(v, bg, true).denied {
					t.Fatal("background must not close drawer")
				}
			}
		})
	}
}
func TestRefIntentTravel(t *testing.T) {
	for _, a := range []string{"step", "half", "page", "full"} {
		d := 48
		if a == "step" {
			d = 32
		}
		for _, extent := range []int{79, 80, 95, 96, 104, 105, 127, 128, 200, 207, 208, 265, 266} {
			for _, direction := range []string{"up", "down", "left", "right"} {
				r := scrollOverlayTestRect(0, 0, extent, extent)
				start, end, ok := scrollGeometryTravel(r, screenRect(), direction, a, extent/2, true)
				vertical, _ := scrollDirectionVertical(direction)
				delta := axisCoordinate(start, vertical) - axisCoordinate(end, vertical)
				if direction == "up" || direction == "left" {
					delta = -delta
				}
				if ok != (extent >= 48+d) || ok && delta != d {
					t.Fatalf("%s/%d/%s: %v %d", a, extent, direction, ok, delta)
				}
			}
		}
	}
}
func BenchmarkRefIntentAxes(b *testing.B) {
	specs := []rawNodeSpec{{Parent: -1, Class: "android.widget.FrameLayout", Bounds: screenRect()}, scrollOverlayTestList(0, screenRect())}
	for i := 0; i < 256; i++ {
		x := i * 4
		specs = append(specs, scrollOverlayTestList(0, scrollOverlayTestRect(x, 0, x+2, 2400)))
	}
	c := buildCapture(device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}, specs)
	snap, err := observation.NewBuilder().Build(&c)
	if err != nil {
		b.Fatal(err)
	}
	p := &Projection{Tree: snap.Tree, Capture: snap.Capture, Source: snap.Source}
	n := publicNodeByRawIndex(p, 1)
	b.ReportAllocs()
	for b.Loop() {
		v, _ := buildTapPublicView(p.Tree, p.Capture, p.Source)
		planDirectScroll(p, refFacts(v, n, true), "down", "page")
	}
}

func TestRefIntentBandBudget(t *testing.T) {
	obs, v := scrollAxisTestInputs(t, []rawNodeSpec{{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"}, scrollOverlayTestList(0, screenRect())})
	target := scrollAxisTestNode(t, v, screenRect())
	f := refFacts(v, target, true)
	f.mask(scrollOverlayTestRect(16, 0, 1065, 2400), nil)
	if a := f.extraAxes(true, []int{540, 270, 810}); len(a) != 1 || a[0] != 8 {
		t.Fatalf("16px accepted, 15px excluded: %v", a)
	}
	f.masks = nil
	for i := 0; i < 10; i++ {
		f.mask(scrollOverlayTestRect(i*100+16, 0, i*100+85, 2400), nil)
	}
	axes := f.extraAxes(true, nil)
	if len(axes) != 8 {
		t.Fatalf("supplemental budget: %v", axes)
	}
	for _, x := range axes {
		if x%100 != 50 && x != 8 && x < 985 {
			t.Fatalf("unexpected band midpoint: %d", x)
		}
	}
	for i := 0; i < 64; i++ {
		f.mask(scrollOverlayTestRect(i*2, 0, i*2+1, 200), nil)
	}
	if len(f.extraAxes(true, nil)) != 0 {
		t.Fatal("edge cap ignored")
	}
	v.stopped = func() bool { return true }
	if p, _ := planDirectScroll(obs.Projection, f, "down", "step"); p != nil {
		t.Fatal("cancelled plan issued")
	}
}

func TestRefIntentRecheckExcludesNewWindow(t *testing.T) {
	h := newHarness(t)
	step := func(_ *fakeDevice, d device.Display) (device.Capture, error) {
		c := buildCapture(d, scrollPageSpecs(screenRect(), device.Rect{Top: 1000}))
		for i := range c.Nodes {
			c.Nodes[i].HasWindowID = true
			c.Nodes[i].WindowID = 1
		}
		c.WindowListKnown = true
		c.Windows = []device.WindowFact{{ID: 1, Layer: 1, Touchable: screenRect(), SingleRect: true}}
		return c, nil
	}
	h.device.scriptCaptures(step)
	start := h.startSession()
	fresh := func(dev *fakeDevice, d device.Display) (device.Capture, error) {
		c, _ := step(dev, d)
		c.Windows = append(c.Windows, device.WindowFact{ID: 2, Layer: 2, Touchable: screenRect(), SingleRect: true})
		return c, nil
	}
	h.device.scriptCaptures(fresh, fresh)
	result := h.actP(t, "", start.Observation.ID, staticScrollOperation(scrollContainerRef(t, h), "down"))
	proposalRequireTargetChanged(t, result, targetChangedReasonTrajectoryBlocked)
	proposalRequireNoDispatch(t, h)
}
