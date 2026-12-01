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
