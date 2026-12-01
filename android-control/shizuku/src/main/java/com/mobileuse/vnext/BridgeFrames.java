package com.mobileuse.vnext;

import org.json.JSONObject;

import java.io.EOFException;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.Charset;
import java.security.MessageDigest;

/**
 * Bounded framing shared by the development-only private bridge.
 *
 * <p>The wire format is frozen with the Go service: one ASCII line with a
 * 256-byte ceiling for handshakes and invitations, one big-endian uint32 JSON
 * length plus 1..4096 JSON bytes for every request, a 1..8192 reply JSON frame,
 * the two declared payloads and a final four-byte zero proof. Frames are read
 * exactly; truncation, oversize and invalid bytes fail closed and never execute
 * work.
 */
final class BridgeFrames {

    static final Charset UTF_8 = Charset.forName("UTF-8");
    static final int MAX_HANDSHAKE_BYTES = ShizukuBridgeRules.MAX_HANDSHAKE_BYTES;
    static final int MAX_REQUEST_JSON_BYTES = ShizukuBridgeRules.MAX_REQUEST_JSON_BYTES;
    static final int MAX_REPLY_JSON_BYTES = ShizukuBridgeRules.MAX_REPLY_JSON_BYTES;
    static final byte[] EMPTY = new byte[0];

    private BridgeFrames() {
    }

    /** Reads one printable ASCII line without its LF; null on a clean EOF. */
    static String readLine(InputStream input, int limit) throws IOException {
        StringBuilder line = new StringBuilder();
        int total = 0;
        while (true) {
            int value = input.read();
            if (value < 0) {
                if (total == 0) {
                    return null;
                }
                throw new EOFException("line_truncated");
            }
            total++;
            if (total > limit) {
                throw new IOException("line_too_long");
            }
            if (value == '\n') {
                return line.toString();
            }
            if (value < 0x20 || value > 0x7e) {
                throw new IOException("line_invalid");
            }
            line.append((char) value);
        }
    }

    /** Returns -1 on EOF before the first length byte; never returns a negative count otherwise. */
    static long readUnsignedFrameLength(InputStream input) throws IOException {
        int first = input.read();
        if (first < 0) {
            return -1L;
        }
        int second = readByte(input);
        int third = readByte(input);
        int fourth = readByte(input);
        return ((long) first << 24) | ((long) second << 16) | ((long) third << 8) | (long) fourth;
    }

    static JSONObject readJsonFrame(InputStream input) throws IOException {
        long length = readUnsignedFrameLength(input);
        if (length < 1L || length > MAX_REQUEST_JSON_BYTES) {
            throw new IOException("json_length");
        }
        byte[] payload = readExact(input, (int) length);
        try {
            return new JSONObject(new String(payload, UTF_8));
        } catch (Throwable error) {
            throw new IOException("json_invalid");
        }
    }

    static byte[] readExact(InputStream input, int length) throws IOException {
        byte[] value = new byte[length];
        int offset = 0;
        while (offset < length) {
            int read = input.read(value, offset, length - offset);
            if (read < 0) {
                throw new EOFException("frame_truncated");
            }
            offset += read;
        }
        return value;
    }

    static void writeJsonFrame(OutputStream output, JSONObject json) throws IOException {
        byte[] payload = json.toString().getBytes(UTF_8);
        if (payload.length < 1 || payload.length > MAX_REPLY_JSON_BYTES) {
            throw new IOException("json_length");
        }
        writeInt(output, payload.length);
        output.write(payload);
    }

    static void writeInt(OutputStream output, int value) throws IOException {
        output.write((value >>> 24) & 0xff);
        output.write((value >>> 16) & 0xff);
        output.write((value >>> 8) & 0xff);
        output.write(value & 0xff);
    }

    static void writeZeroProof(OutputStream output) throws IOException {
        output.write(0);
        output.write(0);
        output.write(0);
        output.write(0);
    }

    static boolean constantTimeEquals(String left, String right) {
        if (left == null || right == null) {
            return false;
        }
        return MessageDigest.isEqual(left.getBytes(UTF_8), right.getBytes(UTF_8));
    }

    /** Exactly 64 lowercase hexadecimal characters, matching the Go token validator. */
    static boolean isLowerHex64(String value) {
        if (value == null || value.length() != 64) {
            return false;
        }
        for (int i = 0; i < value.length(); i++) {
            char character = value.charAt(i);
            if ((character < '0' || character > '9')
                    && (character < 'a' || character > 'f')) {
                return false;
            }
        }
        return true;
    }

    /** Non-empty visible ASCII without spaces or control characters. */
    static boolean isVisibleAscii(String value, int maxLength) {
        if (value == null || value.isEmpty() || value.length() > maxLength) {
            return false;
        }
        for (int i = 0; i < value.length(); i++) {
            char character = value.charAt(i);
            if (character < 0x21 || character > 0x7e) {
                return false;
            }
        }
        return true;
    }

    /** Non-empty decimal that fits a signed long; used for generations and request ids. */
    static boolean isDecimal(String value, int maxDigits) {
        if (value == null || value.isEmpty() || value.length() > maxDigits) {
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

    static long parseDecimal(String value) throws IOException {
        if (!isDecimal(value, 18)) {
            throw new IOException("number_invalid");
        }
        try {
            return Long.parseLong(value);
        } catch (NumberFormatException error) {
            throw new IOException("number_invalid");
        }
    }

    static String toHex(byte[] bytes) {
        char[] digits = "0123456789abcdef".toCharArray();
        char[] out = new char[bytes.length * 2];
        for (int i = 0; i < bytes.length; i++) {
            int value = bytes[i] & 0xff;
            out[i * 2] = digits[value >>> 4];
            out[i * 2 + 1] = digits[value & 0x0f];
        }
        return new String(out);
    }

    private static int readByte(InputStream input) throws IOException {
        int value = input.read();
        if (value < 0) {
            throw new EOFException("frame_truncated");
        }
        return value;
    }
}