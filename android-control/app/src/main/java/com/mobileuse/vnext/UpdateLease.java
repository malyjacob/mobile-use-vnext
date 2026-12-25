package com.mobileuse.vnext;

/**
 * App-side delivery of an install request. Only the engine can grant it.
 * The same request object follows the heartbeat through the response callback.
 */
final class UpdateLease {
    enum Phase { FREE, REQUESTING, STOPPING, STOPPED, RELEASING }

    static final class Request {
        final String instance;
        final long seq;
        final String action;

        Request(String instance, long seq, String action) {
            this.instance = instance;
            this.seq = seq;
            this.action = action;
        }

        boolean accepts(String result) {
            return "refused".equals(result)
                    || ("prepare".equals(action) ? "held" : "released").equals(result);
        }
    }

    private Request request;
    private long sequence;
    private long deadline;
    private Phase phase = Phase.FREE;
    private boolean cancelled;

    static boolean abandonSession(boolean cancel, boolean committed, long verifiedCode, int target) {
        // Some OEM installers apply the APK in a second session, leaving our original one pending.
        // Only the caller's own session is eligible. It must also be gone on a second system query.
        return cancel || !committed || (target > 0 && verifiedCode >= target);
    }

    Phase phase() { return phase; }

    Request send() {
        return phase == Phase.REQUESTING || phase == Phase.RELEASING ? request : null;
    }

    void prepare(String instance, long now) {
        if (instance == null || phase != Phase.FREE || sequence == Long.MAX_VALUE)
            throw new IllegalStateException();
        request = new Request(instance, ++sequence, "prepare");
        deadline = now + 5000;
        phase = Phase.REQUESTING;
        cancelled = false;
    }

    void abort() {
        cancelled = true;
        if (phase == Phase.REQUESTING) release();
    }

    private void release() {
        request = new Request(request.instance, request.seq, "release");
        phase = Phase.RELEASING;
    }

    void receive(Request sent, String instance, String reply, long now, boolean eligible) {
        if (sent == null || request != sent || !sent.instance.equals(instance)) return;
        if (phase == Phase.RELEASING && "released".equals(reply)) {
            processGone();
        } else if (phase == Phase.REQUESTING) {
            if ("held".equals(reply) && eligible && now < deadline && !cancelled) {
                phase = Phase.STOPPING;
            } else {
                release();
            }
        }
    }

    // A release must not overtake an outstanding stop task, even on cancellation.
    boolean stopped(boolean bothExited) {
        if (phase != Phase.STOPPING) return false;
        if (!bothExited) {
            release();
            return false;
        }
        phase = Phase.STOPPED;
        return !cancelled;
    }

    void processGone() {
        phase = Phase.FREE;
        request = null;
    }
}
