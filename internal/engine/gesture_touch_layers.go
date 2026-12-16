package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// gestureCenter retains only frame-local indices. The window itself has no
// drawing order within its tree and cannot exempt any obstacle.
type gestureCenter struct {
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
		for p := c.Nodes[owner].Parent; p >= 0; p = c.Nodes[p].Parent {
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

// Only the deepest set is capped. An arbitrarily wide shallower level
// cannot hide a deeper hit or evade the second limit after filtering.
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
		if depth == best && len(deepest) <= gestureMaxDeepestHits {
			deepest = append(deepest, hit)
		}
	}
	if len(deepest) > gestureMaxDeepestHits {
		return nil, gestureAmbiguousPoint()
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
		if rect.Contains(x, y) {
			if !center.filtered || !layers.above(owner, i) {
				return gestureCenter{}, nil, device.Rect{}, gestureAmbiguousPoint()
			}
		} else if !center.anchored || !layers.above(owner, i) {
			obstacles = append(obstacles, rect)
		}
	}
	if stopped() {
		return gestureCenter{}, nil, device.Rect{}, stoppedActRevalidation()
	}
	usable := screen.Intersect(window.Touchable)
	if owner >= 0 {
		usable = usable.Intersect(rects[owner])
	}
	if usable.Empty() {
		return gestureCenter{}, nil, device.Rect{}, gestureNoSafeTrajectory("insufficient_travel")
	}
	return center, obstacles, usable, nil
}

func gestureCenterOwner(c *device.Capture, windowID int, layers *touchLayers, hits []int, rects []device.Rect,
	x, y int, stopped func() bool) (gestureCenter, *protocol.APIError) {
	deepest, err := gestureDeepest(c, hits, stopped)
	if err != nil {
		return gestureCenter{}, err
	}
	owners, err := gestureOwners(c, hits, windowID, stopped)
	if err != nil {
		return gestureCenter{}, err
	}
	front := layers.frontWhile(owners, stopped)
	if stopped() {
		return gestureCenter{}, stoppedActRevalidation()
	}
	filtered := false
	anchored := front >= 0 && c.Nodes[front].Visible && rects[front].Contains(x, y)
	if anchored {
		kept := hits[:0]
		for i, hit := range hits {
			if i%64 == 0 && stopped() {
				return gestureCenter{}, stoppedActRevalidation()
			}
			if layers.above(front, hit) {
				filtered = true
				continue
			}
			kept = append(kept, hit)
		}
		if filtered {
			deepest, err = gestureDeepest(c, kept, stopped)
			if err != nil {
				return gestureCenter{}, err
			}
		}
	}
	inner, err := gestureOwners(c, deepest, windowID, stopped)
	if err != nil {
		return gestureCenter{}, err
	}
	if len(inner) > 1 || filtered && (len(inner) != 1 || inner[0] != front) {
		return gestureCenter{}, gestureAmbiguousPoint()
	}
	center := gestureCenter{ownerIndex: -1, windowOwned: len(inner) == 0, hits: deepest, filtered: filtered}
	if !center.windowOwned {
		center.ownerIndex = inner[0]
		center.anchored = anchored && center.ownerIndex == front
	}
	return center, nil
}

// A filtered center must retain its effective deepest hits across frames.
// The owner has already passed the dedicated, translation-free matcher.
// Compare the other hits using the same pre-clip geometry as the gesture.
func gestureHitsCompatible(plan *gesturePlan, fresh gestureCenter, old, current *device.Capture, stopped func() bool) bool {
	if !plan.filtered && !fresh.filtered {
		return true
	}
	if !plan.anchored || !fresh.anchored || len(plan.hits) != len(fresh.hits) {
		return false
	}
	screen := plan.screen.Bounds()
	edges := make([][]bool, len(plan.hits))
	for row, a := range plan.hits {
		if stopped() {
			return false
		}
		edges[row] = make([]bool, len(fresh.hits))
		left := &old.Nodes[a]
		ra, _ := gestureNodeRect(left, screen, plan.window.Bounds)
		for col, b := range fresh.hits {
			if a == plan.ownerIndex || b == fresh.ownerIndex {
				edges[row][col] = a == plan.ownerIndex && b == fresh.ownerIndex
				continue
			}
			right := &current.Nodes[b]
			rb, _ := gestureNodeRect(right, screen, plan.window.Bounds)
			same, _ := sameStructure(left, right)
			edges[row][col] = same && left.DisplayID == right.DisplayID && geometryCompatible(ra, rb, screen, actTier2MinOverlap)
		}
	}
	return maxBipartiteMatching(edges) == len(plan.hits)
}
