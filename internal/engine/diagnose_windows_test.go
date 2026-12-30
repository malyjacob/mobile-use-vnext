package engine

import (
	"encoding/json/v2"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
)

func TestDiagnoseTwoAgentsAndWindows(t *testing.T) {
	h := newHarness(t)
	e := h.engine
	first := h.startSession()
	query := func(agent, id string, detail bool) *p.DiagnosisView {
		r, err := e.Diagnose(agent, &p.DiagnoseRequest{Reference: id, HasRef: id != "", Detail: detail})
		if err != nil {
			t.Fatal(err)
		}
		b, enc := p.JSON(r)
		var back p.Result
		if enc != nil || json.Unmarshal(b, &back) != nil {
			t.Fatalf("invalid %q %v %+v", id, enc, r.Diagnosis)
		}
		return back.Diagnosis
	}
	for _, detail := range []bool{false, true} {
		v := query("agent", "", detail)
		if v.Coverage != "session" || v.Window.Operations.Total != 1 || v.Window.Observation.Published != 1 || len(v.Timeline) != map[bool]int{false: 0, true: 1}[detail] {
			t.Fatal(v)
		}
		if query("agent", first.OperationID, detail).Record.Observation.ID != first.Observation.ID || query("agent", first.Observation.ID, detail).Record.Source.OperationID != first.OperationID {
			t.Fatal("lost association")
		}
		for _, ref := range []string{first.OperationID, first.Observation.ID, "Punknown"} {
			if query("other", ref, detail).Coverage != "record_unavailable" {
				t.Fatal("foreign")
			}
		}
	}
	e.Start(t.Context(), "other", "Pother")
	e.mu.Lock()
	lease := e.session.ExpiresAt
	e.mu.Unlock()
	other := query("other", "Pother", true)
	if other.Session != nil || other.Cleanup != nil || other.Record.OperationInfo.Origin != "" || other.TimingMS["session_elapsed"] != 0 {
		t.Fatal("foreign session")
	}
	e.mu.Lock()
	same := lease.Equal(e.session.ExpiresAt)
	e.mu.Unlock()
	if !same {
		t.Fatal("foreign renewal")
	}
	if _, err := e.End("agent", "Pend", first.OperationID); err != nil {
		t.Fatal(err)
	}
	v := query("agent", "", true)
	if v.Coverage != "last_session" || v.Window.Operations.Total != 2 {
		t.Fatal(v)
	}
}
