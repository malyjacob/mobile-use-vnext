package engine

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// This file is temporary instrumentation of the isolated experiment APK. It
// never reaches the shipped build; every value below is a bounded enum or
// number and no tree content, text, coordinate or response is logged.

var experimentLastGestureAt atomic.Int64

// experimentViewportReason and experimentAlignReason are closed enums of the
// locator and alignment failure points.
var experimentViewportReason string
var experimentAlignReason string
var experimentAlignDepth int
var experimentMarginReason string
var experimentLandingReason string
var experimentHitsReason string

// gestureExperimentVariant reads the fixed timing fixture encoded in a test
// operation ID. Production operation IDs never carry the prefix.
func gestureExperimentVariant(work *workState) string {
	if work == nil || work.SettleAction != settleActionGesture {
		return ""
	}
	suffix, found := strings.CutPrefix(work.OperationID, "Pgestexp-")
	if !found {
		return ""
	}
	variant, _, _ := strings.Cut(suffix, "-")
	return variant
}

func gestureExperimentStrict(variant string) bool {
	return strings.HasSuffix(variant, "s")
}

// gestureExperimentPolicy overlays the timing fixture selected by the test
// operation ID.
func gestureExperimentPolicy(work *workState, policy SettlePolicy) SettlePolicy {
	variant := gestureExperimentVariant(work)
	switch {
	case variant == "350s" || variant == "350p":
		policy.InitialDelay = 350 * time.Millisecond
		policy.MinDwell = 250 * time.Millisecond
	case strings.HasPrefix(variant, "425d"):
		raw := strings.TrimSuffix(strings.TrimPrefix(variant, "425d"), "s")
		raw = strings.TrimSuffix(raw, "p")
		dwell, err := strconv.Atoi(raw)
		if err == nil && dwell > 0 {
			policy.InitialDelay = 425 * time.Millisecond
			policy.MinDwell = time.Duration(dwell) * time.Millisecond
		}
	}
	return policy
}

func (e *Engine) logGestureExperimentFrame(work *workState, policy SettlePolicy,
	samples int, previous, current *sampleFrame) {
	if work == nil || work.gestureReturnedAt.IsZero() || current == nil {
		return
	}
	fields := []eventlog.Field{
		eventlog.Str("operation_id", work.OperationID),
		eventlog.Int("samples", samples),
		eventlog.Duration("at_ms", current.capture.CapturedAt.Sub(work.gestureReturnedAt)),
		eventlog.Duration("read_ms", current.readTook),
		eventlog.Duration("ms", current.took),
		eventlog.Duration("delay_ms", policy.InitialDelay),
		eventlog.Duration("dwell_ms", policy.MinDwell),
	}
	if previous != nil {
		fields = append(fields,
			eventlog.Bool("equal_hierarchy", previous.digest.hierarchy == current.digest.hierarchy),
			eventlog.Bool("equal_tree", previous.digest.tree == current.digest.tree),
			eventlog.Bool("equal_screen", previous.digest.screen == current.digest.screen))
	}
	e.log.Event(eventlog.Debug, "gesture.experiment.sample", fields...)
}

func (e *Engine) logGestureExperimentProof(clue *gestureSettleClue, facts gestureSettleFacts) {
	if facts.reason == "" {
		return
	}
	operationID := ""
	if clue != nil {
		operationID = clue.operationID
	}
	e.log.Event(eventlog.Debug, "gesture.experiment.proof",
		eventlog.Str("operation_id", operationID),
		eventlog.Str("reason", facts.reason),
		eventlog.Bool("stable", facts.ok),
		eventlog.Int("anchors", facts.anchors),
		eventlog.Int("moving", facts.moving),
		eventlog.Int("nodes", facts.nodes),
		eventlog.Int("units_a", facts.unitsA),
		eventlog.Int("units_b", facts.unitsB),
		eventlog.Int("units_c", facts.unitsC),
		eventlog.Int("gap_ab_ms", facts.gapABMS),
		eventlog.Int("gap_bc_ms", facts.gapBCMS),
		eventlog.Int("anchor_ab_min_px", facts.anchorABMin),
		eventlog.Int("anchor_ab_max_px", facts.anchorABMax),
		eventlog.Int("anchor_bc_min_px", facts.anchorBCMin),
		eventlog.Int("anchor_bc_max_px", facts.anchorBCMax),
		eventlog.Int("d_ab_min_px", facts.dABMin),
		eventlog.Int("d_ab_max_px", facts.dABMax),
		eventlog.Int("d_bc_min_px", facts.dBCMin),
		eventlog.Int("d_bc_max_px", facts.dBCMax),
		eventlog.Int("speed_ab_lo_px_s", int(facts.speedABLo)),
		eventlog.Int("speed_bc_lo_px_s", int(facts.speedBCLo)),
		eventlog.Int("drift_px", int(facts.drift)),
		eventlog.Int("margin_px", facts.margin),
		eventlog.Duration("proof_ms", facts.elapsed))
}

func rememberGestureExperimentC(capturedAt time.Time) {
	if !capturedAt.IsZero() {
		experimentLastGestureAt.Store(capturedAt.UnixNano())
	}
}

// logGestureExperimentRevalidation records the calibrated H window: from the
// proving C read start to the first live revalidation read of the next action.
func (e *Engine) logGestureExperimentRevalidation(work *workState) {
	if work == nil {
		return
	}
	last := experimentLastGestureAt.Load()
	if last == 0 {
		return
	}
	since := time.Since(time.Unix(0, last))
	if since <= 0 || since > 10*time.Second {
		return
	}
	e.log.Event(eventlog.Debug, "gesture.experiment.revalidate",
		eventlog.Str("operation_id", work.OperationID),
		eventlog.Duration("h_ms", since))
}
