package engine

import (
	"cmp"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"slices"
	"time"
)

type diagSample struct {
	seq, registration uint64
	at                time.Time
	line              p.DiagnosisEvent
	slow              *p.DiagnosisSlow
}
type diagEventSample struct {
	seq, registration uint64
	at                time.Time
	value             p.DiagnosisRepresentative
}
type diagSamples struct {
	recent, slow        []diagSample
	events              []diagEventSample
	limited, arithmetic bool
}

func (s *diagSamples) push(x diagSample) {
	if len(s.recent) == 8 {
		copy(s.recent, s.recent[1:])
		s.recent = s.recent[:7]
	}
	s.recent = append(s.recent, x)
	if x.slow == nil {
		return
	}
	i := 0
	for i < len(s.slow) && s.slow[i].slow.OperationMS > x.slow.OperationMS {
		i++
	}
	if i < 5 {
		s.slow = slices.Insert(s.slow, i, x)
		s.slow = s.slow[:min(5, len(s.slow))]
	}
}
func eventPriority(v p.DiagnosisRepresentative) int {
	switch {
	case v.Kind == "outcome":
		return 1
	case v.Kind == "observation" && v.Code == "failed", v.Code == "text_enter_newline", v.Code == "text_readback_mismatch", v.Code == p.WarningActionCompletionUnknown:
		return 2
	case v.Kind == "error" || v.Kind == "act_watch":
		return 3
	case v.Kind == "wait" || v.Kind == "observation":
		return 4
	default:
		return 5
	}
}
func eventKey(v p.DiagnosisRepresentative) [6]string {
	return [6]string{v.Kind, v.Tool, v.Action, v.Code, v.Reason, v.Condition}
}
func eventOrder(x, y diagEventSample) int {
	if c := cmp.Compare(eventPriority(x.value), eventPriority(y.value)); c != 0 {
		return c
	}
	if c := cmp.Compare(y.seq, x.seq); c != 0 {
		return c
	}
	a, b := eventKey(x.value), eventKey(y.value)
	return slices.Compare(a[:], b[:])
}
func (s *diagSamples) event(x diagEventSample) {
	worst := 0
	for i, y := range s.events {
		if eventKey(x.value) == eventKey(y.value) {
			if x.seq != y.seq {
				x.value.Count = y.value.Count
				saturated(&x.value.Count, 1, &s.arithmetic)
				s.events[i] = x
			}
			return
		}
		if eventOrder(y, s.events[worst]) > 0 {
			worst = i
		}
	}
	x.value.Count = 1
	if len(s.events) < 32 {
		s.events = append(s.events, x)
		return
	}
	s.limited = true
	if eventOrder(x, s.events[worst]) < 0 {
		s.events[worst] = x
	}
}
func (s diagSamples) selected(n int) []diagEventSample {
	v := slices.Clone(s.events)
	slices.SortFunc(v, eventOrder)
	v = v[:min(n, len(v))]
	slices.SortStableFunc(v, func(a, b diagEventSample) int { return cmp.Compare(a.seq, b.seq) })
	return v
}
