package com.mobileuse.vnext;

/**
 * Pure JVM checks for the stop-sync scheduling rule.
 *
 * <p>Reproduces the baseline defect: the idle heartbeat sent {@code stop_seq=0}
 * because the guard did not require a pending stop. The first check failed
 * before the fix; the policy now requires a pending intent and a positive
 * sequence.</p>
 */
public final class StopSyncPolicyTest {
    public static void main(String[] args) {
        idleHeartbeatHasNoStopToSend();
        pendingStopWithSequenceIsSent();
        pendingStopWithoutSequenceIsNeverSent();
        inFlightOrBackgroundStopIsNotRepeated();
        System.out.println("StopSyncPolicyTest passed");
    }

    private static void idleHeartbeatHasNoStopToSend() {
        check(!StopSyncPolicy.shouldSend(false, 0, false, true),
                "an idle heartbeat must not send stop_seq=0");
    }

    private static void pendingStopWithSequenceIsSent() {
        check(StopSyncPolicy.shouldSend(true, 1, false, true),
                "a pending stop with a positive sequence must be sent");
    }

    private static void pendingStopWithoutSequenceIsNeverSent() {
        check(!StopSyncPolicy.shouldSend(true, 0, false, true),
                "a pending stop without a positive sequence must not be sent");
    }

    private static void inFlightOrBackgroundStopIsNotRepeated() {
        check(!StopSyncPolicy.shouldSend(true, 1, true, true),
                "an in-flight stop must not be duplicated");
        check(!StopSyncPolicy.shouldSend(true, 1, false, false),
                "a background stop must wait for the foreground");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
