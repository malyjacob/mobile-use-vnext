package com.mobileuse.vnext.shizuku;

import java.io.IOException;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** Strict positional extension outside the pinned AutomatorService interface. */
final class ShizukuSourceRequest {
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
}
