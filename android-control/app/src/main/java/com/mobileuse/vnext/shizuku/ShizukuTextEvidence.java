package com.mobileuse.vnext.shizuku;

import java.util.List;
import java.util.Map;

/** One write. All accesses are serialized by the source registry. Times are device uptime. */
final class ShizukuTextEvidence {
    final String expected;
    boolean listening, conflict, active, restoring, accepted;
    int lastRead = -1;
    int seq, origin = -1, destination = -1;
    private long since, latest = -1, lastText = -1;
    private String event = "none";
    private int position = -1;

    ShizukuTextEvidence(String expected, boolean listening, long since) {
        this.expected = expected;
        this.listening = listening;
        this.since = since;
    }

    boolean select(boolean move, int cursor, int target, long now) {
        if (!accepted || expected.isEmpty() || cursor < 0 || target < 0 || cursor == target) {
            return false;
        }
        if (move) {
            if (active || !listening || conflict || cursor != lastRead || target != 0) {
                return false;
            }
            active = true;
            origin = cursor;
            destination = target;
            since = now;
            latest = -1;
            event = "none";
            position = -1;
        } else {
            if (!active || restoring || cursor != destination || target != origin) return false;
            restoring = true;
        }
        return true;
    }

    void lose(long now) {
        if (!listening) return;
        listening = false;
        if (active) conflict = true;
        seq++;
        latest = now;
        event = "lost";
        position = -1;
    }

    void record(long time, long now, boolean selection, boolean content,
            List<CharSequence> values, int from, int to) {
        if (!listening || time < since) return;
        if (seq >= 64 || time > now) {
            lose(now);
            return;
        }
        seq++;
        boolean single = !content && values.size() == 1 && values.get(0) != null;
        boolean matches = single && expected.contentEquals(values.get(0));
        int cursor = selection && from >= 0 && from == to ? from : -1;
        String kind = content ? "changed" : !single ? "empty" : !matches ? "mismatch"
                : selection ? "exact" : "changed";
        if (active && (!"exact".equals(kind)
                || (cursor != destination && !(restoring && cursor == origin)))) conflict = true;
        // A newer content notification invalidates event proof but says
        // nothing about the last actual text, even with reordered delivery.
        if (!active && single && time >= lastText) {
            if (!matches) conflict = true;
            else if (time > lastText && time > since) conflict = false;
            lastText = time;
        }
        if (time < latest) return;
        // Millisecond timestamps cannot order conflicting facts at the same instant.
        if (time == since || (time == latest && (!kind.equals(event) || cursor != position))) {
            kind = "changed";
            cursor = -1;
            if (active) conflict = true;
        }
        latest = time;
        event = kind;
        position = cursor;
    }

    void append(Map<String, Object> result, int before, long now) {
        result.put("listening", listening);
        result.put("stable", before == seq);
        result.put("seq", seq);
        result.put("event", event);
        result.put("position", position);
        result.put("conflict", conflict);
        result.put("age", latest < 0 ? -1L : Math.max(0L, now - latest));
    }
}
