package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func assertAppRecovery(t *testing.T, name string, got, want *protocol.Recovery) {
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
		raw, err := protocol.MarshalRecoveryCallArgs(got.Call.Arguments)
		if err != nil {
			t.Fatalf("%s: marshal call args failed: %v", name, err)
		}
		if _, err := protocol.DecodeRecoveryCallArgs(raw); err != nil {
			t.Fatalf("%s: decode call args failed: %v", name, err)
		}
	}
}

func TestAppListOrCheck(t *testing.T) {
	tests := []struct {
		name  string
		f     recoveryFacts
		scope string
		msg   string
		want  *protocol.Recovery
	}{
		{
			name:  "stop takes precedence over live session",
			f:     recoveryFacts{OrigSessionStop: true, OrigSessionLive: true, ObserveTargetP: "P1"},
			scope: protocol.AppScopeSession,
			msg:   msgAppOpenVerifyLanding,
			want:  protocol.RecoveryStop(""),
		},
		{
			name:  "live original session emits L(s)",
			f:     recoveryFacts{OrigSessionLive: true, ObserveTargetP: "P1"},
			scope: protocol.AppScopeSession,
			msg:   msgAppOpenVerifyLanding,
			want:  protocol.RecoveryCheckCall(protocol.RecoveryCallAppList("P1", protocol.AppScopeSession), msgAppOpenVerifyLanding),
		},
		{
			name:  "live original session emits LP(s)",
			f:     recoveryFacts{OrigSessionLive: true, ObserveTargetP: "P1"},
			scope: protocol.AppScopePrimary,
			msg:   "Check the source task on the primary display.",
			want:  protocol.RecoveryCheckCall(protocol.RecoveryCallAppList("P1", protocol.AppScopePrimary), "Check the source task on the primary display."),
		},
		{
			name: "lost original ownership preserves C text and does not switch to new session",
			f: recoveryFacts{
				OrigSessionLive: false,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P_new",
			},
			scope: protocol.AppScopeSession,
			msg:   msgAppOpenVerifyLanding,
			want:  protocol.RecoveryCheckMessage(msgAppOpenVerifyLanding),
		},
		{
			name:  "missing ObserveTargetP preserves C text",
			f:     recoveryFacts{OrigSessionLive: true, ObserveTargetP: ""},
			scope: protocol.AppScopePrimary,
			msg:   msgAppVerifyTaskState,
			want:  protocol.RecoveryCheckMessage(msgAppVerifyTaskState),
		},
		{
			name:  "empty message without ref falls back to S",
			f:     recoveryFacts{Tool: appTool, OrigSessionLive: false},
			scope: protocol.AppScopeSession,
			msg:   "",
			want:  protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertAppRecovery(t, tc.name, appListOrCheck(tc.f, tc.scope, tc.msg), tc.want)
		})
	}
}

func TestPlanAppRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		// Step 1: STOP overrides everything.
		{
			name: "stop overrides window primary",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindClose,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeWindowActionPrimary,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "stop overrides uncertain post_observation_failed",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				OrigSessionStop: true,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "stop overrides find",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindFind,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeAppListUnavailable,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "stop overrides list",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindList,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeDeviceUnavailable,
			},
			want: protocol.RecoveryStop(""),
		},

		// Step 2: special pre-branch codes.
		{
			name: "window_action_not_supported_on_primary_display -> R",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindClose,
				ErrorCode: protocol.CodeWindowActionPrimary,
			},
			want: protocol.RecoveryRevise(msgAppWindowPrimary),
		},
		{
			name: "control_ui_on_virtual_display when target is control app -> R",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeControlUI,
				Rec:       opRecoveryRecord{AppTargetControlUI: true},
			},
			want: protocol.RecoveryRevise(msgAppTargetControlUI),
		},
		{
			name: "control_ui_on_virtual_display non-target intrusion -> U",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeControlUI,
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "task_lifecycle_busy with blocking work op -> B(b)",
			f: recoveryFacts{
				Tool:             appTool,
				AppKind:          protocol.AppKindOpen,
				ErrorCode:        protocol.CodeTaskLifecycleBusy,
				BlockingWorkOpID: "P9",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P9"), ""),
		},
		{
			name: "task_lifecycle_busy without blocking work op -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeTaskLifecycleBusy,
			},
			want: protocol.RecoveryCheckMessage(msgAppLifecycleBusy),
		},

		// Step 2: common admission for mutating kinds.
		{
			name: "observation_expired on mutating app -> O(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				ErrorCode:       protocol.CodeObservationExpired,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "fifo timeout on mutating app -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeDeviceBusy,
				Rec:       opRecoveryRecord{FIFOTimedOut: true},
			},
			want: protocol.RecoveryCheckMessage(msgFIFOWaitTimeout),
		},
		{
			name: "device_busy with blocking op -> B(b)",
			f: recoveryFacts{
				Tool:             appTool,
				AppKind:          protocol.AppKindOpen,
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: "P4",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P4"), ""),
		},
		{
			name: "dispatched uncertain device_unavailable not masked by admission W",
			f: recoveryFacts{
				Tool:       appTool,
				AppKind:    protocol.AppKindOpen,
				Dispatched: true,
				Outcome:    OutcomeUncertain,
				ErrorCode:  protocol.CodeDeviceUnavailable,
			},
			want: protocol.RecoveryCheckMessage(msgAppVerifyTaskState),
		},

		// Step 3: shared task defaults.
		{
			name: "task_not_found active -> L(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				ErrorCode:       protocol.CodeTaskNotFound,
				Outcome:         OutcomeNotExecuted,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallAppList("P1", protocol.AppScopeSession), msgAppTaskIdentify),
		},
		{
			name: "task_not_tracked ref lost not uncertain -> S",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				ErrorCode:       protocol.CodeTaskNotTracked,
				Outcome:         OutcomeNotExecuted,
				OrigSessionLive: false,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "task_target_ambiguous uncertain ref lost -> C message preserved",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				ErrorCode:       protocol.CodeTaskAmbiguous,
				Outcome:         OutcomeUncertain,
				OrigSessionLive: false,
			},
			want: protocol.RecoveryCheckMessage(msgAppTaskIdentify),
		},
		{
			name: "task_root_shared -> R",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeTaskRootShared,
			},
			want: protocol.RecoveryRevise(msgAppRootShared),
		},
		{
			name: "app_capacity_exceeded default -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeAppCapacity,
			},
			want: protocol.RecoveryCheckMessage(msgAppCapacityReview),
		},

		// Step 4: uncovered uncertain & claimed not-dispatched.
		{
			name: "uncovered uncertain -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				Outcome:   OutcomeUncertain,
				ErrorCode: protocol.CodeInternal,
			},
			want: protocol.RecoveryCheckMessage(msgAppVerifyTaskState),
		},
		{
			name: "claimed not-dispatched display_unavailable -> S",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				Claimed:   true,
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeDisplayUnavailable,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "claimed not-dispatched control_ui -> U",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				Claimed:   true,
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeControlUI,
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "claimed not-dispatched other error -> O(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeForegroundChanged,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), ""),
		},
		{
			name: "claimed not-dispatched other error without ref -> S",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				Claimed:   true,
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeForegroundChanged,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},

		// Step 5: executed post_observation_failed, executed_revoked, normal success.
		{
			name: "executed post_observation_failed control_ui -> U",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeControlUI},
			},
			want: protocol.RecoveryUser(msgVirtualControlUI),
		},
		{
			name: "executed post_observation_failed display_unavailable -> S",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeDisplayUnavailable},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "executed post_observation_failed active -> O(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P1"), msgAppPostObsCheck),
		},
		{
			name: "executed post_observation_failed inactive -> C verify prev effect",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeExecuted,
				Phase:           "post_observation_failed",
				OrigSessionLive: false,
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckMessage(msgStatusVerifyPrevEffect),
		},
		{
			name: "executed_revoked device unavailable -> S",
			f: recoveryFacts{
				Tool:                  appTool,
				AppKind:               protocol.AppKindOpen,
				Outcome:               OutcomeExecuted,
				Phase:                 "executed_revoked",
				LiveDeviceUnavailable: true,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "executed_revoked display_unavailable -> S",
			f: recoveryFacts{
				Tool:    appTool,
				AppKind: protocol.AppKindOpen,
				Outcome: OutcomeExecuted,
				Phase:   "executed_revoked",
				Rec:     opRecoveryRecord{ObsErrorCode: protocol.CodeDisplayUnavailable},
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "executed_revoked non-stop device intact -> nil",
			f: recoveryFacts{
				Tool:             appTool,
				AppKind:          protocol.AppKindOpen,
				Outcome:          OutcomeExecuted,
				Phase:            "executed_revoked",
				OrigSessionEnded: true,
			},
			want: nil,
		},
		{
			name: "normal executed success -> nil",
			f: recoveryFacts{
				Tool:           appTool,
				AppKind:        protocol.AppKindOpen,
				Outcome:        OutcomeExecuted,
				Phase:          "finished",
				HasObservation: true,
				DeliveredNewO:  "O2",
			},
			want: nil,
		},
		{
			name: "status replay of task_not_found missing ref -> C fallback (no S->S)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				ViaStatus:       true,
				StatusView:      "operation",
				ErrorCode:       protocol.CodeTaskNotFound,
				Outcome:         OutcomeNotExecuted,
				OrigSessionLive: false,
			},
			want: protocol.RecoveryCheckMessage(msgStatusMissingRefFallback),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertAppRecovery(t, tc.name, planAppRecovery(tc.f), tc.want)
		})
	}
}
