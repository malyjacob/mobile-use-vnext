package com.mobileuse.vnext;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.net.URI;
import java.net.URISyntaxException;

/**
 * Read-only view of the development configuration.
 *
 * <p>`files/shizuku-development.json` is written by the host through `run-as`
 * and is never modified here. It carries the loopback service port, the agent
 * token and the 64-lowercase-hex bridge token, plus an optional per-command
 * `timeout_seconds` (default 8, maximum 15). The control token continues to
 * come from the existing `files/connection.json`; its base URL remains owned by
 * the existing control service and is only checked for a port mismatch.
 *
 * <p>Both files are app-private; no token is logged or placed on a command line.
 */
final class ShizukuDevelopmentConfig {

    static final int DEFAULT_TIMEOUT_SECONDS = 8;
    static final int MAX_TIMEOUT_SECONDS = 15;
    private static final int MAX_CONFIG_BYTES = 16 * 1024;
    private static final int MAX_TOKEN_CHARS = 512;

    final int port;
    final String agentToken;
    final String bridgeToken;
    final String controlToken;
    final int timeoutSeconds;
    /** Explicit port from connection.json, or -1 when the URL omits it. */
    final int connectionPort;

    private ShizukuDevelopmentConfig(int port, String agentToken, String bridgeToken,
            String controlToken, int timeoutSeconds, int connectionPort) {
        this.port = port;
        this.agentToken = agentToken;
        this.bridgeToken = bridgeToken;
        this.controlToken = controlToken;
        this.timeoutSeconds = timeoutSeconds;
        this.connectionPort = connectionPort;
    }

    /** Returns null when the development configuration has not been deployed yet. */
    static ShizukuDevelopmentConfig load(File filesDirectory) throws ConfigException {
        File development = new File(filesDirectory, "shizuku-development.json");
        if (!development.isFile()) {
            return null;
        }
        JSONObject root = parse(read(development), "development_invalid");

        int port = intField(root, "port");
        if (port < 1 || port > 65535) {
            throw new ConfigException("port_invalid", "开发配置的 port 必须是 1..65535 的整数。");
        }
        String agentToken = tokenField(root, "agent_token");
        String bridgeToken = tokenField(root, "bridge_token");
        if (!BridgeFrames.isLowerHex64(bridgeToken)) {
            throw new ConfigException("bridge_token_invalid",
                    "开发配置的 bridge_token 必须是 64 位小写十六进制。");
        }
        int timeoutSeconds = DEFAULT_TIMEOUT_SECONDS;
        if (root.has("timeout_seconds")) {
            timeoutSeconds = intField(root, "timeout_seconds");
            if (timeoutSeconds < 1 || timeoutSeconds > MAX_TIMEOUT_SECONDS) {
                throw new ConfigException("timeout_invalid",
                        "开发配置的 timeout_seconds 必须在 1..15 之间。");
            }
        }

        File connection = new File(filesDirectory, "connection.json");
        if (!connection.isFile()) {
            throw new ConfigException("connection_missing",
                    "缺少既有 files/connection.json，无法取得控制令牌。");
        }
        JSONObject connectionRoot = parse(read(connection), "connection_invalid");
        String controlToken = tokenField(connectionRoot, "token");
        if (agentToken.equals(controlToken) || agentToken.equals(bridgeToken)
                || controlToken.equals(bridgeToken)) {
            throw new ConfigException("tokens_not_distinct",
                    "agent、control 与 bridge 令牌必须两两不同。");
        }

        int connectionPort = -1;
        Object baseUrl = connectionRoot.opt("base_url");
        if (baseUrl instanceof String) {
            try {
                connectionPort = new URI((String) baseUrl).getPort();
            } catch (URISyntaxException ignored) {
                connectionPort = -1;
            }
        }
        return new ShizukuDevelopmentConfig(port, agentToken, bridgeToken, controlToken,
                timeoutSeconds, connectionPort);
    }

    /** True when connection.json names a different loopback port than this config. */
    boolean connectionPortMismatch() {
        int effective = connectionPort < 1 ? 80 : connectionPort;
        return effective != port;
    }

    /** The private Go service configuration described by the task contract. */
    JSONObject serviceConfig(File runtimeDirectory, File u2Jar, File appListDex)
            throws JSONException {
        JSONObject root = new JSONObject();
        root.put("backend", "shizuku");

        JSONObject server = new JSONObject();
        server.put("host", "127.0.0.1");
        server.put("port", port);
        root.put("server", server);

        root.put("state_dir", new File(runtimeDirectory, "state").getAbsolutePath());

        JSONObject tokens = new JSONObject();
        tokens.put("agent", agentToken);
        tokens.put("control", controlToken);
        root.put("tokens", tokens);

        root.put("u2_jar_path", u2Jar.getAbsolutePath());
        root.put("applist_dex_path", appListDex.getAbsolutePath());

        JSONObject shizuku = new JSONObject();
        shizuku.put("socket_path", new File(runtimeDirectory, "control.sock").getAbsolutePath());
        shizuku.put("token", bridgeToken);
        shizuku.put("timeout_seconds", timeoutSeconds);
        root.put("shizuku", shizuku);
        return root;
    }

    private static JSONObject parse(String text, String code) throws ConfigException {
        try {
            return new JSONObject(text);
        } catch (Throwable error) {
            throw new ConfigException(code, "私有开发配置不是合法的 JSON 对象。");
        }
    }

    private static int intField(JSONObject root, String name) throws ConfigException {
        Object value = root.opt(name);
        if (!(value instanceof Number)) {
            throw new ConfigException(name + "_invalid", "私有开发配置字段类型错误。");
        }
        Number number = (Number) value;
        double raw = number.doubleValue();
        int integer = number.intValue();
        if (raw != (double) integer) {
            throw new ConfigException(name + "_invalid", "私有开发配置字段必须是整数。");
        }
        return integer;
    }

    private static String tokenField(JSONObject root, String name) throws ConfigException {
        Object value = root.opt(name);
        if (!(value instanceof String)) {
            throw new ConfigException(name + "_invalid", "私有配置缺少字符串令牌。");
        }
        String token = (String) value;
        if (!BridgeFrames.isVisibleAscii(token, MAX_TOKEN_CHARS)) {
            throw new ConfigException(name + "_invalid", "私有配置令牌必须是可见 ASCII。");
        }
        return token;
    }

    private static String read(File file) throws ConfigException {
        long length = file.length();
        if (length <= 0 || length > MAX_CONFIG_BYTES) {
            throw new ConfigException("config_size", "私有开发配置大小不符合要求。");
        }
        byte[] data = new byte[(int) length];
        FileInputStream input = null;
        try {
            input = new FileInputStream(file);
            int offset = 0;
            while (offset < data.length) {
                int read = input.read(data, offset, data.length - offset);
                if (read < 0) {
                    throw new IOException("short_read");
                }
                offset += read;
            }
            return new String(data, BridgeFrames.UTF_8);
        } catch (IOException error) {
            throw new ConfigException("config_read", "无法读取私有开发配置。");
        } finally {
            if (input != null) {
                try {
                    input.close();
                } catch (IOException ignored) {
                    // Read-only best effort; the content or its rejection already decided.
                }
            }
        }
    }

    static final class ConfigException extends Exception {
        private final String code;

        ConfigException(String code, String message) {
            super(message);
            this.code = code;
        }

        String code() {
            return code;
        }
    }
}