package com.mobileuse.vnext.shizuku;

import java.io.IOException;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.function.BooleanSupplier;
import java.util.function.Supplier;

/** Strict positional extension outside the pinned AutomatorService interface. */
final class ShizukuSourceRequest {
    private static final String TEXT_BEFORE = "textBeforeWhenShowingHint";
    private static final int MAX_BEFORE_CODE_POINTS = 4096;

    int id, display, width, height, window;
    String method, pkg, resource, clazz, description, source, text;

    static ShizukuSourceRequest decode(ShizukuSourceRequest r, List<Object> args) throws IOException {
        switch (r.method) {
            case "getSourceText": require(args.size() == 10); break;
            case "setSourceText":
                require(args.size() == 11);
                r.text = (String) args.get(10);
                break;
            default: return null;
        }
        r.display = (Integer) args.get(0);
        r.pkg = (String) args.get(1);
        r.resource = (String) args.get(2);
        r.clazz = (String) args.get(3);
        r.description = (String) args.get(4);
        require(((String) args.get(5)).matches("\\[-?[0-9]+,-?[0-9]+\\]\\[-?[0-9]+,-?[0-9]+\\]"));
        r.width = (Integer) args.get(6);
        r.height = (Integer) args.get(7);
        r.source = (String) args.get(8);
        r.window = (Integer) args.get(9);
        require(r.display >= 0 && r.width > 0 && r.height > 0 && r.window >= 0
                && r.source.matches("[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}:[1-9][0-9]*"));
        return r;
    }

    private static void require(boolean condition) throws IOException {
        if (!condition) throw new IOException();
    }

    static Map<String, Object> defaults(ShizukuSourceRequest r) {
        Map<String, Object> result = new LinkedHashMap<>();
        result.put("source", r.source);
        result.put("window", r.window);
        result.put("candidateCount", 0);
        result.put("issued", false);
        result.put("accepted", false);
        result.put("value", null);
        result.put("hintMatchesText", false);
        result.put("focused", false);
        return result;
    }

    // Snapshot the already refreshed node. A missing diagnostic must not block the write.
    String snapshotHint(BooleanSupplier showing, Supplier<CharSequence> read) {
        if (text == null || text.isEmpty()) return null;
        try {
            if (!showing.getAsBoolean()) return null;
            CharSequence raw = read.get();
            if (raw == null || raw.length() > 2 * MAX_BEFORE_CODE_POINTS) return null;
            String value = raw.toString();
            if (value.isEmpty() || value.length() > 2 * MAX_BEFORE_CODE_POINTS) return null;
            int count = 0;
            for (int i = 0; i < value.length(); i++) {
                if (++count > MAX_BEFORE_CODE_POINTS) return null;
                char ch = value.charAt(i);
                if (Character.isHighSurrogate(ch)) {
                    if (++i == value.length() || !Character.isLowSurrogate(value.charAt(i))) return null;
                } else if (Character.isLowSurrogate(ch)) {
                    return null;
                }
            }
            return value;
        } catch (RuntimeException unavailable) {
            return null;
        }
    }

    static void sample(Map<String, Object> result, CharSequence rawText, CharSequence rawHint,
            boolean showing, boolean focused, String before) {
        result.put("value", showing || rawText == null ? "" : rawText.toString());
        result.put("hintMatchesText", rawHint != null && rawHint.length() > 0
                && rawText != null && rawHint.toString().equals(rawText.toString()));
        result.put("focused", focused);
        if (before != null && Boolean.TRUE.equals(result.get("accepted"))) {
            result.put(TEXT_BEFORE, before);
        }
    }

    static void resetSample(Map<String, Object> result) {
        result.put("value", null);
        result.put("hintMatchesText", false);
        result.put("focused", false);
        result.remove(TEXT_BEFORE);
    }

    interface Encoder {
        byte[] encode(Map<String, Object> result) throws Exception;
    }

    // Retry encoding only, never the action. The existing output limit still applies.
    static byte[] encodeReply(Map<String, Object> result, int maxBytes, Encoder encoder)
            throws Exception {
        byte[] bytes = encoder.encode(result);
        if (bytes.length > maxBytes && result.remove(TEXT_BEFORE) != null) {
            return encoder.encode(result);
        }
        return bytes;
    }
}
