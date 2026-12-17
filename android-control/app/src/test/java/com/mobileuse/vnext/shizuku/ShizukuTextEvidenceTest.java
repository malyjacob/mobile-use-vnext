package com.mobileuse.vnext.shizuku;

import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.Map;

public final class ShizukuTextEvidenceTest {
    private static final String TEXT = " 前缀😀 ";

    public static void main(String[] args) {
        ShizukuTextEvidence e = watch();
        selection(e, 9, TEXT, 1, 1);
        check(e.seq == 0, "before write");
        selection(e, 12, TEXT.trim(), 2, 2);
        check(e.conflict && "mismatch".equals(snapshot(e).get("event")), "no trim");
        selection(e, 14, TEXT, 1, 3);
        check(!e.conflict && snapshot(e).get("position").equals(-1), "new exact range");
        selection(e, 13, "old", 0, 0);
        check("exact".equals(snapshot(e).get("event")), "late event");
        e.record(15, 20, false, false, Collections.singletonList(TEXT), 0, 0);
        check("changed".equals(snapshot(e).get("event")), "text change cannot prove exact");
        e.record(16, 20, true, false, Arrays.asList(TEXT, TEXT), 0, 0);
        check("empty".equals(snapshot(e).get("event")), "ambiguous text");
        e.record(17, 20, true, false, Collections.emptyList(), 0, 0);
        check("empty".equals(snapshot(e).get("event")), "empty list");
        selection(e, 18, TEXT, 2, 2);
        e.record(18, 20, false, true, Collections.emptyList(), 0, 0);
        check("changed".equals(snapshot(e).get("event")), "unordered conflicting event");
        check(!e.select(true, 3, 0, 21), "no prior read");
        e.lastRead = 4;
        check(!e.select(true, 3, 0, 21), "drift since get");
        check(!e.select(true, 4, 1, 21), "only move to zero");
        int before = e.seq;
        check(e.select(true, 4, 0, 21), "move");
        selection(e, 20, TEXT, 0, 0);
        check(before == e.seq && "none".equals(snapshot(e).get("event"))
                && snapshot(e).get("age").equals(-1L), "move resets time only");
        check(!e.select(true, 4, 0, 22), "single move");
        selection(e, 23, TEXT, 0, 0);
        check(!e.select(false, 1, 4, 24), "restore from drift");
        check(!e.select(false, 0, 5, 24), "wrong restore");
        check(e.select(false, 0, 4, 24), "restore");
        check(!e.select(false, 0, 4, 24), "single restore");
        selection(e, 25, TEXT, 4, 4);
        check(!e.conflict && snapshot(e).get("position").equals(4), "expected return");
        Map<String, Object> sample = new HashMap<>();
        e.append(sample, before, 30);
        check(Boolean.FALSE.equals(sample.get("stable")) && sample.get("age").equals(5L),
                "read spans events");
        e.record(26, 30, false, true, Collections.emptyList(), 0, 0);
        selection(e, 27, TEXT, 4, 4);
        check(e.conflict, "sticky content change");

        e = watch();
        e.lastRead = 4;
        check(e.select(true, 4, 0, 20), "move again on fresh watch");
        selection(e, 21, "wrong", 0, 0);
        selection(e, 22, TEXT, 0, 0);
        check(e.conflict && e.select(false, 0, 4, 23), "sticky mismatch permits recovery");
        e.lose(24);
        check(!e.listening && "lost".equals(snapshot(e).get("event")), "failed refresh");

        e = watch();
        e.record(17, 20, false, true, Collections.emptyList(), 0, 0);
        selection(e, 16, "different", 0, 0);
        check(e.conflict && "changed".equals(snapshot(e).get("event")),
                "content notification cannot erase latest text mismatch");
        selection(e, 18, TEXT, 4, 4);
        check(!e.conflict, "new text resolves ordinary mismatch");

        e = watch();
        for (int i = 0; i < 64; i++) selection(e, 11 + i, TEXT, 4, 4);
        check(e.listening && e.seq == 64, "event limit inclusive");
        selection(e, 75, TEXT, 4, 4);
        selection(e, 76, TEXT, 4, 4);
        check(!e.listening && e.seq == 65 && "lost".equals(snapshot(e).get("event")),
                "overflow closes evidence");
    }

    private static ShizukuTextEvidence watch() {
        ShizukuTextEvidence e = new ShizukuTextEvidence(TEXT, true, 10);
        e.accepted = true;
        return e;
    }

    private static void selection(ShizukuTextEvidence e, int time, String value, int from, int to) {
        e.record(time, time, true, false, Collections.singletonList(value), from, to);
    }

    private static Map<String, Object> snapshot(ShizukuTextEvidence e) {
        Map<String, Object> result = new HashMap<>();
        e.append(result, e.seq, 100);
        return result;
    }

    private static void check(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }
}
