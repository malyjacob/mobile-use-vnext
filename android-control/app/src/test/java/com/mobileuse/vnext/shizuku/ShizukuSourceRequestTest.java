package com.mobileuse.vnext.shizuku;

import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Map;

public final class ShizukuSourceRequestTest {
    private static final String SOURCE = "12345678-aaaa-4333-bbbb-123456789abc:17";

    public static void main(String[] args) throws IOException {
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
