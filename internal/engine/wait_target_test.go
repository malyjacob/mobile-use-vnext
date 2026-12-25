package engine

import (
	"fmt"
	"slices"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// The same fixtures exercise both entrances, including projected refs after
// a historical base wins. BACK revalidates foreground without reading a tree.
func runPageWait(t *testing.T, h *harness, act bool, p string, req *protocol.WaitForRequest) (*protocol.Result, *protocol.APIError) {
	t.Helper()
	if !act {
		return h.engine.WaitFor(t.Context(), "agent", p, req)
	}
	return h.engine.Act(t.Context(), "agent", p, &protocol.ActRequest{
		Reference: req.Reference, Operation: protocol.Operation{Type: "key", Key: "BACK"},
		WaitFor: &protocol.ActWaitOptions{Target: req.Target, State: req.State, Until: req.Until,
			TimeoutSeconds: &req.TimeoutSeconds, Stable: req.Stable, Full: req.Full},
	})
}

func TestActWaitPublishedRefsFollowHistoricalBaseline(t *testing.T) { checkWaitHistorical(t, true) }
func TestWaitForPublishedRefsFollowHistoricalBaseline(t *testing.T) { checkWaitHistorical(t, false) }
func checkWaitHistorical(t *testing.T, act bool) {
	h := newHarness(t)
	h.engine.cfg.Wait = fastWaitPolicy()
	page := baselineBannerRows()
	h.device.scriptCaptures(baselinePageStep(page))
	first := h.startSession().Observation
	banner := readNodeByLabel(first.Tree.Full.Root, "temporary-banner")
	h.device.scriptCaptures(baselinePageStep(baselineRows("row", 12)))
	next := baselineObserve(t, h, "Premove", first.ID)
	if requireBaselineDelta(t, next, 2, first.ID).IsEmpty() {
		t.Fatal("banner removal was not delivered")
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			page[3].Selected = true
		}
		h.device.scriptCaptures(baselinePageStep(page))
		target := &protocol.QueryTarget{Text: "temporary-banner", Match: "exact"}
		reply, err := runPageWait(t, h, act, fmt.Sprintf("Pback%d", i), &protocol.WaitForRequest{
			Reference: next.ID, Target: target, Until: "unique", TimeoutSeconds: 1,
		})
		if err != nil || reply.Wait == nil || reply.Wait.Trigger != "unique" {
			t.Fatalf("wait: %v %+v", err, reply)
		}
		next = reply.Observation
		delta := requireBaselineDelta(t, next, 3+i, first.ID)
		if act && i == 0 && next.TreeChange != protocol.TreeChangeMatchedBase {
			t.Fatalf("change = %s", next.TreeChange)
		}
		if delta.IsEmpty() != (i == 0) {
			t.Fatalf("unexpected delta in step %d", i)
		}
		if reply.Wait.ObservationID != next.ID || !slices.Equal(reply.Wait.Matches, []string{banner.Ref}) {
			t.Fatalf("wrong final refs %v, want %s on %s", reply.Wait.Matches, banner.Ref, next.ID)
		}
		info, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: next.ID, Target: target})
		if err != nil || !slices.Equal(inspectionMatchRefs(info.Inspection), reply.Wait.Matches) {
			t.Fatalf("inspect: %v %+v", err, info)
		}
	}
}

func TestWaitForCompactCardSources(t *testing.T) {
	h := newTapScopeHarness(t)
	first, card := presentationStart(t, h)
	h.engine.cfg.Wait = fastWaitPolicy()
	target := &protocol.QueryTarget{Text: "City Walk", Match: "exact", Role: "button", Action: "tap"}
	h.device.scriptCaptures(presentationStep(presentationPage()))
	result, e := h.engine.WaitFor(t.Context(), "agent", "PcardWait", &protocol.WaitForRequest{Reference: first.ID, Target: target, Until: "unique", Full: true, TimeoutSeconds: 1})
	if e != nil || result.Wait == nil || result.Wait.Trigger != "unique" || !slices.Equal(result.Wait.Matches, []string{card.Ref}) {
		t.Fatalf("card wait: %v %+v", e, result)
	}
	obs := result.Observation.ID
	query, e := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: obs, Target: target})
	if e != nil {
		t.Fatal(e)
	}
	b := query.Inspection.Blocks[0]
	if b.Root.Ref != card.Ref || b.Root.Role != "view" || b.Marks[0].Ref != card.Ref || !slices.Equal(b.Marks[0].Hit, []string{b.Root.Children[3].Ref}) {
		t.Fatalf("source: %+v", b.Marks)
	}
}

func TestActWaitStateSummariesAndReplay(t *testing.T) { checkWaitStates(t, true) }
func TestWaitForStateSummariesAndReplay(t *testing.T) { checkWaitStates(t, false) }
func checkWaitStates(t *testing.T, act bool) {
	for _, tc := range []struct {
		name, until, trigger, condition string
		count, known                    int
		stable                          bool
	}{
		{"one of two", "unique", "timeout", "unmet", 2, 1, false},
		{"absence unknown", "absent", "timeout", "unknown", 2, 0, false},
		{"empty match", "absent", "absent", "met", 0, 0, false},
		{"bounded lists", "exists", "exists", "met", 42, 21, false},
		{"exact lists", "exists", "exists", "met", 40, 20, false},
		{"gate still closed", "exists", "timeout", "met", 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ref := waitForTestHarness(t)
			h.engine.cfg.Wait.MaxSamples = 1
			h.device.scriptCaptures(func(f *fakeDevice, d device.Display) (device.Capture, error) {
				specs := baselineRows("row", 1)
				for i := 0; i < tc.count; i++ {
					specs = append(specs, rawNodeSpec{Parent: 0, Class: "android.widget.Switch", Text: "Updates", Checkable: true, Clickable: true, Bounds: device.Rect{Left: 20, Top: 240 + i*45, Right: 650, Bottom: 280 + i*45}})
				}
				frame := buildCapture(d, specs)
				for i := range tc.known {
					frame.Nodes[i+2].HasChecked = true
				}
				return frame, nil
			})
			req := &protocol.WaitForRequest{Reference: ref, Target: &protocol.QueryTarget{Text: "Updates", Role: "switch"}, State: &protocol.QueryState{Checked: new(false)}, TimeoutSeconds: 2, Until: tc.until, Full: true, Stable: tc.stable}
			reply, e := runPageWait(t, h, act, "Pstate", req)
			if e != nil || reply.Wait == nil {
				t.Fatalf("wait: %v %+v", e, reply)
			}
			w := reply.Wait
			if w.Trigger != tc.trigger || w.Condition != tc.condition || w.Total == nil || *w.Total != tc.known || w.TargetTotal == nil || *w.TargetTotal != tc.count || w.Matches == nil || len(w.Matches) != min(tc.known, 20) || len(w.Unknown) != min(tc.count-tc.known, 20) || w.Truncated != (tc.known > 20 || tc.count-tc.known > 20) {
				t.Fatalf("state summary: %+v", w)
			}
			info, e := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: reply.Observation.ID, Target: req.Target, State: req.State})
			if e != nil || info.Inspection.Total != *w.Total || !slices.Equal(info.Inspection.Unknown, w.Unknown) || !slices.Equal(inspectionMatchRefs(info.Inspection), w.Matches[:min(5, len(w.Matches))]) {
				t.Fatalf("inspect disagreement: %v %+v", e, info)
			}
			if _, err := protocol.JSON(info); err != nil {
				t.Fatal(err)
			}
			before := h.device.captureCount()
			original, err := protocol.JSON(w)
			if err != nil {
				t.Fatal(err)
			}
			mutate := func(w *protocol.WaitResult) {
				if len(w.Matches) > 0 {
					w.Matches[0] = "n999"
				}
				if len(w.Unknown) > 0 {
					w.Unknown[0] = "n999"
				}
				*w.Total = 999
				*w.TargetTotal = 999
				if w.UnknownTotal != nil {
					*w.UnknownTotal = 999
				}
			}
			mutate(w)
			for i := range 2 {
				status, err := h.engine.Status("agent", "Pstate")
				if i == 1 {
					status, err = runPageWait(t, h, act, "Pstate", req)
				}
				if err != nil || status.Observation != nil || status.Wait == nil || h.device.captureCount() != before {
					t.Fatalf("replay: %v %+v", err, status)
				}
				got, encErr := protocol.JSON(status.Wait)
				if encErr != nil || !slices.Equal(got, original) {
					t.Fatalf("frozen wait changed: %v %+v", encErr, status.Wait)
				}
				mutate(status.Wait)
			}
		})
	}
}
