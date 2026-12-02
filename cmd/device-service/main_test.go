package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// writeServiceConfig creates one minimally valid development config. The ADB
// executable deliberately does not exist: startup must reach the HTTP listen
// decision without requiring a device, and cleanup must fail its bounded device
// stop quickly.
func writeServiceConfig(t *testing.T, port int) string {
	t.Helper()
	directory := t.TempDir()
	jar := filepath.Join(directory, "u2.jar")
	dex := filepath.Join(directory, "applist.dex")
	for _, path := range []string{jar, dex} {
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	body := map[string]any{
		"backend":   "adb",
		"server":    map[string]any{"host": "127.0.0.1", "port": port},
		"state_dir": filepath.Join(directory, "state"),
		"adb": map[string]any{
			"path": "mobile-use-test-missing-adb", "serial": "fixture",
			"u2_port": 9008, "timeout_seconds": 1,
		},
		"tokens": map[string]any{
			"agent": "agent-token-not-for-stdout", "control": "control-token-not-for-stdout",
		},
		"u2_jar_path":      jar,
		"applist_dex_path": dex,
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode config: %v", err)
	}
	path := filepath.Join(directory, "service.json")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestRunReturnsSixWhenLoopbackPortIsAlreadyBound is the red-first reproduction
// of the original defect: the asynchronous ListenAndServe goroutine reported a
// bind failure only as an event and run returned success. The structural exit
// code for a synchronous bind failure is 6.
func TestRunReturnsSixWhenLoopbackPortIsAlreadyBound(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy loopback port: %v", err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	configPath := writeServiceConfig(t, port)

	var stdout, stderr bytes.Buffer
	code := run([]string{"-config", configPath}, strings.NewReader(""), &stdout, &stderr)
	if code != 6 {
		t.Fatalf("run() = %d, want 6 on bind failure\nstdout:\n%s\nstderr:\n%s",
			code, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("bind failure wrote stdout: %q", stdout.String())
	}
}

// safeBuffer is the concurrent stdout sink used while run is still serving.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func reserveLoopbackPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return port
}

func waitForReadyLine(t *testing.T, output *safeBuffer, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		text := output.String()
		if strings.Contains(text, "\n") {
			return text
		}
		if time.Now().After(deadline) {
			t.Fatalf("no readiness line within %v; stdout: %q", timeout, text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type readyReceipt struct {
	Ready           bool   `json:"ready"`
	Role            string `json:"role"`
	InstanceID      string `json:"instance_id"`
	PID             int    `json:"pid"`
	Listen          string `json:"listen"`
	ReleaseVersion  string `json:"release_version"`
	ContractVersion string `json:"contract_version"`
}

// TestRunWritesSingleReadyLineAndExitsZeroOnStdinEOF proves the supervised
// startup contract: exactly one stdout line after the bind, then the same
// graceful exit as SIGTERM when the keepalive write end closes.
func TestRunWritesSingleReadyLineAndExitsZeroOnStdinEOF(t *testing.T) {
	port := reserveLoopbackPort(t)
	configPath := writeServiceConfig(t, port)
	stdinReader, stdinWriter := io.Pipe()
	defer stdinWriter.Close()
	var stdout safeBuffer
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"-config", configPath, "-watch-stdin-eof"},
			stdinReader, &stdout, io.Discard)
	}()

	text := waitForReadyLine(t, &stdout, 8*time.Second)
	line := strings.TrimSuffix(text, "\n")
	var receipt readyReceipt
	if err := json.Unmarshal([]byte(line), &receipt); err != nil {
		t.Fatalf("decode readiness line %q: %v", line, err)
	}
	if !receipt.Ready || receipt.Role != "device-service" {
		t.Fatalf("readiness receipt = %+v", receipt)
	}
	if receipt.InstanceID == "" || receipt.PID <= 0 {
		t.Fatalf("readiness identity missing: %+v", receipt)
	}
	if receipt.Listen != net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) {
		t.Fatalf("readiness listen = %q", receipt.Listen)
	}
	if receipt.ReleaseVersion != protocol.ReleaseVersion ||
		receipt.ContractVersion != protocol.ContractVersion {
		t.Fatalf("readiness versions = %+v", receipt)
	}
	for _, secret := range []string{
		"agent-token-not-for-stdout", "control-token-not-for-stdout",
		"mobile-use-test-missing-adb", "service.json",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("readiness line leaked %q: %q", secret, text)
		}
	}

	if err := stdinWriter.Close(); err != nil {
		t.Fatalf("close keepalive write end: %v", err)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("run() = %d after keepalive EOF, want 0", code)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("run did not finish inside the supervisor's 6s shutdown window")
	}
	if count := strings.Count(stdout.String(), "\n"); count != 1 {
		t.Fatalf("stdout line count = %d, want exactly 1: %q", count, stdout.String())
	}
}

// TestDeviceServiceShutdownBudgetsFitSupervisorWindow keeps the static budget
// split honest. The engine tail includes its fixed ledger timeout; the device
// tail includes the cleanup head start plus StopU2; both run concurrently and
// must finish before the internal deadline, which itself leaves margin inside
// the supervisor's 6s hard kill.
func TestDeviceServiceShutdownBudgetsFitSupervisorWindow(t *testing.T) {
	engineLedger := engine.DefaultConfig("test", "agent").LedgerTimeout
	engineTail := engineShutdownBudget + engineLedger
	deviceTail := engineCleanupGrace + deviceStopBudget
	effective := engineTail
	if deviceTail > effective {
		effective = deviceTail
	}
	if effective > gracefulShutdownDeadline {
		t.Fatalf("concurrent shutdown tail %v exceeds the graceful deadline %v", effective, gracefulShutdownDeadline)
	}
	if gracefulShutdownDeadline >= 6*time.Second {
		t.Fatalf("graceful deadline %v leaves no margin under the supervisor's 6s kill", gracefulShutdownDeadline)
	}
	if httpShutdownBudget > engineCleanupGrace {
		t.Fatalf("HTTP drain budget %v outlasts the engine cleanup grace %v", httpShutdownBudget, engineCleanupGrace)
	}
	if bridgeStopBudget > deviceStopBudget {
		t.Fatalf("bridge stop budget %v exceeds the device stop budget", bridgeStopBudget)
	}
}
