package com.mobileuse.probe;

import android.app.Activity;
import android.os.Bundle;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.TextView;
import android.util.TypedValue;

// Small absolute cells keep the entire sample on the virtual display at once.
public final class DecorationActivity extends Activity {
    private FrameLayout stage, marks, digits;
    private TextView counter;
    private int taps;

    private static void add(FrameLayout parent, View v, int x, int y, int w, int h) {
        FrameLayout.LayoutParams p = new FrameLayout.LayoutParams(w, h);
        p.leftMargin = x;
        p.topMargin = y;
        parent.addView(v, p);
    }

    private TextView label(FrameLayout parent, String text, int x, int y, int width) {
        TextView v = new TextView(this);
        v.setTextSize(TypedValue.COMPLEX_UNIT_PX, 13);
        v.setText(text);
        v.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        add(parent, v, x, y, width, 36);
        return v;
    }

    private void count(String name) {
        counter.setText(name + (++taps));
    }

    private void fillMarks(int n) {
        marks.removeAllViews();
        for (int i = 0; i < n; i++) {
            label(marks, "GJ#MR7FJ", i % 6 * 96, i / 6 * 40, 88);
        }
    }

    private void wheel(int offset, boolean broken) {
        digits.removeAllViews();
        for (int i = 0; i < 100; i++) {
            int d = (offset + i + (broken && i == 68 ? 1 : 0)) % 10;
            label(digits, Integer.toString(d), i % 20 * 30, i / 20 * 40, 28);
        }
    }

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        stage = new FrameLayout(this);
        setContentView(stage);
        counter = label(stage, "READY", 32, 128, 200);
        marks = new FrameLayout(this);
        add(stage, marks, 32, 180, 600, 370);
        marks.setOnClickListener(v -> count("CONTAINER"));
        fillMarks(52);
        // Accessibility sorts by position. The last cell is inside the
        // bounding box but follows all 52 or 53 labels in reading order.
        label(marks, "GAP", 484, 320, 70).setOnClickListener(v -> count("GAP"));
        digits = new FrameLayout(this);
        add(stage, digits, 32, 560, 600, 210);
        wheel(0, false);
        for (int i = 0; i < 8; i++) {
            label(stage, "FIXED", 32 + i * 70, 790, 66).setId(R.id.fixed_label);
        }
        label(stage, "MORE", 32, 850, 100).setOnClickListener(v -> {
            View gap = marks.getChildAt(marks.getChildCount() - 1);
            fillMarks(53);
            add(marks, gap, 484, 320, 70, 36);
        });
        label(stage, "SHIFT", 145, 850, 100).setOnClickListener(v -> wheel(3, false));
        label(stage, "BREAK", 258, 850, 100).setOnClickListener(v -> wheel(3, true));
        label(stage, "SIDE", 371, 850, 100).setOnClickListener(v -> count("SIDE"));
        for (int i = 0; i < 2; i++) {
            View v = new View(this);
            v.setId(i == 0 ? R.id.obfuscated : R.id.normal_control);
            v.setBackgroundColor(0xff5588aa);
            v.setOnClickListener(button -> count("EMPTY"));
            add(stage, v, 32 + i * 150, 930, 120, 80);
        }
    }
}
