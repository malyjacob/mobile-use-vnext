package engine

import (
	"slices"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Before filtering by order, eligible owners must lie on a single chain.
// Reverse preorder visits the innermost owner before any of its ancestors.
func (w *intentWalk) uniqueTapAt(x, y int) *protocol.Node {
	v := w.view
	var target *protocol.Node
	parents := make(map[*protocol.Node]bool)
	for k := len(v.nodes) - 1; k >= 0; k-- {
		if !w.check(k) {
			return nil
		}
		n := v.nodes[k]
		if !validTapPublicTarget(n, protocol.ActionTap) || !n.Bounds.Contains(x, y) {
			continue
		}
		info := v.info[n]
		raw := &v.capture.Nodes[info.rawIndex]
		if !raw.Visible || !raw.Bounds.Contains(x, y) {
			continue
		}
		if target != nil {
			if !parents[n] {
				return nil
			}
			continue
		}
		target = n
		depth := 0
		for p := info.parent; p != nil; p = v.info[p].parent {
			depth++
			if !w.step(depth) {
				return nil
			}
			parents[p] = true
		}
	}
	return target
}

// Rebuild from unfiltered coverage even if the fresh baseline has a winner.
// Only individual yielding nodes disappear, never their passive descendants.
func (w *intentWalk) pointFrame(base *pointHitFrame, x, y int, op *protocol.Operation, old *tapIntent) (*pointHitFrame, *tapIntent) {
	if base.layers == nil || op.Type != "tap" || old == nil && !base.blocked {
		return nil, nil
	}
	v := w.view
	t := w.uniqueTapAt(x, y)
	if t == nil {
		return nil, nil
	}
	target := v.info[t].rawIndex
	if base.windowBlocked(v, target, x, y) {
		return nil, nil
	}
	pixel := device.Rect{Left: x, Top: y, Right: x + 1, Bottom: y + 1}
	f := w.collect(base.layers, target, pixel, true, old)
	if f == nil || old == nil && len(f.yielding) == 0 {
		return nil, nil
	}
	var before intentSet
	if old != nil {
		before = old.atPoint
	}
	set, ok := f.at(w, x, y, false, before, nil)
	if !ok {
		return nil, nil
	}
	frame := &pointHitFrame{layers: base.layers, pointForeground: pointForeground{anchor: target, branches: base.branches, filtered: true}}
	hasTarget := false
	for i, branch := range frame.branches {
		if !w.check(i) {
			return nil, nil
		}
		if branch == target {
			hasTarget = true
			break
		}
	}
	if !hasTarget {
		frame.branches = append(slices.Clip(frame.branches), target)
	}
	depth := -1
	for k, n := range v.nodes {
		if !w.check(k) {
			return nil, nil
		}
		info := v.info[n]
		if n.Context || n.Role == protocol.RoleRoot || n.Bounds == nil || !n.Bounds.Contains(x, y) ||
			info.depth < depth || f.yielding[info.rawIndex] {
			continue
		}
		behind, _ := base.layers.compareFork(target, info.rawIndex, w)
		if w.err != nil {
			return nil, nil
		}
		if behind {
			continue
		}
		if info.depth > depth {
			depth, frame.hits = info.depth, frame.hits[:0]
		}
		frame.hits = append(frame.hits, n)
	}
	if len(frame.hits) == 0 || len(frame.hits) > maxPointHitSet {
		return nil, nil
	}
	owners := innermostPointOwners(v, filterMatchingPointOwners(collectPointOwners(v, frame.hits), op))
	if len(owners) != 1 || owners[0] != t {
		return nil, nil
	}
	return frame, &tapIntent{original: f, atPoint: set}
}
