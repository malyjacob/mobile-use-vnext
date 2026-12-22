package com.mobileuse.vnext;

import android.hardware.display.VirtualDisplayConfig;
import android.os.Binder;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.Looper;
import android.os.Parcel;
import android.os.RemoteException;
import android.view.Surface;

import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;

/**
 * Private display-helper protocol core shared by the UID 0 root entry and the
 * UID 2000 Shizuku display user service.
 *
 * <p>The endpoint accepts one-way CREATE and VERIFY requests and executes them
 * on this helper's single work thread. The helper retains the Surface until
 * CLOSE/death or a terminal create failure, so App-side logical cancellation
 * cannot invalidate a system call that is still in flight. CREATE fields are
 * read in protocol order; the display name, owner package and IME mode are the
 * appended tail introduced with this core.
 */
public final class DisplayHelperCore {

    public enum Mode { ROOT, SHIZUKU }

    public interface Exiter {
        void exit();
    }

    private static final String DISPLAY_MANAGER = "android.hardware.display.IDisplayManager";
    private static final String DISPLAY_CALLBACK = "android.hardware.display.IVirtualDisplayCallback";
    private static final int DISPLAY_FLAGS = 1 | 8 | (1 << 8) | (1 << 10);
    private static final int MAX_IDENTITY_LENGTH = 64;
    private static final int FIXED_TO_USER_ROTATION_DISABLED = 1;
    private static final int USER_ROTATION_LOCKED = 0;
    private static final String ROTATION_POLICY_CALLER = "MobileUseVirtualDisplay";

    private final Mode mode;
    private final String commandId;
    private final String appInstance;
    private final int appUid;
    private final Exiter exiter;
    private final Handler main;
    private final ExecutorService work = Executors.newSingleThreadExecutor(
            task -> new Thread(task, "display-helper-work"));
    private final AtomicBoolean started = new AtomicBoolean();
    private final AtomicBoolean closed = new AtomicBoolean();
    private final AtomicBoolean exitRequested = new AtomicBoolean();
    private final AtomicBoolean deadlineStarted = new AtomicBoolean();
    private final AtomicBoolean releaseStarted = new AtomicBoolean();
    private final AtomicReference<Surface> createSurface = new AtomicReference<>();
    private volatile IBinder events;
    private volatile IBinder owner;
    private volatile int ownedDisplayId = -1;

    private final Runnable deadline = this::requestExit;
    private final IBinder.DeathRecipient ownerDied = this::requestExit;

    // This node belongs to the helper process and is also the system display death token.
    private final Binder displayToken = new Binder() {
        @Override protected boolean onTransact(int code, Parcel data, Parcel reply, int flags)
                throws RemoteException {
            if (code == INTERFACE_TRANSACTION) {
                if (reply != null) reply.writeString(DISPLAY_CALLBACK);
                return true;
            }
            if (code >= 1 && code <= 3) {
                data.enforceInterface(DISPLAY_CALLBACK);
                if (code == 3) {
                    notifyStopped();
                    main.post(DisplayHelperCore.this::requestExit);
                }
                return true;
            }
            return super.onTransact(code, data, reply, flags);
        }
    };

    private final Binder endpoint = new Binder() {
        @Override protected boolean onTransact(int code, Parcel data, Parcel reply, int flags)
                throws RemoteException {
            if (code == INTERFACE_TRANSACTION) {
                if (reply != null) reply.writeString(RootDisplayProtocol.DESCRIPTOR);
                return true;
            }
            if (Binder.getCallingUid() != appUid) {
                throw new SecurityException("display_caller_rejected");
            }
            data.enforceInterface(RootDisplayProtocol.DESCRIPTOR);
            if (!commandId.equals(data.readString()) || !appInstance.equals(data.readString())) {
                throw new SecurityException("display_identity_rejected");
            }
            if (code == RootDisplayProtocol.CLOSE) {
                closed.set(true);
                if (mode == Mode.SHIZUKU) releaseNow();
                main.post(DisplayHelperCore.this::requestExit);
                return true;
            }
            if (code == RootDisplayProtocol.VERIFY) {
                submitVerify(data.readLong());
                return true;
            }
            if (code == RootDisplayProtocol.CREATE) {
                submitCreate(data.readLong(), data);
                return true;
            }
            return super.onTransact(code, data, reply, flags);
        }
    };

    public DisplayHelperCore(Mode mode, String commandId, String appInstanceId,
            int appUid, Exiter exiter) {
        if (mode == null || exiter == null) {
            throw new IllegalArgumentException("display_helper_arguments_rejected");
        }
        UUID.fromString(commandId);
        UUID.fromString(appInstanceId);
        if (appUid < 10000) {
            throw new IllegalArgumentException("display_app_uid_rejected");
        }
        this.mode = mode;
        this.commandId = commandId;
        this.appInstance = appInstanceId;
        this.appUid = appUid;
        this.exiter = exiter;
        this.main = createHandler();
    }

    private static Handler createHandler() {
        Looper looper = Looper.getMainLooper();
        if (looper == null) {
            HandlerThread thread = new HandlerThread("display-helper-main");
            thread.start();
            looper = thread.getLooper();
        }
        return new Handler(looper);
    }

    public IBinder endpoint() {
        return endpoint;
    }

    /** Root starts this immediately; Shizuku starts it when the first CREATE arrives. */
    public void startDeadline() {
        if (deadlineStarted.compareAndSet(false, true)) {
            main.postDelayed(deadline, RootDisplayProtocol.DEADLINE_MS);
        }
    }

    /** Idempotent process exit request. */
    public void requestExit() {
        if (!exitRequested.compareAndSet(false, true)) {
            return;
        }
        closed.set(true);
        work.shutdownNow();
        exiter.exit();
    }

    /** Idempotent explicit release for a display this helper created. */
    public void releaseNow() {
        if (ownedDisplayId <= 0 || !releaseStarted.compareAndSet(false, true)) {
            return;
        }
        long identity = Binder.clearCallingIdentity();
        Parcel request = Parcel.obtain();
        Parcel response = Parcel.obtain();
        try {
            IBinder displayService = service("display");
            Class<?> displayStub = Class.forName("android.hardware.display.IDisplayManager$Stub");
            Field release = displayStub.getDeclaredField("TRANSACTION_releaseVirtualDisplay");
            release.setAccessible(true);
            request.writeInterfaceToken(DISPLAY_MANAGER);
            request.writeStrongBinder(displayToken);
            if (displayService.transact(release.getInt(null), request, response, 0)) {
                response.readException();
            }
        } catch (ReflectiveOperationException | RemoteException | RuntimeException ignored) {
            // Fixed-code policy: an explicit release failure never blocks process exit.
        } finally {
            request.recycle();
            response.recycle();
            Binder.restoreCallingIdentity(identity);
        }
    }

    private void submitCreate(long request, Parcel data) {
        if (closed.get() || !started.compareAndSet(false, true)) {
            sendCreateResult(request, RootDisplayProtocol.RESULT_CANCELLED, -1, -1);
            return;
        }
        if (mode == Mode.SHIZUKU) {
            startDeadline();
        }
        IBinder lifetime = data.readStrongBinder();
        IBinder observer = data.readStrongBinder();
        Surface surface = data.readTypedObject(Surface.CREATOR);
        int width = data.readInt();
        int height = data.readInt();
        int density = data.readInt();
        String displayName = data.readString();
        String ownerPackage = data.readString();
        int imeMode = data.readInt();
        if (lifetime == null || observer == null || surface == null || !surface.isValid()
                || width <= 0 || height <= 0 || density <= 0
                || !validIdentity(displayName) || !validIdentity(ownerPackage)
                || (imeMode != RootDisplayProtocol.IME_MODE_REQUIRE_HIDE
                        && imeMode != RootDisplayProtocol.IME_MODE_ALLOW_DEGRADE)) {
            if (surface != null) surface.release();
            sendCreateResult(request, RootDisplayProtocol.RESULT_CREATE_FAILED, -1, -1);
            main.post(this::requestExit);
            return;
        }
        owner = lifetime;
        events = observer;
        try {
            lifetime.linkToDeath(ownerDied, 0);
        } catch (RemoteException dead) {
            surface.release();
            main.post(this::requestExit);
            return;
        }
        if (!createSurface.compareAndSet(null, surface)) {
            surface.release();
            sendCreateResult(request, RootDisplayProtocol.RESULT_CANCELLED, -1, -1);
            main.post(this::requestExit);
            return;
        }
        try {
            work.execute(() -> runCreate(request, width, height, density,
                    displayName, ownerPackage, imeMode));
        } catch (RejectedExecutionException rejected) {
            sendCreateResult(request, RootDisplayProtocol.RESULT_CANCELLED, -1, -1);
            main.post(this::requestExit);
        }
    }

    private void submitVerify(long request) {
        try {
            work.execute(() -> runVerify(request));
        } catch (RejectedExecutionException rejected) {
            sendVerifyResult(request, RootDisplayProtocol.RESULT_VERIFY_UNAVAILABLE, -1);
        }
    }

    private void runCreate(long request, int width, int height, int density,
            String displayName, String ownerPackage, int imeMode) {
        int status = RootDisplayProtocol.RESULT_CREATE_FAILED;
        int display = -1;
        int policy = -1;
        int rotationPolicy = RootDisplayProtocol.ROTATION_POLICY_DEGRADED;
        long identity = Binder.clearCallingIdentity();
        try {
            sendCapability();
            IBinder currentOwner = owner;
            if (closed.get() || currentOwner == null || !currentOwner.isBinderAlive()) {
                status = RootDisplayProtocol.RESULT_CANCELLED;
            } else {
                Created created = createDisplay(width, height, density,
                        displayName, ownerPackage, imeMode);
                display = created.displayId;
                policy = created.policy;
                rotationPolicy = created.rotationPolicy;
                if (closed.get() || !currentOwner.isBinderAlive()) {
                    status = RootDisplayProtocol.RESULT_CANCELLED;
                } else {
                    main.removeCallbacks(deadline);
                    status = RootDisplayProtocol.RESULT_OK;
                }
            }
        } catch (IllegalStateException failure) {
            if ("display_owner_unavailable".equals(failure.getMessage())) {
                status = RootDisplayProtocol.RESULT_HELPER_UNAVAILABLE;
            } else if ("display_ime_hide_unconfirmed".equals(failure.getMessage())) {
                status = RootDisplayProtocol.RESULT_IME_HIDE_UNCONFIRMED;
            }
        } catch (RemoteException failure) {
            status = RootDisplayProtocol.RESULT_CREATE_FAILED;
        } catch (ReflectiveOperationException | RuntimeException failure) {
            status = RootDisplayProtocol.RESULT_CREATE_FAILED;
        } finally {
            Binder.restoreCallingIdentity(identity);
        }
        boolean delivered = sendCreateResult(request, status,
                status == RootDisplayProtocol.RESULT_OK ? display : -1,
                status == RootDisplayProtocol.RESULT_OK ? policy : -1,
                status == RootDisplayProtocol.RESULT_OK
                        ? rotationPolicy : RootDisplayProtocol.ROTATION_POLICY_DEGRADED);
        if (status != RootDisplayProtocol.RESULT_OK || !delivered) {
            main.post(this::requestExit);
        }
    }

    private void runVerify(long request) {
        int status;
        int policy = -1;
        long identity = Binder.clearCallingIdentity();
        try {
            if (closed.get() || ownedDisplayId <= 0) {
                status = RootDisplayProtocol.RESULT_VERIFY_UNAVAILABLE;
            } else {
                policy = imePolicy(ownedDisplayId);
                status = RootDisplayProtocol.RESULT_OK;
            }
        } catch (ReflectiveOperationException | RuntimeException failure) {
            status = RootDisplayProtocol.RESULT_VERIFY_UNAVAILABLE;
        } finally {
            Binder.restoreCallingIdentity(identity);
        }
        sendVerifyResult(request, status, policy);
    }

    private static boolean validIdentity(String value) {
        if (value == null || value.isEmpty() || value.length() > MAX_IDENTITY_LENGTH) {
            return false;
        }
        for (int i = 0; i < value.length(); i++) {
            char character = value.charAt(i);
            boolean allowed = (character >= 'A' && character <= 'Z')
                    || (character >= 'a' && character <= 'z')
                    || (character >= '0' && character <= '9')
                    || character == '.' || character == '_' || character == ':'
                    || character == '-';
            if (!allowed) {
                return false;
            }
        }
        return true;
    }

    private static IBinder service(String name) throws ReflectiveOperationException {
        return (IBinder) Class.forName("android.os.ServiceManager")
                .getMethod("getService", String.class).invoke(null, name);
    }

    private void sendCapability() {
        IBinder observer = events;
        if (observer == null) throw new IllegalStateException("display_owner_unavailable");
        long identity = Binder.clearCallingIdentity();
        Parcel cap = Parcel.obtain();
        Parcel ack = Parcel.obtain();
        try {
            IBinder displayService = service("display");
            Class<?> displayStub = Class.forName("android.hardware.display.IDisplayManager$Stub");
            Field release = displayStub.getDeclaredField("TRANSACTION_releaseVirtualDisplay");
            release.setAccessible(true);
            cap.writeInterfaceToken(RootDisplayProtocol.EVENTS);
            cap.writeString(commandId);
            cap.writeString(appInstance);
            cap.writeStrongBinder(displayService);
            cap.writeStrongBinder(displayToken);
            cap.writeInt(release.getInt(null));
            if (!observer.transact(RootDisplayProtocol.CAPABILITY, cap, ack, 0)) {
                throw new IllegalStateException("display_owner_unavailable");
            }
            ack.readException();
        } catch (RemoteException | ReflectiveOperationException | RuntimeException failure) {
            throw new IllegalStateException("display_owner_unavailable");
        } finally {
            cap.recycle();
            ack.recycle();
            Binder.restoreCallingIdentity(identity);
        }
    }

    private Created createDisplay(int width, int height, int density,
            String displayName, String ownerPackage, int imeMode)
            throws ReflectiveOperationException, RemoteException {
        IBinder displayService = service("display");
        Class<?> displayStub = Class.forName("android.hardware.display.IDisplayManager$Stub");
        Class<?> displayApi = Class.forName("android.hardware.display.IDisplayManager");
        Object dm = displayStub.getMethod("asInterface", IBinder.class).invoke(null, displayService);
        Class<?> callbackType = Class.forName("android.hardware.display.IVirtualDisplayCallback");
        Object callback = Class.forName("android.hardware.display.IVirtualDisplayCallback$Stub")
                .getMethod("asInterface", IBinder.class).invoke(null, displayToken);
        Surface heldSurface = createSurface.get();
        if (heldSurface == null || !heldSurface.isValid()) {
            throw new IllegalStateException("display_create_failed");
        }
        VirtualDisplayConfig config = new VirtualDisplayConfig.Builder(
                displayName, width, height, density)
                .setFlags(DISPLAY_FLAGS)
                // PUBLIC | OWN_CONTENT_ONLY | DESTROY_CONTENT_ON_REMOVAL | TRUSTED (API 36).
                .setSurface(heldSurface).build();
        Method create = displayApi.getMethod("createVirtualDisplay", VirtualDisplayConfig.class,
                callbackType, Class.forName("android.media.projection.IMediaProjection"), String.class);
        int id = (Integer) create.invoke(dm, config, callback, null, ownerPackage);
        if (id <= 0) {
            throw new IllegalStateException("display_create_failed");
        }
        ownedDisplayId = id;
        int policy = applyImePolicy(id, imeMode);
        int rotationPolicy = applyRotationPolicy(id);
        if (closed.get()) {
            throw new IllegalStateException("display_create_failed");
        }
        return new Created(id, policy, rotationPolicy);
    }

    private static int applyImePolicy(int id, int imeMode) throws ReflectiveOperationException {
        Object wm = Class.forName("android.view.IWindowManager$Stub")
                .getMethod("asInterface", IBinder.class).invoke(null, service("window"));
        Class<?> windowApi = Class.forName("android.view.IWindowManager");
        Method set = windowApi.getMethod("setDisplayImePolicy", int.class, int.class);
        Method get = windowApi.getMethod("getDisplayImePolicy", int.class);
        if (imeMode == RootDisplayProtocol.IME_MODE_REQUIRE_HIDE) {
            set.invoke(wm, id, RootDisplayProtocol.IME_HIDE);
            int policy = (Integer) get.invoke(wm, id);
            if (policy != RootDisplayProtocol.IME_HIDE) {
                throw new IllegalStateException("display_ime_hide_unconfirmed");
            }
            return RootDisplayProtocol.IME_HIDE;
        }
        try {
            set.invoke(wm, id, RootDisplayProtocol.IME_HIDE);
        } catch (ReflectiveOperationException | RuntimeException denied) {
            return RootDisplayProtocol.IME_DEFAULT;
        }
        try {
            int policy = (Integer) get.invoke(wm, id);
            return policy == RootDisplayProtocol.IME_HIDE
                    ? RootDisplayProtocol.IME_HIDE : RootDisplayProtocol.IME_DEFAULT;
        } catch (ReflectiveOperationException | RuntimeException unknown) {
            return RootDisplayProtocol.IME_UNKNOWN;
        }
    }

    private static int imePolicy(int id) throws ReflectiveOperationException {
        Object wm = Class.forName("android.view.IWindowManager$Stub")
                .getMethod("asInterface", IBinder.class).invoke(null, service("window"));
        return (Integer) Class.forName("android.view.IWindowManager")
                .getMethod("getDisplayImePolicy", int.class).invoke(wm, id);
    }

    private static int applyRotationPolicy(int id) {
        if (!RootDisplayProtocol.rotationPolicyTarget(id)) {
            return RootDisplayProtocol.ROTATION_POLICY_DEGRADED;
        }
        try {
            Object wm = Class.forName("android.view.IWindowManager$Stub")
                    .getMethod("asInterface", IBinder.class).invoke(null, service("window"));
            Class<?> windowApi = Class.forName("android.view.IWindowManager");
            windowApi.getMethod("setFixedToUserRotation", int.class, int.class)
                    .invoke(wm, id, FIXED_TO_USER_ROTATION_DISABLED);
            try {
                windowApi.getMethod("freezeDisplayRotation", int.class, int.class, String.class)
                        .invoke(wm, id, USER_ROTATION_LOCKED, ROTATION_POLICY_CALLER);
            } catch (NoSuchMethodException legacy) {
                windowApi.getMethod("freezeDisplayRotation", int.class, int.class)
                        .invoke(wm, id, USER_ROTATION_LOCKED);
            }
            return RootDisplayProtocol.ROTATION_POLICY_APPLIED;
        } catch (ReflectiveOperationException | RuntimeException degraded) {
            return RootDisplayProtocol.ROTATION_POLICY_DEGRADED;
        }
    }

    private boolean sendCreateResult(long request, int status, int display, int policy) {
        return sendCreateResult(request, status, display, policy,
                RootDisplayProtocol.ROTATION_POLICY_DEGRADED);
    }

    private boolean sendCreateResult(long request, int status, int display, int policy,
            int rotationPolicy) {
        Parcel data = Parcel.obtain();
        try {
            data.writeInterfaceToken(RootDisplayProtocol.EVENTS);
            data.writeString(commandId);
            data.writeString(appInstance);
            data.writeLong(request);
            data.writeInt(status);
            data.writeInt(display);
            data.writeInt(policy);
            data.writeInt(rotationPolicy);
            return sendEvent(RootDisplayProtocol.CREATE_RESULT, data);
        } finally {
            data.recycle();
        }
    }

    private void sendVerifyResult(long request, int status, int policy) {
        Parcel data = Parcel.obtain();
        try {
            data.writeInterfaceToken(RootDisplayProtocol.EVENTS);
            data.writeString(commandId);
            data.writeString(appInstance);
            data.writeLong(request);
            data.writeInt(status);
            data.writeInt(policy);
            sendEvent(RootDisplayProtocol.VERIFY_RESULT, data);
        } finally {
            data.recycle();
        }
    }

    private boolean sendEvent(int code, Parcel data) {
        IBinder observer = events;
        if (observer == null) return false;
        long identity = Binder.clearCallingIdentity();
        try {
            return observer.transact(code, data, null, IBinder.FLAG_ONEWAY);
        } catch (RemoteException dead) {
            return false;
        } finally {
            Binder.restoreCallingIdentity(identity);
        }
    }

    private void notifyStopped() {
        IBinder observer = events;
        if (observer == null) return;
        Parcel data = Parcel.obtain();
        try {
            data.writeInterfaceToken(RootDisplayProtocol.EVENTS);
            data.writeString(commandId);
            data.writeString(appInstance);
            sendEvent(RootDisplayProtocol.STOPPED, data);
        } finally {
            data.recycle();
        }
    }

    private static final class Created {
        final int displayId;
        final int policy;
        final int rotationPolicy;

        Created(int id, int imePolicy, int displayRotationPolicy) {
            displayId = id;
            policy = imePolicy;
            rotationPolicy = displayRotationPolicy;
        }
    }
}
