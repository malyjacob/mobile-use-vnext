package protocol

func diagnosisRefs(refs ...string) bool {
	for _, r := range refs {
		if len(r) > MaxReferenceLen || !ValidPublicRef(r) {
			return false
		}
	}
	return true
}
func (d *DiagnosisView) validRecord() bool {
	r := d.Record
	o := r.Observation
	l := r.Lifecycle
	if d.Operation == "" {
		if d.Outcome != "" || r.OperationInfo != nil || r.References != nil || r.Input != nil || r.TextInput != nil || r.Scroll != nil || r.AutoRecovery != nil || r.WaitPlan != nil || r.Wait != nil || r.Watch != nil || r.ActWatch != nil || r.Warnings != nil || r.Error != nil || d.Stages != nil {
			return false
		}
		if o == nil || !diagRef(o.Origin, 'P') || o.Revision == nil || o.Status == "failed" || r.Source == nil || !diagRef(r.Source.OperationID, 'P') || !diagTool(r.Source.Tool) || !diagAction(r.Source.Tool, r.Source.Action) || r.Capture == nil || l == nil || !oneOf(l.State, "ready claimed retired expired") || l.CreatedAt != "" || l.FinishedAt != "" || (l.ClaimedBy != "") != (l.ClaimedByRetained != nil) || l.ClaimedBy != "" && !diagRef(l.ClaimedBy, 'P') {
			return false
		}
	} else {
		p := r.OperationInfo
		if !diagRef(d.Operation, 'P') || p == nil || !diagTool(p.Tool) || !diagAction(p.Tool, p.Action) || !oneOf(p.State, "running finished") || p.Origin != "" && !diagRef(p.Origin, 'P') || r.Source != nil || r.Screen != nil || r.Capture != nil || o != nil && (o.Origin != "" || o.Revision != nil) {
			return false
		}
		if d.Outcome != "" && !oneOf(d.Outcome, "executed not_executed partial uncertain") || p.State == "running" && (d.Outcome != "" || r.Error != nil || r.Warnings != nil || l != nil && l.FinishedAt != "") {
			return false
		}
		if l != nil && (!diagTime(l.CreatedAt) || l.FinishedAt != "" && !diagTime(l.FinishedAt) || l.State != "" || l.ClaimedBy != "" || l.ClaimedByRetained != nil || l.ActionableUntil != "" || l.RetiredAt != "") {
			return false
		}
		if v := r.References; v != nil {
			if v.Input == "" && v.Output == "" || v.Input != "" && checkReference(v.Input) != nil || diagRef(v.Input, 'P') != (v.InputRetained != nil) || v.Output != "" && (!diagRef(v.Output, 'O') || o == nil || v.Output != o.ID) {
				return false
			}
		}
		if r.Warnings != nil && !ValidWarnings(r.Warnings) {
			return false
		}
		for _, v := range r.Warnings {
			if !diagnosisRefs(v.Refs...) {
				return false
			}
		}
		if a := r.AutoRecovery; a != nil && (!ValidAutoRecovery(a) || a.OriginalRef != "" && !diagnosisRefs(a.OriginalRef, a.RecoveredRef)) {
			return false
		}
		if v := r.WaitPlan; v != nil && (v.Until != "" && !oneOf(v.Until, "exists absent unique") || v.TimeoutMS == 0) {
			return false
		}
		if w := r.Wait; w != nil {
			if w.ElapsedMS < 0 || !oneOf(w.Trigger, "exists absent unique stable elapsed timeout") || w.Until != "" && !oneOf(w.Until, "exists absent unique") || w.Condition != "" && !oneOf(w.Condition, "met unmet unknown") || w.Total != nil && *w.Total < 0 || !diagnosisRefs(w.Matches...) || !diagnosisRefs(w.Unknown...) {
				return false
			}
			if w.Matches != nil || w.Unknown != nil || w.TargetTotal != nil || w.UnknownTotal != nil || w.Truncated {
				full := WaitResult{Trigger: w.Trigger, ObservationID: w.ObservationID, Condition: w.Condition, Matches: w.Matches, Unknown: w.Unknown, Total: w.Total, UnknownTotal: w.UnknownTotal, TargetTotal: w.TargetTotal, ElapsedMS: w.ElapsedMS, Truncated: w.Truncated}
				if full.Validate() != nil {
					return false
				}
			} else if w.ObservationID != "" && !diagRef(w.ObservationID, 'O') {
				return false
			}
		}
		if v := r.TextInput; v != nil && (!ValidTextInput(&TextInputView{Write: v.Write, Submit: v.Submit}) || v.Method != "" && !oneOf(v.Method, "enter_key tap")) {
			return false
		}
		if v := r.Error; v != nil && !v.valid() {
			return false
		}
		if v := r.ActWatch; v != nil && (!oneOf(v.Status, "complete failed not_started") || (v.Status == "complete") != (v.Summary != nil) || (v.Status == "failed") != (v.Error != "") || v.Error != "" && !diagError(v.Error)) {
			return false
		}
	}
	if o != nil {
		if o.Status == "failed" {
			if o.ID != "" || !diagError(o.Error) || o.Retained != nil || r.Tree != nil || r.Quality != nil {
				return false
			}
		} else if !oneOf(o.Status, "complete partial") || !diagRef(o.ID, 'O') || o.Error != "" || o.ImageError != "" && !diagError(o.ImageError) {
			return false
		}
	} else if r.Tree != nil || r.Quality != nil || r.Visual != nil {
		return false
	}
	if t := r.Tree; t != nil {
		if t.Format != "" && !oneOf(t.Format, "full delta") || (t.Format == "delta") != (t.Base != "") || t.Base != "" && !diagRef(t.Base, 'O') || t.Previous != "" && !diagRef(t.Previous, 'O') || t.TreeChange != "" && !oneOf(t.TreeChange, "matched_base unchanged detail_only") {
			return false
		}
	}
	if r.Comparison != nil && (r.Tree == nil || r.Tree.Previous == "" || r.Tree.Nodes == nil || int64(*r.Tree.Nodes)-int64(r.Comparison.PreviousNodes) != r.Comparison.NodeDelta) || r.Identity != nil && r.Comparison == nil {
		return false
	}
	return r.Visual == nil || oneOf(r.Visual.Change, "major minor unchanged unknown") && (r.Tree == nil || r.Tree.TreeChange != "matched_base")
}
