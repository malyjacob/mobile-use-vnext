package com.mobileuse.vnext;

/**
 * 虚拟屏实时只读预览的纯 Java 决策核心：控制页准入、悬浮窗显隐、本会话代次收起、
 * 三档宽度轮转、等比窗口尺寸与归一化位置钳位。
 *
 * <p>本类不依赖 {@code android.*}，输入只有基本类型与受控短字符串，由
 * {@code MainActivity}、{@code ControlService}、{@code VirtualDisplayPreviewOverlay}
 * 与 {@code VirtualDisplayPreviewActivity} 调用，因此可在纯 JVM 单测中直接覆盖；
 * 界面代码只消费这里的判定结果，不复制第二份阈值、比例公式或轮转规则。
 */
final class PreviewLogic {
    enum StandbyLayout { DETAILED, STACK, ROW, TITLE }

    /** Sizes include scaled text measurements. Keep the bottom-right 22dp grip unobstructed. */
    static StandbyLayout standbyLayout(boolean compact, float width, float height,
            float titleWidth, float lineHeight) {
        if (!compact) {
            if (height > 115 + lineHeight * 2) return StandbyLayout.DETAILED;
            return height >= lineHeight + 50 ? StandbyLayout.STACK : StandbyLayout.TITLE;
        }
        if (height >= 86 + lineHeight) return StandbyLayout.STACK;
        return width >= titleWidth + 58 ? StandbyLayout.ROW : StandbyLayout.TITLE;
    }

    static boolean pulseCursor(boolean empty, boolean visible, boolean interactive,
            boolean animatorsEnabled) {
        return empty && visible && interactive && animatorsEnabled;
    }

    static final long CURSOR_STEP_MS = 125;
    private static final long CURSOR_PERIOD_MS = 2_500;

    /** Sample by elapsed time so a delayed callback skips missed steps instead of catching up. */
    static float cursorAlpha(long elapsedMs) {
        double phase = (elapsedMs % CURSOR_PERIOD_MS) * (2 * Math.PI / CURSOR_PERIOD_MS);
        return (float) (.63 + .37 * Math.cos(phase));
    }

    /** 自由缩放与所有宽度钳位的下限（dp）。 */
    static final int MIN_WIDTH_DP = 96;
    /** 自由缩放与所有宽度钳位的上限（dp）。 */
    static final int MAX_WIDTH_DP = 280;
    /** 外置顶栏高度（dp），不占用画布比例。 */
    static final int TOP_BAR_DP = 28;
    /** 默认小窗宽度（dp），即三档中的「中」。 */
    static final int DEFAULT_WIDTH_DP = 168;
    /** 双击画布循环的小 / 中 / 大三档宽度（dp）。 */
    static final int[] PRESETS_DP = { 116, 168, 224 };
    /** 默认归一化横坐标（右下偏中）。 */
    static final float DEFAULT_X = 0.94f;
    /** 默认归一化纵坐标（右下偏中）。 */
    static final float DEFAULT_Y = 0.56f;

    /** 预览只对虚拟屏模式开放；协议值与 {@link ControlState} 的 {@code selectedMode} 一致。 */
    private static final String MODE_VIRTUAL = "virtual";
    /** 画布高度的硬下限，避免极窄比例或畸形 bounds 得到不可用窗口。 */
    private static final int MIN_CANVAS_HEIGHT_DP = 64;
    /** 窗口与可用边界之间保留的左右/下侧边距（dp）。 */
    private static final int WINDOW_MARGIN_DP = 16;
    /** 画布高度最多占可用高度的比例。 */
    private static final double MAX_CANVAS_HEIGHT_RATIO = 0.74d;
    /** 显示尺寸非法时的回退宽（像素），与常见虚拟屏初始尺寸一致。 */
    private static final int FALLBACK_DISPLAY_WIDTH = 1080;
    /** 显示尺寸非法时的回退高（像素），与常见虚拟屏初始尺寸一致。 */
    private static final int FALLBACK_DISPLAY_HEIGHT = 2400;
    /** 三档轮转的前进阈值：当前宽度至少比目标档窄 4dp 才前进。 */
    private static final int PRESET_ADVANCE_MARGIN_DP = 4;

    private PreviewLogic() {
    }

    /**
     * 当前代次是否已被用户点 {@code ×} 临时收起。只有非 {@code null}、非空且逐字相等的
     * 代次才命中；{@code null} 与空串一律不命中，避免一次异常代次导致跨会话永久隐藏。
     */
    static boolean isDismissedForGeneration(String currentGeneration, String dismissedGeneration) {
        return currentGeneration != null && !currentGeneration.isEmpty()
                && currentGeneration.equals(dismissedGeneration);
    }

    /**
     * 是否允许从控制主页进入独立预览页：必须同时满足开关开启、虚拟屏模式与虚拟屏已创建。
     * 主屏共享无需预览，待命态没有可消费画面。
     */
    static boolean canEnterPreviewPage(boolean enabled, String mode, boolean hasVirtualDisplay) {
        return enabled && MODE_VIRTUAL.equals(mode) && hasVirtualDisplay;
    }

    /**
     * 是否显示主屏悬浮预览窗：在 {@link #canEnterPreviewPage} 之上，还要求悬浮窗权限已授予、
     * 未进入独立预览页（避免双路输出），且当前代次未被临时收起。
     */
    static boolean shouldShowFloatingPreview(boolean enabled, String mode, boolean hasVirtualDisplay,
            String currentGeneration, String dismissedGeneration,
            boolean overlayGranted, boolean previewPageVisible) {
        return canEnterPreviewPage(enabled, mode, hasVirtualDisplay)
                && overlayGranted
                && !previewPageVisible
                && !isDismissedForGeneration(currentGeneration, dismissedGeneration);
    }

    /**
     * 双击画布切到下一档宽度：三档各自先按 {@code maxWidthDp} 钳位（不低于
     * {@link #MIN_WIDTH_DP}），跳向首个满足 {@code currentWidthDp < clamped - 4} 的档位；
     * 全部不满足时回绕到首个钳位档，保证小屏或横屏下不会卡死在最大档。
     */
    static int nextPresetWidth(int currentWidthDp, int maxWidthDp) {
        for (int preset : PRESETS_DP) {
            int clamped = clampPreset(preset, maxWidthDp);
            if (currentWidthDp < clamped - PRESET_ADVANCE_MARGIN_DP) {
                return clamped;
            }
        }
        return clampPreset(PRESETS_DP[0], maxWidthDp);
    }

    /** 把自由缩放/持久化的宽度钳位到 {@code [96, 280]} dp。 */
    static int normalizeWidthDp(int widthDp) {
        return Math.max(MIN_WIDTH_DP, Math.min(MAX_WIDTH_DP, widthDp));
    }

    /**
     * 把持久化的归一化位置钳位到 {@code [0, 1]}。{@code NaN} 无法参与窗口布局，按左/上
     * 边界 {@code 0} 处理；正负无穷分别落入 {@code 1}/{@code 0}。
     */
    static float clampNormalized(float value) {
        if (Float.isNaN(value)) {
            return 0f;
        }
        return Math.max(0f, Math.min(1f, value));
    }

    /**
     * 按虚拟屏原始宽高比计算小窗尺寸：画布最大高
     * {@code max(64, min(floor(boundsHeightDp * 0.74), boundsHeightDp - topBarDp - 16))}，
     * 宽度再受 {@code [minWidth, min(280, boundsWidthDp - 16, floor(maxCanvasH * aspect))]}
     * 约束，先钳位请求宽度，再以 {@code round(w / aspect)} 求画布高。竖屏（或方形）时
     * {@code minWidth = 96}；横屏（{@code displayW > displayH}）时把最小宽度提升为
     * {@code min(maxW, max(96, ceil(64 * aspect)))}，保证 64dp 画布高下限不会把横屏
     * 小窗压扁。显示尺寸非法（宽或高 {@code <= 0}）时回退 {@code 1080×2400}，不把异常比例
     * 带进布局。
     *
     * <p>返回值同时携带 {@code maxWidthDp}（当前边界/比例下的最大可拖动宽度），供
     * {@link #nextPresetWidth} 与拖柄共用，避免两处各算一份上限。
     */
    static WindowSize computeWindowSize(int requestedWidthDp, int displayW, int displayH,
            int boundsWidthDp, int boundsHeightDp, int topBarDp) {
        int safeDisplayW = displayW > 0 ? displayW : FALLBACK_DISPLAY_WIDTH;
        int safeDisplayH = displayH > 0 ? displayH : FALLBACK_DISPLAY_HEIGHT;
        double aspect = (double) safeDisplayW / (double) safeDisplayH;
        int maxCanvasH = Math.max(MIN_CANVAS_HEIGHT_DP, Math.min(
                (int) Math.floor(boundsHeightDp * MAX_CANVAS_HEIGHT_RATIO),
                boundsHeightDp - topBarDp - WINDOW_MARGIN_DP));
        int maxWByHeight = (int) Math.floor(maxCanvasH * aspect);
        int maxW = Math.max(MIN_WIDTH_DP, Math.min(MAX_WIDTH_DP,
                Math.min(boundsWidthDp - WINDOW_MARGIN_DP, maxWByHeight)));
        int minWidth = MIN_WIDTH_DP;
        if (safeDisplayW > safeDisplayH) {
            int heightProtectedWidth = (int) Math.ceil(MIN_CANVAS_HEIGHT_DP * aspect);
            minWidth = Math.min(maxW, Math.max(MIN_WIDTH_DP, heightProtectedWidth));
        }
        int widthDp = Math.max(minWidth, Math.min(maxW, requestedWidthDp));
        int canvasHeightDp = Math.max(MIN_CANVAS_HEIGHT_DP,
                (int) Math.round(widthDp / aspect));
        return new WindowSize(widthDp, canvasHeightDp, canvasHeightDp + topBarDp, maxW);
    }

    /** 单档宽度先钳到 {@code [96, maxWidthDp]}；{@code maxWidthDp < 96} 时按 96 处理。 */
    private static int clampPreset(int presetDp, int maxWidthDp) {
        return Math.max(MIN_WIDTH_DP, Math.min(maxWidthDp, presetDp));
    }

    /**
     * 全屏监控页顶栏的等宽显示规格。仅四项均为正数时展示
     * {@code VD ID <id> · <w>×<h> · <dpi>dpi}，否则回落受控空态文案
     * {@code 虚拟屏未创建}；绝不拼接服务或系统的其它原文。
     */
    static String displaySummary(int displayId, int width, int height, int densityDpi) {
        if (displayId > 0 && width > 0 && height > 0 && densityDpi > 0) {
            return "VD ID " + displayId + " · " + width + "×" + height + " · " + densityDpi + "dpi";
        }
        return "虚拟屏未创建";
    }

    /**
     * 一次窗口尺寸计算的只读结果（dp）。字段不可变，供悬浮窗设置窗口与拖柄上限使用；
     * {@code totalHeightDp} 已含顶栏，{@code maxWidthDp} 是当前边界与比例下的最大画布宽。
     */
    static final class WindowSize {
        final int widthDp;
        final int canvasHeightDp;
        final int totalHeightDp;
        final int maxWidthDp;

        WindowSize(int widthDp, int canvasHeightDp, int totalHeightDp, int maxWidthDp) {
            this.widthDp = widthDp;
            this.canvasHeightDp = canvasHeightDp;
            this.totalHeightDp = totalHeightDp;
            this.maxWidthDp = maxWidthDp;
        }
    }
}
