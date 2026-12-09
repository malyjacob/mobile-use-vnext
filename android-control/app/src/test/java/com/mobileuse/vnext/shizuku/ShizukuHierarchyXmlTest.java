package com.mobileuse.vnext.shizuku;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.UndeclaredThrowableException;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashMap;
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
        classifiesControlledErrorCategories();
        cachesWindowMetadataPerFrame();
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
        visible.attrs.rangeCurrent = 2.5f;
        Node hidden = new Node(false, false);
        Node root = new Node(true, false, hidden, null, visible);
        root.attrs.bounds = new int[] {-5, -5, 40, 50};
        root.attrs.windowBounds = new int[] {2, 3, 30, 48};
        root.attrs.hasHint = true;
        root.attrs.drawingOrder = 0;
        root.attrs.displayId = 7;
        Node secondRoot = new Node(true, true);

        String xml = ShizukuHierarchyXml.dumpHierarchy(1, 35, 45, 1,
                Arrays.asList(root, null, secondRoot), ADAPTER);
        Element hierarchy = parse(xml);
        check("1".equals(hierarchy.getAttribute("rotation")), "rotation");
        NodeList nodes = hierarchy.getElementsByTagName("node");
        check(nodes.getLength() == 3, "hidden and null children omitted");
        Element first = (Element) nodes.item(0);
        Element child = (Element) nodes.item(1);
        Element second = (Element) nodes.item(2);
        check("0".equals(first.getAttribute("index")) && "0".equals(second.getAttribute("index")),
                "each top-level index is zero");
        check("2".equals(child.getAttribute("index")), "child retains original index");
        check("false".equals(first.getAttribute("editable"))
                && "true".equals(child.getAttribute("editable")), "explicit editable flags");
        check("2.5".equals(child.getAttribute("text")), "RangeInfo takes precedence over text");
        check("[2,3][30,45]".equals(first.getAttribute("bounds")), "display then window clipping");
        check("7".equals(first.getAttribute("display-id"))
                && "0".equals(first.getAttribute("drawing-order")), "optional numeric attributes");
        for (String attr : Arrays.asList("text", "resource-id", "class", "package", "content-desc", "hint")) {
            check(first.hasAttribute(attr) && first.getAttribute(attr).isEmpty(), "empty " + attr);
        }
        check(!second.hasAttribute("hint") && !second.hasAttribute("drawing-order")
                && !second.hasAttribute("display-id"), "unsupported optional attributes are omitted");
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
        check(empty.endsWith("<hierarchy rotation=\"0\"></hierarchy>"), "empty hierarchy");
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
