package com.mobileuse.vnext;

import android.content.Context;
import android.os.IBinder;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;

import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.security.MessageDigest;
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
 * Development-only Shizuku runtime hosted by the control App.
 *
 * <p>This class exists only in the explicit `-ShizukuDevelopment` APK. The
 * shared ControlService starts it reflectively, so the standard ADB APK keeps
 * compiling and running without the Shizuku dependency. The runtime starts the
 * extracted Go `device-service` with a private {@code -config} file, binds the
 * project Shizuku user service, and lets {@link AppShizukuBridge} carry the
 * authenticated local channel. The App-owned STOP worker, control HTTP sync and
 * all public API behaviour stay untouched.
 *
 * <p>All state transitions run on one daemon worker. Blocking primitive calls
 * live on the bridge's own threads. The worker only reads private files,
 * prepares the runtime directory, observes the Shizuku binder and the Go child;
 * it never exposes a token through argv, stderr or a UI surface.
 */
public final class ShizukuDevelopment implements DisplayHelperProvider {

    private static final Object INSTANCE_LOCK = new Object();
    private static final ShizukuDevelopment INSTANCE = new ShizukuDevelopment();
    private static final int MAX_CANCELLED_DISPLAYS = 64;
    private static volatile DisplayInputGuard inputGuard;
    private static Controller active;

    private ShizukuDevelopment() {
    }

    /** Reflective entry point used by {@code ControlService.onCreate}. */
    public static void start(Context context) {
        if (context == null) {
            return;
        }
        Context application = context.getApplicationContext();
        if (application == null) {
            application = context;
        }
        synchronized (INSTANCE_LOCK) {
            if (active != null) {
                return;
            }
            Controller controller = new Controller(application);
            active = controller;
            if (application instanceof ControlApplication) {
                ((ControlApplication) application).setDisplayHelperProvider(INSTANCE);
            }
            controller.start();
        }
    }

    /** Reflective entry point used by {@code ControlService.onDestroy}. */
    public static void stop() {
        Controller controller;
        synchronized (INSTANCE_LOCK) {
            controller = active;
            active = null;
        }
        if (controller != null) {
            controller.shutdown();
        }
    }

    /** Reflective entry point used by {@code ControlService} to gate directed input. */
    public static void setDisplayInputGuard(DisplayInputGuard guard) {
        inputGuard = guard;
    }

    static DisplayInputGuard currentInputGuard() {
        return inputGuard;
    }

    @Override
    public IBinder takePreparedDisplay(String createCommandId) {
        Controller controller = active;
        return controller == null ? null : controller.takePreparedDisplay(createCommandId);
    }

    @Override
    public void discardPreparedDisplay(String createCommandId) {
        Controller controller = active;
        if (controller != null) {
            controller.discardPreparedDisplay(createCommandId);
        }
    }

    @Override
    public void releaseDisplay(String createCommandId) {
        Controller controller = active;
        if (controller != null) {
            controller.releaseDisplay(createCommandId);
        }
    }

    /** One authenticated bridge request; it runs on a dedicated preparation thread. */
    interface DisplayPreparation {
        boolean prepareDisplay(String createCommandId, String appInstanceId, long timeoutMs);
    }

    private static final class Controller implements DisplayPreparation {

        private static final String RUNTIME_DIRECTORY = "shizuku-runtime";
        private static final String U2_ASSET = "shizuku/u2.jar";
        private static final String U2_SHA256 =
                "28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3";
        private static final long U2_MAX_BYTES = 8L * 1024L * 1024L;
        private static final String APPLIST_ASSET = "shizuku/applist.dex";
        private static final String APPLIST_SHA256 =
                "63818f32f7263d6be9136b2c5cb08c32e6eb1473c10ca1908f63f98c1f94dba8";
        private static final long APPLIST_MAX_BYTES = 1024L * 1024L;
        private static final long TICK_MS = 500L;
        private static final long IDLE_PERMISSION_MS = 2000L;
        private static final long BIND_RETRY_MS = 1000L;
        private static final long SERVICE_RETRY_MS = 5000L;
        private static final int MAX_SERVICE_STARTS = 3;
        private static final long LOG_MAX_BYTES = 1024L * 1024L;

        private final Context context;
        private final File filesDirectory;
        private final File runtimeDirectory;
        private final File stateDirectory;
        private final File u2Jar;
        private final File appListDex;
        private final File serviceConfig;
        private final File socketFile;
        private final File serviceLog;
        private final DevLog log;
        private final ShizukuVerifyHooks hooks;
        private final ShizukuUserServiceSession session;
        private final ScheduledExecutorService worker;
        private final Object processLock = new Object();
        private final Object lifecycleLock = new Object();
        private final AtomicBoolean shutdownStarted = new AtomicBoolean(false);

        private volatile boolean stopped;
        private ShizukuDevelopmentConfig config;
        private boolean runtimePrepared;
        private boolean serviceConfigWritten;
        private String lastRuntimeCode;
        private Process serviceProcess;
        private long nextServiceStartAt;
        private int serviceStarts;
        private long lastBindAttempt;
        private long lastPermissionCheck;
        private volatile AppShizukuBridge bridge;
        private final Object displayLock = new Object();
        private final Map<String, ShizukuDisplaySession> preparedDisplays =
                new LinkedHashMap<String, ShizukuDisplaySession>();
        private final Map<String, ShizukuDisplaySession> activeDisplays =
                new LinkedHashMap<String, ShizukuDisplaySession>();
        // Cancel markers close the race between an asynchronous prepare and a
        // cancel/STOP that arrives before the prepared registry entry exists.
        private final Map<String, Boolean> cancelledDisplays =
                new LinkedHashMap<String, Boolean>(16, 0.75f, true) {
                    @Override
                    protected boolean removeEldestEntry(Map.Entry<String, Boolean> eldest) {
                        return size() > MAX_CANCELLED_DISPLAYS;
                    }
                };
        private long displaySequence;

        Controller(Context context) {
            this.context = context;
            this.filesDirectory = context.getFilesDir();
            this.runtimeDirectory = new File(filesDirectory, RUNTIME_DIRECTORY);
            this.stateDirectory = new File(runtimeDirectory, "state");
            this.u2Jar = new File(runtimeDirectory, "u2.jar");
            this.appListDex = new File(runtimeDirectory, "applist.dex");
            this.serviceConfig = new File(runtimeDirectory, "service.json");
            this.socketFile = new File(runtimeDirectory, "control.sock");
            this.serviceLog = new File(runtimeDirectory, "service.log");
            this.log = new DevLog(new File(runtimeDirectory, "dev.log"));
            this.hooks = new ShizukuVerifyHooks(filesDirectory);
            this.session = new ShizukuUserServiceSession(context, log, new SessionListener());
            this.worker = Executors.newSingleThreadScheduledExecutor(new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "shizuku-development");
                    thread.setDaemon(true);
                    return thread;
                }
            });
        }

        void start() {
            prepareDirectoriesQuietly();
            try {
                session.registerListeners();
            } catch (Throwable error) {
                log.record("session_listener_failed");
            }
            worker.scheduleWithFixedDelay(new Runnable() {
                @Override
                public void run() {
                    tickSafely();
                }
            }, 0L, TICK_MS, TimeUnit.MILLISECONDS);
            log.record("development_start");
        }

        void shutdown() {
            if (!shutdownStarted.compareAndSet(false, true)) {
                return;
            }
            synchronized (lifecycleLock) {
                stopped = true;
            }
            if (context instanceof ControlApplication) {
                ((ControlApplication) context).setDisplayHelperProvider(null);
            }
            worker.shutdownNow();
            clearDisplaySessions();
            closeBridge("development_stop");
            Process process;
            synchronized (processLock) {
                process = serviceProcess;
                serviceProcess = null;
            }
            if (process != null) {
                try {
                    process.destroy();
                } catch (Throwable ignored) {
                    // The OS will reap an already-exited child.
                }
            }
            session.shutdownAsync();
            try {
                socketFile.delete();
            } catch (Throwable ignored) {
                // Go removes its own socket on exit; this is best effort.
            }
            log.record("development_stop");
        }

        @Override
        public boolean prepareDisplay(String createCommandId, String appInstanceId, long timeoutMs) {
            if (!isUuid(createCommandId) || !isUuid(appInstanceId)) {
                return false;
            }
            ShizukuDisplaySession candidate;
            long sequence;
            synchronized (displayLock) {
                if (stopped || preparedDisplays.containsKey(createCommandId)
                        || activeDisplays.containsKey(createCommandId)
                        || cancelledDisplays.containsKey(createCommandId)) {
                    return false;
                }
                sequence = ++displaySequence;
                candidate = new ShizukuDisplaySession(context, log, createCommandId,
                        appInstanceId, sequence, new DisplayLostListener(createCommandId));
            }
            if (!candidate.beginBind()) {
                candidate.discard();
                return false;
            }
            boolean ready = candidate.awaitBound(timeoutMs);
            synchronized (displayLock) {
                if (ready && !stopped && !cancelledDisplays.containsKey(createCommandId)) {
                    preparedDisplays.put(createCommandId, candidate);
                    log.record("display_prepared", sequence, null);
                    return true;
                }
            }
            candidate.discard();
            log.record("display_prepare_failed", sequence, candidate.failureCode());
            return false;
        }

        IBinder takePreparedDisplay(String createCommandId) {
            if (createCommandId == null) {
                return null;
            }
            ShizukuDisplaySession prepared;
            ShizukuDisplaySession unusable = null;
            synchronized (displayLock) {
                prepared = preparedDisplays.remove(createCommandId);
                if (prepared == null) {
                    return null;
                }
                if (!prepared.isBound()) {
                    unusable = prepared;
                    prepared = null;
                } else {
                    activeDisplays.put(createCommandId, prepared);
                }
            }
            if (unusable != null) {
                unusable.discard();
                return null;
            }
            log.record("display_taken", 0L, null);
            return prepared.endpoint();
        }

        void discardPreparedDisplay(String createCommandId) {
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
            }
        }

        void releaseDisplay(String createCommandId) {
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
                log.record("display_released");
            }
        }

        private void rememberCancelledLocked(String createCommandId) {
            cancelledDisplays.put(createCommandId, Boolean.TRUE);
        }

        private void clearDisplaySessions() {
            ArrayList<ShizukuDisplaySession> snapshot = new ArrayList<ShizukuDisplaySession>();
            synchronized (displayLock) {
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
            if (!ensureRuntime()) {
                return;
            }
            if (!ensureService()) {
                return;
            }
            if (!session.hasBinder()) {
                closeBridge("binder_absent");
                session.unbindIfBound();
                return;
            }
            if (hooks.pauseRequested()) {
                closeBridge("verify_pause");
                session.unbindIfBound();
                return;
            }
            Boolean permission = session.checkServerPermission();
            if (permission == null) {
                closeBridge("binder_lost");
                session.unbindIfBound();
                return;
            }
            if (!permission.booleanValue()) {
                closeBridge("permission_denied");
                session.unbindIfBound();
                session.requestPermissionOnce();
                return;
            }
            if (!session.isBound()) {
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
                return;
            }
            if (bridge == null || !bridge.isRunning()) {
                AppShizukuBridge current = bridge;
                if (current != null) {
                    current.close();
                    synchronized (lifecycleLock) {
                        if (bridge == current) {
                            bridge = null;
                        }
                    }
                    clearDisplaySessions();
                }
                installBridge(new AppShizukuBridge(socketFile.getAbsolutePath(), config.bridgeToken,
                        session, hooks, log, new Runnable() {
                            @Override
                            public void run() {
                                onPermissionDeniedFromBridge();
                            }
                        }, this));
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
                }
            }
        }

        private boolean ensureRuntime() {
            if (runtimePrepared) {
                return true;
            }
            if (stopped) {
                return false;
            }
            try {
                ensureDirectory(runtimeDirectory);
                ensureDirectory(stateDirectory);
                if (config == null) {
                    config = ShizukuDevelopmentConfig.load(filesDirectory);
                    if (config == null) {
                        logOnce("config_missing");
                        return false;
                    }
                    log.record("config_loaded", config.port, null);
                    if (config.connectionPortMismatch()) {
                        log.record("config_port_mismatch", config.port, null);
                    }
                }
                ensureU2();
                ensureAppList();
                if (!serviceConfigWritten) {
                    writeServiceConfig();
                    serviceConfigWritten = true;
                }
                runtimePrepared = true;
                return true;
            } catch (ShizukuDevelopmentConfig.ConfigException error) {
                logOnce(error.code());
                return false;
            } catch (IOException error) {
                String code = error.getMessage();
                logOnce(isKnownRuntimeCode(code) ? code : "runtime_io");
                return false;
            }
        }

        private boolean ensureService() {
            synchronized (processLock) {
                if (stopped) {
                    return false;
                }
                if (serviceProcess != null) {
                    if (serviceProcess.isAlive()) {
                        return true;
                    }
                    int exitCode = -1;
                    try {
                        exitCode = serviceProcess.exitValue();
                    } catch (IllegalThreadStateException ignored) {
                        // isAlive() was true a moment ago; treat as still running next tick.
                    }
                    serviceProcess = null;
                    log.record("service_exit", exitCode, null);
                    closeBridge("service_exited");
                    // The Go generation is gone; also release the bound user service so a
                    // restarted service cannot inherit a wrapper whose owner
                    // disappeared. Unbinding is queued outside the process lock
                    // so service teardown never waits on the user service.
                    enqueue(new Runnable() {
                        @Override
                        public void run() {
                            session.unbindIfBound();
                        }
                    });
                    nextServiceStartAt = SystemClock.elapsedRealtime() + SERVICE_RETRY_MS;
                }
                long now = SystemClock.elapsedRealtime();
                if (serviceStarts >= MAX_SERVICE_STARTS) {
                    logOnce("service_give_up");
                    return false;
                }
                if (serviceStarts > 0 && now < nextServiceStartAt) {
                    return false;
                }
                File executable = new File(context.getApplicationInfo().nativeLibraryDir,
                        "libdevice_service.so");
                if (!executable.isFile()) {
                    logOnce("service_missing");
                    return false;
                }
                if (serviceLog.length() > LOG_MAX_BYTES) {
                    serviceLog.delete();
                }
                try {
                    ProcessBuilder builder = new ProcessBuilder(executable.getAbsolutePath(),
                            "-config", serviceConfig.getAbsolutePath());
                    builder.redirectErrorStream(true);
                    builder.redirectOutput(ProcessBuilder.Redirect.appendTo(serviceLog));
                    serviceProcess = builder.start();
                    serviceStarts++;
                    nextServiceStartAt = 0L;
                    log.record("service_start", serviceStarts, null);
                    return true;
                } catch (IOException error) {
                    serviceStarts++;
                    nextServiceStartAt = SystemClock.elapsedRealtime() + SERVICE_RETRY_MS;
                    log.record("service_start_failed", serviceStarts, null);
                    return false;
                }
            }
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

        /**
         * A prepared wrapper that exits unexpectedly is observed through the
         * user service's live {@code u2Port()==0}. Only a still-linked
         * generation with no primitive in flight is closed; preparation before
         * the first successful start_u2 and every explicit stopU2 path are
         * excluded, so they cannot look like a loss.
         */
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
                    log.record("bridge_permission_denied");
                    closeBridge("permission_denied_from_call");
                    session.unbindIfBound();
                }
            });
        }

        private void enqueue(Runnable task) {
            if (stopped) {
                return;
            }
            try {
                worker.execute(task);
            } catch (RejectedExecutionException ignored) {
                // The development runtime is shutting down.
            }
        }

        private void ensureDirectory(File directory) throws IOException {
            if (!directory.isDirectory() && !directory.mkdirs()) {
                throw new IOException("mkdir");
            }
            try {
                Os.chmod(directory.getAbsolutePath(), 0700);
            } catch (ErrnoException error) {
                throw new IOException("chmod");
            }
        }

        private void ensureU2() throws IOException {
            ensurePinnedAsset(u2Jar, U2_ASSET, U2_SHA256, U2_MAX_BYTES, "u2", "u2_extracted");
        }

        private void ensureAppList() throws IOException {
            ensurePinnedAsset(appListDex, APPLIST_ASSET, APPLIST_SHA256, APPLIST_MAX_BYTES,
                    "applist", "applist_extracted");
        }

        /**
         * Extract one pinned asset from the APK into the private runtime
         * directory, verifying the exact bytes before use.
         */
        private void ensurePinnedAsset(File target, String assetName, String expectedSha256,
                long maxBytes, String codePrefix, String extractedEvent) throws IOException {
            if (target.isFile()) {
                if (expectedSha256.equals(sha256(target))) {
                    chmod(target, 0600);
                    return;
                }
                if (!target.delete()) {
                    throw new IOException(codePrefix + "_replace");
                }
            }
            File temporary = new File(runtimeDirectory, target.getName() + ".tmp");
            if (temporary.exists() && !temporary.delete()) {
                throw new IOException(codePrefix + "_tmp");
            }
            MessageDigest digest = sha256Digest();
            long total = 0L;
            InputStream input = null;
            FileOutputStream output = null;
            try {
                input = context.getAssets().open(assetName);
                output = new FileOutputStream(temporary);
                byte[] buffer = new byte[64 * 1024];
                while (true) {
                    int read = input.read(buffer);
                    if (read < 0) {
                        break;
                    }
                    total += read;
                    if (total > maxBytes) {
                        throw new IOException(codePrefix + "_size");
                    }
                    output.write(buffer, 0, read);
                    digest.update(buffer, 0, read);
                }
                output.flush();
            } finally {
                closeQuietly(input);
                closeQuietly(output);
            }
            if (!expectedSha256.equals(BridgeFrames.toHex(digest.digest()))) {
                temporary.delete();
                throw new IOException(codePrefix + "_hash");
            }
            if (target.exists() && !target.delete()) {
                throw new IOException(codePrefix + "_replace");
            }
            if (!temporary.renameTo(target)) {
                throw new IOException(codePrefix + "_rename");
            }
            chmod(target, 0600);
            log.record(extractedEvent, total, null);
        }

        private void writeServiceConfig() throws IOException {
            JSONObject service;
            try {
                service = config.serviceConfig(runtimeDirectory, u2Jar, appListDex);
            } catch (Throwable error) {
                throw new IOException("config_build");
            }
            File temporary = new File(runtimeDirectory, "service.json.tmp");
            if (temporary.exists() && !temporary.delete()) {
                throw new IOException("config_tmp");
            }
            FileOutputStream output = new FileOutputStream(temporary);
            try {
                output.write(service.toString().getBytes(BridgeFrames.UTF_8));
                output.flush();
            } finally {
                output.close();
            }
            chmod(temporary, 0600);
            if (serviceConfig.exists() && !serviceConfig.delete()) {
                throw new IOException("config_replace");
            }
            if (!temporary.renameTo(serviceConfig)) {
                throw new IOException("config_rename");
            }
            chmod(serviceConfig, 0600);
            log.record("config_written", config.port, null);
        }

        private void logOnce(String code) {
            if (code == null) {
                return;
            }
            if (code.equals(lastRuntimeCode)) {
                return;
            }
            lastRuntimeCode = code;
            log.record("runtime_state", 0L, code);
        }

        /** Only fixed setup codes are logged; system exception text never is. */
        private static boolean isKnownRuntimeCode(String code) {
            if (code == null) {
                return false;
            }
            return "mkdir".equals(code) || "chmod".equals(code)
                    || "u2_size".equals(code) || "u2_hash".equals(code)
                    || "u2_replace".equals(code) || "u2_tmp".equals(code)
                    || "u2_rename".equals(code)
                    || "applist_size".equals(code) || "applist_hash".equals(code)
                    || "applist_replace".equals(code) || "applist_tmp".equals(code)
                    || "applist_rename".equals(code)
                    || "config_build".equals(code)
                    || "config_tmp".equals(code) || "config_replace".equals(code)
                    || "config_rename".equals(code) || "sha256".equals(code);
        }

        private void prepareDirectoriesQuietly() {
            try {
                ensureDirectory(runtimeDirectory);
            } catch (IOException ignored) {
                // The first scheduled tick retries and records the controlled code.
            }
        }

        private static void chmod(File file, int mode) throws IOException {
            try {
                Os.chmod(file.getAbsolutePath(), mode);
            } catch (ErrnoException error) {
                throw new IOException("chmod");
            }
        }

        private static MessageDigest sha256Digest() throws IOException {
            try {
                return MessageDigest.getInstance("SHA-256");
            } catch (Throwable error) {
                throw new IOException("sha256");
            }
        }

        private static String sha256(File file) throws IOException {
            MessageDigest digest = sha256Digest();
            InputStream input = null;
            try {
                input = new FileInputStream(file);
                byte[] buffer = new byte[64 * 1024];
                while (true) {
                    int read = input.read(buffer);
                    if (read < 0) {
                        break;
                    }
                    digest.update(buffer, 0, read);
                }
            } finally {
                closeQuietly(input);
            }
            return BridgeFrames.toHex(digest.digest());
        }

        private static void closeQuietly(java.io.Closeable closeable) {
            if (closeable == null) {
                return;
            }
            try {
                closeable.close();
            } catch (Throwable ignored) {
                // Best effort during setup or teardown.
            }
        }

        private final class SessionListener implements ShizukuUserServiceSession.Listener {
            @Override
            public void onUserServiceLost() {
                enqueue(new Runnable() {
                    @Override
                    public void run() {
                        log.record("user_service_lost");
                        closeBridge("user_service_lost");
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
                    }
                });
            }

            @Override
            public void onPermissionResult(final int grantResult) {
                enqueue(new Runnable() {
                    @Override
                    public void run() {
                        log.record("permission_result", grantResult, null);
                    }
                });
            }
        }
    }
}