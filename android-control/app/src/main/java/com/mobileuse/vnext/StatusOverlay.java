package com.mobileuse.vnext;

import android.animation.ValueAnimator;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.PixelFormat;
import android.graphics.Rect;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.LayerDrawable;
import android.graphics.drawable.RippleDrawable;
import android.hardware.display.DisplayManager;
import android.provider.Settings;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.style.ForegroundColorSpan;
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
import android.view.animation.PathInterpolator;
import android.widget.Button;
import android.widget.ImageView;
import android.widget.TextView;
import java.util.Collections;

/** 主屏悬浮入口由主线程持有，只渲染服务快照并调用服务提供的停止回调。 */
final class StatusOverlay implements AutoCloseable {
    private enum Form { ball, edge_handle, panel }

    private static final int PRESSED_RIPPLE_ALPHA = 0x1F000000;
    private final Context context;
    private final WindowManager windows;
    private final SharedPreferences preferences;
    private final Runnable stop;
    private final Runnable previewToggle;
    private boolean previewAvailable;
    private boolean previewActive;
    private View root;
    private Runnable onPositionChanged = () -> {};

    void onPositionChanged(Runnable listener) {
        onPositionChanged = listener;
    }

    int avoidControls(int y, int height, int gap) {
        if (root == null || root.getVisibility() != View.VISIBLE) return y;
        return MessageBannerLogic.avoid(y, height, placement.y,
                placement.y + Math.max(root.getHeight(), Math.max(root.getMeasuredHeight(), placement.height)), gap);
    }
    private WindowManager.LayoutParams placement;
    private Form form;
    private boolean right;
    private float positionX;
    private float positionY;
    private ControlState state;
    private Configuration configuration;
    private boolean temporarilyHidden;
    private String issue;
    private View dragHandle;
    private float downX, downY;
    private int initialX, initialY;
    private boolean dragging;
    private ValueAnimator pulseAnimator;
    private Form chromeForm;
    private boolean chromeRight;
    private boolean chromeDark;
    private int chromeDensityDpi;
    private String chromeTone;
    private boolean chromeStopPending;
    private boolean chromeStopEnabled;
    private boolean chromePreviewAvailable;
    private boolean chromePreviewActive;
    private OverlayPalette.Colors chromeColors;

    StatusOverlay(Context service, Runnable stop, Runnable previewToggle) {
        Display display = service.getSystemService(DisplayManager.class).getDisplay(Display.DEFAULT_DISPLAY);
        context = service.createDisplayContext(display)
                .createWindowContext(WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, null);
        windows = context.getSystemService(WindowManager.class);
        preferences = service.getSharedPreferences("overlay_ui", Context.MODE_PRIVATE);
        form = Form.valueOf(OverlayLogic.parseForm(preferences.getString("form", "ball")));
        right = preferences.getBoolean("right", true);
        positionX = preferences.getFloat("x", 1f);
        positionY = preferences.getFloat("y", .15f);
        this.stop = stop;
        this.previewToggle = previewToggle;
    }

    void setPreview(boolean available, boolean active) {
        previewAvailable = available;
        previewActive = active;
    }

    void refreshPermission() {
        if (!Settings.canDrawOverlays(context)) {
            close();
            issue = "悬浮窗未授权；请允许显示在其他应用上层。通知栏仍可停止。";
        } else if (root == null) {
            attach(null, 0, 0);
        }
    }

    private void attach(Form previous, int previousY, int releaseX) {
        resetDrag();
        int layout = form == Form.ball ? R.layout.overlay_ball
                : form == Form.edge_handle ? R.layout.overlay_edge_handle : R.layout.overlay_status;
        View view = LayoutInflater.from(context).inflate(layout, null);
        Rect bounds = availableBounds();
        int flags = WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE;
        if (form == Form.panel) {
            flags |= WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH;
        }
        placement = new WindowManager.LayoutParams(width(bounds), windowHeight(bounds),
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, flags, PixelFormat.TRANSLUCENT);
        placement.gravity = Gravity.TOP | Gravity.LEFT;
        placement.setTitle("MobileUseStatusOverlay:" + form.name());
        placement.setFitInsetsTypes(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
        if (form == Form.panel) {
            bindPanel(view);
        } else {
            setGestureExclusion(view);
            view.setOnClickListener(handle -> {
                if (root == view && !temporarilyHidden) change(Form.panel);
            });
            view.setOnTouchListener(this::drag);
        }

        if (form == Form.panel) renderContents(view);
        int height = measureHeight(view, bounds);
        if (previous == null) {
            restorePosition(bounds, height);
            if (form == Form.panel) right = sideForPosition(bounds);
        } else {
            placeTransition(previous, previousY, releaseX, bounds, height);
            rememberPosition(bounds, height);
        }
        chromeForm = null;
        applyChrome(view);
        if (form != Form.panel) renderContents(view);

        try {
            view.setVisibility(temporarilyHidden ? View.GONE : View.VISIBLE);
            windows.addView(view, placement);
            root = view;
            onPositionChanged.run();
            issue = null;
            updatePulse();
            // 校正实际高度与预测量的差异，保留展开时已经写入的横向锚点。
            view.post(() -> clampPanelHeight(view));
        } catch (SecurityException | WindowManager.BadTokenException error) {
            issue = "系统未允许显示悬浮窗；请检查悬浮权限及小米后台弹出界面设置。通知栏仍可停止。";
        } catch (RuntimeException error) {
            if (!isInputChannelInitializationFailure(error)) {
                throw error;
            }
            // WindowManagerGlobal 已回滚失败的 addView，下一拍刷新会重新尝试。
            issue = "系统窗口输入通道暂未就绪；通知栏仍可停止，将继续刷新悬浮窗。";
        }
    }

    private void bindPanel(View view) {
        view.setOnTouchListener((panel, event) -> {
            if (event.getActionMasked() == MotionEvent.ACTION_OUTSIDE
                    && root == view && !temporarilyHidden && !dragging && form == Form.panel) {
                change(Form.ball);
            }
            // WindowManager 仍会将实际触摸派发给下层应用。这里只处理外部点击通知。
            return false;
        });
        view.addOnLayoutChangeListener((panel, left, top, right, bottom,
                oldLeft, oldTop, oldRight, oldBottom) -> {
            if (bottom - top != oldBottom - oldTop) clampPanelHeight(panel);
        });
        // 子按钮先接收触摸。标题、状态点和顶栏的留白都由顶栏处理拖动。
        view.findViewById(R.id.overlay_header).setOnTouchListener(this::drag);
        view.findViewById(R.id.overlay_pip).setOnClickListener(button -> previewToggle.run());
        view.findViewById(R.id.overlay_ball).setOnClickListener(button -> change(Form.ball));
        view.findViewById(R.id.overlay_edge).setOnClickListener(button -> change(Form.edge_handle));
        Button stopButton = view.findViewById(R.id.overlay_stop);
        Button messages = view.findViewById(R.id.overlay_messages);
        Button open = view.findViewById(R.id.overlay_open);
        // singleLine 默认开启横向滚动。关闭滚动后，自动字号按按钮实际宽度测量。
        stopButton.setHorizontallyScrolling(false);
        messages.setHorizontallyScrolling(false);
        open.setHorizontallyScrolling(false);
        stopButton.setOnClickListener(button -> stop.run());
        messages.setOnClickListener(button -> PrimaryDisplayUi.open(context,
                PrimaryDisplayUi.controlIntent(context).setAction(MainActivity.ACTION_OPEN_MESSAGE_CENTER)));
        open.setOnClickListener(button -> PrimaryDisplayUi.open(context, PrimaryDisplayUi.controlIntent(context)));
    }

    /** 只接受已知的瞬态输入通道初始化失败，其他运行时异常仍由服务处理。 */
    private static boolean isInputChannelInitializationFailure(RuntimeException error) {
        for (Throwable cause = error; cause != null; cause = cause.getCause()) {
            if (cause instanceof RuntimeException
                    && "InputChannel is not initialized.".equals(cause.getMessage())) {
                return true;
            }
        }
        return false;
    }

    private void setGestureExclusion(View view) {
        view.setSystemGestureExclusionRects(Collections.singletonList(
                new Rect(0, 0, placement.width, placement.height)));
    }

    private int width(Rect bounds) {
        int widthDp = form == Form.ball ? OverlayLogic.BALL_SIZE_DP
                : form == Form.edge_handle ? OverlayLogic.EDGE_WIDTH_DP : OverlayLogic.PANEL_WIDTH_DP;
        return Math.min(dp(widthDp), bounds.width());
    }

    private int windowHeight(Rect bounds) {
        if (form == Form.panel) return WindowManager.LayoutParams.WRAP_CONTENT;
        int heightDp = form == Form.ball ? OverlayLogic.BALL_SIZE_DP : OverlayLogic.EDGE_HEIGHT_DP;
        return Math.min(dp(heightDp), bounds.height());
    }

    private int measureHeight(View view, Rect bounds) {
        if (form != Form.panel) return placement.height;
        view.measure(View.MeasureSpec.makeMeasureSpec(placement.width, View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(bounds.height(), View.MeasureSpec.AT_MOST));
        return view.getMeasuredHeight();
    }

    private void placeTransition(Form previous, int y, int releaseX, Rect bounds, int height) {
        OverlayLogic.Anchor anchor;
        if (form == Form.panel) {
            anchor = OverlayLogic.anchorForTransition(right, y, placement.width, height,
                    bounds.width(), bounds.height(), dp(OverlayLogic.PANEL_MARGIN_DP));
        } else if (form == Form.edge_handle) {
            anchor = new OverlayLogic.Anchor(edgeX(bounds), y);
        } else if (previous == Form.edge_handle) {
            anchor = OverlayLogic.pulledBallAnchor(right, releaseX, y, dp(OverlayLogic.BALL_SIZE_DP),
                    bounds.width(), bounds.height(), dp(OverlayLogic.BALL_EDGE_MARGIN_DP));
        } else {
            anchor = OverlayLogic.ballAnchor(right, y, dp(OverlayLogic.BALL_SIZE_DP),
                    bounds.width(), bounds.height(), dp(OverlayLogic.PANEL_MARGIN_DP));
        }
        placement.x = OverlayLogic.clamp(anchor.x, bounds.width() - placement.width);
        placement.y = OverlayLogic.clamp(anchor.y, bounds.height() - height);
    }

    private void change(Form next) {
        if (root != null) change(next, placement.x);
    }

    private void change(Form next, int releaseX) {
        Rect bounds = availableBounds();
        rememberPosition(bounds, currentHeight());
        Form previous = form;
        int y = placement.y;
        // 面板和把手沿用当前侧别，使面板图标与收起方向一致；窄屏下不从居中位置重新推断。
        if (previous == Form.ball) {
            right = next == Form.edge_handle ? isRightOfCenter(bounds) : sideForPosition(bounds);
        }
        close();
        form = next;
        attach(previous, y, releaseX);
        save();
    }

    boolean ready() { return root != null && root.isAttachedToWindow(); }
    boolean visible() { return ready() && !temporarilyHidden && root.getVisibility() == View.VISIBLE; }
    String issue() { return issue; }

    /** 三态面板是否正展开且可见；预览窗据此让出触摸，避免两个悬浮窗互相截获点击。 */
    boolean panelOpen() {
        return form == Form.panel && visible();
    }

    /** MainActivity 在前台时临时隐藏入口，保留形态、侧边和位置偏好。 */
    void setTemporarilyHidden(boolean hidden) {
        if (hidden) resetDrag();
        if (temporarilyHidden == hidden) return;
        temporarilyHidden = hidden;
        View view = root;
        if (hidden) cancelPulse();
        if (view == null) return;
        view.setVisibility(hidden ? View.GONE : View.VISIBLE);
        if (!hidden) {
            reposition();
            updatePulse();
        }
    }

    void render(ControlState snapshot) {
        render(snapshot, null);
    }

    void render(ControlState snapshot, Configuration newConfiguration) {
        state = snapshot;
        if (newConfiguration != null) {
            configuration = new Configuration(newConfiguration);
        }
        if (root == null) return;
        applyChrome(root);
        renderContents(root);
        updatePulse();
    }

    private boolean stopEnabled() {
        return state != null && state.backgroundRunning && !state.stopPending;
    }

    private void applyChrome(View view) {
        boolean dark = ThemePreference.isDark(context, configuration);
        String tone = state == null ? OverlayPalette.TONE_NEUTRAL : ControlTone.tone(state);
        int densityDpi = context.getResources().getDisplayMetrics().densityDpi;
        boolean stopPending = state != null && state.stopPending;
        boolean stopEnabled = stopEnabled();
        if (chromeForm == form && chromeRight == right && chromeDark == dark && chromeDensityDpi == densityDpi
                && tone.equals(chromeTone) && chromeStopPending == stopPending && chromeStopEnabled == stopEnabled
                && chromePreviewAvailable == previewAvailable && chromePreviewActive == previewActive) {
            return;
        }
        if (form == Form.edge_handle) {
            applyEdgeChrome(view, OverlayPalette.edgeOf(dark, tone));
        } else {
            chromeColors = OverlayPalette.of(dark, tone, stopPending);
            if (form == Form.ball) {
                applyBallChrome(view, chromeColors);
            } else {
                OverlayPalette.Colors stopColors = stopEnabled ? chromeColors : OverlayPalette.of(dark, tone, true);
                applyPanelChrome(view, chromeColors, stopColors);
            }
        }
        chromeForm = form;
        chromeRight = right;
        chromeDark = dark;
        chromeDensityDpi = densityDpi;
        chromeTone = tone;
        chromeStopPending = stopPending;
        chromeStopEnabled = stopEnabled;
        chromePreviewAvailable = previewAvailable;
        chromePreviewActive = previewActive;
    }

    private void applyEdgeChrome(View view, OverlayPalette.EdgeColors colors) {
        GradientDrawable shape = rounded(colors.surface, 0);
        float radius = dp(10);
        shape.setCornerRadii(right ? new float[]{radius, radius, 0, 0, 0, 0, radius, radius}
                : new float[]{0, 0, radius, radius, radius, radius, 0, 0});
        int stroke = dp(1);
        shape.setStroke(stroke, colors.border);
        LayerDrawable background = new LayerDrawable(new GradientDrawable[]{shape});
        // 把屏边侧的描边移出窗口，窗口本身仍保持 14dp 宽。
        background.setLayerInset(0, right ? 0 : -stroke, 0, right ? -stroke : 0, 0);
        view.setBackground(background);
        ImageView arrow = view.findViewById(R.id.overlay_edge_arrow);
        arrow.setImageResource(right ? R.drawable.ic_overlay_chevron_left : R.drawable.ic_overlay_chevron_right);
        arrow.setImageTintList(ColorStateList.valueOf(colors.arrow));
        view.findViewById(R.id.overlay_edge_unread).setBackground(circle(colors.unreadDot));
    }

    private void applyBallChrome(View view, OverlayPalette.Colors colors) {
        GradientDrawable background = circle(colors.surface);
        background.setStroke(dp(2), colors.accent);
        view.setBackground(background);
        view.setForeground(new RippleDrawable(rippleColor(colors.primaryText), null, circle(colors.surface)));
        ((TextView) view.findViewById(R.id.overlay_compact_text)).setTextColor(colors.primaryText);
        TextView badge = view.findViewById(R.id.overlay_compact_unread);
        badge.setBackground(circle(colors.unreadBadge));
        badge.setTextColor(Color.WHITE);
    }

    private void applyPanelChrome(View view, OverlayPalette.Colors colors, OverlayPalette.Colors stopColors) {
        GradientDrawable background = rounded(colors.surface, 12);
        background.setStroke(dp(1), colors.borderStrong);
        view.setBackground(background);
        ((TextView) view.findViewById(R.id.overlay_title)).setTextColor(colors.primaryText);
        view.findViewById(R.id.overlay_tone_dot).setBackground(circle(colors.accent));
        view.findViewById(R.id.overlay_pulse).setBackground(circle(colors.accent));
        TextView subtitle = view.findViewById(R.id.overlay_subtitle);
        subtitle.setTextColor(colors.secondaryText);
        GradientDrawable subtitleBox = rounded(colors.buttonSurface, 7);
        subtitleBox.setStroke(dp(1), colors.border);
        subtitle.setBackground(subtitleBox);
        styleBadge(view.findViewById(R.id.overlay_unread), colors.unreadBadge);

        ImageView dock = view.findViewById(R.id.overlay_edge);
        dock.setImageResource(right ? R.drawable.ic_overlay_dock_right : R.drawable.ic_overlay_dock_left);
        styleIconButton(dock, colors);
        ImageView pip = view.findViewById(R.id.overlay_pip);
        styleIconButton(pip, colors);
        if (previewActive) pip.setImageTintList(ColorStateList.valueOf(colors.accent));
        styleIconButton(view.findViewById(R.id.overlay_ball), colors);
        styleTextButton(view.findViewById(R.id.overlay_stop), stopColors.stopSurface,
                stopColors.stopText, stopColors.stopBorder);
        styleTextButton(view.findViewById(R.id.overlay_messages), colors.buttonSurface,
                colors.buttonText, colors.borderStrong);
        styleTextButton(view.findViewById(R.id.overlay_open), colors.buttonSurface,
                colors.buttonText, colors.borderStrong);
    }

    private void styleBadge(TextView badge, int color) {
        badge.setBackground(rounded(color, 8));
        // OverlayPalette.Colors.unreadBadge 使用固定白色前景。
        badge.setTextColor(Color.WHITE);
    }

    private void styleIconButton(ImageView button, OverlayPalette.Colors colors) {
        styleButton(button, colors.buttonSurface, colors.buttonText, colors.borderStrong);
        button.setImageTintList(ColorStateList.valueOf(colors.buttonText));
    }

    private void styleTextButton(Button button, int surface, int text, int stroke) {
        styleButton(button, surface, text, stroke);
        button.setTextColor(text);
        button.setCompoundDrawableTintList(ColorStateList.valueOf(text));
    }

    private void styleButton(View button, int surface, int text, int stroke) {
        button.setBackgroundTintList(null);
        GradientDrawable shape = rounded(surface, 7);
        shape.setStroke(dp(1), stroke);
        button.setBackground(new RippleDrawable(rippleColor(text), shape, null));
    }

    private static ColorStateList rippleColor(int text) {
        return ColorStateList.valueOf(PRESSED_RIPPLE_ALPHA | (text & 0x00FFFFFF));
    }

    private GradientDrawable rounded(int color, int radius) {
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(color);
        shape.setCornerRadius(dp(radius));
        return shape;
    }

    private static GradientDrawable circle(int color) {
        GradientDrawable shape = new GradientDrawable();
        shape.setShape(GradientDrawable.OVAL);
        shape.setColor(color);
        return shape;
    }

    private void renderContents(View view) {
        int unread = state == null ? 0 : state.unreadMessages;
        if (form == Form.edge_handle) {
            view.findViewById(R.id.overlay_edge_unread).setVisibility(unread > 0 ? View.VISIBLE : View.GONE);
            view.setContentDescription(context.getString(unread > 0
                    ? R.string.overlay_edge_unread_description : R.string.overlay_edge_description));
        } else if (form == Form.ball && state != null) {
            renderBall(view, unread);
        } else if (form == Form.panel) {
            renderPanel(view, unread);
        }
    }

    private void renderBall(View view, int unread) {
        String status = state.compactStatus();
        String mode = ServiceClient.MODE_PRIMARY.equals(state.selectedMode) ? "主" : "虚";
        SpannableString label = new SpannableString(mode + "\n" + status);
        label.setSpan(new ForegroundColorSpan(chromeColors.accent), 2, label.length(),
                Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        ((TextView) view.findViewById(R.id.overlay_compact_text)).setText(label);
        updateBadge(view.findViewById(R.id.overlay_compact_unread), unread);
        view.setContentDescription(context.getString(R.string.overlay_ball_description, state.primaryText()));
    }

    private void renderPanel(View view, int unread) {
        View pip = view.findViewById(R.id.overlay_pip);
        pip.setVisibility(previewAvailable ? View.VISIBLE : View.GONE);
        pip.setSelected(previewActive);
        Button stopButton = view.findViewById(R.id.overlay_stop);
        stopButton.setEnabled(stopEnabled());
        if (state == null) return;

        TextView title = view.findViewById(R.id.overlay_title);
        String titleText = state.overlayTitle();
        setTextIfChanged(title, titleText);
        TextView subtitle = view.findViewById(R.id.overlay_subtitle);
        String subtitleText = panelSubtitle(titleText);
        subtitle.setVisibility(subtitleText == null ? View.GONE : View.VISIBLE);
        setTextIfChanged(subtitle, subtitleText == null ? "" : subtitleText);
        updateBadge(view.findViewById(R.id.overlay_unread), unread);
        view.findViewById(R.id.overlay_messages).setContentDescription(unread > 0
                ? context.getString(R.string.overlay_messages_unread_description, unread)
                : context.getString(R.string.overlay_messages_description));
        setTextIfChanged(stopButton, context.getString(state.stopPending
                ? R.string.overlay_stopping : R.string.stop_operation));
    }

    private String panelSubtitle(String title) {
        OverlayLogic.SubtitleInput input = new OverlayLogic.SubtitleInput();
        input.stopPending = state.stopPending;
        input.stopError = ControlCopy.singleLine(state.stopError) != null;
        input.fresh = state.fresh();
        input.backgroundRunning = state.backgroundRunning;
        input.availabilityState = state.availability();
        String reason = state.availabilityReason();
        input.availabilityReasonLabel = ControlCopy.singleLine(reason) == null
                ? null : ControlState.reasonLabel(reason);
        ServiceClient.Session session = state.session();
        input.hasSession = session != null;
        if (session != null) {
            input.sessionState = session.state;
            input.sessionModeLabel = ControlState.modeLabel(session.mode);
            input.sessionReasonLabel = ControlState.reasonLabel(session.reason);
        }
        ServiceClient.Work work = state.work();
        ServiceClient.LastWork lastWork = state.lastWork();
        input.hasWork = work != null;
        input.primaryMode = state.primaryMode();
        input.workDetailLine = ControlCopy.workDetailLine(ControlState.workView(work));
        input.hasLastWork = lastWork != null;
        input.lastWorkSummary = ControlCopy.lastWorkSummary(ControlState.lastWorkView(lastWork));
        input.title = title;
        return OverlayLogic.panelSubtitle(input);
    }

    private static void setTextIfChanged(TextView view, String text) {
        if (!TextUtils.equals(view.getText(), text)) view.setText(text);
    }

    private static void updateBadge(TextView badge, int unread) {
        badge.setVisibility(unread > 0 ? View.VISIBLE : View.GONE);
        if (unread > 0) setTextIfChanged(badge, unread > 99 ? "99+" : String.valueOf(unread));
    }

    private void updatePulse() {
        if (form != Form.panel || temporarilyHidden || root == null || state == null
                || !ControlTone.pulse(state) || !ValueAnimator.areAnimatorsEnabled()) {
            cancelPulse();
            return;
        }
        if (pulseAnimator != null) return;
        View ring = root.findViewById(R.id.overlay_pulse);
        PathInterpolator easing = new PathInterpolator(.2f, .8f, .2f, 1f);
        ValueAnimator animator = ValueAnimator.ofFloat(0f, 1f);
        animator.setDuration(1800);
        animator.setRepeatCount(ValueAnimator.INFINITE);
        animator.setInterpolator(new LinearInterpolator());
        animator.addUpdateListener(value -> {
            float progress = easing.getInterpolation(Math.min(1f, value.getAnimatedFraction() / .75f));
            float scale = .95f + (2.1f - .95f) * progress;
            ring.setScaleX(scale);
            ring.setScaleY(scale);
            ring.setAlpha(.72f * (1f - progress));
        });
        pulseAnimator = animator;
        ring.setVisibility(View.VISIBLE);
        animator.start();
    }

    private void cancelPulse() {
        if (pulseAnimator == null) return;
        pulseAnimator.cancel();
        pulseAnimator = null;
        View ring = root.findViewById(R.id.overlay_pulse);
        ring.setVisibility(View.INVISIBLE);
        ring.setScaleX(1f);
        ring.setScaleY(1f);
        ring.setAlpha(0f);
    }

    private void resetDrag() {
        dragHandle = null;
        dragging = false;
    }

    private boolean drag(View handle, MotionEvent event) {
        if (root == null || temporarilyHidden || (handle != root && handle.getParent() != root)) return false;
        if (event.getActionMasked() == MotionEvent.ACTION_DOWN) {
            dragHandle = handle;
            dragging = false;
            downX = event.getRawX();
            downY = event.getRawY();
            initialX = placement.x;
            initialY = placement.y;
            return true;
        }
        if (dragHandle != handle) return false;
        switch (event.getActionMasked()) {
            case MotionEvent.ACTION_MOVE:
                moveDrag(event, availableBounds());
                return true;
            case MotionEvent.ACTION_UP:
                try {
                    finishDrag(handle, event);
                } finally {
                    resetDrag();
                }
                return true;
            case MotionEvent.ACTION_CANCEL:
                if (dragging) saveDraggedPosition(availableBounds());
                resetDrag();
                return true;
            default:
                return true;
        }
    }

    private int moveDrag(MotionEvent event, Rect bounds) {
        float dx = event.getRawX() - downX;
        float dy = event.getRawY() - downY;
        int slop = ViewConfiguration.get(context).getScaledTouchSlop();
        dragging |= Math.abs(dx) > slop || Math.abs(dy) > slop;
        int releaseX = initialX + Math.round(dx);
        if (dragging) {
            int x = form == Form.edge_handle ? edgeX(bounds) : releaseX;
            moveWindow(x, initialY + Math.round(dy), bounds, currentHeight());
            if (form != Form.edge_handle) updateSide(bounds);
        }
        return releaseX;
    }

    private void finishDrag(View handle, MotionEvent event) {
        Rect bounds = availableBounds();
        int releaseX = moveDrag(event, bounds);
        if (!dragging) {
            if (form != Form.panel) handle.performClick();
        } else if (form == Form.ball && OverlayLogic.shouldDock(placement.x, placement.width,
                bounds.width(), dp(OverlayLogic.DOCK_THRESHOLD_DP))) {
            change(Form.edge_handle);
        } else if (form == Form.edge_handle && OverlayLogic.shouldRestoreBall(
                right ? initialX - releaseX : releaseX - initialX, dp(OverlayLogic.PULL_OUT_THRESHOLD_DP))) {
            // 把手的窗口保持贴边，松手的横坐标由屏幕手势独立计算。
            change(Form.ball, releaseX);
        } else {
            saveDraggedPosition(bounds);
        }
    }

    private void saveDraggedPosition(Rect bounds) {
        int height = currentHeight();
        moveWindow(placement.x, placement.y, bounds, height);
        rememberPosition(bounds, height);
        save();
    }

    void reposition() {
        if (root == null || temporarilyHidden) return;
        Rect bounds = availableBounds();
        placement.width = width(bounds);
        placement.height = windowHeight(bounds);
        restorePosition(bounds, measureHeight(root, bounds));
        if (form == Form.edge_handle) {
            setGestureExclusion(root);
        } else {
            updateSide(bounds);
            if (form == Form.ball) setGestureExclusion(root);
        }
        windows.updateViewLayout(root, placement);
        onPositionChanged.run();
    }

    private void restorePosition(Rect bounds, int height) {
        int roomX = bounds.width() - placement.width;
        int roomY = bounds.height() - height;
        placement.x = form == Form.edge_handle ? edgeX(bounds)
                : OverlayLogic.clamp(Math.round(positionX * roomX), roomX);
        placement.y = OverlayLogic.clamp(Math.round(positionY * roomY), roomY);
    }

    private void clampPanelHeight(View view) {
        if (root != view || form != Form.panel || temporarilyHidden || view.getHeight() <= 0) return;
        int y = OverlayLogic.clamp(placement.y, availableBounds().height() - view.getHeight());
        if (y != placement.y) {
            placement.y = y;
            windows.updateViewLayout(view, placement);
            onPositionChanged.run();
        }
    }

    private int edgeX(Rect bounds) {
        return right ? bounds.width() - placement.width : 0;
    }

    private boolean isRightOfCenter(Rect bounds) {
        return 2 * placement.x + placement.width > bounds.width();
    }

    private boolean sideForPosition(Rect bounds) {
        return 2 * placement.x + placement.width == bounds.width() ? right : isRightOfCenter(bounds);
    }

    private void updateSide(Rect bounds) {
        boolean side = sideForPosition(bounds);
        if (side != right) {
            right = side;
            if (form == Form.panel) applyChrome(root);
        }
    }

    private int currentHeight() {
        if (form != Form.panel) return placement.height;
        return root.getHeight() > 0 ? root.getHeight() : root.getMeasuredHeight();
    }

    private void moveWindow(int x, int y, Rect bounds, int height) {
        x = OverlayLogic.clamp(x, bounds.width() - placement.width);
        y = OverlayLogic.clamp(y, bounds.height() - height);
        if (placement.x != x || placement.y != y) {
            placement.x = x;
            placement.y = y;
            windows.updateViewLayout(root, placement);
            onPositionChanged.run();
        }
    }

    private void rememberPosition(Rect bounds, int height) {
        positionX = (float) placement.x / Math.max(1, bounds.width() - placement.width);
        positionY = (float) placement.y / Math.max(1, bounds.height() - height);
    }

    private void save() {
        preferences.edit().putString("form", form.name()).putBoolean("right", right)
                .putFloat("x", positionX).putFloat("y", positionY).apply();
    }

    private Rect availableBounds() {
        WindowMetrics metrics = windows.getCurrentWindowMetrics();
        Insets insets = metrics.getWindowInsets().getInsetsIgnoringVisibility(
                WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
        Rect bounds = new Rect(metrics.getBounds());
        bounds.inset(insets.left, insets.top, insets.right, insets.bottom);
        return bounds;
    }

    private int dp(int value) {
        return Math.round(value * context.getResources().getDisplayMetrics().density);
    }

    @Override public void close() {
        resetDrag();
        cancelPulse();
        View view = root;
        root = null;
        onPositionChanged.run();
        if (view != null) windows.removeView(view);
    }
}
