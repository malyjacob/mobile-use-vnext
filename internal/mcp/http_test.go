package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
)

// testBearerTransport adds the private bearer credential to every SDK request and
// optionally one fixed Origin header.
type testBearerTransport struct {
	base   http.RoundTripper
	token  string
	origin string
}

func (t *testBearerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	if t.origin != "" {
		clone.Header.Set("Origin", t.origin)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

// testRecordingTransport observes whether any response used the SSE framing while
// delegating all HTTP behavior unchanged.
type testRecordingTransport struct {
	base http.RoundTripper
	mu   sync.Mutex
	sse  bool
}

func (t *testRecordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	response, err := base.RoundTrip(request)
	if err == nil {
		if strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
			t.mu.Lock()
			t.sse = true
			t.mu.Unlock()
		}
	}
	return response, err
}

func (t *testRecordingTransport) sawSSE() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sse
}

func rawTestMCPRequest(t *testing.T, endpoint, token, origin string) *http.Response {
	t.Helper()
	return rawTestMCPRequestWith(t, endpoint, token, origin, nil,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
}

func rawTestMCPRequestWith(t *testing.T, endpoint, token, origin string, resultModes []string, body string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, endpoint+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	for _, resultMode := range resultModes {
		request.Header.Add(ResultModeHeader, resultMode)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("raw request: %v", err)
	}
	return response
}

func rawTestMCPHandlerResponse(t *testing.T, handler http.Handler, token, origin string, resultModes []string, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "http://device-mcp.test/mcp", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	for _, resultMode := range resultModes {
		request.Header.Add(ResultModeHeader, resultMode)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func connectTestStreamable(t *testing.T, endpoint string, transport http.RoundTripper) *sdk.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1"}, nil).
		Connect(ctx, &sdk.StreamableClientTransport{
			Endpoint:   endpoint,
			HTTPClient: &http.Client{Transport: transport},
		}, nil)
	if err != nil {
		cancel()
		t.Fatalf("streamable connect: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		cancel()
	})
	return session
}

func TestHTTPHandlerAuthOriginAndCatalog(t *testing.T) {
	fake := newTestDeviceService(t)
	server := newTestMCPServer(t, fake)
	const allowedOrigin = "https://allowed.example"
	handler := NewHTTPHandler(server, HTTPConfig{
		Token:          "secret-token",
		AllowedOrigins: []string{allowedOrigin + "/"},
	})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	t.Run("missing token", func(t *testing.T) {
		response := rawTestMCPRequest(t, httpServer.URL, "", "")
		defer response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", response.StatusCode)
		}
		if response.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("WWW-Authenticate = %q", response.Header.Get("WWW-Authenticate"))
		}
	})

	t.Run("wrong token", func(t *testing.T) {
		response := rawTestMCPRequest(t, httpServer.URL, "wrong-token", "")
		defer response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", response.StatusCode)
		}
	})

	t.Run("wrong origin", func(t *testing.T) {
		response := rawTestMCPRequest(t, httpServer.URL, "secret-token", "https://evil.example")
		defer response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", response.StatusCode)
		}
	})

	t.Run("allowed origin and 2026-07-28", func(t *testing.T) {
		recorder := &testRecordingTransport{}
		transport := &testBearerTransport{
			base:   recorder,
			token:  "secret-token",
			origin: allowedOrigin,
		}
		session := connectTestStreamable(t, httpServer.URL, transport)
		if version := session.InitializeResult().ProtocolVersion; version != protocolVersion {
			t.Fatalf("negotiated protocol = %q, want %q", version, protocolVersion)
		}
		ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		defer cancel()
		tools, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatalf("ListTools: %v", err)
		}
		if len(tools.Tools) != len(toolCatalog) {
			t.Fatalf("tools over HTTP = %d, want %d", len(tools.Tools), len(toolCatalog))
		}
		if !recorder.sawSSE() {
			t.Fatal("Streamable HTTP responses were not SSE-framed")
		}
	})
}

func TestHTTPResultModeHeader(t *testing.T) {
	fake := newTestDeviceService(t)
	server := newTestMCPServer(t, fake)
	handler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token"})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	for _, mode := range []string{"both", "text", "structured"} {
		mode := mode
		t.Run("accepts/"+mode, func(t *testing.T) {
			response := rawTestMCPRequestWith(t, httpServer.URL, "secret-token", "", []string{mode},
				`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
			defer response.Body.Close()
			if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
				t.Fatalf("status = %d, want 2xx", response.StatusCode)
			}
		})
	}

	t.Run("absent", func(t *testing.T) {
		response := rawTestMCPRequest(t, httpServer.URL, "secret-token", "")
		defer response.Body.Close()
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			t.Fatalf("status = %d, want 2xx", response.StatusCode)
		}
	})

	for _, test := range []struct {
		name   string
		values []string
	}{
		{name: "empty", values: []string{""}},
		{name: "multiple", values: []string{"text", "structured"}},
		{name: "comma", values: []string{"text,structured"}},
		{name: "invalid", values: []string{"legacy"}},
	} {
		test := test
		t.Run("rejects/"+test.name, func(t *testing.T) {
			response := rawTestMCPRequestWith(t, httpServer.URL, "secret-token", "", test.values,
				`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
			defer response.Body.Close()
			if response.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", response.StatusCode)
			}
		})
	}
}

func TestHTTPResultModeRejectedBeforeToolExecution(t *testing.T) {
	fake := newTestDeviceService(t)
	server := newTestMCPServer(t, fake)
	handler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token"})

	toolCall := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"status","arguments":{}}}`
	tests := []struct {
		name   string
		values []string
	}{
		{name: "empty", values: []string{""}},
		{name: "multiple", values: []string{"text", "structured"}},
		{name: "comma", values: []string{"text,structured"}},
		{name: "leading whitespace", values: []string{" text"}},
		{name: "trailing whitespace", values: []string{"text "}},
		{name: "invalid", values: []string{"legacy"}},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			before := fake.totalRequests()
			response := rawTestMCPHandlerResponse(t, handler, "secret-token", "", test.values, toolCall)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", response.Code)
			}
			if after := fake.totalRequests(); after != before {
				t.Fatalf("device service requests = %d, want %d", after, before)
			}
		})
	}
}

func TestHTTPResultModePerRequestAndSecurityOrder(t *testing.T) {
	fake := newTestDeviceService(t)
	server := newTestMCPServer(t, fake)
	const allowedOrigin = "https://allowed.example"
	handler := NewHTTPHandler(server, HTTPConfig{
		Token:          "secret-token",
		AllowedOrigins: []string{allowedOrigin},
	})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	invalid := rawTestMCPHandlerResponse(t, handler, "secret-token", "", []string{"text "},
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid-mode status = %d, want 400", invalid.Code)
	}

	valid := rawTestMCPRequestWith(t, httpServer.URL, "secret-token", "", []string{"structured"},
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if valid.StatusCode < http.StatusOK || valid.StatusCode >= http.StatusMultipleChoices {
		valid.Body.Close()
		t.Fatalf("follow-up status = %d, want 2xx", valid.StatusCode)
	}
	valid.Body.Close()

	missingToken := rawTestMCPHandlerResponse(t, handler, "", "", []string{"text "},
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`)
	if missingToken.Code != http.StatusUnauthorized {
		t.Fatalf("missing-token status = %d, want 401", missingToken.Code)
	}

	wrongOrigin := rawTestMCPHandlerResponse(t, handler, "secret-token", "https://evil.example", []string{"text "},
		`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{}}`)
	if wrongOrigin.Code != http.StatusForbidden {
		t.Fatalf("wrong-origin status = %d, want 403", wrongOrigin.Code)
	}
}

func TestHTTPSSECancellationEndsOperation(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("act", fake.blockTestUntilStopped)
	fake.setHandler("end", testEndHandler())
	server := newTestMCPServer(t, fake)
	handler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token"})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	recorder := &testRecordingTransport{}
	session := connectTestStreamable(t, httpServer.URL, &testBearerTransport{
		base:  recorder,
		token: "secret-token",
	})
	listCtx, listCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	tools, err := session.ListTools(listCtx, nil)
	listCancel()
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools.Tools) != len(toolCatalog) {
		t.Fatalf("tools over HTTP = %d", len(tools.Tools))
	}

	ctx, cancel := context.WithCancel(context.Background())
	callDone := make(chan error, 1)
	go func() {
		_, err := session.CallTool(ctx, &sdk.CallToolParams{
			Name: "act",
			Arguments: map[string]any{
				"reference": "O1",
				"kind":      "key", "key": "BACK",
			},
		})
		callDone <- err
	}()
	actRequests := fake.waitFor(t, "act", 1, mcpTestTimeout)
	operation := actRequests[0].OperationID
	cancel()

	endRequests := fake.waitFor(t, "end", 1, mcpTestTimeout)
	select {
	case err := <-callDone:
		if err == nil {
			t.Fatal("cancelled HTTP call returned no error")
		}
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled HTTP call did not return")
	}
	if len(fake.requestsFor("act")) != 1 {
		t.Fatal("cancelled act was dispatched more than once")
	}
	if !strings.Contains(endRequests[0].Body, operation) {
		t.Fatalf("end body %s does not reference %s", endRequests[0].Body, operation)
	}
	if !strings.Contains(endRequests[0].Body, `"allow_borrowed":true`) {
		t.Fatalf("cancellation end body lacks allow_borrowed: %s", endRequests[0].Body)
	}
	if !recorder.sawSSE() {
		t.Fatal("cancellation test did not use an SSE response")
	}
}

// ---------------------------------------------------------------------------
// Multi-version HTTP entry tests.

type httpTransportObservation struct {
	Method                 string
	Status                 int
	HasSessionID           bool
	SessionMatchesExpected bool
	ProtocolVersionMatches bool
	ResultModeMatches      bool
	IssuedSession          bool
}

// redactedHTTPTransport adds the bearer token and records only non-secret
// request facts. Raw session IDs and credentials are never stored in the
// observation list; the expected session id comes from the initialize response.
type redactedHTTPTransport struct {
	base         http.RoundTripper
	token        string
	version      string
	resultMode   string
	mu           sync.Mutex
	expectedSID  string
	observations []httpTransportObservation
}

func (t *redactedHTTPTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	if t.resultMode != "" {
		clone.Header.Set(ResultModeHeader, t.resultMode)
	}
	sessionID := clone.Header.Get(sessionIDHeader)
	version := clone.Header.Get(protocolVersionHeader)
	outboundResultMode := clone.Header.Get(ResultModeHeader)
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	response, err := base.RoundTrip(clone)
	t.mu.Lock()
	issued := false
	if response != nil {
		if issuedSID := response.Header.Get(sessionIDHeader); issuedSID != "" && t.expectedSID == "" {
			t.expectedSID = issuedSID
			issued = true
		}
	}
	observation := httpTransportObservation{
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

func (t *redactedHTTPTransport) snapshot() []httpTransportObservation {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]httpTransportObservation(nil), t.observations...)
}

func legacyTestObservationValid(observation httpTransportObservation) bool {
	return observation.HasSessionID && observation.SessionMatchesExpected &&
		observation.ProtocolVersionMatches && observation.ResultModeMatches
}

func validateTestLegacyObservations(observations []httpTransportObservation, start, wantStatus int) error {
	if start >= len(observations) {
		return errors.New("legacy_request_unobserved")
	}
	for _, observation := range observations[start:] {
		if !legacyTestObservationValid(observation) {
			return errors.New("legacy_request_headers_mismatch")
		}
		if wantStatus != 0 && observation.Status != wantStatus {
			return fmt.Errorf("legacy_request_status_unexpected: %d", observation.Status)
		}
	}
	return nil
}

func connectTestStreamableVersion(t *testing.T, endpoint string, transport *redactedHTTPTransport,
	version string, disableStandaloneSSE bool) (*sdk.ClientSession, error) {
	t.Helper()
	connectCtx, connectCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer connectCancel()
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1"}, nil).
		Connect(connectCtx, &sdk.StreamableClientTransport{
			Endpoint:             endpoint + "/mcp",
			HTTPClient:           &http.Client{Transport: transport},
			DisableStandaloneSSE: disableStandaloneSSE,
		}, &sdk.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() {
		_ = session.Close()
	})
	return session, nil
}

func newRawMCPRequest(t *testing.T, ctx context.Context, method, endpoint, token string,
	headers map[string]string, body string) *http.Request {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint+"/mcp", reader)
	if err != nil {
		t.Fatalf("new raw request: %v", err)
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	return request
}

func doRawMCP(t *testing.T, ctx context.Context, method, endpoint, token string,
	headers map[string]string, body string) *http.Response {
	t.Helper()
	response, err := http.DefaultClient.Do(newRawMCPRequest(t, ctx, method, endpoint, token, headers, body))
	if err != nil {
		t.Fatalf("raw %s %s: %v", method, endpoint, err)
	}
	return response
}

func doRawMCPHandler(t *testing.T, handler http.Handler, method string,
	headers map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, "http://device-mcp.test/mcp", reader)
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
	}
	request.Header.Set("Authorization", "Bearer secret-token")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

type rawJSONRPCResult struct {
	Result *struct {
		ProtocolVersion   string           `json:"protocolVersion"`
		Instructions      string           `json:"instructions"`
		SupportedVersions []string         `json:"supportedVersions"`
		Content           []map[string]any `json:"content"`
		StructuredContent map[string]any   `json:"structuredContent"`
		IsError           bool             `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func parseRawMCPJSON(t *testing.T, response *http.Response) rawJSONRPCResult {
	t.Helper()
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		t.Fatalf("read raw response: %v", err)
	}
	return parseRawMCPBody(t, response.Header.Get("Content-Type"), string(body))
}

func parseRawMCPBody(t *testing.T, contentType, body string) rawJSONRPCResult {
	t.Helper()
	payload := strings.TrimSpace(body)
	if strings.HasPrefix(contentType, "text/event-stream") {
		payload = ""
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if strings.HasPrefix(line, "data: ") {
				payload = strings.TrimPrefix(line, "data: ")
				break
			}
		}
	}
	if payload == "" {
		t.Fatalf("raw response has no JSON-RPC payload: %q", body)
	}
	var decoded rawJSONRPCResult
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatalf("decode raw response %q: %v", payload, err)
	}
	return decoded
}

func countMCPSessions(server *sdk.Server) int {
	count := 0
	for range server.Sessions() {
		count++
	}
	return count
}

func statusResultHandler() func(http.ResponseWriter, *http.Request, string) {
	return func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, `{"operation_state":"not_seen","can_start":true}`)
	}
}

func actExecutedHandler() func(http.ResponseWriter, *http.Request, string) {
	return func(writer http.ResponseWriter, request *http.Request, body string) {
		operation := request.Header.Get("X-Mobile-Use-Operation")
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed","phase":"completed",`+
				`"target_reference":"O1","observation":{"status":"complete","id":"O2",`+
				`"origin":%q,"revision":2}}`, operation, operation))
	}
}

// TestLegacyProtocolsReverseControlNarrowServer proves that a server narrowed
// to 2026-07-28 only cannot complete a legacy client session, while
// TestHTTPProtocolVersionsFullLoop proves the three-version server can.
func TestLegacyProtocolsReverseControlNarrowServer(t *testing.T) {
	narrow := sdk.NewServer(&sdk.Implementation{Name: "narrow", Version: "1"},
		&sdk.ServerOptions{SupportedProtocolVersions: []string{protocolVersion}})
	httpServer := httptest.NewServer(NewHTTPHandler(narrow, HTTPConfig{Token: "secret-token"}))
	t.Cleanup(httpServer.Close)
	for _, version := range []string{legacyProtocolVersion20251125, legacyProtocolVersion20250618} {
		version := version
		t.Run(version, func(t *testing.T) {
			transport := &redactedHTTPTransport{token: "secret-token", version: version}
			session, err := connectTestStreamableVersion(t, httpServer.URL, transport, version, true)
			if err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_, err = session.ListTools(ctx, nil)
				cancel()
				_ = session.Close()
			}
			if err == nil {
				t.Fatalf("narrow single-version server accepted legacy session %s", version)
			}
		})
	}
}

// TestHTTPProtocolVersionsFullLoop covers the three supported protocol
// versions over a real httptest.Server, including redacted HTTP observations,
// legacy session headers, DELETE 204 and reuse 404.
func TestHTTPProtocolVersionsFullLoop(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("status", statusResultHandler())
	fake.setHandler("act", actExecutedHandler())
	server := newTestMCPServer(t, fake)
	httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
	t.Cleanup(httpServer.Close)

	t.Run("2026-07-28 discover and stateless session", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		defer cancel()
		discoverBody := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":` +
			`{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
			`"io.modelcontextprotocol/clientCapabilities":{}}}}`
		response := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			"Mcp-Protocol-Version": protocolVersion,
			"Mcp-Method":           "server/discover",
		}, discoverBody)
		if response.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			t.Fatalf("discover status = %d: %s", response.StatusCode, body)
		}
		if sid := response.Header.Get(sessionIDHeader); sid != "" {
			response.Body.Close()
			t.Fatal("stateless server/discover returned a session id")
		}
		decoded := parseRawMCPJSON(t, response)
		if decoded.Result == nil || strings.Join(decoded.Result.SupportedVersions, ",") !=
			strings.Join(supportedProtocolVersions, ",") {
			t.Fatalf("supported versions = %#v, want %#v", decoded.Result, supportedProtocolVersions)
		}

		transport := &redactedHTTPTransport{token: "secret-token", version: protocolVersion, resultMode: "structured"}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, protocolVersion, true)
		if err != nil {
			t.Fatalf("modern connect: %v", err)
		}
		if session.ID() != "" {
			t.Fatal("modern session unexpectedly has an Mcp-Session-Id")
		}
		if version := session.InitializeResult().ProtocolVersion; version != protocolVersion {
			t.Fatalf("negotiated version = %q", version)
		}
		listCtx, listCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		tools, err := session.ListTools(listCtx, nil)
		listCancel()
		if err != nil || len(tools.Tools) != len(toolCatalog) {
			t.Fatalf("modern ListTools = %v, %v", len(tools.Tools), err)
		}
		status := callTestTool(t, session, "status", map[string]any{})
		if status.IsError || status.StructuredContent == nil {
			t.Fatalf("modern status result = %+v", status)
		}
		act := callTestTool(t, session, "act", map[string]any{
			"reference": "O1", "kind": "key", "key": "BACK",
		})
		if act.IsError {
			t.Fatal("modern act failed")
		}
		for _, observation := range transport.snapshot() {
			if observation.HasSessionID {
				t.Fatalf("modern path sent Mcp-Session-Id: %+v", observation)
			}
		}
	})

	for _, version := range []string{legacyProtocolVersion20251125, legacyProtocolVersion20250618} {
		version := version
		t.Run(version, func(t *testing.T) {
			transport := &redactedHTTPTransport{token: "secret-token", version: version, resultMode: "structured"}
			session, err := connectTestStreamableVersion(t, httpServer.URL, transport, version, true)
			if err != nil {
				t.Fatalf("legacy connect %s: %v", version, err)
			}
			sid := session.ID()
			if sid == "" {
				t.Fatal("legacy initialize returned no Mcp-Session-Id")
			}
			if result := session.InitializeResult(); result.ProtocolVersion != version {
				t.Fatalf("negotiated protocol = %q, want %q", result.ProtocolVersion, version)
			} else if result.Instructions != ServerInstructions() {
				t.Fatalf("legacy instructions differ from source")
			}
			connected := transport.snapshot()
			initIndex := -1
			for index, observation := range connected {
				if observation.IssuedSession {
					if initIndex >= 0 {
						t.Fatal("multiple session-issuing responses observed")
					}
					initIndex = index
				}
			}
			if initIndex < 0 || initIndex+1 >= len(connected) {
				t.Fatalf("legacy initialize/session issuance not observed: %+v", connected)
			}
			if err := validateTestLegacyObservations(connected, initIndex+1, 0); err != nil {
				t.Fatalf("legacy connect requests carried incomplete headers: %v", err)
			}
			beforeList := len(connected)
			listCtx, listCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
			tools, err := session.ListTools(listCtx, nil)
			listCancel()
			if err != nil || len(tools.Tools) != len(toolCatalog) {
				t.Fatalf("legacy ListTools = %v, %v", len(tools.Tools), err)
			}
			afterList := transport.snapshot()
			if err := validateTestLegacyObservations(afterList, beforeList, http.StatusOK); err != nil {
				t.Fatalf("legacy ListTools request headers/status: %v", err)
			}
			beforeStatus := len(afterList)
			status := callTestTool(t, session, "status", map[string]any{})
			if status.IsError || status.StructuredContent == nil {
				t.Fatalf("legacy status result = %+v", status)
			}
			afterStatus := transport.snapshot()
			if err := validateTestLegacyObservations(afterStatus, beforeStatus, http.StatusOK); err != nil {
				t.Fatalf("legacy status request headers/status: %v", err)
			}
			beforeAct := len(afterStatus)
			act := callTestTool(t, session, "act", map[string]any{
				"reference": "O1", "kind": "key", "key": "BACK",
			})
			if act.IsError {
				t.Fatal("legacy act failed")
			}
			afterAct := transport.snapshot()
			if err := validateTestLegacyObservations(afterAct, beforeAct, http.StatusOK); err != nil {
				t.Fatalf("legacy act request headers/status: %v", err)
			}
			beforeClose := len(afterAct)
			if err := session.Close(); err != nil {
				t.Fatalf("legacy close: %v", err)
			}
			observations := transport.snapshot()
			if len(observations) != beforeClose+1 {
				t.Fatalf("legacy close observations = %d, want 1", len(observations)-beforeClose)
			}
			if observations[beforeClose].Method != http.MethodDelete {
				t.Fatalf("legacy close method = %q, want DELETE", observations[beforeClose].Method)
			}
			if err := validateTestLegacyObservations(observations, beforeClose, http.StatusNoContent); err != nil {
				t.Fatalf("legacy DELETE request headers/status: %v", err)
			}
			rendered := fmt.Sprintf("%+v", observations)
			if strings.Contains(rendered, "secret-token") || strings.Contains(rendered, sid) {
				t.Fatal("redacted observations contained a credential or raw session id")
			}
			reuseCtx, reuseCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
			defer reuseCancel()
			reuse := doRawMCP(t, reuseCtx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
				sessionIDHeader:       sid,
				protocolVersionHeader: version,
			}, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
			reuse.Body.Close()
			if reuse.StatusCode != http.StatusNotFound {
				t.Fatalf("reused deleted session status = %d, want 404", reuse.StatusCode)
			}
		})
	}
}

// TestHTTPLegacyGetSSEAndDelete proves GET opens a hanging standalone SSE
// stream for a legacy session and DELETE terminates it with 204.
func TestHTTPLegacyGetSSEAndDelete(t *testing.T) {
	fake := newTestDeviceService(t)
	server := newTestMCPServer(t, fake)
	httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer cancel()
	initialize := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", nil,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",`+
			`"capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	sid := initialize.Header.Get(sessionIDHeader)
	initialize.Body.Close()
	if initialize.StatusCode != http.StatusOK || sid == "" {
		t.Fatalf("initialize status=%d sid_present=%v", initialize.StatusCode, sid != "")
	}

	streamCtx, streamCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer streamCancel()
	streamRequest := newRawMCPRequest(t, streamCtx, http.MethodGet, httpServer.URL, "secret-token", map[string]string{
		"Accept":              "text/event-stream",
		sessionIDHeader:       sid,
		protocolVersionHeader: legacyProtocolVersion20251125,
	}, "")
	streamResponse, err := http.DefaultClient.Do(streamRequest)
	if err != nil {
		t.Fatalf("GET SSE: %v", err)
	}
	defer func() {
		streamResponse.Body.Close()
		streamCancel()
	}()
	if streamResponse.StatusCode != http.StatusOK ||
		!strings.HasPrefix(streamResponse.Header.Get("Content-Type"), "text/event-stream") {
		streamResponse.Body.Close()
		t.Fatalf("GET SSE status=%d content_type=%q", streamResponse.StatusCode,
			streamResponse.Header.Get("Content-Type"))
	}
	streamClosed := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, streamResponse.Body)
		streamClosed <- err
	}()

	deleteResponse := doRawMCP(t, ctx, http.MethodDelete, httpServer.URL, "secret-token", map[string]string{
		sessionIDHeader:       sid,
		protocolVersionHeader: legacyProtocolVersion20251125,
	}, "")
	deleteResponse.Body.Close()
	if deleteResponse.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204", deleteResponse.StatusCode)
	}
	select {
	case err := <-streamClosed:
		if err != nil {
			t.Fatalf("DELETE closed SSE with error instead of clean EOF: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("DELETE did not close the hanging legacy SSE stream")
	}
}

// TestHTTPProtocolMixGates covers H1: a valid legacy session id may never be
// mixed with >= 2026-07-28 protocol headers or metadata, including raw
// notifications and server/discover.
func TestHTTPProtocolMixGates(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("end", testEndHandler())
	release := make(chan struct{})
	var releaseOnce sync.Once
	openRelease := func() { releaseOnce.Do(func() { close(release) }) }
	defer openRelease()
	entered := make(chan string, 1)
	canceled := make(chan string, 1)
	fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
		operation := request.Header.Get("X-Mobile-Use-Operation")
		entered <- operation
		select {
		case <-release:
			writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"executed","phase":"completed",`+
					`"target_reference":"O1","observation":{"status":"complete","id":"O2",`+
					`"origin":%q,"revision":2}}`, operation, operation))
		case <-request.Context().Done():
			canceled <- operation
		case <-fake.stop:
		}
	})
	server := newTestMCPServer(t, fake)
	handler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token"})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
	session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
	if err != nil {
		t.Fatalf("legacy connect: %v", err)
	}
	sid := session.ID()
	if sid == "" {
		t.Fatal("legacy session has no session id")
	}

	ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer cancel()
	actRequest := newRawMCPRequest(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
		sessionIDHeader:       sid,
		protocolVersionHeader: legacyProtocolVersion20251125,
	}, `{"jsonrpc":"2.0","id":77,"method":"tools/call","params":{"name":"act","arguments":`+
		`{"reference":"O1","kind":"key","key":"BACK"}}}`)
	type rawOutcome struct {
		response *http.Response
		err      error
	}
	actDone := make(chan rawOutcome, 1)
	go func() {
		response, err := http.DefaultClient.Do(actRequest)
		actDone <- rawOutcome{response: response, err: err}
	}()
	var operation string
	select {
	case operation = <-entered:
	case <-time.After(mcpTestTimeout):
		t.Fatal("in-flight act did not reach the device service")
	}
	if operation == "" {
		t.Fatal("in-flight act has no operation id")
	}

	newHeaders := map[string]string{
		sessionIDHeader:       sid,
		protocolVersionHeader: protocolVersion,
	}
	checkBadRequest := func(name string, response *http.Response) {
		t.Helper()
		response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", name, response.StatusCode)
		}
	}
	checkBadRequest("mixed tools/call", doRawMCP(t, ctx, http.MethodPost, httpServer.URL,
		"secret-token", newHeaders,
		`{"jsonrpc":"2.0","id":100,"method":"tools/call","params":{"name":"status","arguments":{}}}`))
	checkBadRequest("mixed notifications/cancelled", doRawMCP(t, ctx, http.MethodPost, httpServer.URL,
		"secret-token", newHeaders,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":77,"reason":"mix"}}`))
	checkBadRequest("mixed server/discover", doRawMCP(t, ctx, http.MethodPost, httpServer.URL,
		"secret-token", newHeaders,
		`{"jsonrpc":"2.0","id":101,"method":"server/discover","params":{"_meta":`+
			`{"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
			`"io.modelcontextprotocol/clientCapabilities":{}}}}`))
	checkBadRequest("mixed GET", doRawMCP(t, ctx, http.MethodGet, httpServer.URL, "secret-token",
		map[string]string{
			"Accept":              "text/event-stream",
			sessionIDHeader:       sid,
			protocolVersionHeader: protocolVersion,
		}, ""))
	checkBadRequest("mixed DELETE", doRawMCP(t, ctx, http.MethodDelete, httpServer.URL,
		"secret-token", newHeaders, ""))

	metaHeaders := map[string]string{sessionIDHeader: sid}
	metaCall := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", metaHeaders,
		`{"jsonrpc":"2.0","id":102,"method":"tools/call","params":{"_meta":`+
			`{"io.modelcontextprotocol/protocolVersion":"2026-07-28",`+
			`"io.modelcontextprotocol/clientCapabilities":{}},"name":"status","arguments":{}}}`)
	if metaCall.StatusCode != http.StatusBadRequest {
		metaCall.Body.Close()
		t.Fatalf("meta call status = %d, want 400", metaCall.StatusCode)
	}
	metaDecoded := parseRawMCPJSON(t, metaCall)
	if metaDecoded.Error == nil ||
		(metaDecoded.Error.Code != sdk.CodeUnsupportedProtocolVersion && metaDecoded.Error.Code != sdk.CodeHeaderMismatch) {
		t.Fatalf("meta call error = %#v", metaDecoded.Error)
	}
	metaNotify := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", metaHeaders,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"_meta":`+
			`{"io.modelcontextprotocol/protocolVersion":"2026-07-28"},`+
			`"requestId":77,"reason":"meta"}}`)
	metaNotify.Body.Close()
	if metaNotify.StatusCode != http.StatusBadRequest {
		t.Fatalf("meta notification status = %d, want 400", metaNotify.StatusCode)
	}

	select {
	case canceledOperation := <-canceled:
		t.Fatalf("mixed request cancelled in-flight act %s", canceledOperation)
	case <-time.After(100 * time.Millisecond):
	}
	if got := fake.requestCount("end"); got != 0 {
		t.Fatalf("mixed requests issued %d end call(s)", got)
	}
	openRelease()
	select {
	case outcome := <-actDone:
		if outcome.err != nil {
			t.Fatalf("act response failed: %v", outcome.err)
		}
		defer outcome.response.Body.Close()
		if outcome.response.StatusCode != http.StatusOK {
			t.Fatalf("act status = %d", outcome.response.StatusCode)
		}
		decoded := parseRawMCPJSON(t, outcome.response)
		if decoded.Result == nil || decoded.Result.IsError {
			t.Fatalf("act result = %#v", decoded)
		}
	case <-time.After(mcpTestTimeout):
		t.Fatal("in-flight act did not return after release")
	}
	if got := fake.requestCount("end"); got != 0 {
		t.Fatalf("released act issued %d end call(s)", got)
	}
	listCtx, listCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	tools, err := session.ListTools(listCtx, nil)
	listCancel()
	if err != nil || len(tools.Tools) != len(toolCatalog) {
		t.Fatalf("legacy session unusable after mixed requests: %v", err)
	}
}

// TestHTTPBatchRequestsRejected covers H2: all JSON-RPC batch forms are
// rejected with zero tool dispatch and zero new persistent sessions.
func TestHTTPBatchRequestsRejected(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("status", statusResultHandler())
	server := newTestMCPServer(t, fake)
	handler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token"})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",` +
		`"capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	statusCall := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"status","arguments":{}}}`
	batchStatus := `[` + statusCall + `]`
	batchInitialize := `[` + initialize + `]`
	batchInitializeCall := `[` + initialize + `,` + statusCall + `]`
	if got := countMCPSessions(server); got != 0 {
		t.Fatalf("baseline sessions = %d, want 0", got)
	}
	for _, test := range []struct {
		name    string
		headers map[string]string
		body    string
	}{
		{name: "no sid no version initialize batch", headers: nil, body: batchInitialize},
		{name: "no sid no version initialize call batch", headers: nil, body: batchInitializeCall},
		{name: "no sid explicit legacy initialize batch",
			headers: map[string]string{protocolVersionHeader: legacyProtocolVersion20251125}, body: batchInitialize},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			recorder := doRawMCPHandler(t, handler, http.MethodPost, test.headers, test.body)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", recorder.Code, recorder.Body.String())
			}
			if got := countMCPSessions(server); got != 0 {
				t.Fatalf("sessions after rejected batch = %d, want 0", got)
			}
		})
	}

	transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
	session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
	if err != nil {
		t.Fatalf("legacy connect: %v", err)
	}
	sid := session.ID()
	if got := countMCPSessions(server); got != 1 {
		t.Fatalf("sessions after initialize = %d, want 1", got)
	}
	for _, test := range []struct {
		name    string
		headers map[string]string
		body    string
	}{
		{name: "existing session no version batch",
			headers: map[string]string{sessionIDHeader: sid}, body: batchStatus},
		{name: "existing session explicit legacy batch",
			headers: map[string]string{
				sessionIDHeader:       sid,
				protocolVersionHeader: legacyProtocolVersion20251125,
			}, body: batchStatus},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			recorder := doRawMCPHandler(t, handler, http.MethodPost, test.headers, test.body)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", recorder.Code, recorder.Body.String())
			}
			if got := countMCPSessions(server); got != 1 {
				t.Fatalf("sessions after rejected existing-session batch = %d, want 1", got)
			}
		})
	}

	missing := doRawMCPHandler(t, handler, http.MethodPost, map[string]string{
		sessionIDHeader:       "missing-session-id",
		protocolVersionHeader: legacyProtocolVersion20251125,
	}, batchStatus)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("unknown session batch status = %d, want 404", missing.Code)
	}
	if got := countMCPSessions(server); got != 1 {
		t.Fatalf("sessions after unknown-session batch = %d, want 1", got)
	}
	if got := fake.totalRequests(); got != 0 {
		t.Fatalf("batch requests dispatched %d service request(s)", got)
	}
	listCtx, listCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	tools, err := session.ListTools(listCtx, nil)
	listCancel()
	if err != nil || len(tools.Tools) != len(toolCatalog) {
		t.Fatalf("existing legacy session unusable after batches: %v", err)
	}
}

type asyncHTTPOutcome struct {
	response *http.Response
	err      error
}

func startRawMCPAsync(request *http.Request) <-chan asyncHTTPOutcome {
	done := make(chan asyncHTTPOutcome, 1)
	go func() {
		response, err := http.DefaultClient.Do(request)
		done <- asyncHTTPOutcome{response: response, err: err}
	}()
	return done
}

func rawToolCallBody(id int, tool, arguments string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`,
		id, tool, arguments)
}

func cancelNotificationBody(id int) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%d,"reason":"test"}}`, id)
}

func structuredErrorCode(t *testing.T, result rawJSONRPCResult) string {
	t.Helper()
	if result.Result == nil {
		t.Fatalf("missing tool result: %#v", result)
	}
	object, _ := result.Result.StructuredContent["error"].(map[string]any)
	code, _ := object["code"].(string)
	return code
}

func structuredCancellationDetail(t *testing.T, result rawJSONRPCResult) bool {
	t.Helper()
	object, _ := result.Result.StructuredContent["error"].(map[string]any)
	details, _ := object["details"].(map[string]any)
	cancelled, _ := details["mcp.cancelled"].(bool)
	if _, ok := details["mcp.cancellation"].(string); !ok {
		t.Fatalf("cancellation details missing mcp.cancellation: %#v", object)
	}
	return cancelled
}

// TestHTTPLegacyCancellationIsolation covers M3: two legacy sessions using the
// same JSON-RPC request id stay isolated; cancelling one only affects its own
// handler and issues one bounded end for its own operation.
func TestHTTPLegacyCancellationIsolation(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("end", testEndHandler())
	type blockedAct struct {
		operation string
		release   chan struct{}
	}
	entered := make(chan blockedAct, 4)
	finished := make(chan string, 4)
	fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
		operation := request.Header.Get("X-Mobile-Use-Operation")
		release := make(chan struct{})
		entered <- blockedAct{operation: operation, release: release}
		select {
		case <-release:
			writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"executed","phase":"completed",`+
					`"target_reference":"O1","observation":{"status":"complete","id":"O2",`+
					`"origin":%q,"revision":2}}`, operation, operation))
			finished <- operation + ":executed"
		case <-request.Context().Done():
			finished <- operation + ":cancelled"
		case <-fake.stop:
		}
	})
	server := newTestMCPServer(t, fake)
	httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
	t.Cleanup(httpServer.Close)

	versions := []string{legacyProtocolVersion20251125, legacyProtocolVersion20250618}
	sessions := make([]*sdk.ClientSession, len(versions))
	sids := make([]string, len(versions))
	for index, version := range versions {
		transport := &redactedHTTPTransport{token: "secret-token", version: version}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, version, true)
		if err != nil {
			t.Fatalf("connect %s: %v", version, err)
		}
		sessions[index] = session
		sids[index] = session.ID()
		if sids[index] == "" {
			t.Fatalf("session %s has no id", version)
		}
	}

	const requestID = 42
	actCtx, actCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer actCancel()
	startCall := func(index int) <-chan asyncHTTPOutcome {
		request := newRawMCPRequest(t, actCtx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       sids[index],
			protocolVersionHeader: versions[index],
		}, rawToolCallBody(requestID, "act",
			`{"reference":"O1","kind":"key","key":"BACK"}`))
		return startRawMCPAsync(request)
	}
	callA := startCall(0)
	var actA blockedAct
	select {
	case actA = <-entered:
	case <-time.After(mcpTestTimeout):
		t.Fatal("session A act did not reach the device service")
	}
	if actA.operation == "" {
		t.Fatal("session A act has no operation id")
	}
	callB := startCall(1)
	var actB blockedAct
	select {
	case actB = <-entered:
	case <-time.After(mcpTestTimeout):
		t.Fatal("session B act did not reach the device service")
	}
	if actB.operation == "" || actB.operation == actA.operation {
		t.Fatalf("session B operation = %q, A = %q", actB.operation, actA.operation)
	}

	cancelCtx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	defer cancel()
	notification := doRawMCP(t, cancelCtx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
		sessionIDHeader:       sids[0],
		protocolVersionHeader: versions[0],
	}, cancelNotificationBody(requestID))
	notification.Body.Close()
	if notification.StatusCode != http.StatusAccepted {
		t.Fatalf("cancellation notification status = %d, want 202", notification.StatusCode)
	}

	select {
	case outcome := <-finished:
		if outcome != actA.operation+":cancelled" {
			t.Fatalf("finished = %q, want session A cancelled", outcome)
		}
	case <-time.After(mcpTestTimeout):
		t.Fatal("session A act was not cancelled")
	}
	endRequests := fake.waitFor(t, "end", 1, mcpTestTimeout)
	if len(endRequests) != 1 {
		t.Fatalf("end requests = %d, want 1", len(endRequests))
	}
	if endRequests[0].OperationID == actA.operation || !strings.HasPrefix(endRequests[0].OperationID, "P") {
		t.Fatalf("end operation id = %q, want independent P_end != %q",
			endRequests[0].OperationID, actA.operation)
	}
	if !strings.Contains(endRequests[0].Body, fmt.Sprintf("%q", actA.operation)) ||
		!strings.Contains(endRequests[0].Body, `"allow_borrowed":true`) {
		t.Fatalf("end body = %s, want reference %s and allow_borrowed", endRequests[0].Body, actA.operation)
	}

	select {
	case outcome := <-finished:
		t.Fatalf("session B finished early: %s", outcome)
	case <-time.After(150 * time.Millisecond):
	}
	if got := fake.requestCount("end"); got != 1 {
		t.Fatalf("end count after A cancellation = %d, want 1", got)
	}

	close(actB.release)
	select {
	case outcome := <-finished:
		if outcome != actB.operation+":executed" {
			t.Fatalf("session B outcome = %q, want executed", outcome)
		}
	case <-time.After(mcpTestTimeout):
		t.Fatal("session B act did not finish after release")
	}
	select {
	case outcome := <-callB:
		if outcome.err != nil {
			t.Fatalf("session B call failed: %v", outcome.err)
		}
		defer outcome.response.Body.Close()
		if outcome.response.StatusCode != http.StatusOK {
			t.Fatalf("session B status = %d", outcome.response.StatusCode)
		}
		decoded := parseRawMCPJSON(t, outcome.response)
		if decoded.Result == nil || decoded.Result.IsError {
			t.Fatalf("session B result = %#v", decoded)
		}
	case <-time.After(mcpTestTimeout):
		t.Fatal("session B call did not return")
	}
	select {
	case outcome := <-callA:
		if outcome.err != nil {
			t.Fatalf("session A call failed: %v", outcome.err)
		}
		outcome.response.Body.Close()
		if outcome.response.StatusCode != http.StatusOK {
			t.Fatalf("session A status = %d", outcome.response.StatusCode)
		}
	case <-time.After(mcpTestTimeout):
		t.Fatal("session A call did not return")
	}
	if got := fake.requestCount("end"); got != 1 {
		t.Fatalf("end count after B released = %d, want 1", got)
	}
	listCtx, listCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
	if _, err := sessions[1].ListTools(listCtx, nil); err != nil {
		listCancel()
		t.Fatalf("session B unusable after isolation test: %v", err)
	}
	listCancel()
}

// TestHTTPLegacyCancellationFacts covers H3: client-side cancellation,
// adapter-side bounded end facts, and preserved known service facts.
func TestHTTPLegacyCancellationFacts(t *testing.T) {
	t.Run("sdk client cancels and bounded end uses independent operation", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("act", fake.blockTestUntilStopped)
		fake.setHandler("end", testEndHandler())
		server := newTestMCPServer(t, fake)
		httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
		t.Cleanup(httpServer.Close)
		transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		callDone := make(chan error, 1)
		go func() {
			_, err := session.CallTool(ctx, &sdk.CallToolParams{
				Name: "act",
				Arguments: map[string]any{
					"reference": "O1",
					"kind":      "key", "key": "BACK",
				},
			})
			callDone <- err
		}()
		actRequests := fake.waitFor(t, "act", 1, mcpTestTimeout)
		workOperation := actRequests[0].OperationID
		cancel()
		select {
		case err := <-callDone:
			if err == nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled legacy call error = %v, want context.Canceled", err)
			}
		case <-time.After(mcpTestTimeout):
			t.Fatal("cancelled legacy call did not return")
		}
		endRequests := fake.waitFor(t, "end", 1, mcpTestTimeout)
		if len(fake.requestsFor("act")) != 1 {
			t.Fatal("cancelled legacy act was dispatched more than once")
		}
		if endRequests[0].OperationID == workOperation ||
			!strings.HasPrefix(endRequests[0].OperationID, "P") {
			t.Fatalf("end operation = %q, want independent P_end != %q",
				endRequests[0].OperationID, workOperation)
		}
		if !strings.Contains(endRequests[0].Body, fmt.Sprintf("%q", workOperation)) ||
			!strings.Contains(endRequests[0].Body, `"allow_borrowed":true`) {
			t.Fatalf("end body = %s", endRequests[0].Body)
		}
		time.Sleep(50 * time.Millisecond)
		if got := fake.requestCount("end"); got != 1 {
			t.Fatalf("cancellation end count = %d, want 1", got)
		}
	})

	t.Run("no service result yields call_cancelled", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("act", fake.blockTestUntilStopped)
		fake.setHandler("end", testEndHandler())
		server := newTestMCPServer(t, fake)
		httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
		t.Cleanup(httpServer.Close)
		transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		sid := session.ID()
		ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		defer cancel()
		callRequest := newRawMCPRequest(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       sid,
			protocolVersionHeader: legacyProtocolVersion20251125,
			ResultModeHeader:      "structured",
		}, rawToolCallBody(201, "act", `{"reference":"O1","kind":"key","key":"BACK"}`))
		callDone := startRawMCPAsync(callRequest)
		workOperation := fake.waitFor(t, "act", 1, mcpTestTimeout)[0].OperationID
		notification := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       sid,
			protocolVersionHeader: legacyProtocolVersion20251125,
		}, cancelNotificationBody(201))
		notification.Body.Close()
		if notification.StatusCode != http.StatusAccepted {
			t.Fatalf("cancellation notification status = %d, want 202", notification.StatusCode)
		}
		var outcome asyncHTTPOutcome
		select {
		case outcome = <-callDone:
		case <-time.After(mcpTestTimeout):
			t.Fatal("cancelled raw call did not return")
		}
		if outcome.err != nil {
			t.Fatalf("cancelled raw call failed: %v", outcome.err)
		}
		if outcome.response.StatusCode != http.StatusOK {
			outcome.response.Body.Close()
			t.Fatalf("cancelled raw status = %d", outcome.response.StatusCode)
		}
		decoded := parseRawMCPJSON(t, outcome.response)
		if !decoded.Result.IsError {
			t.Fatal("cancelled raw result was not an error")
		}
		if code := structuredErrorCode(t, decoded); code != "call_cancelled" {
			t.Fatalf("error code = %q, want call_cancelled", code)
		}
		if !structuredCancellationDetail(t, decoded) {
			t.Fatal("structured cancellation detail missing")
		}
		endRequests := fake.waitFor(t, "end", 1, mcpTestTimeout)
		if endRequests[0].OperationID == workOperation ||
			!strings.Contains(endRequests[0].Body, fmt.Sprintf("%q", workOperation)) ||
			!strings.Contains(endRequests[0].Body, `"allow_borrowed":true`) {
			t.Fatalf("end request = %+v", endRequests[0])
		}
	})

	t.Run("end operation_unknown preserves uncertain", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("act", fake.blockTestUntilStopped)
		fake.setHandler("end", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusOK,
				`{"error":{"code":"operation_unknown","message":"unknown"},`+
					`"recovery":{"action":"check","message":"Verify the original operation's effect before assuming it did not run."}}`)
		})
		server := newTestMCPServer(t, fake)
		httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
		t.Cleanup(httpServer.Close)
		transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		defer cancel()
		callRequest := newRawMCPRequest(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       session.ID(),
			protocolVersionHeader: legacyProtocolVersion20251125,
			ResultModeHeader:      "structured",
		}, rawToolCallBody(202, "act", `{"reference":"O1","kind":"key","key":"BACK"}`))
		callDone := startRawMCPAsync(callRequest)
		fake.waitFor(t, "act", 1, mcpTestTimeout)
		notification := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       session.ID(),
			protocolVersionHeader: legacyProtocolVersion20251125,
		}, cancelNotificationBody(202))
		notification.Body.Close()
		if notification.StatusCode != http.StatusAccepted {
			t.Fatalf("cancellation notification status = %d, want 202", notification.StatusCode)
		}
		var outcome asyncHTTPOutcome
		select {
		case outcome = <-callDone:
		case <-time.After(mcpTestTimeout):
			t.Fatal("cancelled raw call did not return")
		}
		if outcome.err != nil {
			t.Fatalf("cancelled raw call failed: %v", outcome.err)
		}
		decoded := parseRawMCPJSON(t, outcome.response)
		if !decoded.Result.IsError {
			t.Fatal("cancelled result was not an error")
		}
		if code := structuredErrorCode(t, decoded); code != "operation_unknown" {
			t.Fatalf("error code = %q, want operation_unknown", code)
		}
		if decoded.Result.StructuredContent["outcome"] != "uncertain" {
			t.Fatalf("outcome = %v, want uncertain", decoded.Result.StructuredContent["outcome"])
		}
		if !structuredCancellationDetail(t, decoded) {
			t.Fatal("structured cancellation detail missing")
		}
		opID, _ := decoded.Result.StructuredContent["operation_id"].(string)
		rec, _ := decoded.Result.StructuredContent["recovery"].(map[string]any)
		call, _ := rec["call"].(map[string]any)
		args, _ := call["arguments"].(map[string]any)
		if opID == "" || rec == nil || rec["action"] != "check" ||
			call == nil || call["tool"] != "status" ||
			args == nil || args["reference"] != opID ||
			rec["message"] != msgCheckOperationBeforeRepeat {
			t.Fatalf("cancelled operation_unknown recovery = %#v, want P(%s) + %q", rec, opID, msgCheckOperationBeforeRepeat)
		}
	})

	t.Run("known executed result stays preserved and is error", func(t *testing.T) {
		releaseAct := make(chan struct{})
		var releaseOnce sync.Once
		openRelease := func() { releaseOnce.Do(func() { close(releaseAct) }) }
		defer openRelease()
		started := make(chan string, 1)
		endStarted := make(chan string, 1)
		serviceTransport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
			operation := request.Header.Get("X-Mobile-Use-Operation")
			switch request.URL.Path {
			case "/api/act":
				started <- operation
				<-releaseAct
				return jsonTestHTTPResponse(http.StatusOK, fmt.Sprintf(
					`{"operation_id":%q,"outcome":"executed","phase":"completed"}`, operation)), nil
			case "/api/end":
				endStarted <- operation
				return jsonTestHTTPResponse(http.StatusOK, fmt.Sprintf(
					`{"operation_id":%q,"outcome":"executed","session":{"origin":"P1","state":"ended",`+
						`"mode":"virtual","agent":"local-agent","started_at":"2026-11-09T00:00:00Z",`+
						`"ended_at":"2026-11-09T00:03:00Z","reason":"client_end"}}`, operation)), nil
			default:
				return jsonTestHTTPResponse(http.StatusOK, `{}`), nil
			}
		})
		service, err := client.New(client.Config{
			BaseURL:    "http://127.0.0.1:18881",
			AgentToken: mcpTestToken,
			Timeout:    mcpTestTimeout,
			HTTPClient: &http.Client{Transport: serviceTransport},
		})
		if err != nil {
			t.Fatalf("service client: %v", err)
		}
		server, err := NewServer(Options{Client: service})
		if err != nil {
			t.Fatalf("server: %v", err)
		}
		httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
		t.Cleanup(httpServer.Close)
		transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		defer cancel()
		callRequest := newRawMCPRequest(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       session.ID(),
			protocolVersionHeader: legacyProtocolVersion20251125,
			ResultModeHeader:      "structured",
		}, rawToolCallBody(203, "act", `{"reference":"O1","kind":"key","key":"BACK"}`))
		callDone := startRawMCPAsync(callRequest)
		var workOperation string
		select {
		case workOperation = <-started:
		case <-time.After(mcpTestTimeout):
			t.Fatal("known-executed act did not reach the service")
		}
		if workOperation == "" {
			t.Fatal("known-executed act has no operation id")
		}
		notification := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       session.ID(),
			protocolVersionHeader: legacyProtocolVersion20251125,
		}, cancelNotificationBody(203))
		notification.Body.Close()
		if notification.StatusCode != http.StatusAccepted {
			t.Fatalf("cancellation status = %d", notification.StatusCode)
		}
		var endOperation string
		select {
		case endOperation = <-endStarted:
		case <-time.After(mcpTestTimeout):
			t.Fatal("cancelled act did not issue end")
		}
		if endOperation == workOperation || !strings.HasPrefix(endOperation, "P") {
			t.Fatalf("end operation = %q, want independent P_end != %q", endOperation, workOperation)
		}
		openRelease()
		var outcome asyncHTTPOutcome
		select {
		case outcome = <-callDone:
		case <-time.After(mcpTestTimeout):
			t.Fatal("cancelled known-executed call did not return")
		}
		if outcome.err != nil {
			t.Fatalf("cancelled raw call failed: %v", outcome.err)
		}
		decoded := parseRawMCPJSON(t, outcome.response)
		if decoded.Result == nil || !decoded.Result.IsError {
			t.Fatalf("cancelled known-executed result = %#v", decoded)
		}
		if decoded.Result.StructuredContent["outcome"] != "executed" {
			t.Fatalf("known executed outcome lost: %#v", decoded.Result.StructuredContent)
		}
		if code := structuredErrorCode(t, decoded); code != "call_cancelled" {
			t.Fatalf("error code = %q, want call_cancelled", code)
		}
		if !structuredCancellationDetail(t, decoded) {
			t.Fatal("structured cancellation detail missing")
		}
	})

	t.Run("read-only cancel does not issue end", func(t *testing.T) {
		fake := newTestDeviceService(t)
		entered := make(chan struct{}, 1)
		cancelled := make(chan struct{}, 1)
		fake.setHandler("status", func(writer http.ResponseWriter, request *http.Request, body string) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-request.Context().Done()
			select {
			case cancelled <- struct{}{}:
			default:
			}
		})
		server := newTestMCPServer(t, fake)
		httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
		t.Cleanup(httpServer.Close)
		transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		defer cancel()
		callRequest := newRawMCPRequest(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       session.ID(),
			protocolVersionHeader: legacyProtocolVersion20251125,
			ResultModeHeader:      "structured",
		}, rawToolCallBody(204, "status", `{}`))
		callDone := startRawMCPAsync(callRequest)
		select {
		case <-entered:
		case <-time.After(mcpTestTimeout):
			t.Fatal("status call did not reach the service")
		}
		notification := doRawMCP(t, ctx, http.MethodPost, httpServer.URL, "secret-token", map[string]string{
			sessionIDHeader:       session.ID(),
			protocolVersionHeader: legacyProtocolVersion20251125,
		}, cancelNotificationBody(204))
		notification.Body.Close()
		if notification.StatusCode != http.StatusAccepted {
			t.Fatalf("cancellation notification status = %d, want 202", notification.StatusCode)
		}
		select {
		case <-cancelled:
		case <-time.After(mcpTestTimeout):
			t.Fatal("status request context was not cancelled")
		}
		var outcome asyncHTTPOutcome
		select {
		case outcome = <-callDone:
		case <-time.After(mcpTestTimeout):
			t.Fatal("cancelled status call did not return")
		}
		if outcome.err != nil {
			t.Fatalf("cancelled status call failed: %v", outcome.err)
		}
		if outcome.response.StatusCode != http.StatusOK {
			outcome.response.Body.Close()
			t.Fatalf("cancelled status response = %d", outcome.response.StatusCode)
		}
		decoded := parseRawMCPJSON(t, outcome.response)
		if decoded.Result == nil || !decoded.Result.IsError {
			t.Fatalf("cancelled status result = %#v", decoded)
		}
		if code := structuredErrorCode(t, decoded); code != "call_cancelled" {
			t.Fatalf("error code = %q, want call_cancelled", code)
		}
		if !structuredCancellationDetail(t, decoded) {
			t.Fatal("structured cancellation detail missing")
		}
		time.Sleep(50 * time.Millisecond)
		if got := fake.requestCount("end"); got != 0 {
			t.Fatalf("read-only cancellation issued %d end request(s)", got)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func jsonTestHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestLegacyObservationValidationRejectsHeaderDrift(t *testing.T) {
	valid := httpTransportObservation{
		Method: http.MethodPost, Status: http.StatusOK, HasSessionID: true,
		SessionMatchesExpected: true, ProtocolVersionMatches: true, ResultModeMatches: true,
	}
	initialize := httpTransportObservation{Method: http.MethodPost, Status: http.StatusOK, IssuedSession: true}
	base := []httpTransportObservation{initialize, valid}
	if err := validateTestLegacyObservations(base, 1, http.StatusOK); err != nil {
		t.Fatalf("valid legacy observations rejected: %v", err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*httpTransportObservation)
	}{
		{name: "missing session id", mutate: func(o *httpTransportObservation) {
			o.HasSessionID = false
			o.SessionMatchesExpected = false
		}},
		{name: "changed session id", mutate: func(o *httpTransportObservation) { o.SessionMatchesExpected = false }},
		{name: "missing version header", mutate: func(o *httpTransportObservation) { o.ProtocolVersionMatches = false }},
		{name: "missing result mode header", mutate: func(o *httpTransportObservation) { o.ResultModeMatches = false }},
		{name: "missing session and version headers", mutate: func(o *httpTransportObservation) {
			o.HasSessionID = false
			o.SessionMatchesExpected = false
			o.ProtocolVersionMatches = false
		}},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			candidate := valid
			test.mutate(&candidate)
			if err := validateTestLegacyObservations(
				[]httpTransportObservation{initialize, candidate}, 1, http.StatusOK); err == nil {
				t.Fatal("drifted observation accepted")
			}
		})
	}
	if err := validateTestLegacyObservations(base, len(base), http.StatusOK); err == nil {
		t.Fatal("missing observation accepted")
	}
	wrongStatus := valid
	wrongStatus.Status = http.StatusAccepted
	if err := validateTestLegacyObservations(
		[]httpTransportObservation{initialize, wrongStatus}, 1, http.StatusOK); err == nil {
		t.Fatal("wrong status accepted")
	}
}

func TestRedactedHTTPTransportUsesInitializeSessionID(t *testing.T) {
	var mu sync.Mutex
	firstResponse := true
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		mu.Lock()
		if firstResponse {
			writer.Header().Set(sessionIDHeader, "issued-session-secret")
			firstResponse = false
		}
		mu.Unlock()
		_, _ = io.WriteString(writer, `{}`)
	}))
	t.Cleanup(server.Close)
	transport := &redactedHTTPTransport{
		base: http.DefaultTransport, token: "sentinel-token",
		version: legacyProtocolVersion20251125, resultMode: "text",
	}
	send := func(headers map[string]string) {
		t.Helper()
		request, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(`{}`))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		response, err := (&http.Client{Transport: transport}).Do(request)
		if err != nil {
			t.Fatalf("transport request: %v", err)
		}
		_ = response.Body.Close()
	}
	send(nil)
	send(map[string]string{
		sessionIDHeader: "issued-session-secret", protocolVersionHeader: legacyProtocolVersion20251125,
	})
	send(map[string]string{protocolVersionHeader: legacyProtocolVersion20251125})
	send(map[string]string{
		sessionIDHeader: "wrong-session-secret", protocolVersionHeader: legacyProtocolVersion20251125,
	})
	send(map[string]string{sessionIDHeader: "issued-session-secret"})
	send(nil)

	observations := transport.snapshot()
	if len(observations) != 6 {
		t.Fatalf("observations = %d, want 6", len(observations))
	}
	if !observations[0].IssuedSession || observations[0].HasSessionID {
		t.Fatalf("initialize observation = %+v", observations[0])
	}
	if !legacyTestObservationValid(observations[1]) || observations[1].Status != http.StatusOK {
		t.Fatalf("valid session request observation = %+v", observations[1])
	}
	if observations[2].HasSessionID || observations[2].SessionMatchesExpected {
		t.Fatalf("missing session header observation = %+v", observations[2])
	}
	if observations[3].SessionMatchesExpected {
		t.Fatalf("changed session header observation = %+v", observations[3])
	}
	if observations[4].ProtocolVersionMatches {
		t.Fatalf("missing version header observation = %+v", observations[4])
	}
	if observations[5].HasSessionID || observations[5].ProtocolVersionMatches ||
		observations[5].SessionMatchesExpected {
		t.Fatalf("missing session+version header observation = %+v", observations[5])
	}
	if err := validateTestLegacyObservations(observations, 5, http.StatusOK); err == nil {
		t.Fatal("missing session+version headers accepted")
	}
	rendered := fmt.Sprintf("%+v", observations)
	for _, secret := range []string{"issued-session-secret", "wrong-session-secret", "sentinel-token"} {
		if strings.Contains(rendered, secret) {
			t.Fatalf("observation output leaked %q: %s", secret, rendered)
		}
	}
}

// TestHTTPNegotiationBoundsAuthAndBodyLimit covers version negotiation edges,
// legacy header requirements, auth/origin ordering, and the 1 MiB body limit
// across every entry path.
func TestHTTPNegotiationBoundsAuthAndBodyLimit(t *testing.T) {
	fake := newTestDeviceService(t)
	server := newTestMCPServer(t, fake)
	handler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token"})
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	initializeBody := func(version string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":` +
			fmt.Sprintf("%q", version) + `,"capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	}

	t.Run("initialize negotiation and fallback", func(t *testing.T) {
		for _, test := range []struct {
			requested string
			answered  string
		}{
			{requested: "2025-11-25", answered: "2025-11-25"},
			{requested: "2025-06-18", answered: "2025-06-18"},
			{requested: "2025-03-26", answered: "2025-11-25"},
			{requested: "2024-11-05", answered: "2025-11-25"},
			{requested: "2026-07-28", answered: "2025-11-25"},
		} {
			test := test
			t.Run(test.requested, func(t *testing.T) {
				recorder := doRawMCPHandler(t, handler, http.MethodPost, nil, initializeBody(test.requested))
				if recorder.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
				}
				sid := recorder.Header().Get(sessionIDHeader)
				if sid == "" {
					t.Fatal("initialize did not return Mcp-Session-Id")
				}
				decoded := parseRawMCPBody(t, recorder.Header().Get("Content-Type"), recorder.Body.String())
				if decoded.Result == nil || decoded.Result.ProtocolVersion != test.answered {
					t.Fatalf("protocolVersion = %#v, want %q", decoded.Result, test.answered)
				}
				cleanup := doRawMCPHandler(t, handler, http.MethodDelete, map[string]string{
					sessionIDHeader:       sid,
					protocolVersionHeader: test.answered,
				}, "")
				if cleanup.Code != http.StatusNoContent {
					t.Fatalf("cleanup DELETE status = %d, want 204", cleanup.Code)
				}
			})
		}
	})

	t.Run("trailing initialize payload never creates a stateful session", func(t *testing.T) {
		before := countMCPSessions(server)
		for _, body := range []string{
			initializeBody("2025-11-25") + `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
			initializeBody("2025-11-25") + `garbage`,
			initializeBody("2025-11-25") + `   []`,
		} {
			recorder := doRawMCPHandler(t, handler, http.MethodPost, nil, body)
			if recorder.Code != http.StatusOK && recorder.Code != http.StatusBadRequest {
				t.Fatalf("trailing-payload initialize status = %d", recorder.Code)
			}
			if sid := recorder.Header().Get(sessionIDHeader); sid != "" {
				t.Fatal("trailing-payload initialize was routed to the stateful handler")
			}
		}
		if after := countMCPSessions(server); after != before {
			t.Fatalf("trailing-payload initialize created %d session(s)", after-before)
		}
	})

	t.Run("future client negotiates down to 2026-07-28", func(t *testing.T) {
		transport := &redactedHTTPTransport{token: "secret-token", version: "2026-07-28"}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport, "2027-01-01", true)
		if err != nil {
			t.Fatalf("future client connect: %v", err)
		}
		if version := session.InitializeResult().ProtocolVersion; version != protocolVersion {
			t.Fatalf("negotiated = %q, want %q", version, protocolVersion)
		}
		if session.ID() != "" {
			t.Fatal("negotiated modern session returned an id")
		}
	})

	t.Run("invalid legacy protocol header rejected", func(t *testing.T) {
		for _, version := range []string{"2025-03-26", "1999-01-01"} {
			recorder := doRawMCPHandler(t, handler, http.MethodPost,
				map[string]string{protocolVersionHeader: version},
				`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want 400", version, recorder.Code)
			}
			body := recorder.Body.String()
			for _, supported := range supportedProtocolVersions {
				if !strings.Contains(body, supported) {
					t.Fatalf("%s rejection body lacks %s: %s", version, supported, body)
				}
			}
		}
	})

	t.Run("legacy non-initialize requires session id", func(t *testing.T) {
		for _, version := range []string{legacyProtocolVersion20251125, legacyProtocolVersion20250618} {
			recorder := doRawMCPHandler(t, handler, http.MethodPost,
				map[string]string{protocolVersionHeader: version},
				`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want 400", version, recorder.Code)
			}
			if !strings.Contains(recorder.Body.String(), "Mcp-Session-Id") {
				t.Fatalf("%s rejection = %q", version, recorder.Body.String())
			}
		}
		recorder := doRawMCPHandler(t, handler, http.MethodPost, nil,
			`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if recorder.Code != http.StatusOK {
			t.Fatalf("bare tools/list status = %d, want 200", recorder.Code)
		}
	})

	t.Run("legacy authentication origin and result mode ordering", func(t *testing.T) {
		serve := func(method, token, origin string) *httptest.ResponseRecorder {
			var reader io.Reader
			if method == http.MethodPost {
				reader = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
			}
			request := httptest.NewRequest(method, "http://device-mcp.test/mcp", reader)
			request.Header.Set(sessionIDHeader, "missing-session-id")
			request.Header.Set(protocolVersionHeader, legacyProtocolVersion20251125)
			if method == http.MethodGet {
				request.Header.Set("Accept", "text/event-stream")
			}
			if method == http.MethodPost {
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Accept", "application/json, text/event-stream")
			}
			if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			if origin != "" {
				request.Header.Set("Origin", origin)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			return recorder
		}
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			if recorder := serve(method, "", ""); recorder.Code != http.StatusUnauthorized {
				t.Fatalf("%s without token status = %d, want 401", method, recorder.Code)
			}
			if recorder := serve(method, "wrong-token", ""); recorder.Code != http.StatusUnauthorized {
				t.Fatalf("%s wrong token status = %d, want 401", method, recorder.Code)
			}
			if recorder := serve(method, "secret-token", "https://evil.example"); recorder.Code != http.StatusForbidden {
				t.Fatalf("%s wrong origin status = %d, want 403", method, recorder.Code)
			}
		}
		badMode := doRawMCPHandler(t, handler, http.MethodPost, map[string]string{
			ResultModeHeader:      "bogus",
			protocolVersionHeader: legacyProtocolVersion20251125,
		}, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if badMode.Code != http.StatusBadRequest {
			t.Fatalf("legacy bad mode status = %d, want 400", badMode.Code)
		}
	})

	t.Run("body exactly 1 MiB accepted", func(t *testing.T) {
		base := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
		body := base + strings.Repeat(" ", maxRequestBodyBytes-len(base))
		if len(body) != maxRequestBodyBytes {
			t.Fatalf("test body length = %d", len(body))
		}
		recorder := doRawMCPHandler(t, handler, http.MethodPost, nil, body)
		if recorder.Code != http.StatusOK {
			t.Fatalf("at-limit body status = %d, want 200", recorder.Code)
		}
	})

	t.Run("body over 1 MiB rejected on all paths", func(t *testing.T) {
		oversized := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{},"pad":"` +
			strings.Repeat("a", maxRequestBodyBytes+1) + `"}`
		transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport,
			legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		cases := []struct {
			name    string
			headers map[string]string
		}{
			{name: "peek path", headers: nil},
			{name: "modern stateless path", headers: map[string]string{protocolVersionHeader: protocolVersion}},
			{name: "legacy stateful path", headers: map[string]string{
				sessionIDHeader:       session.ID(),
				protocolVersionHeader: legacyProtocolVersion20251125,
			}},
		}
		for _, test := range cases {
			test := test
			t.Run(test.name, func(t *testing.T) {
				recorder := doRawMCPHandler(t, handler, http.MethodPost, test.headers, oversized)
				if recorder.Code != http.StatusRequestEntityTooLarge {
					t.Fatalf("status = %d, want 413", recorder.Code)
				}
			})
		}
	})
}

// TestHTTPLegacySessionTimeoutRebuildAndConcurrency covers idle timeout with
// no end call, handler rebuild invalidation, and concurrent modern/legacy use.
func TestHTTPLegacySessionTimeoutRebuildAndConcurrency(t *testing.T) {
	t.Run("timeout and rebuild", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("status", statusResultHandler())
		server := newTestMCPServer(t, fake)
		handler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token", SessionTimeout: 50 * time.Millisecond})
		httpServer := httptest.NewServer(handler)
		t.Cleanup(httpServer.Close)
		transport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20251125}
		session, err := connectTestStreamableVersion(t, httpServer.URL, transport,
			legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		sid := session.ID()
		time.Sleep(150 * time.Millisecond)
		expired := doRawMCPHandler(t, handler, http.MethodPost, map[string]string{
			sessionIDHeader:       sid,
			protocolVersionHeader: legacyProtocolVersion20251125,
		}, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if expired.Code != http.StatusNotFound {
			t.Fatalf("expired session status = %d, want 404", expired.Code)
		}
		if got := fake.requestCount("end"); got != 0 {
			t.Fatalf("timeout issued %d end request(s)", got)
		}

		reconnected, err := connectTestStreamableVersion(t, httpServer.URL, transport,
			legacyProtocolVersion20251125, true)
		if err != nil {
			t.Fatalf("reconnect after timeout: %v", err)
		}
		if reconnected.ID() == "" || reconnected.ID() == sid {
			t.Fatalf("reconnected session id did not change")
		}
		listCtx, listCancel := context.WithTimeout(context.Background(), mcpTestTimeout)
		tools, err := reconnected.ListTools(listCtx, nil)
		listCancel()
		if err != nil || len(tools.Tools) != len(toolCatalog) {
			t.Fatalf("reconnected ListTools: %v", err)
		}

		rebuiltHandler := NewHTTPHandler(server, HTTPConfig{Token: "secret-token"})
		rebuilt := doRawMCPHandler(t, rebuiltHandler, http.MethodPost, map[string]string{
			sessionIDHeader:       reconnected.ID(),
			protocolVersionHeader: legacyProtocolVersion20251125,
		}, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if rebuilt.Code != http.StatusNotFound {
			t.Fatalf("rebuilt handler status = %d, want 404", rebuilt.Code)
		}
	})

	t.Run("concurrent modern and legacy sessions", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("status", statusResultHandler())
		server := newTestMCPServer(t, fake)
		httpServer := httptest.NewServer(NewHTTPHandler(server, HTTPConfig{Token: "secret-token"}))
		t.Cleanup(httpServer.Close)
		modernTransport := &redactedHTTPTransport{token: "secret-token", version: protocolVersion}
		modern, err := connectTestStreamableVersion(t, httpServer.URL, modernTransport, protocolVersion, true)
		if err != nil {
			t.Fatalf("modern connect: %v", err)
		}
		legacyTransport := &redactedHTTPTransport{token: "secret-token", version: legacyProtocolVersion20250618}
		legacy, err := connectTestStreamableVersion(t, httpServer.URL, legacyTransport,
			legacyProtocolVersion20250618, true)
		if err != nil {
			t.Fatalf("legacy connect: %v", err)
		}
		if modern.ID() != "" || legacy.ID() == "" {
			t.Fatalf("session identity isolation broken: modern=%v legacy=%v",
				modern.ID() == "", legacy.ID() != "")
		}
		sessions := []*sdk.ClientSession{modern, legacy}
		var wg sync.WaitGroup
		failures := make(chan error, 30)
		for index, session := range sessions {
			for call := 0; call < 5; call++ {
				wg.Add(1)
				go func(session *sdk.ClientSession, index, call int) {
					defer wg.Done()
					ctx, cancel := context.WithTimeout(context.Background(), mcpTestTimeout)
					defer cancel()
					result, err := session.CallTool(ctx, &sdk.CallToolParams{
						Name: "status", Arguments: map[string]any{},
					})
					if err != nil {
						failures <- fmt.Errorf("session %d call %d: %w", index, call, err)
						return
					}
					if result == nil || result.IsError {
						failures <- fmt.Errorf("session %d call %d failed", index, call)
					}
				}(session, index, call)
			}
		}
		wg.Wait()
		close(failures)
		for failure := range failures {
			t.Error(failure)
		}
		for _, observation := range modernTransport.snapshot() {
			if observation.HasSessionID {
				t.Fatalf("modern request carried session id: %+v", observation)
			}
		}
		sawLegacySession := false
		for _, observation := range legacyTransport.snapshot() {
			if observation.HasSessionID {
				sawLegacySession = true
				if !observation.SessionMatchesExpected || !observation.ProtocolVersionMatches {
					t.Fatalf("legacy session header mismatch: %+v", observation)
				}
			}
		}
		if !sawLegacySession {
			t.Fatal("legacy requests did not carry session id")
		}
	})
}
