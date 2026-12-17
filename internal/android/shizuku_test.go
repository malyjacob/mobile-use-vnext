package android

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
)

// fakeShizukuBridge is an in-package control channel. It records every request
// and answers from a scripted handler; it never opens a socket or a device.
type fakeShizukuBridge struct {
	generation device.TransportGeneration
	done       chan struct{}
	closeOnce  sync.Once

	mu      sync.Mutex
	calls   []shizuku.Request
	handler func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error)
}

func newFakeShizukuBridge(generation device.TransportGeneration) *fakeShizukuBridge {
	return &fakeShizukuBridge{generation: generation, done: make(chan struct{})}
}

func (f *fakeShizukuBridge) Generation() device.TransportGeneration { return f.generation }
func (f *fakeShizukuBridge) Done() <-chan struct{}                  { return f.done }

func (f *fakeShizukuBridge) closeChannel() {
	f.closeOnce.Do(func() { close(f.done) })
}

func (f *fakeShizukuBridge) Call(ctx context.Context, req shizuku.Request, payload io.Reader) (shizuku.Reply, bool, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	handler := f.handler
	f.mu.Unlock()
	if handler == nil {
		return shizuku.Reply{
			Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
			ExitCode: intPointer(0), ExitZero: intPointer(0), ExitSeven: intPointer(7),
		}, false, nil
	}
	return handler(ctx, req, payload)
}

// callCount counts recorded requests, optionally of one kind.
func (f *fakeShizukuBridge) callCount(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, call := range f.calls {
		if kind == "" || call.Kind == kind {
			count++
		}
	}
	return count
}

// callsOf returns a snapshot of requests of one kind.
func (f *fakeShizukuBridge) callsOf(kind string) []shizuku.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []shizuku.Request
	for _, call := range f.calls {
		if call.Kind == kind {
			out = append(out, call)
		}
	}
	return out
}

func intPointer(value int) *int { return &value }

// newShizukuTestDevice returns an inert Shizuku device; no artifact and no
// channel are required for the coordination tests.
func newShizukuTestDevice(t *testing.T) *Device {
	t.Helper()
	d, err := NewShizuku(Config{Timeout: 2 * time.Second}, nil)
	if err != nil {
		t.Fatalf("NewShizuku: %v", err)
	}
	return d
}

// bindTestGeneration binds one fake channel and returns the generation context.
func bindTestGeneration(t *testing.T, d *Device, generation uint64,
	handler func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error),
) (*fakeShizukuBridge, context.Context) {
	t.Helper()
	bridge := newFakeShizukuBridge(device.TransportGeneration(generation))
	bridge.handler = handler
	if err := d.bindShizukuBridge(bridge); err != nil {
		t.Fatalf("bindShizukuBridge: %v", err)
	}
	t.Cleanup(bridge.closeChannel)
	return bridge, device.WithTransportGeneration(context.Background(), device.TransportGeneration(generation))
}

// TestNewShizukuIsInertAndNeverFallsBack proves the constructor performs no
// I/O and refuses every operation that requires a bound channel.
func TestNewShizukuIsInertAndNeverFallsBack(t *testing.T) {
	d := newShizukuTestDevice(t)
	if d.remoteJarPath != shizukuRemoteJar {
		t.Fatalf("remote jar=%q want %q", d.remoteJarPath, shizukuRemoteJar)
	}
	if err := d.Prepare(t.Context()); CodeOf(err) != CodeAvailability {
		t.Fatalf("Prepare code=%q err=%v", CodeOf(err), err)
	}
	if _, err := d.Shell(t.Context(), "id -u"); CodeOf(err) != CodeAvailability {
		t.Fatalf("Shell code=%q err=%v", CodeOf(err), err)
	}
	if _, err := d.CaptureImage(t.Context(), 42); CodeOf(err) != CodeAvailability {
		t.Fatalf("CaptureImage code=%q err=%v", CodeOf(err), err)
	}

	// A pinned local JAR still reaches the generation gate, not an adb process.
	d.localJarPath = makePinnedJar(t)
	if err := d.EnsureU2(t.Context()); CodeOf(err) != CodeAvailability {
		t.Fatalf("EnsureU2 code=%q err=%v", CodeOf(err), err)
	}
}

// TestShizukuPrepareUsesOnlyBoundChannel proves preparation never reaches for
// adb get-state and stays on the bound generation.
func TestShizukuPrepareUsesOnlyBoundChannel(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, ctx := bindTestGeneration(t, d, 8,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			switch req.Kind {
			case shizukuKindCheckPermission:
				return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true}, false, nil
			case shizukuKindVerify:
				return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
					ExitCode: intPointer(0), ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
			case shizukuKindCommand:
				switch {
				case strings.Contains(req.Command, "getprop ro.serialno"):
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0), Stdout: []byte("device-test\n")}, false, nil
				case strings.Contains(req.Command, "boot_id"):
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0), Stdout: []byte(testBootID + "\n")}, false, nil
				case strings.Contains(req.Command, "getprop ro.product.model"):
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0), Stdout: []byte("stub-model\n")}, false, nil
				case strings.Contains(req.Command, "getprop ro.build.version.release"):
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0), Stdout: []byte("16\n")}, false, nil
				case strings.Contains(req.Command, "getprop ro.build.version.sdk"):
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0), Stdout: []byte("36\n")}, false, nil
				case strings.Contains(req.Command, "wm size"):
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0), Stdout: []byte("Physical size: 1080x2400\n")}, false, nil
				case strings.Contains(req.Command, "wm density"):
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0), Stdout: []byte("Physical density: 450\n")}, false, nil
				}
			}
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		})
	if err := d.Prepare(ctx); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if got := bridge.callCount(shizukuKindVerify); got != 1 {
		t.Fatalf("verify calls=%d want one", got)
	}
	commands := commandsOf(bridge, shizukuKindCommand)
	if !strings.Contains(commands, "getprop ro.serialno") {
		t.Fatalf("identity command missing: %q", commands)
	}
	if strings.Contains(commands, "get-state") {
		t.Fatalf("preparation reached an adb get-state: %q", commands)
	}
	if got := bridge.callCount(shizukuKindCheckPermission); got < 1 {
		t.Fatalf("permission calls=%d want at least one", got)
	}
}

// TestShizukuStaleGenerationDispatchesNothing is the zero-dispatch reverse
// control: missing and superseded generations never reach the bridge.
func TestShizukuStaleGenerationDispatchesNothing(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, current := bindTestGeneration(t, d, 7,
		func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true}, false, nil
		})
	if err := d.CheckShizukuPermission(current); err != nil {
		t.Fatalf("current permission: %v", err)
	}
	var rpcHits atomic.Int32
	rpcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rpcHits.Add(1)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":"ok"}`)
	}))
	defer rpcServer.Close()
	d.shizuku.setEndpoint(rpcServer.URL, "token")
	if _, err := d.rpc(current, "dumpWindowHierarchy", nil, time.Second); err != nil {
		t.Fatalf("current rpc: %v", err)
	}
	dispatched := bridge.callCount("")
	rpcDispatched := rpcHits.Load()
	for name, ctx := range map[string]context.Context{
		"no generation":   context.Background(),
		"old generation":  device.WithTransportGeneration(context.Background(), 6),
		"next generation": device.WithTransportGeneration(context.Background(), 8),
	} {
		t.Run(name, func(t *testing.T) {
			if err := d.CheckShizukuPermission(ctx); CodeOf(err) != CodeAvailability {
				t.Fatalf("permission code=%q err=%v", CodeOf(err), err)
			}
			if _, err := d.Shell(ctx, "id -u"); CodeOf(err) != CodeAvailability {
				t.Fatalf("shell code=%q err=%v", CodeOf(err), err)
			}
			if _, err := d.CaptureImage(ctx, 42); CodeOf(err) != CodeAvailability {
				t.Fatalf("screenshot code=%q err=%v", CodeOf(err), err)
			}
			if _, err := d.rpc(ctx, "dumpWindowHierarchy", nil, time.Second); CodeOf(err) != CodeAvailability {
				t.Fatalf("rpc code=%q err=%v", CodeOf(err), err)
			}
			if err := d.Prepare(ctx); CodeOf(err) != CodeAvailability {
				t.Fatalf("prepare code=%q err=%v", CodeOf(err), err)
			}
			if d.U2Ready(ctx) {
				t.Fatal("a stale generation must not be ready")
			}
		})
	}
	if got := bridge.callCount(""); got != dispatched {
		t.Fatalf("stale contexts dispatched %d bridge calls, want zero", got-dispatched)
	}
	if got := rpcHits.Load(); got != rpcDispatched {
		t.Fatalf("stale contexts reached the RPC endpoint %d time(s)", got-rpcDispatched)
	}
}

// TestShizukuLateOldDoneCannotClearNewGeneration proves the new binding stays
// current and old contexts dispatch nowhere after the new generation exists.
func TestShizukuLateOldDoneCannotClearNewGeneration(t *testing.T) {
	d := newShizukuTestDevice(t)
	permit := func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
		return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true}, false, nil
	}
	oldBridge, oldCtx := bindTestGeneration(t, d, 1, permit)
	if err := d.CheckShizukuPermission(oldCtx); err != nil {
		t.Fatalf("old permission: %v", err)
	}
	oldSession := d.shizuku
	oldDispatched := oldBridge.callCount("")

	// The listener closes the old control line before it publishes the new
	// generation; the old watcher may run afterwards. Both orders must leave the
	// new session current.
	oldBridge.closeChannel()
	newBridge, newCtx := bindTestGeneration(t, d, 2, permit)
	newSession := d.shizuku
	if oldSession == nil || newSession == nil || oldSession == newSession {
		t.Fatalf("bindings old=%p new=%p", oldSession, newSession)
	}
	d.watchShizukuSession(oldSession)
	if !d.sessionIsCurrent(newSession) {
		t.Fatal("the old Done cleared the new generation")
	}
	if err := d.CheckShizukuPermission(oldCtx); CodeOf(err) != CodeAvailability {
		t.Fatalf("old context code=%q err=%v", CodeOf(err), err)
	}
	if got := oldBridge.callCount(""); got != oldDispatched {
		t.Fatalf("old channel received %d new calls", got-oldDispatched)
	}
	if got := newBridge.callCount(""); got != 0 {
		t.Fatalf("old context dispatched %d calls on the new channel", got)
	}
	if err := d.CheckShizukuPermission(newCtx); err != nil {
		t.Fatalf("new permission: %v", err)
	}
	if got := newBridge.callCount(""); got != 1 {
		t.Fatalf("new generation calls=%d want one", got)
	}
}

// TestShizukuPostSubmitDisconnectIsUnknown is the receipt reverse control. The
// first branch models a frame that may have been written; the second models an
// explicit pre-dispatch refusal. They must not collapse into one outcome.
func TestShizukuPostSubmitDisconnectIsUnknown(t *testing.T) {
	cases := []struct {
		name        string
		delivered   bool
		wantReceipt device.DispatchReceipt
		wantCode    string
	}{
		{"possible delivery", true, device.DispatchUnknown, CodeTransport},
		{"explicit not dispatched", false, device.DispatchNotDispatched, CodeAvailability},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			d := newShizukuTestDevice(t)
			bridge, ctx := bindTestGeneration(t, d, 3,
				func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
					switch req.Kind {
					case shizukuKindVerify:
						return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
							ExitCode: intPointer(0), ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
					case shizukuKindCommand:
						switch {
						case strings.Contains(req.Command, "getprop ro.serialno"):
							return shizuku.Reply{Status: shizukuStatusOK,
								ExitCode: intPointer(0), Stdout: []byte("device-test\n")}, false, nil
						case strings.Contains(req.Command, "boot_id"):
							return shizuku.Reply{Status: shizukuStatusOK,
								ExitCode: intPointer(0), Stdout: []byte(testBootID + "\n")}, false, nil
						case strings.Contains(req.Command, "input -d"):
							return shizuku.Reply{}, testCase.delivered, io.ErrUnexpectedEOF
						}
					}
					return shizuku.Reply{Status: shizukuStatusOK,
						ExitCode: intPointer(0)}, false, nil
				})
			if _, err := d.ExecutionIdentity(ctx); err != nil {
				t.Fatalf("ExecutionIdentity: %v", err)
			}
			receipt, err := d.Tap(ctx, 61, 10, 20)
			if receipt != testCase.wantReceipt {
				t.Fatalf("receipt=%d want %d", receipt, testCase.wantReceipt)
			}
			if CodeOf(err) != testCase.wantCode {
				t.Fatalf("code=%q err=%v want %s", CodeOf(err), err, testCase.wantCode)
			}
			if got := strings.Count(commandsOf(bridge, shizukuKindCommand), "input -d"); got != 1 {
				t.Fatalf("input dispatched %d times, want one", got)
			}
		})
	}
}

// commandsOf joins recorded commands for substring counting.
func commandsOf(bridge *fakeShizukuBridge, kind string) string {
	var builder strings.Builder
	for _, call := range bridge.callsOf(kind) {
		builder.WriteString(call.Command)
		builder.WriteByte('\n')
	}
	return builder.String()
}

// TestShizukuCapabilityBelongsToGeneration proves a stale invalidation cannot
// clear the new generation's verified receipt capability.
func TestShizukuCapabilityBelongsToGeneration(t *testing.T) {
	d := newShizukuTestDevice(t)
	handler := func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
		switch req.Kind {
		case shizukuKindVerify:
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
				ExitCode: intPointer(0), ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
		case shizukuKindCommand:
			switch {
			case strings.Contains(req.Command, "getprop ro.serialno"):
				return shizuku.Reply{Status: shizukuStatusOK,
					ExitCode: intPointer(0), Stdout: []byte("device-test\n")}, false, nil
			case strings.Contains(req.Command, "boot_id"):
				return shizuku.Reply{Status: shizukuStatusOK,
					ExitCode: intPointer(0), Stdout: []byte(testBootID + "\n")}, false, nil
			}
		}
		return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
	}
	oldBridge, oldCtx := bindTestGeneration(t, d, 4, handler)
	if _, err := d.ExecutionIdentity(oldCtx); err != nil {
		t.Fatalf("old ExecutionIdentity: %v", err)
	}
	oldBridge.closeChannel()
	_, newCtx := bindTestGeneration(t, d, 5, handler)
	newSession := d.shizuku
	if newSession == nil {
		t.Fatal("new session missing")
	}
	if _, _, err := d.runShellV2(newCtx, time.Second, "true"); CodeOf(err) != CodeAvailability {
		t.Fatalf("unverified new generation code=%q err=%v", CodeOf(err), err)
	}
	if _, err := d.ExecutionIdentity(newCtx); err != nil {
		t.Fatalf("new ExecutionIdentity: %v", err)
	}
	if !newSession.capability() {
		t.Fatal("new generation was not verified")
	}
	d.executor().InvalidateReceiptCapability(oldCtx)
	if !newSession.capability() {
		t.Fatal("a stale invalidation cleared the new generation")
	}
	d.executor().InvalidateReceiptCapability(newCtx)
	if newSession.capability() {
		t.Fatal("the current generation's invalidation did not clear")
	}
}

// TestShizukuTextWriteChecksPermissionBeforeRPC covers the pre-wrap permission
// gate: a denied write reaches no RPC, and an allowed write checks permission
// before the JSON-RPC request.
func TestShizukuTextWriteChecksPermissionBeforeRPC(t *testing.T) {
	d := newShizukuTestDevice(t)
	var (
		orderMu sync.Mutex
		order   []string
		rpcHits int
	)
	record := func(step string) {
		orderMu.Lock()
		order = append(order, step)
		orderMu.Unlock()
	}
	permit := true
	bridge, ctx := bindTestGeneration(t, d, 6,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind == shizukuKindCheckPermission {
				record("permission")
				if permit {
					return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true}, false, nil
				}
				return shizuku.Reply{Status: shizukuStatusRejected}, false, nil
			}
			return shizuku.Reply{Status: shizukuStatusOK}, false, nil
		})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orderMu.Lock()
		rpcHits++
		order = append(order, "rpc")
		orderMu.Unlock()
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,`+
			`"result":{"candidateCount":1,"value":null,"issued":true,"accepted":true}}`)
	}))
	defer server.Close()
	session := d.shizuku
	session.setEndpoint(server.URL, "token")

	target := device.TextTarget{
		DisplayID: 0, Package: "com.example.app",
		Bounds: device.Rect{Left: 0, Top: 10, Right: 100, Bottom: 60},
		Width:  1080, Height: 2400,
	}
	result, err := d.SetTextOnDisplay(ctx, target, "hello")
	if err != nil || result.Receipt != device.DispatchTerminated {
		t.Fatalf("write result=%+v err=%v", result, err)
	}
	orderMu.Lock()
	gotOrder := append([]string(nil), order...)
	orderMu.Unlock()
	if len(gotOrder) != 2 || gotOrder[0] != "permission" || gotOrder[1] != "rpc" {
		t.Fatalf("order=%v want permission before rpc", gotOrder)
	}
	if got := bridge.callCount(shizukuKindCheckPermission); got != 1 {
		t.Fatalf("permission calls=%d want one", got)
	}

	permit = false
	orderMu.Lock()
	order = nil
	rpcHits = 0
	orderMu.Unlock()
	result, err = d.SetTextOnDisplay(ctx, target, "hello")
	if CodeOf(err) != CodeAvailability || result.Receipt != device.DispatchNotDispatched {
		t.Fatalf("denied write result=%+v code=%q err=%v", result, CodeOf(err), err)
	}
	orderMu.Lock()
	deniedRPC := rpcHits
	deniedOrder := strings.Join(order, ",")
	orderMu.Unlock()
	if deniedRPC != 0 {
		t.Fatalf("a denied write reached the RPC endpoint %d time(s)", deniedRPC)
	}
	if !strings.Contains(deniedOrder, "permission") {
		t.Fatalf("a denied write did not recheck permission: %v", deniedOrder)
	}
	result, err = d.SelectSourceText(ctx, sourceFixture(), 0, true)
	if CodeOf(err) != CodeAvailability || result.Receipt != device.DispatchNotDispatched {
		t.Fatal("selection bypassed denied permission")
	}
	orderMu.Lock()
	defer orderMu.Unlock()
	if rpcHits != 0 || order[len(order)-1] != "permission" {
		t.Fatal("denied selection reached RPC or skipped permission check")
	}
}

// TestShizukuRPCAndPingUseGenerationBearerWithoutRedirect proves both loopback
// paths carry the bearer and that a redirect is never followed.
func TestShizukuRPCAndPingUseGenerationBearerWithoutRedirect(t *testing.T) {
	d := newShizukuTestDevice(t)
	_, ctx := bindTestGeneration(t, d, 9,
		func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true}, false, nil
		})
	const bearer = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	var (
		seenMu sync.Mutex
		seen   []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		seenMu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+bearer {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if len(r.Header.Values("Accept-Encoding")) > 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/ping":
			_, _ = io.WriteString(w, "pong")
		case "/jsonrpc/0":
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":"ok"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	session := d.shizuku
	session.setEndpoint(server.URL, bearer)

	if !d.U2Ready(ctx) {
		t.Fatal("a bearer-authenticated ping must be ready")
	}
	value, err := d.rpc(ctx, "dumpWindowHierarchy", []any{true, 1}, time.Second)
	if err != nil || value != "ok" {
		t.Fatalf("rpc value=%v err=%v", value, err)
	}
	seenMu.Lock()
	gotSeen := append([]string(nil), seen...)
	seenMu.Unlock()
	for _, got := range gotSeen {
		if got != "Bearer "+bearer {
			t.Fatalf("authorization=%q want the generation bearer", got)
		}
	}

	targetHits := atomic.Int32{}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":"followed"}`)
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
	}))
	defer redirect.Close()
	session.setEndpoint(redirect.URL, bearer)

	if _, err := d.rpc(ctx, "dumpWindowHierarchy", nil, time.Second); err == nil {
		t.Fatal("a redirected RPC must fail")
	}
	if d.U2Ready(ctx) {
		t.Fatal("a redirected ping must not be ready")
	}
	if targetHits.Load() != 0 {
		t.Fatalf("the client followed %d redirects", targetHits.Load())
	}
}

// TestShizukuScreenshotSharesSourceContract drives the source checks through
// the screenshot primitive, including both supported raw header lengths.
func TestShizukuScreenshotSharesSourceContract(t *testing.T) {
	d := newShizukuTestDevice(t)
	var sfid string
	bridge, ctx := bindTestGeneration(t, d, 10,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind != shizukuKindScreenshot {
				t.Errorf("kind=%q want screenshot", req.Kind)
			}
			sfid = req.SFID
			return shizuku.Reply{Status: shizukuStatusOK, Stdout: pngFixture}, false, nil
		})
	source, err := d.CaptureImage(ctx, 42)
	if err != nil || string(source.Data) != string(pngFixture) || source.CapturedAt.IsZero() {
		t.Fatalf("source bytes=%d err=%v", len(source.Data), err)
	}
	if sfid != "42" {
		t.Fatalf("sfid=%q want the unsigned decimal form", sfid)
	}

	for _, tc := range []struct {
		name string
		data []byte
		code string
	}{
		{"legacy RGBA", screenshotFixture(12, 1), ""},
		{"current RGBX", screenshotFixture(16, 2), ""},
		{"unsupported format", screenshotFixture(16, 5), CodeAvailability},
		{"truncated pixels", screenshotFixture(16, 1)[:18], CodeAvailability},
		{"unknown source", []byte("invalid image"), CodeAvailability},
		{"source budget", make([]byte, imaging.MaxSourceBytes+1), CodeOutputTooBig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bridge.handler = func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
				return shizuku.Reply{Status: shizukuStatusOK, Stdout: tc.data}, false, nil
			}
			source, err := d.CaptureImage(ctx, 42)
			if CodeOf(err) != tc.code || (tc.code == "" && (err != nil || !bytes.Equal(source.Data, tc.data) || source.CapturedAt.IsZero())) {
				t.Fatalf("source bytes=%d code=%q err=%v, want %q", len(source.Data), CodeOf(err), err, tc.code)
			}
		})
	}
}

func screenshotFixture(headerBytes int, format uint32) []byte {
	data := make([]byte, headerBytes+4)
	binary.LittleEndian.PutUint32(data[0:4], 1)
	binary.LittleEndian.PutUint32(data[4:8], 1)
	binary.LittleEndian.PutUint32(data[8:12], format)
	return data
}

func TestShizukuScreenshotUsesCallerBudgetAndReportsTimeout(t *testing.T) {
	d := newShizukuTestDevice(t)
	_, parent := bindTestGeneration(t, d, 11,
		func(ctx context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			deadline, ok := ctx.Deadline()
			remainingMS := time.Until(deadline).Milliseconds()
			if !ok || req.TimeoutMS < 1 || req.TimeoutMS > 1200 || int64(req.TimeoutMS) < remainingMS {
				t.Errorf("bridge timeout=%d ms, remaining=%d ms", req.TimeoutMS, remainingMS)
			}
			return shizuku.Reply{Status: shizuku.StatusTimeout}, true, nil
		})
	ctx, cancel := context.WithTimeout(parent, 1200*time.Millisecond)
	defer cancel()
	if _, err := d.CaptureImage(ctx, 42); CodeOf(err) != CodeTimeout || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("screenshot error = %v, want deadline exceeded", err)
	}
}

// TestShizukuVerifyRequiresTrustedUIDAndBothExits pins the readiness proof.
func TestShizukuVerifyRequiresTrustedUIDAndBothExits(t *testing.T) {
	d := newShizukuTestDevice(t)
	badUID := func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
		return shizuku.Reply{Status: shizukuStatusOK, UID: 2001, HasUID: true,
			ExitCode: intPointer(0), ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
	}
	bridge, ctx := bindTestGeneration(t, d, 11, badUID)
	if _, err := d.ExecutionIdentity(ctx); CodeOf(err) != CodeAvailability {
		t.Fatalf("untrusted uid code=%q err=%v", CodeOf(err), err)
	}
	if session := d.shizuku; session != nil && session.capability() {
		t.Fatal("a rejected verify must not establish capability")
	}
	bridge.handler = func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
		if req.Kind == shizukuKindVerify {
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
				ExitZero: intPointer(0)}, false, nil
		}
		return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0),
			Stdout: []byte("device-test\n")}, false, nil
	}
	if _, err := d.ExecutionIdentity(ctx); CodeOf(err) != CodeAvailability {
		t.Fatalf("missing exit seven code=%q err=%v", CodeOf(err), err)
	}
}

// TestShizukuOldHandleStopDoesNotTouchNewGeneration covers the generation guard
// on the process handle. A superseded handle performs no stop request at all;
// a current one issues exactly one same-generation stop.
func TestShizukuOldHandleStopDoesNotTouchNewGeneration(t *testing.T) {
	d := newShizukuTestDevice(t)
	stopOK := func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
		return shizuku.Reply{Status: shizukuStatusOK}, false, nil
	}
	oldBridge, _ := bindTestGeneration(t, d, 12, stopOK)
	oldSession := d.shizuku
	oldHandle := &shizukuU2Process{
		device: d, session: oldSession, generation: oldSession.generation, bridge: oldBridge,
	}
	oldBridge.closeChannel()
	newBridge, _ := bindTestGeneration(t, d, 13, stopOK)
	newSession := d.shizuku

	oldHandle.Stop(20 * time.Millisecond)
	if oldBridge.callCount(shizukuKindStopU2) != 0 {
		t.Fatal("a superseded handle sent a stop request")
	}
	if newBridge.callCount(shizukuKindStopU2) != 0 {
		t.Fatal("a superseded handle touched the new generation")
	}

	current := &shizukuU2Process{
		device: d, session: newSession, generation: newSession.generation, bridge: newBridge,
	}
	current.Stop(20 * time.Millisecond)
	if newBridge.callCount(shizukuKindStopU2) != 1 {
		t.Fatalf("current handle stops=%d want one", newBridge.callCount(shizukuKindStopU2))
	}
}

// shizukuU2Fixture models one App-side wrapper lifecycle with a real loopback
// bearer check and no device.
type shizukuU2Fixture struct {
	mu       sync.Mutex
	server   *httptest.Server
	bearer   string
	started  bool
	down     bool
	pushed   bool
	payload  int
	rpcCalls int
}

func (f *shizukuU2Fixture) handle(_ context.Context, req shizuku.Request, payload io.Reader) (shizuku.Reply, bool, error) {
	switch req.Kind {
	case shizukuKindCheckPermission:
		return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true}, false, nil
	case shizukuKindStopU2:
		f.mu.Lock()
		if f.started {
			f.down = true
		}
		f.mu.Unlock()
		return shizuku.Reply{Status: shizukuStatusOK}, false, nil
	case shizukuKindCommand:
		if !strings.Contains(req.Command, "sha256sum") {
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		}
		f.mu.Lock()
		pushed := f.pushed
		f.mu.Unlock()
		if !pushed {
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		}
		return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0),
			Stdout: []byte(expectedArtifactDigest() + "  " + shizukuRemoteJar + "\n")}, false, nil
	case shizukuKindPushU2:
		raw, err := io.ReadAll(payload)
		if err != nil {
			return shizuku.Reply{}, false, err
		}
		if len(raw) != req.Size {
			return shizuku.Reply{Status: shizukuStatusRejected}, false, nil
		}
		f.mu.Lock()
		f.pushed, f.payload = true, len(raw)
		f.mu.Unlock()
		return shizuku.Reply{Status: shizukuStatusOK}, false, nil
	case shizukuKindStartU2:
		f.mu.Lock()
		f.bearer, f.started, f.down = req.Bearer, true, false
		base := f.server.URL
		f.mu.Unlock()
		parsed, err := url.Parse(base)
		if err != nil {
			return shizuku.Reply{}, false, err
		}
		port, err := strconv.Atoi(parsed.Port())
		if err != nil {
			return shizuku.Reply{}, false, err
		}
		return shizuku.Reply{Status: shizukuStatusOK, Port: port}, false, nil
	}
	return shizuku.Reply{Status: shizukuStatusOK}, false, nil
}

// serve answers the wrapper's loopback protocol only for the owned bearer.
func (f *shizukuU2Fixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	bearer, down := f.bearer, f.down
	f.mu.Unlock()
	if bearer == "" || r.Header.Get("Authorization") != "Bearer "+bearer {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	switch r.URL.Path {
	case "/ping":
		_, _ = io.WriteString(w, "pong")
	case "/jsonrpc/0":
		f.mu.Lock()
		f.rpcCalls++
		f.mu.Unlock()
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":"ok"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// TestShizukuEnsureU2UsesOnePushedJarAndDynamicEndpoint drives the full
// preparation: one fixed-artifact push, one start, the generated bearer and the
// dynamic loopback port, then a same-generation stop.
func TestShizukuEnsureU2UsesOnePushedJarAndDynamicEndpoint(t *testing.T) {
	d, err := NewShizuku(Config{LocalJarPath: makePinnedJar(t), Timeout: 5 * time.Second}, nil)
	if err != nil {
		t.Fatalf("NewShizuku: %v", err)
	}
	fixture := &shizukuU2Fixture{}
	fixture.server = httptest.NewServer(http.HandlerFunc(fixture.serve))
	defer fixture.server.Close()
	bridge, ctx := bindTestGeneration(t, d, 14, fixture.handle)

	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2: %v", err)
	}
	if got := bridge.callCount(shizukuKindPushU2); got != 1 {
		t.Fatalf("push calls=%d want one", got)
	}
	fixture.mu.Lock()
	payload := fixture.payload
	fixture.mu.Unlock()
	if payload == 0 {
		t.Fatal("the fixed JAR payload was not read")
	}
	pushes := bridge.callsOf(shizukuKindPushU2)
	if len(pushes) != 1 || pushes[0].Size != payload {
		t.Fatalf("push size=%d payload=%d", pushes[0].Size, payload)
	}
	fixture.mu.Lock()
	bearer := fixture.bearer
	fixture.mu.Unlock()
	if len(bearer) != 64 || !isHex64(bearer) {
		t.Fatalf("bearer=%q want 64 hex characters", bearer)
	}
	base, sessionBearer := d.shizuku.endpoint()
	if base != fixture.server.URL || sessionBearer != bearer {
		t.Fatalf("endpoint=%q bearer=%q want %q", base, sessionBearer, fixture.server.URL)
	}
	if !d.U2Ready(ctx) {
		t.Fatal("the generated bearer endpoint must be ready")
	}
	value, err := d.rpc(ctx, "dumpWindowHierarchy", []any{true, 1}, time.Second)
	if err != nil || value != "ok" {
		t.Fatalf("rpc value=%v err=%v", value, err)
	}
	fixture.mu.Lock()
	rpcCalls := fixture.rpcCalls
	fixture.mu.Unlock()
	if rpcCalls != 1 {
		t.Fatalf("rpc calls=%d want one", rpcCalls)
	}

	if err := d.StopU2(ctx); err != nil {
		t.Fatalf("StopU2: %v", err)
	}
	if got := bridge.callCount(shizukuKindStopU2); got != 2 {
		t.Fatalf("stop calls=%d want the preparation stop plus the shutdown stop", got)
	}
	if d.U2Ready(ctx) {
		t.Fatal("the stopped endpoint must not answer")
	}
	if handle := d.shizuku.handle(); handle != nil {
		t.Fatal("StopU2 must release the generation handle")
	}
}

// TestShizukuForceStopAvailable covers granted/denied/unknown replies,
// stale-generation zero-dispatch, and zero cross-call / cross-generation caching.
func TestShizukuForceStopAvailable(t *testing.T) {
	d := newShizukuTestDevice(t)
	var status string
	var exitCode *int
	var callErr error
	var delivered bool

	bridge1, ctx1 := bindTestGeneration(t, d, 21,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind != shizukuKindCheckForceStop {
				t.Fatalf("kind=%q want %q", req.Kind, shizukuKindCheckForceStop)
			}
			if callErr != nil {
				return shizuku.Reply{}, delivered, callErr
			}
			return shizuku.Reply{Status: status, ExitCode: exitCode}, true, nil
		})

	// Granted (exit_code=0).
	status, exitCode = shizukuStatusOK, intPointer(0)
	ok, err := d.ForceStopAvailable(ctx1, 0)
	if err != nil || !ok {
		t.Fatalf("granted: ok=%v err=%v", ok, err)
	}
	if calls := bridge1.callsOf(shizukuKindCheckForceStop); len(calls) != 1 || calls[0].Command != "0" {
		t.Fatalf("calls=%+v", calls)
	}

	// No caching within the same generation: second call reflects denied (exit_code=1).
	status, exitCode = shizukuStatusOK, intPointer(1)
	ok, err = d.ForceStopAvailable(ctx1, 10)
	if err != nil || ok {
		t.Fatalf("denied: ok=%v err=%v", ok, err)
	}
	if calls := bridge1.callsOf(shizukuKindCheckForceStop); len(calls) != 2 || calls[1].Command != "10" {
		t.Fatalf("calls=%+v", calls)
	}

	// Unknown / rejected / missing exit / transport errors.
	for _, tc := range []struct {
		name      string
		status    string
		exit      *int
		delivered bool
		callErr   error
		wantCode  string
	}{
		{"rejected", shizukuStatusRejected, nil, true, nil, CodeAvailability},
		{"unknown status", shizukuStatusUnknown, nil, true, nil, CodeAvailability},
		{"unexpected exit code 2", shizukuStatusOK, intPointer(2), true, nil, CodeAvailability},
		{"missing exit code", shizukuStatusOK, nil, true, nil, CodeAvailability},
		{"delivered transport error", "", nil, true, io.ErrUnexpectedEOF, CodeTransport},
		{"undelivered error", "", nil, false, io.ErrUnexpectedEOF, CodeAvailability},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, exitCode, delivered, callErr = tc.status, tc.exit, tc.delivered, tc.callErr
			got, err := d.ForceStopAvailable(ctx1, 0)
			if got || CodeOf(err) != tc.wantCode {
				t.Fatalf("got=%v code=%q err=%v want false/%s", got, CodeOf(err), err, tc.wantCode)
			}
		})
	}
	callErr = nil

	// Stale / missing generation dispatches nothing; new generation queries fresh.
	before := bridge1.callCount("")
	if got, err := d.ForceStopAvailable(context.Background(), 0); got || CodeOf(err) != CodeAvailability {
		t.Fatalf("missing gen: got=%v code=%q err=%v", got, CodeOf(err), err)
	}
	if got, err := d.ForceStopAvailable(device.WithTransportGeneration(context.Background(), 99), 0); got || CodeOf(err) != CodeAvailability {
		t.Fatalf("wrong gen: got=%v code=%q err=%v", got, CodeOf(err), err)
	}
	if got, err := d.ForceStopAvailable(ctx1, -1); got || CodeOf(err) != CodeInvalidArgs {
		t.Fatalf("invalid user: got=%v code=%q err=%v", got, CodeOf(err), err)
	}
	if bridge1.callCount("") != before {
		t.Fatalf("stale/invalid calls reached bridge: %d != %d", bridge1.callCount(""), before)
	}

	bridge1.closeChannel()
	bridge2, ctx2 := bindTestGeneration(t, d, 22,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, true, nil
		})
	if got, err := d.ForceStopAvailable(ctx1, 0); got || CodeOf(err) != CodeAvailability {
		t.Fatalf("superseded gen: got=%v code=%q err=%v", got, CodeOf(err), err)
	}
	if got, err := d.ForceStopAvailable(ctx2, 0); !got || err != nil {
		t.Fatalf("new gen: got=%v err=%v", got, err)
	}
	if bridge2.callCount(shizukuKindCheckForceStop) != 1 {
		t.Fatalf("new gen calls=%d want 1", bridge2.callCount(shizukuKindCheckForceStop))
	}
}

// TestShizukuReadTicksBatchUsesProcStatWithoutSu proves Shizuku reads /proc/<pid>/stat
// via the structured `proc_stat` command and never invokes `su -c`.
func TestShizukuReadTicksBatchUsesProcStatWithoutSu(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, ctx := bindTestGeneration(t, d, 23,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind != shizukuKindCommand {
				t.Fatalf("unexpected kind %q", req.Kind)
			}
			if strings.Contains(req.Command, "su -c") {
				t.Fatalf("Shizuku must never invoke su -c: %q", req.Command)
			}
			if req.Command != "proc_stat 101 202" {
				t.Fatalf("command=%q want %q", req.Command, "proc_stat 101 202")
			}
			out := "stat " + processStatFixture(101, "com.example.app (work)", 98765) + "\n" +
				"stat 202 -\n"
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0), Stdout: []byte(out)}, true, nil
		})

	ticks, ok := d.readTicksBatch(ctx, []int{101, 202})
	if !ok || ticks[101] != 98765 || len(ticks) != 1 {
		t.Fatalf("ticks=%v ok=%v", ticks, ok)
	}
	if got := bridge.callCount(""); got != 1 {
		t.Fatalf("bridge calls=%d want 1 (no su -c pass 2)", got)
	}
}

// TestShizukuManagedShellRequiresLockedIdentity covers pre-dispatch scope
// rejection on all managed shell entrypoints while the generation has not
// locked a trusted identity.
func TestShizukuManagedShellRequiresLockedIdentity(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, ctx := bindTestGeneration(t, d, 24,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			t.Fatalf("unexpected bridge call: %+v", req)
			return shizuku.Reply{}, false, nil
		})

	if _, err := d.StartManagedShell(ctx, testRunID, device.ShellScopeShell, 30*time.Second); CodeOf(err) != CodeAvailability {
		t.Fatalf("StartManagedShell(unlocked) code=%q err=%v", CodeOf(err), err)
	}
	if term, err := d.TerminateManagedShell(ctx, testRunID, device.ShellScopeShell, "cancelled"); !term.Unknown || term.Confirmed || CodeOf(err) != CodeAvailability {
		t.Fatalf("TerminateManagedShell(unlocked) term=%+v code=%q err=%v", term, CodeOf(err), err)
	}
	if err := d.RemoveManagedShell(ctx, testRunID, device.ShellScopeShell); CodeOf(err) != CodeAvailability {
		t.Fatalf("RemoveManagedShell(unlocked) code=%q err=%v", CodeOf(err), err)
	}
	if got := bridge.callCount(""); got != 0 {
		t.Fatalf("dispatched %d bridge calls, want zero", got)
	}
}

// lockBoundIdentity records a trusted identity on the generation bound to ctx.
func lockBoundIdentity(t *testing.T, d *Device, uid int) {
	t.Helper()
	d.shizukuMu.RLock()
	session := d.shizuku
	d.shizukuMu.RUnlock()
	if session == nil {
		t.Fatal("no bound Shizuku session")
	}
	session.mu.Lock()
	session.hasUID, session.uid = true, uid
	session.mu.Unlock()
}

// TestShizukuManagedShellFullPrimitives covers EnsureShellRunner, PrepareManagedShell
// binary streaming, StartManagedShell, InspectManagedShell tri-state liveness,
// ReadManagedShellOutput 69632 B normal EOF, TerminateManagedShell, and RemoveManagedShell.
func TestShizukuManagedShellFullPrimitives(t *testing.T) {
	d := newShizukuTestDevice(t)
	runnerWant := sha256Hex([]byte(runnerScript))
	var runnerPushed bool
	var pushedRunnerBytes []byte
	var preparedCommandBytes []byte
	var livenessState = "alive"
	var doneLine string
	var termKilled bool

	cmdBytes := []byte("printf 'hi'\n\x00\x01\xff\n")
	output69632 := bytes.Repeat([]byte("A"), ShellOutputLimit+4096) // 69632 B
	startLine := "start_v1\t123\t123\t456\t" + shellFakeBootID

	bridge, ctx := bindTestGeneration(t, d, 25,
		func(_ context.Context, req shizuku.Request, payload io.Reader) (shizuku.Reply, bool, error) {
			switch req.Kind {
			case shizukuKindCommand:
				if req.Command == "sha256sum "+shellQuote(defaultShellRunnerPath) {
					if !runnerPushed {
						return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(1)}, true, nil
					}
					return shizuku.Reply{
						Status:   shizukuStatusOK,
						ExitCode: intPointer(0),
						Stdout:   []byte(runnerWant + "  " + defaultShellRunnerPath + "\n"),
					}, true, nil
				}
			case shizukuKindPushArtifact:
				if req.Command != "shell_runner" {
					t.Fatalf("push_artifact target=%q want shell_runner", req.Command)
				}
				raw, err := io.ReadAll(payload)
				if err != nil {
					t.Fatalf("read runner payload: %v", err)
				}
				if len(raw) != req.Size {
					t.Fatalf("runner payload len=%d size=%d", len(raw), req.Size)
				}
				pushedRunnerBytes = raw
				runnerPushed = true
				return shizuku.Reply{Status: shizukuStatusOK}, true, nil
			case shizukuKindShellPrepare:
				if req.Command != testRunID {
					t.Fatalf("shell_prepare command=%q want %q", req.Command, testRunID)
				}
				raw, err := io.ReadAll(payload)
				if err != nil {
					t.Fatalf("read command payload: %v", err)
				}
				if len(raw) != req.Size {
					t.Fatalf("command payload len=%d size=%d", len(raw), req.Size)
				}
				preparedCommandBytes = raw
				return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, true, nil
			case shizukuKindShellStart:
				if req.Command != testRunID+" 30" {
					t.Fatalf("shell_start command=%q want %q", req.Command, testRunID+" 30")
				}
				return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, true, nil
			case shizukuKindShellInspect:
				if req.Command != testRunID {
					t.Fatalf("shell_inspect command=%q", req.Command)
				}
				aliveBit := "0"
				if livenessState == "alive" {
					aliveBit = "1"
				}
				stdout := "version:1\n" +
					"start:" + startLine + "\n" +
					"done:" + doneLine + "\n" +
					"pid:123\n" +
					"alive:" + aliveBit + "\n" +
					"liveness:" + livenessState + "\n"
				return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0), Stdout: []byte(stdout)}, true, nil
			case shizukuKindShellReadOutput:
				if req.Command != testRunID {
					t.Fatalf("shell_read_output command=%q", req.Command)
				}
				return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0), Stdout: output69632}, true, nil
			case shizukuKindShellTerminate:
				switch {
				case strings.HasPrefix(req.Command, testRunID+" 123 123 456 "+shellFakeBootID):
					return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0), Stdout: []byte(livenessState + "\n")}, true, nil
				case req.Command == testRunID+" TERM 123 cancelled":
					return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, true, nil
				case req.Command == testRunID+" KILL 123":
					termKilled = true
					livenessState = "gone"
					return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, true, nil
				default:
					t.Fatalf("unexpected shell_terminate command=%q", req.Command)
				}
			case shizukuKindShellRemove:
				if req.Command != testRunID {
					t.Fatalf("shell_remove command=%q", req.Command)
				}
				return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, true, nil
			}
			t.Fatalf("unexpected request: %+v", req)
			return shizuku.Reply{}, false, nil
		})

	lockBoundIdentity(t, d, shizukuShellUID)
	if err := d.PrepareManagedShell(ctx, testRunID, cmdBytes, device.ShellScopeShell); err != nil {
		t.Fatalf("PrepareManagedShell: %v", err)
	}
	if string(pushedRunnerBytes) != runnerScript {
		t.Fatal("pushed runner bytes did not match embedded shellrunner.sh")
	}
	if !bytes.Equal(preparedCommandBytes, cmdBytes) {
		t.Fatalf("prepared command bytes=%x want %x", preparedCommandBytes, cmdBytes)
	}

	start, err := d.StartManagedShell(ctx, testRunID, device.ShellScopeShell, 30*time.Second)
	if err != nil {
		t.Fatalf("StartManagedShell: %v", err)
	}
	if !start.HasIdentity || start.PID != 123 || start.PGID != 123 || start.StartTicks != 456 || start.BootID != shellFakeBootID {
		t.Fatalf("start=%+v", start)
	}

	// An old runner can report a natural exit while its process group is alive.
	// Both the unknown and alive states must hide that receipt from callers.
	doneLine = "done_v1\texited\t7\t0\t0"
	livenessState = "unknown"
	snap, err := d.InspectManagedShell(ctx, testRunID, device.ShellScopeShell)
	if err != nil || snap.Liveness != device.ShellLivenessUnknown || snap.Alive || snap.HasDone {
		t.Fatalf("unknown inspect snap=%+v err=%v", snap, err)
	}
	livenessState = "gone"
	snap, err = d.InspectManagedShell(ctx, testRunID, device.ShellScopeShell)
	if err != nil || snap.Liveness != device.ShellLivenessGone || snap.Alive ||
		!snap.HasDone || snap.Done.ExitCode == nil || *snap.Done.ExitCode != 7 {
		t.Fatalf("gone inspect snap=%+v err=%v", snap, err)
	}
	livenessState = "alive"
	snap, err = d.InspectManagedShell(ctx, testRunID, device.ShellScopeShell)
	if err != nil || snap.Liveness != device.ShellLivenessAlive || !snap.Alive || snap.HasDone {
		t.Fatalf("alive inspect snap=%+v err=%v", snap, err)
	}
	doneLine = ""

	// Verify 69632 B output normal EOF.
	gotOut, err := d.ReadManagedShellOutput(ctx, testRunID, device.ShellScopeShell)
	if err != nil {
		t.Fatalf("ReadManagedShellOutput: %v", err)
	}
	if len(gotOut) != 69632 || !bytes.Equal(gotOut, output69632) {
		t.Fatalf("output len=%d want 69632", len(gotOut))
	}

	// Verify TerminateManagedShell escalates to KILL and reports Signal=="KILL".
	term, err := d.TerminateManagedShell(ctx, testRunID, device.ShellScopeShell, "cancelled")
	if err != nil {
		t.Fatalf("TerminateManagedShell: %v", err)
	}
	if !termKilled || !term.Confirmed || !term.IdentityMatch || term.Unknown || term.Signal != "KILL" {
		t.Fatalf("term=%+v termKilled=%v", term, termKilled)
	}

	if err := d.RemoveManagedShell(ctx, testRunID, device.ShellScopeShell); err != nil {
		t.Fatalf("RemoveManagedShell: %v", err)
	}
	if bridge.callCount(shizukuKindShellRemove) != 1 {
		t.Fatalf("remove calls=%d want 1", bridge.callCount(shizukuKindShellRemove))
	}
}

// TestShizukuAppListPushAndReadAndTimeout30s covers applist.dex push via
// KindPushArtifact ("applist_dex"), AppList command execution, and 30s command timeout.
func TestShizukuAppListPushAndReadAndTimeout30s(t *testing.T) {
	d, err := NewShizuku(Config{
		AppListDexPath: pinnedAppListPath(t),
		Timeout:        45 * time.Second,
	}, nil)
	if err != nil {
		t.Fatalf("NewShizuku: %v", err)
	}
	if d.remoteAppListPath != shizukuRemoteAppListDex {
		t.Fatalf("remoteAppListPath=%q want %q", d.remoteAppListPath, shizukuRemoteAppListDex)
	}

	var dexPushed bool
	var observedTimeouts []int
	bridge, ctx := bindTestGeneration(t, d, 26,
		func(_ context.Context, req shizuku.Request, payload io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind == shizukuKindCommand {
				observedTimeouts = append(observedTimeouts, req.TimeoutMS)
			}
			switch req.Kind {
			case shizukuKindCommand:
				switch req.Command {
				case "sha256sum " + shellQuote(shizukuRemoteAppListDex):
					if !dexPushed {
						return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(1)}, true, nil
					}
					return shizuku.Reply{
						Status:   shizukuStatusOK,
						ExitCode: intPointer(0),
						Stdout:   []byte(AppListDexSHA256 + "  " + shizukuRemoteAppListDex + "\n"),
					}, true, nil
				case "CLASSPATH=" + shellQuote(shizukuRemoteAppListDex) + " /system/bin/app_process /system/bin " + appListMainClass + " 2>/dev/null":
					return shizuku.Reply{
						Status:   shizukuStatusOK,
						ExitCode: intPointer(0),
						Stdout:   []byte(appListFixture),
					}, true, nil
				case "dumpsys activity services":
					return shizuku.Reply{
						Status:   shizukuStatusOK,
						ExitCode: intPointer(0),
						Stdout:   []byte(serviceForegroundFixture(false)),
					}, true, nil
				}
			case shizukuKindPushArtifact:
				if req.Command != "applist_dex" {
					t.Fatalf("target=%q want applist_dex", req.Command)
				}
				raw, err := io.ReadAll(payload)
				if err != nil {
					t.Fatalf("read payload: %v", err)
				}
				if len(raw) != req.Size || sha256Hex(raw) != AppListDexSHA256 {
					t.Fatalf("payload len=%d size=%d sha=%s", len(raw), req.Size, sha256Hex(raw))
				}
				dexPushed = true
				return shizuku.Reply{Status: shizukuStatusOK}, true, nil
			}
			t.Fatalf("unexpected request: %+v", req)
			return shizuku.Reply{}, false, nil
		})

	entries, err := d.AppList(ctx)
	if err != nil {
		t.Fatalf("AppList: %v", err)
	}
	if len(entries) != 2 || entries[0].Package != "com.example.two" || entries[1].Package != "com.example.one" {
		t.Fatalf("entries=%+v", entries)
	}
	if !dexPushed || bridge.callCount(shizukuKindPushArtifact) != 1 {
		t.Fatalf("dexPushed=%v pushCalls=%d", dexPushed, bridge.callCount(shizukuKindPushArtifact))
	}
	// Verify 20s AppList timeout and 30s clamped ForegroundService timeout (45s config -> 30_000 ms).
	if _, err := d.ForegroundService(ctx, "com.example.app"); err != nil {
		t.Fatalf("ForegroundService: %v", err)
	}
	if len(observedTimeouts) != 4 || observedTimeouts[0] != 30_000 || observedTimeouts[1] != 30_000 ||
		observedTimeouts[2] != 20_000 || observedTimeouts[3] != 30_000 {
		t.Fatalf("observedTimeouts=%v, want [30000 30000 20000 30000]", observedTimeouts)
	}
}

// identityHandler answers the receipt proof and the two identity reads.
func identityHandler(commandKind func(req shizuku.Request) (shizuku.Reply, bool, bool)) func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
	return func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
		switch req.Kind {
		case shizukuKindVerify:
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
				ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
		case shizukuKindCommand:
			if commandKind != nil {
				if reply, handled, _ := commandKind(req); handled {
					return reply, false, nil
				}
			}
			switch {
			case strings.Contains(req.Command, "getprop ro.serialno"):
				return shizuku.Reply{Status: shizukuStatusOK,
					ExitCode: intPointer(0), Stdout: []byte("device-test\n")}, false, nil
			case strings.Contains(req.Command, "boot_id"):
				return shizuku.Reply{Status: shizukuStatusOK,
					ExitCode: intPointer(0), Stdout: []byte(testBootID + "\n")}, false, nil
			}
		}
		return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
	}
}

// TestExecutionIdentityReusesVerifiedCapability proves a same-generation
// identity read skips a repeated remote proof until the capability drops.
func TestExecutionIdentityReusesVerifiedCapability(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, ctx := bindTestGeneration(t, d, 21, identityHandler(nil))
	for i := 0; i < 3; i++ {
		if _, err := d.ExecutionIdentity(ctx); err != nil {
			t.Fatalf("ExecutionIdentity %d: %v", i, err)
		}
	}
	if got := bridge.callCount(shizukuKindVerify); got != 1 {
		t.Fatalf("verify calls=%d, want one same-generation proof", got)
	}
	d.executor().InvalidateReceiptCapability(ctx)
	if _, err := d.ExecutionIdentity(ctx); err != nil {
		t.Fatalf("ExecutionIdentity after invalidation: %v", err)
	}
	if got := bridge.callCount(shizukuKindVerify); got != 2 {
		t.Fatalf("verify calls=%d, want a forced re-proof", got)
	}
}

// TestExecutionIdentityReverifiesAfterUnknownReceipt proves an unprovable
// receipted command drops the capability and forces the next identity read to
// prove it again.
func TestExecutionIdentityReverifiesAfterUnknownReceipt(t *testing.T) {
	d := newShizukuTestDevice(t)
	bridge, ctx := bindTestGeneration(t, d, 22, identityHandler(
		func(req shizuku.Request) (shizuku.Reply, bool, bool) {
			if req.Command == "true" {
				return shizuku.Reply{Status: shizukuStatusUnknown}, true, true
			}
			return shizuku.Reply{}, false, false
		}))
	if _, err := d.ExecutionIdentity(ctx); err != nil {
		t.Fatalf("ExecutionIdentity: %v", err)
	}
	if _, _, err := d.runShellV2(ctx, time.Second, "true"); err == nil {
		t.Fatal("an unknown receipt must fail")
	}
	if d.shizuku.capability() {
		t.Fatal("unknown receipt kept the capability")
	}
	if _, err := d.ExecutionIdentity(ctx); err != nil {
		t.Fatalf("ExecutionIdentity after unknown: %v", err)
	}
	if got := bridge.callCount(shizukuKindVerify); got != 2 {
		t.Fatalf("verify calls=%d, want a re-proof", got)
	}
}

// TestVerifyDoesNotCommitAcrossInvalidation proves a verification that started
// before an invalidation cannot publish a stale success, and that a UID drift
// rejection advances the epoch.
func TestVerifyDoesNotCommitAcrossInvalidation(t *testing.T) {
	d := newShizukuTestDevice(t)
	var session *shizukuSession
	bridge, ctx := bindTestGeneration(t, d, 23,
		func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
			if req.Kind == shizukuKindVerify {
				// Invalidate while the proof is still in flight.
				session.invalidateCapability()
				return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
					ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
			}
			return shizuku.Reply{Status: shizukuStatusOK}, false, nil
		})
	session = d.shizuku
	if err := d.executor().VerifyReceiptCapability(ctx); CodeOf(err) != CodeAvailability {
		t.Fatalf("stale verify code=%q err=%v", CodeOf(err), err)
	}
	if session.capability() {
		t.Fatal("a stale verification published success")
	}
	if got := bridge.callCount(shizukuKindVerify); got != 1 {
		t.Fatalf("verify calls=%d", got)
	}
	// UID drift advances the epoch as a rejection.
	before := session.capabilityEpoch()
	bridge.handler = func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
		if req.Kind == shizukuKindVerify {
			// Both 2000 and 0 are trusted; only the drift is refused.
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuRootUID, HasUID: true,
				ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
		}
		return shizuku.Reply{Status: shizukuStatusOK}, false, nil
	}
	if err := d.executor().VerifyReceiptCapability(ctx); err == nil {
		t.Fatal("a trusted UID drift must fail")
	}
	if after := session.capabilityEpoch(); after <= before {
		t.Fatalf("epoch=%d, want an advance from %d", after, before)
	}
}

// TestExecutionIdentityFallsBackToExplicitVerifyWithoutEnsurer proves an
// executor that does not implement the optional interface keeps the explicit
// per-call proof.
func TestExecutionIdentityFallsBackToExplicitVerifyWithoutEnsurer(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "probe")
	counting := &verifyCountingExecutor{transcriptExecutor: d.exec.(*transcriptExecutor)}
	d.exec = counting
	if _, err := d.ExecutionIdentity(ctx); err != nil {
		t.Fatalf("ExecutionIdentity: %v", err)
	}
	if counting.verifyCalls != 1 {
		t.Fatalf("verify calls=%d, want one", counting.verifyCalls)
	}
	if _, ok := d.executor().(receiptCapabilityEnsurer); ok {
		t.Fatal("the counting fixture must not implement the fast path")
	}
}

type verifyCountingExecutor struct {
	*transcriptExecutor
	verifyCalls int
}

func (x *verifyCountingExecutor) VerifyReceiptCapability(ctx context.Context) error {
	x.verifyCalls++
	return x.transcriptExecutor.VerifyReceiptCapability(ctx)
}
