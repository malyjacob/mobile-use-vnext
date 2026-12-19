package com.mobileuse.vnext.shizuku;

import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction;
import android.view.accessibility.AccessibilityWindowInfo;

import java.lang.reflect.Constructor;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.Collections;

public final class AndroidNodeAdapterTest {
    private static void check(boolean ok, String label) {
        if (!ok) throw new AssertionError(label);
    }

    @SuppressWarnings("unchecked")
    private static String dump(AccessibilityNodeInfo root) throws Exception {
        ShizukuHierarchyXml.WindowMetaCache cache = new ShizukuHierarchyXml.WindowMetaCache();
        cache.put(8, new ShizukuHierarchyXml.WindowMeta(47, new int[]{0, 0, 1000, 1800}));
        Constructor<?> ctor = Class.forName(ShizukuHierarchyDumper.class.getName()
                + "$AndroidNodeAdapter").getDeclaredConstructors()[0];
        ctor.setAccessible(true);
        ShizukuHierarchyXml.NodeAdapter<AccessibilityNodeInfo> adapter =
                (ShizukuHierarchyXml.NodeAdapter<AccessibilityNodeInfo>) ctor.newInstance(cache, null);
        return ShizukuHierarchyXml.dumpHierarchy(0, 1000, 1800, 50,
                Collections.singletonList(root), adapter);
    }

    public static final class Layout {
        final StringBuilder calls;
        final String name;
        boolean fail;
        Layout(StringBuilder calls, String name) { this.calls = calls; this.name = name; }
        public void set(boolean value) {
            calls.append(name).append(value ? "1" : "0");
            if (fail) throw new IllegalStateException("setter");
        }
        public void idle() { calls.append("i"); }
    }

    private static void layout() throws Throwable {
        StringBuilder calls = new StringBuilder();
        Layout wrapper = new Layout(calls, "w");
        Layout device = new Layout(calls, "d");
        java.lang.reflect.Method set = Layout.class.getMethod("set", boolean.class);
        java.lang.reflect.Method idle = Layout.class.getMethod("idle");
        for (boolean value : new boolean[]{true, false, false}) {
            ShizukuHierarchyDumper.applyLayoutAndWait(value, wrapper, set, device, set, idle);
        }
        check("w1d1iw0d0iw0d0i".equals(calls.toString()), "both setters before idle");
        device.fail = true;
        try {
            ShizukuHierarchyDumper.applyLayoutAndWait(false, wrapper, set, device, set, idle);
            throw new AssertionError("ignored setter failure");
        } catch (IllegalStateException expected) {
            check(calls.toString().endsWith("w0d0"), "idle on failed setup");
        }
    }

    private static final class SpanText implements android.text.Spanned {
        int reads;
        public int length() { return 1; }
        public char charAt(int i) { return 'x'; }
        public CharSequence subSequence(int a, int b) { return "x".subSequence(a, b); }
        @SuppressWarnings("unchecked")
        public <T> T[] getSpans(int a, int b, Class<T> kind) {
            reads++;
            check(a == 0 && b == 1 && kind == android.text.style.ClickableSpan.class, "span type");
            return (T[]) new android.text.style.ClickableSpan[]{new android.text.style.ClickableSpan()};
        }
    }

    private static void hints() throws Exception {
        for (int k = 0; k <= 13; k++) {
            AccessibilityNodeInfo node = new AccessibilityNodeInfo();
            node.hints = 1 << k;
            if (k == 13) node.children.add(null);
            if (k == 9) node.actions.add(new AccessibilityAction(32));
            if (k == 7) node.description = new SpanText();
            String xml = dump(node);
            check(xml.contains(String.format(java.util.Locale.ROOT, "tap-hints=\"%04x\"", node.hints)),
                    "hint bit " + k);
            check(!xml.contains("private ") && xml.contains("a11y-click=\"false\"")
                    && node.actionsRead == 1 && node.childrenRead == (k == 13 ? 1 : 0), "single pass");
        }
        AccessibilityNodeInfo invisible = new AccessibilityNodeInfo();
        invisible.visible = false;
        AccessibilityNodeInfo root = new AccessibilityNodeInfo();
        root.children.add(invisible);
        check(dump(root).contains("tap-hints=\"0000\"") && invisible.recycled
                && invisible.actionsRead == 0 && root.childrenRead == 1, "hidden slot");
        root.children.clear();
        root.actions.add(new AccessibilityAction(17));
        root.actions.add(new AccessibilityAction(48));
        root.actions.add(new AccessibilityAction(1));
        check(dump(root).contains("a11y-click=\"false\""), "bitwise false positive");
        root.actions.add(null);
        check(!dump(root).contains("a11y-click"), "incomplete list is unknown");
        root.actions.add(new AccessibilityAction(16));
        root.actions.add(new AccessibilityAction(16));
        String positive = dump(root);
        check(positive.contains("a11y-click=\"true\"") && !positive.contains("tap-hints"),
                "preserve exact click");
        root.actions.remove(null);
        root.failHints = true;
        positive = dump(root);
        check(positive.contains("a11y-click=\"true\"") && !positive.contains("tap-hints"), "hints failure");
        root.failHints = false;
        root.failActions = true;
        check(!dump(root).contains("a11y-click"), "action failure");
        root.failActions = false;
        root.password = true;
        SpanText secret = new SpanText();
        root.text = secret;
        check(!dump(root).contains("tap-hints") && secret.reads == 0, "protected span access");
        root.cancel = true;
        try {
            dump(root);
            throw new AssertionError("swallowed cancellation");
        } catch (android.os.OperationCanceledException expected) { }
        AccessibilityWindowInfo window = new AccessibilityWindowInfo();
        for (int mode : new int[]{-1, 0, 1, 2}) {
            window.regionMode = mode;
            ShizukuHierarchyEvidence.WindowRecord record = ShizukuHierarchyDumper.recordOf(window, "fixture");
            check(record.regionRead == (mode > 0) && record.rect == (mode != 2), "region source");
        }
    }

    public static void main(String[] args) throws Throwable {
        layout();
        hints();
        AccessibilityNodeInfo root = new AccessibilityNodeInfo();
        AccessibilityNodeInfo parent = new AccessibilityNodeInfo();
        AccessibilityNodeInfo child = new AccessibilityNodeInfo();
        child.text = "item";
        child.className = "android.widget.TextView";
        root.children.add(parent);
        parent.children.add(child);
        parent.clickable = true;
        dump(root);
        check(parent.reads == 0, "window 8 cache hit must not call getWindow");
        parent.windowId = 9;
        String unknown = dump(root);
        check(parent.reads == 1, "uncached window read count");
        check(!unknown.contains("display-id=\"0\""), "unknown window must not be labelled display zero");
        check(unknown.contains("window-meta-missing=\"true\""), "missing window provenance");
        parent.window = new AccessibilityWindowInfo();
        check(dump(root).contains("display-id=\"0\""), "explicit primary must survive");
        check(parent.window.released, "window must be recycled");
        parent.windowId = 8;
        parent.clickable = false;
        parent.actions.add(new AccessibilityAction(16));
        String xml = dump(root);
        check(xml.contains("a11y-click=\"true\"") && !xml.contains("clickable=\"true\""),
                "declared action must not overwrite clickable");
        Files.write(Paths.get(args[0]), xml.getBytes(StandardCharsets.UTF_8));
        System.out.println("AndroidNodeAdapterTest PASS");
    }
}
