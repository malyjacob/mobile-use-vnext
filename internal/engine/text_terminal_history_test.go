package engine

import (
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestTextTerminalHistory(t *testing.T) {
	for _, want := range []string{OutcomePartial, OutcomeUncertain} {
		t.Run(want, func(t *testing.T) {
			const p = "P7000_106"
			h, dev, o, ref := newTwoTierHarness(t, twoTierPage(true, true, false, "old"))
			fastTextDeliverySettle(h)
			actual := "prefix:new"
			h.device.scriptCaptures(twoTierPage(true, true, false, actual))
			dev.setSteps = []textSetStep{{result: device.TextResult{CandidateCount: 1, Value: &actual, Issued: true, Accepted: want == OutcomePartial, Focused: true, Receipt: device.DispatchTerminated}}}
			if want == OutcomePartial {
				dev.setSteps = []textSetStep{decoratedSet("prefix:", actual)}
			}
			dev.getSteps = []textGetStep{textVerifyRead(actual), textVerifyRead(actual), textVerifyRead(actual)}
			auto := true
			req := textFlowRequest(o, ref, "new", &auto)
			first := h.actWith(t, p, req)
			if first.Outcome != want || first.Error == nil {
				t.Fatalf("initial %s %+v", first.Outcome, first.Error)
			}
			if want == OutcomePartial && (first.Error.Code != protocol.CodeTextSubmitNotExecuted || len(first.Warnings) != 1 || first.Warnings[0].Reason != prefixReason) {
				t.Fatalf("partial %+v %+v", first.Error, first.Warnings)
			}
			if want == OutcomeUncertain {
				if first.Error.Code != protocol.CodeTextResultUnknown || first.Observation == nil {
					t.Fatalf("uncertain %+v obs=%+v rec=%+v", first.Error, first.Observation, first.Recovery)
				}
				requireRecoveryAction(t, first, protocol.RecoveryActionCheck, msgActTextResultUncertain)
			}
			check := func(stage string) {
				t.Helper()
				status, err := h.engine.Status("agent", p)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range []*protocol.Result{status, h.actWith(t, p, req)} {
					if r.OperationID != p || r.Outcome != want || !reflect.DeepEqual(r.Error, first.Error) || !reflect.DeepEqual(r.Warnings, first.Warnings) || !reflect.DeepEqual(r.TextInput, first.TextInput) || r.Observation != nil {
						t.Fatalf("%s replay=%+v error=%+v original=%+v", stage, r, r.Error, first.Error)
					}
				}
				result, err := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{HasRef: true, Reference: p})
				if err != nil {
					t.Fatal(err)
				}
				d := result.Diagnosis
				if d.Coverage != "original_record" || d.Operation != p || d.Outcome != want || len(d.Issues) == 0 || d.Issues[0].Code != first.Error.Code {
					t.Fatalf("%s diagnosis=%+v", stage, d)
				}
			}
			check("immediate")
			h.device.scriptCaptures(twoTierPage(true, true, false, actual))
			observed, err := h.engine.Observe(t.Context(), "agent", "P7000_107", &protocol.ObserveRequest{Reference: p})
			if err != nil || observed.Error != nil {
				t.Fatalf("observe %v %+v", err, observed)
			}
			check("after observe")
			ended, err := h.engine.End("agent", "P7000_108", p)
			if err != nil || ended.Error != nil {
				t.Fatalf("end %v %+v", err, ended)
			}
			check("after end")
			_, sets, _, keys := dev.counts()
			if sets != 1 || keys != 0 {
				t.Fatalf("writes=%d submissions=%d", sets, keys)
			}
		})
	}
}
