package com.mobileuse.vnext.shizuku;

import java.nio.charset.StandardCharsets;
import java.util.HashSet;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** The only query, physical worker and streaming evidence accepted by the preview route. */
final class PreviewForeground {
    static final String PATH = "/preview-foreground";
    static final String UNKNOWN = "unknown";
    static final int MAX_MS = 150;
    static final int MAX_BYTES = 8 << 20;

    private PreviewForeground() {}

    static final class Query {
        final int display;
        final long until;

        private Query(int display, long until) {
            this.display = display;
            this.until = until;
        }

        static Query parse(String target, long accepted, long now) {
            if (!target.startsWith(PATH + "?") || accepted < 0 || now < accepted) return null;
            String[] fields = target.substring(PATH.length() + 1).split("&", -1);
            if (fields.length != 2) return null;
            boolean displayFirst = fields[0].startsWith("display=");
            String display = fields[displayFirst ? 0 : 1];
            String until = fields[displayFirst ? 1 : 0];
            if (!display.startsWith("display=") || !until.startsWith("until_ms=")) return null;
            try {
                int id = Integer.parseInt(display.substring("display=".length()));
                long deadline = Long.parseLong(until.substring("until_ms=".length()));
                if (id <= 0 || deadline <= now || deadline - accepted > MAX_MS
                        || !display.equals("display=" + id) || !until.equals("until_ms=" + deadline)) {
                    return null;
                }
                return new Query(id, deadline);
            } catch (NumberFormatException overflow) {
                return null;
            }
        }
    }

    // Releasing the socket does not release a thread stuck in a system service.
    private static final ThreadPoolExecutor BINDER = VisualDeadline.worker("mu04-preview-fg");

    static boolean dispatch(Runnable dump) {
        try {
            BINDER.execute(dump);
            return true;
        } catch (RejectedExecutionException busy) {
            return false;
        }
    }

    /**
     * Keep just one bounded line. Only the selected display's activity and
     * task records count. A valid result requires both Binder success and EOF.
     */
    static final class Parser {
        private static final Pattern HEADER = Pattern.compile(
                "Display #(0|[1-9][0-9]*) \\(activities from top to bottom\\):[ \\t]*");
        private static final Pattern RESUMED = Pattern.compile(
                "\\s*topResumedActivity=ActivityRecord\\{[^}]*?\\s[A-Za-z0-9_$.]+/[A-Za-z0-9_$.]+\\s+t([0-9]+)\\}");
        private static final Pattern TASK_ID = Pattern.compile("#([0-9]+)\\b");
        private static final Pattern AFFINITY = Pattern.compile("\\bA=[0-9]+:[A-Za-z0-9_.]+(?=\\s)");
        private static final Pattern VISIBILITY = Pattern.compile("\\bvisible=(true|false)(?=\\s|\\})");
        // Some vendors omit the bullet and use a different task record name.
        // Anchor at the record itself so a child field referring to a task is ignored.
        private static final Pattern UNRECOGNIZED_VISIBLE_TASK = Pattern.compile(
                "[A-Za-z0-9_$.]*Task(?:Record)?\\s*\\{[^}]*?\\bvisible\\s*=\\s*true\\b");

        private final String display;
        private final HashSet<Integer> tasks = new HashSet<>();
        private final byte[] line = new byte[64 << 10];
        private int length;
        private int total;
        private boolean found;
        private boolean selected;
        private boolean invalid;
        private boolean visible;
        private boolean resumed;
        private int task = -1;
        private boolean taskVisible;

        Parser(int display) {
            this.display = Integer.toString(display);
        }

        boolean accept(byte[] bytes, int count) {
            if (count > MAX_BYTES - total) invalid = true;
            total += count;
            int from = 0;
            for (int i = 0; i < count && !invalid; i++) {
                if (bytes[i] != '\n') continue;
                append(bytes, from, i - from);
                if (invalid) return false;
                if (length > 0 && line[length - 1] == '\r') length--;
                if (length > 0) inspect(new String(line, 0, length, StandardCharsets.ISO_8859_1));
                length = 0;
                from = i + 1;
            }
            if (!invalid) append(bytes, from, count - from);
            return !invalid;
        }

        private void append(byte[] bytes, int from, int count) {
            if (count > line.length - length) {
                invalid = true;
                return;
            }
            System.arraycopy(bytes, from, line, length, count);
            length += count;
        }

        private void inspect(String text) {
            if (text.contains("Permission Denial") || text.contains("Permission denied")
                    || text.contains("SecurityException")
                    || text.contains("Exception occurred while dumping") || text.indexOf('\0') >= 0) {
                invalid = true;
                return;
            }
            if (text.startsWith("Display #")) {
                Matcher header = HEADER.matcher(text);
                if (!header.matches()) {
                    invalid = true;
                    return;
                }
                selected = display.equals(header.group(1));
                if (selected) {
                    invalid = found;
                    found = true;
                }
                return;
            }
            if (!selected) return;
            // Global ResumedActivity summaries and service state after the
            // last display can mention visible records on unrelated screens.
            String trimmed = text.trim();
            if (trimmed.startsWith("ResumedActivity:") || trimmed.startsWith("ActivityTaskSupervisor")) {
                selected = false;
            } else if (trimmed.startsWith("topResumedActivity")) {
                Matcher record = RESUMED.matcher(text);
                if (resumed || !record.lookingAt()) {
                    invalid = true;
                    return;
                }
                int id = idOf(record);
                if (task != -1 && (id != task || !taskVisible)) invalid = true;
                resumed = true;
            } else if (trimmed.startsWith("* Task{")) {
                inspectTask(text);
            } else if (trimmed.contains("topResumedActivity") || trimmed.startsWith("Task{")
                    || (trimmed.startsWith("*") && (trimmed.contains("Task{") || trimmed.contains("visible=true")))
                    || (trimmed.contains("Task") && UNRECOGNIZED_VISIBLE_TASK.matcher(trimmed).lookingAt())
                    || trimmed.startsWith("* TaskRecord") || trimmed.startsWith("* Task ")) {
                invalid = true;
            }
        }

        private void inspectTask(String text) {
            Matcher id = TASK_ID.matcher(text);
            Matcher flag = VISIBILITY.matcher(text);
            if (!text.startsWith("  * Task{") || !text.trim().endsWith("}")
                    || !id.find() || !flag.find() || text.indexOf("visible=") != text.lastIndexOf("visible=")) {
                invalid = true;
                return;
            }
            task = idOf(id);
            if (tasks.size() >= 4096 || !tasks.add(task)) invalid = true;
            taskVisible = "true".equals(flag.group(1));
            if (taskVisible) {
                Matcher affinity = AFFINITY.matcher(text);
                if (!affinity.find(id.end()) || affinity.end() > flag.start()) invalid = true;
                visible = true;
            }
            if (id.find()) invalid = true;
        }

        private int idOf(Matcher match) {
            try {
                return Integer.parseInt(match.group(1));
            } catch (NumberFormatException overflow) {
                invalid = true;
                return -1;
            }
        }

        String finish(boolean completed) {
            if (!completed || invalid || !found || length != 0) return UNKNOWN;
            return visible || resumed ? "present" : "none";
        }
    }
}
