package com.mobileuse.vnext;

import android.content.Context;
import android.net.Network;
import java.io.File;
import java.io.FilterInputStream;
import java.io.IOException;
import java.io.InputStream;

/** Finite fixture assets. Only the separate test package includes this source. */
final class UpdateSource {
    static InputStream open(Context context, Network network, long id, UpdateTransfer transfer) throws IOException {
        File dir = context.getFilesDir();
        boolean badSignature = new File(dir, "wrong-signer").exists();
        String prefix = badSignature ? "bad/" : "good/";
        if (id == 0) return context.getAssets().open(prefix + "release.json");
        if (id == 1) return context.getAssets().open(prefix + "manifest.json");
        if (id != 2) throw new IOException();
        return new FilterInputStream(context.getAssets().open(prefix + "control.apk")) {
            int read;
            @Override public int read(byte[] b, int off, int len) throws IOException {
                while (read > 0 && new File(dir, "pause-transfer").exists()) {
                    transfer.check();
                    try { Thread.sleep(80); } catch (InterruptedException interrupted) { throw new IOException(); }
                }
                int n = super.read(b, off, Math.min(len, 32768));
                if (n > 0) read += n;
                return n;
            }
        };
    }
}
