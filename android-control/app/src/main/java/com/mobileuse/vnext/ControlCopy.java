package com.mobileuse.vnext;

import java.util.regex.Pattern;

/** 首卡、悬浮面板和常驻通知共用的受控文案。 */
final class ControlCopy {
    private static final Pattern WHITESPACE = Pattern.compile("[\\p{Z}\\s\\u0085]+");
    // HTTP 停止错误可在本机说明后另附一行服务错误码，仅供排障。
    private static final Pattern STOP_DIAGNOSTIC_CODE = Pattern.compile("\\n[a-zA-Z_][a-zA-Z0-9_.-]{0,79}\\z");

    private ControlCopy() {
    }

    static class WorkView {
        public final String operationId;
        public final String kind;
        public final String appKind;
        public final String phase;
        public final String action;
        public final String target;
        public final String targetRole;
        public final String direction;
        public final String amount;
        public final String key;
        public final Integer textLen;
        public final Boolean autoSubmit;
        public final String submitTarget;
        public final Integer commandLen;
        public final Integer timeoutSec;
        public final Integer count;
        public final Boolean withImage;

        WorkView(String operationId, String kind, String appKind, String phase, String action,
                String target, String targetRole, String direction, String amount, String key,
                Integer textLen, Boolean autoSubmit, String submitTarget, Integer commandLen,
                Integer timeoutSec, Integer count, Boolean withImage) {
            this.operationId = operationId;
            this.kind = kind;
            this.appKind = appKind;
            this.phase = phase;
            this.action = action;
            this.target = sanitizeTarget(target, ControlWireRules.MAX_TARGET_RUNES);
            this.targetRole = targetRole;
            this.direction = direction;
            this.amount = amount;
            this.key = key;
            this.textLen = textLen;
            this.autoSubmit = autoSubmit;
            this.submitTarget = sanitizeTarget(submitTarget, ControlWireRules.MAX_SUBMIT_TARGET_RUNES);
            this.commandLen = commandLen;
            this.timeoutSec = timeoutSec;
            this.count = count;
            this.withImage = withImage;
        }

        WorkView(WorkView work) {
            this(work.operationId, work.kind, work.appKind, work.phase, work.action, work.target,
                    work.targetRole, work.direction, work.amount, work.key, work.textLen,
                    work.autoSubmit, work.submitTarget, work.commandLen, work.timeoutSec, work.count,
                    work.withImage);
        }
    }

    static final class LastWorkView extends WorkView {
        public final String status;
        public final String detail;
        public final Integer exitCode;
        public final String finishedAt;

        LastWorkView(WorkView work, String status, String detail, Integer exitCode, String finishedAt) {
            super(work);
            this.status = status;
            this.detail = detail;
            this.exitCode = exitCode;
            this.finishedAt = finishedAt;
        }
    }

    static String statusKind(boolean backgroundRunning, boolean stopPending, boolean fresh,
            String availabilityState, String sessionState, boolean hasWork) {
        if (!backgroundRunning) return "inactive";
        if (stopPending) return "stop_pending";
        if (!fresh) return "stale";
        if ("recovering".equals(availabilityState)) return "recovering";
        if ("blocked".equals(availabilityState)) return "blocked";
        if ("starting".equals(sessionState)) return "starting";
        if ("ended".equals(sessionState)) return "ended";
        if ("active".equals(sessionState)) return hasWork ? "working" : "active_idle";
        return "standby";
    }

    static String primaryText(String statusKind, boolean stopPending, boolean primaryMode,
            WorkView work) {
        if (stopPending || "stop_pending".equals(statusKind)) return "正在停止 Agent 操作";
        switch (enumValue(statusKind)) {
            case "inactive": return "后台服务未启动";
            case "stale": return "服务连接中断";
            case "recovering": return "正在恢复服务状态";
            case "blocked": return "暂时无法控制设备";
            case "starting": return primaryMode ? "正在准备主屏控制" : "正在准备虚拟屏";
            case "working": return workTitle(work);
            case "active_idle": return "Agent 运行中 · 等待下一步";
            case "ended": return "Agent 会话已结束";
            default: return primaryMode ? "主屏共享 · 待命" : "虚拟屏 · 待命";
        }
    }

    static String overlayTitle(String statusKind, boolean stopPending, boolean primaryMode,
            WorkView work) {
        return primaryText(statusKind, stopPending, primaryMode, work);
    }

    static String heroSubline(String statusKind, boolean stopPending, boolean primaryMode, long stopSeq,
            String stopError, String availabilityReason, String endReason, WorkView work,
            boolean hasLastWork) {
        if (stopPending || "stop_pending".equals(statusKind)) {
            String error = stopError == null ? null : singleLine(DiagnosticTextRedactor.redact(
                    STOP_DIAGNOSTIC_CODE.matcher(stopError).replaceFirst("")));
            String progress = "inactive".equals(statusKind)
                    ? "后台未运行，重启后台后将继续同步停止" : "正在通知服务停止并释放控制";
            return "序号 " + stopSeq + " · " + (error == null ? progress : error);
        }
        switch (enumValue(statusKind)) {
            case "inactive": return "点击底部「启动后台服务」后即可连接使用";
            case "stale": return "正在等待本机服务恢复同步，状态暂不可确认";
            case "recovering": return "正在核验当前屏幕与控制能力";
            case "blocked": return singleLine(availabilityReason) == null
                    ? "请查看上方提示" : "原因：" + reasonLabel(availabilityReason);
            case "standby": return primaryMode ? "共享当前主屏，Agent 启动后将直接操作" : null;
            case "starting": return primaryMode
                    ? "正在连接主屏并读取初始界面" : "正在创建独立虚拟屏并读取初始界面";
            case "working": return workDetailLine(work);
            case "active_idle": return hasLastWork ? null : "会话已就绪，等待 Agent 发起操作";
            case "ended": return reasonLabel(endReason);
            default: return null;
        }
    }

    static String lastWorkFocus(LastWorkView last, String statusKind) {
        return focusLine(lastWorkSummary(last), statusKind);
    }

    static String focusLine(String summary, String statusKind) {
        if (summary == null) return null;
        switch (enumValue(statusKind)) {
            case "working": return "上一步：" + summary;
            case "active_idle": return "刚刚：" + summary;
            case "ended": return "最后操作：" + summary;
            default: return null;
        }
    }

    static String workTitle(WorkView work) {
        return "正在" + actionText(work, true);
    }

    static String workDetailLine(WorkView work) {
        if (work == null) return null;
        switch (enumValue(work.kind)) {
            case "act":
                if ("text".equals(work.action)) {
                    String detail = textDetail(work);
                    if (detail != null) return detail;
                }
                if ("act.revalidate".equals(work.phase)) return "正在确认目标";
                if ("act.wait.poll".equals(work.phase)) return "正在等待操作后的界面";
                if ("act.wait.capture".equals(work.phase) || "act.wait.tree".equals(work.phase)
                        || "act.wait.image".equals(work.phase) || "act.wait.project".equals(work.phase)
                        || "act.wait.baseline".equals(work.phase)) return "正在读取操作后的界面";
                if ("act.capture".equals(work.phase) || "act.post_observation".equals(work.phase)
                        || "act.settle".equals(work.phase)
                        || (work.phase != null && work.phase.startsWith("act.settle."))) {
                    return "正在等待操作后界面稳定";
                }
                return null;
            case "shell":
                String permission = "root".equals(work.action) ? "Root 权限" : "Shell 权限";
                String length = work.commandLen == null ? "" : " · " + work.commandLen + " 字符";
                return permission + length + " · " + shellPhase(work.phase);
            case "wait_for":
                return work.timeoutSec == null ? null : "最多等待 " + work.timeoutSec + " 秒";
            case "watch":
                return work.count == null ? null : "采样 " + work.count + " 帧";
            default: return null;
        }
    }

    static String lastWorkSummary(LastWorkView last) {
        if (last == null) return null;
        String detail = lastWorkDetailLabel(last);
        String parameter = lastWorkParameterSummary(last);
        StringBuilder summary = new StringBuilder(actionText(last, true));
        if (parameter != null) summary.append(" · ").append(parameter);
        summary.append(" · ").append(detail == null ? lastWorkStatusLabel(last.status) : detail);
        return summary.toString();
    }

    /**
     * 已完成操作的受控参数摘要：只含字符数/提交方式等数字与闭合词，不含输入或命令正文。
     * 动作本身已表达「清空」时不再重复「清空内容」。
     */
    private static String lastWorkParameterSummary(LastWorkView last) {
        if ("act".equals(last.kind) && "text".equals(last.action)) {
            return textParameterSummary(last, false);
        }
        if ("shell".equals(last.kind) && last.commandLen != null) {
            return last.commandLen + " 字符";
        }
        return null;
    }

    static String lastWorkStatusLabel(String status) {
        switch (enumValue(status)) {
            case "succeeded": return "已完成";
            case "partial": return "部分完成";
            case "uncertain": return "结果待确认";
            case "cancelled": return "已取消";
            case "failed": return "未完成";
            default: return "状态未知";
        }
    }

    static String lastWorkDetailLabel(LastWorkView last) {
        if (last == null || singleLine(last.detail) == null) return null;
        switch (last.detail) {
            case "effect_observed": return "scroll".equals(last.action) ? "页面已滚动" : "页面已变化";
            case "effect_not_observed": return "scroll".equals(last.action) ? "未见页面滚动" : "未见变化";
            case "effect_unknown": return "变化未确认";
            case "wait_matched": return "已匹配";
            case "wait_stable": return "界面已稳定";
            case "wait_elapsed": return "定时等待结束";
            case "wait_timeout": return "等待超时";
            case "shell_exited":
                if (last.exitCode == null) return "已退出";
                return last.exitCode == 0 ? "正常结束" : "退出码 " + last.exitCode;
            case "shell_timeout": return "执行超时";
            case "shell_cancelled": return "已取消";
            case "shell_not_started": return "未启动";
            case "shell_unknown": return "状态未知";
            case "device_busy": return "设备忙，未执行";
            case "session_ended": return "会话已结束";
            case "stopped":
            case "control_revoked": return "已被停止";
            case "permission_denied":
            case "shizuku_unavailable": return "权限受限";
            case "app_not_found": return "未找到目标应用";
            default: return "操作失败";
        }
    }

    static String roleLabel(String role, boolean tapLike) {
        switch (enumValue(role)) {
            case "button": return "按钮";
            case "input": return "输入框";
            case "checkbox": return "复选框";
            case "radio": return "单选框";
            case "switch": return "开关";
            case "toggle": return "切换按钮";
            case "scroll": return "滚动区域";
            case "text": return "文本";
            case "image": return "图片";
            case "group": return "分组";
            case "view": return "控件";
            case "root": return "页面内容";
            default: return tapLike ? "屏幕位置" : "控件";
        }
    }

    static String sanitizeTarget(String target, int maxRunes) {
        String label = DiagnosticTextRedactor.redact(singleLine(target));
        if (label == null || maxRunes <= 0) return null;
        if (label.codePointCount(0, label.length()) <= maxRunes) return label;
        return label.substring(0, label.offsetByCodePoints(0, maxRunes - 1)) + "…";
    }

    /** 复制摘要复用动作映射，省略目标和等待查询词。 */
    static String diagnosticAction(WorkView work) {
        return actionText(work, false);
    }

    private static String actionText(WorkView work, boolean displayTarget) {
        if (work == null) return "执行设备操作";
        String target = displayTarget ? work.target : null;
        switch (enumValue(work.kind)) {
            case "act": return actText(work, target);
            case "app": return appText(work.appKind, target, work.count);
            case "wait_for": return waitText(work.action);
            case "observe":
                String action = "wait".equals(work.action) ? "等待后观察界面" : "观察当前界面";
                return Boolean.TRUE.equals(work.withImage) ? action + "并截图" : action;
            case "snap": return "截取当前画面";
            case "watch": return "连续观察画面";
            case "start": return "primary".equals(work.action) ? "初始化主屏画面" : "初始化会话画面";
            case "shell": return "root".equals(work.action) ? "执行 Root 命令" : "执行受管命令";
            default: return "执行设备操作";
        }
    }

    private static String actText(WorkView work, String target) {
        switch (enumValue(work.action)) {
            case "tap":
            case "long_press":
                String verb = "tap".equals(work.action) ? "点击" : "长按";
                return verb + (target == null ? roleLabel(work.targetRole, true) : quote(target));
            case "double_tap":
                return "双击" + (target == null ? "屏幕" : quote(target));
            case "pinch":
                return "双指缩放" + pinchSummary(work.direction, work.amount);
            case "text":
                if (Integer.valueOf(0).equals(work.textLen)) {
                    return "清空" + (target == null ? "输入框" : quote(target));
                }
                return target == null ? "输入文字" : "向" + quote(target) + "输入";
            case "scroll": return directionLabel(work.direction) + amountLabel(work.amount);
            case "swipe": return directionLabel(work.direction) + "滑动屏幕";
            case "key": return keyAction(work.key);
            default: return "操作";
        }
    }

    private static String textDetail(WorkView work) {
        return textParameterSummary(work, true);
    }

    /** 双指缩放的受控方向与幅度摘要：只使用 direction/amount 两个既有字段。 */
    private static String pinchSummary(String direction, String amount) {
        String directionLabel = null;
        switch (enumValue(direction)) {
            case "expand": directionLabel = "张开"; break;
            case "contract": directionLabel = "收拢"; break;
            default: break;
        }
        String amountLabel = null;
        switch (enumValue(amount)) {
            case "small": amountLabel = "小幅"; break;
            case "normal": amountLabel = "常规"; break;
            default: break;
        }
        if (directionLabel == null && amountLabel == null) {
            return "";
        }
        StringBuilder suffix = new StringBuilder("（").append(
                directionLabel == null ? "" : directionLabel);
        if (directionLabel != null && amountLabel != null) {
            suffix.append(" · ");
        }
        suffix.append(amountLabel == null ? "" : amountLabel).append("）");
        return suffix.toString();
    }

    /** 输入参数摘要；命令/输入正文永不进入该串。 */
    private static String textParameterSummary(WorkView work, boolean includeClear) {
        if (work.textLen == null) return null;
        java.util.ArrayList<String> parts = new java.util.ArrayList<>();
        if (work.textLen != 0) {
            parts.add("输入 " + work.textLen + " 字");
        } else if (includeClear) {
            parts.add("清空内容");
        }
        if (Boolean.TRUE.equals(work.autoSubmit)) {
            parts.add(work.submitTarget == null
                    ? "并提交" : "将点击" + quote(work.submitTarget) + "提交");
        } else if (Boolean.FALSE.equals(work.autoSubmit)) {
            parts.add("不提交");
        }
        return parts.isEmpty() ? null : String.join(" · ", parts);
    }

    private static String directionLabel(String direction) {
        switch (enumValue(direction)) {
            case "up": return "向上";
            case "down": return "向下";
            case "left": return "向左";
            case "right": return "向右";
            default: return "";
        }
    }

    private static String amountLabel(String amount) {
        switch (enumValue(amount)) {
            case "step": return "微调";
            case "half": return "半屏滑动";
            case "page": return "翻页";
            case "full": return "整屏滚动";
            default: return "滚动页面";
        }
    }

    private static String keyAction(String key) {
        String value = enumValue(key);
        if ("APP_SWITCH".equals(value)) {
            return "切换最近任务";
        }
        String combination = keyCombinationAction(value);
        if (combination != null) {
            return combination;
        }
        String label = keyLabel(value);
        return label == null ? "按键" : "按" + label;
    }

    /**
     * Renders one canonical {@code MOD+...+KEY} control summary. Only strictly
     * ordered, unique modifiers and an admitted main key are accepted; the two
     * system keys never take modifiers, and a pure SHIFT alphanumeric summary
     * must have been reduced to CHAR/DIGIT. Every other shape falls through to
     * the generic label, so the original text is never echoed back.
     */
    private static String keyCombinationAction(String value) {
        String[] parts = value.split("\\+", -1);
        if (parts.length < 2 || parts.length > 5) {
            return null;
        }
        StringBuilder text = new StringBuilder("按 ");
        int previousRank = -1;
        for (int i = 0; i < parts.length - 1; i++) {
            int rank = keyModifierRank(parts[i]);
            if (rank < 0 || rank <= previousRank) {
                return null;
            }
            previousRank = rank;
            text.append(keyModifierLabel(parts[i])).append('+');
        }
        String key = parts[parts.length - 1];
        if ("HOME".equals(key) || "APP_SWITCH".equals(key)) {
            return null;
        }
        if (parts.length == 2 && previousRank == 2 && isSingleLetterOrDigit(key)) {
            return null;
        }
        String mainKey = keyCombinationKeyLabel(key);
        if (mainKey == null) {
            return null;
        }
        return text.append(mainKey).toString();
    }

    private static int keyModifierRank(String modifier) {
        switch (modifier) {
            case "CTRL": return 0;
            case "ALT": return 1;
            case "SHIFT": return 2;
            case "META": return 3;
            default: return -1;
        }
    }

    private static String keyModifierLabel(String modifier) {
        switch (modifier) {
            case "CTRL": return "Ctrl";
            case "ALT": return "Alt";
            case "SHIFT": return "Shift";
            case "META": return "Meta";
            default: return null;
        }
    }

    private static String keyCombinationKeyLabel(String key) {
        switch (key) {
            case "BACK": return "返回";
            case "HOME": return "桌面";
            case "ENTER": return "Enter";
            case "DEL": return "退格";
            case "TAB": return "Tab";
            case "ESCAPE": return "退出";
            case "DPAD_UP": return "方向上键";
            case "DPAD_DOWN": return "方向下键";
            case "DPAD_LEFT": return "方向左键";
            case "DPAD_RIGHT": return "方向右键";
            case "DPAD_CENTER": return "确认";
            case "FORWARD_DEL": return "向前删除";
            case "MOVE_HOME": return "移至行首";
            case "MOVE_END": return "移至行尾";
            case "PAGE_UP": return "向上翻页";
            case "PAGE_DOWN": return "向下翻页";
            case "SPACE": return "空格";
            case "MENU": return "菜单";
            case "SEARCH": return "搜索";
            case "COPY": return "复制";
            case "CUT": return "剪切";
            case "PASTE": return "粘贴";
            case "APP_SWITCH": return "最近任务";
            default:
                return isSingleLetterOrDigit(key) ? key : null;
        }
    }

    private static String keyLabel(String key) {
        switch (key) {
            case "BACK": return "返回键";
            case "HOME": return "桌面键";
            case "ENTER": return "回车键";
            case "DEL": return "退格键";
            case "TAB": return " Tab 键";
            case "ESCAPE": return "退出键";
            case "DPAD_UP": return "方向上键";
            case "DPAD_DOWN": return "方向下键";
            case "DPAD_LEFT": return "方向左键";
            case "DPAD_RIGHT": return "方向右键";
            case "DPAD_CENTER": return "确认键";
            case "FORWARD_DEL": return "向前删除键";
            case "MOVE_HOME": return "移至行首键";
            case "MOVE_END": return "移至行尾键";
            case "PAGE_UP": return "向上翻页键";
            case "PAGE_DOWN": return "向下翻页键";
            case "SPACE": return "空格键";
            case "MENU": return "菜单键";
            case "SEARCH": return "搜索键";
            case "COPY": return "复制键";
            case "CUT": return "剪切键";
            case "PASTE": return "粘贴键";
            case "CHAR": return "字符键";
            case "DIGIT": return "数字键";
            default: return null;
        }
    }

    private static boolean isSingleLetterOrDigit(String key) {
        if (key == null || key.length() != 1) {
            return false;
        }
        char value = key.charAt(0);
        return (value >= 'A' && value <= 'Z') || (value >= '0' && value <= '9');
    }

    private static String appText(String appKind, String target, Integer count) {
        switch (enumValue(appKind)) {
            case "open": return target == null ? "打开应用" : "打开 " + target;
            case "claim": return "移入 " + (target == null ? "应用窗口" : target) + " 至虚拟屏";
            case "handoff": return "交还 " + (target == null ? "应用窗口" : target) + " 至主屏";
            case "close":
                if (count != null && count > 1) {
                    return target == null ? "关闭 " + count + " 个应用窗口"
                            : "关闭 " + target + " 的 " + count + " 个窗口";
                }
                return target == null ? "关闭应用窗口" : "关闭 " + target + " 窗口";
            case "kill": return target == null ? "强停应用" : "强停 " + target;
            case "find": return target == null ? "查找应用" : "查找应用" + quote(target);
            case "list": return "读取当前窗口列表";
            default: return "操作应用";
        }
    }

    private static String waitText(String action) {
        switch (enumValue(action)) {
            case "exists": return "等待目标出现";
            case "absent": return "等待目标消失";
            case "unique": return "等待唯一目标满足条件";
            case "stable": return "等待界面稳定";
            case "elapsed": return "定时等待";
            default: return "等待界面";
        }
    }

    private static String shellPhase(String phase) {
        switch (enumValue(phase)) {
            case "shell.preparing":
            case "admitted": return "准备中";
            case "shell.dispatch": return "已派发";
            case "shell.running": return "运行中";
            case "shell.terminating": return "结束中";
            default: return "进度待确认";
        }
    }

    /**
     * 只读进度轨阶段：把受控 {@code work.phase} 白名单映射为
     * {@code admitted | dispatch | execute | commit | unknown} 五值之一。
     *
     * <p>映射只用于显示：不参与授权、停止或完成判定；未知相态一律回落
     * {@code "unknown"}，绝不回显服务原文。工具前缀集合与
     * {@link ControlState#phaseLabel} 保持同源，保证每个工具的时间轴单调向前。
     */
    static String phaseStage(String phase) {
        if (phase == null || phase.trim().isEmpty()) {
            return "unknown";
        }
        String p = phase.trim();
        switch (p) {
            case "admitted": return "admitted";
            case "dispatch": return "dispatch";
            case "read":
            case "capture":
            case "observe":
            case "running": return "execute";
            case "finished": return "commit";
            default: break;
        }
        int dot = p.lastIndexOf('.');
        if (dot <= 0 || dot == p.length() - 1) {
            return "unknown";
        }
        String prefix = p.substring(0, dot);
        String step = p.substring(dot + 1);
        if (hasToolPrefix(prefix, "wait_for") || hasToolPrefix(prefix, "act.wait")) {
            switch (step) {
                case "poll":
                case "capture":
                case "tree":
                case "image":
                case "project":
                case "baseline": return "execute";
                case "commit": return "commit";
                default: return "unknown";
            }
        }
        if (hasToolPrefix(prefix, "snap") || hasToolPrefix(prefix, "watch")) {
            switch (step) {
                case "capture":
                case "image": return "execute";
                case "commit": return "commit";
                default: return "unknown";
            }
        }
        if (hasToolPrefix(prefix, "observe") || hasToolPrefix(prefix, "act")
                || hasToolPrefix(prefix, "start") || hasToolPrefix(prefix, "open_app")
                || hasToolPrefix(prefix, "app") || hasToolPrefix(prefix, "shell")) {
            switch (step) {
                case "preparing": return "admitted";
                case "revalidate":
                case "dispatch": return "dispatch";
                case "capture":
                case "tree":
                case "image":
                case "project":
                case "settle":
                case "read":
                case "baseline":
                case "post_observation":
                case "running":
                case "terminating": return "execute";
                case "commit": return "commit";
                default: return "unknown";
            }
        }
        return "unknown";
    }

    /** 阶段前缀匹配工具名本身或其子步骤（`app` 也匹配 `app.open`）。 */
    private static boolean hasToolPrefix(String prefix, String tool) {
        return prefix.equals(tool) || prefix.startsWith(tool + ".");
    }

    static String reasonLabel(String reason) {
        switch (enumValue(reason).trim()) {
            case "user_stop": return "用户停止";
            case "mode_changed": return "用户已切换屏幕模式";
            case "client_cancelled": return "Agent 主动取消";
            case "client_released": return "Agent 正常释放";
            case "lease_expired": return "会话租约到期";
            case "session_expired": return "会话已过期";
            case "session_closed": return "会话已释放";
            case "session_cancelled": return "会话已取消";
            case "session_failed": return "会话执行失败";
            case "control_unavailable": return "控制 App 不可用";
            case "device_unavailable": return "设备连接不可用";
            case "display_unavailable": return "目标屏幕不可用";
            case "display_changed": return "目标屏幕状态已变化";
            case "display_in_use": return "虚拟屏幕已被占用";
            case "display_command_timeout": return "虚拟屏幕命令超时";
            case "application_moved": return "目标应用已离开会话屏幕";
            case "control_ui_on_virtual_display": return "控制界面仅可驻留主屏";
            case "observation_failed": return "屏幕观察失败";
            case "action_result_uncertain": return "动作结果不确定";
            case "operation_cancelled": return "操作已取消";
            case "cleanup_pending": return "资源清理未完成";
            case "cleanup_unconfirmed": return "资源清理未确认";
            case "ledger_unavailable": return "账本不可用";
            case "shell_pending": return "受管命令正在收尾";
            case "control_sync_pending": return "等待控制端同步";
            case "stop_unavailable": return "停止入口不可用";
            case "mode_not_selected": return "尚未选择屏幕模式";
            case "device_not_interactive": return "设备未唤醒";
            case "device_locked": return "设备已锁定";
            case "old_resource_unconfirmed": return "旧资源未确认";
            case "no_display_recorded": return "缺少显示记录";
            case "recovery_pending": return "恢复核验未完成";
            case "contract_mismatch": return "共同契约版本不匹配";
            default: return "其他原因";
        }
    }

    static String singleLine(String text) {
        if (text == null) return null;
        String line = WHITESPACE.matcher(text).replaceAll(" ").trim();
        return line.isEmpty() ? null : line;
    }

    private static String quote(String text) {
        return "「" + text + "」";
    }

    private static String enumValue(String value) {
        return value == null ? "" : value;
    }
}
