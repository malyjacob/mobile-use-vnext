package engine

import (
	"fmt"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
)

func TestDiagnoseSampleOrder(t *testing.T) {
	var s diagSamples
	for i := 1; i <= 40; i++ {
		id := fmt.Sprintf("P%d", i)
		s.push(diagSample{seq: uint64(i), line: p.DiagnosisEvent{OperationID: id}, slow: &p.DiagnosisSlow{OperationID: id, OperationMS: uint64(i)}})
		s.event(diagEventSample{seq: uint64(i), value: p.DiagnosisRepresentative{OperationID: id, Kind: "error", Code: id}})
	}
	s.event(diagEventSample{seq: 41, value: p.DiagnosisRepresentative{OperationID: "P41", Kind: "error", Code: "P40"}})
	if !s.limited || len(s.events) != 32 || len(s.recent) != 8 || s.recent[0].seq != 33 || len(s.slow) != 5 {
		t.Fatal("capacity")
	}
	top := s.selected(8)
	if len(top) != 8 || top[7].value.Count != 2 || top[7].seq != 41 {
		t.Fatal(top)
	}
}
