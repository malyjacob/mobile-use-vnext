package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadConfigDeviceBackends(t *testing.T) {
	directory := t.TempDir()
	jar := filepath.Join(directory, "u2.jar")
	configPath := filepath.Join(directory, "service.json")
	if err := os.WriteFile(jar, []byte("configuration fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	values := map[string]any{
		"server":      map[string]any{"port": 18880},
		"tokens":      map[string]string{"agent": "test-agent", "control": "test-control"},
		"state_dir":   filepath.Join(directory, "state"),
		"u2_jar_path": jar,
	}
	load := func(t *testing.T) (*Config, error) {
		t.Helper()
		body, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configPath, body, 0o600); err != nil {
			t.Fatal(err)
		}
		return loadConfig(configPath)
	}

	t.Run("defaults to ADB and requires its inputs", func(t *testing.T) {
		if _, err := load(t); err == nil || err.Error() != "adb serial is required" {
			t.Fatalf("missing ADB serial: %v", err)
		}
		values["adb"] = map[string]any{"serial": "fixture"}
		if _, err := load(t); err == nil || err.Error() != "app list artifact is missing" {
			t.Fatalf("missing app list artifact: %v", err)
		}
		if err := os.WriteFile(filepath.Join(directory, "applist.dex"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := load(t)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Backend != backendADB || cfg.ADB.Path != "adb" || cfg.ADB.U2Port != 9008 || cfg.commandTimeout() != 8*time.Second {
			t.Fatal("ADB defaults were not applied")
		}
	})

	t.Run("Shizuku uses only its private configuration", func(t *testing.T) {
		delete(values, "adb")
		values["backend"] = backendShizuku
		bridge := map[string]any{"socket_path": filepath.Join(directory, "control.sock"), "token": strings.Repeat("a", 64)}
		values["shizuku"] = bridge
		cfg, err := load(t)
		if err != nil {
			t.Fatal(err)
		}
		wantDex := filepath.Join(directory, "applist.dex")
		if cfg.ADB.Serial != "" || cfg.AppListDexPath != wantDex || cfg.commandTimeout() != 8*time.Second {
			t.Fatalf("unexpected Shizuku config: adb_serial=%q dex=%q timeout=%v", cfg.ADB.Serial, cfg.AppListDexPath, cfg.commandTimeout())
		}
		values["applist_dex_path"] = filepath.Join(directory, "missing-applist.dex")
		if _, err := load(t); err == nil || err.Error() != "app list artifact is missing" {
			t.Fatalf("missing Shizuku app list artifact: %v", err)
		}
		customDex := filepath.Join(directory, "custom-applist.dex")
		if err := os.WriteFile(customDex, []byte("dex"), 0o600); err != nil {
			t.Fatal(err)
		}
		values["applist_dex_path"] = customDex
		cfg, err = load(t)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.AppListDexPath != customDex {
			t.Fatalf("AppListDexPath = %q, want %q", cfg.AppListDexPath, customDex)
		}
		delete(values, "applist_dex_path")
		bridge["timeout_seconds"] = 16
		if _, err := load(t); err == nil || err.Error() != "shizuku timeout_seconds must not exceed 15" {
			t.Fatalf("Shizuku accepts out-of-budget timeout: %v", err)
		}
		bridge["timeout_seconds"] = 8
		bridge["token"] = strings.Repeat("A", 64)
		if _, err := load(t); err == nil || err.Error() != "shizuku token must be 64 lowercase hexadecimal digits" {
			t.Fatalf("Shizuku accepts malformed token: %v", err)
		}
	})
}

// TestLoadConfigErrorsNeverEchoPathsOrCredentials keeps configuration failure
// diagnostics inside the fixed controlled vocabulary: a private path can name a
// user directory and an origin-shaped value can contain a mistaken credential.
func TestLoadConfigErrorsNeverEchoPathsOrCredentials(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), "private-service-config.json")
	_, err := loadConfig(missingPath)
	if err == nil {
		t.Fatal("missing config was accepted")
	}
	if strings.Contains(err.Error(), missingPath) || strings.Contains(err.Error(), "private-service-config") {
		t.Fatalf("configuration error leaked a path: %v", err)
	}

	directory := t.TempDir()
	jar := filepath.Join(directory, "u2.jar")
	if err := os.WriteFile(jar, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(directory, "blocked-state")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(directory, "service.json")
	body, err := json.Marshal(map[string]any{
		"backend":          backendADB,
		"server":           map[string]any{"port": 18880},
		"state_dir":        blocked,
		"adb":              map[string]any{"serial": "fixture"},
		"tokens":           map[string]string{"agent": "agent", "control": "control"},
		"u2_jar_path":      jar,
		"applist_dex_path": jar,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = loadConfig(configPath)
	if err == nil {
		t.Fatal("file state_dir was accepted")
	}
	if strings.Contains(err.Error(), blocked) || strings.Contains(err.Error(), "blocked-state") {
		t.Fatalf("state directory error leaked a path: %v", err)
	}
}

// TestShizukuTokenIsolation permits the internal token to serve both the
// control HTTP boundary and the same-UID bridge while keeping the external
// access token strictly out of that internal path.
func TestShizukuTokenIsolation(t *testing.T) {
	directory := t.TempDir()
	jar := filepath.Join(directory, "u2.jar")
	dex := filepath.Join(directory, "applist.dex")
	for _, path := range []string{jar, dex} {
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	configPath := filepath.Join(directory, "service.json")
	internalToken := strings.Repeat("b", 64)
	externalToken := strings.Repeat("a", 64)
	values := map[string]any{
		"backend":     backendShizuku,
		"server":      map[string]any{"port": 18880},
		"tokens":      map[string]string{"agent": externalToken, "control": internalToken},
		"state_dir":   filepath.Join(directory, "state"),
		"u2_jar_path": jar,
		"shizuku":     map[string]any{"socket_path": filepath.Join(directory, "control.sock"), "token": internalToken},
	}
	load := func(t *testing.T) (*Config, error) {
		t.Helper()
		body, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configPath, body, 0o600); err != nil {
			t.Fatal(err)
		}
		return loadConfig(configPath)
	}

	cfg, err := load(t)
	if err != nil {
		t.Fatalf("internal token shared by control and bridge was rejected: %v", err)
	}
	if cfg.Shizuku.Token != cfg.Tokens.Control {
		t.Fatal("internal token identity changed")
	}

	values["shizuku"] = map[string]any{
		"socket_path": filepath.Join(directory, "control.sock"),
		"token":       externalToken,
	}
	if _, err := load(t); err == nil || err.Error() != "shizuku token must differ from the agent token" {
		t.Fatalf("external token accepted on the internal bridge: %v", err)
	}
}
