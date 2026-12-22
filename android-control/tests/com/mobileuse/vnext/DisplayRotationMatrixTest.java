package com.mobileuse.vnext;

/**
 * Pure JVM checks for {@link DisplayRotationMatrix}: the four centered 2D rotations, their
 * matrix properties, inverse direction consistency, {@code M_ST * M_rot(r)} composition order,
 * the PIP/ACTIVITY slot rule, §4.4 request-size matching and the static-rotation redraw key.
 */
public final class DisplayRotationMatrixTest {
    private static final float[] IDENTITY = {
        1f, 0f, 0f, 0f,
        0f, 1f, 0f, 0f,
        0f, 0f, 1f, 0f,
        0f, 0f, 0f, 1f
    };

    public static void main(String[] args) {
        testFourRotations();
        testMatrixProperties();
        testInverseDirections();
        testCompositionOrder();
        testInvalidRotationAndArguments();
        testSlotRules();
        testRequestSizeMatching();
        testRedrawOnStaticRotation();
        System.out.println("DisplayRotationMatrixTest passed");
    }

    private static void testFourRotations() {
        float[][] expected = {
            IDENTITY.clone(),
            new float[] { 0f, -1f, 0f, 0f, 1f, 0f, 0f, 0f, 0f, 0f, 1f, 0f, 0f, 1f, 0f, 1f },
            new float[] { -1f, 0f, 0f, 0f, 0f, -1f, 0f, 0f, 0f, 0f, 1f, 0f, 1f, 1f, 0f, 1f },
            new float[] { 0f, 1f, 0f, 0f, -1f, 0f, 0f, 0f, 0f, 0f, 1f, 0f, 1f, 0f, 0f, 1f }
        };
        float[][] points = {
            { 0f, 0f }, { 1f, 0f }, { 0f, 1f }, { 1f, 1f },
            { 0.25f, 0.75f }, { 0.5f, 0.5f }
        };
        for (int r = 0; r < 4; r++) {
            float[] matrix = DisplayRotationMatrix.rotation(r);
            assertArray(expected[r], matrix, "rotation matrix r=" + r);
            for (float[] point : points) {
                float[] mapped = apply(matrix, point[0], point[1]);
                float[] want = centeredRotation(r, point[0], point[1]);
                assertClose(want[0], mapped[0], 1e-6f, "u mapping r=" + r);
                assertClose(want[1], mapped[1], 1e-6f, "v mapping r=" + r);
            }
        }
        // 手性锁定：r=1 为 (u,v)->(v,1-u)，r=3 为 (u,v)->(1-v,u)。
        assertClose(0f, apply(DisplayRotationMatrix.rotation(1), 1f, 0f)[0], 1e-6f, "r1 left");
        assertClose(0f, apply(DisplayRotationMatrix.rotation(1), 1f, 0f)[1], 1e-6f, "r1 left v");
        assertClose(1f, apply(DisplayRotationMatrix.rotation(3), 0f, 0f)[0], 1e-6f, "r3 left u");
        assertClose(0f, apply(DisplayRotationMatrix.rotation(3), 0f, 0f)[1], 1e-6f, "r3 left v");
        // 返回副本，调用方修改不会污染共享常量。
        float[] copy = DisplayRotationMatrix.rotation(1);
        copy[0] = 42f;
        assertArray(expected[1], DisplayRotationMatrix.rotation(1), "rotation array is copied");
    }

    /** Test-side explicit definition of the locked convention, centered at (0.5, 0.5). */
    private static float[] centeredRotation(int rotation, float u, float v) {
        switch (rotation) {
            case 0: return new float[] { u, v };
            case 1: return new float[] { v, 1f - u };
            case 2: return new float[] { 1f - u, 1f - v };
            case 3: return new float[] { 1f - v, u };
            default: throw new IllegalArgumentException("rotation");
        }
    }

    private static void testMatrixProperties() {
        for (int r = 0; r < 4; r++) {
            float[] m = DisplayRotationMatrix.rotation(r);
            // Affine 4x4 column-major: last row (0,0,0,1), z untouched.
            check(m[3] == 0f && m[7] == 0f && m[11] == 0f && m[15] == 1f,
                    "affine last row r=" + r);
            check(m[2] == 0f && m[6] == 0f && m[8] == 0f && m[9] == 0f && m[14] == 0f
                    && m[10] == 1f, "z axis untouched r=" + r);
            // Top-left 2x2 is an orthonormal rotation with determinant +1.
            float a = m[0], b = m[1], c = m[4], d = m[5];
            assertClose(0f, a * c + b * d, 1e-6f, "columns orthogonal r=" + r);
            assertClose(1f, a * a + b * b, 1e-6f, "first column unit r=" + r);
            assertClose(1f, c * c + d * d, 1e-6f, "second column unit r=" + r);
            assertClose(1f, a * d - b * c, 1e-6f, "determinant +1 r=" + r);
            // Center fixed, corners map to corners, four applications return identity.
            float[] center = apply(m, 0.5f, 0.5f);
            assertClose(0.5f, center[0], 1e-6f, "center u r=" + r);
            assertClose(0.5f, center[1], 1e-6f, "center v r=" + r);
            float[] p = { 0.13f, 0.87f };
            for (int i = 0; i < 4; i++) p = apply(DisplayRotationMatrix.rotation(r), p[0], p[1]);
            assertClose(0.13f, p[0], 1e-5f, "four-fold u r=" + r);
            assertClose(0.87f, p[1], 1e-5f, "four-fold v r=" + r);
        }
        assertArray(IDENTITY, DisplayRotationMatrix.rotation(0), "r=0 identity");
    }

    private static void testInverseDirections() {
        check(DisplayRotationMatrix.inverseRotation(0) == 0, "inverse 0");
        check(DisplayRotationMatrix.inverseRotation(1) == 3, "inverse 1");
        check(DisplayRotationMatrix.inverseRotation(2) == 2, "inverse 2");
        check(DisplayRotationMatrix.inverseRotation(3) == 1, "inverse 3");
        float[] probe = { 0.37f, 0.61f };
        for (int r = 0; r < 4; r++) {
            int inverse = DisplayRotationMatrix.inverseRotation(r);
            float[] forward = apply(DisplayRotationMatrix.rotation(r), probe[0], probe[1]);
            float[] roundTrip = apply(DisplayRotationMatrix.rotation(inverse),
                    forward[0], forward[1]);
            assertClose(probe[0], roundTrip[0], 1e-6f, "inverse round trip u r=" + r);
            assertClose(probe[1], roundTrip[1], 1e-6f, "inverse round trip v r=" + r);
            // Both multiplication orders of a rotation and its inverse are identity.
            assertNearIdentity(multiply(DisplayRotationMatrix.rotation(r),
                    DisplayRotationMatrix.rotation(inverse)), "matrix product r=" + r);
            assertNearIdentity(multiply(DisplayRotationMatrix.rotation(inverse),
                    DisplayRotationMatrix.rotation(r)), "reverse matrix product r=" + r);
        }
        // 显式锁定 r=3 是 r=1 的逆方向。
        float[] first = apply(DisplayRotationMatrix.rotation(1), probe[0], probe[1]);
        float[] back = apply(DisplayRotationMatrix.rotation(3), first[0], first[1]);
        assertClose(probe[0], back[0], 1e-6f, "r3 after r1 u");
        assertClose(probe[1], back[1], 1e-6f, "r3 after r1 v");
    }

    private static void testCompositionOrder() {
        // SurfaceTexture default y-flip matrix (column-major) as a concrete M_ST.
        float[] surfaceTexture = {
            1f, 0f, 0f, 0f,
            0f, -1f, 0f, 0f,
            0f, 0f, 1f, 0f,
            0f, 1f, 0f, 1f
        };
        assertArray(surfaceTexture, DisplayRotationMatrix.compose(surfaceTexture, 0),
                "compose with r=0 keeps M_ST");
        float[][] points = { { 0f, 0f }, { 1f, 0f }, { 0f, 1f }, { 1f, 1f }, { 0.2f, 0.3f } };
        for (int r = 0; r < 4; r++) {
            float[] composed = DisplayRotationMatrix.compose(surfaceTexture, r);
            for (float[] point : points) {
                float[] rotated = centeredRotation(r, point[0], point[1]);
                float[] want = apply(surfaceTexture, rotated[0], rotated[1]);
                float[] actual = apply(composed, point[0], point[1]);
                assertClose(want[0], actual[0], 1e-6f, "M_ST * M_rot u r=" + r);
                assertClose(want[1], actual[1], 1e-6f, "M_ST * M_rot v r=" + r);
            }
            // Out-parameter variant matches allocation-free multiplication order.
            float[] out = new float[16];
            DisplayRotationMatrix.compose(surfaceTexture, r, out);
            assertArray(composed, out, "compose out variant r=" + r);
        }
        // Arbitrary affine M_ST: composition equals the explicit matrix product.
        float[] arbitrary = {
            0.5f, -0.2f, 0f, 0f,
            0.1f, 0.9f, 0f, 0f,
            0f, 0f, 1f, 0f,
            0.05f, -0.07f, 0f, 1f
        };
        for (int r = 0; r < 4; r++) {
            assertArray(multiply(arbitrary, DisplayRotationMatrix.rotation(r)),
                    DisplayRotationMatrix.compose(arbitrary, r), "M_ST * M_rot(r) r=" + r);
        }
        // Out-parameter equals allocation result.
        float[] out = new float[16];
        DisplayRotationMatrix.compose(arbitrary, 3, out);
        assertArray(DisplayRotationMatrix.compose(arbitrary, 3), out, "compose arbitrary out");
    }

    private static void testInvalidRotationAndArguments() {
        for (int r = 0; r <= 3; r++) {
            check(DisplayRotationMatrix.isValidRotation(r), "valid rotation " + r);
        }
        check(!DisplayRotationMatrix.isValidRotation(-1), "negative rotation rejected");
        check(!DisplayRotationMatrix.isValidRotation(4), "rotation 4 rejected");
        expectIllegalArgument(() -> DisplayRotationMatrix.rotation(-1), "rotation(-1)");
        expectIllegalArgument(() -> DisplayRotationMatrix.rotation(4), "rotation(4)");
        expectIllegalArgument(() -> DisplayRotationMatrix.compose(new float[16], 4),
                "compose r=4");
        expectIllegalArgument(() -> DisplayRotationMatrix.compose(new float[15], 0),
                "compose short transform");
        expectIllegalArgument(() -> DisplayRotationMatrix.compose(new float[16], 0,
                new float[15]), "compose short out");
        expectIllegalArgument(() -> DisplayRotationMatrix.compose(null, 0),
                "compose null transform");
        expectIllegalArgument(() -> DisplayRotationMatrix.compose(new float[16], 0, null),
                "compose null out");
        expectIllegalArgument(() -> DisplayRotationMatrix.inverseRotation(4),
                "inverse r=4");
        expectIllegalArgument(() -> DisplayRotationMatrix.effectiveRotation(0, 0),
                "unknown sink");
    }

    private static void testSlotRules() {
        check(DisplayRotationMatrix.SINK_ACTIVITY == 1, "SINK_ACTIVITY is 1");
        check(DisplayRotationMatrix.SINK_PIP == 2, "SINK_PIP is 2");
        for (int r = 0; r <= 3; r++) {
            check(DisplayRotationMatrix.effectiveRotation(DisplayRotationMatrix.SINK_PIP, r) == r,
                    "PIP applies the full inverse rotation r=" + r);
        }
        check(DisplayRotationMatrix.effectiveRotation(DisplayRotationMatrix.SINK_ACTIVITY, 0) == 0,
                "activity rotation 0 stays 0");
        check(DisplayRotationMatrix.effectiveRotation(DisplayRotationMatrix.SINK_ACTIVITY, 1) == 0,
                "activity rotation 1 keeps sideways buffer");
        check(DisplayRotationMatrix.effectiveRotation(DisplayRotationMatrix.SINK_ACTIVITY, 2) == 2,
                "activity rotation 2 flips upright");
        check(DisplayRotationMatrix.effectiveRotation(DisplayRotationMatrix.SINK_ACTIVITY, 3) == 0,
                "activity rotation 3 keeps sideways buffer");
        // 反向对照：若 activity 槽位直接用 rotation，r=1 会被错误补偿成正向横躺小窗。
        check(DisplayRotationMatrix.effectiveRotation(DisplayRotationMatrix.SINK_ACTIVITY, 1)
                        != DisplayRotationMatrix.effectiveRotation(DisplayRotationMatrix.SINK_PIP, 1),
                "activity and pip must differ at r=1");
    }

    private static void testRequestSizeMatching() {
        // Natural portrait 1264x2780; rot 0/2 keep logical dims, rot 1/3 swap them.
        check(DisplayRotationMatrix.matchesRequestSize(0, 1264, 2780, 1264, 2780),
                "rot 0 natural size matches");
        check(DisplayRotationMatrix.matchesRequestSize(2, 1264, 2780, 1264, 2780),
                "rot 2 natural size matches");
        check(DisplayRotationMatrix.matchesRequestSize(1, 1264, 2780, 2780, 1264),
                "rot 1 swapped size matches");
        check(DisplayRotationMatrix.matchesRequestSize(3, 1264, 2780, 2780, 1264),
                "rot 3 swapped size matches");
        check(!DisplayRotationMatrix.matchesRequestSize(0, 1264, 2780, 2780, 1264),
                "rot 0 rejects swapped size");
        check(!DisplayRotationMatrix.matchesRequestSize(2, 1264, 2780, 2780, 1264),
                "rot 2 rejects swapped size");
        check(!DisplayRotationMatrix.matchesRequestSize(1, 1264, 2780, 1264, 2780),
                "rot 1 rejects natural size");
        check(!DisplayRotationMatrix.matchesRequestSize(3, 1264, 2780, 1264, 2780),
                "rot 3 rejects natural size");
        check(DisplayRotationMatrix.matchesRequestSize(1, 1080, 2400, 2400, 1080),
                "rot 1 swapped 1080x2400 matches");
        check(!DisplayRotationMatrix.matchesRequestSize(4, 1264, 2780, 2780, 1264),
                "invalid rotation rejected");
        check(!DisplayRotationMatrix.matchesRequestSize(0, 1264, 2780, 0, 2780),
                "zero request width rejected");
        check(!DisplayRotationMatrix.matchesRequestSize(0, 1264, 2780, -1264, 2780),
                "negative request width rejected");
        check(!DisplayRotationMatrix.matchesRequestSize(0, 0, 2780, 0, 2780),
                "zero natural dims rejected");
    }

    private static void testRedrawOnStaticRotation() {
        check(!DisplayRotationMatrix.needsRedraw(true, 7, 7, 0, 0),
                "same generation/frame/rotation skips redraw");
        check(!DisplayRotationMatrix.needsRedraw(true, 7, 7, 2, 2),
                "same 180 rotation skips redraw");
        check(DisplayRotationMatrix.needsRedraw(true, 7, 7, 0, 2),
                "static 0->2 rotation triggers redraw");
        check(DisplayRotationMatrix.needsRedraw(true, 7, 7, 2, 0),
                "static 2->0 rotation triggers redraw");
        check(DisplayRotationMatrix.needsRedraw(true, 7, 7, 1, 3),
                "static 1->3 rotation triggers redraw");
        check(DisplayRotationMatrix.needsRedraw(true, 7, 7, 3, 1),
                "static 3->1 rotation triggers redraw");
        check(DisplayRotationMatrix.needsRedraw(false, 7, 7, 0, 0),
                "generation change triggers redraw");
        check(DisplayRotationMatrix.needsRedraw(true, 6, 7, 0, 0),
                "frame change triggers redraw");
    }

    /** Column-major 4x4 applied to (u, v, 0, 1). */
    private static float[] apply(float[] matrix, float u, float v) {
        return new float[] {
            matrix[0] * u + matrix[4] * v + matrix[12],
            matrix[1] * u + matrix[5] * v + matrix[13]
        };
    }

    private static float[] multiply(float[] a, float[] b) {
        float[] result = new float[16];
        for (int col = 0; col < 4; col++) {
            for (int row = 0; row < 4; row++) {
                float sum = 0f;
                for (int k = 0; k < 4; k++) {
                    sum += a[k * 4 + row] * b[col * 4 + k];
                }
                result[col * 4 + row] = sum;
            }
        }
        return result;
    }

    private static void assertNearIdentity(float[] matrix, String label) {
        assertArray(IDENTITY, matrix, label);
    }

    private static void assertArray(float[] expected, float[] actual, String label) {
        if (expected.length != actual.length) {
            throw new AssertionError(label + ": length mismatch");
        }
        for (int i = 0; i < expected.length; i++) {
            if (Math.abs(expected[i] - actual[i]) > 1e-6f) {
                throw new AssertionError(label + ": index " + i + " expected " + expected[i]
                        + " but got " + actual[i]);
            }
        }
    }

    private static void assertClose(float expected, float actual, float tolerance, String label) {
        if (Math.abs(expected - actual) > tolerance) {
            throw new AssertionError(label + ": expected " + expected + " but got " + actual);
        }
    }

    private static void expectIllegalArgument(Runnable action, String label) {
        try {
            action.run();
        } catch (IllegalArgumentException expected) {
            return;
        }
        throw new AssertionError(label + ": expected IllegalArgumentException");
    }

    private static void check(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }
}
