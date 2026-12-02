package com.mobileuse.vnext;

import java.security.SecureRandom;

/**
 * Pure-Java token rules for the minimal two-token self-deploy configuration.
 *
 * <p>Both tokens are exactly 64 lowercase hexadecimal characters. The external
 * {@code access_token} is used for HTTP-MCP and bare HTTP; the internal
 * {@code internal_token} is used for {@code /v1/control/*} and the same-UID
 * AF_UNIX bridge. They must never be equal, and rotation must produce a value
 * different from both the previous access token and the internal token.</p>
 */
final class SelfDeployTokens {
    static final int TOKEN_HEX_CHARS = 64;

    private SelfDeployTokens() {
    }

    static boolean isLowerHex64(String value) {
        if (value == null || value.length() != TOKEN_HEX_CHARS) {
            return false;
        }
        for (int i = 0; i < value.length(); i++) {
            char character = value.charAt(i);
            if ((character < '0' || character > '9')
                    && (character < 'a' || character > 'f')) {
                return false;
            }
        }
        return true;
    }

    static boolean validInitialPair(String accessToken, String internalToken) {
        return isLowerHex64(accessToken) && isLowerHex64(internalToken)
                && !accessToken.equals(internalToken);
    }

    static boolean validRotatedToken(String candidate, String oldAccessToken, String internalToken) {
        return isLowerHex64(candidate)
                && !candidate.equals(oldAccessToken)
                && !candidate.equals(internalToken);
    }

    /** Generates one 64-lowercase-hex token from {@link SecureRandom}. */
    static String generate(SecureRandom random) {
        if (random == null) {
            throw new IllegalArgumentException("random is required");
        }
        byte[] bytes = new byte[32];
        random.nextBytes(bytes);
        char[] digits = "0123456789abcdef".toCharArray();
        char[] output = new char[64];
        for (int i = 0; i < bytes.length; i++) {
            int value = bytes[i] & 0xff;
            output[i * 2] = digits[value >>> 4];
            output[i * 2 + 1] = digits[value & 0x0f];
        }
        return new String(output);
    }

    /**
     * Generates a fresh access token that is guaranteed different from both the
     * old access token and the internal token. The loop is bounded in practice
     * by the 2^256 token space; the guard only keeps a broken random source from
     * spinning forever.
     */
    static String generateRotated(SecureRandom random, String oldAccessToken, String internalToken) {
        for (int attempt = 0; attempt < 16; attempt++) {
            String candidate = generate(random);
            if (validRotatedToken(candidate, oldAccessToken, internalToken)) {
                return candidate;
            }
        }
        throw new IllegalStateException("unable to generate a distinct access token");
    }

    /** Generates a distinct initial pair. */
    static String[] generatePair(SecureRandom random) {
        for (int attempt = 0; attempt < 16; attempt++) {
            String accessToken = generate(random);
            String internalToken = generate(random);
            if (validInitialPair(accessToken, internalToken)) {
                return new String[]{accessToken, internalToken};
            }
        }
        throw new IllegalStateException("unable to generate distinct tokens");
    }
}
