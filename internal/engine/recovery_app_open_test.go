package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanAppOpenRecovery(t *testing.T) {
	tests := []struct {
		name string
		f    recoveryFacts
		want *protocol.Recovery
	}{
		{
			name: "stop overrides app_not_found",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				OrigSessionStop: true,
				ErrorCode:       protocol.CodeAppNotFound,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "app_not_found -> Find",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeAppNotFound,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallAppFind(), msgAppOpenNotFound),
		},
		{
			name: "open_refused_primary_foreground -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeOpenPrimaryForeground,
			},
			want: protocol.RecoveryCheckMessage(msgAppOpenPrimaryForeground),
		},
		{
			name: "foreground_unknown primary display protection -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeForegroundUnknown,
			},
			want: protocol.RecoveryCheckMessage(msgAppOpenForegroundUnknown),
		},
		{
			name: "app_launch_failed confirmed not started -> C",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				Outcome:   OutcomeNotExecuted,
				ErrorCode: protocol.CodeAppLaunchFailed,
			},
			want: protocol.RecoveryCheckMessage(msgAppOpenLaunchFailed),
		},
		{
			name: "app_launch_failed even when claimed not dispatched wins over O(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Claimed:         true,
				Outcome:         OutcomeNotExecuted,
				ErrorCode:       protocol.CodeAppLaunchFailed,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckMessage(msgAppOpenLaunchFailed),
		},
		{
			name: "app_launch_failed unexpectedly uncertain falls through to generic verify",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				Outcome:   OutcomeUncertain,
				ErrorCode: protocol.CodeAppLaunchFailed,
			},
			want: protocol.RecoveryCheckMessage(msgAppVerifyTaskState),
		},
		{
			name: "application_moved live session -> L(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeUncertain,
				Dispatched:      true,
				ErrorCode:       protocol.CodeAppMoved,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallAppList("P1", protocol.AppScopeSession), msgAppOpenVerifyLanding),
		},
		{
			name: "task_focus_unavailable live session -> L(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeUncertain,
				Dispatched:      true,
				ErrorCode:       protocol.CodeTaskFocus,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallAppList("P1", protocol.AppScopeSession), msgAppOpenVerifyLanding),
		},
		{
			name: "app_launch_unconfirmed live session -> L(s)",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeUncertain,
				Dispatched:      true,
				ErrorCode:       protocol.CodeAppLaunchUnknown,
				OrigSessionLive: true,
				ObserveTargetP:  "P1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallAppList("P1", protocol.AppScopeSession), msgAppOpenVerifyLanding),
		},
		{
			name: "app_launch_unconfirmed lost original ownership preserves C text",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeUncertain,
				Dispatched:      true,
				ErrorCode:       protocol.CodeAppLaunchUnknown,
				OrigSessionLive: false,
				SessionActive:   true,
				SessionOwnAgent: true,
				ObserveTargetP:  "P99",
			},
			want: protocol.RecoveryCheckMessage(msgAppOpenVerifyLanding),
		},
		{
			name: "application_moved lost ref preserves C text even with post_observation_failed",
			f: recoveryFacts{
				Tool:            appTool,
				AppKind:         protocol.AppKindOpen,
				Outcome:         OutcomeUncertain,
				Dispatched:      true,
				Phase:           "post_observation_failed",
				ErrorCode:       protocol.CodeAppMoved,
				OrigSessionLive: false,
				Rec:             opRecoveryRecord{ObsErrorCode: protocol.CodeHierarchyFailed},
			},
			want: protocol.RecoveryCheckMessage(msgAppOpenVerifyLanding),
		},
		{
			name: "target is control app -> R",
			f: recoveryFacts{
				Tool:      appTool,
				AppKind:   protocol.AppKindOpen,
				ErrorCode: protocol.CodeControlUI,
				Rec:       opRecoveryRecord{AppTargetControlUI: true},
			},
			want: protocol.RecoveryRevise(msgAppTargetControlUI),
		},
		{
			name: "normal open success -> nil",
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertAppRecovery(t, tc.name, planAppRecovery(tc.f), tc.want)
		})
	}
}
