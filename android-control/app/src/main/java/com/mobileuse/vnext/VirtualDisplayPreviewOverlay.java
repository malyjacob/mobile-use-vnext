package com.mobileuse.vnext;

import android.content.Context;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.PixelFormat;
import android.graphics.Rect;
import android.graphics.SurfaceTexture;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.hardware.display.DisplayManager;
import android.text.TextUtils;
import android.view.Display;
import android.view.Gravity;
import android.view.LayoutInflater;
import android.view.MotionEvent;
import android.view.TextureView;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.view.WindowMetrics;
import android.widget.Button;
import android.widget.ImageView;
import android.widget.TextView;

import java.util.Collections;

/** 主屏悬浮预览只消费渲染输出，手势只改变窗口几何。 */
final class VirtualDisplayPreviewOverlay implements AutoCloseable {
    interface Listener {
        void onStop();
        void onDismiss(String generation);
    }

    private static final int FIT_INSETS = WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout();
    private static final int SINK = VirtualDisplayRenderer.SINK_PIP;
    private static final int GRIP_DP = 22;
    private static final long SIZE_HINT_MS = 1000;

    private final Context context;
    private final WindowManager windows;
    private final VirtualDisplayRenderer renderer;
    private final PreviewHudTracker hudTracker;
    private final Listener listener;
    private final WindowManager.LayoutParams placement = new WindowManager.LayoutParams(0, 0,
            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
            WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE | WindowManager.LayoutParams.FLAG_HARDWARE_ACCELERATED,
            PixelFormat.TRANSLUCENT);
    private final Rect bounds = new Rect();
    private View root;
    private PreviewHudView hudView;
    private Runnable onPositionChanged = () -> {};

    void onPositionChanged(Runnable listener) {
        onPositionChanged = listener;
    }

    int avoidControls(int y, int height, int gap) {
        if (root == null || root.getVisibility() != View.VISIBLE) return y;
        return MessageBannerLogic.avoid(y, height, placement.y,
                placement.y + dp(PreviewLogic.TOP_BAR_DP), gap);
    }
    private VirtualDisplayHost.Descriptor display;
    private Configuration configuration;
    private PreviewLogic.WindowSize size;
    private float density;
    private int requestedWidthDp;
    private float positionX, positionY;
    private String failure;
    private String chromeTone;
    private boolean chromeDark, chromeStopEnabled;

    private View gestureTarget;
    private float downX, downY;
    private int initialX, initialY, initialWidthDp;
    private boolean moved, multiTouch;
    private long lastTapTime = -1;
    private float lastTapX, lastTapY;
    private final Runnable hideSizeHint = () -> {
        if (root != null) root.findViewById(R.id.preview_size_hint).setVisibility(View.GONE);
    };

    VirtualDisplayPreviewOverlay(Context service, VirtualDisplayRenderer renderer,
            PreviewHudTracker hudTracker, Listener listener) {
        Display primary = service.getSystemService(DisplayManager.class).getDisplay(Display.DEFAULT_DISPLAY);
        context = service.createDisplayContext(primary)
                .createWindowContext(WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, null);
        windows = context.getSystemService(WindowManager.class);
        this.renderer = renderer;
        this.hudTracker = hudTracker;
        this.listener = listener;
        placement.gravity = Gravity.TOP | Gravity.LEFT;
        placement.setFitInsetsTypes(FIT_INSETS);
        placement.setTitle("MobileUseVirtualDisplayPreview");
    }

    boolean isShowing() {
        return root != null && root.isAttachedToWindow();
    }

    /**
     * 三态面板展开时把预览窗设为仅显示、不接收触摸：两个悬浮窗在同一区域重叠时，
     * 面板的按钮不能被预览窗截走；面板收起后恢复拖动/双击/缩放。
     */
    void setTouchable(boolean touchable) {
        boolean currentlyNotTouchable =
                (placement.flags & WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE) != 0;
        if (currentlyNotTouchable == !touchable) return;
        if (touchable) {
            placement.flags &= ~WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE;
        } else {
            placement.flags |= WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE;
        }
        if (root == null) return;
        try {
            windows.updateViewLayout(root, placement);
            onPositionChanged.run();
        } catch (SecurityException | WindowManager.BadTokenException unavailable) {
            recordFailure("overlay_update_failed");
        }
    }

    void render(ControlState state, VirtualDisplayHost.Descriptor display, boolean shouldShow,
            Configuration configuration) {
        if (configuration != null) this.configuration = new Configuration(configuration);
        if (!shouldShow || display == null) {
            close();
            failure = null;
            return;
        }
        Rect nextBounds = availableBounds();
        float nextDensity = context.getResources().getDisplayMetrics().density;
        boolean geometryChanged = root == null || configuration != null || nextDensity != density
                || !bounds.equals(nextBounds) || this.display.width != display.width
                || this.display.height != display.height
                || this.display.rotation != display.rotation;
        if (this.display != null && !TextUtils.equals(this.display.generation, display.generation)) {
            lastTapTime = -1;
        }
        this.display = display;
        if (root == null) {
            density = nextDensity;
            bounds.set(nextBounds);
            attach(state);
        } else {
            boolean densityChanged = nextDensity != density;
            density = nextDensity;
            bounds.set(nextBounds);
            renderContents(root, state, densityChanged);
            if (hudView != null) {
                hudView.setDisplay(display);
            }
            if (geometryChanged) {
                // 主屏或画面几何已变，旧手势的起点不能继续用于新坐标。
                gestureTarget = null;
                lastTapTime = -1;
                if (densityChanged) applyControlSizes(root);
                // 被动旋转只按已保存的 requestedWidthDp 重算临时尺寸，不写 PreviewPreference；
                // 只有用户拖动缩放柄或双击换档（saveWidth）才持久化宽度偏好。
                calculateSize(requestedWidthDp);
                restorePosition();
                updateLayout();
            }
        }
    }

    private void attach(ControlState state) {
        requestedWidthDp = PreviewPreference.widthDp(context);
        positionX = PreviewPreference.positionX(context);
        positionY = PreviewPreference.positionY(context);
        calculateSize(requestedWidthDp);
        restorePosition();

        View view = LayoutInflater.from(context).inflate(R.layout.overlay_preview, null);
        view.setClipToOutline(true);
        View topbar = view.findViewById(R.id.preview_topbar);
        View frame = view.findViewById(R.id.preview_canvas_frame);
        frame.setClipToOutline(true);
        View grip = view.findViewById(R.id.preview_resize_handle);
        grip.addOnLayoutChangeListener((handle, left, top, right, bottom, oldLeft, oldTop, oldRight, oldBottom) ->
                handle.setSystemGestureExclusionRects(Collections.singletonList(
                        new Rect(0, 0, right - left, bottom - top))));
        topbar.setOnTouchListener(this::onTouch);
        frame.setOnTouchListener(this::onTouch);
        grip.setOnTouchListener(this::onTouch);
        view.findViewById(R.id.preview_stop).setOnClickListener(button -> {
            if (root == view && button.isEnabled()) listener.onStop();
        });
        view.findViewById(R.id.preview_close).setOnClickListener(button -> {
            if (root == view && display != null) listener.onDismiss(display.generation);
        });
        TextureView canvas = view.findViewById(R.id.preview_canvas);
        PreviewHudView hud = view.findViewById(R.id.preview_hud_view);
        if (hud != null) {
            hud.bind(hudTracker, SINK);
            hud.setDisplay(display);
        }
        // 预览必须是不透明层：否则 EGL 缓冲的 alpha 会让主屏桌面从画面里透出来。
        canvas.setOpaque(true);
        canvas.setSurfaceTextureListener(new TextureView.SurfaceTextureListener() {
            @Override public void onSurfaceTextureAvailable(SurfaceTexture texture, int width, int height) {
                if (root == view) renderer.setSink(SINK, texture, width, height);
            }

            @Override public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int width, int height) {
                if (root == view) renderer.resizeSink(SINK, width, height);
            }

            @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
                return renderer.clearSinkAndRelease(SINK, texture);
            }

            @Override public void onSurfaceTextureUpdated(SurfaceTexture texture) {}
        });
        applyControlSizes(view);
        renderContents(view, state, true);
        try {
            windows.addView(view, placement);
            root = view;
            hudView = hud;
            onPositionChanged.run();
            if (canvas.isAvailable()) renderer.setSink(SINK, canvas.getSurfaceTexture(), canvas.getWidth(), canvas.getHeight());
            failure = null;
        } catch (SecurityException | WindowManager.BadTokenException unavailable) {
            if (hud != null) hud.unbind();
            recordFailure("overlay_add_failed");
        } catch (RuntimeException unavailable) {
            if (hud != null) hud.unbind();
            if (!isInputChannelInitializationFailure(unavailable)) throw unavailable;
            recordFailure("input_channel_unavailable");
        }
    }

    private void renderContents(View view, ControlState state, boolean forceChrome) {
        TextView status = view.findViewById(R.id.preview_status);
        String label = state.compactStatus();
        if (!TextUtils.equals(status.getText(), label)) status.setText(label);
        Button stop = view.findViewById(R.id.preview_stop);
        boolean stopEnabled = state.backgroundRunning && !state.stopPending;
        stop.setEnabled(stopEnabled);
        boolean dark = ThemePreference.isDark(context, configuration);
        String tone = ControlTone.tone(state);
        if (!forceChrome && dark == chromeDark && tone.equals(chromeTone) && stopEnabled == chromeStopEnabled) return;
        OverlayPalette.Colors colors = OverlayPalette.of(dark, tone, state.stopPending);
        OverlayPalette.Colors stopColors = stopEnabled ? colors : OverlayPalette.of(dark, tone, true);
        view.setBackground(rounded(colors.surface, 10));
        GradientDrawable border = rounded(Color.TRANSPARENT, 10);
        border.setStroke(dp(1), colors.borderStrong);
        view.setForeground(border);
        view.findViewById(R.id.preview_tone_dot).setBackground(rounded(colors.accent, 8));
        status.setTextColor(colors.primaryText);
        stop.setBackground(buttonBackground(stopColors.stopSurface, stopColors.stopText, 5,
                stopColors.stopBorder));
        stop.setTextColor(stopColors.stopText);
        ImageView close = view.findViewById(R.id.preview_close);
        close.setBackground(buttonBackground(colors.surface, colors.secondaryText, 7,
                colors.borderStrong));
        close.setImageTintList(ColorStateList.valueOf(colors.secondaryText));
        ImageView grip = view.findViewById(R.id.preview_resize_handle);
        // 不铺任何底色/渐变：只留细 L 抓手，避免在画面上形成可见阴影框。
        grip.setBackground(null);
        grip.setImageTintList(ColorStateList.valueOf(0xF2FFFFFF));
        TextView hint = view.findViewById(R.id.preview_size_hint);
        hint.setBackground(rounded(colors.surface, 7));
        hint.setTextColor(colors.primaryText);
        chromeTone = tone;
        chromeDark = dark;
        chromeStopEnabled = stopEnabled;
    }

    private GradientDrawable rounded(int color, int radiusDp) {
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(color);
        shape.setCornerRadius(dp(radiusDp));
        return shape;
    }

    private RippleDrawable buttonBackground(int surface, int text, int radiusDp, int stroke) {
        ColorStateList ripple = ColorStateList.valueOf(0x1F000000 | (text & 0xFFFFFF));
        GradientDrawable shape = rounded(surface, radiusDp);
        shape.setStroke(dp(1), stroke);
        return new RippleDrawable(ripple, shape, null);
    }

    private void applyControlSizes(View view) {
        View topbar = view.findViewById(R.id.preview_topbar);
        topbar.getLayoutParams().height = dp(PreviewLogic.TOP_BAR_DP);
        View grip = view.findViewById(R.id.preview_resize_handle);
        grip.getLayoutParams().width = dp(GRIP_DP);
        grip.getLayoutParams().height = dp(GRIP_DP);
        view.findViewById(R.id.preview_canvas_frame).setBackground(rounded(Color.BLACK, 10));
        view.requestLayout();
    }

    private boolean onTouch(View target, MotionEvent event) {
        if (root == null) return false;
        int action = event.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN) {
            gestureTarget = target;
            moved = false;
            multiTouch = false;
            downX = event.getRawX();
            downY = event.getRawY();
            initialX = placement.x;
            initialY = placement.y;
            initialWidthDp = size.widthDp;
            if (target.getId() != R.id.preview_canvas_frame) lastTapTime = -1;
            return true;
        }
        if (target != gestureTarget) return false;
        boolean resize = target.getId() == R.id.preview_resize_handle;
        switch (action) {
            case MotionEvent.ACTION_POINTER_DOWN:
                multiTouch = true;
                lastTapTime = -1;
                break;
            case MotionEvent.ACTION_MOVE:
                if (!multiTouch) moveGesture(event, resize);
                break;
            case MotionEvent.ACTION_UP:
                if (!multiTouch) moveGesture(event, resize);
                if (root != null && !moved && !multiTouch && target.getId() == R.id.preview_canvas_frame) {
                    tapCanvas(event);
                }
                finishGesture(resize);
                break;
            case MotionEvent.ACTION_CANCEL:
                lastTapTime = -1;
                finishGesture(resize);
                break;
            default:
                break;
        }
        return true;
    }

    private void moveGesture(MotionEvent event, boolean resize) {
        float dx = event.getRawX() - downX;
        float dy = event.getRawY() - downY;
        int slop = ViewConfiguration.get(context).getScaledTouchSlop();
        if (!moved && Math.hypot(dx, dy) <= slop) return;
        moved = true;
        lastTapTime = -1;
        if (resize) {
            // 把拖动量投影到等比画布的对角线，横向或纵向拉动都能调整大小。
            double slope = size.canvasHeightDp / (double) size.widthDp;
            double widthDelta = (dx + dy * slope) / (1 + slope * slope);
            int widthDp = initialWidthDp + (int) Math.round(widthDelta / density);
            int previousWidth = size.widthDp;
            calculateSize(widthDp);
            boolean positionChanged = setPosition(initialX, initialY);
            boolean widthChanged = size.widthDp != previousWidth;
            if ((widthChanged || positionChanged) && updateLayout() && widthChanged) showSizeHint();
        } else if (setPosition(initialX + Math.round(dx), initialY + Math.round(dy))) {
            updateLayout();
        }
    }

    private void finishGesture(boolean resize) {
        gestureTarget = null;
        if (!moved || root == null) return;
        if (resize) {
            saveWidth();
            showSizeHint();
        }
        if (roomX() > 0) positionX = PreviewLogic.clampNormalized(placement.x / (float) roomX());
        if (roomY() > 0) positionY = PreviewLogic.clampNormalized(placement.y / (float) roomY());
        PreviewPreference.setPosition(context, positionX, positionY);
    }

    private void tapCanvas(MotionEvent event) {
        long now = event.getEventTime();
        int slop = ViewConfiguration.get(context).getScaledDoubleTapSlop();
        boolean doubleTap = lastTapTime >= 0 && now - lastTapTime <= ViewConfiguration.getDoubleTapTimeout()
                && Math.hypot(event.getRawX() - lastTapX, event.getRawY() - lastTapY) <= slop;
        if (!doubleTap) {
            lastTapTime = now;
            lastTapX = event.getRawX();
            lastTapY = event.getRawY();
            return;
        }
        lastTapTime = -1;
        calculateSize(PreviewLogic.nextPresetWidth(size.widthDp, size.maxWidthDp));
        restorePosition();
        if (updateLayout()) {
            saveWidth();
            showSizeHint();
        }
    }

    private void saveWidth() {
        requestedWidthDp = size.widthDp;
        PreviewPreference.setWidthDp(context, requestedWidthDp);
    }

    private void showSizeHint() {
        TextView hint = root.findViewById(R.id.preview_size_hint);
        hint.setText(context.getString(R.string.preview_size_hint, size.widthDp, size.canvasHeightDp));
        hint.setVisibility(View.VISIBLE);
        root.removeCallbacks(hideSizeHint);
        root.postDelayed(hideSizeHint, SIZE_HINT_MS);
    }

    private Rect availableBounds() {
        WindowMetrics metrics = windows.getCurrentWindowMetrics();
        Insets insets = metrics.getWindowInsets().getInsetsIgnoringVisibility(FIT_INSETS);
        Rect available = new Rect(metrics.getBounds());
        available.inset(insets.left, insets.top, insets.right, insets.bottom);
        return available;
    }

    private void calculateSize(int widthDp) {
        size = PreviewLogic.computeWindowSize(widthDp, display.width, display.height,
                (int) (bounds.width() / density), (int) (bounds.height() / density), PreviewLogic.TOP_BAR_DP);
        placement.width = dp(size.widthDp);
        placement.height = dp(size.canvasHeightDp) + dp(PreviewLogic.TOP_BAR_DP);
    }

    private void restorePosition() {
        setPosition(Math.round(positionX * roomX()), Math.round(positionY * roomY()));
    }

    private boolean setPosition(int x, int y) {
        x = Math.max(0, Math.min(roomX(), x));
        y = Math.max(0, Math.min(roomY(), y));
        if (x == placement.x && y == placement.y) return false;
        placement.x = x;
        placement.y = y;
        return true;
    }

    private int roomX() { return Math.max(0, bounds.width() - placement.width); }
    private int roomY() { return Math.max(0, bounds.height() - placement.height); }
    private int dp(int value) { return Math.round(value * density); }

    private boolean updateLayout() {
        try {
            windows.updateViewLayout(root, placement);
            onPositionChanged.run();
            return true;
        } catch (SecurityException | WindowManager.BadTokenException unavailable) {
            recordFailure("overlay_update_failed");
        } catch (RuntimeException unavailable) {
            if (!isInputChannelInitializationFailure(unavailable)) throw unavailable;
            recordFailure("input_channel_unavailable");
        }
        close();
        return false;
    }

    private static boolean isInputChannelInitializationFailure(RuntimeException error) {
        for (Throwable cause = error; cause != null; cause = cause.getCause()) {
            if ("InputChannel is not initialized.".equals(cause.getMessage())) return true;
        }
        return false;
    }

    private void recordFailure(String code) {
        if (!code.equals(failure)) DiagnosticLog.event(DiagnosticLog.Event.PREVIEW_OVERLAY_FAILED, null, code);
        failure = code;
    }

    @Override public void close() {
        View view = root;
        PreviewHudView hud = hudView;
        root = null;
        hudView = null;
        if (hud != null) {
            hud.unbind();
        }
        onPositionChanged.run();
        display = null;
        gestureTarget = null;
        lastTapTime = -1;
        if (view != null) {
            view.removeCallbacks(hideSizeHint);
            renderer.clearSink(SINK);
            try {
                windows.removeView(view);
            } catch (SecurityException | WindowManager.BadTokenException | IllegalArgumentException unavailable) {
                recordFailure("overlay_remove_failed");
            } catch (RuntimeException unavailable) {
                if (!isInputChannelInitializationFailure(unavailable)) throw unavailable;
                recordFailure("input_channel_unavailable");
            }
        }
    }
}
