package com.mobileuse.vnext;

/**
 * Pure JVM tests for {@link PreviewHudGeometry}: 4-way rotation mapping aligned with
 * {@link DisplayRotationMatrix}, rect corner sorting, clamped short-side scaling, large-rect/scroll
 * no-fill rule, and key pill max width.
 */
public final class PreviewHudGeometryTest {
    public static void main(String[] args) {
        testPipAndActivityRotationMapping();
        testRectMapping();
        testScaleAndMinimums();
        testNoFillRules();
        testKeyPillMaxWidth();
        System.out.println("PreviewHudGeometryTest passed");
    }

    private static void testPipAndActivityRotationMapping() {
        float lx = 0.25f;
        float ly = 0.70f;

        // SINK_PIP stays identity in normalized logical space for all 4 rotations.
        for (int r = 0; r < 4; r++) {
            PreviewHudGeometry.PointF p = PreviewHudGeometry.mapNormalized(DisplayRotationMatrix.SINK_PIP, r, lx, ly);
            assertClose(lx, p.x, 1e-6f, "PIP x r=" + r);
            assertClose(ly, p.y, 1e-6f, "PIP y r=" + r);
        }

        // SINK_ACTIVITY r=0 and r=2 are identity.
        for (int r : new int[] { 0, 2 }) {
            PreviewHudGeometry.PointF p = PreviewHudGeometry.mapNormalized(DisplayRotationMatrix.SINK_ACTIVITY, r, lx, ly);
            assertClose(lx, p.x, 1e-6f, "ACTIVITY x r=" + r);
            assertClose(ly, p.y, 1e-6f, "ACTIVITY y r=" + r);
        }

        // SINK_ACTIVITY r=1: (lx, ly) -> (1 - ly, lx)
        PreviewHudGeometry.PointF r1 = PreviewHudGeometry.mapNormalized(DisplayRotationMatrix.SINK_ACTIVITY, 1, lx, ly);
        assertClose(1f - ly, r1.x, 1e-6f, "ACTIVITY r=1 x");
        assertClose(lx, r1.y, 1e-6f, "ACTIVITY r=1 y");

        // SINK_ACTIVITY r=3: (lx, ly) -> (ly, 1 - lx)
        PreviewHudGeometry.PointF r3 = PreviewHudGeometry.mapNormalized(DisplayRotationMatrix.SINK_ACTIVITY, 3, lx, ly);
        assertClose(ly, r3.x, 1e-6f, "ACTIVITY r=3 x");
        assertClose(1f - lx, r3.y, 1e-6f, "ACTIVITY r=3 y");

        // Mathematical inverse between r=1 and r=3.
        PreviewHudGeometry.PointF roundTrip = PreviewHudGeometry.mapNormalized(
                DisplayRotationMatrix.SINK_ACTIVITY, 3, r1.x, r1.y);
        assertClose(lx, roundTrip.x, 1e-6f, "r=1 then r=3 inverse x");
        assertClose(ly, roundTrip.y, 1e-6f, "r=1 then r=3 inverse y");

        // Pixel scaling check for landscape screen inside portrait Activity box.
        PreviewHudGeometry.PointF px = PreviewHudGeometry.mapPoint(
                DisplayRotationMatrix.SINK_ACTIVITY, 1, 2400, 1080, 600, 270, 1080f, 2400f);
        assertClose(0.75f * 1080f, px.x, 1e-3f, "pixel r=1 x");
        assertClose(0.25f * 2400f, px.y, 1e-3f, "pixel r=1 y");
    }

    private static void testRectMapping() {
        PreviewHudGeometry.RectF r1 = PreviewHudGeometry.mapRectNormalized(
                DisplayRotationMatrix.SINK_ACTIVITY, 1, 0.1f, 0.2f, 0.5f, 0.8f);
        assertClose(0.2f, r1.left, 1e-6f, "rect r=1 left");
        assertClose(0.1f, r1.top, 1e-6f, "rect r=1 top");
        assertClose(0.8f, r1.right, 1e-6f, "rect r=1 right");
        assertClose(0.5f, r1.bottom, 1e-6f, "rect r=1 bottom");

        PreviewHudGeometry.RectF r3 = PreviewHudGeometry.mapRectNormalized(
                DisplayRotationMatrix.SINK_ACTIVITY, 3, 0.1f, 0.2f, 0.5f, 0.8f);
        assertClose(0.2f, r3.left, 1e-6f, "rect r=3 left");
        assertClose(0.5f, r3.top, 1e-6f, "rect r=3 top");
        assertClose(0.8f, r3.right, 1e-6f, "rect r=3 right");
        assertClose(0.9f, r3.bottom, 1e-6f, "rect r=3 bottom");
    }

    private static void testScaleAndMinimums() {
        assertClose(0.45f, PreviewHudGeometry.scaleFactor(96f, 213f), 1e-6f, "96dp clamped to 0.45");
        assertClose(0.45f, PreviewHudGeometry.scaleFactor(142f, 64f), 1e-6f, "64dp landscape clamped to 0.45");
        assertClose(168f / 320f, PreviewHudGeometry.scaleFactor(168f, 373f), 1e-6f, "168dp mid scale");
        assertClose(1.0f, PreviewHudGeometry.scaleFactor(340f, 755f), 1e-6f, "340dp clamped to 1.0");
        assertClose(1.4f, PreviewHudGeometry.strokeDp(2.0f, 0.45f), 1e-6f, "min stroke 1.4dp");
        assertClose(2.8f, PreviewHudGeometry.dotRadiusDp(4.0f, 0.45f), 1e-6f, "min dot radius 2.8dp");
        assertClose(3.0f, PreviewHudGeometry.strokeDp(3.0f, 1.0f), 1e-6f, "unclamped stroke");
    }

    private static void testNoFillRules() {
        PreviewHudWireRules.IntRect small = new PreviewHudWireRules.IntRect(0, 0, 200, 100);
        PreviewHudWireRules.IntRect exact60 = new PreviewHudWireRules.IntRect(0, 0, 600, 1000);
        PreviewHudWireRules.IntRect over60 = new PreviewHudWireRules.IntRect(0, 0, 601, 1000);

        check(!PreviewHudGeometry.shouldSkipFill("tap", 1000, 1000, small), "small tap fills");
        check(!PreviewHudGeometry.shouldSkipFill("tap", 1000, 1000, exact60), "exact 60% tap fills");
        check(PreviewHudGeometry.shouldSkipFill("tap", 1000, 1000, over60), ">60% tap skips fill");
        check(PreviewHudGeometry.shouldSkipFill("scroll", 1000, 1000, small), "scroll always skips fill");
    }

    private static void testKeyPillMaxWidth() {
        assertClose(84f, PreviewHudGeometry.keyPillMaxWidth(96f, 6f), 1e-6f, "96dp with 6dp margin");
        assertClose(0f, PreviewHudGeometry.keyPillMaxWidth(8f, 6f), 1e-6f, "narrow clamped at 0");
    }

    private static void assertClose(float want, float got, float eps, String message) {
        if (Math.abs(want - got) > eps) {
            throw new AssertionError(message + ": want=" + want + " got=" + got);
        }
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
