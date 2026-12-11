package com.mobileuse.probe;

import android.app.Activity;
import android.content.SharedPreferences;
import android.os.Bundle;
import android.util.Log;
import android.view.GestureDetector;
import android.view.MotionEvent;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

/**
 * Controlled touch counter for the coordinate gesture verification loop.
 *
 * <p>It records exactly the facts the device test needs: the display id the
 * page is running on, the double-tap callback count, and for pinch gestures the
 * fixed midpoint, start/end contact span and direction. Counters are shown in
 * the tree for a hierarchy read and written to SharedPreferences and logcat so
 * a host-side check can read them without a screenshot. No user data is read
 * or written.</p>
 */
public final class TouchCounterActivity extends Activity {
    private static final String TAG = "TouchCounter";
    private static final String PREFS = "touch_counter";

    private final GestureDetector.SimpleOnGestureListener doubleTapListener =
            new GestureDetector.SimpleOnGestureListener() {
                @Override
                public boolean onDoubleTap(MotionEvent event) {
                    doubleTaps++;
                    scale = scale >= 2.0f ? 1.0f : 2.0f;
                    last = "double_tap " + Math.round(event.getX()) + "," + Math.round(event.getY())
                            + " scale=" + String.format(java.util.Locale.US, "%.2f", scale);
                    persist("double_tap");
                    update();
                    return true;
                }
            };

    private GestureDetector detector;
    private int doubleTaps;
    private int pinches;
    private float scale = 1.0f;
    private String last = "none";

    private boolean pinchActive;
    private float pinchStartSpan;
    private float pinchMinSpan;
    private float pinchMaxSpan;
    private float pinchCenterX;
    private float pinchCenterY;
    private float pinchLastSpan;
    private int pinchMoves;
    private int pinchEvents;
    private boolean pinchAwaitingRelease;

    private TextView doubleView;
    private TextView pinchView;
    private TextView lastView;
    private TextView displayView;
    private TextView scaleView;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        detector = new GestureDetector(this, doubleTapListener);
        SharedPreferences prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
        doubleTaps = prefs.getInt("double_taps", 0);
        pinches = prefs.getInt("pinches", 0);
        last = prefs.getString("last", "none");
        scale = prefs.getFloat("scale", 1.0f);

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setPadding(64, 180, 64, 64);

        TextView title = new TextView(this);
        title.setText("Touch counter");
        title.setTextSize(30);
        root.addView(title);

        displayView = new TextView(this);
        displayView.setTextSize(22);
        root.addView(displayView);

        doubleView = new TextView(this);
        doubleView.setTextSize(24);
        root.addView(doubleView);

        pinchView = new TextView(this);
        pinchView.setTextSize(24);
        root.addView(pinchView);

        lastView = new TextView(this);
        lastView.setTextSize(20);
        root.addView(lastView);

        scaleView = new TextView(this);
        scaleView.setTextSize(24);
        root.addView(scaleView);

        View canvas = new View(this) {
            @Override
            public boolean onTouchEvent(MotionEvent event) {
                return handleTouch(event);
            }
        };
        canvas.setBackgroundColor(0xFFF2F2F2);
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f);
        params.topMargin = 40;
        root.addView(canvas, params);

        setContentView(root);
        update();
    }

    private boolean handleTouch(MotionEvent event) {
        detector.onTouchEvent(event);
        switch (event.getActionMasked()) {
            case MotionEvent.ACTION_DOWN:
                pinchActive = false;
                break;
            case MotionEvent.ACTION_POINTER_DOWN:
                if (event.getPointerCount() >= 2) {
                    pinchActive = true;
                    pinchStartSpan = span(event);
                    pinchMinSpan = pinchStartSpan;
                    pinchMaxSpan = pinchStartSpan;
                    pinchLastSpan = pinchStartSpan;
                    pinchCenterX = (event.getX(0) + event.getX(1)) / 2f;
                    pinchCenterY = (event.getY(0) + event.getY(1)) / 2f;
                    pinchMoves = 0;
                    pinchEvents = 2;
                }
                break;
            case MotionEvent.ACTION_MOVE:
                if (pinchActive && event.getPointerCount() >= 2) {
                    float current = span(event);
                    pinchLastSpan = current;
                    pinchMinSpan = Math.min(pinchMinSpan, current);
                    pinchMaxSpan = Math.max(pinchMaxSpan, current);
                    pinchMoves++;
                    pinchEvents++;
                }
                break;
            case MotionEvent.ACTION_POINTER_UP:
            case MotionEvent.ACTION_UP:
                if (event.getActionMasked() == MotionEvent.ACTION_UP && pinchAwaitingRelease) {
                    pinchEvents++;
                    pinchAwaitingRelease = false;
                    Log.i(TAG, "event=pinch_release display=" + getDisplayId()
                            + " events=" + pinchEvents + " count=" + pinches);
                }
                if (pinchActive) {
                    pinchEvents++;
                    if (event.getActionMasked() == MotionEvent.ACTION_UP) {
                        pinchEvents++;
                    }
                    finishPinch(pinchLastSpan);
                    pinchActive = false;
                }
                break;
            default:
                break;
        }
        return true;
    }

    private void finishPinch(float endSpan) {
        pinchAwaitingRelease = true;
        pinches++;
        String direction = endSpan >= pinchStartSpan ? "expand" : "contract";
        if (pinchStartSpan > 1.0f) {
            scale = Math.max(0.25f, Math.min(4.0f, scale * endSpan / pinchStartSpan));
        }
        last = String.format(java.util.Locale.US, "pinch %s %d,%d %.0f->%.0f scale=%.2f",
                direction, Math.round(pinchCenterX), Math.round(pinchCenterY),
                pinchStartSpan, endSpan, scale);
        Log.i(TAG, "event=pinch display=" + getDisplayId() + " direction=" + direction
                + " center=" + Math.round(pinchCenterX) + "," + Math.round(pinchCenterY)
                + " start=" + Math.round(pinchStartSpan)
                + " min=" + Math.round(pinchMinSpan)
                + " max=" + Math.round(pinchMaxSpan)
                + " end=" + Math.round(endSpan)
                + " moves=" + pinchMoves + " events=" + pinchEvents
                + " scale=" + String.format(java.util.Locale.US, "%.2f", scale)
                + " count=" + pinches);
        persist("pinch");
        update();
    }

    private static float span(MotionEvent event) {
        float dx = event.getX(1) - event.getX(0);
        float dy = event.getY(1) - event.getY(0);
        return (float) Math.sqrt(dx * dx + dy * dy);
    }

    private int getDisplayId() {
        if (getDisplay() != null) {
            return getDisplay().getDisplayId();
        }
        return -1;
    }

    private void persist(String event) {
        getSharedPreferences(PREFS, MODE_PRIVATE).edit()
                .putInt("double_taps", doubleTaps)
                .putInt("pinches", pinches)
                .putString("last", last)
                .putFloat("scale", scale)
                .commit();
        if ("double_tap".equals(event)) {
            Log.i(TAG, "event=double_tap display=" + getDisplayId()
                    + " count=" + doubleTaps + " last=" + last);
        }
    }

    private void update() {
        if (displayView == null) {
            return;
        }
        displayView.setText("display " + getDisplayId());
        doubleView.setText("double_tap " + doubleTaps);
        pinchView.setText("pinch " + pinches);
        scaleView.setText(String.format(java.util.Locale.US, "scale %.2f", scale));
        lastView.setText("last " + last);
    }
}