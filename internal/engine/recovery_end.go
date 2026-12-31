package engine

import "github.com/malyjacob/mobile-use-vnext/internal/protocol"

// Controlled English messages for end recovery (end.md).
const (
	msgEndBorrowedUser = "Ask the user whether ending the session with borrowed tasks is authorized."
	msgEndUnknownOp    = "Verify the original operation's effect before assuming it did not run."
)

// planEndRecovery implements end.md.
// Normal explicit end success must not produce T for the revocation it triggered.
func planEndRecovery(f recoveryFacts) *protocol.Recovery {
	// Normal explicit end success (including repeat calls resolving to an already-ended session)
	// is exempt from user-STOP T override per contract.md §组合顺序 #2 and end.md.
	if f.ErrorCode == "" && (f.Phase == "ended" || f.Outcome == OutcomeExecuted) {
		if f.CleanupState == protocol.CleanupPending && f.CleanupPendingOpID != "" {
			return recB(f, f.CleanupPendingOpID, "")
		}
		return nil
	}

	if r := planCommonStop(f); r != nil {
		return r
	}

	if f.ErrorCode == protocol.CodeEndBorrowed {
		return recU(msgEndBorrowedUser)
	}

	if f.Phase == "closed_before_admission" || f.Rec.RequestClosedProvenNotAdmitted || f.RequestClosedNotAdmitted {
		return nil
	}

	if f.Phase == "reference_unknown" ||
		f.ErrorCode == protocol.CodeOperationUnknown ||
		(f.RequestClosed && !f.RequestClosedNotAdmitted && !f.Rec.RequestClosedProvenNotAdmitted) {
		return recC(msgEndUnknownOp)
	}

	if f.ErrorCode == protocol.CodeSessionEnded {
		if f.OrigSessionEnded && f.CleanupState == protocol.CleanupPending && f.CleanupPendingOpID != "" {
			return recB(f, f.CleanupPendingOpID, "")
		}
		if f.OrigSessionEnded {
			return nil
		}
		return recS(f, "")
	}

	switch f.ErrorCode {
	case protocol.CodeSessionNotFound, protocol.CodeObservationGone,
		protocol.CodeOperationNotFound, protocol.CodeReferenceNoSession:
		return recS(f, "")
	}

	return planCommonAdmission(f, false)
}
