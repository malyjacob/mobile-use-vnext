package com.mobileuse.vnext.shizuku;

import android.os.ParcelFileDescriptor;

/**
 * Fixed Shizuku 04 user-service contract.
 *
 * <p>The transaction ids are part of the deployed contract and must not be
 * renumbered. The reserved destroy transaction follows the Shizuku user-service
 * convention: {@code FIRST_CALL_TRANSACTION + 16777114}.</p>
 *
 * <p>{@code run} returns a confirmed process exit code in 0..255, -1 when the
 * request was rejected before dispatch, -2 when the process outcome is unknown,
 * and -3 when a bounded stream exceeded its limit.</p>
 *
 * <p>{@code gestureCapability} returns 1 only when the reflective direct
 * injector and display-id setter are available. {@code gesture} returns 0 when
 * every required event was injected inside its timing window, -1 when nothing
 * was attempted before a proven failure or cancellation, and -2 when at least
 * one event may have been attempted (partial sequence, false injection,
 * timeout or post-attempt cancellation). The cancel pipe's EOF or first byte
 * cancels the round; the user service never synthesizes a new UP or CANCEL.</p>
 */
interface IShizukuUserService {

    void destroy() = 16777114;

    int uid() = 1;

    int run(String kind, String arg, int timeoutMs, in ParcelFileDescriptor stdout,
            in ParcelFileDescriptor stderr) = 2;

    boolean pushU2(in ParcelFileDescriptor input, int size) = 3;

    int startU2(String bearer, int timeoutMs) = 4;

    int u2Port() = 5;

    boolean stopU2() = 6;

    int checkForceStopPermission(int targetUserId) = 7;

    boolean pushArtifact(String target, in ParcelFileDescriptor input, int size) = 8;

    int shellPrepare(String runId, in ParcelFileDescriptor input, int size) = 9;

    int shellAction(String op, String arg, int timeoutMs, in ParcelFileDescriptor stdout,
            in ParcelFileDescriptor stderr) = 10;

    int gestureCapability() = 11;

    int gesture(String request, int timeoutMs, in ParcelFileDescriptor cancel) = 12;
}
