package com.mobileuse.vnext;

/**
 * 虚拟屏只读预览 HUD 的纯 Java 几何投影与钳位缩放规则，不依赖 {@code android.*}。
 * 与 {@link DisplayRotationMatrix} 的槽位旋转补偿约定严格一致。
 */
final class PreviewHudGeometry {
    static final float MIN_SCALE = 0.45f;
    static final float MAX_SCALE = 1.0f;
    static final float SCALE_REF_DP = 320f;
    static final float MIN_STROKE_DP = 1.4f;
    static final float MIN_DOT_RADIUS_DP = 2.8f;
    static final float LARGE_RECT_AREA_RATIO = 0.60f;

    private PreviewHudGeometry() {
    }

    static final class PointF {
        final float x;
        final float y;

        PointF(float x, float y) {
            this.x = x;
            this.y = y;
        }
    }

    static final class RectF {
        final float left;
        final float top;
        final float right;
        final float bottom;

        RectF(float left, float top, float right, float bottom) {
            this.left = left;
            this.top = top;
            this.right = right;
            this.bottom = bottom;
        }
    }

    /**
     * 把逻辑归一化坐标 {@code (lx, ly)} 映射到指定预览槽位的归一化视图坐标：
     * <ul>
     *   <li>{@link DisplayRotationMatrix#SINK_PIP}（{@code r=0,1,2,3}）与
     *       {@link DisplayRotationMatrix#SINK_ACTIVITY}（{@code r=0,2}）：{@code (lx, ly)}</li>
     *   <li>{@link DisplayRotationMatrix#SINK_ACTIVITY}（{@code r=1}）：{@code (1 - ly, lx)}</li>
     *   <li>{@link DisplayRotationMatrix#SINK_ACTIVITY}（{@code r=3}）：{@code (ly, 1 - lx)}</li>
     * </ul>
     */
    static PointF mapNormalized(int sink, int rotation, float lx, float ly) {
        if (!DisplayRotationMatrix.isValidRotation(rotation)) {
            throw new IllegalArgumentException("rotation");
        }
        if (sink == DisplayRotationMatrix.SINK_PIP) {
            return new PointF(lx, ly);
        }
        if (sink == DisplayRotationMatrix.SINK_ACTIVITY) {
            if (rotation == 1) {
                return new PointF(1f - ly, lx);
            }
            if (rotation == 3) {
                return new PointF(ly, 1f - lx);
            }
            return new PointF(lx, ly);
        }
        throw new IllegalArgumentException("sink");
    }

    static PointF mapPoint(int sink, int rotation, int screenWidth, int screenHeight,
            int x, int y, float viewWidth, float viewHeight) {
        requireScreenSize(screenWidth, screenHeight);
        PointF norm = mapNormalized(sink, rotation, x / (float) screenWidth, y / (float) screenHeight);
        return new PointF(norm.x * viewWidth, norm.y * viewHeight);
    }

    static PointF mapPoint(int sink, int rotation, int screenWidth, int screenHeight,
            PreviewHudWireRules.IntPoint point, float viewWidth, float viewHeight) {
        if (point == null) {
            throw new IllegalArgumentException("point");
        }
        return mapPoint(sink, rotation, screenWidth, screenHeight, point.x, point.y, viewWidth, viewHeight);
    }

    static RectF mapRectNormalized(int sink, int rotation, float left, float top, float right, float bottom) {
        PointF p1 = mapNormalized(sink, rotation, left, top);
        PointF p2 = mapNormalized(sink, rotation, right, bottom);
        return new RectF(
                Math.min(p1.x, p2.x),
                Math.min(p1.y, p2.y),
                Math.max(p1.x, p2.x),
                Math.max(p1.y, p2.y));
    }

    static RectF mapRect(int sink, int rotation, int screenWidth, int screenHeight,
            int left, int top, int right, int bottom, float viewWidth, float viewHeight) {
        requireScreenSize(screenWidth, screenHeight);
        RectF norm = mapRectNormalized(sink, rotation,
                left / (float) screenWidth,
                top / (float) screenHeight,
                right / (float) screenWidth,
                bottom / (float) screenHeight);
        return new RectF(
                norm.left * viewWidth,
                norm.top * viewHeight,
                norm.right * viewWidth,
                norm.bottom * viewHeight);
    }

    static RectF mapRect(int sink, int rotation, int screenWidth, int screenHeight,
            PreviewHudWireRules.IntRect rect, float viewWidth, float viewHeight) {
        if (rect == null) {
            throw new IllegalArgumentException("rect");
        }
        return mapRect(sink, rotation, screenWidth, screenHeight,
                rect.left, rect.top, rect.right, rect.bottom, viewWidth, viewHeight);
    }

    static float scaleFactor(float canvasWidthDp, float canvasHeightDp) {
        float w = Float.isNaN(canvasWidthDp) ? 0f : Math.max(0f, canvasWidthDp);
        float h = Float.isNaN(canvasHeightDp) ? 0f : Math.max(0f, canvasHeightDp);
        float shortSide = Math.min(w, h);
        return clamp(shortSide / SCALE_REF_DP, MIN_SCALE, MAX_SCALE);
    }

    static float strokeDp(float baseStrokeDp, float scale) {
        return Math.max(MIN_STROKE_DP, baseStrokeDp * scale);
    }

    static float dotRadiusDp(float baseRadiusDp, float scale) {
        return Math.max(MIN_DOT_RADIUS_DP, baseRadiusDp * scale);
    }

    static boolean shouldSkipFill(String kind, int screenWidth, int screenHeight,
            PreviewHudWireRules.IntRect rect) {
        if (PreviewHudWireRules.KIND_SCROLL.equals(kind)) {
            return true;
        }
        if (rect == null || screenWidth <= 0 || screenHeight <= 0) {
            return true;
        }
        return shouldSkipFill(kind, rect.area(), (long) screenWidth * (long) screenHeight);
    }

    static boolean shouldSkipFill(String kind, long rectArea, long screenArea) {
        if (PreviewHudWireRules.KIND_SCROLL.equals(kind)) {
            return true;
        }
        if (rectArea <= 0L || screenArea <= 0L) {
            return true;
        }
        return (double) rectArea > LARGE_RECT_AREA_RATIO * (double) screenArea;
    }

    static float keyPillMaxWidth(float viewWidth, float margin) {
        float w = Float.isNaN(viewWidth) ? 0f : Math.max(0f, viewWidth);
        float m = Float.isNaN(margin) ? 0f : Math.max(0f, margin);
        return Math.max(0f, w - 2f * m);
    }

    private static void requireScreenSize(int screenWidth, int screenHeight) {
        if (screenWidth <= 0 || screenHeight <= 0) {
            throw new IllegalArgumentException("screen size");
        }
    }

    private static float clamp(float value, float min, float max) {
        if (value < min) return min;
        if (value > max) return max;
        return value;
    }
}
