package com.mobileuse.vnext.shizuku;

import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Map;

public final class ShizukuSourceRequestTest {
    private static final String SOURCE = "12345678-aaaa-4333-bbbb-123456789abc:17";

    public static void main(String[] args) throws Exception {
        List<Object> base = Arrays.asList(2, "pkg", "res", "editor", "", "[1,2][3,4]",
                1080, 2400, SOURCE, 9);
        ShizukuSourceRequest get = decode("getSourceText", base);
        check(get.window == 9 && get.display == 2 && SOURCE.equals(get.source) && get.text == null);
        Map<String, Object> result = ShizukuSourceRequest.defaults(get);
        check(result.size() == 8 && result.containsKey("value") && result.get("value") == null
                && result.get("source").equals(SOURCE) && result.get("window").equals(9)
                && result.get("candidateCount").equals(0) && result.get("issued").equals(false)
                && result.get("accepted").equals(false) && result.get("hintMatchesText").equals(false)
                && result.get("focused").equals(false));
        check(decode("setSourceText", base, "").text.isEmpty());
        check(decode("setSourceText", base, " 😀 ").text.equals(" 😀 "));
        check(decode("getTextOnDisplay", base.subList(0, 8)) == null);
        check(decode("selectSourceText", base, 0, true) == null);
        check(decode("selectSourceText", base, 0, false) == null);
        check(decode("closeSourceText", base) == null);
        check(decode("closeSourceText", base.subList(0, 10)) == null);
        reject("setSourceText", base);
        reject("getSourceText", base, "");
        reject("getSourceText", base, "x", "y");
        reject("setSourceText", base, "x", "y");
        reject("getSourceText", base.subList(0, 9));
        for (Object bad : Arrays.asList(SOURCE.toUpperCase(), SOURCE + ":1",
                SOURCE.replace(":17", ":0"), SOURCE.replace(":17", ":01"))) {
            List<Object> argsCopy = new ArrayList<>(base);
            argsCopy.set(8, bad);
            reject("getSourceText", argsCopy);
        }
        List<Object> argsCopy = new ArrayList<>(base);
        argsCopy.set(9, "9");
        reject("getSourceText", argsCopy);
        argsCopy = new ArrayList<>(base);
        argsCopy.set(7, 0);
        reject("getSourceText", argsCopy);
        hintSnapshot(base);
    }

    private static void hintSnapshot(List<Object> base) throws Exception {
        final String key = "textBeforeWhenShowingHint";
        ShizukuSourceRequest write = decode("setSourceText", base, "x");
        check(decode("getSourceText", base).snapshotHint(() -> true, () -> "h") == null);
        check(decode("setSourceText", base, "").snapshotHint(() -> true, () -> "h") == null);
        check(write.snapshotHint(() -> false, () -> { throw new AssertionError(); }) == null);
        check(write.snapshotHint(() -> true, () -> null) == null);
        check(write.snapshotHint(() -> true, () -> "") == null);
        check(write.snapshotHint(() -> true, () -> { throw new IllegalStateException(); }) == null);
        check(write.snapshotHint(() -> { throw new IllegalStateException(); }, () -> "h") == null);
        for (String bad : Arrays.asList("\ud800", "\udc00", "\ud800a", "a\udc00")) {
            check(write.snapshotHint(() -> true, () -> bad) == null);
        }
        StringBuilder emoji = new StringBuilder();
        for (int i = 0; i < 4096; i++) emoji.appendCodePoint(0x1f600);
        check(emoji.toString().equals(write.snapshotHint(() -> true, () -> emoji)));
        emoji.append('x');
        check(write.snapshotHint(() -> true, () -> emoji) == null);
        check(write.snapshotHint(() -> true, () -> new String(new char[4097])) == null);
        StringBuilder mutable = new StringBuilder("prefix, ");
        String before = write.snapshotHint(() -> true, () -> mutable);
        mutable.append("edited");
        check("prefix, ".equals(before));

        Map<String, Object> result = ShizukuSourceRequest.defaults(write);
        result.put("candidateCount", 1);
        result.put("issued", true);
        ShizukuSourceRequest.sample(result, "y", "other", false, true, before);
        check(result.size() == 8 && "y".equals(result.get("value")));
        result.put("accepted", true);
        ShizukuSourceRequest.sample(result, "y", "other", true, true, before);
        check(result.size() == 9 && before.equals(result.get(key)) && "".equals(result.get("value"))
                && Boolean.FALSE.equals(result.get("hintMatchesText")));
        ShizukuSourceRequest.resetSample(result);
        check(result.size() == 8 && result.get("value") == null && !result.containsKey(key));
        ShizukuSourceRequest.sample(result, null, "other", false, true, null);
        check("".equals(result.get("value")) && !result.containsKey(key));
        ShizukuSourceRequest.sample(result, "y", "y", false, false, before);
        check("y".equals(result.get("value")) && Boolean.TRUE.equals(result.get("hintMatchesText")));

        int[] encodes = {0};
        ShizukuSourceRequest.Encoder encode = data -> {
            encodes[0]++;
            return new byte[data.size()];
        };
        check(ShizukuSourceRequest.encodeReply(result, 9, encode).length == 9 && encodes[0] == 1);
        check(ShizukuSourceRequest.encodeReply(result, 8, encode).length == 8 && encodes[0] == 3);
        check(!result.containsKey(key));
        check(ShizukuSourceRequest.encodeReply(result, 7, encode).length == 8 && encodes[0] == 4);
    }

    private static ShizukuSourceRequest decode(String method, List<Object> base, Object... extra)
            throws IOException {
        ShizukuSourceRequest request = new ShizukuSourceRequest();
        request.method = method;
        List<Object> args = new ArrayList<>(base);
        args.addAll(Arrays.asList(extra));
        return ShizukuSourceRequest.decode(request, args);
    }

    private static void reject(String method, List<Object> base, Object... extra) {
        try {
            decode(method, base, extra);
            throw new AssertionError();
        } catch (ClassCastException | IOException expected) {
            // Same failures rejected by the HTTP handler.
        }
    }

    private static void check(boolean value) {
        if (!value) throw new AssertionError();
    }
}
