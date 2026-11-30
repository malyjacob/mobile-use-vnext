package com.mobileuse.vnext;

import android.content.Context;
import android.content.SharedPreferences;

/**
 * 虚拟屏实时预览的独立本机 UI 偏好：悬浮窗总开关、小窗宽度与归一化位置。
 *
 * <p>只读写私有 {@code SharedPreferences("preview_ui", MODE_PRIVATE)} 的四个键，
 * 不触碰 {@code overlay_ui}、{@code control_ui}、{@code control-lifecycle}、
 * {@code messages.json} 或任何网络请求；不参与会话授权、服务事实与同步请求。
 * 读取时缺失或类型错误的键安全回落默认值，宽度与位置写回前经 {@link PreviewLogic}
 * 归一化，避免旧数据或手工改库的脏值流到窗口布局。
 *
 * <p>本类所有方法都在控制 App 主线程（Activity/服务）调用：首次读取可能加载偏好文件，
 * 写入统一用 {@link SharedPreferences.Editor#apply()} 异步落盘，不做跨线程同步。
 */
final class PreviewPreference {
    /** 独立偏好文件名；与 {@code overlay_ui}/{@code control_ui} 互不影响。 */
    static final String FILE = "preview_ui";
    /** 持久化总开关。 */
    static final String KEY_ENABLED = "enabled";
    /** 小窗画布宽度（dp）。 */
    static final String KEY_WIDTH_DP = "width_dp";
    /** 归一化横坐标。 */
    static final String KEY_X = "x";
    /** 归一化纵坐标。 */
    static final String KEY_Y = "y";

    private PreviewPreference() {
    }

    /** 读取总开关；缺失、类型错误默认 {@code false}（首次升级后不自动弹窗）。 */
    static boolean isEnabled(Context context) {
        return readBoolean(preferences(context), KEY_ENABLED, false);
    }

    /** 写入总开关；只影响本机悬浮窗显隐，不直接改变服务会话或模式。 */
    static void setEnabled(Context context, boolean enabled) {
        preferences(context).edit().putBoolean(KEY_ENABLED, enabled).apply();
    }

    /** 读取小窗宽度；缺失、类型错误或越界值都归一化到 {@code [96, 280]} dp。 */
    static int widthDp(Context context) {
        return PreviewLogic.normalizeWidthDp(
                readInt(preferences(context), KEY_WIDTH_DP, PreviewLogic.DEFAULT_WIDTH_DP));
    }

    /** 写入归一化后的小窗宽度；非法输入不会污染偏好。 */
    static void setWidthDp(Context context, int widthDp) {
        preferences(context).edit()
                .putInt(KEY_WIDTH_DP, PreviewLogic.normalizeWidthDp(widthDp))
                .apply();
    }

    /** 读取归一化横坐标；缺失、类型错误或越界值都钳位到 {@code [0, 1]}。 */
    static float positionX(Context context) {
        return PreviewLogic.clampNormalized(
                readFloat(preferences(context), KEY_X, PreviewLogic.DEFAULT_X));
    }

    /** 读取归一化纵坐标；缺失、类型错误或越界值都钳位到 {@code [0, 1]}。 */
    static float positionY(Context context) {
        return PreviewLogic.clampNormalized(
                readFloat(preferences(context), KEY_Y, PreviewLogic.DEFAULT_Y));
    }

    /** 一次写入归一化后的横纵坐标，避免两次 apply 产生中间态。 */
    static void setPosition(Context context, float x, float y) {
        preferences(context).edit()
                .putFloat(KEY_X, PreviewLogic.clampNormalized(x))
                .putFloat(KEY_Y, PreviewLogic.clampNormalized(y))
                .apply();
    }

    /** 唯一偏好入口；固定 {@code MODE_PRIVATE}，不读写其他文件名。 */
    private static SharedPreferences preferences(Context context) {
        return context.getSharedPreferences(FILE, Context.MODE_PRIVATE);
    }

    /** 类型错误（例如被旧版本或外部工具写成字符串）时安全回落，不把异常抛到主线程。 */
    private static boolean readBoolean(SharedPreferences preferences, String key,
            boolean fallback) {
        try {
            return preferences.getBoolean(key, fallback);
        } catch (ClassCastException e) {
            return fallback;
        }
    }

    /** 类型错误（例如被写成布尔或字符串）时安全回落默认宽度，交调用方归一化。 */
    private static int readInt(SharedPreferences preferences, String key, int fallback) {
        try {
            return preferences.getInt(key, fallback);
        } catch (ClassCastException e) {
            return fallback;
        }
    }

    /** 类型错误（例如被写成整数或字符串）时安全回落默认位置，交调用方钳位。 */
    private static float readFloat(SharedPreferences preferences, String key, float fallback) {
        try {
            return preferences.getFloat(key, fallback);
        } catch (ClassCastException e) {
            return fallback;
        }
    }
}