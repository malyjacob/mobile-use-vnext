package com.mobileuse.vnext;

import android.content.Context;

/** 私有显示偏好，与系统通知频道及会话状态无关。 */
final class MessageBannerPreference {
    private static final String FILE = "message_banner_ui";
    private static final String ENABLED = "enabled";

    private MessageBannerPreference() {}

    static boolean isEnabled(Context context) {
        try {
            return context.getSharedPreferences(FILE, Context.MODE_PRIVATE).getBoolean(ENABLED, true);
        } catch (RuntimeException unavailable) {
            return false;
        }
    }

    static void setEnabled(Context context, boolean enabled) {
        context.getSharedPreferences(FILE, Context.MODE_PRIVATE).edit().putBoolean(ENABLED, enabled).apply();
    }
}
