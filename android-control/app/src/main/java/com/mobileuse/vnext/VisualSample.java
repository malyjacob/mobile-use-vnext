package com.mobileuse.vnext;

import com.mobileuse.vnext.shizuku.VisualDeadline;
import com.mobileuse.vnext.shizuku.VisualThumbnailSampler;
import com.mobileuse.vnext.shizuku.VisualThumbnailSampler.Size;

import java.util.Arrays;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Strict command and display checks shared by all four visual tracks. */
final class VisualSample {
    private static final Pattern COMMAND = Pattern.compile(
            "track=(auto|renderer|screencap|geometry)&max=([1-9][0-9]{1,2})&since=(0|[1-9][0-9]{0,19})"
            + "&w=([1-9][0-9]{0,4})&h=([1-9][0-9]{0,4})&rot=([0-3])&until=([1-9][0-9]{0,18})");

    final String track;
    final int max, rotation;
    final long since, until;
    final Size size;

    private VisualSample(Matcher m) {
        track = m.group(1);
        max = Integer.parseInt(m.group(2));
        since = Long.parseUnsignedLong(m.group(3));
        size = new Size(Integer.parseInt(m.group(4)), Integer.parseInt(m.group(5)), max);
        rotation = Integer.parseInt(m.group(6));
        until = Long.parseLong(m.group(7));
    }

    static VisualSample parse(String command) {
        if (command == null) return null;
        Matcher m = COMMAND.matcher(command);
        if (!m.matches()) return null;
        try {
            VisualSample sample = new VisualSample(m);
            if (sample.until == 0 || (sample.since != 0 && !"renderer".equals(sample.track))) {
                return null;
            }
            return sample;
        } catch (IllegalArgumentException invalid) {
            return null;
        }
    }

    static final class Geometry {
        final int id, width, height, rotation;

        Geometry(int id, int width, int height, int rotation) {
            this.id = id;
            this.width = width;
            this.height = height;
            this.rotation = rotation;
        }
    }

    /** GL-thread state. A failed update invalidates even a previously usable sequence. */
    static final class Frames {
        long sequence;
        private boolean updateFailed;

        void consumed() {
            sequence++;
            updateFailed = false;
        }

        void failed() {
            updateFailed = true;
        }

        boolean awaitingFirstFrame() {
            return sequence == 0 && !updateFailed;
        }

        boolean readable(long since) {
            return !updateFailed && sequence != 0 && Long.compareUnsigned(sequence, since) >= 0;
        }
    }

    static int nextSide(int side, int target) {
        return Math.max(target, (side + 1) / 2);
    }

    interface DisplaySource {
        Geometry measure(String instance, String generation);
        byte[] render(String generation, VisualSample request, VisualDeadline deadline);
    }

    interface Screenshot {
        byte[] capture() throws Exception;
    }

    private int measure(DisplaySource source, String instance, String generation,
            VisualDeadline deadline) {
        if (!deadline.live()) return -1;
        Geometry g = source.measure(instance, generation);
        if (g == null || g.id < 0 || (g.id == 0) != generation.isEmpty()
                || g.rotation != rotation || g.width != size.width || g.height != size.height
                || !deadline.live()) return -1;
        return g.id;
    }

    byte[] collect(DisplaySource source, String instance, String generation,
            VisualDeadline deadline, Screenshot screenshot) throws Exception {
        if (source == null) return null;
        int id = measure(source, instance, generation, deadline);
        if (id < 0) return null;
        if ("geometry".equals(track)) return new byte[0];
        boolean auto = "auto".equals(track);
        if ((auto || "renderer".equals(track)) && id > 0 && rotation == 0) {
            byte[] pixels = source.render(generation, this, deadline);
            if (measure(source, instance, generation, deadline) != id) return null;
            if (pixels != null) {
                // Accept only the exact no-frame header on the guarded auto path.
                if (auto && pixels.length == VisualThumbnailSampler.HEADER
                        && Arrays.equals(pixels, size.noFrame())) return pixels;
                return size.accepts(pixels, VisualThumbnailSampler.RENDERER, since) ? pixels : null;
            }
            // The second measurement also guards a possible same-request fallback.
        }
        if (!auto && !"screencap".equals(track)) return null;
        if (!deadline.live()) return null;
        byte[] pixels = screenshot.capture();
        if (!size.accepts(pixels, VisualThumbnailSampler.SCREENCAP, 0)) return null;
        return measure(source, instance, generation, deadline) == id ? pixels : null;
    }
}
