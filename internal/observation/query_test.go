package observation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func mustQuery(t testing.TB, target p.QueryTarget, state *p.QueryState) *Query {
	t.Helper()
	q, err := CompileQuery(&target, state)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// The counters exercise each row of the condition table, including empty
// matches on readable frames and the stricter unreadable-frame rule.
func TestQueryConditions(t *testing.T) {
	q := mustQuery(t, p.QueryTarget{Role: p.RoleSwitch}, &p.QueryState{Checked: readBool(false)})
	for _, tc := range []struct {
		name    string
		checked []*bool
		want    [3]string
	}{
		{"missing", nil, [3]string{"unmet", "met", "unmet"}},
		{"one", []*bool{readBool(false)}, [3]string{"met", "unmet", "met"}},
		{"opposite", []*bool{readBool(true)}, [3]string{"unmet", "met", "unmet"}},
		{"unknown", []*bool{nil}, [3]string{"unknown", "unknown", "unknown"}},
		{"one of two", []*bool{readBool(true), readBool(false)}, [3]string{"met", "unmet", "unmet"}},
		{"two", []*bool{readBool(false), readBool(false)}, [3]string{"met", "unmet", "unmet"}},
		{"one and unknown", []*bool{nil, readBool(false)}, [3]string{"met", "unmet", "unmet"}},
		{"neither", []*bool{readBool(true), readBool(true)}, [3]string{"unmet", "met", "unmet"}},
		{"two no success", []*bool{readBool(true), nil}, [3]string{"unknown", "unknown", "unmet"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := rootT(nodeT("n2", p.RoleText, rectT(10, 10, 60, 50), "other"))
			for i, checked := range tc.checked {
				n := plainT(fmt.Sprintf("n%d", i+3), p.RoleSwitch)
				n.Checked = checked
				tree.Root.Children = append(tree.Root.Children, n)
			}
			got := q.Evaluate(ProjectCompactTree(tree))
			if !got.Readable || got.Matches == nil || got.TargetTotal != len(tc.checked) ||
				got.Total != len(got.Matches) || got.UnknownTotal != len(got.Unknown) ||
				got.Condition("") != tc.want[0] || got.Condition("exists") != tc.want[0] ||
				got.Condition("absent") != tc.want[1] || got.Condition("unique") != tc.want[2] {
				t.Fatalf("wrong counters or condition: %+v", got)
			}
		})
	}
	group := plainT("n2", p.RoleGroup)
	group.Context = true
	for _, tree := range []*p.ReadTree{nil, ProjectCompactTree(rootT()), ProjectCompactTree(rootT(group))} {
		got := q.Evaluate(tree)
		if got.Readable || got.Condition("exists") != "unknown" || got.Condition("absent") != "unknown" || got.Condition("unique") != "unknown" {
			t.Fatal("absence cannot follow from an unreadable frame")
		}
	}
	group.Children = []*p.Node{plainT("n3", p.RoleSwitch)}
	if got := q.Evaluate(ProjectCompactTree(rootT(group))); !slices.Equal(got.Matches, []string{"n3"}) {
		t.Fatalf("lost child inside context: %+v", got)
	}
}

func assertQueryMarks(t *testing.T, tree *p.Tree, target p.QueryTarget, state *p.QueryState, want ...p.InspectionMark) {
	t.Helper()
	compact := ProjectCompactTree(tree)
	q := mustQuery(t, target, state)
	got, err := q.Inspect(tree, compact)
	if err != nil || !reflect.DeepEqual(got.Marks, want) {
		t.Fatalf("target %+v marks %+v, want %+v, error %v", target, got.Marks, want, err)
	}
	got.Marks = nil
	if wait := q.Evaluate(compact); !reflect.DeepEqual(got, wait) {
		t.Fatalf("inconsistent summaries inspect %+v wait %+v", got, wait)
	}
}

func hit(ref string, sources ...string) p.InspectionMark {
	return p.InspectionMark{Kind: "match", Ref: ref, Hit: sources}
}

func TestQueryOrigins(t *testing.T) {
	c := newCardFixture()
	target := p.QueryTarget{Text: "城市漫步", Role: p.RoleButton, Action: p.ActionTap, Match: "exact"}
	assertQueryMarks(t, c.tree, target, nil, hit("n2", "n9"))
	assertQueryMarks(t, c.tree, p.QueryTarget{Text: "推荐"}, nil, hit("n2", "n6", "n7"))
	assertQueryMarks(t, c.tree, p.QueryTarget{Text: "推荐|城市", Match: "regex"}, nil, hit("n2", "n6", "n7", "n9"))
	assertQueryMarks(t, c.tree, p.QueryTarget{Action: p.ActionTap}, nil, hit("n2", "n2"), hit("n8", "n8"))
	for _, invalid := range []p.QueryTarget{
		{Text: "城市", Match: "exact"}, {Text: "推荐城市"}, {Text: "城市", Role: p.RoleView},
		{Text: "城市", Action: p.ActionLongPress}, {Text: "28", Role: p.RoleText},
	} {
		assertQueryMarks(t, c.tree, invalid, nil)
	}
	// Moving only the corner through the existing promotion boundary
	// changes the compact role and the match, never the detailed parent.
	promoted := ProjectCompactTree(c.tree)
	c.control.Bounds = rectT(457, 115, 541, 198)
	assertQueryMarks(t, c.tree, target, nil)
	assertQueryMarks(t, c.tree, p.QueryTarget{Text: "城市"}, nil, hit("n9", "n9"))
	q := mustQuery(t, target, nil)
	if _, err := q.Inspect(c.tree, promoted); err == nil {
		t.Fatal("accepted stale projection")
	}
	c = newCardFixture()
	c.wrapper.Children = append(c.wrapper.Children, actionNodeT("n11", p.RoleView, rectT(150, 340, 250, 380), p.ActionTap))
	assertQueryMarks(t, c.tree, target, nil)
	assertQueryMarks(t, c.tree, p.QueryTarget{Text: "推荐"}, nil, hit("n6", "n6"), hit("n7", "n7"))

	parent := actionNodeT("n2", p.RoleView, rectT(20, 20, 300, 250), p.ActionTap)
	wrapper := plainT("n3", p.RoleGroup)
	wrapper.Children = []*p.Node{nodeT("n4", p.RoleText, rectT(25, 25, 250, 60), "推荐", "推荐 2"),
		nodeT("n5", p.RoleText, rectT(25, 75, 250, 105), "推荐")}
	parent.Children = []*p.Node{wrapper}
	plain := rootT(parent)
	assertQueryMarks(t, plain, p.QueryTarget{Text: "推荐"}, nil, hit("n2", "n4", "n5"))
	parent.Checked = nil
	assertQueryMarks(t, plain, p.QueryTarget{Text: "推荐"}, &p.QueryState{Checked: readBool(false)},
		p.InspectionMark{Kind: "unknown", Ref: "n2", Hit: []string{"n4", "n5"}})
}

func TestQueryVisibleSegmentsAndState(t *testing.T) {
	n := plainT("n2", p.RoleInput)
	n.Label = []string{"Straße"}
	n.Value = readString("Straße")
	n.Hint = readString("Prompt")
	n.Resource = readString("hidden_resource")
	n.Actions = []p.Action{p.ActionText}
	tree := rootT(n)
	if len(ProjectCompactTree(tree).Root.Children[0].Label) != 0 {
		t.Fatal("fixture no longer exercises input de-duplication")
	}
	for _, target := range []p.QueryTarget{
		{Text: "STRASSE", Match: "exact"}, {Text: "traSS"}, {Text: "^prompt$", Match: "regex"}, {Action: p.ActionText},
		{Text: "raße|romp", Match: "regex"},
	} {
		assertQueryMarks(t, tree, target, nil, hit("n2", "n2"))
	}
	for _, target := range []p.QueryTarget{
		{Text: "^STRASSE$", Match: "regex"}, {Text: "(?-i)^prompt$", Match: "regex"},
		{Text: "StraßePrompt"}, {Text: "hidden_resource"}, {Text: "input"}, {Text: "n2"},
	} {
		assertQueryMarks(t, tree, target, nil)
	}
	role := p.QueryTarget{Role: p.RoleInput}
	for _, value := range []string{"STRASSE", "Straße ", "straße", ""} {
		assertQueryMarks(t, tree, role, &p.QueryState{Value: &value})
	}
	assertQueryMarks(t, tree, role, &p.QueryState{Value: n.Value}, hit("n2", "n2"))
	n.Value = readString("")
	empty := &p.QueryState{Value: readString("")}
	assertQueryMarks(t, tree, role, empty, hit("n2", "n2"))
	n.Protected = readBool(true)
	unknown := p.InspectionMark{Kind: "unknown", Ref: "n2", Hit: []string{"n2"}}
	assertQueryMarks(t, tree, role, empty, unknown)
	assertQueryMarks(t, tree, p.QueryTarget{Text: "Straße"}, nil)
	n.Protected = readBool(false)
	n.Value = nil
	assertQueryMarks(t, tree, role, empty, unknown)
	n.Checked = nil
	state := &p.QueryState{Checked: readBool(false), Selected: readBool(false), Enabled: readBool(true), Focused: readBool(true)}
	assertQueryMarks(t, tree, role, state)
	n.Focused = readBool(true)
	assertQueryMarks(t, tree, role, state, unknown)
	n.Checked = readBool(false)
	assertQueryMarks(t, tree, role, state, hit("n2", "n2"))
	n.Selected = readBool(true)
	assertQueryMarks(t, tree, role, state)
	n.Enabled = readBool(false)
	assertQueryMarks(t, tree, role, &p.QueryState{Enabled: readBool(false)}, hit("n2", "n2"))
	n.Role = p.RoleButton
	n.Actions = []p.Action{p.ActionTap}
	n.Hint = nil
	prefix := strings.Repeat("长", 250)
	n.Label = []string{prefix + "尾部"}
	assertQueryMarks(t, tree, p.QueryTarget{Role: p.RoleButton}, empty)
	assertQueryMarks(t, tree, p.QueryTarget{Text: "尾部"}, nil)
	assertQueryMarks(t, tree, p.QueryTarget{Text: prefix, Match: "exact"}, nil, hit("n2", "n2"))
	if ProjectDetailedTree(tree).Root.Children[0].Label[0] != prefix+"尾部" {
		t.Fatal("compact truncation changed detailed text")
	}
}

func TestQueryCountsAndCancellation(t *testing.T) {
	q := mustQuery(t, p.QueryTarget{Role: p.RoleSwitch}, &p.QueryState{Checked: readBool(false)})
	tree := rootT()
	for i := range 42 {
		n := plainT(fmt.Sprintf("n%d", i+2), p.RoleSwitch)
		if i%2 != 0 {
			n.Checked = nil
		}
		tree.Root.Children = append(tree.Root.Children, n)
	}
	compact := ProjectCompactTree(tree)
	r, err := q.Inspect(tree, compact)
	if err != nil || len(r.Marks) != 42 || r.TargetTotal != 42 || r.Total != 21 || r.UnknownTotal != 21 ||
		len(r.Matches) != 20 || len(r.Unknown) != 20 || r.Matches[19] != "n40" || r.Unknown[19] != "n41" {
		t.Fatalf("wrong limits: %+v %v", r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if out, err := q.EvaluateContext(ctx, compact); !errors.Is(err, context.Canceled) || out.Readable {
		t.Fatalf("canceled pass returned partial results: %+v %v", out, err)
	}
}

func TestQueryProjectionDoesNotChangeWire(t *testing.T) {
	c := newCardFixture()
	base := ProjectCompactTree(c.tree)
	c.title.Label[0] = "新标题"
	ordinary := ProjectCompactTree(c.tree)
	before := mustJSON(ordinary)
	traced := projectCompactTree(c.tree, make(labelOrigins))
	if !bytes.Equal(before, mustJSON(traced)) {
		t.Fatal("origins affected compact tree")
	}
	a, err := ReadDiff("O1", base, ordinary)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ReadDiff("O1", base, traced)
	if err != nil || !bytes.Equal(mustJSON(a), mustJSON(b)) {
		t.Fatalf("origins affected delta: %v", err)
	}
	q := mustQuery(t, p.QueryTarget{Text: "新标题"}, nil)
	for _, change := range []func(*p.ReadNode){
		func(n *p.ReadNode) { n.Ref = "n100" }, func(n *p.ReadNode) { n.Role = p.RoleView },
		func(n *p.ReadNode) { slices.Reverse(n.Label) }, func(n *p.ReadNode) { n.Checked = nil },
	} {
		candidate := ProjectCompactTree(c.tree)
		change(candidate.Root.Children[0])
		if _, err := q.Inspect(c.tree, candidate); err == nil {
			t.Fatal("missed source misalignment")
		}
	}
}
