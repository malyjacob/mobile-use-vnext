package com.mobileuse.vnext;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.FileSystemException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;

/**
 * Pure JVM tests for {@link LogBundleExporter}.
 *
 * <p>Covers the fixed 5-file whitelist, SHA-256 streaming integrity,
 * {@code manifest.json} schema and optional fields, symlink/directory rejection,
 * per-file truncation, budget exhaustion, mid-read {@code read_failed} keeping
 * ZIP entries 1:1 with {@code manifest.members}, {@code open_failed}, and
 * {@link LogBundleExporter#hasAnyExportableLog(File)}.</p>
 */
public final class LogBundleExporterTest {
    private static final Instant FIXED_TIME = Instant.parse("2026-12-23T13:30:00Z");

    public static void main(String[] args) throws Exception {
        emptyAndMissingDirectory();
        whitelistAndManifestSchema();
        nonRegularDirectoryRejected();
        symlinkRejectedIfSupported();
        perFileCapTruncatesAndHashesWrittenBytes();
        budgetExhaustedSkipsRemainingFiles();
        midReadFailureStaysOneToOne();
        openFailureRecordedInSkipped();
        hasAnyExportableLogChecksSingleValidFile();
        manifestEscapesSpecialCharacters();
        System.out.println("LogBundleExporterTest passed");
    }

    private static void emptyAndMissingDirectory() throws Exception {
        Path emptyDir = Files.createTempDirectory("log-export-empty-");
        try {
            check(!LogBundleExporter.hasAnyExportableLog(null), "null dir has no logs");
            check(!LogBundleExporter.hasAnyExportableLog(emptyDir.resolve("missing").toFile()),
                    "missing dir has no logs");
            check(!LogBundleExporter.hasAnyExportableLog(emptyDir.toFile()),
                    "empty dir has no logs");

            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, emptyDir.toFile(), "0.87.0", "62", false, null, FIXED_TIME);
            check(result.members.isEmpty(), "empty export has no members");
            check(result.skipped.isEmpty(), "empty export has no skipped");

            ZipContent zip = readZip(out.toByteArray());
            check(zip.entryNames.size() == 1 && "manifest.json".equals(zip.entryNames.get(0)),
                    "empty export contains only manifest.json");
            String manifest = new String(zip.entries.get("manifest.json"), StandardCharsets.UTF_8);
            check(manifest.contains("\"logs_export_version\":1"), "version is 1");
            check(manifest.contains("\"exported_at\":\"2026-12-23T13:30:00Z\""), "UTC timestamp");
            check(manifest.contains("\"source\":\"control_app\""), "source is control_app");
            check(manifest.contains("\"release_version\":\"0.87.0\""), "release_version matches");
            check(manifest.contains("\"contract_version\":\"62\""), "contract_version matches");
            check(manifest.contains("\"live_snapshot\":false"), "live_snapshot false");
            check(!manifest.contains("service_instance_id"), "absent instance id must be omitted");
            check(!manifest.contains("source_commit"), "source_commit must be omitted");
            check(!manifest.contains("service_dropped"), "service_dropped must be omitted");
            check(manifest.contains("\"members\":[]"), "empty members array");
            check(manifest.contains("\"skipped\":[]"), "empty skipped array");
        } finally {
            deleteTree(emptyDir);
        }
    }

    private static void whitelistAndManifestSchema() throws Exception {
        Path dir = Files.createTempDirectory("log-export-whitelist-");
        try {
            byte[] svc = "{\"event\":\"a\"}\n".getBytes(StandardCharsets.UTF_8);
            byte[] svc1 = "{\"event\":\"b\"}\n".getBytes(StandardCharsets.UTF_8);
            byte[] svc2 = "{\"event\":\"c\"}\n".getBytes(StandardCharsets.UTF_8);
            byte[] mcp = "{\"event\":\"d\"}\n".getBytes(StandardCharsets.UTF_8);
            byte[] mcp1 = "{\"event\":\"e\"}\n".getBytes(StandardCharsets.UTF_8);
            Files.write(dir.resolve("service.log"), svc);
            Files.write(dir.resolve("service.log.1"), svc1);
            Files.write(dir.resolve("service.log.2"), svc2);
            Files.write(dir.resolve("mcp.log"), mcp);
            Files.write(dir.resolve("mcp.log.1"), mcp1);
            // Non-whitelisted files MUST be excluded.
            Files.write(dir.resolve("supervisor.log"), "secret".getBytes(StandardCharsets.UTF_8));
            Files.write(dir.resolve("diagnostics.log"), "secret".getBytes(StandardCharsets.UTF_8));
            Files.write(dir.resolve("service.log.3"), "old".getBytes(StandardCharsets.UTF_8));
            Files.write(dir.resolve("mcp.log.2"), "old".getBytes(StandardCharsets.UTF_8));
            Files.write(dir.resolve("config.json"), "{}".getBytes(StandardCharsets.UTF_8));

            check(LogBundleExporter.hasAnyExportableLog(dir.toFile()), "dir has exportable logs");

            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, dir.toFile(), "0.87.0", "62", true, "  inst-123  ", FIXED_TIME);
            check(result.members.size() == 5, "all 5 whitelisted files exported");
            check(result.skipped.isEmpty(), "no skipped files");

            ZipContent zip = readZip(out.toByteArray());
            List<String> expectedOrder = Arrays.asList(
                    "logs/service.log",
                    "logs/service.log.1",
                    "logs/service.log.2",
                    "logs/mcp.log",
                    "logs/mcp.log.1",
                    "manifest.json");
            check(expectedOrder.equals(zip.entryNames), "exact entry order with manifest.json last");

            check(Arrays.equals(svc, zip.entries.get("logs/service.log")), "service.log bytes match");
            check(Arrays.equals(mcp1, zip.entries.get("logs/mcp.log.1")), "mcp.log.1 bytes match");
            for (LogBundleExporter.Member member : result.members) {
                byte[] actual = zip.entries.get(member.name);
                check(actual != null, "member exists in zip: " + member.name);
                check(member.size == actual.length, "member size matches: " + member.name);
                check(sha256Hex(actual).equals(member.sha256), "member sha256 matches: " + member.name);
                check(!member.truncated, "small file not truncated: " + member.name);
            }

            String manifest = new String(zip.entries.get("manifest.json"), StandardCharsets.UTF_8);
            check(manifest.contains("\"live_snapshot\":true"), "live_snapshot true");
            check(manifest.contains("\"service_instance_id\":\"inst-123\""), "trimmed instance id included");
            check(!manifest.contains("source_commit"), "source_commit omitted");
            check(!manifest.contains("service_dropped"), "service_dropped omitted");
            check(!manifest.contains("supervisor.log"), "supervisor.log excluded");
            check(!manifest.contains("config.json"), "config.json excluded");
        } finally {
            deleteTree(dir);
        }
    }

    private static void nonRegularDirectoryRejected() throws Exception {
        Path dir = Files.createTempDirectory("log-export-notreg-");
        try {
            Files.createDirectory(dir.resolve("service.log"));
            check(!LogBundleExporter.hasAnyExportableLog(dir.toFile()),
                    "directory named service.log is not exportable");

            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, dir.toFile(), "0.87.0", "62", false, "   ", FIXED_TIME);
            check(result.members.isEmpty(), "directory not added to members");
            check(result.skipped.size() == 1, "directory recorded in skipped");
            check("service.log".equals(result.skipped.get(0).name), "skipped name is bare filename");
            check("not_regular".equals(result.skipped.get(0).reason), "skipped reason is not_regular");

            ZipContent zip = readZip(out.toByteArray());
            check(zip.entryNames.size() == 1 && "manifest.json".equals(zip.entryNames.get(0)),
                    "only manifest.json present");
            String manifest = new String(zip.entries.get("manifest.json"), StandardCharsets.UTF_8);
            check(!manifest.contains("service_instance_id"), "whitespace instance id omitted");
            check(manifest.contains("\"skipped\":[{\"name\":\"service.log\",\"reason\":\"not_regular\"}]"),
                    "skipped entry serialized accurately");
        } finally {
            deleteTree(dir);
        }
    }

    private static void symlinkRejectedIfSupported() throws Exception {
        Path dir = Files.createTempDirectory("log-export-symlink-");
        Path outside = Files.createTempFile("log-export-target-", ".txt");
        try {
            Files.write(outside, "outside-secret".getBytes(StandardCharsets.UTF_8));
            Path link = dir.resolve("service.log");
            try {
                Files.createSymbolicLink(link, outside);
            } catch (UnsupportedOperationException | FileSystemException | SecurityException unsupported) {
                System.out.println("LogBundleExporterTest: skipping symlink check (OS denied symlink creation)");
                return;
            }
            check(!LogBundleExporter.hasAnyExportableLog(dir.toFile()),
                    "symlink is not exportable");

            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, dir.toFile(), "0.87.0", "62", false, null, FIXED_TIME);
            check(result.members.isEmpty(), "symlink not exported");
            check(result.skipped.size() == 1, "symlink recorded in skipped");
            check("service.log".equals(result.skipped.get(0).name), "skipped name matches");
            check("symlink".equals(result.skipped.get(0).reason), "skipped reason is symlink");
            ZipContent zip = readZip(out.toByteArray());
            check(!zip.entries.containsKey("logs/service.log"), "symlink entry absent from zip");
        } finally {
            deleteTree(dir);
            Files.deleteIfExists(outside);
        }
    }

    private static void perFileCapTruncatesAndHashesWrittenBytes() throws Exception {
        Path dir = Files.createTempDirectory("log-export-cap-");
        try {
            int cap = (int) LogBundleExporter.MCP_READ_CAP_BYTES;
            byte[] oversized = new byte[cap + 17];
            Arrays.fill(oversized, (byte) 'x');
            oversized[cap - 1] = (byte) 'Z';
            oversized[cap] = (byte) 'Q';
            Files.write(dir.resolve("mcp.log"), oversized);

            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, dir.toFile(), "0.87.0", "62", true, null, FIXED_TIME);
            check(result.members.size() == 1, "one truncated member exported");
            check(result.skipped.isEmpty(), "truncation alone is not skipped");

            LogBundleExporter.Member member = result.members.get(0);
            check("logs/mcp.log".equals(member.name), "member name");
            check(member.size == cap, "size capped at 1 MiB + 256 KiB");
            check(member.truncated, "truncated flag set when extra byte exists");

            ZipContent zip = readZip(out.toByteArray());
            byte[] written = zip.entries.get("logs/mcp.log");
            check(written.length == cap, "zip entry length matches cap");
            check(written[cap - 1] == (byte) 'Z', "last written byte matches cap boundary");
            check(sha256Hex(written).equals(member.sha256), "sha256 hashes written bytes only");
        } finally {
            deleteTree(dir);
        }
    }

    private static void budgetExhaustedSkipsRemainingFiles() throws Exception {
        Path dir = Files.createTempDirectory("log-export-budget-");
        try {
            Files.write(dir.resolve("service.log"), "1234567890".getBytes(StandardCharsets.UTF_8));
            Files.write(dir.resolve("mcp.log"), "abcdef".getBytes(StandardCharsets.UTF_8));

            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, dir.toFile(), "0.87.0", "62", true, null, FIXED_TIME,
                    6L,
                    path -> Files.newInputStream(path, java.nio.file.LinkOption.NOFOLLOW_LINKS));
            check(result.members.size() == 1, "first file consumes budget");
            check(result.members.get(0).size == 6L && result.members.get(0).truncated,
                    "first file truncated at total budget");
            check(result.skipped.size() == 1, "second file skipped");
            check("mcp.log".equals(result.skipped.get(0).name), "skipped mcp.log");
            check("budget_exhausted".equals(result.skipped.get(0).reason), "budget_exhausted reason");
        } finally {
            deleteTree(dir);
        }
    }

    private static void midReadFailureStaysOneToOne() throws Exception {
        Path dir = Files.createTempDirectory("log-export-readfail-");
        try {
            Files.write(dir.resolve("service.log"), "placeholder".getBytes(StandardCharsets.UTF_8));
            final byte[] prefix = "partial-log-line\n".getBytes(StandardCharsets.UTF_8);

            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, dir.toFile(), "0.87.0", "62", true, null, FIXED_TIME,
                    LogBundleExporter.TOTAL_MAX_BYTES,
                    path -> new InputStream() {
                        private int sent;

                        @Override
                        public int read() throws IOException {
                            throw new IOException("disk read error");
                        }

                        @Override
                        public int read(byte[] b, int off, int len) throws IOException {
                            if (sent == 0) {
                                int n = Math.min(len, prefix.length);
                                System.arraycopy(prefix, 0, b, off, n);
                                sent += n;
                                return n;
                            }
                            throw new IOException("disk read error");
                        }
                    });
            check(result.members.size() == 1, "member recorded for created zip entry");
            check(result.skipped.size() == 1, "skipped recorded for read_failed");
            LogBundleExporter.Member member = result.members.get(0);
            check("logs/service.log".equals(member.name), "member name");
            check(member.size == prefix.length, "member size matches partial bytes");
            check(member.truncated, "member marked truncated");
            check(sha256Hex(prefix).equals(member.sha256), "member sha256 matches partial bytes");
            check("service.log".equals(result.skipped.get(0).name), "skipped bare name");
            check("read_failed".equals(result.skipped.get(0).reason), "skipped reason read_failed");

            ZipContent zip = readZip(out.toByteArray());
            check(zip.entryNames.equals(Arrays.asList("logs/service.log", "manifest.json")),
                    "zip entries stay 1:1 with manifest.members");
            check(Arrays.equals(prefix, zip.entries.get("logs/service.log")),
                    "zip entry contains exact partial bytes");
        } finally {
            deleteTree(dir);
        }
    }

    private static void openFailureRecordedInSkipped() throws Exception {
        Path dir = Files.createTempDirectory("log-export-openfail-");
        try {
            Files.write(dir.resolve("service.log"), "ok".getBytes(StandardCharsets.UTF_8));
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            LogBundleExporter.Result result = LogBundleExporter.exportZip(
                    out, dir.toFile(), "0.87.0", "62", false, null, FIXED_TIME,
                    LogBundleExporter.TOTAL_MAX_BYTES,
                    path -> {
                        throw new IOException("permission denied");
                    });
            check(result.members.isEmpty(), "open failure creates no zip entry");
            check(result.skipped.size() == 1, "open failure recorded in skipped");
            check("service.log".equals(result.skipped.get(0).name), "skipped name");
            check("open_failed".equals(result.skipped.get(0).reason), "skipped reason open_failed");
        } finally {
            deleteTree(dir);
        }
    }

    private static void hasAnyExportableLogChecksSingleValidFile() throws Exception {
        Path dir = Files.createTempDirectory("log-export-single-");
        try {
            Files.write(dir.resolve("supervisor.log"), "ignored".getBytes(StandardCharsets.UTF_8));
            check(!LogBundleExporter.hasAnyExportableLog(dir.toFile()),
                    "non-whitelisted file does not count");
            Files.write(dir.resolve("mcp.log.1"), "ok".getBytes(StandardCharsets.UTF_8));
            check(LogBundleExporter.hasAnyExportableLog(dir.toFile()),
                    "single whitelisted mcp.log.1 counts");
        } finally {
            deleteTree(dir);
        }
    }

    private static void manifestEscapesSpecialCharacters() {
        List<LogBundleExporter.Member> members = new ArrayList<LogBundleExporter.Member>();
        List<LogBundleExporter.Skipped> skipped = new ArrayList<LogBundleExporter.Skipped>();
        String json = LogBundleExporter.renderManifestJson(
                FIXED_TIME, "0.87\"0", "62\\x", true, "id\nline", members, skipped);
        check(json.contains("\"release_version\":\"0.87\\\"0\""), "quotes escaped");
        check(json.contains("\"contract_version\":\"62\\\\x\""), "backslashes escaped");
        check(json.contains("\"service_instance_id\":\"id\\nline\""), "newline escaped");
    }

    private static ZipContent readZip(byte[] bytes) throws IOException {
        ZipContent content = new ZipContent();
        try (ZipInputStream zip = new ZipInputStream(new ByteArrayInputStream(bytes))) {
            ZipEntry entry;
            byte[] buf = new byte[8192];
            while ((entry = zip.getNextEntry()) != null) {
                ByteArrayOutputStream bos = new ByteArrayOutputStream();
                int n;
                while ((n = zip.read(buf)) >= 0) {
                    bos.write(buf, 0, n);
                }
                content.entryNames.add(entry.getName());
                content.entries.put(entry.getName(), bos.toByteArray());
                zip.closeEntry();
            }
        }
        return content;
    }

    private static String sha256Hex(byte[] data) throws Exception {
        byte[] digest = MessageDigest.getInstance("SHA-256").digest(data);
        StringBuilder out = new StringBuilder(digest.length * 2);
        for (byte b : digest) {
            out.append(String.format("%02x", b & 0xFF));
        }
        return out.toString();
    }

    private static void deleteTree(Path root) throws IOException {
        if (root == null || !Files.exists(root)) {
            return;
        }
        File[] children = root.toFile().listFiles();
        if (children != null) {
            for (File child : children) {
                if (child.isDirectory() && !Files.isSymbolicLink(child.toPath())) {
                    deleteTree(child.toPath());
                } else {
                    Files.deleteIfExists(child.toPath());
                }
            }
        }
        Files.deleteIfExists(root);
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }

    private static final class ZipContent {
        final List<String> entryNames = new ArrayList<String>();
        final Map<String, byte[]> entries = new LinkedHashMap<String, byte[]>();
    }
}
