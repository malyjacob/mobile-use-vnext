package android

import (
	"context"
	"fmt"
	"io"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// android16DisplayInfo renders one DisplayInfo record in the measured Android
// 16 shape: real size, an optional `rotation <r>,` followed by
// renderFrameRate and other fields, then state ON. Omitting rotation produces
// the malformed record that has no rotation field at all.
func android16DisplayInfo(field, name string, displayID, width, height int, rotation ...int) string {
	rot := ""
	if len(rotation) == 1 {
		rot = fmt.Sprintf("rotation %d, ", rotation[0])
	}
	return fmt.Sprintf(
		`%s=DisplayInfo{%q, displayId %d, real %d x %d, app %d x %d, density 560, %srenderFrameRate 120.00001, state ON, type INTERNAL}`,
		field, name, displayID, width, height, width, height, rot)
}

// displayRotationHierarchy builds a landscape hierarchy whose right-half node
// lies entirely outside the stale portrait width.
func displayRotationHierarchy(attrs string, displayID int) string {
	id := fmt.Sprintf("%d", displayID)
	return `<hierarchy ` + attrs + `>` +
		`<node class="android.widget.FrameLayout" package="com.example.app" display-id="` + id + `"` +
		` visible-to-user="true" bounds="[0,0][2780,1264]">` +
		`<node class="android.widget.Button" package="com.example.app" text="Right half" display-id="` + id + `"` +
		` visible-to-user="true" bounds="[1500,100][2500,600]" />` +
		`</node></hierarchy>`
}

// TestDisplayRotationHierarchyEvidenceBounds proves the frame's own display
// evidence replaces the caller's stale portrait bounds before node clipping.
//
// Reverse control: if the DisplayEvidence takeover in parseHierarchyFrame is
// removed, builder.bounds stays at 1264x2780 and the right-half node
// (x in [1500, 2500]) is clipped to empty/invisible, so this test fails.
func TestDisplayRotationHierarchyEvidenceBounds(t *testing.T) {
	const generation = "11111111-1111-4111-8111-111111111111"
	primary := device.Display{ID: 0, Width: 1264, Height: 2780, Rotation: 0}
	virtual := device.Display{ID: 61, Generation: generation, Width: 1264, Height: 2780, Rotation: 0}
	for _, tc := range []struct {
		name      string
		target    device.Display
		displayID int
		attrs     string
	}{
		{
			name: "primary landscape frame", target: primary, displayID: 0,
			attrs: `display-before="ok" display-after="ok" display-id="0" display-unique-id="local:0"` +
				` display-name="Built-in Screen" display-width="2780" display-height="1264"` +
				` display-rotation="1" window-list="ok"`,
		},
		{
			name: "virtual landscape frame", target: virtual, displayID: 61,
			attrs: `display-before="ok" display-after="ok" display-id="61" display-unique-id="local:61"` +
				` display-name="MobileUseAgent-` + generation + `" display-width="2780"` +
				` display-height="1264" display-rotation="1" window-list="ok"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame, err := parseHierarchyFrame(
				[]byte(displayRotationHierarchy(tc.attrs, tc.displayID)), tc.target)
			if err != nil {
				t.Fatalf("parseHierarchyFrame: %v", err)
			}
			if len(frame.nodes) != 2 {
				t.Fatalf("nodes = %d, want 2", len(frame.nodes))
			}
			root := frame.nodes[0]
			if root.Bounds != (device.Rect{Right: 2780, Bottom: 1264}) {
				t.Fatalf("root bounds = %+v, want landscape 2780x1264", root.Bounds)
			}
			right := frame.nodes[1]
			want := device.Rect{Left: 1500, Top: 100, Right: 2500, Bottom: 600}
			if right.RawBounds != want || right.Bounds != want || !right.Visible {
				t.Fatalf("right-half node = raw:%+v bounds:%+v visible:%v, want %+v",
					right.RawBounds, right.Bounds, right.Visible, want)
			}
		})
	}
}

// TestDisplayRotationHierarchyEvidenceFallback proves every rejected evidence
// case keeps the caller's old bounds: conflict, one-sided readings, mismatch
// identity, out-of-range rotation and virtual name mismatch all fall back to
// portrait clipping.
func TestDisplayRotationHierarchyEvidenceFallback(t *testing.T) {
	const generation = "11111111-1111-4111-8111-111111111111"
	primary := device.Display{ID: 0, Width: 1264, Height: 2780, Rotation: 0}
	virtual := device.Display{ID: 61, Generation: generation, Width: 1264, Height: 2780, Rotation: 0}
	geometry := `display-width="2780" display-height="1264" display-rotation="1" window-list="ok"`
	for _, tc := range []struct {
		name      string
		target    device.Display
		displayID int
		attrs     string
	}{
		{
			name: "conflict", target: primary, displayID: 0,
			attrs: `display-before="ok" display-after="ok" display-conflict="true" display-id="0"` +
				` display-unique-id="local:0" display-name="Built-in Screen" ` + geometry,
		},
		{
			name: "one-sided reading", target: primary, displayID: 0,
			attrs: `display-before="ok" display-after="missing" display-id="0"` +
				` display-unique-id="local:0" display-name="Built-in Screen" ` + geometry,
		},
		{
			name: "logical id mismatch", target: primary, displayID: 0,
			attrs: `display-before="ok" display-after="ok" display-id="61"` +
				` display-unique-id="local:61" display-name="MobileUseAgent-` + generation + `" ` + geometry,
		},
		{
			name: "out of range rotation", target: primary, displayID: 0,
			attrs: `display-before="ok" display-after="ok" display-id="0"` +
				` display-unique-id="local:0" display-name="Built-in Screen"` +
				` display-width="2780" display-height="1264" display-rotation="4" window-list="ok"`,
		},
		{
			name: "virtual name mismatch", target: virtual, displayID: 61,
			attrs: `display-before="ok" display-after="ok" display-id="61"` +
				` display-unique-id="local:61" display-name="MobileUseAgent-other" ` + geometry,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame, err := parseHierarchyFrame(
				[]byte(displayRotationHierarchy(tc.attrs, tc.displayID)), tc.target)
			if err != nil {
				t.Fatalf("parseHierarchyFrame: %v", err)
			}
			if len(frame.nodes) != 2 {
				t.Fatalf("nodes = %d, want 2", len(frame.nodes))
			}
			right := frame.nodes[1]
			if right.Visible || right.Bounds != (device.Rect{}) {
				t.Fatalf("fallback must keep stale portrait clipping, got %+v", right)
			}
		})
	}
}

// TestDisplayRotationCaptureGeometry proves capture applies the confirmed
// frame geometry to the synthetic root nodes, multi-window root and
// Capture.Display, and keeps the caller's geometry when the evidence rejects.
func TestDisplayRotationCaptureGeometry(t *testing.T) {
	const metadata = `display-before="ok" display-after="ok" display-id="0" display-unique-id="local:0"` +
		` display-name="Built-in Screen" display-width="2780" display-height="1264"` +
		` display-rotation="1" window-list="ok"`
	display := device.Display{
		ID: 0, SFID: 4630946540531149187, Width: 1264, Height: 2780,
		Rotation: 0, Density: 560, Generation: "g1",
	}
	wantBounds := device.Rect{Right: 2780, Bottom: 1264}
	for _, tc := range []struct {
		name       string
		xml        string
		wantNodes  int
		wantWidth  int
		wantHeight int
		wantRot    int
		checkRoot  func(t *testing.T, capture device.Capture)
	}{
		{
			name: "single window", xml: displayRotationHierarchy(metadata, 0),
			wantNodes: 2, wantWidth: 2780, wantHeight: 1264, wantRot: 1,
			checkRoot: func(t *testing.T, capture device.Capture) {
				if capture.Nodes[0].Bounds != wantBounds {
					t.Fatalf("root bounds = %+v", capture.Nodes[0].Bounds)
				}
				right := capture.Nodes[1]
				if right.Bounds != (device.Rect{Left: 1500, Top: 100, Right: 2500, Bottom: 600}) || !right.Visible {
					t.Fatalf("right-half node = %+v", right)
				}
			},
		},
		{
			name: "empty display", xml: `<hierarchy ` + metadata + `></hierarchy>`,
			wantNodes: 1, wantWidth: 2780, wantHeight: 1264, wantRot: 1,
			checkRoot: func(t *testing.T, capture device.Capture) {
				if capture.Nodes[capture.Root].Bounds != wantBounds {
					t.Fatalf("synthetic root bounds = %+v", capture.Nodes[capture.Root].Bounds)
				}
			},
		},
		{
			name: "multiple top-level windows",
			xml: `<hierarchy ` + metadata + `>` +
				`<node class="android.widget.FrameLayout" package="com.example.status" display-id="0"` +
				` visible-to-user="true" bounds="[0,0][2780,120]" />` +
				`<node class="android.widget.FrameLayout" package="com.example.app" display-id="0"` +
				` visible-to-user="true" bounds="[0,0][2780,1264]" />` +
				`</hierarchy>`,
			wantNodes: 3, wantWidth: 2780, wantHeight: 1264, wantRot: 1,
			checkRoot: func(t *testing.T, capture device.Capture) {
				if capture.Root != 2 || capture.Nodes[2].Bounds != wantBounds {
					t.Fatalf("connected root = %d %+v", capture.Root, capture.Nodes[capture.Root].Bounds)
				}
			},
		},
		{
			name: "conflict keeps caller geometry",
			xml: displayRotationHierarchy(
				`display-before="ok" display-after="ok" display-conflict="true" display-id="0"`+
					` display-unique-id="local:0" display-name="Built-in Screen"`+
					` display-width="2780" display-height="1264" display-rotation="1" window-list="ok"`, 0),
			wantNodes: 2, wantWidth: 1264, wantHeight: 2780, wantRot: 0,
			checkRoot: func(t *testing.T, capture device.Capture) {
				if right := capture.Nodes[1]; right.Visible || right.Bounds != (device.Rect{}) {
					t.Fatalf("fallback kept right-half node: %+v", right)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, ctx := newStubDeviceWithContext(t, "capture")
			server := newCaptureServer(t, tc.xml)
			defer server.Close()
			d.testBase = server.URL
			capture, err := d.Capture(ctx, display)
			if err != nil {
				t.Fatalf("Capture: %v", err)
			}
			if capture.Display.Width != tc.wantWidth || capture.Display.Height != tc.wantHeight ||
				capture.Display.Rotation != tc.wantRot {
				t.Fatalf("capture display = %+v, want %dx%d rot=%d",
					capture.Display, tc.wantWidth, tc.wantHeight, tc.wantRot)
			}
			if capture.Display.ID != display.ID || capture.Display.SFID != display.SFID ||
				capture.Display.Density != display.Density || capture.Display.Generation != display.Generation {
				t.Fatalf("capture lost display identity: %+v", capture.Display)
			}
			if len(capture.Nodes) != tc.wantNodes {
				t.Fatalf("nodes = %d, want %d", len(capture.Nodes), tc.wantNodes)
			}
			tc.checkRoot(t, capture)
		})
	}
}

// TestDisplayRotationDumpsysFields pins the rotation parser to the real
// Android 14-16 DisplayInfo ordering and proves a missing or out-of-range
// rotation is never silently reported as rotation zero.
func TestDisplayRotationDumpsysFields(t *testing.T) {
	for _, tc := range []struct {
		name               string
		text               string
		width, height      int
		rotation           int
		awake, hasRotation bool
	}{
		{
			name:  "rotation followed by renderFrameRate",
			text:  `displayId 0, real 2780 x 1264, app 2780 x 1264, density 560, rotation 1, renderFrameRate 120.00001, state ON, type INTERNAL}`,
			width: 2780, height: 1264, rotation: 1, awake: true, hasRotation: true,
		},
		{
			name:  "explicit zero rotation",
			text:  `displayId 0, real 1264 x 2780, density 560, rotation 0, renderFrameRate 60.000004, state ON, type INTERNAL}`,
			width: 1264, height: 2780, rotation: 0, awake: true, hasRotation: true,
		},
		{
			name:  "missing rotation",
			text:  `displayId 0, real 2780 x 1264, density 560, renderFrameRate 120.00001, state ON, type INTERNAL}`,
			width: 2780, height: 1264, rotation: 0, awake: true, hasRotation: false,
		},
		{
			name:  "out of range rotation",
			text:  `displayId 0, real 2780 x 1264, rotation 4, state ON, type INTERNAL}`,
			width: 2780, height: 1264, rotation: 0, awake: true, hasRotation: false,
		},
		{
			name:  "two digit rotation",
			text:  `displayId 0, real 2780 x 1264, rotation 10, state ON, type INTERNAL}`,
			width: 2780, height: 1264, rotation: 0, awake: true, hasRotation: false,
		},
		{
			name:  "state off keeps rotation",
			text:  `displayId 0, real 2780 x 1264, rotation 3, renderFrameRate 60.000004, state OFF, type INTERNAL}`,
			width: 2780, height: 1264, rotation: 3, awake: false, hasRotation: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			width, height, rotation, awake, hasRotation := parseDisplayInfoFields(tc.text)
			if width != tc.width || height != tc.height || rotation != tc.rotation ||
				awake != tc.awake || hasRotation != tc.hasRotation {
				t.Fatalf("fields = %d x %d rot=%d awake=%v hasRotation=%v, want %+v",
					width, height, rotation, awake, hasRotation, tc)
			}
		})
	}
	override := "  " + android16DisplayInfo("mOverrideDisplayInfo", "Built-in Screen", 0, 2780, 1264, 1)
	info, ok := parsePrimaryDisplayInfo(override)
	if !ok || !info.hasRotation || info.width != 2780 || info.height != 1264 || info.rotation != 1 {
		t.Fatalf("override info = %+v ok=%v", info, ok)
	}
}

// TestDisplayRotationProbeDisplayGeometry exercises ProbeDisplay against real
// Android 16 dumpsys display records for the primary and virtual displays,
// including malformed lines without a rotation field. Each probe must reuse the
// two existing reads and never issue an extra device command.
func TestDisplayRotationProbeDisplayGeometry(t *testing.T) {
	const (
		generation   = "11111111-1111-4111-8111-111111111111"
		appInstance  = "22222222-2222-4222-8222-222222222222"
		expectedName = "MobileUseAgent-" + generation
		surfaceOne   = "Display 12 (HWC display 0): port=131 pnpId=QCM displayName=\"\"\n"
		surfaceTwo   = "Display 23 (Virtual display): displayName=\"" + expectedName + "\"\n"
		virtualHead  = "  Display 61:\n    mDisplayId=61\n"
	)
	primaryBase := "    " + android16DisplayInfo("mBaseDisplayInfo", "Built-in Screen", 0, 1264, 2780, 0) + "\n"
	primaryOverride := "    " + android16DisplayInfo("mOverrideDisplayInfo", "Built-in Screen", 0, 2780, 1264, 1) + "\n"
	primaryDump := "Display Devices:\n  mDisplayId=0\n" + primaryBase + primaryOverride
	primaryBaseDump := "Display Devices:\n  mDisplayId=0\n" +
		"    " + android16DisplayInfo("mBaseDisplayInfo", "Built-in Screen", 0, 2780, 1264, 1) + "\n"
	primaryMissingRotationDump := "Display Devices:\n  mDisplayId=0\n" +
		"    " + android16DisplayInfo("mOverrideDisplayInfo", "Built-in Screen", 0, 2780, 1264) + "\n"
	virtualBase := "    " + android16DisplayInfo("mBaseDisplayInfo", expectedName, 61, 1264, 2780, 0) + "\n"
	virtualOverride := "    " + android16DisplayInfo("mOverrideDisplayInfo", expectedName, 61, 2780, 1264, 1) + "\n"
	virtualDump := "Display Devices:\n  mDisplayId=0\n" + primaryBase + primaryOverride +
		virtualHead + virtualBase + virtualOverride
	virtualBaseDump := "Display Devices:\n  mDisplayId=0\n" + primaryBase + primaryOverride +
		virtualHead + "    " + android16DisplayInfo("mBaseDisplayInfo", expectedName, 61, 2780, 1264, 1) + "\n"
	virtualMissingRotationDump := "Display Devices:\n  mDisplayId=0\n" + primaryBase + primaryOverride +
		virtualHead + "    " + android16DisplayInfo("mOverrideDisplayInfo", expectedName, 61, 2780, 1264) + "\n"
	virtualWrongNameDump := "Display Devices:\n  mDisplayId=0\n" + primaryBase + primaryOverride +
		virtualHead + virtualBase +
		"    " + android16DisplayInfo("mOverrideDisplayInfo", "MobileUseAgent-other", 61, 2780, 1264, 1) + "\n"
	virtualWrongIDDump := "Display Devices:\n  mDisplayId=0\n" + primaryBase + primaryOverride +
		virtualHead + "    " + android16DisplayInfo("mOverrideDisplayInfo", expectedName, 62, 2780, 1264, 1) + "\n"

	for _, tc := range []struct {
		name    string
		target  device.DisplayTarget
		display string
		surface string
		want    device.DisplayState
	}{
		{
			name: "primary override landscape", target: device.DisplayTarget{},
			display: primaryDump, surface: surfaceOne,
			want: device.DisplayState{Exists: true, SFID: 12, Width: 2780, Height: 1264, Rotation: 1, HasGeometry: true},
		},
		{
			name: "primary base fallback", target: device.DisplayTarget{},
			display: primaryBaseDump, surface: surfaceOne,
			want: device.DisplayState{Exists: true, SFID: 12, Width: 2780, Height: 1264, Rotation: 1, HasGeometry: true},
		},
		{
			name: "primary missing rotation", target: device.DisplayTarget{},
			display: primaryMissingRotationDump, surface: surfaceOne,
			want: device.DisplayState{Exists: true, SFID: 12},
		},
		{
			name: "virtual override landscape", target: device.DisplayTarget{ID: 61, Generation: generation},
			display: virtualDump, surface: surfaceOne + surfaceTwo,
			want: device.DisplayState{Exists: true, SFID: 23, Width: 2780, Height: 1264, Rotation: 1, HasGeometry: true},
		},
		{
			name: "virtual base fallback", target: device.DisplayTarget{ID: 61, Generation: generation},
			display: virtualBaseDump, surface: surfaceOne + surfaceTwo,
			want: device.DisplayState{Exists: true, SFID: 23, Width: 2780, Height: 1264, Rotation: 1, HasGeometry: true},
		},
		{
			name: "virtual missing rotation", target: device.DisplayTarget{ID: 61, Generation: generation},
			display: virtualMissingRotationDump, surface: surfaceOne + surfaceTwo,
			want: device.DisplayState{Exists: true, SFID: 23},
		},
		{
			name: "virtual wrong name", target: device.DisplayTarget{ID: 61, Generation: generation},
			display: virtualWrongNameDump, surface: surfaceOne + surfaceTwo,
			want: device.DisplayState{Exists: true, SFID: 23},
		},
		{
			name: "virtual wrong display id", target: device.DisplayTarget{ID: 61, Generation: generation},
			display: virtualWrongIDDump, surface: surfaceOne + surfaceTwo,
			want: device.DisplayState{Exists: true, SFID: 23},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newShizukuTestDevice(t)
			reads := 0
			_, ctx := bindTestGeneration(t, d, 1, func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
				if req.Kind != shizuku.KindCommand {
					t.Fatalf("unexpected request kind %q", req.Kind)
				}
				reads++
				var output string
				switch req.Command {
				case "dumpsys display":
					output = tc.display
				case "dumpsys SurfaceFlinger --display-id":
					output = tc.surface
				default:
					t.Fatalf("unexpected probe command %q", req.Command)
				}
				return shizuku.Reply{Status: shizuku.StatusOK, ExitCode: intPointer(0), Stdout: []byte(output)}, true, nil
			})
			ctx = device.WithDisplayGeneration(device.WithAppInstance(ctx, appInstance), generation)
			state, err := d.ProbeDisplay(ctx, tc.target)
			if err != nil {
				t.Fatalf("ProbeDisplay: %v", err)
			}
			if state != tc.want {
				t.Fatalf("state = %+v, want %+v", state, tc.want)
			}
			if reads != 2 {
				t.Fatalf("probe issued %d commands, want 2", reads)
			}
		})
	}
}
