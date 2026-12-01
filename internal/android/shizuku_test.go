package android

import (
	"context"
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
			Status: shizukuStatusOK, UID: shizukuUID,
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

// TestNewShizukuIsInertAndNeverFallsBackToADB proves the constructor performs
// no I/O, does not require a serial and refuses every adb-only boundary.
func TestNewShizukuIsInertAndNeverFallsBackToADB(t *testing.T) {
	d := newShizukuTestDevice(t)
	if d.backend != backendShizuku || d.serial != "" || d.adbPath != "" {
		t.Fatalf("backend=%v serial=%q adb=%q", d.backend, d.serial, d.adbPath)
	}
	if d.remoteJarPath != shizukuRemoteJar {
		t.Fatalf("remote jar=%q want %q", d.remoteJarPath, shizukuRemoteJar)
	}
	if _, err := d.exePath(); !errors.Is(err, errNoADBOnShizuku) {
		t.Fatalf("exePath err=%v, want the Shizuku ADB guard", err)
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
				return shizuku.Reply{Status: shizukuStatusOK}, false, nil
			case shizukuKindVerify:
				return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuUID,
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
			return shizuku.Reply{Status: shizukuStatusOK}, false, nil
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
	if _, err := d.rpc(current, "m", nil, time.Second); err != nil {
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
			if _, err := d.rpc(ctx, "m", nil, time.Second); CodeOf(err) != CodeAvailability {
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
		return shizuku.Reply{Status: shizukuStatusOK}, false, nil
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
						return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuUID,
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
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuUID,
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
					return shizuku.Reply{Status: shizukuStatusOK}, false, nil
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
}

// TestShizukuRPCAndPingUseGenerationBearerWithoutRedirect proves both loopback
// paths carry the bearer and that a redirect is never followed.
func TestShizukuRPCAndPingUseGenerationBearerWithoutRedirect(t *testing.T) {
	d := newShizukuTestDevice(t)
	_, ctx := bindTestGeneration(t, d, 9,
		func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{Status: shizukuStatusOK}, false, nil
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

	if _, err := d.rpc(ctx, "m", nil, time.Second); err == nil {
		t.Fatal("a redirected RPC must fail")
	}
	if d.U2Ready(ctx) {
		t.Fatal("a redirected ping must not be ready")
	}
	if targetHits.Load() != 0 {
		t.Fatalf("the client followed %d redirects", targetHits.Load())
	}
}

// TestShizukuScreenshotSharesPNGAndSizeContract proves the bytes are read from
// the screenshot kind and pass the same PNG/24 MiB checks as the ADB path.
func TestShizukuScreenshotSharesPNGAndSizeContract(t *testing.T) {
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

	bridge.handler = func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
		return shizuku.Reply{Status: shizukuStatusOK, Stdout: []byte("not a png")}, false, nil
	}
	if _, err := d.CaptureImage(ctx, 42); CodeOf(err) != CodeAvailability {
		t.Fatalf("bad format code=%q err=%v", CodeOf(err), err)
	}

	oversized := make([]byte, maxScreenshotBytes+1)
	copy(oversized, []byte("\x89PNG\r\n\x1a\n"))
	bridge.handler = func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
		return shizuku.Reply{Status: shizukuStatusOK, Stdout: oversized}, false, nil
	}
	if _, err := d.CaptureImage(ctx, 42); CodeOf(err) != CodeOutputTooBig {
		t.Fatalf("oversized code=%q err=%v", CodeOf(err), err)
	}
}

// TestShizukuVerifyRequiresTrustedUIDAndBothExits pins the readiness proof.
func TestShizukuVerifyRequiresTrustedUIDAndBothExits(t *testing.T) {
	d := newShizukuTestDevice(t)
	badUID := func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
		return shizuku.Reply{Status: shizukuStatusOK, UID: 2001,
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
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuUID,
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
		return shizuku.Reply{Status: shizukuStatusOK}, false, nil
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
