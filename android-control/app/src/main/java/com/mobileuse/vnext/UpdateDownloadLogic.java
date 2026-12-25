package com.mobileuse.vnext;

import static com.mobileuse.vnext.UpdateFailure.require;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.StringReader;
import java.net.URI;
import java.net.URISyntaxException;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Instant;
import java.time.ZoneOffset;
import java.time.format.DateTimeParseException;
import java.util.List;
import java.util.regex.Pattern;

/** Pure checks for remote data, archive metadata and redirects. */
final class UpdateDownloadLogic {
    static final int MAX_RELEASE = 512 * 1024;
    static final int MAX_MANIFEST = 64 * 1024;
    static final int MAX_APK = 128 * 1024 * 1024;
    static final String API = "https://api.github.com/repos/malyjacob/mobile-use-vnext/releases/";
    private static final Pattern IMAGE = Pattern.compile("!\\[[^\\[\\]]*\\]\\([^()]*\\)");
    private static final Pattern INLINE_LINK = Pattern.compile("\\[([^\\[\\]]*)\\]\\([^()]*\\)");
    private static final Pattern INLINE_TAG = Pattern.compile("<[^<>]*>");

    private UpdateDownloadLogic() {}

    static boolean acceptsDownload(long deadline, UpdateRelease target, long current, long incoming) {
        return deadline != 0 && target != null && current == incoming;
    }

    static final class Publication {
        final long id, apk, manifest, size, manifestSize;
        final String tag, date, summary, apkDigest, manifestDigest;

        Publication(byte[] release) throws IOException {
            require(release.length <= MAX_RELEASE);
            UpdateJson root = UpdateJson.read(release);
            root.requireFalse("draft");
            root.requireFalse("prerelease");
            id = root.positive("id", Long.MAX_VALUE);
            tag = root.text("tag_name");
            try {
                date = Instant.parse(root.text("published_at")).atOffset(ZoneOffset.UTC).toLocalDate().toString();
            } catch (DateTimeParseException invalid) {
                throw new UpdateFailure("metadata");
            }
            summary = summary(root.nullable("body"));
            List<UpdateJson> assets = root.objects("assets");
            UpdateJson packageAsset = asset(assets, "control.apk");
            UpdateJson metadata = asset(assets, "manifest.json");
            apk = packageAsset.positive("id", Long.MAX_VALUE);
            manifest = metadata.positive("id", Long.MAX_VALUE);
            require(apk != manifest);
            size = packageAsset.positive("size", MAX_APK);
            manifestSize = metadata.positive("size", MAX_MANIFEST);
            apkDigest = packageAsset.nullable("digest");
            manifestDigest = metadata.nullable("digest");
        }

        private static UpdateJson asset(List<UpdateJson> assets, String name) throws UpdateFailure {
            UpdateJson match = null;
            for (UpdateJson asset : assets) {
                if (name.equals(asset.text("name"))) {
                    require(match == null && "uploaded".equals(asset.text("state")));
                    match = asset;
                }
            }
            require(match != null);
            return match;
        }

        UpdateRelease bind(byte[] raw, String packageName, String certificate) throws UpdateFailure {
            require(raw.length == manifestSize);
            String digest = hex(sha256().digest(raw));
            require(manifestDigest == null || ("sha256:" + digest).equals(manifestDigest));
            UpdateJson root = UpdateJson.read(raw);
            require("mobile-use-vnext-release".equals(root.text("format")) && root.integer("version") == 1);
            root.requireFalse("source_dirty");
            root.requireFalse("maintenance_evidence");
            UpdateJson target = root.object("build_target");
            require("linux".equals(target.text("goos")) && "arm64".equals(target.text("goarch")));
            target.requireFalse("cgo_enabled");
            String version = root.text("release_version");
            UpdateJson android = root.object("android");
            require(("v" + version).equals(tag) && version.equals(android.text("version_name"))
                    && packageName.equals(android.text("package"))
                    && certificate.equals(android.text("signing_cert_sha256")));
            List<UpdateJson> artifacts = root.objects("artifacts");
            require(artifacts.size() == 1);
            UpdateJson file = artifacts.get(0);
            String hash = file.text("sha256");
            require("control.apk".equals(file.text("name")) && "control.apk".equals(file.text("path"))
                    && file.positive("bytes", MAX_APK) == size
                    && (apkDigest == null || ("sha256:" + hash).equals(apkDigest)));
            UpdateJson catalog = root.object("tool_catalog");
            return new UpdateRelease(version, date, summary, android.integer("version_code"),
                    root.integer("contract_version"), id, apk, manifest, size, hash, digest,
                    packageName, certificate, root.text("source_commit"), catalog.integer("count"),
                    catalog.text("sha256"));
        }
    }

    static void checkEmbedded(byte[] raw, UpdateRelease release) throws UpdateFailure {
        require(raw.length <= MAX_MANIFEST);
        UpdateJson root = UpdateJson.read(raw);
        root.requireFalse("maintenance_evidence");
        UpdateJson catalog = root.object("tool_catalog");
        require(release.version.equals(root.text("release_version"))
                && release.versionCode == root.integer("android_version_code")
                && release.contract == root.integer("contract_version")
                && "arm64-v8a".equals(root.text("abi"))
                && release.commit.equals(root.text("source_commit"))
                && release.catalogCount == catalog.integer("count")
                && release.catalogSha256.equals(catalog.text("sha256")));
    }

    static void checkIdentity(UpdateRelease release, String pinned, String packageName, long installedCode,
            String installedSigner, String archivePackage, String archiveVersion, long archiveCode,
            String archiveSigner) throws UpdateFailure {
        if (!release.packageName.equals(packageName) || !packageName.equals(archivePackage)
                || archiveCode <= installedCode || archiveCode != release.versionCode
                || !release.version.equals(archiveVersion) || !release.certificate.equals(pinned)
                || !pinned.equals(installedSigner) || !pinned.equals(archiveSigner)) {
            throw new UpdateFailure("verify");
        }
    }

    /** GitHub assets may be redirected to a signed, short-lived CDN URL. Never persist it. */
    static URI redirect(String location, int hops) throws UpdateFailure {
        require(location != null && location.length() <= 16384 && hops >= 1 && hops <= 3);
        try {
            URI next = new URI(location);
            String host = next.getHost();
            require("https".equals(next.getScheme()) && next.getRawUserInfo() == null
                    && next.getRawFragment() == null && (next.getPort() == -1 || next.getPort() == 443)
                    && ("api.github.com".equals(host) || "release-assets.githubusercontent.com".equals(host)
                    || "objects.githubusercontent.com".equals(host)));
            return next;
        } catch (URISyntaxException malformed) {
            throw new UpdateFailure("metadata");
        }
    }

    static MessageDigest sha256() {
        try {
            return MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException impossible) {
            throw new AssertionError(impossible);
        }
    }

    static String hex(byte[] bytes) {
        StringBuilder out = new StringBuilder(bytes.length * 2);
        for (byte next : bytes) {
            out.append(Character.forDigit((next >> 4) & 15, 16));
            out.append(Character.forDigit(next & 15, 16));
        }
        return out.toString();
    }

    static String summary(String body) throws IOException {
        if (body == null || body.isEmpty()) return "";
        BufferedReader lines = new BufferedReader(new StringReader(body));
        StringBuilder paragraph = new StringBuilder();
        String fence = null;
        String line;
        while ((line = lines.readLine()) != null) {
            boolean indent = line.startsWith("    ") || line.startsWith("\t");
            line = line.trim();
            if (fence != null) {
                if (line.startsWith(fence)) fence = null;
                continue;
            }
            if (line.startsWith("\u0060\u0060\u0060") || line.startsWith("~~~")) {
                if (paragraph.length() > 0) break;
                fence = line.substring(0, 3);
                continue;
            }
            if (line.isEmpty() || line.startsWith("#") || line.startsWith("---") || indent) {
                if (paragraph.length() > 0) break;
                continue;
            }
            // Bound work even for a single exceptionally long line of generated Markdown.
            if (line.length() > 4096) line = line.substring(0, line.offsetByCodePoints(0, 2048));
            line = INLINE_TAG.matcher(line).replaceAll("");
            line = INLINE_LINK.matcher(IMAGE.matcher(line).replaceAll("")).replaceAll("$1")
                    .replaceFirst("^[>*+\\- ]+", "").replace("*", "").replace("__", "")
                    .replace("~~", "").replace("\u0060", "")
                    .replaceAll("[\\p{Cntrl}\\p{Cf}\\s]+", " ").trim();
            if (line.isEmpty()) continue;
            if (paragraph.length() != 0) paragraph.append(' ');
            paragraph.append(line);
            if (paragraph.length() > 300) break;
        }
        String result = paragraph.toString();
        return result.codePointCount(0, result.length()) <= 150 ? result
                : result.substring(0, result.offsetByCodePoints(0, 150)) + "…";
    }
}
