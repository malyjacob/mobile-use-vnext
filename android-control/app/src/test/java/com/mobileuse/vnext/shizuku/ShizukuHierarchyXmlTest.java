package com.mobileuse.vnext.shizuku;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.UndeclaredThrowableException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

import javax.xml.parsers.DocumentBuilderFactory;

import org.w3c.dom.Element;
import org.w3c.dom.NodeList;

public final class ShizukuHierarchyXmlTest {
    public static void main(String[] args) throws Exception {
        writesHierarchyAndRecyclesChildren();
        preservesUnicodeAndAttributeWhitespace();
        clipsOnlyPositiveIntersections();
        recyclesOnTraversalFailure();
        dispatchesThroughProxy();
        rejectsClipboardRpc();
        parsesHierarchyQuery();
        parsesWindowsTarget();
        classifiesControlledErrorCategories();
        cachesWindowMetadataPerFrame();
        aggregatesDisplayReadings();
        writesDisplayEvidence();
        writesWindowEvidence();
        writesWindowShortQueryJson();
    }

    private static void parsesHierarchyQuery() {
        ShizukuHierarchyXml.HierarchyQuery query =
                ShizukuHierarchyXml.parseHierarchyTarget(
                        "/hierarchy?display=12&compressed=1&max_depth=50");
        check(query != null && query.displayId == 12 && query.compressed
                && query.maxDepth == 50, "valid target query");
        ShizukuHierarchyXml.HierarchyQuery primary =
                ShizukuHierarchyXml.parseHierarchyTarget(
                        "/hierarchy?max_depth=1&compressed=0&display=0");
        check(primary != null && primary.displayId == 0 && !primary.compressed
                && primary.maxDepth == 1, "key order is irrelevant");
        String[] invalid = new String[] {
                "/hierarchy",
                "/hierarchy?",
                "/hierarchy?display=1&compressed=1",
                "/hierarchy?display=1&compressed=1&max_depth=50&extra=1",
                "/hierarchy?display=1&display=2&compressed=1&max_depth=50",
                "/hierarchy?display=&compressed=1&max_depth=50",
                "/hierarchy?display=-1&compressed=1&max_depth=50",
                "/hierarchy?display=1000000&compressed=1&max_depth=50",
                "/hierarchy?display=abc&compressed=1&max_depth=50",
                "/hierarchy?display=1&compressed=2&max_depth=50",
                "/hierarchy?display=1&compressed=1&max_depth=0",
                "/hierarchy?display=1&compressed=1&max_depth=51",
                "/hierarchy?display=1&compressed=1&max_depth=5.0",
                "/hierarchy?display=1&compressed=1&max_depth=50&",
                "/ping?display=1",
        };
        for (String target : invalid) {
            check(ShizukuHierarchyXml.parseHierarchyTarget(target) == null,
                    "reject query: " + target);
        }
    }

    private static void parsesWindowsTarget() {
        check(Integer.valueOf(0).equals(
                ShizukuHierarchyXml.parseWindowsTarget("/windows?display=0")), "primary display");
        check(Integer.valueOf(12).equals(
                ShizukuHierarchyXml.parseWindowsTarget("/windows?display=12")), "target display");
        check(Integer.valueOf(999999).equals(
                ShizukuHierarchyXml.parseWindowsTarget("/windows?display=999999")),
                "maximum display id");
        String[] invalid = new String[] {
                "/windows",
                "/windows?",
                "/windows?display",
                "/windows?display=",
                "/windows?=1",
                "/windows?display=-1",
                "/windows?display=1&display=2",
                "/windows?display=1&compressed=1",
                "/windows?display=1&",
                "/windows?display=abc",
                "/windows?display=1.5",
                "/windows?display=1000000",
                "/windows?display=0000000001",
                "/hierarchy?display=1",
                "/ping?display=1",
                "/jsonrpc/0?display=1",
        };
        for (String target : invalid) {
            check(ShizukuHierarchyXml.parseWindowsTarget(target) == null,
                    "reject windows query: " + target);
        }
    }

    private static void aggregatesDisplayReadings() {
        ShizukuHierarchyEvidence.DisplayEvidence none =
                new ShizukuHierarchyEvidence.DisplayEvidence(null, null);
        check(!none.beforeOk() && !none.afterOk() && !none.conflict && none.confirmed() == null,
                "two missing readings are unavailable, not a conflict");

        ShizukuHierarchyEvidence.DisplayFacts base = facts(3, "virtual:abc", "Virtual", 720, 1280, 1);
        ShizukuHierarchyEvidence.DisplayEvidence equal =
                new ShizukuHierarchyEvidence.DisplayEvidence(base,
                        facts(3, "virtual:abc", "Virtual", 720, 1280, 1));
        ShizukuHierarchyEvidence.DisplayFacts confirmed = equal.confirmed();
        check(equal.beforeOk() && equal.afterOk() && !equal.conflict, "matching readings confirm");
        check(confirmed != null && confirmed.displayId == 3
                && "virtual:abc".equals(confirmed.uniqueId)
                && "Virtual".equals(confirmed.name)
                && confirmed.width == 720 && confirmed.height == 1280
                && confirmed.rotation == 1, "confirmed identity");

        ShizukuHierarchyEvidence.DisplayEvidence firstMissing =
                new ShizukuHierarchyEvidence.DisplayEvidence(null, base);
        check(!firstMissing.beforeOk() && firstMissing.afterOk()
                && !firstMissing.conflict && firstMissing.confirmed() == null,
                "a missing first reading never confirms");
        ShizukuHierarchyEvidence.DisplayEvidence lastMissing =
                new ShizukuHierarchyEvidence.DisplayEvidence(base, null);
        check(lastMissing.beforeOk() && !lastMissing.afterOk()
                && !lastMissing.conflict && lastMissing.confirmed() == null,
                "a missing second reading never confirms");

        ShizukuHierarchyEvidence.DisplayFacts[] changed = new ShizukuHierarchyEvidence.DisplayFacts[] {
                facts(4, "virtual:abc", "Virtual", 720, 1280, 1),
                facts(3, "virtual:abd", "Virtual", 720, 1280, 1),
                facts(3, "virtual:abc", "Other", 720, 1280, 1),
                facts(3, "virtual:abc", "Virtual", 721, 1280, 1),
                facts(3, "virtual:abc", "Virtual", 720, 1281, 1),
                facts(3, "virtual:abc", "Virtual", 720, 1280, 0),
        };
        for (ShizukuHierarchyEvidence.DisplayFacts other : changed) {
            ShizukuHierarchyEvidence.DisplayEvidence evidence =
                    new ShizukuHierarchyEvidence.DisplayEvidence(base, other);
            check(evidence.beforeOk() && evidence.afterOk() && evidence.conflict
                    && evidence.confirmed() == null, "any identity difference is a conflict");
        }

        check(!new ShizukuHierarchyEvidence.DisplayEvidence(
                facts(-1, "u", "n", 1, 1, 0), base).beforeOk(), "negative display id is missing");
        check(!new ShizukuHierarchyEvidence.DisplayEvidence(
                facts(3, "", "n", 1, 1, 0), base).beforeOk(), "empty unique id is missing");
        check(!new ShizukuHierarchyEvidence.DisplayEvidence(
                facts(3, null, "n", 1, 1, 0), base).beforeOk(), "null unique id is missing");
        check(!new ShizukuHierarchyEvidence.DisplayEvidence(
                facts(3, "u", null, 1, 1, 0), base).beforeOk(), "null name is missing");
        check(!new ShizukuHierarchyEvidence.DisplayEvidence(
                facts(3, "u", "n", 0, 1, 0), base).beforeOk(), "zero width is missing");
        check(!new ShizukuHierarchyEvidence.DisplayEvidence(
                facts(3, "u", "n", 1, -1, 0), base).beforeOk(), "negative height is missing");
        check(!new ShizukuHierarchyEvidence.DisplayEvidence(
                facts(3, "u", "n", 1, 1, -1), base).beforeOk(), "negative rotation is missing");
    }

    private static ShizukuHierarchyEvidence.DisplayFacts facts(int displayId, String uniqueId,
            String name, int width, int height, int rotation) {
        return new ShizukuHierarchyEvidence.DisplayFacts(
                displayId, uniqueId, name, width, height, rotation);
    }

    private static void writesDisplayEvidence() throws Exception {
        ShizukuHierarchyEvidence.DisplayFacts base = facts(3, "virtual:abc", "Virtual", 720, 1280, 1);

        Element confirmed = dumpEvidence(
                new ShizukuHierarchyEvidence.DisplayEvidence(base,
                        facts(3, "virtual:abc", "Virtual", 720, 1280, 1)), null);
        check("ok".equals(confirmed.getAttribute("display-before"))
                && "ok".equals(confirmed.getAttribute("display-after")), "two ok readings");
        check(!confirmed.hasAttribute("display-conflict"), "agreeing readings are not a conflict");
        check("3".equals(confirmed.getAttribute("display-id"))
                && "virtual:abc".equals(confirmed.getAttribute("display-unique-id"))
                && "Virtual".equals(confirmed.getAttribute("display-name"))
                && "720".equals(confirmed.getAttribute("display-width"))
                && "1280".equals(confirmed.getAttribute("display-height"))
                && "1".equals(confirmed.getAttribute("display-rotation")),
                "confirmed display identity");
        check("missing".equals(confirmed.getAttribute("window-list"))
                && confirmed.getElementsByTagName("windows").getLength() == 0,
                "no listing, no window evidence");

        Element firstMissing = dumpEvidence(
                new ShizukuHierarchyEvidence.DisplayEvidence(null, base), null);
        check("missing".equals(firstMissing.getAttribute("display-before"))
                && "ok".equals(firstMissing.getAttribute("display-after"))
                && !firstMissing.hasAttribute("display-id")
                && !firstMissing.hasAttribute("display-width")
                && !firstMissing.hasAttribute("display-conflict"),
                "missing first reading omits identity");

        Element lastMissing = dumpEvidence(
                new ShizukuHierarchyEvidence.DisplayEvidence(base, null), null);
        check("ok".equals(lastMissing.getAttribute("display-before"))
                && "missing".equals(lastMissing.getAttribute("display-after"))
                && !lastMissing.hasAttribute("display-id")
                && !lastMissing.hasAttribute("display-conflict"),
                "missing second reading omits identity");

        Element conflict = dumpEvidence(
                new ShizukuHierarchyEvidence.DisplayEvidence(base,
                        facts(3, "virtual:abc", "Virtual", 720, 1280, 0)), null);
        check("ok".equals(conflict.getAttribute("display-before"))
                && "ok".equals(conflict.getAttribute("display-after"))
                && "true".equals(conflict.getAttribute("display-conflict"))
                && !conflict.hasAttribute("display-id")
                && !conflict.hasAttribute("display-unique-id")
                && !conflict.hasAttribute("display-name")
                && !conflict.hasAttribute("display-width")
                && !conflict.hasAttribute("display-height")
                && !conflict.hasAttribute("display-rotation"),
                "a conflicting pair keeps both phase marks and omits the identity");
    }

    private static void writesWindowEvidence() throws Exception {
        check(ShizukuHierarchyEvidence.MAX_WINDOWS == 128, "window evidence bound is 128");
        ShizukuHierarchyEvidence.WindowRecord first = new ShizukuHierarchyEvidence.WindowRecord(
                12, 1, 2100, "com.example.app", new int[] {0, 0, 720, 1280},
                new int[] {0, 100, 720, 1280}, true);
        ShizukuHierarchyEvidence.WindowRecord second = new ShizukuHierarchyEvidence.WindowRecord(
                15, 2, 5, "", new int[] {0, 0, 10, 20}, new int[] {1, 2, 11, 21}, false);
        Element hierarchy = dumpEvidence(
                new ShizukuHierarchyEvidence.DisplayEvidence(
                        facts(3, "virtual:abc", "Virtual", 720, 1280, 1),
                        facts(3, "virtual:abc", "Virtual", 720, 1280, 1)),
                Arrays.asList(first, second));
        check("ok".equals(hierarchy.getAttribute("window-list")), "listing obtained");
        Element windows = (Element) hierarchy.getFirstChild();
        check(windows != null && "windows".equals(windows.getTagName()),
                "windows is the first child of hierarchy");
        NodeList entries = windows.getElementsByTagName("window");
        check(entries.getLength() == 2, "one window element per record");
        Element one = (Element) entries.item(0);
        check("12".equals(one.getAttribute("id")) && "1".equals(one.getAttribute("type"))
                && "2100".equals(one.getAttribute("layer"))
                && "com.example.app".equals(one.getAttribute("package"))
                && "[0,0][720,1280]".equals(one.getAttribute("bounds"))
                && "[0,100][720,1280]".equals(one.getAttribute("touchable"))
                && "true".equals(one.getAttribute("rect")), "full window record");
        Element two = (Element) entries.item(1);
        check("15".equals(two.getAttribute("id")) && "false".equals(two.getAttribute("rect"))
                && two.hasAttribute("package") && two.getAttribute("package").isEmpty(),
                "unreachable root keeps geometry with an empty package");
        check(one.getElementsByTagName("node").getLength() == 0,
                "windows carry no node children");

        Element escaped = dumpEvidence(null, Collections.singletonList(
                new ShizukuHierarchyEvidence.WindowRecord(7, 3, 0, "p&<>\"\u0000x",
                        new int[] {0, 0, 1, 1}, null, true)));
        Element entry = (Element) escaped.getElementsByTagName("window").item(0);
        check("p&<>\".x".equals(entry.getAttribute("package")),
                "window package is escaped and NULL-sanitized");
        check("[0,0][1,1]".equals(entry.getAttribute("touchable")),
                "missing touchable region falls back to bounds");

        List<ShizukuHierarchyEvidence.WindowRecord> many = new ArrayList<>();
        for (int i = 0; i < ShizukuHierarchyEvidence.MAX_WINDOWS + 1; i++) {
            many.add(new ShizukuHierarchyEvidence.WindowRecord(
                    i, 1, 1, "", new int[] {0, 0, 1, 1}, null, true));
        }
        Element bounded = dumpEvidence(null, many);
        check(bounded.getElementsByTagName("window").getLength()
                == ShizukuHierarchyEvidence.MAX_WINDOWS, "window evidence is bounded");
    }

    private static void writesWindowShortQueryJson() {
        ShizukuHierarchyEvidence.WindowRecord first = new ShizukuHierarchyEvidence.WindowRecord(
                12, 1, 2100, "com.example.app", new int[] {0, 0, 720, 1280},
                new int[] {0, 100, 720, 1280}, true);
        ShizukuHierarchyEvidence.WindowRecord second = new ShizukuHierarchyEvidence.WindowRecord(
                15, 2, 5, "p\"q\\r\ns\u0000", new int[] {1, 2, 3, 4}, null, false);
        String json = ShizukuHierarchyEvidence.windowsJson(4, Arrays.asList(first, second));
        check(json.equals("{\"display_id\":4,\"windows\":["
                + "{\"id\":12,\"type\":1,\"layer\":2100,\"package\":\"com.example.app\","
                + "\"bounds\":[0,0,720,1280],\"touchable\":[0,100,720,1280],\"rect\":true},"
                + "{\"id\":15,\"type\":2,\"layer\":5,\"package\":\"p\\\"q\\\\r\\ns.\","
                + "\"bounds\":[1,2,3,4],\"touchable\":[1,2,3,4],\"rect\":false}]}"),
                "compact window JSON");
        check("{\"display_id\":0,\"windows\":[]}".equals(ShizukuHierarchyEvidence.windowsJson(0,
                Collections.<ShizukuHierarchyEvidence.WindowRecord>emptyList())),
                "empty window JSON");

        List<ShizukuHierarchyEvidence.WindowRecord> many = new ArrayList<>();
        for (int i = 0; i < ShizukuHierarchyEvidence.MAX_WINDOWS + 1; i++) {
            many.add(new ShizukuHierarchyEvidence.WindowRecord(
                    i, 1, 1, "", new int[] {0, 0, 1, 1}, null, true));
        }
        String bounded = ShizukuHierarchyEvidence.windowsJson(1, many);
        check(bounded.split("\\{\"id\":", -1).length - 1
                == ShizukuHierarchyEvidence.MAX_WINDOWS, "window JSON is bounded");

        String unicode = ShizukuHierarchyEvidence.windowsJson(0, Collections.singletonList(
                new ShizukuHierarchyEvidence.WindowRecord(
                        1, 1, 0, "🌸x\uD800", new int[4], null, true)));
        check(unicode.contains("\"package\":\"🌸x.\""),
                "non-BMP survives and a lone surrogate is sanitized");
    }

    private static void classifiesControlledErrorCategories() {
        check("internal_error".equals(ShizukuHierarchyXml.errorCategory(null)), "null category");
        check("DeadObjectException".equals(ShizukuHierarchyXml.errorCategory(
                new DeadObjectException())), "dead object category");
        check("StackOverflowError".equals(ShizukuHierarchyXml.errorCategory(
                new StackOverflowError())), "stack overflow category");
        check("UiAutomation not connected".equals(ShizukuHierarchyXml.errorCategory(
                new IllegalStateException("UiAutomation not connected"))), "disconnected category");
        check("internal_error".equals(ShizukuHierarchyXml.errorCategory(
                new IllegalStateException("UiAutomation not connected: detail"))),
                "only the exact framework phrase is a category");
        check("NoSuchMethodException".equals(ShizukuHierarchyXml.errorCategory(
                new NoSuchMethodException())), "method category");
        check("internal_error".equals(ShizukuHierarchyXml.errorCategory(
                new RuntimeException("secret text"))), "unknown failure category");
    }

    private static final class DeadObjectException extends RuntimeException {
    }

    private static final class StackOverflowError extends Error {
    }

    private static void cachesWindowMetadataPerFrame() {
        ShizukuHierarchyXml.WindowMetaCache cache = new ShizukuHierarchyXml.WindowMetaCache();
        final int[] reads = new int[1];
        ShizukuHierarchyXml.WindowMeta first = ShizukuHierarchyXml.lookupWindow(cache, 41,
                new ShizukuHierarchyXml.WindowReader<Integer>() {
                    public Integer read() {
                        reads[0]++;
                        return 41;
                    }
                    public int displayId(Integer window) {
                        return 7;
                    }
                    public int[] bounds(Integer window) {
                        return new int[] {1, 2, 3, 4};
                    }
                    public void recycle(Integer window) {
                    }
                });
        check(first != null && first.displayId == 7, "first lookup fills the cache");
        for (int i = 0; i < 200; i++) {
            ShizukuHierarchyXml.WindowMeta cached =
                    ShizukuHierarchyXml.lookupWindow(cache, 41,
                            new ShizukuHierarchyXml.WindowReader<Integer>() {
                                public Integer read() {
                                    reads[0]++;
                                    return 41;
                                }
                                public int displayId(Integer window) {
                                    return 7;
                                }
                                public int[] bounds(Integer window) {
                                    return new int[] {1, 2, 3, 4};
                                }
                                public void recycle(Integer window) {
                                }
                            });
            check(cached == first, "cache hit returns the frame record");
        }
        check(reads[0] == 1, "200 nodes of one window read the window once");
        ShizukuHierarchyXml.lookupWindow(cache, 42,
                new ShizukuHierarchyXml.WindowReader<Integer>() {
                    public Integer read() {
                        return null;
                    }
                    public int displayId(Integer window) {
                        return 0;
                    }
                    public int[] bounds(Integer window) {
                        return new int[] {0, 0, 0, 0};
                    }
                    public void recycle(Integer window) {
                        // A missing window has no object to recycle.
                        throw new AssertionError("recycled a null window");
                    }
                });
        check(cache.get(42) == null, "a missing window object is not cached");
        check(cache.get(-1) == null, "unknown window id never hits");
    }

    private static void writesHierarchyAndRecyclesChildren() throws Exception {
        Node visible = new Node(true, true);
        visible.attrs.text = "overridden";
        visible.attrs.textSource = "12345678-1234-1234-1234-123456789abc:1";
        visible.attrs.rangeCurrent = 2.5f;
        Node hidden = new Node(false, false);
        Node root = new Node(true, false, hidden, null, visible);
        root.attrs.bounds = new int[] {-5, -5, 40, 50};
        root.attrs.windowBounds = new int[] {2, 3, 30, 48};
        root.attrs.hasHint = true;
        root.attrs.drawingOrder = 0;
        root.attrs.displayId = 7;
        root.attrs.windowId = Integer.valueOf(12);
        Node secondRoot = new Node(true, true);

        String xml = ShizukuHierarchyXml.dumpHierarchy(1, 35, 45, 1,
                Arrays.asList(root, null, secondRoot), ADAPTER);
        Element hierarchy = parse(xml);
        check("1".equals(hierarchy.getAttribute("rotation")), "rotation");
        check("missing".equals(hierarchy.getAttribute("display-before"))
                && "missing".equals(hierarchy.getAttribute("display-after"))
                && "missing".equals(hierarchy.getAttribute("window-list")),
                "legacy dump claims no display or window evidence");
        check(!hierarchy.hasAttribute("display-id")
                && !hierarchy.hasAttribute("display-conflict"), "legacy dump has no identity");
        check(hierarchy.getElementsByTagName("windows").getLength() == 0,
                "legacy dump emits no window list");
        NodeList nodes = hierarchy.getElementsByTagName("node");
        check(nodes.getLength() == 3, "hidden and null children omitted");
        Element first = (Element) nodes.item(0);
        Element child = (Element) nodes.item(1);
        Element second = (Element) nodes.item(2);
        check("0".equals(first.getAttribute("index")) && "0".equals(second.getAttribute("index")),
                "each top-level index is zero");
        check("2".equals(child.getAttribute("index")), "child retains original index");
        check(visible.attrs.textSource.equals(child.getAttribute("text-source"))
                && !first.hasAttribute("text-source"), "private editor source");
        check("false".equals(first.getAttribute("editable"))
                && "true".equals(child.getAttribute("editable")), "explicit editable flags");
        check("2.5".equals(child.getAttribute("text")), "RangeInfo takes precedence over text");
        check("[2,3][30,45]".equals(first.getAttribute("bounds")), "display then window clipping");
        check("[-5,-5][40,50]".equals(first.getAttribute("screen-bounds")),
                "screen-bounds keeps the pre-clip raw bounds");
        check("[0,0][10,10]".equals(child.getAttribute("screen-bounds")),
                "screen-bounds equals clipped bounds when nothing was clipped");
        check("[0,0][10,10]".equals(child.getAttribute("bounds")), "child bounds stay clipped");
        check("7".equals(first.getAttribute("display-id"))
                && "0".equals(first.getAttribute("drawing-order")), "optional numeric attributes");
        check("12".equals(first.getAttribute("window-id")), "node window id");
        check(!child.hasAttribute("window-id"), "unknown node window id is omitted");
        for (String attr : Arrays.asList("text", "resource-id", "class", "package", "content-desc", "hint")) {
            check(first.hasAttribute(attr) && first.getAttribute(attr).isEmpty(), "empty " + attr);
        }
        check(!second.hasAttribute("hint") && !second.hasAttribute("drawing-order")
                && !second.hasAttribute("display-id"),
                "unsupported optional attributes are omitted");
        check(!second.hasAttribute("window-id"), "second root has no window id");
        check(xml.contains("/></node><node") && xml.endsWith("/></hierarchy>"), "leaf closure");
        check(visible.recycled == 1 && hidden.recycled == 1 && root.recycled == 0
                && secondRoot.recycled == 0, "all obtained children are recycled and roots remain caller-owned");
        check(visible.childReads == 0, "traversal stops at depth 1");

        for (int maxDepth : new int[] {0, -1}) {
            Element truncated = parse(dump(root, maxDepth));
            check(truncated.getElementsByTagName("node").getLength() == 1, "depth clamp");
        }
        check(root.childReads == 3 && visible.recycled == 1, "zero depth does not obtain children");
        String empty = ShizukuHierarchyXml.dumpHierarchy(0, 20, 20, 0,
                Collections.singletonList(null), ADAPTER);
        check(empty.endsWith("<hierarchy rotation=\"0\" display-before=\"missing\""
                + " display-after=\"missing\" window-list=\"missing\"></hierarchy>"),
                "empty hierarchy");
    }

    private static void preservesUnicodeAndAttributeWhitespace() throws Exception {
        Node root = new Node(true, true);
        String preserved = "🌸小爱✨测试🚀 & < > \"\t\n\r";
        root.attrs.text = preserved + "\u0000\u0008\u000b\u000c\u000e\u001f\u007f\u0084\u0086"
                + "\u009f\uD800X\uDFFF\uFDD0\uFDDF\uFFFE\uFFFF";
        String xml = dump(root, 0);
        check(xml.contains("&amp; &lt; &gt; &quot;&#9;&#10;&#13;"), "escaped XML attribute");
        Element node = (Element) parse(xml).getElementsByTagName("node").item(0);
        check((preserved + "...........X.....").equals(node.getAttribute("text")),
                "Unicode, sanitized characters and attribute whitespace survive XML parsing");
    }

    private static void clipsOnlyPositiveIntersections() {
        int[] bounds = {0, 0, 10, 10};
        ShizukuHierarchyXml.intersectOrKeep(bounds, 10, 0, 20, 10);
        ShizukuHierarchyXml.intersectOrKeep(bounds, 11, 11, 20, 20);
        ShizukuHierarchyXml.intersectOrKeep(bounds, 0, 0, 0, 0);
        ShizukuHierarchyXml.intersectOrKeep(bounds, 5, 5, 5, 5);
        check(Arrays.equals(bounds, new int[] {0, 0, 10, 10}), "preserve non-intersecting bounds");
        ShizukuHierarchyXml.intersectOrKeep(bounds, 5, -2, 11, 8);
        check(Arrays.equals(bounds, new int[] {5, 0, 10, 8}), "shrink to intersection");
        int[] empty = {6, 6, 6, 6};
        ShizukuHierarchyXml.intersectOrKeep(empty, 0, 0, 10, 10);
        check(Arrays.equals(empty, new int[] {6, 6, 6, 6}), "preserve empty target");
    }

    private static void recyclesOnTraversalFailure() {
        Node child = new Node(true, false);
        child.attrs.bounds = null;
        Node parent = new Node(true, false, child);
        Node root = new Node(true, false, parent);
        try {
            dump(root, 2);
            throw new AssertionError("expected failing child");
        } catch (NullPointerException expected) {
            check(parent.recycled == 1 && child.recycled == 1, "recycle both child levels on failure");
        }
    }

    private static void dispatchesThroughProxy() throws Exception {
        IOException failure = new IOException();
        IllegalStateException dumpFailure = new IllegalStateException("UiAutomation not connected");
        ShizukuHierarchyXml.DisplayTextService textService = new ShizukuHierarchyXml.DisplayTextService() {
            @Override
            public Map<String, Object> getTextOnDisplay(int displayId, String packageName,
                    String resourceId, String className, String description,
                    String bounds, int width, int height) throws Throwable {
                if (displayId == 99) {
                    throw failure;
                }
                Map<String, Object> out = new LinkedHashMap<>();
                out.put("op", "get");
                out.put("args", Arrays.asList(displayId, packageName, resourceId, className,
                        description, bounds, width, height));
                return out;
            }

            @Override
            public Map<String, Object> setTextOnDisplay(int displayId, String packageName,
                    String resourceId, String className, String description,
                    String bounds, int width, int height, String text) throws Throwable {
                if (displayId == 98) {
                    throw dumpFailure;
                }
                Map<String, Object> out = new LinkedHashMap<>();
                out.put("op", "set");
                out.put("args", Arrays.asList(displayId, packageName, resourceId, className,
                        description, bounds, width, height, text));
                return out;
            }
        };
        Service proxy = (Service) ShizukuHierarchyXml.createService(Service.class,
                (compressed, depth) -> {
                    if (depth == 99) {
                        throw dumpFailure;
                    }
                    if (depth == 100) {
                        throw failure;
                    }
                    return compressed + ":" + depth;
                }, textService);
        check("true:50".equals(proxy.dumpWindowHierarchy(true)), "default depth route");
        check("false:0".equals(proxy.dumpWindowHierarchy(false, 0)), "explicit depth route");
        Map<String, Object> got = proxy.getTextOnDisplay(
                7, "pkg", "res", "cls", "desc", "[0,0][10,20]", 1080, 2400);
        check("get".equals(got.get("op"))
                && Arrays.asList(7, "pkg", "res", "cls", "desc", "[0,0][10,20]", 1080, 2400)
                        .equals(got.get("args")), "getTextOnDisplay route");
        Map<String, Object> set = proxy.setTextOnDisplay(
                8, "pkg2", "res2", "cls2", "desc2", "[1,2][3,4]", 720, 1280, "hello");
        check("set".equals(set.get("op"))
                && Arrays.asList(8, "pkg2", "res2", "cls2", "desc2", "[1,2][3,4]", 720, 1280, "hello")
                        .equals(set.get("args")), "setTextOnDisplay route");
        check(proxy.equals(proxy) && !proxy.equals(textService) && !proxy.equals(null)
                && proxy.hashCode() == System.identityHashCode(proxy)
                && proxy.toString().equals(Service.class.getName() + " proxy"), "proxy Object methods");
        try {
            proxy.getTextOnDisplay(99, "p", "r", "c", "d", "[0,0][1,1]", 1, 1);
            throw new AssertionError("text checked exception swallowed");
        } catch (UndeclaredThrowableException error) {
            check(ShizukuHierarchyXml.serviceFailure(error) == failure, "text checked failure");
        }
        try {
            proxy.setTextOnDisplay(98, "p", "r", "c", "d", "[0,0][1,1]", 1, 1, "x");
            throw new AssertionError("text runtime exception swallowed");
        } catch (IllegalStateException error) {
            check(error == dumpFailure, "text runtime identity");
        }
        try {
            proxy.dumpWindowHierarchy(true, 99);
            throw new AssertionError("dumper exception swallowed");
        } catch (IllegalStateException error) {
            check(error == dumpFailure, "runtime exception identity");
        }
        try {
            proxy.dumpWindowHierarchy(true, 100);
            throw new AssertionError("checked exception swallowed");
        } catch (UndeclaredThrowableException error) {
            check(ShizukuHierarchyXml.serviceFailure(error) == failure, "checked failure classification");
            check(ShizukuHierarchyXml.serviceFailure(new InvocationTargetException(error)) == failure,
                    "nested InvocationTargetException unwraps to original failure");
        }
        InvocationTargetException missingTarget = new InvocationTargetException(null);
        check(ShizukuHierarchyXml.invocationFailure(missingTarget) == missingTarget, "null target fallback");
    }

    private static void rejectsClipboardRpc() throws Exception {
        ShizukuHierarchyXml.DisplayTextService noopText = new ShizukuHierarchyXml.DisplayTextService() {
            @Override
            public Map<String, Object> getTextOnDisplay(int displayId, String packageName,
                    String resourceId, String className, String description,
                    String bounds, int width, int height) {
                return Collections.emptyMap();
            }

            @Override
            public Map<String, Object> setTextOnDisplay(int displayId, String packageName,
                    String resourceId, String className, String description,
                    String bounds, int width, int height, String text) {
                return Collections.emptyMap();
            }
        };
        Service proxy = (Service) ShizukuHierarchyXml.createService(
                Service.class, (compressed, depth) -> "", noopText);
        try {
            String leaked = proxy.getClipboard();
            throw new AssertionError("unlisted clipboard RPC must be rejected, got: " + leaked);
        } catch (UndeclaredThrowableException expected) {
            Throwable cause = ShizukuHierarchyXml.serviceFailure(expected);
            check(cause instanceof NoSuchMethodException, "expected NoSuchMethodException for getClipboard");
        }
        try {
            proxy.setClipboard("l", "v");
            throw new AssertionError("unlisted setClipboard RPC must be rejected");
        } catch (UndeclaredThrowableException expected) {
            Throwable cause = ShizukuHierarchyXml.serviceFailure(expected);
            check(cause instanceof NoSuchMethodException, "expected NoSuchMethodException for setClipboard");
        }
        try {
            proxy.echo("hi");
            throw new AssertionError("unlisted echo RPC must be rejected");
        } catch (UndeclaredThrowableException expected) {
            Throwable cause = ShizukuHierarchyXml.serviceFailure(expected);
            check(cause instanceof NoSuchMethodException, "expected NoSuchMethodException for echo");
        }
    }

    public interface Service {
        String dumpWindowHierarchy(boolean compressed);
        String dumpWindowHierarchy(boolean compressed, int maxDepth);
        Map<String, Object> getTextOnDisplay(int displayId, String packageName,
                String resourceId, String className, String description,
                String bounds, int width, int height);
        Map<String, Object> setTextOnDisplay(int displayId, String packageName,
                String resourceId, String className, String description,
                String bounds, int width, int height, String text);
        String echo(String value);
        String getClipboard();
        void setClipboard(String label, String text);
        void fail() throws IOException;
    }

    private static String dump(Node root, int maxDepth) {
        return ShizukuHierarchyXml.dumpHierarchy(0, 100, 100, maxDepth,
                Collections.singletonList(root), ADAPTER);
    }

    private static Element dumpEvidence(ShizukuHierarchyEvidence.DisplayEvidence evidence,
            List<ShizukuHierarchyEvidence.WindowRecord> windows) throws Exception {
        Node root = new Node(true, true);
        return parse(ShizukuHierarchyXml.dumpHierarchy(0, 100, 100, 10,
                Collections.singletonList(root), ADAPTER, evidence, windows));
    }

    private static Element parse(String xml) throws Exception {
        return DocumentBuilderFactory.newInstance().newDocumentBuilder()
                .parse(new ByteArrayInputStream(xml.getBytes(StandardCharsets.UTF_8))).getDocumentElement();
    }

    private static void check(boolean condition, String description) {
        if (!condition) {
            throw new AssertionError(description);
        }
    }

    private static final class Node {
        final ShizukuHierarchyXml.Attributes attrs = new ShizukuHierarchyXml.Attributes();
        final Node[] children;
        int recycled;
        int childReads;

        Node(boolean visible, boolean editable, Node... children) {
            this.children = children;
            attrs.visible = visible;
            attrs.editable = editable;
            attrs.bounds = new int[] {0, 0, 10, 10};
        }
    }

    private static final ShizukuHierarchyXml.NodeAdapter<Node> ADAPTER =
            new ShizukuHierarchyXml.NodeAdapter<Node>() {
                public ShizukuHierarchyXml.Attributes attributes(Node node) {
                    return node.attrs;
                }
                public int childCount(Node node) {
                    return node.children.length;
                }
                public Node child(Node node, int index) {
                    node.childReads++;
                    return node.children[index];
                }
                public boolean visible(Node node) {
                    return node.attrs.visible;
                }
                public void recycle(Node node) {
                    node.recycled++;
                }
            };
}
