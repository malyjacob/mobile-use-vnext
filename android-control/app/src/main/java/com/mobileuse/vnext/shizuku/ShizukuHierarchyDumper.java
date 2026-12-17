package com.mobileuse.vnext.shizuku;

import android.app.Instrumentation;
import android.app.UiAutomation;
import android.graphics.Rect;
import android.graphics.Region;
import android.os.Build;
import android.util.SparseArray;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityWindowInfo;

import java.lang.reflect.Method;
import java.util.ArrayList;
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
    private final SystemDisplayReader systemDisplay;
    private final ShizukuTextSources sources = new ShizukuTextSources();

    Object sourceRequest(ShizukuSourceRequest request) throws Throwable {
        if ("closeSourceText".equals(request.method)) {
            sources.close(request);
            return Boolean.TRUE;
        }
        return new org.json.JSONObject(sources.execute(request, requireUiAutomation(),
                systemDisplay::read));
    }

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
        systemDisplay = SystemDisplayReader.create();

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

    /** Full-screen dump used by the JSON-RPC compatibility path. */
    String dumpWindowHierarchy(boolean compressed, int maxDepth) throws Throwable {
        return dumpWindowHierarchyForDisplay(compressed, maxDepth, null);
    }

    /**
     * Dumps one target display. With a non-null {@code targetDisplayId} on
     * SDK 30+, only the active root that belongs to that display and the
     * windows of that display are serialized; every other screen's node tree
     * never leaves the device. A null target keeps the historical all-display
     * behavior for the JSON-RPC path.
     *
     * <p>The target-display route also reads {@code IDisplayManager} once
     * immediately before and once immediately after the window/node
     * collection, and writes the window listing of the same frame. Window
     * metadata is cached for the duration of this one dump only. No window
     * object, node, display object or geometry survives the call.</p>
     */
    String dumpWindowHierarchyForDisplay(boolean compressed, int maxDepth,
            Integer targetDisplayId) throws Throwable {
        invokeUnwrapped(setCompressed, wrapper, compressed);
        invokeUnwrapped(waitForIdle, uiDevice);
        UiAutomation automation = requireUiAutomation();
        int rotation = (Integer) invokeUnwrapped(getDisplayRotation, uiDevice);
        int width = (Integer) invokeUnwrapped(getDisplayWidth, uiDevice);
        int height = (Integer) invokeUnwrapped(getDisplayHeight, uiDevice);

        ShizukuHierarchyXml.WindowMetaCache windowCache = new ShizukuHierarchyXml.WindowMetaCache();
        Set<AccessibilityNodeInfo> roots = new LinkedHashSet<>();
        ShizukuHierarchyEvidence.DisplayEvidence display = null;
        List<ShizukuHierarchyEvidence.WindowRecord> windows = null;
        try {
            if (Build.VERSION.SDK_INT >= 30 && targetDisplayId != null) {
                int displayId = targetDisplayId.intValue();
                // Both readings bracket the window and node collection; a
                // reading that fails or is unusable stays missing instead of
                // failing the dump.
                ShizukuHierarchyEvidence.DisplayFacts before = systemDisplay.read(displayId);
                windows = collectTargetDisplay(automation, displayId, roots, windowCache);
                ShizukuHierarchyEvidence.DisplayFacts after = systemDisplay.read(displayId);
                display = new ShizukuHierarchyEvidence.DisplayEvidence(before, after);
            } else {
                collectAllDisplays(automation, roots, windowCache);
            }
            return ShizukuHierarchyXml.dumpHierarchy(rotation, width, height, maxDepth, roots,
                    new AndroidNodeAdapter(windowCache, display == null ? null
                            : sources.frame(automation, display.confirmed())), display, windows);
        } finally {
            for (AccessibilityNodeInfo root : roots) {
                root.recycle();
            }
        }
    }

    /** Historical all-display collection used by the JSON-RPC compatibility path. */
    private static void collectAllDisplays(UiAutomation automation,
            Set<AccessibilityNodeInfo> roots, ShizukuHierarchyXml.WindowMetaCache windowCache) {
        addRoot(roots, automation.getRootInActiveWindow());
        if (Build.VERSION.SDK_INT >= 30) {
            SparseArray<List<AccessibilityWindowInfo>> displays =
                    automation.getWindowsOnAllDisplays();
            if (displays != null) {
                try {
                    for (int i = 0; i < displays.size(); i++) {
                        collectRoots(roots, displays.valueAt(i), windowCache);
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
                collectRoots(roots, windows, windowCache);
            } finally {
                recycleWindows(windows);
            }
        }
    }

    /**
     * Collects the roots and the window records of exactly one display. The
     * active root is admitted only when its window provably belongs to the
     * target display; a display without a window list and without such a root
     * is a legal empty screen, but an unavailable window listing is an error.
     *
     * <p>Records keep the source listing order and never exceed
     * {@link ShizukuHierarchyEvidence#MAX_WINDOWS}. A window whose accessible
     * root is unreachable keeps its geometry with an empty package.</p>
     */
    private static List<ShizukuHierarchyEvidence.WindowRecord> collectTargetDisplay(
            UiAutomation automation, int targetDisplayId, Set<AccessibilityNodeInfo> roots,
            ShizukuHierarchyXml.WindowMetaCache windowCache) {
        SparseArray<List<AccessibilityWindowInfo>> displays = automation.getWindowsOnAllDisplays();
        if (displays == null) {
            // Never fabricate a legal empty screen from a missing listing.
            throw new IllegalStateException("windows unavailable");
        }
        try {
            AccessibilityNodeInfo active = automation.getRootInActiveWindow();
            if (active != null) {
                boolean accepted = false;
                AccessibilityWindowInfo window = null;
                try {
                    window = active.getWindow();
                    boolean belongs = targetDisplayId == 0
                            ? (window == null || window.getDisplayId() == 0)
                            : (window != null && window.getDisplayId() == targetDisplayId);
                    if (belongs) {
                        if (window != null && active.getWindowId() != -1) {
                            windowCache.put(active.getWindowId(), metaOf(window));
                        }
                        addRoot(roots, active);
                        accepted = true;
                    }
                } finally {
                    if (window != null) {
                        window.recycle();
                    }
                    if (!accepted) {
                        active.recycle();
                    }
                }
            }
            List<ShizukuHierarchyEvidence.WindowRecord> records = new ArrayList<>();
            List<AccessibilityWindowInfo> windows = displays.get(targetDisplayId);
            if (windows != null) {
                for (AccessibilityWindowInfo window : windows) {
                    if (window == null) {
                        continue;
                    }
                    windowCache.put(window.getId(), metaOf(window));
                    AccessibilityNodeInfo root = null;
                    try {
                        root = window.getRoot();
                    } catch (Throwable ignored) {
                        // An unreachable root keeps the window geometry only.
                        root = null;
                    }
                    if (records.size() < ShizukuHierarchyEvidence.MAX_WINDOWS) {
                        records.add(recordOf(window, packageOf(root)));
                    }
                    addRoot(roots, root);
                }
            }
            return records;
        } finally {
            for (int i = 0; i < displays.size(); i++) {
                recycleWindows(displays.valueAt(i));
            }
        }
    }

    private static String packageOf(AccessibilityNodeInfo root) {
        if (root == null) {
            return "";
        }
        try {
            CharSequence packageName = root.getPackageName();
            return packageName == null ? "" : packageName.toString();
        } catch (Throwable ignored) {
            return "";
        }
    }

    private static ShizukuHierarchyEvidence.WindowRecord recordOf(AccessibilityWindowInfo window,
            String packageName) {
        Rect windowBounds = new Rect();
        window.getBoundsInScreen(windowBounds);
        int[] bounds = coordinates(windowBounds);
        int[] touchable = bounds;
        boolean singleRect = true;
        if (Build.VERSION.SDK_INT >= 30) {
            try {
                Region region = new Region();
                window.getRegionInScreen(region);
                if (!region.isEmpty()) {
                    touchable = coordinates(region.getBounds());
                    singleRect = region.isRect();
                }
            } catch (Throwable ignored) {
                // The region API is unavailable; the window bounds are the
                // closest available touchable rectangle.
                touchable = bounds;
                singleRect = true;
            }
        }
        return new ShizukuHierarchyEvidence.WindowRecord(window.getId(), window.getType(),
                window.getLayer(), packageName, bounds, touchable, singleRect);
    }

    private static ShizukuHierarchyXml.WindowMeta metaOf(AccessibilityWindowInfo window) {
        Rect rect = new Rect();
        window.getBoundsInScreen(rect);
        return new ShizukuHierarchyXml.WindowMeta(window.getDisplayId(),
                new int[] {rect.left, rect.top, rect.right, rect.bottom});
    }

    private static int[] coordinates(Rect rect) {
        return new int[] {rect.left, rect.top, rect.right, rect.bottom};
    }

    private static void collectRoots(Set<AccessibilityNodeInfo> roots,
            List<AccessibilityWindowInfo> windows,
            ShizukuHierarchyXml.WindowMetaCache windowCache) {
        if (windows != null) {
            for (AccessibilityWindowInfo window : windows) {
                if (window != null) {
                    if (windowCache != null) {
                        windowCache.put(window.getId(), metaOf(window));
                    }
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

    /**
     * Private per-display window short query used around one gesture event.
     * The accessibility cache is cleared first so a stale frame cannot answer,
     * and idle is deliberately not awaited: the caller has already decided
     * which frame it is verifying. Every obtained window and every root read
     * for the package is recycled before the JSON leaves.
     */
    String queryWindowsJson(int displayId) throws Throwable {
        if (Build.VERSION.SDK_INT < 30) {
            throw new IllegalStateException("windows unavailable");
        }
        UiAutomation automation;
        try {
            automation = (UiAutomation) invokeUnwrapped(getUiAutomation, uiDevice);
        } catch (Throwable error) {
            automation = null;
        }
        if (automation == null) {
            throw new IllegalStateException("windows unavailable");
        }
        SparseArray<List<AccessibilityWindowInfo>> displays;
        try {
            // Drop the accessibility client cache first so the query answers
            // from the current device state, not from an earlier frame.
            automation.clearCache();
            displays = automation.getWindowsOnAllDisplays();
        } catch (Throwable error) {
            throw new IllegalStateException("windows unavailable");
        }
        if (displays == null) {
            throw new IllegalStateException("windows unavailable");
        }
        List<ShizukuHierarchyEvidence.WindowRecord> records = new ArrayList<>();
        try {
            List<AccessibilityWindowInfo> windows = displays.get(displayId);
            if (windows != null) {
                for (AccessibilityWindowInfo window : windows) {
                    if (window == null) {
                        continue;
                    }
                    if (records.size() >= ShizukuHierarchyEvidence.MAX_WINDOWS) {
                        break;
                    }
                    records.add(recordOf(window, windowPackage(window)));
                }
            }
        } finally {
            for (int i = 0; i < displays.size(); i++) {
                recycleWindows(displays.valueAt(i));
            }
        }
        return ShizukuHierarchyEvidence.windowsJson(displayId, records);
    }

    private static String windowPackage(AccessibilityWindowInfo window) {
        AccessibilityNodeInfo root = null;
        try {
            root = window.getRoot();
        } catch (Throwable ignored) {
            root = null;
        }
        if (root == null) {
            return "";
        }
        try {
            return packageOf(root);
        } finally {
            root.recycle();
        }
    }

    /**
     * Reads one display's {@code DisplayInfo} through the system display
     * service. Any failure, including an unresolved service, a missing method,
     * a binder failure or an unusable value, means "missing": the dump degrades
     * to the ordinary hierarchy instead of failing.
     */
    private static final class SystemDisplayReader {
        private final Object manager;
        private final Method getDisplayInfo;

        private SystemDisplayReader(Object manager, Method getDisplayInfo) {
            this.manager = manager;
            this.getDisplayInfo = getDisplayInfo;
        }

        static SystemDisplayReader create() {
            try {
                Class<?> serviceManager = Class.forName("android.os.ServiceManager");
                Object binder = serviceManager.getMethod("getService", String.class)
                        .invoke(null, "display");
                if (binder == null) {
                    return new SystemDisplayReader(null, null);
                }
                Class<?> stub = Class.forName("android.hardware.display.IDisplayManager$Stub");
                Object manager = stub.getMethod("asInterface", Class.forName("android.os.IBinder"))
                        .invoke(null, binder);
                if (manager == null) {
                    return new SystemDisplayReader(null, null);
                }
                // Resolve the method on the public interface: the generated
                // proxy class itself is not accessible for reflection.
                Method getDisplayInfo = Class.forName("android.hardware.display.IDisplayManager")
                        .getMethod("getDisplayInfo", int.class);
                return new SystemDisplayReader(manager, getDisplayInfo);
            } catch (Throwable error) {
                return new SystemDisplayReader(null, null);
            }
        }

        ShizukuHierarchyEvidence.DisplayFacts read(int displayId) {
            if (manager == null || getDisplayInfo == null) {
                return null;
            }
            try {
                Object info = getDisplayInfo.invoke(manager, Integer.valueOf(displayId));
                if (info == null) {
                    return null;
                }
                Integer id = integerMember(info, "displayId");
                Integer width = integerMember(info, "logicalWidth");
                Integer height = integerMember(info, "logicalHeight");
                Integer rotation = integerMember(info, "rotation");
                if (id == null || width == null || height == null || rotation == null) {
                    return null;
                }
                return new ShizukuHierarchyEvidence.DisplayFacts(id.intValue(),
                        stringMember(info, "uniqueId"), stringMember(info, "name"),
                        width.intValue(), height.intValue(), rotation.intValue());
            } catch (Throwable error) {
                return null;
            }
        }

        private static Integer integerMember(Object info, String name) {
            Object value = member(info, name);
            return value instanceof Integer ? (Integer) value : null;
        }

        private static String stringMember(Object info, String name) {
            Object value = member(info, name);
            if (value == null) {
                return null;
            }
            return value instanceof String ? (String) value : value.toString();
        }

        /** Reads a public field, falling back to its no-argument getter. */
        private static Object member(Object info, String name) {
            try {
                return info.getClass().getField(name).get(info);
            } catch (Throwable ignored) {
                // The field is not public; try the alternate getter.
            }
            String getter = "get" + Character.toUpperCase(name.charAt(0)) + name.substring(1);
            try {
                return info.getClass().getMethod(getter).invoke(info);
            } catch (Throwable ignored) {
                return null;
            }
        }
    }

    private static final class AndroidNodeAdapter
            implements ShizukuHierarchyXml.NodeAdapter<AccessibilityNodeInfo> {
        private final ShizukuHierarchyXml.WindowMetaCache windowCache;

        private final ShizukuTextSources.Frame frame;

        AndroidNodeAdapter(ShizukuHierarchyXml.WindowMetaCache windowCache,
                ShizukuTextSources.Frame frame) {
            this.windowCache = windowCache;
            this.frame = frame;
        }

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
                int windowId = node.getWindowId();
                attrs.windowId = windowId == -1 ? null : Integer.valueOf(windowId);
                final AccessibilityNodeInfo owner = node;
                ShizukuHierarchyXml.WindowMeta meta = ShizukuHierarchyXml.lookupWindow(
                        windowCache, node.getWindowId(),
                        new ShizukuHierarchyXml.WindowReader<AccessibilityWindowInfo>() {
                            @Override
                            public AccessibilityWindowInfo read() {
                                return owner.getWindow();
                            }

                            @Override
                            public int displayId(AccessibilityWindowInfo window) {
                                return window.getDisplayId();
                            }

                            @Override
                            public int[] bounds(AccessibilityWindowInfo window) {
                                Rect windowRect = new Rect();
                                window.getBoundsInScreen(windowRect);
                                return coordinates(windowRect);
                            }

                            @Override
                            public void recycle(AccessibilityWindowInfo window) {
                                window.recycle();
                            }
                        });
                if (Build.VERSION.SDK_INT >= 30) {
                    attrs.displayId = meta == null ? 0 : meta.displayId;
                }
                if (meta != null) {
                    attrs.windowBounds = meta.bounds;
                    if (frame != null && (attrs.editable || attrs.password) && windowId >= 0) {
                        attrs.textSource = frame.remember(node, meta.displayId);
                    }
                }
            }
            return attrs;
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
