package observation

import "github.com/malyjacob/mobile-use-vnext/internal/device"

// All operands here are positive-size rectangles verified inside a display
// whose sides fit int32. Promote before multiplying, including on 32-bit hosts.
func withinPercent(value, total, lo, hi int) bool {
	n := int64(value) * 100
	return int64(total)*int64(lo) <= n && n <= int64(total)*int64(hi)
}

type tapAxis struct{ start, end int64 }

func (a tapAxis) size() int64 { return a.end - a.start }
func tapAxes(r device.Rect, vertical bool) (tapAxis, tapAxis) {
	x, y := tapAxis{int64(r.Left), int64(r.Right)}, tapAxis{int64(r.Top), int64(r.Bottom)}
	if vertical {
		return y, x
	}
	return x, y
}

// A positive direction means the image precedes the text geometrically.
// Tree order is independently recorded in the shape.
func pairDirection(unit, image, text device.Rect, short, length int) int {
	w, h := unit.Width(), unit.Height()
	if !withinPercent(w, short, 4, 28) || !withinPercent(h, short, 4, 28) || int64(max(w, h)) > 3*int64(min(w, h)) ||
		int64(image.Width())*5 < int64(w) || int64(image.Height())*5 < int64(h) || length < 1 || length > 16 {
		return 0
	}
	for axis := 1; axis <= 2; axis++ {
		u, _ := tapAxes(unit, axis == 2)
		a, c := tapAxes(image, axis == 2)
		b, d := tapAxes(text, axis == 2)
		if (min(c.end, d.end)-max(c.start, d.start))*2 < min(c.size(), d.size()) {
			continue
		}
		sign := 1
		if b.start < a.start {
			a, b = b, a
			sign = -1
		}
		if a.end <= b.start && 3*(b.start-a.end) <= u.size() {
			return sign * axis
		}
	}
	return 0
}

func groupDirection(boxes [3]device.Rect) int {
	for axis := 1; axis <= 2; axis++ {
		a, x := tapAxes(boxes[0], axis == 2)
		b, y := tapAxes(boxes[1], axis == 2)
		c, z := tapAxes(boxes[2], axis == 2)
		shortest := min(a.size(), b.size(), c.size())
		largestCross := max(x.size(), y.size(), z.size())
		if max(a.size(), b.size(), c.size())*5 > shortest*6 || largestCross*5 > min(x.size(), y.size(), z.size())*6 ||
			(min(x.end, y.end, z.end)-max(x.start, y.start, z.start))*5 < largestCross*4 {
			continue
		}
		sign := 1
		if a.start > c.start {
			a, c = c, a
			sign = -1
		}
		if a.end <= b.start && b.end <= c.start && 2*(b.start-a.end) <= shortest && 2*(c.start-b.end) <= shortest {
			return sign * axis
		}
	}
	return 0
}

func (b *tapBuilder) rowMatch(p int, ids [3]int, boxes [3]device.Rect) bool {
	f := b.frame
	w := int64(f.Nodes[p].Bounds.Width())
	class := f.Nodes[ids[0]].ClassName
	for j, i := range ids {
		if class == "" || f.Nodes[i].ClassName != class || !b.info[i].shape.row || int64(boxes[j].Width())*10 < w*7 {
			return false
		}
	}
	a, x := tapAxes(boxes[0], true)
	c, y := tapAxes(boxes[1], true)
	d, z := tapAxes(boxes[2], true)
	shortest := min(a.size(), c.size(), d.size())
	if max(a.size(), c.size(), d.size())*4 > shortest*5 ||
		20*(max(x.start, y.start, z.start)-min(x.start, y.start, z.start)) > w ||
		20*(max(x.end, y.end, z.end)-min(x.end, y.end, z.end)) > w ||
		a.end > c.start || c.end > d.start || 3*max(c.start-a.end, d.start-c.end) > shortest {
		return false
	}
	s := b.info[ids[0]].shape
	anchored := false
	for j := 0; j < s.count; j++ {
		id, hasRes := EffectiveResourceID(&f.Nodes[s.leaves[j]])
		unique := s.kinds[j] == 't' && hasRes
		for k, i := range ids {
			leaf := &f.Nodes[b.info[i].shape.leaves[j]]
			if unique {
				leafID, leafOK := EffectiveResourceID(leaf)
				unique = leafOK && leafID == id && b.uniqueInUnit(i, id)
			}
			for prev := 0; prev < k; prev++ {
				other := f.Nodes[b.info[ids[prev]].shape.leaves[j]].Bounds
				if !similarCenters(boxes[k], leaf.Bounds, boxes[prev], other) {
					return false
				}
			}
		}
		anchored = anchored || unique
	}
	return anchored
}

func (b *tapBuilder) uniqueInUnit(i int, id string) bool {
	m := &b.info[i]
	count := 0
	for _, k := range b.order[m.start : m.start+m.size] {
		n := &b.frame.Nodes[k]
		if n.ResourceSet && n.ResourceID == id {
			count++
		}
	}
	return count == 1
}

func similarCenters(row, leaf, otherRow, otherLeaf device.Rect) bool {
	for _, vertical := range []bool{false, true} {
		a, _ := tapAxes(row, vertical)
		b, _ := tapAxes(leaf, vertical)
		c, _ := tapAxes(otherRow, vertical)
		d, _ := tapAxes(otherLeaf, vertical)
		// Compare twice the relative centers. The numerator is at most
		// 2*(2^31-1)^2. 3*width1*width2 fits uint64, but 10*delta need not.
		left := (b.start + b.end - 2*a.start) * c.size()
		right := (d.start + d.end - 2*c.start) * a.size()
		if uint64(absInt64(left-right)) > 3*uint64(a.size())*uint64(c.size())/10 {
			return false
		}
	}
	return true
}
