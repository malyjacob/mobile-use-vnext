package com.mobileuse.vnext;

import android.content.Context;
import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.function.Consumer;

/**
 * Only the isolated fixture compiles this class. The Go engine runs on the host,
 * with a fake device and adb reverse. No native process, Shizuku, or production key.
 */
final class SelfDeploySupervisor {
    interface Callbacks { boolean backgroundWanted(); void onStatusChanged(); }
    interface Completion { void onComplete(); }
    private boolean paused, stopped;
    SelfDeploySupervisor(Context context, Callbacks callbacks) {
        File config = new File(context.getFilesDir(), "self-deploy/connection.json");
        config.getParentFile().mkdirs();
        try {
            String json = "{\"base_url\":\"http://127.0.0.1:19581\",\"token\":\""
                    + new String(new char[64]).replace('\0', 'a') + "\"}";
            Files.write(config.toPath(), json.getBytes(StandardCharsets.UTF_8));
        } catch (IOException error) { throw new IllegalStateException("fixture configuration"); }
    }
    void ensureStarted(long generation) {}
    void requestRefresh(long generation) {}
    void retry(long generation) {}
    boolean isRotating() { return false; }
    void rotateAccessToken(long generation, Completion done) { done.onComplete(); }
    void stopAll(long first, long second, Completion done) { stopped = true; }
    void shutdownNow() { stopped = true; }
    boolean configReady() { return !stopped; }
    String accessToken() { return null; }
    SelfDeployStatus status() { return SelfDeployStatus.inactive(); }
    void pauseForInstall(String id, Consumer<Boolean> done) {
        paused = !stopped;
        done.accept(paused);
    }
    void stopForInstall(String id, Consumer<Boolean> done) {
        // The real engine remains held, no further heartbeat until explicit host restart.
        stopped = paused;
        done.accept(stopped);
    }
    boolean installProcessGone(String id) { return stopped; }
    void resumeAfterInstall() { paused = stopped = false; }
}
