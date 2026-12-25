package com.mobileuse.vnext;

import android.Manifest;
import android.animation.ValueAnimator;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.NotificationManager;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.graphics.Insets;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.graphics.drawable.StateListDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.PersistableBundle;
import android.os.SystemClock;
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

import java.io.File;
import java.io.IOException;
import java.io.OutputStream;
import java.time.Instant;
import java.time.ZoneOffset;
import java.time.format.DateTimeFormatter;
import java.util.regex.Pattern;

import rikka.shizuku.Shizuku;

/** Main-display WebView shell with an independent native status and STOP surface. */
public final class MainActivity extends Activity {
    static final String ACTION_OPEN_MESSAGE_CENTER = "com.mobileuse.vnext.OPEN_MESSAGE_CENTER";
    static final String ACTION_OPEN_MESSAGE = "com.mobileuse.vnext.OPEN_MESSAGE";
    static final String EXTRA_MESSAGE_ID = "com.mobileuse.vnext.EXTRA_MESSAGE_ID";
    private static final String TAG = "MainActivity";
    private static final String PENDING_ROUTE = "pendingNavigationRoute";
    private static final int CONTROL_NOTIFICATION_PERMISSION = 1;
    private static final int MESSAGE_NOTIFICATION_PERMISSION = 2;
    private static final int SHIZUKU_PERMISSION_REQUEST = 0x5348;
    private static final int REQ_EXPORT_LOGS = 0x4C47;
    private static final DateTimeFormatter EXPORT_FILE_TIME =
            DateTimeFormatter.ofPattern("yyyyMMdd'T'HHmmss'Z'").withZone(ZoneOffset.UTC);
    private static final long ACCESS_TOKEN_WAIT_MS = 8000L;
    private static final long BACKGROUND_START_COALESCE_MS = 1000L;
    private static final Pattern ACCESS_TOKEN_FORMAT = Pattern.compile("[0-9a-f]{64}");
    private static final int SAFE_INSET_TYPES = WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout();
    private static final int SYSTEM_BAR_APPEARANCE = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
            | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;

    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private final Object lifecycleIdentity = new Object();
    private final ControlApplication.Listener listener = this::render;
    private final OnBackInvokedCallback webBack = () -> sendControlUi("back", "");
    private final Shizuku.OnRequestPermissionResultListener shizukuPermissionListener =
            this::onShizukuPermissionResult;
    private final ControlApplication.AccessTokenListener accessTokenListener =
            this::onAccessTokenDelivered;
    private final Runnable accessTokenTimeout = this::onAccessTokenTimeout;
    private ControlApplication application;
    private FrameLayout root;
    private View fallback;
    private TextView fallbackBadge;
    private TextView fallbackPrimary;
    private TextView fallbackDetail;
    private TextView fallbackSelfDeploy;
    private Button fallbackStop;
    private Button fallbackShutdown;
    private Button fallbackStart;
    private Button fallbackReload;
    private WebView webView;
    private AlertDialog primaryConfirmation;
    private AlertDialog shutdownConfirmation;
    private Insets safeInsets = Insets.NONE;
    private boolean started;
    private boolean destroyed;
    private boolean webReady;
    private boolean webFailed;
    private boolean canGoBackFromJs;
    private boolean backRegistered;
    private boolean resolvedDark;
    private boolean shizukuPermissionListenerRegistered;
    private boolean exportingLogs;
    private boolean suppressNextAutoStartForExport;
    private int backgroundColor;
    private String pendingNavigationRoute;
    private String lastSnapshotJson;
    private long lastBackgroundStartElapsed = -1L;
    // 页面请求与 Service 回传共享的单调序号闸门；迟到/取消后的明文一律丢弃。
    private final AccessTokenRequestGate accessTokenGate = new AccessTokenRequestGate();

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
        fallbackShutdown = findViewById(R.id.fallback_shutdown);
        fallbackStart = findViewById(R.id.fallback_start);
        fallbackReload = findViewById(R.id.fallback_reload);
        fallbackSelfDeploy = findViewById(R.id.fallback_selfdeploy);
        fallbackStop.setOnClickListener(view -> requestStop());
        fallbackShutdown.setOnClickListener(view -> confirmShutdownBackground());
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
        // 与 startForegroundService() 同一生命周期入口：先同步落盘 background_wanted=true，
        // 再提交启动；页面重建/重复打开由 1s 窗口合并，Service 侧再按代次合并。
        ensureBackgroundStart(false);
        // Initialize Chromium after the first traversal has drawn the native controls.
        root.postOnAnimation(() -> root.post(this::loadWebView));
    }

    @Override protected void onStart() {
        super.onStart();
        if (!ensurePrimaryDisplay("onStart") || application == null) {
            return;
        }
        started = true;
        UpdateCoordinator.get(this).attach(this, pendingNavigationRoute == null);
        application.reportMainActivityVisibility(lifecycleIdentity, true);
        if (suppressNextAutoStartForExport) {
            suppressNextAutoStartForExport = false;
        } else {
            // 用户把 App 带回前台即表达“后台应当运行”；先同步 commit 再合并提交启动。
            ensureBackgroundStart(false);
        }
        application.subscribeAccessToken(accessTokenListener);
        registerShizukuPermissionListener();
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
        UpdateCoordinator.get(this).detach(this);
        unregisterBackCallback();
        dismissPrimaryConfirmation();
        dismissShutdownConfirmation();
        clearPendingAccessToken();
        unregisterShizukuPermissionListener();
        if (application != null) {
            application.unsubscribeAccessToken(accessTokenListener);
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
        if (started) UpdateCoordinator.get(this).focus(this, hasFocus);
    }

    @Override protected void onDestroy() {
        destroyed = true;
        unregisterBackCallback();
        destroyWebView(false);
        dismissPrimaryConfirmation();
        dismissShutdownConfirmation();
        clearPendingAccessToken();
        unregisterShizukuPermissionListener();
        if (application != null) {
            application.unsubscribeAccessToken(accessTokenListener);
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
        dismissShutdownConfirmation();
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
        setTextIfChanged(fallbackSelfDeploy, state.selfDeployLine());
        fallbackStop.setVisibility(state.backgroundRunning ? View.VISIBLE : View.GONE);
        fallbackStop.setEnabled(state.backgroundRunning && !state.stopPending);
        // 「停止操作」只撤当前会话；「关闭后台」停双服务与前台服务，二者不能互相替代。
        fallbackShutdown.setVisibility(state.backgroundRunning ? View.VISIBLE : View.GONE);
        fallbackShutdown.setEnabled(state.backgroundRunning);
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
        fallbackSelfDeploy.setTextColor(colors.secondaryText);
        fallbackBadge.setTextSize(14);
        fallbackPrimary.setTextSize(23);
        fallbackDetail.setTextSize(16);
        fallbackSelfDeploy.setTextSize(13);
        styleFallbackButton(fallbackStop, colors.solidRedSurface, colors.solidButtonText, disabled);
        // 次要入口：关闭后台使用普通按钮底色，视觉上不与红色停止主操作混淆。
        styleFallbackButton(fallbackShutdown, colors.buttonSurface, colors.primaryText,
                colors.borderStrong, disabled);
        styleFallbackButton(fallbackStart, colors.solidBlueSurface, colors.solidButtonText, disabled);
        styleFallbackButton(fallbackReload, colors.buttonSurface, colors.primaryText,
                colors.borderStrong, disabled);
        applyFallbackPadding(safeInsets);
        root.requestApplyInsets();
    }

    private void styleFallbackButton(Button button, int surface, int text, OverlayPalette.Colors disabled) {
        styleFallbackButton(button, surface, text, 0, disabled);
    }

    private void styleFallbackButton(Button button, int surface, int text, int stroke,
            OverlayPalette.Colors disabled) {
        int[][] states = {{-android.R.attr.state_enabled}, {}};
        button.setTextColor(new ColorStateList(states, new int[]{disabled.stopText, text}));
        StateListDrawable background = new StateListDrawable();
        background.addState(new int[]{-android.R.attr.state_enabled},
                fallbackButtonShape(disabled.disabledSurface, 0));
        background.addState(new int[]{}, fallbackButtonShape(surface, stroke));
        ColorStateList ripple = ColorStateList.valueOf(0x1F000000 | (text & 0xFFFFFF));
        button.setBackground(new RippleDrawable(ripple, background, null));
        button.setTextSize(16);
        button.setMinHeight(dp(48));
    }

    private GradientDrawable fallbackButtonShape(int surface, int stroke) {
        GradientDrawable shape = new GradientDrawable();
        shape.setColor(surface);
        shape.setCornerRadius(dp(7));
        if (stroke != 0) {
            shape.setStroke(dp(1), stroke);
        }
        return shape;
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
        UpdateCoordinator.get(this).push();
    }

    private void consumeNavigationIntent(Intent intent) {
        if (intent == null) {
            return;
        }
        String action = intent.getAction();
        if (started && (UpdateDownloadJob.ACTION_ABOUT.equals(action)
                || ACTION_OPEN_MESSAGE_CENTER.equals(action) || ACTION_OPEN_MESSAGE.equals(action))) {
            UpdateCoordinator.get(this).navigation(this);
        }
        if (UpdateDownloadJob.ACTION_ABOUT.equals(action)) {
            pendingNavigationRoute = "/about";
        } else if (ACTION_OPEN_MESSAGE_CENTER.equals(action)) {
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
                || shutdownConfirmation != null || fallback.getVisibility() == View.VISIBLE) {
            unregisterBackCallback();
        } else if (!backRegistered) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, webBack);
            backRegistered = true;
        }
    }

    // Some Android 16 builds still deliver both gestures and keys via the legacy callback.
    // Use exactly the same guard as predictive back. Home and native dialogs stay with Android.
    @SuppressWarnings("deprecation")
    @Override public void onBackPressed() {
        if (backRegistered && sendControlUi("back", "")) return;
        super.onBackPressed();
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
        UpdateCoordinator.get(this).changed();
    }

    boolean updateForeground() {
        return canSendControlUi() && hasWindowFocus() && primaryConfirmation == null
                && shutdownConfirmation == null && fallback.getVisibility() != View.VISIBLE;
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

    /**
     * 唯一后台启动入口：先同步 {@code commit(background_wanted=true)}，再提交前台服务；
     * 1s 窗口内合并重复调用，避免 onCreate/onStart 与页面重建各拉一次。
     */
    private void ensureBackgroundStart(boolean force) {
        if (UpdateCoordinator.get(this).blocksStartup()) return;
        if (destroyed || isFinishing()) {
            return;
        }
        // commit() 必须先于 startForegroundService()：Service 的 onCreate 会立即读该值，
        // apply() 的异步落盘可能让 Service 读到旧 false 并直接 stopSelf()。
        if (!ControlLifecycle.commitBackgroundWanted(this, true)) {
            showToast("无法保存后台启动状态");
            return;
        }
        long now = SystemClock.elapsedRealtime();
        if (!force && lastBackgroundStartElapsed >= 0
                && now - lastBackgroundStartElapsed < BACKGROUND_START_COALESCE_MS) {
            return;
        }
        lastBackgroundStartElapsed = now;
        try {
            startForegroundService(new Intent(this, ControlService.class)
                    .setAction(ControlService.ACTION_START));
        } catch (IllegalStateException | SecurityException unavailable) {
            showToast("无法启动后台服务");
        }
    }

    void startBackground() {
        ensureBackgroundStart(true);
    }

    /**
     * 「关闭后台」只走 startService()（不是 startForegroundService）：请求由 Service
     * 主线程同步落盘 false、递增托管代次并有界停双进程；Activity 不写该偏好。
     */
    void shutdownBackground() {
        clearPendingAccessToken();
        try {
            startService(new Intent(this, ControlService.class)
                    .setAction(ControlService.ACTION_SHUTDOWN_BACKGROUND));
        } catch (IllegalStateException | SecurityException unavailable) {
            showToast("无法关闭后台服务");
        }
    }

    void retrySelfDeploy() {
        ControlState state = application.state();
        if (!state.backgroundRunning) {
            showToast("后台未运行");
            return;
        }
        try {
            startService(new Intent(this, ControlService.class)
                    .setAction(ControlService.ACTION_RETRY_SELF_DEPLOY));
        } catch (IllegalStateException | SecurityException unavailable) {
            showToast("无法重试自部署");
        }
    }

    /** Web 已做二次确认；这里只做本机前提检查并派发串行轮换请求。 */
    void rotateAccessToken() {
        ControlState state = application.state();
        if (!state.backgroundRunning) {
            showToast("后台未运行");
            return;
        }
        if (state.selfDeploy.rotating) {
            return;
        }
        clearPendingAccessToken();
        try {
            startService(new Intent(this, ControlService.class)
                    .setAction(ControlService.ACTION_ROTATE_ACCESS_TOKEN));
        } catch (IllegalStateException | SecurityException unavailable) {
            showToast("无法重新生成接入密钥");
        }
    }

    /**
     * Shizuku 授权必须由 Activity 发起；这里只打开系统/Shizuku 授权请求，
     * 不创建会话、不改变引擎准入。授权结果回调后刷新本地投影并让监督器重评。
     */
    void requestShizukuPermission() {
        try {
            if (!Shizuku.pingBinder()) {
                showToast("Shizuku 服务未运行，请先启动 Shizuku");
                refreshLocalState();
                return;
            }
            if (Shizuku.checkSelfPermission() == PackageManager.PERMISSION_GRANTED) {
                showToast("Shizuku 已授权");
                refreshRunningService();
                return;
            }
            Shizuku.requestPermission(SHIZUKU_PERMISSION_REQUEST);
        } catch (RuntimeException | LinkageError unavailable) {
            showToast("无法请求 Shizuku 授权");
        }
    }

    private void registerShizukuPermissionListener() {
        if (shizukuPermissionListenerRegistered) {
            return;
        }
        try {
            Shizuku.addRequestPermissionResultListener(shizukuPermissionListener);
            shizukuPermissionListenerRegistered = true;
        } catch (RuntimeException | LinkageError unavailable) {
            // Shizuku 未安装/服务未运行时注册可能失败；授权入口会给出受控提示。
        }
    }

    private void unregisterShizukuPermissionListener() {
        if (!shizukuPermissionListenerRegistered) {
            return;
        }
        shizukuPermissionListenerRegistered = false;
        try {
            Shizuku.removeRequestPermissionResultListener(shizukuPermissionListener);
        } catch (RuntimeException | LinkageError unavailable) {
            // 服务已退出时注销失败不影响本机状态。
        }
    }

    private void onShizukuPermissionResult(int requestCode, int grantResult) {
        if (requestCode != SHIZUKU_PERMISSION_REQUEST) {
            return;
        }
        mainHandler.post(() -> {
            if (destroyed) {
                return;
            }
            refreshLocalState();
            // 监督器在 ACTION_REFRESH / 500ms tick 内重评 binder/UserService/桥接状态。
            refreshRunningService();
            showToast(grantResult == PackageManager.PERMISSION_GRANTED
                    ? "Shizuku 已授权" : "Shizuku 授权未通过");
        });
    }

    void requestAccessToken() {
        requestAccessToken(false);
    }

    void copyAccessToken() {
        requestAccessToken(true);
    }

    /** 页面隐藏/切路由/超时：取消本机待处理请求，Service 的迟到回传按序号丢弃。 */
    void cancelAccessTokenRequest() {
        clearPendingAccessToken();
    }

    /**
     * 按需单次获取接入密钥。每次请求分配新的单调序号并随 Intent 下发；Service 回传时
     * 原样带回该序号，Activity 只接受当前 pending 的序号，迟到结果一律丢弃。
     */
    private void requestAccessToken(boolean copy) {
        ControlState state = application.state();
        if (!state.accessTokenReady()) {
            showToast(state.selfDeploy.rotating ? "接入密钥正在重置" : "接入密钥尚未就绪");
            return;
        }
        clearPendingAccessToken();
        long requestId = accessTokenGate.begin(copy);
        mainHandler.postDelayed(accessTokenTimeout, ACCESS_TOKEN_WAIT_MS);
        try {
            startService(new Intent(this, ControlService.class)
                    .setAction(ControlService.ACTION_REQUEST_ACCESS_TOKEN)
                    .putExtra(ControlService.EXTRA_ACCESS_TOKEN_REQUEST_ID, requestId));
        } catch (IllegalStateException | SecurityException unavailable) {
            clearPendingAccessToken();
            showToast("无法读取接入密钥");
        }
    }

    private void onAccessTokenDelivered(long requestId, String token) {
        mainHandler.post(() -> {
            if (destroyed) {
                return;
            }
            AccessTokenRequestGate.Accepted accepted = accessTokenGate.accept(requestId, token);
            if (accepted == null) {
                // 无请求、已隐藏/超时/取消或序号不匹配：不把旧结果重新揭示给当前页面。
                return;
            }
            if (token == null || !ACCESS_TOKEN_FORMAT.matcher(token).matches()) {
                showToast("接入密钥格式异常");
                return;
            }
            if (accepted.copy) {
                // 复制不经过 WebView：原生直接写带 EXTRA_IS_SENSITIVE 的剪贴板。
                copyToClipboard("接入密钥", token, true);
                showToast("已复制接入密钥");
                return;
            }
            if (!sendControlUi("accessToken", JSONObject.quote(token))) {
                showToast("控制界面不可用，请重试");
            }
        });
    }

    private void onAccessTokenTimeout() {
        AccessTokenRequestGate.Cancelled cancelled = accessTokenGate.cancel();
        if (cancelled == null || destroyed) {
            return;
        }
        showToast(cancelled.copy ? "未能读取接入密钥，请稍后重试" : "接入密钥读取超时，请重试");
    }

    private void clearPendingAccessToken() {
        accessTokenGate.cancel();
        mainHandler.removeCallbacks(accessTokenTimeout);
    }

    private void copyToClipboard(String label, String text, boolean sensitive) {
        ClipData clip = ClipData.newPlainText(label, text);
        if (sensitive) {
            PersistableBundle extras = new PersistableBundle();
            extras.putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true);
            clip.getDescription().setExtras(extras);
        }
        try {
            getSystemService(ClipboardManager.class).setPrimaryClip(clip);
        } catch (RuntimeException unavailable) {
            showToast("剪贴板不可用");
        }
    }

    private void confirmShutdownBackground() {
        if (shutdownConfirmation != null || !application.state().backgroundRunning) {
            return;
        }
        AlertDialog dialog = new AlertDialog.Builder(themedContext())
                .setTitle(R.string.shutdown_background_title)
                .setMessage(R.string.shutdown_background_detail)
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(R.string.shutdown_background_confirm,
                        (confirmed, which) -> shutdownBackground())
                .create();
        dialog.setOnDismissListener(dismissed -> {
            if (shutdownConfirmation == dialog) {
                shutdownConfirmation = null;
                updateBackCallback();
            }
        });
        shutdownConfirmation = dialog;
        unregisterBackCallback();
        dialog.show();
    }

    private void dismissShutdownConfirmation() {
        if (shutdownConfirmation != null) {
            shutdownConfirmation.dismiss();
            shutdownConfirmation = null;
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

    void setMessageBannerEnabled(boolean enabled) {
        MessageBannerPreference.setEnabled(this, enabled);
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

    void exportLogs() {
        if (exportingLogs) {
            showToast("正在导出日志");
            return;
        }
        File logsDir = new File(new File(getFilesDir(), SelfDeployConfig.DIRECTORY), "logs");
        if (!LogBundleExporter.hasAnyExportableLog(logsDir)) {
            showToast("暂无可导出的服务日志");
            return;
        }
        exportingLogs = true;
        if (!ControlLifecycle.readBackgroundWanted(this)) {
            suppressNextAutoStartForExport = true;
        }
        String timestamp = EXPORT_FILE_TIME.format(Instant.now());
        Intent intent = new Intent(Intent.ACTION_CREATE_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        intent.setType("application/zip");
        intent.putExtra(Intent.EXTRA_TITLE, "mobile-use-logs-" + timestamp + ".zip");
        try {
            // Must use native startActivityForResult so PrimaryDisplayUi.open's NEW_TASK flag
            // does not break result delivery to onActivityResult.
            startActivityForResult(intent, REQ_EXPORT_LOGS, PrimaryDisplayUi.options());
        } catch (ActivityNotFoundException unavailable) {
            exportingLogs = false;
            suppressNextAutoStartForExport = false;
            showToast("当前系统不支持文件导出");
        } catch (RuntimeException unavailable) {
            exportingLogs = false;
            suppressNextAutoStartForExport = false;
            showToast("导出日志失败");
        }
    }

    @Override protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode != REQ_EXPORT_LOGS) {
            return;
        }
        Uri uri = resultCode == RESULT_OK && data != null ? data.getData() : null;
        if (uri == null || application == null) {
            exportingLogs = false;
            return;
        }
        final Context appContext = getApplicationContext();
        final File logsDir = new File(new File(appContext.getFilesDir(), SelfDeployConfig.DIRECTORY), "logs");
        ControlState state = application.state();
        final boolean liveSnapshot = state.backgroundRunning;
        final String serviceInstanceId = state.fresh() ? state.serviceInstanceId : null;
        final String releaseVersion = GeneratedVersion.RELEASE_VERSION;
        final String contractVersion = GeneratedVersion.CONTRACT_VERSION;
        Thread worker = new Thread(() -> {
            boolean ok = false;
            try (OutputStream out = appContext.getContentResolver().openOutputStream(uri)) {
                if (out != null) {
                    LogBundleExporter.exportZip(
                            out, logsDir, releaseVersion, contractVersion,
                            liveSnapshot, serviceInstanceId);
                    ok = true;
                }
            } catch (IOException | RuntimeException failure) {
                ok = false;
            }
            final boolean exported = ok;
            mainHandler.post(() -> {
                exportingLogs = false;
                if (!destroyed) {
                    showToast(exported ? "已导出日志压缩包" : "导出日志失败");
                }
            });
        }, "export-logs");
        worker.setDaemon(true);
        worker.start();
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
