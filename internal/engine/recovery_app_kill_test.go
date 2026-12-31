package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPlanAppKillRecovery(t *testing.T) {
	live := recoveryFacts{
		Tool:            appTool,
		AppKind:         protocol.AppKindKill,
		OrigSessionLive: true,
		ObserveTargetP:  "P0000000000000004",
	}

	tests := []struct {
		name    string
		mutate  func(*recoveryFacts)
		wantNil bool
		wantAct string
		wantMsg string
	}{
		{
			name:    "success_control",
			mutate:  func(f *recoveryFacts) { f.Outcome = OutcomeExecuted },
			wantNil: true,
		},
		{
			name:    "kill_refused_playback",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeKillPlayback },
			wantAct: protocol.RecoveryActionUser,
			wantMsg: "Ask the user whether interrupting playback is authorized.",
		},
		{
			name:    "kill_refused_not_owned",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeKillNotOwned },
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check ownership and shared resources. Do not force-stop unrelated tasks.",
		},
		{
			name:    "kill_refused_task_elsewhere",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeKillTaskElsewhere },
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check ownership and shared resources. Do not force-stop unrelated tasks.",
		},
		{
			name:    "kill_refused_process_shared",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeKillProcessShared },
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check ownership and shared resources. Do not force-stop unrelated tasks.",
		},
		{
			name:    "kill_refused_foreground",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeKillForeground },
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check the active task before considering any further action.",
		},
		{
			name:    "kill_unconfirmed_never_emits_app_list",
			mutate:  func(f *recoveryFacts) { f.ErrorCode = protocol.CodeKillUnconfirmed },
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check the reported remaining tasks and processes. Do not repeat the stop blindly.",
		},
		{
			name: "uncertain_with_remaining_tasks_or_pids",
			mutate: func(f *recoveryFacts) {
				f.Outcome = OutcomeUncertain
				f.AppKillHasRemaining = true
			},
			wantAct: protocol.RecoveryActionCheck,
			wantMsg: "Check the reported remaining tasks and processes. Do not repeat the stop blindly.",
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
			got := planAppKillRecovery(f)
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
			if got.Call != nil {
				t.Fatalf("expected nil call for kill recovery, got %+v", got.Call)
			}
		})
	}
}
