package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func assertObserveRecovery(t *testing.T, name string, got, want *protocol.Recovery) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("%s: got %+v, want nil", name, got)
		}
		return
	}
	if got == nil {
		t.Fatalf("%s: got nil, want %+v", name, want)
	}
	if !protocol.ValidRecovery(got) {
		t.Fatalf("%s: invalid recovery %+v", name, got)
	}
	if got.Action != want.Action || got.Message != want.Message {
		t.Fatalf("%s: got {Action:%q Message:%q}, want {Action:%q Message:%q}",
			name, got.Action, got.Message, want.Action, want.Message)
	}
	if (got.Call == nil) != (want.Call == nil) {
		t.Fatalf("%s: got call=%+v, want call=%+v", name, got.Call, want.Call)
	}
	if got.Call != nil {
		if got.Call.Tool != want.Call.Tool ||
			got.Call.Arguments.Kind != want.Call.Arguments.Kind ||
			got.Call.Arguments.Reference != want.Call.Arguments.Reference ||
			got.Call.Arguments.Scope != want.Call.Arguments.Scope {
			t.Fatalf("%s: got call=%+v, want call=%+v", name, got.Call, want.Call)
		}
		if (got.Call.Arguments.WaitMS == nil) != (want.Call.Arguments.WaitMS == nil) ||
			(got.Call.Arguments.WaitMS != nil && *got.Call.Arguments.WaitMS != *want.Call.Arguments.WaitMS) {
			t.Fatalf("%s: got wait_ms=%v, want wait_ms=%v", name, got.Call.Arguments.WaitMS, want.Call.Arguments.WaitMS)
		}
	}
}

func TestPlanObserveRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		// STOP priority.
		{
			name: "stop overrides read-only image",
			f: recoveryFacts{
				Tool:                   "observe",
				OrigSessionStop:        true,
				ErrorCode:              protocol.CodeHierarchyFailed,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "stop overrides ref loss",
			f: recoveryFacts{
				Tool:            "observe",
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeObservationGone,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryStop(""),
		},

		// Reference loss.
		{
			name: "observation_not_found with own active session -> cross-session O(s)",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeObservationGone,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgObserveCrossSession),
		},
		{
			name: "operation_unknown with own active session -> cross-session O(s)",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeOperationUnknown,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P2",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P2"), msgObserveCrossSession),
		},
		{
			name: "operation_not_found with own active session -> cross-session O(s)",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeOperationNotFound,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P3",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P3"), msgObserveCrossSession),
		},
		{
			name: "reference_has_no_session with own active session -> cross-session O(s)",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeReferenceNoSession,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P4",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P4"), msgObserveCrossSession),
		},
		{
			name: "request_closed with own active session -> cross-session O(s)",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeRequestClosed,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P5",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P5"), msgObserveCrossSession),
		},
		{
			name: "observation_not_found without own active session -> S",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeObservationGone,
				SessionActive:   false,
				SessionOwnAgent: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "observation_not_found owned by other agent -> S",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeObservationGone,
				SessionActive:   true,
				SessionOwnAgent: false,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "request_closed with missing ObserveTargetP -> S",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeRequestClosed,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},

		// Common admission.
		{
			name: "device_busy without blocker -> W",
			f: recoveryFacts{
				Tool:      "observe",
				ErrorCode: protocol.CodeDeviceBusy,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_busy with blocker -> B(b)",
			f: recoveryFacts{
				Tool:             "observe",
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: "P9",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P9"), ""),
		},
		{
			name: "device_busy FIFO timeout -> C",
			f: recoveryFacts{
				Tool:      "observe",
				ErrorCode: protocol.CodeDeviceBusy,
				Rec:       opRecoveryRecord{FIFOTimedOut: true},
			},
			want: protocol.RecoveryCheckMessage(msgFIFOWaitTimeout),
		},
		{
			name: "session_ended -> S",
			f: recoveryFacts{
				Tool:      "observe",
				ErrorCode: protocol.CodeSessionEnded,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "device_locked -> U",
			f: recoveryFacts{
				Tool:      "observe",
				ErrorCode: protocol.CodeDeviceLocked,
			},
			want: protocol.RecoveryUser(msgDeviceLocked),
		},

		// Control UI / display conflict priority over read-only image.
		{
			name: "control_ui_on_virtual_display overrides read-only image",
			f: recoveryFacts{
				Tool:                   "observe",
				ErrorCode:              protocol.CodeControlUI,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "obs error control_ui overrides read-only image",
			f: recoveryFacts{
				Tool:                   "observe",
				Rec:                    opRecoveryRecord{ObsErrorCode: protocol.CodeControlUI},
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "display_unavailable overrides read-only image -> S",
			f: recoveryFacts{
				Tool:                   "observe",
				ErrorCode:              protocol.CodeDisplayUnavailable,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "stale_screen overrides read-only image -> S",
			f: recoveryFacts{
				Tool:                   "observe",
				ErrorCode:              protocol.CodeStaleScreen,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_conflict reason overrides read-only image -> S",
			f: recoveryFacts{
				Tool:                   "observe",
				ErrorCode:              protocol.CodeHierarchyFailed,
				ErrorReason:            snapReasonDisplayConflict,
				DeliveredReadOnlyImage: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},

		// Tree failure matrix.
		{
			name: "tree failed with delivered read-only image (first response) -> C, never snap",
			f: recoveryFacts{
				Tool:                   "observe",
				ErrorCode:              protocol.CodeHierarchyFailed,
				DeliveredReadOnlyImage: true,
				OrigSessionLive:        true,
				SnapTargetRef:          "P1",
				Rec:                    opRecoveryRecord{ImageRequested: true, ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckMessage(msgReadOnlyImage),
		},
		{
			name: "tree failed and requested image also failed -> S",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: true,
				SnapTargetRef:   "P1",
				Rec: opRecoveryRecord{
					ImageRequested: true,
					ObsErrorCode:   protocol.CodeHierarchyFailed,
					ImageErrorCode: protocol.CodeImageCapture,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "hierarchy_unavailable without image -> F(s)",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: true,
				SnapTargetRef:   "P1",
				Rec:             opRecoveryRecord{ImageRequested: false, ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("P1"), msgTreeVisualInspect),
		},
		{
			name: "tree_too_large without image -> F(s)",
			f: recoveryFacts{
				Tool:            "observe",
				ErrorCode:       protocol.CodeTreeTooLarge,
				OrigSessionLive: true,
				SnapTargetRef:   "O2",
				Rec:             opRecoveryRecord{ImageRequested: false, ObsErrorCode: protocol.CodeTreeTooLarge},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O2"), msgTreeVisualInspect),
		},
		{
			name: "hierarchy_unavailable without image and no valid snap ref -> S",
			f: recoveryFacts{
				Tool:      "observe",
				ErrorCode: protocol.CodeHierarchyFailed,
				Rec:       opRecoveryRecord{ImageRequested: false, ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "replay of hierarchy_unavailable with image requested and no image error, live session -> F(s)",
			f: recoveryFacts{
				Tool:            "observe",
				Replay:          true,
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: true,
				SnapTargetRef:   "P1",
				Rec:             opRecoveryRecord{ImageRequested: true, ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("P1"), msgTreeVisualInspect),
		},
		{
			name: "replay of hierarchy_unavailable with image requested and no image error, ended session -> S",
			f: recoveryFacts{
				Tool:            "observe",
				Replay:          true,
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: false,
				Rec:             opRecoveryRecord{ImageRequested: true, ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "reverse check: tree failed never uses request P as O for snap",
			f: recoveryFacts{
				Tool:            "observe",
				OpID:            "P99",
				ErrorCode:       protocol.CodeHierarchyFailed,
				OrigSessionLive: true,
				SnapTargetRef:   "P1",
				Rec:             opRecoveryRecord{ImageRequested: false, ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("P1"), msgTreeVisualInspect),
		},

		// Tree succeeded.
		{
			name: "tree succeeded (full/delta/empty/unconverged) -> nil",
			f: recoveryFacts{
				Tool:           "observe",
				HasObservation: true,
				DeliveredNewO:  "O5",
				Rec:            opRecoveryRecord{HasPublishedObs: true, PublishedObsID: "O5"},
			},
			want: nil,
		},
		{
			name: "tree succeeded with image_stale -> F(o)",
			f: recoveryFacts{
				Tool:           "observe",
				HasObservation: true,
				DeliveredNewO:  "O5",
				Rec: opRecoveryRecord{
					HasPublishedObs: true,
					PublishedObsID:  "O5",
					ImageRequested:  true,
					ImageErrorCode:  protocol.CodeImageStale,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O5"), ""),
		},
		{
			name: "tree succeeded with image_too_large output_budget -> R",
			f: recoveryFacts{
				Tool:           "observe",
				HasObservation: true,
				DeliveredNewO:  "O5",
				Rec: opRecoveryRecord{
					HasPublishedObs:  true,
					PublishedObsID:   "O5",
					ImageRequested:   true,
					ImageErrorCode:   protocol.CodeImageTooLarge,
					ImageErrorSource: imgErrOutputBudget,
				},
			},
			want: protocol.RecoveryRevise(msgImageBudgetSmallerRegion),
		},
		{
			name: "tree succeeded with image_encode_failed -> nil",
			f: recoveryFacts{
				Tool:           "observe",
				HasObservation: true,
				DeliveredNewO:  "O5",
				Rec: opRecoveryRecord{
					HasPublishedObs: true,
					PublishedObsID:  "O5",
					ImageRequested:  true,
					ImageErrorCode:  protocol.CodeImageEncode,
				},
			},
			want: nil,
		},
		{
			name: "tree succeeded with image_capture_failed path confirmed -> F(o)",
			f: recoveryFacts{
				Tool:           "observe",
				HasObservation: true,
				DeliveredNewO:  "O5",
				Rec: opRecoveryRecord{
					HasPublishedObs:  true,
					PublishedObsID:   "O5",
					ImageRequested:   true,
					ImageErrorCode:   protocol.CodeImageCapture,
					ImageErrorSource: imgErrPathConfirmed,
				},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O5"), ""),
		},
		{
			name: "tree succeeded with image_capture_failed unknown path -> nil",
			f: recoveryFacts{
				Tool:           "observe",
				HasObservation: true,
				DeliveredNewO:  "O5",
				Rec: opRecoveryRecord{
					HasPublishedObs: true,
					PublishedObsID:  "O5",
					ImageRequested:  true,
					ImageErrorCode:  protocol.CodeImageCapture,
				},
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planObserveRecovery(tc.f)
			assertObserveRecovery(t, tc.name, got, tc.want)
			if got != nil && got.Call != nil && got.Call.Tool == "observe" {
				if got.Call.Arguments.WaitMS != nil {
					t.Fatalf("%s: observe call must never include wait_ms", tc.name)
				}
			}
		})
	}
}
