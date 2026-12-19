package com.mobileuse.probe;

import android.app.Activity;
import android.app.Dialog;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Color;
import android.graphics.Rect;
import android.graphics.drawable.ColorDrawable;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ScrollView;
import android.widget.TextView;

import java.util.ArrayList;
import java.util.List;

/** Physical-pixel fixtures on the test display. Counters never participate in layout. */
public final class ScrollTrajectoryActivity extends Activity {
    private static final int W = 1264, H = 2780, TOP = 304, BOTTOM = 2591;
    private static final String QUERY = "com.mobileuse.probe.TRAJECTORY";
    private enum Scene {
        feed_a, feed_b, dense, dense_point, amount_960, amount_961, wheel, wheel_edge,
        nested, unknown, risk_swap, reselect, new_cover, drawer, window_point, window_pass
    }

    private final int instance = (int) (SystemClock.elapsedRealtimeNanos() & 0x7fffffff);
    private final List<Meter> meters = new ArrayList<>();
    private final List<Rect> cards = new ArrayList<>();
    private final Rect viewport = new Rect();
    private final Rect interior = new Rect(112, 112, W - 112, H - 112);
    private final Rect barrier = new Rect();
    private final Trace windowTrace = new Trace();
    private final Trace dialogTrace = new Trace();
    private Scene scene;
    private int generation, revision, boundary, clicks, maskDown, ready;
    private boolean resumed;
    private FrameLayout root, content;
    private Vertical main;
    private Horizontal risk;
    private Dialog dialog;
    private View popup;
    private long lastChange;
    private boolean geometryRoot, geometryMain, geometryScroll;

    // Observe the normal ViewGroup route, including cancellations when a parent intercepts.
    private final class Meter {
        final String name;
        int down, cancel, peak, initialX, initialY;
        final View view;
        Meter(String name, View view) {
            this.name = name;
            this.view = view;
            meters.add(this);
            view.setOverScrollMode(View.OVER_SCROLL_NEVER);
            view.setContentDescription(name);
            view.setVerticalScrollBarEnabled(false);
            view.setHorizontalScrollBarEnabled(false);
            view.setOnScrollChangeListener((v, x, y, oldX, oldY) -> {
                peak = Math.max(peak, Math.max(Math.abs(x - initialX), Math.abs(y - initialY)));
                lastChange = SystemClock.uptimeMillis();
            });
        }
        void observe(MotionEvent e) {
            if (e.getActionMasked() == MotionEvent.ACTION_DOWN) down++;
            if (e.getActionMasked() == MotionEvent.ACTION_CANCEL) cancel++;
        }
    }

    private final class Vertical extends ScrollView {
        final Meter meter;
        Vertical(String name) {
            super(ScrollTrajectoryActivity.this);
            meter = new Meter(name, this);
        }
        @Override public boolean dispatchTouchEvent(MotionEvent e) {
            meter.observe(e);
            return super.dispatchTouchEvent(e);
        }
    }

    private final class Horizontal extends HorizontalScrollView {
        final Meter meter;
        final boolean generic;
        Horizontal(String name, boolean generic) {
            super(ScrollTrajectoryActivity.this);
            this.generic = generic;
            meter = new Meter(name, this);
        }
        @Override public CharSequence getAccessibilityClassName() {
            return generic ? "android.view.View" : super.getAccessibilityClassName();
        }
        @Override public boolean dispatchTouchEvent(MotionEvent e) {
            meter.observe(e);
            return super.dispatchTouchEvent(e);
        }
    }

    // Clip the segment against the *open* initial rectangle. A tangent along
    // an edge or two samples outside on the same side do not prove a crossing.
    private boolean intersectsInterior(float ax, float ay, float bx, float by) {
        if (barrier.isEmpty()) return false;
        float low = 0, high = 1;
        for (int i = 0; i < 2; i++) {
            float a = i == 0 ? ax : ay;
            float delta = (i == 0 ? bx : by) - a;
            int lo = i == 0 ? barrier.left : barrier.top;
            int hi = i == 0 ? barrier.right : barrier.bottom;
            if (delta == 0) {
                if (a <= lo || a >= hi) return false;
                continue;
            }
            float t0 = (lo - a) / delta, t1 = (hi - a) / delta;
            low = Math.max(low, Math.min(t0, t1));
            high = Math.min(high, Math.max(t0, t1));
        }
        return low < high;
    }

    private final class Trace {
        int down, moves, up, cancel, travel, drift;
        boolean active, hit, cross, inStart, inEnd, safeStart, safeEnd;
        boolean onCard, onBarrier, onEdge, atZero, onScreen;
        float startX, startY, lastX, lastY;

        void sample(float x, float y) {
            hit |= intersectsInterior(lastX, lastY, x, y);
            drift = Math.max(drift, Math.abs(Math.round(x) - Math.round(startX)));
            lastX = x;
            lastY = y;
        }

        void observe(MotionEvent e) {
            int action = e.getActionMasked();
            float x = e.getRawX(), y = e.getRawY();
            int px = Math.round(x), py = Math.round(y);
            if (action == MotionEvent.ACTION_DOWN) {
                down++;
                active = true;
                startX = lastX = x;
                startY = lastY = y;
                inStart = viewport.contains(px, py);
                safeStart = interior.contains(px, py);
                for (Rect card : cards) onCard |= card.contains(px, py);
                onBarrier = barrier.contains(px, py);
                onEdge = boundary != 0 && py == boundary - 1;
                return;
            }
            if (action == MotionEvent.ACTION_CANCEL) {
                cancel++;
                active = false;
                return;
            }
            if (action == MotionEvent.ACTION_MOVE) moves++;
            if (action == MotionEvent.ACTION_UP) up++;
            if (!active) return;
            for (int i = 0; i < e.getHistorySize(); i++) {
                sample(e.getHistoricalX(i) + (x - e.getX()), e.getHistoricalY(i) + (y - e.getY()));
            }
            sample(x, y);
            if (action == MotionEvent.ACTION_UP) {
                active = false;
                travel = Math.round(startY) - py;
                inEnd = viewport.contains(px, py);
                safeEnd = interior.contains(px, py);
                atZero = py == 0;
                onScreen = px >= 0 && py >= 0 && px < W && py < H;
                cross = hit && ((startY >= barrier.bottom && y < barrier.top)
                        || (startY < barrier.top && y >= barrier.bottom));
                lastChange = SystemClock.uptimeMillis();
                startX = startY = lastX = lastY = 0;
            }
        }
    }

    @Override public boolean dispatchTouchEvent(MotionEvent e) {
        windowTrace.observe(e);
        return super.dispatchTouchEvent(e);
    }

    private <T extends View> T place(FrameLayout parent, T child, int x, int y, int width, int height) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(width, height, Gravity.TOP | Gravity.LEFT);
        lp.leftMargin = x;
        lp.topMargin = y;
        child.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        parent.addView(child, lp);
        return child;
    }

    private TextView label(String text, int color) {
        TextView v = new TextView(this);
        v.setBackgroundColor(color);
        v.setTextColor(0xff173353);
        v.setTextSize(14);
        v.setSingleLine();
        v.setGravity(Gravity.CENTER);
        v.setText(text);
        return v;
    }

    private void mask(int top, int bottom, String name) {
        TextView v = new TextView(this) {
            @Override public boolean dispatchTouchEvent(MotionEvent e) {
                if (e.getActionMasked() == MotionEvent.ACTION_DOWN) maskDown++;
                return super.dispatchTouchEvent(e);
            }
        };
        v.setText(name);
        v.setGravity(Gravity.CENTER);
        v.setBackgroundColor(0xfff9d9a2);
        v.setOnClickListener(button -> clicks++);
        place(root, v, 0, top, viewport.width(), bottom - top);
    }

    private FrameLayout body(ViewGroup parent) {
        FrameLayout body = new FrameLayout(this);
        body.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        parent.addView(body, ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        return body;
    }

    // Give each visible row a persistent identity across clipping and motion.
    private void rows(FrameLayout parent, String name, int width, int start, int end) {
        for (int y = start; y < end; y += 132) {
            int color = (y / 132) % 2 == 0 ? 0xffedf5ff : 0xffe0ebf9;
            place(parent, label(name + " " + y, color), 0, y, width, Math.min(132, end - y));
        }
    }

    private void strip(int top, int bottom, boolean generic, boolean nested) {
        int height = bottom - top;
        String name = generic ? "risk" : "band" + top;
        Horizontal h = place(content, new Horizontal(name, generic),
                0, top - viewport.top, viewport.width(), height);
        cards.add(new Rect(0, top, viewport.width(), bottom));
        if (generic) {
            risk = h;
            h.setId(R.id.trajectory_risk);
            TextView wideCard = label("one wide card", 0xffa4e0d6);
            wideCard.setMinimumWidth(2 * W);
            h.addView(wideCard, new HorizontalScrollView.LayoutParams(2 * W, height));
            return;
        }
        FrameLayout items = body(h);
        items.setMinimumWidth(viewport.width() * 2);
        if (nested) {
            barrier.set(0, 1150, W, 1450);
            Vertical child = place(items, new Vertical("nested"), 0, 150, W, 300);
            child.setId(R.id.trajectory_nested);
            rows(body(child), "inner", W, 0, 1800);
            place(items, label("next", 0xffd6ead0), W, 0, W, height);
        } else {
            int width = viewport.width() / 2;
            for (int i = 0; i < 4; i++) {
                place(items, label(name + " " + i, i % 2 == 0 ? 0xffbceadd : 0xffc3ddef),
                        i * width, 0, width, height);
            }
        }
    }

    private void showBandWindow() {
        barrier.set(0, 1000, W, 1160);
        dialog = new Dialog(this, android.R.style.Theme_Material_Light_NoActionBar) {
            @Override public boolean dispatchTouchEvent(MotionEvent e) {
                dialogTrace.observe(e);
                return super.dispatchTouchEvent(e);
            }
        };
        TextView band = label("window", 0xffded2f1);
        band.setOnClickListener(v -> clicks++);
        popup = band;
        dialog.setContentView(band);
        Window window = dialog.getWindow();
        window.setBackgroundDrawable(new ColorDrawable(Color.WHITE));
        window.addFlags(WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
                | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL
                | WindowManager.LayoutParams.FLAG_LAYOUT_IN_SCREEN);
        window.clearFlags(WindowManager.LayoutParams.FLAG_DIM_BEHIND);
        window.setGravity(Gravity.TOP | Gravity.LEFT);
        WindowManager.LayoutParams lp = window.getAttributes();
        lp.setFitInsetsTypes(0);
        lp.y = barrier.top;
        window.setAttributes(lp);
        dialog.show();
        window.setLayout(W, barrier.height());
    }

    private void setup() {
        viewport.set(0, TOP, W, BOTTOM);
        switch (scene) {
            case amount_960:
            case amount_961:
                boundary = scene == Scene.amount_960 ? 960 : 961;
                viewport.set(0, 0, 1080, 2000);
                break;
            case wheel:
            case wheel_edge:
                int top = scene == Scene.wheel ? 1380 : 0;
                viewport.set(0, top, W, top + 20);
                break;
            case drawer:
                viewport.set(0, 230, W, H - 150);
                break;
            default:
                break;
        }
        FrameLayout surface = root;
        int localTop = viewport.top;
        if (scene == Scene.drawer) {
            surface = place(root, new FrameLayout(this) {
                @Override public CharSequence getAccessibilityClassName() {
                    return "androidx.drawerlayout.widget.DrawerLayout";
                }
            }, 0, viewport.top, W, viewport.height());
            localTop = 0;
        }
        main = place(surface, new Vertical("trajectory"), 0, localTop, viewport.width(), viewport.height());
        main.setId(R.id.trajectory_main);
        content = body(main);
        int[][] bands = {};
        switch (scene) {
            case feed_a:
            case feed_b:
                bands = scene == Scene.feed_a
                        ? new int[][] {{360, 976}, {1242, 1932}}
                        : new int[][] {{312, 963}, {1190, 1482}, {1734, 2385}};
                Horizontal tabs = place(root, new Horizontal("tabs", false), 158, 140, 948, 182);
                TextView tabsContent = label("tabs content", 0xffd0e4f8);
                tabsContent.setMinimumWidth(W * 2);
                tabs.addView(tabsContent, new HorizontalScrollView.LayoutParams(W * 2, 182));
                cards.add(new Rect(158, 140, 1106, 322));
                mask(2419, BOTTOM, "player");
                break;
            case dense:
            case dense_point:
            case new_cover:
                bands = new int[][] {{TOP, 680}, {680, 1060}, {1060, 1440},
                        {1440, 1820}, {1820, 2200}, {2200, BOTTOM}};
                break;
            case amount_960:
            case amount_961:
                bands = new int[][] {{96, boundary}};
                mask(boundary, 2000, "limit");
                break;
            case nested:
                bands = new int[][] {{1000, 1600}};
                break;
            case unknown:
            case risk_swap:
                bands = new int[][] {{TOP, 1904}};
                mask(1904, BOTTOM, "seal");
                break;
            case drawer:
                int width = W * 4 / 5;
                FrameLayout panel = place(surface, new FrameLayout(this), 0, 0, width, viewport.height());
                panel.setContentDescription("panel");
                place(panel, label("heading", 0xffb5d3f1), 0, 0, width, 150);
                Vertical drawer = place(panel, new Vertical("drawer"), 0, 150, width, viewport.height() - 150);
                rows(body(drawer), "drawer", width, 0, 4700);
                break;
            case window_point:
            case window_pass:
                showBandWindow();
                break;
            default:
                break;
        }
        int offset = 0;
        for (int[] band : bands) {
            rows(content, "row", viewport.width(), offset, band[0] - viewport.top);
            strip(band[0], band[1], scene == Scene.unknown || scene == Scene.risk_swap, scene == Scene.nested);
            offset = band[1] - viewport.top;
        }
        // Leave at least one page below the viewport but keep shared anchors
        // in view even when the platform flings to the end of the list.
        rows(content, "row", viewport.width(), offset, viewport.height() + 1360);
        awaitLayout();
    }

    private static Rect visible(View view) {
        Rect bounds = new Rect();
        if (!view.getLocalVisibleRect(bounds)) return bounds;
        int[] location = new int[2];
        view.getLocationOnScreen(location);
        bounds.offset(location[0], location[1]);
        return bounds;
    }

    private void awaitLayout() {
        root.postOnAnimation(() -> {
            if (isFinishing() || isDestroyed()) return;
            if (root.isLayoutRequested() || !main.isLaidOut()
                    || (popup != null && !popup.isLaidOut())) {
                awaitLayout();
                return;
            }
            if (revision == 0) {
                for (Meter m : meters) {
                    m.initialX = m.view.getScrollX();
                    m.initialY = m.view.getScrollY();
                }
            }
            geometryRoot = visible(root).equals(new Rect(0, 0, W, H));
            geometryMain = visible(main).equals(viewport);
            if (popup != null) {
                Rect popupBounds = visible(popup);
                WindowManager.LayoutParams popupParams = dialog.getWindow().getAttributes();
                geometryMain &= popupBounds.top == barrier.top
                        && popupBounds.width() == W && popupBounds.height() == barrier.height()
                        && popupParams.y == barrier.top;
            }
            if (risk != null) {
                geometryMain &= visible(risk).equals(new Rect(0, revision == 0 ? TOP : 264, W, 1904));
            }
            geometryScroll = true;
            for (Meter m : meters) {
                geometryScroll &= m.view instanceof Vertical ? m.view.canScrollVertically(1)
                        : m.view.canScrollHorizontally(1);
            }
            ready = geometryRoot && geometryMain && geometryScroll ? 1 : -1;
        });
    }

    // Called only between observation and act. Keep the same target instance.
    private void advance() {
        if (revision != 0 || ready != 1 || windowTrace.down != 0) return;
        switch (scene) {
            case risk_swap:
                content.removeView(risk);
                place(root, risk, 0, 264, W, 1904 - 264);
                break;
            case reselect:
                barrier.set(0, 1800, W, 2200);
                mask(1800, 2200, "late");
                break;
            case new_cover:
                mask(0, H, "cover");
                break;
            default:
                return;
        }
        revision++;
        ready = 0;
        awaitLayout();
    }

    private static void put(StringBuilder b, String key, int value) {
        b.append(key).append('=').append(value).append(';');
    }

    private static void put(StringBuilder b, String key, boolean value) {
        put(b, key, value ? 1 : 0);
    }

    private String facts() {
        StringBuilder b = new StringBuilder();
        put(b, "scene", scene.ordinal());
        put(b, "generation", generation);
        put(b, "instance", instance);
        put(b, "revision", revision);
        put(b, "display", root.getDisplay().getDisplayId());
        put(b, "dpi", getResources().getDisplayMetrics().densityDpi);
        put(b, "width", root.getWidth());
        put(b, "height", root.getHeight());
        put(b, "ready", ready);
        if (main == null) return b.toString();
        put(b, "room", content.getHeight() - main.getHeight() - main.meter.initialY);
        put(b, "offset", main.getScrollY() - main.meter.initialY);
        put(b, "initial", main.meter.initialY);
        put(b, "idle", !windowTrace.active && !dialogTrace.active
                && SystemClock.uptimeMillis() - lastChange >= 350);
        put(b, "down", windowTrace.down);
        put(b, "move", windowTrace.moves);
        put(b, "up", windowTrace.up);
        put(b, "cancel", windowTrace.cancel);
        put(b, "travel", windowTrace.travel);
        put(b, "drift", windowTrace.drift);
        put(b, "start", windowTrace.inStart);
        put(b, "end", windowTrace.inEnd);
        put(b, "safe", windowTrace.safeStart);
        put(b, "safe_end", windowTrace.safeEnd);
        put(b, "onscreen", windowTrace.onScreen);
        put(b, "card", windowTrace.onCard);
        put(b, "barrier", windowTrace.onBarrier);
        put(b, "cross", windowTrace.cross);
        put(b, "edge", windowTrace.onEdge);
        put(b, "zero", windowTrace.atZero);
        put(b, "mask", maskDown);
        put(b, "click", clicks);
        put(b, "popup", dialogTrace.down);
        put(b, "popup_move", dialogTrace.moves);
        put(b, "popup_cancel", dialogTrace.cancel);
        put(b, "popup_up", dialogTrace.up);
        put(b, "background", windowTrace.down - main.meter.down);
        int other = 0, childDown = 0, childCancel = 0;
        for (int i = 0; i < meters.size(); i++) {
            Meter m = meters.get(i);
            put(b, "down" + i, m.down);
            put(b, "cancel" + i, m.cancel);
            put(b, "peak" + i, m.peak);
            put(b, "dx" + i, m.view.getScrollX() - m.initialX);
            put(b, "dy" + i, m.view.getScrollY() - m.initialY);
            if (m.view != main) {
                other = Math.max(other, m.peak);
                childDown += m.down;
                childCancel += m.cancel;
            }
        }
        put(b, "meters", meters.size());
        put(b, "other", other);
        put(b, "child", childDown);
        put(b, "child_cancel", childCancel);
        return b.toString();
    }

    private final BroadcastReceiver query = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) {
            if (!resumed || isFinishing() || root.getDisplay() == null
                    || generation != intent.getIntExtra("generation", -1)) return;
            if (intent.getBooleanExtra("advance", false)
                    && intent.getIntExtra("instance", -1) == instance) advance();
            setResultData(facts());
        }
    };

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        generation = getIntent().getIntExtra("generation", -1);
        int id = getIntent().getIntExtra("scene", -1);
        if (id < 0 || id >= Scene.values().length || generation < 0) {
            finish();
            return;
        }
        scene = Scene.values()[id];
        getWindow().setDecorFitsSystemWindows(false);
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.WHITE);
        setContentView(root);
        getWindow().getInsetsController().hide(WindowInsets.Type.systemBars());
        registerReceiver(query, new IntentFilter(QUERY), "android.permission.DUMP", null, RECEIVER_EXPORTED);
        root.post(this::setup);
    }

    @Override protected void onResume() {
        super.onResume();
        resumed = true;
    }

    @Override protected void onPause() {
        resumed = false;
        super.onPause();
    }

    @Override protected void onDestroy() {
        if (scene != null) unregisterReceiver(query);
        if (dialog != null) dialog.dismiss();
        super.onDestroy();
    }
}
