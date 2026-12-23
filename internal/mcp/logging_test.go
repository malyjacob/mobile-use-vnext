package mcp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

type lockedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newTestMCPLogger(t *testing.T) (*eventlog.Logger, *lockedLogBuffer) {
	t.Helper()
	buf := &lockedLogBuffer{}
	logger := eventlog.NewWithOptions(eventlog.Options{
		Out:        buf,
		Component:  eventlog.ComponentMCP,
		InstanceID: "test-mcp-instance",
	})
	return logger, buf
}

func parseMCPLogEvents(t *testing.T, logger *eventlog.Logger, buf *lockedLogBuffer) []map[string]any {
	t.Helper()
	logger.Close()
	if logger.RejectedKeys() != 0 {
		t.Fatalf("rejected keys = %d, want 0", logger.RejectedKeys())
	}
	records, err := eventlog.ParseLines(buf.String())
	if err != nil {
		t.Fatalf("ParseLines: %v\n%s", err, buf.String())
	}
	var prevSeq uint64
	for i, rec := range records {
		if rec["schema_version"] != float64(eventlog.SchemaVersion) {
			t.Fatalf("record %d schema_version = %v", i, rec["schema_version"])
		}
		if rec["component"] != eventlog.ComponentMCP {
			t.Fatalf("record %d component = %v", i, rec["component"])
		}
		seqF, ok := rec["seq"].(float64)
		if !ok || uint64(seqF) <= prevSeq {
			t.Fatalf("record %d seq = %v not strictly greater than %d", i, rec["seq"], prevSeq)
		}
		prevSeq = uint64(seqF)
	}
	return records
}

func findEvent(records []map[string]any, name string) (map[string]any, bool) {
	for _, rec := range records {
		if rec["event"] == name {
			return rec, true
		}
	}
	return nil, false
}

func TestMCPToolLoggingAndRequestIDPropagation(t *testing.T) {
	var seenReqID, seenOpID string
	fake := newTestDeviceService(t)
	fake.setHandler("app", func(w http.ResponseWriter, r *http.Request, body string) {
		seenReqID = r.Header.Get("X-Mobile-Use-Request")
		seenOpID = r.Header.Get("X-Mobile-Use-Operation")
		writeTestJSON(w, http.StatusOK, `{"operation_id":"`+seenOpID+`","app":{"kind":"find","items":[],"total":0,"truncated":false,"captured_at":"now"}}`)
	})
	logger, buf := newTestMCPLogger(t)
	a := &adapter{client: newTestDeviceClient(t, fake), logger: logger, defaultResultMode: ResultModeText}
	res := a.handleWithVersion(context.Background(), testDefinitionByName(t, "app"),
		[]byte(`{"kind":"find"}`), ResultModeText, protocolVersion)
	if res.IsError {
		t.Fatalf("unexpected error result: %+v", res)
	}
	records := parseMCPLogEvents(t, logger, buf)
	ev, ok := findEvent(records, "mcp.tool")
	if !ok {
		t.Fatalf("missing mcp.tool event: %+v", records)
	}
	if !eventlog.IsValidRequestID(seenReqID) {
		t.Fatalf("upstream X-Mobile-Use-Request = %q invalid", seenReqID)
	}
	if ev["level"] != "INFO" {
		t.Fatalf("level = %v, want INFO", ev["level"])
	}
	if ev["request_id"] != seenReqID {
		t.Fatalf("request_id = %v, upstream = %q", ev["request_id"], seenReqID)
	}
	if ev["operation_id"] != seenOpID {
		t.Fatalf("operation_id = %v, upstream = %q", ev["operation_id"], seenOpID)
	}
	if ev["tool"] != "app" || ev["app_kind"] != "find" {
		t.Fatalf("tool/app_kind = %v/%v", ev["tool"], ev["app_kind"])
	}
	if ev["protocol_version"] != protocolVersion {
		t.Fatalf("protocol_version = %v, want %s", ev["protocol_version"], protocolVersion)
	}
	if ev["result_mode"] != "text" {
		t.Fatalf("result_mode = %v, want text", ev["result_mode"])
	}
	if ev["http_status"] != float64(http.StatusOK) {
		t.Fatalf("http_status = %v, want 200", ev["http_status"])
	}
	if ev["is_error"] != false {
		t.Fatalf("is_error = %v, want false", ev["is_error"])
	}
	if _, hasMS := ev["ms"]; !hasMS {
		t.Fatalf("missing ms field: %+v", ev)
	}
}

func TestMCPToolCancelledForwardsSameRequestIDToEnd(t *testing.T) {
	fake := newTestDeviceService(t)
	var mu sync.Mutex
	var actReqID, endReqID, actOpID string
	fake.setHandler("act", func(w http.ResponseWriter, r *http.Request, body string) {
		mu.Lock()
		actReqID = r.Header.Get("X-Mobile-Use-Request")
		actOpID = r.Header.Get("X-Mobile-Use-Operation")
		mu.Unlock()
		fake.blockTestUntilStopped(w, r, body)
	})
	fake.setHandler("end", func(w http.ResponseWriter, r *http.Request, body string) {
		mu.Lock()
		endReqID = r.Header.Get("X-Mobile-Use-Request")
		mu.Unlock()
		testEndHandler()(w, r, body)
	})
	logger, buf := newTestMCPLogger(t)
	a := &adapter{client: newTestDeviceClient(t, fake), logger: logger, defaultResultMode: ResultModeText}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *sdk.CallToolResult, 1)
	go func() {
		done <- a.handle(ctx, testDefinitionByName(t, "act"),
			[]byte(`{"reference":"O1","operation":{"type":"key","key":"BACK"}}`))
	}()
	fake.waitFor(t, "act", 1, mcpTestTimeout)
	cancel()
	fake.waitFor(t, "end", 1, mcpTestTimeout)
	res := <-done
	if !res.IsError {
		t.Fatal("expected cancelled call to be error")
	}

	mu.Lock()
	gotActReqID, gotEndReqID, gotActOpID := actReqID, endReqID, actOpID
	mu.Unlock()
	if !eventlog.IsValidRequestID(gotActReqID) || gotActReqID != gotEndReqID {
		t.Fatalf("act request_id %q != end request_id %q", gotActReqID, gotEndReqID)
	}

	records := parseMCPLogEvents(t, logger, buf)
	cancelled, ok := findEvent(records, "mcp.tool.cancelled")
	if !ok {
		t.Fatalf("missing mcp.tool.cancelled: %+v", records)
	}
	if cancelled["level"] != "WARN" || cancelled["end_sent"] != true {
		t.Fatalf("cancelled = %+v", cancelled)
	}
	if cancelled["request_id"] != gotActReqID || cancelled["operation_id"] != gotActOpID {
		t.Fatalf("cancelled correlation = %+v (want req=%s op=%s)", cancelled, gotActReqID, gotActOpID)
	}
	if cancelled["tool"] != "act" {
		t.Fatalf("cancelled tool = %v", cancelled["tool"])
	}
	toolEv, ok := findEvent(records, "mcp.tool")
	if !ok {
		t.Fatalf("missing mcp.tool: %+v", records)
	}
	if toolEv["level"] != "WARN" || toolEv["is_error"] != true || toolEv["request_id"] != gotActReqID {
		t.Fatalf("mcp.tool = %+v", toolEv)
	}
}

func TestMCPUpstreamErrorLogged(t *testing.T) {
	t.Run("non-json HTTP 502", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("status", func(w http.ResponseWriter, r *http.Request, body string) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("bad gateway"))
		})
		logger, buf := newTestMCPLogger(t)
		a := &adapter{client: newTestDeviceClient(t, fake), logger: logger, defaultResultMode: ResultModeText}
		res := a.handle(context.Background(), testDefinitionByName(t, "status"), []byte(`{}`))
		if !res.IsError {
			t.Fatal("expected error result")
		}
		records := parseMCPLogEvents(t, logger, buf)
		ev, ok := findEvent(records, "mcp.upstream.error")
		if !ok {
			t.Fatalf("missing mcp.upstream.error: %+v", records)
		}
		if ev["level"] != "WARN" || ev["http_status"] != float64(http.StatusBadGateway) || ev["tool"] != "status" {
			t.Fatalf("upstream event = %+v", ev)
		}
		if ev["code"] != client.ErrorResponse {
			t.Fatalf("code = %v, want %s", ev["code"], client.ErrorResponse)
		}
	})

	t.Run("transport failure", func(t *testing.T) {
		fake := newTestDeviceService(t)
		c := newTestDeviceClient(t, fake)
		fake.server.Close()
		logger, buf := newTestMCPLogger(t)
		a := &adapter{client: c, logger: logger, defaultResultMode: ResultModeText}
		res := a.handle(context.Background(), testDefinitionByName(t, "status"), []byte(`{}`))
		if !res.IsError {
			t.Fatal("expected error result")
		}
		records := parseMCPLogEvents(t, logger, buf)
		ev, ok := findEvent(records, "mcp.upstream.error")
		if !ok {
			t.Fatalf("missing mcp.upstream.error: %+v", records)
		}
		if ev["level"] != "WARN" || ev["http_status"] != float64(0) || ev["code"] != client.ErrorTransport {
			t.Fatalf("upstream event = %+v", ev)
		}
	})
}

func TestMCPHTTPRejectedAndLegacySessionLifecycleLogged(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("status", statusResultHandler())
	server := newTestMCPServer(t, fake)
	logger, buf := newTestMCPLogger(t)
	const secret = "ultra-secret-bearer-token"
	const evilOrigin = "https://evil-origin.example"
	handler := NewHTTPHandler(server, HTTPConfig{
		Token:          secret,
		AllowedOrigins: []string{"https://allowed.example"},
		Logger:         logger,
	})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	// 401
	resp := rawTestMCPRequest(t, httpServer.URL, "wrong-"+secret, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	// 403
	resp = rawTestMCPRequest(t, httpServer.URL, secret, evilOrigin)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	// 400 invalid result mode
	resp = rawTestMCPRequestWith(t, httpServer.URL, secret, "", []string{"bogus"},
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	// 400 batch
	resp = rawTestMCPRequestWith(t, httpServer.URL, secret, "", nil, `[{"jsonrpc":"2.0","id":1,"method":"tools/list"}]`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	// 413 body too large
	oversized := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"pad":"` + strings.Repeat("a", maxRequestBodyBytes+16) + `"}}`
	rec := rawTestMCPHandlerResponse(t, handler, secret, "", nil, oversized)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d, want 413", rec.Code)
	}
	// Legacy session create + DELETE 204
	transport := &redactedHTTPTransport{token: secret, version: legacyProtocolVersion20251125}
	session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
	if err != nil {
		t.Fatalf("legacy connect: %v", err)
	}
	sid := session.ID()
	if err := session.Close(); err != nil {
		t.Fatalf("legacy close: %v", err)
	}

	records := parseMCPLogEvents(t, logger, buf)
	rawLogs := buf.String()
	for _, forbidden := range []string{secret, evilOrigin, sid, "aaaaaaaaaa"} {
		if forbidden != "" && strings.Contains(rawLogs, forbidden) {
			t.Fatalf("logs leaked forbidden value %q", forbidden)
		}
	}

	wantRejectReasons := map[string]int{
		"auth_failed":         http.StatusUnauthorized,
		"origin_denied":       http.StatusForbidden,
		"invalid_result_mode": http.StatusBadRequest,
		"batch_not_supported": http.StatusBadRequest,
		"body_too_large":      http.StatusRequestEntityTooLarge,
	}
	foundReasons := map[string]int{}
	for _, ev := range records {
		if ev["event"] == "mcp.http.rejected" {
			if ev["level"] != "WARN" || ev["route"] != "/mcp" {
				t.Fatalf("bad rejected event: %+v", ev)
			}
			if reason, ok := ev["reason"].(string); ok {
				if st, ok := ev["http_status"].(float64); ok {
					foundReasons[reason] = int(st)
				}
			}
		}
	}
	for reason, wantStatus := range wantRejectReasons {
		if foundReasons[reason] != wantStatus {
			t.Fatalf("rejected reason %q status = %d, want %d (all=%v)", reason, foundReasons[reason], wantStatus, foundReasons)
		}
	}
	created, ok := findEvent(records, "mcp.session.created")
	if !ok || created["state"] != "created" || created["level"] != "INFO" {
		t.Fatalf("mcp.session.created = %+v (ok=%v)", created, ok)
	}
	closed, ok := findEvent(records, "mcp.session.closed")
	if !ok || closed["reason"] != "client_delete" || closed["protocol_version"] != legacyProtocolVersion20251125 || closed["level"] != "INFO" {
		t.Fatalf("mcp.session.closed = %+v (ok=%v)", closed, ok)
	}
}
