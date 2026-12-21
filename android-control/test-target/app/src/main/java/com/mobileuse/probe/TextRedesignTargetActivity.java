package com.mobileuse.probe;

import android.app.Activity;
import android.graphics.Color;
import android.os.Bundle;
import android.util.DisplayMetrics;
import android.view.Gravity;
import android.view.WindowInsets;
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
        DisplayMetrics metrics = getResources().getDisplayMetrics();
        int width = metrics.widthPixels > 0 ? metrics.widthPixels : 1264;
        int height = metrics.heightPixels > 0 ? metrics.heightPixels : 2780;
        editor = new TextProbeEditor(this, "target");
        editor.setId(R.id.target_real_editor);
        editor.setContentDescription("TR:target_real_editor");
        editor.behavior = "hint_target";
        editor.placeholder = "\u8f93\u5165\u5185\u5bb9";
        editor.setBackgroundColor(0xffeef4ff);
        editor.setTextColor(0xff152238);
        editor.setTextSize(18);
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                Math.round(width * 1024 / 1264f), Math.round(height * 180 / 2780f),
                Gravity.TOP | Gravity.LEFT);
        lp.leftMargin = Math.round(width * 120 / 1264f);
        lp.topMargin = Math.round(height * 260 / 2780f);
        root.addView(editor, lp);
        root.measure(android.view.View.MeasureSpec.makeMeasureSpec(width, android.view.View.MeasureSpec.EXACTLY),
                android.view.View.MeasureSpec.makeMeasureSpec(height, android.view.View.MeasureSpec.EXACTLY));
        root.layout(0, 0, width, height);
        editor.requestFocus();
        root.post(editor::requestFocus);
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
