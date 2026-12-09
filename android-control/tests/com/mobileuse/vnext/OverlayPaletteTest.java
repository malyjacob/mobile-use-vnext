package com.mobileuse.vnext;

/**
 * Pure JVM checks for the floating-overlay palette: opaque ARGB, WCAG contrast for the overlay
 * card and muted labels, the Zinc token table shared with the Web SPA, the solid action surfaces,
 * and a visibly disabled stop button while {@code stopPending}.
 */
public final class OverlayPaletteTest {
    private static final String[] TONES = {
            OverlayPalette.TONE_BLUE, OverlayPalette.TONE_GREEN, OverlayPalette.TONE_AMBER,
            OverlayPalette.TONE_RED, OverlayPalette.TONE_NEUTRAL};
    private static final double MIN_TEXT_CONTRAST = 4.5;
    private static final double MIN_ACCENT_CONTRAST = 3.0;
    private static final double MAX_DISABLED_CONTRAST = 3.0;
    private static final int SOLID_RED = 0xFFDC2626;
    private static final int SOLID_BLUE = 0xFF2563EB;
    private static final int WHITE = 0xFFFFFFFF;

    public static void main(String[] args) {
        everyCombinationStaysOpaqueAndReadable();
        stopPendingIsVisiblyDisabled();
        tokensMatchThePreviewDesign();
        unknownToneFallsBackToNeutral();
        edgeColorsStayTranslucentAndReadable();
        System.out.println("OverlayPaletteTest passed");
    }

    private static void everyCombinationStaysOpaqueAndReadable() {
        int combinations = 0;
        for (boolean dark : new boolean[] {false, true}) {
            for (String tone : TONES) {
                for (boolean stopPending : new boolean[] {false, true}) {
                    OverlayPalette.Colors colors = OverlayPalette.of(dark, tone, stopPending);
                    String label = "dark=" + dark + ", tone=" + tone + ", pending=" + stopPending;
                    assertOpaque(colors, label);
                    check(contrast(colors.surface, colors.primaryText) >= MIN_TEXT_CONTRAST,
                            "primary text must stay readable: " + label + " " + colors);
                    check(contrast(colors.surface, colors.secondaryText) >= MIN_TEXT_CONTRAST,
                            "secondary text must stay readable: " + label + " " + colors);
                    check(contrast(colors.surface, colors.mutedText) >= MIN_TEXT_CONTRAST,
                            "muted text on the surface must stay readable: " + label + " " + colors);
                    check(contrast(colors.buttonSurface, colors.mutedText) >= MIN_TEXT_CONTRAST,
                            "muted text on the button surface must stay readable: " + label + " "
                                    + colors);
                    check(contrast(colors.surface, colors.accent) >= MIN_ACCENT_CONTRAST,
                            "accent ring must stay visible: " + label + " " + colors);
                    check(contrast(colors.buttonSurface, colors.buttonText) >= MIN_TEXT_CONTRAST,
                            "secondary button text must stay readable: " + label + " " + colors);
                    check(contrast(colors.solidRedSurface, colors.solidButtonText) >= MIN_TEXT_CONTRAST,
                            "the solid red stop keeps white text readable: " + label + " " + colors);
                    check(contrast(colors.solidBlueSurface, colors.solidButtonText) >= MIN_TEXT_CONTRAST,
                            "the solid blue start keeps white text readable: " + label + " " + colors);
                    check(colors.unreadBadge == SOLID_RED,
                            "unread badge is the solid red token: " + label);
                    check(contrast(colors.unreadBadge, colors.solidButtonText) >= MIN_TEXT_CONTRAST,
                            "white badge text stays readable on the solid red badge: " + label);
                    combinations++;
                }
            }
        }
        check(combinations == 20, "5 tones x 2 themes x 2 stop states = 20 palettes");
    }

    private static void stopPendingIsVisiblyDisabled() {
        for (boolean dark : new boolean[] {false, true}) {
            for (String tone : TONES) {
                OverlayPalette.Colors active = OverlayPalette.of(dark, tone, false);
                OverlayPalette.Colors pending = OverlayPalette.of(dark, tone, true);
                String label = "dark=" + dark + ", tone=" + tone;
                check(active.stopSurface != pending.stopSurface,
                        "disabled stop surface differs from the callable one: " + label);
                check(active.stopText != pending.stopText,
                        "disabled stop text differs from the callable one: " + label);
                check(active.stopBorder != pending.stopBorder,
                        "disabled stop drops the red border: " + label);
                check(pending.stopBorder == pending.disabledSurface
                                && pending.stopSurface == pending.disabledSurface,
                        "disabled stop border melts into the disabled surface: " + label);
                // 两个方向都必须是「低对比」：按钮内外都读不出可点击的强调色。
                check(contrast(pending.stopText, pending.stopSurface) < MAX_DISABLED_CONTRAST,
                        "disabled stop label must be low contrast: " + label + " " + pending);
                check(contrast(pending.stopSurface, pending.surface) < MAX_DISABLED_CONTRAST,
                        "disabled stop surface must melt into the card: " + label + " " + pending);
                // 反向对照：改用常规次级文字色会越过 3.0，测试对禁用态的亮度上限确实敏感。
                check(contrast(pending.secondaryText, pending.stopSurface) > MAX_DISABLED_CONTRAST,
                        "a brighter label would break the disabled ceiling: " + label);
                // 可点状态保持红色语义，不能与禁用态混淆。
                check(contrast(active.stopText, active.stopSurface) > MAX_DISABLED_CONTRAST,
                        "callable stop label keeps its red emphasis: " + label + " " + active);
                check(active.stopBorder != active.stopSurface,
                        "callable stop keeps a visible red border: " + label);
            }
        }
    }

    private static void tokensMatchThePreviewDesign() {
        OverlayPalette.Colors light = OverlayPalette.of(false, OverlayPalette.TONE_BLUE, false);
        OverlayPalette.Colors dark = OverlayPalette.of(true, OverlayPalette.TONE_BLUE, false);
        check(light.surface == 0xFFFFFFFF, "light surface is the preview card token");
        check(dark.surface == 0xFF111113, "dark surface is the preview card token");
        check(light.pageBackground == 0xFFFAFAFA, "light page background is #FAFAFA");
        check(dark.pageBackground == 0xFF09090B, "dark page background is #09090B");
        check(light.mutedText == 0xFF6B6B74, "light muted text is --text-3 #6B6B74");
        check(dark.mutedText == 0xFF8E8E98, "dark muted text is --text-3 #8E8E98");
        check(light.disabledSurface == 0xFFE4E4E7, "light disabled surface is --surface-3");
        check(dark.disabledSurface == 0xFF27272A, "dark disabled surface is --surface-3");
        check(light.border != light.borderStrong && dark.border != dark.borderStrong,
                "the strong border token is distinct from the subtle border");
        check(light.accent == 0xFF2563EB, "light blue accent is the preview token");
        check(dark.accent == 0xFF3B82F6, "dark blue accent is the preview token");
        check(OverlayPalette.of(false, OverlayPalette.TONE_GREEN, false).accent == 0xFF16A34A,
                "light green accent is the preview token");
        check(OverlayPalette.of(true, OverlayPalette.TONE_GREEN, false).accent == 0xFF22C55E,
                "dark green accent is the preview token");
        check(OverlayPalette.of(false, OverlayPalette.TONE_AMBER, false).accent == 0xFFD97706,
                "light amber accent is the preview token");
        check(OverlayPalette.of(true, OverlayPalette.TONE_AMBER, false).accent == 0xFFF59E0B,
                "dark amber accent is the preview token");
        check(OverlayPalette.of(false, OverlayPalette.TONE_RED, false).accent == 0xFFDC2626,
                "light red accent is the preview token");
        check(OverlayPalette.of(true, OverlayPalette.TONE_RED, false).accent == 0xFFEF4444,
                "dark red accent is the preview token");
        check(OverlayPalette.of(false, OverlayPalette.TONE_NEUTRAL, false).accent == 0xFF71717A,
                "neutral accent takes --neutral on light");
        check(OverlayPalette.of(true, OverlayPalette.TONE_NEUTRAL, false).accent == 0xFF71717A,
                "neutral accent takes --neutral on dark");
        check(light.solidRedSurface == SOLID_RED && dark.solidRedSurface == SOLID_RED,
                "solid red is theme-independent #DC2626");
        check(light.solidBlueSurface == SOLID_BLUE && dark.solidBlueSurface == SOLID_BLUE,
                "solid blue is theme-independent #2563EB");
        check(light.solidButtonText == WHITE && dark.solidButtonText == WHITE,
                "solid button text is always white");

        // 反向对照：暗色三级文字若回退到旧的 #71717A，对比度跌破 4.5，测试必红。
        check(contrast(0xFF111113, 0xFF71717A) < MIN_TEXT_CONTRAST,
                "reverse control: the old dark #71717A fails the muted-text floor");
        check(contrast(dark.surface, dark.mutedText) >= MIN_TEXT_CONTRAST,
                "the lifted dark #8E8E98 clears the muted-text floor");
    }

    private static void unknownToneFallsBackToNeutral() {
        check(OverlayPalette.isKnownTone(OverlayPalette.TONE_BLUE), "blue is a known tone");
        check(OverlayPalette.isKnownTone(OverlayPalette.TONE_NEUTRAL), "neutral is a known tone");
        check(!OverlayPalette.isKnownTone("purple"), "purple is not a known tone");
        check(!OverlayPalette.isKnownTone(null), "null is not a known tone");
        for (boolean dark : new boolean[] {false, true}) {
            OverlayPalette.Colors neutral = OverlayPalette.of(dark, OverlayPalette.TONE_NEUTRAL, false);
            check(sameColors(neutral, OverlayPalette.of(dark, null, false)),
                    "null tone falls back to neutral");
            check(sameColors(neutral, OverlayPalette.of(dark, "PURPLE", false)),
                    "unknown tone falls back to neutral");
        }
    }

    private static void edgeColorsStayTranslucentAndReadable() {
        int combinations = 0;
        for (boolean dark : new boolean[] {false, true}) {
            String theme = dark ? "dark" : "light";
            int referenceBase = dark ? 0xFF111113 : 0xFFFFFFFF;
            int unreadDot = SOLID_RED;
            OverlayPalette.EdgeColors neutral =
                    OverlayPalette.edgeOf(dark, OverlayPalette.TONE_NEUTRAL);
            if (dark) {
                check(neutral.surface == 0xB8111113, "dark neutral edge surface token");
                check(neutral.border == 0x33FFFFFF, "dark neutral edge border token");
                check(neutral.arrow == 0xD1FAFAFA, "dark neutral edge arrow token");
            } else {
                check(neutral.surface == 0xADFFFFFF, "light neutral edge surface token");
                check(neutral.border == 0x3309090B, "light neutral edge border token");
                check(neutral.arrow == 0xC718181B, "light neutral edge arrow token");
            }
            check(neutral.unreadDot == unreadDot,
                    "neutral unread dot is the solid red on " + theme);
            assertEdgeArrowReadable(neutral, referenceBase, "neutral/" + theme);
            combinations++;

            int surfaceToken = dark ? 0xB8111113 : 0xADFFFFFF;
            for (String tone : TONES) {
                if (OverlayPalette.TONE_NEUTRAL.equals(tone)) {
                    continue;
                }
                String label = theme + "/" + tone;
                OverlayPalette.EdgeColors edge = OverlayPalette.edgeOf(dark, tone);
                OverlayPalette.Colors colors = OverlayPalette.of(dark, tone, false);
                check(edge.surface == surfaceToken, "semantic edge surface token: " + label);
                check(edge.border == (0x73000000 | (colors.accent & 0x00FFFFFF)),
                        "semantic edge border is the 45% accent: " + label);
                check((edge.border >>> 24) == 0x73,
                        "semantic edge border alpha is 0x73: " + label);
                check(edge.arrow == colors.accent,
                        "semantic edge arrow is the opaque accent: " + label);
                check((edge.arrow >>> 24) == 0xFF,
                        "semantic edge arrow stays opaque: " + label);
                check(edge.unreadDot == unreadDot,
                        "semantic unread dot is the solid red: " + label);
                check((edge.unreadDot >>> 24) == 0xFF,
                        "unread dot stays opaque: " + label);
                check((edge.surface >>> 24) != 0xFF,
                        "edge surface stays translucent: " + label);
                // 反向对照：EdgeColors 的新增不得把既有 Colors 的不透明契约改坏。
                assertOpaque(colors, "colors untouched by edgeOf " + label);
                assertEdgeArrowReadable(edge, referenceBase, label);
                combinations++;
            }
        }
        check(combinations == 10, "2 themes x 5 tones = 10 edge palettes");
        for (boolean dark : new boolean[] {false, true}) {
            OverlayPalette.EdgeColors neutral =
                    OverlayPalette.edgeOf(dark, OverlayPalette.TONE_NEUTRAL);
            check(sameEdgeColors(neutral, OverlayPalette.edgeOf(dark, null)),
                    "null tone falls back to the neutral edge palette");
            check(sameEdgeColors(neutral, OverlayPalette.edgeOf(dark, "purple")),
                    "unknown tone falls back to the neutral edge palette");
            check(sameEdgeColors(neutral, OverlayPalette.edgeOf(dark, "PURPLE")),
                    "case variant falls back to the neutral edge palette");
        }
    }

    /** 半透明表面与箭头按同一参考底合成后，箭头仍需保持至少 3.0 的对比度。 */
    private static void assertEdgeArrowReadable(OverlayPalette.EdgeColors edge, int referenceBase,
            String label) {
        int surfaceOnBase = composite(edge.surface, referenceBase);
        int arrowOnBase = composite(edge.arrow, surfaceOnBase);
        check(contrast(surfaceOnBase, arrowOnBase) >= MIN_ACCENT_CONTRAST,
                "edge arrow must stay visible over its translucent surface: " + label + " "
                        + edge);
    }

    /** 把带 alpha 的 {@code foreground} 叠到不透明 {@code background} 上，得到可测对比度的底色。 */
    private static int composite(int foreground, int background) {
        int alpha = foreground >>> 24;
        int inverse = 255 - alpha;
        int red = ((foreground >> 16) & 0xFF) * alpha + ((background >> 16) & 0xFF) * inverse;
        int green = ((foreground >> 8) & 0xFF) * alpha + ((background >> 8) & 0xFF) * inverse;
        int blue = (foreground & 0xFF) * alpha + (background & 0xFF) * inverse;
        return 0xFF000000
                | (((red + 127) / 255) << 16)
                | (((green + 127) / 255) << 8)
                | ((blue + 127) / 255);
    }

    private static boolean sameEdgeColors(OverlayPalette.EdgeColors left,
            OverlayPalette.EdgeColors right) {
        return left.surface == right.surface
                && left.border == right.border
                && left.arrow == right.arrow
                && left.unreadDot == right.unreadDot;
    }

    private static void assertOpaque(OverlayPalette.Colors colors, String label) {
        int[] values = {colors.surface, colors.border, colors.primaryText, colors.secondaryText,
                colors.accent, colors.stopSurface, colors.stopText, colors.buttonSurface,
                colors.buttonText, colors.unreadBadge, colors.pageBackground, colors.mutedText,
                colors.borderStrong, colors.stopBorder, colors.solidRedSurface,
                colors.solidBlueSurface, colors.solidButtonText, colors.disabledSurface};
        String[] names = {"surface", "border", "primaryText", "secondaryText", "accent",
                "stopSurface", "stopText", "buttonSurface", "buttonText", "unreadBadge",
                "pageBackground", "mutedText", "borderStrong", "stopBorder", "solidRedSurface",
                "solidBlueSurface", "solidButtonText", "disabledSurface"};
        for (int i = 0; i < values.length; i++) {
            check((values[i] >>> 24) == 0xFF, names[i] + " must be opaque: " + label);
        }
    }

    private static boolean sameColors(OverlayPalette.Colors left, OverlayPalette.Colors right) {
        return left.surface == right.surface
                && left.border == right.border
                && left.primaryText == right.primaryText
                && left.secondaryText == right.secondaryText
                && left.accent == right.accent
                && left.stopSurface == right.stopSurface
                && left.stopText == right.stopText
                && left.buttonSurface == right.buttonSurface
                && left.buttonText == right.buttonText
                && left.unreadBadge == right.unreadBadge
                && left.pageBackground == right.pageBackground
                && left.mutedText == right.mutedText
                && left.borderStrong == right.borderStrong
                && left.stopBorder == right.stopBorder
                && left.solidRedSurface == right.solidRedSurface
                && left.solidBlueSurface == right.solidBlueSurface
                && left.solidButtonText == right.solidButtonText
                && left.disabledSurface == right.disabledSurface;
    }

    /** WCAG 2.1 相对亮度对比度，用于证明文字可读与禁用态不可误读。 */
    private static double contrast(int first, int second) {
        double high = Math.max(luminance(first), luminance(second));
        double low = Math.min(luminance(first), luminance(second));
        return (high + 0.05) / (low + 0.05);
    }

    private static double luminance(int argb) {
        return 0.2126 * linear((argb >> 16) & 0xFF)
                + 0.7152 * linear((argb >> 8) & 0xFF)
                + 0.0722 * linear(argb & 0xFF);
    }

    private static double linear(int channel) {
        double value = channel / 255.0;
        return value <= 0.03928 ? value / 12.92 : Math.pow((value + 0.055) / 1.055, 2.4);
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
