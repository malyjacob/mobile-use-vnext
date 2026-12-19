package android.view.accessibility;

import android.graphics.Rect;

public final class AccessibilityWindowInfo {
    public int display, regionMode;
    public int getId() { return 8; }
    public int getType() { return 1; }
    public int getLayer() { return 2; }
    public void getRegionInScreen(android.graphics.Region region) {
        if (regionMode < 0) throw new IllegalStateException();
        region.mode = regionMode;
    }
    public boolean released;
    public int getDisplayId() { return display; }
    public void getBoundsInScreen(Rect rect) { rect.set(0, 0, 1000, 1800); }
    public void recycle() { released = true; }
}
