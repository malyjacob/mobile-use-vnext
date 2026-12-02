package com.mobileuse.vnext;

/**
 * Host-JVM checks for configuration recovery decisions.
 *
 * <p>Reverse control: {@link #mixedGroupNeverGeneratesFreshTokens()} fails if a
 * half-written group is allowed to fall through to first-install token
 * generation; that would silently replace the internal token. The test covers
 * the same {@link SelfDeployRecovery} rules used by {@code SelfDeployConfig}.</p>
 */
public final class SelfDeployRecoveryTest {
    public static void main(String[] args) {
        emptyDirectoryMayInitialize();
        mixedGroupNeverGeneratesFreshTokens();
        rotationRequiresBothBackups();
        System.out.println("SelfDeployRecoveryTest passed");
    }

    private static void emptyDirectoryMayInitialize() {
        check(SelfDeployRecovery.canGenerateFresh(false),
                "an empty self-deploy directory is the only first-install case");
    }

    private static void mixedGroupNeverGeneratesFreshTokens() {
        check(!SelfDeployRecovery.canGenerateFresh(true),
                "any existing live file forbids generating a new token pair");
    }

    private static void rotationRequiresBothBackups() {
        check(SelfDeployRecovery.hasCompleteRotationBackup(true, true),
                "both backups make a rotation recoverable");
        check(!SelfDeployRecovery.hasCompleteRotationBackup(true, false),
                "a missing MCP backup must abort recovery");
        check(!SelfDeployRecovery.hasCompleteRotationBackup(false, true),
                "a missing config backup must abort recovery");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
