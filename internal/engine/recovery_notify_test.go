package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestRecoveryNotify(t *testing.T) {
	cases := []struct {
		name  string
		facts recoveryFacts
		want  *protocol.Recovery
	}{
		{
			name: "saved_queued",
			facts: recoveryFacts{
				Tool:    "notify",
				Phase:   "saved",
				Outcome: OutcomeExecuted,
			},
			want: nil,
		},
		{
			name: "replay_saved_queued",
			facts: recoveryFacts{
				Tool:    "notify",
				Replay:  true,
				Phase:   "saved",
				Outcome: OutcomeExecuted,
			},
			want: nil,
		},
		{
			name: "notification_unavailable",
			facts: recoveryFacts{
				Tool:      "notify",
				ErrorCode: protocol.CodeNotificationUnavailable,
			},
			want: protocol.RecoveryCheckMessage("Check whether the notification was saved before sending it again."),
		},
		{
			name: "invalid_request",
			facts: recoveryFacts{
				Tool:      "notify",
				Phase:     "admission",
				ErrorCode: protocol.CodeInvalidRequest,
			},
			want: nil,
		},
		{
			name: "stop_ignored_no_session_required",
			facts: recoveryFacts{
				Tool:            "notify",
				Phase:           "saved",
				Outcome:         OutcomeExecuted,
				OrigSessionStop: true,
			},
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.facts)
			assertRecoveryEqual(t, tc.name, got, tc.want)
		})
	}
}
