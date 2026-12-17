package com.mobileuse.vnext.shizuku;

import java.util.concurrent.Callable;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.FutureTask;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.SynchronousQueue;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.BooleanSupplier;
import java.util.function.LongSupplier;

/** One visual round. No grace period, including when an uninterruptible Binder call outlives it. */
public final class VisualDeadline implements AutoCloseable {
    public static final int MAX_MS = 2000;
    private static final Runnable CLOSED = () -> {};
    private final AtomicReference<Runnable> cleanup = new AtomicReference<>();
    private final LongSupplier clock;
    private final BooleanSupplier connected;
    private final long until;

    public VisualDeadline(LongSupplier clock, BooleanSupplier connected, long until,
            long invitedAt, int timeoutMs) {
        if (timeoutMs < 1 || timeoutMs > MAX_MS || until <= 0) throw new IllegalArgumentException();
        this.clock = clock;
        this.connected = connected;
        this.until = Math.min(until, invitedAt + timeoutMs);
    }

    public static ThreadPoolExecutor worker(String name) {
        return new ThreadPoolExecutor(0, 1, 30, TimeUnit.SECONDS, new SynchronousQueue<>(), task -> {
            Thread t = new Thread(task, name);
            t.setDaemon(true);
            return t;
        });
    }

    public int remaining() {
        return cleanup.get() == CLOSED ? 0 : (int) Math.max(0, until - clock.getAsLong());
    }

    public boolean live() {
        return remaining() > 0 && connected.getAsBoolean();
    }

    /** If cancellation won the race, the registering thread releases its own resources. */
    public boolean onClose(Runnable action) {
        if (cleanup.compareAndSet(null, action)) return true;
        action.run();
        return false;
    }

    @Override public void close() {
        Runnable action = cleanup.getAndSet(CLOSED);
        if (action != null) action.run();
    }

    public <T> T call(ThreadPoolExecutor worker, Callable<T> operation) {
        if (!live()) return null;
        FutureTask<T> task = new FutureTask<>(() -> live() ? operation.call() : null);
        try {
            worker.execute(task);
            while (live()) {
                try {
                    // Wake immediately on completion. Check for peer EOF even during a stuck RPC.
                    T value = task.get(Math.min(5, remaining()), TimeUnit.MILLISECONDS);
                    return live() ? value : null;
                } catch (TimeoutException slice) {
                    // The absolute elapsed-realtime deadline still governs the next wait.
                }
            }
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
        } catch (RejectedExecutionException | ExecutionException failed) {
            // A previous physical call is still running, or this sample failed.
        } finally {
            // Never interrupt a Binder transaction. A running task retains the sole worker.
            task.cancel(false);
        }
        return null;
    }
}
