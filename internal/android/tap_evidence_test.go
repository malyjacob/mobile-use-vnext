package android

import (
	"os"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestAdapterXMLProjection(t *testing.T) {
	// The JVM test exports a synthetic frame without access to a device.
	xml := []byte(`<hierarchy><node window-id="8" display-id="47" bounds="[0,0][200,200]"><node clickable="false" a11y-click="true" bounds="[0,0][200,200]"><node class="android.widget.TextView" text="item" bounds="[0,0][200,200]"/></node></node></hierarchy>`)
	if path := os.Getenv("MOBILE_USE_ADAPTER_TEST_XML"); path != "" {
		var err error
		xml, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	nodes, root, err := parseHierarchy(xml, 47, 1000, 1800)
	if err != nil || len(nodes) != 3 || nodes[1].Clickable || nodes[2].Parent != 1 {
		t.Fatalf("frame invalid: nodes=%d err=%v", len(nodes), err)
	}
	snapshot, err := observation.NewBuilder().Build(&device.Capture{Display: device.Display{ID: 47, Width: 1000, Height: 1800}, Nodes: nodes, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	parent := snapshot.Tree.Root.Children[0]
	if len(parent.Actions) != 1 || parent.Actions[0] != protocol.ActionTap {
		t.Fatalf("no declared tap: %v", parent.Actions)
	}
}

func TestHierarchyRejectsUnboundWindowMetadata(t *testing.T) {
	for _, xml := range []string{
		`<node window-id="9" window-meta-missing="true"/>`,
		`<node display-id="47" window-id="8"><node window-id="9" window-meta-missing="true"><node window-id="8" display-id="47"/></node></node>`,
		`<node display-id="47" window-id="8"><node window-meta-missing="true"/></node>`,
		`<node display-id="0" window-meta-missing="true"/>`,
		`<node display-id="47" window-meta-missing="false"/>`,
		`<node display-id="47" a11y-click="1"/>`,
		`<node display-id="47" tap-hints="4000"/>`,
		`<node display-id="47" tap-hints="001A"/>`,
		`<node display-id="47" tap-hints="123"/>`,
		`<hierarchy><windows><window region-read="yes"/></windows></hierarchy>`,
	} {
		if _, _, err := parseHierarchy([]byte(xml), 47, 1000, 1800); CodeOf(err) != CodeHierarchy {
			t.Errorf("accepted untrustworthy XML: %s", xml)
		}
	}
}

// A compatibility binding can locate an old, unmarked node for reading.
// A marked child needs independent evidence of a contiguous same-window path.
func TestHierarchyMissingWindowRequiresContinuousProof(t *testing.T) {
	for _, tc := range []struct {
		name, parent, childID string
		allowed               bool
	}{
		{"same window", `window-id="8"`, "8", true},
		{"new explicit binding", `window-id="9" display-id="47"`, "9", true},
		{"cross window compatibility binding", `window-id="9"`, "9", false},
		{"window ID gap", ``, "8", false},
		{"display alone cannot bind inherited window", `display-id="47"`, "8", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, marked := range []bool{false, true} {
				marker := ""
				if marked {
					marker = ` window-meta-missing="true"`
				}
				xml := `<node window-id="8" display-id="47"><node ` + tc.parent +
					`><node window-id="` + tc.childID + `"` + marker + `/></node></node>`
				nodes, _, err := parseHierarchy([]byte(xml), 47, 500, 500)
				if marked && !tc.allowed {
					if CodeOf(err) != CodeHierarchy {
						t.Fatal("marked node inherited a display through an unverified link")
					}
					return
				}
				if err != nil || len(nodes) != 3 || nodes[2].Parent != 1 || nodes[2].DisplayID != 47 {
					t.Fatalf("lost a valid or legacy binding: marked=%t err=%v", marked, err)
				}
			}
		})
	}
}

func TestHierarchyMissingWindowInheritance(t *testing.T) {
	const document = `<hierarchy>
 <node window-id="8" display-id="47" bounds="[0,0][100,300]">
 <node window-id="8" window-meta-missing="true" bounds="[1,1][80,120]">
 <node window-id="8" window-meta-missing="true" bounds="[2,2][60,80]"/>
 </node>
 <node window-id="7" display-id="0"><node display-id="47" window-id="8" bounds="[0,2][20,20]"/></node>
 <node window-id="8" display-id="47" index="13" bounds="[1,2][60,90]"/>
 </node></hierarchy>`
	n, _, err := parseHierarchy([]byte(document), 47, 500, 500)
	if err != nil || len(n) != 5 || !n[0].TapEvidence.FilteredChild || n[1].Parent != 0 || n[2].Parent != 1 ||
		n[2].DisplayID != 47 || n[2].TextSource != "" || !n[2].TapEvidence.WindowMetaMissing ||
		n[3].Parent != -1 || !n[3].TapEvidence.Detached || n[4].TapEvidence.SourceOrdinal != 2 {
		t.Fatalf("broken display chain: %v", err)
	}
	for _, bad := range []string{
		strings.ReplaceAll(document, `window-id="8"`, `window-id="2147483648"`),
		strings.Replace(document, `display-id="47"`, `display-id="invalid"`, 1),
		strings.Replace(document, `window-meta-missing="true"`, `window-meta-missing="true" display-id="0"`, 1),
		strings.Replace(document, `window-meta-missing="true"`, `window-meta-missing="true" window-meta-missing="true"`, 1),
		strings.Replace(document, `window-meta-missing="true"`, `a11y-click="false" a11y-click="true"`, 1),
	} {
		if _, _, err := parseHierarchy([]byte(bad), 47, 500, 500); CodeOf(err) != CodeHierarchy {
			t.Fatal("accepted conflicting binding")
		}
	}
}

func TestHierarchyRegionProvenance(t *testing.T) {
	const base = `<hierarchy window-list="ok"><windows><window id="8" type="1" layer="0" package="fixture" bounds="[0,0][90,100]" rect="true" touchable="[1,2][89,90]" region-read="true"/></windows></hierarchy>`
	for _, tc := range []struct {
		key, value string
		want       bool
	}{
		{"", "", true}, {`region-read="true"`, "", false}, {`rect="true"`, `rect="false"`, false},
		{`region-read="true"`, `region-read="false"`, false}, {`touchable="[1,2][89,90]"`, "", false},
		{"[1,2][89,90]", "[1,2][1,3]", false}, {"[1,2][89,90]", "bad", false},
	} {
		frame, err := parseHierarchyFrame([]byte(strings.Replace(base, tc.key, tc.value, 1)),
			device.Display{ID: 47, Width: 500, Height: 500})
		if err != nil || !frame.windowKnown || len(frame.windows) != 1 || frame.windows[0].RegionVerified != tc.want {
			t.Fatalf("%v %v", tc, err)
		}
		if tc.value == "bad" && frame.windows[0].Touchable != frame.windows[0].Bounds {
			t.Fatal("lost compatibility rectangle")
		}
	}
}

func TestHierarchyClickEvidenceMatrix(t *testing.T) {
	attr := func(name, value string) string {
		if value == "" {
			return ""
		}
		return " " + name + `="` + value + `"`
	}
	for _, c := range []string{"true", "false", "", "bad"} {
		for _, a := range []string{"true", "false", ""} {
			for _, e := range []string{"true", "false", ""} {
				raw := `<node display-id="0"><node bounds="[0,0][90,100]" text="target" tap-hints="0000"` + attr("clickable", c) + attr("a11y-click", a) + attr("enabled", e) + `/></node>`
				n, root, err := parseHierarchy([]byte(raw), 0, 100, 200)
				if err != nil || n[1].HasClickable != (c != "") || n[1].Clickable != (c == "true") || n[1].TapEvidence.MalformedClickable != (c == "bad") ||
					n[1].TapEvidence.HasA11yClick != (a != "") || n[1].HasEnabled != (e != "") || !n[1].TapEvidence.HasHints {
					t.Fatalf("presence: %s/%s/%s", c, a, e)
				}
				s, err := observation.NewBuilder().Build(&device.Capture{Display: device.Display{Width: 100, Height: 200}, Root: root, Nodes: n})
				if err != nil {
					t.Fatal(err)
				}
				got := s.Tree.Root.Children[0]
				want := protocol.TapConfidence("")
				if c == "true" {
					want = protocol.TapNative
				} else if a == "true" {
					want = protocol.TapDeclared
				}
				if got.TapConfidence != want || (len(got.Actions) > 0) != (want != "") || (got.Enabled != nil) != (e != "") || got.Enabled != nil && *got.Enabled != (e == "true") {
					t.Fatal(c, a, e)
				}
			}
		}
	}
	for _, name := range []string{"visible-to-user", "password", "enabled", "long-clickable", "checked", "checkable", "scrollable", "selected", "focused", "focusable", "editable"} {
		if !readTapEvidence(map[string]string{name: "no"}).MalformedState || readTapEvidence(map[string]string{name: "false"}).MalformedState {
			t.Fatal(name)
		}
	}
}
