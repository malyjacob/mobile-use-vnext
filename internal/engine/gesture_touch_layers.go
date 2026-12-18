package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// gestureCenter retains only frame-local indices. The window itself has no
// drawing order within its tree and cannot exempt any obstacle.
type gestureCenter struct {
	ambiguous   bool
	competitors []int
	ownerIndex  int
	windowOwned bool
	hits        []int
	anchored    bool // the center owner is also the unique all-depth front
	filtered    bool
}

// gestureOwners reduces nested owners before any comparison between branches.
// Mark ancestor paths once instead of comparing every pair of covering nodes.
func gestureOwners(c *device.Capture, hits []int, windowID int, stopped func() bool) ([]int, *protocol.APIError) {
	inner := make(map[int]bool)
	var owners []int
	for i, hit := range hits {
		if i%64 == 0 && stopped() {
			return nil, stoppedActRevalidation()
		}
		owner := nearestGestureOwner(c, hit, windowID)
		if owner < 0 {
			continue
		}
		if _, seen := inner[owner]; seen {
			continue
		}
		inner[owner] = true
		owners = append(owners, owner)
		for p, steps := c.Nodes[owner].Parent, 0; p >= 0; p, steps = c.Nodes[p].Parent, steps+1 {
			if steps%64 == 0 && stopped() {
				return nil, stoppedActRevalidation()
			}
			n := &c.Nodes[p]
			if !n.HasWindowID || n.WindowID != windowID {
				break
			}
			wasOwner, seen := inner[p]
			if seen && !wasOwner {
				break
			}
			inner[p] = false
		}
	}
	kept := owners[:0]
	for i, owner := range owners {
		if i%64 == 0 && stopped() {
			return nil, stoppedActRevalidation()
		}
		if inner[owner] {
			kept = append(kept, owner)
		}
	}
	return kept, nil
}

// Collect deepest hits without imposing the obsolete unique-center cap.
func gestureDeepest(c *device.Capture, hits []int, stopped func() bool) ([]int, *protocol.APIError) {
	best := -1
	var deepest []int
	for i, hit := range hits {
		if i%64 == 0 && stopped() {
			return nil, stoppedActRevalidation()
		}
		depth := c.Nodes[hit].Depth
		if depth > best {
			best = depth
			deepest = deepest[:0]
		}
		if depth == best {
			deepest = append(deepest, hit)
		}
	}
	return deepest, nil
}

// resolveGestureCenter keeps the selected window's own clipping and evidence
// requirements. The front is nominated from all depths, never from weak
// blockers or from a passive leaf without an interactive owner.
func resolveGestureCenter(c *device.Capture, window device.WindowFact, x, y int, stopped func() bool) (
	gestureCenter, []device.Rect, device.Rect, *protocol.APIError,
) {
	if stopped() {
		return gestureCenter{}, nil, device.Rect{}, stoppedActRevalidation()
	}
	if err := checkGestureWindowEvidence(c, stopped); err != nil {
		return gestureCenter{}, nil, device.Rect{}, err
	}
	if stopped() {
		return gestureCenter{}, nil, device.Rect{}, stoppedActRevalidation()
	}
	layers := newTouchLayers(c, nil, nil)
	if layers == nil {
		return gestureCenter{}, nil, device.Rect{}, gestureHierarchyUnavailable()
	}
	screen := c.Display.Bounds()
	rects := make([]device.Rect, len(c.Nodes))
	var hits []int
	for i := range c.Nodes {
		if i%64 == 0 && stopped() {
			return gestureCenter{}, nil, device.Rect{}, stoppedActRevalidation()
		}
		n := &c.Nodes[i]
		if !n.HasWindowID || n.WindowID != window.ID {
			continue
		}
		rects[i], _ = gestureNodeRect(n, screen, window.Bounds)
		if n.Visible && rects[i].Contains(x, y) {
			hits = append(hits, i)
		}
	}

	center, err := gestureCenterOwner(c, window.ID, layers, hits, rects, x, y, stopped)
	if err != nil {
		return gestureCenter{}, nil, device.Rect{}, err
	}
	owner := center.ownerIndex
	lineage := gestureOwnerLineage(c, owner, window.ID)
	obstacles := windowObstacles(c.Windows, window)
	for i, rect := range rects {
		if i%64 == 0 && stopped() {
			return gestureCenter{}, nil, device.Rect{}, stoppedActRevalidation()
		}
		n := &c.Nodes[i]
		if rect.Empty() || !n.Visible || lineage[i] || !rawTouchBlocker(n) {
			continue
		}
		if !center.anchored || !layers.above(owner, i) {
			obstacles = append(obstacles, rect)
		}

	}
	if stopped() {
		return gestureCenter{}, nil, device.Rect{}, stoppedActRevalidation()
	}
	usable := screen.Intersect(window.Touchable)
	if usable.Empty() {
		return gestureCenter{}, nil, device.Rect{}, gestureNoSafeTrajectory("insufficient_travel")
	}
	return center, obstacles, usable, nil
}

func gestureCenterOwner(c *device.Capture, windowID int, layers *touchLayers, hits []int, rects []device.Rect,
	x, y int, stopped func() bool) (gestureCenter, *protocol.APIError) {
	owners, err := gestureOwners(c, hits, windowID, stopped)
	if err != nil {
		return gestureCenter{}, err
	}
	var kept []int
	front := layers.frontWhile(owners, stopped)
	if front >= 0 {
		kept = append(kept, front)
	}
	steps := 0
	for _, owner := range owners {
		if front >= 0 {
			break
		}
		behind := false
		for _, other := range owners {
			steps++
			if steps%64 == 0 && stopped() {
				return gestureCenter{}, stoppedActRevalidation()
			}
			if owner != other && layers.above(other, owner) {
				behind = true
				break
			}
		}
		if !behind {
			kept = append(kept, owner)
		}
	}
	// Preserve unresolved competitors when mixed evidence forms a cycle.
	if len(kept) == 0 {
		kept = owners
	}
	center := gestureCenter{ownerIndex: -1, windowOwned: true, hits: hits, competitors: kept, ambiguous: len(kept) > 1}
	if len(kept) == 1 {
		center.ownerIndex = kept[0]
		center.windowOwned = false
		center.anchored = true
		center.filtered = len(owners) > 1
	}
	return center, nil
}
