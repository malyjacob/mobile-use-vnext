package com.mobileuse.vnext.shizuku;

import java.io.Closeable;
import java.io.FileDescriptor;
import java.io.IOException;

/**
 * Owns a raw POSIX file descriptor together with the Java stream that wraps it.
 *
 * <p>Android's {@code FileInputStream(FileDescriptor)} and
 * {@code FileOutputStream(FileDescriptor)} constructors do not take ownership
 * of the descriptor: closing the stream only closes the wrapper. A caller that
 * drops the raw descriptor after wrapping the stream therefore leaks the POSIX
 * descriptor. This class keeps the raw descriptor and closes the stream first,
 * then the descriptor, exactly once.
 *
 * <p>This class is deliberately pure Java (no {@code android.*} references) so
 * {@code android-control/test.ps1} can exercise it on a host JVM.
 */
public final class ManagedFdStream<T extends Closeable> {

    /** Closes one raw descriptor. Android callers adapt {@code Os.close}. */
    public interface FdOps {
        void close(FileDescriptor descriptor) throws IOException;
    }

    private final T stream;
    private final FdOps fdOps;
    private FileDescriptor descriptor;
    private boolean closed;

    private ManagedFdStream(FileDescriptor descriptor, T stream, FdOps fdOps) {
        this.descriptor = descriptor;
        this.stream = stream;
        this.fdOps = fdOps;
    }

    /**
     * Takes ownership of both the raw descriptor and the stream wrapper. The
     * stream must have been constructed from the descriptor and must not own
     * it; this class closes the descriptor.
     */
    public static <T extends Closeable> ManagedFdStream<T> adopt(
            FileDescriptor descriptor, T stream, FdOps fdOps) {
        if (descriptor == null || stream == null || fdOps == null) {
            throw new IllegalArgumentException();
        }
        return new ManagedFdStream<T>(descriptor, stream, fdOps);
    }

    /**
     * Closes only a raw descriptor, for failures before the stream wrapper
     * exists. The descriptor is never closed again by this class.
     */
    public static void closeDescriptorQuietly(FileDescriptor descriptor, FdOps fdOps) {
        if (descriptor == null || fdOps == null) {
            return;
        }
        try {
            fdOps.close(descriptor);
        } catch (IOException ignored) {
            // Ownership is released either way.
        }
    }

    /** The non-owning stream wrapper handed to callers for reads and writes. */
    public T stream() {
        return stream;
    }

    /**
     * Closes the stream wrapper and then the owned descriptor exactly once.
     * The descriptor field is cleared before either close runs, so a repeated
     * call can never close a descriptor number the process has reused.
     */
    public void closeStreamAndDescriptor() throws IOException {
        FileDescriptor owned;
        synchronized (this) {
            if (closed) {
                return;
            }
            closed = true;
            owned = descriptor;
            descriptor = null;
        }
        IOException failure = null;
        try {
            stream.close();
        } catch (IOException e) {
            failure = e;
        } catch (RuntimeException e) {
            // A wrapper failure must not leave the descriptor open.
            failure = new IOException();
        }
        try {
            fdOps.close(owned);
        } catch (IOException e) {
            if (failure == null) {
                failure = e;
            }
        }
        if (failure != null) {
            throw failure;
        }
    }

    /** Best-effort closure for {@code finally} blocks. */
    public void closeQuietly() {
        try {
            closeStreamAndDescriptor();
        } catch (IOException ignored) {
            // Best effort on an already unusable descriptor.
        }
    }

    /** Whether the ownership closure already ran. */
    public synchronized boolean isClosed() {
        return closed;
    }
}
