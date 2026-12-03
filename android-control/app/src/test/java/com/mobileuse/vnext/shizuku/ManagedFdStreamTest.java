package com.mobileuse.vnext.shizuku;

import java.io.Closeable;
import java.io.FileDescriptor;
import java.io.IOException;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * Pure JVM tests for {@link ManagedFdStream}.
 *
 * <p>The first test reproduces the historical leak shape: wrap a raw
 * descriptor in a non-owning Java stream, drop the raw reference, then close
 * the stream. The descriptor stays open. The remaining tests prove that the
 * ownership helper closes the stream and the raw descriptor exactly once,
 * including failure paths.
 */
public final class ManagedFdStreamTest {

    public static void main(String[] args) throws Exception {
        testLegacyWrapperLeak();
        testAdoptClosesStreamThenDescriptorOnce();
        testStreamCloseFailureStillClosesDescriptor();
        testStreamRuntimeFailureStillClosesDescriptor();
        testCloseDescriptorQuietlySwallowsFailure();
        testAdoptRejectsNulls();
        testRepeatedCyclesLeaveNoOpenDescriptor();
        System.out.println("ManagedFdStreamTest passed");
    }

    private static void testLegacyWrapperLeak() {
        FakeFdOps ops = new FakeFdOps();
        int leaked = 0;
        for (int i = 0; i < 10; i++) {
            FileDescriptor descriptor = ops.open();
            NonOwningStream stream = new NonOwningStream(ops);
            descriptor = null;
            closeQuietly(stream);
            leaked++;
        }
        check(ops.activeCount() == leaked,
                "legacy non-owning wrapper must leave the descriptor open");
        check(ops.closeCount == 0, "legacy path must never close the raw descriptor");

        // The helper is the only repair path once the raw reference is gone.
        for (FileDescriptor descriptor : ops.snapshotActive()) {
            ManagedFdStream.closeDescriptorQuietly(descriptor, ops);
        }
        check(ops.activeCount() == 0, "explicit descriptor close must drain the leak");
        check(ops.closeCount == leaked, "every leaked descriptor closes exactly once");
    }

    private static void testAdoptClosesStreamThenDescriptorOnce() throws IOException {
        FakeFdOps ops = new FakeFdOps();
        FileDescriptor descriptor = ops.open();
        TrackedStream stream = new TrackedStream(ops, false);
        ManagedFdStream<TrackedStream> owned =
                ManagedFdStream.adopt(descriptor, stream, ops);
        check(owned.stream() == stream, "adopt keeps the caller's stream");
        check(!owned.isClosed(), "new ownership is open");

        owned.closeStreamAndDescriptor();
        check(owned.isClosed(), "closure marks ownership closed");
        check(ops.activeCount() == 0, "descriptor closes with the stream");
        check(ops.closeCount == 1, "descriptor closes exactly once");
        check(stream.closeCount == 1, "stream closes exactly once");
        check(ops.closeOrder.size() == 2
                        && "stream".equals(ops.closeOrder.get(0))
                        && "descriptor".equals(ops.closeOrder.get(1)),
                "stream closes before the descriptor");

        owned.closeStreamAndDescriptor();
        check(ops.closeCount == 1 && stream.closeCount == 1,
                "repeated closure must not close a reused descriptor number");
    }

    private static void testStreamCloseFailureStillClosesDescriptor() {
        FakeFdOps ops = new FakeFdOps();
        FileDescriptor descriptor = ops.open();
        TrackedStream stream = new TrackedStream(ops, true);
        ManagedFdStream<TrackedStream> owned =
                ManagedFdStream.adopt(descriptor, stream, ops);
        try {
            owned.closeStreamAndDescriptor();
            throw new AssertionError("stream close failure must surface");
        } catch (IOException expected) {
            // Expected.
        }
        check(ops.activeCount() == 0, "descriptor closes even when the stream fails");
        check(ops.closeCount == 1, "descriptor closes exactly once on the failure path");
        owned.closeQuietly();
        check(ops.closeCount == 1, "quiet closure after failure is a no-op");
    }

    private static void testStreamRuntimeFailureStillClosesDescriptor() {
        FakeFdOps ops = new FakeFdOps();
        FileDescriptor descriptor = ops.open();
        Closeable stream = new Closeable() {
            @Override
            public void close() {
                throw new IllegalStateException("wrapper failure");
            }
        };
        ManagedFdStream<Closeable> owned = ManagedFdStream.adopt(descriptor, stream, ops);
        owned.closeQuietly();
        check(ops.activeCount() == 0, "descriptor closes after a wrapper runtime failure");
        check(ops.closeCount == 1, "descriptor closes exactly once");
    }

    private static void testCloseDescriptorQuietlySwallowsFailure() {
        FakeFdOps ops = new FakeFdOps();
        ops.failClose = true;
        FileDescriptor descriptor = ops.open();
        ManagedFdStream.closeDescriptorQuietly(descriptor, ops);
        check(ops.closeCount == 1, "close is still attempted once");
        ManagedFdStream.closeDescriptorQuietly(null, ops);
        check(ops.closeCount == 1, "null descriptor is ignored");
    }

    private static void testAdoptRejectsNulls() {
        FakeFdOps ops = new FakeFdOps();
        FileDescriptor descriptor = new FileDescriptor();
        try {
            ManagedFdStream.adopt(null, new TrackedStream(ops, false), ops);
            throw new AssertionError("null descriptor must be rejected");
        } catch (IllegalArgumentException expected) {
            // Expected.
        }
        try {
            ManagedFdStream.adopt(descriptor, null, ops);
            throw new AssertionError("null stream must be rejected");
        } catch (IllegalArgumentException expected) {
            // Expected.
        }
        try {
            ManagedFdStream.adopt(descriptor, new TrackedStream(ops, false), null);
            throw new AssertionError("null fd ops must be rejected");
        } catch (IllegalArgumentException expected) {
            // Expected.
        }
    }

    private static void testRepeatedCyclesLeaveNoOpenDescriptor() {
        FakeFdOps ops = new FakeFdOps();
        for (int i = 0; i < 25; i++) {
            FileDescriptor descriptor = ops.open();
            ManagedFdStream<TrackedStream> owned = ManagedFdStream.adopt(
                    descriptor, new TrackedStream(ops, false), ops);
            owned.closeQuietly();
        }
        check(ops.activeCount() == 0, "twenty-five cycles leave zero open descriptors");
        check(ops.closeCount == 25 && ops.openCount == 25,
                "each cycle opens and closes exactly one descriptor");
    }

    private static void closeQuietly(Closeable closeable) {
        try {
            closeable.close();
        } catch (IOException ignored) {
            // Mirrors the historical non-owning stream close.
        }
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }

    private static final class FakeFdOps implements ManagedFdStream.FdOps {
        private final Set<FileDescriptor> active = new HashSet<FileDescriptor>();
        private final List<FileDescriptor> opened = new ArrayList<FileDescriptor>();
        private final List<String> closeOrder = new ArrayList<String>();
        int openCount;
        int closeCount;
        boolean failClose;

        FileDescriptor open() {
            FileDescriptor descriptor = new FileDescriptor();
            active.add(descriptor);
            opened.add(descriptor);
            openCount++;
            return descriptor;
        }

        Set<FileDescriptor> snapshotActive() {
            return new HashSet<FileDescriptor>(active);
        }

        int activeCount() {
            return active.size();
        }

        @Override
        public void close(FileDescriptor descriptor) throws IOException {
            closeOrder.add("descriptor");
            closeCount++;
            if (failClose) {
                throw new IOException();
            }
            active.remove(descriptor);
        }

        void recordStreamClose() {
            closeOrder.add("stream");
        }
    }

    /** Mimics FileInputStream(FileDescriptor): closing never owns the fd. */
    private static final class NonOwningStream implements Closeable {
        private final FakeFdOps ops;

        NonOwningStream(FakeFdOps ops) {
            this.ops = ops;
        }

        @Override
        public void close() {
            ops.recordStreamClose();
        }
    }

    private static final class TrackedStream implements Closeable {
        private final FakeFdOps ops;
        private final boolean failClose;
        int closeCount;

        TrackedStream(FakeFdOps ops, boolean failClose) {
            this.ops = ops;
            this.failClose = failClose;
        }

        @Override
        public void close() throws IOException {
            closeCount++;
            ops.recordStreamClose();
            if (failClose) {
                throw new IOException();
            }
        }
    }
}
