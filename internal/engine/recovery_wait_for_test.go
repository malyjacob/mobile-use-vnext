package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanWaitForRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		// STOP priority.
		{
			name: "stop overrides read-only image and error",
			f: recoveryFacts{
				Tool:                   "wait_for",
				OrigSessionStop:        true,
				ErrorCode:              protocol.CodeHierarchyFailed,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryStop(""),
		},

		// Reference loss & admission follow observe.
		{
			name: "observation_not_found with own active session -> cross-session O(s)",
			f: recoveryFacts{
				Tool:            "wait_for",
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
				Tool:            "wait_for",
				ErrorCode:       protocol.CodeObservationGone,
				SessionActive:   false,
				SessionOwnAgent: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "device_busy -> W",
			f: recoveryFacts{
				Tool:      "wait_for",
				ErrorCode: protocol.CodeDeviceBusy,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},

		// Control UI / display conflicts priority.
		{
			name: "control_ui overrides read-only image",
			f: recoveryFacts{
				Tool:                   "wait_for",
				ErrorCode:              protocol.CodeControlUI,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "display_unavailable -> S",
			f: recoveryFacts{
				Tool:                   "wait_for",
				ErrorCode:              protocol.CodeDisplayUnavailable,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_conflict -> S",
			f: recoveryFacts{
				Tool:        "wait_for",
				ErrorCode:   protocol.CodeHierarchyFailed,
				ErrorReason: snapReasonDisplayConflict,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},

		// Final verification failed (no O published).
		{
			name: "verification requested image and both tree and image failed -> S",
			f: recoveryFacts{
				Tool:            "wait_for",
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				SnapTargetRef:   "P1",
				Rec: opRecoveryRecord{
					ImageRequested:     true,
					ObsErrorCode:       protocol.CodeHierarchyFailed,
					ImageErrorCode:     protocol.CodeImageCapture,
					WaitHadValidSample: true,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "verification image failed before tree read -> S",
			f: recoveryFacts{
				Tool:      "wait_for",
				ErrorCode: protocol.CodeImageCapture,
				Rec: opRecoveryRecord{
					ImageRequested: true,
					ImageErrorCode: protocol.CodeImageCapture,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "verification failed with delivered read-only image -> C",
			f: recoveryFacts{
				Tool:                   "wait_for",
				ErrorCode:              protocol.CodeHierarchyFailed,
				DeliveredReadOnlyImage: true,
				OrigSessionLive:        true,
				ObserveTargetP:         "P1",
				SnapTargetRef:          "P1",
				Rec: opRecoveryRecord{
					ImageRequested:     true,
					ObsErrorCode:       protocol.CodeHierarchyFailed,
					WaitHadValidSample: true,
				},
			},
			want: protocol.RecoveryCheckMessage(msgReadOnlyImage),
		},
		{
			name: "final frame hierarchy_unavailable without image after valid sample -> O(s)",
			f: recoveryFacts{
				Tool:            "wait_for",
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				SnapTargetRef:   "P1",
				Rec: opRecoveryRecord{
					ImageRequested:     false,
					ObsErrorCode:       protocol.CodeHierarchyFailed,
					WaitHadValidSample: true,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "persistent hierarchy_unavailable without image (no valid sample) -> F(s)",
			f: recoveryFacts{
				Tool:            "wait_for",
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				SnapTargetRef:   "P1",
				Rec: opRecoveryRecord{
					ImageRequested:     false,
					ObsErrorCode:       protocol.CodeHierarchyFailed,
					WaitHadValidSample: false,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("P1"), msgTreeVisualInspect),
		},
		{
			name: "tree_too_large without image -> F(s)",
			f: recoveryFacts{
				Tool:            "wait_for",
				ErrorCode:       protocol.CodeTreeTooLarge,
				OrigSessionLive: true,
				SnapTargetRef:   "P1",
				Rec: opRecoveryRecord{
					ImageRequested:     false,
					ObsErrorCode:       protocol.CodeTreeTooLarge,
					WaitHadValidSample: true,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("P1"), msgTreeVisualInspect),
		},

		// Final frame published (O delivered).
		{
			name: "reverse check same timeout: met -> nil",
			f: recoveryFacts{
				Tool:           "wait_for",
				HasObservation: true,
				DeliveredNewO:  "O10",
				WaitCondition:  protocol.WaitConditionMet,
				Rec:            opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O10"},
			},
			want: nil,
		},
		{
			name: "reverse check same timeout: unmet -> nil",
			f: recoveryFacts{
				Tool:           "wait_for",
				HasObservation: true,
				DeliveredNewO:  "O10",
				WaitCondition:  protocol.WaitConditionUnmet,
				Rec:            opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O10"},
			},
			want: nil,
		},
		{
			name: "reverse check same timeout: unknown with readable objects -> nil",
			f: recoveryFacts{
				Tool:           "wait_for",
				HasObservation: true,
				DeliveredNewO:  "O10",
				WaitCondition:  protocol.WaitConditionUnknown,
				Rec:            opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O10", WaitEmptyTree: false},
			},
			want: nil,
		},
		{
			name: "reverse check same timeout: unknown empty tree without image -> F(o)",
			f: recoveryFacts{
				Tool:           "wait_for",
				HasObservation: true,
				DeliveredNewO:  "O10",
				WaitCondition:  protocol.WaitConditionUnknown,
				Rec:            opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O10", WaitEmptyTree: true},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O10"), ""),
		},
		{
			name: "unknown empty tree without image on replay with live session -> F(s)",
			f: recoveryFacts{
				Tool:            "wait_for",
				Replay:          true,
				OrigSessionLive: true,
				SnapTargetRef:   "P1",
				WaitCondition:   protocol.WaitConditionUnknown,
				Rec:             opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O10", WaitEmptyTree: true},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("P1"), ""),
		},
		{
			name: "unknown empty tree with delivered image -> C",
			f: recoveryFacts{
				Tool:           "wait_for",
				HasObservation: true,
				DeliveredNewO:  "O10",
				DeliveredImage: true,
				WaitCondition:  protocol.WaitConditionUnknown,
				Rec: opRecoveryRecord{
					HasPublishedObs: true,
					PublishedObsID:  "O10",
					ImageRequested:  true,
					WaitEmptyTree:   true,
				},
			},
			want: protocol.RecoveryCheckMessage(msgWaitEmptyTreeImage),
		},
		{
			name: "unknown empty tree with requested image failed (stale) -> F(o)",
			f: recoveryFacts{
				Tool:           "wait_for",
				HasObservation: true,
				DeliveredNewO:  "O10",
				WaitCondition:  protocol.WaitConditionUnknown,
				Rec: opRecoveryRecord{
					HasPublishedObs: true,
					PublishedObsID:  "O10",
					ImageRequested:  true,
					ImageErrorCode:  protocol.CodeImageStale,
					WaitEmptyTree:   true,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O10"), ""),
		},
		{
			name: "normal tree with image_too_large output_budget -> R",
			f: recoveryFacts{
				Tool:           "wait_for",
				HasObservation: true,
				DeliveredNewO:  "O10",
				WaitCondition:  protocol.WaitConditionMet,
				Rec: opRecoveryRecord{
					HasPublishedObs:  true,
					PublishedObsID:   "O10",
					ImageRequested:   true,
					ImageErrorCode:   protocol.CodeImageTooLarge,
					ImageErrorSource: imgErrOutputBudget,
				},
			},
			want: protocol.RecoveryRevise(msgImageBudgetSmallerRegion),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planWaitForRecovery(tc.f)
			assertObserveRecovery(t, tc.name, got, tc.want)
			if got != nil && got.Call != nil && got.Call.Tool == "wait_for" {
				t.Fatalf("%s: wait_for must never emit a wait_for call", tc.name)
			}
		})
	}
}
