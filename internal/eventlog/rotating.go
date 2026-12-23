package eventlog

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// ServiceMaxFileBytes is the single-file rotation threshold for service.log.
	ServiceMaxFileBytes int64 = 2 << 20
	// ServiceMaxBackups is the retained backup count (.1, .2) for service.log.
	ServiceMaxBackups = 2

	// MCPMaxFileBytes is the single-file rotation threshold for mcp.log.
	MCPMaxFileBytes int64 = 1 << 20
	// MCPMaxBackups is the retained backup count (.1) for mcp.log.
	MCPMaxBackups = 1

	// ExportFileGraceBytes allows slightly overgrown active log files to be read
	// cleanly during live export without unbounded copying.
	ExportFileGraceBytes int64 = 256 << 10
	// ExportTotalMaxBytes caps total uncompressed log bytes copied into one ZIP.
	ExportTotalMaxBytes int64 = 10 << 20

	// LogsExportVersion is the manifest.json schema version for log bundles.
	LogsExportVersion = 1

	// DefaultWriteRetryBackoff throttles reopen/write retries after an I/O failure.
	DefaultWriteRetryBackoff = 5 * time.Second

	exportCopyBufferBytes = 32 << 10
)

// ValidateLogFilePath ensures path is non-empty, contains no NUL byte, and is a
// clean absolute filesystem path.
func ValidateLogFilePath(path string) error {
	if path == "" {
		return errors.New("eventlog: log file path is empty")
	}
	if strings.ContainsRune(path, '\x00') {
		return errors.New("eventlog: log file path contains NUL byte")
	}
	if !filepath.IsAbs(path) {
		return errors.New("eventlog: log file path must be absolute")
	}
	if path != filepath.Clean(path) {
		return errors.New("eventlog: log file path must be clean")
	}
	return nil
}

// RotatingFile writes bounded rotating log files with 0700 directory and 0600
// file permissions. It is owned exclusively by a single writer goroutine; only
// WriteErrors and Path are safe for concurrent reads.
type RotatingFile struct {
	path         string
	maxBytes     int64
	maxBackups   int
	retryBackoff time.Duration
	now          func() time.Time

	file        *os.File
	curBytes    int64
	lastErrAt   time.Time
	writeErrors atomic.Int64
}

// NewRotatingFile validates parameters and returns a RotatingFile that opens
// its backing file lazily on first Write inside the writer goroutine.
func NewRotatingFile(path string, maxBytes int64, maxBackups int) (*RotatingFile, error) {
	if err := ValidateLogFilePath(path); err != nil {
		return nil, err
	}
	if maxBytes <= 0 {
		return nil, errors.New("eventlog: maxBytes must be positive")
	}
	if maxBackups < 0 {
		return nil, errors.New("eventlog: maxBackups must be non-negative")
	}
	return &RotatingFile{
		path:         path,
		maxBytes:     maxBytes,
		maxBackups:   maxBackups,
		retryBackoff: DefaultWriteRetryBackoff,
		now:          time.Now,
	}, nil
}

// Path returns the validated absolute path of the active log file.
func (r *RotatingFile) Path() string {
	if r == nil {
		return ""
	}
	return r.path
}

// WriteErrors returns the number of failed writes or backoff skips.
func (r *RotatingFile) WriteErrors() int64 {
	if r == nil {
		return 0
	}
	return r.writeErrors.Load()
}

// Write appends p to the active file, rotating .1/.2 backups in reverse order
// when the projected size exceeds maxBytes. I/O failures are absorbed into
// WriteErrors with a backoff window so callers never block or fail.
func (r *RotatingFile) Write(p []byte) (int, error) {
	if r == nil || len(p) == 0 {
		return len(p), nil
	}
	now := r.now()
	if !r.lastErrAt.IsZero() && now.Sub(r.lastErrAt) < r.retryBackoff {
		r.writeErrors.Add(1)
		return len(p), nil
	}
	if r.file == nil {
		if err := r.openActive(); err != nil {
			r.fail(now)
			return len(p), nil
		}
	}
	if r.curBytes > 0 && r.curBytes+int64(len(p)) > r.maxBytes {
		if err := r.rotate(); err != nil {
			r.fail(now)
			return len(p), nil
		}
	}
	n, err := r.file.Write(p)
	if err != nil {
		r.fail(now)
		return len(p), nil
	}
	if n != len(p) {
		r.fail(now)
		return len(p), nil
	}
	r.curBytes += int64(n)
	return n, nil
}

// Close closes the active file handle if open. It must be called only by the
// writer goroutine that owns the RotatingFile (for example via Logger's
// Options.CloseSink).
func (r *RotatingFile) Close() error {
	if r == nil || r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	r.curBytes = 0
	return err
}

func (r *RotatingFile) fail(now time.Time) {
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
	r.curBytes = 0
	r.lastErrAt = now
	r.writeErrors.Add(1)
}

func (r *RotatingFile) openActive() error {
	dir := filepath.Dir(r.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700)
	lstatInfo, lerr := os.Lstat(r.path)
	if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		return lerr
	}
	if lerr == nil {
		if lstatInfo.Mode()&os.ModeSymlink != 0 {
			return errors.New("eventlog: log target is a symlink")
		}
		if !lstatInfo.Mode().IsRegular() {
			return errors.New("eventlog: log target is not a regular file")
		}
	}
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	if lerr == nil && !os.SameFile(lstatInfo, info) {
		_ = f.Close()
		return errors.New("eventlog: log target changed during open")
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return errors.New("eventlog: log target is not a regular file")
	}
	_ = f.Chmod(0o600)
	r.file = f
	r.curBytes = info.Size()
	return nil
}

func (r *RotatingFile) rotate() error {
	if r.file != nil {
		if err := r.file.Close(); err != nil {
			r.file = nil
			r.curBytes = 0
			return err
		}
		r.file = nil
		r.curBytes = 0
	}

	if r.maxBackups == 0 {
		return r.createTruncatedActive()
	}

	for i := r.maxBackups - 1; i >= 1; i-- {
		src := r.path + "." + strconv.Itoa(i)
		dst := r.path + "." + strconv.Itoa(i+1)
		if err := os.Rename(src, dst); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(r.path, r.path+".1"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return r.createTruncatedActive()
}

func (r *RotatingFile) createTruncatedActive() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_ = os.Chmod(r.path, 0o600)
	r.file = f
	r.curBytes = 0
	return nil
}

// ExportManifestMeta supplies metadata written to manifest.json in ExportZIP.
type ExportManifestMeta struct {
	ExportedAt        time.Time
	Source            string
	ReleaseVersion    string
	ContractVersion   string
	LiveSnapshot      bool
	ServiceInstanceID string
	SourceCommit      string
	ServiceDropped    int64
}

// ExportMember describes one log file written into the exported ZIP bundle.
type ExportMember struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Truncated bool   `json:"truncated"`
}

// ExportSkipped records a whitelisted file that was skipped or suffered a
// partial read failure during export.
type ExportSkipped struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ExportManifest is the manifest.json schema aligned between Go service_http
// and Android control_app exports.
type ExportManifest struct {
	LogsExportVersion int             `json:"logs_export_version"`
	ExportedAt        string          `json:"exported_at"`
	Source            string          `json:"source"`
	ReleaseVersion    string          `json:"release_version"`
	ContractVersion   string          `json:"contract_version"`
	LiveSnapshot      bool            `json:"live_snapshot"`
	ServiceInstanceID string          `json:"service_instance_id,omitempty"`
	SourceCommit      string          `json:"source_commit,omitempty"`
	ServiceDropped    *int64          `json:"service_dropped,omitempty"`
	Members           []ExportMember  `json:"members"`
	Skipped           []ExportSkipped `json:"skipped"`
}

type exportWhitelistEntry struct {
	name    string
	fileCap int64
}

var exportWhitelist = []exportWhitelistEntry{
	{name: "service.log", fileCap: ServiceMaxFileBytes + ExportFileGraceBytes},
	{name: "service.log.1", fileCap: ServiceMaxFileBytes + ExportFileGraceBytes},
	{name: "service.log.2", fileCap: ServiceMaxFileBytes + ExportFileGraceBytes},
	{name: "mcp.log", fileCap: MCPMaxFileBytes + ExportFileGraceBytes},
	{name: "mcp.log.1", fileCap: MCPMaxFileBytes + ExportFileGraceBytes},
}

// ExportZIP streams the fixed 5-file whitelist from logDir into a Deflate ZIP
// written to w, hashing each copied entry on the fly and appending manifest.json
// as the final member.
func ExportZIP(ctx context.Context, w io.Writer, logDir string, meta ExportManifestMeta) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if w == nil {
		return errors.New("eventlog: export writer is nil")
	}

	exportedAt := meta.ExportedAt
	if exportedAt.IsZero() {
		exportedAt = time.Now().UTC()
	} else {
		exportedAt = exportedAt.UTC()
	}
	source := meta.Source
	if source == "" {
		source = "service_http"
	}

	zw := zip.NewWriter(w)
	members := make([]ExportMember, 0, len(exportWhitelist))
	skipped := make([]ExportSkipped, 0)
	buf := make([]byte, exportCopyBufferBytes)
	var totalBytes int64

	for _, entry := range exportWhitelist {
		if err := ctx.Err(); err != nil {
			_ = zw.Close()
			return err
		}
		path := filepath.Join(logDir, entry.name)
		lstatInfo, err := os.Lstat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "open_failed"})
			continue
		}
		if lstatInfo.Mode()&os.ModeSymlink != 0 {
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "symlink"})
			continue
		}
		if !lstatInfo.Mode().IsRegular() {
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "not_regular"})
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "open_failed"})
			continue
		}
		fdInfo, err := f.Stat()
		if err != nil {
			_ = f.Close()
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "open_failed"})
			continue
		}
		if !os.SameFile(lstatInfo, fdInfo) {
			_ = f.Close()
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "symlink"})
			continue
		}
		if !fdInfo.Mode().IsRegular() {
			_ = f.Close()
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "not_regular"})
			continue
		}
		if totalBytes >= ExportTotalMaxBytes {
			_ = f.Close()
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "budget_exhausted"})
			continue
		}

		readCap := entry.fileCap
		if remaining := ExportTotalMaxBytes - totalBytes; remaining < readCap {
			readCap = remaining
		}

		memberName := "logs/" + entry.name
		ew, err := zw.CreateHeader(&zip.FileHeader{
			Name:     memberName,
			Method:   zip.Deflate,
			Modified: fdInfo.ModTime().UTC(),
		})
		if err != nil {
			_ = f.Close()
			_ = zw.Close()
			return fmt.Errorf("eventlog: create zip entry %s: %w", memberName, err)
		}

		member, readFailed, err := copyExportEntry(ctx, ew, f, memberName, readCap, buf)
		_ = f.Close()
		if err != nil {
			_ = zw.Close()
			return err
		}
		members = append(members, member)
		if readFailed {
			skipped = append(skipped, ExportSkipped{Name: entry.name, Reason: "read_failed"})
		}
		totalBytes += member.Size
	}

	if err := ctx.Err(); err != nil {
		_ = zw.Close()
		return err
	}

	manifest := ExportManifest{
		LogsExportVersion: LogsExportVersion,
		ExportedAt:        exportedAt.Format(time.RFC3339),
		Source:            source,
		ReleaseVersion:    meta.ReleaseVersion,
		ContractVersion:   meta.ContractVersion,
		LiveSnapshot:      meta.LiveSnapshot,
		ServiceInstanceID: meta.ServiceInstanceID,
		SourceCommit:      meta.SourceCommit,
		Members:           members,
		Skipped:           skipped,
	}
	if source == "service_http" {
		dropped := meta.ServiceDropped
		manifest.ServiceDropped = &dropped
	}

	manifestBytes, err := jsonv2.Marshal(manifest)
	if err != nil {
		_ = zw.Close()
		return fmt.Errorf("eventlog: marshal manifest: %w", err)
	}
	mw, err := zw.CreateHeader(&zip.FileHeader{
		Name:     "manifest.json",
		Method:   zip.Deflate,
		Modified: exportedAt,
	})
	if err != nil {
		_ = zw.Close()
		return fmt.Errorf("eventlog: create manifest entry: %w", err)
	}
	if _, err := mw.Write(manifestBytes); err != nil {
		_ = zw.Close()
		return fmt.Errorf("eventlog: write manifest: %w", err)
	}
	return zw.Close()
}

func copyExportEntry(ctx context.Context, dst io.Writer, src io.Reader, memberName string, readCap int64, buf []byte) (ExportMember, bool, error) {
	hasher := sha256.New()
	var written int64
	var truncated bool
	var readFailed bool

	for written < readCap {
		if err := ctx.Err(); err != nil {
			return ExportMember{}, false, err
		}
		toRead := len(buf)
		if remaining := readCap - written; remaining < int64(toRead) {
			toRead = int(remaining)
		}
		n, rerr := src.Read(buf[:toRead])
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return ExportMember{}, false, fmt.Errorf("eventlog: write zip entry %s: %w", memberName, werr)
			}
			_, _ = hasher.Write(buf[:n])
			written += int64(n)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			readFailed = true
			truncated = true
			break
		}
	}

	if !readFailed && written == readCap {
		var probe [1]byte
		pn, perr := src.Read(probe[:])
		if pn > 0 {
			truncated = true
		} else if perr != nil && !errors.Is(perr, io.EOF) {
			readFailed = true
			truncated = true
		}
	}

	return ExportMember{
		Name:      memberName,
		Size:      written,
		SHA256:    hex.EncodeToString(hasher.Sum(nil)),
		Truncated: truncated,
	}, readFailed, nil
}
