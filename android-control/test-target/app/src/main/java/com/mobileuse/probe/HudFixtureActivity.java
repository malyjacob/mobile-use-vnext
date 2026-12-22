package com.mobileuse.probe;

import android.app.Activity;
import android.content.Intent;
import android.content.pm.ActivityInfo;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.Editable;
import android.text.TextWatcher;
import android.util.Log;
import android.util.TypedValue;
import android.view.Display;
import android.view.GestureDetector;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.Surface;
import android.view.View;
import android.view.WindowInsets;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.inputmethod.EditorInfo;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.PopupWindow;
import android.widget.ScrollView;
import android.widget.TextView;
import android.window.OnBackInvokedCallback;
import android.window.OnBackInvokedDispatcher;

import java.util.Locale;

/**
 * Controlled verification fixture for Preview Action HUD real-device testing.
 *
 * <p>Pure Android SDK, zero external dependencies. Works in both portrait (r=0)
 * and landscape (r=1 / r=3) without clipping controls off-screen.</p>
 *
 * <p>Supported intent extras (handled in both onCreate and onNewIntent):</p>
 * <ul>
 *   <li>{@code --ez reset true} — reset counters, inputs, auto-disable button, and shift state.</li>
 *   <li>{@code --ez shift_target true|false} — move or restore "HUD Shift Target" by 140dp.</li>
 *   <li>{@code --ei shift_delay_ms <ms>} — delay before applying shift_target.</li>
 *   <li>{@code --es orientation portrait|landscape|reverse_landscape} — request display rotation.</li>
 *   <li>{@code --ei rotate_delay_ms <ms>} — delay before applying orientation.</li>
 * </ul>
 */
public final class HudFixtureActivity extends Activity {
    private static final String TAG = "HudFixture";

    private static final int COLOR_BG = 0xFFF8FAFC;
    private static final int COLOR_CARD = 0xFFFFFFFF;
    private static final int COLOR_TEXT = 0xFF0F172A;
    private static final int COLOR_MUTED = 0xFF475569;

    private static final int COLOR_TAP_BG = 0xFFEFF6FF;
    private static final int COLOR_TAP_BORDER = 0xFF1D4ED8;
    private static final int COLOR_LONG_BG = 0xFFF5F3FF;
    private static final int COLOR_LONG_BORDER = 0xFF6D28D9;
    private static final int COLOR_DOUBLE_BG = 0xFFECFEFF;
    private static final int COLOR_DOUBLE_BORDER = 0xFF0E7490;
    private static final int COLOR_SWIPE_BG = 0xFFFFF7ED;
    private static final int COLOR_SWIPE_BORDER = 0xFFC2410C;
    private static final int COLOR_SCROLL_BG = 0xFFF0FDF4;
    private static final int COLOR_SCROLL_BORDER = 0xFF15803D;
    private static final int COLOR_PINCH_BG = 0xFFFDF2F8;
    private static final int COLOR_PINCH_BORDER = 0xFFBE185D;
    private static final int COLOR_TEXT_BG = 0xFFFFFFFF;
    private static final int COLOR_TEXT_BORDER = 0xFF334155;
    private static final int COLOR_SHIFT_BG = 0xFFFEF2F2;
    private static final int COLOR_SHIFT_BORDER = 0xFFB91C1C;
    private static final int COLOR_OCCLUDER_BG = 0xFFFFEDD5;
    private static final int COLOR_OCCLUDER_BORDER = 0xFFEA580C;
    private static final int COLOR_STATUS_BG = 0xFFE2E8F0;
    private static final int COLOR_STATUS_BORDER = 0xFF0F172A;

    private static final int SHIFT_OFFSET_DP = 140;
    private static final int SCROLL_ITEM_COUNT = 20;

    private final Handler handler = new Handler(Looper.getMainLooper());
    private Runnable pendingShift;
    private Runnable pendingRotate;
    private OnBackInvokedCallback backCallback;

    private int tapCount;
    private int longPressCount;
    private int doubleTapCount;
    private int swipeCount;
    private int pinchCount;
    private int submitCount;
    private int keyCount;
    private int occluderCount;
    private boolean targetShifted;
    private boolean suppressTextWatcher;
    private String lastStatus = "ready";
    private String lastKey = "none";

    private TextView headerView;
    private TextView statusView;
    private TextView keyLogView;
    private TextView tapButton;
    private TextView longPressButton;
    private TextView doubleTapBox;
    private TextView swipeTrack;
    private ScrollView scrollList;
    private TextView pinchZone;
    private EditText textInput;
    private Button submitButton;
    private EditText partialInput;
    private Button autoDisableSubmit;
    private Button shiftTarget;
    private Button occludedTarget;
    private TextView occluderCover;
    private PopupWindow occluderPopup;
    private View rootView;
    private boolean activityResumed;
    private boolean activityDestroyed;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        buildUi();
        registerBackCallback();
        handleIntent(getIntent());
        updateAllViews();
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        handleIntent(intent);
        updateAllViews();
    }

    @Override
    public void onConfigurationChanged(Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        handler.post(() -> {
            updateHeader();
            if (activityResumed && !activityDestroyed) {
                showOrUpdateOccluderPopup();
            }
        });
    }

    @Override
    protected void onResume() {
        super.onResume();
        activityResumed = true;
        if (rootView != null) {
            rootView.post(this::showOrUpdateOccluderPopup);
        }
    }

    @Override
    protected void onPause() {
        activityResumed = false;
        dismissOccluderPopup();
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        activityDestroyed = true;
        dismissOccluderPopup();
        cancelPending();
        if (Build.VERSION.SDK_INT >= 33 && backCallback != null) {
            try {
                getOnBackInvokedDispatcher().unregisterOnBackInvokedCallback(backCallback);
            } catch (RuntimeException ignored) {
                // Dispatcher may already be torn down.
            }
            backCallback = null;
        }
        super.onDestroy();
    }

    @SuppressWarnings("deprecation")
    @Override
    public void onBackPressed() {
        recordKeyEvent("BACK", 0, "back_pressed");
    }

    private void registerBackCallback() {
        if (Build.VERSION.SDK_INT >= 33) {
            backCallback = new OnBackInvokedCallback() {
                @Override
                public void onBackInvoked() {
                    recordKeyEvent("BACK", 0, "back_invoked");
                }
            };
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                    OnBackInvokedDispatcher.PRIORITY_DEFAULT, backCallback);
        }
    }

    private void cancelPending() {
        if (pendingShift != null) {
            handler.removeCallbacks(pendingShift);
            pendingShift = null;
        }
        if (pendingRotate != null) {
            handler.removeCallbacks(pendingRotate);
            pendingRotate = null;
        }
    }

    private void handleIntent(Intent intent) {
        if (intent == null) {
            return;
        }
        if (intent.getBooleanExtra("reset", false)) {
            resetState();
        }
        if (intent.hasExtra("shift_target")) {
            final boolean shift = intent.getBooleanExtra("shift_target", false);
            int delayMs = Math.max(0, intent.getIntExtra("shift_delay_ms", 0));
            scheduleShift(shift, delayMs);
        }
        String orientation = intent.getStringExtra("orientation");
        if (orientation != null && !orientation.isEmpty()) {
            int delayMs = Math.max(0, intent.getIntExtra("rotate_delay_ms", 0));
            scheduleOrientation(orientation, delayMs);
        }
    }

    private void scheduleShift(final boolean shift, int delayMs) {
        if (pendingShift != null) {
            handler.removeCallbacks(pendingShift);
            pendingShift = null;
        }
        Runnable task = new Runnable() {
            @Override
            public void run() {
                pendingShift = null;
                applyShift(shift);
            }
        };
        if (delayMs > 0) {
            pendingShift = task;
            handler.postDelayed(task, delayMs);
            setStatus("shift scheduled " + (shift ? "on" : "off") + " +" + delayMs + "ms");
        } else {
            applyShift(shift);
        }
    }

    private void applyShift(boolean shift) {
        targetShifted = shift;
        if (shiftTarget != null) {
            FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) shiftTarget.getLayoutParams();
            lp.leftMargin = shift ? dp(SHIFT_OFFSET_DP) : dp(4);
            shiftTarget.setLayoutParams(lp);
            shiftTarget.setText(shift ? "HUD Shift Target [SHIFTED]" : "HUD Shift Target");
        }
        Log.i(TAG, "event=shift shifted=" + shift + " display=" + currentDisplayId()
                + " rot=" + currentRotation());
        setStatus("shift: " + (shift ? "shifted +" + SHIFT_OFFSET_DP + "dp" : "home"));
    }

    private void scheduleOrientation(final String name, int delayMs) {
        final int requested;
        if ("portrait".equalsIgnoreCase(name) || "0".equals(name)) {
            requested = ActivityInfo.SCREEN_ORIENTATION_PORTRAIT;
        } else if ("landscape".equalsIgnoreCase(name) || "1".equals(name)) {
            requested = ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE;
        } else if ("reverse_landscape".equalsIgnoreCase(name) || "3".equals(name)) {
            requested = ActivityInfo.SCREEN_ORIENTATION_REVERSE_LANDSCAPE;
        } else {
            setStatus("orientation unknown: " + name);
            return;
        }
        if (pendingRotate != null) {
            handler.removeCallbacks(pendingRotate);
            pendingRotate = null;
        }
        Runnable task = new Runnable() {
            @Override
            public void run() {
                pendingRotate = null;
                setRequestedOrientation(requested);
                Log.i(TAG, "event=orientation name=" + name + " requested=" + requested);
                setStatus("orientation -> " + name);
                handler.postDelayed(HudFixtureActivity.this::updateHeader, 120L);
            }
        };
        if (delayMs > 0) {
            pendingRotate = task;
            handler.postDelayed(task, delayMs);
            setStatus("rotate scheduled " + name + " +" + delayMs + "ms");
        } else {
            task.run();
        }
    }

    private void resetState() {
        cancelPending();
        tapCount = 0;
        longPressCount = 0;
        doubleTapCount = 0;
        swipeCount = 0;
        pinchCount = 0;
        submitCount = 0;
        keyCount = 0;
        occluderCount = 0;
        lastKey = "none";
        suppressTextWatcher = true;
        if (textInput != null) {
            textInput.setText("");
            textInput.clearFocus();
        }
        if (partialInput != null) {
            partialInput.setText("");
            partialInput.clearFocus();
        }
        suppressTextWatcher = false;
        if (autoDisableSubmit != null) {
            autoDisableSubmit.setEnabled(true);
            autoDisableSubmit.setText("HUD AutoDisable Submit");
            autoDisableSubmit.setBackground(borderedBox(COLOR_TAP_BG, COLOR_TAP_BORDER, 2, 6));
        }
        if (scrollList != null) {
            scrollList.scrollTo(0, 0);
        }
        applyShift(false);
        setStatus("reset");
        updateAllViews();
    }

    private void buildUi() {
        LinearLayout root = new LinearLayout(this);
        rootView = root;
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(COLOR_BG);
        final int pad = dp(8);
        root.setPadding(pad, pad, pad, pad);
        root.setOnApplyWindowInsetsListener(new View.OnApplyWindowInsetsListener() {
            @Override
            public WindowInsets onApplyWindowInsets(View v, WindowInsets insets) {
                Insets bars = insets.getInsets(
                        WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
                v.setPadding(pad + bars.left, pad + bars.top, pad + bars.right, pad + bars.bottom);
                return insets;
            }
        });

        // Header (always visible above scroll area)
        headerView = makeText("HUD Fixture", 13, true, COLOR_TEXT);
        headerView.setPadding(dp(4), dp(2), dp(4), dp(2));
        root.addView(headerView, matchWrap(0, 2));

        // Status banner
        statusView = makeText("status: ready", 12, true, COLOR_TEXT);
        statusView.setBackground(borderedBox(COLOR_STATUS_BG, COLOR_STATUS_BORDER, 2, 4));
        statusView.setPadding(dp(8), dp(4), dp(8), dp(4));
        identify(statusView, "hud_status", "HUD Status Banner");
        root.addView(statusView, matchWrap(0, 3));

        // Key log banner
        keyLogView = makeText("HUD Key Log: count=0 last=none", 12, false, COLOR_TEXT);
        keyLogView.setTypeface(Typeface.MONOSPACE);
        keyLogView.setBackground(borderedBox(COLOR_CARD, COLOR_TEXT_BORDER, 2, 4));
        keyLogView.setPadding(dp(8), dp(4), dp(8), dp(4));
        identify(keyLogView, "hud_key_log", "HUD Key Log");
        root.addView(keyLogView, matchWrap(0, 4));

        // Orientation + utility bar
        LinearLayout utilRow = new LinearLayout(this);
        utilRow.setOrientation(LinearLayout.HORIZONTAL);
        utilRow.addView(makeUtilButton("Rot 0", "hud_rot_0", v -> scheduleOrientation("portrait", 0)),
                weightParams(0, 2));
        utilRow.addView(makeUtilButton("Rot 1", "hud_rot_1", v -> scheduleOrientation("landscape", 0)),
                weightParams(2, 2));
        utilRow.addView(makeUtilButton("Rot 3", "hud_rot_3", v -> scheduleOrientation("reverse_landscape", 0)),
                weightParams(2, 2));
        utilRow.addView(makeUtilButton("Shift", "hud_shift_btn", v -> applyShift(!targetShifted)),
                weightParams(2, 2));
        utilRow.addView(makeUtilButton("Reset", "hud_reset_btn", v -> resetState()),
                weightParams(2, 0));
        root.addView(utilRow, matchWrap(0, 6));

        // Scrollable body so all targets stay reachable in both portrait and landscape
        ScrollView outerScroll = new ScrollView(this);
        outerScroll.setFillViewport(true);
        LinearLayout body = new LinearLayout(this);
        body.setOrientation(LinearLayout.VERTICAL);
        outerScroll.addView(body, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT));
        root.addView(outerScroll, new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f));

        // Row 1: tap + long_press + double_tap
        LinearLayout tapRow = new LinearLayout(this);
        tapRow.setOrientation(LinearLayout.HORIZONTAL);

        tapButton = makeActionBox("HUD Tap Target", "hud_tap_target",
                COLOR_TAP_BG, COLOR_TAP_BORDER, dp(48));
        tapButton.setClickable(true);
        tapButton.setOnClickListener(v -> {
            tapCount++;
            setStatus("tap #" + tapCount);
            tapButton.setText("HUD Tap Target (" + tapCount + ")");
        });
        tapRow.addView(tapButton, weightParams(0, 3));

        longPressButton = makeActionBox("HUD Long Press Target", "hud_long_press_target",
                COLOR_LONG_BG, COLOR_LONG_BORDER, dp(48));
        longPressButton.setClickable(true);
        longPressButton.setLongClickable(true);
        longPressButton.setOnLongClickListener(v -> {
            longPressCount++;
            setStatus("long_press #" + longPressCount);
            longPressButton.setText("HUD Long Press Target (" + longPressCount + ")");
            return true;
        });
        longPressButton.setOnClickListener(v -> setStatus("long_press got short tap"));
        tapRow.addView(longPressButton, weightParams(3, 3));

        doubleTapBox = makeActionBox("HUD Double Tap Target", "hud_double_tap_target",
                COLOR_DOUBLE_BG, COLOR_DOUBLE_BORDER, dp(48));
        doubleTapBox.setClickable(true);
        final GestureDetector doubleTapDetector = new GestureDetector(this,
                new GestureDetector.SimpleOnGestureListener() {
                    @Override
                    public boolean onDown(MotionEvent e) {
                        return true;
                    }

                    @Override
                    public boolean onDoubleTap(MotionEvent e) {
                        doubleTapCount++;
                        setStatus("double_tap #" + doubleTapCount);
                        doubleTapBox.setText("HUD Double Tap Target (" + doubleTapCount + ")");
                        return true;
                    }
                });
        doubleTapBox.setOnTouchListener((v, event) -> {
            doubleTapDetector.onTouchEvent(event);
            return true;
        });
        tapRow.addView(doubleTapBox, weightParams(3, 0));
        body.addView(tapRow, matchWrap(0, 6));

        // Row 2: swipe track + pinch zone
        LinearLayout gestureRow = new LinearLayout(this);
        gestureRow.setOrientation(LinearLayout.HORIZONTAL);

        swipeTrack = makeActionBox("HUD Swipe Track", "hud_swipe_track",
                COLOR_SWIPE_BG, COLOR_SWIPE_BORDER, dp(76));
        swipeTrack.setClickable(true);
        swipeTrack.setOnTouchListener(new SwipeTouchListener());
        gestureRow.addView(swipeTrack, weightParams(0, 3));

        pinchZone = makeActionBox("HUD Pinch Zone", "hud_pinch_zone",
                COLOR_PINCH_BG, COLOR_PINCH_BORDER, dp(76));
        pinchZone.setClickable(true);
        pinchZone.setOnTouchListener(new PinchTouchListener());
        gestureRow.addView(pinchZone, weightParams(3, 0));
        body.addView(gestureRow, matchWrap(0, 6));

        // Row 3: Scroll container with 20 numbered items
        scrollList = new ScrollView(this) {
            @Override
            public boolean dispatchTouchEvent(MotionEvent ev) {
                if (ev.getActionMasked() == MotionEvent.ACTION_DOWN && getParent() != null) {
                    getParent().requestDisallowInterceptTouchEvent(true);
                }
                return super.dispatchTouchEvent(ev);
            }
        };
        scrollList.setBackground(borderedBox(COLOR_SCROLL_BG, COLOR_SCROLL_BORDER, 2, 6));
        scrollList.setPadding(dp(4), dp(4), dp(4), dp(4));
        identify(scrollList, "hud_scroll_list", "HUD Scroll List");
        scrollList.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
            if (sy != osy) {
                setStatus("scroll y=" + sy);
            }
        });
        LinearLayout items = new LinearLayout(this);
        items.setOrientation(LinearLayout.VERTICAL);
        for (int i = 1; i <= SCROLL_ITEM_COUNT; i++) {
            String label = String.format(Locale.US, "Item %02d", i);
            TextView row = makeText(label, 12, false, COLOR_TEXT);
            row.setGravity(Gravity.CENTER_VERTICAL | Gravity.START);
            row.setPadding(dp(8), dp(6), dp(8), dp(6));
            row.setBackgroundColor(i % 2 == 0 ? 0xFFDCFCE7 : 0xFFFFFFFF);
            identify(row, String.format(Locale.US, "hud_scroll_item_%02d", i), label);
            items.addView(row, matchWrap(0, 1));
        }
        scrollList.addView(items, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT));
        LinearLayout.LayoutParams scrollLp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, dp(128));
        scrollLp.bottomMargin = dp(6);
        body.addView(scrollList, scrollLp);

        // Row 4: Text flow A (unfocused + submit_ref & focused no-tap + ENTER)
        LinearLayout textRowA = new LinearLayout(this);
        textRowA.setOrientation(LinearLayout.HORIZONTAL);
        textInput = makeEditText("HUD Text Input", "hud_text_input");
        textInput.setImeOptions(EditorInfo.IME_ACTION_DONE);
        textInput.setOnEditorActionListener((v, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_DONE
                    || (event != null && event.getKeyCode() == KeyEvent.KEYCODE_ENTER
                    && event.getAction() == KeyEvent.ACTION_DOWN)) {
                submitCount++;
                setStatus("text enter #" + submitCount + " len=" + safeLen(textInput));
                return true;
            }
            return false;
        });
        textRowA.addView(textInput, new LinearLayout.LayoutParams(0, dp(44), 1.6f));

        submitButton = makeBorderedButton("HUD Submit Button", "hud_submit_button",
                COLOR_TAP_BG, COLOR_TAP_BORDER);
        submitButton.setOnClickListener(v -> {
            submitCount++;
            setStatus("text submit #" + submitCount + " len=" + safeLen(textInput));
        });
        LinearLayout.LayoutParams subLp = new LinearLayout.LayoutParams(0, dp(44), 1f);
        subLp.leftMargin = dp(6);
        textRowA.addView(submitButton, subLp);
        body.addView(textRowA, matchWrap(0, 6));

        // Row 5: Text flow B (deterministic partial submit: auto-disable on non-empty text)
        LinearLayout textRowB = new LinearLayout(this);
        textRowB.setOrientation(LinearLayout.HORIZONTAL);
        partialInput = makeEditText("HUD Partial Input", "hud_partial_input");
        autoDisableSubmit = makeBorderedButton("HUD AutoDisable Submit", "hud_auto_disable_submit",
                COLOR_TAP_BG, COLOR_TAP_BORDER);
        autoDisableSubmit.setOnClickListener(v -> {
            submitCount++;
            setStatus("auto_disable clicked #" + submitCount);
        });
        partialInput.addTextChangedListener(new TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int start, int count, int after) {
            }

            @Override
            public void onTextChanged(CharSequence s, int start, int before, int count) {
            }

            @Override
            public void afterTextChanged(Editable s) {
                if (suppressTextWatcher) {
                    return;
                }
                if (s != null && s.length() > 0) {
                    autoDisableSubmit.setEnabled(false);
                    autoDisableSubmit.setText("HUD AutoDisable Submit [OFF]");
                    autoDisableSubmit.setBackground(borderedBox(0xFFE2E8F0, 0xFF94A3B8, 2, 6));
                    setStatus("partial_submit disabled len=" + s.length());
                } else {
                    autoDisableSubmit.setEnabled(true);
                    autoDisableSubmit.setText("HUD AutoDisable Submit");
                    autoDisableSubmit.setBackground(borderedBox(COLOR_TAP_BG, COLOR_TAP_BORDER, 2, 6));
                }
            }
        });
        textRowB.addView(partialInput, new LinearLayout.LayoutParams(0, dp(44), 1.3f));
        LinearLayout.LayoutParams autoLp = new LinearLayout.LayoutParams(0, dp(44), 1.3f);
        autoLp.leftMargin = dp(6);
        textRowB.addView(autoDisableSubmit, autoLp);
        body.addView(textRowB, matchWrap(0, 6));

        // Row 6: Revalidate 409 target_changed shift track
        FrameLayout shiftTrack = new FrameLayout(this);
        shiftTrack.setBackground(borderedBox(COLOR_CARD, COLOR_SHIFT_BORDER, 1, 6));
        shiftTarget = makeBorderedButton("HUD Shift Target", "hud_shift_target",
                COLOR_SHIFT_BG, COLOR_SHIFT_BORDER);
        shiftTarget.setOnClickListener(v -> {
            tapCount++;
            setStatus("shift_target tap #" + tapCount + " shifted=" + targetShifted);
        });
        FrameLayout.LayoutParams shiftBtnLp = new FrameLayout.LayoutParams(dp(160), dp(42));
        shiftBtnLp.leftMargin = dp(4);
        shiftBtnLp.topMargin = dp(4);
        shiftBtnLp.bottomMargin = dp(4);
        shiftTrack.addView(shiftTarget, shiftBtnLp);
        LinearLayout.LayoutParams trackLp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, dp(50));
        trackLp.bottomMargin = dp(6);
        body.addView(shiftTrack, trackLp);

        // Row 7 (pinned outside outerScroll): Static 422 no_safe_point occluded target.
        // Covered by a separate touchable PopupWindow so sameWindow=false -> hard=true.
        FrameLayout occludeFrame = new FrameLayout(this);
        occludedTarget = makeBorderedButton("HUD Occluded Target", "hud_occluded_target",
                COLOR_SHIFT_BG, COLOR_SHIFT_BORDER);
        occludedTarget.setOnClickListener(v -> setStatus("UNEXPECTED occluded target hit"));
        occludeFrame.addView(occludedTarget, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT));
        occludeFrame.addOnLayoutChangeListener((v, left, top, right, bottom,
                oldLeft, oldTop, oldRight, oldBottom) -> {
            if (activityResumed && !activityDestroyed && (right > left && bottom > top)) {
                v.post(this::showOrUpdateOccluderPopup);
            }
        });
        LinearLayout.LayoutParams occLp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, dp(48));
        occLp.topMargin = dp(4);
        root.addView(occludeFrame, occLp);

        setContentView(root);
    }

    private void showOrUpdateOccluderPopup() {
        if (!activityResumed || activityDestroyed || isFinishing()
                || rootView == null || occludedTarget == null
                || !rootView.isAttachedToWindow()) {
            return;
        }
        int width = occludedTarget.getWidth();
        int height = occludedTarget.getHeight();
        if (width <= 0 || height <= 0) {
            return;
        }
        int[] location = new int[2];
        occludedTarget.getLocationInWindow(location);
        if (occluderPopup == null) {
            occluderCover = makeActionBox("HUD Occluder Cover", "hud_occluder_cover",
                    COLOR_OCCLUDER_BG, COLOR_OCCLUDER_BORDER, height);
            occluderCover.setClickable(true);
            occluderCover.setOnClickListener(v -> {
                occluderCount++;
                setStatus("occluder hit #" + occluderCount);
            });
            occluderPopup = new PopupWindow(occluderCover, width, height, false);
            occluderPopup.setTouchable(true);
            occluderPopup.setClippingEnabled(true);
        }
        if (occluderPopup.isShowing()) {
            occluderPopup.update(location[0], location[1], width, height);
        } else {
            occluderPopup.setWidth(width);
            occluderPopup.setHeight(height);
            occluderPopup.showAtLocation(rootView, Gravity.TOP | Gravity.LEFT,
                    location[0], location[1]);
        }
    }

    private void dismissOccluderPopup() {
        if (occluderPopup != null) {
            try {
                occluderPopup.dismiss();
            } catch (RuntimeException ignored) {
                // Window may already be detached.
            }
            occluderPopup = null;
            occluderCover = null;
        }
    }

    @Override
    public boolean dispatchKeyEvent(KeyEvent event) {
        if (event != null && event.getAction() == KeyEvent.ACTION_DOWN) {
            int code = event.getKeyCode();
            if (code == KeyEvent.KEYCODE_BACK) {
                if (Build.VERSION.SDK_INT < 33) {
                    recordKeyEvent("BACK", 0, "dispatch_key");
                    return true;
                }
                // On API 33+ let OnBackInvokedCallback handle predictive back.
                return super.dispatchKeyEvent(event);
            }
            if (!isModifierOnly(code)) {
                String summary = formatKeySummary(event);
                recordKeyEvent(summary, code, "dispatch_key");
            }
        }
        return super.dispatchKeyEvent(event);
    }

    private void recordKeyEvent(String summary, int code, String source) {
        keyCount++;
        lastKey = summary;
        Log.i(TAG, "event=key count=" + keyCount + " key=" + summary
                + " code=" + code + " src=" + source);
        updateKeyLog();
        setStatus("key #" + keyCount + ": " + summary);
    }

    private static boolean isModifierOnly(int code) {
        return code == KeyEvent.KEYCODE_SHIFT_LEFT || code == KeyEvent.KEYCODE_SHIFT_RIGHT
                || code == KeyEvent.KEYCODE_CTRL_LEFT || code == KeyEvent.KEYCODE_CTRL_RIGHT
                || code == KeyEvent.KEYCODE_ALT_LEFT || code == KeyEvent.KEYCODE_ALT_RIGHT
                || code == KeyEvent.KEYCODE_META_LEFT || code == KeyEvent.KEYCODE_META_RIGHT;
    }

    private static String formatKeySummary(KeyEvent event) {
        int code = event.getKeyCode();
        StringBuilder sb = new StringBuilder();
        if (event.isCtrlPressed()) {
            sb.append("CTRL+");
        }
        if (event.isAltPressed()) {
            sb.append("ALT+");
        }
        if (event.isShiftPressed() && !isAlphaOrDigit(code)) {
            sb.append("SHIFT+");
        }
        if (event.isMetaPressed()) {
            sb.append("META+");
        }
        if (sb.length() == 0 && code >= KeyEvent.KEYCODE_A && code <= KeyEvent.KEYCODE_Z) {
            return "CHAR";
        }
        if (sb.length() == 0 && code >= KeyEvent.KEYCODE_0 && code <= KeyEvent.KEYCODE_9) {
            return "DIGIT";
        }
        String raw = KeyEvent.keyCodeToString(code);
        if (raw.startsWith("KEYCODE_")) {
            raw = raw.substring("KEYCODE_".length());
        }
        sb.append(raw);
        return sb.toString();
    }

    private static boolean isAlphaOrDigit(int code) {
        return (code >= KeyEvent.KEYCODE_A && code <= KeyEvent.KEYCODE_Z)
                || (code >= KeyEvent.KEYCODE_0 && code <= KeyEvent.KEYCODE_9);
    }

    private final class SwipeTouchListener implements View.OnTouchListener {
        private float startX;
        private float startY;

        @Override
        public boolean onTouch(View v, MotionEvent event) {
            if (event.getActionMasked() == MotionEvent.ACTION_DOWN) {
                if (v.getParent() != null) {
                    v.getParent().requestDisallowInterceptTouchEvent(true);
                }
                startX = event.getX();
                startY = event.getY();
                return true;
            }
            if (event.getActionMasked() == MotionEvent.ACTION_UP) {
                int dx = Math.round(event.getX() - startX);
                int dy = Math.round(event.getY() - startY);
                if (Math.hypot(dx, dy) >= dp(8)) {
                    swipeCount++;
                    String msg = String.format(Locale.US, "swipe #%d dx=%d dy=%d", swipeCount, dx, dy);
                    swipeTrack.setText(String.format(Locale.US, "HUD Swipe Track\ndx=%d dy=%d (#%d)",
                            dx, dy, swipeCount));
                    setStatus(msg);
                }
                return true;
            }
            return true;
        }
    }

    private final class PinchTouchListener implements View.OnTouchListener {
        private boolean active;
        private float startSpan;
        private float lastSpan;

        @Override
        public boolean onTouch(View v, MotionEvent event) {
            if (event.getActionMasked() == MotionEvent.ACTION_DOWN && v.getParent() != null) {
                v.getParent().requestDisallowInterceptTouchEvent(true);
            }
            switch (event.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                    active = false;
                    break;
                case MotionEvent.ACTION_POINTER_DOWN:
                    if (event.getPointerCount() >= 2) {
                        active = true;
                        startSpan = span(event);
                        lastSpan = startSpan;
                    }
                    break;
                case MotionEvent.ACTION_MOVE:
                    if (active && event.getPointerCount() >= 2) {
                        lastSpan = span(event);
                    }
                    break;
                case MotionEvent.ACTION_POINTER_UP:
                case MotionEvent.ACTION_UP:
                    if (active && startSpan > 1f) {
                        pinchCount++;
                        float factor = lastSpan / startSpan;
                        String dir = factor >= 1f ? "expand" : "contract";
                        String label = String.format(Locale.US,
                                "HUD Pinch Zone\n%s %.2fx (#%d)", dir, factor, pinchCount);
                        pinchZone.setText(label);
                        setStatus(String.format(Locale.US,
                                "pinch #%d %s %.2fx", pinchCount, dir, factor));
                        active = false;
                    }
                    break;
                default:
                    break;
            }
            return true;
        }

        private float span(MotionEvent e) {
            float dx = e.getX(1) - e.getX(0);
            float dy = e.getY(1) - e.getY(0);
            return (float) Math.hypot(dx, dy);
        }
    }

    private void setStatus(String status) {
        lastStatus = status;
        if (statusView != null) {
            statusView.setText("status: " + status);
        }
    }

    private void updateKeyLog() {
        if (keyLogView != null) {
            keyLogView.setText("HUD Key Log: count=" + keyCount + " last=" + lastKey);
        }
    }

    private void updateHeader() {
        if (headerView != null) {
            headerView.setText(String.format(Locale.US,
                    "HUD Fixture   d=%d   r=%d", currentDisplayId(), currentRotation()));
        }
    }

    private void updateAllViews() {
        updateHeader();
        setStatus(lastStatus);
        updateKeyLog();
    }

    private int currentDisplayId() {
        Display d = getDisplay();
        return d != null ? d.getDisplayId() : -1;
    }

    private int currentRotation() {
        Display d = getDisplay();
        return d != null ? d.getRotation() : Surface.ROTATION_0;
    }

    private static int safeLen(EditText edit) {
        CharSequence text = edit.getText();
        return text == null ? 0 : text.length();
    }

    private TextView makeText(String text, int sp, boolean bold, int color) {
        TextView view = new TextView(this);
        view.setText(text);
        view.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        view.setTextColor(color);
        if (bold) {
            view.setTypeface(Typeface.DEFAULT_BOLD);
        }
        return view;
    }

    private TextView makeActionBox(String label, String idName, int bg, int border, int minHeightPx) {
        TextView view = new TextView(this);
        view.setText(label);
        view.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
        view.setTextColor(COLOR_TEXT);
        view.setTypeface(Typeface.DEFAULT_BOLD);
        view.setGravity(Gravity.CENTER);
        view.setMinHeight(minHeightPx);
        view.setPadding(dp(4), dp(4), dp(4), dp(4));
        view.setBackground(borderedBox(bg, border, 2, 6));
        identify(view, idName, label);
        return view;
    }

    private Button makeBorderedButton(String label, String idName, int bg, int border) {
        Button btn = new Button(this);
        btn.setText(label);
        btn.setAllCaps(false);
        btn.setTextSize(TypedValue.COMPLEX_UNIT_SP, 11);
        btn.setTextColor(COLOR_TEXT);
        btn.setBackground(borderedBox(bg, border, 2, 6));
        btn.setPadding(dp(6), dp(2), dp(6), dp(2));
        btn.setMinHeight(0);
        btn.setMinimumHeight(0);
        btn.setMinWidth(0);
        btn.setMinimumWidth(0);
        identify(btn, idName, label);
        return btn;
    }

    private Button makeUtilButton(String label, String idName, View.OnClickListener listener) {
        Button btn = makeBorderedButton(label, idName, COLOR_CARD, COLOR_MUTED);
        btn.setOnClickListener(listener);
        btn.setMinimumHeight(dp(34));
        btn.setMinHeight(dp(34));
        return btn;
    }

    private EditText makeEditText(String hint, String idName) {
        EditText edit = new EditText(this);
        edit.setHint(hint);
        edit.setSingleLine(true);
        edit.setShowSoftInputOnFocus(false);
        edit.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        edit.setTextColor(COLOR_TEXT);
        edit.setHintTextColor(COLOR_MUTED);
        edit.setSaveEnabled(false);
        edit.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
        edit.setBackground(borderedBox(COLOR_TEXT_BG, COLOR_TEXT_BORDER, 2, 6));
        edit.setPadding(dp(8), dp(4), dp(8), dp(4));
        identify(edit, idName, hint);
        return edit;
    }

    private void identify(View view, final String idName, String contentDesc) {
        view.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        view.setContentDescription(contentDesc);
        view.setAccessibilityDelegate(new View.AccessibilityDelegate() {
            @Override
            public void onInitializeAccessibilityNodeInfo(View host, AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(host, info);
                info.setViewIdResourceName(getPackageName() + ":id/" + idName);
            }
        });
    }

    private GradientDrawable borderedBox(int fillColor, int strokeColor, int strokeDp, int radiusDp) {
        GradientDrawable d = new GradientDrawable();
        d.setShape(GradientDrawable.RECTANGLE);
        d.setColor(fillColor);
        d.setStroke(dp(strokeDp), strokeColor);
        d.setCornerRadius(dp(radiusDp));
        return d;
    }

    private LinearLayout.LayoutParams matchWrap(int topDp, int bottomDp) {
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp.topMargin = dp(topDp);
        lp.bottomMargin = dp(bottomDp);
        return lp;
    }

    private LinearLayout.LayoutParams weightParams(int leftDp, int rightDp) {
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
        lp.leftMargin = dp(leftDp);
        lp.rightMargin = dp(rightDp);
        return lp;
    }

    private int dp(int value) {
        return Math.round(TypedValue.applyDimension(
                TypedValue.COMPLEX_UNIT_DIP, value, getResources().getDisplayMetrics()));
    }
}
