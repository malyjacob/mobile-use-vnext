package com.mobileuse.vnext;

/**
 * Pure JVM checks for the per-attempt verification sequence.
 *
 * <p>Reproduces the baseline defect: with the post-increment pattern the value
 * stored for a request never equals the field, so a same-command VERIFY is
 * always rejected as cancelled. The first check fails before the fix.</p>
 */
public final class VerifyEpochTest {
    public static void main(String[] args) {
        firstRequestIsCurrent();
        newerRequestSupersedesOlder();
        lateCompletionNeverClaimsLatest();
        sequenceStaysMonotonic();
        System.out.println("VerifyEpochTest passed");
    }

    private static void firstRequestIsCurrent() {
        VerifyEpoch epoch = new VerifyEpoch();
        long first = epoch.begin();
        check(epoch.isCurrent(first), "the first request must still be current");
    }

    private static void newerRequestSupersedesOlder() {
        VerifyEpoch epoch = new VerifyEpoch();
        long first = epoch.begin();
        long second = epoch.begin();
        check(epoch.isCurrent(second), "the newest request is current");
        check(!epoch.isCurrent(first), "an older request is not current");
    }

    private static void lateCompletionNeverClaimsLatest() {
        VerifyEpoch epoch = new VerifyEpoch();
        long first = epoch.begin();
        epoch.begin();
        check(!epoch.isCurrent(first), "a late completion of an older request cannot settle the newest");
    }

    private static void sequenceStaysMonotonic() {
        VerifyEpoch epoch = new VerifyEpoch();
        long first = epoch.begin();
        long second = epoch.begin();
        long third = epoch.begin();
        check(first < second && second < third, "sequence values strictly increase");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
