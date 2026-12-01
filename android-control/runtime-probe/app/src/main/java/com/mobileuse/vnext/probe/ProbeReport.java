package com.mobileuse.vnext.probe;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Mutable, thread-safe result model. The runner writes flat dotted keys and
 * step rows; the result server serializes one nested JSON object. Keys are a
 * fixed whitelist of counts, identifiers, booleans and enums: never tokens,
 * screenshots, tree text or command output.
 */
final class ProbeReport {

    private final Map<String, Object> values = new LinkedHashMap<String, Object>();
    private final List<String[]> steps = new ArrayList<String[]>();
    private final List<String> screen = new ArrayList<String>();

    synchronized void put(String key, Object value) {
        values.put(key, value);
    }

    synchronized void step(String name, String status, String detail) {
        steps.add(new String[] {name, status, detail == null ? "" : detail});
        StringBuilder line = new StringBuilder();
        line.append(status).append("  ").append(name);
        if (detail != null && !detail.isEmpty()) {
            line.append("  [").append(detail).append(']');
        }
        screen.add(line.toString());
    }

    synchronized void finish() {
        values.put("probe.done", Boolean.TRUE);
        screen.add("done");
    }

    synchronized boolean done() {
        return Boolean.TRUE.equals(values.get("probe.done"));
    }

    synchronized String screenText() {
        StringBuilder text = new StringBuilder();
        for (String line : screen) {
            text.append(line).append('\n');
        }
        return text.toString();
    }

    synchronized String json() {
        JSONObject root = new JSONObject();
        for (Map.Entry<String, Object> entry : values.entrySet()) {
            assign(root, entry.getKey().split("\\."), 0, entry.getValue());
        }
        JSONArray array = new JSONArray();
        for (String[] row : steps) {
            JSONObject item = new JSONObject();
            put(item, "name", row[0]);
            put(item, "status", row[1]);
            put(item, "detail", row[2]);
            array.put(item);
        }
        put(root, "steps", array);
        return root.toString();
    }

    private static void assign(JSONObject root, String[] path, int index, Object value) {
        String key = path[index];
        if (index == path.length - 1) {
            put(root, key, value);
            return;
        }
        JSONObject child;
        try {
            child = root.optJSONObject(key);
            if (child == null) {
                child = new JSONObject();
                root.put(key, child);
            }
        } catch (JSONException e) {
            return;
        }
        assign(child, path, index + 1, value);
    }

    private static void put(JSONObject object, String key, Object value) {
        try {
            object.put(key, value == null ? JSONObject.NULL : value);
        } catch (JSONException ignored) {
            // Keys are compile-time constants; a rejected key must not break reporting.
        }
    }
}