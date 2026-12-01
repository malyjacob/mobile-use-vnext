package com.mobileuse.vnext.probe;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.io.InputStream;

/**
 * Host JVM fixture tests for the bounded reader. No Android SDK or device is
 * involved; {@code test.ps1} compiles and runs this class against JDK 8 API.
 */
public final class BoundedStreamReaderTest {

    private BoundedStreamReaderTest() {
    }

    public static void main(String[] args) throws Exception {
        fullReadMatchesDigest();
        overLimitStopsAtCap();
        earlyCloseIsTruncated();
        wrongBytesAreChecksumMismatch();
        missingOutcomeIsOutcomeMissing();
        readErrorIsReported();
        exactCapEofIsEof();
        longerStreamIsLengthMismatch();
        System.out.println("BoundedStreamReaderTest PASS");
    }

    static byte[] fullSample() {
        byte[] bytes = new byte[ProbeSample.BYTES];
        ProbeSample.fill(bytes, 0, bytes.length, 0);
        return bytes;
    }

    static byte[] prefixSample(int length) {
        byte[] bytes = new byte[length];
        ProbeSample.fill(bytes, 0, length, 0);
        return bytes;
    }

    static void fullReadMatchesDigest() {
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ByteArrayInputStream(fullSample()), 4L << 20);
        require(BoundedStreamReader.STATUS_EOF.equals(read.status), "full status " + read.status);
        require(read.bytes == ProbeSample.BYTES, "full bytes " + read.bytes);
        require(ProbeSample.EXPECTED_SHA256.equals(read.sha256), "full digest " + read.sha256);
        require(StreamVerdict.COMPLETE.equals(
                StreamVerdict.classify(read, ProbeSample.BYTES, true, true)), "full verdict");
    }

    static void overLimitStopsAtCap() {
        long cap = 1L << 20;
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ByteArrayInputStream(fullSample()), cap);
        require(BoundedStreamReader.STATUS_OVER_LIMIT.equals(read.status), "cap status " + read.status);
        require(read.bytes == cap, "cap bytes " + read.bytes);
        require(StreamVerdict.OVER_LIMIT.equals(
                StreamVerdict.classify(read, ProbeSample.BYTES, false, true)), "cap verdict");
    }

    static void earlyCloseIsTruncated() {
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ByteArrayInputStream(prefixSample(512 * 1024)), 4L << 20);
        require(BoundedStreamReader.STATUS_EOF.equals(read.status), "early status " + read.status);
        require(read.bytes == 512 * 1024, "early bytes " + read.bytes);
        require(StreamVerdict.TRUNCATED.equals(
                StreamVerdict.classify(read, ProbeSample.BYTES, true, true)), "early verdict");
    }

    static void wrongBytesAreChecksumMismatch() {
        byte[] bytes = fullSample();
        bytes[1024] = (byte) (bytes[1024] ^ 0x5A);
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ByteArrayInputStream(bytes), 4L << 20);
        require(read.bytes == ProbeSample.BYTES, "mismatch bytes " + read.bytes);
        require(!ProbeSample.EXPECTED_SHA256.equals(read.sha256), "mismatch digest unchanged");
        require(StreamVerdict.CHECKSUM_MISMATCH.equals(
                StreamVerdict.classify(read, ProbeSample.BYTES, false, true)), "mismatch verdict");
    }

    static void missingOutcomeIsOutcomeMissing() {
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ByteArrayInputStream(fullSample()), 4L << 20);
        require(StreamVerdict.OUTCOME_MISSING.equals(
                StreamVerdict.classify(read, ProbeSample.BYTES, true, false)), "outcome verdict");
    }

    static void readErrorIsReported() {
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ThrowingStream(prefixSample(4096)), 4L << 20);
        require(BoundedStreamReader.STATUS_READ_ERROR.equals(read.status), "error status " + read.status);
        require(read.bytes == 4096, "error bytes " + read.bytes);
        require(StreamVerdict.READ_ERROR.equals(
                StreamVerdict.classify(read, ProbeSample.BYTES, false, false)), "error verdict");
    }

    static void exactCapEofIsEof() {
        long cap = 1L << 20;
        byte[] bytes = prefixSample((int) cap);
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ByteArrayInputStream(bytes), cap);
        require(BoundedStreamReader.STATUS_EOF.equals(read.status), "exact cap status " + read.status);
        require(read.bytes == cap, "exact cap bytes " + read.bytes);
        require(StreamVerdict.COMPLETE.equals(StreamVerdict.classify(read, cap, true, true)), "exact cap verdict");
    }

    static void longerStreamIsLengthMismatch() {
        BoundedStreamReader.ReadResult read =
                BoundedStreamReader.read(new ByteArrayInputStream(prefixSample(ProbeSample.BYTES + 1)), 4L << 20);
        require(read.bytes == ProbeSample.BYTES + 1L, "long bytes " + read.bytes);
        require(StreamVerdict.LENGTH_MISMATCH.equals(
                StreamVerdict.classify(read, ProbeSample.BYTES, true, true)), "long verdict");
    }

    static void require(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }

    /** Returns some bytes, then fails like a closed pipe or ABI mismatch. */
    static final class ThrowingStream extends InputStream {
        private final byte[] prefix;
        private int position;

        ThrowingStream(byte[] prefix) {
            this.prefix = prefix;
        }

        @Override
        public int read() throws IOException {
            byte[] one = new byte[1];
            int read = read(one, 0, 1);
            return read < 0 ? -1 : one[0] & 0xFF;
        }

        @Override
        public int read(byte[] buffer, int offset, int length) throws IOException {
            if (position >= prefix.length) {
                throw new IOException("simulated read failure");
            }
            int count = Math.min(length, prefix.length - position);
            System.arraycopy(prefix, position, buffer, offset, count);
            position += count;
            return count;
        }
    }
}