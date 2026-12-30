package engine

import p "github.com/malyjacob/mobile-use-vnext/internal/protocol"

func dropLast[T any](v *[]T) {
	if len(*v) <= 1 {
		*v = nil
	} else {
		*v = (*v)[:len(*v)-1]
	}
}
func trimDiagnosisBudget(d *p.DiagnosisView, limit int) {
	if d == nil || limit <= 0 {
		return
	}
	w := d.Window
	r := d.Record
	for {
		b, err := p.JSON(d)
		if err != nil || len(b) <= limit {
			return
		}
		d.Truncated = true
		switch {
		case r != nil && r.Wait != nil && (r.Wait.Matches != nil || r.Wait.Unknown != nil):
			v := r.Wait
			v.Matches = nil
			v.Unknown = nil
			v.TargetTotal = nil
			v.UnknownTotal = nil
			v.Truncated = false
		case len(d.Schedule) > 0:
			dropLast(&d.Schedule)
		case len(d.Timeline) > 0:
			if len(d.Timeline) == 1 {
				d.Timeline = nil
			} else {
				d.Timeline = d.Timeline[1:]
			}
		case w != nil && len(w.Slowest) > 0:
			dropLast(&w.Slowest)
		case w != nil && len(w.Events) > 0:
			worst := 0
			for i, v := range w.Events {
				if eventPriority(v) > eventPriority(w.Events[worst]) {
					worst = i
				}
			}
			w.Events = append(w.Events[:worst], w.Events[worst+1:]...)
			if len(w.Events) == 0 {
				w.Events = nil
			}
		case len(d.Stages) > 0:
			dropLast(&d.Stages)
		case w != nil && len(w.Performance) > 1:
			dropLast(&w.Performance)
		case w != nil && dropDiagnosisGroup(w):
			continue
		case len(d.HistoricalIssues) > 0:
			dropLast(&d.HistoricalIssues)
		case len(d.Issues) > 1:
			d.Issues = d.Issues[:len(d.Issues)-1]
		case w != nil && len(w.WarningCounts) > 0:
			w.WarningCounts = nil
		case len(d.ErrorCounts) > 0:
			d.ErrorCounts = nil
		default:
			return
		}
	}
}
func dropDiagnosisGroup(w *p.DiagnosisWindow) bool {
	switch {
	case w.Identity != nil:
		w.Identity = nil
	case w.Nodes != nil:
		w.Nodes = nil
	case w.Cache != nil:
		w.Cache = nil
	case w.Watch != nil:
		w.Watch = nil
	case w.AutoRecovery != nil:
		w.AutoRecovery = nil
	case w.Text != nil:
		w.Text = nil
	case w.Scroll != nil:
		w.Scroll = nil
	case w.Visual != nil:
		w.Visual = nil
	case w.Tree != nil:
		w.Tree = nil
	case w.QualityStop != nil:
		w.QualityStop = nil
	case w.WaitMS != nil:
		w.WaitMS = nil
	case w.WaitBreakdown != nil:
		w.WaitBreakdown = nil
	case w.AppActions != nil:
		w.AppActions = nil
	case w.Actions != nil:
		w.Actions = nil
	default:
		return false
	}
	return true
}
