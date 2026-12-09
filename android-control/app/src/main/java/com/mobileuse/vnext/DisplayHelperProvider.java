package com.mobileuse.vnext;

import android.os.IBinder;

/**
 * Process-local bridge from {@code ControlService} to the Shizuku display
 * registry. A prepared endpoint is consumed exactly once by the matching
 * display attempt; the registry keeps the session alive until the attempt
 * releases it.
 */
public interface DisplayHelperProvider {

    final class PreparedDisplay {
        public final IBinder endpoint;
        public final int uid;

        PreparedDisplay(IBinder endpoint, int uid) {
            this.endpoint = endpoint;
            this.uid = uid;
        }
    }

    PreparedDisplay takePreparedDisplay(String createCommandId);

    /**
     * True only while the same create command is still prepared under the
     * given preparation epoch. A cleared registry or a newer display epoch
     * rejects an old notification.
     */
    boolean hasPreparedDisplay(String createCommandId, long preparationEpoch);

    void discardPreparedDisplay(String createCommandId);

    void releaseDisplay(String createCommandId);
}
