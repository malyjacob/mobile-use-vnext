package com.mobileuse.vnext;

/**
 * Immutable UI projection of the single-APK self-deploy supervisor.
 *
 * <p>This class deliberately depends on neither Android nor {@code org.json}:
 * the control UI codec and the host-JVM tests consume the same fields, and no
 * token, file path, configuration body or exception text can enter the
 * projection. The control service publishes one instance per state change;
 * readers never observe a partially updated status.</p>
 *
 * <p>Three layers remain separate: {@link Shizuku} describes the Shizuku
 * binder/user-service/bridge layer, {@link Role} describes one supervised Go
 * process, and the top-level fields describe configuration/lifecycle facts.
 * The engine's {@code control.availability} layer is not merged into this
 * projection.</p>
 */
public final class SelfDeployStatus {
    public static final String SHIZUKU_UNAVAILABLE = "unavailable";
    public static final String SHIZUKU_PERMISSION_REQUIRED = "permission_required";
    public static final String SHIZUKU_CONNECTING = "connecting";
    public static final String SHIZUKU_READY = "ready";
    public static final String SHIZUKU_DENIED = "denied";
    public static final String SHIZUKU_STOPPED = "stopped";

    public static final String BRIDGE_IDLE = "idle";
    public static final String BRIDGE_CONNECTED = "connected";
    public static final String BRIDGE_LOST = "lost";

    public static final String ROLE_STOPPED = "stopped";
    public static final String ROLE_STARTING = "starting";
    public static final String ROLE_RUNNING = "running";
    public static final String ROLE_BACKOFF = "backoff";
    public static final String ROLE_FAILED = "failed";

    public static final String MCP_URL = "http://127.0.0.1:18882/mcp";
    public static final String HTTP_URL = "http://127.0.0.1:18880";

    public final boolean backgroundWanted;
    public final Shizuku shizuku;
    public final Role service;
    public final Role mcp;
    public final boolean rotating;
    public final boolean configReady;
    /** Controlled configuration/artifact fault code; null while healthy. */
    public final String faultCode;
    public final String mcpUrl;
    public final String httpUrl;

    public SelfDeployStatus(boolean backgroundWanted, Shizuku shizuku, Role service, Role mcp,
            boolean rotating, boolean configReady, String faultCode) {
        this.backgroundWanted = backgroundWanted;
        this.shizuku = shizuku == null ? Shizuku.stopped() : shizuku;
        this.service = service == null ? Role.stopped() : service;
        this.mcp = mcp == null ? Role.stopped() : mcp;
        this.rotating = rotating;
        this.configReady = configReady;
        this.faultCode = faultCode;
        this.mcpUrl = MCP_URL;
        this.httpUrl = HTTP_URL;
    }

    public static SelfDeployStatus inactive() {
        return new SelfDeployStatus(false, Shizuku.stopped(), Role.stopped(), Role.stopped(),
                false, false, null);
    }

    /** Shizuku binder, user service and authenticated AF_UNIX bridge facts. */
    public static final class Shizuku {
        public static final String MODE_ROOT = "root";
        public static final String MODE_SHELL = "shell";
        public static final String MODE_UNKNOWN = "unknown";

        public final String state;
        public final boolean userService;
        public final String bridge;
        public final String mode;

        public Shizuku(String state, boolean userService, String bridge) {
            this(state, userService, bridge, MODE_UNKNOWN);
        }

        public Shizuku(String state, boolean userService, String bridge, String mode) {
            this.state = state == null ? SHIZUKU_UNAVAILABLE : state;
            this.userService = userService;
            this.bridge = bridge == null ? BRIDGE_IDLE : bridge;
            this.mode = mode == null ? MODE_UNKNOWN : mode;
        }

        static String modeForUid(int uid) {
            switch (uid) {
                case 0: return MODE_ROOT;
                case 2000: return MODE_SHELL;
                default: return MODE_UNKNOWN;
            }
        }

        public static Shizuku stopped() {
            return new Shizuku(SHIZUKU_STOPPED, false, BRIDGE_IDLE);
        }
    }

    /** One supervised Go role. */
    public static final class Role {
        public final String state;
        public final int retries;
        /** Controlled code: exit_N, ready_timeout, probe_failed, unexpected_exit, exhausted. */
        public final String fault;
        public final boolean retryable;

        public Role(String state, int retries, String fault, boolean retryable) {
            this.state = state == null ? ROLE_STOPPED : state;
            this.retries = Math.max(0, retries);
            this.fault = fault;
            this.retryable = retryable;
        }

        public static Role stopped() {
            return new Role(ROLE_STOPPED, 0, null, false);
        }

        public static Role starting(int retries) {
            return new Role(ROLE_STARTING, retries, null, false);
        }

        public static Role running(int retries) {
            return new Role(ROLE_RUNNING, retries, null, false);
        }

        public static Role backoff(int retries, String fault) {
            return new Role(ROLE_BACKOFF, retries, fault, false);
        }

        public static Role failed(int retries, String fault, boolean retryable) {
            return new Role(ROLE_FAILED, retries, fault, retryable);
        }
    }
}
