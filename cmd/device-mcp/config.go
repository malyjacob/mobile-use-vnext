package main

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Config is the private MCP adapter configuration. It binds the adapter to one
// trusted service Agent credential; it never enters Git, is never printed and
// never becomes an MCP tool parameter.
type Config struct {
	Service struct {
		BaseURL    string `json:"base_url"`
		AgentToken string `json:"agent_token"`
	} `json:"service"`
	Transport string `json:"transport"`
	HTTP      struct {
		Listen         string   `json:"listen"`
		Token          string   `json:"token"`
		AllowedOrigins []string `json:"allowed_origins"`
	} `json:"http"`
}

// loadConfig reads the strict private configuration and rejects unsafe values.
func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("read config: the private MCP config is unavailable")
	}
	var cfg Config
	if err := protocol.Decode(data, &cfg); err != nil {
		return nil, errors.New("config: unknown, duplicate or mistyped member")
	}
	if cfg.Transport != "http" {
		return nil, errors.New("config: transport must be http")
	}
	if err := validateService(cfg.Service.BaseURL, cfg.Service.AgentToken); err != nil {
		return nil, err
	}
	if err := validateHTTP(cfg.HTTP.Listen, cfg.HTTP.Token); err != nil {
		return nil, err
	}
	for _, origin := range cfg.HTTP.AllowedOrigins {
		if err := validateOrigin(origin); err != nil {
			return nil, err
		}
	}
	return &cfg, nil
}

// validateService requires a loopback service URL so the Agent credential can
// never be sent to a remote host by configuration mistake.
func validateService(raw, token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("config: service agent_token is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return errors.New("config: service base_url is invalid")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("config: service base_url must use http or https")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("config: service base_url must not carry credentials or query")
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("config: service base_url must target the loopback interface")
	}
	return nil
}

// validateHTTP requires a loopback listener. The HTTP-MCP bearer carries the
// same external access token as the service Agent credential, so equality is
// valid; the internal control token is never accepted here.
func validateHTTP(listen, token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("config: http token is required")
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return errors.New("config: http listen must be host:port")
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("config: http listen must target the loopback interface")
	}
	return nil
}

// validateOrigin accepts only a scheme, host and optional port. The rejected
// value is never echoed: private configuration can contain a mistaken
// credential in an origin-shaped field.
func validateOrigin(origin string) error {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("config: allowed origin is invalid")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("config: allowed origins must use http or https")
	}
	if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return errors.New("config: allowed origin must be scheme://host[:port] only")
	}
	return nil
}
