package com.mobileuse.vnext;

import android.content.Context;
import android.graphics.PixelFormat;
import android.hardware.display.DisplayManager;
import android.media.Image;
import android.media.ImageReader;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.util.DisplayMetrics;
import android.view.Display;
import android.view.Surface;

import com.mobileuse.vnext.shizuku.ShizukuServiceRules;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.BooleanSupplier;

/**
 * Unique logical owner of the current managed display plus independent retired attempts.
 * A retired attempt never blocks a new create and can never become the current descriptor.
 * CREATE/VERIFY dispatch is one-way; the per-attempt root helper executes system work and
 * reports back by token. STOP only invalidates ownership and requests exact termination.
 */
final class VirtualDisplayHost implements AutoCloseable {
    interface Listener {
        void onDisplayChanged(String error);

        /** Structured loss fact for the authenticated control sync. */
        default void onDisplayLost(int displayId, String generation) { }
    }
    interface Completion { void complete(String error); }
    interface CreateCompletion { void complete(String error, boolean dispatched); }

    private static final int MAX_RETIRED = 8;
    private static final int CLEANUP_THREADS = 2;
    private static final int CLEANUP_QUEUE_CAPACITY = 6;
    private static final int MAX_RELEASED_CALLBACKS = 3;
    private static final long PREVIEW_PREPARE_TIMEOUT_MS = 300;
    private static final long RENDERER_CLOSE_TIMEOUT_MS = 5000;

    private final DisplayManager manager;
    private final Handler main;
    private final Listener listener;
    private final String appInstance;
    private final VirtualDisplayRenderer renderer;
    private final Runnable forceRendererClose = this::closeRenderer;
    private final HandlerThread frames = new HandlerThread("control-display-frames");
    private final AtomicInteger cleanupThreadSequence = new AtomicInteger();
    // Two workers plus six queued slots accept at most eight tasks. execute() uses
    // the bounded queue's non-blocking offer and throws when all capacity is in use.
    private final ExecutorService cleanup = new ThreadPoolExecutor(
            CLEANUP_THREADS, CLEANUP_THREADS, 0L, TimeUnit.MILLISECONDS,
            new ArrayBlockingQueue<Runnable>(CLEANUP_QUEUE_CAPACITY),
            task -> new Thread(task, "control-display-release-"
                    + cleanupThreadSequence.incrementAndGet()),
            new ThreadPoolExecutor.AbortPolicy());
    private final Object readerLock = new Object();
    private final ArrayList<Attempt> retiring = new ArrayList<>(MAX_RETIRED);
    private final LinkedHashMap<String, Offered> offers = new LinkedHashMap<>();
    // 被驱逐但仍持有未结算 GPU 消费者的 Attempt；Host 关闭判断必须看见它们。
    private final ArrayList<Attempt> evictedGpuPending = new ArrayList<>(MAX_RETIRED);
    private volatile Attempt current;
    private boolean closed;
    private boolean rendererCloseRequested;
    private boolean rendererClosed;
    private String issue;

    private final DisplayManager.DisplayListener displayListener = new DisplayManager.DisplayListener() {
        @Override public void onDisplayAdded(int id) { }
        @Override public void onDisplayChanged(int id) {
            if (current != null && current.id == id && current.ready) {
                if (renderer != null && !rendererClosed) {
                    renderer.setGenerationRotation(current.generation, rotationOf(id));
                }
                listener.onDisplayChanged(null);
            }
        }
        @Override public void onDisplayRemoved(int id) {
            if (current != null && current.id == id) lost(current);
            checkCleanup();
        }
    };

    VirtualDisplayHost(Context context, Handler handler, String instance, Listener changed,
            VirtualDisplayRenderer renderer) {
        this.renderer = renderer;
        manager = context.getSystemService(DisplayManager.class);
        main = handler;
        appInstance = instance;
        listener = changed;
        frames.start();
        manager.registerDisplayListener(displayListener, main);
    }

    /** Main-thread command entry. The create command ID is the physical generation. */
    void create(String command, int width, int height, int density, BooleanSupplier mayDispatch,
            CreateCompletion completion, IBinder preparedEndpoint, int uid, Runnable releaseBinding) {
        if (preparedEndpoint != null && !ShizukuServiceRules.isTrustedUid(uid)) {
            throw new IllegalArgumentException("display_uid_rejected");
        }
        checkCleanup();
        if (closed) throw new IllegalStateException("display_command_closed");
        if (width <= 0 || height <= 0 || density <= 0) {
            throw new IllegalArgumentException("display_dimensions_invalid");
        }
        Attempt existing = current;
        if (existing != null) {
            if (existing.command.equals(command)) {
                if (!existing.ready) throw new IllegalStateException("display_create_in_progress");
                long epoch = existing.verifyEpoch.begin();
                AtomicBoolean verifyDone = new AtomicBoolean();
                existing.connection.requestVerify(error -> {
                    if (verifyDone.compareAndSet(false, true)) {
                        main.post(() -> finishVerify(existing, epoch, completion, error));
                    }
                });
                main.postDelayed(() -> {
                    if (!verifyDone.compareAndSet(false, true)) return;
                    if (current != existing || !existing.verifyEpoch.isCurrent(epoch)) {
                        completion.complete("display_create_cancelled", existing.connection.dispatched());
                    } else {
                        completion.complete("display_verify_timeout", existing.connection.dispatched());
                        retire(existing, "display_verify_timeout", null);
                    }
                }, RootDisplayProtocol.DEADLINE_MS);
                return;
            }
            // A new exact command supersedes the old logical owner. The old attempt remains
            // in the independent physical cleanup set and cannot publish into the new current.
            retire(existing, null, null);
            checkCleanup();
        }
        for (Attempt old : retiring) {
            if (old.command.equals(command)) {
                throw new IllegalStateException("display_attempt_retired");
            }
        }
        Attempt attempt = new Attempt(command, mayDispatch, completion, preparedEndpoint, uid,
                releaseBinding);
        attempt.width = width;
        attempt.height = height;
        attempt.density = density;
        current = attempt;
        issue = null;
        listener.onDisplayChanged(null);
        if (preparedEndpoint != null) attempt.connection.attach(preparedEndpoint);
        Offered bootstrap = offers.remove(command);
        if (renderer != null && gpuConsumptionSlotAvailable()
                && renderer.prepareConsumptionSurface(attempt.generation, width, height,
                        attempt.preparationCancelled::get,
                        prepared -> main.post(() -> finishPreparation(attempt, width, height, density, prepared)))) {
            attempt.gpuOwned = true;
            attempt.prepareTimeout = () -> finishPreparation(attempt, width, height, density, null);
            main.postDelayed(attempt.prepareTimeout, PREVIEW_PREPARE_TIMEOUT_MS);
        } else {
            dispatchPreparedCreate(attempt, width, height, density, null);
        }
        if (bootstrap != null) attempt.connection.attach(bootstrap.endpoint);
        main.postDelayed(() -> {
            if (current == attempt && !attempt.ready) {
                attempt.complete("display_create_timeout");
                retire(attempt, "display_create_timeout", null);
            }
        }, RootDisplayProtocol.DEADLINE_MS);
    }

    private void finishPreparation(Attempt attempt, int width, int height, int density,
            VirtualDisplayRenderer.Generation prepared) {
        if (attempt.prepareTimeout == null || current != attempt || closed || attempt.cancelled) return;
        clearPreparationTimeout(attempt);
        if (prepared == null) attempt.preparationCancelled.set(true);
        dispatchPreparedCreate(attempt, width, height, density, prepared);
    }

    private void clearPreparationTimeout(Attempt attempt) {
        if (attempt.prepareTimeout != null) {
            main.removeCallbacks(attempt.prepareTimeout);
            attempt.prepareTimeout = null;
        }
    }

    private void dispatchPreparedCreate(Attempt attempt, int width, int height, int density,
            VirtualDisplayRenderer.Generation prepared) {
        if (current != attempt || closed || attempt.cancelled) return;
        if (!attempt.mayDispatch.getAsBoolean()) {
            retire(attempt, null, null);
            return;
        }
        try {
            Surface surface;
            if (prepared != null) {
                renderer.activateGeneration(prepared);
                surface = prepared.surface;
            } else {
                // CREATE has not been submitted. Any late GPU result is released on the GL queue.
                if (attempt.gpuOwned) {
                    renderer.releaseGeneration(attempt.generation);
                    attempt.gpuOwned = false;
                }
                surface = createImageReaderSurface(attempt, width, height);
            }
            attempt.connection.requestCreate(surface, width, height, density,
                    (id, error) -> main.post(() -> finishCreate(attempt, id, error)));
        } catch (RuntimeException failure) {
            // An asynchronous preparation has no synchronous caller left to report allocation errors.
            attempt.complete("display_command_failed");
            retire(attempt, "display_command_failed", null);
        }
    }

    /** Bootstrap offers are bounded and keyed by their exact create command identity. */
    void connect(String command, IBinder endpoint) {
        if (command == null || endpoint == null) return;
        if (closed) {
            RootDisplayConnection.closeEndpoint(endpoint, command, appInstance);
        } else if (current != null) {
            if (current.command.equals(command)) current.connection.attach(endpoint);
            else RootDisplayConnection.closeEndpoint(endpoint, command, appInstance);
        } else {
            Offered existing = offers.get(command);
            if (existing != null && existing.endpoint == endpoint) return;
            if (existing != null || offers.size() >= 8) {
                RootDisplayConnection.closeEndpoint(endpoint, command, appInstance);
                return;
            }
            Offered incoming = new Offered(command, endpoint);
            offers.put(command, incoming);
            main.postDelayed(() -> {
                if (offers.remove(command, incoming)) {
                    RootDisplayConnection.closeEndpoint(incoming.endpoint, command, appInstance);
                }
            }, RootDisplayProtocol.DEADLINE_MS);
        }
    }

    private void finishCreate(Attempt attempt, int id, String failure) {
        if (id > 0) attempt.id = id;
        if (current != attempt) {
            if (attempt.cancelled) attempt.complete("display_create_cancelled");
            releaseConsumptionIfCreateSettled(attempt);
            checkCleanup();
            return;
        }
        if (failure == null && id > 0 && attempt.connection.helperAlive()) {
            if (attempt.shizuku) {
                Display visible = manager.getDisplay(id);
                if (visible != null) {
                    attempt.visible = true;
                    if (!attempt.displayName.equals(visible.getName())) {
                        failure = "display_create_unconfirmed";
                    }
                }
            } else if (!present(id)) {
                failure = "display_create_unconfirmed";
            }
        } else if (failure == null) {
            failure = "display_create_unconfirmed";
        }
        if (failure != null || id <= 0) {
            String reason = failure == null ? "display_create_unconfirmed" : failure;
            attempt.complete(reason);
            retire(attempt, reason, null);
            return;
        }
        attempt.ready = true;
        issue = null;
        DiagnosticLog.event(DiagnosticLog.Event.DISPLAY_CREATED, null,
                attempt.connection.imeOutcome(), -1, id, attempt.generation);
        DiagnosticLog.event(DiagnosticLog.Event.DISPLAY_ROTATION_POLICY, null,
                attempt.connection.rotationOutcome(), -1, id, attempt.generation);
        if (renderer != null && !rendererClosed) {
            renderer.setGenerationRotation(attempt.generation, rotationOf(id));
        }
        if (attempt.shizuku) {
            // 里程碑 0 的 App 可见性事实：App 进程能否通过 DisplayManager
            // 读取 Shizuku 显示助手创建的显示。仅记录布尔结论。
            DiagnosticLog.event(DiagnosticLog.Event.DISPLAY_VISIBLE, null,
                    attempt.visible ? "visible" : "hidden", -1, id, attempt.generation);
        }
        attempt.complete(null);
        listener.onDisplayChanged(null);
    }

    private void finishVerify(Attempt attempt, long epoch, CreateCompletion completion, String error) {
        if (current != attempt || !attempt.verifyEpoch.isCurrent(epoch)) {
            completion.complete("display_create_cancelled", attempt.connection.dispatched());
            return;
        }
        if (error != null) {
            completion.complete(error, attempt.connection.dispatched());
            retire(attempt, error, null);
            return;
        }
        completion.complete(null, attempt.connection.dispatched());
    }

    private Surface createImageReaderSurface(Attempt attempt, int width, int height) {
        ImageReader reader = ImageReader.newInstance(width, height, PixelFormat.RGBA_8888, 3);
        try {
            reader.setOnImageAvailableListener(source -> drain(attempt, source),
                    new Handler(frames.getLooper()));
            Surface surface = reader.getSurface();
            synchronized (readerLock) {
                attempt.reader = reader;
            }
            return surface;
        } catch (RuntimeException allocationFailure) {
            reader.close();
            throw allocationFailure;
        }
    }

    private boolean gpuConsumptionSlotAvailable() {
        // 新 CREATE 已让旧 current 退休。预留一格，使以后驱逐记录时无需放弃在途消费面。
        int held = evictedGpuPending.size();
        for (Attempt old : retiring) {
            if (awaitingGpuSettlement(old)) held++;
        }
        return held < MAX_RETIRED;
    }

    private void drain(Attempt attempt, ImageReader source) {
        synchronized (readerLock) {
            if (attempt.reader != source) return;
            try (Image image = source.acquireLatestImage()) {
                // Consume frames only; screenshots use the same display's SurfaceFlinger token.
            }
        }
    }

    /** Runtime descriptor for the current attempt only; retired displays never fall back. */
    @SuppressWarnings("deprecation")
    Descriptor descriptor() {
        checkCleanup();
        Attempt candidate = current;
        if (candidate == null) return null;
        if (!candidate.ready) return null;
        if (candidate.id <= 0) {
            lost(candidate);
            return null;
        }
        if (candidate.shizuku) {
            if (!candidate.connection.helperAlive()) {
                lost(candidate);
                return null;
            }
            int rotation = 0;
            int width = candidate.width;
            int height = candidate.height;
            Display visible = manager.getDisplay(candidate.id);
            if (visible != null && visible.isValid()) {
                candidate.visible = true;
                rotation = visible.getRotation();
                DisplayMetrics metrics = new DisplayMetrics();
                boolean measured = false;
                try {
                    visible.getRealMetrics(metrics);
                    measured = metrics.widthPixels > 0 && metrics.heightPixels > 0;
                } catch (RuntimeException unavailable) {
                    measured = false;
                }
                if (measured) {
                    width = metrics.widthPixels;
                    height = metrics.heightPixels;
                } else if (rotation == Surface.ROTATION_90 || rotation == Surface.ROTATION_270) {
                    width = candidate.height;
                    height = candidate.width;
                }
            }
            return new Descriptor(candidate.id, width, height, candidate.density, rotation,
                    candidate.generation, candidate.width, candidate.height);
        }
        if (!present(candidate.id)) {
            lost(candidate);
            return null;
        }
        if (current != candidate) return null;
        Display display = manager.getDisplay(candidate.id);
        if (display == null || !display.isValid()) {
            lost(candidate);
            return null;
        }
        DisplayMetrics metrics = new DisplayMetrics();
        display.getRealMetrics(metrics);
        return new Descriptor(candidate.id, metrics.widthPixels, metrics.heightPixels,
                metrics.densityDpi, display.getRotation(), candidate.generation,
                candidate.width, candidate.height);
    }

    boolean cleanupPending() {
        checkCleanup();
        return !retiring.isEmpty();
    }

    /** Local STOP invalidates current ownership synchronously; physical cleanup is separate. */
    void release() {
        issue = null;
        for (Offered bootstrap : offers.values()) {
            RootDisplayConnection.closeEndpoint(bootstrap.endpoint, bootstrap.command, appInstance);
        }
        offers.clear();
        if (current != null) retire(current, null, null);
        checkCleanup();
    }

    /** Directed close waits for exact helper death/capability release and display absence. */
    void releaseTarget(int displayId, String generation, Completion completion) {
        if (current != null && current.id == displayId && current.generation.equals(generation)) {
            retire(current, null, completion);
            return;
        }
        for (Attempt old : retiring) {
            if (old.id == displayId && old.generation.equals(generation)) {
                addReleased(old, completion);
                checkCleanup();
                return;
            }
        }
        // A different current/pending generation is never a target of this release.
        completion.complete(present(displayId) ? "display_release_identity_unknown" : null);
    }

    /** Cancel only the named create command; success closes its local dispatch authority. */
    void cancelCreate(String targetCommand, Completion completion) {
        if (targetCommand == null || targetCommand.isEmpty()) {
            completion.complete("display_create_target_missing");
            return;
        }
        if (current != null && current.command.equals(targetCommand)) {
            Attempt target = current;
            retire(target, null, null);
            target.complete("display_create_cancelled");
            completion.complete(null);
            return;
        }
        for (Attempt old : retiring) {
            if (old.command.equals(targetCommand)) {
                old.complete("display_create_cancelled");
                completion.complete(null);
                return;
            }
        }
        completion.complete("display_create_target_unknown");
    }

    private void retire(Attempt attempt, String reason, Completion released) {
        boolean wasCurrent = current == attempt;
        if (wasCurrent) {
            current = null;
            if (attempt.gpuOwned) renderer.deactivateGeneration(attempt.generation);
        }
        addReleased(attempt, released);
        if (!attempt.cancelled) {
            attempt.cancelled = true;
            attempt.preparationCancelled.set(true);
            clearPreparationTimeout(attempt);
            if (!retiring.contains(attempt) && !attempt.evicted) {
                makeRetiredRoom();
                retiring.add(attempt);
            }
            attempt.connection.cancel();
            attempt.connection.releaseBinding();
            if (attempt.shizuku && !attempt.compensationQueued) {
                attempt.compensationQueued = true;
                try {
                    cleanup.execute(attempt.connection::diagnosticRelease);
                } catch (RejectedExecutionException ignored) {
                    // The diagnostic fact stays unconfirmed; it is never a release gate.
                }
            }
            if (!attempt.ready) attempt.complete("display_create_cancelled");
        }
        if (wasCurrent && reason != null) {
            issue = reason;
            listener.onDisplayChanged(reason);
        }
        checkCleanup();
    }

    private void checkCleanup() {
        ArrayList<Attempt> complete = new ArrayList<>();
        for (Attempt old : retiring) {
            releaseConsumptionIfCreateSettled(old);
            boolean cleanupConfirmed = old.connection.cleanupConfirmed();
            if (!cleanupConfirmed && !old.connection.helperAlive() && !old.cleanupQueued
                    && !old.cleanupStopped.get()) {
                old.cleanupQueued = true;
                try {
                    cleanup.execute(() -> {
                        if (!old.cleanupStopped.get()) {
                            old.connection.confirmCleanupAfterDeath();
                            main.post(() -> {
                                if (!old.cleanupStopped.get()
                                        && !old.connection.cleanupConfirmed()) {
                                    settleReleased(old, "display_release_unconfirmed");
                                }
                            });
                        }
                    });
                } catch (RejectedExecutionException ignored) {
                    old.cleanupStopped.set(true);
                    settleReleased(old, "display_release_cleanup_stopped");
                    // Capacity stop is terminal for this record; facts stay unconfirmed.
                }
            }
            if (cleanupConfirmed && (old.id <= 0 || old.connection.shizukuMode() || !present(old.id))) {
                complete.add(old);
            }
        }
        for (Attempt old : complete) {
            retiring.remove(old);
            // 虚拟屏已释放、清理已确认，现在才让渲染器回收这一代永久消费者。
            releaseGpuConsumption(old);
            if (old.id > 0) {
                DiagnosticLog.event(DiagnosticLog.Event.DISPLAY_RELEASED, null,
                        "display_release_confirmed", -1, old.id, old.generation);
            }
            settleReleased(old, null);
        }
        if (closed && retiring.isEmpty()) cleanup.shutdown();
    }

    private void helperChanged(Attempt attempt) {
        if (current == attempt) {
            if (attempt.ready && !attempt.connection.helperAlive()) {
                lost(attempt);
            } else if (!attempt.ready && !attempt.connection.helperAlive()) {
                attempt.complete("display_helper_died");
                retire(attempt, "display_helper_died", null);
            }
        }
        releaseConsumptionIfCreateSettled(attempt);
        checkCleanup();
    }

    boolean acceptsDisplayInput(int displayId) {
        Attempt candidate = current;
        return candidate != null && candidate.ready && candidate.shizuku
                && candidate.id == displayId && candidate.connection.helperAlive();
    }

    /**
     * 请求层显示代次门禁：命令或截图携带的 App 实例与创建命令 UUID 必须属于
     * 当前活动的 Shizuku 尝试。STOP、丢屏、解绑或连接代次变化都会退休该尝试，
     * 因此旧创建 UUID 无法借被复用的同值显示 ID 通过。
     */
    boolean acceptsDisplayRequest(String requestAppInstance, String createCommand) {
        Attempt candidate = current;
        return candidate != null && candidate.ready && candidate.shizuku
                && candidate.generation.equals(createCommand)
                && appInstance.equals(requestAppInstance)
                && candidate.connection.helperAlive();
    }

    /** Only called after the request guard. Never call descriptor()/lost() off main. */
    int visualDisplayId(String createCommand) {
        Attempt candidate = current;
        return candidate != null && candidate.ready && candidate.shizuku
                && candidate.generation.equals(createCommand) ? candidate.id : -1;
    }

    private void lost(Attempt attempt) {
        if (attempt.id > 0) {
            DiagnosticLog.event(DiagnosticLog.Event.DISPLAY_LOST, null, "system_display_lost", -1,
                    attempt.id, attempt.generation);
            reportLoss(attempt);
        }
        retire(attempt, "display_lost", null);
    }

    private void reportLoss(Attempt attempt) {
        if (attempt.lossReported || attempt.id <= 0) return;
        attempt.lossReported = true;
        listener.onDisplayLost(attempt.id, attempt.generation);
    }

    private boolean present(int id) {
        Display display = id > 0 ? manager.getDisplay(id) : null;
        return display != null && display.isValid();
    }

    @SuppressWarnings("deprecation")
    private int rotationOf(int id) {
        Display display = manager.getDisplay(id);
        return display != null && display.isValid() ? display.getRotation() : 0;
    }

    private void closeReader(Attempt attempt) {
        synchronized (readerLock) {
            if (attempt.reader == null) return;
            attempt.reader.setOnImageAvailableListener(null, null);
            attempt.reader.close();
            attempt.reader = null;
        }
    }

    /**
     * 消费资源的释放时机按底座区分：
     * <ul>
     *   <li>ImageReader 沿用 CREATE 结算后的关闭时机；</li>
     *   <li>GPU SurfaceTexture 是虚拟屏运行期的永久消费者，必须活到该 Attempt 退休清理完成，
     *       否则预览永远收不到新帧（提前释放会看到 BufferQueue abandoned，画面全黑）。</li>
     * </ul>
     */
    private void releaseConsumptionIfCreateSettled(Attempt attempt) {
        if (attempt.consumptionReleased || !attempt.connection.createSettled()) return;
        if (!attempt.gpuOwned) {
            attempt.consumptionReleased = true;
            closeReader(attempt);
            return;
        }
        // 未就绪且已失去 current 的代次在结算后即可回收。
        // 已就绪的代次等退休清理确认，或在清理记录被驱逐后按结算结果回收。
        if (attempt.evicted || (current != attempt && !attempt.ready)) {
            releaseGpuConsumption(attempt);
        }
    }

    /** GPU 代次的唯一释放入口；重复调用安全。 */
    private void releaseGpuConsumption(Attempt attempt) {
        if (attempt == null) return;
        evictedGpuPending.remove(attempt);
        if (!attempt.gpuOwned || attempt.consumptionReleased) return;
        attempt.consumptionReleased = true;
        if (!rendererClosed && renderer != null) renderer.releaseGeneration(attempt.generation);
        requestRendererClose();
    }

    private void requestRendererClose() {
        if (renderer == null || !rendererCloseRequested || rendererClosed) return;
        if (awaitingGpuSettlement(current)) {
            scheduleRendererClose();
            return;
        }
        for (Attempt old : retiring) {
            if (awaitingGpuSettlement(old)) {
                scheduleRendererClose();
                return;
            }
        }
        // 驱逐记录不再出现在 retiring 中，但未结算的 GPU 消费者仍要守住 CREATE 窗口。
        for (Attempt pending : evictedGpuPending) {
            if (awaitingGpuSettlement(pending)) {
                scheduleRendererClose();
                return;
            }
        }
        closeRenderer();
    }

    private static boolean awaitingGpuSettlement(Attempt attempt) {
        return attempt != null && attempt.gpuOwned && !attempt.consumptionReleased;
    }

    private void scheduleRendererClose() {
        // 保留仍在等待 CREATE 结算的消费者。最终收口使用同一个五秒期限，不因回调而延期。
        if (!main.hasCallbacks(forceRendererClose)) {
            main.postDelayed(forceRendererClose, RENDERER_CLOSE_TIMEOUT_MS);
        }
    }

    private void closeRenderer() {
        if (rendererClosed) return;
        rendererClosed = true;
        evictedGpuPending.clear();
        main.removeCallbacks(forceRendererClose);
        renderer.close();
    }

    private void makeRetiredRoom() {
        while (retiring.size() >= MAX_RETIRED) evictOldestRetired();
    }

    private void evictOldestRetired() {
        Attempt evicted = retiring.get(0);
        // Stop any queued/running cleanup from starting new work before exact CLOSE.
        evicted.cleanupStopped.set(true);
        evicted.connection.cancel();
        evicted.connection.releaseBinding();
        evicted.evicted = true;
        retiring.remove(0);
        releaseConsumptionIfCreateSettled(evicted);
        if (awaitingGpuSettlement(evicted)) evictedGpuPending.add(evicted);
        settleReleased(evicted, "display_release_cleanup_stopped");
    }

    private void addReleased(Attempt attempt, Completion completion) {
        if (completion == null) return;
        if (attempt.released.size() >= MAX_RELEASED_CALLBACKS) {
            completion.complete("display_release_callback_limit");
            return;
        }
        attempt.released.add(completion);
    }

    private void settleReleased(Attempt attempt, String error) {
        ArrayList<Completion> released = new ArrayList<>(attempt.released);
        attempt.released.clear();
        for (Completion done : released) done.complete(error);
    }

    @Override public void close() {
        if (closed) return;
        closed = true;
        release();
        manager.unregisterDisplayListener(displayListener);
        frames.quitSafely();
        checkCleanup();
        if (renderer != null) {
            renderer.clearSink(VirtualDisplayRenderer.SINK_ACTIVITY);
            renderer.clearSink(VirtualDisplayRenderer.SINK_PIP);
        }
        // 退休集合整理完毕后才检查未结算的 CREATE，避免在驱逐旧代次时提前关闭。
        rendererCloseRequested = true;
        requestRendererClose();
    }

    private final class Attempt {
        final String command;
        final String generation;
        final RootDisplayConnection connection;
        final BooleanSupplier mayDispatch;
        final CreateCompletion createCompletion;
        final boolean shizuku;
        final String displayName;
        final AtomicBoolean completionOnce = new AtomicBoolean();
        final AtomicBoolean preparationCancelled = new AtomicBoolean();
        final ArrayList<Completion> released = new ArrayList<>(MAX_RELEASED_CALLBACKS);
        final AtomicBoolean cleanupStopped = new AtomicBoolean();
        ImageReader reader;
        boolean gpuOwned;
        boolean consumptionReleased;
        boolean visible;
        boolean lossReported;
        boolean compensationQueued;
        int id = -1;
        int width;
        int height;
        int density;
        volatile boolean ready; // Publishes id to bridge-side readers.
        boolean cancelled;
        boolean evicted;
        boolean cleanupQueued;
        final VerifyEpoch verifyEpoch = new VerifyEpoch();
        Runnable prepareTimeout;

        Attempt(String commandId, BooleanSupplier dispatchAllowed, CreateCompletion done,
                IBinder preparedEndpoint, int uid, Runnable releaseBinding) {
            command = commandId;
            generation = commandId;
            mayDispatch = dispatchAllowed;
            createCompletion = done;
            shizuku = preparedEndpoint != null;
            if (shizuku) {
                displayName = "MobileUseAgent-" + commandId;
                String ownerPackage = uid == 0 ? "com.mobileuse.vnext" : "com.android.shell";
                connection = new RootDisplayConnection(commandId, appInstance,
                        () -> main.post(() -> helperChanged(this)), uid, true, releaseBinding,
                        displayName, ownerPackage,
                        RootDisplayProtocol.IME_MODE_ALLOW_DEGRADE);
            } else {
                displayName = "MobileUseAgent";
                connection = new RootDisplayConnection(commandId, appInstance,
                        () -> main.post(() -> helperChanged(this)));
            }
        }

        void complete(String error) {
            if (completionOnce.compareAndSet(false, true)) {
                createCompletion.complete(error, connection.dispatched());
            }
        }
    }

    private static final class Offered {
        final String command;
        final IBinder endpoint;

        Offered(String id, IBinder binder) {
            command = id;
            endpoint = binder;
        }
    }

    static final class Descriptor {
        final int displayId;
        final int width;
        final int height;
        final int densityDpi;
        final int rotation;
        final String generation;
        // 进程内只读自然尺寸：仅预览布局消费，不写入 toJson() 控制同步载荷。
        final int naturalWidth;
        final int naturalHeight;

        Descriptor(int id, int w, int h, int dpi, int r, String epoch) {
            this(id, w, h, dpi, r, epoch, w, h);
        }

        Descriptor(int id, int w, int h, int dpi, int r, String epoch,
                int naturalW, int naturalH) {
            displayId = id;
            width = w;
            height = h;
            densityDpi = dpi;
            rotation = r;
            generation = epoch;
            naturalWidth = naturalW;
            naturalHeight = naturalH;
        }

        JSONObject toJson() throws JSONException {
            return new JSONObject().put("display_id", displayId).put("width", width)
                    .put("height", height).put("density_dpi", densityDpi)
                    .put("rotation", rotation).put("generation", generation);
        }
    }
}
