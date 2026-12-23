package com.mobileuse.vnext;

import java.util.Arrays;
import java.util.List;

/**
 * Pure-Java supervision rules for the single-APK self-deploy runtime.
 *
 * <p>Kept free of Android and {@code org.json} so the host JVM test entry can
 * exercise the exact production rules. The supervisor owns Android process and
 * file I/O; this class only decides retry classes, backoff delays, consecutive
 * failure exhaustion and generation validity.</p>
 *
 * <p>The five retry delays are {@code 1s, 2s, 4s, 8s, 15s}. A role that has
 * already consumed four retries and fails a fifth consecutive time enters the
 * explicit {@code failed} state and waits for a user retry. Structural exit
 * codes never consume a retry and never schedule a restart.</p>
 */
final class SelfDeployPolicy {
    static final String ROLE_SERVICE = "device-service";
    static final String ROLE_MCP = "device-mcp";
    static final String SERVICE_LOG_NAME = "service.log";
    static final String MCP_LOG_NAME = "mcp.log";

    /** Maximum consecutive automatic retries per role. */
    static final int MAX_RETRIES = 5;
    static final long[] BACKOFF_MS = {1000L, 2000L, 4000L, 8000L, 15000L};
    static final long STABLE_RESET_MS = 30000L;
    static final long READY_TIMEOUT_MS = 8000L;

    private SelfDeployPolicy() {
    }

    /** Fixed whitelisted JSONL log filename for the given managed Go role. */
    static String logFileName(String role) {
        if (ROLE_SERVICE.equals(role)) {
            return SERVICE_LOG_NAME;
        }
        if (ROLE_MCP.equals(role)) {
            return MCP_LOG_NAME;
        }
        throw new IllegalArgumentException("unknown role: " + role);
    }

    /** Builds the argv for a managed Go process with its config and rotating log file. */
    static List<String> processCommand(String executablePath, String configFilePath, String logFilePath) {
        if (executablePath == null || executablePath.isEmpty()) {
            throw new IllegalArgumentException("executable path required");
        }
        if (configFilePath == null || configFilePath.isEmpty()) {
            throw new IllegalArgumentException("config file path required");
        }
        if (logFilePath == null || logFilePath.isEmpty()) {
            throw new IllegalArgumentException("log file path required");
        }
        return Arrays.asList(
                executablePath,
                "-config", configFilePath,
                "-log-file", logFilePath,
                "--watch-stdin-eof");
    }

    /**
     * Structural exits shut the role down without a retry. They are exactly the
     * documented fast-convergence codes: device-service {@code 2..6} and
     * device-mcp {@code 2..4}.
     */
    static boolean isStructuralExit(String role, int exitCode) {
        if (ROLE_SERVICE.equals(role)) {
            return exitCode >= 2 && exitCode <= 6;
        }
        if (ROLE_MCP.equals(role)) {
            return exitCode >= 2 && exitCode <= 4;
        }
        return false;
    }

    /** Controlled fault code for a role exit; never contains the executable name or text. */
    static String exitFault(String role, int exitCode) {
        if (exitCode <= 0 || exitCode > 99) {
            return "unexpected_exit";
        }
        String prefix = ROLE_SERVICE.equals(role) ? "service" : "mcp";
        return prefix + "_exit_" + exitCode;
    }

    /** Retry delay for the given 1-based retry number; values beyond the table clamp to 15s. */
    static long backoffMs(int retryNumber) {
        if (retryNumber < 1) {
            return BACKOFF_MS[0];
        }
        int index = Math.min(retryNumber, BACKOFF_MS.length) - 1;
        return BACKOFF_MS[index];
    }

    /** True when another automatic retry may be scheduled after this many failures. */
    static boolean mayRetry(int retries) {
        return retries + 1 < MAX_RETRIES;
    }

    /**
     * Plans the next state after a role stopped unexpectedly. The fifth
     * consecutive failure is the explicit failed state; the 15s entry remains
     * in the fixed table and is retained for the documented ladder.
     *
     * @param retries failures already consumed before this failure
     * @return plan with either a retry number and delay, or an exhausted failure
     */
    static FailurePlan planFailure(String role, int exitCode, int retries) {
        if (isStructuralExit(role, exitCode)) {
            return FailurePlan.failed(exitFault(role, exitCode), false, retries);
        }
        int next = retries + 1;
        if (next >= MAX_RETRIES) {
            String prefix = ROLE_SERVICE.equals(role) ? "service" : "mcp";
            return FailurePlan.failed(prefix + "_exhausted", true, MAX_RETRIES);
        }
        return FailurePlan.retry(next, backoffMs(next), exitFault(role, exitCode));
    }

    /** Immutable result of one failure decision. */
    static final class FailurePlan {
        final boolean exhausted;
        final int retries;
        final long delayMs;
        final String fault;
        final boolean retryable;

        private FailurePlan(boolean exhausted, int retries, long delayMs, String fault,
                boolean retryable) {
            this.exhausted = exhausted;
            this.retries = retries;
            this.delayMs = delayMs;
            this.fault = fault;
            this.retryable = retryable;
        }

        static FailurePlan retry(int retries, long delayMs, String fault) {
            return new FailurePlan(false, retries, delayMs, fault, false);
        }

        static FailurePlan failed(String fault, boolean retryable) {
            return failed(fault, retryable, MAX_RETRIES);
        }

        static FailurePlan failed(String fault, boolean retryable, int retries) {
            return new FailurePlan(true, Math.max(0, retries), 0L, fault, retryable);
        }
    }

    /**
     * Monotonic supervision generation. Every user stop or token rotation opens
     * a new generation; late callbacks from an older generation must be ignored.
     */
    static final class Generation {
        private long current;

        /** Adopts the service-owned generation number verbatim. */
        synchronized void adopt(long generation) {
            current = generation;
        }

        synchronized long begin() {
            return ++current;
        }

        synchronized long current() {
            return current;
        }

        synchronized boolean isCurrent(long generation) {
            return generation == current;
        }

        synchronized long invalidate() {
            return ++current;
        }
    }
}
