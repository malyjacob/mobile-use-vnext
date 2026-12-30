package observation

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func decorationFrame(words []string) *device.Capture {
	c := newCap(1080, 2400)
	root := c.root()
	for i, s := range words {
		r := withText(withClass(visible(rect(0, i*10, 50, i*10+10)), "android.widget.TextView"), s)
		r.HasEnabled, r.Enabled, r.HasFocused, r.HasSelected, r.HasChecked, r.HasPassword = true, true, true, true, true, true
		r.HasClickable, r.HasLongClick, r.HasScrollable, r.HasCheckable = true, true, true, true
		c.add(root, r)
	}
	c.add(root, withRes(clickable(visible(rect(100, 100, 200, 200))), "app:id/OBFUSCATED"))
	return c.capture()
}

func wheel(n, start, step int) []string {
	w := make([]string, n)
	for i := range w {
		w[i] = strconv.Itoa((start + 10*n + step*i) % 10)
	}
	return w
}

func TestDecorationBaseline(t *testing.T) {
	w := append(slices.Repeat([]string{"GJ#MR7FJ"}, 52), wheel(100, 4, 1)...)
	s := buildOne(t, NewBuilder(), decorationFrame(w))
	nodes := s.Tree.Root.Children
	if len(nodes) != 3 || !slices.Equal(nodes[0].Label, []string{"GJ#MR7FJ", "×52"}) || !slices.Equal(nodes[1].Label, []string{"数字 0-9", "×100"}) {
		t.Errorf("children=%d", len(nodes))
	}
	if n := nodes[len(nodes)-1]; n.Resource != nil || len(n.Actions) == 0 {
		t.Error("resource or action")
	}
}

func TestDecorationThreshold(t *testing.T) {
	bad := wheel(25, 0, 1)
	bad[24] = "5"
	for _, tc := range []struct {
		w    []string
		fold bool
	}{
		{wheel(19, 1, 1), false}, {wheel(20, 1, -1), true}, {wheel(21, 9, 1), true}, {bad, false}, {wheel(20, 0, 0), false},
		{slices.Repeat([]string{"a"}, 7), false}, {slices.Repeat([]string{strings.Repeat("字", 32)}, 8), true}, {slices.Repeat([]string{strings.Repeat("字", 33)}, 8), false},
	} {
		n := len(buildOne(t, NewBuilder(), decorationFrame(tc.w)).Tree.Root.Children)
		if (n == 2) != tc.fold {
			t.Errorf("size=%d children=%d", len(tc.w), n)
		}
	}
}

func TestDecorationBarriers(t *testing.T) {
	for name, change := range map[string]func(*device.RawNode){
		"id":          func(r *device.RawNode) { *r = withRes(*r, "id/fixed") },
		"hidden":      func(r *device.RawNode) { r.Visible = false },
		"window":      func(r *device.RawNode) { r.HasWindowID = true },
		"package":     func(r *device.RawNode) { r.Package = "other" },
		"class":       func(r *device.RawNode) { r.ClassName = "OtherTextView" },
		"description": func(r *device.RawNode) { *r = withDesc(*r, r.Text) },
		"protection":  func(r *device.RawNode) { r.Password = true },
		"selected":    func(r *device.RawNode) { r.Selected = true },
		"state":       func(r *device.RawNode) { r.HasFocused = false },
		"capability":  func(r *device.RawNode) { r.HasScrollable = false },
		"action":      func(r *device.RawNode) { r.Clickable = true },
		"invalid":     func(r *device.RawNode) { r.EvidenceInvalid = true },
		"truncated":   func(r *device.RawNode) { r.Truncated = true },
		"input":       func(r *device.RawNode) { r.TextSource = "source" },
		"focusable":   func(r *device.RawNode) { r.TapEvidence = device.TapEvidence{HasFocusable: true, Focusable: true} },
		"touch":       func(r *device.RawNode) { r.TapEvidence = device.TapEvidence{HasHints: true, Hints: tapMissingSlot} },
	} {
		t.Run(name, func(t *testing.T) {
			c := decorationFrame(slices.Repeat([]string{"text"}, 12))
			change(&c.Nodes[6])
			if len(buildOne(t, NewBuilder(), c).DecorationSource) != 0 {
				t.Fatal("crossed barrier")
			}
		})
	}
	for _, id := range []string{"obfuscated", "id/OBFUSCATED", "com.xingin.xhs:id/0_resource_name_obfuscated", "app:id/obfuscated_title", "com.obfuscated.app:id/normal_btn", "obfuſcated", "normal"} {
		c := decorationFrame(nil)
		c.Nodes[1].ResourceID = id
		s := buildOne(t, NewBuilder(), c)
		r := &s.Capture.Nodes[1]
		n := s.Tree.Root.Children[0]
		omit := id == "obfuscated" || id == "id/OBFUSCATED" || id == "com.xingin.xhs:id/0_resource_name_obfuscated" || id == "app:id/obfuscated_title"
		rawKey := signature(r, n.Role)
		if (n.Resource == nil) != omit || publicSignature(r, n.Role).hasRes == omit ||
			rawKey.hasRes == omit || (omit && rawKey.resource != "") || (!omit && rawKey.resource != id) || r.ResourceID != id {
			t.Fatal("resource evidence")
		}
	}
}

func compactDecoration(s *Snapshot) *protocol.ReadTree {
	return ProjectCompactTreeWithDecorations(s.Tree, s.DecorationSource)
}

func TestDecorationContinuity(t *testing.T) {
	b := NewBuilder()
	frame := func(n, start int) *device.Capture {
		return decorationFrame(append(slices.Repeat([]string{"word"}, n), wheel(21, start, 1)...))
	}
	a := buildOne(t, b, frame(52, 1))
	z := buildOne(t, b, frame(53, 8))
	if !slices.Equal(a.Refs, z.Refs) || len(z.Refs) != 4 || len(z.Source) != 2 || len(z.DecorationSource[z.Refs[1]]) != 53 {
		t.Fatal("partition or continuity")
	}
	x, y := compactDecoration(a), compactDecoration(z)
	delta, err := ReadDiff("O1", x, y)
	if err != nil {
		t.Fatal(err)
	}
	mustReadApplyEqual(t, x, delta, y)
	for _, text := range []string{"word", "×53", "数字 0-9", "×21", "0"} {
		q, api := CompileQuery(&protocol.QueryTarget{Text: text, Match: "exact"}, nil)
		if api != nil {
			t.Fatal(api)
		}
		r, err := q.InspectWithDecorations(z.Tree, y, z.DecorationSource)
		if err != nil || (len(r.Matches) == 1) != (text != "0") {
			t.Fatal("query")
		}
	}
	small := buildOne(t, b, frame(7, 1))
	if slices.Contains(small.Refs, z.Refs[1]) {
		t.Fatal("threshold reused summary")
	}
	b.hasBudgetLimit = true
	b.budgetLimit = 0
	fresh := buildOne(t, b, frame(7, 2))
	if slices.Contains(fresh.Refs, small.Refs[8]) {
		t.Fatal("reused on exhausted budget")
	}
	b = NewBuilder()
	words := slices.Repeat([]string{"word"}, 8)
	both := append(append(slices.Clone(words), "gap"), words...)
	a = buildOne(t, b, decorationFrame(both))
	z = buildOne(t, b, decorationFrame(both))
	if len(z.DecorationSource) != 2 {
		t.Fatal("merged distinct runs")
	}
	for ref := range z.DecorationSource {
		if a.DecorationSource[ref] != nil {
			t.Fatal("ambiguous reuse")
		}
	}
	q, _ := CompileQuery(&protocol.QueryTarget{Text: "word", Match: "exact"}, nil)
	if len(q.Evaluate(compactDecoration(z)).Matches) != 2 {
		t.Fatal("multiple hits")
	}
}

func TestDecorationHistory(t *testing.T) {
	b := NewBuilder()
	c := decorationFrame(append(slices.Repeat([]string{"word"}, 8), "coupon"))
	c.Foreground = historyFrame().Foreground
	for i := range c.Nodes {
		c.Nodes[i].Package = "app"
	}
	a := buildOne(t, b, c)
	buildOne(t, b, historyFrame("other"))
	z, _, err := b.CandidateWithHistory(t.Context(), historyFrame("coupon"), []*Snapshot{a})
	if err != nil || z.Refs[1] != a.Refs[2] {
		t.Fatal("lost leaf after summary")
	}
}

func TestDecorationProjection(t *testing.T) {
	for _, wrap := range []bool{true, false} {
		c := newCap(1080, 2400)
		parent := c.add(c.root(), scrollable(visible(rect(0, 0, 900, 2000))))
		if wrap {
			parent = c.add(parent, visible(rect(0, 0, 900, 2000)))
		}
		for _, r := range decorationFrame(slices.Repeat([]string{"word"}, 8)).Nodes[1:9] {
			c.add(parent, r)
		}
		s := buildOne(t, NewBuilder(), c.capture())
		if s.Tree.Root.Children[0].Axis != protocol.AxisY {
			t.Fatal("axis")
		}
	}
	c := newCap(1080, 2400)
	p := c.add(c.root(), clickable(withRes(withClass(visible(rect(0, 0, 800, 1600)), "android.view.View"), "id/keep")))
	for _, r := range decorationFrame(slices.Repeat([]string{"word"}, 8)).Nodes[1:9] {
		c.add(p, withRes(r, "id/oBfusCatED"))
	}
	for _, label := range []string{"", "word ×8"} {
		c.nodes[p] = withText(c.nodes[p], label)
		s := buildOne(t, NewBuilder(), c.capture())
		n := compactDecoration(s).Root.Children[0]
		if len(n.Children) != 1 || n.Role != s.Tree.Root.Children[0].Role || label == "" && (n.Resource == nil || *n.Resource != "keep") {
			t.Fatal("summary changed parent")
		}
	}
	c.nodes[2].Bounds = device.Rect{}
	s := buildOne(t, NewBuilder(), c.capture())
	if s.Tree.Root.Children[0].Children[0].Bounds != nil {
		t.Fatal("partial geometry")
	}
}

type stopDecoration struct {
	context.Context
	remaining int
}

func (s *stopDecoration) Err() error {
	s.remaining--
	if s.remaining <= 0 {
		return context.Canceled
	}
	return nil
}

func TestDecorationCancel(t *testing.T) {
	b := NewBuilder()
	c := decorationFrame(wheel(600, 1, 1))
	cap, err := PrepareTap(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	next := b.nextRef
	s, commit, err := b.CandidateWithHistory(&stopDecoration{t.Context(), 6}, cap, nil)
	if err != context.Canceled || s != nil || commit != nil || b.nextRef != next || b.Previous() != nil {
		t.Fatal("cancelled candidate")
	}
}

func BenchmarkDecoration(b *testing.B) {
	c := decorationFrame(append(slices.Repeat([]string{"GJ#MR7FJ"}, 52), wheel(100, 1, 1)...))
	builder := NewBuilder()
	b.ReportAllocs()
	for b.Loop() {
		s, err := builder.Build(c)
		if err != nil {
			b.Fatal(err)
		}
		compactDecoration(s)
	}
}
