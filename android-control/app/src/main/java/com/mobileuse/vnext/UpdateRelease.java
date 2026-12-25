package com.mobileuse.vnext;

import static com.mobileuse.vnext.UpdateFailure.require;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.format.DateTimeParseException;

/** Bounded, validated release identity. Contains neither response bodies nor download URLs. */
final class UpdateRelease {
    final String version, tag, summary, date;
    final int versionCode, contract, catalogCount;
    final long releaseId, assetId, manifestId, bytes;
    final String sha256, manifestSha256, packageName, certificate, commit, catalogSha256;

    UpdateRelease(String version, String date, String summary, int versionCode, int contract,
            long releaseId, long assetId, long manifestId, long bytes, String sha256,
            String manifestSha256, String packageName, String certificate, String commit,
            int catalogCount, String catalogSha256) throws UpdateFailure {
        require(version.matches("[0-9]{1,9}\\.[0-9]{1,9}\\.[0-9]{1,9}")
                && date.matches("[0-9]{4}-[0-9]{2}-[0-9]{2}")
                && summary.codePointCount(0, summary.length()) <= 151
                && versionCode > 0 && contract > 0 && catalogCount > 0
                && releaseId > 0 && assetId > 0 && manifestId > 0 && assetId != manifestId
                && bytes > 0 && bytes <= UpdateDownloadLogic.MAX_APK
                && sha256.matches("[a-f0-9]{64}") && manifestSha256.matches("[a-f0-9]{64}")
                && packageName.matches("[a-zA-Z0-9_.]{1,255}") && certificate.matches("[a-f0-9]{64}")
                && commit.matches("[a-f0-9]{40}") && catalogSha256.matches("[a-f0-9]{64}"));
        try {
            LocalDate.parse(date);
        } catch (DateTimeParseException invalid) {
            throw new UpdateFailure("metadata");
        }
        this.version = version;
        this.tag = "v" + version;
        this.summary = summary;
        this.date = date;
        this.versionCode = versionCode;
        this.contract = contract;
        this.releaseId = releaseId;
        this.assetId = assetId;
        this.manifestId = manifestId;
        this.bytes = bytes;
        this.sha256 = sha256;
        this.manifestSha256 = manifestSha256;
        this.packageName = packageName;
        this.certificate = certificate;
        this.commit = commit;
        this.catalogCount = catalogCount;
        this.catalogSha256 = catalogSha256;
    }

    boolean sameTarget(UpdateRelease other) {
        return other != null && versionCode == other.versionCode && releaseId == other.releaseId
                && assetId == other.assetId && manifestId == other.manifestId && bytes == other.bytes
                && sha256.equals(other.sha256) && manifestSha256.equals(other.manifestSha256)
                && version.equals(other.version) && contract == other.contract && commit.equals(other.commit)
                && packageName.equals(other.packageName) && certificate.equals(other.certificate)
                && catalogCount == other.catalogCount && catalogSha256.equals(other.catalogSha256);
    }

    String encode() {
        return "{\"version\":\"" + version + "\",\"date\":\"" + date
                + "\",\"summary\":" + SelfDeployConfigDocument.quote(summary)
                + ",\"code\":" + versionCode + ",\"contract\":" + contract
                + ",\"release\":" + releaseId + ",\"apk\":" + assetId + ",\"manifest\":" + manifestId
                + ",\"bytes\":" + bytes + ",\"sha256\":\"" + sha256
                + "\",\"manifest_sha256\":\"" + manifestSha256 + "\",\"package\":\"" + packageName
                + "\",\"certificate\":\"" + certificate + "\",\"commit\":\"" + commit
                + "\",\"count\":" + catalogCount + ",\"catalog\":\"" + catalogSha256 + "\"}";
    }

    static UpdateRelease decode(String value) throws IOException {
        require(value != null && value.length() <= 4096);
        UpdateJson saved = UpdateJson.read(value.getBytes(StandardCharsets.UTF_8));
        return new UpdateRelease(saved.text("version"), saved.text("date"), saved.text("summary"),
                saved.integer("code"), saved.integer("contract"), saved.positive("release", Long.MAX_VALUE),
                saved.positive("apk", Long.MAX_VALUE), saved.positive("manifest", Long.MAX_VALUE),
                saved.positive("bytes", UpdateDownloadLogic.MAX_APK), saved.text("sha256"),
                saved.text("manifest_sha256"), saved.text("package"), saved.text("certificate"),
                saved.text("commit"), saved.integer("count"), saved.text("catalog"));
    }
}
