package com.mobileuse.vnext;

import android.animation.ValueAnimator;
import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RadialGradient;
import android.graphics.Shader;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.SystemClock;
import android.util.AttributeSet;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

/** Opaque local cover. The virtual display, screen capture and input paths never see this view. */
public final class PreviewStandbyView extends FrameLayout {
    private final boolean compact;
    private final Paint dots = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint glow = new Paint();
    private final LinearLayout group;
    private final Phone phone;
    private final TextView brand, title, caption;
    private final Runnable cursorStep = this::stepCursor;
    private final ValueAnimator.DurationScaleChangeListener scaleListener =
            scale -> updateBreathing();
    private long pulseStart = -1;
    private PreviewContentTracker.Stage stage;
    private float[] grid;
    private boolean dark;
    private boolean animations;
    private boolean interactive;
    private int layoutWidth, layoutHeight;
    private int gripColor;

    public PreviewStandbyView(Context context, AttributeSet attrs) {
        super(context, attrs);
        compact = getId() == R.id.preview_standby;
        setWillNotDraw(false);
        group = new LinearLayout(context);
        group.setGravity(Gravity.CENTER);
        group.setOrientation(LinearLayout.VERTICAL);
        addView(group, new LayoutParams(LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT, Gravity.CENTER));
        phone = new Phone(context);
        group.addView(phone);
        brand = label(13);
        brand.setText(R.string.preview_brand);
        brand.setTypeface(Typeface.MONOSPACE);
        brand.setLetterSpacing(.07f);
        title = label(compact ? 14 : 20);
        title.setTypeface(Typeface.create(Typeface.DEFAULT, 600, false));
        caption = label(13);
        dots.setStrokeCap(Paint.Cap.ROUND);
        show(PreviewContentTracker.Stage.PREPARING, ThemePreference.isDark(context), false);
    }

    private TextView label(int sp) {
        TextView text = new TextView(getContext());
        text.setTextSize(sp);
        text.setGravity(Gravity.CENTER);
        text.setIncludeFontPadding(false);
        group.addView(text, new LinearLayout.LayoutParams(LayoutParams.WRAP_CONTENT,
                LayoutParams.WRAP_CONTENT));
        return text;
    }

    private int dp(float value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    void show(PreviewContentTracker.Stage next, boolean dark, boolean interactive) {
        boolean motion = interactive && ValueAnimator.areAnimatorsEnabled();
        if (stage == next && this.dark == dark && animations == motion && this.interactive == interactive
                && (!compact || gripColor != 0)) return;
        boolean updatePalette = stage == null || dark != this.dark;
        boolean enterEmpty = next == PreviewContentTracker.Stage.EMPTY && stage != next;
        this.dark = dark;
        this.interactive = interactive;
        stage = next;
        animations = motion;
        animate().cancel();
        group.animate().cancel();
        group.setAlpha(1);
        if (updatePalette) {
            OverlayPalette.Colors colors = OverlayPalette.of(dark, OverlayPalette.TONE_BLUE, false);
            phone.color(dark ? 0xFF478FFF : colors.accent);
            title.setTextColor(colors.primaryText);
            brand.setTextColor(dark ? 0xFFD4DEEE : 0xFF37455D);
            caption.setTextColor(dark ? 0xFFBECADC : 0xFF53617B);
            setBackgroundColor(dark ? 0xFF1C2433 : 0xFFF5F9FF);
            backgroundPattern();
        }
        if (next == PreviewContentTracker.Stage.LIVE) {
            if (motion && getVisibility() == VISIBLE) {
                animate().alpha(0).setDuration(180).withEndAction(() -> {
                    if (stage == PreviewContentTracker.Stage.LIVE) setVisibility(INVISIBLE);
                }).start();
            } else {
                setVisibility(INVISIBLE);
            }
        } else {
            // Never animate the old pixels away. Cover first, fade in just the new content.
            setAlpha(1);
            setVisibility(VISIBLE);
            labels(next);
            if (enterEmpty && motion && isShown()) {
                group.setAlpha(0);
                group.animate().alpha(1).setDuration(180).start();
            }
        }
        updateBreathing();
        if (compact && getParent() != null) {
            int tint = next == PreviewContentTracker.Stage.LIVE || dark ? 0xF2FFFFFF : 0xC7536480;
            if (gripColor != tint) {
                ImageView grip = ((View) getParent()).findViewById(R.id.preview_resize_handle);
                grip.setImageTintList(ColorStateList.valueOf(tint));
                gripColor = tint;
            }
        }
    }

    private void labels(PreviewContentTracker.Stage next) {
        boolean empty = next == PreviewContentTracker.Stage.EMPTY;
        boolean error = next == PreviewContentTracker.Stage.ERROR;
        if (compact) {
            title.setText(empty ? R.string.preview_compact_standby
                    : error ? R.string.preview_compact_unavailable : R.string.preview_compact_preparing);
        } else {
            title.setText(empty ? R.string.preview_standby_title
                    : error ? R.string.preview_unavailable : R.string.preview_preparing);
            if (empty || error) caption.setText(empty
                    ? R.string.preview_standby_caption : R.string.preview_unavailable_caption);
        }
        layoutWidth = 0;
        requestLayout();
    }

    private boolean canPulse() {
        return PreviewLogic.pulseCursor(stage == PreviewContentTracker.Stage.EMPTY,
                isAttachedToWindow() && isShown() && phone.getVisibility() == VISIBLE
                        && getWindowVisibility() == VISIBLE,
                interactive, ValueAnimator.areAnimatorsEnabled());
    }

    private void updateBreathing() {
        if (!canPulse()) {
            stopBreathing();
        } else if (pulseStart < 0) {
            pulseStart = SystemClock.elapsedRealtime();
            postDelayed(cursorStep, PreviewLogic.CURSOR_STEP_MS);
        }
    }

    private void stepCursor() {
        if (pulseStart < 0 || !canPulse()) {
            stopBreathing();
            return;
        }
        phone.cursor.setAlpha(PreviewLogic.cursorAlpha(SystemClock.elapsedRealtime() - pulseStart));
        postDelayed(cursorStep, PreviewLogic.CURSOR_STEP_MS);
    }

    private void stopBreathing() {
        if (pulseStart < 0) return;
        removeCallbacks(cursorStep);
        pulseStart = -1;
        phone.cursor.setAlpha(1);
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        ValueAnimator.registerDurationScaleChangeListener(scaleListener);
        updateBreathing();
    }

    @Override public void onVisibilityAggregated(boolean visible) {
        super.onVisibilityAggregated(visible);
        if (visible) updateBreathing();
        else stopBreathing();
    }

    @Override protected void onDetachedFromWindow() {
        ValueAnimator.unregisterDurationScaleChangeListener(scaleListener);
        animate().cancel();
        group.animate().cancel();
        stopBreathing();
        super.onDetachedFromWindow();
    }

    @Override protected void onMeasure(int widthSpec, int heightSpec) {
        int w = MeasureSpec.getSize(widthSpec), h = MeasureSpec.getSize(heightSpec);
        if (w != layoutWidth || h != layoutHeight) {
            layoutWidth = w;
            layoutHeight = h;
            if (compact) title.setTextSize(Math.min(w, h) < dp(116) ? 12 : 14);
            float density = getResources().getDisplayMetrics().density;
            PreviewLogic.StandbyLayout layout = PreviewLogic.standbyLayout(compact, w / density,
                    h / density, title.getPaint().measureText(title.getText().toString()) / density,
                    title.getLineHeight() / density);
            boolean row = layout == PreviewLogic.StandbyLayout.ROW;
            boolean detailed = layout == PreviewLogic.StandbyLayout.DETAILED;
            boolean icon = layout != PreviewLogic.StandbyLayout.TITLE;
            int height = detailed ? 60 : row ? 32 : Math.min(w, h) < dp(140) ? 32 : 42;
            int width = Math.round(height * .62f);
            group.setOrientation(row ? LinearLayout.HORIZONTAL : LinearLayout.VERTICAL);
            group.setPadding(dp(5), 0, dp(compact && (row || !icon) ? 20 : 5), 0);
            phone.setVisibility(icon ? VISIBLE : GONE);
            phone.setLayoutParams(new LinearLayout.LayoutParams(dp(width), dp(height)));
            brand.setVisibility(detailed ? VISIBLE : GONE);
            brand.setPadding(0, dp(9), 0, 0);
            title.setPadding(dp(row && icon ? 8 : 0), dp(row || !icon ? 0 : detailed ? 18 : 9), 0, 0);
            caption.setVisibility(detailed && stage != PreviewContentTracker.Stage.PREPARING
                    ? VISIBLE : GONE);
            caption.setPadding(0, dp(8), 0, 0);
            updateBreathing();
        }
        super.onMeasure(widthSpec, heightSpec);
    }

    @Override protected void onSizeChanged(int w, int h, int oldW, int oldH) {
        backgroundPattern();
    }

    private void backgroundPattern() {
        int w = getWidth(), h = getHeight();
        if (w == 0 || h == 0) return;
        int step = dp(compact ? 11 : 14);
        int nx = w / step, ny = h / step;
        grid = new float[nx * ny * 2];
        int i = 0;
        for (int y = 0; y < ny; ++y) {
            for (int x = 0; x < nx; ++x) {
                grid[i++] = (w - (nx - 1) * step) * .5f + x * step;
                grid[i++] = (h - (ny - 1) * step) * .5f + y * step;
            }
        }
        dots.setColor(dark ? 0x558FB8F2 : 0x4B619AFC);
        dots.setStrokeWidth(dp(1.15f));
        float radius = Math.min(dp(compact ? 74 : 122), Math.min(w, h) * .54f);
        glow.setShader(new RadialGradient(w / 2f, h / 2f - Math.min(h * .1f, dp(38)),
                radius, dark ? 0x332173ED : 0x294D9CFF, 0x004D9CFF, Shader.TileMode.CLAMP));
        invalidate();
    }

    @Override protected void onDraw(Canvas canvas) {
        if (grid == null) return;
        canvas.drawPoints(grid, dots);
        canvas.drawPaint(glow);
    }

    /** The underscore is the only view animated while waiting. */
    private static final class Phone extends FrameLayout {
        final View cursor;
        final Paint line = new Paint(Paint.ANTI_ALIAS_FLAG);
        final GradientDrawable bar = new GradientDrawable();

        Phone(Context context) {
            super(context);
            setWillNotDraw(false);
            line.setStyle(Paint.Style.STROKE);
            line.setStrokeCap(Paint.Cap.ROUND);
            cursor = new View(context);
            bar.setCornerRadius(100);
            cursor.setBackground(bar);
            addView(cursor);
        }

        void color(int color) {
            line.setColor(color);
            bar.setColor(color);
            invalidate();
        }

        @Override protected void onLayout(boolean changed, int l, int t, int r, int b) {
            int w = getWidth(), h = getHeight();
            cursor.layout(w / 2, Math.round(h * .47f), Math.round(w * .79f), Math.round(h * .515f));
        }

        @Override protected void onDraw(Canvas canvas) {
            canvas.save();
            canvas.scale(getWidth() / 38f, getHeight() / 62f);
            line.setStrokeWidth(2.7f);
            canvas.drawRoundRect(1.5f, 1.5f, 36.5f, 60.5f, 5.5f, 5.5f, line);
            canvas.drawLine(9, 21, 15, 25.5f, line);
            canvas.drawLine(15, 25.5f, 9, 30, line);
            canvas.drawLine(13, 54.5f, 25, 54.5f, line);
            canvas.restore();
        }
    }
}
