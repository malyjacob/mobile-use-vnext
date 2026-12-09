package com.mobileuse.vnext.shizuku;

/**
 * Pure-Java coordination of one direct {@code IBinder.shellCommand} call with
 * two output streams.
 *
 * <p>Every fact is reported exactly once by the worker or a drain: a
 * pre-dispatch rejection, a call failure, a synchronous invoke return, the
 * asynchronous {@code ResultReceiver} code and each stream's terminal state.
 * The caller's wait evaluates one terminal predicate under the same monitor, so
 * a wakeup can never be lost between the check and {@code wait} and no stream
 * can leave the wait hanging.</p>
 *
 * <p>This class has no {@code android.*} dependency and is exercised directly
 * on the host JVM. A mutating call that may have reached the remote system is
 * never reported as fallback-eligible, even when both streams stayed empty.</p>
 */
public final class ShizukuBinderCommandRunner {

    /** Monotonic millisecond source supplied by the caller. */
    public interface Clock {
        long elapsedMillis();
    }

    /** The call completed and both streams ended cleanly before the deadline. */
    public static final int OUTCOME_COMPLETED = 0;
    /** The call certainly never crossed the remote execution boundary. */
    public static final int OUTCOME_PRE_DISPATCH_FAILED = 1;
    /** A read-only call provably wrote nothing before it failed. */
    public static final int OUTCOME_READONLY_FALLBACK = 2;
    /** The call may have executed, or a stream failed. */
    public static final int OUTCOME_CALL_FAILED = 3;
    /** At least one stream exceeded its limit. */
    public static final int OUTCOME_OVERFLOW = 4;
    /** The deadline expired before every terminal fact arrived in time. */
    public static final int OUTCOME_TIMED_OUT = 5;
    /** The waiting thread was interrupted. */
    public static final int OUTCOME_INTERRUPTED = 6;

    private final Object stateLock = new Object();
    private final Clock clock;

    private boolean preDispatchFailed;
    private boolean callFailed;
    private boolean invokeReturned;
    private boolean hasResultCode;
    private boolean stdoutDone;
    private boolean stderrDone;
    private boolean stdoutFailed;
    private boolean stderrFailed;
    private boolean stdoutWriteAttempted;
    private boolean stderrWriteAttempted;
    private boolean overflow;
    private boolean canceled;
    private long invokeReturnedAtMillis;
    private long resultCodeAtMillis;
    private long stdoutDoneAtMillis;
    private long stderrDoneAtMillis;
    private int resultCode;

    public ShizukuBinderCommandRunner(Clock clock) {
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
            invokeReturnedAtMillis = clock.elapsedMillis();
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
            if (!hasResultCode) {
                hasResultCode = true;
                resultCode = code;
                resultCodeAtMillis = clock.elapsedMillis();
            }
            stateLock.notifyAll();
        }
    }

    /** Records one output stream's terminal state. */
    public void onStdoutDone(boolean failed, boolean streamOverflow, boolean writeAttempted) {
        synchronized (stateLock) {
            stdoutDone = true;
            stdoutFailed |= failed;
            stdoutWriteAttempted |= writeAttempted;
            overflow |= streamOverflow;
            stdoutDoneAtMillis = clock.elapsedMillis();
            stateLock.notifyAll();
        }
    }

    /** Records the other output stream's terminal state. */
    public void onStderrDone(boolean failed, boolean streamOverflow, boolean writeAttempted) {
        synchronized (stateLock) {
            stderrDone = true;
            stderrFailed |= failed;
            stderrWriteAttempted |= writeAttempted;
            overflow |= streamOverflow;
            stderrDoneAtMillis = clock.elapsedMillis();
            stateLock.notifyAll();
        }
    }

    /**
     * Records a stream overflow while the other stream may still be reading.
     * Overflow is terminal by itself and outranks every other outcome.
     */
    public void onOverflow() {
        synchronized (stateLock) {
            overflow = true;
            stateLock.notifyAll();
        }
    }

    /**
     * Admits the remote invoke only while the waiter is interested and the
     * deadline has not passed. A worker that lost its scheduling race with the
     * caller must not start a command after a timeout or an interrupt.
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
     * Waits for one terminal fact. {@code mutating} forbids the read-only
     * fallback classification; a mutating call that crossed the remote boundary
     * is always CALL_FAILED.
     */
    public int awaitTerminal(long deadlineMillis, boolean mutating) {
        synchronized (stateLock) {
            while (true) {
                if (overflow) {
                    canceled = true;
                    return OUTCOME_OVERFLOW;
                }
                if (callFailed && mutating) {
                    // A write may already have executed; never wait for the
                    // streams and never fall back.
                    canceled = true;
                    return OUTCOME_CALL_FAILED;
                }
                if (invokeReturned && hasResultCode && stdoutDone && stderrDone) {
                    boolean onTime = invokeReturnedAtMillis <= deadlineMillis
                            && resultCodeAtMillis <= deadlineMillis
                            && stdoutDoneAtMillis <= deadlineMillis
                            && stderrDoneAtMillis <= deadlineMillis;
                    canceled = true;
                    if (!onTime) {
                        return OUTCOME_TIMED_OUT;
                    }
                    if (stdoutFailed || stderrFailed) {
                        return OUTCOME_CALL_FAILED;
                    }
                    return OUTCOME_COMPLETED;
                }
                if (preDispatchFailed && stdoutDone && stderrDone) {
                    boolean clean = !stdoutFailed && !stderrFailed
                            && !stdoutWriteAttempted && !stderrWriteAttempted
                            && !overflow && clock.elapsedMillis() < deadlineMillis;
                    canceled = true;
                    return clean ? OUTCOME_PRE_DISPATCH_FAILED : OUTCOME_CALL_FAILED;
                }
                if (callFailed && !mutating && stdoutDone && stderrDone) {
                    boolean clean = !stdoutFailed && !stderrFailed
                            && !stdoutWriteAttempted && !stderrWriteAttempted
                            && !overflow && clock.elapsedMillis() < deadlineMillis;
                    canceled = true;
                    return clean ? OUTCOME_READONLY_FALLBACK : OUTCOME_CALL_FAILED;
                }
                long remaining = deadlineMillis - clock.elapsedMillis();
                if (remaining <= 0L) {
                    canceled = true;
                    return OUTCOME_TIMED_OUT;
                }
                try {
                    stateLock.wait(remaining);
                } catch (InterruptedException interrupted) {
                    // The worker must see the closed admission before the
                    // interrupt flag is restored for the caller.
                    canceled = true;
                    Thread.currentThread().interrupt();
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
        return ShizukuBinderInputRunner.normalizeShellExitCode(resultCode);
    }
}
