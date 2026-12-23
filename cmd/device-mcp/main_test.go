package main

import (
	"bytes"
	"flag"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	mcpserver "github.com/malyjacob/mobile-use-vnext/internal/mcp"
)

func configuredModeForTest(t *testing.T, args []string, environment map[string]string) (mcpserver.ResultMode, error) {
	t.Helper()
	flags := flag.NewFlagSet("device-mcp-test", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	value := flags.String("result-mode", "", "result mode")
	if err := flags.Parse(args); err != nil {
		t.Fatalf("FlagSet.Parse(%v): %v", args, err)
	}
	return configuredResultMode(flags, *value, func(key string) (string, bool) {
		value, present := environment[key]
		return value, present
	})
}

func TestResultModeDefaultAndPrecedence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        []string
		environment map[string]string
		want        mcpserver.ResultMode
		wantErr     bool
	}{
		{name: "default text", want: mcpserver.ResultModeText},
		{name: "explicit both remains selectable", args: []string{"-result-mode=both"}, want: mcpserver.ResultModeBoth},
		{name: "environment both remains selectable", environment: map[string]string{mcpserver.ResultModeEnv: "both"}, want: mcpserver.ResultModeBoth},
		{name: "environment text", environment: map[string]string{mcpserver.ResultModeEnv: "text"}, want: mcpserver.ResultModeText},
		{name: "flag both over environment text", args: []string{"-result-mode=both"}, environment: map[string]string{mcpserver.ResultModeEnv: "text"}, want: mcpserver.ResultModeBoth},
		{name: "flag structured over environment text", args: []string{"-result-mode=structured"}, environment: map[string]string{mcpserver.ResultModeEnv: "text"}, want: mcpserver.ResultModeStructured},
		{name: "flag text over invalid environment", args: []string{"-result-mode=text"}, environment: map[string]string{mcpserver.ResultModeEnv: "legacy"}, want: mcpserver.ResultModeText},
		{name: "empty environment rejected", environment: map[string]string{mcpserver.ResultModeEnv: ""}, wantErr: true},
		{name: "invalid environment rejected", environment: map[string]string{mcpserver.ResultModeEnv: "Text"}, wantErr: true},
		{name: "explicit empty beats valid environment", args: []string{"-result-mode="}, environment: map[string]string{mcpserver.ResultModeEnv: "text"}, wantErr: true},
		{name: "explicit invalid beats valid environment", args: []string{"-result-mode=legacy"}, environment: map[string]string{mcpserver.ResultModeEnv: "text"}, wantErr: true},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := configuredModeForTest(t, test.args, test.environment)
			if test.wantErr {
				if err == nil {
					t.Fatalf("configured result mode = %v, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("configured result mode: %v", err)
			}
			if got != test.want {
				t.Fatalf("configured result mode = %v, want %v", got, test.want)
			}
		})
	}
}

func TestResultModeBothRemainsZeroValue(t *testing.T) {
	t.Parallel()

	var zero mcpserver.ResultMode
	if zero != mcpserver.ResultModeBoth {
		t.Fatalf("zero ResultMode = %v, want both", zero)
	}
	if mcpserver.ResultModeBoth.String() != "both" {
		t.Fatalf("ResultModeBoth.String() = %q, want both", mcpserver.ResultModeBoth.String())
	}
}

func TestRunRejectsInvalidResultModeWithExitTwo(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		environment map[string]string
	}{
		{
			name:        "explicit empty",
			args:        []string{"-config", "unused.json", "-result-mode="},
			environment: map[string]string{mcpserver.ResultModeEnv: "text"},
		},
		{
			name:        "invalid environment",
			args:        []string{"-config", "unused.json"},
			environment: map[string]string{mcpserver.ResultModeEnv: "legacy"},
		},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer
			code := run(test.args, strings.NewReader(""), &stdout, &stderr, func(key string) (string, bool) {
				value, present := test.environment[key]
				return value, present
			})
			if code != 2 {
				t.Fatalf("run() = %d, want 2", code)
			}
			if !strings.Contains(stderr.String(), "invalid result mode") {
				t.Fatalf("stderr = %q, want invalid result mode", stderr.String())
			}
		})
	}
}

func TestLogMCPStartIncludesResultMode(t *testing.T) {
	t.Parallel()

	for _, mode := range []mcpserver.ResultMode{
		mcpserver.ResultModeBoth,
		mcpserver.ResultModeText,
		mcpserver.ResultModeStructured,
	} {
		mode := mode
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			var output bytes.Buffer
			logger := eventlog.NewWithOptions(eventlog.Options{
				Out:       &output,
				Component: eventlog.ComponentMCP,
			})
			logMCPStart(logger, "http", mode)
			logger.Close()
			if logger.RejectedKeys() != 0 {
				t.Fatalf("rejected keys = %d, want 0", logger.RejectedKeys())
			}
			records, err := eventlog.ParseLines(output.String())
			if err != nil {
				t.Fatalf("ParseLines: %v\n%s", err, output.String())
			}
			if len(records) != 1 {
				t.Fatalf("log records = %d, want 1", len(records))
			}
			rec := records[0]
			if rec["event"] != "mcp.start" {
				t.Fatalf("event = %v, want mcp.start", rec["event"])
			}
			if rec["component"] != eventlog.ComponentMCP {
				t.Fatalf("component = %v, want %s", rec["component"], eventlog.ComponentMCP)
			}
			if rec["mode"] != "http" {
				t.Fatalf("mode = %v, want http", rec["mode"])
			}
			if gotCount, ok := rec["count"].(float64); !ok || int(gotCount) != mcpserver.ToolCount() {
				t.Fatalf("count = %v, want %d", rec["count"], mcpserver.ToolCount())
			}
			if rec["result_mode"] != mode.String() {
				t.Fatalf("result_mode = %v, want %s", rec["result_mode"], mode.String())
			}
		})
	}
}

func TestRunRejectsInvalidLogFileWithExitTwo(t *testing.T) {
	dirty := t.TempDir() + string(filepath.Separator) + "sub" + string(filepath.Separator) + ".." + string(filepath.Separator) + "mcp.log"
	nulPath := filepath.Join(t.TempDir(), "bad\x00.log")
	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "relative", path: "logs/mcp.log"},
		{name: "dirty", path: dirty},
		{name: "nul", path: nulPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run([]string{"-config", "unused.json", "-log-file", tc.path},
				strings.NewReader(""), &stdout, &stderr, func(string) (string, bool) { return "", false })
			if code != 2 {
				t.Fatalf("run() = %d, want 2 (stderr=%q)", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), "invalid -log-file") {
				t.Fatalf("stderr = %q, want invalid -log-file", stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("unexpected stdout: %q", stdout.String())
			}
		})
	}
}

func TestRunWritesLogFileAndLogsShutdownSessionClosed(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(fake.Close)

	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	_ = reserved.Close()

	cfgBody := `{"service":{"base_url":"` + fake.URL + `","agent_token":"` + sharedAccessToken +
		`"},"transport":"http","http":{"listen":"127.0.0.1:` + strconv.Itoa(port) +
		`","token":"` + sharedAccessToken + `","allowed_origins":[]}}`
	configPath := writeMCPTestConfig(t, port, cfgBody)
	logPath := filepath.Join(t.TempDir(), "logs", "mcp.log")

	stdinReader, stdinWriter := io.Pipe()
	stdout := &syncedBuffer{}
	var stderr syncedBuffer
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"-config", configPath, "-watch-stdin-eof", "-log-file", logPath},
			stdinReader, stdout, &stderr, func(string) (string, bool) { return "", false })
	}()

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(stdout.String(), "\n") {
		if time.Now().After(deadline) {
			_ = stdinWriter.Close()
			t.Fatalf("no readiness line: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	endpoint := "http://127.0.0.1:" + strconv.Itoa(port)
	sid := initializeLegacyLifecycleSession(t, endpoint)
	stream, streamCancel := openHangingLegacySSE(t, endpoint, sid)
	defer func() {
		_ = stream.Body.Close()
		streamCancel()
	}()
	time.Sleep(30 * time.Millisecond)

	_ = stdinWriter.Close()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("run() = %d, want 0 (stderr=%q)", code, stderr.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("device-mcp did not shut down within 3s")
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if strings.Contains(string(raw), sharedAccessToken) || strings.Contains(string(raw), sid) {
		t.Fatal("log file leaked token or session ID")
	}
	records, err := eventlog.ParseLines(string(raw))
	if err != nil {
		t.Fatalf("ParseLines: %v\n%s", err, string(raw))
	}
	var prevSeq uint64
	var sawStart, sawCreated, sawClosed bool
	for _, rec := range records {
		if rec["schema_version"] != float64(eventlog.SchemaVersion) || rec["component"] != eventlog.ComponentMCP {
			t.Fatalf("bad header: %+v", rec)
		}
		seq := uint64(rec["seq"].(float64))
		if seq <= prevSeq {
			t.Fatalf("seq %d not strictly greater than %d", seq, prevSeq)
		}
		prevSeq = seq
		switch rec["event"] {
		case "mcp.start":
			sawStart = rec["mode"] == "http" && rec["result_mode"] == "text"
		case "mcp.session.created":
			sawCreated = rec["state"] == "created"
		case "mcp.session.closed":
			if rec["reason"] == "shutdown" && rec["count"] == float64(1) {
				sawClosed = true
			}
		}
	}
	if !sawStart || !sawCreated || !sawClosed {
		t.Fatalf("missing expected events: start=%v created=%v closed=%v\n%s",
			sawStart, sawCreated, sawClosed, string(raw))
	}
}
