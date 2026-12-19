package observation

import (
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// This mirrors the geometry of the investigated action strip with synthetic
// labels. Missing evidence must be tested by subtraction, never by defaults.
func tapRaw(b device.Rect, class string) device.RawNode {
	return device.RawNode{
		Visible: true, RawBounds: b, Bounds: b, ScreenBounds: b, HasScreenBounds: true,
		WindowID: 7, HasWindowID: true, ClassName: class, Package: "test.fixture",
		HasEnabled: true, Enabled: true, HasClickable: true, HasLongClick: true, HasCheckable: true,
		HasChecked: true, HasSelected: true, HasFocused: true, HasPassword: true, HasScrollable: true,
		TapEvidence: device.TapEvidence{HasHints: true, HasA11yClick: true, HasFocusable: true, HasVisible: true, HasEditable: true},
	}
}

func tapCapture(c *capBuilder) *device.Capture {
	f := c.capture()
	f.WindowListKnown = true
	f.Windows = []device.WindowFact{{ID: 7, Package: "test.fixture", Bounds: c.display.Bounds(), Touchable: c.display.Bounds(), SingleRect: true, RegionVerified: true}}
	return f
}

func stripCapture(sequence string, important bool) *device.Capture {
	c := newCap(1264, 2780)
	p := c.add(c.root(), tapRaw(c.display.Bounds(), "strip"))
	for k, v := range sequence {
		x := 802 + (k+min(0, 3-len(sequence)))*147
		b := rect(x, 2580, x+147, 2706)
		n := tapRaw(b, "shell")
		n.TapEvidence.SourceOrdinal = k
		if important {
			n.TapEvidence.Hints = 1
		}
		n.Clickable = v == 'N'
		n.TapEvidence.A11yClick = v == 'D'
		u := c.add(p, n)
		wrap := c.add(u, tapRaw(b, "wrapper"))
		c.add(wrap, tapRaw(rect(x+35, 2580, x+112, 2657), "android.widget.ImageView"))
		text := withText(tapRaw(rect(x+43, 2664, x+103, 2706), "android.widget.TextView"), "12")
		text.TapEvidence.Hints = 1
		c.add(wrap, text)
	}
	return tapCapture(c)
}

func checkTap(t *testing.T, f *device.Capture, i int, want device.TapProof) *Snapshot {
	t.Helper()
	snap, err := NewBuilder().Build(f)
	if err != nil {
		t.Fatal(err)
	}
	n := &snap.Capture.Nodes[i]
	if got := n.TapProof(); got != want {
		t.Fatalf("node %d proof=%v, want %v", i, got, want)
	}
	if want != device.TapNone {
		for ref, index := range snap.Source {
			if index == i {
				pub := find(snap.Tree, ref)
				if pub.TapConfidence != publicTapConfidence(want) || len(pub.Actions) == 0 || pub.Actions[0] != protocol.ActionTap {
					t.Fatalf("public=%+v", pub)
				}
				return snap
			}
		}
		t.Fatalf("no public source for %d", i)
	}
	return snap
}

func TestTapStrip(t *testing.T) {
	for _, tc := range []struct {
		seq       string
		important bool
		want      []device.TapProof
	}{
		{"UND", true, []device.TapProof{device.TapGroup, device.TapNative, device.TapDeclared}},
		{"UN", true, []device.TapProof{device.TapUnit, device.TapNative}},
		{"U", false, []device.TapProof{device.TapNone}},
		{"DUN", false, []device.TapProof{device.TapDeclared, device.TapGroup, device.TapNative}},
		{"DNUU", false, []device.TapProof{device.TapDeclared, device.TapNative, device.TapGroup, device.TapNone}},
		{"DUUN", false, []device.TapProof{device.TapDeclared, device.TapNone, device.TapNone, device.TapNative}},
	} {
		t.Run(tc.seq, func(t *testing.T) {
			f := stripCapture(tc.seq, tc.important)
			for k, want := range tc.want {
				u := 2 + k*4
				snap := checkTap(t, f, u, want)
				for j := u + 1; j < u+4; j++ {
					if snap.Capture.Nodes[j].EffectiveTap() {
						t.Fatal("copied tap to descendant")
					}
				}
				if f.TapPrepared() || f.Nodes[u].TapProof() != f.Nodes[u].DirectTap() {
					t.Fatal("modified frame")
				}
			}
		})
	}
}

func rowCapture(template string) *device.Capture {
	c := newCap(1000, 2000)
	p := c.add(c.root(), scrollable(tapRaw(rect(0, 0, 1000, 1000), "list")))
	for k := range 3 {
		top := k * 210
		n := tapRaw(rect(0, top, 1000, top+200), "row")
		n.TapEvidence.SourceOrdinal = k
		if k == 1 {
			n.Clickable = true
			n.TapEvidence.Focusable = true
			n.TapEvidence.HasA11yClick = false
		}
		if k == 2 {
			n.TapEvidence.A11yClick = true
			n.HasClickable = false
		}
		u := c.add(p, n)
		for j, v := range template {
			b := rect(40+300*j, top+20, 200+300*j, top+150)
			if v == 'i' {
				c.add(u, tapRaw(b, "ImageView"))
				continue
			}
			n := withText(tapRaw(b, "TextView"), "row title")
			if j == 1 {
				n = withRes(n, "test.fixture:id/title")
			}
			c.add(u, n)
		}
	}
	return tapCapture(c)
}

func TestTapRows(t *testing.T) {
	for _, template := range []string{"it", "tt", "itt"} {
		f := rowCapture(template)
		checkTap(t, f, 2, device.TapRow)
		f.Nodes[1].Scrollable = false
		checkTap(t, f, 2, device.TapNone)
	}
	for name, mutate := range map[string]func(*device.Capture){
		"full_resource":      func(c *device.Capture) { c.Nodes[7].ResourceID = "other:id/title" },
		"duplicate_resource": func(c *device.Capture) { c.Nodes[3] = withRes(c.Nodes[3], "test.fixture:id/title") },
		"parent_class":       func(c *device.Capture) { c.Nodes[5].ClassName = "ad" },
		"heading":            func(c *device.Capture) { c.Nodes[4].TapEvidence.Hints = 8 },
		"independent_child":  func(c *device.Capture) { c.Nodes[4].TapEvidence.A11yClick = true },
		"extra_gap":          func(c *device.Capture) { c.Nodes[8].TapEvidence.SourceOrdinal++ },
		"row_top_outside":    func(c *device.Capture) { c.Nodes[8].Bounds.Top = -1 },
		"missing_ref":        func(c *device.Capture) { c.Nodes[8].TapEvidence.A11yClick = false },
	} {
		t.Run(name, func(t *testing.T) { f := rowCapture("it"); mutate(f); checkTap(t, f, 2, device.TapNone) })
	}
}

func TestTapUnitVetoes(t *testing.T) {
	for bit := 1; bit <= 13; bit++ {
		for _, i := range []int{2, 3, 4, 5} {
			f := stripCapture("U", true)
			f.Nodes[i].TapEvidence.Hints |= 1 << bit
			checkTap(t, f, 2, device.TapNone)
		}
	}
	for name, change := range map[string]func(*device.Capture){
		"missing_ancestor":  func(f *device.Capture) { f.Nodes[1].TapEvidence.HasHints = false },
		"ancestor_delegate": func(f *device.Capture) { f.Nodes[1].TapEvidence.Hints |= 1 << 8 },
		"filtered":          func(f *device.Capture) { f.Nodes[3].TapEvidence.FilteredChild = true },
		"detached":          func(f *device.Capture) { f.Nodes[1].TapEvidence.Detached = true },
		"truncated":         func(f *device.Capture) { f.Nodes[3].Truncated = true },
		"meta":              func(f *device.Capture) { f.Nodes[4].TapEvidence.WindowMetaMissing = true },
		"window":            func(f *device.Capture) { f.Nodes[4].WindowID++ },
		"package":           func(f *device.Capture) { f.Nodes[5].Package = "other" },
		"clip":              func(f *device.Capture) { f.Nodes[2].ScreenBounds.Right++ },
		"click_unknown":     func(f *device.Capture) { f.Nodes[2].HasClickable = false },
		"action_unknown":    func(f *device.Capture) { f.Nodes[2].TapEvidence.HasA11yClick = false },
		"state_bad":         func(f *device.Capture) { f.Nodes[2].TapEvidence.MalformedState = true },
		"click_bad":         func(f *device.Capture) { f.Nodes[2].TapEvidence.MalformedClickable = true },
		"unknown_false":     func(f *device.Capture) { f.Nodes[4].HasLongClick = false },
		"enabled":           func(f *device.Capture) { f.Nodes[5].Enabled = false },
		"missing_editable":  func(f *device.Capture) { f.Nodes[3].TapEvidence.HasEditable = false },
		"focus":             func(f *device.Capture) { f.Nodes[3].TapEvidence.Focusable = true },
		"checked":           func(f *device.Capture) { f.Nodes[3].Checked = true },
		"selected":          func(f *device.Capture) { f.Nodes[5].Selected = true },
		"protected":         func(f *device.Capture) { f.Nodes[2].Password = true },
		"scroll":            func(f *device.Capture) { f.Nodes[2].Scrollable = true },
		"important_wrapper": func(f *device.Capture) { f.Nodes[3].TapEvidence.Hints = 1 },
		"important_image":   func(f *device.Capture) { f.Nodes[4].TapEvidence.Hints = 1 },
		"text":              func(f *device.Capture) { f.Nodes[5].TapEvidence.Hints = 0 },
		"own_label":         func(f *device.Capture) { f.Nodes[2] = withDesc(f.Nodes[2], "other") },
		"image_button":      func(f *device.Capture) { f.Nodes[4].ClassName = "android.widget.ImageButton" },
		"second_label":      func(f *device.Capture) { f.Nodes[5] = withDesc(f.Nodes[5], "second") },
		"independent":       func(f *device.Capture) { f.Nodes[4].TapEvidence.A11yClick = true },
		"length":            func(f *device.Capture) { f.Nodes[5].Text = "1234567890123456😀" },
		"region":            func(f *device.Capture) { f.Windows[0].RegionVerified = false },
		"not_rectangle":     func(f *device.Capture) { f.Windows[0].SingleRect = false },
		"touchable":         func(f *device.Capture) { f.Windows[0].Touchable.Bottom = 2705 },
		"overflow":          func(f *device.Capture) { f.WindowListOverflow = true },
		"malformed":         func(f *device.Capture) { f.WindowListMalformed = true },
		"duplicate":         func(f *device.Capture) { f.Windows = append(f.Windows, f.Windows[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			f := stripCapture("UD", true)
			change(f)
			checkTap(t, f, 2, device.TapNone)
			checkTap(t, f, 6, device.TapDeclared)
		})
	}
	f := stripCapture("U", true)
	f.Nodes[5].Text = " 123456789012345\u200b😀 "
	checkTap(t, f, 2, device.TapUnit)
}

func TestTapGroupGeometry(t *testing.T) {
	for _, vertical := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			f := stripCapture("UND", false)
			for k, u := range []int{2, 6, 10} {
				f.Nodes[u].ClassName = string(rune('A' + k))
				target := k
				if reverse {
					target = 2 - k
				}
				left, top := target*147, 0
				if vertical {
					left, top = 0, target*126
				}
				for j := u; j < u+4; j++ {
					n := &f.Nodes[j]
					r := n.Bounds
					dx, dy := left-802-k*147, top-2580
					n.Bounds = rect(r.Left+dx, r.Top+dy, r.Right+dx, r.Bottom+dy)
					n.RawBounds, n.ScreenBounds = n.Bounds, n.Bounds
				}
			}
			checkTap(t, f, 2, device.TapGroup)
			f.Nodes[1].TapEvidence.FilteredChild = true
			checkTap(t, f, 2, device.TapGroup)
			f.Nodes[6].TapEvidence.SourceOrdinal++
			checkTap(t, f, 2, device.TapNone)
		}
	}
	boxes := [3]device.Rect{rect(0, 0, 100, 100), rect(150, 20, 250, 120), rect(300, 0, 420, 100)}
	if groupDirection(boxes) != 1 {
		t.Fatal("inclusive group thresholds")
	}
	for _, bad := range []device.Rect{rect(301, 0, 421, 100), rect(300, 0, 421, 100), rect(300, 0, 420, 101), rect(300, -1, 420, 99)} {
		boxes[2] = bad
		if groupDirection(boxes) != 0 {
			t.Fatalf("accepted %v", bad)
		}
	}
	for _, w := range []int{39, 40, 41, 279, 280, 281} {
		got := pairDirection(rect(0, 0, w, w), rect(0, 0, w, w/2), rect(0, w/2, w, w), 1000, 16)
		if (got == 2) != (w >= 40 && w <= 280) {
			t.Fatalf("width %d", w)
		}
	}
	row := rect(0, 0, 1000, 100)
	if !similarCenters(row, rect(0, 0, 20, 20), row, rect(150, 15, 170, 35)) || similarCenters(row, rect(0, 0, 20, 20), row, rect(151, 15, 171, 35)) {
		t.Fatal("relative centers")
	}
}

func TestTapStructuralIntegrity(t *testing.T) {
	for _, change := range []func(*device.Capture){
		func(f *device.Capture) { f.Nodes[3].Children = append(f.Nodes[3].Children, 4) },
		func(f *device.Capture) { f.Nodes[3].Children = append(f.Nodes[3].Children, 3) },
		func(f *device.Capture) { f.Nodes[5].Index = -1 },
		func(f *device.Capture) { f.Nodes[5].Parent = 0 },
		func(f *device.Capture) { f.Nodes[3].Children = f.Nodes[3].Children[:1] },
		func(f *device.Capture) { f.Nodes[3].Children[0] = 99 },
	} {
		f := stripCapture("U", true)
		change(f)
		if got, err := PrepareTap(f, nil); err == nil || got != nil {
			t.Fatal("accepted invalid graph")
		}
	}
	f := stripCapture("U", true)
	prep, err := PrepareTap(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := PrepareTap(prep, nil); err != nil || again != prep {
		t.Fatal("rebuilt sealed frame")
	}
	f.TapProofs = append([]device.TapProof(nil), prep.TapProofs...)
	f.TapProofs[2] = device.TapNative
	f.Nodes[2].TapEvidence.Hints = 0
	checkTap(t, f, 2, device.TapNone)
	if prep.Nodes[2].TapProof() != device.TapUnit {
		t.Fatal("leaked across frames")
	}
	c := newCap(100, 200)
	c.root()
	for range 19999 {
		c.add(0, visible(rect(0, 0, 1, 1)))
	}
	count := 0
	if got, err := PrepareTap(c.capture(), func() bool { count++; return count == 400 }); err != errTapStopped || got != nil {
		t.Fatalf("not interruptible %d %v", count, err)
	}
	if _, err := PrepareTap(c.capture(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestTapConflictResolution(t *testing.T) {
	// Reachable: equal-area competing siblings with disjoint source leaves.
	f := stripCapture("UU", true)
	for j := 2; j < 6; j++ {
		f.Nodes[j+4].RawBounds = f.Nodes[j].Bounds
		f.Nodes[j+4].Bounds = f.Nodes[j].Bounds
		f.Nodes[j+4].ScreenBounds = f.Nodes[j].Bounds
	}
	checkTap(t, f, 2, device.TapNone)
	checkTap(t, f, 6, device.TapNone)
	for _, tc := range []struct {
		differentRect, differentLeaves bool
		inner, outerWant, innerWant    device.TapProof
	}{
		{false, false, device.TapUnit, device.TapUnit, device.TapNone},
		{true, false, device.TapUnit, device.TapNone, device.TapNone},
		{false, true, device.TapUnit, device.TapNone, device.TapNone},
		{true, false, device.TapGroup, device.TapNone, device.TapGroup},
	} {
		f := stripCapture("U", true)
		if tc.differentRect {
			f.Nodes[3].Bounds.Left++
		}
		b := tapBuilder{frame: f, info: make([]tapInfo, len(f.Nodes)), direct: make([]device.TapProof, len(f.Nodes)), stopped: func() bool { return false }}
		if err := b.scan(); err != nil {
			t.Fatal(err)
		}
		b.info[2].proof, b.info[3].proof = device.TapUnit, tc.inner
		b.info[2].shape.leaves = [3]int{4, 5}
		b.info[3].shape.leaves = [3]int{4, 5}
		if tc.differentLeaves {
			b.info[3].shape.leaves[0] = 3
		}
		if err := b.resolve(); err != nil || b.direct[2] != tc.outerWant || b.direct[3] != tc.innerWant {
			t.Fatalf("%+v -> %v %v", tc, b.direct, err)
		}
	}
}

func TestTapGeometryLimits(t *testing.T) {
	limit := int64(1 << 31)
	if int64(int(limit)) != limit {
		t.Skip("host int cannot represent malformed Android coordinates")
	}
	for name, mutate := range map[string]func(*device.Capture){
		"window id outside Android range": func(f *device.Capture) {
			f.Windows[0].ID = int(limit)
			for i := 1; i < len(f.Nodes); i++ {
				f.Nodes[i].WindowID = int(limit)
			}
		},
		"overflow region": func(f *device.Capture) { f.Windows[0].Touchable.Left = int(-limit - 1) },
		"overflow bounds": func(f *device.Capture) { f.Windows[0].Bounds.Right = int(limit) },
		"broken hints":    func(f *device.Capture) { f.Nodes[1].TapEvidence.Hints = 1 << 14 },
	} {
		t.Run(name, func(t *testing.T) {
			f := stripCapture("UN", true)
			mutate(f)
			checkTap(t, f, 2, device.TapNone)
			checkTap(t, f, 6, device.TapNative)
		})
	}
	huge := rect(0, 0, 1<<31-1, 1<<31-1)
	if similarCenters(huge, rect(0, 0, 10, 10), huge, rect(1<<31-11, 1<<31-11, 1<<31-1, 1<<31-1)) {
		t.Fatal("overflow comparing far relative centers")
	}
	for _, tc := range []struct {
		unit, image, text device.Rect
		want              int
	}{
		{rect(0, 0, 240, 80), rect(0, 0, 48, 20), rect(128, 10, 236, 60), 1},
		{rect(0, 0, 240, 80), rect(0, 0, 47, 20), rect(128, 10, 236, 60), 0},
		{rect(0, 0, 240, 80), rect(0, 0, 48, 20), rect(129, 10, 236, 60), 0},
		{rect(0, 0, 240, 80), rect(0, 0, 48, 20), rect(128, 11, 236, 60), 0},
		{rect(0, 0, 241, 80), rect(0, 0, 60, 50), rect(61, 0, 236, 60), 0},
		{rect(0, 0, 100, 100), rect(50, 0, 100, 100), rect(0, 0, 50, 100), -1},
		{rect(0, 0, 100, 100), rect(0, 50, 100, 100), rect(0, 0, 100, 50), -2},
	} {
		if got := pairDirection(tc.unit, tc.image, tc.text, 1000, 1); got != tc.want {
			t.Errorf("got %d for %+v", got, tc)
		}
	}
}

func TestTapRowThresholds(t *testing.T) {
	// Each unit has two independent passive texts. Keep identity, coverage
	// and relative centers fixed while varying one boundary at a time.
	for _, tc := range []struct {
		width, height, thirdHeight, dx, gap, length int
		valid                                       bool
	}{
		{700, 60, 75, 50, 20, 48, true}, {699, 60, 75, 50, 20, 48, false},
		{700, 59, 73, 50, 19, 48, false}, {700, 60, 76, 50, 20, 48, false},
		{700, 60, 75, 51, 20, 48, false}, {700, 60, 75, 50, 21, 48, false},
		{700, 60, 75, 50, 20, 49, false}, {700, 240, 240, 50, 80, 48, true},
		{700, 241, 241, 50, 80, 48, false},
	} {
		f := rowCapture("tt")
		for k, i := range []int{2, 5, 8} {
			x, y, h := 0, k*(tc.height+tc.gap), tc.height
			if k == 2 {
				x, h = tc.dx, tc.thirdHeight
			}
			for j, r := range []device.Rect{rect(x, y, x+tc.width, y+h), rect(x+5, y, x+305, y+h), rect(x+320, y, x+620, y+h)} {
				n := &f.Nodes[i+j]
				n.Bounds, n.RawBounds, n.ScreenBounds = r, r, r
			}
		}
		f.Nodes[3].Text = strings.Repeat("字", tc.length)
		want := device.TapNone
		if tc.valid {
			want = device.TapRow
		}
		checkTap(t, f, 2, want)
	}
}
