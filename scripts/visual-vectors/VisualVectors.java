package com.mobileuse.vnext;

import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.os.SystemClock;
import android.view.Surface;
import com.mobileuse.vnext.shizuku.StreamVector;
import com.mobileuse.vnext.shizuku.VisualDeadline;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.Arrays;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.TimeUnit;

/** Standalone app_process test of the two production reducers. No installed app or display needed. */
public final class VisualVectors {
    private static final String ID = "synthetic";
    private static final VisualSample SAMPLE = VisualSample.parse(
            "track=renderer&max=160&since=0&w=1080&h=2400&rot=0&until=1");
    private final VirtualDisplayRenderer renderer = new VirtualDisplayRenderer();
    private final StreamVector stream = new StreamVector();
    private final Paint black = new Paint();
    private Surface surface;
    private long lastFrame;
    private long lastMicros;

    private void attach() throws Exception {
        CompletableFuture<VirtualDisplayRenderer.Generation> ready = new CompletableFuture<>();
        long until = SystemClock.elapsedRealtime() + 3000;
        while (!renderer.prepareConsumptionSurface(ID, 1080, 2400, () -> false, ready::complete)) {
            if (SystemClock.elapsedRealtime() >= until) throw new AssertionError("EGL unavailable");
            Thread.sleep(10);
        }
        VirtualDisplayRenderer.Generation generation = ready.get(3, TimeUnit.SECONDS);
        renderer.activateGeneration(generation);
        surface = generation.surface;
    }

    private byte[] read(int track, int y) throws Exception {
        if (track == 1) {
            Canvas canvas = surface.lockCanvas(null);
            canvas.drawColor(Color.WHITE);
            canvas.drawRect(135, y, 945, y + 2, black);
            surface.unlockCanvasAndPost(canvas);
            // Fixed producer dwell, outside the measured sample. Never retry a failed draw.
            Thread.sleep(50);
        }
        long now = SystemClock.elapsedRealtime();
        long start = System.nanoTime();
        byte[] frame;
        try (VisualDeadline deadline = new VisualDeadline(SystemClock::elapsedRealtime,
                () -> true, now + 2000, now, 2000)) {
            frame = track == 1 ? renderer.sample(ID, SAMPLE, deadline) : stream.read(y);
        }
        lastMicros = (System.nanoTime() - start) / 1000;
        if (!SAMPLE.size.accepts(frame, track, 0)) return null;
        if (track == 1) {
            long seq = ByteBuffer.wrap(frame).order(ByteOrder.LITTLE_ENDIAN).getLong(8);
            if (seq <= lastFrame) return null;
            lastFrame = seq;
        }
        // Verify top-to-bottom orientation and exclude black or empty results.
        int line = (y / 15 * 72 + 36) * 3 + 28;
        if ((frame[28] & 255) < 250 || (frame[line] & 255) >= 250) return null;
        return frame;
    }

    private static String grade(byte[] a, byte[] b) {
        if (a == null || b == null) return "invalid";
        long sum = 0;
        for (int i = 28; i < a.length; i += 3) {
            int d = 0;
            for (int j = i; j < i + 3; j++) {
                d = Math.max(d, Math.abs((a[j] & 255) - (b[j] & 255)));
            }
            sum += Math.max(0, Math.min(22, d - 10));
        }
        long denominator = 22 * 72 * 160;
        return sum * 250 < denominator ? "unchanged" : sum * 10 < denominator ? "minor" : "major";
    }

    private boolean run(int track) throws Exception {
        int moved = 0, control = 0;
        long[] pairs = new long[30];
        for (int i = 0; i < 15; i++) {
            for (int j = 0; j < 2; j++) {
                byte[] a = read(track, 630 + i);
                long first = lastMicros;
                byte[] b = read(track, 630 + i + j * 45);
                pairs[2 * i + j] = first + lastMicros;
                String change = grade(a, b);
                if (j == 0 && change.equals("unchanged")) control++;
                if (j == 1 && (change.equals("minor") || change.equals("major"))) moved++;
                System.out.println("track=" + track + " offset=" + i + " moved=" + j
                        + " grade=" + change + " pre_us=" + first + " post_us=" + lastMicros);
            }
        }
        Arrays.sort(pairs);
        System.out.println("track=" + track + " moved=" + moved + "/15 static=" + control
                + "/15 pair_p50_us=" + pairs[14] + " pair_p95_us=" + pairs[28]);
        return moved == 15 && control == 15;
    }

    public static void main(String[] args) throws Exception {
        VisualVectors test = new VisualVectors();
        try {
            test.attach();
            if (!(test.run(1) & test.run(2))) throw new AssertionError("vector mismatch");
        } finally {
            test.renderer.close();
        }
    }
}
