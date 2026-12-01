package com.mobileuse.vnext.probe;

import android.os.ParcelFileDescriptor;

import java.io.Closeable;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.concurrent.TimeUnit;

/**
 * Runs inside Shizuku's user-service process (UID 2000 for an ADB-backed
 * Shizuku). It only performs the fixed probe checks: identity, exact exit
 * codes, bounded sample streams and a real screenshot. Every method returns a
 * textual completion proof instead of throwing across Binder.
 */
public final class ProbeUserService extends IProbeUserService.Stub {

    private static final int MODE_FULL = 0;
    private static final int MODE_EARLY_CLOSE = 1;
    private static final int MODE_OVER_LIMIT = 2;
    private static final int EARLY_CLOSE_BYTES = 512 * 1024;
    private static final int CHUNK = 64 * 1024;
    private static final int SCREENSHOT_CAP = 24 * 1024 * 1024;

    public ProbeUserService() {
    }

    @Override
    public void destroy() {
        System.exit(0);
    }

    @Override
    public int pid() {
        return android.os.Process.myPid();
    }

    @Override
    public int uid() {
        return android.os.Process.myUid();
    }

    @Override
    public String identity() {
        String setype = "unavailable";
        try {
            setype = readText("/proc/self/attr/current", 256).trim();
        } catch (IOException ignored) {
            // The field stays "unavailable"; the uid/pid are still reported.
        }
        return "uid=" + uid() + ";pid=" + pid() + ";setype=" + setype;
    }

    @Override
    public int exitCode(String command) {
        try {
            Process process = new ProcessBuilder("/system/bin/sh", "-c", command)
                    .redirectErrorStream(true)
                    .start();
            drain(process.getInputStream(), 4096);
            return process.waitFor();
        } catch (IOException e) {
            return -1;
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return -1;
        }
    }

    @Override
    public String streamSample(ParcelFileDescriptor sink, int mode) {
        if (sink == null) {
            return "declared=0;wrote=0;sha256=;status=missing_sink";
        }
        long declared = ProbeSample.BYTES;
        long writeLimit = mode == MODE_EARLY_CLOSE ? EARLY_CLOSE_BYTES : ProbeSample.BYTES;
        if (mode != MODE_FULL && mode != MODE_EARLY_CLOSE && mode != MODE_OVER_LIMIT) {
            return "declared=" + declared + ";wrote=0;sha256=;status=bad_mode";
        }
        long wrote = 0;
        MessageDigest digest = sha256();
        String status = "ok";
        FileOutputStream out = null;
        try {
            out = new FileOutputStream(sink.getFileDescriptor());
            byte[] buffer = new byte[CHUNK];
            while (wrote < writeLimit) {
                int length = (int) Math.min(buffer.length, writeLimit - wrote);
                ProbeSample.fill(buffer, 0, length, (int) wrote);
                out.write(buffer, 0, length);
                digest.update(buffer, 0, length);
                wrote += length;
            }
            out.flush();
        } catch (IOException e) {
            status = "write_error";
        } finally {
            closeQuietly(out);
            closeQuietly(sink);
        }
        return "declared=" + declared + ";wrote=" + wrote
                + ";sha256=" + hex(digest.digest()) + ";status=" + status;
    }

    @Override
    public String streamScreenshot(ParcelFileDescriptor sink) {
        if (sink == null) {
            return "bytes=0;sha256=;cmd_exit=-1;status=missing_sink";
        }
        long written = 0;
        MessageDigest digest = sha256();
        int cmdExit = -1;
        String status = "ok";
        FileOutputStream out = null;
        Process process = null;
        try {
            process = new ProcessBuilder("/system/bin/screencap", "-p")
                    .redirectError(ProcessBuilder.Redirect.INHERIT)
                    .start();
            out = new FileOutputStream(sink.getFileDescriptor());
            InputStream in = process.getInputStream();
            byte[] buffer = new byte[CHUNK];
            while (true) {
                int read = in.read(buffer);
                if (read < 0) {
                    break;
                }
                if (written + read > SCREENSHOT_CAP) {
                    status = "too_large";
                    break;
                }
                out.write(buffer, 0, read);
                digest.update(buffer, 0, read);
                written += read;
            }
            in.close();
            if ("too_large".equals(status)) {
                process.destroy();
            }
            boolean finished = process.waitFor(15, TimeUnit.SECONDS);
            if (finished) {
                cmdExit = process.exitValue();
            } else {
                process.destroyForcibly();
                status = "cmd_timeout";
            }
            if (!"ok".equals(status)) {
                // Keep the bytes that were written; the app classifies the partial stream.
            } else {
                out.flush();
            }
        } catch (IOException e) {
            status = "write_error";
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            status = "interrupted";
        } finally {
            closeQuietly(out);
            closeQuietly(sink);
        }
        return "bytes=" + written + ";sha256=" + hex(digest.digest())
                + ";cmd_exit=" + cmdExit + ";status=" + status;
    }

    private static void drain(InputStream input, int limit) {
        try {
            byte[] buffer = new byte[512];
            int total = 0;
            while (total < limit) {
                int read = input.read(buffer);
                if (read < 0) {
                    return;
                }
                total += read;
            }
        } catch (IOException ignored) {
            // The exit code is the authoritative result.
        } finally {
            closeQuietly(input);
        }
    }

    private static String readText(String path, int limit) throws IOException {
        FileInputStream input = new FileInputStream(path);
        try {
            byte[] buffer = new byte[limit];
            int read = input.read(buffer);
            if (read <= 0) {
                return "";
            }
            return new String(buffer, 0, read, "UTF-8");
        } finally {
            closeQuietly(input);
        }
    }

    private static MessageDigest sha256() {
        try {
            return MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException("SHA-256 unavailable");
        }
    }

    private static String hex(byte[] bytes) {
        char[] digits = "0123456789abcdef".toCharArray();
        char[] out = new char[bytes.length * 2];
        for (int i = 0; i < bytes.length; i++) {
            int value = bytes[i] & 0xFF;
            out[i * 2] = digits[value >>> 4];
            out[i * 2 + 1] = digits[value & 0x0F];
        }
        return new String(out);
    }

    private static void closeQuietly(Closeable closeable) {
        if (closeable == null) {
            return;
        }
        try {
            closeable.close();
        } catch (IOException ignored) {
            // Best effort: the descriptor is already unusable.
        }
    }
}