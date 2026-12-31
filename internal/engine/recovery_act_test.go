package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func assertActRecovery(t *testing.T, name string, got, want *protocol.Recovery) {
	t.Helper()
	assertObserveRecovery(t, name, got, want)
}

func TestActVerify(t *testing.T) {
	const msg = "Check whether the action took effect before repeating it. It may still complete later."

	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "stop takes precedence over delivered effective O",
			f: recoveryFacts{
				OrigSessionStop:        true,
				DeliveredNewO:          "O10",
				DeliveredNewOEffective: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "first response with delivered effective O -> C",
			f: recoveryFacts{
				Replay:                 false,
				DeliveredNewO:          "O10",
				DeliveredNewOEffective: true,
				OrigSessionLive:        true,
				ObserveTargetP:         "P1",
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "first response with delivered ineffective O and live unblocked session -> O(s)",
			f: recoveryFacts{
				Replay:                 false,
				DeliveredNewO:          "O10",
				DeliveredNewOEffective: false,
				OrigSessionLive:        true,
				ObserveTargetP:         "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msg),
		},
		{
			name: "replay with live session and current O newer or same -> C",
			f: recoveryFacts{
				Replay:                true,
				OrigSessionLive:       true,
				CurrentOIsNewerOrSame: true,
				ObserveTargetP:        "P1",
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "replay without newer O and live unblocked session -> O(s)",
			f: recoveryFacts{
				Replay:                true,
				OrigSessionLive:       true,
				CurrentOIsNewerOrSame: false,
				ObserveTargetP:        "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msg),
		},
		{
			name: "original session gone -> C without session switch",
			f: recoveryFacts{
				OrigSessionLive: false,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P99",
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "missing ObserveTargetP -> C",
			f: recoveryFacts{
				OrigSessionLive: true,
				ObserveTargetP:  "",
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live ledger corrupt blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:   true,
				ObserveTargetP:    "P1",
				LiveLedgerCorrupt: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live ledger unavailable blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:       true,
				ObserveTargetP:        "P1",
				LiveLedgerUnavailable: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live recovering blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				LiveRecovering:  true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live device unavailable blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:       true,
				ObserveTargetP:        "P1",
				LiveDeviceUnavailable: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live control sync pending blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:        true,
				ObserveTargetP:         "P1",
				LiveControlSyncPending: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live control unavailable blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:        true,
				ObserveTargetP:         "P1",
				LiveControlUnavailable: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live device locked blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:  true,
				ObserveTargetP:   "P1",
				LiveDeviceLocked: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live device not awake blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:    true,
				ObserveTargetP:     "P1",
				LiveDeviceNotAwake: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live mode not selected blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:     true,
				ObserveTargetP:      "P1",
				LiveModeNotSelected: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live stop unavailable blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:     true,
				ObserveTargetP:      "P1",
				LiveStopUnavailable: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live work busy blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				LiveWorkBusy:    true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
		{
			name: "live shell pending blocks O(s) -> C",
			f: recoveryFacts{
				OrigSessionLive:  true,
				ObserveTargetP:   "P1",
				LiveShellPending: true,
			},
			want: protocol.RecoveryCheckMessage(msg),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := actVerify(tc.f, msg)
			assertActRecovery(t, tc.name, got, tc.want)
		})
	}
}

func TestPlanActRecovery_CommonOrder(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		// Step 1: STOP and pre-claim admission.
		{
			name: "stop overrides uncertain and delivered O",
			f: recoveryFacts{
				Tool:                   "act",
				ActAction:              "tap",
				OrigSessionStop:        true,
				Outcome:                OutcomeUncertain,
				DeliveredNewO:          "O5",
				DeliveredNewOEffective: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "stop overrides executed_revoked",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				OrigSessionStop: true,
				Outcome:         OutcomeExecuted,
				Phase:           "executed_revoked",
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "observation_not_found with own active session -> cross-session O(s)",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeObservationGone,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgObserveCrossSession),
		},
		{
			name: "observation_not_found without own active session -> S",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeObservationGone,
				SessionActive:   false,
				SessionOwnAgent: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "pre-claim device_busy with blocker -> B(b)",
			f: recoveryFacts{
				Tool:             "act",
				ActAction:        "tap",
				Outcome:          OutcomeNotExecuted,
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: "P9",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P9"), ""),
		},
		{
			name: "pre-claim device_busy without blocker -> W",
			f: recoveryFacts{
				Tool:      "act",
				ActAction: "tap",
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeDeviceBusy,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "pre-claim FIFO timeout -> C",
			f: recoveryFacts{
				Tool:      "act",
				ActAction: "tap",
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeDeviceBusy,
				Rec:       opRecoveryRecord{FIFOTimedOut: true},
			},
			want: protocol.RecoveryCheckMessage(msgFIFOWaitTimeout),
		},
		{
			name: "pre-claim observation_expired -> O(s)",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Outcome:        OutcomeNotExecuted,
				ErrorCode:      protocol.CodeObservationExpired,
				ObserveTargetP: "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "pre-claim observation_claimed with running claimer -> B(b)",
			f: recoveryFacts{
				Tool:         "act",
				ActAction:    "tap",
				Outcome:      OutcomeNotExecuted,
				ErrorCode:    protocol.CodeObservationClaimed,
				ClaimingOpID: "P12",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P12"), ""),
		},
		{
			name: "pre-claim device_locked -> U",
			f: recoveryFacts{
				Tool:      "act",
				ActAction: "tap",
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeDeviceLocked,
			},
			want: protocol.RecoveryUser(msgDeviceLocked),
		},
		{
			name: "pre-claim control_ui_on_virtual_display -> U",
			f: recoveryFacts{
				Tool:      "act",
				ActAction: "tap",
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeControlUI,
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},

		// Step 2: V verification (uncertain / action_completion_unknown).
		{
			name: "uncertain tap with delivered effective O -> C",
			f: recoveryFacts{
				Tool:                   "act",
				ActAction:              "tap",
				Claimed:                true,
				Outcome:                OutcomeUncertain,
				ErrorCode:              protocol.CodeActionUnknown,
				DeliveredNewO:          "O8",
				DeliveredNewOEffective: true,
				OrigSessionLive:        true,
				ObserveTargetP:         "P1",
			},
			want: protocol.RecoveryCheckMessage(msgActVerifyEffect),
		},
		{
			name: "uncertain tap without O on live unblocked session -> O(s)",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeUncertain,
				ErrorCode:       protocol.CodeActionUnknown,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgActVerifyEffect),
		},
		{
			name: "uncertain tap when work busy -> C (not O)",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeUncertain,
				ErrorCode:       protocol.CodeActionUnknown,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				LiveWorkBusy:    true,
			},
			want: protocol.RecoveryCheckMessage(msgActVerifyEffect),
		},
		{
			name: "action_completion_unknown warning triggers V even when executed",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeExecuted,
				Warnings:        []string{protocol.WarningActionCompletionUnknown},
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgActVerifyEffect),
		},
		{
			name: "uncertain is never misclassified as pre-claim admission error",
			f: recoveryFacts{
				Tool:             "act",
				ActAction:        "tap",
				Claimed:          true,
				Outcome:          OutcomeUncertain,
				ErrorCode:        protocol.CodeDeviceLocked,
				OrigSessionLive:  true,
				ObserveTargetP:   "P1",
				LiveDeviceLocked: true,
			},
			want: protocol.RecoveryCheckMessage(msgActVerifyEffect),
		},
		{
			name: "claimed text_target_uncertain delegates to text branch focus unconfirmed",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "text",
				Claimed:         true,
				Outcome:         OutcomeUncertain,
				ErrorCode:       protocol.CodeTextTargetUnknown,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgActTextFocusUnconfirmed),
		},

		// Step 3: Claimed but proven not dispatched.
		{
			name: "claimed control_ui_on_virtual_display -> U",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeControlUI,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "claimed display_unavailable -> S",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeDisplayUnavailable,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "claimed foreground_changed with delivered new O -> R new obs",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "key",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeForegroundChanged,
				DeliveredNewO:   "O11",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryRevise(msgActLocateInNewObs),
		},
		{
			name: "claimed foreground_unknown without O on live session -> O(s)",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "key",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeForegroundUnknown,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "claimed dynamic node_not_found without O on live session -> O(s)",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Claimed:           true,
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeNotFound,
				RequestOEffective: true,
				OrigSessionLive:   true,
				ObserveTargetP:    "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "claimed stale_screen without O on live session -> O(s)",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeStaleScreen,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "claimed target_changed replay with newer current O -> R latest obs",
			f: recoveryFacts{
				Tool:                  "act",
				ActAction:             "tap",
				Replay:                true,
				Claimed:               true,
				Outcome:               OutcomeNotExecuted,
				ErrorCode:             protocol.CodeTargetChanged,
				ErrorReason:           targetChangedReasonTargetMissing,
				OrigSessionLive:       true,
				CurrentOIsNewerOrSame: true,
				ObserveTargetP:        "P1",
			},
			want: protocol.RecoveryRevise(msgActLocateInLatestObs),
		},
		{
			name: "claimed target_changed replay without newer current O -> O(s)",
			f: recoveryFacts{
				Tool:                  "act",
				ActAction:             "tap",
				Replay:                true,
				Claimed:               true,
				Outcome:               OutcomeNotExecuted,
				ErrorCode:             protocol.CodeTargetChanged,
				ErrorReason:           targetChangedReasonTargetMissing,
				OrigSessionLive:       true,
				CurrentOIsNewerOrSame: false,
				ObserveTargetP:        "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "claimed target_changed session gone -> S",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeTargetChanged,
				OrigSessionLive: false,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},

		// Step 4: Pre-claim static rejections.
		{
			name: "static node_not_found with effective O -> R",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeNotFound,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActNodeNotFoundStatic),
		},
		{
			name: "static node_disabled with effective O -> R",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeDisabled,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActNodeDisabled),
		},
		{
			name: "static invalid_coordinates with effective O -> R",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeInvalidCoordinates,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActInvalidCoords),
		},
		{
			name: "static unclassified invalid_target (unknown kind) with effective O -> R generic",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "other",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeInvalidTarget,
				RequestOEffective: true,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryRevise(msgActInvalidTarget),
		},
		{
			name: "static rejection with expired O and live session -> O(s)",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeDisabled,
				RequestOEffective: false,
				OrigSessionLive:   true,
				ObserveTargetP:    "P1",
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "static rejection with expired O and ended session -> S",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Outcome:           OutcomeNotExecuted,
				ErrorCode:         protocol.CodeNodeDisabled,
				RequestOEffective: false,
				OrigSessionLive:   false,
				Rec:               opRecoveryRecord{RequestRef: "O3"},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},

		// Step 5 & 6: Executed.
		{
			name: "executed_revoked non-stop display_lost -> S",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Claimed:           true,
				Outcome:           OutcomeExecuted,
				Phase:             "executed_revoked",
				OrigSessionReason: "display_lost",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "executed_revoked non-stop client_end -> nil",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Claimed:           true,
				Outcome:           OutcomeExecuted,
				Phase:             "executed_revoked",
				OrigSessionReason: "client_end",
			},
			want: nil,
		},
		{
			name: "executed missing tree with read-only image (incl. act_watch storyboard) -> C",
			f: recoveryFacts{
				Tool:                   "act",
				ActAction:              "tap",
				Claimed:                true,
				Outcome:                OutcomeExecuted,
				Phase:                  "post_observation_failed",
				ActWatchRequested:      true,
				DeliveredReadOnlyImage: true,
				OrigSessionLive:        true,
				ObserveTargetP:         "P1",
				Rec:                    opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckMessage(msgReadOnlyImage),
		},
		{
			name: "executed missing tree without image on live session -> O(s)",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgActCheckCurrentNoRepeat),
		},
		{
			name: "executed missing tree without image and ended session -> C verify",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				OrigSessionLive: false,
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckMessage(msgStatusVerifyPrevEffect),
		},
		{
			name: "executed work_deadline without tree on live session -> O(s)",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeExecuted,
				Phase:           "work_deadline",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgActCheckCurrentNoRepeat),
		},
		{
			name: "executed missing tree with wait_for delegates to wait_for (valid earlier sample -> O(s))",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				WaitRequested:   true,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				Rec: opRecoveryRecord{
					ObsErrorCode:       protocol.CodeHierarchyFailed,
					WaitHadValidSample: true,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "executed missing tree with wait_for (no valid sample -> F(s))",
			f: recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				WaitRequested:   true,
				OrigSessionLive: true,
				SnapTargetRef:   "P1",
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("P1"), msgTreeVisualInspect),
		},
		{
			name: "executed missing tree with control_ui -> U",
			f: recoveryFacts{
				Tool:                   "act",
				ActAction:              "tap",
				Claimed:                true,
				Outcome:                OutcomeExecuted,
				Phase:                  "post_observation_failed",
				DeliveredReadOnlyImage: true,
				Rec:                    opRecoveryRecord{ObsErrorCode: protocol.CodeControlUI},
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "executed tree present with action_assumed warning -> C",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				Warnings:       []string{"action_assumed"},
			},
			want: protocol.RecoveryCheckMessage(msgActCheckRespondedControl),
		},
		{
			name: "executed tree present with ambiguous_point warning -> C",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				Warnings:       []string{"ambiguous_point"},
			},
			want: protocol.RecoveryCheckMessage(msgActCheckRespondedControl),
		},
		{
			name: "executed tree present with overlapped_point warning -> C",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				Warnings:       []string{"overlapped_point"},
			},
			want: protocol.RecoveryCheckMessage(msgActCheckRespondedControl),
		},
		{
			name: "executed tree present with overlapped_trajectory warning -> C",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "swipe",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				Warnings:       []string{"overlapped_trajectory"},
			},
			want: protocol.RecoveryCheckMessage(msgActCheckRespondedControl),
		},
		{
			name: "executed wait_for unknown empty tree without image -> F(o)",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				WaitRequested:  true,
				WaitCondition:  protocol.WaitConditionUnknown,
				Rec:            opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O9", WaitEmptyTree: true},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O9"), ""),
		},
		{
			name: "executed wait_for unknown empty tree with image -> C",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				DeliveredImage: true,
				WaitRequested:  true,
				WaitCondition:  protocol.WaitConditionUnknown,
				Rec: opRecoveryRecord{
					HasPublishedObs: true,
					PublishedObsID:  "O9",
					ImageRequested:  true,
					WaitEmptyTree:   true,
				},
			},
			want: protocol.RecoveryCheckMessage(msgWaitEmptyTreeImage),
		},
		{
			name: "executed tree present with image_stale -> F(o)",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				Rec: opRecoveryRecord{
					HasPublishedObs: true,
					PublishedObsID:  "O9",
					ImageRequested:  true,
					ImageErrorCode:  protocol.CodeImageStale,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O9"), ""),
		},
		{
			name: "executed with standalone act_watch failure and tree present -> nil",
			f: recoveryFacts{
				Tool:              "act",
				ActAction:         "tap",
				Claimed:           true,
				Outcome:           OutcomeExecuted,
				Phase:             "finished",
				HasObservation:    true,
				DeliveredNewO:     "O9",
				ActWatchRequested: true,
				ActWatchFailed:    true,
				Rec:               opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O9"},
			},
			want: nil,
		},
		{
			name: "normal executed -> nil",
			f: recoveryFacts{
				Tool:           "act",
				ActAction:      "tap",
				Claimed:        true,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O9",
				Rec:            opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O9"},
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planActRecovery(tc.f)
			assertActRecovery(t, tc.name, got, tc.want)
		})
	}
}

func TestPlanActRecovery_AllTargetChangedReasons(t *testing.T) {
	reasons := []string{
		targetChangedReasonChildChanged,
		targetChangedReasonTargetMissing,
		targetChangedReasonTargetAmbiguous,
		targetChangedReasonLineageChanged,
		targetChangedReasonCapabilityChanged,
		targetChangedReasonScrollScopeChanged,
		targetChangedReasonTrajectoryBlocked,
		targetChangedReasonScopeBlocked,
		targetChangedReasonPointChanged,
	}
	for _, reason := range reasons {
		t.Run(reason+"_first_with_O", func(t *testing.T) {
			f := recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeTargetChanged,
				ErrorReason:     reason,
				DeliveredNewO:   "O20",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			}
			assertActRecovery(t, reason, planActRecovery(f), protocol.RecoveryRevise(msgActLocateInNewObs))
		})
		t.Run(reason+"_first_no_O", func(t *testing.T) {
			f := recoveryFacts{
				Tool:            "act",
				ActAction:       "tap",
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeTargetChanged,
				ErrorReason:     reason,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			}
			assertActRecovery(t, reason, planActRecovery(f), protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""))
		})
	}
}
