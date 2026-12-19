package com.mobileuse.vnext.shizuku;

import java.util.List;

/**
 * Display and window evidence shared by the per-display hierarchy dump and the
 * window short query.
 *
 * <p>This class is deliberately free of {@code android.*} types: it only
 * aggregates two system display readings, holds one bounded window list and
 * formats the compact query JSON. That keeps the ok/missing/conflict split and
 * the exact wire shape testable on the host JVM. Every instance is frame-local
 * and is dropped with the request that created it.</p>
 */
final class ShizukuHierarchyEvidence {
    /** Hard bound of one frame's window evidence. */
    static final int MAX_WINDOWS = 128;
    /** A reading or listing exists for this frame. */
    static final String STATE_OK = "ok";
    /** A reading or listing is unavailable for this frame. */
    static final String STATE_MISSING = "missing";

    /**
     * One {@code IDisplayManager.getDisplayInfo(displayId)} reading. Only the
     * identity members the gesture path compares are kept; no display object or
     * system handle escapes the read.
     */
    static final class DisplayFacts {
        final int displayId;
        final String uniqueId;
        final String name;
        final int width;
        final int height;
        final int rotation;

        DisplayFacts(int displayId, String uniqueId, String name, int width, int height,
                int rotation) {
            this.displayId = displayId;
            this.uniqueId = uniqueId;
            this.name = name;
            this.width = width;
            this.height = height;
            this.rotation = rotation;
        }

        /**
         * Whether the reading can describe a display at all. An empty identity,
         * a non-positive size, a negative id or a negative rotation is a failed
         * read, never a confirmable display.
         */
        boolean usable() {
            return displayId >= 0
                    && uniqueId != null && !uniqueId.isEmpty()
                    && name != null && !name.isEmpty()
                    && width > 0 && height > 0
                    && rotation >= 0;
        }

        boolean sameAs(DisplayFacts other) {
            return other != null
                    && displayId == other.displayId
                    && width == other.width
                    && height == other.height
                    && rotation == other.rotation
                    && equal(uniqueId, other.uniqueId)
                    && equal(name, other.name);
        }

        private static boolean equal(String left, String right) {
            return left == null ? right == null : left.equals(right);
        }
    }

    /**
     * The two readings taken immediately before and immediately after one
     * window/node collection. Conflict is set only when both usable readings
     * exist and any identity member differs; a missing reading is not a
     * conflict, it is unavailable evidence.
     */
    static final class DisplayEvidence {
        final DisplayFacts before;
        final DisplayFacts after;
        final boolean conflict;

        DisplayEvidence(DisplayFacts before, DisplayFacts after) {
            this.before = before == null || !before.usable() ? null : before;
            this.after = after == null || !after.usable() ? null : after;
            this.conflict = this.before != null && this.after != null
                    && !this.before.sameAs(this.after);
        }

        boolean beforeOk() {
            return before != null;
        }

        boolean afterOk() {
            return after != null;
        }

        /** The one identity set both readings agree on, or null. */
        DisplayFacts confirmed() {
            return before == null || after == null || conflict ? null : after;
        }
    }

    /**
     * One window of the target display in source listing order. Geometry is
     * copied so a recycled window object can never back a live record.
     */
    static final class WindowRecord {
        final int id;
        final int type;
        final int layer;
        final String packageName;
        final int[] bounds;
        final int[] touchable;
        final boolean rect;
        final boolean regionRead;

        WindowRecord(int id, int type, int layer, String packageName, int[] bounds,
                int[] touchable, boolean rect) {
            this(id, type, layer, packageName, bounds, touchable, rect, false);
        }

        WindowRecord(int id, int type, int layer, String packageName, int[] bounds,
                int[] touchable, boolean rect, boolean regionRead) {
            this.id = id;
            this.type = type;
            this.layer = layer;
            this.packageName = packageName == null ? "" : packageName;
            this.bounds = copyRect(bounds);
            this.touchable = touchable == null ? this.bounds : copyRect(touchable);
            this.rect = rect;
            this.regionRead = regionRead;
        }

        private static int[] copyRect(int[] value) {
            if (value == null || value.length != 4) {
                return new int[] {0, 0, 0, 0};
            }
            return new int[] {value[0], value[1], value[2], value[3]};
        }
    }

    /**
     * Compact JSON of one target-display window short query:
     * {@code {"display_id":N,"windows":[{"id":..,...}, ...]}}. The list is
     * truncated to {@link #MAX_WINDOWS} and every string is sanitized exactly
     * like a hierarchy attribute before it is escaped.
     */
    static String windowsJson(int displayId, List<WindowRecord> windows) {
        StringBuilder out = new StringBuilder(
                64 + (windows == null ? 0 : windows.size()) * 128);
        out.append("{\"display_id\":").append(displayId).append(",\"windows\":[");
        if (windows != null) {
            int count = Math.min(windows.size(), MAX_WINDOWS);
            boolean first = true;
            for (int i = 0; i < count; i++) {
                WindowRecord window = windows.get(i);
                if (window == null) {
                    continue;
                }
                if (!first) {
                    out.append(',');
                }
                first = false;
                appendWindow(out, window);
            }
        }
        return out.append("]}").toString();
    }

    private static void appendWindow(StringBuilder out, WindowRecord window) {
        out.append("{\"id\":").append(window.id)
                .append(",\"type\":").append(window.type)
                .append(",\"layer\":").append(window.layer)
                .append(",\"package\":");
        appendJsonString(out, window.packageName);
        out.append(",\"bounds\":");
        appendJsonRect(out, window.bounds);
        out.append(",\"touchable\":");
        appendJsonRect(out, window.touchable);
        out.append(",\"rect\":").append(window.rect).append('}');
    }

    private static void appendJsonRect(StringBuilder out, int[] rect) {
        out.append('[').append(rect[0]).append(',').append(rect[1]).append(',')
                .append(rect[2]).append(',').append(rect[3]).append(']');
    }

    private static void appendJsonString(StringBuilder out, CharSequence value) {
        out.append('"');
        if (value != null) {
            for (int i = 0; i < value.length();) {
                int codePoint = Character.codePointAt(value, i);
                i += Character.charCount(codePoint);
                int sanitized = ShizukuHierarchyXml.sanitizeCodePoint(codePoint);
                switch (sanitized) {
                    case '"': out.append("\\\""); break;
                    case '\\': out.append("\\\\"); break;
                    case '\t': out.append("\\t"); break;
                    case '\n': out.append("\\n"); break;
                    case '\r': out.append("\\r"); break;
                    default:
                        if (sanitized < 0x20 || (sanitized >= 0x7F && sanitized <= 0x9F)) {
                            out.append("\\u");
                            String hex = Integer.toHexString(sanitized);
                            for (int pad = hex.length(); pad < 4; pad++) {
                                out.append('0');
                            }
                            out.append(hex);
                        } else {
                            out.appendCodePoint(sanitized);
                        }
                }
            }
        }
        out.append('"');
    }

    private ShizukuHierarchyEvidence() {
    }
}
