package com.mobileuse.vnext;

/**
 * App-owned gate for display-directed requests and {@code input -d <displayId>}
 * shell primitives.
 *
 * <p>The request gate binds a forwarded command or screenshot to one active
 * display attempt: the App instance and create-command UUID must match the
 * attempt's host record. The execution gate is the second layer for the shell
 * argv shape. An absent guard rejects every positive display ID and every
 * request carrying a create-command ID; {@code -d 0} and requests without a
 * display generation keep the primary-screen path.</p>
 */
public interface DisplayInputGuard {

    boolean acceptsDisplayInput(int displayId);

    /** Fail-closed default; the App registers an attempt-aware implementation. */
    default boolean acceptsDisplayRequest(String appInstance, String createCommand) {
        return false;
    }

    /**
     * App-side authority gate for one managed gesture. The gesture request
     * carries the App instance, mode, display generation and the input
     * generation frozen when the engine admitted the work; the App must observe
     * the same instance and mode, its current local generation, a matching
     * primary-mode generation, and no pending local STOP. A default
     * implementation rejects every gesture.
     */
    default boolean acceptsGestureAuthority(String appInstance, String mode,
            String displayGeneration, String inputGeneration) {
        return false;
    }
}
