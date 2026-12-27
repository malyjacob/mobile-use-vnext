package observation

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

const cardSourceLimit = 32

// compactCardText only handles one mixed shape left by normal projection.
// Verify the original subtree as well: flattening loses toolbar boundaries
// and sliver pruning can hide an entire second action.
func compactCardText(source *protocol.Node, out *protocol.ReadNode, screen compactProjection) ([]string, *protocol.ReadNode) {
	if len(out.Children) < 3 || len(out.Children) > 5 || !cardTap(out) || !screen.screenKnown {
		return nil, nil
	}
	var control *protocol.ReadNode
	var text []*protocol.ReadNode
	for _, child := range out.Children {
		switch {
		case cardTap(child) && len(child.Children) == 0 && control == nil:
			control = child
		case screen.decorations[child.Ref] == nil && cardTextLeaf(child):
			text = append(text, child)
		default:
			return nil, nil
		}
	}
	if control == nil || source.Bounds == nil || source.Ref != out.Ref || !cardStrictlyContains(screen.screen, *source.Bounds) {
		return nil, nil
	}
	area, ok := boundsArea(*source.Bounds)
	if !ok || area > rectArea(screen.screen)/4 {
		return nil, nil
	}
	proof := cardProof{
		card: *source.Bounds, remaining: cardSourceLimit - 1,
		seen: make(map[string]bool), text: text, controlRef: control.Ref,
	}
	if _, ok := proof.check(source, proof.card, true); !ok || !proof.layout() {
		return nil, nil
	}
	labels := make([]string, len(text))
	for i, leaf := range text {
		labels[i] = leaf.Label[0]
		if screen.origins != nil {
			screen.origins[out.Ref] = append(screen.origins[out.Ref], leaf.Ref)
		}
	}
	return labels, control
}

func cardTap(n *protocol.ReadNode) bool {
	return n != nil && !n.IsChain() && n.Role == protocol.RoleView && !n.Context && !n.Truncated &&
		len(n.Actions) == 1 && n.Actions[0] == protocol.ActionTap && n.TapConfidence.For(n.Actions) == protocol.TapNative &&
		len(n.Label) == 0 && n.Value == nil && n.Hint == nil && n.Resource == nil && n.Axis == "" &&
		n.Bounds.Kind == protocol.GeometryHidden && compactKnownDefaultState(n)
}

func cardTextLeaf(n *protocol.ReadNode) bool {
	return isPlainPassiveTextLeaf(n) && len(n.Label) == 1 && n.Label[0] != "" && !n.Truncated && n.TapConfidence == ""
}

type cardProof struct {
	card       protocol.Bounds
	remaining  int
	seen       map[string]bool
	text       []*protocol.ReadNode
	controlRef string

	control, cover        *protocol.Bounds
	captions, decorations []protocol.Bounds
}

type cardParts uint8

const (
	hasCover cardParts = 1 << iota
	hasControl
	hasText
)

func (p *cardProof) check(n *protocol.Node, parent protocol.Bounds, root bool) (cardParts, bool) {
	// Reserve all direct children before descending, including siblings that
	// have not yet been visited. No worklist or copy grows with source size.
	if n == nil || len(n.Children) > p.remaining || n.Bounds == nil || n.Ref == "" || p.seen[n.Ref] {
		return 0, false
	}
	p.remaining -= len(n.Children)
	p.seen[n.Ref] = true
	r := *n.Bounds
	if r.Left >= r.Right || r.Top >= r.Bottom || !cardContains(parent, r) {
		return 0, false
	}
	fields := readOwnFields(n)
	fields.Bounds = compactBounds(n)
	if !root && len(n.Children) == 0 {
		return p.leaf(n, &fields)
	}
	if root {
		if !cardTap(&fields) {
			return 0, false
		}
	} else if !AnonymousPlain(&fields) || fields.TapConfidence != "" {
		return 0, false
	}
	var parts cardParts
	for _, child := range n.Children {
		got, ok := p.check(child, r, false)
		if !ok {
			return 0, false
		}
		parts |= got
	}
	// A wrapper containing the control but not the cover lies strictly
	// below their common ancestor. Its text might belong to the control.
	return parts, parts != (hasControl | hasText)
}

func (p *cardProof) leaf(n *protocol.Node, fields *protocol.ReadNode) (cardParts, bool) {
	r := *n.Bounds
	switch {
	case cardTap(fields) && n.Ref == p.controlRef && p.control == nil:
		p.control = n.Bounds
		return hasControl, true
	case cardTextLeaf(fields):
		i := len(p.captions)
		if i >= len(p.text) || p.text[i].Ref != n.Ref || p.text[i].Label[0] != n.Label[0] {
			return 0, false
		}
		p.captions = append(p.captions, r)
		return hasText, true
	case compactImageLeafCanPrune(fields) && fields.TapConfidence == "":
		if r.Left == p.card.Left && r.Top == p.card.Top && r.Right == p.card.Right &&
			r.Bottom < p.card.Bottom && r.Height() >= p.card.Bottom-r.Bottom {
			if p.cover != nil {
				return 0, false
			}
			p.cover = n.Bounds
			return hasCover, true
		}
		p.decorations = append(p.decorations, r)
		return 0, true
	default:
		return 0, false
	}
}

func (p *cardProof) layout() bool {
	if p.cover == nil || p.control == nil || len(p.captions) != len(p.text) || !cardStrictlyContains(*p.cover, *p.control) {
		return false
	}
	image, control := *p.cover, *p.control
	for _, other := range p.decorations {
		if !cardContains(image, other) {
			return false
		}
	}
	corner := image
	corner.Top = image.Bottom - image.Height()/4
	if control.Right <= image.Left+image.Width()/4 {
		corner.Right = image.Left + image.Width()/4
	} else {
		corner.Left = image.Right - image.Width()/4
	}
	if !cardContains(corner, control) {
		return false
	}
	// The title below the cover cannot overlap any of its contents. Keeping
	// every other caption outside the whole corner also excludes the button.
	last := len(p.captions) - 1
	for i, r := range p.captions[:last] {
		if !cardContains(image, r) || cardOverlap(r, corner) {
			return false
		}
		for _, previous := range p.captions[:i] {
			if cardOverlap(r, previous) {
				return false
			}
		}
	}
	title := p.captions[last]
	return title.Top >= image.Bottom && title.Height() >= control.Height()
}

func cardContains(outer, inner protocol.Bounds) bool {
	return outer.Left <= inner.Left && outer.Top <= inner.Top && outer.Right >= inner.Right && outer.Bottom >= inner.Bottom
}

func cardStrictlyContains(outer, inner protocol.Bounds) bool {
	return outer.Left < inner.Left && outer.Top < inner.Top && outer.Right > inner.Right && outer.Bottom > inner.Bottom
}

func cardOverlap(a, b protocol.Bounds) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}
