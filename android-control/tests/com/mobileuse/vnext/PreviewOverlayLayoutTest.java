package com.mobileuse.vnext;

import java.io.File;
import javax.xml.parsers.DocumentBuilderFactory;
import org.w3c.dom.Document;
import org.w3c.dom.Element;
import org.w3c.dom.Node;

/**
 * Structural guard for the floating preview header: the one-tap stop and the close button
 * must keep an explicit horizontal gap so a reach for close cannot land on stop.
 */
public final class PreviewOverlayLayoutTest {
    private static final String ANDROID = "http://schemas.android.com/apk/res/android";
    private static final int MIN_GAP_DP = 8;

    public static void main(String[] args) throws Exception {
        File res = locateRes();
        Document layout = parse(new File(res, "layout/overlay_preview.xml"));
        Element topbar = byId(layout, "preview_topbar");
        check(topbar != null, "preview_topbar exists");
        Element stop = byId(layout, "preview_stop");
        Element close = byId(layout, "preview_close");
        check(stop != null, "preview_stop exists");
        check(close != null, "preview_close exists");
        check(stop.getParentNode() == topbar && close.getParentNode() == topbar,
                "stop and close are direct children of preview_topbar");
        check(nextElementSibling(stop) == close, "close remains the element right after stop");
        check(lastElementChild(topbar) == close, "close stays the rightmost header control");
        int gap = dp(stop, "layout_marginEnd") + dp(close, "layout_marginStart");
        check(gap >= MIN_GAP_DP,
                "stop/close horizontal gap >= " + MIN_GAP_DP + "dp, actual " + gap + "dp");
        System.out.println("PreviewOverlayLayoutTest passed");
    }

    private static File locateRes() {
        String root = System.getProperty("mobileuse.androidRes");
        if (root == null || root.isEmpty()) {
            throw new IllegalStateException("mobileuse.androidRes system property is required");
        }
        File res = new File(root);
        if (!res.isDirectory()) {
            throw new IllegalStateException("android res directory is missing: " + res);
        }
        return res;
    }

    private static Document parse(File file) throws Exception {
        DocumentBuilderFactory factory = DocumentBuilderFactory.newInstance();
        factory.setNamespaceAware(true);
        factory.setFeature("http://apache.org/xml/features/disallow-doctype-decl", true);
        return factory.newDocumentBuilder().parse(file);
    }

    private static Element byId(Document document, String id) {
        Node found = document.getElementById(id);
        if (found instanceof Element) return (Element) found;
        for (Node node = document.getDocumentElement(); node != null; node = nextNode(node)) {
            if (node instanceof Element
                    && ("@+id/" + id).equals(((Element) node).getAttributeNS(ANDROID, "id"))) {
                return (Element) node;
            }
        }
        return null;
    }

    private static Node nextNode(Node node) {
        if (node.getFirstChild() != null) return node.getFirstChild();
        while (node != null && node.getNextSibling() == null) node = node.getParentNode();
        return node == null ? null : node.getNextSibling();
    }

    private static Element nextElementSibling(Element element) {
        for (Node node = element.getNextSibling(); node != null; node = node.getNextSibling()) {
            if (node instanceof Element) return (Element) node;
        }
        return null;
    }

    private static Element lastElementChild(Element element) {
        for (Node node = element.getLastChild(); node != null; node = node.getPreviousSibling()) {
            if (node instanceof Element) return (Element) node;
        }
        return null;
    }

    private static int dp(Element element, String attribute) {
        String value = element.getAttributeNS(ANDROID, attribute);
        if (value.isEmpty()) return 0;
        if (!value.endsWith("dp")) {
            throw new IllegalStateException(attribute + " must be a literal dp value, got: " + value);
        }
        return Integer.parseInt(value.substring(0, value.length() - 2));
    }

    private static void check(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }
}
