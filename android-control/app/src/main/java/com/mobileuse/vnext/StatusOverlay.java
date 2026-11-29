package com.mobileuse.vnext;

import android.content.Context;
import android.content.SharedPreferences;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.PixelFormat;
import android.graphics.Rect;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.hardware.display.DisplayManager;
import android.provider.Settings;
import android.text.SpannableString;
import android.text.Spanned;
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
import android.widget.Button;
import android.widget.TextView;
import java.util.Collections;
import java.util.Locale;

/**
 * 主线程拥有的四态主屏入口；只渲染服务快照，所有停止仍调用同一个服务回调。
 * 偏好仅含 UI 形态/边缘/归一化位置，绝不保存会话或主屏共享授权。
 * MainActivity 的完整界面处于 started 时仅临时隐藏窗口，不改变这些 UI 偏好。
 *
 * <p>视觉层：所有背景/描边/文字/按钮色只来自 {@link OverlayPalette#of(boolean, String, boolean)}
 * 的 {@link OverlayPalette.Colors}，色调来自 {@link ControlTone#tone(ControlState)}，深浅色来自
 * {@link ThemePreference#isDark(Context, Configuration)}；XML 形状只作首帧兜底。主题/旋转变化只
 * 重刷 drawable 与文字色，不重建窗口，因此不会丢失用户位置或形态。
 */
final class StatusOverlay implements AutoCloseable {
    private enum Form { ball, edge_handle, bar, window }
    /** 按钮按下涟漪只叠加透明度遮罩，不含任何语义色。 */
    private static final int PRESSED_RIPPLE_ALPHA = 0x1F000000;
    private final Context context;
    private final WindowManager windows;
    private final SharedPreferences preferences;
    private final Runnable stop;
    private View root;
    private WindowManager.LayoutParams placement;
    private Form form;
    private boolean right;
    private float positionX;
    private float positionY;
    private ControlState state;
    private Configuration configuration;
    private boolean temporarilyHidden;
    private String issue;
    private float downX, downY;
    private int initialX, initialY;
    private boolean dragging;
    // 只在主题/色调/停止态变化时重建 drawable；每秒发布快照只更新文字，不触发重排。
    private boolean chromeReady;
    private boolean chromeDark;
    private String chromeTone = OverlayPalette.TONE_NEUTRAL;
    private boolean chromeStopPending;
    private boolean chromeStopEnabled;

    StatusOverlay(Context service, Runnable stop) {
        Display display = service.getSystemService(DisplayManager.class).getDisplay(Display.DEFAULT_DISPLAY);
        context = service.createDisplayContext(display)
                .createWindowContext(WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, null);
        windows = context.getSystemService(WindowManager.class);
        preferences = service.getSharedPreferences("overlay_ui", Context.MODE_PRIVATE);
        form = Form.valueOf(preferences.getString("form", "ball"));
        right = preferences.getBoolean("right", true);
        positionX = preferences.getFloat("x", 1f);
        positionY = preferences.getFloat("y", .15f);
        this.stop = stop;
    }

    /** 每拍复查授权，恢复用户最近形态；新建窗口在添加前即应用临时隐藏，避免前台闪现。 */
    void refreshPermission() {
        if (!Settings.canDrawOverlays(context)) {
            close();
            issue = "悬浮窗未授权；请允许显示在其他应用上层。通知栏仍可停止。";
        } else if (root == null) {
            attach();
        }
    }

    private boolean compact() {
        return form == Form.ball || form == Form.edge_handle;
    }

    private void attach() {
        int layout = form == Form.ball ? R.layout.overlay_ball
                : form == Form.edge_handle ? R.layout.overlay_edge_handle : R.layout.overlay_status;
        View view = LayoutInflater.from(context).inflate(layout, null);
        // 真正缩小 WM 窗口及触摸矩形；NOT_FOCUSABLE 保留用户应用/输入法焦点。
        placement = new WindowManager.LayoutParams(width(), compact() ? dp(48)
                : WindowManager.LayoutParams.WRAP_CONTENT, WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
                WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE, PixelFormat.TRANSLUCENT);
        placement.gravity = Gravity.TOP | Gravity.LEFT;
        placement.setTitle("MobileUseStatusOverlay:" + form.name());
        placement.setFitInsetsTypes(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
        if (compact()) {
            // 只申请小窗口自身的手势区域；小米 GestureStub 仍保留最外侧返回区。
            view.setSystemGestureExclusionRects(Collections.singletonList(new Rect(0, 0, width(), dp(48))));
            view.setOnClickListener(handle -> change(Form.bar));
            view.setOnTouchListener(this::drag);
            if (form == Form.edge_handle) {
                TextView label = view.findViewById(R.id.overlay_compact_text);
                label.setMaxLines(2);
                label.setTextSize(10);
                // 本机返回触摸条宽约 22dp；40dp 把手将箭头/抓取区留在内侧，
                // 不扩大透明触摸区，也不禁用用户整条屏边的返回手势。
                label.setPadding(right ? 0 : dp(18), 0, right ? dp(18) : 0, 0);
            }
        } else {
            View title = view.findViewById(R.id.overlay_title);
            title.setOnClickListener(handle -> change(form == Form.bar ? Form.window : Form.bar));
            title.setOnTouchListener(this::drag);
            view.findViewById(R.id.overlay_details).setVisibility(form == Form.window ? View.VISIBLE : View.GONE);
            ((TextView) view.findViewById(R.id.overlay_progress)).setLines(1);
            ((TextView) view.findViewById(R.id.overlay_detail_text)).setLines(8);
            view.findViewById(R.id.overlay_stop).setOnClickListener(button -> stop.run());
            view.findViewById(R.id.overlay_ball).setOnClickListener(button -> change(Form.ball));
            view.findViewById(R.id.overlay_edge).setOnClickListener(button -> {
                right = placement.x + placement.width / 2 >= availableBounds().width() / 2;
                change(Form.edge_handle);
            });
            view.findViewById(R.id.overlay_messages).setOnClickListener(button -> PrimaryDisplayUi.open(context,
                    PrimaryDisplayUi.controlIntent(context).setAction(MainActivity.ACTION_OPEN_MESSAGE_CENTER)));
            view.findViewById(R.id.overlay_open).setOnClickListener(button -> PrimaryDisplayUi.open(context,
                    PrimaryDisplayUi.controlIntent(context)));
        }
        // 添加窗口前先按当前调色板着色，避免首帧闪历史蓝/白底。
        applyChrome(view, true);
        try {
            view.setVisibility(temporarilyHidden ? View.GONE : View.VISIBLE);
            windows.addView(view, placement);
            root = view;
            issue = null;
            if (state != null) render(state);
            // GONE 时高度为 0，不能在此计算位置；恢复显示后由 setTemporarilyHidden 重新布局。
            view.post(() -> {
                if (root == view && !temporarilyHidden) {
                    reposition();
                }
            });
        } catch (SecurityException | WindowManager.BadTokenException error) {
            issue = "系统未允许显示悬浮窗；请检查悬浮权限及小米后台弹出界面设置。通知栏仍可停止。";
        } catch (RuntimeException error) {
            if (!isInputChannelInitializationFailure(error)) {
                throw error;
            }
            // WindowManagerGlobal 已在 setView 失败时回滚本次 addView；这是本机观察到的
            // 瞬态 InputChannel 初始化失败。保留服务、通知 STOP 与心跳，下一拍刷新会自然重建窗口。
            issue = "系统窗口输入通道暂未就绪；通知栏仍可停止，将继续刷新悬浮窗。";
        }
    }

    /** 只放过本机已观察到的瞬态输入通道初始化失败，其他运行时异常仍由服务暴露并处理。 */
    private static boolean isInputChannelInitializationFailure(RuntimeException error) {
        for (Throwable cause = error; cause != null; cause = cause.getCause()) {
            if (cause instanceof RuntimeException
                    && "InputChannel is not initialized.".equals(cause.getMessage())) {
                return true;
            }
        }
        return false;
    }

    private int width() {
        return Math.min(dp(form == Form.ball ? 48 : form == Form.edge_handle ? 40 : 288),
                availableBounds().width());
    }

    private void change(Form next) {
        rememberPosition();
        close();
        form = next;
        attach();
        save();
    }

    boolean ready() { return root != null && root.isAttachedToWindow(); }
    boolean visible() { return ready() && !temporarilyHidden && root.getVisibility() == View.VISIBLE; }
    String issue() { return issue; }

    /**
     * 只临时切换窗口可见性，供 MainActivity 的 onStart/onStop 使用。
     * 不修改 form/right/positionX/positionY，也不写入 SharedPreferences；恢复后按原位置重新布局。
     */
    void setTemporarilyHidden(boolean hidden) {
        if (temporarilyHidden == hidden) {
            return;
        }
        temporarilyHidden = hidden;
        View view = root;
        if (view == null) {
            return;
        }
        view.setVisibility(hidden ? View.GONE : View.VISIBLE);
        if (!hidden) {
            // GONE 期间高度为 0；等 VISIBLE 完成布局后再按保存的比例恢复实际位置。
            view.post(() -> {
                if (root == view && !temporarilyHidden && view.getVisibility() == View.VISIBLE) {
                    reposition();
                }
            });
        }
    }

    /**
     * 仅更新内容，不展开、不写偏好、不移动、不请求焦点。
     * 未读徽标只来自本机 MessageStore 快照；停止入口始终保留。
     */
    void render(ControlState snapshot) {
        render(snapshot, null);
    }

    /**
     * 显式按新配置重渲染：{@code onConfigurationChanged} 必须传入 {@code newConfig}，避免在旧
     * {@code Configuration} 上读取系统深浅色。{@code null} 表示按当前资源配置读取，供每秒刷新复用。
     */
    void render(ControlState snapshot, Configuration newConfiguration) {
        state = snapshot;
        if (newConfiguration != null) {
            // 拷贝一份，避免后续复用/修改同一个 Configuration 对象造成深色判定漂移。
            configuration = new Configuration(newConfiguration);
        }
        if (root == null) return;
        applyChrome(root, false);
        OverlayPalette.Colors colors = palette();
        if (compact()) {
            renderCompact(colors);
            return;
        }
        renderStatus();
    }

    /** 四种形态共用的取色入口：ControlTone → OverlayPalette。 */
    private OverlayPalette.Colors palette() {
        return OverlayPalette.of(dark(), tone(), state != null && state.stopPending);
    }

    private boolean dark() {
        return ThemePreference.isDark(context, configuration);
    }

    private String tone() {
        return state == null ? OverlayPalette.TONE_NEUTRAL : ControlTone.tone(state);
    }

    /**
     * 只在主题、语义色、停止态或停止可用性变化时重建背景/按钮 drawable 与文字色；
     * 同一快照每秒重发时这里直接返回，不触碰窗口位置。
     */
    private void applyChrome(View view, boolean force) {
        boolean dark = dark();
        String tone = tone();
        boolean stopPending = state != null && state.stopPending;
        boolean stopEnabled = state != null && state.backgroundRunning && !stopPending;
        if (!force && chromeReady && dark == chromeDark && stopPending == chromeStopPending
                && stopEnabled == chromeStopEnabled && tone.equals(chromeTone)) {
            return;
        }
        OverlayPalette.Colors colors = OverlayPalette.of(dark, tone, stopPending);
        if (compact()) {
            applyCompactChrome(view, colors);
        } else {
            // 非 stopPending 但按钮不可用（后台已停）也使用低对比禁用组合，避免可点错觉。
            OverlayPalette.Colors stopColors = stopEnabled
                    ? colors : OverlayPalette.of(dark, tone, true);
            applyStatusChrome(view, colors, stopColors);
        }
        chromeReady = true;
        chromeDark = dark;
        chromeTone = tone;
        chromeStopPending = stopPending;
        chromeStopEnabled = stopEnabled;
    }

    /** 悬浮球：中性卡片底 + 2dp 语义状态环；贴边把手：表面底 + 对应侧半圆角 + 1dp 描边。 */
    private void applyCompactChrome(View view, OverlayPalette.Colors colors) {
        GradientDrawable background = new GradientDrawable();
        if (form == Form.ball) {
            background.setShape(GradientDrawable.OVAL);
            background.setColor(colors.surface);
            background.setStroke(dp(2), colors.accent);
        } else {
            background.setColor(colors.surface);
            float radius = dp(24);
            background.setCornerRadii(right ? new float[]{radius, radius, 0, 0, 0, 0, radius, radius}
                    : new float[]{0, 0, radius, radius, radius, radius, 0, 0});
            background.setStroke(dp(1), colors.border);
        }
        view.setBackground(background);
        ((TextView) view.findViewById(R.id.overlay_compact_text)).setTextColor(colors.primaryText);
        TextView badge = view.findViewById(R.id.overlay_compact_unread);
        if (badge != null) {
            GradientDrawable badgeBackground = new GradientDrawable();
            badgeBackground.setShape(GradientDrawable.OVAL);
            badgeBackground.setColor(colors.unreadBadge);
            badge.setBackground(badgeBackground);
            badge.setTextColor(Color.WHITE);
        }
    }

    /** 状态条/展开窗：20dp 卡片、标题状态点、柔和详情块与 12dp 圆角语义按钮。 */
    private void applyStatusChrome(View view, OverlayPalette.Colors colors,
            OverlayPalette.Colors stopColors) {
        GradientDrawable background = new GradientDrawable();
        background.setColor(colors.surface);
        background.setStroke(dp(1), colors.border);
        background.setCornerRadius(dp(20));
        view.setBackground(background);

        ((TextView) view.findViewById(R.id.overlay_title)).setTextColor(colors.primaryText);
        ((TextView) view.findViewById(R.id.overlay_progress)).setTextColor(colors.secondaryText);
        TextView detail = view.findViewById(R.id.overlay_detail_text);
        detail.setTextColor(colors.secondaryText);
        detail.setBackground(rounded(colors.buttonSurface));
        int pad = dp(8);
        detail.setPadding(pad, pad, pad, pad);

        View toneDot = view.findViewById(R.id.overlay_tone_dot);
        GradientDrawable dot = new GradientDrawable();
        dot.setShape(GradientDrawable.OVAL);
        dot.setColor(colors.accent);
        toneDot.setBackground(dot);

        TextView badge = view.findViewById(R.id.overlay_unread);
        GradientDrawable badgeBackground = new GradientDrawable();
        badgeBackground.setColor(colors.unreadBadge);
        badgeBackground.setCornerRadius(dp(8));
        badge.setBackground(badgeBackground);
        badge.setTextColor(Color.WHITE);

        styleButton(view.findViewById(R.id.overlay_stop), stopColors.stopSurface, stopColors.stopText);
        styleButton(view.findViewById(R.id.overlay_ball), colors.buttonSurface, colors.buttonText);
        styleButton(view.findViewById(R.id.overlay_edge), colors.buttonSurface, colors.buttonText);
        styleButton(view.findViewById(R.id.overlay_messages), colors.buttonSurface, colors.buttonText);
        styleButton(view.findViewById(R.id.overlay_open), colors.buttonSurface, colors.buttonText);
    }

    private GradientDrawable rounded(int color) {
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(color);
        shape.setCornerRadius(dp(12));
        return shape;
    }

    /** 纯色圆角按钮 + 透明遮罩涟漪；文字色始终由调色板给出（含 stopPending 禁用态）。 */
    private void styleButton(Button button, int surface, int text) {
        RippleDrawable ripple = new RippleDrawable(
                ColorStateList.valueOf(PRESSED_RIPPLE_ALPHA | (text & 0x00FFFFFF)),
                rounded(surface), null);
        // 清掉 AppTheme 的按钮底色 tint，避免系统主题色污染 OverlayPalette 语义色。
        button.setBackgroundTintList(null);
        button.setBackground(ripple);
        button.setTextColor(text);
    }

    private void renderCompact(OverlayPalette.Colors colors) {
        String status = compactStatus();
        String mode = ServiceClient.MODE_PRIMARY.equals(state.selectedMode) ? "主" : "虚";
        String prefix = form == Form.edge_handle ? (right ? "‹ " : "› ") : "";
        String line = prefix + mode + String.format(Locale.CHINA, "%n") + status;
        SpannableString styled = new SpannableString(line);
        int accentStart = line.length() - status.length();
        styled.setSpan(new ForegroundColorSpan(colors.primaryText), 0, accentStart,
                Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        styled.setSpan(new ForegroundColorSpan(colors.accent), accentStart, line.length(),
                Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        ((TextView) root.findViewById(R.id.overlay_compact_text)).setText(styled);
        updateBadge(root.findViewById(R.id.overlay_compact_unread), state.unreadMessages);
        root.setContentDescription(state.primaryText() + "；点击展开为条后可停止；拖动可移动");
    }

    private void renderStatus() {
        ((TextView) root.findViewById(R.id.overlay_title)).setText(state.overlayTitle());
        ((TextView) root.findViewById(R.id.overlay_progress)).setText(state.overlayProgress());
        ((TextView) root.findViewById(R.id.overlay_detail_text)).setText(state.overlayDetail());
        updateBadge(root.findViewById(R.id.overlay_unread), state.unreadMessages);
        ((Button) root.findViewById(R.id.overlay_messages)).setText(
                context.getString(R.string.message_center_button, state.unreadMessages));
        Button button = root.findViewById(R.id.overlay_stop);
        button.setText(state.stopPending ? "停止中" : "停止操作");
        // 停止随时可用：它不依赖连接、契约版本或服务可用性；禁用时保持调色板的低对比态。
        button.setEnabled(state.backgroundRunning && !state.stopPending);
    }

    private void updateBadge(TextView badge, int unread) {
        if (badge == null) return;
        if (unread <= 0) {
            badge.setVisibility(View.GONE);
            return;
        }
        badge.setText(unread > 99 ? "99+" : String.valueOf(unread));
        badge.setVisibility(View.VISIBLE);
    }

    /** 把手内侧只有两字宽；用完整短词避免“运行中”被省略成“运…”。 */
    private String compactStatus() {
        if (state.stopPending) return "停中";
        if (!state.fresh()) return "断线";
        if (state.cleanupRisk()) return "清理";
        if ("recovering".equals(state.availability())) return "核验";
        if ("blocked".equals(state.availability())) return "阻塞";
        ServiceClient.Session session = state.session();
        if (session == null) return "待命";
        if ("starting".equals(session.state)) return "准备";
        if ("ended".equals(session.state)) return "结束";
        ServiceClient.Work work = state.work();
        return work == null ? "空闲" : "运行";
    }

    /** 只有球/把手或大形态标题注册拖动；超过系统 slop 才移动，拖动结束不合成点击。 */
    private boolean drag(View handle, MotionEvent event) {
        switch (event.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                downX = event.getRawX(); downY = event.getRawY();
                initialX = placement.x; initialY = placement.y;
                dragging = false;
                return true;
            case MotionEvent.ACTION_MOVE:
                float dx = event.getRawX() - downX, dy = event.getRawY() - downY;
                int slop = ViewConfiguration.get(context).getScaledTouchSlop();
                dragging |= Math.abs(dx) > slop || Math.abs(dy) > slop;
                if (dragging) {
                    placement.x = initialX + Math.round(dx);
                    placement.y = initialY + Math.round(dy);
                    clamp();
                }
                return true;
            case MotionEvent.ACTION_UP:
                if (!dragging) {
                    handle.performClick();
                } else {
                    // 沿边只改变高度；向屏内拖出一个球的距离后，在手势结束恢复球。
                    boolean pulled = form == Form.edge_handle && (right
                            ? initialX - placement.x > dp(48) : placement.x - initialX > dp(48));
                    boolean atEdge = placement.x <= dp(16)
                            || placement.x + placement.width >= availableBounds().width() - dp(16);
                    if (form == Form.ball && atEdge) {
                        right = placement.x > availableBounds().width() / 2;
                        change(Form.edge_handle);
                    } else if (pulled) {
                        change(Form.ball);
                    } else {
                        if (form == Form.edge_handle) placement.x = right ? availableBounds().width() - placement.width : 0;
                        clamp(); rememberPosition(); save();
                    }
                }
                return true;
            case MotionEvent.ACTION_CANCEL:
                // 系统取消拖动时不触发点击；保存最终合法位置。
                if (form == Form.edge_handle) placement.x = right ? availableBounds().width() - placement.width : 0;
                clamp(); rememberPosition(); save();
                return true;
            default: return false;
        }
    }

    /** 只在用户转换/拖动或主屏配置变化时调用，按新的系统栏/挖孔可用边界恢复比例。 */
    void reposition() {
        if (root == null || temporarilyHidden) return;
        Rect bounds = availableBounds();
        placement.width = width();
        placement.x = form == Form.edge_handle ? (right ? bounds.width() - placement.width : 0)
                : Math.round(positionX * Math.max(0, bounds.width() - placement.width));
        placement.y = Math.round(positionY * Math.max(0, bounds.height() - root.getHeight()));
        clamp();
    }

    private void clamp() {
        Rect bounds = availableBounds();
        placement.x = Math.max(0, Math.min(placement.x, bounds.width() - placement.width));
        placement.y = Math.max(0, Math.min(placement.y, bounds.height() - root.getHeight()));
        windows.updateViewLayout(root, placement);
    }

    private void rememberPosition() {
        if (root == null) return;
        Rect bounds = availableBounds();
        positionX = (float) placement.x / Math.max(1, bounds.width() - placement.width);
        positionY = (float) placement.y / Math.max(1, bounds.height() - root.getHeight());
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
    private int dp(int value) { return Math.round(value * context.getResources().getDisplayMetrics().density); }

    @Override public void close() {
        if (root != null) { windows.removeView(root); root = null; }
    }
}
