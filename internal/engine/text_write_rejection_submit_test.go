package engine

import (
	"context"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const wantWriteRejectedMessage = "目标控件拒绝了文本写入，结果无法确认；若已返回新 ready O 请先核对现场，勿盲目重复写入，必要时改用按键等受控方式"

func textRedesignPage(source, focused, ghostFocused bool, bounds device.Rect, text string) captureStep {
	return func(_ *fakeDevice, d device.Display) (device.Capture, error) {
		root := revalRoot(d.ID, 1, 2)
		input := revalEditText(1, 0, 1, d.ID, bounds, text, "editor", "editor_box", focused)
		button := revalButton(2, 0, 1, d.ID, submitTextButtonBounds(), "Search", "", "search_btn")
		button.HasEnabled, button.Enabled = true, true
		if source {
			input.TextSource, input.HasWindowID, input.WindowID =
				"12345678-abcd-4321-8765-123456789abc:1", true, 7
		}
		nodes := []device.RawNode{root, input, button}
		if ghostFocused {
			ghost := revalEditText(3, 0, 1, d.ID, twoTierGhostBounds, "", "ghost", "ghost_box", true)
			if source {
				ghost.TextSource, ghost.HasWindowID, ghost.WindowID =
					"12345678-abcd-4321-8765-123456789abd:2", true, 7
			}
			nodes[0].Children = []int{1, 2, 3}
			nodes = append(nodes, ghost)
		}
		return revalCapture(d, nodes...), nil
	}
}

func makeSubmitOpRequest(obsRef, inputRef, text, submit string) *protocol.ActRequest {
	req := &protocol.ActRequest{
		Reference: obsRef,
		Operation: protocol.Operation{
			Type:   "text",
			Target: &protocol.Target{UseRef: true, Ref: inputRef},
			Text:   text,
		},
	}
	if submit != "" {
		req.Operation.Submit, req.Operation.HasSubmit = submit, true
	}
	return req
}

func TestWriteRejectedZeroPollingAndDelivery(t *testing.T) {
	cases := []struct {
		name      string
		source    bool
		focused   bool
		text      string
		readback  *string
		submitKey string // "", "enter_key", "button"
	}{
		{"source_focused_empty_write_only", true, true, "", strPtr(""), ""},
		{"source_focused_empty_enter", true, true, "", strPtr(""), protocol.SubmitEnterKey},
		{"source_focused_empty_button", true, true, "", strPtr(""), "button"},
		{"legacy_focused_empty_write_only", false, true, "", strPtr(""), ""},
		{"legacy_unfocused_empty_button", false, false, "", strPtr(""), "button"},
		{"source_focused_nonempty_empty_rb", true, true, "abc", strPtr(""), ""},
		{"source_focused_nonempty_same_rb_enter", true, true, "abc", strPtr("abc"), protocol.SubmitEnterKey},
		{"source_unfocused_nonempty_nil_rb_button", true, false, "abc", nil, "button"},
		{"legacy_focused_nonempty_nil_rb_enter", false, true, "abc", nil, protocol.SubmitEnterKey},
		{"legacy_unfocused_nonempty_same_rb_write_only", false, false, "abc", strPtr("abc"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				bounds := submitTextInputBounds()
				h, dev, obsRef, inputRef, root := newSubmitTextHarness(t,
					textRedesignPage(tc.source, tc.focused, false, bounds, "a"))
				fastTextDeliverySettle(h)
				if !tc.focused {
					h.device.scriptCaptures(
						textRedesignPage(tc.source, false, false, bounds, "a"),
						textRedesignPage(tc.source, true, false, bounds, "a"),
						textRedesignPage(tc.source, true, false, bounds, "a"),
					)
				} else {
					h.device.scriptCaptures(
						textRedesignPage(tc.source, true, false, bounds, "a"),
						textRedesignPage(tc.source, true, false, bounds, "a"),
					)
				}
				dev.setSteps = []textSetStep{{
					result: device.TextResult{
						CandidateCount: 1,
						Value:          tc.readback,
						Issued:         true,
						Accepted:       false,
						Focused:        true,
						Receipt:        device.DispatchTerminated,
					},
				}}
				// Poison getSteps so any unexpected poll would return something misleading.
				dev.getSteps = []textGetStep{
					{result: device.TextResult{CandidateCount: 1, Value: tc.readback, Focused: true}},
					{result: device.TextResult{CandidateCount: 1, Value: tc.readback, Focused: true}},
					{result: device.TextResult{CandidateCount: 1, Value: tc.readback, Focused: true}},
				}
				submit := tc.submitKey
				if submit == "button" {
					submit = proposalFindLabel(t, root, "Search").Ref
				}
				req := makeSubmitOpRequest(obsRef, inputRef, tc.text, submit)
				opID := "Preject_" + tc.name
				result := h.actWith(t, opID, req)
				if result.Outcome != OutcomeUncertain {
					t.Fatalf("outcome = %q, want uncertain (err=%+v)", result.Outcome, result.Error)
				}
				if result.Error == nil || result.Error.Code != protocol.CodeTextResultUnknown {
					t.Fatalf("error = %+v, want %s", result.Error, protocol.CodeTextResultUnknown)
				}
				if result.Error.Message != wantWriteRejectedMessage {
					t.Fatalf("message = %q, want %q", result.Error.Message, wantWriteRejectedMessage)
				}
				details := textDetailsOf(t, result)
				requireTextDetail(t, details, "stage", "write")
				requireTextDetail(t, details, "reason", "write_rejected")
				requireTextDetail(t, details, "candidate_count", 1)
				wantFocus := textDispatchNotAttempted
				if !tc.focused {
					wantFocus = textDispatchDispatched
				}
				requireTextDispatch(t, details, wantFocus, textDispatchDispatched, textDispatchNotAttempted)
				if len(result.Warnings) != 0 {
					t.Fatalf("warnings = %+v, want none", result.Warnings)
				}
				if submit != "" {
					requireTextInput(t, result, protocol.TextInputUncertain, protocol.TextInputNotExecuted)
				} else if result.TextInput != nil {
					t.Fatalf("write-only text_input = %+v, want nil", result.TextInput)
				}
				tap, set, get, key := dev.counts()
				wantTap := 0
				if !tc.focused {
					wantTap = 1
				}
				if tap != wantTap || set != 1 || get != 0 || key != 0 {
					t.Fatalf("calls tap=%d set=%d get=%d key=%d, want %d/1/0/0",
						tap, set, get, key, wantTap)
				}
				if result.Observation == nil || result.Observation.ID == "" || result.Observation.ID == obsRef ||
					result.Observation.Status == "failed" {
					t.Fatalf("first response observation = %+v, want fresh ready O", result.Observation)
				}
				requireReadyObservation(t, h, result.Observation.ID)
				requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextResultUncertain)
				replay, apiErr := h.engine.Act(context.Background(), "agent", opID, req)
				if apiErr != nil || replay == nil || replay.Observation != nil {
					t.Fatalf("replay = %+v err=%+v, want no observation", replay, apiErr)
				}
				requireRecoveryAction(t, replay, protocol.RecoveryActionCheck, msgActTextResultUncertain)
				status, apiErr := h.engine.Status("agent", opID)
				if apiErr != nil || status == nil || status.Observation != nil {
					t.Fatalf("status = %+v err=%+v, want no observation", status, apiErr)
				}
				requireRecoveryAction(t, status, protocol.RecoveryActionCheck, msgActTextResultUncertain)
			})
		})
	}
}

func TestReadbackDegradedProceedsToSubmit(t *testing.T) {
	t.Run("button_mismatch_skips_second_input_read", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bounds := submitTextInputBounds()
			h, dev, obsRef, inputRef, root := newSubmitTextHarness(t,
				textRedesignPage(true, true, false, bounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(true, true, false, bounds, "pre hello"),
				textRedesignPage(true, true, false, bounds, "pre hello"),
				textRedesignPage(true, true, false, bounds, "pre hello"),
			)
			prefix := "pre "
			actual := "pre hello"
			dev.setSteps = []textSetStep{{
				result: device.TextResult{
					CandidateCount: 1, Value: &actual, Issued: true, Accepted: true,
					Focused: true, Receipt: device.DispatchTerminated,
					TextBeforeWhenShowingHint: &prefix,
				},
			}}
			dev.getSteps = []textGetStep{
				textVerifyRead(actual), textVerifyRead(actual), textVerifyRead(actual),
				// Extra sentinel read should never be consumed by button submit.
				textVerifyRead("WRONG"),
			}
			buttonRef := proposalFindLabel(t, root, "Search").Ref
			result := h.actWith(t, "P2CBtnMismatch", makeSubmitOpRequest(obsRef, inputRef, "hello", buttonRef))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
			if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_mismatch" ||
				result.Warnings[0].Reason != textMismatchDecoratedPrefix {
				t.Fatalf("warnings = %+v, want text_readback_mismatch(suspected_decorated_prefix)", result.Warnings)
			}
			tap, set, get, key := dev.counts()
			if tap != 1 || set != 1 || get != 3 || key != 0 {
				t.Fatalf("calls tap=%d set=%d get=%d key=%d, want 1/1/3/0", tap, set, get, key)
			}
		})
	})

	t.Run("button_unavailable_still_submits", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bounds := submitTextInputBounds()
			h, dev, obsRef, inputRef, root := newSubmitTextHarness(t,
				textRedesignPage(true, true, false, bounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(true, true, false, bounds, ""),
				textRedesignPage(true, true, false, bounds, ""),
				textRedesignPage(true, true, false, bounds, ""),
			)
			dev.setSteps = []textSetStep{{
				result: device.TextResult{
					CandidateCount: 1, Value: nil, Issued: true, Accepted: true,
					Focused: true, Receipt: device.DispatchTerminated,
				},
			}}
			dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 0}}}
			buttonRef := proposalFindLabel(t, root, "Search").Ref
			result := h.actWith(t, "P2CBtnStale", makeSubmitOpRequest(obsRef, inputRef, "hello", buttonRef))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
			if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_unavailable" ||
				result.Warnings[0].Reason != textUnavailableNodeStale {
				t.Fatalf("warnings = %+v, want text_readback_unavailable(node_stale)", result.Warnings)
			}
			tap, set, get, key := dev.counts()
			if tap != 1 || set != 1 || get != 1 || key != 0 {
				t.Fatalf("calls tap=%d set=%d get=%d key=%d, want 1/1/1/0", tap, set, get, key)
			}
		})
	})

	t.Run("enter_mismatch_alive_focused_submits", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bounds := submitTextInputBounds()
			h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
				textRedesignPage(true, true, false, bounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(true, true, false, bounds, "hel"),
				textRedesignPage(true, true, false, bounds, "hel"),
			)
			dev.setSteps = []textSetStep{{
				result: device.TextResult{
					CandidateCount: 1, Value: strPtr("hel"), Issued: true, Accepted: true,
					Focused: true, Receipt: device.DispatchTerminated,
				},
			}}
			dev.getSteps = []textGetStep{
				textVerifyRead("hel"), textVerifyRead("hel"), textVerifyRead("hel"),
				{result: device.TextResult{CandidateCount: 1, Value: strPtr("hel"), Focused: true}},
			}
			result := h.actWith(t, "P2CEnterMismatch", makeSubmitOpRequest(obsRef, inputRef, "hello", protocol.SubmitEnterKey))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
			if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_mismatch" ||
				result.Warnings[0].Reason != textMismatchLengthChanged {
				t.Fatalf("warnings = %+v, want length_changed", result.Warnings)
			}
			tap, set, get, key := dev.counts()
			if tap != 0 || set != 1 || get != 4 || key != 1 {
				t.Fatalf("calls tap=%d set=%d get=%d key=%d, want 0/1/4/1", tap, set, get, key)
			}
		})
	})

	t.Run("enter_node_stale_stays_partial_with_warning", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bounds := submitTextInputBounds()
			h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
				textRedesignPage(true, true, false, bounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(true, true, false, bounds, ""),
				textRedesignPage(true, true, false, bounds, ""),
			)
			dev.setSteps = []textSetStep{{
				result: device.TextResult{
					CandidateCount: 1, Value: nil, Issued: true, Accepted: true,
					Focused: true, Receipt: device.DispatchTerminated,
				},
			}}
			dev.getSteps = []textGetStep{
				{result: device.TextResult{CandidateCount: 0}},
				{result: device.TextResult{CandidateCount: 0}},
			}
			result := h.actWith(t, "P2CEnterStale", makeSubmitOpRequest(obsRef, inputRef, "hello", protocol.SubmitEnterKey))
			if result.Outcome != OutcomePartial || result.Error == nil ||
				result.Error.Code != protocol.CodeTextSubmitNotExecuted {
				t.Fatalf("outcome=%q err=%+v, want partial submit_not_executed", result.Outcome, result.Error)
			}
			details := textDetailsOf(t, result)
			requireTextDetail(t, details, "stage", textStageSubmit)
			requireTextDetail(t, details, "reason", textReasonSubmitTargetUnconfirmed)
			if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_unavailable" ||
				result.Warnings[0].Reason != textUnavailableNodeStale {
				t.Fatalf("warnings = %+v, want node_stale", result.Warnings)
			}
			if _, _, _, key := dev.counts(); key != 0 {
				t.Fatalf("ENTER dispatched %d times, want 0", key)
			}
		})
	})
}

func TestEnterNewlineDetectionEndToEnd(t *testing.T) {
	t.Run("source_appends_lf_reports_warning", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bounds := submitTextInputBounds()
			h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
				textRedesignPage(true, true, false, bounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(true, true, false, bounds, ""),
				textRedesignPage(true, true, false, bounds, "hello\n"),
				textRedesignPage(true, true, false, bounds, "hello\n"),
			)
			dev.setSteps = []textSetStep{{result: device.TextResult{
				CandidateCount: 1, Value: strPtr("hello"), Issued: true, Accepted: true,
				Focused: true, Receipt: device.DispatchTerminated,
			}}}
			dev.getSteps = []textGetStep{{result: device.TextResult{
				CandidateCount: 1, Value: strPtr("hello"), Focused: true,
			}}}
			req := makeSubmitOpRequest(obsRef, inputRef, "hello", protocol.SubmitEnterKey)
			result := h.actWith(t, "P3CEndLF", req)
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			if len(result.Warnings) != 1 {
				t.Fatalf("warnings = %+v, want text_enter_newline", result.Warnings)
			}
			w := result.Warnings[0]
			if w.Code != "text_enter_newline" || w.Stage != "submit" || w.Reason != "newline_inserted" ||
				w.ExpectedLen != nil || w.ActualLen != nil || len(w.Refs) != 0 {
				t.Fatalf("warning = %+v, want text_enter_newline(submit, newline_inserted)", w)
			}
			replay, _ := h.engine.Act(context.Background(), "agent", result.OperationID, req)
			status, _ := h.engine.Status("agent", result.OperationID)
			if !reflect.DeepEqual(replay.Warnings, result.Warnings) || !reflect.DeepEqual(status.Warnings, result.Warnings) {
				t.Fatalf("warnings diverged: first=%+v replay=%+v status=%+v", result.Warnings, replay.Warnings, status.Warnings)
			}
		})
	})

	t.Run("legacy_rebind_expanded_geometry_reports_newline", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			oldBounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
			grownBounds := device.Rect{Left: 100, Top: 220, Right: 900, Bottom: 420}
			h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
				textRedesignPage(false, true, false, oldBounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(false, true, false, oldBounds, ""),
				textRedesignPage(false, true, false, grownBounds, "hello\n"),
				textRedesignPage(false, true, false, grownBounds, "hello\n"),
			)
			dev.setSteps = []textSetStep{{result: device.TextResult{
				CandidateCount: 1, Value: strPtr("hello"), Issued: true, Accepted: true,
				Focused: true, Receipt: device.DispatchTerminated,
			}}}
			dev.getSteps = []textGetStep{{result: device.TextResult{
				CandidateCount: 1, Value: strPtr("hello"), Focused: true,
			}}}
			result := h.actWith(t, "P3CLegacyExpanded", makeSubmitOpRequest(obsRef, inputRef, "hello", protocol.SubmitEnterKey))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_enter_newline" {
				t.Fatalf("warnings = %+v, want text_enter_newline", result.Warnings)
			}
		})
	})
}

func TestWriteRejectedDeliveryFailureAndFreeze(t *testing.T) {
	t.Run("capture_failure_and_image_failure_drop_placeholder", func(t *testing.T) {
		for _, wantImage := range []bool{false, true} {
			name := "no_image"
			if wantImage {
				name = "image"
			}
			t.Run(name, func(t *testing.T) {
				bounds := submitTextInputBounds()
				h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
					textRedesignPage(true, true, false, bounds, "a"))
				fastTextDeliverySettle(h)
				h.device.scriptCaptures(
					textRedesignPage(true, true, false, bounds, "a"),
					failingCapture(),
				)
				dev.setSteps = []textSetStep{{
					result: device.TextResult{
						CandidateCount: 1, Value: strPtr(""), Issued: true,
						Accepted: false, Focused: true, Receipt: device.DispatchTerminated,
					},
				}}
				req := makeSubmitOpRequest(obsRef, inputRef, "", "")
				req.Image = wantImage
				result := h.actWith(t, "PrejectFail_"+name, req)
				if result.Outcome != OutcomeUncertain || result.Error == nil ||
					result.Error.Code != protocol.CodeTextResultUnknown {
					t.Fatalf("outcome=%q err=%+v", result.Outcome, result.Error)
				}
				details := textDetailsOf(t, result)
				requireTextDetail(t, details, "stage", "write")
				requireTextDetail(t, details, "reason", "write_rejected")
				requireTextDetail(t, details, "candidate_count", 1)
				if result.Observation != nil {
					t.Fatalf("failed delivery returned observation = %+v, want nil", result.Observation)
				}
				requireRecoveryCall(t, result, protocol.RecoveryCallObserve(h.engine.session.Origin), msgActTextResultUncertain)
			})
		}
	})

	t.Run("foreground_stop_omits_candidate_count", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PrejectFgStop", false)
		work := freezeTextWork(op.ID, session, time.Now().Add(time.Minute), generationContextFor(h.engine))
		h.engine.mu.Lock()
		h.engine.work = work
		h.engine.mu.Unlock()
		if !h.engine.commitTextWriteRejected(work, op, 1) {
			t.Fatal("commitTextWriteRejected failed")
		}
		h.engine.mu.Lock()
		work.Revoked = true
		h.engine.mu.Unlock()
		failure := h.engine.textError(op, 409, protocol.CodeTextResultUnknown, textWriteRejectedMessage, textStageWrite, textReasonWriteRejected, OutcomeUncertain, intPointer(1))
		result := h.engine.finishUncertainAct(work, op, nil, nil, time.Time{}, failure, false)
		if result.Outcome != OutcomeUncertain || result.Error == nil ||
			result.Error.Code != protocol.CodeStopped {
			t.Fatalf("result=%+v err=%+v, want control_revoked", result, result.Error)
		}
		if _, hasCount := result.Error.Details["candidate_count"]; hasCount {
			t.Fatalf("control_revoked leaked candidate_count: %+v", result.Error.Details)
		}
		requireTextDetail(t, result.Error.Details, "stage", "write")
		requireTextDetail(t, result.Error.Details, "reason", "authorization_revoked")
		if result.Observation != nil {
			t.Fatalf("stopped delivery returned observation = %+v", result.Observation)
		}
	})

	t.Run("background_freeze_stop_omits_candidate_count", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PrejectBgStop", false)
		work := freezeTextWork(op.ID, session, time.Now().Add(time.Minute), generationContextFor(h.engine))
		h.engine.mu.Lock()
		h.engine.work = work
		h.engine.mu.Unlock()
		if !h.engine.commitTextWriteRejected(work, op, 1) {
			t.Fatal("commitTextWriteRejected failed")
		}
		h.engine.mu.Lock()
		work.Revoked = true
		h.engine.freezeWorkLocked(work)
		h.engine.mu.Unlock()
		if op.Outcome != OutcomeUncertain || op.Error == nil ||
			op.Error.Code != protocol.CodeStopped {
			t.Fatalf("frozen outcome=%q err=%+v, want control_revoked", op.Outcome, op.Error)
		}
		if _, hasCount := op.Error.Details["candidate_count"]; hasCount {
			t.Fatalf("frozen control_revoked leaked candidate_count: %+v", op.Error.Details)
		}
		requireTextDetail(t, op.Error.Details, "stage", "write")
		requireTextDetail(t, op.Error.Details, "reason", "authorization_revoked")
	})

	t.Run("background_freeze_deadline_keeps_write_rejected", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PrejectBgDeadline", false)
		work := freezeTextWork(op.ID, session, time.Now().Add(time.Minute), generationContextFor(h.engine))
		h.engine.mu.Lock()
		h.engine.work = work
		h.engine.mu.Unlock()
		if !h.engine.commitTextWriteRejected(work, op, 1) {
			t.Fatal("commitTextWriteRejected failed")
		}
		h.engine.mu.Lock()
		work.Deadline = time.Now().Add(-time.Second)
		h.engine.detachWorkLocked(work)
		h.engine.mu.Unlock()
		if op.Outcome != OutcomeUncertain || op.Error == nil ||
			op.Error.Code != protocol.CodeTextResultUnknown {
			t.Fatalf("frozen outcome=%q err=%+v, want write_rejected uncertain", op.Outcome, op.Error)
		}
		requireControlledMessage(t, op.Error.Message, wantWriteRejectedMessage, "PrejectBgDeadline")
		requireTextDetail(t, op.Error.Details, "stage", "write")
		requireTextDetail(t, op.Error.Details, "reason", "write_rejected")
		requireTextDetail(t, op.Error.Details, "candidate_count", 1)
		status, apiErr := h.engine.Status("agent", op.ID)
		if apiErr != nil {
			t.Fatalf("status(P): %+v", apiErr)
		}
		requireRecoveryCall(t, status, protocol.RecoveryCallObserve(session.Origin), msgActTextResultUncertain)
	})
}

func TestLateReadbackWarningAndLegacyRebindConflictRecheck(t *testing.T) {
	t.Run("source_late_mismatch_after_verify_match", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bounds := submitTextInputBounds()
			h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
				textRedesignPage(true, true, false, bounds, ""))
			fastTextDeliverySettle(h)
			prefix := "pre "
			actual := "pre hello"
			h.device.scriptCaptures(
				textRedesignPage(true, true, false, bounds, ""),
				textRedesignPage(true, true, false, bounds, actual),
			)
			setRes := exactText("hello")
			setRes.TextBeforeWhenShowingHint = &prefix
			dev.setSteps = []textSetStep{{result: setRes}}
			dev.getSteps = []textGetStep{{result: device.TextResult{
				CandidateCount: 1, Value: &actual, Focused: true,
			}}}
			result := h.actWith(t, "PlateSrcMismatch", makeSubmitOpRequest(obsRef, inputRef, "hello", protocol.SubmitEnterKey))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_mismatch" ||
				result.Warnings[0].Stage != "verify" || result.Warnings[0].Reason != textMismatchDecoratedPrefix {
				t.Fatalf("warnings = %+v, want single late suspected_decorated_prefix", result.Warnings)
			}
		})
	})

	t.Run("legacy_late_nil_after_verify_match", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			bounds := submitTextInputBounds()
			h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
				textRedesignPage(false, true, false, bounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(false, true, false, bounds, ""),
				textRedesignPage(false, true, false, bounds, "hello"),
			)
			dev.setSteps = []textSetStep{{result: exactText("hello")}}
			dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 1, Value: nil}}}
			result := h.actWith(t, "PlateLegacyNil", makeSubmitOpRequest(obsRef, inputRef, "hello", protocol.SubmitEnterKey))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_unavailable" ||
				result.Warnings[0].Stage != "verify" || result.Warnings[0].Reason != textUnavailableReadbackFailed {
				t.Fatalf("warnings = %+v, want single late readback_failed", result.Warnings)
			}
		})
	})

	t.Run("legacy_rebind_writes_back_for_conflict_recheck_and_newline", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			oldBounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
			grownBounds := device.Rect{Left: 100, Top: 280, Right: 900, Bottom: 420}
			h, dev, obsRef, inputRef, _ := newSubmitTextHarness(t,
				textRedesignPage(false, true, true, oldBounds, ""))
			fastTextDeliverySettle(h)
			h.device.scriptCaptures(
				textRedesignPage(false, true, true, oldBounds, ""),
				textRedesignPage(false, true, true, grownBounds, "hel"),
				textRedesignPage(false, true, false, grownBounds, "hel"),
				textRedesignPage(false, true, false, grownBounds, "hel\n"),
			)
			dev.setSteps = []textSetStep{{result: exactText("hel")}}
			dev.getSteps = []textGetStep{
				textVerifyRead("hel"), textVerifyRead("hel"), textVerifyRead("hel"),
				{result: device.TextResult{CandidateCount: 0}},
				{result: device.TextResult{CandidateCount: 1, Value: strPtr("hel")}},
			}
			result := h.actWith(t, "PlegacyRebindConflict", makeSubmitOpRequest(obsRef, inputRef, "hello", protocol.SubmitEnterKey))
			if result.Outcome != OutcomeExecuted || result.Error != nil {
				t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
			}
			codes := make([]string, len(result.Warnings))
			for i, w := range result.Warnings {
				codes[i] = w.Code
			}
			want := []string{"text_focus_conflict", "text_readback_mismatch", "text_enter_newline"}
			if !reflect.DeepEqual(codes, want) {
				t.Fatalf("warning codes = %v, want %v", codes, want)
			}
			if _, set, get, key := dev.counts(); set != 1 || get != 5 || key != 1 {
				t.Fatalf("set=%d get=%d key=%d, want 1/5/1", set, get, key)
			}
		})
	})
}

func TestSingleNewlineInsertedTable(t *testing.T) {
	cases := []struct {
		before, after string
		want          bool
	}{
		{"hello", "hello\n", true},
		{"hello", "\nhello", true},
		{"hello", "he\nllo", true},
		{"pre hello", "pre hello\n", true},
		{"a\nb", "a\nb\n", true},
		{"\nb", "\n\nb", true},
		{"", "\n", true},
		{"hello", "hello\r\n", true},
		{"hello", "\r\nhello", true},
		{"hello", "he\r\nllo", true},
		{"a\r\nb", "a\r\n\r\nb", true},
		{"a\rb", "a\r\n\rb", true},
		{"", "\r\n", true},
		{"hello", "hello", false},
		{"hello", "", false},
		{"hello", "hello\n\n", false},
		{"hello", "helloX", false},
		{"hello", "other\n", false},
		{"hello\n", "hello", false},
		{"a\r\nb", "a\nb", false},
	}
	for _, tc := range cases {
		if got := singleNewlineInserted(tc.before, tc.after); got != tc.want {
			t.Errorf("singleNewlineInserted(%q, %q) = %v, want %v", tc.before, tc.after, got, tc.want)
		}
	}
}

func TestEnterNewlineNegativeCasesAndCap(t *testing.T) {
	cases := []struct {
		name      string
		postPage  captureStep
		submitBtn bool
		postFail  bool
		wantWarn  bool
	}{
		{
			name:     "middle_lf",
			postPage: textRedesignPage(true, true, false, submitTextInputBounds(), "he\nllo"),
			wantWarn: true,
		},
		{
			name:     "crlf_appended",
			postPage: textRedesignPage(true, true, false, submitTextInputBounds(), "hello\r\n"),
			wantWarn: true,
		},
		{
			name:     "unchanged",
			postPage: textRedesignPage(true, true, false, submitTextInputBounds(), "hello"),
			wantWarn: false,
		},
		{
			name:     "cleared",
			postPage: textRedesignPage(true, true, false, submitTextInputBounds(), ""),
			wantWarn: false,
		},
		{
			name:     "different_text",
			postPage: textRedesignPage(true, true, false, submitTextInputBounds(), "submitted"),
			wantWarn: false,
		},
		{
			name: "navigated_away_no_node",
			postPage: func(_ *fakeDevice, d device.Display) (device.Capture, error) {
				return revalCapture(d, revalRoot(d.ID)), nil
			},
			wantWarn: false,
		},
		{
			name: "password_node_ignored",
			postPage: func(_ *fakeDevice, d device.Display) (device.Capture, error) {
				cap, err := textRedesignPage(true, true, false, submitTextInputBounds(), "hello\n")(nil, d)
				cap.Nodes[1].HasPassword, cap.Nodes[1].Password = true, true
				return cap, err
			},
			wantWarn: false,
		},
		{
			name:      "button_submit_ignored",
			postPage:  textRedesignPage(true, true, false, submitTextInputBounds(), "hello\n"),
			submitBtn: true,
			wantWarn:  false,
		},
		{
			name:     "post_obs_failed",
			postPage: textRedesignPage(true, true, false, submitTextInputBounds(), "hello\n"),
			postFail: true,
			wantWarn: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				bounds := submitTextInputBounds()
				h, dev, obsRef, inputRef, root := newSubmitTextHarness(t,
					textRedesignPage(true, true, false, bounds, ""))
				fastTextDeliverySettle(h)
				if tc.postFail {
					h.device.scriptCaptures(
						textRedesignPage(true, true, false, bounds, ""),
						failingCapture(),
					)
				} else {
					h.device.scriptCaptures(
						textRedesignPage(true, true, false, bounds, ""),
						tc.postPage,
						tc.postPage,
					)
				}
				dev.setSteps = []textSetStep{{result: device.TextResult{
					CandidateCount: 1, Value: strPtr("hello"), Issued: true, Accepted: true,
					Focused: true, Receipt: device.DispatchTerminated,
				}}}
				dev.getSteps = []textGetStep{{result: device.TextResult{
					CandidateCount: 1, Value: strPtr("hello"), Focused: true,
				}}}
				submit := protocol.SubmitEnterKey
				if tc.submitBtn {
					submit = proposalFindLabel(t, root, "Search").Ref
				}
				result := h.actWith(t, "P3C_"+tc.name, makeSubmitOpRequest(obsRef, inputRef, "hello", submit))
				if result.Outcome != OutcomeExecuted || result.Error != nil {
					t.Fatalf("outcome=%q err=%+v, want executed", result.Outcome, result.Error)
				}
				hasNewline := false
				for _, w := range result.Warnings {
					if w.Code == "text_enter_newline" {
						hasNewline = true
					}
				}
				if hasNewline != tc.wantWarn {
					t.Fatalf("hasNewline=%v want=%v (warnings=%+v)", hasNewline, tc.wantWarn, result.Warnings)
				}
			})
		})
	}

	t.Run("merge_warnings_cap_is_5", func(t *testing.T) {
		var merged []protocol.WarningView
		items := []protocol.WarningView{
			{Code: "tap_covered_by_decoration", Stage: "target", Reason: "decoration"},
			{Code: "target_rebound", Stage: "target", Reason: "rebound"},
			{Code: "text_focus_conflict", Stage: "focus", Reason: "multiple_focused_editors"},
			{Code: "text_readback_mismatch", Stage: "verify", Reason: textMismatchDecoratedPrefix},
			{Code: "text_enter_newline", Stage: "submit", Reason: "newline_inserted"},
		}
		merged = mergeWarnings(merged, items)
		if len(merged) != 5 || merged[4].Code != "text_enter_newline" {
			t.Fatalf("merged = %+v, want all 5 warnings", merged)
		}
	})
}
