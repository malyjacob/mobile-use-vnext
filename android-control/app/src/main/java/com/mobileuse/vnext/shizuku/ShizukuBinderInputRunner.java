package com.mobileuse.vnext.shizuku;

/**
 * Pure-Java coordination of one direct {@code IBinder.shellCommand("input")}
 * call.
 *
 * <p>The worker thread reports every fact exactly once: a pre-dispatch
 * rejection, a call failure, a synchronous invoke return, or the asynchronous
 * {@code ResultReceiver} code. The caller waits for the pair "invoke returned
 * and result code received" because the shell command's result callback is an
 * asynchronous oneway transaction that may arrive just before or after
 * {@code invoke} returns.</p>
 *
 * <p>Every field write, every terminal predicate and every wait uses the same
 * private monitor, so a notification can never be lost between the predicate
 * check and {@code wait}. This class has no {@code android.*} dependency and is
 * exercised directly on the host JVM.</p>
 */
public final class ShizukuBinderInputRunner {

    /** Monotonic millisecond source supplied by the caller. */
    public interface Clock {
        long elapsedMillis();
    }

    /** The call certainly never crossed the remote execution boundary. */
    public static final int OUTCOME_PRE_DISPATCH_FAILED = 0;
    /** The remote call returned and delivered its result code. */
    public static final int OUTCOME_COMPLETED = 1;
    /** The call may have executed; it must never fall back to a process. */
    public static final int OUTCOME_CALL_FAILED = 2;
    /** The deadline expired before both terminal facts arrived. */
    public static final int OUTCOME_TIMED_OUT = 3;
    /** The waiting thread was interrupted. */
    public static final int OUTCOME_INTERRUPTED = 4;

    private final Object stateLock = new Object();
    private final Clock clock;

    private boolean preDispatchFailed;
    private boolean callFailed;
    private boolean invokeReturned;
    private boolean hasResultCode;
    private boolean completed;
    private boolean canceled;
    private long completedAtMillis;
    private int resultCode;

    public ShizukuBinderInputRunner(Clock clock) {
        if (clock == null) {
            throw new IllegalArgumentException("clock is required");
        }
        this.clock = clock;
    }

    /** Records a failure that provably happened before any remote execution. */
    public void onPreDispatchFailed() {
        synchronized (stateLock) {
            preDispatchFailed = true;
            stateLock.notifyAll();
        }
    }

    /** Records that the synchronous binder transaction returned normally. */
    public void onInvokeReturned() {
        synchronized (stateLock) {
            invokeReturned = true;
            markCompletionLocked();
            stateLock.notifyAll();
        }
    }

    /** Records a failure after the call may have reached the remote system. */
    public void onCallFailed() {
        synchronized (stateLock) {
            callFailed = true;
            stateLock.notifyAll();
        }
    }

    /** Records the asynchronous {@code ResultReceiver} exit code. */
    public void onResultCode(int code) {
        synchronized (stateLock) {
            hasResultCode = true;
            resultCode = code;
            markCompletionLocked();
            stateLock.notifyAll();
        }
    }

    private void markCompletionLocked() {
        if (!completed && invokeReturned && hasResultCode) {
            completed = true;
            completedAtMillis = clock.elapsedMillis();
        }
    }

    /**
     * Admits the remote invoke only while the waiter is still interested and
     * the deadline has not passed. A worker that lost its scheduling race with
     * the caller must not dispatch an input after a timeout or an interrupt.
     * It returns false when the call must not start.
     */
    public boolean beginInvoke(long deadlineMillis) {
        synchronized (stateLock) {
            if (canceled || preDispatchFailed || callFailed || invokeReturned) {
                return false;
            }
            if (deadlineMillis - clock.elapsedMillis() <= 0L) {
                preDispatchFailed = true;
                stateLock.notifyAll();
                return false;
            }
            return true;
        }
    }

    /**
     * Waits until the call is terminal or the supplied monotonic deadline
     * expires. The remaining time is recomputed on every iteration under the
     * same monitor, so a spurious wakeup cannot spin past the deadline. Success
     * requires both facts to have arrived no later than the deadline, even when
     * the waiting thread wakes up late.
     */
    public int awaitTerminal(long deadlineMillis) {
        synchronized (stateLock) {
            while (true) {
                if (preDispatchFailed) {
                    return OUTCOME_PRE_DISPATCH_FAILED;
                }
                if (callFailed) {
                    return OUTCOME_CALL_FAILED;
                }
                if (completed) {
                    if (completedAtMillis <= deadlineMillis) {
                        return OUTCOME_COMPLETED;
                    }
                    canceled = true;
                    return OUTCOME_TIMED_OUT;
                }
                long remaining = deadlineMillis - clock.elapsedMillis();
                if (remaining <= 0L) {
                    canceled = true;
                    return OUTCOME_TIMED_OUT;
                }
                try {
                    stateLock.wait(remaining);
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    canceled = true;
                    return OUTCOME_INTERRUPTED;
                }
            }
        }
    }

    /** The received result code. It is meaningful only after COMPLETED. */
    public int resultCode() {
        synchronized (stateLock) {
            return resultCode;
        }
    }

    /**
     * Maps a shell command result code to the same 0..255 exit code a real
     * process would report: zero stays zero, every other value keeps its POSIX
     * low 8 bits, and a value whose low bits are zero becomes 1.
     */
    public static int normalizeShellExitCode(int resultCode) {
        if (resultCode == 0) {
            return 0;
        }
        int code = resultCode & 0xff;
        return code == 0 ? 1 : code;
    }
}
