package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestRecoveryKeepalive(t *testing.T) {
	cases := []struct {
		name  string
		facts recoveryFacts
		want  *protocol.Recovery
	}{
		{
			name: "stop_takes_precedence",
			facts: recoveryFacts{
				Tool:            "keepalive",
				ErrorCode:       protocol.CodeStopped,
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "success_renewed",
			facts: recoveryFacts{
				Tool:    "keepalive",
				Phase:   "renewed",
				Outcome: OutcomeExecuted,
			},
			want: nil,
		},
		{
			name: "success_replay",
			facts: recoveryFacts{
				Tool:    "keepalive",
				Replay:  true,
				Phase:   "renewed",
				Outcome: OutcomeExecuted,
			},
			want: nil,
		},
		{
			name: "starting_session_running_start_p",
			facts: recoveryFacts{
				Tool:                  "keepalive",
				ErrorCode:             protocol.CodeReferenceNoSession,
				SessionExists:         true,
				SessionOwnAgent:       true,
				SessionStarting:       true,
				SessionStartOpRunning: true,
				SessionStartOpID:      "Pstart1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("Pstart1"), ""),
		},
		{
			name: "starting_session_waited_status_no_loop",
			facts: recoveryFacts{
				Tool:                  "keepalive",
				ViaStatus:             true,
				StatusWaited:          true,
				ErrorCode:             protocol.CodeReferenceNoSession,
				SessionExists:         true,
				SessionOwnAgent:       true,
				SessionStarting:       true,
				SessionStartOpRunning: true,
				SessionStartOpID:      "Pstart1",
			},
			want: protocol.RecoveryCheckMessage(msgStatusReplayWaitReplaced),
		},
		{
			name: "starting_session_start_p_not_running",
			facts: recoveryFacts{
				Tool:                  "keepalive",
				ErrorCode:             protocol.CodeReferenceNoSession,
				SessionExists:         true,
				SessionOwnAgent:       true,
				SessionStarting:       true,
				SessionStartOpRunning: false,
				SessionStartOpID:      "Pstart1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "observation_not_found",
			facts: recoveryFacts{
				Tool:      "keepalive",
				ErrorCode: protocol.CodeObservationGone,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "operation_unknown",
			facts: recoveryFacts{
				Tool:      "keepalive",
				ErrorCode: protocol.CodeOperationUnknown,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "operation_not_found",
			facts: recoveryFacts{
				Tool:      "keepalive",
				ErrorCode: protocol.CodeOperationNotFound,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "reference_has_no_session",
			facts: recoveryFacts{
				Tool:      "keepalive",
				ErrorCode: protocol.CodeReferenceNoSession,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "session_ended",
			facts: recoveryFacts{
				Tool:      "keepalive",
				ErrorCode: protocol.CodeSessionEnded,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "session_expired",
			facts: recoveryFacts{
				Tool:      "keepalive",
				ErrorCode: protocol.CodeSessionExpired,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "common_device_locked",
			facts: recoveryFacts{
				Tool:      "keepalive",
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
