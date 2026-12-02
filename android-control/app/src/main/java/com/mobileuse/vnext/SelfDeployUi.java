package com.mobileuse.vnext;

import java.util.regex.Pattern;

/**
 * 自部署层的受控投影：只把 {@link SelfDeployStatus} 的受控枚举转换为界面标签，
 * 并在此处做最后一道白名单过滤。快照与运行摘要只消费本类输出，因此即使上游误把
 * 异常原文、文件路径或 64 位令牌塞进 {@code state}/{@code fault}/{@code faultCode}，
 * 也不会进入 {@link UiSnapshotCodec} 的 JSON 或摘要。
 *
 * <p>三层仍各自独立：引擎准入（{@code control.availability}）、Shizuku 层与两个 Go
 * 角色层分别投影，不把任一层的状态改写成另一层。本类纯 Java，无 Android 依赖。
 */
final class SelfDeployUi {
    static final String MCP_URL = SelfDeployStatus.MCP_URL;
    static final String HTTP_URL = SelfDeployStatus.HTTP_URL;
    static final String STATE_UNKNOWN = "unknown";

    private static final Pattern CONTROL_FAULT = Pattern.compile(
            "(?:service_exit_[1-9][0-9]?|mcp_exit_[1-9][0-9]?|exit_[1-9][0-9]?"
                    + "|ready_timeout|probe_failed|unexpected_exit|stop_timeout"
                    + "|rotation_stop_timeout"
                    + "|service_exhausted|mcp_exhausted"
                    + "|manifest_[a-z0-9_]{1,32}|config_[a-z0-9_]{1,32}"
                    + "|artifact_[a-z0-9_]{1,32})");
    private static final int MAX_FAULT_LENGTH = 48;

    private SelfDeployUi() {
    }

    static UiSnapshotCodec.SelfDeployView view(SelfDeployStatus status) {
        if (status == null) {
            return UiSnapshotCodec.SelfDeployView.unpublished();
        }
        SelfDeployStatus.Shizuku shizuku = status.shizuku == null
                ? SelfDeployStatus.Shizuku.stopped() : status.shizuku;
        SelfDeployStatus.Role service = status.service == null
                ? SelfDeployStatus.Role.stopped() : status.service;
        SelfDeployStatus.Role mcp = status.mcp == null
                ? SelfDeployStatus.Role.stopped() : status.mcp;
        return new UiSnapshotCodec.SelfDeployView(true, status.backgroundWanted,
                status.configReady, status.rotating, status.faultCode,
                shizuku.state, shizuku.userService, shizuku.bridge, shizuku.mode,
                service.state, service.retries, service.fault, service.retryable,
                mcp.state, mcp.retries, mcp.fault, mcp.retryable);
    }

    /** 原生兜底壳与控制界面共用的单行受控摘要；不含令牌、路径或异常原文。 */
    static String summary(SelfDeployStatus status) {
        if (status == null) {
            return "自部署：状态未知";
        }
        StringBuilder out = new StringBuilder(96);
        out.append("自部署：");
        if (!status.backgroundWanted) {
            return out.append("后台未运行").toString();
        }
        if (!status.configReady) {
            out.append("配置准备中");
        } else {
            out.append("服务").append(roleStateLabel(roleState(status.service == null
                    ? null : status.service.state)));
            out.append(" · HTTP-MCP").append(roleStateLabel(roleState(status.mcp == null
                    ? null : status.mcp.state)));
        }
        String shizukuState = shizukuState(status.shizuku == null ? null : status.shizuku.state);
        out.append(" · ").append(shizukuStateLabel(shizukuState));
        String bridge = bridge(status.shizuku == null ? null : status.shizuku.bridge);
        if (SelfDeployStatus.BRIDGE_CONNECTED.equals(bridge)) {
            out.append(" · ").append(bridgeLabel(bridge));
        } else if (SelfDeployStatus.BRIDGE_LOST.equals(bridge)) {
            out.append(" · ").append(bridgeLabel(bridge));
        }
        if (status.rotating) {
            out.append(" · 密钥重置中");
        }
        String faultLabel = faultLabel(fault(status.faultCode));
        if (faultLabel != null) {
            out.append(" · ").append(faultLabel);
        }
        return out.toString();
    }

    /** Shizuku 六态白名单；未知值统一为 {@code unknown}，不回显上游原文。 */
    static String shizukuState(String raw) {
        if (raw == null) {
            return STATE_UNKNOWN;
        }
        switch (raw) {
            case SelfDeployStatus.SHIZUKU_UNAVAILABLE:
            case SelfDeployStatus.SHIZUKU_PERMISSION_REQUIRED:
            case SelfDeployStatus.SHIZUKU_CONNECTING:
            case SelfDeployStatus.SHIZUKU_READY:
            case SelfDeployStatus.SHIZUKU_DENIED:
            case SelfDeployStatus.SHIZUKU_STOPPED:
                return raw;
            default:
                return STATE_UNKNOWN;
        }
    }

    static String shizukuMode(String raw) {
        if (SelfDeployStatus.Shizuku.MODE_ROOT.equals(raw)
                || SelfDeployStatus.Shizuku.MODE_SHELL.equals(raw)) {
            return raw;
        }
        return SelfDeployStatus.Shizuku.MODE_UNKNOWN;
    }

    static String shizukuModeLabel(String mode) {
        switch (shizukuMode(mode)) {
            case SelfDeployStatus.Shizuku.MODE_ROOT: return "Root (UID 0)";
            case SelfDeployStatus.Shizuku.MODE_SHELL: return "Shell (UID 2000)";
            default: return "未知";
        }
    }

    static String bridge(String raw) {
        if (raw == null) {
            return STATE_UNKNOWN;
        }
        switch (raw) {
            case SelfDeployStatus.BRIDGE_IDLE:
            case SelfDeployStatus.BRIDGE_CONNECTED:
            case SelfDeployStatus.BRIDGE_LOST:
                return raw;
            default:
                return STATE_UNKNOWN;
        }
    }

    static String roleState(String raw) {
        if (raw == null) {
            return STATE_UNKNOWN;
        }
        switch (raw) {
            case SelfDeployStatus.ROLE_STOPPED:
            case SelfDeployStatus.ROLE_STARTING:
            case SelfDeployStatus.ROLE_RUNNING:
            case SelfDeployStatus.ROLE_BACKOFF:
            case SelfDeployStatus.ROLE_FAILED:
                return raw;
            default:
                return STATE_UNKNOWN;
        }
    }

    /**
     * 受控故障码白名单：只接受监督器已声明的短码族，且总长不超过 48。
     * 64 位小写十六进制令牌（长度 64 且无前缀）在这里必然被拒绝为 {@code null}。
     */
    static String fault(String raw) {
        if (raw == null) {
            return null;
        }
        String candidate = raw.trim();
        if (candidate.isEmpty() || candidate.length() > MAX_FAULT_LENGTH
                || !CONTROL_FAULT.matcher(candidate).matches()) {
            return null;
        }
        return candidate;
    }

    static String shizukuStateLabel(String state) {
        switch (state == null ? STATE_UNKNOWN : state) {
            case SelfDeployStatus.SHIZUKU_UNAVAILABLE: return "Shizuku 服务未运行";
            case SelfDeployStatus.SHIZUKU_PERMISSION_REQUIRED: return "需要 Shizuku 授权";
            case SelfDeployStatus.SHIZUKU_CONNECTING: return "正在连接 Shizuku";
            case SelfDeployStatus.SHIZUKU_READY: return "Shizuku 已授权";
            case SelfDeployStatus.SHIZUKU_DENIED: return "Shizuku 授权被拒绝";
            case SelfDeployStatus.SHIZUKU_STOPPED: return "Shizuku 已停止";
            default: return "Shizuku 状态未知";
        }
    }

    static String bridgeLabel(String bridge) {
        switch (bridge == null ? STATE_UNKNOWN : bridge) {
            case SelfDeployStatus.BRIDGE_IDLE: return "桥接未连接";
            case SelfDeployStatus.BRIDGE_CONNECTED: return "桥接已连接";
            case SelfDeployStatus.BRIDGE_LOST: return "桥接已断开";
            default: return "桥接状态未知";
        }
    }

    static String roleStateLabel(String state) {
        switch (state == null ? STATE_UNKNOWN : state) {
            case SelfDeployStatus.ROLE_STOPPED: return "已停止";
            case SelfDeployStatus.ROLE_STARTING: return "启动中";
            case SelfDeployStatus.ROLE_RUNNING: return "运行中";
            case SelfDeployStatus.ROLE_BACKOFF: return "等待重试";
            case SelfDeployStatus.ROLE_FAILED: return "故障";
            default: return "状态未知";
        }
    }

    /** 只映射已知受控短码；未知或非白名单码（含任何令牌）一律不产出文案。 */
    static String faultLabel(String fault) {
        if (fault == null) {
            return null;
        }
        if (fault.startsWith("service_exit_")) {
            return exitLabel(fault.substring("service_exit_".length()), "服务");
        }
        if (fault.startsWith("mcp_exit_")) {
            return exitLabel(fault.substring("mcp_exit_".length()), "HTTP-MCP");
        }
        if (fault.startsWith("exit_")) {
            return exitLabel(fault.substring("exit_".length()), "服务");
        }
        switch (fault) {
            case "ready_timeout": return "启动就绪超时";
            case "probe_failed": return "就绪探针失败";
            case "unexpected_exit": return "进程意外退出";
            case "stop_timeout": return "停止服务超时";
            case "rotation_stop_timeout": return "重新生成密钥前停止服务超时";
            case "service_exhausted": return "服务连续失败后停止重试";
            case "mcp_exhausted": return "HTTP-MCP 连续失败后停止重试";
            default:
                if (fault.startsWith("manifest_")) {
                    return "制品清单校验失败";
                }
                if (fault.startsWith("config_")) {
                    return "配置准备失败";
                }
                if (fault.startsWith("artifact_")) {
                    return "制品释放校验失败";
                }
                return null;
        }
    }

    private static String exitLabel(String code, String role) {
        switch (code) {
            case "1": return role + "运行中异常退出";
            case "2": return role + "配置或策略错误";
            case "3": return role + "运行目录被占用";
            case "4": return role + "存储目录不可用";
            case "5": return role + "设备或 Shizuku 初始化失败";
            case "6": return role + "端口监听失败";
            default: return role + "异常退出";
        }
    }
}

/**
 * 页面「查看/复制」到本机待处理请求之间的单次序号闸门。每个请求分配新的单调 id，
 * 只有 id 与当前 pending 完全一致的回传才被接受；取消/超时后再到的明文一律丢弃。
 * 纯 Java，无 Android 依赖，{@code UiSnapshotCodecTest} 直接覆盖迟到、取消与复制/查看切换。
 */
final class AccessTokenRequestGate {
    static final class Accepted {
        final boolean copy;
        final String token;

        Accepted(boolean copy, String token) {
            this.copy = copy;
            this.token = token;
        }
    }

    static final class Cancelled {
        final boolean copy;

        Cancelled(boolean copy) {
            this.copy = copy;
        }
    }

    private long nextId;
    private long pendingId = -1L;
    private boolean pendingCopy;

    synchronized long begin(boolean copy) {
        nextId++;
        pendingId = nextId;
        pendingCopy = copy;
        return nextId;
    }

    synchronized Accepted accept(long requestId, String token) {
        if (pendingId < 0 || requestId != pendingId || token == null || token.isEmpty()) {
            return null;
        }
        boolean copy = pendingCopy;
        pendingId = -1L;
        pendingCopy = false;
        return new Accepted(copy, token);
    }

    /** 取消当前请求；返回 null 表示本就没有待处理请求。 */
    synchronized Cancelled cancel() {
        if (pendingId < 0) {
            return null;
        }
        Cancelled cancelled = new Cancelled(pendingCopy);
        pendingId = -1L;
        pendingCopy = false;
        return cancelled;
    }

    synchronized boolean waiting() {
        return pendingId >= 0;
    }
}