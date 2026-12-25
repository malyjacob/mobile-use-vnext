package com.mobileuse.vnext;

import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInstaller;
import android.net.Uri;
import android.os.SystemClock;
import android.provider.Settings;
import org.json.JSONObject;
import java.io.FileInputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** All decisions run on the application main loop. Staging does not reserve the device. */
final class UpdateInstaller {
    private enum Step { NONE, STAGING, PAUSE, REQUEST, STOPPING, COMMITTING, RELEASE, PENDING }
    private final UpdateCoordinator owner;
    private final ControlApplication app;
    private final UpdateStore store;
    private final PackageInstaller packages;
    private final ExecutorService worker = Executors.newSingleThreadExecutor(r -> new Thread(r, "apk-stage"));
    private final UpdateLease lease = new UpdateLease();
    private final Runnable timeout = this::interrupt;
    private Step step = Step.NONE;
    private int sessionId = -1, targetCode;
    private String certificate;
    private boolean recovering;
    private String attempt, instance, problem;
    private boolean cancelled, paused, queried, awaitingUser, resume;
    private long stopSeq;
    private ControlService source;

    UpdateInstaller(UpdateCoordinator owner) {
        this.owner = owner;
        store = owner.store;
        app = owner.app;
        packages = app.getPackageManager().getPackageInstaller();
        if (store.marker.getBaseFile().exists()) {
            step = Step.PENDING;
            recovering = true;
            try {
                JSONObject saved = UpdateStore.read(store.marker);
                sessionId = saved.getInt("session");
                attempt = saved.getString("attempt");
                resume = saved.getBoolean("resume");
                targetCode = saved.getInt("targetCode");
                certificate = saved.getString("certificate");
                if (sessionId < 0 || targetCode < 1 || !UpdateBuild.SIGNING_CERT_SHA256.equals(certificate))
                    throw new IOException();
            } catch (Exception damaged) {
                sessionId = -1;
                targetCode = 0;
                certificate = UpdateBuild.SIGNING_CERT_SHA256;
                attempt = null;
                resume = ControlLifecycle.readBackgroundWanted(app);
            }
        }
    }

    boolean busy() { return step != Step.NONE; }
    boolean pending() { return step == Step.PENDING; }
    boolean blocksStartup() { return busy() && step != Step.STAGING; }
    UpdateLease.Request heartbeat() { return lease.send(); }

    void start(UpdateRelease target) {
        if (busy() || !owner.eligible() || target == null) return;
        if (!app.getPackageManager().canRequestPackageInstalls()) {
            MainActivity activity = owner.foreground();
            try {
                activity.startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                        Uri.fromParts("package", app.getPackageName(), null)));
            } catch (RuntimeException denied) {
                activity.showToast("无法打开安装来源设置");
            }
            return;
        }
        targetCode = target.versionCode;
        certificate = target.certificate;
        attempt = UUID.randomUUID().toString();
        instance = app.state().serviceInstanceId;
        stopSeq = app.state().stopSeq;
        source = owner.service();
        resume = ControlLifecycle.readBackgroundWanted(app);
        cancelled = paused = awaitingUser = false;
        problem = "安装准备已中断，可稍后重试";
        step = Step.STAGING;
        worker.execute(() -> stage(target));
    }

    private boolean record(int id, boolean committing) {
        try {
            return UpdateStore.write(store.marker, new JSONObject().put("attempt", attempt)
                    .put("session", id).put("instance", instance).put("resume", resume)
                    .put("targetCode", targetCode).put("certificate", certificate)
                    .put("committing", committing));
        } catch (Exception failure) {
            return false;
        }
    }

    private void stage(UpdateRelease target) {
        int id = -1;
        String failure = null;
        try {
            UpdateVerifier.verify(app, store.apk, target);
            if (store.dir.getUsableSpace() < target.bytes) throw new UpdateFailure("space");
            PackageInstaller.SessionParams params = new PackageInstaller.SessionParams(
                    PackageInstaller.SessionParams.MODE_FULL_INSTALL);
            params.setAppPackageName(app.getPackageName());
            params.setSize(target.bytes);
            params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_REQUIRED);
            id = packages.createSession(params);
            if (!record(id, false)) throw new UpdateFailure("space");
            try (PackageInstaller.Session session = packages.openSession(id);
                 FileInputStream input = new FileInputStream(store.apk);
                 OutputStream output = session.openWrite("base.apk", 0, target.bytes)) {
                UpdateTransfer.copy(input, output, target, null, null);
                session.fsync(output);
            }
        } catch (IOException error) {
            failure = UpdateFailure.code(error);
        } catch (RuntimeException error) {
            failure = "system";
        }
        int stagedId = id;
        String result = failure;
        owner.main.post(() -> staged(stagedId, target, result));
    }

    private boolean sameAttempt() {
        return !cancelled && source != null && source == owner.service() && owner.interactivePage()
                && stopSeq == app.state().stopSeq && !app.state().stopPending
                && instance.equals(app.state().serviceInstanceId);
    }

    private void staged(int id, UpdateRelease target, String failure) {
        sessionId = id;
        if (failure != null || target != store.target || !sameAttempt() || !owner.eligible()) {
            if ("verify".equals(failure)) {
                store.apk.delete();
                store.ready = false;
                store.save();
                problem = UpdateCoordinator.errorText(failure);
            } else if (failure != null) {
                problem = "space".equals(failure) ? UpdateCoordinator.errorText(failure) : "系统暂存安装包失败";
            }
            abandonStaging();
            return;
        }
        step = Step.PAUSE;
        final String key = attempt;
        source.pauseForInstall(instance, ok -> {
            if (!key.equals(attempt) || step != Step.PAUSE) return;
            paused = ok;
            if (!ok || !sameAttempt() || !owner.eligible()) {
                abandonStaging();
                return;
            }
            step = Step.REQUEST;
            lease.prepare(instance, SystemClock.elapsedRealtime());
            owner.main.postDelayed(timeout, 5000);
            source.updateSync();
        });
    }

    void reply(UpdateLease.Request sent, String serviceInstance, String state) {
        if ((step == Step.STAGING || step == Step.PAUSE) && (!sameAttempt() || !owner.eligible()))
            cancelled = true;
        if (step != Step.REQUEST && step != Step.RELEASE) return;
        if (!instance.equals(serviceInstance)) {
            interrupt();
            return;
        }
        if (sent == null) return;
        lease.receive(sent, serviceInstance, state, SystemClock.elapsedRealtime(),
                sameAttempt() && owner.eligible());
        if (step == Step.RELEASE) {
            if (lease.phase() == UpdateLease.Phase.FREE) abandonStaging();
            return;
        }
        owner.main.removeCallbacks(timeout);
        if (lease.phase() != UpdateLease.Phase.STOPPING) {
            problem = "服务正在使用中，已保留安装包";
            release();
            return;
        }
        step = Step.STOPPING;
        String key = attempt;
        source.stopForInstall(instance, exited -> {
            if (!key.equals(attempt) || step != Step.STOPPING) return;
            if (lease.stopped(exited) && sameAttempt()) {
                commit();
            } else {
                release();
            }
        });
    }

    void interrupt() {
        if (!busy() || pending() || step == Step.RELEASE) return;
        cancelled = true;
        lease.abort();
        // The staging/stop worker must finish before its session/lease can be released.
        if (step == Step.REQUEST) owner.main.post(this::release);
    }

    void serviceLost() {
        if (step == Step.STAGING || step == Step.COMMITTING) {
            cancelled = true;
        } else if (busy() && !pending()) {
            // ControlService.onDestroy shuts down its supervisor and owns no future starts.
            lease.processGone();
            abandonStaging();
        }
    }

    private void release() {
        if (step != Step.REQUEST && step != Step.STOPPING) return;
        owner.main.removeCallbacks(timeout);
        step = Step.RELEASE;
        if (lease.phase() == UpdateLease.Phase.STOPPED || source.serviceGone(instance)) {
            abandonStaging();
        } else {
            source.updateSync();
            owner.main.postDelayed(this::checkGone, 1000);
        }
    }

    private void checkGone() {
        if (step != Step.RELEASE) return;
        if (source.serviceGone(instance)) abandonStaging();
        else owner.main.postDelayed(this::checkGone, 1000);
    }

    private void abandonStaging() {
        if (sessionId >= 0) {
            try {
                packages.abandonSession(sessionId);
            } catch (RuntimeException alreadyGone) {
                // This session has never been committed and cannot install anything on its own.
            }
        }
        finish(problem);
    }

    private void commit() {
        step = Step.COMMITTING;
        final int id = sessionId;
        final String key = attempt;
        worker.execute(() -> {
            boolean allowed;
            try {
                allowed = UpdateVerifier.installedCode(app, certificate) < targetCode && record(id, true);
            } catch (Exception error) {
                allowed = false;
            }
            final boolean ready = allowed;
            owner.main.post(() -> {
                if (step != Step.COMMITTING || !key.equals(attempt)) return;
                if (!ready || !sameAttempt() || !paused || !source.serviceGone(instance)
                        || !app.getPackageManager().canRequestPackageInstalls()) {
                    abandonStaging();
                    return;
                }
                submit();
            });
        });
    }

    private void submit() {
        step = Step.PENDING;
        try (PackageInstaller.Session session = packages.openSession(sessionId)) {
            Intent result = new Intent(app, ResultReceiver.class).setAction(attempt);
            PendingIntent callback = PendingIntent.getBroadcast(app, sessionId, result,
                    PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_MUTABLE);
            awaitingUser = true;
            session.commit(callback.getIntentSender());
            owner.installation("正在等待系统确认");
        } catch (IOException | RuntimeException failure) {
            recover(true);
        }
    }

    private void result(Intent result) {
        if (!pending() || attempt == null || !attempt.equals(result.getAction())
                || sessionId != result.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1)) return;
        String name = result.getStringExtra(PackageInstaller.EXTRA_PACKAGE_NAME);
        if (name != null && !name.equals(app.getPackageName())) return;
        int status = result.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
        if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            Intent confirmation = result.getParcelableExtra(Intent.EXTRA_INTENT, Intent.class);
            MainActivity activity = owner.foreground();
            if (awaitingUser && confirmation != null && activity != null && owner.interactivePage()) {
                awaitingUser = false;
                try {
                    activity.startActivity(confirmation);
                    return;
                } catch (RuntimeException denied) {
                    // A failed handoff is not permission to resume the engine.
                }
            }
            recover(true);
            return;
        }
        awaitingUser = false;
        if (status == PackageInstaller.STATUS_SUCCESS) recover(false);
        else finish(status == PackageInstaller.STATUS_FAILURE_ABORTED
                ? "已取消安装，安装包已保留" : "系统未完成安装，安装包已保留");
    }

    /** A lost callback is reconciled against real system state, never against elapsed time. */
    void recover(boolean cancel) {
        if (!pending() || queried) return;
        queried = true;
        String key = attempt;
        final int queriedSession = sessionId;
        final int version = targetCode;
        final String pin = certificate;
        worker.execute(() -> {
            boolean unresolved = true, updated = false;
            try {
                long installed = UpdateVerifier.installedCode(app, pin);
                updated = version > 0 && installed >= version;
                for (PackageInstaller.SessionInfo info : packages.getMySessions()) {
                    if (!ours(info, queriedSession)) continue;
                    if (UpdateLease.abandonSession(cancel, info.isCommitted(), installed, version)) {
                        try {
                            packages.abandonSession(info.getSessionId());
                        } catch (RuntimeException race) {
                            // The second query also covers a session that ended during abandonment.
                        }
                    }
                }
                unresolved = false;
                for (PackageInstaller.SessionInfo info : packages.getMySessions()) {
                    if (ours(info, queriedSession)) unresolved = true;
                }
            } catch (Exception unavailable) {
                unresolved = true;
            }
            boolean wait = unresolved, success = updated;
            owner.main.post(() -> {
                queried = false;
                if (!pending() || !java.util.Objects.equals(key, attempt)) return;
                if (wait) owner.installation("安装待确认，可重新检查或取消安装");
                else finish(success ? "已完成更新，请重新连接客户端" : "安装已结束，可重新安装");
            });
        });
    }

    private boolean ours(PackageInstaller.SessionInfo info, int id) {
        return id >= 0 ? id == info.getSessionId()
                : app.getPackageName().equals(info.getAppPackageName());
    }

    private void finish(String message) {
        owner.main.removeCallbacks(timeout);
        boolean restart = resume && blocksStartup();
        store.marker.delete();
        lease.processGone();
        step = Step.NONE;
        attempt = null;
        sessionId = -1;
        if (paused && source != null && source == owner.service()) source.resumeAfterInstall();
        source = null;
        paused = false;
        owner.installation(message);
        if (recovering) {
            recovering = false;
            owner.recovered();
        }
        if (restart) owner.resumeWantedService();
    }

    public static final class ResultReceiver extends BroadcastReceiver {
        @Override public void onReceive(Context context, Intent result) {
            UpdateCoordinator.get(context).installer.result(result);
        }
    }
}
