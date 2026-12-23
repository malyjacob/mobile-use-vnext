package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testHealth() healthResponse {
	return healthResponse{
		Status:            "ok",
		ContractVersion:   "62",
		ServiceInstanceID: "inst-1234",
		ReleaseVersion:    "0.87.0",
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func buildTestZIP(t *testing.T, entries []struct {
	name string
	data []byte
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatalf("create %s: %v", e.name, err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatalf("write %s: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func mustMarshalManifest(t *testing.T, m exportManifest) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return b
}

func newMockServer(t *testing.T, h healthResponse, expectedToken string, zipBytes []byte, statusCode int, errBody string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			b, _ := json.Marshal(h)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(b)
		case "/maintenance/logs/export":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+expectedToken {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"code":"unauthorized"}`))
				return
			}
			if r.Header.Get("X-Mobile-Use-Contract") != h.ContractVersion {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"code":"contract_mismatch"}`))
				return
			}
			if r.Header.Get("X-Mobile-Use-Logs-Version") != "1" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"code":"logs_version_mismatch"}`))
				return
			}
			if r.Header.Get("Content-Type") != "application/json" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if statusCode != http.StatusOK {
				w.WriteHeader(statusCode)
				_, _ = w.Write([]byte(errBody))
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestExportLogsHappyPathEmptyMembers(t *testing.T) {
	h := testHealth()
	live := true
	dropped := int64(0)
	manifestBytes := mustMarshalManifest(t, exportManifest{
		LogsExportVersion: 1,
		ExportedAt:        "2026-12-23T12:00:00Z",
		Source:            "service_http",
		ReleaseVersion:    h.ReleaseVersion,
		ContractVersion:   h.ContractVersion,
		LiveSnapshot:      &live,
		ServiceInstanceID: h.ServiceInstanceID,
		SourceCommit:      "abcdef1",
		ServiceDropped:    &dropped,
		Members:           []manifestMember{},
		Skipped:           []manifestSkip{},
	})
	zipData := buildTestZIP(t, []struct {
		name string
		data []byte
	}{
		{name: "manifest.json", data: manifestBytes},
	})
	srv := newMockServer(t, h, "secret-token-xyz", zipData, http.StatusOK, "")
	defer srv.Close()

	repo := t.TempDir()
	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "logs.zip")

	stdin := bytes.NewBufferString(`{"BaseURL":"` + srv.URL + `","Token":"secret-token-xyz","Output":"` + filepath.ToSlash(outPath) + `","Repository":"` + filepath.ToSlash(repo) + `"}`)
	var stdout bytes.Buffer
	if err := runCLI(stdin, &stdout); err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if strings.Contains(stdout.String(), "secret-token-xyz") {
		t.Fatalf("stdout leaked token: %s", stdout.String())
	}
	var sum exportSummary
	if err := json.Unmarshal(stdout.Bytes(), &sum); err != nil {
		t.Fatalf("decode summary: %v (%s)", err, stdout.String())
	}
	if sum.State != "validated" || sum.ServiceInstanceID != h.ServiceInstanceID || sum.MemberCount != 0 || sum.SkippedCount != 0 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected output zip at %s: %v", outPath, err)
	}
	if _, err := os.Stat(outPath + ".partial"); !os.IsNotExist(err) {
		t.Fatalf("expected partial to be renamed away")
	}
}

func TestExportLogsHappyPathMultiFile(t *testing.T) {
	h := testHealth()
	svcData := []byte(`{"schema_version":1,"seq":1,"event":"service.start"}` + "\n")
	mcpData := []byte(`{"schema_version":1,"seq":1,"event":"mcp.start"}` + "\n")
	live := true
	dropped := int64(3)
	manifestBytes := mustMarshalManifest(t, exportManifest{
		LogsExportVersion: 1,
		ExportedAt:        "2026-12-23T12:00:00Z",
		Source:            "service_http",
		ReleaseVersion:    h.ReleaseVersion,
		ContractVersion:   h.ContractVersion,
		LiveSnapshot:      &live,
		ServiceInstanceID: h.ServiceInstanceID,
		SourceCommit:      "abcdef1",
		ServiceDropped:    &dropped,
		Members: []manifestMember{
			{Name: "logs/service.log", Size: int64(len(svcData)), SHA256: sha256Hex(svcData), Truncated: false},
			{Name: "logs/mcp.log", Size: int64(len(mcpData)), SHA256: sha256Hex(mcpData), Truncated: true},
		},
		Skipped: []manifestSkip{
			{Name: "service.log.1", Reason: "symlink"},
		},
	})
	zipData := buildTestZIP(t, []struct {
		name string
		data []byte
	}{
		{name: "logs/service.log", data: svcData},
		{name: "logs/mcp.log", data: mcpData},
		{name: "manifest.json", data: manifestBytes},
	})
	srv := newMockServer(t, h, "tok-multi", zipData, http.StatusOK, "")
	defer srv.Close()

	repo := t.TempDir()
	outPath := filepath.Join(t.TempDir(), "multi.zip")
	summary, err := exportLogs(config{
		BaseURL:    srv.URL,
		Token:      "tok-multi",
		Output:     outPath,
		Repository: repo,
	})
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
	if summary.MemberCount != 2 || summary.SkippedCount != 1 || summary.ServiceDropped == nil || *summary.ServiceDropped != 3 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected final zip: %v", err)
	}
}

func TestCheckOutputRejectsInsideRepository(t *testing.T) {
	repo := t.TempDir()
	inside := filepath.Join(repo, "logs.zip")
	if err := checkOutput(inside, repo); err == nil {
		t.Fatal("expected error for output inside repository")
	}
	nested := filepath.Join(repo, "sub", "logs.zip")
	if err := os.MkdirAll(filepath.Dir(nested), 0700); err != nil {
		t.Fatal(err)
	}
	if err := checkOutput(nested, repo); err == nil {
		t.Fatal("expected error for nested output inside repository")
	}
	outside := filepath.Join(t.TempDir(), "logs.txt")
	if err := checkOutput(outside, repo); err == nil {
		t.Fatal("expected error for non-.zip output path")
	}
	valid := filepath.Join(t.TempDir(), "logs.zip")
	if err := checkOutput(valid, repo); err != nil {
		t.Fatalf("expected valid path outside repo, got: %v", err)
	}
}

func TestExportLogsRejectsNon200WithoutLeakingToken(t *testing.T) {
	h := testHealth()
	secret := "super-secret-bearer-token"
	srv := newMockServer(t, h, secret, nil, http.StatusConflict, `{"code":"logs_export_busy","detail":"`+secret+`"}`)
	defer srv.Close()

	outPath := filepath.Join(t.TempDir(), "busy.zip")
	_, err := exportLogs(config{
		BaseURL:    srv.URL,
		Token:      secret,
		Output:     outPath,
		Repository: t.TempDir(),
	})
	if err == nil {
		t.Fatal("expected error for HTTP 409")
	}
	if !strings.Contains(err.Error(), "409") || !strings.Contains(err.Error(), "logs_export_busy") {
		t.Fatalf("unexpected error message: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked token: %v", err)
	}
	if _, statErr := os.Stat(outPath + ".partial"); !os.IsNotExist(statErr) {
		t.Fatal("should not create partial on non-200 response")
	}
}

func TestExportLogsValidationRejectionsRetainPartial(t *testing.T) {
	h := testHealth()
	svcData := []byte("hello log\n")
	baseManifest := func() exportManifest {
		return exportManifest{
			LogsExportVersion: 1,
			ExportedAt:        "2026-12-23T12:00:00Z",
			Source:            "service_http",
			ReleaseVersion:    h.ReleaseVersion,
			ContractVersion:   h.ContractVersion,
			ServiceInstanceID: h.ServiceInstanceID,
			Members: []manifestMember{
				{Name: "logs/service.log", Size: int64(len(svcData)), SHA256: sha256Hex(svcData)},
			},
			Skipped: []manifestSkip{},
		}
	}

	cases := []struct {
		name    string
		build   func(t *testing.T) []byte
		wantErr string
	}{
		{
			name: "zip_slip",
			build: func(t *testing.T) []byte {
				m := baseManifest()
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "../evil.log", data: svcData},
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "unsafe entry name",
		},
		{
			name: "unknown_entry",
			build: func(t *testing.T) []byte {
				m := baseManifest()
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "logs/service.log", data: svcData},
					{name: "logs/other.log", data: svcData},
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "unknown entry",
		},
		{
			name: "duplicate_entry",
			build: func(t *testing.T) []byte {
				m := baseManifest()
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "logs/service.log", data: svcData},
					{name: "logs/service.log", data: svcData},
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "duplicate entry",
		},
		{
			name: "sha256_mismatch",
			build: func(t *testing.T) []byte {
				m := baseManifest()
				m.Members[0].SHA256 = strings.Repeat("0", 64)
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "logs/service.log", data: svcData},
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "sha256 mismatch",
		},
		{
			name: "missing_member_in_zip",
			build: func(t *testing.T) []byte {
				m := baseManifest()
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "member count mismatch",
		},
		{
			name: "instance_mismatch",
			build: func(t *testing.T) []byte {
				m := baseManifest()
				m.ServiceInstanceID = "inst-other"
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "logs/service.log", data: svcData},
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "service instance mismatch",
		},
		{
			name: "contract_mismatch",
			build: func(t *testing.T) []byte {
				m := baseManifest()
				m.ContractVersion = "99"
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "logs/service.log", data: svcData},
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "contract version mismatch",
		},
		{
			name: "uncompressed_over_10mib",
			build: func(t *testing.T) []byte {
				big := bytes.Repeat([]byte("a"), maxTotalUncompressed+1)
				m := exportManifest{
					LogsExportVersion: 1,
					ExportedAt:        "2026-12-23T12:00:00Z",
					Source:            "service_http",
					ReleaseVersion:    h.ReleaseVersion,
					ContractVersion:   h.ContractVersion,
					ServiceInstanceID: h.ServiceInstanceID,
					Members: []manifestMember{
						{Name: "logs/service.log", Size: int64(len(big)), SHA256: sha256Hex(big)},
					},
					Skipped: []manifestSkip{},
				}
				return buildTestZIP(t, []struct {
					name string
					data []byte
				}{
					{name: "logs/service.log", data: big},
					{name: "manifest.json", data: mustMarshalManifest(t, m)},
				})
			},
			wantErr: "uncompressed size exceeded",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			zipData := tc.build(t)
			srv := newMockServer(t, h, "tok", zipData, http.StatusOK, "")
			defer srv.Close()

			outPath := filepath.Join(t.TempDir(), tc.name+".zip")
			_, err := exportLogs(config{
				BaseURL:    srv.URL,
				Token:      "tok",
				Output:     outPath,
				Repository: t.TempDir(),
			})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantErr, err)
			}
			if !strings.Contains(err.Error(), "partial retained") {
				t.Fatalf("expected partial retained message, got: %v", err)
			}
			if _, statErr := os.Stat(outPath + ".partial"); statErr != nil {
				t.Fatalf("expected partial file retained at %s.partial: %v", outPath, statErr)
			}
			if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
				t.Fatalf("final output %s must not exist on failure", outPath)
			}
		})
	}
}
