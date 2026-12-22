package com.mobileuse.vnext;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;

/**
 * JVM checks for the virtual-display single-screen rotation policy and its
 * cross-process diagnostic tail: pure protocol vocabulary/compatibility plus
 * structural guards for the Android-dependent helper wiring.
 */
public final class DisplayRotationPolicyTest {
    public static void main(String[] args) throws Exception {
        protocolVocabularyIsClosedAndDegradesByDefault();
        policyTargetsOnlyCreatedDisplays();
        helperAppliesPolicyAfterImeForOwnedDisplay();
        helperReflectionShapeAndFallback();
        createResultCarriesRotationPolicyTail();
        System.out.println("DisplayRotationPolicyTest passed");
    }

    private static void protocolVocabularyIsClosedAndDegradesByDefault() {
        check(RootDisplayProtocol.ROTATION_POLICY_DEGRADED == 0,
                "the degraded rotation policy is the zero wire value");
        check(RootDisplayProtocol.ROTATION_POLICY_APPLIED == 1,
                "the applied rotation policy is the applied wire value");
        check(!RootDisplayProtocol.ROTATION_OUTCOME_APPLIED
                        .equals(RootDisplayProtocol.ROTATION_OUTCOME_DEGRADED),
                "the two diagnostic outcome strings stay distinct");
        check("rotation_policy_applied".equals(RootDisplayProtocol.ROTATION_OUTCOME_APPLIED),
                "the applied outcome uses the closed diagnostic vocabulary");
        check("rotation_policy_degraded".equals(RootDisplayProtocol.ROTATION_OUTCOME_DEGRADED),
                "the degraded outcome uses the closed diagnostic vocabulary");

        check(RootDisplayProtocol.rotationPolicy(RootDisplayProtocol.ROTATION_POLICY_APPLIED)
                        == RootDisplayProtocol.ROTATION_POLICY_APPLIED,
                "an explicit applied value stays applied");
        check(RootDisplayProtocol.rotationPolicy(RootDisplayProtocol.ROTATION_POLICY_DEGRADED)
                        == RootDisplayProtocol.ROTATION_POLICY_DEGRADED,
                "an explicit degraded value stays degraded");
        for (int unknown : new int[] { 2, 3, -1, Integer.MIN_VALUE, Integer.MAX_VALUE }) {
            check(RootDisplayProtocol.rotationPolicy(unknown)
                            == RootDisplayProtocol.ROTATION_POLICY_DEGRADED,
                    "unknown rotation policy values must degrade: " + unknown);
        }

        // 旧 helper 的 CREATE_RESULT 没有尾部字段：缺失必须按 DEGRADED 处理。
        check(RootDisplayProtocol.rotationPolicy(false,
                        RootDisplayProtocol.ROTATION_POLICY_APPLIED)
                        == RootDisplayProtocol.ROTATION_POLICY_DEGRADED,
                "a missing trailing field must never read as applied");
        check(RootDisplayProtocol.rotationPolicy(true,
                        RootDisplayProtocol.ROTATION_POLICY_APPLIED)
                        == RootDisplayProtocol.ROTATION_POLICY_APPLIED,
                "a present applied trailing field is applied");
        check(RootDisplayProtocol.rotationPolicy(true, 9)
                        == RootDisplayProtocol.ROTATION_POLICY_DEGRADED,
                "a present but unknown trailing field degrades");
        check(RootDisplayProtocol.rotationPolicy(false,
                        RootDisplayProtocol.ROTATION_POLICY_DEGRADED)
                        == RootDisplayProtocol.ROTATION_POLICY_DEGRADED,
                "a missing degraded field stays degraded");

        check("rotation_policy_applied".equals(RootDisplayProtocol.rotationOutcome(
                        RootDisplayProtocol.ROTATION_POLICY_APPLIED)),
                "applied maps to rotation_policy_applied");
        check("rotation_policy_degraded".equals(RootDisplayProtocol.rotationOutcome(
                        RootDisplayProtocol.ROTATION_POLICY_DEGRADED)),
                "degraded maps to rotation_policy_degraded");
        check("rotation_policy_degraded".equals(RootDisplayProtocol.rotationOutcome(42)),
                "unknown outcomes map to rotation_policy_degraded");

        // 反向对照：若缺失字段被当作 applied，或未知值被原样回传，以上断言会失败。
        check(!RootDisplayProtocol.ROTATION_OUTCOME_APPLIED.equals(RootDisplayProtocol.rotationOutcome(
                        RootDisplayProtocol.rotationPolicy(false,
                                RootDisplayProtocol.ROTATION_POLICY_APPLIED))),
                "an old helper frame must not report rotation_policy_applied");
    }

    private static void policyTargetsOnlyCreatedDisplays() {
        check(RootDisplayProtocol.rotationPolicyTarget(1), "display 1 is eligible");
        check(RootDisplayProtocol.rotationPolicyTarget(1064), "a virtual display id is eligible");
        check(RootDisplayProtocol.rotationPolicyTarget(Integer.MAX_VALUE),
                "the maximum positive display id is eligible");
        check(!RootDisplayProtocol.rotationPolicyTarget(0),
                "the primary display (id 0) must never receive the policy");
        check(!RootDisplayProtocol.rotationPolicyTarget(-1), "negative ids are rejected");
        check(!RootDisplayProtocol.rotationPolicyTarget(Integer.MIN_VALUE),
                "the minimum display id is rejected");
    }

    private static void helperAppliesPolicyAfterImeForOwnedDisplay() throws IOException {
        String helper = compact("DisplayHelperCore.java");
        String create = body(helper, "privateCreatedcreateDisplay(");
        int createdCheck = create.indexOf("if(id<=0){thrownewIllegalStateException(\"display_create_failed\");}");
        int ime = create.indexOf("intpolicy=applyImePolicy(id,imeMode);");
        int rotation = create.indexOf("introtationPolicy=applyRotationPolicy(id);");
        int created = create.indexOf("returnnewCreated(id,policy,rotationPolicy);");
        check(createdCheck >= 0, "createDisplay still rejects a non-positive display id");
        check(ime >= 0, "createDisplay still applies the IME policy");
        check(rotation > ime,
                "applyRotationPolicy must run after applyImePolicy on the new virtual display");
        check(created > rotation,
                "the rotation policy result is returned with the created display");
        check(createdCheck < ime && createdCheck < rotation,
                "the non-positive id guard precedes both display policies");

        check(helper.contains("privatestaticfinalintFIXED_TO_USER_ROTATION_DISABLED=1;"),
                "fixed-to-user-rotation disabled uses the Android constant 1");
        check(helper.contains("privatestaticfinalintUSER_ROTATION_LOCKED=0;"),
                "the user rotation lock uses ROTATION_0 (0)");
        check(helper.contains("privatestaticfinalStringROTATION_POLICY_CALLER=\"MobileUseVirtualDisplay\";"),
                "the freeze caller is the fixed controlled tag");

        String policy = body(helper, "privatestaticintapplyRotationPolicy(intid)");
        check(policy.startsWith("if(!RootDisplayProtocol.rotationPolicyTarget(id))"
                        + "{returnRootDisplayProtocol.ROTATION_POLICY_DEGRADED;}"),
                "the helper rejects display 0 and any non-positive id before reflection");
        check(!policy.contains("throw"),
                "rotation policy failures must degrade instead of throwing");
    }

    private static void helperReflectionShapeAndFallback() throws IOException {
        String helper = compact("DisplayHelperCore.java");
        String policy = body(helper, "privatestaticintapplyRotationPolicy(intid)");
        check(policy.contains("Objectwm=Class.forName(\"android.view.IWindowManager$Stub\")"
                        + ".getMethod(\"asInterface\",IBinder.class).invoke(null,service(\"window\"));"),
                "the helper resolves the window manager through the fixed IWindowManager stub");
        check(policy.contains("Class<?>windowApi=Class.forName(\"android.view.IWindowManager\");"),
                "the helper reflects the fixed IWindowManager interface");
        int setFixed = policy.indexOf(".getMethod(\"setFixedToUserRotation\",int.class,int.class)");
        int freeze = policy.indexOf(".getMethod(\"freezeDisplayRotation\"");
        check(setFixed >= 0, "setFixedToUserRotation(int, int) is reflected");
        check(freeze > setFixed, "freezeDisplayRotation is invoked after setFixedToUserRotation");
        check(policy.contains("windowApi.getMethod(\"setFixedToUserRotation\",int.class,int.class)"
                        + ".invoke(wm,id,FIXED_TO_USER_ROTATION_DISABLED);"),
                "setFixedToUserRotation receives display id and DISABLED(1)");
        check(policy.contains("windowApi.getMethod(\"freezeDisplayRotation\",int.class,int.class,String.class)"
                        + ".invoke(wm,id,USER_ROTATION_LOCKED,ROTATION_POLICY_CALLER);"),
                "freezeDisplayRotation prefers the three-argument overload with ROTATION_0");
        int threeArg = policy.indexOf("\"freezeDisplayRotation\",int.class,int.class,String.class");
        int fallback = policy.indexOf("catch(NoSuchMethodExceptionlegacy){"
                + "windowApi.getMethod(\"freezeDisplayRotation\",int.class,int.class)"
                + ".invoke(wm,id,USER_ROTATION_LOCKED);}");
        check(threeArg >= 0 && fallback > threeArg,
                "a missing three-argument freeze overload falls back to the two-argument call");
        check(policy.contains("catch(ReflectiveOperationException|RuntimeExceptiondegraded)"
                        + "{returnRootDisplayProtocol.ROTATION_POLICY_DEGRADED;}"),
                "any reflection or invocation failure degrades safely");
        check(policy.contains("returnRootDisplayProtocol.ROTATION_POLICY_APPLIED;}catch("),
                "only a completed setFixedToUserRotation + freeze sequence reports applied");
    }

    private static void createResultCarriesRotationPolicyTail() throws IOException {
        String helper = compact("DisplayHelperCore.java");
        String runCreate = body(helper, "privatevoidrunCreate(");
        check(runCreate.contains("introtationPolicy=RootDisplayProtocol.ROTATION_POLICY_DEGRADED;"),
                "the create path starts with the degraded rotation policy");
        check(runCreate.contains("rotationPolicy=created.rotationPolicy;"),
                "the helper's rotation policy is carried out of createDisplay");
        check(runCreate.contains("sendCreateResult(request,status,"
                        + "status==RootDisplayProtocol.RESULT_OK?display:-1,"
                        + "status==RootDisplayProtocol.RESULT_OK?policy:-1,"
                        + "status==RootDisplayProtocol.RESULT_OK?rotationPolicy"
                        + ":RootDisplayProtocol.ROTATION_POLICY_DEGRADED);"),
                "CREATE_RESULT sends the rotation policy tail, forced to degraded on failure");

        String sender = body(helper, "privatebooleansendCreateResult(longrequest,intstatus,"
                + "intdisplay,intpolicy,introtationPolicy)");
        check(sender.contains("data.writeInt(policy);data.writeInt(rotationPolicy);"),
                "the rotation policy is written after the existing IME policy field");
        check(sender.contains("returnsendEvent(RootDisplayProtocol.CREATE_RESULT,data);"),
                "the extended payload uses the existing CREATE_RESULT event");
        String legacy = body(helper, "privatebooleansendCreateResult(longrequest,intstatus,"
                + "intdisplay,intpolicy)");
        check(legacy.contains("returnsendCreateResult(request,status,display,policy,"
                        + "RootDisplayProtocol.ROTATION_POLICY_DEGRADED);"),
                "failure paths still send a degraded rotation policy tail");

        check(helper.contains("finalintrotationPolicy;"),
                "Created carries the rotation policy result");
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
            Path location = Paths.get(DisplayRotationPolicyTest.class.getProtectionDomain()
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

    private static void check(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }
}
