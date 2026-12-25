package com.mobileuse.vnext;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.Arrays;
import javax.xml.parsers.DocumentBuilderFactory;
import org.w3c.dom.Document;
import org.w3c.dom.Element;
import org.w3c.dom.Node;

/**
 * Structural guard for the floating preview header, dual-layout {@code PreviewHudView} z-order,
 * {@code PreviewCanvas.replaceCanvas()} index preservation, and zero-leak checks
 * on {@code ControlState} / {@code UiSnapshotCodec}.
 */
public final class PreviewOverlayLayoutTest {
    private static final String ANDROID = "http://schemas.android.com/apk/res/android";
    private static final int MIN_GAP_DP = 8;

    public static void main(String[] args) throws Exception {
        File res = locateRes();
        checkOverlayHeaderAndHudZOrder(res);
        checkActivityHudZOrder(res);
        checkReplaceCanvasPreservesIndex(res);
        checkStandbyDelivery(res);
        checkZeroHudLeakInControlStateAndUiSnapshot(res);
        System.out.println("PreviewOverlayLayoutTest passed");
    }

    private static void checkOverlayHeaderAndHudZOrder(File res) throws Exception {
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

        Element frame = byId(layout, "preview_canvas_frame");
        Element canvas = byId(layout, "preview_canvas");
        Element hud = byId(layout, "preview_hud_view");
        Element sizeHint = byId(layout, "preview_size_hint");
        Element resizeHandle = byId(layout, "preview_resize_handle");
        check(frame != null && canvas != null && hud != null && sizeHint != null && resizeHandle != null,
                "overlay canvas frame, texture, hud, hint, and handle all exist");
        check(hud.getParentNode() == frame && canvas.getParentNode() == frame
                && sizeHint.getParentNode() == frame && resizeHandle.getParentNode() == frame,
                "overlay hud shares preview_canvas_frame with canvas/hint/handle");
        check("com.mobileuse.vnext.PreviewHudView".equals(hud.getTagName()),
                "preview_hud_view uses PreviewHudView");
        int canvasIdx = elementIndex(frame, canvas);
        int hudIdx = elementIndex(frame, hud);
        int hintIdx = elementIndex(frame, sizeHint);
        int handleIdx = elementIndex(frame, resizeHandle);
        int standbyIdx = checkStandby(layout, frame, "preview_standby");
        check(canvasIdx >= 0 && canvasIdx < hudIdx && hudIdx < standbyIdx
                && standbyIdx < hintIdx && standbyIdx < handleIdx,
                "overlay z-order must be canvas < hud < standby < size_hint & resize_handle");
        check("false".equals(hud.getAttributeNS(ANDROID, "clickable"))
                && "false".equals(hud.getAttributeNS(ANDROID, "focusable"))
                && "no".equals(hud.getAttributeNS(ANDROID, "importantForAccessibility")),
                "overlay hud must be non-interactive and excluded from accessibility");
    }

    private static void checkActivityHudZOrder(File res) throws Exception {
        Document layout = parse(new File(res, "layout/activity_virtual_display_preview.xml"));
        Element frame = byId(layout, "preview_activity_canvas_frame");
        Element canvas = byId(layout, "preview_activity_canvas");
        Element hud = byId(layout, "preview_activity_hud_view");
        check(frame != null && canvas != null && hud != null,
                "activity canvas frame, texture, and hud all exist");
        check(canvas.getParentNode() == frame && hud.getParentNode() == frame,
                "activity hud shares preview_activity_canvas_frame with canvas");
        check("com.mobileuse.vnext.PreviewHudView".equals(hud.getTagName()),
                "preview_activity_hud_view uses PreviewHudView");
        int canvasIdx = elementIndex(frame, canvas);
        int hudIdx = elementIndex(frame, hud);
        int standbyIdx = checkStandby(layout, frame, "preview_activity_standby");
        check(canvasIdx >= 0 && canvasIdx < hudIdx && hudIdx < standbyIdx,
                "activity z-order must place hud and standby above TextureView");
        check("false".equals(hud.getAttributeNS(ANDROID, "clickable"))
                && "false".equals(hud.getAttributeNS(ANDROID, "focusable"))
                && "no".equals(hud.getAttributeNS(ANDROID, "importantForAccessibility")),
                "activity hud must be non-interactive and excluded from accessibility");
    }

    private static int checkStandby(Document layout, Element frame, String id) {
        Element cover = byId(layout, id);
        check(cover != null && cover.getParentNode() == frame, id + " must be inside the canvas");
        check("com.mobileuse.vnext.PreviewStandbyView".equals(cover.getTagName())
                && "match_parent".equals(cover.getAttributeNS(ANDROID, "layout_width"))
                && "match_parent".equals(cover.getAttributeNS(ANDROID, "layout_height"))
                && !cover.hasAttributeNS(ANDROID, "visibility")
                && "false".equals(cover.getAttributeNS(ANDROID, "clickable"))
                && "false".equals(cover.getAttributeNS(ANDROID, "focusable")),
                "standby starts visible, covers canvas, and accepts no touches");
        return elementIndex(frame, cover);
    }

    private static void checkStandbyDelivery(File res) throws IOException {
        File source = new File(res, "../java/com/mobileuse/vnext");
        String canvas = readUtf8(new File(source, "PreviewCanvas.java"));
        String refresh = canvas.substring(canvas.indexOf("private void refresh()"),
                canvas.indexOf("private void replaceCanvas("));
        check(refresh.indexOf("standby.show(") == refresh.lastIndexOf("standby.show(")
                        && refresh.contains("standby.show(stage,"),
                "a new empty watermark must not interpose preparing and replay the entry animation");
        String cover = readUtf8(new File(source, "PreviewStandbyView.java"));
        check(!cover.contains("ObjectAnimator") && !cover.contains("ValueAnimator.INFINITE")
                        && cover.contains("postDelayed(") && cover.contains("removeCallbacks("),
                "standby cursor must use a cancellable timer instead of display-rate animation");
    }

    private static void checkReplaceCanvasPreservesIndex(File res) throws IOException {
        File javaFile = new File(res, "../java/com/mobileuse/vnext/PreviewCanvas.java");
        String source = readUtf8(javaFile);
        int start = source.indexOf("private void replaceCanvas(");
        check(start >= 0, "replaceCanvas method exists");
        int end = source.indexOf("private void clearSink()", start);
        check(end > start, "replaceCanvas method boundary found");
        String body = source.substring(start, end);
        int idxLookup = body.indexOf("indexOfChild(oldCanvas)");
        int removeCall = body.indexOf("removeView(oldCanvas)");
        int addAtIndex = body.indexOf("addView(canvas, index >= 0 ? index : 0");
        check(idxLookup >= 0 && removeCall > idxLookup && addAtIndex > removeCall,
                "replaceCanvas must capture indexOfChild(oldCanvas) before removeView and re-insert at index");
    }

    private static void checkZeroHudLeakInControlStateAndUiSnapshot(File res) throws IOException {
        for (String name : Arrays.asList("ControlState.java", "UiSnapshotMapper.java", "UiSnapshotCodec.java")) {
            File file = new File(res, "../java/com/mobileuse/vnext/" + name);
            String source = readUtf8(file).toLowerCase();
            check(!source.contains("preview_hud") && !source.contains("previewhud"),
                    name + " must not reference preview_hud or PreviewHud");
            check(!source.contains("preview_content") && !source.contains("previewcontent"),
                    name + " must not reference preview content");
        }
        UiSnapshotCodec.Input input = new UiSnapshotCodec.Input();
        input.appVersion = "0.86.0";
        input.contractVersion = "62";
        input.connected = true;
        input.fresh = true;
        input.selectedMode = "virtual";
        input.selectedModeLabel = "虚拟屏";
        input.modeReady = true;
        input.primaryText = "运行中";
        input.heroSubline = "虚拟屏";
        input.serviceInstanceId = "11111111-1111-4111-8111-111111111111";
        String json = UiSnapshotCodec.snapshotJson(input).toLowerCase();
        String summary = UiSnapshotCodec.runtimeSummary(input).toLowerCase();
        check(!json.contains("preview_hud") && !json.contains("previewhud") && !json.contains("target_rect"),
                "UiSnapshotCodec.snapshotJson contains zero HUD fields");
        check(!summary.contains("preview_hud") && !summary.contains("previewhud") && !summary.contains("target_rect"),
                "UiSnapshotCodec.runtimeSummary contains zero HUD fields");
    }

    private static String readUtf8(File file) throws IOException {
        check(file.isFile(), "required source exists: " + file);
        return new String(Files.readAllBytes(file.toPath()), StandardCharsets.UTF_8);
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

    private static int elementIndex(Element parent, Element target) {
        int index = 0;
        for (Node node = parent.getFirstChild(); node != null; node = node.getNextSibling()) {
            if (node instanceof Element) {
                if (node == target) return index;
                index++;
            }
        }
        return -1;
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
