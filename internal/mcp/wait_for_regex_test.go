package mcp

import (
	"encoding/json"
	"testing"
)

func TestMCPSchemaWaitForQueryMode(t *testing.T) {
	definition := testDefinitionByName(t, "wait_for")
	var schema struct {
		Properties map[string]struct {
			Type        string          `json:"type"`
			Enum        []string        `json:"enum"`
			Default     json.RawMessage `json:"default"`
			Description string          `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(definition.schema, &schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	mode, ok := schema.Properties["query_mode"]
	if !ok {
		t.Fatal("query_mode is missing from the wait_for schema")
	}
	if mode.Type != "string" || string(mode.Default) != `"literal"` {
		t.Fatalf("query_mode schema = %+v", mode)
	}
	if len(mode.Enum) != 2 || mode.Enum[0] != "literal" || mode.Enum[1] != "regex" {
		t.Fatalf("query_mode enum = %v", mode.Enum)
	}
	requireTestContains(t, mode.Description, "RE2")
	requireTestContains(t, definition.description, "query_mode=regex")
	requireTestContains(t, definition.description, "case-insensitively")
}

func TestMCPWaitForQueryModePassthrough(t *testing.T) {
	fake := newTestDeviceService(t)
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	_ = callTestTool(t, session, "wait_for", map[string]any{
		"reference": "O1", "timeout_s": 1,
		"query": `第\d+页`, "query_mode": "regex",
	})
	requests := fake.requestsFor("wait_for")
	if len(requests) != 1 {
		t.Fatalf("wait_for requests = %d, want 1", len(requests))
	}
	requireTestContains(t, requests[0].Body, `"query_mode":"regex"`)
	requireTestContains(t, requests[0].Body, `"query":"第\\d+页"`)
}
