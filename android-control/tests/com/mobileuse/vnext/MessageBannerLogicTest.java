package com.mobileuse.vnext;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;

public final class MessageBannerLogicTest {
    public static void main(String[] args) {
        MessageList list = new MessageList();
        MessageList.Item item = new MessageList.Item("M1", 1, "Title", "A\nB", "", false, "");
        Map<String, MessageList.Item> pending = new LinkedHashMap<>();
        Set<String> acks = new HashSet<>();
        List<String> banners = new ArrayList<>();
        List<String> notifications = new ArrayList<>();
        for (MessageList.Item fresh : list.merge(Arrays.asList(item, item))) pending.put(fresh.id, fresh);
        MessageBannerLogic.flush(pending, () -> false, list::find, acks,
                n -> notifications.add(n.id), banners::add);
        check(acks.isEmpty() && banners.isEmpty() && notifications.isEmpty() && pending.size() == 1);
        // 关闭系统频道，通知分支直接返回，横幅仍须触发。
        MessageBannerLogic.flush(pending, () -> true, list::find, acks, n -> {}, banners::add);
        check(acks.contains("M1") && banners.equals(Arrays.asList("M1")) && pending.isEmpty());
        check(list.merge(Arrays.asList(item)).isEmpty());
        pending.put("M1", item);
        pending.put("M2", item);
        MessageBannerLogic.flush(pending, () -> true, id -> id.equals("M1") ? item.asRead() : null,
                acks, n -> notifications.add(n.id), banners::add);
        check(notifications.size() == 1 && banners.size() == 1 && !acks.contains("M2"));

        MessageBannerLogic q = new MessageBannerLogic();
        for (int i = 1; i <= 9; i++) q.offer("M" + i);
        q.offer("M3");
        check("M1".equals(q.current()));
        long first = q.generation();
        q.shown(100);
        q.shown(700);
        check(q.remaining(8099) == 1 && q.remaining(8100) == 0);
        check(q.finish(first) && "M3".equals(q.current()));
        q.shown(8100);
        check(!q.finish(first) && q.remaining(8101) == 7999);
        for (int i = 3; i <= 9; i++) {
            check(("M" + i).equals(q.current()));
            check(q.finish(q.generation()));
        }
        check(q.current() == null);
        q.offer("A");
        q.offer("B");
        long old = q.generation();
        q.clear();
        q.offer("C");
        check(!q.finish(old) && "C".equals(q.current()));
        check(MessageBannerLogic.avoid(6, 150, 100, 148, 6) == 154);
        check(MessageBannerLogic.avoid(6, 150, 162, 210, 6) == 6);
        System.out.println("MessageBannerLogicTest passed");
    }

    private static void check(boolean condition) {
        if (!condition) throw new AssertionError();
    }
}
