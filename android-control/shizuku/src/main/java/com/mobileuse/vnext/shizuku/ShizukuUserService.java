package com.mobileuse.vnext.shizuku;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.os.Binder;
import android.os.ParcelFileDescriptor;
import android.os.Process;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;

import java.io.Closeable;
import java.io.File;
import java.io.FileDescriptor;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.security.SecureRandom;
import java.util.concurrent.TimeUnit;
import java.util.regex.Pattern;

/**
 * UID 2000 user service for the Shizuku 04 device backend.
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

    private static final String U2_DIRECTORY = "/data/local/tmp/mobile-use-vnext-shizuku";
    private static final String U2_JAR = U2_DIRECTORY + "/u2.jar";
    private static final long U2_JAR_BYTES = 3306229L;
    private static final String U2_JAR_SHA256 =
            "28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3";

    private static final int MAX_RUN_TIMEOUT_MS = 15000;
    private static final int MAX_START_TIMEOUT_MS = 30000;
    private static final int STDOUT_LIMIT = 8 << 20;
    private static final int STDERR_LIMIT = 64 << 10;
    private static final int SCREENSHOT_LIMIT = 24 << 20;
    private static final int PROBE_LIMIT = 4096;
    private static final int MAX_PORT_LINE = 64;
    private static final int AUX_DRAIN_LIMIT = 64 << 10;

    private static final int RESULT_REJECTED = -1;
    private static final int RESULT_UNKNOWN = -2;
    private static final int RESULT_OVERFLOW = -3;

    private static final int MAX_COORDINATE = 1000000;
    private static final int MIN_SWIPE_MS = 50;
    private static final int MAX_SWIPE_MS = 2000;
    // 执行侧只做有界格式白名单：0 保持 04 的主屏行为，正 ID 的实际授权由
    // App 执行代理的活动尝试记录决定；这里不接受超过 9999 的显示 ID。
    private static final int MAX_INPUT_DISPLAY_ID = 9999;

    private static final Pattern TOKEN_PATTERN = Pattern.compile("^[0-9a-f]{64}$");
    private static final Pattern DECIMAL_PATTERN = Pattern.compile("^[0-9]{1,20}$");
    private static final Pattern KEY_PATTERN = Pattern.compile("^[A-Z0-9_]{1,64}$");

    private final int appUid;
    private final String appApkPath;

    private final Object u2Lock = new Object();
    private U2Runtime u2Runtime;

    /** Shizuku API v13 constructor. Shizuku supplies the package Context. */
    public ShizukuUserService(Context context) {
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
        if ("command".equals(kind)) {
            String[] argv = parseCommand(arg);
            if (argv == null) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            return runProcess(argv, timeoutMs, stdout, stderr, STDOUT_LIMIT, STDERR_LIMIT);
        }
        if ("screenshot".equals(kind)) {
            String[] argv = parseScreenshot(arg);
            if (argv == null) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            return runProcess(argv, timeoutMs, stdout, stderr, SCREENSHOT_LIMIT, STDERR_LIMIT);
        }
        if ("probe".equals(kind)) {
            String[] argv = parseProbe(arg);
            if (argv == null) {
                closeQuietly(stdout);
                closeQuietly(stderr);
                return RESULT_REJECTED;
            }
            return runProcess(argv, timeoutMs, stdout, stderr, PROBE_LIMIT, PROBE_LIMIT);
        }
        closeQuietly(stdout);
        closeQuietly(stderr);
        return RESULT_REJECTED;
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
                builder.environment().put("CLASSPATH", appApkPath + ":" + U2_JAR);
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

            U2Runtime runtime = new U2Runtime(process, stdin, port);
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

    private static String[] parseCommand(String command) {
        if (command.equals("getprop ro.product.model")) {
            return argv("/system/bin/getprop", "ro.product.model");
        }
        if (command.equals("getprop ro.build.version.release")) {
            return argv("/system/bin/getprop", "ro.build.version.release");
        }
        if (command.equals("getprop ro.build.version.sdk")) {
            return argv("/system/bin/getprop", "ro.build.version.sdk");
        }
        if (command.equals("getprop ro.serialno")) {
            return argv("/system/bin/getprop", "ro.serialno");
        }
        if (command.equals("wm size")) {
            return argv("/system/bin/wm", "size");
        }
        if (command.equals("wm density")) {
            return argv("/system/bin/wm", "density");
        }
        if (command.equals("cat /proc/sys/kernel/random/boot_id")) {
            return argv("/system/bin/cat", "/proc/sys/kernel/random/boot_id");
        }
        if (command.equals("dumpsys SurfaceFlinger --display-id")) {
            return argv("/system/bin/dumpsys", "SurfaceFlinger", "--display-id");
        }
        if (command.equals("dumpsys display")) {
            return argv("/system/bin/dumpsys", "display");
        }
        if (command.equals("dumpsys window displays")) {
            return argv("/system/bin/dumpsys", "window", "displays");
        }
        if (command.equals("dumpsys activity activities")) {
            return argv("/system/bin/dumpsys", "activity", "activities");
        }
        if (command.equals("sha256sum " + U2_JAR)
                || command.equals("sha256sum '" + U2_JAR + "'")) {
            return argv("/system/bin/sha256sum", U2_JAR);
        }
        return parseInput(command);
    }

    private static String[] parseInput(String command) {
        String[] parts = command.split(" ", -1);
        if (parts.length < 5 || !"input".equals(parts[0]) || !"-d".equals(parts[1])
                || parseDisplayId(parts[2]) < 0) {
            return null;
        }
        if ("tap".equals(parts[3]) && parts.length == 6) {
            if (!validCoordinate(parts[4]) || !validCoordinate(parts[5])) {
                return null;
            }
            return argv("/system/bin/input", "-d", parts[2], "tap", parts[4], parts[5]);
        }
        if ("swipe".equals(parts[3]) && parts.length == 9) {
            if (!validCoordinate(parts[4]) || !validCoordinate(parts[5])
                    || !validCoordinate(parts[6]) || !validCoordinate(parts[7])) {
                return null;
            }
            int duration = parseDecimalInt(parts[8]);
            if (duration < MIN_SWIPE_MS || duration > MAX_SWIPE_MS) {
                return null;
            }
            return argv("/system/bin/input", "-d", parts[2], "swipe",
                    parts[4], parts[5], parts[6], parts[7], parts[8]);
        }
        if ("keyevent".equals(parts[3]) && parts.length == 5
                && KEY_PATTERN.matcher(parts[4]).matches()) {
            return argv("/system/bin/input", "-d", parts[2], "keyevent", parts[4]);
        }
        return null;
    }

    /** Returns -1 for a malformed or out-of-range display id; 0..9999 otherwise. */
    private static int parseDisplayId(String value) {
        if (value == null || value.isEmpty() || value.length() > 4) {
            return -1;
        }
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c < '0' || c > '9') {
                return -1;
            }
        }
        int displayId = Integer.parseInt(value);
        return displayId <= MAX_INPUT_DISPLAY_ID ? displayId : -1;
    }

    private static String[] parseScreenshot(String arg) {
        if (!DECIMAL_PATTERN.matcher(arg).matches()) {
            return null;
        }
        try {
            if (Long.parseUnsignedLong(arg) == 0L) {
                return null;
            }
        } catch (NumberFormatException e) {
            return null;
        }
        return argv("/system/bin/screencap", "-p", "-d", arg);
    }

    private static String[] parseProbe(String arg) {
        if ("0".equals(arg) || "7".equals(arg)) {
            return argv("/system/bin/sh", "-c", "exit " + arg);
        }
        return null;
    }

    private static boolean validCoordinate(String value) {
        int coordinate = parseDecimalInt(value);
        return coordinate >= 0 && coordinate <= MAX_COORDINATE;
    }

    private static int parseDecimalInt(String value) {
        if (value == null || value.isEmpty() || value.length() > 7) {
            return -1;
        }
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c < '0' || c > '9') {
                return -1;
            }
        }
        return Integer.parseInt(value);
    }

    private static String[] argv(String... values) {
        return values;
    }

    // ---------------------------------------------------------- process streams

    private int runProcess(String[] argv, int timeoutMs, ParcelFileDescriptor stdout,
            ParcelFileDescriptor stderr, int stdoutLimit, int stderrLimit) {
        ParcelFileDescriptor.AutoCloseOutputStream stdoutStream = null;
        ParcelFileDescriptor.AutoCloseOutputStream stderrStream = null;
        java.lang.Process process = null;
        StreamDrain stdoutDrain = null;
        StreamDrain stderrDrain = null;
        Thread stdoutThread = null;
        Thread stderrThread = null;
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
                process = new ProcessBuilder(argv).start();
            } catch (IOException e) {
                return RESULT_REJECTED;
            }

            stdoutDrain = new StreamDrain(process.getInputStream(), stdoutStream, stdoutLimit);
            stderrDrain = new StreamDrain(process.getErrorStream(), stderrStream, stderrLimit);
            stdoutThread = new Thread(stdoutDrain, "mu04-stdout");
            stderrThread = new Thread(stderrDrain, "mu04-stderr");
            stdoutThread.setDaemon(true);
            stderrThread.setDaemon(true);
            stdoutThread.start();
            stderrThread.start();

            long deadline = SystemClock.elapsedRealtime() + timeoutMs;
            boolean exited = false;
            while (true) {
                if (stdoutDrain.overflow || stderrDrain.overflow) {
                    destroyProcess(process);
                    return RESULT_OVERFLOW;
                }
                long remaining = deadline - SystemClock.elapsedRealtime();
                if (remaining <= 0) {
                    destroyProcess(process);
                    return RESULT_UNKNOWN;
                }
                try {
                    if (process.waitFor(Math.min(remaining, 50L), TimeUnit.MILLISECONDS)) {
                        exited = true;
                        break;
                    }
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    destroyProcess(process);
                    return RESULT_UNKNOWN;
                }
            }

            joinQuietly(stdoutThread, 2000L);
            joinQuietly(stderrThread, 2000L);
            if (stdoutDrain.overflow || stderrDrain.overflow) {
                return RESULT_OVERFLOW;
            }
            if (stdoutThread.isAlive() || stderrThread.isAlive()
                    || stdoutDrain.failed || stderrDrain.failed) {
                return RESULT_UNKNOWN;
            }
            if (!exited) {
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
            joinQuietly(stdoutThread, 500L);
            joinQuietly(stderrThread, 500L);
        }
    }

    private static final class StreamDrain implements Runnable {
        private final InputStream input;
        private final OutputStream output;
        private final int limit;

        volatile boolean overflow;
        volatile boolean failed;
        private volatile boolean cancelled;

        StreamDrain(InputStream input, OutputStream output, int limit) {
            this.input = input;
            this.output = output;
            this.limit = limit;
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
                        break;
                    }
                    output.write(buffer, 0, read);
                    total += read;
                }
                if (!overflow && !cancelled) {
                    output.flush();
                }
            } catch (IOException e) {
                failed = true;
            } finally {
                closeQuietly(input);
            }
        }

        void cancel() {
            cancelled = true;
            closeQuietly(input);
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
    }

    // ------------------------------------------------------------- fixed artifact

    private boolean installPinnedJar(ParcelFileDescriptor input) {
        ParcelFileDescriptor.AutoCloseInputStream source = null;
        try {
            source = new ParcelFileDescriptor.AutoCloseInputStream(input);
        } catch (RuntimeException e) {
            closeQuietly(input);
            return false;
        }

        File directory = new File(U2_DIRECTORY);
        if (!ensurePlainDirectory(directory, 0700)) {
            closeQuietly(source);
            return false;
        }
        if (!plainFileOrAbsent(U2_JAR)) {
            closeQuietly(source);
            return false;
        }

        String temporary = U2_DIRECTORY + "/.u2.jar.tmp." + randomHex(8);
        FileDescriptor descriptor = null;
        FileOutputStream output = null;
        boolean renamed = false;
        boolean installed = false;
        try {
            descriptor = Os.open(temporary,
                    OsConstants.O_WRONLY | OsConstants.O_CREAT | OsConstants.O_EXCL
                            | OsConstants.O_NOFOLLOW,
                    0600);
            output = new FileOutputStream(descriptor);
            descriptor = null;

            MessageDigest digest = sha256();
            long remaining = U2_JAR_BYTES;
            byte[] buffer = new byte[64 << 10];
            while (remaining > 0L) {
                int read = source.read(buffer, 0, (int) Math.min(buffer.length, remaining));
                if (read < 0) {
                    return false;
                }
                output.write(buffer, 0, read);
                digest.update(buffer, 0, read);
                remaining -= read;
            }
            output.flush();
            output.getFD().sync();
            if (!digestMatches(digest.digest(), U2_JAR_SHA256)) {
                return false;
            }
            closeQuietly(output);
            output = null;

            Os.rename(temporary, U2_JAR);
            renamed = true;
            Os.chmod(U2_JAR, 0600);
            StructStat stat = Os.lstat(U2_JAR);
            if (!OsConstants.S_ISREG(stat.st_mode) || OsConstants.S_ISLNK(stat.st_mode)
                    || stat.st_uid != Process.myUid() || (stat.st_mode & 0022) != 0
                    || stat.st_size != U2_JAR_BYTES) {
                return false;
            }
            installed = digestMatches(sha256File(new File(U2_JAR)), U2_JAR_SHA256);
            return installed;
        } catch (ErrnoException e) {
            return false;
        } catch (IOException e) {
            return false;
        } finally {
            closeQuietly(output);
            if (descriptor != null) {
                try {
                    Os.close(descriptor);
                } catch (ErrnoException ignored) {
                    // Best effort on an already unusable descriptor.
                }
            }
            closeQuietly(source);
            if (!installed) {
                if (renamed) {
                    File target = new File(U2_JAR);
                    if (target.exists()) {
                        target.delete();
                    }
                }
                File temporaryFile = new File(temporary);
                if (temporaryFile.exists()) {
                    // The delete is best effort; the renamed target is still
                    // covered by the caller's post-copy digest verification.
                    temporaryFile.delete();
                }
            }
        }
    }

    private boolean isPinnedJarReady() {
        try {
            StructStat stat = Os.lstat(U2_JAR);
            if (!OsConstants.S_ISREG(stat.st_mode) || OsConstants.S_ISLNK(stat.st_mode)
                    || stat.st_uid != Process.myUid() || (stat.st_mode & 0022) != 0
                    || stat.st_size != U2_JAR_BYTES) {
                return false;
            }
            return digestMatches(sha256File(new File(U2_JAR)), U2_JAR_SHA256);
        } catch (ErrnoException e) {
            return false;
        } catch (IOException e) {
            return false;
        }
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
        private final OutputStream stdin;
        private Thread stdoutThread;
        private Thread stderrThread;
        private Thread exitThread;
        volatile boolean exited;

        U2Runtime(java.lang.Process process, OutputStream stdin, int port) {
            this.process = process;
            this.stdin = stdin;
            this.port = port;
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
