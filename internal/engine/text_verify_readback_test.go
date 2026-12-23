package engine

import (
	"context"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

var textVerifyTestBounds = device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}

func newTextVerifyHarness(t *testing.T) (*harness, *textEvDevice, string, string) {
	t.Helper()
	h, dev, obsRef, ref := newTextEvidenceHarness(t, textVerifyTestBounds)
	h.device.scriptCaptures(textFlowBuild(0, textVerifyTestBounds, "", true))
	dev.setSteps = []textSetStep{{result: exactText("old")}}
	return h, dev, obsRef, ref
}

func textVerifyRead(value string) textGetStep {
	return textGetStep{result: device.TextResult{CandidateCount: 1, Value: strPtr(value)}}
}

func requireTextVerifyExecuted(t *testing.T, result *protocol.Result) {
	t.Helper()
	if result.Outcome != OutcomeExecuted || result.Error != nil {
		t.Fatalf("outcome=%q error=%+v, want executed", result.Outcome, result.Error)
	}
}

func requireTextVerifyUncertain(t *testing.T, result *protocol.Result, reason string, count int) {
	t.Helper()
	if result.Outcome != OutcomeUncertain || result.Error == nil || result.Error.Code != protocol.CodeTextResultUnknown {
		t.Fatalf("outcome=%q error=%+v, want text_result_uncertain", result.Outcome, result.Error)
	}
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "verify")
	requireTextDetail(t, details, "reason", reason)
	requireTextDetail(t, details, "candidate_count", count)
	requireTextDispatch(t, details, "not_attempted", "dispatched", "not_attempted")
}

func requireTextVerifyCalls(t *testing.T, dev *textEvDevice, reads, keys int) {
	t.Helper()
	tap, set, get, key := dev.counts()
	if tap != 0 || set != 1 || get != reads || key != keys {
		t.Fatalf("primitive calls tap=%d set=%d get=%d key=%d, want 0/1/%d/%d", tap, set, get, key, reads, keys)
	}
}

func TestTextVerifyAsyncFirstPollConfirms(t *testing.T) {
	sink := &syncBuffer{}
	log := eventlog.New(sink, "instance-test")
	t.Cleanup(log.Close)
	h := newHarnessWithLogger(t, true, log)
	dev := &textEvDevice{revalDevice: &revalDevice{fakeDevice: h.device}}
	h.engine.dev = dev
	h.device.scriptCaptures(textFlowBuild(0, textVerifyTestBounds, "", true))
	start := h.startSession()
	ref := currentTree(t, h.engine).Root.Children[0].Ref
	dev.setSteps = []textSetStep{{result: exactText("old")}}
	dev.getSteps = []textGetStep{textVerifyRead("new")}
	autoSubmit := false
	result := h.actWith(t, "PtextVerifyFirstPoll", textFlowRequest(start.Observation.ID, ref, "new", &autoSubmit))
	requireTextVerifyExecuted(t, result)
	requireTextVerifyCalls(t, dev, 1, 0)
	const event = "engine.text.verify"
	events := waitForEvent(t, sink, event)
	matched := filterEngineEvents(parseEngineEvents(t, events), event)
	if len(matched) != 1 {
		t.Fatalf("want a single verify event: %v", matched)
	}
	ev := matched[0]
	want := map[string]any{
		"operation_id": "PtextVerifyFirstPoll",
		"mode":         "poll",
		"attempt":      1,
		"outcome":      "executed",
		"count":        1,
	}
	if !hasEventFields(ev, want) {
		t.Fatalf("verify event %v lacks expected fields %v", ev, want)
	}
	if _, hasMS := ev["ms"]; !hasMS {
		t.Fatalf("verify event %v lacks ms", ev)
	}
	t.Logf("verify event:%v, get=1", ev)
}

func TestTextVerifyAsyncSecondPollConfirmsNilFirst(t *testing.T) {
	h, dev, obsRef, ref := newTextVerifyHarness(t)
	dev.setSteps[0].result.Value = nil
	dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 1}}, textVerifyRead("new")}
	autoSubmit := false
	result := h.actWith(t, "PtextVerifySecondPoll", textFlowRequest(obsRef, ref, "new", &autoSubmit))
	requireTextVerifyExecuted(t, result)
	requireTextVerifyCalls(t, dev, 2, 0)
}

func TestTextVerifyAsyncThenAutoSubmitEnter(t *testing.T) {
	h, dev, obsRef, ref := newTextVerifyHarness(t)
	dev.getSteps = []textGetStep{textVerifyRead("new"), textVerifyRead("new")}
	trueValue := true
	result := h.actWith(t, "PtextVerifyEnter", textFlowRequest(obsRef, ref, "new", &trueValue))
	requireTextVerifyExecuted(t, result)
	requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
	requireTextVerifyCalls(t, dev, 2, 1)
}

func TestTextVerifyZeroCandidateRebinds(t *testing.T) {
	testTextVerifyZeroCandidateRebind(t, false)
}

func TestTextVerifyZeroCandidateRebindThenEnter(t *testing.T) {
	testTextVerifyZeroCandidateRebind(t, true)
}

func testTextVerifyZeroCandidateRebind(t *testing.T, autoSubmit bool) {
	t.Helper()
	h, dev, obsRef, ref := newTextVerifyHarness(t)
	grown := textVerifyTestBounds
	grown.Bottom += 60
	h.device.scriptCaptures(textFlowBuild(0, textVerifyTestBounds, "", true),
		textFlowBuild(0, grown, "new", true))
	dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 0}}, textVerifyRead("new")}
	reads, keys := 2, 0
	if autoSubmit {
		dev.getSteps = append(dev.getSteps, textVerifyRead("new"))
		reads, keys = 3, 1
	}
	result := h.actWith(t, "PtextVerifyRebind", textFlowRequest(obsRef, ref, "new", &autoSubmit))
	requireTextVerifyExecuted(t, result)
	requireTextVerifyCalls(t, dev, reads, keys)
	if autoSubmit {
		requireTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputExecuted)
	}
	targets := dev.recordedGetTextTargets()
	if targets[0].Bounds != textVerifyTestBounds {
		t.Fatalf("first get bounds = %+v, want %+v", targets[0].Bounds, textVerifyTestBounds)
	}
	for i, target := range targets[1:] {
		if target.Bounds != grown {
			t.Fatalf("get #%d bounds = %+v, want %+v", i+2, target.Bounds, grown)
		}
	}
}

func TestTextVerifyFormattedValueSettlesAsExecutedWithWarning(t *testing.T) {
	h, dev, obsRef, ref := newTextVerifyHarness(t)
	dev.setSteps[0].result = exactText("a b")
	dev.getSteps = []textGetStep{textVerifyRead("a b"), textVerifyRead("a b"), textVerifyRead("a b")}
	var setAt time.Time
	dev.setHook = func() { setAt = time.Now() }
	input := "a" + string(rune(10)) + "b"
	result := h.actWith(t, "PtextVerifyFormatted", textFlowRequest(obsRef, ref, input, nil))
	elapsed := time.Since(setAt)
	requireTextVerifyExecuted(t, result)
	if len(result.Warnings) != 1 {
		t.Fatalf("warnings = %+v, want one mismatch warning", result.Warnings)
	}
	w := result.Warnings[0]
	if w.Code != "text_readback_mismatch" || w.Stage != "verify" || w.Reason != "whitespace_normalized" ||
		w.ExpectedLen == nil || *w.ExpectedLen != 3 || w.ActualLen == nil || *w.ActualLen != 3 {
		t.Fatalf("warning = %+v", w)
	}
	requireTextVerifyCalls(t, dev, 3, 0)
	t.Logf("set callback to result: %s, get=3", elapsed)
}

func TestTextVerifyMultiCandidateSettlesAsUnavailableWarning(t *testing.T) {
	h, dev, obsRef, ref := newTextVerifyHarness(t)
	dev.setSteps[0].result = device.TextResult{
		CandidateCount: 1, Issued: true, Accepted: true, Receipt: device.DispatchTerminated,
	}
	dev.getSteps = []textGetStep{
		{result: device.TextResult{CandidateCount: 2}},
		{result: device.TextResult{CandidateCount: 2}},
		{result: device.TextResult{CandidateCount: 2}},
	}
	result := h.actWith(t, "PtextVerifyMulti", textFlowRequest(obsRef, ref, "new", nil))
	requireTextVerifyExecuted(t, result)
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_unavailable" ||
		result.Warnings[0].Stage != "verify" || result.Warnings[0].Reason != "readback_failed" ||
		result.Warnings[0].ExpectedLen != nil || result.Warnings[0].ActualLen != nil {
		t.Fatalf("warnings = %+v", result.Warnings)
	}
	requireTextVerifyCalls(t, dev, 3, 0)
}

// cancelOnVerifyWait triggers cancellation when the backoff subscribes to Done,
// so the test does not race a real timer against the first GetText call.
type cancelOnVerifyWait struct {
	context.Context
	cancel context.CancelFunc
}

func (c cancelOnVerifyWait) Done() <-chan struct{} {
	c.cancel()
	return c.Context.Done()
}

func TestTextVerifyStopDuringBackoff(t *testing.T) {
	h, dev, obsRef, ref := newTextVerifyHarness(t)
	dev.getSteps = []textGetStep{textVerifyRead("new")}
	var setAt time.Time
	dev.setHook = func() {
		h.engine.mu.Lock()
		defer h.engine.mu.Unlock()
		work := h.engine.work
		work.Ctx = cancelOnVerifyWait{Context: work.Ctx, cancel: work.Cancel}
		setAt = time.Now()
	}
	trueValue := true
	result := h.actWith(t, "PtextVerifyStop", textFlowRequest(obsRef, ref, "new", &trueValue))
	elapsed := time.Since(setAt)
	if result.Outcome != OutcomeUncertain || result.Error == nil || result.Error.Code != protocol.CodeStopped {
		t.Fatalf("outcome=%q error=%+v, want control_revoked/uncertain", result.Outcome, result.Error)
	}
	details := textDetailsOf(t, result)
	requireTextDetail(t, details, "stage", "verify")
	requireTextDetail(t, details, "reason", "authorization_revoked")
	requireTextDispatch(t, details, "not_attempted", "dispatched", "not_attempted")
	requireTextInput(t, result, protocol.TextInputUncertain, protocol.TextInputNotExecuted)
	requireTextVerifyCalls(t, dev, 0, 0)
	t.Logf("set callback to result: %s, get=0 key=0", elapsed)
}

func TestTextVerifyRebindNotUniqueSettlesExecutedWithStaleWarning(t *testing.T) {
	h, rec := newRevalHarness(t)
	dev := &textEvDevice{revalDevice: rec}
	h.engine.dev = dev
	original := func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		return revalCapture(display, revalRoot(display.ID, 1),
			revalEditText(1, 0, 1, display.ID, textVerifyTestBounds, "old", "", "", true)), nil
	}
	h.device.scriptCaptures(original)
	start := h.startSession()
	ref := currentTree(t, h.engine).Root.Children[0].Ref
	h.device.scriptCaptures(original, func(_ *fakeDevice, display device.Display) (device.Capture, error) {
		grown := textVerifyTestBounds
		grown.Bottom += 60
		other := device.Rect{Left: 100, Top: 500, Right: 900, Bottom: 600}
		return revalCapture(display, revalRoot(display.ID, 1, 2),
			revalEditText(1, 0, 1, display.ID, grown, "new", "", "", true),
			revalEditText(2, 0, 1, display.ID, other, "new", "", "", true)), nil
	})
	dev.setSteps = []textSetStep{{result: exactText("old")}}
	dev.getSteps = []textGetStep{{result: device.TextResult{CandidateCount: 0}}}
	autoSubmit := false
	result := h.actWith(t, "PtextVerifyAmbiguous", textFlowRequest(start.Observation.ID, ref, "new", &autoSubmit))
	requireTextVerifyExecuted(t, result)
	if len(result.Warnings) != 1 || result.Warnings[0].Code != "text_readback_unavailable" ||
		result.Warnings[0].Stage != "verify" || result.Warnings[0].Reason != "node_stale" {
		t.Fatalf("warnings = %+v", result.Warnings)
	}
	requireTextVerifyCalls(t, dev, 1, 0)
}

func TestTextVerifySyncFastPathKeepsZeroReads(t *testing.T) {
	h, dev, obsRef, ref := newTextVerifyHarness(t)
	dev.setSteps[0].result = exactText("new")
	autoSubmit := false
	result := h.actWith(t, "PtextVerifyDirect", textFlowRequest(obsRef, ref, "new", &autoSubmit))
	requireTextVerifyExecuted(t, result)
	requireTextVerifyCalls(t, dev, 0, 0)
}
