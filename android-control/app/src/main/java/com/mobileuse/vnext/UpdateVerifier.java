package com.mobileuse.vnext;

import android.content.Context;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.Enumeration;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;

/** Reusable on download, after process recreation and immediately before staging. */
final class UpdateVerifier {
    private static final String EMBEDDED = "assets/self-deploy/manifest.json";

    private UpdateVerifier() {}

    static void verify(Context context, File file, UpdateRelease release) throws IOException {
        try {
            if (!file.isFile() || file.length() != release.bytes) throw new UpdateFailure("verify");
            try (InputStream input = new FileInputStream(file)) {
                UpdateTransfer.copy(input, null, release, null, null);
            }
            PackageManager manager = context.getPackageManager();
            PackageManager.PackageInfoFlags flags =
                    PackageManager.PackageInfoFlags.of(PackageManager.GET_SIGNING_CERTIFICATES);
            String own = context.getPackageName();
            PackageInfo installed = manager.getPackageInfo(own, flags);
            PackageInfo archive = manager.getPackageArchiveInfo(file.getAbsolutePath(), flags);
            if (archive == null) throw new UpdateFailure("verify");
            UpdateDownloadLogic.checkIdentity(release, UpdateBuild.SIGNING_CERT_SHA256, own,
                    installed.getLongVersionCode(), signer(installed), archive.packageName,
                    archive.versionName, archive.getLongVersionCode(), signer(archive));
            UpdateDownloadLogic.checkEmbedded(readEmbedded(file), release);
        } catch (PackageManager.NameNotFoundException | IOException | RuntimeException invalid) {
            throw new UpdateFailure("verify");
        }
    }

    static long installedCode(Context context, String expected) throws Exception {
        PackageInfo info = context.getPackageManager().getPackageInfo(context.getPackageName(),
                PackageManager.PackageInfoFlags.of(PackageManager.GET_SIGNING_CERTIFICATES));
        if (!UpdateBuild.SIGNING_CERT_SHA256.equals(expected) || !expected.equals(signer(info)))
            throw new UpdateFailure("verify");
        return info.getLongVersionCode();
    }

    private static String signer(PackageInfo info) throws UpdateFailure {
        if (info.signingInfo == null) throw new UpdateFailure("verify");
        Signature[] signers = info.signingInfo.getApkContentsSigners();
        if (signers == null || signers.length != 1) throw new UpdateFailure("verify");
        return UpdateDownloadLogic.hex(UpdateDownloadLogic.sha256().digest(signers[0].toByteArray()));
    }

    private static byte[] readEmbedded(File file) throws IOException {
        try (ZipFile zip = new ZipFile(file)) {
            Enumeration<? extends ZipEntry> entries = zip.entries();
            ZipEntry target = null;
            while (entries.hasMoreElements()) {
                ZipEntry entry = entries.nextElement();
                if (EMBEDDED.equals(entry.getName())) {
                    if (target != null || entry.getSize() <= 0
                            || entry.getSize() > UpdateDownloadLogic.MAX_MANIFEST) {
                        throw new UpdateFailure("verify");
                    }
                    target = entry;
                }
            }
            if (target == null) throw new UpdateFailure("verify");
            try (InputStream input = zip.getInputStream(target)) {
                ByteArrayOutputStream data = new ByteArrayOutputStream();
                byte[] buffer = new byte[4096];
                int count;
                while ((count = input.read(buffer)) != -1) {
                    if (count > UpdateDownloadLogic.MAX_MANIFEST - data.size()) {
                        throw new UpdateFailure("verify");
                    }
                    data.write(buffer, 0, count);
                }
                if (data.size() != target.getSize()) throw new UpdateFailure("verify");
                return data.toByteArray();
            }
        }
    }
}
