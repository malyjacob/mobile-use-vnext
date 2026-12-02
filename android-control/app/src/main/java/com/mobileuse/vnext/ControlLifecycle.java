package com.mobileuse.vnext;

import android.content.Context;
import android.content.SharedPreferences;

/**
 * 后台生命周期偏好的唯一持久化入口：{@link MainActivity} 在拉起前台服务前同步
 * {@code commit()}，{@link ControlService} 在 {@code onCreate}/{@code onStartCommand} 读取。
 * 名称与键只在这里定义，避免 Activity 与 Service 各写一份字面量而漂移。
 *
 * <p>{@code apply()} 的异步落盘会在“提交后立即拉起服务”的场景里产生竞态：Service 可能先
 * 读到旧的 {@code false} 而直接 {@code stopSelf()}，因此这里只提供同步 {@code commit()}。
 */
final class ControlLifecycle {
    static final String PREFERENCES = "control-lifecycle";
    static final String BACKGROUND_WANTED = "background_wanted";

    private ControlLifecycle() {
    }

    /** 同步写入 {@code background_wanted}；返回是否确实落盘。 */
    static boolean commitBackgroundWanted(Context context, boolean wanted) {
        SharedPreferences preferences = context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE);
        return preferences.edit().putBoolean(BACKGROUND_WANTED, wanted).commit();
    }

    /** Service 启动/重建时读取的唯一判据；缺失按未请求后台处理。 */
    static boolean readBackgroundWanted(Context context) {
        return context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)
                .getBoolean(BACKGROUND_WANTED, false);
    }
}