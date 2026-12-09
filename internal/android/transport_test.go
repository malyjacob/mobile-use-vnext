package android

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestPrepareAndIdentity(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "probe")
	if err := d.Prepare(ctx); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	model, version, sdk, width, height, density, err := d.Identity(ctx)
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if model != "stub-model" || version != "16" || sdk != 36 {
		t.Fatalf("identity=%q %q %d", model, version, sdk)
	}
	if width != 1080 || height != 2400 || density != 450 {
		t.Fatalf("metrics=%dx%d @%d", width, height, density)
	}
}

func TestProbeDisplayPrimaryAndVirtual(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "probe")
	primary, err := d.ProbeDisplay(ctx, device.DisplayTarget{})
	if err != nil {
		t.Fatalf("ProbeDisplay(0): %v", err)
	}
	if !primary.Exists || primary.SFID != 4630946540531149187 {
		t.Fatalf("primary=%+v", primary)
	}
	virtual, err := d.ProbeDisplay(ctx, device.DisplayTarget{ID: 61,
		Generation: "01234567-89ab-4cde-8fab-0123456789ab"})
	if err != nil {
		t.Fatalf("ProbeDisplay(61): %v", err)
	}
	if !virtual.Exists || virtual.SFID != 1152921504722368738 {
		t.Fatalf("virtual=%+v", virtual)
	}
	// A display with no SurfaceFlinger layer never falls back to id 0.
	absent, err := d.ProbeDisplay(ctx, device.DisplayTarget{ID: 62,
		Generation: "01234567-89ab-4cde-8fab-0123456789ab"})
	if err != nil {
		t.Fatalf("ProbeDisplay(62): %v", err)
	}
	if absent.Exists || absent.SFID != 0 {
		t.Fatalf("absent=%+v", absent)
	}
}

func TestCaptureIsReadOnlyAndFiltered(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "capture")
	// The hierarchy source is served by an in-process RPC endpoint.
	server := newCaptureServer(t, captureXML)
	defer server.Close()
	d.testBase = server.URL

	display := device.Display{ID: 0, SFID: 4630946540531149187, Width: 1080, Height: 2400, Density: 450, Generation: "g1"}
	capture, err := d.Capture(ctx, display)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	if len(capture.Nodes) != 2 {
		t.Fatalf("nodes=%d, want 2 (the display 61 node is filtered)", len(capture.Nodes))
	}
	field := capture.Nodes[1]
	if field.Text != "Query" || !field.Editable || !field.Focused || !field.Visible {
		t.Fatalf("field=%+v", field)
	}
	if capture.Root != 0 || capture.Display.Generation != "g1" {
		t.Fatalf("capture=%+v", capture)
	}
	if capture.Foreground.State != device.ForegroundPresent || capture.Foreground.Package != "com.example.home" {
		t.Fatalf("foreground=%+v", capture.Foreground)
	}
	if capture.Foreground.TaskID == nil || *capture.Foreground.TaskID != 2 {
		t.Fatalf("task id=%v", capture.Foreground.TaskID)
	}
	if capture.CapturedAt.IsZero() {
		t.Fatal("CapturedAt missing")
	}

	// The control package on a virtual display fails the isolation invariant;
	// the capture is rejected instead of filtering the control nodes out.
	server.SetXML(`<hierarchy rotation="0"><node class="android.widget.Button" package="` +
		d.controlPackage + `" display-id="61" visible-to-user="true" bounds="[0,0][10,10]" /></hierarchy>`)
	if _, err := d.Capture(ctx, device.Display{ID: 61, Width: 1080, Height: 2400}); CodeOf(err) != CodeDisplayAbsent {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
}

func TestCaptureConnectsMultipleTopLevelWindows(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "capture")
	server := newCaptureServer(t, `<hierarchy rotation="0">`+
		`<node class="android.widget.FrameLayout" package="com.example.status" display-id="0" visible-to-user="true" bounds="[0,0][1080,120]">`+
		`<node class="android.widget.TextView" package="com.example.status" text="status" visible-to-user="true" bounds="[0,0][1080,120]" />`+
		`</node>`+
		`<node class="android.widget.FrameLayout" package="com.example.app" display-id="0" visible-to-user="true" bounds="[0,0][1080,2400]">`+
		`<node class="android.widget.TextView" package="com.example.app" text="WLAN" visible-to-user="true" bounds="[0,100][1080,200]" />`+
		`</node>`+
		`</hierarchy>`)
	defer server.Close()
	d.testBase = server.URL

	capture, err := d.Capture(ctx, device.Display{ID: 0, Width: 1080, Height: 2400})
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	if capture.Root < 0 || capture.Root >= len(capture.Nodes) {
		t.Fatalf("root=%d nodes=%d", capture.Root, len(capture.Nodes))
	}
	reached := make([]bool, len(capture.Nodes))
	queue := []int{capture.Root}
	for len(queue) > 0 {
		index := queue[0]
		queue = queue[1:]
		if index < 0 || index >= len(reached) || reached[index] {
			continue
		}
		reached[index] = true
		queue = append(queue, capture.Nodes[index].Children...)
	}
	for index := range reached {
		if reached[index] && capture.Nodes[index].Text == "WLAN" {
			snap, err := observation.NewBuilder().Build(&capture)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			queue := []*protocol.Node{snap.Tree.Root}
			for len(queue) > 0 {
				node := queue[0]
				queue = queue[1:]
				if len(node.Label) > 0 && node.Label[0] == "WLAN" {
					return
				}
				queue = append(queue, node.Children...)
			}
			t.Fatal("the second top-level window is absent from the public tree")
		}
	}
	t.Fatalf("the second top-level window is not reachable from capture root %d", capture.Root)
}

func TestTaskListUsesCurrentTasks(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "capture")
	tasks, err := d.TaskList(ctx)
	if err != nil {
		t.Fatalf("TaskList: %v", err)
	}
	if len(tasks) != 1 || tasks[0].TaskID != 42 || tasks[0].DisplayID != 0 || !tasks[0].Visible {
		t.Fatalf("tasks=%+v", tasks)
	}
}

func TestCaptureImageReturnsPNGWithReadStart(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "screenshot")
	raw, err := d.CaptureImage(ctx, 4630946540531149187)
	if err != nil {
		t.Fatalf("CaptureImage: %v", err)
	}
	if !strings.HasPrefix(string(raw.Data), "\x89PNG\r\n\x1a\n") {
		t.Fatalf("not a PNG: %q", raw.Data)
	}
	if raw.CapturedAt.IsZero() {
		t.Fatal("CaptureImage did not record the source read start")
	}
}

func TestSwipeDurationBounds(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "input")
	for _, invalid := range []int{-1, 0, 49, 2001, 10000} {
		receipt, err := d.Swipe(ctx, 61, 10, 20, 30, 40, invalid)
		if err == nil || CodeOf(err) != CodeInvalidArgs {
			t.Fatalf("duration %d: receipt=%d err=%v want code %s", invalid, receipt, err, CodeInvalidArgs)
		}
	}
	// A valid duration reaches the transport; the scripted executor accepts it
	// and the receipt is the ordinary terminated fact.
	for _, valid := range []int{50, 300, 2000} {
		receipt, err := d.Swipe(ctx, 61, 10, 20, 30, 40, valid)
		if err != nil || receipt != device.DispatchTerminated {
			t.Fatalf("duration %d: receipt=%d err=%v", valid, receipt, err)
		}
	}
}

func TestShellReportsExitCode(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "exit3")
	result, err := d.Shell(ctx, "true")
	if err != nil {
		t.Fatalf("Shell: %v", err)
	}
	if result.ExitCode != 3 || strings.TrimSpace(string(result.Stdout)) != "out" {
		t.Fatalf("result=%+v", result)
	}
	if _, err := d.shellChecked(ctx, "true"); CodeOf(err) != CodeExitCode {
		t.Fatalf("checked code=%q", CodeOf(err))
	}
}

func TestShellTimeoutIsControlled(t *testing.T) {
	d, base := newStubDeviceWithContext(t, "hang")
	ctx, cancel := context.WithTimeout(base, 700*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := d.shellWith(ctx, 700*time.Millisecond, "true")
	if CodeOf(err) != CodeCancelled {
		t.Fatalf("code=%q err=%v", CodeOf(err), err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("timeout not enforced: %v", elapsed)
	}
}

func TestRemoteHashParsing(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "remote-hash")
	if got := d.remoteHashOf(ctx, d.remoteJarPath); got != U2JarSHA256 {
		t.Fatalf("remote hash=%q", got)
	}
	d.remoteJarPath = "/data/local/tmp/missing.jar"
	if got := d.remoteHashOf(ctx, d.remoteJarPath); got != "" {
		t.Fatalf("unexpected hash=%q", got)
	}
}

func TestVerifyLocalJarHash(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "u2.jar")
	if err := os.WriteFile(good, []byte("not the pinned artifact"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyLocalJar(good); CodeOf(err) != CodeArtifact {
		t.Fatalf("unpinned artifact code=%q", CodeOf(err))
	}
	if _, err := verifyLocalJar(filepath.Join(dir, "missing.jar")); CodeOf(err) != CodeArtifact {
		t.Fatalf("missing artifact code=%q", CodeOf(err))
	}
	if _, err := verifyLocalJar(""); CodeOf(err) != CodeArtifact {
		t.Fatalf("empty path code=%q", CodeOf(err))
	}
	if _, err := verifyLocalJar(dir); CodeOf(err) != CodeArtifact {
		t.Fatalf("directory code=%q", CodeOf(err))
	}
	sum, err := hashFile(good)
	if err != nil || len(sum) != 64 || sum != strings.ToLower(sum) {
		t.Fatalf("hashFile=%q err=%v", sum, err)
	}
	if sum == U2JarSHA256 {
		t.Fatal("the fixture must not match the pinned hash")
	}
	if U2JarSHA256 != "28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3" {
		t.Fatalf("pinned hash changed: %q", U2JarSHA256)
	}
}

// gateExec delegates to the transcript executor after a test hook runs.
type gateExec struct {
	*transcriptExecutor
	hook func(ctx context.Context) error
}

func (g *gateExec) RunShell(ctx context.Context, timeout time.Duration, command string) (ShellResult, error) {
	if err := g.hook(ctx); err != nil {
		return ShellResult{}, err
	}
	return g.transcriptExecutor.RunShell(ctx, timeout, command)
}

func (g *gateExec) RunReceipted(ctx context.Context, timeout time.Duration, command string) (ShellResult, device.DispatchReceipt, error) {
	if err := g.hook(ctx); err != nil {
		return ShellResult{}, 0, err
	}
	return g.transcriptExecutor.RunReceipted(ctx, timeout, command)
}

// concurrencyServer answers the hierarchy read only after the foreground read
// started (when wait is set), and optionally with a failure status. The
// display-scoped endpoint serves the raw document; /jsonrpc/0 stays available
// for the compatibility fallback.
func concurrencyServer(t *testing.T, fgStarted <-chan struct{}, xml string, status int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-fgStarted:
		case <-time.After(3 * time.Second):
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/hierarchy" {
			_, _ = io.WriteString(w, xml)
			return
		}
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":`+quoteJSON(xml)+`}`)
	}))
}

func installGate(d *Device, hook func(ctx context.Context) error) {
	inner := d.exec.(*transcriptExecutor)
	d.exec = &gateExec{transcriptExecutor: inner, hook: hook}
}

func TestCaptureRunsHierarchyAndForegroundConcurrently(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "capture")
	started := make(chan struct{})
	var once sync.Once
	installGate(d, func(context.Context) error {
		once.Do(func() { close(started) })
		return nil
	})
	server := concurrencyServer(t, started, captureXML, 0)
	defer server.Close()
	d.testBase = server.URL
	// The RPC answers only after Foreground began; a serial capture fails.
	capture, err := d.Capture(ctx, device.Display{ID: 0, Width: 1080, Height: 2400})
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	if capture.Foreground.State != device.ForegroundPresent {
		t.Fatalf("foreground=%+v", capture.Foreground)
	}
}

func TestCaptureNilContext(t *testing.T) {
	d, _ := newStubDeviceWithContext(t, "capture")
	//lint:ignore SA1012 nil context is the case under test
	if _, err := d.Capture(nil, device.Display{ID: 0, Width: 1080, Height: 2400}); err != errContextEnded {
		t.Fatalf("err=%v", err)
	}
}

func runCancelCase(t *testing.T, display device.Display, xml string, status int) {
	d, ctx := newStubDeviceWithContext(t, "capture")
	started := make(chan struct{})
	cancelled := make(chan struct{})
	var once sync.Once
	installGate(d, func(c context.Context) error {
		once.Do(func() { close(started) })
		select {
		case <-c.Done():
			close(cancelled)
			return c.Err()
		case <-time.After(5 * time.Second):
			return nil
		}
	})
	server := concurrencyServer(t, started, xml, status)
	defer server.Close()
	d.testBase = server.URL
	begin := time.Now()
	if _, err := d.Capture(ctx, display); err == nil {
		t.Fatal("capture must fail")
	}
	if time.Since(begin) > 3*time.Second {
		t.Fatal("capture did not return promptly")
	}
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("foreground never received cancellation")
	}
}

func TestCaptureCancelsForegroundOnRPCFailure(t *testing.T) {
	runCancelCase(t, device.Display{ID: 0, Width: 1080, Height: 2400}, captureXML, http.StatusInternalServerError)
}

func TestCaptureCancelsForegroundOnControlPackage(t *testing.T) {
	d, _ := newStubDeviceWithContext(t, "capture")
	xml := `<hierarchy rotation="0"><node class="android.widget.Button" package="` + d.controlPackage +
		`" display-id="61" visible-to-user="true" bounds="[0,0][10,10]" /></hierarchy>`
	runCancelCase(t, device.Display{ID: 61, Width: 1080, Height: 2400}, xml, 0)
}

func TestCaptureForegroundFailureDegradesToUnknown(t *testing.T) {
	d, ctx := newStubDeviceWithContext(t, "capture")
	installGate(d, func(context.Context) error { return errors.New("boom") })
	server := newCaptureServer(t, captureXML)
	defer server.Close()
	d.testBase = server.URL
	capture, err := d.Capture(ctx, device.Display{ID: 0, Width: 1080, Height: 2400})
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	if capture.Foreground.State != device.ForegroundUnknown {
		t.Fatalf("foreground=%+v", capture.Foreground)
	}
}
