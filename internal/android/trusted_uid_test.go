package android

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// TestShizukuTrustedUIDLocksGeneration proves the symmetric {0,2000} trust set,
// the absent-identity rejection and the same-generation drift refusal.
func TestShizukuTrustedUIDLocksGeneration(t *testing.T) {
	for _, tc := range []struct {
		name        string
		firstUID    int
		firstHasUID bool
		firstStatus string
		firstErr    bool
		verifyUID   int
		verifyHas   bool
		verifyErr   bool
		wantRoot    bool
	}{
		{name: "root", firstUID: 0, firstHasUID: true, firstStatus: shizukuStatusOK,
			verifyUID: 0, verifyHas: true, wantRoot: true},
		{name: "shell", firstUID: 2000, firstHasUID: true, firstStatus: shizukuStatusOK,
			verifyUID: 2000, verifyHas: true},
		{name: "untrusted uid", firstUID: 2001, firstHasUID: true,
			firstStatus: shizukuStatusOK, firstErr: true},
		{name: "missing identity", firstStatus: shizukuStatusOK, firstErr: true},
		{name: "drift", firstUID: 2000, firstHasUID: true, firstStatus: shizukuStatusOK,
			verifyUID: 0, verifyHas: true, verifyErr: true},
		{name: "verify missing identity", firstUID: 2000, firstHasUID: true,
			firstStatus: shizukuStatusOK, verifyErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newShizukuTestDevice(t)
			_, ctx := bindTestGeneration(t, d, 3,
				func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
					switch req.Kind {
					case shizukuKindCheckPermission:
						return shizuku.Reply{
							Status: tc.firstStatus, UID: tc.firstUID, HasUID: tc.firstHasUID,
						}, false, nil
					case shizukuKindVerify:
						return shizuku.Reply{
							Status: shizukuStatusOK, UID: tc.verifyUID, HasUID: tc.verifyHas,
							ExitZero: intPointer(0), ExitSeven: intPointer(7),
						}, false, nil
					}
					return shizuku.Reply{Status: shizukuStatusOK}, false, nil
				})
			err := d.CheckShizukuPermission(ctx)
			if (err != nil) != tc.firstErr {
				t.Fatalf("CheckShizukuPermission err=%v wantErr=%v", err, tc.firstErr)
			}
			if tc.firstErr {
				if d.RootAvailable(ctx) {
					t.Fatal("a refused identity must not publish the root capability")
				}
				return
			}
			session, err := d.shizukuSessionFor(ctx)
			if err != nil {
				t.Fatalf("session: %v", err)
			}
			uid, ok := session.lockedUID()
			if !ok || uid != tc.firstUID {
				t.Fatalf("locked uid=%d ok=%v want %d", uid, ok, tc.firstUID)
			}
			exec, ok := d.exec.(*shizukuExecutor)
			if !ok {
				t.Fatal("unexpected executor implementation")
			}
			if err := exec.VerifyReceiptCapability(ctx); (err != nil) != tc.verifyErr {
				t.Fatalf("VerifyReceiptCapability err=%v wantErr=%v", err, tc.verifyErr)
			}
			if got := d.RootAvailable(ctx); got != tc.wantRoot {
				t.Fatalf("RootAvailable=%v want %v", got, tc.wantRoot)
			}
			if tc.verifyErr && session.capability() {
				t.Fatal("a failed identity proof must clear the capability")
			}
		})
	}
}

// TestShizukuRootDomainPaths proves the fixed path selection and the fallback
// for a test context without a bound generation.
func TestShizukuRootDomainPaths(t *testing.T) {
	d := newShizukuTestDevice(t)
	_, ctx := bindTestGeneration(t, d, 4,
		func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{Status: shizukuStatusOK}, false, nil
		})
	// No locked identity yet: the configured shell-domain paths stay untouched.
	if got := d.remoteJarPathFor(ctx); got != shizukuRemoteJar {
		t.Fatalf("unlocked jar path=%q want %q", got, shizukuRemoteJar)
	}
	if got := d.remoteAppListPathFor(ctx); got != shizukuRemoteAppListDex {
		t.Fatalf("unlocked applist path=%q", got)
	}
	lockBoundIdentity(t, d, shizukuRootUID)
	if got := d.remoteJarPathFor(ctx); got != shizukuRemoteJarRoot {
		t.Fatalf("root jar path=%q want %q", got, shizukuRemoteJarRoot)
	}
	if got := d.remoteAppListPathFor(ctx); got != shizukuRemoteAppListRoot {
		t.Fatalf("root applist path=%q want %q", got, shizukuRemoteAppListRoot)
	}
	// A context without a bound generation keeps the configured path.
	if got := d.remoteJarPathFor(context.Background()); got != shizukuRemoteJar {
		t.Fatalf("generationless jar path=%q", got)
	}
}

// TestShizukuManagedShellScopeMatchesLockedUID proves the explicit scope selects
// the physical domain and that a cross-UID scope is refused before dispatch.
func TestShizukuManagedShellScopeMatchesLockedUID(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, ctx := bindTestGeneration(t, d, 5,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind == shizukuKindCheckPermission {
				return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuRootUID, HasUID: true}, false, nil
			}
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		})
	if err := d.CheckShizukuPermission(ctx); err != nil {
		t.Fatalf("permission: %v", err)
	}
	runner, root, err := d.shellPathsForScope(ctx, device.ShellScopeRoot)
	if err != nil || runner != rootShellRunnerPath || root != rootShellRoot {
		t.Fatalf("root paths=%q %q err=%v", runner, root, err)
	}
	if _, _, err := d.shellPathsForScope(ctx, device.ShellScopeShell); CodeOf(err) != CodeAvailability {
		t.Fatalf("cross-uid shell scope code=%q err=%v", CodeOf(err), err)
	}
	if err := d.EnsureShellRunner(ctx, device.ShellScopeShell); CodeOf(err) != CodeAvailability {
		t.Fatalf("EnsureShellRunner cross-uid code=%q err=%v", CodeOf(err), err)
	}
	if got := bridge.callCount(shizukuKindShellPrepare); got != 0 {
		t.Fatalf("cross-uid scope dispatched %d shell_prepare calls", got)
	}

	rootRunnerWant := sha256Hex([]byte(runnerScript))
	var pushed bool
	bridge.handler = func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
		switch req.Kind {
		case shizukuKindCommand:
			if req.Command != "sha256sum "+shellQuote(rootShellRunnerPath) {
				t.Fatalf("root runner hash command=%q", req.Command)
			}
			if !pushed {
				return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(1)}, false, nil
			}
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0),
				Stdout: []byte(rootRunnerWant + "  " + rootShellRunnerPath + "\n")}, false, nil
		case shizukuKindPushArtifact:
			if req.Command != "shell_runner" {
				t.Fatalf("artifact target=%q", req.Command)
			}
			pushed = true
			return shizuku.Reply{Status: shizukuStatusOK}, false, nil
		}
		return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
	}
	if err := d.EnsureShellRunner(ctx, device.ShellScopeRoot); err != nil {
		t.Fatalf("EnsureShellRunner(root): %v", err)
	}
	if !pushed {
		t.Fatal("root domain runner was never pushed")
	}
}

// TestShizukuRootManagedShellPrepare proves the shell_prepare request reaches
// the adapter while the root domain paths are selected.
func TestShizukuRootManagedShellPrepare(t *testing.T) {
	d := newShizukuTestDevice(t)
	var prepared bool
	bridge, ctx := bindTestGeneration(t, d, 6,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind == shizukuKindCheckPermission {
				return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuRootUID, HasUID: true}, false, nil
			}
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		})
	if err := d.CheckShizukuPermission(ctx); err != nil {
		t.Fatalf("permission: %v", err)
	}
	// A matching runner digest avoids the push; the shell_prepare request still
	// proves the root scope is accepted end to end.
	runnerWant := sha256Hex([]byte(runnerScript))
	bridge.handler = func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
		switch req.Kind {
		case shizukuKindCommand:
			if !strings.Contains(req.Command, rootShellRunnerPath) {
				t.Fatalf("runner hash command=%q want the root domain", req.Command)
			}
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0),
				Stdout: []byte(runnerWant + "  " + rootShellRunnerPath + "\n")}, false, nil
		case shizukuKindShellPrepare:
			prepared = true
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		}
		return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
	}
	if err := d.PrepareManagedShell(ctx, testRunID, []byte("id\n"), device.ShellScopeRoot); err != nil {
		t.Fatalf("PrepareManagedShell(root): %v", err)
	}
	if !prepared {
		t.Fatal("root shell_prepare was never dispatched")
	}
	if err := d.PrepareManagedShell(ctx, testRunID, []byte("id\n"), device.ShellScopeShell); CodeOf(err) != CodeAvailability {
		t.Fatalf("cross-uid prepare code=%q err=%v", CodeOf(err), err)
	}
}
