package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	mcpTestToken   = "test-agent-token"
	mcpTestTimeout = 10 * time.Second
)

// testServiceRequest is one request the fake device service received.
type testServiceRequest struct {
	Tool        string
	OperationID string
	Body        string
}

// testDeviceService is an in-process stand-in for the device service. It records
// only the facts tests need and never touches a device.
type testDeviceService struct {
	t        *testing.T
	server   *httptest.Server
	stop     chan struct{}
	stopOnce sync.Once
	mu       sync.Mutex
	handlers map[string]func(http.ResponseWriter, *http.Request, string)
	requests []testServiceRequest
}

func newTestDeviceService(t *testing.T) *testDeviceService {
	t.Helper()
	fake := &testDeviceService{
		t:        t,
		stop:     make(chan struct{}),
		handlers: make(map[string]func(http.ResponseWriter, *http.Request, string)),
	}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serveHTTP))
	t.Cleanup(fake.Close)
	return fake
}

func (f *testDeviceService) Close() {
	f.stopOnce.Do(func() {
		close(f.stop)
		f.server.Close()
	})
}

func (f *testDeviceService) setHandler(tool string, handler func(http.ResponseWriter, *http.Request, string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[tool] = handler
}

func (f *testDeviceService) serveHTTP(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(io.LimitReader(request.Body, 1<<20))
	if err != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	if request.Header.Get("Authorization") != "Bearer "+mcpTestToken {
		writer.WriteHeader(http.StatusUnauthorized)
		return
	}
	if request.Header.Get("X-Mobile-Use-Contract") != protocol.ContractVersion {
		writer.WriteHeader(http.StatusConflict)
		return
	}
	if !strings.HasPrefix(request.URL.Path, "/api/") {
		writer.WriteHeader(http.StatusNotFound)
		return
	}
	tool := strings.TrimPrefix(request.URL.Path, "/api/")
	f.mu.Lock()
	f.requests = append(f.requests, testServiceRequest{
		Tool:        tool,
		OperationID: request.Header.Get("X-Mobile-Use-Operation"),
		Body:        string(body),
	})
	handler := f.handlers[tool]
	f.mu.Unlock()
	if handler == nil {
		writeTestJSON(writer, http.StatusOK, `{}`)
		return
	}
	handler(writer, request, string(body))
}

func (f *testDeviceService) requestsFor(tool string) []testServiceRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var found []testServiceRequest
	for _, request := range f.requests {
		if request.Tool == tool {
			found = append(found, request)
		}
	}
	return found
}

func (f *testDeviceService) requestCount(tool string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, request := range f.requests {
		if request.Tool == tool {
			count++
		}
	}
	return count
}

func (f *testDeviceService) totalRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *testDeviceService) waitFor(t *testing.T, tool string, count int, timeout time.Duration) []testServiceRequest {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		found := f.requestsFor(tool)
		if len(found) >= count {
			return found
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d %s request(s); saw %d", count, tool, len(found))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *testDeviceService) blockTestUntilStopped(writer http.ResponseWriter, request *http.Request, body string) {
	select {
	case <-request.Context().Done():
	case <-f.stop:
	}
}

func writeTestJSON(writer http.ResponseWriter, status int, body string) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_, _ = io.WriteString(writer, body)
}

func testOperationHeader(request *http.Request) string {
	return request.Header.Get("X-Mobile-Use-Operation")
}

func newTestDeviceClient(t *testing.T, fake *testDeviceService) *client.Client {
	t.Helper()
	service, err := client.New(client.Config{
		BaseURL:    fake.server.URL,
		AgentToken: mcpTestToken,
		Timeout:    mcpTestTimeout,
	})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	return service
}

func newTestMCPServer(t *testing.T, fake *testDeviceService) *sdk.Server {
	t.Helper()
	server, err := NewServer(Options{
		Client:  newTestDeviceClient(t, fake),
		Version: "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return server
}

func connectTestInMemory(t *testing.T, server *sdk.Server) *sdk.ClientSession {
	t.Helper()
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, serverTransport) }()
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1"}, nil).
		Connect(ctx, clientTransport, nil)
	if err != nil {
		cancel()
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("server did not stop")
		}
	})
	return session
}

func testCallContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), mcpTestTimeout)
}

func callTestTool(t *testing.T, session *sdk.ClientSession, name string, arguments any) *sdk.CallToolResult {
	t.Helper()
	ctx, cancel := testCallContext(t)
	defer cancel()
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	return result
}

func testTextContent(t *testing.T, result *sdk.CallToolResult) string {
	t.Helper()
	if result == nil {
		t.Fatal("nil tool result")
	}
	for _, content := range result.Content {
		if text, ok := content.(*sdk.TextContent); ok {
			return text.Text
		}
	}
	t.Fatal("tool result has no TextContent")
	return ""
}

func testImageContents(result *sdk.CallToolResult) []*sdk.ImageContent {
	var images []*sdk.ImageContent
	for _, content := range result.Content {
		if image, ok := content.(*sdk.ImageContent); ok {
			images = append(images, image)
		}
	}
	return images
}

func testStructuredJSON(t *testing.T, result *sdk.CallToolResult) string {
	t.Helper()
	if result == nil || result.StructuredContent == nil {
		t.Fatal("tool result has no StructuredContent")
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	return string(encoded)
}

func testStructuredObject(t *testing.T, result *sdk.CallToolResult) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(testStructuredJSON(t, result)), &object); err != nil {
		t.Fatalf("unmarshal structured content: %v", err)
	}
	return object
}

func requireTestContains(t *testing.T, text, fragment string) {
	t.Helper()
	if !strings.Contains(text, fragment) {
		t.Fatalf("missing %q in:\n%s", fragment, text)
	}
}

func requireTestNotContains(t *testing.T, text, fragment string) {
	t.Helper()
	if strings.Contains(text, fragment) {
		t.Fatalf("unexpected %q in:\n%s", fragment, text)
	}
}

func testDefinitionByName(t *testing.T, name string) toolDefinition {
	t.Helper()
	for _, definition := range toolCatalog {
		if definition.name == name {
			return definition
		}
	}
	t.Fatalf("unknown tool definition %q", name)
	return toolDefinition{}
}

const (
	testActiveSessionJSON = `{"origin":"P1","state":"active","mode":"virtual","agent":"local-agent",` +
		`"started_at":"2026-11-09T00:00:00Z","expires_at":"2026-11-09T00:02:00Z"}`
	testScreenJSON     = `{"width":1080,"height":2400,"rotation":0}`
	testForegroundJSON = `{"state":"present","package":"com.example.probe","task_id":12}`
	// Observations always deliver the compact view; historical inspection
	// material is always detailed, so the tree scope of an inspection response
	// must carry the detailed view in its nested complete tree.
	testFullTreeJSON = `{"format":"full","scope":"reported_visible_with_context",` +
		`"view":"compact",` +
		`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}`
	testDetailedTreeJSON = `{"format":"full","scope":"reported_visible_with_context",` +
		`"view":"detailed",` +
		`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}`
	testDeltaTreeJSON = `{"format":"delta","base":"O1","view":"compact"}`
)

func TestToolCatalog(t *testing.T) {
	fake := newTestDeviceService(t)
	session := connectTestInMemory(t, newTestMCPServer(t, fake))

	ctx, cancel := testCallContext(t)
	defer cancel()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	want := []string{
		"start", "status", "observe", "snap", "wait_for", "act", "inspect", "keepalive",
		"end", "app", "notify", "shell", "diagnose", "watch",
	}
	if len(list.Tools) != len(want) {
		t.Fatalf("got %d tools, want %d", len(list.Tools), len(want))
	}
	snapshot := CatalogSnapshot()
	if len(snapshot) != len(want) {
		t.Fatalf("catalog snapshot has %d tools, want %d", len(snapshot), len(want))
	}
	for index, name := range want {
		if snapshot[index].Name != name {
			t.Fatalf("catalog snapshot %d = %q, want %q", index, snapshot[index].Name, name)
		}
	}
	seen := make(map[string]bool, len(list.Tools))
	for _, tool := range list.Tools {
		seen[tool.Name] = true
	}
	for _, name := range want {
		if !seen[name] {
			t.Fatalf("missing tool %q", name)
		}
	}

	required := map[string][]string{
		"start":     {},
		"status":    {},
		"observe":   {"reference"},
		"snap":      {"reference"},
		"watch":     {"reference"},
		"wait_for":  {"reference", "timeout_s"},
		"act":       {"reference", "kind"},
		"inspect":   {"reference"},
		"keepalive": {"reference"},
		"end":       {"reference"},
		"app":       {"kind"},
		"notify":    {"title", "message"},
		"shell":     {"reference", "command"},
		"diagnose":  {},
	}
	for _, tool := range list.Tools {
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("%s: marshal schema: %v", tool.Name, err)
		}
		var schema struct {
			Type                 string                     `json:"type"`
			AdditionalProperties *bool                      `json:"additionalProperties"`
			Required             []string                   `json:"required"`
			Properties           map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(encoded, &schema); err != nil {
			t.Fatalf("%s: unmarshal schema: %v", tool.Name, err)
		}
		if schema.Type != "object" {
			t.Fatalf("%s: schema type = %q", tool.Name, schema.Type)
		}
		if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
			t.Fatalf("%s: schema must reject additional properties", tool.Name)
		}
		if schema.Required == nil {
			t.Fatalf("%s: schema has no required array", tool.Name)
		}
		if len(schema.Required) != len(required[tool.Name]) {
			t.Fatalf("%s: required = %v, want %v", tool.Name, schema.Required, required[tool.Name])
		}
		for index, name := range required[tool.Name] {
			if schema.Required[index] != name {
				t.Fatalf("%s: required = %v, want %v", tool.Name, schema.Required, required[tool.Name])
			}
		}
		for _, name := range required[tool.Name] {
			if _, ok := schema.Properties[name]; !ok {
				t.Fatalf("%s: required member %q is not declared", tool.Name, name)
			}
		}
		if rawReference, ok := schema.Properties["reference"]; ok {
			var reference struct {
				Pattern     string `json:"pattern"`
				Description string `json:"description"`
			}
			if err := json.Unmarshal(rawReference, &reference); err != nil {
				t.Fatalf("%s: reference schema: %v", tool.Name, err)
			}
			wantPattern := "^[OP]"
			if tool.Name == "act" || tool.Name == "inspect" {
				wantPattern = "^O"
			}
			if reference.Pattern != wantPattern {
				t.Errorf("%s: reference pattern = %q, want %q", tool.Name, reference.Pattern, wantPattern)
			}
			if tool.Name == "act" {
				requireTestContains(t, tool.Description, "static refusal preserves O")
				requireTestContains(t, tool.Description, "claimed O is consumed even on failure")
				requireTestContains(t, reference.Description, "Current ready O (consumed on claim).")
			}
		}
		if tool.Name == "keepalive" {
			var duration struct {
				Type    string `json:"type"`
				Minimum int    `json:"minimum"`
				Maximum int    `json:"maximum"`
				Default int    `json:"default"`
			}
			if err := json.Unmarshal(schema.Properties["duration_minutes"], &duration); err != nil {
				t.Fatalf("duration schema: %v", err)
			}
			if duration.Type != "integer" || duration.Minimum != 5 || duration.Maximum != 120 || duration.Default != 30 {
				t.Fatalf("duration schema does not match admission: %+v", duration)
			}
		}
		if tool.Name == "app" {
			testAppSchemaShape(t, encoded)
		}
	}

	capabilities := session.InitializeResult().Capabilities
	if capabilities == nil || capabilities.Tools == nil {
		t.Fatal("tools capability was not advertised")
	}
	if capabilities.Prompts != nil || capabilities.Resources != nil {
		t.Fatalf("unexpected prompts/resources capability: %+v", capabilities)
	}
}

// TestActScrollForwarded proves the admitted scroll branch reaches the device
// service with the canonical target/direction/amount body, projects the
// concluded effect as an explicit text line and omits the quality evidence
// object from readable text while retaining both in structured content.
func TestActScrollForwarded(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed","phase":"completed",`+
				`"effect":{"state":"observed"},"target_reference":"O1",`+
				`"observation":{"status":"complete","id":"O2","origin":%q,"revision":2,`+
				`"quality":{"state":"unstable","samples":3,"stop_reason":"max_samples"}}}`,
			testOperationHeader(request), testOperationHeader(request)))
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	result := callTestTool(t, session, "act", map[string]any{
		"reference": "O1",
		"kind":      "scroll",
		"target":    map[string]any{"ref": "n372"},
		"direction": "down",
		"amount":    "page",
	})
	if result.IsError {
		t.Fatalf("scroll act reported an error: %s", testTextContent(t, result))
	}
	requests := fake.requestsFor("act")
	wantBody := `{"reference":"O1","kind":"scroll",` +
		`"target":{"ref":"n372"},"direction":"down","amount":"page","image":false}`
	if len(requests) != 1 || requests[0].Body != wantBody {
		t.Fatalf("scroll body changed: %+v", requests)
	}
	text := testTextContent(t, result)
	requireTestContains(t, text, "effect=observed\n")
	requireTestNotContains(t, text, "quality=")
	structured := testStructuredObject(t, result)
	effect, _ := structured["effect"].(map[string]any)
	if effect["state"] != "observed" {
		t.Fatalf("structured effect = %#v", structured["effect"])
	}
	observation, _ := structured["observation"].(map[string]any)
	quality, _ := observation["quality"].(map[string]any)
	if quality["state"] != "unstable" || quality["samples"] != float64(3) ||
		quality["stop_reason"] != "max_samples" {
		t.Fatalf("structured quality = %#v", observation["quality"])
	}
}

// TestActKeyModifiersForwarded proves the new key modifiers member reaches the
// device service in canonical order after strict adapter decoding.
func TestActKeyModifiersForwarded(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed","phase":"completed",`+
				`"target_reference":"O1","observation":{"status":"complete","id":"O2",`+
				`"origin":%q,"revision":2}}`,
			testOperationHeader(request), testOperationHeader(request)))
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	result := callTestTool(t, session, "act", map[string]any{
		"reference": "O1",
		"kind":      "key",
		"key":       "A",
		"modifiers": []any{"SHIFT", "CTRL"},
	})
	if result.IsError {
		t.Fatalf("key act reported an error: %s", testTextContent(t, result))
	}
	requests := fake.requestsFor("act")
	wantBody := `{"reference":"O1","kind":"key","key":"A",` +
		`"modifiers":["CTRL","SHIFT"],"image":false}`
	if len(requests) != 1 || requests[0].Body != wantBody {
		t.Fatalf("key modifiers body changed: %+v", requests)
	}
}

func TestNewServerRequiresClient(t *testing.T) {
	if _, err := NewServer(Options{}); err == nil {
		t.Fatal("NewServer accepted a nil client")
	}
}

func TestStrictAdmission(t *testing.T) {
	cases := []struct {
		name      string
		tool      string
		arguments map[string]any
	}{
		{name: "unknown member", tool: "start", arguments: map[string]any{"extra": true}},
		{name: "retired act observation_id", tool: "act", arguments: map[string]any{
			"observation_id": "O1",
			"kind":           "key", "key": "BACK",
		}},
		{name: "act wait and watch", tool: "act", arguments: map[string]any{
			"reference": "O1", "kind": "key", "key": "BACK",
			"wait_for": map[string]any{}, "watch": map[string]any{}, "image": false,
		}},
		{name: "act wait invalid regex", tool: "act", arguments: map[string]any{
			"reference": "O1", "kind": "key", "key": "BACK",
			"wait_for": map[string]any{"target": map[string]any{"text": "[", "match": "regex"}},
		}},
		{name: "key modifiers on tap", tool: "act", arguments: map[string]any{
			"reference": "O1",
			"kind":      "tap", "target": map[string]any{"ref": "n1"},
			"modifiers": []any{"CTRL"},
		}},
		{name: "key duplicate modifiers", tool: "act", arguments: map[string]any{
			"reference": "O1",
			"kind":      "key", "key": "A",
			"modifiers": []any{"CTRL", "CTRL"},
		}},
		{name: "retired inspect node", tool: "inspect", arguments: map[string]any{"reference": "O1", "node": "n1"}},
		{name: "retired inspect query", tool: "inspect", arguments: map[string]any{"reference": "O1", "query": "n1"}},
		{name: "inspect target label", tool: "inspect", arguments: map[string]any{"reference": "O1", "target": map[string]any{"label": "secret"}}},
		{name: "retired wait_for query", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout_s": 1, "query": "ok"}},
		{name: "retired wait_for absent_query", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout_s": 1, "absent_query": "ok"}},
		{name: "wait_for ref", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout_s": 1, "ref": "n1"}},
		{name: "wait_for null state", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout_s": 1, "target": map[string]any{"text": "OK"}, "state": map[string]any{"checked": nil}}},
		{name: "retired inspect observation_id", tool: "inspect", arguments: map[string]any{"observation_id": "O1"}},
		{name: "wrong type", tool: "observe", arguments: map[string]any{"reference": "O1", "wait_ms": "soon"}},
		{name: "explicit null", tool: "observe", arguments: map[string]any{"reference": "O1", "full": nil}},
		{name: "missing required", tool: "end", arguments: map[string]any{}},
		{name: "case variant", tool: "keepalive", arguments: map[string]any{"Reference": "O1"}},
		{name: "null duration", tool: "keepalive", arguments: map[string]any{"reference": "O1", "duration_minutes": nil}},
		{name: "zero duration", tool: "keepalive", arguments: map[string]any{"reference": "O1", "duration_minutes": 0}},
		{name: "duration below minimum", tool: "keepalive", arguments: map[string]any{"reference": "O1", "duration_minutes": 4}},
		{name: "retired wait_for timeout", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout": 1}},
		{name: "both wait_for timeout keys", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout": 1, "timeout_s": 1}},
		{name: "null wait_for timeout_s", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout_s": nil}},
		{name: "fractional wait_for timeout_s", tool: "wait_for", arguments: map[string]any{"reference": "O1", "timeout_s": 1.5}},
		{name: "retired shell timeout", tool: "shell", arguments: map[string]any{"reference": "O1", "command": "id", "timeout": 60}},
		{name: "both shell timeout keys", tool: "shell", arguments: map[string]any{"reference": "O1", "command": "id", "timeout": 60, "timeout_s": 60}},
		{name: "null shell timeout_s", tool: "shell", arguments: map[string]any{"reference": "O1", "command": "id", "timeout_s": nil}},
		{name: "duration above maximum", tool: "keepalive", arguments: map[string]any{"reference": "O1", "duration_minutes": 121}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			session := connectTestInMemory(t, newTestMCPServer(t, fake))
			result := callTestTool(t, session, testCase.tool, testCase.arguments)
			if !result.IsError {
				t.Fatalf("%s: expected IsError", testCase.name)
			}
			text := testTextContent(t, result)
			requireTestContains(t, text, "result v4 err\nerror invalid_request")
			structured := testStructuredObject(t, result)
			errorObject, ok := structured["error"].(map[string]any)
			if !ok || errorObject["code"] != "invalid_request" {
				t.Fatalf("%s: structured error = %#v", testCase.name, structured)
			}
			if fake.totalRequests() != 0 {
				t.Fatalf("%s: client was called for an invalid request", testCase.name)
			}
		})
	}

	t.Run("trailing value", func(t *testing.T) {
		fake := newTestDeviceService(t)
		adapter := &adapter{
			client: newTestDeviceClient(t, fake),
		}
		result := adapter.handle(context.Background(), testDefinitionByName(t, "observe"),
			[]byte(`{"reference":"O1"} {"reference":"O2"}`))
		if !result.IsError {
			t.Fatal("trailing second value was accepted")
		}
		requireTestContains(t, testTextContent(t, result), "result v4 err\nerror invalid_request")
		if fake.totalRequests() != 0 {
			t.Fatal("client was called for a trailing value")
		}
	})

	t.Run("duplicate key", func(t *testing.T) {
		fake := newTestDeviceService(t)
		adapter := &adapter{
			client: newTestDeviceClient(t, fake),
		}
		result := adapter.handle(context.Background(), testDefinitionByName(t, "observe"),
			[]byte(`{"reference":"O1","reference":"O2"}`))
		if !result.IsError {
			t.Fatal("duplicate key was accepted")
		}
		if fake.totalRequests() != 0 {
			t.Fatal("client was called for a duplicate key")
		}
	})
}

func TestKeepaliveDurationForwarding(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("keepalive", func(w http.ResponseWriter, request *http.Request, _ string) {
		writeTestJSON(w, http.StatusOK, fmt.Sprintf(`{"operation_id":%q,"outcome":"executed","session":%s}`,
			testOperationHeader(request), testActiveSessionJSON))
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	for index, tc := range []struct {
		name      string
		arguments map[string]any
		body      string
	}{
		{"omitted", map[string]any{"reference": "O1"}, `{"reference":"O1"}`},
		{"minimum", map[string]any{"reference": "O1", "duration_minutes": 5}, `{"reference":"O1","duration_minutes":5}`},
		{"maximum", map[string]any{"reference": "O1", "duration_minutes": 120}, `{"reference":"O1","duration_minutes":120}`},
		{"default", map[string]any{"reference": "O1", "duration_minutes": 30}, `{"reference":"O1","duration_minutes":30}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := callTestTool(t, session, "keepalive", tc.arguments)
			if result.IsError {
				t.Fatalf("keepalive failed: %s", testTextContent(t, result))
			}
			requests := fake.requestsFor("keepalive")
			if len(requests) != index+1 || requests[index].Body != tc.body {
				t.Fatalf("duration presence/value changed: %+v", requests)
			}
			request := requests[index]
			structured := testStructuredObject(t, result)
			if !strings.HasPrefix(request.OperationID, "P") || structured["operation_id"] != request.OperationID ||
				structured["outcome"] != "executed" || len(structured) != 3 {
				t.Fatalf("keepalive result shape/P changed: %#v", structured)
			}
			sessionView, ok := structured["session"].(map[string]any)
			if !ok || sessionView["expires_at"] != "2026-11-09T00:02:00Z" {
				t.Fatalf("session deadline lost: %#v", structured)
			}
			requireTestContains(t, testTextContent(t, result), "expires=00:02:00")
		})
	}
}

func TestStartProjectionWithFullTree(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("start", func(writer http.ResponseWriter, request *http.Request, body string) {
		operation := testOperationHeader(request)
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed","session":`+testActiveSessionJSON+
				`,"observation":{"status":"complete","id":"O1","origin":%q,"revision":1,`+
				`"captured_at":"2026-11-09T00:00:01Z","actionable_until":"2026-11-09T00:01:01Z",`+
				`"screen":`+testScreenJSON+`,"foreground":`+testForegroundJSON+`,"tree":`+testFullTreeJSON+`}}`,
			operation, operation))
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))

	result := callTestTool(t, session, "start", map[string]any{})
	if result.IsError {
		t.Fatalf("start reported an error: %s", testTextContent(t, result))
	}
	requests := fake.requestsFor("start")
	if len(requests) != 1 {
		t.Fatalf("start requests = %d", len(requests))
	}
	operation := requests[0].OperationID
	if !strings.HasPrefix(operation, "P") {
		t.Fatalf("start did not send an operation ID: %q", operation)
	}
	text := testTextContent(t, result)
	requireTestContains(t, text, "op="+operation)
	requireTestContains(t, text, "\nobs O1 fg=com.example.probe#12 at=00:00:01 screen=1080x2400\n")
	requireTestContains(t, text, "\n\ntree v8 full\n\nn1 root 0,0,1080,2400\nend tree\n")
	structured := testStructuredJSON(t, result)
	requireTestContains(t, structured, fmt.Sprintf(`"operation_id":%q`, operation))
	requireTestContains(t, structured, `"format":"full"`)
	if len(testImageContents(result)) != 0 {
		t.Fatal("start without image returned ImageContent")
	}
}

func TestObservePartialWithImage(t *testing.T) {
	fake := newTestDeviceService(t)
	imageBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x01, 0x02}
	encodedImage := base64.StdEncoding.EncodeToString(imageBytes)
	fake.setHandler("observe", func(writer http.ResponseWriter, request *http.Request, body string) {
		operation := testOperationHeader(request)
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"observation":{"status":"partial","id":"O2","origin":"P1","revision":2,`+
				`"captured_at":"2026-11-09T00:00:02Z","actionable_until":"2026-11-09T00:01:02Z",`+
				`"screen":`+testScreenJSON+`,"foreground":`+testForegroundJSON+`,"tree":`+testDeltaTreeJSON+`,`+
				`"missing":["tree"],"image":{"captured_at":"2026-11-09T00:00:02Z","width":2,"height":3,`+
				`"media_type":"image/png","read_only":true,"base64":%q}}}`,
			operation, encodedImage))
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))

	result := callTestTool(t, session, "observe", map[string]any{"reference": "O1", "image": true})
	if result.IsError {
		t.Fatalf("partial observation reported an error: %s", testTextContent(t, result))
	}
	operation := fake.requestsFor("observe")[0].OperationID
	text := testTextContent(t, result)
	requireTestContains(t, text, "op="+operation)
	requireTestContains(t, text, "\nobs O2 status=partial")
	requireTestContains(t, text, "missing=tree")
	requireTestContains(t, text, "\n\ntree v8 delta base=O1\n\nend tree\n")
	requireTestContains(t, text, "obs.image 2x3 read_only media=image/png")
	requireTestNotContains(t, text, "base64")
	requireTestNotContains(t, text, encodedImage)

	images := testImageContents(result)
	if len(images) != 1 {
		t.Fatalf("ImageContent count = %d", len(images))
	}
	if images[0].MIMEType != "image/png" {
		t.Fatalf("image MIME = %q", images[0].MIMEType)
	}
	if string(images[0].Data) != string(imageBytes) {
		t.Fatalf("image bytes differ: %x", images[0].Data)
	}
	structured := testStructuredJSON(t, result)
	requireTestNotContains(t, structured, "base64")
	requireTestNotContains(t, structured, encodedImage)
	requireTestContains(t, structured, `"media_type":"image/png"`)
}

func TestObserveFailedWithoutObservation(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("observe", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusServiceUnavailable,
			`{"operation_id":`+fmt.Sprintf("%q", testOperationHeader(request))+
				`,"observation":{"status":"failed","missing":["tree"],`+
				`"error":{"code":"hierarchy_unavailable","message":"层级不可用"}},`+
				`"error":{"code":"hierarchy_unavailable","message":"层级不可用"},`+
				`"recovery":{"action":"check","call":{"tool":"snap","arguments":{"reference":`+fmt.Sprintf("%q", testOperationHeader(request))+`}},"message":"Inspect the screen visually. Input requires a ready observation."}}`)
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))

	result := callTestTool(t, session, "observe", map[string]any{"reference": "O1"})
	if !result.IsError {
		t.Fatal("failed observation without an O should be an error")
	}
	text := testTextContent(t, result)
	requireTestContains(t, text, "\nobs status=failed")
	requireTestContains(t, text, "error hierarchy_unavailable")
}

func TestActOutcomes(t *testing.T) {
	t.Run("executed with failed post-observation", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusServiceUnavailable, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"executed","observation":{"status":"failed",`+
					`"missing":["tree"],"error":{"code":"hierarchy_unavailable","message":"层级不可用"}},`+
					`"error":{"code":"hierarchy_unavailable","message":"层级不可用"},`+
					`"recovery":{"action":"check","call":{"tool":"snap","arguments":{"reference":%q}},"message":"Inspect the screen visually. Input requires a ready observation."}}`,
				testOperationHeader(request), testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "act", map[string]any{
			"reference": "O1",
			"kind":      "key", "key": "BACK",
		})
		if result.IsError {
			t.Fatalf("executed act reported an error: %s", testTextContent(t, result))
		}
		text := testTextContent(t, result)
		requireTestContains(t, text, "result v4 ok")
		requireTestContains(t, text, "\nobs status=failed")
	})

	t.Run("partial keeps write fact and delivers ready observation", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusConflict, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"partial","phase":"finished",`+
					`"text_input":{"write":"executed","submit":"not_executed"},`+
					`"error":{"code":"text_submit_not_executed","message":"写入已确认，提交未派发","details":`+
					`{"stage":"submit","reason":"submit_target_unconfirmed","candidate_count":0,`+
					`"dispatch":{"focus":"not_attempted","write":"executed","submit":"not_attempted"}}},`+
					`"observation":{"status":"complete","id":"O2","origin":%q,"revision":2,`+
					`"quality":{"state":"stable","samples":1,"stop_reason":"stable"}}}`,
				testOperationHeader(request), testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "act", map[string]any{
			"reference": "O1",
			"kind":      "text", "target": map[string]any{"ref": "n1"}, "text": "x",
			"submit": "enter_key",
		})
		if !result.IsError {
			t.Fatal("partial act should be an error")
		}
		text := testTextContent(t, result)
		requireTestContains(t, text, "result v4 err")
		requireTestContains(t, text, "outcome=partial")
		requireTestContains(t, text, "text_input write=executed submit=not_executed")
		requireTestContains(t, text, "\nobs O2\n")
		requireTestNotContains(t, text, "recovery ")
	})

	t.Run("not executed", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusConflict, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"not_executed",`+
					`"error":{"code":"node_not_found","message":"节点不存在"}}`,
				testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "act", map[string]any{
			"reference": "O1",
			"kind":      "tap", "target": map[string]any{"ref": "n7"},
		})
		if !result.IsError {
			t.Fatal("not_executed act should be an error")
		}
		requireTestContains(t, testTextContent(t, result), "outcome=not_executed")
	})
}

// Match refs belong to the new O even when the compact tree is unchanged.
// The adapter must not try to derive them from delta updates or from hits.
func TestMCPWaitEmptyDeltaThenInspect(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("wait_for", func(w http.ResponseWriter, r *http.Request, body string) {
		writeTestJSON(w, 200, fmt.Sprintf(`{"operation_id":%q,"observation":{"status":"complete","id":"O2","revision":2,"tree":%s},`+
			`"wait":{"trigger":"timeout","observation_id":"O2","condition":"unmet","matches":["n3","n4"],"total":2,"elapsed_ms":1020}}`,
			testOperationHeader(r), testDeltaTreeJSON))
	})
	fake.setHandler("inspect", func(w http.ResponseWriter, r *http.Request, body string) {
		if testOperationHeader(r) != "" {
			t.Error("historical inspect sent an operation ID")
		}
		writeTestJSON(w, 200, `{"inspection":{"observation_id":"O2","origin":"P1","revision":2,"captured_at":"2026-12-24T10:00:00+08:00",`+
			`"scope":"target","view":"detailed","matches":2,"total":2,"truncated":false,"blocks":[{`+
			`"context":[{"relation":"parent","ref":"n2","role":"group","text":"旅行"}],`+
			`"root":{"ref":"n3","role":"button","bounds":[20,100,500,260],"label":["城市漫步"],"actions":["tap"],`+
			`"children":[{"ref":"n4","role":"view","bounds":[30,110,300,200],"actions":["tap"],`+
			`"children":[{"ref":"n5","role":"text","bounds":[40,120,290,190],"label":["城市地图"]}]}]},`+
			`"marks":[{"kind":"match","ref":"n3","hit":["n3"]},{"kind":"match","ref":"n4","hit":["n5"]}]}]}}`)
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	target := map[string]any{"text": "城市"}
	wait := callTestTool(t, session, "wait_for", map[string]any{"reference": "O1", "timeout_s": 1, "target": target, "until": "unique"})
	if wait.IsError {
		t.Fatal(testTextContent(t, wait))
	}
	requireTestContains(t, testTextContent(t, wait), "\ntree v8 delta base=O1\n\nend tree\nwait trigger=timeout observation=O2 condition=unmet matches=[n3 n4] total=2 elapsed_ms=1020\n")
	fact := testStructuredObject(t, wait)["wait"].(map[string]any)
	inspect := callTestTool(t, session, "inspect", map[string]any{"reference": fact["observation_id"], "target": target})
	if inspect.IsError {
		t.Fatal(testTextContent(t, inspect))
	}
	text := testTextContent(t, inspect)
	requireTestContains(t, text, "inspect v5 scope=target observation=O2 ")
	requireTestContains(t, text, "matches=2 total=2 truncated=false nodes=3 entries=3\n\nmatch n3 hit n3\ncontext\n  parent n2 group \"旅行\"\nsubtree\n")
	requireTestContains(t, text, "\n    n4 view [30,110,300,200] tap | match n4 hit n5\n      n5 text [40,120,290,190] \"城市地图\"\nend inspect\n")
	requireTestContains(t, testStructuredJSON(t, inspect), `"hit":["n5"]`)
	if fake.totalRequests() != 2 {
		t.Fatal("unexpected extra acquisition")
	}
}

func TestReadOnlyToolProjections(t *testing.T) {
	t.Run("status not seen", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("status", func(writer http.ResponseWriter, request *http.Request, body string) {
			if testOperationHeader(request) != "" {
				t.Errorf("status used an operation ID")
			}
			writeTestJSON(writer, http.StatusOK, `{"operation_id":"P9","operation_state":"not_seen"}`)
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "status", map[string]any{})
		if result.IsError {
			t.Fatalf("status not_seen reported an error: %s", testTextContent(t, result))
		}
		requireTestContains(t, testTextContent(t, result), "state=not_seen")
	})

	t.Run("diagnose record unavailable", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("diagnose", func(writer http.ResponseWriter, request *http.Request, body string) {
			if body != `{"detail":true}` {
				t.Errorf("missing detail")
			}
			if testOperationHeader(request) != "" {
				t.Errorf("diagnose used an operation ID")
			}
			writeTestJSON(writer, http.StatusOK, `{"diagnosis":{"summary":"未找到可用的原记录",`+
				`"issues":[],"coverage":"record_unavailable","truncated":false}}`)
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "diagnose", map[string]any{"detail": true})
		if result.IsError {
			t.Fatalf("diagnose record_unavailable reported an error: %s", testTextContent(t, result))
		}
		text := testTextContent(t, result)
		requireTestContains(t, text, "coverage=record_unavailable")
		requireTestContains(t, text, "truncated=false")
	})

	t.Run("inspect content unavailable", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("inspect", func(writer http.ResponseWriter, request *http.Request, body string) {
			if testOperationHeader(request) != "" {
				t.Errorf("inspect used an operation ID")
			}
			writeTestJSON(writer, http.StatusConflict,
				`{"error":{"code":"content_unavailable","message":"树已被淘汰"},`+
					`"recovery":{"action":"check","call":{"tool":"observe","arguments":{"reference":"P1"}},"message":"Check the current screen without repeating the action."}}`)
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "inspect", map[string]any{"reference": "O2"})
		if !result.IsError {
			t.Fatal("inspect content_unavailable should be an error")
		}
		requireTestContains(t, testTextContent(t, result), "error content_unavailable")
	})
}

func TestWorkToolProjections(t *testing.T) {
	t.Run("end unconfirmed cleanup remains a success fact", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("end", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"executed","target_reference":"P1",`+
					`"session":{"origin":"P1","state":"ended","mode":"virtual","agent":"local-agent",`+
					`"started_at":"2026-11-09T00:00:00Z","ended_at":"2026-11-09T00:03:00Z","reason":"client_end"},`+
					`"cleanup":{"state":"unconfirmed","execution":"confirmed","tasks":"confirmed",`+
					`"recents":"not_applicable","display":"unconfirmed",`+
					`"error":{"code":"display_release_unconfirmed","message":"显示释放未确认"}}}`,
				testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "end", map[string]any{"reference": "P1"})
		if result.IsError {
			t.Fatalf("end with pending cleanup reported an error: %s", testTextContent(t, result))
		}
		text := testTextContent(t, result)
		requireTestContains(t, text, "result v4 ok")
		requireTestContains(t, text, "target_reference=P1")
		requireTestContains(t, text, "cleanup unconfirmed exec=confirmed tasks=confirmed recents=not_applicable display=unconfirmed")
		requireTestContains(t, text, `cleanup.error display_release_unconfirmed "显示释放未确认"`)
		requireTestContains(t, text, "session ended")
		if strings.Contains(text, "recovery ") {
			t.Fatalf("unconfirmed cleanup still requested recovery: %s", text)
		}
	})

	t.Run("shell timeout passes through", func(t *testing.T) {
		seen := make(chan string, 1)
		fake := newTestDeviceService(t)
		fake.setHandler("shell", func(writer http.ResponseWriter, request *http.Request, body string) {
			seen <- body
			writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"executed",`+
					`"shell":{"termination":"exited","exit_code":0,"output":"","truncated":false}}`,
				testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		callTestTool(t, session, "shell", map[string]any{
			"reference": "O1", "command": "sleep 120", "timeout_s": 120,
		})
		select {
		case body := <-seen:
			if !strings.Contains(body, `"timeout_s":120`) {
				t.Fatalf("shell body omitted timeout: %s", body)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("shell body was not observed")
		}
	})

	t.Run("shell exits nonzero", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("shell", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"executed",`+
					`"shell":{"termination":"exited","exit_code":1,"output":"boom","truncated":false}}`,
				testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "shell", map[string]any{"reference": "O1", "command": "false"})
		if result.IsError {
			t.Fatalf("natural nonzero shell exit reported an error: %s", testTextContent(t, result))
		}
		text := testTextContent(t, result)
		requireTestContains(t, text, "shell v2 termination=exited exit_code=1 truncated=false output_bytes=4")
		requireTestContains(t, text, "\nboom\n")
		// A managed command publishes no observation.
		requireTestNotContains(t, text, "observation")
	})

	t.Run("notify unavailable", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("notify", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
				`{"operation_id":%q,"outcome":"executed","message_id":"M1","saved":true,`+
					`"notification":{"state":"unavailable","error":`+
					`{"code":"notification_unavailable","message":"通知不可用"}}}`,
				testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "notify", map[string]any{"title": "notice", "message": "hello"})
		if result.IsError {
			t.Fatalf("saved notify with unavailable delivery reported an error: %s", testTextContent(t, result))
		}
		text := testTextContent(t, result)
		requireTestContains(t, text, "notify id=M1 saved=true state=unavailable")
		requireTestContains(t, text, "notify.error notification_unavailable")
		requireTestNotContains(t, text, "hello")
	})

	t.Run("app find includes names", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("app", func(writer http.ResponseWriter, request *http.Request, body string) {
			writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
				`{"operation_id":%q,"app":{"kind":"find","items":[{"name":"设置","package":"com.android.settings"}],`+
					`"total":1,"truncated":false,"captured_at":"2026-11-09T00:00:04Z"}}`,
				testOperationHeader(request)))
		})
		session := connectTestInMemory(t, newTestMCPServer(t, fake))
		result := callTestTool(t, session, "app", map[string]any{"kind": "find"})
		if result.IsError {
			t.Fatalf("app find reported an error: %s", testTextContent(t, result))
		}
		text := testTextContent(t, result)
		requireTestContains(t, text, "app find total=1 truncated=false at=00:00:04")
		requireTestContains(t, text, "app_items v1 kind=find count=1\ncom.android.settings \"设置\"\nend app_items")
		requireTestNotContains(t, text, "outcome=")
		requests := fake.requestsFor("app")
		if len(requests) != 1 || requests[0].Body != `{"kind":"find"}` {
			t.Fatalf("app body = %+v", requests)
		}
		if !strings.HasPrefix(requests[0].OperationID, "P") {
			t.Fatal("app find did not allocate a P")
		}
	})
}

// testEndHandler returns the standard end result used by cancellation tests.
func testEndHandler() func(http.ResponseWriter, *http.Request, string) {
	return func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed","session":{"origin":"P1","state":"ended",`+
				`"mode":"virtual","agent":"local-agent","started_at":"2026-11-09T00:00:00Z",`+
				`"ended_at":"2026-11-09T00:03:00Z","reason":"client_end"},`+
				`"cleanup":{"state":"pending","execution":"confirmed","tasks":"pending",`+
				`"recents":"pending","display":"pending"},`+
				`"recovery":{"action":"check","call":{"tool":"status","arguments":{"reference":%q,"wait_ms":5000}}}}`,
			testOperationHeader(request), testOperationHeader(request)))
	}
}

func TestCancellationWorkToolDirect(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("act", fake.blockTestUntilStopped)
	fake.setHandler("end", testEndHandler())
	adapter := &adapter{
		client: newTestDeviceClient(t, fake),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resultChannel := make(chan *execution, 1)
	go func() {
		resultChannel <- adapter.run(ctx, testDefinitionByName(t, "act"),
			[]byte(`{"reference":"O1","kind":"key","key":"BACK"}`))
	}()
	actRequests := fake.waitFor(t, "act", 1, mcpTestTimeout)
	operation := actRequests[0].OperationID
	cancel()

	var execution *execution
	select {
	case execution = <-resultChannel:
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled act did not return")
	}
	endRequests := fake.waitFor(t, "end", 1, mcpTestTimeout)
	if fake.requestCount("status") != 0 {
		t.Fatal("automatic cancellation end polled cleanup")
	}
	if len(fake.requestsFor("act")) != 1 {
		t.Fatal("cancelled act was dispatched more than once")
	}
	if !strings.Contains(endRequests[0].Body, fmt.Sprintf("%q", operation)) {
		t.Fatalf("end body %s does not reference %s", endRequests[0].Body, operation)
	}
	if !strings.Contains(endRequests[0].Body, `"allow_borrowed":true`) {
		t.Fatalf("cancellation end body lacks allow_borrowed: %s", endRequests[0].Body)
	}
	if !execution.isError("act") {
		t.Fatal("cancelled act without a known result should be an error")
	}
	if execution.result.OperationID != operation {
		t.Fatalf("operation_id = %q, want %q", execution.result.OperationID, operation)
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" {
		t.Fatalf("cancellation error = %#v", execution.result.Error)
	}
	if recovery := execution.result.Recovery; recovery == nil ||
		recovery.Action != protocol.RecoveryActionCheck ||
		recovery.Call == nil || recovery.Call.Tool != "status" ||
		recovery.Call.Arguments.Reference != operation ||
		recovery.Call.Arguments.WaitMS != nil ||
		recovery.Message != msgCheckOperationBeforeRepeat {
		t.Fatalf("cancelled act recovery = %#v, want check status(%s)", recovery, operation)
	}
	if execution.result.Session == nil || execution.result.Session.State != "ended" {
		t.Fatalf("end session facts were not merged: %#v", execution.result.Session)
	}
	if execution.result.Cleanup == nil || execution.result.Cleanup.State != "pending" {
		t.Fatalf("end cleanup facts were not merged: %#v", execution.result.Cleanup)
	}
	text := testTextContent(t, projectExecution(execution, "act", ResultModeBoth))
	requireTestContains(t, text, "\"mcp.cancelled\":true")
	requireTestContains(t, text, "call_cancelled")
	requireTestContains(t, text, operation)
	requireTestContains(t, text, "有界 end")
	requireTestContains(t, text, "不证明")
	requireTestContains(t, text, "cleanup pending")
}

func TestCancellationReadOnlyDirect(t *testing.T) {
	for _, test := range readOnlyRecoveryCases {
		t.Run(test.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler(test.tool, fake.blockTestUntilStopped)
			adapter := &adapter{client: newTestDeviceClient(t, fake)}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			resultChannel := make(chan *execution, 1)
			go func() {
				resultChannel <- adapter.run(ctx, testDefinitionByName(t, test.tool), []byte(test.args))
			}()
			requests := fake.waitFor(t, test.tool, 1, mcpTestTimeout)
			cancel()

			var execution *execution
			select {
			case execution = <-resultChannel:
			case <-time.After(mcpTestTimeout):
				t.Fatal("cancelled query did not return")
			}
			if requests[0].OperationID != "" || fake.requestCount("end") != 0 {
				t.Fatal("read-only cancellation assigned a P or issued an end")
			}
			requireReadOnlyFailureWithoutRecovery(t, execution, test.tool, "call_cancelled")
		})
	}
}

var readOnlyRecoveryCases = []struct{ name, tool, args string }{
	{"status_self", "status", `{}`},
	{"status_operation", "status", `{"reference":"P7"}`},
	{"inspect", "inspect", `{"reference":"O7"}`},
	{"diagnose", "diagnose", `{}`},
}

func TestReadOnlyTransportFailureOmitsRecovery(t *testing.T) {
	fake := newTestDeviceService(t)
	adapter := &adapter{client: newTestDeviceClient(t, fake)}
	fake.Close()
	for _, test := range readOnlyRecoveryCases {
		t.Run(test.name, func(t *testing.T) {
			execution := adapter.run(context.Background(), testDefinitionByName(t, test.tool), []byte(test.args))
			requireReadOnlyFailureWithoutRecovery(t, execution, test.tool, client.ErrorTransport)
		})
	}
}

func TestTransportFailureKeepsAllocatedOperationRecovery(t *testing.T) {
	fake := newTestDeviceService(t)
	adapter := &adapter{client: newTestDeviceClient(t, fake)}
	fake.Close()
	for _, test := range []struct{ tool, args string }{
		{"act", `{"reference":"O1","kind":"key","key":"BACK"}`},
		{"snap", `{"reference":"O1"}`},
		{"app", `{"kind":"find"}`},
	} {
		t.Run(test.tool, func(t *testing.T) {
			execution := adapter.run(context.Background(), testDefinitionByName(t, test.tool), []byte(test.args))
			result := execution.result
			if result.Error == nil || result.Error.Code != client.ErrorTransport || !execution.isError(test.tool) {
				t.Fatalf("unexpected transport result: %+v", result)
			}
			if !strings.HasPrefix(result.OperationID, "P") {
				t.Fatalf("transport result lost the allocated P: %q", result.OperationID)
			}
			if recovery := result.Recovery; recovery == nil ||
				recovery.Action != protocol.RecoveryActionCheck ||
				recovery.Call == nil || recovery.Call.Tool != "status" ||
				recovery.Call.Arguments.Reference != result.OperationID ||
				recovery.Call.Arguments.WaitMS != nil ||
				recovery.Message != msgCheckOperationBeforeRepeat {
				t.Fatalf("transport recovery = %#v, want check status(%s)", recovery, result.OperationID)
			}
		})
	}
}

func TestReadOnlyServiceRecoveryIsPreserved(t *testing.T) {
	serviceRecovery := protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P7"), "")
	known := callOutcome{response: &client.Response{Result: &protocol.Result{
		OperationID: "P7", OperationState: "running", Recovery: serviceRecovery,
	}}}
	adapter := &adapter{}
	for _, test := range []struct {
		name string
		call *execution
	}{
		{"service_result", projectCall(known.response, nil, "status", "", "")},
		{"cancelled_with_service_result", adapter.cancelled(&preparedCall{tool: "status", readOnly: true}, "", nil, known, true)},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := projectExecution(test.call, "status", ResultModeBoth)
			text := testTextContent(t, out)
			requireTestContains(t, text, `recovery check status({"reference":"P7","wait_ms":5000})`)
			obj := testStructuredObject(t, out)
			recovery, _ := obj["recovery"].(map[string]any)
			call, _ := recovery["call"].(map[string]any)
			args, _ := call["arguments"].(map[string]any)
			if obj["operation_id"] != "P7" || recovery["action"] != "check" ||
				call["tool"] != "status" || args["reference"] != "P7" || args["wait_ms"] != float64(5000) {
				t.Fatalf("original service recovery or operation changed: %v", obj)
			}
		})
	}
}

func requireReadOnlyFailureWithoutRecovery(t *testing.T, e *execution, tool, code string) {
	t.Helper()
	for _, mode := range []ResultMode{ResultModeBoth, ResultModeStructured, ResultModeText} {
		t.Run(mode.String(), func(t *testing.T) {
			result := projectExecution(e, tool, mode)
			if !result.IsError {
				t.Fatal("failed query was reported as successful")
			}
			text := testTextContent(t, result)
			if mode == ResultModeStructured {
				requireTestContains(t, text, "error.code="+code)
			} else {
				requireTestContains(t, text, "error "+code)
			}
			requireTestNotContains(t, text, "op=")
			requireTestNotContains(t, text, "recovery ")
			if code == "call_cancelled" {
				requireTestContains(t, text, `"mcp.cancelled":true`)
				requireTestContains(t, text, cancellationReadOnlyMessage)
			}
			if mode != ResultModeText {
				object := testStructuredObject(t, result)
				for _, field := range []string{"operation_id", "recovery"} {
					if _, present := object[field]; present {
						t.Errorf("unexpected result field %q", field)
					}
				}
				err, _ := object["error"].(map[string]any)
				if err["code"] != code {
					t.Errorf("error.code = %v, want %q", err["code"], code)
				}
				if code == "call_cancelled" {
					details, _ := err["details"].(map[string]any)
					if details["mcp.cancelled"] != true || details["mcp.cancellation"] != cancellationReadOnlyMessage {
						t.Error("cancellation details were not preserved")
					}
				}
			}
		})
	}
}

func TestCancellationInMemorySDK(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("act", fake.blockTestUntilStopped)
	fake.setHandler("end", testEndHandler())
	session := connectTestInMemory(t, newTestMCPServer(t, fake))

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
	case <-callDone:
	case <-time.After(mcpTestTimeout):
		t.Fatal("in-memory cancelled call did not return")
	}
	if len(fake.requestsFor("act")) != 1 {
		t.Fatal("cancelled act was dispatched more than once")
	}
	if !strings.Contains(endRequests[0].Body, fmt.Sprintf("%q", operation)) {
		t.Fatalf("end body %s does not reference %s", endRequests[0].Body, operation)
	}

	fake.setHandler("status", fake.blockTestUntilStopped)
	statusCtx, statusCancel := context.WithCancel(context.Background())
	statusDone := make(chan error, 1)
	go func() {
		_, err := session.CallTool(statusCtx, &sdk.CallToolParams{Name: "status", Arguments: map[string]any{}})
		statusDone <- err
	}()
	fake.waitFor(t, "status", 1, mcpTestTimeout)
	statusCancel()
	select {
	case <-statusDone:
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled status did not return")
	}
	time.Sleep(100 * time.Millisecond)
	if fake.requestCount("end") != 1 {
		t.Fatal("read-only cancellation issued an end")
	}
}

// A structured service-level error has no query fact to report, so status and
// diagnose must stay errors even though a Result object was obtained.
func TestReadOnlyServiceErrorsAreErrors(t *testing.T) {
	serviceFailure := &execution{
		result:  &protocol.Result{Error: &protocol.Error{Code: protocol.CodeUnauthorized, Message: "认证失败"}},
		service: true,
	}
	for _, tool := range []string{"status", "diagnose"} {
		if !serviceFailure.isError(tool) {
			t.Fatalf("%s treated a service error as a query fact", tool)
		}
	}
	queryFact := &execution{result: &protocol.Result{OperationState: "not_seen"}, service: true}
	for _, tool := range []string{"status", "diagnose"} {
		if queryFact.isError(tool) {
			t.Fatalf("%s treated a query fact as an error", tool)
		}
	}
}

func TestMCPStatusWaitMSPassthroughAndReject(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("status", func(w http.ResponseWriter, r *http.Request, body string) {
		writeTestJSON(w, http.StatusOK, `{"can_start":true}`)
	})
	a := &adapter{client: newTestDeviceClient(t, fake)}

	exec := a.run(context.Background(), testDefinitionByName(t, "status"), []byte(`{"reference":"P7","wait_ms":5000}`))
	if exec.result == nil || exec.result.Error != nil {
		t.Fatalf("status wait_ms failed: %+v", exec.result)
	}
	reqs := fake.requestsFor("status")
	if len(reqs) != 1 || reqs[0].Body != `{"reference":"P7","wait_ms":5000}` {
		t.Fatalf("forwarded status requests = %+v", reqs)
	}

	// Explicit wait_ms=0 stays present on the wire.
	_ = a.run(context.Background(), testDefinitionByName(t, "status"), []byte(`{"wait_ms":0}`))
	reqs = fake.requestsFor("status")
	if len(reqs) != 2 || reqs[1].Body != `{"wait_ms":0}` {
		t.Fatalf("forwarded explicit 0 status requests = %+v", reqs)
	}

	// O reference with positive wait_ms is rejected locally with nil recovery.
	exec = a.run(context.Background(), testDefinitionByName(t, "status"), []byte(`{"reference":"O1","wait_ms":1}`))
	if exec.result == nil || exec.result.Error == nil || exec.result.Error.Code != protocol.CodeInvalidRequest ||
		exec.result.Recovery != nil || len(fake.requestsFor("status")) != 2 {
		t.Fatalf("O+wait_ms result = %+v requests=%d", exec.result, len(fake.requestsFor("status")))
	}
}

func TestMCPCancellationOverrideRules(t *testing.T) {
	// 1. act delivered O2 and suggested observe(P7), then cancelled and stripped -> nil recovery.
	t.Run("act strips O and drops live-scene recovery", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("end", testEndHandler())
		a := &adapter{client: newTestDeviceClient(t, fake)}
		call, err := prepareCall(a.client, testDefinitionByName(t, "act"), []byte(`{"reference":"O1","kind":"key","key":"BACK"}`))
		if err != nil {
			t.Fatal(err)
		}
		orig := &protocol.Result{
			OperationID: "P7",
			Outcome:     "executed",
			Observation: &protocol.Observation{ID: "O2", Status: "complete"},
			Recovery:    protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P7"), "Check the current screen without repeating the action."),
		}
		e := a.cancelled(call, "P7", nil, callOutcome{response: &client.Response{Result: orig}}, true)
		if e.result.Observation != nil || e.result.Recovery != nil {
			t.Fatalf("expected stripped O and nil recovery, got obs=%+v recovery=%+v", e.result.Observation, e.result.Recovery)
		}
	})

	// 2. act result lost with adapter auto-end (client_end) -> P(origP), NOT end's P and NOT stop.
	t.Run("adapter auto-end does not become user stop", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("end", testEndHandler())
		a := &adapter{client: newTestDeviceClient(t, fake)}
		call, err := prepareCall(a.client, testDefinitionByName(t, "act"), []byte(`{"reference":"O1","kind":"key","key":"BACK"}`))
		if err != nil {
			t.Fatal(err)
		}
		e := a.cancelled(call, "Porig", nil, callOutcome{}, false)
		rec := e.result.Recovery
		if rec == nil || rec.Action != protocol.RecoveryActionCheck || rec.Call == nil ||
			rec.Call.Tool != "status" || rec.Call.Arguments.Reference != "Porig" ||
			rec.Call.Arguments.WaitMS != nil || rec.Message != msgCheckOperationBeforeRepeat {
			t.Fatalf("auto-end recovery = %+v, want check status(Porig)", rec)
		}
	})

	// 3. Confirmed user STOP -> stop (T).
	t.Run("confirmed user stop emits stop recovery", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("end", func(w http.ResponseWriter, r *http.Request, body string) {
			writeTestJSON(w, http.StatusOK, fmt.Sprintf(`{"operation_id":%q,"outcome":"executed","session":{"origin":"P1","state":"ended","mode":"virtual","agent":"local-agent","started_at":"2026-11-09T00:00:00Z","ended_at":"2026-11-09T00:03:00Z","reason":"user_stop"}}`, testOperationHeader(r)))
		})
		a := &adapter{client: newTestDeviceClient(t, fake)}
		call, err := prepareCall(a.client, testDefinitionByName(t, "act"), []byte(`{"reference":"O1","kind":"key","key":"BACK"}`))
		if err != nil {
			t.Fatal(err)
		}
		e := a.cancelled(call, "Porig", nil, callOutcome{}, false)
		if e.result.Recovery == nil || e.result.Recovery.Action != protocol.RecoveryActionStop || e.result.Recovery.Call != nil || e.result.Recovery.Message != "" {
			t.Fatalf("user stop recovery = %+v, want stop", e.result.Recovery)
		}
	})

	// 4. snap and watch losing only image -> nil recovery (never points to lost image).
	for _, tool := range []string{"snap", "watch"} {
		t.Run(tool+" losing image omits recovery", func(t *testing.T) {
			fake := newTestDeviceService(t)
			a := &adapter{client: newTestDeviceClient(t, fake)}
			call, err := prepareCall(a.client, testDefinitionByName(t, tool), []byte(`{"reference":"O1"}`))
			if err != nil {
				t.Fatal(err)
			}
			orig := &protocol.Result{
				OperationID: "Pimg",
				Image:       &protocol.ImageMeta{MediaType: "image/jpeg", ReadOnly: true},
				Recovery:    protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("Pimg"), "Check image."),
			}
			if tool == "watch" {
				orig.Watch = &protocol.WatchResult{}
			}
			e := a.cancelled(call, "Pimg", nil, callOutcome{response: &client.Response{Result: orig, Image: &client.Image{Data: []byte("ABC")}}}, true)
			if e.result.Image != nil || e.image != nil || e.result.Recovery != nil {
				t.Fatalf("%s retained image or recovery: img=%v recovery=%+v", tool, e.result.Image, e.result.Recovery)
			}
		})
	}

	// 5. Pre-cancelled before HTTP transport -> MayHaveSent == false -> nil recovery.
	t.Run("pre-send cancel omits recovery", func(t *testing.T) {
		fake := newTestDeviceService(t)
		fake.setHandler("end", testEndHandler())
		a := &adapter{client: newTestDeviceClient(t, fake)}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		e := a.run(ctx, testDefinitionByName(t, "act"), []byte(`{"reference":"O1","kind":"key","key":"BACK"}`))
		if e.result.Recovery != nil {
			t.Fatalf("pre-send cancel recovery = %+v, want nil", e.result.Recovery)
		}
	})
}

func TestMCPAdapterLossFallbackDistinguishesSentAndQuery(t *testing.T) {
	// Bad JSON after send on act -> P(origP).
	fake := newTestDeviceService(t)
	fake.setHandler("act", func(w http.ResponseWriter, r *http.Request, body string) {
		writeTestJSON(w, http.StatusOK, `not-json`)
	})
	fake.setHandler("status", func(w http.ResponseWriter, r *http.Request, body string) {
		writeTestJSON(w, http.StatusOK, `not-json`)
	})
	a := &adapter{client: newTestDeviceClient(t, fake)}

	actExec := a.run(context.Background(), testDefinitionByName(t, "act"), []byte(`{"reference":"O1","kind":"key","key":"BACK"}`))
	if rec := actExec.result.Recovery; rec == nil || rec.Action != protocol.RecoveryActionCheck ||
		rec.Call == nil || rec.Call.Tool != "status" || rec.Call.Arguments.Reference != actExec.operationID ||
		rec.Message != msgCheckOperationBeforeRepeat {
		t.Fatalf("bad JSON act recovery = %+v, want check status(%s)", rec, actExec.operationID)
	}

	// Bad JSON after send on status -> nil.
	statusExec := a.run(context.Background(), testDefinitionByName(t, "status"), []byte(`{}`))
	if statusExec.result.Recovery != nil {
		t.Fatalf("bad JSON status recovery = %+v, want nil", statusExec.result.Recovery)
	}

	// Trusted service facts with image carrier error keep original recovery untouched.
	origRec := protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P5"), "Check the current screen without repeating the action.")
	trusted := &client.Response{
		OperationID: "P5",
		HTTPStatus:  http.StatusOK,
		Result: &protocol.Result{
			OperationID: "P5",
			Outcome:     "executed",
			Recovery:    origRec,
		},
	}
	carrierErr := &client.Error{
		OperationID: "P5",
		Code:        client.ErrorResponse,
		Message:     "服务响应不符合契约",
		MayHaveSent: true,
		Result:      trusted.Result,
	}
	projected := projectCall(trusted, carrierErr, "act", "P5", "")
	if projected.result.Recovery != origRec {
		t.Fatalf("carrier error overwrote original recovery: got %+v want %+v", projected.result.Recovery, origRec)
	}

	// response_too_large after send without trusted result -> P(origP).
	tooLargeErr := &client.Error{
		OperationID: "P9",
		Code:        client.ErrorTooLarge,
		Message:     "服务响应超过大小上限",
		MayHaveSent: true,
	}
	projected = projectCall(nil, tooLargeErr, "act", "P9", "")
	if rec := projected.result.Recovery; rec == nil || rec.Action != protocol.RecoveryActionCheck ||
		rec.Call == nil || rec.Call.Tool != "status" || rec.Call.Arguments.Reference != "P9" ||
		rec.Message != msgCheckOperationBeforeRepeat {
		t.Fatalf("too large act recovery = %+v, want check status(P9)", rec)
	}

	// Pre-send local error (MayHaveSent == false) -> nil.
	preSendErr := &client.Error{
		OperationID: "P10",
		Code:        protocol.CodeInvalidRequest,
		Message:     "请求参数不符合工具契约",
		MayHaveSent: false,
	}
	if got := projectCall(nil, preSendErr, "act", "P10", "").result.Recovery; got != nil {
		t.Fatalf("pre-send error recovery = %+v, want nil", got)
	}
}
