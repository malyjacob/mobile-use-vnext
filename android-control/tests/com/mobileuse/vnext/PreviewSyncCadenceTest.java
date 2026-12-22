package com.mobileuse.vnext;

/**
 * Pure JVM tests for {@link PreviewSyncCadence}: 250ms/1000ms cadence gate, fast-cadence reschedule
 * transition, 80ms trailing-edge wake coalescing with +40ms post-dispatch capture, and notification
 * summary deduplication.
 */
public final class PreviewSyncCadenceTest {
    public static void main(String[] args) {
        testSyncIntervalConditions();
        testFastCadenceTransition();
        testWakeCoalescing();
        testNotificationDedup();
        System.out.println("PreviewSyncCadenceTest passed");
    }

    private static void testSyncIntervalConditions() {
        check(PreviewSyncCadence.syncIntervalMs(true, false, false, true, true, true, true) == 250L,
                "all active conditions yield 250ms");
        check(PreviewSyncCadence.syncIntervalMs(false, false, false, true, true, true, true) == 1000L,
                "!foreground -> 1000ms");
        check(PreviewSyncCadence.syncIntervalMs(true, true, false, true, true, true, true) == 1000L,
                "destroyed -> 1000ms");
        check(PreviewSyncCadence.syncIntervalMs(true, false, true, true, true, true, true) == 1000L,
                "stopPending -> 1000ms");
        check(PreviewSyncCadence.syncIntervalMs(true, false, false, false, true, true, true) == 1000L,
                "!controlFresh -> 1000ms");
        check(PreviewSyncCadence.syncIntervalMs(true, false, false, true, false, true, true) == 1000L,
                "!previewVisible -> 1000ms");
        check(PreviewSyncCadence.syncIntervalMs(true, false, false, true, true, false, true) == 1000L,
                "!activeVirtualSession -> 1000ms");
        check(PreviewSyncCadence.syncIntervalMs(true, false, false, true, true, true, false) == 1000L,
                "!powerInteractive -> 1000ms");
    }

    private static void testFastCadenceTransition() {
        check(PreviewSyncCadence.shouldRescheduleForFastCadence(1000L, 250L), "1000->250 reschedules");
        check(!PreviewSyncCadence.shouldRescheduleForFastCadence(250L, 250L), "250->250 no reschedule");
        check(!PreviewSyncCadence.shouldRescheduleForFastCadence(1000L, 1000L), "1000->1000 no reschedule");
        check(!PreviewSyncCadence.shouldRescheduleForFastCadence(250L, 1000L), "250->1000 no fast reschedule");
    }

    private static void testWakeCoalescing() {
        // First pre-dispatch wake runs immediately.
        check(PreviewSyncCadence.wakeTargetTimeMs(1000L, 0L, false, false) == 1000L,
                "first pre-dispatch immediate");
        check(PreviewSyncCadence.wakeDelayMs(1000L, 0L, false, false) == 0L, "delay 0");

        // Pre-dispatch wake >= 80ms later runs immediately.
        check(PreviewSyncCadence.wakeTargetTimeMs(1080L, 1000L, true, false) == 1080L,
                "pre-dispatch at 80ms immediate");

        // Pre-dispatch wake inside 80ms window coalesces to last + 80ms.
        check(PreviewSyncCadence.wakeTargetTimeMs(1030L, 1000L, true, false) == 1080L,
                "pre-dispatch inside window coalesces");
        check(PreviewSyncCadence.wakeDelayMs(1030L, 1000L, true, false) == 50L,
                "pre-dispatch delay 50ms");

        // Short tap post-dispatch wake at +10ms pushes to max(1010+40, 1000+80) = 1080ms (not dropped!).
        check(PreviewSyncCadence.wakeTargetTimeMs(1010L, 1000L, true, true) == 1080L,
                "short tap post-dispatch deferred to last+80");
        check(PreviewSyncCadence.wakeDelayMs(1010L, 1000L, true, true) == 70L,
                "short tap post-dispatch delay 70ms");

        // Post-dispatch wake at +60ms pushes to max(1060+40, 1000+80) = 1100ms.
        check(PreviewSyncCadence.wakeTargetTimeMs(1060L, 1000L, true, true) == 1100L,
                "later post-dispatch uses now+40");

        // Post-dispatch without prior wake schedules at now+40ms.
        check(PreviewSyncCadence.wakeTargetTimeMs(2000L, 0L, false, true) == 2040L,
                "post-dispatch without prior wake uses now+40");
    }

    private static void testNotificationDedup() {
        check(PreviewSyncCadence.shouldNotify(null, "运行中"), "first summary notifies");
        check(!PreviewSyncCadence.shouldNotify("运行中", "运行中"), "unchanged summary suppressed");
        check(PreviewSyncCadence.shouldNotify("运行中", "待命"), "changed summary notifies");
        check(!PreviewSyncCadence.shouldNotify("运行中", null), "null summary suppressed");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
