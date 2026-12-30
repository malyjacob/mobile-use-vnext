package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"
)

const MaxDiagnosisBytes = 16 * 1024

var errDiagnosis = errors.New("invalid diagnosis")

type diagnosisBase DiagnosisView
type windowWire struct {
	diagnosisBase
	DiagnosisWindow
}
type recordWire struct {
	diagnosisBase
	DiagnosisRecord
}

func (d *DiagnosisView) MarshalJSONTo(enc *jsontext.Encoder) error {
	if d == nil {
		return writeNull(enc)
	}
	if !d.valid() {
		return errDiagnosis
	}
	var v any = (*diagnosisBase)(d)
	if d.Window != nil {
		v = &windowWire{diagnosisBase(*d), *d.Window}
	}
	if d.Record != nil {
		v = &recordWire{diagnosisBase(*d), *d.Record}
	}
	return json.MarshalEncode(enc, v, json.Deterministic(true))
}

func (d *DiagnosisView) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := readObjectValue(dec, "diagnosis")
	if err != nil {
		return errDiagnosis
	}
	var header struct {
		Coverage string `json:"coverage"`
	}
	if json.Unmarshal(raw, &header, json.RejectUnknownMembers(false)) != nil {
		return errDiagnosis
	}
	var x DiagnosisView
	switch {
	case diagnosisWindow(header.Coverage):
		var v windowWire
		if Decode(raw, &v) != nil {
			return errDiagnosis
		}
		x = DiagnosisView(v.diagnosisBase)
		x.Window = &v.DiagnosisWindow
	case header.Coverage == "original_record":
		var v recordWire
		if Decode(raw, &v) != nil {
			return errDiagnosis
		}
		x = DiagnosisView(v.diagnosisBase)
		x.Record = &v.DiagnosisRecord
	case header.Coverage == "record_unavailable":
		if Decode(raw, (*diagnosisBase)(&x)) != nil {
			return errDiagnosis
		}
	default:
		return errDiagnosis
	}
	// Preserve integer precision and reject missing required zeros, nulls and
	// non-canonical optional members, independent of input member order.
	b, err := JSON(&x)
	if err != nil || len(b) > MaxDiagnosisBytes {
		return errDiagnosis
	}
	a := raw.Clone()
	c := jsontext.Value(b)
	if a.Format(jsontext.ReorderRawObjects(true)) != nil || c.Format(jsontext.ReorderRawObjects(true)) != nil || !bytes.Equal(a, c) {
		return errDiagnosis
	}
	*d = x
	return nil
}
func oneOf(s, list string) bool     { return s != "" && slices.Contains(strings.Fields(list), s) }
func diagRef(s string, k byte) bool { return checkReference(s) == nil && s[0] == k }
func diagTool(s string) bool {
	return oneOf(s, "start end act app keepalive notify observe snap watch wait_for shell")
}
func diagAction(tool, a string) bool {
	if a == "" {
		return true
	}
	if tool == "app" {
		return oneOf(a, "find list open claim handoff close kill")
	}
	_, ok := actionMembers[a]
	return tool == "act" && ok
}
func diagWarning(c string) bool {
	return oneOf(c, "action_assumed ambiguous_point overlapped_point overlapped_trajectory text_focus_conflict text_readback_mismatch text_readback_unavailable text_enter_newline action_completion_unknown")
}
func diagError(c string) bool { return c == CodeInternal || Status(c) != 500 }
func diagTime(s string) bool  { _, e := time.Parse(time.RFC3339Nano, s); return e == nil }
func (d *DiagnosisView) valid() bool {
	if d.Summary == "" || d.Timeline != nil && len(d.Timeline) == 0 || d.Stages != nil && len(d.Stages) == 0 || len(d.Issues) > 8 || len(d.Timeline) > 8 || len(d.Stages) > 9 {
		return false
	}
	if d.Coverage == "record_unavailable" {
		return d.Summary == "未找到可用的原记录" && !d.Truncated && len(d.Issues) == 0 && d.Operation == "" && d.Outcome == "" && d.Record == nil && d.Window == nil && d.Cleanup == nil && d.Session == nil && d.TimingMS == nil && d.Schedule == nil && d.HistoricalIssues == nil && d.Timeline == nil && d.ErrorCounts == nil && d.Stages == nil && !d.EventsLimited && !d.ArithmeticLimited
	}
	if d.Schedule != nil && validateSchedule(d.Schedule, d.Coverage, d.Operation) != nil {
		return false
	}
	if d.HistoricalIssues != nil && validateHistoricalIssues(d.HistoricalIssues, d.Coverage) != nil {
		return false
	}
	for i, v := range d.Issues {
		if v.Phase == "" || v.Code == "" || slices.Contains(d.Issues[:i], v) {
			return false
		}
	}
	for k, v := range d.TimingMS {
		if v < 0 || !(oneOf(k, "service_uptime session_elapsed cleanup") || d.Operation != "" && oneOf(k, "operation queue_wait wait session_offset")) {
			return false
		}
	}
	if s := d.Session; s != nil {
		if !diagRef(s.Origin, 'P') || !oneOf(s.State, "active starting ended") || !oneOf(s.Mode, "virtual primary") || s.State != "ended" && (s.Reason != "" || s.Ended != "") || s.Started != "" && !diagTime(s.Started) || s.Ended != "" && !diagTime(s.Ended) {
			return false
		}
	}
	for i, v := range d.Timeline {
		if !diagTime(v.At) || v.Outcome != "" && !oneOf(v.Outcome, "executed not_executed partial uncertain") || v.Error != "" && !diagError(v.Error) || v.Condition != "" && !oneOf(v.Condition, "met unmet unknown") || v.WaitTrigger != "" && !oneOf(v.WaitTrigger, "exists absent unique stable elapsed timeout") || v.ObservationStatus != "" && !oneOf(v.ObservationStatus, "complete partial failed") {
			return false
		}
		if d.Window != nil {
			if !diagRef(v.OperationID, 'P') || !diagTool(v.Tool) || !diagAction(v.Tool, v.Action) || v.Retained == nil || v.Code != "" || i > 0 && v.Seq != 0 && v.Seq <= d.Timeline[i-1].Seq {
				return false
			}
			for _, c := range v.WarningCodes {
				if !diagWarning(c) {
					return false
				}
			}
		} else if !oneOf(v.Phase, "session operation observation") || v.Code == "" || v.Seq != 0 || v.Tool != "" || v.Retained != nil || v.OperationID != "" && v.OperationID != d.Operation {
			return false
		}
	}
	last := -1
	for _, m := range d.Stages {
		i := slices.Index(strings.Fields("queue revalidate dispatch settle capture projection image wait watch"), m.Name)
		if i <= last || m.Calls == 0 || m.Tool != "" {
			return false
		}
		last = i
		if d.Window != nil {
			if !m.validDistribution(d.ArithmeticLimited) || m.Calls < m.Count {
				return false
			}
		} else if m.Elapsed == nil || m.Count != 0 || m.Max != nil || m.Avg != nil || m.MetricLimited || m.P50 != nil || m.P95 != nil || m.OverflowCount != 0 || m.P50LowerMS != nil || m.P50UpperMS != nil || m.P95LowerMS != nil || m.P95UpperMS != nil {
			return false
		}
	}
	if diagnosisWindow(d.Coverage) {
		return d.Window != nil && d.Record == nil && d.Operation == "" && d.Outcome == "" && d.validWindow()
	}
	return d.Coverage == "original_record" && d.Record != nil && d.Window == nil && !d.EventsLimited && !d.ArithmeticLimited && d.ErrorCounts == nil && d.validRecord()
}
func (m DiagnosisMetric) validDistribution(limited bool) bool {
	if m.Elapsed != nil || m.Max == nil || m.OverflowCount > 0 && !m.MetricLimited || m.MetricLimited && m.OverflowCount == 0 && !limited {
		return false
	}
	for _, p := range [][3]*uint64{{m.P50, m.P50LowerMS, m.P50UpperMS}, {m.P95, m.P95LowerMS, m.P95UpperMS}} {
		if p[0] != nil {
			if *p[0] > *m.Max || p[1] != nil || p[2] != nil {
				return false
			}
		} else if p[1] != nil || p[2] != nil {
			if p[1] == nil || p[2] == nil || *p[1] >= *p[2] || *p[2] > *m.Max || m.OverflowCount == 0 {
				return false
			}
		} else if !limited || !m.MetricLimited {
			return false
		}
	}
	return m.Name == "" && m.Tool == "" && m.Count == 0 && m.Avg == nil && m.Calls == 0 || m.Count > 0 && (m.Avg != nil || limited && m.MetricLimited) && m.Count >= m.OverflowCount
}
func (d *DiagnosisView) validWindow() bool {
	w := d.Window
	o := w.Operations
	if w.Tools == nil || len(w.Events) > 16 || len(w.Slowest) > 5 || len(w.Performance) > 15 || o.Retained > o.Total || o.Errors > o.Finished || o.Partial > o.Finished || o.Uncertain > o.Finished {
		return false
	}
	if d.Coverage == "own_records" {
		if d.Session != nil || w.Stats.Coverage != "retained_records" {
			return false
		}
	} else if d.Session == nil || d.Session.ElapsedMS == nil || (d.Session.State == "ended") != (d.Coverage == "last_session") || !oneOf(w.Stats.Coverage, "full_session partial_session") || d.ArithmeticLimited && w.Stats.Coverage == "full_session" {
		return false
	}
	left := o.Total
	for k, n := range w.Tools {
		if !diagTool(k) || n == 0 || !d.ArithmeticLimited && n > left {
			return false
		}
		left -= min(n, left)
	}
	if !d.ArithmeticLimited && (left != 0 || o.Finished > o.Total || o.Total-o.Finished != o.Running || w.Observation.Complete > w.Observation.Published || w.Observation.Published-w.Observation.Complete != w.Observation.Partial) {
		return false
	}
	for k, n := range d.ErrorCounts {
		if n == 0 || k != "uncertain" && !diagError(k) {
			return false
		}
	}
	for k, n := range w.WarningCounts {
		if n == 0 || !diagWarning(k) {
			return false
		}
	}
	for k, n := range w.Actions {
		if n == 0 || k != "unknown" && !diagAction("act", k) || k == "" {
			return false
		}
	}
	for k, n := range w.AppActions {
		if n == 0 || k != "unknown" && !diagAction("app", k) || k == "" {
			return false
		}
	}
	for k, n := range w.QualityStop {
		if n == 0 || !oneOf(k, "stable max_samples budget unreadable not_sampled condition timeout") {
			return false
		}
	}
	if m := w.PerformanceMS; m != nil && (m.Tool != "" || m.Name != "" || !m.validDistribution(d.ArithmeticLimited)) {
		return false
	}
	for i, m := range w.Performance {
		if m.Name != "" || m.Calls != 0 || i == 0 && m.Tool != "all" || i > 0 && !diagTool(m.Tool) || i > 1 && m.Tool <= w.Performance[i-1].Tool || !m.validDistribution(d.ArithmeticLimited) {
			return false
		}
	}
	for _, v := range w.Slowest {
		if !diagRef(v.OperationID, 'P') || !diagTool(v.Tool) || !diagAction(v.Tool, v.Action) {
			return false
		}
	}
	for _, v := range w.Events {
		if !diagRef(v.OperationID, 'P') || !diagTool(v.Tool) || !diagAction(v.Tool, v.Action) || v.At != "" && !diagTime(v.At) {
			return false
		}
		switch v.Kind {
		case "warning":
			if !diagWarning(v.Code) {
				return false
			}
		case "outcome":
			if !oneOf(v.Code, "uncertain partial") {
				return false
			}
		case "observation":
			if !oneOf(v.Code, "failed partial") {
				return false
			}
		case "error":
			if !diagError(v.Code) {
				return false
			}
		case "act_watch":
			if v.Code != "failed" {
				return false
			}
		case "wait":
			if v.Code != "timeout" || v.Condition != "" && !oneOf(v.Condition, "met unmet unknown") {
				return false
			}
		default:
			return false
		}
	}
	return true
}
