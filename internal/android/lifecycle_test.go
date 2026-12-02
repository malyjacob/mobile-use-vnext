package android

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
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

// serverPort returns the listening port of an httptest server URL.
func serverPort(t *testing.T, serverURL string) int {
	t.Helper()
	parsed, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	_, rawPort, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatalf("split server address: %v", err)
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		t.Fatalf("parse server port: %v", err)
	}
	return port
}

// lifecycleBridge answers the wrapper lifecycle request kinds with the port of
// the in-process RPC endpoint. The start reply is the only place a dynamic
// endpoint is published.
func lifecycleBridge(t *testing.T, port int) func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
	return func(_ context.Context, req shizuku.Request, _ io.Reader) (shizuku.Reply, bool, error) {
		switch req.Kind {
		case shizukuKindVerify:
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true,
				ExitZero: intPointer(0), ExitSeven: intPointer(7)}, false, nil
		case shizukuKindCheckPermission:
			return shizuku.Reply{Status: shizukuStatusOK, UID: shizukuShellUID, HasUID: true}, false, nil
		case shizukuKindStartU2:
			return shizuku.Reply{Status: shizukuStatusOK, Port: port,
				ExitCode: intPointer(0)}, false, nil
		case shizukuKindStopU2:
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		case shizukuKindCommand:
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		default:
			return shizuku.Reply{Status: shizukuStatusOK, ExitCode: intPointer(0)}, false, nil
		}
	}
}

// lifecycleDevice returns a bound Device whose wrapper endpoint is an
// in-process RPC server and whose artifacts are scripted.
func lifecycleDevice(t *testing.T) (*Device, *fakeShizukuBridge, *artifactCopy, *captureServer, context.Context) {
	t.Helper()
	server := newCaptureServer(t, captureXML)
	t.Cleanup(server.Close)
	port := serverPort(t, server.URL)
	d, err := NewShizuku(Config{Timeout: 2 * time.Second}, nil)
	if err != nil {
		t.Fatalf("NewShizuku: %v", err)
	}
	d.localJarPath = makePinnedJar(t)
	d.exec = &remoteDigests{digests: map[string]string{d.remoteJarPath: expectedArtifactDigest()}}
	bridge, ctx := bindTestGeneration(t, d, 1, lifecycleBridge(t, port))
	transport := &artifactCopy{}
	d.transport = transport
	return d, bridge, transport, server, ctx
}

// TestEnsureU2ReusesHealthyServer proves a second preparation keeps exactly one
// handle and one start request: it reuses the answering server instead of
// starting another one.
func TestEnsureU2ReusesHealthyServer(t *testing.T) {
	d, bridge, transport, _, ctx := lifecycleDevice(t)

	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2: %v", err)
	}
	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2 again: %v", err)
	}
	if got := bridge.callCount(shizukuKindStartU2); got != 1 {
		t.Fatalf("start requests=%d want one managed instance", got)
	}
	if len(transport.calls) != 0 {
		t.Fatalf("a matching device copy must not be transferred: %v", transport.calls)
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	if session.handle() == nil {
		t.Fatal("the started server must stay tracked for StopU2")
	}
}

// TestStopU2StopsLocalHandleAndRemote proves the stop path releases the tracked
// handle and asks the App to stop the same generation.
func TestStopU2StopsLocalHandleAndRemote(t *testing.T) {
	d, bridge, _, server, ctx := lifecycleDevice(t)
	if err := d.EnsureU2(ctx); err != nil {
		t.Fatalf("EnsureU2: %v", err)
	}
	// Model the device process exiting when the stop request lands.
	server.signalStopped()

	started := time.Now()
	if err := d.StopU2(ctx); err != nil {
		t.Fatalf("StopU2: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 9*time.Second {
		t.Fatalf("StopU2 waited for the full bound: %v", elapsed)
	}
	if got := bridge.callCount(shizukuKindStopU2); got < 1 {
		t.Fatalf("stop requests=%d want at least one", got)
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	if session.handle() != nil {
		t.Fatal("StopU2 must release the local handle")
	}
}

// TestStopU2WithNoHandleIsIdempotent ensures the idle stop performs one
// same-generation stop request and remains repeatable.
func TestStopU2WithNoHandleIsIdempotent(t *testing.T) {
	d, bridge, _, _, ctx := lifecycleDevice(t)
	if err := d.StopU2(ctx); err != nil {
		t.Fatalf("StopU2: %v", err)
	}
	if err := d.StopU2(ctx); err != nil {
		t.Fatalf("StopU2 twice: %v", err)
	}
	if got := bridge.callCount(shizukuKindStopU2); got != 2 {
		t.Fatalf("stop requests=%d want one per call", got)
	}
}

// TestU2LauncherStartUsesFixedPath proves the launcher seam only accepts the
// fixed Shizuku artifact path.
func TestU2LauncherStartUsesFixedPath(t *testing.T) {
	d, _, _, _, ctx := lifecycleDevice(t)
	if _, err := d.launcher().Start(ctx, "/data/local/tmp/other.jar"); CodeOf(err) != CodeInvalidArgs {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
}

// fakeU2Handle is a controllable process handle kept for the artifact tests.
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

// fakeU2Launcher records lifecycle calls made through the launcher seam.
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
