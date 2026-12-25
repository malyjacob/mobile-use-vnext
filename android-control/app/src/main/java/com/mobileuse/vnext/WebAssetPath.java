package com.mobileuse.vnext;

import java.net.URI;
import java.net.URISyntaxException;
import java.util.Locale;
import java.util.regex.Pattern;

/**
 * WebView 同源资产路径解析的纯 Java 逻辑：把虚拟源 {@code https://appassets.local/...} 的请求
 * 判定为「允许 + 资产路径 + MIME + 缓存策略」或 403/404。
 *
 * <p>职责边界：只做来源/方法校验、编解码态双重防穿越、SPA 路由白名单与 MIME 映射，
 * 不读 {@code AssetManager}、不构造网络响应、不依赖 Android 或 {@code org.json}，
 * 因此可直接在纯 JDK 环境（{@code android-control/test.ps1}）做单元测试。
 * 打开资产文件失败时的 404 由 Android 侧拦截器负责，本类只回答「该不该读、读哪个」。
 *
 * <p>判定顺序固定，任一不满足立即返回对应状态，绝不抛异常：方法必须是精确的 {@code GET}
 * （大小写变体一律拒绝）；URL 必须由 {@link URI} 解析成功且为无端口、无 userinfo 的
 * {@code https://appassets.local}；路径在原始态与 percent-decode 态下分别拒绝 NUL、
 * 反斜杠、控制字符、连续斜杠与 {@code .}/{@code ..} 路径段，原始态还拒绝任何 {@code %2e}
 * （大小写不敏感）——只解码一遍也不足以证明安全，必须两种表示都干净。
 */
final class WebAssetPath {
    /** 允许读取：{@link Resolved#assetPath} 相对 APK 的 {@code assets/} 根。 */
    static final int STATUS_OK = 200;
    /** 来源、方法或路径编码不合法：一律空响应，不暴露任何资产存在性。 */
    static final int STATUS_FORBIDDEN = 403;
    /** 白名单之外的路由、扩展名或文件名：不区分「不存在」与「不允许」。 */
    static final int STATUS_NOT_FOUND = 404;

    /** 精确虚拟主机名；仅此一个同源来源，不接受子域、尾点或 IDN 变体。 */
    private static final String HOST = "appassets.local";
    private static final String INDEX_ASSET = "ui/index.html";
    private static final String INDEX_CACHE_CONTROL = "no-store";
    private static final String ASSET_CACHE_CONTROL = "public, max-age=31536000, immutable";

    private static final String MIME_HTML = "text/html; charset=utf-8";
    private static final String MIME_JAVASCRIPT = "application/javascript; charset=utf-8";
    private static final String MIME_CSS = "text/css; charset=utf-8";
    private static final String MIME_SVG = "image/svg+xml";
    private static final String MIME_JSON = "application/json; charset=utf-8";
    private static final String MIME_PNG = "image/png";
    private static final String MIME_WOFF2 = "font/woff2";

    /** 消息详情路由的消息 id 边界；超出该形状一律不是 SPA 路由。 */
    private static final Pattern MESSAGE_DETAIL_ROUTE =
            Pattern.compile("^/messages/M[1-9][0-9]{0,62}$");
    /** 静态资产允许的字符集：ASCII 文件名，避免解码后再做任何路径解释。 */
    private static final Pattern SAFE_ASSET_PATH = Pattern.compile("[A-Za-z0-9._/-]+");

    private WebAssetPath() {
    }

    /** 解析结果；{@code status != 200} 时其余字段均为 {@code null}。 */
    static final class Resolved {
        /** 200、403 或 404。 */
        public final int status;
        /** 200 时非 null，形如 {@code ui/index.html}（相对 assets 根）。 */
        public final String assetPath;
        /** 200 时非 null，带 charset 的精确 MIME。 */
        public final String mimeType;
        /** 200 时非 null：入口页 {@code no-store}，带哈希静态资产一年 immutable。 */
        public final String cacheControl;

        private Resolved(int status, String assetPath, String mimeType, String cacheControl) {
            this.status = status;
            this.assetPath = assetPath;
            this.mimeType = mimeType;
            this.cacheControl = cacheControl;
        }

        @Override public String toString() {
            return "Resolved{status=" + status + ", assetPath=" + assetPath
                    + ", mimeType=" + mimeType + ", cacheControl=" + cacheControl + '}';
        }
    }

    /**
     * 判定一次请求。{@code method} 为原始 HTTP 方法（区分大小写），{@code url} 为原始 URL 字符串
     * （可含查询串与锚点，路由只看 path）。
     */
    static Resolved resolve(String method, String url) {
        if (!"GET".equals(method)) {
            return forbidden();
        }
        if (url == null) {
            return forbidden();
        }
        URI uri;
        try {
            uri = new URI(url);
        } catch (URISyntaxException invalidUrl) {
            return forbidden();
        }
        if (!"https".equalsIgnoreCase(uri.getScheme())) {
            return forbidden();
        }
        // 端口、userinfo 与 authority 中的 ':'/'@' 都可能是同源混淆或重定向到别处的入口，
        // 统一在 authority 原文层面拒绝，不依赖 URI 字段是否恰好解析成功。
        String rawAuthority = uri.getRawAuthority();
        if (rawAuthority == null
                || rawAuthority.indexOf('@') >= 0
                || rawAuthority.indexOf(':') >= 0) {
            return forbidden();
        }
        if (uri.getRawUserInfo() != null || uri.getPort() != -1) {
            return forbidden();
        }
        String host = uri.getHost();
        if (host == null || !HOST.equalsIgnoreCase(host)) {
            return forbidden();
        }

        String rawPath = uri.getRawPath();
        if (rawPath == null || rawPath.isEmpty()) {
            rawPath = "/";
        }
        String decodedPath = percentDecode(rawPath);
        if (decodedPath == null) {
            // 非法百分号转义：既无法证明安全，也不做部分解码后的猜测。
            return forbidden();
        }
        if (hasForbiddenShape(rawPath) || hasForbiddenShape(decodedPath)) {
            return forbidden();
        }
        if (containsIgnoreCase(rawPath, "%2e")) {
            // 编码点号可以绕过按段比较的 ".." 检查；原始态一旦出现就直接拒绝，
            // 不做"解码后看起来没问题"的放行。
            return forbidden();
        }

        if ("/".equals(decodedPath)
                || "/about".equals(decodedPath)
                || "/messages".equals(decodedPath)
                || MESSAGE_DETAIL_ROUTE.matcher(decodedPath).matches()) {
            return ok(INDEX_ASSET, MIME_HTML, INDEX_CACHE_CONTROL);
        }
        return staticAsset(decodedPath);
    }

    /** 静态资产：字符集、扩展名双重白名单，未知扩展名（含 {@code .map}）一律 404。 */
    private static Resolved staticAsset(String path) {
        if (!path.startsWith("/") || !SAFE_ASSET_PATH.matcher(path).matches()) {
            return notFound();
        }
        String mimeType = mimeTypeFor(path);
        if (mimeType == null) {
            return notFound();
        }
        String assetPath = "ui" + path;
        // 直接请求 shell 文档时同样不允许缓存：覆盖安装后旧 index.html 仍指向已删除的内容哈希
        // 资产，表现为白屏；只有带内容哈希的 assets 才允许长期缓存。
        return ok(assetPath, mimeType,
                INDEX_ASSET.equals(assetPath) ? INDEX_CACHE_CONTROL : ASSET_CACHE_CONTROL);
    }

    /** 只按最后一段的最后一个点取扩展名；末段没有点或点在开头都视为未知扩展名。 */
    private static String mimeTypeFor(String path) {
        int slash = path.lastIndexOf('/');
        String name = path.substring(slash + 1);
        int dot = name.lastIndexOf('.');
        if (dot <= 0 || dot == name.length() - 1) {
            return null;
        }
        String extension = name.substring(dot + 1).toLowerCase(Locale.ROOT);
        switch (extension) {
            case "html": return MIME_HTML;
            case "js":
            case "mjs": return MIME_JAVASCRIPT;
            case "css": return MIME_CSS;
            case "svg": return MIME_SVG;
            case "json": return MIME_JSON;
            case "png": return MIME_PNG;
            case "woff2": return MIME_WOFF2;
            default: return null;
        }
    }

    /**
     * 原始态与解码态共用的形状拒绝：NUL、反斜杠、控制字符、连续斜杠与
     * {@code .}/{@code ..} 路径段。任何一条命中都意味着路径可能被解释成别的资源。
     */
    private static boolean hasForbiddenShape(String path) {
        if (path.indexOf('\u0000') >= 0 || path.indexOf('\\') >= 0) {
            return true;
        }
        for (int i = 0; i < path.length(); i++) {
            char value = path.charAt(i);
            if (value < 0x20 || value == 0x7F) {
                return true;
            }
        }
        if (path.indexOf("//") >= 0) {
            return true;
        }
        int start = 0;
        while (true) {
            int slash = path.indexOf('/', start);
            String segment = slash < 0 ? path.substring(start) : path.substring(start, slash);
            if (".".equals(segment) || "..".equals(segment)) {
                return true;
            }
            if (slash < 0) {
                return false;
            }
            start = slash + 1;
        }
    }

    /**
     * 自实现 percent-decode：只做字节级 {@code %XX} 展开，不做 {@code +} → 空格
     * （{@link java.net.URLDecoder} 的 form 语义会改变路径含义），也不解码 UTF-8。
     * 非 ASCII 字节保持为字符，随后由资产字符集白名单拒绝。非法转义返回 {@code null}。
     */
    private static String percentDecode(String value) {
        StringBuilder decoded = new StringBuilder(value.length());
        for (int i = 0; i < value.length(); i++) {
            char current = value.charAt(i);
            if (current != '%') {
                decoded.append(current);
                continue;
            }
            if (i + 2 >= value.length()) {
                return null;
            }
            int high = hexValue(value.charAt(i + 1));
            int low = hexValue(value.charAt(i + 2));
            if (high < 0 || low < 0) {
                return null;
            }
            decoded.append((char) ((high << 4) | low));
            i += 2;
        }
        return decoded.toString();
    }

    private static int hexValue(char value) {
        if (value >= '0' && value <= '9') {
            return value - '0';
        }
        if (value >= 'a' && value <= 'f') {
            return value - 'a' + 10;
        }
        if (value >= 'A' && value <= 'F') {
            return value - 'A' + 10;
        }
        return -1;
    }

    private static boolean containsIgnoreCase(String value, String needle) {
        return value.toLowerCase(Locale.ROOT).contains(needle);
    }

    private static Resolved ok(String assetPath, String mimeType, String cacheControl) {
        return new Resolved(STATUS_OK, assetPath, mimeType, cacheControl);
    }

    private static Resolved forbidden() {
        return new Resolved(STATUS_FORBIDDEN, null, null, null);
    }

    private static Resolved notFound() {
        return new Resolved(STATUS_NOT_FOUND, null, null, null);
    }
}
