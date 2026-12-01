package com.mobileuse.vnext;

import java.io.File;
import java.io.IOException;

/**
 * Private-file verification hooks of the explicit development APK.
 *
 * <p>These files live under the app's private `files/` directory and are only
 * acted on by the development component. Nothing is exported through an
 * Intent, broadcast, provider or service. Deleting a trigger file is the only
 * release action the host performs.
 */
final class ShizukuVerifyHooks {

    static final String PAUSE_FILE = "shizuku-verify-pause";
    static final String HOLD_REPLY_FILE = "shizuku-verify-hold-reply";
    static final String ENTERED_MARKER = "shizuku-verify-entered";

    private final File filesDirectory;

    ShizukuVerifyHooks(File filesDirectory) {
        this.filesDirectory = filesDirectory;
    }

    /** When present: drop the project UserService binding but keep Go/ControlService. */
    boolean pauseRequested() {
        return file(PAUSE_FILE).isFile();
    }

    /** Only a main-display tap command held after the process exit and before the reply. */
    boolean holdRequested(String command) {
        return isDisplayZeroTap(command) && file(HOLD_REPLY_FILE).isFile();
    }

    boolean holdPresent() {
        return file(HOLD_REPLY_FILE).isFile();
    }

    /**
     * The adapter's fixed main-display tap form, with or without coordinates.
     * The bridge never matches arbitrary commands.
     */
    static boolean isDisplayZeroTap(String command) {
        return command != null
                && (command.equals("input -d 0 tap") || command.startsWith("input -d 0 tap "));
    }

    /** Creates the empty marker the host can wait for; false when it could not be written. */
    boolean markEntered() {
        File marker = file(ENTERED_MARKER);
        try {
            marker.delete();
            return marker.createNewFile() || marker.isFile();
        } catch (IOException error) {
            return false;
        }
    }

    void clearEntered() {
        file(ENTERED_MARKER).delete();
    }

    private File file(String name) {
        return new File(filesDirectory, name);
    }
}