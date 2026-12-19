package engine

import (
	"slices"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// Each atomic cell has constant ownership. Its score alone is insufficient
// for revalidation: equal scores on either side may name different risks.
type scrollCell struct {
	level int
	soft  bool
	risk  overlapScore
}

const scrollBlocked = -1

type scrollGrid struct {
	xs, ys []int
	xi, yi map[int]int
	counts []scrollCounts
}

func (s *scrollScope) gridEdges() *scrollGrid {
	g := &scrollGrid{xi: map[int]int{}, yi: map[int]int{}}
	add := func(r device.Rect) bool {
		r = r.Intersect(s.starts)
		if r.Empty() {
			return true
		}
		g.xi[r.Left] = 0
		g.xi[r.Right] = 0
		g.yi[r.Top] = 0
		g.yi[r.Bottom] = 0
		return len(g.xi) <= tapResidualMaxCoords && len(g.yi) <= tapResidualMaxCoords
	}
	add(s.starts)
	for _, group := range [][]tapBlockedRect{s.hard, s.facts.enclosing, s.ortho, s.facts.soft} {
		for i, m := range group {
			if i%64 == 0 && s.stopped() || !add(m.rect) {
				return nil
			}
		}
	}
	for i, m := range s.risks {
		if i%64 == 0 && s.stopped() || !add(m.rect) {
			return nil
		}
	}
	index := func(coords map[int]int) []int {
		sorted := make([]int, 0, len(coords))
		for coord := range coords {
			sorted = append(sorted, coord)
		}
		slices.Sort(sorted)
		for i, x := range sorted {
			coords[x] = i
		}
		return sorted
	}
	g.xs, g.ys = index(g.xi), index(g.yi)
	return g
}

type scrollCounts [6]int32 // hard, yield, soft, drawing, same action, total
func (c scrollCounts) cell() scrollCell {
	switch {
	case c[0] > 0:
		return scrollCell{level: scrollBlocked}
	case c[5] > 0:
		return scrollCell{level: relaxLevelL3, risk: overlapScore{int(c[3]), int(c[4]), int(c[5])}}
	case c[1] > 0:
		return scrollCell{level: relaxLevelL2}
	default:
		return scrollCell{level: relaxLevelL1, soft: c[2] > 0}
	}
}

func (k scrollRiskKey) counts() scrollCounts {
	c := scrollCounts{5: 1}
	if k.drawing {
		c[3] = 1
	}
	if k.sameAction {
		c[4] = 1
	}
	return c
}

// Used for bounded sampling, prior reuse and the independent final check.
func (s *scrollScope) cellAt(p scrollPoint) scrollCell {
	denied := scrollCell{level: scrollBlocked}
	if !s.starts.Contains(p.X, p.Y) {
		return denied
	}
	var c scrollCounts
	for k, group := range [][]tapBlockedRect{s.hard, s.ortho, s.facts.enclosing, s.facts.soft} {
		for i, m := range group {
			if i%64 == 0 && s.stopped() {
				return denied
			}
			if m.rect.Contains(p.X, p.Y) {
				if k == 0 {
					return denied
				}
				if k == 3 {
					c[2] = 1
				} else {
					c[1] = 1
				}
				break
			}
		}
	}
	for i, m := range s.risks {
		if i%64 == 0 && s.stopped() {
			return denied
		}
		if m.rect.Contains(p.X, p.Y) {
			a := m.key.counts()
			c[3] += a[3]
			c[4] += a[4]
			c[5]++
		}
	}
	return c.cell()
}

func (g *scrollGrid) corners(r device.Rect) (int, int, int, int) {
	w := len(g.xs)
	l, h, t, b := g.xi[r.Left], g.xi[r.Right], g.yi[r.Top]*w, g.yi[r.Bottom]*w
	return t + l, t + h, b + l, b + h
}

// The final row and column hold the exclusive ends of rectangle updates.
func (g *scrollGrid) fill(s *scrollScope) bool {
	w, h := len(g.xs), len(g.ys)
	delta := make([]scrollCounts, w*h)
	add := func(r device.Rect, c scrollCounts) {
		r = r.Intersect(s.starts)
		if r.Empty() {
			return
		}
		tl, tr, bl, br := g.corners(r)
		for k, v := range c {
			delta[tl][k] += v
			delta[tr][k] -= v
			delta[bl][k] -= v
			delta[br][k] += v
		}
	}
	for k, group := range [][]tapBlockedRect{s.hard, s.ortho, s.facts.enclosing, s.facts.soft} {
		c := scrollCounts{}
		c[[4]int{0, 1, 1, 2}[k]] = 1
		for i, m := range group {
			if i%64 == 0 && s.stopped() {
				return false
			}
			add(m.rect, c)
		}
	}
	for i, m := range s.risks {
		if i%64 == 0 && s.stopped() {
			return false
		}
		add(m.rect, m.key.counts())
	}
	g.counts = delta
	for y := 0; y < h-1; y++ {
		var row scrollCounts
		for x := 0; x < w-1; x++ {
			if x%64 == 0 && s.stopped() {
				return false
			}
			i := y*w + x
			for k, v := range delta[i] {
				row[k] += v
				delta[i][k] = row[k]
				if y > 0 {
					delta[i][k] += delta[i-w][k]
				}
			}
		}
	}
	return true
}

// Evaluate excess by key before score-equal cells merge. During reselection
// (record == nil) all absent keys share a zero allowance. For diagnostics,
// preserve each key and integrate only its rejected area outside hard masks.
// Reuse one counter plane, regardless of how many signatures are present.
func (g *scrollGrid) checkAllowances(s *scrollScope, prior *scrollPlan, record func(tapBlockedRect, int64)) bool {
	groups := map[scrollRiskKey][]int{}
	for i := range s.risks {
		if i%64 == 0 && s.stopped() {
			return false
		}
		m := &s.risks[i]
		key := m.key
		if !key.tracked() || m.rect.Intersect(s.starts).Empty() {
			continue
		}
		if record == nil && prior.partialSigs[key] == 0 {
			key = scrollRiskKey{}
		}
		groups[key] = append(groups[key], i)
	}
	w := len(g.xs)
	var plane []int32
	var sums []int64
	for key, indices := range groups {
		if s.stopped() {
			return false
		}
		limit := prior.partialSigs[key]
		if len(indices) <= limit {
			continue
		}
		if plane == nil {
			plane = make([]int32, len(g.counts))
			if record != nil {
				sums = make([]int64, len(g.counts))
			}
		} else {
			clear(plane)
		}
		for j, index := range indices {
			if j%64 == 0 && s.stopped() {
				return false
			}
			tl, tr, bl, br := g.corners(s.risks[index].rect.Intersect(s.starts))
			plane[tl]++
			plane[tr]--
			plane[bl]--
			plane[br]++
		}
		for y := 0; y < len(g.ys)-1; y++ {
			var row int32
			var area int64
			for x := 0; x < w-1; x++ {
				if x%64 == 0 && s.stopped() {
					return false
				}
				i := y*w + x
				row += plane[i]
				plane[i] = row
				if y > 0 {
					plane[i] += plane[i-w]
				}
				if int(plane[i]) > limit && g.counts[i].cell().level == relaxLevelL3 {
					if record == nil {
						g.counts[i][0] = 1
					} else {
						area += int64(g.xs[x+1]-g.xs[x]) * int64(g.ys[y+1]-g.ys[y])
					}
				}
				if record != nil {
					sums[i+w+1] = sums[i+1] + area
				}
			}
		}
		if record != nil {
			for j, index := range indices {
				if j%64 == 0 && s.stopped() {
					return false
				}
				m := s.risks[index].tapBlockedRect
				a, b, c, d := g.corners(m.rect.Intersect(s.starts))
				record(m, sums[d]-sums[b]-sums[c]+sums[a])
			}
		}
	}
	return !s.stopped()
}

// Split each histogram row at changes of class or score. Use pixel heights,
// so uneven grid intervals cannot change the coverage of emitted blocks.
func (g *scrollGrid) blocks(s *scrollScope, low, high int, visit func(device.Rect, scrollCell)) {
	w := len(g.xs)
	heights := make([]int, w-1)
	type bar struct{ left, height int }
	stack := make([]bar, 0, w)
	for y := 0; y < len(g.ys)-1; y++ {
		var prev scrollCell
		for x := 0; x < w; x++ {
			if x%64 == 0 && s.stopped() {
				return
			}
			c := scrollCell{level: scrollBlocked}
			height := 0
			if x < w-1 {
				i := y*w + x
				c = g.counts[i].cell()
				if c.level >= low && c.level <= high {
					height = g.ys[y+1] - g.ys[y]
					if y > 0 && c == g.counts[i-w].cell() {
						height += heights[x]
					}
				}
				heights[x] = height
			}
			left := x
			for len(stack) > 0 && (prev != c || stack[len(stack)-1].height > height) {
				j := len(stack) - 1
				if j%64 == 0 && s.stopped() {
					return
				}
				b := stack[j]
				stack = stack[:j]
				visit(device.Rect{Left: g.xs[b.left], Right: g.xs[x], Top: g.ys[y+1] - b.height, Bottom: g.ys[y+1]}, prev)
				if prev == c {
					left = b.left
				}
			}
			if height > 0 && (len(stack) == 0 || stack[len(stack)-1].height < height) {
				stack = append(stack, bar{left, height})
			}
			prev = c
		}
	}
}

func (g scrollGeometry) samples() []scrollPoint {
	var out []scrollPoint
	seen := map[scrollPoint]bool{}
	for _, r := range []device.Rect{g.starts, g.starts.Intersect(g.interior)} {
		if r.Empty() {
			continue
		}
		a, o := axisSpan(r, g.vertical), axisSpan(r, !g.vertical)
		add := func(x, y int) {
			pt := g.point(scrollClamp(x, a.start, a.end-1), scrollClamp(y, o.start, o.end-1))
			if !seen[pt] {
				out = append(out, pt)
				seen[pt] = true
			}
		}
		add(a.start+a.length()/2, o.start+o.length()/2)
		add(axisCoordinate(g.ideal, g.vertical), orthogonalCoordinate(g.ideal, g.vertical))
		far := a.start
		if g.sign < 0 {
			far = a.end - 1
		}
		add(far, orthogonalCoordinate(g.ideal, g.vertical))
		for i := 1; i <= 3; i++ {
			other := o.start + o.length()*i/4
			for j := 1; j <= 7; j++ {
				add(a.start+a.length()*j/8, other)
			}
			add(far, other)
		}
	}
	return out
}
