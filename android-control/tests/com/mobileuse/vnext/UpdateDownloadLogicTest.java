package com.mobileuse.vnext;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;

/** Synthetic release data only. No GitHub, Android SDK or device is used. */
public final class UpdateDownloadLogicTest {
    private static final String PACKAGE = "test.updater";
    private static final String PIN = hash("certificate");
    private static final String HASH = hash("abc");
    private static final String COMMIT = hash("source").substring(0, 40);
    private static final String CATALOG = "{\"count\":7,\"sha256\":\"" + hash("catalog") + "\"}";
    private static final String COMMON = "\"release_version\":\"1.10.2\",\"contract_version\":8,"
            + "\"source_commit\":\"" + COMMIT + "\",\"maintenance_evidence\":false,\"tool_catalog\":" + CATALOG;
    private static final String EMBEDDED = "{" + COMMON + ",\"android_version_code\":10,\"abi\":\"arm64-v8a\"}";
    private static final String MANIFEST = "{" + COMMON
            + ",\"format\":\"mobile-use-vnext-release\",\"version\":1,\"source_dirty\":false,"
            + "\"build_target\":{\"goos\":\"linux\",\"goarch\":\"arm64\",\"cgo_enabled\":false},"
            + "\"android\":{\"package\":\"" + PACKAGE + "\",\"version_name\":\"1.10.2\","
            + "\"version_code\":10,\"signing_cert_sha256\":\"" + PIN + "\"},"
            + "\"artifacts\":[{\"name\":\"control.apk\",\"path\":\"control.apk\",\"bytes\":3,"
            + "\"sha256\":\"" + HASH + "\"}]}";
    private static final String ASSET = "{\"id\":12,\"name\":\"control.apk\",\"state\":\"uploaded\","
            + "\"size\":3,\"digest\":\"sha256:" + HASH + "\"}";

    private static String metadata(String manifest) {
        return "{\"id\":9876543210,\"draft\":false,\"prerelease\":false,"
                + "\"tag_name\":\"v1.10.2\",\"published_at\":\"2026-12-25T12:34:56Z\","
                + "\"body\":\"# release\\n\\n**下载** [说明](https://example.invalid)\\n\\n其余\","
                + "\"assets\":[" + ASSET + ",{\"id\":14,\"name\":\"manifest.json\",\"state\":\"uploaded\","
                + "\"size\":" + raw(manifest).length + ",\"digest\":\"sha256:" + hash(manifest) + "\"}],"
                + "\"optional\":[null,{},1.5e-2,\"\\uD83D\\uDC3E\"]}";
    }

    public static void main(String[] args) throws Exception {
        UpdateRelease release = parse(MANIFEST);
        check(release.releaseId == 9876543210L && release.assetId == 12 && release.manifestId == 14);
        check(release.summary.equals("下载 说明") && release.date.equals("2026-12-25"));
        check(release.tag.equals("v1.10.2") && release.versionCode == 10 && release.contract == 8);
        check(release.sameTarget(UpdateRelease.decode(release.encode())));
        check(!release.sameTarget(UpdateRelease.decode(release.encode().replace("\"apk\":12", "\"apk\":15"))));
        rejected("metadata", () -> UpdateRelease.decode(release.encode().replace("\"code\":10", "\"code\":0")));
        badJsonAndReleases();
        summaries();
        redirects();
        identity(release);
        transfers(release);
        System.out.println("UpdateDownloadLogicTest passed");
    }

    private static void badJsonAndReleases() throws IOException {
        String data = metadata(MANIFEST);
        for (String value : new String[] {
                data + " {}", data.substring(0, data.length() - 1) + ",}",
                data.replace("\"draft\":false", "\"draft\":true"),
                data.replace("\"prerelease\":false", "\"prerelease\":true"),
                data.replace("\"draft\":false", "\"draft\":null,\"dr\\u0061ft\":false"),
                data.replace("\"id\":12", "\"id\":14"), data.replace("v1.10.2", "v1.10.1"),
                data.replace("control.apk", "control.aab"), data.replace("uploaded", "pending"),
                data.replace(ASSET, ASSET + "," + ASSET), data.replace(hash(MANIFEST), PIN),
                data.replace(HASH, PIN), data.replace("9876543210", "9223372036854775808"),
                data.replace("\"size\":3", "\"size\":134217729"),
                data.replace("2026-12-25", "invalid"), data.replace("\\uD83D", "")}) {
            rejected("metadata", () -> bind(value, MANIFEST));
        }
        for (String value : new String[] {"0", "-1", "1.0", "\"10\"", "null", "1e1", "true",
                "01", "2147483648", "10,\"version_code\":10"}) {
            rejected("metadata", () -> parse(MANIFEST.replace("\"version_code\":10", "\"version_code\":" + value)));
        }
        for (String value : new String[] {
                MANIFEST.replace("maintenance_evidence\":false", "maintenance_evidence\":true"),
                MANIFEST.replace("source_dirty\":false", "source_dirty\":true"),
                MANIFEST.replace("arm64", "amd64"), MANIFEST.replace(PACKAGE, "wrong.app"),
                MANIFEST.replace("control.apk", "../control.apk"), MANIFEST.replace(PIN, HASH),
                MANIFEST.replace(HASH, PIN), MANIFEST.replace("\"bytes\":3", "\"bytes\":4"),
                MANIFEST.replace("version_name\":\"1.10.2", "version_name\":\"1.10.3"),
                MANIFEST.replace(COMMIT, "not-a-commit"), MANIFEST.replace("\"count\":7", "\"count\":0")}) {
            rejected("metadata", () -> parse(value));
        }
        rejected("metadata", () -> new UpdateDownloadLogic.Publication(new byte[512 * 1024 + 1]));
        rejected("metadata", () -> UpdateJson.read(new byte[]{'{', '"', (byte) 0xff, '"', ':', '0', '}'}));
        rejected("metadata", () -> UpdateJson.read(raw("{\"key\":" + repeat("[", 40) + "0" + repeat("]", 40) + "}")));
    }

    private static void summaries() throws IOException {
        check(UpdateDownloadLogic.summary(null).isEmpty());
        check(UpdateDownloadLogic.summary(" # header\n\n![a](bad)\n~~~\nno\n~~~\n\n").isEmpty());
        check(UpdateDownloadLogic.summary("# header\n\n![icon](bad)\n~~~\nfoo\n~~~\n"
                + "<b>新</b>功能\n更多说明\n\n## changes").equals("新功能 更多说明"));
        String emoji = repeat("\uD83D\uDC3E", 150);
        check(UpdateDownloadLogic.summary(emoji).equals(emoji));
        check(UpdateDownloadLogic.summary(emoji + "a").equals(emoji + "…"));
        check(UpdateDownloadLogic.summary(emoji + repeat("a", 5000)).equals(emoji + "…"));
    }

    private static void redirects() throws IOException {
        String valid = "https://release-assets.githubusercontent.com/path?x=1";
        check(UpdateDownloadLogic.redirect(valid, 3).toString().equals(valid));
        check(UpdateDownloadLogic.redirect("https://objects.githubusercontent.com:443/path", 1).getPort() == 443);
        rejected("metadata", () -> UpdateDownloadLogic.redirect(valid, 4));
        for (String url : new String[]{null, "/path", "https://localhost/asset", "file:///tmp/apk",
                "http://api.github.com/path", "https://api.github.com.invalid/path",
                "https://api.github.com:444/path", "https://attacker@api.github.com/path",
                "https://api.github.com@attacker.invalid/path", "https://api.github.com/path#x",
                "https://api.github.com\\@invalid.example/path"}) {
            rejected("metadata", () -> UpdateDownloadLogic.redirect(url, 1));
        }
    }

    private static void identity(UpdateRelease release) throws IOException {
        UpdateDownloadLogic.checkEmbedded(raw(EMBEDDED), release);
        for (String invalid : new String[] {EMBEDDED.replace("1.10.2", "1.10.3"),
                EMBEDDED.replace(COMMIT, hash("x").substring(0, 40)), EMBEDDED.replace("arm64-v8a", "x86"),
                EMBEDDED.replace("false", "true"), EMBEDDED.replace("count\":7", "count\":8"),
                EMBEDDED.replace("_code\":10", "_code\":9"), EMBEDDED.replace("_version\":8", "_version\":9")}) {
            rejected("metadata", () -> UpdateDownloadLogic.checkEmbedded(raw(invalid), release));
        }
        UpdateDownloadLogic.checkIdentity(release, PIN, PACKAGE, 9, PIN, PACKAGE, "1.10.2", 10, PIN);
        for (int code : new int[]{10, 11}) {
            rejected("verify", () -> UpdateDownloadLogic.checkIdentity(release, PIN, PACKAGE, code,
                    PIN, PACKAGE, "1.10.2", 10, PIN));
        }
        rejected("verify", () -> UpdateDownloadLogic.checkIdentity(release, PIN, PACKAGE, 9, PIN, PACKAGE, "1.10.2", 10, HASH));
        rejected("verify", () -> UpdateDownloadLogic.checkIdentity(release, PIN, PACKAGE, 9, HASH, PACKAGE, "1.10.2", 10, PIN));
        rejected("verify", () -> UpdateDownloadLogic.checkIdentity(release, HASH, PACKAGE, 9, HASH, PACKAGE, "1.10.2", 10, HASH));
        rejected("verify", () -> UpdateDownloadLogic.checkIdentity(release, PIN, PACKAGE, 9, PIN, "other", "1.10.2", 10, PIN));
        rejected("verify", () -> UpdateDownloadLogic.checkIdentity(release, PIN, PACKAGE, 9, PIN, PACKAGE, "1.10.3", 10, PIN));
        rejected("verify", () -> UpdateDownloadLogic.checkIdentity(release, PIN, PACKAGE, 9, PIN, PACKAGE, "1.10.2", 11, PIN));
    }

    private static void transfers(UpdateRelease release) throws IOException {
        check(UpdateDownloadLogic.acceptsDownload(100, release, 2, 2));
        check(!UpdateDownloadLogic.acceptsDownload(100, release, 2, 1)); // replaced job
        check(!UpdateDownloadLogic.acceptsDownload(0, release, 2, 2));   // cancelled or already published
        check(!UpdateDownloadLogic.acceptsDownload(100, null, 2, 2));    // target removed
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        UpdateTransfer.copy(input("abc"), output, release, null, count -> check(count == 3));
        check(Arrays.equals(output.toByteArray(), raw("abc")));
        for (String bad : new String[]{"", "a", "abd", "abcd"}) {
            rejected("verify", () -> UpdateTransfer.copy(input(bad), null, release, null, null));
        }
        try (UpdateTransfer transfer = new UpdateTransfer(10000)) {
            rejected("metadata", () -> transfer.metadata(input("four"), 3));
            check(Arrays.equals(transfer.metadata(input("four"), 4), raw("four")));
            // A cancellation on the last progress callback still vetoes completion.
            rejected("cancelled", () -> UpdateTransfer.copy(input("abc"), output, release, transfer,
                    count -> transfer.cancel()));
        }
        try (UpdateTransfer expired = new UpdateTransfer(0)) {
            rejected("timeout", () -> expired.metadata(input("x"), 1));
        }
        check("timeout".equals(UpdateFailure.code(new SocketTimeoutException())));
        check("network".equals(UpdateFailure.code(new IOException("private"))));
    }

    private static ByteArrayInputStream input(String value) { return new ByteArrayInputStream(raw(value)); }
    private static byte[] raw(String value) { return value.getBytes(StandardCharsets.UTF_8); }
    private static String hash(String value) { return UpdateDownloadLogic.hex(UpdateDownloadLogic.sha256().digest(raw(value))); }
    private static String repeat(String value, int count) {
        StringBuilder out = new StringBuilder();
        for (int i = 0; i < count; i++) out.append(value);
        return out.toString();
    }

    private static UpdateRelease parse(String manifest) throws IOException { return bind(metadata(manifest), manifest); }

    private static UpdateRelease bind(String github, String manifest) throws IOException {
        return new UpdateDownloadLogic.Publication(raw(github)).bind(raw(manifest), PACKAGE, PIN);
    }

    private interface Attempt { void run() throws IOException; }

    private static void rejected(String expected, Attempt attempt) throws IOException {
        try {
            attempt.run();
            throw new AssertionError("invalid input accepted");
        } catch (UpdateFailure error) {
            check(expected.equals(UpdateFailure.code(error)));
        }
    }

    private static void check(boolean condition) {
        if (!condition) throw new AssertionError();
    }
}
