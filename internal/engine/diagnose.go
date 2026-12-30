package engine

import (
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"time"
)

const (
	maxDiagnosisBytes   = protocol.MaxDiagnosisBytes
	maxDiagnosisEntries = 8
)

// appendCleanupIssueLocked reports one controlled cleanup problem, never its
// internal error text.
func (e *Engine) appendCleanupIssueLocked(issues *[]protocol.DiagnosisIssue, cleanup *cleanupState) {
	if cleanup == nil {
		return
	}
	switch {
	case cleanup.Error != nil:
		*issues = append(*issues, protocol.DiagnosisIssue{
			Phase: "cleanup", Code: cleanup.Error.Code,
		})
	case cleanup.State == protocol.CleanupUnconfirmed:
		*issues = append(*issues, protocol.DiagnosisIssue{
			Phase: "cleanup", Code: protocol.CodeCleanupUnconfirmed,
		})
	}
}

func diagnosisFailureCode(op *operationState) string {
	if op.Error != nil && op.Error.Code != "" {
		return op.Error.Code
	}
	return op.Outcome
}

func operationFinishedAt(op *operationState) time.Time {
	if !op.FinishedAt.IsZero() {
		return op.FinishedAt
	}
	return op.CreatedAt
}
