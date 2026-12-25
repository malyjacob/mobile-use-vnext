package com.mobileuse.vnext;

import android.graphics.SurfaceTexture;
import android.os.SystemClock;
import android.view.TextureView;
import android.widget.FrameLayout;

/** Each output has its own fresh TextureView. Only qualified frames can ever enter its queue. */
final class PreviewCanvas implements TextureView.SurfaceTextureListener {
    private final int sink;
    private final PreviewContentTracker tracker;
    private final PreviewStandbyView standby;
    private TextureView canvas;
    private VirtualDisplayRenderer renderer;
    private VirtualDisplayRenderer textureOwner;
    private PreviewContentTracker.Output output;
    private SurfaceTexture requested;
    private String generation;
    private boolean dark;
    private long retryAfter;
    private long scheduled;
    private final Runnable timeout = () -> {
        scheduled = 0;
        refresh();
    };

    PreviewCanvas(int sink, PreviewContentTracker tracker, TextureView canvas,
            PreviewStandbyView standby) {
        this.sink = sink;
        this.tracker = tracker;
        this.canvas = canvas;
        this.standby = standby;
        canvas.setOpaque(true);
        canvas.setSurfaceTextureListener(this);
    }

    void render(VirtualDisplayRenderer current, String generation, boolean dark) {
        if (renderer != current || !generation.equals(this.generation)) stop();
        renderer = current;
        this.generation = generation;
        this.dark = dark;
        refresh();
    }

    void stop() {
        standby.show(PreviewContentTracker.Stage.PREPARING, dark, false);
        clearSink();
        generation = null;
        renderer = null;
    }

    private void refresh() {
        if (generation == null) return;
        long now = SystemClock.elapsedRealtime();
        boolean gpu = renderer != null && renderer.hasGeneration(generation);
        if (!tracker.matches(output) || !gpu || (output.failed && now >= retryAfter)) {
            if (output != null) clearSink();
            if (gpu) output = tracker.bind(now);
        }
        if (requested != null && output != null && output.awaitingTimestamp()) {
            output.recheckTimestamp(requested.getTimestamp());
        }
        PreviewContentTracker.Stage stage = tracker.stage(output, gpu, now);
        long deadline = stage == PreviewContentTracker.Stage.PREPARING ? tracker.prepareUntil(output) : 0;
        if (deadline != scheduled) {
            standby.removeCallbacks(timeout);
            scheduled = deadline;
            if (deadline > now) standby.postDelayed(timeout, deadline - now);
        }
        // Seal in this same UI turn, before any replacement texture is bound. A newer
        // empty watermark retires the previous output without restarting the standby UI.
        standby.show(stage, dark, output != null);
        if (output == null || requested != null || !tracker.wantsTexture(output)) return;
        if (textureOwner != null) replaceCanvas(textureOwner);
        if (!canvas.isAvailable() || canvas.getWidth() <= 0 || canvas.getHeight() <= 0) return;
        textureOwner = renderer;
        requested = canvas.getSurfaceTexture();
        PreviewContentTracker.Output bound = output;
        renderer.setSink(sink, requested, canvas.getWidth(), canvas.getHeight(), bound, () -> {
            if (bound != output) return;
            bound.swapped();
            refresh();
        }, () -> {
            if (bound != output) return;
            bound.failed = true;
            retryAfter = SystemClock.elapsedRealtime() + 2_000;
            refresh();
        });
    }

    private void replaceCanvas(VirtualDisplayRenderer previous) {
        TextureView oldCanvas = canvas;
        oldCanvas.setSurfaceTextureListener(new TextureView.SurfaceTextureListener() {
            @Override public void onSurfaceTextureAvailable(SurfaceTexture texture, int w, int h) {}
            @Override public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int w, int h) {}
            @Override public void onSurfaceTextureUpdated(SurfaceTexture texture) {}
            @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
                return previous.clearSinkAndRelease(sink, texture);
            }
        });
        textureOwner = null;
        canvas = new TextureView(oldCanvas.getContext());
        canvas.setId(oldCanvas.getId());
        canvas.setImportantForAccessibility(oldCanvas.getImportantForAccessibility());
        canvas.setOpaque(true);
        canvas.setSurfaceTextureListener(this);
        FrameLayout frame = (FrameLayout) oldCanvas.getParent();
        FrameLayout.LayoutParams layout = (FrameLayout.LayoutParams) oldCanvas.getLayoutParams();
        int index = frame.indexOfChild(oldCanvas);
        frame.removeView(oldCanvas);
        frame.addView(canvas, index >= 0 ? index : 0, layout);
    }

    private void clearSink() {
        if (scheduled != 0) {
            standby.removeCallbacks(timeout);
            scheduled = 0;
        }
        tracker.detach(output);
        output = null;
        if (requested != null) textureOwner.clearSink(sink, requested);
        requested = null;
    }

    @Override public void onSurfaceTextureAvailable(SurfaceTexture texture, int width, int height) {
        refresh();
    }

    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int width, int height) {
        if (texture == requested) textureOwner.resizeSink(sink, texture, width, height);
        else refresh();
    }

    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
        standby.show(PreviewContentTracker.Stage.PREPARING, dark, false);
        clearSink();
        VirtualDisplayRenderer previous = textureOwner;
        textureOwner = null;
        return previous == null || previous.clearSinkAndRelease(sink, texture);
    }

    @Override public void onSurfaceTextureUpdated(SurfaceTexture texture) {
        if (texture != requested || output == null || !output.needsUpdate()) return;
        PreviewContentTracker.Output bound = output;
        boolean first = !bound.awaitingTimestamp();
        bound.updated(texture.getTimestamp());
        if (!bound.needsUpdate()) {
            refresh();
        } else if (first) {
            // A static page may send only this callback, before the render thread
            // latches its buffer. Recheck once next frame, then on existing syncs.
            canvas.postOnAnimation(() -> {
                if (bound == output && texture == requested && bound.awaitingTimestamp()) refresh();
            });
        }
    }
}
