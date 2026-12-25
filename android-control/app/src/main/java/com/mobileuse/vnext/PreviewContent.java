package com.mobileuse.vnext;

import java.util.Map;
import java.util.UUID;

/** Strict, display-scoped private sync projection. Never part of ControlState. */
final class PreviewContent {
    final int displayId;
    final String generation;
    final long seq;
    final String state;
    final long sampledAtMs;
    final long emptyAtMs;

    private PreviewContent(Map<String, Object> fields) {
        long id = integer(fields.get("display_id"));
        Object epoch = fields.get("display_generation");
        Object kind = fields.get("state");
        seq = integer(fields.get("seq"));
        sampledAtMs = integer(fields.get("sampled_at_ms"));
        emptyAtMs = integer(fields.get("empty_at_ms"));
        if (fields.size() != 6 || id <= 0 || id > Integer.MAX_VALUE || seq <= 0
                || !(epoch instanceof String) || ((String) epoch).length() != 36
                || !UUID.fromString((String) epoch).toString().equalsIgnoreCase((String) epoch)
                || !("unknown".equals(kind) || "present".equals(kind) || "empty".equals(kind))
                || (sampledAtMs == 0 && !"unknown".equals(kind))
                || ("empty".equals(kind) && emptyAtMs < sampledAtMs)) {
            throw new IllegalArgumentException("invalid preview_content");
        }
        displayId = (int) id;
        generation = (String) epoch;
        state = (String) kind;
    }

    static PreviewContent parse(Map<String, Object> fields) {
        return new PreviewContent(fields);
    }

    private static long integer(Object value) {
        if (value instanceof Long || value instanceof Integer) {
            long result = ((Number) value).longValue();
            if (result >= 0) return result;
        }
        throw new IllegalArgumentException("invalid preview_content integer");
    }

    boolean follows(PreviewContent old) {
        return old == null || (seq > old.seq && emptyAtMs >= old.emptyAtMs)
                || (seq == old.seq && state.equals(old.state)
                        && sampledAtMs == old.sampledAtMs && emptyAtMs == old.emptyAtMs);
    }
}
