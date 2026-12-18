package com.mobileuse.vnext;

import android.content.Context;
import android.system.ErrnoException;
import android.system.Os;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.security.SecureRandom;

/**
 * Single-writer store for {@code files/self-deploy/}.
 *
 * <p>The supervisor is the only writer. A valid existing group of
 * {@code config.json}, {@code mcp-config.json} and {@code connection.json} is
 * reused verbatim so ordinary restarts and same-signature overrides keep both
 * tokens, the ledger and messages. Only a first install or an invalid/incomplete
 * group generates a fresh pair. Writes stage every file to a private temp file,
 * fsync it, then rename into place; any failure restores the previous group (or
 * removes the partial group) instead of starting from mixed configuration.</p>
 *
 * <p>Directory permissions are {@code 0700}; file permissions are {@code 0600}.
 * No token or configuration body is ever included in an exception message or a
 * log line.</p>
 */
final class SelfDeployConfig {
    static final String DIRECTORY = "self-deploy";
    static final String ARTIFACTS = "artifacts";
    static final String STATE = "state";
    static final String CONFIG = "config.json";
    static final String MCP_CONFIG = "mcp-config.json";
    static final String CONNECTION = "connection.json";
    static final String TRANSACTION = "config.transaction";
    static final String BACKUP_SUFFIX = ".bak";
    private static final int MAX_CONFIG_BYTES = 64 * 1024;

    final File baseDirectory;
    final File artifactsDirectory;
    final File stateDirectory;
    final File configFile;
    final File mcpConfigFile;
    final File connectionFile;
    final File socketFile;
    final String accessToken;
    final String internalToken;
    final int timeoutSeconds;
    private final SelfDeployConfigDocument document;

    private SelfDeployConfig(File baseDirectory, String accessToken, String internalToken,
            int timeoutSeconds) {
        this.baseDirectory = baseDirectory;
        this.artifactsDirectory = new File(baseDirectory, ARTIFACTS);
        this.stateDirectory = new File(baseDirectory, STATE);
        this.configFile = new File(baseDirectory, CONFIG);
        this.mcpConfigFile = new File(baseDirectory, MCP_CONFIG);
        this.connectionFile = new File(baseDirectory, CONNECTION);
        this.socketFile = new File(baseDirectory, "control.sock");
        this.accessToken = accessToken;
        this.internalToken = internalToken;
        this.timeoutSeconds = timeoutSeconds;
        this.document = new SelfDeployConfigDocument(baseDirectory.getAbsolutePath(), accessToken,
                internalToken, timeoutSeconds);
    }

    static SelfDeployConfig prepare(Context context, boolean maintenanceEvidence) throws ConfigException {
        File base = new File(context.getFilesDir(), DIRECTORY);
        ensureDirectory(base);
        ensureDirectory(new File(base, "logs"));
        ensureDirectory(new File(base, ARTIFACTS));
        ensureDirectory(new File(base, STATE));
        SelfDeployConfig recovered = recoverTransaction(base);
        if (recovered != null) {
            return recovered.syncMaintenance(maintenanceEvidence);
        }
        SelfDeployConfig existing = loadIfValid(base);
        if (existing != null) {
            deleteStaleBackups(base);
            return existing.syncMaintenance(maintenanceEvidence);
        }
        // A partial group that is neither empty nor recoverable is a controlled
        // configuration fault. Never treat it as a first install: that would
        // regenerate the internal token and destroy the rotation invariant.
        if (!SelfDeployRecovery.canGenerateFresh(anyLiveFileExists(base))) {
            throw new ConfigException("config_incomplete",
                    "自部署配置组不完整；拒绝以新令牌覆盖既有半写配置。");
        }
        String[] tokens = SelfDeployTokens.generatePair(new SecureRandom());
        SelfDeployConfig created = new SelfDeployConfig(base, tokens[0], tokens[1],
                SelfDeployConfigDocument.DEFAULT_TIMEOUT_SECONDS);
        created.writeWholeGroup();
        return created.syncMaintenance(maintenanceEvidence);
    }

    // Runs only after group recovery and with managed processes stopped. The
    // signed APK flag is synchronized without reconstructing private settings.
    private SelfDeployConfig syncMaintenance(boolean enabled) throws ConfigException {
        JSONObject root = parse(configFile);
        File temporary = null;
        try {
            JSONObject maintenance = root.optJSONObject("maintenance");
            if (maintenance != null && maintenance.opt("evidence_enabled") instanceof Boolean
                    && maintenance.getBoolean("evidence_enabled") == enabled) {
                return this;
            }
            if (maintenance == null) { maintenance = new JSONObject(); }
            maintenance.put("evidence_enabled", enabled);
            root.put("maintenance", maintenance);
            byte[] bytes = utf8(root.toString());
            if (bytes.length > MAX_CONFIG_BYTES) {
                throw new ConfigException("config_invalid", "维护配置容量超限。");
            }
            temporary = stage(configFile, bytes);
            rename(temporary, configFile);
            temporary = null;
            return this;
        } catch (ConfigException error) {
            throw error;
        } catch (Throwable invalid) {
            throw new ConfigException("config_invalid", "无法同步维护构建标志。");
        } finally {
            deleteQuietly(temporary);
        }
    }

    /** Re-reads the group from disk; used after an external atomic rotation attempt. */
    static SelfDeployConfig loadExisting(File base) throws ConfigException {
        SelfDeployConfig config = loadIfValid(base);
        if (config == null) {
            throw new ConfigException("config_invalid", "自部署配置组不完整或无效。");
        }
        return config;
    }

    private static SelfDeployConfig loadIfValid(File base) {
        SelfDeployConfig config = new SelfDeployConfig(base, "", "",
                SelfDeployConfigDocument.DEFAULT_TIMEOUT_SECONDS);
        if (!config.configFile.isFile() || !config.mcpConfigFile.isFile()
                || !config.connectionFile.isFile()) {
            return null;
        }
        try {
            String[] tokens = config.validateGroup();
            return new SelfDeployConfig(base, tokens[0], tokens[1],
                    config.readTimeoutSeconds());
        } catch (ConfigException invalid) {
            return null;
        }
    }

    /**
     * Rotates only the external access token. The internal token, connection
     * file and state directory are untouched. Both affected files are staged
     * before either is renamed; a rename failure restores both previous files.
     */
    SelfDeployConfig rotateAccessToken() throws ConfigException {
        JSONObject priorConfig = parse(configFile);
        JSONObject priorMaintenance = priorConfig.optJSONObject("maintenance");
        boolean maintenanceEvidence = priorMaintenance != null && priorMaintenance.optBoolean("evidence_enabled", false);
        String newAccessToken = SelfDeployTokens.generateRotated(new SecureRandom(), accessToken,
                internalToken);
        SelfDeployConfigDocument updated = document.withAccessToken(newAccessToken);
        byte[] oldConfig = readBytes(configFile);
        byte[] oldMcp = readBytes(mcpConfigFile);
        if (oldConfig == null || oldMcp == null) {
            throw new ConfigException("config_incomplete", "自部署旋转前配置不完整。");
        }
        // Persistent transaction: backups and a marker are durable before either
        // live file is renamed. A SIGKILL between the two renames is recovered on
        // the next start by restoring both old files; it never becomes a fresh
        // install with newly generated tokens.
        File configBackup = backupFile(configFile);
        File mcpBackup = backupFile(mcpConfigFile);
        File configTemp = null;
        File mcpTemp = null;
        try {
            writeBackup(configBackup, oldConfig);
            writeBackup(mcpBackup, oldMcp);
            writeMarker(baseDirectory, "rotation");
            configTemp = stage(configFile, utf8(updated.serviceJson(maintenanceEvidence)));
            mcpTemp = stage(mcpConfigFile, utf8(updated.mcpJson()));
            rename(configTemp, configFile);
            configTemp = null;
            rename(mcpTemp, mcpConfigFile);
            mcpTemp = null;
            clearTransaction(baseDirectory);
            return new SelfDeployConfig(baseDirectory, newAccessToken, internalToken, timeoutSeconds);
        } catch (ConfigException failure) {
            restore(configFile, oldConfig);
            restore(mcpConfigFile, oldMcp);
            clearTransaction(baseDirectory);
            throw failure;
        } finally {
            deleteQuietly(configTemp);
            deleteQuietly(mcpTemp);
        }
    }

    private void writeWholeGroup() throws ConfigException {
        ensureDirectory(artifactsDirectory);
        ensureDirectory(stateDirectory);
        File configTemp = null;
        File mcpTemp = null;
        File connectionTemp = null;
        try {
            writeMarker(baseDirectory, "initial");
            configTemp = stage(configFile, utf8(document.serviceJson()));
            mcpTemp = stage(mcpConfigFile, utf8(document.mcpJson()));
            connectionTemp = stage(connectionFile, utf8(document.connectionJson()));
            rename(configTemp, configFile);
            configTemp = null;
            rename(mcpTemp, mcpConfigFile);
            mcpTemp = null;
            rename(connectionTemp, connectionFile);
            connectionTemp = null;
            clearTransaction(baseDirectory);
        } catch (ConfigException failure) {
            deleteQuietly(configFile);
            deleteQuietly(mcpConfigFile);
            deleteQuietly(connectionFile);
            clearTransaction(baseDirectory);
            throw failure;
        } finally {
            deleteQuietly(configTemp);
            deleteQuietly(mcpTemp);
            deleteQuietly(connectionTemp);
        }
    }

    /**
     * Recovers only a complete durable transaction. A rotation marker with both
     * backups restores the previous valid group; an initial marker with no
     * prior group may be discarded. Anything else is reported as a controlled
     * configuration fault so the supervisor refuses to start from a mixed group.
     */
    private static SelfDeployConfig recoverTransaction(File base) throws ConfigException {
        File marker = new File(base, TRANSACTION);
        if (!marker.isFile()) {
            return null;
        }
        byte[] markerBytes = readBytes(marker);
        String kind = markerBytes == null ? "" : new String(markerBytes, java.nio.charset.StandardCharsets.UTF_8).trim();
        if ("rotation".equals(kind)) {
            File configBackup = backupFile(new File(base, CONFIG));
            File mcpBackup = backupFile(new File(base, MCP_CONFIG));
            if (!SelfDeployRecovery.hasCompleteRotationBackup(configBackup.isFile(),
                    mcpBackup.isFile())) {
                throw new ConfigException("config_recovery_missing",
                        "自部署旋转事务缺少完整备份，拒绝以新令牌启动。");
            }
            byte[] oldConfig = readBytes(configBackup);
            byte[] oldMcp = readBytes(mcpBackup);
            if (oldConfig == null || oldMcp == null) {
                throw new ConfigException("config_recovery_invalid",
                        "自部署旋转事务备份不可读。");
            }
            restore(new File(base, CONFIG), oldConfig);
            restore(new File(base, MCP_CONFIG), oldMcp);
            SelfDeployConfig restored = loadIfValid(base);
            if (restored == null) {
                throw new ConfigException("config_recovery_invalid",
                        "自部署旋转事务恢复后的配置组无效。");
            }
            clearTransaction(base);
            return restored;
        }
        if ("initial".equals(kind)) {
            SelfDeployConfig completed = loadIfValid(base);
            if (completed != null) {
                clearTransaction(base);
                return completed;
            }
            deleteLiveFiles(base);
            clearTransaction(base);
            return null;
        }
        throw new ConfigException("config_recovery_unknown", "自部署配置事务标记无效。");
    }

    private static boolean anyLiveFileExists(File base) {
        return new File(base, CONFIG).isFile() || new File(base, MCP_CONFIG).isFile()
                || new File(base, CONNECTION).isFile();
    }

    private static void deleteLiveFiles(File base) {
        deleteQuietly(new File(base, CONFIG));
        deleteQuietly(new File(base, MCP_CONFIG));
        deleteQuietly(new File(base, CONNECTION));
    }

    private static File backupFile(File target) {
        return new File(target.getParentFile(), target.getName() + BACKUP_SUFFIX);
    }

    private static void writeBackup(File backup, byte[] bytes) throws ConfigException {
        File temporary = stage(backup, bytes);
        try {
            rename(temporary, backup);
        } finally {
            deleteQuietly(temporary);
        }
    }

    private static void writeMarker(File base, String kind) throws ConfigException {
        File marker = new File(base, TRANSACTION);
        File temporary = stage(marker, utf8(kind + "\n"));
        try {
            rename(temporary, marker);
        } finally {
            deleteQuietly(temporary);
        }
    }

    private static void clearTransaction(File base) {
        deleteQuietly(new File(base, TRANSACTION));
        deleteQuietly(new File(base, CONFIG + BACKUP_SUFFIX));
        deleteQuietly(new File(base, MCP_CONFIG + BACKUP_SUFFIX));
    }

    private static void deleteStaleBackups(File base) {
        deleteQuietly(new File(base, CONFIG + BACKUP_SUFFIX));
        deleteQuietly(new File(base, MCP_CONFIG + BACKUP_SUFFIX));
        deleteQuietly(new File(base, TRANSACTION));
    }

    private String[] validateGroup() throws ConfigException {
        JSONObject config = parse(configFile);
        JSONObject mcp = parse(mcpConfigFile);
        JSONObject connection = parse(connectionFile);
        if (!"shizuku".equals(requireString(config, "backend"))) {
            throw new ConfigException("config_backend", "自部署配置 backend 无效。");
        }
        JSONObject server = requireObject(config, "server");
        if (!"127.0.0.1".equals(requireString(server, "host"))
                || requireInt(server, "port") != SelfDeployConfigDocument.SERVICE_PORT) {
            throw new ConfigException("config_server", "自部署配置服务地址无效。");
        }
        if (!samePath(requireString(config, "state_dir"), stateDirectory)) {
            throw new ConfigException("config_state", "自部署配置 state_dir 无效。");
        }
        if (!samePath(requireString(config, "u2_jar_path"),
                new File(artifactsDirectory, SelfDeployManifest.U2_JAR))
                || !samePath(requireString(config, "applist_dex_path"),
                new File(artifactsDirectory, SelfDeployManifest.APPLIST_DEX))) {
            throw new ConfigException("config_artifacts", "自部署配置制品路径无效。");
        }
        JSONObject shizuku = requireObject(config, "shizuku");
        if (!samePath(requireString(shizuku, "socket_path"), socketFile)) {
            throw new ConfigException("config_socket", "自部署配置 socket 路径无效。");
        }
        String internal = requireString(shizuku, "token");
        JSONObject tokens = requireObject(config, "tokens");
        String access = requireString(tokens, "agent");
        if (!internal.equals(requireString(tokens, "control"))) {
            throw new ConfigException("config_tokens", "自部署配置内部控制令牌不一致。");
        }
        if (!SelfDeployTokens.validInitialPair(access, internal)) {
            throw new ConfigException("config_tokens", "自部署配置令牌格式无效。");
        }
        int timeoutSeconds = shizuku.has("timeout_seconds")
                ? requireInt(shizuku, "timeout_seconds")
                : SelfDeployConfigDocument.DEFAULT_TIMEOUT_SECONDS;
        if (timeoutSeconds < 1 || timeoutSeconds > 15) {
            throw new ConfigException("config_timeout", "自部署配置超时值无效。");
        }
        JSONObject service = requireObject(mcp, "service");
        if (!"http://127.0.0.1:18880".equals(requireString(service, "base_url"))
                || !access.equals(requireString(service, "agent_token"))
                || !"http".equals(requireString(mcp, "transport"))) {
            throw new ConfigException("mcp_config", "自部署 MCP 配置无效。");
        }
        JSONObject http = requireObject(mcp, "http");
        if (!"127.0.0.1:18882".equals(requireString(http, "listen"))
                || !access.equals(requireString(http, "token"))) {
            throw new ConfigException("mcp_config", "自部署 MCP 监听配置无效。");
        }
        JSONArray origins = http.optJSONArray("allowed_origins");
        if (origins == null || origins.length() != 0) {
            throw new ConfigException("mcp_config", "自部署 MCP 来源列表必须为空。");
        }
        if (!"http://127.0.0.1:18880".equals(requireString(connection, "base_url"))
                || !internal.equals(requireString(connection, "token"))) {
            throw new ConfigException("connection_config", "自部署控制连接配置无效。");
        }
        if (config.optInt("timeout_seconds", -1) != -1) {
            throw new ConfigException("config_invalid", "自部署配置字段位置无效。");
        }
        // timeout is read again from the canonical location for the returned instance.
        return new String[]{access, internal};
    }

    private int readTimeoutSeconds() {
        try {
            JSONObject config = parse(configFile);
            JSONObject shizuku = requireObject(config, "shizuku");
            return shizuku.has("timeout_seconds")
                    ? requireInt(shizuku, "timeout_seconds")
                    : SelfDeployConfigDocument.DEFAULT_TIMEOUT_SECONDS;
        } catch (Throwable ignored) {
            return SelfDeployConfigDocument.DEFAULT_TIMEOUT_SECONDS;
        }
    }

    private static JSONObject parse(File file) throws ConfigException {
        byte[] bytes = readBytes(file);
        if (bytes == null || bytes.length == 0 || bytes.length > MAX_CONFIG_BYTES) {
            throw new ConfigException("config_read", "自部署配置缺失或大小无效。");
        }
        try {
            return new JSONObject(new String(bytes, "UTF-8"));
        } catch (Throwable invalid) {
            throw new ConfigException("config_invalid", "自部署配置不是合法 JSON。");
        }
    }

    private static JSONObject requireObject(JSONObject object, String name) throws ConfigException {
        Object value = object.opt(name);
        if (!(value instanceof JSONObject)) {
            throw new ConfigException("config_field", "自部署配置字段缺失。");
        }
        return (JSONObject) value;
    }

    private static String requireString(JSONObject object, String name) throws ConfigException {
        Object value = object.opt(name);
        if (!(value instanceof String) || ((String) value).isEmpty()) {
            throw new ConfigException("config_field", "自部署配置字段缺失。");
        }
        return (String) value;
    }

    private static int requireInt(JSONObject object, String name) throws ConfigException {
        Object value = object.opt(name);
        if (!(value instanceof Number)) {
            throw new ConfigException("config_field", "自部署配置字段缺失。");
        }
        Number number = (Number) value;
        double raw = number.doubleValue();
        int integer = number.intValue();
        if (raw != (double) integer) {
            throw new ConfigException("config_field", "自部署配置字段必须是整数。");
        }
        return integer;
    }

    private static boolean samePath(String value, File expected) {
        try {
            return new File(value).getAbsolutePath().equals(expected.getAbsolutePath());
        } catch (RuntimeException invalid) {
            return false;
        }
    }

    private static void ensureDirectory(File directory) throws ConfigException {
        if (!directory.isDirectory() && !directory.mkdirs() && !directory.isDirectory()) {
            throw new ConfigException("config_directory", "无法创建自部署私有目录。");
        }
        try {
            Os.chmod(directory.getAbsolutePath(), 0700);
        } catch (ErrnoException error) {
            throw new ConfigException("config_permission", "无法设置自部署目录权限。");
        }
    }

    private static File stage(File target, byte[] bytes) throws ConfigException {
        File temporary = new File(target.getParentFile(), target.getName() + ".tmp");
        FileOutputStream output = null;
        try {
            deleteQuietly(temporary);
            output = new FileOutputStream(temporary, false);
            output.write(bytes);
            output.flush();
            output.getFD().sync();
        } catch (IOException error) {
            deleteQuietly(temporary);
            throw new ConfigException("config_write", "无法写入自部署配置临时文件。");
        } finally {
            closeQuietly(output);
        }
        try {
            Os.chmod(temporary.getAbsolutePath(), 0600);
        } catch (ErrnoException error) {
            deleteQuietly(temporary);
            throw new ConfigException("config_permission", "无法设置自部署配置文件权限。");
        }
        return temporary;
    }

    private static void rename(File source, File target) throws ConfigException {
        try {
            Os.rename(source.getAbsolutePath(), target.getAbsolutePath());
            Os.chmod(target.getAbsolutePath(), 0600);
        } catch (ErrnoException error) {
            throw new ConfigException("config_rename", "无法原子替换自部署配置文件。");
        }
    }

    private static void restore(File target, byte[] bytes) {
        if (bytes == null) {
            deleteQuietly(target);
            return;
        }
        try {
            File temporary = stage(target, bytes);
            rename(temporary, target);
        } catch (ConfigException ignored) {
            // The caller reports the original controlled fault; restoration is best effort.
        }
    }

    private static byte[] readBytes(File file) {
        if (!file.isFile()) {
            return null;
        }
        FileInputStream input = null;
        try {
            input = new FileInputStream(file);
            ByteArrayOutputStream output = new ByteArrayOutputStream();
            byte[] buffer = new byte[8 * 1024];
            int total = 0;
            while (true) {
                int read = input.read(buffer);
                if (read < 0) {
                    break;
                }
                total += read;
                if (total > MAX_CONFIG_BYTES) {
                    return null;
                }
                output.write(buffer, 0, read);
            }
            return output.toByteArray();
        } catch (IOException error) {
            return null;
        } finally {
            closeQuietly(input);
        }
    }

    private static byte[] utf8(String text) {
        try {
            return text.getBytes("UTF-8");
        } catch (java.io.UnsupportedEncodingException impossible) {
            throw new IllegalStateException("UTF-8 unavailable");
        }
    }

    private static void deleteQuietly(File file) {
        if (file != null) {
            try {
                file.delete();
            } catch (Throwable ignored) {
                // Best effort.
            }
        }
    }

    private static void closeQuietly(java.io.Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (Throwable ignored) {
            // Best effort.
        }
    }

    static final class ConfigException extends Exception {
        final String code;

        ConfigException(String code, String message) {
            super(message);
            this.code = code;
        }
    }
}
