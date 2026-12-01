package com.mobileuse.vnext.probe;

import android.app.Activity;
import android.os.Bundle;
import android.os.Handler;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.widget.ScrollView;
import android.widget.TextView;

import rikka.shizuku.Shizuku;

/**
 * Minimal probe screen. It shows the live stage list, starts one self-contained
 * run on a background thread and registers the Shizuku permission result
 * listener the runner waits on. The read-only result page (19884) is started
 * once per app process by {@link ProbeResultServer}.
 */
public final class ProbeActivity extends Activity {

    static volatile ProbeReport latest;

    private final Handler handler = new Handler();
    private ProbeRunner runner;
    private TextView statusView;

    private final Runnable refresh = new Runnable() {
        @Override
        public void run() {
            ProbeReport report = latest;
            TextView view = statusView;
            if (report != null && view != null) {
                view.setText(report.screenText());
            }
            handler.postDelayed(this, 500);
        }
    };

    private final Shizuku.OnRequestPermissionResultListener permissionListener =
            new Shizuku.OnRequestPermissionResultListener() {
                @Override
                public void onRequestPermissionResult(int requestCode, int grantResult) {
                    ProbeRunner current = runner;
                    if (current != null) {
                        current.onPermissionResult(requestCode, grantResult);
                    }
                }
            };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);

        ScrollView scroll = new ScrollView(this);
        statusView = new TextView(this);
        statusView.setTextSize(12f);
        statusView.setPadding(24, 24, 24, 24);
        statusView.setText("probe: starting");
        scroll.addView(statusView, new ViewGroup.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        setContentView(scroll);

        ProbeReport report = new ProbeReport();
        latest = report;
        ProbeResultServer.ensureStarted(report);

        try {
            Shizuku.addRequestPermissionResultListener(permissionListener);
        } catch (Throwable ignored) {
            // The run reports a missing binder; the listener is not required to start.
        }

        runner = new ProbeRunner(this, report);
        Thread thread = new Thread(runner, "probe-runner");
        thread.setDaemon(true);
        thread.start();
        handler.post(refresh);
    }

    @Override
    protected void onDestroy() {
        handler.removeCallbacks(refresh);
        try {
            Shizuku.removeRequestPermissionResultListener(permissionListener);
        } catch (Throwable ignored) {
            // Registration may never have succeeded.
        }
        super.onDestroy();
    }
}