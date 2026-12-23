package com.mobileuse.vnext;

import java.util.Arrays;
import java.util.List;

/**
 * Host-JVM checks for retry classification, the 1/2/4/8/15s ladder and the
 * supervision generation guard.
 *
 * <p>Reverse control: {@link #staleGenerationCannotRestart()} fails if the
 * generation comparison is removed or accidentally inverted; if every callback
 * were accepted, the old generation would look current and the assertion
 * fails.</p>
 */
public final class SelfDeployPolicyTest {
    public static void main(String[] args) {
        structuralExitsNeverRetry();
        retryableExitsUseFixedLadder();
        fifthRetryExhaustsRole();
        staleGenerationCannotRestart();
        commandBuilderPassesLogFile();
        System.out.println("SelfDeployPolicyTest passed");
    }

    private static void structuralExitsNeverRetry() {
        for (int code = 2; code <= 6; code++) {
            SelfDeployPolicy.FailurePlan service = SelfDeployPolicy.planFailure(
                    SelfDeployPolicy.ROLE_SERVICE, code, 0);
            check(service.exhausted, "device-service structural exit " + code + " must fail fast");
            check(!service.retryable, "structural device-service failure is not user-retryable");
        }
        for (int code = 2; code <= 4; code++) {
            SelfDeployPolicy.FailurePlan mcp = SelfDeployPolicy.planFailure(
                    SelfDeployPolicy.ROLE_MCP, code, 0);
            check(mcp.exhausted, "device-mcp structural exit " + code + " must fail fast");
        }
        SelfDeployPolicy.FailurePlan retryable = SelfDeployPolicy.planFailure(
                SelfDeployPolicy.ROLE_SERVICE, 1, 0);
        check(!retryable.exhausted, "exit 1 is retryable");
        check(retryable.retries == 1 && retryable.delayMs == 1000L,
                "first retry waits 1s");
        check("service_exit_1".equals(retryable.fault), "fault is a controlled code");
        SelfDeployPolicy.FailurePlan signal = SelfDeployPolicy.planFailure(
                SelfDeployPolicy.ROLE_SERVICE, 137, 0);
        check("unexpected_exit".equals(signal.fault),
                "signal-style exit uses the controlled unexpected_exit code");
    }

    private static void retryableExitsUseFixedLadder() {
        long[] expected = {1000L, 2000L, 4000L, 8000L};
        for (int i = 0; i < expected.length; i++) {
            SelfDeployPolicy.FailurePlan plan = SelfDeployPolicy.planFailure(
                    SelfDeployPolicy.ROLE_MCP, 1, i);
            check(!plan.exhausted, "retry " + (i + 1) + " must be scheduled");
            check(plan.retries == i + 1, "retry counter advances");
            check(plan.delayMs == expected[i], "retry delay " + (i + 1) + " is " + expected[i]);
        }
        check(SelfDeployPolicy.backoffMs(5) == 15000L,
                "the 15s ladder value remains part of the fixed table");
    }

    private static void fifthRetryExhaustsRole() {
        SelfDeployPolicy.FailurePlan plan = SelfDeployPolicy.planFailure(
                SelfDeployPolicy.ROLE_SERVICE, 1, 4);
        check(plan.exhausted, "the fifth consecutive failure enters failed");
        check(plan.retryable, "an exhausted role requires the user retry action");
        check("service_exhausted".equals(plan.fault), "exhausted fault is controlled");
    }

    private static void staleGenerationCannotRestart() {
        SelfDeployPolicy.Generation generation = new SelfDeployPolicy.Generation();
        long first = generation.begin();
        check(generation.isCurrent(first), "the first generation is current");
        long second = generation.begin();
        check(!generation.isCurrent(first), "an old generation must be rejected");
        check(generation.isCurrent(second), "the new generation is current");
        generation.invalidate();
        check(!generation.isCurrent(second), "invalidation rejects the latest generation too");
        SelfDeployPolicy.Generation adopted = new SelfDeployPolicy.Generation();
        adopted.adopt(41L);
        check(adopted.isCurrent(41L), "the service-owned generation can be adopted verbatim");
    }

    private static void commandBuilderPassesLogFile() {
        check("service.log".equals(SelfDeployPolicy.logFileName(SelfDeployPolicy.ROLE_SERVICE)),
                "device-service writes service.log");
        check("mcp.log".equals(SelfDeployPolicy.logFileName(SelfDeployPolicy.ROLE_MCP)),
                "device-mcp writes mcp.log");
        List<String> expectedService = Arrays.asList(
                "/app/lib/libdevice_service.so",
                "-config", "/data/files/self-deploy/config.json",
                "-log-file", "/data/files/self-deploy/logs/service.log",
                "--watch-stdin-eof");
        check(expectedService.equals(SelfDeployPolicy.processCommand(
                "/app/lib/libdevice_service.so",
                "/data/files/self-deploy/config.json",
                "/data/files/self-deploy/logs/service.log")),
                "service argv must include -config, -log-file, and --watch-stdin-eof");
        List<String> expectedMcp = Arrays.asList(
                "/app/lib/libdevice_mcp.so",
                "-config", "/data/files/self-deploy/mcp-config.json",
                "-log-file", "/data/files/self-deploy/logs/mcp.log",
                "--watch-stdin-eof");
        check(expectedMcp.equals(SelfDeployPolicy.processCommand(
                "/app/lib/libdevice_mcp.so",
                "/data/files/self-deploy/mcp-config.json",
                "/data/files/self-deploy/logs/mcp.log")),
                "mcp argv must include -config, -log-file, and --watch-stdin-eof");
        expectIllegalArgument(() -> SelfDeployPolicy.logFileName("unknown"));
        expectIllegalArgument(() -> SelfDeployPolicy.processCommand("", "/c", "/l"));
        expectIllegalArgument(() -> SelfDeployPolicy.processCommand("/e", null, "/l"));
        expectIllegalArgument(() -> SelfDeployPolicy.processCommand("/e", "/c", ""));
    }

    private static void expectIllegalArgument(Runnable action) {
        try {
            action.run();
        } catch (IllegalArgumentException expected) {
            return;
        }
        throw new AssertionError("expected IllegalArgumentException");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
