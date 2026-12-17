package com.mobileuse.vnext.shizuku;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.regex.Pattern;

/**
 * Pure-Java validation, parsing, and whitelist rules shared by the Shizuku
 * user service and bridge layers.
 *
 * <p>Has zero dependencies on {@code android.*} or {@code org.json.*} so it can
 * be exercised directly on the host JVM.</p>
 */
public final class ShizukuServiceRules {

    public static final String U2_DIRECTORY = "/data/local/tmp/mobile-use-vnext-shizuku";
    public static final String U2_JAR = U2_DIRECTORY + "/u2.jar";
    public static final String U2_DIRECTORY_ROOT = "/data/local/tmp/mobile-use-vnext-shizuku-root";
    public static final String U2_JAR_ROOT = U2_DIRECTORY_ROOT + "/u2.jar";
    private static final String U2_TMP_DIRECTORY = U2_DIRECTORY + "/u2-tmp";
    private static final String U2_TMP_DIRECTORY_ROOT = U2_DIRECTORY_ROOT + "/u2-tmp";
    public static final long U2_JAR_BYTES = 3306229L;
    public static final String U2_JAR_SHA256 =
            "28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3";

    public static final String APPLIST_DEX = U2_DIRECTORY + "/applist.dex";
    public static final String APPLIST_DEX_ROOT = U2_DIRECTORY_ROOT + "/applist.dex";
    public static final long APPLIST_DEX_BYTES = 4316L;
    public static final String APPLIST_DEX_SHA256 =
            "63818f32f7263d6be9136b2c5cb08c32e6eb1473c10ca1908f63f98c1f94dba8";
    public static final String APPLIST_MAIN_CLASS = "com.mobileuse.applist.AppList";

    public static final String SHELL_RUNNER = "/data/local/tmp/mobile-use-shell-runner.sh";
    public static final String SHELL_ROOT = "/data/local/tmp/mobile-use-shell";

    public static final String SHELL_RUNNER_ROOT = "/data/local/tmp/mobile-use-shell-runner-root.sh";
    public static final String SHELL_ROOT_ROOT = "/data/local/tmp/mobile-use-shell-root";
    private static final String SHELL_RUNNER_TMP_PREFIX =
            "/data/local/tmp/.mobile-use-shell-runner.sh.tmp.";
    private static final String SHELL_RUNNER_TMP_PREFIX_ROOT =
            "/data/local/tmp/.mobile-use-shell-runner-root.sh.tmp.";

    public static final int MAX_SHELL_COMMAND_BYTES = 65536;
    public static final int MAX_SHELL_RUNNER_BYTES = 65536;
    public static final int SHELL_OUTPUT_READ_LIMIT = 69632;
    public static final int MAX_PROC_STAT_PIDS = 128;

    public static final int MAX_USER_ID = 99999;
    public static final int MAX_COORDINATE = 1000000;
    public static final int MIN_SWIPE_MS = 50;
    public static final int MAX_SWIPE_MS = 2000;
    public static final int MAX_INPUT_DISPLAY_ID = 9999;
    public static final int MAX_APP_DISPLAY_ID = 999999;
    public static final int MAX_TASK_ID = 999999999;
    public static final int MAX_SHELL_DEADLINE_SECONDS = 86400;

    /**
     * Result code of the screenshot process runner when its own deadline
     * expired. It is negative and distinct from rejected (-1), unknown (-2)
     * and overflow (-3), so the caller can report an explicit screenshot
     * timeout instead of a generic unknown result.
     */
    public static final int SCREENSHOT_TIMEOUT_RESULT = -4;

    private static final Pattern KEYCODE_PATTERN = Pattern.compile("^KEYCODE_[A-Z0-9_]{1,56}$");
    private static final Pattern SCREENSHOT_SFID_PATTERN = Pattern.compile("^[0-9]{1,20}$");
    private static final Pattern LAUNCHER_COMPONENT_PATTERN =
            Pattern.compile("^[A-Za-z0-9_]+(?:\\.[A-Za-z0-9_]+)*/[A-Za-z0-9_.$]+$");
    private static final Pattern SHELL_REASON_PATTERN = Pattern.compile("^[a-z0-9_-]{1,32}$");
    private static final int PROC_STAT_STATE_OFFSET = 0;
    private static final int PROC_STAT_PGID_OFFSET = 2;
    private static final int PROC_STAT_START_TICKS_OFFSET = 19;

    private static final Map<String, String[]> FIXED_COMMANDS;

    static {
        Map<String, String[]> commands = new HashMap<String, String[]>();
        commands.put("getprop ro.product.model", argv("/system/bin/getprop", "ro.product.model"));
        commands.put("getprop ro.build.version.release",
                argv("/system/bin/getprop", "ro.build.version.release"));
        commands.put("getprop ro.build.version.sdk",
                argv("/system/bin/getprop", "ro.build.version.sdk"));
        commands.put("getprop ro.serialno", argv("/system/bin/getprop", "ro.serialno"));
        commands.put("wm size", argv("/system/bin/wm", "size"));
        commands.put("wm density", argv("/system/bin/wm", "density"));
        commands.put("cat /proc/sys/kernel/random/boot_id",
                argv("/system/bin/cat", "/proc/sys/kernel/random/boot_id"));
        commands.put("dumpsys SurfaceFlinger --display-id",
                argv("/system/bin/dumpsys", "SurfaceFlinger", "--display-id"));
        commands.put("dumpsys display", argv("/system/bin/dumpsys", "display"));
        commands.put("dumpsys window displays", argv("/system/bin/dumpsys", "window", "displays"));
        commands.put("dumpsys activity activities",
                argv("/system/bin/dumpsys", "activity", "activities"));
        commands.put("dumpsys activity recents",
                argv("/system/bin/dumpsys", "activity", "recents"));
        commands.put("dumpsys media_session", argv("/system/bin/dumpsys", "media_session"));
        commands.put("dumpsys activity services",
                argv("/system/bin/dumpsys", "activity", "services"));
        commands.put("am stack list", argv("/system/bin/am", "stack", "list"));
        commands.put("ps -A -o PID,UID,NAME",
                argv("/system/bin/ps", "-A", "-o", "PID,UID,NAME"));
        for (String path : new String[] {U2_JAR, APPLIST_DEX, SHELL_RUNNER,
                U2_JAR_ROOT, APPLIST_DEX_ROOT, SHELL_RUNNER_ROOT}) {
            commands.put("sha256sum " + path, argv("/system/bin/sha256sum", path));
            commands.put("sha256sum '" + path + "'", argv("/system/bin/sha256sum", path));
        }
        FIXED_COMMANDS = Collections.unmodifiableMap(commands);
    }

    private ShizukuServiceRules() {
    }

    public static boolean isTrustedUid(int uid) {
        return uid == 0 || uid == 2000;
    }

    public static String u2DirectoryForUid(int uid) {
        return pathForUid(uid, U2_DIRECTORY, U2_DIRECTORY_ROOT);
    }

    public static String u2TmpDirectoryForUid(int uid) {
        return pathForUid(uid, U2_TMP_DIRECTORY, U2_TMP_DIRECTORY_ROOT);
    }

    public static String u2JarForUid(int uid) {
        return pathForUid(uid, U2_JAR, U2_JAR_ROOT);
    }

    public static String appListDexForUid(int uid) {
        return pathForUid(uid, APPLIST_DEX, APPLIST_DEX_ROOT);
    }

    public static String shellRunnerForUid(int uid) {
        return pathForUid(uid, SHELL_RUNNER, SHELL_RUNNER_ROOT);
    }

    public static String shellRootForUid(int uid) {
        return pathForUid(uid, SHELL_ROOT, SHELL_ROOT_ROOT);
    }

    public static String shellRunnerTmpPrefixForUid(int uid) {
        return pathForUid(uid, SHELL_RUNNER_TMP_PREFIX, SHELL_RUNNER_TMP_PREFIX_ROOT);
    }

    private static String pathForUid(int uid, String shellPath, String rootPath) {
        switch (uid) {
            case 0: return rootPath;
            case 2000: return shellPath;
            default: return null;
        }
    }

    /** Parsed numeric identity fields from one {@code /proc/<pid>/stat} line. */
    public static final class ProcStat {
        public final int pid;
        public final char state;
        public final int pgid;
        public final long startTicks;

        public ProcStat(int pid, char state, int pgid, long startTicks) {
            this.pid = pid;
            this.state = state;
            this.pgid = pgid;
            this.startTicks = startTicks;
        }
    }

    /** Parsed {@code start_v1} line from a managed shell run directory. */
    public static final class ShellStartRecord {
        public final int pid;
        public final int pgid;
        public final long startTicks;
        public final String bootId;

        public ShellStartRecord(int pid, int pgid, long startTicks, String bootId) {
            this.pid = pid;
            this.pgid = pgid;
            this.startTicks = startTicks;
            this.bootId = bootId;
        }
    }

    /** Parsed arguments for {@code shellAction("start", ...)}. */
    public static final class ShellStartArgs {
        public final String runId;
        public final int deadlineSeconds;

        public ShellStartArgs(String runId, int deadlineSeconds) {
            this.runId = runId;
            this.deadlineSeconds = deadlineSeconds;
        }
    }

    /** Parsed arguments for {@code shellAction("check", ...)}. */
    public static final class ShellCheckArgs {
        public final String runId;
        public final int pid;
        public final int pgid;
        public final long startTicks;
        public final String bootId;

        public ShellCheckArgs(String runId, int pid, int pgid, long startTicks, String bootId) {
            this.runId = runId;
            this.pid = pid;
            this.pgid = pgid;
            this.startTicks = startTicks;
            this.bootId = bootId;
        }
    }

    /** Parsed arguments for {@code shellAction("signal", ...)}. */
    public static final class ShellSignalArgs {
        public final String runId;
        public final String signal;
        public final int pgid;
        public final String reason;

        public ShellSignalArgs(String runId, String signal, int pgid, String reason) {
            this.runId = runId;
            this.signal = signal;
            this.pgid = pgid;
            this.reason = reason;
        }
    }

    /** Strict lowercase 8-4-4-4-12 UUID matching {@code shellRunDir} and {@code boot_id}. */
    public static boolean isLowerUuid(String value) {
        return isUuidWithCase(value, false);
    }

    /** Case-insensitive 8-4-4-4-12 UUID matching display preparation identities. */
    public static boolean isUuid(String value) {
        return isUuidWithCase(value, true);
    }

    private static boolean isUuidWithCase(String value, boolean allowUpper) {
        if (value == null || value.length() != 36) {
            return false;
        }
        for (int i = 0; i < 36; i++) {
            char c = value.charAt(i);
            if (i == 8 || i == 13 || i == 18 || i == 23) {
                if (c != '-') {
                    return false;
                }
            } else {
                boolean lowerHex = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f');
                boolean upperHex = allowUpper && (c >= 'A' && c <= 'F');
                if (!lowerHex && !upperHex) {
                    return false;
                }
            }
        }
        return true;
    }

    public static boolean isValidPackageName(String pkg) {
        if (pkg == null || pkg.isEmpty() || pkg.length() > 256) {
            return false;
        }
        if (pkg.charAt(0) == '.' || pkg.charAt(pkg.length() - 1) == '.') {
            return false;
        }
        for (int i = 0; i < pkg.length(); i++) {
            char c = pkg.charAt(i);
            boolean ok = (c >= 'a' && c <= 'z')
                    || (c >= 'A' && c <= 'Z')
                    || (c >= '0' && c <= '9')
                    || c == '.' || c == '_';
            if (!ok) {
                return false;
            }
        }
        return true;
    }

    public static boolean isValidLauncherComponent(String component) {
        return component != null
                && !component.isEmpty()
                && component.length() <= 512
                && LAUNCHER_COMPONENT_PATTERN.matcher(component).matches();
    }

    public static boolean isValidShellReason(String reason) {
        return reason != null && SHELL_REASON_PATTERN.matcher(reason).matches();
    }

    public static boolean isValidArtifactTarget(String target) {
        return "applist_dex".equals(target) || "shell_runner".equals(target);
    }

    public static boolean isValidArtifactSize(String target, int size) {
        if ("applist_dex".equals(target)) {
            return size == (int) APPLIST_DEX_BYTES;
        }
        if ("shell_runner".equals(target)) {
            return size >= 1 && size <= MAX_SHELL_RUNNER_BYTES;
        }
        return false;
    }

    public static boolean isValidShellCommandSize(int size) {
        return size >= 1 && size <= MAX_SHELL_COMMAND_BYTES;
    }

    public static boolean isAppListCommand(String command) {
        return isAppListCommand(command, 2000) || isAppListCommand(command, 0);
    }

    public static boolean isAppListCommand(String command, int uid) {
        String dex = appListDexForUid(uid);
        if (command == null || dex == null) {
            return false;
        }
        if ("applist".equals(command)) {
            return true;
        }
        String baseUnquoted = "CLASSPATH=" + dex
                + " /system/bin/app_process /system/bin " + APPLIST_MAIN_CLASS;
        String baseQuoted = "CLASSPATH='" + dex
                + "' /system/bin/app_process /system/bin " + APPLIST_MAIN_CLASS;
        return command.equals(baseUnquoted)
                || command.equals(baseUnquoted + " 2>/dev/null")
                || command.equals(baseQuoted)
                || command.equals(baseQuoted + " 2>/dev/null");
    }

    public static int[] parseProcStatPids(String command) {
        if (command == null || !command.startsWith("proc_stat ")) {
            return null;
        }
        String[] parts = command.split(" ", -1);
        if (parts.length < 2 || parts.length - 1 > MAX_PROC_STAT_PIDS) {
            return null;
        }
        int[] pids = new int[parts.length - 1];
        for (int i = 1; i < parts.length; i++) {
            int pid = parsePositiveInt(parts[i], Integer.MAX_VALUE);
            if (pid < 1) {
                return null;
            }
            pids[i - 1] = pid;
        }
        return pids;
    }

    /**
     * Validates and resolves one whitelisted command string into an explicit
     * executable argv, or returns {@code null} when rejected (or handled by
     * {@link #isAppListCommand} / {@link #parseProcStatPids}).
     */
    public static String[] parseCommand(String command) {
        return parseCommand(command, 2000);
    }

    /** Immutable service name and args for a whitelisted direct IBinder.dump. */
    public static final class BinderDumpSpec {
        public final String serviceName;
        private final String[] argsValue;

        BinderDumpSpec(String serviceName, String... args) {
            this.serviceName = serviceName;
            this.argsValue = args.clone();
        }

        public String[] args() {
            return argsValue.clone();
        }
    }

    /**
     * Exact-match whitelist of high-frequency read-only dumpsys commands that
     * may be served by a direct IBinder.dump; every other command returns
     * {@code null} and runs through the process path.
     */
    public static BinderDumpSpec resolveBinderDumpSpec(String command) {
        if ("dumpsys display".equals(command)) {
            return new BinderDumpSpec("display");
        }
        if ("dumpsys SurfaceFlinger --display-id".equals(command)) {
            return new BinderDumpSpec("SurfaceFlinger", "--display-id");
        }
        if ("dumpsys activity activities".equals(command)) {
            return new BinderDumpSpec("activity", "activities");
        }
        if ("dumpsys activity recents".equals(command)) {
            return new BinderDumpSpec("activity", "recents");
        }
        if ("dumpsys window displays".equals(command)) {
            return new BinderDumpSpec("window", "displays");
        }
        return null;
    }

    /**
     * Immutable service name, args and mutation class of one whitelisted direct
     * {@code IBinder.shellCommand} call. {@code mutating} is true for commands
     * with a remote side effect; such a call may never fall back to a process
     * after crossing the binder boundary.
     */
    public static final class BinderShellSpec {
        public final String serviceName;
        public final boolean mutating;
        private final String[] argsValue;

        BinderShellSpec(String serviceName, boolean mutating, String... args) {
            this.serviceName = serviceName;
            this.mutating = mutating;
            this.argsValue = args.clone();
        }

        public String[] args() {
            return argsValue.clone();
        }
    }

    /**
     * Resolves one whitelisted {@code wm}/{@code am}/{@code cmd package}
     * command into the direct shellCommand form. The canonical argv produced by
     * {@link #parseCommand(String, int)} is the only input, so the direct path
     * and the process path accept exactly the same command set and can never
     * drift. Any other command returns {@code null}.
     */
    public static BinderShellSpec resolveBinderShellSpec(String command) {
        String[] argv = parseCommand(command, 2000);
        if (argv == null || argv.length < 2) {
            return null;
        }
        if ("/system/bin/wm".equals(argv[0])) {
            if (argv.length == 2 && ("size".equals(argv[1]) || "density".equals(argv[1]))) {
                return new BinderShellSpec("window", false, argv[1]);
            }
            return null;
        }
        if ("/system/bin/am".equals(argv[0])) {
            if (argv.length == 3 && "stack".equals(argv[1]) && "list".equals(argv[2])) {
                return new BinderShellSpec("activity", false,
                        Arrays.copyOfRange(argv, 1, argv.length));
            }
            if (argv.length == 9 && "start".equals(argv[1]) && "-W".equals(argv[2])) {
                return new BinderShellSpec("activity", true,
                        Arrays.copyOfRange(argv, 1, argv.length));
            }
            if (argv.length == 4 && "task".equals(argv[1]) && "focus".equals(argv[2])) {
                return new BinderShellSpec("activity", true,
                        Arrays.copyOfRange(argv, 1, argv.length));
            }
            if (argv.length == 4 && "stack".equals(argv[1]) && "remove".equals(argv[2])) {
                return new BinderShellSpec("activity", true,
                        Arrays.copyOfRange(argv, 1, argv.length));
            }
            if (argv.length == 5 && "display".equals(argv[1]) && "move-stack".equals(argv[2])) {
                return new BinderShellSpec("activity", true,
                        Arrays.copyOfRange(argv, 1, argv.length));
            }
            return null;
        }
        if ("/system/bin/cmd".equals(argv[0]) && argv.length >= 4
                && "package".equals(argv[1]) && "resolve-activity".equals(argv[2])) {
            return new BinderShellSpec("package", false,
                    Arrays.copyOfRange(argv, 2, argv.length));
        }
        return null;
    }

    /** The one process-internal boot identity read. */
    public static boolean isBootIdCommand(String command) {
        return "cat /proc/sys/kernel/random/boot_id".equals(command);
    }

    /**
     * The four fixed identity properties that may be read in-process. Every
     * other getprop keeps the process path.
     */
    public static String resolveSystemPropertyName(String command) {
        if ("getprop ro.product.model".equals(command)) {
            return "ro.product.model";
        }
        if ("getprop ro.build.version.release".equals(command)) {
            return "ro.build.version.release";
        }
        if ("getprop ro.build.version.sdk".equals(command)) {
            return "ro.build.version.sdk";
        }
        if ("getprop ro.serialno".equals(command)) {
            return "ro.serialno";
        }
        return null;
    }

    /** Immutable service name and args for a whitelisted direct input call. */
    public static final class BinderInputSpec {
        public final String serviceName;
        private final String[] argsValue;

        BinderInputSpec(String serviceName, String... args) {
            this.serviceName = serviceName;
            this.argsValue = args.clone();
        }

        public String[] args() {
            return argsValue.clone();
        }
    }

    /**
     * Resolves one whitelisted structured input command into the args of a
     * direct {@code IBinder.shellCommand("input")} call. The complete
     * validation stays in {@link #parseInput}, so the direct path and the
     * process path accept exactly the same input and reject everything else
     * with {@code null}.
     */
    public static BinderInputSpec resolveBinderInputSpec(String command) {
        if (command == null || command.isEmpty()
                || command.indexOf('\0') >= 0 || command.indexOf('\n') >= 0
                || command.indexOf('\r') >= 0) {
            return null;
        }
        String[] argv = parseInput(command.split(" ", -1));
        if (argv == null) {
            return null;
        }
        return new BinderInputSpec("input",
                Arrays.copyOfRange(argv, 1, argv.length));
    }

    /**
     * Validates one SurfaceFlinger id and resolves the fixed raw-screenshot
     * argv. The command never carries {@code -p}: the service must return the
     * uncompressed RGBA frame, and the caller validates that framing and the
     * actual payload length.
     */
    public static String[] parseScreenshotArgv(String sfid) {
        if (sfid == null || !SCREENSHOT_SFID_PATTERN.matcher(sfid).matches()) {
            return null;
        }
        try {
            if (Long.parseUnsignedLong(sfid) == 0L) {
                return null;
            }
        } catch (NumberFormatException e) {
            return null;
        }
        return argv("/system/bin/screencap", "-d", sfid);
    }

    static final class Thumbnail {
        final String[] argv;
        final int max;

        Thumbnail(String[] argv, int max) {
            this.argv = argv;
            this.max = max;
        }
    }

    /** Canonical uint64 from the visual bridge. The ordinary screenshot gate is unchanged. */
    public static boolean isVisualSfid(String value) {
        if (value == null || !SCREENSHOT_SFID_PATTERN.matcher(value).matches()) return false;
        try {
            return Long.toUnsignedString(Long.parseUnsignedLong(value)).equals(value);
        } catch (NumberFormatException invalid) {
            return false;
        }
    }

    static Thumbnail parseThumbnail(String arg) {
        if (arg == null || arg.length() > 24) return null;
        int space = arg.indexOf(' ');
        if (space < 1) return null;
        String sfid = arg.substring(0, space);
        String value = arg.substring(space + 1);
        if (!isVisualSfid(sfid) || !value.matches("[1-9][0-9]{1,2}")) return null;
        int max = Integer.parseInt(value);
        if (max < 32 || max > 256) return null;
        return new Thumbnail(argv("/system/bin/screencap", "-d", sfid), max);
    }

    public static String[] parseCommand(String command, int uid) {
        if (!isTrustedUid(uid) || command == null || command.isEmpty()
                || command.indexOf('\0') >= 0 || command.indexOf('\n') >= 0
                || command.indexOf('\r') >= 0) {
            return null;
        }
        String[] fixed = FIXED_COMMANDS.get(command);
        if (fixed != null) {
            if ("/system/bin/sha256sum".equals(fixed[0])) {
                String path = fixed[1];
                if (!path.equals(u2JarForUid(uid)) && !path.equals(appListDexForUid(uid))
                        && !path.equals(shellRunnerForUid(uid))) {
                    return null;
                }
            }
            return fixed.clone();
        }
        String[] parts = command.split(" ", -1);
        String[] inputArgv = parseInput(parts);
        if (inputArgv != null) {
            return inputArgv;
        }
        return parseAppLifecycleCommand(parts);
    }

    private static String[] parseInput(String[] parts) {
        if (parts.length < 5 || !"input".equals(parts[0]) || !"-d".equals(parts[1])) {
            return null;
        }
        int displayId = parseNonNegativeInt(parts[2], MAX_INPUT_DISPLAY_ID);
        if (displayId < 0) {
            return null;
        }
        if ("tap".equals(parts[3]) && parts.length == 6) {
            if (!validCoordinate(parts[4]) || !validCoordinate(parts[5])) {
                return null;
            }
            return argv("/system/bin/input", "-d", parts[2], "tap", parts[4], parts[5]);
        }
        if ("swipe".equals(parts[3]) && parts.length == 9) {
            if (!validCoordinate(parts[4]) || !validCoordinate(parts[5])
                    || !validCoordinate(parts[6]) || !validCoordinate(parts[7])) {
                return null;
            }
            int duration = parseNonNegativeInt(parts[8], MAX_SWIPE_MS);
            if (duration < MIN_SWIPE_MS) {
                return null;
            }
            return argv("/system/bin/input", "-d", parts[2], "swipe",
                    parts[4], parts[5], parts[6], parts[7], parts[8]);
        }
        if ("keyevent".equals(parts[3]) && parts.length == 5
                && KEYCODE_PATTERN.matcher(parts[4]).matches()) {
            return argv("/system/bin/input", "-d", parts[2], "keyevent", parts[4]);
        }
        if ("keycombination".equals(parts[3])) {
            if (parts.length < 6 || parts.length > 9) {
                return null;
            }
            int last = parts.length - 1;
            int previousRank = -1;
            for (int i = 4; i < last; i++) {
                int rank = keyModifierRank(parts[i]);
                if (rank < 0 || rank <= previousRank) {
                    return null;
                }
                previousRank = rank;
            }
            String mainKey = parts[last];
            if (!KEYCODE_PATTERN.matcher(mainKey).matches() || keyModifierRank(mainKey) >= 0) {
                return null;
            }
            String[] combination = parts.clone();
            combination[0] = "/system/bin/input";
            return combination;
        }
        return null;
    }

    /**
     * Canonical rank of one left-hand modifier keycode: CTRL &lt; ALT &lt; SHIFT
     * &lt; META. Any other token is -1. The strictly increasing rank check both
     * enforces the fixed order and rejects duplicates.
     */
    private static int keyModifierRank(String token) {
        switch (token) {
            case "KEYCODE_CTRL_LEFT": return 0;
            case "KEYCODE_ALT_LEFT": return 1;
            case "KEYCODE_SHIFT_LEFT": return 2;
            case "KEYCODE_META_LEFT": return 3;
            default: return -1;
        }
    }

    private static String[] parseAppLifecycleCommand(String[] parts) {
        // cmd package resolve-activity --brief --user 0 -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -p <pkg>
        if (parts.length == 12
                && "cmd".equals(parts[0]) && "package".equals(parts[1])
                && "resolve-activity".equals(parts[2]) && "--brief".equals(parts[3])
                && "--user".equals(parts[4]) && "0".equals(parts[5])
                && "-a".equals(parts[6]) && "android.intent.action.MAIN".equals(parts[7])
                && "-c".equals(parts[8]) && "android.intent.category.LAUNCHER".equals(parts[9])
                && "-p".equals(parts[10])) {
            String pkg = unwrapSingleQuotedPackage(parts[11]);
            if (pkg == null) {
                return null;
            }
            return argv("/system/bin/cmd", "package", "resolve-activity", "--brief",
                    "--user", "0", "-a", "android.intent.action.MAIN",
                    "-c", "android.intent.category.LAUNCHER", "-p", pkg);
        }
        // am start -W --display <displayID> -n <component> -f <flags>
        // Primary launches use NEW_TASK|MULTIPLE_TASK (0x18000000); virtual
        // launches additionally set EXCLUDE_FROM_RECENTS (0x18800000). No other
        // flag value is accepted.
        if (parts.length == 9
                && "am".equals(parts[0]) && "start".equals(parts[1])
                && "-W".equals(parts[2]) && "--display".equals(parts[3])
                && "-n".equals(parts[5]) && "-f".equals(parts[7])
                && ("0x18000000".equals(parts[8]) || "0x18800000".equals(parts[8]))) {
            if (parseNonNegativeInt(parts[4], MAX_APP_DISPLAY_ID) < 0
                    || !isValidLauncherComponent(parts[6])) {
                return null;
            }
            return argv("/system/bin/am", "start", "-W", "--display", parts[4],
                    "-n", parts[6], "-f", parts[8]);
        }
        // am task focus <taskID>
        if (parts.length == 4 && "am".equals(parts[0])
                && "task".equals(parts[1]) && "focus".equals(parts[2])) {
            if (parsePositiveInt(parts[3], MAX_TASK_ID) < 1) {
                return null;
            }
            return argv("/system/bin/am", "task", "focus", parts[3]);
        }
        // am stack remove <taskID>
        if (parts.length == 4 && "am".equals(parts[0])
                && "stack".equals(parts[1]) && "remove".equals(parts[2])) {
            if (parsePositiveInt(parts[3], MAX_TASK_ID) < 1) {
                return null;
            }
            return argv("/system/bin/am", "stack", "remove", parts[3]);
        }
        // am display move-stack <rootID> <targetDisplayID>
        if (parts.length == 5 && "am".equals(parts[0])
                && "display".equals(parts[1]) && "move-stack".equals(parts[2])) {
            if (parsePositiveInt(parts[3], MAX_TASK_ID) < 1
                    || parseNonNegativeInt(parts[4], MAX_APP_DISPLAY_ID) < 0) {
                return null;
            }
            return argv("/system/bin/am", "display", "move-stack", parts[3], parts[4]);
        }
        // dumpsys package <pkg>
        if (parts.length == 3 && "dumpsys".equals(parts[0]) && "package".equals(parts[1])) {
            String pkg = unwrapSingleQuotedPackage(parts[2]);
            if (pkg == null) {
                return null;
            }
            return argv("/system/bin/dumpsys", "package", pkg);
        }
        // cmd package list packages -U --user <userID> <pkg>
        if (parts.length == 8 && "cmd".equals(parts[0]) && "package".equals(parts[1])
                && "list".equals(parts[2]) && "packages".equals(parts[3])
                && "-U".equals(parts[4]) && "--user".equals(parts[5])) {
            if (parseUserId(parts[6]) < 0) {
                return null;
            }
            String pkg = unwrapSingleQuotedPackage(parts[7]);
            if (pkg == null) {
                return null;
            }
            return argv("/system/bin/cmd", "package", "list", "packages", "-U",
                    "--user", parts[6], pkg);
        }
        // pm list packages -U --user <userID> <pkg>
        if (parts.length == 7 && "pm".equals(parts[0]) && "list".equals(parts[1])
                && "packages".equals(parts[2]) && "-U".equals(parts[3])
                && "--user".equals(parts[4])) {
            if (parseUserId(parts[5]) < 0) {
                return null;
            }
            String pkg = unwrapSingleQuotedPackage(parts[6]);
            if (pkg == null) {
                return null;
            }
            return argv("/system/bin/pm", "list", "packages", "-U", "--user", parts[5], pkg);
        }
        // am force-stop --user <userID> <pkg>
        if (parts.length == 5 && "am".equals(parts[0])
                && "force-stop".equals(parts[1]) && "--user".equals(parts[2])) {
            if (parseUserId(parts[3]) < 0) {
                return null;
            }
            String pkg = unwrapSingleQuotedPackage(parts[4]);
            if (pkg == null) {
                return null;
            }
            return argv("/system/bin/am", "force-stop", "--user", parts[3], pkg);
        }
        return null;
    }

    /**
     * Parses {@code /proc/<pid>/stat} safely by slicing after the last {@code ')'}
     * so spaces and parentheses in {@code comm} never shift field indices.
     */
    public static ProcStat parseProcStat(String statLine) {
        if (statLine == null) {
            return null;
        }
        String trimmed = trimCrLf(statLine);
        if (trimmed.isEmpty()) {
            return null;
        }
        int open = trimmed.indexOf('(');
        int close = trimmed.lastIndexOf(')');
        if (open <= 0 || close <= open) {
            return null;
        }
        String pidText = trimmed.substring(0, open).trim();
        int pid = parsePositiveInt(pidText, Integer.MAX_VALUE);
        if (pid < 1) {
            return null;
        }
        List<String> fields = splitWhitespace(trimmed.substring(close + 1));
        if (fields.size() <= PROC_STAT_START_TICKS_OFFSET) {
            return null;
        }
        String stateToken = fields.get(PROC_STAT_STATE_OFFSET);
        if (stateToken.length() != 1) {
            return null;
        }
        char state = stateToken.charAt(0);
        int pgid = parseNonNegativeInt(fields.get(PROC_STAT_PGID_OFFSET), Integer.MAX_VALUE);
        if (pgid < 0) {
            return null;
        }
        long startTicks = parsePositiveLong(fields.get(PROC_STAT_START_TICKS_OFFSET));
        if (startTicks <= 0L) {
            return null;
        }
        return new ProcStat(pid, state, pgid, startTicks);
    }

    /** Parses one {@code start_v1<TAB>pid<TAB>pgid<TAB>start_ticks<TAB>boot_id} line. */
    public static ShellStartRecord parseShellStartLine(String line) {
        if (line == null) {
            return null;
        }
        String trimmed = trimCrLf(line);
        String[] parts = trimmed.split("\t", -1);
        if (parts.length != 5 || !"start_v1".equals(parts[0])) {
            return null;
        }
        int pid = parsePositiveInt(parts[1], Integer.MAX_VALUE);
        int pgid = parsePositiveInt(parts[2], Integer.MAX_VALUE);
        if (pid < 1 || pgid < 1) {
            return null;
        }
        long ticks = 0L;
        if (!parts[3].isEmpty()) {
            ticks = parsePositiveLong(parts[3]);
            if (ticks <= 0L) {
                return null;
            }
        }
        String bootId = parts[4].trim();
        if (bootId.isEmpty() || bootId.length() > 64) {
            return null;
        }
        return new ShellStartRecord(pid, pgid, ticks, bootId);
    }

    public static ShellStartArgs parseShellStartArg(String arg) {
        if (arg == null) {
            return null;
        }
        String[] parts = arg.split(" ", -1);
        if (parts.length != 2 || !isLowerUuid(parts[0])) {
            return null;
        }
        int deadlineSeconds = parsePositiveInt(parts[1], MAX_SHELL_DEADLINE_SECONDS);
        if (deadlineSeconds < 1) {
            return null;
        }
        return new ShellStartArgs(parts[0], deadlineSeconds);
    }

    public static ShellCheckArgs parseShellCheckArg(String arg) {
        if (arg == null) {
            return null;
        }
        String[] parts = arg.split(" ", -1);
        if (parts.length != 5 || !isLowerUuid(parts[0])) {
            return null;
        }
        int pid = parsePositiveInt(parts[1], Integer.MAX_VALUE);
        int pgid = parsePositiveInt(parts[2], Integer.MAX_VALUE);
        if (pid < 1 || pgid < 1) {
            return null;
        }
        long startTicks = parseNonNegativeLong(parts[3]);
        if (startTicks < 0L) {
            return null;
        }
        String bootId = parts[4];
        if (!isLowerUuid(bootId)) {
            return null;
        }
        return new ShellCheckArgs(parts[0], pid, pgid, startTicks, bootId);
    }

    public static ShellSignalArgs parseShellSignalArg(String arg) {
        if (arg == null) {
            return null;
        }
        String[] parts = arg.split(" ", -1);
        if (parts.length < 3 || parts.length > 4 || !isLowerUuid(parts[0])) {
            return null;
        }
        String signal = parts[1];
        if (!"TERM".equals(signal) && !"KILL".equals(signal)) {
            return null;
        }
        int pgid = parsePositiveInt(parts[2], Integer.MAX_VALUE);
        if (pgid < 1) {
            return null;
        }
        String reason = null;
        if (parts.length == 4) {
            if (!isValidShellReason(parts[3])) {
                return null;
            }
            reason = parts[3];
        }
        return new ShellSignalArgs(parts[0], signal, pgid, reason);
    }

    public static int parseUserId(String value) {
        return parseNonNegativeInt(value, MAX_USER_ID);
    }

    public static int parsePositiveInt(String value, int maxVal) {
        int parsed = parseNonNegativeInt(value, maxVal);
        return parsed > 0 ? parsed : -1;
    }

    public static int parseNonNegativeInt(String value, int maxVal) {
        if (value == null || value.isEmpty() || value.length() > 10) {
            return -1;
        }
        long acc = 0L;
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c < '0' || c > '9') {
                return -1;
            }
            acc = acc * 10L + (c - '0');
            if (acc > maxVal) {
                return -1;
            }
        }
        return (int) acc;
    }

    public static long parsePositiveLong(String value) {
        long parsed = parseNonNegativeLong(value);
        return parsed > 0L ? parsed : -1L;
    }

    public static long parseNonNegativeLong(String value) {
        if (value == null || value.isEmpty() || value.length() > 19) {
            return -1L;
        }
        long acc = 0L;
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c < '0' || c > '9') {
                return -1L;
            }
            long digit = c - '0';
            if (acc > (Long.MAX_VALUE - digit) / 10L) {
                return -1L;
            }
            acc = acc * 10L + digit;
        }
        return acc;
    }

    private static String unwrapSingleQuotedPackage(String token) {
        if (token == null || token.isEmpty()) {
            return null;
        }
        String raw = token;
        if (raw.length() >= 2 && raw.charAt(0) == '\'' && raw.charAt(raw.length() - 1) == '\'') {
            raw = raw.substring(1, raw.length() - 1);
        }
        return isValidPackageName(raw) ? raw : null;
    }

    private static boolean validCoordinate(String value) {
        return parseNonNegativeInt(value, MAX_COORDINATE) >= 0;
    }

    private static List<String> splitWhitespace(String text) {
        List<String> out = new ArrayList<String>(24);
        int i = 0;
        int n = text.length();
        while (i < n) {
            while (i < n && text.charAt(i) <= ' ') {
                i++;
            }
            if (i >= n) {
                break;
            }
            int start = i;
            while (i < n && text.charAt(i) > ' ') {
                i++;
            }
            out.add(text.substring(start, i));
        }
        return out;
    }

    private static String trimCrLf(String value) {
        int end = value.length();
        while (end > 0) {
            char c = value.charAt(end - 1);
            if (c != '\n' && c != '\r') {
                break;
            }
            end--;
        }
        return end == value.length() ? value : value.substring(0, end);
    }

    private static String[] argv(String... values) {
        return values;
    }
}
