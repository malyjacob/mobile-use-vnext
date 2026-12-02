package com.mobileuse.vnext;

/**
 * Pure scheduling rule for the independent stop-sync request.
 *
 * <p>The baseline guard only checked an in-flight request and the foreground
 * fact, so the every-second tick also sent {@code stop_seq=0} when no stop was
 * pending. The service rejects that carrier with HTTP 422. This class keeps the
 * complete decision in one place so the idle baseline can be checked by a pure
 * JVM test.</p>
 */
final class StopSyncPolicy {
    private StopSyncPolicy() {
    }

    /** Reports whether one stop request is meaningful for the current state. */
    static boolean shouldSend(boolean stopPending, long stopSeq, boolean stopInFlight,
            boolean foreground) {
        // The stop endpoint requires a positive sequence and a local intent.
        // Sending the idle heartbeat's zero as a stop carrier is the baseline
        // 422; never dispatch it.
        return stopPending && stopSeq > 0 && !stopInFlight && foreground;
    }
}
