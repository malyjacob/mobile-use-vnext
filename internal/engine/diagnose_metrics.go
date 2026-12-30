package engine

import (
	"context"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"math"
)

// Published roots are immutable. Updating a stream only copies the AVL path.
type frequency struct {
	key, n      uint64
	left, right *frequency
	height      int
}

func heightOf(n *frequency) int {
	if n == nil {
		return 0
	}
	return n.height
}
func branch(n *frequency, l, r *frequency) *frequency {
	return &frequency{n.key, n.n, l, r, 1 + max(heightOf(l), heightOf(r))}
}
func rotateLeft(n *frequency) *frequency {
	r := n.right
	return branch(r, branch(n, n.left, r.left), r.right)
}
func rotateRight(n *frequency) *frequency {
	l := n.left
	return branch(l, l.left, branch(n, l.right, n.right))
}
func insertFrequency(n *frequency, x uint64, full bool) (*frequency, bool) {
	if n == nil {
		if full {
			return nil, false
		}
		return &frequency{key: x, n: 1, height: 1}, true
	}
	if n.key == x {
		p := *n
		if p.n < math.MaxUint64 {
			p.n++
		}
		return &p, false
	}
	l, r := n.left, n.right
	var added bool
	if x < n.key {
		l, added = insertFrequency(l, x, full)
	} else {
		r, added = insertFrequency(r, x, full)
	}
	if l == n.left && r == n.right {
		return n, false
	}
	if heightOf(l) > heightOf(r)+1 {
		if heightOf(l.right) > heightOf(l.left) {
			l = rotateLeft(l)
		}
		return rotateRight(branch(n, l, r)), added
	}
	if heightOf(r) > heightOf(l)+1 {
		if heightOf(r.left) > heightOf(r.right) {
			r = rotateRight(r)
		}
		return rotateLeft(branch(n, l, r)), added
	}
	return branch(n, l, r), added
}
func saturated(dst *uint64, v uint64, limited *bool) {
	if math.MaxUint64-*dst < v {
		*limited = true
		*dst = math.MaxUint64
		return
	}
	*dst += v
}

type diagStream struct {
	root                                                     *frequency
	keys                                                     int
	count, sum, maximum, minimum, calls, overflow, low, high uint64
	sumLimited, countLimited, callsLimited                   bool
}

func (f *diagStream) add(x, calls uint64, limit int) {
	if f.count == 0 || x < f.minimum {
		f.minimum = x
	}
	f.maximum = max(f.maximum, x)
	saturated(&f.count, 1, &f.countLimited)
	saturated(&f.sum, x, &f.sumLimited)
	saturated(&f.calls, calls, &f.callsLimited)
	root, added := insertFrequency(f.root, x, f.keys >= limit)
	if root == f.root {
		if f.overflow == 0 || x < f.low {
			f.low = x
		}
		f.high = max(f.high, x)
		saturated(&f.overflow, 1, &f.countLimited)
	} else {
		f.root = root
		if added {
			f.keys++
		}
	}
}

// Merge the excess mass at one endpoint into the ordered traversal.
func (f diagStream) rank(p, endpoint uint64) uint64 {
	rank := f.count/100*p + (f.count%100*p+99)/100
	extra := f.overflow
	var visit func(*frequency) (uint64, bool)
	visit = func(n *frequency) (uint64, bool) {
		if n == nil {
			return 0, false
		}
		if x, ok := visit(n.left); ok {
			return x, true
		}
		if extra != 0 && endpoint < n.key {
			if rank <= extra {
				return endpoint, true
			}
			rank -= extra
			extra = 0
		}
		if rank <= n.n {
			return n.key, true
		}
		rank -= n.n
		return visit(n.right)
	}
	if x, ok := visit(f.root); ok {
		return x
	}
	return endpoint
}
func (f diagStream) metric() protocol.DiagnosisMetric {
	if f.count == 0 {
		return protocol.DiagnosisMetric{}
	}
	m := protocol.DiagnosisMetric{Count: f.count, Calls: f.calls, Max: new(f.maximum), OverflowCount: f.overflow, MetricLimited: f.overflow != 0 || f.sumLimited || f.countLimited || f.callsLimited}
	if f.countLimited {
		return m
	}
	if !f.sumLimited {
		m.Avg = new(f.sum / f.count)
	}
	quantile := func(p uint64) (*uint64, *uint64, *uint64) {
		a := f.rank(p, f.low)
		if f.low == f.high {
			return &a, nil, nil
		}
		b := f.rank(p, f.high)
		if a == b {
			return &a, nil, nil
		}
		return nil, &a, &b
	}
	m.P50, m.P50LowerMS, m.P50UpperMS = quantile(50)
	m.P95, m.P95LowerMS, m.P95UpperMS = quantile(95)
	return m
}
func diagnosisNodes(ctx context.Context, prev, cur *protocol.ReadTree) (*uint64, *protocol.DiagnosisComparison, *protocol.DiagnosisIdentity) {
	read := func(tree *protocol.ReadTree) (uint64, map[string]bool) {
		if tree == nil || tree.Root == nil {
			return 0, nil
		}
		refs := map[string]bool{}
		var count uint64
		stack := []*protocol.ReadNode{tree.Root}
		for len(stack) > 0 {
			if ctx != nil && ctx.Err() != nil {
				return 0, nil
			}
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if n == nil {
				continue
			}
			count++
			if n.Ref != "" {
				refs[n.Ref] = true
			}
			stack = append(stack, n.Children...)
		}
		return count, refs
	}
	n, b := read(cur)
	if b == nil {
		return nil, nil, nil
	}
	old, a := read(prev)
	if a == nil {
		return &n, nil, nil
	}
	var common uint64
	for ref := range a {
		if ctx != nil && ctx.Err() != nil {
			return &n, nil, nil
		}
		if b[ref] {
			common++
		}
	}
	return &n, &protocol.DiagnosisComparison{PreviousNodes: old, NodeDelta: int64(n) - int64(old)}, &protocol.DiagnosisIdentity{Retained: common, Created: uint64(len(b)) - common, Retired: uint64(len(a)) - common}
}
