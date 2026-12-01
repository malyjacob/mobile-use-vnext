package com.mobileuse.vnext.probe;

/**
 * Turns raw read facts plus the service's completion proof into one closed
 * classification. The four required outcomes are {@code complete},
 * {@code over_limit}, {@code truncated}, {@code checksum_mismatch} and
 * {@code outcome_missing}; {@code length_mismatch} and {@code read_error} are
 * additional safety classifications for malformed fixtures and never replace
 * one of the required ones.
 *
 * <p>Pure Java so the host JVM tests can exercise it directly.
 */
public final class StreamVerdict {

    public static final String COMPLETE = "complete";
    public static final String OVER_LIMIT = "over_limit";
    public static final String TRUNCATED = "truncated";
    public static final String CHECKSUM_MISMATCH = "checksum_mismatch";
    public static final String OUTCOME_MISSING = "outcome_missing";
    public static final String LENGTH_MISMATCH = "length_mismatch";
    public static final String READ_ERROR = "read_error";

    private StreamVerdict() {
    }

    /**
     * @param read           facts from {@link BoundedStreamReader}
     * @param expectedBytes  bytes the service declared it would write
     * @param digestMatches  received digest equals the independent expectation
     * @param outcomePresent the service returned a well-formed success proof
     *                       whose written count equals the declared count
     */
    public static String classify(
            BoundedStreamReader.ReadResult read,
            long expectedBytes,
            boolean digestMatches,
            boolean outcomePresent) {
        if (read == null || BoundedStreamReader.STATUS_READ_ERROR.equals(read.status)) {
            return READ_ERROR;
        }
        if (BoundedStreamReader.STATUS_OVER_LIMIT.equals(read.status)) {
            return OVER_LIMIT;
        }
        if (read.bytes < expectedBytes) {
            return TRUNCATED;
        }
        if (read.bytes > expectedBytes) {
            return LENGTH_MISMATCH;
        }
        if (!digestMatches) {
            return CHECKSUM_MISMATCH;
        }
        if (!outcomePresent) {
            return OUTCOME_MISSING;
        }
        return COMPLETE;
    }
}