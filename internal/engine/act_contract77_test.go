package engine

import (
	"bytes"
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func requireNoEventRefLeak(t *testing.T, events []map[string]any, refs ...string) {
	t.Helper()
	for _, ev := range events {
		for _, forbidden := range []string{"ref", "original_ref", "changed_ref", "recovered_ref", "blocking_refs"} {
			if _, exists := ev[forbidden]; exists {
				t.Fatalf("event leaked forbidden key %q: %v", forbidden, ev)
			}
		}
		for _, val := range ev {
			s, ok := val.(string)
			if !ok {
				continue
			}
			for _, ref := range refs {
				if ref != "" && s == ref {
					t.Fatalf("event leaked node ref %q: %v", ref, ev)
				}
			}
		}
	}
}

func TestActAutoRecoveryBufferedFailureLogging(t *testing.T) {
	t.Run("three_step_tap_failure_logs_chronological_warn_events", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var logged bytes.Buffer
			logger := eventlog.New(&logged, "instance-test")
			defer logger.Close()

			h := newHarnessWithLogger(t, false, logger)
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				return rebindIntegrationCard(display, false)
			}))
			start := h.startSession()
			card := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "购买")

			// Both fresh frames replace the card with a duplicate-ambiguous pair so
			// Attempt 1 rebind fails (target_ambiguous), Attempt 2 revalidate fails
			// (target_missing), and Attempt 2 rebind fails (target_ambiguous).
			ambiguousFresh := proposalCaptureStep(func(display device.Display) device.Capture {
				f := rebindIntegrationCard(display, true)
				dup := f.Nodes[1]
				dup.Children = nil
				dup.Bounds = device.Rect{Left: 90, Top: 1200, Right: 450, Bottom: 1380}
				dup.RawBounds = dup.Bounds
				actRebindTestAppend(&f, 0, dup)
				return f
			})
			h.device.scriptCaptures(ambiguousFresh, ambiguousFresh)

			result := h.actWith(t, "PthreeStepTap", h.tapRefRequest(t, start.Observation.ID, card.Ref))
			requireActRejectionDetails(t, result, "tap", card.Ref, targetChangedReasonTargetAmbiguous)
			proposalRequireNoDispatch(t, h)

			logger.Close()
			events := filterEngineEvents(parseEngineEvents(t, logged.String()), "act.auto_recovery")
			requireNoEventRefLeak(t, events, card.Ref)
			if len(events) != 3 {
				t.Fatalf("act.auto_recovery events = %d (%v), want 3 chronological Warn events", len(events), events)
			}
			wants := []map[string]any{
				{"level": "WARN", "strategy": protocol.AutoRecoveryContainerRebind, "attempt": 1, "outcome": "rejected", "reason": targetChangedReasonTargetAmbiguous},
				{"level": "WARN", "strategy": protocol.AutoRecoveryTransientRetry, "attempt": 2, "outcome": "rejected", "reason": targetChangedReasonTargetMissing},
				{"level": "WARN", "strategy": protocol.AutoRecoveryContainerRebind, "attempt": 2, "outcome": "rejected", "reason": targetChangedReasonTargetAmbiguous},
			}
			for i, want := range wants {
				if !hasEventFields(events[i], want) {
					t.Fatalf("events[%d] = %v, want fields %v", i, events[i], want)
				}
			}
		})
	})

	t.Run("scroll_rebind_three_step_failure_uses_scroll_rebind", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var logged bytes.Buffer
			logger := eventlog.New(&logged, "instance-test")
			defer logger.Close()

			h := newHarnessWithLogger(t, false, logger)
			page := func(resource string, ambig bool) captureStep {
				return proposalCaptureStep(func(display device.Display) device.Capture {
					bounds := device.Rect{Left: 100, Top: 300, Right: 980, Bottom: 900}
					capture := proposalPointScrollPage(display, bounds, false)
					capture.Nodes[1].ResourceID, capture.Nodes[1].ResourceSet = resource, true
					capture.Nodes[1].Text, capture.Nodes[1].TextSet = "Feed", true
					if ambig {
						dup := capture.Nodes[1]
						dup.Children = nil
						dup.Bounds = device.Rect{Left: 100, Top: 1050, Right: 980, Bottom: 1650}
						dup.RawBounds = dup.Bounds
						actRebindTestAppend(&capture, 0, dup)
					}
					return capture
				})
			}
			h.device.scriptCaptures(page("old_feed", false))
			start := h.startSession()
			target := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "Feed")
			h.device.scriptCaptures(page("new_feed", true), page("new_feed", true))

			result := h.actP(t, "PthreeStepScroll", start.Observation.ID, protocol.Operation{
				Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: target.Ref}, Direction: "down",
			})
			requireActRejectionDetails(t, result, "scroll", target.Ref, targetChangedReasonTargetAmbiguous)
			proposalRequireNoDispatch(t, h)

			logger.Close()
			events := filterEngineEvents(parseEngineEvents(t, logged.String()), "act.auto_recovery")
			requireNoEventRefLeak(t, events, target.Ref)
			if len(events) != 3 {
				t.Fatalf("scroll act.auto_recovery events = %d (%v), want 3", len(events), events)
			}
			wants := []map[string]any{
				{"level": "WARN", "strategy": protocol.AutoRecoveryScrollRebind, "attempt": 1, "outcome": "rejected", "reason": targetChangedReasonTargetAmbiguous},
				{"level": "WARN", "strategy": protocol.AutoRecoveryTransientRetry, "attempt": 2, "outcome": "rejected", "reason": targetChangedReasonTargetMissing},
				{"level": "WARN", "strategy": protocol.AutoRecoveryScrollRebind, "attempt": 2, "outcome": "rejected", "reason": targetChangedReasonTargetAmbiguous},
			}
			for i, want := range wants {
				if !hasEventFields(events[i], want) {
					t.Fatalf("scroll events[%d] = %v, want fields %v", i, events[i], want)
				}
			}
		})
	})

	t.Run("guard_exit_emits_no_empty_strategy_event", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var logged bytes.Buffer
			logger := eventlog.New(&logged, "instance-test")
			defer logger.Close()

			h := newHarnessWithLogger(t, false, logger)
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				return rebindIntegrationCard(display, false)
			}))
			start := h.startSession()
			card := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "购买")
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				capture := rebindIntegrationCard(display, true)
				capture.Display.Generation = "different_generation"
				return capture
			}))

			result := h.actWith(t, "PguardExit", h.tapRefRequest(t, start.Observation.ID, card.Ref))
			requireNotExecuted(t, result, protocol.CodeStopped)
			proposalRequireNoDispatch(t, h)

			logger.Close()
			events := filterEngineEvents(parseEngineEvents(t, logged.String()), "act.auto_recovery")
			if len(events) != 0 {
				t.Fatalf("guard exit emitted act.auto_recovery events: %v", events)
			}
		})
	})

	t.Run("continued_text_source_rejection_clears_auto_recovery_and_logs_text_rebind", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var logged bytes.Buffer
			logger := eventlog.New(&logged, "instance-test")
			defer logger.Close()

			h := newHarnessWithLogger(t, false, logger)
			page := func(fresh bool) captureStep {
				return proposalCaptureStep(func(display device.Display) device.Capture {
					bounds := device.Rect{Left: 110, Top: 680, Right: 500, Bottom: 790}
					panel := device.Rect{Left: 70, Top: 200, Right: 600, Bottom: 850}
					resource, source := "old_input", bindingSourceA
					if fresh {
						bounds = device.Rect{Left: 115, Top: 220, Right: 440, Bottom: 290}
						panel = device.Rect{Left: 100, Top: 205, Right: 450, Bottom: 375}
						resource, source = "fresh_input", bindingSourceB
					}
					parent := transparentNode(1, 0, 1, display.ID, panel, 2)
					parent.ResourceID, parent.ResourceSet = "com.example:id/editor_panel", true
					parent.HasWindowID, parent.WindowID = true, 7
					input := revalEditText(2, 1, 2, display.ID, bounds, "", "", resource, fresh)
					input.HasWindowID, input.WindowID, input.TextSource = true, 7, source
					capture := revalCapture(display, revalRoot(display.ID, 1), parent, input)
					if fresh {
						// Keep bindingSourceA uniquely valid on a different node (same
						// resource/presence, different parent & bounds) so
						// revalidateActTarget proceeds into text_rebind, then the
						// post-rebind check rejects tapFrame.raw != sourceEditor.
						otherBounds := device.Rect{Left: 100, Top: 1200, Right: 600, Bottom: 1300}
						other := revalEditText(0, 0, 0, display.ID, otherBounds, "", "", "old_input", true)
						other.HasWindowID, other.WindowID, other.TextSource = true, 7, bindingSourceA
						actRebindTestAppend(&capture, 0, other)
					}
					return capture
				})
			}
			h.device.scriptCaptures(page(false))
			start := h.startSession()
			editor := mustFindFirstNodeWithAction(t, currentTree(t, h.engine).Root, protocol.ActionText)
			h.device.scriptCaptures(page(true))

			writeOnly := false
			result := h.actWith(t, "PtextSourceReject", textFlowRequest(start.Observation.ID, editor.Ref, "abc", &writeOnly))
			requireActRejectionDetails(t, result, "text", editor.Ref, targetChangedReasonCapabilityChanged)
			if result.AutoRecovery != nil {
				t.Fatalf("continuedTextSource rejection retained AutoRecovery: %+v", result.AutoRecovery)
			}
			proposalRequireNoDispatch(t, h)

			logger.Close()
			events := filterEngineEvents(parseEngineEvents(t, logged.String()), "act.auto_recovery")
			requireNoEventRefLeak(t, events, editor.Ref)
			if len(events) != 1 ||
				!hasEventFields(events[0], map[string]any{
					"level":    "WARN",
					"strategy": protocol.AutoRecoveryTextRebind,
					"attempt":  1,
					"outcome":  "rejected",
					"reason":   targetChangedReasonCapabilityChanged,
				}) {
				t.Fatalf("continuedTextSource events = %v, want single text_rebind rejected/capability_changed Warn", events)
			}
		})
	})

	t.Run("attempt_two_success_emits_only_single_debug_proven_event", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var logged bytes.Buffer
			logger := eventlog.New(&logged, "instance-test")
			defer logger.Close()

			h := newHarnessWithLogger(t, false, logger)
			origStep := proposalCaptureStep(func(display device.Display) device.Capture {
				return rebindIntegrationCard(display, false)
			})
			h.device.scriptCaptures(origStep)
			start := h.startSession()
			card := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "购买")

			ambiguousFresh := proposalCaptureStep(func(display device.Display) device.Capture {
				f := rebindIntegrationCard(display, true)
				dup := f.Nodes[1]
				dup.Children = nil
				dup.Bounds = device.Rect{Left: 90, Top: 1200, Right: 450, Bottom: 1380}
				dup.RawBounds = dup.Bounds
				actRebindTestAppend(&f, 0, dup)
				return f
			})
			h.device.scriptCaptures(ambiguousFresh, origStep, origStep)

			began := time.Now()
			result := h.actWith(t, "Pattempt2OK", h.tapRefRequest(t, start.Observation.ID, card.Ref))
			proposalRequireExecuted(t, result)
			if time.Since(began) < actRevalidateRetryDelay {
				t.Fatalf("expected transient retry delay before Attempt 2 success")
			}

			logger.Close()
			events := filterEngineEvents(parseEngineEvents(t, logged.String()), "act.auto_recovery")
			requireNoEventRefLeak(t, events, card.Ref)
			if len(events) != 1 {
				t.Fatalf("Attempt 2 success events = %d (%v), want exactly 1 Debug(proven)", len(events), events)
			}
			if !hasEventFields(events[0], map[string]any{
				"level":    "DEBUG",
				"strategy": protocol.AutoRecoveryTransientRetry,
				"attempt":  2,
				"outcome":  "proven",
			}) {
				t.Fatalf("Attempt 2 success event = %v", events[0])
			}
		})
	})
}

func TestCoordinateScrollPointChangedSkipsBlockingRefs(t *testing.T) {
	h := newHarness(t)
	windowStep := func(sheet bool) captureStep {
		return proposalCaptureStep(func(d device.Display) device.Capture {
			bounds := device.Rect{Left: 100, Top: 300, Right: 980, Bottom: 1500}
			c := proposalPointScrollPage(d, bounds, false)
			c.WindowListKnown = true
			c.Windows = []device.WindowFact{{ID: 7, Layer: 1, Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true}}
			for i := range c.Nodes {
				c.Nodes[i].HasWindowID, c.Nodes[i].WindowID = true, 7
			}
			if sheet {
				overlay := revalButton(0, 0, 0, d.ID, device.Rect{Left: 100, Top: 300, Right: 980, Bottom: 1500}, "sheet", "", "sheet")
				overlay.HasWindowID, overlay.WindowID = true, 8
				c.Nodes[1].WindowID = 8
				c.Windows = append(c.Windows, device.WindowFact{ID: 8, Layer: 2, Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true})
				actRebindTestAppend(&c, 0, overlay)
			}
			return c
		})
	}
	h.device.scriptCaptures(windowStep(false))
	start := h.startSession()
	h.device.scriptCaptures(windowStep(true), windowStep(true))
	result := h.actP(t, "PcoordScrollPoint", start.Observation.ID, protocol.Operation{
		Type: "scroll", Target: &protocol.Target{X: 540, Y: 900}, Direction: "down",
	})
	requireActRejectionDetails(t, result, "scroll", "", targetChangedReasonPointChanged)
	if _, exists := result.Error.Details["blocking_refs"]; exists {
		t.Fatalf("coordinate scroll point_changed unexpectedly populated blocking_refs: %#v", result.Error.Details)
	}
	proposalRequireNoDispatch(t, h)
}

func TestScrollLegacyContainerRejectedAndKeepsObservationReady(t *testing.T) {
	_, apiErr := protocol.DecodeAct([]byte(`{"reference":"O1","kind":"scroll","container":{"ref":"n1"},"direction":"down"}`))
	if apiErr == nil || apiErr.HTTPStatus != 422 || apiErr.Code != protocol.CodeInvalidRequest || apiErr.Details["reason"] != "unknown_field" {
		t.Fatalf("legacy scroll container error = %+v, want 422 invalid_request unknown_field", apiErr)
	}
	h := newHarness(t)
	start := h.startSession()
	req, apiErr := protocol.DecodeAct([]byte(`{"reference":"` + start.Observation.ID + `","kind":"scroll","container":{"ref":"n1"},"direction":"down"}`))
	if apiErr == nil || req != nil || apiErr.Details["reason"] != "unknown_field" {
		t.Fatalf("expected DecodeAct rejection before claim: req=%+v err=%+v", req, apiErr)
	}
	if status := observationStatus(h, start.Observation.ID); status != ObservationReady {
		t.Fatalf("observation status = %q, want ready", status)
	}
	_ = context.Background()
}

func TestSnapStrictTargetChangedUntouched(t *testing.T) {
	changed := snapChanged()
	if changed == nil || changed.HTTPStatus != 409 || changed.Code != protocol.CodeTargetChanged {
		t.Fatalf("snapChanged = %+v", changed)
	}
	if len(changed.Details) != 0 {
		t.Fatalf("snapChanged details = %#v, want empty", changed.Details)
	}
	const want = "截图目标已变化且未返回新 O；请先 observe 刷新并重新定位，勿沿用旧 ref 或用普通截图代替定位"
	if changed.Message != want {
		t.Fatalf("snapChanged message = %q, want %q", changed.Message, want)
	}
}
