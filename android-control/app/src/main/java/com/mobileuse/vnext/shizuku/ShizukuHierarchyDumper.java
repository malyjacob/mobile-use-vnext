package com.mobileuse.vnext.shizuku;

import android.app.Instrumentation;
import android.app.UiAutomation;
import android.graphics.Rect;
import android.os.Build;
import android.util.SparseArray;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityWindowInfo;

import java.lang.reflect.Method;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

import static com.mobileuse.vnext.shizuku.ShizukuHierarchyXml.invokeUnwrapped;

/**
 * Handles hierarchy dumps and display-bound text RPCs on the shared
 * {@link UiAutomation} connection without constructing
 * {@code AutomatorServiceImpl}.
 */
final class ShizukuHierarchyDumper implements ShizukuHierarchyXml.DisplayTextService {
    private static final AndroidNodeAdapter ADAPTER = new AndroidNodeAdapter();

    private final Object wrapper;
    private final Method setCompressed;
    private final Object uiDevice;
    private final Method waitForIdle;
    private final Method getUiAutomation;
    private final Method getDisplayRotation;
    private final Method getDisplayWidth;
    private final Method getDisplayHeight;
    private final Method getTextOnDisplayMethod;
    private final Method setTextOnDisplayMethod;

    ShizukuHierarchyDumper(Class<?> wrapperClass, Object wrapper) throws ReflectiveOperationException {
        this.wrapper = wrapper;
        setCompressed = wrapperClass.getMethod("setCompressedLayoutHierarchy", boolean.class);
        Class<?> deviceClass = Class.forName("androidx.test.uiautomator.UiDevice");
        uiDevice = deviceClass.getMethod("getInstance", Instrumentation.class).invoke(null, wrapper);
        waitForIdle = deviceClass.getMethod("waitForIdle");
        getUiAutomation = deviceClass.getMethod("getUiAutomation");
        getDisplayRotation = deviceClass.getMethod("getDisplayRotation");
        getDisplayWidth = deviceClass.getMethod("getDisplayWidth");
        getDisplayHeight = deviceClass.getMethod("getDisplayHeight");

        // Match the pinned uiautomator server's Configurator timeouts so waitForIdle()
        // does not stall on the 10s framework default.
        Class<?> configuratorClass = Class.forName("androidx.test.uiautomator.Configurator");
        Object configurator = configuratorClass.getMethod("getInstance").invoke(null);
        configuratorClass.getMethod("setWaitForSelectorTimeout", long.class).invoke(configurator, 0L);
        configuratorClass.getMethod("setWaitForIdleTimeout", long.class).invoke(configurator, 0L);
        configuratorClass.getMethod("setActionAcknowledgmentTimeout", long.class).invoke(configurator, 500L);
        configuratorClass.getMethod("setScrollAcknowledgmentTimeout", long.class).invoke(configurator, 200L);
        configuratorClass.getMethod("setKeyInjectionDelay", long.class).invoke(configurator, 0L);

        Class<?> textServiceClass = Class.forName("com.wetest.uia2.stub.DisplayBoundTextService");
        getTextOnDisplayMethod = textServiceClass.getMethod("getTextOnDisplay",
                UiAutomation.class, int.class, String.class, String.class, String.class,
                String.class, String.class, int.class, int.class);
        setTextOnDisplayMethod = textServiceClass.getMethod("setTextOnDisplay",
                UiAutomation.class, int.class, String.class, String.class, String.class,
                String.class, String.class, int.class, int.class, String.class);
    }

    private UiAutomation requireUiAutomation() throws Throwable {
        UiAutomation automation = (UiAutomation) invokeUnwrapped(getUiAutomation, uiDevice);
        if (automation == null) {
            throw new IllegalStateException("UiAutomation not connected");
        }
        return automation;
    }

    @Override
    @SuppressWarnings("unchecked")
    public Map<String, Object> getTextOnDisplay(int displayId, String packageName,
            String resourceId, String className, String description,
            String bounds, int width, int height) throws Throwable {
        return (Map<String, Object>) invokeUnwrapped(getTextOnDisplayMethod, null,
                requireUiAutomation(), displayId, packageName, resourceId, className,
                description, bounds, width, height);
    }

    @Override
    @SuppressWarnings("unchecked")
    public Map<String, Object> setTextOnDisplay(int displayId, String packageName,
            String resourceId, String className, String description,
            String bounds, int width, int height, String text) throws Throwable {
        return (Map<String, Object>) invokeUnwrapped(setTextOnDisplayMethod, null,
                requireUiAutomation(), displayId, packageName, resourceId, className,
                description, bounds, width, height, text);
    }

    String dumpWindowHierarchy(boolean compressed, int maxDepth) throws Throwable {
        invokeUnwrapped(setCompressed, wrapper, compressed);
        invokeUnwrapped(waitForIdle, uiDevice);
        UiAutomation automation = requireUiAutomation();
        int rotation = (Integer) invokeUnwrapped(getDisplayRotation, uiDevice);
        int width = (Integer) invokeUnwrapped(getDisplayWidth, uiDevice);
        int height = (Integer) invokeUnwrapped(getDisplayHeight, uiDevice);

        Set<AccessibilityNodeInfo> roots = new LinkedHashSet<>();
        try {
            addRoot(roots, automation.getRootInActiveWindow());
            if (Build.VERSION.SDK_INT >= 30) {
                SparseArray<List<AccessibilityWindowInfo>> displays = automation.getWindowsOnAllDisplays();
                if (displays != null) {
                    try {
                        for (int i = 0; i < displays.size(); i++) {
                            collectRoots(roots, displays.valueAt(i));
                        }
                    } finally {
                        for (int i = 0; i < displays.size(); i++) {
                            recycleWindows(displays.valueAt(i));
                        }
                    }
                }
            } else if (Build.VERSION.SDK_INT >= 21) {
                List<AccessibilityWindowInfo> windows = automation.getWindows();
                try {
                    collectRoots(roots, windows);
                } finally {
                    recycleWindows(windows);
                }
            }
            return ShizukuHierarchyXml.dumpHierarchy(rotation, width, height, maxDepth, roots, ADAPTER);
        } finally {
            for (AccessibilityNodeInfo root : roots) {
                root.recycle();
            }
        }
    }

    private static void collectRoots(Set<AccessibilityNodeInfo> roots,
            List<AccessibilityWindowInfo> windows) {
        if (windows != null) {
            for (AccessibilityWindowInfo window : windows) {
                if (window != null) {
                    addRoot(roots, window.getRoot());
                }
            }
        }
    }

    private static void addRoot(Set<AccessibilityNodeInfo> roots, AccessibilityNodeInfo root) {
        if (root != null && !roots.add(root)) {
            root.recycle();
        }
    }

    private static void recycleWindows(List<AccessibilityWindowInfo> windows) {
        if (windows != null) {
            for (AccessibilityWindowInfo window : windows) {
                if (window != null) {
                    window.recycle();
                }
            }
        }
    }

    private static final class AndroidNodeAdapter
            implements ShizukuHierarchyXml.NodeAdapter<AccessibilityNodeInfo> {
        @Override
        public ShizukuHierarchyXml.Attributes attributes(AccessibilityNodeInfo node) {
            ShizukuHierarchyXml.Attributes attrs = new ShizukuHierarchyXml.Attributes();
            AccessibilityNodeInfo.RangeInfo range = node.getRangeInfo();
            if (range != null) {
                attrs.rangeCurrent = range.getCurrent();
            } else {
                attrs.text = node.getText();
            }
            attrs.resourceId = node.getViewIdResourceName();
            attrs.className = node.getClassName();
            attrs.packageName = node.getPackageName();
            attrs.description = node.getContentDescription();
            attrs.checkable = node.isCheckable();
            attrs.checked = node.isChecked();
            attrs.clickable = node.isClickable();
            attrs.enabled = node.isEnabled();
            attrs.focusable = node.isFocusable();
            attrs.focused = node.isFocused();
            attrs.scrollable = node.isScrollable();
            attrs.longClickable = node.isLongClickable();
            attrs.password = node.isPassword();
            attrs.selected = node.isSelected();
            attrs.visible = node.isVisibleToUser();
            attrs.editable = node.isEditable();
            if (Build.VERSION.SDK_INT >= 24) {
                attrs.drawingOrder = node.getDrawingOrder();
            }
            if (Build.VERSION.SDK_INT >= 26) {
                attrs.hasHint = true;
                attrs.hint = node.getHintText();
            }
            Rect rect = new Rect();
            node.getBoundsInScreen(rect);
            attrs.bounds = coordinates(rect);
            if (Build.VERSION.SDK_INT >= 21) {
                AccessibilityWindowInfo window = node.getWindow();
                try {
                    if (Build.VERSION.SDK_INT >= 30) {
                        attrs.displayId = window == null ? 0 : window.getDisplayId();
                    }
                    if (window != null) {
                        window.getBoundsInScreen(rect);
                        attrs.windowBounds = coordinates(rect);
                    }
                } finally {
                    if (window != null) {
                        window.recycle();
                    }
                }
            }
            return attrs;
        }

        private static int[] coordinates(Rect rect) {
            return new int[] {rect.left, rect.top, rect.right, rect.bottom};
        }

        @Override
        public int childCount(AccessibilityNodeInfo node) {
            return node.getChildCount();
        }

        @Override
        public AccessibilityNodeInfo child(AccessibilityNodeInfo node, int index) {
            return node.getChild(index);
        }

        @Override
        public boolean visible(AccessibilityNodeInfo node) {
            return node.isVisibleToUser();
        }

        @Override
        public void recycle(AccessibilityNodeInfo node) {
            node.recycle();
        }
    }
}
