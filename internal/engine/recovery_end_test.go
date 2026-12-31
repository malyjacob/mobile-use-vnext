package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestRecoveryEnd(t *testing.T) {
	cases := []struct {
		name  string
		facts recoveryFacts
		want  *protocol.Recovery
	}{
		{
			name: "end_refused_borrowed_first",
			facts: recoveryFacts{
				Tool:      "end",
				ErrorCode: protocol.CodeEndBorrowed,
				Outcome:   OutcomeNotExecuted,
			},
			want: protocol.RecoveryUser("Ask the user whether ending the session with borrowed tasks is authorized."),
		},
		{
			name: "end_refused_borrowed_replay",
			facts: recoveryFacts{
				Tool:      "end",
				Replay:    true,
				ErrorCode: protocol.CodeEndBorrowed,
				Outcome:   OutcomeNotExecuted,
			},
			want: protocol.RecoveryUser("Ask the user whether ending the session with borrowed tasks is authorized."),
		},
		{
			name: "end_refused_borrowed_after_user_stop",
			facts: recoveryFacts{
				Tool:            "end",
				Replay:          true,
				ErrorCode:       protocol.CodeEndBorrowed,
				Outcome:         OutcomeNotExecuted,
				OrigSessionStop: true,
			},
			want: protocol.RecoveryStop(""),
		},
		{
			name: "normal_end_cleanup_pending_no_stop",
			facts: recoveryFacts{
				Tool:               "end",
				Phase:              "ended",
				Outcome:            OutcomeExecuted,
				OrigSessionStop:    true,
				CleanupState:       protocol.CleanupPending,
				CleanupPendingOpID: "Pend1",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("Pend1"), ""),
		},
		{
			name: "normal_end_cleanup_pending_waited_status",
			facts: recoveryFacts{
				Tool:               "end",
				ViaStatus:          true,
				StatusWaited:       true,
				Phase:              "ended",
				Outcome:            OutcomeExecuted,
				CleanupState:       protocol.CleanupPending,
				CleanupPendingOpID: "Pend1",
			},
			want: protocol.RecoveryCheckMessage(msgStatusReplayWaitReplaced),
		},
		{
			name: "normal_end_cleanup_complete_never_stop",
			facts: recoveryFacts{
				Tool:            "end",
				Phase:           "ended",
				Outcome:         OutcomeExecuted,
				OrigSessionStop: true,
				CleanupState:    protocol.CleanupComplete,
			},
			want: nil,
		},
		{
			name: "normal_end_cleanup_unconfirmed",
			facts: recoveryFacts{
				Tool:         "end",
				Phase:        "ended",
				Outcome:      OutcomeExecuted,
				CleanupState: protocol.CleanupUnconfirmed,
			},
			want: nil,
		},
		{
			name: "reference_unknown_phase",
			facts: recoveryFacts{
				Tool:      "end",
				Phase:     "reference_unknown",
				ErrorCode: protocol.CodeOperationUnknown,
				Outcome:   OutcomeUncertain,
			},
			want: protocol.RecoveryCheckMessage("Verify the original operation's effect before assuming it did not run."),
		},
		{
			name: "request_closed_without_unadmitted_proof",
			facts: recoveryFacts{
				Tool:                     "end",
				RequestClosed:            true,
				RequestClosedNotAdmitted: false,
			},
			want: protocol.RecoveryCheckMessage("Verify the original operation's effect before assuming it did not run."),
		},
		{
			name: "closed_before_admission_proven",
			facts: recoveryFacts{
				Tool:                     "end",
				Phase:                    "closed_before_admission",
				Outcome:                  OutcomeNotExecuted,
				RequestClosed:            true,
				RequestClosedNotAdmitted: true,
			},
			want: nil,
		},
		{
			name: "closed_before_admission_rec_flag",
			facts: recoveryFacts{
				Tool:          "end",
				RequestClosed: true,
				Rec:           opRecoveryRecord{RequestClosedProvenNotAdmitted: true},
			},
			want: nil,
		},
		{
			name: "session_not_found",
			facts: recoveryFacts{
				Tool:      "end",
				ErrorCode: protocol.CodeSessionNotFound,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "observation_not_found",
			facts: recoveryFacts{
				Tool:      "end",
				ErrorCode: protocol.CodeObservationGone,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "operation_not_found",
			facts: recoveryFacts{
				Tool:      "end",
				ErrorCode: protocol.CodeOperationNotFound,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "reference_has_no_session",
			facts: recoveryFacts{
				Tool:      "end",
				ErrorCode: protocol.CodeReferenceNoSession,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "session_ended_without_clear_fact",
			facts: recoveryFacts{
				Tool:             "end",
				ErrorCode:        protocol.CodeSessionEnded,
				OrigSessionEnded: false,
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
		},
		{
			name: "session_ended_clear_no_pending",
			facts: recoveryFacts{
				Tool:             "end",
				ErrorCode:        protocol.CodeSessionEnded,
				OrigSessionEnded: true,
				CleanupState:     protocol.CleanupComplete,
			},
			want: nil,
		},
		{
			name: "session_ended_clear_with_pending",
			facts: recoveryFacts{
				Tool:               "end",
				ErrorCode:          protocol.CodeSessionEnded,
				OrigSessionEnded:   true,
				CleanupState:       protocol.CleanupPending,
				CleanupPendingOpID: "Pend2",
			},
			want: protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("Pend2"), ""),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := planRecovery(tc.facts)
			assertRecoveryEqual(t, tc.name, got, tc.want)
		})
	}
}
