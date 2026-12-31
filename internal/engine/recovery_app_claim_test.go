package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanAppClaimRecovery(t *testing.T) {
	const opRef = "P0000000000000001"
	live := recoveryFacts{
		Tool:            appTool,
		AppKind:         protocol.AppKindClaim,
		OrigSessionLive: true,
		ObserveTargetP:  opRef,
	}

	tests := []struct {
		name      string
		mutate    func(*recoveryFacts)
		wantNil   bool
		wantAct   string
		wantTool  string
		wantScope string
		wantRef   string
		wantMsg   string
	}{
		{
			name:    "success_control",
			mutate:  func(f *recoveryFacts) { f.Outcome = OutcomeExecuted },
			wantNil: true,
		},
		{
			name:      "task_not_found_live",
			mutate:    func(f *recoveryFacts) { f.ErrorCode = protocol.CodeTaskNotFound },
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopePrimary,
			wantRef:   opRef,
			wantMsg:   "Check the source task on the primary display.",
		},
		{
			name:      "task_target_ambiguous_live",
			mutate:    func(f *recoveryFacts) { f.ErrorCode = protocol.CodeTaskAmbiguous },
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopePrimary,
			wantRef:   opRef,
			wantMsg:   "Check the source task on the primary display.",
		},
		{
			name:      "task_not_tracked_live",
			mutate:    func(f *recoveryFacts) { f.ErrorCode = protocol.CodeTaskNotTracked },
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopePrimary,
			wantRef:   opRef,
			wantMsg:   "Check the source task on the primary display.",
		},
		{
			name: "task_not_found_ownership_lost",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskNotFound
				f.OrigSessionLive = false
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check the source task on the primary display.",
		},
		{
			name: "move_unconfirmed_proven_not_dispatched_flag",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Rec.AppMoveNotDispatched = true
			},
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopePrimary,
			wantRef:   opRef,
			wantMsg:   "Verify the source task before attempting a transfer.",
		},
		{
			name: "move_unconfirmed_proven_not_dispatched_outcome",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Outcome = OutcomeNotExecuted
			},
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopePrimary,
			wantRef:   opRef,
			wantMsg:   "Verify the source task before attempting a transfer.",
		},
		{
			name: "move_unconfirmed_not_dispatched_ownership_lost",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Rec.AppMoveNotDispatched = true
				f.OrigSessionLive = false
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Verify the source task before attempting a transfer.",
		},
		{
			name: "move_unconfirmed_dispatched_flag",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Rec.AppMoveDispatched = true
			},
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopeSession,
			wantRef:   opRef,
			wantMsg:   "Check whether the task arrived before attempting another transfer.",
		},
		{
			name: "move_unconfirmed_dispatched_bool",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Dispatched = true
			},
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopeSession,
			wantRef:   opRef,
			wantMsg:   "Check whether the task arrived before attempting another transfer.",
		},
		{
			name: "move_unconfirmed_uncertain_outcome",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Outcome = OutcomeUncertain
			},
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopeSession,
			wantRef:   opRef,
			wantMsg:   "Check whether the task arrived before attempting another transfer.",
		},
		{
			name: "move_unconfirmed_dispatched_overrides_not_dispatched",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Rec.AppMoveNotDispatched = true
				f.Rec.AppMoveDispatched = true
			},
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopeSession,
			wantRef:   opRef,
			wantMsg:   "Check whether the task arrived before attempting another transfer.",
		},
		{
			name: "move_unconfirmed_cannot_prove_non_dispatch",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
			},
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopeSession,
			wantRef:   opRef,
			wantMsg:   "Check whether the task arrived before attempting another transfer.",
		},
		{
			name: "move_unconfirmed_ownership_lost_preserves_check_msg",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Rec.AppMoveDispatched = true
				f.OrigSessionLive = false
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check whether the task arrived before attempting another transfer.",
		},
		{
			name: "move_unconfirmed_missing_ref_preserves_check_msg",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Rec.AppMoveDispatched = true
				f.ObserveTargetP = ""
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check whether the task arrived before attempting another transfer.",
		},
		{
			name: "move_unconfirmed_stop_returns_T",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeTaskMoveUnconfirmed
				f.Rec.AppMoveDispatched = true
				f.OrigSessionStop = true
			},
			wantAct: protocol.RecoveryActionStop,
		},
		{
			name:    "unrelated_error_returns_nil",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeTaskRootShared },
			wantNil: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := live
			tc.mutate(&f)
			got := planAppClaimRecovery(f)
			if tc.wantNil {
				if got != nil {
					t.Fatalf("expected nil, got %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("expected non-nil recovery")
			}
			if !protocol.ValidRecovery(got) {
				t.Fatalf("invalid recovery: %+v", got)
			}
			if got.Action != tc.wantAct {
				t.Fatalf("action=%q, want %q", got.Action, tc.wantAct)
			}
			if got.Message != tc.wantMsg {
				t.Fatalf("message=%q, want %q", got.Message, tc.wantMsg)
			}
			if tc.wantTool == "" {
				if got.Call != nil {
					t.Fatalf("expected nil call, got %+v", got.Call)
				}
				return
			}
			if got.Call == nil {
				t.Fatalf("expected call tool=%q, got nil", tc.wantTool)
			}
			if got.Call.Tool != tc.wantTool {
				t.Fatalf("call.tool=%q, want %q", got.Call.Tool, tc.wantTool)
			}
			if got.Call.Arguments.Kind != protocol.AppKindList {
				t.Fatalf("call.arguments.kind=%q, want %q", got.Call.Arguments.Kind, protocol.AppKindList)
			}
			if got.Call.Arguments.Scope != tc.wantScope {
				t.Fatalf("call.arguments.scope=%q, want %q", got.Call.Arguments.Scope, tc.wantScope)
			}
			if got.Call.Arguments.Reference != tc.wantRef {
				t.Fatalf("call.arguments.reference=%q, want %q", got.Call.Arguments.Reference, tc.wantRef)
			}
		})
	}
}
