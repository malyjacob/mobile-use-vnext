package com.mobileuse.vnext;

/**
 * Pure-Java renderer for the three private self-deploy configuration files.
 *
 * <p>The service and MCP configuration share the external {@code access_token};
 * the control configuration carries only the {@code internal_token}. Rendering
 * is deterministic so the Android atomic writer and the host JVM rotation test
 * exercise the same document shape. Paths are the only variable text and are
 * escaped as JSON strings; tokens are validated before rendering by the
 * caller.</p>
 */
final class SelfDeployConfigDocument {
    static final int SERVICE_PORT = 18880;
    static final int MCP_PORT = 18882;
    static final int DEFAULT_TIMEOUT_SECONDS = 8;

    final String baseDirectory;
    final String accessToken;
    final String internalToken;
    final int timeoutSeconds;

    SelfDeployConfigDocument(String baseDirectory, String accessToken, String internalToken,
            int timeoutSeconds) {
        this.baseDirectory = baseDirectory;
        this.accessToken = accessToken;
        this.internalToken = internalToken;
        this.timeoutSeconds = timeoutSeconds;
    }

    SelfDeployConfigDocument withAccessToken(String newAccessToken) {
        return new SelfDeployConfigDocument(baseDirectory, newAccessToken, internalToken,
                timeoutSeconds);
    }

    String stateDirectory() {
        return baseDirectory + "/state";
    }

    String artifactsDirectory() {
        return baseDirectory + "/artifacts";
    }

    String socketPath() {
        return baseDirectory + "/control.sock";
    }

    String serviceJson() { return serviceJson(false); }

    String serviceJson(boolean maintenanceEvidence) {
        return "{\"maintenance\":{\"evidence_enabled\":" + maintenanceEvidence + "},\"backend\":\"shizuku\",\"server\":{\"host\":\"127.0.0.1\","
                + "\"port\":" + SERVICE_PORT + "},"
                + "\"state_dir\":" + quote(stateDirectory()) + ","
                + "\"u2_jar_path\":" + quote(artifactsDirectory() + "/u2.jar") + ","
                + "\"applist_dex_path\":" + quote(artifactsDirectory() + "/applist.dex") + ","
                + "\"shizuku\":{\"socket_path\":" + quote(socketPath()) + ","
                + "\"token\":" + quote(internalToken) + ","
                + "\"timeout_seconds\":" + timeoutSeconds + "},"
                + "\"tokens\":{\"agent\":" + quote(accessToken) + ","
                + "\"control\":" + quote(internalToken) + "}}";
    }

    String mcpJson() {
        return "{\"service\":{\"base_url\":\"http://127.0.0.1:" + SERVICE_PORT + "\","
                + "\"agent_token\":" + quote(accessToken) + "},"
                + "\"transport\":\"http\","
                + "\"http\":{\"listen\":\"127.0.0.1:" + MCP_PORT + "\","
                + "\"token\":" + quote(accessToken) + ","
                + "\"allowed_origins\":[]}}";
    }

    String connectionJson() {
        return "{\"base_url\":\"http://127.0.0.1:" + SERVICE_PORT + "\","
                + "\"token\":" + quote(internalToken) + "}";
    }

    /** RFC 8259 string escaping; control characters are escaped, not emitted raw. */
    static String quote(String value) {
        if (value == null) {
            return "null";
        }
        StringBuilder out = new StringBuilder(value.length() + 2);
        out.append('"');
        for (int i = 0; i < value.length(); i++) {
            char character = value.charAt(i);
            switch (character) {
                case '"': out.append("\\\""); break;
                case '\\': out.append("\\\\"); break;
                case '\b': out.append("\\b"); break;
                case '\f': out.append("\\f"); break;
                case '\n': out.append("\\n"); break;
                case '\r': out.append("\\r"); break;
                case '\t': out.append("\\t"); break;
                default:
                    if (character < 0x20) {
                        out.append("\\u");
                        String hex = Integer.toHexString(character);
                        for (int pad = hex.length(); pad < 4; pad++) {
                            out.append('0');
                        }
                        out.append(hex);
                    } else {
                        out.append(character);
                    }
            }
        }
        out.append('"');
        return out.toString();
    }
}
