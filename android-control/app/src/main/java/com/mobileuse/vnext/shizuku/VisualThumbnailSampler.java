package com.mobileuse.vnext.shizuku;

import java.io.DataInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.Arrays;
import java.util.concurrent.TimeUnit;
import java.util.function.BooleanSupplier;

/** MUVS v1 and the streaming counterpart of imaging.boxResampleSource. */
public final class VisualThumbnailSampler {
    public static final int HEADER = 28;
    public static final int RENDERER = 1;
    public static final int SCREENCAP = 2;
    public static final int MAX_BYTES = 256 << 10;
    private static final int MAGIC = 0x5356554d;

    private VisualThumbnailSampler() {}

    public static final class Size {
        public final int width, height, thumbWidth, thumbHeight;

        public Size(int width, int height, int max) {
            if (width < 1 || height < 1 || width > 16384 || height > 16384
                    || max < 32 || max > 256) throw new IllegalArgumentException();
            this.width = width;
            this.height = height;
            double scale = Math.min(1.0, (double) max / Math.max(width, height));
            thumbWidth = Math.max(1, (int) Math.round(width * scale));
            thumbHeight = Math.max(1, (int) Math.round(height * scale));
        }

        /** Header-only renderer signal for an auto read before the first consumption. */
        public byte[] noFrame() {
            return packet(RENDERER, 2, 0);
        }

        /** A zero sequence on a pixel frame belongs only to screencap. */
        public byte[] frame(long sequence, boolean same) {
            if (same && sequence == 0) throw new IllegalArgumentException();
            return packet(sequence == 0 ? SCREENCAP : RENDERER, same ? 1 : 0, sequence);
        }

        private byte[] packet(int source, int flags, long sequence) {
            return ByteBuffer.allocate(HEADER + (flags == 0 ? thumbWidth * thumbHeight * 3 : 0))
                    .order(ByteOrder.LITTLE_ENDIAN)
                    .putInt(MAGIC).put((byte) 1).put((byte) source)
                    .put((byte) flags).put((byte) 0).putLong(sequence)
                    .putInt(width).putInt(height).putShort((short) thumbWidth)
                    .putShort((short) thumbHeight).array();
        }

        public boolean accepts(byte[] bytes, int source, long since) {
            if (bytes == null || bytes.length < HEADER || bytes.length > MAX_BYTES) return false;
            ByteBuffer b = ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN);
            if (b.getInt() != MAGIC || b.get() != 1 || b.get() != source) return false;
            int flags = b.get();
            if (flags > 1 || flags < 0 || b.get() != 0) return false;
            long sequence = b.getLong();
            if (source == RENDERER) {
                if (sequence == 0 || Long.compareUnsigned(sequence, since) < 0
                        || (flags == 1 && sequence != since)) return false;
            } else if (source != SCREENCAP || sequence != 0 || flags != 0 || since != 0) {
                return false;
            }
            return b.getInt() == width && b.getInt() == height
                    && b.getShort() == thumbWidth && b.getShort() == thumbHeight
                    && b.remaining() == (flags == 1 ? 0 : thumbWidth * thumbHeight * 3);
        }

        /** glReadPixels returns bottom-up RGBA. Strip alpha without allocating a second raster. */
        public byte[] rendererFrame(long sequence, ByteBuffer rgba) {
            if (sequence == 0 || rgba.remaining() != thumbWidth * thumbHeight * 4) {
                throw new IllegalArgumentException();
            }
            byte[] frame = frame(sequence, false);
            int dest = HEADER;
            for (int y = thumbHeight - 1; y >= 0; y--) {
                int src = rgba.position() + y * thumbWidth * 4;
                for (int x = 0; x < thumbWidth; x++, src += 4) {
                    frame[dest++] = rgba.get(src);
                    frame[dest++] = rgba.get(src + 1);
                    frame[dest++] = rgba.get(src + 2);
                }
            }
            return frame;
        }
    }

    static byte[] readProcess(Process child, int max, VisualDeadline deadline)
            throws IOException, InterruptedException {
        byte[] frame = read(child.getInputStream(), max, () -> deadline.remaining() > 0);
        // EOF can precede process exit. Bound each timed wait and recheck the peer between slices.
        while (deadline.live()) {
            int waitMs = Math.min(5, deadline.remaining());
            if (waitMs == 0) return null;
            if (!child.waitFor(waitMs, TimeUnit.MILLISECONDS)) continue;
            // live() checks the clock before polling the peer, which can consume the last ms.
            if (child.exitValue() != 0 || !deadline.live() || deadline.remaining() == 0) return null;
            return frame;
        }
        return null;
    }

    static byte[] read(InputStream raw, int max, BooleanSupplier active) throws IOException {
        DataInputStream in = new DataInputStream(raw);
        if (!active.getAsBoolean()) throw new IOException();
        byte[] header = new byte[16];
        in.readFully(header);
        ByteBuffer b = ByteBuffer.wrap(header).order(ByteOrder.LITTLE_ENDIAN);
        int width = b.getInt(), height = b.getInt(), format = b.getInt();
        long pixels = (long) width * height;
        if (width < 1 || height < 1 || width > 16384 || height > 16384
                || pixels > 16_000_000L || 16L + pixels * 4 > (24L << 20)
                || (format != 1 && format != 2)) throw new IOException();
        Size size = new Size(width, height, max);
        byte[] frame = size.frame(0, false);
        byte[] row = new byte[width * 4];
        int[] ends = new int[size.thumbWidth];
        for (int x = 0; x < ends.length; x++) ends[x] = (x + 1) * width / ends.length;
        // Even the entire admitted source fits in a signed int per channel (24 MiB / 4 * 255).
        int[] sums = new int[ends.length * 3];
        int at = HEADER;
        for (int y = 0, top = 0; y < size.thumbHeight; y++) {
            int bottom = (y + 1) * height / size.thumbHeight;
            Arrays.fill(sums, 0);
            for (int sy = top; sy < bottom; sy++) {
                if (!active.getAsBoolean()) throw new IOException();
                in.readFully(row);
                for (int x = 0, i = 0; x < ends.length; x++) {
                    int r = 0, g = 0, blue = 0;
                    for (int end = ends[x] * 4; i < end; i += 4) {
                        r += row[i] & 255;
                        g += row[i + 1] & 255;
                        blue += row[i + 2] & 255;
                    }
                    sums[3 * x] += r;
                    sums[3 * x + 1] += g;
                    sums[3 * x + 2] += blue;
                }
            }
            for (int x = 0, left = 0; x < ends.length; x++) {
                int count = (ends[x] - left) * (bottom - top);
                for (int c = 0; c < 3; c++) frame[at++] = (byte) (sums[3 * x + c] / count);
                left = ends[x];
            }
            top = bottom;
        }
        if (!active.getAsBoolean() || in.read() != -1) throw new IOException();
        return frame;
    }
}
