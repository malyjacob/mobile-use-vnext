package engine

import (
	"context"
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type warningSubmitDevice struct {
	*textEvDevice
	submitReceipt device.DispatchReceipt
}

func (d *warningSubmitDevice) Tap(ctx context.Context, display, x, y int) (device.DispatchReceipt, error) {
	receipt, err := d.textEvDevice.Tap(ctx, display, x, y)
	if submitTextButtonBounds().Contains(x, y) {
		return d.submitReceipt, nil
	}
	return receipt, err
}

func warningSubmitPage(text string, focused bool) captureStep {
	return func(f *fakeDevice, d device.Display) (device.Capture, error) {
		c, err := submitTextPageStep(submitTextInputBounds(), text, focused, true)(f, d)
		for _, target := range []int{1, 2} {
			r := c.Nodes[target].Bounds
			mid := (r.Left + r.Right) / 2
			for _, rect := range []device.Rect{
				{Left: r.Left - 40, Top: r.Top - 20, Right: mid + 10, Bottom: r.Bottom + 20},
				{Left: mid - 10, Top: r.Top - 20, Right: r.Right + 40, Bottom: r.Bottom + 20},
			} {
				actRebindTestAppend(&c, 0, revalButton(0, 0, 0, d.ID, rect, "cover", "", ""))
			}
		}
		for i := range c.Nodes {
			c.Nodes[i].HasWindowID = true
			c.Nodes[i].WindowID = 7
			c.Nodes[i].HasDrawingOrder = true
			c.Nodes[i].DrawingOrder = i
		}
		return c, err
	}
}

func TestActWarningsSubmitActualDispatchOnly(t *testing.T) {
	for _, receipt := range []device.DispatchReceipt{device.DispatchTerminated, device.DispatchNotDispatched} {
		t.Run(string(rune('0'+receipt)), func(t *testing.T) {
			initial, focused, after := warningSubmitPage("", false), warningSubmitPage("", true), warningSubmitPage("hello", true)
			h, dev, id, ref, root := newSubmitTextHarness(t, initial)
			h.engine.dev = &warningSubmitDevice{textEvDevice: dev, submitReceipt: receipt}
			h.device.scriptCaptures(initial, focused, after, after, after)
			dev.setSteps = []textSetStep{{result: exactText("hello")}}
			dev.getSteps = []textGetStep{{result: exactText("hello")}}
			auto := true
			req := submitTextActRequest(id, ref, "hello", &auto, proposalFindLabel(t, root, "Search").Ref)
			h.engine.mu.Lock()
			observed := *h.engine.current
			h.engine.mu.Unlock()
			_, _, focus, submit, err := staticActContentCheckWithTap(&observed, &req.Operation)
			if err != nil || focus == nil || submit == nil || len(focus.warnings) != 1 || len(submit.tap.warnings) != 1 {
				t.Fatalf("expected two L3 stages: %v", err)
			}
			want := cloneWarnings(focus.warnings)
			outcome := OutcomePartial
			if receipt != device.DispatchNotDispatched {
				want = mergeWarnings(want, submit.tap.warnings)
				outcome = OutcomeExecuted
			}
			dev.setHook = func() {
				running, err := h.engine.Status("agent", "PwarningSubmit")
				if err != nil || running.OperationState != OperationRunning || len(running.Warnings) != 0 {
					t.Fatal("running leaked warning")
				}
			}
			result := h.actWith(t, "PwarningSubmit", req)
			if result.Outcome != outcome || !reflect.DeepEqual(result.Warnings, want) {
				t.Fatalf("outcome=%s warnings=%+v want=%+v error=%+v", result.Outcome, result.Warnings, want, result.Error)
			}
			status, err := h.engine.Status("agent", "PwarningSubmit")
			replay := h.actWith(t, "PwarningSubmit", req)
			if err != nil || !reflect.DeepEqual(result.Warnings, status.Warnings) || !reflect.DeepEqual(result.Warnings, replay.Warnings) {
				t.Fatal("partial/replay warning mismatch")
			}
		})
	}
}

func TestActWarningsRunningQueryAndTerminalProjection(t *testing.T) {
	for _, outcome := range []string{OutcomeExecuted, OutcomeUncertain, OutcomePartial, OutcomeNotExecuted} {
		t.Run(outcome, func(t *testing.T) {
			e := &Engine{}
			op := &operationState{ID: "Pwarning", State: OperationRunning, Kind: "act", Warnings: []protocol.WarningView{{Code: "overlapped_point", Refs: []string{"n4"}}, {Code: "action_assumed", Refs: []string{"n5"}}}}
			first := e.newResult(op)
			if len(e.operationViewLocked(op).Warnings) != 0 || len(op.Warnings) != 2 {
				t.Fatal("running projection changed accumulated dispatch facts")
			}
			op.State, op.Outcome = OperationFinished, outcome
			finishWarningsLocked(op)
			e.applyTerminalWarnings(op, &first)
			replay := e.operationViewLocked(op)
			if !reflect.DeepEqual(first.Warnings, replay.Warnings) {
				t.Fatal("first response differs from terminal replay")
			}
			if outcome == OutcomeNotExecuted {
				if len(first.Warnings) != 0 || len(op.Warnings) != 0 {
					t.Fatal("not_executed retained warnings")
				}
			} else {
				if len(first.Warnings) != 2 {
					t.Fatal("terminal lost warning")
				}
				first.Warnings[0].Refs[0] = "n99"
				if op.Warnings[0].Refs[0] != "n4" {
					t.Fatal("response aliases operation")
				}
			}
		})
	}
}

func warningTextPage(focused bool) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		c := layerRefCapture(d, "text", device.Rect{Left: 100, Top: 100, Right: 500, Bottom: 300}, device.Rect{Left: 0, Top: 50, Right: 310, Bottom: 350}, 2)
		c.Nodes[1].Scrollable = false
		c.Nodes[1].Clickable, c.Nodes[1].HasClickable = true, true
		c.Nodes[1].ClassName = "android.widget.Button"
		c.Nodes[2].HasFocused, c.Nodes[2].Focused = true, focused
		c.Nodes[2].ResourceID, c.Nodes[2].ResourceSet = "editor", true
		b := c.Nodes[1]
		b.Index, b.Bounds, b.RawBounds = 3, device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}, device.Rect{Left: 290, Top: 50, Right: 600, Bottom: 350}
		b.DrawingOrder, b.Text = 3, "right cover"
		c.Nodes = append(c.Nodes, b)
		c.Nodes[0].Children = append(c.Nodes[0].Children, 3)
		return c
	})
}

func TestActWarningsTextFocusQueryDoesNotErase(t *testing.T) {
	for _, tc := range []struct {
		name    string
		focused bool
		receipt device.DispatchReceipt
		outcome string
	}{
		{"executed", false, device.DispatchTerminated, OutcomeExecuted},
		{"uncertain", false, device.DispatchUnknown, OutcomeUncertain},
		{"focused_skip", true, device.DispatchTerminated, OutcomeExecuted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTapScopeHarness(t)
			rec := &revalDevice{fakeDevice: h.device}
			dev := &textEvDevice{revalDevice: rec}
			h.engine.dev = dev
			initial, focused := warningTextPage(tc.focused), warningTextPage(true)
			h.device.scriptCaptures(initial)
			started := h.startSession()
			input := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
			if input == nil {
				t.Fatal("input missing")
			}
			h.engine.mu.Lock()
			observed := *h.engine.current
			h.engine.mu.Unlock()
			_, _, planned, planErr := staticTextRefCheck(&observed, &protocol.Operation{Type: "text", Target: &protocol.Target{UseRef: true, Ref: input.Ref}})
			if planErr != nil || planned == nil || planned.relaxLevel != relaxLevelL3 || len(planned.warnings) != 1 {
				t.Fatalf("fixture did not reach L3: plan=%+v err=%v", planned, planErr)
			}
			h.device.scriptCaptures(initial, focused, focused)
			value := exactText("hello")
			value.Receipt = tc.receipt
			dev.setSteps = []textSetStep{{result: value}}
			dev.setHook = func() {
				running, err := h.engine.Status("agent", "PwarningText")
				if err != nil || running.OperationState != OperationRunning || len(running.Warnings) != 0 {
					t.Fatalf("running warning projection: %+v %v", running, err)
				}
				h.engine.mu.Lock()
				count := len(h.engine.operations["PwarningText"].Warnings)
				h.engine.mu.Unlock()
				if !tc.focused && count != 1 {
					t.Fatal("focus dispatch warning lost before write")
				}
				if tc.focused && count != 0 {
					t.Fatal("skipped focus created warning")
				}
			}
			req := textFlowRequest(started.Observation.ID, input.Ref, "hello", nil)
			result := h.actWith(t, "PwarningText", req)
			if result.Outcome != tc.outcome {
				t.Fatalf("outcome %s: %+v", result.Outcome, result.Error)
			}
			want := 1
			if tc.outcome == OutcomeUncertain {
				want++
			}
			if tc.focused {
				want = 0
			}
			if len(result.Warnings) != want {
				t.Fatalf("warnings %+v", result.Warnings)
			}
			replay := h.actWith(t, "PwarningText", req)
			status, err := h.engine.Status("agent", "PwarningText")
			if err != nil || !reflect.DeepEqual(result.Warnings, replay.Warnings) || !reflect.DeepEqual(result.Warnings, status.Warnings) {
				t.Fatal("first/replay/status warnings differ")
			}
		})
	}
}

func TestActWarningsCompositeMergeAndFreeze(t *testing.T) {
	op := &operationState{State: OperationFinished, Outcome: OutcomePartial,
		Warnings:        []protocol.WarningView{{Code: "overlapped_point", Refs: []string{"n4", "n5"}}},
		PendingWarnings: []protocol.WarningView{{Code: "overlapped_point", Refs: []string{"n5", "n6", "n7"}}}}
	finishWarningsLocked(op)
	if !reflect.DeepEqual(op.Warnings, []protocol.WarningView{{Code: "overlapped_point", Refs: []string{"n4", "n5", "n6"}}}) || op.PendingWarnings != nil {
		t.Fatal("freeze/merge did not preserve bounded original refs")
	}
}
