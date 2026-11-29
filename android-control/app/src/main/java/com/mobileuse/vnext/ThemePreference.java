package com.mobileuse.vnext;

import android.content.Context;
import android.content.SharedPreferences;
import android.content.res.Configuration;

/**
 * 主屏控制界面的三态外观偏好（跟随系统 / 浅色 / 深色）。
 * 只读写私有 {@code SharedPreferences("control_ui")} 的单一键 {@code theme_mode}；
 * 不写入 {@code control-lifecycle} 或 {@code overlay_ui}，不参与会话授权、同步请求、
 * 消息正文或任何服务事实，也不上报服务。白名单归一化与深浅色解析委托纯 Java
 * {@link ThemeLogic}，便于 JVM 单测覆盖。
 */
final class ThemePreference {
    static final String STORE = "control_ui";
    static final String KEY_THEME_MODE = "theme_mode";

    private ThemePreference() {
    }

    /** 读取归一化后的主题偏好；非法或缺失值回退 {@code system}。 */
    static String read(Context context) {
        SharedPreferences preferences = context.getSharedPreferences(STORE, Context.MODE_PRIVATE);
        return ThemeLogic.normalize(preferences.getString(KEY_THEME_MODE, ThemeLogic.SYSTEM));
    }

    /** 写入白名单归一化后的主题偏好；非法输入落为 {@code system}。 */
    static void write(Context context, String mode) {
        context.getSharedPreferences(STORE, Context.MODE_PRIVATE).edit()
                .putString(KEY_THEME_MODE, ThemeLogic.normalize(mode)).apply();
    }

    /** 按当前生效资源配置解析是否使用深色。 */
    static boolean isDark(Context context) {
        return isDark(context, null);
    }

    /**
     * 按显式配置解析是否使用深色；{@code configuration} 为 {@code null} 时读取当前资源配置。
     * 配置变更回调必须传入新配置，避免在旧 {@code Configuration} 上取值。
     */
    static boolean isDark(Context context, Configuration configuration) {
        Configuration effective = configuration != null
                ? configuration : context.getResources().getConfiguration();
        return ThemeLogic.resolveDark(read(context), isSystemDark(effective));
    }

    /** 系统是否处于深色（仅看 {@code uiMode} 位，不含用户三态偏好）；{@code null} 视为非深色。 */
    static boolean isSystemDark(Configuration configuration) {
        return configuration != null
                && (configuration.uiMode & Configuration.UI_MODE_NIGHT_MASK)
                == Configuration.UI_MODE_NIGHT_YES;
    }
}
