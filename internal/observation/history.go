package observation

import (
	"context"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type historyKey struct {
	parent string
	leaf   matchKey
}

type historyStats struct {
	visits, recovered, conflicts int
	exhausted                    bool
}

type historyVote struct {
	cur      int
	parent   matchKey
	ref      string
	seen     int
	conflict bool
}

func compatibleForeground(a, b device.Foreground) bool {
	if a.State != device.ForegroundPresent || b.State != device.ForegroundPresent || a.Package == "" || a.Package != b.Package {
		return false
	}
	if a.TaskID == nil || b.TaskID == nil {
		return a.TaskID == b.TaskID
	}
	return *a.TaskID == *b.TaskID
}

func eligibleHistoryLeaf(k, parent matchKey, root bool, fg device.Foreground) bool {
	if k.editable || k.protected || k.label == "" || k.pkg != fg.Package {
		return false
	}
	if !root && parent.pkg != fg.Package {
		return false
	}
	if root || fg.TaskID == nil {
		return k.role == protocol.RoleText && k.actions == 0
	}
	return k.actions == 0 || (k.hasRes && parent.label != "")
}

// recoverHistory only fills gaps. Never let an older frame resolve an
// ambiguity in the immediate predecessor, or a partial scan manufacture
// uniqueness. Votes are collected against frozen parent refs.
func recoverHistory(ctx context.Context, idx *publicMatchIndex, cap *device.Capture, refs []string, history []*Snapshot, limit int) (stats historyStats) {
	fg := cap.Foreground
	if fg.State != device.ForegroundPresent || fg.Package == "" {
		return
	}
	spend := func() bool {
		if limit == 0 {
			stats.exhausted = true
			return false
		}
		stats.visits++
		limit--
		return (limit%256 != 0 || ctx.Err() == nil)
	}
	votes := make(map[historyKey]*historyVote)
	var targets []*historyVote
	for _, cur := range idx.order {
		if !spend() {
			return
		}
		if cur == idx.root {
			continue
		}
		p := idx.parentOf(cur)
		if p < 0 || refs[p] == "" {
			continue
		}
		k, pk := idx.curMatchKey(cur), idx.curMatchKey(p)
		if !eligibleHistoryLeaf(k, pk, p == idx.root, fg) {
			continue
		}
		key := historyKey{refs[p], k}
		if v := votes[key]; v != nil {
			v.conflict = true
			continue
		}
		v := &historyVote{cur: cur, parent: pk}
		votes[key] = v
		if refs[cur] == "" && !idx.hasPublicChildren(cur) && !idx.curContext[idx.curPos[cur]] {
			targets = append(targets, v)
		}
	}
	if len(targets) == 0 {
		return
	}
	blocked := make(map[string]bool, len(idx.prevRef))
	for ref := range idx.prevDecorations {
		blocked[ref] = true
	}
	for i, ref := range idx.prevRef {
		if i%256 == 0 && ctx.Err() != nil {
			return
		}
		blocked[ref] = true
	}
	for i, s := range history {
		if ctx.Err() != nil || s == nil || s.Capture == nil || s.Tree == nil || s.Tree.Root == nil {
			return
		}
		if !compatibleForeground(fg, s.Capture.Foreground) {
			continue
		}
		var visit func(*protocol.Node, string, matchKey) bool
		visit = func(n *protocol.Node, parent string, pk matchKey) bool {
			if !spend() {
				return false
			}
			if s.DecorationSource[n.Ref] != nil {
				return true
			}
			var k matchKey
			if n != s.Tree.Root {
				raw, ok := s.Source[n.Ref]
				if n.Context {
					raw, ok = s.ContextSource[n.Ref]
				}
				if !ok || raw < 0 || raw >= len(s.Capture.Nodes) {
					return false
				}
				source := &s.Capture.Nodes[raw]
				if n.Context {
					k = contextSignature(source)
				} else {
					k = signature(source, n.Role)
				}
				if v := votes[historyKey{parent, k}]; v != nil {
					if v.seen == i+1 || (v.ref != "" && v.ref != n.Ref) || blocked[n.Ref] || n.Context || len(n.Children) != 0 ||
						!eligibleHistoryLeaf(k, pk, parent == s.Tree.Root.Ref, fg) || pk.role != v.parent.role || (k.actions != 0 && pk != v.parent) {
						v.conflict = true
					}
					v.ref = n.Ref
					v.seen = i + 1
				}
			}
			for _, child := range n.Children {
				if !visit(child, n.Ref, k) {
					return false
				}
			}
			return true
		}
		if !visit(s.Tree.Root, "", matchKey{}) {
			return
		}
	}
	counts := make(map[string]int)
	for _, v := range targets {
		if !spend() {
			return
		}
		if !v.conflict && v.ref != "" {
			counts[v.ref]++
		}
	}
	for _, v := range targets {
		if v.conflict || counts[v.ref] > 1 {
			stats.conflicts++
		} else if v.ref != "" {
			refs[v.cur] = v.ref
			stats.recovered++
		}
	}
	return
}
