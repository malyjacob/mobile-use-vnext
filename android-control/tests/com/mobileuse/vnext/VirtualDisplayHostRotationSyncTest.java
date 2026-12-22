package com.mobileuse.vnext;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;

/**
 * JVM checks for the VirtualDisplayHost rotation descriptor and renderer sync
 * wiring: natural dimensions stay process-local, the Shizuku descriptor reports
 * rotation-adjusted logical dimensions with a swap fallback, and the current
 * generation rotation is pushed on create and on display changes.
 */
public final class VirtualDisplayHostRotationSyncTest {
    public static void main(String[] args) throws Exception {
        diagnosticLogDeclaresRotationPolicyEvent();
        descriptorCarriesNaturalSizeWithoutJsonLeak();
        shizukuDescriptorReportsLogicalSizeWithFallback();
        finishCreateLogsPolicyAndSyncsRenderer();
        onDisplayChangedSyncsRendererAndStillNotifies();
        System.out.println("VirtualDisplayHostRotationSyncTest passed");
    }

    private static void diagnosticLogDeclaresRotationPolicyEvent() throws IOException {
        String log = compact("DiagnosticLog.java");
        check(log.contains("DISPLAY_ROTATION_POLICY(\"display.rotation_policy\")"),
                "DiagnosticLog declares the display.rotation_policy controlled event");
        check(log.contains("DISPLAY_CREATED(\"display.created\"),"
                        + "DISPLAY_ROTATION_POLICY(\"display.rotation_policy\"),"
                        + "DISPLAY_VISIBLE(\"display.visible\")"),
                "the new event stays inside the existing display event group");
    }

    private static void descriptorCarriesNaturalSizeWithoutJsonLeak() throws IOException {
        String host = compact("VirtualDisplayHost.java");
        String descriptor = body(host, "staticfinalclassDescriptor{");
        check(descriptor.contains("finalintnaturalWidth;finalintnaturalHeight;"),
                "Descriptor exposes naturalWidth and naturalHeight");
        check(descriptor.contains("Descriptor(intid,intw,inth,intdpi,intr,Stringepoch)"
                        + "{this(id,w,h,dpi,r,epoch,w,h);}"),
                "the original six-argument constructor still delegates with natural defaults");
        check(descriptor.contains("Descriptor(intid,intw,inth,intdpi,intr,Stringepoch,"
                        + "intnaturalW,intnaturalH){"),
                "an eight-argument constructor accepts explicit natural dimensions");
        check(descriptor.contains("naturalWidth=naturalW;naturalHeight=naturalH;"),
                "natural dimensions are stored read-only on the descriptor");

        String json = body(descriptor, "JSONObjecttoJson()throwsJSONException");
        for (String key : new String[] { "display_id", "width", "height", "density_dpi",
                "rotation", "generation" }) {
            check(json.contains("\"" + key + "\""), "toJson keeps the contract key " + key);
        }
        check(!json.contains("natural"),
                "naturalWidth/naturalHeight must never enter the control sync JSON");
        // 反向对照：若 toJson 写入自然尺寸，上面的 negative 断言会失败。
        check(descriptor.contains("naturalWidth"),
                "the reverse control requires the field to exist on the descriptor");
    }

    private static void shizukuDescriptorReportsLogicalSizeWithFallback() throws IOException {
        String host = compact("VirtualDisplayHost.java");
        String descriptor = body(host, "Descriptordescriptor()");
        check(descriptor.contains("if(candidate.shizuku){"),
                "the Shizuku branch is identifiable");
        check(descriptor.contains("intwidth=candidate.width;intheight=candidate.height;"),
                "the logical size starts from the created natural size");
        check(descriptor.contains("Displayvisible=manager.getDisplay(candidate.id);"),
                "the Shizuku branch reads the visible display");
        check(descriptor.contains("visible.getRealMetrics(metrics);"),
                "the Shizuku branch asks Display.getRealMetrics for the logical size");
        check(descriptor.contains("measured=metrics.widthPixels>0&&metrics.heightPixels>0;"),
                "zero metrics are rejected as unavailable");
        check(descriptor.contains("catch(RuntimeExceptionunavailable){measured=false;}"),
                "a metrics read failure falls back instead of failing the descriptor");
        check(descriptor.contains("if(measured){width=metrics.widthPixels;"
                        + "height=metrics.heightPixels;}elseif(rotation==Surface.ROTATION_90"
                        + "||rotation==Surface.ROTATION_270){width=candidate.height;"
                        + "height=candidate.width;}"),
                "unavailable metrics swap natural dimensions for 90/270 rotations");
        check(!descriptor.contains("elseif(rotation==Surface.ROTATION_180)"
                        + "{width=candidate.height;"),
                "rotation 180 keeps the natural width/height pair");
        check(descriptor.contains("returnnewDescriptor(candidate.id,width,height,"
                        + "candidate.density,rotation,candidate.generation,"
                        + "candidate.width,candidate.height);"),
                "the Shizuku descriptor reports logical size and keeps natural size");
        check(descriptor.contains("returnnewDescriptor(candidate.id,metrics.widthPixels,"
                        + "metrics.heightPixels,metrics.densityDpi,display.getRotation(),"
                        + "candidate.generation,candidate.width,candidate.height);"),
                "the root descriptor also keeps natural width/height alongside real metrics");
    }

    private static void finishCreateLogsPolicyAndSyncsRenderer() throws IOException {
        String host = compact("VirtualDisplayHost.java");
        String finish = body(host, "privatevoidfinishCreate(Attemptattempt,intid,Stringfailure)");
        String created = "DiagnosticLog.event(DiagnosticLog.Event.DISPLAY_CREATED,null,"
                + "attempt.connection.imeOutcome(),-1,id,attempt.generation);";
        String policy = "DiagnosticLog.event(DiagnosticLog.Event.DISPLAY_ROTATION_POLICY,null,"
                + "attempt.connection.rotationOutcome(),-1,id,attempt.generation);";
        check(finish.contains(created),
                "DISPLAY_CREATED keeps its imeOutcome field unchanged");
        check(!created.contains("rotationOutcome"),
                "DISPLAY_CREATED is not overwritten with the rotation outcome");
        check(finish.contains(policy),
                "DISPLAY_ROTATION_POLICY is written next to DISPLAY_CREATED");
        int createdIndex = finish.indexOf(created);
        int policyIndex = finish.indexOf(policy);
        check(policyIndex > createdIndex,
                "DISPLAY_ROTATION_POLICY follows DISPLAY_CREATED as an independent event");
        String sync = "if(renderer!=null&&!rendererClosed){"
                + "renderer.setGenerationRotation(attempt.generation,rotationOf(id));}";
        check(finish.contains(sync), "finishCreate pushes the created display rotation");
        int syncIndex = finish.indexOf(sync);
        int notifyIndex = finish.lastIndexOf("listener.onDisplayChanged(null);");
        check(syncIndex > finish.indexOf("attempt.ready=true;"),
                "the rotation sync runs after the attempt becomes ready");
        check(syncIndex < notifyIndex,
                "the rotation sync precedes notifying the control listener");
    }

    private static void onDisplayChangedSyncsRendererAndStillNotifies() throws IOException {
        String host = compact("VirtualDisplayHost.java");
        String changed = body(host, "publicvoidonDisplayChanged(intid)");
        check(changed.equals("if(current!=null&&current.id==id&&current.ready){"
                        + "if(renderer!=null&&!rendererClosed){"
                        + "renderer.setGenerationRotation(current.generation,rotationOf(id));}"
                        + "listener.onDisplayChanged(null);}"),
                "onDisplayChanged syncs the current generation rotation before notifying");
        int syncCalls = count(host, "setGenerationRotation(");
        check(syncCalls == 2,
                "the renderer rotation is synchronized only on create and display change");
        String rotation = body(host, "privateintrotationOf(intid)");
        check(rotation.contains("Displaydisplay=manager.getDisplay(id);"
                        + "returndisplay!=null&&display.isValid()?display.getRotation():0;"),
                "rotationOf reads a valid display rotation with a zero fallback");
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
            Path location = Paths.get(VirtualDisplayHostRotationSyncTest.class
                    .getProtectionDomain().getCodeSource().getLocation().toURI());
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
