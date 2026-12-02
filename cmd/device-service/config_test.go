package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// validConfigValues returns one minimally valid Shizuku configuration body.
func validConfigValues(t *testing.T) (map[string]any, string) {
	t.Helper()
	directory := t.TempDir()
	jar := filepath.Join(directory, "u2.jar")
	dex := filepath.Join(directory, "applist.dex")
	for _, path := range []string{jar, dex} {
		if err := os.WriteFile(path, []byte("configuration fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	internalToken := strings.Repeat("c", 64)
	values := map[string]any{
		"server":      map[string]any{"port": 18880},
		"tokens":      map[string]string{"agent": "test-agent", "control": "test-control"},
		"state_dir":   filepath.Join(directory, "state"),
		"u2_jar_path": jar,
		"shizuku": map[string]any{
			"socket_path": filepath.Join(directory, "control.sock"),
			"token":       internalToken,
		},
	}
	return values, filepath.Join(directory, "service.json")
}

func writeAndLoad(t *testing.T, path string, values map[string]any) (*Config, error) {
	t.Helper()
	body, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return loadConfig(path)
}

func TestLoadConfigDeviceBackend(t *testing.T) {
	t.Run("omitted backend defaults to Shizuku", func(t *testing.T) {
		values, path := validConfigValues(t)
		cfg, err := writeAndLoad(t, path, values)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Backend != backendShizuku || cfg.commandTimeout() != 8*time.Second {
			t.Fatalf("backend=%q timeout=%v", cfg.Backend, cfg.commandTimeout())
		}
	})

	t.Run("empty backend defaults to Shizuku", func(t *testing.T) {
		values, path := validConfigValues(t)
		values["backend"] = ""
		cfg, err := writeAndLoad(t, path, values)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Backend != backendShizuku {
			t.Fatalf("backend=%q", cfg.Backend)
		}
	})

	t.Run("adb backend is rejected", func(t *testing.T) {
		values, path := validConfigValues(t)
		values["backend"] = "adb"
		if _, err := writeAndLoad(t, path, values); err == nil || err.Error() != "backend must be shizuku" {
			t.Fatalf("adb backend: %v", err)
		}
	})

	t.Run("legacy adb object is rejected as an unknown member", func(t *testing.T) {
		values, path := validConfigValues(t)
		values["adb"] = map[string]any{"serial": "fixture"}
		if _, err := writeAndLoad(t, path, values); err == nil || err.Error() != "config is not valid JSON" {
			t.Fatalf("legacy adb object: %v", err)
		}
	})

	t.Run("duplicate member is rejected", func(t *testing.T) {
		directory := t.TempDir()
		jar := filepath.Join(directory, "u2.jar")
		if err := os.WriteFile(jar, []byte("configuration fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(directory, "service.json")
		body := `{"server":{"port":18880},"state_dir":"` + filepath.ToSlash(filepath.Join(directory, "state")) +
			`","u2_jar_path":"` + filepath.ToSlash(jar) + `","applist_dex_path":"` + filepath.ToSlash(jar) +
			`","tokens":{"agent":"a","control":"b"},"shizuku":{"socket_path":"` +
			filepath.ToSlash(filepath.Join(directory, "control.sock")) + `","token":"` + strings.Repeat("c", 64) +
			`"},"backend":"shizuku","backend":"shizuku"}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadConfig(path); err == nil || err.Error() != "config is not valid JSON" {
			t.Fatalf("duplicate backend member: %v", err)
		}
	})
}

func TestLoadConfigShizukuInputs(t *testing.T) {
	values, path := validConfigValues(t)
	values["backend"] = backendShizuku
	cfg, err := writeAndLoad(t, path, values)
	if err != nil {
		t.Fatal(err)
	}
	wantDex := filepath.Join(filepath.Dir(values["u2_jar_path"].(string)), "applist.dex")
	if cfg.AppListDexPath != wantDex || cfg.commandTimeout() != 8*time.Second {
		t.Fatalf("unexpected Shizuku config: dex=%q timeout=%v", cfg.AppListDexPath, cfg.commandTimeout())
	}
	values["applist_dex_path"] = filepath.Join(filepath.Dir(path), "missing-applist.dex")
	if _, err := writeAndLoad(t, path, values); err == nil || err.Error() != "app list artifact is missing" {
		t.Fatalf("missing Shizuku app list artifact: %v", err)
	}
	customDex := filepath.Join(filepath.Dir(path), "custom-applist.dex")
	if err := os.WriteFile(customDex, []byte("dex"), 0o600); err != nil {
		t.Fatal(err)
	}
	values["applist_dex_path"] = customDex
	cfg, err = writeAndLoad(t, path, values)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppListDexPath != customDex {
		t.Fatalf("AppListDexPath = %q, want %q", cfg.AppListDexPath, customDex)
	}
	delete(values, "applist_dex_path")
	bridge := values["shizuku"].(map[string]any)
	bridge["timeout_seconds"] = 16
	if _, err := writeAndLoad(t, path, values); err == nil || err.Error() != "shizuku timeout_seconds must not exceed 15" {
		t.Fatalf("Shizuku accepts out-of-budget timeout: %v", err)
	}
	bridge["timeout_seconds"] = 8
	bridge["token"] = strings.Repeat("A", 64)
	if _, err := writeAndLoad(t, path, values); err == nil || err.Error() != "shizuku token must be 64 lowercase hexadecimal digits" {
		t.Fatalf("Shizuku accepts malformed token: %v", err)
	}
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
	values := map[string]any{
		"backend":          backendShizuku,
		"server":           map[string]any{"port": 18880},
		"state_dir":        blocked,
		"tokens":           map[string]string{"agent": "agent", "control": "control"},
		"u2_jar_path":      jar,
		"applist_dex_path": jar,
		"shizuku": map[string]any{
			"socket_path": filepath.Join(directory, "control.sock"),
			"token":       strings.Repeat("c", 64),
		},
	}
	if _, err := writeAndLoad(t, configPath, values); err == nil {
		t.Fatal("file state_dir was accepted")
	} else if strings.Contains(err.Error(), blocked) || strings.Contains(err.Error(), "blocked-state") {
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

	cfg, err := writeAndLoad(t, configPath, values)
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
	if _, err := writeAndLoad(t, configPath, values); err == nil || err.Error() != "shizuku token must differ from the agent token" {
		t.Fatalf("external token accepted on the internal bridge: %v", err)
	}
}
