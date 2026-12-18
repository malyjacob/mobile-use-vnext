package com.mobileuse.vnext;

import java.security.SecureRandom;

/**
 * Host-JVM checks for the two-token rules and the atomic rotation document
 * shape. The rotation test renders the same documents the Android store writes.
 *
 * <p>Reverse control: {@link #rotationRejectsOldAndInternal()} fails if the
 * rotated token is allowed to equal either the previous access token or the
 * internal token; {@link #rotationKeepsInternalTokenAndConnection()} fails if
 * rotation accidentally rewrites the control token or connection document.</p>
 */
public final class SelfDeployTokensTest {
    private static final String OLD_ACCESS =
            "1111111111111111111111111111111111111111111111111111111111111111";
    private static final String INTERNAL =
            "2222222222222222222222222222222222222222222222222222222222222222";

    public static void main(String[] args) {
        rejectsMalformedTokens();
        acceptsDistinctPair();
        rotationRejectsOldAndInternal();
        generationProducesLowerHex();
        rotationKeepsInternalTokenAndConnection();
        System.out.println("SelfDeployTokensTest passed");
    }

    private static void rejectsMalformedTokens() {
        check(!SelfDeployTokens.isLowerHex64(null), "null is not a token");
        check(!SelfDeployTokens.isLowerHex64("abc"), "short value is not a token");
        check(!SelfDeployTokens.isLowerHex64(
                "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
                "uppercase is rejected");
        check(!SelfDeployTokens.validInitialPair(OLD_ACCESS, OLD_ACCESS),
                "the two tokens must differ");
    }

    private static void acceptsDistinctPair() {
        check(SelfDeployTokens.validInitialPair(OLD_ACCESS, INTERNAL),
                "two distinct lower-hex tokens are valid");
    }

    private static void rotationRejectsOldAndInternal() {
        check(!SelfDeployTokens.validRotatedToken(OLD_ACCESS, OLD_ACCESS, INTERNAL),
                "a rotation cannot reuse the old access token");
        check(!SelfDeployTokens.validRotatedToken(INTERNAL, OLD_ACCESS, INTERNAL),
                "a rotation cannot reuse the internal token");
        check(SelfDeployTokens.validRotatedToken(
                "3333333333333333333333333333333333333333333333333333333333333333",
                OLD_ACCESS, INTERNAL), "a fresh distinct token is valid");
    }

    private static void generationProducesLowerHex() {
        SecureRandom random = new SecureRandom();
        String[] pair = SelfDeployTokens.generatePair(random);
        check(SelfDeployTokens.validInitialPair(pair[0], pair[1]), "generated pair is valid");
        String rotated = SelfDeployTokens.generateRotated(random, pair[0], pair[1]);
        check(SelfDeployTokens.validRotatedToken(rotated, pair[0], pair[1]),
                "generated rotation is valid");
    }

    private static void rotationKeepsInternalTokenAndConnection() {
        SelfDeployConfigDocument before = new SelfDeployConfigDocument(
                "/data/user/0/com.mobileuse.vnext/files/self-deploy",
                OLD_ACCESS, INTERNAL, 8);
        String beforeConnection = before.connectionJson();
        String beforeService = before.serviceJson();
        check(beforeService.contains("\"maintenance\":{\"evidence_enabled\":false}"), "default diagnostic flag must be off");
        String enabledService = before.serviceJson(true);
        check(enabledService.contains("\"evidence_enabled\":true"), "maintenance build enables flag");
        check(enabledService.replace("\"evidence_enabled\":true", "\"evidence_enabled\":false").equals(beforeService),
                "enabling evidence must preserve credentials, paths and timeouts");
        String beforeMcp = before.mcpJson();
        String newAccess =
                "4444444444444444444444444444444444444444444444444444444444444444";
        SelfDeployConfigDocument after = before.withAccessToken(newAccess);
        check(after.connectionJson().equals(beforeConnection),
                "rotation must not rewrite connection.json");
        check(after.serviceJson().contains(newAccess), "config.json carries the new token");
        check(!after.serviceJson().contains(OLD_ACCESS), "old access token disappears from config.json");
        check(after.mcpJson().contains(newAccess), "mcp-config.json carries the new token");
        check(!after.mcpJson().contains(OLD_ACCESS), "old access token disappears from mcp-config.json");
        check(after.serviceJson().contains(INTERNAL), "internal token is retained in config.json");
        check(beforeService.contains(OLD_ACCESS) && beforeMcp.contains(OLD_ACCESS),
                "baseline documents carried the old token");
    }

    private static void check(boolean condition, String message) {
        if (!condition) {
            throw new AssertionError(message);
        }
    }
}
