package com.mobileuse.vnext.probe;

import java.io.IOException;
import java.io.InputStream;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;

/**
 * Reads one byte stream with a hard cap and reports raw facts only: bytes read,
 * SHA-256 of exactly those bytes, and whether a cap or a read error stopped the
 * read instead of EOF. Business completeness is decided by {@link StreamVerdict}.
 *
 * <p>The class uses java.io and java.security only, so the host JVM tests can
 * exercise it without an Android device or SDK.
 */
public final class BoundedStreamReader {

    public static final String STATUS_EOF = "eof";
    public static final String STATUS_OVER_LIMIT = "over_limit";
    public static final String STATUS_READ_ERROR = "read_error";

    private static final int BUFFER_BYTES = 64 * 1024;

    private BoundedStreamReader() {
    }

    /** Immutable read facts. {@code sha256} is lowercase hex of the received bytes. */
    public static final class ReadResult {
        public final String status;
        public final long bytes;
        public final String sha256;

        ReadResult(String status, long bytes, String sha256) {
            this.status = status;
            this.bytes = bytes;
            this.sha256 = sha256;
        }
    }

    /**
     * Reads until EOF or until {@code capBytes} bytes were consumed, then probes
     * one more byte to tell an exact-cap EOF from an over-limit stream.
     */
    public static ReadResult read(InputStream input, long capBytes) {
        if (input == null) {
            throw new IllegalArgumentException("input");
        }
        if (capBytes <= 0) {
            throw new IllegalArgumentException("cap");
        }
        MessageDigest digest;
        try {
            digest = MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException("SHA-256 unavailable");
        }
        byte[] buffer = new byte[BUFFER_BYTES];
        long total = 0;
        try {
            while (true) {
                long remaining = capBytes - total;
                if (remaining <= 0) {
                    int extra = input.read();
                    return new ReadResult(
                            extra < 0 ? STATUS_EOF : STATUS_OVER_LIMIT, total, hex(digest.digest()));
                }
                int want = (int) Math.min(buffer.length, remaining);
                int read = input.read(buffer, 0, want);
                if (read < 0) {
                    return new ReadResult(STATUS_EOF, total, hex(digest.digest()));
                }
                if (read == 0) {
                    continue;
                }
                digest.update(buffer, 0, read);
                total += read;
            }
        } catch (IOException e) {
            return new ReadResult(STATUS_READ_ERROR, total, hex(digest.digest()));
        }
    }

    static String hex(byte[] bytes) {
        char[] digits = "0123456789abcdef".toCharArray();
        char[] out = new char[bytes.length * 2];
        for (int i = 0; i < bytes.length; i++) {
            int value = bytes[i] & 0xFF;
            out[i * 2] = digits[value >>> 4];
            out[i * 2 + 1] = digits[value & 0x0F];
        }
        return new String(out);
    }
}