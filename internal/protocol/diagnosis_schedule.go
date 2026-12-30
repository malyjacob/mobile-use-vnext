package protocol

import (
	"encoding/json/jsontext"
	"fmt"
)

// DiagnosisSchedule carries only one operation's scheduling facts. Zero sequence
// numbers are absent. CacheHit distinguishes a miss from an inapplicable cache.
type DiagnosisSchedule struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	CacheHit    *bool  `json:"cache_hit,omitzero"`
	QueueDepth  int    `json:"queue_depth,omitzero"`
	WaitMS      int64  `json:"wait_ms"`
	ExitReason  string `json:"exit_reason,omitzero"`
	EnqueueSeq  uint64 `json:"enqueue_seq,omitzero"`
	AcquireSeq  uint64 `json:"acquire_seq,omitzero"`
	ReleaseSeq  uint64 `json:"release_seq,omitzero"`
	ExitSeq     uint64 `json:"exit_seq,omitzero"`
}

// ValidScheduleExitReason also gates the engine's diagnostic projection.
func ValidScheduleExitReason(reason string) bool {
	switch reason {
	case "queue_full", "queue_timeout", "cancelled", CodeInternal:
		return true
	default:
		// Unknown codes default to 500. Only named public errors can be projected.
		return Status(reason) != 500
	}
}

func (s *DiagnosisSchedule) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var w struct {
		OperationID member[string] `json:"operation_id"`
		Tool        member[string] `json:"tool"`
		CacheHit    member[bool]   `json:"cache_hit"`
		QueueDepth  member[int]    `json:"queue_depth"`
		WaitMS      member[int64]  `json:"wait_ms"`
		ExitReason  member[string] `json:"exit_reason"`
		EnqueueSeq  member[uint64] `json:"enqueue_seq"`
		AcquireSeq  member[uint64] `json:"acquire_seq"`
		ReleaseSeq  member[uint64] `json:"release_seq"`
		ExitSeq     member[uint64] `json:"exit_seq"`
	}
	if err := readObject(dec, "diagnosis.schedule item", &w); err != nil {
		return err
	}
	if checkReference(w.OperationID.Value) != nil || w.OperationID.Value[0] != 'P' || !w.WaitMS.Present || w.WaitMS.Value < 0 {
		return fmt.Errorf("invalid diagnosis.schedule operation_id or wait_ms")
	}
	switch w.Tool.Value {
	case "app.find":
		if !w.CacheHit.Present {
			return fmt.Errorf("missing app.find schedule cache_hit")
		}
	case "snap", "watch", "app.list":
		if w.CacheHit.Present {
			return fmt.Errorf("unexpected schedule cache_hit")
		}
	case "start", "act", "shell", "wait_for", "observe", "app.open", "app.claim", "app.handoff", "app.close", "app.kill":
		if w.CacheHit.Present || w.EnqueueSeq.Present {
			return fmt.Errorf("unexpected schedule queue or cache")
		}
	default:
		return fmt.Errorf("invalid diagnosis.schedule tool")
	}
	if w.QueueDepth.Present != w.EnqueueSeq.Present ||
		(w.EnqueueSeq.Present && (w.QueueDepth.Value < 1 || w.QueueDepth.Value > 6 || w.EnqueueSeq.Value == 0)) ||
		(!w.EnqueueSeq.Present && w.WaitMS.Value != 0) ||
		(w.CacheHit.Value && (w.EnqueueSeq.Present || w.AcquireSeq.Present)) ||
		(!w.CacheHit.Present && !w.EnqueueSeq.Present && !w.AcquireSeq.Present && !w.ExitSeq.Present) {
		return fmt.Errorf("invalid diagnosis.schedule admission")
	}
	if (w.ExitSeq.Present && w.AcquireSeq.Present) ||
		(w.AcquireSeq.Present && w.AcquireSeq.Value <= w.EnqueueSeq.Value) ||
		(w.ReleaseSeq.Present && (!w.AcquireSeq.Present || w.ReleaseSeq.Value <= w.AcquireSeq.Value)) ||
		(w.ExitSeq.Present && w.ExitSeq.Value <= w.EnqueueSeq.Value) {
		return fmt.Errorf("invalid diagnosis.schedule transition")
	}
	if w.ExitSeq.Present != w.ExitReason.Present ||
		(w.ExitReason.Present && !ValidScheduleExitReason(w.ExitReason.Value)) ||
		(w.ExitReason.Value == "queue_full" && (w.EnqueueSeq.Present || w.CacheHit.Value)) ||
		(w.ExitReason.Value == "queue_timeout" && !w.EnqueueSeq.Present) {
		return fmt.Errorf("invalid diagnosis.schedule exit_reason")
	}
	*s = DiagnosisSchedule{
		OperationID: w.OperationID.Value, Tool: w.Tool.Value,
		QueueDepth: w.QueueDepth.Value, WaitMS: w.WaitMS.Value, ExitReason: w.ExitReason.Value,
		EnqueueSeq: w.EnqueueSeq.Value, AcquireSeq: w.AcquireSeq.Value,
		ReleaseSeq: w.ReleaseSeq.Value, ExitSeq: w.ExitSeq.Value,
	}
	if w.CacheHit.Present {
		s.CacheHit = new(w.CacheHit.Value)
	}
	return nil
}

func diagnosisWindow(coverage string) bool {
	return coverage == "session" || coverage == "last_session" || coverage == "own_records"
}

func validateSchedule(items []DiagnosisSchedule, coverage, operation string) error {
	window := diagnosisWindow(coverage) && operation == ""
	single := coverage == "original_record" && len(items) == 1 && operation != "" && items[0].OperationID == operation
	if len(items) == 0 || len(items) > 8 || (!window && !single) {
		return fmt.Errorf("invalid diagnosis.schedule scope or size")
	}
	for i, item := range items {
		for _, earlier := range items[:i] {
			if earlier.OperationID == item.OperationID {
				return fmt.Errorf("duplicate diagnosis.schedule operation")
			}
		}
	}
	return nil
}
