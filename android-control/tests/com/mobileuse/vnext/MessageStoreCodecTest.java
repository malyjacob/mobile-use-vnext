package com.mobileuse.vnext;

import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/** Pure JVM checks for MessageStoreCodec: v1/v2 decode, v2 encode, bounds, and sync validation. */
public final class MessageStoreCodecTest {
    public static void main(String[] args) throws Exception {
        decodesLegacyV1AndMigratesToV2();
        encodesAndDecodesV2RoundTrip();
        rejectsV2LegacyTextKey();
        rejectsNonStringTypesAndInvalidVersions();
        enforcesCountAndCombinedByteBudget();
        validatesSyncMessageStrictly();
        System.out.println("MessageStoreCodecTest passed");
    }

    private static void decodesLegacyV1AndMigratesToV2() throws Exception {
        String v1 = "{\"format\":\"mobile-use-vnext-app-messages\",\"version\":1,\"messages\":["
                + "{\"id\":\"M1\",\"seq\":1,\"text\":\"旧消息正文\\n第二行\","
                + "\"created_at\":\"2026-12-01T01:02:03Z\",\"read\":true,"
                + "\"received_at\":\"2026-12-01T01:02:04Z\"}"
                + "]}";
        List<MessageList.Item> items = MessageStoreCodec.decode(utf8(v1));
        check(items.size() == 1, "v1 single item decoded");
        MessageList.Item legacy = items.get(0);
        check("M1".equals(legacy.id) && legacy.seq == 1, "v1 id/seq preserved");
        check("".equals(legacy.title), "v1 title migrates to empty string");
        check("旧消息正文\n第二行".equals(legacy.message), "v1 text migrates to message");
        check(legacy.read, "v1 read state preserved");

        byte[] encodedV2 = MessageStoreCodec.encode(Arrays.asList(
                legacy,
                new MessageList.Item("M2", 2, "新标题", "新正文",
                        "2026-12-26T10:00:00Z", false, "2026-12-26T10:00:01Z")));
        String json = new String(encodedV2, StandardCharsets.UTF_8);
        check(json.contains("\"version\":2"), "encoded format writes version 2");
        check(!json.contains("\"text\":"), "encoded v2 omits legacy text key");
        List<MessageList.Item> reloaded = MessageStoreCodec.decode(encodedV2);
        check(reloaded.size() == 2, "reloaded both migrated v1 and new v2 items");
        check("".equals(reloaded.get(0).title) && "旧消息正文\n第二行".equals(reloaded.get(0).message),
                "migrated v1 item survives v2 round trip");
        check("新标题".equals(reloaded.get(1).title) && "新正文".equals(reloaded.get(1).message),
                "new v2 item survives round trip");
    }

    private static void encodesAndDecodesV2RoundTrip() throws Exception {
        MessageList.Item special = new MessageList.Item(
                "M7", 7, "标题 \"引号\" \\ \t\n 😀", "正文\r\n第二行\u0007控制符",
                "2026-12-26T12:00:00Z", false, "2026-12-26T12:00:01Z");
        byte[] encoded = MessageStoreCodec.encode(Collections.singletonList(special));
        List<MessageList.Item> decoded = MessageStoreCodec.decode(encoded);
        check(decoded.size() == 1, "single v2 item decoded");
        MessageList.Item out = decoded.get(0);
        check(special.id.equals(out.id) && special.seq == out.seq, "id/seq match");
        check(special.title.equals(out.title), "title with escapes and emoji round-trips");
        check(special.message.equals(out.message), "message with escapes and control chars round-trips");
        check(special.createdAt.equals(out.createdAt) && special.receivedAt.equals(out.receivedAt),
                "timestamps match");
        check(!out.read, "read flag matches");
    }

    private static void rejectsV2LegacyTextKey() {
        String withText = "{\"format\":\"mobile-use-vnext-app-messages\",\"version\":2,\"messages\":["
                + "{\"id\":\"M1\",\"seq\":1,\"title\":\"t\",\"message\":\"m\",\"text\":\"legacy\","
                + "\"created_at\":\"2026-12-26T10:00:00Z\",\"read\":false,"
                + "\"received_at\":\"2026-12-26T10:00:01Z\"}"
                + "]}";
        expectDecodeFailure(withText, "v2 rejects item containing text key");
        String withNullText = "{\"format\":\"mobile-use-vnext-app-messages\",\"version\":2,\"messages\":["
                + "{\"id\":\"M1\",\"seq\":1,\"title\":\"t\",\"message\":\"m\",\"text\":null,"
                + "\"created_at\":\"2026-12-26T10:00:00Z\",\"read\":false,"
                + "\"received_at\":\"2026-12-26T10:00:01Z\"}"
                + "]}";
        expectDecodeFailure(withNullText, "v2 rejects item containing null text key");
    }

    private static void rejectsNonStringTypesAndInvalidVersions() {
        String base = "{\"format\":\"mobile-use-vnext-app-messages\",\"version\":2,\"messages\":[";
        String tail = "\"created_at\":\"2026-12-26T10:00:00Z\",\"read\":false,"
                + "\"received_at\":\"2026-12-26T10:00:01Z\"}]}";
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"title\":123,\"message\":\"m\"," + tail,
                "v2 rejects numeric title");
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"title\":true,\"message\":\"m\"," + tail,
                "v2 rejects boolean title");
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"title\":null,\"message\":\"m\"," + tail,
                "v2 rejects null title");
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"message\":\"m\"," + tail,
                "v2 rejects missing title");
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"title\":\"t\",\"message\":456," + tail,
                "v2 rejects numeric message");
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"title\":\"t\",\"message\":null," + tail,
                "v2 rejects null message");
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"title\":\"t\",\"message\":\"\"," + tail,
                "v2 rejects empty message");
        expectDecodeFailure("{\"format\":\"mobile-use-vnext-app-messages\",\"version\":3,\"messages\":[]}",
                "rejects unknown version 3");
        expectDecodeFailure("{\"format\":\"mobile-use-vnext-app-messages\",\"version\":1,\"messages\":["
                + "{\"id\":\"M1\",\"seq\":1,\"text\":123," + tail,
                "v1 rejects non-string text");
        expectDecodeFailure("{\"format\":\"mobile-use-vnext-app-messages\",\"version\":1,\"messages\":["
                + "{\"id\":\"M1\",\"seq\":1,\"text\":\"\"," + tail,
                "v1 rejects empty text");
        expectDecodeFailure(base + "{\"id\":\"M1\",\"seq\":1,\"title\":\"t\",\"message\":\"m\","
                + "\"created_at\":\"2026-12-26T10:00:00Z\",\"read\":\"false\","
                + "\"received_at\":\"2026-12-26T10:00:01Z\"}]}",
                "v2 rejects non-boolean read");
    }

    private static void enforcesCountAndCombinedByteBudget() throws Exception {
        String title = repeat('t', 100);
        String body = repeat('m', MessageList.MAX_TEXT_BYTES - 100);
        MessageList.Item exact = new MessageList.Item("M1", 1, title, body,
                "2026-12-26T10:00:00Z", false, "2026-12-26T10:00:01Z");
        check(MessageStoreCodec.decode(MessageStoreCodec.encode(Collections.singletonList(exact))).size() == 1,
                "title+message exactly at 1 MiB budget succeeds");

        MessageList.Item over = new MessageList.Item("M1", 1, title + "x", body,
                "2026-12-26T10:00:00Z", false, "2026-12-26T10:00:01Z");
        expectDecodeFailure(new String(MessageStoreCodec.encode(Collections.singletonList(over)),
                StandardCharsets.UTF_8), "title+message 1 byte over 1 MiB fails decode");

        MessageList.Item[] tooMany = new MessageList.Item[MessageList.MAX_ITEMS + 1];
        for (int i = 0; i < tooMany.length; i++) {
            tooMany[i] = new MessageList.Item("M" + (i + 1), i + 1, "t", "m",
                    "2026-12-26T10:00:00Z", false, "2026-12-26T10:00:01Z");
        }
        expectDecodeFailure(new String(MessageStoreCodec.encode(Arrays.asList(tooMany)),
                StandardCharsets.UTF_8), "more than 256 items fails decode");
    }

    private static void validatesSyncMessageStrictly() {
        MessageStoreCodec.SyncFields ok = MessageStoreCodec.validateSyncMessage(
                "M1", Integer.valueOf(1), "标题", "正文", "2026-12-26T10:00:00Z");
        check("M1".equals(ok.id) && ok.seq == 1 && "标题".equals(ok.title) && "正文".equals(ok.message),
                "valid sync message passes");

        MessageStoreCodec.SyncFields migrated = MessageStoreCodec.validateSyncMessage(
                "M2", Long.valueOf(2L), "", "迁移正文", "2026-12-26T10:00:00Z");
        check("".equals(migrated.title) && "迁移正文".equals(migrated.message),
                "empty title allowed for v1-migrated sync message");

        expectSyncFailure("M1", 1, null, "正文", "2026-12-26T10:00:00Z", "null title rejected");
        expectSyncFailure("M1", 1, 123, "正文", "2026-12-26T10:00:00Z", "numeric title rejected");
        expectSyncFailure("M1", 1, Boolean.TRUE, "正文", "2026-12-26T10:00:00Z", "boolean title rejected");
        expectSyncFailure("M1", 1, "标题", null, "2026-12-26T10:00:00Z", "null message rejected");
        expectSyncFailure("M1", 1, "标题", "", "2026-12-26T10:00:00Z", "empty message rejected");
        expectSyncFailure("M1", 1, "标题", 42, "2026-12-26T10:00:00Z", "numeric message rejected");
        expectSyncFailure("M1", "1", "标题", "正文", "2026-12-26T10:00:00Z", "string seq rejected");
        expectSyncFailure("M1", 1.5, "标题", "正文", "2026-12-26T10:00:00Z", "float seq rejected");
        expectSyncFailure("M1", 0, "标题", "正文", "2026-12-26T10:00:00Z", "zero seq rejected");
        expectSyncFailure("bad", 1, "标题", "正文", "2026-12-26T10:00:00Z", "bad id rejected");
        expectSyncFailure("M1", 1, "标题", "正文", "not-a-time", "bad timestamp rejected");
    }

    private static void expectDecodeFailure(String json, String reason) {
        try {
            MessageStoreCodec.decode(utf8(json));
            throw new AssertionError("expected decode failure: " + reason);
        } catch (UpdateFailure expected) {
            // Expected.
        }
    }

    private static void expectSyncFailure(Object id, Object seq, Object title, Object message,
            Object createdAt, String reason) {
        try {
            MessageStoreCodec.validateSyncMessage(id, seq, title, message, createdAt);
            throw new AssertionError("expected sync validation failure: " + reason);
        } catch (IllegalArgumentException expected) {
            // Expected.
        }
    }

    private static byte[] utf8(String text) {
        return text.getBytes(StandardCharsets.UTF_8);
    }

    private static String repeat(char value, int count) {
        StringBuilder out = new StringBuilder(count);
        for (int i = 0; i < count; i++) {
            out.append(value);
        }
        return out.toString();
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
