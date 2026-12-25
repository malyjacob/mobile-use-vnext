package com.mobileuse.vnext;

import android.graphics.SurfaceTexture;
import android.opengl.EGL14;
import android.opengl.EGLConfig;
import android.opengl.EGLContext;
import android.opengl.EGLDisplay;
import android.opengl.EGLSurface;
import android.opengl.GLES11Ext;
import android.opengl.GLES20;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Looper;
import android.os.SystemClock;
import android.view.Surface;

import com.mobileuse.vnext.shizuku.VisualDeadline;
import com.mobileuse.vnext.shizuku.VisualThumbnailSampler.Size;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.FloatBuffer;
import java.util.HashMap;
import java.util.IdentityHashMap;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.FutureTask;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.BooleanSupplier;
import java.util.function.Consumer;

/** 消费虚拟屏缓冲区，并按需单路直绘到可更换的预览窗口。 */
final class VirtualDisplayRenderer implements AutoCloseable {
    static final int SINK_ACTIVITY = DisplayRotationMatrix.SINK_ACTIVITY;
    static final int SINK_PIP = DisplayRotationMatrix.SINK_PIP;

    private static final int GL_SAMPLE_MS = 150;
    private static final int OES = GLES11Ext.GL_TEXTURE_EXTERNAL_OES;
    private static final String INIT_FAILED = "egl_init_failed";
    private static final String ATTACH_FAILED = "egl_attach_failed";
    private static final String SURFACE_FAILED = "egl_surface_failed";
    private static final String SWAP_FAILED = "egl_swap_failed";
    private static final String DRAIN_FAILED = "egl_drain_failed";

    private static final String VERTEX_SHADER =
            "attribute vec2 aPosition;\n"
            + "attribute vec2 aTexCoord;\n"
            + "uniform mat4 uSTMatrix;\n"
            + "varying vec2 vTexCoord;\n"
            + "void main() {\n"
            + "  gl_Position = vec4(aPosition, 0.0, 1.0);\n"
            + "  vTexCoord = (uSTMatrix * vec4(aTexCoord, 0.0, 1.0)).xy;\n"
            + "}\n";
    private static final String FRAGMENT_SHADER =
            "#extension GL_OES_EGL_image_external : require\n"
            + "precision mediump float;\n"
            + "uniform samplerExternalOES uTexture;\n"
            + "varying vec2 vTexCoord;\n"
            + "void main() {\n"
            + "  vec4 texel = texture2D(uTexture, vTexCoord);\n"
            + "  gl_FragColor = vec4(texel.rgb, 1.0);\n"
            + "}\n";

    private final HandlerThread glThread = new HandlerThread("control-display-gl");
    private final Handler glHandler;
    private final Object sinkLock = new Object();
    private final SinkSlot activitySink = new SinkSlot(SINK_ACTIVITY, 16_666_666L);
    private final SinkSlot pipSink = new SinkSlot(SINK_PIP, 33_333_333L);
    private volatile boolean closing;
    private volatile boolean available;
    private volatile boolean powerInteractive = true;
    private final AtomicReference<Generation> activeGeneration = new AtomicReference<>();
    private final Handler main = new Handler(Looper.getMainLooper());
    // 若驱动阻塞，只保留一次 GPU 准备，后续 CREATE 可直接用 ImageReader。
    private final AtomicBoolean preparing = new AtomicBoolean();

    // 除显式跨线程交接的字段外，EGL、纹理与帧状态由 GL 线程独占。
    private final Map<String, Generation> generations = new HashMap<>();
    // EGL 销毁未确认的窗口按纹理身份保留，直到渲染器关闭。
    private final Map<SurfaceTexture, Sink> failedSinks = new IdentityHashMap<>();
    private final Set<String> loggedFailures = ConcurrentHashMap.newKeySet();
    private final float[] transform = new float[16];
    private final float[] composite = new float[16];
    private final VisualGlSampler thumbnails = new VisualGlSampler();
    private final Runnable redraw = this::drawLatestFrame;
    private EGLDisplay display = EGL14.EGL_NO_DISPLAY;
    private EGLContext context = EGL14.EGL_NO_CONTEXT;
    private EGLSurface pbuffer = EGL14.EGL_NO_SURFACE;
    private EGLConfig config;
    private FloatBuffer quad;
    private int program;
    private int positionLocation;
    private int texCoordLocation;
    private int transformLocation;
    private int textureLocation;

    VirtualDisplayRenderer() {
        glThread.start();
        glHandler = new Handler(glThread.getLooper());
        glHandler.post(this::initialize);
    }

    /** Returns whether preparation was queued. The callback runs on GL with a registered generation or null. */
    boolean prepareConsumptionSurface(String id, int width, int height, BooleanSupplier cancelled,
            Consumer<Generation> completed) {
        if (closing || !available || !preparing.compareAndSet(false, true)) return false;
        if (glHandler.post(() -> {
            Generation result = null;
            try {
                if (!closing && available && !cancelled.getAsBoolean()) {
                    result = prepareGeneration(id, width, height, cancelled);
                }
            } finally {
                preparing.set(false);
                completed.accept(result);
            }
        })) return true;
        preparing.set(false);
        return false;
    }

    void activateGeneration(Generation generation) {
        activeGeneration.set(generation);
    }

    /**
     * 同步当前活动代次的显示旋转角（Surface.ROTATION_0/90/180/270）。
     * 旋转角变化即使帧序号不变（静态 0↔2 / 1↔3）也会触发一次重绘。
     */
    void setGenerationRotation(String generation, int rotation) {
        if (generation == null || !DisplayRotationMatrix.isValidRotation(rotation) || closing) {
            return;
        }
        Generation active = activeGeneration.get();
        if (active == null || !active.id.equals(generation) || active.rotation == rotation) {
            return;
        }
        active.rotation = rotation;
        glHandler.post(this::drawLatestFrame);
    }

    void deactivateGeneration(String generation) {
        Generation active = activeGeneration.get();
        if (active != null && active.id.equals(generation)) {
            activeGeneration.compareAndSet(active, null);
        }
    }

    void releaseGeneration(String generation) {
        if (closing) return;
        deactivateGeneration(generation);
        glHandler.post(() -> {
            if (closing) return;
            Generation candidate = generations.remove(generation);
            if (candidate != null) releaseGenerationResources(candidate);
        });
    }

    boolean hasGeneration(String id) {
        Generation generation = activeGeneration.get();
        return !closing && available && generation != null && generation.id.equals(id);
    }

    long lastFrameMs(String id) {
        Generation generation = activeGeneration.get();
        return generation != null && generation.id.equals(id) ? generation.lastFrameMs : 0;
    }

    void setSink(int sinkId, SurfaceTexture texture, int width, int height,
            PreviewContentTracker.Output output, Runnable swapped, Runnable failed) {
        SinkSlot slot = sinkSlot(sinkId);
        if (slot == null || texture == null || width <= 0 || height <= 0 || closing) {
            main.post(failed);
            return;
        }
        synchronized (sinkLock) {
            // 销毁持续失败时不再创建 EGL 窗口，避免累积无法回收的窗口。
            if (!failedSinks.isEmpty()) {
                main.post(failed);
                return;
            }
            slot.requested = new Sink(texture, width, height, output, swapped, failed);
        }
        glHandler.post(() -> syncSink(slot));
    }

    void resizeSink(int sinkId, SurfaceTexture texture, int width, int height) {
        SinkSlot slot = sinkSlot(sinkId);
        if (slot == null || width <= 0 || height <= 0 || closing) return;
        final Sink requested;
        synchronized (sinkLock) {
            requested = slot.requested;
        }
        if (requested == null || requested.texture != texture) return;
        glHandler.post(() -> {
            if (closing) return;
            requested.width = width;
            requested.height = height;
            requested.lastDrawnFrame = -1;
            drawLatestFrame();
        });
    }

    /** Host shutdown revokes both slots regardless of which window still owns the texture. */
    void clearSink(int sinkId) {
        clearSink(sinkId, null);
    }

    void clearSink(int sinkId, SurfaceTexture texture) {
        SinkSlot slot = sinkSlot(sinkId);
        if (slot == null || closing) return;
        synchronized (sinkLock) {
            if (slot.requested == null || texture != null && slot.requested.texture != texture) return;
            slot.requested = null;
        }
        glHandler.post(() -> syncSink(slot));
    }

    boolean clearSinkAndRelease(int sinkId, SurfaceTexture texture) {
        SinkSlot slot = sinkSlot(sinkId);
        if (slot == null) return true;
        if (Thread.currentThread() == glThread) throw new IllegalStateException("preview_gl_thread");
        Sink bound;
        synchronized (sinkLock) {
            if (slot.requested != null && slot.requested.texture == texture) slot.requested = null;
            Sink failed = failedSinks.get(texture);
            if (failed != null) {
                failed.releaseTextureAfterDestroy = true;
                return false;
            }
            bound = slot.bound;
            if (bound == null || bound.texture != texture) return true;
            // EGL 仍持有窗口时由 GL 线程在销毁后释放纹理。切窗、封盖和 STOP 不等驱动。
            bound.releaseTextureAfterDestroy = true;
        }
        glHandler.post(() -> {
            destroySink(slot, bound);
            drawLatestFrame();
        });
        return false;
    }

    void setPowerInteractive(boolean interactive) {
        if (closing || powerInteractive == interactive) return;
        powerInteractive = interactive;
        if (interactive) glHandler.post(this::drawLatestFrame);
    }

    @Override public void close() {
        synchronized (sinkLock) {
            if (closing) return;
            closing = true;
            activeGeneration.set(null);
            activitySink.requested = null;
            pipSink.requested = null;
        }
        glHandler.post(() -> {
            glHandler.removeCallbacks(redraw);
            try {
                destroySink(activitySink, activitySink.bound);
                destroySink(pipSink, pipSink.bound);
                for (Generation generation : generations.values()) releaseGenerationResources(generation);
                generations.clear();
                if (destroyEgl()) finishFailedSinks();
            } finally {
                glThread.quitSafely();
            }
        });
    }

    private void initialize() {
        try {
            if (closing) return;
            display = EGL14.eglGetDisplay(EGL14.EGL_DEFAULT_DISPLAY);
            require(!display.equals(EGL14.EGL_NO_DISPLAY));
            require(EGL14.eglInitialize(display, null, 0, null, 0));
            int[] attributes = {
                    EGL14.EGL_SURFACE_TYPE, EGL14.EGL_WINDOW_BIT | EGL14.EGL_PBUFFER_BIT,
                    EGL14.EGL_RENDERABLE_TYPE, EGL14.EGL_OPENGL_ES2_BIT,
                    EGL14.EGL_RED_SIZE, 8, EGL14.EGL_GREEN_SIZE, 8,
                    EGL14.EGL_BLUE_SIZE, 8, EGL14.EGL_ALPHA_SIZE, 8, EGL14.EGL_NONE
            };
            EGLConfig[] configs = new EGLConfig[1];
            int[] count = new int[1];
            require(EGL14.eglChooseConfig(display, attributes, 0, configs, 0, 1, count, 0)
                    && count[0] > 0);
            config = configs[0];
            context = EGL14.eglCreateContext(display, config, EGL14.EGL_NO_CONTEXT,
                    new int[] { EGL14.EGL_CONTEXT_CLIENT_VERSION, 2, EGL14.EGL_NONE }, 0);
            require(!context.equals(EGL14.EGL_NO_CONTEXT));
            // 窗口不是虚拟屏的消费者。没有可用窗口时，Pbuffer 保留排空所需的当前 EGLContext。
            pbuffer = EGL14.eglCreatePbufferSurface(display, config,
                    new int[] { EGL14.EGL_WIDTH, 1, EGL14.EGL_HEIGHT, 1, EGL14.EGL_NONE }, 0);
            require(!pbuffer.equals(EGL14.EGL_NO_SURFACE));
            require(makeCurrent(pbuffer));
            initializeProgram();
            available = true;
        } catch (RuntimeException failure) {
            logFailure(INIT_FAILED);
            destroyEgl();
        }
    }

    private void initializeProgram() {
        int vertex = compileShader(GLES20.GL_VERTEX_SHADER, VERTEX_SHADER);
        int fragment = 0;
        try {
            fragment = compileShader(GLES20.GL_FRAGMENT_SHADER, FRAGMENT_SHADER);
            program = GLES20.glCreateProgram();
            require(program != 0);
            GLES20.glAttachShader(program, vertex);
            GLES20.glAttachShader(program, fragment);
            GLES20.glLinkProgram(program);
            int[] linked = new int[1];
            GLES20.glGetProgramiv(program, GLES20.GL_LINK_STATUS, linked, 0);
            require(linked[0] == GLES20.GL_TRUE);
            positionLocation = GLES20.glGetAttribLocation(program, "aPosition");
            texCoordLocation = GLES20.glGetAttribLocation(program, "aTexCoord");
            transformLocation = GLES20.glGetUniformLocation(program, "uSTMatrix");
            textureLocation = GLES20.glGetUniformLocation(program, "uTexture");
            require(positionLocation >= 0 && texCoordLocation >= 0
                    && transformLocation >= 0 && textureLocation >= 0);
            float[] vertices = { -1, -1, 0, 0,  1, -1, 1, 0,
                                 -1,  1, 0, 1,  1,  1, 1, 1 };
            quad = ByteBuffer.allocateDirect(vertices.length * Float.BYTES)
                    .order(ByteOrder.nativeOrder()).asFloatBuffer();
            quad.put(vertices).position(0);
        } finally {
            if (fragment != 0) GLES20.glDeleteShader(fragment);
            GLES20.glDeleteShader(vertex);
        }
    }

    static int compileShader(int type, String source) {
        int shader = GLES20.glCreateShader(type);
        require(shader != 0);
        boolean compiled = false;
        try {
            GLES20.glShaderSource(shader, source);
            GLES20.glCompileShader(shader);
            int[] status = new int[1];
            GLES20.glGetShaderiv(shader, GLES20.GL_COMPILE_STATUS, status, 0);
            compiled = status[0] == GLES20.GL_TRUE;
            require(compiled);
            return shader;
        } finally {
            if (!compiled) GLES20.glDeleteShader(shader);
        }
    }

    private Generation prepareGeneration(String id, int width, int height, BooleanSupplier cancelled) {
        SurfaceTexture texture = null;
        Generation generation = null;
        boolean registered = false;
        try {
            require(!generations.containsKey(id));
            texture = new SurfaceTexture(false);
            texture.setDefaultBufferSize(width, height);
            Generation candidate = new Generation(id, texture, new Surface(texture), width, height);
            generation = candidate;
            texture.setOnFrameAvailableListener(ignored -> consumeFrame(candidate), glHandler);
            require(makeCurrent(pbuffer));
            int[] names = new int[1];
            GLES20.glGenTextures(1, names, 0);
            generation.textureName = names[0];
            require(generation.textureName != 0);
            generation.texture.attachToGLContext(generation.textureName);
            generation.attached = true;
            GLES20.glBindTexture(OES, generation.textureName);
            GLES20.glTexParameteri(OES, GLES20.GL_TEXTURE_MIN_FILTER, GLES20.GL_LINEAR);
            GLES20.glTexParameteri(OES, GLES20.GL_TEXTURE_MAG_FILTER, GLES20.GL_LINEAR);
            GLES20.glTexParameteri(OES, GLES20.GL_TEXTURE_WRAP_S, GLES20.GL_CLAMP_TO_EDGE);
            GLES20.glTexParameteri(OES, GLES20.GL_TEXTURE_WRAP_T, GLES20.GL_CLAMP_TO_EDGE);
            require(GLES20.glGetError() == GLES20.GL_NO_ERROR);
            generation.texture.updateTexImage();
            if (closing || cancelled.getAsBoolean()) return null;
            generations.put(id, generation);
            registered = true;
            return generation;
        } catch (RuntimeException failure) {
            available = false;
            logFailure(ATTACH_FAILED);
            return null;
        } finally {
            // 未确认 attach 的 Surface 没有交给 Host，可以直接在 GL 线程回收。
            if (!registered) {
                if (generation != null) releaseGenerationResources(generation);
                else if (texture != null) runSafely(ATTACH_FAILED, texture::release);
            }
        }
    }

    private void consumeFrame(Generation generation) {
        if (closing || !generation.attached) return;
        try {
            require(makeCurrent(pbuffer));
            generation.texture.updateTexImage();
            require(GLES20.glGetError() == GLES20.GL_NO_ERROR);
            generation.frames.consumed();
            generation.lastFrameMs = SystemClock.elapsedRealtime();
        } catch (RuntimeException failure) {
            generation.frames.failed();
            logFailure(DRAIN_FAILED);
            return;
        }
        if (generation == activeGeneration.get()) drawLatestFrame();
    }

    /** Never calls updateTexImage: only the existing consumer advances the sequence. */
    byte[] sample(String id, VisualSample request, VisualDeadline deadline) {
        Generation current = activeGeneration.get();
        if (closing || !available || current == null || !current.id.equals(id)
                || !DisplayRotationMatrix.matchesRequestSize(request.rotation,
                        current.width, current.height, request.size.width, request.size.height)
                || !deadline.live()) return null;
        long until = SystemClock.elapsedRealtime() + Math.min(GL_SAMPLE_MS, deadline.remaining());
        BooleanSupplier active = () -> !closing && available && current == activeGeneration.get()
                && SystemClock.elapsedRealtime() < until && deadline.live();
        FutureTask<byte[]> read = new FutureTask<>(() -> {
            if (!active.getAsBoolean() || !current.attached || !current.surface.isValid()
                    || !makeCurrent(pbuffer)
                    || GLES20.glGetError() != GLES20.GL_NO_ERROR || !active.getAsBoolean()) {
                return null;
            }
            Size actual = new Size(request.size.width, request.size.height, request.max);
            if ("auto".equals(request.track) && current.frames.awaitingFirstFrame()) {
                return actual.noFrame();
            }
            if (!current.frames.readable(request.since)) return null;
            long frame = current.frames.sequence;
            if (frame == request.since) return actual.frame(frame, true);
            current.texture.getTransformMatrix(transform);
            DisplayRotationMatrix.compose(transform, request.rotation, composite);
            return thumbnails.read(actual, frame, current.textureName, composite, quad, active);
        });
        if (!glHandler.post(read)) return null;
        try {
            byte[] result = read.get(Math.max(0, until - SystemClock.elapsedRealtime()),
                    TimeUnit.MILLISECONDS);
            return active.getAsBoolean() ? result : null;
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
            return null;
        } catch (ExecutionException | TimeoutException unavailable) {
            return null;
        } finally {
            if (read.cancel(false)) glHandler.removeCallbacks(read);
        }
    }

    private void drawLatestFrame() {
        if (closing || !powerInteractive) return;
        Generation generation = activeGeneration.get();
        if (generation == null || generation.frames.sequence == 0) return;
        SinkSlot slot = pickActiveSink();
        if (slot == null) return;
        Sink sink = slot.bound;
        if (!sink.output.eligible(generation.id, generation.lastFrameMs)) return;
        int rotation = generation.rotation;
        if (!DisplayRotationMatrix.needsRedraw(sink.lastDrawnGeneration == generation,
                sink.lastDrawnFrame, generation.frames.sequence, sink.lastDrawnRotation, rotation)) {
            return;
        }
        long now = System.nanoTime();
        long remaining = slot.frameIntervalNs - (now - sink.lastDrawNs);
        if (sink.lastDrawnGeneration != null && remaining > 0) {
            // 两个窗口只允许一个输出。限帧时排空仍照常进行，并保留一次重绘，避免遗漏最后一帧。
            if (!glHandler.hasCallbacks(redraw)) {
                glHandler.postDelayed(redraw, (remaining + 999_999L) / 1_000_000L);
            }
            return;
        }
        String code = SURFACE_FAILED;
        try {
            require(makeCurrent(sink.eglSurface));
            drawQuad(generation, sink, slot.sinkId, rotation);
            code = SWAP_FAILED;
            require(EGL14.eglSwapBuffers(display, sink.eglSurface));
            if (sink.lastDrawnGeneration == null) main.post(sink.swapped);
            sink.lastDrawNs = now;
            sink.lastDrawnGeneration = generation;
            sink.lastDrawnFrame = generation.frames.sequence;
            sink.lastDrawnRotation = rotation;
        } catch (RuntimeException failure) {
            logFailure(code);
            main.post(sink.failed);
            destroySink(slot, sink);
            // Activity 交换失败时，小窗也能接到缓存帧，无需等静态画面再次变化。
            if (slot == activitySink) glHandler.post(this::drawLatestFrame);
        }
    }

    private void drawQuad(Generation generation, Sink sink, int sinkId, int rotation) {
        generation.texture.getTransformMatrix(transform);
        DisplayRotationMatrix.compose(transform,
                DisplayRotationMatrix.effectiveRotation(sinkId, rotation), composite);
        GLES20.glViewport(0, 0, sink.width, sink.height);
        GLES20.glUseProgram(program);
        GLES20.glActiveTexture(GLES20.GL_TEXTURE0);
        GLES20.glBindTexture(OES, generation.textureName);
        GLES20.glUniform1i(textureLocation, 0);
        GLES20.glUniformMatrix4fv(transformLocation, 1, false, composite, 0);
        quad.position(0);
        GLES20.glVertexAttribPointer(positionLocation, 2, GLES20.GL_FLOAT, false, 16, quad);
        quad.position(2);
        GLES20.glVertexAttribPointer(texCoordLocation, 2, GLES20.GL_FLOAT, false, 16, quad);
        GLES20.glEnableVertexAttribArray(positionLocation);
        GLES20.glEnableVertexAttribArray(texCoordLocation);
        GLES20.glDrawArrays(GLES20.GL_TRIANGLE_STRIP, 0, 4);
        require(GLES20.glGetError() == GLES20.GL_NO_ERROR);
    }

    private SinkSlot pickActiveSink() {
        synchronized (sinkLock) {
            // 独立页在前台时独占输出。仅在其没有有效表面时才使用小窗。
            if (activitySink.bound != null && activitySink.bound == activitySink.requested) {
                return activitySink;
            }
            if (pipSink.bound != null && pipSink.bound == pipSink.requested) return pipSink;
            return null;
        }
    }

    private void syncSink(SinkSlot slot) {
        if (closing) return;
        synchronized (sinkLock) {
            if (slot.requested == slot.bound) return;
        }
        destroySink(slot, slot.bound);
        Sink sink;
        synchronized (sinkLock) {
            sink = slot.requested;
            if (closing || !available || sink == null || !failedSinks.isEmpty()) {
                if (sink != null) main.post(sink.failed);
                sink = null;
            } else {
                // EGL 创建可能正与 TextureView 销毁交错，先公布占用，再调用驱动。
                slot.bound = sink;
            }
        }
        if (sink != null) {
            try {
                sink.surface = new Surface(sink.texture);
                sink.eglSurface = EGL14.eglCreateWindowSurface(display, config, sink.surface,
                        new int[] { EGL14.EGL_NONE }, 0);
                require(!sink.eglSurface.equals(EGL14.EGL_NO_SURFACE));
            } catch (RuntimeException failure) {
                logFailure(SURFACE_FAILED);
                main.post(sink.failed);
                destroySink(slot, sink);
            }
        }
        drawLatestFrame();
    }

    private void destroySink(SinkSlot slot, Sink sink) {
        if (sink == null || slot.bound != sink) return;
        boolean eglReleased = true;
        if (!sink.eglSurface.equals(EGL14.EGL_NO_SURFACE)) {
            try {
                if (!makeCurrent(pbuffer)) {
                    logFailure(SURFACE_FAILED);
                    unbindContext();
                }
            } catch (RuntimeException failure) {
                logFailure(SURFACE_FAILED);
                eglReleased = false;
            }
            try {
                if (!EGL14.eglDestroySurface(display, sink.eglSurface)) {
                    logFailure(SURFACE_FAILED);
                    eglReleased = false;
                }
            } catch (RuntimeException failure) {
                logFailure(SURFACE_FAILED);
                eglReleased = false;
            }
        }
        if (eglReleased && sink.surface != null) runSafely(SURFACE_FAILED, sink.surface::release);
        final boolean releaseTexture;
        synchronized (sinkLock) {
            if (!eglReleased) failedSinks.put(sink.texture, sink);
            if (slot.requested == sink || (!eglReleased && slot.requested != null
                    && slot.requested.texture == sink.texture)) {
                slot.requested = null;
            }
            slot.bound = null;
            releaseTexture = sink.releaseTextureAfterDestroy && eglReleased;
            sink.swapped = sink.failed = null;
        }
        if (releaseTexture) runSafely(SURFACE_FAILED, sink.texture::release);
    }

    private void finishFailedSinks() {
        Map<SurfaceTexture, Sink> detached;
        synchronized (sinkLock) {
            detached = new IdentityHashMap<>(failedSinks);
            failedSinks.clear();
        }
        for (Sink sink : detached.values()) {
            if (sink.surface != null) runSafely(SURFACE_FAILED, sink.surface::release);
            if (sink.releaseTextureAfterDestroy) runSafely(SURFACE_FAILED, sink.texture::release);
        }
    }

    private void releaseGenerationResources(Generation generation) {
        runSafely(DRAIN_FAILED, () -> generation.texture.setOnFrameAvailableListener(null));
        runSafely(DRAIN_FAILED, () -> {
            if (generation.textureName == 0) return;
            require(makeCurrent(pbuffer));
            if (generation.attached) {
                // detach 成功时 Android 同时删除绑定的纹理名。
                generation.texture.detachFromGLContext();
            } else {
                GLES20.glDeleteTextures(1, new int[] { generation.textureName }, 0);
            }
        });
        generation.attached = false;
        runSafely(DRAIN_FAILED, generation.surface::release);
        runSafely(DRAIN_FAILED, generation.texture::release);
    }

    private boolean destroyEgl() {
        available = false;
        boolean terminated = true;
        if (!display.equals(EGL14.EGL_NO_DISPLAY)) {
            if (program != 0) {
                runSafely(SURFACE_FAILED, () -> {
                    require(makeCurrent(pbuffer));
                    thumbnails.release();
                    GLES20.glDeleteProgram(program);
                });
            }
            runSafely(SURFACE_FAILED, this::unbindContext);
            if (!pbuffer.equals(EGL14.EGL_NO_SURFACE)) {
                runSafely(SURFACE_FAILED, () -> require(EGL14.eglDestroySurface(display, pbuffer)));
            }
            // EGLDisplay 可能由重建后的渲染器共用，关闭本线程前重试摘除确切的窗口。
            for (Sink sink : failedSinks.values()) {
                terminated &= runSafely(SURFACE_FAILED, () -> require(
                        EGL14.eglDestroySurface(display, sink.eglSurface)
                                || EGL14.eglGetError() == EGL14.EGL_BAD_SURFACE));
            }
            if (!context.equals(EGL14.EGL_NO_CONTEXT)) {
                terminated &= runSafely(SURFACE_FAILED,
                        () -> require(EGL14.eglDestroyContext(display, context)));
            }
            terminated &= runSafely(SURFACE_FAILED, () -> require(EGL14.eglTerminate(display)));
            terminated &= runSafely(SURFACE_FAILED, () -> require(EGL14.eglReleaseThread()));
        }
        program = 0;
        pbuffer = EGL14.EGL_NO_SURFACE;
        context = EGL14.EGL_NO_CONTEXT;
        display = EGL14.EGL_NO_DISPLAY;
        return terminated;
    }

    private boolean makeCurrent(EGLSurface surface) {
        return EGL14.eglMakeCurrent(display, surface, surface, context);
    }

    private void unbindContext() {
        require(EGL14.eglMakeCurrent(display, EGL14.EGL_NO_SURFACE, EGL14.EGL_NO_SURFACE,
                EGL14.EGL_NO_CONTEXT));
    }

    private SinkSlot sinkSlot(int sinkId) {
        if (sinkId == SINK_ACTIVITY) return activitySink;
        if (sinkId == SINK_PIP) return pipSink;
        return null;
    }

    private boolean runSafely(String code, Runnable action) {
        try {
            action.run();
            return true;
        } catch (RuntimeException failure) {
            logFailure(code);
            return false;
        }
    }

    private void logFailure(String code) {
        if (loggedFailures.add(code)) {
            DiagnosticLog.event(DiagnosticLog.Event.PREVIEW_RENDERER_ERROR, null, code);
        }
    }

    private static void require(boolean success) {
        if (!success) throw new IllegalStateException();
    }

    static final class Generation {
        final Surface surface;
        private final String id;
        private final SurfaceTexture texture;
        private boolean attached;
        private int textureName;
        private final int width, height;
        private volatile int rotation;
        private volatile long lastFrameMs;
        private final VisualSample.Frames frames = new VisualSample.Frames();

        private Generation(String id, SurfaceTexture texture, Surface surface, int width, int height) {
            this.id = id;
            this.texture = texture;
            this.surface = surface;
            this.width = width;
            this.height = height;
        }
    }

    private static final class SinkSlot {
        final int sinkId;
        final long frameIntervalNs;
        // GL 线程写入 bound，UI 只在 sinkLock 内读取/标记销毁归属。
        Sink requested;
        Sink bound;

        SinkSlot(int sinkId, long frameIntervalNs) {
            this.sinkId = sinkId;
            this.frameIntervalNs = frameIntervalNs;
        }
    }

    private static final class Sink {
        final SurfaceTexture texture;
        final PreviewContentTracker.Output output;
        Runnable swapped, failed;
        Surface surface;
        EGLSurface eglSurface = EGL14.EGL_NO_SURFACE;
        boolean releaseTextureAfterDestroy;
        int width;
        int height;
        long lastDrawNs;
        Generation lastDrawnGeneration;
        long lastDrawnFrame = -1;
        int lastDrawnRotation = -1;

        Sink(SurfaceTexture texture, int width, int height, PreviewContentTracker.Output output,
                Runnable swapped, Runnable failed) {
            this.output = output;
            this.swapped = swapped;
            this.failed = failed;
            this.texture = texture;
            this.width = width;
            this.height = height;
        }
    }
}
