package engine

import (
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"maps"
	"math"
	"slices"
	"time"
)

func diagnosisPlan(r *p.WaitForRequest) *p.DiagnosisPlan {
	return &p.DiagnosisPlan{Until: r.EffectiveUntil(), Stable: r.Stable, TimeoutMS: uint64(r.TimeoutSeconds) * 1000}
}

type diagFrame struct {
	obs        p.DiagnosisObservation
	quality    *p.Quality
	tree       p.DiagnosisTree
	comparison *p.DiagnosisComparison
	identity   *p.DiagnosisIdentity
	visual     string
}
type diagOperation struct {
	registration, inputSeq uint64
	epoch                  int64
	origin, input, method  string
	sealed, partial        bool
	plan                   *p.DiagnosisPlan
	frame                  *diagFrame
	stages                 [9]diagStage
}
type diagStage struct {
	calls    uint64
	duration time.Duration
}

var stageNames = [...]string{"queue", "revalidate", "dispatch", "settle", "capture", "projection", "image", "wait", "watch"}

const (
	stageQueue = iota
	stageRevalidate
	stageDispatch
	stageSettle
	stageCapture
	stageProjection
	stageImage
	stageWait
	stageWatch
)

func (e *Engine) nextRegistrationLocked() uint64 {
	if e.registration == math.MaxUint64 {
		return 0
	}
	e.registration++
	return e.registration
}
func (op *operationState) bindDiagnosis(s *sessionState) {
	if s != nil && s.Agent == op.Agent && !op.diag.sealed {
		op.diag.epoch = s.Epoch
		op.diag.origin = s.Origin
	}
}
func (e *Engine) diagnosisInputLocked(op *operationState, id string) {
	if op == nil || op.State != OperationRunning {
		return
	}
	if o := e.observations[id]; o != nil && o.Agent == op.Agent {
		op.diag.input = id
	}
	if prior := e.operations[id]; prior != nil && prior != op && prior.Agent == op.Agent {
		op.diag.input = id
		op.diag.inputSeq = prior.diag.registration
	}
}
func (e *Engine) diagOwnerLocked(op *operationState) *sessionState {
	if op.diag.origin == "" {
		return nil
	}
	s := e.sessionByEpochLocked(op.diag.epoch)
	if s == nil || s.Agent != op.Agent || s.Origin != op.diag.origin {
		return nil
	}
	return s
}
func (e *Engine) sealDiagnosisLocked(op *operationState) {
	if op.diag.sealed || op.State != OperationFinished {
		return
	}
	op.diag.sealed = true
	if s := e.diagOwnerLocked(op); s != nil && s.diagnostics != nil {
		s.diagnostics.finish(op)
	}
}
func diagActionOf(op *operationState) string {
	switch op.Kind {
	case "act":
		if op.ActAction != "" {
			return op.ActAction
		}
		return op.Activity.Action
	case "app":
		return op.AppKind
	}
	return ""
}
func diagElapsed(a, b time.Time) *uint64 {
	if a.IsZero() || b.IsZero() || b.Before(a) {
		return nil
	}
	return new(uint64(b.Sub(a).Milliseconds()))
}
func diagStages(op *operationState) [9]diagStage {
	v := op.diag.stages
	q := op.schedule.item
	if q.EnqueueSeq != 0 && (q.AcquireSeq != 0 || q.ExitSeq != 0) {
		v[stageQueue] = diagStage{calls: 1, duration: time.Duration(q.WaitMS) * time.Millisecond}
	}
	if op.Wait != nil && op.Wait.ElapsedMS >= 0 {
		v[stageWait] = diagStage{calls: 1, duration: time.Duration(op.Wait.ElapsedMS) * time.Millisecond}
	}
	return v
}

// diagLedger belongs to a single live or retired session. Its maps contain only
// closed protocol keys. Readers clone the maps and share immutable AVL roots.
type diagLedger struct {
	diagSamples
	ops                                             p.DiagnosisOperations
	evicted, nodeSum                                uint64
	tools, actions, apps, failures, warnings, stops map[string]uint64
	issues                                          []p.DiagnosisIssue
	issueOverflow                                   bool
	streams                                         map[string]diagStream
	stages                                          [9]diagStream
	wait                                            p.DiagnosisWaitCounts
	breakdown                                       p.DiagnosisBreakdown
	waitMS                                          p.DiagnosisWaitMS
	published                                       p.DiagnosisPublished
	quality                                         p.DiagnosisQualityCounts
	tree                                            p.DiagnosisTreeCounts
	visual                                          p.DiagnosisVisualCounts
	nodes                                           p.DiagnosisNodes
	identity                                        p.DiagnosisIdentityCounts
	scroll                                          p.DiagnosisScrollCounts
	text                                            p.DiagnosisTextCounts
	recovery                                        p.DiagnosisRecoveryCounts
	watch                                           p.DiagnosisWatchCounts
	queue                                           p.DiagnosisQueue
	cache                                           p.DiagnosisCache
}

func newDiagLedger() *diagLedger {
	return &diagLedger{tools: map[string]uint64{}, streams: map[string]diagStream{}}
}
func (s diagLedger) clone() diagLedger {
	s.tools = maps.Clone(s.tools)
	s.actions = maps.Clone(s.actions)
	s.apps = maps.Clone(s.apps)
	s.failures = maps.Clone(s.failures)
	s.warnings = maps.Clone(s.warnings)
	s.stops = maps.Clone(s.stops)
	s.streams = maps.Clone(s.streams)
	s.issues = slices.Clone(s.issues)
	s.events = slices.Clone(s.events)
	s.recent = slices.Clone(s.recent)
	s.slow = slices.Clone(s.slow)
	return s
}
func (s *diagLedger) add(dst *uint64, v uint64) { saturated(dst, v, &s.arithmetic) }
func (s *diagLedger) inc(dst *uint64)           { s.add(dst, 1) }
func (s *diagLedger) count(m *map[string]uint64, k string) {
	if *m == nil {
		*m = map[string]uint64{}
	}
	if k == "" {
		k = "unknown"
	}
	v := (*m)[k]
	s.inc(&v)
	(*m)[k] = v
}
func (s *diagLedger) admit(op *operationState) {
	s.inc(&s.ops.Total)
	s.count(&s.tools, op.Kind)
	switch op.Kind {
	case "act":
		s.count(&s.actions, diagActionOf(op))
	case "app":
		s.count(&s.apps, op.AppKind)
	}
}
func (s *diagLedger) finish(op *operationState) {
	s.admit(op)
	s.inc(&s.ops.Finished)
	seq := s.ops.Finished
	elapsed := diagElapsed(op.CreatedAt, op.FinishedAt)
	line := p.DiagnosisEvent{Seq: seq, Tool: op.Kind, Action: diagActionOf(op), OperationID: op.ID, Phase: op.Phase, Outcome: op.Outcome}
	x := diagSample{registration: op.diag.registration, seq: seq, at: op.FinishedAt}
	emit := func(kind, code, reason, condition string, ms *uint64) {
		s.event(diagEventSample{registration: x.registration, seq: seq, at: x.at, value: p.DiagnosisRepresentative{OperationID: op.ID, Tool: op.Kind, Action: line.Action, Kind: kind, Code: code, Reason: reason, Condition: condition, ElapsedMS: ms}})
	}
	if elapsed != nil {
		x.slow = &p.DiagnosisSlow{OperationID: op.ID, Tool: op.Kind, Action: line.Action, OperationMS: *elapsed}
		for _, k := range []string{"all", op.Kind} {
			f := s.streams[k]
			f.add(*elapsed, 1, 8192)
			s.streams[k] = f
			s.arithmetic = s.arithmetic || f.sumLimited || f.countLimited
		}
	}
	for i, v := range diagStages(op) {
		if v.calls == 0 {
			continue
		}
		ms := uint64(v.duration.Milliseconds())
		f := &s.stages[i]
		f.add(ms, v.calls, 8192)
		s.arithmetic = s.arithmetic || f.sumLimited || f.callsLimited || f.countLimited
		if x.slow != nil {
			switch i {
			case stageQueue:
				x.slow.QueueWaitMS = &ms
			case stageWait:
				x.slow.WaitMS = &ms
			case stageSettle:
				x.slow.SettleMS = &ms
			}
		}
	}
	if op.Error != nil {
		s.inc(&s.ops.Errors)
		line.Error = op.Error.Code
		emit("error", line.Error, "", "", elapsed)
	}
	if op.Error != nil || op.Outcome == OutcomeUncertain {
		code := diagnosisFailureCode(op)
		if code != "" {
			s.count(&s.failures, code)
		}
		issue := p.DiagnosisIssue{Phase: op.Phase, Code: code}
		if i := slices.Index(s.issues, issue); i >= 0 {
			s.issues = slices.Delete(s.issues, i, i+1)
		}
		if len(s.issues) == 8 {
			s.issueOverflow = true
			s.issues = s.issues[:7]
		}
		s.issues = slices.Insert(s.issues, 0, issue)
	}
	switch op.Outcome {
	case OutcomeUncertain:
		s.inc(&s.ops.Uncertain)
		emit("outcome", op.Outcome, "", "", elapsed)
	case "partial":
		s.inc(&s.ops.Partial)
		emit("outcome", op.Outcome, "", "", elapsed)
	}
	for _, w := range op.Warnings {
		if slices.Contains(line.WarningCodes, w.Code) {
			continue
		}
		line.WarningCodes = append(line.WarningCodes, w.Code)
		s.count(&s.warnings, w.Code)
		emit("warning", w.Code, w.Reason, "", elapsed)
		switch w.Code {
		case "text_readback_mismatch":
			s.inc(&s.text.ReadbackMismatch)
		case "text_enter_newline":
			s.inc(&s.text.EnterNewline)
		}
	}
	if w := op.Wait; w != nil {
		line.WaitTrigger = w.Trigger
		line.Condition = w.Condition
		ms := uint64(w.ElapsedMS)
		s.inc(&s.wait.Total)
		s.add(&s.waitMS.Total, ms)
		s.waitMS.Max = max(ms, s.waitMS.Max)
		b := &s.breakdown
		if op.Kind == "wait_for" {
			s.inc(&b.Standalone)
		} else {
			s.inc(&b.Attached)
		}
		switch w.Trigger {
		case "exists":
			s.inc(&b.Exists)
		case "absent":
			s.inc(&b.Absent)
		case "unique":
			s.inc(&b.Unique)
		case "stable":
			s.inc(&b.Stable)
		case "elapsed":
			s.inc(&b.Elapsed)
		case "timeout":
			s.inc(&b.Timeout)
			s.inc(&s.wait.Timeout)
			emit("wait", "timeout", "", w.Condition, &ms)
			switch w.Condition {
			case "met":
				s.inc(&s.wait.TimeoutMet)
			case "unmet":
				s.inc(&s.wait.TimeoutUnmet)
			case "unknown":
				s.inc(&s.wait.TimeoutUnknown)
			default:
				s.inc(&s.wait.TimeoutUnspecified)
			}
		}
	}
	if f := op.diag.frame; f != nil {
		line.ObservationStatus = f.obs.Status
		s.observe(f)
		if f.obs.Status != "complete" {
			emit("observation", f.obs.Status, f.obs.Error, "", elapsed)
		}
	}
	if op.ActWatch != nil && op.ActWatch.Status == "failed" {
		emit("act_watch", "failed", op.ActWatch.Error.Code, "", elapsed)
	}
	s.effects(op)
	x.line = line
	s.push(x)
}
func (s *diagLedger) observe(f *diagFrame) {
	if f.obs.Status == "failed" {
		s.inc(&s.published.Failed)
		return
	}
	s.inc(&s.published.Published)
	if f.obs.Status == "partial" {
		s.inc(&s.published.Partial)
	} else {
		s.inc(&s.published.Complete)
	}
	if q := f.quality; q != nil {
		switch q.State {
		case "stable":
			s.inc(&s.quality.Stable)
		case "unstable":
			s.inc(&s.quality.Unstable)
		case "unknown":
			s.inc(&s.quality.Unknown)
		}
		if q.StopReason != "" {
			s.count(&s.stops, q.StopReason)
		}
	}
	if f.tree.Format == "full" {
		s.inc(&s.tree.Full)
	} else {
		s.inc(&s.tree.Delta)
	}
	switch f.tree.TreeChange {
	case "unchanged":
		s.inc(&s.tree.Unchanged)
	case "detail_only":
		s.inc(&s.tree.DetailOnly)
	case "matched_base":
		s.inc(&s.tree.MatchedBase)
	}
	switch f.visual {
	case "major":
		s.inc(&s.visual.Major)
	case "minor":
		s.inc(&s.visual.Minor)
	case "unchanged":
		s.inc(&s.visual.Unchanged)
	case "unknown":
		s.inc(&s.visual.Unknown)
	}
	if n := f.tree.Nodes; n != nil {
		if s.nodes.Samples == 0 || *n < s.nodes.Min {
			s.nodes.Min = *n
		}
		s.nodes.Max = max(s.nodes.Max, *n)
		s.inc(&s.nodes.Samples)
		s.add(&s.nodeSum, *n)
		s.nodes.Avg = s.nodeSum / s.nodes.Samples
	}
	if i := f.identity; i != nil {
		s.inc(&s.identity.Comparisons)
		s.add(&s.identity.Retained, i.Retained)
		s.add(&s.identity.Created, i.Created)
		s.add(&s.identity.Retired, i.Retired)
	}
}
func (s *diagLedger) effects(op *operationState) {
	q := op.schedule.item
	if q.EnqueueSeq != 0 {
		s.inc(&s.queue.Queued)
		s.add(&s.queue.WaitMS, uint64(q.WaitMS))
	}
	switch q.ExitReason {
	case "queue_timeout":
		s.inc(&s.queue.Timeout)
	case "queue_full":
		s.inc(&s.queue.Rejected)
	}
	if q.CacheHit != nil {
		if *q.CacheHit {
			s.inc(&s.cache.AppFindHits)
		} else {
			s.inc(&s.cache.AppFindMisses)
		}
	}
	switch diagActionOf(op) {
	case "scroll":
		s.inc(&s.scroll.Total)
		if op.Outcome == "not_executed" {
			s.inc(&s.scroll.NotExecuted)
		} else if op.Effect != nil {
			switch op.Effect.State {
			case "observed":
				s.inc(&s.scroll.Observed)
			case "not_observed":
				s.inc(&s.scroll.NotObserved)
			case "unknown":
				s.inc(&s.scroll.Unknown)
			}
		}
	case "text":
		s.inc(&s.text.Total)
		if op.diag.method != "" || op.TextStageAutoSubmit {
			s.inc(&s.text.SubmitRequested)
		}
		if op.TextInput != nil && op.TextInput.Submit == "executed" {
			s.inc(&s.text.SubmitExecuted)
		}
	}
	if v := op.AutoRecovery; v != nil {
		s.inc(&s.recovery.Total)
		switch v.Strategy {
		case "transient_retry":
			s.inc(&s.recovery.TransientRetry)
		case "text_rebind":
			s.inc(&s.recovery.TextRebind)
		case "container_rebind":
			s.inc(&s.recovery.ContainerRebind)
		case "scroll_rebind":
			s.inc(&s.recovery.ScrollRebind)
		}
	}
	if op.Watch != nil {
		s.inc(&s.watch.Standalone)
		s.inc(&s.watch.Complete)
		s.add(&s.watch.Dropped, uint64(op.Watch.DroppedFrames))
	} else if op.Kind == "watch" && op.Error != nil {
		s.inc(&s.watch.Standalone)
		s.inc(&s.watch.Failed)
	}
	if a := op.ActWatch; a != nil {
		s.inc(&s.watch.Attached)
		switch a.Status {
		case "complete":
			s.inc(&s.watch.Complete)
			s.add(&s.watch.Dropped, uint64(a.Summary.DroppedFrames))
		case "failed":
			s.inc(&s.watch.Failed)
		case "not_started":
			s.inc(&s.watch.NotStarted)
		}
	}
}
