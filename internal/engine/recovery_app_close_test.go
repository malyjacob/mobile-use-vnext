package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanAppCloseRecovery(t *testing.T) {
	const opRef = "P0000000000000003"
	live := recoveryFacts{
		Tool:            appTool,
		AppKind:         protocol.AppKindClose,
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
			name:    "close_refused_borrowed",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeCloseBorrowed },
			wantAct: protocol.RecoveryActionUser,
			wantMsg: "Ask the user whether closing the borrowed task is authorized.",
		},
		{
			name: "app_capacity_exceeded_flag",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeAppCapacity
				f.Rec.AppCloseCapacityLimit = true
			},
			wantAct: protocol.RecoveryActionRevise,
			wantMsg: "Narrow the target to the intended task.",
		},
		{
			name:    "app_capacity_exceeded_close_kind",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeAppCapacity },
			wantAct: protocol.RecoveryActionRevise,
			wantMsg: "Narrow the target to the intended task.",
		},
		{
			name:      "task_remove_unconfirmed_live",
			mutate:    func(f *recoveryFacts) { f.ErrorCode = protocol.CodeAppTaskUnconfirmed },
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopeSession,
			wantRef:   opRef,
			wantMsg:   "Check which tasks remain before attempting any further close.",
		},
		{
			name: "task_remove_unconfirmed_ownership_lost",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeAppTaskUnconfirmed
				f.OrigSessionLive = false
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check which tasks remain before attempting any further close.",
		},
		{
			name:      "incomplete_close_live",
			mutate:    func(f *recoveryFacts) { f.AppCloseIncomplete = true },
			wantAct:   protocol.RecoveryActionCheck,
			wantTool:  appTool,
			wantScope: protocol.AppScopeSession,
			wantRef:   opRef,
			wantMsg:   "Check which tasks remain before attempting any further close.",
		},
		{
			name: "incomplete_close_ownership_lost",
			mutate: func(f *recoveryFacts) {
				f.AppCloseIncomplete = true
				f.OrigSessionLive = false
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check which tasks remain before attempting any further close.",
		},
		{
			name: "incomplete_close_missing_ref",
			mutate: func(f *recoveryFacts) {
				f.AppCloseIncomplete = true
				f.ObserveTargetP = ""
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check which tasks remain before attempting any further close.",
		},
		{
			name: "task_remove_unconfirmed_stop_returns_T",
			mutate: func(f *recoveryFacts) {
				f.ErrorCode = protocol.CodeAppTaskUnconfirmed
				f.OrigSessionStop = true
			},
			wantAct: protocol.RecoveryActionStop,
		},
		{
			name:    "unrelated_error_returns_nil",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeTaskNotFound },
			wantNil: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := live
			tc.mutate(&f)
			got := planAppCloseRecovery(f)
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
