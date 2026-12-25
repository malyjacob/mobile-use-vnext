package com.mobileuse.vnext;

import java.io.IOException;
import java.net.SocketTimeoutException;

/** Only these fixed categories cross the native update boundary. */
final class UpdateFailure extends IOException {
    private final String category;

    UpdateFailure(String category) {
        super(category);
        this.category = category;
    }

    static String code(IOException error) {
        if (error instanceof UpdateFailure) return ((UpdateFailure) error).category;
        return error instanceof SocketTimeoutException ? "timeout" : "network";
    }

    static void require(boolean valid) throws UpdateFailure {
        if (!valid) throw new UpdateFailure("metadata");
    }
}
