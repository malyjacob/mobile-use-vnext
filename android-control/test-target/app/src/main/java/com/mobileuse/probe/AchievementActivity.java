package com.mobileuse.probe;

import android.app.Activity;
import android.app.Dialog;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Color;
import android.graphics.Insets;
import android.graphics.drawable.ColorDrawable;
import android.os.Bundle;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowInsets;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.PopupWindow;
import android.widget.ScrollView;
import android.widget.TextView;

import java.io.InputStream;
import java.util.HashMap;
import java.util.Map;
import java.util.Scanner;

/** Test-only, offline achievement screen. Use a fresh instance for each independent trial. */
public final class AchievementActivity extends Activity {
    private static final String QUERY = "com.mobileuse.probe.ACHIEVEMENT";
    private final Map<String,Integer> facts = new HashMap<>();
    private FrameLayout root, overlay;
    private Dialog dialog;
    private PopupWindow popup;
    private WebView web;
    private String scene;
    private boolean autoOpen;
    private int width, height;
    private TextView hiddenRow;

    private void inc(String key) {
        facts.put(key, facts.getOrDefault(key, 0) + 1);
    }

    // The receiver only reports numeric fixture state. It cannot evaluate caller-supplied JS.
    private final BroadcastReceiver query = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent intent) {
            if (!hasWindowFocus() && dialog == null && popup == null) return;
            if (intent.getBooleanExtra("advance", false) && web != null && scene.startsWith("D")) {
                web.evaluateJavascript("advance()", null);
            }
            StringBuilder data = new StringBuilder();
            for (Map.Entry<String,Integer> e : facts.entrySet()) {
                data.append(e.getKey()).append('=').append(e.getValue()).append(';');
            }
            setResultData(data.toString());
        }
    };

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        scene = getIntent().getStringExtra("scene");
        if (scene == null || !scene.matches("W1|W2[A-G]|W3[1-3]|B[1-7]|N[1-5]|D[1-8]")) scene = "W1";
        autoOpen = getIntent().getBooleanExtra("open", false);
        registerReceiver(query, new IntentFilter(QUERY), "android.permission.DUMP", null, RECEIVER_EXPORTED);
        root = new FrameLayout(this);
        root.setBackgroundColor(Color.WHITE);
        setContentView(root);
        root.post(this::setup);
    }

    private int x(int design) { return Math.round(width * design / 1264f); }
    private int y(int design) { return Math.round(height * design / 2780f); }

    private void place(FrameLayout parent, View child, int l, int t, int w, int h) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(w,h,Gravity.TOP|Gravity.LEFT);
        lp.leftMargin = l;
        lp.topMargin = t;
        parent.addView(child,lp);
    }

    private TextView label(String s, int color, int size) {
        TextView v = new TextView(this);
        v.setText(s);
        v.setTextColor(color);
        v.setTextSize(android.util.TypedValue.COMPLEX_UNIT_PX, x(size));
        v.setGravity(Gravity.CENTER);
        return v;
    }

    private TextView action(String text, Runnable run) {
        TextView v = label(text, 0xff20242c, 46);
        v.setOnClickListener(ignored -> run.run());
        return v;
    }

    private void setup() {
        if (isFinishing() || isDestroyed()) return;
        width = root.getWidth();
        height = root.getHeight();
        Insets bars = root.getRootWindowInsets().getInsets(
                WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
        int top = Math.max(bars.top, y(154));
        int listTop = top + y(140);
        if (scene.matches("N[123]")) {
            nativePage(listTop, bars.bottom);
        } else {
            web = new WebView(this);
            web.getSettings().setJavaScriptEnabled(true);
            web.getSettings().setAllowFileAccess(false);
            web.getSettings().setAllowContentAccess(false);
            web.getSettings().setBlockNetworkLoads(true);
            web.setWebViewClient(new WebViewClient() {
                @Override public boolean shouldOverrideUrlLoading(WebView v, android.webkit.WebResourceRequest r) {
                    return true;
                }
            });
            web.addJavascriptInterface(new Signals(), "fixture");
            place(root,web,0,top,width,height-top);
            try (InputStream stream = getResources().openRawResource(R.raw.achievements);
                 Scanner in = new Scanner(stream,"UTF-8").useDelimiter("\\A")) {
                String html = in.next().replace("@SCENE@",scene)
                        .replace("@OPEN@",Boolean.toString(autoOpen))
                        .replace("@TOP@",Integer.toString(top))
                        .replace("@WIDTH@",Integer.toString(width))
                        .replace("@HEIGHT@",Integer.toString(height))
                        .replace("@BOTTOM@",Integer.toString(bars.bottom));
                web.loadDataWithBaseURL("https://fixture.invalid/",html,"text/html","UTF-8",null);
            } catch (java.io.IOException e) {
                facts.put("failed",1);
            }
        }
        place(root, action("‹", this::finish), 0,top,x(112),y(140));
        place(root, action("···", () -> inc("menu")), width-x(142),top,x(142),y(140));
    }

    public final class Signals {
        @JavascriptInterface public void put(String key, int value) {
            if (!key.matches("surface|moving|shown|ready|open|close|show|hide|bg|button|mask|focus|panel|scroll|state|filter|selected|advanced|changed|hit|x|y|toggle|reset|details|category|native|submit|animating")) return;
            runOnUiThread(() -> {
                if (isDestroyed()) return;
                if ("native".equals(key)) openNative();
                else facts.put(key,value);
            });
        }
    }

    private void nativePage(int top, int bottom) {
        place(root,label("成就列表       成就墙",0xff161a22,50),0,top-y(140),width,y(140));
        ScrollView scroll = new ScrollView(this);
        LinearLayout list = new LinearLayout(this);
        list.setOrientation(LinearLayout.VERTICAL);
        list.addView(label("星露谷物语    ·    0/19    0/30    0/49",0xff20242c,47),width,y(210));
        list.addView(action("展示隐藏成就",this::openNative),width,y(145));
        String[] titles = {"牛仔","拉帮结派","网络交友","万人迷","厨子","副主厨师","美食大厨","节节高升","富裕生活"};
        for (int i=0;i<36;i++) {
            TextView row = action((i<titles.length ? titles[i] : "农场挑战 " + (i+1)) + "        未完成", () -> inc("bg"));
            row.setBackgroundColor(i%2==0 ? 0xfff6f7fa : Color.WHITE);
            list.addView(row,width,y(246));
            if (i==7) hiddenRow=row;
        }
        hiddenRow.setText("隐藏成就        未完成");
        scroll.addView(list);
        scroll.setOnScrollChangeListener((v,a,b,c,d) -> facts.put("scroll",b));
        place(root,scroll,0,top,width,height-top-bottom);
        facts.put("ready",1);
        if (autoOpen) openNative();
    }

    private void openNative() {
        if (overlay != null || dialog != null || popup != null) return;
        inc("open");
        FrameLayout card = new FrameLayout(this) {
            @Override public boolean dispatchTouchEvent(MotionEvent event) {
                if (event.getActionMasked() == MotionEvent.ACTION_DOWN) {
                    inc("hit");
                    facts.put("surface",1);
                    facts.put("x",Math.round(event.getRawX()));
                    facts.put("y",Math.round(event.getRawY()));
                }
                return super.dispatchTouchEvent(event);
            }
        };
        android.graphics.drawable.GradientDrawable shape = new android.graphics.drawable.GradientDrawable();
        shape.setColor(Color.WHITE);
        shape.setCornerRadius(x(45));
        card.setBackground(shape);
        place(card,label("是否展示隐藏成就？",0xff171c26,56),0,y(48),x(1000),y(110));
        place(card,label("选择展示将显示所有成就信息\n存在剧透风险",0xff707684,44),0,y(169),x(1000),y(163));
        TextView yes = action("展示", () -> choose(true));
        TextView no = action("不展示", () -> choose(false));
        yes.setBackgroundColor(0xffedf0f5);
        no.setBackgroundColor(0xff202530);
        no.setTextColor(Color.WHITE);
        place(card,yes,x(62),y(408),x(424),y(143));
        place(card,no,x(515),y(408),x(424),y(143));
        if ("N1".equals(scene) || "N4".equals(scene)) {
            dialog = new Dialog(this);
            dialog.requestWindowFeature(android.view.Window.FEATURE_NO_TITLE);
            dialog.setContentView(card);
            dialog.getWindow().setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            dialog.setCancelable(false);
            dialog.show();
            dialog.getWindow().setLayout(x(1000),y(600));
        } else {
            overlay = new FrameLayout(this);
            overlay.setBackgroundColor(0x80000000);
            overlay.setOnClickListener(v -> { inc("mask"); closeNative(); });
            card.setClickable(true);
            place(overlay,card,x(132),y(1090),x(1000),y(600));
            if ("N3".equals(scene)) {
                popup = new PopupWindow(overlay,width,height,true);
                popup.setInputMethodMode(PopupWindow.INPUT_METHOD_NOT_NEEDED);
                popup.showAtLocation(root,Gravity.TOP|Gravity.LEFT,0,0);
            } else root.addView(overlay);
        }
    }

    private void choose(boolean show) {
        inc(show?"show":"hide");
        facts.put("state",show?1:0);
        if (hiddenRow != null) hiddenRow.setText((show?"节节高升":"隐藏成就")+"        未完成");
        if (web != null) web.evaluateJavascript("reveal("+show+")",null);
        closeNative();
    }

    private void closeNative() {
        if (popup != null) popup.dismiss();
        if (dialog != null) dialog.dismiss();
        if (overlay != null && overlay.getParent()==root) root.removeView(overlay);
        overlay=null;
        popup=null;
        dialog=null;
        inc("close");
    }

    @Override protected void onDestroy() {
        unregisterReceiver(query);
        if (popup!=null) popup.dismiss();
        if (dialog!=null) dialog.dismiss();
        if (web!=null) {
            root.removeView(web);
            web.destroy();
        }
        super.onDestroy();
    }
}
