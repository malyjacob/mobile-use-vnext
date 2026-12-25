package com.mobileuse.vnext;

/**
 * Pure JVM checks for the WebView same-origin asset resolver: host/method/scheme gate,
 * encoded-vs-decoded traversal defence, SPA routes, MIME and cache policy.
 */
public final class WebAssetPathTest {
    private static final String ORIGIN = "https://appassets.local";

    public static void main(String[] args) {
        spaRoutesMapToIndex();
        staticAssetsCarryExactMime();
        hostAndSchemeAreStrict();
        methodMustBeExactGet();
        traversalIsRejectedInBothEncodings();
        unknownPathsAndExtensionsAreNotFound();
        messageDetailRouteIsStrict();
        queryAndFragmentDoNotAffectRouting();
        shellDocumentIsNeverCached();
        System.out.println("WebAssetPathTest passed");
    }

    private static void spaRoutesMapToIndex() {
        for (String path : new String[] {"/", "/about", "/messages", "/messages/M18", "/messages/M1"}) {
            WebAssetPath.Resolved resolved = WebAssetPath.resolve("GET", ORIGIN + path);
            check(resolved.status == WebAssetPath.STATUS_OK, "route must resolve: " + path);
            check("ui/index.html".equals(resolved.assetPath), "route maps to index: " + path);
            check("text/html; charset=utf-8".equals(resolved.mimeType),
                    "index mime is html: " + path);
            check("no-store".equals(resolved.cacheControl), "index is not cached: " + path);
        }
        // 最长消息 id：1 位非零数字 + 62 位数字。
        String longest = "M1" + repeat('7', 62);
        check(WebAssetPath.resolve("GET", ORIGIN + "/messages/" + longest).status
                == WebAssetPath.STATUS_OK, "63-digit message id still routes");
        // 不带尾斜杠的裸源同样视为首页（WebView 首次加载的等价形态）。
        WebAssetPath.Resolved bare = WebAssetPath.resolve("GET", ORIGIN);
        check(bare.status == WebAssetPath.STATUS_OK, "bare origin resolves");
        check("ui/index.html".equals(bare.assetPath), "bare origin maps to index");
    }

    private static void staticAssetsCarryExactMime() {
        assertAsset("/assets/index-abc.js", "ui/assets/index-abc.js",
                "application/javascript; charset=utf-8");
        assertAsset("/assets/app.mjs", "ui/assets/app.mjs",
                "application/javascript; charset=utf-8");
        assertAsset("/assets/app.css", "ui/assets/app.css", "text/css; charset=utf-8");
        assertAsset("/favicon.svg", "ui/favicon.svg", "image/svg+xml");
        assertAsset("/assets/manifest.json", "ui/assets/manifest.json",
                "application/json; charset=utf-8");
        assertAsset("/assets/logo.png", "ui/assets/logo.png", "image/png");
        assertAsset("/assets/font-x.woff2", "ui/assets/font-x.woff2", "font/woff2");
        // 扩展名大小写不敏感，资产路径保持原始大小写。
        assertAsset("/assets/APP.CSS", "ui/assets/APP.CSS", "text/css; charset=utf-8");
        WebAssetPath.Resolved versioned = WebAssetPath.resolve("GET", ORIGIN + "/assets/app.css");
        check("public, max-age=31536000, immutable".equals(versioned.cacheControl),
                "hashed assets are immutable");
    }

    private static void hostAndSchemeAreStrict() {
        // host 大小写不敏感，但必须是精确主机名。
        check(WebAssetPath.resolve("GET", "https://APPASSETS.LOCAL/messages").status
                == WebAssetPath.STATUS_OK, "uri host comparison is case-insensitive");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "http://appassets.local/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "file:///android_asset/index.html");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "https://evil.local/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "https://appassets.local.evil.local/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "https://appassets.local:443/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "https://user@appassets.local/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "https://appassets.local:/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", null);
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", "not a url at all");
    }

    private static void methodMustBeExactGet() {
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "POST", ORIGIN + "/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "get", ORIGIN + "/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "HEAD", ORIGIN + "/");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, null, ORIGIN + "/");
    }

    private static void traversalIsRejectedInBothEncodings() {
        // 解码态可见的 ".." 路径段。
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/../etc/passwd");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/../index.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/./index.js");
        // 编码点号：原始态出现 %2e 即拒绝（大小写不敏感）。
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/%2e%2e/secret.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/%2E%2E/secret.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/%2e/messages");
        // 反斜杠：原文反斜杠在 URI 解析阶段就非法，编码态由解码后检查拦下。
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets\\evil.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets%5cevil.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets%5C..%5Cevil.js");
        // NUL 与控制字符。
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/index.js%00.png");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/a%0ab.js");
        // 连续斜杠。
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "//assets/index.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets//index.js");
        // 非法百分号转义无法证明安全。
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/%zz.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/%2.js");
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/assets/tail%");
    }

    private static void unknownPathsAndExtensionsAreNotFound() {
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/admin");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/messages/");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/messages/M18/extra");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/assets/index-abc.js.map");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/assets/data.bin");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/assets/noext");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/assets/.hidden");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/assets/trailing.");
        WebAssetPath.Resolved notFound = WebAssetPath.resolve("GET", ORIGIN + "/admin");
        check(notFound.assetPath == null, "404 carries no asset path");
        check(notFound.mimeType == null, "404 carries no mime type");
        check(notFound.cacheControl == null, "404 carries no cache policy");
    }

    private static void messageDetailRouteIsStrict() {
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/messages/M0");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/messages/m18");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/messages/M18/");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/messages/M18x");
        assertStatus(WebAssetPath.STATUS_NOT_FOUND, "GET", ORIGIN + "/messages/M018");
        // 带空格等非法字符的 URL 在解析阶段即被拒绝，不会是「资源不存在」。
        assertStatus(WebAssetPath.STATUS_FORBIDDEN, "GET", ORIGIN + "/messages/M18 ");
        check(WebAssetPath.resolve("GET", ORIGIN + "/messages/M18").status
                == WebAssetPath.STATUS_OK, "canonical message detail route resolves");
    }

    private static void queryAndFragmentDoNotAffectRouting() {
        WebAssetPath.Resolved withQuery =
                WebAssetPath.resolve("GET", ORIGIN + "/messages?filter=unread");
        check(withQuery.status == WebAssetPath.STATUS_OK, "query string is ignored");
        check("ui/index.html".equals(withQuery.assetPath), "query still maps to index");
        WebAssetPath.Resolved withFragment =
                WebAssetPath.resolve("GET", ORIGIN + "/assets/app.css#top");
        check(withFragment.status == WebAssetPath.STATUS_OK, "fragment is ignored");
        check("ui/assets/app.css".equals(withFragment.assetPath), "fragment keeps the asset");
    }

    /**
     * 直接请求 shell 文档也必须 `no-store`：覆盖安装后旧 index.html 会指向已删除的内容哈希
     * 资产，长期缓存会表现为白屏。只有带内容哈希的 assets 才允许 immutable。
     */
    private static void shellDocumentIsNeverCached() {
        for (String path : new String[] {"/index.html", "/assets/index-DmHPezfp.js"}) {
            WebAssetPath.Resolved resolved = WebAssetPath.resolve("GET", ORIGIN + path);
            check(resolved.status == WebAssetPath.STATUS_OK, "asset must resolve: " + path);
            if ("/index.html".equals(path)) {
                check("no-store".equals(resolved.cacheControl),
                        "shell document is not cached: " + resolved.cacheControl);
            } else {
                check("public, max-age=31536000, immutable".equals(resolved.cacheControl),
                        "hashed asset stays immutable: " + resolved.cacheControl);
            }
        }
    }

    private static void assertAsset(String path, String assetPath, String mimeType) {
        WebAssetPath.Resolved resolved = WebAssetPath.resolve("GET", ORIGIN + path);
        check(resolved.status == WebAssetPath.STATUS_OK, "asset must resolve: " + path);
        check(assetPath.equals(resolved.assetPath),
                "asset path mismatch for " + path + ": " + resolved.assetPath);
        check(mimeType.equals(resolved.mimeType),
                "mime mismatch for " + path + ": " + resolved.mimeType);
        check("public, max-age=31536000, immutable".equals(resolved.cacheControl),
                "static assets are immutable: " + path);
    }

    private static void assertStatus(int expected, String method, String url) {
        WebAssetPath.Resolved resolved = WebAssetPath.resolve(method, url);
        check(resolved.status == expected,
                "expected " + expected + " but got " + resolved + " for " + method + ' ' + url);
        if (expected != WebAssetPath.STATUS_OK) {
            check(resolved.assetPath == null && resolved.mimeType == null
                    && resolved.cacheControl == null,
                    "rejected request must not carry asset details: " + url);
        }
    }

    private static String repeat(char value, int count) {
        StringBuilder text = new StringBuilder(count);
        for (int i = 0; i < count; i++) {
            text.append(value);
        }
        return text.toString();
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
