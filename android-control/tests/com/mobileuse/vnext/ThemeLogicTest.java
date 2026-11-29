package com.mobileuse.vnext;

/** Pure JVM checks for the three-state theme preference logic: whitelist and dark resolution. */
public final class ThemeLogicTest {
    public static void main(String[] args) {
        whitelistIsAccepted();
        invalidValuesFallBackToSystem();
        resolveDarkCoversEveryCombination();
        System.out.println("ThemeLogicTest passed");
    }

    private static void whitelistIsAccepted() {
        check(ThemeLogic.SYSTEM.equals("system"), "system constant");
        check(ThemeLogic.LIGHT.equals("light"), "light constant");
        check(ThemeLogic.DARK.equals("dark"), "dark constant");
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize("system")), "system normalizes to itself");
        check(ThemeLogic.LIGHT.equals(ThemeLogic.normalize("light")), "light normalizes to itself");
        check(ThemeLogic.DARK.equals(ThemeLogic.normalize("dark")), "dark normalizes to itself");
        check(ThemeLogic.isKnownMode("system"), "system is a known mode");
        check(ThemeLogic.isKnownMode("light"), "light is a known mode");
        check(ThemeLogic.isKnownMode("dark"), "dark is a known mode");
    }

    private static void invalidValuesFallBackToSystem() {
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize(null)), "null falls back to system");
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize("")), "empty string falls back to system");
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize("   ")), "blank falls back to system");
        // 白名单是精确匹配：带空白的取值属于写入路径被破坏，不 trim 后猜测意图。
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize(" Light ")), "padded light is invalid");
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize("\tdark\n")), "padded dark is invalid");
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize("Dark")), "case variant is invalid");
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize("SYSTEM")), "upper system is invalid");
        check(ThemeLogic.SYSTEM.equals(ThemeLogic.normalize("auto")), "unknown value is invalid");
        check(!ThemeLogic.isKnownMode(null), "null is not a known mode");
        check(!ThemeLogic.isKnownMode(" Light "), "padded light is not a known mode");
        check(!ThemeLogic.isKnownMode("auto"), "auto is not a known mode");
    }

    private static void resolveDarkCoversEveryCombination() {
        check(ThemeLogic.resolveDark("dark", false), "dark stays dark when system is light");
        check(ThemeLogic.resolveDark("dark", true), "dark stays dark when system is dark");
        check(!ThemeLogic.resolveDark("light", false), "light stays light when system is light");
        check(!ThemeLogic.resolveDark("light", true), "light stays light when system is dark");
        check(!ThemeLogic.resolveDark("system", false), "system follows a light system");
        check(ThemeLogic.resolveDark("system", true), "system follows a dark system");
        check(!ThemeLogic.resolveDark(null, false), "null follows a light system");
        check(ThemeLogic.resolveDark(null, true), "null follows a dark system");
        check(ThemeLogic.resolveDark("bogus", true), "unknown value follows a dark system");
        check(!ThemeLogic.resolveDark("bogus", false), "unknown value follows a light system");
        // 非法（带空白/大小写变体）一律按「跟随系统」处理，不能猜成固定深浅色。
        check(ThemeLogic.resolveDark(" Light ", true), "padded light follows a dark system");
        check(!ThemeLogic.resolveDark("DARK", false), "uppercase dark follows a light system");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
