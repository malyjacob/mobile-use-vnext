package engine

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func sparseBoolPtr(b bool) *bool { return &b }

func sparseEmptyCapture(pkg string, taskID int) captureStep {
	return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		var tid *int
		fg := device.Foreground{State: device.ForegroundNone}
		if pkg != "" {
			t := taskID
			tid = &t
			fg = device.Foreground{State: device.ForegroundPresent, Package: pkg, TaskID: tid}
		}
		return device.Capture{
			Display: display,
			Root:    0,
			Nodes: []device.RawNode{
				{
					Index: 0, Parent: -1, Depth: 0, DisplayID: display.ID, Visible: true,
					RawBounds:  device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Bounds:     device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Package:    pkg,
					ClassName:  "android.widget.FrameLayout",
					HasEnabled: true, Enabled: true,
				},
			},
			Foreground: fg,
			CapturedAt: time.Now(),
		}, nil
	}
}

func sparseMinimalCapture(pkg string, taskID int, text string, interactive bool) captureStep {
	return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		t := taskID
		btn := device.RawNode{
			Index: 1, Parent: 0, Depth: 1, DisplayID: display.ID, Visible: true,
			RawBounds:    device.Rect{Left: 40, Top: 100, Right: 400, Bottom: 200},
			Bounds:       device.Rect{Left: 40, Top: 100, Right: 400, Bottom: 200},
			Package:      pkg,
			ClassName:    "android.widget.TextView",
			Text:         text,
			TextSet:      true,
			HasClickable: interactive, Clickable: interactive,
			HasEnabled: true, Enabled: true,
		}
		if interactive {
			btn.ClassName = "android.widget.Button"
		}
		return device.Capture{
			Display: display,
			Root:    0,
			Nodes: []device.RawNode{
				{
					Index: 0, Parent: -1, Children: []int{1}, Depth: 0, DisplayID: display.ID, Visible: true,
					RawBounds:  device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Bounds:     device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Package:    pkg,
					ClassName:  "android.widget.FrameLayout",
					HasEnabled: true, Enabled: true,
				},
				btn,
			},
			Foreground: device.Foreground{State: device.ForegroundPresent, Package: pkg, TaskID: &t},
			CapturedAt: time.Now(),
		}, nil
	}
}

func sparseRichCapture(pkg string, taskID int, marker string) captureStep {
	return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		t := taskID
		text := "Welcome home screen loaded content " + marker
		return device.Capture{
			Display: display,
			Root:    0,
			Nodes: []device.RawNode{
				{
					Index: 0, Parent: -1, Children: []int{1, 2}, Depth: 0, DisplayID: display.ID, Visible: true,
					RawBounds:  device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Bounds:     device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Package:    pkg,
					ClassName:  "android.widget.FrameLayout",
					HasEnabled: true, Enabled: true,
				},
				{
					Index: 1, Parent: 0, Depth: 1, DisplayID: display.ID, Visible: true,
					RawBounds: device.Rect{Left: 40, Top: 100, Right: 900, Bottom: 200},
					Bounds:    device.Rect{Left: 40, Top: 100, Right: 900, Bottom: 200},
					Package:   pkg,
					ClassName: "android.widget.TextView",
					Text:      text, TextSet: true,
					HasEnabled: true, Enabled: true,
				},
				{
					Index: 2, Parent: 0, Depth: 1, DisplayID: display.ID, Visible: true,
					RawBounds: device.Rect{Left: 40, Top: 240, Right: 400, Bottom: 360},
					Bounds:    device.Rect{Left: 40, Top: 240, Right: 400, Bottom: 360},
					Package:   pkg,
					ClassName: "android.widget.Button",
					Text:      "Continue", TextSet: true,
					HasClickable: true, Clickable: true,
					HasEnabled: true, Enabled: true,
				},
			},
			Foreground: device.Foreground{State: device.ForegroundPresent, Package: pkg, TaskID: &t},
			CapturedAt: time.Now(),
		}, nil
	}
}

func sparseRichCaptureWithEdit(pkg string, taskID int, marker string) captureStep {
	return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		t := taskID
		text := "Welcome home screen loaded content " + marker
		return device.Capture{
			Display: display,
			Root:    0,
			Nodes: []device.RawNode{
				{
					Index: 0, Parent: -1, Children: []int{1, 2, 3}, Depth: 0, DisplayID: display.ID, Visible: true,
					RawBounds:  device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Bounds:     device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Package:    pkg,
					ClassName:  "android.widget.FrameLayout",
					HasEnabled: true, Enabled: true,
				},
				{
					Index: 1, Parent: 0, Depth: 1, DisplayID: display.ID, Visible: true,
					RawBounds: device.Rect{Left: 40, Top: 100, Right: 900, Bottom: 200},
					Bounds:    device.Rect{Left: 40, Top: 100, Right: 900, Bottom: 200},
					Package:   pkg,
					ClassName: "android.widget.TextView",
					Text:      text, TextSet: true,
					HasEnabled: true, Enabled: true,
				},
				{
					Index: 2, Parent: 0, Depth: 1, DisplayID: display.ID, Visible: true,
					RawBounds: device.Rect{Left: 40, Top: 240, Right: 900, Bottom: 340},
					Bounds:    device.Rect{Left: 40, Top: 240, Right: 900, Bottom: 340},
					Package:   pkg,
					ClassName: "android.widget.EditText",
					Text:      "", TextSet: true,
					HasClickable: true, Clickable: true, Editable: true,
					HasEnabled: true, Enabled: true,
					HasFocused: true, Focused: true,
					HasPassword: true, Password: false,
				},
				{
					Index: 3, Parent: 0, Depth: 1, DisplayID: display.ID, Visible: true,
					RawBounds: device.Rect{Left: 40, Top: 380, Right: 400, Bottom: 480},
					Bounds:    device.Rect{Left: 40, Top: 380, Right: 400, Bottom: 480},
					Package:   pkg,
					ClassName: "android.widget.Button",
					Text:      "Submit", TextSet: true,
					HasClickable: true, Clickable: true,
					HasEnabled: true, Enabled: true,
				},
			},
			Foreground: device.Foreground{State: device.ForegroundPresent, Package: pkg, TaskID: &t},
			CapturedAt: time.Now(),
		}, nil
	}
}

func sparseRichScrollableCapture(pkg string, taskID int) captureStep {
	return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		t := taskID
		return device.Capture{
			Display: display,
			Root:    0,
			Nodes: []device.RawNode{
				{
					Index: 0, Parent: -1, Children: []int{1}, Depth: 0, DisplayID: display.ID, Visible: true,
					RawBounds:  device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Bounds:     device.Rect{Left: 0, Top: 0, Right: display.Width, Bottom: display.Height},
					Package:    pkg,
					ClassName:  "android.widget.FrameLayout",
					HasEnabled: true, Enabled: true,
				},
				{
					Index: 1, Parent: 0, Children: []int{2, 3}, Depth: 1, DisplayID: display.ID, Visible: true,
					RawBounds:     device.Rect{Left: 0, Top: 100, Right: display.Width, Bottom: 2000},
					Bounds:        device.Rect{Left: 0, Top: 100, Right: display.Width, Bottom: 2000},
					Package:       pkg,
					ClassName:     "android.widget.ScrollView",
					HasScrollable: true, Scrollable: true,
					HasEnabled: true, Enabled: true,
				},
				{
					Index: 2, Parent: 1, Depth: 2, DisplayID: display.ID, Visible: true,
					RawBounds: device.Rect{Left: 40, Top: 200, Right: 900, Bottom: 360},
					Bounds:    device.Rect{Left: 40, Top: 200, Right: 900, Bottom: 360},
					Package:   pkg,
					ClassName: "android.widget.TextView",
					Text:      "Scrollable list header with enough text", TextSet: true,
					HasEnabled: true, Enabled: true,
				},
				{
					Index: 3, Parent: 1, Depth: 2, DisplayID: display.ID, Visible: true,
					RawBounds: device.Rect{Left: 40, Top: 400, Right: 900, Bottom: 560},
					Bounds:    device.Rect{Left: 40, Top: 400, Right: 900, Bottom: 560},
					Package:   pkg,
					ClassName: "android.widget.TextView",
					Text:      "Second scrollable row item description", TextSet: true,
					HasEnabled: true, Enabled: true,
				},
			},
			Foreground: device.Foreground{State: device.ForegroundPresent, Package: pkg, TaskID: &t},
			CapturedAt: time.Now(),
		}, nil
	}
}

func shortSparsePolicy(maxBudget, sparseWait, poll, minDwell time.Duration, minSamples, maxSamples, sparseMaxSamples int) SettlePolicy {
	return SettlePolicy{
		Enabled:            true,
		MinSamples:         minSamples,
		MaxSamples:         maxSamples,
		InitialDelay:       0,
		MinDwell:           minDwell,
		MaxBudget:          maxBudget,
		SparseMaxWait:      sparseWait,
		SparsePollInterval: poll,
		SparseMaxSamples:   sparseMaxSamples,
	}
}

func TestSparseStatsOfCompactTree(t *testing.T) {
	known := protocol.KnownBounds(protocol.Bounds{Left: 0, Top: 0, Right: 100, Bottom: 50})
	hidden := protocol.ReadBounds{Kind: protocol.GeometryHidden}
	unknown := protocol.ReadBounds{Kind: protocol.GeometryUnknown}

	makeTree := func(children ...*protocol.ReadNode) *protocol.ReadTree {
		return &protocol.ReadTree{
			Root: &protocol.ReadNode{
				Role:     protocol.RoleRoot,
				Bounds:   known,
				Label:    []string{strings.Repeat("根", 30)},
				Children: children,
			},
		}
	}

	t.Run("nil_and_empty_root", func(t *testing.T) {
		if st := sparseStatsOf(nil); !st.isSparse || st.textRunes != 0 || st.interactive != 0 {
			t.Fatalf("nil tree = %+v", st)
		}
		if st := sparseStatsOf(&protocol.ReadTree{}); !st.isSparse {
			t.Fatalf("nil root = %+v", st)
		}
		if st := sparseStatsOf(makeTree(nil)); !st.isSparse || st.textRunes != 0 || st.interactive != 0 {
			t.Fatalf("empty root = %+v", st)
		}
	})

	t.Run("context_wrapper_only_and_with_visible_child", func(t *testing.T) {
		onlyCtx := makeTree(&protocol.ReadNode{
			Context: true,
			Bounds:  known,
			Label:   []string{strings.Repeat("字", 25)},
			Actions: []protocol.Action{protocol.ActionTap},
		})
		if st := sparseStatsOf(onlyCtx); !st.isSparse || st.textRunes != 0 || st.interactive != 0 {
			t.Fatalf("context-only = %+v, want sparse 0/0", st)
		}

		ctxWithChild := makeTree(&protocol.ReadNode{
			Context: true,
			Bounds:  known,
			Children: []*protocol.ReadNode{
				{
					Role:    protocol.RoleText,
					Bounds:  known,
					Label:   []string{"hello"},
					Actions: []protocol.Action{protocol.ActionTap},
				},
			},
		})
		if st := sparseStatsOf(ctxWithChild); !st.isSparse || st.textRunes != 5 || st.interactive != 1 {
			t.Fatalf("context with child = %+v, want sparse 5/1", st)
		}
	})

	t.Run("chain_and_unknown_geometry_skipped_without_short_circuit", func(t *testing.T) {
		tree := makeTree(&protocol.ReadNode{
			Chain:   []string{"a", "b"},
			Bounds:  known,
			Label:   []string{strings.Repeat("链", 25)},
			Actions: []protocol.Action{protocol.ActionTap},
			Children: []*protocol.ReadNode{
				{
					Role:    protocol.RoleGroup,
					Bounds:  unknown,
					Label:   []string{strings.Repeat("离", 25)},
					Actions: []protocol.Action{protocol.ActionTap},
					Children: []*protocol.ReadNode{
						{
							Role:   protocol.RoleText,
							Bounds: hidden,
							Label:  []string{"  a b\tc\n"},
						},
					},
				},
			},
		})
		if st := sparseStatsOf(tree); !st.isSparse || st.textRunes != 3 || st.interactive != 0 {
			t.Fatalf("chain/unknown/hidden = %+v, want sparse 3/0", st)
		}
	})

	t.Run("protected_input_excludes_value_counts_interactive_and_hint", func(t *testing.T) {
		tree := makeTree(&protocol.ReadNode{
			Role:      protocol.RoleInput,
			Bounds:    known,
			Value:     strPtr(strings.Repeat("密", 25)),
			Hint:      strPtr("密码 "),
			Protected: sparseBoolPtr(true),
			Actions:   []protocol.Action{protocol.ActionText},
		})
		if st := sparseStatsOf(tree); !st.isSparse || st.textRunes != 2 || st.interactive != 1 {
			t.Fatalf("protected input = %+v, want sparse 2/1", st)
		}
	})

	t.Run("unprotected_value_counts_runes", func(t *testing.T) {
		tree := makeTree(&protocol.ReadNode{
			Role:      protocol.RoleInput,
			Bounds:    known,
			Value:     strPtr("123 45"),
			Protected: sparseBoolPtr(false),
			Actions:   []protocol.Action{protocol.ActionText},
		})
		if st := sparseStatsOf(tree); !st.isSparse || st.textRunes != 5 || st.interactive != 1 {
			t.Fatalf("unprotected input = %+v, want sparse 5/1", st)
		}
	})

	t.Run("boundary_19_runes_3_interactive_is_sparse", func(t *testing.T) {
		tree := makeTree(
			&protocol.ReadNode{Role: protocol.RoleButton, Bounds: known, Label: []string{"1234567"}, Actions: []protocol.Action{protocol.ActionTap}},
			&protocol.ReadNode{Role: protocol.RoleButton, Bounds: known, Label: []string{"8901234"}, Actions: []protocol.Action{protocol.ActionTap}},
			&protocol.ReadNode{Role: protocol.RoleButton, Bounds: known, Label: []string{"56789  "}, Actions: []protocol.Action{protocol.ActionTap}},
		)
		if st := sparseStatsOf(tree); !st.isSparse || st.textRunes != 19 || st.interactive != 3 {
			t.Fatalf("19r/3i = %+v, want sparse 19/3", st)
		}
	})

	t.Run("boundary_20_runes_not_sparse", func(t *testing.T) {
		tree := makeTree(&protocol.ReadNode{
			Role:   protocol.RoleText,
			Bounds: known,
			Label:  []string{"1234567890 1234567890"},
		})
		if st := sparseStatsOf(tree); st.isSparse {
			t.Fatalf("20r = %+v, want non-sparse", st)
		}
	})

	t.Run("boundary_4_interactive_not_sparse", func(t *testing.T) {
		tree := makeTree(
			&protocol.ReadNode{Role: protocol.RoleButton, Bounds: known, Actions: []protocol.Action{protocol.ActionTap}},
			&protocol.ReadNode{Role: protocol.RoleButton, Bounds: known, Actions: []protocol.Action{protocol.ActionTap}},
			&protocol.ReadNode{Role: protocol.RoleButton, Bounds: known, Actions: []protocol.Action{protocol.ActionTap}},
			&protocol.ReadNode{Role: protocol.RoleButton, Bounds: known, Actions: []protocol.Action{protocol.ActionTap}},
		)
		if st := sparseStatsOf(tree); st.isSparse {
			t.Fatalf("4i = %+v, want non-sparse", st)
		}
	})
}

func TestSettleOpenAppSparseBreaksOutAndConverges(t *testing.T) {
	runCase := func(t *testing.T, sparseEnabled, empty bool) *protocol.Result {
		t.Helper()
		h := newHarness(t)
		first := h.startSession()
		policy := shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 30*time.Millisecond, 20*time.Millisecond, 2, 5, 7)
		if !sparseEnabled {
			policy.SparseMaxWait = 0
			policy.SparsePollInterval = 0
			policy.SparseMaxSamples = 0
		}
		h.engine.cfg.Settle.OpenApp = policy
		h.device.launchTask = &device.Task{TaskID: 77, Package: "com.example.app"}
		// A non-empty sparse page isolates the sparse policy from the
		// independent empty-root guard on a virtual foreground switch.
		early := sparseMinimalCapture("com.example.app", 77, "Loading", false)
		if empty {
			early = sparseEmptyCapture("com.example.app", 77)
		}
		h.device.scriptCaptures(
			early,
			early,
			early,
			sparseRichCapture("com.example.app", 77, "READY"),
			sparseRichCapture("com.example.app", 77, "READY"),
		)
		result, apiErr := h.engine.App(context.Background(), "agent", "Popensparse",
			appOpenRequest(first.Observation, "com.example.app"))
		if apiErr != nil {
			t.Fatalf("app.open failed: %+v", apiErr)
		}
		return result
	}

	t.Run("enabled_breaks_out_and_converges", func(t *testing.T) {
		res := runCase(t, true, false)
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 5, protocol.QualityStopStable)
		if res.Observation.Tree == nil || res.Observation.Tree.Full == nil ||
			!readTreeHasLabel(res.Observation.Tree.Full.Root, "Welcome home screen loaded content READY") {
			t.Fatalf("expected settled rich tree, got: %+v", res.Observation.Tree)
		}
	})

	t.Run("disabled_empty_root_still_waits_for_switch", func(t *testing.T) {
		res := runCase(t, false, true)
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 5, protocol.QualityStopStable)
	})
	t.Run("disabled_stops_prematurely_reverse_control", func(t *testing.T) {
		res := runCase(t, false, false)
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 2, protocol.QualityStopStable)
		if res.Observation.Tree != nil && res.Observation.Tree.Full != nil &&
			readTreeHasLabel(res.Observation.Tree.Full.Root, "Welcome home screen loaded content READY") {
			t.Fatal("reverse control unexpectedly reached rich frame without sparse continuation")
		}
	})
}

func currentCompactRoot(t *testing.T, h *harness) *protocol.ReadNode {
	t.Helper()
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if h.engine.current == nil || h.engine.current.Compact == nil {
		t.Fatal("missing current compact tree")
	}
	return h.engine.current.Compact.Root
}

func TestSettleActAllTiersSparseContinuation(t *testing.T) {
	shortActPolicy := func() SettlePolicy {
		return shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 4, 6)
	}

	t.Run("act_tap", func(t *testing.T) {
		h := newHarness(t)
		h.engine.cfg.Settle.Act = shortActPolicy()
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "BEFORE"))
		start := h.startSession()
		btn := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		h.device.scriptCaptures(
			sparseRichCapture("com.example", 42, "BEFORE"),
			sparseEmptyCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseRichCapture("com.example", 42, "AFTER"),
			sparseRichCapture("com.example", 42, "AFTER"),
		)
		res, apiErr := h.engine.Act(context.Background(), "agent", "Pacttap", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: btn.Ref}},
		})
		if apiErr != nil || res.Observation == nil {
			t.Fatalf("act tap failed: res=%+v err=%+v", res, apiErr)
		}
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 4, protocol.QualityStopStable)
		if !readTreeHasLabel(currentCompactRoot(t, h), "Welcome home screen loaded content AFTER") {
			t.Fatalf("expected rich tree after sparse breakout: %+v", res.Observation.Tree)
		}
	})

	t.Run("act_gesture_scroll", func(t *testing.T) {
		h := newHarness(t)
		h.engine.cfg.Settle.ActGesture = shortActPolicy()
		h.device.scriptCaptures(sparseRichScrollableCapture("com.example", 42))
		start := h.startSession()
		scroller := findRole(currentTree(t, h.engine).Root, protocol.RoleScroll)
		if scroller == nil {
			t.Fatal("scrollable list not found in tree")
		}
		h.device.scriptCaptures(
			sparseRichScrollableCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseRichCapture("com.example", 42, "SCROLLED"),
			sparseRichCapture("com.example", 42, "SCROLLED"),
		)
		res, apiErr := h.engine.Act(context.Background(), "agent", "Pactscroll", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{
				Type:      "scroll",
				Target:    &protocol.Target{UseRef: true, Ref: scroller.Ref},
				Direction: protocol.ScrollDirectionDown,
				Amount:    protocol.ScrollAmountPage,
			},
		})
		if apiErr != nil || res.Observation == nil {
			t.Fatalf("act scroll failed: res=%+v err=%+v", res, apiErr)
		}
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 4, protocol.QualityStopStable)
		if !readTreeHasLabel(currentCompactRoot(t, h), "Welcome home screen loaded content SCROLLED") {
			t.Fatalf("expected rich tree after scroll sparse breakout: %+v", res.Observation.Tree)
		}
	})

	t.Run("act_text_write", func(t *testing.T) {
		h := newHarness(t)
		h.engine.cfg.Settle.ActTextWrite = shortActPolicy()
		h.device.scriptCaptures(sparseRichCaptureWithEdit("com.example", 42, "BEFORE"))
		start := h.startSession()
		input := findRole(currentTree(t, h.engine).Root, protocol.RoleInput)
		h.device.mu.Lock()
		h.device.inputFocused = true
		h.device.mu.Unlock()
		postIdx := 0
		postSeq := []captureStep{
			sparseEmptyCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseRichCapture("com.example", 42, "WRITTEN"),
			sparseRichCapture("com.example", 42, "WRITTEN"),
		}
		h.device.scriptCaptures(func(f *fakeDevice, display device.Display) (device.Capture, error) {
			if len(f.texts) == 0 {
				return sparseRichCaptureWithEdit("com.example", 42, "BEFORE")(f, display)
			}
			step := postSeq[postIdx]
			if postIdx < len(postSeq)-1 {
				postIdx++
			}
			return step(f, display)
		})
		res, apiErr := h.engine.Act(context.Background(), "agent", "Pactwrite", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{
				Type:   "text",
				Target: &protocol.Target{UseRef: true, Ref: input.Ref},
				Text:   "hello",
			},
		})
		if apiErr != nil || res.Observation == nil {
			t.Fatalf("act text write failed: res=%+v err=%+v", res, apiErr)
		}
		if res.Outcome != OutcomeExecuted {
			t.Fatalf("act text write outcome = %s, want executed (err=%+v)", res.Outcome, res.Error)
		}
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 4, protocol.QualityStopStable)
		if !readTreeHasLabel(currentCompactRoot(t, h), "Welcome home screen loaded content WRITTEN") {
			t.Fatalf("expected rich tree after text write sparse breakout: %+v", res.Observation.Tree)
		}
	})

	t.Run("act_key_edit", func(t *testing.T) {
		h := newHarness(t)
		h.engine.cfg.Settle.ActKeyEdit = shortActPolicy()
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "BEFORE"))
		start := h.startSession()
		h.device.foreground = &device.Foreground{State: device.ForegroundPresent, Package: "com.example", TaskID: intPtr(42)}
		h.device.scriptCaptures(
			sparseEmptyCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseRichCapture("com.example", 42, "KEYED"),
			sparseRichCapture("com.example", 42, "KEYED"),
		)
		res, apiErr := h.engine.Act(context.Background(), "agent", "Pactkey", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{Type: "key", Key: "DEL"},
		})
		if apiErr != nil || res.Observation == nil {
			t.Fatalf("act key edit failed: res=%+v err=%+v", res, apiErr)
		}
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 4, protocol.QualityStopStable)
		if !readTreeHasLabel(currentCompactRoot(t, h), "Welcome home screen loaded content KEYED") {
			t.Fatalf("expected rich tree after key edit sparse breakout: %+v", res.Observation.Tree)
		}
	})

	t.Run("text_partial_fallback_uses_prev_obs_and_omits_change", func(t *testing.T) {
		h := settleHarness(t)
		h.engine.cfg.Settle.ActTextWrite = shortActPolicy()
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "PREV"))
		h.startSession()
		h.engine.mu.Lock()
		prevObs := h.engine.current
		h.engine.mu.Unlock()
		work, session := h.settleWork(t, "Ppartialsparse")
		h.device.scriptCaptures(
			sparseEmptyCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseRichCapture("com.example", 42, "PARTIAL_OK"),
			sparseRichCapture("com.example", 42, "PARTIAL_OK"),
		)
		public, apiErr := h.engine.deliverTextPartialObservationWithPrev(work, session, prevObs, nil, false)
		if apiErr != nil {
			t.Fatalf("partial fallback failed: %+v", apiErr)
		}
		requireQuality(t, public.Quality, protocol.QualityStable, 4, protocol.QualityStopStable)
		if public.TreeChange != "" || public.VisualChange != "" {
			t.Fatalf("partial fallback must omit tree_change/visual_change, got tree=%q visual=%q",
				public.TreeChange, public.VisualChange)
		}
		if !readTreeHasLabel(currentCompactRoot(t, h), "Welcome home screen loaded content PARTIAL_OK") {
			t.Fatalf("expected rich tree after partial fallback sparse breakout: %+v", public.Tree)
		}
	})

	t.Run("focus_unconfirmed_uses_prev_obs_and_omits_change", func(t *testing.T) {
		h := settleHarness(t)
		h.engine.cfg.Settle.Act = shortActPolicy()
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "PREV"))
		h.startSession()
		h.engine.mu.Lock()
		prevObs := h.engine.current
		h.engine.mu.Unlock()
		work, session := h.settleWork(t, "Pfocussparse")
		op := h.engine.operations["Pfocussparse"]
		op.Kind = "act"
		op.ActAction = "text"
		op.TextStage = &textStage{
			sessionOrigin:     session.Origin,
			sessionEpoch:      session.Epoch,
			appInstanceID:     session.AppInstanceID,
			modeGeneration:    session.ModeGeneration,
			displayID:         session.Display.ID,
			displayGeneration: session.Display.Generation,
		}
		h.device.scriptCaptures(
			sparseEmptyCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseRichCapture("com.example", 42, "FOCUS_OK"),
			sparseRichCapture("com.example", 42, "FOCUS_OK"),
		)
		op.Claimed = true
		err := h.engine.textError(op, 409, protocol.CodeTextTargetUnknown, "聚焦失败", textStageFocus, textReasonFocusUnconfirmed, OutcomeUncertain, nil)
		res := h.engine.finishUncertainAct(work, op, session, prevObs, time.Now(), err, false)
		if res.Observation == nil {
			t.Fatalf("missing focus_unconfirmed observation: %+v", res)
		}
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 4, protocol.QualityStopStable)
		if res.Observation.TreeChange != "" || res.Observation.VisualChange != "" {
			t.Fatalf("focus_unconfirmed must omit tree_change/visual_change, got tree=%q visual=%q",
				res.Observation.TreeChange, res.Observation.VisualChange)
		}
		if !readTreeHasLabel(currentCompactRoot(t, h), "Welcome home screen loaded content FOCUS_OK") {
			t.Fatalf("expected rich tree after focus_unconfirmed sparse breakout: %+v", res.Observation.Tree)
		}
	})
}

func TestSettleActDelayedSparseEntry(t *testing.T) {
	h := settleHarness(t)
	policy := shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 4, 6)
	h.device.scriptCaptures(sparseRichCapture("com.example", 42, "OLD"))
	h.startSession()
	h.engine.mu.Lock()
	prevObs := h.engine.current
	h.engine.mu.Unlock()
	work, session := h.settleWork(t, "Pdelayed")
	guard := newSettleSparseGuard("act", policy, prevObs, false)
	h.device.scriptCaptures(
		sparseRichCapture("com.example", 42, "OLD"),
		sparseEmptyCapture("com.example", 42),
		sparseEmptyCapture("com.example", 42),
		sparseRichCapture("com.example", 42, "NEW"),
		sparseRichCapture("com.example", 42, "NEW"),
	)
	run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "act", policy, guard)
	if apiErr != nil {
		t.Fatalf("settle failed: %+v", apiErr)
	}
	if !run.sparseEntered || run.sparseSamples != 2 || !run.stable || run.samples != 5 {
		t.Fatalf("delayed sparse run = samples:%d sparseSamples:%d entered:%v stable:%v reason:%s",
			run.samples, run.sparseSamples, run.sparseEntered, run.stable, run.stopReason)
	}
	if run.frame == nil || run.frame.sparse {
		t.Fatalf("expected resolved rich frame, got sparse=%v", run.frame != nil && run.frame.sparse)
	}
}

func TestSettleActSparseTransitionGuard(t *testing.T) {
	policy := shortSparsePolicy(1000*time.Millisecond, 400*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 4, 6)

	runGuardCase := func(t *testing.T, prevStep captureStep, seq []captureStep) *settleRun {
		t.Helper()
		h := settleHarness(t)
		h.device.scriptCaptures(prevStep)
		h.startSession()
		h.engine.mu.Lock()
		prevObs := h.engine.current
		h.engine.mu.Unlock()
		work, session := h.settleWork(t, "Pguard")
		guard := newSettleSparseGuard("act", policy, prevObs, false)
		h.device.scriptCaptures(seq...)
		run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "act", policy, guard)
		if apiErr != nil {
			t.Fatalf("settle failed: %+v", apiErr)
		}
		return run
	}

	t.Run("minimal_page_in_place_no_continuation", func(t *testing.T) {
		run := runGuardCase(t,
			sparseMinimalCapture("com.example", 42, "OK", true),
			[]captureStep{
				sparseMinimalCapture("com.example", 42, "Hi", true),
				sparseMinimalCapture("com.example", 42, "Hi", true),
			})
		if run.sparseEntered || run.samples != 2 || !run.stable {
			t.Fatalf("minimal in-place triggered sparse: entered=%v samples=%d stable=%v", run.sparseEntered, run.samples, run.stable)
		}
	})

	t.Run("self_drawn_zero_interactive_no_continuation", func(t *testing.T) {
		run := runGuardCase(t,
			sparseEmptyCapture("com.example", 42),
			[]captureStep{
				sparseEmptyCapture("com.example", 42),
				sparseEmptyCapture("com.example", 42),
			})
		if run.sparseEntered || run.samples != 2 || !run.stable {
			t.Fatalf("self-drawn repeated tap triggered sparse: entered=%v samples=%d stable=%v", run.sparseEntered, run.samples, run.stable)
		}
	})

	t.Run("interactive_dropped_to_zero_triggers_continuation", func(t *testing.T) {
		run := runGuardCase(t,
			sparseMinimalCapture("com.example", 42, "Retry", true),
			[]captureStep{
				sparseMinimalCapture("com.example", 42, "Loading", false),
				sparseMinimalCapture("com.example", 42, "Loading", false),
				sparseRichCapture("com.example", 42, "LOADED"),
				sparseRichCapture("com.example", 42, "LOADED"),
			})
		if !run.sparseEntered || run.samples != 4 || !run.stable || run.frame.sparse {
			t.Fatalf("interactive->0 failed to continue: entered=%v samples=%d stable=%v sparse=%v",
				run.sparseEntered, run.samples, run.stable, run.frame.sparse)
		}
	})

	t.Run("cross_package_triggers_continuation", func(t *testing.T) {
		run := runGuardCase(t,
			sparseMinimalCapture("com.app.a", 1, "Open", true),
			[]captureStep{
				sparseMinimalCapture("com.app.b", 2, "Wait", true),
				sparseMinimalCapture("com.app.b", 2, "Wait", true),
				sparseRichCapture("com.app.b", 2, "APP_B"),
				sparseRichCapture("com.app.b", 2, "APP_B"),
			})
		if !run.sparseEntered || run.samples != 4 || !run.stable || run.frame.sparse {
			t.Fatalf("cross-package failed to continue: entered=%v samples=%d stable=%v sparse=%v",
				run.sparseEntered, run.samples, run.stable, run.frame.sparse)
		}
	})

	t.Run("foreground_none_no_continuation", func(t *testing.T) {
		run := runGuardCase(t,
			sparseRichCapture("com.example", 42, "BEFORE"),
			[]captureStep{
				sparseEmptyCapture("", 0),
				sparseEmptyCapture("", 0),
			})
		if run.sparseEntered || run.samples != 2 || !run.stable {
			t.Fatalf("fg=none triggered sparse: entered=%v samples=%d stable=%v", run.sparseEntered, run.samples, run.stable)
		}
	})
}

func TestSettleSparseExpiryEarlyExitWhenStatic(t *testing.T) {
	h := settleHarness(t)
	policy := shortSparsePolicy(1200*time.Millisecond, 120*time.Millisecond, 30*time.Millisecond, 20*time.Millisecond, 2, 5, 10)
	h.device.scriptCaptures(sparseEmptyCapture("com.example.app", 77))
	h.startSession()
	work, session := h.settleWork(t, "Pexpiry_static")
	guard := newSettleSparseGuard("open_app", policy, nil, true)
	start := time.Now()
	run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "open_app", policy, guard)
	elapsed := time.Since(start)
	if apiErr != nil {
		t.Fatalf("settle failed: %+v", apiErr)
	}
	if !run.sparseEntered || !run.stable || run.stopReason != protocol.QualityStopStable || !run.frame.sparse {
		t.Fatalf("static expiry run = entered:%v stable:%v reason:%s sparse:%v samples:%d",
			run.sparseEntered, run.stable, run.stopReason, run.frame.sparse, run.samples)
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("static expiry burned breakout reserve: elapsed=%s, maxBudget=%s", elapsed, policy.MaxBudget)
	}
}

func TestSettleSparseExpiryContinuesWhenSlowSingleFrameOrChanging(t *testing.T) {
	t.Run("slow_single_frame_gets_second_normal_frame", func(t *testing.T) {
		h := settleHarness(t)
		policy := shortSparsePolicy(600*time.Millisecond, 40*time.Millisecond, 20*time.Millisecond, 15*time.Millisecond, 2, 4, 5)
		h.startSession()
		work, session := h.settleWork(t, "Pslowsingle")
		guard := newSettleSparseGuard("open_app", policy, nil, true)
		h.device.scriptCaptures(
			slowCapture(60*time.Millisecond, sparseEmptyCapture("com.example.app", 77)),
			sparseEmptyCapture("com.example.app", 77),
		)
		run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "open_app", policy, guard)
		if apiErr != nil {
			t.Fatalf("settle failed: %+v", apiErr)
		}
		if !run.sparseEntered || run.samples != 2 || !run.stable {
			t.Fatalf("slow single frame = entered:%v samples:%d stable:%v reason:%s",
				run.sparseEntered, run.samples, run.stable, run.stopReason)
		}
	})

	t.Run("changing_at_expiry_continues_in_normal_mode", func(t *testing.T) {
		h := settleHarness(t)
		policy := shortSparsePolicy(800*time.Millisecond, 60*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 4, 2)
		h.startSession()
		work, session := h.settleWork(t, "Pexpchanging")
		guard := newSettleSparseGuard("open_app", policy, nil, true)
		h.device.scriptCaptures(
			sparseMinimalCapture("com.example.app", 77, "A", false),
			sparseMinimalCapture("com.example.app", 77, "B", false),
			sparseMinimalCapture("com.example.app", 77, "C", false),
			sparseMinimalCapture("com.example.app", 77, "C", false),
		)
		run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "open_app", policy, guard)
		if apiErr != nil {
			t.Fatalf("settle failed: %+v", apiErr)
		}
		if !run.sparseEntered || !run.sparseExhausted || !run.stable || run.samples != 4 || !run.frame.sparse {
			t.Fatalf("changing expiry = entered:%v exhausted:%v stable:%v samples:%d sparse:%v reason:%s",
				run.sparseEntered, run.sparseExhausted, run.stable, run.samples, run.frame.sparse, run.stopReason)
		}
	})
}

func TestSettleSparseBreakoutResetsNormalSamplesAndGestureWindow(t *testing.T) {
	t.Run("normal_samples_reset_and_min_samples_3", func(t *testing.T) {
		h := settleHarness(t)
		policy := shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 15*time.Millisecond, 10*time.Millisecond, 3, 3, 4)
		h.startSession()
		work, session := h.settleWork(t, "Presetnormal")
		guard := newSettleSparseGuard("open_app", policy, nil, true)
		h.device.scriptCaptures(
			sparseEmptyCapture("com.example.app", 77),
			sparseEmptyCapture("com.example.app", 77),
			sparseEmptyCapture("com.example.app", 77),
			sparseRichCapture("com.example.app", 77, "R1"),
			sparseRichCapture("com.example.app", 77, "R1"),
			sparseRichCapture("com.example.app", 77, "R1"),
		)
		run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "open_app", policy, guard)
		if apiErr != nil {
			t.Fatalf("settle failed: %+v", apiErr)
		}
		if run.sparseSamples != 3 || run.normalSamples != 3 || run.samples != 6 || !run.stable {
			t.Fatalf("breakout reset = samples:%d normal:%d sparse:%d stable:%v reason:%s",
				run.samples, run.normalSamples, run.sparseSamples, run.stable, run.stopReason)
		}
	})

	t.Run("oscillation_never_reenters_sparse", func(t *testing.T) {
		h := settleHarness(t)
		policy := shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 15*time.Millisecond, 10*time.Millisecond, 2, 3, 5)
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "BEFORE"))
		h.startSession()
		h.engine.mu.Lock()
		prevObs := h.engine.current
		h.engine.mu.Unlock()
		work, session := h.settleWork(t, "Poscillate")
		guard := newSettleSparseGuard("act", policy, prevObs, false)
		s19 := sparseMinimalCapture("com.example", 42, "1234567890123456789", false)
		s21 := sparseMinimalCapture("com.example", 42, "123456789012345678901", false)
		h.device.scriptCaptures(s19, s21, s19, s21, s19, s21)
		run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "act", policy, guard)
		if apiErr != nil {
			t.Fatalf("settle failed: %+v", apiErr)
		}
		if !run.sparseEntered || !run.sparseExhausted || run.sparseSamples != 1 || run.normalSamples != 3 ||
			run.stable || run.stopReason != protocol.QualityStopMaxSamples {
			t.Fatalf("oscillation = entered:%v exhausted:%v sparse:%d normal:%d samples:%d stable:%v reason:%s",
				run.sparseEntered, run.sparseExhausted, run.sparseSamples, run.normalSamples, run.samples, run.stable, run.stopReason)
		}
	})

	t.Run("gesture_breakout_clears_window_and_allows_relax_on_normal_samples", func(t *testing.T) {
		h := settleHarness(t)
		policy := shortSparsePolicy(2500*time.Millisecond, 500*time.Millisecond, 15*time.Millisecond, 175*time.Millisecond, 2, 4, 4)
		h.device.scriptCaptures(sparseRichScrollableCapture("com.example", 42))
		h.startSession()
		h.engine.mu.Lock()
		prevObs := h.engine.current
		h.engine.mu.Unlock()
		work, session := h.settleWork(t, "Pgesturesparse")
		projector := &testProjector{builder: observation.NewBuilder()}
		dispatch := gestureCapture(t, gestureVerticalSpecs(0))
		work.GestureSettle = gestureScrollClue(t, projector, dispatch,
			protocol.ScrollDirectionDown, protocol.ScrollAmountPage,
			scrollPoint{X: 540, Y: 1800}, scrollPoint{X: 540, Y: 800})
		guard := newSettleSparseGuard("act", policy, prevObs, false)
		h.device.scriptCaptures(
			slowCapture(5*time.Millisecond, sparseEmptyCapture("com.example", 42)),
			slowCapture(5*time.Millisecond, sparseEmptyCapture("com.example", 42)),
			slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(0))),
			slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-80))),
			slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-100))),
		)
		run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "act", policy, guard)
		if apiErr != nil {
			t.Fatalf("gesture sparse settle failed: %+v", apiErr)
		}
		if run.sparseSamples != 2 || run.normalSamples != 3 || run.samples != 5 || !run.stable {
			t.Fatalf("gesture breakout = sparse:%d normal:%d samples:%d stable:%v reason:%s",
				run.sparseSamples, run.normalSamples, run.samples, run.stable, run.stopReason)
		}
		if len(run.window) != 3 {
			t.Fatalf("gesture window len = %d, want 3 post-breakout frames", len(run.window))
		}
	})
}

func TestSettleSparseStopInterruptsImmediately(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Psparsestop")
	policy := shortSparsePolicy(3*time.Second, 2*time.Second, 800*time.Millisecond, 20*time.Millisecond, 2, 5, 5)
	guard := newSettleSparseGuard("open_app", policy, nil, true)
	h.device.scriptCaptures(sparseEmptyCapture("com.example.app", 77))
	before := h.device.captureCount()
	done := make(chan *protocol.APIError, 1)
	go func() {
		_, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "open_app", policy, guard)
		done <- apiErr
	}()
	time.Sleep(40 * time.Millisecond)
	start := time.Now()
	_, _ = h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
		AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop",
	})
	select {
	case apiErr := <-done:
		if apiErr == nil || apiErr.Code != protocol.CodeStopped {
			t.Fatalf("expected stopped, got %+v", apiErr)
		}
	case <-time.After(time.Second):
		t.Fatal("sparse poll sleep did not stop promptly")
	}
	if time.Since(start) > 300*time.Millisecond {
		t.Fatalf("STOP took too long: %s", time.Since(start))
	}
	if got := h.device.captureCount() - before; got != 1 {
		t.Fatalf("expected exactly 1 capture before STOP, got %d", got)
	}
}

func TestSettleSparseImagePathReadsAfterBreakoutAndHonorsImageMaxSpan(t *testing.T) {
	t.Run("image_read_after_breakout_and_refresh_never_reenters_sparse", func(t *testing.T) {
		h, _ := imageTestHarness(t)
		h.engine.cfg.Settle.Act = shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 20*time.Millisecond, 15*time.Millisecond, 2, 4, 6)
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "BEFORE"))
		start := h.startSession()
		setFakeImageSource(h, time.Now())
		h.device.readTrace()
		h.device.scriptCaptures(
			sparseRichCapture("com.example", 42, "BEFORE"),
			sparseEmptyCapture("com.example", 42),
			sparseEmptyCapture("com.example", 42),
			sparseRichCapture("com.example", 42, "READY"),
			sparseRichCapture("com.example", 42, "READY"),
			sparseEmptyCapture("com.example", 42), // refresh becomes sparse: must NOT re-enter sparse
			sparseEmptyCapture("com.example", 42),
		)
		res, apiErr := h.engine.Act(context.Background(), "agent", "Pimgsparse", tapButtonRequest(t, h, start.Observation.ID))
		if apiErr != nil {
			t.Fatalf("act image failed: %+v", apiErr)
		}
		trace := h.device.readTrace()
		imgIdx := -1
		for i, ev := range trace {
			if ev == "image" {
				imgIdx = i
				break
			}
		}
		if imgIdx < 5 {
			t.Fatalf("expected image after revalidation + 4 settle captures, trace=%v", trace)
		}
		if res.Observation == nil || res.Observation.Image == nil || res.Observation.Image.Error != nil {
			t.Fatalf("expected valid image: %+v", res.Observation)
		}
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, 6, protocol.QualityStopStable)
	})

	t.Run("static_expiry_plus_changing_refresh_keeps_normal_budget", func(t *testing.T) {
		h := settleHarness(t)
		policy := shortSparsePolicy(1200*time.Millisecond, 100*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 4, 6)
		h.startSession()
		work, session := h.settleWork(t, "Pstaticref")
		guard := newSettleSparseGuard("open_app", policy, nil, true)
		h.device.scriptCaptures(sparseEmptyCapture("com.example.app", 77))
		run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "open_app", policy, guard)
		if apiErr != nil {
			t.Fatalf("settle failed: %+v", apiErr)
		}
		if !run.stable || run.normalSamples != 1 {
			t.Fatalf("expected static expiry normalSamples=1, got stable=%v normal=%d", run.stable, run.normalSamples)
		}
		h.device.scriptCaptures(
			sparseRichCapture("com.example.app", 77, "A"),
			sparseRichCapture("com.example.app", 77, "B"),
			sparseRichCapture("com.example.app", 77, "B"),
		)
		tree, apiErr := h.engine.captureSettledTree(work.Ctx, work, session, "open_app", policy, run, true)
		if apiErr != nil || tree == nil {
			t.Fatalf("refresh failed: %+v", apiErr)
		}
		if !run.stable || run.stopReason != protocol.QualityStopStable || run.frame.sparse {
			t.Fatalf("refresh after static expiry = stable:%v reason:%s sparse:%v normal:%d",
				run.stable, run.stopReason, run.frame.sparse, run.normalSamples)
		}
	})

	t.Run("slow_refresh_stops_at_image_max_span", func(t *testing.T) {
		h := settleHarness(t)
		h.engine.cfg.ImageMaxSpan = 60 * time.Millisecond
		policy := shortSparsePolicy(2*time.Second, 200*time.Millisecond, 20*time.Millisecond, 50*time.Millisecond, 2, 5, 5)
		h.startSession()
		work, session := h.settleWork(t, "Pimgspan")
		run := &settleRun{
			started:         time.Now(),
			stopReason:      protocol.QualityStopNotSampled,
			samples:         1,
			normalSamples:   1,
			sparseExhausted: true,
			lastTook:        25 * time.Millisecond,
			imageAt:         time.Now().Add(-50 * time.Millisecond),
		}
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "INIT"))
		frame, apiErr := h.engine.captureSample(work.Ctx, work, session, "act", false)
		if apiErr != nil {
			t.Fatalf("captureSample failed: %+v", apiErr)
		}
		run.frame = frame
		if apiErr := h.engine.settleUntilStable(work.Ctx, work, session, "act", policy, settleSparseGuard{}, run); apiErr != nil {
			t.Fatalf("settleUntilStable failed: %+v", apiErr)
		}
		if run.stopReason != protocol.QualityStopBudget || !run.budgetExited || run.samples != 1 {
			t.Fatalf("expected ImageMaxSpan budget exit without extra capture, got samples=%d reason=%s budgetExited=%v",
				run.samples, run.stopReason, run.budgetExited)
		}
	})
}

func TestSettleSparseNotAppliedToExcludedPaths(t *testing.T) {
	policy := shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 30*time.Millisecond, 15*time.Millisecond, 2, 5, 6)
	for _, phase := range []string{"start", "app.claim", "app.handoff", "app.close", "app.kill", "observe", "shell"} {
		if guard := newSettleSparseGuard(phase, policy, nil, true); guard.enabled {
			t.Fatalf("phase %q must not enable sparse guard", phase)
		}
	}
	if guard := newSettleSparseGuard("open_app", policy, nil, false); guard.enabled {
		t.Fatal("open_app with allowOpenSparse=false must not enable sparse guard")
	}

	runUncertain := func(t *testing.T, early captureStep, want int) {
		h := newHarness(t)
		h.engine.cfg.Settle.OpenApp = policy
		first := h.startSession()
		h.device.mu.Lock()
		h.device.launchState = device.LaunchUnknown
		h.device.mu.Unlock()
		h.device.scriptCaptures(
			early,
			early,
			sparseRichCapture("com.example.app", 77, "LATE"),
			sparseRichCapture("com.example.app", 77, "LATE"),
		)
		res, apiErr := h.engine.App(context.Background(), "agent", "Popenunc",
			appOpenRequest(first.Observation, "com.example.app"))
		if apiErr != nil {
			t.Fatalf("app.open uncertain failed: %+v", apiErr)
		}
		if res.Outcome != OutcomeUncertain {
			t.Fatalf("outcome = %s, want uncertain", res.Outcome)
		}
		requireQuality(t, res.Observation.Quality, protocol.QualityStable, want, protocol.QualityStopStable)
	}
	t.Run("app_open_uncertain_does_not_enable_sparse", func(t *testing.T) {
		runUncertain(t, sparseMinimalCapture("com.example.app", 77, "Loading", false), 2)
	})
	t.Run("app_open_uncertain_guards_empty_switch", func(t *testing.T) {
		runUncertain(t, sparseEmptyCapture("com.example.app", 77), 4)
	})
}

func TestSettlePolicyValidationAndDefaults(t *testing.T) {
	defaults := DefaultSettlePolicies()
	if err := defaults.Validate(); err != nil {
		t.Fatalf("DefaultSettlePolicies rejected: %v", err)
	}
	if maxSettleBudget != 5*time.Second {
		t.Fatalf("maxSettleBudget = %s, want 5s", maxSettleBudget)
	}
	cases := map[string]struct {
		policies SettlePolicies
		wantErr  bool
	}{
		"budget_5s_allowed": {
			policies: SettlePolicies{OpenApp: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 5, MaxBudget: 5 * time.Second}},
			wantErr:  false,
		},
		"budget_6s_rejected": {
			policies: SettlePolicies{OpenApp: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 5, MaxBudget: 6 * time.Second}},
			wantErr:  true,
		},
		"sparse_disabled_nonzero_poll": {
			policies: SettlePolicies{Act: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4, MaxBudget: 2 * time.Second, SparsePollInterval: time.Millisecond}},
			wantErr:  true,
		},
		"sparse_disabled_nonzero_samples": {
			policies: SettlePolicies{Act: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4, MaxBudget: 2 * time.Second, SparseMaxSamples: 1}},
			wantErr:  true,
		},
		"sparse_enabled_zero_samples": {
			policies: SettlePolicies{Act: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4, MaxBudget: 2 * time.Second, SparseMaxWait: 500 * time.Millisecond}},
			wantErr:  true,
		},
		"sparse_wait_not_above_initial_delay": {
			policies: SettlePolicies{Act: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4, InitialDelay: 500 * time.Millisecond, MaxBudget: 2 * time.Second, SparseMaxWait: 500 * time.Millisecond, SparseMaxSamples: 3}},
			wantErr:  true,
		},
		"sparse_wait_no_dwell_margin": {
			policies: SettlePolicies{Act: SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4, MinDwell: 200 * time.Millisecond, MaxBudget: time.Second, SparseMaxWait: 800 * time.Millisecond, SparseMaxSamples: 3}},
			wantErr:  true,
		},
		"gesture_sparse_three_frame_margin_rejected": {
			policies: SettlePolicies{ActGesture: SettlePolicy{
				Enabled: true, MinSamples: 2, MaxSamples: 4, InitialDelay: 200 * time.Millisecond,
				MinDwell: 200 * time.Millisecond, MaxBudget: 2 * time.Second,
				SparseMaxWait: 700 * time.Millisecond, SparseMaxSamples: 3,
			}},
			wantErr: true,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := tc.policies.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestSettleSparseEventLogWhitelist(t *testing.T) {
	t.Run("normal_rich_omits_sparse_keys", func(t *testing.T) {
		var buf bytes.Buffer
		logger := eventlog.New(&buf, "svc")
		h := newHarnessWithLogger(t, true, logger)
		h.engine.cfg.Settle.Act = shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 4, 6)
		h.device.scriptCaptures(sparseRichCapture("com.example", 42, "RICH"))
		start := h.startSession()
		btn := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
		if _, apiErr := h.engine.Act(context.Background(), "agent", "Plogrich", &protocol.ActRequest{
			Reference: start.Observation.ID,
			Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: btn.Ref}},
		}); apiErr != nil {
			t.Fatalf("act failed: %+v", apiErr)
		}
		logger.Close()
		events := parseEngineEvents(t, buf.String())
		ev := findEngineEvent(events, "observation.settle", map[string]any{"operation_id": "Plogrich"})
		if ev == nil {
			t.Fatalf("missing observation.settle: %s", buf.String())
		}
		if _, ok := ev["sparse_samples"]; ok {
			t.Fatalf("normal rich settle must omit sparse_samples: %#v", ev)
		}
		if _, ok := ev["sparse_resolved"]; ok {
			t.Fatalf("normal rich settle must omit sparse_resolved: %#v", ev)
		}
	})

	t.Run("breakout_and_expiry_and_image_log_exact_sparse_facts", func(t *testing.T) {
		cases := []struct {
			name         string
			policy       SettlePolicy
			seq          []captureStep
			wantImage    bool
			wantResolved bool
			minSparse    float64
		}{
			{
				name:   "breakout_resolved",
				policy: shortSparsePolicy(1200*time.Millisecond, 500*time.Millisecond, 20*time.Millisecond, 15*time.Millisecond, 2, 4, 6),
				seq: []captureStep{
					sparseEmptyCapture("com.example.app", 77),
					sparseEmptyCapture("com.example.app", 77),
					sparseRichCapture("com.example.app", 77, "SECRET_TEXT"),
					sparseRichCapture("com.example.app", 77, "SECRET_TEXT"),
				},
				wantResolved: true,
				minSparse:    2,
			},
			{
				name:         "static_expiry_unresolved",
				policy:       shortSparsePolicy(1200*time.Millisecond, 90*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 5, 8),
				seq:          []captureStep{sparseEmptyCapture("com.example.app", 77)},
				wantResolved: false,
				minSparse:    1,
			},
			{
				name:   "expiry_to_normal_still_empty_unresolved",
				policy: shortSparsePolicy(900*time.Millisecond, 50*time.Millisecond, 20*time.Millisecond, 15*time.Millisecond, 2, 4, 1),
				seq: []captureStep{
					sparseMinimalCapture("com.example.app", 77, "A", false),
					sparseMinimalCapture("com.example.app", 77, "B", false),
					sparseMinimalCapture("com.example.app", 77, "B", false),
				},
				wantResolved: false,
				minSparse:    1,
			},
			{
				name:         "static_empty_with_image_refresh_still_empty_unresolved",
				policy:       shortSparsePolicy(1200*time.Millisecond, 90*time.Millisecond, 25*time.Millisecond, 15*time.Millisecond, 2, 5, 8),
				seq:          []captureStep{sparseEmptyCapture("com.example.app", 77)},
				wantImage:    true,
				wantResolved: false,
				minSparse:    1,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var buf bytes.Buffer
				logger := eventlog.New(&buf, "svc")
				h := newHarnessWithLogger(t, true, logger)
				h.startSession()
				work, session := h.settleWork(t, "Plogsparse")
				guard := newSettleSparseGuard("open_app", tc.policy, nil, true)
				h.device.scriptCaptures(tc.seq...)
				run, apiErr := h.engine.settleCaptureWithGuard(work.Ctx, work, session, "open_app", tc.policy, guard)
				if apiErr != nil {
					t.Fatalf("settle failed: %+v", apiErr)
				}
				if _, apiErr := h.engine.captureSettledTree(work.Ctx, work, session, "open_app", tc.policy, run, tc.wantImage); apiErr != nil {
					t.Fatalf("captureSettledTree failed: %+v", apiErr)
				}
				logger.Close()
				if strings.Contains(buf.String(), "SECRET_TEXT") {
					t.Fatalf("tree text leaked into log: %s", buf.String())
				}
				events := parseEngineEvents(t, buf.String())
				ev := findEngineEvent(events, "observation.settle", map[string]any{"operation_id": "Plogsparse"})
				if ev == nil {
					t.Fatalf("missing observation.settle: %s", buf.String())
				}
				gotSamples, ok := ev["sparse_samples"].(float64)
				if !ok || gotSamples < tc.minSparse {
					t.Fatalf("sparse_samples = %#v, want >= %v", ev["sparse_samples"], tc.minSparse)
				}
				if gotResolved := ev["sparse_resolved"]; gotResolved != tc.wantResolved {
					t.Fatalf("sparse_resolved = %#v, want %v", gotResolved, tc.wantResolved)
				}
			})
		}
	})
}
