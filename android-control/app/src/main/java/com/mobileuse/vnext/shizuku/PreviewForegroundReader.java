package com.mobileuse.vnext.shizuku;

import android.os.Binder;
import android.os.IBinder;
import android.os.ParcelFileDescriptor;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructPollfd;

import java.io.FileDescriptor;
import java.io.IOException;
import java.net.Socket;

/** Direct fixed activity dump. The HTTP worker drains while a separate worker calls Binder. */
final class PreviewForegroundReader {
    private static final ShizukuServiceRules.BinderDumpSpec ACTIVITIES =
            ShizukuServiceRules.resolveBinderDumpSpec("dumpsys activity activities");

    private PreviewForegroundReader() {}

    static String read(Socket peer, PreviewForeground.Query query) {
        try (ParcelFileDescriptor socket = ParcelFileDescriptor.fromSocket(peer)) {
            if (socket == null || SystemClock.elapsedRealtime() >= query.until
                    || !VisualFd.peerOpen(socket.getFileDescriptor(), true)) {
                return PreviewForeground.UNKNOWN;
            }
            ParcelFileDescriptor[] pipe = ParcelFileDescriptor.createPipe();
            try (ParcelFileDescriptor reader = pipe[0]) {
                Dump dump = new Dump(pipe[1], query.until);
                if (!PreviewForeground.dispatch(dump)) {
                    pipe[1].close();
                    return PreviewForeground.UNKNOWN;
                }
                try {
                    return drain(socket.getFileDescriptor(), reader.getFileDescriptor(), dump, query);
                } finally {
                    // Only the Binder task may close its writer. Closing our
                    // reader makes further writes fail even if the call outlives us.
                    dump.cancelled = true;
                }
            }
        } catch (IOException | ErrnoException | RuntimeException failure) {
            return PreviewForeground.UNKNOWN;
        }
    }

    private static String drain(FileDescriptor peer, FileDescriptor reader,
            Dump dump, PreviewForeground.Query query) throws IOException, ErrnoException {
        StructPollfd socket = readable(peer);
        StructPollfd pipe = readable(reader);
        StructPollfd[] fds = {socket, pipe};
        PreviewForeground.Parser parser = new PreviewForeground.Parser(query.display);
        byte[] buffer = new byte[16384];
        while (true) {
            long remaining = query.until - SystemClock.elapsedRealtime();
            if (remaining <= 0 || Os.poll(fds, (int) remaining) <= 0
                    || socket.revents != 0 || SystemClock.elapsedRealtime() >= query.until
                    || (pipe.revents & (OsConstants.POLLERR | OsConstants.POLLNVAL)) != 0
                    || (pipe.revents & (OsConstants.POLLIN | OsConstants.POLLHUP)) == 0) {
                return PreviewForeground.UNKNOWN;
            }
            // POLLHUP can arrive with unread data. Only a read of zero proves EOF.
            int count = Os.read(reader, buffer, 0, buffer.length);
            if (count == 0) return parser.finish(dump.completed && VisualFd.peerOpen(peer, true));
            if (count < 0 || !parser.accept(buffer, count)) return PreviewForeground.UNKNOWN;
        }
    }

    private static StructPollfd readable(FileDescriptor fd) {
        StructPollfd poll = new StructPollfd();
        poll.fd = fd;
        poll.events = (short) OsConstants.POLLIN;
        return poll;
    }

    private static final class Dump implements Runnable {
        private final ParcelFileDescriptor writer;
        private final long until;
        volatile boolean cancelled;
        volatile boolean completed;

        Dump(ParcelFileDescriptor writer, long until) {
            this.writer = writer;
            this.until = until;
        }

        @Override public void run() {
            long identity = Binder.clearCallingIdentity();
            try (ParcelFileDescriptor output = writer) {
                if (cancelled || SystemClock.elapsedRealtime() >= until) return;
                IBinder binder = (IBinder) Class.forName("android.os.ServiceManager")
                        .getMethod("getService", String.class).invoke(null, ACTIVITIES.serviceName);
                if (binder == null || cancelled || SystemClock.elapsedRealtime() >= until) return;
                binder.dump(output.getFileDescriptor(), ACTIVITIES.args());
                completed = true;
            } catch (Exception failure) {
                // No command fallback, raw error, or partial result.
            } finally {
                Binder.restoreCallingIdentity(identity);
            }
        }
    }
}
