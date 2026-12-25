package com.mobileuse.vnext;

import java.util.HashMap;
import java.util.Map;
import static com.mobileuse.vnext.PreviewContentTracker.Stage.*;

/** JVM model of the real preview delivery gate. All times are injected boot milliseconds. */
public final class PreviewContentTest {
    private static final String GEN = "84be1e84-eccd-4ee0-8e52-49757cea447b";
    private static final String NEXT = "14be1e84-eccd-4ee0-8e52-49757cea447b";

    public static void main(String[] args) {
        wire();
        frameWatermark();
        deliveryAndHandoff();
        delayedTextureTimestamp();
        freshnessAndReentry();
        badSnapshotsNeverReveal();
        timeoutAndRecovery();
        System.out.println("PreviewContentTest passed");
    }

    private static Map<String, Object> fields(long seq, String state, long s, long e) {
        Map<String, Object> map = new HashMap<>();
        map.put("display_id", 7);
        map.put("display_generation", GEN);
        map.put("seq", seq);
        map.put("state", state);
        map.put("sampled_at_ms", s);
        map.put("empty_at_ms", e);
        return map;
    }

    private static PreviewContent content(long seq, String state, long s, long e) {
        return PreviewContent.parse(fields(seq, state, s, e));
    }

    private static void wire() {
        check(content(1, "unknown", 0, 0).seq == 1, "unknown initialization");
        check(content(Long.MAX_VALUE, "empty", 1, 1).emptyAtMs == 1, "int64 accepted");
        for (String key : fields(1, "empty", 1, 2).keySet()) {
            Map<String, Object> copy = fields(1, "empty", 1, 2);
            copy.remove(key);
            rejects(copy);
            copy.put(key, null);
            rejects(copy);
        }
        for (Object[] invalid : new Object[][] {
                {"extra", 1}, {"display_id", 0}, {"display_id", 2147483648L},
                {"display_generation", "1-1-1-1-1"}, {"display_generation", true},
                {"seq", 0}, {"seq", "1"}, {"seq", 1.0}, {"seq", 9.223372036855E18},
                {"sampled_at_ms", 0}, {"sampled_at_ms", 11}, {"sampled_at_ms", -1},
                {"empty_at_ms", -1}, {"empty_at_ms", 1.1}, {"state", "Empty"}
        }) {
            Map<String, Object> copy = fields(1, "empty", 9, 10);
            copy.put((String) invalid[0], invalid[1]);
            rejects(copy);
        }
    }

    private static void rejects(Map<String, Object> data) {
        try {
            PreviewContent.parse(data);
            throw new AssertionError("bad content accepted");
        } catch (IllegalArgumentException expected) {
            // No coercion of numeric strings, floating point, null or overflowing wire values.
        }
    }

    private static void frameWatermark() {
        PreviewContentTracker t = new PreviewContentTracker();
        PreviewContentTracker.Window w = t.visible(7, GEN, true, 100, 20_000);
        PreviewContentTracker.Output old = t.bind(100);
        check(t.stage(old, true, 100) == PREPARING, "first frame covered");
        check(!old.eligible(GEN, 0) && !old.eligible(NEXT, 115), "no source or wrong generation");
        check(old.eligible(GEN, 90), "current generation static frame before visibility");
        PreviewContent empty = content(2, "empty", 200, 220);
        check(t.accept(w, empty, 300) && !t.matches(old), "new watermark retires old canvas");
        PreviewContentTracker.Output out = t.bind(300);
        check(t.stage(out, true, 300) == EMPTY, "standby");
        check(!t.accept(w, empty, 450) && t.matches(out) && t.stage(out, true, 5_000) == EMPTY,
                "repeated empty never recreates output or times out");
        check(!out.eligible(GEN, 190), "cached frame predating empty");
        check(!out.eligible(GEN, 200) && !out.eligible(GEN, 210) && !out.eligible(GEN, 220),
                "source during [S,E] remains ineligible even if rotated or redrawn");
        check(out.eligible(GEN, 221), "received once after E before heartbeat");
        t.accept(w, content(3, "present", 5_050, 220), 5_060);
        old.swapped();
        old.updated(1);
        check(t.stage(out, true, 5_060) == PREPARING, "stale callbacks cannot reveal");
        out.swapped();
        check(t.stage(out, true, 5_070) == PREPARING, "swap without TextureView update");
        out.updated(1);
        check(t.stage(out, true, 5_080) == LIVE, "unique static frame accepted");
        check(t.accept(w, content(5, "present", 5_110, 5_100), 5_130)
                && !t.matches(out) && !t.showingLive(), "missed empty still clears HUD and seals");
    }

    private static void delayedTextureTimestamp() {
        PreviewContentTracker t = new PreviewContentTracker();
        PreviewContentTracker.Window w = t.visible(7, GEN, true, 100, 9_000);
        t.accept(w, content(2, "empty", 101, 102), 103);
        t.accept(w, content(3, "present", 110, 102), 111);
        PreviewContentTracker.Output out = t.bind(112);
        out.swapped();
        out.recheckTimestamp(1);
        check(t.stage(out, true, 113) == PREPARING, "timestamp without texture update");
        out.updated(0);
        out.recheckTimestamp(0);
        check(t.stage(out, true, 114) == PREPARING, "update before latch");
        out.recheckTimestamp(1);
        check(t.stage(out, true, 130) == LIVE, "static frame latched after its only callback");
        t.accept(w, content(4, "empty", 135, 136), 137);
        out.recheckTimestamp(2);
        check(!t.matches(out) && t.stage(t.bind(138), true, 138) == EMPTY,
                "late timestamp after an empty boundary");
    }

    private static void deliveryAndHandoff() {
        PreviewContentTracker t = new PreviewContentTracker();
        PreviewContentTracker.Window w = t.visible(7, GEN, true, 1, 9_000);
        t.accept(w, content(2, "present", 20, 0), 30);
        PreviewContentTracker.Output pip = t.bind(31);
        pip.updated(1);
        check(t.stage(pip, true, 32) == PREPARING, "update without swap");
        pip.swapped();
        check(t.stage(pip, true, 33) == LIVE && t.showingLive(), "reverse callback order");
        t.detach(pip);
        check(!t.showingLive() && !t.matches(pip)
                && t.visible(7, GEN, true, 34, 9_000) == w, "direct handoff");
        PreviewContentTracker.Output full = t.bind(34);
        check(t.stage(full, true, 35) == PREPARING, "new full-screen canvas must get its own frame");
        full.updated(1);
        full.swapped();
        check(t.stage(full, true, 36) == LIVE, "new full-screen canvas delivered");
        check(t.stage(full, true, 4_000) == LIVE, "playing over 2s does not flicker");
        t.accept(w, content(3, "unknown", 4_001, 0), 4_002);
        check(t.stage(full, true, 4_003) == LIVE, "unknown keeps existing live output");
        check(t.stage(full, true, 9_000) == ERROR && !t.showingLive(), "stale control must cover");
        check(t.visible(7, GEN, true, 9_001, 15_001) != w && !t.matches(full),
                "restoring control starts a new window");
        t.hide();
        check(t.bind(9_010) == null && !t.matches(full), "STOP disables old delivery");
        check(t.stage(null, true, 9_011) == ERROR, "disconnection covers without a grace period");
    }

    private static void freshnessAndReentry() {
        PreviewContentTracker t = new PreviewContentTracker();
        PreviewContentTracker.Window w = t.visible(7, GEN, true, 10, 10_000);
        PreviewContent present = content(3, "present", 20, 0);
        t.accept(w, present, 21);
        t.hide();
        PreviewContentTracker.Window next = t.visible(7, GEN, true, 22, 10_000);
        PreviewContentTracker.Output out = t.bind(22);
        out.updated(1);
        out.swapped();
        t.accept(w, content(4, "present", 23, 0), 24);
        check(t.stage(out, true, 24) == PREPARING, "reply for prior visibility period");
        t.accept(next, present, 25);
        check(t.stage(out, true, 25) == PREPARING, "same-sequence present from hidden period");
        t.accept(next, content(4, "present", 26, 0), 27);
        check(t.stage(out, true, 2_026) == PREPARING, "last-moment check blocks exactly 2000ms");
        t.accept(next, content(5, "present", 2_030, 0), 2_031);
        check(t.stage(out, true, 2_031) == LIVE, "fresh present recovers with static frame");
        t.visible(7, NEXT, true, 2_040, 12_000);
        check(!t.matches(out) && !t.showingLive(), "display ID reused with new generation");
        check(t.stage(t.bind(2_041), false, 2_042) == ERROR, "ImageReader fallback");
    }

    private static void badSnapshotsNeverReveal() {
        PreviewContentTracker t = new PreviewContentTracker();
        PreviewContentTracker.Window w = t.visible(7, GEN, true, 10, 10_000);
        PreviewContent latest = content(5, "present", 30, 20);
        t.accept(w, latest, 31);
        PreviewContentTracker.Output out = t.bind(31);
        out.swapped();
        out.updated(1);
        Map<String, Object> wrongId = fields(6, "present", 32, 20);
        wrongId.put("display_id", 8);
        Map<String, Object> wrongGeneration = fields(6, "present", 32, 20);
        wrongGeneration.put("display_generation", NEXT);
        for (PreviewContent invalid : new PreviewContent[] {
                null, PreviewContent.parse(wrongId), PreviewContent.parse(wrongGeneration),
                content(4, "present", 32, 20), content(5, "present", 32, 20),
                content(6, "present", 32, 19), content(6, "present", 41, 20),
                content(6, "present", 32, 41)}) {
            t.accept(w, latest, 40);
            t.accept(w, invalid, 40);
            check(t.stage(out, true, 40) == PREPARING, "invalid projection cannot grant reveal");
        }
        t.accept(w, latest, 50);
        check(t.stage(out, true, 51) == LIVE, "identical retransmission");
    }

    private static void timeoutAndRecovery() {
        PreviewContentTracker t = new PreviewContentTracker();
        PreviewContentTracker.Window w = t.visible(7, GEN, true, 100, 10_000);
        t.accept(w, content(2, "empty", 110, 130), 140);
        PreviewContentTracker.Output out = t.bind(140);
        check(t.stage(out, true, 150) == EMPTY, "idle");
        PreviewContent present = content(3, "present", 190, 130);
        t.accept(w, present, 200);
        check(t.stage(out, true, 200) == PREPARING, "present with only overlapping frame");
        for (long now = 450; now < 3_200; now += 250) {
            t.accept(w, present, now);
            check(t.stage(out, true, now) == PREPARING, "wait through repeated sync");
        }
        check(t.stage(out, true, 3_200) == ERROR, "no valid delivery for three seconds");
        t.accept(w, content(4, "present", 3_200, 130), 3_210);
        out.swapped();
        out.updated(1);
        check(t.stage(out, true, 3_220) == LIVE, "delivery recovers from timeout");
        out.failed = true;
        check(t.stage(out, true, 3_230) == ERROR, "output failure covers immediately");
    }

    private static void check(boolean ok, String label) {
        if (!ok) throw new AssertionError(label);
    }
}
