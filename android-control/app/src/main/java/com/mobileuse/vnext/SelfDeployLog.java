package com.mobileuse.vnext;

import java.io.File;
import java.io.FileOutputStream;
import java.nio.charset.Charset;

/**
 * Bounded private diagnostics for the self-deploy supervisor and Shizuku bridge.
 *
 * <p>Only fixed event names, numeric counters, generations, controlled status
 * words, byte counts and boolean facts are written. Tokens, request bodies,
 * commands, output, trees, screenshots, file paths and exception text never
 * enter this file. The file lives under the app-private self-deploy directory
 * and is best effort: a write failure never changes control flow.</p>
 */
final class SelfDeployLog {
    private static final Charset UTF_8 = Charset.forName("UTF-8");
    private static final long MAX_BYTES = 256L * 1024L;

    private final File file;

    SelfDeployLog(File file) {
        this.file = file;
    }

    void record(String event) {
        record(event, 0L, null);
    }

    synchronized void record(String event, long number, String code) {
        if (file == null || event == null) {
            return;
        }
        try {
            File parent = file.getParentFile();
            if (parent != null && !parent.isDirectory()) {
                parent.mkdirs();
            }
            if (file.length() > MAX_BYTES) {
                new FileOutputStream(file, false).close();
            }
            StringBuilder line = new StringBuilder(64);
            line.append(System.currentTimeMillis()).append(' ').append(event)
                    .append(" n=").append(number);
            if (code != null) {
                line.append(" c=").append(code);
            }
            line.append('\n');
            FileOutputStream output = new FileOutputStream(file, true);
            try {
                output.write(line.toString().getBytes(UTF_8));
            } finally {
                output.close();
            }
        } catch (Throwable ignored) {
            // Diagnostics never affect the control channel.
        }
    }
}
