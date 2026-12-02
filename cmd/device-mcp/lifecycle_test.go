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

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const sharedAccessToken = "shared-access-token-not-for-stdout"

func writeMCPTestConfig(t *testing.T, port int, body string) string {
	t.Helper()
	if body == "" {
		body = `{"service":{"base_url":"http://127.0.0.1:18881","agent_token":"` +
			sharedAccessToken + `"},"transport":"http","http":{"listen":"127.0.0.1:` +
			strconv.Itoa(port) + `","token":"` + sharedAccessToken + `","allowed_origins":[]}}`
	}
	path := filepath.Join(t.TempDir(), "mcp-config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadConfigRequiresHTTPTransport(t *testing.T) {
	for _, transport := range []string{"stdio", "STDIO", "", "websocket"} {
		body := strings.Replace(`{"service":{"base_url":"http://127.0.0.1:18881",`+
			`"agent_token":"agent"},"transport":"stdio","http":{"listen":"127.0.0.1:18882",`+
			`"token":"agent","allowed_origins":[]}}`, `"stdio"`, strconv.Quote(transport), 1)
		_, err := loadConfig(writeMCPTestConfig(t, 18882, body))
		if err == nil || err.Error() != "config: transport must be http" {
			t.Fatalf("transport %q accepted: %v", transport, err)
		}
	}
}

func TestLoadConfigAllowsSharedAccessTokenAndAlwaysValidatesHTTP(t *testing.T) {
	transportOnly := `{"service":{"base_url":"http://127.0.0.1:18881",` +
		`"agent_token":"same-access-token"},"transport":"http","http":{"listen":"",` +
		`"token":"same-access-token","allowed_origins":[]}}`
	if _, err := loadConfig(writeMCPTestConfig(t, 18882, transportOnly)); err == nil ||
		err.Error() != "config: http listen must be host:port" {
		t.Fatalf("empty listener accepted: %v", err)
	}

	remoteListener := strings.Replace(transportOnly, `"listen":""`, `"listen":"192.0.2.10:18882"`, 1)
	if _, err := loadConfig(writeMCPTestConfig(t, 18882, remoteListener)); err == nil ||
		err.Error() != "config: http listen must target the loopback interface" {
		t.Fatalf("remote listener accepted: %v", err)
	}

	badOrigin := strings.Replace(transportOnly, `"listen":""`,
		`"listen":"127.0.0.1:18882"`, 1)
	badOrigin = strings.Replace(badOrigin, `"allowed_origins":[]`,
		`"allowed_origins":["http://evil.example/path"]`, 1)
	if _, err := loadConfig(writeMCPTestConfig(t, 18882, badOrigin)); err == nil ||
		!strings.Contains(err.Error(), "must be scheme://host[:port] only") {
		t.Fatalf("invalid origin accepted: %v", err)
	}

	shared := strings.Replace(transportOnly, `"listen":""`, `"listen":"127.0.0.1:18882"`, 1)
	cfg, err := loadConfig(writeMCPTestConfig(t, 18882, shared))
	if err != nil {
		t.Fatalf("shared access token rejected: %v", err)
	}
	if cfg.HTTP.Token != cfg.Service.AgentToken {
		t.Fatal("shared access token identity changed")
	}
}

func TestRunRejectsStdioTransportOverride(t *testing.T) {
	configPath := writeMCPTestConfig(t, 18882, "")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-config", configPath, "-transport", "stdio"},
		strings.NewReader(""), &stdout, &stderr, os.LookupEnv)
	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("rejected argv wrote stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "-transport must be http") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

// TestRunReturnsFourWhenLoopbackPortIsAlreadyBound covers the structural
// listener code the supervisor treats as non-retryable.
func TestRunReturnsFourWhenLoopbackPortIsAlreadyBound(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy loopback port: %v", err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	configPath := writeMCPTestConfig(t, port, "")

	var stdout, stderr bytes.Buffer
	code := run([]string{"-config", configPath}, strings.NewReader(""), &stdout, &stderr, os.LookupEnv)
	if code != 4 {
		t.Fatalf("run() = %d, want 4 on bind failure\nstdout:\n%s\nstderr:\n%s",
			code, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("bind failure wrote stdout: %q", stdout.String())
	}
}

type syncedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *syncedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type mcpReadyReceipt struct {
	Ready           bool   `json:"ready"`
	Role            string `json:"role"`
	InstanceID      string `json:"instance_id"`
	PID             int    `json:"pid"`
	Listen          string `json:"listen"`
	ReleaseVersion  string `json:"release_version"`
	ContractVersion string `json:"contract_version"`
}

// TestRunWritesSingleReadyLineAndExitsZeroOnStdinEOF proves the supervised HTTP
// startup: one readiness line, a UUID instance identity, then a graceful exit
// on keepalive EOF inside the supervisor's 3s window.
func TestRunWritesSingleReadyLineAndExitsZeroOnStdinEOF(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	_ = reserved.Close()
	configPath := writeMCPTestConfig(t, port, "")
	stdinReader, stdinWriter := io.Pipe()
	defer stdinWriter.Close()
	var stdout syncedBuffer
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"-config", configPath, "-watch-stdin-eof"},
			stdinReader, &stdout, io.Discard, os.LookupEnv)
	}()

	deadline := time.Now().Add(8 * time.Second)
	for !strings.Contains(stdout.String(), "\n") {
		if time.Now().After(deadline) {
			t.Fatalf("no readiness line; stdout: %q", stdout.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	text := stdout.String()
	var receipt mcpReadyReceipt
	if err := json.Unmarshal([]byte(strings.TrimSuffix(text, "\n")), &receipt); err != nil {
		t.Fatalf("decode readiness line %q: %v", text, err)
	}
	if !receipt.Ready || receipt.Role != "device-mcp" {
		t.Fatalf("readiness receipt = %+v", receipt)
	}
	if len(receipt.InstanceID) != 36 || receipt.PID <= 0 {
		t.Fatalf("readiness identity missing: %+v", receipt)
	}
	if receipt.Listen != net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) {
		t.Fatalf("readiness listen = %q", receipt.Listen)
	}
	if receipt.ReleaseVersion != protocol.ReleaseVersion ||
		receipt.ContractVersion != protocol.ContractVersion {
		t.Fatalf("readiness versions = %+v", receipt)
	}
	for _, secret := range []string{sharedAccessToken, "mcp-config.json"} {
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
	case <-time.After(3 * time.Second):
		t.Fatal("run did not finish inside the supervisor's 3s shutdown window")
	}
	if count := strings.Count(stdout.String(), "\n"); count != 1 {
		t.Fatalf("stdout line count = %d, want exactly 1: %q", count, stdout.String())
	}
}

// TestConfigurationErrorsNeverEchoPrivateValues keeps load/validation failures
// inside fixed controlled text: a local config path and an origin-shaped value
// may both contain private material.
func TestConfigurationErrorsNeverEchoPrivateValues(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "private-mcp-config.json")
	_, err := loadConfig(missing)
	if err == nil {
		t.Fatal("missing config was accepted")
	}
	if strings.Contains(err.Error(), missing) || strings.Contains(err.Error(), "private-mcp-config") {
		t.Fatalf("config read error leaked a path: %v", err)
	}

	for _, origin := range []string{
		"http://user:secret@evil.example/path",
		"http://evil.example/path?token=secret",
		"mailto:secret@evil.example",
	} {
		err := validateOrigin(origin)
		if err == nil {
			t.Fatalf("origin %q was accepted", origin)
		}
		if strings.Contains(err.Error(), origin) || strings.Contains(err.Error(), "secret") ||
			strings.Contains(err.Error(), "evil.example") {
			t.Fatalf("origin error leaked its value: %v", err)
		}
	}
}

func TestDeviceMCPShutdownBudgetFitsSupervisorWindow(t *testing.T) {
	if httpShutdownBudget >= 3*time.Second {
		t.Fatalf("HTTP shutdown budget %v does not fit the 3s supervisor window", httpShutdownBudget)
	}
}
