package com.mobileuse.vnext;

/**
 * Pure JVM checks for the virtual-display preview decision core: page/floating admission,
 * per-generation dismissal, the 116/168/224 width cycle, the aspect-preserving window clamp
 * and normalized width/position clamps.
 */
public final class PreviewLogicTest {
    public static void main(String[] args) {
        admissionRequiresEnabledVirtualDisplay();
        standbyLayoutAndMotion();
        floatingPreviewRequiresOverlayAndVisibility();
        dismissedGenerationOnlySuppressesTheSameGeneration();
        computeWindowSizeKeepsTheDisplayAspect();
        computeWindowSizeClampsRequestedWidthAndHeight();
        computeWindowSizeStaysInsideNarrowAndLandscapeBounds();
        computeWindowSizeKeepsLandscapeSmallWindowProportion();
        computeWindowSizeDocumentsMinimumCanvasPrecedence();
        computeWindowSizeFallsBackOnInvalidDisplay();
        nextPresetWidthCyclesTheThreeWidths();
        nextPresetWidthClampsToTheAvailableWidth();
        widthAndPositionNormalization();
        displaySummaryFormatsControlledSpec();
        constantsMatchTheImplementationContract();
        System.out.println("PreviewLogicTest passed");
    }

    private static void standbyLayoutAndMotion() {
        check(PreviewLogic.standbyLayout(true, 96, 64, 48, 14)
                == PreviewLogic.StandbyLayout.TITLE, "narrow short window prioritizes title");
        check(PreviewLogic.standbyLayout(true, 96, 188, 52, 16)
                == PreviewLogic.StandbyLayout.STACK, "narrow portrait window keeps icon");
        check(PreviewLogic.standbyLayout(true, 168, 64, 52, 16)
                == PreviewLogic.StandbyLayout.ROW, "landscape row leaves room for grip");
        check(PreviewLogic.standbyLayout(false, 310, 600, 160, 30)
                == PreviewLogic.StandbyLayout.DETAILED, "full-screen branded content");
        check(PreviewLogic.pulseCursor(true, true, true, true)
                && !PreviewLogic.pulseCursor(true, true, true, false)
                && !PreviewLogic.pulseCursor(true, true, false, true)
                && !PreviewLogic.pulseCursor(true, false, true, true)
                && !PreviewLogic.pulseCursor(false, true, true, true),
                "pulse only in visible, interactive standby with system animation enabled");
        check(PreviewLogic.CURSOR_STEP_MS == 125 && 60_000 / PreviewLogic.CURSOR_STEP_MS == 480,
                "cursor updates are bounded at 8Hz even on a 120Hz display");
        check(PreviewLogic.cursorAlpha(0) == 1f && PreviewLogic.cursorAlpha(1_250) == .26f
                && PreviewLogic.cursorAlpha(2_500) == 1f, "2.5s breathing cycle");
        check(PreviewLogic.cursorAlpha(700) < PreviewLogic.cursorAlpha(625)
                && PreviewLogic.cursorAlpha(700) == PreviewLogic.cursorAlpha(5_700),
                "a delayed callback samples the current phase without replay");
    }

    private static void admissionRequiresEnabledVirtualDisplay() {
        check(PreviewLogic.canEnterPreviewPage(true, "virtual", true),
                "an enabled virtual display is previewable");
        check(!PreviewLogic.canEnterPreviewPage(false, "virtual", true),
                "the persisted switch must gate the preview page");
        check(!PreviewLogic.canEnterPreviewPage(true, "virtual", false),
                "standby without a virtual display is not previewable");
        check(!PreviewLogic.canEnterPreviewPage(true, "primary", true),
                "primary-screen sharing must never enter the virtual preview page");
        check(!PreviewLogic.canEnterPreviewPage(true, "primary", false),
                "primary-screen sharing stays closed even without a display");

        // 反向对照：在 primary 模式放行、或无视开关/虚拟屏存在性时，下面这些断言失败。
        check(!PreviewLogic.canEnterPreviewPage(true, "primary", true)
                        && !PreviewLogic.canEnterPreviewPage(false, "virtual", true),
                "admitting primary mode or ignoring the switch must fail the gate");
        for (String rejectedMode : new String[] { "primary", null, "", "Virtual", " virtual" }) {
            check(!PreviewLogic.canEnterPreviewPage(true, rejectedMode, true),
                    "mode must be exactly virtual, rejected: " + rejectedMode);
        }
        for (int mask = 0; mask < 4; mask++) {
            boolean enabled = (mask & 1) != 0;
            boolean hasDisplay = (mask & 2) != 0;
            check(PreviewLogic.canEnterPreviewPage(enabled, "virtual", hasDisplay)
                            == (enabled && hasDisplay),
                    "virtual truth table: enabled=" + enabled + " display=" + hasDisplay);
        }
    }

    private static void floatingPreviewRequiresOverlayAndVisibility() {
        check(PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-1", null, true, false),
                "the baseline preview conditions show the floating window");
        check(!PreviewLogic.shouldShowFloatingPreview(
                        false, "virtual", true, "gen-1", null, true, false),
                "the persisted switch must gate the floating window");
        check(!PreviewLogic.shouldShowFloatingPreview(
                        true, "primary", true, "gen-1", null, true, false),
                "primary mode must not show a virtual-display overlay");
        check(!PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", false, "gen-1", null, true, false),
                "no virtual display means no floating preview");
        check(!PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-1", null, false, false),
                "an overlay permission denial must suppress the window");
        check(!PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-1", null, true, true),
                "the preview activity visible state must suppress the floating window");

        // 代次反证：忽略 dismissedGeneration 时，同代次的窗口会在用户点 × 后重新弹出。
        check(PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-1", null, true, false)
                        && !PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-1", "gen-1", true, false),
                "ignoring the dismissed generation would fail this pair");
        check(PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-2", "gen-1", true, false),
                "a newer generation clears the previous dismissal");
        check(PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-1", "", true, false),
                "an empty dismissed generation never suppresses");
        check(PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "gen-1", null, true, false),
                "the absence of a dismissal keeps the window visible");
        check(PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, null, "gen-1", true, false),
                "a null current generation cannot be dismissed");
        check(PreviewLogic.shouldShowFloatingPreview(
                        true, "virtual", true, "", "", true, false),
                "an empty current generation cannot be dismissed");
    }

    private static void dismissedGenerationOnlySuppressesTheSameGeneration() {
        check(PreviewLogic.isDismissedForGeneration("gen-1", "gen-1"),
                "the same non-empty generation is dismissed");
        check(PreviewLogic.isDismissedForGeneration("3b19c401-abcd", "3b19c401-abcd"),
                "a descriptor-style generation is compared verbatim");
        check(!PreviewLogic.isDismissedForGeneration("gen-2", "gen-1"),
                "a renewed generation automatically expires the dismissal");
        check(!PreviewLogic.isDismissedForGeneration("GEN-1", "gen-1"),
                "generation comparison stays case sensitive");
        check(!PreviewLogic.isDismissedForGeneration(null, "gen-1"),
                "a null current generation is never dismissed");
        check(!PreviewLogic.isDismissedForGeneration("", "gen-1"),
                "an empty current generation is never dismissed");
        check(!PreviewLogic.isDismissedForGeneration(null, null),
                "null/null is not a dismissal");
        check(!PreviewLogic.isDismissedForGeneration("", ""),
                "empty/empty is not a dismissal");
        check(!PreviewLogic.isDismissedForGeneration("gen-1", null),
                "a null dismissed value matches nothing");
        check(!PreviewLogic.isDismissedForGeneration("gen-1", ""),
                "an empty dismissed value matches nothing");
    }

    private static void computeWindowSizeKeepsTheDisplayAspect() {
        int displayW = 1080;
        int displayH = 2400;
        int boundsW = 411;
        int boundsH = 914;
        int topBar = 28;
        PreviewLogic.WindowSize size = PreviewLogic.computeWindowSize(
                168, displayW, displayH, boundsW, boundsH, topBar);
        check(size.widthDp == 168, "the 168dp preset stays 168dp on a normal portrait screen");
        check(size.canvasHeightDp == 373,
                "168dp against a 9:20 display rounds to a 373dp canvas");
        check(size.totalHeightDp == 401, "the total height adds the 28dp top bar");
        check(size.maxWidthDp == 280,
                "the normal portrait bounds allow the full 280dp canvas width");
        assertAspectRatio(size, displayW, displayH);
        assertCanvasHeightInsideSafeArea(size, boundsH, topBar);
        assertCanvasWidthInsideBounds(size, boundsW);
        check(size.totalHeightDp == size.canvasHeightDp + topBar,
                "total height is exactly canvas height plus the top bar");

        PreviewLogic.WindowSize large = PreviewLogic.computeWindowSize(
                280, displayW, displayH, boundsW, boundsH, topBar);
        check(large.widthDp == 280, "the large preset fills the full 280dp cap");
        check(large.canvasHeightDp == 622, "280dp against 9:20 rounds to a 622dp canvas");
        check(large.totalHeightDp == 650, "the large preset total stays inside the 914dp canvas");
        assertAspectRatio(large, displayW, displayH);
        assertCanvasHeightInsideSafeArea(large, boundsH, topBar);

        PreviewLogic.WindowSize small = PreviewLogic.computeWindowSize(
                40, displayW, displayH, boundsW, boundsH, topBar);
        check(small.widthDp == PreviewLogic.MIN_WIDTH_DP,
                "a request below 96dp lifts the canvas to the 96dp minimum");
        check(small.canvasHeightDp == 213,
                "the 96dp minimum keeps the 9:20 aspect and rounds to 213dp");
        assertAspectRatio(small, displayW, displayH);
        assertCanvasHeightInsideSafeArea(small, boundsH, topBar);
    }

    private static void computeWindowSizeClampsRequestedWidthAndHeight() {
        int displayW = 1080;
        int displayH = 2400;
        double aspect = (double) displayW / (double) displayH;
        int boundsW = 800;
        int boundsH = 400;
        int topBar = 28;
        int maxCanvasH = maxCanvasHeight(boundsH, topBar);
        PreviewLogic.WindowSize size = PreviewLogic.computeWindowSize(
                280, displayW, displayH, boundsW, boundsH, topBar);
        check(size.maxWidthDp == 133,
                "a 400dp-high portrait bounds limits the canvas width by the aspect");
        check(size.widthDp == 133, "a request above maxWidthDp is clamped to the aspect cap");
        check(size.widthDp < 280, "the over-wide request must not pass through");
        check(size.canvasHeightDp == 296,
                "the clamped 133dp width rounds to the 296dp height cap");
        check(size.canvasHeightDp <= maxCanvasH, "the canvas height stays inside the safe area");
        assertAspectRatio(size, displayW, displayH);
        assertCanvasWidthInsideBounds(size, boundsW);

        // 反向对照：若去掉最大高度钳位，280dp 宽会得到 622dp 画布，明显越过 296dp 安全区。
        int unclampedHeight = (int) Math.round(280 / aspect);
        check(unclampedHeight == 622, "reverse control setup produces a 622dp unclamped height");
        check(unclampedHeight > maxCanvasH, "the unclamped height must violate the safe area");
        check(size.canvasHeightDp != unclampedHeight,
                "the implementation must reject the unclamped height");
        check(size.widthDp != 280, "the implementation must reject the unclamped width");

        // 反向对照：错用倒比例（乘 aspect）会得到 60dp 高，与正确的 296dp 不同。
        int invertedHeight = (int) Math.round(size.widthDp * aspect);
        check(invertedHeight == 60, "reverse control setup produces a 60dp inverted height");
        check(size.canvasHeightDp != invertedHeight,
                "the canvas height must divide by the display aspect, not multiply");

        // 宽度先受 boundsWidthDp - 16 限制：184dp 上限低于宽度与比例各自的 280dp 上限。
        PreviewLogic.WindowSize widthLimited = PreviewLogic.computeWindowSize(
                280, 2400, 1080, 200, 914, topBar);
        check(widthLimited.maxWidthDp == 184,
                "a 200dp-wide bounds leaves at most 184dp for the canvas");
        check(widthLimited.widthDp == 184, "the requested width is clamped to the bounds cap");
        check(widthLimited.widthDp >= PreviewLogic.MIN_WIDTH_DP
                        && widthLimited.widthDp <= Math.min(PreviewLogic.MAX_WIDTH_DP, 200 - 16),
                "the clamped width remains inside [96, min(280, boundsWidthDp - 16)]");
        assertAspectRatio(widthLimited, 2400, 1080);
        assertCanvasHeightInsideSafeArea(widthLimited, 914, topBar);
    }

    private static void computeWindowSizeStaysInsideNarrowAndLandscapeBounds() {
        int topBar = 28;

        // 窄屏：320×480dp，9:20 显示，请求最大档也只能到 199dp 宽。
        PreviewLogic.WindowSize narrow = PreviewLogic.computeWindowSize(
                280, 720, 1280, 320, 480, topBar);
        check(narrow.widthDp == 199, "the narrow 320dp bounds clamp the canvas to 199dp");
        check(narrow.canvasHeightDp == 354, "199dp at 720:1280 rounds to 354dp high");
        check(narrow.widthDp >= PreviewLogic.MIN_WIDTH_DP
                        && narrow.widthDp <= Math.min(PreviewLogic.MAX_WIDTH_DP, 320 - 16),
                "the narrow canvas width stays inside the side margin");
        assertAspectRatio(narrow, 720, 1280);
        assertCanvasHeightInsideSafeArea(narrow, 480, topBar);
        check(narrow.totalHeightDp <= 480 - topBar,
                "the narrow window total height leaves room for the top bar");

        // 横屏：914×411dp，横置显示，宽度仍有 224dp 但高度必须落在 304dp 安全区。
        PreviewLogic.WindowSize landscape = PreviewLogic.computeWindowSize(
                224, 2400, 1080, 914, 411, topBar);
        check(landscape.widthDp == 224, "the landscape bounds allow the 224dp large preset");
        check(landscape.canvasHeightDp == 101, "224dp at 2400:1080 rounds to 101dp high");
        check(landscape.totalHeightDp == 129,
                "the landscape window total adds only the 28dp top bar");
        assertAspectRatio(landscape, 2400, 1080);
        assertCanvasHeightInsideSafeArea(landscape, 411, topBar);
        assertCanvasWidthInsideBounds(landscape, 914);
        check(landscape.totalHeightDp <= 411 - topBar,
                "the landscape window stays below the bounds minus the top bar");

        // 竖置显示仍处于横屏 bounds：9:20 比例被 304dp 高度收紧到 136dp 宽。
        PreviewLogic.WindowSize rotated = PreviewLogic.computeWindowSize(
                224, 1080, 2400, 914, 411, topBar);
        check(rotated.widthDp == 136,
                "a portrait virtual display inside landscape bounds is height-limited");
        check(rotated.canvasHeightDp == 302, "136dp at 9:20 rounds to 302dp high");
        assertAspectRatio(rotated, 1080, 2400);
        assertCanvasHeightInsideSafeArea(rotated, 411, topBar);
        check(rotated.totalHeightDp <= 411 - topBar,
                "the rotated portrait canvas still fits the landscape height");
    }

    /**
     * 提案 §4.6/§6.2 的 64dp 画布高下限在横屏下同步抬升最小宽度下限，避免小窗被压扁；
     * bounds 窄到 maxW 低于所需最小宽度时仍以 maxW 为准。极端 bounds 下 64dp 画布高与
     * 74% 安全区不可同时满足时实现仍优先保 64dp 下限。
     */
    private static void computeWindowSizeDocumentsMinimumCanvasPrecedence() {
        // 横屏 2400x1080、116dp 档：64dp 高对应最小宽 ceil(64*aspect)=143dp。
        PreviewLogic.WindowSize landscape = PreviewLogic.computeWindowSize(116, 2400, 1080, 400, 800, 28);
        check(landscape.widthDp == 143,
                "landscape small preset lifts to the 64dp-height minimum width 143dp");
        check(landscape.canvasHeightDp == 64,
                "the 64dp canvas minimum still bounds the lifted landscape height");
        assertAspectRatio(landscape, 2400, 1080);

        // 800x250dp 可用区放 1080x2400：96dp 最小宽对应约 213dp 高，超过 74% 安全区的 185dp。
        PreviewLogic.WindowSize narrow = PreviewLogic.computeWindowSize(96, 1080, 2400, 800, 250, 28);
        check(narrow.widthDp == 96, "the 96dp minimum width still applies in short bounds");
        check(narrow.canvasHeightDp == 213, "the aspect height of the minimum width can exceed the 74% cap");
        check(narrow.totalHeightDp == 241, "the 28dp top bar is added after the canvas height");
    }

    private static void computeWindowSizeKeepsLandscapeSmallWindowProportion() {
        int topBar = 28;
        // 真实虚拟屏横屏逻辑尺寸 2780×1264，411×914dp 可用区、116dp 小档：
        // 64dp * aspect = 140.76，向上取整得 141dp，画布高保持 64dp 且不再压扁。
        PreviewLogic.WindowSize small = PreviewLogic.computeWindowSize(
                116, 2780, 1264, 411, 914, topBar);
        check(small.widthDp == 141,
                "2780:1264 lifts the 116dp small preset to ceil(64 * aspect) = 141dp");
        check(small.canvasHeightDp == 64, "the lifted width keeps the 64dp canvas floor");
        check(small.maxWidthDp == 280, "the landscape max width stays the ordinary 280dp cap");
        check(small.totalHeightDp == 92, "the total height adds the 28dp top bar");
        assertAspectRatio(small, 2780, 1264);
        assertCanvasHeightInsideSafeArea(small, 914, topBar);
        assertCanvasWidthInsideBounds(small, 411);
        check(Math.abs(small.widthDp / (double) small.canvasHeightDp
                        - 2780.0 / 1264.0) < 0.01,
                "the promoted landscape window preserves the display aspect");

        // 反向对照：不抬升最小宽度会得到 116×64（1.81:1）而对 2780:1264≈2.20:1 明显压扁。
        check(Math.abs(116.0 / 64.0 - 2780.0 / 1264.0) > 0.3,
                "116x64 would be visibly squashed against 2780:1264");
        check(small.widthDp != 116, "the landscape floor must reject the un-promoted width");

        // 高于最小宽度的档位保持请求宽度与比例。
        PreviewLogic.WindowSize medium = PreviewLogic.computeWindowSize(
                168, 2780, 1264, 411, 914, topBar);
        check(medium.widthDp == 168 && medium.canvasHeightDp == 76,
                "presets above the landscape minimum keep their width and aspect height");
        assertAspectRatio(medium, 2780, 1264);
        assertCanvasWidthInsideBounds(medium, 411);

        // 窄 bounds 的 maxW 小于所需最小宽度时，min(maxW, ...) 钳到 boundsWidth - 16。
        PreviewLogic.WindowSize clamped = PreviewLogic.computeWindowSize(
                116, 2400, 1080, 120, 800, topBar);
        check(clamped.maxWidthDp == 104, "narrow bounds still cap width at boundsWidth - 16");
        check(clamped.widthDp == 104,
                "the protected minimum width never exceeds maxWidthDp");
        assertCanvasWidthInsideBounds(clamped, 120);
        check(clamped.widthDp <= clamped.maxWidthDp,
                "the promoted minimum width must be clamped by maxWidthDp");
    }

    private static void computeWindowSizeFallsBackOnInvalidDisplay() {
        int boundsW = 411;
        int boundsH = 914;
        int topBar = 28;
        PreviewLogic.WindowSize expected = PreviewLogic.computeWindowSize(
                168, 1080, 2400, boundsW, boundsH, topBar);
        check(expected.widthDp == 168 && expected.canvasHeightDp == 373,
                "the 1080×2400 fallback keeps the portrait aspect");

        assertSameSize(PreviewLogic.computeWindowSize(
                        168, 0, 0, boundsW, boundsH, topBar), expected, "zero display size");
        assertSameSize(PreviewLogic.computeWindowSize(
                        168, -1, -1, boundsW, boundsH, topBar), expected, "negative display size");
        assertSameSize(PreviewLogic.computeWindowSize(
                        168, 0, 2400, boundsW, boundsH, topBar), expected,
                "zero display width");
        assertSameSize(PreviewLogic.computeWindowSize(
                        168, 1080, 0, boundsW, boundsH, topBar), expected,
                "zero display height");
        assertSameSize(PreviewLogic.computeWindowSize(
                        168, -1080, 2400, boundsW, boundsH, topBar), expected,
                "negative display width");
    }

    private static void nextPresetWidthCyclesTheThreeWidths() {
        check(PreviewLogic.nextPresetWidth(116, PreviewLogic.MAX_WIDTH_DP) == 168,
                "the small preset advances to medium");
        check(PreviewLogic.nextPresetWidth(168, PreviewLogic.MAX_WIDTH_DP) == 224,
                "the medium preset advances to large");
        check(PreviewLogic.nextPresetWidth(224, PreviewLogic.MAX_WIDTH_DP) == 116,
                "the large preset wraps back to small");
        check(PreviewLogic.nextPresetWidth(100, PreviewLogic.MAX_WIDTH_DP) == 116,
                "a narrow free-scaled width advances to small");
        check(PreviewLogic.nextPresetWidth(160, PreviewLogic.MAX_WIDTH_DP) == 168,
                "a width between small and medium advances to medium");
        check(PreviewLogic.nextPresetWidth(111, PreviewLogic.MAX_WIDTH_DP) == 116,
                "111dp is more than 4dp below small and advances");
        check(PreviewLogic.nextPresetWidth(112, PreviewLogic.MAX_WIDTH_DP) == 168,
                "112dp is exactly 4dp below small and must skip to medium");
        check(PreviewLogic.nextPresetWidth(0, PreviewLogic.MAX_WIDTH_DP) == 116,
                "a zero width advances to the first preset");
        check(PreviewLogic.nextPresetWidth(-40, PreviewLogic.MAX_WIDTH_DP) == 116,
                "a negative width advances to the first preset");
    }

    private static void nextPresetWidthClampsToTheAvailableWidth() {
        // maxWidthDp=150：三档被钳成 116 / 150 / 150，最大档回绕到 116。
        check(PreviewLogic.nextPresetWidth(100, 150) == 116,
                "a narrow width advances to the clamped small preset");
        check(PreviewLogic.nextPresetWidth(116, 150) == 150,
                "small advances to the clamped medium/large preset");
        check(PreviewLogic.nextPresetWidth(145, 150) == 150,
                "a width just below the clamped cap advances to it");
        check(PreviewLogic.nextPresetWidth(150, 150) == 116,
                "the clamped maximum wraps back to the clamped small preset");
        check(PreviewLogic.nextPresetWidth(200, 150) == 116,
                "a width above the clamped cap wraps back to small");
        check(PreviewLogic.nextPresetWidth(116, 150) != 168,
                "the clamped cap must not exceed maxWidthDp");

        // maxWidthDp<96：所有档位按 96 处理，绝不返回更小值。
        check(PreviewLogic.nextPresetWidth(0, 50) == 96,
                "a maxWidthDp below 96 is treated as the 96dp minimum");
        check(PreviewLogic.nextPresetWidth(96, 50) == 96,
                "the 96dp minimum wraps to itself when maxWidthDp is below it");
        check(PreviewLogic.nextPresetWidth(200, 50) == 96,
                "an over-wide current value falls back to the 96dp minimum");
        check(PreviewLogic.nextPresetWidth(-10, 50) == 96,
                "a negative current width falls back to the 96dp minimum");
        check(PreviewLogic.nextPresetWidth(0, 50) >= PreviewLogic.MIN_WIDTH_DP,
                "clamping must never return a width below MIN_WIDTH_DP");
        check(PreviewLogic.nextPresetWidth(96, 96) == 96,
                "a 96dp cap leaves no forward preset and wraps to 96dp");
        check(PreviewLogic.nextPresetWidth(200, 117) == 116,
                "a 117dp cap wraps an over-wide value back to small");
        check(PreviewLogic.nextPresetWidth(116, 117) == 116,
                "a 116dp value has no 4dp-forward room under a 117dp cap");
    }

    private static void widthAndPositionNormalization() {
        check(PreviewLogic.normalizeWidthDp(95) == PreviewLogic.MIN_WIDTH_DP,
                "a width below 96dp lifts to the minimum");
        check(PreviewLogic.normalizeWidthDp(-1) == PreviewLogic.MIN_WIDTH_DP,
                "a negative width lifts to the minimum");
        check(PreviewLogic.normalizeWidthDp(96) == 96, "the lower bound is inclusive");
        check(PreviewLogic.normalizeWidthDp(168) == 168, "an in-range width is unchanged");
        check(PreviewLogic.normalizeWidthDp(280) == 280, "the upper bound is inclusive");
        check(PreviewLogic.normalizeWidthDp(281) == PreviewLogic.MAX_WIDTH_DP,
                "a width above 280dp is capped");

        check(Float.compare(PreviewLogic.clampNormalized(-0.5f), 0f) == 0,
                "a negative normalized position clamps to 0");
        check(Float.compare(PreviewLogic.clampNormalized(0f), 0f) == 0,
                "the lower normalized bound is inclusive");
        check(Float.compare(PreviewLogic.clampNormalized(0.56f), 0.56f) == 0,
                "an in-range normalized position is unchanged");
        check(Float.compare(PreviewLogic.clampNormalized(0.94f), 0.94f) == 0,
                "the default normalized x is preserved");
        check(Float.compare(PreviewLogic.clampNormalized(1f), 1f) == 0,
                "the upper normalized bound is inclusive");
        check(Float.compare(PreviewLogic.clampNormalized(1.5f), 1f) == 0,
                "a position above 1 clamps to 1");
        check(Float.compare(PreviewLogic.clampNormalized(Float.NaN), 0f) == 0,
                "NaN cannot leak into window layout and falls back to 0");
        check(Float.compare(PreviewLogic.clampNormalized(Float.POSITIVE_INFINITY), 1f) == 0,
                "positive infinity clamps to 1");
        check(Float.compare(PreviewLogic.clampNormalized(Float.NEGATIVE_INFINITY), 0f) == 0,
                "negative infinity clamps to 0");
    }

    private static void constantsMatchTheImplementationContract() {
        check(PreviewLogic.MIN_WIDTH_DP == 96, "minimum width is 96dp");
        check(PreviewLogic.MAX_WIDTH_DP == 280, "maximum width is 280dp");
        check(PreviewLogic.TOP_BAR_DP == 28, "the external top bar is 28dp");
        check(PreviewLogic.DEFAULT_WIDTH_DP == 168, "the default width is the medium preset");
        check(PreviewLogic.PRESETS_DP.length == 3, "there are exactly three presets");
        check(PreviewLogic.PRESETS_DP[0] == 116 && PreviewLogic.PRESETS_DP[1] == 168
                        && PreviewLogic.PRESETS_DP[2] == 224,
                "the presets are small 116 / medium 168 / large 224 dp");
        check(Float.compare(PreviewLogic.DEFAULT_X, 0.94f) == 0,
                "the default normalized x is 0.94");
        check(Float.compare(PreviewLogic.DEFAULT_Y, 0.56f) == 0,
                "the default normalized y is 0.56");
    }

    /** 全屏监控页顶栏规格：四项全为正数才展示，否则回落受控空态文案。 */
    private static void displaySummaryFormatsControlledSpec() {
        equal("VD ID 12 · 1080×2400 · 420dpi", PreviewLogic.displaySummary(12, 1080, 2400, 420));
        equal("VD ID 1 · 720×1280 · 320dpi", PreviewLogic.displaySummary(1, 720, 1280, 320));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(0, 1080, 2400, 420));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(-3, 1080, 2400, 420));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(12, 0, 2400, 420));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(12, -1080, 2400, 420));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(12, 1080, 0, 420));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(12, 1080, 2400, 0));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(12, 1080, 2400, -1));
        equal("虚拟屏未创建", PreviewLogic.displaySummary(0, 0, 0, 0));
        // 反向对照：漏掉任一正数守卫，上面至少一条断言会得到规格串而非空态文案。
        check(!"虚拟屏未创建".equals(PreviewLogic.displaySummary(12, 1080, 2400, 420)),
                "a valid display must not fall back to the empty copy");
    }

    private static void equal(String expected, String actual) {
        if (!expected.equals(actual)) {
            throw new AssertionError("Expected " + expected + " but got " + actual);
        }
    }

    /** 测试侧独立重算 {@code maxCanvasH}，避免直接复制实现的中间变量。 */
    private static int maxCanvasHeight(int boundsHeightDp, int topBarDp) {
        return Math.max(64, Math.min((int) Math.floor(boundsHeightDp * 0.74d),
                boundsHeightDp - topBarDp - 16));
    }

    private static void assertAspectRatio(PreviewLogic.WindowSize size, int displayW,
            int displayH) {
        double aspect = (double) displayW / (double) displayH;
        int expectedHeight = (int) Math.round(size.widthDp / aspect);
        check(Math.abs(size.canvasHeightDp - expectedHeight) <= 1,
                "canvas height " + size.canvasHeightDp + " must stay within 1dp of width/aspect "
                        + expectedHeight);
        check(Math.abs((double) size.canvasHeightDp - (double) size.widthDp / aspect) <= 1.0d,
                "canvas height must be derived by dividing the width by the aspect");
    }

    private static void assertCanvasHeightInsideSafeArea(PreviewLogic.WindowSize size,
            int boundsHeightDp, int topBarDp) {
        check(size.canvasHeightDp <= maxCanvasHeight(boundsHeightDp, topBarDp),
                "canvas height " + size.canvasHeightDp + " must not exceed maxCanvasH "
                        + maxCanvasHeight(boundsHeightDp, topBarDp));
        check(size.canvasHeightDp <= boundsHeightDp - topBarDp - 16,
                "canvas height must leave the top bar and bottom margin inside the bounds");
        check(size.canvasHeightDp >= 64, "canvas height keeps its 64dp hard floor");
    }

    private static void assertCanvasWidthInsideBounds(PreviewLogic.WindowSize size,
            int boundsWidthDp) {
        check(size.widthDp >= PreviewLogic.MIN_WIDTH_DP,
                "canvas width never drops below 96dp");
        check(size.widthDp <= Math.min(PreviewLogic.MAX_WIDTH_DP, boundsWidthDp - 16),
                "canvas width stays inside [96, min(280, boundsWidthDp - 16)]");
        check(size.maxWidthDp >= size.widthDp,
                "the reported maxWidthDp can never be narrower than the chosen width");
    }

    private static void assertSameSize(PreviewLogic.WindowSize actual,
            PreviewLogic.WindowSize expected, String label) {
        check(actual.widthDp == expected.widthDp, label + ": width mismatch");
        check(actual.canvasHeightDp == expected.canvasHeightDp,
                label + ": canvas height mismatch");
        check(actual.totalHeightDp == expected.totalHeightDp,
                label + ": total height mismatch");
        check(actual.maxWidthDp == expected.maxWidthDp, label + ": max width mismatch");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
