package com.mobileuse.vnext.shizuku;

import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.ByteArrayOutputStream;
import java.io.FilterInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.Semaphore;
import java.util.concurrent.SynchronousQueue;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;

/**
 * Pure-Java HTTP/1.1 connection loop of the pinned uiautomator wrapper.
 *
 * <p>It owns framing, the constant-time Bearer check, request-body limits and
 * the Keep-Alive decision. Android supplies the hierarchy/JSON-RPC handlers
 * and the isolated preview reader. Ordinary Keep-Alive connections use
 * the original fixed budget:
 * the first request shares one absolute 15 s read deadline from accept time,
 * a reused connection waits at most 30 s for its next first byte and then gets
 * a fresh 15 s deadline for that request.</p>
 */
final class ShizukuU2Http {

    static final int MAX_HEADER_BYTES = 8 << 10;
    static final int MAX_REQUEST_BYTES = 64 << 10;
    static final int MAX_RESPONSE_BYTES = 64 << 20;
    static final int KEEP_ALIVE_IDLE_TIMEOUT_MS = 30000;
    static final int SOCKET_TIMEOUT_MS = 15000;
    private static final int ORDINARY = 8;
    private static final int TOTAL = ORDINARY + 1;
    private static final ThreadPoolExecutor HTTP_POOL = new ThreadPoolExecutor(
            2, TOTAL, 30, TimeUnit.SECONDS, new SynchronousQueue<>(), task -> {
                Thread worker = new Thread(task, "mu04-http-client");
                worker.setDaemon(true);
                return worker;
            });
    private final Semaphore slots = new Semaphore(TOTAL);
    private final Semaphore ordinary = new Semaphore(ORDINARY);
    private final Semaphore preview = new Semaphore(1);

    interface Clock {
        long elapsedMillis();
    }

    /** One accepted socket, exposed without any {@code android.*} type. */
    interface Connection {
        InputStream input() throws IOException;
        OutputStream output() throws IOException;
        void setReadTimeout(int millis) throws IOException;
        String previewForeground(PreviewForeground.Query query);
    }

    interface PreviewReader {
        String read(Socket peer, PreviewForeground.Query query);
    }

    /** One parsed, authenticated request. */
    static final class Request {
        final String method;
        final String target;
        final Map<String, String> headers;
        final byte[] body;

        Request(String method, String target, Map<String, String> headers, byte[] body) {
            this.method = method;
            this.target = target;
            this.headers = headers;
            this.body = body;
        }
    }

    /** One controlled response. A null content type sends no body headers. */
    static final class Response {
        final int status;
        final String reason;
        final String contentType;
        final byte[] body;

        Response(int status, String reason, String contentType, byte[] body) {
            this.status = status;
            this.reason = reason;
            this.contentType = contentType;
            this.body = body == null ? new byte[0] : body;
        }

        static Response text(int status, String reason, String text) {
            return new Response(status, reason, "text/plain",
                    text.getBytes(StandardCharsets.US_ASCII));
        }

        static Response unauthorized() {
            return new Response(401, "Unauthorized", null, null);
        }
    }

    interface Handler {
        /** Handles one authenticated, framed request and never throws. */
        Response handle(Request request);
    }

    private final String bearer;
    private final Clock clock;
    private final Handler handler;

    ShizukuU2Http(String bearer, Clock clock, Handler handler) {
        if (bearer == null || clock == null || handler == null) {
            throw new IllegalArgumentException("bearer, clock and handler are required");
        }
        this.bearer = bearer;
        this.clock = clock;
        this.handler = handler;
    }

    /** Takes ownership of a newly accepted socket. Never queues for a worker. */
    void accept(Socket socket, PreviewReader reader) throws IOException {
        long deadline = clock.elapsedMillis() + SOCKET_TIMEOUT_MS;
        if (!slots.tryAcquire()) {
            socket.close();
            return;
        }
        try {
            HTTP_POOL.execute(() -> {
                try (Socket client = socket) {
                    serve(new Connection() {
                        @Override public InputStream input() throws IOException {
                            return client.getInputStream();
                        }
                        @Override public OutputStream output() throws IOException {
                            return client.getOutputStream();
                        }
                        @Override public void setReadTimeout(int ms) throws IOException {
                            client.setSoTimeout(ms);
                        }
                        @Override public String previewForeground(PreviewForeground.Query query) {
                            return reader.read(client, query);
                        }
                    }, deadline);
                } catch (Throwable ignored) {
                    // No request content or exception text is logged.
                } finally {
                    slots.release();
                }
            });
        } catch (RejectedExecutionException busy) {
            slots.release();
            socket.close();
        }
    }

    /** Serves one connection with a first-request deadline starting now. */
    void serve(Connection connection) throws IOException {
        serve(connection, clock.elapsedMillis() + SOCKET_TIMEOUT_MS);
    }

    /**
     * Serves requests on one connection until it closes or turns non-Keep-Alive.
     * {@code firstDeadlineMillis} is the absolute deadline of the first
     * request, anchored at socket acceptance so a delayed worker cannot grant
     * the peer a fresh 15 seconds.
     */
    void serve(Connection connection, long firstDeadlineMillis) throws IOException {
        try (Admission admission = new Admission()) {
            serve(connection, firstDeadlineMillis, admission);
        }
    }

    /** Lock the route class for the entire connection after its first authentication. */
    private static final class Admission implements AutoCloseable {
        private Semaphore held;

        boolean acquire(Semaphore lane) {
            if (!lane.tryAcquire()) return false;
            held = lane;
            return true;
        }

        @Override public void close() {
            if (held != null) held.release();
        }
    }

    private void serve(Connection connection, long firstDeadlineMillis, Admission admission)
            throws IOException {
        BufferedInputStream input = new BufferedInputStream(connection.input(), 8192);
        BufferedOutputStream output = new BufferedOutputStream(connection.output(), 8192);
        boolean reused = false;
        while (true) {
            InputStream requestInput;
            if (reused) {
                // The connection is idle until the next request starts. A peer
                // close or an idle timeout is a normal end of this connection.
                connection.setReadTimeout(KEEP_ALIVE_IDLE_TIMEOUT_MS);
                int first;
                try {
                    first = input.read();
                } catch (SocketTimeoutException idle) {
                    return;
                }
                if (first < 0) {
                    return;
                }
                requestInput = new DeadlineInputStream(input, connection, clock,
                        clock.elapsedMillis() + SOCKET_TIMEOUT_MS, first);
            } else {
                requestInput = new DeadlineInputStream(input, connection, clock,
                        firstDeadlineMillis, -1);
            }

            String requestLine = readLine(requestInput, 4096);
            if (requestLine == null) {
                return;
            }
            String[] request = requestLine.split(" ");
            if (request.length != 3 || !request[2].startsWith("HTTP/1.")) {
                respond(output, Response.text(400, "Bad Request", "bad request"), false);
                return;
            }
            String method = request[0];
            String target = request[1];
            if (target.isEmpty() || target.charAt(0) != '/') {
                respond(output, Response.text(400, "Bad Request", "bad request"), false);
                return;
            }
            String protocol = request[2];
            Map<String, String> headers = readHeaders(requestInput);
            if (headers == null) {
                respond(output, Response.text(400, "Bad Request", "bad request"), false);
                return;
            }
            boolean keepAlive = "HTTP/1.1".equals(protocol) && !connectionClosed(headers);

            String path = pathOf(target);
            if (!isKnownPath(path)) {
                respond(output, Response.text(404, "Not Found", "not found"), false);
                return;
            }
            if (!authorized(headers.get("authorization"))) {
                respond(output, Response.unauthorized(), false);
                return;
            }
            boolean jsonRpc = "/jsonrpc/0".equals(path);
            if (jsonRpc ? !"POST".equals(method) : !"GET".equals(method)) {
                respond(output, Response.text(405, "Method Not Allowed", "method not allowed"),
                        false);
                return;
            }
            if ("GET".equals(method)) {
                // A GET never carries a body. Rejecting it here keeps an
                // unread request body from polluting the next request of the
                // same connection.
                if (!getHasNoBody(headers)) {
                    respond(output, Response.text(400, "Bad Request", "bad request"), false);
                    return;
                }
            }

            boolean probe = PreviewForeground.PATH.equals(path);
            if (!reused && !admission.acquire(probe ? preview : ordinary)) {
                respond(output, new Response(503, "Busy", null, null), false);
                return;
            }
            if (probe) {
                PreviewForeground.Query query = PreviewForeground.Query.parse(target,
                        firstDeadlineMillis - SOCKET_TIMEOUT_MS, clock.elapsedMillis());
                if (reused || query == null || input.available() != 0) {
                    respond(output, new Response(400, "Bad Request", null, null), false);
                    return;
                }
                String state = connection.previewForeground(query);
                if (clock.elapsedMillis() >= query.until
                        || !("present".equals(state) || "none".equals(state))) {
                    state = PreviewForeground.UNKNOWN;
                }
                respond(output, Response.text(200, "OK", state), false);
                return;
            }

            Response response;
            if (jsonRpc) {
                if (headers.containsKey("transfer-encoding")) {
                    respond(output, Response.text(400, "Bad Request", "bad request"), false);
                    return;
                }
                String contentLength = headers.get("content-length");
                if (contentLength == null) {
                    respond(output, Response.text(411, "Length Required", "length required"),
                            false);
                    return;
                }
                long length;
                try {
                    length = Long.parseLong(contentLength);
                } catch (NumberFormatException malformed) {
                    respond(output, Response.text(400, "Bad Request", "bad request"), false);
                    return;
                }
                if (length < 1) {
                    respond(output, Response.text(400, "Bad Request", "bad request"), false);
                    return;
                }
                if (length > MAX_REQUEST_BYTES) {
                    respond(output, Response.text(413, "Payload Too Large", "payload too large"),
                            false);
                    return;
                }
                byte[] body = readExactly(requestInput, (int) length);
                if (body == null) {
                    respond(output, Response.text(400, "Bad Request", "bad request"), false);
                    return;
                }
                response = handler.handle(new Request(method, target, headers, body));
            } else {
                response = handler.handle(new Request(method, target, headers, new byte[0]));
            }
            if (response == null) {
                response = Response.text(500, "Internal Server Error", "internal error");
            }
            if (response.body.length > MAX_RESPONSE_BYTES) {
                response = new Response(500, "Internal Server Error", "application/json",
                        "{\"error\":{\"code\":-32001,\"message\":\"internal_error\"}}"
                                .getBytes(StandardCharsets.US_ASCII));
            }
            boolean keep = keepAlive && response.status == 200;
            respond(output, response, keep);
            if (!keep) {
                return;
            }
            reused = true;
        }
    }

    private void respond(OutputStream output, Response response, boolean keepAlive)
            throws IOException {
        StringBuilder head = new StringBuilder(160);
        head.append("HTTP/1.1 ").append(response.status).append(' ')
                .append(response.reason).append("\r\n");
        if (response.contentType != null) {
            head.append("Content-Type: ").append(response.contentType).append("\r\n");
        }
        if (response.status == 401) {
            head.append("WWW-Authenticate: Bearer\r\n");
        }
        head.append("Content-Length: ").append(response.body.length).append("\r\n");
        head.append("Connection: ").append(keepAlive ? "keep-alive" : "close").append("\r\n");
        head.append("\r\n");
        output.write(head.toString().getBytes(StandardCharsets.US_ASCII));
        if (response.body.length > 0) {
            output.write(response.body);
        }
        output.flush();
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

    /** The exact path without its query string. */
    static String pathOf(String target) {
        int query = target.indexOf('?');
        return query < 0 ? target : target.substring(0, query);
    }

    private static boolean isKnownPath(String path) {
        return "/ping".equals(path) || "/hierarchy".equals(path)
                || "/windows".equals(path) || "/jsonrpc/0".equals(path)
                || PreviewForeground.PATH.equals(path);
    }

    private static boolean connectionClosed(Map<String, String> headers) {
        String connection = headers.get("connection");
        return connection != null
                && connection.toLowerCase(Locale.ROOT).contains("close");
    }

    /** A GET must not declare a transfer encoding or a non-zero body length. */
    private static boolean getHasNoBody(Map<String, String> headers) {
        if (headers.containsKey("transfer-encoding")) {
            return false;
        }
        String contentLength = headers.get("content-length");
        if (contentLength == null) {
            return true;
        }
        try {
            return Long.parseLong(contentLength) == 0L;
        } catch (NumberFormatException malformed) {
            return false;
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

    /**
     * Reads constrained by one absolute deadline. The first byte may already
     * have been consumed by the idle wait of a reused connection.
     */
    private static final class DeadlineInputStream extends FilterInputStream {
        private final Connection connection;
        private final Clock clock;
        private final long deadline;
        private int firstByte;

        DeadlineInputStream(InputStream input, Connection connection, Clock clock,
                long deadline, int firstByte) {
            super(input);
            this.connection = connection;
            this.clock = clock;
            this.deadline = deadline;
            this.firstByte = firstByte;
        }

        @Override
        public int read() throws IOException {
            if (firstByte >= 0) {
                int value = firstByte;
                firstByte = -1;
                return value;
            }
            long remaining = deadline - clock.elapsedMillis();
            if (remaining <= 0) {
                throw new SocketTimeoutException();
            }
            connection.setReadTimeout((int) Math.min(Integer.MAX_VALUE, remaining));
            return super.read();
        }

        @Override
        public int read(byte[] bytes, int offset, int count) throws IOException {
            if (firstByte >= 0) {
                bytes[offset] = (byte) firstByte;
                firstByte = -1;
                return 1;
            }
            long remaining = deadline - clock.elapsedMillis();
            if (remaining <= 0) {
                throw new SocketTimeoutException();
            }
            connection.setReadTimeout((int) Math.min(Integer.MAX_VALUE, remaining));
            return super.read(bytes, offset, count);
        }
    }
}
