package com.mobileuse.vnext;

/** Presentation only. An idle UI sample can never grant installation. */
final class UpdatePolicy {
    static final long DAY = 86400000L;
    static final long SETTLE = 2000L;
    long checked, shown;
    int shownCode, skipped;
    boolean auto = true, completionDue;
    private long idleSince = -1;

    static boolean due(long now, long last) {
        return last == 0 || now >= last && now - last >= DAY;
    }

    boolean normalizeClock(long now) {
        boolean reset = now < checked || now < shown;
        if (now < checked) checked = now;
        if (now < shown) shown = now;
        return reset;
    }

    boolean discover(int code, long now) {
        return auto && skipped != code && (code != shownCode || due(now, shown));
    }

    void interrupted() { idleSince = -1; }

    long remaining(boolean eligible, long now) {
        if (!completionDue || !eligible) {
            interrupted();
            return -1;
        }
        if (idleSince < 0) idleSince = now;
        return Math.max(0, SETTLE - (now - idleSince));
    }
}
