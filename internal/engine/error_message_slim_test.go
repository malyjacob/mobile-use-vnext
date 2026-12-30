package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Controlled error.message templates from the MCP context slimming proposal
// §4.3. Markdown backticks from the proposal table are not part of the Go
// strings: the identifiers are written bare.
const (
	slimMsgEndBorrowed = "会话仍活动，仍有主屏借入任务未归还；请用最新 ready O 逐个 app.handoff 归还 details.task_ids 后重试 end；仅在用户明确授权移除全部借入任务时才传 allow_borrowed=true"

	slimMsgQueueFull    = "只读排队已满（最多 6 项，本项未入队，无 blocking_operation_id）；请待在途工作完成后重试"
	slimMsgQueueTimeout = "只读排队等待 45 秒超时（无 blocking_operation_id）；请查 status 或 diagnose.schedule 后重试"
	slimMsgQueueBusy    = "设备读取队列繁忙"

	slimMsgTextTargetFocusUnconfirmed = "聚焦点击已派发但未确认焦点，未写入文字；若已返回新 ready O 请直接读新页，否则按 recovery 核验现场"
	slimMsgActionFocusUnconfirmed     = "聚焦点击已派发但结果超时未确认，未写入文字；请查 status(P) 或按 recovery 核验现场，勿盲目重写"

	slimMsgTextWriteRejected     = "目标控件拒绝了文本写入，结果无法确认；若已返回新 ready O 请先核对现场，勿盲目重复写入，必要时改用按键等受控方式"
	slimMsgTextSubmitNotExecuted = "文字已写入、提交未执行（提交目标或上下文未确认）；若已返回新 O 请先读新页（否则按 recovery 刷新）核对全文与按钮，仅确认未提交且授权仍在时单独补交，勿重写文字"

	slimMsgSnapTargetChanged     = "截图目标已变化且未返回新 O；请先 observe 刷新并重新定位，勿沿用旧 ref 或用普通截图代替定位"
	slimMsgSnapForegroundChanged = "截图目标的前台或任务已变化且未返回新 O；请先 observe 辨认当前窗口与弹窗，勿跨任务沿用旧目标"

	slimSuffixStaleScreen        = "；请先 observe 刷新页面并重新定位"
	slimSuffixTargetChanged      = "；请先读新 O 或按 recovery 重新定位"
	slimSuffixForegroundChanged  = "；若已返回新 O 请先读新页辨认弹窗或任务，否则 observe 刷新，勿跨窗追点"
	slimSuffixNoSafeCandidate    = "；请先 inspect、清除遮挡或滚动，勿直接用坐标硬穿遮挡"
	slimSuffixContentUnavailable = "；重新 observe 只能获取当前新屏，无法复原历史页面"

	slimMsgInspectionTooLarge = "所需内容超过补看预算；请改用 ref 或更窄的 target 缩小范围"

	slimMsgCloseBorrowed       = "目标包含借入窗口；默认不销毁会话借入的任务；仅在用户明确授权时才传 allow_borrowed=true"
	slimMsgKillPlaybackKnown   = "应用有前台服务或正在播放；需要显式允许才能中断；仅在用户明确授权时才传 allow_stop_playback=true"
	slimMsgKillPlaybackUnknown = "无法确认前台服务与播放状态，拒绝强停应用"
)

// requireControlledMessage asserts one controlled error.message verbatim and
// guards against backticks and fixture leaks.
func requireControlledMessage(t *testing.T, message, want string, forbidden ...string) {
	t.Helper()
	if message != want {
		t.Fatalf("error.message = %q, want %q", message, want)
	}
	if strings.Contains(message, "`") {
		t.Fatalf("error.message contains a markdown backtick: %q", message)
	}
	for _, value := range forbidden {
		if value != "" && strings.Contains(message, value) {
			t.Fatalf("error.message leaked fixture value %q: %q", value, message)
		}
	}
}

func requireSuffixOnce(t *testing.T, message, suffix string) {
	t.Helper()
	if !strings.HasSuffix(message, suffix) {
		t.Fatalf("error.message = %q, want suffix %q", message, suffix)
	}
	if count := strings.Count(message, suffix); count != 1 {
		t.Fatalf("error.message = %q, suffix %q appears %d times", message, suffix, count)
	}
}

func TestErrorMessageSlimConstructors(t *testing.T) {
	t.Run("queue_busy_reasons", func(t *testing.T) {
		for _, tc := range []struct {
			reason, want string
		}{
			{"queue_full", slimMsgQueueFull},
			{"queue_timeout", slimMsgQueueTimeout},
			{"PRIVACY_CANARY_REASON", slimMsgQueueBusy},
		} {
			apiErr := queueBusy(tc.reason)
			if apiErr == nil || apiErr.Code != protocol.CodeDeviceBusy || apiErr.HTTPStatus != 409 {
				t.Fatalf("queueBusy(%q) = %+v, want 409 device_busy", tc.reason, apiErr)
			}
			if apiErr.Details["reason"] != tc.reason {
				t.Fatalf("queueBusy(%q) reason = %#v", tc.reason, apiErr.Details)
			}
			requireControlledMessage(t, apiErr.Message, tc.want, "PRIVACY_CANARY_REASON")
		}
	})

	t.Run("target_changed_shared_constructor", func(t *testing.T) {
		if targetChangedMessage != "目标元素已变化，本次未派发" {
			t.Fatalf("targetChangedMessage = %q, want the preserved base literal", targetChangedMessage)
		}
		wantByReason := map[string]string{
			targetChangedReasonTargetMissing:      "目标在最新界面已不存在，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonTargetAmbiguous:    "最新界面存在多个匹配目标，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonLineageChanged:     "目标所在结构已变化，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonChildChanged:       "目标内部子元素已变化，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonCapabilityChanged:  "目标已不可执行该操作，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonScopeBlocked:       "目标在最新界面被遮挡，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonScrollScopeChanged: "滚动容器区域已变化，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonTrajectoryBlocked:  "最新界面无安全手势轨迹，本次未派发" + slimSuffixTargetChanged,
			targetChangedReasonPointChanged:       "目标点所在窗口或归属已变化，本次未派发" + slimSuffixTargetChanged,
		}
		for reason, want := range wantByReason {
			apiErr := targetChangedByReason(reason)
			if apiErr == nil || apiErr.Code != protocol.CodeTargetChanged || apiErr.HTTPStatus != 409 {
				t.Fatalf("targetChangedByReason(%q) = %+v", reason, apiErr)
			}
			if apiErr.Details["reason"] != reason || len(apiErr.Details) != 1 {
				t.Fatalf("targetChangedByReason(%q) details = %#v", reason, apiErr.Details)
			}
			requireControlledMessage(t, apiErr.Message, want, "PRIVACY_CANARY_TARGET", "com.example")
			requireSuffixOnce(t, apiErr.Message, slimSuffixTargetChanged)
		}
		defaultWant := targetChangedMessage + slimSuffixTargetChanged
		// A message that already ends with the suffix is never appended twice.
		once := targetChangedError(targetChangedReasonPointChanged, targetChangedMessage+slimSuffixTargetChanged)
		requireControlledMessage(t, once.Message, defaultWant)
		requireSuffixOnce(t, once.Message, slimSuffixTargetChanged)
		twice := targetChangedError(targetChangedReasonPointChanged, defaultWant)
		requireControlledMessage(t, twice.Message, defaultWant)
		requireSuffixOnce(t, twice.Message, slimSuffixTargetChanged)

		requireControlledMessage(t, tapTargetChangedReason(targetChangedReasonCapabilityChanged).Message,
			wantByReason[targetChangedReasonCapabilityChanged])

		submit := submitFrameDisabledError()
		if submit == nil || submit.Details["reason"] != submitFrameReasonDisabled {
			t.Fatalf("submitFrameDisabledError details = %#v", submit)
		}
		requireControlledMessage(t, submit.Message, defaultWant)
		requireSuffixOnce(t, submit.Message, slimSuffixTargetChanged)

		for _, tc := range []struct {
			name, reason string
			apiErr       *protocol.APIError
		}{
			{"gesture_point", targetChangedReasonPointChanged, gestureTargetChangedPoint()},
			{"gesture_trajectory", targetChangedReasonTrajectoryBlocked, gestureTargetChangedTrajectory()},
		} {
			if tc.apiErr == nil || tc.apiErr.Code != protocol.CodeTargetChanged ||
				tc.apiErr.Details["reason"] != tc.reason {
				t.Fatalf("%s = %+v", tc.name, tc.apiErr)
			}
			requireControlledMessage(t, tc.apiErr.Message, wantByReason[tc.reason])
			requireSuffixOnce(t, tc.apiErr.Message, slimSuffixTargetChanged)
		}
	})

	t.Run("snap_strict_constructors", func(t *testing.T) {
		changed := snapChanged()
		if changed == nil || changed.Code != protocol.CodeTargetChanged || changed.HTTPStatus != 409 {
			t.Fatalf("snapChanged = %+v", changed)
		}
		requireControlledMessage(t, changed.Message, slimMsgSnapTargetChanged, "PRIVACY_CANARY_TARGET", "iPhone")

		task42, task43 := 42, 43
		old := device.Foreground{State: device.ForegroundPresent,
			Package: "PRIVACY_CANARY_PACKAGE", TaskID: &task42}
		for _, tc := range []struct {
			name string
			live device.Foreground
		}{
			{"package", device.Foreground{State: device.ForegroundPresent,
				Package: "com.other", TaskID: &task42}},
			{"task", device.Foreground{State: device.ForegroundPresent,
				Package: "PRIVACY_CANARY_PACKAGE", TaskID: &task43}},
		} {
			err := snapForeground(old, tc.live)
			if err == nil || err.Code != protocol.CodeForegroundChanged || err.HTTPStatus != 409 {
				t.Fatalf("snapForeground %s = %+v", tc.name, err)
			}
			requireControlledMessage(t, err.Message, slimMsgSnapForegroundChanged,
				"PRIVACY_CANARY_PACKAGE", "com.other")
		}
		for _, tc := range []struct {
			name string
			live device.Foreground
		}{
			{"unknown", device.Foreground{State: device.ForegroundUnknown, Reason: "foreground_unreadable"}},
			{"missing_task", device.Foreground{State: device.ForegroundPresent,
				Package: "PRIVACY_CANARY_PACKAGE"}},
		} {
			err := snapForeground(old, tc.live)
			if err == nil || err.Code != protocol.CodeForegroundUnknown || err.HTTPStatus != 409 {
				t.Fatalf("snapForeground %s = %+v", tc.name, err)
			}
			requireControlledMessage(t, err.Message, "无法确认截图目标的前台归属", "PRIVACY_CANARY_PACKAGE")
		}
	})

	t.Run("stale_screen_constructors", func(t *testing.T) {
		gen := staleImageDisplay()
		if gen == nil || gen.Code != protocol.CodeStaleScreen || gen.HTTPStatus != 409 {
			t.Fatalf("staleImageDisplay = %+v", gen)
		}
		requireControlledMessage(t, gen.Message, "目标屏幕代次已变化"+slimSuffixStaleScreen,
			"PRIVACY_CANARY_DISPLAY")
		requireSuffixOnce(t, gen.Message, slimSuffixStaleScreen)

		_, identity := resolveCaptureDisplay(
			device.Display{ID: 12, Width: 1080, Height: 2400},
			device.DisplayEvidence{Conflict: true})
		if identity == nil || identity.Code != protocol.CodeStaleScreen || identity.HTTPStatus != 409 {
			t.Fatalf("resolveCaptureDisplay conflict = %+v", identity)
		}
		requireControlledMessage(t, identity.Message, "目标屏幕身份或几何已变化"+slimSuffixStaleScreen,
			"PRIVACY_CANARY_DISPLAY")
		requireSuffixOnce(t, identity.Message, slimSuffixStaleScreen)

		for _, tc := range []struct {
			name string
			err  *protocol.APIError
		}{
			{"act", actStaleScreen()},
			{"gesture", gestureStaleScreen()},
		} {
			if tc.err == nil || tc.err.Code != protocol.CodeStaleScreen || tc.err.HTTPStatus != 409 {
				t.Fatalf("%s stale screen = %+v", tc.name, tc.err)
			}
			requireControlledMessage(t, tc.err.Message,
				"目标屏幕身份或几何已变化，本次未派发"+slimSuffixStaleScreen, "PRIVACY_CANARY_DISPLAY")
			requireSuffixOnce(t, tc.err.Message, slimSuffixStaleScreen)
		}
	})

	t.Run("foreground_matches_constructors", func(t *testing.T) {
		task42, task43 := 42, 43
		observed := device.Foreground{State: device.ForegroundPresent,
			Package: "PRIVACY_CANARY_WINDOW", TaskID: &task42}
		window := foregroundMatches(observed, device.Foreground{State: device.ForegroundPresent,
			Package: "com.other.window", TaskID: &task42})
		if window == nil || window.Code != protocol.CodeForegroundChanged || window.HTTPStatus != 409 {
			t.Fatalf("foregroundMatches package = %+v", window)
		}
		requireControlledMessage(t, window.Message,
			"前台窗口已变化，本次未派发"+slimSuffixForegroundChanged,
			"PRIVACY_CANARY_WINDOW", "com.other.window")
		requireSuffixOnce(t, window.Message, slimSuffixForegroundChanged)

		task := foregroundMatches(observed, device.Foreground{State: device.ForegroundPresent,
			Package: "PRIVACY_CANARY_WINDOW", TaskID: &task43})
		if task == nil || task.Code != protocol.CodeForegroundChanged || task.HTTPStatus != 409 {
			t.Fatalf("foregroundMatches task = %+v", task)
		}
		requireControlledMessage(t, task.Message,
			"前台任务已变化，本次未派发"+slimSuffixForegroundChanged,
			"PRIVACY_CANARY_WINDOW")
		requireSuffixOnce(t, task.Message, slimSuffixForegroundChanged)

		none := foregroundMatches(device.Foreground{State: device.ForegroundNone}, observed)
		if none == nil || none.Code != protocol.CodeForegroundChanged {
			t.Fatalf("foregroundMatches none = %+v", none)
		}
		requireControlledMessage(t, none.Message,
			"前台窗口已变化，本次未派发"+slimSuffixForegroundChanged)

		unknown := foregroundMatches(
			device.Foreground{State: device.ForegroundUnknown, Reason: "foreground_unreadable"}, observed)
		if unknown == nil || unknown.Code != protocol.CodeForegroundUnknown || unknown.HTTPStatus != 409 {
			t.Fatalf("foregroundMatches unknown = %+v", unknown)
		}
		requireControlledMessage(t, unknown.Message, "无法确认目标窗口归属，本次未派发",
			"PRIVACY_CANARY_WINDOW")
	})

	t.Run("no_safe_point_and_trajectory_constructors", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			action protocol.Action
			prefix string
		}{
			{"tap", protocol.ActionTap, "无法在该节点作用域内生成可证明的点击落点"},
			{"long_press", protocol.ActionLongPress, "无法在该节点作用域内生成可证明的长按落点"},
		} {
			err := tapNoCandidateError(tc.action)
			if err == nil || err.Code != protocol.CodeNoSafePoint || err.HTTPStatus != 422 {
				t.Fatalf("tapNoCandidateError(%s) = %+v", tc.name, err)
			}
			if len(err.Details) != 0 {
				t.Fatalf("tapNoCandidateError(%s) details = %#v, want none", tc.name, err.Details)
			}
			requireControlledMessage(t, err.Message, tc.prefix+slimSuffixNoSafeCandidate,
				"PRIVACY_CANARY_NODE")
			requireSuffixOnce(t, err.Message, slimSuffixNoSafeCandidate)
		}

		colocated := newTapNoSafePointError(protocol.ActionTap, tapStaticScopeTarget,
			"PRIVACY_CANARY_NODE", "PRIVACY_CANARY_ANCESTOR", staticReasonColocatedAmbiguous)
		if colocated == nil || colocated.Code != protocol.CodeNoSafePoint || colocated.HTTPStatus != 422 {
			t.Fatalf("colocated no safe point = %+v", colocated)
		}
		if colocated.Details["reason"] != staticReasonColocatedAmbiguous ||
			colocated.Details["scope"] != tapStaticScopeTarget ||
			colocated.Details["scope_ref"] != "PRIVACY_CANARY_NODE" ||
			colocated.Details["ancestor_ref"] != "PRIVACY_CANARY_ANCESTOR" {
			t.Fatalf("colocated details = %#v", colocated.Details)
		}
		requireControlledMessage(t, colocated.Message,
			"目标位置存在多个可点击的共位候选，无法唯一确定落点"+slimSuffixNoSafeCandidate,
			"PRIVACY_CANARY_NODE", "PRIVACY_CANARY_ANCESTOR")
		requireSuffixOnce(t, colocated.Message, slimSuffixNoSafeCandidate)

		blocked := newTapNoSafePointError(protocol.ActionLongPress, tapStaticScopeAncestor,
			"PRIVACY_CANARY_NODE", "", tapStaticReasonBlocked)
		if blocked == nil || blocked.Code != protocol.CodeNoSafePoint || blocked.HTTPStatus != 422 {
			t.Fatalf("blocked no safe point = %+v", blocked)
		}
		if blocked.Details["reason"] != tapStaticReasonBlocked ||
			blocked.Details["scope"] != tapStaticScopeAncestor ||
			blocked.Details["scope_ref"] != "PRIVACY_CANARY_NODE" {
			t.Fatalf("blocked details = %#v", blocked.Details)
		}
		if _, present := blocked.Details["ancestor_ref"]; present {
			t.Fatalf("blocked details unexpectedly carry ancestor_ref: %#v", blocked.Details)
		}
		requireControlledMessage(t, blocked.Message,
			"未能从提升祖先的固定候选中证明长按落点：候选点均受阻塞"+slimSuffixNoSafeCandidate,
			"PRIVACY_CANARY_NODE")
		requireSuffixOnce(t, blocked.Message, slimSuffixNoSafeCandidate)

		for _, tc := range []struct {
			name, reason, scopeRef, prefix string
			wantScope                      string
		}{
			{"blocked", staticReasonTrajectoryBlocked, "PRIVACY_CANARY_NODE",
				"滚动容器没有可用的手势起点", tapStaticScopeTarget},
			{"travel", staticReasonInsufficientTravel, "",
				"滚动容器内没有可在屏幕内完成最小行程的起点", tapStaticScopePoint},
		} {
			err := newScrollNoSafeTrajectoryError(tc.reason, tc.scopeRef)
			if err == nil || err.Code != protocol.CodeNoSafeTrajectory || err.HTTPStatus != 422 {
				t.Fatalf("scroll no safe trajectory %s = %+v", tc.name, err)
			}
			if err.Details["reason"] != tc.reason || err.Details["scope"] != tc.wantScope {
				t.Fatalf("scroll %s details = %#v", tc.name, err.Details)
			}
			if tc.scopeRef != "" && err.Details["scope_ref"] != tc.scopeRef {
				t.Fatalf("scroll %s scope_ref = %#v", tc.name, err.Details)
			}
			requireControlledMessage(t, err.Message, tc.prefix+slimSuffixNoSafeCandidate,
				"PRIVACY_CANARY_NODE")
			requireSuffixOnce(t, err.Message, slimSuffixNoSafeCandidate)
		}

		gesture := gestureNoSafeTrajectory(staticReasonTrajectoryBlocked)
		if gesture == nil || gesture.Code != protocol.CodeNoSafeTrajectory || gesture.HTTPStatus != 422 {
			t.Fatalf("gestureNoSafeTrajectory = %+v", gesture)
		}
		if gesture.Details["reason"] != staticReasonTrajectoryBlocked ||
			gesture.Details["scope"] != tapStaticScopePoint {
			t.Fatalf("gestureNoSafeTrajectory details = %#v", gesture.Details)
		}
		requireControlledMessage(t, gesture.Message,
			"目标窗口内没有可证明的安全手势轨迹"+slimSuffixNoSafeCandidate,
			"PRIVACY_CANARY_NODE")
		requireSuffixOnce(t, gesture.Message, slimSuffixNoSafeCandidate)
	})

	t.Run("inspection_too_large_constructor", func(t *testing.T) {
		err := inspectionTooLarge(321)
		if err == nil || err.Code != protocol.CodeInspectionTooLarge || err.HTTPStatus != 409 {
			t.Fatalf("inspectionTooLarge = %+v", err)
		}
		if err.Details["limit"] != 321 {
			t.Fatalf("inspectionTooLarge details = %#v, want limit=321", err.Details)
		}
		requireControlledMessage(t, err.Message, slimMsgInspectionTooLarge, "PRIVACY_CANARY")
	})

	t.Run("same_code_other_branches_keep_existing_messages", func(t *testing.T) {
		uncertain := actionUncertain()
		if uncertain == nil || uncertain.Code != protocol.CodeActionUnknown ||
			uncertain.HTTPStatus != 504 || uncertain.Outcome != OutcomeUncertain {
			t.Fatalf("actionUncertain = %+v", uncertain)
		}
		requireControlledMessage(t, uncertain.Message, "输入已派发，但完成结果无法确认")
	})
}

func TestErrorMessageSlimTextDefaults(t *testing.T) {
	t.Run("partial_default_error", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PslimPartialDefault", true)
		work := freezeTextWork(op.ID, session, time.Now().Add(time.Minute), generationContextFor(h.engine))
		h.engine.mu.Lock()
		h.engine.work = work
		h.engine.mu.Unlock()
		t.Cleanup(func() {
			h.engine.mu.Lock()
			if h.engine.work == work {
				h.engine.work = nil
			}
			h.engine.mu.Unlock()
		})
		result := h.engine.finishPartialTerminal(work, op, nil, nil)
		if result == nil || result.Error == nil || result.Outcome != OutcomePartial ||
			result.Outcome != op.Outcome || result.Error.Code != protocol.CodeTextSubmitNotExecuted {
			t.Fatalf("partial default result = %+v", result)
		}
		requireControlledMessage(t, result.Error.Message, slimMsgTextSubmitNotExecuted,
			"PRIVACY_CANARY", "PslimPartialDefault", "agent")
		details := result.Error.Details
		if details["stage"] != textStageSubmit ||
			details["reason"] != textReasonSubmitTargetUnconfirmed {
			t.Fatalf("partial default details = %#v", details)
		}
		dispatch, ok := details["dispatch"].(map[string]any)
		if !ok || dispatch["focus"] != textDispatchNotAttempted ||
			dispatch["write"] != textDispatchNotAttempted ||
			dispatch["submit"] != textDispatchNotAttempted {
			t.Fatalf("partial default dispatch = %#v", details["dispatch"])
		}
	})

	t.Run("focus_unconfirmed_default_error", func(t *testing.T) {
		h := newHarness(t)
		h.startSession()
		op, session := newClaimedTextOperation(t, h, "PslimFocusDefault", false)
		op.TextStage.currentStage = textStageFocus
		op.TextStage.failureReason = textReasonFocusUnconfirmed
		work := freezeTextWork(op.ID, session, time.Now().Add(time.Minute), generationContextFor(h.engine))
		h.engine.mu.Lock()
		h.engine.work = work
		h.engine.mu.Unlock()
		t.Cleanup(func() {
			h.engine.mu.Lock()
			if h.engine.work == work {
				h.engine.work = nil
			}
			h.engine.mu.Unlock()
		})
		failure := h.engine.textError(op, 409, protocol.CodeTextTargetUnknown, slimMsgTextTargetFocusUnconfirmed, textStageFocus, textReasonFocusUnconfirmed, OutcomeUncertain, nil)
		result := h.engine.finishUncertainAct(work, op, nil, nil, time.Time{}, failure, false)
		if result == nil || result.Error == nil || result.Outcome != OutcomeUncertain ||
			result.Outcome != op.Outcome || result.Error.Code != protocol.CodeTextTargetUnknown {
			t.Fatalf("focus default result = %+v", result)
		}
		requireControlledMessage(t, result.Error.Message, slimMsgTextTargetFocusUnconfirmed,
			"PRIVACY_CANARY", "PslimFocusDefault", "agent")
		details := result.Error.Details
		if details["stage"] != textStageFocus ||
			details["reason"] != textReasonFocusUnconfirmed {
			t.Fatalf("focus default details = %#v", details)
		}
		dispatch, ok := details["dispatch"].(map[string]any)
		if !ok || dispatch["focus"] != textDispatchNotAttempted ||
			dispatch["write"] != textDispatchNotAttempted ||
			dispatch["submit"] != textDispatchNotAttempted {
			t.Fatalf("focus default dispatch = %#v", details["dispatch"])
		}
	})
}

func TestErrorMessageSlimCanaryFlows(t *testing.T) {
	const (
		canaryPage     = "PRIVACY_CANARY_PAGE"
		canaryText     = "PRIVACY_CANARY_TEXT"
		canaryActual   = "PRIVACY_CANARY_ACTUAL"
		canaryExpected = "PRIVACY_CANARY_EXPECTED"
		canaryWrite    = "PRIVACY_CANARY_WRITE"
	)

	t.Run("text_target_uncertain_focus_unconfirmed", func(t *testing.T) {
		setFocusPollDelays(t, time.Millisecond, time.Millisecond)
		h, _, obsRef, _ := newTwoTierHarness(t, twoTierPage(true, false, false, canaryPage))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(
			twoTierPage(true, false, false, canaryPage),
			failingCapture(),
		)
		result := h.actWith(t, "PslimCanaryFocusFailure",
			coordinateTextRequest(obsRef, 500, 350, canaryText))
		if result == nil || result.Outcome != OutcomeUncertain || result.Error == nil ||
			result.Error.Code != protocol.CodeTextTargetUnknown {
			t.Fatalf("focus failure result = %+v", result)
		}
		requireControlledMessage(t, result.Error.Message, slimMsgTextTargetFocusUnconfirmed,
			canaryPage, canaryText, "PslimCanaryFocusFailure", "agent")
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", "focus")
		requireTextDetail(t, details, "reason", "focus_unconfirmed")
		requireTextDispatch(t, details, "dispatched", "not_attempted", "not_attempted")
	})

	t.Run("action_uncertain_focus_unconfirmed", func(t *testing.T) {
		h, dev, obsRef, _ := newTwoTierHarness(t, twoTierPage(true, false, false, canaryPage))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, false, false, canaryPage))
		unknown := device.DispatchUnknown
		dev.tapReceipt = &unknown
		result := h.actWith(t, "PslimCanaryFocusUnknown",
			coordinateTextRequest(obsRef, 500, 350, canaryText))
		if result == nil || result.Outcome != OutcomeUncertain || result.Error == nil ||
			result.Error.Code != protocol.CodeActionUnknown {
			t.Fatalf("focus unknown result = %+v", result)
		}
		requireControlledMessage(t, result.Error.Message, slimMsgActionFocusUnconfirmed,
			canaryPage, canaryText, "PslimCanaryFocusUnknown", "agent")
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", "focus")
		requireTextDetail(t, details, "reason", "focus_unconfirmed")
		requireTextDispatch(t, details, "unknown", "not_attempted", "not_attempted")
	})

	t.Run("text_write_rejected_uncertain", func(t *testing.T) {
		h, dev, obsRef, ref := newTwoTierHarness(t, twoTierPage(true, true, false, canaryPage))
		fastTextDeliverySettle(h)
		h.device.scriptCaptures(twoTierPage(true, true, false, canaryActual))
		actual := canaryActual
		dev.setSteps = []textSetStep{{result: device.TextResult{
			CandidateCount: 1, Value: &actual, Issued: true, Accepted: false,
			Focused: true, Receipt: device.DispatchTerminated,
		}}}
		auto := true
		result := h.actWith(t, "PslimCanaryWriteRejected",
			textFlowRequest(obsRef, ref, canaryExpected, &auto))
		if result == nil || result.Outcome != OutcomeUncertain || result.Error == nil ||
			result.Error.Code != protocol.CodeTextResultUnknown {
			t.Fatalf("write rejected result = %+v", result)
		}
		requireControlledMessage(t, result.Error.Message, slimMsgTextWriteRejected,
			canaryActual, canaryExpected, canaryPage, "PslimCanaryWriteRejected")
		details := textDetailsOf(t, result)
		requireTextDetail(t, details, "stage", "write")
		requireTextDetail(t, details, "reason", "write_rejected")
		requireTextDetail(t, details, "candidate_count", 1)
		requireTextInput(t, result, protocol.TextInputUncertain, protocol.TextInputNotExecuted)
	})

	t.Run("text_submit_not_executed_submit_stage", func(t *testing.T) {
		bounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 400}
		h, dev, obsRef, ref := newTextFlowHarness(t, bounds)
		dev.setKeyMode("not_dispatched")
		h.device.scriptCaptures(
			textFlowBuild(0, bounds, "", false),
			textFlowBuild(0, bounds, "", true),
			textFlowBuild(0, bounds, canaryWrite, true),
		)
		auto := true
		result := h.actWith(t, "PslimCanarySubmitPartial",
			textFlowRequest(obsRef, ref, canaryWrite, &auto))
		requirePartialTextResult(t, result, protocol.CodeTextSubmitNotExecuted,
			"submit", "submit_not_sent")
		requireControlledMessage(t, result.Error.Message, slimMsgTextSubmitNotExecuted,
			canaryWrite, "PslimCanarySubmitPartial", "agent")
	})

	t.Run("gesture_foreground_changed", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			mutate func(*device.Foreground)
			want   string
		}{
			{
				name: "package",
				mutate: func(f *device.Foreground) {
					f.Package = "com.other.canary"
				},
				want: "前台窗口已变化，本次未派发" + slimSuffixForegroundChanged,
			},
			{
				name: "task",
				mutate: func(f *device.Foreground) {
					task := 43
					f.TaskID = &task
				},
				want: "前台任务已变化，本次未派发" + slimSuffixForegroundChanged,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newHarness(t)
				page := gesturePage{}
				base := gesturePageStep(page)
				h.device.scriptCaptures(gesturePageStep(page))
				start := h.startSession()
				h.armGestureTasks()
				h.device.scriptCaptures(func(f *fakeDevice, display device.Display) (device.Capture, error) {
					capture, err := base(f, display)
					if err != nil {
						return capture, err
					}
					tc.mutate(&capture.Foreground)
					return capture, nil
				})
				result := h.actP(t, "PslimGestureForeground", start.Observation.ID, protocol.Operation{
					Type: "double_tap", Target: &protocol.Target{X: 540, Y: 1200},
				})
				requireNotExecuted(t, result, protocol.CodeForegroundChanged)
				requireControlledMessage(t, result.Error.Message, tc.want,
					"com.example", "com.other.canary", "PslimGestureForeground", "42", "43")
				if len(gestureCalls(h)) != 0 {
					t.Fatalf("rejected gesture foreground change dispatched %+v", gestureCalls(h))
				}
			})
		}
	})

	t.Run("scroll_no_safe_trajectory", func(t *testing.T) {
		h := newHarness(t)
		specs := []rawNodeSpec{
			{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
			{Parent: 0, Bounds: screenRect(), Class: "android.widget.ScrollView", Scrollable: true},
			{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 0, Bottom: 1200},
				Class: "android.widget.ScrollView", Scrollable: true},
			{Parent: 1, Bounds: device.Rect{Right: 1080, Top: 1200, Bottom: 2400},
				Class: "android.widget.ScrollView", Scrollable: true},
			{Parent: 2, Bounds: device.Rect{Right: 1080, Top: 1000, Bottom: 1150},
				Class: "android.widget.TextView", Text: "PRIVACY_CANARY_INNER"},
		}
		h.device.scriptCaptures(scrollPageStep(specs))
		start := h.startSession()
		container := scrollContainerMatching(t, h, screenRect())
		result := h.actP(t, "PslimScrollBlocked", start.Observation.ID, protocol.Operation{
			Type: "scroll", Target: &protocol.Target{UseRef: true, Ref: container},
			Direction: protocol.ScrollDirectionDown, Amount: protocol.ScrollAmountPage,
		})
		requireNotExecuted(t, result, protocol.CodeNoSafeTrajectory)
		requireControlledMessage(t, result.Error.Message,
			"滚动容器没有可用的手势起点"+slimSuffixNoSafeCandidate,
			container, "PRIVACY_CANARY_INNER", "PslimScrollBlocked")
		if result.Error.Details["reason"] != staticReasonTrajectoryBlocked ||
			result.Error.Details["scope"] != tapStaticScopeTarget ||
			result.Error.Details["scope_ref"] != container {
			t.Fatalf("scroll rejection details = %#v", result.Error.Details)
		}
	})
}
