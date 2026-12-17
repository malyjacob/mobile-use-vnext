package com.mobileuse.vnext.shizuku;

import android.app.UiAutomation;
import android.graphics.Rect;
import android.os.Bundle;
import android.os.SystemClock;
import android.text.Spanned;
import android.view.accessibility.AccessibilityEvent;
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
    private static final long WATCH_MS = 15_000L;
    private static final int LIMIT = 128;
    private final Map<String, Entry> entries = new LinkedHashMap<>(LIMIT, .75f, true);
    private final AtomicBoolean executing = new AtomicBoolean();
    private UiAutomation automation;
    private int connection;
    private DisplayFacts display;
    private String generation;
    private long next;
    private Watch current;
    // A close can arrive on another HTTP worker while set is refreshing.
    private ShizukuSourceRequest pending;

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

    private static final class Watch {
        final Entry entry;
        final String token;
        final ShizukuTextListener listener;
        final Long identity;
        final ShizukuTextEvidence facts;
        long used;

        Watch(Entry entry, ShizukuSourceRequest r, ShizukuTextListener listener, Long identity) {
            this.entry = entry;
            token = r.watch;
            this.listener = listener;
            this.identity = identity;
            facts = new ShizukuTextEvidence(r.text, identity != null, SystemClock.uptimeMillis());
            used = SystemClock.elapsedRealtime();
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
        current = null;
        pending = null;
        for (Entry e : entries.values()) e.node.recycle();
        entries.clear();
        automation = null;
        generation = null;
    }

    private void expire(long now) {
        if (current != null && now - current.used >= WATCH_MS) current = null;
        Iterator<Entry> it = entries.values().iterator();
        while (it.hasNext()) {
            Entry e = it.next();
            if (now - e.used >= IDLE_MS && (current == null || current.entry != e)) {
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
                if (epoch != generation || displayId != display.displayId) return null;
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
                        if (current != null && current.entry == e) current = null;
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
                        Entry oldest = candidate.getValue();
                        if (current == null || current.entry != oldest) {
                            invalidate(candidate.getKey(), oldest);
                            break;
                        }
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
            if (current != null && current.entry == e) current = null;
            e.node.recycle();
        }
    }

    synchronized void receive(ShizukuTextListener listener, AccessibilityEvent event, long source) {
        Watch w = current;
        if (w == null || w.listener != listener || !w.facts.listening
                || event.getWindowId() != w.entry.node.getWindowId()) return;
        if ((int) source == Integer.MAX_VALUE) {
            gap(listener);
            return;
        }
        if (source != w.identity.longValue()) return;
        int type = event.getEventType();
        w.facts.record(event.getEventTime(), SystemClock.uptimeMillis(),
                type == AccessibilityEvent.TYPE_VIEW_TEXT_SELECTION_CHANGED,
                type == AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                event.getText(), event.getFromIndex(), event.getToIndex());
    }

    synchronized void gap(ShizukuTextListener listener) {
        if (current != null && current.listener == listener) {
            current.facts.lose(SystemClock.uptimeMillis());
        }
    }

    private boolean matches(ShizukuSourceRequest r, Entry e) {
        return e != null && !e.ambiguous && display.displayId == r.display && e.node.getWindowId() == r.window
                && display.width == r.width && display.height == r.height;
    }

    synchronized void close(ShizukuSourceRequest r) {
        Entry e = entries.get(r.source);
        if (!matches(r, e)) return;
        if (pending != null && pending.source.equals(r.source)
                && pending.watch.equals(r.watch)) pending = null;
        if (current != null && current.entry == e && current.token.equals(r.watch)) current = null;
    }

    Map<String, Object> execute(ShizukuSourceRequest r, UiAutomation owner, Displays displays) {
        if (!executing.compareAndSet(false, true)) throw new IllegalStateException();
        try {
            return run(r, owner, displays);
        } finally {
            synchronized (this) { pending = null; }
            executing.set(false);
        }
    }

    private Map<String, Object> run(ShizukuSourceRequest r, UiAutomation owner, Displays displays) {
        Map<String, Object> result = ShizukuSourceRequest.defaults(r);
        boolean set = r.text != null;
        boolean select = "selectSourceText".equals(r.method);
        Entry entry;
        Watch w;
        AccessibilityNodeInfo node;
        int before;
        synchronized (this) {
            long now = SystemClock.elapsedRealtime();
            expire(now);
            entry = entries.get(r.source);
            if (owner != automation || !matches(r, entry)) return result;
            w = current;
            if (set) {
                if (w != null && w.token.equals(r.watch)) return result;
                current = w = null;
                pending = r;
            } else {
                if (w == null || w.entry != entry || !w.token.equals(r.watch)) return result;
                w.used = now;
            }
            entry.used = now;
            before = w == null ? 0 : w.facts.seq;
            node = AccessibilityNodeInfo.obtain(entry.node);
        }
        try {
            ShizukuTextListener listener = set ? ShizukuTextListener.install(owner, this) : w.listener;
            if (!refresh(r, owner, displays, entry, node)) {
                synchronized (this) { invalidate(r.source, entry); }
                return result;
            }
            Long identity = listener == null ? null : listener.identity(node);
            boolean live = listener != null && listener.installed(owner);
            Bundle args = new Bundle();
            int action = AccessibilityNodeInfo.ACTION_SET_TEXT;
            if (set) {
                args.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, r.text);
            } else if (select) {
                action = AccessibilityNodeInfo.ACTION_SET_SELECTION;
                args.putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, r.position);
                args.putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, r.position);
            }
            boolean canMove = selectable(node) && !composing(node);
            int cursor = collapsed(node);
            synchronized (this) {
                if (entry.ambiguous || entries.get(r.source) != entry || current != w) return result;
                if (set) {
                    if (pending != r) return result;
                    pending = null;
                    current = w = new Watch(entry, r, listener, live ? identity : null);
                } else {
                    if (!live || identity == null || !identity.equals(w.identity)) {
                        w.facts.lose(SystemClock.uptimeMillis());
                    }
                    if (select && (!canMove || !w.facts.select(r.move, cursor, r.position,
                            SystemClock.uptimeMillis()))) return result;
                }
                result.put("candidateCount", 1);
            }
            if (set || select) {
                boolean accepted = node.performAction(action, args);
                result.put("issued", true);
                result.put("accepted", accepted);
                synchronized (this) {
                    if (set) w.facts.accepted = accepted;
                    before = w.facts.seq;
                }
                if (!refresh(r, owner, displays, entry, node)) {
                    synchronized (this) {
                        w.facts.lose(SystemClock.uptimeMillis());
                        w.facts.append(result, before, SystemClock.uptimeMillis());
                        invalidate(r.source, entry);
                    }
                    return result;
                }
            }
            live = listener != null && listener.installed(owner);
            sample(result, node);
            synchronized (this) {
                if (current != w || entries.get(r.source) != entry) {
                    result.put("value", null);
                    w.facts.lose(SystemClock.uptimeMillis());
                } else if (!set && !select) {
                    w.facts.lastRead = collapsed(node);
                }
                if (!live) w.facts.lose(SystemClock.uptimeMillis());
                w.facts.append(result, before, SystemClock.uptimeMillis());
            }
            return result;
        } finally {
            node.recycle();
        }
    }

    private boolean refresh(ShizukuSourceRequest r, UiAutomation owner, Displays displays,
            Entry entry, AccessibilityNodeInfo node) {
        try {
            if (!node.refresh() || !node.isFocused() || !node.isEditable() || !node.isEnabled()
                    || !node.isVisibleToUser() || node.isPassword() || node.getWindowId() != r.window
                    || !r.pkg.equals(string(node.getPackageName()))
                    || !r.clazz.equals(string(node.getClassName()))
                    || !r.resource.equals(string(node.getViewIdResourceName()))
                    || !r.description.equals(string(node.getContentDescription()))) return false;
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
            DisplayFacts facts = displays.read(r.display);
            int id = connectionId(owner);
            synchronized (this) {
                return owner == automation && id == connection && display.sameAs(facts)
                        && entries.get(r.source) == entry && !entry.ambiguous && entry.node.equals(node);
            }
        } catch (RuntimeException unavailable) {
            return false;
        }
    }

    private static String string(CharSequence value) {
        return value == null ? "" : value.toString();
    }

    private static int collapsed(AccessibilityNodeInfo node) {
        int k = node.getTextSelectionStart();
        return k >= 0 && k == node.getTextSelectionEnd() ? k : -1;
    }

    private static boolean selectable(AccessibilityNodeInfo node) {
        return node.getActionList().contains(
                AccessibilityNodeInfo.AccessibilityAction.ACTION_SET_SELECTION);
    }

    private static boolean composing(AccessibilityNodeInfo node) {
        CharSequence text = node.getText();
        if (text instanceof Spanned) {
            Spanned spans = (Spanned) text;
            for (Object span : spans.getSpans(0, text.length(), Object.class)) {
                if ((spans.getSpanFlags(span) & Spanned.SPAN_COMPOSING) != 0) return true;
            }
        }
        return false;
    }

    private static void sample(Map<String, Object> result, AccessibilityNodeInfo node) {
        CharSequence text = node.getText();
        result.put("value", node.isShowingHintText() ? "" : text == null ? null : text.toString());
        int start = node.getTextSelectionStart();
        int end = node.getTextSelectionEnd();
        if (start >= 0 && end >= 0) {
            result.put("start", start);
            result.put("end", end);
        }
        result.put("selectable", selectable(node));
        result.put("composing", composing(node));
    }
}
