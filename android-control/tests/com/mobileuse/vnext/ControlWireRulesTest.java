package com.mobileuse.vnext;

import java.math.BigDecimal;
import java.util.Objects;

/** 工作投影按类型解包，并按内容与存在位比较。 */
public final class ControlWireRulesTest {
    public static void main(String[] args) {
        rawTypesAndBoundsAreStrict();
        statusUsesAClosedSet();
        identityRetainsEveryWorkFieldAndItsPresence();
        System.out.println("ControlWireRulesTest passed");
    }

    private static void rawTypesAndBoundsAreStrict() {
        equal(null, ControlWireRules.textOrNull(null, "target"));
        equal("", ControlWireRules.textOrNull("", "target"));
        equal("首页", ControlWireRules.textOrNull("首页", "target"));
        rejects(() -> ControlWireRules.textOrNull(42, "target"));
        rejects(() -> ControlWireRules.textOrNull(true, "target"));
        rejects(() -> ControlWireRules.textOrNull(new StringBuilder("target"), "target"));

        equal(null, ControlWireRules.boolOrNull(null, "auto_submit"));
        equal(false, ControlWireRules.boolOrNull(false, "auto_submit"));
        equal(true, ControlWireRules.boolOrNull(true, "with_image"));
        rejects(() -> ControlWireRules.boolOrNull("true", "auto_submit"));
        rejects(() -> ControlWireRules.boolOrNull(0, "auto_submit"));

        equal(null, ControlWireRules.nonNegativeIntOrNull(null, "text_len", 1_000_000));
        equal(0, ControlWireRules.nonNegativeIntOrNull(0, "text_len", 1_000_000));
        equal(1_000_000, ControlWireRules.nonNegativeIntOrNull(1_000_000L, "command_len", 1_000_000));
        equal(1, ControlWireRules.positiveIntOrNull((byte) 1, "timeout_sec", 86_400));
        equal(86_400, ControlWireRules.positiveIntOrNull(86_400, "timeout_sec", 86_400));
        equal(10_000, ControlWireRules.positiveIntOrNull((short) 10_000, "count", 10_000));
        equal(null, ControlWireRules.positiveIntOrNull(null, "count", 10_000));
        equal(Integer.MIN_VALUE, ControlWireRules.intOrNull((long) Integer.MIN_VALUE, "exit_code"));
        equal(Integer.MAX_VALUE, ControlWireRules.intOrNull(Integer.MAX_VALUE, "exit_code"));
        equal(0, ControlWireRules.intOrNull(0, "exit_code"));
        equal(null, ControlWireRules.intOrNull(null, "exit_code"));
        for (Object invalid : new Object[] {"6", 6.0, 6.0f, 6.25, Double.NaN,
                Double.POSITIVE_INFINITY, new BigDecimal("6.0"), true, Long.MAX_VALUE,
                (long) Integer.MIN_VALUE - 1}) {
            rejects(() -> ControlWireRules.intOrNull(invalid, "exit_code"));
            rejects(() -> ControlWireRules.nonNegativeIntOrNull(invalid, "text_len", 1_000_000));
            rejects(() -> ControlWireRules.positiveIntOrNull(invalid, "timeout_sec", 86_400));
        }
        rejects(() -> ControlWireRules.nonNegativeIntOrNull(-1, "text_len", 1_000_000));
        rejects(() -> ControlWireRules.nonNegativeIntOrNull(1_000_001, "command_len", 1_000_000));
        rejects(() -> ControlWireRules.positiveIntOrNull(0, "timeout_sec", 86_400));
        rejects(() -> ControlWireRules.positiveIntOrNull(-1L, "timeout_sec", 86_400));
        rejects(() -> ControlWireRules.positiveIntOrNull(86_401, "timeout_sec", 86_400));
        rejects(() -> ControlWireRules.positiveIntOrNull(10_001, "count", 10_000));
    }

    private static void statusUsesAClosedSet() {
        for (String status : new String[] {"succeeded", "partial", "uncertain", "cancelled", "failed"}) {
            equal(status, ControlWireRules.requireStatus(status));
        }
        for (Object invalid : new Object[] {null, "", "SUCCEEDED", "failed ", "running", 0, true}) {
            rejects(() -> ControlWireRules.requireStatus(invalid));
        }
    }

    private static void identityRetainsEveryWorkFieldAndItsPresence() {
        String[] fields = {"operationId", "kind", "appKind", "phase", "action", "target", "targetRole",
                "direction", "amount", "key", "textLen", "autoSubmit", "submitTarget", "commandLen",
                "timeoutSec", "count", "withImage", "status", "detail", "exitCode", "finishedAt"};
        Object[] baseline = {"P1", "act", "open", "admitted", "text", "标题", "button", "up", "step",
                "BACK", 0, false, "提交", 0, 963, 1234, false, "succeeded", "effect_observed", 0,
                "2026-12-04T03:10:02Z"};
        Object[] different = {"P2", "shell", "claim", "act.capture", "tap", "消息", "input", "down",
                "page", "HOME", 1, true, "搜索", 12, 30, 4, true, "failed", "effect_unknown", -1,
                "2026-12-04T03:10:03Z"};
        String work = workIdentity(baseline);
        String last = lastWorkIdentity(baseline);
        Object[] equalValues = baseline.clone();
        equalValues[0] = new String("P1");
        equalValues[14] = Integer.valueOf("963");
        equalValues[17] = new String("succeeded");
        equal(work, workIdentity(equalValues));
        equal(last, lastWorkIdentity(equalValues));
        for (int i = 0; i < fields.length; i++) {
            Object[] changed = baseline.clone();
            changed[i] = different[i];
            checkChanged(fields[i], work, last, changed, i < 17);
            changed[i] = null;
            checkChanged(fields[i] + " presence", work, last, changed, i < 17);
        }
        different("delimiter", ControlWireRules.identity("a|b", "c"), ControlWireRules.identity("a", "b|c"));
        different("length marker", ControlWireRules.identity("1:a-:"), ControlWireRules.identity("a", null));
        different("null string", ControlWireRules.identity((String) null), ControlWireRules.identity("null"));
        different("empty string", ControlWireRules.identity((String) null), ControlWireRules.identity(""));
        different("field count", ControlWireRules.identity(), ControlWireRules.identity((String) null));
    }

    private static void checkChanged(String field, String work, String last, Object[] changed, boolean isWorkField) {
        if (isWorkField) {
            different(field, work, workIdentity(changed));
        } else {
            equal(work, workIdentity(changed));
        }
        different(field, last, lastWorkIdentity(changed));
    }

    private static String workIdentity(Object[] fields) {
        return ControlWireRules.workIdentity((String) fields[0], (String) fields[1], (String) fields[2],
                (String) fields[3], (String) fields[4], (String) fields[5], (String) fields[6],
                (String) fields[7], (String) fields[8], (String) fields[9], (Integer) fields[10],
                (Boolean) fields[11], (String) fields[12], (Integer) fields[13], (Integer) fields[14],
                (Integer) fields[15], (Boolean) fields[16]);
    }

    private static String lastWorkIdentity(Object[] fields) {
        return ControlWireRules.lastWorkIdentity(workIdentity(fields), (String) fields[17],
                (String) fields[18], (Integer) fields[19], (String) fields[20]);
    }

    private static void rejects(Runnable action) {
        try {
            action.run();
        } catch (IllegalArgumentException expected) {
            return;
        }
        throw new AssertionError("Invalid wire value was accepted");
    }

    private static void different(String field, String before, String after) {
        if (before.equals(after)) throw new AssertionError("Identity failed to detect " + field);
    }

    private static void equal(Object expected, Object actual) {
        if (!Objects.equals(expected, actual)) {
            throw new AssertionError("Expected " + expected + " but got " + actual);
        }
    }
}
