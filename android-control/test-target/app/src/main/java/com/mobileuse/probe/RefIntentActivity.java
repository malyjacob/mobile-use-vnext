package com.mobileuse.probe;

import android.app.Activity;
import android.app.Dialog;
import android.os.Bundle;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Switch;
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

    // All three cards have the same cover and title geometry. Only A has
    // just one native action inside the cover, away from its caption.
    private void coverCard(FrameLayout area, String name, int x, int y, int size) {
        FrameLayout card = place(area, new FrameLayout(this), x, y, size, size + size / 3);
        boolean positive = "A".equals(name);
        card.setOnClickListener(v -> {
            if (positive) front++; else other++;
            report();
        });
        ImageView cover = place(card, new ImageView(this), 0, 0, size, size);
        cover.setBackgroundColor(0xffd9e4f3);
        label(card, "Cover " + name, 0, 0, size, size / 3);
        int edge = size / 5, inset = size / 32, far = size - edge - inset;
        boolean besideTitle = "C".equals(name);
        int controlY = besideTitle ? size + inset : far;
        View corner = place(card, new View(this), far, controlY, edge, edge);
        corner.setBackgroundColor(0xff326397);
        corner.setOnClickListener(v -> {
            if (positive) back++; else other++;
            report();
        });
        if ("B".equals(name)) {
            View second = place(card, new View(this), inset, far, edge, edge);
            second.setBackgroundColor(0xff326397);
            second.setOnClickListener(v -> { other++; report(); });
        }
        label(card, "Title " + name, 0, size, besideTitle ? far : size, size / 3);
    }

    private void resourcePair(FrameLayout area, int x, int width, String text, int outerId, int innerId) {
        FrameLayout outer = place(area, new FrameLayout(this), x, 0, width, 360);
        outer.setId(outerId);
        outer.setBackgroundColor(0xffd9e4f3);
        outer.setOnClickListener(v -> { front++; report(); });
        FrameLayout inner = place(outer, new FrameLayout(this), 36, 36, width - 72, 288);
        inner.setId(innerId);
        inner.setBackgroundColor(0xffedf4fe);
        inner.setOnClickListener(v -> { back++; report(); });
        label(inner, text, 0, 0, width - 72, 144);
        label(inner, "操作", 0, 144, width - 72, 144)
                .setOnClickListener(v -> { taps++; report(); });
    }

    private void delayedSearch(FrameLayout area, int w) {
        Button open = place(area, new Button(this), 24, 0, w - 48, 180);
        open.setAllCaps(false);
        open.setText("Open Search");
        TextView loading = label(area, "Loading", 24, 200, w - 48, 180);
        loading.setVisibility(View.GONE);
        EditText search = place(area, new EditText(this), 24, 200, w - 48, 180);
        search.setHint("Search");
        search.setVisibility(View.GONE);
        open.setOnClickListener(v -> {
            taps++;
            report();
            if (taps != 1) return;
            loading.setVisibility(View.VISIBLE);
            open.postDelayed(() -> {
                loading.setVisibility(View.GONE);
                search.setVisibility(View.VISIBLE);
            }, 1800);
        });
    }

    private void deltaList(FrameLayout area, int w, int h) {
        // Keep all old rows and the control fixed when the group appears.
        int step = h / 16;
        FrameLayout items = place(area, new FrameLayout(this), 0, step * 2, w, step * 14);
        items.setContentDescription("Stable list");
        TextView first = label(items, "Item 1", 0, 0, w, step);
        for (int i = 1; i < 12; i++) {
            label(items, "Item " + (i + 1), 0, step * i, w, step);
        }
        FrameLayout extra = place(items, new FrameLayout(this), 0, step * 12, w, step * 2);
        extra.setContentDescription("New group");
        label(extra, "New action", 0, 0, w, step * 2).setOnClickListener(v -> { other++; report(); });
        extra.setVisibility(View.GONE);
        TextView toggle = label(area, "Toggle", 0, 0, w, step * 2);
        toggle.setBackgroundColor(0xffd9e4f3);
        toggle.setOnClickListener(v -> {
            first.setSelected(!first.isSelected());
            extra.setVisibility(View.VISIBLE);
        });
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
            case "act_wait":
                delayedSearch(area, w);
                break;
            case "switches":
                // Same accessible name, different public checked states.
                for (int i = 0; i < 2; i++) {
                    Switch control = place(area, new Switch(this), 24, i * 200, w - 48, 160);
                    control.setText("Updates");
                    control.setChecked(i == 1);
                }
                break;
            case "card":
                int side = Math.min(w * 43 / 100, h * 3 / 10);
                coverCard(area, "A", w / 20, 0, side);
                coverCard(area, "B", w / 2, 0, side);
                coverCard(area, "C", w / 20, h / 2, side);
                break;
            case "resource":
                resourcePair(area, 0, w / 2 - 8, "城市漫步",
                        R.id.resource_outer_words, R.id.resource_inner_words);
                resourcePair(area, w / 2 + 8, w / 2 - 8, "03:42",
                        R.id.resource_outer_time, R.id.resource_inner_time);
                FrameLayout number = place(area, new FrameLayout(this), 0, 400, w / 2, 150);
                number.setId(R.id.resource_number);
                number.setOnClickListener(v -> { other++; report(); });
                label(number, "28", 0, 0, w / 2, 150);
                break;
            case "delta":
                deltaList(area, w, h);
                break;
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
