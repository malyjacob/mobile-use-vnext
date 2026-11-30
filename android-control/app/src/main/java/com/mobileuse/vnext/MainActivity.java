package com.mobileuse.vnext;

import android.Manifest;
import android.animation.ValueAnimator;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.NotificationManager;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Insets;
import android.graphics.drawable.ColorDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;
import android.text.TextUtils;
import android.util.Log;
import android.util.TypedValue;
import android.view.ContextThemeWrapper;
import android.view.Display;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.webkit.ConsoleMessage;
import android.webkit.JsPromptResult;
import android.webkit.JsResult;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.TextView;
import android.widget.Toast;
import android.window.OnBackInvokedCallback;
import android.window.OnBackInvokedDispatcher;

import org.json.JSONObject;

/** Main-display WebView shell with an independent native status and STOP surface. */
public final class MainActivity extends Activity {
    static final String ACTION_OPEN_MESSAGE_CENTER = "com.mobileuse.vnext.OPEN_MESSAGE_CENTER";
    static final String ACTION_OPEN_MESSAGE = "com.mobileuse.vnext.OPEN_MESSAGE";
    static final String EXTRA_MESSAGE_ID = "com.mobileuse.vnext.EXTRA_MESSAGE_ID";
    private static final String TAG = "MainActivity";
    private static final String PENDING_ROUTE = "pendingNavigationRoute";
    private static final int CONTROL_NOTIFICATION_PERMISSION = 1;
    private static final int MESSAGE_NOTIFICATION_PERMISSION = 2;
    private static final int SAFE_INSET_TYPES = WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout();
    private static final int SYSTEM_BAR_APPEARANCE = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
            | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;

    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private final Object lifecycleIdentity = new Object();
    private final ControlApplication.Listener listener = this::render;
    private final OnBackInvokedCallback webBack = () -> sendControlUi("back", "");
    private ControlApplication application;
    private FrameLayout root;
    private View fallback;
    private TextView fallbackBadge;
    private TextView fallbackPrimary;
    private TextView fallbackDetail;
    private Button fallbackStop;
    private Button fallbackStart;
    private Button fallbackReload;
    private WebView webView;
    private AlertDialog primaryConfirmation;
    private Insets safeInsets = Insets.NONE;
    private boolean started;
    private boolean destroyed;
    private boolean webReady;
    private boolean webFailed;
    private boolean canGoBackFromJs;
    private boolean backRegistered;
    private boolean resolvedDark;
    private int backgroundColor;
    private String pendingNavigationRoute;
    private String lastSnapshotJson;

    @Override public void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ensurePrimaryDisplay("onCreate")) {
            return;
        }
        getWindow().setDecorFitsSystemWindows(false);
        setContentView(R.layout.activity_main);
        application = (ControlApplication) getApplication();
        root = findViewById(R.id.root);
        fallback = findViewById(R.id.native_fallback_layer);
        fallbackBadge = findViewById(R.id.fallback_badge);
        fallbackPrimary = findViewById(R.id.fallback_primary);
        fallbackDetail = findViewById(R.id.fallback_detail);
        fallbackStop = findViewById(R.id.fallback_stop);
        fallbackStart = findViewById(R.id.fallback_start);
        fallbackReload = findViewById(R.id.fallback_reload);
        fallbackStop.setOnClickListener(view -> requestStop());
        fallbackStart.setOnClickListener(view -> startBackground());
        fallbackReload.setOnClickListener(view -> loadWebView());
        bindInsets();
        applyTheme(getResources().getConfiguration());
        if (savedInstanceState == null) {
            consumeNavigationIntent(getIntent());
        } else {
            pendingNavigationRoute = savedInstanceState.getString(PENDING_ROUTE);
        }
        showFallback(false);
        if (!application.state().backgroundRunning) {
            startBackground();
        }
        // Initialize Chromium after the first traversal has drawn the native controls.
        root.postOnAnimation(() -> root.post(this::loadWebView));
    }

    @Override protected void onStart() {
        super.onStart();
        if (!ensurePrimaryDisplay("onStart") || application == null) {
            return;
        }
        started = true;
        application.reportMainActivityVisibility(lifecycleIdentity, true);
        if (webReady) {
            presentReadyPage();
        }
        application.subscribe(listener);
    }

    @Override protected void onResume() {
        super.onResume();
        if (!ensurePrimaryDisplay("onResume") || application == null) {
            return;
        }
        refreshLocalState();
    }

    @Override protected void onStop() {
        started = false;
        unregisterBackCallback();
        dismissPrimaryConfirmation();
        if (application != null) {
            application.unsubscribe(listener);
            application.reportMainActivityVisibility(lifecycleIdentity, false);
        }
        super.onStop();
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        if (!ensurePrimaryDisplay("onNewIntent") || application == null) {
            return;
        }
        setIntent(intent);
        consumeNavigationIntent(intent);
    }

    @Override protected void onSaveInstanceState(Bundle outState) {
        super.onSaveInstanceState(outState);
        outState.putString(PENDING_ROUTE, pendingNavigationRoute);
    }

    @Override public void onConfigurationChanged(Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        if (!ensurePrimaryDisplay("onConfigurationChanged") || root == null) {
            return;
        }
        boolean wasDark = resolvedDark;
        applyTheme(newConfig);
        if (wasDark != resolvedDark && primaryConfirmation != null) {
            dismissPrimaryConfirmation();
            selectMode(ServiceClient.MODE_PRIMARY);
        }
        pushConfig(newConfig);
        pushCurrentSnapshot();
    }

    @Override public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) {
            ensurePrimaryDisplay("onWindowFocusChanged");
        }
    }

    @Override protected void onDestroy() {
        destroyed = true;
        unregisterBackCallback();
        destroyWebView(false);
        dismissPrimaryConfirmation();
        if (application != null) {
            application.unsubscribe(listener);
            application.reportMainActivityVisibility(lifecycleIdentity, false);
        }
        super.onDestroy();
    }

    private boolean ensurePrimaryDisplay(String lifecycleEvent) {
        if (PrimaryDisplayUi.isPrimary(this)) {
            return true;
        }
        Display display = getDisplay();
        Log.e(TAG, "Control UI left the primary display during " + lifecycleEvent
                + " (displayId=" + (display == null ? "none" : display.getDisplayId())
                + "); finishing task without reopening");
        finishAndRemoveTask();
        return false;
    }

    private void loadWebView() {
        if (destroyed || isFinishing()) {
            return;
        }
        unregisterBackCallback();
        destroyWebView(false);
        showFallback(false);
        View placeholder = root.findViewById(R.id.control_webview);
        if (placeholder != null) {
            root.removeView(placeholder);
        }
        try {
            WebView view = new WebView(this);
            webView = view;
            view.setId(R.id.control_webview);
            view.setSaveEnabled(false);
            view.setBackgroundColor(backgroundColor);
            view.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS);
            configureWebSettings(view.getSettings());
            view.setWebViewClient(new WebAssetInterceptor(getAssets(), this::onMainFrameError, this::onRendererExit));
            view.setWebChromeClient(new QuietChromeClient());
            view.addJavascriptInterface(new ControlBridge(this, application, view), ControlBridge.NAME);
            root.addView(view, 0, new FrameLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
            view.loadUrl(WebAssetInterceptor.ENTRY_URL);
        } catch (RuntimeException unavailable) {
            // The system WebView provider can be unavailable even when the activity starts normally.
            DiagnosticLog.event(DiagnosticLog.Event.WEBVIEW_MAIN_FRAME_ERROR, null, "asset_error");
            destroyWebView(false);
            showFallback(true);
        }
    }

    @SuppressWarnings("deprecation")
    private static void configureWebSettings(WebSettings settings) {
        settings.setJavaScriptEnabled(true);
        // The page applies the system font scale from ControlUI.config.
        settings.setTextZoom(100);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setAllowFileAccessFromFileURLs(false);
        settings.setAllowUniversalAccessFromFileURLs(false);
        settings.setDomStorageEnabled(false);
        settings.setDatabaseEnabled(false);
        settings.setGeolocationEnabled(false);
        settings.setJavaScriptCanOpenWindowsAutomatically(false);
        settings.setSupportMultipleWindows(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setSaveFormData(false);
        WebView.setWebContentsDebuggingEnabled(false);
        if (Build.VERSION.SDK_INT >= 33) {
            settings.setAlgorithmicDarkeningAllowed(false);
        }
    }

    private static final class QuietChromeClient extends WebChromeClient {
        @Override public boolean onJsAlert(WebView view, String url, String message, JsResult result) {
            result.cancel();
            return true;
        }

        @Override public boolean onJsConfirm(WebView view, String url, String message, JsResult result) {
            result.cancel();
            return true;
        }

        @Override public boolean onJsPrompt(WebView view, String url, String message, String defaultValue,
                JsPromptResult result) {
            result.cancel();
            return true;
        }

        @Override public boolean onConsoleMessage(ConsoleMessage message) {
            return true;
        }
    }

    private void onMainFrameError(WebView source, String code) {
        mainHandler.post(() -> {
            if (destroyed || source != webView || webFailed) {
                return;
            }
            DiagnosticLog.event(DiagnosticLog.Event.WEBVIEW_MAIN_FRAME_ERROR, null, code);
            showFallback(true);
        });
    }

    private void onRendererExit(WebView source, boolean crashed) {
        if (source != webView) {
            return;
        }
        DiagnosticLog.event(DiagnosticLog.Event.WEBVIEW_RENDER_GONE, null, crashed ? "crashed" : "oom_killed");
        unregisterBackCallback();
        destroyWebView(true);
        showFallback(true);
    }

    private void destroyWebView(boolean rendererGone) {
        WebView oldView = webView;
        webView = null;
        webReady = false;
        canGoBackFromJs = false;
        lastSnapshotJson = null;
        if (oldView == null) {
            return;
        }
        if (!rendererGone) {
            oldView.removeJavascriptInterface(ControlBridge.NAME);
            oldView.stopLoading();
        }
        if (oldView.getParent() == root) {
            root.removeView(oldView);
        }
        oldView.destroy();
    }

    private void showFallback(boolean failed) {
        webFailed = failed;
        webReady = false;
        canGoBackFromJs = false;
        unregisterBackCallback();
        dismissPrimaryConfirmation();
        if (webView != null) {
            webView.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS);
        }
        fallback.animate().cancel();
        fallback.setAlpha(1f);
        fallback.setVisibility(View.VISIBLE);
        fallback.requestApplyInsets();
        fallbackBadge.setText(failed ? R.string.fallback_error : R.string.fallback_loading);
        fallbackReload.setVisibility(failed ? View.VISIBLE : View.GONE);
        renderFallback(application.state());
    }

    private void hideFallback() {
        if (fallback.getVisibility() != View.VISIBLE) {
            return;
        }
        if (ValueAnimator.areAnimatorsEnabled()) {
            fallback.animate().alpha(0f).setDuration(160).withEndAction(this::finishHidingFallback).start();
        } else {
            finishHidingFallback();
        }
    }

    private void finishHidingFallback() {
        if (webView != null && webReady && !webFailed) {
            fallback.setVisibility(View.GONE);
            webView.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_AUTO);
            updateBackCallback();
        }
    }

    private void renderFallback(ControlState state) {
        setTextIfChanged(fallbackPrimary, state.primaryText());
        setTextIfChanged(fallbackDetail, connectionLine(state));
        fallbackStop.setVisibility(state.backgroundRunning ? View.VISIBLE : View.GONE);
        fallbackStop.setEnabled(state.backgroundRunning && !state.stopPending);
        fallbackStart.setVisibility(state.backgroundRunning ? View.GONE : View.VISIBLE);
        fallbackStart.setEnabled(!state.backgroundRunning);
    }

    /** 回退层副文案：标题与详情都可能为空，避免把 {@code null} 拼进界面。 */
    private static String connectionLine(ControlState state) {
        if (state.connectionTitle == null) {
            return state.connectionDetail == null ? "" : state.connectionDetail;
        }
        return state.connectionDetail == null
                ? state.connectionTitle : state.connectionTitle + "\n" + state.connectionDetail;
    }

    private static void setTextIfChanged(TextView view, String value) {
        if (!TextUtils.equals(view.getText(), value)) {
            view.setText(value);
        }
    }

    private void bindInsets() {
        root.setOnApplyWindowInsetsListener((view, insets) -> {
            Insets current = insets.getInsets(SAFE_INSET_TYPES);
            if (!current.equals(safeInsets)) {
                safeInsets = current;
                pushConfig(getResources().getConfiguration());
            }
            return insets;
        });
        fallback.setOnApplyWindowInsetsListener((view, insets) -> {
            applyFallbackPadding(insets.getInsets(SAFE_INSET_TYPES));
            return WindowInsets.CONSUMED;
        });
        root.requestApplyInsets();
    }

    private void applyFallbackPadding(Insets insets) {
        int horizontal = dp(24);
        fallback.setPadding(insets.left + horizontal, insets.top + dp(16),
                insets.right + horizontal, insets.bottom + dp(16));
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    private void applyTheme(Configuration config) {
        resolvedDark = ThemePreference.isDark(this, config);
        TypedValue background = new TypedValue();
        themedContext().getTheme().resolveAttribute(android.R.attr.colorBackground, background, true);
        backgroundColor = background.data;
        getWindow().setBackgroundDrawable(new ColorDrawable(backgroundColor));
        WindowInsetsController controller = getWindow().getInsetsController();
        if (controller != null) {
            controller.setSystemBarsAppearance(resolvedDark ? 0 : SYSTEM_BAR_APPEARANCE, SYSTEM_BAR_APPEARANCE);
        }
        root.setBackgroundColor(backgroundColor);
        if (webView != null) {
            webView.setBackgroundColor(backgroundColor);
        }
        fallback.setBackgroundColor(backgroundColor);
        OverlayPalette.Colors colors = OverlayPalette.of(resolvedDark, OverlayPalette.TONE_NEUTRAL, false);
        OverlayPalette.Colors disabled = OverlayPalette.of(resolvedDark, OverlayPalette.TONE_NEUTRAL, true);
        fallbackBadge.setTextColor(colors.secondaryText);
        fallbackPrimary.setTextColor(colors.primaryText);
        fallbackDetail.setTextColor(colors.secondaryText);
        fallbackBadge.setTextSize(14);
        fallbackPrimary.setTextSize(23);
        fallbackDetail.setTextSize(16);
        styleFallbackButton(fallbackStop, colors.stopSurface, colors.stopText, disabled);
        styleFallbackButton(fallbackStart, colors.buttonSurface, colors.primaryText, disabled);
        styleFallbackButton(fallbackReload, colors.buttonSurface, colors.primaryText, disabled);
        applyFallbackPadding(safeInsets);
        root.requestApplyInsets();
    }

    private void styleFallbackButton(Button button, int surface, int text, OverlayPalette.Colors disabled) {
        int[][] states = {{-android.R.attr.state_enabled}, {}};
        button.setBackgroundTintList(new ColorStateList(states, new int[]{disabled.stopSurface, surface}));
        button.setTextColor(new ColorStateList(states, new int[]{disabled.stopText, text}));
        button.setTextSize(16);
        button.setMinHeight(dp(48));
    }

    private ContextThemeWrapper themedContext() {
        return new ContextThemeWrapper(this, resolvedDark ? R.style.AppThemeDark : R.style.AppThemeLight);
    }

    void onPageReady(WebView source) {
        if (destroyed || isFinishing() || source != webView || webFailed || webReady) {
            return;
        }
        webReady = true;
        if (started) {
            presentReadyPage();
        }
    }

    private void presentReadyPage() {
        pushConfig(getResources().getConfiguration());
        // A new WebView starts with no sent snapshot, so its first snapshot always goes out.
        pushCurrentSnapshot();
        flushPendingNavigation();
        hideFallback();
        updateBackCallback();
    }

    private void consumeNavigationIntent(Intent intent) {
        if (intent == null) {
            return;
        }
        String action = intent.getAction();
        if (ACTION_OPEN_MESSAGE_CENTER.equals(action)) {
            pendingNavigationRoute = "/messages";
        } else if (ACTION_OPEN_MESSAGE.equals(action)) {
            String id = intent.getStringExtra(EXTRA_MESSAGE_ID);
            pendingNavigationRoute = ControlBridge.isMessageId(id) && application.messages().find(id) != null
                    ? "/messages/" + id : "/messages";
        }
        flushPendingNavigation();
    }

    private void flushPendingNavigation() {
        if (pendingNavigationRoute != null && sendControlUi("navigate", JSONObject.quote(pendingNavigationRoute))) {
            pendingNavigationRoute = null;
        }
    }

    boolean canHandleBridgeCommand(WebView source) {
        return source == webView && canSendControlUi();
    }

    void setCanGoBackFromJs(WebView source, boolean enabled) {
        if (source == webView && !webFailed && !destroyed) {
            canGoBackFromJs = enabled;
            updateBackCallback();
        }
    }

    private void updateBackCallback() {
        if (!canSendControlUi() || !canGoBackFromJs || primaryConfirmation != null
                || fallback.getVisibility() == View.VISIBLE) {
            unregisterBackCallback();
        } else if (!backRegistered) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, webBack);
            backRegistered = true;
        }
    }

    private void unregisterBackCallback() {
        if (backRegistered) {
            getOnBackInvokedDispatcher().unregisterOnBackInvokedCallback(webBack);
            backRegistered = false;
        }
    }

    private void render(ControlState state) {
        if (fallback.getVisibility() == View.VISIBLE) {
            renderFallback(state);
        }
        pushSnapshot(state);
    }

    void pushCurrentSnapshot() {
        pushSnapshot(application.state());
    }

    private void pushSnapshot(ControlState state) {
        if (!canSendControlUi()) {
            return;
        }
        String json = UiSnapshotCodec.snapshotJson(UiSnapshotMapper.map(this, state, application.messages()));
        if (!json.equals(lastSnapshotJson) && sendControlUi("snapshot", json)) {
            lastSnapshotJson = json;
        }
    }

    private void pushConfig(Configuration configuration) {
        if (!canSendControlUi()) {
            return;
        }
        float density = getResources().getDisplayMetrics().density;
        String json = "{\"themeMode\":" + JSONObject.quote(ThemePreference.read(this))
                + ",\"resolvedDark\":" + resolvedDark + ",\"fontScale\":" + configuration.fontScale
                + ",\"reducedMotion\":" + !ValueAnimator.areAnimatorsEnabled()
                + ",\"insets\":{\"top\":" + safeInsets.top / density + ",\"right\":" + safeInsets.right / density
                + ",\"bottom\":" + safeInsets.bottom / density + ",\"left\":" + safeInsets.left / density + "}}";
        sendControlUi("config", json);
    }

    private boolean canSendControlUi() {
        return started && webReady && webView != null && !webFailed && !destroyed && !isFinishing();
    }

    boolean sendControlUi(String method, String json) {
        if (!canSendControlUi()) {
            return false;
        }
        // Method names are fixed Java literals; the argument is JSON or empty for back().
        webView.evaluateJavascript("window.ControlUI?." + method + "?.(" + json + ");", null);
        return true;
    }

    void showToast(String text) {
        if (!sendControlUi("toast", JSONObject.quote(text))) {
            Toast.makeText(this, text, Toast.LENGTH_SHORT).show();
        }
    }

    void startBackground() {
        if (application.state().backgroundRunning) {
            return;
        }
        try {
            startForegroundService(new Intent(this, ControlService.class).setAction(ControlService.ACTION_START));
        } catch (IllegalStateException | SecurityException unavailable) {
            showToast("无法启动后台服务");
        }
    }

    void requestStop() {
        ControlState state = application.state();
        if (state.backgroundRunning && !state.stopPending) {
            startService(new Intent(this, ControlService.class).setAction(ControlService.ACTION_STOP));
        }
    }

    void selectMode(String mode) {
        ControlState state = application.state();
        if (!state.backgroundRunning || mode.equals(state.selectedMode) || primaryConfirmation != null) {
            return;
        }
        if (ServiceClient.MODE_VIRTUAL.equals(mode)) {
            submitMode(ServiceClient.MODE_VIRTUAL);
            return;
        }
        AlertDialog dialog = new AlertDialog.Builder(themedContext())
                .setTitle(R.string.primary_confirmation_title)
                .setMessage(R.string.primary_confirmation_detail)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(R.string.use_primary, (confirmed, which) -> {
                    if (canSendControlUi() && application.state().backgroundRunning
                            && ensurePrimaryDisplay("confirmPrimaryMode")) {
                        submitMode(ServiceClient.MODE_PRIMARY);
                    }
                }).create();
        dialog.setOnDismissListener(dismissed -> {
            if (primaryConfirmation == dialog) {
                primaryConfirmation = null;
                updateBackCallback();
            }
        });
        primaryConfirmation = dialog;
        unregisterBackCallback();
        dialog.show();
    }

    private void dismissPrimaryConfirmation() {
        if (primaryConfirmation != null) {
            primaryConfirmation.dismiss();
            primaryConfirmation = null;
        }
    }

    private void submitMode(String mode) {
        try {
            startForegroundService(ControlService.selectModeIntent(this, mode));
        } catch (IllegalStateException | SecurityException unavailable) {
            showToast("无法切换屏幕模式");
        }
    }

    void setThemeMode(String mode) {
        ThemePreference.write(this, mode);
        Configuration config = getResources().getConfiguration();
        applyTheme(config);
        pushConfig(config);
        pushCurrentSnapshot();
        refreshRunningService();
    }

    /** 持久化虚拟屏实时预览开关，并通知运行中的控制服务刷新或收回预览窗口。 */
    void setPreviewEnabled(boolean enabled) {
        if (PreviewPreference.isEnabled(this) == enabled) {
            return;
        }
        PreviewPreference.setEnabled(this, enabled);
        pushCurrentSnapshot();
        ControlState state = application.state();
        if (!state.backgroundRunning) {
            return;
        }
        try {
            startService(new Intent(this, ControlService.class)
                    .setAction(enabled ? ControlService.ACTION_SHOW_PREVIEW : ControlService.ACTION_REFRESH));
        } catch (IllegalStateException | SecurityException unavailable) {
            showToast("无法更新预览状态");
        }
    }

    /** 校验准入后打开驻留主屏的独立虚拟屏预览页。 */
    void openVirtualDisplayPreview() {
        if (!ensurePrimaryDisplay("openVirtualDisplayPreview")) {
            return;
        }
        ControlState state = application.state();
        if (!PreviewLogic.canEnterPreviewPage(PreviewPreference.isEnabled(this),
                state.selectedMode, state.display != null)) {
            showToast("当前不可进入虚拟屏预览");
            return;
        }
        startActivity(new Intent(this, VirtualDisplayPreviewActivity.class));
    }

    private void refreshLocalState() {
        pushConfig(getResources().getConfiguration());
        render(application.state());
        refreshRunningService();
    }

    void refreshRunningService() {
        if (application.state().backgroundRunning) {
            startService(new Intent(this, ControlService.class).setAction(ControlService.ACTION_REFRESH));
        }
    }

    void openOverlaySettings() {
        PrimaryDisplayUi.open(this, new Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
                Uri.parse("package:" + getPackageName())));
    }

    void openNotificationSettings(String channelId) {
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) {
            openNotificationSettingsPage(channelId);
        } else {
            int request = ControlService.CHANNEL_ID.equals(channelId)
                    ? CONTROL_NOTIFICATION_PERMISSION : MESSAGE_NOTIFICATION_PERMISSION;
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, request);
        }
    }

    @Override public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (application == null || (requestCode != CONTROL_NOTIFICATION_PERMISSION
                && requestCode != MESSAGE_NOTIFICATION_PERMISSION)) {
            return;
        }
        refreshLocalState();
        if (grantResults.length == 0) {
            return;
        }
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) {
            openNotificationSettingsPage(requestCode == CONTROL_NOTIFICATION_PERMISSION
                    ? ControlService.CHANNEL_ID : ControlService.CHANNEL_ID_MESSAGES);
        } else if (!shouldShowRequestPermissionRationale(Manifest.permission.POST_NOTIFICATIONS)) {
            openNotificationSettingsPage(null);
        }
    }

    private void openNotificationSettingsPage(String channelId) {
        NotificationManager manager = getSystemService(NotificationManager.class);
        boolean channelExists = channelId != null && manager.getNotificationChannel(channelId) != null;
        Intent settings = new Intent(channelExists
                ? Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS : Settings.ACTION_APP_NOTIFICATION_SETTINGS);
        settings.putExtra(Settings.EXTRA_APP_PACKAGE, getPackageName());
        if (channelExists) {
            settings.putExtra(Settings.EXTRA_CHANNEL_ID, channelId);
        }
        PrimaryDisplayUi.open(this, settings);
    }
}
