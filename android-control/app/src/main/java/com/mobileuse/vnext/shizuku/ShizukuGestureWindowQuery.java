package com.mobileuse.vnext.shizuku;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.util.Locale;

/**
 * Pre-DOWN window short query against the managed u2 wrapper.
 *
 * <p>{@code GET /windows?display=<id>} is authenticated with the bearer the
 * user service received in {@code startU2} and returns only that display's
 * bounded window records. This class accepts the documented record fields
 * {@code id}/{@code window_id}, {@code type}, {@code layer}, {@code package},
 * {@code bounds} and {@code touchable}; a missing or mistyped record fails
 * closed. No package name, coordinate or response text is ever logged.</p>
 */
final class ShizukuGestureWindowQuery {

    private static final int MAX_RESPONSE_BYTES = 256 << 10;
    private static final int MAX_HEADER_BYTES = 8 << 10;
    private static final int MAX_TIMEOUT_MS = 500;
    private static final int MAX_LINE_BYTES = 2048;
    // The u2 short query emits at most 128 source-ordered window records.
    private static final int MAX_WINDOWS = 128;
    private static final byte[] LOOPBACK = new byte[] {127, 0, 0, 1};

    private ShizukuGestureWindowQuery() {
    }

    /**
     * True only when every checked point is covered by the unique highest-layer
     * window and that window matches the expected identity exactly.
     */
    static boolean matches(String bearer, int port, int displayId, int timeoutMs,
            int windowId, int windowType, String windowPackage, int[] bounds, int[] touchable,
            int[][] points) {
        if (bearer == null || port < 1 || port > 65535 || displayId < 0
                || points == null || points.length < 1 || points.length > 2
                || timeoutMs < 1 || touchable == null) {
            return false;
        }
        String body = fetch(bearer, port, displayId, timeoutMs);
        if (body == null) {
            return false;
        }
        WindowRecord[] windows = parse(body, displayId);
        if (windows == null) {
            return false;
        }
        for (int[] point : points) {
            if (point == null || point.length != 2) {
                return false;
            }
            WindowRecord highest = uniqueHighestAt(windows, point[0], point[1]);
            if (highest == null || !highest.matches(windowId, windowType, windowPackage,
                    bounds, touchable)) {
                return false;
            }
        }
        return true;
    }

    private static String fetch(String bearer, int port, int displayId, int timeoutMs) {
        int bounded = Math.max(1, Math.min(timeoutMs, MAX_TIMEOUT_MS));
        Socket socket = new Socket();
        try {
            socket.connect(new InetSocketAddress(
                    InetAddress.getByAddress(LOOPBACK), port), bounded);
            socket.setSoTimeout(bounded);
            OutputStream output = socket.getOutputStream();
            String request = "GET /windows?display=" + displayId + " HTTP/1.1\r\n"
                    + "Host: 127.0.0.1:" + port + "\r\n"
                    + "Authorization: Bearer " + bearer + "\r\n"
                    + "Accept: application/json\r\n"
                    + "Connection: close\r\n\r\n";
            output.write(request.getBytes(StandardCharsets.US_ASCII));
            output.flush();

            InputStream input = socket.getInputStream();
            String status = readLine(input);
            if (status == null || !(status.startsWith("HTTP/1.1 200 ")
                    || status.equals("HTTP/1.1 200"))) {
                return null;
            }
            int contentLength = -1;
            int headerBytes = status.length();
            while (true) {
                String line = readLine(input);
                if (line == null) {
                    return null;
                }
                headerBytes += line.length() + 2;
                if (headerBytes > MAX_HEADER_BYTES) {
                    return null;
                }
                if (line.isEmpty()) {
                    break;
                }
                int colon = line.indexOf(':');
                if (colon <= 0) {
                    return null;
                }
                String name = line.substring(0, colon).trim().toLowerCase(Locale.ROOT);
                String value = line.substring(colon + 1).trim();
                if ("content-length".equals(name)) {
                    try {
                        contentLength = Integer.parseInt(value);
                    } catch (NumberFormatException malformed) {
                        return null;
                    }
                    if (contentLength < 0 || contentLength > MAX_RESPONSE_BYTES) {
                        return null;
                    }
                }
            }
            if (contentLength < 0) {
                return null;
            }
            byte[] body = new byte[contentLength];
            int offset = 0;
            while (offset < contentLength) {
                int read = input.read(body, offset, contentLength - offset);
                if (read < 0) {
                    return null;
                }
                offset += read;
            }
            return new String(body, StandardCharsets.UTF_8);
        } catch (IOException | RuntimeException error) {
            return null;
        } finally {
            try {
                socket.close();
            } catch (IOException ignored) {
                // The descriptor is already unusable.
            }
        }
    }

    /** One CRLF line; null on EOF before a complete line or past the bound. */
    private static String readLine(InputStream input) throws IOException {
        ByteArrayOutputStream buffer = new ByteArrayOutputStream();
        while (true) {
            int value = input.read();
            if (value < 0) {
                return null;
            }
            if (value == '\n') {
                byte[] bytes = buffer.toByteArray();
                int length = bytes.length;
                if (length > 0 && bytes[length - 1] == '\r') {
                    length--;
                }
                return new String(bytes, 0, length, StandardCharsets.US_ASCII);
            }
            if (buffer.size() >= MAX_LINE_BYTES) {
                return null;
            }
            buffer.write(value);
        }
    }

    /**
     * Parses the documented window list. Returns null for any malformed root,
     * display mismatch, oversized list or record that cannot be ordered.
     */
    private static WindowRecord[] parse(String body, int expectedDisplayId) {
        try {
            String trimmed = body.trim();
            if (trimmed.isEmpty()) {
                return null;
            }
            JSONArray array;
            if (trimmed.charAt(0) == '[') {
                array = new JSONArray(trimmed);
            } else {
                JSONObject root = new JSONObject(trimmed);
                if (root.has("display_id")) {
                    Object value = root.opt("display_id");
                    if (!(value instanceof Integer)
                            || ((Integer) value).intValue() != expectedDisplayId) {
                        return null;
                    }
                }
                Object windows = root.opt("windows");
                if (!(windows instanceof JSONArray)) {
                    return null;
                }
                array = (JSONArray) windows;
            }
            if (array.length() > MAX_WINDOWS) {
                return null;
            }
            WindowRecord[] records = new WindowRecord[array.length()];
            for (int i = 0; i < array.length(); i++) {
                Object element = array.opt(i);
                if (!(element instanceof JSONObject)) {
                    return null;
                }
                WindowRecord record = WindowRecord.parse((JSONObject) element);
                if (record == null) {
                    return null;
                }
                records[i] = record;
            }
            return records;
        } catch (JSONException | RuntimeException error) {
            return null;
        }
    }

    private static WindowRecord uniqueHighestAt(WindowRecord[] windows, int x, int y) {
        WindowRecord highest = null;
        boolean ambiguous = false;
        for (WindowRecord window : windows) {
            if (!window.covers(x, y)) {
                continue;
            }
            if (highest == null || window.layer > highest.layer) {
                highest = window;
                ambiguous = false;
            } else if (window.layer == highest.layer) {
                ambiguous = true;
            }
        }
        return ambiguous ? null : highest;
    }

    private static final class WindowRecord {
        final int id;
        final int type;
        final int layer;
        final String packageName;
        final int[] bounds;
        final int[] touchable;

        WindowRecord(int id, int type, int layer, String packageName, int[] bounds,
                int[] touchable) {
            this.id = id;
            this.type = type;
            this.layer = layer;
            this.packageName = packageName;
            this.bounds = bounds;
            this.touchable = touchable;
        }

        static WindowRecord parse(JSONObject element) {
            Object layerValue = element.opt("layer");
            if (!(layerValue instanceof Integer)) {
                return null;
            }
            Integer id = intMember(element, "id");
            if (id == null) {
                id = intMember(element, "window_id");
            }
            Integer type = intMember(element, "type");
            String packageName = stringMember(element, "package");
            if (packageName == null) {
                packageName = stringMember(element, "app_package");
            }
            int[] bounds = rect(element, "bounds");
            int[] touchable = rect(element, "touchable");
            if (touchable == null) {
                touchable = rect(element, "touchable_bounds");
            }
            if (touchable == null) {
                return null;
            }
            return new WindowRecord(id == null ? -1 : id.intValue(),
                    type == null ? -1 : type.intValue(),
                    ((Integer) layerValue).intValue(), packageName, bounds, touchable);
        }

        boolean covers(int x, int y) {
            // Static window selection uses the window's bounding rectangle;
            // the touchable region is identity evidence, not the winner rule.
            return bounds != null && x >= bounds[0] && y >= bounds[1]
                    && x < bounds[2] && y < bounds[3];
        }

        boolean matches(int expectedId, int expectedType, String expectedPackage,
                int[] expectedBounds, int[] expectedTouchable) {
            return id == expectedId && type == expectedType
                    && expectedPackage != null && expectedPackage.equals(packageName)
                    && sameRect(bounds, expectedBounds)
                    && sameRect(touchable, expectedTouchable);
        }
    }

    private static Integer intMember(JSONObject object, String key) {
        Object value = object.opt(key);
        return value instanceof Integer ? (Integer) value : null;
    }

    private static String stringMember(JSONObject object, String key) {
        Object value = object.opt(key);
        return value instanceof String ? (String) value : null;
    }

    /**
     * Accepts a flat {@code [left,top,right,bottom]} rectangle or an array of
     * rectangles whose union bounding box is used (multi-rect touchable
     * regions are reported through that bounded form).
     */
    private static int[] rect(JSONObject object, String key) {
        Object value = object.opt(key);
        if (value instanceof JSONArray) {
            return rectFromArray((JSONArray) value);
        }
        return null;
    }

    private static int[] rectFromArray(JSONArray array) {
        if (array.length() == 4) {
            int[] flat = flatRect(array);
            if (flat != null) {
                return flat;
            }
        }
        int[] union = null;
        for (int i = 0; i < array.length(); i++) {
            Object element = array.opt(i);
            if (!(element instanceof JSONArray)) {
                return null;
            }
            int[] rect = flatRect((JSONArray) element);
            if (rect == null) {
                return null;
            }
            if (union == null) {
                union = rect;
            } else {
                union[0] = Math.min(union[0], rect[0]);
                union[1] = Math.min(union[1], rect[1]);
                union[2] = Math.max(union[2], rect[2]);
                union[3] = Math.max(union[3], rect[3]);
            }
        }
        return union;
    }

    private static int[] flatRect(JSONArray array) {
        int[] rect = new int[4];
        for (int i = 0; i < 4; i++) {
            Object value = array.opt(i);
            if (!(value instanceof Integer)) {
                return null;
            }
            rect[i] = ((Integer) value).intValue();
        }
        if (rect[0] < 0 || rect[1] < 0 || rect[2] < rect[0] || rect[3] < rect[1]) {
            return null;
        }
        return rect;
    }

    private static boolean sameRect(int[] actual, int[] expected) {
        if (actual == null || expected == null || actual.length != 4 || expected.length != 4) {
            return false;
        }
        for (int i = 0; i < 4; i++) {
            if (actual[i] != expected[i]) {
                return false;
            }
        }
        return true;
    }
}