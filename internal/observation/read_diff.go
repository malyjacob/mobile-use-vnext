package observation

import (
	"bytes"
	"sort"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type readIndex = planIndex[*protocol.ReadNode]

// Historical full trees can contain chains. The current public delta always
// addresses individual nodes and never uses a chain as a definition.
func indexCompact(t *protocol.ReadTree) (*protocol.ReadTree, readIndex, error) {
	if t == nil || t.View != protocol.ViewCompact {
		return nil, readIndex{}, notRepresentable("compact tree required")
	}
	if err := t.Validate(); err != nil {
		return nil, readIndex{}, notRepresentable("invalid compact tree: %v", err)
	}
	if readTreeHasChain(t.Root) {
		t = UnpackTree(t)
	}
	idx, err := indexPlanTree(t.Root, planAdapter[*protocol.ReadNode, struct{}]{
		IsNil: func(n *protocol.ReadNode) bool { return n == nil },
		ValidTap: func(n *protocol.ReadNode) bool {
			return protocol.ValidTapConfidence(n.Actions, n.TapConfidence, n.Context || n.Role == protocol.RoleRoot)
		},
		Ref:      func(n *protocol.ReadNode) string { return n.Ref },
		Children: func(n *protocol.ReadNode) []*protocol.ReadNode { return n.Children },
	})
	return t, idx, err
}

// ReadDiff represents current directly against the specified full. Verify
// both logical equality and the canonical full encoding before selection.
func ReadDiff(baseID string, base, current *protocol.ReadTree) (*protocol.ReadDelta, error) {
	base, b, err := indexCompact(base)
	if err != nil {
		return nil, err
	}
	current, c, err := indexCompact(current)
	if err != nil {
		return nil, err
	}
	if b.Root != c.Root {
		return nil, notRepresentable("root ref changed")
	}
	d := &protocol.ReadDelta{Format: "delta", Base: baseID, View: protocol.ViewCompact}
	for _, ref := range c.Order {
		old, now := b.Nodes[ref], c.Nodes[ref]
		if old == nil {
			continue
		}
		if old.Role != now.Role {
			return nil, notRepresentable("role of %q changed", ref)
		}
		if !sameReadOwn(old, now) {
			d.Updates = append(d.Updates, now.CloneOwn())
		}
		if !sameRefList(b.Children[ref], c.Children[ref]) {
			if d.Children == nil {
				d.Children = make(map[string][]protocol.ReadChild)
			}
			d.Children[ref] = readList(b, c, ref)
		}
	}
	sort.Slice(d.Updates, func(i, j int) bool { return protocol.LessPublicRef(d.Updates[i].Ref, d.Updates[j].Ref) })
	applied, err := applyReadDelta(base, b, d)
	if err != nil {
		return nil, notRepresentable("delta does not apply: %v", err)
	}
	if applied.Format != current.Format || applied.Scope != current.Scope || !equalReadNode(applied.Root, current.Root) {
		return nil, notRepresentable("delta does not reconstruct the current read tree")
	}
	encoded, err := protocol.JSON(applied)
	if err != nil || !bytes.Equal(encoded, mustJSON(current)) {
		return nil, notRepresentable("delta does not reconstruct canonical full bytes")
	}
	return d, nil
}

func sameReadOwn(a, b *protocol.ReadNode) bool {
	left, right := *a, *b
	left.Children, right.Children = nil, nil
	return equalReadNode(&left, &right)
}

// readRest chooses an interval [start,end) to inherit. Every maximal run
// contains baseline siblings in increasing original order. A new definition
// or foreign sibling splits the run. Only the refs line containing the run
// changes cost, so neither new subtrees nor candidate lists are copied.
func readRest(b, c readIndex, parent string) (start, end int, except []string) {
	old, list := b.Children[parent], c.Children[parent]
	if len(old) == 0 || len(list) == 0 {
		return
	}
	pos := make(map[string]int, len(old))
	restCost := len(" rest\n")
	for i, r := range old {
		pos[r] = i + 1
		if c.Parent[r] != parent {
			if len(except) == 0 {
				restCost += len(" -")
			}
			except = append(except, r)
			restCost += 1 + len(r)
		}
	}
	best := 0
	for i := 0; i < len(list); {
		if pos[list[i]] == 0 {
			i++
			continue
		}
		lo, saved, prev := i, len(" refs\n")-restCost, 0
		for i < len(list) && pos[list[i]] > prev {
			prev = pos[list[i]]
			saved += 1 + len(list[i])
			i++
		}
		// The old line is replaced by zero, one, or two residual refs lines.
		if lo > 0 && b.Nodes[list[lo-1]] != nil {
			saved -= len(" refs\n")
		}
		if i < len(list) && b.Nodes[list[i]] != nil {
			saved -= len(" refs\n")
		}
		if saved > best {
			start, end, best = lo, i, saved
		}
	}
	return
}

func readList(b, c readIndex, parent string) []protocol.ReadChild {
	list := c.Children[parent]
	if len(list) == 0 {
		if b.Nodes[parent] != nil {
			return []protocol.ReadChild{}
		}
		return nil
	}
	lo, hi, except := readRest(b, c, parent)
	var out []protocol.ReadChild
	for i := 0; i < len(list); {
		if i == lo && hi > lo {
			out = append(out, protocol.ReadChild{Rest: true, Except: except})
			i = hi
			continue
		}
		r := list[i]
		if b.Nodes[r] == nil {
			out = append(out, protocol.ReadChild{Node: c.Nodes[r].CloneOwn(), Children: readList(b, c, r)})
		} else {
			if len(out) == 0 || out[len(out)-1].Refs == nil {
				out = append(out, protocol.ReadChild{})
			}
			last := &out[len(out)-1]
			last.Refs = append(last.Refs, r)
		}
		i++
	}
	return out
}

// ReadApply constructs a fresh tree from a named compact full. The caller
// holding observation IDs must bind delta.Base to that full before calling.
func ReadApply(base *protocol.ReadTree, delta *protocol.ReadDelta) (*protocol.ReadTree, error) {
	base, b, err := indexCompact(base)
	if err != nil {
		return nil, err
	}
	return applyReadDelta(base, b, delta)
}

func applyReadDelta(base *protocol.ReadTree, b readIndex, d *protocol.ReadDelta) (*protocol.ReadTree, error) {
	if d == nil {
		return nil, notRepresentable("missing delta")
	}
	if err := d.Validate(); err != nil {
		return nil, notRepresentable("invalid delta: %v", err)
	}
	updates := make(map[string]*protocol.ReadNode, len(d.Updates))
	for _, n := range d.Updates {
		old := b.Nodes[n.Ref]
		if old == nil || old.Role != n.Role {
			return nil, notRepresentable("missing update target or changed role")
		}
		updates[n.Ref] = n
	}
	// Follow final edges from the root. Edges in detached old subtrees do
	// not count, even if one of their descendants is reattached elsewhere.
	seen := make(map[string]bool, len(b.Nodes))
	var build func(string, *protocol.ReadNode, []protocol.ReadChild) (*protocol.ReadNode, error)
	build = func(ref string, def *protocol.ReadNode, list []protocol.ReadChild) (*protocol.ReadNode, error) {
		if seen[ref] {
			return nil, notRepresentable("duplicate edge or cycle at %q", ref)
		}
		seen[ref] = true
		if def == nil {
			def = b.Nodes[ref]
			if def == nil {
				return nil, notRepresentable("unknown ref %q", ref)
			}
			if update := updates[ref]; update != nil {
				def = update
			}
			list = d.Children[ref]
		} else if b.Nodes[ref] != nil {
			return nil, notRepresentable("duplicate definition %q", ref)
		}
		node := def.CloneOwn()
		attach := func(r string, n *protocol.ReadNode, children []protocol.ReadChild) error {
			child, err := build(r, n, children)
			if err == nil {
				node.Children = append(node.Children, child)
			}
			return err
		}
		// A missing block inherits every edge. An explicit [] inherits none.
		if list == nil {
			for _, r := range b.Children[ref] {
				if err := attach(r, nil, nil); err != nil {
					return nil, err
				}
			}
			return node, nil
		}
		var skip map[string]bool
		for _, item := range list {
			if !item.Rest {
				continue
			}
			skip = make(map[string]bool)
			for _, r := range item.Except {
				if b.Parent[r] != ref {
					return nil, notRepresentable("except is not an original child")
				}
				skip[r] = true
			}
			// Only direct mentions on this level count, including those after rest.
			for _, peer := range list {
				for _, r := range peer.Refs {
					skip[r] = true
				}
			}
		}
		for _, item := range list {
			switch {
			case item.Rest:
				for _, r := range b.Children[ref] {
					if !skip[r] {
						if err := attach(r, nil, nil); err != nil {
							return nil, err
						}
					}
				}
			case item.Node != nil:
				if err := attach(item.Node.Ref, item.Node, item.Children); err != nil {
					return nil, err
				}
			default:
				for _, r := range item.Refs {
					if err := attach(r, nil, nil); err != nil {
						return nil, err
					}
				}
			}
		}
		return node, nil
	}
	root, err := build(b.Root, nil, nil)
	if err != nil {
		return nil, err
	}
	for ref := range updates {
		if !seen[ref] {
			return nil, notRepresentable("unreachable update")
		}
	}
	for ref := range d.Children {
		if b.Nodes[ref] == nil || !seen[ref] {
			return nil, notRepresentable("invalid children target")
		}
	}
	out := *base
	out.Root = root
	if err := out.Validate(); err != nil {
		return nil, notRepresentable("invalid reconstructed tree: %v", err)
	}
	return &out, nil
}
