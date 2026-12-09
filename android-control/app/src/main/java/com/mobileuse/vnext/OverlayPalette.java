package com.mobileuse.vnext;

import java.util.Locale;

/**
 * 原生悬浮窗、全屏监控页与原生回退层共用的纯 Java 调色板：以
 * {@code (resolvedDark, tone, stopPending)} 为输入给出一整套不透明 ARGB 色值。
 *
 * <p>职责边界：只做「设计 Token → 具体色值」的映射与合成，不持有窗口、不构造
 * {@code GradientDrawable}、不读写偏好；Android 侧把返回值直接塞进
 * {@code Drawable}/{@code TextView}，因此本类可在纯 JDK 环境单测对比度。
 *
 * <p>色值全部取自
 * {@code maintenance/proposals/control-app-telemetry-console/preview/index.html}
 * 的 Zinc 设计 Token（浅色与深色各一套）。预览里的描边与语义淡底是带 alpha 的
 * {@code rgba(...)}，而悬浮窗 {@code GradientDrawable} 需要不透明底色，这里统一按
 * 「淡色叠在实际底色上」合成，并在注释里保留原始 Token 与权重，所有 {@link Colors}
 * 输出 alpha 固定 {@code 0xFF}。
 *
 * <p>禁用态：{@code stopPending} 时停止按钮改用 {@code --surface-3} 底 + 主文字色
 * 30% 合成的前景色、描边与禁用底同色（视觉无边），与可点状态的红底红字明显不同，
 * 且与卡片底色的对比度低于 3.0，让"正在停止、不要再点"在视觉上无需额外文字即可辨认。
 */
final class OverlayPalette {
    /** Agent 设备操作进行中、主要强调。 */
    static final String TONE_BLUE = "blue";
    /** 会话有效空闲、系统就绪。 */
    static final String TONE_GREEN = "green";
    /** 主屏共享警戒、核验中、非致命提醒。 */
    static final String TONE_AMBER = "amber";
    /** 停止、停止待同步、控制不可用、连接失鲜。 */
    static final String TONE_RED = "red";
    /** 待命、后台未启动、已结束摘要。 */
    static final String TONE_NEUTRAL = "neutral";

    // ---- 浅色 Token（预览 .light 块） ----
    private static final int LIGHT_SURFACE_0 = 0xFFFAFAFA;      // --bg: #FAFAFA
    private static final int LIGHT_SURFACE = 0xFFFFFFFF;        // --surface: #FFFFFF
    private static final int LIGHT_SURFACE_2 = 0xFFF4F4F5;      // --surface-2: #F4F4F5
    private static final int LIGHT_SURFACE_3 = 0xFFE4E4E7;      // --surface-3: #E4E4E7
    private static final int LIGHT_TEXT = 0xFF18181B;           // --text: #18181B
    private static final int LIGHT_TEXT_2 = 0xFF52525B;         // --text-2: #52525B
    private static final int LIGHT_TEXT_3 = 0xFF6B6B74;         // --text-3: #6B6B74
    private static final int LIGHT_BLUE = 0xFF2563EB;           // --blue: #2563EB
    private static final int LIGHT_GREEN = 0xFF16A34A;          // --green: #16A34A
    private static final int LIGHT_AMBER = 0xFFD97706;          // --amber: #D97706
    private static final int LIGHT_RED = 0xFFDC2626;            // --red: #DC2626
    private static final int LIGHT_NEUTRAL = 0xFF71717A;        // --neutral: #71717A
    private static final int LIGHT_RED_INK = 0xFFB91C1C;        // --red-ink

    // ---- 深色 Token（预览 .dark 块） ----
    private static final int DARK_SURFACE_0 = 0xFF09090B;       // --bg: #09090B
    private static final int DARK_SURFACE = 0xFF111113;         // --surface: #111113
    private static final int DARK_SURFACE_2 = 0xFF18181B;       // --surface-2: #18181B
    private static final int DARK_SURFACE_3 = 0xFF27272A;       // --surface-3: #27272A
    private static final int DARK_TEXT = 0xFFFAFAFA;            // --text: #FAFAFA
    private static final int DARK_TEXT_2 = 0xFFA1A1AA;          // --text-2: #A1A1AA
    private static final int DARK_TEXT_3 = 0xFF8E8E98;          // --text-3: #8E8E98
    private static final int DARK_BLUE = 0xFF3B82F6;            // --blue: #3B82F6
    private static final int DARK_GREEN = 0xFF22C55E;           // --green: #22C55E
    private static final int DARK_AMBER = 0xFFF59E0B;           // --amber: #F59E0B
    private static final int DARK_RED = 0xFFEF4444;             // --red: #EF4444
    private static final int DARK_NEUTRAL = 0xFF71717A;         // --neutral: #71717A
    private static final int DARK_RED_INK = 0xFFF87171;         // --red-ink

    /** 实心主动作底（启动 / 急停），两套主题共用。 */
    private static final int SOLID_BLUE_SURFACE = 0xFF2563EB;   // --solid-blue: #2563EB
    private static final int SOLID_RED_SURFACE = 0xFFDC2626;    // --solid-red: #DC2626
    private static final int SOLID_BUTTON_TEXT = 0xFFFFFFFF;

    // ---- 合成色：Token 里的 rgba 描边/淡底叠在所属表面上，保证输出不透明 ----
    /** 浅色 1dp 细描边：rgba(9,9,11,.10) 叠 #FFFFFF。 */
    private static final int LIGHT_BORDER = blend(0xFF09090B, 26, LIGHT_SURFACE);
    /** 浅色强描边（按钮边界）：rgba(9,9,11,.20) 叠 #FFFFFF。 */
    private static final int LIGHT_BORDER_STRONG = blend(0xFF09090B, 51, LIGHT_SURFACE);
    /** 深色 1dp 细描边：rgba(255,255,255,.10) 叠 #111113。 */
    private static final int DARK_BORDER = blend(0xFFFFFFFF, 26, DARK_SURFACE);
    /** 深色强描边（按钮边界）：rgba(255,255,255,.20) 叠 #111113。 */
    private static final int DARK_BORDER_STRONG = blend(0xFFFFFFFF, 51, DARK_SURFACE);
    /** 浅色停止按钮底：--red-soft rgba(220,38,38,.10) 叠 #FFFFFF。 */
    private static final int LIGHT_STOP_SURFACE = blend(LIGHT_RED, 26, LIGHT_SURFACE);
    /** 深色停止按钮底：--red-soft rgba(239,68,68,.16) 叠 #111113。 */
    private static final int DARK_STOP_SURFACE = blend(DARK_RED, 41, DARK_SURFACE);
    /** 浅色停止按钮描边：--red-border rgba(220,38,38,.28) 叠 #FFFFFF。 */
    private static final int LIGHT_STOP_BORDER = blend(LIGHT_RED, 71, LIGHT_SURFACE);
    /** 深色停止按钮描边：--red-border rgba(239,68,68,.34) 叠 #111113。 */
    private static final int DARK_STOP_BORDER = blend(DARK_RED, 87, DARK_SURFACE);

    /** 停止待同步：禁用底取 --surface-3。 */
    private static final int LIGHT_STOP_DISABLED_SURFACE = LIGHT_SURFACE_3;
    private static final int DARK_STOP_DISABLED_SURFACE = DARK_SURFACE_3;
    /** 停止待同步：禁用前景为主文字色 30% 叠在禁用底上（低对比"不可点"而非可点）。 */
    private static final int LIGHT_STOP_DISABLED_TEXT =
            blend(LIGHT_TEXT, 77, LIGHT_STOP_DISABLED_SURFACE);
    private static final int DARK_STOP_DISABLED_TEXT =
            blend(DARK_TEXT, 77, DARK_STOP_DISABLED_SURFACE);

    // ---- 贴边把手半透明 Token：surface/border/arrow 允许 alpha < 0xFF ----
    /** 浅色耳片底：约 68% 白（--overlay-handle rgba(255,255,255,.68)）。 */
    private static final int LIGHT_EDGE_SURFACE = 0xADFFFFFF;
    /** 浅色 neutral 描边：--border-strong rgba(9,9,11,.20)。 */
    private static final int LIGHT_EDGE_NEUTRAL_BORDER = 0x3309090B;
    /** 浅色 neutral 箭头：--overlay-arrow rgba(24,24,27,.78)。 */
    private static final int LIGHT_EDGE_NEUTRAL_ARROW = 0xC718181B;
    /** 深色耳片底：约 72% 深炭（--overlay-handle rgba(17,17,19,.72)）。 */
    private static final int DARK_EDGE_SURFACE = 0xB8111113;
    /** 深色 neutral 描边：--border-strong rgba(255,255,255,.20)。 */
    private static final int DARK_EDGE_NEUTRAL_BORDER = 0x33FFFFFF;
    /** 深色 neutral 箭头：--overlay-arrow rgba(250,250,250,.82)。 */
    private static final int DARK_EDGE_NEUTRAL_ARROW = 0xD1FAFAFA;
    /** 语义色描边 alpha：对应 accent 45%。 */
    private static final int EDGE_TONE_BORDER_ALPHA = 0x73;
    /** 未读红点：双主题统一 --solid-red #DC2626，白字角标对比 4.83。 */
    private static final int EDGE_UNREAD_DOT = SOLID_RED_SURFACE;

    private OverlayPalette() {
    }

    /** 一种主题 × 一种语义色 × 是否停止待同步的完整着色方案；字段均为不透明 ARGB。 */
    static final class Colors {
        /** 卡片、悬浮球、贴边把手与展开窗底色。 */
        public final int surface;
        /** 1dp 细描边色（叠在 {@link #surface} 上可见）。 */
        public final int border;
        /** 主文字色（标题、主状态）。 */
        public final int primaryText;
        /** 次级文字色（进度行、详情）。 */
        public final int secondaryText;
        /** 语义强调色：悬浮球 2dp 状态环与状态条小圆点。 */
        public final int accent;
        /** 停止按钮底色；{@code stopPending} 时为禁用态。 */
        public final int stopSurface;
        /** 停止按钮文字色；{@code stopPending} 时为低对比禁用态。 */
        public final int stopText;
        /** 次级按钮底色（缩为球 / 贴边 / 消息 / 打开 App）。 */
        public final int buttonSurface;
        /** 次级按钮文字色。 */
        public final int buttonText;
        /** 未读角标底色（角标文字固定白色）。 */
        public final int unreadBadge;
        /** 页面/舞台底色（全屏监控页与非表面区域）。 */
        public final int pageBackground;
        /** 三级文字色（--text-3，等宽时间戳与键值标签）。 */
        public final int mutedText;
        /** 强描边（按钮边界），叠在 {@link #surface} 上。 */
        public final int borderStrong;
        /** 停止按钮描边；{@code stopPending} 时与禁用底同色（视觉无边）。 */
        public final int stopBorder;
        /** 实心红主操作底（全宽急停）。 */
        public final int solidRedSurface;
        /** 实心蓝主操作底（启动后台）。 */
        public final int solidBlueSurface;
        /** 实心主操作文字色（固定白色）。 */
        public final int solidButtonText;
        /** 禁用底（--surface-3，低对比不可点）。 */
        public final int disabledSurface;

        Colors(int surface, int border, int primaryText, int secondaryText, int accent,
                int stopSurface, int stopText, int buttonSurface, int buttonText, int unreadBadge,
                int pageBackground, int mutedText, int borderStrong, int stopBorder,
                int solidRedSurface, int solidBlueSurface, int solidButtonText,
                int disabledSurface) {
            this.surface = surface;
            this.border = border;
            this.primaryText = primaryText;
            this.secondaryText = secondaryText;
            this.accent = accent;
            this.stopSurface = stopSurface;
            this.stopText = stopText;
            this.buttonSurface = buttonSurface;
            this.buttonText = buttonText;
            this.unreadBadge = unreadBadge;
            this.pageBackground = pageBackground;
            this.mutedText = mutedText;
            this.borderStrong = borderStrong;
            this.stopBorder = stopBorder;
            this.solidRedSurface = solidRedSurface;
            this.solidBlueSurface = solidBlueSurface;
            this.solidButtonText = solidButtonText;
            this.disabledSurface = disabledSurface;
        }

        @Override public String toString() {
            return "Colors{surface=" + hex(surface) + ", border=" + hex(border)
                    + ", primaryText=" + hex(primaryText) + ", secondaryText=" + hex(secondaryText)
                    + ", accent=" + hex(accent) + ", stopSurface=" + hex(stopSurface)
                    + ", stopText=" + hex(stopText) + ", buttonSurface=" + hex(buttonSurface)
                    + ", buttonText=" + hex(buttonText) + ", unreadBadge=" + hex(unreadBadge)
                    + ", pageBackground=" + hex(pageBackground) + ", mutedText=" + hex(mutedText)
                    + ", borderStrong=" + hex(borderStrong) + ", stopBorder=" + hex(stopBorder)
                    + ", solidRedSurface=" + hex(solidRedSurface)
                    + ", solidBlueSurface=" + hex(solidBlueSurface)
                    + ", solidButtonText=" + hex(solidButtonText)
                    + ", disabledSurface=" + hex(disabledSurface) + '}';
        }
    }

    /**
     * 贴边把手的半透明着色方案。与 {@link Colors} 分开：{@code Colors} 保持全不透明供卡片、
     * 悬浮球与原生回退层使用，本结构的 {@code surface}/{@code border}/{@code arrow} 允许
     * alpha &lt; 0xFF 以透出下层应用，只有未读红点保持不透明。
     */
    static final class EdgeColors {
        /** 耳片底色，浅色约 68% 白、深色约 72% 深炭。 */
        public final int surface;
        /** 屏内侧 1dp 描边；neutral 为低 alpha 墨/白，语义色为对应 accent 45% alpha。 */
        public final int border;
        /** 10dp × 26dp 向内箭头；neutral 为 78–82% 高对比墨/亮灰白，语义色为对应 accent。 */
        public final int arrow;
        /** 顶部 5dp 未读红点，始终不透明。 */
        public final int unreadDot;

        EdgeColors(int surface, int border, int arrow, int unreadDot) {
            this.surface = surface;
            this.border = border;
            this.arrow = arrow;
            this.unreadDot = unreadDot;
        }

        @Override public String toString() {
            return "EdgeColors{surface=" + hex(surface) + ", border=" + hex(border)
                    + ", arrow=" + hex(arrow) + ", unreadDot=" + hex(unreadDot) + '}';
        }
    }

    /**
     * 按主题与语义色给出贴边把手的半透明着色；未知或 {@code null} tone 回退 neutral。
     * 色值见提案 §5.3。
     */
    static EdgeColors edgeOf(boolean dark, String tone) {
        String normalizedTone = isKnownTone(tone) ? tone : TONE_NEUTRAL;
        if (TONE_NEUTRAL.equals(normalizedTone)) {
            return new EdgeColors(
                    dark ? DARK_EDGE_SURFACE : LIGHT_EDGE_SURFACE,
                    dark ? DARK_EDGE_NEUTRAL_BORDER : LIGHT_EDGE_NEUTRAL_BORDER,
                    dark ? DARK_EDGE_NEUTRAL_ARROW : LIGHT_EDGE_NEUTRAL_ARROW,
                    EDGE_UNREAD_DOT);
        }
        int accent = accent(dark, normalizedTone);
        int border = (EDGE_TONE_BORDER_ALPHA << 24) | (accent & 0x00FFFFFF);
        int arrow = 0xFF000000 | (accent & 0x00FFFFFF);
        return new EdgeColors(
                dark ? DARK_EDGE_SURFACE : LIGHT_EDGE_SURFACE,
                border,
                arrow,
                EDGE_UNREAD_DOT);
    }

    /** 是否为受控语义色；{@code null} 或任意未知值返回 false，{@code of} 据此回退 neutral。 */
    static boolean isKnownTone(String tone) {
        return TONE_BLUE.equals(tone) || TONE_GREEN.equals(tone) || TONE_AMBER.equals(tone)
                || TONE_RED.equals(tone) || TONE_NEUTRAL.equals(tone);
    }

    /** 按主题、语义色与停止待同步状态给出整套色值。 */
    static Colors of(boolean dark, String tone, boolean stopPending) {
        String normalizedTone = isKnownTone(tone) ? tone : TONE_NEUTRAL;
        int stopSurface = dark ? DARK_STOP_SURFACE : LIGHT_STOP_SURFACE;
        int stopText = dark ? DARK_RED_INK : LIGHT_RED_INK;
        int stopBorder = dark ? DARK_STOP_BORDER : LIGHT_STOP_BORDER;
        if (stopPending) {
            stopSurface = dark ? DARK_STOP_DISABLED_SURFACE : LIGHT_STOP_DISABLED_SURFACE;
            stopText = dark ? DARK_STOP_DISABLED_TEXT : LIGHT_STOP_DISABLED_TEXT;
            stopBorder = stopSurface;
        }
        return new Colors(
                dark ? DARK_SURFACE : LIGHT_SURFACE,
                dark ? DARK_BORDER : LIGHT_BORDER,
                dark ? DARK_TEXT : LIGHT_TEXT,
                dark ? DARK_TEXT_2 : LIGHT_TEXT_2,
                accent(dark, normalizedTone),
                stopSurface,
                stopText,
                dark ? DARK_SURFACE_2 : LIGHT_SURFACE_2,
                dark ? DARK_TEXT_2 : LIGHT_TEXT_2,
                SOLID_RED_SURFACE,
                dark ? DARK_SURFACE_0 : LIGHT_SURFACE_0,
                dark ? DARK_TEXT_3 : LIGHT_TEXT_3,
                dark ? DARK_BORDER_STRONG : LIGHT_BORDER_STRONG,
                stopBorder,
                SOLID_RED_SURFACE,
                SOLID_BLUE_SURFACE,
                SOLID_BUTTON_TEXT,
                dark ? DARK_SURFACE_3 : LIGHT_SURFACE_3);
    }

    /** neutral 在两套主题里都取 {@code --neutral #71717A}，与预览 {@code toneColors} 一致。 */
    private static int accent(boolean dark, String tone) {
        switch (tone) {
            case TONE_BLUE: return dark ? DARK_BLUE : LIGHT_BLUE;
            case TONE_GREEN: return dark ? DARK_GREEN : LIGHT_GREEN;
            case TONE_AMBER: return dark ? DARK_AMBER : LIGHT_AMBER;
            case TONE_RED: return dark ? DARK_RED : LIGHT_RED;
            default: return dark ? DARK_NEUTRAL : LIGHT_NEUTRAL;
        }
    }

    /**
     * 把 {@code foreground} 以 {@code weight}/255 的不透明度叠到 {@code background} 上，
     * 得到不透明结果；用于把预览里的 {@code rgba(...)} 落成 ARGB。
     */
    private static int blend(int foreground, int weight, int background) {
        int inverse = 255 - weight;
        int red = channel(foreground, 16) * weight + channel(background, 16) * inverse;
        int green = channel(foreground, 8) * weight + channel(background, 8) * inverse;
        int blue = channel(foreground, 0) * weight + channel(background, 0) * inverse;
        return 0xFF000000
                | (((red + 127) / 255) << 16)
                | (((green + 127) / 255) << 8)
                | ((blue + 127) / 255);
    }

    private static int channel(int argb, int shift) {
        return (argb >> shift) & 0xFF;
    }

    private static String hex(int argb) {
        String value = Integer.toHexString(argb).toUpperCase(Locale.ROOT);
        StringBuilder padded = new StringBuilder("#");
        for (int i = value.length(); i < 8; i++) {
            padded.append('0');
        }
        return padded.append(value).toString();
    }
}
