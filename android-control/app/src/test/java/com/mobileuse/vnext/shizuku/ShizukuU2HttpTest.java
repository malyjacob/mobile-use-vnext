package com.mobileuse.vnext.shizuku;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;

/**
 * Host-JVM tests of the production HTTP/1.1 connection loop. No Android type is
 * involved: a scripted connection returns bytes, records the read timeouts and
 * captures every response.
 */
public final class ShizukuU2HttpTest {
    private static final String TOKEN =
            "393759fd6d73919798b279c15fba4cac0574a105afc507f2f3c16658a35d2e79";
    private static final String AUTH = "Authorization: Bearer " + TOKEN + "\r\n";

    public static void main(String[] args) throws Exception {
        reusesAuthenticatedConnectionAndResetsDeadline();
        rejectsBodyOnGetWithoutConsumingIt();
        rejectsUnauthorizedBeforeRouting();
        rejectsUnknownPathAndMethod();
        closesIdleReusedConnection();
        honorsHttp10AndExplicitClose();
        servesHierarchyResponseBytes();
        usesAcceptAnchoredFirstDeadline();
        servesOneShotPreview();
        rejectsUnsafePreview();
        previewParser();
        busyPhysicalWorkerDoesNotQueue();
        eightOrdinaryConnectionsWhilePreviewBlocked();
    }

    private static final String PREVIEW = "GET /preview-foreground?display=35&until_ms=5150 HTTP/1.1\r\n";

    private static void servesOneShotPreview() throws Exception {
        String request = PREVIEW + AUTH + "\r\n";
        ScriptedConnection connection = new ScriptedConnection(
                new ByteArrayInputStream(request.getBytes(StandardCharsets.US_ASCII)));
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(connection);
        Response response = parseResponses(connection.output.toByteArray()).get(0);
        check(response.status == 200 && "none".equals(response.body)
                && "close".equals(response.header("connection")), "one-shot preview status " + response.status);
    }

    private static void reusesAuthenticatedConnectionAndResetsDeadline() throws Exception {
        String requests = "GET /ping HTTP/1.1\r\n" + AUTH + "\r\n"
                + "GET /ping HTTP/1.1\r\n" + AUTH + "\r\n";
        ScriptedConnection connection = new ScriptedConnection(
                new ByteArrayInputStream(requests.getBytes(StandardCharsets.US_ASCII)));
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(connection);
        List<Response> responses = parseResponses(connection.output.toByteArray());
        check(responses.size() == 2, "two keep-alive responses, got " + responses.size());
        check(responses.get(0).status == 200 && "pong".equals(responses.get(0).body), "first pong");
        check(responses.get(1).status == 200 && "pong".equals(responses.get(1).body), "second pong");
        check("keep-alive".equals(responses.get(0).header("connection")), "first keep-alive");
        check("keep-alive".equals(responses.get(1).header("connection")), "second keep-alive");
        check(connection.timeouts.get(0) == 15000, "first request starts with a 15s read budget");
        check(connection.countTimeouts(15000) > 0 && connection.countTimeouts(30000) >= 1,
                "reused waits use the 30s budget");
        check(connection.timeouts.get(connection.timeouts.size() - 1) == 30000,
                "the last request waits for the next first byte with the 30s idle budget");
        check(connection.timeouts.indexOf(30000) > 0,
                "no idle budget before the first request ended");
    }

    private static void rejectsBodyOnGetWithoutConsumingIt() throws Exception {
        String requests = "GET /ping HTTP/1.1\r\n" + AUTH
                + "Content-Length: 3\r\n\r\nabc";
        ScriptedConnection connection = new ScriptedConnection(
                new ByteArrayInputStream(requests.getBytes(StandardCharsets.US_ASCII)));
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(connection);
        List<Response> responses = parseResponses(connection.output.toByteArray());
        check(responses.size() == 1 && responses.get(0).status == 400, "GET body is rejected");
        check("close".equals(responses.get(0).header("connection")), "GET body closes");
    }

    private static void rejectsUnauthorizedBeforeRouting() throws Exception {
        String requests = "GET /ping HTTP/1.1\r\n\r\n"
                + "GET /ping HTTP/1.1\r\n" + AUTH + "\r\n";
        ScriptedConnection connection = new ScriptedConnection(
                new ByteArrayInputStream(requests.getBytes(StandardCharsets.US_ASCII)));
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(connection);
        List<Response> responses = parseResponses(connection.output.toByteArray());
        check(responses.size() == 1 && responses.get(0).status == 401, "401 then close");
        check("Bearer".equals(responses.get(0).header("www-authenticate")), "challenge header");
    }

    private static void rejectsUnknownPathAndMethod() throws Exception {
        ScriptedConnection unknown = new ScriptedConnection(new ByteArrayInputStream(
                ("GET /nope HTTP/1.1\r\n" + AUTH + "\r\n").getBytes(StandardCharsets.US_ASCII)));
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(unknown);
        check(parseResponses(unknown.output.toByteArray()).get(0).status == 404, "unknown path");

        ScriptedConnection post = new ScriptedConnection(new ByteArrayInputStream(
                ("POST /ping HTTP/1.1\r\n" + AUTH + "\r\n").getBytes(StandardCharsets.US_ASCII)));
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(post);
        List<Response> responses = parseResponses(post.output.toByteArray());
        check(responses.size() == 1 && responses.get(0).status == 405, "POST /ping is 405");
    }

    private static void closesIdleReusedConnection() throws Exception {
        final byte[] first = ("GET /ping HTTP/1.1\r\n" + AUTH + "\r\n")
                .getBytes(StandardCharsets.US_ASCII);
        InputStream idle = new InputStream() {
            private int index;

            @Override
            public int read() throws IOException {
                if (index < first.length) {
                    return first[index++];
                }
                throw new SocketTimeoutException();
            }

            @Override
            public int read(byte[] bytes, int offset, int length) throws IOException {
                if (index < first.length) {
                    int count = Math.min(length, first.length - index);
                    System.arraycopy(first, index, bytes, offset, count);
                    index += count;
                    return count;
                }
                throw new SocketTimeoutException();
            }
        };
        ScriptedConnection connection = new ScriptedConnection(idle);
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(connection);
        check(parseResponses(connection.output.toByteArray()).size() == 1,
                "idle timeout ends the connection without an extra response");
        check(connection.countTimeouts(30000) == 1
                        && connection.timeouts.get(connection.timeouts.size() - 1) == 30000,
                "idle wait uses 30s, got " + connection.timeouts);
    }

    private static void honorsHttp10AndExplicitClose() throws Exception {
        String requests = "GET /ping HTTP/1.0\r\n" + AUTH + "\r\n"
                + "GET /ping HTTP/1.1\r\n" + AUTH + "Connection: close\r\n\r\n";
        ScriptedConnection connection = new ScriptedConnection(
                new ByteArrayInputStream(requests.getBytes(StandardCharsets.US_ASCII)));
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler()).serve(connection);
        List<Response> responses = parseResponses(connection.output.toByteArray());
        check(responses.size() == 1 && "close".equals(responses.get(0).header("connection")),
                "HTTP/1.0 is not kept alive");
    }

    private static void servesHierarchyResponseBytes() throws Exception {
        String request = "GET /hierarchy?display=12&compressed=1&max_depth=50 HTTP/1.1\r\n"
                + AUTH + "\r\n";
        ScriptedConnection connection = new ScriptedConnection(
                new ByteArrayInputStream(request.getBytes(StandardCharsets.US_ASCII)));
        final String xml = "<hierarchy rotation=\"0\"></hierarchy>";
        new ShizukuU2Http(TOKEN, new FixedClock(), new ShizukuU2Http.Handler() {
            @Override
            public ShizukuU2Http.Response handle(ShizukuU2Http.Request request) {
                return new ShizukuU2Http.Response(200, "OK",
                        "application/xml; charset=utf-8",
                        xml.getBytes(StandardCharsets.UTF_8));
            }
        }).serve(connection);
        List<Response> responses = parseResponses(connection.output.toByteArray());
        check(responses.size() == 1 && responses.get(0).status == 200, "hierarchy status");
        check("application/xml; charset=utf-8".equals(
                responses.get(0).header("content-type")), "hierarchy content type");
        check(xml.equals(responses.get(0).body), "raw XML bytes");
        check("keep-alive".equals(responses.get(0).header("connection")), "hierarchy keeps alive");
    }

    private static void usesAcceptAnchoredFirstDeadline() throws Exception {
        String crlf = new String(new byte[] {13, 10}, StandardCharsets.US_ASCII);
        String request = "GET /ping HTTP/1.1" + crlf + AUTH + crlf;
        ScriptedConnection connection = new ScriptedConnection(
                new ByteArrayInputStream(request.getBytes(StandardCharsets.US_ASCII)));
        // The socket was accepted at time 0; the worker starts at 5000 and must
        // only get the remaining 10s of the 15s first-request budget.
        new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler())
                .serve(connection, 15000L);
        check(connection.timeouts.get(0) == 10000,
                "first read timeout = " + connection.timeouts.get(0) + ", want accept-anchored 10000");
        check(parseResponses(connection.output.toByteArray()).get(0).status == 200,
                "accept-anchored request still succeeds");
    }

    private static ScriptedConnection script(String data) {
        return new ScriptedConnection(new ByteArrayInputStream(data.getBytes(StandardCharsets.US_ASCII)));
    }

    private static int lastStatus(ShizukuU2Http http, String raw) throws Exception {
        ScriptedConnection connection = script(raw);
        http.serve(connection);
        List<Response> responses = parseResponses(connection.output.toByteArray());
        return responses.get(responses.size() - 1).status;
    }

    private static void rejectsUnsafePreview() throws Exception {
        ShizukuU2Http http = new ShizukuU2Http(TOKEN, new FixedClock(), new PongHandler());
        check(lastStatus(http, PREVIEW + "\r\n") == 401, "missing preview auth");
        check(lastStatus(http, PREVIEW + "Authorization: Bearer invalid\r\n\r\n") == 401, "bad auth");
        check(lastStatus(http, PREVIEW.replace("GET", "POST") + AUTH + "\r\n") == 405, "POST");
        for (String extra : new String[] {"Content-Length: 1\r\n\r\nx",
                "Transfer-Encoding: chunked\r\n\r\n0\r\n\r\n", "\r\nx"}) {
            check(lastStatus(http, PREVIEW + AUTH + extra) == 400, "forbidden body");
        }
        String valid = PREVIEW + AUTH + "\r\n";
        check(lastStatus(http, "GET /ping HTTP/1.1\r\n" + AUTH + "\r\n" + valid) == 400,
                "ordinary connection became preview");
        for (String fields : new String[] {"", "display=35", "until_ms=5150",
                "display=35&display=35", "until_ms=5150&until_ms=5150",
                "display=0&until_ms=5150", "display=&until_ms=5150", "display=-1&until_ms=5150",
                "display=035&until_ms=5150", "display=+35&until_ms=5150", "display=%33&until_ms=5150",
                "display=2147483648&until_ms=5150", "display=35&until_ms=",
                "display=35&until_ms=05150", "display=35&until_ms=5000", "display=35&until_ms=4999",
                "display=35&until_ms=5151", "display=35&until_ms=9223372036854775808",
                "display=35&until_ms=5150&", "display=35&until_ms=5150&display=35",
                "display=35&until_ms=5150&command=bad", "unknown=35&until_ms=5150"}) {
            check(lastStatus(http, valid.replace("display=35&until_ms=5150", fields)) == 400,
                    "bad preview parameters: " + fields);
        }
        check(lastStatus(http, valid.replace("display=35&until_ms=5150", "until_ms=5150&display=35"))
                == 200, "order of fields");
        ScriptedConnection delayed = script(valid);
        http.serve(delayed, 19999L);
        check(parseResponses(delayed.output.toByteArray()).get(0).status == 400,
                "accepted socket age was ignored");
        for (boolean late : new boolean[] {true, false}) {
            long[] now = {5000L};
            ScriptedConnection connection = new ScriptedConnection(
                    new ByteArrayInputStream(valid.getBytes(StandardCharsets.US_ASCII))) {
                @Override public String previewForeground(PreviewForeground.Query query) {
                    if (late) now[0] = query.until;
                    return late ? "none" : "not an enum";
                }
            };
            new ShizukuU2Http(TOKEN, () -> now[0], new PongHandler()).serve(connection);
            Response result = parseResponses(connection.output.toByteArray()).get(0);
            check("unknown".equals(result.body), "late or unsafe response escaped");
        }
    }

    private static void previewParser() throws Exception {
        byte[] shared = Files.readAllBytes(Paths.get(System.getProperty("preview.fixture")));
        for (int id : new int[] {35, 43, 51, 61, 77}) {
            PreviewForeground.Parser parser = new PreviewForeground.Parser(id);
            for (byte b : shared) check(parser.accept(new byte[] {b}, 1), "shared fixture");
            String want = id == 77 ? "unknown" : id == 35 || id == 43 ? "present" : "none";
            check(want.equals(parser.finish(true)), "shared fixture display " + id);
        }
        String header = "Display #35 (activities from top to bottom):\n";
        String resumed = "    topResumedActivity=ActivityRecord{cc u0 com.example.calc/.Main t12}\n";
        String task = "  * Task{aa #12 type=standard A=10012:com.example.calc U=0 visible=true}\n";
        check("none".equals(parse(header, true)), "complete empty target");
        check("present".equals(parse(header + resumed, true)), "resumed activity");
        check("unknown".equals(parse(header, false)), "incomplete Binder");
        check("unknown".equals(parse(header + task, false)), "partial positive evidence");
        String other = "Display #36 (activities from top to bottom):\n";
        for (String kind : new String[] {"VendorTask", "TaskRecord"}) {
            String record = kind + "{aa #12 A=10012:com.example U=0 visible=true}\n";
            check("unknown".equals(parse(header + "  " + record, true)), kind + " without bullet");
            check("none".equals(parse(header + other + "  " + record, true)), kind + " on another display");
            check("none".equals(parse(header + "    mLastTask=" + record, true)), kind + " field reference");
        }
        check("none".equals(parse(header + "    WindowState{visible=true}\n", true)),
                "unrelated visible child");
        for (String malformed : new String[] {
                header, "incomplete", "Permission Denial: denied\n", "java.lang.SecurityException\n",
                "Permission denied\n", "  * VendorTask{bad visible=true}\n",
                "  * topResumedActivity=unreadable\n", "  * TaskRecord{vendor visible=true}\n",
                "  * Task{aa #12 visible=false visible=unknown}\n",
                task + task.replace("true", "false"), "  * Task{hidden #12 visible=false} extra\n",
                "Exception occurred while dumping\n", "  * Task{vendor visible=true}\n",
                "  * Task{vendor visible=false}\n", "  * Task{aa #12 visible=true}\n",
                task.replace("true", "maybe"), task.replace("true", "true visible=false"),
                task.replace("}", ""), task.replace("  * ", "    * "), task.replace("#12", "#999999999999"),
                resumed.replace("t12", "t?"), resumed + resumed, resumed.replace(".Main", "--"),
                task + resumed.replace("t12", "t23"), task.replace("true", "false") + resumed}) {
            check("unknown".equals(parse(header + malformed, true)), "ambiguous display evidence");
        }
        PreviewForeground.Parser max = new PreviewForeground.Parser(35);
        byte[] chunk = new byte[8192];
        Arrays.fill(chunk, (byte) ' ');
        chunk[chunk.length - 1] = '\n';
        byte[] prefix = header.getBytes(StandardCharsets.US_ASCII);
        System.arraycopy(prefix, 0, chunk, 0, prefix.length);
        check(max.accept(chunk, chunk.length), "first chunk");
        Arrays.fill(chunk, 0, prefix.length, (byte) ' ');
        for (int i = chunk.length; i < 8 << 20; i += chunk.length) {
            check(max.accept(chunk, chunk.length), "premature size rejection");
        }
        check("none".equals(max.finish(true)), "8 MiB limit inclusive");
        check(!max.accept(chunk, 1) && "unknown".equals(max.finish(true)), "size overflow");
    }

    private static String parse(String raw, boolean completed) {
        PreviewForeground.Parser parser = new PreviewForeground.Parser(35);
        byte[] bytes = raw.getBytes(StandardCharsets.US_ASCII);
        parser.accept(bytes, bytes.length);
        return parser.finish(completed);
    }

    private static void waitFor(CountDownLatch latch) {
        try {
            check(latch.await(5, TimeUnit.SECONDS), "barrier timeout");
        } catch (InterruptedException interrupted) {
            throw new AssertionError(interrupted);
        }
    }

    private static void busyPhysicalWorkerDoesNotQueue() {
        CountDownLatch started = new CountDownLatch(1);
        CountDownLatch release = new CountDownLatch(1);
        CountDownLatch returned = new CountDownLatch(1);
        try {
            check(PreviewForeground.dispatch(() -> {
                started.countDown();
                waitFor(release);
                returned.countDown();
            }), "physical worker unavailable");
            waitFor(started);
            check(!PreviewForeground.dispatch(() -> { }), "stuck Binder acquired a second task");
        } finally {
            release.countDown();
        }
        waitFor(returned);
    }

    /** Exercise both the accept bound and the actual production worker pool on loopback. */
    private static void eightOrdinaryConnectionsWhilePreviewBlocked() throws Exception {
        CountDownLatch previewStarted = new CountDownLatch(1);
        CountDownLatch finishPreview = new CountDownLatch(1);
        CountDownLatch allOrdinary = new CountDownLatch(8);
        CountDownLatch finishOrdinary = new CountDownLatch(1);
        ShizukuU2Http http = new ShizukuU2Http(TOKEN, new FixedClock(), request -> {
            allOrdinary.countDown();
            waitFor(finishOrdinary);
            return ShizukuU2Http.Response.text(200, "OK", "pong");
        });
        ShizukuU2Http.PreviewReader reader = (socket, query) -> {
            previewStarted.countDown();
            waitFor(finishPreview);
            return "present";
        };
        List<Socket> peers = new ArrayList<>();
        try (ServerSocket listener = new ServerSocket(0, 12, InetAddress.getByName("127.0.0.1"))) {
            String ordinary = "GET /ping HTTP/1.1\r\n" + AUTH + "Connection: close\r\n\r\n";
            String probe = PREVIEW + AUTH + "\r\n";
            for (int i = 0; i <= 8; i++) {
                Socket peer = new Socket(listener.getInetAddress(), listener.getLocalPort());
                peers.add(peer);
                peer.setSoTimeout(5000);
                http.accept(listener.accept(), reader);
                peer.getOutputStream().write((i == 0 ? probe : ordinary).getBytes(StandardCharsets.US_ASCII));
                if (i == 0) {
                    waitFor(previewStarted);
                    check(lastStatus(http, probe) == 503, "second preview admitted");
                }
            }
            waitFor(allOrdinary);
            check(lastStatus(http, ordinary) == 503, "ninth ordinary connection admitted");
            finishOrdinary.countDown();
            for (int i = 1; i <= 8; i++) {
                check("pong".equals(networkResponse(peers.get(i)).body), "ordinary connection " + i);
            }
            finishPreview.countDown();
            check("present".equals(networkResponse(peers.get(0)).body), "preview reply");
        } finally {
            finishOrdinary.countDown();
            finishPreview.countDown();
            for (Socket socket : peers) socket.close();
        }
    }

    private static Response networkResponse(Socket socket) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        InputStream input = socket.getInputStream();
        int b;
        while ((b = input.read()) != -1) bytes.write(b);
        return parseResponses(bytes.toByteArray()).get(0);
    }

    // ------------------------------------------------------------- fixtures

    private static final class FixedClock implements ShizukuU2Http.Clock {
        @Override
        public long elapsedMillis() {
            return 5000L;
        }
    }

    private static final class PongHandler implements ShizukuU2Http.Handler {
        @Override
        public ShizukuU2Http.Response handle(ShizukuU2Http.Request request) {
            return ShizukuU2Http.Response.text(200, "OK", "pong");
        }
    }

    private static class ScriptedConnection implements ShizukuU2Http.Connection {
        private final InputStream input;
        final ByteArrayOutputStream output = new ByteArrayOutputStream();
        final List<Integer> timeouts = new ArrayList<Integer>();

        ScriptedConnection(InputStream input) {
            this.input = input;
        }

        @Override
        public InputStream input() {
            return input;
        }

        @Override
        public OutputStream output() {
            return output;
        }

        @Override
        public void setReadTimeout(int millis) {
            timeouts.add(millis);
        }

        @Override
        public String previewForeground(PreviewForeground.Query query) {
            check(query.display == 35 && query.until == 5150, "preview binding");
            return "none";
        }

        int countTimeouts(int value) {
            int count = 0;
            for (Integer timeout : timeouts) {
                if (timeout == value) {
                    count++;
                }
            }
            return count;
        }
    }

    private static final class Response {
        int status;
        final List<String[]> headers = new ArrayList<String[]>();
        String body = "";

        String header(String name) {
            for (String[] header : headers) {
                if (header[0].equals(name)) {
                    return header[1];
                }
            }
            return null;
        }
    }

    private static List<Response> parseResponses(byte[] bytes) {
        List<Response> responses = new ArrayList<Response>();
        int index = 0;
        while (index < bytes.length) {
            int headerEnd = indexOf(bytes, index, "\r\n\r\n".getBytes(StandardCharsets.US_ASCII));
            if (headerEnd < 0) {
                throw new AssertionError("unterminated response head");
            }
            String head = new String(bytes, index, headerEnd - index, StandardCharsets.US_ASCII);
            String[] lines = head.split("\r\n");
            Response response = new Response();
            String[] status = lines[0].split(" ");
            response.status = Integer.parseInt(status[1]);
            for (int line = 1; line < lines.length; line++) {
                int colon = lines[line].indexOf(':');
                response.headers.add(new String[] {
                        lines[line].substring(0, colon).trim().toLowerCase(java.util.Locale.ROOT),
                        lines[line].substring(colon + 1).trim()});
            }
            int bodyStart = headerEnd + 4;
            int length = Integer.parseInt(response.header("content-length"));
            response.body = new String(bytes, bodyStart, length, StandardCharsets.UTF_8);
            responses.add(response);
            index = bodyStart + length;
        }
        return responses;
    }

    private static int indexOf(byte[] bytes, int from, byte[] needle) {
        outer:
        for (int i = from; i + needle.length <= bytes.length; i++) {
            for (int j = 0; j < needle.length; j++) {
                if (bytes[i + j] != needle[j]) {
                    continue outer;
                }
            }
            return i;
        }
        return -1;
    }

    private static void check(boolean condition, String description) {
        if (!condition) {
            throw new AssertionError(description);
        }
    }
}
