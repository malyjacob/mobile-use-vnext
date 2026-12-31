package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

var (
	twoTierBounds      = device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	twoTierGhostBounds = device.Rect{Left: 100, Top: 900, Right: 900, Bottom: 1000}
)

func twoTierPage(source, focused, ghostFocused bool, text string) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		root := revalRoot(d.ID, 1)
		node := revalEditText(1, 0, 1, d.ID, twoTierBounds, text, "editor", "editor_box", focused)
		if source {
			node.TextSource, node.HasWindowID, node.WindowID =
				"12345678-abcd-4321-8765-123456789abc:1", true, 7
		}
		nodes := []device.RawNode{root, node}
		if ghostFocused {
			ghost := revalEditText(2, 0, 1, d.ID, twoTierGhostBounds, "", "ghost", "ghost_box", true)
			if source {
				ghost.TextSource, ghost.HasWindowID, ghost.WindowID =
					"12345678-abcd-4321-8765-123456789abd:2", true, 7
			}
			nodes[0].Children = []int{1, 2}
			nodes = append(nodes, ghost)
		}
		return revalCapture(d, nodes...)
	})
}

func newTwoTierHarness(t *testing.T, initial captureStep) (*harness, *textEvDevice, string, string) {
	t.Helper()
	h, rec := newRevalHarness(t)
	dev := &textEvDevice{revalDevice: rec}
	h.engine.dev = dev
	h.device.scriptCaptures(initial)
	start := h.startSession()
	input := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
	if input == nil {
		t.Fatal("two-tier fixture input not found")
	}
	return h, dev, start.Observation.ID, input.Ref
}

func fastTextDeliverySettle(h *harness) {
	fast := SettlePolicy{
		Enabled: true, MinSamples: 2, MaxSamples: 2,
		MinDwell: time.Millisecond, MaxBudget: 60 * time.Millisecond, InitialDelay: time.Millisecond,
	}
	h.engine.cfg.Settle.Act = fast
	h.engine.cfg.Settle.ActTextWrite = fast
}

func coordinateTextRequest(obsRef string, x, y int, text string) *protocol.ActRequest {
	return &protocol.ActRequest{
		Reference: obsRef,
		Operation: protocol.Operation{
			Type: "text", Target: &protocol.Target{X: x, Y: y}, Text: text,
		},
	}
}

func TestReadbackMatchesAndClassification(t *testing.T) {
	empty, placeholder := "", "占位"
	if readbackMatches("", &empty, false, false) {
		t.Fatal("rejected empty readback must never match")
	}
	if !readbackMatches("", &empty, false, true) {
		t.Fatal("accepted exact empty readback must match")
	}
	if readbackMatches("", nil, true, true) {
		t.Fatal("nil value matched")
	}
	if !readbackMatches("", &placeholder, true, true) {
		t.Fatal("accepted empty write must trust hintMatchesText")
	}
	if readbackMatches("搜索", &placeholder, true, true) {
		t.Fatal("non-empty expectation trusted hintMatchesText")
	}
	if readbackMatches("", &placeholder, true, false) {
		t.Fatal("rejected write trusted hintMatchesText")
	}
	cases := []struct {
		expected, actual, reason string
		expectedLen, actualLen   int
	}{
		{"", "x", textMismatchClearedNonEmpty, 0, 1},
		{"a\nb", "a b", textMismatchWhitespace, 3, 3},
		{"hello", "hi", textMismatchLengthChanged, 5, 2},
		{"abc", "abd", textMismatchContentChanged, 3, 3},
		{"😀", "😁", textMismatchContentChanged, 1, 1},
	}
	for _, tc := range cases {
		reason, expectedLen, actualLen := classifyReadbackMismatch(tc.expected, tc.actual)
		if reason != tc.reason || expectedLen != tc.expectedLen || actualLen != tc.actualLen {
			t.Fatalf("classify(%q,%q) = %s/%d/%d, want %s/%d/%d",
				tc.expected, tc.actual, reason, expectedLen, actualLen,
				tc.reason, tc.expectedLen, tc.actualLen)
		}
	}
}

func TestTextTwoTierMismatchMatrix(t *testing.T) {
	cases := []struct {
		name, expected, actual, reason string
		expectedLen, actualLen         int
	}{
		{"cleared_non_empty", "", "x", textMismatchClearedNonEmpty, 0, 1},
		{"whitespace_normalized", "a\nb", "a b", textMismatchWhitespace, 3, 3},
		{"length_changed", "hello", "hel", textMismatchLengthChanged, 5, 3},
		{"content_changed", "abc", "abd", textMismatchContentChanged, 3, 3},
	}
	for _, tc := range cases {
		for _, autoSubmit := range []bool{false, true} {
			label := tc.name + ":write_only"
			if autoSubmit {
				label = tc.name + ":auto"
			}
			runWithVirtualTime(t, label, func(t *testing.T) {
				h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
				fastTextDeliverySettle(h)
				h.device.scriptCaptures(twoTierPage(true, true, false, tc.actual))
				actual := tc.actual
				dev.setSteps = []textSetStep{{result: device.TextResult{
					CandidateCount: 1, Value: &actual, Issued: true, Accepted: true,
					Focused: true, Receipt: device.DispatchTerminated,
				}}}
				dev.getSteps = []textGetStep{
					textVerifyRead(tc.actual), textVerifyRead(tc.actual), textVerifyRead(tc.actual),
				}
				wantGet := 3
				wantKey := 0
				if autoSubmit {
					submitRead := textVerifyRead(tc.actual)
					submitRead.result.Focused = true
					dev.getSteps = append(dev.getSteps, submitRead)
					wantGet = 4
					wantKey = 1
				}
				auto := autoSubmit
				opID := "PtwoTierMismatchWrite"
				if autoSubmit {
					opID = "PtwoTierMismatchAuto"
				}
				result := h.actWith(t, opID, textFlowRequest(obsRef, ref, tc.expected, &auto))
				if len(result.Warnings) != 1 {
					t.Fatalf("warnings = %+v, want one mismatch warning", result.Warnings)
				}
				w := result.Warnings[0]
				if w.Code != "text_readback_mismatch" || w.Stage != "verify" || w.Reason != tc.reason ||
					w.ExpectedLen == nil || *w.ExpectedLen != tc.expectedLen ||
					w.ActualLen == nil || *w.ActualLen != tc.actualLen || len(w.Refs) != 0 {
					t.Fatalf("warning = %+v", w)
				}
				if result.Outcome != OutcomeExecuted || result.Error != nil {
					t.Fatalf("outcome=%q error=%+v, want executed", result.Outcome, result.Error)
				}
				if autoSubmit {
					requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
				} else if result.TextInput != nil {
					t.Fatalf("write-only text_input = %+v, want omitted", result.TextInput)
				}
				if result.Observation == nil || result.Observation.Status != "complete" || result.Observation.ID == "" {
					t.Fatalf("observation = %+v, want ready fresh O", result.Observation)
				}
				tap, set, get, key := dev.counts()
				if tap != 0 || set != 1 || get != wantGet || key != wantKey {
					t.Fatalf("primitive calls tap=%d set=%d get=%d key=%d, want 0/1/%d/%d", tap, set, get, key, wantGet, wantKey)
				}
			})
		}
	}
}

func TestTextTwoTierUnavailableMatrix(t *testing.T) {
	cases := []struct {
		name, reason string
		get          []textGetStep
		getCalls     int
	}{
		{
			name: "node_stale", reason: textUnavailableNodeStale,
			get: []textGetStep{{result: device.TextResult{CandidateCount: 0}}}, getCalls: 1,
		},
		{
			name: "readback_failed", reason: textUnavailableReadbackFailed,
			get: []textGetStep{
				{result: device.TextResult{CandidateCount: 1}},
				{result: device.TextResult{CandidateCount: 1}},
				{result: device.TextResult{CandidateCount: 1}},
			},
			getCalls: 3,
		},
	}
	for _, tc := range cases {
		for _, autoSubmit := range []bool{false, true} {
			label := tc.name + ":write_only"
			if autoSubmit {
				label = tc.name + ":auto"
			}
			runWithVirtualTime(t, label, func(t *testing.T) {
				h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
				fastTextDeliverySettle(h)
				h.device.scriptCaptures(twoTierPage(true, true, false, ""))
				dev.setSteps = []textSetStep{{result: device.TextResult{
					CandidateCount: 1, Value: nil, Issued: true, Accepted: true,
					Receipt: device.DispatchTerminated,
				}}}
				dev.getSteps = append([]textGetStep(nil), tc.get...)
				wantGet := tc.getCalls
				wantKey := 0
				if autoSubmit {
					if tc.reason == textUnavailableNodeStale {
						dev.getSteps = append(dev.getSteps, textGetStep{result: device.TextResult{CandidateCount: 0}})
					} else {
						dev.getSteps = append(dev.getSteps, textGetStep{result: device.TextResult{CandidateCount: 1, Focused: true}})
						wantKey = 1
					}
					wantGet++
				}
				auto := autoSubmit
				opID := "PtwoTierUnavailableWrite"
				if autoSubmit {
					opID = "PtwoTierUnavailableAuto"
				}
				result := h.actWith(t, opID, textFlowRequest(obsRef, ref, "new", &auto))
				if len(result.Warnings) != 1 {
					t.Fatalf("warnings = %+v, want one unavailable warning", result.Warnings)
				}
				w := result.Warnings[0]
				if w.Code != "text_readback_unavailable" || w.Stage != "verify" || w.Reason != tc.reason ||
					w.ExpectedLen != nil || w.ActualLen != nil || len(w.Refs) != 0 {
					t.Fatalf("warning = %+v", w)
				}
				if autoSubmit && tc.reason == textUnavailableNodeStale {
					if result.Outcome != OutcomePartial || result.Error == nil ||
						result.Error.Code != protocol.CodeTextSubmitNotExecuted {
						t.Fatalf("auto node_stale outcome=%q error=%+v, want partial", result.Outcome, result.Error)
					}
					details := textDetailsOf(t, result)
					requireTextDetail(t, details, "stage", "submit")
					requireTextDetail(t, details, "reason", "submit_target_unconfirmed")
					requireControlledMessage(t, result.Error.Message, slimMsgTextSubmitNotExecuted,
						"new", opID, "agent")
					requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputNotExecuted)
					if result.Observation == nil {
						t.Fatalf("partial observation=%t recovery=%+v", result.Observation != nil, result.Recovery)
					}
					requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextSubmitNotExec)
				} else {
					if result.Outcome != OutcomeExecuted || result.Error != nil {
						t.Fatalf("outcome=%q error=%+v, want executed", result.Outcome, result.Error)
					}
					if autoSubmit {
						requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
					}
					if result.Observation == nil || result.Observation.Status != "complete" {
						t.Fatalf("observation = %+v", result.Observation)
					}
				}
				tap, set, get, key := dev.counts()
				if tap != 0 || set != 1 || get != wantGet || key != wantKey {
					t.Fatalf("primitive calls tap=%d set=%d get=%d key=%d, want 0/1/%d/%d",
						tap, set, get, key, wantGet, wantKey)
				}
			})
		}
	}
}

func TestTextTwoTierAcceptedFalseStaysUncertain(t *testing.T) {
	for _, autoSubmit := range []bool{false, true} {
		label := "write_only"
		if autoSubmit {
			label = "auto"
		}
		runWithVirtualTime(t, label, func(t *testing.T) {
			h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(twoTierPage(true, true, false, "other"))
			other := "other"
			dev.setSteps = []textSetStep{{result: device.TextResult{
				CandidateCount: 1, Value: &other, Issued: true, Accepted: false,
				Receipt: device.DispatchTerminated,
			}}}
			dev.getSteps = []textGetStep{
				textVerifyRead("other"), textVerifyRead("other"), textVerifyRead("other"),
			}
			auto := autoSubmit
			opID := "PtwoTierRejectedWrite"
			if autoSubmit {
				opID = "PtwoTierRejectedAuto"
			}
			result := h.actWith(t, opID, textFlowRequest(obsRef, ref, "new", &auto))
			if result.Outcome != OutcomeUncertain || result.Error == nil ||
				result.Error.Code != protocol.CodeTextResultUnknown {
				t.Fatalf("outcome=%q error=%+v, want uncertain", result.Outcome, result.Error)
			}
			details := textDetailsOf(t, result)
			requireTextDetail(t, details, "stage", "write")
			requireTextDetail(t, details, "reason", "write_rejected")
			requireTextDetail(t, details, "candidate_count", 1)
			requireControlledMessage(t, result.Error.Message, textWriteRejectedMessage,
				"new", "other", opID, "agent")
			if result.Observation == nil || result.Observation.Status != "complete" ||
				len(result.Warnings) != 0 {
				t.Fatalf("observation=%+v recovery=%+v warnings=%+v", result.Observation, result.Recovery, result.Warnings)
			}
			requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextResultUncertain)
			if autoSubmit {
				requireTextInput(t, result, protocol.TextInputUncertain, protocol.TextInputNotExecuted)
			} else if result.TextInput != nil {
				t.Fatalf("write-only text_input = %+v, want omitted", result.TextInput)
			}
			tap, set, get, key := dev.counts()
			if tap != 0 || set != 1 || get != 0 || key != 0 {
				t.Fatalf("primitive calls tap=%d set=%d get=%d key=%d, want 0/1/0/0", tap, set, get, key)
			}
		})
	}
}

func TestTextHintClearTrustRules(t *testing.T) {
	runWithVirtualTime(t, "clear_hint_accepted_is_executed", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "hello"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, ""))
		placeholder := "占位"
		dev.setSteps = []textSetStep{{result: device.TextResult{
			CandidateCount: 1, Value: &placeholder, Issued: true, Accepted: true,
			HintMatchesText: true, Focused: true, Receipt: device.DispatchTerminated,
		}}}
		auto := false
		result := h.actWith(t, "PhintClear", textFlowRequest(obsRef, ref, "", &auto))
		if result.Outcome != OutcomeExecuted || result.Error != nil || len(result.Warnings) != 0 {
			t.Fatalf("outcome=%q error=%+v warnings=%+v", result.Outcome, result.Error, result.Warnings)
		}
		tap, set, get, key := dev.counts()
		if tap != 0 || set != 1 || get != 0 || key != 0 {
			t.Fatalf("primitive calls tap=%d set=%d get=%d key=%d, want 0/1/0/0", tap, set, get, key)
		}
	})

	runWithVirtualTime(t, "nonempty_hint_not_trusted", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, "搜索提示"))
		placeholder := "搜索提示"
		dev.setSteps = []textSetStep{{result: device.TextResult{
			CandidateCount: 1, Value: &placeholder, Issued: true, Accepted: true,
			HintMatchesText: true, Focused: true, Receipt: device.DispatchTerminated,
		}}}
		read := device.TextResult{CandidateCount: 1, Value: &placeholder, HintMatchesText: true}
		dev.getSteps = []textGetStep{{result: read}, {result: read}, {result: read}}
		auto := false
		result := h.actWith(t, "PhintNonEmpty", textFlowRequest(obsRef, ref, "搜索", &auto))
		if result.Outcome != OutcomeExecuted || len(result.Warnings) != 1 {
			t.Fatalf("outcome=%q warnings=%+v", result.Outcome, result.Warnings)
		}
		w := result.Warnings[0]
		if w.Code != "text_readback_mismatch" || w.Reason != textMismatchLengthChanged ||
			w.ExpectedLen == nil || *w.ExpectedLen != 2 || w.ActualLen == nil || *w.ActualLen != 4 {
			t.Fatalf("warning = %+v", w)
		}
	})

	runWithVirtualTime(t, "rejected_clear_hint_not_trusted", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, "占位"))
		placeholder := "占位"
		dev.setSteps = []textSetStep{{result: device.TextResult{
			CandidateCount: 1, Value: &placeholder, Issued: true, Accepted: false,
			HintMatchesText: true, Focused: true, Receipt: device.DispatchTerminated,
		}}}
		read := device.TextResult{CandidateCount: 1, Value: &placeholder, HintMatchesText: true}
		dev.getSteps = []textGetStep{{result: read}, {result: read}, {result: read}}
		auto := false
		result := h.actWith(t, "PhintRejected", textFlowRequest(obsRef, ref, "", &auto))
		if result.Outcome != OutcomeUncertain || result.Error == nil ||
			result.Error.Code != protocol.CodeTextResultUnknown || len(result.Warnings) != 0 ||
			result.Observation == nil {
			t.Fatalf("outcome=%q error=%+v warnings=%+v obs=%+v recovery=%+v",
				result.Outcome, result.Error, result.Warnings, result.Observation, result.Recovery)
		}
		requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextResultUncertain)
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", "write")
		requireTextDetail(t, details, "reason", "write_rejected")
		requireTextDetail(t, details, "candidate_count", 1)
		if _, _, get, key := dev.counts(); get != 0 || key != 0 {
			t.Fatalf("get=%d key=%d, want 0/0", get, key)
		}
	})

	runWithVirtualTime(t, "cleared_blur_stays_executed", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "draft"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, ""))
		empty := ""
		dev.setSteps = []textSetStep{{result: device.TextResult{
			CandidateCount: 1, Value: &empty, Issued: true, Accepted: true,
			Focused: false, Receipt: device.DispatchTerminated,
		}}}
		auto := false
		result := h.actWith(t, "PhintBlur", textFlowRequest(obsRef, ref, "", &auto))
		if result.Outcome != OutcomeExecuted || len(result.Warnings) != 0 {
			t.Fatalf("outcome=%q warnings=%+v", result.Outcome, result.Warnings)
		}
	})
}

func TestTextFocusConflictWarningRefs(t *testing.T) {
	runWithVirtualTime(t, "mapped_ghost", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, true, "old"))
		fastTextDeliverySettle(h)
		ghost := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "ghost").Ref
		h.device.scriptCaptures(twoTierPage(true, true, true, "hello"))
		dev.setSteps = []textSetStep{{result: exactText("hello")}}
		auto := false
		result := h.actWith(t, "PfocusClash", textFlowRequest(obsRef, ref, "hello", &auto))
		if result.Outcome != OutcomeExecuted || result.Error != nil {
			t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
		}
		if len(result.Warnings) != 1 {
			t.Fatalf("warnings = %+v", result.Warnings)
		}
		w := result.Warnings[0]
		if w.Code != "text_focus_conflict" || w.Stage != "focus" || w.Reason != "multiple_focused_editors" ||
			len(w.Refs) != 1 || w.Refs[0] != ghost {
			t.Fatalf("warning = %+v, want refs=[%s]", w, ghost)
		}
	})

	runWithVirtualTime(t, "unmapped_ghost_omits_refs", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, true, "hello"))
		dev.setSteps = []textSetStep{{result: exactText("hello")}}
		auto := false
		result := h.actWith(t, "PfocusClashUnmapped", textFlowRequest(obsRef, ref, "hello", &auto))
		if result.Outcome != OutcomeExecuted || len(result.Warnings) != 1 {
			t.Fatalf("outcome=%q warnings=%+v", result.Outcome, result.Warnings)
		}
		w := result.Warnings[0]
		if w.Code != "text_focus_conflict" || w.Stage != "focus" || w.Reason != "multiple_focused_editors" ||
			len(w.Refs) != 0 {
			t.Fatalf("warning = %+v, want no refs", w)
		}
	})
}

func TestTextAutoSubmitEnterFocusConflictAndSourceGates(t *testing.T) {
	runWithVirtualTime(t, "dual_focus_enter_blocked_as_partial", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, true, "old"))
		fastTextDeliverySettle(h)
		ghost := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "ghost").Ref
		h.device.scriptCaptures(twoTierPage(true, true, true, "hello"))
		dev.setSteps = []textSetStep{{result: exactText("hello")}}
		value := "hello"
		dev.getSteps = []textGetStep{{result: device.TextResult{
			CandidateCount: 1, Value: &value, Focused: true,
		}}}
		auto := true
		result := h.actWith(t, "PenterClash", textFlowRequest(obsRef, ref, "hello", &auto))
		if result.Outcome != OutcomePartial || result.Error == nil ||
			result.Error.Code != protocol.CodeTextSubmitNotExecuted {
			t.Fatalf("outcome=%q error=%+v, want partial", result.Outcome, result.Error)
		}
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", "submit")
		requireTextDetail(t, details, "reason", "submit_context_unconfirmed")
		requireControlledMessage(t, result.Error.Message, slimMsgTextSubmitNotExecuted,
			"hello", "PenterClash", "agent")
		requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputNotExecuted)
		if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_focus_conflict" ||
			len(result.Warnings[0].Refs) != 1 || result.Warnings[0].Refs[0] != ghost {
			t.Fatalf("warnings = %+v", result.Warnings)
		}
		if result.Observation == nil || result.Observation.Status != "complete" {
			t.Fatalf("observation=%+v recovery=%+v", result.Observation, result.Recovery)
		}
		requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextSubmitNotExec)
		tap, set, _, key := dev.counts()
		if tap != 0 || set != 1 || key != 0 {
			t.Fatalf("tap=%d set=%d key=%d, want 0/1/0", tap, set, key)
		}
	})

	runWithVirtualTime(t, "lost_focus_enter_blocked_as_partial", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, "hello"))
		dev.setSteps = []textSetStep{{result: exactText("hello")}}
		value := "hello"
		dev.getSteps = []textGetStep{{result: device.TextResult{
			CandidateCount: 1, Value: &value, Focused: false,
		}}}
		auto := true
		result := h.actWith(t, "PenterBlur", textFlowRequest(obsRef, ref, "hello", &auto))
		if result.Outcome != OutcomePartial || result.Error == nil ||
			result.Error.Code != protocol.CodeTextSubmitNotExecuted {
			t.Fatalf("outcome=%q error=%+v, want partial", result.Outcome, result.Error)
		}
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", "submit")
		requireTextDetail(t, details, "reason", "submit_target_unconfirmed")
		requireControlledMessage(t, result.Error.Message, slimMsgTextSubmitNotExecuted,
			"hello", "PenterBlur", "agent")
		tap, set, get, key := dev.counts()
		if tap != 0 || set != 1 || get != 1 || key != 0 {
			t.Fatalf("tap=%d set=%d get=%d key=%d, want 0/1/1/0", tap, set, get, key)
		}
	})

	runWithVirtualTime(t, "source_candidate_zero_never_rebinds", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, "hello"))
		dev.setSteps = []textSetStep{{result: exactText("hello")}}
		dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 0}}}
		auto := true
		result := h.actWith(t, "PenterStale", textFlowRequest(obsRef, ref, "hello", &auto))
		if result.Outcome != OutcomePartial || result.Error == nil ||
			result.Error.Code != protocol.CodeTextSubmitNotExecuted {
			t.Fatalf("outcome=%q error=%+v, want partial", result.Outcome, result.Error)
		}
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", "submit")
		requireTextDetail(t, details, "reason", "submit_target_unconfirmed")
		requireControlledMessage(t, result.Error.Message, slimMsgTextSubmitNotExecuted,
			"hello", "PenterStale", "agent")
		_, set, get, key := dev.counts()
		if set != 1 || get != 1 || key != 0 {
			t.Fatalf("set=%d get=%d key=%d, want 1/1/0", set, get, key)
		}
	})
}

func TestTextFocusUnconfirmedDeliveryAndReplay(t *testing.T) {
	setFocusPollDelays(t, time.Millisecond, time.Millisecond)
	h, dev, obsRef, _ := newTwoTierHarness(t, twoTierPage(true, false, false, "old"))
	fastTextDeliverySettle(h)
	h.device.scriptCaptures(
		twoTierPage(true, false, false, "old"),
		twoTierPage(true, false, false, "old"),
		twoTierPage(true, false, false, "old"),
		twoTierPage(true, false, false, "old"),
		twoTierPage(true, true, false, "new"),
	)
	req := coordinateTextRequest(obsRef, 500, 350, "hello")
	result := h.actWith(t, "PfocusDelivered", req)
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeTextTargetUnknown || result.HTTPStatus != 0 {
		t.Fatalf("outcome=%q error=%+v http=%d", result.Outcome, result.Error, result.HTTPStatus)
	}
	requireControlledMessage(t, result.Error.Message, slimMsgTextTargetFocusUnconfirmed,
		"hello", "old", "new", "PfocusDelivered", "agent")
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "focus")
	requireTextDetail(t, details, "reason", "focus_unconfirmed")
	requireTextDispatch(t, details, "dispatched", "not_attempted", "not_attempted")
	if result.Observation == nil || result.Observation.Status != "complete" ||
		result.Observation.ID == "" || result.Observation.ID == obsRef {
		t.Fatalf("focus delivery observation = %+v", result.Observation)
	}
	requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextFocusUnconfirmed)
	if result.TextInput != nil || len(result.Warnings) != 0 {
		t.Fatalf("text_input=%+v warnings=%+v, want omitted", result.TextInput, result.Warnings)
	}
	tap, set, _, key := dev.counts()
	if tap != 1 || set != 0 || key != 0 {
		t.Fatalf("tap=%d set=%d key=%d, want 1/0/0", tap, set, key)
	}

	status, apiErr := h.engine.Status("agent", result.OperationID)
	if apiErr != nil || status == nil {
		t.Fatalf("status(P) = %+v err=%+v", status, apiErr)
	}
	if status.Observation != nil {
		t.Fatalf("status(P) observation = %+v, want omitted", status.Observation)
	}
	requireRecoveryAction(t, status, protocol.RecoveryActionCheck, msgActTextFocusUnconfirmed)

	duplicate, apiErr := h.engine.Act(context.Background(), "agent", result.OperationID, req)
	if apiErr != nil || duplicate == nil {
		t.Fatalf("duplicate P = %+v err=%+v", duplicate, apiErr)
	}
	if duplicate.Observation != nil {
		t.Fatalf("duplicate P observation = %+v, want omitted", duplicate.Observation)
	}
	requireRecoveryAction(t, duplicate, protocol.RecoveryActionCheck, msgActTextFocusUnconfirmed)
}

func TestTextFocusUnconfirmedDeliveryFailureDropsPlaceholder(t *testing.T) {
	setFocusPollDelays(t, time.Millisecond, time.Millisecond)
	h, dev, obsRef, _ := newTwoTierHarness(t, twoTierPage(true, false, false, "old"))
	fastTextDeliverySettle(h)
	h.device.scriptCaptures(twoTierPage(true, false, false, "old"), failingCapture())
	req := coordinateTextRequest(obsRef, 500, 350, "hello")
	result := h.actWith(t, "PfocusFailed", req)
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeTextTargetUnknown {
		t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
	}
	requireControlledMessage(t, result.Error.Message, slimMsgTextTargetFocusUnconfirmed,
		"hello", "old", "PfocusFailed", "agent")
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "focus")
	requireTextDetail(t, details, "reason", "focus_unconfirmed")
	requireTextDispatch(t, details, "dispatched", "not_attempted", "not_attempted")
	if result.Observation != nil {
		t.Fatalf("failed focus delivery returned observation = %+v", result.Observation)
	}
	requireRecoveryCall(t, result, protocol.RecoveryCallObserve(h.engine.session.Origin), msgActTextFocusUnconfirmed)
	tap, set, _, key := dev.counts()
	if tap != 1 || set != 0 || key != 0 {
		t.Fatalf("tap=%d set=%d key=%d, want 1/0/0", tap, set, key)
	}
}

func TestTextFocusUnknownReceiptDelivers(t *testing.T) {
	h, dev, obsRef, _ := newTwoTierHarness(t, twoTierPage(true, false, false, "old"))
	fastTextDeliverySettle(h)
	h.device.scriptCaptures(twoTierPage(true, false, false, "old"))
	unknown := device.DispatchUnknown
	dev.tapReceipt = &unknown
	before := h.device.captureCount()
	req := coordinateTextRequest(obsRef, 500, 350, "hello")
	result := h.actWith(t, "PfocusUnknown", req)
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeActionUnknown {
		t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
	}
	requireControlledMessage(t, result.Error.Message, slimMsgActionFocusUnconfirmed,
		"hello", "old", "PfocusUnknown", "agent")
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "focus")
	requireTextDetail(t, details, "reason", "focus_unconfirmed")
	requireTextDispatch(t, details, "unknown", "not_attempted", "not_attempted")
	if !deliveredReadyObservation(result.Observation) || len(result.Warnings) == 0 || result.Warnings[len(result.Warnings)-1].Code != "action_completion_unknown" {
		t.Fatalf("missing uncertain delivery: warnings=%v recovery=%v", result.Warnings, result.Recovery)
	}
	requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextFocusUnconfirmed)
	if got := h.device.captureCount() - before; got < 4 {
		t.Fatalf("captures=%d", got)
	}
}

type blockingTextReadDevice struct {
	*textEvDevice
	failAfter int
	calls     int
}

func (d *blockingTextReadDevice) GetTextOnDisplay(ctx context.Context, target device.TextTarget) (device.TextResult, error) {
	d.calls++
	if d.failAfter > 0 && d.calls > d.failAfter {
		return device.TextResult{CandidateCount: 1, Focused: true}, nil
	}
	<-ctx.Done()
	return device.TextResult{}, ctx.Err()
}

func TestTextVerifyReadbackTimeoutBothTiers(t *testing.T) {
	for _, autoSubmit := range []bool{false, true} {
		label := "write_only"
		if autoSubmit {
			label = "auto"
		}
		t.Run(label, func(t *testing.T) {
			h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(twoTierPage(true, true, false, ""))
			blocker := &blockingTextReadDevice{textEvDevice: dev}
			if autoSubmit {
				// Verify hits readback_timeout on its 1000ms readCtx deadline, then the
				// submit-stage liveness/focus read returns alive+focused immediately.
				blocker.failAfter = 1
			}
			h.engine.dev = blocker
			dev.setSteps = []textSetStep{{result: device.TextResult{
				CandidateCount: 1, Value: nil, Issued: true, Accepted: true,
				Receipt: device.DispatchTerminated,
			}}}
			auto := autoSubmit
			opID := "PverifyTimeoutWrite"
			if autoSubmit {
				opID = "PverifyTimeoutAuto"
			}
			result := h.actWith(t, opID, textFlowRequest(obsRef, ref, "new", &auto))
			if len(result.Warnings) != 1 {
				t.Fatalf("warnings = %+v", result.Warnings)
			}
			w := result.Warnings[0]
			if w.Code != "text_readback_unavailable" || w.Reason != textUnavailableReadbackTimeout {
				t.Fatalf("warning = %+v", w)
			}
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q error=%+v, want executed", result.Outcome, result.Error)
			}
			if autoSubmit {
				requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
			}
		})
	}
	t.Run("auto_persistent_timeout", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, "new"))
		blocker := &blockingTextReadDevice{textEvDevice: dev}
		h.engine.dev = blocker
		dev.setSteps = []textSetStep{{result: device.TextResult{
			CandidateCount: 1, Value: nil, Issued: true, Accepted: true,
			Receipt: device.DispatchTerminated,
		}}}
		auto := true
		start := time.Now()
		result := h.actWith(t, "PverifyTimeoutAutoPersistent", textFlowRequest(obsRef, ref, "new", &auto))
		elapsed := time.Since(start)
		if elapsed >= 5*time.Second {
			t.Fatalf("persistent submit readback timeout took %s, expected bounded exit", elapsed)
		}
		if result.Outcome != OutcomePartial || result.Error == nil ||
			result.Error.Code != protocol.CodeTextSubmitNotExecuted {
			t.Fatalf("outcome=%q error=%+v, want partial text_submit_not_executed", result.Outcome, result.Error)
		}
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", textStageSubmit)
		requireTextDetail(t, details, "reason", textReasonSubmitTargetUnconfirmed)
		requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputNotExecuted)
		if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_unavailable" ||
			result.Warnings[0].Reason != textUnavailableReadbackTimeout {
			t.Fatalf("warnings = %+v, want readback_timeout warning", result.Warnings)
		}
		if result.Observation == nil || result.Observation.ID == "" || result.Observation.ID == obsRef {
			t.Fatalf("partial observation = %+v, want fresh ready O", result.Observation)
		}
		requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextSubmitNotExec)
		_, _, _, key := dev.counts()
		if key != 0 {
			t.Fatalf("key calls = %d, want 0 when submit liveness read times out", key)
		}
	})
}

func TestTextCoordinateDelayedFocusNotEarlyStoppedByElsewhereFocus(t *testing.T) {
	setFocusPollDelays(t, time.Millisecond, time.Millisecond)
	h, dev, obsRef, _ := newTwoTierHarness(t, twoTierPage(true, false, true, "old"))
	fastTextDeliverySettle(h)
	ghost := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "ghost").Ref
	unfocused := twoTierPage(true, false, true, "old")
	focused := twoTierPage(true, true, true, "hello")
	h.device.scriptCaptures(unfocused, unfocused, focused)
	dev.setSteps = []textSetStep{{result: exactText("hello")}}
	req := coordinateTextRequest(obsRef, 500, 350, "hello")
	result := h.actWith(t, "PcoordDelayed", req)
	if result.Outcome != OutcomeExecuted || result.Error != nil {
		t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
	}
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_focus_conflict" ||
		len(result.Warnings[0].Refs) != 1 || result.Warnings[0].Refs[0] != ghost {
		t.Fatalf("warnings = %+v", result.Warnings)
	}
	tap, set, _, key := dev.counts()
	if tap != 1 || set != 1 || key != 0 {
		t.Fatalf("tap=%d set=%d key=%d, want 1/1/0", tap, set, key)
	}
}

func TestTextEnterFocusConflictClearedAllowsOneEnter(t *testing.T) {
	h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, true, "old"))
	fastTextDeliverySettle(h)
	ghost := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "ghost").Ref
	freshWithGhost := twoTierPage(true, true, true, "hello")
	cleanFresh := twoTierPage(true, true, false, "hello")
	h.device.scriptCaptures(freshWithGhost, cleanFresh)
	dev.setSteps = []textSetStep{{result: exactText("hello")}}
	value := "hello"
	dev.getSteps = []textGetStep{{result: device.TextResult{
		CandidateCount: 1, Value: &value, Focused: true,
	}}}
	auto := true
	result := h.actWith(t, "PenterConflictCleared", textFlowRequest(obsRef, ref, "hello", &auto))
	if result.Outcome != OutcomeExecuted || result.Error != nil {
		t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
	}
	requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_focus_conflict" ||
		len(result.Warnings[0].Refs) != 1 || result.Warnings[0].Refs[0] != ghost {
		t.Fatalf("warnings = %+v", result.Warnings)
	}
	tap, set, _, key := dev.counts()
	if tap != 0 || set != 1 || key != 1 {
		t.Fatalf("tap=%d set=%d key=%d, want 0/1/1", tap, set, key)
	}
}

func TestCommitTextWriteVerifyPartialFreezesAsPartialStageVerify(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	op, session := newClaimedTextOperation(t, h, "PcommitPartial", true)
	op.TextStage.currentStage = textStageVerify
	ctx := generationContextFor(h.engine)
	work := freezeTextWork(op.ID, session, time.Now().Add(time.Minute), ctx)
	h.engine.mu.Lock()
	h.engine.work = work
	h.engine.mu.Unlock()
	if !h.engine.commitTextWrite(work, op, false) {
		t.Fatal("commitTextWrite rejected an authorized write")
	}
	if op.KnownOutcome != "" {
		t.Fatalf("KnownOutcome = %q, want empty for auto-submit verify partial", op.KnownOutcome)
	}
	if got := textOverallOutcome(op.TextStage); got != OutcomePartial {
		t.Fatalf("derived outcome = %q, want partial", got)
	}
	h.engine.mu.Lock()
	work.Deadline = time.Now().Add(-time.Second)
	h.engine.freezeWorkLocked(work)
	h.engine.mu.Unlock()
	if op.Outcome != OutcomePartial || op.Error == nil ||
		op.Error.Code != protocol.CodeTextSubmitNotExecuted {
		t.Fatalf("frozen outcome=%q error=%+v, want partial stage verify", op.Outcome, op.Error)
	}
	requireControlledMessage(t, op.Error.Message, slimMsgTextSubmitNotExecuted,
		"PcommitPartial", "PRIVACY_CANARY")
	requireFrozenSubmitDetails(t, op.Error, "verify", "deadline_exceeded", "not_attempted")
}

type focusDeadlineContext struct {
	context.Context
}

func (focusDeadlineContext) Err() error { return context.DeadlineExceeded }
func (focusDeadlineContext) Done() <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}

func TestTextFocusPollDeadlineReportsDeadlineNotRevocation(t *testing.T) {
	setFocusPollDelays(t, time.Second, time.Second)
	initial := proposalCaptureStep(func(d device.Display) device.Capture {
		return focusOwnAnchorPage(d, focusFoldedBounds, false, "resource")
	})
	h, _, req, _ := newFocusPollHarness(t, initial, false)
	h.device.scriptCaptures(initial, func(f *fakeDevice, d device.Display) (device.Capture, error) {
		h.engine.mu.Lock()
		if work := h.engine.work; work != nil {
			work.Ctx = focusDeadlineContext{Context: context.Background()}
		}
		h.engine.mu.Unlock()
		return focusOwnAnchorPage(d, focusFoldedBounds, false, "resource"), nil
	})
	result := h.actWith(t, "PfocusDeadline", req)
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeTextResultUnknown {
		t.Fatalf("outcome=%q error=%+v, want text_result_uncertain", result.Outcome, result.Error)
	}
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "focus")
	requireTextDetail(t, details, "reason", "deadline_exceeded")
	if _, present := result.Error.Details["dispatch"]; !present {
		t.Fatalf("details lack dispatch: %+v", details)
	}
	if result.Observation != nil {
		t.Fatalf("deadline focus result returned observation: %+v", result.Observation)
	}
	requireRecoveryCall(t, result, protocol.RecoveryCallObserve(h.engine.session.Origin), msgActTextResultUncertain)
}

func TestTextFocusUnconfirmedRefPathDeliversNewObservation(t *testing.T) {
	setFocusPollDelays(t, time.Millisecond, time.Millisecond)
	h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, false, false, "old"))
	fastTextDeliverySettle(h)
	fail := twoTierPage(true, false, false, "old")
	newPage := twoTierPage(true, true, false, "new")
	h.device.scriptCaptures(fail, fail, fail, fail, newPage)
	result := h.actWith(t, "PrefFocusDelivered", textFlowRequest(obsRef, ref, "hello", nil))
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeTextTargetUnknown {
		t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
	}
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "focus")
	requireTextDetail(t, details, "reason", "focus_unconfirmed")
	requireTextDispatch(t, details, "dispatched", "not_attempted", "not_attempted")
	if result.Observation == nil || result.Observation.Status != "complete" || result.Observation.ID == obsRef {
		t.Fatalf("observation = %+v want delivered new O", result.Observation)
	}
	requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextFocusUnconfirmed)
	tap, set, _, key := dev.counts()
	if tap != 1 || set != 0 || key != 0 {
		t.Fatalf("tap=%d set=%d key=%d, want 1/0/0", tap, set, key)
	}
}

func TestTextFocusUnconfirmedImageFailureDropsPlaceholder(t *testing.T) {
	setFocusPollDelays(t, time.Millisecond, time.Millisecond)
	h, _, obsRef, _ := newTwoTierHarness(t, twoTierPage(true, false, false, "old"))
	fastTextDeliverySettle(h)
	h.device.scriptCaptures(twoTierPage(true, false, false, "old"), failingCapture())
	req := coordinateTextRequest(obsRef, 500, 350, "hello")
	req.Image = true
	result := h.actWith(t, "PfocusImageFailed", req)
	if result.Outcome != OutcomeUncertain || result.Error == nil ||
		result.Error.Code != protocol.CodeTextTargetUnknown {
		t.Fatalf("outcome=%q error=%+v", result.Outcome, result.Error)
	}
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "focus")
	requireTextDetail(t, details, "reason", "focus_unconfirmed")
	if result.Observation != nil {
		t.Fatalf("failed image focus delivery returned observation = %+v", result.Observation)
	}
	requireRecoveryCall(t, result, protocol.RecoveryCallObserve(h.engine.session.Origin), msgActTextFocusUnconfirmed)
}

func TestFreezeTextFocusUnconfirmedKeepsTargetError(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	op, session := newClaimedTextOperation(t, h, "PfreezeFocus", false)
	op.TextStage.currentStage = textStageFocus
	op.TextStage.failureReason = textReasonFocusUnconfirmed
	op.TextStage.dispatchFocus = textDispatchDispatched
	work := freezeTextWork(op.ID, session, time.Now().Add(-time.Second), context.Background())
	h.engine.mu.Lock()
	h.engine.freezeWorkLocked(work)
	h.engine.mu.Unlock()
	if op.Outcome != OutcomeUncertain || op.Error == nil ||
		op.Error.Code != protocol.CodeTextTargetUnknown {
		t.Fatalf("frozen outcome=%q error=%+v, want focus_unconfirmed uncertain", op.Outcome, op.Error)
	}
	requireControlledMessage(t, op.Error.Message, slimMsgTextTargetFocusUnconfirmed,
		"PfreezeFocus", "PRIVACY_CANARY")
	details := op.Error.Details
	if details["stage"] != textStageFocus || details["reason"] != textReasonFocusUnconfirmed {
		t.Fatalf("frozen details = %+v", details)
	}
	dispatch, ok := details["dispatch"].(map[string]any)
	if !ok || dispatch["focus"] != textDispatchDispatched ||
		dispatch["write"] != textDispatchNotAttempted || dispatch["submit"] != textDispatchNotAttempted {
		t.Fatalf("frozen dispatch = %#v", details["dispatch"])
	}
	status, apiErr := h.engine.Status("agent", op.ID)
	if apiErr != nil {
		t.Fatalf("status(P): %+v", apiErr)
	}
	requireRecoveryCall(t, status, protocol.RecoveryCallObserve(session.Origin), msgActTextFocusUnconfirmed)
}
