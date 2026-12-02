package com.mobileuse.vnext;

import android.content.ComponentName;
import android.content.Context;
import android.content.ServiceConnection;
import android.os.IBinder;
import android.os.RemoteException;
import android.os.SystemClock;

import com.mobileuse.vnext.shizuku.IShizukuDisplayService;
import com.mobileuse.vnext.shizuku.ShizukuServiceRules;

import java.util.concurrent.atomic.AtomicBoolean;

import rikka.shizuku.Shizuku;

/**
 * One per-create Shizuku display-helper binding.
 *
 * <p>Every attempt gets a unique tag and process-name suffix, so a delayed
 * callback can only ever speak for its captured local generation. The session
 * waits at most eight seconds for {@code onServiceConnected}, then calls
 * {@code endpoint(command, instance)} on the returned Binder and verifies that
 * the service reports UID 0 or 2000. Unbinding is asynchronous and idempotent with
 * {@code remove=true}; the caller never blocks on the Shizuku server.</p>
 */
final class ShizukuDisplaySession {

    interface Listener {
        void onDisplayHelperLost();
    }

    static final String SERVICE_CLASS = "com.mobileuse.vnext.shizuku.ShizukuDisplayService";
    private static final String TAG_PREFIX = "mobileuse-display-";
    private static final String PROCESS_SUFFIX_PREFIX = "display";
    private static final int USER_SERVICE_VERSION = 1;
    private static final long MAX_AWAIT_MS = 8000L;

    private final Context context;
    private final SelfDeployLog log;
    private final String createCommandId;
    private final String appInstanceId;
    private final long sequence;
    private final Listener listener;
    private final Object lock = new Object();
    private final AtomicBoolean unbindStarted = new AtomicBoolean();

    private Shizuku.UserServiceArgs args;
    private ServiceConnection connection;
    private IShizukuDisplayService service;
    private IBinder serviceBinder;
    private IBinder.DeathRecipient deathRecipient;
    private IBinder endpoint;
    private int remoteUid = -1;
    private long localGeneration;
    private boolean binding;
    private boolean bound;
    private boolean stopped;
    private boolean lostNotified;
    private String failureCode;

    ShizukuDisplaySession(Context context, SelfDeployLog log, String createCommandId,
            String appInstanceId, long sequence, Listener listener) {
        this.context = context;
        this.log = log;
        this.createCommandId = createCommandId;
        this.appInstanceId = appInstanceId;
        this.sequence = sequence;
        this.listener = listener;
    }

    /** Starts one asynchronous bind attempt; callbacks own the result. */
    boolean beginBind() {
        final long capturedGeneration;
        final Shizuku.UserServiceArgs capturedArgs;
        final ServiceConnection capturedConnection;
        synchronized (lock) {
            if (stopped || binding || bound || args != null || connection != null) {
                return false;
            }
            localGeneration++;
            capturedGeneration = localGeneration;
            binding = true;
            failureCode = null;
            capturedArgs = new Shizuku.UserServiceArgs(new ComponentName(
                    context.getPackageName(), SERVICE_CLASS))
                    .daemon(false)
                    .processNameSuffix(PROCESS_SUFFIX_PREFIX + sequence)
                    .tag(TAG_PREFIX + sequence)
                    .version(USER_SERVICE_VERSION);
            capturedConnection = new ServiceConnection() {
                @Override
                public void onServiceConnected(ComponentName name, IBinder binder) {
                    handleConnected(capturedGeneration, binder);
                }

                @Override
                public void onServiceDisconnected(ComponentName name) {
                    handleLost(capturedGeneration, "display_service_lost");
                }

                @Override
                public void onBindingDied(ComponentName name) {
                    handleLost(capturedGeneration, "display_service_lost");
                }

                @Override
                public void onNullBinding(ComponentName name) {
                    handleFailure(capturedGeneration, "display_bind_failed");
                }
            };
            args = capturedArgs;
            connection = capturedConnection;
        }
        try {
            Shizuku.bindUserService(capturedArgs, capturedConnection);
            log.record("display_bind_start", sequence, null);
            return true;
        } catch (Throwable error) {
            synchronized (lock) {
                if (capturedGeneration == localGeneration) {
                    localGeneration++;
                }
                binding = false;
                args = null;
                connection = null;
                if (failureCode == null) {
                    failureCode = "display_bind_failed";
                }
            }
            log.record("display_bind_failed", sequence, null);
            return false;
        }
    }

    /**
     * Waits for the connection and the private endpoint. The wait is hard
     * capped at eight seconds regardless of the caller's bridge budget.
     */
    boolean awaitBound(long timeoutMs) {
        long waitMs = timeoutMs <= 0L ? MAX_AWAIT_MS : Math.min(timeoutMs, MAX_AWAIT_MS);
        long deadlineAt = SystemClock.elapsedRealtime() + waitMs;
        IShizukuDisplayService current = null;
        long generation = -1L;
        synchronized (lock) {
            while (!stopped && failureCode == null) {
                if (service != null) {
                    current = service;
                    generation = localGeneration;
                    break;
                }
                long remaining = deadlineAt - SystemClock.elapsedRealtime();
                if (remaining <= 0L) {
                    failureCode = "display_bind_timeout";
                    break;
                }
                try {
                    lock.wait(remaining);
                } catch (InterruptedException interrupted) {
                    Thread.currentThread().interrupt();
                    failureCode = "display_bind_timeout";
                    break;
                }
            }
            if (current == null && failureCode == null && !stopped) {
                failureCode = "display_bind_timeout";
            }
        }
        if (current == null) {
            discard();
            return false;
        }
        int uid;
        IBinder boundEndpoint;
        try {
            uid = current.uid();
            if (!ShizukuServiceRules.isTrustedUid(uid)) {
                failAwait("display_uid_rejected");
                return false;
            }
            boundEndpoint = current.endpoint(createCommandId, appInstanceId);
        } catch (RemoteException | RuntimeException failure) {
            failAwait("display_endpoint_unavailable");
            return false;
        }
        String rejected = null;
        synchronized (lock) {
            if (stopped || generation != localGeneration || service != current) {
                rejected = "display_service_lost";
            } else if (boundEndpoint == null || !boundEndpoint.pingBinder()) {
                rejected = "display_endpoint_unavailable";
            } else {
                remoteUid = uid;
                endpoint = boundEndpoint;
                bound = true;
                binding = false;
                lock.notifyAll();
            }
        }
        if (rejected != null) {
            failAwait(rejected);
            return false;
        }
        log.record("display_bound", sequence, null);
        return true;
    }

    DisplayHelperProvider.PreparedDisplay preparedDisplay() {
        synchronized (lock) {
            if (stopped || !bound || endpoint == null || serviceBinder == null
                    || !serviceBinder.isBinderAlive()) {
                return null;
            }
            return new DisplayHelperProvider.PreparedDisplay(endpoint, remoteUid);
        }
    }

    String failureCode() {
        synchronized (lock) {
            return failureCode;
        }
    }

    /** Non-blocking teardown of this attempt's binding, idempotent. */
    void unbind() {
        discard();
    }

    /** Idempotent: close local state, drop callbacks, and unbind asynchronously. */
    void discard() {
        final Shizuku.UserServiceArgs capturedArgs;
        final ServiceConnection capturedConnection;
        final IBinder capturedBinder;
        final IBinder.DeathRecipient capturedRecipient;
        synchronized (lock) {
            if (stopped) {
                return;
            }
            stopped = true;
            localGeneration++;
            binding = false;
            bound = false;
            capturedArgs = args;
            capturedConnection = connection;
            capturedBinder = serviceBinder;
            capturedRecipient = deathRecipient;
            args = null;
            connection = null;
            service = null;
            serviceBinder = null;
            deathRecipient = null;
            endpoint = null;
            remoteUid = -1;
            lock.notifyAll();
        }
        if (capturedBinder != null && capturedRecipient != null) {
            try {
                capturedBinder.unlinkToDeath(capturedRecipient, 0);
            } catch (Throwable ignored) {
                // The binder may already be dead; the generation is closed regardless.
            }
        }
        unbindAsync(capturedArgs, capturedConnection);
        log.record("display_session_discard", sequence, null);
    }

    private void failAwait(String code) {
        synchronized (lock) {
            if (failureCode == null) {
                failureCode = code;
            }
            binding = false;
            lock.notifyAll();
        }
        discard();
    }

    private void handleConnected(long generation, IBinder binder) {
        final IBinder.DeathRecipient recipient;
        synchronized (lock) {
            if (stopped || generation != localGeneration || !binding || binder == null) {
                return;
            }
            IShizukuDisplayService connected = IShizukuDisplayService.Stub.asInterface(binder);
            if (connected == null) {
                binding = false;
                if (failureCode == null) {
                    failureCode = "display_bind_failed";
                }
                lock.notifyAll();
                return;
            }
            binding = false;
            serviceBinder = binder;
            service = connected;
            recipient = new IBinder.DeathRecipient() {
                @Override
                public void binderDied() {
                    handleLost(generation, "display_service_lost");
                }
            };
            deathRecipient = recipient;
            lock.notifyAll();
        }
        try {
            binder.linkToDeath(recipient, 0);
        } catch (Throwable dead) {
            handleLost(generation, "display_service_lost");
        }
    }

    private void handleFailure(long generation, String code) {
        synchronized (lock) {
            if (stopped || generation != localGeneration) {
                return;
            }
            binding = false;
            if (failureCode == null) {
                failureCode = code;
            }
            lock.notifyAll();
        }
        log.record("display_bind_failed", sequence, code);
    }

    private void handleLost(long generation, String code) {
        final Shizuku.UserServiceArgs capturedArgs;
        final ServiceConnection capturedConnection;
        final IBinder capturedBinder;
        final IBinder.DeathRecipient capturedRecipient;
        boolean notify = false;
        synchronized (lock) {
            if (stopped || generation != localGeneration) {
                return;
            }
            notify = bound;
            localGeneration++;
            binding = false;
            bound = false;
            capturedArgs = args;
            capturedConnection = connection;
            capturedBinder = serviceBinder;
            capturedRecipient = deathRecipient;
            args = null;
            connection = null;
            service = null;
            serviceBinder = null;
            deathRecipient = null;
            endpoint = null;
            remoteUid = -1;
            if (failureCode == null) {
                failureCode = code;
            }
            lock.notifyAll();
            if (notify && !lostNotified) {
                lostNotified = true;
            } else {
                notify = false;
            }
        }
        if (capturedBinder != null && capturedRecipient != null) {
            try {
                capturedBinder.unlinkToDeath(capturedRecipient, 0);
            } catch (Throwable ignored) {
                // The binder may already be dead; the generation is closed regardless.
            }
        }
        unbindAsync(capturedArgs, capturedConnection);
        log.record("display_service_lost", sequence, code);
        if (notify) {
            listener.onDisplayHelperLost();
        }
    }

    private void unbindAsync(final Shizuku.UserServiceArgs capturedArgs,
            final ServiceConnection capturedConnection) {
        if (capturedArgs == null || capturedConnection == null) {
            return;
        }
        if (!unbindStarted.compareAndSet(false, true)) {
            return;
        }
        Thread thread = new Thread(new Runnable() {
            @Override
            public void run() {
                try {
                    Shizuku.unbindUserService(capturedArgs, capturedConnection, true);
                } catch (Throwable ignored) {
                    // The service may already be gone; no retry is attempted here.
                }
            }
        }, "display-unbind-" + sequence);
        thread.setDaemon(true);
        thread.start();
    }
}
