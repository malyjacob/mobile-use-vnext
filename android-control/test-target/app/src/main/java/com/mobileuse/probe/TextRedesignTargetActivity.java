package com.mobileuse.probe;

import android.app.Activity;
import android.graphics.Color;
import android.os.Bundle;
import android.view.Gravity;
import android.view.WindowInsets;
import android.view.View;
import android.widget.FrameLayout;

/** Jump target of the fake-box scenario: one auto-focused real EditText. */
public final class TextRedesignTargetActivity extends Activity {
    private FrameLayout root;
    private TextProbeEditor editor;

    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        TextRedesignState.targetActivityLaunched = true;
        getWindow().setDecorFitsSystemWindows(false);
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.WHITE);
        setContentView(root);
        getWindow().getInsetsController().hide(WindowInsets.Type.systemBars());
        root.post(this::build);
    }

    private int x(int design) { return Math.round(root.getWidth() * design / 1264f); }
    private int y(int design) { return Math.round(root.getHeight() * design / 2780f); }
    private int w(int design) { return Math.round(root.getWidth() * design / 1264f); }
    private int h(int design) { return Math.round(root.getHeight() * design / 2780f); }

    private void build() {
        if (isFinishing() || isDestroyed() || root.getWidth() == 0) return;
        editor = new TextProbeEditor(this, "target");
        editor.setId(R.id.target_real_editor);
        editor.setContentDescription("TR:target_real_editor");
        editor.behavior = "hint_target";
        editor.placeholder = "\u8f93\u5165\u5185\u5bb9";
        editor.setBackgroundColor(0xffeef4ff);
        editor.setTextColor(0xff152238);
        editor.setTextSize(18);
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(w(1024), h(180),
                Gravity.TOP | Gravity.LEFT);
        lp.leftMargin = x(120);
        lp.topMargin = y(260);
        root.addView(editor, lp);
        root.postOnAnimation(new Runnable() {
            int tries;
            @Override public void run() {
                if (isFinishing() || isDestroyed()) return;
                if (root.isLayoutRequested() || !editor.isLaidOut()) {
                    if (tries++ < 120) root.postOnAnimation(this);
                    return;
                }
                editor.requestFocus();
                if (!editor.isFocused() && tries++ < 120) {
                    root.postOnAnimation(this);
                    return;
                }
                TextRedesignState.displayId = root.getDisplay() != null
                        ? root.getDisplay().getDisplayId() : TextRedesignState.displayId;
            }
        });
    }

    @Override protected void onResume() {
        super.onResume();
        TextRedesignState.targetResumed = true;
        TextRedesignState.targetActivityLaunched = true;
        if (editor != null) editor.post(editor::requestFocus);
    }

    @Override protected void onPause() {
        TextRedesignState.targetResumed = false;
        super.onPause();
    }

    @Override protected void onDestroy() {
        if (TextRedesignState.targetEditor == editor) TextRedesignState.targetEditor = null;
        super.onDestroy();
    }
}
