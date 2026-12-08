package com.mobileuse.vnext.shizuku;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.UndeclaredThrowableException;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.Collections;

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
        Service implementation = new Service() {
            public String dumpWindowHierarchy(boolean compressed) {
                throw new AssertionError("delegate dump");
            }
            public String dumpWindowHierarchy(boolean compressed, int maxDepth) {
                throw new AssertionError("delegate dump");
            }
            public String echo(String value) {
                return value;
            }
            public void fail() throws IOException {
                throw failure;
            }
        };
        Service proxy = (Service) ShizukuHierarchyXml.wrapService(Service.class, implementation,
                (compressed, depth) -> {
                    if (depth == 99) {
                        throw dumpFailure;
                    }
                    if (depth == 100) {
                        throw failure;
                    }
                    return compressed + ":" + depth;
                });
        check("true:50".equals(proxy.dumpWindowHierarchy(true)), "default depth route");
        check("false:0".equals(proxy.dumpWindowHierarchy(false, 0)), "explicit depth route");
        check("echo".equals(proxy.echo("echo")), "delegate route");
        check(proxy.equals(proxy) && !proxy.equals(implementation) && !proxy.equals(null)
                && proxy.hashCode() == System.identityHashCode(proxy)
                && proxy.toString().equals(Service.class.getName() + " proxy"), "proxy Object methods");
        try {
            proxy.fail();
            throw new AssertionError("delegate exception swallowed");
        } catch (IOException error) {
            check(error == failure, "delegate exception unwrapped");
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
        }
        InvocationTargetException missingTarget = new InvocationTargetException(null);
        check(ShizukuHierarchyXml.invocationFailure(missingTarget) == missingTarget, "null target fallback");
    }

    public interface Service {
        String dumpWindowHierarchy(boolean compressed);
        String dumpWindowHierarchy(boolean compressed, int maxDepth);
        String echo(String value);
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
