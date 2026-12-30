package engine

import (
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"slices"
	"time"
)

func (q *diagnosisQuery) boundary(t time.Time, phase, code, id string) {
	if q.detail && !t.IsZero() && code != "" {
		q.d.Timeline = append(q.d.Timeline, p.DiagnosisEvent{At: q.time(t), Phase: phase, Code: code, OperationID: id})
	}
}
func (e *Engine) registeredLocked(agent, id string, seq uint64) bool {
	op := e.operations[id]
	return seq != 0 && op != nil && op.Agent == agent && op.diag.registration == seq
}
func (q *diagnosisQuery) referenceLocked(e *Engine, agent, id string) {
	d := q.d
	kind, o, op := e.findReferenceLocked(id)
	if kind == "P" && op != nil && op.Agent == agent {
		d.Coverage = "original_record"
		d.Operation = op.ID
		d.Record = &p.DiagnosisRecord{}
		s := e.diagOwnerLocked(op)
		if s == nil && op.diag.origin != "" && op.SessionSnapshot != nil && op.SessionSnapshot.Agent == agent && op.SessionSnapshot.Origin == op.diag.origin {
			s = sessionFromSnapshot(op.SessionSnapshot, op.diag.epoch)
		}
		if s != nil && s == e.session && op.SessionOrigin == s.Origin {
			e.renewCurrentSessionLocked(s, q.now)
		}
		q.sessionLocked(e, s, op.CleanupSnapshot)
		q.operationLocked(e, op, s)
		return
	}
	if kind == "O" && o != nil && o.Agent == agent {
		d.Coverage = "original_record"
		d.Record = &p.DiagnosisRecord{}
		s := e.sessionByEpochLocked(o.SessionEpoch)
		if s != nil && (s.Agent != agent || s.Origin != o.Origin) {
			s = nil
		}
		if s == nil && o.SessionSnapshot != nil && o.SessionSnapshot.Origin == o.Origin && o.SessionSnapshot.Agent == agent {
			s = sessionFromSnapshot(o.SessionSnapshot, o.SessionEpoch)
		}
		if s != nil && s == e.session {
			e.renewCurrentSessionLocked(s, q.now)
		}
		q.sessionLocked(e, s, o.CleanupSnapshot)
		q.observationLocked(e, o)
		return
	}
	d.Coverage = "record_unavailable"
	d.Summary = "未找到可用的原记录"
}
func (q *diagnosisQuery) frameLocked(e *Engine, f *diagFrame, agent string) {
	if f == nil {
		return
	}
	d := q.d
	r := d.Record
	v := f.obs
	if q.detail && v.ID != "" {
		o := e.observations[v.ID]
		v.Retained = new(o != nil && o.Agent == agent && o.frame == f)
	} else {
		v.ImageMissing = nil
		v.ImageError = ""
	}
	r.Observation = &v
	if v.Status == "failed" {
		return
	}
	if f.quality != nil {
		r.Quality = new(*f.quality)
	}
	t := f.tree
	if q.detail {
		r.Comparison = f.comparison
		r.Identity = f.identity
	} else if d.Operation != "" {
		t = p.DiagnosisTree{TreeChange: t.TreeChange}
	} else {
		t.Previous = ""
	}
	if t != (p.DiagnosisTree{}) {
		r.Tree = &t
	}
	if f.visual != "" {
		r.Visual = &p.DiagnosisVisual{Change: f.visual}
	}
}
func (q *diagnosisQuery) observationLocked(e *Engine, o *observationState) {
	d := q.d
	r := d.Record
	q.frameLocked(e, o.frame, o.Agent)
	if r.Observation == nil {
		r.Observation = &p.DiagnosisObservation{ID: o.ID, Status: "complete"}
	}
	r.Observation.Origin = o.Origin
	r.Observation.Revision = new(uint64(o.Revision))
	source := o.source
	if ok := e.registeredLocked(o.Agent, source.OperationID, o.sourceSeq); q.detail || !ok {
		source.Retained = &ok
	}
	r.Source = &source
	if age := diagElapsed(o.CapturedAt, q.now); age != nil {
		r.Capture = &p.DiagnosisCapture{AgeMS: *age}
	}
	l := &p.DiagnosisLifecycle{State: o.Status, ClaimedBy: o.ClaimedBy}
	r.Lifecycle = l
	if l.State == ObservationReady && q.now.After(o.ActionableUntil) {
		l.State = ObservationExpired
	}
	if l.ClaimedBy != "" {
		l.ClaimedByRetained = new(e.registeredLocked(o.Agent, o.ClaimedBy, o.claimSeq))
	}
	if q.detail {
		if r.Capture != nil {
			r.Capture.CapturedAt = q.time(o.CapturedAt)
		}
		r.Screen = &p.DiagnosisScreen{Width: uint64(o.Screen.Width), Height: uint64(o.Screen.Height), Rotation: uint64(o.Screen.Rotation), Display: uint64(o.DisplayID)}
		l.RetiredAt = q.time(o.RetiredAt)
		l.ActionableUntil = q.time(o.ActionableUntil)
		q.boundary(o.CapturedAt, "observation", "captured", "")
		q.boundary(o.RetiredAt, "observation", "retired", "")
	}
}
func (q *diagnosisQuery) operationLocked(e *Engine, op *operationState, s *sessionState) {
	d := q.d
	r := d.Record
	info := &p.DiagnosisOperation{Tool: op.Kind, Action: diagActionOf(op), State: op.State, Phase: op.Phase, StagesPartial: op.diag.partial}
	r.OperationInfo = info
	if s != nil {
		info.Origin = s.Origin
		if q.detail {
			q.duration("session_offset", s.StartedAt, op.CreatedAt)
		}
	}
	if op.diag.input != "" || op.ObservationID != "" {
		refs := &p.DiagnosisReferences{Input: op.diag.input, Output: op.ObservationID}
		if refs.Input != "" && refs.Input[0] == 'P' {
			refs.InputRetained = new(e.registeredLocked(op.Agent, refs.Input, op.diag.inputSeq))
		}
		r.References = refs
	}
	if op.Kind == "act" || op.Kind == "app" && op.AppKind != "find" && op.AppKind != "list" {
		r.Input = &p.DiagnosisInput{Claimed: op.Claimed}
	}
	if op.schedule.last != 0 {
		item := op.schedule.snapshot(q.now)
		if item.EnqueueSeq != 0 {
			q.timing("queue_wait", item.WaitMS)
		}
		if q.detail || item.EnqueueSeq != 0 || item.ExitReason != "" {
			d.Schedule = []p.DiagnosisSchedule{item}
		}
	}
	q.frameLocked(e, op.diag.frame, op.Agent)
	if q.detail {
		r.Lifecycle = &p.DiagnosisLifecycle{CreatedAt: q.time(op.CreatedAt), FinishedAt: q.time(op.FinishedAt)}
		q.boundary(op.CreatedAt, "operation", "running", op.ID)
		q.boundary(op.FinishedAt, "operation", "finished", op.ID)
		r.WaitPlan = op.diag.plan
		for i, v := range diagStages(op) {
			if v.calls > 0 {
				d.Stages = append(d.Stages, p.DiagnosisMetric{Name: stageNames[i], Calls: v.calls, Elapsed: new(uint64(v.duration.Milliseconds()))})
			}
		}
	}
	if op.State != OperationFinished {
		q.duration("operation", op.CreatedAt, q.now)
		return
	}
	q.duration("operation", op.CreatedAt, op.FinishedAt)
	d.Outcome = op.Outcome
	if err := op.Error; err != nil {
		d.Issues = append([]p.DiagnosisIssue{{Phase: op.Phase, Code: err.Code}}, d.Issues...)
		r.Error = p.DiagnosisErrorOf(op.Phase, err)
	}
	if w := op.Wait; w != nil {
		v := &p.DiagnosisWait{Trigger: w.Trigger, Condition: w.Condition, Total: w.Total, ElapsedMS: w.ElapsedMS}
		if op.diag.plan != nil {
			v.Until = op.diag.plan.Until
		}
		if q.detail {
			v.ObservationID = w.ObservationID
			v.Matches = slices.Clone(w.Matches)
			v.Unknown = slices.Clone(w.Unknown)
			v.UnknownTotal = w.UnknownTotal
			v.TargetTotal = w.TargetTotal
			v.Truncated = w.Truncated
		}
		r.Wait = v
		q.timing("wait", w.ElapsedMS)
	}
	if t := op.TextInput; t != nil {
		r.TextInput = &p.DiagnosisText{Write: t.Write, Submit: t.Submit, Method: op.diag.method}
	}
	if info.Action == "scroll" && op.Activity.Direction != "" {
		v := &p.DiagnosisScroll{Direction: op.Activity.Direction, Amount: op.Activity.Amount}
		if op.Effect != nil {
			v.Effect = op.Effect.State
		}
		r.Scroll = v
	}
	if op.AutoRecovery != nil {
		r.AutoRecovery = new(*op.AutoRecovery)
	}
	r.Warnings = slices.Clone(op.Warnings)
	r.Watch = p.CloneWatchResult(op.Watch)
	if a := op.ActWatch; a != nil {
		v := &p.DiagnosisBurst{Status: a.Status, Summary: p.CloneWatchResult(a.Summary), CaptureStartAfterActionMS: a.CaptureStartAfterActionMS, CaptureToObservationMS: a.CaptureToObservationMS}
		if a.Error != nil {
			v.Error = a.Error.Code
		}
		r.ActWatch = v
	}
}
func (q *diagnosisQuery) projectRecord() {
	d := q.d
	r := d.Record
	slices.SortStableFunc(d.Timeline, func(a, b p.DiagnosisEvent) int {
		x, _ := time.Parse(time.RFC3339Nano, a.At)
		y, _ := time.Parse(time.RFC3339Nano, b.At)
		return x.Compare(y)
	})
	switch {
	case d.Outcome == OutcomeUncertain:
		d.Summary = "主动作执行结果不确定"
		if r.Observation != nil && r.Observation.Status == "complete" {
			d.Summary += "，后置观察成功"
		}
	case d.Cleanup != nil && d.Cleanup.State != p.CleanupComplete:
		d.Summary = "原会话收尾尚未确认"
	case r.Error != nil:
		d.Summary = "原操作记录到错误"
	case d.Outcome == "partial":
		d.Summary = "主动作部分执行"
	case r.Observation != nil && r.Observation.Status == "failed":
		d.Summary = "观察失败"
	case slices.ContainsFunc(r.Warnings, func(w p.WarningView) bool {
		return w.Code == "text_enter_newline" || w.Code == "text_readback_mismatch"
	}):
		d.Summary = "文本提交或回读存在警告"
	case r.Wait != nil && r.Wait.Trigger == "timeout":
		d.Summary = "等待超时"
		if r.Wait.Condition == "unmet" {
			d.Summary += "，目标条件未满足"
		}
	case len(r.Warnings) > 0:
		d.Summary = "原操作存在警告"
	case r.OperationInfo != nil && r.OperationInfo.State == "running":
		d.Summary = "原操作仍在进行"
	case d.Operation != "":
		d.Summary = "原操作未记录到问题"
	case r.Lifecycle.ClaimedBy != "" && r.Lifecycle.State == "retired":
		d.Summary = "观察已被认领并退休"
	default:
		d.Summary = "原观察记录可用"
	}
}
