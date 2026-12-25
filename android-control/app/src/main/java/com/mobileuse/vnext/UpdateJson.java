package com.mobileuse.vnext;

import static com.mobileuse.vnext.UpdateFailure.require;

import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Bounded JSON reader shared by the host tests and the APK. JSONObject would
 * overwrite duplicate keys and coerce strings, floats and booleans to integers.
 * Unknown GitHub fields may contain any JSON value. Only lexical positive
 * integers are accepted for identifiers, sizes and version numbers.
 */
final class UpdateJson {
    private final Map<String, Object> fields = new HashMap<>();

    static UpdateJson read(byte[] bytes) throws UpdateFailure {
        try {
            String input = StandardCharsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(bytes)).toString();
            Reader r = new Reader(input);
            Object result = r.value(0);
            require(result instanceof UpdateJson && r.skip() == input.length());
            return (UpdateJson) result;
        } catch (CharacterCodingException invalid) {
            throw new UpdateFailure("metadata");
        }
    }

    UpdateJson object(String key) throws UpdateFailure {
        Object item = fields.get(key);
        require(item instanceof UpdateJson);
        return (UpdateJson) item;
    }

    List<UpdateJson> objects(String key) throws UpdateFailure {
        Object value = fields.get(key);
        require(value instanceof List<?>);
        List<UpdateJson> result = new ArrayList<>();
        for (Object item : (List<?>) value) {
            require(item instanceof UpdateJson);
            result.add((UpdateJson) item);
        }
        return result;
    }

    String text(String key) throws UpdateFailure {
        Object item = fields.get(key);
        require(item instanceof String);
        return (String) item;
    }

    String nullable(String key) throws UpdateFailure {
        return fields.get(key) == null ? null : text(key);
    }

    boolean has(String key) {
        return fields.containsKey(key);
    }

    boolean bool(String key) throws UpdateFailure {
        Object item = fields.get(key);
        require(item instanceof Boolean);
        return (Boolean) item;
    }

    void requireFalse(String key) throws UpdateFailure {
        require(Boolean.FALSE.equals(fields.get(key)));
    }

    long positive(String key, long limit) throws UpdateFailure {
        Object item = fields.get(key);
        require(item instanceof Long);
        long number = (Long) item;
        require(number > 0 && number <= limit);
        return number;
    }

    int integer(String key) throws UpdateFailure {
        return (int) positive(key, Integer.MAX_VALUE);
    }

    private static final class Reader {
        private static final Object OTHER_NUMBER = new Object();
        private final String input;
        private int offset;
        private int remaining = 32768;

        Reader(String input) {
            this.input = input;
        }

        int skip() {
            while (offset < input.length() && " \r\n\t".indexOf(input.charAt(offset)) >= 0) offset++;
            return offset;
        }

        boolean take(char ch) {
            if (offset >= input.length() || input.charAt(offset) != ch) return false;
            offset++;
            return true;
        }

        Object value(int depth) throws UpdateFailure {
            require(depth <= 32 && --remaining >= 0 && skip() < input.length());
            if (take('{')) {
                UpdateJson object = new UpdateJson();
                skip();
                if (take('}')) return object;
                do {
                    skip();
                    String key = string();
                    skip();
                    require(take(':') && !object.fields.containsKey(key));
                    object.fields.put(key, value(depth + 1));
                    skip();
                } while (take(','));
                require(take('}'));
                return object;
            }
            if (take('[')) {
                List<Object> array = new ArrayList<>();
                skip();
                if (take(']')) return array;
                do {
                    array.add(value(depth + 1));
                    skip();
                } while (take(','));
                require(take(']'));
                return array;
            }
            if (input.charAt(offset) == '"') return string();
            if (input.startsWith("true", offset)) { offset += 4; return Boolean.TRUE; }
            if (input.startsWith("false", offset)) { offset += 5; return Boolean.FALSE; }
            if (input.startsWith("null", offset)) { offset += 4; return null; }

            int start = offset;
            take('-');
            if (!take('0')) digits();
            boolean integer = true;
            if (take('.')) { integer = false; digits(); }
            if (take('e') || take('E')) {
                integer = false;
                if (!take('-')) take('+');
                digits();
            }
            if (!integer || offset - start > 19) return OTHER_NUMBER;
            try {
                return Long.valueOf(input.substring(start, offset));
            } catch (NumberFormatException overflow) {
                return OTHER_NUMBER;
            }
        }

        void digits() throws UpdateFailure {
            int start = offset;
            while (offset < input.length() && input.charAt(offset) >= '0' && input.charAt(offset) <= '9') offset++;
            require(offset > start);
        }

        String string() throws UpdateFailure {
            require(take('"'));
            StringBuilder out = new StringBuilder();
            boolean needLow = false;
            while (!take('"')) {
                require(offset < input.length());
                char ch = input.charAt(offset++);
                require(ch >= 0x20);
                if (ch == '\\') {
                    require(offset < input.length());
                    char escaped = input.charAt(offset++);
                    if (escaped == 'u') {
                        require(offset + 4 <= input.length());
                        int code = 0;
                        for (int i = 0; i < 4; i++) {
                            char hex = input.charAt(offset++);
                            int digit = Character.digit(hex, 16);
                            require(hex < 128 && digit >= 0);
                            code = code * 16 + digit;
                        }
                        ch = (char) code;
                    } else {
                        int position = "\"\\/bfnrt".indexOf(escaped);
                        require(position >= 0);
                        ch = "\"\\/\b\f\n\r\t".charAt(position);
                    }
                }
                require(needLow == Character.isLowSurrogate(ch));
                needLow = Character.isHighSurrogate(ch);
                out.append(ch);
            }
            require(!needLow);
            return out.toString();
        }
    }
}
