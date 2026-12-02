package com.mobileuse.vnext;

import android.content.Context;
import android.content.res.AssetManager;
import android.system.ErrnoException;
import android.system.Os;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.security.MessageDigest;

/**
 * Releases and verifies the two APK assets consumed by the Go service.
 *
 * <p>{@code assets/shizuku/u2.jar} and {@code assets/shizuku/applist.dex} are
 * copied to {@code files/self-deploy/artifacts/} only when the existing file
 * does not already match the signed manifest. Every replacement is written to
 * a private temp file, hashed while streaming, fsynced, then renamed. The
 * manifest's own {@code name} field is never used as a destination path.</p>
 */
final class SelfDeployArtifacts {
    private static final long MAX_U2_BYTES = 16L * 1024L * 1024L;
    private static final long MAX_APPLIST_BYTES = 4L * 1024L * 1024L;

    private SelfDeployArtifacts() {
    }

    static void ensure(Context context, SelfDeployManifest manifest, SelfDeployConfig config)
            throws SelfDeployManifest.ConfigException {
        ensureDirectory(config.artifactsDirectory);
        extract(context, manifest.find(SelfDeployManifest.U2_JAR), "shizuku/u2.jar",
                new File(config.artifactsDirectory, SelfDeployManifest.U2_JAR), MAX_U2_BYTES);
        extract(context, manifest.find(SelfDeployManifest.APPLIST_DEX), "shizuku/applist.dex",
                new File(config.artifactsDirectory, SelfDeployManifest.APPLIST_DEX),
                MAX_APPLIST_BYTES);
    }

    private static void extract(Context context, SelfDeployManifest.Artifact artifact,
            String assetName, File target, long maxBytes)
            throws SelfDeployManifest.ConfigException {
        if (artifact == null) {
            throw new SelfDeployManifest.ConfigException("artifact_manifest",
                    "内嵌清单缺少自部署制品。");
        }
        try {
            if (target.isFile() && target.length() == artifact.bytes
                    && artifact.sha256.equals(SelfDeployManifest.sha256(target))) {
                Os.chmod(target.getAbsolutePath(), 0600);
                return;
            }
        } catch (IOException ignored) {
            // A mismatching existing file is replaced below; a read failure is not proof of validity.
        } catch (ErrnoException ignored) {
            // Same as above.
        }
        File temporary = new File(target.getParentFile(), target.getName() + ".tmp");
        InputStream input = null;
        FileOutputStream output = null;
        try {
            deleteQuietly(temporary);
            input = context.getAssets().open(assetName, AssetManager.ACCESS_STREAMING);
            output = new FileOutputStream(temporary, false);
            MessageDigest digest = MessageDigest.getInstance("SHA-256");
            byte[] buffer = new byte[64 * 1024];
            long total = 0L;
            while (true) {
                int read = input.read(buffer);
                if (read < 0) {
                    break;
                }
                total += read;
                if (total > maxBytes || total > artifact.bytes) {
                    throw new SelfDeployManifest.ConfigException("artifact_size",
                            "内嵌自部署制品大小超出清单。");
                }
                digest.update(buffer, 0, read);
                output.write(buffer, 0, read);
            }
            output.flush();
            output.getFD().sync();
            if (total != artifact.bytes || !artifact.sha256.equals(hex(digest.digest()))) {
                throw new SelfDeployManifest.ConfigException("artifact_hash",
                        "内嵌自部署制品摘要不匹配。");
            }
        } catch (SelfDeployManifest.ConfigException failure) {
            deleteQuietly(temporary);
            throw failure;
        } catch (Exception failure) {
            deleteQuietly(temporary);
            throw new SelfDeployManifest.ConfigException("artifact_write",
                    "无法释放内嵌自部署制品。");
        } finally {
            closeQuietly(input);
            closeQuietly(output);
        }
        try {
            Os.chmod(temporary.getAbsolutePath(), 0600);
            Os.rename(temporary.getAbsolutePath(), target.getAbsolutePath());
            Os.chmod(target.getAbsolutePath(), 0600);
        } catch (ErrnoException failure) {
            deleteQuietly(temporary);
            throw new SelfDeployManifest.ConfigException("artifact_rename",
                    "无法原子发布自部署制品。");
        }
    }

    private static void ensureDirectory(File directory) throws SelfDeployManifest.ConfigException {
        if (!directory.isDirectory() && !directory.mkdirs() && !directory.isDirectory()) {
            throw new SelfDeployManifest.ConfigException("artifact_directory",
                    "无法创建自部署制品目录。");
        }
        try {
            Os.chmod(directory.getAbsolutePath(), 0700);
        } catch (ErrnoException error) {
            throw new SelfDeployManifest.ConfigException("artifact_permission",
                    "无法设置自部署制品目录权限。");
        }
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

    private static void deleteQuietly(File file) {
        if (file != null) {
            try {
                file.delete();
            } catch (Throwable ignored) {
                // Best effort.
            }
        }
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
}
