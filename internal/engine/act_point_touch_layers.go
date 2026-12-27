package engine

import (
	"context"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Raw indices are local to one capture. Retain the other independent anchors
// too: an indistinguishable sibling must not be hidden by a change of order.
type pointForeground struct {
	anchor   int
	branches []int
	filtered bool
}

type pointHitFrame struct {
	view *tapPublicView
	pointForeground
	hits    []*protocol.Node
	blocked bool
	layers  *touchLayers
}

func (f *pointHitFrame) behind(index int) bool {
	return f.anchor >= 0 && f.layers.above(f.anchor, index)
}

// Reuse the window masks alone. Coordinate actions do not inherit the
// external node exclusion policy of a directly named ref.
func (f *pointHitFrame) windowBlocked(v *tapPublicView, target, x, y int) bool {
	facts := refEvidence{view: v, order: f.layers, target: target,
		base: device.Rect{Left: x, Top: y, Right: x + 1, Bottom: y + 1}}
	facts.windows()
	return facts.denied
}

// The original cap applies before any branch can be removed. A failure to
// establish source correspondence leaves the original set intact.
func resolvePointFrame(v *tapPublicView, topo *tapRawTopology, x, y int,
	op *protocol.Operation) (*pointHitFrame, *protocol.APIError) {
	f := &pointHitFrame{view: v, pointForeground: pointForeground{anchor: -1}}
	var covered []*protocol.Node
	depth := -1
	add := func(n *protocol.Node) {
		d := v.info[n].depth
		if d > depth {
			depth, f.hits = d, f.hits[:0]
		}
		if d == depth {
			f.hits = append(f.hits, n)
		}
	}
	for i, n := range v.nodes {
		if i%64 == 0 && v.planningCancelled() {
			return nil, stoppedActRevalidation()
		}
		if n.Role == protocol.RoleRoot || n.Context || n.Bounds == nil || !n.Bounds.Contains(x, y) {
			continue
		}
		covered = append(covered, n)
		add(n)
	}
	if len(f.hits) == 0 || len(f.hits) > maxPointHitSet || op == nil {
		return f, nil
	}
	if !v.sourceValidated {
		if checkTapSourceMapping(v, topo, -1) != tapSourceValid {
			return f, nil
		}
		v.topology, v.sourceValidated = topo, true
	}
	f.layers = newTouchLayers(v.capture, topo, v)
	if err := f.resolveForeground(v, covered, x, y, op); err != nil {
		return nil, err
	}
	if f.blocked || f.anchor < 0 {
		return f, nil
	}
	depth, f.hits = -1, f.hits[:0]
	for i, n := range covered {
		if i%64 == 0 && v.planningCancelled() {
			return nil, stoppedActRevalidation()
		}
		if f.behind(v.info[n].rawIndex) {
			f.filtered = true
			continue
		}
		add(n)
	}
	return f, nil
}

// In reverse public preorder a marked ancestor already has an interactive
// descendant covering the point. This reduction precedes the depth test.
func (f *pointHitFrame) resolveForeground(v *tapPublicView, covered []*protocol.Node, x, y int,
	op *protocol.Operation) *protocol.APIError {
	swipe := op.Type == "swipe"
	ancestors := make(map[*protocol.Node]bool)
	selected := make(map[int]bool)
	var eligible, interceptors []*protocol.Node
	for i := len(covered) - 1; i >= 0; i-- {
		if i%64 == 0 && v.planningCancelled() {
			return stoppedActRevalidation()
		}
		n := covered[i]
		info := v.info[n]
		raw := &v.capture.Nodes[info.rawIndex]
		active := rawTouchBlocker(raw) || isTouchInteractive(n) || isScrollContainer(n)
		if swipe {
			active = raw.EffectiveTap() || raw.LongClickable || raw.Scrollable || raw.Editable
		}
		if !active || !raw.Visible || !raw.Bounds.Contains(x, y) {
			continue
		}
		if !swipe {
			interceptors = append(interceptors, n)
			if pointOwnerMatchesOperation(n, op) {
				eligible = append(eligible, n)
			}
		}
		if ancestors[n] {
			continue
		}
		// On a single chain keep the nearest qualifying owner. A branch
		// without one still competes as a physical interceptor.
		owner := n
		for parent := info.parent; parent != nil; parent = v.info[parent].parent {
			ancestors[parent] = true
			if !swipe && !pointOwnerMatchesOperation(owner, op) && pointOwnerMatchesOperation(parent, op) &&
				parent.Bounds.Contains(x, y) {
				owner = parent
			}
		}
		idx := v.info[owner].rawIndex
		if !selected[idx] {
			f.branches = append(f.branches, idx)
			selected[idx] = true
		}
	}
	f.anchor = f.layers.front(f.branches)
	if v.planningCancelled() {
		return stoppedActRevalidation()
	}
	if swipe {
		return nil
	}
	if len(eligible) == 0 {
		f.anchor = -1
		return nil
	}
	target := f.anchor
	if target < 0 {
		// No partial elimination. Only veto a result when there is layer
		// evidence against the owner the ordinary full-set rule would use.
		targets := innermostPointOwners(v, filterMatchingPointOwners(collectPointOwners(v, f.hits), op))
		if len(targets) == 0 && len(eligible) == 1 {
			targets = eligible
		}
		if len(targets) != 1 {
			return nil
		}
		target = v.info[targets[0]].rawIndex
	} else if !pointOwnerMatchesOperation(v.byRaw[target], op) {
		f.blocked = true
		return nil
	}
	f.blocked = f.windowBlocked(v, target, x, y)
	for i, n := range interceptors {
		if i%64 == 0 && v.planningCancelled() {
			return stoppedActRevalidation()
		}
		if f.layers.above(v.info[n].rawIndex, target) {
			f.blocked = true
			break
		}
	}
	return nil
}

// Require a unique two-way identity match before either the set proof or
// its owner fallback can use a filtered frame.
func (proof *pointProof) proveForeground(old, fresh pointForeground, x, y int, swipe bool) *protocol.APIError {
	if !old.filtered && !fresh.filtered {
		return nil
	}
	if old.anchor < 0 || fresh.anchor < 0 || old.anchor >= len(proof.original.Nodes) || fresh.anchor >= len(proof.fresh.Nodes) {
		return targetChangedAtPoint()
	}
	a, b := &proof.original.Nodes[old.anchor], &proof.fresh.Nodes[fresh.anchor]
	if !a.HasWindowID || !b.HasWindowID || a.WindowID != b.WindowID {
		return targetChangedAtPoint()
	}
	check := func(i, j int, want bool) *protocol.APIError {
		var ok bool
		if swipe {
			ok = swipePointNodeCompatible(&proof.original.Nodes[i], &proof.fresh.Nodes[j], x, y, proof.screen)
		} else {
			var complete bool
			ok, complete = proof.pointTargetNodeCompatible(i, j, x, y)
			if !complete {
				return pointProofTerminalError(proof.budget)
			}
		}
		if ok != want {
			return targetChangedAtPoint()
		}
		return nil
	}
	for k, j := range fresh.branches {
		if k%64 == 0 {
			if err := proof.gate(); err != nil {
				return err
			}
		}
		if err := check(old.anchor, j, j == fresh.anchor); err != nil {
			return err
		}
	}
	for k, i := range old.branches {
		if k%64 == 0 {
			if err := proof.gate(); err != nil {
				return err
			}
		}
		if i != old.anchor {
			if err := check(i, fresh.anchor, false); err != nil {
				return err
			}
		}
	}
	return proof.gate()
}

// A coordinate focus still has to cover the exact pixel. Independently
// require the text-specific unique binding to name that very same raw node.
func samePointEditor(ctx context.Context, revoked func() bool, before, after *device.Capture,
	editor, focused *device.RawNode, x, y int) bool {
	if editor == nil || focused == nil || !editor.HasWindowID || !focused.HasWindowID ||
		editor.WindowID != focused.WindowID {
		return false
	}
	binding, ok := bindFocusedText(before, after, editor, before.Foreground, x, y)
	if !ok || binding.raw != focused {
		return false
	}
	match, state := matchActTargetWithOptions(ctx, revoked, before, after, editor,
		actMatchOptionsForOperation("text").withoutTranslation())
	return state == actProbeUnique && match.raw == focused
}
