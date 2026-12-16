package com.mobileuse.probe;

import android.app.Activity;
import android.app.Dialog;
import android.os.Bundle;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

/** Isolated, reset-on-launch touch routing fixture. All offsets are physical pixels. */
public final class RefIntentActivity extends Activity {
    private int front, back, taps, other;
    private TextView counters;

    private void report() {
        counters.setText("counts " + front + " " + back + " " + taps + " " + other);
    }

    private <T extends View> T place(FrameLayout parent, T child, int x, int y, int w, int h) {
        FrameLayout.LayoutParams layout = new FrameLayout.LayoutParams(w, h);
        layout.leftMargin = x;
        layout.topMargin = y;
        child.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        parent.addView(child, layout);
        return child;
    }

    private TextView label(FrameLayout parent, String text, int x, int y, int w, int h) {
        TextView view = place(parent, new TextView(this), x, y, w, h);
        view.setText(text);
        return view;
    }

    private ScrollView list(FrameLayout parent, String name, int x, int y, int w, int h) {
        ScrollView scroll = place(parent, new ScrollView(this), x, y, w, h);
        scroll.setContentDescription(name);
        scroll.setBackgroundColor(0xffe6f1ff);
        LinearLayout items = new LinearLayout(this);
        items.setOrientation("axis".equals(name) ? LinearLayout.HORIZONTAL : LinearLayout.VERTICAL);
        items.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        for (int i = 0; i < ("axis".equals(name) ? 3 : 60); i++) {
            TextView row = new TextView(this);
            row.setText(name + " row " + i);
            items.addView(row, "axis".equals(name) ? w / 3 : ViewGroup.LayoutParams.MATCH_PARENT,
                    "axis".equals(name) ? h * 4 : 140);
        }
        scroll.addView(items);
        scroll.setOnScrollChangeListener((v, sx, sy, oldX, oldY) -> {
            if ("background".equals(name)) back = sy;
            else if ("strip".equals(name)) other = sy;
            else front = sy;
            report();
        });
        return scroll;
    }

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        FrameLayout root = new FrameLayout(this);
        setContentView(root);
        String scene = getIntent().getStringExtra("scene");
        root.post(() -> setup(root, scene));
    }

    private void setup(FrameLayout root, String scene) {
        int w = root.getWidth(), h = root.getHeight() - 380;
        counters = label(root, "", 0, 100, w, 120);
        report();
        FrameLayout area = place(root, new FrameLayout(this) {
            @Override public CharSequence getAccessibilityClassName() {
                return "drawer".equals(scene) ? "androidx.drawerlayout.widget.DrawerLayout"
                        : super.getAccessibilityClassName();
            }
        }, 0, 230, w, h);
        switch (scene) {
            case "drawer":
                list(area, "background", 0, 0, w, h);
                int width = w * 4 / 5;
                FrameLayout panel = place(area, new FrameLayout(this), 0, 0, width, h);
                panel.setContentDescription("panel");
                label(panel, "heading", 0, 0, width, 150);
                list(panel, "drawer", 0, 150, width, h - 150);
                break;
            case "side":
                list(area, scene, 0, 0, w, h);
                for (int i = 1; i <= 3; i++) list(area, "strip", w * i / 4 - 40, 0, 80, h);
                break;
            case "step":
            case "axis":
            case "list":
                list(area, scene, 0, 0, w, "step".equals(scene) ? 200 : h);
                break;
            default:
                FrameLayout card = place(area, new FrameLayout(this), 0, 0, w, 300);
                card.setContentDescription("card");
                card.setOnClickListener(v -> { taps++; report(); });
                if ("passive".equals(scene)) {
                    label(card, "title", 0, 0, w, 300);
                    label(card, "subtitle", 0, 0, w, 300);
                    FrameLayout peer = place(area, new FrameLayout(this), 0, 0, w, 300);
                    peer.setContentDescription("caption");
                    label(peer, "external", 0, 0, w, 300);
                } else if ("blocked".equals(scene) || "partial".equals(scene)) {
                    label(area, "cover", 0, 0, "partial".equals(scene) ? w * 2 / 3 : w, 300)
                            .setOnClickListener(v -> { other++; report(); });
                } else if ("dialog".equals(scene)) {
                    Dialog dialog = new Dialog(this);
                    TextView cover = new TextView(this);
                    cover.setText("dialog cover");
                    cover.setOnClickListener(v -> { other++; report(); });
                    dialog.setContentView(cover);
                    android.view.Window window = dialog.getWindow();
                    window.addFlags(android.view.WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
                            | android.view.WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL);
                    window.setBackgroundDrawable(new android.graphics.drawable.ColorDrawable(0xffeeeeee));
                    window.setGravity(android.view.Gravity.TOP);
                    android.view.WindowManager.LayoutParams params = window.getAttributes();
                    params.y = 220;
                    window.setAttributes(params);
                    dialog.show();
                    window.setLayout(w, 360);
                }
        }
    }
}
