package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestRecoveryShell(t *testing.T) {
	cases := []struct {
		name  string
		facts recoveryFacts
		want  *protocol.Recovery
	}{
		{
			name: "stop_takes_precedence",
			facts: recoveryFacts{
				Tool:            "shell",
				ErrorCode:       protocol.CodeStopped,
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "stop_preserves_uncertain_rule",
			facts: recoveryFacts{
				Tool:            "shell",
				ErrorCode:       protocol.CodeShellUnknown,
				Outcome:         OutcomeUncertain,
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "root_unavailable",
			facts: recoveryFacts{
				Tool:      "shell",
				ErrorCode: protocol.CodeRootUnavailable,
				Outcome:   OutcomeNotExecuted,
			},
			want: protocol.RecoveryUser("Ask the user to check whether the required root access is available."),
		},
		{
			name: "shell_start_failed",
			facts: recoveryFacts{
				Tool:      "shell",
				ErrorCode: protocol.CodeShellStartFailed,
				Outcome:   OutcomeNotExecuted,
			},
			want: protocol.RecoveryCheckMessage("Check command availability and execution permissions."),
		},
		{
			name: "shell_result_unconfirmed_first",
			facts: recoveryFacts{
				Tool:      "shell",
				OpID:      "Pshell1",
				ErrorCode: protocol.CodeShellUnknown,
				Outcome:   OutcomeUncertain,
			},
			want: protocol.RecoveryCheckMessage("Verify the command's effects before issuing it again."),
		},
		{
			name: "shell_result_unconfirmed_replay_never_b",
			facts: recoveryFacts{
				Tool:      "shell",
				Replay:    true,
				OpID:      "Pshell1",
				OpState:   OperationFinished,
				ErrorCode: protocol.CodeShellUnknown,
				Outcome:   OutcomeUncertain,
			},
			want: protocol.RecoveryCheckMessage("Verify the command's effects before issuing it again."),
		},
		{
			name: "shell_outcome_uncertain_without_code",
			facts: recoveryFacts{
				Tool:    "shell",
				OpID:    "Pshell2",
				Outcome: OutcomeUncertain,
			},
			want: protocol.RecoveryCheckMessage("Verify the command's effects before issuing it again."),
		},
		{
			name: "shell_output_unavailable",
			facts: recoveryFacts{
				Tool:      "shell",
				ErrorCode: protocol.CodeShellOutput,
				Outcome:   OutcomeExecuted,
			},
			want: protocol.RecoveryCheckMessage("Verify the result independently. Do not rerun the command just to recover output."),
		},
		{
			name: "confirmed_exit",
			facts: recoveryFacts{
				Tool:    "shell",
				Phase:   "finished",
				Outcome: OutcomeExecuted,
			},
			want: nil,
		},
		{
			name: "common_device_busy",
			facts: recoveryFacts{
				Tool:             "shell",
				ErrorCode:        protocol.CodeDeviceBusy,
				BlockingWorkOpID: "Pwork1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("Pwork1"), ""),
		},
		{
			name: "common_session_ended",
			facts: recoveryFacts{
				Tool:      "shell",
				ErrorCode: protocol.CodeSessionEnded,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "common_session_expired",
			facts: recoveryFacts{
				Tool:      "shell",
				ErrorCode: protocol.CodeSessionExpired,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "common_device_locked",
			facts: recoveryFacts{
				Tool:      "shell",
				ErrorCode: protocol.CodeDeviceLocked,
			},
			want: protocol.RecoveryUser(msgDeviceLocked),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.facts)
			assertRecoveryEqual(t, tc.name, got, tc.want)
		})
	}
}
