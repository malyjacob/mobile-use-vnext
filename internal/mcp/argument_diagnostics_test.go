package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/httpapi"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestArgumentDiagnosticChannels(t *testing.T) {
	const marker = "PRIVATE_TEST_SENTINEL"
	var logs bytes.Buffer
	logger := eventlog.New(&logs, "test")
	defer func() {
		logger.Close()
		if strings.Contains(logs.String(), marker) {
			t.Fatal("private value in diagnostic log")
		}
	}()
	service := httpapi.New(httpapi.Config{AgentToken: mcpTestToken}, nil, logger)
	fake := newTestDeviceService(t)
	a := adapter{client: newTestDeviceClient(t, fake), logger: logger}
	for _, d := range toolCatalog {
		b := map[string]any{marker + ".x[2]/~": marker}
		if d.name == "app" {
			b["kind"] = "find"
		}
		if d.name == "act" {
			b["operation"] = map[string]any{"type": "text", "target": map[string]any{"ref": "n1"}, "text": marker}
		}
		if d.name == "shell" {
			b["command"] = marker
		}
		if d.name == "notify" {
			b["message"], b["title"] = marker, marker
		}
		if d.name == "wait_for" {
			b["target"] = map[string]any{"text": marker + "(", "match": "regex"}
		}
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/"+d.name, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+mcpTestToken)
		req.Header.Set(httpapi.ContractHeader, protocol.ContractVersion)
		w := httptest.NewRecorder()
		service.Handler().ServeHTTP(w, req)
		var want protocol.Result
		if err := json.Unmarshal(w.Body.Bytes(), &want); err != nil || w.Code != 422 || want.Error == nil || want.Error.Details["reason"] != "unknown_field" || strings.Contains(w.Body.String(), marker) {
			t.Fatalf("%s HTTP rejection differs", d.name)
		}
		for _, mode := range []ResultMode{ResultModeText, ResultModeBoth, ResultModeStructured} {
			result := a.handle(context.Background(), d, raw, mode)
			if !result.IsError {
				t.Fatalf("%s/%v missing tool error", d.name, mode)
			}
			text := testTextContent(t, result)
			if strings.Contains(text, marker) || !strings.Contains(text, "unknown_field") {
				t.Fatalf("%s/%v wrong diagnostic", d.name, mode)
			}
			if mode != ResultModeStructured && !strings.Contains(text, want.Error.Message) {
				t.Fatalf("%s/%v lost repair hint", d.name, mode)
			}
			if mode != ResultModeText {
				var got protocol.Result
				if err := json.Unmarshal([]byte(testStructuredJSON(t, result)), &got); err != nil || got.OperationID != "" || !reflect.DeepEqual(got.Error, want.Error) {
					t.Fatalf("%s/%v facts differ", d.name, mode)
				}
			}
		}
	}
	if fake.totalRequests() != 0 {
		t.Fatal("local rejection reached upstream")
	}
}

func TestArgumentUpstreamBodyBudget(t *testing.T) {
	// The HTTP handler's nil engine ensures that oversized input cannot reach registration.
	service := httpapi.New(httpapi.Config{AgentToken: mcpTestToken}, nil, nil)
	var calls atomic.Int32
	const limit = 16 * 1024
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.ContentLength <= limit {
			// Validate the shortened request through the real decoder, then stand in for delivery.
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			if _, e := protocol.DecodeNotify(body); e != nil {
				t.Error(e)
			}
			writeTestJSON(w, 200, `{"outcome":"executed","message_id":"M1","saved":true,"notification":{"state":"queued"}}`)
			return
		}
		service.Handler().ServeHTTP(w, r)
	}))
	defer endpoint.Close()
	c, err := client.New(client.Config{BaseURL: endpoint.URL, AgentToken: mcpTestToken})
	if err != nil {
		t.Fatal(err)
	}
	a := adapter{client: c}
	message := strings.Repeat("𐀀", 4096)
	body := func(s string) []byte {
		b, err := json.Marshal(map[string]string{"title": "a", "message": s})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	req := httptest.NewRequest(http.MethodPost, "/api/notify", bytes.NewReader(body(message)))
	req.Header.Set("Authorization", "Bearer "+mcpTestToken)
	req.Header.Set(httpapi.ContractHeader, protocol.ContractVersion)
	w := httptest.NewRecorder()
	service.Handler().ServeHTTP(w, req)
	var direct protocol.Result
	if err := json.Unmarshal(w.Body.Bytes(), &direct); err != nil || w.Code != 422 || direct.OperationID != "" || direct.Error == nil || direct.Error.Details["reason"] != "body_too_large" {
		t.Fatal("wrong direct rejection")
	}
	d := testDefinitionByName(t, "notify")
	got := a.run(context.Background(), d, body(message))
	if got.admission || calls.Load() != 1 || got.result.OperationID == "" || !reflect.DeepEqual(got.result.Error, direct.Error) {
		t.Fatalf("wrong upstream facts: %+v", got.result)
	}
	got = a.run(context.Background(), d, body(strings.Repeat("𐀀", 4000)))
	if got.result.Error != nil || calls.Load() != 2 {
		t.Fatalf("shortened request: %+v", got.result)
	}
}
