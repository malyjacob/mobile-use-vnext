package com.mobileuse.vnext.probe;

/**
 * Host JVM fixture tests for the stream classification. Each required outcome
 * has its own case so a broken branch cannot hide behind another one.
 */
public final class StreamVerdictTest {

    private StreamVerdictTest() {
    }

    public static void main(String[] args) throws Exception {
        complete();
        overLimitWinsOverLength();
        truncatedWhenShort();
        checksumMismatchWhenBytesDiffer();
        outcomeMissingWhenProofAbsent();
        lengthMismatchWhenLonger();
        readErrorFromReader();
        nullReadIsReadError();
        System.out.println("StreamVerdictTest PASS");
    }

    static BoundedStreamReader.ReadResult read(String status, long bytes) {
        return new BoundedStreamReader.ReadResult(status, bytes, "sha");
    }

    static void check(String expected, String actual) {
        if (!expected.equals(actual)) {
            throw new AssertionError("expected " + expected + " but was " + actual);
        }
    }

    static void complete() {
        check(StreamVerdict.COMPLETE, StreamVerdict.classify(
                read(BoundedStreamReader.STATUS_EOF, 2097152), 2097152, true, true));
    }

    static void overLimitWinsOverLength() {
        check(StreamVerdict.OVER_LIMIT, StreamVerdict.classify(
                read(BoundedStreamReader.STATUS_OVER_LIMIT, 1048576), 2097152, true, true));
    }

    static void truncatedWhenShort() {
        check(StreamVerdict.TRUNCATED, StreamVerdict.classify(
                read(BoundedStreamReader.STATUS_EOF, 524288), 2097152, true, true));
    }

    static void checksumMismatchWhenBytesDiffer() {
        check(StreamVerdict.CHECKSUM_MISMATCH, StreamVerdict.classify(
                read(BoundedStreamReader.STATUS_EOF, 2097152), 2097152, false, true));
    }

    static void outcomeMissingWhenProofAbsent() {
        check(StreamVerdict.OUTCOME_MISSING, StreamVerdict.classify(
                read(BoundedStreamReader.STATUS_EOF, 2097152), 2097152, true, false));
    }

    static void lengthMismatchWhenLonger() {
        check(StreamVerdict.LENGTH_MISMATCH, StreamVerdict.classify(
                read(BoundedStreamReader.STATUS_EOF, 2097153), 2097152, true, true));
    }

    static void readErrorFromReader() {
        check(StreamVerdict.READ_ERROR, StreamVerdict.classify(
                read(BoundedStreamReader.STATUS_READ_ERROR, 4096), 2097152, true, true));
    }

    static void nullReadIsReadError() {
        check(StreamVerdict.READ_ERROR, StreamVerdict.classify(null, 2097152, true, true));
    }
}