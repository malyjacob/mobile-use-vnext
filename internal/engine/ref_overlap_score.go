package engine

import (
	"sort"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type overlapScore [3]int

func (a overlapScore) less(b overlapScore) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
func (f *refEvidence) score(action protocol.Action, hit func(device.Rect) bool) overlapScore {
	var s overlapScore
	for i, m := range f.partial {
		if i%64 == 0 && f.view.planningCancelled() {
			return overlapScore{1 << 30, 1 << 30, 1 << 30}
		}
		if hit(m.rect) {
			if m.source == orderDrawing {
				s[0]++
			}
			if overlapSameAction(f, m, action) {
				s[1]++
			}
			s[2]++
		}
	}
	return s
}

type overlapPoint struct {
	tapStaticPoint
	score overlapScore
	area  int64
	dist  int64
	large bool
}

func rankedOverlapPoints(s *tapScope, action protocol.Action) []tapStaticPoint {
	base := s.base
	xs, ys := []int{base.Left, base.Right}, []int{base.Top, base.Bottom}
	xset, yset := map[int]bool{base.Left: true, base.Right: true}, map[int]bool{base.Top: true, base.Bottom: true}
	overflow := false
	for i, m := range append(append([]tapBlockedRect(nil), s.blocked...), s.facts.partial...) {
		if i%64 == 0 && s.cancelled() {
			return nil
		}
		r := m.rect.Intersect(base)
		if r.Empty() {
			continue
		}
		for _, x := range []int{r.Left, r.Right} {
			if !xset[x] {
				xset[x] = true
				xs = append(xs, x)
			}
		}
		for _, y := range []int{r.Top, r.Bottom} {
			if !yset[y] {
				yset[y] = true
				ys = append(ys, y)
			}
		}
		if len(xs) > tapResidualMaxCoords || len(ys) > tapResidualMaxCoords {
			overflow = true
			break
		}
	}
	cx, cy, _ := tapSafeCenter(base)
	var ranked []overlapPoint
	add := func(r device.Rect, score overlapScore) {
		x, y, _ := tapSafeCenter(r)
		ranked = append(ranked, overlapPoint{tapStaticPoint: tapStaticPoint{x: x, y: y}, score: score, area: rectArea64(r), dist: pointDistSq64(x, y, cx, cy), large: min(r.Width(), r.Height()) >= 16})
	}
	if overflow {
		candidates := tapStaticGridPoints(base)
		candidates = append(candidates, tapStaticPoint{x: cx, y: cy})
		for _, c := range s.carriers {
			if c.node.Bounds != nil {
				x, y, _ := tapSafeCenter(rectFromBounds(c.node.Bounds).Intersect(base))
				candidates = append(candidates, tapStaticPoint{x: x, y: y})
			}
		}
		for i := 1; i <= 5; i++ {
			candidates = append(candidates, tapStaticPoint{x: base.Left + base.Width()*i/6, y: cy}, tapStaticPoint{x: cx, y: base.Top + base.Height()*i/6})
		}
		for i, p := range candidates {
			if i%64 == 0 && s.cancelled() {
				return nil
			}
			if s.available(p.x, p.y) {
				add(device.Rect{Left: p.x, Top: p.y, Right: p.x + 1, Bottom: p.y + 1}, s.facts.score(action, func(r device.Rect) bool { return r.Contains(p.x, p.y) }))
			}
		}
	} else {
		sort.Ints(xs)
		sort.Ints(ys)
		w, h := len(xs), len(ys)
		xi, yi := map[int]int{}, map[int]int{}
		for i, x := range xs {
			xi[x] = i
		}
		for i, y := range ys {
			yi[y] = i
		}
		// Four difference grids: hard coverage, drawing, same action, total.
		grids := [4][]int{}
		for k := range grids {
			grids[k] = make([]int, w*h)
		}
		mark := func(k int, r device.Rect) {
			r = r.Intersect(base)
			if r.Empty() {
				return
			}
			l, rr, t, b := xi[r.Left], xi[r.Right], yi[r.Top], yi[r.Bottom]
			g := grids[k]
			g[t*w+l]++
			g[t*w+rr]--
			g[b*w+l]--
			g[b*w+rr]++
		}
		for i, m := range s.blocked {
			if i%64 == 0 && s.cancelled() {
				return nil
			}
			mark(0, m.rect)
		}
		for i, m := range s.facts.partial {
			if i%64 == 0 && s.cancelled() {
				return nil
			}
			if m.source == orderDrawing {
				mark(1, m.rect)
			}
			if overlapSameAction(s.facts, m, action) {
				mark(2, m.rect)
			}
			mark(3, m.rect)
		}
		for k := range grids {
			g := grids[k]
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					i := y*w + x
					if i%64 == 0 && s.cancelled() {
						return nil
					}
					if x > 0 {
						g[i] += g[i-1]
					}
					if y > 0 {
						g[i] += g[i-w]
					}
					if x > 0 && y > 0 {
						g[i] -= g[i-w-1]
					}
				}
			}
		}
		// Equal-score histogram runs merge adjacent cells without rescanning nodes.
		heights := make([]int, w-1)
		for y := 0; y < h-1; y++ {
			if s.cancelled() {
				return nil
			}
			for x := 0; x < w-1; x++ {
				i := y*w + x
				if grids[0][i] > 0 {
					heights[x] = 0
					continue
				}
				same := y > 0
				for k := 1; k < 4 && same; k++ {
					same = grids[k][i] == grids[k][i-w]
				}
				if same {
					heights[x] += ys[y+1] - ys[y]
				} else {
					heights[x] = ys[y+1] - ys[y]
				}
			}
			for start := 0; start < w-1; {
				i := y*w + start
				if heights[start] == 0 {
					start++
					continue
				}
				score := overlapScore{grids[1][i], grids[2][i], grids[3][i]}
				end := start + 1
				for end < w-1 && heights[end] > 0 && (overlapScore{grids[1][y*w+end], grids[2][y*w+end], grids[3][y*w+end]}) == score {
					end++
				}
				type bar struct{ left, height int }
				var stack []bar
				for x := start; x <= end; x++ {
					height := 0
					if x < end {
						height = heights[x]
					}
					left := x
					for len(stack) > 0 && stack[len(stack)-1].height > height {
						b := stack[len(stack)-1]
						stack = stack[:len(stack)-1]
						left = b.left
						add(device.Rect{Left: xs[left], Right: xs[x], Top: ys[y+1] - b.height, Bottom: ys[y+1]}, score)
					}
					if height > 0 && (len(stack) == 0 || stack[len(stack)-1].height < height) {
						stack = append(stack, bar{left, height})
					}
				}
				start = end
			}
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.score != b.score {
			return a.score.less(b.score)
		}
		if a.large != b.large {
			return a.large
		}
		if a.area != b.area {
			return a.area > b.area
		}
		if a.dist != b.dist {
			return a.dist < b.dist
		}
		if a.y != b.y {
			return a.y < b.y
		}
		return a.x < b.x
	})
	seen := map[tapStaticPoint]bool{}
	out := make([]tapStaticPoint, 0, len(ranked))
	for _, p := range ranked {
		if !seen[p.tapStaticPoint] {
			seen[p.tapStaticPoint] = true
			out = append(out, p.tapStaticPoint)
		}
	}
	return out
}
