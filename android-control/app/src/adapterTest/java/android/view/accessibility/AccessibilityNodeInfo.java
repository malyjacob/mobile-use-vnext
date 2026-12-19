package android.view.accessibility;

import android.graphics.Rect;

import java.util.ArrayList;
import java.util.List;

/** Minimal data-only nodes for AndroidNodeAdapterTest. No automation or UI. */
public final class AccessibilityNodeInfo {
    public int windowId = 8, reads, actionsRead, childrenRead, hints;
    public boolean password, cancel, clickable, failActions, failHints, visible = true, recycled;
    public AccessibilityWindowInfo window;
    public CharSequence text = "", description = "";
    public String className = "android.view.View";
    public final List<AccessibilityNodeInfo> children = new ArrayList<>();
    public final List<AccessibilityAction> actions = new ArrayList<>();

    public static final class AccessibilityAction {
        public static final AccessibilityAction ACTION_CONTEXT_CLICK = new AccessibilityAction(16908348);
        private final int id;
        public AccessibilityAction(int id) { this.id = id; }
        public int getId() { return id; }
        public CharSequence getLabel() { throw new AssertionError("labels must not be read"); }
    }
    public static final class RangeInfo {
        public float getCurrent() { return 1; }
    }
    public static final class TouchDelegateInfo {}

    public List<AccessibilityAction> getActionList() {
        actionsRead++;
        if (cancel) throw new android.os.OperationCanceledException();
        if (failActions) throw new IllegalStateException();
        return actions;
    }
    public boolean isImportantForAccessibility() {
        if (failHints) throw new IllegalStateException();
        return (hints & 1) != 0;
    }
    public boolean isContextClickable() { return (hints & 2) != 0; }
    public boolean isScreenReaderFocusable() { return (hints & 4) != 0; }
    public boolean isHeading() { return (hints & 8) != 0; }
    public CharSequence getPaneTitle() { return (hints & 16) == 0 ? null : "private title"; }
    public int getLiveRegion() { return (hints & 32) == 0 ? 0 : 1; }
    public RangeInfo getRangeInfo() { return (hints & 64) == 0 ? null : new RangeInfo(); }
    public TouchDelegateInfo getTouchDelegateInfo() {
        return (hints & 256) == 0 ? null : new TouchDelegateInfo();
    }
    public CharSequence getStateDescription() { return (hints & 1024) == 0 ? null : "private state"; }
    public CharSequence getTooltipText() { return (hints & 2048) == 0 ? null : "private tooltip"; }
    public CharSequence getHintText() { return (hints & 4096) == 0 ? null : "hint"; }
    public CharSequence getText() { return text; }
    public CharSequence getContentDescription() { return description; }
    public CharSequence getPackageName() { return "fixture"; }
    public CharSequence getClassName() { return className; }
    public String getViewIdResourceName() { return ""; }
    public int getChildCount() { return children.size(); }
    public AccessibilityNodeInfo getChild(int position) { childrenRead++; return children.get(position); }
    public int getWindowId() { return windowId; }
    public AccessibilityWindowInfo getWindow() { reads++; return window; }
    public int getDrawingOrder() { return 0; }
    public void getBoundsInScreen(Rect rect) { rect.set(0, 0, 200, 200); }
    public boolean isCheckable() { return false; }
    public boolean isChecked() { return false; }
    public boolean isClickable() { return clickable; }
    public boolean isEnabled() { return true; }
    public boolean isFocusable() { return false; }
    public boolean isFocused() { return false; }
    public boolean isScrollable() { return false; }
    public boolean isLongClickable() { return false; }
    public boolean isPassword() { return password; }
    public boolean isSelected() { return false; }
    public boolean isVisibleToUser() { return visible; }
    public boolean isEditable() { return false; }
    public void recycle() { recycled = true; }
}
