package com.mobileuse.vnext;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;

/**
 * JVM checks for the extended CREATE_RESULT parsing and the degraded rotation
 * outcome semantics of RootDisplayConnection. The Android Parcel/Binder layer is
 * not instantiable on the plain JVM, so the wire order, optional tail read,
 * success-only recording and existing validation branches are guarded at source
 * level while the vocabulary rules run against RootDisplayProtocol directly.
 */
public final class RootDisplayConnectionRotationTest {
    public static void main(String[] args) throws Exception {
        oldHelperTailReadsDegraded();
        createResultUnpacksOptionalTail();
        outcomeIsRecordedOnlyOnSuccessfulCreate();
        existingValidationIsNotRelaxed();
        System.out.println("RootDisplayConnectionRotationTest passed");
    }

    private static void oldHelperTailReadsDegraded() {
        check(RootDisplayProtocol.rotationPolicy(false,
                        RootDisplayProtocol.ROTATION_POLICY_APPLIED)
                        == RootDisplayProtocol.ROTATION_POLICY_DEGRADED,
                "an old helper frame without the tail reads as degraded");
        check(!RootDisplayProtocol.ROTATION_OUTCOME_APPLIED.equals(RootDisplayProtocol.rotationOutcome(
                        RootDisplayProtocol.rotationPolicy(false,
                                RootDisplayProtocol.ROTATION_POLICY_APPLIED))),
                "a missing tail must never report rotation_policy_applied");
    }

    private static void createResultUnpacksOptionalTail() throws IOException {
        String connection = compact("RootDisplayConnection.java");
        check(connection.contains("privatevolatileStringrotationOutcome="
                        + "RootDisplayProtocol.ROTATION_OUTCOME_DEGRADED;"),
                "rotationOutcome starts as the degraded closed value");
        String resultCase = body(connection, "caseRootDisplayProtocol.CREATE_RESULT:{");
        int token = resultCase.indexOf("longresultToken=data.readLong();");
        int status = resultCase.indexOf("intresultStatus=data.readInt();");
        int id = resultCase.indexOf("intresultId=data.readInt();");
        int policy = resultCase.indexOf("intresultPolicy=data.readInt();");
        int available = resultCase.indexOf(
                "booleanhasRotationPolicy=data.dataAvail()>=Integer.BYTES;");
        int read = resultCase.indexOf("introtationPolicy=RootDisplayProtocol.rotationPolicy("
                + "hasRotationPolicy,hasRotationPolicy?data.readInt():0);");
        int finish = resultCase.indexOf("finishCreateResult(resultToken,resultStatus,resultId,"
                + "resultPolicy,rotationPolicy);");
        check(token >= 0 && status > token && id > status && policy > id,
                "the existing CREATE_RESULT fields stay in their original order");
        check(available > policy, "the tail presence is checked after the existing fields");
        check(read > available, "the optional tail is normalized only after the presence check");
        check(finish > read, "the normalized rotation policy reaches finishCreateResult");
        check(resultCase.contains("hasRotationPolicy?data.readInt():0"),
                "the tail int is read only when the sender supplied it");
        check(connection.contains("StringrotationOutcome(){returnrotationOutcome;}"),
                "rotationOutcome() mirrors the imeOutcome() accessor style");
    }

    private static void outcomeIsRecordedOnlyOnSuccessfulCreate() throws IOException {
        String connection = compact("RootDisplayConnection.java");
        String finish = body(connection, "privatevoidfinishCreateResult(longtoken,intstatus,"
                + "intid,intpolicy,introtationPolicy)");
        int success = finish.indexOf("if(displayCreated&&(allowImeDegrade"
                + "||policy==RootDisplayProtocol.IME_HIDE)){");
        int recorded = finish.indexOf(
                "rotationOutcome=RootDisplayProtocol.rotationOutcome(rotationPolicy);");
        int failure = finish.indexOf("}else{error=createError(");
        check(success >= 0, "the existing successful-create branch remains");
        check(recorded > success && failure > recorded,
                "rotationOutcome is recorded inside the successful-create branch only");
        check(!finish.substring(failure).contains("rotationOutcome="),
                "a failed create keeps the degraded rotation outcome");
        check(count(connection, "rotationOutcome=") == 2,
                "rotationOutcome is only initialized degraded and assigned once on success");
        check(!connection.contains("rotationOutcome=RootDisplayProtocol.ROTATION_OUTCOME_APPLIED"),
                "the connection never hard-codes the applied outcome");
    }

    private static void existingValidationIsNotRelaxed() throws IOException {
        String connection = compact("RootDisplayConnection.java");
        String finish = body(connection, "privatevoidfinishCreateResult(longtoken,intstatus,"
                + "intid,intpolicy,introtationPolicy)");
        check(finish.contains("booleandisplayCreated=status==RootDisplayProtocol.RESULT_OK"
                        + "&&id>0&&capability!=null&&!gate.cancelled()&&!stopped;"),
                "the display-created gate is unchanged");
        check(finish.contains("if(displayCreated&&(allowImeDegrade"
                        + "||policy==RootDisplayProtocol.IME_HIDE)){"),
                "the IME requirement condition is unchanged");
        check(finish.contains("else{error=createError(status==RootDisplayProtocol.RESULT_OK"
                        + "?RootDisplayProtocol.RESULT_CREATE_FAILED:status);}"),
                "create errors keep the existing mapping");
        check(count(connection, "allowImeDegrade||policy==RootDisplayProtocol.IME_HIDE") == 2,
                "both create and verify keep the same IME validation condition");
    }

    private static String compact(String name) throws IOException {
        String raw = new String(Files.readAllBytes(source(name)), StandardCharsets.UTF_8);
        return raw.replaceAll("(?s)/\\*.*?\\*/", "")
                .replaceAll("(?m)//.*$", "")
                .replaceAll("\\s+", "");
    }

    private static Path source(String name) {
        String override = System.getProperty("mobileuse.androidMain");
        if (override != null && !override.isEmpty()) {
            return Paths.get(override, "com", "mobileuse", "vnext", name);
        }
        try {
            Path location = Paths.get(RootDisplayConnectionRotationTest.class.getProtectionDomain()
                    .getCodeSource().getLocation().toURI());
            Path found = findFrom(location, name);
            if (found != null) return found;
        } catch (Exception ignored) {
            // Fall back to the working directory below.
        }
        Path found = findFrom(Paths.get(System.getProperty("user.dir")).toAbsolutePath(), name);
        if (found != null) return found;
        throw new IllegalStateException("Android main source not found: " + name);
    }

    private static Path findFrom(Path start, String name) {
        for (Path current = start; current != null; current = current.getParent()) {
            Path direct = current.resolve("com/mobileuse/vnext").resolve(name);
            if (Files.isRegularFile(direct)) return direct;
            Path local = current.resolve("app/src/main/java/com/mobileuse/vnext").resolve(name);
            if (Files.isRegularFile(local)) return local;
            Path nested = current.resolve("android-control/app/src/main/java/com/mobileuse/vnext")
                    .resolve(name);
            if (Files.isRegularFile(nested)) return nested;
        }
        return null;
    }

    private static String body(String compact, String signature) {
        int start = compact.indexOf(signature);
        if (start < 0) throw new AssertionError("missing member: " + signature);
        int open = compact.indexOf('{', start);
        if (open < 0) throw new AssertionError("missing body: " + signature);
        int depth = 0;
        for (int i = open; i < compact.length(); i++) {
            char current = compact.charAt(i);
            if (current == '{') depth++;
            else if (current == '}' && --depth == 0) {
                return compact.substring(open + 1, i);
            }
        }
        throw new AssertionError("unbalanced member: " + signature);
    }

    private static int count(String text, String needle) {
        int total = 0;
        for (int index = text.indexOf(needle); index >= 0;
                index = text.indexOf(needle, index + needle.length())) {
            total++;
        }
        return total;
    }

    private static void check(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }
}
