// Command log-export is the private host-side log bundle downloader and verifier.
// The PowerShell wrapper supplies its credential on stdin, never argv.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	logsExportVersion    = 1
	maxHealthBytes       = 64 << 10
	maxManifestBytes     = 64 << 10
	maxErrorBodyBytes    = 4 << 10
	maxCompressedBytes   = 12 << 20
	maxTotalUncompressed = 10 << 20
	requestTimeout       = 25 * time.Second
)

var allowedLogEntries = map[string]bool{
	"logs/service.log":   true,
	"logs/service.log.1": true,
	"logs/service.log.2": true,
	"logs/mcp.log":       true,
	"logs/mcp.log.1":     true,
}

var safeErrorCodePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

type config struct {
	BaseURL    string `json:"BaseURL"`
	Token      string `json:"Token"`
	Output     string `json:"Output"`
	Repository string `json:"Repository"`
}

type healthResponse struct {
	Status            string `json:"status"`
	ContractVersion   string `json:"contract_version"`
	ServiceInstanceID string `json:"service_instance_id"`
	ReleaseVersion    string `json:"release_version"`
}

type exportManifest struct {
	LogsExportVersion int              `json:"logs_export_version"`
	ExportedAt        string           `json:"exported_at"`
	Source            string           `json:"source"`
	ReleaseVersion    string           `json:"release_version"`
	ContractVersion   string           `json:"contract_version"`
	LiveSnapshot      *bool            `json:"live_snapshot"`
	ServiceInstanceID string           `json:"service_instance_id"`
	SourceCommit      string           `json:"source_commit"`
	ServiceDropped    *int64           `json:"service_dropped"`
	Members           []manifestMember `json:"members"`
	Skipped           []manifestSkip   `json:"skipped"`
}

type manifestMember struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Truncated bool   `json:"truncated"`
}

type manifestSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type memberSummary struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

type exportSummary struct {
	State             string          `json:"state"`
	ServiceInstanceID string          `json:"service_instance_id"`
	ReleaseVersion    string          `json:"release_version"`
	ContractVersion   string          `json:"contract_version"`
	ServiceDropped    *int64          `json:"service_dropped,omitempty"`
	MemberCount       int             `json:"member_count"`
	Members           []memberSummary `json:"members"`
	SkippedCount      int             `json:"skipped_count"`
}

type zipEntryDigest struct {
	size   int64
	sha256 string
}

func main() {
	if err := runCLI(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "log export failed:", err)
		os.Exit(1)
	}
}

func runCLI(stdin io.Reader, stdout io.Writer) error {
	var cfg config
	input, err := io.ReadAll(io.LimitReader(stdin, 16<<10))
	if err != nil {
		return errors.New("private configuration unavailable")
	}
	if err = json.Unmarshal(input, &cfg, json.RejectUnknownMembers(true)); err != nil {
		return errors.New("private configuration invalid")
	}
	summary, err := exportLogs(cfg)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		return errors.New("summary encoding failed")
	}
	_, err = fmt.Fprintf(stdout, "%s\n", encoded)
	return err
}

func exportLogs(cfg config) (*exportSummary, error) {
	if cfg.Token == "" {
		return nil, errors.New("credential missing")
	}
	if cfg.BaseURL == "" {
		return nil, errors.New("base URL missing")
	}
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if err := checkOutput(cfg.Output, cfg.Repository); err != nil {
		return nil, err
	}

	client := &http.Client{
		Timeout: requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	health, err := fetchHealth(client, baseURL)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/maintenance/logs/export", bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, errors.New("cannot build export request")
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("X-Mobile-Use-Contract", health.ContractVersion)
	req.Header.Set("X-Mobile-Use-Logs-Version", fmt.Sprintf("%d", logsExportVersion))
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("export transport failed")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		code := extractErrorCode(resp.Body)
		if code != "" {
			return nil, fmt.Errorf("HTTP %d (%s)", resp.StatusCode, code)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	partial := cfg.Output + ".partial"
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, errors.New("partial file exists or cannot be created")
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxCompressedBytes+1))
	syncErr := f.Sync()
	closeErr := f.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil || n > maxCompressedBytes {
		return nil, errors.New("incomplete export retained as partial")
	}

	manifest, err := validateZIPFile(partial, health)
	if err != nil {
		return nil, err
	}
	if err = os.Rename(partial, cfg.Output); err != nil {
		return nil, errors.New("validated export rename failed; partial retained")
	}

	members := make([]memberSummary, len(manifest.Members))
	for i, m := range manifest.Members {
		members[i] = memberSummary{
			Name:      m.Name,
			Size:      m.Size,
			Truncated: m.Truncated,
		}
	}
	return &exportSummary{
		State:             "validated",
		ServiceInstanceID: manifest.ServiceInstanceID,
		ReleaseVersion:    manifest.ReleaseVersion,
		ContractVersion:   manifest.ContractVersion,
		ServiceDropped:    manifest.ServiceDropped,
		MemberCount:       len(manifest.Members),
		Members:           members,
		SkippedCount:      len(manifest.Skipped),
	}, nil
}

func fetchHealth(client *http.Client, baseURL string) (healthResponse, error) {
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/health", nil)
	if err != nil {
		return healthResponse{}, errors.New("cannot build health request")
	}
	resp, err := client.Do(req)
	if err != nil {
		return healthResponse{}, errors.New("health unavailable")
	}
	defer resp.Body.Close()

	hb, err := io.ReadAll(io.LimitReader(resp.Body, maxHealthBytes+1))
	if err != nil || len(hb) > maxHealthBytes || resp.StatusCode != http.StatusOK {
		return healthResponse{}, errors.New("health unavailable")
	}
	var h healthResponse
	if err = json.Unmarshal(hb, &h); err != nil {
		return healthResponse{}, errors.New("health response malformed")
	}
	if h.Status != "ok" || h.ServiceInstanceID == "" || h.ContractVersion == "" || h.ReleaseVersion == "" {
		return healthResponse{}, errors.New("health identity invalid")
	}
	return h, nil
}

func extractErrorCode(body io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(body, maxErrorBodyBytes))
	if err != nil || len(data) == 0 {
		return ""
	}
	var payload struct {
		Code  string `json:"code"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return ""
	}
	code := payload.Code
	if code == "" {
		code = payload.Error.Code
	}
	if safeErrorCodePattern.MatchString(code) {
		return code
	}
	return ""
}

func checkOutput(outPath, repository string) error {
	if !filepath.IsAbs(outPath) || !filepath.IsAbs(repository) {
		return errors.New("absolute output and repository paths required")
	}
	outPath = filepath.Clean(outPath)
	repository = filepath.Clean(repository)
	if !strings.EqualFold(filepath.Ext(outPath), ".zip") {
		return errors.New("output path must end with .zip")
	}
	rel, err := filepath.Rel(repository, outPath)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("log export must stay outside repository")
	}
	for current := filepath.Dir(outPath); ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			return errors.New("output parent unavailable")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("redirected output parent rejected")
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	if _, err = os.Lstat(outPath); !os.IsNotExist(err) {
		return errors.New("output already exists")
	}
	return nil
}

func isSafeZIPName(name string) bool {
	if name == "" || strings.ContainsRune(name, 0) || strings.ContainsRune(name, '\\') || strings.ContainsRune(name, ':') {
		return false
	}
	if strings.HasPrefix(name, "/") {
		return false
	}
	if path.Clean(name) != name {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func validateZIPFile(zipPath string, health healthResponse) (exportManifest, error) {
	fail := func(reason string) (exportManifest, error) {
		return exportManifest{}, fmt.Errorf("export integrity failed (%s); partial retained", reason)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fail("invalid zip")
	}
	defer zr.Close()

	seen := make(map[string]bool, len(zr.File))
	logDigests := make(map[string]zipEntryDigest)
	var manifestBytes []byte
	var hasManifest bool
	var totalUncompressed int64

	for _, f := range zr.File {
		if !isSafeZIPName(f.Name) {
			return fail("unsafe entry name")
		}
		if f.FileInfo().IsDir() || !f.Mode().IsRegular() {
			return fail("non-regular entry")
		}
		if seen[f.Name] {
			return fail("duplicate entry")
		}
		seen[f.Name] = true

		if f.Name == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return fail("manifest open failed")
			}
			data, readErr := io.ReadAll(io.LimitReader(rc, maxManifestBytes+1))
			closeErr := rc.Close()
			if readErr != nil || closeErr != nil || len(data) > maxManifestBytes {
				return fail("manifest read failed")
			}
			manifestBytes = data
			hasManifest = true
			continue
		}

		if !allowedLogEntries[f.Name] {
			return fail("unknown entry")
		}

		remaining := maxTotalUncompressed - totalUncompressed
		if remaining < 0 {
			return fail("uncompressed size exceeded")
		}

		rc, err := f.Open()
		if err != nil {
			return fail("entry open failed")
		}
		hasher := sha256.New()
		written, readErr := io.Copy(hasher, io.LimitReader(rc, remaining+1))
		closeErr := rc.Close()
		if readErr != nil || closeErr != nil {
			return fail("entry read failed")
		}
		if written > remaining {
			return fail("uncompressed size exceeded")
		}
		totalUncompressed += written
		logDigests[f.Name] = zipEntryDigest{
			size:   written,
			sha256: hex.EncodeToString(hasher.Sum(nil)),
		}
	}

	if !hasManifest {
		return fail("manifest missing")
	}

	var m exportManifest
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		return fail("manifest malformed")
	}
	if m.LogsExportVersion != logsExportVersion {
		return fail("logs export version mismatch")
	}
	if m.Source != "service_http" {
		return fail("manifest source mismatch")
	}
	if m.ContractVersion != health.ContractVersion {
		return fail("contract version mismatch")
	}
	if m.ServiceInstanceID != health.ServiceInstanceID {
		return fail("service instance mismatch")
	}
	if m.ReleaseVersion != health.ReleaseVersion {
		return fail("release version mismatch")
	}
	if m.Members == nil {
		return fail("manifest members missing")
	}
	if len(m.Members) != len(logDigests) {
		return fail("member count mismatch")
	}

	manifestSeen := make(map[string]bool, len(m.Members))
	for _, member := range m.Members {
		if !allowedLogEntries[member.Name] || manifestSeen[member.Name] {
			return fail("invalid manifest member")
		}
		manifestSeen[member.Name] = true
		actual, ok := logDigests[member.Name]
		if !ok {
			return fail("missing member in zip")
		}
		if member.Size < 0 || member.Size != actual.size {
			return fail("member size mismatch")
		}
		if member.SHA256 != actual.sha256 {
			return fail("member sha256 mismatch")
		}
	}
	return m, nil
}
