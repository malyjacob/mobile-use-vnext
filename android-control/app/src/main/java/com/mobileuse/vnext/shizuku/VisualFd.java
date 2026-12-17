package com.mobileuse.vnext.shizuku;

import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructPollfd;

import java.io.FileDescriptor;
import java.io.IOException;

/** Deadline-aware I/O for the visual pipe and its one-shot data socket. */
public final class VisualFd {
    private VisualFd() {}

    public static boolean peerOpen(FileDescriptor fd, boolean socket) {
        StructPollfd poll = new StructPollfd();
        poll.fd = fd;
        // The request is complete. On the socket any new byte or EOF cancels.
        // For a pipe writer, events=0 reports errors/hangup when its reader closes.
        poll.events = (short) (socket ? OsConstants.POLLIN : 0);
        try {
            return fd.valid() && Os.poll(new StructPollfd[] {poll}, 0) == 0;
        } catch (ErrnoException | RuntimeException failure) {
            return false;
        }
    }

    public static boolean write(FileDescriptor fd, byte[] bytes, VisualDeadline deadline)
            throws ErrnoException, IOException {
        if (!deadline.live()) return false;
        int flags = Os.fcntlInt(fd, OsConstants.F_GETFL, 0);
        Os.fcntlInt(fd, OsConstants.F_SETFL, flags | OsConstants.O_NONBLOCK);
        int offset = 0;
        while (offset < bytes.length) {
            if (!deadline.live()) return false;
            try {
                int count = Os.write(fd, bytes, offset, bytes.length - offset);
                if (count <= 0) return false;
                offset += count;
            } catch (ErrnoException error) {
                if (error.errno != OsConstants.EAGAIN) throw error;
                StructPollfd ready = new StructPollfd();
                ready.fd = fd;
                ready.events = (short) (OsConstants.POLLIN | OsConstants.POLLOUT);
                Os.poll(new StructPollfd[] {ready}, Math.min(5, deadline.remaining()));
            }
        }
        return true;
    }
}
