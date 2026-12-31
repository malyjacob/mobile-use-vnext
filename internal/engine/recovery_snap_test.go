package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanSnapRecovery(t *testing.T) {
	const (
		startP = "P100"
		busyP  = "P200"
	)

	assertRecoveryEqual := func(t *testing.T, got, want *protocol.Recovery) {
		t.Helper()
		if want == nil {
			if got != nil {
				t.Fatalf("got recovery %+v, want nil", got)
			}
			return
		}
		if got == nil {
			t.Fatalf("got nil, want recovery %+v", want)
		}
		if got.Action != want.Action {
			t.Fatalf("action = %q, want %q", got.Action, want.Action)
		}
		if got.Message != want.Message {
			t.Fatalf("message = %q, want %q", got.Message, want.Message)
		}
		if (got.Call == nil) != (want.Call == nil) {
			t.Fatalf("call = %+v, want %+v", got.Call, want.Call)
		}
		if got.Call != nil {
			if got.Call.Tool != want.Call.Tool {
				t.Fatalf("call.tool = %q, want %q", got.Call.Tool, want.Call.Tool)
			}
			if got.Call.Arguments.Kind != want.Call.Arguments.Kind ||
				got.Call.Arguments.Reference != want.Call.Arguments.Reference ||
				got.Call.Arguments.Scope != want.Call.Arguments.Scope ||
				(got.Call.Arguments.WaitMS == nil) != (want.Call.Arguments.WaitMS == nil) ||
				(got.Call.Arguments.WaitMS != nil && *got.Call.Arguments.WaitMS != *want.Call.Arguments.WaitMS) {
				t.Fatalf("call.arguments = %+v, want %+v", got.Call.Arguments, want.Call.Arguments)
			}
		}
		if !protocol.ValidRecovery(got) {
			t.Fatalf("recovery failed ValidRecovery: %+v", got)
		}
	}

	refLostCodes := []string{
		protocol.CodeObservationGone,
		protocol.CodeOperationUnknown,
		protocol.CodeOperationNotFound,
		protocol.CodeReferenceNoSession,
		protocol.CodeRequestClosed,
		protocol.CodeSessionEnded,
		protocol.CodeSessionExpired,
	}

	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "user_stop_returns_T",
			f: recoveryFacts{
				Tool:            WorkSnap,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeStopped,
			},
			want: recT(),
		},
		{
			name: "user_stop_beats_ref_lost_and_target_changed",
			f: recoveryFacts{
				Tool:            WorkSnap,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeTargetChanged,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
			},
			want: recT(),
		},
		{
			name: "success_omits_recovery",
			f: recoveryFacts{
				Tool:           WorkSnap,
				DeliveredImage: true,
			},
			want: nil,
		},
		{
			name: "historical_summary_omits_recovery",
			f: recoveryFacts{
				Tool:   WorkSnap,
				Replay: true,
			},
			want: nil,
		},
		{
			name: "fifo_timeout_returns_C",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeDeviceBusy,
				Rec:       opRecoveryRecord{FIFOTimedOut: true},
			},
			want: recC(msgFIFOWaitTimeout),
		},
		{
			name: "device_busy_with_blocking_op_returns_B",
			f: recoveryFacts{
				Tool:           WorkSnap,
				ErrorCode:      protocol.CodeDeviceBusy,
				BlockingWorkOpID: busyP,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait(busyP), ""),
		},
		{
			name: "device_busy_without_blocking_op_returns_W",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeDeviceBusy,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_locked_returns_U",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeDeviceLocked,
			},
			want: recU(msgDeviceLocked),
		},
		{
			name: "content_unavailable_returns_O",
			f: recoveryFacts{
				Tool:            WorkSnap,
				ErrorCode:       protocol.CodeContentUnavailable,
				ObserveTargetP:  startP,
				SessionActive:   true,
				SessionOwnAgent: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(startP), msgSnapContentUnavailable),
		},
		{
			name: "content_unavailable_without_ref_degrades_to_S",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeContentUnavailable,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "node_not_found_returns_R",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeNodeNotFound,
			},
			want: recR(msgSnapNodeNotFound),
		},
		{
			name: "invalid_coordinates_returns_R",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeInvalidCoordinates,
			},
			want: recR(msgSnapInvalidCoords),
		},
		{
			name: "invalid_target_decorated_strict_returns_R",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeInvalidTarget,
				Rec:       opRecoveryRecord{SnapFailureReason: snapReasonDecoratedStrict},
			},
			want: recR(msgSnapInvalidTargetDecorated),
		},
		{
			name: "invalid_target_missing_bounds_returns_R",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeInvalidTarget,
				Rec:       opRecoveryRecord{SnapFailureReason: snapReasonMissingBounds},
			},
			want: recR(msgSnapInvalidTargetBounds),
		},
		{
			name: "invalid_target_unattributed_returns_bounds_R",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeInvalidTarget,
			},
			want: recR(msgSnapInvalidTargetBounds),
		},
		{
			name: "strict_target_changed_returns_O",
			f: recoveryFacts{
				Tool:           WorkSnap,
				ErrorCode:      protocol.CodeTargetChanged,
				ObserveTargetP: startP,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(startP), msgSnapTargetChanged),
		},
		{
			name: "strict_foreground_changed_returns_O",
			f: recoveryFacts{
				Tool:           WorkSnap,
				ErrorCode:      protocol.CodeForegroundChanged,
				ObserveTargetP: startP,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(startP), msgSnapForegroundChanged),
		},
		{
			name: "strict_foreground_unknown_returns_O",
			f: recoveryFacts{
				Tool:           WorkSnap,
				ErrorCode:      protocol.CodeForegroundUnknown,
				ObserveTargetP: startP,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(startP), msgSnapForegroundChanged),
		},
		{
			name: "strict_hierarchy_unavailable_returns_C",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeHierarchyFailed,
			},
			want: recC(msgSnapStrictHierarchy),
		},
		{
			name: "display_unavailable_returns_S",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeDisplayUnavailable,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_conflict_with_stale_screen_returns_S",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeStaleScreen,
				Rec:       opRecoveryRecord{SnapFailureReason: snapReasonDisplayConflict},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "stale_screen_geometry_changed_returns_O",
			f: recoveryFacts{
				Tool:           WorkSnap,
				ErrorCode:      protocol.CodeStaleScreen,
				ObserveTargetP: startP,
				Rec:            opRecoveryRecord{SnapFailureReason: snapReasonGeometryChanged},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(startP), msgSnapGeometryChanged),
		},
		{
			name: "stale_screen_full_rotation_returns_C",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeStaleScreen,
				Rec:       opRecoveryRecord{SnapSelectionKind: snapKindFull},
			},
			want: recC(msgSnapStaleScreen),
		},
		{
			name: "image_too_large_output_budget_snap_reason_returns_R",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeImageTooLarge,
				Rec:       opRecoveryRecord{SnapFailureReason: snapReasonOutputTooLarge},
			},
			want: recR(msgSnapOutputTooLarge),
		},
		{
			name: "image_too_large_output_budget_img_source_returns_R",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeImageTooLarge,
				Rec:       opRecoveryRecord{ImageErrorSource: imgErrOutputBudget},
			},
			want: recR(msgSnapOutputTooLarge),
		},
		{
			name: "image_too_large_source_limit_returns_nil",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeImageTooLarge,
				Rec:       opRecoveryRecord{ImageErrorSource: imgErrSourceLimit},
			},
			want: nil,
		},
		{
			name: "image_too_large_unattributed_returns_nil",
			f: recoveryFacts{
				Tool:      WorkSnap,
				ErrorCode: protocol.CodeImageTooLarge,
			},
			want: nil,
		},
		{
			name: "anti_loop_full_screen_image_capture_failed_returns_nil",
			f: recoveryFacts{
				Tool:            WorkSnap,
				ErrorCode:       protocol.CodeImageCapture,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
				Rec:             opRecoveryRecord{SnapSelectionKind: snapKindFull},
			},
			want: nil,
		},
		{
			name: "anti_loop_full_screen_image_encode_failed_returns_nil",
			f: recoveryFacts{
				Tool:            WorkSnap,
				ErrorCode:       protocol.CodeImageEncode,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
				Rec:             opRecoveryRecord{SnapSelectionKind: snapKindFull},
			},
			want: nil,
		},
		{
			name: "anti_loop_full_screen_image_stale_returns_nil",
			f: recoveryFacts{
				Tool:            WorkSnap,
				ErrorCode:       protocol.CodeImageStale,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
				Rec:             opRecoveryRecord{SnapSelectionKind: snapKindFull},
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planSnapRecovery(tc.f)
			assertRecoveryEqual(t, got, tc.want)
		})
	}

	// Exhaustive ref-lost matrix across selection kinds and session ownership.
	for _, code := range refLostCodes {
		for _, kind := range []string{snapKindNode, snapKindStrictNode, snapKindRect} {
			t.Run("ref_lost_"+code+"_"+kind+"_own_active_with_P", func(t *testing.T) {
				got := planSnapRecovery(recoveryFacts{
					Tool:            WorkSnap,
					ErrorCode:       code,
					SessionActive:   true,
					SessionOwnAgent: true,
					ObserveTargetP:  startP,
					Rec:             opRecoveryRecord{SnapSelectionKind: kind},
				})
				assertRecoveryEqual(t, got, protocol.RecoveryCheckCall(protocol.RecoveryCallObserve(startP), msgSnapRefLostLocate))
			})
			t.Run("ref_lost_"+code+"_"+kind+"_own_active_no_P", func(t *testing.T) {
				got := planSnapRecovery(recoveryFacts{
					Tool:            WorkSnap,
					ErrorCode:       code,
					SessionActive:   true,
					SessionOwnAgent: true,
					Rec:             opRecoveryRecord{SnapSelectionKind: kind},
				})
				assertRecoveryEqual(t, got, protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""))
			})
			t.Run("ref_lost_"+code+"_"+kind+"_no_own_session", func(t *testing.T) {
				got := planSnapRecovery(recoveryFacts{
					Tool:      WorkSnap,
					ErrorCode: code,
					Rec:       opRecoveryRecord{SnapSelectionKind: kind},
				})
				assertRecoveryEqual(t, got, protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""))
			})
		}
		for _, kind := range []string{snapKindFull, snapKindPreset, ""} {
			label := kind
			if label == "" {
				label = "empty"
			}
			t.Run("ref_lost_"+code+"_"+label+"_own_active", func(t *testing.T) {
				got := planSnapRecovery(recoveryFacts{
					Tool:            WorkSnap,
					ErrorCode:       code,
					SessionActive:   true,
					SessionOwnAgent: true,
					ObserveTargetP:  startP,
					Rec:             opRecoveryRecord{SnapSelectionKind: kind},
				})
				assertRecoveryEqual(t, got, recR(msgSnapRefLostRevise))
			})
			t.Run("ref_lost_"+code+"_"+label+"_no_own_session", func(t *testing.T) {
				got := planSnapRecovery(recoveryFacts{
					Tool:      WorkSnap,
					ErrorCode: code,
					Rec:       opRecoveryRecord{SnapSelectionKind: kind},
				})
				assertRecoveryEqual(t, got, protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""))
			})
		}
	}
}
