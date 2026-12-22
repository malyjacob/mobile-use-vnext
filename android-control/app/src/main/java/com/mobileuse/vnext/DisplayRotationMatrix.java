package com.mobileuse.vnext;

/**
 * 虚拟屏显示旋转的纯 Java 矩阵工具，供 {@link VirtualDisplayRenderer} 与
 * {@link VisualGlSampler} 共用，不依赖 {@code android.*}，可在宿主 JVM 直接单测。
 *
 * <p>SurfaceTexture 的 {@code getTransformMatrix} 产出 4x4 列主序矩阵 {@code M_ST}，
 * 把标准 OpenGL 纹理坐标 {@code (u, v)}（左下为原点）映射到消费缓冲区采样坐标。
 * 显示旋转角 {@code r ∈ {0, 1, 2, 3}}（分别对应 Surface.ROTATION_0/90/180/270）的补偿
 * 由围绕纹理中心 {@code (0.5, 0.5)} 的纯 2D 旋转 {@code M_rot(r)} 表达：
 * <ul>
 *   <li>{@code r = 0}: {@code (u, v) -> (u, v)}</li>
 *   <li>{@code r = 1}: {@code (u, v) -> (v, 1 - u)}（逆转 SurfaceFlinger 的 ROT_90）</li>
 *   <li>{@code r = 2}: {@code (u, v) -> (1 - u, 1 - v)}</li>
 *   <li>{@code r = 3}: {@code (u, v) -> (1 - v, u)}（r = 1 的逆）</li>
 * </ul>
 * 着色器前复合为 {@code M_final = M_ST * M_rot(r)}；矩阵按列主序保存，可直接传给
 * {@code glUniformMatrix4fv(..., transpose = false, ...)}。
 */
final class DisplayRotationMatrix {
    static final int SINK_ACTIVITY = 1;
    static final int SINK_PIP = 2;
    private static final int MATRIX_SIZE = 16;

    /** r=0/1/2/3 绕 (0.5, 0.5) 的旋转，列主序 4x4。 */
    private static final float[][] ROTATIONS = {
        {
            1f, 0f, 0f, 0f,
            0f, 1f, 0f, 0f,
            0f, 0f, 1f, 0f,
            0f, 0f, 0f, 1f
        },
        {
            0f, -1f, 0f, 0f,
            1f, 0f, 0f, 0f,
            0f, 0f, 1f, 0f,
            0f, 1f, 0f, 1f
        },
        {
            -1f, 0f, 0f, 0f,
            0f, -1f, 0f, 0f,
            0f, 0f, 1f, 0f,
            1f, 1f, 0f, 1f
        },
        {
            0f, 1f, 0f, 0f,
            -1f, 0f, 0f, 0f,
            0f, 0f, 1f, 0f,
            1f, 0f, 0f, 1f
        }
    };

    private DisplayRotationMatrix() {
    }

    static boolean isValidRotation(int rotation) {
        return rotation >= 0 && rotation <= 3;
    }

    /** r 的反向旋转角：0->0、1<->3、2->2。 */
    static int inverseRotation(int rotation) {
        return (4 - requireRotation(rotation)) & 3;
    }

    /** 返回旋转矩阵副本，调用方可以安全修改。 */
    static float[] rotation(int rotation) {
        return ROTATIONS[requireRotation(rotation)].clone();
    }

    /** 按 {@code M_ST * M_rot(r)} 复合，返回新数组。 */
    static float[] compose(float[] transform, int rotation) {
        float[] composed = new float[MATRIX_SIZE];
        compose(transform, rotation, composed);
        return composed;
    }

    /** 按 {@code M_ST * M_rot(r)} 复合写入 {@code out}；{@code out} 不得与 {@code transform} 同引用。 */
    static void compose(float[] transform, int rotation, float[] out) {
        if (transform == null || transform.length != MATRIX_SIZE
                || out == null || out.length != MATRIX_SIZE) {
            throw new IllegalArgumentException("matrix");
        }
        float[] rot = ROTATIONS[requireRotation(rotation)];
        // 列主序：(A * B)[col, row] = sum_k A[k, row] * B[col, k]。
        for (int col = 0; col < 4; col++) {
            for (int row = 0; row < 4; row++) {
                float sum = 0f;
                for (int k = 0; k < 4; k++) {
                    sum += transform[k * 4 + row] * rot[col * 4 + k];
                }
                out[col * 4 + row] = sum;
            }
        }
    }

    /**
     * 槽位旋转补偿规则：SINK_PIP 对四向旋转全部施加逆向旋转保持画面正向；
     * SINK_ACTIVITY 仅在倒置竖屏（r=2）摆正，0/1/3 保持原缓冲（横屏内容 90° 横躺
     * 铺满原竖长画布框）。
     */
    static int effectiveRotation(int sink, int rotation) {
        int valid = requireRotation(rotation);
        if (sink == SINK_PIP) {
            return valid;
        }
        if (sink == SINK_ACTIVITY) {
            return valid == 2 ? 2 : 0;
        }
        throw new IllegalArgumentException("sink");
    }

    /** 提案 §4.4：rot 0/2 的请求逻辑宽高等于自然宽高，rot 1/3 等于交换后的自然宽高。 */
    static boolean matchesRequestSize(int rotation, int naturalWidth, int naturalHeight,
            int requestWidth, int requestHeight) {
        if (!isValidRotation(rotation) || naturalWidth <= 0 || naturalHeight <= 0
                || requestWidth <= 0 || requestHeight <= 0) {
            return false;
        }
        if (rotation == 1 || rotation == 3) {
            return requestWidth == naturalHeight && requestHeight == naturalWidth;
        }
        return requestWidth == naturalWidth && requestHeight == naturalHeight;
    }

    /**
     * 预览绘制去重：代次、帧序号与旋转角全部相同才可跳过；
     * 静态 0↔2 / 1↔3 旋转不改变帧序号，必须因旋转角不同而触发重绘。
     */
    static boolean needsRedraw(boolean sameGeneration, long drawnFrame, long frame,
            int drawnRotation, int rotation) {
        return !sameGeneration || drawnFrame != frame || drawnRotation != rotation;
    }

    private static int requireRotation(int rotation) {
        if (!isValidRotation(rotation)) {
            throw new IllegalArgumentException("rotation");
        }
        return rotation;
    }
}
