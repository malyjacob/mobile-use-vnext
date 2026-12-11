package com.mobileuse.vnext.shizuku;

/**
 * Pure JVM tests for {@link ShizukuGestureRules}: half-distance mapping,
 * the four proposal endpoint rows, 15-step pinch interpolation, the closed
 * double-tap and pinch timing windows, and the request geometry rejections.
 */
public final class ShizukuGestureRulesTest {

    public static void main(String[] args) {
        testHalfDistances();
        testEndpointRows();
        testPinchSteps();
        testEventCounts();
        testDoubleTapTiming();
        testPinchTiming();
        testRejections();
        System.out.println("ShizukuGestureRulesTest passed");
    }

    private static void testHalfDistances() {
        check(ShizukuGestureRules.nearHalfDistance(1080, 2400) == 108, "1080 -> near 108");
        check(ShizukuGestureRules.farHalfDistance(108, "small") == 162,
                "small 108 -> far 162");
        check(ShizukuGestureRules.farHalfDistance(108, "normal") == 216,
                "normal 108 -> far 216");
        check(ShizukuGestureRules.nearHalfDistance(2400, 1080) == 108,
                "minimum dimension is used");
        check(ShizukuGestureRules.nearHalfDistance(1000, 2400) == 100, "1000 -> near 100");
        check(ShizukuGestureRules.farHalfDistance(100, "small") == 150, "100 small -> 150");
        check(ShizukuGestureRules.farHalfDistance(100, "normal") == 200, "100 normal -> 200");
        check(ShizukuGestureRules.nearHalfDistance(330, 330) == 33, "small screen floor");
        check(ShizukuGestureRules.farHalfDistance(33, "small") == 49, "33 small floors to 49");
        check(ShizukuGestureRules.nearHalfDistance(300, 200) == 32, "floor is clamped to 32");
        check(ShizukuGestureRules.nearHalfDistance(0, 200) == -1, "zero width rejected");
        check(ShizukuGestureRules.farHalfDistance(0, "small") == -1, "zero near rejected");
        check(ShizukuGestureRules.farHalfDistance(100, "page") == -1, "unknown amount rejected");

        check(ShizukuGestureRules.isPlannedNear(1080, 2400, 108), "planned near matches");
        check(!ShizukuGestureRules.isPlannedNear(1080, 2400, 107), "other near rejected");
        check(ShizukuGestureRules.isPlannedFar(108, 162), "small far is planned");
        check(ShizukuGestureRules.isPlannedFar(108, 216), "normal far is planned");
        check(!ShizukuGestureRules.isPlannedFar(108, 163), "unplanned far rejected");
        check(!ShizukuGestureRules.isPlannedFar(108, 108), "far must exceed near");
    }

    private static void testEndpointRows() {
        int centerX = 540;
        int centerY = 1200;
        int near = 108;

        ShizukuGestureRules.PinchPlan smallExpand = ShizukuGestureRules.pinchPlan(
                centerX, centerY, near, 162, "expand", "horizontal");
        check(smallExpand != null, "small expand plan");
        checkPoint(smallExpand.firstStartX, smallExpand.firstStartY, 432, 1200,
                "small expand first start");
        checkPoint(smallExpand.firstEndX, smallExpand.firstEndY, 378, 1200,
                "small expand first end");
        checkPoint(smallExpand.secondStartX, smallExpand.secondStartY, 648, 1200,
                "small expand second start");
        checkPoint(smallExpand.secondEndX, smallExpand.secondEndY, 702, 1200,
                "small expand second end");

        ShizukuGestureRules.PinchPlan smallContract = ShizukuGestureRules.pinchPlan(
                centerX, centerY, near, 162, "contract", "horizontal");
        check(smallContract != null, "small contract plan");
        checkPoint(smallContract.firstStartX, smallContract.firstStartY, 378, 1200,
                "small contract first start");
        checkPoint(smallContract.firstEndX, smallContract.firstEndY, 432, 1200,
                "small contract first end");
        checkPoint(smallContract.secondStartX, smallContract.secondStartY, 702, 1200,
                "small contract second start");
        checkPoint(smallContract.secondEndX, smallContract.secondEndY, 648, 1200,
                "small contract second end");

        ShizukuGestureRules.PinchPlan normalExpand = ShizukuGestureRules.pinchPlan(
                centerX, centerY, near, 216, "expand", "horizontal");
        check(normalExpand != null, "normal expand plan");
        checkPoint(normalExpand.firstStartX, normalExpand.firstStartY, 432, 1200,
                "normal expand first start");
        checkPoint(normalExpand.firstEndX, normalExpand.firstEndY, 324, 1200,
                "normal expand first end");
        checkPoint(normalExpand.secondStartX, normalExpand.secondStartY, 648, 1200,
                "normal expand second start");
        checkPoint(normalExpand.secondEndX, normalExpand.secondEndY, 756, 1200,
                "normal expand second end");

        ShizukuGestureRules.PinchPlan normalContract = ShizukuGestureRules.pinchPlan(
                centerX, centerY, near, 216, "contract", "horizontal");
        check(normalContract != null, "normal contract plan");
        checkPoint(normalContract.firstStartX, normalContract.firstStartY, 324, 1200,
                "normal contract first start");
        checkPoint(normalContract.firstEndX, normalContract.firstEndY, 432, 1200,
                "normal contract first end");
        checkPoint(normalContract.secondStartX, normalContract.secondStartY, 756, 1200,
                "normal contract second start");
        checkPoint(normalContract.secondEndX, normalContract.secondEndY, 648, 1200,
                "normal contract second end");

        ShizukuGestureRules.PinchPlan vertical = ShizukuGestureRules.pinchPlan(
                centerX, centerY, near, 216, "expand", "vertical");
        check(vertical != null, "vertical plan");
        checkPoint(vertical.firstStartX, vertical.firstStartY, 540, 1092,
                "vertical first start");
        checkPoint(vertical.firstEndX, vertical.firstEndY, 540, 984,
                "vertical first end");
        checkPoint(vertical.secondStartX, vertical.secondStartY, 540, 1308,
                "vertical second start");
        checkPoint(vertical.secondEndX, vertical.secondEndY, 540, 1416,
                "vertical second end");

        check(ShizukuGestureRules.pinchPlan(540, 1200, 108, 162, "in", "horizontal") == null,
                "unknown direction has no plan");
        check(ShizukuGestureRules.pinchPlan(540, 1200, 108, 162, "expand", "diagonal") == null,
                "unknown axis has no plan");
        check(ShizukuGestureRules.pinchPlan(540, 1200, 108, 108, "expand", "horizontal") == null,
                "far must exceed near");
    }

    private static void testPinchSteps() {
        ShizukuGestureRules.PinchPlan plan = ShizukuGestureRules.pinchPlan(
                540, 1200, 108, 162, "expand", "horizontal");
        int[][] steps = ShizukuGestureRules.pinchSteps(plan);
        check(steps != null && steps.length == 15, "15 pinch moves");
        checkStep(steps[0], 428, 1200, 652, 1200, "first interpolated step");
        checkStep(steps[14], 378, 1200, 702, 1200, "last step reaches the far endpoints");
        int previous = steps[0][0];
        for (int[] step : steps) {
            check(step[0] <= previous, "first finger moves monotonically left");
            previous = step[0];
        }

        ShizukuGestureRules.PinchPlan contract = ShizukuGestureRules.pinchPlan(
                540, 1200, 108, 162, "contract", "horizontal");
        int[][] reverse = ShizukuGestureRules.pinchSteps(contract);
        checkStep(reverse[0], 382, 1200, 698, 1200, "contract first step");
        checkStep(reverse[14], 432, 1200, 648, 1200, "contract last step");

        check(!ShizukuGestureRules.pointsWithinDisplay(
                ShizukuGestureRules.pinchPlan(50, 1200, 108, 162, "expand", "horizontal"),
                1080, 2400), "planned points must stay inside the display");
        check(ShizukuGestureRules.pointsWithinDisplay(plan, 1080, 2400),
                "centre plan stays inside the display");
        check(!ShizukuGestureRules.pointWithinDisplay(1080, 0, 1080, 2400),
                "x equal to width is outside");
        check(ShizukuGestureRules.pointWithinDisplay(1079, 2399, 1080, 2400),
                "last pixel is inside");
    }

    private static void testEventCounts() {
        check(ShizukuGestureRules.doubleTapEventCount() == 4, "double tap is four events");
        check(ShizukuGestureRules.pinchMoveCount() == 15, "pinch has 15 moves");
        check(ShizukuGestureRules.pinchEventCount() == 19, "pinch is 19 events");
    }

    private static void testDoubleTapTiming() {
        check(ShizukuGestureRules.validDoubleTapHold(40), "40ms hold accepted");
        check(ShizukuGestureRules.validDoubleTapHold(80), "80ms hold accepted");
        check(!ShizukuGestureRules.validDoubleTapHold(39), "39ms hold rejected");
        check(!ShizukuGestureRules.validDoubleTapHold(81), "81ms hold rejected");

        check(ShizukuGestureRules.validDoubleTapGap(80), "80ms gap accepted");
        check(ShizukuGestureRules.validDoubleTapGap(120), "120ms gap accepted");
        check(!ShizukuGestureRules.validDoubleTapGap(79), "79ms gap rejected");
        check(!ShizukuGestureRules.validDoubleTapGap(121), "121ms gap rejected");

        check(ShizukuGestureRules.validDoubleTapSpan(0), "zero span accepted");
        check(ShizukuGestureRules.validDoubleTapSpan(280), "280ms span accepted");
        check(!ShizukuGestureRules.validDoubleTapSpan(281), "281ms span rejected");

        check(ShizukuGestureRules.secondDownWithinTimeout(1000, 1299, 300),
                "second DOWN before the device timeout");
        check(!ShizukuGestureRules.secondDownWithinTimeout(1000, 1300, 300),
                "second DOWN at the device timeout is rejected");
        check(!ShizukuGestureRules.secondDownWithinTimeout(1000, 999, 300),
                "second DOWN before the first is rejected");
        check(!ShizukuGestureRules.secondDownWithinTimeout(1000, 1100, 0),
                "invalid device timeout is rejected");
    }

    private static void testPinchTiming() {
        check(ShizukuGestureRules.validPinchPointerDownDelay(0), "0ms second finger accepted");
        check(ShizukuGestureRules.validPinchPointerDownDelay(40), "40ms second finger accepted");
        check(!ShizukuGestureRules.validPinchPointerDownDelay(41),
                "41ms second finger rejected");
        check(ShizukuGestureRules.validPinchMoveLateness(0), "on-time move accepted");
        check(ShizukuGestureRules.validPinchMoveLateness(20), "20ms late move accepted");
        check(!ShizukuGestureRules.validPinchMoveLateness(21), "21ms late move rejected");
        check(ShizukuGestureRules.validPinchLiftSpan(0), "zero lift span accepted");
        check(ShizukuGestureRules.validPinchLiftSpan(360), "360ms lift span accepted");
        check(!ShizukuGestureRules.validPinchLiftSpan(361), "361ms lift span rejected");
    }

    private static void testRejections() {
        check(ShizukuGestureRules.validateGesture(
                "double_tap", 540, 1200, null, null, null, null) == null,
                "valid double tap");
        check(ShizukuGestureRules.validateGesture(
                "double_tap", -1, 1200, null, null, null, null) != null,
                "negative tap x rejected");
        check(ShizukuGestureRules.validateGesture(
                "double_tap", 540, 1200, "expand", null, null, null) != null,
                "double tap cannot carry a direction");
        check(ShizukuGestureRules.validateGesture(
                "pinch", 540, 1200, "expand", "horizontal", 108, 162) == null,
                "valid pinch");
        check(ShizukuGestureRules.validateGesture(
                "pinch", 540, 1200, "expand", "horizontal", 0, 162) != null,
                "zero near rejected");
        check(ShizukuGestureRules.validateGesture(
                "pinch", 540, 1200, "expand", "horizontal", 2001, 2002) != null,
                "near above 2000 rejected");
        check(ShizukuGestureRules.validateGesture(
                "pinch", 540, 1200, "expand", "horizontal", 108, 108) != null,
                "far must exceed near");
        check(ShizukuGestureRules.validateGesture(
                "pinch", 540, 1200, "in", "horizontal", 108, 162) != null,
                "unknown direction rejected");
        check(ShizukuGestureRules.validateGesture(
                "pinch", 540, 1200, "expand", "diagonal", 108, 162) != null,
                "unknown axis rejected");
        check(ShizukuGestureRules.validateGesture(
                "swipe", 540, 1200, null, null, null, null) != null,
                "unknown kind rejected");

        check(ShizukuGestureRules.validDisplaySelection("primary", 0),
                "primary display id 0");
        check(!ShizukuGestureRules.validDisplaySelection("primary", 1),
                "primary display id 1 rejected");
        check(ShizukuGestureRules.validDisplaySelection("virtual", 5),
                "positive virtual display accepted");
        check(!ShizukuGestureRules.validDisplaySelection("virtual", 0),
                "virtual display id 0 rejected");
        check(!ShizukuGestureRules.validDisplaySelection("secondary", 1),
                "unknown mode rejected");

        check(ShizukuGestureRules.validGeneration("12345678-1234-4321-8765-1234567890ab"),
                "uuid generation accepted");
        check(!ShizukuGestureRules.validGeneration(null), "null generation rejected");
        check(!ShizukuGestureRules.validGeneration(""), "empty generation rejected");
        check(!ShizukuGestureRules.validGeneration(repeat('a', 65)),
                "65-character generation rejected");
        check(!ShizukuGestureRules.validGeneration("line\nbreak"), "newline generation rejected");
        check(ShizukuGestureRules.isUuid("12345678-1234-4321-8765-1234567890ab"),
                "canonical uuid accepted");
        check(!ShizukuGestureRules.isUuid("not-a-uuid"), "non-uuid rejected");
    }

    private static String repeat(char value, int count) {
        StringBuilder out = new StringBuilder(count);
        for (int i = 0; i < count; i++) {
            out.append(value);
        }
        return out.toString();
    }

    private static void checkPoint(int x, int y, int expectedX, int expectedY, String message) {
        check(x == expectedX && y == expectedY,
                message + " (was " + x + "," + y + ")");
    }

    private static void checkStep(int[] step, int firstX, int firstY, int secondX, int secondY,
            String message) {
        check(step != null && step.length == 4 && step[0] == firstX && step[1] == firstY
                && step[2] == secondX && step[3] == secondY, message);
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}