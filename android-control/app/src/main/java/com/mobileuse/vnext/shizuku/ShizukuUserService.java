package com.mobileuse.vnext.shizuku;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.os.Binder;
import android.os.Bundle;
import android.os.IBinder;
import android.os.ParcelFileDescriptor;
import android.os.Process;
import android.os.ResultReceiver;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructPollfd;
import android.system.StructStat;
import android.view.InputDevice;
import android.view.InputEvent;
import android.view.MotionEvent;
import android.view.ViewConfiguration;

import java.io.Closeable;
import java.io.File;
import java.io.FileDescriptor;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.security.SecureRandom;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.SynchronousQueue;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.regex.Pattern;

/**
 * Root or Shell user service for the Shizuku 04 device backend.
 *
 * <p>Shizuku API v13 constructs this class with a package Context. The Context
 * is the only source of the project App UID and the control APK path; both are
 * captured once at construction. Every device primitive checks the Binder
 * caller against that UID. {@link #destroy()} is different: it is reserved for
 * the Shizuku shell/root service that owns the user-service process.</p>
 *
 * <p>The fixed execution surface accepts only the adapter's main-screen read
 * commands and structured input argv. Nothing is passed to a shell except the
 * fixed probe form {@code sh -c "exit N"}. All process output is streamed into
 * caller-supplied ParcelFileDescriptors with bounded concurrent drains.</p>
 */
public final class ShizukuUserService extends IShizukuUserService.Stub {

    private static final long U2_JAR_BYTES = ShizukuServiceRules.U2_JAR_BYTES;
    private static final String U2_JAR_SHA256 = ShizukuServiceRules.U2_JAR_SHA256;
    private static final long APPLIST_DEX_BYTES = ShizukuServiceRules.APPLIST_DEX_BYTES;
    private static final String APPLIST_DEX_SHA256 = ShizukuServiceRules.APPLIST_DEX_SHA256;

    private static final int MAX_RUN_TIMEOUT_MS = 30000;
    private static final int MAX_START_TIMEOUT_MS = 30000;
    private static final int MAX_GESTURE_TIMEOUT_MS = ShizukuGestureRules.MAX_TIMEOUT_MS;
    private static final int RESULT_COMPLETED = 0;
    /** {@code InputEventInjectionSync.WAIT_FOR_RESULT}; three-arg global injector. */
    private static final int INJECT_MODE_WAIT_FOR_RESULT = 1;
    private static final int GESTURE_POINTER_INDEX = 1;
    private static final int STDOUT_LIMIT = 8 << 20;
    private static final int STDERR_LIMIT = 64 << 10;
    private static final int SCREENSHOT_LIMIT = 24 << 20;
    private static final int PROBE_LIMIT = 4096;
    private static final int MAX_PORT_LINE = 64;
    private static final int AUX_DRAIN_LIMIT = 64 << 10;
    private static final int PROC_READ_LIMIT = 4096;
    private static final int SHELL_OUTPUT_READ_LIMIT = ShizukuServiceRules.SHELL_OUTPUT_READ_LIMIT;

    private static final int RESULT_REJECTED = -1;
    private static final int RESULT_UNKNOWN = -2;
    private static final int RESULT_OVERFLOW = -3;
    private static final int RESULT_ESRCH = 3;
    private static final int FALLBACK_TO_PROCESS = -5;

    private static final ThreadPoolExecutor THUMBNAIL = VisualDeadline.worker("mu04-thumb-raw");

    private static final ThreadPoolExecutor IO_POOL = new ThreadPoolExecutor(
            0, 16, 30L, TimeUnit.SECONDS, new SynchronousQueue<Runnable>(), new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "mu04-io");
                    thread.setDaemon(true);
                    return thread;
                }
            });

    private static final ThreadPoolExecutor BINDER_DUMP_POOL = new ThreadPoolExecutor(
            0, 4, 30L, TimeUnit.SECONDS, new SynchronousQueue<Runnable>(), new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "mu04-binder-dump");
                    thread.setDaemon(true);
                    return thread;
                }
            });

    private static final ThreadPoolExecutor BINDER_INPUT_POOL = new ThreadPoolExecutor(
            0, 2, 30L, TimeUnit.SECONDS, new SynchronousQueue<Runnable>(), new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "mu04-binder-input");
                    thread.setDaemon(true);
                    return thread;
                }
            });

    private static final ThreadPoolExecutor BINDER_CMD_POOL = new ThreadPoolExecutor(
            0, 4, 30L, TimeUnit.SECONDS, new SynchronousQueue<Runnable>(), new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "mu04-binder-cmd");
                    thread.setDaemon(true);
                    return thread;
                }
            });

    private static final ShizukuBinderInputRunner.Clock ELAPSED_CLOCK =
            new ShizukuBinderInputRunner.Clock() {
                @Override
                public long elapsedMillis() {
                    return SystemClock.elapsedRealtime();
                }
            };

    private static final ShizukuBinderCommandRunner.Clock COMMAND_CLOCK =
            new ShizukuBinderCommandRunner.Clock() {
                @Override
                public long elapsedMillis() {
                    return SystemClock.elapsedRealtime();
                }
            };

    private static volatile Method binderShellCommandMethod;
    private static volatile boolean binderShellCommandResolved;

    private static final Pattern TOKEN_PATTERN = Pattern.compile("^[0-9a-f]{64}$");

    private final Context appContext;
    private final int appUid;
    private final String appApkPath;
    private final int serviceUid;
    private final String u2Directory;
    private final String u2Jar;
    private final String appListDex;
    private final String shellRunner;
    private final String shellRoot;
    private final String shellRunnerTmpPrefix;

    private final Object u2Lock = new Object();
    private U2Runtime u2Runtime;

    /** Shizuku API v13 constructor. Shizuku supplies the package Context. */
    public ShizukuUserService(Context context) {
        serviceUid = Process.myUid();
        if (!ShizukuServiceRules.isTrustedUid(serviceUid)) {
            throw new IllegalStateException("user_service_uid_rejected");
        }
        u2Directory = ShizukuServiceRules.u2DirectoryForUid(serviceUid);
        u2Jar = ShizukuServiceRules.u2JarForUid(serviceUid);
        appListDex = ShizukuServiceRules.appListDexForUid(serviceUid);
        shellRunner = ShizukuServiceRules.shellRunnerForUid(serviceUid);
        shellRoot = ShizukuServiceRules.shellRootForUid(serviceUid);
        shellRunnerTmpPrefix = ShizukuServiceRules.shellRunnerTmpPrefixForUid(serviceUid);
        if (context == null) {
            throw new IllegalArgumentException("context is required");
        }
        ApplicationInfo application = context.getApplicationInfo();
        if (application == null) {
            throw new IllegalArgumentException("application info is required");
        }
        String apkPath = context.getPackageCodePath();
        if (apkPath == null || apkPath.isEmpty()) {
            throw new IllegalArgumentException("package code path is required");
        }
        appContext = context;
        appUid = application.uid;
        appApkPath = apkPath;
    }

    @Override
    public void destroy() {
        if (!isShizukuServerCaller()) {
            return;
        }
        try {
            stopHeldU2();
        } finally {
            System.exit(0);
        }
    }

    @Override
    public int uid() {
        if (!isAppCaller()) {
            return -1;
        }
        return Process.myUid();
    }

    @Override
    public int run(String kind, String arg, int timeoutMs, ParcelFileDescriptor stdout,
            ParcelFileDescriptor stderr) {
        if (!isAppCaller()) {
            closeQuietly(stdout);
            closeQuietly(stderr);
            return RESULT_REJECTED;
        }
        if (stdout == null || stderr == null) {
            closeQuietly(stdout);
            closeQuietly(stderr);
            return RESULT_REJECTED;
        }
        if (timeoutMs < 1 || timeoutMs > MAX_RUN_TIMEOUT_MS || arg == null || kind == null) {
            closeQuietly(stdout);
            closeQuietly(stderr);
            return RESULT_REJECTED;
        }
        if ("screenshot_thumb".equals(kind)) {
            closeQuietly(stderr);
            long started = SystemClock.elapsedRealtime();
            try {
                ShizukuServiceRules.Thumbnail spec = ShizukuServiceRules.parseThumbnail(arg);
                if (timeoutMs > VisualDeadline.MAX_MS || spec == null) return RESULT_REJECTED;
                return runThumbnail(spec, started, timeoutMs, stdout);
            } finally {
                closeQuietly(stdout);
            }
        }
        if ("command".equals(kind)) {
            if (ShizukuServiceRules.isAppListCommand(arg, serviceUid)) {
                return runAppList(timeoutMs, stdout, stderr);
            }
            if (arg.startsWith("proc_stat")) {
                int[] pids = ShizukuServiceRules.parseProcStatPids(arg);
                if (pids == null) {
                    closeQuietly(stdout);
                    closeQuietly(stderr);
                    return RESULT_REJECTED;
                }
                return runProcStat(pids, stdout, stderr);
            }
            String[] argv = ShizukuServiceRules.parseCommand(arg, serviceUid);
            if (argv == null) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            // One absolute budget covers the direct attempt and any bounded
            // fallback handoff to the process path.
            long deadline = SystemClock.elapsedRealtime() + timeoutMs;
            int rc = FALLBACK_TO_PROCESS;
            String propertyName = ShizukuServiceRules.resolveSystemPropertyName(arg);
            if (ShizukuServiceRules.isBootIdCommand(arg)) {
                rc = tryReadBootId(stdout, stderr);
            } else if (propertyName != null) {
                rc = tryReadSystemProperty(propertyName, stdout, stderr);
            } else {
                ShizukuServiceRules.BinderDumpSpec dumpSpec =
                        ShizukuServiceRules.resolveBinderDumpSpec(arg);
                ShizukuServiceRules.BinderInputSpec inputSpec =
                        ShizukuServiceRules.resolveBinderInputSpec(arg);
                ShizukuServiceRules.BinderShellSpec shellSpec =
                        ShizukuServiceRules.resolveBinderShellSpec(arg);
                if (dumpSpec != null) {
                    rc = tryRunBinderDump(dumpSpec, deadline, stdout, stderr);
                } else if (inputSpec != null) {
                    rc = tryRunBinderInput(inputSpec, deadline, stdout, stderr);
                } else if (shellSpec != null) {
                    rc = tryRunBinderShellCommand(shellSpec, deadline, stdout, stderr);
                }
            }
            if (rc != FALLBACK_TO_PROCESS) {
                return rc;
            }
            // A direct path that provably never touched the caller's streams
            // may still run the original process with the remaining budget.
            long remaining = deadline - SystemClock.elapsedRealtime();
            if (remaining <= 0) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_UNKNOWN;
            }
            return runProcess(new ProcessBuilder(argv), (int) remaining, stdout, stderr,
                    STDOUT_LIMIT, STDERR_LIMIT, false, RESULT_UNKNOWN);
        }
        if ("screenshot".equals(kind)) {
            String[] argv = parseScreenshot(arg);
            if (argv == null) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            // A real deadline is reported with its own code so the caller can
            // distinguish it from a fast rejection or an unknown failure.
            return runProcess(new ProcessBuilder(argv), timeoutMs, stdout, stderr,
                    SCREENSHOT_LIMIT, STDERR_LIMIT, false,
                    ShizukuServiceRules.SCREENSHOT_TIMEOUT_RESULT);
        }
        if ("probe".equals(kind)) {
            String[] argv = parseProbe(arg);
            if (argv == null) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            return runProcess(new ProcessBuilder(argv), timeoutMs, stdout, stderr,
                    PROBE_LIMIT, PROBE_LIMIT, false, RESULT_UNKNOWN);
        }
        closeQuietly(stdout);
        closeQuietly(stderr);
        return RESULT_REJECTED;
    }

    private static int runThumbnail(ShizukuServiceRules.Thumbnail spec, long started, int timeoutMs,
            ParcelFileDescriptor stdout) {
        FileDescriptor fd = stdout.getFileDescriptor();
        try (VisualDeadline deadline = new VisualDeadline(SystemClock::elapsedRealtime,
                () -> VisualFd.peerOpen(fd, false), started + timeoutMs, started, timeoutMs)) {
            Integer exit = deadline.call(THUMBNAIL, () -> {
                ProcessBuilder builder = new ProcessBuilder(spec.argv);
                builder.redirectError(new File("/dev/null"));
                if (!deadline.live()) return RESULT_UNKNOWN;
                java.lang.Process child = builder.start();
                try {
                    if (!deadline.onClose(() -> {
                        if (child.isAlive()) child.destroyForcibly();
                    }) || !deadline.live()) return RESULT_UNKNOWN;
                    byte[] frame = VisualThumbnailSampler.readProcess(child, spec.max, deadline);
                    return frame != null && VisualFd.write(fd, frame, deadline)
                            ? RESULT_COMPLETED : RESULT_UNKNOWN;
                } finally {
                    if (child.isAlive()) child.destroyForcibly();
                    closeProcessStreams(child);
                }
            });
            if (deadline.remaining() == 0) return ShizukuServiceRules.SCREENSHOT_TIMEOUT_RESULT;
            return exit == null ? RESULT_UNKNOWN : exit;
        } catch (RuntimeException failure) {
            return RESULT_UNKNOWN;
        }
    }

    @Override
    public boolean pushU2(ParcelFileDescriptor input, int size) {
        if (!isAppCaller()) {
            closeQuietly(input);
            return false;
        }
        if (input == null || size != (int) U2_JAR_BYTES) {
            closeQuietly(input);
            return false;
        }
        return installPinnedJar(input);
    }

    @Override
    public int startU2(String bearer, int timeoutMs) {
        if (!isAppCaller()) {
            return RESULT_REJECTED;
        }
        if (bearer == null || !TOKEN_PATTERN.matcher(bearer).matches()) {
            return RESULT_REJECTED;
        }
        if (timeoutMs < 1 || timeoutMs > MAX_START_TIMEOUT_MS) {
            return RESULT_REJECTED;
        }
        synchronized (u2Lock) {
            if (u2Runtime != null) {
                if (!u2Runtime.exited && u2Runtime.process.isAlive()) {
                    return RESULT_REJECTED;
                }
                u2Runtime.stop();
                u2Runtime = null;
            }
            if (!isPinnedJarReady()) {
                return RESULT_REJECTED;
            }

            java.lang.Process process;
            try {
                ProcessBuilder builder = new ProcessBuilder(
                        "/system/bin/app_process", "/",
                        "com.mobileuse.vnext.shizuku.ShizukuU2Main");
                builder.environment().put("CLASSPATH", appApkPath + ":" + u2Jar);
                builder.redirectErrorStream(false);
                process = builder.start();
            } catch (IOException e) {
                return RESULT_REJECTED;
            }

            OutputStream stdin = null;
            try {
                stdin = process.getOutputStream();
                if (stdin == null) {
                    destroyProcess(process);
                    return RESULT_UNKNOWN;
                }
                stdin.write((bearer + "\n").getBytes(StandardCharsets.US_ASCII));
                stdin.flush();
            } catch (IOException e) {
                destroyProcess(process);
                return RESULT_UNKNOWN;
            } catch (RuntimeException e) {
                destroyProcess(process);
                return RESULT_UNKNOWN;
            }

            String receipt;
            try {
                receipt = readBoundedLine(process.getInputStream(), MAX_PORT_LINE, timeoutMs);
            } catch (LineTooLongException e) {
                destroyProcess(process);
                return RESULT_OVERFLOW;
            } catch (IOException e) {
                destroyProcess(process);
                return RESULT_UNKNOWN;
            }
            if (receipt == null) {
                destroyProcess(process);
                return RESULT_UNKNOWN;
            }
            int port = parsePortReceipt(receipt);
            if (port < 1) {
                destroyProcess(process);
                return RESULT_UNKNOWN;
            }

            U2Runtime runtime = new U2Runtime(process, stdin, port, bearer);
            runtime.startDrains();
            u2Runtime = runtime;
            return port;
        }
    }

    @Override
    public int u2Port() {
        if (!isAppCaller()) {
            return 0;
        }
        synchronized (u2Lock) {
            if (u2Runtime == null || u2Runtime.exited || !u2Runtime.process.isAlive()) {
                return 0;
            }
            return u2Runtime.port;
        }
    }

    @Override
    public boolean stopU2() {
        if (!isAppCaller()) {
            return false;
        }
        return stopHeldU2();
    }

    @Override
    public int checkForceStopPermission(int targetUserId) {
        if (!isAppCaller()) {
            return RESULT_REJECTED;
        }
        if (targetUserId < 0 || targetUserId > ShizukuServiceRules.MAX_USER_ID) {
            return RESULT_REJECTED;
        }
        int selfUid = Process.myUid();
        int selfUserId = selfUid / 100000;
        long identity = Binder.clearCallingIdentity();
        try {
            try {
                Class<?> smClass = Class.forName("android.os.ServiceManager");
                Method getService = smClass.getMethod("getService", String.class);
                IBinder binder = (IBinder) getService.invoke(null, "package");
                if (binder == null) {
                    return RESULT_UNKNOWN;
                }
                Class<?> stubClass = Class.forName("android.content.pm.IPackageManager$Stub");
                Method asInterface = stubClass.getMethod("asInterface", IBinder.class);
                Object pm = asInterface.invoke(null, binder);
                if (pm == null) {
                    return RESULT_UNKNOWN;
                }
                Method checkUidPermission = pm.getClass().getMethod(
                        "checkUidPermission", String.class, int.class);
                int forceStop = ((Integer) checkUidPermission.invoke(
                        pm, "android.permission.FORCE_STOP_PACKAGES", selfUid)).intValue();
                if (forceStop != PackageManager.PERMISSION_GRANTED) {
                    return 1;
                }
                if (targetUserId != selfUserId) {
                    int acrossFull = ((Integer) checkUidPermission.invoke(
                            pm, "android.permission.INTERACT_ACROSS_USERS_FULL", selfUid))
                            .intValue();
                    if (acrossFull != PackageManager.PERMISSION_GRANTED) {
                        int across = ((Integer) checkUidPermission.invoke(
                                pm, "android.permission.INTERACT_ACROSS_USERS", selfUid))
                                .intValue();
                        if (across != PackageManager.PERMISSION_GRANTED) {
                            return 1;
                        }
                    }
                }
                return 0;
            } catch (InvocationTargetException e) {
                Throwable cause = e.getCause();
                if (!(cause instanceof SecurityException)
                        && !(cause instanceof ReflectiveOperationException)) {
                    return RESULT_UNKNOWN;
                }
            } catch (SecurityException e) {
                // Fall back to Context.checkPermission below only when reflection is blocked.
            } catch (ReflectiveOperationException e) {
                // Fall back to Context.checkPermission below only when reflection is blocked.
            } catch (RuntimeException e) {
                return RESULT_UNKNOWN;
            }

            try {
                int selfPid = Process.myPid();
                if (appContext.checkPermission("android.permission.FORCE_STOP_PACKAGES",
                        selfPid, selfUid) != PackageManager.PERMISSION_GRANTED) {
                    return 1;
                }
                if (targetUserId != selfUserId) {
                    if (appContext.checkPermission("android.permission.INTERACT_ACROSS_USERS_FULL",
                            selfPid, selfUid) != PackageManager.PERMISSION_GRANTED
                            && appContext.checkPermission(
                                    "android.permission.INTERACT_ACROSS_USERS",
                                    selfPid, selfUid) != PackageManager.PERMISSION_GRANTED) {
                        return 1;
                    }
                }
                return 0;
            } catch (RuntimeException e) {
                return RESULT_UNKNOWN;
            }
        } finally {
            Binder.restoreCallingIdentity(identity);
        }
    }

    @Override
    public boolean pushArtifact(String target, ParcelFileDescriptor input, int size) {
        if (!isAppCaller()) {
            closeQuietly(input);
            return false;
        }
        if (input == null || !ShizukuServiceRules.isValidArtifactTarget(target)
                || !ShizukuServiceRules.isValidArtifactSize(target, size)) {
            closeQuietly(input);
            return false;
        }
        if ("applist_dex".equals(target)) {
            return installArtifactFromPfd(input, new File(u2Directory), 0700,
                    appListDex, u2Directory + "/.applist.dex.tmp.",
                    APPLIST_DEX_BYTES, APPLIST_DEX_SHA256, 0644);
        }
        if (!ensurePlainDirectory(new File(shellRoot), 0755)) {
            closeQuietly(input);
            return false;
        }
        return installArtifactFromPfd(input, null, 0,
                shellRunner, shellRunnerTmpPrefix,
                size, null, 0755);
    }

    @Override
    public int shellPrepare(String runId, ParcelFileDescriptor input, int size) {
        if (!isAppCaller()) {
            closeQuietly(input);
            return RESULT_REJECTED;
        }
        if (input == null || !ShizukuServiceRules.isLowerUuid(runId)
                || !ShizukuServiceRules.isValidShellCommandSize(size)) {
            closeQuietly(input);
            return RESULT_REJECTED;
        }
        return prepareShellCommand(runId, input, size);
    }

    @Override
    public int shellAction(String op, String arg, int timeoutMs, ParcelFileDescriptor stdout,
            ParcelFileDescriptor stderr) {
        if (!isAppCaller()) {
            closeQuietly(stdout);
            closeQuietly(stderr);
            return RESULT_REJECTED;
        }
        if (op == null || arg == null || stdout == null || stderr == null
                || timeoutMs < 1 || timeoutMs > MAX_RUN_TIMEOUT_MS) {
            closeQuietly(stdout);
            closeQuietly(stderr);
            return RESULT_REJECTED;
        }
        ParcelFileDescriptor.AutoCloseOutputStream stdoutStream = null;
        ParcelFileDescriptor.AutoCloseOutputStream stderrStream = null;
        try {
            try {
                stdoutStream = new ParcelFileDescriptor.AutoCloseOutputStream(stdout);
            } catch (RuntimeException e) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            try {
                stderrStream = new ParcelFileDescriptor.AutoCloseOutputStream(stderr);
            } catch (RuntimeException e) {
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }

            if ("start".equals(op)) {
                return handleShellStart(arg);
            }
            if ("inspect".equals(op)) {
                return handleShellInspect(arg, stdoutStream);
            }
            if ("read_output".equals(op)) {
                return handleShellReadOutput(arg, stdoutStream);
            }
            if ("check".equals(op)) {
                return handleShellCheck(arg, stdoutStream);
            }
            if ("signal".equals(op)) {
                return handleShellSignal(arg);
            }
            if ("remove".equals(op)) {
                return handleShellRemove(arg);
            }
            return RESULT_REJECTED;
        } finally {
            closeQuietly(stdoutStream);
            closeQuietly(stderrStream);
        }
    }

    // ------------------------------------------------------------- gestures

    @Override
    public int gestureCapability() {
        if (!isAppCaller()) {
            return 0;
        }
        return GestureInjector.resolve() ? 1 : 0;
    }

    @Override
    public int gesture(String request, int timeoutMs, ParcelFileDescriptor cancel) {
        if (!isAppCaller()) {
            closeQuietly(cancel);
            return RESULT_REJECTED;
        }
        if (request == null || cancel == null || timeoutMs < 1
                || timeoutMs > MAX_GESTURE_TIMEOUT_MS) {
            closeQuietly(cancel);
            return RESULT_REJECTED;
        }
        // The user service runs as shell or root. Device calls must be checked
        // with that identity; the app's receiving UID is passed explicitly to
        // the injector as its target gate.
        long identity = Binder.clearCallingIdentity();
        try {
            return runGesture(request, timeoutMs, cancel);
        } catch (Throwable error) {
            // No exception text leaves this method. Failures raised before the
            // session starts provably dispatched nothing.
            return RESULT_REJECTED;
        } finally {
            Binder.restoreCallingIdentity(identity);
        }
    }

    private int runGesture(String request, int timeoutMs, ParcelFileDescriptor cancel) {
        ShizukuGestureRequest parsed = ShizukuGestureRequest.parse(request);
        if (parsed == null) {
            closeQuietly(cancel);
            return RESULT_REJECTED;
        }
        long now = SystemClock.elapsedRealtime();
        if (parsed.deadlineMs <= now || !GestureInjector.resolve()) {
            closeQuietly(cancel);
            return RESULT_REJECTED;
        }
        U2Snapshot u2 = liveU2();
        if (u2 == null) {
            closeQuietly(cancel);
            return RESULT_REJECTED;
        }
        long deadline = Math.min(parsed.deadlineMs, now + timeoutMs);
        if (deadline <= now) {
            closeQuietly(cancel);
            return RESULT_REJECTED;
        }
        GestureSession session;
        try {
            session = new GestureSession(parsed, u2, deadline,
                    ViewConfiguration.getDoubleTapTimeout());
        } catch (Throwable error) {
            closeQuietly(cancel);
            return RESULT_REJECTED;
        }
        CancelSignal signal = new CancelSignal(cancel);
        try {
            signal.start();
            return session.run(signal);
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
            return session.failureResult();
        } catch (Throwable error) {
            return session.failureResult();
        } finally {
            signal.close();
        }
    }

    private U2Snapshot liveU2() {
        synchronized (u2Lock) {
            if (u2Runtime == null || u2Runtime.exited || !u2Runtime.process.isAlive()) {
                return null;
            }
            return new U2Snapshot(u2Runtime.bearer, u2Runtime.port);
        }
    }

    private static final class U2Snapshot {
        final String bearer;
        final int port;

        U2Snapshot(String bearer, int port) {
            this.bearer = bearer;
            this.port = port;
        }
    }

    /**
     * One daemon observer for this round's cancel pipe. Readiness, a closed
     * peer or a polling error marks the round cancelled. The pipe is never
     * consumed, so the final event gate can observe the same readiness with a
     * zero-timeout poll instead of relying on this thread's cached flag.
     */
    private static final class CancelSignal implements Runnable {
        private static final int POLL_SLICE_MS = 250;
        private final ParcelFileDescriptor readSide;
        private final FileDescriptor fd;
        private volatile boolean cancelled;
        private volatile boolean closed;

        CancelSignal(ParcelFileDescriptor readSide) {
            this.readSide = readSide;
            this.fd = readSide.getFileDescriptor();
        }

        void start() {
            Thread thread = new Thread(this, "mu04-gesture-cancel");
            thread.setDaemon(true);
            thread.start();
        }

        @Override
        public void run() {
            StructPollfd pollfd = new StructPollfd();
            pollfd.fd = fd;
            pollfd.events = (short) OsConstants.POLLIN;
            while (!closed) {
                try {
                    int ready = Os.poll(new StructPollfd[] {pollfd}, POLL_SLICE_MS);
                    if (ready != 0) {
                        cancelled = true;
                        return;
                    }
                } catch (Throwable error) {
                    cancelled = true;
                    return;
                }
            }
        }

        boolean cancelled() {
            return cancelled;
        }

        /**
         * Zero-timeout observation at the final attempt boundary. Readiness or
         * any poll failure is treated as cancellation.
         */
        boolean pollCancelled() {
            if (cancelled) {
                return true;
            }
            StructPollfd pollfd = new StructPollfd();
            pollfd.fd = fd;
            pollfd.events = (short) OsConstants.POLLIN;
            try {
                return Os.poll(new StructPollfd[] {pollfd}, 0) != 0;
            } catch (Throwable error) {
                return true;
            }
        }

        void close() {
            closed = true;
            closeQuietly(readSide);
        }
    }

    /**
     * One managed gesture. The first DOWN is the only event without a timing
     * window; every later event waits for its plan, checks display identity,
     * the absolute deadline and the cancellation flag, and only then registers
     * the attempt. Window checks run before both DOWN events and POINTER_DOWN.
     */
    private static final class GestureSession {
        private final ShizukuGestureRequest request;
        private final U2Snapshot u2;
        private final long deadlineElapsedMs;
        private final int deviceDoubleTapTimeoutMs;
        private boolean attempted;
        private CancelSignal activeCancel;
        private long currentMaxUptime = Long.MAX_VALUE;

        GestureSession(ShizukuGestureRequest request, U2Snapshot u2, long deadlineElapsedMs,
                int deviceDoubleTapTimeoutMs) {
            this.request = request;
            this.u2 = u2;
            this.deadlineElapsedMs = deadlineElapsedMs;
            this.deviceDoubleTapTimeoutMs = deviceDoubleTapTimeoutMs;
        }

        int run(CancelSignal cancel) throws InterruptedException {
            if (request.isDoubleTap()) {
                return runDoubleTap(cancel);
            }
            if (request.isPinch()) {
                return runPinch(cancel);
            }
            return RESULT_REJECTED;
        }

        int failureResult() {
            return attempted ? RESULT_UNKNOWN : RESULT_REJECTED;
        }

        private int runDoubleTap(CancelSignal cancel) throws InterruptedException {
            activeCancel = cancel;
            if (!alive(cancel) || !displayMatches()) {
                return failureResult();
            }
            if (!windowMatches(new int[][] {{request.x, request.y}}, cancel, Long.MAX_VALUE)
                    || !alive(cancel) || !displayMatches() || !alive(cancel)) {
                return failureResult();
            }
            long firstDown = SystemClock.uptimeMillis();
            if (!emit(MotionEvent.ACTION_DOWN, firstDown, firstDown, 1,
                    fingers(1), singlePoint(request.x, request.y, true))) {
                return failureResult();
            }

            long holdEnd = firstDown + ShizukuGestureRules.DOUBLE_TAP_HOLD_MAX_MS;
            if (!eventReady(firstDown + ShizukuGestureRules.DOUBLE_TAP_HOLD_PLAN_MS,
                    holdEnd, cancel)) {
                return failureResult();
            }
            long firstUp = SystemClock.uptimeMillis();
            if (!ShizukuGestureRules.validDoubleTapHold(firstUp - firstDown)
                    || firstUp > holdEnd) {
                return failureResult();
            }
            if (!emit(MotionEvent.ACTION_UP, firstDown, firstUp, 1,
                    fingers(1), singlePoint(request.x, request.y, false))) {
                return failureResult();
            }

            long gapTarget = firstUp + ShizukuGestureRules.DOUBLE_TAP_GAP_PLAN_MS;
            long gapMax = Math.min(firstUp + ShizukuGestureRules.DOUBLE_TAP_GAP_MAX_MS,
                    firstDown + (long) deviceDoubleTapTimeoutMs - 1L);
            long spanMax = firstDown + ShizukuGestureRules.DOUBLE_TAP_MAX_SPAN_MS
                    - ShizukuGestureRules.DOUBLE_TAP_HOLD_PLAN_MS;
            gapMax = Math.min(gapMax, spanMax);
            if (gapMax < gapTarget) {
                return failureResult();
            }
            // The second window check runs while the planned inter-tap gap
            // elapses, so local loopback latency never eats the gap window.
            WindowCheck secondWindow = new WindowCheck(
                    new int[][] {{request.x, request.y}}, gapMax, cancel);
            secondWindow.start();
            if (!eventReady(gapTarget, gapMax, cancel)) {
                return failureResult();
            }
            long secondDown = SystemClock.uptimeMillis();
            if (!ShizukuGestureRules.validDoubleTapGap(secondDown - firstUp)
                    || secondDown > gapMax
                    || !ShizukuGestureRules.secondDownWithinTimeout(firstDown, secondDown,
                            deviceDoubleTapTimeoutMs)) {
                return failureResult();
            }
            if (!secondWindow.await(gapMax)
                    || !alive(cancel) || !displayMatches() || !alive(cancel)) {
                return failureResult();
            }
            long secondDownAt = SystemClock.uptimeMillis();
            if (secondDownAt > gapMax
                    || !ShizukuGestureRules.validDoubleTapGap(secondDownAt - firstUp)
                    || !ShizukuGestureRules.secondDownWithinTimeout(firstDown, secondDownAt,
                            deviceDoubleTapTimeoutMs)) {
                return failureResult();
            }
            if (!emit(MotionEvent.ACTION_DOWN, secondDownAt, secondDownAt, 1,
                    fingers(1), singlePoint(request.x, request.y, true))) {
                return failureResult();
            }

            long secondHoldEnd = Math.min(secondDownAt
                            + ShizukuGestureRules.DOUBLE_TAP_HOLD_MAX_MS,
                    firstDown + ShizukuGestureRules.DOUBLE_TAP_MAX_SPAN_MS);
            if (!eventReady(secondDownAt + ShizukuGestureRules.DOUBLE_TAP_HOLD_PLAN_MS,
                    secondHoldEnd, cancel)) {
                return failureResult();
            }
            long secondUp = SystemClock.uptimeMillis();
            if (!ShizukuGestureRules.validDoubleTapHold(secondUp - secondDownAt)
                    || secondUp > secondHoldEnd
                    || !ShizukuGestureRules.validDoubleTapSpan(secondUp - firstDown)) {
                return failureResult();
            }
            if (!emit(MotionEvent.ACTION_UP, secondDownAt, secondUp, 1,
                    fingers(1), singlePoint(request.x, request.y, false))) {
                return failureResult();
            }
            if (!completionAllowed()) {
                // The final injection crossed STOP or the absolute deadline:
                // the physical sequence is complete but not timely-proven.
                return failureResult();
            }
            return RESULT_COMPLETED;
        }

        private int runPinch(CancelSignal cancel) throws InterruptedException {
            activeCancel = cancel;
            int near = request.near;
            int far = request.far;
            if (!ShizukuGestureRules.isPlannedNear(request.displayWidth,
                            request.displayHeight, near)
                    || !ShizukuGestureRules.isPlannedFar(near, far)) {
                return RESULT_REJECTED;
            }
            ShizukuGestureRules.PinchPlan plan = ShizukuGestureRules.pinchPlan(
                    request.x, request.y, near, far, request.direction, request.axis);
            if (plan == null || !ShizukuGestureRules.pointsWithinDisplay(plan,
                    request.displayWidth, request.displayHeight)) {
                return RESULT_REJECTED;
            }
            int[][] steps = ShizukuGestureRules.pinchSteps(plan);
            if (steps == null || steps.length != ShizukuGestureRules.PINCH_MOVE_COUNT) {
                return RESULT_REJECTED;
            }

            if (!alive(cancel) || !displayMatches()
                    || !windowMatches(new int[][] {
                            {plan.firstStartX, plan.firstStartY}}, cancel, Long.MAX_VALUE)
                    || !alive(cancel) || !displayMatches() || !alive(cancel)) {
                return failureResult();
            }
            long firstDown = SystemClock.uptimeMillis();
            if (!emit(MotionEvent.ACTION_DOWN, firstDown, firstDown, 1,
                    fingers(1), singlePoint(plan.firstStartX, plan.firstStartY, true))) {
                return failureResult();
            }

            long pointerDownTarget = firstDown
                    + ShizukuGestureRules.PINCH_POINTER_DOWN_PLAN_MS;
            long pointerDownMax = firstDown
                    + ShizukuGestureRules.PINCH_POINTER_DOWN_MAX_MS;
            // The two-point window check starts immediately after the first
            // DOWN and runs during the planned 20 ms wait, keeping the
            // 40 ms pointer-down budget available for the injection itself.
            WindowCheck pointerWindow = new WindowCheck(
                    new int[][] {
                            {plan.firstStartX, plan.firstStartY},
                            {plan.secondStartX, plan.secondStartY}},
                    pointerDownMax, cancel);
            pointerWindow.start();
            if (!eventReady(pointerDownTarget, pointerDownMax, cancel)
                    || !pointerWindow.await(pointerDownMax)
                    || !alive(cancel) || !displayMatches() || !alive(cancel)) {
                return failureResult();
            }
            long pointerDown = SystemClock.uptimeMillis();
            if (pointerDown > pointerDownMax
                    || !ShizukuGestureRules.validPinchPointerDownDelay(
                            pointerDown - firstDown)) {
                return failureResult();
            }
            if (!emit(pointerAction(MotionEvent.ACTION_POINTER_DOWN), firstDown, pointerDown, 2,
                    fingers(2),
                    twoPoints(plan.firstStartX, plan.firstStartY,
                            plan.secondStartX, plan.secondStartY, true))) {
                return failureResult();
            }

            for (int step = 0; step < steps.length; step++) {
                long target = pointerDown
                        + (long) ShizukuGestureRules.PINCH_MOVE_PLAN_MS * (step + 1);
                long max = target + ShizukuGestureRules.PINCH_MOVE_MAX_LATE_MS;
                if (!eventReady(target, max, cancel)) {
                    return failureResult();
                }
                long moveTime = SystemClock.uptimeMillis();
                if (moveTime > max
                        || !ShizukuGestureRules.validPinchMoveLateness(moveTime - target)) {
                    return failureResult();
                }
                if (!emit(MotionEvent.ACTION_MOVE, firstDown, moveTime, 2,
                        fingers(2),
                        twoPoints(steps[step][0], steps[step][1],
                                steps[step][2], steps[step][3], true))) {
                    return failureResult();
                }
            }

            long liftTarget = pointerDown + ShizukuGestureRules.PINCH_LIFT_PLAN_MS;
            long liftMax = pointerDown + ShizukuGestureRules.PINCH_LIFT_MAX_MS;
            if (!eventReady(liftTarget, liftMax, cancel)) {
                return failureResult();
            }
            long pointerUp = SystemClock.uptimeMillis();
            if (pointerUp > liftMax
                    || !ShizukuGestureRules.validPinchLiftSpan(pointerUp - pointerDown)) {
                return failureResult();
            }
            if (!emit(pointerAction(MotionEvent.ACTION_POINTER_UP), firstDown, pointerUp, 2,
                    fingers(2),
                    twoPoints(plan.firstEndX, plan.firstEndY,
                            plan.secondEndX, plan.secondEndY, true))) {
                return failureResult();
            }

            if (!alive(cancel) || !displayMatches() || !alive(cancel)) {
                return failureResult();
            }
            long upTime = SystemClock.uptimeMillis();
            if (upTime > liftMax
                    || !ShizukuGestureRules.validPinchLiftSpan(upTime - pointerDown)) {
                return failureResult();
            }
            if (!emit(MotionEvent.ACTION_UP, firstDown, upTime, 1,
                    fingers(1), singlePoint(plan.firstEndX, plan.firstEndY, false))) {
                return failureResult();
            }
            if (!completionAllowed()) {
                return failureResult();
            }
            return RESULT_COMPLETED;
        }

        /** Waits for one planned window, then checks cancellation and display. */
        private boolean eventReady(long targetUptime, long maxUptime, CancelSignal cancel)
                throws InterruptedException {
            while (true) {
                if (!alive(cancel)) {
                    return false;
                }
                long now = SystemClock.uptimeMillis();
                if (now >= targetUptime) {
                    break;
                }
                long sleep = Math.min(2L, targetUptime - now);
                Thread.sleep(Math.max(1L, sleep));
            }
            if (SystemClock.uptimeMillis() > maxUptime || !alive(cancel)) {
                return false;
            }
            if (!displayMatches()) {
                return false;
            }
            // The final gate re-observes the cancel pipe and re-checks this
            // window immediately before the injector call.
            currentMaxUptime = maxUptime;
            return alive(cancel);
        }

        private boolean alive(CancelSignal cancel) {
            return !cancel.cancelled()
                    && SystemClock.elapsedRealtime() < deadlineElapsedMs;
        }

        /**
         * Final completion gate: re-observe the cancel pipe with a zero
         * timeout and re-check the absolute deadline after the last injection
         * returned.
         */
        private boolean completionAllowed() {
            CancelSignal cancel = activeCancel;
            return cancel != null && !cancel.pollCancelled()
                    && SystemClock.elapsedRealtime() < deadlineElapsedMs;
        }

        private boolean displayMatches() {
            return DisplayIdentity.matches(request);
        }

        /**
         * One window short query running on its own daemon thread. The caller
         * starts it before a planned wait and joins it at the event boundary,
         * so the loopback query does not consume the event's timing window.
         */
        private final class WindowCheck implements Runnable {
            private final int[][] points;
            private final long maxUptime;
            private final CancelSignal cancel;
            private final Thread thread;
            private volatile boolean result;

            WindowCheck(int[][] points, long maxUptime, CancelSignal cancel) {
                this.points = points;
                this.maxUptime = maxUptime;
                this.cancel = cancel;
                this.thread = new Thread(this, "mu04-gesture-window");
                this.thread.setDaemon(true);
            }

            void start() {
                thread.start();
            }

            boolean await(long untilUptime) throws InterruptedException {
                while (thread.isAlive()) {
                    if (cancel.cancelled() || SystemClock.elapsedRealtime() >= deadlineElapsedMs
                            || SystemClock.uptimeMillis() >= untilUptime) {
                        return false;
                    }
                    thread.join(2L);
                }
                return result && !cancel.cancelled()
                        && SystemClock.elapsedRealtime() < deadlineElapsedMs
                        && SystemClock.uptimeMillis() <= maxUptime;
            }

            @Override
            public void run() {
                result = windowMatches(points, cancel, maxUptime);
            }
        }

        private boolean windowMatches(int[][] points, CancelSignal cancel, long maxUptime) {
            if (!alive(cancel)) {
                return false;
            }
            long remaining = deadlineElapsedMs - SystemClock.elapsedRealtime();
            if (remaining <= 0L) {
                return false;
            }
            int timeout = (int) Math.min(remaining, 500L);
            boolean matches = ShizukuGestureWindowQuery.matches(u2.bearer, u2.port,
                    request.displayId, Math.max(1, timeout), request.windowId,
                    request.windowType, request.windowPackage, request.windowBounds,
                    request.windowTouchable, points);
            if (!alive(cancel)) {
                return false;
            }
            return matches && SystemClock.uptimeMillis() <= maxUptime;
        }

        /** Registers the attempt immediately before the injector call. */
        private boolean emit(int action, long downTime, long eventTime, int pointerCount,
                MotionEvent.PointerProperties[] properties, MotionEvent.PointerCoords[] coords) {
            MotionEvent event = null;
            try {
                event = MotionEvent.obtain(downTime, eventTime, action, pointerCount,
                        properties, coords, 0, 0, 1.0f, 1.0f, 0, 0,
                        InputDevice.SOURCE_TOUCHSCREEN, 0);
                if (event == null) {
                    return false;
                }
                // The last gate re-observes the cancel pipe with a zero
                // timeout, re-checks the absolute deadline and this event's
                // timing window, then registers the attempt.
                if (activeCancel == null || activeCancel.pollCancelled()
                        || SystemClock.elapsedRealtime() >= deadlineElapsedMs
                        || SystemClock.uptimeMillis() > currentMaxUptime) {
                    return false;
                }
                // Registered at the real system-call boundary: a local build
                // failure above is a proven zero dispatch.
                attempted = true;
                return GestureInjector.inject(event, request.displayId, request.uid);
            } catch (Throwable error) {
                return false;
            } finally {
                if (event != null) {
                    event.recycle();
                }
            }
        }

        private static MotionEvent.PointerProperties[] fingers(int pointerCount) {
            MotionEvent.PointerProperties[] properties =
                    new MotionEvent.PointerProperties[pointerCount];
            properties[0] = finger(0);
            if (pointerCount == 2) {
                properties[1] = finger(GESTURE_POINTER_INDEX);
            }
            return properties;
        }

        private static MotionEvent.PointerProperties finger(int id) {
            MotionEvent.PointerProperties properties = new MotionEvent.PointerProperties();
            properties.id = id;
            properties.toolType = MotionEvent.TOOL_TYPE_FINGER;
            return properties;
        }

        private static MotionEvent.PointerCoords[] singlePoint(int x, int y, boolean down) {
            MotionEvent.PointerCoords[] coords = new MotionEvent.PointerCoords[1];
            coords[0] = point(x, y, down);
            return coords;
        }

        private static MotionEvent.PointerCoords[] twoPoints(int firstX, int firstY,
                int secondX, int secondY, boolean down) {
            MotionEvent.PointerCoords[] coords = new MotionEvent.PointerCoords[2];
            coords[0] = point(firstX, firstY, down);
            coords[1] = point(secondX, secondY, down);
            return coords;
        }

        private static MotionEvent.PointerCoords point(int x, int y, boolean down) {
            MotionEvent.PointerCoords coords = new MotionEvent.PointerCoords();
            coords.x = x;
            coords.y = y;
            coords.pressure = down ? 1.0f : 0.0f;
            coords.size = 1.0f;
            return coords;
        }

        private static int pointerAction(int action) {
            return action | (GESTURE_POINTER_INDEX << MotionEvent.ACTION_POINTER_INDEX_SHIFT);
        }
    }

    /** Reflective three-argument InputManagerGlobal injector and display setter. */
    private static final class GestureInjector {
        private static volatile boolean resolved;
        private static volatile Method injectMethod;
        private static volatile Method setDisplayIdMethod;
        private static volatile Object inputManager;

        private GestureInjector() {
        }

        static boolean resolve() {
            if (resolved) {
                return injectMethod != null && setDisplayIdMethod != null && inputManager != null;
            }
            synchronized (GestureInjector.class) {
                if (resolved) {
                    return injectMethod != null && setDisplayIdMethod != null
                            && inputManager != null;
                }
                resolved = true;
                try {
                    Class<?> globalClass = Class.forName("android.hardware.input.InputManagerGlobal");
                    Object manager = globalClass.getMethod("getInstance").invoke(null);
                    Method inject = globalClass.getMethod("injectInputEvent",
                            InputEvent.class, int.class, int.class);
                    Method setDisplay = MotionEvent.class.getMethod("setDisplayId", int.class);
                    if (manager == null) {
                        return false;
                    }
                    inputManager = manager;
                    injectMethod = inject;
                    setDisplayIdMethod = setDisplay;
                    return true;
                } catch (Throwable error) {
                    return false;
                }
            }
        }

        static boolean inject(MotionEvent event, int displayId, int targetUid) {
            if (!resolve()) {
                return false;
            }
            try {
                setDisplayIdMethod.invoke(event, displayId);
                Object accepted = injectMethod.invoke(inputManager, event,
                        INJECT_MODE_WAIT_FOR_RESULT, targetUid);
                return accepted instanceof Boolean && ((Boolean) accepted).booleanValue();
            } catch (Throwable error) {
                return false;
            }
        }
    }

    /** Reflective IDisplayManager.getDisplayInfo identity reader. */
    private static final class DisplayIdentity {
        private static volatile boolean resolved;
        private static volatile Method getDisplayInfoMethod;
        private static volatile Object displayManager;
        private static volatile java.lang.reflect.Field displayIdField;
        private static volatile java.lang.reflect.Field uniqueIdField;
        private static volatile java.lang.reflect.Field nameField;
        private static volatile java.lang.reflect.Field logicalWidthField;
        private static volatile java.lang.reflect.Field logicalHeightField;
        private static volatile java.lang.reflect.Field rotationField;

        private DisplayIdentity() {
        }

        static boolean matches(ShizukuGestureRequest request) {
            if (!resolve()) {
                return false;
            }
            try {
                Object info = getDisplayInfoMethod.invoke(displayManager, request.displayId);
                if (info == null) {
                    return false;
                }
                int actualId = ((Integer) displayIdField.get(info)).intValue();
                String uniqueId = (String) uniqueIdField.get(info);
                String name = (String) nameField.get(info);
                int width = ((Integer) logicalWidthField.get(info)).intValue();
                int height = ((Integer) logicalHeightField.get(info)).intValue();
                int rotation = ((Integer) rotationField.get(info)).intValue();
                return actualId == request.displayId
                        && request.displayUniqueId.equals(uniqueId)
                        && request.displayName.equals(name)
                        && width == request.displayWidth
                        && height == request.displayHeight
                        && rotation == request.displayRotation;
            } catch (Throwable error) {
                return false;
            }
        }

        private static boolean resolve() {
            if (resolved) {
                return getDisplayInfoMethod != null && displayManager != null;
            }
            synchronized (DisplayIdentity.class) {
                if (resolved) {
                    return getDisplayInfoMethod != null && displayManager != null;
                }
                resolved = true;
                try {
                    Class<?> serviceManager = Class.forName("android.os.ServiceManager");
                    IBinder binder = (IBinder) serviceManager.getMethod(
                            "getService", String.class).invoke(null, "display");
                    if (binder == null) {
                        return false;
                    }
                    Class<?> stub = Class.forName("android.hardware.display.IDisplayManager$Stub");
                    Object manager = stub.getMethod("asInterface", IBinder.class)
                            .invoke(null, binder);
                    if (manager == null) {
                        return false;
                    }
                    Class<?> managerInterface = Class.forName(
                            "android.hardware.display.IDisplayManager");
                    Method getInfo = managerInterface.getMethod("getDisplayInfo", int.class);
                    Class<?> infoClass = Class.forName("android.view.DisplayInfo");
                    java.lang.reflect.Field id = infoClass.getField("displayId");
                    java.lang.reflect.Field unique = infoClass.getField("uniqueId");
                    java.lang.reflect.Field displayName = infoClass.getField("name");
                    java.lang.reflect.Field width = infoClass.getField("logicalWidth");
                    java.lang.reflect.Field height = infoClass.getField("logicalHeight");
                    java.lang.reflect.Field rotation = infoClass.getField("rotation");
                    displayManager = manager;
                    getDisplayInfoMethod = getInfo;
                    displayIdField = id;
                    uniqueIdField = unique;
                    nameField = displayName;
                    logicalWidthField = width;
                    logicalHeightField = height;
                    rotationField = rotation;
                    return true;
                } catch (Throwable error) {
                    return false;
                }
            }
        }
    }

    // ------------------------------------------------------------------ callers

    private boolean isAppCaller() {
        return appUid > 0 && Binder.getCallingUid() == appUid;
    }

    private boolean isShizukuServerCaller() {
        int callerUid = Binder.getCallingUid();
        int selfUid = Process.myUid();
        if (callerUid != Process.SHELL_UID && callerUid != Process.ROOT_UID) {
            return false;
        }
        if (selfUid != Process.SHELL_UID && selfUid != Process.ROOT_UID) {
            return false;
        }
        return callerUid == selfUid && Binder.getCallingPid() != Process.myPid();
    }

    // -------------------------------------------------------------- run surface

    private static String[] parseScreenshot(String arg) {
        // Uncompressed raw frame (no -p): the Go side validates the RGBA
        // header, pixel format and exact payload length.
        return ShizukuServiceRules.parseScreenshotArgv(arg);
    }

    private static String[] parseProbe(String arg) {
        if ("0".equals(arg) || "7".equals(arg)) {
            return argv("/system/bin/sh", "-c", "exit " + arg);
        }
        return null;
    }

    private static String[] argv(String... values) {
        return values;
    }

    private int runAppList(int timeoutMs, ParcelFileDescriptor stdout,
            ParcelFileDescriptor stderr) {
        if (!isPinnedFileReady(appListDex, APPLIST_DEX_BYTES, APPLIST_DEX_SHA256, 0022)) {
            closeQuietly(stdout);
            closeQuietly(stderr);
            return RESULT_REJECTED;
        }
        ProcessBuilder builder = new ProcessBuilder(
                "/system/bin/app_process", "/system/bin",
                ShizukuServiceRules.APPLIST_MAIN_CLASS);
        builder.environment().put("CLASSPATH", appListDex);
        builder.redirectError(new File("/dev/null"));
        return runProcess(builder, timeoutMs, stdout, stderr, STDOUT_LIMIT, STDERR_LIMIT, true,
                RESULT_UNKNOWN);
    }

    private int runProcStat(int[] pids, ParcelFileDescriptor stdout,
            ParcelFileDescriptor stderr) {
        ParcelFileDescriptor.AutoCloseOutputStream stdoutStream = null;
        ParcelFileDescriptor.AutoCloseOutputStream stderrStream = null;
        try {
            try {
                stdoutStream = new ParcelFileDescriptor.AutoCloseOutputStream(stdout);
            } catch (RuntimeException e) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            try {
                stderrStream = new ParcelFileDescriptor.AutoCloseOutputStream(stderr);
            } catch (RuntimeException e) {
                closeQuietly(stdoutStream);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            StringBuilder out = new StringBuilder(pids.length * 160);
            for (int pid : pids) {
                String statLine = readSingleLineProcFile("/proc/" + pid + "/stat");
                out.append("stat ").append(pid).append(' ');
                if (statLine != null) {
                    out.append(statLine);
                } else {
                    out.append('-');
                }
                out.append('\n');
            }
            byte[] payload = out.toString().getBytes(StandardCharsets.UTF_8);
            if (payload.length > STDOUT_LIMIT) {
                return RESULT_OVERFLOW;
            }
            stdoutStream.write(payload);
            stdoutStream.flush();
            return 0;
        } catch (IOException e) {
            return RESULT_UNKNOWN;
        } finally {
            closeQuietly(stdoutStream);
            closeQuietly(stderrStream);
        }
    }

    // ---------------------------------------------------------- direct binder dump

    private int tryRunBinderDump(ShizukuServiceRules.BinderDumpSpec spec, long deadline,
            ParcelFileDescriptor stdoutPfd, ParcelFileDescriptor stderrPfd) {
        IBinder binder = resolveSystemService(spec.serviceName);
        if (binder == null) {
            return FALLBACK_TO_PROCESS;
        }
        ParcelFileDescriptor[] pipe;
        try {
            pipe = ParcelFileDescriptor.createPipe();
        } catch (IOException e) {
            return FALLBACK_TO_PROCESS;
        }

        boolean keepExternalPfds = false;
        try {
            CountDownLatch wakeLatch = new CountDownLatch(1);
            ByteCountingDrain drain = new ByteCountingDrain(
                    pipe[0].getFileDescriptor(), stdoutPfd.getFileDescriptor(),
                    STDOUT_LIMIT, wakeLatch);
            try {
                IO_POOL.execute(drain);
            } catch (RejectedExecutionException e) {
                closeQuietly(pipe[1]);
                return RESULT_UNKNOWN;
            }

            BinderDumpTask dumpTask = new BinderDumpTask(binder, pipe[1], spec.args(), wakeLatch);
            try {
                BINDER_DUMP_POOL.execute(dumpTask);
            } catch (RejectedExecutionException e) {
                closeQuietly(pipe[1]);
                closeQuietly(pipe[0]);
                drain.awaitDone(500L);
                keepExternalPfds = true;
                return FALLBACK_TO_PROCESS;
            }

            // From here on, dumpTask exclusively owns pipe[1] and closes it in finally.
            while (true) {
                if (drain.overflow) {
                    return RESULT_OVERFLOW;
                }
                if (dumpTask.completed || dumpTask.failed) {
                    break;
                }
                long remaining = deadline - SystemClock.elapsedRealtime();
                if (remaining <= 0) {
                    return RESULT_UNKNOWN;
                }
                try {
                    wakeLatch.await(remaining, TimeUnit.MILLISECONDS);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    return RESULT_UNKNOWN;
                }
            }

            boolean drainFinished = drain.awaitDone(2000L);
            if (drain.overflow) {
                return RESULT_OVERFLOW;
            }
            if (!dumpTask.failed && drainFinished && !drain.failed) {
                return 0;
            }
            if (dumpTask.failed && drainFinished && !drain.failed
                    && drain.bytesWritten == 0 && !drain.overflow
                    && (deadline - SystemClock.elapsedRealtime()) > 0) {
                keepExternalPfds = true;
                return FALLBACK_TO_PROCESS;
            }
            return RESULT_UNKNOWN;
        } finally {
            closeQuietly(pipe[0]);
            if (!keepExternalPfds) {
                closeQuietly(stdoutPfd);
                closeQuietly(stderrPfd);
            }
        }
    }

    private static IBinder resolveSystemService(String serviceName) {
        long identity = Binder.clearCallingIdentity();
        try {
            Class<?> smClass = Class.forName("android.os.ServiceManager");
            Method getService = smClass.getMethod("getService", String.class);
            Object service = getService.invoke(null, serviceName);
            return service instanceof IBinder ? (IBinder) service : null;
        } catch (ReflectiveOperationException | RuntimeException e) {
            return null;
        } finally {
            Binder.restoreCallingIdentity(identity);
        }
    }

    private static final class BinderDumpTask implements Runnable {
        private final IBinder binder;
        private final ParcelFileDescriptor writePfd;
        private final String[] args;
        private final CountDownLatch wakeLatch;

        volatile boolean completed;
        volatile boolean failed;

        BinderDumpTask(IBinder binder, ParcelFileDescriptor writePfd, String[] args,
                CountDownLatch wakeLatch) {
            this.binder = binder;
            this.writePfd = writePfd;
            this.args = args;
            this.wakeLatch = wakeLatch;
        }

        @Override
        public void run() {
            long identity = Binder.clearCallingIdentity();
            try {
                binder.dump(writePfd.getFileDescriptor(), args);
                completed = true;
            } catch (Throwable t) {
                failed = true;
            } finally {
                Binder.restoreCallingIdentity(identity);
                closeQuietly(writePfd);
                Thread.interrupted();
                wakeLatch.countDown();
            }
        }
    }

    // --------------------------------------------------------- direct binder input

    private int tryRunBinderInput(ShizukuServiceRules.BinderInputSpec spec, long deadline,
            ParcelFileDescriptor stdoutPfd, ParcelFileDescriptor stderrPfd) {
        IBinder binder = resolveSystemService(spec.serviceName);
        Method shellCommandMethod = resolveBinderShellCommandMethod();
        if (binder == null || shellCommandMethod == null) {
            return FALLBACK_TO_PROCESS;
        }
        ParcelFileDescriptor devNullPfd;
        try {
            devNullPfd = ParcelFileDescriptor.open(new File("/dev/null"),
                    ParcelFileDescriptor.MODE_READ_WRITE);
        } catch (IOException | SecurityException e) {
            return FALLBACK_TO_PROCESS;
        }

        boolean keepExternalPfds = false;
        boolean devNullTransferred = false;
        try {
            final ShizukuBinderInputRunner runner =
                    new ShizukuBinderInputRunner(ELAPSED_CLOCK);
            ResultReceiver receiver = new ResultReceiver(null) {
                @Override
                protected void onReceiveResult(int resultCode, Bundle resultData) {
                    runner.onResultCode(resultCode);
                }
            };
            BinderInputTask inputTask = new BinderInputTask(binder, shellCommandMethod,
                    devNullPfd, spec.args(), receiver, runner, deadline);
            try {
                BINDER_INPUT_POOL.execute(inputTask);
                devNullTransferred = true;
            } catch (RejectedExecutionException e) {
                keepExternalPfds = true;
                return FALLBACK_TO_PROCESS;
            }

            // From here on inputTask exclusively owns devNullPfd and closes it
            // in finally. The external fds stay untouched by the direct path.
            int outcome = runner.awaitTerminal(deadline);
            if (outcome == ShizukuBinderInputRunner.OUTCOME_PRE_DISPATCH_FAILED &&
                    (deadline - SystemClock.elapsedRealtime()) > 0) {
                keepExternalPfds = true;
                return FALLBACK_TO_PROCESS;
            }
            if (outcome == ShizukuBinderInputRunner.OUTCOME_COMPLETED) {
                return ShizukuBinderInputRunner.normalizeShellExitCode(runner.resultCode());
            }
            // A failed or unconfirmed remote call must never replay the input
            // through /system/bin/input; a second dispatch could duplicate it.
            return RESULT_UNKNOWN;
        } finally {
            if (!devNullTransferred) {
                closeQuietly(devNullPfd);
            }
            if (!keepExternalPfds) {
                closeQuietly(stdoutPfd);
                closeQuietly(stderrPfd);
            }
        }
    }

    // --------------------------------------------------- direct binder shell

    /**
     * Runs one whitelisted {@code wm}/{@code am}/{@code cmd package} command as
     * a direct {@code IBinder.shellCommand}. A write call that crossed the
     * remote boundary never falls back; only a call that provably failed
     * before the invoke returns FALLBACK_TO_PROCESS.
     */
    private int tryRunBinderShellCommand(ShizukuServiceRules.BinderShellSpec spec,
            long deadline, ParcelFileDescriptor stdoutPfd, ParcelFileDescriptor stderrPfd) {
        IBinder binder = resolveSystemService(spec.serviceName);
        Method shellCommandMethod = resolveBinderShellCommandMethod();
        if (binder == null || shellCommandMethod == null) {
            return FALLBACK_TO_PROCESS;
        }
        ParcelFileDescriptor devNullPfd;
        try {
            devNullPfd = ParcelFileDescriptor.open(new File("/dev/null"),
                    ParcelFileDescriptor.MODE_READ_WRITE);
        } catch (IOException | SecurityException e) {
            return FALLBACK_TO_PROCESS;
        }

        ParcelFileDescriptor[] outPipe = null;
        ParcelFileDescriptor[] errPipe = null;
        ByteCountingDrain outDrain = null;
        ByteCountingDrain errDrain = null;
        boolean devNullTransferred = false;
        boolean writeEndsTransferred = false;
        boolean keepExternalPfds = false;
        try {
            try {
                outPipe = ParcelFileDescriptor.createPipe();
            } catch (IOException e) {
                // No caller stream was touched, so the process fallback may
                // still write its output and result.
                keepExternalPfds = true;
                return FALLBACK_TO_PROCESS;
            }
            try {
                errPipe = ParcelFileDescriptor.createPipe();
            } catch (IOException e) {
                closeQuietly(outPipe[0]);
                closeQuietly(outPipe[1]);
                keepExternalPfds = true;
                return FALLBACK_TO_PROCESS;
            }

            final ShizukuBinderCommandRunner runner =
                    new ShizukuBinderCommandRunner(COMMAND_CLOCK);
            ResultReceiver receiver = new ResultReceiver(null) {
                @Override
                protected void onReceiveResult(int resultCode, Bundle resultData) {
                    runner.onResultCode(resultCode);
                }
            };
            outDrain = new ByteCountingDrain(outPipe[0].getFileDescriptor(),
                    stdoutPfd.getFileDescriptor(), STDOUT_LIMIT, runner, true);
            errDrain = new ByteCountingDrain(errPipe[0].getFileDescriptor(),
                    stderrPfd.getFileDescriptor(), STDERR_LIMIT, runner, false);
            boolean outSubmitted = false;
            boolean errSubmitted = false;
            try {
                IO_POOL.execute(outDrain);
                outSubmitted = true;
                IO_POOL.execute(errDrain);
                errSubmitted = true;
            } catch (RejectedExecutionException e) {
                // The process fallback also depends on IO_POOL; an exhausted
                // pool cannot be retried safely.
                closeQuietly(outPipe[1]);
                closeQuietly(errPipe[1]);
                closeQuietly(outPipe[0]);
                closeQuietly(errPipe[0]);
                long cleanupDeadline = Math.min(deadline,
                        SystemClock.elapsedRealtime() + 500L);
                if (outSubmitted) {
                    outDrain.awaitDone(Math.max(0L,
                            cleanupDeadline - SystemClock.elapsedRealtime()));
                }
                if (errSubmitted) {
                    errDrain.awaitDone(Math.max(0L,
                            cleanupDeadline - SystemClock.elapsedRealtime()));
                }
                return RESULT_UNKNOWN;
            }

            BinderShellTask shellTask = new BinderShellTask(binder, shellCommandMethod,
                    devNullPfd, outPipe[1], errPipe[1], spec.args(), receiver, runner, deadline);
            try {
                BINDER_CMD_POOL.execute(shellTask);
            } catch (RejectedExecutionException e) {
                closeQuietly(devNullPfd);
                closeQuietly(outPipe[1]);
                closeQuietly(errPipe[1]);
                closeQuietly(outPipe[0]);
                closeQuietly(errPipe[0]);
                long cleanupDeadline = Math.min(deadline,
                        SystemClock.elapsedRealtime() + 500L);
                outDrain.awaitDone(Math.max(0L,
                        cleanupDeadline - SystemClock.elapsedRealtime()));
                errDrain.awaitDone(Math.max(0L,
                        cleanupDeadline - SystemClock.elapsedRealtime()));
                long remaining = deadline - SystemClock.elapsedRealtime();
                if (remaining > 0 && !outDrain.writeAttempted && !errDrain.writeAttempted) {
                    keepExternalPfds = true;
                    return FALLBACK_TO_PROCESS;
                }
                return RESULT_UNKNOWN;
            }
            // The task now exclusively owns the /dev/null descriptor and both
            // write ends; the caller keeps only the two read ends.
            devNullTransferred = true;
            writeEndsTransferred = true;

            int outcome = runner.awaitTerminal(deadline, spec.mutating);
            switch (outcome) {
                case ShizukuBinderCommandRunner.OUTCOME_COMPLETED:
                    return ShizukuBinderCommandRunner.normalizeShellExitCode(
                            runner.resultCode());
                case ShizukuBinderCommandRunner.OUTCOME_PRE_DISPATCH_FAILED:
                case ShizukuBinderCommandRunner.OUTCOME_READONLY_FALLBACK:
                    keepExternalPfds = true;
                    return FALLBACK_TO_PROCESS;
                case ShizukuBinderCommandRunner.OUTCOME_OVERFLOW:
                    return RESULT_OVERFLOW;
                default:
                    return RESULT_UNKNOWN;
            }
        } finally {
            if (outPipe != null) {
                closeQuietly(outPipe[0]);
            }
            if (errPipe != null) {
                closeQuietly(errPipe[0]);
            }
            if (!writeEndsTransferred) {
                if (outPipe != null) {
                    closeQuietly(outPipe[1]);
                }
                if (errPipe != null) {
                    closeQuietly(errPipe[1]);
                }
            }
            if (!devNullTransferred) {
                closeQuietly(devNullPfd);
            }
            if (!keepExternalPfds) {
                closeQuietly(stdoutPfd);
                closeQuietly(stderrPfd);
            }
        }
    }

    /**
     * Reads the boot identity in-process. The bounded read happens before any
     * caller stream is touched, so a local read failure can still fall back.
     */
    private int tryReadBootId(ParcelFileDescriptor stdoutPfd, ParcelFileDescriptor stderrPfd) {
        byte[] value = new byte[129];
        int length = 0;
        try (FileInputStream input = new FileInputStream("/proc/sys/kernel/random/boot_id")) {
            while (length < value.length) {
                int read = input.read(value, length, value.length - length);
                if (read < 0) {
                    break;
                }
                length += read;
            }
        } catch (IOException | RuntimeException e) {
            return FALLBACK_TO_PROCESS;
        }
        if (length < 1 || length > 128) {
            return FALLBACK_TO_PROCESS;
        }
        try {
            writeExternal(stdoutPfd, value, length);
        } catch (IOException | RuntimeException e) {
            closeQuietly(stdoutPfd);
            closeQuietly(stderrPfd);
            return RESULT_UNKNOWN;
        }
        closeQuietly(stderrPfd);
        return 0;
    }

    /**
     * Reads one of the four fixed identity properties in-process. An empty,
     * malformed or reflective failure happens before any caller stream is
     * touched and falls back; a write failure is a terminal unknown.
     */
    private int tryReadSystemProperty(String name, ParcelFileDescriptor stdoutPfd,
            ParcelFileDescriptor stderrPfd) {
        String value;
        long identity = Binder.clearCallingIdentity();
        try {
            Class<?> propertiesClass = Class.forName("android.os.SystemProperties");
            Method get = propertiesClass.getMethod("get", String.class, String.class);
            Object result = get.invoke(null, name, "");
            if (!(result instanceof String)) {
                return FALLBACK_TO_PROCESS;
            }
            value = (String) result;
        } catch (ReflectiveOperationException | RuntimeException | LinkageError e) {
            return FALLBACK_TO_PROCESS;
        } finally {
            Binder.restoreCallingIdentity(identity);
        }
        if (value == null || value.isEmpty()
                || value.indexOf('\0') >= 0 || value.indexOf('\n') >= 0
                || value.indexOf('\r') >= 0) {
            return FALLBACK_TO_PROCESS;
        }
        byte[] text = value.getBytes(StandardCharsets.UTF_8);
        if (text.length > 1024) {
            return FALLBACK_TO_PROCESS;
        }
        byte[] payload = new byte[text.length + 1];
        System.arraycopy(text, 0, payload, 0, text.length);
        payload[text.length] = '\n';
        try {
            writeExternal(stdoutPfd, payload, payload.length);
        } catch (IOException | RuntimeException e) {
            closeQuietly(stdoutPfd);
            closeQuietly(stderrPfd);
            return RESULT_UNKNOWN;
        }
        closeQuietly(stderrPfd);
        return 0;
    }

    private static void writeExternal(ParcelFileDescriptor pfd, byte[] bytes, int length)
            throws IOException {
        // The auto-close stream owns the descriptor and closes it even when the
        // write fails.
        ParcelFileDescriptor.AutoCloseOutputStream output =
                new ParcelFileDescriptor.AutoCloseOutputStream(pfd);
        try {
            output.write(bytes, 0, length);
            output.flush();
        } finally {
            output.close();
        }
    }

    private static Method resolveBinderShellCommandMethod() {        if (!binderShellCommandResolved) {
            synchronized (ShizukuUserService.class) {
                if (!binderShellCommandResolved) {
                    Method resolved = null;
                    try {
                        Class<?> shellCallbackClass = Class.forName("android.os.ShellCallback");
                        resolved = IBinder.class.getMethod("shellCommand",
                                FileDescriptor.class, FileDescriptor.class, FileDescriptor.class,
                                String[].class, shellCallbackClass, ResultReceiver.class);
                    } catch (ReflectiveOperationException | RuntimeException e) {
                        resolved = null;
                    }
                    binderShellCommandMethod = resolved;
                    binderShellCommandResolved = true;
                }
            }
        }
        return binderShellCommandMethod;
    }

    private static final class BinderInputTask implements Runnable {
        private static final int SIGNAL_NONE = 0;
        private static final int SIGNAL_PRE_DISPATCH_FAILED = 1;
        private static final int SIGNAL_CALL_FAILED = 2;
        private static final int SIGNAL_INVOKE_RETURNED = 3;

        private final IBinder binder;
        private final Method shellCommandMethod;
        private final ParcelFileDescriptor devNullPfd;
        private final String[] args;
        private final ResultReceiver resultReceiver;
        private final ShizukuBinderInputRunner runner;
        private final long deadline;

        BinderInputTask(IBinder binder, Method shellCommandMethod,
                ParcelFileDescriptor devNullPfd, String[] args,
                ResultReceiver resultReceiver, ShizukuBinderInputRunner runner,
                long deadline) {
            this.binder = binder;
            this.shellCommandMethod = shellCommandMethod;
            this.devNullPfd = devNullPfd;
            this.args = args;
            this.resultReceiver = resultReceiver;
            this.runner = runner;
            this.deadline = deadline;
        }

        @Override
        public void run() {
            long identity = Binder.clearCallingIdentity();
            int signal = SIGNAL_NONE;
            boolean published = false;
            try {
                // A worker that starts after the caller already timed out or
                // interrupted must not inject a late input.
                if (!runner.beginInvoke(deadline)) {
                    return;
                }
                FileDescriptor devNull = devNullPfd.getFileDescriptor();
                try {
                    shellCommandMethod.invoke(binder, devNull, devNull, devNull, args,
                            null, resultReceiver);
                    signal = SIGNAL_INVOKE_RETURNED;
                } catch (IllegalAccessException | IllegalArgumentException e) {
                    // This exception is raised by the local reflective entry
                    // before the remote transaction exists.
                    signal = SIGNAL_PRE_DISPATCH_FAILED;
                } catch (InvocationTargetException e) {
                    // A remote exception proves nothing about whether the
                    // input side effect already started. Never fall back from
                    // here, whatever its runtime type is.
                    signal = SIGNAL_CALL_FAILED;
                } catch (Throwable t) {
                    signal = SIGNAL_CALL_FAILED;
                }
                // Publish the fact at its real arrival time. Descriptor and
                // identity cleanup follows; a slow cleanup must not turn an
                // in-time result into a timeout.
                publishRunnerSignal(runner, signal);
                published = true;
            } finally {
                Binder.restoreCallingIdentity(identity);
                closeQuietly(devNullPfd);
                Thread.interrupted();
                if (!published && signal != SIGNAL_NONE) {
                    publishRunnerSignal(runner, signal);
                }
            }
        }

        private static void publishRunnerSignal(ShizukuBinderInputRunner runner, int signal) {
            if (signal == SIGNAL_PRE_DISPATCH_FAILED) {
                runner.onPreDispatchFailed();
            } else if (signal == SIGNAL_CALL_FAILED) {
                runner.onCallFailed();
            } else if (signal == SIGNAL_INVOKE_RETURNED) {
                runner.onInvokeReturned();
            }
        }
    }

    private static final class BinderShellTask implements Runnable {
        private static final int SIGNAL_NONE = 0;
        private static final int SIGNAL_PRE_DISPATCH_FAILED = 1;
        private static final int SIGNAL_CALL_FAILED = 2;
        private static final int SIGNAL_INVOKE_RETURNED = 3;

        private final IBinder binder;
        private final Method shellCommandMethod;
        private final ParcelFileDescriptor devNullPfd;
        private final ParcelFileDescriptor stdoutWritePfd;
        private final ParcelFileDescriptor stderrWritePfd;
        private final String[] args;
        private final ResultReceiver resultReceiver;
        private final ShizukuBinderCommandRunner runner;
        private final long deadline;

        BinderShellTask(IBinder binder, Method shellCommandMethod,
                ParcelFileDescriptor devNullPfd, ParcelFileDescriptor stdoutWritePfd,
                ParcelFileDescriptor stderrWritePfd, String[] args,
                ResultReceiver resultReceiver, ShizukuBinderCommandRunner runner,
                long deadline) {
            this.binder = binder;
            this.shellCommandMethod = shellCommandMethod;
            this.devNullPfd = devNullPfd;
            this.stdoutWritePfd = stdoutWritePfd;
            this.stderrWritePfd = stderrWritePfd;
            this.args = args;
            this.resultReceiver = resultReceiver;
            this.runner = runner;
            this.deadline = deadline;
        }

        @Override
        public void run() {
            long identity = Binder.clearCallingIdentity();
            int signal = SIGNAL_NONE;
            boolean published = false;
            try {
                // A worker that starts after the caller already timed out or
                // interrupted must not dispatch a late command.
                if (!runner.beginInvoke(deadline)) {
                    return;
                }
                FileDescriptor devNull = devNullPfd.getFileDescriptor();
                try {
                    shellCommandMethod.invoke(binder, devNull,
                            stdoutWritePfd.getFileDescriptor(),
                            stderrWritePfd.getFileDescriptor(), args, null, resultReceiver);
                    signal = SIGNAL_INVOKE_RETURNED;
                } catch (IllegalAccessException | IllegalArgumentException e) {
                    // Raised by the local reflective entry before any remote
                    // transaction exists.
                    signal = SIGNAL_PRE_DISPATCH_FAILED;
                } catch (InvocationTargetException e) {
                    // A remote exception proves nothing about whether the
                    // command already executed. Never fall back.
                    signal = SIGNAL_CALL_FAILED;
                } catch (Throwable t) {
                    signal = SIGNAL_CALL_FAILED;
                }
                publishRunnerSignal(runner, signal);
                published = true;
            } finally {
                Binder.restoreCallingIdentity(identity);
                closeQuietly(devNullPfd);
                // Closing both write ends sends EOF to the two drains. The task
                // is their only owner.
                closeQuietly(stdoutWritePfd);
                closeQuietly(stderrWritePfd);
                Thread.interrupted();
                if (!published && signal != SIGNAL_NONE) {
                    publishRunnerSignal(runner, signal);
                }
            }
        }

        private static void publishRunnerSignal(ShizukuBinderCommandRunner runner, int signal) {
            if (signal == SIGNAL_PRE_DISPATCH_FAILED) {
                runner.onPreDispatchFailed();
            } else if (signal == SIGNAL_CALL_FAILED) {
                runner.onCallFailed();
            } else if (signal == SIGNAL_INVOKE_RETURNED) {
                runner.onInvokeReturned();
            }
        }
    }

    private static final class ByteCountingDrain implements Runnable {
        private final FileInputStream input;
        private final FileOutputStream output;
        private final int limit;
        private final CountDownLatch wakeLatch;
        private final CountDownLatch done = new CountDownLatch(1);
        private final ShizukuBinderCommandRunner runner;
        private final boolean stdoutSide;

        volatile long bytesWritten;
        volatile boolean overflow;
        volatile boolean failed;
        volatile boolean writeAttempted;

        ByteCountingDrain(FileDescriptor inputFd, FileDescriptor outputFd, int limit,
                CountDownLatch wakeLatch) {
            this(inputFd, outputFd, limit, wakeLatch, null, true);
        }

        ByteCountingDrain(FileDescriptor inputFd, FileDescriptor outputFd, int limit,
                ShizukuBinderCommandRunner runner, boolean stdoutSide) {
            this(inputFd, outputFd, limit, null, runner, stdoutSide);
        }

        private ByteCountingDrain(FileDescriptor inputFd, FileDescriptor outputFd, int limit,
                CountDownLatch wakeLatch, ShizukuBinderCommandRunner runner,
                boolean stdoutSide) {
            // Non-owning wrappers: the caller owns both pipe ends and the
            // external descriptor.
            this.input = new FileInputStream(inputFd);
            this.output = new FileOutputStream(outputFd);
            this.limit = limit;
            this.wakeLatch = wakeLatch;
            this.runner = runner;
            this.stdoutSide = stdoutSide;
        }

        @Override
        public void run() {
            long total = 0L;
            boolean streamFailed = false;
            boolean streamOverflow = false;
            byte[] buffer = new byte[64 << 10];
            try {
                while (true) {
                    int read = input.read(buffer);
                    if (read < 0) {
                        break;
                    }
                    if (read == 0) {
                        continue;
                    }
                    if (total + read > limit) {
                        overflow = true;
                        streamOverflow = true;
                        if (wakeLatch != null) {
                            wakeLatch.countDown();
                        }
                        if (runner != null) {
                            runner.onOverflow();
                        }
                        break;
                    }
                    writeAttempted = true;
                    output.write(buffer, 0, read);
                    total += read;
                    bytesWritten = total;
                }
                if (!overflow && total > 0) {
                    output.flush();
                }
            } catch (IOException | RuntimeException e) {
                failed = true;
                streamFailed = true;
            } finally {
                Thread.interrupted();
                if (runner != null) {
                    if (stdoutSide) {
                        runner.onStdoutDone(streamFailed, streamOverflow, writeAttempted);
                    } else {
                        runner.onStderrDone(streamFailed, streamOverflow, writeAttempted);
                    }
                }
                done.countDown();
            }
        }

        boolean awaitDone(long timeoutMs) {
            try {
                return done.await(timeoutMs, TimeUnit.MILLISECONDS);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return false;
            }
        }
    }

    // ---------------------------------------------------------- process streams

    private int runProcess(ProcessBuilder builder, int timeoutMs, ParcelFileDescriptor stdout,
            ParcelFileDescriptor stderr, int stdoutLimit, int stderrLimit, boolean discardStderr,
            int timeoutResult) {
        ParcelFileDescriptor.AutoCloseOutputStream stdoutStream = null;
        ParcelFileDescriptor.AutoCloseOutputStream stderrStream = null;
        java.lang.Process process = null;
        StreamDrain stdoutDrain = null;
        StreamDrain stderrDrain = null;
        boolean stdoutSubmitted = false;
        boolean stderrSubmitted = false;
        try {
            try {
                stdoutStream = new ParcelFileDescriptor.AutoCloseOutputStream(stdout);
            } catch (RuntimeException e) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            try {
                stderrStream = new ParcelFileDescriptor.AutoCloseOutputStream(stderr);
            } catch (RuntimeException e) {
                closeQuietly(stdoutStream);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            try {
                // Commands never read stdin; redirect it to /dev/null instead
                // of leaving the child-side pipe descriptor to the process.
                builder.redirectInput(new File("/dev/null"));
                process = builder.start();
            } catch (IOException e) {
                return RESULT_REJECTED;
            }

            CountDownLatch wakeLatch = new CountDownLatch(1);
            stdoutDrain = new StreamDrain(
                    process.getInputStream(), stdoutStream, stdoutLimit, wakeLatch);
            if (!discardStderr) {
                stderrDrain = new StreamDrain(
                        process.getErrorStream(), stderrStream, stderrLimit, wakeLatch);
            } else {
                closeQuietly(stderrStream);
                stderrStream = null;
            }
            ProcessWaiter waiter = new ProcessWaiter(process, wakeLatch);

            try {
                IO_POOL.execute(stdoutDrain);
                stdoutSubmitted = true;
                if (stderrDrain != null) {
                    IO_POOL.execute(stderrDrain);
                    stderrSubmitted = true;
                }
                IO_POOL.execute(waiter);
            } catch (RejectedExecutionException e) {
                destroyProcess(process);
                return RESULT_UNKNOWN;
            }

            long deadline = SystemClock.elapsedRealtime() + timeoutMs;
            while (true) {
                if (stdoutDrain.overflow || (stderrDrain != null && stderrDrain.overflow)) {
                    destroyProcess(process);
                    return RESULT_OVERFLOW;
                }
                if (waiter.failed) {
                    destroyProcess(process);
                    return RESULT_UNKNOWN;
                }
                if (waiter.exited) {
                    break;
                }
                long remaining = deadline - SystemClock.elapsedRealtime();
                if (remaining <= 0) {
                    destroyProcess(process);
                    return timeoutResult;
                }
                try {
                    wakeLatch.await(remaining, TimeUnit.MILLISECONDS);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    destroyProcess(process);
                    return RESULT_UNKNOWN;
                }
            }

            boolean stdoutDone = stdoutDrain.awaitDone(2000L);
            boolean stderrDone = stderrDrain == null || stderrDrain.awaitDone(2000L);
            if (stdoutDrain.overflow || (stderrDrain != null && stderrDrain.overflow)) {
                return RESULT_OVERFLOW;
            }
            if (!stdoutDone || !stderrDone || stdoutDrain.failed
                    || (stderrDrain != null && stderrDrain.failed)) {
                return RESULT_UNKNOWN;
            }
            if (!waiter.exited || waiter.failed) {
                return RESULT_UNKNOWN;
            }
            int exitCode = process.exitValue();
            if (exitCode < 0 || exitCode > 255) {
                return RESULT_UNKNOWN;
            }
            return exitCode;
        } finally {
            if (process != null && process.isAlive()) {
                process.destroyForcibly();
            }
            if (stdoutDrain != null) {
                stdoutDrain.cancel();
            }
            if (stderrDrain != null) {
                stderrDrain.cancel();
            }
            closeQuietly(stdoutStream);
            closeQuietly(stderrStream);
            closeProcessStreams(process);
            if (stdoutSubmitted) {
                stdoutDrain.awaitDone(500L);
            }
            if (stderrSubmitted) {
                stderrDrain.awaitDone(500L);
            }
        }
    }

    private static final class ProcessWaiter implements Runnable {
        private final java.lang.Process process;
        private final CountDownLatch wakeLatch;

        volatile boolean exited;
        volatile boolean failed;

        ProcessWaiter(java.lang.Process process, CountDownLatch wakeLatch) {
            this.process = process;
            this.wakeLatch = wakeLatch;
        }

        @Override
        public void run() {
            try {
                process.waitFor();
                exited = true;
            } catch (Throwable t) {
                failed = true;
            } finally {
                Thread.interrupted();
                wakeLatch.countDown();
            }
        }
    }

    private static final class StreamDrain implements Runnable {
        private final InputStream input;
        private final OutputStream output;
        private final int limit;
        private final CountDownLatch wakeLatch;
        private final CountDownLatch done = new CountDownLatch(1);

        volatile boolean overflow;
        volatile boolean failed;
        private volatile boolean cancelled;

        StreamDrain(InputStream input, OutputStream output, int limit, CountDownLatch wakeLatch) {
            this.input = input;
            this.output = output;
            this.limit = limit;
            this.wakeLatch = wakeLatch;
        }

        @Override
        public void run() {
            long total = 0L;
            byte[] buffer = new byte[64 << 10];
            try {
                while (!cancelled) {
                    int read = input.read(buffer);
                    if (read < 0) {
                        break;
                    }
                    if (read == 0) {
                        continue;
                    }
                    if (total + read > limit) {
                        overflow = true;
                        wakeLatch.countDown();
                        break;
                    }
                    output.write(buffer, 0, read);
                    total += read;
                }
                if (!overflow && !cancelled) {
                    output.flush();
                }
            } catch (IOException | RuntimeException e) {
                failed = true;
            } finally {
                closeQuietly(input);
                Thread.interrupted();
                done.countDown();
            }
        }

        void cancel() {
            cancelled = true;
            closeQuietly(input);
        }

        boolean awaitDone(long timeoutMs) {
            try {
                return done.await(timeoutMs, TimeUnit.MILLISECONDS);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return false;
            }
        }
    }

    private static void joinQuietly(Thread thread, long millis) {
        if (thread == null) {
            return;
        }
        try {
            thread.join(millis);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }

    private static void destroyProcess(java.lang.Process process) {
        if (process == null) {
            return;
        }
        process.destroyForcibly();
        try {
            process.waitFor(2000L, TimeUnit.MILLISECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
        closeProcessStreams(process);
    }

    private static void closeProcessStreams(java.lang.Process process) {
        if (process == null) {
            return;
        }
        closeQuietly(process.getOutputStream());
        closeQuietly(process.getInputStream());
        closeQuietly(process.getErrorStream());
    }

    // ------------------------------------------------------------- fixed artifact

    private boolean installPinnedJar(ParcelFileDescriptor input) {
        return installArtifactFromPfd(input, new File(u2Directory), 0700,
                u2Jar, u2Directory + "/.u2.jar.tmp.",
                U2_JAR_BYTES, U2_JAR_SHA256, 0600);
    }

    private boolean isPinnedJarReady() {
        return isPinnedFileReady(u2Jar, U2_JAR_BYTES, U2_JAR_SHA256, 0022);
    }

    private boolean installArtifactFromPfd(ParcelFileDescriptor input, File directory, int dirMode,
            String targetPath, String tempPrefix, long expectedSize, String expectedSha256,
            int finalMode) {
        ParcelFileDescriptor.AutoCloseInputStream source = null;
        try {
            source = new ParcelFileDescriptor.AutoCloseInputStream(input);
        } catch (RuntimeException e) {
            closeQuietly(input);
            return false;
        }

        if (directory != null && !ensurePlainDirectory(directory, dirMode)) {
            closeQuietly(source);
            return false;
        }
        if (!plainFileOrAbsent(targetPath)) {
            closeQuietly(source);
            return false;
        }

        String temporary = tempPrefix + randomHex(8);
        ManagedFdStream<FileOutputStream> sink = null;
        boolean renamed = false;
        boolean installed = false;
        try {
            sink = openOwnedOutput(temporary);
            if (sink == null) {
                return false;
            }
            FileOutputStream output = sink.stream();

            MessageDigest digest = expectedSha256 != null ? sha256() : null;
            long remaining = expectedSize;
            byte[] buffer = new byte[64 << 10];
            while (remaining > 0L) {
                int read = source.read(buffer, 0, (int) Math.min(buffer.length, remaining));
                if (read < 0) {
                    return false;
                }
                output.write(buffer, 0, read);
                if (digest != null) {
                    digest.update(buffer, 0, read);
                }
                remaining -= read;
            }
            if (source.read() >= 0) {
                return false;
            }
            output.flush();
            output.getFD().sync();
            if (digest != null && !digestMatches(digest.digest(), expectedSha256)) {
                return false;
            }
            // The rename must observe a fully released descriptor: close the
            // non-owning stream wrapper and the POSIX descriptor before
            // Os.rename, not in finally after the rename.
            sink.closeStreamAndDescriptor();

            Os.rename(temporary, targetPath);
            renamed = true;
            Os.chmod(targetPath, finalMode);
            StructStat stat = Os.lstat(targetPath);
            if (!OsConstants.S_ISREG(stat.st_mode) || OsConstants.S_ISLNK(stat.st_mode)
                    || stat.st_uid != Process.myUid() || (stat.st_mode & 0022) != 0
                    || stat.st_size != expectedSize) {
                return false;
            }
            installed = expectedSha256 == null
                    || digestMatches(sha256File(new File(targetPath)), expectedSha256);
            return installed;
        } catch (ErrnoException e) {
            return false;
        } catch (IOException e) {
            return false;
        } finally {
            if (sink != null) {
                sink.closeQuietly();
            }
            closeQuietly(source);
            if (!installed) {
                if (renamed) {
                    File target = new File(targetPath);
                    if (target.exists()) {
                        target.delete();
                    }
                }
                File temporaryFile = new File(temporary);
                if (temporaryFile.exists()) {
                    temporaryFile.delete();
                }
            }
        }
    }

    private boolean isPinnedFileReady(String path, long expectedSize, String expectedSha256,
            int forbiddenModeBits) {
        try {
            StructStat stat = Os.lstat(path);
            if (!OsConstants.S_ISREG(stat.st_mode) || OsConstants.S_ISLNK(stat.st_mode)
                    || stat.st_uid != Process.myUid()
                    || (stat.st_mode & forbiddenModeBits) != 0
                    || stat.st_size != expectedSize) {
                return false;
            }
            return expectedSha256 == null
                    || digestMatches(sha256File(new File(path)), expectedSha256);
        } catch (ErrnoException e) {
            return false;
        } catch (IOException e) {
            return false;
        }
    }

    // -------------------------------------------------------------- managed shell

    private static final String[] STALE_SHELL_FILES = {
        "command", "start", "done", "exit", "cmdpid", "stop", "reason", "output", ".command.tmp"
    };

    private int prepareShellCommand(String runId, ParcelFileDescriptor input, int size) {
        ParcelFileDescriptor.AutoCloseInputStream source = null;
        try {
            source = new ParcelFileDescriptor.AutoCloseInputStream(input);
        } catch (RuntimeException e) {
            closeQuietly(input);
            return RESULT_REJECTED;
        }

        if (!ensurePlainDirectory(new File(shellRoot), 0755)) {
            closeQuietly(source);
            return RESULT_REJECTED;
        }
        String dir = shellRoot + "/" + runId;
        if (!ensurePlainDirectory(new File(dir), 0755)) {
            closeQuietly(source);
            return RESULT_REJECTED;
        }
        try {
            Os.chmod(dir, 0755);
        } catch (ErrnoException e) {
            closeQuietly(source);
            return RESULT_UNKNOWN;
        }
        for (String name : STALE_SHELL_FILES) {
            if (!unlinkIfExists(dir + "/" + name)) {
                closeQuietly(source);
                return RESULT_UNKNOWN;
            }
        }

        String temporary = dir + "/.command.tmp";
        String commandPath = dir + "/command";
        ManagedFdStream<FileOutputStream> sink = null;
        boolean written = false;
        try {
            sink = openOwnedOutput(temporary);
            if (sink == null) {
                return RESULT_UNKNOWN;
            }
            FileOutputStream output = sink.stream();

            int remaining = size;
            byte[] buffer = new byte[16 << 10];
            while (remaining > 0) {
                int read = source.read(buffer, 0, Math.min(buffer.length, remaining));
                if (read < 0) {
                    return RESULT_UNKNOWN;
                }
                output.write(buffer, 0, read);
                remaining -= read;
            }
            if (source.read() >= 0) {
                return RESULT_UNKNOWN;
            }
            output.flush();
            output.getFD().sync();
            // Release the stream and the POSIX descriptor before the rename.
            sink.closeStreamAndDescriptor();

            Os.rename(temporary, commandPath);
            Os.chmod(commandPath, 0600);
            StructStat stat = Os.lstat(commandPath);
            if (!OsConstants.S_ISREG(stat.st_mode) || OsConstants.S_ISLNK(stat.st_mode)
                    || stat.st_uid != Process.myUid() || (stat.st_mode & 0077) != 0
                    || stat.st_size != size) {
                return RESULT_UNKNOWN;
            }
            written = true;
            return 0;
        } catch (ErrnoException e) {
            return RESULT_UNKNOWN;
        } catch (IOException e) {
            return RESULT_UNKNOWN;
        } finally {
            if (sink != null) {
                sink.closeQuietly();
            }
            closeQuietly(source);
            if (!written) {
                unlinkIfExists(temporary);
            }
        }
    }

    private int handleShellStart(String arg) {
        ShizukuServiceRules.ShellStartArgs parsed = ShizukuServiceRules.parseShellStartArg(arg);
        if (parsed == null) {
            return RESULT_REJECTED;
        }
        if (!isPlainDirectoryPresent(shellRoot) || !isExecutableRunnerReady()) {
            return RESULT_REJECTED;
        }
        String dir = shellRoot + "/" + parsed.runId;
        if (!isPlainDirectoryPresent(dir)) {
            return RESULT_REJECTED;
        }
        if (!isPreparedCommandReady(dir + "/command")) {
            return RESULT_REJECTED;
        }
        try {
            ProcessBuilder builder = new ProcessBuilder(
                    "/system/bin/setsid", "/system/bin/sh", shellRunner,
                    dir, Integer.toString(parsed.deadlineSeconds));
            File devNull = new File("/dev/null");
            builder.redirectInput(devNull);
            builder.redirectOutput(devNull);
            builder.redirectError(devNull);
            final java.lang.Process process = builder.start();
            Thread reaper = new Thread(new Runnable() {
                @Override
                public void run() {
                    try {
                        process.waitFor();
                    } catch (InterruptedException e) {
                        Thread.currentThread().interrupt();
                    }
                }
            }, "mu06-shell-reaper");
            reaper.setDaemon(true);
            reaper.start();
            return 0;
        } catch (IOException e) {
            return RESULT_REJECTED;
        }
    }

    private int handleShellInspect(String runId, OutputStream stdoutStream) {
        if (!ShizukuServiceRules.isLowerUuid(runId)) {
            return RESULT_REJECTED;
        }
        int rootState = checkPlainDirectoryState(shellRoot);
        if (rootState == DIR_INVALID) {
            return RESULT_REJECTED;
        }
        String dir = shellRoot + "/" + runId;
        int dirState = rootState == DIR_MISSING ? DIR_MISSING : checkPlainDirectoryState(dir);
        if (dirState == DIR_INVALID) {
            return RESULT_REJECTED;
        }

        String versionText = null;
        String startText = null;
        String doneText = null;
        String pidText = null;
        if (dirState == DIR_PRESENT) {
            FileReadResult versionRead = readBoundedRegularFile(dir + "/version", PROC_READ_LIMIT);
            FileReadResult startRead = readBoundedRegularFile(dir + "/start", PROC_READ_LIMIT);
            FileReadResult doneRead = readBoundedRegularFile(dir + "/done", PROC_READ_LIMIT);
            FileReadResult pidRead = readBoundedRegularFile(dir + "/cmdpid", PROC_READ_LIMIT);
            if (versionRead.status == READ_ERROR || startRead.status == READ_ERROR
                    || doneRead.status == READ_ERROR || pidRead.status == READ_ERROR) {
                return RESULT_UNKNOWN;
            }
            versionText = versionRead.status == READ_OK ? trimAscii(versionRead.text) : null;
            startText = startRead.status == READ_OK ? trimAscii(startRead.text) : null;
            doneText = doneRead.status == READ_OK ? trimAscii(doneRead.text) : null;
            pidText = pidRead.status == READ_OK ? trimAscii(pidRead.text) : null;
        }

        String liveness = "unknown";
        if (startText != null && !startText.isEmpty()) {
            ShizukuServiceRules.ShellStartRecord start =
                    ShizukuServiceRules.parseShellStartLine(startText);
            if (start != null) {
                String liveBootId = readLiveBootId();
                liveness = probeShellLiveness(
                        start.pid, start.pgid, start.startTicks, start.bootId, liveBootId);
            }
        }

        StringBuilder out = new StringBuilder(256);
        if (versionText != null) {
            out.append("version:").append(versionText).append('\n');
        }
        out.append("start:").append(startText == null ? "" : startText).append('\n');
        out.append("done:").append(doneText == null ? "" : doneText).append('\n');
        out.append("pid:").append(pidText == null ? "" : pidText).append('\n');
        out.append("alive:").append("alive".equals(liveness) ? '1' : '0').append('\n');
        out.append("liveness:").append(liveness).append('\n');

        try {
            stdoutStream.write(out.toString().getBytes(StandardCharsets.UTF_8));
            stdoutStream.flush();
            return 0;
        } catch (IOException e) {
            return RESULT_UNKNOWN;
        }
    }

    private int handleShellReadOutput(String runId, OutputStream stdoutStream) {
        if (!ShizukuServiceRules.isLowerUuid(runId)) {
            return RESULT_REJECTED;
        }
        int rootState = checkPlainDirectoryState(shellRoot);
        if (rootState == DIR_INVALID) {
            return RESULT_REJECTED;
        }
        if (rootState == DIR_MISSING) {
            return flushEmptyOutput(stdoutStream);
        }
        String dir = shellRoot + "/" + runId;
        int dirState = checkPlainDirectoryState(dir);
        if (dirState == DIR_INVALID) {
            return RESULT_REJECTED;
        }
        if (dirState == DIR_MISSING) {
            return flushEmptyOutput(stdoutStream);
        }

        String outputPath = dir + "/output";
        ManagedFdStream<FileInputStream> source = null;
        try {
            FileDescriptor fd;
            try {
                fd = Os.open(outputPath, OsConstants.O_RDONLY | OsConstants.O_NOFOLLOW, 0);
            } catch (ErrnoException e) {
                if (e.errno == OsConstants.ENOENT) {
                    return flushEmptyOutput(stdoutStream);
                }
                if (e.errno == OsConstants.ELOOP) {
                    return RESULT_REJECTED;
                }
                return RESULT_UNKNOWN;
            }
            try {
                source = ManagedFdStream.adopt(fd, new FileInputStream(fd), OS_FD_OPS);
            } catch (RuntimeException e) {
                ManagedFdStream.closeDescriptorQuietly(fd, OS_FD_OPS);
                return RESULT_UNKNOWN;
            }
            StructStat stat = Os.fstat(fd);
            if (!OsConstants.S_ISREG(stat.st_mode) || stat.st_uid != Process.myUid()) {
                return RESULT_REJECTED;
            }
            FileInputStream input = source.stream();

            int remaining = SHELL_OUTPUT_READ_LIMIT;
            byte[] buffer = new byte[16 << 10];
            while (remaining > 0) {
                int read = input.read(buffer, 0, Math.min(buffer.length, remaining));
                if (read < 0) {
                    break;
                }
                if (read > 0) {
                    stdoutStream.write(buffer, 0, read);
                    remaining -= read;
                }
            }
            stdoutStream.flush();
            return 0;
        } catch (ErrnoException e) {
            return RESULT_UNKNOWN;
        } catch (IOException e) {
            return RESULT_UNKNOWN;
        } finally {
            if (source != null) {
                source.closeQuietly();
            }
        }
    }

    private static int flushEmptyOutput(OutputStream stdoutStream) {
        try {
            stdoutStream.flush();
            return 0;
        } catch (IOException e) {
            return RESULT_UNKNOWN;
        }
    }

    private int handleShellCheck(String arg, OutputStream stdoutStream) {
        ShizukuServiceRules.ShellCheckArgs parsed = ShizukuServiceRules.parseShellCheckArg(arg);
        if (parsed == null) {
            return RESULT_REJECTED;
        }
        String liveness = probeShellLiveness(
                parsed.pid, parsed.pgid, parsed.startTicks, parsed.bootId, readLiveBootId());
        try {
            stdoutStream.write((liveness + "\n").getBytes(StandardCharsets.US_ASCII));
            stdoutStream.flush();
            return 0;
        } catch (IOException e) {
            return RESULT_UNKNOWN;
        }
    }

    private int handleShellSignal(String arg) {
        ShizukuServiceRules.ShellSignalArgs parsed = ShizukuServiceRules.parseShellSignalArg(arg);
        if (parsed == null) {
            return RESULT_REJECTED;
        }
        if (!isPlainDirectoryPresent(shellRoot)) {
            return RESULT_REJECTED;
        }
        String dir = shellRoot + "/" + parsed.runId;
        if (!isPlainDirectoryPresent(dir)) {
            return RESULT_REJECTED;
        }
        if ("TERM".equals(parsed.signal)) {
            String reason = parsed.reason != null ? parsed.reason : "cancelled";
            if (!writeOwnedSmallFile(dir + "/reason",
                    (reason + "\n").getBytes(StandardCharsets.US_ASCII))) {
                return RESULT_UNKNOWN;
            }
            if (!writeOwnedSmallFile(dir + "/stop", new byte[0])) {
                return RESULT_UNKNOWN;
            }
        }
        int sig = "KILL".equals(parsed.signal) ? OsConstants.SIGKILL : OsConstants.SIGTERM;
        try {
            Os.kill(-parsed.pgid, sig);
            return 0;
        } catch (ErrnoException e) {
            if (e.errno == OsConstants.ESRCH) {
                return RESULT_ESRCH;
            }
            return RESULT_UNKNOWN;
        }
    }

    private int handleShellRemove(String runId) {
        if (!ShizukuServiceRules.isLowerUuid(runId)) {
            return RESULT_REJECTED;
        }
        int rootState = checkPlainDirectoryState(shellRoot);
        if (rootState == DIR_INVALID) {
            return RESULT_REJECTED;
        }
        if (rootState == DIR_MISSING) {
            return 0;
        }
        String dir = shellRoot + "/" + runId;
        int dirState = checkPlainDirectoryState(dir);
        if (dirState == DIR_INVALID) {
            return RESULT_REJECTED;
        }
        if (dirState == DIR_MISSING) {
            return 0;
        }
        return deleteDirectorySafely(new File(dir)) ? 0 : RESULT_UNKNOWN;
    }

    private static boolean deleteDirectorySafely(File directory) {
        String path = directory.getAbsolutePath();
        try {
            StructStat stat = Os.lstat(path);
            if (OsConstants.S_ISLNK(stat.st_mode)) {
                return false;
            }
            if (!OsConstants.S_ISDIR(stat.st_mode) || stat.st_uid != Process.myUid()) {
                return false;
            }
            String[] children = directory.list();
            if (children == null) {
                return false;
            }
            for (String child : children) {
                String childPath = path + "/" + child;
                StructStat childStat = Os.lstat(childPath);
                if (OsConstants.S_ISLNK(childStat.st_mode)) {
                    Os.remove(childPath);
                } else if (OsConstants.S_ISDIR(childStat.st_mode)) {
                    if (!deleteDirectorySafely(new File(childPath))) {
                        return false;
                    }
                } else {
                    Os.remove(childPath);
                }
            }
            Os.remove(path);
            return true;
        } catch (ErrnoException e) {
            return e.errno == OsConstants.ENOENT;
        }
    }

    private static String probeShellLiveness(int pid, int pgid, long startTicks,
            String recordedBootId, String liveBootId) {
        if (liveBootId == null || !ShizukuServiceRules.isLowerUuid(liveBootId)
                || recordedBootId == null || !ShizukuServiceRules.isLowerUuid(recordedBootId)) {
            return "unknown";
        }
        if (!liveBootId.equals(recordedBootId)) {
            return "gone";
        }

        FileReadResult leaderRead = readProcStatFile("/proc/" + pid + "/stat");
        if (leaderRead.status == READ_ERROR) {
            return "unknown";
        }
        if (leaderRead.status == READ_OK) {
            ShizukuServiceRules.ProcStat leaderStat =
                    ShizukuServiceRules.parseProcStat(leaderRead.text);
            if (leaderStat == null) {
                return "unknown";
            }
            if (leaderStat.state != 'Z' && leaderStat.state != 'X') {
                if (startTicks == 0L) {
                    return "unknown";
                }
                if (leaderStat.startTicks == startTicks && leaderStat.pgid == pgid) {
                    return "alive";
                }
            }
        }

        String[] entries = new File("/proc").list();
        if (entries == null) {
            return "unknown";
        }
        int selfUid = Process.myUid();
        boolean sawUnreadableSameUid = false;
        for (String entry : entries) {
            int entryPid = ShizukuServiceRules.parsePositiveInt(entry, Integer.MAX_VALUE);
            if (entryPid < 1) {
                continue;
            }
            FileReadResult read = readProcStatFile("/proc/" + entryPid + "/stat");
            if (read.status == READ_MISSING) {
                continue;
            }
            if (read.status == READ_ERROR) {
                if (isProcEntryPossiblySameUid("/proc/" + entryPid, selfUid)) {
                    sawUnreadableSameUid = true;
                }
                continue;
            }
            ShizukuServiceRules.ProcStat stat = ShizukuServiceRules.parseProcStat(read.text);
            if (stat == null || stat.state == 'Z' || stat.state == 'X') {
                continue;
            }
            if (stat.pgid != pgid) {
                continue;
            }
            if (entryPid == pid) {
                if (startTicks == 0L) {
                    return "unknown";
                }
                if (stat.startTicks != startTicks) {
                    continue;
                }
            } else if (startTicks > 0L && stat.startTicks < startTicks) {
                continue;
            }
            return "alive";
        }
        return sawUnreadableSameUid ? "unknown" : "gone";
    }

    private static boolean isProcEntryPossiblySameUid(String procDir, int selfUid) {
        try {
            StructStat stat = Os.lstat(procDir);
            return stat.st_uid == selfUid;
        } catch (ErrnoException e) {
            return e.errno != OsConstants.ENOENT && e.errno != OsConstants.ESRCH;
        }
    }

    private static String readLiveBootId() {
        FileReadResult read = readProcStatFile("/proc/sys/kernel/random/boot_id");
        if (read.status != READ_OK || read.text == null) {
            return null;
        }
        String trimmed = trimAscii(read.text).toLowerCase();
        return ShizukuServiceRules.isLowerUuid(trimmed) ? trimmed : null;
    }

    private static String readSingleLineProcFile(String path) {
        FileReadResult read = readProcStatFile(path);
        if (read.status != READ_OK || read.text == null) {
            return null;
        }
        String trimmed = trimAscii(read.text);
        if (trimmed.isEmpty() || trimmed.indexOf('\n') >= 0 || trimmed.indexOf('\r') >= 0) {
            return null;
        }
        return trimmed;
    }

    private static final int READ_OK = 0;
    private static final int READ_MISSING = 1;
    private static final int READ_ERROR = 2;

    private static final class FileReadResult {
        final int status;
        final String text;

        FileReadResult(int status, String text) {
            this.status = status;
            this.text = text;
        }
    }

    private static FileReadResult readProcStatFile(String path) {
        return readSmallFile(path, PROC_READ_LIMIT, false);
    }

    private static FileReadResult readBoundedRegularFile(String path, int maxBytes) {
        return readSmallFile(path, maxBytes, true);
    }

    private static FileReadResult readSmallFile(String path, int maxBytes, boolean requireOwnedRegular) {
        ManagedFdStream<FileInputStream> source = null;
        try {
            FileDescriptor fd;
            try {
                fd = Os.open(path, OsConstants.O_RDONLY | OsConstants.O_NOFOLLOW, 0);
            } catch (ErrnoException e) {
                if (e.errno == OsConstants.ENOENT || e.errno == OsConstants.ESRCH) {
                    return new FileReadResult(READ_MISSING, null);
                }
                return new FileReadResult(READ_ERROR, null);
            }
            try {
                source = ManagedFdStream.adopt(fd, new FileInputStream(fd), OS_FD_OPS);
            } catch (RuntimeException e) {
                ManagedFdStream.closeDescriptorQuietly(fd, OS_FD_OPS);
                return new FileReadResult(READ_ERROR, null);
            }
            if (requireOwnedRegular) {
                StructStat stat = Os.fstat(fd);
                if (!OsConstants.S_ISREG(stat.st_mode) || stat.st_uid != Process.myUid()) {
                    return new FileReadResult(READ_ERROR, null);
                }
            }
            FileInputStream input = source.stream();
            byte[] buffer = new byte[maxBytes + 1];
            int total = 0;
            while (total < buffer.length) {
                int read = input.read(buffer, total, buffer.length - total);
                if (read < 0) {
                    break;
                }
                total += read;
            }
            if (total > maxBytes) {
                return new FileReadResult(READ_ERROR, null);
            }
            return new FileReadResult(READ_OK, new String(buffer, 0, total, StandardCharsets.UTF_8));
        } catch (ErrnoException e) {
            if (e.errno == OsConstants.ENOENT || e.errno == OsConstants.ESRCH) {
                return new FileReadResult(READ_MISSING, null);
            }
            return new FileReadResult(READ_ERROR, null);
        } catch (IOException e) {
            return new FileReadResult(READ_ERROR, null);
        } finally {
            if (source != null) {
                source.closeQuietly();
            }
        }
    }

    private static boolean writeOwnedSmallFile(String path, byte[] data) {
        if (!plainFileOrAbsent(path)) {
            return false;
        }
        ManagedFdStream<FileOutputStream> sink = null;
        try {
            FileDescriptor fd;
            try {
                fd = Os.open(path,
                        OsConstants.O_WRONLY | OsConstants.O_CREAT | OsConstants.O_TRUNC
                                | OsConstants.O_NOFOLLOW,
                        0600);
            } catch (ErrnoException e) {
                return false;
            }
            try {
                sink = ManagedFdStream.adopt(fd, new FileOutputStream(fd), OS_FD_OPS);
            } catch (RuntimeException e) {
                ManagedFdStream.closeDescriptorQuietly(fd, OS_FD_OPS);
                return false;
            }
            StructStat stat = Os.fstat(fd);
            if (!OsConstants.S_ISREG(stat.st_mode) || stat.st_uid != Process.myUid()) {
                return false;
            }
            FileOutputStream output = sink.stream();
            if (data.length > 0) {
                output.write(data);
            }
            output.flush();
            output.getFD().sync();
            Os.chmod(path, 0600);
            return true;
        } catch (ErrnoException e) {
            return false;
        } catch (IOException e) {
            return false;
        } finally {
            if (sink != null) {
                sink.closeQuietly();
            }
        }
    }

    private boolean isExecutableRunnerReady() {
        try {
            StructStat stat = Os.lstat(shellRunner);
            return OsConstants.S_ISREG(stat.st_mode)
                    && !OsConstants.S_ISLNK(stat.st_mode)
                    && stat.st_uid == Process.myUid()
                    && (stat.st_mode & 0022) == 0
                    && (stat.st_mode & 0100) != 0
                    && stat.st_size >= 1L
                    && stat.st_size <= ShizukuServiceRules.MAX_SHELL_RUNNER_BYTES;
        } catch (ErrnoException e) {
            return false;
        }
    }

    private static boolean isPreparedCommandReady(String path) {
        try {
            StructStat stat = Os.lstat(path);
            return OsConstants.S_ISREG(stat.st_mode)
                    && !OsConstants.S_ISLNK(stat.st_mode)
                    && stat.st_uid == Process.myUid()
                    && (stat.st_mode & 0077) == 0
                    && stat.st_size >= 1L
                    && stat.st_size <= ShizukuServiceRules.MAX_SHELL_COMMAND_BYTES;
        } catch (ErrnoException e) {
            return false;
        }
    }

    private static boolean unlinkIfExists(String path) {
        try {
            Os.remove(path);
            return true;
        } catch (ErrnoException e) {
            return e.errno == OsConstants.ENOENT;
        }
    }

    private static final int DIR_PRESENT = 0;
    private static final int DIR_MISSING = 1;
    private static final int DIR_INVALID = 2;

    private static int checkPlainDirectoryState(String path) {
        try {
            StructStat stat = Os.lstat(path);
            if (OsConstants.S_ISDIR(stat.st_mode)
                    && !OsConstants.S_ISLNK(stat.st_mode)
                    && stat.st_uid == Process.myUid()
                    && (stat.st_mode & 0022) == 0) {
                return DIR_PRESENT;
            }
            return DIR_INVALID;
        } catch (ErrnoException e) {
            return e.errno == OsConstants.ENOENT ? DIR_MISSING : DIR_INVALID;
        }
    }

    private static boolean isPlainDirectoryPresent(String path) {
        return checkPlainDirectoryState(path) == DIR_PRESENT;
    }

    private static String trimAscii(String value) {
        int start = 0;
        int end = value.length();
        while (start < end && value.charAt(start) <= ' ') {
            start++;
        }
        while (end > start && value.charAt(end - 1) <= ' ') {
            end--;
        }
        return value.substring(start, end);
    }

    private static boolean ensurePlainDirectory(File directory, int mode) {
        String path = directory.getAbsolutePath();
        try {
            StructStat stat;
            try {
                stat = Os.lstat(path);
            } catch (ErrnoException e) {
                if (e.errno != OsConstants.ENOENT || !directory.mkdirs()) {
                    return false;
                }
                Os.chmod(path, mode);
                stat = Os.lstat(path);
            }
            return OsConstants.S_ISDIR(stat.st_mode)
                    && !OsConstants.S_ISLNK(stat.st_mode)
                    && stat.st_uid == Process.myUid()
                    && (stat.st_mode & 0022) == 0;
        } catch (ErrnoException e) {
            return false;
        }
    }

    private static boolean plainFileOrAbsent(String path) {
        try {
            StructStat stat = Os.lstat(path);
            return OsConstants.S_ISREG(stat.st_mode)
                    && !OsConstants.S_ISLNK(stat.st_mode)
                    && stat.st_uid == Process.myUid()
                    && (stat.st_mode & 0022) == 0;
        } catch (ErrnoException e) {
            return e.errno == OsConstants.ENOENT;
        }
    }

    private static byte[] sha256File(File file) throws IOException {
        MessageDigest digest = sha256();
        InputStream input = new FileInputStream(file);
        try {
            byte[] buffer = new byte[64 << 10];
            int read;
            while ((read = input.read(buffer)) >= 0) {
                if (read > 0) {
                    digest.update(buffer, 0, read);
                }
            }
        } finally {
            closeQuietly(input);
        }
        return digest.digest();
    }

    private static boolean digestMatches(byte[] actual, String expectedHex) {
        byte[] expected = expectedHex.getBytes(StandardCharsets.US_ASCII);
        byte[] encoded = hex(actual).getBytes(StandardCharsets.US_ASCII);
        return MessageDigest.isEqual(encoded, expected);
    }

    private static MessageDigest sha256() {
        try {
            return MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException("SHA-256 is unavailable");
        }
    }

    private static String hex(byte[] bytes) {
        char[] digits = "0123456789abcdef".toCharArray();
        char[] out = new char[bytes.length * 2];
        for (int i = 0; i < bytes.length; i++) {
            int value = bytes[i] & 0xFF;
            out[i * 2] = digits[value >>> 4];
            out[i * 2 + 1] = digits[value & 0x0F];
        }
        return new String(out);
    }

    private static String randomHex(int byteCount) {
        byte[] material = new byte[byteCount];
        new SecureRandom().nextBytes(material);
        return hex(material);
    }

    // --------------------------------------------------------------- U2 process

    private boolean stopHeldU2() {
        U2Runtime runtime;
        synchronized (u2Lock) {
            runtime = u2Runtime;
            u2Runtime = null;
        }
        return runtime == null || runtime.stop();
    }

    private static final class U2Runtime {
        final java.lang.Process process;
        final int port;
        // Retained only for the authenticated per-DOWN window short query.
        final String bearer;
        private final OutputStream stdin;
        private Thread stdoutThread;
        private Thread stderrThread;
        private Thread exitThread;
        volatile boolean exited;

        U2Runtime(java.lang.Process process, OutputStream stdin, int port, String bearer) {
            this.process = process;
            this.stdin = stdin;
            this.port = port;
            this.bearer = bearer;
        }

        void startDrains() {
            stdoutThread = drain(process.getInputStream(), "mu04-u2-stdout");
            stderrThread = drain(process.getErrorStream(), "mu04-u2-stderr");
            exitThread = new Thread(new Runnable() {
                @Override
                public void run() {
                    try {
                        process.waitFor();
                        exited = true;
                    } catch (InterruptedException e) {
                        Thread.currentThread().interrupt();
                    }
                }
            }, "mu04-u2-exit");
            exitThread.setDaemon(true);
            exitThread.start();
        }

        private static Thread drain(InputStream input, String name) {
            Thread thread = new Thread(new DiscardDrain(input), name);
            thread.setDaemon(true);
            thread.start();
            return thread;
        }

        boolean stop() {
            closeQuietly(stdin);
            boolean finished = exited;
            if (!finished) {
                try {
                    finished = process.waitFor(5000L, TimeUnit.MILLISECONDS);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                }
            }
            if (!finished) {
                process.destroyForcibly();
                try {
                    finished = process.waitFor(5000L, TimeUnit.MILLISECONDS);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                }
            }
            joinQuietly(stdoutThread, 1000L);
            joinQuietly(stderrThread, 1000L);
            boolean closed = (finished || exited) && !process.isAlive() && portClosed(port);
            closeQuietly(process.getInputStream());
            closeQuietly(process.getErrorStream());
            closeQuietly(process.getOutputStream());
            return (finished || exited) && closed;
        }

        private static boolean portClosed(int port) {
            if (port < 1 || port > 65535) {
                return true;
            }
            Socket socket = new Socket();
            try {
                socket.connect(new InetSocketAddress(
                        InetAddress.getByAddress(new byte[] {127, 0, 0, 1}), port), 300);
                return false;
            } catch (IOException e) {
                return true;
            } finally {
                closeQuietly(socket);
            }
        }
    }

    private static final class DiscardDrain implements Runnable {
        private final InputStream input;

        DiscardDrain(InputStream input) {
            this.input = input;
        }

        @Override
        public void run() {
            byte[] buffer = new byte[16 << 10];
            long total = 0L;
            try {
                while (total < AUX_DRAIN_LIMIT) {
                    int read = input.read(buffer, 0,
                            (int) Math.min(buffer.length, AUX_DRAIN_LIMIT - total));
                    if (read < 0) {
                        return;
                    }
                    total += read;
                }
            } catch (IOException ignored) {
                // The process outcome is checked through the process handle.
            } finally {
                closeQuietly(input);
            }
        }
    }

    private static String readBoundedLine(InputStream input, int limit, long timeoutMs)
            throws IOException, LineTooLongException {
        final Object lock = new Object();
        final String[] line = new String[1];
        final IOException[] ioFailure = new IOException[1];
        final LineTooLongException[] tooLong = new LineTooLongException[1];
        final boolean[] done = new boolean[1];

        Thread reader = new Thread(new Runnable() {
            @Override
            public void run() {
                java.io.ByteArrayOutputStream buffer = new java.io.ByteArrayOutputStream();
                try {
                    while (true) {
                        int value = input.read();
                        if (value < 0) {
                            break;
                        }
                        if (value == '\n') {
                            byte[] bytes = buffer.toByteArray();
                            int length = bytes.length;
                            if (length > 0 && bytes[length - 1] == '\r') {
                                length--;
                            }
                            synchronized (lock) {
                                line[0] = new String(bytes, 0, length, StandardCharsets.US_ASCII);
                                done[0] = true;
                                lock.notifyAll();
                            }
                            return;
                        }
                        if (buffer.size() >= limit) {
                            synchronized (lock) {
                                tooLong[0] = new LineTooLongException();
                                done[0] = true;
                                lock.notifyAll();
                            }
                            return;
                        }
                        buffer.write(value);
                    }
                    synchronized (lock) {
                        done[0] = true;
                        lock.notifyAll();
                    }
                } catch (IOException e) {
                    synchronized (lock) {
                        ioFailure[0] = e;
                        done[0] = true;
                        lock.notifyAll();
                    }
                }
            }
        }, "mu04-port-reader");
        reader.setDaemon(true);
        reader.start();

        long deadline = SystemClock.elapsedRealtime() + timeoutMs;
        synchronized (lock) {
            while (!done[0]) {
                long remaining = deadline - SystemClock.elapsedRealtime();
                if (remaining <= 0) {
                    return null;
                }
                try {
                    lock.wait(remaining);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    return null;
                }
            }
        }
        if (tooLong[0] != null) {
            throw tooLong[0];
        }
        if (ioFailure[0] != null) {
            throw ioFailure[0];
        }
        return line[0];
    }

    private static int parsePortReceipt(String line) {
        String prefix = "MU04U2 ";
        if (line == null || !line.startsWith(prefix)) {
            return -1;
        }
        String value = line.substring(prefix.length());
        if (value.isEmpty() || value.length() > 5) {
            return -1;
        }
        if (value.charAt(0) == '0') {
            return -1;
        }
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c < '0' || c > '9') {
                return -1;
            }
        }
        int port = Integer.parseInt(value);
        return port >= 1 && port <= 65535 ? port : -1;
    }

    private static final class LineTooLongException extends Exception {
        LineTooLongException() {
            super("line is too long", null, false, false);
        }
    }

    // ------------------------------------------------------------------ cleanup

    private static final ManagedFdStream.FdOps OS_FD_OPS = new ManagedFdStream.FdOps() {
        @Override
        public void close(FileDescriptor descriptor) throws IOException {
            try {
                Os.close(descriptor);
            } catch (ErrnoException e) {
                throw new IOException();
            }
        }
    };

    private static ManagedFdStream<FileOutputStream> openOwnedOutput(String path) {
        return openOwnedOutput(path,
                OsConstants.O_WRONLY | OsConstants.O_CREAT | OsConstants.O_EXCL
                        | OsConstants.O_NOFOLLOW);
    }

    private static ManagedFdStream<FileOutputStream> openOwnedOutput(String path, int flags) {
        FileDescriptor descriptor;
        try {
            descriptor = Os.open(path, flags, 0600);
        } catch (ErrnoException e) {
            return null;
        }
        try {
            return ManagedFdStream.adopt(descriptor, new FileOutputStream(descriptor), OS_FD_OPS);
        } catch (RuntimeException e) {
            ManagedFdStream.closeDescriptorQuietly(descriptor, OS_FD_OPS);
            return null;
        }
    }

    private static void closeQuietly(Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (IOException ignored) {
            // Best effort on an already unusable descriptor.
        }
    }
}
