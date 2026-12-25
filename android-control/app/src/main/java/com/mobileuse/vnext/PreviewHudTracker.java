package com.mobileuse.vnext;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * 共享预览 HUD 追踪器（纯 Java，无 {@code android.*} / {@code org.json.*} 依赖）。
 * 负责按 {@code (serviceInstanceId, id, seq)} 去重与原地演化、旋转/代次切换清零（保留有界水位防往返重播）、
 * 阶段淡出计时以及空间 3 条 / 按键 1 条同屏上限。预期在主线程调用。
 */
final class PreviewHudTracker {
    static final int MAX_SPATIAL_ITEMS = 3;
    static final int MAX_KEY_ITEMS = 1;
    static final int MAX_SEEN_WATERMARKS = 64;

    static final long PENDING_TTL_MS = 8000L;
    static final long SUCCEEDED_HOLD_MS = 450L;
    static final long SUCCEEDED_FADE_MS = 750L;
    static final long SUCCEEDED_TOTAL_MS = SUCCEEDED_HOLD_MS + SUCCEEDED_FADE_MS;
    static final long ALERT_HOLD_MS = 1000L;
    static final long ALERT_FADE_MS = 800L;
    static final long ALERT_TOTAL_MS = ALERT_HOLD_MS + ALERT_FADE_MS;

    /** 与 {@code ServiceClient.MODE_VIRTUAL} 一致，保持本类无 Android/org.json 依赖。 */
    private static final String MODE_VIRTUAL = "virtual";

    /** 按新到旧顺序衰减：最新 1.0，次新 0.65，更旧 0.40。 */
    static final float[] RECENCY_WEIGHTS = { 1.0f, 0.65f, 0.40f };

    interface Listener {
        void onPreviewHudChanged();
    }

    static final class TrackedEvent {
        final PreviewHudWireRules.PreviewHudEvent event;
        final long stageStartMs;
        final long activeStartMs;
        final long ttlMs;
        final long elapsedMs;
        final float fadeAlpha;
        final float recencyWeight;
        final float effectiveAlpha;

        TrackedEvent(PreviewHudWireRules.PreviewHudEvent event, long stageStartMs,
                long activeStartMs, long ttlMs, long elapsedMs,
                float fadeAlpha, float recencyWeight) {
            this.event = event;
            this.stageStartMs = stageStartMs;
            this.activeStartMs = activeStartMs;
            this.ttlMs = ttlMs;
            this.elapsedMs = elapsedMs;
            this.fadeAlpha = fadeAlpha;
            this.recencyWeight = recencyWeight;
            this.effectiveAlpha = fadeAlpha * recencyWeight;
        }
    }

    private static final class Entry {
        PreviewHudWireRules.PreviewHudEvent event;
        long stageStartMs;
        long activeStartMs;

        Entry(PreviewHudWireRules.PreviewHudEvent event, long stageStartMs, long activeStartMs) {
            this.event = event;
            this.stageStartMs = stageStartMs;
            this.activeStartMs = activeStartMs;
        }
    }

    private final List<Listener> listeners = new ArrayList<>();
    private final List<Entry> spatialItems = new ArrayList<>(MAX_SPATIAL_ITEMS);
    private final LinkedHashMap<Long, Long> seenWatermarks =
            new LinkedHashMap<>(MAX_SEEN_WATERMARKS, 0.75f, true);
    private Entry keyItem;

    private String serviceInstanceId;
    private String displayGeneration;
    private int screenWidth;
    private int screenHeight;
    private int rotation = -1;

    void addListener(Listener listener) {
        if (listener != null && !listeners.contains(listener)) {
            listeners.add(listener);
        }
    }

    void removeListener(Listener listener) {
        listeners.remove(listener);
    }

    void update(String serviceInstanceId, boolean fresh, boolean stopPending,
            String selectedMode, String displayGeneration,
            int screenWidth, int screenHeight, int rotation,
            List<PreviewHudWireRules.PreviewHudEvent> events, long nowMs) {
        update(serviceInstanceId, fresh, stopPending, selectedMode, displayGeneration,
                screenWidth, screenHeight, rotation, events, nowMs, true);
    }

    void update(String serviceInstanceId, boolean fresh, boolean stopPending,
            String selectedMode, String displayGeneration,
            int screenWidth, int screenHeight, int rotation,
            List<PreviewHudWireRules.PreviewHudEvent> events, long nowMs, boolean showingLive) {
        if (serviceInstanceId == null || serviceInstanceId.isEmpty()) {
            clearAll();
            return;
        }
        boolean changed = false;
        if (!serviceInstanceId.equals(this.serviceInstanceId)) {
            changed |= clearActiveInternal();
            seenWatermarks.clear();
            clearDisplayKey();
            this.serviceInstanceId = serviceInstanceId;
        }

        boolean canRender = fresh && !stopPending
                && MODE_VIRTUAL.equals(selectedMode)
                && displayGeneration != null && !displayGeneration.isEmpty()
                && screenWidth > 0 && screenHeight > 0
                && DisplayRotationMatrix.isValidRotation(rotation);
        if (!canRender) {
            changed |= clearActiveInternal();
            clearDisplayKey();
            if (changed) {
                notifyListeners();
            }
            return;
        }

        boolean displayChanged = !displayGeneration.equals(this.displayGeneration)
                || screenWidth != this.screenWidth
                || screenHeight != this.screenHeight
                || rotation != this.rotation;
        if (displayChanged) {
            // 代次或逻辑几何变化：立即清空活动渲染表，但保留同 serviceInstanceId 的有界水位防往返旋转重播。
            changed |= clearActiveInternal();
            this.displayGeneration = displayGeneration;
            this.screenWidth = screenWidth;
            this.screenHeight = screenHeight;
            this.rotation = rotation;
        }

        changed |= showingLive ? pruneExpired(nowMs) : clearActiveInternal();

        if (events != null) {
            for (int i = 0; i < events.size(); i++) {
                PreviewHudWireRules.PreviewHudEvent event = events.get(i);
                if (event == null) {
                    continue;
                }
                if (!event.matchesDisplay(displayGeneration, screenWidth, screenHeight, rotation)) {
                    continue;
                }
                Long seen = seenWatermarks.get(event.id);
                if (seen != null && event.seq <= seen) {
                    continue;
                }
                recordWatermark(event.id, event.seq);
                // 遮盖下只认领同实例去重水位，不触发动画或在揭盖时重播。
                if (!showingLive) continue;
                applyEvent(event, nowMs);
                changed = true;
            }
        }

        if (changed) {
            notifyListeners();
        }
    }

    /** 清空当前可渲染活动表，但保留同服务实例的去重水位（供断线失鲜 / STOP 待同步使用）。 */
    void clearActive() {
        boolean changed = clearActiveInternal();
        clearDisplayKey();
        if (changed) {
            notifyListeners();
        }
    }

    /** 清空活动表、去重水位与服务实例身份（供销毁 / 实例切换使用）。 */
    void clearAll() {
        boolean changed = clearActiveInternal();
        if (!seenWatermarks.isEmpty()) {
            seenWatermarks.clear();
        }
        serviceInstanceId = null;
        clearDisplayKey();
        if (changed) {
            notifyListeners();
        }
    }

    boolean hasActiveItems(long nowMs) {
        pruneExpired(nowMs);
        return keyItem != null || !spatialItems.isEmpty();
    }

    List<TrackedEvent> snapshot(long nowMs) {
        pruneExpired(nowMs);
        if (spatialItems.isEmpty() && keyItem == null) {
            return Collections.emptyList();
        }
        List<TrackedEvent> result = new ArrayList<>(spatialItems.size() + (keyItem != null ? 1 : 0));
        appendSpatialSnapshots(result, nowMs);
        if (keyItem != null) {
            result.add(toTracked(keyItem, nowMs, 1.0f));
        }
        return Collections.unmodifiableList(result);
    }

    List<TrackedEvent> spatialSnapshot(long nowMs) {
        pruneExpired(nowMs);
        if (spatialItems.isEmpty()) {
            return Collections.emptyList();
        }
        List<TrackedEvent> result = new ArrayList<>(spatialItems.size());
        appendSpatialSnapshots(result, nowMs);
        return Collections.unmodifiableList(result);
    }

    TrackedEvent keySnapshot(long nowMs) {
        pruneExpired(nowMs);
        return keyItem == null ? null : toTracked(keyItem, nowMs, 1.0f);
    }

    static long stageTotalMs(String stage) {
        if (PreviewHudWireRules.STAGE_SUCCEEDED.equals(stage)) {
            return SUCCEEDED_TOTAL_MS;
        }
        if (PreviewHudWireRules.STAGE_FAILED.equals(stage)
                || PreviewHudWireRules.STAGE_UNCERTAIN.equals(stage)
                || PreviewHudWireRules.STAGE_PARTIAL.equals(stage)) {
            return ALERT_TOTAL_MS;
        }
        return PENDING_TTL_MS;
    }

    static float fadeAlpha(String stage, long elapsedMs) {
        if (elapsedMs < 0L) {
            return 1.0f;
        }
        if (PreviewHudWireRules.STAGE_SUCCEEDED.equals(stage)) {
            return computeHoldAndEaseOut(elapsedMs, SUCCEEDED_HOLD_MS, SUCCEEDED_FADE_MS);
        }
        if (PreviewHudWireRules.STAGE_FAILED.equals(stage)
                || PreviewHudWireRules.STAGE_UNCERTAIN.equals(stage)
                || PreviewHudWireRules.STAGE_PARTIAL.equals(stage)) {
            return computeHoldAndEaseOut(elapsedMs, ALERT_HOLD_MS, ALERT_FADE_MS);
        }
        return elapsedMs >= PENDING_TTL_MS ? 0f : 1.0f;
    }

    private static float computeHoldAndEaseOut(long elapsedMs, long holdMs, long fadeMs) {
        if (elapsedMs <= holdMs) {
            return 1.0f;
        }
        long intoFade = elapsedMs - holdMs;
        if (intoFade >= fadeMs) {
            return 0f;
        }
        float t = intoFade / (float) fadeMs;
        float rem = 1.0f - t;
        return rem * rem;
    }

    private void appendSpatialSnapshots(List<TrackedEvent> out, long nowMs) {
        int count = spatialItems.size();
        for (int i = 0; i < count; i++) {
            int rankFromNewest = count - 1 - i;
            float weight = rankFromNewest < RECENCY_WEIGHTS.length
                    ? RECENCY_WEIGHTS[rankFromNewest]
                    : RECENCY_WEIGHTS[RECENCY_WEIGHTS.length - 1];
            out.add(toTracked(spatialItems.get(i), nowMs, weight));
        }
    }

    private static TrackedEvent toTracked(Entry entry, long nowMs, float recencyWeight) {
        long elapsed = Math.max(0L, nowMs - entry.stageStartMs);
        long ttl = stageTotalMs(entry.event.stage);
        float alpha = fadeAlpha(entry.event.stage, elapsed);
        return new TrackedEvent(entry.event, entry.stageStartMs, entry.activeStartMs,
                ttl, elapsed, alpha, recencyWeight);
    }

    private void applyEvent(PreviewHudWireRules.PreviewHudEvent event, long nowMs) {
        if (event.isKey()) {
            if (keyItem != null && keyItem.event.id == event.id) {
                keyItem.activeStartMs = nextActiveStart(keyItem, event, nowMs);
                keyItem.event = event;
                keyItem.stageStartMs = nowMs;
            } else {
                keyItem = new Entry(event, nowMs, nowMs);
            }
            return;
        }

        for (int i = 0; i < spatialItems.size(); i++) {
            Entry existing = spatialItems.get(i);
            if (existing.event.id == event.id) {
                existing.activeStartMs = nextActiveStart(existing, event, nowMs);
                existing.event = event;
                existing.stageStartMs = nowMs;
                if (i != spatialItems.size() - 1) {
                    spatialItems.remove(i);
                    spatialItems.add(existing);
                }
                return;
            }
        }

        spatialItems.add(new Entry(event, nowMs, nowMs));
        while (spatialItems.size() > MAX_SPATIAL_ITEMS) {
            spatialItems.remove(0);
        }
    }

    private static long nextActiveStart(Entry existing, PreviewHudWireRules.PreviewHudEvent next, long nowMs) {
        if (PreviewHudWireRules.STAGE_AIM.equals(existing.event.stage)
                && PreviewHudWireRules.STAGE_ACTIVE.equals(next.stage)) {
            return nowMs;
        }
        if (PreviewHudWireRules.STAGE_ACTIVE.equals(existing.event.stage)) {
            return existing.activeStartMs;
        }
        return nowMs;
    }

    private void recordWatermark(long id, long seq) {
        seenWatermarks.put(id, seq);
        while (seenWatermarks.size() > MAX_SEEN_WATERMARKS) {
            Iterator<Map.Entry<Long, Long>> it = seenWatermarks.entrySet().iterator();
            if (it.hasNext()) {
                it.next();
                it.remove();
            } else {
                break;
            }
        }
    }

    private boolean pruneExpired(long nowMs) {
        boolean removed = false;
        Iterator<Entry> it = spatialItems.iterator();
        while (it.hasNext()) {
            Entry entry = it.next();
            if (isExpired(entry, nowMs)) {
                it.remove();
                removed = true;
            }
        }
        if (keyItem != null && isExpired(keyItem, nowMs)) {
            keyItem = null;
            removed = true;
        }
        return removed;
    }

    private static boolean isExpired(Entry entry, long nowMs) {
        long elapsed = nowMs - entry.stageStartMs;
        return elapsed >= stageTotalMs(entry.event.stage);
    }

    private boolean clearActiveInternal() {
        boolean hadItems = !spatialItems.isEmpty() || keyItem != null;
        spatialItems.clear();
        keyItem = null;
        return hadItems;
    }

    private void clearDisplayKey() {
        displayGeneration = null;
        screenWidth = 0;
        screenHeight = 0;
        rotation = -1;
    }

    private void notifyListeners() {
        if (listeners.isEmpty()) {
            return;
        }
        List<Listener> snapshot = new ArrayList<>(listeners);
        for (int i = 0; i < snapshot.size(); i++) {
            snapshot.get(i).onPreviewHudChanged();
        }
    }
}
