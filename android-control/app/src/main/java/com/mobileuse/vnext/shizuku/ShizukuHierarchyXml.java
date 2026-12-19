package com.mobileuse.vnext.shizuku;

import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.lang.reflect.UndeclaredThrowableException;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;

/** Serializes the pinned hierarchy format independently of Android node ownership. */
final class ShizukuHierarchyXml {
    private static final int DEFAULT_MAX_DEPTH = 50;
    static final int MAX_QUERY_DISPLAY_ID = 999999;
    static final int MIN_QUERY_MAX_DEPTH = 1;
    static final int MAX_QUERY_MAX_DEPTH = 50;

    interface NodeAdapter<N> {
        Attributes attributes(N node);
        int childCount(N node);
        N child(N node, int index);
        boolean visible(N node);
        void recycle(N node);
    }

    /**
     * One frame-local window metadata record. It is created from an
     * {@code AccessibilityWindowInfo} once per dump and never reused across
     * frames, so a moved or resized window can never be described by stale
     * bounds.
     */
    static final class WindowMeta {
        final int displayId;
        final int[] bounds;

        WindowMeta(int displayId, int[] bounds) {
            this.displayId = displayId;
            this.bounds = bounds == null ? null : Arrays.copyOf(bounds, 4);
        }
    }

    /**
     * Frame-local window id to metadata index. The container is bounded by the
     * device window count; the caller drops it with the frame.
     */
    static final class WindowMetaCache {
        private final Map<Integer, WindowMeta> entries = new HashMap<Integer, WindowMeta>();

        WindowMeta get(int windowId) {
            if (windowId == -1) {
                return null;
            }
            return entries.get(windowId);
        }

        void put(int windowId, WindowMeta meta) {
            if (windowId != -1 && meta != null) {
                entries.put(windowId, meta);
            }
        }
    }

    /** Reads and releases the window object of one node. */
    interface WindowReader<W> {
        W read();
        int displayId(W window);
        int[] bounds(W window);
        void recycle(W window);
    }

    /**
     * Resolves one node's window metadata without touching the window object on
     * a cache hit. A miss reads the window once, records it when the id is
     * known, and always recycles the window object.
     */
    static <W> WindowMeta lookupWindow(WindowMetaCache cache, int windowId,
            WindowReader<W> reader) {
        if (cache != null) {
            WindowMeta cached = cache.get(windowId);
            if (cached != null) {
                return cached;
            }
        }
        W window = reader.read();
        if (window == null) {
            return null;
        }
        try {
            WindowMeta meta = new WindowMeta(reader.displayId(window), reader.bounds(window));
            if (cache != null) {
                cache.put(windowId, meta);
            }
            return meta;
        } finally {
            reader.recycle(window);
        }
    }

    /** One validated {@code GET /hierarchy} query. */
    static final class HierarchyQuery {
        final int displayId;
        final boolean compressed;
        final int maxDepth;

        HierarchyQuery(int displayId, boolean compressed, int maxDepth) {
            this.displayId = displayId;
            this.compressed = compressed;
            this.maxDepth = maxDepth;
        }
    }

    /**
     * Strictly parses {@code /hierarchy?display=<id>&compressed=<0|1>&max_depth=<n>}.
     * Only the three keys are accepted, each exactly once, with non-empty
     * decimal values inside the fixed ranges. Any other target returns null.
     */
    static HierarchyQuery parseHierarchyTarget(String target) {
        if (target == null || !target.startsWith("/hierarchy?")) {
            return null;
        }
        String query = target.substring("/hierarchy?".length());
        if (query.isEmpty()) {
            return null;
        }
        int display = -1;
        int compressed = -1;
        int maxDepth = -1;
        String[] parts = query.split("&", -1);
        for (String part : parts) {
            int equals = part.indexOf('=');
            if (equals <= 0 || equals == part.length() - 1) {
                return null;
            }
            String key = part.substring(0, equals);
            String value = part.substring(equals + 1);
            if ("display".equals(key)) {
                if (display >= 0) {
                    return null;
                }
                display = parseBoundedDecimal(value, 0, MAX_QUERY_DISPLAY_ID);
                if (display < 0) {
                    return null;
                }
            } else if ("compressed".equals(key)) {
                if (compressed >= 0) {
                    return null;
                }
                compressed = parseBoundedDecimal(value, 0, 1);
                if (compressed < 0) {
                    return null;
                }
            } else if ("max_depth".equals(key)) {
                if (maxDepth >= 0) {
                    return null;
                }
                maxDepth = parseBoundedDecimal(value, MIN_QUERY_MAX_DEPTH, MAX_QUERY_MAX_DEPTH);
                if (maxDepth < 0) {
                    return null;
                }
            } else {
                return null;
            }
        }
        if (display < 0 || compressed < 0 || maxDepth < 0) {
            return null;
        }
        return new HierarchyQuery(display, compressed == 1, maxDepth);
    }

    private static int parseBoundedDecimal(String value, int minimum, int maximum) {
        if (value == null || value.isEmpty() || value.length() > 9) {
            return -1;
        }
        int parsed = 0;
        for (int i = 0; i < value.length(); i++) {
            char character = value.charAt(i);
            if (character < '0' || character > '9') {
                return -1;
            }
            parsed = parsed * 10 + (character - '0');
            if (parsed > maximum) {
                return -1;
            }
        }
        return parsed < minimum ? -1 : parsed;
    }

    /**
     * Strictly parses {@code /windows?display=<id>}. Only the single key is
     * accepted, exactly once, with a non-empty decimal value inside the fixed
     * range. Any other target returns null.
     */
    static Integer parseWindowsTarget(String target) {
        if (target == null || !target.startsWith("/windows?")) {
            return null;
        }
        String query = target.substring("/windows?".length());
        if (query.isEmpty()) {
            return null;
        }
        int display = -1;
        String[] parts = query.split("&", -1);
        for (String part : parts) {
            int equals = part.indexOf('=');
            if (equals <= 0 || equals == part.length() - 1) {
                return null;
            }
            if (!"display".equals(part.substring(0, equals)) || display >= 0) {
                return null;
            }
            display = parseBoundedDecimal(part.substring(equals + 1), 0, MAX_QUERY_DISPLAY_ID);
            if (display < 0) {
                return null;
            }
        }
        return display < 0 ? null : Integer.valueOf(display);
    }

    /**
     * Maps one failure to the fixed error category closed set shared by
     * {@code /jsonrpc/0} and {@code /hierarchy}. Only the category escapes;
     * message text and stack traces are never exposed.
     */
    static String errorCategory(Throwable failure) {
        if (failure == null) {
            return "internal_error";
        }
        String type = failure.getClass().getName();
        if (type.endsWith("UiObjectNotFoundException")) {
            return "UiObjectNotFoundException";
        }
        if (type.endsWith("DeadObjectException")) {
            return "DeadObjectException";
        }
        if (type.endsWith("DeadSystemRuntimeException")) {
            return "DeadSystemRuntimeException";
        }
        if (type.endsWith("StackOverflowError")) {
            return "StackOverflowError";
        }
        if (type.endsWith("NoSuchMethodException")
                || type.endsWith("NoSuchMethodError")
                || type.contains("MethodNotFound")) {
            return "NoSuchMethodException";
        }
        if ("UiAutomation not connected".equals(failure.getMessage())) {
            // This one exact framework phrase is a controlled category; no
            // other message text is inspected.
            return "UiAutomation not connected";
        }
        return "internal_error";
    }

    static final class Attributes {
        String textSource;
        CharSequence text, resourceId, className, packageName, description, hint;
        Float rangeCurrent;
        boolean checkable, checked, clickable, enabled, focusable, focused;
        boolean scrollable, longClickable, password, selected, visible, editable, hasHint;
        Integer drawingOrder, displayId, windowId;
        boolean windowMetaMissing;
        Boolean a11yClick;
        Integer tapHints;
        int[] bounds, windowBounds;
    }

    interface Dumper {
        String dumpWindowHierarchy(boolean compressed, int maxDepth) throws Throwable;
    }

    interface DisplayTextService {
        Map<String, Object> getTextOnDisplay(int displayId, String packageName,
                String resourceId, String className, String description,
                String bounds, int width, int height) throws Throwable;

        Map<String, Object> setTextOnDisplay(int displayId, String packageName,
                String resourceId, String className, String description,
                String bounds, int width, int height, String text) throws Throwable;
    }

    private ShizukuHierarchyXml() {
    }

    /**
     * Exposes only the RPCs used by the device adapter without constructing
     * {@code AutomatorServiceImpl} (which registers a global clipboard listener).
     */
    static Object createService(Class<?> serviceInterface, Dumper dumper,
            DisplayTextService textService) throws NoSuchMethodException {
        Objects.requireNonNull(serviceInterface, "serviceInterface");
        Objects.requireNonNull(dumper, "dumper");
        Objects.requireNonNull(textService, "textService");
        Method defaultDump = serviceInterface.getMethod("dumpWindowHierarchy", boolean.class);
        Method depthDump = serviceInterface.getMethod(
                "dumpWindowHierarchy", boolean.class, int.class);
        Method getText = serviceInterface.getMethod("getTextOnDisplay",
                int.class, String.class, String.class, String.class, String.class,
                String.class, int.class, int.class);
        Method setText = serviceInterface.getMethod("setTextOnDisplay",
                int.class, String.class, String.class, String.class, String.class,
                String.class, int.class, int.class, String.class);
        return Proxy.newProxyInstance(serviceInterface.getClassLoader(),
                new Class<?>[] {serviceInterface}, (proxy, method, args) -> {
                    if (method.equals(defaultDump)) {
                        return dumper.dumpWindowHierarchy((Boolean) args[0], DEFAULT_MAX_DEPTH);
                    }
                    if (method.equals(depthDump)) {
                        return dumper.dumpWindowHierarchy((Boolean) args[0], (Integer) args[1]);
                    }
                    if (method.equals(getText)) {
                        return textService.getTextOnDisplay(
                                (Integer) args[0], (String) args[1], (String) args[2],
                                (String) args[3], (String) args[4], (String) args[5],
                                (Integer) args[6], (Integer) args[7]);
                    }
                    if (method.equals(setText)) {
                        return textService.setTextOnDisplay(
                                (Integer) args[0], (String) args[1], (String) args[2],
                                (String) args[3], (String) args[4], (String) args[5],
                                (Integer) args[6], (Integer) args[7], (String) args[8]);
                    }
                    if (method.getDeclaringClass() == Object.class) {
                        switch (method.getName()) {
                            case "toString": return serviceInterface.getName() + " proxy";
                            case "hashCode": return System.identityHashCode(proxy);
                            case "equals": return proxy == args[0];
                            default: throw new AssertionError(method);
                        }
                    }
                    throw new NoSuchMethodException(method.getName());
                });
    }

    static Object invokeUnwrapped(Method method, Object receiver, Object... args) throws Throwable {
        try {
            return method.invoke(receiver, args);
        } catch (InvocationTargetException error) {
            throw invocationFailure(error);
        }
    }

    static Throwable invocationFailure(InvocationTargetException error) {
        Throwable target = error.getTargetException();
        return target != null ? target : error;
    }

    static Throwable serviceFailure(Throwable error) {
        // A proxy wraps checked exceptions absent from the interface's throws clause.
        Throwable current = error;
        while (current != null) {
            if (current instanceof InvocationTargetException) {
                Throwable target = ((InvocationTargetException) current).getTargetException();
                if (target == null || target == current) {
                    break;
                }
                current = target;
                continue;
            }
            if (current instanceof UndeclaredThrowableException
                    && current.getCause() != null && current.getCause() != current) {
                current = current.getCause();
                continue;
            }
            break;
        }
        return current;
    }

    /**
     * Legacy all-display form: no target display exists, so no display identity
     * and no window evidence are claimed, while every node still carries its
     * pre-clip {@code screen-bounds} and its {@code window-id}.
     */
    static <N> String dumpHierarchy(int rotation, int displayWidth, int displayHeight,
            int maxDepth, Iterable<N> roots, NodeAdapter<N> adapter) {
        return dumpHierarchy(rotation, displayWidth, displayHeight, maxDepth, roots, adapter,
                null, null);
    }

    /**
     * Serializes one frame with its private per-frame evidence. The display
     * identity block is emitted once, and only when both system readings are
     * present and agree; {@code display-conflict} marks the disagreeing case
     * without inventing an identity. A non-null window list means the target
     * display listing was obtained and is written as the first child.
     */
    static <N> String dumpHierarchy(int rotation, int displayWidth, int displayHeight,
            int maxDepth, Iterable<N> roots, NodeAdapter<N> adapter,
            ShizukuHierarchyEvidence.DisplayEvidence display,
            List<ShizukuHierarchyEvidence.WindowRecord> windows) {
        StringBuilder out = new StringBuilder(
                "<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy");
        attribute(out, "rotation", rotation);
        attribute(out, "display-before", display != null && display.beforeOk()
                ? ShizukuHierarchyEvidence.STATE_OK : ShizukuHierarchyEvidence.STATE_MISSING);
        attribute(out, "display-after", display != null && display.afterOk()
                ? ShizukuHierarchyEvidence.STATE_OK : ShizukuHierarchyEvidence.STATE_MISSING);
        if (display != null && display.conflict) {
            attribute(out, "display-conflict", true);
        }
        ShizukuHierarchyEvidence.DisplayFacts confirmed =
                display == null ? null : display.confirmed();
        if (confirmed != null) {
            attribute(out, "display-id", confirmed.displayId);
            attribute(out, "display-unique-id", confirmed.uniqueId);
            attribute(out, "display-name", confirmed.name);
            attribute(out, "display-width", confirmed.width);
            attribute(out, "display-height", confirmed.height);
            attribute(out, "display-rotation", confirmed.rotation);
        }
        attribute(out, "window-list", windows == null
                ? ShizukuHierarchyEvidence.STATE_MISSING : ShizukuHierarchyEvidence.STATE_OK);
        out.append('>');
        if (windows != null) {
            out.append("<windows>");
            int count = Math.min(windows.size(), ShizukuHierarchyEvidence.MAX_WINDOWS);
            for (int i = 0; i < count; i++) {
                ShizukuHierarchyEvidence.WindowRecord window = windows.get(i);
                if (window != null) {
                    writeWindow(window, out);
                }
            }
            out.append("</windows>");
        }
        for (N root : roots) {
            if (root != null) {
                writeNodeRec(root, 0, displayWidth, displayHeight, Math.max(0, maxDepth),
                        adapter, out);
            }
        }
        return out.append("</hierarchy>").toString();
    }

    private static void writeWindow(ShizukuHierarchyEvidence.WindowRecord window,
            StringBuilder out) {
        out.append("<window");
        attribute(out, "id", window.id);
        attribute(out, "type", window.type);
        attribute(out, "layer", window.layer);
        attribute(out, "package", window.packageName);
        boundsAttribute(out, "bounds", window.bounds);
        boundsAttribute(out, "touchable", window.touchable);
        attribute(out, "rect", window.rect);
        attribute(out, "region-read", window.regionRead);
        out.append("/>");
    }

    private static <N> void writeNodeRec(N node, int index, int displayWidth, int displayHeight,
            int depthRemaining, NodeAdapter<N> adapter, StringBuilder out) {
        Attributes a = adapter.attributes(node);
        int[] bounds = Arrays.copyOf(a.bounds, 4);
        int[] screenBounds = a.bounds;
        intersectOrKeep(bounds, 0, 0, displayWidth, displayHeight);
        if (a.windowBounds != null) {
            int[] window = a.windowBounds;
            intersectOrKeep(bounds, window[0], window[1], window[2], window[3]);
        }

        out.append("<node");
        attribute(out, "index", index);
        attribute(out, "text", a.rangeCurrent == null ? a.text : a.rangeCurrent.toString());
        attribute(out, "resource-id", a.resourceId);
        attribute(out, "class", a.className);
        attribute(out, "package", a.packageName);
        attribute(out, "content-desc", a.description);
        attribute(out, "checkable", a.checkable);
        attribute(out, "checked", a.checked);
        attribute(out, "clickable", a.clickable);
        if (a.a11yClick != null) attribute(out, "a11y-click", a.a11yClick.booleanValue());
        int hintsPosition = -1;
        if (a.tapHints != null) {
            out.append(" tap-hints=\"");
            hintsPosition = out.length();
            for (int shift = 12; shift >= 0; shift -= 4) {
                out.append(Character.forDigit((a.tapHints >> shift) & 15, 16));
            }
            out.append('"');
        }
        attribute(out, "enabled", a.enabled);
        attribute(out, "focusable", a.focusable);
        attribute(out, "focused", a.focused);
        attribute(out, "scrollable", a.scrollable);
        attribute(out, "long-clickable", a.longClickable);
        attribute(out, "password", a.password);
        attribute(out, "selected", a.selected);
        attribute(out, "visible-to-user", a.visible);
        attribute(out, "editable", a.editable);
        if (a.editable && !a.password && a.textSource != null) {
            attribute(out, "text-source", a.textSource);
        }
        boundsAttribute(out, "bounds", bounds);
        // The raw bounds before the display/window clipping above. The gesture
        // planner binds a touch point to this range, not to the clipped one.
        boundsAttribute(out, "screen-bounds", screenBounds);
        if (a.drawingOrder != null) {
            attribute(out, "drawing-order", a.drawingOrder.intValue());
        }
        if (a.hasHint) {
            attribute(out, "hint", a.hint);
        }
        if (a.displayId != null) {
            attribute(out, "display-id", a.displayId.intValue());
        } else if (a.windowMetaMissing) {
            attribute(out, "window-meta-missing", true);
        }
        if (a.windowId != null) {
            attribute(out, "window-id", a.windowId.intValue());
        }
        // A node whose children were cut by the depth budget is marked so a
        // gesture planner cannot treat a truncated subtree as complete
        // evidence. The public tree ignores this private attribute.
        if (depthRemaining <= 0 && adapter.childCount(node) > 0) {
            attribute(out, "truncated", true);
        }

        boolean hasVisibleChild = false;
        int count = depthRemaining > 0 ? adapter.childCount(node) : 0;
        for (int i = 0; i < count; i++) {
            N child = adapter.child(node, i);
            if (child == null) {
                // Bit 13 denotes a missing child slot. Do not enumerate twice.
                if (hintsPosition >= 0) {
                    out.setCharAt(hintsPosition, Character.forDigit((a.tapHints >> 12) | 2, 16));
                }
                continue;
            }
            try {
                if (adapter.visible(child)) {
                    if (!hasVisibleChild) {
                        out.append('>');
                        hasVisibleChild = true;
                    }
                    writeNodeRec(child, i, displayWidth, displayHeight, depthRemaining - 1,
                            adapter, out);
                }
            } finally {
                adapter.recycle(child);
            }
        }
        out.append(hasVisibleChild ? "</node>" : "/>");
    }

    static void intersectOrKeep(int[] bounds, int left, int top, int right, int bottom) {
        int intersectLeft = Math.max(bounds[0], left);
        int intersectTop = Math.max(bounds[1], top);
        int intersectRight = Math.min(bounds[2], right);
        int intersectBottom = Math.min(bounds[3], bottom);
        if (intersectLeft < intersectRight && intersectTop < intersectBottom) {
            bounds[0] = intersectLeft;
            bounds[1] = intersectTop;
            bounds[2] = intersectRight;
            bounds[3] = intersectBottom;
        }
    }

    private static void attribute(StringBuilder out, String name, int value) {
        out.append(' ').append(name).append("=\"").append(value).append('"');
    }

    private static void boundsAttribute(StringBuilder out, String name, int[] bounds) {
        out.append(' ').append(name).append("=\"[").append(bounds[0]).append(',')
                .append(bounds[1]).append("][").append(bounds[2]).append(',')
                .append(bounds[3]).append("]\"");
    }

    private static void attribute(StringBuilder out, String name, boolean value) {
        out.append(' ').append(name).append("=\"").append(value).append('"');
    }

    private static void attribute(StringBuilder out, String name, CharSequence value) {
        out.append(' ').append(name).append("=\"");
        if (value != null) {
            appendAttributeValue(out, value);
        }
        out.append('"');
    }

    private static void appendAttributeValue(StringBuilder out, CharSequence value) {
        for (int i = 0; i < value.length();) {
            int codePoint = Character.codePointAt(value, i);
            i += Character.charCount(codePoint);
            switch (codePoint) {
                case '&': out.append("&amp;"); break;
                case '<': out.append("&lt;"); break;
                case '>': out.append("&gt;"); break;
                case '"': out.append("&quot;"); break;
                case '\t': out.append("&#9;"); break;
                case '\n': out.append("&#10;"); break;
                case '\r': out.append("&#13;"); break;
                default: out.appendCodePoint(sanitizeCodePoint(codePoint));
            }
        }
    }

    // Match third_party/uiautomator/patches/0001-preserve-non-bmp-xml.patch.
    // Shared with the window query JSON so both private surfaces sanitize
    // strings identically.
    static int sanitizeCodePoint(int codePoint) {
        if (codePoint <= 0x8
                || (codePoint >= 0xB && codePoint <= 0xC)
                || (codePoint >= 0xE && codePoint <= 0x1F)
                || (codePoint >= 0x7F && codePoint <= 0x84)
                || (codePoint >= 0x86 && codePoint <= 0x9F)
                || (codePoint >= 0xD800 && codePoint <= 0xDFFF)
                || (codePoint >= 0xFDD0 && codePoint <= 0xFDDF)
                || codePoint == 0xFFFE || codePoint == 0xFFFF) {
            return '.';
        }
        return codePoint;
    }
}
