package engine

import (
	"unicode"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	sparseMaxTextRunes   = 20
	sparseMaxInteractive = 4
)

// sparseStats summarizes the visible compact-tree content of one frame.
// textRunes and interactive are guaranteed to be exact totals only when
// isSparse is true; non-sparse trees may stop traversing early.
type sparseStats struct {
	textRunes   int
	interactive int
	isSparse    bool
}

// settleSparseGuard holds the immutable admission decision and previous-frame
// facts for sparse continuation during one settle run.
type settleSparseGuard struct {
	enabled           bool
	requireTransition bool
	prevSparse        bool
	prevInteractive   int
	prevForeground    device.Foreground
}

// sparseStatsOf computes whether a compact ReadTree is sparse
// (textRunes < sparseMaxTextRunes && interactive < sparseMaxInteractive).
// The synthetic root is skipped; context wrappers, chain placeholders and
// off-screen GeometryUnknown nodes are skipped without short-circuiting their
// children.
func sparseStatsOf(tree *protocol.ReadTree) sparseStats {
	if tree == nil || tree.Root == nil {
		return sparseStats{isSparse: true}
	}
	var stats sparseStats
	var walk func(node *protocol.ReadNode) bool
	walk = func(node *protocol.ReadNode) bool {
		if node == nil {
			return false
		}
		if !node.Context && !node.IsChain() && node.Bounds.Kind != protocol.GeometryUnknown {
			for _, seg := range node.Label {
				stats.textRunes += countNonSpaceRunes(seg)
				if stats.textRunes >= sparseMaxTextRunes {
					return true
				}
			}
			if node.Value != nil && !(node.Protected != nil && *node.Protected) {
				stats.textRunes += countNonSpaceRunes(*node.Value)
				if stats.textRunes >= sparseMaxTextRunes {
					return true
				}
			}
			if node.Hint != nil {
				stats.textRunes += countNonSpaceRunes(*node.Hint)
				if stats.textRunes >= sparseMaxTextRunes {
					return true
				}
			}
			if len(node.Actions) > 0 {
				stats.interactive++
				if stats.interactive >= sparseMaxInteractive {
					return true
				}
			}
		}
		for _, child := range node.Children {
			if walk(child) {
				return true
			}
		}
		return false
	}
	for _, child := range tree.Root.Children {
		if walk(child) {
			return stats
		}
	}
	stats.isSparse = stats.textRunes < sparseMaxTextRunes && stats.interactive < sparseMaxInteractive
	return stats
}

func countNonSpaceRunes(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// newSettleSparseGuard applies the closed phase whitelist and prepares the
// sparse continuation guard for one settle run.
func newSettleSparseGuard(phase string, policy SettlePolicy, prev *observationState,
	allowOpenSparse bool) settleSparseGuard {
	switch phase {
	case "open_app", "app.open":
		if allowOpenSparse && policy.SparseMaxWait > 0 {
			return settleSparseGuard{enabled: true}
		}
	case "act":
		if policy.SparseMaxWait > 0 && prev != nil && prev.Compact != nil {
			stats := sparseStatsOf(prev.Compact)
			return settleSparseGuard{
				enabled:           true,
				requireTransition: true,
				prevSparse:        stats.isSparse,
				prevInteractive:   stats.interactive,
				prevForeground:    prev.Foreground,
			}
		}
	}
	return settleSparseGuard{}
}

// sparseEligible reports whether frame should keep the settle run inside the
// bounded sparse continuation window.
func sparseEligible(guard settleSparseGuard, frame *sampleFrame) bool {
	if !guard.enabled || frame == nil || !frame.sparse {
		return false
	}
	if !guard.requireTransition {
		return true
	}
	if frame.capture.Foreground.State == device.ForegroundNone {
		return false
	}
	if !guard.prevSparse {
		return true
	}
	if !sameForeground(guard.prevForeground, frame.capture.Foreground) {
		return true
	}
	return guard.prevInteractive > 0 && frame.sparseInteractive == 0
}
