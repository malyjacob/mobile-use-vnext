package com.mobileuse.vnext.shizuku;

import com.mobileuse.vnext.shizuku.VisualThumbnailSampler.Size;
import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.concurrent.TimeUnit;

public final class VisualThumbnailSamplerTest {
    public static void main(String[] args) throws Exception {
        testArgs();
        testStream();
        testProcessExit();
        testThinLine();
        testBadSource();
        testFrame();
        System.out.println("VisualThumbnailSamplerTest passed");
    }

    private static void testArgs() {
        String max = "18446744073709551615";
        ShizukuServiceRules.Thumbnail spec = ShizukuServiceRules.parseThumbnail(max + " 256");
        check(spec != null && spec.max == 256 && Arrays.equals(spec.argv,
                new String[]{"/system/bin/screencap", "-d", max}), "fixed argv");
        check(ShizukuServiceRules.parseThumbnail("0 32") != null, "uint64 lower bound");
        for (String arg : new String[]{null, "", "01 32", "12  32", "12 32 ", "12 032",
                "12 31", "12 257", "18446744073709551616 32", "1 32\n", "1;exit 32", "1 +32"}) {
            check(ShizukuServiceRules.parseThumbnail(arg) == null, "invalid primitive");
        }
    }

    private static byte[] raw(int width, int height, int format, int bytes) {
        byte[] raw = ByteBuffer.allocate(16 + bytes).order(ByteOrder.LITTLE_ENDIAN)
                .putInt(width).putInt(height).putInt(format).putInt(42).array();
        for (int i = 16; i < raw.length; i++) raw[i] = (byte) (i - 16);
        return raw;
    }

    private static void testStream() throws Exception {
        // Shared vector: rows of sequential bytes modulo 256 starting at the first R.
        for (int format : new int[]{1, 2}) {
            byte[] raw = raw(67, 35, format, 67 * 35 * 4);
            byte[] bytes = VisualThumbnailSampler.read(new ByteArrayInputStream(raw) {
                @Override public int read(byte[] b, int off, int len) {
                    check(len <= 67 * 4, "read beyond row");
                    return super.read(b, off, Math.min(7, len));
                }
            }, 32, () -> true);
            check(bytes.length == 28 + 32 * 17 * 3 && new Size(67, 35, 32).accepts(bytes, 2, 0),
                    "odd source");
            MessageDigest sha = MessageDigest.getInstance("SHA-256");
            sha.update(bytes, 28, bytes.length - 28);
            StringBuilder hex = new StringBuilder();
            for (byte b : sha.digest()) hex.append(String.format("%02x", b & 255));
            check(hex.toString().equals(
                    "d06017417fb278733d60516500bd70900d60021e4dc06b418ef24ccb40f88a84"),
                    "RGB box average");
        }
        check(new Size(64, 3, 32).thumbHeight == 2, "half up");
        check(new Size(1, 16384, 32).thumbWidth == 1, "minimum one pixel");
        check(new Size(3, 4, 32).thumbHeight == 4, "no upscale");
    }

    // A fake clock tests the requested wait slices, not scheduler-dependent wall time.
    // EOF can precede exit. Only a confirmed zero exit strictly before the deadline counts.
    private static void testProcessExit() throws Exception {
        for (int exit : new int[]{0, 1, -1, 255}) {
            Child child = new Child(exit, 11);
            try (VisualDeadline d = child.deadline()) {
                byte[] frame = VisualThumbnailSampler.readProcess(child, 32, d);
                check((frame != null) == (exit == 0), "child exit gate");
                check(child.waits == 3 && child.lastWait == 2, "5 + 5 + remaining 2 ms");
            }
        }
        for (int exitAt : new int[]{12, 13}) {
            Child child = new Child(0, exitAt);
            try (VisualDeadline d = child.deadline()) {
                check(VisualThumbnailSampler.readProcess(child, 32, d) == null, "late exit");
                check(child.waits == 3 && child.now == 12, "no wait past deadline");
            }
        }
        for (int exitAt : new int[]{1, 11}) {
            Child child = new Child(0, exitAt);
            try (VisualDeadline d = new VisualDeadline(() -> child.now, () -> child.waits == 0,
                    12, 0, 12)) {
                check(VisualThumbnailSampler.readProcess(child, 32, d) == null, "peer cancelled");
                check(child.waits == 1, "cancel before retry or publication");
            }
        }
        // A peer check can consume the last millisecond after live() samples the clock.
        Child edge = new Child(0, 12);
        try (VisualDeadline d = new VisualDeadline(() -> edge.now, () -> {
            edge.now = 12;
            return true;
        }, 12, 0, 12)) {
            check(VisualThumbnailSampler.readProcess(edge, 32, d) == null && edge.waits == 0,
                    "never request a zero-length wait");
        }
        Child finished = new Child(0, 11);
        try (VisualDeadline d = new VisualDeadline(() -> finished.now, () -> {
            if (finished.now == 11) finished.now = 12;
            return true;
        }, 12, 0, 12)) {
            check(VisualThumbnailSampler.readProcess(finished, 32, d) == null,
                    "final peer check consumed the last millisecond");
        }
        Child trailing = new Child(0, 1) {
            @Override public InputStream getInputStream() {
                return new ByteArrayInputStream(raw(2, 2, 2, 17));
            }
        };
        try (VisualDeadline d = trailing.deadline()) {
            VisualThumbnailSampler.readProcess(trailing, 32, d);
            throw new AssertionError("trailing byte accepted");
        } catch (IOException expected) {
            check(trailing.waits == 0, "validate EOF before waiting for exit");
        }
        Child interrupted = new Child(0, 1) {
            @Override public boolean waitFor(long timeout, TimeUnit unit) throws InterruptedException {
                throw new InterruptedException();
            }
        };
        try (VisualDeadline d = interrupted.deadline()) {
            VisualThumbnailSampler.readProcess(interrupted, 32, d);
            throw new AssertionError("interruption swallowed");
        } catch (InterruptedException expected) { }
    }

    // Same 1080 x 2400 RGBX source as Go TestVisualThinLine. Verify every byte, including
    // the two adjacent target rows when the line straddles a box boundary.
    private static void testThinLine() throws Exception {
        byte[] image = new byte[16 + 1080 * 2400 * 4];
        Arrays.fill(image, (byte) 255);
        ByteBuffer.wrap(image).order(ByteOrder.LITTLE_ENDIAN).putInt(1080).putInt(2400).putInt(2);
        for (int offset = 0; offset < 15; offset++) {
            for (int y : new int[]{630 + offset, 675 + offset}) {
                for (int sy = y; sy < y + 2; sy++) {
                    int start = 16 + (sy * 1080 + 135) * 4;
                    Arrays.fill(image, start, start + 810 * 4, (byte) 0);
                }
                byte[] frame = VisualThumbnailSampler.read(new ByteArrayInputStream(image), 160,
                        () -> true);
                for (int j = 0; j < 160; j++) {
                    int lines = (j == y / 15 ? 1 : 0) + (j == (y + 1) / 15 ? 1 : 0);
                    for (int i = 0; i < 72; i++) {
                        int expected = i >= 9 && i < 63 ? 255 - 17 * lines : 255;
                        for (int c = 0; c < 3; c++) {
                            check((frame[28 + (j * 72 + i) * 3 + c] & 255) == expected, "thin line");
                        }
                    }
                }
                Arrays.fill(image, 16 + y * 4320, 16 + (y + 2) * 4320, (byte) 255);
            }
        }
    }

    private static void testBadSource() throws Exception {
        for (byte[] invalid : new byte[][]{new byte[15], raw(2, 2, 1, 15), raw(2, 2, 1, 17),
                raw(2, 2, 3, 16), raw(0, 1, 1, 0), raw(-1, 1, 1, 0), raw(16385, 1, 1, 0),
                raw(Integer.MAX_VALUE, Integer.MAX_VALUE, 1, 0), raw(4096, 4096, 1, 0),
                raw(3072, 2048, 1, 0)}) {
            try {
                VisualThumbnailSampler.read(new ByteArrayInputStream(invalid), 32, () -> true);
                throw new AssertionError("invalid raw accepted");
            } catch (IOException expected) {
                if (invalid.length == 16) check(!(expected instanceof java.io.EOFException),
                        "oversize rejected before body read");
            }
        }
        try {
            int[] steps = {0};
            VisualThumbnailSampler.read(new ByteArrayInputStream(raw(4, 4, 2, 64)), 32,
                    () -> ++steps[0] < 3);
            throw new AssertionError("expired raw accepted");
        } catch (IOException expected) { }
    }

    private static void testFrame() {
        Size size = new Size(1080, 2400, 160);
        byte[] same = size.frame(7, true);
        check(Arrays.equals(same, new byte[]{'M','U','V','S',1,1,1,0,7,0,0,0,0,0,0,0,
                56,4,0,0,96,9,0,0,72,0,(byte)160,0}), "exact MUVS v1");
        check(size.accepts(same, 1, 7) && !size.accepts(same, 2, 7)
                && !size.accepts(same, 1, 0) && !size.accepts(same, 1, 8), "same frame binding");
        for (int at : new int[]{0,4,5,6,7,8,16,20,24,26}) {
            byte[] bad = same.clone();
            bad[at]++;
            check(!size.accepts(bad, 1, 7), "bad header byte");
        }
        byte[] normal = size.frame(7, false);
        check(!size.accepts(normal, 1, 8) && !size.accepts(normal, 2, 0), "wrong source/sequence");
        for (int n : new int[]{27, normal.length - 1, normal.length + 1, (256 << 10) + 1}) {
            check(!size.accepts(Arrays.copyOf(normal, n), 1, 0), "payload size");
        }
        Size tiny = new Size(2, 2, 32);
        byte[] frame = tiny.rendererFrame(-1L, ByteBuffer.wrap(
                new byte[]{1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16}));
        check(tiny.accepts(frame, 1, Long.MAX_VALUE) && Arrays.equals(
                Arrays.copyOfRange(frame, 28, frame.length), new byte[]{9,10,11,13,14,15,1,2,3,5,6,7}),
                "top-down RGB and unsigned sequence");
    }

    private static class Child extends Process {
        final int exit, exitAt;
        int waits;
        long now, lastWait;
        Child(int exit, int exitAt) {
            this.exit = exit;
            this.exitAt = exitAt;
        }
        VisualDeadline deadline() {
            return new VisualDeadline(() -> now, () -> true, 12, 0, 12);
        }
        @Override public InputStream getInputStream() {
            return new ByteArrayInputStream(raw(2, 2, 2, 16));
        }
        @Override public int exitValue() {
            if (now < exitAt) throw new IllegalThreadStateException();
            return exit;
        }
        @Override public int waitFor() { throw new AssertionError("unbounded wait"); }
        @Override public boolean waitFor(long timeout, TimeUnit unit) throws InterruptedException {
            check(unit == TimeUnit.MILLISECONDS && timeout > 0 && timeout <= Math.min(5, 12 - now),
                    "invalid exit wait at " + now + " ms: " + timeout + " " + unit);
            waits++;
            lastWait = timeout;
            now = Math.min(exitAt, now + timeout);
            return now == exitAt;
        }
        @Override public OutputStream getOutputStream() { throw new AssertionError(); }
        @Override public InputStream getErrorStream() { throw new AssertionError(); }
        @Override public void destroy() { throw new AssertionError(); }
    }

    private static void check(boolean ok, String reason) {
        if (!ok) throw new AssertionError(reason);
    }
}
