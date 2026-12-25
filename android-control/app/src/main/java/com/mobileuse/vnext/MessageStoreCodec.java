package com.mobileuse.vnext;

import static com.mobileuse.vnext.UpdateFailure.require;

import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.regex.Pattern;

/**
 * Pure-Java codec for App-private files/messages.json (v1 decode compatibility, v2 encode/decode)
 * and strict validation rules for /v1/control/sync message entries.
 *
 * <p>Reuses {@link UpdateJson} for strict duplicate-key/type-safe JSON parsing and
 * {@link SelfDeployConfigDocument#quote(String)} for RFC 8259 string encoding. Contains no
 * {@code android.*} or {@code org.json} imports so host JVM tests exercise the exact same code.</p>
 */
final class MessageStoreCodec {
    static final String FORMAT = "mobile-use-vnext-app-messages";
    static final int LEGACY_VERSION = 1;
    static final int VERSION = 2;
    private static final Pattern MESSAGE_ID = Pattern.compile("M[1-9][0-9]{0,62}");

    private MessageStoreCodec() {
    }

    static final class SyncFields {
        final String id;
        final long seq;
        final String title;
        final String message;
        final String createdAt;

        SyncFields(String id, long seq, String title, String message, String createdAt) {
            this.id = id;
            this.seq = seq;
            this.title = title;
            this.message = message;
            this.createdAt = createdAt;
        }
    }

    /**
     * Decodes v1 ({@code text} mapped to {@code title=""}, {@code message=text}) and v2
     * ({@code title} string, non-empty {@code message} string, {@code text} key rejected).
     * Enforces {@link MessageList#MAX_ITEMS} and {@link MessageList#MAX_TEXT_BYTES} across
     * {@code utf8(title) + utf8(message)}.
     */
    static List<MessageList.Item> decode(byte[] body) throws UpdateFailure {
        UpdateJson root = UpdateJson.read(body);
        require(FORMAT.equals(root.text("format")));
        long version = root.positive("version", Integer.MAX_VALUE);
        require(version == LEGACY_VERSION || version == VERSION);
        List<UpdateJson> array = root.objects("messages");
        require(array.size() <= MessageList.MAX_ITEMS);
        List<MessageList.Item> loaded = new ArrayList<>(array.size());
        Set<String> ids = new HashSet<>();
        int bytes = 0;
        for (UpdateJson item : array) {
            String id = item.text("id");
            long seq = item.positive("seq", Long.MAX_VALUE);
            String title;
            String message;
            if (version == LEGACY_VERSION) {
                title = "";
                message = item.text("text");
            } else {
                require(!item.has("text"));
                title = item.text("title");
                message = item.text("message");
            }
            String createdAt = item.text("created_at");
            String receivedAt = item.text("received_at");
            boolean read = item.bool("read");
            require(!id.isEmpty() && !message.isEmpty()
                    && !createdAt.isEmpty() && !receivedAt.isEmpty() && ids.add(id));
            int itemBytes = MessageList.utf8Length(title) + MessageList.utf8Length(message);
            require(itemBytes <= MessageList.MAX_TEXT_BYTES - bytes);
            bytes += itemBytes;
            loaded.add(new MessageList.Item(id, seq, title, message, createdAt, read, receivedAt));
        }
        return loaded;
    }

    /** Encodes items in the v2 format with {@code title} and {@code message}. */
    static byte[] encode(List<MessageList.Item> items) {
        StringBuilder out = new StringBuilder();
        out.append("{\"format\":").append(SelfDeployConfigDocument.quote(FORMAT))
                .append(",\"version\":").append(VERSION)
                .append(",\"messages\":[");
        for (int i = 0; i < items.size(); i++) {
            MessageList.Item item = items.get(i);
            if (item == null || item.id == null || item.id.isEmpty() || item.seq <= 0
                    || item.title == null || item.message == null || item.message.isEmpty()
                    || item.createdAt == null || item.receivedAt == null) {
                throw new IllegalArgumentException("invalid message item");
            }
            if (i > 0) {
                out.append(',');
            }
            out.append("{\"id\":").append(SelfDeployConfigDocument.quote(item.id))
                    .append(",\"seq\":").append(item.seq)
                    .append(",\"title\":").append(SelfDeployConfigDocument.quote(item.title))
                    .append(",\"message\":").append(SelfDeployConfigDocument.quote(item.message))
                    .append(",\"created_at\":").append(SelfDeployConfigDocument.quote(item.createdAt))
                    .append(",\"read\":").append(item.read)
                    .append(",\"received_at\":").append(SelfDeployConfigDocument.quote(item.receivedAt))
                    .append('}');
        }
        out.append("]}");
        return out.toString().getBytes(StandardCharsets.UTF_8);
    }

    /**
     * Validates a single {@code /v1/control/sync} {@code messages[]} item without implicit
     * coercion. {@code title} must be a non-null JSON string (empty string allowed for
     * v1-migrated in-flight messages); {@code message} must be a non-empty JSON string.
     */
    static SyncFields validateSyncMessage(Object rawId, Object rawSeq, Object rawTitle,
            Object rawMessage, Object rawCreatedAt) {
        String id = requireString(rawId, false, "invalid message id");
        if (!MESSAGE_ID.matcher(id).matches()) {
            throw new IllegalArgumentException("invalid message id");
        }
        long seq = requirePositiveSeq(rawSeq);
        String title = requireString(rawTitle, true, "invalid message title");
        String message = requireString(rawMessage, false, "invalid message body");
        String createdAt = requireString(rawCreatedAt, false, "invalid message time");
        try {
            Instant.parse(createdAt);
        } catch (DateTimeParseException invalidTime) {
            throw new IllegalArgumentException("invalid message time");
        }
        return new SyncFields(id, seq, title, message, createdAt);
    }

    static String requireString(Object raw, boolean allowEmpty, String error) {
        if (!(raw instanceof String)) {
            throw new IllegalArgumentException(error);
        }
        String value = (String) raw;
        if (!allowEmpty && value.isEmpty()) {
            throw new IllegalArgumentException(error);
        }
        return value;
    }

    static long requirePositiveSeq(Object raw) {
        if (!(raw instanceof Integer) && !(raw instanceof Long)) {
            throw new IllegalArgumentException("invalid message seq");
        }
        long seq = ((Number) raw).longValue();
        if (seq <= 0) {
            throw new IllegalArgumentException("invalid message seq");
        }
        return seq;
    }
}
