package com.mobileuse.vnext;

import android.content.Context;
import android.os.SystemClock;

import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.Charset;
import java.util.concurrent.Callable;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.Executors;
import java.util.concurrent.FutureTask;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.TimeUnit;

/**
 * Single supervisor for the two embedded Go processes.
 *
 * <p>The service owns one instance and calls {@link #ensureStarted(long)} after
 * an explicit user start. All file, process, probe and backoff work runs on one
 * daemon worker; the main thread only reads the immutable {@link SelfDeployStatus}
 * projection. Every method that can restart a role takes the current
 * supervision generation and re-checks it after blocking work, so a late
 * backoff callback or a rotation interrupted by "关闭后台" can never start a
 * process for an obsolete generation.</p>
 *
 * <p>Readiness requires all four facts from the proposal: the {@link Process}
 * is alive, a matching single-line JSON receipt was read from stdout, the
 * device-service {@code /health} identity matches, and the MCP initialize
 * probe returns the expected {@code serverInfo}. Structural exit codes fail
 * fast; other exits use the fixed {@code 1/2/4/8/15s} retry ladder.</p>
 */
final class SelfDeploySupervisor {
    private static final Charset UTF_8 = Charset.forName("UTF-8");
    private static final long TICK_MS = 500L;
    private static final int MAX_RECEIPT_BYTES = 8 * 1024;

    interface Callbacks {
        /** Read from the service's persisted lifecycle preference. */
        boolean backgroundWanted();

        /** Called from a worker thread after the immutable status changed. */
        void onStatusChanged();
    }

    interface Completion {
        void onComplete();
    }

    private final Context context;
    private final Callbacks callbacks;
    private final ScheduledExecutorService worker;
    private final SelfDeployPolicy.Generation generation = new SelfDeployPolicy.Generation();
    private final Object lifecycleLock = new Object();

    private volatile SelfDeployStatus status = SelfDeployStatus.inactive();
    private volatile boolean stopped;
    private volatile boolean installPaused;
    private volatile boolean rotating;
    private volatile boolean rotationRestartPending;
    private volatile boolean rotationFailed;
    private volatile boolean configReady;
    private volatile String faultCode;
    private volatile boolean scheduled;
    private volatile SelfDeployConfig config;

    private SelfDeployManifest manifest;
    private SelfDeployLog log;
    private SelfDeployShizuku shizuku;
    private String shizukuInternalToken;
    private RoleProcess service;
    private RoleProcess mcp;

    SelfDeploySupervisor(Context context, Callbacks callbacks) {
        this.context = context.getApplicationContext() == null
                ? context : context.getApplicationContext();
        this.callbacks = callbacks;
        this.worker = Executors.newSingleThreadScheduledExecutor(new ThreadFactory() {
            @Override
            public Thread newThread(Runnable task) {
                Thread thread = new Thread(task, "self-deploy-supervisor");
                thread.setDaemon(true);
                return thread;
            }
        });
    }

    /**
     * Starts or joins the current supervision round. Repeated calls with the
     * same generation are coalesced by the worker flag below.
     */
    void ensureStarted(long requestedGeneration) {
        synchronized (lifecycleLock) {
            generation.adopt(requestedGeneration);
            if (scheduled || stopped) {
                return;
            }
            scheduled = true;
            worker.scheduleWithFixedDelay(new Runnable() {
                @Override
                public void run() {
                    tickSafely();
                }
            }, 0L, TICK_MS, TimeUnit.MILLISECONDS);
        }
    }

    /** User retry: clear a failed role and let the normal ladder start it again. */
    void retry(long requestedGeneration) {
        synchronized (lifecycleLock) {
            generation.adopt(requestedGeneration);
        }
        enqueue(new Runnable() {
            @Override
            public void run() {
                if (stopped || !isCurrent(requestedGeneration)) {
                    return;
                }
                if (rotating) {
                    return;
                }
                faultCode = null;
                rotationFailed = false;
                retryFailedRole(service);
                retryFailedRole(mcp);
                publishStatus();
            }
        });
    }

    /** Re-publishes the current projection after an external refresh request. */
    void requestRefresh(final long requestedGeneration) {
        enqueue(new Runnable() {
            @Override
            public void run() {
                if (!stopped && isCurrent(requestedGeneration)) {
                    publishStatus();
                }
            }
        });
    }

    /**
     * Bounded shutdown executed on the service's dedicated shutdown worker.
     * Closes the MCP keepalive first, then device-service, and returns only
     * after both waits elapsed (destroyForcibly is the final bound).
     */
    void stopAll(long mcpWaitMs, long serviceWaitMs, final Completion completion) {
        final CountDownLatch done = new CountDownLatch(1);
        if (stopped) {
            done.countDown();
        } else {
            enqueue(new Runnable() {
                @Override
                public void run() {
                    try {
                        stopped = true;
                        rotating = false;
                        rotationRestartPending = false;
                        stopRole(mcp, mcpWaitMs);
                        stopRole(service, serviceWaitMs);
                        if (shizuku != null) {
                            shizuku.shutdownAsync();
                        }
                        resetRole(service);
                        resetRole(mcp);
                        publishStatus();
                    } finally {
                        done.countDown();
                    }
                }
            });
        }
        try {
            done.await(Math.max(1000L, mcpWaitMs + serviceWaitMs + 2000L), TimeUnit.MILLISECONDS);
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
        }
        if (completion != null) {
            completion.onComplete();
        }
    }

    /**
     * Stops both roles, atomically rotates only the external access token, then
     * restarts in order if the same generation and background intent survive.
     */
    void rotateAccessToken(final long requestedGeneration, final Completion completion) {
        if (stopped) {
            if (completion != null) {
                completion.onComplete();
            }
            return;
        }
        // The rotation intent itself opens the new generation before any blocking
        // stop; otherwise the post-stop re-check would still compare against the
        // previous generation and never restart the new one.
        synchronized (lifecycleLock) {
            generation.adopt(requestedGeneration);
        }
        enqueue(new Runnable() {
            @Override
            public void run() {
                try {
                    if (stopped || !isCurrent(requestedGeneration)) {
                        return;
                    }
                    rotating = true;
                    publishStatus();
                    boolean mcpStopped = stopRole(mcp, 3000L);
                    boolean serviceStopped = stopRole(service, 6000L);
                    if (!mcpStopped || !serviceStopped) {
                        // The old listener may still own the port/token. Do not
                        // rotate or restart on top of an unexited instance.
                        faultCode = "rotation_stop_timeout";
                        rotating = false;
                        publishStatus();
                        return;
                    }
                    if (stopped || !isCurrent(requestedGeneration)
                            || !callbacks.backgroundWanted()) {
                        publishStatus();
                        return;
                    }
                    if (!stopped && isCurrent(requestedGeneration)
                            && callbacks.backgroundWanted()) {
                        try {
                            config = config.rotateAccessToken();
                            faultCode = null;
                            rotationFailed = false;
                            configReady = true;
                            resetRole(service);
                            resetRole(mcp);
                            rotationRestartPending = true;
                            publishStatus();
                        } catch (SelfDeployConfig.ConfigException failure) {
                            rotationFailed = true;
                            faultCode = failure.code;
                            configReady = false;
                            rotating = false;
                            publishStatus();
                        }
                    } else {
                        rotating = false;
                        publishStatus();
                    }
                } finally {
                    if (!rotationRestartPending) {
                        rotating = false;
                        publishStatus();
                    }
                    if (completion != null) {
                        completion.onComplete();
                    }
                }
            }
        });
    }

    /** Immediate teardown from {@code ControlService.onDestroy}; no new work is accepted. */
    void shutdownNow() {
        stopped = true;
        rotationRestartPending = false;
        worker.shutdownNow();
        stopRoleImmediate(service);
        stopRoleImmediate(mcp);
        if (shizuku != null) {
            shizuku.shutdownAsync();
        }
        status = SelfDeployStatus.inactive();
    }

    SelfDeployStatus status() {
        return status;
    }

    String accessToken() {
        SelfDeployConfig current = config;
        return current == null ? null : current.accessToken;
    }

    boolean configReady() {
        return configReady;
    }

    boolean isRotating() {
        return rotating;
    }

    private boolean isCurrent(long requestedGeneration) {
        return generation.isCurrent(requestedGeneration);
    }

    private void tickSafely() {
        if (stopped) {
            return;
        }
        try {
            tick(generation.current());
        } catch (Throwable error) {
            if (log != null) {
                log.record("tick_failed");
            }
        }
    }

    // All transitions run on the same queue as the watchdog and process start.
    void pauseForInstall(String expected, java.util.function.Consumer<Boolean> done) {
        enqueue(() -> {
            boolean valid = !stopped && !rotating && !installPaused && callbacks.backgroundWanted()
                    && live(service) && expected.equals(service.instance) && live(mcp);
            if (valid) installPaused = true;
            done.accept(valid);
        });
    }

    private static boolean live(RoleProcess role) {
        return role != null && SelfDeployStatus.ROLE_RUNNING.equals(role.state)
                && role.process != null && role.process.isAlive();
    }

    void stopForInstall(String expected, java.util.function.Consumer<Boolean> done) {
        enqueue(() -> {
            boolean confirmed = false;
            try {
                if (installPaused && !stopped && live(service) && expected.equals(service.instance)
                        && live(mcp) && stopRole(mcp, 3000L)
                        && !stopped && live(service) && stopRole(service, 6000L)) {
                    confirmed = true;
                }
            } finally {
                publishStatus();
                done.accept(confirmed);
            }
        });
    }

    boolean installProcessGone(String instance) {
        RoleProcess role = service;
        Process process = role == null ? null : role.process;
        return installPaused && (process == null || !process.isAlive() || !instance.equals(role.instance));
    }

    void resumeAfterInstall() {
        enqueue(() -> {
            for (RoleProcess role : new RoleProcess[]{service, mcp}) {
                if (installPaused && role != null && "stop_timeout".equals(role.fault))
                    role.retryAfterInstallExit = true;
            }
            installPaused = false;
            tickSafely();
        });
    }

    private void tick(long requestedGeneration) {
        if (installPaused) return;
        if (stopped || !isCurrent(requestedGeneration) || !callbacks.backgroundWanted()) {
            return;
        }
        if (!configReady) {
            prepare();
            if (!configReady) {
                return;
            }
        }
        long now = SystemClock.elapsedRealtime();
        checkRole(service, requestedGeneration, now);
        if (service != null && SelfDeployStatus.ROLE_RUNNING.equals(service.state)) {
            checkRole(mcp, requestedGeneration, now);
        } else if (mcp != null && SelfDeployStatus.ROLE_RUNNING.equals(mcp.state)
                && (mcp.process == null || !mcp.process.isAlive())) {
            checkRole(mcp, requestedGeneration, now);
        }
        // Rotation stays visible until the restarted pair settles: both running,
        // or either role failed/did not restart.
        if (rotating && rotationRestartPending) {
            boolean serviceSettled = service != null && (SelfDeployStatus.ROLE_RUNNING.equals(service.state)
                    || SelfDeployStatus.ROLE_FAILED.equals(service.state));
            boolean mcpSettled = mcp != null && (SelfDeployStatus.ROLE_RUNNING.equals(mcp.state)
                    || SelfDeployStatus.ROLE_FAILED.equals(mcp.state));
            if ((serviceSettled && mcpSettled)
                    || (service != null && SelfDeployStatus.ROLE_FAILED.equals(service.state))) {
                rotationRestartPending = false;
                rotating = false;
                publishStatus();
            }
        }
    }

    private void prepare() {
        if (stopped || !callbacks.backgroundWanted()) {
            return;
        }
        try {
            if (log == null) {
                log = new SelfDeployLog(new File(new File(context.getFilesDir(), SelfDeployConfig.DIRECTORY),
                        "logs/supervisor.log"));
            }
            manifest = SelfDeployManifest.load(context);
            manifest.verifyNativeLibraries(new File(context.getApplicationInfo().nativeLibraryDir));
            String previousInternalToken = config == null ? null : config.internalToken;
            // A configuration migration never races an existing managed process.
            if (!stopRole(mcp, 3000L) || !stopRole(service, 6000L)) {
                throw new SelfDeployConfig.ConfigException("config_stop_timeout", "旧服务尚未退出，不能同步维护配置。");
            }
            resetRole(mcp);
            resetRole(service);
            config = SelfDeployConfig.prepare(context, manifest.maintenanceEvidence);
            SelfDeployArtifacts.ensure(context, manifest, config);
            if (previousInternalToken != null && !previousInternalToken.equals(config.internalToken)) {
                // A regenerated group changes the bridge credential; no old
                // listener may keep running against the new Go configuration.
                stopRole(service, 6000L);
                stopRole(mcp, 3000L);
                resetRole(service);
                resetRole(mcp);
            }
            if (shizuku != null && !config.internalToken.equals(shizukuInternalToken)) {
                // A recovered/regenerated group changed the internal token; the
                // old bridge would authenticate with a stale credential.
                shizuku.shutdownAsync();
                shizuku = null;
                shizukuInternalToken = null;
            }
            if (service == null) {
                service = new RoleProcess(SelfDeployPolicy.ROLE_SERVICE,
                        SelfDeployManifest.NATIVE_SERVICE, config.configFile);
            }
            if (mcp == null) {
                mcp = new RoleProcess(SelfDeployPolicy.ROLE_MCP,
                        SelfDeployManifest.NATIVE_MCP, config.mcpConfigFile);
            }
            if (shizuku == null) {
                shizuku = new SelfDeployShizuku(context, config, log, new SelfDeployShizuku.Listener() {
                    @Override
                    public void onShizukuStateChanged() {
                        publishStatus();
                    }
                });
                if (context instanceof ControlApplication) {
                    ((ControlApplication) context).setDisplayHelperProvider(shizuku);
                }
                shizukuInternalToken = config.internalToken;
                shizuku.start();
            }
            configReady = true;
            if (!rotationFailed) {
                faultCode = null;
            }
            log.record("runtime_ready");
        } catch (SelfDeployManifest.ConfigException failure) {
            faultCode = failure.code;
            configReady = false;
            log.record("runtime_fault", 0L, failure.code);
        } catch (SelfDeployConfig.ConfigException failure) {
            faultCode = failure.code;
            configReady = false;
            log.record("config_fault", 0L, failure.code);
        } catch (Throwable failure) {
            faultCode = "config_internal";
            configReady = false;
            log.record("runtime_fault");
        }
        publishStatus();
    }

    private void checkRole(final RoleProcess role, final long requestedGeneration, long now) {
        if (role == null) {
            return;
        }
        if (role.process != null && !role.process.isAlive()) {
            int exitCode = exitCodeOf(role.process);
            closeRoleStreams(role);
            role.process = null;
            if (role.retryAfterInstallExit) {
                role.retryAfterInstallExit = false;
                resetRole(role);
                publishStatus();
                return;
            }
            if (SelfDeployStatus.ROLE_RUNNING.equals(role.state)
                    || SelfDeployStatus.ROLE_STARTING.equals(role.state)) {
                handleFailure(role, exitCode, null);
            }
            return;
        }
        if (role.process != null && role.process.isAlive()) {
            if (SelfDeployStatus.ROLE_RUNNING.equals(role.state) && role.readySince > 0
                    && now - role.readySince >= SelfDeployPolicy.STABLE_RESET_MS) {
                role.retries = 0;
                role.fault = null;
                role.readySince = 0L;
                publishStatus();
            }
            return;
        }
        if (SelfDeployStatus.ROLE_FAILED.equals(role.state)) {
            return;
        }
        if (SelfDeployStatus.ROLE_BACKOFF.equals(role.state)
                && now < role.nextStartAt) {
            return;
        }
        if (SelfDeployStatus.ROLE_STOPPED.equals(role.state)
                || SelfDeployStatus.ROLE_BACKOFF.equals(role.state)) {
            startRole(role, requestedGeneration);
        }
    }

    private void startRole(final RoleProcess role, final long requestedGeneration) {
        if (installPaused) return;
        if (stopped || !isCurrent(requestedGeneration) || !callbacks.backgroundWanted()) {
            return;
        }
        role.state = SelfDeployStatus.ROLE_STARTING;
        role.fault = null;
        publishStatus();
        long startedAt = SystemClock.elapsedRealtime();
        File executable = new File(context.getApplicationInfo().nativeLibraryDir, role.executable);
        Process process = null;
        try {
            File logDir = new File(new File(context.getFilesDir(), SelfDeployConfig.DIRECTORY), "logs");
            File logFile = new File(logDir, SelfDeployPolicy.logFileName(role.role));
            ProcessBuilder builder = new ProcessBuilder(SelfDeployPolicy.processCommand(
                    executable.getAbsolutePath(),
                    role.configFile.getAbsolutePath(),
                    logFile.getAbsolutePath()));
            // Do not pipe stderr into Java: after an App SIGKILL the read end closes and
            // a Go log write could hit EPIPE/SIGPIPE before the stdin EOF graceful path.
            // Each Go process writes its own rotating whitelisted JSONL log via -log-file;
            // supervision keeps only controlled states and exit codes.
            builder.redirectError(new File("/dev/null"));
            process = builder.start();
            role.process = process;
            role.stdin = process.getOutputStream();
            role.readySince = 0L;
            log.record(role.role.equals(SelfDeployPolicy.ROLE_SERVICE)
                    ? "service_start" : "mcp_start", role.retries, null);
            long remaining = SelfDeployPolicy.READY_TIMEOUT_MS
                    - (SystemClock.elapsedRealtime() - startedAt);
            String receipt = readReceipt(process.getInputStream(), Math.max(1L, remaining));
            if (receipt == null) {
                // A startup process may already be gone. Read its real exit code so
                // structural 2..6 (service) / 2..4 (mcp) still fail fast instead of
                // being rewritten as a generic retryable timeout.
                int exitCode = process.isAlive() ? 1 : exitCodeOf(process);
                handleFailure(role, exitCode, process.isAlive() ? "ready_timeout" : null);
                return;
            }
            if (!isCurrent(requestedGeneration)) {
                terminateStartedRole(role, process);
                return;
            }
            long probeBudget = SelfDeployPolicy.READY_TIMEOUT_MS
                    - (SystemClock.elapsedRealtime() - startedAt);
            if (probeBudget <= 0L) {
                handleFailure(role, 1, "ready_timeout");
                return;
            }
            JSONObject json;
            try {
                json = new JSONObject(receipt);
            } catch (Throwable invalid) {
                handleFailure(role, 1, "probe_failed");
                return;
            }
            String expectedListen = role.role.equals(SelfDeployPolicy.ROLE_SERVICE)
                    ? "127.0.0.1:18880" : "127.0.0.1:18882";
            String receiptInstance = json.optString("instance_id", "");
            if (!json.optBoolean("ready", false)
                    || !role.role.equals(json.optString("role", ""))
                    || !expectedListen.equals(json.optString("listen", ""))
                    || receiptInstance.isEmpty()
                    || !GeneratedVersion.RELEASE_VERSION.equals(
                            json.optString("release_version", ""))
                    || !GeneratedVersion.CONTRACT_VERSION.equals(
                            json.optString("contract_version", ""))) {
                handleFailure(role, 1, "probe_failed");
                return;
            }
            boolean probe = role.role.equals(SelfDeployPolicy.ROLE_SERVICE)
                    ? probeHealth(receiptInstance, probeBudget) : probeMcp(receiptInstance, probeBudget);
            if (!probe || SystemClock.elapsedRealtime() - startedAt > SelfDeployPolicy.READY_TIMEOUT_MS) {
                int exitCode = process.isAlive() ? 1 : exitCodeOf(process);
                handleFailure(role, exitCode, process.isAlive() ? "probe_failed" : null);
                return;
            }
            if (!isCurrent(requestedGeneration) || !process.isAlive()) {
                if (!isCurrent(requestedGeneration)) {
                    terminateStartedRole(role, process);
                } else {
                    int exitCode = exitCodeOf(process);
                    handleFailure(role, exitCode, null);
                }
                return;
            }
            role.instance = receiptInstance;
            role.state = SelfDeployStatus.ROLE_RUNNING;
            role.fault = null;
            role.readySince = SystemClock.elapsedRealtime();
            log.record(role.role.equals(SelfDeployPolicy.ROLE_SERVICE)
                    ? "service_ready" : "mcp_ready", role.retries, null);
            publishStatus();
        } catch (Throwable failure) {
            if (process != null) {
                role.process = process;
            }
            int exitCode = process != null && !process.isAlive() ? exitCodeOf(process) : 1;
            handleFailure(role, exitCode,
                    process != null && process.isAlive() ? "probe_failed" : null);
        }
    }

    /** Closes a role whose generation became obsolete before it could be published. */
    private void terminateStartedRole(RoleProcess role, Process process) {
        closeRoleStreams(role);
        role.process = null;
        try {
            if (process != null) {
                process.destroyForcibly();
                process.waitFor(1000L, TimeUnit.MILLISECONDS);
            }
        } catch (Throwable ignored) {
            // Best effort; the role is already detached.
        }
        role.state = SelfDeployStatus.ROLE_STOPPED;
    }

    private void handleFailure(RoleProcess role, int exitCode, String faultOverride) {
        closeRoleStreams(role);
        Process process = role.process;
        boolean gone = true;
        if (process != null) {
            try {
                if (process.isAlive()) {
                    process.destroyForcibly();
                    gone = process.waitFor(1000L, TimeUnit.MILLISECONDS);
                }
            } catch (Throwable ignored) {
                gone = false;
            }
        }
        role.process = null;
        if (!gone) {
            // Do not schedule a retry while the previous listener may still own
            // the port and the old access token.
            role.process = process;
            role.state = SelfDeployStatus.ROLE_FAILED;
            role.fault = "stop_timeout";
            role.retryable = false;
            role.readySince = 0L;
            log.record("role_stop_timeout");
            publishStatus();
            return;
        }
        SelfDeployPolicy.FailurePlan plan = SelfDeployPolicy.planFailure(role.role,
                Math.max(0, exitCode), role.retries);
        String fault = plan.exhausted ? plan.fault
                : (faultOverride == null ? plan.fault : faultOverride);
        role.retries = plan.retries;
        role.fault = fault;
        if (plan.exhausted) {
            role.state = SelfDeployStatus.ROLE_FAILED;
            role.retryable = plan.retryable;
            role.nextStartAt = 0L;
            log.record("role_failed", role.retries, fault);
        } else {
            role.state = SelfDeployStatus.ROLE_BACKOFF;
            role.retryable = false;
            role.nextStartAt = SystemClock.elapsedRealtime() + plan.delayMs;
            log.record("role_backoff", role.retries, fault);
        }
        publishStatus();
    }

    /**
     * Stops one role and reports whether the old listener is confirmed gone.
     * A process that survives both the graceful wait and destroyForcibly must
     * not be replaced: the caller keeps the role failed so a new listener can
     * never race the old port/token holder.
     */
    private boolean stopRole(RoleProcess role, long waitMs) {
        if (role == null) {
            return true;
        }
        closeRoleStreams(role);
        Process process = role.process;
        role.process = null;
        boolean exited = true;
        if (process != null) {
            try {
                exited = process.waitFor(Math.max(1L, waitMs), TimeUnit.MILLISECONDS);
                if (!exited) {
                    process.destroyForcibly();
                    exited = process.waitFor(1000L, TimeUnit.MILLISECONDS);
                }
            } catch (InterruptedException interrupted) {
                Thread.currentThread().interrupt();
                process.destroyForcibly();
                exited = false;
            } catch (Throwable ignored) {
                process.destroyForcibly();
                try {
                    exited = process.waitFor(1000L, TimeUnit.MILLISECONDS);
                } catch (Throwable stillNotExited) {
                    exited = false;
                }
            }
        }
        if (!exited) {
            // Keep the survivor reference so a later teardown retries the kill;
            // the failed state prevents any replacement listener from starting.
            role.process = process;
            role.state = SelfDeployStatus.ROLE_FAILED;
            role.fault = "stop_timeout";
            role.retryable = false;
            role.readySince = 0L;
            log.record(role.role.equals(SelfDeployPolicy.ROLE_SERVICE)
                    ? "service_stop_timeout" : "mcp_stop_timeout", waitMs, null);
            publishStatus();
            return false;
        }
        role.state = SelfDeployStatus.ROLE_STOPPED;
        role.readySince = 0L;
        log.record(role.role.equals(SelfDeployPolicy.ROLE_SERVICE)
                ? "service_stop" : "mcp_stop", waitMs, null);
        return true;
    }

    private static void stopRoleImmediate(RoleProcess role) {
        if (role == null) {
            return;
        }
        Process process = role.process;
        role.process = null;
        closeStreamsQuietly(role.stdin);
        role.stdin = null;
        if (process != null) {
            try {
                process.destroyForcibly();
            } catch (Throwable ignored) {
                // Best effort during process teardown.
            }
        }
    }

    private static void closeRoleStreams(RoleProcess role) {
        closeStreamsQuietly(role.stdin);
        role.stdin = null;
    }

    private void retryFailedRole(RoleProcess role) {
        if (role != null && SelfDeployStatus.ROLE_FAILED.equals(role.state)) {
            resetRole(role);
        }
    }

    private void resetRole(RoleProcess role) {
        if (role == null) {
            return;
        }
        Process survivor = role.process;
        role.process = null;
        closeRoleStreams(role);
        if (survivor != null) {
            try {
                survivor.destroyForcibly();
                if (!survivor.waitFor(1000L, TimeUnit.MILLISECONDS)) {
                    role.process = survivor;
                    role.state = SelfDeployStatus.ROLE_FAILED;
                    role.fault = "stop_timeout";
                    role.retryable = false;
                    role.readySince = 0L;
                    return;
                }
            } catch (Throwable ignored) {
                // Best effort; a survivor remains failed below when observed again.
            }
        }
        role.state = SelfDeployStatus.ROLE_STOPPED;
        role.retries = 0;
        role.fault = null;
        role.retryable = false;
        role.nextStartAt = 0L;
        role.readySince = 0L;
    }

    private static int exitCodeOf(Process process) {
        try {
            return process.exitValue();
        } catch (IllegalThreadStateException stillRunning) {
            return 1;
        } catch (Throwable unavailable) {
            return 1;
        }
    }

    private static String readReceipt(InputStream input, long timeoutMs) {
        FutureTask<String> task = new FutureTask<String>(new Callable<String>() {
            @Override
            public String call() throws Exception {
                BufferedReader reader = new BufferedReader(new InputStreamReader(input, UTF_8));
                return reader.readLine();
            }
        });
        Thread thread = new Thread(task, "self-deploy-receipt");
        thread.setDaemon(true);
        thread.start();
        try {
            String line = task.get(timeoutMs, TimeUnit.MILLISECONDS);
            if (line == null || line.length() > MAX_RECEIPT_BYTES) {
                return null;
            }
            return line;
        } catch (Throwable timeoutOrFailure) {
            task.cancel(true);
            return null;
        }
    }

    private boolean probeHealth(String instanceId, long budgetMs) {
        HttpURLConnection connection = null;
        try {
            connection = (HttpURLConnection) new URL("http://127.0.0.1:18880/health")
                    .openConnection();
            connection.setConnectTimeout((int) Math.max(250L, Math.min(2000L, budgetMs)));
            connection.setReadTimeout((int) Math.max(250L, Math.min(2500L, budgetMs)));
            connection.setRequestMethod("GET");
            if (connection.getResponseCode() != 200) {
                return false;
            }
            JSONObject json = new JSONObject(readBounded(connection.getInputStream()));
            return "ok".equals(json.optString("status", ""))
                    && instanceId.equals(json.optString("service_instance_id", ""))
                    && GeneratedVersion.RELEASE_VERSION.equals(
                            json.optString("release_version", ""))
                    && GeneratedVersion.CONTRACT_VERSION.equals(
                            json.optString("contract_version", ""));
        } catch (Throwable failure) {
            return false;
        } finally {
            if (connection != null) {
                connection.disconnect();
            }
        }
    }

    private boolean probeMcp(String instanceId, long budgetMs) {
        HttpURLConnection connection = null;
        try {
            connection = (HttpURLConnection) new URL("http://127.0.0.1:18882/mcp")
                    .openConnection();
            connection.setConnectTimeout((int) Math.max(250L, Math.min(2000L, budgetMs)));
            connection.setReadTimeout((int) Math.max(250L, Math.min(3000L, budgetMs)));
            connection.setRequestMethod("POST");
            connection.setDoOutput(true);
            connection.setRequestProperty("Content-Type", "application/json");
            connection.setRequestProperty("Accept", "application/json, text/event-stream");
            connection.setRequestProperty("Authorization", "Bearer " + config.accessToken);
            String body = "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\","
                    + "\"params\":{\"protocolVersion\":\"2026-07-28\",\"capabilities\":{},"
                    + "\"clientInfo\":{\"name\":\"mobile-use-control\",\"version\":"
                    + JSONObject.quote(GeneratedVersion.RELEASE_VERSION) + "}}}";
            OutputStream output = connection.getOutputStream();
            try {
                output.write(body.getBytes(UTF_8));
            } finally {
                output.close();
            }
            if (connection.getResponseCode() != 200) {
                return false;
            }
            String payload = readBounded(connection.getInputStream());
            JSONObject json = parseMcpPayload(payload);
            if (json == null) {
                return false;
            }
            JSONObject result = json.optJSONObject("result");
            if (result == null) {
                return false;
            }
            JSONObject serverInfo = result.optJSONObject("serverInfo");
            return serverInfo != null
                    && "mobile-use-vnext".equals(serverInfo.optString("name", ""))
                    && GeneratedVersion.RELEASE_VERSION.equals(
                            serverInfo.optString("version", ""));
        } catch (Throwable failure) {
            return false;
        } finally {
            if (connection != null) {
                connection.disconnect();
            }
        }
    }

    private static JSONObject parseMcpPayload(String payload) {
        if (payload == null) {
            return null;
        }
        try {
            return new JSONObject(payload.trim());
        } catch (Throwable direct) {
            // Streamable HTTP may answer as SSE; take the first data line.
        }
        String[] lines = payload.split("\n", -1);
        for (String line : lines) {
            String trimmed = line.trim();
            if (trimmed.startsWith("data:")) {
                String data = trimmed.substring("data:".length()).trim();
                if (data.isEmpty()) {
                    continue;
                }
                try {
                    return new JSONObject(data);
                } catch (Throwable ignored) {
                    // Continue with the next event.
                }
            }
        }
        return null;
    }

    private static String readBounded(InputStream input) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        byte[] buffer = new byte[8 * 1024];
        int total = 0;
        try {
            while (true) {
                int read = input.read(buffer);
                if (read < 0) {
                    break;
                }
                total += read;
                if (total > 256 * 1024) {
                    throw new IOException("response_too_large");
                }
                output.write(buffer, 0, read);
            }
            return new String(output.toByteArray(), UTF_8);
        } finally {
            input.close();
        }
    }

    private void publishStatus() {
        SelfDeployStatus next;
        synchronized (lifecycleLock) {
            SelfDeployStatus.Shizuku shizukuStatus = shizuku == null
                    ? SelfDeployStatus.Shizuku.stopped() : shizuku.status();
            next = new SelfDeployStatus(callbacks.backgroundWanted(), shizukuStatus,
                    roleStatus(service), roleStatus(mcp), rotating, configReady, faultCode);
            status = next;
        }
        try {
            callbacks.onStatusChanged();
        } catch (Throwable ignored) {
            // The UI projection is best effort; supervision continues.
        }
    }

    private static SelfDeployStatus.Role roleStatus(RoleProcess role) {
        if (role == null) {
            return SelfDeployStatus.Role.stopped();
        }
        return new SelfDeployStatus.Role(role.state, role.retries, role.fault, role.retryable);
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

    private static void closeStreamsQuietly(java.io.Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (Throwable ignored) {
            // Best effort.
        }
    }

    private static final class RoleProcess {
        final String role;
        final String executable;
        final File configFile;
        boolean retryAfterInstallExit;
        volatile String instance;
        volatile Process process;
        volatile OutputStream stdin;
        volatile String state = SelfDeployStatus.ROLE_STOPPED;
        volatile int retries;
        volatile String fault;
        volatile boolean retryable;
        volatile long nextStartAt;
        volatile long readySince;

        RoleProcess(String role, String executable, File configFile) {
            this.role = role;
            this.executable = executable;
            this.configFile = configFile;
        }
    }
}
