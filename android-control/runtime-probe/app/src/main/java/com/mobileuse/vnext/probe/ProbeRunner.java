package com.mobileuse.vnext.probe;

import android.content.ComponentName;
import android.content.Context;
import android.content.ServiceConnection;
import android.content.SharedPreferences;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.net.Credentials;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.Build;
import android.os.IBinder;
import android.os.ParcelFileDescriptor;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;

import org.json.JSONObject;

import java.io.BufferedReader;
import java.io.Closeable;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.FilterInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.URL;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.Callable;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.FutureTask;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;

import rikka.shizuku.Shizuku;

/**
 * Orchestrates one self-contained probe run. A run starts from a fresh private
 * run directory and empty service ports, performs the Go-process checks, the
 * private AF_UNIX check and the Shizuku checks, then stops every child and
 * records whether the two service ports closed. The result page stays alive
 * with the app process so the host can read the run after the children stop.
 */
final class ProbeRunner implements Runnable {

    private static final int PORT_SERVICE = 19880;
    private static final int PORT_MCP = 19882;
    private static final long CAP_FULL = 4L << 20;
    private static final long CAP_LIMIT = 1L << 20;
    private static final long CAP_SCREENSHOT = 24L << 20;
    private static final long EARLY_CLOSE_BYTES = 512L * 1024;
    private static final int MODE_FULL = 0;
    private static final int MODE_EARLY_CLOSE = 1;
    private static final int MODE_OVER_LIMIT = 2;
    private static final String SERVICE_TAG = "mobileuse-probe";
    private static final String PROCESS_SUFFIX = "probe";

    private final Context context;
    private final ProbeReport report;
    private final File filesDir;
    private final String nativeDir;

    private final String agentToken;
    private final String controlToken;
    private final String mcpToken;
    private final String unixToken;

    private String serviceExe;
    private String mcpExe;
    private String unixExe;
    private boolean serviceExecOk;
    private boolean mcpExecOk;
    private long runNumber;
    private File runDir;
    private File stateDir;

    private volatile Process serviceProcess;
    private volatile Process mcpProcess;
    private volatile Process unixProcess;
    private volatile Latch permissionSignal;
    private volatile Latch bindSignal;
    private volatile Latch disconnectSignal;
    private volatile Shizuku.UserServiceArgs userServiceArgs;
    private volatile ServiceConnection userServiceConnection;

    ProbeRunner(Context context, ProbeReport report) {
        this.context = context;
        this.report = report;
        this.filesDir = context.getFilesDir();
        this.nativeDir = context.getApplicationInfo().nativeLibraryDir;
        this.agentToken = randomHex(32);
        String control = randomHex(32);
        this.controlToken = control.equals(agentToken) ? randomHex(32) : control;
        String mcp = randomHex(32);
        this.mcpToken = mcp.equals(agentToken) || mcp.equals(controlToken) ? randomHex(32) : mcp;
        String unix = randomHex(32);
        this.unixToken = unix.equals(agentToken) || unix.equals(controlToken) || unix.equals(mcpToken)
                ? randomHex(32) : unix;
    }

    /** Called by the activity's Shizuku permission listener. */
    void onPermissionResult(int requestCode, int grantResult) {
        Latch signal = permissionSignal;
        if (signal != null) {
            signal.set(Integer.valueOf(grantResult));
        }
    }

    @Override
    public void run() {
        try {
            runNumber = nextRunNumber();
            report.put("probe.run", runNumber);
            report.put("probe.done", Boolean.FALSE);
            recordAppInfo();
            if (!prepareRun()) {
                report.step("run", "aborted", "prepare");
                return;
            }
            execVersions();
            if (serviceExecOk) {
                runServiceChecks();
            } else {
                report.step("go_service", "skipped", "blocked_by_exec");
            }
            if (mcpExecOk) {
                runMcpChecks();
            } else {
                report.step("go_mcp", "skipped", "blocked_by_exec");
            }
            runUnixProbe();
            runShizukuChecks();
        } catch (Throwable error) {
            report.step("runner", "failed", simpleName(error));
        } finally {
            stopChildren();
            cleanupFiles();
            report.step("run", "done", "run=" + runNumber);
            report.finish();
        }
    }

    private long nextRunNumber() {
        SharedPreferences preferences = context.getSharedPreferences("probe", Context.MODE_PRIVATE);
        long next = preferences.getInt("run", 0) + 1L;
        preferences.edit().putInt("run", (int) next).commit();
        return next;
    }

    private void recordAppInfo() {
        String packageName = context.getPackageName();
        report.put("probe.package", packageName);
        try {
            PackageInfo info = context.getPackageManager().getPackageInfo(packageName, 0);
            report.put("probe.version_name", info.versionName == null ? "" : info.versionName);
            report.put("probe.version_code", info.versionCode);
        } catch (PackageManager.NameNotFoundException e) {
            report.put("probe.version_name", "");
            report.put("probe.version_code", -1);
        }
        ApplicationInfo app = context.getApplicationInfo();
        report.put("probe.debuggable", (app.flags & ApplicationInfo.FLAG_DEBUGGABLE) != 0);
        report.put("probe.extract_native_libs",
                new File(nativeDir, "libdevice_service.so").isFile());
        report.put("probe.abi", Build.SUPPORTED_ABIS.length > 0 ? Build.SUPPORTED_ABIS[0] : "");
        report.put("probe.uid", android.os.Process.myUid());
        report.put("probe.pid", android.os.Process.myPid());
        report.put("paths.native_library_dir", nativeDir);
        report.put("paths.files_dir", filesDir.getAbsolutePath());
        report.step("app_info", "ok", "uid=" + android.os.Process.myUid() + ",abi="
                + (Build.SUPPORTED_ABIS.length > 0 ? Build.SUPPORTED_ABIS[0] : "?"));
    }

    private boolean prepareRun() {
        File base = new File(filesDir, "probe-run");
        deleteRecursively(base);
        if (!base.mkdirs()) {
            report.step("run_dir", "failed", "mkdir");
            return false;
        }
        runDir = base;
        stateDir = new File(base, "state");
        if (!stateDir.mkdirs()) {
            report.step("run_dir", "failed", "state_mkdir");
            return false;
        }
        writeSmall(new File(base, "u2.jar"));
        writeSmall(new File(base, "applist.dex"));
        writeSmall(new File(base, "no-adb"));
        if (!portFree(PORT_SERVICE)) {
            report.step("ports", "failed", "port_in_use_" + PORT_SERVICE);
            return false;
        }
        if (!portFree(PORT_MCP)) {
            report.step("ports", "failed", "port_in_use_" + PORT_MCP);
            return false;
        }
        report.step("run_dir", "ok", "run=" + runNumber);
        return true;
    }

    private void execVersions() {
        serviceExe = new File(nativeDir, "libdevice_service.so").getAbsolutePath();
        mcpExe = new File(nativeDir, "libdevice_mcp.so").getAbsolutePath();
        unixExe = new File(nativeDir, "libunixprobe.so").getAbsolutePath();
        serviceExecOk = runVersion("service", serviceExe);
        mcpExecOk = runVersion("mcp", mcpExe);
    }

    private boolean runVersion(String name, String executable) {
        try {
            report.put("exec." + name + "_sha256", sha256Of(new File(executable)));
        } catch (IOException e) {
            report.put("exec." + name + "_sha256", "");
        }
        Process process = null;
        try {
            process = new ProcessBuilder(executable, "-version").redirectErrorStream(true).start();
            String output = readBounded(process.getInputStream(), 4096);
            boolean exited = process.waitFor(10, TimeUnit.SECONDS);
            int exit = exited ? process.exitValue() : -1;
            if (!exited) {
                process.destroyForcibly();
            }
            String version = output == null ? "" : output.trim();
            report.put("exec." + name + "_version", version);
            report.put("exec." + name + "_exit", exit);
            boolean ok = exit == 0 && !version.isEmpty();
            report.step("exec_" + name, ok ? "ok" : "failed", "exit=" + exit + ",version=" + version);
            return ok;
        } catch (IOException e) {
            report.put("exec." + name + "_version", "");
            report.put("exec." + name + "_exit", -1);
            report.step("exec_" + name, "failed", simpleName(e));
            return false;
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            if (process != null) {
                process.destroyForcibly();
            }
            report.put("exec." + name + "_version", "");
            report.put("exec." + name + "_exit", -1);
            report.step("exec_" + name, "failed", "interrupted");
            return false;
        }
    }

    private void runServiceChecks() {
        File config = new File(runDir, "service.json");
        if (!writeServiceConfig(config)) {
            report.step("service_start", "failed", "config");
            return;
        }
        File log = new File(runDir, "service.log");
        try {
            serviceProcess = startRedirected(new String[] {serviceExe, "-config", config.getAbsolutePath()}, log);
        } catch (IOException e) {
            report.step("service_start", "failed", simpleName(e));
            return;
        }
        report.step("service_start", "ok", "pid=" + pidOf(serviceProcess));

        JSONObject health = waitHealth(20);
        if (health == null) {
            report.step("service_health", "failed", "timeout");
            return;
        }
        int contract = health.optInt("contract_version", -1);
        report.put("service.port", PORT_SERVICE);
        report.put("service.health_status", health.optString("status", ""));
        report.put("service.contract_version", contract);
        report.put("service.release_version", health.optString("release_version", ""));
        report.step("service_health", "ok", "status=" + health.optString("status", "")
                + ",contract=" + contract);

        HttpResult status = post("http://127.0.0.1:" + PORT_SERVICE + "/api/status", new String[] {
                "Authorization", "Bearer " + agentToken,
                "X-Mobile-Use-Contract", String.valueOf(contract),
                "Content-Type", "application/json"
        }, "{}", 5000);
        JSONObject statusBody = parse(status.body);
        if (status.code == 200 && statusBody != null) {
            boolean canStart = statusBody.optBoolean("can_start", true);
            report.put("service.can_start", canStart);
            report.put("service.blocking_code", statusBody.optString("blocking_code", ""));
            report.step("service_status", canStart ? "failed" : "ok", "can_start=" + canStart);
        } else {
            report.put("service.can_start", true);
            report.put("service.blocking_code", "");
            report.step("service_status", "failed", "http=" + status.code);
        }

        File secondLog = new File(runDir, "service-second.log");
        try {
            Process second = startRedirected(new String[] {serviceExe, "-config", config.getAbsolutePath()}, secondLog);
            boolean exited = second.waitFor(10, TimeUnit.SECONDS);
            int exit = exited ? second.exitValue() : -1;
            if (!exited) {
                second.destroyForcibly();
            }
            report.put("lock.second_exit", exit);
            report.step("lock", exit == 3 ? "ok" : "failed", "second_exit=" + exit);
        } catch (IOException e) {
            report.put("lock.second_exit", -1);
            report.step("lock", "failed", simpleName(e));
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            report.put("lock.second_exit", -1);
            report.step("lock", "failed", "interrupted");
        }
        JSONObject afterLock = waitHealth(5);
        report.put("lock.first_health_after", afterLock == null ? -1 : 200);
        report.step("lock_health", afterLock == null ? "failed" : "ok",
                afterLock == null ? "unreachable" : "status=" + afterLock.optString("status", ""));
    }

    private void runMcpChecks() {
        File config = new File(runDir, "mcp.json");
        if (!writeMcpConfig(config)) {
            report.step("mcp_start", "failed", "config");
            return;
        }
        File log = new File(runDir, "mcp.log");
        try {
            mcpProcess = startRedirected(new String[] {mcpExe, "-config", config.getAbsolutePath(),
                    "-transport", "http"}, log);
        } catch (IOException e) {
            report.step("mcp_start", "failed", simpleName(e));
            return;
        }
        if (!waitPort(PORT_MCP, 10)) {
            report.step("mcp_start", "failed", "port_timeout");
            return;
        }
        report.step("mcp_start", "ok", "pid=" + pidOf(mcpProcess));

        String body = initializeBody();
        String[] accept = new String[] {
                "Content-Type", "application/json",
                "Accept", "application/json, text/event-stream"
        };
        HttpResult unauth = post("http://127.0.0.1:" + PORT_MCP + "/mcp", accept, body, 8000);
        report.put("mcp.unauth_status", unauth.code);
        report.put("mcp.unauth_www_authenticate", unauth.wwwAuthenticate == null ? "" : unauth.wwwAuthenticate);
        report.step("mcp_unauth", unauth.code == 401 ? "ok" : "failed", "status=" + unauth.code);

        HttpResult auth = post("http://127.0.0.1:" + PORT_MCP + "/mcp", new String[] {
                "Authorization", "Bearer " + mcpToken,
                "Content-Type", "application/json",
                "Accept", "application/json, text/event-stream"
        }, body, 15000);
        report.put("mcp.init_status", auth.code);
        report.put("mcp.init_content_type", auth.contentType == null ? "" : auth.contentType);
        recordInitialize(auth);
    }

    private void recordInitialize(HttpResult result) {
        String protocol = "";
        String server = "";
        String body = result.body == null ? "" : result.body;
        JSONObject direct = body.trim().startsWith("{") ? parse(body) : null;
        if (direct != null) {
            String[] found = initializeFields(direct);
            protocol = found[0];
            server = found[1];
        } else {
            for (String line : body.split("\n")) {
                String trimmed = line.trim();
                if (!trimmed.startsWith("data:")) {
                    continue;
                }
                String data = trimmed.substring(5).trim();
                if (!data.startsWith("{")) {
                    continue;
                }
                JSONObject event = parse(data);
                if (event == null) {
                    continue;
                }
                String[] found = initializeFields(event);
                if (!found[0].isEmpty() || !found[1].isEmpty()) {
                    protocol = found[0];
                    server = found[1];
                    break;
                }
            }
        }
        report.put("mcp.init_protocol_version", protocol);
        report.put("mcp.init_server_name", server);
        boolean ok = result.code == 200
                && "2025-11-25".equals(protocol)
                && "mobile-use-vnext".equals(server);
        report.step("mcp_init", ok ? "ok" : "failed", "status=" + result.code
                + ",protocol=" + protocol + ",server=" + server);
    }

    private static String[] initializeFields(JSONObject event) {
        String[] found = new String[] {"", ""};
        JSONObject result = event.optJSONObject("result");
        if (result == null) {
            return found;
        }
        found[0] = result.optString("protocolVersion", "");
        JSONObject serverInfo = result.optJSONObject("serverInfo");
        if (serverInfo != null) {
            found[1] = serverInfo.optString("name", "");
        }
        return found;
    }

    private void runUnixProbe() {
        if (!serviceExecOk) {
            report.step("unix", "skipped", "blocked_by_exec");
            return;
        }
        File socket = new File(filesDir, "probe.sock");
        socket.delete();
        BlockingQueue<String> lines = new LinkedBlockingQueue<String>();
        try {
            unixProcess = new ProcessBuilder(unixExe, "-socket", socket.getAbsolutePath())
                    .redirectErrorStream(true)
                    .start();
        } catch (IOException e) {
            report.step("unix", "failed", simpleName(e));
            return;
        }
        Thread reader = new Thread(new LineReader(unixProcess.getInputStream(), lines), "probe-unix-lines");
        reader.setDaemon(true);
        reader.start();

        String first = pollLine(lines, 10000);
        boolean listening = "listening=1".equals(first);
        boolean tokenEcho = false;
        int clientPeerUid = -1;
        int mode = -1;
        if (listening) {
            LocalSocket client = new LocalSocket();
            try {
                client.connect(new LocalSocketAddress(socket.getAbsolutePath(),
                        LocalSocketAddress.Namespace.FILESYSTEM));
                client.setSoTimeout(10000);
                // Read the socket mode before the exchange: the peer removes the
                // path as it exits, and the mode must come from the live socket.
                StructStat stat = Os.stat(socket.getAbsolutePath());
                mode = stat.st_mode & 0777;
                OutputStream output = client.getOutputStream();
                output.write((unixToken + "\n").getBytes("UTF-8"));
                output.flush();
                BufferedReader responses = new BufferedReader(
                        new InputStreamReader(client.getInputStream(), "UTF-8"));
                String reply = responses.readLine();
                tokenEcho = unixToken.equals(reply);
                Credentials peer = client.getPeerCredentials();
                if (peer != null) {
                    clientPeerUid = peer.getUid();
                }
            } catch (Exception e) {
                report.step("unix_connect", "failed", simpleName(e));
            } finally {
                closeQuietly(client);
            }
        } else {
            report.step("unix_listen", "failed", first == null ? "timeout" : first);
        }

        boolean exited = false;
        int exit = -1;
        try {
            exited = unixProcess.waitFor(8, TimeUnit.SECONDS);
            if (exited) {
                exit = unixProcess.exitValue();
            } else {
                unixProcess.destroyForcibly();
            }
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            unixProcess.destroyForcibly();
        }
        int serverUid = -1;
        int serverPeerUid = -1;
        String modeLine = "";
        try {
            reader.join(2000);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
        String line;
        while ((line = pollLine(lines, 50)) != null) {
            if (line.startsWith("uid=")) {
                serverUid = parseInt(line.substring(4), -1);
            } else if (line.startsWith("peer_uid=")) {
                serverPeerUid = parseInt(line.substring(9), -1);
            } else if (line.startsWith("mode=")) {
                modeLine = line.substring(5);
            }
        }
        report.put("unix.path", socket.getAbsolutePath());
        report.put("unix.mode", mode < 0 ? "unavailable" : String.format(Locale.US, "%03o", mode));
        report.put("unix.server_uid", serverUid);
        report.put("unix.server_peer_uid", serverPeerUid);
        report.put("unix.client_uid", android.os.Process.myUid());
        report.put("unix.client_peer_uid", clientPeerUid);
        report.put("unix.token_echo", tokenEcho);
        report.put("unix.client_exit", exit);
        boolean ok = listening && tokenEcho && exit == 0 && mode == 0600
                && clientPeerUid == android.os.Process.myUid()
                && serverPeerUid == android.os.Process.myUid();
        report.step("unix", ok ? "ok" : "failed", "mode=" + (mode < 0 ? "unavailable"
                : String.format(Locale.US, "%03o", mode)) + ",client_peer=" + clientPeerUid
                + ",server_peer=" + serverPeerUid + ",go_mode=" + modeLine);
    }

    private void runShizukuChecks() {
        boolean binder = false;
        for (int attempt = 0; attempt < 20 && !binder; attempt++) {
            try {
                binder = Shizuku.pingBinder();
            } catch (Throwable error) {
                binder = false;
            }
            if (!binder) {
                sleep(250);
            }
        }
        report.put("shizuku.binder", binder);
        if (!binder) {
            report.step("shizuku", "unavailable", "binder");
            return;
        }
        int version = -1;
        int serviceVersion = -1;
        try {
            version = Shizuku.getVersion();
            serviceVersion = Shizuku.getLatestServiceVersion();
        } catch (Throwable error) {
            report.step("shizuku_version", "failed", simpleName(error));
        }
        report.put("shizuku.version", version);
        report.put("shizuku.service_version", serviceVersion);

        int permission;
        try {
            permission = Shizuku.checkSelfPermission();
        } catch (Throwable error) {
            report.put("shizuku.permission_state", "unavailable");
            report.step("shizuku_permission", "failed", simpleName(error));
            return;
        }
        report.put("shizuku.permission_attempt", 1);
        if (permission != PackageManager.PERMISSION_GRANTED) {
            report.put("shizuku.permission_requested", true);
            boolean rationale = false;
            try {
                rationale = Shizuku.shouldShowRequestPermissionRationale();
            } catch (Throwable ignored) {
                // Only an informational field.
            }
            report.put("shizuku.permission_rationale", rationale);
            permissionSignal = new Latch();
            try {
                Shizuku.requestPermission(0);
            } catch (Throwable error) {
                report.put("shizuku.permission_state", "unavailable");
                report.step("shizuku_permission", "failed", simpleName(error));
                return;
            }
            boolean answered = permissionSignal.await(30000);
            try {
                permission = Shizuku.checkSelfPermission();
            } catch (Throwable error) {
                permission = PackageManager.PERMISSION_DENIED;
            }
            String state = permission == PackageManager.PERMISSION_GRANTED ? "granted"
                    : answered ? "denied" : "timeout";
            report.put("shizuku.permission_state", state);
            report.step("shizuku_permission", "granted".equals(state) ? "ok" : "failed",
                    "state=" + state);
            if (permission != PackageManager.PERMISSION_GRANTED) {
                return;
            }
        } else {
            report.put("shizuku.permission_requested", false);
            report.put("shizuku.permission_state", "granted");
            report.put("shizuku.permission_rationale", false);
            report.step("shizuku_permission", "ok", "state=granted");
        }

        IProbeUserService service = bindUserService();
        if (service == null) {
            return;
        }
        try {
            String identity = service.identity();
            Map<String, String> fields = parseFields(identity, ';');
            report.put("shizuku.user_service.uid", parseInt(fields.get("uid"), -1));
            report.put("shizuku.user_service.pid", parseInt(fields.get("pid"), -1));
            report.put("shizuku.user_service.setype", fields.get("setype") == null ? "" : fields.get("setype"));
            report.put("shizuku.user_service.tag", SERVICE_TAG);
            report.put("shizuku.user_service.suffix", PROCESS_SUFFIX);
            report.step("shizuku_identity", "ok", "uid=" + fields.get("uid")
                    + ",setype=" + fields.get("setype"));

            int zero = service.exitCode("exit 0");
            int seven = service.exitCode("exit 7");
            report.put("shizuku.exit_codes.zero", zero);
            report.put("shizuku.exit_codes.seven", seven);
            report.step("shizuku_exit_codes", zero == 0 && seven == 7 ? "ok" : "failed",
                    "zero=" + zero + ",seven=" + seven);

            recordSample(service, MODE_FULL, "streams.sample_full", CAP_FULL);
            recordSample(service, MODE_EARLY_CLOSE, "streams.sample_early_close", CAP_FULL);
            recordSample(service, MODE_OVER_LIMIT, "streams.sample_over_limit", CAP_LIMIT);
            recordScreenshot(service);
        } catch (Throwable error) {
            report.step("shizuku_call", "failed", simpleName(error));
        } finally {
            unbindUserService();
            IProbeUserService rebound = bindUserService();
            report.put("shizuku.unbind.rebind", rebound != null);
            report.step("shizuku_rebind", rebound != null ? "ok" : "failed", "");
            if (rebound != null) {
                unbindUserService();
            }
        }
    }

    private IProbeUserService bindUserService() {
        bindSignal = new Latch();
        disconnectSignal = new Latch();
        userServiceArgs = new Shizuku.UserServiceArgs(new ComponentName(
                context.getPackageName(), ProbeUserService.class.getName()))
                .daemon(false)
                .processNameSuffix(PROCESS_SUFFIX)
                .tag(SERVICE_TAG)
                .version(1);
        userServiceConnection = new ServiceConnection() {
            @Override
            public void onServiceConnected(ComponentName name, IBinder binder) {
                Latch signal = bindSignal;
                if (signal != null) {
                    signal.set(binder);
                }
            }

            @Override
            public void onServiceDisconnected(ComponentName name) {
                Latch signal = disconnectSignal;
                if (signal != null) {
                    signal.set(Boolean.TRUE);
                }
            }
        };
        try {
            Shizuku.bindUserService(userServiceArgs, userServiceConnection);
        } catch (Throwable error) {
            report.step("shizuku_bind", "failed", simpleName(error));
            return null;
        }
        Object value = bindSignal.await(20000) ? bindSignal.value() : null;
        if (!(value instanceof IBinder)) {
            report.put("shizuku.user_service.uid", -1);
            report.put("shizuku.user_service.pid", -1);
            report.put("shizuku.user_service.setype", "");
            report.step("shizuku_bind", "failed", "timeout");
            return null;
        }
        report.step("shizuku_bind", "ok", "");
        return IProbeUserService.Stub.asInterface((IBinder) value);
    }

    private void unbindUserService() {
        if (userServiceConnection == null || userServiceArgs == null) {
            return;
        }
        disconnectSignal = new Latch();
        try {
            Shizuku.unbindUserService(userServiceArgs, userServiceConnection, true);
        } catch (Throwable error) {
            report.step("shizuku_unbind", "failed", simpleName(error));
        }
        boolean disconnected = disconnectSignal.await(10000);
        report.put("shizuku.unbind.disconnected", disconnected);
        report.step("shizuku_unbind", disconnected ? "ok" : "failed", "");
        userServiceConnection = null;
        userServiceArgs = null;
    }

    private void recordSample(IProbeUserService service, int mode, String key, long cap) {
        ParcelFileDescriptor[] pipe;
        try {
            pipe = ParcelFileDescriptor.createPipe();
        } catch (IOException e) {
            report.step(key, "failed", simpleName(e));
            return;
        }
        final ParcelFileDescriptor readSide = pipe[0];
        final long readCap = cap;
        FutureTask<BoundedStreamReader.ReadResult> task =
                new FutureTask<BoundedStreamReader.ReadResult>(new Callable<BoundedStreamReader.ReadResult>() {
                    @Override
                    public BoundedStreamReader.ReadResult call() throws Exception {
                        InputStream input = new FileInputStream(readSide.getFileDescriptor());
                        try {
                            return BoundedStreamReader.read(input, readCap);
                        } finally {
                            closeQuietly(input);
                            closeQuietly(readSide);
                        }
                    }
                });
        Thread reader = new Thread(task, "probe-sample-" + mode);
        reader.setDaemon(true);
        reader.start();

        String outcome = null;
        String callError = null;
        try {
            outcome = service.streamSample(pipe[1], mode);
        } catch (Throwable error) {
            callError = simpleName(error);
        } finally {
            closeQuietly(pipe[1]);
        }
        BoundedStreamReader.ReadResult read = awaitRead(task, readSide);

        Map<String, String> fields = parseFields(outcome, ';');
        long declared = parseLong(fields.get("declared"), ProbeSample.BYTES);
        long wrote = parseLong(fields.get("wrote"), -1);
        String sha = fields.get("sha256");
        boolean outcomeOk = "ok".equals(fields.get("status")) && declared > 0 && wrote == declared;
        boolean digestMatches = sha != null && read != null && sha.equals(read.sha256);
        if (mode == MODE_FULL) {
            digestMatches = digestMatches && ProbeSample.EXPECTED_SHA256.equals(read.sha256);
        }
        String verdict = StreamVerdict.classify(read, declared, digestMatches, outcomeOk);
        report.put(key + ".status", verdict);
        report.put(key + ".declared", declared);
        report.put(key + ".received", read == null ? -1 : read.bytes);
        if (mode == MODE_FULL) {
            report.put(key + ".digest_match", digestMatches);
        }
        report.put(key + ".outcome", fields.get("status") == null ? "" : fields.get("status"));
        String expected = mode == MODE_FULL ? StreamVerdict.COMPLETE
                : mode == MODE_EARLY_CLOSE ? StreamVerdict.TRUNCATED : StreamVerdict.OVER_LIMIT;
        if (callError != null) {
            report.step(key, "failed", "call=" + callError + ",status=" + verdict);
        } else {
            report.step(key, expected.equals(verdict) ? "ok" : "failed", "status=" + verdict);
        }
    }

    private void recordScreenshot(IProbeUserService service) {
        ParcelFileDescriptor[] pipe;
        try {
            pipe = ParcelFileDescriptor.createPipe();
        } catch (IOException e) {
            report.step("streams.screenshot", "failed", simpleName(e));
            return;
        }
        final ParcelFileDescriptor readSide = pipe[0];
        final byte[][] head = new byte[1][];
        FutureTask<BoundedStreamReader.ReadResult> task =
                new FutureTask<BoundedStreamReader.ReadResult>(new Callable<BoundedStreamReader.ReadResult>() {
                    @Override
                    public BoundedStreamReader.ReadResult call() throws Exception {
                        InputStream input = new FileInputStream(readSide.getFileDescriptor());
                        HeadCaptureStream capture = new HeadCaptureStream(input, 32);
                        try {
                            return BoundedStreamReader.read(capture, CAP_SCREENSHOT);
                        } finally {
                            head[0] = capture.head();
                            closeQuietly(capture);
                            closeQuietly(readSide);
                        }
                    }
                });
        Thread reader = new Thread(task, "probe-screenshot");
        reader.setDaemon(true);
        reader.start();

        String outcome = null;
        String callError = null;
        try {
            outcome = service.streamScreenshot(pipe[1]);
        } catch (Throwable error) {
            callError = simpleName(error);
        } finally {
            closeQuietly(pipe[1]);
        }
        BoundedStreamReader.ReadResult read = awaitRead(task, readSide);
        Map<String, String> fields = parseFields(outcome, ';');
        long declared = parseLong(fields.get("bytes"), -1);
        String sha = fields.get("sha256");
        boolean outcomeOk = "ok".equals(fields.get("status")) && declared >= 0
                && read != null && declared == read.bytes;
        boolean digestMatches = sha != null && read != null && sha.equals(read.sha256);
        long expected = declared >= 0 ? declared : (read == null ? 0 : read.bytes);
        String verdict = StreamVerdict.classify(read, expected, digestMatches, outcomeOk);
        byte[] captured = head[0];
        boolean png = isPng(captured);
        int width = png ? readInt(captured, 16) : -1;
        int height = png ? readInt(captured, 20) : -1;
        report.put("streams.screenshot.status", verdict);
        report.put("streams.screenshot.bytes", read == null ? -1 : read.bytes);
        report.put("streams.screenshot.png", png);
        report.put("streams.screenshot.width", width);
        report.put("streams.screenshot.height", height);
        boolean ok = callError == null && StreamVerdict.COMPLETE.equals(verdict) && png;
        report.step("streams.screenshot", ok ? "ok" : "failed",
                "status=" + verdict + ",png=" + png + "," + width + "x" + height
                        + (callError == null ? "" : ",call=" + callError));
    }

    private BoundedStreamReader.ReadResult awaitRead(
            FutureTask<BoundedStreamReader.ReadResult> task, ParcelFileDescriptor readSide) {
        try {
            return task.get(10, TimeUnit.SECONDS);
        } catch (Exception e) {
            task.cancel(true);
            closeQuietly(readSide);
            return null;
        }
    }

    private void stopChildren() {
        stopService();
        stopMcp();
        stopUnix();
    }

    private void stopService() {
        Process process = serviceProcess;
        if (process == null) {
            report.put("stops.service.signal", "none");
            report.put("stops.service.exit", -1);
            report.put("stops.service.port_closed", portClosed(PORT_SERVICE));
            report.step("stop_service", "skipped", "never_started");
            return;
        }
        String signal = "none";
        Long pid = readLockPid();
        if (pid != null) {
            try {
                Os.kill(pid.intValue(), OsConstants.SIGTERM);
                signal = "sigterm";
            } catch (ErrnoException e) {
                signal = "sigterm_failed";
            }
        }
        if (!"sigterm".equals(signal)) {
            try {
                process.destroy();
                signal = "destroy";
            } catch (Throwable ignored) {
                // The next step observes the real exit state.
            }
        }
        boolean exited = false;
        try {
            exited = process.waitFor(35, TimeUnit.SECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
        int exit = -1;
        if (exited) {
            exit = exitValue(process);
        } else {
            try {
                process.destroyForcibly();
                process.waitFor(5, TimeUnit.SECONDS);
                exit = exitValue(process);
            } catch (Throwable ignored) {
                exit = -1;
            }
            signal = signal + "+forced";
        }
        boolean closed = portClosed(PORT_SERVICE);
        report.put("stops.service.signal", signal);
        report.put("stops.service.exit", exit);
        report.put("stops.service.port_closed", closed);
        report.step("stop_service", closed ? "ok" : "failed",
                "signal=" + signal + ",exit=" + exit + ",closed=" + closed);
        serviceProcess = null;
    }

    private void stopMcp() {
        Process process = mcpProcess;
        if (process == null) {
            report.put("stops.mcp.signal", "none");
            report.put("stops.mcp.exit", -1);
            report.put("stops.mcp.port_closed", portClosed(PORT_MCP));
            report.step("stop_mcp", "skipped", "never_started");
            return;
        }
        String signal = "destroy";
        try {
            process.destroy();
        } catch (Throwable ignored) {
            signal = "destroy_failed";
        }
        boolean exited = false;
        try {
            exited = process.waitFor(15, TimeUnit.SECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
        int exit = -1;
        if (exited) {
            exit = exitValue(process);
        } else {
            try {
                process.destroyForcibly();
                process.waitFor(5, TimeUnit.SECONDS);
                exit = exitValue(process);
            } catch (Throwable ignored) {
                exit = -1;
            }
            signal = signal + "+forced";
        }
        boolean closed = portClosed(PORT_MCP);
        report.put("stops.mcp.signal", signal);
        report.put("stops.mcp.exit", exit);
        report.put("stops.mcp.port_closed", closed);
        report.step("stop_mcp", closed ? "ok" : "failed",
                "signal=" + signal + ",exit=" + exit + ",closed=" + closed);
        mcpProcess = null;
    }

    private void stopUnix() {
        Process process = unixProcess;
        if (process == null) {
            return;
        }
        try {
            if (process.isAlive()) {
                process.destroyForcibly();
                process.waitFor(5, TimeUnit.SECONDS);
            }
        } catch (Throwable ignored) {
            // Cleanup only.
        }
        unixProcess = null;
    }

    private void cleanupFiles() {
        if (runDir != null) {
            recordFileSize("service.log", new File(runDir, "service.log"));
            recordFileSize("service-second.log", new File(runDir, "service-second.log"));
            recordFileSize("mcp.log", new File(runDir, "mcp.log"));
            deleteRecursively(runDir);
        }
        File socket = new File(filesDir, "probe.sock");
        if (socket.exists()) {
            socket.delete();
        }
    }

    private void recordFileSize(String name, File file) {
        if (file.isFile()) {
            report.step("log_" + name, "ok", "bytes=" + file.length());
        }
    }

    private Long readLockPid() {
        if (stateDir == null) {
            return null;
        }
        File lock = new File(stateDir, "device-service.lock");
        if (!lock.isFile()) {
            return null;
        }
        BufferedReader reader = null;
        try {
            reader = new BufferedReader(new InputStreamReader(new FileInputStream(lock), "UTF-8"));
            String line = reader.readLine();
            if (line == null) {
                return null;
            }
            long pid = Long.parseLong(line.trim());
            return pid > 0 ? Long.valueOf(pid) : null;
        } catch (IOException e) {
            return null;
        } catch (NumberFormatException e) {
            return null;
        } finally {
            closeQuietly(reader);
        }
    }

    private boolean writeServiceConfig(File config) {
        try {
            JSONObject root = new JSONObject();
            JSONObject server = new JSONObject();
            server.put("host", "127.0.0.1");
            server.put("port", PORT_SERVICE);
            root.put("server", server);
            root.put("state_dir", stateDir.getAbsolutePath());
            JSONObject adb = new JSONObject();
            adb.put("path", new File(runDir, "no-adb").getAbsolutePath());
            adb.put("serial", "probe");
            adb.put("u2_port", 9008);
            adb.put("timeout_seconds", 8);
            root.put("adb", adb);
            JSONObject tokens = new JSONObject();
            tokens.put("agent", agentToken);
            tokens.put("control", controlToken);
            root.put("tokens", tokens);
            root.put("agent_name", "probe");
            root.put("control_package", context.getPackageName());
            root.put("u2_jar_path", new File(runDir, "u2.jar").getAbsolutePath());
            root.put("applist_dex_path", new File(runDir, "applist.dex").getAbsolutePath());
            writeText(config, root.toString());
            return true;
        } catch (Throwable error) {
            return false;
        }
    }

    private boolean writeMcpConfig(File config) {
        try {
            JSONObject root = new JSONObject();
            JSONObject service = new JSONObject();
            service.put("base_url", "http://127.0.0.1:" + PORT_SERVICE);
            service.put("agent_token", agentToken);
            root.put("service", service);
            root.put("transport", "http");
            JSONObject http = new JSONObject();
            http.put("listen", "127.0.0.1:" + PORT_MCP);
            http.put("token", mcpToken);
            root.put("http", http);
            writeText(config, root.toString());
            return true;
        } catch (Throwable error) {
            return false;
        }
    }

    private JSONObject waitHealth(long seconds) {
        long deadline = System.currentTimeMillis() + seconds * 1000;
        while (System.currentTimeMillis() < deadline) {
            HttpResult result = get("http://127.0.0.1:" + PORT_SERVICE + "/health", 2000);
            if (result.code == 200) {
                JSONObject body = parse(result.body);
                if (body != null) {
                    return body;
                }
            }
            sleep(250);
        }
        return null;
    }

    private boolean waitPort(int port, long seconds) {
        long deadline = System.currentTimeMillis() + seconds * 1000;
        while (System.currentTimeMillis() < deadline) {
            if (!portClosed(port)) {
                return true;
            }
            sleep(100);
        }
        return false;
    }

    private HttpResult get(String url, int readTimeout) {
        HttpResult result = new HttpResult();
        try {
            HttpURLConnection connection = (HttpURLConnection) new URL(url).openConnection();
            connection.setConnectTimeout(2000);
            connection.setReadTimeout(readTimeout);
            connection.setRequestMethod("GET");
            result.code = connection.getResponseCode();
            result.contentType = connection.getContentType();
            InputStream input = result.code >= 400 ? connection.getErrorStream() : connection.getInputStream();
            result.body = input == null ? "" : readBounded(input, 256 * 1024);
            connection.disconnect();
        } catch (IOException e) {
            result.code = -1;
            result.body = "";
        }
        return result;
    }

    private HttpResult post(String url, String[] headers, String body, int readTimeout) {
        HttpResult result = new HttpResult();
        HttpURLConnection connection = null;
        try {
            connection = (HttpURLConnection) new URL(url).openConnection();
            connection.setConnectTimeout(3000);
            connection.setReadTimeout(readTimeout);
            connection.setRequestMethod("POST");
            connection.setDoOutput(true);
            for (int i = 0; i + 1 < headers.length; i += 2) {
                connection.setRequestProperty(headers[i], headers[i + 1]);
            }
            byte[] payload = body.getBytes("UTF-8");
            connection.setFixedLengthStreamingMode(payload.length);
            OutputStream output = connection.getOutputStream();
            output.write(payload);
            output.close();
            result.code = connection.getResponseCode();
            result.contentType = connection.getContentType();
            result.wwwAuthenticate = connection.getHeaderField("WWW-Authenticate");
            InputStream input = result.code >= 400 ? connection.getErrorStream() : connection.getInputStream();
            result.body = input == null ? "" : readBounded(input, 256 * 1024);
        } catch (IOException e) {
            result.code = -1;
            result.body = "";
        } finally {
            if (connection != null) {
                connection.disconnect();
            }
        }
        return result;
    }

    private static String initializeBody() {
        return "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{"
                + "\"protocolVersion\":\"2025-11-25\",\"capabilities\":{},"
                + "\"clientInfo\":{\"name\":\"mobile-use-probe\",\"version\":\"1\"}}}";
    }

    private Process startRedirected(String[] command, File log) throws IOException {
        return new ProcessBuilder(command)
                .redirectErrorStream(true)
                .redirectOutput(log)
                .start();
    }

    private static int pidOf(Process process) {
        try {
            java.lang.reflect.Method method = Process.class.getMethod("pid");
            Object value = method.invoke(process);
            return value instanceof Long ? ((Long) value).intValue() : -1;
        } catch (Throwable ignored) {
            return -1;
        }
    }

    private static int exitValue(Process process) {
        try {
            return process.exitValue();
        } catch (IllegalThreadStateException e) {
            return -1;
        }
    }

    private static String readBounded(InputStream input, int limit) {
        if (input == null) {
            return "";
        }
        java.io.ByteArrayOutputStream out = new java.io.ByteArrayOutputStream();
        byte[] buffer = new byte[8192];
        int total = 0;
        try {
            while (total < limit) {
                int read = input.read(buffer, 0, Math.min(buffer.length, limit - total));
                if (read < 0) {
                    break;
                }
                out.write(buffer, 0, read);
                total += read;
            }
            return out.toString("UTF-8");
        } catch (IOException e) {
            return "";
        } finally {
            closeQuietly(input);
        }
    }

    private static String sha256Of(File file) throws IOException {
        MessageDigest digest;
        try {
            digest = MessageDigest.getInstance("SHA-256");
        } catch (Exception e) {
            throw new IOException("sha-256 unavailable");
        }
        InputStream input = new FileInputStream(file);
        try {
            byte[] buffer = new byte[64 * 1024];
            int read;
            while ((read = input.read(buffer)) >= 0) {
                if (read > 0) {
                    digest.update(buffer, 0, read);
                }
            }
        } finally {
            closeQuietly(input);
        }
        return BoundedStreamReader.hex(digest.digest());
    }

    private static String randomHex(int bytes) {
        byte[] material = new byte[bytes];
        new SecureRandom().nextBytes(material);
        return BoundedStreamReader.hex(material);
    }

    private static void writeSmall(File file) {
        try {
            writeText(file, "probe");
        } catch (IOException ignored) {
            // A missing placeholder is reported by the device-service config step.
        }
    }

    private static void writeText(File file, String text) throws IOException {
        FileOutputStream output = new FileOutputStream(file);
        try {
            output.write(text.getBytes("UTF-8"));
            output.flush();
        } finally {
            closeQuietly(output);
        }
    }

    private static Map<String, String> parseFields(String text, char separator) {
        Map<String, String> fields = new HashMap<String, String>();
        if (text == null) {
            return fields;
        }
        for (String part : text.split(String.valueOf(separator))) {
            int equals = part.indexOf('=');
            if (equals > 0) {
                fields.put(part.substring(0, equals).trim(), part.substring(equals + 1).trim());
            }
        }
        return fields;
    }

    private static JSONObject parse(String text) {
        if (text == null || text.trim().isEmpty()) {
            return null;
        }
        try {
            return new JSONObject(text);
        } catch (Throwable error) {
            return null;
        }
    }

    private static int parseInt(String text, int fallback) {
        if (text == null) {
            return fallback;
        }
        try {
            return Integer.parseInt(text.trim());
        } catch (NumberFormatException e) {
            return fallback;
        }
    }

    private static long parseLong(String text, long fallback) {
        if (text == null) {
            return fallback;
        }
        try {
            return Long.parseLong(text.trim());
        } catch (NumberFormatException e) {
            return fallback;
        }
    }

    private static boolean isPng(byte[] head) {
        if (head == null || head.length < 8) {
            return false;
        }
        return (head[0] & 0xFF) == 0x89 && head[1] == 'P' && head[2] == 'N' && head[3] == 'G'
                && head[4] == 0x0D && head[5] == 0x0A && head[6] == 0x1A && head[7] == 0x0A;
    }

    private static int readInt(byte[] bytes, int offset) {
        if (bytes == null || bytes.length < offset + 4) {
            return -1;
        }
        return ((bytes[offset] & 0xFF) << 24)
                | ((bytes[offset + 1] & 0xFF) << 16)
                | ((bytes[offset + 2] & 0xFF) << 8)
                | (bytes[offset + 3] & 0xFF);
    }

    private static boolean portFree(int port) {
        ServerSocket socket = null;
        try {
            socket = new ServerSocket();
            socket.bind(new InetSocketAddress(InetAddress.getByName("127.0.0.1"), port));
            return true;
        } catch (IOException e) {
            return false;
        } finally {
            closeQuietly(socket);
        }
    }

    private static boolean portClosed(int port) {
        Socket socket = new Socket();
        try {
            socket.connect(new InetSocketAddress(InetAddress.getByName("127.0.0.1"), port), 400);
            return false;
        } catch (IOException e) {
            return true;
        } finally {
            closeQuietly(socket);
        }
    }

    private static void sleep(long millis) {
        try {
            Thread.sleep(millis);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }

    private static String simpleName(Throwable error) {
        String name = error.getClass().getSimpleName();
        return name == null || name.isEmpty() ? "error" : name;
    }

    private static void closeQuietly(Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (IOException ignored) {
            // Best effort.
        }
    }

    private static void deleteRecursively(File file) {
        if (file == null || !file.exists()) {
            return;
        }
        File[] children = file.listFiles();
        if (children != null) {
            for (File child : children) {
                deleteRecursively(child);
            }
        }
        file.delete();
    }

    private static final class Latch {
        private final CountDownLatch latch = new CountDownLatch(1);
        private volatile Object value;

        void set(Object newValue) {
            value = newValue;
            latch.countDown();
        }

        boolean await(long millis) {
            try {
                return latch.await(millis, TimeUnit.MILLISECONDS);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return false;
            }
        }

        Object value() {
            return value;
        }
    }

    private static final class HttpResult {
        int code = -1;
        String contentType = "";
        String body = "";
        String wwwAuthenticate;
    }

    private static final class LineReader implements Runnable {
        private final InputStream input;
        private final BlockingQueue<String> lines;

        LineReader(InputStream input, BlockingQueue<String> lines) {
            this.input = input;
            this.lines = lines;
        }

        @Override
        public void run() {
            BufferedReader reader = null;
            try {
                reader = new BufferedReader(new InputStreamReader(input, "UTF-8"));
                String line;
                while ((line = reader.readLine()) != null) {
                    lines.offer(line);
                }
            } catch (IOException ignored) {
                // The process exited; the queue simply ends.
            } finally {
                closeQuietly(reader);
            }
        }
    }

    private static String pollLine(BlockingQueue<String> lines, long millis) {
        try {
            return lines.poll(millis, TimeUnit.MILLISECONDS);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return null;
        }
    }

    /** Captures the first bytes of a stream for the PNG header check. */
    private static final class HeadCaptureStream extends FilterInputStream {
        private final byte[] head;
        private int captured;

        HeadCaptureStream(InputStream input, int size) {
            super(input);
            this.head = new byte[size];
        }

        @Override
        public int read() throws IOException {
            int value = super.read();
            if (value >= 0 && captured < head.length) {
                head[captured++] = (byte) value;
            }
            return value;
        }

        @Override
        public int read(byte[] buffer, int offset, int length) throws IOException {
            int read = super.read(buffer, offset, length);
            if (read > 0 && captured < head.length) {
                int copy = Math.min(read, head.length - captured);
                System.arraycopy(buffer, offset, head, captured, copy);
                captured += copy;
            }
            return read;
        }

        byte[] head() {
            return head;
        }
    }
}