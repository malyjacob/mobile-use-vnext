package com.mobileuse.vnext;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.DashPathEffect;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.os.SystemClock;
import android.text.TextPaint;
import android.text.TextUtils;
import android.util.AttributeSet;
import android.util.TypedValue;
import android.view.MotionEvent;
import android.view.View;

import java.util.List;

/**
 * Pure local, non-interactive overlay view that renders engine-projected
 * {@link PreviewHudTracker} action trajectories over a preview {@code TextureView}.
 *
 * <p>It never writes to the virtual display surface, never intercepts touch events,
 * and stops scheduling animation invalidations as soon as active items expire.</p>
 */
public final class PreviewHudView extends View {
    private static final int COLOR_HALO = 0xB80F172A;
    private static final int COLOR_AIM = 0xFF60A5FA;
    private static final int COLOR_ACTION = 0xFF38BDF8;
    private static final int COLOR_ACTION_CORE = 0xFFE0F2FE;
    private static final int COLOR_FAILED = 0xFFEF4444;
    private static final int COLOR_ALERT = 0xFFF59E0B;
    private static final int COLOR_PILL_BG = 0xCC111827;
    private static final int COLOR_PILL_BORDER = 0x66FFFFFF;
    private static final int COLOR_PILL_TEXT = 0xFFF8FAFC;
    private static final int COLOR_BADGE_BG = 0xE60F172A;

    private static final long AIM_PULSE_PERIOD_MS = 900L;
    private static final long TAP_RIPPLE_MS = 550L;
    private static final long DOUBLE_TAP_OFFSET_MS = 160L;
    private static final long LONG_PRESS_DEFAULT_MS = 700L;
    private static final long SWIPE_DEFAULT_MS = 350L;
    private static final long SCROLL_DEFAULT_MS = 450L;
    private static final long PINCH_DURATION_MS = 450L;
    private static final long CARET_PERIOD_MS = 600L;

    private final PreviewHudTracker.Listener trackerListener = this::invalidate;
    private final Paint haloPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint strokePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint fillPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint badgePaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final TextPaint keyTextPaint = new TextPaint(Paint.ANTI_ALIAS_FLAG);
    private final RectF workRect = new RectF();
    private final RectF pillRect = new RectF();
    private final Path arrowPath = new Path();
    private final Path bracketPath = new Path();

    private PreviewHudTracker tracker;
    private boolean listenerRegistered;
    private int sink = DisplayRotationMatrix.SINK_PIP;
    private VirtualDisplayHost.Descriptor display;
    private float density = 1f;
    private float cachedDashScale = -1f;
    private float cachedDashDensity = -1f;
    private DashPathEffect cachedDash;
    private DashPathEffect cachedScrollDash;

    public PreviewHudView(Context context) {
        super(context);
        init(context);
    }

    public PreviewHudView(Context context, AttributeSet attrs) {
        super(context, attrs);
        init(context);
    }

    public PreviewHudView(Context context, AttributeSet attrs, int defStyleAttr) {
        super(context, attrs, defStyleAttr);
        init(context);
    }

    private void init(Context context) {
        setClickable(false);
        setFocusable(false);
        setFocusableInTouchMode(false);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
        setWillNotDraw(false);
        density = context.getResources().getDisplayMetrics().density;

        haloPaint.setStyle(Paint.Style.STROKE);
        haloPaint.setStrokeCap(Paint.Cap.ROUND);
        haloPaint.setStrokeJoin(Paint.Join.ROUND);

        strokePaint.setStyle(Paint.Style.STROKE);
        strokePaint.setStrokeCap(Paint.Cap.ROUND);
        strokePaint.setStrokeJoin(Paint.Join.ROUND);

        fillPaint.setStyle(Paint.Style.FILL);

        badgePaint.setStyle(Paint.Style.FILL);

        keyTextPaint.setTypeface(Typeface.MONOSPACE);
        keyTextPaint.setColor(COLOR_PILL_TEXT);
    }

    @Override
    public boolean onTouchEvent(MotionEvent event) {
        return false;
    }

    void bind(PreviewHudTracker nextTracker, int nextSink) {
        if (tracker == nextTracker && sink == nextSink) {
            if (isAttachedToWindow()) {
                registerListener();
            }
            invalidate();
            return;
        }
        unregisterListener();
        tracker = nextTracker;
        sink = nextSink;
        if (isAttachedToWindow()) {
            registerListener();
        }
        invalidate();
    }

    void setDisplay(VirtualDisplayHost.Descriptor nextDisplay) {
        if (sameDisplay(display, nextDisplay)) {
            return;
        }
        display = nextDisplay;
        invalidate();
    }

    void unbind() {
        unregisterListener();
        tracker = null;
        display = null;
        invalidate();
    }

    @Override
    protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        density = getResources().getDisplayMetrics().density;
        registerListener();
        invalidate();
    }

    @Override
    protected void onDetachedFromWindow() {
        unregisterListener();
        super.onDetachedFromWindow();
    }

    private void registerListener() {
        if (tracker != null && !listenerRegistered) {
            tracker.addListener(trackerListener);
            listenerRegistered = true;
        }
    }

    private void unregisterListener() {
        if (tracker != null && listenerRegistered) {
            tracker.removeListener(trackerListener);
            listenerRegistered = false;
        }
    }

    private static boolean sameDisplay(VirtualDisplayHost.Descriptor a,
            VirtualDisplayHost.Descriptor b) {
        if (a == b) {
            return true;
        }
        if (a == null || b == null) {
            return false;
        }
        return a.width == b.width
                && a.height == b.height
                && a.rotation == b.rotation
                && TextUtils.equals(a.generation, b.generation);
    }

    @Override
    protected void onDraw(Canvas canvas) {
        PreviewHudTracker currentTracker = tracker;
        VirtualDisplayHost.Descriptor currentDisplay = display;
        int viewW = getWidth();
        int viewH = getHeight();
        if (currentTracker == null || currentDisplay == null || viewW <= 0 || viewH <= 0) {
            return;
        }
        density = getResources().getDisplayMetrics().density;
        float scale = PreviewHudGeometry.scaleFactor(viewW / density, viewH / density);
        long now = SystemClock.elapsedRealtime();

        boolean drewAny = false;
        List<PreviewHudTracker.TrackedEvent> spatial = currentTracker.spatialSnapshot(now);
        for (int i = 0; i < spatial.size(); i++) {
            PreviewHudTracker.TrackedEvent item = spatial.get(i);
            if (!item.event.matchesDisplay(currentDisplay.generation, currentDisplay.width,
                    currentDisplay.height, currentDisplay.rotation)) {
                continue;
            }
            if (item.effectiveAlpha <= 0.005f) {
                continue;
            }
            drawSpatial(canvas, item, now, viewW, viewH, scale);
            drewAny = true;
        }

        PreviewHudTracker.TrackedEvent keyItem = currentTracker.keySnapshot(now);
        if (keyItem != null
                && keyItem.event.matchesDisplay(currentDisplay.generation, currentDisplay.width,
                        currentDisplay.height, currentDisplay.rotation)
                && keyItem.effectiveAlpha > 0.005f) {
            drawKeyPill(canvas, keyItem, viewW, scale);
            drewAny = true;
        }

        if (drewAny && currentTracker.hasActiveItems(now)) {
            postInvalidateOnAnimation();
        }
    }

    private void drawSpatial(Canvas canvas, PreviewHudTracker.TrackedEvent item, long now,
            int viewW, int viewH, float scale) {
        PreviewHudWireRules.PreviewHudEvent ev = item.event;
        String stage = ev.stage;
        boolean isAim = PreviewHudWireRules.STAGE_AIM.equals(stage);
        boolean isActive = PreviewHudWireRules.STAGE_ACTIVE.equals(stage);
        boolean isFailed = PreviewHudWireRules.STAGE_FAILED.equals(stage);
        boolean isAlert = PreviewHudWireRules.STAGE_UNCERTAIN.equals(stage)
                || PreviewHudWireRules.STAGE_PARTIAL.equals(stage);
        boolean dashed = isAim || isFailed || isAlert;

        float baseAlpha = item.effectiveAlpha;
        if (isAim) {
            float phase = (item.elapsedMs % AIM_PULSE_PERIOD_MS) / (float) AIM_PULSE_PERIOD_MS;
            float breath = 0.50f + 0.15f * (float) Math.sin(phase * 2.0 * Math.PI);
            baseAlpha *= breath;
        }
        if (baseAlpha <= 0.005f) {
            return;
        }

        int color = colorForStage(stage);
        float stroke = dp(PreviewHudGeometry.strokeDp(2.2f, scale));
        float halo = stroke + dp(PreviewHudGeometry.strokeDp(1.7f, scale));
        float dotR = dp(PreviewHudGeometry.dotRadiusDp(4.2f, scale));
        float rippleMaxR = dp(Math.max(12f, 26f * scale));
        float arcR = dp(Math.max(12f, 22f * scale));
        DashPathEffect dash = dashed ? getDashEffect(scale) : null;
        DashPathEffect scrollDash = null;

        // 1. Optional target / scroll container box.
        PreviewHudGeometry.RectF mappedRect = null;
        if (ev.targetRect != null) {
            mappedRect = PreviewHudGeometry.mapRect(sink, ev.rotation, ev.screenWidth,
                    ev.screenHeight, ev.targetRect, viewW, viewH);
            boolean skipFill = PreviewHudGeometry.shouldSkipFill(ev.kind,
                    ev.screenWidth, ev.screenHeight, ev.targetRect);
            boolean isScroll = PreviewHudWireRules.KIND_SCROLL.equals(ev.kind);
            if (isScroll && !dashed) {
                scrollDash = getScrollDashEffect(scale);
            }
            drawTargetRect(canvas, mappedRect, color, baseAlpha, stroke, halo,
                    scale, skipFill, isScroll, dashed || isScroll,
                    isScroll && !dashed ? scrollDash : dash);
        }

        long stageElapsed = Math.max(0L, now - item.stageStartMs);
        String kind = ev.kind;

        // 2. Per-kind spatial mark.
        if (PreviewHudWireRules.KIND_TAP.equals(kind)) {
            PreviewHudGeometry.PointF pt = mappedPoint(ev, viewW, viewH);
            if (pt != null) {
                if (isAim) {
                    drawCrosshair(canvas, pt.x, pt.y, dp(Math.max(6f, 11f * scale)),
                            color, baseAlpha, stroke, halo);
                } else {
                    if (isActive) {
                        float progress = clamp01(stageElapsed / (float) TAP_RIPPLE_MS);
                        drawRipple(canvas, pt.x, pt.y, dotR + progress * (rippleMaxR - dotR),
                                color, baseAlpha * (1f - progress * 0.72f), stroke, halo);
                    } else if (PreviewHudWireRules.STAGE_SUCCEEDED.equals(stage)) {
                        drawRipple(canvas, pt.x, pt.y, rippleMaxR * 0.78f,
                                color, baseAlpha * 0.55f, stroke, halo);
                    }
                    drawDot(canvas, pt.x, pt.y, dotR, color, baseAlpha, halo);
                }
            }
        } else if (PreviewHudWireRules.KIND_DOUBLE_TAP.equals(kind)) {
            PreviewHudGeometry.PointF pt = mappedPoint(ev, viewW, viewH);
            if (pt != null) {
                if (isAim) {
                    drawCrosshair(canvas, pt.x, pt.y, dp(Math.max(6f, 11f * scale)),
                            color, baseAlpha, stroke, halo);
                } else {
                    if (isActive) {
                        float p1 = clamp01(stageElapsed / (float) TAP_RIPPLE_MS);
                        drawRipple(canvas, pt.x, pt.y, dotR + p1 * (rippleMaxR - dotR),
                                color, baseAlpha * (1f - p1 * 0.72f), stroke, halo);
                        if (stageElapsed >= DOUBLE_TAP_OFFSET_MS) {
                            float p2 = clamp01((stageElapsed - DOUBLE_TAP_OFFSET_MS)
                                    / (float) TAP_RIPPLE_MS);
                            drawRipple(canvas, pt.x, pt.y, dotR + p2 * (rippleMaxR - dotR),
                                    color, baseAlpha * (1f - p2 * 0.72f), stroke, halo);
                        }
                    } else if (PreviewHudWireRules.STAGE_SUCCEEDED.equals(stage)) {
                        drawRipple(canvas, pt.x, pt.y, rippleMaxR * 0.62f,
                                color, baseAlpha * 0.55f, stroke, halo);
                        drawRipple(canvas, pt.x, pt.y, rippleMaxR * 0.92f,
                                color, baseAlpha * 0.42f, stroke, halo);
                    }
                    drawDot(canvas, pt.x, pt.y, dotR, color, baseAlpha, halo);
                }
            }
        } else if (PreviewHudWireRules.KIND_LONG_PRESS.equals(kind)) {
            PreviewHudGeometry.PointF pt = mappedPoint(ev, viewW, viewH);
            if (pt != null) {
                if (isAim) {
                    drawCrosshair(canvas, pt.x, pt.y, dp(Math.max(6f, 11f * scale)),
                            color, baseAlpha, stroke, halo);
                } else {
                    long dur = ev.durationMs != null ? ev.durationMs.intValue() : LONG_PRESS_DEFAULT_MS;
                    float sweep = isActive ? 360f * clamp01(stageElapsed / (float) dur) : 360f;
                    workRect.set(pt.x - arcR, pt.y - arcR, pt.x + arcR, pt.y + arcR);
                    drawArc(canvas, workRect, -90f, sweep, color, baseAlpha, stroke * 1.15f,
                            halo + stroke * 0.2f, dash);
                    drawDot(canvas, pt.x, pt.y, dotR * 1.05f, color, baseAlpha, halo);
                }
            }
        } else if (PreviewHudWireRules.KIND_SWIPE.equals(kind)
                || PreviewHudWireRules.KIND_SCROLL.equals(kind)) {
            if (ev.from != null && ev.to != null) {
                PreviewHudGeometry.PointF from = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                        ev.screenWidth, ev.screenHeight, ev.from, viewW, viewH);
                PreviewHudGeometry.PointF to = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                        ev.screenWidth, ev.screenHeight, ev.to, viewW, viewH);
                long defaultDur = PreviewHudWireRules.KIND_SCROLL.equals(kind)
                        ? SCROLL_DEFAULT_MS : SWIPE_DEFAULT_MS;
                long dur = ev.durationMs != null ? ev.durationMs.intValue() : defaultDur;
                float progress = isActive ? clamp01(stageElapsed / (float) dur) : 1f;
                drawTrajectory(canvas, from.x, from.y, to.x, to.y, progress, isActive, isAim,
                        color, baseAlpha, stroke, halo, dotR, scale, dash);
            }
        } else if (PreviewHudWireRules.KIND_PINCH.equals(kind)) {
            if (ev.from != null && ev.to != null && ev.from2 != null && ev.to2 != null) {
                PreviewHudGeometry.PointF f1 = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                        ev.screenWidth, ev.screenHeight, ev.from, viewW, viewH);
                PreviewHudGeometry.PointF t1 = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                        ev.screenWidth, ev.screenHeight, ev.to, viewW, viewH);
                PreviewHudGeometry.PointF f2 = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                        ev.screenWidth, ev.screenHeight, ev.from2, viewW, viewH);
                PreviewHudGeometry.PointF t2 = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                        ev.screenWidth, ev.screenHeight, ev.to2, viewW, viewH);
                long dur = ev.durationMs != null ? ev.durationMs.intValue() : PINCH_DURATION_MS;
                float progress = isActive ? clamp01(stageElapsed / (float) dur) : 1f;
                drawTrajectory(canvas, f1.x, f1.y, t1.x, t1.y, progress, isActive, isAim,
                        color, baseAlpha, stroke, halo, dotR * 0.9f, scale, dash);
                drawTrajectory(canvas, f2.x, f2.y, t2.x, t2.y, progress, isActive, isAim,
                        color, baseAlpha, stroke, halo, dotR * 0.9f, scale, dash);
                float cx;
                float cy;
                if (ev.point != null) {
                    PreviewHudGeometry.PointF center = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                            ev.screenWidth, ev.screenHeight, ev.point, viewW, viewH);
                    cx = center.x;
                    cy = center.y;
                } else {
                    cx = (f1.x + f2.x) * 0.5f;
                    cy = (f1.y + f2.y) * 0.5f;
                }
                drawCrosshair(canvas, cx, cy, dp(Math.max(5f, 9f * scale)),
                        color, baseAlpha * 0.9f, stroke * 0.85f, halo * 0.85f);
            }
        } else if (PreviewHudWireRules.KIND_TEXT.equals(kind)) {
            if (ev.point != null) {
                PreviewHudGeometry.PointF pt = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                        ev.screenWidth, ev.screenHeight, ev.point, viewW, viewH);
                if (isAim) {
                    drawCrosshair(canvas, pt.x, pt.y, dp(Math.max(5f, 9f * scale)),
                            color, baseAlpha, stroke, halo);
                } else {
                    if (isActive) {
                        float progress = clamp01(stageElapsed / (float) TAP_RIPPLE_MS);
                        drawRipple(canvas, pt.x, pt.y, dotR + progress * (rippleMaxR * 0.85f - dotR),
                                color, baseAlpha * (1f - progress * 0.72f), stroke, halo);
                    }
                    drawDot(canvas, pt.x, pt.y, dotR * 0.85f, color, baseAlpha, halo);
                }
            }
            if (mappedRect != null && !isAim) {
                float boxW = mappedRect.right - mappedRect.left;
                float boxH = mappedRect.bottom - mappedRect.top;
                if (boxW >= dp(8f) && boxH >= dp(8f)) {
                    float caretAlpha = baseAlpha;
                    if (isActive) {
                        boolean on = (stageElapsed % CARET_PERIOD_MS) < (CARET_PERIOD_MS / 2L);
                        caretAlpha *= on ? 1.0f : 0.25f;
                    }
                    float cx = mappedRect.left + Math.min(dp(12f * scale), boxW * 0.18f);
                    float padY = Math.min(boxH * 0.22f, dp(6f * scale));
                    float cyTop = mappedRect.top + padY;
                    float cyBot = mappedRect.bottom - padY;
                    if (cyBot - cyTop > dp(4f)) {
                        drawLine(canvas, cx, cyTop, cx, cyBot, color, caretAlpha, stroke, halo, null);
                    }
                }
            }
        }

        // 3. Minimal terminal alert badge (× for failed, ! for uncertain/partial).
        if (isFailed || isAlert) {
            float[] anchor = badgeAnchor(ev, mappedRect, viewW, viewH);
            if (anchor != null) {
                drawBadge(canvas, anchor[0], anchor[1], isFailed ? COLOR_FAILED : COLOR_ALERT,
                        isFailed, baseAlpha, scale, viewW, viewH);
            }
        }
    }

    private void drawTargetRect(Canvas canvas, PreviewHudGeometry.RectF rect, int color,
            float alpha, float stroke, float halo, float scale, boolean skipFill,
            boolean isScroll, boolean dashed, DashPathEffect dash) {
        workRect.set(rect.left, rect.top, rect.right, rect.bottom);
        float radius = dp(Math.max(2f, 6f * scale));
        float w = workRect.width();
        float h = workRect.height();
        if (w <= 1f || h <= 1f) {
            return;
        }
        if (!skipFill) {
            fillPaint.setColor(withAlpha(color, alpha * 0.12f));
            canvas.drawRoundRect(workRect, radius, radius, fillPaint);
        }
        float lineAlpha = skipFill && !dashed ? alpha * 0.65f : alpha;
        if (skipFill) {
            // Large rects (>60%) and scroll containers: thin outline + L-shaped corner brackets, no fill.
            float thin = Math.max(dp(1.0f), stroke * 0.72f);
            float thinHalo = thin + dp(1.2f * scale);
            if (isScroll) {
                drawRoundRectStroke(canvas, workRect, radius, color, lineAlpha * 0.78f,
                        thin, thinHalo, dash);
            }
            float bracket = Math.min(Math.min(w, h) * 0.22f, dp(Math.max(8f, 16f * scale)));
            drawCornerBrackets(canvas, workRect, bracket, color, alpha, stroke, halo);
        } else {
            drawRoundRectStroke(canvas, workRect, radius, color, lineAlpha, stroke, halo,
                    dashed ? dash : null);
        }
    }

    private void drawCornerBrackets(Canvas canvas, RectF rect, float len, int color,
            float alpha, float stroke, float halo) {
        bracketPath.reset();
        // Top-left
        bracketPath.moveTo(rect.left, rect.top + len);
        bracketPath.lineTo(rect.left, rect.top);
        bracketPath.lineTo(rect.left + len, rect.top);
        // Top-right
        bracketPath.moveTo(rect.right - len, rect.top);
        bracketPath.lineTo(rect.right, rect.top);
        bracketPath.lineTo(rect.right, rect.top + len);
        // Bottom-right
        bracketPath.moveTo(rect.right, rect.bottom - len);
        bracketPath.lineTo(rect.right, rect.bottom);
        bracketPath.lineTo(rect.right - len, rect.bottom);
        // Bottom-left
        bracketPath.moveTo(rect.left + len, rect.bottom);
        bracketPath.lineTo(rect.left, rect.bottom);
        bracketPath.lineTo(rect.left, rect.bottom - len);

        haloPaint.setPathEffect(null);
        haloPaint.setStrokeWidth(halo);
        haloPaint.setColor(withAlpha(COLOR_HALO, alpha * 0.85f));
        canvas.drawPath(bracketPath, haloPaint);

        strokePaint.setPathEffect(null);
        strokePaint.setStrokeWidth(stroke);
        strokePaint.setColor(withAlpha(color, alpha));
        canvas.drawPath(bracketPath, strokePaint);
    }

    private void drawTrajectory(Canvas canvas, float fx, float fy, float tx, float ty,
            float progress, boolean isActive, boolean isAim, int color, float alpha,
            float stroke, float halo, float dotR, float scale, DashPathEffect dash) {
        // Base trajectory line.
        float lineAlpha = isActive ? alpha * 0.50f : alpha;
        drawLine(canvas, fx, fy, tx, ty, color, lineAlpha, stroke, halo, dash);

        // Arrowhead at destination.
        float dx = tx - fx;
        float dy = ty - fy;
        float dist = (float) Math.hypot(dx, dy);
        if (dist >= dp(6f * scale)) {
            float ux = dx / dist;
            float uy = dy / dist;
            float headLen = Math.min(dist * 0.45f, dp(Math.max(6f, 11f * scale)));
            float headW = headLen * 0.58f;
            float bx = tx - ux * headLen;
            float by = ty - uy * headLen;
            arrowPath.reset();
            arrowPath.moveTo(bx - uy * headW, by + ux * headW);
            arrowPath.lineTo(tx, ty);
            arrowPath.lineTo(bx + uy * headW, by - ux * headW);

            haloPaint.setPathEffect(null);
            haloPaint.setStrokeWidth(halo);
            haloPaint.setColor(withAlpha(COLOR_HALO, alpha * 0.85f));
            canvas.drawPath(arrowPath, haloPaint);

            strokePaint.setPathEffect(null);
            strokePaint.setStrokeWidth(stroke);
            strokePaint.setColor(withAlpha(color, alpha));
            canvas.drawPath(arrowPath, strokePaint);
        }

        if (isAim) {
            drawDot(canvas, fx, fy, dotR * 0.65f, color, alpha, halo * 0.8f);
            return;
        }

        // Comet trail + moving dot during active stage.
        float cx = fx + dx * progress;
        float cy = fy + dy * progress;
        if (isActive) {
            float tailStart = Math.max(0f, progress - 0.35f);
            float sx = fx + dx * tailStart;
            float sy = fy + dy * tailStart;
            drawLine(canvas, sx, sy, cx, cy, COLOR_ACTION_CORE, alpha,
                    stroke * 1.15f, halo * 1.05f, null);
        }
        drawDot(canvas, fx, fy, dotR * 0.55f, color, alpha * 0.85f, halo * 0.75f);
        drawDot(canvas, cx, cy, dotR, color, alpha, halo);
    }

    private void drawBadge(Canvas canvas, float cx, float cy, int accentColor,
            boolean isCross, float alpha, float scale, int viewW, int viewH) {
        float r = dp(Math.max(7f, 11f * scale));
        float margin = r + dp(2f);
        cx = Math.max(margin, Math.min(viewW - margin, cx));
        cy = Math.max(margin, Math.min(viewH - margin, cy));

        badgePaint.setColor(withAlpha(COLOR_BADGE_BG, alpha));
        canvas.drawCircle(cx, cy, r, badgePaint);

        float ringStroke = dp(PreviewHudGeometry.strokeDp(1.8f, scale));
        strokePaint.setPathEffect(null);
        strokePaint.setStrokeWidth(ringStroke);
        strokePaint.setColor(withAlpha(accentColor, alpha));
        canvas.drawCircle(cx, cy, r, strokePaint);

        float g = r * 0.44f;
        strokePaint.setColor(withAlpha(COLOR_PILL_TEXT, alpha));
        strokePaint.setStrokeWidth(Math.max(dp(1.4f), ringStroke));
        if (isCross) {
            canvas.drawLine(cx - g, cy - g, cx + g, cy + g, strokePaint);
            canvas.drawLine(cx + g, cy - g, cx - g, cy + g, strokePaint);
        } else {
            canvas.drawLine(cx, cy - g * 1.15f, cx, cy + g * 0.30f, strokePaint);
            badgePaint.setColor(withAlpha(COLOR_PILL_TEXT, alpha));
            canvas.drawCircle(cx, cy + g * 0.92f, Math.max(dp(1.1f), ringStroke * 0.62f), badgePaint);
        }
    }

    private void drawKeyPill(Canvas canvas, PreviewHudTracker.TrackedEvent item,
            int viewW, float scale) {
        PreviewHudWireRules.PreviewHudEvent ev = item.event;
        String label = ev.key;
        if (label == null || label.isEmpty()) {
            return;
        }
        float alpha = item.effectiveAlpha;
        if (alpha <= 0.005f) {
            return;
        }

        boolean isFailed = PreviewHudWireRules.STAGE_FAILED.equals(ev.stage);
        boolean isAlert = PreviewHudWireRules.STAGE_UNCERTAIN.equals(ev.stage)
                || PreviewHudWireRules.STAGE_PARTIAL.equals(ev.stage);
        int accent = isFailed ? COLOR_FAILED : (isAlert ? COLOR_ALERT : COLOR_ACTION);
        int border = (isFailed || isAlert) ? accent : COLOR_PILL_BORDER;

        float margin = dp(6f);
        float maxWidth = PreviewHudGeometry.keyPillMaxWidth(viewW, margin);
        if (maxWidth <= dp(20f)) {
            return;
        }
        float padH = dp(Math.max(6f, 10f * scale));
        float padV = dp(Math.max(3f, 5f * scale));
        float dotR = dp(Math.max(2.2f, 3.2f * scale));
        float dotGap = dp(Math.max(4f, 6f * scale));
        float chromeWidth = padH * 2f + dotR * 2f + dotGap;
        float maxTextW = Math.max(dp(8f), maxWidth - chromeWidth);

        float maxSp = Math.max(9.5f, 12f * (0.75f + 0.25f * scale));
        float minSp = 8.5f;
        float chosenSp = maxSp;
        keyTextPaint.setTextSize(sp(chosenSp));
        float textW = keyTextPaint.measureText(label);
        while (textW > maxTextW && chosenSp > minSp) {
            chosenSp = Math.max(minSp, chosenSp - 0.5f);
            keyTextPaint.setTextSize(sp(chosenSp));
            textW = keyTextPaint.measureText(label);
        }
        String displayLabel = label;
        if (textW > maxTextW) {
            displayLabel = TextUtils.ellipsize(label, keyTextPaint, maxTextW,
                    TextUtils.TruncateAt.END).toString();
            textW = keyTextPaint.measureText(displayLabel);
        }

        Paint.FontMetrics fm = keyTextPaint.getFontMetrics();
        float textH = fm.descent - fm.ascent;
        float pillW = Math.min(maxWidth, chromeWidth + textW);
        float pillH = textH + padV * 2f;
        float left = (viewW - pillW) * 0.5f;
        float top = dp(6f);
        float radius = pillH * 0.5f;

        pillRect.set(left, top, left + pillW, top + pillH);
        fillPaint.setColor(withAlpha(COLOR_PILL_BG, alpha));
        canvas.drawRoundRect(pillRect, radius, radius, fillPaint);

        strokePaint.setPathEffect(null);
        strokePaint.setStrokeWidth(dp(Math.max(1.0f, 1.2f * scale)));
        strokePaint.setColor(withAlpha(border, alpha));
        canvas.drawRoundRect(pillRect, radius, radius, strokePaint);

        float cy = pillRect.centerY();
        float dotX = pillRect.left + padH + dotR;
        badgePaint.setColor(withAlpha(accent, alpha));
        canvas.drawCircle(dotX, cy, dotR, badgePaint);

        float textX = dotX + dotR + dotGap;
        float baseline = cy - (fm.ascent + fm.descent) * 0.5f;
        keyTextPaint.setColor(withAlpha(COLOR_PILL_TEXT, alpha));
        canvas.drawText(displayLabel, textX, baseline, keyTextPaint);
    }

    private void drawRoundRectStroke(Canvas canvas, RectF rect, float radius, int color,
            float alpha, float stroke, float halo, DashPathEffect dash) {
        haloPaint.setPathEffect(dash);
        haloPaint.setStrokeWidth(halo);
        haloPaint.setColor(withAlpha(COLOR_HALO, alpha * 0.85f));
        canvas.drawRoundRect(rect, radius, radius, haloPaint);

        strokePaint.setPathEffect(dash);
        strokePaint.setStrokeWidth(stroke);
        strokePaint.setColor(withAlpha(color, alpha));
        canvas.drawRoundRect(rect, radius, radius, strokePaint);
    }

    private void drawRipple(Canvas canvas, float cx, float cy, float radius, int color,
            float alpha, float stroke, float halo) {
        haloPaint.setPathEffect(null);
        haloPaint.setStrokeWidth(halo);
        haloPaint.setColor(withAlpha(COLOR_HALO, alpha * 0.75f));
        canvas.drawCircle(cx, cy, radius, haloPaint);

        strokePaint.setPathEffect(null);
        strokePaint.setStrokeWidth(stroke);
        strokePaint.setColor(withAlpha(color, alpha));
        canvas.drawCircle(cx, cy, radius, strokePaint);
    }

    private void drawArc(Canvas canvas, RectF oval, float startAngle, float sweepAngle,
            int color, float alpha, float stroke, float halo, DashPathEffect dash) {
        haloPaint.setPathEffect(dash);
        haloPaint.setStrokeWidth(halo);
        haloPaint.setColor(withAlpha(COLOR_HALO, alpha * 0.82f));
        canvas.drawArc(oval, startAngle, sweepAngle, false, haloPaint);

        strokePaint.setPathEffect(dash);
        strokePaint.setStrokeWidth(stroke);
        strokePaint.setColor(withAlpha(color, alpha));
        canvas.drawArc(oval, startAngle, sweepAngle, false, strokePaint);
    }

    private void drawDot(Canvas canvas, float cx, float cy, float radius, int color,
            float alpha, float halo) {
        badgePaint.setColor(withAlpha(COLOR_HALO, alpha * 0.85f));
        canvas.drawCircle(cx, cy, radius + Math.max(dp(1.2f), (halo - radius) * 0.35f), badgePaint);

        badgePaint.setColor(withAlpha(color, alpha));
        canvas.drawCircle(cx, cy, radius, badgePaint);

        badgePaint.setColor(withAlpha(COLOR_ACTION_CORE, alpha * 0.90f));
        canvas.drawCircle(cx, cy, radius * 0.42f, badgePaint);
    }

    private void drawCrosshair(Canvas canvas, float cx, float cy, float arm, int color,
            float alpha, float stroke, float halo) {
        drawLine(canvas, cx - arm, cy, cx + arm, cy, color, alpha, stroke, halo, null);
        drawLine(canvas, cx, cy - arm, cx, cy + arm, color, alpha, stroke, halo, null);
        drawDot(canvas, cx, cy, Math.max(dp(2.0f), stroke * 0.85f), color, alpha, halo * 0.8f);
    }

    private void drawLine(Canvas canvas, float x1, float y1, float x2, float y2,
            int color, float alpha, float stroke, float halo, DashPathEffect dash) {
        haloPaint.setPathEffect(dash);
        haloPaint.setStrokeWidth(halo);
        haloPaint.setColor(withAlpha(COLOR_HALO, alpha * 0.85f));
        canvas.drawLine(x1, y1, x2, y2, haloPaint);

        strokePaint.setPathEffect(dash);
        strokePaint.setStrokeWidth(stroke);
        strokePaint.setColor(withAlpha(color, alpha));
        canvas.drawLine(x1, y1, x2, y2, strokePaint);
    }

    private PreviewHudGeometry.PointF mappedPoint(PreviewHudWireRules.PreviewHudEvent ev,
            int viewW, int viewH) {
        if (ev.point != null) {
            return PreviewHudGeometry.mapPoint(sink, ev.rotation, ev.screenWidth,
                    ev.screenHeight, ev.point, viewW, viewH);
        }
        if (ev.targetRect != null) {
            PreviewHudGeometry.RectF rect = PreviewHudGeometry.mapRect(sink, ev.rotation,
                    ev.screenWidth, ev.screenHeight, ev.targetRect, viewW, viewH);
            return new PreviewHudGeometry.PointF((rect.left + rect.right) * 0.5f,
                    (rect.top + rect.bottom) * 0.5f);
        }
        return null;
    }

    private float[] badgeAnchor(PreviewHudWireRules.PreviewHudEvent ev,
            PreviewHudGeometry.RectF mappedRect, int viewW, int viewH) {
        if (ev.point != null) {
            PreviewHudGeometry.PointF p = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                    ev.screenWidth, ev.screenHeight, ev.point, viewW, viewH);
            return new float[]{p.x, p.y};
        }
        if (ev.to != null) {
            PreviewHudGeometry.PointF p = PreviewHudGeometry.mapPoint(sink, ev.rotation,
                    ev.screenWidth, ev.screenHeight, ev.to, viewW, viewH);
            return new float[]{p.x, p.y};
        }
        if (mappedRect != null) {
            return new float[]{(mappedRect.left + mappedRect.right) * 0.5f,
                    (mappedRect.top + mappedRect.bottom) * 0.5f};
        }
        return null;
    }

    private DashPathEffect getDashEffect(float scale) {
        ensureDashEffects(scale);
        return cachedDash;
    }

    private DashPathEffect getScrollDashEffect(float scale) {
        ensureDashEffects(scale);
        return cachedScrollDash;
    }

    private void ensureDashEffects(float scale) {
        if (cachedDash != null && cachedScrollDash != null
                && cachedDashScale == scale && cachedDashDensity == density) {
            return;
        }
        cachedDashScale = scale;
        cachedDashDensity = density;
        cachedDash = new DashPathEffect(
                new float[]{dp(Math.max(4f, 7f * scale)), dp(Math.max(3f, 5f * scale))}, 0f);
        cachedScrollDash = new DashPathEffect(
                new float[]{dp(Math.max(3f, 6f * scale)), dp(Math.max(3f, 5f * scale))}, 0f);
    }

    private static int colorForStage(String stage) {
        if (PreviewHudWireRules.STAGE_FAILED.equals(stage)) {
            return COLOR_FAILED;
        }
        if (PreviewHudWireRules.STAGE_UNCERTAIN.equals(stage)
                || PreviewHudWireRules.STAGE_PARTIAL.equals(stage)) {
            return COLOR_ALERT;
        }
        if (PreviewHudWireRules.STAGE_AIM.equals(stage)) {
            return COLOR_AIM;
        }
        return COLOR_ACTION;
    }

    private static int withAlpha(int color, float factor) {
        int baseA = (color >>> 24) & 0xFF;
        int scaled = Math.max(0, Math.min(255, Math.round(baseA * clamp01(factor))));
        return (scaled << 24) | (color & 0x00FFFFFF);
    }

    private static float clamp01(float value) {
        return Math.max(0f, Math.min(1f, value));
    }

    private float dp(float value) {
        return value * density;
    }

    private float sp(float value) {
        return TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_SP, value,
                getResources().getDisplayMetrics());
    }
}
