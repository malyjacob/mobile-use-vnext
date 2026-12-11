package com.mobileuse.vnext;

import android.content.ComponentName;
import android.content.Context;
import android.content.ServiceConnection;
import android.os.IBinder;
import android.os.RemoteException;
import android.os.SystemClock;

import com.mobileuse.vnext.shizuku.IShizukuUserService;
import com.mobileuse.vnext.shizuku.ShizukuServiceRules;

import moe.shizuku.server.IShizukuService;
import rikka.shizuku.Shizuku;

/**
 * Shizuku authorization and user-service binding for the single-APK runtime.
 *
 * <p>The public API is used only to request permission, observe the global
 * binder and bind/unbind the fixed user service. The live grant is always read
 * through the pinned AIDL (`IShizukuService.checkSelfPermission()`), never the
 * cached `Shizuku.checkSelfPermission()`. Every callback is tagged with a local
 * binding generation: stale connect, disconnect and binder-death callbacks
 * cannot close or vouch for a newer binding.
 */
final class ShizukuUserServiceSession {

    static final String USER_SERVICE_CLASS = "com.mobileuse.vnext.shizuku.ShizukuUserService";
    private static final String SERVICE_TAG = "mobileuse-shizuku";
    private static final String PROCESS_SUFFIX = "shizuku";
    // Bumped for the gesture capability and managed gesture transaction so a
    // previously deployed 1.0 user service is never reused for this build.
    private static final int USER_SERVICE_VERSION = 2;
    private static final long BIND_TIMEOUT_MS = 15000L;

    interface Listener {
        void onUserServiceLost();

        void onGlobalBinderLost();

        void onPermissionResult(int grantResult);
    }

    private final Context context;
    private final SelfDeployLog log;
    private final Listener listener;
    private final Object lock = new Object();

    private final Shizuku.OnBinderReceivedListener binderReceivedListener = this::handleBinderReceived;
    private final Shizuku.OnBinderDeadListener binderDeadListener = this::handleBinderDead;
    private final Shizuku.OnRequestPermissionResultListener permissionListener =
            new Shizuku.OnRequestPermissionResultListener() {
                @Override
                public void onRequestPermissionResult(int requestCode, int grantResult) {
                    handlePermissionResult(grantResult);
                }
            };

    private Shizuku.UserServiceArgs args;
    private ServiceConnection connection;
    private IShizukuUserService service;
    private IBinder serviceBinder;
    private IBinder.DeathRecipient deathRecipient;
    private long localGeneration;
    private long bindStartedAt;
    private boolean binding;
    private boolean unbinding;
    private boolean permissionRequested;
    private boolean stopped;
    private boolean listenersRegistered;
    // Set only after a successful start_u2 returned a port. The controller may
    // use a live u2Port()==0 reading to close this generation, but it must not
    // treat preparation (no wrapper yet) or an explicit stopU2 as an exit.
    private boolean wrapperPrepared;

    ShizukuUserServiceSession(Context context, SelfDeployLog log, Listener listener) {
        this.context = context;
        this.log = log;
        this.listener = listener;
    }

    void registerListeners() {
        synchronized (lock) {
            if (listenersRegistered || stopped) {
                return;
            }
            listenersRegistered = true;
        }
        try {
            Shizuku.addBinderReceivedListener(binderReceivedListener);
        } catch (Throwable ignored) {
            // The development component stays idle if the provider is unavailable.
        }
        try {
            Shizuku.addBinderDeadListener(binderDeadListener);
        } catch (Throwable ignored) {
            // Same as above; every decision still re-reads the live binder.
        }
        try {
            Shizuku.addRequestPermissionResultListener(permissionListener);
        } catch (Throwable ignored) {
            // A missing listener only prevents the informational callback.
        }
    }

    boolean hasBinder() {
        try {
            IBinder binder = Shizuku.getBinder();
            return binder != null && binder.pingBinder();
        } catch (Throwable error) {
            return false;
        }
    }

    /** True granted / false denied / null when the global binder is unavailable. */
    Boolean checkServerPermission() {
        try {
            IBinder binder = Shizuku.getBinder();
            if (binder == null || !binder.pingBinder()) {
                return null;
            }
            IShizukuService remote = IShizukuService.Stub.asInterface(binder);
            if (remote == null) {
                return null;
            }
            return remote.checkSelfPermission() ? Boolean.TRUE : Boolean.FALSE;
        } catch (Throwable error) {
            return null;
        }
    }

    void requestPermissionOnce() {
        synchronized (lock) {
            if (permissionRequested || stopped) {
                return;
            }
            permissionRequested = true;
        }
        try {
            Shizuku.requestPermission(0);
            log.record("shizuku_permission_request");
        } catch (Throwable error) {
            log.record("shizuku_permission_request_failed");
        }
    }

    boolean isBinding() {
        synchronized (lock) {
            return binding;
        }
    }

    boolean isBound() {
        synchronized (lock) {
            return service != null;
        }
    }

    boolean bindingTimedOut() {
        synchronized (lock) {
            return binding && SystemClock.elapsedRealtime() - bindStartedAt >= BIND_TIMEOUT_MS;
        }
    }

    /**
     * Starts one bind attempt without blocking. The callback owns the result;
     * the controller notices it on its next tick.
     */
    boolean beginBind() {
        final long capturedGeneration;
        final Shizuku.UserServiceArgs capturedArgs;
        final ServiceConnection capturedConnection;
        synchronized (lock) {
            if (stopped || binding || service != null || connection != null) {
                return false;
            }
            localGeneration++;
            capturedGeneration = localGeneration;
            bindStartedAt = SystemClock.elapsedRealtime();
            binding = true;
            wrapperPrepared = false;
            capturedArgs = new Shizuku.UserServiceArgs(new ComponentName(
                    context.getPackageName(), USER_SERVICE_CLASS))
                    .daemon(false)
                    .processNameSuffix(PROCESS_SUFFIX)
                    .tag(SERVICE_TAG)
                    .version(USER_SERVICE_VERSION);
            capturedConnection = new ServiceConnection() {
                @Override
                public void onServiceConnected(ComponentName name, IBinder binder) {
                    handleConnected(capturedGeneration, binder);
                }

                @Override
                public void onServiceDisconnected(ComponentName name) {
                    handleLost(capturedGeneration, "disconnected");
                }

                @Override
                public void onBindingDied(ComponentName name) {
                    handleLost(capturedGeneration, "binding_died");
                }

                @Override
                public void onNullBinding(ComponentName name) {
                    handleLost(capturedGeneration, "null_binding");
                }
            };
            args = capturedArgs;
            connection = capturedConnection;
        }
        try {
            Shizuku.bindUserService(capturedArgs, capturedConnection);
            log.record("shizuku_bind_start", capturedGeneration, null);
            return true;
        } catch (Throwable error) {
            synchronized (lock) {
                if (capturedGeneration == localGeneration) {
                    localGeneration++;
                }
                binding = false;
                args = null;
                connection = null;
            }
            log.record("shizuku_bind_failed", capturedGeneration, null);
            return false;
        }
    }

    /** Aborts a timed-out bind and clears its callback generation. */
    void abortBind() {
        unbind();
    }

    void unbindIfBound() {
        synchronized (lock) {
            if (!binding && service == null && args == null && connection == null) {
                return;
            }
        }
        unbind();
    }

    /**
     * Exact teardown: stop the wrapper, unlink death, unbind with removal, then
     * invalidate every callback of this binding generation.
     */
    void unbind() {
        final Shizuku.UserServiceArgs capturedArgs;
        final ServiceConnection capturedConnection;
        final IShizukuUserService capturedService;
        final IBinder capturedBinder;
        final IBinder.DeathRecipient capturedRecipient;
        synchronized (lock) {
            unbinding = true;
            localGeneration++;
            binding = false;
            capturedArgs = args;
            capturedConnection = connection;
            capturedService = service;
            capturedBinder = serviceBinder;
            capturedRecipient = deathRecipient;
            wrapperPrepared = false;
            args = null;
            connection = null;
            service = null;
            serviceBinder = null;
            deathRecipient = null;
        }
        if (capturedService != null) {
            try {
                if (!capturedService.stopU2()) {
                    log.record("stop_u2_unconfirmed");
                }
            } catch (Throwable error) {
                log.record("stop_u2_failed");
            }
        }
        if (capturedBinder != null && capturedRecipient != null) {
            try {
                capturedBinder.unlinkToDeath(capturedRecipient, 0);
            } catch (Throwable ignored) {
                // The binder may already be dead; the generation is closed regardless.
            }
        }
        if (capturedArgs != null && capturedConnection != null) {
            try {
                Shizuku.unbindUserService(capturedArgs, capturedConnection, true);
            } catch (Throwable error) {
                log.record("unbind_failed");
            }
        }
        synchronized (lock) {
            unbinding = false;
        }
        log.record("shizuku_unbound");
    }

    IShizukuUserService acquire() {
        synchronized (lock) {
            return service;
        }
    }

    int boundUid() {
        IShizukuUserService current = acquire();
        if (current == null) {
            return -1;
        }
        try {
            int uid = current.uid();
            return ShizukuServiceRules.isTrustedUid(uid) && current == acquire() ? uid : -1;
        } catch (RemoteException | RuntimeException error) {
            return -1;
        }
    }

    int serverUid() {
        try {
            return Shizuku.getUid();
        } catch (Throwable error) {
            return -1;
        }
    }

    /** Records a successful start_u2 receipt; enables the wrapper-exit watch. */
    void noteWrapperStarted(int port) {
        if (port < 1) {
            return;
        }
        synchronized (lock) {
            wrapperPrepared = true;
        }
    }

    /** An explicit stopU2 path must never look like an unexpected wrapper exit. */
    void noteWrapperStopped() {
        synchronized (lock) {
            wrapperPrepared = false;
        }
    }

    boolean wrapperPrepared() {
        synchronized (lock) {
            return wrapperPrepared;
        }
    }

    /**
     * Live wrapper port read used by the worker: 0 means the prepared wrapper is
     * gone, -1 means the query itself could not be answered (not an exit).
     */
    int wrapperPort() {
        IShizukuUserService current = acquire();
        if (current == null) {
            return -1;
        }
        try {
            return current.u2Port();
        } catch (RemoteException error) {
            return -1;
        } catch (RuntimeException error) {
            return -1;
        }
    }

    void shutdownAsync() {
        synchronized (lock) {
            if (stopped) {
                return;
            }
            stopped = true;
        }
        Thread thread = new Thread(new Runnable() {
            @Override
            public void run() {
                removeListeners();
                unbind();
                log.record("shizuku_session_stopped");
            }
        }, "shizuku-session-stop");
        thread.setDaemon(true);
        thread.start();
    }

    private void handleConnected(long generation, IBinder binder) {
        final IBinder.DeathRecipient recipient;
        synchronized (lock) {
            if (stopped || generation != localGeneration || unbinding || binder == null) {
                return;
            }
            binding = false;
            serviceBinder = binder;
            service = IShizukuUserService.Stub.asInterface(binder);
            wrapperPrepared = false;
            if (service == null) {
                localGeneration++;
                serviceBinder = null;
                args = null;
                connection = null;
                return;
            }
            recipient = new IBinder.DeathRecipient() {
                @Override
                public void binderDied() {
                    handleLost(generation, "binder_died");
                }
            };
            deathRecipient = recipient;
        }
        try {
            binder.linkToDeath(recipient, 0);
        } catch (Throwable error) {
            log.record("shizuku_link_death_failed", generation, null);
        }
        log.record("shizuku_bound", generation, null);
    }

    private void handleLost(long generation, String code) {
        boolean notify = false;
        synchronized (lock) {
            if (generation != localGeneration || stopped) {
                return;
            }
            notify = !unbinding && (service != null || binding);
            localGeneration++;
            binding = false;
            service = null;
            serviceBinder = null;
            deathRecipient = null;
            args = null;
            connection = null;
            wrapperPrepared = false;
        }
        if (!notify) {
            return;
        }
        log.record("shizuku_service_lost", generation, code);
        listener.onUserServiceLost();
    }

    private void handleBinderReceived() {
        log.record("shizuku_binder_received");
    }

    private void handleBinderDead() {
        boolean notify = false;
        synchronized (lock) {
            if (stopped) {
                return;
            }
            permissionRequested = false;
            notify = !unbinding && (service != null || binding);
            localGeneration++;
            binding = false;
            service = null;
            serviceBinder = null;
            deathRecipient = null;
            args = null;
            connection = null;
            wrapperPrepared = false;
        }
        log.record("shizuku_binder_dead");
        if (notify) {
            listener.onGlobalBinderLost();
        }
    }

    private void handlePermissionResult(int grantResult) {
        log.record("shizuku_permission_result", grantResult, null);
        listener.onPermissionResult(grantResult);
    }

    private void removeListeners() {
        synchronized (lock) {
            if (!listenersRegistered) {
                return;
            }
            listenersRegistered = false;
        }
        try {
            Shizuku.removeBinderReceivedListener(binderReceivedListener);
        } catch (Throwable ignored) {
            // Best effort during shutdown.
        }
        try {
            Shizuku.removeBinderDeadListener(binderDeadListener);
        } catch (Throwable ignored) {
            // Best effort during shutdown.
        }
        try {
            Shizuku.removeRequestPermissionResultListener(permissionListener);
        } catch (Throwable ignored) {
            // Best effort during shutdown.
        }
    }
}