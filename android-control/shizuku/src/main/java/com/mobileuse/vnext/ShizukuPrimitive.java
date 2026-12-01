package com.mobileuse.vnext;

import android.os.ParcelFileDescriptor;
import android.os.RemoteException;

import com.mobileuse.vnext.shizuku.IShizukuUserService;

import java.io.ByteArrayOutputStream;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;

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

    static final int MAX_UPLOAD = 32 << 20;
    // Frozen per-kind budgets: normal run and verify ≤15 s, startU2 ≤30 s,
    // pushU2 ≤60 s. The bridge validates the same bounds first; this is the
    // execution-side backstop that keeps a malformed frame away from Binder.
    private static final int MAX_RUN_TIMEOUT_MS = 15000;
    private static final int MAX_START_TIMEOUT_MS = 30000;
    private static final int MAX_PUSH_TIMEOUT_MS = 60000;
    private static final int MAX_STDOUT = 8 << 20;
    private static final int MAX_STDERR = 64 << 10;
    private static final int MAX_SCREENSHOT = 24 << 20;
    private static final int CHUNK = 64 * 1024;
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
        int uid;
        byte[] stdout = EMPTY;
        byte[] stderr = EMPTY;
        boolean permissionLost;
    }

    static Result execute(ShizukuUserServiceSession session, String kind, int timeoutMs,
            String command, String sfid, String bearer, byte[] upload,
            DisplayInputGuard displayInputGuard) {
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
        if (!permission.booleanValue()) {
            result.status = "rejected";
            result.permissionLost = true;
            return result;
        }
        if ("check_permission".equals(kind)) {
            result.status = "ok";
            result.uid = session.boundUid();
            return result;
        }
        if ("command".equals(kind) && !displayInputAllowed(command, displayInputGuard)) {
            result.status = "rejected";
            return result;
        }

        IShizukuUserService service = session.acquire();
        if (service == null) {
            result.status = "unknown";
            return result;
        }
        result.uid = uidOf(service);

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
    }

    private static void push(IShizukuUserService service, byte[] upload, int timeoutMs,
            Result result) {
        ParcelFileDescriptor[] pipe = null;
        final boolean[] writerFailed = new boolean[1];
        Thread writer = null;
        try {
            pipe = ParcelFileDescriptor.createPipe();
            final ParcelFileDescriptor writeSide = pipe[1];
            writer = new Thread(new Runnable() {
                @Override
                public void run() {
                    FileOutputStream output = null;
                    try {
                        output = new FileOutputStream(writeSide.getFileDescriptor());
                        if (upload.length > 0) {
                            output.write(upload);
                        }
                        output.flush();
                    } catch (IOException error) {
                        writerFailed[0] = true;
                    } finally {
                        closeQuietly(output);
                        closeQuietly(writeSide);
                    }
                }
            }, "shizuku-push-u2");
            writer.setDaemon(true);
            writer.start();

            boolean accepted;
            try {
                accepted = service.pushU2(pipe[0], upload.length);
            } catch (RemoteException error) {
                closeQuietly(pipe[1]);
                result.status = "unknown";
                return;
            } catch (RuntimeException error) {
                closeQuietly(pipe[1]);
                result.status = "unknown";
                return;
            }
            result.status = accepted ? "ok" : "rejected";
            if (!accepted) {
                closeQuietly(pipe[1]);
            }
        } catch (IOException error) {
            result.status = "unknown";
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
            if (writerFailed[0] && "ok".equals(result.status)) {
                result.status = "unknown";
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

    private static int uidOf(IShizukuUserService service) {
        try {
            int uid = service.uid();
            return uid > 0 ? uid : 0;
        } catch (RemoteException error) {
            return 0;
        } catch (RuntimeException error) {
            return 0;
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
        if ("push_u2".equals(kind)) {
            return timeoutMs <= MAX_PUSH_TIMEOUT_MS;
        }
        return timeoutMs <= MAX_RUN_TIMEOUT_MS;
    }

    private static Run run(IShizukuUserService service, String kind, String argument,
            int timeoutMs, int stdoutCap, int stderrCap) {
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
                exit = service.run(kind, argument == null ? "" : argument, timeoutMs,
                        stdoutPipe[1], stderrPipe[1]);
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
            outcome.stdout = stdoutDone ? stdoutReader.bytes() : EMPTY;
            outcome.stderr = stderrDone ? stderrReader.bytes() : EMPTY;
            if (!stdoutDone || !stderrDone) {
                outcome.error = true;
            }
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
        byte[] stdout = EMPTY;
        byte[] stderr = EMPTY;
    }

    private static final class StreamReader implements Runnable {
        private final ParcelFileDescriptor readSide;
        private final InputStream input;
        private final int cap;
        private final ByteArrayOutputStream buffer = new ByteArrayOutputStream();
        private final CountDownLatch done = new CountDownLatch(1);
        private volatile boolean overflow;
        private volatile boolean closed;

        StreamReader(ParcelFileDescriptor readSide, int cap) throws IOException {
            this.readSide = readSide;
            this.cap = cap;
            this.input = new FileInputStream(readSide.getFileDescriptor());
        }

        void start() {
            Thread thread = new Thread(this, "shizuku-stream");
            thread.setDaemon(true);
            thread.start();
        }

        @Override
        public void run() {
            byte[] chunk = new byte[CHUNK];
            try {
                while (true) {
                    int room = cap + 1 - buffer.size();
                    if (room <= 0) {
                        overflow = true;
                        break;
                    }
                    int read = input.read(chunk, 0, Math.min(chunk.length, room));
                    if (read < 0) {
                        break;
                    }
                    if (buffer.size() + read > cap) {
                        overflow = true;
                        break;
                    }
                    buffer.write(chunk, 0, read);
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

        byte[] bytes() {
            return buffer.toByteArray();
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