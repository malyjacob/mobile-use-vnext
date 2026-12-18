package com.mobileuse.vnext;

import android.content.Context;
import android.content.res.AssetManager;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * The build-produced {@code assets/self-deploy/manifest.json}, verified against
 * the generated version constants and a fixed artifact name set.
 *
 * <p>The manifest is part of the signed APK, so it is trusted for identity, but
 * every extracted artifact is independently checked by exact byte count and
 * SHA-256 before it is used. No path from the manifest is followed: artifact
 * names are restricted to the four fixed basenames and the APK asset location
 * is fixed by this class.</p>
 */
final class SelfDeployManifest {
    static final String ASSET = "self-deploy/manifest.json";
    static final String NATIVE_SERVICE = "libdevice_service.so";
    static final String NATIVE_MCP = "libdevice_mcp.so";
    static final String U2_JAR = "u2.jar";
    static final String APPLIST_DEX = "applist.dex";
    static final String ABI = "arm64-v8a";
    private static final int MAX_MANIFEST_BYTES = 64 * 1024;

    final boolean maintenanceEvidence;
    final String releaseVersion;
    final int contractVersion;
    final int androidVersionCode;
    final String abi;
    final int toolCatalogCount;
    final String toolCatalogSha256;
    final List<Artifact> artifacts;

    private SelfDeployManifest(String releaseVersion, int contractVersion, int androidVersionCode,
            String abi, int toolCatalogCount, String toolCatalogSha256, List<Artifact> artifacts, boolean maintenanceEvidence) {
        this.maintenanceEvidence = maintenanceEvidence;
        this.releaseVersion = releaseVersion;
        this.contractVersion = contractVersion;
        this.androidVersionCode = androidVersionCode;
        this.abi = abi;
        this.toolCatalogCount = toolCatalogCount;
        this.toolCatalogSha256 = toolCatalogSha256;
        this.artifacts = Collections.unmodifiableList(artifacts);
    }

    static SelfDeployManifest load(Context context) throws ConfigException {
        byte[] bytes = readAsset(context.getAssets(), ASSET);
        JSONObject root;
        try {
            root = new JSONObject(new String(bytes, "UTF-8"));
        } catch (Throwable invalid) {
            throw new ConfigException("manifest_invalid", "内嵌自部署清单不是合法 JSON。");
        }
        try {
            Object maintenance = root.get("maintenance_evidence");
            if (!(maintenance instanceof Boolean)) {
                throw new ConfigException("manifest_invalid", "维护构建标志无效。");
            }
            String releaseVersion = requireString(root, "release_version");
            int contractVersion = requireInt(root, "contract_version");
            int androidVersionCode = requireInt(root, "android_version_code");
            String abi = requireString(root, "abi");
            if (!GeneratedVersion.RELEASE_VERSION.equals(releaseVersion)
                    || contractVersion != Integer.parseInt(GeneratedVersion.CONTRACT_VERSION)
                    || androidVersionCode != GeneratedVersion.ANDROID_VERSION_CODE
                    || !ABI.equals(abi)) {
                throw new ConfigException("manifest_version", "内嵌自部署清单与当前版本不一致。");
            }
            JSONObject toolCatalog = root.getJSONObject("tool_catalog");
            int count = requireInt(toolCatalog, "count");
            String sha256 = requireString(toolCatalog, "sha256");
            if (count != GeneratedToolCatalog.COUNT || !GeneratedToolCatalog.SHA256.equals(sha256)) {
                throw new ConfigException("manifest_catalog", "内嵌工具目录摘要与当前构建不一致。");
            }
            JSONArray array = root.getJSONArray("artifacts");
            if (array.length() != 4) {
                throw new ConfigException("manifest_artifacts", "内嵌自部署清单必须恰好包含四项制品。");
            }
            ArrayList<Artifact> artifacts = new ArrayList<Artifact>(4);
            for (int i = 0; i < array.length(); i++) {
                JSONObject item = array.getJSONObject(i);
                String name = requireString(item, "name");
                long length = requireLong(item, "bytes");
                String hash = requireString(item, "sha256");
                if (!isKnownName(name) || length <= 0 || !SelfDeployTokens.isLowerHex64(hash)) {
                    throw new ConfigException("manifest_artifact_invalid", "内嵌自部署制品条目无效。");
                }
                artifacts.add(new Artifact(name, length, hash));
            }
            requireExactlyOnce(artifacts, NATIVE_SERVICE);
            requireExactlyOnce(artifacts, NATIVE_MCP);
            requireExactlyOnce(artifacts, U2_JAR);
            requireExactlyOnce(artifacts, APPLIST_DEX);
            return new SelfDeployManifest(releaseVersion, contractVersion, androidVersionCode, abi,
                    count, sha256, artifacts, (Boolean) maintenance);
        } catch (ConfigException error) {
            throw error;
        } catch (Throwable invalid) {
            throw new ConfigException("manifest_invalid", "内嵌自部署清单字段无效。");
        }
    }

    Artifact find(String name) {
        for (Artifact artifact : artifacts) {
            if (artifact.name.equals(name)) {
                return artifact;
            }
        }
        return null;
    }

    /** Verifies both packaged native executables against the signed manifest. */
    void verifyNativeLibraries(File nativeLibraryDirectory) throws ConfigException {
        verifyFile(new File(nativeLibraryDirectory, NATIVE_SERVICE), find(NATIVE_SERVICE));
        verifyFile(new File(nativeLibraryDirectory, NATIVE_MCP), find(NATIVE_MCP));
    }

    static void verifyFile(File file, Artifact artifact) throws ConfigException {
        if (artifact == null || !file.isFile()) {
            throw new ConfigException("artifact_missing", "自部署制品缺失。");
        }
        if (file.length() != artifact.bytes) {
            throw new ConfigException("artifact_size", "自部署制品字节数不匹配。");
        }
        try {
            if (!artifact.sha256.equals(sha256(file))) {
                throw new ConfigException("artifact_hash", "自部署制品摘要不匹配。");
            }
        } catch (IOException error) {
            throw new ConfigException("artifact_read", "无法读取自部署制品。");
        }
    }

    static String sha256(File file) throws IOException {
        FileInputStream input = null;
        try {
            input = new FileInputStream(file);
            MessageDigest digest = MessageDigest.getInstance("SHA-256");
            byte[] buffer = new byte[64 * 1024];
            while (true) {
                int read = input.read(buffer);
                if (read < 0) {
                    break;
                }
                digest.update(buffer, 0, read);
            }
            return hex(digest.digest());
        } catch (java.security.NoSuchAlgorithmException unavailable) {
            throw new IOException("sha256");
        } finally {
            closeQuietly(input);
        }
    }

    static byte[] readAsset(AssetManager assets, String name) throws ConfigException {
        InputStream input = null;
        try {
            input = assets.open(name, AssetManager.ACCESS_STREAMING);
            ByteArrayOutputStream output = new ByteArrayOutputStream();
            byte[] buffer = new byte[16 * 1024];
            int total = 0;
            while (true) {
                int read = input.read(buffer);
                if (read < 0) {
                    break;
                }
                total += read;
                if (total > MAX_MANIFEST_BYTES) {
                    throw new ConfigException("manifest_size", "内嵌自部署清单过大。");
                }
                output.write(buffer, 0, read);
            }
            return output.toByteArray();
        } catch (IOException error) {
            throw new ConfigException("manifest_read", "无法读取内嵌自部署清单。");
        } finally {
            closeQuietly(input);
        }
    }

    private static void requireExactlyOnce(List<Artifact> artifacts, String name)
            throws ConfigException {
        int count = 0;
        for (Artifact artifact : artifacts) {
            if (artifact.name.equals(name)) {
                count++;
            }
        }
        if (count != 1) {
            throw new ConfigException("manifest_artifact_duplicate", "内嵌自部署制品条目不唯一。");
        }
    }

    private static boolean isKnownName(String name) {
        return NATIVE_SERVICE.equals(name) || NATIVE_MCP.equals(name)
                || U2_JAR.equals(name) || APPLIST_DEX.equals(name);
    }

    private static String requireString(JSONObject object, String name) throws ConfigException {
        Object value = object.opt(name);
        if (!(value instanceof String) || ((String) value).isEmpty()) {
            throw new ConfigException("manifest_field", "内嵌自部署清单字段缺失。");
        }
        return (String) value;
    }

    private static int requireInt(JSONObject object, String name) throws ConfigException {
        Object value = object.opt(name);
        if (!(value instanceof Number)) {
            throw new ConfigException("manifest_field", "内嵌自部署清单字段缺失。");
        }
        Number number = (Number) value;
        double raw = number.doubleValue();
        int integer = number.intValue();
        if (raw != (double) integer) {
            throw new ConfigException("manifest_field", "内嵌自部署清单字段必须是整数。");
        }
        return integer;
    }

    private static long requireLong(JSONObject object, String name) throws ConfigException {
        Object value = object.opt(name);
        if (!(value instanceof Number)) {
            throw new ConfigException("manifest_field", "内嵌自部署清单字段缺失。");
        }
        Number number = (Number) value;
        double raw = number.doubleValue();
        long integer = number.longValue();
        if (raw != (double) integer) {
            throw new ConfigException("manifest_field", "内嵌自部署清单字段必须是整数。");
        }
        return integer;
    }

    private static String hex(byte[] bytes) {
        char[] digits = "0123456789abcdef".toCharArray();
        char[] out = new char[bytes.length * 2];
        for (int i = 0; i < bytes.length; i++) {
            int value = bytes[i] & 0xff;
            out[i * 2] = digits[value >>> 4];
            out[i * 2 + 1] = digits[value & 0x0f];
        }
        return new String(out);
    }

    private static void closeQuietly(java.io.Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (Throwable ignored) {
            // Best effort.
        }
    }

    static final class Artifact {
        final String name;
        final long bytes;
        final String sha256;

        Artifact(String name, long bytes, String sha256) {
            this.name = name;
            this.bytes = bytes;
            this.sha256 = sha256;
        }
    }

    static final class ConfigException extends Exception {
        final String code;

        ConfigException(String code, String message) {
            super(message);
            this.code = code;
        }
    }
}
