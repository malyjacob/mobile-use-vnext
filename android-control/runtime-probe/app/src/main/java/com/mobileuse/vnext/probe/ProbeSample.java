package com.mobileuse.vnext.probe;

/**
 * The deterministic 2 MiB sample shared by the probe's user service and the host
 * JVM fixtures. The pattern must not change without updating {@link #EXPECTED_SHA256}
 * in the same change: the probe compares the received bytes against this digest
 * and never trusts the service's own report alone.
 */
public final class ProbeSample {

    public static final int BYTES = 2 * 1024 * 1024;

    public static final String EXPECTED_SHA256 =
            "15d80ba308304e391a817479e20a3922787105dfdff12e2251e83d80f8c32195";

    private ProbeSample() {
    }

    /** One pattern byte at {@code index}. Values repeat every 256 indexes. */
    public static byte value(int index) {
        return (byte) ((index * 31 + 7) & 0xFF);
    }

    /** Fills {@code length} bytes starting at {@code offset}, as if from {@code startIndex}. */
    public static void fill(byte[] buffer, int offset, int length, int startIndex) {
        for (int i = 0; i < length; i++) {
            buffer[offset + i] = value(startIndex + i);
        }
    }
}