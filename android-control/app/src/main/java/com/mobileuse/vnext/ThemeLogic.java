package com.mobileuse.vnext;

/**
 * 三态外观偏好的纯 Java 逻辑：把 {@code theme_mode} 的原始取值归一化为
 * {@link #SYSTEM}/{@link #LIGHT}/{@link #DARK}，并由系统深浅色解析出实际深色与否。
 *
 * <p>职责边界：不含 {@code SharedPreferences}、{@code Configuration} 或任何 Android 依赖；
 * Android 侧由 {@code ThemePreference} 负责读配置、写偏好并委托本类做判定，
 * 因此白名单与回退规则可在纯 JDK 环境直接单测。
 *
 * <p>白名单是精确匹配：只有 {@code system}/{@code light}/{@code dark} 三个原样取值被接受，
 * 大小写变体、带空白、空串、{@code null} 与任何其他历史脏值一律回退 {@code system}。
 * 不做 trim 后再匹配是刻意的：偏好写入方只写这三个值，带空白的取值只能说明写入路径被
 * 破坏，按非法值回退到跟随系统比"猜它想写什么"更安全。
 */
final class ThemeLogic {
    /** 跟随系统（默认）。 */
    static final String SYSTEM = "system";
    /** 固定浅色。 */
    static final String LIGHT = "light";
    /** 固定深色。 */
    static final String DARK = "dark";

    private ThemeLogic() {
    }

    /** 归一化为白名单取值；{@code null}、空串、空白与任何非白名单值都回退 {@link #SYSTEM}。 */
    static String normalize(String mode) {
        if (LIGHT.equals(mode)) {
            return LIGHT;
        }
        if (DARK.equals(mode)) {
            return DARK;
        }
        return SYSTEM;
    }

    /**
     * 解析最终是否为深色：{@code dark} 恒真，{@code light} 恒假，其余（含非法值与
     * {@code null}）跟随系统 {@code systemDark}。
     */
    static boolean resolveDark(String mode, boolean systemDark) {
        if (DARK.equals(mode)) {
            return true;
        }
        if (LIGHT.equals(mode)) {
            return false;
        }
        return systemDark;
    }

    /** 是否为白名单取值；供偏好写入前的显式校验复用，避免各调用方重复判空。 */
    static boolean isKnownMode(String mode) {
        return SYSTEM.equals(mode) || LIGHT.equals(mode) || DARK.equals(mode);
    }
}
