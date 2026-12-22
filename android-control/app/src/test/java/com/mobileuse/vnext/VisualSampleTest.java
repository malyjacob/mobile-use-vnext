package com.mobileuse.vnext;

import com.mobileuse.vnext.shizuku.VisualDeadline;
import java.util.Arrays;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicLong;

public final class VisualSampleTest {
    private static final String APP = "11111111-2222-4333-8444-555555555555";
    private static final String CREATE = "0f0e0d0c-0b0a-4908-8706-050403020100";
    private static final String AUTO = "track=auto&max=160&since=0&w=1080&h=2400&rot=0&until=2000";
    private static final String RENDER = AUTO.replace("auto", "renderer").replace("since=0", "since=7");
    private static final String MAX = "18446744073709551615";

    public static void main(String[] args) throws Exception {
        testProtocol();
        testTracks();
        testRotationTracks();
        testNoFrame();
        testFrames();
        testDeadline();
        testBlockedFallback(false);
        testBlockedFallback(true);
        testReduction();
        System.out.println("VisualSampleTest passed");
    }

    private static boolean valid(String command, String sfid, String instance, String generation) {
        return ShizukuBridgeRules.validParameters(
                "visual_sample", command, sfid, "", 0, generation, instance);
    }

    private static void testProtocol() {
        check(ShizukuBridgeRules.visualProbe("command", "dumpsys display", 1, 1)
                && ShizukuBridgeRules.visualProbe("command", "dumpsys SurfaceFlinger --display-id",
                        2000, 1234), "visual display probes");
        check(!ShizukuBridgeRules.visualProbe("command", "input keyevent BACK", 1, 1)
                && !ShizukuBridgeRules.visualProbe("command", "dumpsys display", 1, 0)
                && !ShizukuBridgeRules.visualProbe("command", "dumpsys display", 2001, 1)
                && !ShizukuBridgeRules.visualProbe("screenshot", "dumpsys display", 1, 1),
                "bounded read-only visual worker");
        check(ShizukuBridgeRules.isKnownKind("visual_sample")
                && ShizukuBridgeRules.validTimeout("visual_sample", 1)
                && ShizukuBridgeRules.validTimeout("visual_sample", 2000)
                && !ShizukuBridgeRules.validTimeout("visual_sample", 0)
                && !ShizukuBridgeRules.validTimeout("visual_sample", 2001), "timeout bounds");
        check(valid(AUTO, MAX, APP, "") && valid(RENDER, MAX, APP, CREATE), "primary and virtual");
        check(valid(RENDER.replace("rot=0", "rot=1"), MAX, APP, CREATE)
                        && valid(RENDER.replace("rot=0", "rot=2"), MAX, APP, CREATE)
                        && valid(RENDER.replace("rot=0", "rot=3"), MAX, APP, CREATE),
                "renderer accepts rotation 0..3");
        check(!valid(RENDER.replace("rot=0", "rot=4"), MAX, APP, CREATE),
                "renderer rejects rotation 4");
        check(valid(RENDER.replace("since=7", "since=" + MAX), MAX, APP, CREATE), "uint64");
        for (String command : new String[]{AUTO + "&w=1080", AUTO + "\n", AUTO + "&x=0",
                AUTO.replace("auto", "Auto"), AUTO.replace("160", "31"), AUTO.replace("160", "257"),
                AUTO.replace("160", "0160"), AUTO.replace("since=0", "since=1"),
                AUTO.replace("w=1080", "w=0"), AUTO.replace("h=2400", "h=16385"),
                AUTO.replace("w=1080&h=2400", "h=2400&w=1080"), AUTO.replace("rot=0", "rot=4"),
                AUTO.replace("2000", "0"), AUTO.replace("2000", "9223372036854775808"),
                AUTO.replace("2000", "+1"),
                RENDER.replace("since=7", "since=18446744073709551616")}) {
            check(!valid(command, MAX, APP, CREATE), "invalid command");
        }
        check(!valid(RENDER, MAX, APP, "") && !valid(AUTO, MAX, "", CREATE)
                && !valid(AUTO, MAX, APP, "stale") && !valid(AUTO, "18446744073709551616", APP, "")
                && !valid(AUTO, "+42", APP, ""), "invalid identity");
        check(!ShizukuBridgeRules.validParameters("visual_sample", AUTO, "1", "", 1, CREATE, APP)
                && !ShizukuBridgeRules.validParameters("visual_sample", AUTO, "1", "x", 0, CREATE, APP),
                "no extras");
    }

    private static class Source implements VisualSample.DisplaySource {
        int measured, rendered, captured;
        int rotation, mismatchAt, missingAt, wrongIdAt, wrongWidthAt;
        int displayWidth = 1080, displayHeight = 2400;
        boolean missingFrame, same;
        @Override public VisualSample.Geometry measure(String instance, String generation) {
            measured++;
            if (measured == missingAt || !APP.equals(instance)
                    || (!generation.isEmpty() && !CREATE.equals(generation))) return null;
            return new VisualSample.Geometry(generation.isEmpty() ? 0 : measured == wrongIdAt ? 9 : 4,
                    measured == wrongWidthAt ? displayWidth - 1 : displayWidth, displayHeight,
                    measured == mismatchAt ? (rotation + 1) & 3 : rotation);
        }
        @Override public byte[] render(String generation, VisualSample sample, VisualDeadline d) {
            rendered++;
            check(CREATE.equals(generation) && rotation >= 0 && rotation <= 3,
                    "renderer guarded");
            return missingFrame ? null : sample.size.frame(7, same);
        }
        byte[] run(String command, String generation) throws Exception {
            VisualSample s = VisualSample.parse(command);
            try (VisualDeadline d = new VisualDeadline(() -> 10, () -> true, s.until, 0, 2000)) {
                return s.collect(this, APP, generation, d, () -> {
                    captured++;
                    return s.size.frame(0, false);
                });
            }
        }
    }

    private static void testTracks() throws Exception {
        Source s = new Source();
        check(s.run(AUTO, CREATE)[5] == 1 && s.measured == 2 && s.captured == 0, "renderer first");
        s = new Source();
        check(s.run(AUTO, "")[5] == 2 && s.rendered == 0 && s.measured == 2, "primary screenshot");
        s = new Source();
        s.rotation = 2;
        byte[] rotated = s.run(AUTO.replace("rot=0", "rot=2"), CREATE);
        check(rotated != null && rotated[5] == 1 && s.rendered == 1 && s.measured == 2,
                "180 degree renderer sampling");
        s = new Source();
        s.missingFrame = true;
        check(s.run(AUTO, CREATE)[5] == 2 && s.rendered == 1 && s.captured == 1 && s.measured == 3,
                "auto guarded fallback");
        s = new Source();
        s.missingFrame = true;
        check(s.run(RENDER, CREATE) == null && s.captured == 0, "locked track");
        s = new Source();
        s.same = true;
        check(s.run(RENDER, CREATE).length == 28 && s.measured == 2, "same frame still measured");
        s = new Source();
        s.missingFrame = true;
        s.mismatchAt = 2;
        check(s.run(AUTO, CREATE) == null && s.captured == 0, "no fallback after rotation");
        s = new Source();
        String geometry = AUTO.replace("auto", "geometry");
        check(s.run(geometry, CREATE).length == 0 && s.measured == 1 && s.rendered + s.captured == 0,
                "reuse check only");
        check(s.run(geometry, APP) == null && s.run(RENDER, APP) == null, "stale creation");
        for (String cmd : new String[]{geometry, RENDER, AUTO.replace("auto", "screencap")}) {
            for (int i = 1; i <= (cmd.equals(geometry) ? 1 : 2); i++) {
                s = new Source();
                s.same = true;
                s.mismatchAt = i;
                check(s.run(cmd, CREATE) == null, "rotation mismatch");
                s = new Source();
                s.missingAt = i;
                check(s.run(cmd, CREATE) == null, "missing display");
                s = new Source();
                s.wrongWidthAt = i;
                check(s.run(cmd, CREATE) == null, "width mismatch");
            }
        }
        s = new Source();
        s.wrongIdAt = 2;
        check(s.run(RENDER, CREATE) == null, "id changed");
    }

    private static void testRotationTracks() throws Exception {
        for (int rot = 0; rot <= 3; rot++) {
            Source renderer = new Source();
            renderer.rotation = rot;
            if (rot == 1 || rot == 3) {
                renderer.displayWidth = 2400;
                renderer.displayHeight = 1080;
            }
            String command = "track=renderer&max=160&since=7&w=" + renderer.displayWidth
                    + "&h=" + renderer.displayHeight + "&rot=" + rot + "&until=2000";
            byte[] result = renderer.run(command, CREATE);
            check(result != null && result[5] == 1 && renderer.rendered == 1
                            && renderer.measured == 2 && renderer.captured == 0,
                    "renderer rotation " + rot + " uses the GL track");

            Source auto = new Source();
            auto.rotation = rot;
            if (rot == 1 || rot == 3) {
                auto.displayWidth = 2400;
                auto.displayHeight = 1080;
            }
            auto.missingFrame = true;
            String autoCommand = "track=auto&max=160&since=0&w=" + auto.displayWidth
                    + "&h=" + auto.displayHeight + "&rot=" + rot + "&until=2000";
            byte[] fallback = auto.run(autoCommand, CREATE);
            check(fallback != null && fallback[5] == 2 && auto.rendered == 1
                            && auto.captured == 1 && auto.measured == 3,
                    "auto rotation " + rot + " falls back after a renderer miss");
        }
        // 反向对照：90°/270° 未按自然宽高交换、180° 错用交换尺寸时在测量阶段被拒。
        Source wrong90 = new Source();
        wrong90.rotation = 1;
        wrong90.displayWidth = 2400;
        wrong90.displayHeight = 1080;
        check(wrong90.run("track=renderer&max=160&since=7&w=1080&h=2400&rot=1&until=2000",
                CREATE) == null && wrong90.rendered == 0,
                "rotation 1 rejects unswapped request size");
        Source wrong180 = new Source();
        wrong180.rotation = 2;
        check(wrong180.run("track=renderer&max=160&since=7&w=2400&h=1080&rot=2&until=2000",
                CREATE) == null && wrong180.rendered == 0,
                "rotation 2 rejects swapped request size");
    }

    private static void testNoFrame() throws Exception {
        // MUVS renderer, no first frame, zero sequence, no payload.
        byte[] marker = {'M','U','V','S',1,1,2,0,0,0,0,0,0,0,0,0,56,4,0,0,96,9,0,0,72,0,(byte)160,0};
        Source s = new Source() {
            @Override public byte[] render(String generation, VisualSample sample, VisualDeadline d) {
                return marker;
            }
        };
        check(Arrays.equals(marker, s.run(AUTO, CREATE)) && s.measured == 2 && s.captured == 0,
                "explicit no-frame skips capture after both geometry checks");
        check(s.run(RENDER, CREATE) == null, "no-frame forbidden on locked renderer");
        check(s.run(AUTO.replace("auto", "renderer"), CREATE) == null, "auto only");
        for (int index : new int[]{5,6,7,8,16,20,24,26}) {
            marker[index]++;
            check(s.run(AUTO, CREATE) == null, "invalid marker");
            marker[index]--;
        }
        s.mismatchAt = s.measured + 2;
        check(s.run(AUTO, CREATE) == null && s.captured == 0, "rotation invalidates marker");
    }

    private static void testFrames() {
        VisualSample.Frames f = new VisualSample.Frames();
        check(!f.readable(0) && f.awaitingFirstFrame(), "no first frame");
        f.failed();
        check(!f.readable(0) && !f.awaitingFirstFrame(), "first update failed, allow fallback");
        f.consumed();
        check(f.readable(1) && !f.readable(2) && !f.awaitingFirstFrame(), "live frame");
        f.failed();
        check(!f.readable(1) && !f.readable(0), "failed update");
        f.consumed();
        check(f.sequence == 2 && f.readable(1), "recovered");
    }

    private static void testDeadline() throws Exception {
        AtomicLong clock = new AtomicLong(60);
        ThreadPoolExecutor worker = VisualDeadline.worker("expired");
        AtomicInteger runs = new AtomicInteger();
        try (VisualDeadline d = new VisualDeadline(clock::get, () -> true, 900, 10, 50)) {
            check(d.call(worker, runs::incrementAndGet) == null && runs.get() == 0,
                    "queue consumes timeout");
        } finally {
            worker.shutdownNow();
        }
        try (VisualDeadline d = new VisualDeadline(clock::get, () -> true, 100, 10, 2000)) {
            check(d.remaining() == 40, "absolute deadline");
            Source s = new Source() {
                @Override public byte[] render(String generation, VisualSample sample, VisualDeadline d) {
                    clock.set(100);
                    return null;
                }
            };
            check(VisualSample.parse(AUTO).collect(s, APP, CREATE, d, () -> {
                throw new AssertionError("late fallback");
            }) == null && s.measured == 1, "no new stages after expiry");
        }
    }

    private static void testBlockedFallback(boolean cancel) throws Exception {
        ExecutorService serial = Executors.newSingleThreadExecutor();
        ThreadPoolExecutor worker = VisualDeadline.worker("blocked");
        CountDownLatch started = new CountDownLatch(1), release = new CountDownLatch(1);
        AtomicLong clock = new AtomicLong(0);
        AtomicBoolean open = new AtomicBoolean(true);
        AtomicInteger closed = new AtomicInteger();
        Source s = new Source();
        s.missingFrame = true;
        VisualSample sample = VisualSample.parse(AUTO);
        try {
            Future<byte[]> call = serial.submit(() -> {
                try (VisualDeadline d = new VisualDeadline(clock::get, open::get, sample.until, 0, 2000)) {
                    return d.call(worker, () -> sample.collect(s, APP, CREATE, d, () -> {
                        d.onClose(closed::incrementAndGet);
                        started.countDown();
                        release.await(); // Binder or reader outlives its logical round.
                        return sample.size.frame(0, false);
                    }));
                }
            });
            check(started.await(2, TimeUnit.SECONDS), "entered fallback");
            if (cancel) open.set(false);
            else clock.set(2000);
            Future<Boolean> ordinary = serial.submit(() -> true);
            check(ordinary.get(1, TimeUnit.SECONDS) && call.get() == null && closed.get() == 1,
                    "serial lane released and pipes closed before physical exit");
            for (int i = 0; i < 10; i++) {
                try (VisualDeadline d = new VisualDeadline(() -> 0, () -> true, 2000, 0, 2000)) {
                    check(d.call(worker, () -> true) == null, "busy fail fast");
                }
            }
            check(worker.getLargestPoolSize() == 1 && worker.getQueue().isEmpty(), "single in flight");
        } finally {
            release.countDown();
            serial.shutdownNow();
            worker.shutdown();
            check(worker.awaitTermination(2, TimeUnit.SECONDS), "worker released");
        }
        check(s.measured == 2 && s.rendered == 1, "no post-guard for late pixels");
    }

    // Ideal one-dimensional texel centers. This isolates the vertical sampling risk,
    // independently of actual GL precision, orientation and device timing.
    private static void testReduction() {
        int single = 0, staged = 0;
        for (int i = 0; i < 15; i++) {
            if (score(line(630 + i, false), line(675 + i, false)) >= 22 * 72 * 160 / 250.) single++;
            int[] a = line(630 + i, true);
            if (score(a, line(675 + i, true)) >= 22 * 72 * 160 / 250.) staged++;
            check(score(a, line(630 + i, true)) == 0, "static line");
        }
        check(single == 2 && staged == 15, "thin line coverage");
        for (int n = 1; n <= 16384; n++) {
            int target = Math.min(n, 160);
            int next = VisualSample.nextSide(n, target);
            check(next >= target && next <= n && next * 2 >= n && (next < n || n == target),
                    "bounded reduction");
        }
    }

    private static int[] line(int y, boolean staged) {
        int[] a = new int[2400];
        Arrays.fill(a, 255);
        a[y] = a[y + 1] = 0;
        while (a.length > 160) {
            int n = staged ? VisualSample.nextSide(a.length, 160) : 160;
            int[] b = new int[n];
            double ratio = (double) a.length / n;
            double delta = staged && n == 160 ? .25 * ratio : 0;
            for (int j = 0; j < n; j++) {
                double center = (j + .5) * ratio - .5;
                b[j] = (int) Math.round((linear(a, center - delta) + linear(a, center + delta)) / 2);
            }
            a = b;
        }
        return a;
    }

    private static double linear(int[] a, double x) {
        x = Math.max(0, Math.min(x, a.length - 1));
        int lo = (int) x;
        return a[lo] + (x - lo) * (a[Math.min(lo + 1, a.length - 1)] - a[lo]);
    }

    private static int score(int[] a, int[] b) {
        int sum = 0;
        for (int y = 0; y < a.length; y++) {
            sum += 54 * Math.min(22, Math.max(0, Math.abs(a[y] - b[y]) - 10));
        }
        return sum;
    }

    private static void check(boolean ok, String reason) {
        if (!ok) throw new AssertionError(reason);
    }
}
