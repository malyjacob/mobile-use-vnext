package com.mobileuse.vnext.shizuku;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.Arrays;

/** Synthetic screencap stream only. No screen, package or input access. */
public final class StreamVector {
    private final byte[] raw = new byte[16 + 1080 * 2400 * 4];

    public StreamVector() {
        ByteBuffer.wrap(raw).order(ByteOrder.LITTLE_ENDIAN)
                .putInt(1080).putInt(2400).putInt(1).putInt(0);
    }

    public byte[] read(int y) throws IOException {
        Arrays.fill(raw, 16, raw.length, (byte) 255);
        for (int row = y; row < y + 2; row++) {
            Arrays.fill(raw, 16 + (row * 1080 + 135) * 4, 16 + (row * 1080 + 945) * 4, (byte) 0);
        }
        return VisualThumbnailSampler.read(new ByteArrayInputStream(raw), 160, () -> true);
    }
}
