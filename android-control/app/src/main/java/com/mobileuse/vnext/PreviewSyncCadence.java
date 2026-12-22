package com.mobileuse.vnext;

/**
 * 预览可见时的自适应同步节拍、80ms 尾沿合并输入唤醒与常驻通知文案去重规则。
 * 纯 Java，无 {@code android.*} 依赖，可在宿主 JDK 直接单测。
 */
final class PreviewSyncCadence {
    static final long ACTIVE_INTERVAL_MS = 250L;
    static final long IDLE_INTERVAL_MS = 1000L;
    static final long WAKE_THROTTLE_MS = 80L;
    static final long POST_DISPATCH_DELAY_MS = 40L;

    private PreviewSyncCadence() {
    }

    static long syncIntervalMs(boolean foreground, boolean destroyed, boolean stopPending,
            boolean controlFresh, boolean previewVisible,
            boolean activeVirtualSession, boolean powerInteractive) {
        if (foreground && !destroyed && !stopPending
                && controlFresh && previewVisible
                && activeVirtualSession && powerInteractive) {
            return ACTIVE_INTERVAL_MS;
        }
        return IDLE_INTERVAL_MS;
    }

    static boolean shouldRescheduleForFastCadence(long previousIntervalMs, long nextIntervalMs) {
        return previousIntervalMs > ACTIVE_INTERVAL_MS && nextIntervalMs == ACTIVE_INTERVAL_MS;
    }

    /**
     * 计算下一次输入唤醒的目标时刻（{@code elapsedRealtime} 毫秒）：
     * <ul>
     *   <li>前置唤醒：距上次唤醒 {@code >= 80ms} 立即执行（返回 {@code nowMs}），
     *       否则合并推迟至 {@code lastWakeMs + 80ms}。</li>
     *   <li>后置补拍：目标为 {@code max(nowMs + 40ms, lastWakeMs + 80ms)}，
     *       节流窗内推迟而不丢弃。</li>
     * </ul>
     */
    static long wakeTargetTimeMs(long nowMs, long lastWakeMs, boolean hasLastWake, boolean postDispatch) {
        if (!postDispatch) {
            if (!hasLastWake || nowMs - lastWakeMs >= WAKE_THROTTLE_MS) {
                return nowMs;
            }
            return lastWakeMs + WAKE_THROTTLE_MS;
        }
        long postTarget = nowMs + POST_DISPATCH_DELAY_MS;
        if (!hasLastWake) {
            return postTarget;
        }
        return Math.max(postTarget, lastWakeMs + WAKE_THROTTLE_MS);
    }

    static long wakeDelayMs(long nowMs, long lastWakeMs, boolean hasLastWake, boolean postDispatch) {
        return Math.max(0L, wakeTargetTimeMs(nowMs, lastWakeMs, hasLastWake, postDispatch) - nowMs);
    }

    /** 仅在常驻通知摘要文本实际变化（或首次发布）时允许调用 {@code notify()}。 */
    static boolean shouldNotify(String lastSummary, String nextSummary) {
        if (nextSummary == null) {
            return false;
        }
        return !nextSummary.equals(lastSummary);
    }
}
