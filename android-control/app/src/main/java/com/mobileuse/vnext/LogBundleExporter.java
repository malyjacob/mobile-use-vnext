package com.mobileuse.vnext;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.InvalidPathException;
import java.nio.file.LinkOption;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.zip.Deflater;
import java.util.zip.ZipEntry;
import java.util.zip.ZipOutputStream;

/**
 * Pure-Java streaming ZIP exporter for the fixed Go whitelisted log files.
 *
 * <p>Kept free of Android and {@code org.json} so the host JVM test suite can
 * verify the exact production behavior. Only the five fixed filenames are
 * inspected, symlinks and non-regular files are rejected without following
 * links, each member is hashed while streaming into Deflate ZIP entries, and
 * {@code manifest.json} is written as the final entry.</p>
 */
final class LogBundleExporter {
    static final int LOGS_EXPORT_VERSION = 1;
    static final String SOURCE_CONTROL_APP = "control_app";

    static final long SERVICE_MAX_FILE_BYTES = 2L * 1024L * 1024L;
    static final long MCP_MAX_FILE_BYTES = 1L * 1024L * 1024L;
    static final long EXPORT_FILE_GRACE_BYTES = 256L * 1024L;
    static final long SERVICE_READ_CAP_BYTES = SERVICE_MAX_FILE_BYTES + EXPORT_FILE_GRACE_BYTES;
    static final long MCP_READ_CAP_BYTES = MCP_MAX_FILE_BYTES + EXPORT_FILE_GRACE_BYTES;
    static final long TOTAL_MAX_BYTES = 10L * 1024L * 1024L;

    static final String REASON_SYMLINK = "symlink";
    static final String REASON_NOT_REGULAR = "not_regular";
    static final String REASON_OPEN_FAILED = "open_failed";
    static final String REASON_READ_FAILED = "read_failed";
    static final String REASON_BUDGET_EXHAUSTED = "budget_exhausted";

    private static final int COPY_BUFFER_BYTES = 32 * 1024;
    private static final char[] HEX = "0123456789abcdef".toCharArray();

    private static final FileSpec[] WHITELIST = {
            new FileSpec("service.log", SERVICE_READ_CAP_BYTES),
            new FileSpec("service.log.1", SERVICE_READ_CAP_BYTES),
            new FileSpec("service.log.2", SERVICE_READ_CAP_BYTES),
            new FileSpec("mcp.log", MCP_READ_CAP_BYTES),
            new FileSpec("mcp.log.1", MCP_READ_CAP_BYTES),
    };

    private LogBundleExporter() {
    }

    static final class FileSpec {
        final String name;
        final long readCapBytes;

        FileSpec(String name, long readCapBytes) {
            this.name = name;
            this.readCapBytes = readCapBytes;
        }
    }

    static final class Member {
        final String name;
        final long size;
        final String sha256;
        final boolean truncated;

        Member(String name, long size, String sha256, boolean truncated) {
            this.name = name;
            this.size = size;
            this.sha256 = sha256;
            this.truncated = truncated;
        }
    }

    static final class Skipped {
        final String name;
        final String reason;

        Skipped(String name, String reason) {
            this.name = name;
            this.reason = reason;
        }
    }

    static final class Result {
        final List<Member> members;
        final List<Skipped> skipped;
        final long totalBytes;

        Result(List<Member> members, List<Skipped> skipped, long totalBytes) {
            this.members = Collections.unmodifiableList(members);
            this.skipped = Collections.unmodifiableList(skipped);
            this.totalBytes = totalBytes;
        }
    }

    /** Returns true when at least one whitelisted regular (non-symlink) log file exists. */
    static boolean hasAnyExportableLog(File logDir) {
        if (logDir == null) {
            return false;
        }
        Path base;
        try {
            base = logDir.toPath();
        } catch (InvalidPathException | SecurityException invalid) {
            return false;
        }
        for (FileSpec spec : WHITELIST) {
            try {
                Path path = base.resolve(spec.name);
                if (!Files.isSymbolicLink(path) && Files.isRegularFile(path, LinkOption.NOFOLLOW_LINKS)) {
                    return true;
                }
            } catch (InvalidPathException | SecurityException ignored) {
                // Treat inaccessible entries as not exportable during pre-flight check.
            }
        }
        return false;
    }

    /** Streams whitelisted logs and a trailing {@code manifest.json} into {@code out}. */
    static Result exportZip(
            OutputStream out,
            File logDir,
            String releaseVersion,
            String contractVersion,
            boolean liveSnapshot,
            String serviceInstanceId) throws IOException {
        return exportZip(out, logDir, releaseVersion, contractVersion, liveSnapshot,
                serviceInstanceId, Instant.now());
    }

    interface FileOpener {
        InputStream open(Path path) throws IOException;
    }

    private static final FileOpener DEFAULT_OPENER = new FileOpener() {
        @Override
        public InputStream open(Path path) throws IOException {
            return Files.newInputStream(path, LinkOption.NOFOLLOW_LINKS);
        }
    };

    /** Deterministic overload accepting {@code exportedAt} for host JVM tests. */
    static Result exportZip(
            OutputStream out,
            File logDir,
            String releaseVersion,
            String contractVersion,
            boolean liveSnapshot,
            String serviceInstanceId,
            Instant exportedAt) throws IOException {
        return exportZip(out, logDir, releaseVersion, contractVersion, liveSnapshot,
                serviceInstanceId, exportedAt, TOTAL_MAX_BYTES, DEFAULT_OPENER);
    }

    /** Testable internal core allowing deterministic read-failure and budget checks. */
    static Result exportZip(
            OutputStream out,
            File logDir,
            String releaseVersion,
            String contractVersion,
            boolean liveSnapshot,
            String serviceInstanceId,
            Instant exportedAt,
            long totalMaxBytes,
            FileOpener opener) throws IOException {
        if (out == null) {
            throw new IllegalArgumentException("output stream required");
        }
        Instant timestamp = exportedAt == null ? Instant.now() : exportedAt;
        List<Member> members = new ArrayList<Member>();
        List<Skipped> skipped = new ArrayList<Skipped>();
        long totalBytes = 0L;
        Path base = logDir == null ? null : logDir.toPath();
        byte[] buffer = new byte[COPY_BUFFER_BYTES];

        try (ZipOutputStream zip = new ZipOutputStream(out)) {
            zip.setLevel(Deflater.DEFAULT_COMPRESSION);

            if (base != null) {
                for (FileSpec spec : WHITELIST) {
                    Path path = base.resolve(spec.name);
                    if (Files.isSymbolicLink(path)) {
                        skipped.add(new Skipped(spec.name, REASON_SYMLINK));
                        continue;
                    }
                    if (!Files.exists(path, LinkOption.NOFOLLOW_LINKS)) {
                        continue;
                    }
                    if (!Files.isRegularFile(path, LinkOption.NOFOLLOW_LINKS)) {
                        skipped.add(new Skipped(spec.name, REASON_NOT_REGULAR));
                        continue;
                    }
                    if (totalBytes >= totalMaxBytes) {
                        skipped.add(new Skipped(spec.name, REASON_BUDGET_EXHAUSTED));
                        continue;
                    }

                    InputStream input;
                    try {
                        input = opener.open(path);
                    } catch (IOException | SecurityException openFailure) {
                        String reason = Files.isSymbolicLink(path) ? REASON_SYMLINK : REASON_OPEN_FAILED;
                        skipped.add(new Skipped(spec.name, reason));
                        continue;
                    }

                    long readCap = Math.min(spec.readCapBytes, totalMaxBytes - totalBytes);
                    String entryName = "logs/" + spec.name;
                    long written = 0L;
                    boolean truncated = false;
                    boolean readFailed = false;
                    MessageDigest digest = sha256();

                    try {
                        ZipEntry entry = new ZipEntry(entryName);
                        entry.setTime(timestamp.toEpochMilli());
                        zip.putNextEntry(entry);

                        while (written < readCap) {
                            int maxRead = (int) Math.min(buffer.length, readCap - written);
                            int read;
                            try {
                                read = input.read(buffer, 0, maxRead);
                            } catch (IOException sourceFailure) {
                                readFailed = true;
                                truncated = true;
                                break;
                            }
                            if (read < 0) {
                                break;
                            }
                            if (read > 0) {
                                zip.write(buffer, 0, read);
                                digest.update(buffer, 0, read);
                                written += read;
                            }
                        }

                        if (!readFailed && written == readCap) {
                            try {
                                if (input.read() >= 0) {
                                    truncated = true;
                                }
                            } catch (IOException probeFailure) {
                                readFailed = true;
                                truncated = true;
                            }
                        }

                        zip.closeEntry();
                    } finally {
                        closeQuietly(input);
                    }

                    totalBytes += written;
                    members.add(new Member(entryName, written, toHex(digest.digest()), truncated));
                    if (readFailed) {
                        skipped.add(new Skipped(spec.name, REASON_READ_FAILED));
                    }
                }
            }

            byte[] manifestBytes = renderManifestJson(
                    timestamp,
                    releaseVersion,
                    contractVersion,
                    liveSnapshot,
                    serviceInstanceId,
                    members,
                    skipped).getBytes(StandardCharsets.UTF_8);
            ZipEntry manifestEntry = new ZipEntry("manifest.json");
            manifestEntry.setTime(timestamp.toEpochMilli());
            zip.putNextEntry(manifestEntry);
            zip.write(manifestBytes);
            zip.closeEntry();
            zip.finish();
        }

        return new Result(members, skipped, totalBytes);
    }

    static String renderManifestJson(
            Instant exportedAt,
            String releaseVersion,
            String contractVersion,
            boolean liveSnapshot,
            String serviceInstanceId,
            List<Member> members,
            List<Skipped> skipped) {
        StringBuilder out = new StringBuilder(512);
        out.append("{\"logs_export_version\":").append(LOGS_EXPORT_VERSION)
                .append(",\"exported_at\":").append(SelfDeployConfigDocument.quote(exportedAt.toString()))
                .append(",\"source\":").append(SelfDeployConfigDocument.quote(SOURCE_CONTROL_APP))
                .append(",\"release_version\":").append(SelfDeployConfigDocument.quote(nonNull(releaseVersion)))
                .append(",\"contract_version\":").append(SelfDeployConfigDocument.quote(nonNull(contractVersion)))
                .append(",\"live_snapshot\":").append(liveSnapshot);
        if (serviceInstanceId != null) {
            String trimmed = serviceInstanceId.trim();
            if (!trimmed.isEmpty()) {
                out.append(",\"service_instance_id\":").append(SelfDeployConfigDocument.quote(trimmed));
            }
        }
        out.append(",\"members\":[");
        for (int i = 0; i < members.size(); i++) {
            if (i > 0) {
                out.append(',');
            }
            Member member = members.get(i);
            out.append("{\"name\":").append(SelfDeployConfigDocument.quote(member.name))
                    .append(",\"size\":").append(member.size)
                    .append(",\"sha256\":").append(SelfDeployConfigDocument.quote(member.sha256))
                    .append(",\"truncated\":").append(member.truncated)
                    .append('}');
        }
        out.append("],\"skipped\":[");
        for (int i = 0; i < skipped.size(); i++) {
            if (i > 0) {
                out.append(',');
            }
            Skipped item = skipped.get(i);
            out.append("{\"name\":").append(SelfDeployConfigDocument.quote(item.name))
                    .append(",\"reason\":").append(SelfDeployConfigDocument.quote(item.reason))
                    .append('}');
        }
        out.append("]}");
        return out.toString();
    }

    private static String nonNull(String value) {
        return value == null ? "" : value;
    }

    private static MessageDigest sha256() {
        try {
            return MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException impossible) {
            throw new IllegalStateException("SHA-256 unavailable", impossible);
        }
    }

    private static String toHex(byte[] bytes) {
        char[] out = new char[bytes.length * 2];
        for (int i = 0; i < bytes.length; i++) {
            int value = bytes[i] & 0xFF;
            out[i * 2] = HEX[value >>> 4];
            out[i * 2 + 1] = HEX[value & 0x0F];
        }
        return new String(out);
    }

    private static void closeQuietly(InputStream input) {
        if (input == null) {
            return;
        }
        try {
            input.close();
        } catch (IOException ignored) {
            // Read-only stream close failure does not alter written ZIP bytes.
        }
    }
}
