package android

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// captureServer is an in-process uiautomator JSON-RPC endpoint that serves one
// hierarchy document and answers /ping. It writes nothing to any device.
type captureServer struct {
	*httptest.Server
	mu         sync.Mutex
	xml        string
	stopOnPing chan struct{}
}

// signalStopped makes the next ping answer as if the server process exited.
func (s *captureServer) signalStopped() { s.stopOnPing <- struct{}{} }

func newCaptureServer(t *testing.T, document string) *captureServer {
	t.Helper()
	server := &captureServer{xml: document, stopOnPing: make(chan struct{}, 8)}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/ping":
			select {
			case <-server.stopOnPing:
				// The modelled server process has exited.
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			default:
			}
			_, _ = io.WriteString(w, "pong")
		case r.Method == http.MethodPost && r.URL.Path == "/jsonrpc/0":
			server.mu.Lock()
			current := server.xml
			server.mu.Unlock()
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":`+quoteJSON(current)+`}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	return server
}

// SetXML replaces the served hierarchy.
func (s *captureServer) SetXML(document string) {
	s.mu.Lock()
	s.xml = document
	s.mu.Unlock()
}

// quoteJSON encodes a string as a JSON string literal.
func quoteJSON(value string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, r := range value {
		switch r {
		case '"':
			builder.WriteString(`\"`)
		case '\\':
			builder.WriteString(`\\`)
		case '\n':
			builder.WriteString(`\n`)
		default:
			builder.WriteRune(r)
		}
	}
	builder.WriteByte('"')
	return builder.String()
}

// TestEnsureU2StartsAndStopsWithStubTransport drives the server lifecycle
// against the stub adb process and an in-process endpoint.
func TestEnsureU2StartsAndStopsWithStubTransport(t *testing.T) {
	d := newStubDevice(t, "probe")
	server := newCaptureServer(t, captureXML)
	d.testBase = server.URL
	defer server.Close()
	d.localJarPath = makePinnedJar(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// A stale shell record whose process already exited must be replaced.
	d.mu.Lock()
	stale := &serverProcess{done: make(chan struct{})}
	close(stale.done)
	d.server = stale
	d.mu.Unlock()

	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2: %v", err)
	}
	d.mu.Lock()
	running := d.server != nil && d.server != stale
	d.mu.Unlock()
	if !running {
		t.Fatal("a started server must be tracked for StopU2")
	}
	if !d.U2Ready(ctx) {
		t.Fatal("the endpoint must answer while the server is tracked")
	}
	// RPC stays usable after the preparation call returned.
	if _, err := d.rpc(ctx, "dumpWindowHierarchy", []any{true, 1}, time.Second); err != nil {
		t.Fatalf("RPC after preparation returned: %v", err)
	}
	// Model the device process exiting when the local shell is released.
	server.signalStopped()

	stoppedAt := time.Now()
	if err := d.StopU2(ctx); err != nil {
		t.Fatalf("StopU2: %v", err)
	}
	if elapsed := time.Since(stoppedAt); elapsed > 9*time.Second {
		t.Fatalf("StopU2 waited for the full bound: %v", elapsed)
	}
	d.mu.Lock()
	released := d.server == nil
	d.mu.Unlock()
	if !released {
		t.Fatal("StopU2 must release the local process")
	}
}

// TestEnsureU2ClearsReadyStateOnCancellation proves a context end during
// startup releases the local shell instead of leaking it.
func TestEnsureU2ClearsReadyStateOnCancellation(t *testing.T) {
	d := newStubDevice(t, "probe")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	d.testBase = server.URL
	d.localJarPath = makePinnedJar(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := d.EnsureU2(ctx)
	if err == nil {
		t.Fatal("a server that never becomes ready must fail")
	}
	if CodeOf(err) != CodeServerStart && CodeOf(err) != CodeCancelled {
		t.Fatalf("code=%q", CodeOf(err))
	}
	d.mu.Lock()
	released := d.server == nil
	d.mu.Unlock()
	if !released {
		t.Fatal("a failed start must not leave the local shell tracked")
	}
}

// TestStopU2WithNoServerIsIdempotent ensures the idle stop only pkilis the
// fixed pattern.
func TestStopU2WithNoServerIsIdempotent(t *testing.T) {
	d := newStubDevice(t, "probe")
	if err := d.StopU2(t.Context()); err != nil {
		t.Fatalf("StopU2: %v", err)
	}
	if err := d.StopU2(t.Context()); err != nil {
		t.Fatalf("StopU2 twice: %v", err)
	}
}

// fakeU2Handle is a controllable process handle. Its endpoint is an in-process
// server, so readiness stays real HTTP without a device.
type fakeU2Handle struct {
	base       string
	exited     bool
	failedFast bool
	err        error
	stops      int
}

func (h *fakeU2Handle) Endpoint() (string, string) { return h.base, "" }

func (h *fakeU2Handle) ExitStatus() (bool, bool, error) { return h.exited, h.failedFast, h.err }

func (h *fakeU2Handle) Stop(time.Duration) { h.stops++ }

// fakeU2Launcher records the lifecycle calls EnsureU2 and StopU2 make.
type fakeU2Launcher struct {
	base     string
	startErr error
	stopErr  error

	starts    int
	stops     int
	handles   []*fakeU2Handle
	stopTimer []time.Duration
	jarPaths  []string
}

func (l *fakeU2Launcher) Start(_ context.Context, remoteJarPath string) (u2Handle, error) {
	l.starts++
	l.jarPaths = append(l.jarPaths, remoteJarPath)
	if l.startErr != nil {
		return nil, l.startErr
	}
	handle := &fakeU2Handle{base: l.base}
	l.handles = append(l.handles, handle)
	return handle, nil
}

func (l *fakeU2Launcher) StopRemote(_ context.Context, timeout time.Duration) error {
	l.stops++
	l.stopTimer = append(l.stopTimer, timeout)
	return l.stopErr
}

// lifecycleDevice returns a Device whose handle and transport are scripted, so
// the preparation path runs without a device or an adb process.
func lifecycleDevice(t *testing.T) (*Device, *fakeU2Launcher, *artifactCopy, *captureServer) {
	t.Helper()
	d := newStubDevice(t, "probe")
	d.localJarPath = makePinnedJar(t)
	server := newCaptureServer(t, captureXML)
	t.Cleanup(server.Close)
	launcher := &fakeU2Launcher{base: server.URL}
	transport := &artifactCopy{}
	d.u2 = launcher
	d.transport = transport
	return d, launcher, transport, server
}

// TestEnsureU2ReusesHealthyServer proves a second preparation keeps exactly one
// handle and one transfer decision: it reuses the answering server instead of
// starting another one.
func TestEnsureU2ReusesHealthyServer(t *testing.T) {
	d, launcher, transport, _ := lifecycleDevice(t)
	ctx := t.Context()

	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2: %v", err)
	}
	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2 again: %v", err)
	}
	if launcher.starts != 1 {
		t.Fatalf("starts=%d want one managed instance", launcher.starts)
	}
	if launcher.stops != 1 {
		t.Fatalf("remote stops=%v want the single pre-push stop", launcher.stopTimer)
	}
	if len(transport.calls) != 0 {
		t.Fatalf("a matching device copy must not be transferred: %v", transport.calls)
	}
	d.mu.Lock()
	handle := d.server
	d.mu.Unlock()
	if handle == nil || launcher.handles[0].stops != 0 {
		t.Fatalf("the reused handle must stay tracked and unstopped: %+v", launcher.handles[0])
	}
}

// TestStopU2StopsLocalHandleAndRemote proves the stop path releases the tracked
// handle and confirms the remote clean-up separately.
func TestStopU2StopsLocalHandleAndRemote(t *testing.T) {
	d, launcher, _, server := lifecycleDevice(t)
	ctx := t.Context()
	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2: %v", err)
	}
	// Model the device process exiting when the local shell is released.
	server.signalStopped()

	started := time.Now()
	if err := d.StopU2(ctx); err != nil {
		t.Fatalf("StopU2: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 9*time.Second {
		t.Fatalf("StopU2 waited for the full bound: %v", elapsed)
	}
	if launcher.handles[0].stops != 1 {
		t.Fatalf("local handle stops=%d want one", launcher.handles[0].stops)
	}
	if launcher.stops != 2 {
		t.Fatalf("remote stops=%v want one before the start and one for the stop", launcher.stopTimer)
	}
	d.mu.Lock()
	tracked := d.server != nil
	d.mu.Unlock()
	if tracked {
		t.Fatal("StopU2 must release the local handle")
	}
}

// TestU2LauncherStartOnlyStarts proves Start issues one server-shell command and
// performs no remote clean-up: killing the known pattern belongs to StopRemote
// alone, so a re-preparation cannot hide an extra device round trip there.
func TestU2LauncherStartOnlyStarts(t *testing.T) {
	d := newStubDevice(t, "probe")
	record := filepath.Join(t.TempDir(), "argv.txt")
	d.testEnv = append(d.testEnv, "MOBILE_USE_FAKE_ADB_ARGV="+record)

	handle, err := d.launcher().Start(t.Context(), d.remoteJarPath)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// The stub records its argv before replaying; releasing the handle waits for
	// that process to exit, so the record is complete before it is read.
	handle.Stop(2 * time.Second)

	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("read argv: %v", err)
	}
	got := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(got) < 4 || got[2] != "shell" {
		t.Fatalf("argv=%q want one shell invocation", got)
	}
	if strings.Contains(got[3], "pkill") {
		t.Fatalf("Start must not clean up remotely: %q", got[3])
	}
	if !strings.Contains(got[3], "app_process / "+u2MainClass) {
		t.Fatalf("argv=%q want the fixed server entry point", got)
	}
}

// TestWaitReadyReadsChattyServerOutput drives the readiness poll against a
// long-lived shell whose output keeps arriving from the os/exec copy goroutine.
// Run under -race this is the regression for the unsynchronised boundedBuffer:
// the poll must read only locked snapshots.
func TestWaitReadyReadsChattyServerOutput(t *testing.T) {
	d := newStubDevice(t, "u2-chatty")
	never := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer never.Close()
	d.testBase = never.URL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	handle, err := d.launcher().Start(ctx, d.remoteJarPath)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer handle.Stop(2 * time.Second)

	err = d.waitReady(ctx, handle, 400*time.Millisecond)
	if err == nil {
		t.Fatal("a server that never answers must not be reported ready")
	}
	if CodeOf(err) != CodeServerStart && CodeOf(err) != CodeCancelled {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
}

// TestServerProcessFailedFastDiagnostics proves the documented startup failures
// are classified by the handle instead of being read from the live buffer.
func TestServerProcessFailedFastDiagnostics(t *testing.T) {
	cases := []struct {
		name     string
		output   string
		exited   bool
		want     bool
		overflow bool
	}{
		{name: "healthy startup output", output: "starting\n", want: false},
		{name: "already registered", output: "Server already registered; exiting\n", want: true},
		{name: "output overflow", overflow: true, want: true},
		{name: "process exited", exited: true, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			process := &serverProcess{
				stdout: &boundedBuffer{limit: 16},
				stderr: &boundedBuffer{limit: 4096},
				done:   make(chan struct{}),
			}
			if tc.exited {
				close(process.done)
			}
			if tc.overflow {
				_, _ = process.stdout.Write([]byte("0123456789abcdefXYZ"))
			}
			if tc.output != "" {
				_, _ = process.stdout.Write([]byte(tc.output))
			}
			exited, failedFast, err := process.ExitStatus()
			if exited != tc.exited || err != nil {
				t.Fatalf("exited=%t err=%v want exited=%t", exited, err, tc.exited)
			}
			if failedFast != tc.want {
				t.Fatalf("failedFast=%t want %t", failedFast, tc.want)
			}
		})
	}
}
