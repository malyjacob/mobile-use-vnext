package com.mobileuse.vnext;

import android.Manifest;
import android.app.KeyguardManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.content.res.Configuration;
import android.hardware.display.DisplayManager;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.ParcelFileDescriptor;
import android.os.PowerManager;
import android.os.SystemClock;
import android.provider.Settings;
import android.util.DisplayMetrics;
import android.view.Display;

import com.mobileuse.vnext.shizuku.VisualDeadline;

import java.io.File;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TimeZone;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * API 36 specialUse 前台服务：拥有控制同步、用户屏幕选择、虚拟屏幕和用户停止状态。
 * 状态转换在主线程串行完成；网络、特权创屏及精确释放各有独立 worker，只回投原代次结果。
 * commandEpoch 在本地停止、停止确认、服务实例切换时递增，让已发出且不可撤回的旧响应失效。
 * 界面只消费服务投影的 control 快照与本机事实，不再保存第二份会话状态。
 */
public final class ControlService extends Service {
    static final String ACTION_START = "com.mobileuse.vnext.START";
    static final String ACTION_STOP = "com.mobileuse.vnext.STOP";
    static final String ACTION_REFRESH = "com.mobileuse.vnext.REFRESH";
    // 关闭后台：停双 Go 进程与前台服务；必须先同步 commit background_wanted=false。
    static final String ACTION_SHUTDOWN_BACKGROUND = "com.mobileuse.vnext.SHUTDOWN_BACKGROUND";
    // 仅轮换对外 access_token，保留 internal_token、账本与消息。
    static final String ACTION_ROTATE_ACCESS_TOKEN = "com.mobileuse.vnext.ROTATE_ACCESS_TOKEN";
    // 用户手动重试已进入 failed / retryable 的受管角色。
    static final String ACTION_RETRY_SELF_DEPLOY = "com.mobileuse.vnext.RETRY_SELF_DEPLOY";
    // 按需单次下发 access_token；只经 ControlApplication.deliverAccessToken。
    static final String ACTION_REQUEST_ACCESS_TOKEN = "com.mobileuse.vnext.REQUEST_ACCESS_TOKEN";
    static final String EXTRA_ACCESS_TOKEN_REQUEST_ID =
            "com.mobileuse.vnext.EXTRA_ACCESS_TOKEN_REQUEST_ID";
    // 清零本会话的预览收起状态并立即重发状态；不改变 preview_ui.enabled 持久化开关。
    static final String ACTION_SHOW_PREVIEW = "com.mobileuse.vnext.SHOW_PREVIEW";
    // 模式入口仅供本 App 的显式服务 Intent 使用；服务不导出，也不读取 Activity 的外部 extras。
    private static final String ACTION_SELECT_PRIMARY = "com.mobileuse.vnext.SELECT_PRIMARY";
    private static final String ACTION_SELECT_VIRTUAL = "com.mobileuse.vnext.SELECT_VIRTUAL";
    static final String CHANNEL_ID = "agent-control";
    /** Agent 消息通知使用独立频道，不复用停止/前台频道。 */
    static final String CHANNEL_ID_MESSAGES = "agent-messages";
    private static final String MESSAGE_GROUP = "agent-messages";
    private static final int MESSAGE_NOTIFICATION_ID = 1;
    private static final int MAX_NOTIFICATION_CODE_POINTS = 200;
    private static final int NOTIFICATION_ID = 78124;
    private static final String PREFERENCES = "control-lifecycle";
    // 停止意图跨进程重建保留：递增序号 + 原因，重建后仍按原意图重试。
    private static final String STOP_PENDING = "stop_pending";
    private static final String STOP_PENDING_REASON = "stop_pending_reason";
    private static final String STOP_SEQ = "stop_seq";

    private final Handler main = new Handler(Looper.getMainLooper());
    // 显示创建完成后的有界同步唤醒：立即一拍 + [25ms,75ms] 跟拍，全部绑定代次。
    private final DisplaySyncWakeScheduler displayWakeScheduler =
            new DisplaySyncWakeScheduler(new DisplaySyncWakeScheduler.Host() {
                @Override public void postDelayed(long delayMs, Runnable task) {
                    main.postDelayed(task, delayMs);
                }

                @Override public void cancel(Runnable task) {
                    main.removeCallbacks(task);
                }

                @Override public void requestImmediateSync() {
                    ControlService.this.requestImmediateSync();
                }
            }, new DisplaySyncWakeScheduler.State() {
                @Override public boolean active() {
                    return heavyInitialized && foreground;
                }

                @Override public boolean stopPending() {
                    return stopPending;
                }

                @Override public boolean foreground() {
                    return foreground;
                }

                @Override public boolean destroyed() {
                    return destroyed;
                }

                @Override public long commandEpoch() {
                    return commandEpoch;
                }
            });
    private final ExecutorService syncWorker = Executors.newSingleThreadExecutor(
            task -> new Thread(task, "control-sync"));
    // 用户停止绝不提交到 syncWorker；慢同步和普通命令都不能占用这条网络通道。
    private final ExecutorService stopWorker = Executors.newSingleThreadExecutor(
            task -> new Thread(task, "control-stop"));
    // 关闭后台与轮换各自串行；绝不占用主线程或停止链路。
    private final ExecutorService shutdownWorker = Executors.newSingleThreadExecutor(
            task -> new Thread(task, "control-shutdown"));
    private final ExecutorService supervisorWorker = Executors.newSingleThreadExecutor(
            task -> new Thread(task, "control-rotate"));
    // 本实例已派发过的命令 ID；同 ID 重复投递不再执行，直到收到服务已移除该命令。
    private final Set<String> executedCommands = new HashSet<>();
    private final Map<String, ServiceClient.CommandResult> pendingResults = new LinkedHashMap<>();
    // 已成功持久化、等待服务释放的消息 id；每拍最多发送 32 条，成功响应后移除。
    private final LinkedHashSet<String> pendingMessageAcks = new LinkedHashSet<>();
    // 已写入内存但尚未确认落盘的消息；落盘成功后才确认并通知。
    private final Map<String, MessageList.Item> pendingPersistMessages = new LinkedHashMap<>();
    // 主界面可见性的线程安全快照：主线程写，控制同步 worker 在读取时区偏移前复检。
    private volatile boolean mainActivityVisible;
    private volatile long visibilityGeneration;
    // 以下都由主线程拥有，并在发出同步时冻结副本；成功响应只清理本次实际携带的项。
    private final ControlApplication.MainActivityVisibilityListener mainActivityVisibilityListener = visible -> {
        mainActivityVisible = visible;
        visibilityGeneration++;
        onMainActivityVisibility(visible);
    };
    // 每个服务实例内的 UTC 偏移采样节拍；全部由主线程驱动。
    private final UtcOffsetCalibration utcOffsetCalibration = new UtcOffsetCalibration();
    private final ControlApplication.PreviewActivityVisibilityListener previewActivityVisibilityListener =
            this::onPreviewActivityVisibility;
    // Shizuku 桥线程在 prepare_display 回复 flush 后投递；主线程再验注册代次。
    private final ControlApplication.DisplayPreparedListener displayPreparedListener =
            (commandId, preparationEpoch) -> main.post(
                    () -> onDisplayPrepared(commandId, preparationEpoch));
    private final ControlApplication.PreviewInputWakeListener previewInputWakeListener =
            (createCommandId, postDispatch) -> main.post(
                    () -> onPreviewInputWake(createCommandId, postDispatch));
    private long lastSyncIntervalMs = PreviewSyncCadence.IDLE_INTERVAL_MS;
    private boolean hasLastPreviewWake;
    private long lastPreviewWakeMs;
    private Runnable pendingPreviewWake;
    private String lastNotificationSummary;
    private String lastHudDisplayKey;
    private ControlApplication application;
    private ServiceClient client;
    private SelfDeploySupervisor supervisor;
    private VirtualDisplayHost displays;
    private VirtualDisplayRenderer renderer;
    private StatusOverlay overlay;
    private MessageBannerOverlay banner;
    private VirtualDisplayPreviewOverlay previewOverlay;
    // 只记住当前虚拟屏代次的临时收起；新 generation 自动失效，不改写持久化总开关。
    private String dismissedGeneration;
    private NotificationManager notifications;
    private PowerManager powerManager;
    private KeyguardManager keyguardManager;
    private final BroadcastReceiver previewPower = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) {
            if (Intent.ACTION_SCREEN_OFF.equals(intent.getAction())) application.previewContent.hide();
            if (previewVisibleNow()) publishState();
        }
    };
    private PowerManager.WakeLock wakeLock;
    private volatile boolean foreground;
    private boolean heavyInitialized;
    private volatile boolean destroyed;
    private boolean syncInFlight;
    // 在途同步期间产生的即时回推合并位；槽位释放后最多补发一拍。
    private boolean syncRequested;
    private long activeSyncId;
    private boolean stopInFlight;
    private volatile boolean stopPending;
    // 停止同步至多一个请求在途；失败按原意图同一 seq 重试，不每秒换新身份。
    private boolean stopDelivered;
    private long stopSeq;
    private String pendingStopReason = ServiceClient.STOP_REASON_USER;
    // 主屏授权只在本服务内存中存在；服务重建一律从虚拟屏开始，不写入 SharedPreferences。
    private volatile String selectedMode = ServiceClient.MODE_VIRTUAL;
    private volatile String modeGeneration = UUID.randomUUID().toString();
    // App 生命周期内有效的手势输入代次：开始、本地 STOP、模式切换与服务实例更换时轮换。
    // 每次同步都必须携带，空闲时也报告当前值。
    private volatile String inputGeneration = UUID.randomUUID().toString();
    private long commandEpoch;
    private String serviceInstanceId;
    private String stopError;
    private String displayError;
    // 显式丢屏事实：保留到携带它的同步请求成功后清除。
    private ServiceClient.DisplayLost pendingDisplayLost;
    private boolean connected;
    private long lastSyncElapsedMs = -1;
    private long lastRevision = -1;
    private ServiceClient.ControlView latestControl;
    private boolean failureReported;
    private String connectionTitle = "正在连接…";
    private String connectionDetail = "等待本机服务响应";
    private MessageStore messageStore;
    // 仅用于控制视图显示，不持久化、不参与主文案、授权或准入判断。
    private String lastEndedSessionSummary;
    private String lastObservedWorkSummary;
    // 主线程拥有的监督代次；关闭后台/轮换都会递增，使旧退避与旧回调失效。
    private long supervisionGen;
    private boolean rotationInFlight;
    private boolean shuttingDownBackground;

    private final Runnable tick = new Runnable() {
        @Override public void run() {
            if (destroyed) {
                return;
            }
            publishState();
            sendStop();
            // 不排积压请求；慢请求期间每秒刷新本地能力与失鲜状态，但最多只有一个同步在途。
            sendSync();
            long nextIntervalMs = syncIntervalMs();
            lastSyncIntervalMs = nextIntervalMs;
            main.postDelayed(this, nextIntervalMs);
        }
    };

    private UpdateCoordinator updates;

    @Override public void onCreate() {
        super.onCreate();
        application = (ControlApplication) getApplication();
        updates = UpdateCoordinator.get(this);
        IntentFilter power = new IntentFilter(Intent.ACTION_SCREEN_OFF);
        power.addAction(Intent.ACTION_SCREEN_ON);
        power.addAction(Intent.ACTION_USER_PRESENT);
        registerReceiver(previewPower, power);
        DiagnosticLog.initialize(this, application.instanceId);
        DiagnosticLog.event(DiagnosticLog.Event.STARTED, null, null);
        messageStore = application.messages();
        // 系统 START_STICKY 重建时后台意图可能已被用户关闭：先读持久化事实，
        // 为 false 时绝不初始化前台通知、唤醒锁、渲染器、悬浮窗或双 Go 进程。
        if (!ControlLifecycle.readBackgroundWanted(this) || updates.blocksStartup()) {
            return;
        }
        initializeForeground();
    }

    /** 首次显式启动或已获授权的重建才初始化全部前台资源。 */
    private void initializeForeground() {
        if (heavyInitialized || destroyed) {
            return;
        }
        heavyInitialized = true;
        updates.bind(this);
        client = new ServiceClient(application.instanceId, GeneratedVersion.RELEASE_VERSION);
        notifications = getSystemService(NotificationManager.class);
        powerManager = getSystemService(PowerManager.class);
        keyguardManager = getSystemService(KeyguardManager.class);
        NotificationChannel channel = new NotificationChannel(CHANNEL_ID,
                "Agent 后台与停止", NotificationManager.IMPORTANCE_LOW);
        channel.setDescription("显示主屏共享 / 虚拟屏模式、后台运行及用户停止入口");
        channel.setShowBadge(false);
        channel.setLockscreenVisibility(Notification.VISIBILITY_PUBLIC);
        notifications.createNotificationChannel(channel);
        NotificationChannel messageChannel = new NotificationChannel(CHANNEL_ID_MESSAGES,
                getString(R.string.message_channel_name), NotificationManager.IMPORTANCE_DEFAULT);
        messageChannel.setDescription(getString(R.string.message_channel_description));
        messageChannel.setShowBadge(true);
        messageChannel.setLockscreenVisibility(Notification.VISIBILITY_PRIVATE);
        notifications.createNotificationChannel(messageChannel);
        SharedPreferences preferences = getSharedPreferences(PREFERENCES, MODE_PRIVATE);
        stopPending = preferences.getBoolean(STOP_PENDING, false);
        stopSeq = preferences.getLong(STOP_SEQ, 0);
        pendingStopReason = stopPending && ServiceClient.STOP_REASON_MODE_CHANGED.equals(
                preferences.getString(STOP_PENDING_REASON, null))
                ? ServiceClient.STOP_REASON_MODE_CHANGED : ServiceClient.STOP_REASON_USER;
        // 进程重建后同一 seq 可能已送达也可能未送达，因此重建后的待同步意图按同一序号重发；
        // 服务按原意图幂等处理，重复送达不会作用于新会话。
        stopDelivered = stopPending;
        String initialSummary = "虚拟屏 · 后台运行 · 等待连接";
        lastNotificationSummary = initialSummary;
        startForeground(NOTIFICATION_ID, notification(initialSummary),
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
        foreground = true;
        // FGS 本身不会阻止 CPU 休眠；锁屏时的每秒本机同步与停止重试需要这把部分唤醒锁。
        // 不亮屏、不持有主屏窗口，随服务销毁释放。
        wakeLock = powerManager.newWakeLock(
                PowerManager.PARTIAL_WAKE_LOCK, "MobileUse:control-sync");
        wakeLock.acquire();
        // 渲染器在本服务实例内唯一：虚拟屏消费底座与两个预览出口共用同一条 GL 线程。
        renderer = new VirtualDisplayRenderer();
        application.setRenderer(renderer);
        displays = new VirtualDisplayHost(this, main, application.instanceId,
                new VirtualDisplayHost.Listener() {
                    @Override public void onDisplayChanged(String error) {
                        if (destroyed) return;
                        displayError = error;
                        publishState();
                    }

                    @Override public void onDisplayLost(int displayId, String generation) {
                        if (destroyed) return;
                        pendingDisplayLost = new ServiceClient.DisplayLost(generation, displayId, generation);
                        publishState();
                        // 下一消息帧再同步，确保 descriptor() 已反映退休后的状态。
                        main.post(ControlService.this::requestImmediateSync);
                    }
                }, renderer);
        overlay = new StatusOverlay(this, () -> requestStop(ServiceClient.STOP_REASON_USER),
                this::togglePreview);
        previewOverlay = new VirtualDisplayPreviewOverlay(this, renderer,
                application.previewHudTracker(), application.previewContent,
                new VirtualDisplayPreviewOverlay.Listener() {
                    @Override public void onStop() {
                        requestStop(ServiceClient.STOP_REASON_USER);
                    }

                    @Override public void onDismiss(String generation) {
                        dismissPreview(generation);
                    }
                });
        banner = new MessageBannerOverlay(this, overlay, previewOverlay, messageStore,
                id -> startActivity(messageIntent(id), PrimaryDisplayUi.options()));
        application.subscribeMainActivityVisibility(mainActivityVisibilityListener);
        application.subscribePreviewActivityVisibility(previewActivityVisibilityListener);
        application.subscribeDisplayPrepared(displayPreparedListener);
        application.subscribePreviewInputWake(previewInputWakeListener);
        // 订阅不会回放当前值；初始化快照必须来自 Application 的主线程事实。
        mainActivityVisible = application.mainActivityVisible();
        supervisor = new SelfDeploySupervisor(this, new SelfDeploySupervisor.Callbacks() {
            @Override public boolean backgroundWanted() {
                return ControlLifecycle.readBackgroundWanted(ControlService.this);
            }

            @Override public void onStatusChanged() {
                main.post(ControlService.this::publishState);
            }
        });
        SelfDeployShizuku.setDisplayInputGuard(new SelfDeployShizuku.DisplayAccess() {
            @Override public VisualSample.Geometry measure(String instance, String generation) {
                return measureVisualDisplay(instance, generation, this);
            }

            @Override public byte[] render(String generation, VisualSample request,
                    VisualDeadline deadline) {
                if (destroyed || stopPending || renderer == null) return null;
                return renderer.sample(generation, request, deadline);
            }

            @Override public boolean acceptsDisplayInput(int displayId) {
                return ControlService.this.acceptsDisplayInput(displayId);
            }

            @Override public boolean acceptsDisplayRequest(String appInstance, String createCommand) {
                return ControlService.this.acceptsDisplayRequest(appInstance, createCommand);
            }

            @Override public boolean acceptsGestureAuthority(String appInstance, String mode,
                    String displayGeneration, String generation) {
                return ControlService.this.acceptsGestureAuthority(
                        appInstance, mode, displayGeneration, generation);
            }
        });
        publishState();
        main.post(tick);
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        String action = intent == null ? null : intent.getAction();
        if (updates.blocksStartup() && !heavyInitialized) {
            stopSelf();
            return START_NOT_STICKY;
        }
        if (updates.blocksStartup() && !ACTION_STOP.equals(action)
                && !ACTION_SHUTDOWN_BACKGROUND.equals(action)) {
            return START_STICKY;
        }
        if (shuttingDownBackground) {
            ControlLifecycle.commitBackgroundWanted(this, false);
            return START_NOT_STICKY;
        }
        // intent==null 是系统重建；没有显式 ACTION_START 且后台意图已关闭时不得拉起任何 Go 进程。
        if (intent == null || (!ControlLifecycle.readBackgroundWanted(this)
                && !ACTION_START.equals(action))) {
            stopSelf();
            return START_NOT_STICKY;
        }
        if (ACTION_SHUTDOWN_BACKGROUND.equals(action)) {
            shuttingDownBackground = true;
            if (banner != null) banner.close();
            ControlLifecycle.commitBackgroundWanted(this, false);
            supervisionGen++;
            if (displays != null) {
                requestStop(ServiceClient.STOP_REASON_USER, true);
            }
            shutdownWorker.execute(this::shutdownBackground);
            return START_NOT_STICKY;
        }
        if (ACTION_ROTATE_ACCESS_TOKEN.equals(action)) {
            if (rotationInFlight || (supervisor != null && supervisor.isRotating())) {
                return START_STICKY;
            }
            rotationInFlight = true;
            supervisionGen++;
            if (displays != null) {
                requestStop(ServiceClient.STOP_REASON_USER, true);
            }
            final long generation = supervisionGen;
            supervisorWorker.execute(() -> rotateAccessToken(generation));
            return START_STICKY;
        }
        if (ACTION_RETRY_SELF_DEPLOY.equals(action)) {
            if (supervisor != null) {
                supervisor.ensureStarted(supervisionGen);
                supervisor.requestRefresh(supervisionGen);
                supervisor.retry(supervisionGen);
            }
            publishState();
            return START_STICKY;
        }
        if (ACTION_REQUEST_ACCESS_TOKEN.equals(action)) {
            deliverAccessTokenOnce(intent.getLongExtra(EXTRA_ACCESS_TOKEN_REQUEST_ID, 0L));
            return START_STICKY;
        }
        if (ACTION_START.equals(action)) {
            // MainActivity 已先同步 commit(true)；这里幂等补齐并确保前台资源就绪。
            ControlLifecycle.commitBackgroundWanted(this, true);
            initializeForeground();
        }
        if (ACTION_STOP.equals(action)) {
            requestStop(ServiceClient.STOP_REASON_USER);
        } else if (ACTION_SHOW_PREVIEW.equals(action)) {
            // 主页胶囊重开、独立预览页“小窗”与三态面板快捷拉回共用：只清本会话临时收起。
            dismissedGeneration = null;
            publishState();
        } else if (ACTION_SELECT_PRIMARY.equals(action)) {
            selectMode(ServiceClient.MODE_PRIMARY);
        } else if (ACTION_SELECT_VIRTUAL.equals(action)) {
            selectMode(ServiceClient.MODE_VIRTUAL);
        } else {
            // Activity 返回、授权通知或 ACTION_REFRESH 都只刷新进程内状态，
            // 并请监督线程重新发布一次 Shizuku/双进程投影；不新增网络轮询。
            if (supervisor != null) {
                supervisor.requestRefresh(supervisionGen);
            }
            publishState();
        }
        if (supervisor != null) {
            supervisor.ensureStarted(supervisionGen);
        }
        return START_STICKY;
    }

    /**
     * 仅在后台意图仍为 true 且配置组已就绪时按需单次回传 access_token。
     * 令牌不进入 Snapshot、状态投影、日志或 SharedPreferences；requestId 原样回显，
     * 让 MainActivity 丢弃已被新请求/隐藏取代的迟到明文。
     */
    private void deliverAccessTokenOnce(long requestId) {
        if (!ControlLifecycle.readBackgroundWanted(this)) {
            return;
        }
        SelfDeploySupervisor current = supervisor;
        String token = current == null || !current.configReady() ? null : current.accessToken();
        if (token == null || !SelfDeployTokens.isLowerHex64(token)) {
            return;
        }
        String deliver = token;
        main.post(() -> {
            if (!destroyed && application != null) {
                application.deliverAccessToken(requestId, deliver);
            }
        });
    }

    /** 关闭后台的独立工作线程：2s 撤权 + 3s/6s 关双进程，绝不阻塞主线程。 */
    private void shutdownBackground() {
        awaitStopWorkerBounded(2000L);
        SelfDeploySupervisor current = supervisor;
        if (current != null) {
            current.stopAll(3000L, 6000L, null);
        }
        main.post(() -> {
            if (destroyed) {
                return;
            }
            stopForeground(STOP_FOREGROUND_REMOVE);
            stopSelf();
        });
    }

    /** 轮换的独立工作线程：先有界撤权停双进程，再由监督器原子替换并重启。 */
    private void rotateAccessToken(long generation) {
        awaitStopWorkerBounded(2000L);
        SelfDeploySupervisor current = supervisor;
        if (current == null) {
            main.post(() -> {
                rotationInFlight = false;
                publishState();
            });
            return;
        }
        current.rotateAccessToken(generation, () -> main.post(() -> {
            rotationInFlight = false;
            publishState();
        }));
    }

    /**
     * 在有界时间内等待既有 STOP 链路确认。超时不阻塞后续停服；
     * 同时清除 persisted stop_pending，避免下次重开被旧意图永久阻塞。
     * 调用方已在主线程建立新的停止意图并提交到 stopWorker。
     */
    private void awaitStopWorkerBounded(long timeoutMs) {
        long deadline = SystemClock.elapsedRealtime() + Math.max(0L, timeoutMs);
        while (stopPending && SystemClock.elapsedRealtime() < deadline) {
            try {
                Thread.sleep(50L);
            } catch (InterruptedException interrupted) {
                Thread.currentThread().interrupt();
                break;
            }
        }
        if (stopPending) {
            main.post(this::forceClearStopPending);
        }
    }

    /** 停服/轮换超时后的本地止损：不伪装服务已受理，只保证下次重开可准入。 */
    private void forceClearStopPending() {
        if (destroyed) {
            return;
        }
        stopPending = false;
        stopError = null;
        pendingStopReason = ServiceClient.STOP_REASON_USER;
        commandEpoch++;
        getSharedPreferences(PREFERENCES, MODE_PRIVATE).edit()
                .putBoolean(STOP_PENDING, false)
                .putString(STOP_PENDING_REASON, ServiceClient.STOP_REASON_USER)
                .putLong(STOP_SEQ, stopSeq)
                .commit();
        publishState();
    }

    /** Activity 只能提交明确的用户选择；动作值私有，外部 Intent 或 Agent 命令均不能授予主屏访问。 */
    static Intent selectModeIntent(Context context, String mode) {
        if (!ServiceClient.MODE_PRIMARY.equals(mode) && !ServiceClient.MODE_VIRTUAL.equals(mode)) {
            throw new IllegalArgumentException("不支持的屏幕模式");
        }
        return new Intent(context, ControlService.class).setAction(ServiceClient.MODE_PRIMARY.equals(mode)
                ? ACTION_SELECT_PRIMARY : ACTION_SELECT_VIRTUAL);
    }

    /** 主线程先换选择及代次，再走原有 STOP；确认前 mode_ready=false，旧同步由 epoch 拒绝。 */
    private void selectMode(String mode) {
        if (selectedMode.equals(mode)) {
            return;
        }
        // 撤权前先取消在途手势，再切换模式代次与输入代次；与手势准入共用
        // 同一临界区，避免旧请求在取消后重新登记取消管道。关闭写端放在锁外。
        ParcelFileDescriptor cancelledWrite;
        synchronized (AppShizukuBridge.authorityLock()) {
            cancelledWrite = AppShizukuBridge.detachActiveGesture();
            selectedMode = mode;
            modeGeneration = UUID.randomUUID().toString();
            inputGeneration = UUID.randomUUID().toString();
        }
        AppShizukuBridge.closeGestureWrite(cancelledWrite);
        requestStop(ServiceClient.STOP_REASON_MODE_CHANGED);
    }

    /**
     * 主线程入口。先让在途响应失效并释放 VD，再发独立停止请求。
     * 停止期间收到的命令一律丢弃，只有该停止意图被受理后的新同步才可接收新命令。
     * STOP 不等待同步、设备工作或清理：这里只做本地失效与持久化，网络在专用 worker。
     */
    private void requestStop(String reason) {
        requestStop(reason, false);
    }

    private void requestStop(String reason, boolean newIntent) {
        DiagnosticLog.event(DiagnosticLog.Event.STOP_REQUESTED, null, reason);
        // 本地 STOP 立即取消在途手势；已派发的事件不保证撤回，旧输入代次也不得再用。
        // 取消、代次轮换与 stopPending 在同一临界区完成，准入方不可能在
        // authority 检查之后、取消管道登记之前插入旧手势。
        boolean alreadyPending;
        ParcelFileDescriptor cancelledWrite;
        synchronized (AppShizukuBridge.authorityLock()) {
            alreadyPending = stopPending;
            cancelledWrite = AppShizukuBridge.detachActiveGesture();
            inputGeneration = UUID.randomUUID().toString();
            stopPending = true;
        }
        AppShizukuBridge.closeGestureWrite(cancelledWrite);
        displayWakeScheduler.onStopRequested();
        cancelPendingPreviewWake();
        hasLastPreviewWake = false;
        if (application != null) {
            application.previewHudTracker().clearActive();
        }
        commandEpoch++;
        application.previewContent.hide();
        displays.release();
        displayError = null;
        // STOP 同步期间再次请求时，用户停止覆盖模式切换；用户停止一经请求便保持最高优先级。
        pendingStopReason = alreadyPending
                && ServiceClient.STOP_REASON_USER.equals(pendingStopReason)
                ? ServiceClient.STOP_REASON_USER : reason;
        stopError = null;
        // 新意图必须取得新的进程内单调序号；只有本次运行中尚未送达的同一意图才可复用序号。
        if (newIntent || !alreadyPending || stopDelivered) {
            stopSeq++;
            DiagnosticLog.event(DiagnosticLog.Event.STOP_SEQ_ADVANCED, null, null);
        }
        stopDelivered = false;
        // 即使进程在停止同步失败后被系统重建，也必须继续同步停止，不能重新创建旧 VD。
        // 保存失败不回滚停止；内存中的待同步意图仍生效，并阻断新准入。
        if (!getSharedPreferences(PREFERENCES, MODE_PRIVATE).edit()
                .putBoolean(STOP_PENDING, true)
                .putString(STOP_PENDING_REASON, pendingStopReason)
                .putLong(STOP_SEQ, stopSeq)
                .commit()) {
            stopError = "停止意图保存失败；本次运行仍保持本地停止，请恢复存储后再重启后台。";
        }
        // 先派发独立停止请求，再发布状态、移除预览窗。停止不等设备或清理。
        sendStop();
        updates.installer.interrupt();
        publishState();
    }

    private boolean localModeReady() {
        return !stopPending && !shuttingDownBackground && !rotationInFlight
                && (supervisor == null || !supervisor.isRotating());
    }

    /**
     * 立即回推一拍控制同步。槽位忙时只置合并位；槽位释放后统一补发一拍，
     * 不排积压请求。调用方都在主线程。
     */
    private void requestImmediateSync() {
        if (destroyed || !foreground) {
            return;
        }
        if (supervisor != null && !supervisor.configReady()) {
            return;
        }
        if (syncInFlight) {
            syncRequested = true;
            return;
        }
        sendSync();
    }

    /**
     * prepare_display 回复 flush 后由 Shizuku 桥线程投递到主线程。旧代次、
     * STOP 或已被清理的注册不再唤醒；仍存活的准备按创建命令唤醒一拍同步。
     */
    private void onDisplayPrepared(String createCommandId, long preparationEpoch) {
        if (destroyed || !foreground || stopPending) {
            return;
        }
        DisplayHelperProvider provider = displayHelperProvider();
        if (provider == null || !provider.hasPreparedDisplay(createCommandId, preparationEpoch)) {
            return;
        }
        displayWakeScheduler.onPrepared(createCommandId, commandEpoch);
    }

    private void onPreviewInputWake(String createCommandId, boolean postDispatch) {
        if (destroyed || !foreground || stopPending || !previewVisibleNow()
                || !powerInteractiveNow() || !matchesCurrentDisplay(createCommandId)) {
            return;
        }
        if (supervisor != null && !supervisor.configReady()) {
            return;
        }
        long now = SystemClock.elapsedRealtime();
        long delayMs = PreviewSyncCadence.wakeDelayMs(
                now, lastPreviewWakeMs, hasLastPreviewWake, postDispatch);
        if (delayMs <= 0L) {
            cancelPendingPreviewWake();
            lastPreviewWakeMs = now;
            hasLastPreviewWake = true;
            requestImmediateSync();
            return;
        }
        // Single-slot trailing-edge coalescing bound to the current commandEpoch.
        cancelPendingPreviewWake();
        final long capturedEpoch = commandEpoch;
        final String capturedCreate = createCommandId;
        Runnable task = new Runnable() {
            @Override public void run() {
                if (pendingPreviewWake != this) {
                    return;
                }
                pendingPreviewWake = null;
                if (capturedEpoch != commandEpoch || destroyed || !foreground || stopPending
                        || !previewVisibleNow() || !powerInteractiveNow()
                        || !matchesCurrentDisplay(capturedCreate)) {
                    return;
                }
                lastPreviewWakeMs = SystemClock.elapsedRealtime();
                hasLastPreviewWake = true;
                requestImmediateSync();
            }
        };
        pendingPreviewWake = task;
        main.postDelayed(task, delayMs);
    }

    private void cancelPendingPreviewWake() {
        if (pendingPreviewWake != null) {
            main.removeCallbacks(pendingPreviewWake);
            pendingPreviewWake = null;
        }
    }

    private boolean matchesCurrentDisplay(String createCommandId) {
        if (createCommandId == null || createCommandId.isEmpty() || displays == null) {
            return false;
        }
        VirtualDisplayHost.Descriptor current = displays.descriptor();
        return current != null && createCommandId.equals(current.generation);
    }

    private boolean previewVisibleNow() {
        return (previewPageOpen() && displays != null && displays.descriptor() != null)
                || (previewOverlay != null && previewOverlay.isShowing());
    }

    private boolean previewPageOpen() {
        return application != null && application.previewPageVisible()
                && ServiceClient.MODE_VIRTUAL.equals(selectedMode);
    }

    private boolean activeVirtualSession() {
        return latestControl != null && latestControl.session != null
                && "active".equals(latestControl.session.state)
                && ServiceClient.MODE_VIRTUAL.equals(latestControl.session.mode);
    }

    private boolean powerInteractiveNow() {
        return powerManager != null && powerManager.isInteractive();
    }

    private long syncIntervalMs() {
        return PreviewSyncCadence.syncIntervalMs(
                foreground, destroyed, stopPending, controlFresh(),
                previewVisibleNow(), activeVirtualSession(), powerInteractiveNow());
    }

    private static String hudDisplayKey(VirtualDisplayHost.Descriptor display) {
        if (display == null) {
            return null;
        }
        return display.generation + '|' + display.width + '|' + display.height
                + '|' + display.rotation;
    }

    private PreviewContentTracker.Window previewWindow(VirtualDisplayHost.Descriptor display,
            boolean visible, boolean interactive, boolean unlocked, long now) {
        PreviewContentTracker tracker = application.previewContent;
        if (destroyed || !foreground || stopPending || !visible || !interactive || !unlocked
                || display == null || !ServiceClient.MODE_VIRTUAL.equals(selectedMode)
                || !controlFresh() || (latestControl.session != null
                        && "ended".equals(latestControl.session.state))) {
            tracker.hide();
            return null;
        }
        return tracker.visible(display.displayId, display.generation, activeVirtualSession(),
                now, lastSyncElapsedMs + ControlState.STALE_AFTER_MS + 1);
    }

    boolean updateIdle() {
        return !destroyed && foreground && mainActivityVisible && !shuttingDownBackground
                && !rotationInFlight && !stopPending && supervisor != null && !supervisor.isRotating()
                && controlFresh() && controlViewIdle(latestControl) && powerInteractiveNow()
                && keyguardManager != null && !keyguardManager.isKeyguardLocked();
    }

    void updateSync() { requestImmediateSync(); }

    void pauseForInstall(String instance, java.util.function.Consumer<Boolean> done) {
        supervisor.pauseForInstall(instance, valid -> main.post(() -> done.accept(valid)));
    }

    void stopForInstall(String instance, java.util.function.Consumer<Boolean> done) {
        supervisor.stopForInstall(instance, valid -> main.post(() -> done.accept(valid)));
    }

    boolean serviceGone(String instance) {
        return destroyed || supervisor == null || supervisor.installProcessGone(instance);
    }

    void resumeAfterInstall() {
        if (!destroyed && !shuttingDownBackground && supervisor != null) {
            supervisor.resumeAfterInstall();
            requestImmediateSync();
        }
    }

    private void sendSync() {
        if (syncInFlight || !foreground) {
            return;
        }
        // 配置组与两枚令牌尚未就绪时不发控制同步，避免把尚无端口的启动窗口
        // 误报成连接失败；监督器就绪后的下一拍会自然恢复。
        if (supervisor != null && !supervisor.configReady()) {
            return;
        }
        syncInFlight = true;
        final long syncId = ++activeSyncId;
        long requestEpoch = commandEpoch;
        boolean visible = notificationsEnabled();
        Boolean powerInteractive = powerManager == null ? null : powerManager.isInteractive();
        Boolean keyguardLocked = keyguardManager == null ? null : keyguardManager.isKeyguardLocked();
        // 主线程在构造候选时冻结显示、命令回执和采样资格；时区偏移本身留给发送线程，
        // 在复检可见性/停止代次之后、编码之前读取。
        final String selectedModeAtBuild = selectedMode;
        final String modeGenerationAtBuild = modeGeneration;
        final String inputGenerationAtBuild = inputGeneration;
        final String stopReasonAtBuild = pendingStopReason;
        final boolean modeReady = localModeReady();
        final VirtualDisplayHost.Descriptor primary = primaryDisplay();
        final VirtualDisplayHost.Descriptor display = displays.descriptor();
        final ServiceClient.DisplayLost displayLost = pendingDisplayLost;
        final List<ServiceClient.CommandResult> results = new ArrayList<>(pendingResults.values());
        final List<String> messageAcks = messageAcksForRequest();
        final Long syncStopSeq = stopPending ? stopSeq : null;
        final boolean stopAtBuild = stopPending;
        final long nowElapsed = SystemClock.elapsedRealtime();
        final PreviewContentTracker.Window preview = previewWindow(display,
                previewPageOpen() || (previewOverlay != null && previewOverlay.isShowing()),
                Boolean.TRUE.equals(powerInteractive), Boolean.FALSE.equals(keyguardLocked), nowElapsed);
        final long previewFrameMs = preview == null ? 0 : renderer.lastFrameMs(preview.generation);
        final UpdateLease.Request install = updates.installer.heartbeat();
        final boolean offsetCandidate = install == null && offsetCalibrationEligible(nowElapsed, stopAtBuild);
        final UtcOffsetCalibration.Candidate offsetMarker = offsetCandidate
                ? UtcOffsetCalibration.candidate(mainActivityVisible, visibilityGeneration, stopAtBuild)
                : null;
        syncWorker.execute(() -> {
            try {
                // 发送前复检：主界面关闭/换代、本地停止、服务销毁或前台失活都会丢弃样本，
                // 但仍按原样发送控制同步。尝试时刻已在主线程记录，失败也会遵守同一间隔。
                Integer utcOffsetMinutes = null;
                if (offsetMarker != null && offsetMarker.stillEligible(mainActivityVisible,
                        visibilityGeneration, stopPending, foreground, destroyed)) {
                    utcOffsetMinutes = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60000;
                }
                ServiceClient.SyncRequest request = new ServiceClient.SyncRequest(
                        selectedModeAtBuild, modeGenerationAtBuild, inputGenerationAtBuild,
                        modeReady,
                        foreground && visible, visible, foreground,
                        powerInteractive, keyguardLocked, primary, display, displayLost,
                        results, messageAcks, syncStopSeq, stopReasonAtBuild, utcOffsetMinutes,
                        preview, previewFrameMs, install);
                ConnectionConfig config = loadConfig();
                ServiceClient.SyncResponse response = client.sync(config, request);
                main.post(() -> finishSync(syncId, requestEpoch, request, response));
            } catch (ConnectionConfig.ConfigException error) {
                main.post(() -> networkFailure(syncId, requestEpoch, "连接配置无效", error.getMessage()));
            } catch (ServiceClient.ServiceException error) {
                main.post(() -> networkFailure(syncId, requestEpoch, error.title, error.getMessage()));
            }
        });
    }

    /** 本拍是否满足“主界面打开 + 最近空闲视图 + 采样间隔”的校准前提。 */
    private boolean offsetCalibrationEligible(long nowElapsedMs, boolean stop) {
        if (!mainActivityVisible || stop || !foreground || destroyed ||
                shuttingDownBackground || rotationInFlight) {
            return false;
        }
        if (serviceInstanceId == null || latestControl == null || lastSyncElapsedMs < 0 ||
                nowElapsedMs - lastSyncElapsedMs > ControlState.STALE_AFTER_MS) {
            return false;
        }
        if (!controlViewIdle(latestControl)) {
            return false;
        }
        return utcOffsetCalibration.attempt(serviceInstanceId, true, nowElapsedMs);
    }

    /** 控制视图是否同时表示“无启动中/活跃会话、无当前工作位”。 */
    private static boolean controlViewIdle(ServiceClient.ControlView view) {
        return view != null && view.availability != null && "ready".equals(view.availability.state) &&
                (view.session == null || "ended".equals(view.session.state)) && view.work == null;
    }

    private void finishSync(long syncId, long requestEpoch, ServiceClient.SyncRequest request,
            ServiceClient.SyncResponse response) {
        try {
            // 成功响应说明服务已处理本拍请求；已发送的确认可移除，传输失败路径不会到这里。
            for (String id : request.messageAcks) {
                pendingMessageAcks.remove(id);
            }
            if (destroyed || requestEpoch != commandEpoch) {
                DiagnosticLog.event(DiagnosticLog.Event.RESPONSE_DISCARDED, response.requestId,
                        destroyed ? "service_destroyed" : "epoch_changed");
                return;
            }
            boolean instanceChanged = acceptSync(request, response);
            if (instanceChanged) {
                displayWakeScheduler.onInstanceChanged();
            }
            // 消息与执行权威无关；服务实例变化时仍保留 App 私有消息并继续确认。
            mergeMessages(response.messages);
            // 响应内新执行的命令还未上报；只能确认发出请求时已带上的那一批结果。
            for (ServiceClient.CommandResult sent : request.results) {
                pendingResults.remove(sent.id, sent);
            }
            if (request.displayLost != null && request.displayLost == pendingDisplayLost) {
                pendingDisplayLost = null;
            }
            if (response.stop != null && stopPending && response.stop.seq == stopSeq
                    && ServiceClient.isStopState(response.stop.state)) {
                // 本拍携带了 stop_pending 且服务确认了同一序号：停止边界已绑定。
                confirmStop(requestEpoch);
            }
            // 实例变化的第一拍只完成恢复握手：待下一拍同步上报本实例的 display 事实后再执行命令。
            ArrayList<String> deliveredIds = new ArrayList<>(response.commands.size());
            for (ServiceClient.Command command : response.commands) {
                if (command != null && command.id != null) {
                    deliveredIds.add(command.id);
                }
            }
            ArrayList<String> executedIds = new ArrayList<>(deliveredIds.size());
            if (!instanceChanged && !stopPending) {
                for (ServiceClient.Command command : response.commands) {
                    execute(command);
                    if (command != null && command.id != null) {
                        executedIds.add(command.id);
                    }
                }
            } else if (!response.commands.isEmpty()) {
                DiagnosticLog.event(DiagnosticLog.Event.RESPONSE_DISCARDED, response.requestId,
                        instanceChanged ? "instance_changed" : "stop_pending");
            }
            publishState();
            updates.synced(this, request.install, response);
            displayWakeScheduler.onSyncCompleted(requestEpoch, deliveredIds, executedIds,
                    instanceChanged, stopPending);
        } finally {
            // 槽位按本次请求身份释放：STOP 换代或销毁都不会让同步槽永久卡住。
            if (syncId == activeSyncId) {
                syncInFlight = false;
                if (syncRequested && !destroyed && foreground) {
                    syncRequested = false;
                    sendSync();
                }
            }
        }
    }

    /** 冻结本拍要发送的确认，最多 32 条；未发送的留在队列中由后续拍次继续。 */
    private List<String> messageAcksForRequest() {
        ArrayList<String> acks = new ArrayList<>(Math.min(
                pendingMessageAcks.size(), ServiceClient.MAX_MESSAGE_ACKS));
        for (String id : pendingMessageAcks) {
            if (acks.size() == ServiceClient.MAX_MESSAGE_ACKS) {
                break;
            }
            acks.add(id);
        }
        return acks;
    }

    /**
     * 把本次响应的消息并入 App 私有存储。只有落盘成功后才确认并通知；
     * 落盘失败时保留待处理集合，下一次成功同步继续尝试，不产生服务端已读语义。
     */
    private void mergeMessages(List<ServiceClient.Message> delivered) {
        if (messageStore == null) {
            return;
        }
        ArrayList<String> deliveredIds = new ArrayList<>();
        if (delivered != null && !delivered.isEmpty()) {
            String receivedAt = MessageStore.receivedAtNow();
            ArrayList<MessageList.Item> incoming = new ArrayList<>(delivered.size());
            for (ServiceClient.Message message : delivered) {
                incoming.add(new MessageList.Item(message.id, message.seq, message.title,
                        message.message, message.createdAt, false, receivedAt));
                deliveredIds.add(message.id);
            }
            for (MessageList.Item item : messageStore.merge(incoming)) {
                pendingPersistMessages.put(item.id, item);
            }
        }
        flushMessagePersistence();
        // 服务会重发未确认消息。App 重启后内存确认队列为空，已落盘的重复投递也必须确认，
        // 否则服务会一直重发；尚未落盘的新消息仍由 pendingPersistMessages 挡住。
        for (String id : deliveredIds) {
            if (messageStore.find(id) != null && !pendingPersistMessages.containsKey(id)) {
                pendingMessageAcks.add(id);
            }
        }
    }

    private void flushMessagePersistence() {
        if (messageStore == null || pendingPersistMessages.isEmpty()) {
            return;
        }
        MessageBannerLogic.flush(pendingPersistMessages, messageStore::persist, messageStore::find,
                pendingMessageAcks, this::notifyMessage, banner::offer);
    }

    private Intent messageIntent(String id) {
        return PrimaryDisplayUi.controlIntent(this)
                .setAction(MainActivity.ACTION_OPEN_MESSAGE)
                .putExtra(MainActivity.EXTRA_MESSAGE_ID, id)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
    }

    /** 每条新消息一条独立通知；频道/权限不可用时静默跳过，标题与正文不进入日志。 */
    private void notifyMessage(MessageList.Item message) {
        if (!notificationsEnabled(this, CHANNEL_ID_MESSAGES)) {
            return;
        }
        String title = MessageList.displayTitle(message.title,
                getString(R.string.message_notification_title));
        String body = MessageList.oneLineSnippet(message.message, MAX_NOTIFICATION_CODE_POINTS);
        Intent open = messageIntent(message.id);
        PendingIntent pending = PendingIntent.getActivity(this,
                100000 + Math.floorMod(message.id.hashCode(), 100000), open,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE,
                PrimaryDisplayUi.options());
        Notification notification = new Notification.Builder(this, CHANNEL_ID_MESSAGES)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(title)
                .setContentText(body)
                .setStyle(new Notification.BigTextStyle().bigText(body))
                .setContentIntent(pending)
                .setAutoCancel(true)
                .setGroup(MESSAGE_GROUP)
                .setCategory(Notification.CATEGORY_MESSAGE)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .build();
        try {
            notifications.notify(message.id, MESSAGE_NOTIFICATION_ID, notification);
        } catch (SecurityException unavailableAfterCheck) {
            // 检查后权限被撤销：跳过本条通知，消息仍保存在 App 私有存储中。
        }
    }

    private void sendStop() {
        if (!StopSyncPolicy.shouldSend(stopPending, stopSeq, stopInFlight, foreground)) {
            return;
        }
        stopInFlight = true;
        long requestEpoch = commandEpoch;
        long requestSeq = stopSeq;
        String requestReason = pendingStopReason;
        stopWorker.execute(() -> {
            try {
                ServiceClient.StopAck ack = client.stop(loadConfig(), requestSeq, requestReason);
                main.post(() -> finishStop(requestEpoch, requestSeq, ack));
            } catch (ConnectionConfig.ConfigException error) {
                main.post(() -> stopFailure(requestEpoch, requestSeq, "连接配置无效", error.getMessage()));
            } catch (ServiceClient.ServiceException error) {
                main.post(() -> stopFailure(requestEpoch, requestSeq, error.title, error.getMessage()));
            }
        });
    }

    /**
     * 只有同一 App 实例、同一停止序号且被受理的确认才清除 pending。服务实例可以不同：
     * 停止意图不因服务重启而作废，确认仍属于原意图。
     */
    private void finishStop(long requestEpoch, long requestSeq, ServiceClient.StopAck ack) {
        stopInFlight = false;
        if (destroyed) {
            return;
        }
        if (!ack.accepted || ack.stopSeq != requestSeq) {
            stopError = "服务未受理本次停止，正在重试。";
            publishState();
            return;
        }
        if (requestEpoch != commandEpoch || requestSeq != stopSeq || !stopPending) {
            // 停止已在本地被更新的意图覆盖；这一确认不再清除当前 pending。
            DiagnosticLog.event(DiagnosticLog.Event.RESPONSE_DISCARDED, null, "stop_superseded");
            publishState();
            return;
        }
        DiagnosticLog.event(DiagnosticLog.Event.STOP_CONFIRMED, null, null);
        // 迟到但被受理的确认仍证明服务已绑定该停止边界；记录后不再改动本地当前意图。
        publishState();
    }

    private void confirmStop(long requestEpoch) {
        stopPending = false;
        stopError = null;
        pendingStopReason = ServiceClient.STOP_REASON_USER;
        stopDelivered = true;
        // 使停止确认之前发出的同步失效，不能在确认后再接受它携带的旧 create。
        commandEpoch = Math.max(commandEpoch, requestEpoch + 1);
        getSharedPreferences(PREFERENCES, MODE_PRIVATE).edit()
                .putBoolean(STOP_PENDING, false)
                .putString(STOP_PENDING_REASON, ServiceClient.STOP_REASON_USER)
                .putLong(STOP_SEQ, stopSeq)
                .apply();
    }

    private void stopFailure(long requestEpoch, long requestSeq, String title, String detail) {
        stopInFlight = false;
        if (destroyed || requestSeq != stopSeq) {
            return;
        }
        // stopPending 不清除；每秒按同一意图重试，本地 VD 始终保持释放。
        stopError = title + "：" + detail;
        publishState();
    }

    /** 每次请求重读配置，部署或换凭据无需重启 Activity/服务。 */
    private ConnectionConfig loadConfig() throws ConnectionConfig.ConfigException {
        ConnectionConfig config = ConnectionConfig.load(new File(getFilesDir(),
                "self-deploy/connection.json"));
        if (config == null) {
            throw new ConnectionConfig.ConfigException("尚未配置连接；请打开控制 App 完成自部署初始化。");
        }
        return config;
    }

    private void networkFailure(long syncId, long requestEpoch, String title, String detail) {
        if (syncId != activeSyncId) {
            return;
        }
        // 先无条件按请求身份释放槽位：STOP 换代后旧请求超时/失败不得永久占槽。
        syncInFlight = false;
        if (destroyed) {
            return;
        }
        boolean pendingRequest = syncRequested;
        syncRequested = false;
        if (requestEpoch != commandEpoch) {
            // 旧代次失败只释放槽位；当前代次确实有合并请求时才补发一拍。
            if (pendingRequest) {
                sendSync();
            }
            return;
        }
        displayWakeScheduler.onSyncFailed(requestEpoch);
        cancelPendingPreviewWake();
        if (application != null) {
            application.previewHudTracker().clearActive();
        }
        if (connected || !failureReported) {
            DiagnosticLog.event(DiagnosticLog.Event.DISCONNECTED, null, "control_request_failed");
            failureReported = true;
        }
        connected = false;
        connectionTitle = title;
        connectionDetail = detail;
        // 失鲜后界面必须进入未知；不保留缓存 active 作为当前事实。
        lastSyncElapsedMs = -1;
        latestControl = null;
        publishState();
    }

    /**
     * 接受一次成功同步。返回 true 表示服务实例切换：旧命令/回执/视图失效，
     * 但停止意图保留；本拍不执行任何命令，下一拍先上报本实例实际 display。
     */
    private boolean acceptSync(ServiceClient.SyncRequest request, ServiceClient.SyncResponse response) {
        boolean changed = serviceInstanceId != null
                && !serviceInstanceId.equals(response.serviceInstanceId);
        if (changed) {
            DiagnosticLog.event(DiagnosticLog.Event.INSTANCE_CHANGED, response.serviceInstanceId, null);
            commandEpoch++;
            cancelPendingPreviewWake();
            hasLastPreviewWake = false;
            if (application != null) {
                application.previewContent.hide();
                application.previewHudTracker().clearAll();
            }
            lastHudDisplayKey = null;
            // 服务实例更换使旧手势绑定失效：先摘下在途手势写端，再轮换输入代次；
            // 关闭写端放在锁外，避免在授权锁内执行 I/O。
            ParcelFileDescriptor cancelledWrite;
            synchronized (AppShizukuBridge.authorityLock()) {
                cancelledWrite = AppShizukuBridge.detachActiveGesture();
                inputGeneration = UUID.randomUUID().toString();
            }
            AppShizukuBridge.closeGestureWrite(cancelledWrite);
            displays.release();
            executedCommands.clear();
            pendingResults.clear();
            displayError = "本机服务实例已更换，旧虚拟屏幕与命令已清除；等待新的恢复结果。";
            lastRevision = -1;
            latestControl = null;
            // App 私有消息与已读状态不随服务实例切换清除；确认队列仍可继续发送。
        }
        serviceInstanceId = response.serviceInstanceId;
        boolean hudRevisionAccepted = changed || latestControl == null
                || response.control.revision >= lastRevision;
        // 同实例 revision 单调；旧/重复视图不得覆盖新的当前事实。实例切换后以新视图重新起算。
        if (changed || latestControl == null || response.control.revision > lastRevision) {
            latestControl = response.control;
            lastRevision = response.control.revision;
            // 历史摘要只用于展示，永远不参与主文案、授权或准入。
            if (response.control.session != null
                    && "ended".equals(response.control.session.state)) {
                lastEndedSessionSummary = ControlState.historySession(response.control.session);
            }
            if (response.control.work != null) {
                lastObservedWorkSummary = ControlState.historyWork(response.control.work);
            } else if (response.control.lastWork != null) {
                lastObservedWorkSummary = ControlState.historyLastWork(response.control.lastWork);
            }
            DiagnosticLog.event(DiagnosticLog.Event.CONTROL_UPDATED, response.serviceInstanceId,
                    response.control.availability.state, -1, -1, null);
        }
        if (!connected) {
            DiagnosticLog.event(DiagnosticLog.Event.CONNECTED, response.serviceInstanceId, null);
        }
        failureReported = false;
        connected = true;
        lastSyncElapsedMs = SystemClock.elapsedRealtime();
        // HUD 在 revision >= lastRevision 时更新（dispatchText 可在不递增 revision 时演化 HUD）。
        if (application != null && hudRevisionAccepted) {
            VirtualDisplayHost.Descriptor hudDisplay = displays == null ? null : displays.descriptor();
            lastHudDisplayKey = hudDisplayKey(hudDisplay);
            if (application.previewContent.accept(request.previewWindow, response.previewContent,
                    lastSyncElapsedMs)) {
                application.previewHudTracker().clearActive();
            }
            application.previewHudTracker().update(
                    response.serviceInstanceId,
                    true,
                    stopPending,
                    selectedMode,
                    hudDisplay == null ? null : hudDisplay.generation,
                    hudDisplay == null ? 0 : hudDisplay.width,
                    hudDisplay == null ? 0 : hudDisplay.height,
                    hudDisplay == null ? 0 : hudDisplay.rotation,
                    response.previewHud,
                    lastSyncElapsedMs, application.previewContent.showingLive());
        }
        // 成功同步本身就是该实例的一份空闲视图；下一拍才允许附带偏移样本。
        utcOffsetCalibration.observe(response.serviceInstanceId,
                controlViewIdle(response.control) && !stopPending && !shuttingDownBackground && !destroyed,
                lastSyncElapsedMs);
        connectionTitle = "已连接 · 共同契约 " + ServiceClient.CONTRACT_VERSION;
        connectionDetail = "控制同步已确认（" + response.control.availability.state + "）";
        return changed;
    }

    /**
     * 主线程准入：只在契约精确匹配、无本地停止、模式就绪且服务视图可用时执行显示命令。
     * 历史 retired attempt 只作为本机事实展示，不阻止新的精确创建。
     */
    private void execute(ServiceClient.Command command) {
        if (command == null || command.id == null) {
            return;
        }
        if (!executedCommands.add(command.id)) {
            return;
        }
        DiagnosticLog.event(DiagnosticLog.Event.COMMAND_START, command.id, null);
        String error = null;
        try {
            if (stopPending) {
                throw new IllegalStateException("local_stop_pending");
            }
            // 创建新屏需要完整 ready；关闭原屏是收尾通道，只要控制视图仍新鲜即可执行，
            // 否则 recovering/清理中的旧资源将永远无法被精确释放。
            if (command.createsDisplay()) {
                if (!freshControlAvailable(SystemClock.elapsedRealtime())) {
                    throw new IllegalStateException("control_not_ready");
                }
                if (!ServiceClient.MODE_VIRTUAL.equals(selectedMode)) {
                    throw new IllegalStateException("mode_not_virtual");
                }
                if (!foreground || !notificationsEnabled()) {
                    throw new IllegalStateException("stop_channel_unavailable");
                }
                long epoch = commandEpoch;
                DisplayHelperProvider provider = displayHelperProvider();
                DisplayHelperProvider.PreparedDisplay prepared = provider == null
                        ? null : provider.takePreparedDisplay(command.id);
                Runnable releaseBinding = prepared == null ? null
                        : () -> provider.releaseDisplay(command.id);
                displays.create(command.id, command.width, command.height, command.densityDpi,
                        () -> !destroyed && !stopPending && commandEpoch == epoch,
                        (result, dispatched) -> finishDisplayCommand(command, epoch, true, result, dispatched),
                        prepared == null ? null : prepared.endpoint,
                        prepared == null ? -1 : prepared.uid, releaseBinding);
                return;
            }
            if (!freshControlView(SystemClock.elapsedRealtime())) {
                throw new IllegalStateException("control_stale");
            }
            if (command.cancelsCreate()) {
                if (command.targetAppInstanceId == null
                        || command.targetAppInstanceId.isEmpty()
                        || command.targetCreateCommandId == null
                        || command.targetCreateCommandId.isEmpty()) {
                    throw new IllegalArgumentException("cancel_create_target_missing");
                }
                if (!application.instanceId.equals(command.targetAppInstanceId)) {
                    throw new IllegalStateException("cancel_create_foreign_instance");
                }
                long epoch = commandEpoch;
                DisplayHelperProvider provider = displayHelperProvider();
                if (provider != null) {
                    provider.discardPreparedDisplay(command.targetCreateCommandId);
                }
                displays.cancelCreate(command.targetCreateCommandId,
                        result -> finishDisplayCommand(command, epoch, false, result, null));
                return;
            }
            // close_display 只回收命令精确指向的、本实例持有的那个屏幕。缺少目标时拒绝执行，
            // 绝不回退为“释放当前任意屏幕”，以免误伤后来创建的新 generation。
            if (command.targetAppInstanceId == null || command.targetDisplayId == null
                    || command.targetDisplayId <= 0 || command.targetGeneration == null) {
                throw new IllegalArgumentException("close_display_target_missing");
            }
            if (application.instanceId.equals(command.targetAppInstanceId)) {
                long epoch = commandEpoch;
                displays.releaseTarget(command.targetDisplayId, command.targetGeneration,
                        result -> finishDisplayCommand(command, epoch, false, result, null));
                return;
            }
            // 更早 App 实例的资源归属已随其实例失效；不得触碰本实例的屏幕，
            // 仅回执失败，由服务按其后事实核验物理释放。
            throw new IllegalStateException("close_display_foreign_instance");
        } catch (IllegalArgumentException | IllegalStateException | SecurityException
                | UnsupportedOperationException failure) {
            // 设备调用边界：上报受控原因码，保留实际 descriptor，不伪造成功或重建。
            error = failure.getMessage() == null ? "display_command_failed" : failure.getMessage();
            displayError = displayErrorText(error);
        }
        pendingResults.put(command.id, new ServiceClient.CommandResult(command.id, error == null, error,
                command.createsDisplay() ? Boolean.FALSE : null));
        DiagnosticLog.event(DiagnosticLog.Event.COMMAND_END, command.id,
                error == null ? null : "display_command_failed");
        requestImmediateSync();
    }

    /** 控制视图必须新鲜且服务报告可用，才允许任何显示副作用。 */
    private boolean freshControlAvailable(long now) {
        return connected && latestControl != null
                && lastSyncElapsedMs >= 0
                && now - lastSyncElapsedMs <= ControlState.STALE_AFTER_MS
                && "ready".equals(latestControl.availability.state);
    }

    /** 收尾命令只要求控制视图新鲜；availability 可以处于 recovering/blocked。 */
    private boolean freshControlView(long now) {
        return connected && latestControl != null
                && lastSyncElapsedMs >= 0
                && now - lastSyncElapsedMs <= ControlState.STALE_AFTER_MS;
    }

    private static String displayErrorText(String code) {
        switch (code) {
            case "display_create_in_progress": return "虚拟屏正在创建，等待确认。";
            case "display_attempt_retired": return "该虚拟屏创建尝试已经退休，不能重复使用同一命令身份。";
            case "display_create_target_missing": return "取消创建命令缺少原创建命令身份，已拒绝执行。";
            case "display_create_target_unknown": return "取消创建目标不属于本 App 当前或退休尝试。";
            case "cancel_create_foreign_instance": return "取消创建目标属于旧 App 实例，已拒绝触碰本实例资源。";
            case "display_create_timeout": return "虚拟屏创建超时，已按未确认处理。";
            case "display_verify_timeout": return "虚拟屏策略复核超时，已按未确认处理。";
            case "display_create_cancelled": return "虚拟屏创建已被停止取消。";
            case "display_create_unconfirmed": return "虚拟屏创建未被系统确认。";
            case "display_ime_hide_unconfirmed": return "虚拟屏输入法隐藏策略未获确认。";
            case "display_helper_unavailable": return "虚拟屏 root helper 不可用或已退出。";
            case "display_helper_died": return "虚拟屏 root helper 已退出，创建结果未确认。";
            case "display_release_identity_unknown": return "释放目标的显示屏身份不在本 App 记录中。";
            case "local_stop_pending": return "本地停止待同步，已拒绝旧命令。";
            case "control_not_ready": return "服务控制尚未就绪，已拒绝显示命令。";
            case "mode_not_virtual": return "当前已选择主屏共享，不能创建虚拟屏幕。";
            case "stop_channel_unavailable": return "通知停止入口不可见，已拒绝创建虚拟屏。";
            case "close_display_target_missing": return "释放命令缺少目标屏幕身份，已拒绝执行。";
            case "close_display_foreign_instance": return "释放目标属于旧 App 实例，已拒绝触碰本实例屏幕。";
            default: return "显示命令失败（" + code + "）。";
        }
    }

    /** 异步完成只对原命令代次权威；迟到结果不能恢复运行态、发布成功或操作更新的屏幕。 */
    private void finishDisplayCommand(ServiceClient.Command command, long epoch,
            boolean created, String error, Boolean dispatched) {
        if (destroyed || epoch != commandEpoch || stopPending) {
            DiagnosticLog.event(DiagnosticLog.Event.COMMAND_END, command.id, "display_command_cancelled");
            // 仍按原命令回执失败：本地处理已取消，不能留给服务一个永远不回执的命令。
            if (!destroyed) {
                pendingResults.put(command.id, new ServiceClient.CommandResult(
                        command.id, false, "display_command_cancelled", dispatched));
                // requestStop() releases the display before it records the STOP
                // intent; defer this wake so a coalesced sync can never be sent
                // under the new epoch without stop_pending.
                main.post(ControlService.this::requestImmediateSync);
            }
            return;
        }
        displayError = error == null ? null : displayErrorText(error);
        pendingResults.put(command.id, new ServiceClient.CommandResult(command.id, error == null, error,
                created ? dispatched : null));
        DiagnosticLog.event(DiagnosticLog.Event.COMMAND_END, command.id,
                error == null ? null : "display_command_failed");
        publishState();
        // Deferred for the same reason as the cancellation branch above: a
        // synchronous release during requestStop() must not race the STOP
        // intent into an ordinary sync.
        main.post(ControlService.this::requestImmediateSync);
    }

    private DisplayHelperProvider displayHelperProvider() {
        return application == null ? null : application.displayHelperProvider();
    }

    private boolean acceptsDisplayInput(int displayId) {
        VirtualDisplayHost host = displays;
        return host != null && host.acceptsDisplayInput(displayId);
    }

    /** 请求层门禁：携带显示代次的命令/截图必须匹配当前活动尝试的 App 实例与创建 UUID。 */
    private boolean acceptsDisplayRequest(String appInstance, String createCommand) {
        VirtualDisplayHost host = displays;
        return host != null && host.acceptsDisplayRequest(appInstance, createCommand);
    }

    @SuppressWarnings("deprecation")
    private VisualSample.Geometry measureVisualDisplay(String instance, String generation,
            DisplayInputGuard guard) {
        if (destroyed || stopPending || guard != SelfDeployShizuku.currentInputGuard()
                || !application.instanceId.equals(instance)) return null;
        boolean primary = generation.isEmpty();
        String mode = primary ? ServiceClient.MODE_PRIMARY : ServiceClient.MODE_VIRTUAL;
        if (!mode.equals(selectedMode)) return null;
        if (!primary && !guard.acceptsDisplayRequest(instance, generation)) return null;
        int id = primary ? Display.DEFAULT_DISPLAY : displays.visualDisplayId(generation);
        if (id < 0) return null;
        Display display = getSystemService(DisplayManager.class).getDisplay(id);
        if (display == null || !display.isValid() || display.getDisplayId() != id) return null;
        DisplayMetrics metrics = new DisplayMetrics();
        display.getRealMetrics(metrics);
        int rotation = display.getRotation();
        if (!display.isValid() || destroyed || stopPending || !mode.equals(selectedMode)
                || guard != SelfDeployShizuku.currentInputGuard()
                || (!primary && (!guard.acceptsDisplayRequest(instance, generation)
                        || displays.visualDisplayId(generation) != id))) return null;
        return new VisualSample.Geometry(id, metrics.widthPixels, metrics.heightPixels, rotation);
    }

    /**
     * Gesture authority snapshot: the requesting App instance, the local input
     * generation and the absence of a pending local STOP. The engine already
     * owns work admission; this check only proves the App-side facts the
     * private gesture request claims.
     */
    private boolean acceptsGestureAuthority(String appInstance, String mode,
            String displayGeneration, String generation) {
        synchronized (AppShizukuBridge.authorityLock()) {
            if (stopPending || application == null || !application.instanceId.equals(appInstance)
                    || mode == null || !selectedMode.equals(mode)
                    || generation == null || !generation.equals(inputGeneration)) {
                return false;
            }
            // A primary-mode gesture names the mode generation instead of a
            // created-display generation; both must still be the current one.
            return !ServiceClient.MODE_PRIMARY.equals(mode)
                    || (displayGeneration != null && displayGeneration.equals(modeGeneration));
        }
    }

    /** 权限、全局开关及本频道都必须可见，FGS 单独运行不代表用户能从通知停止。 */
    private boolean notificationsEnabled() {
        return notificationsEnabled(this, CHANNEL_ID);
    }

    /** 共用同一可观测判断，避免仅因常驻通知频道开启就误报停止可用。 */
    static boolean notificationsEnabled(Context context, String channelId) {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        NotificationChannel channel = manager.getNotificationChannel(channelId);
        return context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
                == PackageManager.PERMISSION_GRANTED
                && manager.areNotificationsEnabled() && channel != null
                && channel.getImportance() != NotificationManager.IMPORTANCE_NONE;
    }

    /**
     * 只读取当前主屏，不创建/拥有它。API 36 的 getDisplays() 默认排除 disabled display，
     * 再要求 DEFAULT_DISPLAY 有效且 STATE_ON；锁屏熄屏/禁用时上报 null，不沿用旧尺寸。
     * 主屏仅复用 VD 描述符的数据格式；generation 对应用户选择代次，旋转不更换授权代次。
     */
    @SuppressWarnings("deprecation")
    private VirtualDisplayHost.Descriptor primaryDisplay() {
        for (Display current : getSystemService(DisplayManager.class).getDisplays()) {
            if (current.getDisplayId() == Display.DEFAULT_DISPLAY) {
                if (!current.isValid() || current.getState() != Display.STATE_ON) {
                    return null;
                }
                DisplayMetrics metrics = new DisplayMetrics();
                current.getRealMetrics(metrics);
                return new VirtualDisplayHost.Descriptor(Display.DEFAULT_DISPLAY, metrics.widthPixels,
                        metrics.heightPixels, metrics.densityDpi, current.getRotation(), modeGeneration);
            }
        }
        return null;
    }

    private void publishState() {
        if (destroyed || !heavyInitialized || application == null || overlay == null
                || displays == null || messageStore == null) {
            return;
        }
        long now = SystemClock.elapsedRealtime();
        // 失鲜计时按发布时刻推进，不依赖响应回调；因此没有网络时界面也会进入未知。
        long age = lastSyncElapsedMs < 0 ? -1 : now - lastSyncElapsedMs;
        boolean fresh = connected && age >= 0 && age <= ControlState.STALE_AFTER_MS;
        // 生命周期回调之外，每次发布也重读最新 Activity 可见性，覆盖服务/Activity 的任意启动先后。
        // 预览页与主页同属控制界面：任一在前台时三态状态悬浮窗都让位。
        overlay.setTemporarilyHidden(application.controlUiVisible());
        boolean visible = notificationsEnabled();
        overlay.refreshPermission();
        VirtualDisplayHost.Descriptor display = displays.descriptor();
        boolean previewAvailable = ServiceClient.MODE_VIRTUAL.equals(selectedMode) && display != null;
        // 是否弹出独立预览悬浮窗只由纯 Java 判据决定：开关、模式、建屏、权限、预览页与代次收起；
        // 另加服务侧受权条件：本地 STOP 待同步或控制视图失鲜时不得继续展示旧画面。
        boolean showPreview = previewShouldShow(display, fresh);
        // 持有当前会话的虚拟屏不是清理风险；只有尚未确认释放的旧尝试才算本地风险。
        boolean cleanupPending = displays.cleanupPending();
        int unreadMessages = messageStore == null ? 0 : messageStore.unreadCount();
        ControlState snapshot = new ControlState(foreground, visible, overlay.ready(), overlay.visible(),
                overlay.issue(), foreground && visible, stopPending, stopSeq, stopError,
                selectedMode, primaryDisplay(), display, displayError, cleanupPending,
                fresh, fresh ? age : -1, connectionTitle, connectionDetail, serviceInstanceId,
                fresh ? latestControl : null, unreadMessages,
                lastEndedSessionSummary, lastObservedWorkSummary,
                supervisor == null ? SelfDeployStatus.inactive() : supervisor.status());
        boolean interactive = powerInteractiveNow();
        boolean previewVisible = previewAvailable && (showPreview || application.previewPageVisible());
        previewWindow(display, previewVisible, interactive,
                previewVisible && keyguardManager != null && !keyguardManager.isKeyguardLocked(), now);
        application.publish(snapshot);
        // 渲染器只在息屏时停止绘制；帧队列仍被排空，亮屏后无需重建 EGL 资源。
        if (renderer != null) {
            renderer.setPowerInteractive(interactive);
        }
        previewOverlay.render(snapshot, display, showPreview, null);
        String currentHudKey = hudDisplayKey(display);
        if (!fresh || stopPending || !application.previewContent.showingLive()
                || !ServiceClient.MODE_VIRTUAL.equals(selectedMode)
                || display == null) {
            application.previewHudTracker().clearActive();
            lastHudDisplayKey = null;
        } else if (lastHudDisplayKey != null && !lastHudDisplayKey.equals(currentHudKey)) {
            application.previewHudTracker().clearActive();
            lastHudDisplayKey = currentHudKey;
        } else if (lastHudDisplayKey == null) {
            lastHudDisplayKey = currentHudKey;
        }
        if (!previewVisibleNow()) {
            application.previewContent.hide();
            cancelPendingPreviewWake();
        }
        long nextIntervalMs = syncIntervalMs();
        if (PreviewSyncCadence.shouldRescheduleForFastCadence(lastSyncIntervalMs, nextIntervalMs)) {
            main.removeCallbacks(tick);
            main.postDelayed(tick, nextIntervalMs);
        }
        lastSyncIntervalMs = nextIntervalMs;
        // 三态面板展开时预览窗只显示不接收触摸：重叠区域的点击必须交给面板按钮，
        // 面板收起后恢复预览窗的拖动/双击/缩放。每秒发布时同步一次即可。
        previewOverlay.setTouchable(!overlay.panelOpen());
        overlay.setPreview(previewAvailable, previewOverlay != null && previewOverlay.isShowing());
        overlay.render(snapshot);
        banner.refresh();
        // 前台通知与 Activity、悬浮窗共用同一快照主文案；文案未变时不重复 notify。
        String summary = snapshot.summary();
        if (PreviewSyncCadence.shouldNotify(lastNotificationSummary, summary)) {
            lastNotificationSummary = summary;
            notifications.notify(NOTIFICATION_ID, notification(summary));
        }
    }

    /** 独立预览悬浮窗的显示判据；所有输入都来自本机当前事实，不写回任何授权。 */
    private boolean previewShouldShow(VirtualDisplayHost.Descriptor display, boolean fresh) {
        return fresh && !stopPending
                && PreviewLogic.shouldShowFloatingPreview(PreviewPreference.isEnabled(this), selectedMode,
                        display != null, display == null ? null : display.generation, dismissedGeneration,
                        Settings.canDrawOverlays(this), application.previewPageVisible());
    }

    /** 配置变更时复用同一失鲜判据，不依赖上一次发布留下的布尔值。 */
    private boolean controlFresh() {
        return connected && latestControl != null && lastSyncElapsedMs >= 0
                && SystemClock.elapsedRealtime() - lastSyncElapsedMs <= ControlState.STALE_AFTER_MS;
    }

    /** Activity 生命周期变化时立即切换窗口，并由同一次发布同步界面与通知文案。 */
    private void onMainActivityVisibility(boolean visible) {
        if (destroyed || overlay == null) {
            return;
        }
        publishState();
    }

    private void onPreviewActivityVisibility(boolean visible) {
        if (destroyed) {
            return;
        }
        // 预览页进入/退出会同时改变三态窗与预览窗的可见性，立即按当前事实重算一次。
        publishState();
    }

    /** 三态面板的预览开关：显示中则按当前代次临时收起，否则打开总开关并立即拉回。 */
    private void togglePreview() {
        VirtualDisplayHost.Descriptor display = displays.descriptor();
        if (previewOverlay != null && previewOverlay.isShowing()) {
            dismissedGeneration = display == null ? null : display.generation;
        } else {
            PreviewPreference.setEnabled(this, true);
            dismissedGeneration = null;
        }
        publishState();
    }

    /** 点 × 只把当前虚拟屏代次记为临时收起；持久化总开关不受影响。 */
    private void dismissPreview(String generation) {
        if (generation == null || generation.isEmpty()) {
            return;
        }
        dismissedGeneration = generation;
        publishState();
    }

    @Override public void onConfigurationChanged(Configuration configuration) {
        super.onConfigurationChanged(configuration);
        if (overlay == null) {
            return;
        }
        overlay.reposition();
        // 显式传入新配置：旋转/系统深浅色切换后立即按新 Configuration 重刷悬浮窗调色板与文字，
        // 只更新 drawable/文字色，不关闭或重建窗口，用户位置与形态保持不变。
        // 独立预览窗同样按新配置重算位置/尺寸与调色板；是否显示仍由同一判据决定。
        VirtualDisplayHost.Descriptor display = displays.descriptor();
        previewOverlay.render(application.state(), display,
                previewShouldShow(display, controlFresh()), configuration);
        overlay.render(application.state(), configuration);
        banner.configurationChanged();
    }

    private Notification notification(String text) {
        Intent open = PrimaryDisplayUi.controlIntent(this)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent openApp = PendingIntent.getActivity(this, 0, open,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE, PrimaryDisplayUi.options());
        PendingIntent stop = PendingIntent.getService(this, 1,
                new Intent(this, ControlService.class).setAction(ACTION_STOP),
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification notification = new Notification.Builder(this, CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_notification).setContentTitle("Mobile Use 后台控制")
                .setContentText(text).setContentIntent(openApp)
                .setStyle(new Notification.BigTextStyle().bigText(text))
                .setCategory(Notification.CATEGORY_SERVICE).setVisibility(Notification.VISIBILITY_PUBLIC)
                .setOngoing(true).setOnlyAlertOnce(true)
                .setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
                .addAction(new Notification.Action.Builder(null, "停止操作", stop).build()).build();
        // 当前小米 SystemUI 用此 extras 开关控制标准 action 行；不设时连展开通知
        // 也隐藏停止按钮。仍使用同一个不可变 STOP PendingIntent，不增加停止通道。
        notification.extras.putBoolean("miui.showAction", true);
        return notification;
    }

    @Override public void onDestroy() {
        unregisterReceiver(previewPower);
        application.previewContent.hide();
        DiagnosticLog.event(DiagnosticLog.Event.STOPPED, null, null);
        // 先阻断后续状态/命令回调。HTTP 已发出不能假定撤回，迟到响应只会被丢弃。
        destroyed = true;
        foreground = false;
        syncRequested = false;
        AppShizukuBridge.cancelActiveGesture();
        displayWakeScheduler.onDestroy();
        cancelPendingPreviewWake();
        commandEpoch++;
        if (supervisor != null) {
            // 立即关闭两个保活写端并强杀残留子进程；UserService 的精确 stopU2/解绑
            // 在独立线程完成，不阻塞 STOP 收尾。
            supervisor.shutdownNow();
        }
        updates.unbind(this);
        SelfDeployShizuku.setDisplayInputGuard(null);
        if (application != null) {
            application.unsubscribeMainActivityVisibility(mainActivityVisibilityListener);
            application.unsubscribePreviewActivityVisibility(previewActivityVisibilityListener);
            application.unsubscribeDisplayPrepared(displayPreparedListener);
            application.unsubscribePreviewInputWake(previewInputWakeListener);
            application.previewHudTracker().clearAll();
        }
        if (banner != null) banner.close();
        main.removeCallbacksAndMessages(null);
        // 先移除两个 UI 出口，再让 Host 释放显示；Host 负责在 createSettled 后关闭渲染器。
        if (previewOverlay != null) {
            previewOverlay.close();
        }
        if (application != null) {
            application.setRenderer(null);
        }
        if (overlay != null) {
            overlay.close();
        }
        if (displays != null) {
            displays.close();
        }
        if (client != null) {
            client.close();
        }
        syncWorker.shutdownNow();
        stopWorker.shutdownNow();
        shutdownWorker.shutdownNow();
        supervisorWorker.shutdownNow();
        if (wakeLock != null) {
            try {
                if (wakeLock.isHeld()) {
                    wakeLock.release();
                }
            } catch (Throwable ignored) {
                // The system may already have released it during process teardown.
            }
        }
        stopForeground(STOP_FOREGROUND_REMOVE);
        if (application != null) {
            application.publish(ControlState.inactive());
        }
        super.onDestroy();
    }

    @Override public IBinder onBind(Intent intent) {
        return null;
    }
}
