package android

import (
	"fmt"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func TestParseHierarchyFramePrivateGestureEvidence(t *testing.T) {
	xml := `<hierarchy rotation="0" display-before="ok" display-after="ok"
		display-id="12" display-unique-id="local:12" display-name="MobileUseAgent-abc"
		display-width="1080" display-height="2400" display-rotation="0" window-list="ok">
		<windows>
			<window id="12" type="3" layer="2" package="com.example"
				bounds="[0,0][1080,2400]" touchable="[40,100][1040,2300]" rect="true"/>
			<window id="13" type="2" layer="1" package=""
				bounds="[0,0][1080,80]" touchable="[0,0][1080,80]" rect="false"/>
		</windows>
		<node class="android.widget.FrameLayout" display-id="12" window-id="12"
			screen-bounds="[0,0][1080,2400]" bounds="[0,0][1080,2400]" visible-to-user="true"/>
	</hierarchy>`
	frame, err := parseHierarchyFrame([]byte(xml), device.Display{
		ID: 12, Generation: "abc", Width: 1080, Height: 2400,
	})
	if err != nil {
		t.Fatalf("parseHierarchyFrame: %v", err)
	}
	if !frame.evidence.Complete() || frame.evidence.Before.LogicalID != 12 ||
		frame.evidence.Before.UniqueID != "local:12" ||
		frame.evidence.Before.Name != "MobileUseAgent-abc" {
		t.Fatalf("evidence = %+v", frame.evidence)
	}
	if !frame.windowKnown || frame.windowFull || len(frame.windows) != 2 {
		t.Fatalf("window list = known:%v full:%v len:%d", frame.windowKnown, frame.windowFull, len(frame.windows))
	}
	if frame.windows[0].ID != 12 || frame.windows[0].Type != 3 || frame.windows[0].Layer != 2 ||
		frame.windows[0].Package != "com.example" || !frame.windows[0].SingleRect {
		t.Fatalf("window[0] = %+v", frame.windows[0])
	}
	if frame.windows[0].Touchable != (device.Rect{Left: 40, Top: 100, Right: 1040, Bottom: 2300}) {
		t.Fatalf("window[0] touchable = %+v", frame.windows[0].Touchable)
	}
	if frame.windows[1].Package != "" || frame.windows[1].SingleRect {
		t.Fatalf("window[1] = %+v", frame.windows[1])
	}
	if len(frame.nodes) != 1 {
		t.Fatalf("nodes = %d", len(frame.nodes))
	}
	node := frame.nodes[0]
	if !node.HasWindowID || node.WindowID != 12 {
		t.Fatalf("window id = %v/%d", node.HasWindowID, node.WindowID)
	}
	if !node.HasScreenBounds || node.ScreenBounds != (device.Rect{Right: 1080, Bottom: 2400}) {
		t.Fatalf("screen bounds = %v/%+v", node.HasScreenBounds, node.ScreenBounds)
	}
}

func TestParseHierarchyFrameMissingAndConflictingEvidence(t *testing.T) {
	for _, tc := range []struct {
		name        string
		root        string
		windowKnown bool
		complete    bool
		conflict    bool
	}{
		{
			name:        "missing display reads",
			root:        `<hierarchy display-before="missing" display-after="missing" window-list="missing">`,
			windowKnown: false,
		},
		{
			name: "conflict",
			root: `<hierarchy display-before="ok" display-after="ok" display-conflict="true"
				display-id="12" display-unique-id="local:12" display-name="a"
				display-width="1080" display-height="2400" display-rotation="0" window-list="ok">`,
			windowKnown: true,
			conflict:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			xml := tc.root + `<node class="android.widget.FrameLayout" display-id="12"
				bounds="[0,0][100,100]" visible-to-user="true"/></hierarchy>`
			frame, err := parseHierarchyFrame([]byte(xml), device.Display{
				ID: 12, Generation: "abc", Width: 1080, Height: 2400,
			})
			if err != nil {
				t.Fatalf("parseHierarchyFrame: %v", err)
			}
			if frame.windowKnown != tc.windowKnown || frame.evidence.Complete() != tc.complete ||
				frame.evidence.Conflict != tc.conflict {
				t.Fatalf("frame = known:%v complete:%v conflict:%v",
					frame.windowKnown, frame.evidence.Complete(), frame.evidence.Conflict)
			}
			if len(frame.nodes) != 1 || frame.nodes[0].HasWindowID || frame.nodes[0].HasScreenBounds {
				t.Fatalf("node inherited fabricated evidence: %+v", frame.nodes)
			}
		})
	}
}

func TestParseHierarchyFrameWindowOverflow(t *testing.T) {
	var windows strings.Builder
	for index := 0; index <= 64; index++ {
		fmt.Fprintf(&windows, `<window id="%d" type="3" layer="%d" package="p" bounds="[0,0][10,10]" touchable="[0,0][10,10]" rect="true"/>`,
			index, index)
	}
	xml := `<hierarchy window-list="ok"><windows>` + windows.String() + `</windows></hierarchy>`
	frame, err := parseHierarchyFrame([]byte(xml), device.Display{ID: 0, Width: 10, Height: 10})
	if err != nil {
		t.Fatalf("parseHierarchyFrame: %v", err)
	}
	if !frame.windowFull || len(frame.windows) != maxWindowFacts {
		t.Fatalf("overflow = full:%v len:%d", frame.windowFull, len(frame.windows))
	}
}
