package com.mobileuse.vnext;

/**
 * Pure JVM checks for the {@code UiSnapshot} codec: the ten controlled status kinds and their
 * tone/pulse, stale cache suppression, integer {@code ageSec}, primary-share tone override,
 * null keys kept on the wire, RFC 8259 escaping, and the secret-free runtime summary.
 */
public final class UiSnapshotCodecTest {
    public static void main(String[] args) {
        statusKindsCoverAllTenValues();
        staleSuppressesEveryControlFact();
        stopPendingOutranksStale();
        inactiveOutranksStopPending();
        ageSecondsAreIntegral();
        primaryModeRaisesNeutralAndGreenToAmber();
        snapshotCarriesLabelsAndChannelsIndependently();
        snapshotCarriesCurrentAndCompletedOperationFacts();
        workPhaseStageStaysControlled();
        completedWatchStaysControlled();
        previewEnabledSerializesAsLocalBoolean();
        selfDeployProjectionIsControlledAndTokenFree();
        shizukuModeRequiresPublishedReadyBinding();
        selfDeployStaysOutOfRuntimeSummary();
        diagnosticRedactionCoversCredentialTerms();
        accessTokenRequestGateRejectsLateOrCancelledResults();
        nullKeysAreEmittedNotOmitted();
        jsonEscapesQuotesBackslashesAndControlChars();
        runtimeSummaryStaysWithinControlledFacts();
        System.out.println("UiSnapshotCodecTest passed");
    }

    private static void statusKindsCoverAllTenValues() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.backgroundRunning = false;
        assertPresentation(input, "inactive", "neutral", false);

        input = fresh("virtual");
        input.stopPending = true;
        assertPresentation(input, "stop_pending", "red", true);

        input = fresh("virtual");
        input.fresh = false;
        assertPresentation(input, "stale", "red", false);

        input = fresh("virtual");
        input.availabilityState = "recovering";
        assertPresentation(input, "recovering", "amber", false);

        input = fresh("virtual");
        input.availabilityState = "blocked";
        assertPresentation(input, "blocked", "red", false);

        input = fresh("virtual");
        input.session = session("starting");
        assertPresentation(input, "starting", "blue", true);

        input = fresh("virtual");
        input.session = session("ended");
        assertPresentation(input, "ended", "neutral", false);

        input = fresh("virtual");
        input.session = session("active");
        assertPresentation(input, "active_idle", "green", false);

        input = fresh("virtual");
        input.session = session("active");
        input.work = work();
        assertPresentation(input, "working", "blue", true);

        input = fresh("virtual");
        input.session = null;
        assertPresentation(input, "standby", "neutral", false);

        // 未知会话状态不猜语义，落回待命。
        input = fresh("virtual");
        input.session = session("paused");
        assertPresentation(input, "standby", "neutral", false);
    }

    private static void staleSuppressesEveryControlFact() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.lastSyncElapsedMs = 9000;
        input.fresh = false;
        input.session = session("active");
        input.work = work();
        input.lastWork = lastWait();
        input.lastWorkFocus = "上一步：" + input.lastWork.summary;
        input.heroSubline = ControlCopy.heroSubline("stale", false, false, 0,
                null, null, null, input.work, true);
        input.cleanup = cleanup();
        input.lastEndedSessionSummary = "虚拟屏 · 已结束 · 用户停止";
        input.lastObservedWorkSummary = "正在操作 · 阶段 采集中";
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"statusKind\":\"stale\""), "stale status kind");
        check(json.contains("\"ageSec\":-1"), "stale age is -1");
        check(json.contains("\"availability\":null"), "stale availability is null");
        check(json.contains("\"session\":null"), "stale session is null");
        check(json.contains("\"work\":null"), "stale work is null");
        check(json.contains("\"lastWork\":null"), "stale last work is null");
        check(json.contains("\"lastWorkFocus\":null"), "stale last work focus is null");
        check(json.contains("\"cleanup\":null"), "stale cleanup is null");
        check(json.contains("\"heroSubline\":\"正在等待本机服务恢复同步，状态暂不可确认\""),
                "stale hero uses the copy derived only from stale status");
        check(json.contains("\"lastEndedSessionSummary\":null"),
                "stale history session summary is null");
        check(json.contains("\"lastObservedWorkSummary\":null"),
                "stale history work summary is null");
        // 不只是键值置空：缓存中的会话/工作/清理内容一律不得出现在载荷里。
        check(!json.contains("P14_3"), "stale payload keeps no cached origin");
        check(!json.contains("local-agent"), "stale payload keeps no cached agent");
        check(!json.contains("P14_4"), "stale payload keeps no cached operation id");
        check(!json.contains("P14_5"), "stale payload keeps no completed operation id");
        check(!json.contains("WAIT_QUERY_MARKER"), "stale payload keeps no cached operation label");
        check(!json.contains("\"completed\""), "stale payload keeps no cached cleanup part");
    }

    private static void stopPendingOutranksStale() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.fresh = false;
        input.stopPending = true;
        check("stop_pending".equals(UiSnapshotCodec.statusKind(input)),
                "stopPending outranks stale");
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"statusKind\":\"stop_pending\""), "wire status is stop_pending");
        // 失鲜时即使停止待同步，也不回答服务事实。
        check(json.contains("\"session\":null"), "stale suppression still applies");
        check(json.contains("\"ageSec\":-1"), "stale age still applies");
    }

    private static void inactiveOutranksStopPending() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.backgroundRunning = false;
        input.stopPending = true;
        check("inactive".equals(UiSnapshotCodec.statusKind(input)),
                "background not running outranks stopPending");
        check("neutral".equals(UiSnapshotCodec.tone(input)), "inactive tone is neutral");
    }

    private static void ageSecondsAreIntegral() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.lastSyncElapsedMs = 3456L;
        check(UiSnapshotCodec.snapshotJson(input).contains("\"ageSec\":3"),
                "ageSec truncates milliseconds to whole seconds");
        input.lastSyncElapsedMs = 999L;
        check(UiSnapshotCodec.snapshotJson(input).contains("\"ageSec\":0"),
                "sub-second age is 0");
        input.lastSyncElapsedMs = 6000L;
        check(UiSnapshotCodec.snapshotJson(input).contains("\"ageSec\":6"),
                "ageSec is a plain integer second count");
        input.fresh = false;
        input.lastSyncElapsedMs = 0L;
        check(UiSnapshotCodec.snapshotJson(input).contains("\"ageSec\":-1"),
                "stale age is always -1");
    }

    private static void primaryModeRaisesNeutralAndGreenToAmber() {
        UiSnapshotCodec.Input input = fresh("primary");
        input.session = null;
        check("standby".equals(UiSnapshotCodec.statusKind(input)), "standby on primary mode");
        check("amber".equals(UiSnapshotCodec.tone(input)), "standby on primary becomes amber");

        input = fresh("primary");
        input.session = session("ended");
        check("amber".equals(UiSnapshotCodec.tone(input)), "ended on primary becomes amber");

        input = fresh("primary");
        input.session = session("active");
        check("active_idle".equals(UiSnapshotCodec.statusKind(input)), "idle on primary mode");
        check("amber".equals(UiSnapshotCodec.tone(input)), "green idle becomes amber on primary");

        // 已经带色的状态不被覆盖：进行中仍是蓝色，停止仍是红色。
        input = fresh("primary");
        input.session = session("active");
        input.work = work();
        check("blue".equals(UiSnapshotCodec.tone(input)), "working keeps blue on primary mode");
        input = fresh("primary");
        input.stopPending = true;
        check("red".equals(UiSnapshotCodec.tone(input)), "stopPending keeps red on primary mode");
        // 虚拟屏的待命仍是中性色。
        input = fresh("virtual");
        input.session = null;
        check("neutral".equals(UiSnapshotCodec.tone(input)), "virtual standby stays neutral");
    }

    private static void snapshotCarriesLabelsAndChannelsIndependently() {
        UiSnapshotCodec.Input input = fresh("primary");
        input.controlNotificationsEnabled = true;
        input.messageBannerEnabled = true;
        input.messageNotificationsEnabled = false;
        input.notificationPermissionGranted = true;
        input.overlayGranted = true;
        input.overlayReady = false;
        input.overlayVisible = true;
        input.overlayIssue = "系统未允许显示悬浮窗";
        input.stopReady = true;
        input.stopSeq = 4L;
        input.stopError = "服务未受理本次停止，正在重试。";
        input.cleanupUnconfirmed = true;
        input.displayError = "虚拟屏正在创建，等待确认。";
        input.display = display(12, 1080, 2400, 420, 0, "3b19c401-abcd");
        input.primaryDisplay = display(0, 1080, 2400, 420, 1, "3b19c401-abcd");
        input.work = work();
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"selected\":\"primary\""), "selected mode is on the wire");
        check(json.contains("\"selectedLabel\":\"主屏共享\""), "selected label passes through");
        check(json.contains("\"ready\":true"), "mode readiness passes through");
        check(json.contains("\"controlNotificationsEnabled\":true"),
                "control channel state is independent");
        check(json.contains("\"messageNotificationsEnabled\":false"),
                "message channel state is independent");
        check(json.contains("\"messageBannerEnabled\":true"), "banner independent of notifications");
        check(json.contains("\"notificationPermissionGranted\":true"),
                "notification permission passes through");
        check(json.contains("\"overlayGranted\":true"), "overlay grant passes through");
        check(json.contains("\"overlayReady\":false"), "overlay readiness is independent");
        check(json.contains("\"overlayVisible\":true"), "overlay visibility is independent");
        check(json.contains("\"overlayIssue\":\"系统未允许显示悬浮窗\""), "overlay issue passes");
        check(json.contains("\"stopSeq\":4"), "stop sequence is on the wire");
        check(json.contains("\"stopError\":\"服务未受理本次停止，正在重试。\""),
                "stop error passes through");
        check(json.contains("\"cleanupUnconfirmed\":true"), "cleanup flag passes through");
        check(json.contains("\"displayError\":\"虚拟屏正在创建，等待确认。\""),
                "display error passes through");
        check(json.contains("\"display\":{\"displayId\":12,\"width\":1080,\"height\":2400,"
                + "\"densityDpi\":420,\"rotation\":0,\"generation\":\"3b19c401-abcd\"}"),
                "display object is nested with exact keys");
        check(json.contains("\"primaryDisplay\":{\"displayId\":0,"), "primary display is nested");
        check(json.contains("\"work\":{\"operationId\":\"P14_4\",\"kind\":\"act\","
                + "\"kindLabel\":\"正在操作\",\"appKind\":null,\"appKindLabel\":\"应用操作\","
                + "\"phase\":\"act.capture\",\"phaseLabel\":\"采集中\","),
                "work object carries the controlled kind label next to the raw kind");
        check(json.contains("\"theme\":{\"mode\":\"system\",\"resolvedDark\":false}"),
                "theme object carries the normalized mode");
        check(json.contains("\"messages\":{\"unread\":2,\"total\":3,\"revision\":5}"),
                "message counters are plain numbers");
    }

    private static void snapshotCarriesCurrentAndCompletedOperationFacts() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.session = session("active");
        input.work = work();
        input.heroSubline = ControlCopy.workDetailLine(input.work);
        input.lastWork = lastShell();
        input.lastWorkFocus = "上一步：" + input.lastWork.summary;
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"heroSubline\":\"清空内容 · 不提交\""), "hero detail at the root");
        check(json.contains("\"action\":\"text\",\"target\":\"TARGET_MARKER\",\"targetRole\":\"input\","
                + "\"targetRoleLabel\":\"输入框\""), "work action, safe target and role are serialized");
        check(json.contains("\"textLen\":0,\"autoSubmit\":false,\"submitTarget\":\"SUBMIT_MARKER\""),
                "explicit zero and false stay typed");
        check(json.contains("\"lastWork\":{\"operationId\":\"P14_6\",\"kind\":\"shell\""), "lastWork is nested");
        check(json.contains("\"commandLen\":0,\"timeoutSec\":null,\"count\":null,\"withImage\":null"),
                "a zero command length is distinct from absent parameters");
        check(json.contains("\"status\":\"succeeded\",\"statusLabel\":\"已完成\",\"detail\":\"shell_exited\","
                + "\"detailLabel\":\"正常结束\",\"exitCode\":0,\"summary\":\"执行受管命令 · 0 字符 · 正常结束\","
                + "\"finishedAt\":\"2026-12-04T03:10:02Z\""), "lastWork carries the status and detail labels");
        check(json.contains("\"lastWorkFocus\":\"上一步：执行受管命令 · 0 字符 · 正常结束\""),
                "focus is under control");
    }

    private static void previewEnabledSerializesAsLocalBoolean() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.previewEnabled = true;
        String enabledJson = UiSnapshotCodec.snapshotJson(input);
        check(enabledJson.startsWith(
                "{\"bridgeVersion\":1,\"appVersion\":\"0.42.0\",\"contractVersion\":\"37\","),
                "previewEnabled must not disturb the existing top-level prefix");
        check(enabledJson.contains("\"overlayIssue\":null"),
                "existing local keys stay present");
        check(enabledJson.contains("\"previewEnabled\":true"),
                "previewEnabled=true is emitted as a JSON boolean");
        int localStart = enabledJson.indexOf("\"local\":{");
        int messagesStart = enabledJson.indexOf(",\"messages\":{");
        int previewAt = enabledJson.indexOf("\"previewEnabled\":");
        check(localStart >= 0 && messagesStart > localStart,
                "the local object exists before the messages object");
        check(previewAt > localStart && previewAt < messagesStart,
                "previewEnabled is serialized under local, not at the root");
        check(countOf(enabledJson, "\"previewEnabled\"") == 1,
                "previewEnabled appears exactly once");
        check(countOf(enabledJson, "\"bridgeVersion\"") == 1,
                "bridgeVersion stays a single root key");
        check(countOf(enabledJson, "\"appVersion\"") == 1,
                "appVersion stays a single root key");

        input.previewEnabled = false;
        String disabledJson = UiSnapshotCodec.snapshotJson(input);
        check(disabledJson.contains("\"previewEnabled\":false"),
                "previewEnabled=false is an explicit JSON boolean, never omitted");
        check(!disabledJson.contains("\"previewEnabled\":true"),
                "switching the switch off removes the true value from the payload");
        check(disabledJson.contains("\"bridgeVersion\":1"),
                "bridgeVersion stays 1 when previewEnabled is false");
        check(disabledJson.contains("\"local\":{"),
                "the local object remains present when previewEnabled is false");

        // runtimeSummary() 是六组受控摘要，不因本机新增开关而增加第七组或新键。
        String summary = UiSnapshotCodec.runtimeSummary(input);
        check(!summary.contains("previewEnabled"),
                "the runtime summary does not leak the local preview switch");
        check(summary.split("\n", -1).length == 6,
                "the runtime summary keeps exactly six groups");
        // 反向对照：只在开关关闭时断言会漏掉“打开时混入摘要”的回归；两种取值必须全文一致。
        UiSnapshotCodec.Input enabledInput = fresh("virtual");
        enabledInput.previewEnabled = true;
        String enabledSummary = UiSnapshotCodec.runtimeSummary(enabledInput);
        check(!enabledSummary.contains("previewEnabled"),
                "the enabled switch must not leak into the runtime summary either");
        check(enabledSummary.split("\n", -1).length == 6,
                "the enabled runtime summary keeps exactly six groups");
        check(enabledSummary.equals(summary),
                "the runtime summary is identical regardless of the local preview switch");
    }

    /**
     * 自部署层只输出白名单状态、受控标签、固定回环 URL 与布尔/数值；
     * 反向对照：把 64 位令牌塞进上游每一个字符串字段，快照仍不得出现它。
     */
    private static void selfDeployProjectionIsControlledAndTokenFree() {
        final String token =
                "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
        SelfDeployStatus healthy = new SelfDeployStatus(true,
                new SelfDeployStatus.Shizuku(SelfDeployStatus.SHIZUKU_READY, true,
                        SelfDeployStatus.BRIDGE_CONNECTED),
                new SelfDeployStatus.Role(SelfDeployStatus.ROLE_RUNNING, 0, null, false),
                new SelfDeployStatus.Role(SelfDeployStatus.ROLE_RUNNING, 0, null, false),
                false, true, null);
        UiSnapshotCodec.Input input = fresh("virtual");
        input.selfDeploy = SelfDeployUi.view(healthy);
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"selfDeploy\":{\"published\":true,\"backgroundWanted\":true,"
                        + "\"configReady\":true,\"rotating\":false,\"faultCode\":null,"
                        + "\"faultLabel\":null,\"mcpUrl\":\"http://127.0.0.1:18882/mcp\","
                        + "\"httpUrl\":\"http://127.0.0.1:18880\""),
                "selfDeploy top-level controlled projection");
        check(json.contains("\"shizuku\":{\"state\":\"ready\",\"stateLabel\":"
                        + "\"Shizuku 已授权\",\"userService\":true,\"bridge\":\"connected\","
                        + "\"bridgeLabel\":\"桥接已连接\",\"mode\":\"unknown\",\"modeLabel\":\"未知\"}"),
                "shizuku layer stays separate from role states");
        check(json.contains("\"service\":{\"state\":\"running\",\"stateLabel\":\"运行中\","
                        + "\"retries\":0,\"fault\":null,\"faultLabel\":null,\"retryable\":false}"),
                "role layer carries controlled state/label/fault");
        check(countOf(json, "\"selfDeploy\"") == 1, "selfDeploy appears exactly once");
        check(json.contains("\"statusKind\":\"standby\""),
                "selfDeploy must not overwrite the engine status kind");

        // 恶意/误塞上游：每个自由字符串都含令牌，状态与故障码不在白名单内。
        SelfDeployStatus hostile = new SelfDeployStatus(true,
                new SelfDeployStatus.Shizuku(token, true, token, token),
                new SelfDeployStatus.Role(token, 99, token, true),
                new SelfDeployStatus.Role(token, 1, token, true),
                true, true, token);
        input.selfDeploy = SelfDeployUi.view(hostile);
        String hostileJson = UiSnapshotCodec.snapshotJson(input);
        check(!hostileJson.contains(token), "no 64-hex token may enter the snapshot");
        check(!hostileJson.contains("access_token"), "snapshot has no credential field name");
        check(!hostileJson.contains("internal_token"), "snapshot has no internal credential name");
        check(hostileJson.contains("\"state\":\"unknown\""),
                "unknown upstream state degrades to a controlled unknown");
        check(hostileJson.contains("\"retries\":5"),
                "role retry counters clamp to the documented 0..5 range");
        check(hostileJson.contains("\"retryable\":false"),
                "retryable is only true for a controlled failed state");
        check(hostileJson.contains("\"faultCode\":null"),
                "unknown top-level fault degrades to null");
        check(hostileJson.contains("\"rotating\":true"),
                "rotating stays a boolean and carries no text");
        // 原生兜底壳只用同一份受控摘要；令牌同样不能出现。
        check(SelfDeployUi.summary(healthy).equals(
                        "自部署：服务运行中 · HTTP-MCP运行中 · Shizuku 已授权 · 桥接已连接"),
                "healthy summary is controlled and readable");
        check(SelfDeployUi.summary(SelfDeployStatus.inactive()).equals("自部署：后台未运行"),
                "inactive summary states the background is off");
        String hostileSummary = SelfDeployUi.summary(hostile);
        check(!hostileSummary.contains(token), "native fallback summary never carries a token");
        check(hostileSummary.startsWith("自部署："), "native fallback keeps its controlled prefix");
        // 受控故障码族仍然可用，说明白名单不是把所有故障码都清空。
        check(SelfDeployUi.fault("service_exit_6") != null, "known service exit code passes");
        check(SelfDeployUi.fault("manifest_missing_entry") != null,
                "known manifest fault passes");
        check(SelfDeployUi.fault("stop_timeout") != null,
                "role stop timeout stays a controlled fault");
        check(SelfDeployUi.fault("rotation_stop_timeout") != null,
                "rotation stop timeout stays a controlled fault");
        check(SelfDeployUi.fault(token) == null, "token is rejected as a fault code");
        check(SelfDeployUi.fault("service_exit_6 secret") == null,
                "free text is rejected as a fault code");
    }

    private static void shizukuModeRequiresPublishedReadyBinding() {
        UiSnapshotCodec.Input input = fresh("virtual");
        for (int uid : new int[] {0, 2000, -1, 2001}) {
            String mode = uid == 0 ? "root" : uid == 2000 ? "shell" : "unknown";
            String label = uid == 0 ? "Root (UID 0)" : uid == 2000 ? "Shell (UID 2000)" : "未知";
            String actualMode = SelfDeployStatus.Shizuku.modeForUid(uid);
            check(mode.equals(actualMode), "mode derived from bound UID " + uid);
            input.selfDeploy = shizukuView(SelfDeployStatus.SHIZUKU_READY, true, actualMode);
            checkShizukuMode(input, mode, label);
        }

        String hostile = "root /data/local/tmp/private";
        input.selfDeploy = shizukuView(SelfDeployStatus.SHIZUKU_READY, true, hostile);
        checkShizukuMode(input, "unknown", "未知");
        check(!UiSnapshotCodec.snapshotJson(input).contains(hostile), "hostile mode is filtered");
        check("unknown".equals(SelfDeployUi.shizukuMode(null)), "missing mode is unknown");

        input.selfDeploy = shizukuView(SelfDeployStatus.SHIZUKU_STOPPED, true, "root");
        checkShizukuMode(input, "unknown", "未知");
        input.selfDeploy = shizukuView(SelfDeployStatus.SHIZUKU_READY, false, "shell");
        checkShizukuMode(input, "unknown", "未知");
        input.selfDeploy = UiSnapshotCodec.SelfDeployView.unpublished();
        check(UiSnapshotCodec.snapshotJson(input).contains("\"published\":false"),
                "unpublished view remains unpublished");
        checkShizukuMode(input, "unknown", "未知");
        input.selfDeploy = shizukuView(SelfDeployStatus.SHIZUKU_READY, true, "root");
        input.backgroundRunning = false;
        checkShizukuMode(input, "unknown", "未知");
    }

    private static UiSnapshotCodec.SelfDeployView shizukuView(
            String state, boolean bound, String mode) {
        return SelfDeployUi.view(new SelfDeployStatus(true,
                new SelfDeployStatus.Shizuku(state, bound, SelfDeployStatus.BRIDGE_CONNECTED, mode),
                null, null, false, true, null));
    }

    private static void checkShizukuMode(UiSnapshotCodec.Input input, String mode, String label) {
        String json = UiSnapshotCodec.snapshotJson(input);
        int start = json.indexOf("\"shizuku\":{");
        check(start >= 0 && json.substring(start, json.indexOf('}', start))
                        .contains("\"mode\":\"" + mode + "\",\"modeLabel\":\"" + label + "\""),
                "Shizuku snapshot publishes " + mode + " / " + label);
    }

    /** 自部署层不进「复制摘要」：摘要仍恰好六组，且不因令牌字段改变。 */
    private static void selfDeployStaysOutOfRuntimeSummary() {
        final String token =
                "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
        SelfDeployStatus healthy = new SelfDeployStatus(true,
                new SelfDeployStatus.Shizuku(SelfDeployStatus.SHIZUKU_READY, true,
                        SelfDeployStatus.BRIDGE_CONNECTED, SelfDeployStatus.Shizuku.MODE_ROOT),
                new SelfDeployStatus.Role(SelfDeployStatus.ROLE_RUNNING, 0, null, false),
                new SelfDeployStatus.Role(SelfDeployStatus.ROLE_RUNNING, 0, null, false),
                false, true, null);
        UiSnapshotCodec.Input input = fresh("virtual");
        input.selfDeploy = SelfDeployUi.view(healthy);
        String withHealthy = UiSnapshotCodec.runtimeSummary(input);
        check(withHealthy.split("\n", -1).length == 6,
                "selfDeploy must not add a seventh summary group");
        check(!withHealthy.contains(SelfDeployUi.MCP_URL),
                "summary does not advertise endpoints either");

        SelfDeployStatus hostile = new SelfDeployStatus(true,
                new SelfDeployStatus.Shizuku(token, true, token, token),
                new SelfDeployStatus.Role(token, 0, token, true),
                new SelfDeployStatus.Role(token, 0, token, true),
                false, true, token);
        input.selfDeploy = SelfDeployUi.view(hostile);
        String withHostile = UiSnapshotCodec.runtimeSummary(input);
        check(!withHostile.contains(token), "runtime summary never carries a token");
        check(withHostile.split("\n", -1).length == 6,
                "hostile selfDeploy still yields six groups");
        check(withHostile.equals(withHealthy),
                "runtime summary is identical regardless of selfDeploy content");
    }

    /** 诊断文本脱敏覆盖提案 §4.5 列出的全部路径、文件名与令牌字段名。 */
    private static void diagnosticRedactionCoversCredentialTerms() {
        check(DiagnosticTextRedactor.redact(null) == null, "null diagnostic text stays null");
        String raw = "读取 files/self-deploy/config.json 失败；access_token 与 internal_token "
                + "不得出现，agent_token/mcp_token/shizuku.token 同样处理；"
                + "另见 files/connection.json、mcp-config.json、runtime-mode.json、"
                + "shizuku-development.json 与 self-deploy/state/recovery-ledger.json。";
        String redacted = DiagnosticTextRedactor.redact(raw);
        for (String needle : new String[] {"self-deploy/", "config.json", "connection.json",
                "mcp-config.json", "runtime-mode.json", "shizuku-development.json",
                "access_token", "internal_token", "agent_token", "mcp_token",
                "shizuku.token"}) {
            check(!redacted.contains(needle), "redaction removed " + needle);
        }
        check(redacted.contains("令牌"), "credential names collapse to the controlled label");
        check(redacted.contains("本机私有配置"), "private paths collapse to a controlled label");
        check(DiagnosticTextRedactor.redact("连接超时，请重试。").equals("连接超时，请重试。"),
                "benign recovery text stays readable");
        check(DiagnosticTextRedactor.redact("files/self-deploy/").equals("本机私有配置"),
                "bare self-deploy directory is redacted");
    }

    /** 迟到/取消/复制与查看切换的序号闸门：只有当前待处理请求的单次结果可以通过。 */
    private static void accessTokenRequestGateRejectsLateOrCancelledResults() {
        AccessTokenRequestGate gate = new AccessTokenRequestGate();
        check(gate.cancel() == null, "cancel without a pending request is a no-op");
        check(gate.accept(0L, "unsolicited") == null,
                "result without a request is dropped");
        check(gate.accept(1L, "unsolicited") == null,
                "nonzero result without a request is dropped");

        long first = gate.begin(false);
        check(gate.waiting(), "begin marks the gate as waiting");
        check(gate.accept(first - 1L, "stale") == null,
                "earlier sequence is dropped");
        AccessTokenRequestGate.Accepted accepted = gate.accept(first, "reveal-token");
        check(accepted != null && !accepted.copy,
                "the current reveal request accepts its result");
        check(gate.accept(first, "reveal-token") == null,
                "the same result is not accepted twice");
        check(!gate.waiting(), "accept consumes the pending request");

        long copy = gate.begin(true);
        AccessTokenRequestGate.Accepted copied = gate.accept(copy, "copy-token");
        check(copied != null && copied.copy,
                "copy purpose stays attached to its request");

        long cancelled = gate.begin(false);
        AccessTokenRequestGate.Cancelled cancellation = gate.cancel();
        check(cancellation != null && !cancellation.copy,
                "cancel reports the pending reveal purpose");
        check(gate.accept(cancelled, "late") == null,
                "late plaintext after cancel is dropped");

        // 新请求覆盖旧请求：旧请求的迟到结果不得被错当作新请求的结果。
        long superseded = gate.begin(false);
        long newer = gate.begin(true);
        check(gate.accept(superseded, "old") == null,
                "superseded request result is dropped");
        AccessTokenRequestGate.Accepted latest = gate.accept(newer, "new");
        check(latest != null && latest.copy,
                "the newest request accepts its own result");
        check(gate.accept(newer, "new") == null,
                "newest result is single-use");
    }

    private static void nullKeysAreEmittedNotOmitted() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.session = null;
        input.work = null;
        input.cleanup = null;
        input.display = null;
        input.primaryDisplay = null;
        input.overlayIssue = null;
        input.stopError = null;
        input.displayError = null;
        input.appVersion = null;
        input.contractVersion = null;
        input.serviceInstanceId = null;
        input.primaryText = null;
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"appVersion\":null"), "null app version is emitted");
        check(json.contains("\"contractVersion\":null"), "null contract version is emitted");
        check(json.contains("\"primaryText\":null"), "null primary text is emitted");
        check(json.contains("\"heroSubline\":null"), "null hero subline is emitted");
        check(json.contains("\"lastWork\":null"), "null last work is emitted");
        check(json.contains("\"lastWorkFocus\":null"), "null last work focus is emitted");
        check(json.contains("\"serviceInstanceId\":null"), "null instance id is emitted");
        check(json.contains("\"display\":null"), "null display is emitted");
        check(json.contains("\"primaryDisplay\":null"), "null primary display is emitted");
        check(json.contains("\"availability\":{\"state\":\"ready\",\"reason\":null,"
                + "\"label\":\"就绪\"}"), "availability keeps its null reason");
        check(json.contains("\"session\":null"), "null session is emitted");
        check(json.contains("\"work\":null"), "null work is emitted");
        check(json.contains("\"cleanup\":null"), "null cleanup is emitted");
        check(json.contains("\"overlayIssue\":null"), "null overlay issue is emitted");
        check(json.contains("\"stopError\":null"), "null stop error is emitted");
        check(json.contains("\"displayError\":null"), "null display error is emitted");
        check(!json.contains("\n"), "snapshot stays on one line");
        check(json.startsWith("{\"bridgeVersion\":1,\"appVersion\":"),
                "top-level keys start with bridgeVersion and appVersion");
        check(json.startsWith("{\"bridgeVersion\":1,\"appVersion\":null,\"contractVersion\":null,"
                + "\"statusKind\":\"standby\",\"tone\":\"neutral\",\"pulse\":false,"),
                "top-level key order is fixed");
        check(json.endsWith("}"), "snapshot closes its root object");
        // 顶层只出现一次 statusKind 与 tone：嵌套对象不得重复这些键。
        check(countOf(json, "\"statusKind\"") == 1, "statusKind appears once");
        check(countOf(json, "\"tone\"") == 1, "tone appears once");
        // 空输入也不得抛异常，且保持受控枚举。
        String empty = UiSnapshotCodec.snapshotJson(null);
        check(empty.contains("\"statusKind\":\"inactive\""), "null input is inactive");
        check(empty.contains("\"theme\":{\"mode\":\"system\","), "null theme falls back to system");
        // 主题模式经白名单归一化，大小写变体不会流到前端。
        input.themeMode = "LIGHT";
        input.resolvedDark = true;
        check(UiSnapshotCodec.snapshotJson(input).contains(
                "\"theme\":{\"mode\":\"system\",\"resolvedDark\":true}"),
                "illegal theme mode normalizes before it reaches the wire");
    }

    private static void jsonEscapesQuotesBackslashesAndControlChars() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.primaryText = "a\"b\\c\nd\te" + (char) 1 + "\b\f\r中";
        input.overlayProgress = "阶段：正在操作（采集中）";
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"primaryText\":\"a\\\"b\\\\c\\nd\\te\\u0001\\b\\f\\r中\""),
                "quotes, backslashes and control characters are escaped");
        check(!json.contains("\n"), "escaped newlines never break the single line");
        check(json.contains("\"overlayProgress\":\"阶段：正在操作（采集中）\""),
                "non-ASCII text stays verbatim");
    }

    private static void runtimeSummaryStaysWithinControlledFacts() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.lastSyncElapsedMs = 3200L;
        input.serviceInstanceId = "d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f";
        input.session = session("active");
        input.work = work();
        input.lastWork = lastWait();
        input.lastWorkFocus = "上一步：" + input.lastWork.summary;
        input.cleanup = cleanup();
        input.display = display(12, 1080, 2400, 420, 0, "3b19c401-abcd");
        input.primaryDisplay = display(0, 1080, 2400, 420, 0, "3b19c401-abcd");
        input.stopSeq = 4L;
        input.overlayGranted = true;
        input.overlayReady = true;
        input.overlayVisible = false;
        input.messageUnread = 2;
        input.messageTotal = 3;
        input.messageRevision = 5L;
        // 这些字段可能夹带服务或客户端原文；摘要一律不得复制它们。
        input.primaryText = "SECRET control_token=abc connection.json";
        input.connectionTitle = "SECRET 连接标题";
        input.connectionDetail = "SECRET connection.json control_token=abc 消息正文样本";
        input.lastEndedSessionSummary = "SECRET 历史会话 消息正文样本";
        input.lastObservedWorkSummary = "SECRET 历史操作 消息正文样本";
        input.overlayIssue = "SECRET 悬浮问题";
        input.stopError = "SECRET 停止错误";
        input.displayError = "SECRET 显示错误";
        String summary = UiSnapshotCodec.runtimeSummary(input);
        check(!summary.contains("control_token"), "summary never copies control_token");
        check(!summary.contains("connection.json"), "summary never copies connection.json");
        check(!summary.contains("SECRET"), "summary never copies raw text fields");
        check(!summary.contains("消息正文样本"), "summary never copies message text");
        check(!summary.contains(input.serviceInstanceId), "summary truncates the instance id");
        check(summary.contains("d0e1f2a3…"), "summary keeps only the first 8 instance chars");
        check(summary.contains("连接：已连接 · 3 秒前成功同步"), "connection line uses whole seconds");
        check(summary.contains("共同契约 37"), "contract version is a controlled constant");
        check(summary.contains("会话：虚拟屏 · 会话有效"), "session line uses controlled labels");
        check(summary.contains("设备操作：act · 应用 应用操作 · 阶段 采集中"),
                "work line uses controlled labels");
        check(summary.split("\n", -1)[2].contains("最近操作 wait_for · 动作 等待目标出现"
                + " · 状态 已完成 · 结果 已匹配 · 操作 P14_5"), "last result stays in the work group");
        for (String marker : new String[] {"TARGET_MARKER", "SUBMIT_MARKER", "WAIT_QUERY_MARKER"}) {
            check(UiSnapshotCodec.snapshotJson(input).contains(marker), "snapshot carries safe label " + marker);
            check(!summary.contains(marker), "runtime summary excludes free label " + marker);
        }
        check(summary.contains("资源清理：已确认"), "cleanup line uses controlled labels");
        check(summary.contains("本机能力：后台 运行"), "local line starts with background state");
        check(summary.contains("屏幕：虚拟屏 · 虚拟屏 ID 12"), "display line shows the mode and id");
        check(summary.contains("1080×2400 · 420dpi"), "display line shows the physical size");
        check(summary.startsWith("连接："), "summary starts with the connection group");
        check(!summary.endsWith("\n"), "summary has no trailing newline");
        check(summary.split("\n", -1).length == 6, "summary has exactly six groups");
        for (String group : new String[] {"连接：", "会话：", "设备操作：", "资源清理：",
                "本机能力：", "屏幕："}) {
            check(summary.contains(group), "summary keeps the " + group + " group");
        }
        check(!summary.startsWith("\n"), "summary starts on its first group");

        input.work = null;
        input.lastWork = lastShell();
        String terminalOnly = UiSnapshotCodec.runtimeSummary(input);
        check(terminalOnly.split("\n", -1)[2].contains("最近操作 shell · 动作 执行受管命令"
                + " · 状态 已完成 · 结果 正常结束 · 操作 P14_6 · 退出码 0"),
                "a completed shell remains in the summary when no work is running");

        // 失鲜后摘要不得重复缓存中的会话/工作事实。
        input.fresh = false;
        String stale = UiSnapshotCodec.runtimeSummary(input);
        check(stale.contains("连接：已连接 · 状态未知（不沿用缓存）"),
                "stale summary states that nothing is reused");
        check(!stale.contains("local-agent"), "stale summary drops the cached agent");
        check(!stale.contains("P14_3"), "stale summary drops the cached origin");
        check(!stale.contains("P14_6") && !stale.contains("正常结束"), "stale summary drops completed work");
        check(stale.contains("会话：未知（不沿用缓存）"), "stale session is unknown");
        check(stale.contains("设备操作：未知（不沿用缓存）"), "stale work is unknown");
        check(stale.contains("资源清理：未知（不沿用缓存）"), "stale cleanup is unknown");
        check(!stale.contains("SECRET"), "stale summary still copies no raw text");

        // 空输入也能给出完整六组，不抛异常。
        String empty = UiSnapshotCodec.runtimeSummary(null);
        check(empty.startsWith("连接："), "null input still produces a summary");
        check(empty.split("\n", -1).length == 6, "null input still yields six groups");
    }

    // ---------------------------------------------------------------- helpers

    private static void assertPresentation(UiSnapshotCodec.Input input, String kind, String tone,
            boolean pulse) {
        String actualKind = UiSnapshotCodec.statusKind(input);
        check(kind.equals(actualKind), "expected statusKind " + kind + " but got " + actualKind);
        check(actualKind.equals(ControlCopy.statusKind(input.backgroundRunning, input.stopPending,
                input.fresh, input.availabilityState, input.session == null ? null : input.session.state,
                input.work != null)), "copy and codec derive the same status for " + kind);
        String actualTone = UiSnapshotCodec.tone(input);
        check(tone.equals(actualTone), "expected tone " + tone + " but got " + actualTone);
        check(UiSnapshotCodec.pulse(input) == pulse, "pulse mismatch for " + kind);
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"statusKind\":\"" + kind + "\""), "wire statusKind for " + kind);
        check(json.contains("\"tone\":\"" + tone + "\""), "wire tone for " + kind);
        check(json.contains("\"pulse\":" + pulse), "wire pulse for " + kind);
    }

    private static UiSnapshotCodec.Input fresh(String mode) {
        UiSnapshotCodec.Input input = new UiSnapshotCodec.Input();
        input.appVersion = "0.42.0";
        input.contractVersion = "37";
        input.connected = true;
        input.fresh = true;
        input.connectionTitle = "已连接 · 共同契约 37";
        input.connectionDetail = "控制同步已确认（ready）";
        input.lastSyncElapsedMs = 800L;
        input.serviceInstanceId = "d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f";
        input.backgroundRunning = true;
        input.notificationPermissionGranted = true;
        input.controlNotificationsEnabled = true;
        input.messageNotificationsEnabled = true;
        input.overlayGranted = true;
        input.overlayReady = true;
        input.stopReady = true;
        input.availabilityState = "ready";
        input.availabilityLabel = "就绪";
        input.selectedMode = mode;
        input.selectedModeLabel = "primary".equals(mode) ? "主屏共享" : "虚拟屏";
        input.modeReady = true;
        input.messageUnread = 2;
        input.messageTotal = 3;
        input.messageRevision = 5L;
        input.themeMode = "system";
        input.primaryText = "虚拟屏 · 待命";
        input.overlayProgress = "阶段：空闲";
        return input;
    }

    private static UiSnapshotCodec.SessionView session(String state) {
        return new UiSnapshotCodec.SessionView("P14_3", "local-agent", "virtual", "虚拟屏", state,
                stateLabel(state), "2026-11-29T00:00:00Z",
                "ended".equals(state) ? null : "2026-11-29T00:10:00Z",
                "ended".equals(state) ? "2026-11-29T00:05:00Z" : null,
                "ended".equals(state) ? "user_stop" : null,
                "ended".equals(state) ? "用户停止" : null);
    }

    private static String stateLabel(String state) {
        if ("starting".equals(state)) {
            return "正在准备";
        }
        if ("ended".equals(state)) {
            return "已结束";
        }
        return "会话有效";
    }

    /**
     * 只读进度轨派生：{@code control.work} 在既有字段之后追加受控 {@code phaseStage}，
     * 未知相态收敛为 {@code unknown}；{@code !fresh} 时整块 work 为 null 不泄漏缓存，
     * {@code lastWork} 与运行摘要保持既有形状。
     */
    private static void workPhaseStageStaysControlled() {
        UiSnapshotCodec.Input input = fresh("virtual");
        input.session = session("active");
        input.work = work();
        String json = UiSnapshotCodec.snapshotJson(input);
        check(json.contains("\"phase\":\"act.capture\""), "the raw phase stays on the wire");
        check(json.contains("\"phaseLabel\":\"采集中\""), "the controlled phase label stays");
        check(json.contains("\"withImage\":null,\"phaseStage\":\"execute\""),
                "phaseStage follows appendWorkFields and maps act.capture to execute");
        check(countOf(json, "\"phaseStage\"") == 1, "phaseStage is emitted exactly once");

        // 任意未知相态回落受控 unknown。
        ControlCopy.WorkView weird = new ControlCopy.WorkView("P14_7", "act", null,
                "act.future_step", "tap", null, null, null, null, null, null, null, null, null,
                null, null, null);
        input.work = new UiSnapshotCodec.WorkView(weird, "正在操作", "应用操作", "未知");
        String unknownJson = UiSnapshotCodec.snapshotJson(input);
        check(unknownJson.contains("\"phaseStage\":\"unknown\""),
                "an unknown phase collapses to the controlled unknown stage");

        // 失鲜抑制：work 整块为 null，缓存中的 phaseStage 不得出现在载荷里。
        UiSnapshotCodec.Input stale = fresh("virtual");
        stale.session = session("active");
        stale.work = work();
        stale.fresh = false;
        String staleJson = UiSnapshotCodec.snapshotJson(stale);
        check(staleJson.contains("\"work\":null"), "stale work is null");
        check(!staleJson.contains("phaseStage"), "stale payload leaks no cached phaseStage");

        // lastWork 不带 phaseStage；运行摘要不含该键。
        UiSnapshotCodec.Input lastInput = fresh("virtual");
        lastInput.lastWork = lastWait();
        String lastJson = UiSnapshotCodec.snapshotJson(lastInput);
        check(lastJson.contains("\"lastWork\":{\"operationId\":\"P14_5\""),
                "lastWork keeps its existing shape");
        check(!lastJson.contains("phaseStage"), "lastWork never carries phaseStage");

        UiSnapshotCodec.Input summaryInput = fresh("virtual");
        summaryInput.session = session("active");
        summaryInput.work = work();
        check(!UiSnapshotCodec.runtimeSummary(summaryInput).contains("phaseStage"),
                "the runtime summary stays unchanged");
    }

    private static void completedWatchStaysControlled() {
        UiSnapshotCodec.Input input = fresh("virtual");
        ControlCopy.WorkView watch = new ControlCopy.WorkView("P1", "watch", null, "finished",
                null, null, null, null, null, null, null, null, null, null, null, 6, null);
        input.lastWork = new UiSnapshotCodec.LastWorkView(new ControlCopy.LastWorkView(watch,
                "succeeded", null, null, "2026-12-04T03:10:02Z"),
                "正在连续观察画面", "应用操作", "已结束");
        String summary = UiSnapshotCodec.runtimeSummary(input);
        check(summary.contains("最近操作 watch"),
                "watch stays in the controlled last-work whitelist");
        check(summary.contains("动作 连续观察画面"), "watch uses controlled action copy");
    }

    private static UiSnapshotCodec.WorkView work() {
        ControlCopy.WorkView text = new ControlCopy.WorkView("P14_4", "act", null, "act.capture", "text",
                "TARGET_MARKER", "input", null, null, null, 0, false, "SUBMIT_MARKER", null, null, null, null);
        return new UiSnapshotCodec.WorkView(text, "正在操作", "应用操作", "采集中");
    }

    private static UiSnapshotCodec.LastWorkView lastWait() {
        ControlCopy.WorkView wait = new ControlCopy.WorkView("P14_5", "wait_for", null, "finished", "exists",
                "WAIT_QUERY_MARKER", null, null, null, null, null, null, null, null, 10, null, true);
        return new UiSnapshotCodec.LastWorkView(new ControlCopy.LastWorkView(wait, "succeeded", "wait_matched",
                null, "2026-12-04T03:10:00Z"), "正在等待界面", "应用操作", "已结束");
    }

    private static UiSnapshotCodec.LastWorkView lastShell() {
        ControlCopy.WorkView shell = new ControlCopy.WorkView("P14_6", "shell", null, "finished", "shell",
                null, null, null, null, null, null, null, null, 0, null, null, null);
        return new UiSnapshotCodec.LastWorkView(new ControlCopy.LastWorkView(shell, "succeeded", "shell_exited",
                0, "2026-12-04T03:10:02Z"), "正在执行命令", "应用操作", "已结束");
    }

    private static UiSnapshotCodec.CleanupView cleanup() {
        return new UiSnapshotCodec.CleanupView("complete", "已确认", "complete", "completed",
                "complete", "not_applicable");
    }

    private static UiSnapshotCodec.DisplayView display(int id, int width, int height, int dpi,
            int rotation, String generation) {
        return new UiSnapshotCodec.DisplayView(id, width, height, dpi, rotation, generation);
    }

    private static int countOf(String value, String needle) {
        int count = 0;
        int index = value.indexOf(needle);
        while (index >= 0) {
            count++;
            index = value.indexOf(needle, index + needle.length());
        }
        return count;
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
