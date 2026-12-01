package com.mobileuse.vnext;

import android.content.ComponentName;
import android.content.Intent;
import android.os.Bundle;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.Process;

import java.util.UUID;

/**
 * One root app_process per display attempt. The process entry keeps the UID 0
 * check, argument parsing, attach Intent and Looper; the private Binder
 * protocol itself lives in {@link DisplayHelperCore}.
 */
public final class RootDisplayMain {
    private final String commandId;
    private final String appInstance;
    private final int appUid;
    private final Handler main;
    private final DisplayHelperCore core;

    private RootDisplayMain(String command, String instance, int uid) {
        UUID.fromString(command);
        UUID.fromString(instance);
        commandId = command;
        appInstance = instance;
        if (uid < 10000) throw new IllegalArgumentException("display_app_uid_rejected");
        appUid = uid;
        main = new Handler(Looper.getMainLooper());
        core = new DisplayHelperCore(DisplayHelperCore.Mode.ROOT, command, instance, uid,
                new DisplayHelperCore.Exiter() {
                    @Override
                    public void exit() {
                        Process.killProcess(Process.myPid());
                        System.exit(0);
                    }
                });
    }

    public static void main(String[] args) {
        if (Process.myUid() != 0 || args.length != 3) System.exit(2);
        try {
            Looper.prepareMainLooper();
            RootDisplayMain helper = new RootDisplayMain(args[0], args[1], Integer.parseInt(args[2]));
            helper.core.startDeadline();
            new Thread(() -> {
                try { helper.attach(); }
                catch (ReflectiveOperationException | RuntimeException failure) { helper.core.requestExit(); }
            }, "display-helper-attach").start();
            Looper.loop();
        } catch (RuntimeException error) {
            System.exit(2);
        }
    }

    private void attach() throws ReflectiveOperationException {
        Intent intent = new Intent(RootDisplayProtocol.ACTION_ATTACH)
                .setComponent(new ComponentName("com.mobileuse.vnext", "com.mobileuse.vnext.ControlService"))
                .putExtra(RootDisplayProtocol.EXTRA_COMMAND, commandId)
                .putExtra(RootDisplayProtocol.EXTRA_INSTANCE, appInstance);
        Bundle extras = new Bundle();
        extras.putBinder(RootDisplayProtocol.EXTRA_ENDPOINT, core.endpoint());
        intent.putExtras(extras);
        Object am = Class.forName("android.app.ActivityManager").getMethod("getService").invoke(null);
        Class<?> caller = Class.forName("android.app.IApplicationThread");
        Class<?> api = Class.forName("android.app.IActivityManager");
        Object result = api.getMethod("startService", caller, Intent.class, String.class, boolean.class,
                String.class, String.class, int.class).invoke(am, null, intent, null, false,
                "com.mobileuse.vnext", null, appUid / 100000);
        if (!(result instanceof ComponentName)
                || !"com.mobileuse.vnext".equals(((ComponentName) result).getPackageName())) {
            throw new IllegalStateException("display_attach_rejected");
        }
    }
}
