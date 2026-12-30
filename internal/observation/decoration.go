package observation

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	minWheel       = 20
	minRepeat      = 8
	maxRepeatRunes = 32
	wheelLabel     = "数字 0-9"
)

// IsPlaceholderResourceID reports whether id's short name after the last '/'
// (or the full string when no '/' is present) contains "obfuscated" under
// ASCII case-insensitive matching.
func IsPlaceholderResourceID(id string) bool {
	tail := id[strings.LastIndexByte(id, '/')+1:]
	return containsASCIIFold(tail, "obfuscated")
}

// EffectiveResourceID returns a node's non-empty, non-placeholder ResourceID.
// Placeholder IDs carry no identity evidence and are treated as absent across
// public projection, continuity matching and engine anchor checks while raw
// capture fields stay intact.
func EffectiveResourceID(raw *device.RawNode) (string, bool) {
	if raw == nil || !raw.ResourceSet || raw.ResourceID == "" || IsPlaceholderResourceID(raw.ResourceID) {
		return "", false
	}
	return raw.ResourceID, true
}

func containsASCIIFold(s, lowerNeedle string) bool {
	n := len(lowerNeedle)
	if n == 0 || len(s) < n {
		return false
	}
	for i := 0; i <= len(s)-n; i++ {
		matched := true
		for j := range n {
			c := s[i+j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != lowerNeedle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func decorationText(r *device.RawNode, u unit) string {
	if !u.published || u.context || u.role != protocol.RoleText || len(r.Children) != 0 || r.Truncated || r.EvidenceInvalid ||
		!r.TextSet || r.DescSet && cleanReadableText(r.Description) != "" {
		return ""
	}
	if _, hasRes := EffectiveResourceID(r); hasRes {
		return ""
	}
	if !r.HasEnabled || !r.Enabled || !r.HasFocused || r.Focused || !r.HasSelected || r.Selected ||
		!r.HasChecked || r.Checked || !r.HasPassword || r.Password ||
		!r.HasClickable || r.Clickable || !r.HasLongClick || r.LongClickable || !r.HasScrollable || r.Scrollable ||
		!r.HasCheckable || r.Checkable || r.Editable || r.EffectiveTap() || r.TextSource != "" {
		return ""
	}
	h := r.TapEvidence
	if h.MalformedClickable || h.MalformedState || h.Detached || h.FilteredChild || h.HasA11yClick && h.A11yClick ||
		h.HasFocusable && h.Focusable || h.HasHints && h.Hints&(tapDelegate|tapContextAction|tapMissingSlot|tapReserved) != 0 {
		return ""
	}
	return cleanReadableText(r.Text)
}

func singleDigit(s string) bool { return len(s) == 1 && s[0] >= '0' && s[0] <= '9' }

// Scan raw sibling lists, never the flattened public order. A bad digit
// invalidates its entire run, including any otherwise valid prefix.
func foldDecorations(ctx context.Context, c *device.Capture, units []unit) error {
	for p := range c.Nodes {
		if p%256 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		children := c.Nodes[p].Children
		if len(children) < minRepeat {
			continue
		}
		start := -1
		var label string
		var digit, valid bool
		var step int
		var prev byte
		flush := func(end int) {
			if start < 0 {
				return
			}
			n := end - start
			if digit && (n < minWheel || !valid) || !digit && (n < minRepeat || utf8.RuneCountInString(label) > maxRepeatRunes) {
				return
			}
			members := children[start:end:end]
			units[members[0]].members = members
			for _, i := range members[1:] {
				units[i].published = false
			}
		}
		for j, i := range children {
			if j%256 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if i < 0 || i >= len(c.Nodes) || c.Nodes[i].Parent != p {
				flush(j)
				start = -1
				continue
			}
			r := &c.Nodes[i]
			text := decorationText(r, units[i])
			if text == "" {
				flush(j)
				start = -1
				continue
			}
			if start >= 0 {
				first := &c.Nodes[children[start]]
				if r.Package != first.Package || r.ClassName != first.ClassName || r.HasWindowID != first.HasWindowID || r.HasWindowID && r.WindowID != first.WindowID ||
					text != label && !(digit && singleDigit(text)) {
					flush(j)
					start = -1
				}
			}
			if start < 0 {
				start, label, digit, valid = j, text, singleDigit(text), true
			} else if digit {
				// A constant modular step of +/-1 is equivalent to a first
				// cycle in that direction and every following digit ten apart equal.
				diff := (int(text[0]) - int(prev) + 10) % 10
				if j == start+1 {
					step = diff
				}
				valid = valid && (step == 1 || step == 9) && diff == step
			}
			prev = text[0]
		}
		flush(len(children))
	}
	return ctx.Err()
}

type decorationKey struct {
	parent, pkg, class, label string
	wheel                     bool
}

// Members retain the immutable evidence for the key across engine adapters.
func segmentKey(c *device.Capture, i int, parent string) decorationKey {
	r := &c.Nodes[i]
	label := cleanReadableText(r.Text)
	digit := singleDigit(label)
	if digit {
		label = wheelLabel
	}
	return decorationKey{parent, r.Package, r.ClassName, label, digit}
}

func decorationNode(c *device.Capture, members []int, ref string) *protocol.Node {
	n := &protocol.Node{Ref: ref, Role: protocol.RoleText, Label: []string{segmentKey(c, members[0], "").label, "×" + strconv.Itoa(len(members))},
		Actions: []protocol.Action{}, Children: []*protocol.Node{}, Enabled: triBool(true, true), Focused: triBool(true, false), Checked: triBool(true, false), Selected: triBool(true, false), Protected: triBool(true, false)}
	for _, i := range members {
		b := displayBounds(c, &c.Nodes[i])
		if b == nil {
			n.Bounds = nil
			break
		}
		if n.Bounds == nil {
			n.Bounds = b
			continue
		}
		a := n.Bounds
		a.Left = min(a.Left, b.Left)
		a.Top = min(a.Top, b.Top)
		a.Right = max(a.Right, b.Right)
		a.Bottom = max(a.Bottom, b.Bottom)
	}
	return n
}

func matchDecorations(ctx context.Context, prev *Snapshot, c *device.Capture, units []unit, refs []string, idx *publicMatchIndex, budget *workBudget) {
	if len(idx.decorations) == 0 || len(idx.prevDecorations) == 0 || !budget.charge(uint64(len(idx.prevDecorations)+len(idx.decorations))) {
		return
	}
	old := map[decorationKey]string{}
	for ref, parent := range idx.prevDecorations {
		if ctx.Err() != nil {
			return
		}
		members := prev.DecorationSource[ref]
		if len(members) == 0 || prev.Capture == nil || members[0] < 0 || members[0] >= len(prev.Capture.Nodes) {
			continue
		}
		k := segmentKey(prev.Capture, members[0], parent)
		if _, seen := old[k]; seen {
			old[k] = ""
		} else {
			old[k] = ref
		}
	}
	current := map[decorationKey]int{}
	for _, i := range idx.decorations {
		if ctx.Err() != nil {
			return
		}
		parent := refs[nearestPublishedParent(c, units, i)]
		if parent == "" {
			continue
		}
		k := segmentKey(c, i, parent)
		if _, seen := current[k]; seen {
			current[k] = -1
		} else {
			current[k] = i
		}
	}
	for k, i := range current {
		if i >= 0 {
			refs[i] = old[k]
		}
	}
}
