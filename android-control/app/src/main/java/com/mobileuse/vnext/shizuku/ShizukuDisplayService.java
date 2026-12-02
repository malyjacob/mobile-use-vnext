package com.mobileuse.vnext.shizuku;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.os.Binder;
import android.os.IBinder;
import android.os.Process;

import com.mobileuse.vnext.DisplayHelperCore;

import java.util.UUID;

/**
 * Root or Shell Shizuku display user service for one create attempt.
 *
 * <p>Shizuku constructs this class with a package Context. The App UID is
 * captured once at construction; every app-facing entry compares the Binder
 * caller against it. Only the owning Shizuku shell/root service may call
 * {@code destroy}. The instance hands out at most one display endpoint, so a
 * late second caller can never share the attempt's Binder.</p>
 */
public final class ShizukuDisplayService extends IShizukuDisplayService.Stub {

    private final Object lock = new Object();
    private final int appUid;
    private DisplayHelperCore core;
    private boolean endpointTaken;

    /** Shizuku API v13 constructor. Shizuku supplies the package Context. */
    public ShizukuDisplayService(Context context) {
        int uid = Process.myUid();
        if (uid != Process.SHELL_UID && uid != Process.ROOT_UID) {
            throw new IllegalStateException("display_helper_uid_rejected");
        }
        if (context == null) {
            throw new IllegalArgumentException("display_helper_context_rejected");
        }
        ApplicationInfo application = context.getApplicationInfo();
        if (application == null || application.uid < 10000) {
            throw new IllegalArgumentException("display_helper_app_rejected");
        }
        appUid = application.uid;
    }

    @Override
    public int uid() {
        if (Binder.getCallingUid() != appUid) {
            throw new SecurityException("display_caller_rejected");
        }
        return Process.myUid();
    }

    @Override
    public IBinder endpoint(String createCommandId, String appInstanceId) {
        if (Binder.getCallingUid() != appUid) {
            throw new SecurityException("display_caller_rejected");
        }
        if (!isUuid(createCommandId) || !isUuid(appInstanceId)) {
            return null;
        }
        synchronized (lock) {
            if (endpointTaken) {
                return null;
            }
            endpointTaken = true;
            DisplayHelperCore created = new DisplayHelperCore(
                    DisplayHelperCore.Mode.SHIZUKU, createCommandId, appInstanceId, appUid,
                    new DisplayHelperCore.Exiter() {
                        @Override
                        public void exit() {
                            DisplayHelperCore current = core;
                            if (current != null) {
                                current.releaseNow();
                            }
                            System.exit(0);
                        }
                    });
            core = created;
            return created.endpoint();
        }
    }

    @Override
    public void destroy() {
        if (!isShizukuServerCaller()) {
            return;
        }
        DisplayHelperCore current;
        synchronized (lock) {
            current = core;
        }
        if (current != null) {
            current.releaseNow();
        }
        System.exit(0);
    }

    private static boolean isUuid(String value) {
        if (value == null || value.length() != 36) {
            return false;
        }
        try {
            return UUID.fromString(value).toString().equalsIgnoreCase(value);
        } catch (IllegalArgumentException rejected) {
            return false;
        }
    }

    private static boolean isShizukuServerCaller() {
        int callerUid = Binder.getCallingUid();
        int selfUid = Process.myUid();
        if (callerUid != Process.SHELL_UID && callerUid != Process.ROOT_UID) {
            return false;
        }
        if (selfUid != Process.SHELL_UID && selfUid != Process.ROOT_UID) {
            return false;
        }
        return callerUid == selfUid && Binder.getCallingPid() != Process.myPid();
    }
}
