package com.mobileuse.vnext;

import android.content.Context;
import android.os.SystemClock;

import com.mobileuse.vnext.shizuku.ShizukuServiceRules;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Shizuku layer of the single-APK runtime: permission observation, fixed
 * user-service binding, authenticated AF_UNIX bridge and per-create display
 * helper sessions.
 *
 * <p>All state transitions run on one daemon worker; blocking Binder primitive
 * calls live on the bridge's own threads. The worker only reads the private
 * configuration, observes the Shizuku binder and maintains the bridge. It never
 * starts the Go processes: {@link SelfDeploySupervisor} owns those and passes
 * the already prepared {@link SelfDeployConfig}.</p>
 *
 * <p>The class replaces the deleted historical development wrapper; the fixed
 * AIDL, bridge protocol and virtual display connection classes are preserved
 * unchanged.</p>
 */
final class SelfDeployShizuku implements DisplayHelperProvider {
    private static final int MAX_CANCELLED_DISPLAYS = 64;
    private static final long TICK_MS = 500L;
    private static final long IDLE_PERMISSION_MS = 2000L;
    private static final long BIND_RETRY_MS = 1000L;
    interface DisplayAccess extends DisplayInputGuard, VisualSample.DisplaySource {}
    private static volatile DisplayAccess inputGuard;

    interface Listener {
        void onShizukuStateChanged();
    }

    static void setDisplayInputGuard(DisplayAccess guard) {
        inputGuard = guard;
    }

    static VisualSample.DisplaySource visualSource() {
        return inputGuard;
    }

    static DisplayInputGuard currentInputGuard() {
        return inputGuard;
    }

    /** One authenticated bridge request; it runs on a dedicated preparation thread. */
    interface DisplayPreparation {
        int prepareDisplay(String createCommandId, String appInstanceId, long timeoutMs,
                int expectedUid);

        /** The epoch a still-prepared display belongs to, or -1 when absent. */
        long preparedDisplayEpoch(String createCommandId);

        void discardPreparedDisplay(String createCommandId);
    }

    private final Context context;
    private final SelfDeployConfig config;
    private final SelfDeployLog log;
    private final Listener listener;
    private final ShizukuUserServiceSession session;
    private final ScheduledExecutorService worker;
    private final Object lifecycleLock = new Object();
    private final Object displayLock = new Object();
    private final AtomicBoolean shutdownStarted = new AtomicBoolean(false);
    private final Map<String, ShizukuDisplaySession> preparedDisplays =
            new LinkedHashMap<String, ShizukuDisplaySession>();
    private final Map<String, ShizukuDisplaySession> activeDisplays =
            new LinkedHashMap<String, ShizukuDisplaySession>();
    private final Map<String, Boolean> cancelledDisplays =
            new LinkedHashMap<String, Boolean>(16, 0.75f, true) {
                @Override
                protected boolean removeEldestEntry(Map.Entry<String, Boolean> eldest) {
                    return size() > MAX_CANCELLED_DISPLAYS;
                }
            };

    private volatile boolean stopped;
    private volatile SelfDeployStatus.Shizuku status = SelfDeployStatus.Shizuku.stopped();
    private volatile boolean permissionDenied;
    private AppShizukuBridge bridge;
    private long lastBindAttempt;
    private long lastPermissionCheck;
    private long displaySequence;
    private long displayEpoch;

    SelfDeployShizuku(Context context, SelfDeployConfig config, SelfDeployLog log,
            Listener listener) {
        this.context = context.getApplicationContext() == null
                ? context : context.getApplicationContext();
        this.config = config;
        this.log = log;
        this.listener = listener;
        this.session = new ShizukuUserServiceSession(this.context, log, new SessionListener());
        this.worker = Executors.newSingleThreadScheduledExecutor(new ThreadFactory() {
            @Override
            public Thread newThread(Runnable task) {
                Thread thread = new Thread(task, "self-deploy-shizuku");
                thread.setDaemon(true);
                return thread;
            }
        });
    }

    void start() {
        try {
            session.registerListeners();
        } catch (Throwable error) {
            log.record("shizuku_listener_failed");
        }
        worker.scheduleWithFixedDelay(new Runnable() {
            @Override
            public void run() {
                tickSafely();
            }
        }, 0L, TICK_MS, TimeUnit.MILLISECONDS);
        log.record("shizuku_start");
    }

    /** Async teardown; the user-service unbind runs on its own thread. */
    void shutdownAsync() {
        if (!shutdownStarted.compareAndSet(false, true)) {
            return;
        }
        stopped = true;
        if (context instanceof ControlApplication) {
            ((ControlApplication) context).setDisplayHelperProvider(null);
        }
        worker.shutdownNow();
        clearDisplaySessions();
        closeBridge("runtime_stop");
        session.shutdownAsync();
        updateState(SelfDeployStatus.SHIZUKU_STOPPED, false, SelfDeployStatus.BRIDGE_IDLE);
        log.record("shizuku_stop");
    }

    void requestPermissionOnce() {
        session.requestPermissionOnce();
    }

    @Override
    public PreparedDisplay takePreparedDisplay(String createCommandId) {
        if (createCommandId == null) {
            return null;
        }
        ShizukuDisplaySession prepared;
        PreparedDisplay display;
        synchronized (displayLock) {
            prepared = preparedDisplays.remove(createCommandId);
            if (prepared == null) {
                return null;
            }
            display = prepared.preparedDisplay();
            if (display != null) {
                activeDisplays.put(createCommandId, prepared);
            }
        }
        if (display == null) {
            prepared.discard();
            return null;
        }
        log.record("display_taken");
        return display;
    }

    @Override
    public boolean hasPreparedDisplay(String createCommandId, long preparationEpoch) {
        if (createCommandId == null) {
            return false;
        }
        synchronized (displayLock) {
            return !stopped && preparationEpoch == displayEpoch
                    && preparedDisplays.containsKey(createCommandId);
        }
    }

    public long preparedDisplayEpoch(String createCommandId) {
        if (createCommandId == null) {
            return -1L;
        }
        synchronized (displayLock) {
            if (stopped || !preparedDisplays.containsKey(createCommandId)) {
                return -1L;
            }
            return displayEpoch;
        }
    }

    @Override
    public void discardPreparedDisplay(String createCommandId) {
        removeDisplay(createCommandId, false);
    }

    @Override
    public void releaseDisplay(String createCommandId) {
        removeDisplay(createCommandId, true);
    }

    private void removeDisplay(String createCommandId, boolean record) {
        if (createCommandId == null) {
            return;
        }
        ShizukuDisplaySession removed;
        synchronized (displayLock) {
            rememberCancelledLocked(createCommandId);
            removed = preparedDisplays.remove(createCommandId);
            if (removed == null) {
                removed = activeDisplays.remove(createCommandId);
            }
        }
        if (removed != null) {
            removed.discard();
            if (record) {
                log.record("display_released");
            }
        }
    }

    private int prepareDisplay(String createCommandId, String appInstanceId, long timeoutMs,
            int expectedUid) {
        if (!isUuid(createCommandId) || !isUuid(appInstanceId)) {
            return -1;
        }
        ShizukuDisplaySession candidate;
        long sequence;
        long epoch;
        synchronized (displayLock) {
            if (stopped || preparedDisplays.containsKey(createCommandId)
                    || activeDisplays.containsKey(createCommandId)
                    || cancelledDisplays.containsKey(createCommandId)) {
                return -1;
            }
            sequence = ++displaySequence;
            epoch = displayEpoch;
            candidate = new ShizukuDisplaySession(context, log, createCommandId,
                    appInstanceId, sequence, new DisplayLostListener(createCommandId));
        }
        if (!candidate.beginBind()) {
            candidate.discard();
            return -1;
        }
        PreparedDisplay display = candidate.awaitBound(timeoutMs) ? candidate.preparedDisplay() : null;
        if (display != null && display.uid != expectedUid) {
            candidate.discard();
            return display.uid;
        }
        if (display != null) {
            synchronized (displayLock) {
                if (!stopped && epoch == displayEpoch && candidate.preparedDisplay() != null
                        && !cancelledDisplays.containsKey(createCommandId)
                        && !preparedDisplays.containsKey(createCommandId)
                        && !activeDisplays.containsKey(createCommandId)) {
                    preparedDisplays.put(createCommandId, candidate);
                    log.record("display_prepared", sequence, null);
                    return display.uid;
                }
            }
        }
        candidate.discard();
        log.record("display_prepare_failed", sequence, candidate.failureCode());
        return -1;
    }

    private void rememberCancelledLocked(String createCommandId) {
        cancelledDisplays.put(createCommandId, Boolean.TRUE);
    }

    private void clearDisplaySessions() {
        ArrayList<ShizukuDisplaySession> snapshot = new ArrayList<ShizukuDisplaySession>();
        synchronized (displayLock) {
            displayEpoch++;
            snapshot.addAll(preparedDisplays.values());
            snapshot.addAll(activeDisplays.values());
            preparedDisplays.clear();
            activeDisplays.clear();
        }
        for (ShizukuDisplaySession display : snapshot) {
            display.discard();
        }
    }

    private void onDisplaySessionLost(String createCommandId) {
        ShizukuDisplaySession lost;
        synchronized (displayLock) {
            lost = preparedDisplays.remove(createCommandId);
            if (lost == null) {
                lost = activeDisplays.remove(createCommandId);
            }
        }
        if (lost != null) {
            log.record("display_helper_lost");
            lost.discard();
        }
    }

    private static boolean isUuid(String value) {
        if (value == null || value.length() != 36) {
            return false;
        }
        try {
            return java.util.UUID.fromString(value).toString().equalsIgnoreCase(value);
        } catch (IllegalArgumentException rejected) {
            return false;
        }
    }

    private final class DisplayLostListener implements ShizukuDisplaySession.Listener {
        private final String commandId;

        DisplayLostListener(String commandId) {
            this.commandId = commandId;
        }

        @Override
        public void onDisplayHelperLost() {
            onDisplaySessionLost(commandId);
        }
    }

    private void tickSafely() {
        if (stopped) {
            return;
        }
        try {
            tick();
        } catch (Throwable error) {
            log.record("tick_failed");
        }
    }

    private void tick() {
        if (stopped) {
            return;
        }
        if (!session.hasBinder()) {
            closeBridge("binder_absent");
            session.unbindIfBound();
            updateState(SelfDeployStatus.SHIZUKU_UNAVAILABLE, false, SelfDeployStatus.BRIDGE_IDLE);
            return;
        }
        Boolean permission = session.checkServerPermission();
        if (permission == null) {
            closeBridge("binder_lost");
            session.unbindIfBound();
            updateState(SelfDeployStatus.SHIZUKU_UNAVAILABLE, false, SelfDeployStatus.BRIDGE_IDLE);
            return;
        }
        if (!permission.booleanValue()) {
            closeBridge("permission_denied");
            session.unbindIfBound();
            updateState(permissionDenied ? SelfDeployStatus.SHIZUKU_DENIED
                    : SelfDeployStatus.SHIZUKU_PERMISSION_REQUIRED, false,
                    SelfDeployStatus.BRIDGE_IDLE);
            return;
        }
        permissionDenied = false;
        if (!session.isBound()) {
            closeBridge("user_service_lost");
            long now = SystemClock.elapsedRealtime();
            if (!session.isBinding()) {
                if (now - lastBindAttempt >= BIND_RETRY_MS) {
                    lastBindAttempt = now;
                    session.beginBind();
                }
            } else if (session.bindingTimedOut()) {
                log.record("bind_timeout");
                session.abortBind();
            }
            updateState(SelfDeployStatus.SHIZUKU_CONNECTING, false, SelfDeployStatus.BRIDGE_IDLE);
            return;
        }
        int boundUid = session.boundUid();
        int serverUid = session.serverUid();
        if (!ShizukuServiceRules.isTrustedUid(boundUid)
                || (serverUid >= 0 && serverUid != boundUid)) {
            String code = ShizukuServiceRules.isTrustedUid(boundUid)
                    ? "uid_changed" : "untrusted_uid";
            log.record(code);
            closeBridge(code);
            updateState(SelfDeployStatus.SHIZUKU_CONNECTING, false, SelfDeployStatus.BRIDGE_IDLE);
            session.unbindIfBound();
            return;
        }
        AppShizukuBridge current = bridge;
        if (current == null || !current.isRunningForUid(boundUid)) {
            closeBridge("bridge_restart");
            installBridge(new AppShizukuBridge(config.socketFile.getAbsolutePath(),
                    config.internalToken, session, boundUid, log, new Runnable() {
                        @Override
                        public void run() {
                            onPermissionDeniedFromBridge();
                        }
                    }, new DisplayPreparation() {
                        @Override
                        public int prepareDisplay(String createCommandId,
                                String appInstanceId, long timeoutMs, int expectedUid) {
                            return SelfDeployShizuku.this.prepareDisplay(createCommandId,
                                    appInstanceId, timeoutMs, expectedUid);
                        }

                        @Override
                        public long preparedDisplayEpoch(String createCommandId) {
                            return SelfDeployShizuku.this.preparedDisplayEpoch(createCommandId);
                        }

                        @Override
                        public void discardPreparedDisplay(String createCommandId) {
                            SelfDeployShizuku.this.discardPreparedDisplay(createCommandId);
                        }
                    }, new AppShizukuBridge.DisplayPreparedListener() {
                        @Override
                        public void onDisplayPrepared(String createCommandId, long preparationEpoch) {
                            notifyControlDisplayPrepared(createCommandId, preparationEpoch);
                        }
                    }, new AppShizukuBridge.PreviewInputWakeListener() {
                        @Override
                        public void onPreviewInputWake(String createCommandId, boolean postDispatch) {
                            notifyControlPreviewInputWake(createCommandId, postDispatch);
                        }
                    }));
        }
        monitorWrapperExit();
        long now = SystemClock.elapsedRealtime();
        if (now - lastPermissionCheck >= IDLE_PERMISSION_MS) {
            lastPermissionCheck = now;
            Boolean idle = session.checkServerPermission();
            if (idle == null || !idle.booleanValue()) {
                log.record("idle_permission", 0L, idle == null ? "unknown" : "denied");
                closeBridge("permission_lost");
                session.unbindIfBound();
                updateState(SelfDeployStatus.SHIZUKU_PERMISSION_REQUIRED, false,
                        SelfDeployStatus.BRIDGE_IDLE);
                return;
            }
        }
        current = bridge;
        String currentBridge = current != null && current.isLinked()
                ? SelfDeployStatus.BRIDGE_CONNECTED : SelfDeployStatus.BRIDGE_IDLE;
        updateState(SelfDeployStatus.SHIZUKU_READY, true, currentBridge, boundUid);
    }

    private void closeBridge(String code) {
        AppShizukuBridge current;
        synchronized (lifecycleLock) {
            current = bridge;
            bridge = null;
        }
        if (current != null) {
            current.close();
            log.record("bridge_close", 0L, code);
            clearDisplaySessions();
        }
    }

    private void installBridge(AppShizukuBridge candidate) {
        synchronized (lifecycleLock) {
            if (stopped || shutdownStarted.get()) {
                candidate.close();
                return;
            }
            bridge = candidate;
            candidate.start();
        }
        log.record("bridge_start");
    }

    private void monitorWrapperExit() {
        AppShizukuBridge current = bridge;
        if (current == null || !current.isRunning() || !current.isLinked()
                || current.isCallActive()) {
            return;
        }
        if (!session.wrapperPrepared()) {
            return;
        }
        if (session.wrapperPort() != 0) {
            return;
        }
        session.noteWrapperStopped();
        log.record("wrapper_exit");
        closeBridge("wrapper_exit");
    }

    private void onPermissionDeniedFromBridge() {
        enqueue(new Runnable() {
            @Override
            public void run() {
                permissionDenied = true;
                log.record("bridge_permission_denied");
                closeBridge("permission_denied_from_call");
                session.unbindIfBound();
                updateState(SelfDeployStatus.SHIZUKU_DENIED, false, SelfDeployStatus.BRIDGE_IDLE);
            }
        });
    }

    /**
     * Forwards one flushed preparation notification to the control service.
     * The notification only wakes a sync attempt; the service re-checks the
     * registry epoch before using it.
     */
    private void notifyControlDisplayPrepared(String createCommandId, long preparationEpoch) {
        if (context instanceof ControlApplication) {
            ((ControlApplication) context).notifyDisplayPrepared(
                    createCommandId, preparationEpoch);
        }
    }

    /**
     * Forwards a non-blocking virtual-display input wake notification to the
     * control service so an active preview can coalesce a low-latency sync.
     */
    private void notifyControlPreviewInputWake(String createCommandId, boolean postDispatch) {
        if (context instanceof ControlApplication) {
            ((ControlApplication) context).notifyPreviewInputWake(
                    createCommandId, postDispatch);
        }
    }

    private void enqueue(Runnable task) {
        if (stopped) {
            return;
        }
        try {
            worker.execute(task);
        } catch (RejectedExecutionException ignored) {
            // Shutting down.
        }
    }

    private void updateState(String nextState, boolean bound, String nextBridge) {
        updateState(nextState, bound, nextBridge, -1);
    }

    private void updateState(String nextState, boolean bound, String nextBridge, int uid) {
        String mode = SelfDeployStatus.Shizuku.MODE_UNKNOWN;
        if (SelfDeployStatus.SHIZUKU_READY.equals(nextState) && bound) {
            mode = SelfDeployStatus.Shizuku.modeForUid(uid);
        }
        SelfDeployStatus.Shizuku current = status;
        if (!nextState.equals(current.state) || bound != current.userService
                || !nextBridge.equals(current.bridge) || !mode.equals(current.mode)) {
            status = new SelfDeployStatus.Shizuku(nextState, bound, nextBridge, mode);
            if (listener != null) {
                listener.onShizukuStateChanged();
            }
        }
    }

    SelfDeployStatus.Shizuku status() {
        SelfDeployStatus.Shizuku current = status;
        if (stopped) {
            return SelfDeployStatus.Shizuku.stopped();
        }
        if (current.userService && !session.isBound()) {
            return new SelfDeployStatus.Shizuku(SelfDeployStatus.SHIZUKU_CONNECTING, false,
                    SelfDeployStatus.BRIDGE_IDLE);
        }
        return current;
    }

    private final class SessionListener implements ShizukuUserServiceSession.Listener {
        @Override
        public void onUserServiceLost() {
            enqueue(new Runnable() {
                @Override
                public void run() {
                    log.record("user_service_lost");
                    closeBridge("user_service_lost");
                    updateState(SelfDeployStatus.SHIZUKU_CONNECTING, false,
                            SelfDeployStatus.BRIDGE_IDLE);
                    session.unbindIfBound();
                }
            });
        }

        @Override
        public void onGlobalBinderLost() {
            enqueue(new Runnable() {
                @Override
                public void run() {
                    log.record("global_binder_lost");
                    closeBridge("binder_lost");
                    session.unbindIfBound();
                    updateState(SelfDeployStatus.SHIZUKU_UNAVAILABLE, false,
                            SelfDeployStatus.BRIDGE_IDLE);
                }
            });
        }

        @Override
        public void onPermissionResult(final int grantResult) {
            enqueue(new Runnable() {
                @Override
                public void run() {
                    log.record("permission_result", grantResult, null);
                    permissionDenied = grantResult != 0;
                }
            });
        }
    }
}
