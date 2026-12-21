package com.mobileuse.vnext.shizuku;

import android.app.UiAutomation;
import android.graphics.Rect;
import android.os.SystemClock;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityWindowInfo;

import com.mobileuse.vnext.shizuku.ShizukuHierarchyEvidence.DisplayFacts;

import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Timer;
import java.util.TimerTask;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

/** Connection-local editor copies. Never refresh, dispatch or query Android
 * while holding the registry lock. RPC workers own separate node copies. */
final class ShizukuTextSources {
    interface Displays {
        DisplayFacts read(int display);
    }

    private static final long IDLE_MS = 15 * 60_000L;
    private static final int LIMIT = 128;
    private final Map<String, Entry> entries = new LinkedHashMap<>(LIMIT, .75f, true);
    private final AtomicBoolean executing = new AtomicBoolean();
    private UiAutomation automation;
    private int connection;
    private DisplayFacts display;
    private String generation;
    private long next;

    private static final class Entry {
        final AccessibilityNodeInfo node;
        long used;
        Object lastFrame;
        boolean ambiguous;

        Entry(AccessibilityNodeInfo source, long now, Object frame) {
            lastFrame = frame;
            node = AccessibilityNodeInfo.obtain(source);
            used = now;
        }
    }

    private final Timer expiry = new Timer("mu-editor-expiry", true);

    ShizukuTextSources() {
        expiry.schedule(new TimerTask() {
            @Override public void run() {
                UiAutomation owner;
                synchronized (ShizukuTextSources.this) {
                    expire(SystemClock.elapsedRealtime());
                    owner = automation;
                }
                if (owner == null) return;
                int id = connectionId(owner);
                synchronized (ShizukuTextSources.this) {
                    if (owner == automation && connection != id) clear();
                }
            }
        }, 1000L, 1000L);
    }

    private static int connectionId(UiAutomation owner) {
        try {
            return (Integer) UiAutomation.class.getMethod("getConnectionId").invoke(owner);
        } catch (ReflectiveOperationException | RuntimeException unavailable) {
            return -1;
        }
    }

    private void clear() {
        for (Entry e : entries.values()) e.node.recycle();
        entries.clear();
        automation = null;
        display = null;
        generation = null;
    }

    private void expire(long now) {
        Iterator<Entry> it = entries.values().iterator();
        while (it.hasNext()) {
            Entry e = it.next();
            if (now - e.used >= IDLE_MS) {
                it.remove();
                e.node.recycle();
            }
        }
    }

    Frame frame(UiAutomation owner, DisplayFacts facts) {
        int id = connectionId(owner);
        synchronized (this) {
            if (id < 0 || facts == null) {
                clear();
                return null;
            }
            if (automation != owner || connection != id || !facts.sameAs(display)) {
                clear();
                automation = owner;
                connection = id;
                display = facts;
                generation = UUID.randomUUID().toString();
                next = 0;
            }
            expire(SystemClock.elapsedRealtime());
            return new Frame(generation);
        }
    }

    final class Frame {
        private final String epoch;
        private final Object marker = new Object();
        Frame(String epoch) { this.epoch = epoch; }

        String remember(AccessibilityNodeInfo node, int displayId) {
            synchronized (ShizukuTextSources.this) {
                if (epoch != generation || display == null || displayId != display.displayId) return null;
                long now = SystemClock.elapsedRealtime();
                String key = null;
                for (Map.Entry<String, Entry> item : entries.entrySet()) {
                    if (item.getValue().node.equals(node)) {
                        key = item.getKey();
                        break;
                    }
                }
                if (!node.isEditable() || node.isPassword()) {
                    if (key != null) invalidate(key, entries.get(key));
                    return null;
                }
                if (key != null) {
                    Entry e = entries.get(key);
                    if (e.lastFrame == marker) {
                        // Every duplicate in this frame has the same revoked key.
                        e.ambiguous = true;
                        return key;
                    }
                    if (!e.ambiguous) {
                        e.lastFrame = marker;
                        e.used = now;
                        return key;
                    }
                    invalidate(key, e);
                }
                if (entries.size() >= LIMIT) {
                    for (Map.Entry<String, Entry> candidate : entries.entrySet()) {
                        invalidate(candidate.getKey(), candidate.getValue());
                        break;
                    }
                }
                key = epoch + ":" + (++next);
                entries.put(key, new Entry(node, now, marker));
                return key;
            }
        }
    }

    private void invalidate(String key, Entry e) {
        if (entries.remove(key, e)) {
            e.node.recycle();
        }
    }

    private boolean matches(ShizukuSourceRequest r, Entry e) {
        return e != null && !e.ambiguous && display != null && display.displayId == r.display
                && e.node.getWindowId() == r.window
                && display.width == r.width && display.height == r.height;
    }

    Map<String, Object> execute(ShizukuSourceRequest r, UiAutomation owner, Displays displays) {
        if (!executing.compareAndSet(false, true)) throw new IllegalStateException();
        try {
            return run(r, owner, displays);
        } finally {
            executing.set(false);
        }
    }

    private Map<String, Object> run(ShizukuSourceRequest r, UiAutomation owner, Displays displays) {
        Map<String, Object> result = ShizukuSourceRequest.defaults(r);
        boolean set = r.text != null;
        Entry entry;
        AccessibilityNodeInfo node;
        synchronized (this) {
            long now = SystemClock.elapsedRealtime();
            expire(now);
            entry = entries.get(r.source);
            if (owner != automation || !matches(r, entry)) return result;
            entry.used = now;
            node = AccessibilityNodeInfo.obtain(entry.node);
        }
        try {
            boolean refreshed = set
                    ? refreshBeforeWrite(r, owner, displays, entry, node)
                    : refreshAfterWrite(r, owner, displays, entry, node);
            if (!refreshed) {
                synchronized (this) {
                    invalidate(r.source, entry);
                    resetSample(result);
                }
                return result;
            }
            synchronized (this) {
                if (entry.ambiguous || entries.get(r.source) != entry) return result;
                result.put("candidateCount", 1);
            }
            if (set) {
                android.os.Bundle args = new android.os.Bundle();
                args.putCharSequence(
                        AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, r.text);
                boolean accepted = node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args);
                result.put("issued", true);
                result.put("accepted", accepted);
                if (!refreshAfterWrite(r, owner, displays, entry, node)) {
                    synchronized (this) {
                        invalidate(r.source, entry);
                        resetSample(result);
                    }
                    return result;
                }
            }
            sample(result, node);
            synchronized (this) {
                if (entry.ambiguous || entries.get(r.source) != entry) {
                    resetSample(result);
                }
            }
            return result;
        } finally {
            node.recycle();
        }
    }

    private boolean sameSource(ShizukuSourceRequest r, UiAutomation owner, Displays displays,
            Entry entry, AccessibilityNodeInfo node) {
        DisplayFacts facts = displays.read(r.display);
        int id = connectionId(owner);
        synchronized (this) {
            return display != null && owner == automation && id == connection && display.sameAs(facts)
                    && entries.get(r.source) == entry && !entry.ambiguous && entry.node.equals(node);
        }
    }

    private boolean refreshBeforeWrite(ShizukuSourceRequest r, UiAutomation owner, Displays displays,
            Entry entry, AccessibilityNodeInfo node) {
        try {
            if (!node.refresh() || node.isPassword() || node.getWindowId() != r.window
                    || !r.pkg.equals(string(node.getPackageName()))
                    || !r.clazz.equals(string(node.getClassName()))
                    || !node.isFocused() || !node.isEditable() || !node.isEnabled()
                    || !node.isVisibleToUser()) return false;
            AccessibilityWindowInfo window = node.getWindow();
            if (window == null) return false;
            try {
                if (window.getId() != r.window || window.getDisplayId() != r.display) return false;
                Rect bounds = new Rect();
                Rect clip = new Rect();
                node.getBoundsInScreen(bounds);
                window.getBoundsInScreen(clip);
                if (!bounds.intersect(clip) || !bounds.intersect(0, 0, r.width, r.height)) return false;
            } finally {
                window.recycle();
            }
            return sameSource(r, owner, displays, entry, node);
        } catch (RuntimeException unavailable) {
            return false;
        }
    }

    private boolean refreshAfterWrite(ShizukuSourceRequest r, UiAutomation owner, Displays displays,
            Entry entry, AccessibilityNodeInfo node) {
        try {
            if (!node.refresh() || node.isPassword() || node.getWindowId() != r.window
                    || !r.pkg.equals(string(node.getPackageName()))) return false;
            return sameSource(r, owner, displays, entry, node);
        } catch (RuntimeException unavailable) {
            return false;
        }
    }

    private static String string(CharSequence value) {
        return value == null ? "" : value.toString();
    }

    private static void sample(Map<String, Object> result, AccessibilityNodeInfo node) {
        CharSequence rawText = node.getText();
        CharSequence rawHint = node.getHintText();
        result.put("value", node.isShowingHintText() || rawText == null ? "" : rawText.toString());
        result.put("hintMatchesText", rawHint != null && rawHint.length() > 0
                && rawText != null && rawHint.toString().equals(rawText.toString()));
        result.put("focused", node.isFocused());
    }

    private static void resetSample(Map<String, Object> result) {
        result.put("value", null);
        result.put("hintMatchesText", false);
        result.put("focused", false);
    }
}
