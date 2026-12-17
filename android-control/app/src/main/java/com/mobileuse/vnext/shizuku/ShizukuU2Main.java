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
import java.nio.charset.StandardCharsets;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.Semaphore;
import java.util.concurrent.SynchronousQueue;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;

/**
 * Standalone uiautomator RPC entry for the Shizuku 04 wrapper process.
 *
 * <p>The fixed {@code u2.jar} contains DEX rather than a javac-visible class
 * path, so this entry reflects the pinned server classes. It reproduces only
 * the initialization required for {@code JsonRpcServer}: the Shizuku v13
 * package Context is created through {@code InstrumentShellWrapper}, the main
 * Looper is prepared, a writable temporary directory is selected, the
 * whitelisted {@code AutomatorService} proxy ({@code dumpWindowHierarchy},
 * {@code getTextOnDisplay}, {@code setTextOnDisplay}), {@code ObjectMapper}
 * and {@code JsonRpcServer} are constructed without instantiating
 * {@code AutomatorServiceImpl} (avoiding its global clipboard listener),
 * invocation logging is disabled and a controlled error resolver is installed.
 * Source-bound text methods are parsed separately before legacy dispatch.
 * Wake-up is deliberately skipped.</p>
 *
 * <p>The process serves {@code /ping}, {@code /hierarchy}, {@code /windows}
 * and {@code /jsonrpc/0} on {@code 127.0.0.1:0} over HTTP/1.1 Keep-Alive. The
 * startup receipt is one line on stdout: {@code MU04U2 <port>}.</p>
 */
public final class ShizukuU2Main {

    private static final int MAX_TOKEN_BYTES = 64;
    private static final int MAX_RESPONSE_BYTES = ShizukuU2Http.MAX_RESPONSE_BYTES;
    private static final int MAX_CONNECTIONS = 8;

    private static final String PING_PATH = "/ping";
    private static final String HIERARCHY_PATH = "/hierarchy";
    private static final String WINDOWS_PATH = "/windows";
    private static final String RPC_PATH = "/jsonrpc/0";
    private static final int ERROR_CODE = -32001;
    // The wrapper belongs to the Shizuku server instance that started it. A
    // mode switch or server restart leaves an orphaned wrapper behind; that
    // wrapper would keep the process-wide UiAutomation and block the new
    // generation. Watch the recorded server PID and leave once it changes.
    private static final String SERVER_PROCESS = "shizuku_server";
    private static final long SERVER_CHECK_INTERVAL_MS = 5000L;
    private static final int SERVER_MISS_LIMIT = 2;

    // Bounded daemon pool: one worker per accepted loopback connection. The
    // semaphore stays the hard admission bound; a rejected submission releases
    // its slot immediately instead of growing an unbounded queue.
    private static final ThreadPoolExecutor HTTP_POOL = new ThreadPoolExecutor(
            2, MAX_CONNECTIONS, 30L, TimeUnit.SECONDS, new SynchronousQueue<Runnable>(),
            new ThreadFactory() {
                @Override
                public Thread newThread(Runnable task) {
                    Thread thread = new Thread(task, "mu04-http-client");
                    thread.setDaemon(true);
                    return thread;
                }
            });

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

            Object[] automator = initializeAutomator(uid);
            Object jsonRpc = automator[0];
            ShizukuHierarchyDumper hierarchyDumper = (ShizukuHierarchyDumper) automator[1];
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
            Acceptor acceptorRunnable = new Acceptor(server, bearer, jsonRpc, hierarchyDumper);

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

    /** Returns the JSON-RPC server and the hierarchy dumper in that order. */
    private static Object[] initializeAutomator(int uid) throws Exception {
        Class<?> wrapperClass = Class.forName("uiautomator.InstrumentShellWrapper");
        Object wrapper = wrapperClass.getMethod("getInstance").invoke(null);
        if (Looper.myLooper() == null) {
            wrapperClass.getMethod("getContext").invoke(wrapper);
        }
        if (Looper.getMainLooper() == null) {
            throw new IllegalStateException("main looper is unavailable");
        }

        System.setProperty("java.io.tmpdir", prepareTmpDirectory(uid));

        Class<?> serviceInterface = Class.forName("com.wetest.uia2.stub.AutomatorService");
        ShizukuHierarchyDumper hierarchyDumper = new ShizukuHierarchyDumper(wrapperClass, wrapper);
        Object service = ShizukuHierarchyXml.createService(
                serviceInterface, hierarchyDumper::dumpWindowHierarchy, hierarchyDumper);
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
        return new Object[] {server, hierarchyDumper};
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
                        category = ShizukuHierarchyXml.errorCategory(failure);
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
        private final RequestHandler handler;
        private final Semaphore slots = new Semaphore(MAX_CONNECTIONS, true);

        Acceptor(ServerSocket server, String bearer, Object jsonRpc,
                ShizukuHierarchyDumper hierarchyDumper) throws NoSuchMethodException {
            this.server = server;
            this.bearer = bearer;
            this.handler = new RequestHandler(jsonRpc, hierarchyDumper);
        }

        @Override
        public void run() {
            while (true) {
                Socket socket = null;
                try {
                    socket = server.accept();
                    // Anchor the first-request budget at acceptance, not at
                    // worker entry.
                    final long acceptedAt = SystemClock.elapsedRealtime();
                    if (!slots.tryAcquire()) {
                        closeQuietly(socket);
                        continue;
                    }
                    final Socket client = socket;
                    try {
                        HTTP_POOL.execute(new Runnable() {
                            @Override
                            public void run() {
                                try {
                                    serve(client, acceptedAt);
                                } catch (Throwable ignored) {
                                    // No request content or exception text is logged.
                                } finally {
                                    slots.release();
                                    closeQuietly(client);
                                }
                            }
                        });
                    } catch (RejectedExecutionException rejected) {
                        slots.release();
                        closeQuietly(client);
                    }
                } catch (IOException e) {
                    if (server.isClosed()) {
                        return;
                    }
                    closeQuietly(socket);
                    sleepQuietly(10L);
                }
            }
        }

        private void serve(Socket socket, long acceptedAt) throws IOException {
            ShizukuU2Http.Connection connection = new ShizukuU2Http.Connection() {
                @Override
                public InputStream input() throws IOException {
                    return socket.getInputStream();
                }

                @Override
                public OutputStream output() throws IOException {
                    return socket.getOutputStream();
                }

                @Override
                public void setReadTimeout(int millis) throws IOException {
                    socket.setSoTimeout(millis);
                }
            };
            new ShizukuU2Http(bearer, new ShizukuU2Http.Clock() {
                @Override
                public long elapsedMillis() {
                    return SystemClock.elapsedRealtime();
                }
            }, handler).serve(connection, acceptedAt + ShizukuU2Http.SOCKET_TIMEOUT_MS);
        }
    }

    /** Routes one authenticated request to the fixed hierarchies or JSON-RPC. */
    private static final class RequestHandler implements ShizukuU2Http.Handler {
        private final Object jsonRpc;
        private final Method handleRequest;
        private final ShizukuHierarchyDumper hierarchyDumper;

        RequestHandler(Object jsonRpc, ShizukuHierarchyDumper hierarchyDumper)
                throws NoSuchMethodException {
            this.jsonRpc = jsonRpc;
            this.hierarchyDumper = hierarchyDumper;
            this.handleRequest = jsonRpc.getClass().getMethod(
                    "handleRequest", InputStream.class, OutputStream.class);
        }

        @Override
        public ShizukuU2Http.Response handle(ShizukuU2Http.Request request) {
            String path = ShizukuU2Http.pathOf(request.target);
            if (PING_PATH.equals(path)) {
                return ShizukuU2Http.Response.text(200, "OK", "pong");
            }
            if (HIERARCHY_PATH.equals(path)) {
                ShizukuHierarchyXml.HierarchyQuery query =
                        ShizukuHierarchyXml.parseHierarchyTarget(request.target);
                if (query == null) {
                    return ShizukuU2Http.Response.text(400, "Bad Request", "bad request");
                }
                try {
                    String xml = hierarchyDumper.dumpWindowHierarchyForDisplay(
                            query.compressed, query.maxDepth, Integer.valueOf(query.displayId));
                    byte[] body = xml.getBytes(StandardCharsets.UTF_8);
                    if (body.length > MAX_RESPONSE_BYTES) {
                        return internalErrorResponse();
                    }
                    return new ShizukuU2Http.Response(200, "OK",
                            "application/xml; charset=utf-8", body);
                } catch (Throwable error) {
                    String category = ShizukuHierarchyXml.errorCategory(
                            ShizukuHierarchyXml.serviceFailure(error));
                    return errorResponse(category);
                }
            }
            if (WINDOWS_PATH.equals(path)) {
                Integer displayId = ShizukuHierarchyXml.parseWindowsTarget(request.target);
                if (displayId == null) {
                    return ShizukuU2Http.Response.text(400, "Bad Request", "bad request");
                }
                try {
                    String json = hierarchyDumper.queryWindowsJson(displayId.intValue());
                    byte[] body = json.getBytes(StandardCharsets.UTF_8);
                    if (body.length > MAX_RESPONSE_BYTES) {
                        return internalErrorResponse();
                    }
                    return new ShizukuU2Http.Response(200, "OK", "application/json", body);
                } catch (Throwable error) {
                    String category = ShizukuHierarchyXml.errorCategory(
                            ShizukuHierarchyXml.serviceFailure(error));
                    return errorResponse(category);
                }
            }
            // The connection loop already proved POST + a bounded body.
            BoundedOutputStream response = new BoundedOutputStream(MAX_RESPONSE_BYTES);
            try {
                ShizukuSourceRequest source;
                try {
                    source = ShizukuSourceReader.parse(new ByteArrayInputStream(request.body));
                } catch (IOException | RuntimeException invalid) {
                    return ShizukuU2Http.Response.text(400, "Bad Request", "bad request");
                }
                if (source == null) {
                    handleRequest.invoke(jsonRpc, new ByteArrayInputStream(request.body), response);
                } else {
                    try {
                        Object result = hierarchyDumper.sourceRequest(source);
                        String json = new org.json.JSONObject().put("jsonrpc", "2.0")
                                .put("id", source.id).put("result", result).toString();
                        response.write(json.getBytes(StandardCharsets.UTF_8));
                    } catch (Throwable failure) {
                        return internalErrorResponse();
                    }
                }
            } catch (InvocationTargetException | IllegalAccessException error) {
                return ShizukuU2Http.Response.text(500, "Internal Server Error", "internal error");
            }
            return new ShizukuU2Http.Response(200, "OK", "application/json", response.toByteArray());
        }

        private static ShizukuU2Http.Response errorResponse(String category) {
            return new ShizukuU2Http.Response(500, "Internal Server Error", "application/json",
                    ("{\"error\":{\"code\":" + ERROR_CODE + ",\"message\":\""
                            + category + "\"}}").getBytes(StandardCharsets.US_ASCII));
        }

        private static ShizukuU2Http.Response internalErrorResponse() {
            return errorResponse("internal_error");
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
