package com.mobileuse.vnext.shizuku;

import android.os.Looper;
import android.os.Process;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;

import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.Closeable;
import java.io.File;
import java.io.FileDescriptor;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.FilterInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PrintStream;
import java.lang.reflect.Constructor;
import java.lang.reflect.InvocationHandler;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.Semaphore;

/**
 * Standalone uiautomator RPC entry for the Shizuku 04 wrapper process.
 *
 * <p>The fixed {@code u2.jar} contains DEX rather than a javac-visible class
 * path, so this entry reflects the pinned server classes. It reproduces only
 * the initialization required for {@code JsonRpcServer}: the Shizuku v13
 * package Context is created through {@code InstrumentShellWrapper}, the main
 * Looper is prepared, a writable temporary directory is selected, the fixed
 * {@code AutomatorServiceImpl}, {@code ObjectMapper}, {@code AutomatorService}
 * interface and {@code JsonRpcServer} are constructed, invocation logging is
 * disabled and a controlled error resolver is installed. Wake-up is deliberately
 * skipped.</p>
 *
 * <p>The process serves only {@code /ping} and {@code /jsonrpc/0} on
 * {@code 127.0.0.1:0}. The startup receipt is one line on stdout:
 * {@code MU04U2 <port>}.</p>
 */
public final class ShizukuU2Main {

    private static final int MAX_TOKEN_BYTES = 64;
    private static final int MAX_HEADER_BYTES = 8 << 10;
    private static final int MAX_REQUEST_BYTES = 64 << 10;
    private static final int MAX_RESPONSE_BYTES = 64 << 20;
    private static final int MAX_CONNECTIONS = 8;
    private static final int SOCKET_TIMEOUT_MS = 15000;

    private static final String PING_PATH = "/ping";
    private static final String RPC_PATH = "/jsonrpc/0";
    private static final int ERROR_CODE = -32001;
    // The wrapper belongs to the Shizuku server instance that started it. A
    // mode switch or server restart leaves an orphaned wrapper behind; that
    // wrapper would keep the process-wide UiAutomation and block the new
    // generation. Watch the recorded server PID and leave once it changes.
    private static final String SERVER_PROCESS = "shizuku_server";
    private static final long SERVER_CHECK_INTERVAL_MS = 5000L;
    private static final int SERVER_MISS_LIMIT = 2;

    private ShizukuU2Main() {
    }

    public static void main(String[] args) {
        FileOutputStream receipt;
        try {
            receipt = new FileOutputStream(FileDescriptor.out);
        } catch (Throwable error) {
            System.exit(1);
            return;
        }
        PrintStream sink = new PrintStream(new NullOutputStream(), true);
        System.setOut(sink);
        System.setErr(sink);

        try {
            int uid = Process.myUid();
            if (!ShizukuServiceRules.isTrustedUid(uid)) {
                System.exit(1);
                return;
            }
            String bearer = readToken(System.in);
            if (bearer == null) {
                System.exit(1);
                return;
            }

            Object jsonRpc = initializeAutomator(uid);
            ServerSocket server = new ServerSocket();
            server.setReuseAddress(false);
            server.bind(new InetSocketAddress(
                    InetAddress.getByAddress(new byte[] {127, 0, 0, 1}), 0), 16);
            int port = server.getLocalPort();
            if (port < 1 || port > 65535) {
                closeQuietly(server);
                System.exit(1);
                return;
            }
            Acceptor acceptorRunnable = new Acceptor(server, bearer, jsonRpc);

            receipt.write(("MU04U2 " + port + "\n").getBytes(StandardCharsets.US_ASCII));
            receipt.flush();

            Thread acceptor = new Thread(acceptorRunnable, "mu04-http");
            acceptor.setDaemon(true);
            acceptor.start();

            // The UserService owns this pipe. Watch for EOF without blocking
            // the main Looper used by the Android instrumentation context.
            Thread lifetime = new Thread(() -> {
                drainStdin();
                System.exit(0);
            }, "mu04-lifetime");
            lifetime.setDaemon(true);
            lifetime.start();
            startGenerationWatchdog();
            Looper.loop();
            System.exit(1);
        } catch (Throwable error) {
            System.exit(1);
        }
    }

    // ------------------------------------------------------------------- setup

    private static Object initializeAutomator(int uid) throws Exception {
        Class<?> wrapperClass = Class.forName("uiautomator.InstrumentShellWrapper");
        Object wrapper = wrapperClass.getMethod("getInstance").invoke(null);
        if (Looper.myLooper() == null) {
            wrapperClass.getMethod("getContext").invoke(wrapper);
        }
        if (Looper.getMainLooper() == null) {
            throw new IllegalStateException("main looper is unavailable");
        }

        System.setProperty("java.io.tmpdir", prepareTmpDirectory(uid));

        Class<?> implementationClass =
                Class.forName("com.wetest.uia2.stub.AutomatorServiceImpl");
        Object implementation = implementationClass.getConstructor().newInstance();
        Class<?> serviceInterface = Class.forName("com.wetest.uia2.stub.AutomatorService");
        ShizukuHierarchyDumper hierarchyDumper = new ShizukuHierarchyDumper(wrapperClass, wrapper);
        Object service = ShizukuHierarchyXml.wrapService(
                serviceInterface, implementation, hierarchyDumper::dumpWindowHierarchy);
        Class<?> mapperClass = Class.forName("com.fasterxml.jackson.databind.ObjectMapper");
        Object mapper = mapperClass.getConstructor().newInstance();

        Class<?> serverClass = Class.forName("com.googlecode.jsonrpc4j.JsonRpcServer");
        Object server = serverClass.getConstructor(mapperClass, Object.class, Class.class)
                .newInstance(mapper, service, serviceInterface);
        serverClass.getMethod("setShouldLogInvocationErrors", boolean.class)
                .invoke(server, Boolean.FALSE);
        Class<?> errorResolverClass = Class.forName("com.googlecode.jsonrpc4j.ErrorResolver");
        serverClass.getMethod("setErrorResolver", errorResolverClass)
                .invoke(server, controlledErrorResolver(errorResolverClass));
        return server;
    }

    private static Object controlledErrorResolver(Class<?> errorResolverClass) throws Exception {
        final Constructor<?> jsonErrorConstructor =
                Class.forName("com.googlecode.jsonrpc4j.ErrorResolver$JsonError")
                        .getConstructor(int.class, String.class, Object.class);
        InvocationHandler handler = new InvocationHandler() {
            @Override
            public Object invoke(Object proxy, Method method, Object[] args) throws Throwable {
                String name = method.getName();
                if ("resolveError".equals(name)) {
                    String category = "internal_error";
                    if (args != null && args.length > 0 && args[0] instanceof Throwable) {
                        Throwable failure = ShizukuHierarchyXml.serviceFailure((Throwable) args[0]);
                        String type = failure.getClass().getName();
                        if (type.endsWith("UiObjectNotFoundException")) {
                            category = "UiObjectNotFoundException";
                        } else if (type.endsWith("DeadObjectException")) {
                            category = "DeadObjectException";
                        } else if (type.endsWith("DeadSystemRuntimeException")) {
                            category = "DeadSystemRuntimeException";
                        } else if (type.endsWith("StackOverflowError")) {
                            category = "StackOverflowError";
                        } else if (type.endsWith("NoSuchMethodException")
                                || type.endsWith("NoSuchMethodError")
                                || type.contains("MethodNotFound")) {
                            category = "NoSuchMethodException";
                        } else if ("UiAutomation not connected".equals(failure.getMessage())) {
                            // This one exact framework phrase is a controlled
                            // category; no other message text is inspected.
                            category = "UiAutomation not connected";
                        }
                    }
                    // Only a fixed category escapes. The original exception
                    // message and stack trace are never read or serialized.
                    return jsonErrorConstructor.newInstance(ERROR_CODE, category, null);
                }
                if ("toString".equals(name)) {
                    return "controlled-error-resolver";
                }
                if ("hashCode".equals(name)) {
                    return System.identityHashCode(proxy);
                }
                if ("equals".equals(name)) {
                    return proxy == (args != null && args.length > 0 ? args[0] : null);
                }
                return null;
            }
        };
        return Proxy.newProxyInstance(errorResolverClass.getClassLoader(),
                new Class<?>[] {errorResolverClass}, handler);
    }

    /**
     * Starts the generation watchdog for a fully started wrapper. The recorded
     * server PID is the only generation identity the wrapper can observe; a
     * restart, mode switch or PID reuse ends this wrapper instead of leaving an
     * orphan that holds UiAutomation and blocks the next generation.
     */
    private static void startGenerationWatchdog() {
        final long serverPid = findShizukuServerPid();
        if (serverPid <= 0L) {
            return;
        }
        Thread watchdog = new Thread(() -> {
            int misses = 0;
            while (true) {
                try {
                    Thread.sleep(SERVER_CHECK_INTERVAL_MS);
                } catch (InterruptedException interrupted) {
                    Thread.currentThread().interrupt();
                    return;
                }
                if (isShizukuServer(serverPid)) {
                    misses = 0;
                    continue;
                }
                misses++;
                if (misses >= SERVER_MISS_LIMIT) {
                    System.exit(0);
                }
            }
        }, "mu04-generation");
        watchdog.setDaemon(true);
        watchdog.start();
    }

    private static long findShizukuServerPid() {
        String[] entries = new File("/proc").list();
        if (entries == null) {
            return -1L;
        }
        for (String entry : entries) {
            if (!isDecimal(entry)) {
                continue;
            }
            if (!SERVER_PROCESS.equals(readProcessName(entry))) {
                continue;
            }
            try {
                return Long.parseLong(entry);
            } catch (NumberFormatException ignored) {
                return -1L;
            }
        }
        return -1L;
    }

    private static boolean isShizukuServer(long pid) {
        return SERVER_PROCESS.equals(readProcessName(Long.toString(pid)));
    }

    private static String readProcessName(String pid) {
        try (FileInputStream input = new FileInputStream("/proc/" + pid + "/cmdline")) {
            byte[] buffer = new byte[64];
            int read = input.read(buffer);
            if (read <= 0) {
                return null;
            }
            int end = 0;
            while (end < read && buffer[end] != 0) {
                end++;
            }
            return new String(buffer, 0, end, StandardCharsets.US_ASCII);
        } catch (Throwable error) {
            return null;
        }
    }

    private static boolean isDecimal(String value) {
        if (value == null || value.isEmpty() || value.length() > 10) {
            return false;
        }
        for (int i = 0; i < value.length(); i++) {
            char character = value.charAt(i);
            if (character < '0' || character > '9') {
                return false;
            }
        }
        return true;
    }

    private static String prepareTmpDirectory(int uid) throws IOException {
        String tmpDirectory = ShizukuServiceRules.u2TmpDirectoryForUid(uid);
        ensureDirectory(ShizukuServiceRules.u2DirectoryForUid(uid), 0700);
        ensureDirectory(tmpDirectory, 0700);
        return tmpDirectory;
    }

    private static void ensureDirectory(String path, int mode) throws IOException {
        File directory = new File(path);
        try {
            StructStat stat;
            try {
                stat = Os.lstat(path);
            } catch (ErrnoException e) {
                if (e.errno != OsConstants.ENOENT || !directory.mkdirs()) {
                    throw new IOException("dir");
                }
                Os.chmod(path, mode);
                stat = Os.lstat(path);
            }
            if (!OsConstants.S_ISDIR(stat.st_mode) || OsConstants.S_ISLNK(stat.st_mode)
                    || stat.st_uid != Process.myUid() || (stat.st_mode & 0022) != 0) {
                throw new IOException("dir");
            }
        } catch (ErrnoException e) {
            throw new IOException("dir");
        }
    }

    private static String readToken(InputStream input) {
        try {
            String line = readLine(input, MAX_TOKEN_BYTES + 2);
            if (line == null) {
                return null;
            }
            if (line.endsWith("\r")) {
                line = line.substring(0, line.length() - 1);
            }
            if (line.length() != MAX_TOKEN_BYTES) {
                return null;
            }
            for (int i = 0; i < line.length(); i++) {
                char c = line.charAt(i);
                if ((c < '0' || c > '9') && (c < 'a' || c > 'f')) {
                    return null;
                }
            }
            return line;
        } catch (IOException e) {
            return null;
        }
    }

    private static void drainStdin() {
        byte[] buffer = new byte[256];
        try {
            while (System.in.read(buffer) >= 0) {
                // The token line was consumed; any later byte is ignored.
            }
        } catch (IOException ignored) {
            // EOF/closed pipe both end the wrapper process.
        }
    }

    // -------------------------------------------------------------------- HTTP

    private static final class Acceptor implements Runnable {
        private final ServerSocket server;
        private final String bearer;
        private final Object jsonRpc;
        private final Method handleRequest;
        private final Semaphore slots = new Semaphore(MAX_CONNECTIONS, true);

        Acceptor(ServerSocket server, String bearer, Object jsonRpc) throws NoSuchMethodException {
            this.server = server;
            this.bearer = bearer;
            this.jsonRpc = jsonRpc;
            this.handleRequest = jsonRpc.getClass().getMethod(
                    "handleRequest", InputStream.class, OutputStream.class);
        }

        @Override
        public void run() {
            while (true) {
                Socket socket = null;
                try {
                    socket = server.accept();
                    if (!slots.tryAcquire()) {
                        closeQuietly(socket);
                        continue;
                    }
                    final Socket client = socket;
                    Thread worker = new Thread(new Runnable() {
                        @Override
                        public void run() {
                            try {
                                handle(client);
                            } catch (Throwable ignored) {
                                // No request content or exception text is logged.
                            } finally {
                                slots.release();
                                closeQuietly(client);
                            }
                        }
                    }, "mu04-http-client");
                    worker.setDaemon(true);
                    worker.start();
                } catch (IOException e) {
                    if (server.isClosed()) {
                        return;
                    }
                    closeQuietly(socket);
                    sleepQuietly(10L);
                }
            }
        }

        private void handle(Socket socket) throws IOException {
            InputStream input = new BufferedInputStream(new DeadlineInputStream(socket), 8192);
            OutputStream output = new BufferedOutputStream(socket.getOutputStream(), 8192);

            String requestLine = readLine(input, 4096);
            if (requestLine == null) {
                return;
            }
            String[] request = requestLine.split(" ");
            if (request.length != 3 || !request[2].startsWith("HTTP/1.")) {
                respondText(output, 400, "Bad Request", "bad request");
                return;
            }
            String method = request[0];
            String target = request[1];
            if (target.isEmpty() || target.charAt(0) != '/') {
                respondText(output, 400, "Bad Request", "bad request");
                return;
            }

            Map<String, String> headers = readHeaders(input);
            if (headers == null) {
                respondText(output, 400, "Bad Request", "bad request");
                return;
            }
            if (!PING_PATH.equals(target) && !RPC_PATH.equals(target)) {
                respondText(output, 404, "Not Found", "not found");
                return;
            }
            if (!authorized(headers.get("authorization"))) {
                respondUnauthorized(output);
                return;
            }

            if (PING_PATH.equals(target)) {
                if (!"GET".equals(method)) {
                    respondText(output, 405, "Method Not Allowed", "method not allowed");
                    return;
                }
                respondBytes(output, 200, "OK", "text/plain",
                        "pong".getBytes(StandardCharsets.US_ASCII));
                return;
            }

            if (!"POST".equals(method)) {
                respondText(output, 405, "Method Not Allowed", "method not allowed");
                return;
            }
            if (headers.containsKey("transfer-encoding")) {
                respondText(output, 400, "Bad Request", "bad request");
                return;
            }
            String contentLength = headers.get("content-length");
            if (contentLength == null) {
                respondText(output, 411, "Length Required", "length required");
                return;
            }
            long length;
            try {
                length = Long.parseLong(contentLength);
            } catch (NumberFormatException e) {
                respondText(output, 400, "Bad Request", "bad request");
                return;
            }
            if (length < 1) {
                respondText(output, 400, "Bad Request", "bad request");
                return;
            }
            if (length > MAX_REQUEST_BYTES) {
                respondText(output, 413, "Payload Too Large", "payload too large");
                return;
            }

            byte[] body = readExactly(input, (int) length);
            if (body == null) {
                respondText(output, 400, "Bad Request", "bad request");
                return;
            }

            BoundedOutputStream response = new BoundedOutputStream(MAX_RESPONSE_BYTES);
            try {
                handleRequest.invoke(jsonRpc, new ByteArrayInputStream(body), response);
            } catch (InvocationTargetException e) {
                respondText(output, 500, "Internal Server Error", "internal error");
                return;
            } catch (IllegalAccessException e) {
                respondText(output, 500, "Internal Server Error", "internal error");
                return;
            }
            respondBytes(output, 200, "OK", "application/json",
                    response.toByteArray());
        }

        private boolean authorized(String header) {
            if (header == null) {
                return false;
            }
            String prefix = "Bearer ";
            if (!header.startsWith(prefix) || header.length() != prefix.length() + bearer.length()) {
                return false;
            }
            int difference = 0;
            for (int i = 0; i < bearer.length(); i++) {
                difference |= header.charAt(prefix.length() + i) ^ bearer.charAt(i);
            }
            return difference == 0;
        }
    }

    private static final class DeadlineInputStream extends FilterInputStream {
        private final Socket socket;
        private final long deadline = SystemClock.elapsedRealtime() + SOCKET_TIMEOUT_MS;

        DeadlineInputStream(Socket socket) throws IOException {
            super(socket.getInputStream());
            this.socket = socket;
        }

        @Override
        public int read(byte[] bytes, int offset, int count) throws IOException {
            long remaining = deadline - SystemClock.elapsedRealtime();
            if (remaining <= 0) {
                throw new SocketTimeoutException();
            }
            socket.setSoTimeout((int) remaining);
            return super.read(bytes, offset, count);
        }
    }

    private static Map<String, String> readHeaders(InputStream input) throws IOException {
        Map<String, String> headers = new HashMap<String, String>();
        int total = 0;
        while (true) {
            String line = readLine(input, MAX_HEADER_BYTES);
            if (line == null) {
                return null;
            }
            total += line.length() + 2;
            if (total > MAX_HEADER_BYTES) {
                return null;
            }
            if (line.isEmpty()) {
                return headers;
            }
            if (line.charAt(0) == ' ' || line.charAt(0) == '\t') {
                return null;
            }
            int colon = line.indexOf(':');
            if (colon <= 0) {
                return null;
            }
            String name = line.substring(0, colon).trim().toLowerCase(Locale.ROOT);
            String value = line.substring(colon + 1).trim();
            if (name.isEmpty() || headers.containsKey(name)) {
                return null;
            }
            headers.put(name, value);
        }
    }

    private static String readLine(InputStream input, int limit) throws IOException {
        ByteArrayOutputStream buffer = new ByteArrayOutputStream();
        while (true) {
            int value = input.read();
            if (value < 0) {
                return buffer.size() == 0 ? null : buffer.toString("US-ASCII");
            }
            if (value == '\n') {
                byte[] bytes = buffer.toByteArray();
                int length = bytes.length;
                if (length > 0 && bytes[length - 1] == '\r') {
                    length--;
                }
                return new String(bytes, 0, length, StandardCharsets.US_ASCII);
            }
            if (buffer.size() >= limit) {
                throw new IOException("line too long");
            }
            buffer.write(value);
        }
    }

    private static byte[] readExactly(InputStream input, int length) throws IOException {
        byte[] body = new byte[length];
        int offset = 0;
        while (offset < length) {
            int read = input.read(body, offset, length - offset);
            if (read < 0) {
                return null;
            }
            offset += read;
        }
        return body;
    }

    private static void respondUnauthorized(OutputStream output) throws IOException {
        String head = "HTTP/1.1 401 Unauthorized\r\n"
                + "WWW-Authenticate: Bearer\r\n"
                + "Content-Length: 0\r\n"
                + "Connection: close\r\n"
                + "\r\n";
        output.write(head.getBytes(StandardCharsets.US_ASCII));
        output.flush();
    }

    private static void respondText(OutputStream output, int status, String reason, String text)
            throws IOException {
        respondBytes(output, status, reason, "text/plain",
                text.getBytes(StandardCharsets.US_ASCII));
    }

    private static void respondBytes(OutputStream output, int status, String reason,
            String contentType, byte[] body) throws IOException {
        String head = "HTTP/1.1 " + status + " " + reason + "\r\n"
                + "Content-Type: " + contentType + "\r\n"
                + "Content-Length: " + body.length + "\r\n"
                + "Connection: close\r\n"
                + "\r\n";
        output.write(head.getBytes(StandardCharsets.US_ASCII));
        output.write(body);
        output.flush();
    }

    private static void sleepQuietly(long millis) {
        try {
            Thread.sleep(millis);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }

    // ------------------------------------------------------------------ streams

    private static final class BoundedOutputStream extends OutputStream {
        private final ByteArrayOutputStream buffer = new ByteArrayOutputStream();
        private final int limit;

        BoundedOutputStream(int limit) {
            this.limit = limit;
        }

        @Override
        public void write(int value) throws IOException {
            ensure(1);
            buffer.write(value);
        }

        @Override
        public void write(byte[] bytes, int offset, int length) throws IOException {
            ensure(length);
            buffer.write(bytes, offset, length);
        }

        private void ensure(int length) throws IOException {
            if (length < 0 || buffer.size() + length > limit) {
                throw new IOException("response limit");
            }
        }

        byte[] toByteArray() {
            return buffer.toByteArray();
        }
    }

    private static final class NullOutputStream extends OutputStream {
        @Override
        public void write(int value) {
        }

        @Override
        public void write(byte[] bytes, int offset, int length) {
        }
    }

    private static void closeQuietly(Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (IOException ignored) {
            // Best effort on an already unusable resource.
        }
    }
}
