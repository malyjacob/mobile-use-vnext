package com.mobileuse.vnext;

import java.io.ByteArrayOutputStream;
import java.io.Closeable;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.security.MessageDigest;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.ScheduledThreadPoolExecutor;
import java.util.concurrent.TimeUnit;

/**
 * One deadline across redirects, reads and checks. Cancelling from JobService
 * must not block its main thread on disconnect() or closing a network stream.
 */
final class UpdateTransfer implements AutoCloseable {
    private static final ScheduledThreadPoolExecutor TIMER = new ScheduledThreadPoolExecutor(2, task -> {
        Thread thread = new Thread(task, "update-timeout");
        thread.setDaemon(true);
        return thread;
    });

    static {
        TIMER.setRemoveOnCancelPolicy(true);
    }

    interface Progress {
        void onBytes(long count);
    }

    private final long end;
    private final ScheduledFuture<?> timer;
    private volatile String failure;
    private volatile HttpURLConnection current;
    private volatile Closeable stream;

    UpdateTransfer(long remainingMs) {
        end = System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(remainingMs);
        timer = TIMER.schedule(() -> stop("timeout"), remainingMs, TimeUnit.MILLISECONDS);
    }

    void check() throws UpdateFailure {
        if (failure != null) throw new UpdateFailure(failure);
        if (System.nanoTime() - end >= 0) throw new UpdateFailure("timeout");
    }

    int timeout(int maximum) throws UpdateFailure {
        check();
        return (int) Math.max(1L, Math.min(maximum, TimeUnit.NANOSECONDS.toMillis(end - System.nanoTime())));
    }

    void connect(HttpURLConnection connection) throws UpdateFailure {
        current = connection;
        check();
    }

    void watch(InputStream input) throws UpdateFailure {
        stream = input;
        check();
    }

    void cancel() {
        stop("cancelled");
    }

    private synchronized void stop(String reason) {
        if (failure != null) return;
        failure = reason;
        HttpURLConnection connection = current;
        Closeable input = stream;
        TIMER.execute(() -> {
            if (connection != null) connection.disconnect();
            if (input != null) {
                try { input.close(); } catch (IOException ignored) {}
            }
        });
    }

    @Override public void close() {
        timer.cancel(false);
        stream = null;
        current = null;
    }

    byte[] metadata(InputStream input, int limit) throws IOException {
        watch(input);
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] buffer = new byte[8192];
        int count;
        while ((count = input.read(buffer)) != -1) {
            check();
            UpdateFailure.require(count <= limit - out.size());
            out.write(buffer, 0, count);
        }
        check();
        return out.toByteArray();
    }

    /** A null output rechecks an existing file without copying it into memory. */
    static void copy(InputStream input, OutputStream output, UpdateRelease release,
            UpdateTransfer transfer, Progress progress) throws IOException {
        MessageDigest digest = UpdateDownloadLogic.sha256();
        byte[] buffer = new byte[65536];
        long total = 0;
        if (transfer != null) transfer.watch(input);
        int count;
        while ((count = input.read(buffer)) != -1) {
            if (transfer != null) transfer.check();
            total += count;
            if (total > release.bytes) throw new UpdateFailure("verify");
            digest.update(buffer, 0, count);
            if (output != null) {
                try { output.write(buffer, 0, count); }
                catch (IOException unavailable) { throw new UpdateFailure("space"); }
            }
            if (progress != null) progress.onBytes(total);
        }
        if (transfer != null) transfer.check();
        if (total != release.bytes || !release.sha256.equals(UpdateDownloadLogic.hex(digest.digest()))) {
            throw new UpdateFailure("verify");
        }
    }
}
