package observation

import (
	"slices"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

func TestReadV8FixedBaseline(t *testing.T) {
	button := func(ref, label string) *protocol.ReadNode {
		n := readR(ref, protocol.RoleButton, label)
		n.Actions = []protocol.Action{protocol.ActionTap}
		return n
	}
	group := readR("n10", protocol.RoleGroup, "歌单")
	for i, name := range []string{"晨跑", "阅读", "旅行", "睡前", "通勤", "午后", "运动"} {
		group.Children = append(group.Children, button("n"+itoa(11+i), name))
	}
	base := readRootR(group)
	current := UnpackTree(base)
	p := current.Root.Children[0]
	p.Children[0].Selected = new(true)
	nested := readR("n20", protocol.RoleGroup, "特别关注", p.Children[1], button("n21", "学习"))
	p.Children = append(append(p.Children[:1:1], p.Children[3:]...), nested)
	const wantJSON = `{"format":"delta","base":"O100_1","view":"compact","updates":[{"ref":"n11","role":"button","label":["晨跑"],"actions":["tap"],"selected":true}],"children":{"n10":[{"rest":true,"except":["n12","n13"]},{"ref":"n20","role":"group","label":["特别关注"],"children":[{"refs":["n12"]},{"ref":"n21","role":"button","label":["学习"],"actions":["tap"]}]}]}}`
	const wantText = `tree v8 delta base=O100_1

updates
 n11 button "晨跑" selected=true

children n10
 rest - n12 n13
 n20 group "特别关注"
  refs n12
  n21 button "学习"
end tree
`
	d := mustReadDelta(t, "O100_1", base, current)
	if got := readWireText(t, d); got != wantJSON {
		t.Errorf("JSON %s", got)
	}
	if got, ok := treetext.EncodeDelta("O100_2", d); !ok || got != wantText {
		t.Errorf("text %q", got)
	}
	var wire protocol.ReadDelta
	if err := protocol.Decode([]byte(wantJSON), &wire); err != nil {
		t.Fatal(err)
	}
	mustReadApplyEqual(t, base, &wire, current)
}

// Exhaustively price even non-maximal rest spans using the real UTF-8 block.
// n50 is a foreign baseline sibling and n99 is a new definition.
func TestReadV8RestExhaustive(t *testing.T) {
	ids := []string{"n17", "n2", "n101", "n11"}
	const parent = "n1"
	cases := 0
	for size := 0; size <= len(ids); size++ {
		old := ids[:size]
		pool := append(slices.Clone(old), "n50", "n99")
		b := readIndex{Children: map[string][]string{parent: old}, Nodes: map[string]*protocol.ReadNode{parent: readR(parent, protocol.RoleRoot, "root")}}
		for _, ref := range pool[:len(pool)-1] {
			b.Nodes[ref] = readR(ref, protocol.RoleText, "old")
		}
		fresh := readR("n99", protocol.RoleText, "新增")
		var visit func([]string)
		visit = func(list []string) {
			if !slices.Equal(old, list) {
				cases++
				c := readIndex{Children: map[string][]string{parent: list}, Nodes: map[string]*protocol.ReadNode{"n99": fresh}, Parent: map[string]string{}}
				for _, r := range list {
					c.Parent[r] = parent
				}
				var except []string
				for _, r := range old {
					if !slices.Contains(list, r) {
						except = append(except, r)
					}
				}
				render := func(items []protocol.ReadChild) string {
					d := emptyReadDelta("O1")
					d.Children = map[string][]protocol.ReadChild{parent: items}
					text, ok := treetext.EncodeDelta("O2", d)
					if !ok {
						t.Fatalf("invalid candidate: %+v", items)
					}
					return text
				}
				candidate := func(lo, hi int) string {
					items := []protocol.ReadChild{}
					explicit := func(refs []string) {
						before, after := refs, []string(nil)
						if pos := slices.Index(refs, "n99"); pos >= 0 {
							before, after = refs[:pos], refs[pos+1:]
						}
						if len(before) > 0 {
							items = append(items, protocol.ReadChild{Refs: before})
						}
						if after != nil {
							items = append(items, protocol.ReadChild{Node: fresh})
						}
						if len(after) > 0 {
							items = append(items, protocol.ReadChild{Refs: after})
						}
					}
					if hi > lo {
						explicit(list[:lo])
						items = append(items, protocol.ReadChild{Rest: true, Except: except})
						explicit(list[hi:])
					} else {
						explicit(list)
					}
					return render(items)
				}
				best := candidate(0, 0)
				for i := range list {
					previous := -1
					for j := i; j < len(list); j++ {
						pos := slices.Index(old, list[j])
						if pos <= previous {
							break
						}
						previous = pos
						if other := candidate(i, j+1); len(other) < len(best) {
							best = other
						}
					}
				}
				if got := render(readList(b, c, parent)); got != best {
					t.Fatalf("old %v current %v: got %q want %q", old, list, got, best)
				}
			}
			for _, r := range pool {
				if !slices.Contains(list, r) {
					visit(append(list, r))
				}
			}
		}
		visit(nil)
	}
	t.Logf("%d changed sequences", cases)
}

func TestReadV8LongAppend(t *testing.T) {
	base := benchmarkDeltaTree(1500)
	current := UnpackTree(base)
	p := current.Root.Children[0]
	p.Children = append(p.Children, readR("n1501", protocol.RoleText, "末项"))
	d := mustReadDelta(t, "O1", base, current)
	got, ok := treetext.EncodeDelta("O2", d)
	if !ok || !strings.Contains(got, "children n2\n rest\n n1501 \"末项\"\nend tree\n") || len(got) > 100 {
		t.Fatalf("tail append block %d bytes", len(got))
	}
	mustReadApplyEqual(t, base, mustReadRoundTrip(t, d), current)
}
