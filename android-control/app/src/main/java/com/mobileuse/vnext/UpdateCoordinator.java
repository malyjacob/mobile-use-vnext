package com.mobileuse.vnext;

import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import org.json.JSONException;
import org.json.JSONObject;
import java.io.File;
import java.io.IOException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** One main-thread owner of the local update selection, independent of Agent messages. */
final class UpdateCoordinator {
    private static final String PROJECT = "https://github.com/malyjacob/mobile-use-vnext";
    private static final long DOWNLOAD_MS = 30L * 60 * 1000;
    private static UpdateCoordinator instance;

    static UpdateCoordinator get(Context context) {
        if (instance == null) instance = new UpdateCoordinator((ControlApplication) context.getApplicationContext());
        return instance;
    }

    final ControlApplication app;
    final UpdateStore store;
    final UpdateInstaller installer;
    private final UpdatePolicy policy;
    final Handler main = new Handler(Looper.getMainLooper());
    private final ExecutorService io = Executors.newSingleThreadExecutor(r -> new Thread(r, "update-check"));
    private final Runnable settle = this::changed;
    private final Runnable expire = () -> checkDeadline();
    private ControlService service;
    private MainActivity activity;
    private String page = "blocked", note = "", lastUi, syncedInstance;
    private boolean needsPermission, focused, checking, verifying, current, failed, prompt, opening, manual, checkedThisVisit;
    private long revision, received, checkSequence, visit;
    private String actionId = java.util.UUID.randomUUID().toString();

    private UpdateCoordinator(ControlApplication app) {
        this.app = app;
        store = new UpdateStore(app);
        policy = store.policy;
        installer = new UpdateInstaller(this);
        main.post(this::restore);
    }

    private void restore() {
        installer.recover(false);
        if (installer.pending()) return; // Reconcile the durable installation identity before touching its target.
        if (store.target == null || store.target.versionCode <= GeneratedVersion.ANDROID_VERSION_CODE) {
            dropTarget();
        } else if (store.ready) {
            verifying = true;
            UpdateRelease target = store.target;
            io.execute(() -> {
                boolean good;
                try {
                    UpdateVerifier.verify(app, store.apk, target);
                    good = true;
                } catch (IOException | RuntimeException error) {
                    good = false;
                }
                final boolean verified = good;
                main.post(() -> {
                    verifying = false;
                    if (target == store.target && !verified) {
                        store.apk.delete();
                        store.ready = false;
                        note = errorText("verify");
                        store.save();
                    }
                    changed();
                });
            });
        } else if (store.deadline != 0) {
            if (!UpdateDownloadJob.pending(app, store.generation)) {
                downloadFinished(store.generation, "cancelled");
            } else {
                checkDeadline();
            }
        }
        File keep = store.deadline == 0 ? null : UpdateDownloadJob.partial(app, store.generation);
        File[] files = store.dir.listFiles();
        if (files != null) for (File file : files) {
            if (file.getName().endsWith(".part.apk") && !file.equals(keep)) file.delete();
        }
        if (!store.ready) store.apk.delete();
        changed();
    }

    void bind(ControlService value) { service = value; }
    void unbind(ControlService value) {
        if (service != value) return;
        service = null;
        syncedInstance = null;
        installer.serviceLost();
        changed();
    }

    ControlService service() { return service; }
    boolean blocksStartup() { return installer.blocksStartup(); }

    void synced(ControlService source, UpdateLease.Request request, ServiceClient.SyncResponse response) {
        if (service != source) return;
        if (activity != null) {
            if (syncedInstance != null && !syncedInstance.equals(response.serviceInstanceId)) {
                opening = false;
                policy.interrupted();
                prompt = false;
            }
            syncedInstance = response.serviceInstanceId;
        }
        installer.reply(request, response.serviceInstanceId, response.installState);
        changed();
    }

    void attach(MainActivity value, boolean normal) {
        activity = value;
        visit++;
        opening = normal;
        checkedThisVisit = false;
        syncedInstance = null;
        focused = value.hasWindowFocus();
        lastUi = null;
        prompt = false;
        manual = false;
        policy.interrupted();
        if (policy.normalizeClock(System.currentTimeMillis())) store.save();
        if (installer.pending()) installer.recover(false);
        if (store.deadline != 0) checkDeadline();
        changed();
    }

    void detach(MainActivity value) {
        if (activity != value) return;
        activity = null;
        focused = prompt = opening = manual = false;
        policy.interrupted();
        main.removeCallbacks(settle);
        installer.interrupt();
    }

    void navigation(MainActivity value) {
        if (activity != value) return;
        opening = false;
        prompt = false;
        page = "blocked";
        changed();
    }

    void focus(MainActivity value, boolean focus) {
        if (value != activity) return;
        focused = focus;
        if (!focus) {
            opening = false;
            installer.interrupt();
        }
        changed();
    }

    void page(MainActivity value, String next) {
        if (value != activity || next == null) return;
        if (!"home".equals(next) && !"about".equals(next) && !"blocked".equals(next)) return;
        if (!next.equals(page) && (!"blocked".equals(page) || "about".equals(next))) opening = false;
        page = next;
        changed();
    }

    MainActivity foreground() {
        return activity != null && focused && activity.updateForeground() ? activity : null;
    }

    boolean interactivePage() {
        return foreground() != null && !"blocked".equals(page);
    }

    void resumeWantedService() {
        // onStart can precede WebView readiness and window focus by several seconds.
        if (activity != null && service == null && ControlLifecycle.readBackgroundWanted(app))
            activity.startBackground();
    }

    boolean eligible() {
        return interactivePage() && syncedInstance != null
                && service != null && service.updateIdle()
                && syncedInstance.equals(app.state().serviceInstanceId);
    }

    void changed() {
        main.removeCallbacks(settle);
        if (activity == null) return;
        if (installer.busy() && !interactivePage()) installer.interrupt();
        long now = System.currentTimeMillis();
        if (!checkedThisVisit && opening && "home".equals(page) && foreground() != null
                && !verifying && !installer.busy()) {
            checkedThisVisit = true;
            if (policy.auto && policy.due(now, policy.checked)) check(false);
        }
        boolean eligible = eligible() && !installer.busy() && !verifying;
        ControlState state = app.state();
        if (syncedInstance != null && (state.stopPending || state.work() != null
                || state.session() != null && !"ended".equals(state.session().state))) opening = false;
        if (!eligible) {
            if (prompt) opening = false;
            prompt = false;
        }
        UpdateRelease target = store.target;
        long remaining = policy.remaining(eligible && store.ready && !prompt, SystemClock.elapsedRealtime());
        if (remaining > 0) main.postDelayed(settle, remaining);
        if (eligible && target != null && !prompt && store.deadline == 0) {
            if (store.ready && remaining == 0) {
                show();
            } else if (!store.ready && !checking && (manual ||
                    (opening && "home".equals(page) && policy.discover(target.versionCode, now)))) {
                show();
            }
        }
        if (syncedInstance != null) manual = false;
        emit(false);
    }

    private void show() {
        if (!eligible() || store.target == null || store.deadline != 0 || installer.busy() || verifying) return;
        needsPermission = store.ready && !app.getPackageManager().canRequestPackageInstalls();
        prompt = true;
        opening = manual = false;
        if (!store.ready) {
            policy.shown = System.currentTimeMillis();
            policy.shownCode = store.target.versionCode;
            store.save();
        }
    }

    void push() { emit(true); }

    private String stage() {
        if (installer.pending()) return "pending";
        if (installer.busy()) return "installing";
        if (store.deadline != 0) return "downloading";
        if (verifying) return "checking";
        if (store.ready) return "ready";
        if (checking) return "checking";
        if (store.target != null) return "available";
        return failed ? "error" : current ? "current" : "idle";
    }

    private void emit(boolean force) {
        if (activity == null) return;
        try {
            JSONObject ui = new JSONObject().put("stage", stage()).put("auto", policy.auto)
                    .put("versionCode", GeneratedVersion.ANDROID_VERSION_CODE)
                    .put("system", Build.MANUFACTURER + " " + Build.MODEL + " / Android "
                            + Build.VERSION.RELEASE + " / SDK " + Build.VERSION.SDK_INT)
                    .put("prompt", prompt).put("received", received)
                    .put("needsPermission", needsPermission);
            UpdateRelease t = store.target;
            ui.put("badge", t != null && (policy.skipped != t.versionCode || store.ready || store.deadline != 0));
            if (t != null) {
                ui.put("version", t.version).put("date", t.date).put("contract", t.contract)
                        .put("summary", t.summary).put("bytes", t.bytes);
            }
            String line = note;
            if (verifying) line = "正在校验安装包…";
            if (line.isEmpty() && t != null && store.deadline == 0 && !installer.busy() && !eligible())
                line = "请等待控制服务连接且会话结束后再操作";
            ui.put("note", line);
            String data = ui.toString();
            if (!force && data.equals(lastUi)) return;
            if (activity.sendControlUi("update", ui.put("id", actionId).put("revision", ++revision).toString()))
                lastUi = data;
        } catch (JSONException ignored) {
            // Never forward remote parsing errors.
        }
    }

    private void advance() {
        actionId = java.util.UUID.randomUUID().toString();
        prompt = manual = false;
        note = "";
        failed = false;
    }

    void action(MainActivity source, String action, String id) {
        if (source != foreground() || action == null || !actionId.equals(id)) return;
        if ("cancelInstall".equals(action) || "recheck".equals(action)) {
            if (installer.pending()) installer.recover("cancelInstall".equals(action));
            return;
        }
        if (installer.busy()) return;
        switch (action) {
            case "autoOn": case "autoOff":
                policy.auto = "autoOn".equals(action);
                if (!policy.auto) opening = false;
                if (!store.save()) note = "无法保存自动检查设置";
                break;
            case "check": check(true); break;
            case "show":
                if (!checking || store.ready) show();
                break;
            case "cancel": cancelDownload(store.generation); return;
            case "delete":
                if (store.ready && !verifying) { dropTarget(); advance(); }
                break;
            case "skip": case "later":
                if (!prompt || store.target == null) return;
                if ("skip".equals(action) && !store.ready) policy.skipped = store.target.versionCode;
                if (store.ready) policy.completionDue = false;
                advance();
                store.save();
                break;
            case "download":
                if (!prompt || !eligible() || store.target == null || store.ready || checking
                        || store.deadline != 0 || verifying) return;
                startDownload();
                break;
            case "install":
                if (!prompt || !eligible() || !store.ready || verifying) return;
                advance();
                policy.completionDue = false;
                store.save();
                installer.start(store.target);
                break;
            case "history": open("/releases"); break;
            case "github": open(""); break;
            case "docs": open("/blob/master/docs/quickstart.md"); break;
            case "issues": open("/issues"); break;
            case "license": open("/blob/master/LICENSE"); break;
            case "release":
                if (store.target != null) {
                    prompt = false;
                    open("/releases/tag/" + store.target.tag);
                }
                break;
            default: return;
        }
        changed();
    }

    private void open(String suffix) {
        try {
            activity.startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(PROJECT + suffix))
                    .addCategory(Intent.CATEGORY_BROWSABLE));
        } catch (RuntimeException unavailable) {
            activity.showToast("无法打开链接");
        }
    }

    private void check(boolean byUser) {
        if (checking || verifying || installer.busy()) return;
        long seq = ++checkSequence, started = visit;
        checking = true;
        failed = current = false;
        note = "";
        if (!byUser) {
            policy.checked = System.currentTimeMillis();
            store.save();
        }
        io.execute(() -> {
            try {
                UpdateRelease found = ReleaseClient.latest(app);
                main.post(() -> {
                    if (seq != checkSequence) return;
                    checking = false;
                    if (installer.busy()) return;
                    UpdateRelease old = store.target;
                    if (old != null && (store.ready || store.deadline != 0)) {
                        if (old.versionCode == found.versionCode && !old.sameTarget(found)) {
                            dropTarget();
                            note = "发布附件已变更，请重新检查";
                        } else if (found.versionCode > old.versionCode) {
                            note = "另有更新版本，可移除当前安装包后重新检查";
                        }
                    } else {
                        advance();
                        current = found.versionCode <= GeneratedVersion.ANDROID_VERSION_CODE;
                        store.target = current ? null : found;
                        manual = byUser && visit == started && "about".equals(page);
                        store.save();
                    }
                    changed();
                });
            } catch (IOException | RuntimeException error) {
                String message = errorText(error instanceof IOException ? UpdateFailure.code((IOException) error) : "network");
                main.post(() -> {
                    if (seq != checkSequence) return;
                    checking = false;
                    if (byUser && !installer.busy()) {
                        failed = true;
                        note = message;
                        if (activity != null && visit == started) activity.showToast(message);
                    }
                    changed();
                });
            }
        });
    }

    private void dropTarget() {
        advance();
        if (store.deadline != 0) cancelDownload(store.generation);
        store.target = null;
        store.ready = policy.completionDue = false;
        policy.interrupted();
        store.apk.delete();
        store.save();
    }

    private void startDownload() {
        advance();
        received = 0;
        policy.skipped = 0;
        policy.completionDue = false;
        store.generation = Math.max(System.currentTimeMillis(), store.generation + 1);
        store.deadline = System.currentTimeMillis() + DOWNLOAD_MS;
        try {
            if (!store.save()) throw new UpdateFailure("space");
            UpdateDownloadJob.schedule(app, store.generation, store.target, store.deadline);
            checkDeadline();
            activity.showToast("已开始后台下载，可以离开此页");
        } catch (IOException | RuntimeException failure) {
            downloadFinished(store.generation, failure instanceof IOException
                    ? UpdateFailure.code((IOException) failure) : "schedule");
        }
    }

    private void checkDeadline() {
        main.removeCallbacks(expire);
        if (store.deadline == 0) return;
        long left = store.deadline - System.currentTimeMillis();
        if (left <= 0 || left > DOWNLOAD_MS) {
            cancelDownload(store.generation);
            note = errorText("timeout");
            changed();
        } else main.postDelayed(expire, left);
    }

    UpdateRelease downloadTarget(long generation) {
        return acceptsDownload(generation) ? store.target : null;
    }

    boolean acceptsDownload(long generation) {
        return UpdateDownloadLogic.acceptsDownload(store.deadline, store.target, store.generation, generation);
    }

    void cancelDownload(long generation) {
        if (!acceptsDownload(generation)) return;
        store.deadline = 0;
        store.save();
        advance();
        UpdateDownloadJob.cancel(app, generation);
        UpdateDownloadJob.partial(app, generation).delete();
        main.removeCallbacks(expire);
        changed();
    }

    void downloadProgress(long generation, long bytes) {
        if (acceptsDownload(generation)) {
            received = bytes;
            emit(false);
        }
    }

    void downloadFinished(long generation, String error) {
        File tmp = UpdateDownloadJob.partial(app, generation);
        if (!acceptsDownload(generation)) {
            tmp.delete();
            return;
        }
        advance();
        main.removeCallbacks(expire);
        if (System.currentTimeMillis() >= store.deadline) error = "timeout";
        store.deadline = 0;
        if (error == null && !tmp.renameTo(store.apk)) error = "space";
        if (error != null) {
            tmp.delete();
            note = errorText(error);
        }
        store.ready = policy.completionDue = error == null;
        if (!store.save()) {
            store.ready = policy.completionDue = false;
            store.apk.delete();
            note = errorText("space");
        }
        changed();
    }

    void recovered() {
        main.post(this::restore);
    }

    void installation(String message) {
        advance();
        note = message;
        changed();
    }

    static String errorText(String reason) {
        switch (reason) {
            case "space": return "存储空间不足或无法保存";
            case "metadata": return "发布资料不完整，请稍后重试";
            case "verify": return "安装包校验失败，请重新下载";
            case "timeout": return "请求超时，请重试";
            case "limit": return "GitHub 暂时限制请求，请稍后重试";
            case "notification": return "请先允许更新下载通知";
            case "schedule": return "无法启动后台下载，请重试";
            case "cancelled": return "下载已中断，可重新下载";
            default: return "无法连接 GitHub，请检查网络后重试";
        }
    }
}
