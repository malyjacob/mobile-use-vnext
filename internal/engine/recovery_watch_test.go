package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanWatchRecovery(t *testing.T) {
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
			if got.Call.Tool == "snap" || got.Call.Tool == "observe" || got.Call.Tool == "watch" {
				t.Fatalf("watch recovery must never emit %q call", got.Call.Tool)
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
				Tool:            WorkWatch,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeStopped,
			},
			want: recT(),
		},
		{
			name: "success_with_dropped_frames_omits_recovery",
			f: recoveryFacts{
				Tool:           WorkWatch,
				DeliveredImage: true,
			},
			want: nil,
		},
		{
			name: "replay_summary_omits_recovery",
			f: recoveryFacts{
				Tool:   WorkWatch,
				Replay: true,
			},
			want: nil,
		},
		{
			name: "fifo_timeout_returns_C",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeDeviceBusy,
				Rec:       opRecoveryRecord{FIFOTimedOut: true},
			},
			want: recC(msgFIFOWaitTimeout),
		},
		{
			name: "device_busy_with_blocking_op_returns_B",
			f: recoveryFacts{
				Tool:             WorkWatch,
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: busyP,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait(busyP), ""),
		},
		{
			name: "device_busy_without_blocking_op_returns_W",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeDeviceBusy,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
		},
		{
			name: "device_locked_returns_U",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeDeviceLocked,
			},
			want: recU(msgDeviceLocked),
		},
		{
			name: "display_unavailable_returns_S",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeDisplayUnavailable,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "display_conflict_returns_S",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeStaleScreen,
				Rec:       opRecoveryRecord{WatchFailureReason: snapReasonDisplayConflict},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "geometry_changed_by_reason_returns_C",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeImageCapture,
				Rec:       opRecoveryRecord{WatchFailureReason: watchReasonGeometryChanged},
			},
			want: recC(msgWatchGeometryChanged),
		},
		{
			name: "geometry_changed_by_stale_screen_returns_C",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeStaleScreen,
			},
			want: recC(msgWatchGeometryChanged),
		},
		{
			name: "single_frame_timeout_returns_R",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeImageCapture,
				Rec:       opRecoveryRecord{WatchFailureReason: watchReasonSingleFrameTimeout},
			},
			want: recR(msgWatchSingleFrame),
		},
		{
			name: "output_too_large_shrinkable_returns_R",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeImageTooLarge,
				Rec:       opRecoveryRecord{WatchFailureReason: watchReasonOutputTooLargeShrinkable},
			},
			want: recR(msgWatchOutputTooLarge),
		},
		{
			name: "image_too_large_non_shrinkable_returns_nil",
			f: recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: protocol.CodeImageTooLarge,
			},
			want: nil,
		},
		{
			name: "generic_image_capture_failed_returns_nil",
			f: recoveryFacts{
				Tool:            WorkWatch,
				ErrorCode:       protocol.CodeImageCapture,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
			},
			want: nil,
		},
		{
			name: "image_encode_failed_returns_nil",
			f: recoveryFacts{
				Tool:            WorkWatch,
				ErrorCode:       protocol.CodeImageEncode,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
			},
			want: nil,
		},
		{
			name: "image_stale_returns_nil",
			f: recoveryFacts{
				Tool:            WorkWatch,
				ErrorCode:       protocol.CodeImageStale,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planWatchRecovery(tc.f)
			assertRecoveryEqual(t, got, tc.want)
		})
	}

	for _, code := range refLostCodes {
		t.Run("ref_lost_"+code+"_own_active_returns_R", func(t *testing.T) {
			got := planWatchRecovery(recoveryFacts{
				Tool:            WorkWatch,
				ErrorCode:       code,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  startP,
			})
			assertRecoveryEqual(t, got, recR(msgWatchRefLostRevise))
		})
		t.Run("ref_lost_"+code+"_no_own_session_returns_S", func(t *testing.T) {
			got := planWatchRecovery(recoveryFacts{
				Tool:      WorkWatch,
				ErrorCode: code,
			})
			assertRecoveryEqual(t, got, protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""))
		})
	}
}
