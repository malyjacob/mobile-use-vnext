package com.mobileuse.vnext;

/**
 * 悬浮控件精简三态（{@code ball} / {@code edge_handle} / {@code panel}）的纯 Java 决策核心：
 * 旧偏好归一化、面板可选副文案、吸边与拉出阈值、过渡锚点。
 *
 * <p>本类不依赖 {@code android.*} 或服务客户端，输入只有基本类型与受控短字符串，由
 * {@link StatusOverlay} 从 {@link ControlState} 提取后调用，因此可在纯 JVM 单测中覆盖；
 * 界面代码只消费这里的判定结果，不复制第二份阈值或文案规则。
 */
final class OverlayLogic {
    /** 48dp × 48dp 圆形悬浮球。 */
    static final String FORM_BALL = "ball";
    /** 14dp × 60dp 半透明贴边把手。 */
    static final String FORM_EDGE_HANDLE = "edge_handle";
    /** 260dp 宽的极简悬浮面板。 */
    static final String FORM_PANEL = "panel";

    /** 贴边把手宽度（dp）。 */
    static final int EDGE_WIDTH_DP = 14;
    /** 贴边把手高度（dp）。 */
    static final int EDGE_HEIGHT_DP = 60;
    /** 悬浮球边长（dp）。 */
    static final int BALL_SIZE_DP = 48;
    /** 悬浮面板宽度（dp）。 */
    static final int PANEL_WIDTH_DP = 260;
    /** 悬浮球松手位置距左右屏边不超过该距离（dp）即吸边收起。 */
    static final int DOCK_THRESHOLD_DP = 16;
    /** 贴边把手自屏边向屏内拉出超过该距离（dp）即恢复悬浮球。 */
    static final int PULL_OUT_THRESHOLD_DP = 44;
    /** 悬浮面板展开时与可用边界的最小边距（dp）。 */
    static final int PANEL_MARGIN_DP = 12;
    /** 贴边把手恢复悬浮球后与屏边的最小间距（dp），避免松手立即再次吸边。 */
    static final int BALL_EDGE_MARGIN_DP = 20;

    private OverlayLogic() {
    }

    /**
     * 归一化持久化的形态值：{@code bar}/{@code window} 迁移为 {@code panel}，
     * {@code null} 与未知值回退 {@code ball}。读取旧 {@code overlay_ui} 偏好时不得直接
     * 用枚举反序列化，否则升级保留私有数据后首个刷新就会崩溃。
     */
    static String parseForm(String raw) {
        if (FORM_EDGE_HANDLE.equals(raw)) {
            return FORM_EDGE_HANDLE;
        }
        if (FORM_PANEL.equals(raw) || "bar".equals(raw) || "window".equals(raw)) {
            return FORM_PANEL;
        }
        return FORM_BALL;
    }

    /** {@link #panelSubtitle(SubtitleInput)} 的只读输入，由 {@link StatusOverlay} 从快照提取。 */
    static final class SubtitleInput {
        /** 本地停止尚未得到服务确认。 */
        public boolean stopPending;
        /** 停止序号；只在 {@link #stopPending} 时展示。 */
        public long stopSeq;
        /** 上一次停止同步失败，仍在重试。 */
        public boolean stopError;
        /** 连接仍新鲜（{@link ControlState#STALE_AFTER_MS} 内成功同步）。 */
        public boolean fresh;
        /** 后台服务仍在运行。 */
        public boolean backgroundRunning;
        /** 控制可用性状态：{@code ready} / {@code recovering} / {@code blocked} 或 {@code null}。 */
        public String availabilityState;
        /** 已映射为受控短文案的可用性原因。 */
        public String availabilityReasonLabel;
        /** 当前是否存在会话。 */
        public boolean hasSession;
        /** 会话状态：{@code starting} / {@code active} / {@code ended} 或 {@code null}。 */
        public String sessionState;
        /** 会话模式的受控文案（虚拟屏 / 主屏共享）。 */
        public String sessionModeLabel;
        /** 会话来源短文本或 {@code null}。 */
        public String sessionOrigin;
        /** 当前是否存在设备工作。 */
        public boolean hasWork;
        /** 当前选择的是主屏共享模式。 */
        public boolean primaryMode;
        /** 工作类别的受控文案。 */
        public String workText;
        /** 工作阶段的受控文案。 */
        public String phaseLabel;
        /** 面板主标题（{@link ControlState#overlayTitle()}），用于最终去重。 */
        public String title;
    }

    /**
     * 推导面板可选副文案：正常待命（{@code session == null}）、核验中与其它无增量语境返回
     * {@code null}；其余返回最多两行短文案，且绝不等于主标题原文。调用方据 {@code null}
     * 隐藏副文案块，不重复主标题、不堆砌诊断键值。
     */
    static String panelSubtitle(SubtitleInput in) {
        if (in == null) {
            return null;
        }
        if (in.stopPending) {
            return dedupe("序号 " + in.stopSeq
                    + (in.stopError ? " · 同步重试中" : " · 正在同步服务"), in.title);
        }
        if (!in.fresh) {
            return dedupe(in.backgroundRunning ? "连接重试中 · 停止入口仍可用" : "后台未运行",
                    in.title);
        }
        if ("recovering".equals(in.availabilityState)) {
            return null;
        }
        if ("blocked".equals(in.availabilityState)) {
            return hasText(in.availabilityReasonLabel)
                    ? dedupe("原因：" + in.availabilityReasonLabel.trim(), in.title) : null;
        }
        if (!in.hasSession) {
            return null;
        }
        if ("starting".equals(in.sessionState)) {
            return hasText(in.sessionModeLabel)
                    ? dedupe(in.sessionModeLabel + " · 初始化会话", in.title) : null;
        }
        if ("ended".equals(in.sessionState)) {
            return hasText(in.sessionModeLabel)
                    ? dedupe("上次模式：" + in.sessionModeLabel, in.title) : null;
        }
        if (!in.hasWork) {
            StringBuilder summary = new StringBuilder();
            if (hasText(in.sessionModeLabel)) {
                summary.append(in.sessionModeLabel);
            }
            if (hasText(in.sessionOrigin)) {
                if (summary.length() > 0) {
                    summary.append(" · ");
                }
                summary.append("来源 ").append(in.sessionOrigin.trim());
            }
            return dedupe(summary.toString(), in.title);
        }
        StringBuilder workLine = new StringBuilder();
        if (in.primaryMode) {
            workLine.append("主屏共享 · ");
        }
        workLine.append("阶段：").append(hasText(in.workText) ? in.workText.trim() : "执行中");
        String phase = in.phaseLabel != null ? in.phaseLabel.trim() : "";
        if (!phase.isEmpty() && !"未知".equals(phase)) {
            workLine.append("（").append(phase).append("）");
        }
        return dedupe(workLine.toString(), in.title);
    }

    /** 最终守卫：空白结果或与主标题逐字相同的副文案一律不展示。 */
    private static String dedupe(String result, String title) {
        if (!hasText(result) || result.equals(title)) {
            return null;
        }
        return result;
    }

    /** {@code null}、空串与纯空白都视为没有文本。 */
    private static boolean hasText(String value) {
        return value != null && !value.trim().isEmpty();
    }

    /**
     * 悬浮球松手位置落在左右屏边阈值内时返回 true。{@code x}/{@code width}/{@code boundsWidth}
     * 须为同一单位（调用方传 dp 换算后的像素），阈值同样按该单位传入。
     */
    static boolean shouldDock(int x, int width, int boundsWidth, int threshold) {
        return x <= threshold || x + width >= boundsWidth - threshold;
    }

    /** 贴边把手自屏边向屏内拉出的距离严格大于阈值时返回 true（恢复悬浮球）。 */
    static boolean shouldRestoreBall(int inwardDistance, int threshold) {
        return inwardDistance > threshold;
    }

    /**
     * 展开为悬浮面板的过渡锚点：贴靠指定侧并保持当前纵向位置，宽高都保证不越出可用边界。
     * {@code right} 为 true 时贴右边缘，否则贴左边缘。
     */
    static Anchor anchorForTransition(boolean right, int y, int panelWidth, int panelHeight,
            int boundsWidth, int boundsHeight, int margin) {
        // 提案 §5.4 的右贴公式未钳上界；这里按判据 4 追加 [0, boundsWidth - panelWidth]。
        // 空间不足时两侧边距压到可移动宽度一半，保证左右对称、不偏向另一侧。
        int maxX = Math.max(0, boundsWidth - panelWidth);
        int m = Math.max(0, margin);
        int effectiveMargin = maxX < 2 * m ? maxX / 2 : m;
        int x = right
                ? clamp(maxX - effectiveMargin, maxX)
                : clamp(effectiveMargin, maxX);
        int maxY = Math.max(0, boundsHeight - panelHeight);
        return new Anchor(x, clamp(y, maxY));
    }

    /** 面板缩为悬浮球的锚点：贴靠当前侧、保留纵向位置并钳位。 */
    static Anchor ballAnchor(boolean right, int y, int ballSize, int boundsWidth,
            int boundsHeight, int margin) {
        int maxX = Math.max(0, boundsWidth - ballSize);
        int x = right
                ? clamp(boundsWidth - ballSize - margin, maxX)
                : clamp(margin, maxX);
        int maxY = Math.max(0, boundsHeight - ballSize);
        return new Anchor(x, clamp(y, maxY));
    }

    /**
     * 贴边把手向屏内拉出后恢复悬浮球的锚点：以松手横坐标为准，离原贴边一侧至少
     * {@code margin}，纵向保留并钳位。
     */
    static Anchor pulledBallAnchor(boolean right, int releaseX, int y, int ballSize,
            int boundsWidth, int boundsHeight, int margin) {
        int maxX = Math.max(0, boundsWidth - ballSize);
        int x = right
                ? Math.min(releaseX, boundsWidth - ballSize - margin)
                : Math.max(releaseX, margin);
        int maxY = Math.max(0, boundsHeight - ballSize);
        return new Anchor(clamp(x, maxX), clamp(y, maxY));
    }

    /** 把 {@code value} 限制在 {@code [0, max]}；{@code max} 为负时按 0 处理。 */
    static int clamp(int value, int max) {
        int effectiveMax = Math.max(0, max);
        if (value < 0) {
            return 0;
        }
        return Math.min(value, effectiveMax);
    }

    /** 过渡后的窗口左上角（像素）。 */
    static final class Anchor {
        public final int x;
        public final int y;

        Anchor(int x, int y) {
            this.x = x;
            this.y = y;
        }
    }
}
