package com.mobileuse.vnext;

/**
 * Bounded follow-up state machine that wakes the control sync immediately after
 * a prepared virtual display becomes visible to the Go service.
 *
 * <p>Every follow-up is bound to a generation, the control command epoch and
 * the prepared create command. A superseded generation, a STOP, a service
 * instance change, a delivered command or a failed request cancels the pending
 * callbacks. The scheduler itself never performs network or device work; the
 * host only posts one loopback sync request. The class has no {@code android.*}
 * dependency and is exercised directly on the host JVM.</p>
 */
final class DisplaySyncWakeScheduler {

    /** Fixed follow-up delays after the immediate wake. */
    static final long[] DEFAULT_DELAYS_MS = {25L, 75L};

    interface Host {
        void postDelayed(long delayMs, Runnable task);

        void cancel(Runnable task);

        void requestImmediateSync();
    }

    interface State {
        boolean active();

        boolean stopPending();

        boolean foreground();

        boolean destroyed();

        long commandEpoch();
    }

    private final Host host;
    private final State state;
    private final long[] delays;
    private long wakeGen;
    private String wakeCommandId;
    private long wakeEpoch;
    private int step;
    private Runnable pending;
    private long pendingGen;
    private long pendingCommandEpoch;

    DisplaySyncWakeScheduler(Host host, State state) {
        this(host, state, DEFAULT_DELAYS_MS);
    }

    DisplaySyncWakeScheduler(Host host, State state, long[] delays) {
        if (host == null || state == null) {
            throw new IllegalArgumentException("host and state are required");
        }
        this.host = host;
        this.state = state;
        this.delays = delays.clone();
    }

    /**
     * Starts one wake cycle for a prepared display. The caller has already
     * proved that this preparation belongs to the live control generation.
     */
    void onPrepared(String commandId, long epoch) {
        if (commandId == null || commandId.isEmpty()) {
            return;
        }
        cancelPending();
        wakeGen++;
        wakeCommandId = commandId;
        wakeEpoch = epoch;
        step = 0;
        host.requestImmediateSync();
    }

    /**
     * Consumes one sync response. Only the response of the current wake epoch
     * may trigger a follow-up. A response that already carried or executed the
     * prepared command, an instance change or a STOP ends the cycle.
     */
    void onSyncCompleted(long epoch, Iterable<String> deliveredCommandIds,
            Iterable<String> executedCommandIds, boolean instanceChanged, boolean stopPending) {
        if (wakeCommandId == null || epoch != wakeEpoch) {
            return;
        }
        if (instanceChanged || stopPending
                || contains(deliveredCommandIds) || contains(executedCommandIds)) {
            invalidate();
            return;
        }
        if (step >= delays.length) {
            // Exhaustion is a terminal cycle state; cancel any callback that a
            // coalesced request could have left queued.
            invalidate();
            return;
        }
        // Only one follow-up may be queued. A newer response supersedes the
        // previous timer instead of leaving both alive.
        cancelPending();
        final long tokenGen = wakeGen;
        final long tokenEpoch = state.commandEpoch();
        Runnable task = new Runnable() {
            @Override
            public void run() {
                // A canceled or superseded callback is no longer the active
                // timer and must not wake. This runs on the main thread.
                if (pending != this) {
                    return;
                }
                pending = null;
                if (wakeCommandId == null || tokenGen != wakeGen
                        || tokenEpoch != state.commandEpoch()
                        || !state.active() || state.stopPending()
                        || !state.foreground() || state.destroyed()) {
                    return;
                }
                host.requestImmediateSync();
            }
        };
        pending = task;
        pendingGen = tokenGen;
        pendingCommandEpoch = tokenEpoch;
        host.postDelayed(delays[step], task);
        step++;
    }

    /**
     * A failed sync of the matching wake epoch returns the flow to the ordinary
     * one-second tick; a stale epoch does not cancel a newer wake cycle.
     */
    void onSyncFailed(long epoch) {
        if (wakeCommandId != null && epoch == wakeEpoch) {
            invalidate();
        }
    }

    void onStopRequested() {
        invalidate();
    }

    void onInstanceChanged() {
        invalidate();
    }

    void onForegroundStopped() {
        invalidate();
    }

    void onDestroy() {
        invalidate();
    }

    private boolean contains(Iterable<String> commands) {
        if (commands == null || wakeCommandId == null) {
            return false;
        }
        for (String command : commands) {
            if (wakeCommandId.equals(command)) {
                return true;
            }
        }
        return false;
    }

    /** Cancels every pending callback and forgets the active command. */
    private void invalidate() {
        wakeGen++;
        cancelPending();
        wakeCommandId = null;
        step = 0;
    }

    private void cancelPending() {
        if (pending == null) {
            return;
        }
        Runnable task = pending;
        pending = null;
        host.cancel(task);
    }

    /** Test-visible snapshot of the active cycle; production never reads it. */
    boolean hasActiveWake() {
        return wakeCommandId != null;
    }

    long generation() {
        return wakeGen;
    }

    long pendingGeneration() {
        return pendingGen;
    }

    long pendingCommandEpoch() {
        return pendingCommandEpoch;
    }
}
