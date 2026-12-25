package com.mobileuse.vnext;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/**
 * Pure JVM tests for {@link PreviewHudTracker}: dedup by {@code (serviceInstanceId, id, seq)},
 * in-place stage evolution, spatial(3)/key(1) limits, fade timing, clearing on rotation/generation/
 * stop/stale, and round-trip rotation non-replay via preserved 64-entry watermarks.
 */
public final class PreviewHudTrackerTest {
    private static final String SVC_A = "svc-a";
    private static final String SVC_B = "svc-b";
    private static final String GEN_1 = "11111111-1111-4111-8111-111111111111";
    private static final String GEN_2 = "22222222-2222-4222-8222-222222222222";

    public static void main(String[] args) {
        testDedupAndInPlaceEvolution();
        testStandbyConsumesHiddenEvents();
        testSpatialAndKeyLimits();
        testFadeTimingsAndHasActiveItems();
        testClearOnStopStaleModeAndGeneration();
        testRoundTripRotationNeverReplays();
        testServiceInstanceSwitchResetsWatermarks();
        testWatermarkCap64();
        System.out.println("PreviewHudTrackerTest passed");
    }

    private static void testStandbyConsumesHiddenEvents() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        PreviewHudWireRules.PreviewHudEvent first = tap(1, 1, GEN_1, 1080, 2400, 0, "aim");
        PreviewHudWireRules.PreviewHudEvent hidden = tap(2, 1, GEN_1, 1080, 2400, 0, "aim");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(first), 1000L, true);
        tracker.clearActive();
        int[] redraws = {0};
        tracker.addListener(() -> redraws[0]++);
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Arrays.asList(first, hidden), 1050L, false);
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Arrays.asList(first, hidden), 1100L, true);
        check(redraws[0] == 0 && !tracker.hasActiveItems(1100L), "covered IDs never replay");
    }

    private static void testDedupAndInPlaceEvolution() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        int[] changes = { 0 };
        tracker.addListener(() -> changes[0]++);

        PreviewHudWireRules.PreviewHudEvent aim = tap(1, 1, GEN_1, 1080, 2400, 0, "aim");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(aim), 1000L);
        check(changes[0] == 1, "first event notifies");
        check(tracker.spatialSnapshot(1000L).size() == 1, "1 spatial item");

        // Repeating same (id, seq) must be ignored and not reset stageStartMs.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(aim), 1500L);
        check(changes[0] == 1, "duplicate heartbeat does not notify");
        check(tracker.spatialSnapshot(1500L).get(0).stageStartMs == 1000L, "duplicate does not reset timer");

        // Higher seq evolves in place.
        PreviewHudWireRules.PreviewHudEvent active = tap(1, 2, GEN_1, 1080, 2400, 0, "active");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(active), 1600L);
        check(changes[0] == 2, "evolution notifies");
        PreviewHudTracker.TrackedEvent evolved = tracker.spatialSnapshot(1600L).get(0);
        check("active".equals(evolved.event.stage) && evolved.activeStartMs == 1600L, "evolved to active");

        // Older seq ignored.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(aim), 1700L);
        check("active".equals(tracker.spatialSnapshot(1700L).get(0).event.stage), "older seq ignored");

        // Transition to succeeded preserves activeStartMs and starts 1200ms fade.
        PreviewHudWireRules.PreviewHudEvent ok = tap(1, 3, GEN_1, 1080, 2400, 0, "succeeded");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(ok), 1800L);
        PreviewHudTracker.TrackedEvent settled = tracker.spatialSnapshot(1800L).get(0);
        check(settled.activeStartMs == 1600L && settled.stageStartMs == 1800L, "succeeded timing");
    }

    private static void testSpatialAndKeyLimits() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0, Arrays.asList(
                tap(1, 1, GEN_1, 1080, 2400, 0, "succeeded"),
                tap(2, 1, GEN_1, 1080, 2400, 0, "succeeded"),
                tap(3, 1, GEN_1, 1080, 2400, 0, "succeeded"),
                tap(4, 1, GEN_1, 1080, 2400, 0, "succeeded")
        ), 1000L);
        List<PreviewHudTracker.TrackedEvent> spatial = tracker.spatialSnapshot(1000L);
        check(spatial.size() == 3, "max 3 spatial items");
        check(spatial.get(0).event.id == 2L && spatial.get(1).event.id == 3L && spatial.get(2).event.id == 4L,
                "oldest evicted");
        check(Math.abs(spatial.get(0).recencyWeight - 0.40f) < 1e-6f, "oldest weight 0.40");
        check(Math.abs(spatial.get(1).recencyWeight - 0.65f) < 1e-6f, "middle weight 0.65");
        check(Math.abs(spatial.get(2).recencyWeight - 1.00f) < 1e-6f, "newest weight 1.00");

        // Key max 1: new id immediately replaces old.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(key(10, 1, GEN_1, 1080, 2400, 0, "active", "BACK")), 1000L);
        check("BACK".equals(tracker.keySnapshot(1000L).event.key), "first key present");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(key(11, 1, GEN_1, 1080, 2400, 0, "active", "ENTER")), 1100L);
        check(tracker.keySnapshot(1100L).event.id == 11L && "ENTER".equals(tracker.keySnapshot(1100L).event.key),
                "new key replaces old");
    }

    private static void testFadeTimingsAndHasActiveItems() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(1, 1, GEN_1, 1080, 2400, 0, "succeeded")), 1000L);
        check(Math.abs(PreviewHudTracker.fadeAlpha("succeeded", 450L) - 1.0f) < 1e-6f, "succeeded hold 450ms");
        check(PreviewHudTracker.fadeAlpha("succeeded", 825L) < 1.0f && PreviewHudTracker.fadeAlpha("succeeded", 825L) > 0f,
                "succeeded mid fade");
        check(tracker.hasActiveItems(2199L), "still active before 1200ms");
        check(!tracker.hasActiveItems(2200L), "gone at 1200ms");

        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(2, 1, GEN_1, 1080, 2400, 0, "failed")), 3000L);
        check(Math.abs(PreviewHudTracker.fadeAlpha("failed", 1000L) - 1.0f) < 1e-6f, "failed hold 1000ms");
        check(tracker.hasActiveItems(4799L), "failed still active before 1800ms");
        check(!tracker.hasActiveItems(4800L), "failed gone at 1800ms");

        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(3, 1, GEN_1, 1080, 2400, 0, "aim")), 5000L);
        check(tracker.hasActiveItems(12999L), "aim alive before 8000ms");
        check(!tracker.hasActiveItems(13000L), "aim expired at 8000ms");
    }

    private static void testClearOnStopStaleModeAndGeneration() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(1, 1, GEN_1, 1080, 2400, 0, "active")), 1000L);
        check(tracker.hasActiveItems(1000L), "active initially");

        // !fresh clears immediately.
        tracker.update(SVC_A, false, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.emptyList(), 1010L);
        check(!tracker.hasActiveItems(1010L), "cleared on stale");

        // New event accepted; stopPending clears immediately.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(2, 1, GEN_1, 1080, 2400, 0, "active")), 1020L);
        tracker.update(SVC_A, true, true, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(3, 1, GEN_1, 1080, 2400, 0, "active")), 1030L);
        check(!tracker.hasActiveItems(1030L), "cleared on stopPending");

        // primary mode clears immediately.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(4, 1, GEN_1, 1080, 2400, 0, "active")), 1040L);
        tracker.update(SVC_A, true, false, "primary", GEN_1, 1080, 2400, 0,
                Collections.emptyList(), 1050L);
        check(!tracker.hasActiveItems(1050L), "cleared on primary mode");

        // generation change clears immediately.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(5, 1, GEN_1, 1080, 2400, 0, "active")), 1060L);
        tracker.update(SVC_A, true, false, "virtual", GEN_2, 1080, 2400, 0,
                Collections.singletonList(tap(5, 2, GEN_1, 1080, 2400, 0, "active")), 1070L);
        check(!tracker.hasActiveItems(1070L), "cleared on gen change and mismatched gen ignored");
    }

    private static void testRoundTripRotationNeverReplays() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        PreviewHudWireRules.PreviewHudEvent preRot = tap(1, 1, GEN_1, 1080, 2400, 0, "succeeded");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(preRot), 1000L);
        check(tracker.hasActiveItems(1000L), "shown at r=0");

        // Rotate r=0 -> r=1: active list cleared immediately.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 2400, 1080, 1,
                Collections.emptyList(), 1100L);
        check(!tracker.hasActiveItems(1100L), "cleared on rotate to r=1");

        // Rotate back r=1 -> r=0 with old pre-rotation event still in payload: must NOT replay!
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(preRot), 1200L);
        check(!tracker.hasActiveItems(1200L), "round-trip rotation does NOT replay old (id,seq)");

        // Higher seq on same id at r=0 DOES render.
        PreviewHudWireRules.PreviewHudEvent newer = tap(1, 2, GEN_1, 1080, 2400, 0, "active");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(newer), 1300L);
        check(tracker.hasActiveItems(1300L), "newer seq after round-trip renders");
    }

    private static void testServiceInstanceSwitchResetsWatermarks() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        PreviewHudWireRules.PreviewHudEvent ev = tap(1, 5, GEN_1, 1080, 2400, 0, "active");
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(ev), 1000L);
        // Switching to SVC_B resets watermarks so (id=1, seq=1) is accepted again.
        PreviewHudWireRules.PreviewHudEvent evReset = tap(1, 1, GEN_1, 1080, 2400, 0, "active");
        tracker.update(SVC_B, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(evReset), 1100L);
        check(tracker.spatialSnapshot(1100L).get(0).event.seq == 1L, "new service instance resets watermark");
    }

    private static void testWatermarkCap64() {
        PreviewHudTracker tracker = new PreviewHudTracker();
        // Record ids 1..65 (65 distinct ids > cap 64 -> id=1 evicted).
        for (int id = 1; id <= 65; id++) {
            tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                    Collections.singletonList(tap(id, 1, GEN_1, 1080, 2400, 0, "active")), 1000L + id);
        }
        // id=65 still deduplicated.
        tracker.clearActive();
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(65, 1, GEN_1, 1080, 2400, 0, "active")), 2000L);
        check(!tracker.hasActiveItems(2000L), "recent id=65 stays deduplicated");

        // id=1 was evicted past 64-entry cap so it can be accepted again.
        tracker.update(SVC_A, true, false, "virtual", GEN_1, 1080, 2400, 0,
                Collections.singletonList(tap(1, 1, GEN_1, 1080, 2400, 0, "active")), 2010L);
        check(tracker.hasActiveItems(2010L), "oldest id=1 evicted past 64-entry cap");
    }

    private static PreviewHudWireRules.PreviewHudEvent tap(long id, long seq, String gen,
            int w, int h, int rot, String stage) {
        return new PreviewHudWireRules.PreviewHudEvent(
                id, seq, "op-" + id, gen, w, h, rot, "tap", stage,
                null, new PreviewHudWireRules.IntPoint(100, 200),
                null, null, null, null, null, null);
    }

    private static PreviewHudWireRules.PreviewHudEvent key(long id, long seq, String gen,
            int w, int h, int rot, String stage, String label) {
        return new PreviewHudWireRules.PreviewHudEvent(
                id, seq, "op-" + id, gen, w, h, rot, "key", stage,
                null, null, null, null, null, null, null, label);
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
