package com.mobileuse.vnext.shizuku;

import android.util.JsonReader;
import android.util.JsonToken;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/** Bounded Android JSON reader for private wrapper methods. */
final class ShizukuSourceReader {
    static ShizukuSourceRequest parse(InputStream input) throws IOException {
        JsonReader in = new JsonReader(new InputStreamReader(input, StandardCharsets.UTF_8));
        ShizukuSourceRequest r = new ShizukuSourceRequest();
        Set<String> names = new HashSet<>();
        List<Object> args = new ArrayList<>();
        in.beginObject();
        while (in.hasNext()) {
            String key = in.nextName();
            require(names.add(key));
            switch (key) {
                case "jsonrpc":
                    require(in.peek() == JsonToken.STRING && "2.0".equals(in.nextString()));
                    break;
                case "id": r.id = number(in); break;
                case "method":
                    require(in.peek() == JsonToken.STRING);
                    r.method = in.nextString();
                    break;
                case "params":
                    in.beginArray();
                    while (in.hasNext()) {
                        require(args.size() < 11);
                        switch (in.peek()) {
                            case BOOLEAN: args.add(in.nextBoolean()); break;
                            case NUMBER: args.add(number(in)); break;
                            case STRING: args.add(in.nextString()); break;
                            default: throw new IOException();
                        }
                    }
                    in.endArray();
                    break;
                default: throw new IOException();
            }
        }
        in.endObject();
        require(names.size() == 4 && in.peek() == JsonToken.END_DOCUMENT);
        return ShizukuSourceRequest.decode(r, args);
    }

    private static int number(JsonReader in) throws IOException {
        require(in.peek() == JsonToken.NUMBER);
        return Integer.parseInt(in.nextString());
    }

    private static void require(boolean condition) throws IOException {
        if (!condition) throw new IOException();
    }
}
