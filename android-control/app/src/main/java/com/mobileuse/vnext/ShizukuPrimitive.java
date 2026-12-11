package com.mobileuse.vnext;

import android.os.ParcelFileDescriptor;
import android.os.RemoteException;

import com.mobileuse.vnext.shizuku.IShizukuUserService;
import com.mobileuse.vnext.shizuku.ShizukuServiceRules;

import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.concurrent.Callable;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.FutureTask;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.SynchronousQueue;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

/**
 * Executes one bridge request against the bound Shizuku user service.
 *
 * <p>Every primitive is preceded by a live server-side permission check. The
 * caller side of each {@code ParcelFileDescriptor} pipe reads and writes
 * concurrently with the Binder call, closes both ends, and classifies a stream
 * that reaches its cap as overflow. Boolean returns are authoritative: a false
 * push or stop is reported as {@code rejected}, never as ok. A start returns
 * the original port and is confirmed through {@code u2Port()} before it can be
 * reported as ok.
 */
final class ShizukuPrimitive {

    static final int MAX_UPLOAD = ShizukuBridgeRules.MAX_UPLOAD;
    // Per-kind budgets: normal run, verify, and shell ops ≤30 s, startU2 ≤30 s,
    // pushU2/pushArtifact ≤60 s. The bridge validates the same bounds first;
    // this is the execution-side backstop that keeps malformed frames away from Binder.
    private static final int MAX_RUN_TIMEOUT_MS = ShizukuBridgeRules.MAX_RUN_TIMEOUT_MS;
    private static final int MAX_START_TIMEOUT_MS = ShizukuBridgeRules.MAX_START_U2_TIMEOUT_MS;
    private static final int MAX_PUSH_TIMEOUT_MS = ShizukuBridgeRules.MAX_PUSH_TIMEOUT_MS;
    private static final int MAX_GESTURE_TIMEOUT_MS = ShizukuBridgeRules.MAX_GESTURE_TIMEOUT_MS;
    private static final ThreadPoolExecutor GESTURE_POOL = new ThreadPoolExecutor(
            1, 1, 30L, TimeUnit.SECONDS, new SynchronousQueue<Runnable>(),
            new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "mu04-gesture");
                    thread.setDaemon(true);
                    return thread;
                }
            });
    private static final int MAX_STDOUT = 8 << 20;
    private static final int MAX_STDERR = 64 << 10;
    private static final int MAX_SCREENSHOT = 24 << 20;
    private static final int CHUNK = 64 * 1024;
    // A bounded reader starts small but not at 32 bytes: an uncompressed
    // screenshot grows this buffer to ~16 MiB, so a larger initial capacity
    // removes most doubling copies without reserving the full 24 MiB cap.
    private static final byte[] EMPTY = new byte[0];
    private static final long READ_GRACE_MS = 3000L;

    private ShizukuPrimitive() {
    }

    static final class Result {
        String status = "unknown";
        Integer exitCode;
        Integer exitZero;
        Integer exitSeven;
        int port;
        int uid = -1;
        byte[] stdout = EMPTY;
        byte[] stderr = EMPTY;
        // Actual payload lengths inside stdout/stderr; -1 means the byte
        // array length is authoritative (manually constructed results).
        int stdoutLength = -1;
        int stderrLength = -1;
        boolean permissionLost;
    }

    static Result execute(ShizukuUserServiceSession session, String kind, int timeoutMs,
            int expectedUid, String command, String sfid, String bearer, byte[] upload,
            DisplayInputGuard displayInputGuard, ParcelFileDescriptor gestureCancel) {
        Result result = new Result();

        if (!validTimeout(kind, timeoutMs)) {
            result.status = "unknown";
            return result;
        }
        Boolean permission = session.checkServerPermission();
        if (permission == null) {
            result.status = "unknown";
            result.permissionLost = true;
            return result;
        }
        if ("check_permission".equals(kind) || !permission.booleanValue()) {
            result.uid = session.boundUid();
            result.permissionLost = !permission.booleanValue();
            if (result.uid >= 0 && result.uid == expectedUid) {
                result.status = result.permissionLost ? "rejected" : "ok";
            }
            return result;
        }
        IShizukuUserService service = session.acquire();
        if (service == null) {
            return result;
        }
        result.uid = uidOf(service);
        if (result.uid < 0 || result.uid != expectedUid) {
            return result;
        }
        if ("command".equals(kind) && !displayInputAllowed(command, displayInputGuard)) {
            result.status = "rejected";
            return result;
        }

        if ("verify".equals(kind)) {
            verify(service, timeoutMs, result);
        } else if ("command".equals(kind)) {
            runOnce(service, "command", command, timeoutMs, MAX_STDOUT, MAX_STDERR, result);
        } else if ("screenshot".equals(kind)) {
            runOnce(service, "screenshot", sfid, timeoutMs, MAX_SCREENSHOT, MAX_STDERR, result);
        } else if ("push_u2".equals(kind)) {
            push(service, upload, timeoutMs, result);
        } else if ("start_u2".equals(kind)) {
            start(service, bearer, timeoutMs, result);
            if ("ok".equals(result.status)) {
                session.noteWrapperStarted(result.port);
            }
        } else if ("stop_u2".equals(kind)) {
            stop(service, result);
            // Any explicit stop path disables the unexpected-exit watch; a false
            // boolean is a controlled rejection, never an accidental disconnect.
            session.noteWrapperStopped();
        } else if ("check_force_stop".equals(kind)) {
            checkForceStop(service, command, result);
        } else if ("push_artifact".equals(kind)) {
            pushArtifact(service, command, upload, timeoutMs, result);
        } else if ("shell_prepare".equals(kind)) {
            shellPrepare(service, command, upload, timeoutMs, result);
        } else if ("shell_start".equals(kind)) {
            runShellAction(service, "start", command, timeoutMs, result);
        } else if ("shell_inspect".equals(kind)) {
            runShellAction(service, "inspect", command, timeoutMs, result);
        } else if ("shell_read_output".equals(kind)) {
            runShellAction(service, "read_output", command, timeoutMs, result);
        } else if ("shell_terminate".equals(kind)) {
            ShizukuBridgeRules.ShellTerminateAction action =
                    ShizukuBridgeRules.resolveShellTerminateAction(command);
            if (action == null) {
                result.status = "rejected";
            } else {
                runShellAction(service, action.op, action.arg, timeoutMs, result);
            }
        } else if ("shell_remove".equals(kind)) {
            runShellAction(service, "remove", command, timeoutMs, result);
        } else if ("gesture".equals(kind)) {
            gesture(service, command, timeoutMs, gestureCancel, result);
        }
        return result;
    }

    private static void verify(IShizukuUserService service, int timeoutMs, Result result) {
        Run zero = run(service, "probe", "0", timeoutMs, MAX_STDOUT, MAX_STDERR);
        if (zero.error) {
            result.status = "unknown";
            return;
        }
        result.exitZero = Integer.valueOf(zero.exit);
        Run seven = run(service, "probe", "7", timeoutMs, MAX_STDOUT, MAX_STDERR);
        if (seven.error) {
            result.status = "unknown";
            return;
        }
        result.exitSeven = Integer.valueOf(seven.exit);
        if (zero.overflow || seven.overflow || zero.exit == -3 || seven.exit == -3) {
            result.status = "overflow";
            return;
        }
        if (zero.exit == -1 || seven.exit == -1) {
            result.status = "rejected";
            return;
        }
        result.status = zero.exit == 0 && seven.exit == 7 ? "ok" : "unknown";
    }

    private static void runOnce(IShizukuUserService service, String kind, String argument,
            int timeoutMs, int stdoutCap, int stderrCap, Result result) {
        Run run = run(service, kind, argument, timeoutMs, stdoutCap, stderrCap);
        if ("screenshot".equals(kind)
                && ShizukuBridgeRules.isScreenshotTimeout(run.exit, run.timedOut)) {
            // Screenshot-only timeout fact. The reply carries no payload, so
            // the Go side can map it to its own deadline instead of guessing.
            result.status = ShizukuBridgeRules.STATUS_TIMEOUT;
            return;
        }
        applyRunResult(run, result);
    }

    private static void runShellAction(IShizukuUserService service, String op, String argument,
            int timeoutMs, Result result) {
        Run run = executeWithPipes(timeoutMs, MAX_STDOUT, MAX_STDERR, new PipeCall() {
            @Override
            public int call(ParcelFileDescriptor stdout, ParcelFileDescriptor stderr)
                    throws RemoteException {
                return service.shellAction(op, argument == null ? "" : argument,
                        timeoutMs, stdout, stderr);
            }
        });
        applyRunResult(run, result);
    }

    private static void applyRunResult(Run run, Result result) {
        if (run.error) {
            result.status = "unknown";
            return;
        }
        if (run.overflow || run.exit == -3) {
            result.status = "overflow";
            return;
        }
        if (run.exit == -1) {
            result.status = "rejected";
            return;
        }
        if (run.exit < 0 || run.exit > 255) {
            result.status = "unknown";
            return;
        }
        result.status = "ok";
        result.exitCode = Integer.valueOf(run.exit);
        result.stdout = run.stdout;
        result.stderr = run.stderr;
        result.stdoutLength = run.stdoutLength;
        result.stderrLength = run.stderrLength;
    }

    private static void checkForceStop(IShizukuUserService service, String command, Result result) {
        int targetUserId = ShizukuBridgeRules.parseForceStopUserId(command);
        if (targetUserId < 0) {
            result.status = "rejected";
            return;
        }
        int outcome;
        try {
            outcome = service.checkForceStopPermission(targetUserId);
        } catch (RemoteException error) {
            result.status = "unknown";
            return;
        } catch (RuntimeException error) {
            result.status = "unknown";
            return;
        }
        if (outcome == 0 || outcome == 1) {
            result.status = "ok";
            result.exitCode = Integer.valueOf(outcome);
        } else if (outcome == -1) {
            result.status = "rejected";
        } else {
            result.status = "unknown";
        }
    }

    private static void push(final IShizukuUserService service, byte[] upload, int timeoutMs,
            Result result) {
        int rc = streamUpload("shizuku-push-u2", upload, timeoutMs, new UploadCall() {
            @Override
            public int accept(ParcelFileDescriptor readSide, int size) throws RemoteException {
                return service.pushU2(readSide, size) ? 0 : -1;
            }
        });
        result.status = rc == 0 ? "ok" : (rc == -1 ? "rejected" : "unknown");
    }

    private static void pushArtifact(final IShizukuUserService service, final String target,
            byte[] upload, int timeoutMs, Result result) {
        if (target == null || upload == null) {
            result.status = "rejected";
            return;
        }
        int rc = streamUpload("shizuku-push-artifact", upload, timeoutMs, new UploadCall() {
            @Override
            public int accept(ParcelFileDescriptor readSide, int size) throws RemoteException {
                return service.pushArtifact(target, readSide, size) ? 0 : -1;
            }
        });
        result.status = rc == 0 ? "ok" : (rc == -1 ? "rejected" : "unknown");
    }

    private static void shellPrepare(final IShizukuUserService service, final String runId,
            byte[] upload, int timeoutMs, Result result) {
        if (runId == null || upload == null || upload.length == 0) {
            result.status = "rejected";
            return;
        }
        int rc = streamUpload("shizuku-shell-prepare", upload, timeoutMs, new UploadCall() {
            @Override
            public int accept(ParcelFileDescriptor readSide, int size) throws RemoteException {
                return service.shellPrepare(runId, readSide, size);
            }
        });
        if (rc == 0) {
            result.status = "ok";
            result.exitCode = Integer.valueOf(0);
        } else if (rc == -1) {
            result.status = "rejected";
        } else {
            result.status = "unknown";
        }
    }

    private interface UploadCall {
        int accept(ParcelFileDescriptor readSide, int size) throws RemoteException;
    }

    private static int streamUpload(String threadName, final byte[] upload, int timeoutMs,
            UploadCall call) {
        final byte[] payload = upload == null ? EMPTY : upload;
        ParcelFileDescriptor[] pipe = null;
        final boolean[] writerFailed = new boolean[1];
        Thread writer = null;
        int rc = -2;
        try {
            pipe = ParcelFileDescriptor.createPipe();
            final ParcelFileDescriptor writeSide = pipe[1];
            writer = new Thread(new Runnable() {
                @Override
                public void run() {
                    FileOutputStream output = null;
                    try {
                        output = new FileOutputStream(writeSide.getFileDescriptor());
                        if (payload.length > 0) {
                            output.write(payload);
                        }
                        output.flush();
                    } catch (IOException error) {
                        writerFailed[0] = true;
                    } finally {
                        closeQuietly(output);
                        closeQuietly(writeSide);
                    }
                }
            }, threadName);
            writer.setDaemon(true);
            writer.start();

            try {
                rc = call.accept(pipe[0], payload.length);
            } catch (RemoteException error) {
                closeQuietly(pipe[1]);
                return -2;
            } catch (RuntimeException error) {
                closeQuietly(pipe[1]);
                return -2;
            }
            if (rc != 0) {
                closeQuietly(pipe[1]);
            }
            return rc;
        } catch (IOException error) {
            return -2;
        } finally {
            if (writer != null) {
                try {
                    writer.join((long) timeoutMs + READ_GRACE_MS);
                } catch (InterruptedException interrupted) {
                    Thread.currentThread().interrupt();
                }
                if (writer.isAlive()) {
                    closeQuietly(pipe == null ? null : pipe[1]);
                    writerFailed[0] = true;
                }
            }
            closeQuietly(pipe == null ? null : pipe[0]);
            if (writerFailed[0] && rc == 0) {
                rc = -2;
            }
        }
    }

    private static void start(IShizukuUserService service, String bearer, int timeoutMs,
            Result result) {
        int started;
        try {
            started = service.startU2(bearer == null ? "" : bearer, timeoutMs);
        } catch (RemoteException error) {
            result.status = "unknown";
            return;
        } catch (RuntimeException error) {
            result.status = "unknown";
            return;
        }
        if (started < 1 || started > 65535) {
            result.status = "rejected";
            return;
        }
        result.port = started;
        int confirmed;
        try {
            confirmed = service.u2Port();
        } catch (Throwable error) {
            // The start receipt remains the original successful port.
            result.status = "ok";
            return;
        }
        result.status = confirmed == started ? "ok" : "unknown";
    }

    private static void stop(IShizukuUserService service, Result result) {
        try {
            result.status = service.stopU2() ? "ok" : "rejected";
        } catch (RemoteException error) {
            result.status = "unknown";
        } catch (RuntimeException error) {
            result.status = "unknown";
        }
    }

    /**
     * One managed gesture. Capability is queried before the execution
     * transaction so an old service rejects in the proven-zero-dispatch
     * branch. The service returns 0 completed, -1 not dispatched and -2
     * unknown; every other value or a Binder failure stays unknown.
     */
    private static void gesture(IShizukuUserService service, String request, int timeoutMs,
            ParcelFileDescriptor cancel, Result result) {
        if (request == null || cancel == null) {
            result.status = "rejected";
            return;
        }
        int capability;
        try {
            capability = service.gestureCapability();
        } catch (RemoteException error) {
            // No execution transaction was sent, so this is a proven zero
            // dispatch rather than an unknown outcome.
            result.status = "rejected";
            return;
        } catch (RuntimeException error) {
            result.status = "rejected";
            return;
        }
        if (capability != 1) {
            result.status = "rejected";
            return;
        }
        // The AIDL call runs on a bounded daemon thread. The bridge worker
        // waits at most the request budget, so a blocked system injection can
        // never pin the single bridge executor; the cancel pipe closes the
        // round and the service checks it before its next event.
        final IShizukuUserService target = service;
        FutureTask<Integer> task = new FutureTask<Integer>(new Callable<Integer>() {
            @Override
            public Integer call() throws Exception {
                return target.gesture(request, timeoutMs, cancel);
            }
        });
        try {
            GESTURE_POOL.execute(task);
        } catch (RejectedExecutionException error) {
            result.status = "unknown";
            return;
        }
        int outcome;
        try {
            outcome = task.get(timeoutMs + 50L, TimeUnit.MILLISECONDS);
        } catch (TimeoutException error) {
            result.status = "unknown";
            return;
        } catch (InterruptedException error) {
            Thread.currentThread().interrupt();
            result.status = "unknown";
            return;
        } catch (ExecutionException error) {
            result.status = "unknown";
            return;
        }
        if (outcome == 0) {
            result.status = "ok";
            result.exitCode = Integer.valueOf(0);
        } else if (outcome == -1) {
            result.status = "rejected";
        } else {
            result.status = "unknown";
        }
    }

    private static int uidOf(IShizukuUserService service) {
        try {
            int uid = service.uid();
            return ShizukuServiceRules.isTrustedUid(uid) ? uid : -1;
        } catch (RemoteException | RuntimeException error) {
            return -1;
        }
    }

    /**
     * Only {@code input -d <positive>} needs an active display attempt. A
     * missing guard rejects every positive ID; {@code -d 0} and every other
     * command shape stay on their existing paths.
     */
    private static boolean displayInputAllowed(String command, DisplayInputGuard guard) {
        int displayId = displayIdForCommand(command);
        if (displayId <= 0) {
            return true;
        }
        return guard != null && guard.acceptsDisplayInput(displayId);
    }

    private static int displayIdForCommand(String command) {
        if (command == null || !command.startsWith("input -d ")) {
            return 0;
        }
        int tokenEnd = command.indexOf(' ', 9);
        String token = tokenEnd < 0 ? command.substring(9) : command.substring(9, tokenEnd);
        if (token.isEmpty() || token.length() > 9) {
            return 0;
        }
        int value = 0;
        for (int i = 0; i < token.length(); i++) {
            char character = token.charAt(i);
            if (character < '0' || character > '9') {
                return 0;
            }
            value = value * 10 + (character - '0');
        }
        return value;
    }

    private static boolean validTimeout(String kind, int timeoutMs) {
        if (timeoutMs < 1) {
            return false;
        }
        if ("start_u2".equals(kind)) {
            return timeoutMs <= MAX_START_TIMEOUT_MS;
        }
        if ("push_u2".equals(kind) || "push_artifact".equals(kind)) {
            return timeoutMs <= MAX_PUSH_TIMEOUT_MS;
        }
        if ("gesture".equals(kind)) {
            return timeoutMs <= MAX_GESTURE_TIMEOUT_MS;
        }
        return timeoutMs <= MAX_RUN_TIMEOUT_MS;
    }

    private interface PipeCall {
        int call(ParcelFileDescriptor stdout, ParcelFileDescriptor stderr) throws RemoteException;
    }

    private static Run run(final IShizukuUserService service, final String kind,
            final String argument, final int timeoutMs, int stdoutCap, int stderrCap) {
        return executeWithPipes(timeoutMs, stdoutCap, stderrCap, new PipeCall() {
            @Override
            public int call(ParcelFileDescriptor stdout, ParcelFileDescriptor stderr)
                    throws RemoteException {
                return service.run(kind, argument == null ? "" : argument,
                        timeoutMs, stdout, stderr);
            }
        });
    }

    private static final ThreadPoolExecutor STREAM_POOL = new ThreadPoolExecutor(
            0, 8, 30L, TimeUnit.SECONDS, new SynchronousQueue<Runnable>(), new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "shizuku-stream");
                    thread.setDaemon(true);
                    return thread;
                }
            });

    private static Run executeWithPipes(int timeoutMs, int stdoutCap, int stderrCap,
            PipeCall pipeCall) {
        Run outcome = new Run();
        ParcelFileDescriptor[] stdoutPipe = null;
        ParcelFileDescriptor[] stderrPipe = null;
        StreamReader stdoutReader = null;
        StreamReader stderrReader = null;
        try {
            stdoutPipe = ParcelFileDescriptor.createPipe();
            stderrPipe = ParcelFileDescriptor.createPipe();
            stdoutReader = new StreamReader(stdoutPipe[0], stdoutCap);
            stderrReader = new StreamReader(stderrPipe[0], stderrCap);
            stdoutReader.start();
            stderrReader.start();

            int exit;
            try {
                exit = pipeCall.call(stdoutPipe[1], stderrPipe[1]);
            } catch (RemoteException error) {
                outcome.error = true;
                exit = -2;
            } catch (RuntimeException error) {
                outcome.error = true;
                exit = -2;
            } finally {
                closeQuietly(stdoutPipe[1]);
                closeQuietly(stderrPipe[1]);
            }
            outcome.exit = exit;

            boolean stdoutDone = stdoutReader.await((long) timeoutMs + READ_GRACE_MS);
            boolean stderrDone = stderrReader.await((long) timeoutMs + READ_GRACE_MS);
            outcome.overflow = stdoutReader.overflow() || stderrReader.overflow();
            // Only read the buffers after the latch proved the producer ended;
            // a timed-out reader may still be writing and the result is unknown.
            outcome.timedOut = stdoutReader.timedOut || stderrReader.timedOut;
            if (stdoutDone) {
                outcome.stdout = stdoutReader.buffer.array();
                outcome.stdoutLength = stdoutReader.buffer.length();
            }
            if (stderrDone) {
                outcome.stderr = stderrReader.buffer.array();
                outcome.stderrLength = stderrReader.buffer.length();
            }
            if (!stdoutDone || !stderrDone) {
                outcome.error = true;
            }
            return outcome;
        } catch (RejectedExecutionException error) {
            outcome.error = true;
            return outcome;
        } catch (IOException error) {
            outcome.error = true;
            return outcome;
        } finally {
            closeQuietly(stdoutPipe == null ? null : stdoutPipe[1]);
            closeQuietly(stderrPipe == null ? null : stderrPipe[1]);
            if (stdoutReader != null) {
                stdoutReader.close();
            } else if (stdoutPipe != null) {
                closeQuietly(stdoutPipe[0]);
            }
            if (stderrReader != null) {
                stderrReader.close();
            } else if (stderrPipe != null) {
                closeQuietly(stderrPipe[0]);
            }
        }
    }

    private static final class Run {
        int exit = -2;
        boolean error;
        boolean overflow;
        boolean timedOut;
        byte[] stdout = EMPTY;
        int stdoutLength;
        byte[] stderr = EMPTY;
        int stderrLength;
    }

    private static final class StreamReader implements Runnable {
        private final ParcelFileDescriptor readSide;
        private final InputStream input;
        private final ShizukuBridgeRules.StreamBuffer buffer;
        private boolean timedOut;
        private final CountDownLatch done = new CountDownLatch(1);
        private volatile boolean overflow;
        private volatile boolean closed;

        StreamReader(ParcelFileDescriptor readSide, int cap) throws IOException {
            this.readSide = readSide;
            this.buffer = new ShizukuBridgeRules.StreamBuffer(cap);
            this.input = new FileInputStream(readSide.getFileDescriptor());
        }

        void start() {
            STREAM_POOL.execute(this);
        }

        @Override
        public void run() {
            byte[] chunk = new byte[CHUNK];
            try {
                while (true) {
                    int read = input.read(chunk, 0, Math.min(chunk.length, buffer.readLimit()));
                    if (read < 0) {
                        break;
                    }
                    if (!buffer.append(chunk, read)) {
                        overflow = true;
                        break;
                    }
                }
            } catch (IOException ignored) {
                // A closed read side or peer failure ends the stream; bytes stay bounded.
            } finally {
                close();
                done.countDown();
            }
        }

        boolean await(long timeoutMs) {
            try {
                if (done.await(timeoutMs, TimeUnit.MILLISECONDS)) {
                    return true;
                }
                timedOut = true;
            } catch (InterruptedException interrupted) {
                Thread.currentThread().interrupt();
            }
            close();
            try {
                return done.await(500L, TimeUnit.MILLISECONDS);
            } catch (InterruptedException interrupted) {
                Thread.currentThread().interrupt();
                return false;
            }
        }

        void close() {
            if (closed) {
                return;
            }
            closed = true;
            closeQuietly(input);
            closeQuietly(readSide);
        }

        boolean overflow() {
            return overflow;
        }

    }

    private static void closeQuietly(java.io.Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (Throwable ignored) {
            // The descriptor is already unusable or owned by the other side.
        }
    }
}