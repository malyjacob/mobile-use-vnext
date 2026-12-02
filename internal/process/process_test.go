package process

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestWriteReadyEmitsExactlyOneJSONLine(t *testing.T) {
	var output bytes.Buffer
	receipt := NewReadyReceipt("device-service", "00000000-0000-4000-8000-000000000001",
		"127.0.0.1:18880", "0.45.0", "37")
	if err := WriteReady(&output, receipt); err != nil {
		t.Fatalf("WriteReady: %v", err)
	}
	text := output.String()
	if strings.Count(text, "\n") != 1 || !strings.HasSuffix(text, "\n") {
		t.Fatalf("readiness output is not one line: %q", text)
	}
	var decoded ReadyReceipt
	if err := json.Unmarshal([]byte(strings.TrimSuffix(text, "\n")), &decoded); err != nil {
		t.Fatalf("decode readiness line: %v", err)
	}
	if decoded != receipt {
		t.Fatalf("decoded = %+v, want %+v", decoded, receipt)
	}
	if decoded.PID != os.Getpid() {
		t.Fatalf("pid = %d, want %d", decoded.PID, os.Getpid())
	}
}

func TestWriteReadyRejectsIncompleteReceipt(t *testing.T) {
	var output bytes.Buffer
	if err := WriteReady(&output, ReadyReceipt{Ready: true, Role: "device-mcp"}); err == nil {
		t.Fatal("incomplete readiness receipt was accepted")
	}
	if output.Len() != 0 {
		t.Fatalf("rejected receipt wrote output: %q", output.String())
	}
	if err := WriteReady(nil, NewReadyReceipt("role", "id", "127.0.0.1:1", "0.45.0", "37")); err == nil {
		t.Fatal("nil writer was accepted")
	}
}

func TestWatchStdinEOFCancelsOnlyWhenTheKeepalivePipeCloses(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelled := make(chan struct{})
	go func() {
		WatchStdinEOF(ctx, reader, cancel)
		close(cancelled)
	}()

	select {
	case <-ctx.Done():
		t.Fatal("open keepalive pipe cancelled the process")
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := writer.Write([]byte("ignored keepalive bytes")); err != nil {
		t.Fatalf("write keepalive data: %v", err)
	}
	select {
	case <-ctx.Done():
		t.Fatal("keepalive data cancelled the process")
	case <-time.After(50 * time.Millisecond):
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("close keepalive pipe: %v", err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("keepalive EOF did not cancel the process context")
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("stdin watcher did not finish after EOF")
	}
}

func TestNewUUIDIsCanonicalVersionFour(t *testing.T) {
	first, err := NewUUID()
	if err != nil {
		t.Fatalf("NewUUID: %v", err)
	}
	second, err := NewUUID()
	if err != nil {
		t.Fatalf("NewUUID: %v", err)
	}
	if first == second {
		t.Fatalf("two calls returned the same UUID %q", first)
	}
	if len(first) != 36 || first[8] != '-' || first[13] != '-' || first[18] != '-' || first[23] != '-' {
		t.Fatalf("UUID is not canonical: %q", first)
	}
	if first[14] != '4' {
		t.Fatalf("UUID version nibble = %q, want 4", first[14])
	}
	switch first[19] {
	case '8', '9', 'a', 'b':
	default:
		t.Fatalf("UUID variant nibble = %q, want 8/9/a/b", first[19])
	}
}
