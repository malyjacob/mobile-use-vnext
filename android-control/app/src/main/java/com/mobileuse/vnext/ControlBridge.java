package com.mobileuse.vnext;

import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.os.Handler;
import android.os.Looper;
import android.os.PersistableBundle;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.regex.Pattern;

/** The fixed JS entry points for a single WebView. All work runs on the main thread. */
final class ControlBridge {
    static final String NAME = "ControlNative";
    private static final Pattern MESSAGE_ID = Pattern.compile("M[1-9][0-9]{0,62}");
    private static final Pattern UNICODE_LINE_BREAK = Pattern.compile("[\\p{Zl}\\p{Zp}\\u000B\\u000C\\u0085]");
    private static final int SNIPPET_CODE_POINTS = 120;

    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private final MainActivity activity;
    private final ControlApplication application;
    private final WebView source;

    ControlBridge(MainActivity activity, ControlApplication application, WebView source) {
        this.activity = activity;
        this.application = application;
        this.source = source;
    }

    static boolean isMessageId(String id) {
        return id != null && MESSAGE_ID.matcher(id).matches();
    }

    @JavascriptInterface public void pageReady() {
        mainHandler.post(() -> activity.onPageReady(source));
    }

    @JavascriptInterface public void updatePage(String page) {
        mainHandler.post(() -> runIfReady(() -> UpdateCoordinator.get(activity).page(activity, page)));
    }

    @JavascriptInterface public void updateAction(String action, String id) {
        mainHandler.post(() -> runIfReady(() -> UpdateCoordinator.get(activity).action(activity, action, id)));
    }

    @JavascriptInterface public void requestSnapshot() {
        mainHandler.post(() -> runIfReady(activity::pushCurrentSnapshot));
    }

    @JavascriptInterface public void startBackground() {
        mainHandler.post(() -> runIfReady(activity::startBackground));
    }

    @JavascriptInterface public void requestStop() {
        mainHandler.post(() -> runIfReady(activity::requestStop));
    }

    @JavascriptInterface public void shutdownBackground() {
        mainHandler.post(() -> runIfReady(activity::shutdownBackground));
    }

    @JavascriptInterface public void retrySelfDeploy() {
        mainHandler.post(() -> runIfReady(activity::retrySelfDeploy));
    }

    @JavascriptInterface public void requestShizukuPermission() {
        mainHandler.post(() -> runIfReady(activity::requestShizukuPermission));
    }

    /** 单次查看：明文只经 ControlUI.accessToken 进入页面内存。 */
    @JavascriptInterface public void requestAccessToken() {
        mainHandler.post(() -> runIfReady(activity::requestAccessToken));
    }

    /** 复制不经过 JS：原生取到令牌后直接写敏感剪贴板。 */
    @JavascriptInterface public void copyAccessToken() {
        mainHandler.post(() -> runIfReady(activity::copyAccessToken));
    }

    /** 用户隐藏或切走页面时取消尚未完成的查看请求，迟到明文由序号校验丢弃。 */
    @JavascriptInterface public void cancelAccessTokenRequest() {
        mainHandler.post(() -> runIfReady(activity::cancelAccessTokenRequest));
    }

    @JavascriptInterface public void rotateAccessToken() {
        mainHandler.post(() -> runIfReady(activity::rotateAccessToken));
    }

    @JavascriptInterface public void copyMcpUrl() {
        mainHandler.post(() -> runIfReady(() -> {
            copyToClipboard("HTTP-MCP 地址", SelfDeployUi.MCP_URL, false);
            activity.showToast("已复制 HTTP-MCP 地址");
        }));
    }

    @JavascriptInterface public void copyHttpUrl() {
        mainHandler.post(() -> runIfReady(() -> {
            copyToClipboard("裸 HTTP 地址", SelfDeployUi.HTTP_URL, false);
            activity.showToast("已复制裸 HTTP 地址");
        }));
    }

    @JavascriptInterface public void selectMode(String mode) {
        mainHandler.post(() -> {
            if (ServiceClient.MODE_VIRTUAL.equals(mode) || ServiceClient.MODE_PRIMARY.equals(mode)) {
                runIfReady(() -> activity.selectMode(mode));
            }
        });
    }

    @JavascriptInterface public void setMessageBannerEnabled(boolean enabled) {
        mainHandler.post(() -> runIfReady(() -> activity.setMessageBannerEnabled(enabled)));
    }

    @JavascriptInterface public void setPreviewEnabled(boolean enabled) {
        mainHandler.post(() -> runIfReady(() -> activity.setPreviewEnabled(enabled)));
    }

    @JavascriptInterface public void openVirtualDisplayPreview() {
        mainHandler.post(() -> runIfReady(activity::openVirtualDisplayPreview));
    }

    @JavascriptInterface public void setTheme(String mode) {
        mainHandler.post(() -> {
            if (ThemeLogic.isKnownMode(mode)) {
                runIfReady(() -> activity.setThemeMode(mode));
            }
        });
    }

    @JavascriptInterface public void openControlNotificationSettings() {
        mainHandler.post(() -> runIfReady(() -> activity.openNotificationSettings(ControlService.CHANNEL_ID)));
    }

    @JavascriptInterface public void openMessageNotificationSettings() {
        mainHandler.post(() -> runIfReady(() -> activity.openNotificationSettings(ControlService.CHANNEL_ID_MESSAGES)));
    }

    @JavascriptInterface public void openOverlaySettings() {
        mainHandler.post(() -> runIfReady(activity::openOverlaySettings));
    }

    @JavascriptInterface public void requestMessages() {
        mainHandler.post(() -> runIfReady(this::pushMessages));
    }

    @JavascriptInterface public void requestMessageDetail(String id) {
        mainHandler.post(() -> {
            if (isMessageId(id)) {
                runIfReady(() -> pushMessageDetail(id));
            }
        });
    }

    @JavascriptInterface public void markAllRead() {
        mainHandler.post(() -> runIfReady(() -> {
            int changed = application.messages().markAllRead();
            activity.pushCurrentSnapshot();
            pushMessages();
            if (changed > 0) {
                activity.refreshRunningService();
            }
        }));
    }

    @JavascriptInterface public void copyMessage(String id) {
        mainHandler.post(() -> {
            if (isMessageId(id)) {
                runIfReady(() -> copyStoredMessage(id));
            }
        });
    }

    @JavascriptInterface public void copyRuntimeSummary() {
        mainHandler.post(() -> runIfReady(() -> {
            UiSnapshotCodec.Input snapshot = UiSnapshotMapper.map(activity, application.state(), application.messages());
            copyToClipboard("运行摘要", UiSnapshotCodec.runtimeSummary(snapshot), false);
            activity.showToast("已复制运行摘要");
        }));
    }

    @JavascriptInterface public void exportLogs() {
        mainHandler.post(() -> runIfReady(activity::exportLogs));
    }

    @JavascriptInterface public void setCanGoBack(boolean enabled) {
        mainHandler.post(() -> activity.setCanGoBackFromJs(source, enabled));
    }

    private void runIfReady(Runnable action) {
        if (activity.canHandleBridgeCommand(source)) {
            action.run();
        }
    }

    private void pushMessages() {
        MessageStore store = application.messages();
        try {
            JSONArray items = new JSONArray();
            for (MessageList.Item item : store.listNewestFirst()) {
                String title = normalizeSingleLine(item.title, MessageList.MAX_TITLE_CODE_POINTS);
                String snippet = normalizeSingleLine(item.message, SNIPPET_CODE_POINTS);
                items.put(messageMetadata(item, item.read)
                        .put("title", title)
                        .put("snippet", snippet));
            }
            JSONObject payload = new JSONObject().put("revision", store.revision())
                    .put("unread", store.unreadCount()).put("total", store.totalCount()).put("items", items);
            activity.sendControlUi("messages", payload.toString());
        } catch (JSONException impossible) {
            throw new IllegalStateException("Unable to encode message metadata");
        }
    }

    private void pushMessageDetail(String id) {
        MessageStore store = application.messages();
        MessageList.Item item = store.find(id);
        try {
            JSONObject payload;
            if (item == null) {
                payload = new JSONObject().put("missing", true).put("id", id);
            } else {
                boolean changed = store.markRead(id);
                pushMessages();
                activity.pushCurrentSnapshot();
                String title = normalizeSingleLine(item.title, MessageList.MAX_TITLE_CODE_POINTS);
                payload = messageMetadata(item, true).put("missing", false)
                        .put("title", title)
                        .put("message", item.message);
                if (changed) {
                    activity.refreshRunningService();
                }
            }
            activity.sendControlUi("messageDetail", payload.toString());
        } catch (JSONException impossible) {
            throw new IllegalStateException("Unable to encode message detail");
        }
    }

    private static JSONObject messageMetadata(MessageList.Item item, boolean read) throws JSONException {
        return new JSONObject().put("id", item.id).put("seq", item.seq)
                .put("createdAt", item.createdAt).put("receivedAt", item.receivedAt).put("read", read);
    }

    private void copyStoredMessage(String id) {
        MessageList.Item item = application.messages().find(id);
        if (item == null) {
            activity.showToast("消息已不存在");
            return;
        }
        String title = normalizeSingleLine(item.title, MessageList.MAX_TITLE_CODE_POINTS);
        if (!title.isEmpty()) {
            copyToClipboard("Agent 消息", title + "\n\n" + item.message, true);
            activity.showToast("已复制标题与正文");
        } else {
            copyToClipboard("Agent 消息", item.message, true);
            activity.showToast("已复制消息全文");
        }
    }

    private static String normalizeSingleLine(String value, int maxCodePoints) {
        String normalized = MessageList.oneLineSnippet(value, maxCodePoints);
        return UNICODE_LINE_BREAK.matcher(normalized).replaceAll(" ").trim();
    }

    private void copyToClipboard(String label, String text, boolean sensitive) {
        ClipData clip = ClipData.newPlainText(label, text);
        if (sensitive) {
            PersistableBundle extras = new PersistableBundle();
            extras.putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true);
            clip.getDescription().setExtras(extras);
        }
        activity.getSystemService(ClipboardManager.class).setPrimaryClip(clip);
    }
}
