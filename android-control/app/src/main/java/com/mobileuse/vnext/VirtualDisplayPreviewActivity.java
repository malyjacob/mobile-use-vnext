package com.mobileuse.vnext;

import android.app.Activity;
import android.content.Intent;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.SurfaceTexture;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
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
        if (!available) clearSink();
        canvasFrame.setVisibility(available ? View.VISIBLE : View.GONE);
        empty.setVisibility(available ? View.GONE : View.VISIBLE);
        pip.setEnabled(available);
        stop.setVisibility(available ? View.VISIBLE : View.GONE);
        stop.setEnabled(available && state.backgroundRunning && !state.stopPending);
        stop.setText(state.stopPending ? R.string.overlay_stopping : R.string.stop_operation);
        setText(headerStatus, state.compactStatus());
        setText(status, state.compactStatus());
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
        if (display == null || display.width <= 0 || display.height <= 0) return;
        int availableWidth = stage.getWidth() - stage.getPaddingLeft() - stage.getPaddingRight();
        int availableHeight = stage.getHeight() - stage.getPaddingTop() - stage.getPaddingBottom();
        if (availableWidth <= 0 || availableHeight <= 0) return;
        double scale = Math.min(availableWidth / (double) display.width, availableHeight / (double) display.height);
        int width = Math.max(1, (int) Math.round(display.width * scale));
        int height = Math.max(1, (int) Math.round(display.height * scale));
        FrameLayout.LayoutParams layout = (FrameLayout.LayoutParams) canvasFrame.getLayoutParams();
        if (layout.width == width && layout.height == height) return;
        layout.width = width;
        layout.height = height;
        canvasFrame.setLayoutParams(layout);
    }

    private void applyChrome(ControlState state) {
        boolean dark = ThemePreference.isDark(this);
        String tone = ControlTone.tone(state);
        if (dark == chromeDark && tone.equals(chromeTone)) return;
        chromeTone = tone;
        chromeDark = dark;
        OverlayPalette.Colors colors = OverlayPalette.of(dark, tone, false);
        OverlayPalette.Colors disabled = OverlayPalette.of(dark, tone, true);
        root.setBackgroundColor(colors.buttonSurface);
        getWindow().setBackgroundDrawable(new ColorDrawable(colors.buttonSurface));
        WindowInsetsController controller = getWindow().getInsetsController();
        if (controller != null) controller.setSystemBarsAppearance(dark ? 0 : LIGHT_BARS, LIGHT_BARS);
        findViewById(R.id.preview_activity_topbar).setBackgroundColor(colors.surface);
        findViewById(R.id.preview_activity_bottom).setBackgroundColor(colors.surface);
        findViewById(R.id.preview_activity_tone_dot).setBackground(rounded(colors.accent, 7));
        canvasFrame.setBackground(rounded(Color.BLACK, 12));
        findViewById(R.id.preview_activity_empty_card).setBackground(rounded(colors.surface, 14));
        TextView title = findViewById(R.id.preview_activity_title);
        TextView emptyTitle = findViewById(R.id.preview_activity_empty_title);
        TextView readOnly = findViewById(R.id.preview_activity_read_only);
        title.setTextColor(colors.primaryText);
        emptyTitle.setTextColor(colors.primaryText);
        status.setTextColor(colors.primaryText);
        headerStatus.setTextColor(colors.secondaryText);
        emptyDetail.setTextColor(colors.secondaryText);
        readOnly.setTextColor(colors.secondaryText);

        ImageView back = findViewById(R.id.preview_activity_back);
        back.setImageTintList(ColorStateList.valueOf(colors.buttonText));
        back.setBackground(buttonBackground(colors.buttonSurface, colors.buttonText));
        Button returnButton = findViewById(R.id.preview_activity_return);
        returnButton.setTextColor(colors.buttonText);
        returnButton.setBackground(buttonBackground(colors.buttonSurface, colors.buttonText));
        ColorStateList pipText = buttonColors(colors.buttonText, disabled.stopText);
        pip.setTextColor(pipText);
        pip.setCompoundDrawableTintList(pipText);
        pip.setBackground(buttonBackground(colors.buttonSurface, colors.buttonText));
        stop.setTextColor(buttonColors(colors.stopText, disabled.stopText));
        RippleDrawable stopBackground = buttonBackground(Color.WHITE, colors.stopText);
        stopBackground.setTintList(buttonColors(colors.stopSurface, disabled.stopSurface));
        stop.setBackground(stopBackground);
    }

    private GradientDrawable rounded(int color, int radiusDp) {
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(color);
        shape.setCornerRadius(radiusDp * getResources().getDisplayMetrics().density);
        return shape;
    }

    private RippleDrawable buttonBackground(int surface, int text) {
        ColorStateList ripple = ColorStateList.valueOf(0x1F000000 | (text & 0xFFFFFF));
        return new RippleDrawable(ripple, rounded(surface, 10), null);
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
        frame.removeView(oldCanvas);
        frame.addView(canvas, layout);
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
