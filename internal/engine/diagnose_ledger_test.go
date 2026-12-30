package engine

import (
	"fmt"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
)

func TestDiagnoseCumulativeEviction(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	e := h.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg.MaxOperations = 4
	for i := range 260 {
		op, _, err := e.registerOperationLocked(fmt.Sprintf("Ptest%d", i), "agent", "wait_for", true)
		if err != nil || op == nil {
			t.Fatal(i)
		}
		var failure *protocol.APIError
		if i == 0 {
			failure = protocol.NewError(409, protocol.CodeDeviceBusy, "private")
		}
		if i == 1 {
			op.Wait = &protocol.WaitResult{Trigger: "timeout", Condition: "unmet", ElapsedMS: 8026}
		}
		e.finishOperationLocked(op, "", "finished", failure)
		e.finishOperationLocked(op, "", "finished", nil)
	}
	a := e.session.diagnostics
	if a == nil || a.ops.Finished != 261 || a.failures[protocol.CodeDeviceBusy] != 1 || a.wait.TimeoutUnmet != 1 || a.evicted != 257 || e.operations["Ptest0"] != nil {
		t.Fatal("lost or duplicated terminal")
	}
}
