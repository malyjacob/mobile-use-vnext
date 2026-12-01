package main

import (
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Config is the private local service configuration. It never enters Git: the
// deployment writes it with mode 0600 on the phone.
type Config struct {
	Backend string `json:"backend"`
	Server  struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	} `json:"server"`
	StateDir string `json:"state_dir"`
	ADB      struct {
		Path           string `json:"path"`
		Serial         string `json:"serial"`
		U2Port         int    `json:"u2_port"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	} `json:"adb"`
	Shizuku struct {
		SocketPath     string `json:"socket_path"`
		Token          string `json:"token"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	} `json:"shizuku"`
	Tokens struct {
		Agent   string `json:"agent"`
		Control string `json:"control"`
	} `json:"tokens"`
	AgentName      string `json:"agent_name"`
	ControlPackage string `json:"control_package"`
	U2JarPath      string `json:"u2_jar_path"`
	AppListDexPath string `json:"applist_dex_path"`
	ReleaseVersion string `json:"release_version"`
}

const (
	backendADB     = "adb"
	backendShizuku = "shizuku"
	// A larger base timeout would grow the synchronous acquisition budget past
	// the fixed HTTP window. Both backends share this ceiling.
	maxDeviceTimeoutSeconds = 15
)

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, errors.New("config is not valid JSON")
	}
	if cfg.Server.Host == "" {
		cfg.Server.Host = "127.0.0.1"
	}
	if cfg.Server.Host != "127.0.0.1" {
		return nil, errors.New("the service must bind to 127.0.0.1")
	}
	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		return nil, errors.New("server port is invalid")
	}
	if cfg.StateDir == "" {
		return nil, errors.New("state_dir is required")
	}
	if cfg.Backend == "" {
		cfg.Backend = backendADB
	}
	if err := cfg.validateBackend(); err != nil {
		return nil, err
	}
	if cfg.Tokens.Agent == "" || cfg.Tokens.Control == "" {
		return nil, errors.New("both agent and control tokens are required")
	}
	if cfg.Tokens.Agent == cfg.Tokens.Control {
		return nil, errors.New("agent and control tokens must differ")
	}
	if cfg.Backend == backendShizuku &&
		(cfg.Shizuku.Token == cfg.Tokens.Agent || cfg.Shizuku.Token == cfg.Tokens.Control) {
		return nil, errors.New("shizuku token must differ from agent and control tokens")
	}
	if cfg.AgentName == "" {
		cfg.AgentName = "agent"
	}
	if cfg.ControlPackage == "" {
		cfg.ControlPackage = "com.mobileuse.vnext"
	}
	if cfg.U2JarPath == "" {
		return nil, errors.New("u2_jar_path is required")
	}
	if _, err := os.Stat(cfg.U2JarPath); err != nil {
		return nil, errors.New("u2 jar artifact is missing")
	}
	if cfg.Backend == backendADB {
		if cfg.AppListDexPath == "" {
			cfg.AppListDexPath = filepath.Join(filepath.Dir(cfg.U2JarPath), "applist.dex")
		}
		if _, err := os.Stat(cfg.AppListDexPath); err != nil {
			return nil, errors.New("app list artifact is missing")
		}
	}
	if cfg.ReleaseVersion == "" {
		cfg.ReleaseVersion = protocol.ReleaseVersion
	}
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	return &cfg, nil
}

func (c *Config) validateBackend() error {
	var timeout *int
	switch c.Backend {
	case backendADB:
		if c.ADB.Path == "" {
			c.ADB.Path = "adb"
		}
		if strings.TrimSpace(c.ADB.Serial) == "" {
			return errors.New("adb serial is required")
		}
		if c.ADB.U2Port == 0 {
			c.ADB.U2Port = 9008
		}
		timeout = &c.ADB.TimeoutSeconds
	case backendShizuku:
		path := c.Shizuku.SocketPath
		if !filepath.IsAbs(path) || path != filepath.Clean(path) || strings.ContainsRune(path, 0) {
			return errors.New("shizuku socket_path must be a clean absolute path")
		}
		token := c.Shizuku.Token
		if _, err := hex.DecodeString(token); err != nil || len(token) != 64 || token != strings.ToLower(token) {
			return errors.New("shizuku token must be 64 lowercase hexadecimal digits")
		}
		timeout = &c.Shizuku.TimeoutSeconds
	default:
		return errors.New("backend must be adb or shizuku")
	}
	if *timeout <= 0 {
		*timeout = 8
	}
	if *timeout > maxDeviceTimeoutSeconds {
		return fmt.Errorf("%s timeout_seconds must not exceed %d", c.Backend, maxDeviceTimeoutSeconds)
	}
	return nil
}

func (c *Config) commandTimeout() time.Duration {
	if c.Backend == backendShizuku {
		return time.Duration(c.Shizuku.TimeoutSeconds) * time.Second
	}
	return time.Duration(c.ADB.TimeoutSeconds) * time.Second
}

func (c *Config) address() string {
	return net.JoinHostPort(c.Server.Host, fmt.Sprintf("%d", c.Server.Port))
}
