package com.mobileuse.vnext;

/**
 * Pure decision rules for self-deploy configuration recovery.
 *
 * <p>A fresh token pair may only be generated for a truly empty directory. Any
 * existing live configuration file that is not a complete valid group is a
 * controlled fault; treating a half-written rotation as first install would
 * replace the internal token. A rotation transaction may only be recovered
 * when both configuration backups exist.</p>
 */
final class SelfDeployRecovery {
    private SelfDeployRecovery() {
    }

    static boolean canGenerateFresh(boolean anyLiveFile) {
        return !anyLiveFile;
    }

    static boolean hasCompleteRotationBackup(boolean configBackup, boolean mcpBackup) {
        return configBackup && mcpBackup;
    }
}
