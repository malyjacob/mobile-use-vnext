package main

import (
	"context"
	json "encoding/json/v2"
	"io"
	"net/http"
	"strconv"
	"strings"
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
	compatibilityProtocolVersion = "2025-11-25"
)

// newMCPClient builds the probe's MCP client identity.
func newMCPClient() *sdk.Client {
	return sdk.NewClient(&sdk.Implementation{
		Name:    "mobile-use-mcp-probe",
		Version: "1",
	}, nil)
}

// compatibilityHTTPInitialize sends one initialize request to the stateless HTTP
// endpoint. A full legacy session cannot complete over stateless Streamable HTTP
// because the initialized notification arrives in a separate request with no
// session state; the single initialize response is the compatibility fact the
// adapter publishes, and the probe reads exactly that.
func compatibilityHTTPInitialize(cfg *config) func(context.Context) (*sdk.InitializeResult, *checkError) {
	return func(ctx context.Context) (*sdk.InitializeResult, *checkError) {
		body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{` +
			`"protocolVersion":"` + compatibilityProtocolVersion + `","capabilities":{},` +
			`"clientInfo":{"name":"mobile-use-mcp-probe","version":"1"}}}`
		request, err := http.NewRequestWithContext(ctx, http.MethodPost,
			"http://"+cfg.HTTP.Listen+"/mcp", strings.NewReader(body))
		if err != nil {
			return nil, failf("compat_request_invalid")
		}
		request.Header.Set("Authorization", "Bearer "+cfg.HTTP.Token)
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
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, failf("compat_status_unexpected", field("status", strconv.Itoa(response.StatusCode)))
		}
		return readInitializeResponse(response)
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
