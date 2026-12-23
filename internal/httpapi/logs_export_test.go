package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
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

func newLoggedTestServer(t *testing.T, logDir string) (*Server, *eventlog.Logger, *lockedLogBuffer) {
	t.Helper()
	buf := &lockedLogBuffer{}
	logger := eventlog.New(buf, "inst-http-test")
	srv := New(Config{
		Host:              "127.0.0.1",
		AgentToken:        "agent-secret",
		ControlToken:      "control-secret",
		AgentName:         "agent",
		ServiceInstanceID: "inst-http-test",
		ReleaseVersion:    protocol.ReleaseVersion,
		LogDir:            logDir,
		SourceCommit:      "deadbeef",
	}, nil, logger)
	return srv, logger, buf
}

func readZIP(t *testing.T, data []byte) (map[string][]byte, []string) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	entries := make(map[string][]byte, len(zr.File))
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		entries[f.Name] = b
		names = append(names, f.Name)
	}
	return entries, names
}

func TestHTTPRequestLoggingAndTraceHeader(t *testing.T) {
	srv, logger, buf := newLoggedTestServer(t, "")

	// 405 method not allowed
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/status = %d, want 405", rec.Code)
	}

	// 401 unauthorized with valid X-Mobile-Use-Request
	req = httptest.NewRequest(http.MethodPost, "/api/status", strings.NewReader(`{}`))
	req.Header.Set(RequestHeader, "Rvalid_trace-1")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth = %d, want 401", rec.Code)
	}

	// 409 contract mismatch with INVALID X-Mobile-Use-Request (must NOT reject due to trace header)
	req = httptest.NewRequest(http.MethodPost, "/api/status", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, "wrong")
	req.Header.Set(RequestHeader, "bad header with spaces!")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("contract mismatch = %d, want 409", rec.Code)
	}

	// 422 JSON decode error
	req = httptest.NewRequest(http.MethodPost, "/api/status", strings.NewReader(`{"unknown":1}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(RequestHeader, "Rdecode123456")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("decode error = %d, want 422", rec.Code)
	}

	// /v1/control/sync non-200 logs http.control.rejected
	req = httptest.NewRequest(http.MethodPost, "/v1/control/sync", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sync unauth = %d, want 401", rec.Code)
	}

	// /v1/control/stop always logs http.request
	req = httptest.NewRequest(http.MethodPost, "/v1/control/stop", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("stop unauth = %d, want 401", rec.Code)
	}

	// /v1/control/sync 200 must remain SILENT (use a real engine so sync succeeds)
	srv.engine = newControlSyncTestEngine(t)
	syncBody := `{"contract_version":"` + protocol.ContractVersion + `","app_instance_id":"11111111-1111-4111-8111-111111111111","app_version":"1.0","selected_mode":"virtual","mode_generation":"22222222-2222-4222-8222-222222222222","mode_ready":true,"stop_ready":true,"notifications_enabled":true,"background_running":true}`
	req = httptest.NewRequest(http.MethodPost, "/v1/control/sync", strings.NewReader(syncBody))
	req.Header.Set("Authorization", "Bearer control-secret")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync ok = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	logger.Close()
	if logger.RejectedKeys() != 0 {
		t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
	}
	events, err := eventlog.ParseLines(buf.String())
	if err != nil {
		t.Fatalf("parse JSONL: %v\n%s", err, buf.String())
	}
	var saw405, saw401Valid, saw409Replaced, saw422, sawSyncRej, sawStopReq bool
	for _, ev := range events {
		name := ev["event"]
		route := ev["route"]
		status, _ := ev["http_status"].(float64)
		if name == "http.request" && route == "/v1/control/sync" {
			t.Fatalf("steady /v1/control/sync 200 must not emit http.request: %v", ev)
		}
		if name == "http.request" && route == "/api/status" && status == 405 {
			saw405 = true
		}
		if name == "http.request" && route == "/api/status" && status == 401 && ev["request_id"] == "Rvalid_trace-1" {
			saw401Valid = true
		}
		if name == "http.request" && route == "/api/status" && status == 409 && ev["code"] == protocol.CodeContractMismatch {
			rid, _ := ev["request_id"].(string)
			if eventlog.IsValidRequestID(rid) && rid != "bad header with spaces!" {
				saw409Replaced = true
			}
		}
		if name == "http.request" && route == "/api/status" && status == 422 && ev["request_id"] == "Rdecode123456" {
			saw422 = true
		}
		if name == "http.control.rejected" && route == "/v1/control/sync" && status == 401 {
			sawSyncRej = true
		}
		if name == "http.request" && route == "/v1/control/stop" && status == 401 {
			sawStopReq = true
		}
	}
	if !saw405 || !saw401Valid || !saw409Replaced || !saw422 || !sawSyncRej || !sawStopReq {
		t.Fatalf("missing expected events (405=%v 401=%v 409=%v 422=%v syncRej=%v stop=%v):\n%s",
			saw405, saw401Valid, saw409Replaced, saw422, sawSyncRej, sawStopReq, buf.String())
	}
}

type noopStore struct{}

func (noopStore) Load() (*engine.Ledger, error) { return nil, nil }
func (noopStore) Save(context.Context, *engine.Ledger) (int64, error) {
	return 1, nil
}

func newControlSyncTestEngine(t *testing.T) *engine.Engine {
	t.Helper()
	return engine.New(engine.DefaultConfig("inst-http-test", "agent"), nil, nil, noopStore{}, nil, nil)
}

func TestDeliveryRejectedLoggedOnlyAtHTTP503(t *testing.T) {
	srv, logger, buf := newLoggedTestServer(t, "")
	// Fill both delivery slots.
	r1, ok := srv.delivery.acquire(deliveryReserveTree)
	if !ok {
		t.Fatal("slot 1 failed")
	}
	defer r1()
	r2, ok := srv.delivery.acquire(deliveryReserveTree)
	if !ok {
		t.Fatal("slot 2 failed")
	}
	defer r2()

	// Polling tryReserve directly must NOT emit http.delivery.rejected.
	if rel, _ := srv.delivery.tryReserve(deliveryReserveTree); rel != nil {
		t.Fatal("expected tryReserve to fail when full")
	}

	// Real HTTP call that returns 503 delivery_unavailable MUST emit http.delivery.rejected.
	req := httptest.NewRequest(http.MethodPost, "/api/start", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(RequestHeader, "Rbusy503")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (%s)", rec.Code, rec.Body.String())
	}

	logger.Close()
	if logger.RejectedKeys() != 0 {
		t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
	}
	events, err := eventlog.ParseLines(buf.String())
	if err != nil {
		t.Fatalf("parse JSONL: %v", err)
	}
	count := 0
	for _, ev := range events {
		if ev["event"] == "http.delivery.rejected" {
			count++
			if ev["request_id"] != "Rbusy503" || ev["tool"] != "start" ||
				ev["active"] != float64(2) || ev["limit"] != float64(deliveryMaxBytes) {
				t.Fatalf("unexpected http.delivery.rejected fields: %v", ev)
			}
		}
	}
	if count != 1 {
		t.Fatalf("http.delivery.rejected count = %d, want exactly 1:\n%s", count, buf.String())
	}
}

func TestLogsExportContractAndErrors(t *testing.T) {
	// Case 1: unconfigured LogDir -> 409 logs_unavailable
	srv, logger, buf := newLoggedTestServer(t, "")
	req := httptest.NewRequest(http.MethodPost, "/maintenance/logs/export", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(LogsVersionHeader, LogsExportVersion)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeLogsUnavailable) {
		t.Fatalf("unconfigured = %d %s, want 409 logs_unavailable", rec.Code, rec.Body.String())
	}

	// Case 2: wrong logs version header -> 409 logs_version_mismatch
	logDir := t.TempDir()
	srv.cfg.LogDir = logDir
	req = httptest.NewRequest(http.MethodPost, "/maintenance/logs/export", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(LogsVersionHeader, "99")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeLogsVersionMismatch) {
		t.Fatalf("version mismatch = %d %s, want 409 logs_version_mismatch", rec.Code, rec.Body.String())
	}

	// Case 3: strict empty object decoding
	for _, body := range []string{"", "null", "[]", `{"extra":1}`, `{} {}`, strings.Repeat(" ", 1025)} {
		req = httptest.NewRequest(http.MethodPost, "/maintenance/logs/export", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer agent-secret")
		req.Header.Set(ContractHeader, protocol.ContractVersion)
		req.Header.Set(LogsVersionHeader, LogsExportVersion)
		rec = httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("body %q = %d %s, want 422", body, rec.Code, rec.Body.String())
		}
	}

	// Case 4: single-slot busy -> 409 logs_export_busy
	srv.logsExporting.Store(true)
	req = httptest.NewRequest(http.MethodPost, "/maintenance/logs/export", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(LogsVersionHeader, LogsExportVersion)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	srv.logsExporting.Store(false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeLogsExportBusy) {
		t.Fatalf("busy = %d %s, want 409 logs_export_busy", rec.Code, rec.Body.String())
	}

	// Case 5: empty log directory -> 200 valid ZIP with manifest.json only
	req = httptest.NewRequest(http.MethodPost, "/maintenance/logs/export", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(LogsVersionHeader, LogsExportVersion)
	req.Header.Set(RequestHeader, "RexpEmpty1")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty dir = %d %s, want 200", rec.Code, rec.Body.String())
	}
	entries, names := readZIP(t, rec.Body.Bytes())
	if len(names) != 1 || names[0] != "manifest.json" {
		t.Fatalf("empty dir zip names = %v, want [manifest.json]", names)
	}
	var manifest eventlog.ExportManifest
	if err := jsonv2.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if manifest.LogsExportVersion != 1 || manifest.Source != "service_http" ||
		!manifest.LiveSnapshot || manifest.ServiceInstanceID != "inst-http-test" ||
		manifest.SourceCommit != "deadbeef" || manifest.ContractVersion != protocol.ContractVersion ||
		manifest.ServiceDropped == nil || len(manifest.Members) != 0 || len(manifest.Skipped) != 0 {
		t.Fatalf("unexpected empty manifest: %+v", manifest)
	}

	// Case 6: populated log dir + real Keep-Alive reuse
	payload := []byte(`{"schema_version":1,"event":"service.start"}` + "\n")
	if err := os.WriteFile(filepath.Join(logDir, "service.log"), payload, 0o600); err != nil {
		t.Fatalf("write fixture log: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 1}}
	defer client.CloseIdleConnections()

	hreq, _ := http.NewRequest(http.MethodPost, ts.URL+"/maintenance/logs/export", strings.NewReader(`{}`))
	hreq.Header.Set("Authorization", "Bearer agent-secret")
	hreq.Header.Set(ContractHeader, protocol.ContractVersion)
	hreq.Header.Set(LogsVersionHeader, LogsExportVersion)
	resp, err := client.Do(hreq)
	if err != nil {
		t.Fatalf("export request: %v", err)
	}
	zipBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("export status=%d content-type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	entries, names = readZIP(t, zipBytes)
	if len(names) != 2 || names[0] != "logs/service.log" || names[1] != "manifest.json" {
		t.Fatalf("populated zip names = %v", names)
	}
	sum := sha256.Sum256(payload)
	if err := jsonv2.Unmarshal(entries["manifest.json"], &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if len(manifest.Members) != 1 || manifest.Members[0].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("manifest mismatch: %+v", manifest.Members)
	}

	// Follow-up request over Keep-Alive connection must succeed (deadline reset worked).
	healthResp, err := client.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("keep-alive follow-up /health failed: %v", err)
	}
	_ = healthResp.Body.Close()
	if healthResp.StatusCode != http.StatusOK {
		t.Fatalf("follow-up /health = %d, want 200", healthResp.StatusCode)
	}

	// Case 7: Shutdown cancels shutdownCtx and rejects new export cleanly before writing headers.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	req = httptest.NewRequest(http.MethodPost, "/maintenance/logs/export", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer agent-secret")
	req.Header.Set(ContractHeader, protocol.ContractVersion)
	req.Header.Set(LogsVersionHeader, LogsExportVersion)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("post-shutdown export = %d, want 503", rec.Code)
	}

	logger.Close()
	if logger.RejectedKeys() != 0 {
		t.Fatalf("RejectedKeys = %d, want 0", logger.RejectedKeys())
	}
	events, err := eventlog.ParseLines(buf.String())
	if err != nil {
		t.Fatalf("parse JSONL: %v", err)
	}
	var sawExport bool
	for _, ev := range events {
		if ev["event"] == "http.logs.export" && ev["request_id"] == "RexpEmpty1" && ev["http_status"] == float64(200) {
			sawExport = true
		}
		if ev["event"] == "http.request" && ev["route"] == "/maintenance/logs/export" {
			t.Fatalf("logs export must not duplicate http.request: %v", ev)
		}
	}
	if !sawExport {
		t.Fatalf("missing http.logs.export event:\n%s", buf.String())
	}
}
