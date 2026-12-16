package com.mobileuse.vnext;

/**
 * UI 快照的纯 Java 编解码：接收 Android 侧 {@code UiSnapshotMapper} 填好的 {@link Input}，
 * 产出前端消费的单行 {@code UiSnapshot} JSON 与「运行详情 · 复制摘要」用的受控纯文本。
 *
 * <p>职责边界：只做状态判定、文案透传与 RFC 8259 转义，不读 {@code ControlState}、
 * {@code SharedPreferences}、消息存储或任何 Android API，也不引用 {@code org.json}；
 * 因此可在纯 JDK 环境（{@code android-control/test.ps1}）直接单测。Android 侧只负责
 * 把既有事实搬进 {@link Input}，本类不制造第二份会话/显示权威，也不反解析任何文案。
 *
 * <p>三条不变式：
 * <ol>
 *   <li><b>失鲜防缓存泄露</b>：{@code !fresh} 时 {@code control.availability}、
 *       {@code session}、{@code work}、{@code lastWork}、{@code lastWorkFocus}、{@code cleanup}
 *       与两条历史摘要全部输出 {@code null}，防止前端继续展示缓存中的会话与操作。</li>
 *   <li><b>受控枚举</b>：{@code statusKind} 与 {@code tone} 只有有限取值，前端不反解析文案；
 *       {@code theme.mode} 经 {@link ThemeLogic#normalize} 归一化，非法值不会流到前端。</li>
 *   <li><b>摘要不夹带原文</b>：{@link #runtimeSummary} 只拼接受控中文标签、协议枚举、
 *       数值、版本常量与截断的实例 ID，不包含消息正文、{@code control_token}、
 *       {@code connection.json}、连接标题/详情、服务错误原文与历史摘要原文——
 *       这些字段可能夹带服务或客户端提供的任意文本，剪贴板摘要不复制它们。</li>
 *   <li><b>自部署不夹带凭据</b>：{@code selfDeploy} 与引擎 {@code control} 并列输出，
 *       只承载白名单状态/故障码、布尔、数值与固定回环 URL；任何令牌、路径或异常原文
 *       都会在 {@link SelfDeployUi} 的过滤处被判为未知并丢弃，也不进入运行摘要。</li>
 * </ol>
 */
final class UiSnapshotCodec {
    /** 桥接契约版本；前端与原生壳按此判断结构兼容。 */
    static final int BRIDGE_VERSION = 1;

    private static final String KIND_INACTIVE = "inactive";
    private static final String KIND_STOP_PENDING = "stop_pending";
    private static final String KIND_STALE = "stale";
    private static final String KIND_RECOVERING = "recovering";
    private static final String KIND_BLOCKED = "blocked";
    private static final String KIND_STANDBY = "standby";
    private static final String KIND_STARTING = "starting";
    private static final String KIND_ENDED = "ended";
    private static final String KIND_ACTIVE_IDLE = "active_idle";
    private static final String KIND_WORKING = "working";

    private static final String TONE_BLUE = "blue";
    private static final String TONE_GREEN = "green";
    private static final String TONE_AMBER = "amber";
    private static final String TONE_RED = "red";
    private static final String TONE_NEUTRAL = "neutral";

    private static final String AVAILABILITY_RECOVERING = "recovering";
    private static final String AVAILABILITY_BLOCKED = "blocked";
    private static final String SESSION_STARTING = "starting";
    private static final String SESSION_ACTIVE = "active";
    private static final String SESSION_ENDED = "ended";
    /** 主屏共享的协议取值；主屏是共享资源，视觉上始终按警戒色处理。 */
    private static final String MODE_PRIMARY = "primary";

    private static final String MISSING = "无";
    private static final String UNKNOWN = "未知";
    private static final char[] HEX_DIGITS = "0123456789abcdef".toCharArray();

    private UiSnapshotCodec() {
    }

    /**
     * 可写的纯 Java 输入：一个快照所需的全部事实。
     *
     * <p>字段全部 public 可写，便于 Android 侧一次性填充；值缺失时保留 {@code null}
     * 或默认 {@code false}/{@code 0}，由本类决定输出 {@code null} 还是占位文案。
     */
    static final class Input {
        public String appVersion;
        public String contractVersion;
        public boolean connected;
        public boolean fresh;
        public String connectionTitle;
        public String connectionDetail;
        public long lastSyncElapsedMs;
        public String serviceInstanceId;
        public String primaryText;
        public String heroSubline;
        public String overlayProgress;
        public String availabilityState;
        public String availabilityReason;
        public String availabilityLabel;
        public SessionView session;
        public WorkView work;
        public LastWorkView lastWork;
        public String lastWorkFocus;
        public CleanupView cleanup;
        public String lastEndedSessionSummary;
        public String lastObservedWorkSummary;
        public SelfDeployView selfDeploy;
        public String selectedMode;
        public String selectedModeLabel;
        public boolean modeReady;
        public DisplayView display;
        public DisplayView primaryDisplay;
        public String displayError;
        public boolean backgroundRunning;
        public boolean notificationPermissionGranted;
        public boolean controlNotificationsEnabled;
        public boolean messageNotificationsEnabled;
        public boolean overlayGranted;
        public boolean overlayReady;
        public boolean overlayVisible;
        public String overlayIssue;
        public boolean messageBannerEnabled;
        public boolean previewEnabled;
        public boolean stopReady;
        public boolean stopPending;
        public long stopSeq;
        public String stopError;
        public boolean cleanupUnconfirmed;
        public int messageUnread;
        public int messageTotal;
        public long messageRevision;
        public String themeMode;
        public boolean resolvedDark;

        public Input() {
        }
    }

    /** 控制视图会话投影；文案字段由 {@code ControlState} 的既有映射提供，不在此重复生成。 */
    static final class SessionView {
        public final String origin;
        public final String agent;
        public final String mode;
        public final String modeLabel;
        public final String state;
        public final String stateLabel;
        public final String startedAt;
        public final String expiresAt;
        public final String endedAt;
        public final String reason;
        public final String reasonLabel;

        public SessionView(String origin, String agent, String mode, String modeLabel, String state,
                String stateLabel, String startedAt, String expiresAt, String endedAt, String reason,
                String reasonLabel) {
            this.origin = origin;
            this.agent = agent;
            this.mode = mode;
            this.modeLabel = modeLabel;
            this.state = state;
            this.stateLabel = stateLabel;
            this.startedAt = startedAt;
            this.expiresAt = expiresAt;
            this.endedAt = endedAt;
            this.reason = reason;
            this.reasonLabel = reasonLabel;
        }
    }

    /** 当前设备工作位置与展示标签，不含节点、坐标、输入正文或命令。 */
    static class WorkView extends ControlCopy.WorkView {
        public final String kindLabel;
        public final String appKindLabel;
        public final String phaseLabel;
        public final String targetRoleLabel;

        public WorkView(String operationId, String kind, String kindLabel, String appKind,
                String appKindLabel, String phase, String phaseLabel) {
            this(new ControlCopy.WorkView(operationId, kind, appKind, phase, null, null, null,
                    null, null, null, null, null, null, null, null, null, null),
                    kindLabel, appKindLabel, phaseLabel);
        }

        public WorkView(ControlCopy.WorkView work, String kindLabel, String appKindLabel,
                String phaseLabel) {
            super(work);
            this.kindLabel = kindLabel;
            this.appKindLabel = appKindLabel;
            this.phaseLabel = phaseLabel;
            this.targetRoleLabel = work.targetRole == null ? null : ControlCopy.roleLabel(
                    work.targetRole, "tap".equals(work.action) || "long_press".equals(work.action)
                            || "double_tap".equals(work.action) || "pinch".equals(work.action));
        }
    }

    /** 已完成的设备操作及其受控结果。 */
    static final class LastWorkView extends WorkView {
        public final String status;
        public final String statusLabel;
        public final String detail;
        public final String detailLabel;
        public final Integer exitCode;
        public final String summary;
        public final String finishedAt;

        public LastWorkView(ControlCopy.LastWorkView last, String kindLabel, String appKindLabel,
                String phaseLabel) {
            super(last, kindLabel, appKindLabel, phaseLabel);
            this.status = last.status;
            this.statusLabel = ControlCopy.lastWorkStatusLabel(last.status);
            this.detail = last.detail;
            this.detailLabel = ControlCopy.lastWorkDetailLabel(last);
            this.exitCode = last.exitCode;
            this.summary = ControlCopy.lastWorkSummary(last);
            this.finishedAt = last.finishedAt;
        }
    }

    /** 最低收尾摘要：整体状态与四项分项分别表达，不合并成单一「已清理」。 */
    static final class CleanupView {
        public final String state;
        public final String stateLabel;
        public final String execution;
        public final String tasks;
        public final String recents;
        public final String display;

        public CleanupView(String state, String stateLabel, String execution, String tasks,
                String recents, String display) {
            this.state = state;
            this.stateLabel = stateLabel;
            this.execution = execution;
            this.tasks = tasks;
            this.recents = recents;
            this.display = display;
        }
    }

    /** 一块屏幕的物理参数；{@code generation} 是显示代次，前端只做短显示。 */
    static final class DisplayView {
        public final int displayId;
        public final int width;
        public final int height;
        public final int densityDpi;
        public final int rotation;
        public final String generation;

        public DisplayView(int displayId, int width, int height, int densityDpi, int rotation,
                String generation) {
            this.displayId = displayId;
            this.width = width;
            this.height = height;
            this.densityDpi = densityDpi;
            this.rotation = rotation;
            this.generation = generation;
        }
    }

    /**
     * 自部署监督器投影的受控视图。字段只承载受控枚举/布尔/数值/受控短码，
     * 令牌、文件路径、配置正文与异常原文都没有入口；序列化时还会再过
     * {@link SelfDeployUi} 的状态与故障码白名单。
     */
    static final class SelfDeployView {
        public final boolean published;
        public final boolean backgroundWanted;
        public final boolean configReady;
        public final boolean rotating;
        public final String faultCode;
        public final String shizukuState;
        public final boolean shizukuUserService;
        public final String shizukuBridge;
        public final String shizukuMode;
        public final String serviceState;
        public final int serviceRetries;
        public final String serviceFault;
        public final boolean serviceRetryable;
        public final String mcpState;
        public final int mcpRetries;
        public final String mcpFault;
        public final boolean mcpRetryable;

        public SelfDeployView(boolean published, boolean backgroundWanted, boolean configReady,
                boolean rotating, String faultCode, String shizukuState, boolean shizukuUserService,
                String shizukuBridge, String shizukuMode, String serviceState, int serviceRetries,
                String serviceFault, boolean serviceRetryable, String mcpState, int mcpRetries,
                String mcpFault, boolean mcpRetryable) {
            this.published = published;
            this.backgroundWanted = backgroundWanted;
            this.configReady = configReady;
            this.rotating = rotating;
            this.faultCode = faultCode;
            this.shizukuState = shizukuState;
            this.shizukuUserService = shizukuUserService;
            this.shizukuBridge = shizukuBridge;
            this.shizukuMode = shizukuMode;
            this.serviceState = serviceState;
            this.serviceRetries = serviceRetries;
            this.serviceFault = serviceFault;
            this.serviceRetryable = serviceRetryable;
            this.mcpState = mcpState;
            this.mcpRetries = mcpRetries;
            this.mcpFault = mcpFault;
            this.mcpRetryable = mcpRetryable;
        }

        static SelfDeployView unpublished() {
            return new SelfDeployView(false, false, false, false, null,
                    SelfDeployUi.STATE_UNKNOWN, false, SelfDeployUi.STATE_UNKNOWN,
                    SelfDeployStatus.Shizuku.MODE_UNKNOWN,
                    SelfDeployUi.STATE_UNKNOWN, 0, null, false,
                    SelfDeployUi.STATE_UNKNOWN, 0, null, false);
        }
    }

    /**
     * 受控状态判定，优先级从高到低：后台未运行 → 停止待同步 → 失鲜 → 核验中 → 不可用 →
     * 会话准备/结束/有效+有工作/有效无工作 → 待命。前端只据该枚举决定视觉。
     */
    static String statusKind(Input input) {
        if (input == null || !input.backgroundRunning) {
            return KIND_INACTIVE;
        }
        if (input.stopPending) {
            return KIND_STOP_PENDING;
        }
        if (!input.fresh) {
            return KIND_STALE;
        }
        if (AVAILABILITY_RECOVERING.equals(input.availabilityState)) {
            return KIND_RECOVERING;
        }
        if (AVAILABILITY_BLOCKED.equals(input.availabilityState)) {
            return KIND_BLOCKED;
        }
        if (input.session != null) {
            String state = input.session.state;
            if (SESSION_STARTING.equals(state)) {
                return KIND_STARTING;
            }
            if (SESSION_ENDED.equals(state)) {
                return KIND_ENDED;
            }
            if (SESSION_ACTIVE.equals(state)) {
                return input.work != null ? KIND_WORKING : KIND_ACTIVE_IDLE;
            }
        }
        return KIND_STANDBY;
    }

    /**
     * 语义色：待命/未启动/已结束中性，红色为停止与不可用，琥珀为核验中，蓝色为进行中，
     * 绿色为会话有效空闲；主屏共享是共享资源，中性色与绿色一律升为琥珀警戒色。
     */
    static String tone(Input input) {
        String kind = statusKind(input);
        String tone;
        if (KIND_STOP_PENDING.equals(kind)
                || KIND_STALE.equals(kind)
                || KIND_BLOCKED.equals(kind)) {
            tone = TONE_RED;
        } else if (KIND_RECOVERING.equals(kind)) {
            tone = TONE_AMBER;
        } else if (KIND_STARTING.equals(kind) || KIND_WORKING.equals(kind)) {
            tone = TONE_BLUE;
        } else if (KIND_ACTIVE_IDLE.equals(kind)) {
            tone = TONE_GREEN;
        } else {
            tone = TONE_NEUTRAL;
        }
        String selectedMode = input == null ? null : input.selectedMode;
        if ((TONE_NEUTRAL.equals(tone) || TONE_GREEN.equals(tone))
                && MODE_PRIMARY.equals(selectedMode)) {
            return TONE_AMBER;
        }
        return tone;
    }

    /** 脉冲只表达「正在进行、尚未落定」：设备操作、会话准备、停止待同步。 */
    static boolean pulse(Input input) {
        String kind = statusKind(input);
        return KIND_WORKING.equals(kind)
                || KIND_STARTING.equals(kind)
                || KIND_STOP_PENDING.equals(kind);
    }

    /** 单行紧凑 JSON；键名、嵌套与类型固定，值为 null 的键输出 {@code null} 而不是省略。 */
    static String snapshotJson(Input input) {
        Input view = input == null ? new Input() : input;
        StringBuilder out = new StringBuilder(768);
        Json root = new Json(out);
        root.number("bridgeVersion", BRIDGE_VERSION);
        root.string("appVersion", view.appVersion);
        root.string("contractVersion", view.contractVersion);
        root.string("statusKind", statusKind(view));
        root.string("tone", tone(view));
        root.bool("pulse", pulse(view));
        root.string("primaryText", view.primaryText);
        root.string("heroSubline", view.heroSubline);
        root.string("overlayProgress", view.overlayProgress);
        appendConnection(root, view);
        appendMode(root, view);
        appendControl(root, view);
        appendSelfDeploy(root, view);
        appendLocal(root, view);
        Json messages = root.child("messages");
        messages.number("unread", view.messageUnread);
        messages.number("total", view.messageTotal);
        messages.number("revision", view.messageRevision);
        messages.end();
        Json theme = root.child("theme");
        theme.string("mode", ThemeLogic.normalize(view.themeMode));
        theme.bool("resolvedDark", view.resolvedDark);
        theme.end();
        root.end();
        return out.toString();
    }

    /**
     * 运行详情「复制摘要」：固定六组（连接/会话/设备操作/资源清理/本机能力/屏幕）受控纯文本，
     * 以 {@code \n} 分隔且无结尾空行。字段缺失写「无」或「未知」，不省略整行。
     */
    static String runtimeSummary(Input input) {
        Input view = input == null ? new Input() : input;
        int ageSec = ageSeconds(view);
        StringBuilder out = new StringBuilder(512);
        appendConnectionLine(out, view, ageSec);
        out.append('\n');
        appendSessionLine(out, view);
        out.append('\n');
        appendWorkLine(out, view);
        out.append('\n');
        appendCleanupLine(out, view);
        out.append('\n');
        appendLocalLine(out, view);
        out.append('\n');
        appendDisplayLine(out, view);
        return out.toString();
    }

    // ---------------------------------------------------------------- JSON 段落

    private static void appendConnection(Json root, Input view) {
        Json connection = root.child("connection");
        connection.bool("connected", view.connected);
        connection.bool("fresh", view.fresh);
        connection.string("title", view.connectionTitle);
        connection.string("detail", view.connectionDetail);
        connection.number("ageSec", ageSeconds(view));
        connection.string("serviceInstanceId", view.serviceInstanceId);
        connection.end();
    }

    private static void appendMode(Json root, Input view) {
        Json mode = root.child("mode");
        mode.string("selected", view.selectedMode);
        mode.string("selectedLabel", view.selectedModeLabel);
        mode.bool("ready", view.modeReady);
        appendOptionalDisplay(mode, "display", view.display);
        appendOptionalDisplay(mode, "primaryDisplay", view.primaryDisplay);
        mode.string("displayError", view.displayError);
        mode.end();
    }

    private static void appendOptionalDisplay(Json parent, String key, DisplayView display) {
        if (display == null) {
            parent.nullValue(key);
            return;
        }
        Json node = parent.child(key);
        node.number("displayId", display.displayId);
        node.number("width", display.width);
        node.number("height", display.height);
        node.number("densityDpi", display.densityDpi);
        node.number("rotation", display.rotation);
        node.string("generation", display.generation);
        node.end();
    }

    private static void appendControl(Json root, Input view) {
        Json control = root.child("control");
        if (!view.fresh) {
            // 失鲜后清空控制投影与历史摘要，防止前端展示缓存。
            control.nullValue("availability");
            control.nullValue("session");
            control.nullValue("work");
            control.nullValue("lastWork");
            control.nullValue("lastWorkFocus");
            control.nullValue("cleanup");
            control.nullValue("lastEndedSessionSummary");
            control.nullValue("lastObservedWorkSummary");
            control.end();
            return;
        }
        if (view.availabilityState == null) {
            control.nullValue("availability");
        } else {
            Json availability = control.child("availability");
            availability.string("state", view.availabilityState);
            availability.string("reason", view.availabilityReason);
            availability.string("label", view.availabilityLabel);
            availability.end();
        }
        if (view.session == null) {
            control.nullValue("session");
        } else {
            Json session = control.child("session");
            session.string("origin", view.session.origin);
            session.string("agent", view.session.agent);
            session.string("mode", view.session.mode);
            session.string("modeLabel", view.session.modeLabel);
            session.string("state", view.session.state);
            session.string("stateLabel", view.session.stateLabel);
            session.string("startedAt", view.session.startedAt);
            session.string("expiresAt", view.session.expiresAt);
            session.string("endedAt", view.session.endedAt);
            session.string("reason", view.session.reason);
            session.string("reasonLabel", view.session.reasonLabel);
            session.end();
        }
        if (view.work == null) {
            control.nullValue("work");
        } else {
            Json work = control.child("work");
            appendWorkFields(work, view.work);
            // 只读进度轨阶段：受控五值，供控制 App 首卡投影；不进入 lastWork 与摘要。
            work.string("phaseStage", ControlCopy.phaseStage(view.work.phase));
            work.end();
        }
        LastWorkView last = view.lastWork;
        if (last == null) {
            control.nullValue("lastWork");
        } else {
            Json lastWork = control.child("lastWork");
            appendWorkFields(lastWork, last);
            lastWork.string("status", last.status);
            lastWork.string("statusLabel", last.statusLabel);
            lastWork.string("detail", last.detail);
            lastWork.string("detailLabel", last.detailLabel);
            lastWork.optionalNumber("exitCode", last.exitCode);
            lastWork.string("summary", last.summary);
            lastWork.string("finishedAt", last.finishedAt);
            lastWork.end();
        }
        control.string("lastWorkFocus", view.lastWorkFocus);
        if (view.cleanup == null) {
            control.nullValue("cleanup");
        } else {
            Json cleanup = control.child("cleanup");
            cleanup.string("state", view.cleanup.state);
            cleanup.string("stateLabel", view.cleanup.stateLabel);
            cleanup.string("execution", view.cleanup.execution);
            cleanup.string("tasks", view.cleanup.tasks);
            cleanup.string("recents", view.cleanup.recents);
            cleanup.string("display", view.cleanup.display);
            cleanup.end();
        }
        control.string("lastEndedSessionSummary", view.lastEndedSessionSummary);
        control.string("lastObservedWorkSummary", view.lastObservedWorkSummary);
        control.end();
    }

    private static void appendWorkFields(Json json, WorkView work) {
        json.string("operationId", work.operationId);
        json.string("kind", work.kind);
        json.string("kindLabel", work.kindLabel);
        json.string("appKind", work.appKind);
        json.string("appKindLabel", work.appKindLabel);
        json.string("phase", work.phase);
        json.string("phaseLabel", work.phaseLabel);
        json.string("action", work.action);
        json.string("target", work.target);
        json.string("targetRole", work.targetRole);
        json.string("targetRoleLabel", work.targetRoleLabel);
        json.string("direction", work.direction);
        json.string("amount", work.amount);
        json.string("key", work.key);
        json.optionalNumber("textLen", work.textLen);
        json.optionalBool("autoSubmit", work.autoSubmit);
        json.string("submitTarget", work.submitTarget);
        json.optionalNumber("commandLen", work.commandLen);
        json.optionalNumber("timeoutSec", work.timeoutSec);
        json.optionalNumber("count", work.count);
        json.optionalBool("withImage", work.withImage);
    }

    /**
     * 自部署层：与引擎 control 层并列，不覆盖 statusKind/tone，也不进入主文案。
     * 所有字符串在写出前都经过 {@link SelfDeployUi} 白名单，固定 URL 只取本地常量。
     */
    private static void appendSelfDeploy(Json root, Input view) {
        SelfDeployView deploy = view == null ? null : view.selfDeploy;
        boolean published = deploy != null && deploy.published;
        Json node = root.child("selfDeploy");
        node.bool("published", published);
        node.bool("backgroundWanted", published && deploy.backgroundWanted);
        node.bool("configReady", published && deploy.configReady);
        node.bool("rotating", published && deploy.rotating);
        String faultCode = published ? SelfDeployUi.fault(deploy.faultCode) : null;
        node.string("faultCode", faultCode);
        node.string("faultLabel", SelfDeployUi.faultLabel(faultCode));
        node.string("mcpUrl", SelfDeployUi.MCP_URL);
        node.string("httpUrl", SelfDeployUi.HTTP_URL);

        Json shizuku = node.child("shizuku");
        String shizukuState = published
                ? SelfDeployUi.shizukuState(deploy.shizukuState) : SelfDeployUi.STATE_UNKNOWN;
        String bridge = published
                ? SelfDeployUi.bridge(deploy.shizukuBridge) : SelfDeployUi.STATE_UNKNOWN;
        shizuku.string("state", shizukuState);
        shizuku.string("stateLabel", SelfDeployUi.shizukuStateLabel(shizukuState));
        shizuku.bool("userService", published && deploy.shizukuUserService);
        shizuku.string("bridge", bridge);
        shizuku.string("bridgeLabel", SelfDeployUi.bridgeLabel(bridge));
        String mode = published && view.backgroundRunning && deploy.backgroundWanted
                && deploy.shizukuUserService && SelfDeployStatus.SHIZUKU_READY.equals(shizukuState)
                ? SelfDeployUi.shizukuMode(deploy.shizukuMode) : SelfDeployStatus.Shizuku.MODE_UNKNOWN;
        shizuku.string("mode", mode);
        shizuku.string("modeLabel", SelfDeployUi.shizukuModeLabel(mode));
        shizuku.end();

        appendRole(node, "service", published, deploy == null ? null : deploy.serviceState,
                deploy == null ? 0 : deploy.serviceRetries,
                deploy == null ? null : deploy.serviceFault,
                deploy != null && deploy.serviceRetryable);
        appendRole(node, "mcp", published, deploy == null ? null : deploy.mcpState,
                deploy == null ? 0 : deploy.mcpRetries,
                deploy == null ? null : deploy.mcpFault,
                deploy != null && deploy.mcpRetryable);
        node.end();
    }

    private static void appendRole(Json parent, String key, boolean published, String rawState,
            int rawRetries, String rawFault, boolean rawRetryable) {
        String state = published ? SelfDeployUi.roleState(rawState) : SelfDeployUi.STATE_UNKNOWN;
        String fault = published ? SelfDeployUi.fault(rawFault) : null;
        Json role = parent.child(key);
        role.string("state", state);
        role.string("stateLabel", SelfDeployUi.roleStateLabel(state));
        role.number("retries", published ? Math.max(0, Math.min(5, rawRetries)) : 0);
        role.string("fault", fault);
        role.string("faultLabel", SelfDeployUi.faultLabel(fault));
        role.bool("retryable", published && SelfDeployStatus.ROLE_FAILED.equals(state)
                && rawRetryable);
        role.end();
    }

    private static void appendLocal(Json root, Input view) {
        Json local = root.child("local");
        local.bool("backgroundRunning", view.backgroundRunning);
        local.bool("notificationPermissionGranted", view.notificationPermissionGranted);
        local.bool("controlNotificationsEnabled", view.controlNotificationsEnabled);
        local.bool("messageNotificationsEnabled", view.messageNotificationsEnabled);
        local.bool("overlayGranted", view.overlayGranted);
        local.bool("overlayReady", view.overlayReady);
        local.bool("overlayVisible", view.overlayVisible);
        local.string("overlayIssue", view.overlayIssue);
        local.bool("messageBannerEnabled", view.messageBannerEnabled);
        local.bool("previewEnabled", view.previewEnabled);
        local.bool("stopReady", view.stopReady);
        local.bool("stopPending", view.stopPending);
        local.number("stopSeq", view.stopSeq);
        local.string("stopError", view.stopError);
        local.bool("cleanupUnconfirmed", view.cleanupUnconfirmed);
        local.end();
    }

    // ---------------------------------------------------------------- 摘要段落

    private static void appendConnectionLine(StringBuilder out, Input view, int ageSec) {
        out.append("连接：").append(view.connected ? "已连接" : "未连接");
        if (view.fresh) {
            out.append(" · ").append(ageSec).append(" 秒前成功同步");
        } else {
            // 失鲜不是"未知"以外的任何事实；摘要不写缓存中的 lastSync。
            out.append(" · 状态未知（不沿用缓存）");
        }
        out.append(" · 版本 ").append(textOr(view.appVersion, MISSING));
        out.append(" · 共同契约 ").append(textOr(view.contractVersion, MISSING));
        out.append(" · 实例 ").append(shortInstanceId(view.serviceInstanceId));
    }

    private static void appendSessionLine(StringBuilder out, Input view) {
        out.append("会话：");
        if (!view.fresh) {
            out.append(UNKNOWN).append("（不沿用缓存）");
            return;
        }
        SessionView session = view.session;
        if (session == null) {
            out.append(MISSING)
                    .append(" · 所选模式 ")
                    .append(modeText(view.selectedModeLabel, view.selectedMode));
            return;
        }
        out.append(modeText(session.modeLabel, session.mode));
        out.append(" · ").append(textOr(session.stateLabel, textOr(session.state, UNKNOWN)));
        if (hasText(session.agent)) {
            out.append(" · ").append(oneLine(session.agent));
        }
        if (hasText(session.origin)) {
            out.append(" · 来源 ").append(oneLine(session.origin));
        }
        if (hasText(session.startedAt)) {
            out.append(" · 开始 ").append(oneLine(session.startedAt));
        }
        if (SESSION_ENDED.equals(session.state)) {
            if (hasText(session.endedAt)) {
                out.append(" · 结束 ").append(oneLine(session.endedAt));
            }
        } else if (hasText(session.expiresAt)) {
            out.append(" · 有效至 ").append(oneLine(session.expiresAt));
        }
        if (hasText(session.reasonLabel)) {
            // 只写受控原因标签，不回显服务原始 reason 码值之外的任何文本。
            out.append(" · 原因 ").append(oneLine(session.reasonLabel));
        }
    }

    private static void appendWorkLine(StringBuilder out, Input view) {
        out.append("设备操作：");
        if (!view.fresh) {
            out.append(UNKNOWN).append("（不沿用缓存）");
            return;
        }
        WorkView work = view.work;
        if (work == null) {
            out.append(MISSING);
        } else {
            out.append(textOr(work.kind, UNKNOWN));
            if (hasText(work.appKindLabel)) {
                out.append(" · 应用 ").append(oneLine(work.appKindLabel));
            }
            if (hasText(work.appKind)) {
                out.append(" · 子类 ").append(oneLine(work.appKind));
            }
            out.append(" · 阶段 ").append(textOr(work.phaseLabel, textOr(work.phase, UNKNOWN)));
            if (hasText(work.operationId)) {
                out.append(" · 操作 ").append(oneLine(work.operationId));
            }
        }
        if (view.lastWork != null) {
            appendLastWorkSummary(out, view.lastWork);
        }
    }

    private static void appendLastWorkSummary(StringBuilder out, LastWorkView last) {
        // 首卡摘要会包含目标，复制摘要只取受控动作和结果标签。
        out.append(" · 最近操作 ").append(controlledWorkKind(last.kind))
                .append(" · 动作 ").append(ControlCopy.diagnosticAction(last))
                .append(" · 状态 ").append(last.statusLabel);
        if (last.detailLabel != null) {
            out.append(" · 结果 ").append(last.detailLabel);
        }
        if (last.operationId != null && last.operationId.matches("P[A-Za-z0-9_-]{1,63}")) {
            out.append(" · 操作 ").append(last.operationId);
        }
        if (last.exitCode != null) {
            out.append(" · 退出码 ").append(last.exitCode);
        }
    }

    private static String controlledWorkKind(String kind) {
        switch (kind == null ? "" : kind) {
            case "act":
            case "app":
            case "observe":
            case "snap":
            case "watch":
            case "start":
            case "shell":
            case "wait_for": return kind;
            default: return UNKNOWN;
        }
    }

    private static void appendCleanupLine(StringBuilder out, Input view) {
        out.append("资源清理：");
        if (!view.fresh) {
            out.append(UNKNOWN).append("（不沿用缓存）");
            return;
        }
        CleanupView cleanup = view.cleanup;
        if (cleanup == null) {
            out.append("不适用");
            return;
        }
        out.append(textOr(cleanup.stateLabel, textOr(cleanup.state, UNKNOWN)));
        out.append(" · 执行链 ").append(textOr(cleanup.execution, MISSING));
        out.append(" · 任务 ").append(textOr(cleanup.tasks, MISSING));
        out.append(" · 最近任务 ").append(textOr(cleanup.recents, MISSING));
        out.append(" · 显示 ").append(textOr(cleanup.display, MISSING));
    }

    private static void appendLocalLine(StringBuilder out, Input view) {
        out.append("本机能力：后台 ").append(view.backgroundRunning ? "运行" : "未运行");
        out.append(" · 通知权限 ").append(view.notificationPermissionGranted ? "已授权" : "未授权");
        // 两个通知频道独立透出：任一频道关闭都要能从摘要一眼看出。
        out.append(" · 控制通知 ").append(view.controlNotificationsEnabled ? "开启" : "关闭");
        out.append(" · 消息通知 ").append(view.messageNotificationsEnabled ? "开启" : "关闭");
        out.append(" · 悬浮窗 ").append(overlayText(view));
        out.append(" · 停止 ").append(view.stopPending ? "待同步" : "已同步")
                .append(" · 序号 ").append(view.stopSeq);
        if (!view.stopReady) {
            out.append(" · 停止入口未就绪");
        }
        if (view.cleanupUnconfirmed) {
            out.append(" · 历史清理未确认");
        }
    }

    private static void appendDisplayLine(StringBuilder out, Input view) {
        out.append("屏幕：").append(modeText(view.selectedModeLabel, view.selectedMode));
        out.append(" · 虚拟屏 ").append(displayText(view.display, true));
        out.append(" · 主屏 ").append(displayText(view.primaryDisplay, false));
        out.append(" · 显示错误 ").append(view.displayError == null ? MISSING : "有");
    }

    /** 悬浮窗状态只用本机受控枚举表达；{@code overlayIssue} 原文不进剪贴板。 */
    private static String overlayText(Input view) {
        StringBuilder text = new StringBuilder();
        if (!view.overlayGranted) {
            text.append("未授权");
        } else if (!view.overlayReady) {
            text.append("未就绪");
        } else {
            text.append(view.overlayVisible ? "已显示" : "已就绪（隐藏）");
        }
        if (view.overlayIssue != null) {
            text.append(" · 悬浮问题待处理");
        }
        return text.toString();
    }

    /** 屏幕描述：虚拟屏带旋转与代次，主屏只保留身份、尺寸与密度，避免摘要行过长。 */
    private static String displayText(DisplayView display, boolean withGeneration) {
        if (display == null) {
            return MISSING;
        }
        StringBuilder text = new StringBuilder(48);
        text.append("ID ").append(display.displayId)
                .append(" · ").append(display.width).append('×').append(display.height)
                .append(" · ").append(display.densityDpi).append("dpi");
        if (withGeneration) {
            text.append(" · 旋转 ").append(display.rotation);
            if (hasText(display.generation)) {
                text.append(" · 代次 ").append(truncate(display.generation, 8));
            }
        }
        return text.toString();
    }

    /** 模式名优先用 {@code ControlState} 提供的标签，缺失时回落到协议值的受控短名。 */
    private static String modeText(String label, String mode) {
        if (hasText(label)) {
            return oneLine(label);
        }
        if ("virtual".equals(mode)) {
            return "虚拟屏";
        }
        if (MODE_PRIMARY.equals(mode)) {
            return "主屏共享";
        }
        return hasText(mode) ? oneLine(mode) : MISSING;
    }

    // ---------------------------------------------------------------- 工具

    /** 新鲜时为整数秒（避免毫秒抖动击穿前端去重），失鲜固定 -1。 */
    private static int ageSeconds(Input view) {
        if (!view.fresh) {
            return -1;
        }
        long seconds = view.lastSyncElapsedMs / 1000L;
        if (seconds < 0L) {
            seconds = 0L;
        }
        if (seconds > Integer.MAX_VALUE) {
            seconds = Integer.MAX_VALUE;
        }
        return (int) seconds;
    }

    /** 实例 ID 只露前 8 字符；摘要不承载可用于关联会话或服务的全值。 */
    private static String shortInstanceId(String serviceInstanceId) {
        if (!hasText(serviceInstanceId)) {
            return MISSING;
        }
        return truncate(oneLine(serviceInstanceId), 8);
    }

    private static String truncate(String value, int maxChars) {
        String text = oneLine(value);
        if (text.length() <= maxChars) {
            return text;
        }
        return text.substring(0, maxChars) + "…";
    }

    /** 摘要必须保持一行一组：任意换行/制表都折叠为空格，避免受控字段破坏行结构。 */
    private static String oneLine(String value) {
        if (value == null) {
            return "";
        }
        StringBuilder out = new StringBuilder(value.length());
        for (int i = 0; i < value.length(); i++) {
            char current = value.charAt(i);
            out.append(current == '\n' || current == '\r' || current == '\t' ? ' ' : current);
        }
        return out.toString().trim();
    }

    private static String textOr(String value, String fallback) {
        String text = oneLine(value);
        return text.isEmpty() ? fallback : text;
    }

    private static boolean hasText(String value) {
        return value != null && !oneLine(value).isEmpty();
    }

    /** 单行 JSON 对象写入器：自动补逗号并共享同一个 {@link StringBuilder}，避免手工拼接出错。 */
    private static final class Json {
        private final StringBuilder out;
        private boolean empty = true;

        Json(StringBuilder out) {
            this.out = out;
            out.append('{');
        }

        void string(String key, String value) {
            name(key);
            quoted(out, value);
        }

        void bool(String key, boolean value) {
            name(key);
            out.append(value);
        }

        void number(String key, long value) {
            name(key);
            out.append(value);
        }

        void optionalNumber(String key, Integer value) {
            if (value == null) {
                nullValue(key);
            } else {
                number(key, value);
            }
        }

        void optionalBool(String key, Boolean value) {
            if (value == null) {
                nullValue(key);
            } else {
                bool(key, value);
            }
        }

        void nullValue(String key) {
            name(key);
            out.append("null");
        }

        Json child(String key) {
            name(key);
            return new Json(out);
        }

        void end() {
            out.append('}');
        }

        private void name(String key) {
            if (!empty) {
                out.append(',');
            }
            empty = false;
            out.append('"').append(key).append("\":");
        }
    }

    /**
     * RFC 8259 字符串转义：引号、反斜杠与 {@code \b\f\n\r\t} 用短转义，其余控制字符
     * （小于 0x20 与等于 0x7f）用「反斜杠 + u + 四位小写十六进制」转义，
     * 保证输出永远单行且不会出现未转义换行。{@code null} 输出 JSON {@code null}。
     */
    private static void quoted(StringBuilder out, String value) {
        if (value == null) {
            out.append("null");
            return;
        }
        out.append('"');
        for (int i = 0; i < value.length(); i++) {
            char current = value.charAt(i);
            switch (current) {
                case '"':
                    out.append("\\\"");
                    break;
                case '\\':
                    out.append("\\\\");
                    break;
                case '\b':
                    out.append("\\b");
                    break;
                case '\f':
                    out.append("\\f");
                    break;
                case '\n':
                    out.append("\\n");
                    break;
                case '\r':
                    out.append("\\r");
                    break;
                case '\t':
                    out.append("\\t");
                    break;
                default:
                    if (current < 0x20 || current == 0x7F) {
                        appendUnicodeEscape(out, current);
                    } else {
                        out.append(current);
                    }
                    break;
            }
        }
        out.append('"');
    }

    private static void appendUnicodeEscape(StringBuilder out, char value) {
        out.append("\\u");
        out.append(HEX_DIGITS[(value >> 12) & 0xF]);
        out.append(HEX_DIGITS[(value >> 8) & 0xF]);
        out.append(HEX_DIGITS[(value >> 4) & 0xF]);
        out.append(HEX_DIGITS[value & 0xF]);
    }
}
