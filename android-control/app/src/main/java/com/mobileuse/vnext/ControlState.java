package com.mobileuse.vnext;

import java.time.Instant;
import java.util.Locale;

/**
 * 服务在主线程发布的 UI 快照：只含服务投影的 control 与本机事实（模式选择、停止待同步、
 * 连接新鲜度、屏幕与悬浮状态）。主文案映射见 docs/control-protocol.md §5。
 * 不保存第二份会话权威：失鲜后 control 不再参与主文案，也不保留缓存中的“正在运行”。
 */
final class ControlState {
    /** 连续 6 秒没有成功响应即判失鲜；界面进入未知，不沿用缓存 active。 */
    static final long STALE_AFTER_MS = 6000;
    final boolean backgroundRunning;
    final boolean notificationsEnabled;
    // ready 表示悬浮窗口仍已附着且权限可用；visible 另行表示当前是否实际显示。
    final boolean overlayReady;
    final boolean overlayVisible;
    final String overlayIssue;
    final boolean stopReady;
    final boolean stopPending;
    final long stopSeq;
    final String stopError;
    final String selectedMode;
    // 与同步请求相同：本地停止未确认时模式不就绪。
    final boolean modeReady;
    final VirtualDisplayHost.Descriptor primaryDisplay;
    final VirtualDisplayHost.Descriptor display;
    final String displayError;
    /** App 仍持有退休尝试的收尾事实；只用于详情，不覆盖当前会话或模式文案。 */
    final boolean cleanupUnconfirmed;
    final boolean connected;
    final long lastSyncElapsedMs;
    final String connectionTitle;
    final String connectionDetail;
    /** 最近一次成功同步的控制视图；serviceInstanceId 为空表示本 App 实例从未同步成功。 */
    final String serviceInstanceId;
    final ServiceClient.ControlView control;
    /** App 私有消息存储的未读数，供悬浮入口与通知入口共用同一快照。 */
    final int unreadMessages;
    /** 只读展示用：最近一次观察到的已结束会话摘要，不参与主文案、授权或准入。 */
    final String lastEndedSessionSummary;
    /** 只读展示用：最近一次观察到的设备工作摘要，不参与主文案、授权或准入。 */
    final String lastObservedWorkSummary;
    /**
     * App 本机自部署监督器投影：Shizuku、两个 Go 角色与配置/轮换事实分层展示。
     * 它不是引擎准入层，也不参与 {@link #primaryText()} 或会话判定。
     */
    final SelfDeployStatus selfDeploy;

    ControlState(boolean backgroundRunning, boolean notificationsEnabled, boolean overlayReady,
            boolean overlayVisible, String overlayIssue, boolean stopReady,
            boolean stopPending, long stopSeq, String stopError,
            String selectedMode, VirtualDisplayHost.Descriptor primaryDisplay,
            VirtualDisplayHost.Descriptor display, String displayError, boolean cleanupUnconfirmed,
            boolean connected, long lastSyncElapsedMs,
            String connectionTitle, String connectionDetail, String serviceInstanceId,
            ServiceClient.ControlView control, int unreadMessages,
            String lastEndedSessionSummary, String lastObservedWorkSummary) {
        this(backgroundRunning, notificationsEnabled, overlayReady, overlayVisible, overlayIssue,
                stopReady, stopPending, stopSeq, stopError, selectedMode, primaryDisplay, display,
                displayError, cleanupUnconfirmed, connected, lastSyncElapsedMs, connectionTitle,
                connectionDetail, serviceInstanceId, control, unreadMessages,
                lastEndedSessionSummary, lastObservedWorkSummary, SelfDeployStatus.inactive());
    }

    ControlState(boolean backgroundRunning, boolean notificationsEnabled, boolean overlayReady,
            boolean overlayVisible, String overlayIssue, boolean stopReady,
            boolean stopPending, long stopSeq, String stopError,
            String selectedMode, VirtualDisplayHost.Descriptor primaryDisplay,
            VirtualDisplayHost.Descriptor display, String displayError, boolean cleanupUnconfirmed,
            boolean connected, long lastSyncElapsedMs,
            String connectionTitle, String connectionDetail, String serviceInstanceId,
            ServiceClient.ControlView control, int unreadMessages,
            String lastEndedSessionSummary, String lastObservedWorkSummary,
            SelfDeployStatus selfDeploy) {
        this.backgroundRunning = backgroundRunning;
        this.notificationsEnabled = notificationsEnabled;
        this.overlayReady = overlayReady;
        this.overlayVisible = overlayVisible;
        this.overlayIssue = overlayIssue;
        this.stopReady = stopReady;
        this.stopPending = stopPending;
        this.stopSeq = stopSeq;
        this.stopError = stopError;
        this.selectedMode = selectedMode;
        this.modeReady = !stopPending;
        this.primaryDisplay = primaryDisplay;
        this.display = display;
        this.displayError = displayError;
        this.cleanupUnconfirmed = cleanupUnconfirmed;
        this.connected = connected;
        this.lastSyncElapsedMs = lastSyncElapsedMs;
        this.connectionTitle = connectionTitle;
        this.connectionDetail = connectionDetail;
        this.serviceInstanceId = serviceInstanceId;
        this.control = control;
        this.unreadMessages = unreadMessages;
        this.lastEndedSessionSummary = lastEndedSessionSummary;
        this.lastObservedWorkSummary = lastObservedWorkSummary;
        this.selfDeploy = selfDeploy == null ? SelfDeployStatus.inactive() : selfDeploy;
    }

    static ControlState inactive() {
        return new ControlState(false, false, false, false, null, false, false, 0, null,
                ServiceClient.MODE_VIRTUAL, null, null, null, false,
                false, -1, "后台未启动", "点击“启动后台”后持续同步；离开页面不影响服务。", null, null,
                0, null, null, SelfDeployStatus.inactive());
    }

    /** 连接失鲜或协议失败后不再使用缓存 control；只有新鲜成功响应才可回答服务事实。 */
    boolean fresh() {
        return connected && control != null && lastSyncElapsedMs >= 0
                && lastSyncElapsedMs <= STALE_AFTER_MS;
    }

    ServiceClient.Session session() {
        return fresh() ? control.session : null;
    }

    ServiceClient.Work work() {
        return fresh() ? control.work : null;
    }

    ServiceClient.LastWork lastWork() {
        return fresh() ? control.lastWork : null;
    }

    ServiceClient.Cleanup cleanup() {
        return fresh() ? control.cleanup : null;
    }

    String availability() {
        return fresh() ? control.availability.state : null;
    }

    String availabilityReason() {
        return fresh() ? control.availability.reason : null;
    }

    String statusKind() {
        ServiceClient.Session session = session();
        return ControlCopy.statusKind(backgroundRunning, stopPending, fresh(), availability(),
                session == null ? null : session.state, work() != null);
    }

    String primaryText() {
        return ControlCopy.primaryText(statusKind(), stopPending, primaryMode(), workView(work()));
    }

    String heroSubline() {
        ServiceClient.Session session = session();
        return ControlCopy.heroSubline(statusKind(), stopPending, primaryMode(), stopSeq, stopError,
                availabilityReason(), session == null ? null : session.reason, workView(work()),
                lastWork() != null);
    }

    String lastWorkFocus() {
        return ControlCopy.lastWorkFocus(lastWorkView(lastWork()), statusKind());
    }

    boolean primaryMode() {
        ServiceClient.Session session = session();
        return ServiceClient.MODE_PRIMARY.equals(session == null ? selectedMode : session.mode);
    }

    static ControlCopy.WorkView workView(ServiceClient.Work work) {
        return work == null ? null : new ControlCopy.WorkView(work.operationId, work.kind, work.appKind,
                work.phase, work.action, work.target, work.targetRole, work.direction, work.amount,
                work.key, work.textLen, work.autoSubmit, work.submitTarget, work.commandLen, work.timeoutSec,
                work.count, work.withImage);
    }

    static ControlCopy.LastWorkView lastWorkView(ServiceClient.LastWork last) {
        return last == null ? null : new ControlCopy.LastWorkView(workView(last), last.status, last.detail,
                last.exitCode, last.finishedAt);
    }

    /** 常驻通知与悬浮入口共用的短文案；与主文案同一事实来源。 */
    String summary() {
        return primaryText();
    }

    /** 原生兜底壳的自部署分层行；与 Web 接入卡片同一份受控投影，不含令牌。 */
    String selfDeployLine() {
        if (!backgroundRunning) {
            return SelfDeployUi.summary(SelfDeployStatus.inactive());
        }
        // 前台服务已运行但监督器尚未发布第一帧时，不谎报“后台未运行”。
        if (!selfDeploy.backgroundWanted) {
            return "自部署：正在启动";
        }
        return SelfDeployUi.summary(selfDeploy);
    }

    /** 接入卡片「查看/复制」是否具备本机前提：后台运行、配置就绪且未在轮换。 */
    boolean accessTokenReady() {
        return backgroundRunning && selfDeploy.configReady && !selfDeploy.rotating;
    }

    boolean activeSession() {
        ServiceClient.Session session = session();
        return session != null && "active".equals(session.state);
    }

    /** 悬浮标题与首卡使用相同文案。 */
    String overlayTitle() {
        return primaryText();
    }

    /** 供运行详情使用的进度行，不显示节点、坐标、输入正文或命令。 */
    String overlayProgress() {
        if (stopPending || !fresh() || control.session == null) {
            return primaryText();
        }
        ServiceClient.Work work = control.work;
        if (work == null) {
            return "阶段：空闲";
        }
        return "阶段：" + workText(work) + phaseSuffix(work.phase);
    }

    /**
     * 悬浮球与预览小窗共用的两字短状态。只依赖同一份本机/服务快照事实，
     * 不新增判据，也不把服务原文回显到界面或日志。
     */
    String compactStatus() {
        if (stopPending) {
            return "停中";
        }
        if (!fresh()) {
            return "断线";
        }
        if (cleanupRisk()) {
            return "清理";
        }
        if ("recovering".equals(availability())) {
            return "核验";
        }
        if ("blocked".equals(availability())) {
            return "阻塞";
        }
        ServiceClient.Session session = session();
        if (session == null) {
            return "待命";
        }
        if ("starting".equals(session.state)) {
            return "准备";
        }
        if ("ended".equals(session.state)) {
            return "结束";
        }
        return work() == null ? "空闲" : "运行";
    }

    /**
     * Retired cleanup never rewrites a fresh current projection. The compatibility method
     * only lets local history mark an otherwise stale/unknown view.
     */
    boolean cleanupRisk() {
        return cleanupUnconfirmed && !fresh();
    }

    /** 选择值和会话 mode 都已在协议/Intent 边界校验；各入口统一使用可辨认的模式名称。 */
    static String modeLabel(String mode) {
        return ServiceClient.MODE_PRIMARY.equals(mode) ? "主屏共享" : "虚拟屏";
    }

    static String availabilityLabel(String state) {
        if ("ready".equals(state)) {
            return "就绪";
        }
        if ("recovering".equals(state)) {
            return "核验中";
        }
        if ("blocked".equals(state)) {
            return "不可用";
        }
        return "未知";
    }

    static String sessionStateLabel(String state) {
        if ("starting".equals(state)) {
            return "正在准备";
        }
        if ("active".equals(state)) {
            return "会话有效";
        }
        if ("ended".equals(state)) {
            return "已结束";
        }
        return "未知";
    }

    /**
     * work.kind 只有类别；app 类别再按可选 app_kind 收窄为受控短文案。
     * 未知类别或未知子类不展开任何执行材料，统一显示通用文案。
     */
    static String workText(ServiceClient.Work work) {
        if (work == null) {
            return "正在执行其他设备操作";
        }
        if ("act".equals(work.kind)) {
            return "正在操作";
        }
        if ("observe".equals(work.kind)) {
            return "正在观察";
        }
        if ("snap".equals(work.kind)) {
            return "正在截图";
        }
        if ("watch".equals(work.kind)) {
            return "正在连续观察画面";
        }
        if ("shell".equals(work.kind)) {
            return "正在执行命令";
        }
        if ("wait_for".equals(work.kind)) {
            return "正在等待界面";
        }
        if ("app".equals(work.kind)) {
            return "app · " + appKindText(work.appKind);
        }
        return "正在执行其他设备操作";
    }

    /** app 的七个受控子类；缺失、未知或非受控取值一律回落为通用“应用操作”。 */
    static String appKindText(String appKind) {
        if (!hasText(appKind)) {
            return "应用操作";
        }
        switch (appKind.trim()) {
            case "find": return "查找应用";
            case "list": return "列出任务";
            case "open": return "打开应用";
            case "claim": return "认领任务";
            case "handoff": return "交还任务";
            case "close": return "关闭窗口";
            case "kill": return "终止进程";
            default: return "应用操作";
        }
    }

    static String phaseSuffix(String phase) {
        String label = phaseLabel(phase);
        return "未知".equals(label) ? "" : "（" + label + "）";
    }

    /**
     * 阶段只映射受控短码；未知阶段显示通用文案，不回显服务原文。
     *
     * 服务端的普通工作相态带工具前缀（例如 wait_for.poll / wait_for.capture /
     * wait_for.commit 与既有的 captureAndPublish 内部 .tree/.project/.image）。
     * 前缀表把已知前缀收敛到同一组受控文案，未列出的前缀仍然回落“未知”。
     */
    static String phaseLabel(String phase) {
        if (!hasText(phase)) {
            return "未知";
        }
        String trimmed = phase.trim();
        switch (trimmed) {
            case "admitted": return "已接纳";
            case "dispatch": return "已派发";
            case "capture": return "采集中";
            case "observe": return "后置观察";
            case "read": return "读取中";
            case "running": return "运行中";
            case "finished": return "已结束";
            default: return prefixedPhaseLabel(trimmed);
        }
    }

    /**
     * 已知工作前缀到受控阶段文案的映射；后缀只收窄文案，不参与授权。
     *
     * 服务端的普通工作相态有两种形态：裸短码（`admitted`、`read`、`capture` 等）与
     * `<tool>.<step>`（工具名或工具名加子步骤，例如 `act.settle.tree`、`app.open.capture`、
     * `wait_for.poll`）。这里按最后一个点把相态拆成前缀与步骤，只对已知前缀给出文案，
     * 未列出的前缀或步骤一律回落“未知”，不回显服务原文。
     */
    private static String prefixedPhaseLabel(String phase) {
        int dot = phase.lastIndexOf('.');
        if (dot <= 0 || dot == phase.length() - 1) {
            return "未知";
        }
        String prefix = phase.substring(0, dot);
        String step = phase.substring(dot + 1);
        if (hasPhasePrefix(prefix, "wait_for") || hasPhasePrefix(prefix, "act.wait")) {
            switch (step) {
                case "poll": return "等待条件";
                case "capture":
                case "tree":
                case "image":
                case "project":
                case "baseline": return "验证采集";
                case "commit": return "提交观察";
                default: return "未知";
            }
        }
        if (hasPhasePrefix(prefix, "snap")) {
            switch (step) {
                case "capture": return "读取屏幕";
                case "image": return "读取截图";
                case "commit": return "提交截图";
                default: return "未知";
            }
        }
        if (hasPhasePrefix(prefix, "watch")) {
            switch (step) {
                case "capture": return "连续采集中";
                case "image": return "拼图编码";
                case "commit": return "提交画面";
                default: return "未知";
            }
        }
        if (hasPhasePrefix(prefix, "observe") || hasPhasePrefix(prefix, "act") ||
                hasPhasePrefix(prefix, "start") || hasPhasePrefix(prefix, "open_app") ||
                hasPhasePrefix(prefix, "app") || hasPhasePrefix(prefix, "shell")) {
            switch (step) {
                case "capture": return "采集中";
                case "tree": return "读取节点树";
                case "image": return "读取截图";
                case "project": return "构造公开树";
                case "commit": return "提交观察";
                case "settle": return "等待稳定";
                case "read": return "读取中";
                case "baseline": return "基线确认";
                case "revalidate": return "确认目标";
                case "dispatch": return "已派发";
                case "post_observation": return "后置观察";
                case "preparing": return "准备中";
                case "running": return "运行中";
                case "terminating": return "结束中";
                default: return "未知";
            }
        }
        return "未知";
    }

    /** 阶段前缀匹配工具名本身或其子步骤（`app` 也匹配 `app.open`）。 */
    private static boolean hasPhasePrefix(String prefix, String tool) {
        return prefix.equals(tool) || prefix.startsWith(tool + ".");
    }

    /** 只读展示：已结束会话的简短摘要，不参与主文案、授权或准入。 */
    static String historySession(ServiceClient.Session session) {
        if (session == null) {
            return null;
        }
        StringBuilder summary = new StringBuilder(modeLabel(session.mode))
                .append(" · ").append(sessionStateLabel(session.state));
        if (hasText(session.agent)) {
            summary.append(" · ").append(session.agent.trim());
        }
        if (hasText(session.endedAt)) {
            summary.append(" · 结束 ").append(timeLabel(session.endedAt));
        }
        if (hasText(session.reason)) {
            summary.append(" · ").append(reasonLabel(session.reason.trim()));
        }
        return summary.toString();
    }

    /** 只读展示：最近一次设备工作摘要，不参与主文案、授权或准入。 */
    static String historyWork(ServiceClient.Work work) {
        if (work == null) {
            return null;
        }
        return workText(work) + " · 阶段 " + phaseLabel(work.phase);
    }

    /** 最近一步的排障摘要只展示受控动作及结果，不记录目标。 */
    static String historyLastWork(ServiceClient.LastWork last) {
        if (last == null) {
            return null;
        }
        ControlCopy.LastWorkView view = lastWorkView(last);
        String status = ControlCopy.lastWorkStatusLabel(view.status);
        String detail = ControlCopy.lastWorkDetailLabel(view);
        return workText(last) + " · " + ControlCopy.diagnosticAction(view) + " · " + status
                + (detail == null || status.equals(detail) ? "" : " · " + detail)
                + " · 阶段 " + phaseLabel(last.phase);
    }

    static String cleanupLabel(String value) {
        if ("complete".equals(value) || "confirmed".equals(value)) {
            return "已确认";
        }
        if ("not_applicable".equals(value)) {
            return "不适用";
        }
        if ("pending".equals(value) || "in_progress".equals(value)) {
            return "进行中";
        }
        if ("unconfirmed".equals(value) || "unknown".equals(value)) {
            return "未确认";
        }
        if ("failed".equals(value)) {
            return "失败";
        }
        return "未确认";
    }

    /** 只映射已知受控短码，未知值统一显示“其他原因”，不回显服务原文。 */
    static String reasonLabel(String reason) {
        return ControlCopy.reasonLabel(reason);
    }

    private static boolean hasText(String value) {
        return value != null && !value.trim().isEmpty();
    }

    /** 只用于服务公布时间的用户可读呈现；内容来自服务 RFC3339 文本，不重新解释语义。 */
    static String timeLabel(String value) {
        if (!hasText(value)) {
            return "—";
        }
        try {
            return Instant.parse(value.trim()).toString().replace('T', ' ').replace("Z", " UTC");
        } catch (RuntimeException invalidTime) {
            return "—";
        }
    }

    static String sequenceLabel(long seq) {
        return String.format(Locale.CHINA, "%d", seq);
    }
}
