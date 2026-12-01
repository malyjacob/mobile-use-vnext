package android

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// Device-level check of the fixed artifacts and the uiautomator lifecycle. It
// runs only when an operator names one explicitly selected device, so the
// ordinary test run never touches hardware. The host must forward the fixed RPC
// port; this check sets that forwarding up and removes it again. The setup and
// teardown steps are recorded in the stage verification record, not here.
const (
	liveU2JarEnv     = "MOBILE_USE_LIVE_U2_JAR"      // optional; the checked-in JAR otherwise
	liveU2DexEnv     = "MOBILE_USE_LIVE_APPLIST_DEX" // optional; the checked-in DEX otherwise
	liveU2StopSettle = 5 * time.Second
	liveU2Overall    = 4 * time.Minute
)

// liveArtifactPath resolves one fixed local artifact for the live check.
func liveArtifactPath(t *testing.T, envName, fallback string) string {
	t.Helper()
	if path := os.Getenv(envName); path != "" {
		return path
	}
	path := filepath.Join("..", "..", fallback)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the checked-in artifact %s is missing: %v", fallback, err)
	}
	return path
}

// liveU2Instances counts the device processes whose command line is exactly the
// fixed server entry point. A read failure is an error, never zero.
func liveU2Instances(ctx context.Context, d *Device) (int, error) {
	result, err := d.Shell(ctx, "ps -A -o ARGS")
	if err != nil {
		return 0, err
	}
	if result.ExitCode != 0 {
		return 0, newErr(CodeAvailability, "the process listing failed", nil)
	}
	lines := strings.Split(string(result.Stdout), "\n")
	if len(lines) < 2 {
		return 0, newErr(CodeAvailability, "the process listing was empty", nil)
	}
	count := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "app_process / "+u2MainClass {
			count++
		}
	}
	return count, nil
}

// liveRemoteStamp returns one device file's modification time in seconds. A
// second preparation that transfers again would move it.
func liveRemoteStamp(ctx context.Context, d *Device, path string) (string, error) {
	result, err := d.Shell(ctx, "stat -c %Y "+shellQuote(path))
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		return "", newErr(CodeAvailability, "the remote file stamp is unreadable", nil)
	}
	return strings.TrimSpace(string(result.Stdout)), nil
}

// TestLiveADBU2ArtifactAndLifecycle proves the ADB scenario on one real device:
// both fixed artifacts are copied when absent and reused when they match, one
// preparation keeps exactly one managed instance, the RPC stays usable after the
// preparation call returned, and the stop reports three separate facts (local
// handle released, port closed, device process gone).
func TestLiveADBU2ArtifactAndLifecycle(t *testing.T) {
	serial := os.Getenv(liveADBSerialEnv)
	if serial == "" {
		t.Skip("set " + liveADBSerialEnv + " to run the live artifact and lifecycle check")
	}
	adbPath := os.Getenv(liveADBPathEnv)
	if adbPath == "" {
		adbPath = defaultADBPath
	}
	port := defaultU2Port
	d, err := New(Config{
		AdbPath:        adbPath,
		Serial:         serial,
		U2Port:         port,
		LocalJarPath:   liveArtifactPath(t, liveU2JarEnv, filepath.Join("third_party", "uiautomator", "u2.jar")),
		AppListDexPath: liveArtifactPath(t, liveU2DexEnv, filepath.Join("third_party", "android-applist", "applist.dex")),
		Timeout:        liveCommandTimeout,
	}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), liveU2Overall)
	defer cancel()

	// This check kills matching project processes, replaces the fixed remote
	// artifacts and forwards the RPC port: it belongs to one phone this project
	// owns. A forward owned by another device on the same local port is refused
	// instead of being removed.
	local := "tcp:" + strconv.Itoa(port)
	before, err := exec.CommandContext(ctx, adbPath, "-s", serial, "forward", "--list").Output()
	if err != nil {
		t.Fatalf("adb forward --list: %v", err)
	}
	for _, line := range strings.Split(string(before), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[1] == local && fields[0] != serial {
			t.Fatalf("the local port %s is forwarded by another device", local)
		}
	}
	_ = exec.CommandContext(ctx, adbPath, "-s", serial, "forward", "--remove", local).Run()
	if out, err := exec.CommandContext(ctx, adbPath, "-s", serial, "forward", local, local).CombinedOutput(); err != nil {
		t.Fatalf("adb forward: %v (%q)", err, strings.TrimSpace(string(out)))
	}
	// The clean-up runs on every exit path: no server outlives a failed check and
	// only the forward this check established is removed.
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = d.StopU2(stopCtx)
		stopCancel()
		_ = exec.Command(adbPath, "-s", serial, "forward", "--remove", local).Run()
	})

	if err := d.Prepare(ctx); err != nil {
		t.Fatalf("Prepare: %v", err)
	}

	// Start from no project process and no remote copy, so the transfer path and
	// the single-instance rule are both observable.
	if err := d.launcher().StopRemote(ctx, 3*time.Second); err != nil {
		t.Fatalf("stopping a stale server: %v", err)
	}
	for _, path := range []string{d.remoteJarPath, d.remoteAppListPath} {
		if _, err := d.shellChecked(ctx, "rm -f "+shellQuote(path)); err != nil {
			t.Fatalf("removing the remote copy: %v", err)
		}
		if got := d.remoteHashOf(ctx, path); got != "" {
			t.Fatalf("the remote copy of %s must be absent before the check", path)
		}
	}

	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2: %v", err)
	}
	if got := d.remoteHashOf(ctx, d.remoteJarPath); got != expectedArtifactDigest() {
		t.Fatal("the copied JAR does not carry the pinned digest")
	}
	instances, err := liveU2Instances(ctx, d)
	if err != nil {
		t.Fatalf("instance read: %v", err)
	}
	if instances != 1 {
		t.Fatalf("managed instances=%d want exactly one", instances)
	}
	if !d.U2Ready(ctx) {
		t.Fatal("the RPC endpoint does not answer after preparation")
	}

	// The observation entry proves the RPC is usable after EnsureU2 returned.
	display, err := d.ProbeDisplay(ctx, device.DisplayTarget{})
	if err != nil {
		t.Fatalf("ProbeDisplay: %v", err)
	}
	if !display.Exists {
		t.Fatal("the primary display is not reported")
	}
	width, height, _, err := d.LogicalSize(ctx)
	if err != nil {
		t.Fatalf("LogicalSize: %v", err)
	}
	capture, err := d.Capture(ctx, device.Display{ID: 0, Width: width, Height: height})
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	if len(capture.Nodes) == 0 {
		t.Fatal("the hierarchy capture carried no node")
	}
	t.Logf("hierarchy nodes=%d", len(capture.Nodes))

	image, err := d.CaptureImage(ctx, display.SFID)
	if err != nil {
		t.Fatalf("CaptureImage: %v", err)
	}
	imageConfig, err := png.DecodeConfig(bytes.NewReader(image.Data))
	if err != nil || image.CapturedAt.IsZero() || imageConfig.Width != width || imageConfig.Height != height {
		t.Fatalf("screenshot width=%d height=%d timestamp=%t err=%v",
			imageConfig.Width, imageConfig.Height, !image.CapturedAt.IsZero(), err)
	}
	t.Logf("screenshot PNG %dx%d", imageConfig.Width, imageConfig.Height)

	// A second preparation reuses the healthy server: one instance, and the
	// device copy is not rewritten. The device reports mtime in whole seconds, so
	// the gap makes a rewrite visible.
	time.Sleep(1200 * time.Millisecond)
	jarStamp, err := liveRemoteStamp(ctx, d, d.remoteJarPath)
	if err != nil {
		t.Fatalf("remote JAR stamp: %v", err)
	}
	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2 again: %v", err)
	}
	instances, err = liveU2Instances(ctx, d)
	if err != nil {
		t.Fatalf("instance read after reuse: %v", err)
	}
	if instances != 1 {
		t.Fatalf("managed instances after reuse=%d want exactly one", instances)
	}
	again, err := liveRemoteStamp(ctx, d, d.remoteJarPath)
	if err != nil {
		t.Fatalf("remote JAR stamp after reuse: %v", err)
	}
	if again != jarStamp {
		t.Fatal("the reused remote JAR was rewritten")
	}

	// The DEX entry copies its own artifact once and reads the helper output.
	apps, err := d.AppList(ctx)
	if err != nil {
		t.Fatalf("AppList: %v", err)
	}
	if len(apps) == 0 {
		t.Fatal("the app list was empty")
	}
	if got := d.remoteHashOf(ctx, d.remoteAppListPath); got != AppListDexSHA256 {
		t.Fatal("the copied app list helper does not carry the pinned digest")
	}
	t.Logf("app list entries=%d", len(apps))

	// The stop reports three separate facts.
	d.mu.Lock()
	tracked := d.server != nil
	d.mu.Unlock()
	if !tracked {
		t.Fatal("the started server is not tracked before the stop")
	}
	if err := d.StopU2(ctx); err != nil {
		t.Fatalf("StopU2: %v", err)
	}
	d.mu.Lock()
	released := d.server == nil
	d.mu.Unlock()
	if !released {
		t.Fatal("the local handle was not released")
	}
	if d.U2Ready(ctx) {
		t.Fatal("the RPC endpoint still answers after the stop")
	}
	settleStarted := time.Now()
	deadline := settleStarted.Add(liveU2StopSettle)
	for {
		instances, err = liveU2Instances(ctx, d)
		if err != nil {
			t.Fatalf("instance read after the stop: %v", err)
		}
		if instances == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("managed instances=%d are still listed after the stop bound", instances)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("stop facts: local released, port closed, remote process gone after %v", time.Since(settleStarted))
}
