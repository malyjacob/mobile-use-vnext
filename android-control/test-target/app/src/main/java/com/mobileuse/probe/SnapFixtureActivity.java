package com.mobileuse.probe;

import android.app.Activity;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.ActivityInfo;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Rect;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.view.accessibility.AccessibilityNodeInfo;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.TextView;

/** Synthetic pixel and hierarchy oracle. All sizes here are logical display pixels. */
public final class SnapFixtureActivity extends Activity {
    private static final String ACTION = "com.mobileuse.probe.SNAP_SCENE";
    private static final int[] COLORS = {Color.RED, Color.GREEN, Color.BLUE, Color.YELLOW, Color.MAGENTA};
    private final Driver driver = new Driver(this);
    private FrameLayout stage;
    private FrameLayout card;
    private TextView title, price, order;
    private final View[] edges = new View[8];
    private View group;
    private int taps;

    // A receiver exists only during the controlled activity's lifetime. Check
    // both the display and task, including for delayed orientation changes.
    static final class Driver extends BroadcastReceiver {
        private final Activity owner;
        Driver(Activity activity) { owner = activity; }
        void listen() {
            owner.registerReceiver(this, new IntentFilter(ACTION), "android.permission.DUMP",
                    null, Context.RECEIVER_EXPORTED);
        }
        @Override public void onReceive(Context ctx, Intent intent) {
            if (!ACTION.equals(intent.getAction()) || owner.isFinishing() || !owner.hasWindowFocus()
                    || owner.getDisplay() == null || owner.getDisplay().getDisplayId() <= 0
                    || owner.getDisplay().getDisplayId() != intent.getIntExtra("display", -1)
                    || owner.getTaskId() != intent.getIntExtra("task", -1)) return;
            String mode = intent.getStringExtra("mode");
            if (mode == null) return;
            if (owner instanceof SnapFixtureActivity) {
                SnapFixtureActivity scene = (SnapFixtureActivity) owner;
                if (!scene.apply(mode)) return;
                setResultData(scene.report());
            } else if ("decoration".equals(mode)) {
                owner.startActivity(new Intent(owner, DecorationActivity.class));
            } else if ("open".equals(mode)) {
                owner.startActivity(new Intent(owner, SnapFixtureActivity.class));
                setResultData("SNAP_OPEN");
            } else return;
            setResultCode(170);
        }
    }

    @Override protected void onStart() {
        super.onStart();
        driver.listen();
    }

    @Override protected void onStop() {
        unregisterReceiver(driver);
        super.onStop();
    }

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_PORTRAIT);
        getWindow().setDecorFitsSystemWindows(false);
        stage = new FrameLayout(this);
        stage.setClipChildren(false);
        stage.setBackgroundColor(Color.BLACK);
        setContentView(stage);
        getWindow().getInsetsController().hide(WindowInsets.Type.systemBars());
        add(stage, text("SNAP_SCENE"), 160, 120, 310, 55);

        // The accessible parent is inset inside its visual layout. The title
        // overlaps its left edge by 20 px, the decoration overshoots by 80 px.
        card = new FrameLayout(this) {
            @Override public void onInitializeAccessibilityNodeInfo(AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(info);
                int[] xy = location(this);
                info.setBoundsInScreen(new Rect(xy[0]+20, xy[1], xy[0]+420, xy[1]+200));
            }
        };
        card.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        card.setOnClickListener(v -> taps++);
        card.setBackgroundColor(Color.DKGRAY);
        add(stage, card, 200, 320, 500, 200);
        ImageView oversized = new ImageView(this);
        oversized.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        oversized.setBackgroundColor(Color.MAGENTA);
        add(card, oversized, 380, 0, 120, 200);
        title = text("iPhone 15 Pro");
        title.setBackgroundColor(Color.GREEN);
        title.setPadding(28, 0, 0, 0);
        title.setTextColor(Color.BLACK);
        add(card, title, 0, 25, 260, 50);
        price = text("¥3999");
        add(card, price, 30, 78, 180, 46);
        order = text("12345");
        add(card, order, 30, 126, 180, 46);
        for (int k = 0; k < 4; k++) {
            View mark = new View(this);
            mark.setBackgroundColor(COLORS[k]);
            mark.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            add(card, mark, k % 2 == 0 ? 22 : 390, k < 2 ? 0 : 176, 26, 24);
        }
        FrameLayout parent = new FrameLayout(this);
        group = parent;
        parent.setContentDescription("SNAP_GROUP");
        parent.setBackgroundColor(Color.BLUE);
        parent.setOnClickListener(v -> taps++);
        add(stage, parent, 200, 610, 360, 140);
        TextView child = text("SNAP_CHILD");
        child.setOnClickListener(v -> taps++);
        add(parent, child, 20, 30, 230, 70);
        for (int i = 0; i < edges.length; i++) {
            View v = new View(this) {
                @Override protected void onDraw(Canvas canvas) {
                    Paint paint = new Paint();
                    for (int k = 0; k < 4; k++) {
                        int x = (k % 2) * 80, y = (k / 2) * 80;
                        paint.setColor(COLORS[k]);
                        canvas.drawRect(x, y, x+80, y+80, paint);
                    }
                }
            };
            v.setContentDescription("SNAP_EDGE_" + i);
            v.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
            edges[i] = v;
            add(stage, v, 0, 0, 160, 160);
        }
        View bands = new View(this) {
            @Override protected void onDraw(Canvas canvas) {
                Paint paint = new Paint();
                int[] centers = {10, 35, 50, 65, 90};
                for (int i = 0; i < centers.length; i++) {
                    int x = getWidth()*8/10, y = getHeight()*centers[i]/100;
                    paint.setColor(COLORS[i]);
                    canvas.drawRect(x-32, y-32, x+32, y+32, paint);
                }
            }
        };
        bands.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        stage.addView(bands, new FrameLayout.LayoutParams(-1,-1));
        stage.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob) -> {
            int[] xs = {-48,(r-l)/2-80,r-l-112};
            int[] ys = {-48,(b-t)/2-80,b-t-112};
            int i = 0;
            for (int y : ys) for (int x : xs) {
                if (x == xs[1] && y == ys[1]) continue;
                edges[i].setTranslationX(x);
                edges[i++].setTranslationY(y);
            }
        });
    }

    private static int[] location(View v) {
        int[] p = new int[2];
        v.getLocationOnScreen(p);
        return p;
    }

    private static void add(FrameLayout parent, View v, int x, int y, int w, int h) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(w, h, Gravity.LEFT | Gravity.TOP);
        lp.leftMargin = x;
        lp.topMargin = y;
        parent.addView(v, lp);
    }

    private TextView text(String value) {
        TextView v = new TextView(this);
        v.setText(value);
        v.setTextSize(android.util.TypedValue.COMPLEX_UNIT_PX, 25);
        v.setTextColor(Color.WHITE);
        v.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        return v;
    }

    private boolean apply(String mode) {
        switch (mode) {
            case "open":
            case "report": return true;
            case "landscape": setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE); return true;
            case "reverse": setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_REVERSE_LANDSCAPE); return true;
            case "portraitLater":
                stage.postDelayed(() -> {
                    if (hasWindowFocus() && !isFinishing())
                        setRequestedOrientation(ActivityInfo.SCREEN_ORIENTATION_PORTRAIT);
                }, 1300);
                return true;
            case "base": case "move20": case "move21": case "price": case "model": case "order":
                card.setTranslationX("move20".equals(mode) ? 20 : "move21".equals(mode) ? 21 : 0);
                title.setText("model".equals(mode) ? "iPhone 16 Pro" : "iPhone 15 Pro");
                price.setText("price".equals(mode) ? "¥3899" : "¥3999");
                order.setText("order".equals(mode) ? "67890" : "12345");
                return true;
            default: return false;
        }
    }

    private static void appendBox(StringBuilder out, View v) {
        int[] xy = location(v);
        out.append(',').append(xy[0]).append(',').append(xy[1])
                .append(',').append(v.getWidth()).append(',').append(v.getHeight());
    }

    private String report() {
        StringBuilder out = new StringBuilder("SNAP_LAYOUT,").append(taps)
                .append(',').append(getDisplay().getRotation());
        appendBox(out, stage);
        appendBox(out, card);
        appendBox(out, title);
        appendBox(out, group);
        for (View edge : edges) appendBox(out, edge);
        return out.toString();
    }
}
