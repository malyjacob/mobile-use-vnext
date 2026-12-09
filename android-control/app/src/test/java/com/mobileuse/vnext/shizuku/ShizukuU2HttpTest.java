package com.mobileuse.vnext.shizuku;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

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

    private static final class ScriptedConnection implements ShizukuU2Http.Connection {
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
