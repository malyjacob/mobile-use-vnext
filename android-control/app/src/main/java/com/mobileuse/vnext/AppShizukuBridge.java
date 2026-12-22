package com.mobileuse.vnext;

import android.net.Credentials;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.ParcelFileDescriptor;
import android.os.SystemClock;

import com.mobileuse.vnext.shizuku.ShizukuGestureRequest;
import com.mobileuse.vnext.shizuku.ShizukuServiceRules;
import com.mobileuse.vnext.shizuku.VisualDeadline;
import com.mobileuse.vnext.shizuku.VisualFd;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.FileDescriptor;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;

/**
 * Authenticated AF_UNIX bridge to the Go device service.
 *
 * <p>The App is always the client: Go owns the listening filesystem socket and
 * issues one `call <request_id>` invitation per primitive on the authenticated
 * control connection. Each invitation gets a fresh data connection carrying
 * `MU04D <token> <generation> <request_id>`, a bounded request JSON frame and,
 * for `push_u2`, the declared raw bytes. The reply is a JSON frame, the declared
 * stdout/stderr bytes and a four-byte zero proof.
 *
 * <p>Both directions check the peer UID against this app UID and compare the
 * bridge token in constant time. A generation that is closed by the control
 * connection, a permission denial or a teardown never executes work or writes a
 * late reply into the new generation.
 */
final class AppShizukuBridge implements Runnable {

    private static final String CONTROL_HELLO = "MU04C ";
    private static final String DATA_HELLO = "MU04D ";
    private static final String INVITATION = "call ";
    private static final int HANDSHAKE_TIMEOUT_MS = 10000;
    private static final int DATA_READ_TIMEOUT_MS = 10000;
    private static final long RECONNECT_DELAY_MS = 500L;
    // Shared across reconnects. A stuck visual RPC cannot occupy the ordinary executor.
    private static final ThreadPoolExecutor VISUAL = VisualDeadline.worker("mu04-visual");

    /**
     * The single managed gesture holds the only cancel write end. Closing it
     * makes the user service's reader observe EOF before the next event.
     */
    private static final Object GESTURE_PIPE_LOCK = new Object();
    private static ParcelFileDescriptor activeGestureWrite;
    // STOP and gesture admission serialize their authority snapshot and cancel
    // pipe registration on this lock, so an admitted gesture cannot slip in
    // between a local STOP's generation rotation and its pipe closure.
    private static final Object AUTHORITY_LOCK = new Object();

    static Object authorityLock() {
        return AUTHORITY_LOCK;
    }
    private static AppShizukuBridge activeGestureOwner;

    private final String socketPath;
    private final String bridgeToken;
    private final ShizukuUserServiceSession session;
    private final int expectedUid;
    private final SelfDeployLog log;
    private final Runnable permissionDenied;
    private final SelfDeployShizuku.DisplayPreparation displayPreparation;
    private final DisplayPreparedListener displayPrepared;
    private final PreviewInputWakeListener previewInputWake;

    /**
     * Receives one preparation notification only after the ok reply was
     * flushed to the Go peer. It runs on the preparation thread.
     */
    interface DisplayPreparedListener {
        void onDisplayPrepared(String createCommandId, long preparationEpoch);
    }

    /**
     * Receives non-blocking wake notifications around virtual-display input
     * dispatch on the bridge call thread. Does not carry coordinates or text.
     */
    interface PreviewInputWakeListener {
        void onPreviewInputWake(String createCommandId, boolean postDispatch);
    }

    private final Object stateLock = new Object();
    private final Set<LocalSocket> activeSockets =
            Collections.synchronizedSet(new HashSet<LocalSocket>());
    private final Thread thread = new Thread(this, "shizuku-bridge");
    private final ExecutorService calls;

    private volatile boolean closing;
    private volatile boolean linkUp;
    private volatile boolean callActive;
    private volatile long generation = -1L;
    private volatile LocalSocket controlSocket;

    AppShizukuBridge(String socketPath, String bridgeToken, ShizukuUserServiceSession session,
            int expectedUid, SelfDeployLog log, Runnable permissionDenied,
            SelfDeployShizuku.DisplayPreparation displayPreparation,
            DisplayPreparedListener displayPrepared,
            PreviewInputWakeListener previewInputWake) {
        this.socketPath = socketPath;
        this.bridgeToken = bridgeToken;
        this.session = session;
        this.expectedUid = expectedUid;
        this.log = log;
        this.permissionDenied = permissionDenied;
        this.displayPreparation = displayPreparation;
        this.displayPrepared = displayPrepared;
        this.previewInputWake = previewInputWake;
        this.thread.setDaemon(true);
        this.calls = new ThreadPoolExecutor(1, 1, 0L, TimeUnit.MILLISECONDS,
                new ArrayBlockingQueue<Runnable>(1), new ThreadFactory() {
                    @Override
                    public Thread newThread(Runnable task) {
                        Thread worker = new Thread(task, "shizuku-bridge-call");
                        worker.setDaemon(true);
                        return worker;
                    }
                });
    }

    void start() {
        thread.start();
    }

    boolean isRunning() {
        return thread.isAlive() && !closing;
    }

    boolean isRunningForUid(int uid) {
        return expectedUid == uid && isRunning();
    }

    boolean isLinked() {
        return linkUp && !closing;
    }

    /** True while one primitive is executing; the wrapper-exit watch stays out of it. */
    boolean isCallActive() {
        return callActive;
    }

    @Override
    public void run() {
        int boundUid = session.boundUid();
        if (!ShizukuServiceRules.isTrustedUid(boundUid)) {
            log.record("untrusted_uid");
            close();
            return;
        }
        if (boundUid != expectedUid) {
            closeForUidChange();
            return;
        }
        int attempts = 0;
        while (matchesExpectedUid()) {
            LocalSocket socket = null;
            long linkGeneration = -1L;
            try {
                socket = connect();
                linkGeneration = handshake(socket);
                synchronized (stateLock) {
                    if (closing) {
                        break;
                    }
                    controlSocket = socket;
                    generation = linkGeneration;
                    linkUp = true;
                }
                log.record("bridge_ready", linkGeneration, null);
                readInvitations(socket, linkGeneration);
            } catch (Throwable error) {
                attempts++;
                if (linkGeneration >= 0L || attempts % 20 == 1) {
                    log.record("bridge_link_lost", linkGeneration, null);
                }
            } finally {
                synchronized (stateLock) {
                    linkUp = false;
                    if (controlSocket == socket) {
                        controlSocket = null;
                    }
                }
                closeQuietly(socket);
                abortActive();
            }
            if (!closing) {
                sleepQuietly(RECONNECT_DELAY_MS);
            }
        }
        calls.shutdownNow();
    }

    /** Closes this generation and every in-flight primitive; safe to call repeatedly. */
    void close() {
        synchronized (stateLock) {
            if (closing) {
                return;
            }
            closing = true;
            linkUp = false;
        }
        LocalSocket current = controlSocket;
        controlSocket = null;
        closeQuietly(current);
        abortActive();
        calls.shutdownNow();
        thread.interrupt();
    }

    private boolean matchesExpectedUid() {
        if (closing) {
            return false;
        }
        int boundUid = session.boundUid();
        int serverUid = session.serverUid();
        if (boundUid != expectedUid || (serverUid >= 0 && serverUid != expectedUid)) {
            closeForUidChange();
            return false;
        }
        return !closing;
    }

    private void closeForUidChange() {
        close();
        log.record("uid_changed");
    }

    private void readInvitations(LocalSocket socket, long linkGeneration) throws IOException {
        InputStream input = socket.getInputStream();
        while (!closing && linkUp) {
            String line = BridgeFrames.readLine(input, BridgeFrames.MAX_HANDSHAKE_BYTES);
            if (line == null) {
                return;
            }
            if (!line.startsWith(INVITATION)) {
                throw new IOException("invite_invalid");
            }
            long requestId = BridgeFrames.parseDecimal(line.substring(INVITATION.length()));
            final long invited = requestId;
            final long inviteGeneration = linkGeneration;
            final long invitedAt = SystemClock.elapsedRealtime();
            try {
                calls.execute(new Runnable() {
                    @Override
                    public void run() {
                        handleCall(inviteGeneration, invited, invitedAt);
                    }
                });
            } catch (RejectedExecutionException busy) {
                log.record("bridge_busy", requestId, null);
                throw new IOException("call_queue_full");
            }
        }
    }

    private void handleCall(long linkGeneration, long requestId, long invitedAt) {
        if (closing) {
            return;
        }
        callActive = true;
        LocalSocket data = null;
        try {
            if (!linkUp || generation != linkGeneration) {
                return;
            }
            data = connect();
            data.setSoTimeout(DATA_READ_TIMEOUT_MS);
            activeSockets.add(data);

            OutputStream output = data.getOutputStream();
            InputStream input = data.getInputStream();
            output.write((DATA_HELLO + bridgeToken + " " + linkGeneration + " " + requestId + "\n")
                    .getBytes(BridgeFrames.UTF_8));
            output.flush();
            if (!linkUp || closing) {
                return;
            }

            JSONObject request = BridgeFrames.readJsonFrame(input);
            String kind = request.optString("kind", "");
            int timeoutMs = request.optInt("timeout_ms", 0);
            long requestGeneration = request.optLong("generation", -1L);
            long echoedRequestId = request.optLong("request_id", -1L);
            if (requestGeneration != linkGeneration || echoedRequestId != requestId) {
                log.record("bridge_stale", requestId, null);
                return;
            }
            if (!isKnownKind(kind)) {
                writeReply(output, rejection("unknown"), linkGeneration, requestId);
                return;
            }
            if (!ShizukuBridgeRules.validTimeout(kind, timeoutMs)) {
                writeReply(output, rejection("unknown"), linkGeneration, requestId);
                return;
            }

            String command = request.optString("command", "");
            String sfid = request.optString("sfid", "");
            String bearer = request.optString("bearer", "");
            String createCommand = request.optString("create_command", "");
            String appInstance = request.optString("app_instance", "");
            int size = request.optInt("size", -1);
            boolean probe = request.has("visual_until");
            if ("visual_sample".equals(kind) || probe) {
                long until = request.optLong("visual_until", 0);
                if (request.length() != (probe ? 11 : 10)
                        || (probe && (!integerId(request.opt("visual_until"))
                                || !ShizukuBridgeRules.visualProbe(kind, command, timeoutMs, until)
                                || !sfid.isEmpty() || !bearer.isEmpty()
                                || !ShizukuServiceRules.isUuid(appInstance)
                                || (!createCommand.isEmpty() && !ShizukuServiceRules.isUuid(createCommand)))) || !(request.opt("timeout_ms") instanceof Integer)
                        || !integerId(request.opt("generation")) || !integerId(request.opt("request_id"))
                        || !(request.opt("size") instanceof Integer)
                        || !(request.opt("command") instanceof String)
                        || !(request.opt("sfid") instanceof String)
                        || !(request.opt("bearer") instanceof String)
                        || !(request.opt("create_command") instanceof String)
                        || !(request.opt("app_instance") instanceof String)
                        || !validParameters(kind, command, sfid, bearer, size,
                                createCommand, appInstance)) {
                    writeReply(output, rejection("unknown"), linkGeneration, requestId);
                    return;
                }
                handleVisual(data.getFileDescriptor(), linkGeneration, requestId, invitedAt,
                        timeoutMs, probe ? null : VisualSample.parse(command), sfid, appInstance,
                        createCommand, probe ? command : null, until);
                return;
            }
            if (!validParameters(kind, command, sfid, bearer, size,
                    createCommand, appInstance)) {
                // A malformed gesture never reached the user service, so it is
                // a proven zero dispatch rather than an unknown outcome.
                writeReply(output, rejection("gesture".equals(kind) ? "rejected" : "unknown"),
                        linkGeneration, requestId);
                return;
            }
            ShizukuGestureRequest gestureRequest = null;
            if ("gesture".equals(kind)) {
                gestureRequest = ShizukuGestureRequest.parse(command);
                if (gestureRequest == null
                        || (!appInstance.isEmpty()
                                && !appInstance.equals(gestureRequest.appInstance))
                        || (!createCommand.isEmpty()
                                && !createCommand.equals(gestureRequest.displayGeneration))) {
                    writeReply(output, rejection("rejected"), linkGeneration, requestId);
                    log.record("gesture_request_rejected", requestId, null);
                    return;
                }
            }
            byte[] upload = BridgeFrames.EMPTY;
            if (ShizukuBridgeRules.hasUploadPayload(kind, size)) {
                upload = BridgeFrames.readExact(input, size);
            }

            if (!linkUp || closing || generation != linkGeneration) {
                return;
            }
            if ("prepare_display".equals(kind)) {
                // Hand the consumed data connection to a dedicated preparation
                // thread so the single command executor is never held for the
                // eight-second bind window.
                final LocalSocket preparedData = data;
                data = null;
                startPrepareDisplay(preparedData, linkGeneration, requestId,
                        createCommand, appInstance, timeoutMs);
                return;
            }
            String guardCreate = "";
            if ("command".equals(kind) || "screenshot".equals(kind)
                    || "gesture".equals(kind)) {
                // A gesture carries its own App instance and virtual display
                // generation; the request layer binds exactly like a command
                // or screenshot, and the positive display ID also passes the
                // execution-side attempt gate.
                String guardInstance = gestureRequest == null
                        ? appInstance : gestureRequest.appInstance;
                guardCreate = gestureRequest == null
                        ? createCommand : ("virtual".equals(gestureRequest.mode)
                                ? gestureRequest.displayGeneration : "");
                if (!guardCreate.isEmpty()) {
                    DisplayInputGuard guard = SelfDeployShizuku.currentInputGuard();
                    if (guard == null || !guard.acceptsDisplayRequest(guardInstance, guardCreate)) {
                        writeReply(output, rejection("rejected"), linkGeneration, requestId);
                        log.record("display_request_rejected", requestId, null);
                        return;
                    }
                }
                if (gestureRequest != null && gestureRequest.displayId > 0) {
                    DisplayInputGuard guard = SelfDeployShizuku.currentInputGuard();
                    if (guard == null || !guard.acceptsDisplayInput(gestureRequest.displayId)) {
                        writeReply(output, rejection("rejected"), linkGeneration, requestId);
                        log.record("display_request_rejected", requestId, null);
                        return;
                    }
                }
            }
            if (!matchesExpectedUid() || !linkUp || generation != linkGeneration) {
                return;
            }
            GesturePipe gesturePipe = null;
            if (gestureRequest != null) {
                // Allocate descriptors before taking the authority lock: the
                // critical section stays in-memory only. A rejected candidate
                // is closed after the lock is released.
                GesturePipe candidate;
                try {
                    candidate = createGesturePipe();
                } catch (IOException error) {
                    writeReply(output, rejection("rejected"), linkGeneration, requestId);
                    log.record("gesture_cancel_pipe_failed", requestId, null);
                    return;
                }
                // Re-check the App snapshot and register the cancel pipe in
                // one critical section. A local STOP either wins before this
                // block (authority rejects) or closes the registered pipe; it
                // can no longer land in between.
                boolean admitted;
                ParcelFileDescriptor superseded;
                synchronized (AUTHORITY_LOCK) {
                    DisplayInputGuard authority = SelfDeployShizuku.currentInputGuard();
                    admitted = authority != null && authority.acceptsGestureAuthority(
                            gestureRequest.appInstance, gestureRequest.mode,
                            gestureRequest.displayGeneration, gestureRequest.inputGeneration);
                    superseded = admitted ? registerGesturePipe(candidate) : null;
                }
                if (!admitted) {
                    closeGesturePipe(candidate);
                    writeReply(output, rejection("rejected"), linkGeneration, requestId);
                    log.record("gesture_authority_rejected", requestId, null);
                    return;
                }
                closePfd(superseded);
                gesturePipe = candidate;
            }
            try {
                if (gesturePipe != null) {
                    startGestureDataMonitor(data, gesturePipe);
                }
                boolean wakePreview = previewInputWake != null && !guardCreate.isEmpty()
                        && ("gesture".equals(kind)
                                || ("command".equals(kind) && command.startsWith("input -d ")));
                if (wakePreview) {
                    previewInputWake.onPreviewInputWake(guardCreate, false);
                }
                ShizukuPrimitive.Result result = ShizukuPrimitive.execute(session, kind, timeoutMs,
                        expectedUid, command, sfid, bearer, upload,
                        SelfDeployShizuku.currentInputGuard(),
                        gesturePipe == null ? null : gesturePipe.read);
                if (result.uid >= 0 && result.uid != expectedUid) {
                    closeForUidChange();
                    return;
                }
                if (!linkUp || closing || generation != linkGeneration) {
                    log.record("bridge_reply_dropped", requestId, result.status);
                    return;
                }
                writeReply(output, result, linkGeneration, requestId);
                if (wakePreview) {
                    previewInputWake.onPreviewInputWake(guardCreate, true);
                }
                log.record("bridge_reply", requestId, result.status);
                if (result.permissionLost) {
                    permissionDenied.run();
                }
            } finally {
                closeGesturePipe(gesturePipe);
            }
        } catch (Throwable error) {
            log.record("bridge_call_failed", requestId, null);
        } finally {
            activeSockets.remove(data);
            closeQuietly(data);
            callActive = false;
        }
    }

    /**
     * Runs one display preparation on its own thread. The data connection is
     * already consumed and owned by this thread; the single command executor
     * returns immediately and wrapper-exit monitoring never sees this as a
     * primitive call.
     */
    private void startPrepareDisplay(final LocalSocket data, final long linkGeneration,
            final long requestId, final String createCommand, final String appInstance,
            final int timeoutMs) {
        Thread thread = new Thread(new Runnable() {
            @Override
            public void run() {
                boolean keepPrepared = false;
                int uid = -1;
                try {
                    if (!linkUp || generation != linkGeneration || !matchesExpectedUid()) {
                        return;
                    }
                    if (displayPreparation != null) {
                        uid = displayPreparation.prepareDisplay(createCommand, appInstance, timeoutMs,
                                expectedUid);
                        if (uid != expectedUid) {
                            displayPreparation.discardPreparedDisplay(createCommand);
                            if (uid >= 0) {
                                log.record("display_uid_rejected", requestId, null);
                            }
                        }
                    }
                    if ((uid == expectedUid && !matchesExpectedUid())
                            || !linkUp || closing || generation != linkGeneration) {
                        log.record("bridge_reply_dropped", requestId, null);
                        return;
                    }
                    OutputStream output = data.getOutputStream();
                    ShizukuPrimitive.Result result = uid == expectedUid
                            ? displayPrepared(uid) : rejection("rejected");
                    writeReply(output, result, linkGeneration, requestId);
                    keepPrepared = uid == expectedUid;
                    log.record("display_prepare_reply", requestId, result.status);
                    if (keepPrepared && displayPrepared != null && displayPreparation != null) {
                        // The ok reply is already flushed; only now may the
                        // control service wake a sync. A discarded or raced
                        // preparation reports no live epoch and is ignored.
                        long preparationEpoch =
                                displayPreparation.preparedDisplayEpoch(createCommand);
                        if (preparationEpoch >= 0L) {
                            displayPrepared.onDisplayPrepared(
                                    createCommand, preparationEpoch);
                        }
                    }
                } catch (Throwable error) {
                    log.record("display_prepare_failed", requestId, null);
                } finally {
                    if (uid == expectedUid && !keepPrepared) {
                        displayPreparation.discardPreparedDisplay(createCommand);
                    }
                    activeSockets.remove(data);
                    closeQuietly(data);
                }
            }
        }, "shizuku-display-prepare");
        thread.setDaemon(true);
        thread.start();
    }

    private static ShizukuPrimitive.Result displayPrepared(int uid) {
        ShizukuPrimitive.Result result = new ShizukuPrimitive.Result();
        result.status = "ok";
        result.uid = uid;
        return result;
    }

    private static boolean validParameters(String kind, String command, String sfid,
            String bearer, int size, String createCommand, String appInstance) {
        return ShizukuBridgeRules.validParameters(
                kind, command, sfid, bearer, size, createCommand, appInstance);
    }

    private static boolean isKnownKind(String kind) {
        return ShizukuBridgeRules.isKnownKind(kind);
    }

    private void handleVisual(FileDescriptor fd, long linkGeneration, long requestId, long invitedAt,
            int timeoutMs, VisualSample sample, String sfid, String instance, String create,
            String probeCommand, long probeUntil)
            throws Exception {
        try (VisualDeadline deadline = new VisualDeadline(SystemClock::elapsedRealtime,
                () -> !closing && linkUp && generation == linkGeneration && VisualFd.peerOpen(fd, true),
                sample == null ? probeUntil : sample.until, invitedAt, timeoutMs)) {
            ShizukuPrimitive.Result result = deadline.call(VISUAL, () ->
                    ShizukuPrimitive.visual(session, expectedUid, sample, sfid, instance, create,
                            probeCommand, deadline));
            if (!deadline.live()) return;
            if (result == null) result = rejection("unknown");
            if (result.uid >= 0 && result.uid != expectedUid) {
                closeForUidChange();
                return;
            }
            try {
                // LocalSocket.flush can wait on a peer that stopped draining. Keep the entire
                // reply, including the zero proof, on the same deadline as the sample.
                ByteArrayOutputStream bytes = new ByteArrayOutputStream(result.stdout.length + 256);
                writeReply(bytes, result, linkGeneration, requestId);
                VisualFd.write(fd, bytes.toByteArray(), deadline);
            } finally {
                if (result.permissionLost) permissionDenied.run();
            }
        }
    }

    private static boolean integerId(Object value) {
        return value instanceof Integer || value instanceof Long;
    }

    private static ShizukuPrimitive.Result rejection(String status) {
        ShizukuPrimitive.Result result = new ShizukuPrimitive.Result();
        result.status = status;
        return result;
    }

    private static void writeReply(OutputStream output, ShizukuPrimitive.Result result,
            long linkGeneration, long requestId) throws IOException, JSONException {
        byte[] stdout = result.stdout == null ? BridgeFrames.EMPTY : result.stdout;
        byte[] stderr = result.stderr == null ? BridgeFrames.EMPTY : result.stderr;
        int stdoutLength = payloadLength(stdout, result.stdoutLength);
        int stderrLength = payloadLength(stderr, result.stderrLength);
        int uid = ShizukuServiceRules.isTrustedUid(result.uid) ? result.uid : -1;
        String status = result.status == null ? "unknown" : result.status;
        if ("ok".equals(status) && uid < 0) {
            status = "unknown";
        }
        if (!"ok".equals(status)) {
            stdout = BridgeFrames.EMPTY;
            stderr = BridgeFrames.EMPTY;
            stdoutLength = 0;
            stderrLength = 0;
        }
        JSONObject reply = new JSONObject();
        reply.put("status", status);
        if (result.exitCode != null) {
            reply.put("exit_code", result.exitCode.intValue());
        }
        reply.put("stdout_size", stdoutLength);
        reply.put("stderr_size", stderrLength);
        if (uid >= 0) {
            reply.put("uid", uid);
        }
        if (result.exitZero != null) {
            reply.put("exit_zero", result.exitZero.intValue());
        }
        if (result.exitSeven != null) {
            reply.put("exit_seven", result.exitSeven.intValue());
        }
        reply.put("port", result.port);
        reply.put("generation", linkGeneration);
        reply.put("request_id", requestId);
        BridgeFrames.writeJsonFrame(output, reply);
        // Write exactly the collected bytes: a large screenshot buffer is
        // handed over without a toByteArray() copy or over-sized tail.
        if (stdoutLength > 0) {
            output.write(stdout, 0, stdoutLength);
        }
        if (stderrLength > 0) {
            output.write(stderr, 0, stderrLength);
        }
        BridgeFrames.writeZeroProof(output);
        output.flush();
    }

    /** Actual payload bytes; a missing declaration falls back to the array. */
    private static int payloadLength(byte[] buffer, int declared) {
        if (declared < 0 || declared > buffer.length) {
            return buffer.length;
        }
        return declared;
    }

    private LocalSocket connect() throws IOException {
        LocalSocket socket = new LocalSocket();
        boolean established = false;
        try {
            socket.connect(new LocalSocketAddress(socketPath,
                    LocalSocketAddress.Namespace.FILESYSTEM));
            socket.setSoTimeout(HANDSHAKE_TIMEOUT_MS);
            Credentials peer = socket.getPeerCredentials();
            if (peer == null || peer.getUid() != android.os.Process.myUid()) {
                throw new IOException("peer_uid");
            }
            established = true;
            return socket;
        } finally {
            if (!established) {
                closeQuietly(socket);
            }
        }
    }

    private long handshake(LocalSocket socket) throws IOException {
        OutputStream output = socket.getOutputStream();
        InputStream input = socket.getInputStream();
        output.write((CONTROL_HELLO + bridgeToken + "\n").getBytes(BridgeFrames.UTF_8));
        output.flush();
        String line = BridgeFrames.readLine(input, BridgeFrames.MAX_HANDSHAKE_BYTES);
        if (line == null) {
            throw new IOException("handshake_eof");
        }
        String[] parts = line.split(" ", -1);
        if (parts.length != 3 || !"ready".equals(parts[0])) {
            throw new IOException("handshake_invalid");
        }
        long linkGeneration = BridgeFrames.parseDecimal(parts[1]);
        if (!BridgeFrames.constantTimeEquals(parts[2], bridgeToken)) {
            throw new IOException("handshake_token");
        }
        socket.setSoTimeout(0);
        return linkGeneration;
    }

    private void abortActive() {
        cancelOwnGesture();
        List<LocalSocket> snapshots;
        synchronized (activeSockets) {
            snapshots = new ArrayList<LocalSocket>(activeSockets);
        }
        for (LocalSocket socket : snapshots) {
            closeQuietly(socket);
        }
    }

    /**
     * Detaches the active gesture's cancel write end. Callers that hold the
     * authority section must close the returned descriptor only after the
     * section is released, so no close syscall runs inside it.
     */
    static ParcelFileDescriptor detachActiveGesture() {
        synchronized (GESTURE_PIPE_LOCK) {
            ParcelFileDescriptor write = activeGestureWrite;
            activeGestureWrite = null;
            activeGestureOwner = null;
            return write;
        }
    }

    static void closeGestureWrite(ParcelFileDescriptor write) {
        closePfd(write);
    }

    /**
     * Closes the active gesture's cancel write end. Called on STOP, mode
     * switches, link close, generation changes and user-service replacement;
     * the user service treats the resulting EOF as cancellation before its
     * next event. Safe when no gesture is active and from any thread.
     */
    static void cancelActiveGesture() {
        closePfd(detachActiveGesture());
    }

    /**
     * Cancels only a gesture owned by this bridge instance. A retiring
     * generation must never close the write end of a newer bridge.
     */
    private void cancelOwnGesture() {
        ParcelFileDescriptor write = null;
        synchronized (GESTURE_PIPE_LOCK) {
            if (activeGestureOwner == this) {
                write = activeGestureWrite;
                activeGestureWrite = null;
                activeGestureOwner = null;
            }
        }
        closePfd(write);
    }

    private static final class GesturePipe {
        final ParcelFileDescriptor read;
        final ParcelFileDescriptor write;

        GesturePipe(ParcelFileDescriptor read, ParcelFileDescriptor write) {
            this.read = read;
            this.write = write;
        }
    }

    private static GesturePipe createGesturePipe() throws java.io.IOException {
        ParcelFileDescriptor[] pipe = ParcelFileDescriptor.createPipe();
        return new GesturePipe(pipe[0], pipe[1]);
    }

    /**
     * Publishes the write end as the one cancellable gesture. Runs inside the
     * authority section. The superseded descriptor is returned for closing
     * outside the lock; the single call executor makes it non-null only after
     * a previous round that already stopped.
     */
    private ParcelFileDescriptor registerGesturePipe(GesturePipe pipe) {
        synchronized (GESTURE_PIPE_LOCK) {
            ParcelFileDescriptor previous = activeGestureWrite;
            activeGestureWrite = pipe.write;
            activeGestureOwner = this;
            return previous;
        }
    }

    /**
     * Watches the per-round data connection while the gesture runs. Go closes
     * it on cancel, timeout or session shutdown; any EOF or byte therefore
     * cancels the whole gesture. The pipe write end is closed once.
     */
    private static void startGestureDataMonitor(final LocalSocket round, final GesturePipe pipe) {
        if (round == null || pipe == null) {
            return;
        }
        Thread monitor = new Thread(new Runnable() {
            @Override
            public void run() {
                try {
                    round.getInputStream().read();
                } catch (Throwable ignored) {
                    // EOF, a closed socket and a transport error all cancel.
                } finally {
                    closePfd(pipe.write);
                }
            }
        }, "mu04-gesture-eof");
        monitor.setDaemon(true);
        monitor.start();
    }

    private void closeGesturePipe(GesturePipe pipe) {
        if (pipe == null) {
            return;
        }
        synchronized (GESTURE_PIPE_LOCK) {
            if (activeGestureWrite == pipe.write && activeGestureOwner == this) {
                activeGestureWrite = null;
                activeGestureOwner = null;
            }
        }
        closePfd(pipe.read);
        closePfd(pipe.write);
    }

    private static void closePfd(ParcelFileDescriptor pfd) {
        if (pfd == null) {
            return;
        }
        try {
            pfd.close();
        } catch (Throwable ignored) {
            // The descriptor is already unusable or owned by the other side.
        }
    }

    private static void sleepQuietly(long millis) {
        try {
            Thread.sleep(millis);
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
        }
    }

    /**
     * Releases one socket of this generation.
     *
     * <p>A thread blocked in a read on this socket holds its own reference to
     * the file description, so {@code close()} from another thread neither
     * wakes that read nor sends EOF to the peer. Both halves are shut down
     * first: {@code shutdownInput} wakes the blocked reader and
     * {@code shutdownOutput} makes the Go control reader observe the end of the
     * generation. {@code close} then releases the descriptor.
     */
    private static void closeQuietly(LocalSocket socket) {
        if (socket == null) {
            return;
        }
        try {
            socket.shutdownInput();
        } catch (Throwable ignored) {
            // Already closed, unconnected, or ended by the peer.
        }
        try {
            socket.shutdownOutput();
        } catch (Throwable ignored) {
            // Already closed, unconnected, or ended by the peer.
        }
        try {
            socket.close();
        } catch (Throwable ignored) {
            // Already closed by the peer or by this generation's teardown.
        }
    }
}
