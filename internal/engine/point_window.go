package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"sort"
)

func coordinateWindowRect(w device.WindowFact) device.Rect {
	if !w.Touchable.Empty() {
		return w.Touchable
	}
	return w.Bounds
}

// coordinateWindow accepts IME/system windows and the legacy unknown inventory.
func coordinateWindow(c *device.Capture, x, y int) (known, present bool, id int, err *protocol.APIError) {
	if c == nil || c.WindowListMalformed || c.WindowListOverflow || len(c.Windows) > gestureMaxWindowFacts {
		return false, false, 0, gestureHierarchyUnavailable()
	}
	seen := map[int]bool{}
	best := 0
	count := 0
	for _, w := range c.Windows {
		if w.ID < 0 || seen[w.ID] {
			return false, false, 0, gestureHierarchyUnavailable()
		}
		seen[w.ID] = true
		if !coordinateWindowRect(w).Contains(x, y) {
			continue
		}
		if count == 0 || w.Layer > best {
			best = w.Layer
			count = 1
			id = w.ID
		} else if w.Layer == best {
			count++
		}
	}
	if !c.WindowListKnown {
		return false, false, 0, nil
	}
	if count > 1 {
		return true, false, 0, gestureAmbiguousPoint()
	}
	return true, count == 1, id, nil
}

// Caller owns display, foreground/task, and STOP checks. Only fresh evidence is
// updated; warning refs always refer to the original observation.
func revalidatePointWindow(p *pointCheck, original, fresh *device.Capture) *protocol.APIError {
	if p == nil || original == nil || fresh == nil {
		return gestureHierarchyUnavailable()
	}
	if _, err := validateTapRawTopology(fresh); err != nil {
		return err
	}
	known, present, id, err := coordinateWindow(fresh, p.x, p.y)
	if err != nil {
		if err.Code == protocol.CodeAmbiguousPoint {
			return targetChangedAtPoint()
		}
		return err
	}
	if p.windowKnown && !known {
		return gestureHierarchyUnavailable()
	}
	if p.windowKnown && (present != p.windowPresent || present && id != p.windowID) {
		return targetChangedAtPoint()
	}
	p.freshWindowKnown, p.freshWindowPresent, p.freshWindowID = known, present, id
	return nil
}

func coordinatePointWarnings(v *tapPublicView, f *pointHitFrame, op *protocol.Operation, x, y int) ([]protocol.WarningView, *protocol.APIError) {
	known, present, id, err := coordinateWindow(v.capture, x, y)
	if err != nil {
		return nil, err
	}
	layers := newTouchLayers(v.capture, v.topology, v)
	var owners []*protocol.Node
	ancestors := map[*protocol.Node]bool{}
	steps := 0
	check := func() bool { steps++; return steps%64 == 0 && v.planningCancelled() }
	for i := len(v.nodes) - 1; i >= 0; i-- {
		if check() {
			return nil, stoppedActRevalidation()
		}
		n := v.nodes[i]
		info := v.info[n]
		if info == nil || info.rawIndex < 0 || info.rawIndex >= len(v.capture.Nodes) {
			continue
		}
		raw := &v.capture.Nodes[info.rawIndex]
		if n.Bounds == nil || !n.Bounds.Contains(x, y) || n.Context || !raw.Visible || !(isTouchInteractive(n) || rawTouchBlocker(raw)) || known && (!present || !raw.HasWindowID || raw.WindowID != id) {
			continue
		}
		if ancestors[n] {
			continue
		}
		owners = append(owners, n)
		for p := info.parent; p != nil; p = v.info[p].parent {
			if check() {
				return nil, stoppedActRevalidation()
			}
			if ancestors[p] {
				break
			}
			ancestors[p] = true
		}
	}
	// Reverse scan above makes descendant reduction linear in the parent edges.
	for i, j := 0, len(owners)-1; i < j; i, j = i+1, j-1 {
		owners[i], owners[j] = owners[j], owners[i]
	}
	var kept []*protocol.Node
	indices := make([]int, len(owners))
	for i, n := range owners {
		indices[i] = v.info[n].rawIndex
	}
	front := layers.frontWhile(indices, v.planningCancelled)
	if front >= 0 {
		for _, n := range owners {
			if v.info[n].rawIndex == front {
				kept = append(kept, n)
				break
			}
		}
	}
	for _, n := range owners {
		if front >= 0 {
			break
		}
		behind := false
		for _, other := range owners {
			if check() {
				return nil, stoppedActRevalidation()
			}
			if n != other && layers.above(v.info[other].rawIndex, v.info[n].rawIndex) {
				behind = true
				break
			}
		}
		if !behind {
			kept = append(kept, n)
		}
	}
	// A comparison cycle proves no front, not an empty touch surface.
	if len(kept) > 0 {
		owners = kept
	}
	blocked := f.blocked && len(owners) > 0
	if len(owners) < 2 && !blocked {
		return nil, nil
	}
	sort.SliceStable(owners, func(i, j int) bool {
		return pointOwnerMatchesOperation(owners[i], op) && !pointOwnerMatchesOperation(owners[j], op)
	})
	w := protocol.WarningView{Code: "ambiguous_point"}
	for _, n := range owners {
		if n.Ref != "" {
			w.Refs = append(w.Refs, n.Ref)
			if len(w.Refs) == 3 {
				break
			}
		}
	}
	if v.planningCancelled() {
		return nil, stoppedActRevalidation()
	}
	return []protocol.WarningView{w}, nil
}

func rawCoordinateWarning(obs *observationState, code string, indices []int) protocol.WarningView {
	w := protocol.WarningView{Code: code}
	steps := 0
	cancelled := false
	check := func() bool {
		steps++
		if !cancelled && (steps == 1 || steps%64 == 0) && obs.planningStopped != nil {
			cancelled = obs.planningStopped()
		}
		return cancelled
	}
	// Callers re-check their STOP gate before accepting the plan. Never retain
	// a partially collected warning if this bounded scan is cancelled.
	refs := map[int]string{}
	for ref, index := range obs.Projection.Source {
		if check() {
			return protocol.WarningView{}
		}
		if prior := refs[index]; prior == "" || ref < prior {
			refs[index] = ref
		}
	}
	// Published preorder chooses the canonical ref when a source has aliases.
	if obs.Projection.Tree != nil {
		chosen := map[int]bool{}
		visited := map[*protocol.Node]bool{}
		var walk func(*protocol.Node)
		walk = func(n *protocol.Node) {
			if check() || n == nil || visited[n] {
				return
			}
			visited[n] = true
			if index, ok := obs.Projection.Source[n.Ref]; ok && !chosen[index] {
				chosen[index] = true
				refs[index] = n.Ref
			}
			for _, child := range n.Children {
				walk(child)
				if cancelled {
					return
				}
			}
		}
		walk(obs.Projection.Tree.Root)
		if cancelled {
			return protocol.WarningView{}
		}
	}
	seen := map[string]bool{}
	for _, index := range indices {
		if check() {
			return protocol.WarningView{}
		}
		if ref := refs[index]; ref != "" && !seen[ref] {
			seen[ref] = true
			w.Refs = append(w.Refs, ref)
			if len(w.Refs) == 3 {
				break
			}
		}
	}
	return w
}

// Compare both fixed axes at each relaxation level; never shorten travel.
func chooseRelaxedGestureAxis(obs *observationState, p *gesturePlan, area device.Rect, stopped func() bool) (gestureAxisLayout, string) {
	c := obs.Projection.Capture
	hard := &gestureObstacles{windowObstacles(c.Windows, p.window), stopped}
	layers := newTouchLayers(c, nil, nil)
	lineage := gestureOwnerLineage(c, p.ownerIndex, p.window.ID)
	anyFit := false
	for level := 1; level <= 3; level++ {
		best := gestureAxisLayout{}
		bestCount, bestDrawing := int(^uint(0)>>1), int(^uint(0)>>1)
		var bestHits []int
		for _, axis := range []string{gestureAxisHorizontal, gestureAxisVertical} {
			layout := layoutGestureAxis(axis, gesturePoint{p.x, p.y}, p.near, p.far, p.direction, area, hard)
			anyFit = anyFit || layout.fits
			if !layout.fits || layout.blocked {
				continue
			}
			box := device.Rect{Left: min(layout.start1.X, layout.end1.X, layout.start2.X, layout.end2.X, p.x), Top: min(layout.start1.Y, layout.end1.Y, layout.start2.Y, layout.end2.Y, p.y), Right: max(layout.start1.X, layout.end1.X, layout.start2.X, layout.end2.X, p.x) + 1, Bottom: max(layout.start1.Y, layout.end1.Y, layout.start2.Y, layout.end2.Y, p.y) + 1}
			var hits []int
			drawing := 0
			for i := range c.Nodes {
				if i%64 == 0 && stopped() {
					return gestureAxisLayout{}, "trajectory_blocked"
				}
				n := &c.Nodes[i]
				if !n.Visible || !n.HasWindowID || n.WindowID != p.window.ID || lineage[i] || !rawTouchBlocker(n) {
					continue
				}
				r, _ := gestureNodeRect(n, c.Display.Bounds(), p.window.Touchable)
				if !segmentIntersectsRect(layout.start1, layout.end1, r) && !segmentIntersectsRect(layout.start2, layout.end2, r) {
					continue
				}
				if p.ownerIndex >= 0 && layers.above(p.ownerIndex, i) || level >= 2 && r.Intersect(box) == box {
					continue
				}
				hits = append(hits, i)
				if above, source := layers.compare(i, p.ownerIndex); p.ownerIndex >= 0 && above && source == orderDrawing {
					drawing++
				}
			}
			if len(hits) == 0 {
				return layout, ""
			}
			if level == 3 && (drawing < bestDrawing || drawing == bestDrawing && len(hits) < bestCount) {
				best, bestDrawing, bestCount, bestHits = layout, drawing, len(hits), hits
			}
		}
		if level == 3 && best.fits {
			sort.SliceStable(bestHits, func(i, j int) bool {
				a, sa := layers.compare(bestHits[i], p.ownerIndex)
				b, sb := layers.compare(bestHits[j], p.ownerIndex)
				return a && sa == orderDrawing && !(b && sb == orderDrawing)
			})
			p.warnings = append(p.warnings, rawCoordinateWarning(obs, "overlapped_trajectory", bestHits))
			return best, ""
		}
	}
	if !anyFit {
		return gestureAxisLayout{}, "insufficient_travel"
	}
	return gestureAxisLayout{}, "trajectory_blocked"
}
