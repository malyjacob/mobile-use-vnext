package engine

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// textRelaxationInput is one editable input fixture whose own Text and
// focus-dependent tap capabilities can change between frames.
func textRelaxationInput(display device.Display, text string, clickable, longClickable bool) device.Capture {
	bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	input := revalEditText(1, 0, 1, display.ID, bounds, text, "", "editor", true)
	input.Clickable, input.HasClickable = clickable, true
	input.LongClickable, input.HasLongClick = longClickable, true
	return revalCapture(display, revalRoot(display.ID, 1), input)
}

func textRelaxationStep(text string, clickable, longClickable bool) captureStep {
	return proposalCaptureStep(func(display device.Display) device.Capture {
		return textRelaxationInput(display, text, clickable, longClickable)
	})
}

// TestActTextRevalidationRelaxesEditableValueAndTapCapabilities proves a text
// target revalidation accepts the field's own value and its focus-dependent
// Clickable/LongClickable flips on the first frame, without a transient retry.
func TestActTextRevalidationRelaxesEditableValueAndTapCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name               string
		oldText, freshText string
		oldClickable       bool
		freshClickable     bool
		oldLongClick       bool
		freshLongClick     bool
		write              string
	}{
		{name: "value_changed", oldText: "old value", freshText: "new value",
			oldClickable: true, freshClickable: true, oldLongClick: true, freshLongClick: true, write: "typed"},
		{name: "empty_to_value", oldText: "", freshText: "query",
			oldClickable: true, freshClickable: true, oldLongClick: true, freshLongClick: true, write: "query"},
		{name: "capabilities_flipped", oldText: "same", freshText: "same",
			oldClickable: true, freshClickable: false, oldLongClick: true, freshLongClick: false, write: "same"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, rec := newRevalHarness(t)
			h.device.scriptCaptures(textRelaxationStep(tc.oldText, tc.oldClickable, tc.oldLongClick))
			start := h.startSession()
			input := mustFindFirstNodeWithAction(t, currentTree(t, h.engine).Root, protocol.ActionText)
			h.device.scriptCaptures(textRelaxationStep(tc.freshText, tc.freshClickable, tc.freshLongClick))
			revalidationCaptures := 0
			rec.onCapture = func(_ context.Context, _ device.Display) (device.Capture, error, bool) {
				if len(rec.recordedSetTextTargets()) == 0 {
					revalidationCaptures++
				}
				return device.Capture{}, nil, false
			}
			writeOnly := false
			result := h.actWith(t, "Ptextrelax", textFlowRequest(
				start.Observation.ID, input.Ref, tc.write, &writeOnly))
			proposalRequireExecuted(t, result)
			if result.AutoRecovery != nil {
				t.Fatalf("relaxed text revalidation invented recovery: %+v", result.AutoRecovery)
			}
			if revalidationCaptures != 1 {
				t.Fatalf("revalidation captures = %d, want one", revalidationCaptures)
			}
			if writes := rec.recordedSetTextTargets(); len(writes) != 1 || writes[0].text != tc.write {
				t.Fatalf("writes = %+v, want one write of %q", writes, tc.write)
			}
			if len(h.device.taps) != 0 {
				t.Fatalf("already-focused input was re-tapped: %v", h.device.taps)
			}
		})
	}
}

// TestActTapLikeRevalidationStaysStrictForEditableText is the reverse control:
// the same changed field is not an identity match under the ordinary tap-like
// policy, which is what a tap/long_press would use.
func TestActTapLikeRevalidationStrictRejectsChangedEditableText(t *testing.T) {
	display := targetProofDisplay()
	oldCapture := textRelaxationInput(display, "old value", true, true)
	freshCapture := textRelaxationInput(display, "new value", true, true)
	want := &oldCapture.Nodes[1]
	if match, state := matchActTargetWithOptions(context.Background(), nil,
		&oldCapture, &freshCapture, want, defaultActMatchOptions()); state != actProbeNone {
		t.Fatalf("strict policy state = %v match = %+v, want none", state, match)
	}
	match, state := matchActTargetWithOptions(context.Background(), nil,
		&oldCapture, &freshCapture, want, actMatchOptionsForOperation("text"))
	if state != actProbeUnique || match.raw != &freshCapture.Nodes[1] {
		t.Fatalf("text policy state = %v match = %+v, want the fresh editor", state, match)
	}
}

// TestActCoordinateTextRevalidationRelaxesEditableValue proves the coordinate
// text path applies the same policy through the point proof.
func TestActCoordinateTextRevalidationRelaxesEditableValue(t *testing.T) {
	h := newHarness(t)
	h.device.scriptCaptures(textRelaxationStep("old value", true, true))
	start := h.startSession()
	h.device.scriptCaptures(textRelaxationStep("new value", true, true))
	request := &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{
			Type:       "text",
			Text:       "new value",
			Target:     &protocol.Target{X: 500, Y: 350},
			AutoSubmit: false, HasAutoSubmit: true,
		},
	}
	result := h.actWith(t, "Ptextpointrelax", request)
	proposalRequireExecuted(t, result)
	if result.AutoRecovery != nil {
		t.Fatalf("coordinate text revalidation invented recovery: %+v", result.AutoRecovery)
	}
}

// TestPointProofTextOptionsOnlyRelaxEditableNodes pins the both-editable guard
// of the coordinate policy at the edge rule itself.
func TestPointProofTextOptionsOnlyRelaxEditableNodes(t *testing.T) {
	display := targetProofDisplay()
	oldCapture := textRelaxationInput(display, "old value", true, true)
	freshCapture := textRelaxationInput(display, "new value", true, true)
	oldIndex := 1
	newIndex := 1
	proof := newPointProof(context.Background(), nil, &oldCapture, &freshCapture,
		freshCapture.Display.Bounds(), actMatchOptionsForOperation("text"))
	if compatible, complete := proof.pointTargetNodeCompatible(oldIndex, newIndex, 500, 350); !compatible || !complete {
		t.Fatalf("text point edge = (%v, %v), want the changed editable value accepted", compatible, complete)
	}
	strict := newPointProof(context.Background(), nil, &oldCapture, &freshCapture,
		freshCapture.Display.Bounds(), defaultActMatchOptions())
	if compatible, complete := strict.pointTargetNodeCompatible(oldIndex, newIndex, 500, 350); compatible || !complete {
		t.Fatalf("strict point edge = (%v, %v), want the changed value rejected", compatible, complete)
	}

	// A non-editable carrier never receives the text relaxation.
	oldButton := revalButton(1, 0, 1, display.ID,
		device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}, "Refresh (2)", "", "refresh")
	capabilityFlip := oldButton
	capabilityFlip.Clickable, capabilityFlip.HasClickable = false, true
	textChange := oldButton
	textChange.Text = "Refresh (3)"
	oldNode := &oldButton
	if same, capChanged := sameNonCapabilityStructure(oldNode, &capabilityFlip,
		actMatchOptionsForOperation("text")); !same || !capChanged {
		t.Fatalf("non-editable capability flip = (%v, %v), want identity with a capability change", same, capChanged)
	}
	if compatible, _ := sameStructureForAct(oldNode, &capabilityFlip,
		actMatchOptionsForOperation("text")); compatible {
		t.Fatal("non-editable capability change was relaxed")
	}
	if compatible, _ := sameStructureForAct(oldNode, &textChange,
		actMatchOptionsForOperation("text")); compatible {
		t.Fatal("non-editable own text change was relaxed")
	}
	if compatible, _ := sameStructureForAct(oldNode, &oldButton,
		actMatchOptionsForOperation("text")); !compatible {
		t.Fatal("an unchanged non-editable node lost the strict baseline comparison")
	}
}

// TestActTapAndLongPressKeepStrictOwnTextComparison proves main revalidation
// still compares ordinary tap/long_press own text strictly, while a numeric
// count update may be recovered by the N3/resource-id zero-dispatch rebind and a
// business-word flip is never recovered.
func TestActTapAndLongPressKeepStrictOwnTextComparison(t *testing.T) {
	for _, kind := range []string{"tap", "long_press"} {
		t.Run(kind+"/business_word_flip_rejected", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarnessWithLogger(t, false, nil)
				bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
				page := func(text string) captureStep {
					return proposalCaptureStep(func(display device.Display) device.Capture {
						button := revalButton(1, 0, 1, display.ID, bounds, text, "", "refresh")
						return revalCapture(display, revalRoot(display.ID, 1), button)
					})
				}
				h.device.scriptCaptures(page("Refresh"))
				start := h.startSession()
				button := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "Refresh")
				h.device.scriptCaptures(page("Cancel"))
				request := h.tapRefRequest(t, start.Observation.ID, button.Ref)
				request.Operation.Type = kind
				result := h.actWith(t, "Pstrict"+kind, request)
				requireActRejectionDetails(t, result, kind, button.Ref, targetChangedReasonTargetMissing)
				requireRecoveryAttempts(t, result, protocol.AutoRecoveryContainerRebind, protocol.AutoRecoveryTransientRetry)
				proposalRequireNoDispatch(t, h)
			})
		})
		t.Run(kind+"/numeric_count_rebound", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarnessWithLogger(t, false, nil)
				bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
				page := func(text string) captureStep {
					return proposalCaptureStep(func(display device.Display) device.Capture {
						button := revalButton(1, 0, 1, display.ID, bounds, text, "", "refresh")
						return revalCapture(display, revalRoot(display.ID, 1), button)
					})
				}
				h.device.scriptCaptures(page("Refresh (2)"))
				start := h.startSession()
				button := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "Refresh (2)")
				h.device.scriptCaptures(page("Refresh (3)"))
				request := h.tapRefRequest(t, start.Observation.ID, button.Ref)
				request.Operation.Type = kind
				result := h.actWith(t, "Pn3"+kind, request)
				proposalRequireExecuted(t, result)
				if result.AutoRecovery == nil ||
					result.AutoRecovery.Strategy != protocol.AutoRecoveryContainerRebind ||
					result.AutoRecovery.Attempts != 1 || result.AutoRecovery.OriginalRef != button.Ref ||
					result.AutoRecovery.RecoveredRef == "" {
					t.Fatalf("auto_recovery = %+v, want container_rebind recovery", result.AutoRecovery)
				}
				if len(h.device.taps) != 1 {
					t.Fatalf("expected one rebound tap, got %v", h.device.taps)
				}
			})
		})
	}
}

// TestActTextRejectedDiagnosticsSurviveValueChange proves the rejection
// diagnostics use the same text relaxation: a changed field that is now
// scope-blocked still names its blocking ref.
func TestActTextRejectedDiagnosticsSurviveValueChange(t *testing.T) {
	h := newHarness(t)
	bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	page := func(text string, overlay bool) captureStep {
		return proposalCaptureStep(func(display device.Display) device.Capture {
			input := revalEditText(1, 0, 1, display.ID, bounds, text, "", "editor", true)
			capture := revalCapture(display, revalRoot(display.ID, 1), input)
			if overlay {
				blocker := revalButton(0, 0, 0, display.ID, bounds, "Covering panel", "", "blocker")
				actRebindTestAppend(&capture, 1, blocker)
				other := revalEditText(0, 0, 0, display.ID,
					device.Rect{Left: 100, Top: 600, Right: 900, Bottom: 700},
					"", "Other editor", "other_editor", false)
				actRebindTestAppend(&capture, 0, other)
			}
			return capture
		})
	}
	h.device.scriptCaptures(page("old value", false))
	start := h.startSession()
	input := mustFindFirstNodeWithAction(t, currentTree(t, h.engine).Root, protocol.ActionText)
	h.device.scriptCaptures(page("new value", true))
	writeOnly := false
	result := h.actWith(t, "Ptextdiag", textFlowRequest(start.Observation.ID, input.Ref, "next", &writeOnly))
	requireActRejectionDetails(t, result, "text", input.Ref, targetChangedReasonScopeBlocked)
	requireDeliveredActBlocker(t, h, result, "Covering panel")
	if candidates, _ := result.Error.Details["candidates"].([]map[string]any); len(candidates) == 0 {
		t.Fatalf("scope_blocked diagnostics lost candidates: %+v", result.Error.Details)
	}
	proposalRequireNoDispatch(t, h)
}

// TestChangedPublicAncestorRefRelaxesChangedEditableValue pins the changed_ref
// attribution: a changed panel above an editor whose own value also changed is
// still named.
func TestChangedPublicAncestorRefRelaxesChangedEditableValue(t *testing.T) {
	display := targetProofDisplay()
	build := func(panelResource, text string) *device.Capture {
		panel := proposalNode(1, 0, 1, display,
			device.Rect{Left: 30, Top: 120, Right: 900, Bottom: 950}, "android.widget.FrameLayout", "")
		panel.ResourceID, panel.ResourceSet, panel.Children = panelResource, true, []int{2}
		input := revalEditText(2, 1, 2, display.ID,
			device.Rect{Left: 100, Top: 700, Right: 600, Bottom: 800}, text, "", "", false)
		capture := revalCapture(display, revalRoot(display.ID, 1), panel, input)
		return &capture
	}
	oldCapture, freshCapture := build("old_panel", "old value"), build("new_panel", "new value")
	oldProjection, err := (&testProjector{builder: observation.NewBuilder()}).Preview(oldCapture)
	if err != nil {
		t.Fatalf("old preview failed: %v", err)
	}
	obs := &observationState{Projection: oldProjection}
	if got := changedPublicAncestorRef(context.Background(), obs, freshCapture,
		&oldProjection.Capture.Nodes[2], actMatchOptionsForOperation("text")); got == "" {
		t.Fatal("relaxed changed_ref attribution found no changed ancestor")
	}
	if got := changedPublicAncestorRef(context.Background(), obs, freshCapture,
		&oldProjection.Capture.Nodes[2], defaultActMatchOptions()); got != "" {
		t.Fatalf("strict changed_ref attribution = %q, want none for a changed value", got)
	}
}

// TestActAttemptOneRebindAbortsOnNonTargetTerminal proves a terminal rebind
// guard error (here a display-generation change) stops immediately instead of
// sleeping 150ms or opening Attempt 2.
func TestActAttemptOneRebindAbortsOnNonTargetTerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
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
		began := time.Now()
		result := h.actWith(t, "Prebindterminal", h.tapRefRequest(t, start.Observation.ID, card.Ref))
		requireNotExecuted(t, result, protocol.CodeStopped)
		if elapsed := time.Since(began); elapsed != 0 {
			t.Fatalf("terminal rebind guard waited %s, want no retry delay", elapsed)
		}
		if result.AutoRecovery != nil {
			t.Fatalf("terminal rebind guard saved recovery: %+v", result.AutoRecovery)
		}
		proposalRequireNoDispatch(t, h)
	})
}

// TestAppendRecoveryAttemptKeepsFirstOrderAndDeduplicates pins the published
// recovery_attempted chronology.
func TestAppendRecoveryAttemptKeepsFirstOrderAndDeduplicates(t *testing.T) {
	got := appendRecoveryAttempt(nil, protocol.AutoRecoveryTextRebind)
	got = appendRecoveryAttempt(got, protocol.AutoRecoveryTransientRetry)
	got = appendRecoveryAttempt(got, protocol.AutoRecoveryTextRebind)
	want := []string{protocol.AutoRecoveryTextRebind, protocol.AutoRecoveryTransientRetry}
	if !slices.Equal(got, want) {
		t.Fatalf("recovery attempts = %v, want %v", got, want)
	}
}

// TestActTextRevalidationRejectsLostEditableIdentity proves the relaxation
// never survives the loss of the input's own hard identity: a fresh node that
// is no longer editable, is disabled or is password-protected stays a
// zero-dispatch capability rejection even when its value also changed.
func TestActTextRevalidationRejectsLostEditableIdentity(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*device.RawNode)
		reason string
	}{
		// A field that is no longer editable cannot be attributed through the
		// editable-value relaxation, so the value change makes it target_missing.
		{name: "not_editable", mutate: func(node *device.RawNode) { node.Editable = false },
			reason: targetChangedReasonTargetMissing},
		{name: "disabled", mutate: func(node *device.RawNode) {
			node.HasEnabled, node.Enabled = true, false
		}, reason: targetChangedReasonCapabilityChanged},
		{name: "password", mutate: func(node *device.RawNode) {
			node.HasPassword, node.Password = true, true
		}, reason: targetChangedReasonCapabilityChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				input := revalEditText(1, 0, 1, display.ID, bounds, "old value", "", "editor", true)
				return revalCapture(display, revalRoot(display.ID, 1), input)
			}))
			start := h.startSession()
			input := mustFindFirstNodeWithAction(t, currentTree(t, h.engine).Root, protocol.ActionText)
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				node := revalEditText(1, 0, 1, display.ID, bounds, "new value", "", "editor", true)
				tc.mutate(&node)
				return revalCapture(display, revalRoot(display.ID, 1), node)
			}))
			writeOnly := false
			result := h.actWith(t, "Ptextlost"+tc.name, textFlowRequest(
				start.Observation.ID, input.Ref, "next", &writeOnly))
			requireActRejectionDetails(t, result, "text", input.Ref, tc.reason)
			proposalRequireNoDispatch(t, h)
		})
	}
}

// TestActTextRevalidationDoesNotMaskOtherIdentityChange proves the relaxed
// Clickable flag cannot hide a changed resource: the fresh node is still
// rejected as target_missing, never reported as a capability-only change.
func TestActTextRevalidationDoesNotMaskOtherIdentityChange(t *testing.T) {
	h := newHarness(t)
	bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
	h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
		input := revalEditText(1, 0, 1, display.ID, bounds, "old value", "", "editor", true)
		return revalCapture(display, revalRoot(display.ID, 1), input)
	}))
	start := h.startSession()
	input := mustFindFirstNodeWithAction(t, currentTree(t, h.engine).Root, protocol.ActionText)
	h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
		node := revalEditText(1, 0, 1, display.ID, bounds, "new value", "", "other_editor", true)
		node.Clickable, node.HasClickable = false, true
		return revalCapture(display, revalRoot(display.ID, 1), node)
	}))
	writeOnly := false
	result := h.actWith(t, "Ptextmask", textFlowRequest(
		start.Observation.ID, input.Ref, "next", &writeOnly))
	requireActRejectionDetails(t, result, "text", input.Ref, targetChangedReasonTargetMissing)
	proposalRequireNoDispatch(t, h)
}
