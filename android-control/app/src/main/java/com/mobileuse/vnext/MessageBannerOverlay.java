package com.mobileuse.vnext;

import android.app.KeyguardManager;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Insets;
import android.graphics.PixelFormat;
import android.graphics.drawable.GradientDrawable;
import android.hardware.display.DisplayManager;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;
import android.provider.Settings;
import android.view.Display;
import android.view.Gravity;
import android.view.LayoutInflater;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.view.WindowMetrics;
import android.view.animation.LinearInterpolator;
import android.widget.ImageView;
import android.widget.TextView;
import java.util.function.Consumer;

/** 单个不可聚焦的主屏窗口。所有回调在主线程，只持有当前摘要。 */
final class MessageBannerOverlay implements AutoCloseable {
    private static final int TYPE = WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY;
    private static final int INSETS = WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout();
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final MessageBannerLogic queue = new MessageBannerLogic();
    private final Context service;
    private final StatusOverlay status;
    private final VirtualDisplayPreviewOverlay preview;
    private final MessageStore messages;
    private final Consumer<String> open;
    private Context context;
    private WindowManager windows;
    private View root;
    private WindowManager.LayoutParams layout;
    private boolean dark;
    private boolean registered;
    private boolean closed;
    private final BroadcastReceiver screenOff = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) { clear(); }
    };

    MessageBannerOverlay(Context service, StatusOverlay status, VirtualDisplayPreviewOverlay preview,
            MessageStore messages, Consumer<String> open) {
        this.service = service;
        this.status = status;
        this.preview = preview;
        this.messages = messages;
        this.open = open;
        status.onPositionChanged(this::reposition);
        preview.onPositionChanged(this::reposition);
    }

    private boolean allowed() {
        PowerManager power = service.getSystemService(PowerManager.class);
        KeyguardManager lock = service.getSystemService(KeyguardManager.class);
        Display display = service.getSystemService(DisplayManager.class).getDisplay(Display.DEFAULT_DISPLAY);
        return !closed && MessageBannerPreference.isEnabled(service) && Settings.canDrawOverlays(service)
                && power != null && power.isInteractive() && lock != null && !lock.isKeyguardLocked()
                && display != null && display.getState() == Display.STATE_ON;
    }

    void offer(String id) {
        if (closed) return;
        queue.offer(id);
        refresh();
    }

    void configurationChanged() {
        detach();
        context = null;
        windows = null;
        refresh();
    }

    void refresh() {
        if (queue.current() == null) return;
        try {
            if (!allowed()) {
                clear();
                return;
            }
            while (queue.current() != null) {
                MessageList.Item item = messages.find(queue.current());
                if (item == null || item.read || queue.remaining(now()) == 0) {
                    queue.finish(queue.generation());
                    detach();
                    continue;
                }
                if (root == null) attach(item);
                else if (dark != ThemePreference.isDark(service)) applyTheme();
                reposition();
                return;
            }
        } catch (RuntimeException unavailable) {
            // 权限、显示或窗口变化只影响这批横幅。
            clear();
        }
    }

    private void attach(MessageList.Item item) {
        if (context == null) {
            Display display = service.getSystemService(DisplayManager.class).getDisplay(Display.DEFAULT_DISPLAY);
            context = service.createDisplayContext(display).createWindowContext(TYPE, null);
            windows = context.getSystemService(WindowManager.class);
        }
        service.registerReceiver(screenOff, new IntentFilter(Intent.ACTION_SCREEN_OFF), Context.RECEIVER_NOT_EXPORTED);
        registered = true;
        View view = LayoutInflater.from(context).inflate(R.layout.overlay_message_banner, null);
        root = view;
        applyTheme();
        ((TextView) view.findViewById(R.id.banner_title)).setText(
                MessageList.displayTitle(item.title,
                        context.getString(R.string.message_notification_title)));
        ((TextView) view.findViewById(R.id.banner_summary)).setText(
                MessageList.oneLineSnippet(item.message, 4096));
        long generation = queue.generation();
        view.setOnClickListener(v -> {
            if (root != view) return;
            try {
                if (allowed() && queue.remaining(now()) > 0) open.accept(queue.current());
            } catch (RuntimeException unavailable) {
                // 未进入详情时不修改已读状态。
            } finally {
                clear();
            }
        });
        Runnable finish = () -> {
            if (root != view || !queue.finish(generation)) return;
            detach();
            refresh();
        };
        view.findViewById(R.id.banner_close).setOnClickListener(v -> finish.run());
        view.setOnTouchListener(new Swipe(context, finish));
        layout = new WindowManager.LayoutParams(0, WindowManager.LayoutParams.WRAP_CONTENT, TYPE,
                WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, PixelFormat.TRANSLUCENT);
        layout.gravity = Gravity.TOP | Gravity.CENTER_HORIZONTAL;
        layout.setFitInsetsTypes(INSETS);
        layout.setTitle("MobileUseMessageBanner");
        WindowMetrics metrics = windows.getCurrentWindowMetrics();
        Insets insets = metrics.getWindowInsets().getInsetsIgnoringVisibility(INSETS);
        layout.width = metrics.getBounds().width() - insets.left - insets.right - dp(20);
        if (layout.width <= 0) {
            clear();
            return;
        }
        view.measure(View.MeasureSpec.makeMeasureSpec(layout.width, View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED));
        if (!place(metrics, insets)) {
            clear();
            return;
        }
        view.addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
            @Override public void onLayoutChange(View v, int l, int t, int r, int b,
                    int oldL, int oldT, int oldR, int oldB) {
                v.removeOnLayoutChangeListener(this);
                if (root != view) return;
                queue.shown(now());
                long left = queue.remaining(now());
                handler.postDelayed(finish, left);
                View progress = v.findViewById(R.id.banner_progress);
                progress.setPivotX(0);
                progress.setScaleX(left / (float) MessageBannerLogic.DISPLAY_MS);
                progress.animate().scaleX(0).setDuration(left).setInterpolator(new LinearInterpolator()).start();
            }
        });
        windows.addView(view, layout);
    }

    private void applyTheme() {
        dark = ThemePreference.isDark(service);
        OverlayPalette.Colors colors = OverlayPalette.of(dark, OverlayPalette.TONE_BLUE, false);
        GradientDrawable card = new GradientDrawable();
        card.setColor(colors.surface);
        card.setCornerRadius(dp(10));
        card.setStroke(dp(1), colors.borderStrong);
        root.setBackground(card);
        root.setClipToOutline(true);
        ((ImageView) root.findViewById(R.id.banner_icon)).setColorFilter(colors.accent);
        ((TextView) root.findViewById(R.id.banner_title)).setTextColor(colors.primaryText);
        ((TextView) root.findViewById(R.id.banner_brand)).setTextColor(colors.mutedText);
        ((TextView) root.findViewById(R.id.banner_close)).setTextColor(colors.secondaryText);
        ((TextView) root.findViewById(R.id.banner_summary)).setTextColor(colors.secondaryText);
        ((TextView) root.findViewById(R.id.banner_detail)).setTextColor(colors.accent);
        root.findViewById(R.id.banner_progress).setBackgroundColor(colors.accent);
    }

    private boolean place(WindowMetrics metrics, Insets insets) {
        int height = root.getMeasuredHeight();
        int gap = dp(6);
        int y = status.avoidControls(gap, height, gap);
        y = preview.avoidControls(y, height, gap);
        layout.y = status.avoidControls(y, height, gap);
        return layout.y + height <= metrics.getBounds().height() - insets.top - insets.bottom;
    }

    private void reposition() {
        if (root == null) return;
        try {
            WindowMetrics metrics = windows.getCurrentWindowMetrics();
            int previous = layout.y;
            if (!place(metrics, metrics.getWindowInsets().getInsetsIgnoringVisibility(INSETS))) clear();
            else if (previous != layout.y) windows.updateViewLayout(root, layout);
        } catch (RuntimeException unavailable) {
            clear();
        }
    }

    private int dp(int value) {
        return Math.round(value * context.getResources().getDisplayMetrics().density);
    }

    private static long now() { return SystemClock.elapsedRealtime(); }

    private void detach() {
        handler.removeCallbacksAndMessages(null);
        if (registered) {
            registered = false;
            try { service.unregisterReceiver(screenOff); } catch (IllegalArgumentException ignored) {}
        }
        View view = root;
        root = null;
        if (view == null) return;
        view.findViewById(R.id.banner_progress).animate().cancel();
        try { windows.removeViewImmediate(view); } catch (RuntimeException unavailable) {
            view.setVisibility(View.GONE);
        }
    }

    private void clear() {
        queue.clear();
        detach();
    }

    @Override public void close() {
        closed = true;
        clear();
    }

    private static final class Swipe implements View.OnTouchListener {
        private final int slop;
        private final Runnable dismiss;
        private float x, y;
        private boolean moved;

        Swipe(Context context, Runnable dismiss) {
            slop = ViewConfiguration.get(context).getScaledTouchSlop();
            this.dismiss = dismiss;
        }

        @Override public boolean onTouch(View view, MotionEvent event) {
            float dx = Math.abs(event.getRawX() - x);
            float up = y - event.getRawY();
            switch (event.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                    x = event.getRawX();
                    y = event.getRawY();
                    moved = false;
                    break;
                case MotionEvent.ACTION_MOVE:
                    moved |= dx > slop || Math.abs(up) > slop;
                    break;
                case MotionEvent.ACTION_UP:
                    if (up > slop && up > dx) dismiss.run();
                    else if (!moved && dx <= slop && Math.abs(up) <= slop) view.performClick();
                    break;
                case MotionEvent.ACTION_POINTER_DOWN:
                case MotionEvent.ACTION_CANCEL:
                    moved = true;
                    break;
            }
            return true;
        }
    }
}
