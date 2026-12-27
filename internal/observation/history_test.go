package observation

import (
	"context"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func historyFrame(labels ...string) *device.Capture {
	c := newCap(1080, 2400)
	root := c.root()
	for i, label := range labels {
		n := withText(withClass(visible(rect(10, i*100, 500, i*100+80)), "android.widget.TextView"), label)
		n.Package = "app"
		c.add(root, n)
	}
	cap := c.capture()
	cap.Foreground = device.Foreground{State: device.ForegroundPresent, Package: "app", TaskID: new(42)}
	return cap
}

func TestHistoryVotes(t *testing.T) {
	frame := historyFrame("coupon")
	b := NewBuilder()
	first := buildOne(t, b, frame)
	prev := buildOne(t, b, historyFrame("other"))
	old := first.Refs[1]
	other := buildOne(t, NewBuilder(), historyFrame("another", "extra", "coupon"))
	dup := buildOne(t, NewBuilder(), historyFrame("coupon", "coupon"))
	wrongTask := buildOne(t, NewBuilder(), historyFrame("coupon"))
	wrongTask.Capture.Foreground.TaskID = new(7)
	wrongPkg := buildOne(t, NewBuilder(), historyFrame("coupon"))
	wrongPkg.Capture.Foreground.Package = "other"
	for _, tc := range []struct {
		name    string
		target  *device.Capture
		history []*Snapshot
		want    bool
	}{
		{"recent", frame, []*Snapshot{first, first}, true},
		{"conflict", frame, []*Snapshot{first, other}, false},
		{"reverse", frame, []*Snapshot{other, first}, false},
		{"duplicates", frame, []*Snapshot{first, dup}, false},
		{"currentDuplicates", historyFrame("coupon", "coupon"), []*Snapshot{first}, false},
		{"task", frame, []*Snapshot{wrongTask}, false},
		{"package", frame, []*Snapshot{wrongPkg}, false},
		{"noEvidence", frame, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := b.nextRef
			s, commit, err := b.CandidateWithHistory(t.Context(), tc.target, tc.history)
			if err != nil || commit == nil {
				t.Fatalf("candidate: %v", err)
			}
			for _, r := range s.Refs[1:] {
				if (r == old) != tc.want {
					t.Fatalf("refs %v, old %s", s.Refs, old)
				}
			}
			if b.prev != prev || b.nextRef != next {
				t.Fatal("probe changed continuity")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, commit, err := b.CandidateWithHistory(ctx, frame, []*Snapshot{first}); err == nil || commit != nil {
		t.Fatal("cancelled probe committable")
	}
	next := b.nextRef
	_, commit, err := b.CandidateWithHistory(t.Context(), frame, []*Snapshot{first})
	if err != nil {
		t.Fatal(err)
	}
	commit()
	if b.nextRef != next {
		t.Fatal("recovery consumed new ref")
	}
}

func TestHistoryAtomicBudgetAndPreviousVeto(t *testing.T) {
	cap := historyFrame("coupon")
	first := buildOne(t, NewBuilder(), cap)
	for _, tc := range []struct {
		name   string
		budget int
		prev   []string
		want   bool
	}{
		{"exact", 5, nil, true}, {"short", 4, nil, false}, {"ambiguousPrevious", 5, []string{"coupon", "coupon"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := &publicMatchIndex{root: 0, order: []int{0, 1}, curPos: []int{0, 1}, curParent: []int{-1, 0}, curChildren: [][]int{{1}, nil}, curContext: make([]bool, 2), curKey: []matchKey{{}, signature(&cap.Nodes[1], protocol.RoleText)}}
			if tc.prev != nil {
				idx.prevRef = buildOne(t, NewBuilder(), historyFrame(tc.prev...)).Refs
			}
			refs := []string{first.Refs[0], ""}
			recoverHistory(t.Context(), idx, cap, refs, []*Snapshot{first}, tc.budget)
			if (refs[1] == first.Refs[1]) != tc.want {
				t.Fatalf("refs %v", refs)
			}
		})
	}
}

func TestHistoryActionEvidence(t *testing.T) {
	fg := historyFrame().Foreground
	parent := matchKey{pkg: "app", label: "product"}
	leaf := matchKey{pkg: "app", role: protocol.RoleButton, label: "buy", actions: 1, hasRes: true, resource: "buy"}
	if !eligibleHistoryLeaf(leaf, parent, false, fg) {
		t.Fatal("qualified button rejected")
	}
	if eligibleHistoryLeaf(leaf, parent, true, fg) {
		t.Fatal("root action recovered")
	}
	for _, mutate := range []func(*matchKey){func(k *matchKey) { k.hasRes = false }, func(k *matchKey) { k.editable = true }, func(k *matchKey) { k.protected = true }, func(k *matchKey) { k.label = "" }} {
		k := leaf
		mutate(&k)
		if eligibleHistoryLeaf(k, parent, false, fg) {
			t.Fatal("weak evidence accepted")
		}
	}
	parent.label = ""
	if eligibleHistoryLeaf(leaf, parent, false, fg) {
		t.Fatal("anonymous parent accepted")
	}
}

func TestHistoryCompetingRefsAndParentConflict(t *testing.T) {
 // Distinct historical frames may associate the same ref with different labels.
 a:=buildOne(t,NewBuilder(),historyFrame("a"))
 b:=buildOne(t,NewBuilder(),historyFrame("b"))
 builder:=NewBuilder()
 buildOne(t,builder,historyFrame())
 builder.nextRef=3 // n2 was allocated in both historical frames.
 s,_,err:=builder.CandidateWithHistory(t.Context(),historyFrame("a","b"),[]*Snapshot{a,b})
 if err!=nil{t.Fatal(err)}
 if s.Refs[1]=="n2"||s.Refs[2]=="n2"||s.Refs[1]==s.Refs[2]{t.Fatal("duplicate ref")}

 frame:=func(parent string)*device.Capture{
 c:=historyFrame(parent,"buy")
 c.Nodes[0].Children=[]int{1}
 c.Nodes[1].Children=[]int{2}
 c.Nodes[2].Parent=1
 c.Nodes[2].Depth=2
 c.Nodes[2].ResourceID="buy"
 c.Nodes[2].ResourceSet=true
 c.Nodes[2].HasClickable=true
 c.Nodes[2].Clickable=true
 return c
 }
 old:=buildOne(t,NewBuilder(),frame("product"))
 weak:=buildOne(t,NewBuilder(),frame("different"))
 cap:=frame("product")
 parent:=signature(&cap.Nodes[1],old.Tree.Root.Children[0].Role)
 leaf:=signature(&cap.Nodes[2],old.Tree.Root.Children[0].Children[0].Role)
 idx:=&publicMatchIndex{root:0,order:[]int{0,1,2},curPos:[]int{0,1,2},curParent:[]int{-1,0,1},curChildren:[][]int{{1},{2},nil},curContext:make([]bool,3),curKey:[]matchKey{{},parent,leaf}}
 for _,tc:=range []struct{history []*Snapshot;want bool}{{[]*Snapshot{old},true},{[]*Snapshot{old,weak},false}}{
 refs:=[]string{old.Refs[0],old.Refs[1],""}
 recoverHistory(t.Context(),idx,cap,refs,tc.history,100)
 if (refs[2]==old.Refs[2])!=tc.want{t.Fatalf("parent conflict, refs %v",refs)}
 }
}
