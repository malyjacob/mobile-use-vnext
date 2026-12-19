package observation

import "github.com/malyjacob/mobile-use-vnext/internal/device"

func proofRank(p device.TapProof) int {
	switch p {
	case device.TapGroup:
		return 3
	case device.TapRow:
		return 2
	case device.TapUnit:
		return 1
	}
	return 0
}

// Resolve proposals on a frozen set. A rejected member must still be able to
// veto its other competitors. Preorder makes the outermost candidate first.
func (b *tapBuilder) resolve() error {
	type winner struct {
		index, rank int
		conflict    bool
	}
	type area struct {
		window int
		rect   device.Rect
	}
	groups := make(map[[3]int]winner)
	nodes := b.frame.Nodes
	for k, i := range b.order {
		if k%128 == 0 && b.stopped() {
			return errTapStopped
		}
		m := &b.info[i]
		rank := proofRank(m.proof)
		if rank == 0 || b.direct[i] != device.TapNone {
			continue
		}
		key := m.shape.leaves
		best := groups[key]
		if rank > best.rank {
			groups[key] = winner{index: i, rank: rank}
			continue
		}
		if rank == best.rank {
			prev := &b.info[best.index]
			if prev.start+prev.size <= m.start || nodes[best.index].Bounds != nodes[i].Bounds {
				best.conflict = true
				groups[key] = best
			}
		}
	}
	occupied := make(map[area]int)
	// The first selected descendant follows its ancestor immediately in the
	// selected subsequence. Track the farthest open end to mark every descendant.
	previous, end := -1, 0
	for k, i := range b.order {
		if k%128 == 0 && b.stopped() {
			return errTapStopped
		}
		m := &b.info[i]
		g, ok := groups[m.shape.leaves]
		if !ok || g.index != i || g.conflict {
			continue
		}
		m.selected = true
		if m.start < end {
			m.conflict = true
		}
		if previous >= 0 {
			prev := &b.info[previous]
			if m.start < prev.start+prev.size {
				prev.conflict = true
			}
		}
		previous, end = i, max(end, m.start+m.size)
		key := area{nodes[i].WindowID, nodes[i].Bounds}
		if other, ok := occupied[key]; ok {
			m.conflict = true
			b.info[other].conflict = true
		} else {
			occupied[key] = i
		}
	}
	for k := range b.info {
		if k%128 == 0 && b.stopped() {
			return errTapStopped
		}
		m := &b.info[k]
		if m.selected && !m.conflict {
			b.direct[k] = m.proof
		}
	}
	if b.stopped() {
		return errTapStopped
	}
	return nil
}
