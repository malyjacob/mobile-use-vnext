package com.mobileuse.vnext;

/** Fixed, private API-36 display bridge. No arbitrary shell, display ID or Binder call is accepted. */
final class RootDisplayProtocol {
    static final String DESCRIPTOR = "com.mobileuse.vnext.RootDisplay.v2";
    static final String EVENTS = "com.mobileuse.vnext.RootDisplayEvents.v2";
    static final int CREATE = 1;
    static final int CLOSE = 2;
    static final int VERIFY = 3;
    static final int CAPABILITY = 1;
    static final int STOPPED = 2;
    static final int CREATE_RESULT = 3;
    static final int VERIFY_RESULT = 4;
    static final int RESULT_OK = 0;
    static final int RESULT_CANCELLED = 1;
    static final int RESULT_CREATE_FAILED = 2;
    static final int RESULT_IME_HIDE_UNCONFIRMED = 3;
    static final int RESULT_VERIFY_UNAVAILABLE = 4;
    static final int RESULT_HELPER_UNAVAILABLE = 5;
    static final int IME_HIDE = 2;
    static final int IME_DEFAULT = 1;
    static final int IME_UNKNOWN = -1;
    static final int IME_MODE_REQUIRE_HIDE = 0;
    static final int IME_MODE_ALLOW_DEGRADE = 1;
    static final int ROTATION_POLICY_DEGRADED = 0;
    static final int ROTATION_POLICY_APPLIED = 1;
    static final String ROTATION_OUTCOME_DEGRADED = "rotation_policy_degraded";
    static final String ROTATION_OUTCOME_APPLIED = "rotation_policy_applied";
    static final long DEADLINE_MS = 8000;

    /**
     * Only a display created by this helper may receive the single-display rotation policy.
     * The primary display (id 0) must never be touched.
     */
    static boolean rotationPolicyTarget(int displayId) {
        return displayId > 0;
    }

    /**
     * Normalizes a rotation policy result to the fixed enum. Missing, unknown or failed
     * values degrade; only an explicit applied result is reported as applied.
     */
    static int rotationPolicy(int value) {
        return value == ROTATION_POLICY_APPLIED
                ? ROTATION_POLICY_APPLIED : ROTATION_POLICY_DEGRADED;
    }

    /** Old CREATE_RESULT frames without the trailing field read as degraded. */
    static int rotationPolicy(boolean present, int value) {
        return present ? rotationPolicy(value) : ROTATION_POLICY_DEGRADED;
    }

    /** Closed diagnostic vocabulary written next to DISPLAY_CREATED. */
    static String rotationOutcome(int value) {
        return rotationPolicy(value) == ROTATION_POLICY_APPLIED
                ? ROTATION_OUTCOME_APPLIED : ROTATION_OUTCOME_DEGRADED;
    }

    private RootDisplayProtocol() { }
}
