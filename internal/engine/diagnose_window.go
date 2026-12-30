package engine

import (
	"cmp"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"maps"
	"slices"
	"time"
)

type diagnosisQuery struct {
	d        *p.DiagnosisView
	detail   bool
	now      time.Time
	format   publicTimeFormatter
	records  map[string]uint64
	ledger   diagLedger
	fallback []*operationState
}

// Diagnose snapshots the caller's own records. Ranking, quantiles, fallback
// aggregation and byte-budget trimming run after releasing the engine lock.
func (e *Engine) Diagnose(agent string, req *p.DiagnoseRequest) (*p.Result, *p.APIError) {
	q := diagnosisQuery{detail: req != nil && req.Detail, d: &p.DiagnosisView{Issues: []p.DiagnosisIssue{}}}
	e.mu.Lock()
	q.now = time.Now()
	q.format = publicTimeFormatter{offsetMinutes: e.utcOffsetMinutes, valid: e.utcOffsetValid}
	if req != nil && req.HasRef {
		q.referenceLocked(e, agent, req.Reference)
	} else {
		q.windowLocked(e, agent)
	}
	e.mu.Unlock()
	if q.d.Window != nil {
		q.projectWindow()
	} else if q.d.Record != nil {
		q.projectRecord()
	}
	trimDiagnosisBudget(q.d, maxDiagnosisBytes)
	return &p.Result{Diagnosis: q.d}, nil
}
func (q *diagnosisQuery) time(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return q.format.format(t)
}
func (q *diagnosisQuery) duration(key string, a, b time.Time) {
	if ms := diagElapsed(a, b); ms != nil {
		q.timing(key, int64(*ms))
	}
}
func (q *diagnosisQuery) timing(key string, ms int64) {
	if q.d.TimingMS == nil {
		q.d.TimingMS = map[string]int64{}
	}
	q.d.TimingMS[key] = ms
}
func (q *diagnosisQuery) sessionLocked(e *Engine, s *sessionState, frozen *p.Cleanup) {
	d := q.d
	if q.detail {
		q.duration("service_uptime", e.startedAt, q.now)
	}
	if s == nil {
		return
	}
	end := q.now
	if s.State == SessionEnded && !s.EndedAt.IsZero() && s.EndedAt.Before(end) {
		end = s.EndedAt
	}
	if q.detail {
		q.duration("session_elapsed", s.StartedAt, end)
	}
	if q.detail || s.State == SessionEnded || d.Window != nil {
		v := &p.DiagnosisSession{Origin: s.Origin, State: s.State, Mode: s.Mode, Reason: s.Reason}
		if d.Window != nil {
			v.ElapsedMS = diagElapsed(s.StartedAt, end)
			if q.detail {
				v.Started = q.time(s.StartedAt)
				v.Ended = q.time(s.EndedAt)
			}
		} else if q.detail {
			q.boundary(s.StartedAt, "session", "active", "")
			if s.State == SessionStarting && len(d.Timeline) > 0 {
				d.Timeline[0].Code = "starting"
			}
			q.boundary(s.EndedAt, "session", s.Reason, "")
		}
		d.Session = v
	}
	c := e.cleanupForSessionLocked(s)
	v := cleanupViewOf(c)
	if v == nil {
		v = frozen
	}
	if v != nil {
		d.Cleanup = &p.DiagnosisCleanup{State: v.State, Exec: v.Execution, Tasks: v.Tasks, Recents: v.Recents, Display: v.Display}
		if q.detail && c != nil && !c.StartedAt.IsZero() && c.State != p.CleanupComplete {
			q.duration("cleanup", c.StartedAt, q.now)
		}
		if d.Window == nil || s.State != SessionEnded {
			e.appendCleanupIssueLocked(&d.Issues, c)
		}
	}
}
func (e *Engine) diagnosisSessionsLocked(agent string) (active, last *sessionState) {
	consider := func(s *sessionState) {
		if s == nil || s.Agent != agent {
			return
		}
		if s.State != SessionEnded {
			if s == e.session {
				active = s
			}
			return
		}
		if last == nil || s.EndedAt.After(last.EndedAt) || s.EndedAt.Equal(last.EndedAt) && s.Epoch > last.Epoch {
			last = s
		}
	}
	consider(e.session)
	consider(e.lastSession)
	for _, r := range e.retired {
		if r != nil {
			consider(r.session)
		}
	}
	return
}
func (q *diagnosisQuery) windowLocked(e *Engine, agent string) {
	d := q.d
	d.Coverage = "own_records"
	w := &p.DiagnosisWindow{}
	d.Window = w
	active, last := e.diagnosisSessionsLocked(agent)
	s := active
	if s != nil {
		d.Coverage = "session"
	} else if last != nil {
		s = last
		d.Coverage = "last_session"
	}
	if state, reason := e.availabilityLocked(q.now); state != AvailabilityReady && reason != "" {
		d.Issues = append(d.Issues, p.DiagnosisIssue{Phase: "availability", Code: reason})
	}
	if e.droppedUnconfirmed > 0 {
		d.HistoricalIssues = []p.DiagnosisIssue{{Phase: "cleanup", Code: "retired_cleanup_dropped"}}
	}
	if last != nil {
		e.appendCleanupIssueLocked(&d.HistoricalIssues, e.cleanupForSessionLocked(last))
		d.HistoricalIssues = slices.Compact(d.HistoricalIssues)
	}
	q.sessionLocked(e, s, nil)
	full := s != nil && s.diagnostics != nil
	if full {
		q.ledger = s.diagnostics.clone()
		w.Stats.Coverage = "full_session"
	} else {
		q.ledger = *newDiagLedger()
		w.Stats.Coverage = "retained_records"
		if s != nil {
			w.Stats.Coverage = "partial_session"
		}
	}
	a := &q.ledger
	q.records = make(map[string]uint64)
	var recent recentSchedules
	for _, op := range e.operations {
		if op.Agent != agent {
			continue
		}
		if q.detail {
			recent.add(&op.schedule)
		}
		q.records[op.ID] = op.diag.registration
		if s != nil {
			if op.diag.origin != "" {
				if op.diag.origin != s.Origin || op.diag.epoch != s.Epoch {
					continue
				}
			} else if full || op.SessionOrigin != s.Origin && (op.SessionOrigin != "" || s.StartedAt.IsZero() || op.CreatedAt.Before(s.StartedAt) || !s.EndedAt.IsZero() && op.CreatedAt.After(s.EndedAt)) {
				continue
			}
		}
		a.inc(&a.ops.Retained)
		if op.State == OperationRunning {
			a.admit(op)
			a.inc(&a.ops.Running)
			continue
		}
		if !full {
			// Only bounded immutable facts survive the lock. In particular no shell,
			// activity target, request, tree or live session escapes with a fallback.
			x := &operationState{ID: op.ID, Kind: op.Kind, State: op.State, Phase: op.Phase, Outcome: op.Outcome, CreatedAt: op.CreatedAt, FinishedAt: op.FinishedAt, diag: op.diag, schedule: op.schedule, ActAction: diagActionOf(op), AppKind: op.AppKind, Wait: op.Wait, Watch: op.Watch, Warnings: slices.Clone(op.Warnings), AutoRecovery: op.AutoRecovery, TextInput: op.TextInput, Effect: op.Effect, ActWatch: op.ActWatch}
			if op.Error != nil {
				x.Error = &p.Error{Code: op.Error.Code}
			}
			q.fallback = append(q.fallback, x)
		}
	}
	if q.detail {
		d.Schedule = recent.snapshot(q.now)
	}
	if q.detail || a.evicted != 0 {
		w.Retention = &p.DiagnosisRetention{}
		if full {
			w.Retention.OperationsEvicted = new(a.evicted)
		}
		if s != nil {
			for _, o := range e.observations {
				if o.Agent == agent && o.SessionEpoch == s.Epoch && o.Origin == s.Origin {
					w.Retention.ObservationsRetained++
				}
			}
		}
	}
}
func (q *diagnosisQuery) retained(id string, n uint64) bool { return n != 0 && q.records[id] == n }
func (q *diagnosisQuery) projectWindow() {
	d := q.d
	w := d.Window
	a := &q.ledger
	slices.SortFunc(q.fallback, func(x, y *operationState) int {
		if c := operationFinishedAt(x).Compare(operationFinishedAt(y)); c != 0 {
			return c
		}
		return cmp.Compare(x.ID, y.ID)
	})
	for _, op := range q.fallback {
		a.finish(op)
	}
	d.EventsLimited = a.limited
	d.ArithmeticLimited = a.arithmetic
	if a.arithmetic && w.Stats.Coverage == "full_session" {
		w.Stats.Coverage = "partial_session"
	}
	d.Truncated = a.issueOverflow
	for _, i := range a.issues {
		if slices.Contains(d.Issues, i) {
			continue
		}
		if len(d.Issues) == 8 {
			d.Truncated = true
			break
		}
		d.Issues = append(d.Issues, i)
	}
	w.Operations = a.ops
	w.Tools = a.tools
	w.Observation = a.published
	w.WarningCounts = a.warnings
	d.ErrorCounts = a.failures
	if a.wait.Total != 0 {
		w.Wait = &a.wait
	}
	if a.quality != (p.DiagnosisQualityCounts{}) {
		w.Quality = &a.quality
	}
	if q.detail || a.queue.Queued != 0 || a.queue.Rejected != 0 {
		w.Queue = &a.queue
	}
	limit := 8
	if q.detail {
		limit = 16
		w.Actions = a.actions
		w.AppActions = a.apps
		w.QualityStop = a.stops
		if w.Wait != nil {
			w.WaitBreakdown = &a.breakdown
			w.WaitMS = &a.waitMS
		}
		if a.published.Published != 0 {
			w.Tree = &a.tree
		}
		if a.visual != (p.DiagnosisVisualCounts{}) {
			w.Visual = &a.visual
		}
		if a.nodes.Samples > 0 {
			w.Nodes = &a.nodes
		}
		if a.identity.Comparisons > 0 {
			w.Identity = &a.identity
		}
		if a.scroll.Total > 0 {
			w.Scroll = &a.scroll
		}
		if a.text.Total > 0 {
			w.Text = &a.text
		}
		if a.recovery.Total > 0 {
			w.AutoRecovery = &a.recovery
		}
		if a.watch.Standalone != 0 || a.watch.Attached != 0 {
			w.Watch = &a.watch
		}
		if a.cache != (p.DiagnosisCache{}) {
			w.Cache = &a.cache
		}
		for _, x := range a.recent {
			v := x.line
			if w.Stats.Coverage != "full_session" {
				v.Seq = 0
			}
			v.At = q.time(x.at)
			v.Retained = new(q.retained(v.OperationID, x.registration))
			d.Timeline = append(d.Timeline, v)
		}
		for _, x := range a.slow {
			v := *x.slow
			v.Retained = q.retained(v.OperationID, x.registration)
			w.Slowest = append(w.Slowest, v)
		}
		for i, f := range a.stages {
			if f.count != 0 {
				m := f.metric()
				m.Name = stageNames[i]
				d.Stages = append(d.Stages, m)
			}
		}
	}
	for _, x := range a.selected(limit) {
		v := x.value
		v.Retained = q.retained(v.OperationID, x.registration)
		if q.detail {
			v.At = q.time(x.at)
		}
		if v.Count == 1 {
			v.Count = 0
		}
		w.Events = append(w.Events, v)
	}
	if f, ok := a.streams["all"]; ok {
		m := f.metric()
		m.Count = 0
		m.Calls = 0
		m.Avg = nil
		w.PerformanceMS = &m
		if q.detail {
			delete(a.streams, "all")
			keys := slices.Sorted(maps.Keys(a.streams))
			a.streams["all"] = f
			for _, k := range append([]string{"all"}, keys...) {
				v := a.streams[k].metric()
				v.Tool = k
				v.Calls = 0
				w.Performance = append(w.Performance, v)
			}
		}
	}
	a.streams = nil
	a.stages = [9]diagStream{}
	prefix := "当前会话"
	if d.Coverage == "last_session" {
		prefix = "最近结束的会话"
	} else if d.Coverage == "own_records" {
		prefix = "本人保留记录"
	}
	if w.Stats.Coverage == "partial_session" {
		prefix += "（统计不完整）"
	}
	switch {
	case a.ops.Uncertain > 0:
		d.Summary = prefix + "存在执行结果不确定的操作"
	case len(d.Issues) > 0 && (d.Issues[0].Phase == "availability" || d.Issues[0].Phase == "cleanup"):
		d.Summary = prefix + "存在可用性或收尾问题"
	case a.ops.Errors > 0:
		d.Summary = prefix + "记录到操作错误"
	case a.ops.Partial > 0:
		d.Summary = prefix + "存在部分执行的操作"
	case a.published.Failed > 0:
		d.Summary = prefix + "存在观察失败"
	case a.text.EnterNewline > 0 || a.text.ReadbackMismatch > 0:
		d.Summary = prefix + "存在文本提交或回读警告"
	case a.wait.Timeout > 0:
		d.Summary = prefix + "记录到等待超时"
	case len(a.warnings) > 0:
		d.Summary = prefix + "存在操作警告"
	case a.ops.Running > 0:
		d.Summary = prefix + "有操作仍在进行"
	case a.ops.Total == 0:
		d.Summary = prefix + "中没有操作"
	default:
		d.Summary = prefix + "未记录到问题"
	}
}
