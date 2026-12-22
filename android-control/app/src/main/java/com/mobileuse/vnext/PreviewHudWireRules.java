package com.mobileuse.vnext;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

/**
 * 纯 Java 的 {@code preview_hud} 线协议严格校验与不可变值模型。
 * 不依赖 {@code android.*} 或 {@code org.json.*}，可在宿主 JDK（{@code --release 8}）直接单测。
 */
final class PreviewHudWireRules {
    static final int MAX_EVENTS = 8;
    static final int MAX_OPERATION_ID_LEN = 64;
    static final int MAX_SCREEN_DIM = 16384;
    static final int MIN_DURATION_MS = 50;
    static final int MAX_DURATION_MS = 2000;
    static final int MAX_KEY_LEN = 32;

    /** 供调用方把 {@code JSONObject.NULL} 映射为显式 null 哨兵并触发严格拒绝。 */
    static final Object NULL_SENTINEL = new Object();

    static final String KIND_TAP = "tap";
    static final String KIND_LONG_PRESS = "long_press";
    static final String KIND_DOUBLE_TAP = "double_tap";
    static final String KIND_SWIPE = "swipe";
    static final String KIND_SCROLL = "scroll";
    static final String KIND_PINCH = "pinch";
    static final String KIND_TEXT = "text";
    static final String KIND_KEY = "key";

    static final String STAGE_AIM = "aim";
    static final String STAGE_ACTIVE = "active";
    static final String STAGE_SUCCEEDED = "succeeded";
    static final String STAGE_FAILED = "failed";
    static final String STAGE_UNCERTAIN = "uncertain";
    static final String STAGE_PARTIAL = "partial";

    private static final Pattern UUID_PATTERN = Pattern.compile(
            "^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$");

    private static final Set<String> ALLOWED_KEYS = Collections.unmodifiableSet(new HashSet<>(Arrays.asList(
            "id", "seq", "operation_id", "display_generation",
            "screen_width", "screen_height", "rotation", "kind", "stage",
            "duration_ms", "point", "from", "to", "from2", "to2", "target_rect", "key")));

    private static final Set<String> KINDS = Collections.unmodifiableSet(new HashSet<>(Arrays.asList(
            KIND_TAP, KIND_LONG_PRESS, KIND_DOUBLE_TAP, KIND_SWIPE,
            KIND_SCROLL, KIND_PINCH, KIND_TEXT, KIND_KEY)));

    private static final Set<String> STAGES = Collections.unmodifiableSet(new HashSet<>(Arrays.asList(
            STAGE_AIM, STAGE_ACTIVE, STAGE_SUCCEEDED, STAGE_FAILED,
            STAGE_UNCERTAIN, STAGE_PARTIAL)));

    private static final String[] MODIFIER_ORDER = { "CTRL", "ALT", "SHIFT", "META" };

    private static final Set<String> NON_ALNUM_KEYS = Collections.unmodifiableSet(new HashSet<>(Arrays.asList(
            "BACK", "ENTER", "DEL", "TAB", "ESCAPE",
            "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_CENTER",
            "FORWARD_DEL", "MOVE_HOME", "MOVE_END",
            "PAGE_UP", "PAGE_DOWN", "SPACE", "MENU", "SEARCH",
            "COPY", "CUT", "PASTE",
            "HOME", "APP_SWITCH")));

    private PreviewHudWireRules() {
    }

    static final class IntPoint {
        final int x;
        final int y;

        IntPoint(int x, int y) {
            this.x = x;
            this.y = y;
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof IntPoint)) return false;
            IntPoint other = (IntPoint) o;
            return x == other.x && y == other.y;
        }

        @Override
        public int hashCode() {
            return 31 * x + y;
        }
    }

    static final class IntRect {
        final int left;
        final int top;
        final int right;
        final int bottom;

        IntRect(int left, int top, int right, int bottom) {
            this.left = left;
            this.top = top;
            this.right = right;
            this.bottom = bottom;
        }

        long area() {
            return (long) (right - left) * (long) (bottom - top);
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof IntRect)) return false;
            IntRect other = (IntRect) o;
            return left == other.left && top == other.top
                    && right == other.right && bottom == other.bottom;
        }

        @Override
        public int hashCode() {
            int result = left;
            result = 31 * result + top;
            result = 31 * result + right;
            result = 31 * result + bottom;
            return result;
        }
    }

    static final class PreviewHudEvent {
        final long id;
        final long seq;
        final String operationId;
        final String displayGeneration;
        final int screenWidth;
        final int screenHeight;
        final int rotation;
        final String kind;
        final String stage;
        final Integer durationMs;
        final IntPoint point;
        final IntPoint from;
        final IntPoint to;
        final IntPoint from2;
        final IntPoint to2;
        final IntRect targetRect;
        final String key;

        PreviewHudEvent(long id, long seq, String operationId, String displayGeneration,
                int screenWidth, int screenHeight, int rotation, String kind, String stage,
                Integer durationMs, IntPoint point, IntPoint from, IntPoint to,
                IntPoint from2, IntPoint to2, IntRect targetRect, String key) {
            this.id = id;
            this.seq = seq;
            this.operationId = operationId;
            this.displayGeneration = displayGeneration;
            this.screenWidth = screenWidth;
            this.screenHeight = screenHeight;
            this.rotation = rotation;
            this.kind = kind;
            this.stage = stage;
            this.durationMs = durationMs;
            this.point = point;
            this.from = from;
            this.to = to;
            this.from2 = from2;
            this.to2 = to2;
            this.targetRect = targetRect;
            this.key = key;
        }

        boolean isKey() {
            return KIND_KEY.equals(kind);
        }

        boolean isTerminal() {
            return STAGE_SUCCEEDED.equals(stage)
                    || STAGE_FAILED.equals(stage)
                    || STAGE_UNCERTAIN.equals(stage)
                    || STAGE_PARTIAL.equals(stage);
        }

        boolean matchesDisplay(String generation, int width, int height, int rot) {
            return displayGeneration.equals(generation)
                    && screenWidth == width
                    && screenHeight == height
                    && rotation == rot;
        }
    }

    static List<PreviewHudEvent> parseEvents(List<?> rawEvents) {
        if (rawEvents == null) {
            throw invalid("preview_hud");
        }
        if (rawEvents.size() > MAX_EVENTS) {
            throw invalid("preview_hud length");
        }
        if (rawEvents.isEmpty()) {
            return Collections.emptyList();
        }
        List<PreviewHudEvent> parsed = new ArrayList<>(rawEvents.size());
        for (int i = 0; i < rawEvents.size(); i++) {
            Object raw = rawEvents.get(i);
            if (!(raw instanceof Map<?, ?>)) {
                throw invalid("preview_hud[" + i + "]");
            }
            parsed.add(parseEvent((Map<?, ?>) raw));
        }
        return Collections.unmodifiableList(parsed);
    }

    static PreviewHudEvent parseEvent(Map<?, ?> map) {
        if (map == null) {
            throw invalid("event");
        }
        for (Map.Entry<?, ?> entry : map.entrySet()) {
            Object rawKey = entry.getKey();
            if (!(rawKey instanceof String)) {
                throw invalid("non-string key");
            }
            String field = (String) rawKey;
            if (!ALLOWED_KEYS.contains(field)) {
                throw invalid("unknown key: " + field);
            }
            Object value = entry.getValue();
            if (value == null || value == NULL_SENTINEL) {
                throw invalid("null value: " + field);
            }
        }

        long id = requirePositiveLong(map, "id");
        long seq = requirePositiveLong(map, "seq");
        String operationId = requireNonEmptyString(map, "operation_id", MAX_OPERATION_ID_LEN);
        String displayGeneration = requireUuid(map, "display_generation");
        int screenWidth = requireBoundedInt(map, "screen_width", 1, MAX_SCREEN_DIM);
        int screenHeight = requireBoundedInt(map, "screen_height", 1, MAX_SCREEN_DIM);
        int rotation = requireBoundedInt(map, "rotation", 0, 3);
        String kind = requireEnum(map, "kind", KINDS);
        String stage = requireEnum(map, "stage", STAGES);

        Integer durationMs = optionalBoundedInt(map, "duration_ms", MIN_DURATION_MS, MAX_DURATION_MS);
        IntPoint point = optionalPoint(map, "point", screenWidth, screenHeight);
        IntPoint from = optionalPoint(map, "from", screenWidth, screenHeight);
        IntPoint to = optionalPoint(map, "to", screenWidth, screenHeight);
        IntPoint from2 = optionalPoint(map, "from2", screenWidth, screenHeight);
        IntPoint to2 = optionalPoint(map, "to2", screenWidth, screenHeight);
        IntRect targetRect = optionalRect(map, "target_rect", screenWidth, screenHeight);
        String key = optionalString(map, "key");

        if ((from == null) != (to == null)) {
            throw invalid("from/to must be paired");
        }
        if (from != null && !(KIND_SWIPE.equals(kind) || KIND_SCROLL.equals(kind) || KIND_PINCH.equals(kind))) {
            throw invalid("from/to not allowed for kind: " + kind);
        }
        if ((from2 == null) != (to2 == null)) {
            throw invalid("from2/to2 must be paired");
        }
        if (from2 != null && (!KIND_PINCH.equals(kind) || from == null)) {
            throw invalid("from2/to2 require pinch and from/to");
        }

        if (KIND_KEY.equals(kind)) {
            if (key == null || !isValidRedactedKey(key)) {
                throw invalid("key");
            }
            if (durationMs != null || point != null || from != null || to != null
                    || from2 != null || to2 != null || targetRect != null) {
                throw invalid("key event must not carry spatial fields or duration_ms");
            }
        } else {
            if (key != null) {
                throw invalid("non-key event must not carry key");
            }
            if (point == null && targetRect == null && from == null) {
                throw invalid("spatial event requires point, target_rect, or from/to");
            }
        }

        return new PreviewHudEvent(id, seq, operationId, displayGeneration,
                screenWidth, screenHeight, rotation, kind, stage,
                durationMs, point, from, to, from2, to2, targetRect, key);
    }

    /**
     * 与 Go {@code controlKeySummary()} 和 {@code protocol.Keys} 一致的封闭脱敏键名文法。
     */
    static boolean isValidRedactedKey(String key) {
        if (key == null || key.isEmpty() || key.length() > MAX_KEY_LEN) {
            return false;
        }
        if (key.indexOf('+') < 0) {
            return "CHAR".equals(key) || "DIGIT".equals(key) || NON_ALNUM_KEYS.contains(key);
        }
        if (key.charAt(0) == '+' || key.charAt(key.length() - 1) == '+') {
            return false;
        }
        String[] parts = key.split("\\+", -1);
        if (parts.length < 2 || parts.length > MODIFIER_ORDER.length + 1) {
            return false;
        }
        int lastModIndex = -1;
        for (int i = 0; i < parts.length - 1; i++) {
            String mod = parts[i];
            int idx = modifierIndex(mod);
            if (idx < 0 || idx <= lastModIndex) {
                return false;
            }
            lastModIndex = idx;
        }
        String mainKey = parts[parts.length - 1];
        if (!isProtocolKey(mainKey)) {
            return false;
        }
        if ("HOME".equals(mainKey) || "APP_SWITCH".equals(mainKey)) {
            return false;
        }
        if (parts.length == 2 && "SHIFT".equals(parts[0]) && isAlnumKey(mainKey)) {
            return false;
        }
        return true;
    }

    private static int modifierIndex(String name) {
        for (int i = 0; i < MODIFIER_ORDER.length; i++) {
            if (MODIFIER_ORDER[i].equals(name)) {
                return i;
            }
        }
        return -1;
    }

    private static boolean isLetterKey(String key) {
        return key.length() == 1 && key.charAt(0) >= 'A' && key.charAt(0) <= 'Z';
    }

    private static boolean isDigitKey(String key) {
        return key.length() == 1 && key.charAt(0) >= '0' && key.charAt(0) <= '9';
    }

    private static boolean isAlnumKey(String key) {
        return isLetterKey(key) || isDigitKey(key);
    }

    private static boolean isProtocolKey(String key) {
        return isAlnumKey(key) || NON_ALNUM_KEYS.contains(key);
    }

    private static long requirePositiveLong(Map<?, ?> map, String field) {
        if (!map.containsKey(field)) {
            throw invalid("missing " + field);
        }
        long value = requireIntegralLong(map.get(field), field);
        if (value < 1L) {
            throw invalid(field);
        }
        return value;
    }

    private static int requireBoundedInt(Map<?, ?> map, String field, int min, int max) {
        if (!map.containsKey(field)) {
            throw invalid("missing " + field);
        }
        return requireIntegralInt(map.get(field), field, min, max);
    }

    private static Integer optionalBoundedInt(Map<?, ?> map, String field, int min, int max) {
        if (!map.containsKey(field)) {
            return null;
        }
        return requireIntegralInt(map.get(field), field, min, max);
    }

    private static long requireIntegralLong(Object raw, String field) {
        if (raw instanceof Byte || raw instanceof Short
                || raw instanceof Integer || raw instanceof Long) {
            return ((Number) raw).longValue();
        }
        throw invalid(field);
    }

    private static int requireIntegralInt(Object raw, String field, int min, int max) {
        long value = requireIntegralLong(raw, field);
        if (value < min || value > max) {
            throw invalid(field);
        }
        return (int) value;
    }

    private static String requireNonEmptyString(Map<?, ?> map, String field, int maxLen) {
        if (!map.containsKey(field)) {
            throw invalid("missing " + field);
        }
        String value = requireString(map.get(field), field);
        if (value.isEmpty() || value.trim().isEmpty() || value.length() > maxLen) {
            throw invalid(field);
        }
        return value;
    }

    private static String optionalString(Map<?, ?> map, String field) {
        if (!map.containsKey(field)) {
            return null;
        }
        return requireString(map.get(field), field);
    }

    private static String requireString(Object raw, String field) {
        if (raw instanceof String) {
            return (String) raw;
        }
        throw invalid(field);
    }

    private static String requireUuid(Map<?, ?> map, String field) {
        String value = requireNonEmptyString(map, field, 36);
        if (!UUID_PATTERN.matcher(value).matches()) {
            throw invalid(field);
        }
        return value;
    }

    private static String requireEnum(Map<?, ?> map, String field, Set<String> allowed) {
        String value = requireNonEmptyString(map, field, 32);
        if (!allowed.contains(value)) {
            throw invalid(field);
        }
        return value;
    }

    private static IntPoint optionalPoint(Map<?, ?> map, String field, int screenWidth, int screenHeight) {
        if (!map.containsKey(field)) {
            return null;
        }
        Object raw = map.get(field);
        if (!(raw instanceof List<?>)) {
            throw invalid(field);
        }
        List<?> list = (List<?>) raw;
        if (list.size() != 2) {
            throw invalid(field);
        }
        int x = requireIntegralInt(list.get(0), field + "[0]", 0, screenWidth - 1);
        int y = requireIntegralInt(list.get(1), field + "[1]", 0, screenHeight - 1);
        return new IntPoint(x, y);
    }

    private static IntRect optionalRect(Map<?, ?> map, String field, int screenWidth, int screenHeight) {
        if (!map.containsKey(field)) {
            return null;
        }
        Object raw = map.get(field);
        if (!(raw instanceof List<?>)) {
            throw invalid(field);
        }
        List<?> list = (List<?>) raw;
        if (list.size() != 4) {
            throw invalid(field);
        }
        int left = requireIntegralInt(list.get(0), field + "[0]", 0, screenWidth);
        int top = requireIntegralInt(list.get(1), field + "[1]", 0, screenHeight);
        int right = requireIntegralInt(list.get(2), field + "[2]", 0, screenWidth);
        int bottom = requireIntegralInt(list.get(3), field + "[3]", 0, screenHeight);
        if (left >= right || top >= bottom) {
            throw invalid(field);
        }
        return new IntRect(left, top, right, bottom);
    }

    private static IllegalArgumentException invalid(String detail) {
        return new IllegalArgumentException("invalid preview_hud: " + detail);
    }
}
