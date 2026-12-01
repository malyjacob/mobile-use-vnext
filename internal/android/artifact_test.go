package android

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// remoteDigests is a scripted short-command executor whose only device fact is
// the digest of fixed artifact paths. A path absent from digests models a
// missing or unreadable device copy.
type remoteDigests struct {
	digests map[string]string
	shells  []string
}

func (r *remoteDigests) RunShell(_ context.Context, _ time.Duration, command string) (ShellResult, error) {
	r.shells = append(r.shells, command)
	path := strings.Trim(strings.TrimPrefix(command, "sha256sum "), "'")
	if sum, ok := r.digests[path]; ok {
		return ShellResult{Stdout: []byte(sum + "  " + path + "\n")}, nil
	}
	return ShellResult{ExitCode: 1}, nil
}

func (r *remoteDigests) VerifyReceiptCapability(context.Context) error { return nil }

func (r *remoteDigests) InvalidateReceiptCapability(context.Context) {}

func (r *remoteDigests) RunReceipted(context.Context, time.Duration, string) (
	ShellResult, device.DispatchReceipt, error,
) {
	return ShellResult{}, device.DispatchNotDispatched,
		newErr(CodeAvailability, "this fixture runs no receipted command", nil)
}

// artifactCopy records every copy and optionally makes the device copy land, the
// way a real transfer would.
type artifactCopy struct {
	calls  []string
	onPush func(remotePath string) error
}

func (c *artifactCopy) PushFile(_ context.Context, localPath, remotePath string) error {
	c.calls = append(c.calls, localPath+" -> "+remotePath)
	if c.onPush != nil {
		return c.onPush(remotePath)
	}
	return nil
}

// artifactDevice returns one Device whose transport facts are fully scripted:
// no adb process and no device is touched.
func artifactDevice(t *testing.T) (*Device, *remoteDigests, *artifactCopy) {
	t.Helper()
	d, err := New(Config{Serial: "artifact-fixture"}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	remote := &remoteDigests{digests: map[string]string{}}
	copyFixture := &artifactCopy{}
	d.exec = remote
	d.transport = copyFixture
	return d, remote, copyFixture
}

// TestEnsurePinnedArtifactReusesMatchingCopy proves a matching device copy is
// used as is: exactly one digest read and zero transfers.
func TestEnsurePinnedArtifactReusesMatchingCopy(t *testing.T) {
	d, remote, copyFixture := artifactDevice(t)
	d.localJarPath = makePinnedJar(t)
	remote.digests[d.remoteJarPath] = expectedArtifactDigest()

	if err := d.ensurePinnedArtifact(t.Context(), u2Artifact(d.localJarPath, d.remoteJarPath)); err != nil {
		t.Fatalf("ensurePinnedArtifact: %v", err)
	}
	if len(copyFixture.calls) != 0 {
		t.Fatalf("a matching copy must not transfer: %v", copyFixture.calls)
	}
	if len(remote.shells) != 1 {
		t.Fatalf("digest reads=%v want one", remote.shells)
	}
}

// TestEnsurePinnedArtifactPushesMissingCopyOnce proves a missing copy is
// transferred exactly once and re-verified before it is used.
func TestEnsurePinnedArtifactPushesMissingCopyOnce(t *testing.T) {
	d, remote, copyFixture := artifactDevice(t)
	d.localJarPath = makePinnedJar(t)
	want := expectedArtifactDigest()
	copyFixture.onPush = func(remotePath string) error {
		remote.digests[remotePath] = want
		return nil
	}

	if err := d.ensurePinnedArtifact(t.Context(), u2Artifact(d.localJarPath, d.remoteJarPath)); err != nil {
		t.Fatalf("ensurePinnedArtifact: %v", err)
	}
	if len(copyFixture.calls) != 1 {
		t.Fatalf("transfers=%v want exactly one", copyFixture.calls)
	}
	if !strings.HasSuffix(copyFixture.calls[0], " -> "+d.remoteJarPath) {
		t.Fatalf("transfer target=%q", copyFixture.calls[0])
	}
	if len(remote.shells) != 2 {
		t.Fatalf("digest reads=%v want one before and one after the transfer", remote.shells)
	}
}

// TestEnsureU2RejectsCopyThatDoesNotVerify is the reverse-control anchor: the
// fixture reports a successful transfer while the device copy never appears, so
// the server must not be started.
func TestEnsureU2RejectsCopyThatDoesNotVerify(t *testing.T) {
	d, _, copyFixture := artifactDevice(t)
	d.localJarPath = makePinnedJar(t)
	launcher := &fakeU2Launcher{base: "http://127.0.0.1:1"}
	d.u2 = launcher

	err := d.EnsureU2(t.Context())
	if CodeOf(err) != CodeArtifact {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "did not verify") {
		t.Fatalf("error=%v want the re-verification refusal", err)
	}
	if len(copyFixture.calls) != 1 {
		t.Fatalf("transfers=%v want exactly one", copyFixture.calls)
	}
	if launcher.starts != 0 {
		t.Fatalf("starts=%d want zero after an unverified copy", launcher.starts)
	}
	d.mu.Lock()
	tracked := d.server != nil
	d.mu.Unlock()
	if tracked {
		t.Fatal("an unverified copy must not leave a tracked server")
	}
}

// TestEnsureAppListReusesMatchingHelper proves the DEX entry keeps its own
// trigger and reuse rule.
func TestEnsureAppListReusesMatchingHelper(t *testing.T) {
	d, remote, copyFixture := artifactDevice(t)
	d.appListPath = pinnedAppListPath(t)
	remote.digests[d.remoteAppListPath] = AppListDexSHA256

	if err := d.EnsureAppList(t.Context()); err != nil {
		t.Fatalf("EnsureAppList: %v", err)
	}
	if len(copyFixture.calls) != 0 {
		t.Fatalf("a matching helper must not transfer: %v", copyFixture.calls)
	}
}

// TestEnsureAppListPushesMissingHelperOnce proves the DEX is transferred once
// and re-verified.
func TestEnsureAppListPushesMissingHelperOnce(t *testing.T) {
	d, remote, copyFixture := artifactDevice(t)
	d.appListPath = pinnedAppListPath(t)
	copyFixture.onPush = func(remotePath string) error {
		remote.digests[remotePath] = AppListDexSHA256
		return nil
	}

	if err := d.EnsureAppList(t.Context()); err != nil {
		t.Fatalf("EnsureAppList: %v", err)
	}
	if len(copyFixture.calls) != 1 {
		t.Fatalf("transfers=%v want exactly one", copyFixture.calls)
	}
	if !strings.HasSuffix(copyFixture.calls[0], " -> "+d.remoteAppListPath) {
		t.Fatalf("transfer target=%q", copyFixture.calls[0])
	}
}

// TestEnsureAppListRejectsHelperThatDoesNotVerify proves the DEX is refused when
// the copy never verifies.
func TestEnsureAppListRejectsHelperThatDoesNotVerify(t *testing.T) {
	d, _, copyFixture := artifactDevice(t)
	d.appListPath = pinnedAppListPath(t)

	err := d.EnsureAppList(t.Context())
	if CodeOf(err) != CodeArtifact {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "did not verify") {
		t.Fatalf("error=%v", err)
	}
	if len(copyFixture.calls) != 1 {
		t.Fatalf("transfers=%v want exactly one", copyFixture.calls)
	}
}

// TestEnsureAppListRejectsWrongLocalArtifact proves a rejected local helper
// reaches the device zero times.
func TestEnsureAppListRejectsWrongLocalArtifact(t *testing.T) {
	d, remote, copyFixture := artifactDevice(t)
	path := filepath.Join(t.TempDir(), "applist.dex")
	if err := os.WriteFile(path, []byte("not the pinned dex"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.appListPath = path

	if err := d.EnsureAppList(t.Context()); CodeOf(err) != CodeArtifact {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
	if len(remote.shells) != 0 || len(copyFixture.calls) != 0 {
		t.Fatalf("a rejected local helper must not touch the device: shells=%v copies=%v",
			remote.shells, copyFixture.calls)
	}
}

// TestEnsureU2RejectsUnpinnedArtifactBeforeDevice proves a rejected local JAR
// reaches the device zero times.
func TestEnsureU2RejectsUnpinnedArtifactBeforeDevice(t *testing.T) {
	d, remote, copyFixture := artifactDevice(t)
	jar := filepath.Join(t.TempDir(), "u2.jar")
	if err := os.WriteFile(jar, []byte("not the pinned artifact"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.localJarPath = jar
	launcher := &fakeU2Launcher{base: "http://127.0.0.1:1"}
	d.u2 = launcher

	if err := d.EnsureU2(t.Context()); CodeOf(err) != CodeArtifact {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
	if len(remote.shells) != 0 || len(copyFixture.calls) != 0 || launcher.starts != 0 {
		t.Fatalf("a rejected local JAR must not touch the device: shells=%v copies=%v starts=%d",
			remote.shells, copyFixture.calls, launcher.starts)
	}
}

// TestArtifactTransportPushArgv proves the ADB transport copies with one
// `adb push` argv set and never through a shell.
func TestArtifactTransportPushArgv(t *testing.T) {
	d := newStubDevice(t, "probe")
	record := filepath.Join(t.TempDir(), "argv.txt")
	d.testEnv = append(d.testEnv, "MOBILE_USE_FAKE_ADB_ARGV="+record)
	jar := makePinnedJar(t)
	remote := "/data/local/tmp/u2.jar"

	if err := d.artifacts().PushFile(t.Context(), jar, remote); err != nil {
		t.Fatalf("PushFile: %v", err)
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read argv: %v", err)
	}
	got := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	want := []string{"-s", "127.0.0.1:5555", "push", jar, remote}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("argv=%q want %q", got, want)
	}
}
