package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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

type shutdownHarness struct {
	url        string
	closeStdin func()
	done       chan int
	finished   chan struct{}
	stdout     *syncedBuffer
}

func startDeviceMCPShutdownHarness(t *testing.T, serviceURL string) *shutdownHarness {
	t.Helper()
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	_ = reserved.Close()
	body := fmt.Sprintf(`{"service":{"base_url":%q,"agent_token":%q},`+
		`"transport":"http","http":{"listen":%q,"token":%q,"allowed_origins":[]}}`,
		serviceURL, sharedAccessToken, "127.0.0.1:"+strconv.Itoa(port), sharedAccessToken)
	configPath := writeMCPTestConfig(t, port, body)
	stdinReader, stdinWriter := io.Pipe()
	stdout := &syncedBuffer{}
	done := make(chan int, 1)
	finished := make(chan struct{})
	go func() {
		code := run([]string{"-config", configPath, "-watch-stdin-eof"},
			stdinReader, stdout, io.Discard,
			func(string) (string, bool) { return "", false })
		done <- code
		close(finished)
	}()
	var closeOnce sync.Once
	closeStdin := func() {
		closeOnce.Do(func() { _ = stdinWriter.Close() })
	}
	t.Cleanup(func() {
		closeStdin()
		select {
		case <-finished:
		case <-time.After(4 * time.Second):
		}
		_ = stdinReader.Close()
	})
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(stdout.String(), "\n") {
		if time.Now().After(deadline) {
			closeStdin()
			t.Fatalf("device-mcp did not write readiness line: stdout=%q", stdout.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return &shutdownHarness{
		url:        "http://127.0.0.1:" + strconv.Itoa(port),
		closeStdin: closeStdin,
		done:       done,
		finished:   finished,
		stdout:     stdout,
	}
}

func rawLifecycleMCPRequest(t *testing.T, ctx context.Context, method, url string,
	headers map[string]string, body string) *http.Request {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, url+"/mcp", reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	request.Header.Set("Authorization", "Bearer "+sharedAccessToken)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	return request
}

func initializeLegacyLifecycleSession(t *testing.T, endpoint string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request := rawLifecycleMCPRequest(t, ctx, http.MethodPost, endpoint, nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",`+
			`"capabilities":{},"clientInfo":{"name":"shutdown-test","version":"1"}}}`)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	_, _ = io.ReadAll(io.LimitReader(response.Body, 1<<20))
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("initialize status = %d", response.StatusCode)
	}
	sid := response.Header.Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatal("initialize returned no Mcp-Session-Id")
	}
	return sid
}

func openHangingLegacySSE(t *testing.T, endpoint, sid string) (*http.Response, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	request := rawLifecycleMCPRequest(t, ctx, http.MethodGet, endpoint, map[string]string{
		"Accept":               "text/event-stream",
		"Mcp-Session-Id":       sid,
		"Mcp-Protocol-Version": "2025-11-25",
	}, "")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		cancel()
		t.Fatalf("GET SSE: %v", err)
	}
	if response.StatusCode != http.StatusOK ||
		!strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		response.Body.Close()
		cancel()
		t.Fatalf("GET SSE status=%d content_type=%q", response.StatusCode,
			response.Header.Get("Content-Type"))
	}
	return response, cancel
}

func TestDeviceMCPHTTPShutdownIdleLegacySSEExitsGracefully(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(writer, `{}`)
	}))
	t.Cleanup(fake.Close)
	harness := startDeviceMCPShutdownHarness(t, fake.URL)
	sid := initializeLegacyLifecycleSession(t, harness.url)
	stream, streamCancel := openHangingLegacySSE(t, harness.url, sid)
	defer func() {
		_ = stream.Body.Close()
		streamCancel()
	}()
	streamClosed := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, stream.Body)
		streamClosed <- err
	}()
	time.Sleep(50 * time.Millisecond)
	started := time.Now()
	harness.closeStdin()
	select {
	case err := <-streamClosed:
		if err != nil {
			t.Fatalf("idle SSE ended with error instead of clean EOF: %v", err)
		}
		if elapsed := time.Since(started); elapsed >= time.Second {
			t.Fatalf("idle SSE closed after %v, want graceful close before forced fallback", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("idle legacy SSE stream was not released by graceful session shutdown")
	}
	select {
	case code := <-harness.done:
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("device-mcp did not exit inside the supervisor window")
	}
	if elapsed := time.Since(started); elapsed >= 3*time.Second {
		t.Fatalf("shutdown took %v, want inside 3s window", elapsed)
	}
}

func TestDeviceMCPHTTPShutdownBlockedLegacyPostForcedExit(t *testing.T) {
	stop := make(chan struct{})
	var stopOnce sync.Once
	closeStop := func() { stopOnce.Do(func() { close(stop) }) }
	actEntered := make(chan struct{}, 1)
	fake := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/act" {
			select {
			case actEntered <- struct{}{}:
			default:
			}
			select {
			case <-request.Context().Done():
			case <-stop:
			}
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(writer, `{}`)
	}))
	t.Cleanup(func() {
		closeStop()
		fake.Close()
	})
	harness := startDeviceMCPShutdownHarness(t, fake.URL)
	sid := initializeLegacyLifecycleSession(t, harness.url)
	stream, streamCancel := openHangingLegacySSE(t, harness.url, sid)
	defer func() {
		_ = stream.Body.Close()
		streamCancel()
	}()

	postCtx, postCancel := context.WithCancel(context.Background())
	defer postCancel()
	postRequest := rawLifecycleMCPRequest(t, postCtx, http.MethodPost, harness.url, map[string]string{
		"Mcp-Session-Id":       sid,
		"Mcp-Protocol-Version": "2025-11-25",
	}, `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"act","arguments":`+
		`{"reference":"O1","operation":{"type":"key","key":"BACK"}}}}`)
	postDone := make(chan struct{})
	go func() {
		response, err := http.DefaultClient.Do(postRequest)
		if err == nil && response != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
			response.Body.Close()
		}
		close(postDone)
	}()
	select {
	case <-actEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("blocked legacy POST never reached the device service")
	}
	started := time.Now()
	harness.closeStdin()
	select {
	case code := <-harness.done:
		if code != 0 {
			t.Fatalf("forced exit code = %d, want 0", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("device-mcp did not exit inside the supervisor window")
	}
	elapsed := time.Since(started)
	if elapsed >= 3*time.Second {
		t.Fatalf("forced shutdown took %v, want inside 3s window", elapsed)
	}
	if elapsed < httpShutdownBudget-250*time.Millisecond {
		t.Fatalf("blocked shutdown returned in %v without spending the shutdown budget", elapsed)
	}
	select {
	case <-postDone:
	case <-time.After(time.Second):
		t.Fatal("forced Close did not terminate the hanging legacy POST")
	}
	postCancel()
}
