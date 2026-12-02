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
}
