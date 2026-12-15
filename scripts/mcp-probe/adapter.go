package main

import (
	"context"
	json "encoding/json/v2"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	connectTimeout   = 30 * time.Second
	resultModeHeader = "X-Mobile-Use-Result-Mode"

	// compatibilityProtocolVersion is the newest handshake-era protocol
	// version. A client pinned to it takes the legacy initialize handshake
	// instead of server/discover, so the probe can verify that both discovery
	// paths publish the same server instructions.
	compatibilityProtocolVersion  = "2025-11-25"
	legacyProtocolVersion20250618 = "2025-06-18"
	newestProtocolVersion         = "2026-07-28"
)

var (
	// supportedProbeProtocolVersions is the exact live protocol support list the
	// probe expects from server/discover.
	supportedProbeProtocolVersions = []string{
		newestProtocolVersion, compatibilityProtocolVersion, legacyProtocolVersion20250618,
	}
	legacyProbeProtocolVersions = []string{compatibilityProtocolVersion, legacyProtocolVersion20250618}
)

// newMCPClient builds the probe's MCP client identity.
func newMCPClient() *sdk.Client {
	return sdk.NewClient(&sdk.Implementation{
		Name:    "mobile-use-mcp-probe",
		Version: "1",
	}, nil)
}

// compatibilityHTTPInitialize sends one initialize request to the HTTP endpoint
// and terminates the legacy transport session afterwards. The single
// initialize response is the compatibility fact the instructions check needs;
// the full stateful session checks are separate.
func compatibilityHTTPInitialize(cfg *config) func(context.Context) (*sdk.InitializeResult, *checkError) {
	return func(ctx context.Context) (*sdk.InitializeResult, *checkError) {
		endpoint := "http://" + cfg.HTTP.Listen + "/mcp"
		body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{` +
			`"protocolVersion":"` + compatibilityProtocolVersion + `","capabilities":{},` +
			`"clientInfo":{"name":"mobile-use-mcp-probe","version":"1"}}}`
		request, err := http.NewRequestWithContext(ctx, http.MethodPost,
			endpoint, strings.NewReader(body))
		if err != nil {
			return nil, failf("compat_request_invalid")
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		client := &http.Client{
			Transport: &bearerTransport{base: http.DefaultTransport, token: cfg.HTTP.Token},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, failf("compat_request_failed")
		}
		if response.StatusCode != http.StatusOK {
			_ = response.Body.Close()
			return nil, failf("compat_status_unexpected", field("status", strconv.Itoa(response.StatusCode)))
		}
		result, failure := readInitializeResponse(response)
		_ = response.Body.Close()
		if sid := response.Header.Get("Mcp-Session-Id"); sid != "" {
			cleanupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			if deleteRequest, err := http.NewRequestWithContext(cleanupCtx, http.MethodDelete, endpoint, nil); err == nil {
				deleteRequest.Header.Set("Mcp-Protocol-Version", compatibilityProtocolVersion)
				deleteRequest.Header.Set("Mcp-Session-Id", sid)
				if deleteResponse, err := client.Do(deleteRequest); err == nil {
					_ = deleteResponse.Body.Close()
				}
			}
			cancel()
		}
		if failure != nil {
			return nil, failure
		}
		return result, nil
	}
}

// serverDiscoverVersions reads server/discover directly and returns the live
// supported version list. It records only the public version list.
func serverDiscoverVersions(cfg *config) func(context.Context) ([]string, *checkError) {
	return func(ctx context.Context) ([]string, *checkError) {
		endpoint := "http://" + cfg.HTTP.Listen + "/mcp"
		body := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{` +
			`"io.modelcontextprotocol/protocolVersion":"` + newestProtocolVersion + `",` +
			`"io.modelcontextprotocol/clientCapabilities":{}}}}`
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
		if err != nil {
			return nil, failf("discover_request_invalid")
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("Mcp-Protocol-Version", newestProtocolVersion)
		request.Header.Set("Mcp-Method", "server/discover")
		client := &http.Client{
			Transport: &bearerTransport{base: http.DefaultTransport, token: cfg.HTTP.Token},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		response, err := client.Do(request)
		if err != nil {
			return nil, failf("discover_request_failed")
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, failf("discover_status_unexpected", field("status", strconv.Itoa(response.StatusCode)))
		}
		return readDiscoverResponse(response)
	}
}

// initializeResponse is the subset of the JSON-RPC initialize result the probe
// needs. It never carries tools, trees or credentials.
type initializeResponse struct {
	Result *struct {
		ProtocolVersion string `json:"protocolVersion"`
		Instructions    string `json:"instructions"`
	} `json:"result"`
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
}

// discoverResponse is the subset of the JSON-RPC server/discover result the
// probe compares against its build support list.
type discoverResponse struct {
	Result *struct {
		SupportedVersions []string `json:"supportedVersions"`
	} `json:"result"`
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
}

// readInitializeResponse accepts the two legal Streamable HTTP response shapes:
// one JSON document, or an SSE stream whose data line carries the JSON-RPC
// response.
func readInitializeResponse(response *http.Response) (*sdk.InitializeResult, *checkError) {
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, failf("compat_response_unreadable")
	}
	var envelope initializeResponse
	if strings.HasPrefix(strings.TrimSpace(response.Header.Get("Content-Type")), "text/event-stream") {
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &envelope); err != nil {
				return nil, failf("compat_response_invalid")
			}
			break
		}
	} else if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, failf("compat_response_invalid")
	}
	if envelope.Error != nil {
		return nil, failf("compat_response_error", field("code", strconv.Itoa(envelope.Error.Code)))
	}
	if envelope.Result == nil {
		return nil, failf("compat_response_missing")
	}
	return &sdk.InitializeResult{
		ProtocolVersion: envelope.Result.ProtocolVersion,
		Instructions:    envelope.Result.Instructions,
	}, nil
}

// readDiscoverResponse extracts the supportedVersions list from the JSON or
// SSE server/discover response.
func readDiscoverResponse(response *http.Response) ([]string, *checkError) {
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, failf("discover_response_unreadable")
	}
	var envelope discoverResponse
	if strings.HasPrefix(strings.TrimSpace(response.Header.Get("Content-Type")), "text/event-stream") {
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &envelope); err != nil {
				return nil, failf("discover_response_invalid")
			}
			break
		}
	} else if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, failf("discover_response_invalid")
	}
	if envelope.Error != nil {
		return nil, failf("discover_response_error", field("code", strconv.Itoa(envelope.Error.Code)))
	}
	if envelope.Result == nil || envelope.Result.SupportedVersions == nil {
		return nil, failf("discover_response_missing")
	}
	return envelope.Result.SupportedVersions, nil
}

// probeHTTPObservation records redacted HTTP facts only. Raw session IDs and
// credentials are never stored in the observation output.
type probeHTTPObservation struct {
	Method                 string
	Status                 int
	HasSessionID           bool
	SessionMatchesExpected bool
	ProtocolVersionMatches bool
	ResultModeMatches      bool
	IssuedSession          bool
}

// probeRedactedTransport adds the private bearer token and records only
// method, status and session/version/result-mode presence booleans. The
// expected session id is taken from the initialize response header, never from
// an outbound request, and is never rendered.
type probeRedactedTransport struct {
	base         http.RoundTripper
	token        string
	version      string
	resultMode   string
	mu           sync.Mutex
	expectedSID  string
	observations []probeHTTPObservation
}

func (t *probeRedactedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	if t.resultMode != "" {
		clone.Header.Set(resultModeHeader, t.resultMode)
	}
	sessionID := clone.Header.Get("Mcp-Session-Id")
	version := clone.Header.Get("Mcp-Protocol-Version")
	outboundResultMode := clone.Header.Get(resultModeHeader)
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	response, err := base.RoundTrip(clone)
	t.mu.Lock()
	issued := false
	if response != nil {
		if issuedSID := response.Header.Get("Mcp-Session-Id"); issuedSID != "" && t.expectedSID == "" {
			t.expectedSID = issuedSID
			issued = true
		}
	}
	observation := probeHTTPObservation{
		Method:                 clone.Method,
		HasSessionID:           sessionID != "",
		SessionMatchesExpected: sessionID != "" && sessionID == t.expectedSID,
		ProtocolVersionMatches: version == t.version,
		ResultModeMatches:      outboundResultMode == t.resultMode,
		IssuedSession:          issued,
	}
	if response != nil {
		observation.Status = response.StatusCode
	}
	t.observations = append(t.observations, observation)
	t.mu.Unlock()
	return response, err
}

func (t *probeRedactedTransport) snapshot() []probeHTTPObservation {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]probeHTTPObservation(nil), t.observations...)
}

func legacyObservationHeadersMatch(observation probeHTTPObservation) bool {
	return observation.HasSessionID && observation.SessionMatchesExpected &&
		observation.ProtocolVersionMatches && observation.ResultModeMatches
}

func validateLegacyObservationSlice(observations []probeHTTPObservation, start, wantStatus int) *checkError {
	if start >= len(observations) {
		return failf("legacy_request_unobserved")
	}
	for _, observation := range observations[start:] {
		if !legacyObservationHeadersMatch(observation) {
			return failf("legacy_request_headers_mismatch")
		}
		if wantStatus != 0 && observation.Status != wantStatus {
			return failf("legacy_request_status_unexpected", field("status", strconv.Itoa(observation.Status)))
		}
	}
	return nil
}

func wrapProtocolFailure(failure *checkError, version string) *checkError {
	return &checkError{
		reason: failure.reason,
		fields: append([]string{field("protocol", version)}, failure.fields...),
	}
}

// legacyCompatibilityResult carries only safe summary facts for one legacy
// stateful HTTP session verification.
type legacyCompatibilityResult struct {
	ProtocolVersion   string
	InstructionsBytes int
	Tools             int
	DeleteStatus      int
	ReuseStatus       int
}

// compatibilityLegacySession verifies one complete legacy stateful session:
// initialize (negotiated version and instructions), ListTools, status
// CallTool, DELETE 204 and reuse 404, all with redacted observations and no
// command by the client to strip MCP-Protocol-Version.
func compatibilityLegacySession(cfg *config, resultMode string) func(context.Context, string) (*legacyCompatibilityResult, *checkError) {
	return func(ctx context.Context, version string) (*legacyCompatibilityResult, *checkError) {
		endpoint := "http://" + cfg.HTTP.Listen + "/mcp"
		transport := &probeRedactedTransport{
			base: http.DefaultTransport, token: cfg.HTTP.Token,
			version: version, resultMode: resultMode,
		}
		httpClient := &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
		session, err := newMCPClient().Connect(connectCtx, &sdk.StreamableClientTransport{
			Endpoint:             endpoint,
			HTTPClient:           httpClient,
			DisableStandaloneSSE: true,
		}, &sdk.ClientSessionOptions{ProtocolVersion: version})
		cancel()
		if err != nil {
			return nil, failf("legacy_connect_failed", field("protocol", version))
		}
		closeSession := true
		defer func() {
			if closeSession {
				_ = session.Close()
			}
		}()
		initialized := session.InitializeResult()
		if initialized == nil {
			return nil, failf("legacy_initialize_missing", field("protocol", version))
		}
		if initialized.ProtocolVersion != version {
			return nil, failf("legacy_protocol_mismatch", field("expected", version))
		}
		if failure := checkInstructions(initialized); failure != nil {
			return nil, &checkError{
				reason: failure.reason,
				fields: append([]string{field("protocol", version)}, failure.fields...),
			}
		}
		sessionID := session.ID()
		if sessionID == "" {
			return nil, failf("legacy_session_missing", field("protocol", version))
		}
		connectedObservations := transport.snapshot()
		initIndex := -1
		for index, observation := range connectedObservations {
			if observation.IssuedSession {
				if initIndex >= 0 {
					return nil, failf("legacy_session_issuance_ambiguous", field("protocol", version))
				}
				initIndex = index
			}
		}
		if initIndex < 0 {
			return nil, failf("legacy_session_header_missing", field("protocol", version))
		}
		if initIndex+1 >= len(connectedObservations) {
			return nil, failf("legacy_initialized_unobserved", field("protocol", version))
		}
		if failure := validateLegacyObservationSlice(connectedObservations, initIndex+1, 0); failure != nil {
			return nil, wrapProtocolFailure(failure, version)
		}

		beforeList := len(connectedObservations)
		listCtx, listCancel := context.WithTimeout(ctx, connectTimeout)
		tools, err := session.ListTools(listCtx, nil)
		listCancel()
		if err != nil {
			return nil, failf("legacy_tools_list_failed", field("protocol", version))
		}
		if len(tools.Tools) != len(toolNames) {
			return nil, failf("legacy_tool_count_mismatch",
				field("protocol", version), field("count", strconv.Itoa(len(tools.Tools))))
		}
		afterList := transport.snapshot()
		if failure := validateLegacyObservationSlice(afterList, beforeList, http.StatusOK); failure != nil {
			return nil, wrapProtocolFailure(failure, version)
		}
		beforeCall := len(afterList)
		callCtx, callCancel := context.WithTimeout(ctx, connectTimeout)
		statusResult, err := session.CallTool(callCtx, &sdk.CallToolParams{
			Name: "status", Arguments: map[string]any{},
		})
		callCancel()
		if err != nil {
			return nil, failf("legacy_status_call_failed", field("protocol", version))
		}
		if statusResult == nil || statusResult.IsError {
			return nil, failf("legacy_status_call_error", field("protocol", version))
		}
		afterCall := transport.snapshot()
		if failure := validateLegacyObservationSlice(afterCall, beforeCall, http.StatusOK); failure != nil {
			return nil, wrapProtocolFailure(failure, version)
		}
		beforeClose := len(afterCall)
		if err := session.Close(); err != nil {
			return nil, failf("legacy_delete_failed", field("protocol", version))
		}
		closeSession = false
		afterClose := transport.snapshot()
		if len(afterClose) != beforeClose+1 {
			return nil, failf("legacy_delete_observation_count",
				field("protocol", version), field("count", strconv.Itoa(len(afterClose)-beforeClose)))
		}
		deleteObservation := afterClose[beforeClose]
		if deleteObservation.Method != http.MethodDelete {
			return nil, failf("legacy_delete_missing", field("protocol", version))
		}
		if failure := validateLegacyObservationSlice(afterClose, beforeClose, http.StatusNoContent); failure != nil {
			return nil, wrapProtocolFailure(failure, version)
		}
		deleteStatus := deleteObservation.Status

		reuseRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint,
			strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		if err != nil {
			return nil, failf("legacy_reuse_request_invalid", field("protocol", version))
		}
		reuseRequest.Header.Set("Content-Type", "application/json")
		reuseRequest.Header.Set("Accept", "application/json, text/event-stream")
		reuseRequest.Header.Set("Mcp-Session-Id", sessionID)
		reuseRequest.Header.Set("Mcp-Protocol-Version", version)
		reuseResponse, err := httpClient.Do(reuseRequest)
		if err != nil {
			return nil, failf("legacy_reuse_request_failed", field("protocol", version))
		}
		_ = reuseResponse.Body.Close()
		if reuseResponse.StatusCode != http.StatusNotFound {
			return nil, failf("legacy_reuse_unexpected",
				field("protocol", version), field("status", strconv.Itoa(reuseResponse.StatusCode)))
		}
		return &legacyCompatibilityResult{
			ProtocolVersion:   initialized.ProtocolVersion,
			InstructionsBytes: len(initialized.Instructions),
			Tools:             len(tools.Tools),
			DeleteStatus:      deleteStatus,
			ReuseStatus:       reuseResponse.StatusCode,
		}, nil
	}
}

// bearerTransport adds the private MCP credential to every request.
type bearerTransport struct {
	base       http.RoundTripper
	token      string
	resultMode string
}

func (t *bearerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	if t.resultMode != "" {
		clone.Header.Set(resultModeHeader, t.resultMode)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

// connectHTTPAdapter connects the MCP client to the already listening HTTP
// adapter. The endpoint is loopback-only and the private bearer token is added
// by the transport, never by a URL.
func connectHTTPAdapter(ctx context.Context, cfg *config,
	resultMode string) (*sdk.ClientSession, func(), *checkError) {
	endpoint := "http://" + cfg.HTTP.Listen + "/mcp"
	httpClient := &http.Client{
		Transport: &bearerTransport{
			base:       http.DefaultTransport,
			token:      cfg.HTTP.Token,
			resultMode: resultMode,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	transport := &sdk.StreamableClientTransport{
		Endpoint:             endpoint,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
	}
	connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	session, err := newMCPClient().Connect(connectCtx, transport, nil)
	if err != nil {
		return nil, nil, failf("http_connect_failed")
	}
	return session, func() { _ = session.Close() }, nil
}
