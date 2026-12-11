package com.mobileuse.vnext.shizuku;

/**
 * Pure-Java planning, geometry, validation and timing rules for the managed
 * double-tap and pinch gesture path.
 *
 * <p>Has no {@code android.*} or {@code org.json.*} dependency: callers pass
 * values already extracted from the bounded request JSON, so the complete
 * public surface is exercised directly on the host JVM. The closed timing
 * windows and half-distance mapping are the fixed first-generation policy of
 * proposal {@code act-double-tap-and-pinch} §5; changing them is a policy
 * revision, not a local tweak.</p>
 *
 * <p>Times are {@code uptimeMillis()} values. Every planned value below is a
 * target or a maximum; the injector measures the actual event time and stops
 * when the next event cannot enter its window.</p>
 */
public final class ShizukuGestureRules {

    public static final String KIND_DOUBLE_TAP = "double_tap";
    public static final String KIND_PINCH = "pinch";

    public static final String MODE_PRIMARY = "primary";
    public static final String MODE_VIRTUAL = "virtual";

    public static final String DIRECTION_EXPAND = "expand";
    public static final String DIRECTION_CONTRACT = "contract";
    public static final String AXIS_HORIZONTAL = "horizontal";
    public static final String AXIS_VERTICAL = "vertical";
    public static final String AMOUNT_SMALL = "small";
    public static final String AMOUNT_NORMAL = "normal";

    /** Bounded private bridge request. */
    public static final int MAX_REQUEST_BYTES = 2048;
    /** Execution-side backstop for the bridge's 3000 ms gesture budget. */
    public static final int MAX_TIMEOUT_MS = 3000;
    public static final int MAX_GENERATION_LENGTH = 64;
    public static final int MIN_NEAR_HALF_DISTANCE = 1;
    public static final int MAX_NEAR_HALF_DISTANCE = 2000;

    /** Double tap: DOWN/UP, 80 ms gap, DOWN/UP. */
    public static final int DOUBLE_TAP_EVENT_COUNT = 4;
    public static final int DOUBLE_TAP_HOLD_PLAN_MS = 40;
    public static final int DOUBLE_TAP_HOLD_MIN_MS = 40;
    public static final int DOUBLE_TAP_HOLD_MAX_MS = 80;
    public static final int DOUBLE_TAP_GAP_PLAN_MS = 80;
    public static final int DOUBLE_TAP_GAP_MIN_MS = 80;
    public static final int DOUBLE_TAP_GAP_MAX_MS = 120;
    public static final int DOUBLE_TAP_MAX_SPAN_MS = 280;

    /** Pinch: DOWN, POINTER_DOWN, 15 MOVEs, POINTER_UP, UP. */
    public static final int PINCH_EVENT_COUNT = 19;
    public static final int PINCH_MOVE_COUNT = 15;
    public static final int PINCH_POINTER_DOWN_PLAN_MS = 20;
    public static final int PINCH_POINTER_DOWN_MAX_MS = 40;
    public static final int PINCH_MOVE_PLAN_MS = 20;
    public static final int PINCH_MOVE_MAX_LATE_MS = 20;
    public static final int PINCH_LIFT_PLAN_MS = 320;
    public static final int PINCH_LIFT_MAX_MS = 360;

    private ShizukuGestureRules() {
    }

    /** One interpolated pinch layout; coordinates are logical pixels. */
    public static final class PinchPlan {
        public final int firstStartX;
        public final int firstStartY;
        public final int firstEndX;
        public final int firstEndY;
        public final int secondStartX;
        public final int secondStartY;
        public final int secondEndX;
        public final int secondEndY;

        PinchPlan(int firstStartX, int firstStartY, int firstEndX, int firstEndY,
                int secondStartX, int secondStartY, int secondEndX, int secondEndY) {
            this.firstStartX = firstStartX;
            this.firstStartY = firstStartY;
            this.firstEndX = firstEndX;
            this.firstEndY = firstEndY;
            this.secondStartX = secondStartX;
            this.secondStartY = secondStartY;
            this.secondEndX = secondEndX;
            this.secondEndY = secondEndY;
        }
    }

    /** {@code max(32, floor(min(width, height) / 10))}; -1 for invalid sizes. */
    public static int nearHalfDistance(int width, int height) {
        if (width < 1 || height < 1) {
            return -1;
        }
        return Math.max(32, Math.min(width, height) / 10);
    }

    /**
     * {@code floor(3 * near / 2)} for small and {@code 2 * near} for normal;
     * -1 for an invalid near distance or amount.
     */
    public static int farHalfDistance(int near, String amount) {
        if (near < MIN_NEAR_HALF_DISTANCE) {
            return -1;
        }
        if (AMOUNT_SMALL.equals(amount)) {
            return (3 * near) / 2;
        }
        if (AMOUNT_NORMAL.equals(amount)) {
            return 2 * near;
        }
        return -1;
    }

    public static boolean isSmallAmount(String amount) {
        return AMOUNT_SMALL.equals(amount);
    }

    public static boolean isNormalAmount(String amount) {
        return AMOUNT_NORMAL.equals(amount);
    }

    /**
     * True when {@code far} is one of the two planned outer half distances for
     * {@code near}. The request carries the resolved endpoint distances and no
     * amount, so either closed ratio is accepted.
     */
    public static boolean isPlannedFar(int near, int far) {
        return near >= MIN_NEAR_HALF_DISTANCE
                && (far == (3 * near) / 2 || far == 2 * near);
    }

    /** True when {@code near} is the fixed half distance for the screen size. */
    public static boolean isPlannedNear(int width, int height, int near) {
        return near >= MIN_NEAR_HALF_DISTANCE && near == nearHalfDistance(width, height);
    }

    /**
     * Builds the fixed-center pinch layout. Expand moves from {@code near} to
     * {@code far}; contract moves the same distance in reverse. The first
     * pointer sits on the negative axis, the second on the positive axis.
     */
    public static PinchPlan pinchPlan(int centerX, int centerY, int near, int far,
            String direction, String axis) {
        int start;
        int end;
        if (DIRECTION_EXPAND.equals(direction)) {
            start = near;
            end = far;
        } else if (DIRECTION_CONTRACT.equals(direction)) {
            start = far;
            end = near;
        } else {
            return null;
        }
        if (near < MIN_NEAR_HALF_DISTANCE || far <= near || centerX < 0 || centerY < 0) {
            return null;
        }
        if (AXIS_HORIZONTAL.equals(axis)) {
            return new PinchPlan(centerX - start, centerY, centerX - end, centerY,
                    centerX + start, centerY, centerX + end, centerY);
        }
        if (AXIS_VERTICAL.equals(axis)) {
            return new PinchPlan(centerX, centerY - start, centerX, centerY - end,
                    centerX, centerY + start, centerX, centerY + end);
        }
        return null;
    }

    /**
     * The 15 MOVE rows as {@code {firstX, firstY, secondX, secondY}}; the last
     * step reaches the planned outer endpoints exactly.
     */
    public static int[][] pinchSteps(PinchPlan plan) {
        if (plan == null) {
            return null;
        }
        int[][] steps = new int[PINCH_MOVE_COUNT][4];
        for (int step = 1; step <= PINCH_MOVE_COUNT; step++) {
            steps[step - 1][0] = interpolate(plan.firstStartX, plan.firstEndX, step);
            steps[step - 1][1] = interpolate(plan.firstStartY, plan.firstEndY, step);
            steps[step - 1][2] = interpolate(plan.secondStartX, plan.secondEndX, step);
            steps[step - 1][3] = interpolate(plan.secondStartY, plan.secondEndY, step);
        }
        return steps;
    }

    /** Rounded linear interpolation from step 1..15; deterministic integer math. */
    static int interpolate(int from, int to, int step) {
        long numerator = (long) (to - from) * step;
        int steps = PINCH_MOVE_COUNT;
        long half = steps / 2;
        long rounded = numerator >= 0
                ? (numerator + half) / steps : -((-numerator + half) / steps);
        return from + (int) rounded;
    }

    /** True when every planned pinch coordinate lies inside the display. */
    public static boolean pointsWithinDisplay(PinchPlan plan, int width, int height) {
        if (plan == null || width < 1 || height < 1) {
            return false;
        }
        int[][] steps = pinchSteps(plan);
        if (!within(plan.firstStartX, plan.firstStartY, width, height)
                || !within(plan.firstEndX, plan.firstEndY, width, height)
                || !within(plan.secondStartX, plan.secondStartY, width, height)
                || !within(plan.secondEndX, plan.secondEndY, width, height)) {
            return false;
        }
        for (int[] step : steps) {
            if (!within(step[0], step[1], width, height)
                    || !within(step[2], step[3], width, height)) {
                return false;
            }
        }
        return true;
    }

    /** True when the double-tap point lies inside the display. */
    public static boolean pointWithinDisplay(int x, int y, int width, int height) {
        return within(x, y, width, height);
    }

    private static boolean within(int x, int y, int width, int height) {
        return x >= 0 && y >= 0 && x < width && y < height;
    }

    /**
     * Validates extracted gesture members. Returns {@code null} when the shape
     * and values are admissible, otherwise a fixed reason code. Member
     * presence/absence for each branch is checked by the request parser; this
     * method only sees the values it passes.
     */
    public static String validateGesture(String kind, int x, int y, String direction,
            String axis, Integer near, Integer far) {
        if (x < 0 || y < 0 || x > ShizukuServiceRules.MAX_COORDINATE
                || y > ShizukuServiceRules.MAX_COORDINATE) {
            return "coordinate";
        }
        if (KIND_DOUBLE_TAP.equals(kind)) {
            if (direction != null || axis != null || near != null || far != null) {
                return "member";
            }
            return null;
        }
        if (KIND_PINCH.equals(kind)) {
            if (!isDirection(direction)) {
                return "direction";
            }
            if (!isAxis(axis)) {
                return "axis";
            }
            if (near == null || near < MIN_NEAR_HALF_DISTANCE
                    || near > MAX_NEAR_HALF_DISTANCE) {
                return "near";
            }
            if (far == null || far <= near) {
                return "far";
            }
            return null;
        }
        return "kind";
    }

    public static boolean isDirection(String direction) {
        return DIRECTION_EXPAND.equals(direction) || DIRECTION_CONTRACT.equals(direction);
    }

    public static boolean isAxis(String axis) {
        return AXIS_HORIZONTAL.equals(axis) || AXIS_VERTICAL.equals(axis);
    }

    /** Primary must be exactly 0; virtual must be a positive display id. */
    public static boolean validDisplaySelection(String mode, int displayId) {
        if (MODE_PRIMARY.equals(mode)) {
            return displayId == 0;
        }
        if (MODE_VIRTUAL.equals(mode)) {
            return displayId > 0;
        }
        return false;
    }

    public static boolean validGeneration(String generation) {
        if (generation == null || generation.isEmpty()
                || generation.length() > MAX_GENERATION_LENGTH) {
            return false;
        }
        for (int i = 0; i < generation.length(); i++) {
            char character = generation.charAt(i);
            if (character == 0 || character == '\n' || character == '\r') {
                return false;
            }
        }
        return true;
    }

    public static boolean isUuid(String value) {
        return ShizukuServiceRules.isUuid(value);
    }

    public static boolean validDoubleTapHold(long holdMs) {
        return holdMs >= DOUBLE_TAP_HOLD_MIN_MS && holdMs <= DOUBLE_TAP_HOLD_MAX_MS;
    }

    public static boolean validDoubleTapGap(long gapMs) {
        return gapMs >= DOUBLE_TAP_GAP_MIN_MS && gapMs <= DOUBLE_TAP_GAP_MAX_MS;
    }

    public static boolean validDoubleTapSpan(long spanMs) {
        return spanMs >= 0L && spanMs <= DOUBLE_TAP_MAX_SPAN_MS;
    }

    /** The second DOWN must precede the device double-tap timeout. */
    public static boolean secondDownWithinTimeout(long firstDown, long secondDown,
            int deviceDoubleTapTimeoutMs) {
        if (secondDown < firstDown || deviceDoubleTapTimeoutMs < 1) {
            return false;
        }
        return secondDown - firstDown < deviceDoubleTapTimeoutMs;
    }

    public static boolean validPinchPointerDownDelay(long delayMs) {
        return delayMs >= 0L && delayMs <= PINCH_POINTER_DOWN_MAX_MS;
    }

    public static boolean validPinchMoveLateness(long lateMs) {
        return lateMs >= 0L && lateMs <= PINCH_MOVE_MAX_LATE_MS;
    }

    public static boolean validPinchLiftSpan(long spanMs) {
        return spanMs >= 0L && spanMs <= PINCH_LIFT_MAX_MS;
    }

    public static int doubleTapEventCount() {
        return DOUBLE_TAP_EVENT_COUNT;
    }

    public static int pinchMoveCount() {
        return PINCH_MOVE_COUNT;
    }

    public static int pinchEventCount() {
        return PINCH_EVENT_COUNT;
    }
}