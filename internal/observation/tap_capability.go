package observation

import (
	"errors"
	"math"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

var errTapStopped = errors.New("observation: tap preparation interrupted")

const (
	tapImportant     = 1
	tapDelegate      = 1 << 8
	tapContextAction = 1 << 9
	tapMissingSlot   = 1 << 13
	tapReserved      = 3 << 14
)

// PrepareTap builds a private, immutable proof table before any projection or
// planning. A decoded diagnostic table has no seal and is always recomputed.
func PrepareTap(frame *device.Capture, stopped func() bool) (*device.Capture, error) {
	if stopped == nil {
		stopped = func() bool { return false }
	}
	if stopped() {
		return nil, errTapStopped
	}
	if frame.TapPrepared() {
		return frame, nil
	}
	if frame == nil || frame.Root < 0 || frame.Root >= len(frame.Nodes) || frame.Nodes[frame.Root].Parent != -1 {
		return nil, invalidTree("invalid traversal root")
	}
	b := tapBuilder{frame: frame, stopped: stopped, info: make([]tapInfo, len(frame.Nodes)), direct: make([]device.TapProof, len(frame.Nodes))}
	if err := b.scan(); err != nil {
		return nil, err
	}
	if err := b.summarize(); err != nil {
		return nil, err
	}
	if err := b.infer(); err != nil {
		return nil, err
	}
	if err := b.resolve(); err != nil {
		return nil, err
	}
	prepared := frame.WithTapProofs(b.direct, stopped)
	if prepared == nil || stopped() {
		return nil, errTapStopped
	}
	return prepared, nil
}

type tapBuilder struct {
	frame   *device.Capture
	stopped func() bool
	order   []int
	info    []tapInfo
	direct  []device.TapProof
}
type tapInfo struct {
	start, size        int // preorder interval [start,start+size)
	path, local        bool
	shape              tapShape
	proof              device.TapProof
	direction          int
	selected, conflict bool
}
type tapShape struct {
	leaves [3]int
	count  int
	kinds  string
	pair   int // signed separation axis: 1 horizontal, 2 vertical, positive if image first
	row    bool
}

// Use an explicit traversal stack. Raw indices are not necessarily preorder
// indices (the synthetic display root can be the last element).
func (b *tapBuilder) scan() error {
	f := b.frame
	if b.stopped() {
		return errTapStopped
	}
	wins := make(map[int]*device.WindowFact)
	if f.Display.ID >= 0 && f.Display.ID <= math.MaxInt32 && f.WindowListKnown && !f.WindowListMalformed && !f.WindowListOverflow && len(f.Windows) <= 64 &&
		f.Display.Width > 0 && f.Display.Height > 0 && f.Display.Width <= math.MaxInt32 && f.Display.Height <= math.MaxInt32 {
		for k := range f.Windows {
			w := &f.Windows[k]
			if _, seen := wins[w.ID]; seen || w.ID < 0 || w.ID > math.MaxInt32 || !androidRect(w.Bounds) || !androidRect(w.Touchable) {
				wins[w.ID] = nil
			} else {
				wins[w.ID] = w
			}
		}
	}
	type cursor struct{ i, next int }
	stack := []cursor{{i: f.Root}}
	b.order = make([]int, 0, len(f.Nodes))
	for steps := 0; len(stack) > 0; steps++ {
		if steps%128 == 0 && b.stopped() {
			return errTapStopped
		}
		top := &stack[len(stack)-1]
		i := top.i
		n := &f.Nodes[i]
		m := &b.info[i]
		if top.next == 0 {
			if m.size != 0 || n.Index != i {
				return invalidTree("invalid or repeated source index")
			}
			m.start, m.size = len(b.order), 1
			b.order = append(b.order, i)
			b.direct[i] = n.DirectTap()
			h := n.TapEvidence
			w := wins[n.WindowID]
			m.path = n.HasWindowID && n.WindowID >= 0 && n.DisplayID == f.Display.ID && w != nil && w.RegionVerified && w.SingleRect &&
				n.Package != "" && w.Package == n.Package && !h.Detached && !h.WindowMetaMissing &&
				!n.Truncated && !n.EvidenceInvalid && h.HasHints && h.Hints&(tapDelegate|tapMissingSlot|tapReserved) == 0
			if m.path && n.Parent >= 0 {
				p := &f.Nodes[n.Parent]
				if n.Parent != f.Root || p.HasWindowID {
					m.path = b.info[n.Parent].path && n.WindowID == p.WindowID
				}
			}
			m.local = m.path && !h.MalformedState && n.HasEnabled && n.Enabled && h.HasVisible && n.Visible &&
				n.HasScreenBounds && n.ScreenBounds == n.RawBounds && n.RawBounds == n.Bounds && !n.Bounds.Empty() &&
				containsRect(f.Display.Bounds(), n.Bounds) && containsRect(w.Bounds, n.Bounds) && containsRect(w.Touchable, n.Bounds)
		}
		if top.next == len(n.Children) {
			m.size = len(b.order) - m.start
			stack = stack[:len(stack)-1]
			continue
		}
		j := n.Children[top.next]
		top.next++
		if j < 0 || j >= len(f.Nodes) || f.Nodes[j].Parent != i {
			return invalidTree("inconsistent source parent")
		}
		stack = append(stack, cursor{i: j})
	}
	if len(b.order) != len(f.Nodes) {
		return invalidTree("unreachable source node")
	}
	if b.stopped() {
		return errTapStopped
	}
	return nil
}

// A legacy reader can store wider host integers. Only an actual Android
// rectangle can attest to the bounds or touchable region of a window.
func androidRect(r device.Rect) bool {
	return !r.Empty() && r.Left >= math.MinInt32 && r.Top >= math.MinInt32 &&
		r.Right <= math.MaxInt32 && r.Bottom <= math.MaxInt32
}

func containsRect(parent, child device.Rect) bool {
	return parent.Left <= child.Left && parent.Top <= child.Top && parent.Right >= child.Right && parent.Bottom >= child.Bottom
}

func passiveClick(n *device.RawNode) bool {
	h := n.TapEvidence
	return !h.MalformedClickable && n.HasClickable && !n.Clickable && h.HasA11yClick && !h.A11yClick
}
func noOtherControl(n *device.RawNode) bool {
	return n.HasLongClick && !n.LongClickable && n.HasCheckable && !n.Checkable && n.HasPassword && !n.Password &&
		n.TapEvidence.HasEditable && !n.Editable && n.HasScrollable
}

func (b *tapBuilder) commonParent(i int) bool {
	n := &b.frame.Nodes[i]
	return b.info[i].local && passiveClick(n) && noOtherControl(n) && n.TapEvidence.Hints&(tapContextAction|2) == 0
}

func (b *tapBuilder) member(i int, reference bool) bool {
	n := &b.frame.Nodes[i]
	h := n.TapEvidence
	return b.info[i].local && !h.FilteredChild && h.Hints&^tapImportant == 0 &&
		noOtherControl(n) && !n.Scrollable && n.HasChecked && !n.Checked && n.HasSelected && !n.Selected &&
		n.HasFocused && !n.Focused && h.HasFocusable && (reference || (!h.Focusable && passiveClick(n)))
}

// A subtree larger than nine is never walked again. For every other root,
// inspect its bounded preorder interval once. An intermediate wrapper must
// qualify on its own, even if it has identical bounds to the outer shell.
func (b *tapBuilder) summarize() error {
	for k := len(b.order) - 1; k >= 0; k-- {
		if (len(b.order)-1-k)%128 == 0 && b.stopped() {
			return errTapStopped
		}
		i := b.order[k]
		m := &b.info[i]
		if i != b.frame.Root && m.local && m.size >= 3 && m.size <= 9 {
			m.shape = b.shape(i)
		}
	}
	if b.stopped() {
		return errTapStopped
	}
	return nil
}

func (b *tapBuilder) shape(i int) tapShape {
	f := b.frame
	u := &f.Nodes[i]
	if !b.member(i, b.direct[i] != device.TapNone) || len(labelParts(u)) != 0 {
		return tapShape{}
	}
	m := &b.info[i]
	var s tapShape
	var depths [9]int
	for j := 1; j < m.size; j++ {
		ix := b.order[m.start+j]
		n := &f.Nodes[ix]
		depths[j] = depths[b.info[n.Parent].start-m.start] + 1
		if depths[j] > 3 || !b.member(ix, false) || !containsRect(f.Nodes[n.Parent].Bounds, n.Bounds) {
			return tapShape{}
		}
		label := labelParts(n)
		if len(n.Children) != 0 {
			if len(n.Children) > 3 || len(label) != 0 || n.TapEvidence.Hints&tapImportant != 0 {
				return tapShape{}
			}
			continue
		}
		if s.count == 3 || explicitButton(n.ClassName) {
			return tapShape{}
		}
		for _, prev := range s.leaves[:s.count] {
			if !n.Bounds.Intersect(f.Nodes[prev].Bounds).Empty() {
				return tapShape{}
			}
		}
		// Classify the leaf from raw facts, never a previous frame's proof.
		switch {
		case len(label) == 0 && isImageClass(n.ClassName):
			s.kinds += "i"
		case len(label) == 1 && isTextClass(n.ClassName) && n.TextSet && cleanReadableText(n.Text) != "" && utf8.RuneCountInString(label[0]) <= 48:
			s.kinds += "t"
		default:
			return tapShape{}
		}
		s.leaves[s.count] = ix
		s.count++
	}
	short := min(f.Display.Width, f.Display.Height)
	if s.kinds == "it" || s.kinds == "ti" {
		image, text := s.imageText()
		s.pair = pairDirection(u.Bounds, f.Nodes[image].Bounds, f.Nodes[text].Bounds, short, utf8.RuneCountInString(labelParts(&f.Nodes[text])[0]))
	}
	if s.kinds == "it" || s.kinds == "tt" || s.kinds == "itt" {
		r := u.Bounds
		s.row = int64(r.Width()) >= 2*int64(r.Height()) && withinPercent(r.Height(), short, 6, 24)
	}
	return s
}

func (s tapShape) imageText() (int, int) {
	if s.kinds == "ti" {
		return s.leaves[1], s.leaves[0]
	}
	return s.leaves[0], s.leaves[1]
}

func (b *tapBuilder) infer() error {
	f := b.frame
	for k, p := range b.order {
		if k%128 == 0 && b.stopped() {
			return errTapStopped
		}
		if !b.commonParent(p) {
			continue
		}
		children := f.Nodes[p].Children
		for j := 0; j+2 < len(children); j++ {
			if j%128 == 0 && b.stopped() {
				return errTapStopped
			}
			triple := [3]int(children[j : j+3])
			u := -1
			base := f.Nodes[triple[0]].TapEvidence.SourceOrdinal
			if base < 0 || base > math.MaxInt32-2 {
				continue
			}
			var boxes [3]device.Rect
			for t, i := range triple {
				n := &f.Nodes[i]
				boxes[t] = n.Bounds
				if n.TapEvidence.SourceOrdinal != base+t || !containsRect(f.Nodes[p].Bounds, n.Bounds) ||
					b.info[i].shape.kinds != b.info[triple[0]].shape.kinds || b.direct[i] == device.TapNone && u != -1 {
					u = -1
					break
				}
				if b.direct[i] == device.TapNone {
					u = i
				}
			}
			if u < 0 {
				continue
			}
			m := &b.info[u]
			if f.Nodes[p].Scrollable {
				if b.rowMatch(p, triple, boxes) {
					m.proof = device.TapRow
				}
				continue
			}
			a, c, d := b.info[triple[0]].shape, b.info[triple[1]].shape, b.info[triple[2]].shape
			if a.pair == 0 || a.pair != c.pair || a.pair != d.pair {
				continue
			}
			dir := groupDirection(boxes)
			if dir == 0 {
				continue
			}
			// A conflicting orientation invalidates G regardless of later triples.
			if m.direction == 0 {
				m.direction = dir
			} else if m.direction != dir {
				m.direction = math.MaxInt32
			}
		}
	}
	for k, i := range b.order {
		if k%128 == 0 && b.stopped() {
			return errTapStopped
		}
		m := &b.info[i]
		if b.direct[i] != device.TapNone || m.shape.pair == 0 {
			continue
		}
		if m.direction != 0 && m.direction != math.MaxInt32 {
			m.proof = device.TapGroup
			continue
		}
		if m.proof == device.TapRow {
			continue
		}
		image, text := m.shape.imageText()
		if f.Nodes[i].TapEvidence.Hints == tapImportant && f.Nodes[image].TapEvidence.Hints == 0 && f.Nodes[text].TapEvidence.Hints == tapImportant {
			m.proof = device.TapUnit
		}
	}
	if b.stopped() {
		return errTapStopped
	}
	return nil
}
