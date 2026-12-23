package mcp

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	sessionIDHeader       = "Mcp-Session-Id"
	protocolVersionHeader = "Mcp-Protocol-Version"

	// MaxRequestBodyBytes is the explicit request body limit shared by the
	// entry gate and both SDK handlers; it overrides the SDK's 4 MiB default.
	maxRequestBodyBytes = 1 << 20

	// defaultLegacySessionTimeout matches the maximum device-side keepalive
	// lease (120 minutes). Legacy transport sessions live only in memory.
	defaultLegacySessionTimeout = 2 * time.Hour
)

// HTTPConfig configures the private Streamable HTTP entry point. Token is the
// bearer credential required on every request; AllowedOrigins is the exact
// origin allowlist used when a request carries an Origin header. Logger is
// optional and nil-safe.
type HTTPConfig struct {
	Token          string
	AllowedOrigins []string
	SessionTimeout time.Duration
	Logger         *eventlog.Logger
}

// NewHTTPHandler wraps the SDK Streamable HTTP handlers with bearer
// authentication, an exact Origin allowlist, protocol mixing and batching
// gates, and version-based routing. The 2026-07-28 path stays stateless;
// legacy 2025-11-25 and 2025-06-18 sessions use in-memory stateful transport
// sessions with a bounded idle timeout.
func NewHTTPHandler(server *sdk.Server, cfg HTTPConfig) http.Handler {
	allowedOrigins := append([]string(nil), cfg.AllowedOrigins...)
	sessionTimeout := cfg.SessionTimeout
	if sessionTimeout <= 0 {
		sessionTimeout = defaultLegacySessionTimeout
	}
	logger := cfg.Logger
	getServer := func(*http.Request) *sdk.Server { return server }
	stateless := sdk.NewStreamableHTTPHandler(getServer, &sdk.StreamableHTTPOptions{
		Stateless:                    true,
		PropagateRequestCancellation: true,
		MaxRequestBodyBytes:          maxRequestBodyBytes,
	})
	rawStateful := sdk.NewStreamableHTTPHandler(getServer, &sdk.StreamableHTTPOptions{
		Stateless:           false,
		SessionTimeout:      sessionTimeout,
		MaxRequestBodyBytes: maxRequestBodyBytes,
	})
	stateful := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		tw := &sessionTrackingWriter{ResponseWriter: writer}
		rawStateful.ServeHTTP(tw, request)
		status := tw.status
		if !tw.wroteHeader {
			status = http.StatusOK
		}
		pv := normalizeProtocolVersion(request.Header.Get(protocolVersionHeader))
		if request.Method == http.MethodPost && status >= 200 && status < 300 &&
			tw.Header().Get(sessionIDHeader) != "" && request.Header.Get(sessionIDHeader) == "" {
			logger.Event(eventlog.Info, "mcp.session.created",
				eventlog.Str("protocol_version", pv),
				eventlog.Str("state", "created"),
			)
		}
		if request.Method == http.MethodDelete && status >= 200 && status < 300 {
			logger.Event(eventlog.Info, "mcp.session.closed",
				eventlog.Str("reason", "client_delete"),
				eventlog.Str("protocol_version", pv),
			)
		}
	})
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !authorized(request, cfg.Token) {
			writer.Header().Set("WWW-Authenticate", "Bearer")
			logHTTPRejected(logger, http.StatusUnauthorized, "unauthorized", "auth_failed",
				request.Header.Get(protocolVersionHeader))
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		if origin := request.Header.Get("Origin"); origin != "" && !originAllowed(origin, allowedOrigins) {
			logHTTPRejected(logger, http.StatusForbidden, "forbidden", "origin_denied",
				request.Header.Get(protocolVersionHeader))
			http.Error(writer, "forbidden", http.StatusForbidden)
			return
		}
		if _, err := ResultModeFromHeader(request.Header, ResultModeBoth); err != nil {
			logHTTPRejected(logger, http.StatusBadRequest, protocol.CodeInvalidRequest, "invalid_result_mode",
				request.Header.Get(protocolVersionHeader))
			http.Error(writer, "invalid result mode", http.StatusBadRequest)
			return
		}
		routeMCPRequest(writer, request, stateless, stateful, logger)
	})
}

type sessionTrackingWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *sessionTrackingWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *sessionTrackingWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.status = http.StatusOK
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(p)
}

func (w *sessionTrackingWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *sessionTrackingWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func logHTTPRejected(logger *eventlog.Logger, status int, code, reason, rawProtocol string) {
	logger.Event(eventlog.Warn, "mcp.http.rejected",
		eventlog.Str("route", "/mcp"),
		eventlog.Int("http_status", status),
		eventlog.Str("code", code),
		eventlog.Str("reason", reason),
		eventlog.Str("protocol_version", normalizeProtocolVersion(rawProtocol)),
	)
}

// routeMCPRequest applies the fixed priority gates and routes one already
// authenticated request to the stateless or stateful SDK handler.
func routeMCPRequest(writer http.ResponseWriter, request *http.Request,
	stateless, stateful http.Handler, logger *eventlog.Logger) {
	sessionID := request.Header.Get(sessionIDHeader)
	protocolVer := request.Header.Get(protocolVersionHeader)

	// Invalid older protocol headers are rejected by the SDK's header check
	// with the server's supported-version list.
	if protocolVer != "" && protocolVer < protocolVersion && !isLegacyProtocolVersion(protocolVer) {
		stateless.ServeHTTP(writer, request)
		return
	}
	// A session ID belongs to the legacy transport only. Reject the mixture
	// before any session lookup or notification/discover dispatch.
	if sessionID != "" && protocolVer >= protocolVersion {
		logHTTPRejected(logger, http.StatusBadRequest, protocol.CodeInvalidRequest, "session_protocol_conflict", protocolVer)
		http.Error(writer, "Mcp-Session-Id is not supported for protocol version >= 2026-07-28",
			http.StatusBadRequest)
		return
	}

	if sessionID != "" {
		if request.Method == http.MethodPost && protocolVer == "" && isJSONContentType(request) {
			body, ok := peekJSONBody(writer, request, logger)
			if !ok {
				return
			}
			if isBatchBody(body) {
				logHTTPRejected(logger, http.StatusBadRequest, protocol.CodeInvalidRequest, "batch_not_supported", protocolVer)
				http.Error(writer, "JSON-RPC batching is not supported", http.StatusBadRequest)
				return
			}
		}
		stateful.ServeHTTP(writer, request)
		return
	}

	if request.Method == http.MethodPost {
		if protocolVer >= protocolVersion {
			stateless.ServeHTTP(writer, request)
			return
		}
		if !isJSONContentType(request) {
			stateless.ServeHTTP(writer, request)
			return
		}
		body, ok := peekJSONBody(writer, request, logger)
		if !ok {
			return
		}
		if isBatchBody(body) {
			logHTTPRejected(logger, http.StatusBadRequest, protocol.CodeInvalidRequest, "batch_not_supported", protocolVer)
			http.Error(writer, "JSON-RPC batching is not supported", http.StatusBadRequest)
			return
		}
		if isInitializeBody(body) {
			stateful.ServeHTTP(writer, request)
			return
		}
		if isLegacyProtocolVersion(protocolVer) {
			logHTTPRejected(logger, http.StatusBadRequest, protocol.CodeInvalidRequest, "session_required", protocolVer)
			http.Error(writer, "Mcp-Session-Id header is required", http.StatusBadRequest)
			return
		}
		stateless.ServeHTTP(writer, request)
		return
	}

	if (request.Method == http.MethodGet || request.Method == http.MethodDelete) &&
		isLegacyProtocolVersion(protocolVer) {
		stateful.ServeHTTP(writer, request)
		return
	}
	stateless.ServeHTTP(writer, request)
}

func isLegacyProtocolVersion(version string) bool {
	return version == legacyProtocolVersion20251125 || version == legacyProtocolVersion20250618
}

func isJSONContentType(request *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

// peekJSONBody reads at most maxRequestBodyBytes and restores the request body
// for the selected handler. It writes the 413/400 response itself on failure.
func peekJSONBody(writer http.ResponseWriter, request *http.Request, logger *eventlog.Logger) ([]byte, bool) {
	if request.Body == nil {
		return nil, true
	}
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, maxRequestBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			logHTTPRejected(logger, http.StatusRequestEntityTooLarge, "request_too_large", "body_too_large",
				request.Header.Get(protocolVersionHeader))
			http.Error(writer, "request body exceeds 1048576 bytes", http.StatusRequestEntityTooLarge)
		} else {
			logHTTPRejected(logger, http.StatusBadRequest, protocol.CodeInvalidRequest, "body_read_failed",
				request.Header.Get(protocolVersionHeader))
			http.Error(writer, "failed to read request body", http.StatusBadRequest)
		}
		return nil, false
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	return body, true
}

func isBatchBody(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	return len(trimmed) > 0 && trimmed[0] == '['
}

// isInitializeBody decodes the complete JSON document so a trailing second
// payload cannot masquerade as an initialize request.
func isInitializeBody(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] == '[' {
		return false
	}
	var probe struct {
		Method string `json:"method"`
	}
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		return false
	}
	return probe.Method == "initialize"
}

// authorized compares the presented bearer token in constant time. An empty
// configured token never authorizes anyone.
func authorized(request *http.Request, expected string) bool {
	if expected == "" {
		return false
	}
	header := request.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	presented := header[len(prefix):]
	if presented == "" {
		return false
	}
	presentedHash := sha256.Sum256([]byte(presented))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(presentedHash[:], expectedHash[:]) == 1
}

// originAllowed compares exact scheme://host[:port] values, ignoring one or
// more trailing slashes. It never reflects or normalizes a caller origin.
func originAllowed(origin string, allowed []string) bool {
	normalized := strings.TrimRight(origin, "/")
	if normalized == "" {
		return false
	}
	for _, candidate := range allowed {
		if strings.TrimRight(candidate, "/") == normalized {
			return true
		}
	}
	return false
}
