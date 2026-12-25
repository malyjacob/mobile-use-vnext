package com.mobileuse.vnext;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.job.JobInfo;
import android.app.job.JobParameters;
import android.app.job.JobScheduler;
import android.app.job.JobService;
import android.content.BroadcastReceiver;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.graphics.drawable.Icon;
import android.net.Network;
import android.os.Handler;
import android.os.Looper;
import android.os.PersistableBundle;
import android.os.SystemClock;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;

/** One explicit tap authorizes one bounded transfer. No service or activity owns its lifetime. */
public final class UpdateDownloadJob extends JobService {
    static final String ACTION_ABOUT = "com.mobileuse.vnext.UPDATE_ABOUT";
    static final int JOB_ID = 78125;
    private static final int NOTICE = 78125;
    private static final String CHANNEL = "app-updates";
    private static final String GENERATION = "generation";
    private static final String DEADLINE = "deadline";
    private static final String ELAPSED = "elapsed";
    private static final long MAX_DURATION_MS = 30 * 60 * 1000L;
    private static final ThreadPoolExecutor WORKER = new ThreadPoolExecutor(
            1, 1, 30, TimeUnit.SECONDS, new ArrayBlockingQueue<>(1),
            task -> new Thread(task, "update-download"));
    static {
        WORKER.allowCoreThreadTimeOut(true);
    }

    private final Handler main = new Handler(Looper.getMainLooper());
    // Access restricted to the main thread, including cancel() and onStopJob().
    private static Download active;

    static File partial(Context context, long generation) {
        return new File(new File(context.getFilesDir(), "updates"), generation + ".part.apk");
    }

    private static void notificationReady(Context context) throws UpdateFailure {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        manager.createNotificationChannel(new NotificationChannel(
                CHANNEL, "更新下载", NotificationManager.IMPORTANCE_LOW));
        NotificationChannel channel = manager.getNotificationChannel(CHANNEL);
        if (!manager.areNotificationsEnabled() || channel == null
                || channel.getImportance() == NotificationManager.IMPORTANCE_NONE) {
            throw new UpdateFailure("notification");
        }
    }

    static void schedule(Context context, long generation, UpdateRelease release, long deadlineWallMs)
            throws IOException {
        try {
            notificationReady(context);
            long remaining = Math.min(MAX_DURATION_MS, deadlineWallMs - System.currentTimeMillis());
            if (remaining <= 0) throw new UpdateFailure("timeout");
            PersistableBundle extras = new PersistableBundle();
            extras.putLong(GENERATION, generation);
            extras.putLong(DEADLINE, deadlineWallMs);
            extras.putLong(ELAPSED, SystemClock.elapsedRealtime() + remaining);
            JobInfo job = new JobInfo.Builder(JOB_ID, new ComponentName(context, UpdateDownloadJob.class))
                    .setUserInitiated(true)
                    .setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY)
                    .setEstimatedNetworkBytes(release.bytes, 0)
                    .setExtras(extras).build();
            if (context.getSystemService(JobScheduler.class).schedule(job) != JobScheduler.RESULT_SUCCESS) {
                throw new UpdateFailure("schedule");
            }
        } catch (RuntimeException unavailable) {
            throw new UpdateFailure("schedule");
        }
    }

    static boolean pending(Context context, long generation) {
        // A running task may no longer appear among a scheduler's waiting jobs.
        if (active != null && active.generation == generation) {
            return remaining(active.params.getExtras()) > 0;
        }
        try {
            JobInfo job = context.getSystemService(JobScheduler.class).getPendingJob(JOB_ID);
            return job != null && job.getExtras().getLong(GENERATION) == generation
                    && remaining(job.getExtras()) > 0;
        } catch (RuntimeException unavailable) {
            return false;
        }
    }

    static void cancel(Context context, long generation) {
        if (active != null && active.generation == generation) {
            active.transfer.cancel();
        }
        try {
            JobScheduler scheduler = context.getSystemService(JobScheduler.class);
            JobInfo job = scheduler.getPendingJob(JOB_ID);
            if (job != null && job.getExtras().getLong(GENERATION) == generation) {
                scheduler.cancel(JOB_ID);
            }
        } catch (RuntimeException ignored) {
            // The coordinator has already withdrawn the generation.
        }
    }

    private static long remaining(PersistableBundle extras) {
        return Math.min(extras.getLong(DEADLINE) - System.currentTimeMillis(),
                extras.getLong(ELAPSED) - SystemClock.elapsedRealtime());
    }

    public static final class CancelReceiver extends BroadcastReceiver {
        @Override public void onReceive(Context context, Intent intent) {
            UpdateCoordinator.get(context).cancelDownload(intent.getLongExtra(GENERATION, -1));
        }
    }

    @Override public boolean onStartJob(JobParameters params) {
        long generation = params.getExtras().getLong(GENERATION);
        UpdateCoordinator coordinator = UpdateCoordinator.get(this);
        UpdateRelease release = coordinator.downloadTarget(generation);
        if (release == null) return false;
        long duration = remaining(params.getExtras());
        if (duration <= 0 || params.getNetwork() == null || !params.isUserInitiatedJob()) {
            coordinator.downloadFinished(generation, duration <= 0 ? "timeout" : "network");
            return false;
        }
        if (active != null) {
            if (active.generation == generation) return false;
            active.transfer.cancel();
        }
        Download task = new Download(params, generation, release, duration);
        try {
            notificationReady(this);
            task.notifyProgress(0);
            active = task;
            WORKER.execute(task);
            return true;
        } catch (UpdateFailure | RuntimeException failure) {
            task.transfer.close();
            if (active == task) active = null;
            coordinator.downloadFinished(generation,
                    failure instanceof RejectedExecutionException ? "schedule" : "notification");
            return false;
        }
    }

    @Override public boolean onStopJob(JobParameters params) {
        if (active != null && active.generation == params.getExtras().getLong(GENERATION)) {
            Download task = active;
            active = null;
            task.transfer.cancel();
            WORKER.remove(task);
            task.transfer.close();
            UpdateCoordinator.get(this).downloadFinished(task.generation,
                    params.getStopReason() == JobParameters.STOP_REASON_CONSTRAINT_CONNECTIVITY
                            ? "network" : "cancelled");
        }
        return false;
    }

    @Override public void onNetworkChanged(JobParameters params) {
        if (active != null && active.generation == params.getExtras().getLong(GENERATION)
                && !active.network.equals(params.getNetwork())) {
            active.error = "network";
            active.transfer.cancel();
        }
    }

    private final class Download implements Runnable {
        final JobParameters params;
        final Network network;
        final long generation;
        final UpdateRelease release;
        final UpdateTransfer transfer;
        String error;
        long lastReport;

        Download(JobParameters params, long generation, UpdateRelease release, long duration) {
            this.params = params;
            this.network = params.getNetwork();
            this.generation = generation;
            this.release = release;
            this.transfer = new UpdateTransfer(duration);
        }

        @Override public void run() {
            File file = partial(UpdateDownloadJob.this, generation);
            String outcome = null;
            try (UpdateTransfer budget = transfer) {
                try {
                    budget.check();
                    download(file);
                    budget.check();
                    UpdateVerifier.verify(UpdateDownloadJob.this, file, release);
                    budget.check();
                } catch (IOException failure) {
                    budget.check();
                    throw failure;
                }
            } catch (IOException failure) {
                outcome = UpdateFailure.code(failure);
            } catch (RuntimeException failure) {
                outcome = "network";
            }
            if (outcome != null) file.delete();
            String result = outcome;
            main.post(() -> {
                if (active != this) return;
                active = null;
                UpdateCoordinator.get(UpdateDownloadJob.this).downloadFinished(
                        generation, error == null ? result : error);
                jobFinished(params, false);
            });
        }

        private void download(File file) throws IOException {
            File directory = file.getParentFile();
            if ((!directory.isDirectory() && !directory.mkdirs()) || directory.getUsableSpace() < release.bytes) {
                throw new UpdateFailure("space");
            }
            try (InputStream input = UpdateSource.open(UpdateDownloadJob.this, network, release.assetId, transfer);
                 FileOutputStream output = openOutput(file)) {
                UpdateTransfer.copy(input, output, release, transfer, this::report);
                try { output.getFD().sync(); }
                catch (IOException full) { throw new UpdateFailure("space"); }
            }
        }

        private FileOutputStream openOutput(File file) throws IOException {
            try { return new FileOutputStream(file); }
            catch (IOException unavailable) { throw new UpdateFailure("space"); }
        }

        private void report(long bytes) {
            long now = SystemClock.elapsedRealtime();
            if (now - lastReport < 500 && bytes < release.bytes) return;
            lastReport = now;
            main.post(() -> {
                if (active != this) return;
                UpdateCoordinator.get(UpdateDownloadJob.this).downloadProgress(generation, bytes);
                try {
                    notifyProgress(bytes);
                } catch (RuntimeException denied) {
                    error = "notification";
                    transfer.cancel();
                }
            });
        }

        private void notifyProgress(long bytes) {
            int flags = PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE;
            PendingIntent open = PendingIntent.getActivity(UpdateDownloadJob.this, NOTICE,
                    new Intent(UpdateDownloadJob.this, MainActivity.class).setAction(ACTION_ABOUT), flags);
            PendingIntent cancel = PendingIntent.getBroadcast(UpdateDownloadJob.this, NOTICE,
                    new Intent(UpdateDownloadJob.this, CancelReceiver.class)
                            .setAction("cancel-update-" + generation).putExtra(GENERATION, generation), flags);
            int percent = (int) (100 * bytes / release.bytes);
            Notification notification = new Notification.Builder(UpdateDownloadJob.this, CHANNEL)
                    .setSmallIcon(android.R.drawable.stat_sys_download)
                    .setContentTitle("Mobile Use 控制 · " + release.tag)
                    .setContentText(percent == 100 ? "正在校验安装包" : "正在下载更新 · " + percent + "%")
                    .setContentIntent(open)
                    .setProgress(100, percent, percent == 100)
                    .setOngoing(true).setOnlyAlertOnce(true)
                    .addAction(new Notification.Action.Builder(Icon.createWithResource(
                            UpdateDownloadJob.this, android.R.drawable.ic_menu_close_clear_cancel),
                            "取消下载", cancel).build())
                    .build();
            setNotification(params, NOTICE, notification, JOB_END_NOTIFICATION_POLICY_REMOVE);
        }
    }
}
