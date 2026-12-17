package com.mobileuse.vnext.shizuku;

import android.app.UiAutomation;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityRecord;

import java.lang.reflect.Field;
import java.lang.reflect.Method;

/** Install once per connection, under UiAutomation's own listener lock. Never
 * displace a listener if we cannot read and forward it. No event copies or
 * source lookups through the accessibility service on the callback thread. */
final class ShizukuTextListener implements UiAutomation.OnAccessibilityEventListener {
    private final ShizukuTextSources owner;
    private final Object lock;
    private final Field slot;
    private final Method eventId, nodeId;
    private final UiAutomation.OnAccessibilityEventListener previous;

    private ShizukuTextListener(ShizukuTextSources owner, Object lock, Field slot,
            UiAutomation.OnAccessibilityEventListener previous) throws ReflectiveOperationException {
        this.owner = owner;
        this.lock = lock;
        this.slot = slot;
        this.previous = previous;
        eventId = AccessibilityRecord.class.getMethod("getSourceNodeId");
        nodeId = AccessibilityNodeInfo.class.getMethod("getSourceNodeId");
    }

    static ShizukuTextListener install(UiAutomation automation, ShizukuTextSources owner) {
        try {
            Field monitor = UiAutomation.class.getDeclaredField("mLock");
            Field slot = UiAutomation.class.getDeclaredField("mOnAccessibilityEventListener");
            monitor.setAccessible(true);
            slot.setAccessible(true);
            Object lock = monitor.get(automation);
            synchronized (lock) {
                UiAutomation.OnAccessibilityEventListener current =
                        (UiAutomation.OnAccessibilityEventListener) slot.get(automation);
                if (current instanceof ShizukuTextListener) {
                    ShizukuTextListener old = (ShizukuTextListener) current;
                    return old.owner == owner ? old : null;
                }
                ShizukuTextListener listener = new ShizukuTextListener(owner, lock, slot, current);
                automation.setOnAccessibilityEventListener(listener);
                return listener;
            }
        } catch (ReflectiveOperationException | RuntimeException unavailable) {
            return null;
        }
    }

    boolean installed(UiAutomation automation) {
        try {
            synchronized (lock) {
                return slot.get(automation) == this;
            }
        } catch (IllegalAccessException | RuntimeException unavailable) {
            return false;
        }
    }

    Long identity(AccessibilityNodeInfo node) {
        try {
            long id = (Long) nodeId.invoke(node);
            return (int) id == Integer.MAX_VALUE ? null : id;
        } catch (ReflectiveOperationException | RuntimeException unavailable) {
            return null;
        }
    }

    @Override
    public void onAccessibilityEvent(AccessibilityEvent event) {
        try {
            int type = event.getEventType();
            if (type == AccessibilityEvent.TYPE_VIEW_TEXT_CHANGED
                    || type == AccessibilityEvent.TYPE_VIEW_TEXT_SELECTION_CHANGED
                    || type == AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED) {
                owner.receive(this, event, (Long) eventId.invoke(event));
            }
        } catch (ReflectiveOperationException | RuntimeException unavailable) {
            owner.gap(this);
        } finally {
            if (previous != null) previous.onAccessibilityEvent(event);
        }
    }
}
