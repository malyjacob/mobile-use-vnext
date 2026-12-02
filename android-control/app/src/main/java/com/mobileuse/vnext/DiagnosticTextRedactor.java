package com.mobileuse.vnext;

import java.util.regex.Pattern;

/**
 * 受控诊断文本脱敏：只把可能夹带本机私密路径与凭据字段名的片段替换为固定中文占位，
 * 其余解释性文本保持原样。纯 Java，不依赖 Android，可由 {@code android-control/test.ps1}
 * 直接单测；{@link UiSnapshotMapper} 是唯一调用方，避免界面层出现第二套规则。
 *
 * <p>覆盖范围（提案 07 §4.5 的强制项）：
 * <ul>
 *   <li>私有目录：{@code files/…} 与 {@code self-deploy/…}；</li>
 *   <li>私密文件名：{@code connection.json}、{@code mcp-config.json}、{@code config.json}、
 *       {@code runtime-mode.json}、{@code shizuku-development.json}；</li>
 *   <li>凭据字段名：{@code control_token}、{@code agent_token}、{@code mcp_token}、
 *       {@code access_token}、{@code internal_token}、{@code shizuku.token}。</li>
 * </ul>
 * 这里只处理文本字段；令牌本身不允许进入 {@link UiSnapshotCodec.Input}、快照或运行摘要，
 * 因此不存在“令牌值被打码后仍可还原”的路径。
 */
final class DiagnosticTextRedactor {
    private static final Pattern SELF_DEPLOY_PATH = Pattern.compile(
            "(?:files/)?self-deploy/[A-Za-z0-9_./%+\\\\-]*");
    private static final Pattern PRIVATE_PATH = Pattern.compile(
            "files/[A-Za-z0-9_./%+\\\\-]++");
    private static final Pattern CREDENTIAL_NAME = Pattern.compile(
            "control_token|agent_token|mcp_token|access_token|internal_token|shizuku\\.token",
            Pattern.CASE_INSENSITIVE);
    private static final Pattern PRIVATE_FILE = Pattern.compile(
            "shizuku-development\\.json|runtime-mode\\.json|mcp-config\\.json|connection\\.json|config\\.json",
            Pattern.CASE_INSENSITIVE);
    private static final String PATH_PLACEHOLDER = "本机私有配置";
    private static final String TOKEN_PLACEHOLDER = "令牌";

    private DiagnosticTextRedactor() {
    }

    static String redact(String text) {
        if (text == null) {
            return null;
        }
        String redacted = SELF_DEPLOY_PATH.matcher(text).replaceAll(PATH_PLACEHOLDER);
        redacted = PRIVATE_PATH.matcher(redacted).replaceAll(PATH_PLACEHOLDER);
        // 先替换更长的文件名，避免 config.json 抢先命中 mcp-config.json 的后半段。
        redacted = PRIVATE_FILE.matcher(redacted).replaceAll(PATH_PLACEHOLDER);
        redacted = CREDENTIAL_NAME.matcher(redacted).replaceAll(TOKEN_PLACEHOLDER);
        return redacted;
    }
}