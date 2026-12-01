package com.mobileuse.vnext;

/**
 * Per-attempt display verification sequence.
 *
 * <p>A repeated create command reuses the current attempt and asks the helper
 * for one policy verification. Each request must be tagged with a sequence
 * value that the completion can compare against the latest value; a late
 * completion of an older request must never be treated as current.</p>
 *
 * <p>The baseline implementation used a post-increment pattern
 * ({@code long epoch = attempt.verifyEpoch++;}) and then compared the stored
 * value with the field, so every same-command VERIFY was rejected as
 * cancelled. This class keeps the increment and the match in one place so the
 * ordering can be checked by a pure JVM test.</p>
 */
final class VerifyEpoch {
    private long current;

    /** Starts one verification request and returns its sequence value. */
    long begin() {
        return ++current;
    }

    /** Reports whether a completion tagged with {@code epoch} is still latest. */
    boolean isCurrent(long epoch) {
        return current == epoch;
    }
}
