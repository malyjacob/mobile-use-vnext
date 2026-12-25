package com.mobileuse.vnext;

/** Main-thread preview state, independent of control revisions and public observations.
 * The GL thread only reads the immutable identity and empty watermark of its Output. */
final class PreviewContentTracker {
    enum Stage { PREPARING, EMPTY, LIVE, ERROR }
    private static final long FRESH_MS = 2_000;
    private static final long PREPARE_MS = 3_000;

    /** Identity is by reference. Even hide/show within a single millisecond starts a new window. */
    static final class Window {
        final long sinceMs;
        final String generation;

        Window(long now, String generation) {
            sinceMs = now;
            this.generation = generation;
        }
    }

    static final class Output {
        private final Window window;
        private final long boundary;
        private boolean swapped;
        private boolean updateSeen;
        private boolean updated;
        private boolean live;
        private boolean detached;
        boolean failed;
        private long preparingSince;

        private Output(Window window, long boundary, long now) {
            this.window = window;
            this.boundary = boundary;
            preparingSince = now;
        }

        boolean eligible(String generation, long frameMs) {
            return window.generation.equals(generation) && frameMs > boundary;
        }

        void swapped() { swapped = true; }
        void updated(long timestamp) {
            updateSeen = true;
            recheckTimestamp(timestamp);
        }
        void recheckTimestamp(long timestamp) {
            if (awaitingTimestamp() && timestamp > 0) updated = true;
        }
        boolean awaitingTimestamp() { return updateSeen && !updated && !detached; }
        boolean needsUpdate() { return !updated && !detached; }
    }

    private Window window;
    private int displayId;
    private String generation;
    private PreviewContent latest;
    private PreviewContent current;
    private long validUntil;
    private boolean active;
    private long activatedAt;
    private boolean empty;
    private Output live;

    void hide() {
        window = null;
        validUntil = 0;
        current = null;
        live = null;
        empty = false;
        active = false;
    }

    Window visible(int id, String epoch, boolean activated, long now, long freshUntil) {
        if (id != displayId || !epoch.equals(generation)) {
            hide();
            displayId = id;
            generation = epoch;
            latest = null;
        }
        if (now >= validUntil) hide();
        if (window == null) window = new Window(now, epoch);
        validUntil = freshUntil;
        if (!active && activated) activatedAt = now;
        active = activated;
        return window;
    }

    /** Return true when the HUD must discard the previous active paths before this sync. */
    boolean accept(Window sent, PreviewContent next, long now) {
        if (sent == null || sent != window || now >= validUntil) return false;
        if (next == null || next.displayId != displayId || !generation.equals(next.generation)
                || next.sampledAtMs > now || next.emptyAtMs > now || !next.follows(latest)) {
            current = null;
            return false;
        }
        boolean advanced = next.emptyAtMs > boundary();
        if (advanced) {
            live = null;
            empty = false;
        }
        current = latest = next;
        if ("empty".equals(next.state)) {
            empty = next.sampledAtMs >= window.sinceMs;
            live = null;
        } else if ("present".equals(next.state)) {
            empty = false;
        }
        return advanced;
    }

    private long boundary() {
        return latest == null ? 0 : latest.emptyAtMs;
    }

    Output bind(long now) {
        return window == null ? null : new Output(window, boundary(), now);
    }

    boolean matches(Output out) {
        return out != null && !out.detached && out.window == window && out.boundary == boundary();
    }

    void detach(Output out) {
        if (out != null) out.detached = true;
        if (live == out) live = null;
    }

    boolean showingLive() {
        return live != null && !live.failed;
    }

    boolean wantsTexture(Output out) {
        return matches(out) && active && !empty && !out.failed
                && (out.live || current != null && "present".equals(current.state));
    }

    long prepareUntil(Output out) {
        return active && matches(out) && out.preparingSince != 0
                ? Math.max(activatedAt, out.preparingSince) + PREPARE_MS : 0;
    }

    Stage stage(Output out, boolean gpu, long now) {
        if (now >= validUntil || !gpu || (matches(out) && out.failed)) {
            if (live == out) live = null;
            return Stage.ERROR;
        }
        if (!active || !matches(out)) {
            if (out != null) out.preparingSince = now;
            return Stage.PREPARING;
        }
        if (empty) {
            out.preparingSince = 0;
            return Stage.EMPTY;
        }
        if (out.live || (out.swapped && out.updated && current != null
                && "present".equals(current.state) && current.sampledAtMs >= window.sinceMs
                && now >= current.sampledAtMs && now - current.sampledAtMs < FRESH_MS)) {
            out.live = true;
            live = out;
            return Stage.LIVE;
        }
        if (out.preparingSince == 0) out.preparingSince = now;
        return now >= prepareUntil(out) ? Stage.ERROR : Stage.PREPARING;
    }
}
