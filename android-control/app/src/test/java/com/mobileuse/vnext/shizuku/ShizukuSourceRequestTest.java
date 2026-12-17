package com.mobileuse.vnext.shizuku;

import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Map;

public final class ShizukuSourceRequestTest {
    private static final String SOURCE = "12345678-aaaa-4333-bbbb-123456789abc:17";
    private static final String WATCH = "0123456789abcdef0123456789abcdef";

    public static void main(String[] args) throws IOException {
        List<Object> base = Arrays.asList(2, "pkg", "res", "editor", "", "[1,2][3,4]",
                1080, 2400, SOURCE, 9, WATCH);
        ShizukuSourceRequest get = decode("getSourceText", base);
        check(get.window == 9 && get.display == 2 && SOURCE.equals(get.source)
                && WATCH.equals(get.watch) && get.text == null);
        Map<String, Object> result = ShizukuSourceRequest.defaults(get);
        check(result.size() == 18 && result.containsKey("value") && result.get("value") == null
                && result.get("watch").equals(WATCH) && result.get("source").equals(SOURCE)
                && result.get("window").equals(9) && result.get("candidateCount").equals(0)
                && result.get("issued").equals(false) && result.get("accepted").equals(false)
                && result.get("start").equals(-1) && result.get("end").equals(-1)
                && result.get("position").equals(-1) && result.get("age").equals(-1L)
                && result.get("seq").equals(0) && result.get("event").equals("none")
                && result.get("stable").equals(true) && result.get("listening").equals(false)
                && result.get("selectable").equals(false) && result.get("composing").equals(false)
                && result.get("conflict").equals(false));
        check(decode("closeSourceText", base).watch.equals(WATCH));
        check(decode("setSourceText", base, "").text.isEmpty());
        check(decode("setSourceText", base, " 😀 ").text.equals(" 😀 "));
        check(decode("selectSourceText", base, 0, true).move);
        ShizukuSourceRequest restore = decode("selectSourceText", base, 4, false);
        check(!restore.move && restore.position == 4);
        check(decode("getTextOnDisplay", base.subList(0, 8)) == null);
        reject("selectSourceText", base, 0, "true");
        reject("selectSourceText", base, -1, true);
        reject("setSourceText", base);
        reject("getSourceText", base, "");
        reject("closeSourceText", base.subList(0, 10));
        for (Object bad : Arrays.asList(SOURCE.toUpperCase(), SOURCE + ":1",
                SOURCE.replace(":17", ":0"), SOURCE.replace(":17", ":01"))) {
            List<Object> argsCopy = new ArrayList<>(base);
            argsCopy.set(8, bad);
            reject("getSourceText", argsCopy);
        }
        List<Object> argsCopy = new ArrayList<>(base);
        argsCopy.set(10, WATCH.toUpperCase());
        reject("getSourceText", argsCopy);
        argsCopy.set(10, WATCH);
        argsCopy.set(9, "9");
        reject("getSourceText", argsCopy);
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
