package com.mobileuse.vnext;

import android.app.Application;

import java.util.LinkedHashSet;
import java.util.Set;
import java.util.UUID;

/**
 * 保存进程身份、最近一次不可变快照和 MainActivity 的可见生命周期，不持有网络线程或设备资源。
 * 所有订阅、发布都在主线程；Activity 重建只更新订阅，不会新增网络轮询。
 */
public final class ControlApplication extends Application {
    final String instanceId = UUID.randomUUID().toString();
    private final Set<Listener> listeners = new LinkedHashSet<>();
    private final Set<MainActivityVisibilityListener> visibilityListeners = new LinkedHashSet<>();
    private final Set<PreviewActivityVisibilityListener> previewVisibilityListeners = new LinkedHashSet<>();
    // The single ControlService subscriber receives preparation notifications
    // from the Shizuku bridge thread; it posts them to its own main thread.
    private volatile DisplayPreparedListener displayPreparedListener;
    // The single ControlService subscriber receives non-blocking input wake
    // notifications from the Shizuku bridge call thread.
    private volatile PreviewInputWakeListener previewInputWakeListener;
    // Main-thread shared HUD state; deliberately isolated from ControlState/UiSnapshot.
    final PreviewContentTracker previewContent = new PreviewContentTracker();
    private final PreviewHudTracker previewHudTracker = new PreviewHudTracker();
    // onStart 加入、onStop 删除独立 Activity token；配置重建时旧 onStop 不会覆盖新 onStart。
    private final Set<Object> visibleMainActivities = new LinkedHashSet<>();
    // 独立预览页与主页分开记录：进入预览页要同时隐藏状态悬浮窗，退出后按当前条件恢复。
    private final Set<Object> visiblePreviewActivities = new LinkedHashSet<>();
    private MessageStore messageStore;
    private ControlState state = ControlState.inactive();
    // 渲染器只由 ControlService 创建与关闭；Activity 只借用当前活动实例，不自行创建 EGL 资源。
    private VirtualDisplayRenderer renderer;
    // 仅显式 Shizuku 开发 APK 注册；标准 ADB APK 保持 null。
    private DisplayHelperProvider displayHelperProvider;
    // 唯一控制界面订阅者；令牌只在此处瞬时传递，不落字段。
    private AccessTokenListener accessTokenListener;

    @Override public void onCreate() {
        super.onCreate();
        // 消息存储与诊断日志只在本进程启动时各初始化一次；Activity 与 Service 共用同一实例。
        DiagnosticLog.initialize(this, instanceId);
        messageStore = MessageStore.load(this);
    }

    MessageStore messages() {
        return messageStore;
    }

    interface Listener {
        void onControlState(ControlState state);
    }

    interface MainActivityVisibilityListener {
        void onMainActivityVisibility(boolean visible);
    }

    interface PreviewActivityVisibilityListener {
        void onPreviewActivityVisibility(boolean visible);
    }

    /**
     * Receives the (create command, preparation epoch) pair after the Shizuku
     * bridge flushed its preparation reply. The bridge thread calls this; the
     * subscriber is responsible for moving to its own thread.
     */
    interface DisplayPreparedListener {
        void onDisplayPrepared(String createCommandId, long preparationEpoch);
    }

    /**
     * Receives non-blocking virtual-display input wake notifications from the
     * Shizuku bridge call thread; the subscriber posts to its own main thread.
     */
    interface PreviewInputWakeListener {
        void onPreviewInputWake(String createCommandId, boolean postDispatch);
    }

    /**
     * 按需查看/复制接入密钥的单次通道。Service 只在配置就绪且用户显式请求时回传一次；
     * 本类不保存令牌，也不把它放进任何状态快照。
     */
    interface AccessTokenListener {
        void onAccessTokenDelivered(long requestId, String token);
    }

    ControlState state() {
        return state;
    }

    void subscribe(Listener listener) {
        listeners.add(listener);
        listener.onControlState(state);
    }

    void unsubscribe(Listener listener) {
        listeners.remove(listener);
    }

    void publish(ControlState latest) {
        state = latest;
        for (Listener listener : listeners.toArray(new Listener[0])) {
            listener.onControlState(latest);
        }
    }

    /**
     * 完整控制界面是否可见只存在于当前进程。每个 Activity 实例使用独立 token；
     * 集合在最后一个 started Activity 停止后才变为空，因此可容忍重建期间的旧 onStop。
     */
    void reportMainActivityVisibility(Object activityIdentity, boolean visible) {
        boolean changed = visible
                ? visibleMainActivities.add(activityIdentity)
                : visibleMainActivities.remove(activityIdentity);
        if (!changed) {
            return;
        }
        boolean current = mainActivityVisible();
        for (MainActivityVisibilityListener listener
                : visibilityListeners.toArray(new MainActivityVisibilityListener[0])) {
            listener.onMainActivityVisibility(current);
        }
    }

    boolean mainActivityVisible() {
        return !visibleMainActivities.isEmpty();
    }

    /**
     * 独立预览页的可见性单独成通道：主页可见时只隐藏三态悬浮窗、保留预览悬浮窗；
     * 预览页可见时两个悬浮窗都隐藏，由预览页单路承接渲染。
     */
    void reportPreviewActivityVisibility(Object activityIdentity, boolean visible) {
        boolean changed = visible
                ? visiblePreviewActivities.add(activityIdentity)
                : visiblePreviewActivities.remove(activityIdentity);
        if (!changed) {
            return;
        }
        boolean current = previewPageVisible();
        for (PreviewActivityVisibilityListener listener
                : previewVisibilityListeners.toArray(new PreviewActivityVisibilityListener[0])) {
            listener.onPreviewActivityVisibility(current);
        }
    }

    boolean previewPageVisible() {
        return !visiblePreviewActivities.isEmpty();
    }

    /** 任一控制界面在前台时，三态状态悬浮窗都应让位。 */
    boolean controlUiVisible() {
        return mainActivityVisible() || previewPageVisible();
    }

    /**
     * Service 是唯一订阅者。订阅后执行一次状态发布即可取得当前值；
     * 之后的 onStart/onStop 变化由回调推送，不存在静态 Service 引用或轮询。
     */
    void subscribeMainActivityVisibility(MainActivityVisibilityListener listener) {
        visibilityListeners.add(listener);
    }

    void unsubscribeMainActivityVisibility(MainActivityVisibilityListener listener) {
        visibilityListeners.remove(listener);
    }

    void subscribePreviewActivityVisibility(PreviewActivityVisibilityListener listener) {
        previewVisibilityListeners.add(listener);
    }

    void unsubscribePreviewActivityVisibility(PreviewActivityVisibilityListener listener) {
        previewVisibilityListeners.remove(listener);
    }

    void subscribeDisplayPrepared(DisplayPreparedListener listener) {
        displayPreparedListener = listener;
    }

    void unsubscribeDisplayPrepared(DisplayPreparedListener listener) {
        if (displayPreparedListener == listener) {
            displayPreparedListener = null;
        }
    }

    /** Bridge-thread entry; the subscriber posts to its own main thread. */
    void notifyDisplayPrepared(String createCommandId, long preparationEpoch) {
        DisplayPreparedListener listener = displayPreparedListener;
        if (listener != null) {
            listener.onDisplayPrepared(createCommandId, preparationEpoch);
        }
    }

    void subscribePreviewInputWake(PreviewInputWakeListener listener) {
        previewInputWakeListener = listener;
    }

    void unsubscribePreviewInputWake(PreviewInputWakeListener listener) {
        if (previewInputWakeListener == listener) {
            previewInputWakeListener = null;
        }
    }

    /** Bridge-thread entry; the subscriber posts to its own main thread. */
    void notifyPreviewInputWake(String createCommandId, boolean postDispatch) {
        PreviewInputWakeListener listener = previewInputWakeListener;
        if (listener != null) {
            listener.onPreviewInputWake(createCommandId, postDispatch);
        }
    }

    PreviewHudTracker previewHudTracker() {
        return previewHudTracker;
    }

    /** 单订阅者：新 Activity 在 onStart 订阅，onStop 注销；无订阅时下发被静默丢弃。 */
    void subscribeAccessToken(AccessTokenListener listener) {
        accessTokenListener = listener;
    }

    void unsubscribeAccessToken(AccessTokenListener listener) {
        if (accessTokenListener == listener) {
            accessTokenListener = null;
        }
    }

    /**
     * Service 在主线程调用。这里只做一次性转发，不缓存令牌；requestId 由请求方生成，
     * 用于让 Activity 丢弃迟到或不属于当前请求的结果。
     */
    void deliverAccessToken(long requestId, String token) {
        AccessTokenListener listener = accessTokenListener;
        if (listener != null && token != null && !token.isEmpty()) {
            listener.onAccessTokenDelivered(requestId, token);
        }
    }

    VirtualDisplayRenderer renderer() {
        return renderer;
    }

    void setRenderer(VirtualDisplayRenderer latest) {
        renderer = latest;
    }

    void setDisplayHelperProvider(DisplayHelperProvider provider) {
        displayHelperProvider = provider;
    }

    DisplayHelperProvider displayHelperProvider() {
        return displayHelperProvider;
    }
}
