package com.mobileuse.vnext.shizuku;

import android.os.IBinder;

/**
 * Fixed Shizuku display-helper contract for one per-create user-service process.
 *
 * <p>The explicit destroy transaction follows the Shizuku user-service
 * convention: {@code FIRST_CALL_TRANSACTION + 16777114}. {@code uid} and
 * {@code endpoint} are app-facing and verify the calling UID; {@code destroy}
 * is reserved for the Shizuku shell/root service that owns the process.</p>
 */
interface IShizukuDisplayService {

    int uid() = 1;

    IBinder endpoint(String createCommandId, String appInstanceId) = 2;

    void destroy() = 16777114;
}
