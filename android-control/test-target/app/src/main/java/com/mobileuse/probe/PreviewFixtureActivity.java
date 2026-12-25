package com.mobileuse.probe;

import android.app.Activity;
import android.graphics.Color;
import android.os.Bundle;
import android.view.Gravity;
import android.widget.TextView;

/** Static, high-contrast page. A delayed close needs no input or further observation. */
public final class PreviewFixtureActivity extends Activity {
    private TextView page;
    private final Runnable close = this::finishAndRemoveTask;

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        page = new TextView(this);
        boolean black = getIntent().getBooleanExtra("black", false);
        page.setBackgroundColor(black ? Color.BLACK : 0xff00665a);
        page.setGravity(Gravity.CENTER);
        page.setTextColor(Color.WHITE);
        page.setTextSize(22);
        if (!black) page.setText("PREVIEW FIXTURE");
        page.setContentDescription("Static preview test");
        setContentView(page);
        int delay = getIntent().getIntExtra("exit_ms", 0);
        if (delay >= 1000 && delay <= 60000 && getDisplay().getDisplayId() != 0) {
            page.postDelayed(close, delay);
        }
    }

    @Override protected void onDestroy() {
        page.removeCallbacks(close);
        super.onDestroy();
    }
}
