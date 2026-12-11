package com.mobileuse.vnext.shizuku;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.HashSet;
import java.util.Iterator;
import java.util.Set;

/**
 * Strict parser for the bounded private {@code gesture} request.
 *
 * <p>The same parser runs in the App bridge before any AIDL call and in the
 * user service before any device work. Every branch has an exact member set:
 * missing, extra, explicit-null and mistyped members are rejected, and the
 * extracted values still have to pass {@link ShizukuGestureRules}. The parsed
 * object is immutable and carries no coordinate text into logging.</p>
 */
public final class ShizukuGestureRequest {

    public final int displayId;
    public final String mode;
    public final String appInstance;
    public final String displayGeneration;
    public final String inputGeneration;
    public final int uid;
    public final long deadlineMs;

    public final String displayUniqueId;
    public final String displayName;
    public final int displayWidth;
    public final int displayHeight;
    public final int displayRotation;

    public final int windowId;
    public final int windowType;
    public final String windowPackage;
    public final int[] windowBounds;
    public final int[] windowTouchable;

    public final String gestureKind;
    public final int x;
    public final int y;
    public final String direction;
    public final String axis;
    public final int near;
    public final int far;

    private ShizukuGestureRequest(int displayId, String mode, String appInstance,
            String displayGeneration, String inputGeneration, int uid, long deadlineMs,
            String displayUniqueId, String displayName, int displayWidth, int displayHeight,
            int displayRotation, int windowId, int windowType, String windowPackage,
            int[] windowBounds, int[] windowTouchable, String gestureKind, int x, int y,
            String direction, String axis, int near, int far) {
        this.displayId = displayId;
        this.mode = mode;
        this.appInstance = appInstance;
        this.displayGeneration = displayGeneration;
        this.inputGeneration = inputGeneration;
        this.uid = uid;
        this.deadlineMs = deadlineMs;
        this.displayUniqueId = displayUniqueId;
        this.displayName = displayName;
        this.displayWidth = displayWidth;
        this.displayHeight = displayHeight;
        this.displayRotation = displayRotation;
        this.windowId = windowId;
        this.windowType = windowType;
        this.windowPackage = windowPackage;
        this.windowBounds = windowBounds;
        this.windowTouchable = windowTouchable;
        this.gestureKind = gestureKind;
        this.x = x;
        this.y = y;
        this.direction = direction;
        this.axis = axis;
        this.near = near;
        this.far = far;
    }

    public boolean isDoubleTap() {
        return ShizukuGestureRules.KIND_DOUBLE_TAP.equals(gestureKind);
    }

    public boolean isPinch() {
        return ShizukuGestureRules.KIND_PINCH.equals(gestureKind);
    }

    /** Returns the fully validated request, or {@code null} on any violation. */
    public static ShizukuGestureRequest parse(String json) {
        if (json == null || json.isEmpty()
                || json.getBytes(StandardCharsets.UTF_8).length
                        > ShizukuGestureRules.MAX_REQUEST_BYTES
                || json.indexOf(0) >= 0) {
            return null;
        }
        try {
            JSONObject root = new JSONObject(json);
            if (!exactKeys(root, "display_id", "mode", "app_instance", "display_generation",
                    "input_generation", "uid", "display", "window", "deadline_ms", "gesture")) {
                return null;
            }
            Integer displayId = intMember(root, "display_id");
            String mode = stringMember(root, "mode");
            String appInstance = stringMember(root, "app_instance");
            String displayGeneration = stringMember(root, "display_generation");
            String inputGeneration = stringMember(root, "input_generation");
            Integer uid = intMember(root, "uid");
            Long deadlineMs = longMember(root, "deadline_ms");
            if (displayId == null || mode == null || appInstance == null
                    || displayGeneration == null || inputGeneration == null
                    || uid == null || deadlineMs == null
                    || !ShizukuGestureRules.validDisplaySelection(mode, displayId)
                    || !ShizukuGestureRules.isUuid(appInstance)
                    || !ShizukuGestureRules.validGeneration(displayGeneration)
                    || !ShizukuGestureRules.isUuid(inputGeneration)
                    || uid <= 0 || deadlineMs <= 0L) {
                return null;
            }

            JSONObject display = objectMember(root, "display");
            if (display == null
                    || !exactKeys(display, "id", "unique_id", "name", "width", "height",
                            "rotation")) {
                return null;
            }
            Integer displayInfoId = intMember(display, "id");
            String uniqueId = stringMember(display, "unique_id");
            String name = stringMember(display, "name");
            Integer width = intMember(display, "width");
            Integer height = intMember(display, "height");
            Integer rotation = intMember(display, "rotation");
            if (displayInfoId == null || uniqueId == null || uniqueId.isEmpty()
                    || uniqueId.length() > 128 || name == null || name.isEmpty()
                    || name.length() > 128 || width == null || height == null
                    || width < 1 || height < 1
                    || width > ShizukuServiceRules.MAX_COORDINATE
                    || height > ShizukuServiceRules.MAX_COORDINATE
                    || rotation == null || rotation < 0 || rotation > 3
                    || displayInfoId.intValue() != displayId.intValue()) {
                return null;
            }

            JSONObject window = objectMember(root, "window");
            if (window == null) {
                return null;
            }
            // The Go planner sends layer with the selected window; the minimal
            // documented form omits it. Both exact member sets are accepted and
            // every other extra member is rejected.
            boolean windowWithLayer = exactKeys(window, "id", "type", "layer", "package",
                    "bounds", "touchable");
            if (!windowWithLayer
                    && !exactKeys(window, "id", "type", "package", "bounds", "touchable")) {
                return null;
            }
            if (windowWithLayer && intMember(window, "layer") == null) {
                return null;
            }
            Integer windowId = intMember(window, "id");
            Integer windowType = intMember(window, "type");
            String windowPackage = stringMember(window, "package");
            int[] bounds = intArray(window, "bounds");
            int[] touchable = intArray(window, "touchable");
            if (windowId == null || windowId < 0 || windowType == null
                    || windowType < 0 || windowType > 10
                    || windowPackage == null || windowPackage.isEmpty()
                    || windowPackage.length() > 255 || windowPackage.indexOf(0) >= 0
                    || !validRect(bounds) || !validRect(touchable)) {
                return null;
            }

            JSONObject gesture = objectMember(root, "gesture");
            if (gesture == null) {
                return null;
            }
            String kind = stringMember(gesture, "kind");
            Integer x = intMember(gesture, "x");
            Integer y = intMember(gesture, "y");
            if (kind == null || x == null || y == null) {
                return null;
            }
            String direction = null;
            String axis = null;
            Integer near = null;
            Integer far = null;
            if (ShizukuGestureRules.KIND_DOUBLE_TAP.equals(kind)) {
                if (!exactKeys(gesture, "kind", "x", "y")) {
                    return null;
                }
            } else if (ShizukuGestureRules.KIND_PINCH.equals(kind)) {
                if (!exactKeys(gesture, "kind", "x", "y", "direction", "near", "far",
                        "axis")) {
                    return null;
                }
                direction = stringMember(gesture, "direction");
                axis = stringMember(gesture, "axis");
                near = intMember(gesture, "near");
                far = intMember(gesture, "far");
                if (direction == null || axis == null || near == null || far == null) {
                    return null;
                }
            } else {
                return null;
            }
            if (ShizukuGestureRules.validateGesture(kind, x, y, direction, axis, near, far)
                    != null) {
                return null;
            }
            if (x >= width || y >= height) {
                return null;
            }

            return new ShizukuGestureRequest(displayId, mode, appInstance, displayGeneration,
                    inputGeneration, uid, deadlineMs, uniqueId, name, width, height, rotation,
                    windowId, windowType, windowPackage, bounds, touchable, kind, x, y,
                    direction, axis, near == null ? 0 : near, far == null ? 0 : far);
        } catch (JSONException | RuntimeException error) {
            return null;
        }
    }

    private static boolean exactKeys(JSONObject object, String... expectedKeys) {
        Set<String> expected = new HashSet<String>(Arrays.asList(expectedKeys));
        int count = 0;
        Iterator<String> keys = object.keys();
        while (keys.hasNext()) {
            String key = keys.next();
            if (!expected.remove(key)) {
                return false;
            }
            count++;
        }
        return expected.isEmpty() && count == expectedKeys.length;
    }

    private static Integer intMember(JSONObject object, String key) {
        Object value = object.opt(key);
        return value instanceof Integer ? (Integer) value : null;
    }

    private static Long longMember(JSONObject object, String key) {
        Object value = object.opt(key);
        if (value instanceof Integer) {
            return Long.valueOf(((Integer) value).longValue());
        }
        if (value instanceof Long) {
            return (Long) value;
        }
        return null;
    }

    private static String stringMember(JSONObject object, String key) {
        Object value = object.opt(key);
        return value instanceof String ? (String) value : null;
    }

    private static JSONObject objectMember(JSONObject object, String key) {
        Object value = object.opt(key);
        return value instanceof JSONObject ? (JSONObject) value : null;
    }

    private static int[] intArray(JSONObject object, String key) {
        Object value = object.opt(key);
        if (!(value instanceof JSONArray) || ((JSONArray) value).length() != 4) {
            return null;
        }
        JSONArray array = (JSONArray) value;
        int[] out = new int[4];
        for (int i = 0; i < 4; i++) {
            Object element = array.opt(i);
            if (!(element instanceof Integer)) {
                return null;
            }
            out[i] = ((Integer) element).intValue();
        }
        return out;
    }

    /** Four non-negative integers in left, top, right, bottom order. */
    private static boolean validRect(int[] rect) {
        return rect != null && rect[0] >= 0 && rect[1] >= 0
                && rect[2] >= rect[0] && rect[3] >= rect[1]
                && rect[2] <= ShizukuServiceRules.MAX_COORDINATE
                && rect[3] <= ShizukuServiceRules.MAX_COORDINATE;
    }
}