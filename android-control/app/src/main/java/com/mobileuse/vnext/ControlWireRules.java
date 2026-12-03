package com.mobileuse.vnext;

/** 工作投影的原始值校验与按值比较规则。 */
final class ControlWireRules {
    static final int MAX_TARGET_RUNES = 24;
    static final int MAX_SUBMIT_TARGET_RUNES = 16;

    private ControlWireRules() {
    }

    static String textOrNull(Object raw, String field) {
        if (raw == null || raw instanceof String) {
            return (String) raw;
        }
        throw invalid(field);
    }

    static Integer intOrNull(Object raw, String field) {
        if (raw == null || raw instanceof Integer) {
            return (Integer) raw;
        }
        if (raw instanceof Long || raw instanceof Short || raw instanceof Byte) {
            long value = ((Number) raw).longValue();
            if (value >= Integer.MIN_VALUE && value <= Integer.MAX_VALUE) {
                return (int) value;
            }
        }
        throw invalid(field);
    }

    static Integer nonNegativeIntOrNull(Object raw, String field, int max) {
        return boundedIntOrNull(raw, field, 0, max);
    }

    static Integer positiveIntOrNull(Object raw, String field, int max) {
        return boundedIntOrNull(raw, field, 1, max);
    }

    private static Integer boundedIntOrNull(Object raw, String field, int min, int max) {
        Integer value = intOrNull(raw, field);
        if (value != null && (value < min || value > max)) {
            throw invalid(field);
        }
        return value;
    }

    static Boolean boolOrNull(Object raw, String field) {
        if (raw == null || raw instanceof Boolean) {
            return (Boolean) raw;
        }
        throw invalid(field);
    }

    static String requireStatus(Object raw) {
        String status = textOrNull(raw, "status");
        if (status != null) {
            switch (status) {
                case "succeeded":
                case "partial":
                case "uncertain":
                case "cancelled":
                case "failed": return status;
                default: break;
            }
        }
        throw invalid("status");
    }

    static String workIdentity(String operationId, String kind, String appKind, String phase,
            String action, String target, String targetRole, String direction, String amount, String key,
            Integer textLen, Boolean autoSubmit, String submitTarget, Integer commandLen,
            Integer timeoutSec, Integer count, Boolean withImage) {
        return identity(operationId, kind, appKind, phase, action, target, targetRole, direction, amount,
                key, nullableValue(textLen), nullableValue(autoSubmit), submitTarget, nullableValue(commandLen),
                nullableValue(timeoutSec), nullableValue(count), nullableValue(withImage));
    }

    static String lastWorkIdentity(String workIdentity, String status, String detail, Integer exitCode,
            String finishedAt) {
        return identity(workIdentity, status, detail, nullableValue(exitCode), finishedAt);
    }

    private static String nullableValue(Object value) {
        return value == null ? null : value.toString();
    }

    /** 长度前缀区分含分隔符的值、空字符串和缺失字段。 */
    static String identity(String... parts) {
        StringBuilder out = new StringBuilder();
        for (String part : parts) {
            if (part == null) {
                out.append("-:");
            } else {
                out.append(part.length()).append(':').append(part);
            }
        }
        return out.toString();
    }

    private static IllegalArgumentException invalid(String field) {
        return new IllegalArgumentException("invalid control work field: " + field);
    }
}
