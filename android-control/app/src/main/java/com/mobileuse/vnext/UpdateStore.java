package com.mobileuse.vnext;

import android.content.Context;
import android.util.AtomicFile;
import org.json.JSONException;
import org.json.JSONObject;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;

/** Main-thread owner. Only short local metadata goes here, never response bodies or tokens. */
final class UpdateStore {
    final File dir, apk;
    final AtomicFile marker;
    private final AtomicFile metadata;
    final UpdatePolicy policy = new UpdatePolicy();
    UpdateRelease target;
    boolean ready;
    long generation, deadline;

    UpdateStore(Context context) {
        dir = new File(context.getFilesDir(), "updates");
        apk = new File(dir, "ready.apk");
        marker = new AtomicFile(new File(dir, "install.json"));
        metadata = new AtomicFile(new File(dir, "selection.json"));
        try {
            JSONObject obj = read(metadata);
            if (obj == null) return;
            policy.auto = obj.getBoolean("auto");
            policy.checked = obj.getLong("checked");
            policy.shown = obj.getLong("shown");
            policy.shownCode = obj.getInt("shownCode");
            policy.skipped = obj.getInt("skipped");
            if (obj.has("target")) target = UpdateRelease.decode(obj.getString("target"));
            generation = obj.getLong("generation");
            deadline = obj.getLong("deadline");
            ready = obj.getBoolean("ready");
            policy.completionDue = obj.getBoolean("completionDue");
        } catch (IOException | JSONException | RuntimeException invalid) {
            metadata.delete();
            target = null;
            deadline = 0;
            ready = false;
        }
    }

    boolean save() {
        try {
            return write(metadata, new JSONObject()
                    .put("auto", policy.auto).put("checked", policy.checked)
                    .put("shown", policy.shown).put("shownCode", policy.shownCode)
                    .put("skipped", policy.skipped).put("completionDue", policy.completionDue)
                    .put("target", target == null ? null : target.encode())
                    .put("generation", generation).put("deadline", deadline).put("ready", ready));
        } catch (Exception failure) {
            return false;
        }
    }

    static JSONObject read(AtomicFile file) throws IOException, JSONException {
        if (!file.getBaseFile().exists()) return null;
        if (file.getBaseFile().length() > 65536) throw new IOException();
        return new JSONObject(new String(file.readFully(), java.nio.charset.StandardCharsets.UTF_8));
    }

    static boolean write(AtomicFile file, JSONObject value) {
        FileOutputStream stream = null;
        try {
            stream = file.startWrite();
            stream.write(value.toString().getBytes(java.nio.charset.StandardCharsets.UTF_8));
            stream.getFD().sync();
            file.finishWrite(stream);
            return true;
        } catch (IOException | RuntimeException failure) {
            if (stream != null) file.failWrite(stream);
            return false;
        }
    }
}
