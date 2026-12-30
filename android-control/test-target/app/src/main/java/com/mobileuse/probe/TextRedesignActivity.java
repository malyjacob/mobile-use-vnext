package com.mobileuse.probe;

import android.app.Activity;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Color;
import android.os.Bundle;
import android.os.SystemClock;
import android.text.Editable;
import android.text.InputFilter;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowInsets;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityEvent;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;

import java.util.Arrays;
import java.util.HashSet;
import java.util.Set;

/** Isolated text-redesign fixture matrix. All physical counters live in memory. */
public final class TextRedesignActivity extends Activity {
    static final String ACTION = "com.mobileuse.probe.TEXT_REDESIGN";
    static final Set<String> SCENES = new HashSet<>(Arrays.asList(
            "clear_hint_match", "clear_hint_unexposed", "clear_null_id_churn",
            "clear_auto_blur", "dual_focus_ref_and_submit", "dual_focus_coord_delayed",
            "richtext_normalize", "write_rejected_false", "fake_box_jump",
            "boundary_non_editable_and_password", "mcp_modes_parity",
            "prefix_decoration", "prefix_buffer", "prefix_exact"));

    private final BroadcastReceiver query = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) {
            boolean active = mainResumed || TextRedesignState.targetResumed;
            if (!active) return;
            if (intent.getIntExtra("generation", -1) != TextRedesignState.generation) return;
            int requested = intent.getIntExtra("instance", -1);
            if (requested != -1 && requested != TextRedesignState.instance) return;
            setResultData(TextRedesignState.json());
        }
    };

    private FrameLayout root;
    private boolean registered, mainResumed;
    private String scene;
    private int generation;
    private TextProbeEditor focusEditor;
    private final java.util.List<View> laidOut = new java.util.ArrayList<>();

    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        getWindow().setDecorFitsSystemWindows(false);
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.WHITE);
        setContentView(root);
        getWindow().getInsetsController().hide(WindowInsets.Type.systemBars());
        registerReceiver(query, new IntentFilter(ACTION), "android.permission.DUMP", null, RECEIVER_EXPORTED);
        registered = true;
        applyScene(getIntent());
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        applyScene(intent);
    }

    @Override protected void onResume() {
        super.onResume();
        mainResumed = true;
        TextRedesignState.mainResumed = true;
    }

    @Override protected void onPause() {
        mainResumed = false;
        TextRedesignState.mainResumed = false;
        super.onPause();
    }

    @Override protected void onDestroy() {
        if (registered) unregisterReceiver(query);
        registered = false;
        super.onDestroy();
    }

    private void applyScene(Intent intent) {
        String requested = intent.getStringExtra("scene");
        int requestedGeneration = intent.getIntExtra("generation", -1);
        if (requested == null || !SCENES.contains(requested) || requestedGeneration < 0) {
            finish();
            return;
        }
        scene = requested;
        generation = requestedGeneration;
        int instance = (int) (SystemClock.elapsedRealtimeNanos() & 0x7fffffff);
        if (instance == 0) instance = 1;
        TextRedesignState.reset(instance, generation, scene);
        TextRedesignState.mainResumed = mainResumed;
        root.removeAllViews();
        root.setFocusable(false);
        root.setFocusableInTouchMode(false);
        laidOut.clear();
        focusEditor = null;
        root.post(this::buildScene);
    }

    private int x(int design) { return Math.round(root.getWidth() * design / 1264f); }
    private int y(int design) { return Math.round(root.getHeight() * design / 2780f); }
    private int w(int design) { return Math.round(root.getWidth() * design / 1264f); }
    private int h(int design) { return Math.round(root.getHeight() * design / 2780f); }

    private <T extends View> T place(T view, int left, int top, int width, int height) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(width, height, Gravity.TOP | Gravity.LEFT);
        lp.leftMargin = left;
        lp.topMargin = top;
        root.addView(view, lp);
        laidOut.add(view);
        return view;
    }

    private TextProbeEditor editor(String role, int id, String token) {
        TextProbeEditor v = new TextProbeEditor(this, role);
        v.setId(id);
        v.setContentDescription(token);
        v.setBackgroundColor(0xffeef4ff);
        v.setTextColor(0xff152238);
        v.setTextSize(18);
        return v;
    }

    private void buildScene() {
        if (isFinishing() || isDestroyed() || root.getWidth() == 0) return;
        int left = x(120), width = w(1024);
        switch (scene) {
            case "clear_hint_match": {
                TextProbeEditor primary = editor("primary", R.id.editor_hint_match, "TR:editor_hint_match");
                primary.behavior = "hint_match";
                primary.placeholder = "\u641c\u7d22\u6d4b\u8bd5\u9879";
                primary.setText("hello");
                place(primary, left, y(300), width, h(180));
                focusEditor = primary;
                TextProbeEditor guard = editor("other", R.id.editor_hint_nonempty_guard, "TR:editor_hint_nonempty_guard");
                guard.behavior = "hint_match";
                guard.placeholder = "\u641c\u7d22\u6d4b\u8bd5\u9879";
                guard.setFilters(new InputFilter[]{new InputFilter() {
                    @Override public CharSequence filter(CharSequence source, int start, int end,
                            android.text.Spanned dest, int dstart, int dend) {
                        return "";
                    }
                }});
                place(guard, left, y(650), width, h(180));
                break;
            }
            case "clear_hint_unexposed": {
                TextProbeEditor primary = editor("primary", R.id.editor_hint_unexposed, "TR:editor_hint_unexposed");
                primary.behavior = "hint_unexposed";
                primary.placeholder = "\u5360\u4f4d\u63d0\u793a";
                primary.setText("hello");
                place(primary, left, y(300), width, h(180));
                focusEditor = primary;
                break;
            }
            case "clear_null_id_churn": {
                TextProbeEditor primary = editor("primary", R.id.editor_null_churn, "TR:editor_null_churn");
                primary.behavior = "null_churn";
                primary.idChurn = true;
                primary.setText("line1\nline2");
                primary.addTextChangedListener(new TextWatcher() {
                    @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
                    @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
                    @Override public void afterTextChanged(Editable s) {
                        if (s.length() == 0 && primary.getId() == R.id.editor_null_churn) {
                            primary.setId(R.id.editor_null_churn_alt);
                            TextRedesignState.idChurnCount++;
                        }
                    }
                });
                place(primary, left, y(300), width, h(180));
                focusEditor = primary;
                break;
            }
            case "clear_auto_blur": {
                root.setFocusable(true);
                root.setFocusableInTouchMode(true);
                TextProbeEditor primary = editor("primary", R.id.editor_auto_blur, "TR:editor_auto_blur");
                primary.setText("draft");
                primary.addTextChangedListener(new TextWatcher() {
                    @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
                    @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
                    @Override public void afterTextChanged(Editable s) {
                        if (s.length() == 0) {
                            primary.clearFocus();
                            root.requestFocus();
                        }
                    }
                });
                place(primary, left, y(300), width, h(180));
                focusEditor = primary;
                break;
            }
            case "prefix_decoration":
            case "prefix_buffer":
            case "prefix_exact": {
                TextProbeEditor primary = editor("primary", R.id.editor_primary, "TR:editor_primary");
                primary.behavior = scene;
                if ("prefix_buffer".equals(scene)) {
                    // Same accessibility string as prefix_decoration, different real buffer.
                    primary.setFilters(new InputFilter[]{(source, start, end, dest, dstart, dend) ->
                            start == end ? null : TextProbeEditor.PREFIX + source.subSequence(start, end)});
                }
                place(primary, left, y(300), width, h(180));
                focusEditor = primary;
                placeSubmitButton();
                break;
            }
            case "dual_focus_ref_and_submit":
            case "dual_focus_coord_delayed": {
                boolean delayed = scene.equals("dual_focus_coord_delayed");
                TextProbeEditor primary = editor("primary", R.id.editor_primary, "TR:editor_primary");
                if (delayed) {
                    primary.delayedFocus = true;
                    primary.setFocusableInTouchMode(false);
                    primary.setFocusable(true);
                    primary.setClickable(true);
                    primary.setOnClickListener(ignored -> { });
                }
                place(primary, left, y(300), width, h(180));
                if (!delayed) focusEditor = primary;
                TextProbeEditor ghost = editor("ghost", R.id.editor_ghost, "TR:editor_ghost");
                ghost.ghostFocus = true;
                place(ghost, left, y(650), width, h(180));
                placeSubmitButton();
                break;
            }
            case "richtext_normalize": {
                TextProbeEditor ws = editor("other", R.id.editor_ws, "TR:editor_ws");
                ws.setFilters(new InputFilter[]{new InputFilter() {
                    @Override public CharSequence filter(CharSequence source, int start, int end,
                            android.text.Spanned dest, int dstart, int dend) {
                        String value = source.subSequence(start, end).toString();
                        String replaced = value.replace('\n', ' ');
                        return replaced.equals(value) ? null : replaced;
                    }
                }});
                place(ws, left, y(300), width, h(160));
                focusEditor = ws;
                TextProbeEditor trunc = editor("other", R.id.editor_trunc, "TR:editor_trunc");
                trunc.setFilters(new InputFilter[]{new InputFilter.LengthFilter(5)});
                place(trunc, left, y(600), width, h(160));
                TextProbeEditor keep = editor("other", R.id.editor_keep_nl, "TR:editor_keep_nl");
                keep.setText("abc");
                keep.setFilters(new InputFilter[]{new InputFilter() {
                    @Override public CharSequence filter(CharSequence source, int start, int end,
                            android.text.Spanned dest, int dstart, int dend) {
                        if (source.length() == 0) return "\n";
                        return null;
                    }
                }});
                place(keep, left, y(900), width, h(160));
                placeSubmitButton(1180);
                break;
            }
            case "write_rejected_false": {
                TextProbeEditor primary = editor("primary", R.id.editor_reject, "TR:editor_reject");
                primary.behavior = "reject";
                primary.setText("keep");
                place(primary, left, y(300), width, h(180));
                focusEditor = primary;
                TextProbeEditor empty = editor("reject_empty", R.id.editor_reject_empty, "TR:editor_reject_empty");
                empty.behavior = "reject_empty";
                empty.setText("keep");
                place(empty, left, y(650), width, h(180));
                placeSubmitButton();
                break;
            }
            case "fake_box_jump": {
                Button fake = new Button(this);
                fake.setId(R.id.fake_input_btn);
                fake.setContentDescription("TR:fake_input_btn");
                fake.setText("Open input");
                fake.setOnClickListener(ignored -> {
                    TextRedesignState.fakeBtnClicks++;
                    root.postDelayed(() -> {
                        if (isFinishing() || isDestroyed()) return;
                        Intent target = new Intent(TextRedesignActivity.this, TextRedesignTargetActivity.class);
                        target.addFlags(Intent.FLAG_ACTIVITY_NO_ANIMATION);
                        startActivity(target);
                    }, 180);
                });
                place(fake, left, y(700), width, h(200));
                break;
            }
            case "boundary_non_editable_and_password": {
                TextProbeEditor password = editor("primary", R.id.password_editor, "TR:password_editor");
                password.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
                place(password, left, y(300), width, h(160));
                View pad = new View(this) {
                    @Override public boolean onTouchEvent(MotionEvent event) {
                        if (event.getActionMasked() == MotionEvent.ACTION_UP) {
                            TextRedesignState.nonEditableClicks++;
                        }
                        return true;
                    }
                };
                pad.setId(R.id.non_editable_pad);
                pad.setContentDescription("TR:non_editable_pad");
                pad.setFocusable(true);
                pad.setFocusableInTouchMode(true);
                pad.setClickable(true);
                pad.setBackgroundColor(0xffddeeff);
                place(pad, left, y(700), width, h(200));
                break;
            }
            default:
                break;
        }
        root.postOnAnimation(new Runnable() {
            int tries;
            @Override public void run() {
                if (isFinishing() || isDestroyed()) return;
                if (root.isLayoutRequested() || root.getWidth() == 0) {
                    if (tries++ < 120) root.postOnAnimation(this);
                    return;
                }
                boolean layoutDone = true;
                for (View view : laidOut) layoutDone &= view.isLaidOut();
                if (focusEditor != null && !focusEditor.isFocused()) focusEditor.requestFocus();
                if (!layoutDone || (focusEditor != null && !focusEditor.isFocused())) {
                    if (tries++ < 120) root.postOnAnimation(this);
                    return;
                }
                TextRedesignState.displayId = root.getDisplay() != null
                        ? root.getDisplay().getDisplayId() : -1;
                TextRedesignState.ready = true;
            }
        });
    }

    private void placeSubmitButton() {
        placeSubmitButton(1000);
    }

    private void placeSubmitButton(int topDesign) {
        Button submit = new Button(this);
        submit.setId(R.id.btn_submit);
        submit.setContentDescription("TR:btn_submit");
        submit.setText("Submit");
        submit.setOnClickListener(ignored -> TextRedesignState.submitBtnClicks++);
        place(submit, x(342), y(topDesign), w(580), h(160));
    }
}

/** Process-local physical facts for one scene launch. Never stores text or coordinates. */
final class TextRedesignState {
    static volatile int instance, generation, displayId = -1;
    static volatile String scene = "";
    static volatile boolean ready, mainResumed, targetResumed, targetActivityLaunched;
    static volatile int primarySetTextCalls, ghostSetTextCalls, selectionCalls, rejectEmptySetTextCalls;
    static volatile int primaryFocusTaps, idChurnCount, enterKeyCalls, submitBtnClicks;
    static volatile int fakeBtnClicks, nonEditableClicks, targetSetTextCalls;
    static volatile TextProbeEditor primaryEditor, targetEditor, rejectEmptyEditor;

    private TextRedesignState() {}

    static void reset(int nextInstance, int nextGeneration, String nextScene) {
        instance = nextInstance;
        generation = nextGeneration;
        scene = nextScene;
        displayId = -1;
        ready = false;
        mainResumed = false;
        targetResumed = false;
        targetActivityLaunched = false;
        primarySetTextCalls = 0;
        ghostSetTextCalls = 0;
        selectionCalls = 0;
        rejectEmptySetTextCalls = 0;
        primaryFocusTaps = 0;
        idChurnCount = 0;
        enterKeyCalls = 0;
        submitBtnClicks = 0;
        fakeBtnClicks = 0;
        nonEditableClicks = 0;
        targetSetTextCalls = 0;
        primaryEditor = null;
        targetEditor = null;
        rejectEmptyEditor = null;
    }

    static void bindPrimary(TextProbeEditor editor) {
        primaryEditor = editor;
    }

    static void bindTarget(TextProbeEditor editor) {
        targetEditor = editor;
    }

    static void bindRejectEmpty(TextProbeEditor editor) {
        rejectEmptyEditor = editor;
    }

    private static int codePoints(EditText editor) {
        if (editor == null) return 0;
        Editable text = editor.getText();
        if (text == null) return 0;
        String value = text.toString();
        return Character.codePointCount(value, 0, value.length());
    }

    static String json() {
        TextProbeEditor primary = primaryEditor;
        TextProbeEditor target = targetEditor;
        TextProbeEditor rejectEmpty = rejectEmptyEditor;
        StringBuilder b = new StringBuilder();
        b.append('{');
        put(b, "instance", instance);
        put(b, "generation", generation);
        put(b, "display_id", displayId);
        b.append("\"scene\":\"").append(scene.replace("\"", "")).append("\",");
        put(b, "ready", ready);
        put(b, "main_resumed", mainResumed);
        put(b, "target_resumed", targetResumed);
        put(b, "primary_set_text_calls", primarySetTextCalls);
        put(b, "reject_empty_set_text_calls", rejectEmptySetTextCalls);
        put(b, "ghost_set_text_calls", ghostSetTextCalls);
        put(b, "set_selection_calls", selectionCalls);
        put(b, "primary_buffer_len", codePoints(primary));
        put(b, "reject_empty_buffer_len", codePoints(rejectEmpty));
        put(b, "primary_focused", primary != null && primary.isFocused());
        put(b, "primary_focus_taps", primaryFocusTaps);
        put(b, "id_churn_count", idChurnCount);
        put(b, "enter_key_calls", enterKeyCalls);
        put(b, "submit_btn_clicks", submitBtnClicks);
        put(b, "fake_btn_clicks", fakeBtnClicks);
        put(b, "non_editable_clicks", nonEditableClicks);
        put(b, "target_activity_launched", targetActivityLaunched && targetResumed);
        put(b, "target_set_text_calls", targetSetTextCalls);
        put(b, "target_buffer_len", codePoints(target));
        put(b, "target_focused", target != null && target.isFocused());
        if (b.charAt(b.length() - 1) == ',') b.setLength(b.length() - 1);
        b.append('}');
        return b.toString();
    }

    private static void put(StringBuilder b, String key, boolean value) {
        b.append('"').append(key).append("\":").append(value).append(',');
    }

    private static void put(StringBuilder b, String key, int value) {
        b.append('"').append(key).append("\":").append(value).append(',');
    }
}

/** One instrumented EditText: counts physical actions without forging them. */
class TextProbeEditor extends EditText {
    static final String PREFIX = "搜索, ";
    final String role;
    String behavior = "";
    String placeholder = "";
    boolean ghostFocus, idChurn, delayedFocus;
    private boolean touchDown;

    TextProbeEditor(Context context, String role) {
        super(context);
        this.role = role;
        setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        if ("primary".equals(role)) TextRedesignState.bindPrimary(this);
        if ("target".equals(role)) TextRedesignState.bindTarget(this);
        if ("reject_empty".equals(role)) TextRedesignState.bindRejectEmpty(this);
    }

    @Override public void onInitializeAccessibilityNodeInfo(AccessibilityNodeInfo info) {
        super.onInitializeAccessibilityNodeInfo(info);
        if (ghostFocus) {
            info.setFocused(true);
        }
        if ("reject_empty".equals(behavior)) {
            info.setText("");
            return;
        }
        Editable text = getText();
        boolean empty = text == null || text.length() == 0;
        if (behavior.startsWith("prefix_")) {
            info.setShowingHintText(empty);
            info.setHintText("recommendation");
            if (empty) info.setText(PREFIX);
            else if ("prefix_decoration".equals(behavior)) info.setText(PREFIX + text);
            return;
        }
        if (empty) {
            switch (behavior) {
                case "hint_match":
                case "hint_target":
                    info.setShowingHintText(false);
                    info.setText(placeholder);
                    info.setHintText(placeholder);
                    break;
                case "hint_unexposed":
                    info.setShowingHintText(false);
                    info.setText(placeholder);
                    info.setHintText(null);
                    break;
                case "null_churn":
                    info.setText(null);
                    break;
                default:
                    break;
            }
        }
    }

    @Override public boolean performAccessibilityAction(int action, Bundle arguments) {
        if (action == AccessibilityNodeInfo.ACTION_SET_SELECTION) {
            TextRedesignState.selectionCalls++;
            return super.performAccessibilityAction(action, arguments);
        }
        if (action == AccessibilityNodeInfo.ACTION_SET_TEXT) {
            if ("primary".equals(role)) TextRedesignState.primarySetTextCalls++;
            else if ("reject_empty".equals(role)) TextRedesignState.rejectEmptySetTextCalls++;
            else if ("ghost".equals(role)) TextRedesignState.ghostSetTextCalls++;
            else if ("target".equals(role)) TextRedesignState.targetSetTextCalls++;
            if ("reject".equals(behavior) || "reject_empty".equals(behavior)) return false;
        }
        return super.performAccessibilityAction(action, arguments);
    }

    @Override public boolean dispatchTouchEvent(MotionEvent event) {
        int action = event.getActionMasked();
        if ("primary".equals(role) && action == MotionEvent.ACTION_DOWN) {
            TextRedesignState.primaryFocusTaps++;
        }
        if (delayedFocus) {
            if (action == MotionEvent.ACTION_DOWN) {
                touchDown = true;
                return true;
            }
            if (action == MotionEvent.ACTION_UP && touchDown) {
                touchDown = false;
                postDelayed(() -> {
                    if (isAttachedToWindow()) {
                        setFocusableInTouchMode(true);
                        requestFocus();
                    }
                }, 80);
                return true;
            }
            if (action == MotionEvent.ACTION_CANCEL) {
                touchDown = false;
            }
            return true;
        }
        return super.dispatchTouchEvent(event);
    }

    @Override public boolean onKeyDown(int keyCode, KeyEvent event) {
        if (keyCode == KeyEvent.KEYCODE_ENTER) TextRedesignState.enterKeyCalls++;
        return super.onKeyDown(keyCode, event);
    }

    @Override public void onEditorAction(int actionCode) {
        TextRedesignState.enterKeyCalls++;
        super.onEditorAction(actionCode);
    }

    @Override public void sendAccessibilityEvent(int eventType) {
        // Suppress selection/content event side channels during measurements.
        if (eventType == AccessibilityEvent.TYPE_VIEW_TEXT_SELECTION_CHANGED) return;
        super.sendAccessibilityEvent(eventType);
    }
}
