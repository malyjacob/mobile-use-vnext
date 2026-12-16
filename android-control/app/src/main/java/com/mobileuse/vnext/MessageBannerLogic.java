package com.mobileuse.vnext;

import java.util.ArrayDeque;
import java.util.Map;
import java.util.Set;
import java.util.function.BooleanSupplier;
import java.util.function.Consumer;
import java.util.function.Function;

/** 主线程使用。队首为当前窗口，仅持有 ID，不重放历史。 */
final class MessageBannerLogic {
    static final int DISPLAY_MS = 8000;
    private static final int LIMIT = 8;
    private final ArrayDeque<String> ids = new ArrayDeque<>();
    private long generation;
    private long deadline = -1;

    static void flush(Map<String, MessageList.Item> pending, BooleanSupplier persist,
            Function<String, MessageList.Item> lookup, Set<String> acks,
            Consumer<MessageList.Item> notification, Consumer<String> banner) {
        if (pending.isEmpty() || !persist.getAsBoolean()) return;
        for (String id : pending.keySet()) {
            MessageList.Item saved = lookup.apply(id);
            if (saved == null) continue;
            acks.add(id);
            try {
                notification.accept(saved);
            } catch (RuntimeException unavailable) {
                // 通知异常不阻断本机横幅或后续消息确认。
            }
            if (!saved.read) banner.accept(id);
        }
        pending.clear();
    }

    void offer(String id) {
        if (ids.contains(id)) return;
        if (ids.size() == LIMIT) {
            String active = ids.removeFirst();
            ids.removeFirst();
            ids.addFirst(active);
        }
        ids.addLast(id);
    }

    String current() { return ids.peekFirst(); }
    long generation() { return generation; }

    void shown(long now) {
        if (deadline < 0 && current() != null) deadline = now + DISPLAY_MS;
    }

    long remaining(long now) {
        return deadline < 0 ? DISPLAY_MS : Math.max(0, deadline - now);
    }

    boolean finish(long expected) {
        if (generation != expected || ids.isEmpty()) return false;
        ids.removeFirst();
        generation++;
        deadline = -1;
        return true;
    }

    void clear() {
        ids.clear();
        generation++;
        deadline = -1;
    }

    static int avoid(int y, int height, int obstacleTop, int obstacleBottom, int gap) {
        return obstacleBottom > obstacleTop && y < obstacleBottom + gap
                && y + height + gap > obstacleTop ? obstacleBottom + gap : y;
    }
}
