package com.mobileuse.vnext;

import com.mobileuse.vnext.shizuku.ShizukuGestureRules;
import com.mobileuse.vnext.shizuku.ShizukuServiceRules;
import com.mobileuse.vnext.shizuku.VisualDeadline;

import java.nio.charset.StandardCharsets;
import java.util.Arrays;

/**
 * Pure-Java validation and dispatch routing rules for the Shizuku AF_UNIX
 * bridge and primitive runner.
 *
 * <p>Kept independent of {@code android.*} and {@code org.json.*} so every bound
 * and request shape can be tested directly on the host JVM.</p>
 */
final class ShizukuBridgeRules {

    static final int MAX_HANDSHAKE_BYTES = 256;
    static final int MAX_REQUEST_JSON_BYTES = 4096;
    static final int MAX_REPLY_JSON_BYTES = 8192;
    static final int MAX_RUN_TIMEOUT_MS = 30000;
    static final int MAX_START_U2_TIMEOUT_MS = 30000;
    static final int MAX_PUSH_TIMEOUT_MS = 60000;
    static final int MAX_PREPARE_DISPLAY_TIMEOUT_MS = 10000;
    static final int MAX_GESTURE_TIMEOUT_MS = ShizukuGestureRules.MAX_TIMEOUT_MS;
    static final int MAX_GESTURE_REQUEST_BYTES = ShizukuGestureRules.MAX_REQUEST_BYTES;
    static final int MAX_UPLOAD = 32 << 20;
    static final int MAX_COMMAND_CHARS = 4096;
    static final int MAX_SHELL_COMMAND_UPLOAD = ShizukuServiceRules.MAX_SHELL_COMMAND_BYTES;

    /**
     * Screenshot or visual sample: the user service reached its own process
     * deadline or the pipe reader did not finish in time. Other kinds keep
     * their existing unknown result for the same situations.
     */
    static final String STATUS_TIMEOUT = "timeout";

    private ShizukuBridgeRules() {
    }

    /** One bounded reply buffer. The writer uses only {@link #length()} bytes. */
    static final class StreamBuffer {
        private final int limit;
        private byte[] bytes;
        private int length;

        StreamBuffer(int limit) {
            this.limit = limit;
            this.bytes = new byte[Math.min(limit, 256 << 10)];
        }

        int readLimit() {
            return limit - length + 1;
        }

        boolean append(byte[] source, int count) {
            if (count > limit - length) {
                return false;
            }
            int required = length + count;
            if (required > bytes.length) {
                int capacity = Math.min(limit, Math.max(required, bytes.length * 2));
                bytes = Arrays.copyOf(bytes, capacity);
            }
            System.arraycopy(source, 0, bytes, length, count);
            length = required;
            return true;
        }

        byte[] array() {
            return bytes;
        }

        int length() {
            return length;
        }
    }

    static final class ShellTerminateAction {
        final String op;
        final String arg;

        ShellTerminateAction(String op, String arg) {
            this.op = op;
            this.arg = arg;
        }
    }

    static boolean visualProbe(String kind, String command, int timeout, long until) {
        return "command".equals(kind) && timeout > 0 && timeout <= VisualDeadline.MAX_MS
                && until > 0 && visualProbeCommand(command);
    }

    static boolean visualProbeCommand(String command) {
        return ("dumpsys display".equals(command)
                        || "dumpsys SurfaceFlinger --display-id".equals(command));
    }

    static boolean isKnownKind(String kind) {
        return "verify".equals(kind)
                || "check_permission".equals(kind)
                || "command".equals(kind)
                || "screenshot".equals(kind)
                || "visual_sample".equals(kind)
                || "push_u2".equals(kind)
                || "start_u2".equals(kind)
                || "stop_u2".equals(kind)
                || "prepare_display".equals(kind)
                || "check_force_stop".equals(kind)
                || "push_artifact".equals(kind)
                || "shell_prepare".equals(kind)
                || "shell_start".equals(kind)
                || "shell_inspect".equals(kind)
                || "shell_read_output".equals(kind)
                || "shell_terminate".equals(kind)
                || "shell_remove".equals(kind)
                || "gesture".equals(kind);
    }

    static boolean validTimeout(String kind, int timeoutMs) {
        if (timeoutMs < 1) {
            return false;
        }
        if ("visual_sample".equals(kind)) return timeoutMs <= VisualDeadline.MAX_MS;
        if ("start_u2".equals(kind)) {
            return timeoutMs <= MAX_START_U2_TIMEOUT_MS;
        }
        if ("push_u2".equals(kind) || "push_artifact".equals(kind)) {
            return timeoutMs <= MAX_PUSH_TIMEOUT_MS;
        }
        if ("prepare_display".equals(kind)) {
            return timeoutMs <= MAX_PREPARE_DISPLAY_TIMEOUT_MS;
        }
        if ("gesture".equals(kind)) {
            return timeoutMs <= MAX_GESTURE_TIMEOUT_MS;
        }
        return timeoutMs <= MAX_RUN_TIMEOUT_MS;
    }

    static boolean hasUploadPayload(String kind, int size) {
        if ("push_u2".equals(kind)) {
            return size > 0;
        }
        return ("push_artifact".equals(kind) || "shell_prepare".equals(kind)) && size > 0;
    }

    static boolean validParameters(String kind, String command, String sfid, String bearer,
            int size, String createCommand, String appInstance) {
        if ("prepare_display".equals(kind)) {
            return ShizukuServiceRules.isUuid(createCommand)
                    && ShizukuServiceRules.isUuid(appInstance) && size == 0;
        }
        if ("command".equals(kind)) {
            return command != null && !command.isEmpty()
                    && command.length() <= MAX_COMMAND_CHARS && command.indexOf(0) < 0
                    && size == 0;
        }
        if ("screenshot".equals(kind)) {
            return isDecimal(sfid, 20) && size == 0;
        }
        if ("visual_sample".equals(kind)) {
            VisualSample visual = VisualSample.parse(command);
            return visual != null && size == 0 && "".equals(bearer)
                    && ShizukuServiceRules.isUuid(appInstance)
                    && ("".equals(createCommand) || ShizukuServiceRules.isUuid(createCommand))
                    && ShizukuServiceRules.isVisualSfid(sfid)
                    && (!"renderer".equals(visual.track)
                            || (visual.rotation >= 0 && visual.rotation <= 3
                                    && !createCommand.isEmpty()));
        }
        if ("start_u2".equals(kind)) {
            return isLowerHex64(bearer) && size == 0;
        }
        if ("push_u2".equals(kind)) {
            return size >= 0 && size <= MAX_UPLOAD;
        }
        if ("check_force_stop".equals(kind)) {
            return parseForceStopUserId(command) >= 0 && size == 0;
        }
        if ("push_artifact".equals(kind)) {
            return ShizukuServiceRules.isValidArtifactTarget(command)
                    && ShizukuServiceRules.isValidArtifactSize(command, size);
        }
        if ("shell_prepare".equals(kind)) {
            return ShizukuServiceRules.isLowerUuid(command)
                    && ShizukuServiceRules.isValidShellCommandSize(size);
        }
        if ("shell_start".equals(kind)) {
            return ShizukuServiceRules.parseShellStartArg(command) != null && size == 0;
        }
        if ("shell_inspect".equals(kind)
                || "shell_read_output".equals(kind)
                || "shell_remove".equals(kind)) {
            return ShizukuServiceRules.isLowerUuid(command) && size == 0;
        }
        if ("shell_terminate".equals(kind)) {
            return resolveShellTerminateAction(command) != null && size == 0;
        }
        if ("gesture".equals(kind)) {
            return command != null && !command.isEmpty()
                    && command.getBytes(StandardCharsets.UTF_8).length
                            <= MAX_GESTURE_REQUEST_BYTES
                    && command.indexOf(0) < 0 && size == 0;
        }
        return size == 0;
    }

    static int parseForceStopUserId(String command) {
        return ShizukuServiceRules.parseUserId(command);
    }

    static ShellTerminateAction resolveShellTerminateAction(String command) {
        if (command == null || command.isEmpty()) {
            return null;
        }
        String raw = command;
        if (raw.startsWith("signal ")) {
            raw = raw.substring("signal ".length());
            return ShizukuServiceRules.parseShellSignalArg(raw) != null
                    ? new ShellTerminateAction("signal", raw) : null;
        }
        if (raw.startsWith("check ")) {
            raw = raw.substring("check ".length());
            return ShizukuServiceRules.parseShellCheckArg(raw) != null
                    ? new ShellTerminateAction("check", raw) : null;
        }
        if (ShizukuServiceRules.parseShellSignalArg(raw) != null) {
            return new ShellTerminateAction("signal", raw);
        }
        if (ShizukuServiceRules.parseShellCheckArg(raw) != null) {
            return new ShellTerminateAction("check", raw);
        }
        return null;
    }

    static boolean isLowerHex64(String value) {
        if (value == null || value.length() != 64) {
            return false;
        }
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if ((c < '0' || c > '9') && (c < 'a' || c > 'f')) {
                return false;
            }
        }
        return true;
    }

    /**
     * True only for a screenshot whose process deadline expired or whose pipe
     * reader timed out. A fast rejection, overflow or unknown failure is not a
     * timeout.
     */
    static boolean isScreenshotTimeout(int exit, boolean pipeTimedOut) {
        return pipeTimedOut || exit == ShizukuServiceRules.SCREENSHOT_TIMEOUT_RESULT;
    }

    static boolean isDecimal(String value, int maxDigits) {
        if (value == null || value.isEmpty() || value.length() > maxDigits) {
            return false;
        }
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c < '0' || c > '9') {
                return false;
            }
        }
        return true;
    }
}
