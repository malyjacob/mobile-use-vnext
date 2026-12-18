package com.mobileuse.probe;

import android.animation.ObjectAnimator;
import android.app.Activity;
import android.app.Dialog;
import android.content.Intent;
import android.graphics.Insets;
import android.graphics.drawable.ColorDrawable;
import android.os.Bundle;
import android.text.Editable;
import android.text.TextWatcher;
import android.util.TypedValue;
import android.view.GestureDetector;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.Window;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.view.accessibility.AccessibilityNodeInfo;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.util.LinkedHashMap;
import java.util.Map;

/** Synthetic touch routing fixtures. Each launch owns fresh views and in-memory counters. */
public final class LayerActivity extends Activity {
    private static final int FRONT = 0xffb5eadb;
    private static final int BACK = 0xffcfdcf4;
    private static final int BLOCKER = 0xffffc999;
    private Page page;

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        launch(getIntent());
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        launch(intent);
    }

    private void launch(Intent intent) {
        if (page != null) page.close();
        page = new Page(intent);
        setContentView(page);
    }

    @Override protected void onDestroy() {
        page.close();
        super.onDestroy();
    }

    private final class Page extends FrameLayout {
        final String scene;
        final int delay;
        final boolean equalOrder;
        final Map<String, Integer> metrics = new LinkedHashMap<>();
        TextView counts;
        FrameLayout area;
        int w, h;
        Dialog dialog;
        Runnable flip;
        ObjectAnimator playback;

        Page(Intent intent) {
            super(LayerActivity.this);
            String name = intent.getStringExtra("scene");
            scene = name == null ? "bars" : name;
            equalOrder = intent.getBooleanExtra("equal_order", false);
            delay = Math.max(0, intent.getIntExtra("delay_ms", 3000));
            setFocusableInTouchMode(true);
            requestFocus();
            setBackgroundColor(0xfff8fafc);
        }

        void close() {
            if (flip != null) removeCallbacks(flip);
            if (playback != null) playback.cancel();
            if (dialog != null) dialog.dismiss();
        }

        @Override protected void onSizeChanged(int width, int height, int oldWidth, int oldHeight) {
            super.onSizeChanged(width, height, oldWidth, oldHeight);
            if (width > 0 && height > 0 && area == null) post(this::setup);
        }

        void setup() {
            if (this != page || area != null || !isAttachedToWindow() || isFinishing()) return;
            Insets insets = getRootWindowInsets().getInsets(
                    WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
            int width = getWidth() - insets.left - insets.right;
            int height = getHeight() - insets.top - insets.bottom;
            int header = height / 5;
            int margin = width / 24;
            w = width - 2 * margin;
            h = height - header - margin;
            int left = insets.left + margin;
            TextView title = place(this, new TextView(getContext()), "LayerScene",
                    left, insets.top, w, header / 5);
            counts = place(this, new TextView(getContext()), "LayerCounts",
                    left, insets.top + header / 5, w, header * 4 / 5);
            counts.setAutoSizeTextTypeUniformWithConfiguration(6, 16, 1, TypedValue.COMPLEX_UNIT_SP);
            FrameLayout surface = scene.startsWith("intent_") ? new FrameLayout(getContext()) {
                @Override public void addChildrenForAccessibility(java.util.ArrayList<View> out) {
                    super.addChildrenForAccessibility(out);
                    out.sort(java.util.Comparator.comparingInt(this::indexOfChild));
                }
            } : new FrameLayout(getContext());
            area = place(this, surface, "LayerArea",
                    left, insets.top + header, w, h);
            reset("front_down back_down back_y x y");
            switch (scene) {
                case "intent_scroll":
                case "intent_button":
                case "intent_add":
                case "intent_flip":
                case "intent_strong": intentOverlap(); break;
                case "bars": bars(); break;
                case "overlay":
                case "dialog":
                case "intercept": overlay(); break;
                case "fab_partial":
                case "fab_full":
                case "unordered":
                case "reverse_order":
                case "flip": fab(); break;
                case "long":
                case "scroll":
                case "swipe":
                case "swipe_flip":
                case "gesture":
                case "gesture_flip":
                case "blocked": panels(); break;
                case "text":
                case "wrong_focus":
                case "after_write": editors(); break;
                default:
                    title.setText("UnknownScene");
                    return;
            }
            title.setText(scene);
            report();
        }

        void reset(String fields) {
            for (String key : fields.split(" ")) metrics.put(key, 0);
        }

        void increment(String key) {
            metrics.put(key, metrics.get(key) + 1);
        }

        void report() {
            StringBuilder out = new StringBuilder();
            for (Map.Entry<String, Integer> entry : metrics.entrySet()) {
                if (out.length() > 0) out.append(' ');
                out.append(entry.getKey()).append('=').append(entry.getValue());
            }
            counts.setText(out);
        }

        // Keep the raw accessibility ids stable without requiring compiled test resources.
        <T extends View> T identify(T view, String name) {
            view.setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_YES);
            view.setContentDescription(name);
            view.setAccessibilityDelegate(new AccessibilityDelegate() {
                @Override public void onInitializeAccessibilityNodeInfo(View host,
                        AccessibilityNodeInfo info) {
                    super.onInitializeAccessibilityNodeInfo(host, info);
                    info.setViewIdResourceName(getPackageName() + ":id/" + name);
                    if (equalOrder || ("unordered".equals(scene) && ("Row".equals(name) || "Fab".equals(name)))) {
                        info.setDrawingOrder(1);
                    }
                }
            });
            return view;
        }

        <T extends View> T place(FrameLayout parent, T view, String name, int x, int y,
                int width, int height) {
            LayoutParams params = new LayoutParams(width, height, Gravity.TOP | Gravity.LEFT);
            params.leftMargin = x;
            params.topMargin = y;
            parent.addView(identify(view, name), params);
            return view;
        }

        void down(MotionEvent event, boolean front) {
            if (event.getActionMasked() != MotionEvent.ACTION_DOWN) return;
            increment(front ? "front_down" : "back_down");
            if (metrics.get("front_down") + metrics.get("back_down") == 1) {
                metrics.put("x", Math.round(event.getRawX()));
                metrics.put("y", Math.round(event.getRawY()));
            }
            report();
        }

        void trace(View view, boolean front) {
            view.setOnTouchListener((v, event) -> {
                down(event, front);
                return false;
            });
        }

        TextView button(FrameLayout parent, String name, String key, boolean front,
                int x, int y, int width, int height) {
            TextView view = place(parent, new TextView(getContext()), name, x, y, width, height);
            view.setText(name);
            view.setGravity(Gravity.CENTER);
            view.setBackgroundColor(front ? FRONT : BACK);
            trace(view, front);
            view.setOnClickListener(v -> {
                increment(key);
                report();
            });
            return view;
        }

        TextView shield(String name, int x, int y, int width, int height) {
            TextView view = button(area, name, "shield", true, x, y, width, height);
            view.setBackgroundColor(BLOCKER);
            return view;
        }

        // A dispatch observer also sees touches consumed by clickable rows inside the list.
        LinearLayout list(FrameLayout parent, String name, String offset, int height) {
            boolean front = "front_y".equals(offset);
            ScrollView scroll = place(parent, new ScrollView(getContext()) {
                @Override public boolean dispatchTouchEvent(MotionEvent event) {
                    // The outer list already counts dispatch into the nested viewport.
                    if (!"inner_y".equals(offset)) down(event, front);
                    return super.dispatchTouchEvent(event);
                }
            }, name, 0, 0, w, height);
            scroll.setBackgroundColor(front ? FRONT : BACK);
            scroll.setOnScrollChangeListener((v, x, y, oldX, oldY) -> {
                metrics.put(offset, y);
                report();
            });
            LinearLayout rows = new LinearLayout(getContext());
            rows.setOrientation(LinearLayout.VERTICAL);
            scroll.addView(rows);
            for (int i = 0; i < 24; i++) {
                String label = name + "Item" + i;
                TextView row = identify(new TextView(getContext()), label);
                row.setText(label);
                row.setGravity(Gravity.CENTER);
                if (i % 2 == 0) row.setBackgroundColor(0x22000000);
                rows.addView(row, w, height / 6);
            }
            return rows;
        }

        void bars() {
            reset("search action nav new inner_y");
            LinearLayout rows = list(area, "Back", "back_y", h);
            FrameLayout nested = new FrameLayout(getContext());
            rows.addView(nested, 0, new LinearLayout.LayoutParams(w, h));
            list(nested, "Nested", "inner_y", h);
            button(area, "Search", "search", true, 0, 0, w * 2 / 3, h / 10);
            button(area, "Action", "action", true, w * 7 / 10, 0, w * 3 / 10, h / 10);
            button(area, "Nav", "nav", true, 0, h * 9 / 10, w, h / 10);
            int size = Math.min(w / 4, h / 6);
            button(area, "New", "new", true, w - size, h * 7 / 10, size, size);
        }

        void overlay() {
            reset("accept behind shield video");
            LinearLayout rows = list(area, "Back", "back_y", h);
            for (int i = 0; i < rows.getChildCount(); i++) {
                rows.getChildAt(i).setOnClickListener(v -> {
                    increment("video");
                    report();
                });
            }
            // Moving playback indicator without changing accessible text or scroll offsets.
            View progress = new View(getContext());
            progress.setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
            progress.setBackgroundColor(0xff4651ac);
            area.addView(progress, w / 5, h / 40);
            playback = ObjectAnimator.ofFloat(progress, "translationX", 0, w * 0.8f);
            playback.setDuration(4000);
            playback.setRepeatCount(ObjectAnimator.INFINITE);
            playback.setRepeatMode(ObjectAnimator.REVERSE);
            playback.start();

            int y = h * 3 / 8;
            int height = h / 8;
            button(area, "Behind", "behind", false, w / 10, y, w * 8 / 10, height);
            if ("dialog".equals(scene)) {
                // Keep a portion outside the upper window so Android can still expose Behind.
                // These two independent touch targets close both exposed edges.
                shield("LeftGuard", 0, y, w / 3, height);
                shield("RightGuard", w * 2 / 3, y, w / 3 + 1, height);
                dialog = new Dialog(getContext());
                dialog.requestWindowFeature(Window.FEATURE_NO_TITLE);
                FrameLayout panel = new FrameLayout(getContext());
                int width = w * 3 / 5;
                button(panel, "Accept", "accept", true, 0, 0, width, h / 3);
                dialog.setContentView(panel);
                Window window = dialog.getWindow();
                window.addFlags(WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
                        | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL);
                window.clearFlags(WindowManager.LayoutParams.FLAG_DIM_BEHIND);
                window.setBackgroundDrawable(new ColorDrawable(FRONT));
                window.setGravity(Gravity.CENTER);
                dialog.show();
                window.setLayout(width, h / 3);
            } else {
                button(area, "Accept", "accept", true, w / 12, y, w * 5 / 6, height);
                if ("intercept".equals(scene)) shield("Shield", 0, y, w, height);
            }
        }

        // Report equal drawing order in the weak cases, keeping actual touch
        // order independent of accessibility traversal. No accessible list rows.
        void intentOverlap() {
            reset("chosen other shield flipped");
            TextView chosen = button(area, "Chosen", "chosen", true, 0, 0, w, h);
            if ("intent_scroll".equals(scene) || "intent_add".equals(scene)) {
                ScrollView scroll = place(area, new ScrollView(getContext()) {
                    @Override public boolean dispatchTouchEvent(MotionEvent event) {
                        down(event, false);
                        return super.dispatchTouchEvent(event);
                    }
                }, "Other", 0, 0, w, h);
                View content = new View(getContext());
                content.setMinimumHeight(h * 2);
                content.setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
                scroll.addView(content, w, h * 2);
            } else {
                button(area, "Other", "other", false, 0, 0, w, h);
            }
            if (!"intent_strong".equals(scene)) chosen.setZ(10f);
            if ("intent_add".equals(scene) || "intent_flip".equals(scene)) {
                flip = () -> {
                    if ("intent_add".equals(scene)) {
                        shield("Shield", 0, 0, w, h).setZ(20f);
                    } else {
                        chosen.bringToFront();
                        chosen.setZ(0f);
                        area.getChildAt(0).setZ(10f);
                    }
                    metrics.put("flipped", 1);
                    report();
                };
                postDelayed(flip, delay);
            }
        }

        void swapLater(View back) {
            flip = () -> {
                back.bringToFront();
                metrics.put("flipped", 1);
                report();
            };
            postDelayed(flip, delay);
        }

        void fab() {
            reset("fab row exclusive flipped");
            int size = Math.min(w, h) / 3;
            int x = w / 2 - size / 2;
            int y = h / 2 - size / 2;
            boolean partial = "fab_partial".equals(scene);
            int overlap = partial ? size * 3 / 5 : size;
            TextView row = button(area, "Row", "row", false,
                    partial ? 0 : x, y, partial ? w : size, overlap);
            TextView fab = button(area, "Fab", "fab", true, x, y, size, size);
            // Deliberate counterexample: accessibility order need not match touch routing.
            if ("reverse_order".equals(scene)) row.setZ(10f);
            fab.setOnTouchListener((v, event) -> {
                if (event.getActionMasked() == MotionEvent.ACTION_DOWN) {
                    metrics.put("exclusive", event.getY() >= overlap ? 1 : 0);
                }
                down(event, true);
                return false;
            });
            if ("flip".equals(scene)) swapLater(row);
        }

        void panels() {
            reset("long tap front_y swipe back_tap back_long back_swipe flipped");
            if ("scroll".equals(scene)) {
                list(area, "Back", "back_y", h);
                list(area, "Front", "front_y", h);
                return;
            }
            TextView back = button(area, "Back", "back_tap", false, 0, 0, w, h);
            TextView front = button(area, "Front", "tap", true, 0, 0, w, h);
            if ("long".equals(scene)) {
                enableLongPress(back, "back_long");
                enableLongPress(front, "long");
            } else if (scene.startsWith("swipe")) {
                back.setOnTouchListener(new Swipe(false));
                front.setOnTouchListener(new Swipe(true));
                if (equalOrder && "swipe".equals(scene)) {
                    // Only the obscured owner changes between observation and dispatch.
                    flip = () -> {
                        back.setText("Changed");
                        back.setContentDescription("Changed");
                        metrics.put("flipped", 1);
                        report();
                    };
                    postDelayed(flip, delay);
                }
            } else {
                reset("double pinch direction shield");
                front.setOnTouchListener(new Gestures());
                if ("blocked".equals(scene)) {
                    // Intersect the interior of even the small pinch on BOTH axes.
                    int near = Math.max(32, Math.min(getWidth(), getHeight()) / 10);
                    int radius = near * 5 / 4;
                    int side = near / 3;
                    shield("BlockX", w / 2 + radius - side / 2, h / 2 - side / 2, side, side);
                    shield("BlockY", w / 2 - side / 2, h / 2 + radius - side / 2, side, side);
                }
            }
            if (scene.endsWith("_flip")) swapLater(back);
        }

        void enableLongPress(View view, String key) {
            view.setOnLongClickListener(v -> {
                increment(key);
                report();
                return true;
            });
        }

        final class Swipe implements OnTouchListener {
            final boolean front;
            float x, y;

            Swipe(boolean front) {
                this.front = front;
            }

            @Override public boolean onTouch(View v, MotionEvent event) {
                switch (event.getActionMasked()) {
                    case MotionEvent.ACTION_DOWN:
                        x = event.getRawX();
                        y = event.getRawY();
                        down(event, front);
                        break;
                    case MotionEvent.ACTION_UP:
                        if (Math.hypot(event.getRawX() - x, event.getRawY() - y) > 16) {
                            increment(front ? "swipe" : "back_swipe");
                            report();
                        } else {
                            v.performClick();
                        }
                        break;
                }
                return true;
            }
        }

        final class Gestures extends GestureDetector.SimpleOnGestureListener implements OnTouchListener {
            final GestureDetector detector = new GestureDetector(getContext(), this);
            boolean tracking, released;
            int moves;
            float start, end;

            @Override public boolean onDown(MotionEvent event) {
                return true;
            }

            @Override public boolean onDoubleTap(MotionEvent event) {
                increment("double");
                report();
                return true;
            }

            float span(MotionEvent event) {
                return (float) Math.hypot(event.getX(1) - event.getX(0),
                        event.getY(1) - event.getY(0));
            }

            @Override public boolean onTouch(View v, MotionEvent event) {
                down(event, true);
                detector.onTouchEvent(event);
                switch (event.getActionMasked()) {
                    case MotionEvent.ACTION_DOWN:
                    case MotionEvent.ACTION_CANCEL:
                        tracking = released = false;
                        moves = 0;
                        break;
                    case MotionEvent.ACTION_POINTER_DOWN:
                        tracking = event.getPointerCount() == 2;
                        released = false;
                        if (tracking) start = span(event);
                        break;
                    case MotionEvent.ACTION_MOVE:
                        if (tracking && event.getPointerCount() == 2) moves++;
                        break;
                    case MotionEvent.ACTION_POINTER_UP:
                        released = tracking && moves > 0 && event.getPointerCount() == 2;
                        if (released) end = span(event);
                        tracking = false;
                        break;
                    case MotionEvent.ACTION_UP:
                        if (released) {
                            released = false;
                            increment("pinch");
                            metrics.put("direction", Float.compare(end, start));
                            report();
                        }
                        break;
                }
                return true;
            }
        }

        EditText field(String name, boolean front) {
            EditText field = place(area, new EditText(getContext()), name,
                    w / 10, h / 8, w * 4 / 5, h / 8);
            field.setSingleLine();
            field.setShowSoftInputOnFocus(false);
            field.setBackgroundColor(front ? FRONT : BACK);
            field.setSaveEnabled(false);
            field.setImportantForAutofill(IMPORTANT_FOR_AUTOFILL_NO);
            trace(field, front);
            return field;
        }

        void editors() {
            reset("write other_write match submit back_submit shield covered wrong");
            EditText other = field("Other", false);
            EditText editor = field("Editor", true);
            int x = w / 4, y = h * 3 / 8, width = w / 2, height = h / 8;
            button(area, "SubmitBack", "back_submit", false, x, y, width, height);
            TextView submit = button(area, "Submit", "submit", true, x, y, width, height);
            submit.setEnabled(false);
            submit.setBackgroundColor(0xffd7d7d7);
            if ("wrong_focus".equals(scene)) {
                editor.setOnTouchListener((v, event) -> {
                    down(event, true);
                    if (event.getActionMasked() == MotionEvent.ACTION_UP) {
                        other.requestFocus();
                        metrics.put("wrong", other.hasFocus() ? 1 : 0);
                        report();
                    }
                    return true;
                });
            }
            // Reserve geometry up front so the very first post-write frame has a real blocker.
            TextView cover = "after_write".equals(scene) ? shield("Shield", x, y, width, height) : null;
            if (cover != null) cover.setVisibility(INVISIBLE);
            other.addTextChangedListener(new WriteObserver() {
                @Override public void afterTextChanged(Editable value) {
                    increment("other_write");
                    report();
                }
            });
            editor.addTextChangedListener(new WriteObserver() {
                @Override public void afterTextChanged(Editable value) {
                    increment("write");
                    metrics.put("match", "Layer42".contentEquals(value) ? 1 : 0);
                    submit.setEnabled(true);
                    submit.setBackgroundColor(FRONT);
                    if (cover != null) {
                        cover.setVisibility(VISIBLE);
                        metrics.put("covered", 1);
                    }
                    report();
                }
            });
        }
    }

    private abstract static class WriteObserver implements TextWatcher {
        @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
        @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
    }
}
