package com.mobileuse.vnext.shizuku;

import java.util.Arrays;

/**
 * Pure JVM tests for {@link ShizukuServiceRules}: command whitelist,
 * safe last-{@code ')'} {@code /proc/<pid>/stat} parsing, UUID validation,
 * and shell/artifact parameter checks.
 */
public final class ShizukuRulesTest {

    private static final String VALID_RUN_ID = "0f0e0d0c-0b0a-4908-8706-050403020100";
    private static final String UPPER_RUN_ID = "0F0E0D0C-0B0A-4908-8706-050403020100";

    public static void main(String[] args) {
        testCommandWhitelist();
        testCommandRejections();
        testUidScopedPathsAndCommands();
        testAppListAndProcStatCommands();
        testRawScreenshotArgv();
        binderDumpSpecs();
        binderInputSpecs();
        binderShellSpecs();
        systemPropertyWhitelist();
        testProcStatParsing();
        testUuidValidation();
        testShellAndArtifactParameters();
        System.out.println("ShizukuRulesTest passed");
    }

    private static void testCommandWhitelist() {
        checkArgv("getprop ro.product.model", "/system/bin/getprop", "ro.product.model");
        checkArgv("cat /proc/sys/kernel/random/boot_id",
                "/system/bin/cat", "/proc/sys/kernel/random/boot_id");
        checkArgv("dumpsys window displays", "/system/bin/dumpsys", "window", "displays");
        checkArgv("dumpsys activity activities", "/system/bin/dumpsys", "activity", "activities");
        checkArgv("dumpsys activity recents", "/system/bin/dumpsys", "activity", "recents");
        checkArgv("dumpsys media_session", "/system/bin/dumpsys", "media_session");
        checkArgv("dumpsys activity services", "/system/bin/dumpsys", "activity", "services");
        checkArgv("am stack list", "/system/bin/am", "stack", "list");
        checkArgv("ps -A -o PID,UID,NAME", "/system/bin/ps", "-A", "-o", "PID,UID,NAME");

        checkArgv("sha256sum '/data/local/tmp/mobile-use-vnext-shizuku/u2.jar'",
                "/system/bin/sha256sum", "/data/local/tmp/mobile-use-vnext-shizuku/u2.jar");
        checkArgv("sha256sum '/data/local/tmp/mobile-use-vnext-shizuku/applist.dex'",
                "/system/bin/sha256sum", "/data/local/tmp/mobile-use-vnext-shizuku/applist.dex");
        checkArgv("sha256sum /data/local/tmp/mobile-use-vnext-shizuku/applist.dex",
                "/system/bin/sha256sum", "/data/local/tmp/mobile-use-vnext-shizuku/applist.dex");
        checkArgv("sha256sum '/data/local/tmp/mobile-use-shell-runner.sh'",
                "/system/bin/sha256sum", "/data/local/tmp/mobile-use-shell-runner.sh");
        checkArgv("sha256sum /data/local/tmp/mobile-use-shell-runner.sh",
                "/system/bin/sha256sum", "/data/local/tmp/mobile-use-shell-runner.sh");

        checkArgv("cmd package resolve-activity --brief --user 0 -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -p 'com.mobileuse.probe'",
                "/system/bin/cmd", "package", "resolve-activity", "--brief", "--user", "0",
                "-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER",
                "-p", "com.mobileuse.probe");
        checkArgv("am start -W --display 12 -n com.mobileuse.probe/.ProbeActivity -f 0x18000000",
                "/system/bin/am", "start", "-W", "--display", "12",
                "-n", "com.mobileuse.probe/.ProbeActivity", "-f", "0x18000000");
        checkArgv("am start -W --display 12 -n com.mobileuse.probe/.ProbeActivity -f 0x18800000",
                "/system/bin/am", "start", "-W", "--display", "12",
                "-n", "com.mobileuse.probe/.ProbeActivity", "-f", "0x18800000");
        checkArgv("am task focus 42", "/system/bin/am", "task", "focus", "42");
        checkArgv("am stack remove 42", "/system/bin/am", "stack", "remove", "42");
        checkArgv("am display move-stack 42 7",
                "/system/bin/am", "display", "move-stack", "42", "7");
        checkArgv("dumpsys package 'com.mobileuse.probe'",
                "/system/bin/dumpsys", "package", "com.mobileuse.probe");
        checkArgv("cmd package list packages -U --user 10 'com.mobileuse.probe'",
                "/system/bin/cmd", "package", "list", "packages", "-U",
                "--user", "10", "com.mobileuse.probe");
        checkArgv("pm list packages -U --user 0 com.mobileuse.probe",
                "/system/bin/pm", "list", "packages", "-U",
                "--user", "0", "com.mobileuse.probe");
        checkArgv("am force-stop --user 0 'com.mobileuse.probe'",
                "/system/bin/am", "force-stop", "--user", "0", "com.mobileuse.probe");
        checkArgv("input -d 2 tap 100 200",
                "/system/bin/input", "-d", "2", "tap", "100", "200");
        checkArgv("input -d 0 keyevent KEYCODE_0",
                "/system/bin/input", "-d", "0", "keyevent", "KEYCODE_0");
        checkArgv("input -d 12 keyevent KEYCODE_DPAD_LEFT",
                "/system/bin/input", "-d", "12", "keyevent", "KEYCODE_DPAD_LEFT");
        checkArgv("input -d 12 keycombination KEYCODE_CTRL_LEFT KEYCODE_SHIFT_LEFT KEYCODE_DPAD_LEFT",
                "/system/bin/input", "-d", "12", "keycombination",
                "KEYCODE_CTRL_LEFT", "KEYCODE_SHIFT_LEFT", "KEYCODE_DPAD_LEFT");
        checkArgv("input -d 0 keycombination KEYCODE_META_LEFT KEYCODE_A",
                "/system/bin/input", "-d", "0", "keycombination", "KEYCODE_META_LEFT", "KEYCODE_A");
        checkArgv("input -d 0 keycombination KEYCODE_CTRL_LEFT KEYCODE_ALT_LEFT KEYCODE_SHIFT_LEFT KEYCODE_META_LEFT KEYCODE_A",
                "/system/bin/input", "-d", "0", "keycombination", "KEYCODE_CTRL_LEFT",
                "KEYCODE_ALT_LEFT", "KEYCODE_SHIFT_LEFT", "KEYCODE_META_LEFT", "KEYCODE_A");
    }

    private static void testCommandRejections() {
        String[] rejected = {
            null,
            "",
            "sh -c id",
            "su -c id",
            "am force-stop --user -1 com.mobileuse.probe",
            "am force-stop --user 100000 com.mobileuse.probe",
            "am force-stop --user 0 'com.mobileuse.probe;id'",
            "dumpsys package .bad.pkg",
            "dumpsys package bad.pkg.",
            "am start -W --display -1 -n com.mobileuse.probe/.ProbeActivity -f 0x18000000",
            "am start -W --display 0 -n com.mobileuse.probe/bad;act -f 0x18000000",
            "am start -W --display 12 -n com.mobileuse.probe/.ProbeActivity -f 0x18000001",
            "am task focus 0",
            "am stack remove 0",
            "am display move-stack 0 1",
            "sha256sum /data/local/tmp/other.dex",
            "dumpsys package com.mobileuse.probe\nid",
            "dumpsys package com.mobileuse.probe\0",
            "input -d 2 keyevent 3",
            "input -d 2 keyevent 4",
            "input -d 2 keyevent BACK",
            "input -d 2 keyevent keycode_back",
            "input -d 2 keyevent KEYCODE_",
            "input -d 2 keyevent KEYCODE_" + "AAAAAAAAAA" + "AAAAAAAAAA"
                    + "AAAAAAAAAA" + "AAAAAAAAAA" + "AAAAAAAAAA" + "AAAAAAAAAA",
            "input -d 2 keyevent KEYCODE_A-B",
            "input -d 2 keyevent -t KEYCODE_3",
            "input -d 2 keycombination KEYCODE_A",
            "input -d 2 keycombination KEYCODE_SHIFT_LEFT KEYCODE_CTRL_LEFT KEYCODE_A",
            "input -d 2 keycombination KEYCODE_CTRL_LEFT KEYCODE_CTRL_LEFT KEYCODE_A",
            "input -d 2 keycombination KEYCODE_CTRL_LEFT KEYCODE_ALT_LEFT KEYCODE_SHIFT_LEFT KEYCODE_META_LEFT KEYCODE_CTRL_LEFT KEYCODE_A",
            "input -d 2 keycombination KEYCODE_CTRL_LEFT KEYCODE_CTRL_LEFT",
            "input -d 2 keycombination KEYCODE_CTRL_LEFT KEYCODE_A extra",
            "input -d 2 keycombination -t KEYCODE_CTRL_LEFT KEYCODE_A",
            "input -d 2 keycombination KEYCODE_CTRL_LEFT 3"
        };
        for (String command : rejected) {
            check(ShizukuServiceRules.parseCommand(command) == null,
                    "command must be rejected: " + command);
        }
    }

    private static void testUidScopedPathsAndCommands() {
        String localTmp = "/data/local/tmp/";
        for (int uid : new int[] {0, 2000}) {
            String suffix = uid == 0 ? "-root" : "";
            int otherUid = uid == 0 ? 2000 : 0;
            String directory = localTmp + "mobile-use-vnext-shizuku" + suffix;
            String jar = directory + "/u2.jar";
            String dex = directory + "/applist.dex";
            String runner = localTmp + "mobile-use-shell-runner" + suffix + ".sh";
            check(ShizukuServiceRules.isTrustedUid(uid), "trusted UID " + uid);
            check(directory.equals(ShizukuServiceRules.u2DirectoryForUid(uid)), "u2 directory");
            check((directory + "/u2-tmp").equals(ShizukuServiceRules.u2TmpDirectoryForUid(uid)),
                    "u2 temporary directory");
            check(jar.equals(ShizukuServiceRules.u2JarForUid(uid)), "u2 jar");
            check(dex.equals(ShizukuServiceRules.appListDexForUid(uid)), "applist dex");
            check(runner.equals(ShizukuServiceRules.shellRunnerForUid(uid)), "shell runner");
            check((localTmp + "mobile-use-shell" + suffix)
                    .equals(ShizukuServiceRules.shellRootForUid(uid)), "shell root");
            check((localTmp + ".mobile-use-shell-runner" + suffix + ".sh.tmp.")
                    .equals(ShizukuServiceRules.shellRunnerTmpPrefixForUid(uid)), "runner temp");

            for (String path : new String[] {jar, dex, runner}) {
                for (String argument : new String[] {path, "'" + path + "'"}) {
                    String command = "sha256sum " + argument;
                    check(Arrays.equals(new String[] {"/system/bin/sha256sum", path},
                            ShizukuServiceRules.parseCommand(command, uid)),
                            "checksum accepted in owning UID: " + command);
                    check(ShizukuServiceRules.parseCommand(command, otherUid) == null,
                            "checksum rejected across UID: " + command);
                }
            }
            check(ShizukuServiceRules.parseCommand("wm size", uid) != null, "shared command");
            check(ShizukuServiceRules.isAppListCommand("applist", uid), "shared applist token");
            for (String classpath : new String[] {dex, "'" + dex + "'"}) {
                for (String redirect : new String[] {"", " 2>/dev/null"}) {
                    String command = "CLASSPATH=" + classpath + " /system/bin/app_process"
                            + " /system/bin com.mobileuse.applist.AppList" + redirect;
                    check(ShizukuServiceRules.isAppListCommand(command), "known applist form");
                    check(ShizukuServiceRules.isAppListCommand(command, uid), "own applist form");
                    check(!ShizukuServiceRules.isAppListCommand(command, otherUid),
                            "applist form rejected across UID");
                }
            }
        }
        for (int uid : new int[] {-1, 2001}) {
            check(!ShizukuServiceRules.isTrustedUid(uid), "untrusted UID " + uid);
            check(ShizukuServiceRules.u2DirectoryForUid(uid) == null
                    && ShizukuServiceRules.u2TmpDirectoryForUid(uid) == null
                    && ShizukuServiceRules.u2JarForUid(uid) == null
                    && ShizukuServiceRules.appListDexForUid(uid) == null
                    && ShizukuServiceRules.shellRunnerForUid(uid) == null
                    && ShizukuServiceRules.shellRootForUid(uid) == null
                    && ShizukuServiceRules.shellRunnerTmpPrefixForUid(uid) == null,
                    "no path for untrusted UID");
            check(ShizukuServiceRules.parseCommand("wm size", uid) == null,
                    "untrusted UID cannot use shared commands");
            check(!ShizukuServiceRules.isAppListCommand("applist", uid),
                    "untrusted UID cannot use applist token");
        }
    }

    private static void testAppListAndProcStatCommands() {
        check(ShizukuServiceRules.isAppListCommand("applist"), "applist token accepted");
        check(ShizukuServiceRules.isAppListCommand(
                "CLASSPATH='/data/local/tmp/mobile-use-vnext-shizuku/applist.dex' /system/bin/app_process /system/bin com.mobileuse.applist.AppList 2>/dev/null"),
                "quoted applist shell command accepted");
        check(ShizukuServiceRules.isAppListCommand(
                "CLASSPATH=/data/local/tmp/mobile-use-vnext-shizuku/applist.dex /system/bin/app_process /system/bin com.mobileuse.applist.AppList"),
                "unquoted applist command accepted");
        check(!ShizukuServiceRules.isAppListCommand(
                "CLASSPATH=/data/local/tmp/evil.dex /system/bin/app_process /system/bin com.mobileuse.applist.AppList"),
                "other dex path must be rejected");

        int[] pids = ShizukuServiceRules.parseProcStatPids("proc_stat 12 345 6789");
        check(pids != null && pids.length == 3 && pids[0] == 12 && pids[1] == 345 && pids[2] == 6789,
                "proc_stat pids parsed");
        check(ShizukuServiceRules.parseProcStatPids("proc_stat") == null, "empty proc_stat rejected");
        check(ShizukuServiceRules.parseProcStatPids("proc_stat 0") == null, "pid 0 rejected");
        check(ShizukuServiceRules.parseProcStatPids("proc_stat 12 abc") == null, "non-numeric pid rejected");

        StringBuilder tooMany = new StringBuilder("proc_stat");
        for (int i = 1; i <= 129; i++) {
            tooMany.append(' ').append(i);
        }
        check(ShizukuServiceRules.parseProcStatPids(tooMany.toString()) == null,
                "over 128 pids rejected");
    }

    private static void testProcStatParsing() {
        // Fields after ')': 0=state(S), 1=ppid(100), 2=pgid(4567), ..., 19=starttime(987654321)
        String tricky = "4567 (my (weird) comm 1) S 100 4567 4567 0 -1 4194304 10 0 0 0 1 2 0 0 20 0 4 0 987654321 1000 100 0 0 0\n";
        ShizukuServiceRules.ProcStat parsed = ShizukuServiceRules.parseProcStat(tricky);
        check(parsed != null, "tricky comm must parse");
        check(parsed.pid == 4567, "pid must be 4567");
        check(parsed.state == 'S', "state must be S");
        check(parsed.pgid == 4567, "pgid must be 4567");
        check(parsed.startTicks == 987654321L, "startTicks must be 987654321");

        String zombie = "99 (sh) Z 1 99 99 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 555 0 0\n";
        ShizukuServiceRules.ProcStat z = ShizukuServiceRules.parseProcStat(zombie);
        check(z != null && z.state == 'Z' && z.pgid == 99 && z.startTicks == 555L,
                "zombie stat must parse state Z");

        check(ShizukuServiceRules.parseProcStat("") == null, "empty stat rejected");
        check(ShizukuServiceRules.parseProcStat("123 (no-close S 1 123") == null, "missing ')' rejected");
        check(ShizukuServiceRules.parseProcStat("123 (short) S 1 123") == null, "truncated stat rejected");
        check(ShizukuServiceRules.parseProcStat(
                "123 (zero) S 1 123 123 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0") == null,
                "zero startTicks rejected");
    }

    private static void testUuidValidation() {
        check(ShizukuServiceRules.isLowerUuid(VALID_RUN_ID), "lowercase uuid accepted");
        check(!ShizukuServiceRules.isLowerUuid(UPPER_RUN_ID), "uppercase uuid rejected for runId");
        check(ShizukuServiceRules.isUuid(UPPER_RUN_ID), "uppercase uuid accepted for general UUID");
        check(!ShizukuServiceRules.isLowerUuid("../0f0e0d0c-0b0a-4908-8706-050403020100"),
                "path traversal rejected");
        check(!ShizukuServiceRules.isLowerUuid("0f0e0d0c-0b0a-4908-8706-05040302010g"),
                "non-hex rejected");
        check(!ShizukuServiceRules.isUuid("0f0e0d0c0b0a49088706050403020100"),
                "missing hyphens rejected");
    }

    private static void testShellAndArtifactParameters() {
        ShizukuServiceRules.ShellStartRecord start = ShizukuServiceRules.parseShellStartLine(
                "start_v1\t123\t123\t456\t" + VALID_RUN_ID + "\n");
        check(start != null && start.pid == 123 && start.pgid == 123
                && start.startTicks == 456L && VALID_RUN_ID.equals(start.bootId),
                "start_v1 parsed");
        ShizukuServiceRules.ShellStartRecord fastExit = ShizukuServiceRules.parseShellStartLine(
                "start_v1\t123\t123\t\t" + VALID_RUN_ID);
        check(fastExit != null && fastExit.startTicks == 0L, "empty startTicks parsed as 0");
        check(ShizukuServiceRules.parseShellStartLine("start_v2\t123\t123\t456\tboot") == null,
                "start_v2 rejected");

        check(ShizukuServiceRules.parseShellStartArg(VALID_RUN_ID + " 30") != null,
                "shell start arg accepted");
        check(ShizukuServiceRules.parseShellStartArg(VALID_RUN_ID + " 0") == null,
                "zero deadline rejected");
        check(ShizukuServiceRules.parseShellStartArg(UPPER_RUN_ID + " 30") == null,
                "uppercase runId in shell start rejected");

        check(ShizukuServiceRules.parseShellCheckArg(
                VALID_RUN_ID + " 100 100 0 " + VALID_RUN_ID) != null,
                "shell check arg with 0 ticks accepted");
        check(ShizukuServiceRules.parseShellCheckArg(
                VALID_RUN_ID + " 0 100 10 " + VALID_RUN_ID) == null,
                "shell check arg with pid 0 rejected");

        ShizukuServiceRules.ShellSignalArgs sig = ShizukuServiceRules.parseShellSignalArg(
                VALID_RUN_ID + " TERM 456 timeout");
        check(sig != null && "TERM".equals(sig.signal) && sig.pgid == 456
                && "timeout".equals(sig.reason), "signal TERM with reason accepted");
        check(ShizukuServiceRules.parseShellSignalArg(VALID_RUN_ID + " KILL 456") != null,
                "signal KILL without reason accepted");
        check(ShizukuServiceRules.parseShellSignalArg(VALID_RUN_ID + " INT 456") == null,
                "unsupported signal rejected");
        check(ShizukuServiceRules.parseShellSignalArg(VALID_RUN_ID + " TERM 456 bad/reason") == null,
                "invalid reason rejected");

        check(ShizukuServiceRules.isValidArtifactSize("applist_dex", 4316), "applist_dex size 4316");
        check(!ShizukuServiceRules.isValidArtifactSize("applist_dex", 4315), "wrong applist size");
        check(ShizukuServiceRules.isValidArtifactSize("shell_runner", 1), "shell_runner min 1");
        check(ShizukuServiceRules.isValidArtifactSize("shell_runner", 65536), "shell_runner max 65536");
        check(!ShizukuServiceRules.isValidArtifactSize("shell_runner", 0), "shell_runner 0 rejected");
        check(!ShizukuServiceRules.isValidArtifactSize("shell_runner", 65537), "shell_runner 65537 rejected");
        check(!ShizukuServiceRules.isValidArtifactSize("u2_jar", 4316), "unknown artifact rejected");

        check(ShizukuServiceRules.isValidShellCommandSize(1), "cmd min 1");
        check(ShizukuServiceRules.isValidShellCommandSize(65536), "cmd max 65536");
        check(!ShizukuServiceRules.isValidShellCommandSize(0), "cmd 0 rejected");
        check(!ShizukuServiceRules.isValidShellCommandSize(65537), "cmd 65537 rejected");
    }

    private static void testRawScreenshotArgv() {
        check(Arrays.equals(new String[] {"/system/bin/screencap", "-d", "4294967295"},
                ShizukuServiceRules.parseScreenshotArgv("4294967295")),
                "raw screenshot argv keeps the decimal sfid and drops -p");
        check(Arrays.equals(new String[] {"/system/bin/screencap", "-d", "7"},
                ShizukuServiceRules.parseScreenshotArgv("7")), "single-digit sfid accepted");
        check(ShizukuServiceRules.SCREENSHOT_TIMEOUT_RESULT == -4,
                "screenshot timeout result uses the reserved negative code");
        for (String rejected : new String[] {null, "", "0", "00", "-1", "+1", " 1", "1 ",
                "1.0", "abc", "18446744073709551616", "000000000000000000000"}) {
            check(ShizukuServiceRules.parseScreenshotArgv(rejected) == null,
                    "screenshot sfid must be rejected: " + rejected);
        }
    }

    private static void binderDumpSpecs() {
        String[][] cases = {
            {"dumpsys display", "display"},
            {"dumpsys SurfaceFlinger --display-id", "SurfaceFlinger", "--display-id"},
            {"dumpsys activity activities", "activity", "activities"},
            {"dumpsys activity recents", "activity", "recents"},
            {"dumpsys window displays", "window", "displays"},
        };
        for (String[] c : cases) {
            ShizukuServiceRules.BinderDumpSpec spec =
                    ShizukuServiceRules.resolveBinderDumpSpec(c[0]);
            check(spec != null && spec.serviceName.equals(c[1]), "spec for " + c[0]);
            check(Arrays.equals(spec.args(), Arrays.copyOfRange(c, 2, c.length)),
                    "spec args for " + c[0]);
        }
        for (String rejected : new String[] {null, "", "dumpsys", "dumpsys battery",
                "dumpsys display ", " dumpsys display", "dumpsys  display", "Dumpsys display",
                "dumpsys display -a", "dumpsys window", "dumpsys activity",
                "dumpsys activity activities x", "dumpsys SurfaceFlinger",
                "dumpsys activity recent", "dumpsys window displays;id"}) {
            check(ShizukuServiceRules.resolveBinderDumpSpec(rejected) == null,
                    "dump spec must be rejected: " + rejected);
        }
    }

    private static void binderShellSpecs() {
        String[][] cases = {
            {"wm size", "window", "false", "size"},
            {"wm density", "window", "false", "density"},
            {"am stack list", "activity", "false", "stack", "list"},
            {"cmd package resolve-activity --brief --user 0 -a android.intent.action.MAIN "
                    + "-c android.intent.category.LAUNCHER -p com.example.app",
                    "package", "false", "resolve-activity", "--brief", "--user", "0",
                    "-a", "android.intent.action.MAIN", "-c",
                    "android.intent.category.LAUNCHER", "-p", "com.example.app"},
            {"am start -W --display 0 -n com.example.app/.Main -f 0x18000000",
                    "activity", "true", "start", "-W", "--display", "0",
                    "-n", "com.example.app/.Main", "-f", "0x18000000"},
            {"am task focus 42", "activity", "true", "task", "focus", "42"},
            {"am stack remove 42", "activity", "true", "stack", "remove", "42"},
            {"am display move-stack 42 7", "activity", "true", "display", "move-stack",
                    "42", "7"},
        };
        for (String[] c : cases) {
            ShizukuServiceRules.BinderShellSpec spec =
                    ShizukuServiceRules.resolveBinderShellSpec(c[0]);
            check(spec != null && spec.serviceName.equals(c[1]), "shell spec for " + c[0]);
            check(spec.mutating == Boolean.parseBoolean(c[2]),
                    "mutation class for " + c[0]);
            check(Arrays.equals(spec.args(), Arrays.copyOfRange(c, 3, c.length)),
                    "shell args for " + c[0]);
        }
        for (String rejected : new String[] {null, "", "wm", "wm size extra", "wm bad",
                "am stack", "am stack list extra", "am start", "am start -W --display 0",
                "am task focus 0", "am task focus 42 extra", "am force-stop --user 0 com.example.app",
                "am display move-stack 42", "cmd package list packages -U --user 0 com.example.app",
                "cmd package resolve-activity", "dumpsys display", "input -d 0 tap 1 1",
                "wm size;id"}) {
            check(ShizukuServiceRules.resolveBinderShellSpec(rejected) == null,
                    "shell spec must be rejected: " + rejected);
        }
    }

    private static void systemPropertyWhitelist() {
        check(ShizukuServiceRules.isBootIdCommand("cat /proc/sys/kernel/random/boot_id"),
                "boot_id exact command");
        check(!ShizukuServiceRules.isBootIdCommand("cat  /proc/sys/kernel/random/boot_id"),
                "boot_id double space rejected");
        String[][] props = {
            {"getprop ro.product.model", "ro.product.model"},
            {"getprop ro.build.version.release", "ro.build.version.release"},
            {"getprop ro.build.version.sdk", "ro.build.version.sdk"},
            {"getprop ro.serialno", "ro.serialno"},
        };
        for (String[] prop : props) {
            check(prop[1].equals(ShizukuServiceRules.resolveSystemPropertyName(prop[0])),
                    "property " + prop[0]);
        }
        for (String rejected : new String[] {null, "", "getprop", "getprop ro.product.brand",
                "getprop ro.serialno ", " getprop ro.serialno",
                "getprop ro.serialno\n", "getprop  ro.serialno"}) {
            check(ShizukuServiceRules.resolveSystemPropertyName(rejected) == null,
                    "property must be rejected: " + rejected);
        }
    }

    private static void binderInputSpecs() {
        String[][] cases = {
            {"input -d 2 tap 100 200", "-d", "2", "tap", "100", "200"},
            {"input -d 0 keyevent KEYCODE_0", "-d", "0", "keyevent", "KEYCODE_0"},
            {"input -d 12 swipe 100 200 300 400 250",
                    "-d", "12", "swipe", "100", "200", "300", "400", "250"},
            {"input -d 12 keycombination KEYCODE_CTRL_LEFT KEYCODE_SHIFT_LEFT KEYCODE_DPAD_LEFT",
                    "-d", "12", "keycombination",
                    "KEYCODE_CTRL_LEFT", "KEYCODE_SHIFT_LEFT", "KEYCODE_DPAD_LEFT"},
            {"input -d 0 keycombination KEYCODE_META_LEFT KEYCODE_A",
                    "-d", "0", "keycombination", "KEYCODE_META_LEFT", "KEYCODE_A"},
        };
        for (String[] c : cases) {
            ShizukuServiceRules.BinderInputSpec spec =
                    ShizukuServiceRules.resolveBinderInputSpec(c[0]);
            check(spec != null && "input".equals(spec.serviceName),
                    "input spec for " + c[0]);
            check(Arrays.equals(spec.args(), Arrays.copyOfRange(c, 1, c.length)),
                    "input spec args for " + c[0]);
        }
        String[] rejected = {
            null, "", "input", "input -d", "input -d 2", "input -d 2 tap",
            "input -d 2 tap 1", "input -d 2 tap 1 1 extra",
            "input -d 10000 tap 1 1", "input -d 2 tap -1 1",
            "input -d 2 tap 1 1000001", "input -d 2 swipe 1 1 2 2 49",
            "input -d 2 swipe 1 1 2 2 2001", "input -d 2 keyevent BACK",
            "input -d 2 keyevent KEYCODE_A-B",
            "input -d 2 keycombination KEYCODE_A",
            "input -d 2 keycombination KEYCODE_SHIFT_LEFT KEYCODE_CTRL_LEFT KEYCODE_A",
            "input -d 2 keycombination KEYCODE_CTRL_LEFT KEYCODE_CTRL_LEFT KEYCODE_A",
            "input -d 12 keycombination KEYCODE_CTRL_LEFT 3",
            "input -d 2 tap 1 1\n", "input -d 2 tap 1 1\r",
            "input -d 2 tap 1 1\0", "Input -d 2 tap 1 1",
            "dumpsys display", "am task focus 3",
        };
        for (String command : rejected) {
            check(ShizukuServiceRules.resolveBinderInputSpec(command) == null,
                    "input spec must be rejected: " + command);
        }
    }

    private static void checkArgv(String command, String... expected) {
        String[] actual = ShizukuServiceRules.parseCommand(command);
        check(actual != null && Arrays.equals(actual, expected),
                "unexpected argv for " + command);
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
