package com.mobileuse.vnext;

/**
 * 主界面可见且设备服务空闲时的 UTC 偏移采样节拍。
 *
 * <p>纯策略：不读时钟、不读时区、不碰网络，调用方用 Android 单调时钟驱动。每个服务实例
 * 先由一次成功同步的空闲视图装填（arm），下一个合格心跳才允许采样；同一实例内两次采样
 * 尝试至少相隔 {@link #SAMPLE_INTERVAL_MS}。失败的请求和被竞态丢弃的候选同样计时，
 * 因此不会出现紧密重试。</p>
 */
final class UtcOffsetCalibration {
    static final long SAMPLE_INTERVAL_MS = 5 * 60 * 1000L;

    private String armedInstance;
    private String attemptedInstance;
    private long attemptedAtElapsedMs = -1L;

    /** 主线程冻结的候选事实；发送线程在读取时区前用它复检当地代次。 */
    static final class Candidate {
        private final boolean visible;
        private final long visibilityGeneration;
        private final boolean stopPending;

        Candidate(boolean visible, long visibilityGeneration, boolean stopPending) {
            this.visible = visible;
            this.visibilityGeneration = visibilityGeneration;
            this.stopPending = stopPending;
        }

        /**
         * 发送前的线程安全复验：候选与当前可见性都为真、可见性代次未变、停止事实未变，
         * 且服务仍在前台且未销毁。
         */
        boolean stillEligible(boolean visibleNow, long visibilityGenerationNow,
                boolean stopPendingNow, boolean foregroundNow, boolean destroyedNow) {
            return visible && visibleNow && visibilityGeneration == visibilityGenerationNow &&
                    stopPending == stopPendingNow && foregroundNow && !destroyedNow;
        }
    }

    static Candidate candidate(boolean visible, long visibilityGeneration, boolean stopPending) {
        return new Candidate(visible, visibilityGeneration, stopPending);
    }

    /**
     * 处理一次成功的控制同步。只有已经取得该实例的空闲视图时才装填；实例变化会清空
     * 旧实例的采样状态。
     */
    void observe(String instanceId, boolean idle, long nowElapsedMs) {
        if (instanceId == null || instanceId.isEmpty()) {
            return;
        }
        if (attemptedInstance != null && !attemptedInstance.equals(instanceId)) {
            attemptedInstance = null;
            attemptedAtElapsedMs = -1L;
        }
        if (idle && !instanceId.equals(armedInstance)) {
            armedInstance = instanceId;
        }
    }

    /**
     * 判断本拍是否可以在原同步中附带一个偏移样本。返回 true 时立即记录尝试时刻，
     * 后续发送失败或被可见性/停止复检丢弃都沿用同一间隔。
     */
    boolean attempt(String instanceId, boolean eligibleNow, long nowElapsedMs) {
        if (!eligibleNow || instanceId == null || !instanceId.equals(armedInstance)) {
            return false;
        }
        if (attemptedInstance != null && attemptedInstance.equals(instanceId) &&
                attemptedAtElapsedMs >= 0L && nowElapsedMs - attemptedAtElapsedMs < SAMPLE_INTERVAL_MS) {
            return false;
        }
        attemptedInstance = instanceId;
        attemptedAtElapsedMs = nowElapsedMs;
        return true;
    }
}
