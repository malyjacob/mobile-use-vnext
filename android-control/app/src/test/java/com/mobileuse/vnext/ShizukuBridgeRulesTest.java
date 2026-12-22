package com.mobileuse.vnext;

import com.mobileuse.vnext.shizuku.ShizukuServiceRules;

/**
 * Pure JVM tests for {@link ShizukuBridgeRules}: split JSON frame bounds,
 * 30s command timeout vs 10s prepare_display bound, payload flags,
 * Proposal 06 request parameter validation, and the screenshot-only timeout
 * fact.
 */
public final class ShizukuBridgeRulesTest {

    private static final String RUN_ID = "0f0e0d0c-0b0a-4908-8706-050403020100";
    private static final String BOOT_ID = "11111111-2222-4333-8444-555555555555";

    public static void main(String[] args) {
        testFrameAndTimeoutBounds();
        testKnownKindsAndUploads();
        testScreenshotTimeoutStatus();
        testBoundedStreamBuffer();
        testProposal06Parameters();
        testVisualSampleRotationGate();
        System.out.println("ShizukuBridgeRulesTest passed");
    }

    private static void testFrameAndTimeoutBounds() {
        check(ShizukuBridgeRules.MAX_REQUEST_JSON_BYTES == 4096, "request JSON cap is 4096");
        check(ShizukuBridgeRules.MAX_REPLY_JSON_BYTES == 8192, "reply JSON cap is 8192");
        check(ShizukuBridgeRules.MAX_RUN_TIMEOUT_MS == 30000, "run timeout cap is 30000");
        check(ShizukuBridgeRules.MAX_PREPARE_DISPLAY_TIMEOUT_MS == 10000,
                "prepare_display timeout cap stays 10000");

        check(!ShizukuBridgeRules.validTimeout("command", 0), "0ms rejected");
        check(ShizukuBridgeRules.validTimeout("command", 30000), "command 30000ms allowed");
        check(!ShizukuBridgeRules.validTimeout("command", 30001), "command 30001ms rejected");
        check(ShizukuBridgeRules.validTimeout("shell_prepare", 30000), "shell_prepare 30000ms allowed");
        check(!ShizukuBridgeRules.validTimeout("shell_prepare", 30001), "shell_prepare 30001ms rejected");
        check(ShizukuBridgeRules.validTimeout("prepare_display", 10000), "prepare_display 10000ms allowed");
        check(!ShizukuBridgeRules.validTimeout("prepare_display", 10001), "prepare_display 10001ms rejected");
        check(ShizukuBridgeRules.validTimeout("push_artifact", 60000), "push_artifact 60000ms allowed");
        check(!ShizukuBridgeRules.validTimeout("push_artifact", 60001), "push_artifact 60001ms rejected");
    }

    private static void testKnownKindsAndUploads() {
        String[] kinds = {
            "verify", "check_permission", "command", "screenshot",
            "push_u2", "start_u2", "stop_u2", "prepare_display",
            "check_force_stop", "push_artifact", "shell_prepare",
            "shell_start", "shell_inspect", "shell_read_output",
            "shell_terminate", "shell_remove"
        };
        for (String kind : kinds) {
            check(ShizukuBridgeRules.isKnownKind(kind), "kind must be known: " + kind);
        }
        check(!ShizukuBridgeRules.isKnownKind("unknown_kind"), "unknown kind rejected");

        check(ShizukuBridgeRules.hasUploadPayload("push_u2", 10), "push_u2 uploads");
        check(ShizukuBridgeRules.hasUploadPayload("push_artifact", 10), "push_artifact uploads");
        check(ShizukuBridgeRules.hasUploadPayload("shell_prepare", 10), "shell_prepare uploads");
        check(!ShizukuBridgeRules.hasUploadPayload("command", 10), "command never uploads");
    }

    private static void testProposal06Parameters() {
        check(ShizukuBridgeRules.validParameters(
                "check_force_stop", "0", "", "", 0, "", ""), "user 0 valid");
        check(ShizukuBridgeRules.validParameters(
                "check_force_stop", "99999", "", "", 0, "", ""), "user 99999 valid");
        check(!ShizukuBridgeRules.validParameters(
                "check_force_stop", "100000", "", "", 0, "", ""), "user 100000 rejected");
        check(!ShizukuBridgeRules.validParameters(
                "check_force_stop", "-1", "", "", 0, "", ""), "negative user rejected");

        check(ShizukuBridgeRules.validParameters(
                "push_artifact", "applist_dex", "", "", 4316, "", ""), "applist_dex 4316 valid");
        check(!ShizukuBridgeRules.validParameters(
                "push_artifact", "applist_dex", "", "", 4315, "", ""), "applist_dex 4315 rejected");
        check(ShizukuBridgeRules.validParameters(
                "push_artifact", "shell_runner", "", "", 512, "", ""), "shell_runner 512 valid");
        check(!ShizukuBridgeRules.validParameters(
                "push_artifact", "shell_runner", "", "", 0, "", ""), "shell_runner 0 rejected");

        check(ShizukuBridgeRules.validParameters(
                "shell_prepare", RUN_ID, "", "", 65536, "", ""), "shell_prepare 65536 valid");
        check(!ShizukuBridgeRules.validParameters(
                "shell_prepare", RUN_ID, "", "", 65537, "", ""), "shell_prepare 65537 rejected");
        check(!ShizukuBridgeRules.validParameters(
                "shell_prepare", RUN_ID, "", "", 0, "", ""), "shell_prepare 0 rejected");

        check(ShizukuBridgeRules.validParameters(
                "shell_start", RUN_ID + " 30", "", "", 0, "", ""), "shell_start valid");
        check(ShizukuBridgeRules.validParameters(
                "shell_inspect", RUN_ID, "", "", 0, "", ""), "shell_inspect valid");
        check(ShizukuBridgeRules.validParameters(
                "shell_read_output", RUN_ID, "", "", 0, "", ""), "shell_read_output valid");
        check(ShizukuBridgeRules.validParameters(
                "shell_remove", RUN_ID, "", "", 0, "", ""), "shell_remove valid");

        check(ShizukuBridgeRules.validParameters(
                "shell_terminate", RUN_ID + " TERM 123 timeout", "", "", 0, "", ""),
                "shell_terminate signal valid");
        check(ShizukuBridgeRules.validParameters(
                "shell_terminate", RUN_ID + " 123 123 456 " + BOOT_ID, "", "", 0, "", ""),
                "shell_terminate check valid");
        ShizukuBridgeRules.ShellTerminateAction sigAction =
                ShizukuBridgeRules.resolveShellTerminateAction(RUN_ID + " KILL 123");
        check(sigAction != null && "signal".equals(sigAction.op), "resolves to signal op");
        ShizukuBridgeRules.ShellTerminateAction chkAction =
                ShizukuBridgeRules.resolveShellTerminateAction(
                        RUN_ID + " 123 123 456 " + BOOT_ID);
        check(chkAction != null && "check".equals(chkAction.op), "resolves to check op");
        check(ShizukuBridgeRules.resolveShellTerminateAction(RUN_ID + " bogus") == null,
                "invalid terminate rejected");
    }

    private static void testScreenshotTimeoutStatus() {
        check("timeout".equals(ShizukuBridgeRules.STATUS_TIMEOUT),
                "screenshot timeout token is timeout");
        check(ShizukuBridgeRules.isScreenshotTimeout(
                ShizukuServiceRules.SCREENSHOT_TIMEOUT_RESULT, false),
                "the service process deadline is a screenshot timeout");
        check(ShizukuBridgeRules.isScreenshotTimeout(0, true),
                "a timed-out pipe reader is a screenshot timeout");
        check(!ShizukuBridgeRules.isScreenshotTimeout(-1, false),
                "a rejection is not a timeout");
        check(!ShizukuBridgeRules.isScreenshotTimeout(-3, false),
                "overflow is not a timeout");
        check(!ShizukuBridgeRules.isScreenshotTimeout(0, false),
                "a successful process is not a timeout");
    }

    private static void testVisualSampleRotationGate() {
        String sfid = "18446744073709551615";
        for (int rotation = 0; rotation <= 3; rotation++) {
            String command = "track=renderer&max=160&since=7&w=1080&h=2400&rot="
                    + rotation + "&until=2000";
            check(ShizukuBridgeRules.validParameters(
                            "visual_sample", command, sfid, "", 0, RUN_ID, BOOT_ID),
                    "renderer track accepts rotation " + rotation);
            check(!ShizukuBridgeRules.validParameters(
                            "visual_sample", command, sfid, "", 0, "", BOOT_ID),
                    "renderer track still requires a create command at rotation " + rotation);
        }
        check(!ShizukuBridgeRules.validParameters(
                        "visual_sample",
                        "track=renderer&max=160&since=7&w=1080&h=2400&rot=4&until=2000",
                        sfid, "", 0, RUN_ID, BOOT_ID),
                "renderer track rejects rotation 4");
    }

    private static void testBoundedStreamBuffer() {
        int growthThreshold = 256 << 10;
        int limit = growthThreshold + 3;
        ShizukuBridgeRules.StreamBuffer buffer = new ShizukuBridgeRules.StreamBuffer(limit);
        byte[] first = new byte[growthThreshold];
        first[0] = 17;
        check(buffer.readLimit() == limit + 1, "leaves room to detect overflow");
        check(buffer.append(first, first.length), "initial capacity accepts one chunk");
        check(buffer.append(new byte[]{21}, 1), "buffer grows at the initial capacity");
        byte[] reply = buffer.array();
        check(reply.length == limit && buffer.length() == growthThreshold + 1,
                "capacity is bounded separately from transmitted bytes");
        check(reply[0] == 17 && reply[growthThreshold] == 21, "growth preserves content");
        check(buffer.append(new byte[]{22, 23}, 2), "accepts exact limit");
        check(buffer.array() == reply && reply[limit - 1] == 23, "reply borrows the backing bytes");
        check(buffer.readLimit() == 1 && !buffer.append(new byte[]{24}, 1), "one excess byte is rejected");
        check(buffer.length() == limit && buffer.array() == reply, "overflow preserves prior content");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
