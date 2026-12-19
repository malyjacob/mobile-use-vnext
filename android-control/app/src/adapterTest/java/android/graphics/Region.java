package android.graphics;

public final class Region {
    public int mode;
    public boolean isEmpty() { return mode == 0; }
    public boolean isRect() { return mode == 1; }
    public Rect getBounds() {
        Rect r = new Rect();
        r.set(20, 40, 780, 1200);
        return r;
    }
}
