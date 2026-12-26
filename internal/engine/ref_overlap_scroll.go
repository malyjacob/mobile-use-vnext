package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func scrollSegmentHit(a, b scrollPoint) func(device.Rect) bool {
	return func(r device.Rect) bool {
		if a.X == b.X {
			return a.X >= r.Left && a.X < r.Right && max(a.Y, b.Y) >= r.Top && min(a.Y, b.Y) < r.Bottom
		}
		return a.Y >= r.Top && a.Y < r.Bottom && max(a.X, b.X) >= r.Left && min(a.X, b.X) < r.Right
	}
}

// The signature of a nested list must not pay for a new foreground sibling.
// Keep these fields specific to scroll; tap/text use the original keys.
type scrollRiskKey struct {
	overlapSignature
	internal, drawing, sameAction bool
}
type scrollRisk struct {
	tapBlockedRect
	key scrollRiskKey
}

func (k scrollRiskKey) tracked() bool { return k.drawing || k.sameAction }

type scrollScope struct {
	scrollGeometry
	facts                *refEvidence
	dir, amount          string
	hard, ortho          []tapBlockedRect
	risks                []scrollRisk
	external             int // hard[:external] excludes nested containers
	covered, coextensive bool
}

func (s *scrollScope) stopped() bool { return s.facts.view.planningCancelled() }

func scrollWindowAssociated(c *device.Capture, n *device.RawNode) bool {
	if !c.WindowListKnown {
		return true
	}
	if n.HasWindowID && n.WindowID >= 0 {
		for _, w := range c.Windows {
			if w.ID == n.WindowID {
				return true
			}
		}
	}
	return false
}
func scrollAxisMatches(a protocol.Axis, vertical bool) bool {
	return a == protocol.AxisBoth || vertical && a == protocol.AxisY || !vertical && a == protocol.AxisX
}

type scrollChildClass uint8

const (
	scrollChildSame scrollChildClass = iota
	scrollChildOrtho
	scrollChildUnknown
)

// A coextensive wrapper exempts only its own rectangle. Its children are
// classified independently, including descendants of an orthogonal list.
func classifyScrollChild(v *tapPublicView, n *protocol.Node, dir string) scrollChildClass {
	vertical, _ := scrollDirectionVertical(dir)
	hint := observation.ScrollClassAxis(v.capture.Nodes[v.info[n].rawIndex].ClassName)
	switch {
	case scrollAxisMatches(n.Axis, vertical):
		return scrollChildSame
	case n.Axis != "" && scrollAxisMatches(hint, vertical):
		return scrollChildUnknown
	case n.Axis != "":
		return scrollChildOrtho
	case scrollAxisMatches(hint, vertical):
		return scrollChildSame
	case hint != "" || !scrollContainerAxisCompatible(v, n, dir):
		return scrollChildOrtho
	default:
		return scrollChildUnknown
	}
}

func prepareScrollScope(p *Projection, f *refEvidence, dir, amount string, delegated bool) *scrollScope {
	return prepareScrollScopeWithOverlay(p, f, dir, amount, delegated, nil)
}

func prepareScrollScopeWithOverlay(p *Projection, f *refEvidence, dir, amount string, delegated bool,
	overlay *scrollOverlayContext) *scrollScope {
	if f == nil || p == nil || p.Capture != f.view.capture || f.view.planningCancelled() || !scrollWindowAssociated(p.Capture, &p.Capture.Nodes[f.target]) {
		return nil
	}
	v := f.view
	screen := v.capture.Display.Bounds()
	g, valid := newScrollGeometry(f.base, screen, v.capture.Display.Density, dir, amount)
	s := &scrollScope{scrollGeometry: g, facts: f, dir: dir, amount: amount}
	if !valid {
		return s
	}
	// Never mutate the input evidence. A before/after proof may share it.
	s.hard = append(s.hard, f.hard...)
	if delegated {
		if overlay == nil || overlay.view != v || overlay.projection != p {
			obs := &observationState{Projection: p, Screen: p.Capture.Display}
			overlay = newScrollOverlayContext(obs, v)
		}
		for _, r := range overlay.admissionMasks(v.byRaw[f.target]) {
			if clip := r.Intersect(f.base); !clip.Empty() {
				s.hard = append(s.hard, tapBlockedRect{rect: clip, hard: true})
			}
		}
	}
	for i, m := range f.partial {
		if i%64 == 0 && s.stopped() {
			return nil
		}
		if m.source == orderDrawing && isScrollContainer(m.owner) {
			hint := observation.ScrollClassAxis(v.capture.Nodes[v.info[m.owner].rawIndex].ClassName)
			if scrollAxisMatches(m.owner.Axis, g.vertical) || scrollAxisMatches(hint, g.vertical) {
				s.hard = append(s.hard, m)
				continue
			}
		}
		s.addRisk(m, false)
	}
	s.external = len(s.hard)
	if s.external > 0 {
		rects := make([]device.Rect, 0, s.external)
		for i, m := range s.hard {
			if i%64 == 0 && s.stopped() {
				return nil
			}
			rects = append(rects, m.rect.Intersect(f.base))
		}
		s.covered = scrollUnionArea(rects, s.stopped) >= rectArea64(f.base)
	}
	target := v.byRaw[f.target]
	outer, _ := publicNodeClippedRect(target, screen)
	root := v.info[target]
	for i := root.order + 1; i < len(v.nodes); i++ {
		if i%64 == 0 && s.stopped() {
			return nil
		}
		n := v.nodes[i]
		if v.info[n].depth <= root.depth {
			break
		}
		if !isScrollContainer(n) {
			continue
		}
		full, ok := publicNodeClippedRect(n, screen)
		if !ok {
			continue
		}
		if isCoextensiveRect(outer, full) {
			s.coextensive = true
			continue
		}
		r := full.Intersect(f.base)
		if r.Empty() {
			continue
		}
		m := tapBlockedRect{owner: n, rect: r, full: full, ownerOrder: i}
		switch classifyScrollChild(v, n, dir) {
		case scrollChildSame:
			s.hard = append(s.hard, m)
		case scrollChildOrtho:
			s.ortho = append(s.ortho, m)
		case scrollChildUnknown:
			s.addRisk(m, true)
		}
	}
	if s.stopped() {
		return nil
	}
	return s
}

func (s *scrollScope) addRisk(m tapBlockedRect, internal bool) {
	key := scrollRiskKey{overlapSignature: s.facts.signature(m), internal: internal, drawing: !internal && m.source == orderDrawing,
		sameAction: internal || overlapSameAction(s.facts, m, protocol.ActionSwipe)}
	s.risks = append(s.risks, scrollRisk{m, key})
}

func (s *scrollScope) enclosingOK(prior *scrollPlan) bool {
	return prior == nil || prior.relaxLevel < relaxLevelL2 || signaturesCovered(s.facts.enclosingSignatures(), prior.enclosingSigs, s.stopped)
}

func (s *scrollScope) riskSignatures(pt scrollPoint) map[scrollRiskKey]int {
	out := map[scrollRiskKey]int{}
	for i, r := range s.risks {
		if i%64 == 0 && s.stopped() {
			return nil
		}
		if r.key.tracked() && r.rect.Contains(pt.X, pt.Y) {
			out[r.key]++
		}
	}
	return out
}

func (s *scrollScope) riskAllowed(pt scrollPoint, prior *scrollPlan) bool {
	if prior == nil {
		return true
	}
	i := 0
	for k, n := range s.riskSignatures(pt) {
		if i%64 == 0 && s.stopped() || n > prior.partialSigs[k] {
			return false
		}
		i++
	}
	return !s.stopped()
}

// Keep only the three strongest references. The signature map above remains
// unbounded by the presentation limit.
func (s *scrollScope) warning(pt scrollPoint) protocol.WarningView {
	var top [3]scrollRisk
	for i, m := range s.risks {
		if i%64 == 0 && s.stopped() {
			break
		}
		if !m.rect.Contains(pt.X, pt.Y) {
			continue
		}
		for j, a := range top {
			if a.owner == m.owner {
				break
			}
			if a.owner == nil || m.precedes(a) {
				top[j], m = m, a
			}
			if m.owner == nil {
				break
			}
		}
	}
	w := protocol.WarningView{Code: "overlapped_trajectory"}
	for _, m := range top {
		if m.owner != nil {
			w.Refs = append(w.Refs, m.owner.Ref)
		}
	}
	return w
}
func (r scrollRisk) precedes(a scrollRisk) bool {
	if r.key.drawing != a.key.drawing {
		return r.key.drawing
	}
	if r.key.sameAction != a.key.sameAction {
		return r.key.sameAction
	}
	return r.ownerOrder < a.ownerOrder
}
