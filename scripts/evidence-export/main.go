// Command evidence-export is the private host-side maintenance transport.
// The PowerShell wrapper supplies its credential on stdin, never argv.
package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type config struct {
	BaseURL, Token, Action, Reference, Operation, Instance, Output, Repository string
	Generation                                                                 uint64
}
type manifest struct {
	Contract    string `json:"contract_version"`
	Compressed  *bool  `json:"compressed"`
	MaxDepth    int    `json:"max_depth"`
	Instance    string `json:"service_instance_id"`
	Observation string `json:"observation_id"`
	Version     int    `json:"evidence_version"`
	Members     []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		Hash string `json:"sha256"`
	} `json:"members"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "maintenance evidence request failed:", err)
		os.Exit(1)
	}
}

func run() error {
	var cfg config
	input, err := io.ReadAll(io.LimitReader(os.Stdin, 16<<10))
	if err != nil {
		return errors.New("private configuration unavailable")
	}
	if err = json.Unmarshal(input, &cfg, json.RejectUnknownMembers(true)); err != nil {
		return errors.New("private configuration invalid")
	}
	if cfg.Token == "" {
		return errors.New("credential missing")
	}
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	healthReq, _ := http.NewRequest(http.MethodGet, cfg.BaseURL+"/health", nil)
	health, err := client.Do(healthReq)
	if err != nil {
		return errors.New("health unavailable")
	}
	hb, err := io.ReadAll(io.LimitReader(health.Body, 8193))
	health.Body.Close()
	var h struct {
		Instance string `json:"service_instance_id"`
		Contract string `json:"contract_version"`
	}
	if err != nil || health.StatusCode != 200 || json.Unmarshal(hb, &h) != nil || h.Instance == "" || h.Contract != protocol.ContractVersion {
		return errors.New("health identity mismatch")
	}
	if cfg.Action == "status" && cfg.Instance == "" {
		cfg.Instance = h.Instance
	}
	if cfg.Instance != h.Instance {
		return errors.New("service instance changed; obtain status and reassess")
	}
	if cfg.Action != "status" && cfg.Action != "discard" && cfg.Action != "capture" && cfg.Action != "export" {
		return errors.New("invalid action")
	}
	if cfg.Action == "capture" || cfg.Action == "export" {
		if err = checkOutput(cfg.Output, cfg.Repository); err != nil {
			return err
		}
	}
	var captureFile *os.File
	if cfg.Action == "capture" {
		captureFile, err = os.OpenFile(cfg.Output+".partial", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return errors.New("cannot reserve capture response file")
		}
		defer captureFile.Close()
	}
	body := map[string]any{}
	path := "/maintenance/evidence"
	if cfg.Action == "export" {
		path += "/export"
	} else {
		body["kind"] = cfg.Action
	}
	if cfg.Reference != "" {
		body["reference"] = cfg.Reference
	}
	if cfg.Generation != 0 {
		body["expected_generation"] = cfg.Generation
	}
	encoded, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+path, bytes.NewReader(encoded))
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Mobile-Use-Contract", protocol.ContractVersion)
	req.Header.Set("X-Mobile-Use-Evidence-Version", "1")
	req.Header.Set("X-Mobile-Use-Service-Instance", cfg.Instance)
	if cfg.Operation != "" {
		req.Header.Set("X-Mobile-Use-Operation", cfg.Operation)
	}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("transport failed; use status before retrying capture")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return fmt.Errorf("HTTP %d; use status to inspect retained slot", response.StatusCode)
	}
	if cfg.Action == "export" {
		if response.Header.Get("Content-Type") != "application/x-tar" {
			return errors.New("export content type invalid")
		}
		partial := cfg.Output + ".partial"
		f, err := os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return errors.New("partial file exists or cannot be created")
		}
		n, copyErr := io.Copy(f, io.LimitReader(response.Body, (16<<20)+(64<<10)+1))
		syncErr := f.Sync()
		closeErr := f.Close()
		if copyErr != nil || syncErr != nil || closeErr != nil || n > (16<<20)+(64<<10) {
			return errors.New("incomplete export retained as partial")
		}
		data, err := os.ReadFile(partial)
		if err != nil {
			return errors.New("partial read failed")
		}
		if err = validateTAR(data, cfg.Instance, cfg.Reference); err != nil {
			return err
		}
		if err = os.Rename(partial, cfg.Output); err != nil {
			return errors.New("validated export rename failed")
		}
		fmt.Println(`{"state":"validated","discard_required":true}`)
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil || len(data) > 4<<20 {
		return errors.New("response incomplete or over limit")
	}
	if cfg.Action == "capture" {
		var meta struct {
			Evidence jsontext.Value `json:"evidence"`
		}
		if err = json.Unmarshal(data, &meta); err != nil || len(meta.Evidence) == 0 {
			return errors.New("capture response malformed")
		}
		_, err = captureFile.Write(data)
		syncErr := captureFile.Sync()
		closeErr := captureFile.Close()
		if err != nil || syncErr != nil || closeErr != nil {
			return errors.New("capture response save failed; partial retained")
		}
		if err = os.Rename(cfg.Output+".partial", cfg.Output); err != nil {
			return errors.New("capture response rename failed; partial retained")
		}
		fmt.Printf("{\"service_instance_id\":%q,\"evidence\":%s}\n", cfg.Instance, meta.Evidence)
	} else {
		// Status/discard contain only the maintenance metadata whitelist.
		fmt.Printf("{\"service_instance_id\":%q,\"evidence\":%s}\n", cfg.Instance, data)
	}
	return nil
}

func checkOutput(path, repository string) error {
	if !filepath.IsAbs(path) || !filepath.IsAbs(repository) {
		return errors.New("absolute output and repository paths required")
	}
	path = filepath.Clean(path)
	repository = filepath.Clean(repository)
	rel, err := filepath.Rel(repository, path)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("evidence must stay outside repository")
	}
	for current := filepath.Dir(path); ; current = filepath.Dir(current) {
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
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		return errors.New("output already exists")
	}
	return nil
}

func validateTAR(data []byte, instance, observationID string) error {
	fail := errors.New("export integrity failed; partial retained")
	if len(data) < 1024 || len(data)%512 != 0 || !bytes.Equal(data[len(data)-1024:], make([]byte, 1024)) {
		return fail
	}
	reader := tar.NewReader(bytes.NewReader(data))
	values := map[string][]byte{}
	allowed := map[string]bool{"manifest.json": true, "hierarchy.xml": true, "capture.json": true, "public-tree.json": true, "source.json": true, "context-source.json": true, "compact-tree.json": true}
	var total int64
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail
		}
		if !allowed[header.Name] || values[header.Name] != nil || header.Typeflag != tar.TypeReg || header.Size < 0 || header.Size > 16<<20 {
			return fail
		}
		total += header.Size
		if total > 16<<20 {
			return fail
		}
		value, err := io.ReadAll(reader)
		if err != nil || int64(len(value)) != header.Size {
			return fail
		}
		values[header.Name] = value
	}
	if len(values) != 7 || len(values["manifest.json"]) > 16<<10 || len(values["hierarchy.xml"]) > 8<<20 {
		return fail
	}
	var m manifest
	if json.Unmarshal(values["manifest.json"], &m) != nil || m.Version != 1 || m.Contract != protocol.ContractVersion || m.Compressed == nil || *m.Compressed || m.MaxDepth != 50 || m.Instance != instance || m.Observation != observationID || len(m.Members) != 6 {
		return fail
	}
	seen := map[string]bool{}
	for _, member := range m.Members {
		if member.Name == "manifest.json" || !allowed[member.Name] || seen[member.Name] {
			return fail
		}
		seen[member.Name] = true
		value := values[member.Name]
		hash := sha256.Sum256(value)
		if int64(len(value)) != member.Size || hex.EncodeToString(hash[:]) != member.Hash {
			return fail
		}
	}
	// A valid member hash alone does not establish a derived capability.
	// The in-memory preparation seal cannot be restored by JSON decoding.
	var frame device.Capture
	if json.Unmarshal(values["capture.json"], &frame) != nil || len(frame.TapProofs) != len(frame.Nodes) {
		return fail
	}
	replayed, err := observation.PrepareTap(&frame, nil)
	if err != nil || !slices.Equal(frame.TapProofs, replayed.TapProofs) {
		return fail
	}
	// The fixed seven USTAR members have precisely this header/padding/end size;
	// hidden trailing streams and extra data after the first TAR EOF are invalid.
	expected := 1024
	for _, value := range values {
		expected += 512 + ((len(value)+511)/512)*512
	}
	if expected != len(data) || len(data)-int(total) > 64<<10 {
		return fail
	}
	return nil
}
