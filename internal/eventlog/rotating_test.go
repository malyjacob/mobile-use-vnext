package eventlog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestValidateLogFilePath(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "service.log")
	if err := ValidateLogFilePath(valid); err != nil {
		t.Fatalf("expected valid path %q: %v", valid, err)
	}

	sep := string(filepath.Separator)
	invalids := []string{
		"",
		"relative/service.log",
		dir + sep + "a" + sep + ".." + sep + "service.log",
		valid + "\x00bad",
		dir + sep,
	}
	for _, p := range invalids {
		if err := ValidateLogFilePath(p); err == nil {
			t.Fatalf("ValidateLogFilePath(%q) unexpectedly succeeded", p)
		}
	}
}

// Close has a production latency bound. Rotation assertions require the sink
// to have finished, even when slow filesystem operations outlive that bound.
func closeRotatingTestLogger(t *testing.T, logger *Logger) {
	t.Helper()
	logger.Close()
	select {
	case <-logger.done:
	case <-time.After(5 * time.Second):
		t.Fatal("rotating log writer did not finish")
	}
}

func TestRotatingFileRotationAndLimits(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "logs", "service.log")
	rf, err := NewRotatingFile(logPath, 64, 2)
	if err != nil {
		t.Fatalf("NewRotatingFile: %v", err)
	}
	logger := NewWithOptions(Options{
		Out:        rf,
		CloseSink:  rf.Close,
		Component:  ComponentService,
		InstanceID: "rot-test",
	})
	for i := 0; i < 20; i++ {
		logger.Event(Info, "rot.tick", Int("count", i))
	}
	closeRotatingTestLogger(t, logger)

	if logger.WriteErrors() != 0 || rf.WriteErrors() != 0 {
		t.Fatalf("unexpected write errors: logger=%d rf=%d", logger.WriteErrors(), rf.WriteErrors())
	}
	for _, name := range []string{"service.log", "service.log.1", "service.log.2"} {
		info, err := os.Stat(filepath.Join(dir, "logs", name))
		if err != nil {
			t.Fatalf("expected rotated file %s: %v", name, err)
		}
		if info.Size() == 0 {
			t.Fatalf("rotated file %s is empty", name)
		}
	}
	if _, err := os.Stat(logPath + ".3"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected .3 backup file: err=%v", err)
	}
	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(filepath.Dir(logPath))
		if err != nil || dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("unexpected dir perm: err=%v perm=%o", err, dirInfo.Mode().Perm())
		}
		fileInfo, err := os.Stat(logPath)
		if err != nil || fileInfo.Mode().Perm() != 0o600 {
			t.Fatalf("unexpected file perm: err=%v perm=%o", err, fileInfo.Mode().Perm())
		}
	}
}

func TestRotatingFileFailureBackoffAndRecovery(t *testing.T) {
	dir := t.TempDir()
	// Put a regular file where the parent directory should be so MkdirAll fails.
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(blocker, "service.log")
	rf, err := NewRotatingFile(logPath, 1024, 1)
	if err != nil {
		t.Fatal(err)
	}
	cur := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	rf.now = func() time.Time { return cur }

	_, _ = rf.Write([]byte("line1\n"))
	if rf.WriteErrors() != 1 {
		t.Fatalf("WriteErrors after first failure = %d, want 1", rf.WriteErrors())
	}

	// Remove blocker, but within 5s backoff it must still skip and increment WriteErrors.
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	cur = cur.Add(2 * time.Second)
	_, _ = rf.Write([]byte("line2\n"))
	if rf.WriteErrors() != 2 {
		t.Fatalf("WriteErrors during backoff = %d, want 2", rf.WriteErrors())
	}
	if _, err := os.Stat(logPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file should not be opened during backoff window")
	}

	// Past 5s backoff, write must recover and succeed.
	cur = cur.Add(4 * time.Second)
	_, _ = rf.Write([]byte("line3\n"))
	_ = rf.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("expected recovered log file: %v", err)
	}
	if string(data) != "line3\n" {
		t.Fatalf("recovered content = %q, want %q", string(data), "line3\n")
	}
	if rf.WriteErrors() != 2 {
		t.Fatalf("WriteErrors after recovery = %d, want 2", rf.WriteErrors())
	}
}

func TestRotatingFileLoggerDoesNotDoubleCountWriteErrors(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rf, err := NewRotatingFile(filepath.Join(blocker, "service.log"), 1024, 1)
	if err != nil {
		t.Fatal(err)
	}
	logger := NewWithOptions(Options{Out: rf, CloseSink: rf.Close})
	logger.Event(Info, "engine.fail1")
	logger.Event(Info, "engine.fail2")
	closeRotatingTestLogger(t, logger)

	if rf.WriteErrors() != 2 || logger.WriteErrors() != 2 {
		t.Fatalf("double counted write errors: rf=%d logger=%d", rf.WriteErrors(), logger.WriteErrors())
	}
}

func TestExportZIPWhitelistAndEmptyDir(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	err := ExportZIP(context.Background(), &buf, dir, ExportManifestMeta{
		ExportedAt:        time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Source:            "service_http",
		ReleaseVersion:    "0.87.0",
		ContractVersion:   "62",
		LiveSnapshot:      true,
		ServiceInstanceID: "inst-1",
		SourceCommit:      "deadbeef",
		ServiceDropped:    0,
	})
	if err != nil {
		t.Fatalf("ExportZIP empty dir: %v", err)
	}

	manifest, entries := readZIPAndManifest(t, buf.Bytes())
	if len(entries) != 1 || entries[0].Name != "manifest.json" {
		t.Fatalf("expected only manifest.json, got %d entries", len(entries))
	}
	if manifest.LogsExportVersion != 1 || manifest.Source != "service_http" ||
		manifest.ReleaseVersion != "0.87.0" || manifest.ContractVersion != "62" ||
		!manifest.LiveSnapshot || manifest.ServiceInstanceID != "inst-1" ||
		manifest.SourceCommit != "deadbeef" || manifest.ServiceDropped == nil || *manifest.ServiceDropped != 0 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	if len(manifest.Members) != 0 || len(manifest.Skipped) != 0 {
		t.Fatalf("expected empty members and skipped: %+v", manifest)
	}
}

func TestExportZIPFiltersUnknownAndNonRegularAndSymlink(t *testing.T) {
	dir := t.TempDir()
	svcData := []byte(`{"schema_version":1,"event":"a"}` + "\n")
	if err := os.WriteFile(filepath.Join(dir, "service.log"), svcData, 0o600); err != nil {
		t.Fatal(err)
	}
	// Non-whitelisted files must never appear.
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"token":"secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Non-regular entry at a whitelisted name -> skipped "not_regular".
	if err := os.Mkdir(filepath.Join(dir, "mcp.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Symlink entry at a whitelisted name (if platform allows creating symlinks).
	wantSymlinkSkip := false
	target := filepath.Join(dir, "outside.log")
	if err := os.WriteFile(target, []byte("secret"), 0o600); err == nil {
		if err := os.Symlink(target, filepath.Join(dir, "mcp.log.1")); err == nil {
			wantSymlinkSkip = true
		}
	}

	var buf bytes.Buffer
	err := ExportZIP(context.Background(), &buf, dir, ExportManifestMeta{
		Source:            "service_http",
		ReleaseVersion:    "0.87.0",
		ContractVersion:   "62",
		LiveSnapshot:      true,
		ServiceInstanceID: "inst-2",
		SourceCommit:      "cafebabe",
		ServiceDropped:    3,
	})
	if err != nil {
		t.Fatalf("ExportZIP: %v", err)
	}

	manifest, entries := readZIPAndManifest(t, buf.Bytes())
	if entries[len(entries)-1].Name != "manifest.json" {
		t.Fatalf("manifest.json must be the final ZIP entry, got %q", entries[len(entries)-1].Name)
	}
	verifyManifestMembersMatchZIP(t, manifest, entries)
	if len(manifest.Members) != 1 || manifest.Members[0].Name != "logs/service.log" {
		t.Fatalf("unexpected members: %+v", manifest.Members)
	}
	if *manifest.ServiceDropped != 3 {
		t.Fatalf("service_dropped = %d, want 3", *manifest.ServiceDropped)
	}
	skipMap := make(map[string]string)
	for _, s := range manifest.Skipped {
		skipMap[s.Name] = s.Reason
	}
	if skipMap["mcp.log"] != "not_regular" {
		t.Fatalf("expected mcp.log skipped not_regular, got %+v", skipMap)
	}
	if wantSymlinkSkip && skipMap["mcp.log.1"] != "symlink" {
		t.Fatalf("expected mcp.log.1 skipped symlink, got %+v", skipMap)
	}
}

func TestExportZIPTruncatesOversizedFile(t *testing.T) {
	dir := t.TempDir()
	oversized := bytes.Repeat([]byte("a"), int(MCPMaxFileBytes+ExportFileGraceBytes+1024))
	if err := os.WriteFile(filepath.Join(dir, "mcp.log"), oversized, 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := ExportZIP(context.Background(), &buf, dir, ExportManifestMeta{
		Source:          "service_http",
		ReleaseVersion:  "0.87.0",
		ContractVersion: "62",
		LiveSnapshot:    true,
	}); err != nil {
		t.Fatalf("ExportZIP: %v", err)
	}

	manifest, entries := readZIPAndManifest(t, buf.Bytes())
	verifyManifestMembersMatchZIP(t, manifest, entries)
	if len(manifest.Members) != 1 {
		t.Fatalf("expected 1 member, got %d", len(manifest.Members))
	}
	m := manifest.Members[0]
	wantCap := MCPMaxFileBytes + ExportFileGraceBytes
	if m.Size != wantCap || !m.Truncated {
		t.Fatalf("member = %+v, want size=%d truncated=true", m, wantCap)
	}
}

func TestExportZIPConcurrentAppendMatchesManifestHash(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "service.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// Seed initial content so export reads immediately.
	if _, err := f.Write(bytes.Repeat([]byte(`{"schema_version":1,"event":"seed"}`+"\n"), 500)); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		line := []byte(`{"schema_version":1,"event":"append"}` + "\n")
		for i := 0; i < 200; i++ {
			_, _ = f.Write(line)
			time.Sleep(100 * time.Microsecond)
		}
	}()

	var buf bytes.Buffer
	err = ExportZIP(context.Background(), &buf, dir, ExportManifestMeta{
		Source:            "service_http",
		ReleaseVersion:    "0.87.0",
		ContractVersion:   "62",
		LiveSnapshot:      true,
		ServiceInstanceID: "live-1",
	})
	<-done
	_ = f.Close()
	if err != nil {
		t.Fatalf("ExportZIP during concurrent append: %v", err)
	}

	manifest, entries := readZIPAndManifest(t, buf.Bytes())
	verifyManifestMembersMatchZIP(t, manifest, entries)
	if len(manifest.Members) != 1 || manifest.Members[0].Name != "logs/service.log" {
		t.Fatalf("unexpected members: %+v", manifest.Members)
	}
}

func TestCopyExportEntryMidReadAndProbeFailure(t *testing.T) {
	t.Run("mid_read_failure", func(t *testing.T) {
		var dst bytes.Buffer
		src := &failingAfterReader{data: []byte("hello world"), err: errors.New("boom")}
		member, readFailed, err := copyExportEntry(context.Background(), &dst, src, "logs/service.log", 1024, make([]byte, 32<<10))
		if err != nil {
			t.Fatalf("unexpected hard error: %v", err)
		}
		if !readFailed || !member.Truncated {
			t.Fatalf("expected readFailed=true truncated=true, got readFailed=%v member=%+v", readFailed, member)
		}
		sum := sha256.Sum256([]byte("hello world"))
		if member.Size != int64(len("hello world")) || member.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("member mismatch: %+v", member)
		}
	})

	t.Run("probe_byte_failure", func(t *testing.T) {
		var dst bytes.Buffer
		src := &failingAfterReader{data: []byte("exact"), err: errors.New("probe boom")}
		member, readFailed, err := copyExportEntry(context.Background(), &dst, src, "logs/service.log", 5, make([]byte, 32<<10))
		if err != nil {
			t.Fatalf("unexpected hard error: %v", err)
		}
		if !readFailed || !member.Truncated || member.Size != 5 {
			t.Fatalf("expected probe read_failed, got readFailed=%v member=%+v", readFailed, member)
		}
	})
}

type failingAfterReader struct {
	data []byte
	pos  int
	err  error
}

func (r *failingAfterReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, r.err
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func readZIPAndManifest(t *testing.T, raw []byte) (ExportManifest, []*zip.File) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	if len(zr.File) == 0 {
		t.Fatal("ZIP archive is empty")
	}
	var manifest ExportManifest
	var found bool
	for _, zf := range zr.File {
		if zf.Name != "manifest.json" {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			t.Fatalf("open manifest.json: %v", err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read manifest.json: %v", err)
		}
		if err := jsonv2.Unmarshal(data, &manifest); err != nil {
			t.Fatalf("unmarshal manifest.json: %v\n%s", err, string(data))
		}
		found = true
	}
	if !found {
		t.Fatal("manifest.json missing from ZIP")
	}
	return manifest, zr.File
}

func verifyManifestMembersMatchZIP(t *testing.T, manifest ExportManifest, entries []*zip.File) {
	t.Helper()
	zipByName := make(map[string]*zip.File, len(entries))
	for _, zf := range entries {
		if zf.Name == "manifest.json" {
			continue
		}
		zipByName[zf.Name] = zf
	}
	if len(zipByName) != len(manifest.Members) {
		t.Fatalf("ZIP entry count (%d) != manifest.members count (%d)", len(zipByName), len(manifest.Members))
	}
	for _, m := range manifest.Members {
		zf, ok := zipByName[m.Name]
		if !ok {
			t.Fatalf("manifest member %q missing from ZIP", m.Name)
		}
		rc, err := zf.Open()
		if err != nil {
			t.Fatalf("open %q: %v", m.Name, err)
		}
		h := sha256.New()
		n, err := io.Copy(h, rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %q: %v", m.Name, err)
		}
		if n != m.Size {
			t.Fatalf("member %q size mismatch: zip=%d manifest=%d", m.Name, n, m.Size)
		}
		gotSHA := hex.EncodeToString(h.Sum(nil))
		if gotSHA != m.SHA256 {
			t.Fatalf("member %q sha256 mismatch: zip=%s manifest=%s", m.Name, gotSHA, m.SHA256)
		}
		if !strings.HasPrefix(m.Name, "logs/") {
			t.Fatalf("unexpected member path %q", m.Name)
		}
	}
}
