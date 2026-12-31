package engine

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestTextOverallOutcomePartialMatrix pins the four-value derivation and its
// strict ordering: executed first, partial only with a certain absence of
// submission and zero unknown physical effect, then uncertain, then nothing.
func TestTextOverallOutcomePartialMatrix(t *testing.T) {
	base := func() *textStage {
		return &textStage{
			autoSubmit:     true,
			focus:          textFocusNotAttempted,
			write:          protocol.TextInputNotExecuted,
			submit:         protocol.TextInputNotExecuted,
			dispatchFocus:  textDispatchNotAttempted,
			dispatchWrite:  textDispatchNotAttempted,
			dispatchSubmit: textDispatchNotAttempted,
		}
	}
	cases := []struct {
		name   string
		mutate func(*textStage)
		want   string
	}{
		{
			name: "write_confirmed_submit_never_attempted",
			mutate: func(stage *textStage) {
				stage.write = protocol.TextInputExecuted
				stage.dispatchWrite = textDispatchDispatched
			},
			want: OutcomePartial,
		},
		{
			name: "write_confirmed_submit_not_dispatched",
			mutate: func(stage *textStage) {
				stage.write = protocol.TextInputExecuted
				stage.dispatchWrite = textDispatchDispatched
				stage.dispatchSubmit = textDispatchNotDispatched
			},
			want: OutcomePartial,
		},
		{
			name: "write_confirmed_submit_dispatched_but_unconfirmed",
			mutate: func(stage *textStage) {
				stage.write = protocol.TextInputExecuted
				stage.dispatchWrite = textDispatchDispatched
				stage.dispatchSubmit = textDispatchDispatched
			},
			want: OutcomeUncertain,
		},
		{
			name: "write_confirmed_submit_unknown",
			mutate: func(stage *textStage) {
				stage.write = protocol.TextInputExecuted
				stage.dispatchWrite = textDispatchDispatched
				stage.submit = protocol.TextInputUncertain
				stage.dispatchSubmit = textDispatchUnknown
			},
			want: OutcomeUncertain,
		},
		{
			name: "write_confirmed_submit_executed",
			mutate: func(stage *textStage) {
				stage.write = protocol.TextInputExecuted
				stage.submit = protocol.TextInputExecuted
				stage.dispatchWrite = textDispatchDispatched
				stage.dispatchSubmit = textDispatchDispatched
			},
			want: OutcomeExecuted,
		},
		{
			name: "write_confirmed_auto_submit_false",
			mutate: func(stage *textStage) {
				stage.autoSubmit = false
				stage.write = protocol.TextInputExecuted
				stage.dispatchWrite = textDispatchDispatched
			},
			want: OutcomeExecuted,
		},
		{
			name: "write_not_confirmed_never_partial",
			mutate: func(stage *textStage) {
				stage.dispatchWrite = textDispatchDispatched
			},
			want: OutcomeUncertain,
		},
		{
			name: "nothing_dispatched",
			mutate: func(stage *textStage) {
			},
			want: OutcomeNotExecuted,
		},
		{
			name: "focus_dispatched_alone_is_uncertain",
			mutate: func(stage *textStage) {
				stage.dispatchFocus = textDispatchDispatched
			},
			want: OutcomeUncertain,
		},
		{
			name: "unknown_focus_never_partial",
			mutate: func(stage *textStage) {
				stage.write = protocol.TextInputExecuted
				stage.dispatchWrite = textDispatchDispatched
				stage.dispatchFocus = textDispatchUnknown
			},
			want: OutcomeUncertain,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stage := base()
			tc.mutate(stage)
			if got := textOverallOutcome(stage); got != tc.want {
				t.Fatalf("textOverallOutcome = %q, want %q (stage=%+v)", got, tc.want, stage)
			}
		})
	}
}

// newClaimedTextOperation builds one running text operation bound to the
// harness session exactly as a claim would have bound it.
func newClaimedTextOperation(t *testing.T, h *harness, id string, autoSubmit bool) (*operationState, *sessionState) {
	t.Helper()
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	session := *h.engine.session
	op := &operationState{
		ID: id, Agent: "agent", Kind: "act", State: OperationRunning,
		Phase: "dispatch", ActAction: "text", Claimed: true,
		SessionOrigin: session.Origin,
	}
	op.TextStage = newTextStage(&session, autoSubmit)
	h.engine.operations[id] = op
	return op, &session
}

// TestFreezeTextPartialSingleSourceFacts proves freezeTextLocked reuses the
// op.Outcome already derived from the cumulative facts and classifies the
// terminal by the live session binding: revoked is control_revoked, only a live
// same-generation session with its own work deadline is the partial timeout,
// and a wrong display generation is never mistaken for an ordinary timeout.
func TestFreezeTextPartialSingleSourceFacts(t *testing.T) {
	t.Run("live_deadline_is_partial_submit_not_executed", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PfreezeDeadline", true)
		op.TextStage.write = protocol.TextInputExecuted
		op.TextStage.submit = protocol.TextInputNotExecuted
		op.TextStage.dispatchWrite = textDispatchDispatched
		// An empty recorded stage falls back to submit; a non-empty timely
		// stage is preserved by the dedicated subtest below.
		op.TextStage.currentStage = ""
		work := freezeTextWork(op.ID, session, time.Now().Add(-time.Second), context.Background())

		h.engine.mu.Lock()
		h.engine.freezeWorkLocked(work)
		h.engine.mu.Unlock()

		if op.Outcome != OutcomePartial {
			t.Fatalf("frozen outcome = %q, want partial", op.Outcome)
		}
		if op.Error == nil || op.Error.Code != protocol.CodeTextSubmitNotExecuted {
			t.Fatalf("frozen error = %+v, want text_submit_not_executed", op.Error)
		}
		requireControlledMessage(t, op.Error.Message, slimMsgTextSubmitNotExecuted,
			"PfreezeDeadline", "PRIVACY_CANARY")
		requireFrozenSubmitDetails(t, op.Error, "submit", "deadline_exceeded", "not_attempted")
	})

	t.Run("verify_stage_is_preserved_on_deadline_and_revocation", func(t *testing.T) {
		for _, revoked := range []bool{false, true} {
			name := "deadline"
			if revoked {
				name = "revoked"
			}
			t.Run(name, func(t *testing.T) {
				h := newHarness(t)
				h.startSession()
				op, session := newClaimedTextOperation(t, h, "PfreezeVerify"+name, true)
				op.TextStage.write = protocol.TextInputExecuted
				op.TextStage.dispatchWrite = textDispatchDispatched
				op.TextStage.currentStage = textStageVerify
				ctx, cancel := context.WithCancel(context.Background())
				deadline := time.Now().Add(-time.Second)
				if revoked {
					cancel()
					deadline = time.Now().Add(time.Minute)
				} else {
					t.Cleanup(cancel)
				}
				work := freezeTextWork(op.ID, session, deadline, ctx)

				h.engine.mu.Lock()
				h.engine.freezeWorkLocked(work)
				h.engine.mu.Unlock()

				wantCode, wantReason := protocol.CodeTextSubmitNotExecuted, "deadline_exceeded"
				if revoked {
					wantCode, wantReason = protocol.CodeStopped, "authorization_revoked"
				}
				if op.Error == nil || op.Error.Code != wantCode {
					t.Fatalf("frozen error = %+v, want %s", op.Error, wantCode)
				}
				if revoked {
					requireControlledMessage(t, op.Error.Message, "原工作已撤销")
				} else {
					// The proposal places the budget-freeze construction under
					// §4.3 #7 even when the preserved timely stage is verify.
					requireControlledMessage(t, op.Error.Message, slimMsgTextSubmitNotExecuted,
						"PfreezeVerify"+name, "PRIVACY_CANARY")
				}
				requireFrozenSubmitDetails(t, op.Error, "verify", wantReason, "not_attempted")
			})
		}
	})

	t.Run("revoked_session_is_control_revoked", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PfreezeRevoked", true)
		op.TextStage.write = protocol.TextInputExecuted
		op.TextStage.dispatchWrite = textDispatchDispatched
		op.TextStage.currentStage = textStageSubmit
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		work := freezeTextWork(op.ID, session, time.Now().Add(time.Minute), ctx)

		h.engine.mu.Lock()
		h.engine.freezeWorkLocked(work)
		h.engine.mu.Unlock()

		if op.Outcome != OutcomePartial {
			t.Fatalf("revoked frozen outcome = %q, want partial", op.Outcome)
		}
		if op.Error == nil || op.Error.Code != protocol.CodeStopped {
			t.Fatalf("revoked frozen error = %+v, want control_revoked", op.Error)
		}
		requireFrozenSubmitDetails(t, op.Error, "submit", "authorization_revoked", "not_attempted")
	})

	t.Run("wrong_display_generation_is_not_a_timeout", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PfreezeGeneration", true)
		op.TextStage.write = protocol.TextInputExecuted
		op.TextStage.dispatchWrite = textDispatchDispatched
		op.TextStage.currentStage = textStageSubmit
		work := freezeTextWork(op.ID, session, time.Now().Add(-time.Second), context.Background())

		h.engine.mu.Lock()
		h.engine.session.Display.Generation = "regenerated"
		h.engine.freezeWorkLocked(work)
		h.engine.mu.Unlock()

		if op.Outcome != OutcomePartial {
			t.Fatalf("generation-mismatch frozen outcome = %q, want partial", op.Outcome)
		}
		if op.Error == nil || op.Error.Code != protocol.CodeStopped {
			t.Fatalf("generation-mismatch frozen error = %+v, want control_revoked", op.Error)
		}
		requireFrozenSubmitDetails(t, op.Error, "submit", "authorization_revoked", "not_attempted")
	})

	t.Run("unconfirmed_write_stays_uncertain", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PfreezeUncertain", true)
		op.TextStage.write = protocol.TextInputUncertain
		op.TextStage.dispatchWrite = textDispatchUnknown
		op.TextStage.currentStage = textStageWrite
		work := freezeTextWork(op.ID, session, time.Now().Add(-time.Second), context.Background())

		h.engine.mu.Lock()
		h.engine.freezeWorkLocked(work)
		h.engine.mu.Unlock()

		if op.Outcome != OutcomeUncertain {
			t.Fatalf("unconfirmed write frozen outcome = %q, want uncertain", op.Outcome)
		}
		if op.Error == nil || op.Error.Code != protocol.CodeTextResultUnknown {
			t.Fatalf("unconfirmed write frozen error = %+v, want text_result_uncertain", op.Error)
		}
	})
}

func freezeTextWork(operationID string, session *sessionState, deadline time.Time,
	ctx context.Context) *workState {
	return &workState{
		OperationID: operationID, Agent: "agent", Kind: WorkAct,
		SessionEpoch: session.Epoch, Start: time.Now(), Deadline: deadline, Ctx: ctx,
	}
}

func requireFrozenSubmitDetails(t *testing.T, public *protocol.Error, stage, reason, submit string) {
	t.Helper()
	if public.Details == nil {
		t.Fatalf("frozen error has no details: %+v", public)
	}
	if public.Details["stage"] != stage || public.Details["reason"] != reason {
		t.Fatalf("frozen details = %+v, want stage=%s reason=%s", public.Details, stage, reason)
	}
	dispatch, ok := public.Details["dispatch"].(map[string]any)
	if !ok || dispatch["submit"] != submit {
		t.Fatalf("frozen dispatch = %#v, want submit=%s", public.Details["dispatch"], submit)
	}
}

// TestPlanRecoveryPartialKeepsObserveBase proves the planner produces the
// exact partial text verification recovery, and STOP always overrides it.
func TestPlanRecoveryPartialKeepsObserveBase(t *testing.T) {
	t.Run(protocol.CodeTextSubmitNotExecuted, func(t *testing.T) {
		got := planRecoveryFor(recoveryFacts{
			Tool:            "act",
			ActAction:       "text",
			ErrorCode:       protocol.CodeTextSubmitNotExecuted,
			Phase:           "partial",
			Outcome:         OutcomePartial,
			Claimed:         true,
			OrigSessionLive: true,
			ObserveTargetP:  "Pstart",
		})
		want := protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("Pstart"), msgActTextSubmitNotExec)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("partial recovery = %+v, want %+v", got, want)
		}
	})
	t.Run(protocol.CodeStopped, func(t *testing.T) {
		got := planRecoveryFor(recoveryFacts{
			Tool:            "act",
			ActAction:       "text",
			ErrorCode:       protocol.CodeStopped,
			Phase:           "partial",
			Outcome:         OutcomePartial,
			Claimed:         true,
			OrigSessionStop: true,
			ObserveTargetP:  "Pstart",
		})
		want := protocol.RecoveryStop("")
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("stopped partial recovery = %+v, want %+v", got, want)
		}
	})
}

// TestApplyLiveTextRecoveryPartialOmissionRules proves the result-level
// projection checks live observation authority, keeps a failed read-only
// placeholder, computes recovery dynamically without mutating op, and lets
// live blockers suppress observe calls.
func TestApplyLiveTextRecoveryPartialOmissionRules(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	e := h.engine
	newPartialOp := func(t *testing.T) (*operationState, *observationState) {
		t.Helper()
		op, _ := newClaimedTextOperation(t, h, "PlivePartial", true)
		op.State = OperationFinished
		op.Outcome = OutcomePartial
		op.Error = protocol.NewError(409, protocol.CodeTextSubmitNotExecuted, "写入已证、提交未派发").Public()
		op.TextStage.write = protocol.TextInputExecuted
		op.TextStage.submit = protocol.TextInputNotExecuted
		op.TextStage.dispatchWrite = textDispatchDispatched
		op.TextStage.currentStage = textStageSubmit
		e.mu.Lock()
		current := e.current
		e.mu.Unlock()
		return op, current
	}

	t.Run("valid_current_ready_observation_checks_without_observe", func(t *testing.T) {
		op, current := newPartialOp(t)
		result := &protocol.Result{Observation: &protocol.Observation{ID: current.ID, Status: "complete"}}
		now := time.Now()
		e.mu.Lock()
		e.applyLiveTextRecoveryLocked(op, result, now)
		result.Recovery = e.projectFirstResponseRecoveryLocked(op, result, now)
		e.mu.Unlock()
		requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextSubmitNotExec)
		if result.Observation == nil || result.Observation.ID != current.ID {
			t.Fatalf("valid observation was dropped: %+v", result.Observation)
		}
	})

	t.Run("replayed_view_projects_observe_without_delivered_o", func(t *testing.T) {
		op, _ := newPartialOp(t)
		result := &protocol.Result{}
		now := time.Now()
		e.mu.Lock()
		e.applyLiveTextRecoveryLocked(op, result, now)
		result.Recovery = e.projectReplayRecoveryLocked(op, result, now, true, statusWaitMeta{})
		e.mu.Unlock()
		requireRecoveryCall(t, result, protocol.RecoveryCallObserve(start.OperationID), msgActTextSubmitNotExec)
	})

	t.Run("failed_placeholder_is_kept_and_projects_observe", func(t *testing.T) {
		op, _ := newPartialOp(t)
		result := &protocol.Result{
			Observation: &protocol.Observation{Status: "failed", Missing: []string{"tree"}},
		}
		now := time.Now()
		e.mu.Lock()
		e.applyLiveTextRecoveryLocked(op, result, now)
		result.Recovery = e.projectFirstResponseRecoveryLocked(op, result, now)
		e.mu.Unlock()
		if result.Observation == nil || result.Observation.Status != "failed" {
			t.Fatalf("failed placeholder was dropped: %+v", result.Observation)
		}
		requireRecoveryCall(t, result, protocol.RecoveryCallObserve(start.OperationID), msgActTextSubmitNotExec)
	})

	t.Run("stale_identity_is_removed_in_the_same_lock", func(t *testing.T) {
		op, _ := newPartialOp(t)
		result := &protocol.Result{
			Observation: &protocol.Observation{ID: "O-stale", Status: "complete"},
		}
		now := time.Now()
		e.mu.Lock()
		e.applyLiveTextRecoveryLocked(op, result, now)
		result.Recovery = e.projectFirstResponseRecoveryLocked(op, result, now)
		e.mu.Unlock()
		if result.Observation != nil {
			t.Fatalf("stale observation was kept: %+v", result.Observation)
		}
		requireRecoveryCall(t, result, protocol.RecoveryCallObserve(start.OperationID), msgActTextSubmitNotExec)
	})

	t.Run("ledger_blocker_suppresses_observe_call", func(t *testing.T) {
		op, current := newPartialOp(t)
		result := &protocol.Result{
			Observation: &protocol.Observation{ID: current.ID, Status: "complete"},
		}
		now := time.Now()
		e.mu.Lock()
		e.ledgerUnsafe = true
		e.applyLiveTextRecoveryLocked(op, result, now)
		result.Recovery = e.projectFirstResponseRecoveryLocked(op, result, now)
		e.mu.Unlock()
		e.mu.Lock()
		e.ledgerUnsafe = false
		e.mu.Unlock()
		requireRecoveryAction(t, result, protocol.RecoveryActionCheck, msgActTextSubmitNotExec)
		if result.BlockingCode != "ledger_unavailable" {
			t.Fatalf("ledger-unsafe blocking_code = %q", result.BlockingCode)
		}
	})
}

// TestPublishTextPartialCaptureRejectsOtherDisplayInstance proves a reused
// after-write frame from another display instance or generation is never
// republished as this session's observation: the guard runs before any
// projection, so no tree work happens and the caller falls back to a standard
// capture.
func TestPublishTextPartialCaptureRejectsOtherDisplayInstance(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	e := h.engine
	workCtx := generationContextFor(e)
	e.mu.Lock()
	session := *e.session
	work := &workState{
		OperationID: "PpartialStale", Agent: "agent", Kind: WorkAct,
		SessionEpoch: session.Epoch, Start: time.Now(),
		Deadline: time.Now().Add(time.Minute), Ctx: workCtx,
	}
	e.work = work
	e.mu.Unlock()
	t.Cleanup(func() {
		e.mu.Lock()
		if e.work == work {
			e.work = nil
		}
		e.mu.Unlock()
	})

	stale := device.Capture{
		Display:    device.Display{ID: session.Display.ID, Generation: "other-generation", Width: session.Display.Width, Height: session.Display.Height},
		Foreground: device.Foreground{State: device.ForegroundPresent, Package: "com.example"},
		Nodes:      []device.RawNode{{Index: 0, Parent: -1, DisplayID: session.Display.ID, Visible: true}},
	}
	public, stopped := e.publishTextPartialCapture(work, &session, stale)
	if public != nil || stopped != nil {
		t.Fatalf("stale-display frame was published or stopped: public=%+v stopped=%+v", public, stopped)
	}
}

// TestActTextPartialObservationFailureKeepsObserveRecovery proves a partial
// delivery whose post observation cannot be read still reports the confirmed
// write, attaches only the failed read-only placeholder and keeps the persisted
// observe(P, retired) recovery instead of omitting it.
func TestActTextPartialObservationFailureKeepsObserveRecovery(t *testing.T) {
	bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	h, dev, obsRef, ref := newTextEvidenceHarness(t, bounds)
	h.device.scriptCaptures(textFlowBuild(0, bounds, "", false),
		textFlowBuild(0, bounds, "", true))
	dev.setSteps = []textSetStep{{result: exactText("hello")}}
	dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 2}}}
	dev.setHook = func() {
		h.device.mu.Lock()
		h.device.captureErrs = true
		h.device.mu.Unlock()
	}
	h.sync(nil, nil)
	trueValue := true
	result := h.actWith(t, "PtextPartialNoObservation", textFlowRequest(obsRef, ref, "hello", &trueValue))
	if result.Outcome != OutcomePartial || result.Error == nil ||
		result.Error.Code != protocol.CodeTextSubmitNotExecuted {
		t.Fatalf("result = %+v, want partial/text_submit_not_executed", result)
	}
	if result.Observation == nil || result.Observation.Status != "failed" ||
		result.Observation.ID != "" {
		t.Fatalf("observation = %+v, want a failed read-only placeholder without id", result.Observation)
	}
	if result.TextInput == nil || result.TextInput.Write != protocol.TextInputExecuted ||
		result.TextInput.Submit != protocol.TextInputNotExecuted {
		t.Fatalf("text_input = %+v, want write executed / submit not_executed", result.TextInput)
	}
	requireRecoveryCall(t, result, protocol.RecoveryCallObserve(h.engine.session.Origin), msgActTextSubmitNotExec)
}

// TestActTextRejectsSubmitRefWithoutAutoSubmitTrue proves invalid submit values
// are rejected before claiming O, so no write, tap or ENTER is dispatched and O stays ready.
func TestActTextRejectsSubmitRefWithoutAutoSubmitTrue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		submit string
	}{
		{name: "empty", submit: ""},
		{name: "wrong_case", submit: "Enter_Key"},
		{name: "leading_zero", submit: "n0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
			h, dev, obsRef, ref := newTextFlowHarness(t, bounds)
			request := textFlowRequest(obsRef, ref, "draft", nil)
			request.Operation.Submit, request.Operation.HasSubmit = tc.submit, true
			result, apiErr := h.engine.Act(context.Background(), "agent", "PtextRejectSubmitRef", request)
			if apiErr == nil || apiErr.Code != protocol.CodeInvalidRequest || result != nil {
				t.Fatalf("rejected submit result=%+v err=%+v, want invalid_request", result, apiErr)
			}
			if dev.keyCalls != 0 || dev.setCalls != 0 || len(dev.recordedTaps()) != 0 {
				t.Fatalf("rejected submit touched device: keys=%d sets=%d taps=%v",
					dev.keyCalls, dev.setCalls, dev.recordedTaps())
			}
			requireReadyObservation(t, h, obsRef)
		})
	}
}

// TestPartialTextAuthorityClassification pins the one classification used by the
// partial terminal: a live same-generation session whose own work budget expired
// is a deadline, never a revocation; a cancelled context, a wrong work position
// or an ended session is a revocation.
func TestPartialTextAuthorityClassification(t *testing.T) {
	classify := func(t *testing.T, prepare func(*Engine, *sessionState, *workState)) (bool, bool) {
		t.Helper()
		h := newHarness(t)
		h.startSession()
		e := h.engine
		_, session := newClaimedTextOperation(t, h, "Pauthority", true)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		work := &workState{
			OperationID: "Pauthority", Agent: "agent", Kind: WorkAct,
			SessionEpoch: session.Epoch, Start: time.Now(),
			Deadline: time.Now().Add(time.Minute), Ctx: ctx,
		}
		e.mu.Lock()
		e.work = work
		prepare(e, session, work)
		revoked, deadline := e.textDeliveryAuthorityLocked(work, time.Now())
		e.work = nil
		e.mu.Unlock()
		return revoked, deadline
	}

	t.Run("live_session_deadline_is_timeout", func(t *testing.T) {
		revoked, deadline := classify(t, func(_ *Engine, _ *sessionState, work *workState) {
			work.Deadline = time.Now().Add(-time.Second)
		})
		if revoked || !deadline {
			t.Fatalf("classification revoked=%t deadline=%t, want deadline only", revoked, deadline)
		}
	})

	t.Run("expired_context_deadline_is_timeout", func(t *testing.T) {
		revoked, deadline := classify(t, func(_ *Engine, _ *sessionState, work *workState) {
			ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			t.Cleanup(cancel)
			work.Ctx = ctx
		})
		if revoked || !deadline {
			t.Fatalf("classification revoked=%t deadline=%t, want deadline only", revoked, deadline)
		}
	})

	t.Run("cancelled_context_is_revocation", func(t *testing.T) {
		revoked, deadline := classify(t, func(_ *Engine, _ *sessionState, work *workState) {
			ctx, cancelFn := context.WithCancel(work.Ctx)
			cancelFn()
			work.Ctx = ctx
		})
		if !revoked || deadline {
			t.Fatalf("classification revoked=%t deadline=%t, want revocation only", revoked, deadline)
		}
	})

	t.Run("ended_session_is_revocation", func(t *testing.T) {
		revoked, deadline := classify(t, func(e *Engine, _ *sessionState, _ *workState) {
			e.session.State = SessionEnded
		})
		if !revoked || deadline {
			t.Fatalf("classification revoked=%t deadline=%t, want revocation only", revoked, deadline)
		}
	})

	t.Run("display_generation_change_is_revocation", func(t *testing.T) {
		revoked, deadline := classify(t, func(e *Engine, _ *sessionState, work *workState) {
			e.session.Display.Generation = "regenerated"
			work.Deadline = time.Now().Add(-time.Second)
		})
		if !revoked || deadline {
			t.Fatalf("classification revoked=%t deadline=%t, want revocation only", revoked, deadline)
		}
	})

	t.Run("lost_work_position_is_revocation", func(t *testing.T) {
		revoked, deadline := classify(t, func(e *Engine, _ *sessionState, _ *workState) {
			e.work = nil
		})
		if !revoked || deadline {
			t.Fatalf("classification revoked=%t deadline=%t, want revocation only", revoked, deadline)
		}
	})
}

// TestActTextPartialLiveDeadlineReportsSubmitNotExecuted proves a confirmed
// write whose submission never left the engine while the live session only ran
// out of its own work budget is the bounded partial timeout: 409
// text_submit_not_executed, no published observation, and the persisted
// observe(P, retired) recovery base. It is never mistaken for control_revoked.
func TestActTextPartialLiveDeadlineReportsSubmitNotExecuted(t *testing.T) {
	bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	h, dev, obsRef, ref := newTextEvidenceHarness(t, bounds)
	h.device.scriptCaptures(textFlowBuild(0, bounds, "", false),
		textFlowBuild(0, bounds, "", true))
	dev.setSteps = []textSetStep{{result: exactText("hello")}}
	dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 2}}}
	dev.setHook = func() {
		h.engine.mu.Lock()
		if h.engine.work != nil {
			h.engine.work.Deadline = time.Now().Add(-time.Second)
		}
		h.engine.mu.Unlock()
	}
	trueValue := true
	result := h.actWith(t, "PtextPartialDeadline", textFlowRequest(obsRef, ref, "hello", &trueValue))
	if result.Outcome != OutcomePartial || result.Error == nil ||
		result.Error.Code != protocol.CodeTextSubmitNotExecuted {
		t.Fatalf("result = %+v, want partial/text_submit_not_executed", result)
	}
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "submit")
	requireTextDetail(t, details, "reason", "deadline_exceeded")
	requireControlledMessage(t, result.Error.Message, slimMsgTextSubmitNotExecuted,
		"hello", "different", "PtextPartialDeadline", "agent")
	if result.Observation != nil {
		t.Fatalf("work-deadline partial published an observation: %+v", result.Observation)
	}
	requireRecoveryCall(t, result, protocol.RecoveryCallObserve(h.engine.session.Origin), msgActTextSubmitNotExec)
}
