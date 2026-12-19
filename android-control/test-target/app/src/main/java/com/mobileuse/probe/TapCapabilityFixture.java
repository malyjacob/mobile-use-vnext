package com.mobileuse.probe;

import android.app.Activity;
import android.graphics.Color;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.accessibility.AccessibilityNodeInfo;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.PopupWindow;
import android.widget.TextView;

/**
 * A touch oracle for the verification APK only. Re-rendering resets every counter.
 * Screen DOWN, delivered UP/click, accessibility invocation and editor mutations
 * are independent. No listener dispatches a second input or starts another app.
 */
final class TapCapabilityFixture {
    private static final int YES = View.IMPORTANT_FOR_ACCESSIBILITY_YES;
    private static final int NO = View.IMPORTANT_FOR_ACCESSIBILITY_NO;
    private static final AccessibilityNodeInfo.AccessibilityAction CLICK =
            AccessibilityNodeInfo.AccessibilityAction.ACTION_CLICK;
    private final Activity activity;
    private final String variant;
    private final int shortSide;
    private final FrameLayout screen;
    private TextView counter;
    private int downs, hits, actions, writes, transitions;
    private String last = "none";
    private PopupWindow popup;
    private boolean closed;

    TapCapabilityFixture(Activity owner, String name) {
        activity = owner;
        variant = name == null ? "main" : name;
        android.graphics.Rect r = owner.getWindowManager().getCurrentWindowMetrics().getBounds();
        shortSide = Math.min(r.width(), r.height());
        screen = new FrameLayout(owner) {
            @Override public boolean dispatchTouchEvent(MotionEvent event) {
                if (event.getActionMasked() == MotionEvent.ACTION_DOWN) {
                    downs++;
                    update();
                }
                return super.dispatchTouchEvent(event);
            }
        };
        screen.setBackgroundColor(Color.WHITE);
        screen.setFocusableInTouchMode(true);
        screen.setImportantForAccessibility(YES);
    }

    void close() {
        closed = true;
        if (popup != null) popup.dismiss();
    }

    void render() {
        counter = label(R.id.tap_counter, "");
        counter.setTextSize(TypedValue.COMPLEX_UNIT_PX, px(24));
        put(screen, counter, 20, 45, 960, 72);
        update();
        switch (variant) {
            case "list":
            case "unanchored":
            case "still":
                list();
                break;
            case "large":
                grid();
                break;
            case "delegate":
            case "overlap":
            case "cover":
                overlap();
                break;
            case "submit":
            case "submit_lost":
            case "submit_restore":
            case "password":
                form();
                break;
            default:
                main();
        }
        activity.setContentView(screen);
        screen.requestFocus();
    }

    private void update() {
        counter.setText("down " + downs + " hit " + hits + " last " + last
                + " a11y " + actions + " writes " + writes + " flip " + transitions);
    }

    private void hit(String name) {
        last = name;
        hits++;
        update();
    }

    // All dimensions in thousandths of the shorter screen side.
    private int px(int units) { return (shortSide * units + 500) / 1000; }

    private void put(FrameLayout parent, View v, int x, int y, int w, int h) {
        FrameLayout.LayoutParams params = new FrameLayout.LayoutParams(px(w), px(h));
        params.leftMargin = px(x);
        params.topMargin = px(y);
        parent.addView(v, params);
    }

    private TextView label(int id, String text) {
        TextView view = new TextView(activity);
        view.setId(id);
        view.setText(text);
        view.setTextSize(TypedValue.COMPLEX_UNIT_PX, px(31));
        view.setTextColor(Color.rgb(25, 52, 77));
        view.setSingleLine();
        view.setGravity(Gravity.CENTER);
        view.setImportantForAccessibility(YES);
        return view;
    }

    private FrameLayout box(int id) {
        FrameLayout v = new FrameLayout(activity);
        v.setId(id);
        v.setBackgroundColor(Color.rgb(229, 242, 255));
        v.setImportantForAccessibility(YES);
        return v;
    }

    private Button button(int id, String name) {
        Button v = new Button(activity);
        v.setId(id);
        v.setText(name);
        v.setTextSize(TypedValue.COMPLEX_UNIT_PX, px(30));
        v.setAllCaps(false);
        v.setOnClickListener(ignored -> hit(name));
        return v;
    }

    private void touch(View view, String name) {
        view.setOnTouchListener((ignored, event) -> {
            if (event.getActionMasked() == MotionEvent.ACTION_UP) hit(name);
            return true;
        });
    }

    private void expose(View view, boolean clickable, boolean action) {
        view.setAccessibilityDelegate(new View.AccessibilityDelegate() {
            @Override public void onInitializeAccessibilityNodeInfo(View v, AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(v, info);
                info.setClickable(clickable);
                if (action) info.addAction(CLICK);
                else info.removeAction(CLICK);
            }

            @Override public boolean performAccessibilityAction(View v, int id, android.os.Bundle args) {
                if (id == AccessibilityNodeInfo.ACTION_CLICK) {
                    actions++;
                    update();
                    return true;
                }
                return super.performAccessibilityAction(v, id, args);
            }
        });
    }

    private void main() {
        Button stable = button(R.id.tap_stable, "Stable");
        expose(stable, !variant.equals("declared"), !variant.equals("minus"));
        put(screen, stable, 30, 130, 290, 110);
        Button minus = button(R.id.tap_minus, "Minus");
        expose(minus, true, false);
        put(screen, minus, 350, 130, 290, 110);
        Button disabled = button(R.id.tap_disabled, "Disabled");
        disabled.setEnabled(false);
        put(screen, disabled, 670, 130, 290, 110);

        FrameLayout parent = box(R.id.tap_parent);
        parent.setOnClickListener(v -> hit("Parent"));
        put(parent, label(View.NO_ID, "Parent"), 5, 0, 270, 130);
        TextView child = label(R.id.tap_child, "Child");
        child.setBackgroundColor(Color.rgb(174, 217, 255));
        touch(child, "Child");
        expose(child, false, !variant.equals("child_lost"));
        put(parent, child, 375, 10, 240, 110);
        put(screen, parent, 30, 260, 640, 130);
        TextView ghost = label(R.id.tap_ghost, "Ghost");
        expose(ghost, false, true);
        put(screen, ghost, 710, 260, 250, 130);

        FrameLayout group = box(R.id.tap_group);
        group.setBackgroundColor(Color.WHITE);
        boolean alternate = variant.equals("swap");
        boolean important = !variant.equals("group") && !variant.equals("group_lost");
        boolean third = !variant.equals("solo") && !variant.equals("group_lost");
        FrameLayout left = pair(R.id.tap_left, "Left", important);
        touch(left, "Left");
        put(group, left, 0, 0, 230, 120);
        FrameLayout mid = pair(alternate ? R.id.tap_other_mid : R.id.tap_mid, "Middle", true);
        mid.setOnClickListener(v -> hit("Middle"));
        put(group, mid, 270, 0, 230, 120);
        FrameLayout right = pair(alternate ? R.id.tap_other_right : R.id.tap_right, "Right", true);
        if (third) right.setOnClickListener(v -> hit("Right"));
        else right.setImportantForAccessibility(NO);
        put(group, right, 540, 0, 230, 120);
        put(screen, group, 100, 430, 790, 130);
        FrameLayout unit = pair(R.id.tap_isolated, "Alone", !variant.equals("unimportant"));
        if (!variant.equals("twin")) touch(unit, "Alone");
        put(screen, unit, 100, 620, 230, 120);
        TextView plain = label(R.id.tap_passive, "Plain");
        put(screen, plain, 420, 625, 240, 110);
        TextView unreported = label(R.id.tap_face, "TouchOnly");
        touch(unreported, "TouchOnly");
        put(screen, unreported, 690, 625, 270, 110);
        for (int i = 0; i < 8; i++) {
            put(screen, label(View.NO_ID, "Stable detail " + (i + 1)), 30, 795 + 65 * i, 930, 60);
        }
    }

    private FrameLayout pair(int id, String text, boolean important) {
        FrameLayout outer = box(id);
        outer.setImportantForAccessibility(important ? YES : NO);
        FrameLayout inner = box(View.NO_ID);
        inner.setImportantForAccessibility(NO);
        ImageView image = new ImageView(activity);
        image.setImportantForAccessibility(NO);
        image.setImageResource(android.R.drawable.ic_menu_info_details);
        put(inner, image, 8, 20, 70, 80);
        put(inner, label(View.NO_ID, text), 86, 13, 140, 94);
        put(outer, inner, 0, 0, 230, 120);
        return outer;
    }


    // A direct-child scrolling panel. A ScrollView with an extra column would
    // put the three rows under a different, non-scrolling accessibility parent.
    private final class Rows extends FrameLayout {
        private float start;
        private int origin;
        Rows() {
            super(activity);
            setId(R.id.tap_list);
            setImportantForAccessibility(YES);
        }

        @Override public boolean canScrollVertically(int direction) {
            if (variant.equals("still")) return false;
            return direction < 0 ? getScrollY() > 0 : getScrollY() < px(620);
        }

        @Override public boolean onInterceptTouchEvent(MotionEvent e) {
            if (e.getActionMasked() == MotionEvent.ACTION_DOWN) {
                start = e.getY();
                origin = getScrollY();
            }
            return !variant.equals("still") && e.getActionMasked() == MotionEvent.ACTION_MOVE
                    && Math.abs(e.getY() - start) > px(15);
        }

        @Override public boolean onTouchEvent(MotionEvent e) {
            if (variant.equals("still")) return false;
            if (e.getActionMasked() == MotionEvent.ACTION_MOVE) {
                scrollTo(0, Math.max(0, Math.min(px(620), origin + Math.round(start - e.getY()))));
            }
            return true;
        }

        @Override public void onInitializeAccessibilityNodeInfo(AccessibilityNodeInfo info) {
            super.onInitializeAccessibilityNodeInfo(info);
            info.setScrollable(canScrollVertically(1) || canScrollVertically(-1));
        }
    }

    private void list() {
        Rows rows = new Rows();
        for (int i = 0; i < 12; i++) {
            String name = "Row" + i;
            int id = i == 0 ? R.id.tap_left : i == 1 ? R.id.tap_mid : i == 2 ? R.id.tap_right : View.NO_ID;
            FrameLayout row = box(id);
            boolean bare = variant.equals("unanchored") && i == 1;
            put(row, label(bare ? View.NO_ID : R.id.tap_row_title, name), 10, 4, 330, 110);
            put(row, label(bare ? View.NO_ID : R.id.tap_row_body, "Value " + i), 390, 4, 440, 110);
            if (i == 1) touch(row, name);
            else row.setOnClickListener(v -> hit(name));
            put(rows, row, 10, 140 * i, 880, 120);
        }
        put(screen, rows, 50, 160, 900, 1060);
    }

    private void grid() {
        for (int i = 0; i < 48; i++) {
            FrameLayout line = box(View.NO_ID);
            for (int j = 0; j < 5; j++) {
                TextView cell = label(View.NO_ID, "Cell " + (i * 5 + j));
                cell.setTextSize(TypedValue.COMPLEX_UNIT_PX, px(16));
                put(line, cell, j * 190, 0, 185, 23);
            }
            put(screen, line, 20, 130 + i * 25, 960, 24);
        }
    }

    private void overlap() {
        FrameLayout around = box(R.id.tap_around);
        if (variant.equals("delegate")) around.setOnClickListener(v -> hit("Around"));
        TextView face = label(R.id.tap_face, "Delegate");
        touch(face, "Delegate");
        expose(face, false, true);
        put(around, face, 0, 0, 420, 130);
        put(screen, around, 40, 155, 420, 130);

        FrameLayout shared = box(View.NO_ID);
        TextView target = label(R.id.tap_child, "");
        touch(target, "Shared");
        expose(target, false, true);
        put(shared, target, 0, 0, 415, 130);
        put(shared, label(R.id.tap_label_layer, "Shared"), 0, 0, 415, 130);
        put(screen, shared, 510, 155, 415, 130);

        FrameLayout parent = box(R.id.tap_parent);
        parent.setOnClickListener(v -> hit("Region"));
        put(parent, label(View.NO_ID, "Region"), 0, 0, 290, 160);
        put(parent, button(R.id.tap_tiny, "Tiny"), 360, 20, 180, 120);
        put(screen, parent, 40, 315, 900, 160);
        put(screen, label(R.id.tap_passive, "Passive"), 40, 490, 900, 115);
        FrameLayout unit = pair(R.id.tap_isolated, "Covered", true);
        touch(unit, "Covered");
        put(screen, unit, 340, 650, 230, 120);
        if (variant.equals("cover")) {
            screen.post(() -> {
                if (closed || !screen.isAttachedToWindow()) return;
                Button cover = button(R.id.tap_cover, "Cover");
                popup = new PopupWindow(cover, px(350), px(220), false);
                popup.setTouchable(true);
                popup.setClippingEnabled(true);
                int[] location = new int[2];
                unit.getLocationInWindow(location);
                popup.showAtLocation(screen, Gravity.TOP | Gravity.LEFT,
                        location[0] - px(55), location[1] - px(45));
            });
        }
    }

    private void form() {
        EditText input = new EditText(activity);
        boolean password = variant.equals("password");
        input.setId(password ? R.id.tap_password : R.id.tap_editor);
        input.setHint("Test field");
        input.setSingleLine();
        input.setInputType(InputType.TYPE_CLASS_TEXT
                | (password ? InputType.TYPE_TEXT_VARIATION_PASSWORD : InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS));
        input.setShowSoftInputOnFocus(false);
        put(screen, input, 35, 170, 610, 140);
        FrameLayout submit = pair(R.id.tap_submit, "Submit", true);
        touch(submit, "Submit");
        put(screen, submit, 700, 180, 230, 120);
        submit.setAccessibilityDelegate(new View.AccessibilityDelegate() {
            @Override public void onInitializeAccessibilityNodeInfo(View view, AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(view, info);
                if (writes == 0) return;
                if (variant.equals("submit_lost") || (variant.equals("submit_restore") && transitions == 0)) {
                    info.addAction(CLICK);
                    if (transitions == 0) {
                        transitions++;
                        view.post(() -> {
                            update();
                            view.sendAccessibilityEvent(
                                    android.view.accessibility.AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
                        });
                    }
                }
            }
        });
        input.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
            @Override public void afterTextChanged(Editable value) {
                writes++;
                update();
                submit.sendAccessibilityEvent(
                        android.view.accessibility.AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
            }
        });
    }
}
