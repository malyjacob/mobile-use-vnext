package com.mobileuse.vnext;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Pure JVM tests for {@link PreviewHudWireRules}: strict whitelist keys, explicit null rejection,
 * integral number checks, closed sets, UUID, bounds, pairs, key redaction grammar, and mutual
 * exclusion rules.
 */
public final class PreviewHudWireRulesTest {
    private static final String GEN = "12345678-1234-4234-8234-123456789abc";

    public static void main(String[] args) {
        testEmptyAndValidAllKinds();
        testMaxEventsLimit();
        testUnknownKeyAndExplicitNull();
        testIntegralNumberAndTypeChecks();
        testUuidScreenRotationDurationBounds();
        testCoordinateAndRectBounds();
        testPairAndKindRules();
        testKeyRedactionGrammar();
        testExclusivityRules();
        System.out.println("PreviewHudWireRulesTest passed");
    }

    private static void testEmptyAndValidAllKinds() {
        check(PreviewHudWireRules.parseEvents(Collections.emptyList()).isEmpty(), "empty list ok");

        Map<String, Object> tap = baseEvent(1, 1, "tap", "aim");
        tap.put("point", Arrays.asList(0, 0));
        tap.put("target_rect", Arrays.asList(0, 0, 1080, 2400));
        PreviewHudWireRules.PreviewHudEvent parsedTap =
                PreviewHudWireRules.parseEvents(Collections.singletonList(tap)).get(0);
        check(parsedTap.id == 1L && parsedTap.seq == 1L, "id/seq parsed");
        check(parsedTap.point.x == 0 && parsedTap.point.y == 0, "point parsed");
        check(parsedTap.targetRect.area() == 1080L * 2400L, "rect area");
        check(!parsedTap.isKey() && !parsedTap.isTerminal(), "tap aim flags");

        Map<String, Object> longPress = baseEvent(2, 1, "long_press", "active");
        longPress.put("point", Arrays.asList(1079, 2399));
        longPress.put("duration_ms", 700);
        check(PreviewHudWireRules.parseEvent(longPress).durationMs == 700, "long_press valid");

        Map<String, Object> doubleTap = baseEvent(3, 1, "double_tap", "succeeded");
        doubleTap.put("point", Arrays.asList(540, 1200));
        check(PreviewHudWireRules.parseEvent(doubleTap).isTerminal(), "succeeded is terminal");

        Map<String, Object> swipe = baseEvent(4, 1, "swipe", "active");
        swipe.put("from", Arrays.asList(200, 1600));
        swipe.put("to", Arrays.asList(200, 400));
        swipe.put("duration_ms", 300);
        check(PreviewHudWireRules.parseEvent(swipe).to.y == 400, "swipe valid");

        Map<String, Object> scroll = baseEvent(5, 1, "scroll", "partial");
        scroll.put("from", Arrays.asList(500, 1500));
        scroll.put("to", Arrays.asList(500, 600));
        scroll.put("target_rect", Arrays.asList(0, 200, 1080, 2200));
        check(PreviewHudWireRules.parseEvent(scroll).isTerminal(), "partial terminal");

        Map<String, Object> pinch = baseEvent(6, 1, "pinch", "active");
        pinch.put("point", Arrays.asList(540, 1200));
        pinch.put("from", Arrays.asList(440, 1200));
        pinch.put("to", Arrays.asList(240, 1200));
        pinch.put("from2", Arrays.asList(640, 1200));
        pinch.put("to2", Arrays.asList(840, 1200));
        pinch.put("duration_ms", 450);
        check(PreviewHudWireRules.parseEvent(pinch).from2.x == 640, "pinch valid");

        Map<String, Object> text = baseEvent(7, 1, "text", "uncertain");
        text.put("target_rect", Arrays.asList(100, 300, 980, 450));
        check(PreviewHudWireRules.parseEvent(text).point == null, "fast-track text without point");

        Map<String, Object> key = baseEvent(8, 1, "key", "failed");
        key.put("key", "CTRL+ALT+DELETE".replace("DELETE", "DEL"));
        PreviewHudWireRules.PreviewHudEvent parsedKey = PreviewHudWireRules.parseEvent(key);
        check(parsedKey.isKey() && "CTRL+ALT+DEL".equals(parsedKey.key), "key valid");

        // All 6 stages accepted.
        for (String stage : new String[] { "aim", "active", "succeeded", "failed", "uncertain", "partial" }) {
            Map<String, Object> ev = baseEvent(9, 1, "tap", stage);
            ev.put("point", Arrays.asList(10, 20));
            check(stage.equals(PreviewHudWireRules.parseEvent(ev).stage), "stage " + stage);
        }
    }

    private static void testMaxEventsLimit() {
        List<Map<String, Object>> eight = new ArrayList<>();
        for (int i = 1; i <= 8; i++) {
            Map<String, Object> ev = baseEvent(i, 1, "tap", "aim");
            ev.put("point", Arrays.asList(10, 20));
            eight.add(ev);
        }
        check(PreviewHudWireRules.parseEvents(eight).size() == 8, "8 events allowed");

        List<Map<String, Object>> nine = new ArrayList<>(eight);
        Map<String, Object> extra = baseEvent(9, 1, "tap", "aim");
        extra.put("point", Arrays.asList(10, 20));
        nine.add(extra);
        expectReject(() -> PreviewHudWireRules.parseEvents(nine), "9 events rejected");
        expectReject(() -> PreviewHudWireRules.parseEvents(null), "null list rejected");
    }

    private static void testUnknownKeyAndExplicitNull() {
        Map<String, Object> unknown = baseEvent(1, 1, "tap", "aim");
        unknown.put("point", Arrays.asList(10, 20));
        unknown.put("label", "secret");
        expectReject(() -> PreviewHudWireRules.parseEvent(unknown), "unknown key rejected");

        Map<String, Object> withNull = baseEvent(1, 1, "tap", "aim");
        withNull.put("point", Arrays.asList(10, 20));
        withNull.put("duration_ms", null);
        expectReject(() -> PreviewHudWireRules.parseEvent(withNull), "java null value rejected");

        Map<String, Object> withSentinel = baseEvent(1, 1, "tap", "aim");
        withSentinel.put("point", Arrays.asList(10, 20));
        withSentinel.put("duration_ms", PreviewHudWireRules.NULL_SENTINEL);
        expectReject(() -> PreviewHudWireRules.parseEvent(withSentinel), "NULL_SENTINEL rejected");
    }

    private static void testIntegralNumberAndTypeChecks() {
        Map<String, Object> floatId = baseEvent(1, 1, "tap", "aim");
        floatId.put("id", 1.0);
        floatId.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(floatId), "double id rejected");

        Map<String, Object> strSeq = baseEvent(1, 1, "tap", "aim");
        strSeq.put("seq", "1");
        strSeq.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(strSeq), "string seq rejected");

        Map<String, Object> floatCoord = baseEvent(1, 1, "tap", "aim");
        floatCoord.put("point", Arrays.asList(10.5, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(floatCoord), "double coord rejected");

        Map<String, Object> boolDur = baseEvent(1, 1, "tap", "aim");
        boolDur.put("point", Arrays.asList(10, 20));
        boolDur.put("duration_ms", Boolean.TRUE);
        expectReject(() -> PreviewHudWireRules.parseEvent(boolDur), "boolean duration rejected");

        Map<String, Object> longId = baseEvent(1, 1, "tap", "aim");
        longId.put("id", 900719925474099L);
        longId.put("point", Arrays.asList(10, 20));
        check(PreviewHudWireRules.parseEvent(longId).id == 900719925474099L, "long id allowed");
    }

    private static void testUuidScreenRotationDurationBounds() {
        Map<String, Object> badUuid = baseEvent(1, 1, "tap", "aim");
        badUuid.put("display_generation", "1-1-1-1-1");
        badUuid.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(badUuid), "short non-canonical UUID rejected");

        Map<String, Object> upperUuid = baseEvent(1, 1, "tap", "aim");
        upperUuid.put("display_generation", GEN.toUpperCase(java.util.Locale.ROOT));
        upperUuid.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(upperUuid), "uppercase UUID rejected");

        Map<String, Object> zeroId = baseEvent(0, 1, "tap", "aim");
        zeroId.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(zeroId), "id=0 rejected");

        Map<String, Object> zeroSeq = baseEvent(1, 0, "tap", "aim");
        zeroSeq.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(zeroSeq), "seq=0 rejected");

        Map<String, Object> badOp = baseEvent(1, 1, "tap", "aim");
        badOp.put("operation_id", "   ");
        badOp.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(badOp), "blank operation_id rejected");

        Map<String, Object> longOp = baseEvent(1, 1, "tap", "aim");
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < 65; i++) sb.append('a');
        longOp.put("operation_id", sb.toString());
        longOp.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(longOp), "operation_id > 64 rejected");

        Map<String, Object> badW = baseEvent(1, 1, "tap", "aim");
        badW.put("screen_width", 16385);
        badW.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(badW), "screen_width > 16384 rejected");

        Map<String, Object> badRot = baseEvent(1, 1, "tap", "aim");
        badRot.put("rotation", 4);
        badRot.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(badRot), "rotation=4 rejected");

        Map<String, Object> shortDur = baseEvent(1, 1, "swipe", "active");
        shortDur.put("from", Arrays.asList(0, 0));
        shortDur.put("to", Arrays.asList(10, 10));
        shortDur.put("duration_ms", 49);
        expectReject(() -> PreviewHudWireRules.parseEvent(shortDur), "duration_ms < 50 rejected");

        Map<String, Object> longDur = baseEvent(1, 1, "swipe", "active");
        longDur.put("from", Arrays.asList(0, 0));
        longDur.put("to", Arrays.asList(10, 10));
        longDur.put("duration_ms", 2001);
        expectReject(() -> PreviewHudWireRules.parseEvent(longDur), "duration_ms > 2000 rejected");

        Map<String, Object> badKind = baseEvent(1, 1, "drag", "aim");
        badKind.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(badKind), "unknown kind rejected");

        Map<String, Object> badStage = baseEvent(1, 1, "tap", "cancelled");
        badStage.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(badStage), "unknown stage rejected");
    }

    private static void testCoordinateAndRectBounds() {
        Map<String, Object> oobX = baseEvent(1, 1, "tap", "aim");
        oobX.put("point", Arrays.asList(1080, 10));
        expectReject(() -> PreviewHudWireRules.parseEvent(oobX), "point x == w rejected");

        Map<String, Object> negY = baseEvent(1, 1, "tap", "aim");
        negY.put("point", Arrays.asList(10, -1));
        expectReject(() -> PreviewHudWireRules.parseEvent(negY), "point y < 0 rejected");

        Map<String, Object> emptyRect = baseEvent(1, 1, "tap", "aim");
        emptyRect.put("target_rect", Arrays.asList(10, 20, 10, 40));
        expectReject(() -> PreviewHudWireRules.parseEvent(emptyRect), "empty rect rejected");

        Map<String, Object> oobRect = baseEvent(1, 1, "tap", "aim");
        oobRect.put("target_rect", Arrays.asList(10, 20, 1081, 40));
        expectReject(() -> PreviewHudWireRules.parseEvent(oobRect), "oob rect rejected");
    }

    private static void testPairAndKindRules() {
        Map<String, Object> halfSwipe = baseEvent(1, 1, "swipe", "active");
        halfSwipe.put("from", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(halfSwipe), "lone from rejected");

        Map<String, Object> tapWithFrom = baseEvent(1, 1, "tap", "aim");
        tapWithFrom.put("from", Arrays.asList(10, 20));
        tapWithFrom.put("to", Arrays.asList(30, 40));
        expectReject(() -> PreviewHudWireRules.parseEvent(tapWithFrom), "tap with from/to rejected");

        Map<String, Object> swipeWithFrom2 = baseEvent(1, 1, "swipe", "active");
        swipeWithFrom2.put("from", Arrays.asList(10, 20));
        swipeWithFrom2.put("to", Arrays.asList(30, 40));
        swipeWithFrom2.put("from2", Arrays.asList(50, 60));
        swipeWithFrom2.put("to2", Arrays.asList(70, 80));
        expectReject(() -> PreviewHudWireRules.parseEvent(swipeWithFrom2), "swipe with from2/to2 rejected");

        Map<String, Object> pinchOnlyFrom2 = baseEvent(1, 1, "pinch", "active");
        pinchOnlyFrom2.put("from2", Arrays.asList(50, 60));
        pinchOnlyFrom2.put("to2", Arrays.asList(70, 80));
        expectReject(() -> PreviewHudWireRules.parseEvent(pinchOnlyFrom2), "pinch from2 without from rejected");

        Map<String, Object> pinchHalf2 = baseEvent(1, 1, "pinch", "active");
        pinchHalf2.put("from", Arrays.asList(10, 20));
        pinchHalf2.put("to", Arrays.asList(30, 40));
        pinchHalf2.put("from2", Arrays.asList(50, 60));
        expectReject(() -> PreviewHudWireRules.parseEvent(pinchHalf2), "pinch lone from2 rejected");
    }

    private static void testKeyRedactionGrammar() {
        String[] valid = {
            "CHAR", "DIGIT", "BACK", "ENTER", "HOME", "APP_SWITCH", "DPAD_LEFT",
            "SPACE", "PASTE", "CTRL+C", "CTRL+A", "CTRL+SHIFT+Z", "CTRL+ALT+SHIFT+META+ENTER",
            "SHIFT+ENTER", "ALT+TAB", "META+0"
        };
        for (String key : valid) {
            check(PreviewHudWireRules.isValidRedactedKey(key), "valid key: " + key);
        }

        String[] invalid = {
            "", null, "A", "Z", "0", "9", "PASSWORD", "SHIFT+A", "SHIFT+9",
            "SHIFT+CHAR", "CTRL+CHAR", "CTRL+DIGIT", "CTRL+HOME", "ALT+APP_SWITCH",
            "ALT+CTRL+C", "CTRL+CTRL+C", "CTRL++C", "+CTRL", "CTRL+",
            "SUPER+C", "VOLUME_UP", "CTRL+ALT+SHIFT+META+ESCAPE_TOO_LONG_KEY"
        };
        for (String key : invalid) {
            check(!PreviewHudWireRules.isValidRedactedKey(key), "invalid key rejected: " + key);
        }
    }

    private static void testExclusivityRules() {
        Map<String, Object> keyWithPoint = baseEvent(1, 1, "key", "active");
        keyWithPoint.put("key", "BACK");
        keyWithPoint.put("point", Arrays.asList(10, 20));
        expectReject(() -> PreviewHudWireRules.parseEvent(keyWithPoint), "key with point rejected");

        Map<String, Object> keyWithDur = baseEvent(1, 1, "key", "active");
        keyWithDur.put("key", "BACK");
        keyWithDur.put("duration_ms", 100);
        expectReject(() -> PreviewHudWireRules.parseEvent(keyWithDur), "key with duration rejected");

        Map<String, Object> keyMissing = baseEvent(1, 1, "key", "active");
        expectReject(() -> PreviewHudWireRules.parseEvent(keyMissing), "key missing rejected");

        Map<String, Object> tapWithKey = baseEvent(1, 1, "tap", "aim");
        tapWithKey.put("point", Arrays.asList(10, 20));
        tapWithKey.put("key", "BACK");
        expectReject(() -> PreviewHudWireRules.parseEvent(tapWithKey), "tap with key rejected");

        Map<String, Object> tapNoGeom = baseEvent(1, 1, "tap", "aim");
        expectReject(() -> PreviewHudWireRules.parseEvent(tapNoGeom), "tap without geometry rejected");
    }

    private static Map<String, Object> baseEvent(long id, long seq, String kind, String stage) {
        Map<String, Object> map = new LinkedHashMap<>();
        map.put("id", id);
        map.put("seq", seq);
        map.put("operation_id", "op-1");
        map.put("display_generation", GEN);
        map.put("screen_width", 1080);
        map.put("screen_height", 2400);
        map.put("rotation", 0);
        map.put("kind", kind);
        map.put("stage", stage);
        return map;
    }

    private static void expectReject(Runnable action, String message) {
        try {
            action.run();
        } catch (IllegalArgumentException expected) {
            return;
        }
        throw new AssertionError("expected rejection: " + message);
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
