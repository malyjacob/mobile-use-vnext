package engine

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// controlViewOf reads the control projection under the state lock without a
// synthetic heartbeat.
func controlViewOf(h *harness, now time.Time) protocol.ControlView {
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	return h.engine.controlViewLocked(now)
}

func requireLastWork(t *testing.T, view protocol.ControlView, kind, action, status string) *protocol.ControlLastWork {
	t.Helper()
	if view.LastWork == nil {
		t.Fatalf("last_work is nil, want kind=%s action=%s", kind, action)
	}
	if view.LastWork.Kind != kind || view.LastWork.Action != action || view.LastWork.Status != status {
		t.Fatalf("last_work = %+v, want kind=%s action=%s status=%s",
			view.LastWork, kind, action, status)
	}
	return view.LastWork
}

func TestExtractSafeNodeLabelProtectionAndValue(t *testing.T) {
	protected := true
	unprotected := false
	value := "  hunter2\nsecret  "
	hint := "搜索应用"
	tests := []struct {
		name string
		node *protocol.Node
		want string
	}{
		{"nil", nil, ""},
		{"context", &protocol.Node{Context: true, Label: []string{"秘密"}}, ""},
		{"protected short-circuits labels", &protocol.Node{Protected: &protected,
			Label: []string{"密码"}, Children: []*protocol.Node{{Role: protocol.RoleText, Label: []string{"子文本"}}}}, ""},
		{"input hint wins", &protocol.Node{Role: protocol.RoleInput, Hint: &hint,
			Label: []string{"正文"}, Value: &value, Protected: &unprotected}, "搜索应用"},
		{"input label equal to value is dropped", &protocol.Node{Role: protocol.RoleInput,
			Label: []string{"  hunter2\nsecret "}, Value: &value, Protected: &unprotected}, ""},
		{"input keeps distinct label", &protocol.Node{Role: protocol.RoleInput,
			Label: []string{"备注", "  hunter2\nsecret "}, Value: &value, Protected: &unprotected}, "备注"},
		{"labels folded", &protocol.Node{Role: protocol.RoleButton,
			Label: []string{"发送\n消息", "  现在 "}}, "发送 消息 现在"},
		{"hint fallback", &protocol.Node{Role: protocol.RoleButton, Hint: &hint}, "搜索应用"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := extractSafeNodeLabel(test.node); got != test.want {
				t.Fatalf("extractSafeNodeLabel = %q, want %q", got, test.want)
			}
		})
	}
}

func TestExtractSafeNodeLabelTruncates(t *testing.T) {
	long := strings.Repeat("长", protocol.MaxControlTargetRunes+6)
	got := extractSafeNodeLabel(&protocol.Node{Role: protocol.RoleButton, Label: []string{long}})
	if utf8.RuneCountInString(got) != protocol.MaxControlTargetRunes {
		t.Fatalf("clipped label runes = %d, want %d (%q)",
			utf8.RuneCountInString(got), protocol.MaxControlTargetRunes, got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("clipped label %q lacks the ellipsis", got)
	}
}

func TestControlSwipeDirection(t *testing.T) {
	tests := []struct {
		from, to protocol.Point
		want     string
	}{
		{protocol.Point{X: 500, Y: 1500}, protocol.Point{X: 500, Y: 500}, "up"},
		{protocol.Point{X: 500, Y: 500}, protocol.Point{X: 500, Y: 1500}, "down"},
		{protocol.Point{X: 900, Y: 800}, protocol.Point{X: 100, Y: 800}, "left"},
		{protocol.Point{X: 100, Y: 800}, protocol.Point{X: 900, Y: 800}, "right"},
		{protocol.Point{X: 500, Y: 500}, protocol.Point{X: 500, Y: 500}, ""},
	}
	for _, test := range tests {
		from, to := test.from, test.to
		if got := controlSwipeDirection(&from, &to); got != test.want {
			t.Fatalf("controlSwipeDirection(%+v,%+v) = %q, want %q", from, to, got, test.want)
		}
	}
}

// controlActionObservation builds the minimal public projection used by the
// pure activity builder tests.
func controlActionObservation() *observationState {
	root := &protocol.Node{
		Ref: "n1", Role: protocol.RoleRoot,
		Bounds: &protocol.Bounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400},
		Children: []*protocol.Node{
			{Ref: "n2", Role: protocol.RoleButton, Label: []string{"搜索"},
				Bounds: &protocol.Bounds{Left: 100, Top: 100, Right: 500, Bottom: 200}},
			{Ref: "n3", Role: protocol.RoleInput, Label: []string{"搜索框"},
				Bounds: &protocol.Bounds{Left: 100, Top: 300, Right: 900, Bottom: 400}},
		},
	}
	return &observationState{
		Screen: device.Display{ID: 12, Width: 1080, Height: 2400},
		Projection: &Projection{
			Tree:    &protocol.Tree{Root: root},
			Capture: &device.Capture{Display: device.Display{ID: 12}},
			Source:  map[string]int{"n1": 0, "n2": 1, "n3": 2},
		},
	}
}

func TestControlActActivityBranches(t *testing.T) {
	engine := &Engine{}
	obs := controlActionObservation()
	tapRefPlan := &tapPlan{targetRef: "n2"}
	if activity := engine.controlActActivity(obs, &protocol.Operation{
		Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n2"},
	}, nil, nil, tapRefPlan, nil); activity.Action != "tap" || activity.Target != "搜索" ||
		activity.TargetRole != string(protocol.RoleButton) {
		t.Fatalf("tap activity = %+v", activity)
	}
	if activity := engine.controlActActivity(obs, &protocol.Operation{
		Type: "long_press", Target: &protocol.Target{UseRef: true, Ref: "n2"},
	}, nil, nil, tapRefPlan, nil); activity.Action != "long_press" || activity.Target != "搜索" {
		t.Fatalf("long_press activity = %+v", activity)
	}
	auto := false
	textOp := &protocol.Operation{
		Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n3"}, Text: "六个字符值",
		AutoSubmit: auto, HasAutoSubmit: true,
	}
	if activity := engine.controlActActivity(obs, textOp, nil, nil,
		&tapPlan{targetRef: "n3"}, nil); activity.Action != "text" ||
		activity.TextLen == nil || *activity.TextLen != 5 ||
		activity.AutoSubmit == nil || *activity.AutoSubmit ||
		activity.SubmitTarget != "" {
		t.Fatalf("text activity = %+v", activity)
	}
	omittedTextOp := &protocol.Operation{
		Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n3"}, Text: "六个字符值",
	}
	if activity := engine.controlActActivity(obs, omittedTextOp, nil, nil,
		&tapPlan{targetRef: "n3"}, nil); activity.Action != "text" ||
		activity.TextLen == nil || *activity.TextLen != 5 ||
		activity.AutoSubmit == nil || *activity.AutoSubmit ||
		activity.SubmitTarget != "" {
		t.Fatalf("omitted auto_submit text activity = %+v", activity)
	}
	if activity := engine.controlActActivity(obs, &protocol.Operation{
		Type: "scroll", Direction: "down", Amount: "page",
	}, nil, &scrollPlan{direction: "down"}, nil, nil); activity.Action != "scroll" ||
		activity.Target != "" || activity.TargetRole != "" ||
		activity.Direction != "down" || activity.Amount != "page" {
		t.Fatalf("scroll activity = %+v", activity)
	}
	if activity := engine.controlActActivity(obs, &protocol.Operation{
		Type: "swipe",
		From: &protocol.Point{X: 500, Y: 1500},
		To:   &protocol.Point{X: 500, Y: 300},
	}, nil, nil, nil, nil); activity.Target != "" || activity.Direction != "up" {
		t.Fatalf("swipe activity = %+v", activity)
	}
	if activity := engine.controlActActivity(obs, &protocol.Operation{
		Type: "key", Key: "BACK",
	}, nil, nil, nil, nil); activity.Target != "" || activity.Key != "BACK" {
		t.Fatalf("key activity = %+v", activity)
	}
}

func TestControlActActivityCoordinateTarget(t *testing.T) {
	engine := &Engine{}
	obs := controlActionObservation()
	point := &pointCheck{x: 300, y: 150, state: pointUnique}
	activity := engine.controlActActivity(obs, &protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 300, Y: 150},
	}, point, nil, nil, nil)
	if activity.Target != "搜索" || activity.TargetRole != string(protocol.RoleButton) {
		t.Fatalf("coordinate activity = %+v", activity)
	}
	ambiguous := &pointCheck{x: 300, y: 150, state: pointSet}
	if activity := engine.controlActActivity(obs, &protocol.Operation{
		Type: "tap", Target: &protocol.Target{X: 300, Y: 150},
	}, ambiguous, nil, nil, nil); activity.Target != "" || activity.TargetRole != "" {
		t.Fatalf("ambiguous point activity = %+v", activity)
	}
}

func TestControlWaitActivity(t *testing.T) {
	tests := []struct {
		name   string
		req    protocol.WaitForRequest
		action string
		target string
	}{
		{"exists", protocol.WaitForRequest{Target: &protocol.QueryTarget{Text: "登录"}, TimeoutSeconds: 5}, "exists", ""},
		{"absent", protocol.WaitForRequest{Target: &protocol.QueryTarget{Text: "加载中"}, Until: "absent", TimeoutSeconds: 5}, "absent", ""},
		{"unique", protocol.WaitForRequest{Target: &protocol.QueryTarget{Role: "input"}, State: &protocol.QueryState{Value: new("私密")}, Until: "unique", TimeoutSeconds: 5}, "unique", ""},
		{"stable", protocol.WaitForRequest{Stable: true, TimeoutSeconds: 5}, "stable", ""},
		{"elapsed", protocol.WaitForRequest{TimeoutSeconds: 5}, "elapsed", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := test.req
			req.Image = true
			activity := controlWaitActivity(&req)
			if activity.Action != test.action || activity.Target != test.target {
				t.Fatalf("wait activity = %+v", activity)
			}
			if activity.TimeoutSec == nil || *activity.TimeoutSec != 5 ||
				activity.WithImage == nil || !*activity.WithImage {
				t.Fatalf("wait bounds = %+v", activity)
			}
		})
	}
	long := protocol.WaitForRequest{Target: &protocol.QueryTarget{Text: strings.Repeat("查", 30)}, TimeoutSeconds: 1}
	if activity := controlWaitActivity(&long); activity.Target != "" {
		t.Fatal("wait carried target text")
	}
}

func TestControlLabelFallbacksAndProtection(t *testing.T) {
	protected := true
	root := &protocol.Node{Ref: "n1", Role: protocol.RoleRoot,
		Children: []*protocol.Node{
			{Ref: "n2", Role: protocol.RoleGroup, Children: []*protocol.Node{
				{Ref: "n3", Role: protocol.RoleText, Label: []string{"子标签"}},
			}},
			{Ref: "n4", Role: protocol.RoleButton, Label: []string{"提交"}},
			{Ref: "n5", Role: protocol.RoleButton, Label: []string{"密码"}, Protected: &protected},
		}}
	obs := &observationState{Projection: &Projection{
		Tree:    &protocol.Tree{Root: root},
		Capture: &device.Capture{},
		Source:  map[string]int{"n1": 0, "n2": 1, "n3": 2, "n4": 3, "n5": 4},
	}}
	if label, role := controlLabelForRef(obs, "n2", nil); label != "子标签" ||
		role != string(protocol.RoleGroup) {
		t.Fatalf("child fallback = %q %q", label, role)
	}
	if label, _ := controlLabelForRef(obs, "n5", nil); label != "" {
		t.Fatalf("protected ref label = %q, want empty", label)
	}
	engine := &Engine{}
	submit := &textSubmitPlan{ref: "n4", tap: &tapPlan{targetRef: "n4"}}
	if got := engine.controlSubmitTarget(obs, submit); got != "提交" {
		t.Fatalf("submit target = %q", got)
	}
	submit.tap.delegateRaw = &device.RawNode{HasPassword: true, Password: true}
	if got := engine.controlSubmitTarget(obs, submit); got != "" {
		t.Fatalf("password delegate submit target = %q, want empty", got)
	}
	submit.tap.delegateRaw = nil
	root.Children[1].Label = []string{strings.Repeat("长", 30)}
	long := engine.controlSubmitTarget(obs, submit)
	if utf8.RuneCountInString(long) != protocol.MaxControlSubmitTargetRunes ||
		!strings.HasSuffix(long, "…") {
		t.Fatalf("submit target clipping = %q", long)
	}
}

func TestControlLastWorkStatusOrder(t *testing.T) {
	tests := []struct {
		name string
		op   *operationState
		code string
		want string
	}{
		{"partial before stopped", &operationState{Kind: WorkAct, Outcome: OutcomePartial, Phase: "work_deadline"}, protocol.CodeStopped, "partial"},
		{"uncertain before executed_revoked", &operationState{Kind: WorkAct, Outcome: OutcomeUncertain, Phase: "executed_revoked"}, "", "uncertain"},
		{"shell cancelled before executed", &operationState{Kind: WorkShell, Outcome: OutcomeExecuted,
			Activity: controlActivity{ShellTermination: terminationCancelled}, Phase: "finished"}, "", "cancelled"},
		{"executed wins over revoked phase", &operationState{Kind: WorkAct, Outcome: OutcomeExecuted, Phase: "executed_revoked"}, "", "succeeded"},
		{"stopped code", &operationState{Kind: WorkAct, Outcome: OutcomeNotExecuted, Phase: "dispatch"}, protocol.CodeStopped, "cancelled"},
		{"cancelled phase", &operationState{Kind: WorkSnap, Phase: "cancelled"}, "", "cancelled"},
		{"query cancelled", &operationState{Kind: appTool, AppKind: protocol.AppKindFind, Phase: "query_cancelled"}, "", "cancelled"},
		{"no-outcome finished", &operationState{Kind: WorkObserve, Phase: "finished"}, "", "succeeded"},
		{"failed query", &operationState{Kind: appTool, AppKind: protocol.AppKindFind, Phase: "read", Outcome: ""},
			protocol.CodeDeviceUnavailable, "failed"},
		{"not executed", &operationState{Kind: WorkAct, Outcome: OutcomeNotExecuted, Phase: "admission"}, protocol.CodeInvalidRequest, "failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := controlLastWorkStatus(test.op, test.code); got != test.want {
				t.Fatalf("status = %q, want %q", got, test.want)
			}
		})
	}
}

func TestControlLastWorkDetail(t *testing.T) {
	tests := []struct {
		name string
		op   *operationState
		code string
		want string
	}{
		{"scroll observed", &operationState{Kind: WorkAct, ActAction: "scroll",
			Effect: &protocol.Effect{State: protocol.EffectObserved}}, "", "effect_observed"},
		{"scroll not observed", &operationState{Kind: WorkAct, ActAction: "scroll",
			Effect: &protocol.Effect{State: protocol.EffectNotObserved}}, "", "effect_not_observed"},
		{"scroll unknown", &operationState{Kind: WorkAct, ActAction: "scroll"}, "", "effect_unknown"},
		{"scroll revoked without effect", &operationState{Kind: WorkAct, ActAction: "scroll",
			Effect: &protocol.Effect{State: protocol.EffectUnknown}}, protocol.CodeStopped, "effect_unknown"},
		{"wait capture failed", &operationState{Kind: WorkWaitFor, Phase: "failed", Wait: &protocol.WaitResult{Trigger: protocol.WaitTriggerElapsed}}, protocol.CodeStaleScreen, protocol.CodeStaleScreen},
		{"wait revoked after trigger", &operationState{Kind: WorkWaitFor, Phase: "revoked", Wait: &protocol.WaitResult{Trigger: protocol.WaitTriggerExists}}, protocol.CodeStopped, protocol.CodeStopped},
		{"wait cancelled", &operationState{Kind: WorkWaitFor, Phase: "cancelled", Wait: &protocol.WaitResult{Trigger: protocol.WaitTriggerAbsent}}, "", ""},
		{"wait stable", &operationState{Kind: WorkWaitFor, Phase: "finished",
			Wait: &protocol.WaitResult{Trigger: protocol.WaitTriggerStable}}, "", "wait_stable"},
		{"wait timeout", &operationState{Kind: WorkWaitFor, Phase: "finished",
			Wait: &protocol.WaitResult{Trigger: protocol.WaitTriggerTimeout}}, "", "wait_timeout"},
		{"wait matched", &operationState{Kind: WorkWaitFor, Phase: "finished",
			Wait: &protocol.WaitResult{Trigger: protocol.WaitTriggerExists}}, "", "wait_matched"},
		{"shell exited", &operationState{Kind: WorkShell,
			Activity: controlActivity{ShellTermination: terminationExited}}, "", "shell_exited"},
		{"shell timeout", &operationState{Kind: WorkShell,
			Activity: controlActivity{ShellTermination: terminationTimeout}}, "", "shell_timeout"},
		{"shell cancelled", &operationState{Kind: WorkShell,
			Activity: controlActivity{ShellTermination: terminationCancelled}}, "", "shell_cancelled"},
		{"shell not started", &operationState{Kind: WorkShell,
			Activity: controlActivity{ShellTermination: terminationNotStarted}}, "", "shell_not_started"},
		{"shell unknown", &operationState{Kind: WorkShell,
			Activity: controlActivity{ShellTermination: terminationUnknown}}, "", "shell_unknown"},
		{"error code", &operationState{Kind: WorkAct}, protocol.CodeAppNotFound, "app_not_found"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := controlLastWorkDetail(test.op, test.code); got != test.want {
				t.Fatalf("detail = %q, want %q", got, test.want)
			}
		})
	}
}

func TestControlActivityRevisionValueSemantics(t *testing.T) {
	h := newHarness(t)
	h.engine.mu.Lock()
	h.engine.work = &workState{
		OperationID: "P1", Kind: WorkAct, Phase: "act.revalidate",
		Activity: controlActivity{Action: "text", TextLen: controlInt(0),
			AutoSubmit: controlBool(false)},
	}
	first := h.engine.controlViewLocked(time.Now())
	h.engine.work.Activity = controlActivity{Action: "text", TextLen: controlInt(0),
		AutoSubmit: controlBool(false)}
	second := h.engine.controlViewLocked(time.Now())
	h.engine.work.Activity.TextLen = controlInt(1)
	third := h.engine.controlViewLocked(time.Now())
	h.engine.work = nil
	h.engine.mu.Unlock()
	if second.Revision != first.Revision {
		t.Fatalf("same-value pointers changed revision: %d -> %d", first.Revision, second.Revision)
	}
	if third.Revision != first.Revision+1 {
		t.Fatalf("changed text_len revision = %d, want %d", third.Revision, first.Revision+1)
	}
}

func TestRecordSessionLastWorkGuards(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	h.engine.mu.Lock()
	session := h.engine.session
	origin := session.Origin
	baseline := session.LastWork
	if baseline == nil || baseline.Kind != WorkStart {
		h.engine.mu.Unlock()
		t.Fatalf("start did not record last_work: %+v", baseline)
	}

	// A second failed start never overwrites the running session summary.
	failedStart := &operationState{ID: "Pstart2", Kind: WorkStart, State: OperationFinished,
		SessionOrigin: origin, Phase: "admission"}
	h.engine.recordSessionLastWorkLocked(failedStart, protocol.CodeSessionExists, time.Now())
	if session.LastWork != baseline {
		h.engine.mu.Unlock()
		t.Fatalf("failed start overwrote last_work: %+v", session.LastWork)
	}

	// Busy rejections never reach the summary.
	busy := &operationState{ID: "Pbusy", Kind: WorkAct, State: OperationFinished,
		SessionOrigin: origin, Phase: "admission"}
	h.engine.recordSessionLastWorkLocked(busy, protocol.CodeDeviceBusy, time.Now())
	if session.LastWork != baseline {
		h.engine.mu.Unlock()
		t.Fatalf("device_busy overwrote last_work: %+v", session.LastWork)
	}

	// Non-work tools never reach the summary.
	keepalive := &operationState{ID: "Pkeep", Kind: "keepalive", State: OperationFinished,
		SessionOrigin: origin, Phase: "finished"}
	h.engine.recordSessionLastWorkLocked(keepalive, "", time.Now())
	if session.LastWork != baseline {
		h.engine.mu.Unlock()
		t.Fatalf("keepalive overwrote last_work: %+v", session.LastWork)
	}

	// A late static rejection after SessionEnded cannot overwrite the summary.
	session.State = SessionEnded
	late := &operationState{ID: "Plate", Kind: WorkAct, State: OperationFinished,
		SessionOrigin: origin, Phase: "admission"}
	h.engine.recordSessionLastWorkLocked(late, protocol.CodeSessionEnded, time.Now())
	if session.LastWork != baseline {
		h.engine.mu.Unlock()
		t.Fatalf("late rejection overwrote ended session last_work: %+v", session.LastWork)
	}
	entered := &operationState{ID: "Pentered", Kind: WorkAct, State: OperationFinished,
		SessionOrigin: origin, Phase: "work_deadline", EnteredWork: true,
		Outcome: OutcomeNotExecuted, Activity: controlActivity{Action: "tap"}}
	h.engine.recordSessionLastWorkLocked(entered, protocol.CodeStopped, time.Now())
	if session.LastWork == baseline || session.LastWork.OperationID != "Pentered" ||
		session.LastWork.Status != "cancelled" {
		h.engine.mu.Unlock()
		t.Fatalf("entered work was not recorded after end: %+v", session.LastWork)
	}
	h.engine.mu.Unlock()

	// The find branch needs an active session, including the cache-hit path.
	h.engine.mu.Lock()
	session.State = SessionStarting
	find := &operationState{ID: "Pfind", Kind: appTool, AppKind: protocol.AppKindFind,
		State: OperationFinished, Phase: "finished"}
	before := session.LastWork
	h.engine.recordSessionLastWorkLocked(find, "", time.Now())
	if session.LastWork != before {
		h.engine.mu.Unlock()
		t.Fatalf("find while starting wrote last_work: %+v", session.LastWork)
	}
	session.State = SessionActive
	h.engine.recordSessionLastWorkLocked(find, "", time.Now())
	if session.LastWork == nil || session.LastWork.OperationID != "Pfind" {
		h.engine.mu.Unlock()
		t.Fatalf("active find cache hit was not recorded: %+v", session.LastWork)
	}
	h.engine.mu.Unlock()
}

func TestControlLastWorkFastTapVisibleImmediately(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("button not found")
	}
	result := h.actWith(t, "Ptap", h.tapRefRequest(t, start.Observation.ID, button.Ref))
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("tap outcome = %s error=%+v", result.Outcome, result.Error)
	}
	// The action finishes in milliseconds; the very next heartbeat must still
	// carry it as last_work instead of returning an empty work slot.
	response, apiErr := h.engine.SyncApp(context.Background(), &protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: h.appInstance,
		AppVersion: "test", SelectedMode: "virtual", ModeGeneration: h.modeGen,
		ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true,
		PrimaryDisplay: &protocol.AppDisplay{DisplayID: 0, Width: 1080, Height: 2400,
			Density: 420, Rotation: 0, Generation: h.modeGen},
	})
	if apiErr != nil {
		t.Fatalf("sync: %v", apiErr)
	}
	last := requireLastWork(t, response.Control, "act", "tap", "succeeded")
	if last.Target != "OK" || last.TargetRole != protocol.RoleButton {
		t.Fatalf("tap last_work = %+v", last)
	}
	if last.Phase != "finished" || last.FinishedAt == "" {
		t.Fatalf("tap last_work phase/finished_at = %+v", last)
	}
}

func TestControlLastWorkTextPrivacy(t *testing.T) {
	const secret = "hunter2-secret"
	h := newHarness(t)
	obsBounds := device.Rect{Left: 100, Top: 1800, Right: 980, Bottom: 1900}
	build := func(text string, focused bool) captureStep {
		return func(_ *fakeDevice, display device.Display) (device.Capture, error) {
			root := revalRoot(display.ID, 1)
			input := revalEditText(1, 0, 1, display.ID, obsBounds, text, "私密备注", "", focused)
			return revalCapture(display, root, input), nil
		}
	}
	h.device.scriptCaptures(build("", false))
	start := h.startSession()
	inputNode := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "私密备注")
	h.device.scriptCaptures(build("", false), build("", true), build(secret, true))
	result, apiErr := h.engine.Act(context.Background(), "agent", "Ptext", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{
			Type: "text", Target: &protocol.Target{UseRef: true, Ref: inputNode.Ref},
			Text: secret, AutoSubmit: false, HasAutoSubmit: true,
		},
	})
	if apiErr != nil || result.Outcome != OutcomeExecuted {
		t.Fatalf("text act: err=%+v outcome=%s error=%+v", apiErr, result.Outcome, result.Error)
	}
	view := controlViewOf(h, time.Now())
	last := requireLastWork(t, view, "act", "text", "succeeded")
	if last.Target != "私密备注" {
		t.Fatalf("text target = %q, want the safe description", last.Target)
	}
	if last.TextLen == nil || *last.TextLen != len([]rune(secret)) {
		t.Fatalf("text_len = %v, want %d", last.TextLen, len([]rune(secret)))
	}
	if last.AutoSubmit == nil || *last.AutoSubmit {
		t.Fatalf("auto_submit = %v, want explicit false", last.AutoSubmit)
	}
	response, apiErr := h.engine.SyncApp(context.Background(), &protocol.AppSyncRequest{
		ContractVersion: protocol.ContractVersion, AppInstanceID: h.appInstance,
		AppVersion: "test", SelectedMode: "virtual", ModeGeneration: h.modeGen,
		ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true,
		PrimaryDisplay: &protocol.AppDisplay{DisplayID: 0, Width: 1080, Height: 2400,
			Density: 420, Rotation: 0, Generation: h.modeGen},
	})
	if apiErr != nil {
		t.Fatalf("sync: %v", apiErr)
	}
	encoded, err := protocol.JSON(response.Control)
	if err != nil {
		t.Fatalf("encode control: %v", err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Fatalf("control projection leaked the text payload: %s", encoded)
	}
}

func TestControlLastWorkAppFindCacheHit(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	h.device.appEntries = []device.AppEntry{{Name: "设置", Package: "com.android.settings"}}
	first, apiErr := h.engine.App(context.Background(), "agent", "Pfind1",
		appFindRequest("设置", true))
	if apiErr != nil || first.App == nil || len(first.App.Items) != 1 {
		t.Fatalf("first find: err=%+v app=%+v", apiErr, first.App)
	}
	view := controlViewOf(h, time.Now())
	if view.LastWork == nil || view.LastWork.Kind != "app" ||
		view.LastWork.Action != "" || view.LastWork.Target != "设置" ||
		view.LastWork.Status != "succeeded" {
		t.Fatalf("find last_work = %+v", view.LastWork)
	}
	// The TTL cache hit takes no work slot but must still refresh last_work.
	second, apiErr := h.engine.App(context.Background(), "agent", "Pfind2",
		appFindRequest("设置", true))
	if apiErr != nil || second.OperationID != "Pfind2" {
		t.Fatalf("second find: err=%+v result=%+v", apiErr, second)
	}
	view = controlViewOf(h, time.Now())
	if view.LastWork == nil || view.LastWork.OperationID != "Pfind2" {
		t.Fatalf("cache-hit last_work = %+v", view.LastWork)
	}
}

func TestControlLastWorkFailedStartDoesNotOverwrite(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	view := controlViewOf(h, time.Now())
	baseline := view.LastWork
	if baseline == nil || baseline.Kind != WorkStart {
		t.Fatalf("start last_work = %+v", baseline)
	}
	result, apiErr := h.engine.Start(context.Background(), "agent", "Pstart2")
	if apiErr != nil || result.Error == nil || result.Error.Code != protocol.CodeSessionExists {
		t.Fatalf("second start: err=%+v result=%+v", apiErr, result)
	}
	view = controlViewOf(h, time.Now())
	if view.LastWork == nil || view.LastWork.OperationID != baseline.OperationID {
		t.Fatalf("failed start overwrote last_work: %+v", view.LastWork)
	}
}

func TestControlLastWorkEndedLateRejection(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	button := findRole(currentTree(t, h.engine).Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("button not found")
	}
	h.actWith(t, "Ptap", h.tapRefRequest(t, start.Observation.ID, button.Ref))
	view := controlViewOf(h, time.Now())
	if view.LastWork == nil || view.LastWork.Action != "tap" {
		t.Fatalf("tap last_work = %+v", view.LastWork)
	}
	// Freeze the session state only: the record guard must reject a late static
	// rejection that never entered the work slot.
	h.engine.mu.Lock()
	h.engine.session.State = SessionEnded
	h.engine.mu.Unlock()
	late, apiErr := h.engine.Act(context.Background(), "agent", "Plate", &protocol.ActRequest{
		Reference: start.Observation.ID,
		Operation: protocol.Operation{Type: "tap",
			Target: &protocol.Target{UseRef: true, Ref: button.Ref}},
	})
	if apiErr != nil || late.Error == nil {
		t.Fatalf("late act: err=%+v result=%+v", apiErr, late)
	}
	view = controlViewOf(h, time.Now())
	if view.LastWork == nil || view.LastWork.Action != "tap" ||
		view.LastWork.OperationID != "Ptap" {
		t.Fatalf("late rejection overwrote last_work: %+v", view.LastWork)
	}
}

func TestControlLastWorkClearedWithoutSession(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	h.engine.mu.Lock()
	h.engine.session.State = SessionEnded
	h.engine.cleanup = &cleanupState{State: protocol.CleanupComplete}
	h.engine.lastSession = h.engine.session
	h.engine.session = nil
	h.engine.mu.Unlock()
	view := controlViewOf(h, time.Now())
	if view.Session != nil {
		t.Fatalf("view session = %+v, want nil", view.Session)
	}
	if view.LastWork != nil {
		t.Fatalf("last_work = %+v, want nil without a session", view.LastWork)
	}
}

func TestControlLastWorkRevisionValueSemantics(t *testing.T) {
	h := newHarness(t)
	h.engine.mu.Lock()
	h.engine.session = &sessionState{Origin: "P1", Agent: "agent", Mode: "virtual",
		State: SessionActive, StartedAt: time.Now(), ExpiresAt: time.Now().Add(time.Minute)}
	h.engine.session.LastWork = &controlLastWork{
		OperationID: "P2", Kind: WorkAct, Phase: "finished", Activity: controlActivity{
			Action: "text", TextLen: controlInt(0), AutoSubmit: controlBool(false)},
		Status: "succeeded", FinishedAt: time.Now(),
	}
	first := h.engine.controlViewLocked(time.Now())
	h.engine.session.LastWork = &controlLastWork{
		OperationID: "P2", Kind: WorkAct, Phase: "finished", Activity: controlActivity{
			Action: "text", TextLen: controlInt(0), AutoSubmit: controlBool(false)},
		Status: "succeeded", FinishedAt: h.engine.session.LastWork.FinishedAt,
	}
	second := h.engine.controlViewLocked(time.Now())
	h.engine.session.LastWork.Activity.Target = "搜索框"
	third := h.engine.controlViewLocked(time.Now())
	h.engine.session = nil
	h.engine.mu.Unlock()
	if second.Revision != first.Revision {
		t.Fatalf("same-value last_work pointers changed revision: %d -> %d",
			first.Revision, second.Revision)
	}
	if third.Revision != first.Revision+1 {
		t.Fatalf("changed last_work target revision = %d, want %d",
			third.Revision, first.Revision+1)
	}
}

func TestControlLastWorkShellAndWait(t *testing.T) {
	h := newHarness(t)
	first := h.startSession()
	h.device.setShellDone(exitedDone(0, 6, false))
	h.device.shell.mu.Lock()
	h.device.shell.output = []byte("hello\n")
	h.device.shell.mu.Unlock()
	shellResult, apiErr := h.engine.Shell(context.Background(), "agent", "Psh",
		shellRequestFor(&protocol.Observation{ID: first.Observation.ID}, "echo hello"))
	if apiErr != nil || shellResult.Outcome != OutcomeExecuted {
		t.Fatalf("shell: err=%+v result=%+v", apiErr, shellResult)
	}
	view := controlViewOf(h, time.Now())
	last := requireLastWork(t, view, "shell", "shell", "succeeded")
	if last.Detail != "shell_exited" || last.ExitCode == nil || *last.ExitCode != 0 {
		t.Fatalf("shell last_work = %+v", last)
	}
	if last.CommandLen == nil || *last.CommandLen != len([]rune("echo hello")) {
		t.Fatalf("shell command_len = %v", last.CommandLen)
	}
	if strings.Contains(mustJSON(t, view), "echo hello") {
		t.Fatalf("control projection leaked the command text")
	}

	waitResult, apiErr := h.engine.WaitFor(context.Background(), "agent", "Pwait",
		&protocol.WaitForRequest{Reference: h.currentObservationID(), TimeoutSeconds: 1})
	if apiErr != nil || waitResult.Observation == nil {
		t.Fatalf("wait_for: err=%+v result=%+v", apiErr, waitResult)
	}
	view = controlViewOf(h, time.Now())
	waitLast := requireLastWork(t, view, "wait_for", "elapsed", "succeeded")
	if waitLast.Detail != "wait_elapsed" || waitLast.TimeoutSec == nil ||
		*waitLast.TimeoutSec != 1 {
		t.Fatalf("wait last_work = %+v", waitLast)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := protocol.JSON(value)
	if err != nil {
		t.Fatalf("encode projection: %v", err)
	}
	return string(encoded)
}

func TestResolveControlAppTargetUsesCacheOnly(t *testing.T) {
	h := newHarness(t)
	h.engine.mu.Lock()
	h.engine.app.InstanceID = h.appInstance
	h.engine.appsCache = &appListCache{
		appInstance: h.appInstance,
		entries: []device.AppEntry{
			{Name: " 微信 ", Package: "com.tencent.mm"},
			{Name: strings.Repeat("长", 30), Package: "com.example.long"},
		},
	}
	wechat := h.engine.resolveControlAppTargetLocked("com.tencent.mm")
	long := h.engine.resolveControlAppTargetLocked("com.example.long")
	missing := h.engine.resolveControlAppTargetLocked("com.example.missing")
	calls := h.device.appCalls
	h.engine.mu.Unlock()
	if wechat != "微信" || utf8.RuneCountInString(long) != protocol.MaxControlTargetRunes ||
		missing != "com.example.missing" {
		t.Fatalf("app targets = %q %q %q", wechat, long, missing)
	}
	if calls != h.device.appCalls {
		t.Fatalf("app cache resolution performed device I/O")
	}
}
