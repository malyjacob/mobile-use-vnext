package com.mobileuse.vnext;

import android.app.Activity;
import android.content.Intent;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.SurfaceTexture;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.LayerDrawable;
import android.graphics.drawable.RippleDrawable;
import android.os.Bundle;
import android.text.TextUtils;
import android.view.TextureView;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.TextView;

/** 主屏独立预览页，按可见生命周期借用渲染器的优先输出槽。 */
public final class VirtualDisplayPreviewActivity extends Activity implements TextureView.SurfaceTextureListener {
    private static final int SINK = VirtualDisplayRenderer.SINK_ACTIVITY;
    private static final int SAFE_INSETS = WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout();
    private static final int LIGHT_BARS = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
            | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;

    // 预览页重建时，旧页稍晚到达的停止或尺寸回调不能改动新页的槽位。
    private static Object sinkOwner;
    private final Object lifecycleIdentity = new Object();
    private final ControlApplication.Listener listener = this::render;
    private ControlApplication application;
    private View root;
    private FrameLayout stage;
    private View canvasFrame;
    private TextureView canvas;
    private PreviewHudView hudView;
    private View empty;
    private TextView emptyDetail;
    private TextView headerStatus;
    private TextView status;
    private Button stop;
    private Button pip;
    private VirtualDisplayHost.Descriptor display;
    private boolean started;
    private VirtualDisplayRenderer surfaceRenderer;
    private SurfaceTexture requestedTexture;
    private String chromeTone;
    private boolean chromeDark;
    private boolean chromeAvailable;

    @Override public void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ensurePrimaryDisplay()) return;
        application = (ControlApplication) getApplication();
        getWindow().setDecorFitsSystemWindows(false);
        setContentView(R.layout.activity_virtual_display_preview);
        root = findViewById(R.id.preview_activity_root);
        stage = findViewById(R.id.preview_activity_stage);
        canvasFrame = findViewById(R.id.preview_activity_canvas_frame);
        canvas = findViewById(R.id.preview_activity_canvas);
        hudView = findViewById(R.id.preview_activity_hud_view);
        empty = findViewById(R.id.preview_activity_empty);
        emptyDetail = findViewById(R.id.preview_activity_empty_detail);
        headerStatus = findViewById(R.id.preview_activity_header_status);
        status = findViewById(R.id.preview_activity_status);
        stop = findViewById(R.id.preview_activity_stop);
        pip = findViewById(R.id.preview_activity_pip);

        root.setOnApplyWindowInsetsListener((view, windowInsets) -> {
            Insets insets = windowInsets.getInsets(SAFE_INSETS);
            view.setPadding(insets.left, insets.top, insets.right, insets.bottom);
            return WindowInsets.CONSUMED;
        });
        root.requestApplyInsets();
        canvasFrame.setClipToOutline(true);
        canvas.setOpaque(true);
        canvas.setSurfaceTextureListener(this);
        stage.addOnLayoutChangeListener((view, l, t, r, b, oldL, oldT, oldR, oldB) -> fitCanvas());
        findViewById(R.id.preview_activity_back).setOnClickListener(button -> finish());
        findViewById(R.id.preview_activity_return).setOnClickListener(button -> finish());
        pip.setOnClickListener(button -> {
            if (button.isEnabled() && ensurePrimaryDisplay()) {
                startService(new Intent(this, ControlService.class).setAction(ControlService.ACTION_SHOW_PREVIEW));
                finish();
            }
        });
        stop.setOnClickListener(button -> {
            ControlState state = application.state();
            if (display != null && state.backgroundRunning && !state.stopPending && ensurePrimaryDisplay()) {
                startService(new Intent(this, ControlService.class).setAction(ControlService.ACTION_STOP));
            }
        });
    }

    @Override protected void onStart() {
        super.onStart();
        if (!ensurePrimaryDisplay() || application == null) return;
        started = true;
        application.reportPreviewActivityVisibility(lifecycleIdentity, true);
        if (hudView != null) {
            hudView.bind(application.previewHudTracker(), SINK);
        }
        application.subscribe(listener);
        bindAvailableCanvas();
    }

    @Override protected void onResume() {
        super.onResume();
        ensurePrimaryDisplay();
    }

    @Override protected void onStop() {
        started = false;
        if (application != null) {
            application.reportPreviewActivityVisibility(lifecycleIdentity, false);
            application.unsubscribe(listener);
            if (hudView != null) {
                hudView.unbind();
            }
            clearSink();
        }
        super.onStop();
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        if (ensurePrimaryDisplay()) setIntent(intent);
    }

    @Override public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) ensurePrimaryDisplay();
    }

    @Override public void onConfigurationChanged(Configuration configuration) {
        super.onConfigurationChanged(configuration);
        if (!ensurePrimaryDisplay() || root == null) return;
        chromeTone = null;
        root.requestApplyInsets();
        render(application.state());
    }

    private boolean ensurePrimaryDisplay() {
        if (PrimaryDisplayUi.isPrimary(this)) return true;
        // 离开主屏时先摘除输出，再移除异常任务。
        clearSink();
        finishAndRemoveTask();
        return false;
    }

    private void render(ControlState state) {
        if (!started || isFinishing()) return;
        display = ServiceClient.MODE_VIRTUAL.equals(state.selectedMode) ? state.display : null;
        boolean available = display != null;
        if (hudView != null) {
            hudView.setDisplay(display);
        }
        if (!available) clearSink();
        canvasFrame.setVisibility(available ? View.VISIBLE : View.GONE);
        empty.setVisibility(available ? View.GONE : View.VISIBLE);
        pip.setEnabled(available);
        stop.setVisibility(available ? View.VISIBLE : View.GONE);
        stop.setEnabled(available && state.backgroundRunning && !state.stopPending);
        stop.setText(state.stopPending ? R.string.overlay_stopping : R.string.stop_operation);
        // 顶栏展示受控显示事实；无画面时回落「虚拟屏未创建」，不回显服务原文。
        setText(headerStatus, available
                ? PreviewLogic.displaySummary(display.displayId, display.width, display.height,
                        display.densityDpi)
                : PreviewLogic.displaySummary(0, 0, 0, 0));
        // 有画面时底栏为动作标题；空态时底栏只留受控提示。
        setText(status, available
                ? state.overlayTitle() : getString(R.string.preview_empty_footer_hint));
        findViewById(R.id.preview_activity_tone_dot).setVisibility(available ? View.VISIBLE : View.GONE);
        findViewById(R.id.preview_activity_read_only).setVisibility(available ? View.VISIBLE : View.GONE);
        if (available) {
            fitCanvas();
            bindAvailableCanvas();
        } else {
            setText(emptyDetail, emptyReason(state));
        }
        applyChrome(state);
    }

    private CharSequence emptyReason(ControlState state) {
        if (state.stopPending) return getText(R.string.preview_empty_stopping);
        ServiceClient.Session session = state.session();
        if (session != null && "ended".equals(session.state) && !TextUtils.isEmpty(session.reason)) {
            return ControlState.reasonLabel(session.reason);
        }
        if (ServiceClient.MODE_PRIMARY.equals(state.selectedMode)) return getText(R.string.preview_empty_primary);
        if (state.displayError != null) return state.displayError;
        return getText(R.string.preview_empty_detail);
    }

    private void fitCanvas() {
        if (display == null) return;
        // 全屏预览页保持原自然竖长画布框（理解 2）：横屏逻辑宽高只影响顶栏文案与 GL 满幅旋转，
        // 不把画布框压成横条。
        int naturalWidth = display.naturalWidth > 0 ? display.naturalWidth : display.width;
        int naturalHeight = display.naturalHeight > 0 ? display.naturalHeight : display.height;
        if (naturalWidth <= 0 || naturalHeight <= 0) return;
        int availableWidth = stage.getWidth() - stage.getPaddingLeft() - stage.getPaddingRight();
        int availableHeight = stage.getHeight() - stage.getPaddingTop() - stage.getPaddingBottom();
        if (availableWidth <= 0 || availableHeight <= 0) return;
        double scale = Math.min(availableWidth / (double) naturalWidth,
                availableHeight / (double) naturalHeight);
        int width = Math.max(1, (int) Math.round(naturalWidth * scale));
        int height = Math.max(1, (int) Math.round(naturalHeight * scale));
        FrameLayout.LayoutParams layout = (FrameLayout.LayoutParams) canvasFrame.getLayoutParams();
        if (layout.width == width && layout.height == height) return;
        layout.width = width;
        layout.height = height;
        canvasFrame.setLayoutParams(layout);
    }

    private void applyChrome(ControlState state) {
        boolean dark = ThemePreference.isDark(this);
        String tone = ControlTone.tone(state);
        boolean available = display != null;
        if (dark == chromeDark && tone.equals(chromeTone) && available == chromeAvailable) return;
        chromeTone = tone;
        chromeDark = dark;
        chromeAvailable = available;
        OverlayPalette.Colors colors = OverlayPalette.of(dark, tone, false);
        OverlayPalette.Colors disabled = OverlayPalette.of(dark, tone, true);
        root.setBackgroundColor(colors.pageBackground);
        getWindow().setBackgroundDrawable(new ColorDrawable(colors.pageBackground));
        WindowInsetsController controller = getWindow().getInsetsController();
        if (controller != null) controller.setSystemBarsAppearance(dark ? 0 : LIGHT_BARS, LIGHT_BARS);
        findViewById(R.id.preview_activity_topbar).setBackground(
                barBackground(colors.surface, colors.border, true));
        findViewById(R.id.preview_activity_bottom).setBackground(
                barBackground(colors.surface, colors.border, false));
        findViewById(R.id.preview_activity_tone_dot).setBackground(rounded(colors.accent, 7));
        GradientDrawable canvasBackground = rounded(Color.BLACK, 10);
        canvasBackground.setStroke(dp(1), colors.borderStrong);
        canvasFrame.setBackground(canvasBackground);
        GradientDrawable emptyCard = rounded(colors.surface, 10);
        emptyCard.setStroke(dp(1), colors.border);
        findViewById(R.id.preview_activity_empty_card).setBackground(emptyCard);
        TextView title = findViewById(R.id.preview_activity_title);
        TextView emptyTitle = findViewById(R.id.preview_activity_empty_title);
        TextView readOnly = findViewById(R.id.preview_activity_read_only);
        title.setTextColor(colors.primaryText);
        emptyTitle.setTextColor(colors.primaryText);
        status.setTextColor(available ? colors.primaryText : colors.secondaryText);
        status.setTextSize(available ? 14 : 12);
        status.setTypeface(null, available ? Typeface.BOLD : Typeface.NORMAL);
        headerStatus.setTextColor(colors.secondaryText);
        emptyDetail.setTextColor(colors.secondaryText);
        readOnly.setTextColor(colors.secondaryText);
        readOnly.setBackground(rounded(colors.buttonSurface, 999));

        ImageView back = findViewById(R.id.preview_activity_back);
        back.setImageTintList(ColorStateList.valueOf(colors.buttonText));
        back.setBackground(buttonBackground(Color.TRANSPARENT, colors.buttonText, 7, 0));
        Button returnButton = findViewById(R.id.preview_activity_return);
        returnButton.setTextColor(colors.primaryText);
        returnButton.setBackground(buttonBackground(colors.surface, colors.primaryText, 7,
                colors.borderStrong));
        ColorStateList pipText = buttonColors(colors.buttonText, disabled.stopText);
        pip.setTextColor(pipText);
        pip.setCompoundDrawableTintList(pipText);
        pip.setBackground(buttonBackground(colors.buttonSurface, colors.buttonText, 7, colors.border));
        stop.setTextColor(buttonColors(colors.solidButtonText, disabled.stopText));
        // 全宽急停是实心主操作：无描边 7dp 实底，禁用时整体切到低对比禁用底。
        RippleDrawable stopBackground = buttonBackground(Color.WHITE, colors.solidButtonText, 7, 0);
        stopBackground.setTintList(buttonColors(colors.solidRedSurface, colors.disabledSurface));
        stop.setBackground(stopBackground);
    }

    private GradientDrawable rounded(int color, int radiusDp) {
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(color);
        shape.setCornerRadius(radiusDp * getResources().getDisplayMetrics().density);
        return shape;
    }

    /**
     * 顶/底栏用同一底色 + 单边 1dp 分隔线，不新增分隔视图：描边层向其余三边各外移
     * 1dp，把多余的三条边裁出视图，只保留朝舞台方向的一条线。
     */
    private Drawable barBackground(int surface, int border, boolean dividerAtBottom) {
        GradientDrawable base = rounded(surface, 0);
        GradientDrawable line = rounded(Color.TRANSPARENT, 0);
        line.setStroke(dp(1), border);
        LayerDrawable layered = new LayerDrawable(new Drawable[]{base, line});
        int stroke = dp(1);
        if (dividerAtBottom) {
            layered.setLayerInset(1, -stroke, -stroke, -stroke, 0);
        } else {
            layered.setLayerInset(1, -stroke, 0, -stroke, -stroke);
        }
        return layered;
    }

    private RippleDrawable buttonBackground(int surface, int text, int radiusDp, int stroke) {
        ColorStateList ripple = ColorStateList.valueOf(0x1F000000 | (text & 0xFFFFFF));
        GradientDrawable shape = rounded(surface, radiusDp);
        if (stroke != 0) shape.setStroke(dp(1), stroke);
        return new RippleDrawable(ripple, shape, null);
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    private static ColorStateList buttonColors(int enabled, int disabled) {
        return new ColorStateList(new int[][]{{-android.R.attr.state_enabled}, {}}, new int[]{disabled, enabled});
    }

    private static void setText(TextView view, CharSequence text) {
        if (!TextUtils.equals(view.getText(), text)) view.setText(text);
    }

    private void bindAvailableCanvas() {
        if (canvas.isAvailable()) bindSink(canvas.getSurfaceTexture(), canvas.getWidth(), canvas.getHeight());
    }

    private void bindSink(SurfaceTexture texture, int width, int height) {
        if (!started || isFinishing() || display == null || width <= 0 || height <= 0) return;
        VirtualDisplayRenderer current = application.renderer();
        if (current == null) return;
        if (surfaceRenderer != null && surfaceRenderer != current) {
            replaceCanvas(surfaceRenderer);
            return;
        }
        if (requestedTexture == texture && sinkOwner == lifecycleIdentity) return;
        surfaceRenderer = current;
        requestedTexture = texture;
        sinkOwner = lifecycleIdentity;
        surfaceRenderer.setSink(SINK, texture, width, height);
    }

    private void replaceCanvas(VirtualDisplayRenderer previous) {
        TextureView oldCanvas = canvas;
        // 旧窗口的迟到回调只找旧渲染器。新渲染器获得一张独立纹理。
        oldCanvas.setSurfaceTextureListener(new TextureView.SurfaceTextureListener() {
            @Override public void onSurfaceTextureAvailable(SurfaceTexture texture, int width, int height) {}
            @Override public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int width, int height) {}
            @Override public void onSurfaceTextureUpdated(SurfaceTexture texture) {}
            @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
                return previous.clearSinkAndRelease(SINK, texture);
            }
        });
        clearSink();
        surfaceRenderer = null;
        canvas = new TextureView(this);
        canvas.setId(oldCanvas.getId());
        canvas.setImportantForAccessibility(oldCanvas.getImportantForAccessibility());
        canvas.setSurfaceTextureListener(this);
        FrameLayout frame = (FrameLayout) canvasFrame;
        FrameLayout.LayoutParams layout = (FrameLayout.LayoutParams) oldCanvas.getLayoutParams();
        int index = frame.indexOfChild(oldCanvas);
        frame.removeView(oldCanvas);
        frame.addView(canvas, index >= 0 ? index : 0, layout);
    }

    private void clearSink() {
        requestedTexture = null;
        if (sinkOwner == lifecycleIdentity) {
            sinkOwner = null;
            // 销毁回调仍需要知道这张纹理最后交给了哪个渲染器。
            if (surfaceRenderer != null) surfaceRenderer.clearSink(SINK);
        }
    }

    @Override public void onSurfaceTextureAvailable(SurfaceTexture texture, int width, int height) {
        bindSink(texture, width, height);
    }

    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int width, int height) {
        if (requestedTexture == texture && sinkOwner == lifecycleIdentity) {
            surfaceRenderer.resizeSink(SINK, width, height);
        } else {
            bindSink(texture, width, height);
        }
    }

    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
        VirtualDisplayRenderer renderer = surfaceRenderer;
        if (sinkOwner == lifecycleIdentity) sinkOwner = null;
        surfaceRenderer = null;
        requestedTexture = null;
        return renderer == null || renderer.clearSinkAndRelease(SINK, texture);
    }

    @Override public void onSurfaceTextureUpdated(SurfaceTexture texture) {}
}
