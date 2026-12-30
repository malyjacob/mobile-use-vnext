package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	bindingSourceA = "12345678-abcd-4321-8765-123456789abc:1"
	bindingSourceB = "12345678-abcd-4321-8765-123456789abc:2"
)

func sourceBindingPage(source string, focused, duplicate, moved bool) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
		if moved {
			bounds = device.Rect{Left: 200, Top: 500, Right: 470, Bottom: 580}
		}
		n := revalEditText(1, 0, 1, d.ID, bounds, "", "", "editor", focused)
		n.HasClickable, n.Clickable = false, false
		n.TextSource, n.HasWindowID, n.WindowID = source, true, 7
		c := revalCapture(d, revalRoot(d.ID, 1), n)
		if duplicate {
			other := n
			other.TextSource, other.Focused = bindingSourceB, false
			other.Bounds = device.Rect{Left: 100, Top: 900, Right: 900, Bottom: 1000}
			other.RawBounds = other.Bounds
			actRebindTestAppend(&c, 0, other)
		}
		return c
	})
}

func TestTextSourceBinding(t *testing.T) {
	for _, tc := range []struct {
		name               string
		focused, duplicate bool
		preflight, after   string
		taps, writes       int
	}{
		{"focused", true, true, bindingSourceA, bindingSourceA, 0, 1},
		{"moved", false, true, bindingSourceA, bindingSourceA, 1, 1},
		{"preflight_replaced", true, false, bindingSourceB, bindingSourceA, 0, 0},
		{"preflight_lost", false, false, "", bindingSourceA, 0, 0},
		{"focus_replaced", false, false, bindingSourceA, bindingSourceB, 1, 0},
		{"focus_lost", false, false, bindingSourceA, "", 1, 0},
	} {
		runWithVirtualTime(t, tc.name, func(t *testing.T) {
			initial := sourceBindingPage(bindingSourceA, tc.focused, tc.duplicate, false)
			h, dev, o, ref := newTextRefNoTapHarness(t, initial)
			h.device.scriptCaptures(sourceBindingPage(tc.preflight, tc.focused, tc.duplicate, false),
				sourceBindingPage(tc.after, true, tc.duplicate, tc.duplicate), sourceBindingPage(bindingSourceA, true, tc.duplicate, false))
			auto := false
			result := h.actWith(t, "PsourceBinding", textFlowRequest(o, ref, textRefNoTapValue, &auto))
			requireTextRefNoTapDispatch(t, dev, tc.taps, tc.writes, 0)
			switch {
			case tc.writes > 0:
				target := dev.recordedSetTextTargets()[0].target
				if target.Source != bindingSourceA || target.WindowID != 7 {
					t.Fatal("missing editor identity")
				}
				if tc.name == "moved" && target.Bounds.Right != 470 {
					t.Fatal("write used stale editor bounds")
				}
			case tc.taps > 0:
				requireFocusFailure(t, result, protocol.CodeTextTargetUnknown, textReasonFocusUnconfirmed)
			default:
				if result.Error == nil || result.Error.Code != protocol.CodeTargetChanged {
					t.Fatalf("expected preflight rejection, got %+v", result.Error)
				}
			}
		})
	}
}

func TestTextSourceBindingWrongFocusDoesNotVetoFocusPoll(t *testing.T) {
	initial := sourceBindingPage(bindingSourceA, false, true, false)
	h, dev, o, ref := newTextRefNoTapHarness(t, initial)
	wrong := proposalCaptureStep(func(d device.Display) device.Capture {
		a := revalEditText(1, 0, 1, d.ID, device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}, "", "", "editor", false)
		b := revalEditText(2, 0, 1, d.ID, device.Rect{Left: 100, Top: 900, Right: 900, Bottom: 1000}, "", "", "editor", true)
		a.TextSource, a.HasWindowID, a.WindowID = bindingSourceA, true, 7
		b.TextSource, b.HasWindowID, b.WindowID = bindingSourceB, true, 7
		return revalCapture(d, revalRoot(d.ID, 1, 2), a, b)
	})
	h.device.scriptCaptures(initial, wrong, sourceBindingPage(bindingSourceA, true, true, false))
	auto := false
	result := h.actWith(t, "PsourceFocus", textFlowRequest(o, ref, textRefNoTapValue, &auto))
	requireTextRefNoTapDispatch(t, dev, 1, 1, 0)
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("outcome = %q error = %+v, want executed", result.Outcome, result.Error)
	}
}

func TestTextSourceBindingPoint(t *testing.T) {
	initial := sourceBindingPage(bindingSourceA, false, true, false)
	h, dev, req, _ := newFocusPollHarness(t, initial, true)
	req.Operation.Target.X, req.Operation.Target.Y = 500, 350
	h.device.scriptCaptures(initial, sourceBindingPage(bindingSourceA, true, true, false))
	h.actWith(t, "PsourcePoint", req)
	requireTextRefNoTapDispatch(t, dev, 1, 1, 0)
	target := dev.recordedSetTextTargets()[0].target
	if target.Source != bindingSourceA || target.WindowID != 7 {
		t.Fatal("point write lost editor identity")
	}
}

func TestTextSourceBindingGates(t *testing.T) {
	d := device.Display{ID: 12, Width: 1080, Height: 2400, Generation: "original"}
	r := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	n := textBindingFresh(d, r)
	n.HasWindowID, n.WindowID, n.TextSource = true, 7, bindingSourceA
	before := textBindingCapture(d, revalRoot(d.ID, 1), n)
	for name, mutate := range map[string]func(*device.Capture){
		"generation":     func(c *device.Capture) { c.Display.Generation = "next" },
		"connection":     func(c *device.Capture) { c.Nodes[1].TextSource = "12345678-abcd-4321-8765-123456789abd:1" },
		"window":         func(c *device.Capture) { c.Nodes[1].WindowID++ },
		"unknown_window": func(c *device.Capture) { c.Nodes[1].HasWindowID = false },
		"attribute":      func(c *device.Capture) { c.Nodes[1].DescSet = false },
		"protected":      func(c *device.Capture) { c.Nodes[1].Password = true },
		"disabled":       func(c *device.Capture) { c.Nodes[1].Enabled = false },
		"duplicate": func(c *device.Capture) {
			other := n
			other.Focused = false
			actRebindTestAppend(c, 0, other)
		},
	} {
		t.Run(name, func(t *testing.T) {
			after := textBindingCapture(d, revalRoot(d.ID, 1), n)
			mutate(&after)
			if _, ok := bindFocusedText(&before, &after, &before.Nodes[1], before.Foreground, 500, 350); ok {
				t.Fatal("unsafe editor bound")
			}
		})
	}
	t.Run("competing_focus", func(t *testing.T) {
		after := textBindingCapture(d, revalRoot(d.ID, 1), n)
		other := n
		other.TextSource = bindingSourceB
		actRebindTestAppend(&after, 0, other)
		if _, ok := bindFocusedText(&before, &after, &before.Nodes[1], before.Foreground, 500, 350); !ok {
			t.Fatal("another focused editor vetoed source binding")
		}
	})
}
