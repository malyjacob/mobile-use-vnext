package engine

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func regexWaitRequest(reference string, mutate func(*protocol.WaitForRequest)) *protocol.WaitForRequest {
	request := &protocol.WaitForRequest{
		Reference: reference, Target: &protocol.QueryTarget{Match: "regex"}, TimeoutSeconds: 10,
	}
	if mutate != nil {
		mutate(request)
	}
	return request
}

func TestWaitForRegexQueryHitReusesCandidateFrame(t *testing.T) {
	h, reference := waitForTestHarness(t)
	h.device.scriptCaptures(markerCapture("开始"), markerCapture("第 3 页"))
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = `第\s*\d+\s*页`
		}))
	if apiErr != nil {
		t.Fatalf("wait_for rejected: %v", apiErr)
	}
	if result.Error != nil {
		t.Fatalf("wait_for failed: %+v", result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerExists {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if result.Wait.Condition != "met" || result.Wait.ObservationID != result.Observation.ID || result.Wait.Matches == nil || len(result.Wait.Matches) != 1 {
		t.Fatalf("terminal summary = %+v", result.Wait)
	}
	if result.Observation == nil || result.Observation.ID == "" {
		t.Fatal("no observation published")
	}
	if calls := h.device.captureCount() - before; calls != 2 {
		t.Fatalf("capture calls = %d, want two poll frames and no verification read", calls)
	}
}

func TestWaitForRegexAbsentQuery(t *testing.T) {
	h, reference := waitForTestHarness(t)
	h.device.scriptCaptures(markerCapture("加载中"), markerCapture("完成"))
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text, request.Until = `加载(中|失败)`, "absent"
		}))
	if apiErr != nil {
		t.Fatalf("wait_for rejected: %v", apiErr)
	}
	if result.Error != nil {
		t.Fatalf("wait_for failed: %+v", result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerAbsent {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if result.Wait.Condition != "met" || result.Wait.ObservationID != result.Observation.ID || result.Wait.Matches == nil || len(result.Wait.Matches) != 0 {
		t.Fatalf("terminal summary = %+v", result.Wait)
	}
	if calls := h.device.captureCount() - before; calls != 2 {
		t.Fatalf("capture calls = %d, want the first frame to block the absence", calls)
	}
}

func TestWaitForRegexCaseInsensitiveDefault(t *testing.T) {
	h, reference := waitForTestHarness(t)
	h.device.scriptCaptures(markerCapture("Loading"))
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = "loading"
		}))
	if apiErr != nil || result.Error != nil {
		t.Fatalf("wait_for: %v / %+v", apiErr, result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerExists {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if calls := h.device.captureCount() - before; calls != 1 {
		t.Fatalf("capture calls = %d, want the first frame to hit", calls)
	}
}

func TestWaitForRegexInlineCaseSensitive(t *testing.T) {
	h, reference := waitForTestHarness(t)
	h.device.scriptCaptures(markerCapture("Loading"), markerCapture("loading"))
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = `(?-i)loading`
		}))
	if apiErr != nil || result.Error != nil {
		t.Fatalf("wait_for: %v / %+v", apiErr, result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerExists {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if calls := h.device.captureCount() - before; calls != 2 {
		t.Fatalf("capture calls = %d, want the override to skip the first frame", calls)
	}
}

func TestWaitForRegexPerFieldNoCrossField(t *testing.T) {
	h, reference := waitForTestHarness(t)
	splitFields := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		for index := range capture.Nodes {
			switch capture.Nodes[index].ClassName {
			case "android.widget.Button":
				capture.Nodes[index].Text = "第"
				capture.Nodes[index].TextSet = true
			case "android.widget.EditText":
				capture.Nodes[index].Text = "3 页"
				capture.Nodes[index].TextSet = true
			}
		}
		return capture, nil
	}
	h.device.scriptCaptures(splitFields, markerCapture("第 3 页"))
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = `第.*页`
		}))
	if apiErr != nil || result.Error != nil {
		t.Fatalf("wait_for: %v / %+v", apiErr, result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerExists {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if calls := h.device.captureCount() - before; calls != 2 {
		t.Fatalf("capture calls = %d, want the split fields to miss", calls)
	}
}

func TestWaitForRegexIgnoresResourceField(t *testing.T) {
	h, reference := waitForTestHarness(t)
	resourceStep := func(f *fakeDevice, display device.Display) (device.Capture, error) {
		capture, err := f.captureLocked(display)
		if err != nil {
			return capture, err
		}
		for index := range capture.Nodes {
			if capture.Nodes[index].ClassName == "android.widget.Button" {
				capture.Nodes[index].Text = ""
				capture.Nodes[index].TextSet = true
				capture.Nodes[index].ResourceID = "com.example:id/btn_ok"
				capture.Nodes[index].ResourceSet = true
			}
		}
		return capture, nil
	}
	before := h.device.captureCount()
	h.device.scriptCaptures(resourceStep, markerCapture("btn_ok"))
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = `btn_ok`
		}))
	if apiErr != nil || result.Error != nil {
		t.Fatalf("wait_for: %v / %+v", apiErr, result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerExists {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if h.device.captureCount() != before+2 {
		t.Fatal("matched a resource name")
	}
}

func TestWaitForRegexStableGate(t *testing.T) {
	h, reference := waitForTestHarness(t)
	h.device.scriptCaptures(markerCapture("完成"), markerCapture("完成"), markerCapture("完成"))
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = `完(成|结)`
			request.Stable = true
		}))
	if apiErr != nil || result.Error != nil {
		t.Fatalf("wait_for: %v / %+v", apiErr, result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerExists {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if calls := h.device.captureCount() - before; calls != 3 {
		t.Fatalf("capture calls = %d, want the three-frame stability gate", calls)
	}
	quality := result.Observation.Quality
	if quality == nil || quality.State != protocol.QualityStable ||
		quality.StopReason != protocol.QualityStopStable || quality.Samples != 3 {
		t.Fatalf("quality = %+v, want stable/stable/3", quality)
	}
}

func TestWaitForRegexFinalFrameMatched(t *testing.T) {
	h, reference := waitForTestHarness(t)
	h.engine.cfg.CaptureMaxAge = 10 * time.Second
	policy := fastWaitPolicy()
	policy.MinDwell = 2 * time.Second
	h.engine.cfg.Wait = policy
	var calls int
	h.device.scriptCaptures(func(f *fakeDevice, display device.Display) (device.Capture, error) {
		h.engine.mu.Lock()
		phase := ""
		if h.engine.work != nil {
			phase = h.engine.work.Phase
		}
		h.engine.mu.Unlock()
		if phase == "wait_for.tree" {
			return markerCapture("加载中")(f, display)
		}
		calls++
		if calls == 1 {
			return agedWaitCapture(5*time.Second, markerCapture("加载中"))(f, display)
		}
		return device.Capture{}, errors.New("read failed after the first frame")
	})
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		&protocol.WaitForRequest{
			Reference: reference, Until: "absent", Target: &protocol.QueryTarget{Text: `加载(中|失败)`, Match: "regex"}, TimeoutSeconds: 1,
		})
	if apiErr != nil || result.Error != nil {
		t.Fatalf("wait_for: %v / %+v", apiErr, result.Error)
	}
	if result.Wait == nil || result.Wait.Trigger != protocol.WaitTriggerTimeout {
		t.Fatalf("trigger = %+v", result.Wait)
	}
	if result.Wait.Condition != "unmet" || result.Wait.ObservationID != result.Observation.ID || result.Wait.Matches == nil || len(result.Wait.Matches) != 1 {
		t.Fatalf("terminal summary = %+v", result.Wait)
	}
}

func TestWaitForRegexInvalidPatternRejectedBeforeWork(t *testing.T) {
	h, reference := waitForTestHarness(t)
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = "查询("
		}))
	if apiErr != nil {
		t.Fatalf("wait_for rejected at the transport: %v", apiErr)
	}
	if result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest {
		t.Fatalf("error = %+v, want invalid_request", result.Error)
	}
	if result.Outcome != "" {
		t.Fatalf("admission rejection invented an outcome: %q", result.Outcome)
	}
	if calls := h.device.captureCount() - before; calls != 0 {
		t.Fatalf("capture calls = %d, want none before admission", calls)
	}
	h.engine.mu.Lock()
	work := h.engine.work
	h.engine.mu.Unlock()
	if work != nil {
		t.Fatalf("invalid regex took the work position: %+v", work)
	}
}

func TestWaitForRegexProgramTooLargeRejectedBeforeWork(t *testing.T) {
	h, reference := waitForTestHarness(t)
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		regexWaitRequest(reference, func(request *protocol.WaitForRequest) {
			request.Target.Text = `(?:abcdefghij){500}`
		}))
	if apiErr != nil {
		t.Fatalf("wait_for rejected at the transport: %v", apiErr)
	}
	if result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest {
		t.Fatalf("error = %+v, want invalid_request", result.Error)
	}
	if got := result.Error.Details["limit"]; got != protocol.MaxQueryRegexProgram {
		t.Fatalf("limit = %v, want %d", got, protocol.MaxQueryRegexProgram)
	}
	if calls := h.device.captureCount() - before; calls != 0 {
		t.Fatalf("capture calls = %d, want none before admission", calls)
	}
}

func TestWaitForRegexWithoutTextRejected(t *testing.T) {
	h, reference := waitForTestHarness(t)
	before := h.device.captureCount()
	result, apiErr := h.engine.WaitFor(t.Context(), "agent", "", regexWaitRequest(reference, nil))
	if apiErr != nil || result.Error == nil || result.Error.Code != protocol.CodeInvalidRequest || h.device.captureCount() != before {
		t.Fatalf("missing regex did not fail at admission: %+v %v", result, apiErr)
	}
}

func TestWaitForRegexDoesNotLogPattern(t *testing.T) {
	var buffer bytes.Buffer
	logger := eventlog.New(&buffer, "instance-test")
	h := newHarnessWithLogger(t, true, logger)
	h.engine.cfg.Wait = fastWaitPolicy()
	start := h.startSession()
	h.device.scriptCaptures(markerCapture("Loading"), markerCapture("Loading"))
	result, apiErr := h.engine.WaitFor(context.Background(), "agent", "",
		&protocol.WaitForRequest{
			Reference: start.Observation.ID, Target: &protocol.QueryTarget{Text: `Load(ing)?`, Match: "regex"}, TimeoutSeconds: 5,
		})
	if apiErr != nil || result.Error != nil {
		t.Fatalf("wait_for: %v / %+v", apiErr, result.Error)
	}
	logger.Close()
	recorded := buffer.String()
	if findEngineEvent(parseEngineEvents(t, recorded), "wait.done", map[string]any{"trigger": "exists"}) == nil {
		t.Fatalf("event log lacks the wait fact:\n%s", recorded)
	}
	if strings.Contains(recorded, "Load(") || strings.Contains(recorded, `Load(ing)?`) {
		t.Fatalf("event log carries the pattern:\n%s", recorded)
	}
}

// BenchmarkWaitRegexMatch measures one frame-wide regex scan over a synthetic
// public tree whose labels total roughly 128 KiB. The two sub-benchmarks keep
// the literal-prefix fast path separate from a pattern without a literal prefix,
// so the recorded cost is not mistaken for the worst-case bound.
func BenchmarkWaitRegexMatch(b *testing.B) {
	text := strings.Repeat("abcdefghij", 100)
	root := &protocol.Node{Label: []string{text}, Children: make([]*protocol.Node, 0, 128)}
	for range 128 {
		root.Children = append(root.Children, &protocol.Node{Role: protocol.RoleText, Label: []string{text}})
	}
	root.Role, root.Label = protocol.RoleRoot, nil
	compact := observation.ProjectCompactTree(&protocol.Tree{Root: root})
	cases := []struct {
		name    string
		pattern string
	}{
		{"literal-prefix", `(?i)第\s*\d+\s*页`},
		{"no-prefix", `(?i)\d+%`},
	}
	for _, testCase := range cases {
		b.Run(testCase.name, func(b *testing.B) {
			matcher, err := observation.CompileQuery(&protocol.QueryTarget{Text: testCase.pattern, Match: "regex"}, nil)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for range b.N {
				if matcher.Evaluate(compact).Total != 0 {
					b.Fatal("synthetic tree unexpectedly matched")
				}
			}
		})
	}
}
